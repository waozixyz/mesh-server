package server

import "net/http"

func (server *Server) registerAccounts(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/account/2fa", server.handleTwoFactor)
	mux.HandleFunc("POST /api/v1/account/2fa/totp/setup", server.handleTwoFactor)
	mux.HandleFunc("POST /api/v1/account/2fa/totp/confirm", server.handleTwoFactor)
	mux.HandleFunc("POST /api/v1/account/2fa/disable", server.handleTwoFactor)
	mux.HandleFunc("POST /api/v1/account/2fa/recovery/regenerate", server.handleTwoFactor)
	mux.HandleFunc("POST /api/v1/account-backup/salt", server.handleAccountBackupSalt)
	mux.HandleFunc("POST /api/v1/account-backup/open", server.handleAccountBackupOpen)
	mux.HandleFunc("POST /api/v1/account-backup/passkey/open", server.handleAccountPasskeyOpen)
	mux.HandleFunc("GET /api/v1/account-backup/methods", server.handleAccountGoogleMethods)
	mux.HandleFunc("POST /api/v1/account-backup/google", server.handleAccountGoogleLookup)
	mux.HandleFunc("POST /api/v1/account/alias", server.handleAccountHTTPAlias)
	mux.HandleFunc("GET /api/v1/account/alias", server.handleAliasQuoteOrPurchase)
	mux.HandleFunc("POST /api/v1/account/alias/purchase", server.handleAliasQuoteOrPurchase)
	mux.HandleFunc("GET /api/v1/account/profile-icon", server.handlePublicProfileIcon)
	mux.HandleFunc("POST /api/v1/account/profile-icon", server.handleAccountHTTPProfileIcon)
	mux.HandleFunc("GET /api/v1/account/export", server.handleAccountHTTPExport)
	mux.HandleFunc("POST /api/v1/account/backup", server.handleAccountBackupPut)
	mux.HandleFunc("GET /api/v1/account/backup", server.handleAccountBackupReport)
	mux.HandleFunc("DELETE /api/v1/account/backup", server.handleAccountBackupDelete)
	mux.HandleFunc("POST /api/v1/account/passkeys", server.handleAccountPasskeyPut)
	mux.HandleFunc("GET /api/v1/account/passkeys", server.handleAccountPasskeyList)
	mux.HandleFunc("POST /api/v1/account/passkeys/remove", server.handleAccountPasskeyRemove)
	mux.HandleFunc("POST /api/v1/account/google", server.handleAccountGoogleLink)
	mux.HandleFunc("GET /api/v1/account/google", server.handleAccountGoogleReport)
	mux.HandleFunc("POST /api/v1/account/google/remove", server.handleAccountGoogleUnlink)
	mux.HandleFunc("GET /api/v1/account/devices", server.handleDeviceHTTPRoute)
	mux.HandleFunc("POST /api/v1/account/devices", server.handleDeviceHTTPRoute)
	mux.HandleFunc("DELETE /api/v1/account/devices", server.handleDeviceHTTPRoute)
	mux.HandleFunc("DELETE /api/v1/account", server.handleDeleteAccount)
	mux.HandleFunc("POST /api/v1/account/delete", server.handleDeleteAccount)
	mux.HandleFunc("POST /api/v1/account/delete-with-key", server.handleDeleteAccountWithKey)
	server.registerAccountPasswords(mux)
}

// registerAccountPasswords adds the password credential routes only when the
// node offers them; otherwise the paths answer as on a node without them.
func (server *Server) registerAccountPasswords(mux *http.ServeMux) {
	if !server.Cfg.AccountPasswords {
		return
	}
	mux.HandleFunc("POST /api/v1/account/password/salt", server.handleAccountPasswordSalt)
	mux.HandleFunc("POST /api/v1/account/password/verify", server.handleAccountPasswordVerify)
	mux.HandleFunc("POST /api/v1/account/password", server.handleAccountPasswordEnroll)
	mux.HandleFunc("POST /api/v1/account/password/change", server.handleAccountPasswordChange)
	mux.HandleFunc("GET /api/v1/account/password", server.handleAccountPasswordStatus)
}

