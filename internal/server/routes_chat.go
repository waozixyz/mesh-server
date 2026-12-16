package server

import "net/http"

func (server *Server) registerChat(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/lumi/transcribe", server.handleVoiceTranscription)
	mux.HandleFunc("POST /api/v1/chat/completions", server.handleChat)
	mux.HandleFunc("POST /api/v1/lumi/developer", server.handleLumiDeveloper)
	mux.HandleFunc("GET /api/v1/admin/lumi/developer", server.readLumiDeveloper)
	mux.HandleFunc("POST /api/v1/admin/lumi/developer", server.finishLumiDeveloper)
	mux.HandleFunc("POST /api/v1/chat/spelling", server.handleSpelling)
	mux.HandleFunc("POST /api/v1/chat/habit-icons", server.handleHabitIcons)
	mux.HandleFunc("POST /api/v1/lumi/telegram/link", server.handleLumiLink)
	mux.HandleFunc("DELETE /api/v1/lumi/telegram/link", server.handleLumiUnlink)
	mux.HandleFunc("GET /api/v1/lumi/telegram/updates", server.handleLumiPoll)
	mux.HandleFunc("POST /api/v1/lumi/telegram/ack", server.handleLumiAck)
	mux.HandleFunc("POST /api/v1/lumi/telegram/messages", server.handleLumiPublish)
	mux.HandleFunc("POST /api/v1/lumi/telegram/webhook", server.handleLumiWebhook)
	mux.HandleFunc("POST /api/v1/feedback", server.handleFeedbackSubmit)
	mux.HandleFunc("GET /api/v1/feedback", server.handleFeedbackList)
	mux.HandleFunc("GET /api/v1/admin/feedback", server.handleFeedbackInbox)
	mux.HandleFunc("GET /api/v1/admin/feedback/telegram/media/{id}", func(writer http.ResponseWriter, request *http.Request) {
		lumiFeedbackMedia(serverChatService(server), writer, request)
	})
	mux.HandleFunc("POST /api/v1/admin/feedback/reply", server.handleFeedbackReply)
}

func serverChatService(server *Server) ChatService {
	var result ChatService
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	return result
}

func (server *Server) handleChat(writer http.ResponseWriter, request *http.Request) {
	chatComplete(serverChatService(server), writer, request)
}

func (server *Server) handleLumiDeveloper(writer http.ResponseWriter, request *http.Request) {
	lumiDeveloperAccount(serverChatService(server), writer, request)
}

func (server *Server) readLumiDeveloper(writer http.ResponseWriter, request *http.Request) {
	lumiDeveloperWork(serverChatService(server),
		writer, request, false)
}

func (server *Server) finishLumiDeveloper(writer http.ResponseWriter, request *http.Request) {
	lumiDeveloperWork(serverChatService(server),
		writer, request, true)
}

func (server *Server) handleSpelling(writer http.ResponseWriter, request *http.Request) {
	chatSpelling(serverChatService(server), writer, request)
}

func (server *Server) handleHabitIcons(writer http.ResponseWriter, request *http.Request) {
	chatHabitIcons(serverChatService(server), writer, request)
}

func (server *Server) handleFeedbackSubmit(writer http.ResponseWriter, request *http.Request) {
	feedbackHTTPSubmit(serverChatService(server), writer, request)
}

func (server *Server) handleFeedbackList(writer http.ResponseWriter, request *http.Request) {
	feedbackHTTPList(serverChatService(server),
		writer, request, false)
}

func (server *Server) handleFeedbackInbox(writer http.ResponseWriter, request *http.Request) {
	feedbackHTTPList(serverChatService(server),
		writer, request, true)
}

func (server *Server) handleFeedbackReply(writer http.ResponseWriter, request *http.Request) {
	feedbackHTTPReply(serverChatService(server), writer, request)
}

func (server *Server) handleLumiLink(writer http.ResponseWriter, request *http.Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "link")
}

func (server *Server) handleLumiUnlink(writer http.ResponseWriter, request *http.Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "unlink")
}

func (server *Server) handleLumiPoll(writer http.ResponseWriter, request *http.Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "poll")
}

func (server *Server) handleLumiAck(writer http.ResponseWriter, request *http.Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "ack")
}

func (server *Server) handleLumiPublish(writer http.ResponseWriter, request *http.Request) {
	lumiTelegramAccount(serverChatService(server), writer, request, "publish")
}

func (server *Server) handleLumiWebhook(writer http.ResponseWriter, request *http.Request) {
	lumiTelegramWebhook(serverChatService(server), serverTelegramEntries(server), writer, request)
}
