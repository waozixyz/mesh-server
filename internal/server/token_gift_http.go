package server

import (
	"net/http"

	"mesh/internal/authn"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type GiftCommand struct {
	Recipient string `json:"recipient"`
	Units     int64  `json:"units"`
	RequestId string `json:"request_id"`
}

func tokenGiftHTTPHandle(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	if !accounts.Configuration.DewGiftsEnabled {
		transport.WriteError(writer, 403, "gifts are paused")
		return
	}
	read := transport.ReadJSON(writer, request, 1024)
	var command GiftCommand
	if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &command) != nil) || !wire.ValidUserID(command.Recipient) || command.Recipient == user.Value || command.Units <= 0 || !wire.ValidClientID(command.RequestId) {
		transport.WriteError(writer, 400, "invalid gift")
		return
	}
	if tokenPolicyIssuerStatus(*(accounts.Configuration)) != "ok" {
		transport.WriteError(writer, 503, "gifts unavailable")
		return
	}
	sent := tokenGiftSend(accounts.Database, request.Context(), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, command.Recipient, command.Units, command.RequestId)
	if sent.Error != nil {
		message := sent.Error.Error()
		switch message {
		case "insufficient balance":
			transport.WriteError(writer, 402, "not enough Dew")
		case "friendship required":
			transport.WriteError(writer, 403, "friendship required")
		case "idempotency key reused for different spend":
			transport.WriteError(writer, 409, "gift request id reused")
		case "invalid gift":
			transport.WriteError(writer, 400, "invalid gift")
		default:
			transport.WriteError(writer, 503, "gift unavailable")
		}
		return
	}
	transport.WriteJSON(writer, 200, sent)
}
