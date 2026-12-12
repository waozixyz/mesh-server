package server

import "net/http"

func (server *Server) registerSync(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/link/put", server.handleDeviceLinkPut)
	mux.HandleFunc("POST /api/v1/link/get", server.handleDeviceLinkGet)
	mux.HandleFunc("POST /api/v1/link/close", server.handleDeviceLinkClose)
	mux.HandleFunc("GET /api/v1/sync/diagnostics", server.handleSyncDiagnostics)
	mux.HandleFunc("GET /api/v1/sync/challenge", server.handleChallenge)
	mux.HandleFunc("GET /api/v1/sync/ws", server.handleSyncWebSocket)
	mux.HandleFunc("POST /api/v1/sync/login", server.handleLogin)
	mux.HandleFunc("POST /api/v1/sync/logout", server.handleLogout)
	mux.HandleFunc("POST /api/v1/sync", server.handleSync)
}

func (server *Server) handleSyncDiagnostics(writer http.ResponseWriter, request *http.Request) {
	operationalHTTPDiagnostics(server.operations(), writer, request)
}

func (server *Server) handleChallenge(writer http.ResponseWriter, request *http.Request) {
	accountAccessChallenge(server.access(), writer, request)
}

func (server *Server) handleSync(writer http.ResponseWriter, request *http.Request) {
	syncHTTPHandle(server.synchronization(), writer, request)
}

func (server *Server) handleLogin(writer http.ResponseWriter, request *http.Request) {
	accountAccessLogin(server.access(), writer, request)
}

func (server *Server) handleLogout(writer http.ResponseWriter, request *http.Request) {
	accountAccessLogout(server.access(), writer, request)
}

func (server *Server) handleSyncWebSocket(writer http.ResponseWriter, request *http.Request) {
	syncWsHandle(server.syncSocket(), writer, request)
}

func (server *Server) handleDeviceLinkPut(writer http.ResponseWriter, request *http.Request) {
	_ = server
	deviceLinkPut(writer, request)
}

func (server *Server) handleDeviceLinkGet(writer http.ResponseWriter, request *http.Request) {
	_ = server
	deviceLinkGet(writer, request)
}

func (server *Server) handleDeviceLinkClose(writer http.ResponseWriter, request *http.Request) {
	_ = server
	deviceLinkClose(writer, request)
}
