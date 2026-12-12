package main

func serverRegisterNode(mux *Mux, server *Server) {
	serverRoute(mux, "GET /", server, serverHandleDocs)
	serverRoute(mux, "GET /openapi.json", server, serverHandleOpenAPI)
	serverRoute(mux, "GET /healthz", server, serverHandleHealth)
	serverRoute(mux, "GET /readyz", server, serverHandleReady)
	serverRoute(mux, "GET /api/v1/node", server, serverHandleNodeInfo)
	serverRoute(mux, "POST /api/v1/node/pairing/invites", server, serverHandleTrustHttpCreateInvite)
	serverRoute(mux, "POST /api/v1/node/pairing/accept", server, serverHandleTrustHttpAcceptInvite)
	serverRoute(mux, "POST /api/v1/node/pairing/complete", server, serverHandleTrustHttpCompletePairing)
	serverRoute(mux, "GET /api/v1/node/peers", server, serverHandleTrustHttpListPeers)
	serverRoute(mux, "POST /api/v1/namespaces", server, serverHandleTrustHttpCreateSpace)
	serverRoute(mux, "POST /api/v1/namespaces/claims", server, serverHandleTrustHttpRegisterName)
	serverRoute(mux, "GET /api/v1/namespaces/resolve", server, serverHandleTrustHttpResolveName)
	serverRoute(mux, "POST /api/v1/node/mesh/export", server, serverHandleMeshExport)
	serverRoute(mux, "POST /api/v1/node/mesh/import", server, serverHandleMeshImport)
	serverRoute(mux, "GET /metrics", server, serverHandleMetrics)
}

func serverHandleDocs(server *Server, writer ResponseWriter, request *Request) {
	docsHandle(writer, request, server.Cfg.DBPath, serverBindStats(serverPublicStats, server))
}

func serverHandleOpenAPI(server *Server, writer ResponseWriter, request *Request) {
	docsOpenAPI(writer, request)
}

func serverHandleTrustHttpCreateInvite(server *Server, writer ResponseWriter, request *Request) {
	trustHttpCreateInvite(serverTrust(server), writer, request)
}

func serverHandleTrustHttpAcceptInvite(server *Server, writer ResponseWriter, request *Request) {
	trustHttpAcceptInvite(serverTrust(server), writer, request)
}

func serverHandleTrustHttpCompletePairing(server *Server, writer ResponseWriter, request *Request) {
	trustHttpCompletePairing(serverTrust(server), writer, request)
}

func serverHandleTrustHttpListPeers(server *Server, writer ResponseWriter, request *Request) {
	trustHttpListPeers(serverTrust(server), writer, request)
}

func serverHandleTrustHttpCreateSpace(server *Server, writer ResponseWriter, request *Request) {
	trustHttpCreateSpace(serverTrust(server), writer, request)
}

func serverHandleTrustHttpRegisterName(server *Server, writer ResponseWriter, request *Request) {
	trustHttpRegisterName(serverTrust(server), writer, request)
}

func serverHandleTrustHttpResolveName(server *Server, writer ResponseWriter, request *Request) {
	trustHttpResolveName(serverTrust(server), writer, request)
}

func serverHandleMeshExport(server *Server, writer ResponseWriter, request *Request) {
	meshExport(serverMesh(server), writer, request)
}

func serverHandleMeshImport(server *Server, writer ResponseWriter, request *Request) {
	meshImport(serverMesh(server), writer, request)
}

func serverHandleHealth(server *Server, writer ResponseWriter, request *Request) {
	operationalHttpHealth(writer, request)
}

func (receiver *Server) handleHealth(argument1 ResponseWriter, argument2 *Request) {
	serverHandleHealth(receiver, argument1, argument2)
}

func serverHandleReady(server *Server, writer ResponseWriter, request *Request) {
	operationalHttpReady(serverOperations(server), writer, request)
}

func (receiver *Server) handleReady(argument1 ResponseWriter, argument2 *Request) {
	serverHandleReady(receiver, argument1, argument2)
}

func serverHandleNodeInfo(server *Server, writer ResponseWriter, request *Request) {
	operationalHttpNode(serverOperations(server), writer, request)
}

func (receiver *Server) handleNodeInfo(argument1 ResponseWriter, argument2 *Request) {
	serverHandleNodeInfo(receiver, argument1, argument2)
}

func serverHandleMetrics(server *Server, writer ResponseWriter, request *Request) {
	operationalHttpMetrics(serverOperations(server), writer, request)
}

func (receiver *Server) handleMetrics(argument1 ResponseWriter, argument2 *Request) {
	serverHandleMetrics(receiver, argument1, argument2)
}
