package main

func serverRegisterChat(mux *Mux, server *Server) {
	serverRoute(mux, "POST /api/v1/chat/completions", server, serverHandleChat)
	serverRoute(mux, "POST /api/v1/lumi/developer", server, serverHandleLumiDeveloper)
	serverRoute(mux, "GET /api/v1/admin/lumi/developer", server, serverReadLumiDeveloper)
	serverRoute(mux, "POST /api/v1/admin/lumi/developer", server, serverFinishLumiDeveloper)
	serverRoute(mux, "POST /api/v1/chat/spelling", server, serverHandleSpelling)
	serverRoute(mux, "POST /api/v1/chat/habit-icons", server, serverHandleHabitIcons)
	serverRoute(mux, "POST /api/v1/lumi/telegram/link", server, serverHandleLumiLink)
	serverRoute(mux, "DELETE /api/v1/lumi/telegram/link", server, serverHandleLumiUnlink)
	serverRoute(mux, "GET /api/v1/lumi/telegram/updates", server, serverHandleLumiPoll)
	serverRoute(mux, "POST /api/v1/lumi/telegram/ack", server, serverHandleLumiAck)
	serverRoute(mux, "POST /api/v1/lumi/telegram/messages", server, serverHandleLumiPublish)
	serverRoute(mux, "POST /api/v1/lumi/telegram/webhook", server, serverHandleLumiWebhook)
	serverRoute(mux, "POST /api/v1/feedback", server, serverHandleFeedbackSubmit)
	serverRoute(mux, "GET /api/v1/feedback", server, serverHandleFeedbackList)
	serverRoute(mux, "GET /api/v1/admin/feedback", server, serverHandleFeedbackInbox)
	serverRoute(mux, "POST /api/v1/admin/feedback/reply", server, serverHandleFeedbackReply)
}

func serverChatService(server *Server) chatChat {
	var result chatChat
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	return result
}

func serverHandleChat(server *Server, writer ResponseWriter, request *Request) {
	chatComplete(serverChatService(server), writer, request)
}

func serverHandleLumiDeveloper(server *Server, writer ResponseWriter, request *Request) {
	lumiDeveloperAccount(serverChatService(server), writer, request)
}

func serverReadLumiDeveloper(server *Server, writer ResponseWriter, request *Request) {
	lumiDeveloperWork(serverChatService(server),
		writer, request, false)
}

func serverFinishLumiDeveloper(server *Server, writer ResponseWriter, request *Request) {
	lumiDeveloperWork(serverChatService(server),
		writer, request, true)
}

func serverHandleSpelling(server *Server, writer ResponseWriter, request *Request) {
	chatSpelling(serverChatService(server), writer, request)
}

func serverHandleHabitIcons(server *Server, writer ResponseWriter, request *Request) {
	chatHabitIcons(serverChatService(server), writer, request)
}

func serverHandleFeedbackSubmit(server *Server, writer ResponseWriter, request *Request) {
	feedbackHttpSubmit(serverChatService(server), writer, request)
}

func serverHandleFeedbackList(server *Server, writer ResponseWriter, request *Request) {
	feedbackHttpList(serverChatService(server),
		writer, request, false)
}

func serverHandleFeedbackInbox(server *Server, writer ResponseWriter, request *Request) {
	feedbackHttpList(serverChatService(server),
		writer, request, true)
}

func serverHandleFeedbackReply(server *Server, writer ResponseWriter, request *Request) {
	feedbackHttpReply(serverChatService(server), writer, request)
}

func serverHandleLumiLink(server *Server, writer ResponseWriter, request *Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "link")
}

func serverHandleLumiUnlink(server *Server, writer ResponseWriter, request *Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "unlink")
}

func serverHandleLumiPoll(server *Server, writer ResponseWriter, request *Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "poll")
}

func serverHandleLumiAck(server *Server, writer ResponseWriter, request *Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "ack")
}

func serverHandleLumiPublish(server *Server, writer ResponseWriter, request *Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "publish")
}

func serverHandleLumiWebhook(server *Server, writer ResponseWriter, request *Request) {
	lumiTelegramWebhook(serverChatService(server), serverTelegramEntries(server), writer, request)
}
