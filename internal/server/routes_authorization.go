package server

import "net/http"

func (server *Server) registerAuthorization(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/authorization/requests", server.handleAuthorizationRequest)
	mux.HandleFunc("POST /api/v1/authorization/rendezvous", server.handleAuthorizationStatus)
	mux.HandleFunc("POST /api/v1/authorization/cancel", server.handleAuthorizationCancel)
	mux.HandleFunc("POST /api/v1/authorization/claim", server.handleAuthorizationClaim)
	mux.HandleFunc("POST /api/v1/authorization/approve", server.handleAuthorizationApprove)
	mux.HandleFunc("POST /api/v1/authorization/revoke", server.handleAuthorizationRevoke)
	mux.HandleFunc("POST /api/v1/authorization/challenge", server.handleAuthorizationChallenge)
	mux.HandleFunc("POST /api/v1/authorization/session", server.handleAuthorizationSession)
	mux.HandleFunc("POST /api/v1/delegated/sync", server.handleDelegatedSync)
	mux.HandleFunc("GET /api/v1/delegated/ws", server.handleDelegatedSocket)
}

func serverAuthorizations(server *Server) Authorizations {
	var result Authorizations
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Verify = server.verify
	result.Replay = errSignedTxReplay
	result.NodeID = server.Node.ID
	result.Limiter = server.Limiter
	return result
}

func (server *Server) handleAuthorizationRequest(writer http.ResponseWriter, request *http.Request) {
	authorizationHTTPCreateRequest(serverAuthorizations(server), writer, request)
}

func (server *Server) handleAuthorizationStatus(writer http.ResponseWriter, request *http.Request) {
	authorizationHTTPRendezvousStatus(serverAuthorizations(server),
		writer, request, false)
}

func (server *Server) handleAuthorizationCancel(writer http.ResponseWriter, request *http.Request) {
	authorizationHTTPRendezvousStatus(serverAuthorizations(server),
		writer, request, true)
}

func (server *Server) handleAuthorizationClaim(writer http.ResponseWriter, request *http.Request) {
	authorizationHTTPClaim(serverAuthorizations(server), writer, request)
}

func (server *Server) handleAuthorizationApprove(writer http.ResponseWriter, request *http.Request) {
	authorizationHTTPApprove(serverAuthorizations(server), writer, request)
}

func (server *Server) handleAuthorizationRevoke(writer http.ResponseWriter, request *http.Request) {
	authorizationHTTPRevoke(serverAuthorizations(server), writer, request)
}

func (server *Server) handleAuthorizationChallenge(writer http.ResponseWriter, request *http.Request) {
	authorizationHTTPChallenge(serverAuthorizations(server), writer, request)
}

func (server *Server) handleAuthorizationSession(writer http.ResponseWriter, request *http.Request) {
	authorizationHTTPIssueSession(serverAuthorizations(server), writer, request)
}

func (server *Server) handleDelegatedSync(writer http.ResponseWriter, request *http.Request) {
	delegatedSyncHandle(serverAuthorizations(server), writer, request)
}

func (server *Server) handleDelegatedSocket(writer http.ResponseWriter, request *http.Request) {
	delegatedWsHandle(serverAuthorizations(server), writer, request)
}
