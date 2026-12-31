package server

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"

	"mesh/internal/authn"
	"mesh/internal/ledger"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

type optionalTokenProduct struct {
	HasValue bool
	Value    protocol.TokenProduct
}

func googlePlayHTTPForgetOnFailure(database *sql.DB, ctx context.Context, authorization TokenAuthorizationResult, completed *bool) {
	if authorization.Signed && !*(completed) {
		signedTxForget(database, ctx, authorization.Value)
	}
}

func googlePlayHTTPPaymentError(writer http.ResponseWriter, failure error) {
	if errors.Is(failure, ledger.ErrPaymentUnavailable) {
		transport.WriteError(writer, 503, "payment verifier unavailable")
		return
	}
	transport.WriteError(writer, 400, failure.Error())
}

// Every host app opens Entity's shared Dew page, which buys as "entity". The
// credit always belongs to the app that Google Play sold it in.
func googlePlayHTTPAppAllowed(trustedApp string, appID string) bool {
	return appID == trustedApp || appID == EntityAppID
}

func googlePlayHTTPVerify(server Tokens, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(server.Database, request, server.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, server.Counters, user.Authentication)
		return
	}
	decoded := ledger.PaymentRequestReadGoogle(writer, request, server.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		transport.WriteError(writer, 400, decoded.Error.Error())
		return
	}
	issuer := tokenPolicyIssuer(*(server.Configuration), server.IssuerUnavailable)
	if issuer.Error != nil {
		transport.WriteError(writer, 503, "token issuer unavailable")
		return
	}
	trustedApp := settings.GoogleApp(*(server.Configuration), decoded.Value.PackageName)
	if trustedApp == "" || !googlePlayHTTPAppAllowed(trustedApp, decoded.Value.AppID) {
		transport.WriteError(writer, 400, "package app mismatch")
		return
	}
	var product optionalTokenProduct
	product.Value, product.HasValue = server.Configuration.TokenProducts[decoded.Value.ProductID]
	if !product.HasValue {
		transport.WriteError(writer, 400, "unknown product_id")
		return
	}
	existence := appStoreExists(server.Database, request.Context(), decoded.Value.AppID)
	if existence.Error != nil {
		slog.Error("google token purchase app lookup", "app", transport.LogText(decoded.Value.AppID), "error", existence.Error)
		transport.WriteError(writer, 500, "token purchase failed")
		return
	}
	if !existence.Value {
		transport.WriteError(writer, 400, "unknown app_id")
		return
	}
	authorization := tokenPolicyAuthorize(server.Database, request.Context(), request, decoded.Body, user.Value, decoded.Value.AppID, "waozi:token", "purchase", server.Verify, server.ReplayError)
	if authorization.Authentication.Error != nil || authorization.Authentication.Status != 0 {
		if authorization.Signed {
			signedTxForget(server.Database, request.Context(), authorization.Value)
		}
		authn.Respond(writer, server.Counters, authorization.Authentication)
		return
	}
	completed := false
	defer googlePlayHTTPForgetOnFailure(server.Database, request.Context(), authorization, &completed)
	if int64(len(server.Configuration.GooglePackageNames)) >
		0 && !server.Configuration.GooglePackageNames[decoded.Value.PackageName] {
		transport.WriteError(writer, 400, "package not allowed")
		return
	}
	schemaError := googlePlayReconciliationEnsure(server.Database, request.Context())
	if schemaError != nil {
		transport.WriteError(writer, 500, "google purchase lifecycle unavailable")
		return
	}
	refunds := googlePlayReconciliationReconcileRecentRefunds(server.Database, request.Context(), *(server.Configuration), decoded.Value.PackageName, issuer.Value, server.IssuerUnavailable)
	if refunds.Error != nil {
		slog.Warn("google refund reconciliation deferred", "package", decoded.Value.PackageName, "error", refunds.Error)
	}
	inspected := googlePlayInspectPurchase(request.Context(),
		*(server.Configuration), decoded.Value)
	if inspected.Error != nil {
		googlePlayHTTPPaymentError(writer, inspected.Error)
		return
	}
	quantity := inspected.Quantity
	if quantity < 1 || product.Value.TokenUnits > int64(9223372036854775807)/quantity {
		transport.WriteError(writer, 400, "invalid google purchase quantity")
		return
	}
	paidUnits := product.Value.TokenUnits * quantity
	credited := googlePlayReconciliationProcessPurchase(server.Database, request.Context(), issuer.Value, server.IssuerUnavailable, inspected, decoded.Value, user.Value, trustedApp, paidUnits)
	if credited.Error != nil {
		slog.Error("google token credit", "user", transport.LogText(user.Value), "payment", transport.LogText(inspected.PaymentID), "error", credited.Error)
		transport.WriteError(writer, 500, "token credit failed")
		return
	}
	if credited.BindingMissing {
		transport.WriteError(writer, 409, "google purchase account binding required")
		return
	}
	consumed := googlePlayReconciliationRetryConsume(server.Database, request.Context(), *(server.Configuration), inspected.PaymentID)
	if consumed.Error != nil {
		slog.Warn("google purchase consume retry deferred", "user", transport.LogText(user.Value), "payment", transport.LogText(inspected.PaymentID), "error", consumed.Error)
	}
	balance := tokenLedgerBalance(server.Database, request.Context(), user.Value, "waozi:token")
	if balance.Error != nil {
		transport.WriteError(writer, 500, "token balance failed")
		return
	}
	completed = true
	var purchase protocol.TokenPurchaseResponse
	purchase.Status = "ok"
	purchase.Balance = balance.Value
	purchase.Receipt = credited.Receipt
	transport.WriteJSON(writer, 200, purchase)
}
