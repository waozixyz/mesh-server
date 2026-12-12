// Package transport handles HTTP middleware, body limits, compression, rate limits
// and WebSocket connections.
package transport

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"mesh/internal/netutil"
	"mesh/internal/wire"
)

type Middleware struct {
	Next    http.Handler
	Metrics **ServerMetrics
}

type CapturedWriter struct {
	Writer http.ResponseWriter
	Status int
}

type middlewareWriteResult struct {
	Count int
	Error error
}

type middlewareHijackerResult struct {
	Value   http.Hijacker
	Present bool
}

func middlewareWriteRaw(writer http.ResponseWriter, bytes []byte) middlewareWriteResult {
	var result middlewareWriteResult
	result.Count, result.Error = writer.Write(bytes)
	return result
}

func middlewareAsHijacker(value any) middlewareHijackerResult {
	var result middlewareHijackerResult
	result.Value, result.Present = value.(http.Hijacker)
	return result
}

func middlewareHijackRaw(hijacker http.Hijacker) AcceptedSocket {
	var result AcceptedSocket
	result.Connection, result.Buffer, result.Error = hijacker.Hijack()
	return result
}

func middlewareFinish(writer *CapturedWriter, counters **ServerMetrics, request *http.Request, start time.Time) {
	status := writer.Status
	if status == 0 {
		status = 200
	}
	route := MetricsRouteLabel(request.URL.Path, request.Pattern)
	MetricsRecordHTTP(*(counters),
		request.Method, route, status, time.Since(start))
}

func NewMiddleware(counters **ServerMetrics, next http.Handler) http.Handler {
	middleware := new(Middleware)
	middleware.Next = next
	middleware.Metrics = counters
	return http.Handler(middleware)
}

func middlewareHeader(writer *CapturedWriter) http.Header {
	return writer.Writer.Header()
}

func (writer *CapturedWriter) Header() http.Header {
	return middlewareHeader(writer)
}

func middlewareWriteHeader(writer *CapturedWriter, status int) {
	writer.Status = status
	writer.Writer.WriteHeader(status)
}

func (writer *CapturedWriter) WriteHeader(status int) {
	middlewareWriteHeader(writer, status)
}

func middlewareWrite(writer *CapturedWriter, bytes []byte) middlewareWriteResult {
	if writer.Status == 0 {
		writer.Status = 200
	}
	return middlewareWriteRaw(writer.Writer, bytes)
}

func (writer *CapturedWriter) Write(bytes []byte) (int, error) {
	result := middlewareWrite(writer, bytes)
	return result.Count, result.Error
}

func middlewareUnwrap(writer *CapturedWriter) http.ResponseWriter {
	return writer.Writer
}

func (writer *CapturedWriter) Unwrap() http.ResponseWriter {
	return middlewareUnwrap(writer)
}

func middlewareHijack(writer *CapturedWriter) AcceptedSocket {
	hijacker := middlewareAsHijacker(any(writer.Writer))
	if !hijacker.Present {
		var result AcceptedSocket
		result.Error = errors.New("hijack unsupported")
		return result
	}
	if writer.Status == 0 {
		writer.Status = 101
	}
	return middlewareHijackRaw(hijacker.Value)
}

func (writer *CapturedWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	result := middlewareHijack(writer)
	return result.Connection, result.Buffer, result.Error
}

func middlewareServeHTTP(middleware *Middleware, output http.ResponseWriter, request *http.Request) {
	start := time.Now()
	writer := new(CapturedWriter)
	writer.Writer = output
	defer middlewareFinish(writer, middleware.Metrics, request, start)
	middlewareHeader(writer).Set("X-Content-Type-Options", "nosniff")
	middlewareHeader(writer).Set("Cache-Control", "no-store")
	origin := MiddlewareAllowedOrigin(wire.HeaderValue(request.Header, "Origin"))
	if origin != "" {
		middlewareHeader(writer).Set("Access-Control-Allow-Origin", origin)
		middlewareHeader(writer).Set("Vary", "Origin")
	}
	middlewareHeader(writer).Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
	middlewareHeader(writer).Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Content-Encoding, X-Mesh-User, X-Mesh-Signature, X-Mesh-Tx, X-Mesh-Delegate, X-Mesh-Client, X-Mesh-Since-Version, X-Mesh-Limit, X-Mesh-Admin, X-Ksync-User, X-Ksync-Signature, X-Ksync-Client, X-Ksync-Since-Version, X-Ksync-Limit, X-Ksync-Admin, X-Inbe-User, X-Inbe-Signature, X-Daochi-User, X-Daochi-Signature, X-Daochi-Tx, X-Daochi-Delegate, X-Daochi-Client, X-Daochi-Since-Version, X-Daochi-Limit, X-Daochi-Admin")
	if request.Method == "OPTIONS" {
		middlewareWriteHeader(writer, 204)
		return
	}
	if mux, ok := middleware.Next.(*http.ServeMux); ok && methodNotAllowed(mux, writer, request) {
		return
	}
	middleware.Next.ServeHTTP(writer, request)
}

func (middleware *Middleware) ServeHTTP(output http.ResponseWriter, request *http.Request) {
	middlewareServeHTTP(middleware, output, request)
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

func MiddlewareAllowedOrigin(origin string) string {
	parsed := netutil.UrlParse(origin)
	if parsed.Error != nil {
		return ""
	}
	value := parsed.Value
	if value.Scheme == "" || value.Host == "" || value.Path != "" || value.RawQuery != "" || value.Fragment != "" || (value.User != nil) {
		return ""
	}
	if origin == "https://mesh-bew.pages.dev" || origin == "https://mesh.ziran-lang.org" || origin == "https://inbe.waozi.xyz" || origin == "https://innerbreeze.org" || origin == "https://uku.waozi.xyz" || origin == "https://shovey.waozi.xyz" || origin == "https://wurm.waozi.xyz" || origin == "https://dew.waozi.xyz" || origin == "https://arcade.waozi.xyz" || origin == "https://entity.waozi.xyz" || origin == "https://jungle.waozi.xyz" || origin == "https://dejungle.si" || origin == "https://waozi.xyz" {
		return origin
	}
	if value.Scheme == "chrome-extension" && MiddlewareValidExtensionID(value.Host) {
		return origin
	}
	if value.Scheme != "http" {
		return ""
	}
	host := value.Hostname()
	if host == "localhost" || host == "127.0.0.1" || host == "0.0.0.0" || host == "::1" {
		return origin
	}
	return ""
}

func MiddlewareValidExtensionID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if octet < 97 || octet > 112 {
			return false
		}
	}
	return true
}
