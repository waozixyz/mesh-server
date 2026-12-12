package main

func serverRegisterTelegram(mux *Mux, server *Server) {
	serverRoute(mux, "GET /api/v1/telegram/environment", server, serverHandleTelegramEnvironment)
	serverRoute(mux, "POST /api/v1/telegram/entry", server, serverHandleTelegramEntry)
	serverRoute(mux, "POST /api/v1/telegram/entry/verify", server, serverHandleTelegramEntryVerify)
	serverRoute(mux, "POST /api/v1/telegram/entry/status", server, serverHandleTelegramEntryStatus)
	serverRoute(mux, "POST /api/v1/telegram/entry/rendezvous", server, serverHandleTelegramEntryRendezvous)
	serverRoute(mux, "POST /api/v1/telegram/entry/cancel", server, serverHandleTelegramEntryCancel)
	serverRoute(mux, "POST /api/v1/telegram/account/bind", server, serverHandleTelegramAccountBind)
	serverRoute(mux, "POST /api/v1/telegram/launch", server, serverHandleTelegramLaunch)
}

func serverHandleTelegramLaunch(server *Server, writer ResponseWriter, request *Request) {
	telegramStarsLaunch(serverTelegramStars(server), writer, request)
}

func serverTelegramEntries(server *Server) AccountEntries {
	var result AccountEntries
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Verify = serverBindVerifier(serverVerify, server)
	result.Replay = errSignedTxReplay
	result.NodeID = serverRetainPath(server.Node.ID)
	result.Limiter = server.Limiter
	return result
}

func serverHandleTelegramEnvironment(server *Server, writer ResponseWriter, request *Request) {
	telegramAccountEntryEnvironment(serverTelegramEntries(server), writer, request)
}

func serverHandleTelegramEntry(server *Server, writer ResponseWriter, request *Request) {
	telegramAccountEntryEntryInfo(serverTelegramEntries(server), writer, request)
}

func serverTelegramBindingSchema(server *Server, writer ResponseWriter, request *Request) bool {
	if !lumiTelegramSchema(serverChatService(server), request) {
		responseError(writer, 503, "Telegram binding unavailable")
		return false
	}
	return true
}

func serverHandleTelegramEntryVerify(server *Server, writer ResponseWriter, request *Request) {
	if serverTelegramBindingSchema(server, writer, request) {
		telegramAccountEntryVerify(serverTelegramEntries(server), writer, request)
	}
}

func serverHandleTelegramEntryStatus(server *Server, writer ResponseWriter, request *Request) {
	if serverTelegramBindingSchema(server, writer, request) {
		telegramAccountEntryStatus(serverTelegramEntries(server), writer, request)
	}
}

func serverHandleTelegramEntryRendezvous(server *Server, writer ResponseWriter, request *Request) {
	if serverTelegramBindingSchema(server, writer, request) {
		telegramAccountEntryRendezvous(serverTelegramEntries(server), writer, request)
	}
}

func serverHandleTelegramEntryCancel(server *Server, writer ResponseWriter, request *Request) {
	telegramAccountEntryCancel(serverTelegramEntries(server), writer, request)
}

func serverHandleTelegramAccountBind(server *Server, writer ResponseWriter, request *Request) {
	if serverTelegramBindingSchema(server, writer, request) {
		telegramAccountEntryBind(serverTelegramEntries(server), writer, request)
	}
}
