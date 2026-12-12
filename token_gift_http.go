package main

type GiftCommand struct {
	Recipient string `json:"recipient"`
	Units     int64  `json:"units"`
	RequestId string `json:"request_id"`
}

func tokenGiftHttpHandle(accounts Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	if !accounts.Configuration.DewGiftsEnabled {
		responseError(writer, 403, "gifts are paused")
		return
	}
	read := httpBodyReadJSON(writer, request, 1024)
	var command GiftCommand
	if read.Error != nil || (strictJsonDecode(read.Value, &command) !=
		nil) || !identityValidUserID(command.Recipient) || command.Recipient == user.Value || command.Units <= 0 || !identityValidClientID(command.RequestId) {
		responseError(writer, 400, "invalid gift")
		return
	}
	if tokenPolicyIssuerStatus(*(accounts.Configuration)) != "ok" {
		responseError(writer, 503, "gifts unavailable")
		return
	}
	sent := tokenGiftSend(accounts.Database, httpContext(request), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, command.Recipient, command.Units, command.RequestId)
	if sent.Error != nil {
		message := errorsMessage(sent.Error)
		switch message {
		case "insufficient balance":
			responseError(writer, 402, "not enough Dew")
		case "friendship required":
			responseError(writer, 403, "friendship required")
		case "idempotency key reused for different spend":
			responseError(writer, 409, "gift request id reused")
		case "invalid gift":
			responseError(writer, 400, "invalid gift")
		default:
			responseError(writer, 503, "gift unavailable")
		}
		return
	}
	responseJSON(writer, 200, sent)
}
