package server

import (
	"net/http"
	"strconv"

	"mesh/internal/authn"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type ReferralClaimCommand struct {
	Code        string `json:"code"`
	RequestId   string `json:"request_id"`
	SourceAppId string `json:"source_app_id"`
}

type Rotation struct {
	RequestId string `json:"request_id"`
}

type Failure struct {
	Error     string `json:"error"`
	Authority string `json:"authority,omitempty"`
}

type referralHTTPIntegerResult struct {
	Value int64
	Error error
}

func referralHTTPParseInt(value string, base int, width int) referralHTTPIntegerResult {
	var result referralHTTPIntegerResult
	result.Value, result.Error = strconv.ParseInt(value, base, width)
	return result
}

func referralHTTPReady(server Tokens, writer http.ResponseWriter, request *http.Request) string {
	writer.Header().Set("Cache-Control", "private, no-store")
	user := authn.BearerUser(server.Database, request, server.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, server.Counters, user.Authentication)
		return ""
	}
	if server.Configuration.BaseURL != "https://api.waozi.xyz" {
		var value Failure
		value.Error = "wrong_node"
		value.Authority = "https://api.waozi.xyz"
		transport.WriteJSON(writer, 409, value)
		return ""
	}
	if tokenPolicyIssuerStatus(*(server.Configuration)) != "ok" {
		transport.WriteError(writer, 503, "unavailable")
		return ""
	}
	return user.Value
}

func referralHTTPRespondError(writer http.ResponseWriter, err error) {
	message := err.Error()
	var status = 503
	switch message {
	case "invalid_request":
		status = 400
	case "invalid_code":
		status = 404
	default:
		if message == "revoked_code" || message == "self_referral" || message == "referral_cycle" || message == "already_bound" || message == "request_conflict" {
			status = 409
		} else {
			message = "unavailable"
		}
	}
	transport.WriteError(writer, status, message)
}

func referralHTTPMe(server Tokens, writer http.ResponseWriter, request *http.Request) {
	account := referralHTTPReady(server, writer, request)
	if account == "" {
		return
	}
	result := referralMe(server.Database, request.Context(), account)
	if result.Error != nil {
		referralHTTPRespondError(writer, result.Error)
		return
	}
	transport.WriteJSON(writer, 200, result)
}

func referralHTTPClaim(server Tokens, writer http.ResponseWriter, request *http.Request) {
	account := referralHTTPReady(server, writer, request)
	if account == "" {
		return
	}
	read := transport.ReadJSON(writer, request, 2048)
	var command ReferralClaimCommand
	if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &command) != nil) {
		transport.WriteError(writer, 400, "invalid_request")
		return
	}
	result := referralClaim(server.Database, request.Context(), server.Configuration.WaoziIssuerPrivateKey, account, command.Code, command.RequestId, command.SourceAppId)
	if result.Error != nil {
		referralHTTPRespondError(writer, result.Error)
		return
	}
	transport.WriteJSON(writer, 200, result)
}

func referralHTTPAccepted(server Tokens, writer http.ResponseWriter, request *http.Request) {
	account := referralHTTPReady(server, writer, request)
	if account == "" {
		return
	}
	query := request.URL.Query()
	cursorText := query.Get("cursor")
	limitText := query.Get("limit")
	if cursorText == "" {
		cursorText = "0"
	}
	if limitText == "" {
		limitText = "50"
	}
	cursor := referralHTTPParseInt(cursorText, 10, 64)
	limit := referralHTTPParseInt(limitText, 10, 64)
	if cursor.Error != nil || limit.Error != nil {
		transport.WriteError(writer, 400, "invalid_request")
		return
	}
	result := referralListAccepted(server.Database, request.Context(), account, cursor.Value, limit.Value)
	if result.Error != nil {
		referralHTTPRespondError(writer, result.Error)
		return
	}
	transport.WriteJSON(writer, 200, result)
}

func referralHTTPRotate(server Tokens, writer http.ResponseWriter, request *http.Request) {
	account := referralHTTPReady(server, writer, request)
	if account == "" {
		return
	}
	read := transport.ReadJSON(writer, request, 1024)
	var command Rotation
	if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &command) != nil) || !wire.ValidClientID(command.RequestId) {
		transport.WriteError(writer, 400, "invalid_request")
		return
	}
	result := referralCode(server.Database, request.Context(), account, command.RequestId)
	if result.Error != nil {
		referralHTTPRespondError(writer, result.Error)
		return
	}
	transport.WriteJSON(writer, 200, result)
}
