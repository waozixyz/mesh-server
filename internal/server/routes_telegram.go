package server

import (
	"net/http"

	"mesh/internal/transport"
)

func (server *Server) registerTelegram(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/telegram/environment", server.handleTelegramEnvironment)
	mux.HandleFunc("POST /api/v1/telegram/entry", server.handleTelegramEntry)
	mux.HandleFunc("POST /api/v1/telegram/entry/verify", server.handleTelegramEntryVerify)
	mux.HandleFunc("POST /api/v1/telegram/entry/status", server.handleTelegramEntryStatus)
	mux.HandleFunc("POST /api/v1/telegram/entry/rendezvous", server.handleTelegramEntryRendezvous)
	mux.HandleFunc("POST /api/v1/telegram/entry/cancel", server.handleTelegramEntryCancel)
	mux.HandleFunc("POST /api/v1/telegram/account/bind", server.handleTelegramAccountBind)
	mux.HandleFunc("POST /api/v1/telegram/launch", server.handleTelegramLaunch)
}

func (server *Server) handleTelegramLaunch(writer http.ResponseWriter, request *http.Request) {
	telegramStarsLaunch(serverTelegramStars(server), writer, request)
}

func serverTelegramEntries(server *Server) AccountEntries {
	var result AccountEntries
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Verify = server.verify
	result.Replay = errSignedTxReplay
	result.NodeID = server.Node.ID
	result.Limiter = server.Limiter
	return result
}

func (server *Server) handleTelegramEnvironment(writer http.ResponseWriter, request *http.Request) {
	telegramAccountEntryEnvironment(serverTelegramEntries(server), writer, request)
}

func (server *Server) handleTelegramEntry(writer http.ResponseWriter, request *http.Request) {
	telegramAccountEntryEntryInfo(serverTelegramEntries(server), writer, request)
}

func serverTelegramBindingSchema(server *Server, writer http.ResponseWriter, request *http.Request) bool {
	if !lumiTelegramSchema(serverChatService(server), request) {
		transport.WriteError(writer, 503, "Telegram binding unavailable")
		return false
	}
	return true
}

func (server *Server) handleTelegramEntryVerify(writer http.ResponseWriter, request *http.Request) {
	if serverTelegramBindingSchema(server, writer, request) {
		telegramAccountEntryVerify(serverTelegramEntries(server), writer, request)
	}
}

func (server *Server) handleTelegramEntryStatus(writer http.ResponseWriter, request *http.Request) {
	if serverTelegramBindingSchema(server, writer, request) {
		telegramAccountEntryStatus(serverTelegramEntries(server), writer, request)
	}
}

func (server *Server) handleTelegramEntryRendezvous(writer http.ResponseWriter, request *http.Request) {
	if serverTelegramBindingSchema(server, writer, request) {
		telegramAccountEntryRendezvous(serverTelegramEntries(server), writer, request)
	}
}

func (server *Server) handleTelegramEntryCancel(writer http.ResponseWriter, request *http.Request) {
	telegramAccountEntryCancel(serverTelegramEntries(server), writer, request)
}

func (server *Server) handleTelegramAccountBind(writer http.ResponseWriter, request *http.Request) {
	if serverTelegramBindingSchema(server, writer, request) {
		telegramAccountEntryBind(serverTelegramEntries(server), writer, request)
	}
}
