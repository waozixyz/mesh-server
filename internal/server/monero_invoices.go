package server

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/date"
	"mesh/internal/ledger"
	"mesh/internal/protocol"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

func moneroInvoicesForgetOnFailure(database *sql.DB, ctx context.Context, authorization TokenAuthorizationResult, completed *bool) {
	if authorization.Signed && !*(completed) {
		signedTxForget(database, ctx, authorization.Value)
	}
}

func moneroInvoicesCreditEvent(accountID string, invoice protocol.MoneroInvoiceResponse, payment InvoicePaymentState) ledger.TokenEventInput {
	var event ledger.TokenEventInput
	event.AccountID = accountID
	event.AppID = invoice.AppID
	event.EventType = "credit"
	event.AmountDelta = invoice.TokenUnits
	event.SourceType = "monero"
	event.SourceRef = payment.PaymentID
	return event
}

func moneroInvoicesCreate(monero Monero, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(monero.Database, request, monero.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, monero.Counters, user.Authentication)
		return
	}
	decoded := ledger.PaymentRequestReadInvoice(writer, request, monero.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		transport.WriteError(writer, 400, decoded.Error.Error())
		return
	}
	if !monero.Configuration.TokenDirectPurchasesEnabled {
		transport.WriteError(writer, 503, "direct token purchases disabled")
		return
	}
	var product optionalTokenProduct
	product.Value, product.HasValue = monero.Configuration.TokenProducts[decoded.Value.ProductID]
	if !product.HasValue || product.Value.MoneroAtomicAmount <= 0 {
		transport.WriteError(writer, 400, "unknown monero product_id")
		return
	}
	existence := appStoreExists(monero.Database, request.Context(), decoded.Value.AppID)
	if existence.Error != nil {
		slog.Error("monero invoice app lookup", "app", transport.LogText(decoded.Value.AppID), "error", existence.Error)
		transport.WriteError(writer, 500, "monero invoice failed")
		return
	}
	if !existence.Value {
		transport.WriteError(writer, 400, "unknown app_id")
		return
	}
	authorization := tokenPolicyAuthorize(monero.Database, request.Context(), request, decoded.Body, user.Value, decoded.Value.AppID, "waozi:token", "purchase", monero.Verify, monero.ReplayError)
	if authorization.Authentication.Error != nil || authorization.Authentication.Status != 0 {
		if authorization.Signed {
			signedTxForget(monero.Database, request.Context(), authorization.Value)
		}
		authn.Respond(writer, monero.Counters, authorization.Authentication)
		return
	}
	completed := false
	defer moneroInvoicesForgetOnFailure(monero.Database, request.Context(), authorization, &completed)
	created := moneroInvoiceStoreCreate(monero.Database, request.Context(), user.Value, decoded.Value.AppID, product.Value, *(monero.Configuration), monero.Unavailable)
	if created.Error != nil {
		slog.Error("create monero invoice", "user", transport.LogText(user.Value), "error", created.Error)
		transport.WriteError(writer, 500, "monero invoice failed")
		return
	}
	completed = true
	transport.WriteJSON(writer, 201, created.Value)
}

func moneroInvoicesRead(monero Monero, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(monero.Database, request, monero.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, monero.Counters, user.Authentication)
		return
	}
	id := strings.TrimPrefix(request.URL.Path, "/api/v1/tokens/purchases/monero/invoices/")
	if !wire.ValidResourceID(id) {
		transport.WriteError(writer, 400, "invalid invoice id")
		return
	}
	invoice := moneroInvoiceStoreInvoice(monero.Database, request.Context(), user.Value, id)
	if invoice.Error != nil {
		slog.Error("load monero invoice", "user", transport.LogText(user.Value), "invoice", transport.LogText(id), "error", invoice.Error)
		transport.WriteError(writer, 500, "monero invoice failed")
		return
	}
	if !invoice.Found {
		transport.WriteError(writer, 404, "invoice not found")
		return
	}
	if invoice.Value.Status == "pending" {
		updated := moneroInvoicesSettle(monero, request.Context(), user.Value, invoice.Value)
		if updated.Error != nil {
			slog.Warn("monero invoice settlement failed", "user", transport.LogText(user.Value), "invoice", transport.LogText(id), "error", updated.Error)
		} else if updated.Value.ID != "" {
			invoice.Value = updated.Value
		}
	}
	transport.WriteJSON(writer, 200, invoice.Value)
}

func moneroInvoicesExpired(invoice protocol.MoneroInvoiceResponse) bool {
	expiresAt := date.Parse("2006-01-02T15:04:05Z07:00", invoice.ExpiresAt)
	return expiresAt.Error == nil && time.Now().UTC().After(expiresAt.Value)
}

