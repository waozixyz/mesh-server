package main

import (
	"log/slog"
	"strings"
)

type moneroInvoicesReplayCleanup func(*Database, Context, TokenAuthorizationResult, *bool)

func moneroInvoicesCleanupAtReturn(Callback moneroInvoicesReplayCleanup, Database *Database, Context Context, Authorization TokenAuthorizationResult, Completed *bool) {
	Callback(Database, Context, Authorization, Completed)
}

func moneroInvoicesForgetOnFailure(database *Database, context Context, authorization TokenAuthorizationResult, completed *bool) {
	if authorization.Signed && !*(completed) {
		signedTxForget(database, context, authorization.Value)
	}
}

func moneroInvoicesCreditEvent(accountID string, invoice MoneroInvoiceResponse, payment InvoicePaymentState) TokenEventInput {
	var event TokenEventInput
	event.AccountID = accountID
	event.AppID = invoice.AppID
	event.EventType = "credit"
	event.AmountDelta = invoice.TokenUnits
	event.SourceType = "monero"
	event.SourceRef = payment.PaymentID
	return event
}

func moneroInvoicesCreate(monero Monero, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(monero.Database, request, monero.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, monero.Counters, user.Authentication)
		return
	}
	decoded := paymentRequestReadInvoice(writer, request, monero.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		responseError(writer, 400, errorsMessage(decoded.Error))
		return
	}
	if !monero.Configuration.TokenDirectPurchasesEnabled {
		responseError(writer, 503, "direct token purchases disabled")
		return
	}
	var value_0 = monero.Configuration.TokenProducts
	value_1 := decoded.Value.ProductID
	var value_2 optionalTokenProduct
	value_2.Value, value_2.HasValue = value_0[value_1]
	product := value_2
	if !product.HasValue || product.Value.MoneroAtomicAmount <= 0 {
		responseError(writer, 400, "unknown monero product_id")
		return
	}
	existence := appStoreExists(monero.Database, httpContext(request), decoded.Value.AppID)
	if existence.Error != nil {
		slog.Error("monero invoice app lookup", "app", logSafetyLogText(decoded.Value.AppID), "error", existence.Error)
		responseError(writer, 500, "monero invoice failed")
		return
	}
	if !existence.Value {
		responseError(writer, 400, "unknown app_id")
		return
	}
	authorization := tokenPolicyAuthorize(monero.Database, httpContext(request), request, decoded.Body, user.Value, decoded.Value.AppID, "waozi:token", "purchase", monero.Verify, monero.ReplayError)
	if authorization.Authentication.Error != nil || authorization.Authentication.Status != 0 {
		if authorization.Signed {
			signedTxForget(monero.Database, httpContext(request), authorization.Value)
		}
		httpAuthRespond(writer, monero.Counters, authorization.Authentication)
		return
	}
	completed := false
	defer moneroInvoicesCleanupAtReturn(moneroInvoicesForgetOnFailure,
		monero.Database, httpContext(request), authorization, &completed)
	created := moneroInvoiceStoreCreate(monero.Database, httpContext(request), user.Value, decoded.Value.AppID, product.Value, *(monero.Configuration), monero.Unavailable)
	if created.Error != nil {
		slog.Error("create monero invoice", "user", logSafetyLogText(user.Value), "error", created.Error)
		responseError(writer, 500, "monero invoice failed")
		return
	}
	completed = true
	responseJSON(writer, 201, created.Value)
}

func moneroInvoicesRead(monero Monero, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(monero.Database, request, monero.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, monero.Counters, user.Authentication)
		return
	}
	id := strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v1/tokens/purchases/monero/invoices/")
	if !identityValidResourceID(id) {
		responseError(writer, 400, "invalid invoice id")
		return
	}
	invoice := moneroInvoiceStoreInvoice(monero.Database, httpContext(request), user.Value, id)
	if invoice.Error != nil {
		slog.Error("load monero invoice", "user", logSafetyLogText(user.Value), "invoice", logSafetyLogText(id), "error", invoice.Error)
		responseError(writer, 500, "monero invoice failed")
		return
	}
	if !invoice.Found {
		responseError(writer, 404, "invoice not found")
		return
	}
	if invoice.Value.Status == "pending" {
		updated := moneroInvoicesSettle(monero, httpContext(request), user.Value, invoice.Value)
		if updated.Error != nil {
			slog.Warn("monero invoice settlement failed", "user", logSafetyLogText(user.Value), "invoice", logSafetyLogText(id), "error", updated.Error)
		} else if updated.Value.ID != "" {
			invoice.Value = updated.Value
		}
	}
	responseJSON(writer, 200, invoice.Value)
}

func moneroInvoicesExpired(invoice MoneroInvoiceResponse) bool {
	expiresAt := timeParse("2006-01-02T15:04:05Z07:00", invoice.ExpiresAt)
	return expiresAt.Error == nil && timeAfter(timeUTC(timeNow()), expiresAt.Value)

}

