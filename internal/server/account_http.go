package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/records"
	"mesh/internal/settings"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Accounts struct {
	Notifications *records.SyncHub
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	MissingUser   error
}

type HeaderUserResult struct {
	Value string
	Error error
}

func accountHTTPHeaderUser(request *http.Request, bodyUser string) HeaderUserResult {
	var result HeaderUserResult
	header := authn.UserHeader(request)
	if header.Value == "" {
		result.Error = errors.New("missing X-Mesh-User")
		return result
	}
	if bodyUser == "" {
		result.Value = header.Value
		return result
	}
	result.Value = strings.ToLower(strings.TrimSpace(bodyUser))
	if result.Value != header.Value {
		result.Error = fmt.Errorf("%s does not match user_id_hash", header.Name)
	}
	return result
}

func accountHTTPAuthenticate(accounts Accounts, writer http.ResponseWriter, request *http.Request, userID string) bool {
	token := authn.AuthenticateToken(accounts.Database, request, accounts.Configuration.TokenSecret)
	if token.Authentication.Error != nil || token.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, token.Authentication)
		return false
	}
	if token.Value != userID {
		transport.WriteError(writer, 401, "token user mismatch")
		return false
	}
	return true
}

func accountHTTPValidIcon(value int) bool {
	return authn.AccountProfileRulesValidIcon(int64(value))
}

func accountHTTPAlias(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	read := transport.ReadJSON(writer, request, accounts.Configuration.MaxBodyBytes)
	if read.Error != nil {
		transport.WriteError(writer, 400, read.Error.Error())
		return
	}
	var decoded protocol.AliasRequest
	if json.Unmarshal(read.Value, &decoded) != nil {
		transport.WriteError(writer, 400, "invalid json")
		return
	}
	displayAlias := decoded.Alias
	decoded.UserIDHash = strings.ToLower(strings.TrimSpace(decoded.UserIDHash))
	decoded.Alias = protocol.AccountAliasNormalizeAccountAlias(decoded.Alias)
	user := accountHTTPHeaderUser(request, decoded.UserIDHash)
	if user.Error != nil {
		transport.WriteError(writer, 400, user.Error.Error())
		return
	}
	if !accountHTTPAuthenticate(accounts, writer, request, user.Value) {
		return
	}
	alias := protocol.AccountAliasNormalizeAccountAlias(decoded.Alias)
	display := aliasCaseSaveDisplay(accounts.Database, request.Context(), user.Value, displayAlias)
	if display.Error != nil {
		transport.WriteError(writer, 500, "alias failed")
		return
	}
	if display.Saved {
		var output protocol.AliasResponse
		output.Status = "ok"
		output.Alias = display.Alias
		transport.WriteJSON(writer, 200, output)
		return
	}
	if accounts.Configuration.PremiumAliasesEnabled {
		writer.Header().Set("Cache-Control", "private, no-store")
		claimed := aliasPricingClaim(accounts.Database, request.Context(), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, alias, true, 0, "")
		if claimed.Error != nil {
			status := aliasPricingStatus(claimed.Error)
			if status == 503 {
				transport.WriteError(writer, status, "alias unavailable")
			} else {
				transport.WriteError(writer, status, claimed.Error.Error())
			}
			return
		}
		var output protocol.AliasResponse
		output.Status = "ok"
		output.Alias = alias
		transport.WriteJSON(writer, 200, output)
		return
	}
	if !wire.ValidAccountAlias(alias) {
		transport.WriteError(writer, 400, "invalid alias")
		return
	}
	err := accountProfileSetAlias(accounts.Database, request.Context(), user.Value, alias, accounts.MissingUser)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			transport.WriteError(writer, 409, "alias unavailable")
			return
		}
		if errors.Is(err, accounts.MissingUser) {
			transport.WriteError(writer, 404, "sync account not found")
			return
		}
		slog.Error("set account alias", "user", transport.LogText(user.Value), "error", err)
		transport.WriteError(writer, 500, "alias failed")
		return
	}
	var output protocol.AliasResponse
	output.Status = "ok"
	output.Alias = alias
	transport.WriteJSON(writer, 200, output)
}

func (server *Server) handlePublicProfileIcon(writer http.ResponseWriter, request *http.Request) {
	user := request.URL.Query().Get("user_id_hash")
	if !wire.ValidUserID(user) {
		transport.WriteError(writer, 400, "invalid user ID")
		return
	}
	icon := accountProfileIcon(server.accounts().Database, request.Context(), user)
	if icon.Error != nil {
		transport.WriteError(writer, 503, "profile icon unavailable")
		return
	}
	transport.WriteJSON(writer, 200, map[string]int{"profile_icon": icon.Value})
}

func accountHTTPProfileIcon(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	read := transport.ReadJSON(writer, request, accounts.Configuration.MaxBodyBytes)
	if read.Error != nil {
		transport.WriteError(writer, 400, read.Error.Error())
		return
	}
	var decoded protocol.ProfileIconRequest
	if json.Unmarshal(read.Value, &decoded) != nil {
		transport.WriteError(writer, 400, "invalid json")
		return
	}
	decoded.UserIDHash = strings.ToLower(strings.TrimSpace(decoded.UserIDHash))
	user := accountHTTPHeaderUser(request, decoded.UserIDHash)
	if user.Error != nil {
		transport.WriteError(writer, 400, user.Error.Error())
		return
	}
	if !accountHTTPAuthenticate(accounts, writer, request, user.Value) {
		return
	}
	if !accountHTTPValidIcon(decoded.ProfileIcon) {
		transport.WriteError(writer, 400, "invalid profile_icon")
		return
	}
	err := accountProfileSetIcon(accounts.Database, request.Context(), user.Value, decoded.ProfileIcon, accounts.MissingUser)
	if err != nil {
		if errors.Is(err, accounts.MissingUser) {
			transport.WriteError(writer, 404, "sync account not found")
			return
		}
		slog.Error("set profile icon", "user", transport.LogText(user.Value), "error", err)
		transport.WriteError(writer, 500, "profile icon failed")
		return
	}
	var output protocol.ProfileIconResponse
	output.Status = "ok"
	output.ProfileIcon = decoded.ProfileIcon
	transport.WriteJSON(writer, 200, output)
}

func accountHTTPExport(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	exported := accountExportExport(accounts.Database, request.Context(), user.Value)
	if exported.Error != nil {
		if errors.Is(exported.Error, sql.ErrNoRows) {
			transport.WriteError(writer, 404, "sync account not found")
			return
		}
		slog.Error("export account", "user", transport.LogText(user.Value), "error", exported.Error)
		transport.WriteError(writer, 500, "export failed")
		return
	}
	transport.WriteJSON(writer, 200, exported.Value)
}
