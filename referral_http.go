package main

import "strconv"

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

type referralHttpIntegerResult struct {
	Value int64
	Error Error
}

func referralHttpParseInt(Value string, Base int, Width int) referralHttpIntegerResult {
	var result referralHttpIntegerResult
	result.Value, result.Error = strconv.ParseInt(Value, Base, Width)
	return result
}

func referralHttpReady(server Tokens, writer ResponseWriter, request *Request) string {
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	user := httpAuthBearerUser(server.Database, request, server.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, server.Counters, user.Authentication)
		return ""
	}
	if server.Configuration.BaseURL != "https://api.waozi.xyz" {
		var value Failure
		value.Error = "wrong_node"
		value.Authority = "https://api.waozi.xyz"
		responseJSON(writer, 409, value)
		return ""
	}
	if tokenPolicyIssuerStatus(*(server.Configuration)) != "ok" {
		responseError(writer, 503, "unavailable")
		return ""
	}
	return user.Value
}

func referralHttpRespondError(writer ResponseWriter, err Error) {
	message := errorsMessage(err)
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
	responseError(writer, status, message)
}

func referralHttpMe(server Tokens, writer ResponseWriter, request *Request) {
	account := referralHttpReady(server, writer, request)
	if account == "" {
		return
	}
	result := referralMe(server.Database, httpContext(request), account)
	if result.Error != nil {
		referralHttpRespondError(writer, result.Error)
		return
	}
	responseJSON(writer, 200, result)
}

func referralHttpClaim(server Tokens, writer ResponseWriter, request *Request) {
	account := referralHttpReady(server, writer, request)
	if account == "" {
		return
	}
	read := httpBodyReadJSON(writer, request, 2048)
	var command ReferralClaimCommand
	if read.Error != nil || (strictJsonDecode(read.Value, &command) !=
		nil) {
		responseError(writer, 400, "invalid_request")
		return
	}
	result := referralClaim(server.Database, httpContext(request), server.Configuration.WaoziIssuerPrivateKey, account, command.Code, command.RequestId, command.SourceAppId)
	if result.Error != nil {
		referralHttpRespondError(writer, result.Error)
		return
	}
	responseJSON(writer, 200, result)
}

func referralHttpAccepted(server Tokens, writer ResponseWriter, request *Request) {
	account := referralHttpReady(server, writer, request)
	if account == "" {
		return
	}
	query := urlQuery(httpRequestURL(request))
	cursorText := urlValue(query, "cursor")
	limitText := urlValue(query, "limit")
	if cursorText == "" {
		cursorText = "0"
	}
	if limitText == "" {
		limitText = "50"
	}
	cursor := referralHttpParseInt(cursorText, 10, 64)
	limit := referralHttpParseInt(limitText, 10, 64)
	if cursor.Error != nil || limit.Error != nil {
		responseError(writer, 400, "invalid_request")
		return
	}
	result := referralListAccepted(server.Database, httpContext(request), account, cursor.Value, limit.Value)
	if result.Error != nil {
		referralHttpRespondError(writer, result.Error)
		return
	}
	responseJSON(writer, 200, result)
}

func referralHttpRotate(server Tokens, writer ResponseWriter, request *Request) {
	account := referralHttpReady(server, writer, request)
	if account == "" {
		return
	}
	read := httpBodyReadJSON(writer, request, 1024)
	var command Rotation
	if read.Error != nil || (strictJsonDecode(read.Value, &command) !=
		nil) || !identityValidClientID(command.RequestId) {
		responseError(writer, 400, "invalid_request")
		return
	}
	result := referralCode(server.Database, httpContext(request), account, command.RequestId)
	if result.Error != nil {
		referralHttpRespondError(writer, result.Error)
		return
	}
	responseJSON(writer, 200, result)
}