func (server *Server) handleAccountHTTPAlias(writer http.ResponseWriter, request *http.Request) {
	accountHTTPAlias(server.accounts(), writer, request)
}

func (server *Server) handleAliasQuoteOrPurchase(writer http.ResponseWriter, request *http.Request) {
	aliasHTTPHandle(server.accounts(), writer, request)
}

func (server *Server) handleAccountHTTPProfileIcon(writer http.ResponseWriter, request *http.Request) {
	accountHTTPProfileIcon(server.accounts(), writer, request)
}

func (server *Server) handleAccountHTTPExport(writer http.ResponseWriter, request *http.Request) {
	accountHTTPExport(server.accounts(), writer, request)
}

func (server *Server) handleDeviceHTTPRoute(writer http.ResponseWriter, request *http.Request) {
	deviceHTTPRoute(server.devices(), writer, request)
}

func (server *Server) handleDeleteAccount(writer http.ResponseWriter, request *http.Request) {
	accountAccessDelete(server.access(), writer, request)
}

func (server *Server) handleDeleteAccountWithKey(writer http.ResponseWriter, request *http.Request) {
	accountAccessDeleteWithKey(server.access(), writer, request)
}

func serverAccountBackups(server *Server) accountBackups {
	var result accountBackups
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	return result
}

func (server *Server) handleAccountBackupSalt(writer http.ResponseWriter, request *http.Request) {
	accountBackupSalt(serverAccountBackups(server), writer, request)
}

func (server *Server) handleAccountBackupOpen(writer http.ResponseWriter, request *http.Request) {
	accountBackupOpen(serverAccountBackups(server), writer, request)
}

func (server *Server) handleAccountBackupPut(writer http.ResponseWriter, request *http.Request) {
	accountBackupPut(serverAccountBackups(server), writer, request)
}

func (server *Server) handleAccountBackupReport(writer http.ResponseWriter, request *http.Request) {
	accountBackupReport(serverAccountBackups(server), writer, request)
}

func (server *Server) handleAccountBackupDelete(writer http.ResponseWriter, request *http.Request) {
	accountBackupDelete(serverAccountBackups(server), writer, request)
}

func serverAccountPasskeys(server *Server) accountPasskeyAccountPasskeys {
	var result accountPasskeyAccountPasskeys
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	return result
}

func (server *Server) handleAccountPasskeyOpen(writer http.ResponseWriter, request *http.Request) {
	accountPasskeyOpen(serverAccountPasskeys(server), writer, request)
}

func (server *Server) handleAccountPasskeyPut(writer http.ResponseWriter, request *http.Request) {
	accountPasskeyPut(serverAccountPasskeys(server), writer, request)
}

func (server *Server) handleAccountPasskeyList(writer http.ResponseWriter, request *http.Request) {
	accountPasskeyList(serverAccountPasskeys(server), writer, request)
}

func (server *Server) handleAccountPasskeyRemove(writer http.ResponseWriter, request *http.Request) {
	accountPasskeyRemove(serverAccountPasskeys(server), writer, request)
}

func serverAccountGoogle(server *Server) AccountGoogle {
	var result AccountGoogle
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	return result
}

func (server *Server) handleAccountGoogleMethods(writer http.ResponseWriter, request *http.Request) {
	accountGoogleMethods(serverAccountGoogle(server), writer, request)
}

func (server *Server) handleAccountGoogleLookup(writer http.ResponseWriter, request *http.Request) {
	accountGoogleLookup(serverAccountGoogle(server), writer, request)
}

func (server *Server) handleAccountGoogleLink(writer http.ResponseWriter, request *http.Request) {
	accountGoogleLink(serverAccountGoogle(server), writer, request)
}

func (server *Server) handleAccountGoogleReport(writer http.ResponseWriter, request *http.Request) {
	accountGoogleReport(serverAccountGoogle(server), writer, request)
}

func (server *Server) handleAccountGoogleUnlink(writer http.ResponseWriter, request *http.Request) {
	accountGoogleUnlink(serverAccountGoogle(server), writer, request)
}