func moneroInvoicesSettle(monero Monero, ctx context.Context, accountID string, invoice protocol.MoneroInvoiceResponse) InvoiceResult {
	var result InvoiceResult
	issuer := tokenPolicyIssuer(*(monero.Configuration), monero.IssuerUnavailable)
	result.Error = issuer.Error
	if result.Error != nil {
		return result
	}
	inspected := moneroWalletInspectInvoice(ctx, *(monero.Configuration), invoice, monero.Unavailable)
	result.Error = inspected.Error
	if result.Error != nil {
		return result
	}
	if inspected.Value.ConfirmedAtomic >= invoice.AtomicAmount {
		credited := moneroInvoiceStoreCreditPaid(monero.Database, ctx, issuer.Value, accountID, invoice.ID, inspected.Value.PaymentID, moneroInvoicesCreditEvent(accountID, invoice, inspected.Value), false, monero.IssuerUnavailable)
		result.Error = credited.Error
		if result.Error != nil {
			return result
		}
		return moneroInvoiceStoreInvoice(monero.Database, ctx, accountID, invoice.ID)
	}
	if moneroInvoicesExpired(invoice) {
		result.Error = moneroInvoiceStoreMarkExpired(monero.Database, ctx, accountID, invoice.ID)
		if result.Error != nil {
			return result
		}
		return moneroInvoiceStoreInvoice(monero.Database, ctx, accountID, invoice.ID)
	}
	return result
}

func moneroInvoicesPending(monero Monero, ctx context.Context, limit int) error {
	invoices := moneroInvoiceStorePending(monero.Database, ctx, limit)
	if invoices.Error != nil {
		return invoices.Error
	}
	for _, item := range invoices.Value {
		updated := moneroInvoicesSettle(monero, ctx, item.AccountID, item.Invoice)
		if updated.Error != nil {
			slog.Warn("monero invoice reconciliation item failed", "account", transport.LogText(item.AccountID), "invoice", transport.LogText(item.Invoice.ID), "error", updated.Error)
		}
	}
	return nil
}

func moneroInvoicesReportStuck(monero Monero, invoiceID string, accountID string, payment InvoicePaymentState) {
	notified := syncLoadOrStore(monero.StuckNotified, invoiceID, true)
	if notified.Loaded {
		return
	}
	monero.Counters.MoneroStuckInvoices.Add(1)
	slog.Warn("monero invoice has uncredited funds", "invoice", transport.LogText(invoiceID), "account", transport.LogText(accountID), "seen_atomic", int64(payment.SeenAtomic), "confirmed_atomic", int64(payment.ConfirmedAtomic))
}

func moneroInvoicesSweepExpired(monero Monero, ctx context.Context, limit int) error {
	if strings.TrimSpace(monero.Configuration.MoneroWalletRPCURL) == "" {
		return nil
	}
	invoices := moneroInvoiceStoreExpired(monero.Database, ctx, limit)
	if invoices.Error != nil {
		return invoices.Error
	}
	if len(invoices.Value) == 0 {
		return nil
	}
	issuer := tokenPolicyIssuer(*(monero.Configuration), monero.IssuerUnavailable)
	if issuer.Error != nil {
		return issuer.Error
	}
	for _, item := range invoices.Value {
		inspected := moneroWalletInspectInvoice(ctx, *(monero.Configuration), item.Invoice, monero.Unavailable)
		if inspected.Error != nil {
			slog.Warn("expired monero invoice sweep failed", "invoice", transport.LogText(item.Invoice.ID), "error", inspected.Error)
			continue
		}
		if inspected.Value.ConfirmedAtomic >= item.Invoice.AtomicAmount {
			credited := moneroInvoiceStoreCreditPaid(monero.Database, ctx, issuer.Value, item.AccountID, item.Invoice.ID, inspected.Value.PaymentID, moneroInvoicesCreditEvent(item.AccountID, item.Invoice, inspected.Value), true, monero.IssuerUnavailable)
			if credited.Error != nil {
				slog.Warn("expired monero invoice credit failed", "invoice", transport.LogText(item.Invoice.ID), "error", credited.Error)
				continue
			}
			slog.Info("credited late monero invoice payment", "invoice", transport.LogText(item.Invoice.ID), "account", transport.LogText(item.AccountID), "payment", transport.LogText(inspected.Value.PaymentID))
			continue
		}
		if inspected.Value.SeenAtomic > 0 {
			moneroInvoicesReportStuck(monero, item.Invoice.ID, item.AccountID, inspected.Value)
		}
	}
	return nil
}

func moneroInvoicesRun(monero Monero, ctx context.Context, interval time.Duration) {
	if int64(interval) <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		pendingError := moneroInvoicesPending(monero, ctx, 100)
		if pendingError != nil {
			slog.Warn("monero invoice reconciliation failed", "error", pendingError)
		}
		expiredError := moneroInvoicesSweepExpired(monero, ctx, 50)
		if expiredError != nil {
			slog.Warn("monero expired invoice sweep failed", "error", expiredError)
		}
		finalityError := referralMoneroReconcile(monero.Database, ctx, *(monero.Configuration))
		if finalityError != nil {
			slog.Warn("monero invoice finality reconciliation failed", "error", finalityError)
		}
		depositError := moneroDepositsReconcile(monero, ctx)
		if depositError != nil {
			slog.Warn("monero account deposit reconciliation failed", "error", depositError)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
