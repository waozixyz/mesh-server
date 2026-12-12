//go:build mesh_embedded

package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
)

type NetAddr = net.Addr

type Recorder = httptest.ResponseRecorder

type embeddedRuntimeReadResult struct {
	Count int
	Error Error
}

type Node struct {
	Core       EmbeddedCore
	Root       string
	Server     *HTTPServer
	Cancel     CancelFunc
	Workers    WorkerGroup
	References int
	Lease      *OsFile
}

type RouteFilter struct {
	Routes Handler
}

type ListenResult struct {
	Value Listener
	Error Error
}

type StartResult struct {
	Value int64
	Error Error
}

type Reply struct {
	Status int     `json:"status"`
	Body   RawJSON `json:"body"`
}

type ListenerTask struct {
	Listener Listener
	Node     *Node
	Context  Context
}

type Work func(ListenerTask)

func embeddedRuntimeReadBytes(Reader *BytesReader, Output []byte) embeddedRuntimeReadResult {
	var result embeddedRuntimeReadResult
	result.Count, result.Error = Reader.Read(Output)
	return result
}

func embeddedRuntimeSpawn(Callback Work, Task ListenerTask) {
	go Callback(Task)
}

func embeddedRuntimeListen(Network string, Address string) ListenResult {
	var result ListenResult
	result.Value, result.Error = net.Listen(Network, Address)
	return result
}

func embeddedRuntimeSetRemoteAddress(Request *Request, Address string) {
	Request.RemoteAddr = Address
}

const MaxResponseCapacity = 2097152

var state_lock Mutex
var nodes map[int64]*Node
var roots map[string]int64
var next_handle int64

func embeddedRuntimeRunServer(task ListenerTask) {
	defer task.Node.Workers.Done()
	httpServerServe(task.Node.Server, task.Listener)
}

func embeddedRuntimeRunMesh(task ListenerTask) {
	defer task.Node.Workers.Done()
	meshRun(serverMesh(task.Node.Core.Server),
		task.Context)
}

func embeddedRuntimeHandle(filter *RouteFilter, writer ResponseWriter, request *Request) {
	if !embeddedAllowedPath(urlPath(httpRequestURL(request))) {
		http.NotFound(writer, request)
		return
	}
	filter.Routes.ServeHTTP(writer, request)
}

func (receiver *RouteFilter) ServeHTTP(argument1 ResponseWriter, argument2 *Request) {
	embeddedRuntimeHandle(receiver, argument1, argument2)
}

func embeddedRuntimeHandler(node EmbeddedCore) Handler {
	filter := new(RouteFilter)
	filter.Routes = serverRoutes(node.Server)
	return Handler(filter)
}

func embeddedRuntimeResumeNode(node *Node) Error {
	if node.Server != nil {
		return nil
	}
	opened := embeddedRuntimeListen("tcp", "127.0.0.1:0")
	if opened.Error != nil {
		return opened.Error
	}
	addr := opened.Value.Addr().String()
	node.Core.Server.Cfg.Addr = addr
	node.Core.Server.Cfg.BaseURL = startupLocalHTTPURL(addr)
	node.Server = httpServerNew(addr,
		embeddedRuntimeHandler(node.Core))
	lifetime := contextWithCancel(contextBackground())
	node.Cancel = lifetime.Cancel
	task := ListenerTask{Listener: opened.Value, Node: node, Context: lifetime.Value}
	node.Workers.Add(2)
	embeddedRuntimeSpawn(embeddedRuntimeRunServer, task)
	embeddedRuntimeSpawn(embeddedRuntimeRunMesh, task)
	return nil
}

func embeddedRuntimeSuspendNode(node *Node) {
	if node.Server == nil {
		return
	}
	contextCancel(node.Cancel)
	httpServerClose(node.Server)
	node.Workers.Wait()
	node.Server = nil
}

func embeddedRuntimeOpenNode(root string, lease *OsFile) StartResult {
	settings := embeddedProfileConfiguration(root)
	if settings.Error != nil {
		return StartResult{Error: settings.Error}
	}
	opened := embeddedOpen(settings.Value)
	if opened.Error != nil {
		return StartResult{Error: opened.Error}
	}
	var arguments []any
	journal := sqlExec(opened.Value.Store.Database,
		contextBackground(), "PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL", arguments)
	if journal.Error != nil {
		embeddedClose(opened.Value)
		return StartResult{Error: journal.Error}
	}
	err := embeddedProfileChmodPrivate(settings.Value.DBPath)
	if err != nil {
		embeddedClose(opened.Value)
		return StartResult{Error: err}
	}
	node := new(Node)
	node.Root = root
	node.Core = opened.Value
	node.References = 1
	node.Lease = lease
	err = embeddedRuntimeResumeNode(node)
	if err != nil {
		embeddedClose(node.Core)
		return StartResult{Error: err}
	}
	next_handle++
	if nodes == nil {
		nodes = make(map[int64]*Node)
	}
	nodes[next_handle] = node
	if roots == nil {
		roots = make(map[string]int64)
	}
	roots[root] = next_handle
	return StartResult{Value: next_handle}
}

