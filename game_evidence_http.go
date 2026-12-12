package main

import "strconv"

type gameEvidenceHttpIntegerResult struct {
	Value int64
	Error Error
}

func gameEvidenceHttpParseInteger(Text string, Base int, Bits int) gameEvidenceHttpIntegerResult {
	var result gameEvidenceHttpIntegerResult
	result.Value, result.Error = strconv.ParseInt(Text, Base, Bits)
	return result
}

func gameEvidenceHttpInteger(text string) gameEvidenceHttpIntegerResult {
	return gameEvidenceHttpParseInteger(text, 10, 32)
}

func gameEvidenceHttpRegisterMaps(accounts Accounts, writer ResponseWriter, request *Request) {
	if !httpAuthRequireAdmin(writer, request, accounts.Configuration.AdminToken) {
		return
	}
	read := httpBodyReadJSON(writer, request, 1048576)
	var registration MapRegistration
	if read.Error != nil || (strictJsonDecode(read.Value, &registration) !=
		nil) || (gameEvidenceValidateRegistration(registration) !=
		nil) {
		responseError(writer, 400, "invalid map registration")
		return
	}
	err := gameEvidenceRegister(accounts.Database, httpContext(request), registration)
	if err != nil {
		responseError(writer, 503, "map archive unavailable")
		return
	}
	responseJSON(writer, 200, registration)
}

func gameEvidenceHttpHandle(accounts Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	if httpMethod(request) == "POST" {
		read := httpBodyReadJSON(writer, request, 1048576)
		var completion Completion
		if read.Error != nil || (strictJsonDecode(read.Value, &completion) !=
			nil) {
			responseError(writer, 400, "invalid completion evidence")
			return
		}
		saved := gameEvidencePut(accounts.Database, httpContext(request), user.Value, completion)
		if saved.Error != nil {
			if saved.Invalid {
				responseError(writer, 400, "invalid completion or unknown map version")
			} else {
				responseError(writer, 503, "completion archive unavailable")
			}
			return
		}
		responseJSON(writer, 200, saved)
		return
	}
	query := urlQuery(httpRequestURL(request))
	game := urlValue(query, "game")
	level := gameEvidenceHttpInteger(urlValue(query, "level"))
	offsetText := urlValue(query, "offset")
	if offsetText == "" {
		offsetText = "0"
	}
	offset := gameEvidenceHttpInteger(offsetText)
	if game != "shovey.classic" || level.Error != nil || level.Value < 1 || level.Value > 4096 || offset.Error != nil || offset.Value < 0 || offset.Value > 2147483647 {
		responseError(writer, 400, "invalid completion history query")
		return
	}
	history := gameEvidenceHistory(accounts.Database, httpContext(request), user.Value, game, int32(level.Value), urlValue(query, "map_hash"), int32(offset.Value))
	if history.Error != nil {
		responseError(writer, 400, "completion history unavailable or invalid map version")
		return
	}
	responseJSON(writer, 200, history)
}
