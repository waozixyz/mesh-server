package main

import "log/slog"

type googlePlayHttpReplayCleanup func(*Database, Context, TokenAuthorizationResult, *bool)

type optionalTokenProduct struct {
	HasValue bool
	Value    TokenProduct
}

func googlePlayHttpCleanupAtReturn(Callback googlePlayHttpReplayCleanup, Database *Database, Context Context, Authorization TokenAuthorizationResult, Completed *bool) {
	Callback(Database, Context, Authorization, Completed)
}

func googlePlayHttpForgetOnFailure(database *Database, context Context, authorization TokenAuthorizationResult, completed *bool) {
	if authorization.Signed && !*(completed) {
		signedTxForget(database, context, authorization.Value)
	}
}

func googlePlayHttpPaymentError(writer ResponseWriter, failure Error) {
	if errorsIs(failure, errPaymentUnavailable) {
		responseError(writer, 503, "payment verifier unavailable")
		return
	}
	responseError(writer, 400, errorsMessage(failure))
}

func googlePlayHttpVerify(server Tokens, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(server.Database, request, server.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, server.Counters, user.Authentication)
		return
	}
	decoded := paymentRequestReadGoogle(writer, request, server.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		responseError(writer, 400, errorsMessage(decoded.Error))
		return
	}
	issuer := tokenPolicyIssuer(*(server.Configuration), server.IssuerUnavailable)
	if issuer.Error != nil {
		responseError(writer, 503, "token issuer unavailable")
		return
	}
	trustedApp := configGoogleApp(*(server.Configuration), decoded.Value.PackageName)
	if trustedApp == "" || trustedApp != decoded.Value.AppID {
		responseError(writer, 400, "package app mismatch")
		return
	}
	var value_0 = server.Configuration.TokenProducts
	value_1 := decoded.Value.ProductID
	var value_2 optionalTokenProduct
	value_2.Value, value_2.HasValue = value_0[value_1]
	product := value_2
	if !product.HasValue {
		responseError(writer, 400, "unknown product_id")
		return
	}
	existence := appStoreExists(server.Database, httpContext(request), decoded.Value.AppID)
	if existence.Error != nil {
		slog.Error("google token purchase app lookup", "app", logSafetyLogText(decoded.Value.AppID), "error", existence.Error)
		responseError(writer, 500, "token purchase failed")
		return
	}
	if !existence.Value {
		responseError(writer, 400, "unknown app_id")
		return
	}
	authorization := tokenPolicyAuthorize(server.Database, httpContext(request), request, decoded.Body, user.Value, decoded.Value.AppID, "waozi:token", "purchase", server.Verify, server.ReplayError)
	if authorization.Authentication.Error != nil || authorization.Authentication.Status != 0 {
		if authorization.Signed {
			signedTxForget(server.Database, httpContext(request), authorization.Value)
		}
		httpAuthRespond(writer, server.Counters, authorization.Authentication)
		return
	}
	completed := false
	defer googlePlayHttpCleanupAtReturn(googlePlayHttpForgetOnFailure,
		server.Database, httpContext(request), authorization, &completed)
	if int64(len(server.Configuration.GooglePackageNames)) >
		0 && !server.Configuration.GooglePackageNames[decoded.Value.PackageName] {
		responseError(writer, 400, "package not allowed")
		return
	}
	schemaError := googlePlayReconciliationEnsure(server.Database, httpContext(request))
	if schemaError != nil {
		responseError(writer, 500, "google purchase lifecycle unavailable")
		return
	}
	refunds := googlePlayReconciliationReconcileRecentRefunds(server.Database, httpContext(request), *(server.Configuration), decoded.Value.PackageName, issuer.Value, server.IssuerUnavailable)
	if refunds.Error != nil {
		slog.Warn("google refund reconciliation deferred", "package", decoded.Value.PackageName, "error", refunds.Error)
	}
	inspected := googlePlayInspectPurchase(httpContext(request),
		*(server.Configuration), decoded.Value)
	if inspected.Error != nil {
		googlePlayHttpPaymentError(writer, inspected.Error)
		return
	}
	quantity := inspected.Quantity
	if quantity < 1 || product.Value.TokenUnits > int64(9223372036854775807)/quantity {
		responseError(writer, 400, "invalid google purchase quantity")
		return
	}
	paidUnits := product.Value.TokenUnits * quantity
	credited := googlePlayReconciliationProcessPurchase(server.Database, httpContext(request), issuer.Value, server.IssuerUnavailable, inspected, decoded.Value, user.Value, decoded.Value.AppID, paidUnits)
	if credited.Error != nil {
		slog.Error("google token credit", "user", logSafetyLogText(user.Value), "payment", logSafetyLogText(inspected.PaymentID), "error", credited.Error)
		responseError(writer, 500, "token credit failed")
		return
	}
	if credited.BindingMissing {
		responseError(writer, 409, "google purchase account binding required")
		return
	}
	consumed := googlePlayReconciliationRetryConsume(server.Database, httpContext(request), *(server.Configuration), inspected.PaymentID)
	if consumed.Error != nil {
		slog.Warn("google purchase consume retry deferred", "user", logSafetyLogText(user.Value), "payment", logSafetyLogText(inspected.PaymentID), "error", consumed.Error)
	}
	balance := tokenLedgerBalance(server.Database, httpContext(request), user.Value, "waozi:token")
	if balance.Error != nil {
		responseError(writer, 500, "token balance failed")
		return
	}
	completed = true
	var purchase TokenPurchaseResponse
	purchase.Status = "ok"
	purchase.Balance = balance.Value
	purchase.Receipt = credited.Receipt
	responseJSON(writer, 200, purchase)
}
