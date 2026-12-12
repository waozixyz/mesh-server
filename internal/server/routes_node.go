package server

import "net/http"

func (server *Server) registerNode(mux *http.ServeMux) {
	mux.HandleFunc("GET /", server.handleDocs)
	mux.HandleFunc("GET /openapi.json", server.handleOpenAPI)
	mux.HandleFunc("GET /healthz", server.handleHealth)
	mux.HandleFunc("GET /readyz", server.handleReady)
	mux.HandleFunc("GET /api/v1/node", server.handleNodeInfo)
	mux.HandleFunc("POST /api/v1/node/pairing/invites", server.handleTrustHTTPCreateInvite)
	mux.HandleFunc("POST /api/v1/node/pairing/accept", server.handleTrustHTTPAcceptInvite)
	mux.HandleFunc("POST /api/v1/node/pairing/complete", server.handleTrustHTTPCompletePairing)
	mux.HandleFunc("GET /api/v1/node/peers", server.handleTrustHTTPListPeers)
	mux.HandleFunc("POST /api/v1/namespaces", server.handleTrustHTTPCreateSpace)
	mux.HandleFunc("POST /api/v1/namespaces/claims", server.handleTrustHTTPRegisterName)
	mux.HandleFunc("GET /api/v1/namespaces/resolve", server.handleTrustHTTPResolveName)
	mux.HandleFunc("POST /api/v1/node/mesh/export", server.handleMeshExport)
	mux.HandleFunc("POST /api/v1/node/mesh/import", server.handleMeshImport)
	mux.HandleFunc("GET /metrics", server.handleMetrics)
}

func (server *Server) handleDocs(writer http.ResponseWriter, request *http.Request) {
	docsHandle(writer, request, server.Cfg.DBPath, server.publicStats)
}

func (server *Server) handleOpenAPI(writer http.ResponseWriter, request *http.Request) {
	docsOpenAPI(writer, request)
}

func (server *Server) handleTrustHTTPCreateInvite(writer http.ResponseWriter, request *http.Request) {
	trustHTTPCreateInvite(server.trust(), writer, request)
}

func (server *Server) handleTrustHTTPAcceptInvite(writer http.ResponseWriter, request *http.Request) {
	trustHTTPAcceptInvite(server.trust(), writer, request)
}

func (server *Server) handleTrustHTTPCompletePairing(writer http.ResponseWriter, request *http.Request) {
	trustHTTPCompletePairing(server.trust(), writer, request)
}

func (server *Server) handleTrustHTTPListPeers(writer http.ResponseWriter, request *http.Request) {
	trustHTTPListPeers(server.trust(), writer, request)
}

func (server *Server) handleTrustHTTPCreateSpace(writer http.ResponseWriter, request *http.Request) {
	trustHTTPCreateSpace(server.trust(), writer, request)
}

func (server *Server) handleTrustHTTPRegisterName(writer http.ResponseWriter, request *http.Request) {
	trustHTTPRegisterName(server.trust(), writer, request)
}

func (server *Server) handleTrustHTTPResolveName(writer http.ResponseWriter, request *http.Request) {
	trustHTTPResolveName(server.trust(), writer, request)
}

func (server *Server) handleMeshExport(writer http.ResponseWriter, request *http.Request) {
	meshExport(server.mesh(), writer, request)
}

func (server *Server) handleMeshImport(writer http.ResponseWriter, request *http.Request) {
	meshImport(server.mesh(), writer, request)
}

func (server *Server) handleHealth(writer http.ResponseWriter, request *http.Request) {
	operationalHTTPHealth(writer, request)
}

func (server *Server) handleReady(writer http.ResponseWriter, request *http.Request) {
	operationalHTTPReady(server.operations(), writer, request)
}

func (server *Server) handleNodeInfo(writer http.ResponseWriter, request *http.Request) {
	operationalHTTPNode(server.operations(), writer, request)
}

func (server *Server) handleMetrics(writer http.ResponseWriter, request *http.Request) {
	operationalHTTPMetrics(server.operations(), writer, request)
}