func embeddedRuntimeStart(root string) StartResult {
	syncLock(&state_lock)
	defer state_lock.Unlock()
	path := embeddedProfileProfile(root)
	if path.Error != nil {
		return StartResult{Error: path.Error}
	}
	handle := roots[path.Value]
	if handle != 0 {
		node := nodes[handle]
		err := embeddedRuntimeResumeNode(node)
		if err != nil {
			return StartResult{Error: err}
		}
		node.References++
		return StartResult{Value: handle}
	}
	lock := embeddedProfileLease(path.Value)
	if lock.Error != nil {
		return StartResult{Error: lock.Error}
	}
	result := embeddedRuntimeOpenNode(path.Value, lock.Value)
	if result.Error != nil {
		embeddedProfileClose(lock.Value)
	}
	return result
}

func embeddedRuntimeStop(handle int64) bool {
	syncLock(&state_lock)
	defer state_lock.Unlock()
	node := nodes[handle]
	if node == nil {
		return false
	}
	node.References--
	if node.References == 0 {
		embeddedRuntimeSuspendNode(node)
		embeddedClose(node.Core)
		embeddedProfileClose(node.Lease)
		delete(roots,
			node.Root,
		)
		delete(nodes,
			handle,
		)
	}
	return true
}

func embeddedRuntimeSuspend(handle int64) bool {
	syncLock(&state_lock)
	defer state_lock.Unlock()
	node := nodes[handle]
	if node == nil {
		return false
	}
	embeddedRuntimeSuspendNode(node)
	return true
}

func embeddedRuntimeResume(handle int64) bool {
	syncLock(&state_lock)
	defer state_lock.Unlock()
	node := nodes[handle]
	return node != nil && (embeddedRuntimeResumeNode(node) ==
		nil)

}

func embeddedRuntimeLookup(handle int64) *Node {
	syncLock(&state_lock)
	defer state_lock.Unlock()
	return nodes[handle]

}

func embeddedRuntimeRequest(handle int64, method string, route string, data string) JSONResult {
	if !strings.HasPrefix(route, "/") || strings.Contains(route, "://") || len(data) > 1048576 {
		var value_3 JSONResult
		value_3.Error = errorsNew("invalid embedded request")
		return value_3
	}
	syncLock(&state_lock)
	defer state_lock.Unlock()
	node := nodes[handle]
	if node == nil {
		var value_8 JSONResult
		value_8.Error = errorsNew("unknown embedded node")
		return value_8
	}
	address := [2]string{"http://127.0.0.1", route}
	var value_11 = strings.NewReader(data)
	request := httpNewRequest(contextBackground(), method, strings.Join(address[:2:2], ""), Reader(value_11))
	if request.Error != nil {
		return JSONResult{Error: request.Error}
	}
	embeddedRuntimeSetRemoteAddress(request.Value, "127.0.0.1:1")
	headers := httpHeaders(request.Value)
	httpSetHeader(headers, "Content-Type", "application/json")
	httpSetHeader(headers, "X-Mesh-Admin", node.Core.Server.Cfg.AdminToken)
	recorder := httptest.NewRecorder()
	embeddedRuntimeHandler(node.Core).ServeHTTP(ResponseWriter(recorder), request.Value)
	response := recorder.Result()
	body := httpResponseBody(response)
	defer ignoreCleanupError(body.Close)
	encoded := ioReadAll(ioLimitReader(Reader(body), 1048576))
	if encoded.Error != nil {
		return JSONResult{Error: encoded.Error}
	}
	payload := encoded.Value
	if !jsonValid(payload) {
		quoted := jsonMarshal(string(payload))
		if quoted.Error != nil {
			return quoted
		}
		payload = quoted.Value
	}
	var value_13 Reply
	value_13.Status = httpStatusCode(response)
	value_13.Body = RawJSON(payload)
	reply := value_13
	return jsonMarshal(reply)
}

func embeddedRuntimeResponseCapacityAllowed(capacity int64) bool {
	return capacity >= 1 && capacity <= 2097152
}

func embeddedRuntimeWriteRequest(handle int64, method string, route string, data string, output []byte) int32 {
	if !embeddedRuntimeResponseCapacityAllowed(int64(len(output))) {
		return 0
	}
	result := embeddedRuntimeRequest(handle, method, route, data)
	length := int64(len(result.Value))
	if result.Error != nil || length >= int64(len(output)) {
		return 0
	}
	if length > 0 {
		embeddedRuntimeReadBytes(bytes.NewReader(result.Value),
			output[0:length:length])
	}
	output[length] = 0
	return int32(length)
}
