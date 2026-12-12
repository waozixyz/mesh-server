//go:build mesh_embedded

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"

	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type embeddedRuntimeReadResult struct {
	Count int
	Error error
}

type Node struct {
	Core       EmbeddedCore
	Root       string
	Server     *http.Server
	Cancel     context.CancelFunc
	Workers    sync.WaitGroup
	References int
	Lease      *os.File
}

type RouteFilter struct {
	Routes http.Handler
}

type ListenResult struct {
	Value net.Listener
	Error error
}

type StartResult struct {
	Value int64
	Error error
}

type Reply struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

type ListenerTask struct {
	Listener net.Listener
	Node     *Node
	Context  context.Context
}

type Work func(ListenerTask)

func embeddedRuntimeReadBytes(reader *bytes.Reader, output []byte) embeddedRuntimeReadResult {
	var result embeddedRuntimeReadResult
	result.Count, result.Error = reader.Read(output)
	return result
}

func embeddedRuntimeSpawn(callback Work, task ListenerTask) {
	go callback(task)
}

func embeddedRuntimeListen(network string, address string) ListenResult {
	var result ListenResult
	result.Value, result.Error = net.Listen(network, address)
	return result
}

func embeddedRuntimeSetRemoteAddress(request *http.Request, address string) {
	request.RemoteAddr = address
}

const MaxResponseCapacity = 2097152

var stateLock sync.Mutex
var nodes map[int64]*Node
var roots map[string]int64
var nextHandle int64

func embeddedRuntimeRunServer(task ListenerTask) {
	defer task.Node.Workers.Done()
	_ = transport.HTTPServerServe(task.Node.Server, task.Listener)
}

func embeddedRuntimeRunMesh(task ListenerTask) {
	defer task.Node.Workers.Done()
	meshRun(task.Node.Core.Server.mesh(),
		task.Context)
}

func embeddedRuntimeHandle(filter *RouteFilter, writer http.ResponseWriter, request *http.Request) {
	if !embeddedAllowedPath(request.URL.Path) {
		http.NotFound(writer, request)
		return
	}
	filter.Routes.ServeHTTP(writer, request)
}

func (filter *RouteFilter) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	embeddedRuntimeHandle(filter, writer, request)
}

func embeddedRuntimeHandler(node EmbeddedCore) http.Handler {
	filter := new(RouteFilter)
	filter.Routes = node.Server.Routes()
	return http.Handler(filter)
}

func embeddedRuntimeResumeNode(node *Node) error {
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
	node.Server = transport.HTTPServerNew(addr,
		embeddedRuntimeHandler(node.Core))
	lifetime, cancel := context.WithCancel(context.Background())
	node.Cancel = cancel
	task := ListenerTask{Listener: opened.Value, Node: node, Context: lifetime}
	node.Workers.Add(2)
	embeddedRuntimeSpawn(embeddedRuntimeRunServer, task)
	embeddedRuntimeSpawn(embeddedRuntimeRunMesh, task)
	return nil
}

func embeddedRuntimeSuspendNode(node *Node) {
	if node.Server == nil {
		return
	}
	node.Cancel()
	_ = transport.HTTPServerClose(node.Server)
	node.Workers.Wait()
	node.Server = nil
}

func embeddedRuntimeOpenNode(root string, lease *os.File) StartResult {
	settings := embeddedProfileConfiguration(root)
	if settings.Error != nil {
		return StartResult{Error: settings.Error}
	}
	opened := embeddedOpen(settings.Value)
	if opened.Error != nil {
		return StartResult{Error: opened.Error}
	}
	var arguments []any
	journal := dbutil.Exec(opened.Value.Store.Database,
		context.Background(), "PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL", arguments)
	if journal.Error != nil {
		_ = embeddedClose(opened.Value)
		return StartResult{Error: journal.Error}
	}
	err := embeddedProfileChmodPrivate(settings.Value.DBPath)
	if err != nil {
		_ = embeddedClose(opened.Value)
		return StartResult{Error: err}
	}
	node := new(Node)
	node.Root = root
	node.Core = opened.Value
	node.References = 1
	node.Lease = lease
	err = embeddedRuntimeResumeNode(node)
	if err != nil {
		_ = embeddedClose(node.Core)
		return StartResult{Error: err}
	}
	nextHandle++
	if nodes == nil {
		nodes = make(map[int64]*Node)
	}
	nodes[nextHandle] = node
	if roots == nil {
		roots = make(map[string]int64)
	}
	roots[root] = nextHandle
	return StartResult{Value: nextHandle}
}

