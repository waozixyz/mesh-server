package main

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Handler = http.Handler

type Middleware struct {
	Next    Handler
	Metrics **ServerMetrics
}

type CapturedWriter struct {
	Writer ResponseWriter
	Status int
}

type middlewareWriteResult struct {
	Count int
	Error Error
}

type UrlUserinfo = url.Userinfo

type middlewareHijackerResult struct {
	Value   HttpHijacker
	Present bool
}

type middlewareFinishCallback func(*CapturedWriter, **ServerMetrics, *Request, Time)

func middlewareFinishAtReturn(Callback middlewareFinishCallback, Writer *CapturedWriter, Counters **ServerMetrics, Request *Request, Start Time) {
	Callback(Writer, Counters, Request, Start)
}

func middlewareWriteRaw(Writer ResponseWriter, Bytes []byte) middlewareWriteResult {
	var result middlewareWriteResult
	result.Count, result.Error = Writer.Write(Bytes)
	return result
}

func middlewareAsHijacker(Value any) middlewareHijackerResult {
	var result middlewareHijackerResult
	result.Value, result.Present = Value.(HttpHijacker)
	return result
}

func middlewareHijackRaw(Hijacker HttpHijacker) AcceptedSocket {
	var result AcceptedSocket
	result.Connection, result.Buffer, result.Error = Hijacker.Hijack()
	return result
}

func middlewareRawQuery(Value *URL) string {
	return Value.RawQuery
}

func middlewareFragment(Value *URL) string {
	return Value.Fragment
}

func middlewareUser(Value *URL) *UrlUserinfo {
	return Value.User
}

func middlewareRequestPattern(Request *Request) string {
	return Request.Pattern
}

func middlewareFinish(writer *CapturedWriter, counters **ServerMetrics, request *Request, start Time) {
	status := writer.Status
	if status == 0 {
		status = 200
	}
	route := metricsRouteLabel(urlPath(httpRequestURL(request)), middlewareRequestPattern(request))
	metricsRecordHTTP(*(counters),
		httpMethod(request), route, status, time.Since(start))
}

func middlewareNew(counters **ServerMetrics, next Handler) Handler {
	middleware := new(Middleware)
	middleware.Next = next
	middleware.Metrics = counters
	return Handler(middleware)
}

func middlewareHeader(writer *CapturedWriter) HttpHeader {
	return httpResponseHeaders(writer.Writer)
}

func (receiver *CapturedWriter) Header() HttpHeader {
	return middlewareHeader(receiver)
}

func middlewareWriteHeader(writer *CapturedWriter, status int) {
	writer.Status = status
	httpWriteHeader(writer.Writer, status)
}

func (receiver *CapturedWriter) WriteHeader(argument1 int) {
	middlewareWriteHeader(receiver, argument1)
}

func middlewareWrite(writer *CapturedWriter, bytes []byte) middlewareWriteResult {
	if writer.Status == 0 {
		writer.Status = 200
	}
	return middlewareWriteRaw(writer.Writer, bytes)
}

func (receiver *CapturedWriter) Write(argument1 []byte) (int, Error) {
	result := middlewareWrite(receiver, argument1)
	return result.Count, result.Error
}

func middlewareUnwrap(writer *CapturedWriter) ResponseWriter {
	return writer.Writer
}

func (receiver *CapturedWriter) Unwrap() ResponseWriter {
	return middlewareUnwrap(receiver)
}

func middlewareHijack(writer *CapturedWriter) AcceptedSocket {
	hijacker := middlewareAsHijacker(any(writer.Writer))
	if !hijacker.Present {
		var result AcceptedSocket
		result.Error = errorsNew("hijack unsupported")
		return result
	}
	if writer.Status == 0 {
		writer.Status = 101
	}
	return middlewareHijackRaw(hijacker.Value)
}

func (receiver *CapturedWriter) Hijack() (NetConn, *BufferedConnection, Error) {
	result := middlewareHijack(receiver)
	return result.Connection, result.Buffer, result.Error
}

