package main

func serverRegisterSync(mux *Mux, server *Server) {
	serverRoute(mux, "POST /api/v1/link/put", server, serverHandleDeviceLinkPut)
	serverRoute(mux, "POST /api/v1/link/get", server, serverHandleDeviceLinkGet)
	serverRoute(mux, "POST /api/v1/link/close", server, serverHandleDeviceLinkClose)
	serverRoute(mux, "GET /api/v1/sync/diagnostics", server, serverHandleSyncDiagnostics)
	serverRoute(mux, "GET /api/v1/sync/challenge", server, serverHandleChallenge)
	serverRoute(mux, "GET /api/v1/sync/ws", server, serverHandleSyncWebSocket)
	serverRoute(mux, "POST /api/v1/sync/login", server, serverHandleLogin)
	serverRoute(mux, "POST /api/v1/sync/logout", server, serverHandleLogout)
	serverRoute(mux, "POST /api/v1/sync", server, serverHandleSync)
}

func serverHandleSyncDiagnostics(server *Server, writer ResponseWriter, request *Request) {
	operationalHttpDiagnostics(serverOperations(server), writer, request)
}

func (receiver *Server) handleSyncDiagnostics(argument1 ResponseWriter, argument2 *Request) {
	serverHandleSyncDiagnostics(receiver, argument1, argument2)
}

func serverHandleChallenge(server *Server, writer ResponseWriter, request *Request) {
	accountAccessChallenge(serverAccess(server), writer, request)
}

func (receiver *Server) handleChallenge(argument1 ResponseWriter, argument2 *Request) {
	serverHandleChallenge(receiver, argument1, argument2)
}

func serverHandleSync(server *Server, writer ResponseWriter, request *Request) {
	syncHttpHandle(serverSynchronization(server), writer, request)
}

func (receiver *Server) handleSync(argument1 ResponseWriter, argument2 *Request) {
	serverHandleSync(receiver, argument1, argument2)
}

func serverHandleLogin(server *Server, writer ResponseWriter, request *Request) {
	accountAccessLogin(serverAccess(server), writer, request)
}

func (receiver *Server) handleLogin(argument1 ResponseWriter, argument2 *Request) {
	serverHandleLogin(receiver, argument1, argument2)
}

func serverHandleLogout(server *Server, writer ResponseWriter, request *Request) {
	accountAccessLogout(serverAccess(server), writer, request)
}

func serverHandleSyncWebSocket(server *Server, writer ResponseWriter, request *Request) {
	syncWsHandle(serverSyncSocket(server), writer, request)
}

func serverHandleDeviceLinkPut(server *Server, writer ResponseWriter, request *Request) {
	_ = server
	deviceLinkPut(writer, request)
}

func serverHandleDeviceLinkGet(server *Server, writer ResponseWriter, request *Request) {
	_ = server
	deviceLinkGet(writer, request)
}

func serverHandleDeviceLinkClose(server *Server, writer ResponseWriter, request *Request) {
	_ = server
	deviceLinkClose(writer, request)
}
