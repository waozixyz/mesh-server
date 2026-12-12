package main

type PurchaseCommand struct {
	Alias      string `json:"alias"`
	PriceUnits int64  `json:"price_units"`
	RequestId  string `json:"request_id"`
}

func aliasHttpHandle(accounts Accounts, writer ResponseWriter, request *Request) {
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	if httpMethod(request) == "GET" {
		alias := accountAliasNormalizeAccountAlias(urlValue(urlQuery(httpRequestURL(request)), "alias"))
		quoted := aliasPricingPrice(accounts.Database, httpContext(request), user.Value, alias, accounts.Configuration.PremiumAliasesEnabled)
		if quoted.Error != nil {
			responseError(writer, aliasPricingStatus(quoted.Error), "alias quote unavailable")
			return
		}
		responseJSON(writer, 200, quoted)
		return
	}
	read := httpBodyReadJSON(writer, request, 2048)
	var command PurchaseCommand
	if read.Error != nil || (strictJsonDecode(read.Value, &command) !=
		nil) || !identityValidID(command.RequestId, 8, 128) || command.PriceUnits < 0 {
		responseError(writer, 400, "invalid alias purchase")
		return
	}
	claimed := aliasPricingClaim(accounts.Database, httpContext(request), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, accountAliasNormalizeAccountAlias(command.Alias), accounts.Configuration.PremiumAliasesEnabled, command.PriceUnits, command.RequestId)
	if claimed.Error != nil {
		status := aliasPricingStatus(claimed.Error)
		if status == 503 {
			responseError(writer, status, "alias purchase unavailable")
		} else {
			responseError(writer, status, errorsMessage(claimed.Error))
		}
		return
	}
	responseJSON(writer, 200, claimed)
}
