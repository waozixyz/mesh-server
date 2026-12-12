package server

import (
	"net/http"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type PurchaseCommand struct {
	Alias      string `json:"alias"`
	PriceUnits int64  `json:"price_units"`
	RequestId  string `json:"request_id"`
}

func aliasHTTPHandle(accounts Accounts, writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Cache-Control", "private, no-store")
	user := authn.BearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, accounts.Counters, user.Authentication)
		return
	}
	if request.Method == "GET" {
		alias := protocol.AccountAliasNormalizeAccountAlias(request.URL.Query().Get("alias"))
		quoted := aliasPricingPrice(accounts.Database, request.Context(), user.Value, alias, accounts.Configuration.PremiumAliasesEnabled)
		if quoted.Error != nil {
			transport.WriteError(writer, aliasPricingStatus(quoted.Error), "alias quote unavailable")
			return
		}
		transport.WriteJSON(writer, 200, quoted)
		return
	}
	read := transport.ReadJSON(writer, request, 2048)
	var command PurchaseCommand
	if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &command) != nil) || !wire.ValidID(command.RequestId, 8, 128) || command.PriceUnits < 0 {
		transport.WriteError(writer, 400, "invalid alias purchase")
		return
	}
	claimed := aliasPricingClaim(accounts.Database, request.Context(), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, protocol.AccountAliasNormalizeAccountAlias(command.Alias), accounts.Configuration.PremiumAliasesEnabled, command.PriceUnits, command.RequestId)
	if claimed.Error != nil {
		status := aliasPricingStatus(claimed.Error)
		if status == 503 {
			transport.WriteError(writer, status, "alias purchase unavailable")
		} else {
			transport.WriteError(writer, status, claimed.Error.Error())
		}
		return
	}
	transport.WriteJSON(writer, 200, claimed)
}
