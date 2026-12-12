package main

func serverRegisterAccounts(mux *Mux, server *Server) {
	serverRoute(mux, "GET /api/v1/account/2fa", server, handleTwoFactor)
	serverRoute(mux, "POST /api/v1/account/2fa/totp/setup", server, handleTwoFactor)
	serverRoute(mux, "POST /api/v1/account/2fa/totp/confirm", server, handleTwoFactor)
	serverRoute(mux, "POST /api/v1/account/2fa/disable", server, handleTwoFactor)
	serverRoute(mux, "POST /api/v1/account/2fa/recovery/regenerate", server, handleTwoFactor)
	serverRoute(mux, "POST /api/v1/account-backup/salt", server, serverHandleAccountBackupSalt)
	serverRoute(mux, "POST /api/v1/account-backup/open", server, serverHandleAccountBackupOpen)
	serverRoute(mux, "POST /api/v1/account-backup/passkey/open", server, serverHandleAccountPasskeyOpen)
	serverRoute(mux, "GET /api/v1/account-backup/methods", server, serverHandleAccountGoogleMethods)
	serverRoute(mux, "POST /api/v1/account-backup/google", server, serverHandleAccountGoogleLookup)
	serverRoute(mux, "POST /api/v1/account/alias", server, serverHandleAccountHttpAlias)
	serverRoute(mux, "GET /api/v1/account/alias", server, serverHandleAliasQuoteOrPurchase)
	serverRoute(mux, "POST /api/v1/account/alias/purchase", server, serverHandleAliasQuoteOrPurchase)
	serverRoute(mux, "POST /api/v1/account/profile-icon", server, serverHandleAccountHttpProfileIcon)
	serverRoute(mux, "GET /api/v1/account/export", server, serverHandleAccountHttpExport)
	serverRoute(mux, "POST /api/v1/account/backup", server, serverHandleAccountBackupPut)
	serverRoute(mux, "GET /api/v1/account/backup", server, serverHandleAccountBackupReport)
	serverRoute(mux, "DELETE /api/v1/account/backup", server, serverHandleAccountBackupDelete)
	serverRoute(mux, "POST /api/v1/account/passkeys", server, serverHandleAccountPasskeyPut)
	serverRoute(mux, "GET /api/v1/account/passkeys", server, serverHandleAccountPasskeyList)
	serverRoute(mux, "POST /api/v1/account/passkeys/remove", server, serverHandleAccountPasskeyRemove)
	serverRoute(mux, "POST /api/v1/account/google", server, serverHandleAccountGoogleLink)
	serverRoute(mux, "GET /api/v1/account/google", server, serverHandleAccountGoogleReport)
	serverRoute(mux, "POST /api/v1/account/google/remove", server, serverHandleAccountGoogleUnlink)
	serverRoute(mux, "GET /api/v1/account/devices", server, serverHandleDeviceHttpRoute)
	serverRoute(mux, "POST /api/v1/account/devices", server, serverHandleDeviceHttpRoute)
	serverRoute(mux, "DELETE /api/v1/account/devices", server, serverHandleDeviceHttpRoute)
	serverRoute(mux, "DELETE /api/v1/account", server, serverHandleDeleteAccount)
	serverRoute(mux, "POST /api/v1/account/delete", server, serverHandleDeleteAccount)
	serverRoute(mux, "POST /api/v1/account/delete-with-key", server, serverHandleDeleteAccountWithKey)
}

func serverHandleAccountHttpAlias(server *Server, writer ResponseWriter, request *Request) {
	accountHttpAlias(serverAccounts(server), writer, request)
}

func serverHandleAliasQuoteOrPurchase(server *Server, writer ResponseWriter, request *Request) {
	aliasHttpHandle(serverAccounts(server), writer, request)
}

func serverHandleAccountHttpProfileIcon(server *Server, writer ResponseWriter, request *Request) {
	accountHttpProfileIcon(serverAccounts(server), writer, request)
}

func serverHandleAccountHttpExport(server *Server, writer ResponseWriter, request *Request) {
	accountHttpExport(serverAccounts(server), writer, request)
}

func serverHandleDeviceHttpRoute(server *Server, writer ResponseWriter, request *Request) {
	deviceHttpRoute(serverDevices(server), writer, request)
}

func serverHandleDeleteAccount(server *Server, writer ResponseWriter, request *Request) {
	accountAccessDelete(serverAccess(server), writer, request)
}

func (receiver *Server) handleDeleteAccount(argument1 ResponseWriter, argument2 *Request) {
	serverHandleDeleteAccount(receiver, argument1, argument2)
}

func serverHandleDeleteAccountWithKey(server *Server, writer ResponseWriter, request *Request) {
	accountAccessDeleteWithKey(serverAccess(server), writer, request)
}

func serverAccountBackups(server *Server) accountBackupAccountBackups {
	var result accountBackupAccountBackups
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	return result
}

func serverHandleAccountBackupSalt(server *Server, writer ResponseWriter, request *Request) {
	accountBackupSalt(serverAccountBackups(server), writer, request)
}

func serverHandleAccountBackupOpen(server *Server, writer ResponseWriter, request *Request) {
	accountBackupOpen(serverAccountBackups(server), writer, request)
}

func serverHandleAccountBackupPut(server *Server, writer ResponseWriter, request *Request) {
	accountBackupPut(serverAccountBackups(server), writer, request)
}

func serverHandleAccountBackupReport(server *Server, writer ResponseWriter, request *Request) {
	accountBackupReport(serverAccountBackups(server), writer, request)
}

func serverHandleAccountBackupDelete(server *Server, writer ResponseWriter, request *Request) {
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

func serverHandleAccountPasskeyOpen(server *Server, writer ResponseWriter, request *Request) {
	accountPasskeyOpen(serverAccountPasskeys(server), writer, request)
}

func serverHandleAccountPasskeyPut(server *Server, writer ResponseWriter, request *Request) {
	accountPasskeyPut(serverAccountPasskeys(server), writer, request)
}

func serverHandleAccountPasskeyList(server *Server, writer ResponseWriter, request *Request) {
	accountPasskeyList(serverAccountPasskeys(server), writer, request)
}

func serverHandleAccountPasskeyRemove(server *Server, writer ResponseWriter, request *Request) {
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

func serverHandleAccountGoogleMethods(server *Server, writer ResponseWriter, request *Request) {
	accountGoogleMethods(serverAccountGoogle(server), writer, request)
}

func serverHandleAccountGoogleLookup(server *Server, writer ResponseWriter, request *Request) {
	accountGoogleLookup(serverAccountGoogle(server), writer, request)
}

func serverHandleAccountGoogleLink(server *Server, writer ResponseWriter, request *Request) {
	accountGoogleLink(serverAccountGoogle(server), writer, request)
}

func serverHandleAccountGoogleReport(server *Server, writer ResponseWriter, request *Request) {
	accountGoogleReport(serverAccountGoogle(server), writer, request)
}

func serverHandleAccountGoogleUnlink(server *Server, writer ResponseWriter, request *Request) {
	accountGoogleUnlink(serverAccountGoogle(server), writer, request)
}