func middlewareServeHTTP(middleware *Middleware, output ResponseWriter, request *Request) {
	start := timeNow()
	writer := new(CapturedWriter)
	writer.Writer = output
	defer middlewareFinishAtReturn(middlewareFinish, writer, middleware.Metrics, request, start)
	httpSetHeader(middlewareHeader(writer), "X-Content-Type-Options", "nosniff")
	httpSetHeader(middlewareHeader(writer), "Cache-Control", "no-store")
	origin := middlewareAllowedOrigin(wireHeadersValue(httpHeaders(request), "Origin"))
	if origin != "" {
		httpSetHeader(middlewareHeader(writer), "Access-Control-Allow-Origin", origin)
		httpSetHeader(middlewareHeader(writer), "Vary", "Origin")
	}
	httpSetHeader(middlewareHeader(writer), "Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	value_1 := "Authorization, Content-Type, Content-Encoding, X-Mesh-User, X-Mesh-Signature, X-Mesh-Tx, X-Mesh-Delegate, X-Mesh-Client, X-Mesh-Since-Version, X-Mesh-Limit, X-Mesh-Admin, X-Ksync-User, X-Ksync-Signature, X-Ksync-Client, X-Ksync-Since-Version, X-Ksync-Limit, X-Ksync-Admin, X-Inbe-User, X-Inbe-Signature, X-Daochi-User, X-Daochi-Signature, X-Daochi-Tx, X-Daochi-Delegate, X-Daochi-Client, X-Daochi-Since-Version, X-Daochi-Limit, X-Daochi-Admin"
	httpSetHeader(middlewareHeader(writer), "Access-Control-Allow-Headers", value_1)
	if httpMethod(request) == "OPTIONS" {
		middlewareWriteHeader(writer, 204)
		return
	}
	if mux, ok := middleware.Next.(*http.ServeMux); ok && methodNotAllowed(mux, writer, request) {
		return
	}
	middleware.Next.ServeHTTP(writer, request)
}

func (receiver *Middleware) ServeHTTP(argument1 ResponseWriter, argument2 *Request) {
	middlewareServeHTTP(receiver, argument1, argument2)
}

// The documentation handler matches GET /, including unknown paths. A more
// specific API route takes precedence even when the method is unsupported.
func methodNotAllowed(mux *http.ServeMux, w http.ResponseWriter, r *http.Request) bool {
	if _, pattern := mux.Handler(r); pattern != "" && pattern != "GET /" {
		return false
	}
	path := r.URL.Path
	if path == "/" || path == "/api/v1/account" || strings.HasSuffix(path, "/ws") {
		return false
	}
	var allowed []string
	probe := *r
	for _, method := range []string{"DELETE", "GET", "PATCH", "POST", "PUT"} {
		probe.Method = method
		if _, pattern := mux.Handler(&probe); pattern != "" && pattern != "GET /" && strings.HasPrefix(pattern, method+" ") && pattern != method+" "+path+"/" {
			allowed = append(allowed, method)
			if method == "GET" {
				allowed = append(allowed, "HEAD")
			}
		}
	}
	if len(allowed) == 0 {
		return false
	}
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	if strings.HasPrefix(path, "/api/v1/telegram/") || strings.HasPrefix(path, "/api/v1/tokens/purchases/telegram/") {
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	} else {
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
	return true
}

func middlewareAllowedOrigin(origin string) string {
	parsed := urlParse(origin)
	if parsed.Error != nil {
		return ""
	}
	value := parsed.Value
	if urlScheme(value) == "" || urlHost(value) == "" || urlPath(value) != "" || middlewareRawQuery(value) != "" || middlewareFragment(value) != "" || (middlewareUser(value) !=
		nil) {
		return ""
	}
	if origin == "https://mesh-bew.pages.dev" || origin == "https://mesh.ziran-lang.org" || origin == "https://inbe.waozi.xyz" || origin == "https://innerbreeze.org" || origin == "https://uku.waozi.xyz" || origin == "https://shovey.waozi.xyz" || origin == "https://wurm.waozi.xyz" || origin == "https://dew.waozi.xyz" || origin == "https://arcade.waozi.xyz" || origin == "https://entity.waozi.xyz" || origin == "https://jungle.waozi.xyz" || origin == "https://dejungle.si" || origin == "https://waozi.xyz" {
		return origin
	}
	if urlScheme(value) == "chrome-extension" && middlewareValidExtensionID(urlHost(value)) {
		return origin
	}
	if urlScheme(value) != "http" {
		return ""
	}
	host := value.Hostname()
	if host == "localhost" || host == "127.0.0.1" || host == "0.0.0.0" || host == "::1" {
		return origin
	}
	return ""
}

func middlewareValidExtensionID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if octet < 97 || octet > 112 {
			return false
		}
	}
	return true
}
