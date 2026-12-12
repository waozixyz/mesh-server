package main

func serverRegisterAuthorization(mux *Mux, server *Server) {
	serverRoute(mux, "POST /api/v1/authorization/requests", server, serverHandleAuthorizationRequest)
	serverRoute(mux, "POST /api/v1/authorization/rendezvous", server, serverHandleAuthorizationStatus)
	serverRoute(mux, "POST /api/v1/authorization/cancel", server, serverHandleAuthorizationCancel)
	serverRoute(mux, "POST /api/v1/authorization/claim", server, serverHandleAuthorizationClaim)
	serverRoute(mux, "POST /api/v1/authorization/approve", server, serverHandleAuthorizationApprove)
	serverRoute(mux, "POST /api/v1/authorization/revoke", server, serverHandleAuthorizationRevoke)
	serverRoute(mux, "POST /api/v1/authorization/challenge", server, serverHandleAuthorizationChallenge)
	serverRoute(mux, "POST /api/v1/authorization/session", server, serverHandleAuthorizationSession)
	serverRoute(mux, "POST /api/v1/delegated/sync", server, serverHandleDelegatedSync)
	serverRoute(mux, "GET /api/v1/delegated/ws", server, serverHandleDelegatedSocket)
}

func serverAuthorizations(server *Server) Authorizations {
	var result Authorizations
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Verify = serverBindVerifier(serverVerify, server)
	result.Replay = errSignedTxReplay
	result.NodeID = serverRetainPath(server.Node.ID)
	result.Limiter = server.Limiter
	return result
}

func serverHandleAuthorizationRequest(server *Server, writer ResponseWriter, request *Request) {
	authorizationHttpCreateRequest(serverAuthorizations(server), writer, request)
}

func serverHandleAuthorizationStatus(server *Server, writer ResponseWriter, request *Request) {
	authorizationHttpRendezvousStatus(serverAuthorizations(server),
		writer, request, false)
}

func serverHandleAuthorizationCancel(server *Server, writer ResponseWriter, request *Request) {
	authorizationHttpRendezvousStatus(serverAuthorizations(server),
		writer, request, true)
}

func serverHandleAuthorizationClaim(server *Server, writer ResponseWriter, request *Request) {
	authorizationHttpClaim(serverAuthorizations(server), writer, request)
}

func serverHandleAuthorizationApprove(server *Server, writer ResponseWriter, request *Request) {
	authorizationHttpApprove(serverAuthorizations(server), writer, request)
}

func serverHandleAuthorizationRevoke(server *Server, writer ResponseWriter, request *Request) {
	authorizationHttpRevoke(serverAuthorizations(server), writer, request)
}

func serverHandleAuthorizationChallenge(server *Server, writer ResponseWriter, request *Request) {
	authorizationHttpChallenge(serverAuthorizations(server), writer, request)
}

func serverHandleAuthorizationSession(server *Server, writer ResponseWriter, request *Request) {
	authorizationHttpIssueSession(serverAuthorizations(server), writer, request)
}

func serverHandleDelegatedSync(server *Server, writer ResponseWriter, request *Request) {
	delegatedSyncHandle(serverAuthorizations(server), writer, request)
}

func serverHandleDelegatedSocket(server *Server, writer ResponseWriter, request *Request) {
	delegatedWsHandle(serverAuthorizations(server), writer, request)
}
