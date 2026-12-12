package main

type UnlockCommand struct {
	Product       string `json:"product"`
	ExpectedUnits int64  `json:"expected_units,omitempty"`
}

func unlockHttpReadCommand(writer ResponseWriter, request *Request) UnlockCommand {
	var command UnlockCommand
	read := httpBodyReadJSON(writer, request, 1024)
	if read.Error != nil || (strictJsonDecode(read.Value, &command) !=
		nil) || !identityValidNamespace(command.Product) {
		command.Product = ""
	}
	return command
}

func unlockHttpHandle(accounts Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	now := timeUnix(timeNow())
	trialUntil := accounts.Configuration.UnlockTrialUntil
	if httpMethod(request) == "POST" {
		command := unlockHttpReadCommand(writer, request)
		if command.Product == "" {
			responseError(writer, 400, "invalid unlock")
			return
		}
		unlocked := unlockConfirmed(accounts.Database, httpContext(request), accounts.Configuration.WaoziIssuerPrivateKey, user.Value, command.Product, now, trialUntil, accounts.Configuration.ShoveyIslandLaunchAt, command.ExpectedUnits)
		if unlocked.Error != nil {
			if errorsMessage(unlocked.Error) == "unknown product" {
				responseError(writer, 404, "unknown product")
			} else if errorsMessage(unlocked.Error) == "insufficient balance" {
				responseError(writer, 402, "insufficient balance")
			} else if errorsMessage(unlocked.Error) == "price changed; confirm a fresh quote" {
				responseError(writer, 409, "price changed; confirm a fresh quote")
			} else {
				responseError(writer, 503, "unlock unavailable")
			}
			return
		}
		responseJSON(writer, 200, unlocked)
		return
	}
	listed := unlockList(accounts.Database, httpContext(request), user.Value, now, trialUntil)
	if listed.Error != nil {
		responseError(writer, 503, "unlocks unavailable")
		return
	}
	listed.Products = unlockProductsAt(now, trialUntil, accounts.Configuration.ShoveyIslandLaunchAt)
	responseJSON(writer, 200, listed)
}

func unlockHttpPrices(accounts Accounts, writer ResponseWriter, request *Request) {
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "no-store")
	var reply UnlockPrices
	reply.Products = unlockProductsAt(timeUnix(timeNow()),
		accounts.Configuration.UnlockTrialUntil, accounts.Configuration.ShoveyIslandLaunchAt)
	responseJSON(writer, 200, reply)
}

func unlockHttpGrant(accounts Accounts, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(accounts.Database, request, accounts.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, accounts.Counters, user.Authentication)
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	command := unlockHttpReadCommand(writer, request)
	if command.Product == "" {
		responseError(writer, 400, "invalid grant request")
		return
	}
	owned := unlockOwned(accounts.Database, httpContext(request), user.Value, command.Product)
	if owned.Error != nil {
		responseError(writer, 503, "pack grants unavailable")
		return
	}
	if !owned.Value {
		responseError(writer, 403, "product not unlocked")
		return
	}
	issued := packGrantIssue(accounts.Configuration.WaoziIssuerPrivateKey,
		command.Product, timeUnix(timeNow())+3600, errorsNew("Dew issuer unavailable"))
	if issued.Error != nil {
		responseError(writer, 503, "pack grants unavailable")
		return
	}
	responseJSON(writer, 200, issued)
}