func moneroInvoicesSettle(monero Monero, context Context, accountID string, invoice MoneroInvoiceResponse) InvoiceResult {
	var result InvoiceResult
	issuer := tokenPolicyIssuer(*(monero.Configuration), monero.IssuerUnavailable)
	result.Error = issuer.Error
	if result.Error != nil {
		return result
	}
	inspected := moneroWalletInspectInvoice(context, *(monero.Configuration), invoice, monero.Unavailable)
	result.Error = inspected.Error
	if result.Error != nil {
		return result
	}
	if inspected.Value.ConfirmedAtomic >= invoice.AtomicAmount {
		credited := moneroInvoiceStoreCreditPaid(monero.Database, context, issuer.Value, accountID, invoice.ID, inspected.Value.PaymentID, moneroInvoicesCreditEvent(accountID, invoice, inspected.Value), false, monero.IssuerUnavailable)
		result.Error = credited.Error
		if result.Error != nil {
			return result
		}
		return moneroInvoiceStoreInvoice(monero.Database, context, accountID, invoice.ID)
	}
	if moneroInvoicesExpired(invoice) {
		result.Error = moneroInvoiceStoreMarkExpired(monero.Database, context, accountID, invoice.ID)
		if result.Error != nil {
			return result
		}
		return moneroInvoiceStoreInvoice(monero.Database, context, accountID, invoice.ID)
	}
	return result
}

func moneroInvoicesPending(monero Monero, context Context, limit int) Error {
	invoices := moneroInvoiceStorePending(monero.Database, context, limit)
	if invoices.Error != nil {
		return invoices.Error
	}
	for _, item := range invoices.Value {
		updated := moneroInvoicesSettle(monero, context, item.AccountID, item.Invoice)
		if updated.Error != nil {
			slog.Warn("monero invoice reconciliation item failed", "account", logSafetyLogText(item.AccountID), "invoice", logSafetyLogText(item.Invoice.ID), "error", updated.Error)
		}
	}
	return nil
}

func moneroInvoicesReportStuck(monero Monero, invoiceID string, accountID string, payment InvoicePaymentState) {
	notified := syncLoadOrStore(monero.StuckNotified, invoiceID, true)
	if notified.Loaded {
		return
	}
	atomicAdd(&monero.Counters.MoneroStuckInvoices, 1)
	slog.Warn("monero invoice has uncredited funds", "invoice", logSafetyLogText(invoiceID), "account", logSafetyLogText(accountID), "seen_atomic", int64(payment.SeenAtomic), "confirmed_atomic", int64(payment.ConfirmedAtomic))
}

func moneroInvoicesSweepExpired(monero Monero, context Context, limit int) Error {
	if strings.TrimSpace(monero.Configuration.MoneroWalletRPCURL) == "" {
		return nil
	}
	invoices := moneroInvoiceStoreExpired(monero.Database, context, limit)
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
		inspected := moneroWalletInspectInvoice(context, *(monero.Configuration), item.Invoice, monero.Unavailable)
		if inspected.Error != nil {
			slog.Warn("expired monero invoice sweep failed", "invoice", logSafetyLogText(item.Invoice.ID), "error", inspected.Error)
			continue
		}
		if inspected.Value.ConfirmedAtomic >= item.Invoice.AtomicAmount {
			credited := moneroInvoiceStoreCreditPaid(monero.Database, context, issuer.Value, item.AccountID, item.Invoice.ID, inspected.Value.PaymentID, moneroInvoicesCreditEvent(item.AccountID, item.Invoice, inspected.Value), true, monero.IssuerUnavailable)
			if credited.Error != nil {
				slog.Warn("expired monero invoice credit failed", "invoice", logSafetyLogText(item.Invoice.ID), "error", credited.Error)
				continue
			}
			slog.Info("credited late monero invoice payment", "invoice", logSafetyLogText(item.Invoice.ID), "account", logSafetyLogText(item.AccountID), "payment", logSafetyLogText(inspected.Value.PaymentID))
			continue
		}
		if inspected.Value.SeenAtomic > 0 {
			moneroInvoicesReportStuck(monero, item.Invoice.ID, item.AccountID, inspected.Value)
		}
	}
	return nil
}

func moneroInvoicesRun(monero Monero, context Context, interval Duration) {
	if int64(interval) <= 0 {
		interval = Duration(60000000000)
	}
	ticker := timeNewTicker(interval)
	defer ticker.Stop()
	var cases [2]ReflectSelectCase
	cases[0] = selectReceive(contextDone(context))
	cases[1] = selectReceive(timeTickerChannel(ticker))
	for {
		pendingError := moneroInvoicesPending(monero, context, 100)
		if pendingError != nil {
			slog.Warn("monero invoice reconciliation failed", "error", pendingError)
		}
		expiredError := moneroInvoicesSweepExpired(monero, context, 50)
		if expiredError != nil {
			slog.Warn("monero expired invoice sweep failed", "error", expiredError)
		}
		finalityError := referralMoneroReconcile(monero.Database, context, *(monero.Configuration))
		if finalityError != nil {
			slog.Warn("monero invoice finality reconciliation failed", "error", finalityError)
		}
		depositError := moneroDepositsReconcile(monero, context)
		if depositError != nil {
			slog.Warn("monero account deposit reconciliation failed", "error", depositError)
		}
		selected := selectSelect(cases[:2:2])
		if selected.Chosen == 0 {
			return
		}
	}
}