func EmbeddedStart(root string) StartResult {
	stateLock.Lock()
	defer stateLock.Unlock()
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
		_ = embeddedProfileClose(lock.Value)
	}
	return result
}

func EmbeddedStop(handle int64) bool {
	stateLock.Lock()
	defer stateLock.Unlock()
	node := nodes[handle]
	if node == nil {
		return false
	}
	node.References--
	if node.References == 0 {
		embeddedRuntimeSuspendNode(node)
		_ = embeddedClose(node.Core)
		_ = embeddedProfileClose(node.Lease)
		delete(roots,
			node.Root,
		)
		delete(nodes,
			handle,
		)
	}
	return true
}

func EmbeddedSuspend(handle int64) bool {
	stateLock.Lock()
	defer stateLock.Unlock()
	node := nodes[handle]
	if node == nil {
		return false
	}
	embeddedRuntimeSuspendNode(node)
	return true
}

func EmbeddedResume(handle int64) bool {
	stateLock.Lock()
	defer stateLock.Unlock()
	node := nodes[handle]
	return node != nil && (embeddedRuntimeResumeNode(node) == nil)
}

func embeddedRuntimeLookup(handle int64) *Node {
	stateLock.Lock()
	defer stateLock.Unlock()
	return nodes[handle]
}

func embeddedRuntimeRequest(handle int64, method string, route string, data string) wire.JSONResult {
	if !strings.HasPrefix(route, "/") || strings.Contains(route, "://") || len(data) > 1048576 {
		return wire.JSONResult{Error: errors.New("invalid embedded request")}
	}
	stateLock.Lock()
	defer stateLock.Unlock()
	node := nodes[handle]
	if node == nil {
		return wire.JSONResult{Error: errors.New("unknown embedded node")}
	}
	address := [2]string{"http://127.0.0.1", route}
	var requestBody = strings.NewReader(data)
	request := netutil.HTTPNewRequest(context.Background(), method, strings.Join(address[:2:2], ""), io.Reader(requestBody))
	if request.Error != nil {
		return wire.JSONResult{Error: request.Error}
	}
	embeddedRuntimeSetRemoteAddress(request.Value, "127.0.0.1:1")
	headers := request.Value.Header
	headers.Set("Content-Type", "application/json")
	headers.Set("X-Mesh-Admin", node.Core.Server.Cfg.AdminToken)
	recorder := httptest.NewRecorder()
	embeddedRuntimeHandler(node.Core).ServeHTTP(http.ResponseWriter(recorder), request.Value)
	response := recorder.Result()
	body := response.Body
	defer dbutil.IgnoreCleanupError(body.Close)
	encoded := transport.ReadAll(io.LimitReader(io.Reader(body), 1048576))
	if encoded.Error != nil {
		return wire.JSONResult{Error: encoded.Error}
	}
	payload := encoded.Value
	if !json.Valid(payload) {
		quoted := wire.MarshalJSON(string(payload))
		if quoted.Error != nil {
			return quoted
		}
		payload = quoted.Value
	}
	var reply Reply
	reply.Status = response.StatusCode
	reply.Body = json.RawMessage(payload)
	return wire.MarshalJSON(reply)
}

func EmbeddedResponseCapacityAllowed(capacity int64) bool {
	return capacity >= 1 && capacity <= 2097152
}

func EmbeddedWriteRequest(handle int64, method string, route string, data string, output []byte) int32 {
	if !EmbeddedResponseCapacityAllowed(int64(len(output))) {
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
