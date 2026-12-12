package main

import (
	"fmt"
	"log/slog"
	"strings"
)

type Accounts struct {
	Notifications *SyncHub
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	MissingUser   Error
}

type HeaderUserResult struct {
	Value string
	Error Error
}

func accountHttpHeaderUser(request *Request, bodyUser string) HeaderUserResult {
	var result HeaderUserResult
	header := httpAuthUserHeader(request)
	if header.Value == "" {
		result.Error = errorsNew("missing X-Mesh-User")
		return result
	}
	if bodyUser == "" {
		result.Value = header.Value
		return result
	}
	result.Value = strings.ToLower(strings.TrimSpace(bodyUser))
	if result.Value != header.Value {
		result.Error = errorsNew(fmt.Sprintf("%s does not match user_id_hash", header.Name))
	}
	return result
}

func accountHttpAuthenticate(accounts Accounts, writer ResponseWriter, request *Request, userID string) bool {
	token := httpAuthAuthenticateToken(accounts.Database, request, accounts.Configuration.TokenSecret)
	if token.Authentication.Error != nil || token.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, token.Authentication)
		return false
	}
	if token.Value != userID {
		responseError(writer, 401, "token user mismatch")
		return false
	}
	return true
}

func accountHttpValidIcon(value int) bool {
	return accountProfileRulesValidIcon(int64(value))
}

func accountHttpAlias(accounts Accounts, writer ResponseWriter, request *Request) {
	read := httpBodyReadJSON(writer, request, accounts.Configuration.MaxBodyBytes)
	if read.Error != nil {
		responseError(writer, 400, errorsMessage(read.Error))
		return
	}
	var decoded AliasRequest
	if jsonUnmarshal(read.Value, &decoded) !=
		nil {
		responseError(writer, 400, "invalid json")
		return
	}
	displayAlias := decoded.Alias
	decoded.UserIDHash = strings.ToLower(strings.TrimSpace(decoded.UserIDHash))
	decoded.Alias = accountAliasNormalizeAccountAlias(decoded.Alias)
	user := accountHttpHeaderUser(request, decoded.UserIDHash)
	if user.Error != nil {
		responseError(writer, 400, errorsMessage(user.Error))
		return
	}
	if !accountHttpAuthenticate(accounts, writer, request, user.Value) {
		return
	}
	alias := accountAliasNormalizeAccountAlias(decoded.Alias)
	display := aliasCaseSaveDisplay(accounts.Database, httpContext(request), user.Value, displayAlias)
	if display.Error != nil {
		responseError(writer, 500, "alias failed")
		return
	}
	if display.Saved {
		var output AliasResponse
		output.Status = "ok"
		output.Alias = display.Alias
		responseJSON(writer, 200, output)
		return
	}
	if accounts.Configuration.PremiumAliasesEnabled {
		httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
		claimed := aliasPricingClaim(accounts.Database, httpContext(request), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, alias, true, 0, "")
		if claimed.Error != nil {
			status := aliasPricingStatus(claimed.Error)
			if status == 503 {
				responseError(writer, status, "alias unavailable")
			} else {
				responseError(writer, status, errorsMessage(claimed.Error))
			}
			return
		}
		var output AliasResponse
		output.Status = "ok"
		output.Alias = alias
		responseJSON(writer, 200, output)
		return
	}
	if !identityValidAccountAlias(alias) {
		responseError(writer, 400, "invalid alias")
		return
	}
	err := accountProfileSetAlias(accounts.Database, httpContext(request), user.Value, alias, accounts.MissingUser)
	if err != nil {
		if strings.Contains(errorsMessage(err), "UNIQUE") {
			responseError(writer, 409, "alias unavailable")
			return
		}
		if errorsIs(err, accounts.MissingUser) {
			responseError(writer, 404, "sync account not found")
			return
		}
		slog.Error("set account alias", "user", logSafetyLogText(user.Value), "error", err)
		responseError(writer, 500, "alias failed")
		return
	}
	var output AliasResponse
	output.Status = "ok"
	output.Alias = alias
	responseJSON(writer, 200, output)
}

func accountHttpProfileIcon(accounts Accounts, writer ResponseWriter, request *Request) {
	read := httpBodyReadJSON(writer, request, accounts.Configuration.MaxBodyBytes)
	if read.Error != nil {
		responseError(writer, 400, errorsMessage(read.Error))
		return
	}
	var decoded ProfileIconRequest
	if jsonUnmarshal(read.Value, &decoded) !=
		nil {
		responseError(writer, 400, "invalid json")
		return
	}
	decoded.UserIDHash = strings.ToLower(strings.TrimSpace(decoded.UserIDHash))
	user := accountHttpHeaderUser(request, decoded.UserIDHash)
	if user.Error != nil {
		responseError(writer, 400, errorsMessage(user.Error))
		return
	}
	if !accountHttpAuthenticate(accounts, writer, request, user.Value) {
		return
	}
	if !accountHttpValidIcon(decoded.ProfileIcon) {
		responseError(writer, 400, "invalid profile_icon")
		return
	}
	err := accountProfileSetIcon(accounts.Database, httpContext(request), user.Value, decoded.ProfileIcon, accounts.MissingUser)
	if err != nil {
		if errorsIs(err, accounts.MissingUser) {
			responseError(writer, 404, "sync account not found")
			return
		}
		slog.Error("set profile icon", "user", logSafetyLogText(user.Value), "error", err)
		responseError(writer, 500, "profile icon failed")
		return
	}
	var output ProfileIconResponse
	output.Status = "ok"
	output.ProfileIcon = decoded.ProfileIcon
	responseJSON(writer, 200, output)
}

func accountHttpExport(accounts Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	exported := accountExportExport(accounts.Database, httpContext(request), user.Value)
	if exported.Error != nil {
		if errorsIs(exported.Error, sqlNoRows()) {
			responseError(writer, 404, "sync account not found")
			return
		}
		slog.Error("export account", "user", logSafetyLogText(user.Value), "error", exported.Error)
		responseError(writer, 500, "export failed")
		return
	}
	responseJSON(writer, 200, exported.Value)
}
