package main

import (
	"log/slog"
)

type LifecycleRecord struct {
	Provider        string
	PurchaseToken   string
	PackageName     string
	ProductID       string
	AppID           string
	AccountID       string
	AccountBinding  string
	OrderID         string
	State           string
	Amount          int64
	ReceiptID       string
	RefundReceiptID string
	VoidedMillis    int64
}

type LifecycleResult struct {
	Value LifecycleRecord
	Found bool
	Error Error
}

type PaymentRecord struct {
	ReceiptID string
	AccountID string
	AssetID   string
	Amount    int64
}

type PaymentLookup struct {
	Value PaymentRecord
	Found bool
	Error Error
}

type PurchaseResult struct {
	Receipt        TokenReceipt
	BindingMissing bool
	Created        bool
	Error          Error
}

type ConsumeRetryResult struct {
	Consumed bool
	Error    Error
}

type PendingConsumeResult struct {
	Attempted int64
	Consumed  int64
	Error     Error
}

type RefundResult struct {
	Compensated int64
	Error       Error
}

type googlePlayReconciliationTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

func googlePlayReconciliationBeginTransaction(Database *Database, Context Context, Options *TransactionOptions) googlePlayReconciliationTransactionResult {
	var result googlePlayReconciliationTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

var ProviderName = "google_play"
var RecentRefundMillis int64 = 2592000000

func googlePlayReconciliationStopped(value Context) bool {
	return value.Err() !=
		nil
}

func googlePlayReconciliationEnsure(database *Database, context Context) Error {
	value_0 := `CREATE TABLE IF NOT EXISTS google_play_purchase_lifecycle (
    provider TEXT NOT NULL DEFAULT 'google_play',
    purchase_token TEXT NOT NULL,
    package_name TEXT NOT NULL,
    product_id TEXT NOT NULL,
    app_id TEXT NOT NULL DEFAULT '',
    account_id TEXT NOT NULL DEFAULT '',
    account_binding TEXT NOT NULL DEFAULT '',
    order_id TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL CHECK(state IN ('binding_missing','consume_pending','consumed','refunded')),
    amount INTEGER NOT NULL,
    receipt_id TEXT NOT NULL DEFAULT '',
    refund_receipt_id TEXT NOT NULL DEFAULT '',
    voided_millis INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY(provider,purchase_token)
);
CREATE INDEX IF NOT EXISTS google_play_purchase_lifecycle_consume_pending
ON google_play_purchase_lifecycle(state,created_at);
`
	written := sqlExec(database, context, value_0, nil)
	if written.Error != nil {
		return written.Error
	}
	value_2 := googlePlayQuantitiesSchemaSQL()
	return sqlExec(database, context, value_2, nil).
		Error
}

func googlePlayReconciliationRun(database *Database, context Context, configuration Config, unavailable Error, interval Duration) {
	if int64(interval) <= 0 {
		interval = Duration(60000000000)
	}
	ticker := timeNewTicker(interval)
	defer ticker.Stop()
	var cases [2]ReflectSelectCase
	cases[0] = selectReceive(contextDone(context))
	cases[1] = selectReceive(timeTickerChannel(ticker))
	for !googlePlayReconciliationStopped(context) {
		failure := googlePlayReconciliationReconcile(database, context, configuration, unavailable)
		if failure != nil && !googlePlayReconciliationStopped(context) {
			slog.Error("google purchase reconciliation failed", "error", failure)
		}
		if selectSelect(cases[:2:2]).
			Chosen == 0 {
			return
		}
	}
}

func googlePlayReconciliationReconcile(database *Database, context Context, configuration Config, unavailable Error) Error {
	failure := googlePlayReconciliationEnsure(database, context)
	if failure != nil {
		return failure
	}
	issuer := tokenPolicyIssuer(configuration, unavailable)
	if issuer.Error != nil {
		return issuer.Error
	}
	var packages []string
	value_0 := "SELECT DISTINCT package_name FROM google_play_purchase_lifecycle WHERE provider='google_play' ORDER BY package_name"
	queried := sqlQuery(database, context, value_0, nil)
	if queried.Error != nil {
		return queried.Error
	}
	defer ignoreCleanupError(queried.Value.Close)
	for sqlNext(queried.Value) {
		packageName := ""
		destinations := []any{&packageName}
		failure = sqlScanRows(queried.Value, destinations)
		if failure != nil {
			return failure
		}
		packages = append(packages, packageName)
	}
	failure = sqlRowsError(queried.Value)
	if failure != nil {
		return failure
	}
	failure = sqlCloseRows(queried.Value)
	if failure != nil {
		return failure
	}
	pending := googlePlayReconciliationReconcilePendingConsumes(database, context, configuration)
	failure = pending.Error
	for _, packageName := range packages {
		refunded := googlePlayReconciliationReconcileRecentRefunds(database, context, configuration, packageName, issuer.Value, unavailable)
		if refunded.Error != nil {
			failure = refunded.Error
		}
	}
	watched := googlePlayReconciliationReconcileSnapshotWatch(database, context, configuration, issuer.Value, unavailable)
	if watched != nil {
		failure = watched
	}
	return failure
}

func googlePlayReconciliationLoadLifecycleTx(transaction *SQLTransaction, context Context, purchaseToken string) LifecycleResult {
	var result LifecycleResult
	var record LifecycleRecord
	arguments := [2]any{"google_play", purchaseToken}
	destinations := [13]any{&record.Provider, &record.PurchaseToken, &record.PackageName, &record.ProductID, &record.AppID, &record.AccountID, &record.AccountBinding, &record.OrderID, &record.State, &record.Amount, &record.ReceiptID, &record.RefundReceiptID, &record.VoidedMillis}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, `SELECT provider,purchase_token,package_name,product_id,app_id,account_id,account_binding,order_id,state,amount,receipt_id,refund_receipt_id,voided_millis
FROM google_play_purchase_lifecycle
WHERE provider=?1 AND purchase_token=?2`, arguments[:2:2]),
		destinations[:13:13])
	if result.Error == nil {
		result.Value = record
		result.Found = true
		return result
	}
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
	}
	return result
}

func googlePlayReconciliationLoadPaymentTx(transaction *SQLTransaction, context Context, paymentID string) PaymentLookup {
	var result PaymentLookup
	var record PaymentRecord
	arguments := [2]any{"google_play", paymentID}
	destinations := [4]any{&record.ReceiptID, &record.AccountID, &record.AssetID, &record.Amount}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, `SELECT receipt_id,account_id,asset_id,amount
FROM token_processed_payments
WHERE provider=?1 AND provider_payment_id=?2`, arguments[:2:2]),
		destinations[:4:4])
	if result.Error == nil {
		result.Value = record
		result.Found = true
		return result
	}
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
	}
	return result
}

func googlePlayReconciliationInsertMissingBindingTx(transaction *SQLTransaction, context Context, inspected GooglePurchaseResult, purchase GooglePurchaseVerifyRequest, amount int64) Error {
	arguments := [7]any{"google_play", inspected.PaymentID, purchase.PackageName, purchase.ProductID, "binding_missing", amount, inspected.OrderID}
	written := sqlExecTx(transaction, context, `INSERT INTO google_play_purchase_lifecycle(provider,purchase_token,package_name,product_id,app_id,state,amount,order_id)
VALUES(?1,?2,?3,?4,'',?5,?6,?7)`, arguments[:7:7])
	return written.Error
}

func googlePlayReconciliationInsertLifecycleTx(transaction *SQLTransaction, context Context, record LifecycleRecord) Error {
	arguments := [13]any{record.Provider, record.PurchaseToken, record.PackageName, record.ProductID, record.AppID, record.AccountID, record.AccountBinding, record.OrderID, record.State, record.Amount, record.ReceiptID, record.RefundReceiptID, record.VoidedMillis}
	written := sqlExecTx(transaction, context, `INSERT INTO google_play_purchase_lifecycle(provider,purchase_token,package_name,product_id,app_id,account_id,account_binding,order_id,state,amount,receipt_id,refund_receipt_id,voided_millis)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)`, arguments[:13:13])
	return written.Error
}

func googlePlayReconciliationClaimBindingTx(transaction *SQLTransaction, context Context, inspected GooglePurchaseResult, accountID string, appID string, amount int64, receiptID string, state string) Error {
	arguments := [7]any{appID, accountID, inspected.AccountBinding, state, receiptID, "google_play", inspected.PaymentID}
	written := sqlExecTx(transaction, context, `UPDATE google_play_purchase_lifecycle
SET app_id=?1,account_id=?2,account_binding=?3,state=?4,receipt_id=?5,updated_at=CURRENT_TIMESTAMP
WHERE provider=?6 AND purchase_token=?7 AND state='binding_missing'`, arguments[:7:7])
	if written.Error != nil {
		return written.Error
	}
	affected := sqlRowsAffected(written.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value != 1 {
		return errorsNew("google purchase lifecycle changed")
	}
	return nil
}

func googlePlayReconciliationAdoptLegacyPaymentTx(transaction *SQLTransaction, context Context, inspected GooglePurchaseResult, purchase GooglePurchaseVerifyRequest, accountID string, amount int64) PurchaseResult {
	var result PurchaseResult
	if inspected.AccountBinding != "" && inspected.AccountBinding != googlePlayAccountBinding(accountID) {
		result.Error = errorsNew("google purchase account mismatch")
		return result
	}
	legacy := googlePlayReconciliationLoadPaymentTx(transaction, context, inspected.Value)
	result.Error = legacy.Error
	if result.Error != nil || !legacy.Found {
		return result
	}
	if legacy.Value.AccountID != accountID || legacy.Value.AssetID != "waozi:token" || legacy.Value.Amount != amount {
		result.Error = errorsNew("google purchase legacy account mismatch")
		return result
	}
	loaded := tokenLedgerByIDTx(transaction, context, legacy.Value.ReceiptID)
	result.Error = loaded.Error
	if result.Error != nil {
		return result
	}
	if !loaded.Found || loaded.Value.SourceType != "google_play" || loaded.Value.SourceRef != inspected.Value || loaded.Value.AccountID != accountID || loaded.Value.AmountDelta != amount {
		result.Error = errorsNew("google purchase legacy receipt mismatch")
		return result
	}
	existing := googlePlayReconciliationLoadPaymentTx(transaction, context, inspected.PaymentID)
	result.Error = existing.Error
	if result.Error != nil {
		return result
	}
	if !existing.Found {
		arguments := [6]any{"google_play", inspected.PaymentID, accountID, "waozi:token", amount, legacy.Value.ReceiptID}
		written := sqlExecTx(transaction, context, `INSERT INTO token_processed_payments(provider,provider_payment_id,account_id,asset_id,amount,receipt_id)
VALUES(?1,?2,?3,?4,?5,?6)`, arguments[:6:6])
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
	} else if existing.Value.ReceiptID != legacy.Value.ReceiptID {
		result.Error = errorsNew("google purchase token collision")
		return result
	}
	result.Receipt = loaded.Value
	return result
}

func googlePlayReconciliationProcessPurchase(database *Database, context Context, signer PrivateKey, unavailable Error, inspected GooglePurchaseResult, purchase GooglePurchaseVerifyRequest, accountID string, appID string, amount int64) PurchaseResult {
	var result PurchaseResult
	if inspected.Error != nil || inspected.PaymentID == "" || inspected.PaymentID != purchase.PurchaseToken || amount <= 0 {
		result.Error = errorsNew("invalid google purchase")
		return result
	}
	begun := googlePlayReconciliationBeginTransaction(database, context, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(begun.Value.Rollback)
	quantity := inspected.Quantity
	if quantity == 0 {
		quantity = 1
	}
	result.Error = googlePlayQuantitiesRecordTx(begun.Value, context, inspected.PaymentID, quantity)
	if result.Error != nil {
		return result
	}
	var snapshot int64 = -1
	if inspected.HasRefundableQuantity {
		snapshot = quantity - inspected.RefundableQuantity
	}
	result.Error = googlePlayQuantitiesRecordProofTx(begun.Value, context, inspected.PaymentID, inspected.PaymentKind, snapshot, timeNow().UnixMilli())
	if result.Error != nil {
		return result
	}
	existing := googlePlayReconciliationLoadLifecycleTx(begun.Value, context, inspected.PaymentID)
	result.Error = existing.Error
	if result.Error != nil {
		return result
	}
	expectedBinding := googlePlayAccountBinding(accountID)
	if existing.Found {
		record := existing.Value
		if record.Provider != "google_play" || record.PurchaseToken != inspected.PaymentID || record.PackageName != purchase.PackageName || record.ProductID != purchase.ProductID || record.Amount != amount {
			result.Error = errorsNew("google purchase lifecycle mismatch")
			return result
		}
		if record.OrderID != "" && inspected.OrderID != record.OrderID {
			result.Error = errorsNew("google purchase order mismatch")
			return result
		}
		if record.AccountID != "" && record.AccountID != accountID {
			result.Error = errorsNew("google purchase account mismatch")
			return result
		}
		if record.AccountBinding != "" && inspected.AccountBinding != "" && record.AccountBinding != inspected.AccountBinding {
			result.Error = errorsNew("google purchase account mismatch")
			return result
		}
		if record.State == "refunded" {
			result.Error = errorsNew("google purchase refunded")
			return result
		}
		if inspected.PurchaseState != 0 {
			result.Error = errorsNew("google purchase is not purchased")
			return result
		}
		if record.State == "binding_missing" {
			if inspected.AccountBinding != "" && inspected.AccountBinding != expectedBinding {
				result.Error = errorsNew("google purchase account mismatch")
				return result
			}
			legacy := googlePlayReconciliationAdoptLegacyPaymentTx(begun.Value, context, inspected, purchase, accountID, amount)
			if legacy.Error != nil {
				result.Error = legacy.Error
				return result
			}
			if legacy.Receipt.ReceiptID == "" && inspected.AccountBinding != expectedBinding {
				result.BindingMissing = true
				result.Error = sqlCommit(begun.Value)
				return result
			}
			if legacy.Receipt.ReceiptID == "" && inspected.ConsumptionState == 1 {
				result.Error = errorsNew("google purchase already consumed")
				return result
			}
			state := "consume_pending"
			if inspected.ConsumptionState == 1 {
				state = "consumed"
			}
			if legacy.Receipt.ReceiptID == "" {
				credited := googlePlayReconciliationCreditNewPurchase(begun.Value, context, signer, unavailable, inspected, purchase, accountID, appID, amount)
				if credited.Error != nil {
					result.Error = credited.Error
					return result
				}
				result.Receipt = credited.Receipt
			} else {
				result.Receipt = legacy.Receipt
			}
			result.Error = googlePlayReconciliationClaimBindingTx(begun.Value, context, inspected, accountID, appID, amount, result.Receipt.ReceiptID, state)
			if result.Error != nil {
				return result
			}
			result.Created = true
		} else {
			var event TokenEventInput
			event.AccountID = record.AccountID
			event.AppID = record.AppID
			event.EventType = "credit"
			event.AmountDelta = amount
			event.SourceType = "google_play"
			event.SourceRef = inspected.PaymentID
			credited := tokenLedgerCreditPaymentTx(begun.Value, context, signer, "google_play", inspected.PaymentID, event, unavailable)
			result.Error = credited.Error
			if result.Error != nil {
				return result
			}
			result.Receipt = credited.Value
		}
	} else {
		if inspected.PurchaseState != 0 {
			result.Error = errorsNew("google purchase is not purchased")
			return result
		}
		legacy := googlePlayReconciliationAdoptLegacyPaymentTx(begun.Value, context, inspected, purchase, accountID, amount)
		result.Error = legacy.Error
		if result.Error != nil {
			return result
		}
		state := "consume_pending"
		if legacy.Receipt.ReceiptID == "" {
			if inspected.AccountBinding != expectedBinding {
				result.Error = googlePlayReconciliationInsertMissingBindingTx(begun.Value, context, inspected, purchase, amount)
				if result.Error != nil {
					return result
				}
				result.BindingMissing = true
				result.Error = sqlCommit(begun.Value)
				return result
			}
			if inspected.ConsumptionState == 1 {
				result.Error = errorsNew("google purchase already consumed")
				return result
			}
			credited := googlePlayReconciliationCreditNewPurchase(begun.Value, context, signer, unavailable, inspected, purchase, accountID, appID, amount)
			if credited.Error != nil {
				result.Error = credited.Error
				return result
			}
			result.Receipt = credited.Receipt
		} else {
			state = "consume_pending"
			if inspected.ConsumptionState == 1 {
				state = "consumed"
			}
			result.Receipt = legacy.Receipt
			result.Created = false
		}
		var record LifecycleRecord
		record.Provider = "google_play"
		record.PurchaseToken = inspected.PaymentID
		record.PackageName = purchase.PackageName
		record.ProductID = purchase.ProductID
		record.AppID = appID
		record.AccountID = accountID
		if inspected.AccountBinding != "" {
			record.AccountBinding = inspected.AccountBinding
		}
		record.OrderID = inspected.OrderID
		record.State = state
		record.Amount = amount
		record.ReceiptID = result.Receipt.ReceiptID
		result.Error = googlePlayReconciliationInsertLifecycleTx(begun.Value, context, record)
		if result.Error != nil {
			return result
		}
		result.Created = legacy.Receipt.ReceiptID == ""
	}
	result.Error = googlePlayReconciliationApplySnapshotTx(begun.Value, context, signer, unavailable, inspected, result.Receipt.AccountID, result.Receipt.AppID, amount)
	if result.Error != nil {
		return result
	}
	result.Error = sqlCommit(begun.Value)
	return result
}

func googlePlayReconciliationRetryConsume(database *Database, context Context, configuration Config, purchaseToken string) ConsumeRetryResult {
	var result ConsumeRetryResult
	record := googlePlayReconciliationLoadLifecycle(database, context, purchaseToken)
	result.Error = record.Error
	if result.Error != nil || !record.Found {
		return result
	}
	if record.Value.State == "consumed" {
		result.Consumed = true
		return result
	}
	if record.Value.State != "consume_pending" {
		result.Error = errorsNew("google purchase not awaiting consume")
		return result
	}
	var request GooglePurchaseVerifyRequest
	request.PackageName = record.Value.PackageName
	request.ProductID = record.Value.ProductID
	request.PurchaseToken = purchaseToken
	inspected := googlePlayInspectPurchase(context, configuration, request)
	if inspected.Error != nil {
		result.Error = inspected.Error
		return result
	}
	if inspected.PurchaseState != 0 {
		result.Error = errorsNew("google purchase is not purchased")
		return result
	}
	if inspected.ConsumptionState == 1 {
		result.Error = googlePlayReconciliationMarkConsumed(database, context, purchaseToken)
		result.Consumed = result.Error == nil
		return result
	}
	consumed := googlePlayConsumePurchase(context, configuration, request)
	if consumed != nil {
		checked := googlePlayInspectPurchase(context, configuration, request)
		if checked.Error != nil {
			result.Error = consumed
			return result
		}
		if checked.ConsumptionState != 1 {
			result.Error = consumed
			return result
		}
	}
	result.Error = googlePlayReconciliationMarkConsumed(database, context, purchaseToken)
	result.Consumed = result.Error == nil
	return result
}

func googlePlayReconciliationReconcilePendingConsumes(database *Database, context Context, configuration Config) PendingConsumeResult {
	var result PendingConsumeResult
	var purchaseTokens [100]string
	var tokenCount int32 = 0
	arguments := [1]any{"google_play"}
	rows := sqlQuery(database, context, `SELECT purchase_token
FROM google_play_purchase_lifecycle
WHERE provider=?1 AND state='consume_pending'
ORDER BY created_at
LIMIT 100`, arguments[:1:1])
	result.Error = rows.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(rows.Value.Close)
	for sqlNext(rows.Value) {
		purchaseToken := ""
		destinations := []any{&purchaseToken}
		result.Error = sqlScanRows(rows.Value, destinations)
		if result.Error != nil {
			return result
		}
		purchaseTokens[tokenCount] = purchaseToken
		tokenCount++
	}
	rowsError := sqlRowsError(rows.Value)
	if rowsError != nil {
		result.Error = rowsError
		return result
	}
	result.Error = sqlCloseRows(rows.Value)
	if result.Error != nil {
		return result
	}
	var index int32 = 0
	for index < tokenCount {
		retried := googlePlayReconciliationRetryConsume(database, context, configuration, purchaseTokens[index])
		result.Attempted++
		if retried.Error != nil {
			result.Error = retried.Error
		} else if retried.Consumed {
			result.Consumed++
		}
		index++
	}
	return result
}

func googlePlayReconciliationReconcileRefunds(database *Database, context Context, configuration Config, packageName string, sinceMillis int64, signer PrivateKey, unavailable Error) RefundResult {
	var result RefundResult
	result.Error = googlePlayReconciliationEnsure(database, context)
	if result.Error != nil {
		return result
	}
	voided := googlePlayListVoidedPurchases(context, configuration, packageName, sinceMillis)
	result.Error = voided.Error
	if result.Error != nil {
		return result
	}
	var failure Error
	for _, record := range voided.Value {
		known := googlePlayReconciliationLoadLifecycle(database, context, record.PurchaseToken)
		if known.Error != nil {
			failure = known.Error
			continue
		}
		if known.Found && known.Value.AccountID != "" && known.Value.State != "refunded" && record.VoidedQuantity > 0 {
			var snapshot int64 = -1
			arguments := [1]any{record.PurchaseToken}
			destinations := [1]any{&snapshot}
			snapshotError := sqlScanRow(sqlQueryRow(database, context, "SELECT snapshot_refunded FROM google_play_purchase_proofs WHERE purchase_token=?1", arguments[:1:1]),
				destinations[:1:1])
			if snapshotError != nil && !errorsIs(snapshotError, sqlNoRows()) {
				failure = snapshotError
				continue
			}
			if snapshot >= 0 {
				queued := sqlExec(database, context, "INSERT OR IGNORE INTO google_play_snapshot_watch(purchase_token) VALUES(?1)", arguments[:1:1])
				if queued.Error != nil {
					failure = queued.Error
					continue
				}
				refreshed := googlePlayReconciliationRefreshProof(database, context, configuration, known.Value, signer, unavailable)
				if refreshed != nil {
					failure = refreshed
					continue
				}
			}
		}
		compensated := googlePlayReconciliationCompensateVoided(database, context, record, signer, unavailable)
		if compensated != nil {
			failure = compensated
			continue
		}
		result.Compensated++
	}
	result.Error = failure
	return result
}

func googlePlayReconciliationReconcileRecentRefunds(database *Database, context Context, configuration Config, packageName string, signer PrivateKey, unavailable Error) RefundResult {
	since := timeNow().UnixMilli() -
		RecentRefundMillis
	return googlePlayReconciliationReconcileRefunds(database, context, configuration, packageName, since, signer, unavailable)
}

func googlePlayReconciliationCompensateVoided(database *Database, context Context, voided GoogleVoidedPurchase, signer PrivateKey, unavailable Error) Error {
	begun := googlePlayReconciliationBeginTransaction(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	defer ignoreCleanupError(begun.Value.Rollback)
	existing := googlePlayReconciliationLoadLifecycleTx(begun.Value, context, voided.PurchaseToken)
	if existing.Error != nil {
		return existing.Error
	}
	if !existing.Found || existing.Value.State == "binding_missing" || existing.Value.State == "refunded" {
		return sqlCommit(begun.Value)
	}
	if voided.OrderID != "" && existing.Value.OrderID != "" && voided.OrderID != existing.Value.OrderID {
		return errorsNew("google purchase refund order mismatch")
	}
	refund := googlePlayQuantitiesRefundTx(begun.Value, context, voided.PurchaseToken, voided.VoidedTimeMillis, voided.VoidedQuantity, existing.Value.Amount)
	if refund.Error != nil {
		return refund.Error
	}
	if refund.Duplicate {
		return sqlCommit(begun.Value)
	}
	if refund.Quantity == 0 {
		audit := googlePlayQuantitiesCommitRefundTx(begun.Value, context, voided.PurchaseToken, voided.VoidedTimeMillis, voided.VoidedQuantity, refund, "")
		if audit != nil {
			return audit
		}
		return sqlCommit(begun.Value)
	}
	var event TokenEventInput
	event.AccountID = existing.Value.AccountID
	event.AppID = existing.Value.AppID
	event.EventType = "debit"
	event.AmountDelta = 0 - refund.Units
	event.SourceType = "google_play"
	original := tokenLedgerByIDTx(begun.Value, context, existing.Value.ReceiptID)
	if original.Error != nil {
		return original.Error
	}
	if !original.Found {
		return errorsNew("google refund purchase missing")
	}
	event.SourceRef = original.Value.SourceRef
	compensation := tokenLedgerInsert(begun.Value, context, signer, event, unavailable)
	if compensation.Error != nil {
		return compensation.Error
	}
	quantityError := googlePlayQuantitiesCommitRefundTx(begun.Value, context, voided.PurchaseToken, voided.VoidedTimeMillis, voided.VoidedQuantity, refund, compensation.Value.ReceiptID)
	if quantityError != nil {
		return quantityError
	}
	refundState := existing.Value.State
	if refund.Refunded+refund.Quantity == refund.Total {
		refundState = "refunded"
	}
	refundArguments := [5]any{compensation.Value.ReceiptID, voided.VoidedTimeMillis, "google_play", voided.PurchaseToken, refundState}
	written := sqlExecTx(begun.Value, context, `UPDATE google_play_purchase_lifecycle
SET state=?5,refund_receipt_id=?1,voided_millis=?2,updated_at=CURRENT_TIMESTAMP
WHERE provider=?3 AND purchase_token=?4 AND state IN ('consume_pending','consumed')`, refundArguments[:5:5])
	if written.Error != nil {
		return written.Error
	}
	affected := sqlRowsAffected(written.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value != 1 {
		return errorsNew("google purchase refund lifecycle changed")
	}
	return sqlCommit(begun.Value)
}

func googlePlayReconciliationCreditNewPurchase(transaction *SQLTransaction, context Context, signer PrivateKey, unavailable Error, inspected GooglePurchaseResult, purchase GooglePurchaseVerifyRequest, accountID string, appID string, amount int64) PurchaseResult {
	var result PurchaseResult
	var event TokenEventInput
	event.AccountID = accountID
	event.AppID = appID
	event.EventType = "credit"
	event.AmountDelta = amount
	event.SourceType = "google_play"
	event.SourceRef = inspected.PaymentID
	result.Error = tokenAllocationBindGoogleTx(transaction, context, inspected.PaymentID, accountID, purchase.PackageName, appID, amount)
	if result.Error != nil {
		return result
	}
	credited := tokenLedgerCreditPaymentTx(transaction, context, signer, "google_play", inspected.PaymentID, event, unavailable)
	result.Error = credited.Error
	if result.Error == nil {
		result.Receipt = credited.Value
	}
	return result
}

func googlePlayReconciliationLoadLifecycle(database *Database, context Context, purchaseToken string) LifecycleResult {
	begun := googlePlayReconciliationBeginTransaction(database, context, nil)
	var result LifecycleResult
	if begun.Error != nil {
		result.Error = begun.Error
		return result
	}
	defer ignoreCleanupError(begun.Value.Rollback)
	result = googlePlayReconciliationLoadLifecycleTx(begun.Value, context, purchaseToken)
	if result.Error == nil {
		result.Error = sqlCommit(begun.Value)
	}
	return result
}

func googlePlayReconciliationMarkConsumed(database *Database, context Context, purchaseToken string) Error {
	begun := googlePlayReconciliationBeginTransaction(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	defer ignoreCleanupError(begun.Value.Rollback)
	consumeArguments := [2]any{"google_play", purchaseToken}
	written := sqlExecTx(begun.Value, context, `UPDATE google_play_purchase_lifecycle
SET state='consumed',updated_at=CURRENT_TIMESTAMP
WHERE provider=?1 AND purchase_token=?2 AND state='consume_pending'`, consumeArguments[:2:2])
	if written.Error != nil {
		return written.Error
	}
	affected := sqlRowsAffected(written.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value != 1 {
		return errorsNew("google purchase consume lifecycle changed")
	}
	return sqlCommit(begun.Value)
}

func googlePlayReconciliationApplySnapshotTx(transaction *SQLTransaction, context Context, signer PrivateKey, unavailable Error, inspected GooglePurchaseResult, accountID string, appID string, amount int64) Error {
	if !inspected.HasRefundableQuantity {
		return nil
	}
	refund := googlePlayQuantitiesSnapshotTx(transaction, context, inspected.PaymentID, inspected.Quantity, inspected.Quantity-inspected.RefundableQuantity, amount)
	if refund.Error != nil {
		return refund.Error
	}
	if refund.Quantity == 0 {
		return nil
	}
	var event TokenEventInput
	event.AccountID = accountID
	event.AppID = appID
	event.EventType = "debit"
	event.AmountDelta = 0 - refund.Units
	event.SourceType = "google_play"
	lifecycle := googlePlayReconciliationLoadLifecycleTx(transaction, context, inspected.PaymentID)
	if lifecycle.Error != nil {
		return lifecycle.Error
	}
	if !lifecycle.Found {
		return errorsNew("google refund lifecycle missing")
	}
	original := tokenLedgerByIDTx(transaction, context, lifecycle.Value.ReceiptID)
	if original.Error != nil {
		return original.Error
	}
	if !original.Found {
		return errorsNew("google refund purchase missing")
	}
	event.SourceRef = original.Value.SourceRef
	debited := tokenLedgerInsert(transaction, context, signer, event, unavailable)
	if debited.Error != nil {
		return debited.Error
	}
	err := googlePlayQuantitiesCommitSnapshotTx(transaction, context, inspected.PaymentID, refund.Refunded+refund.Quantity)
	if err != nil {
		return err
	}
	arguments := []any{inspected.PaymentID, debited.Value.ReceiptID, refund.Refunded + refund.Quantity, refund.Total}
	return sqlExecTx(transaction, context, "UPDATE google_play_purchase_lifecycle SET refund_receipt_id=?2,state=CASE WHEN ?3=?4 THEN 'refunded' ELSE state END,updated_at=CURRENT_TIMESTAMP WHERE provider='google_play' AND purchase_token=?1", arguments).
		Error
}

func googlePlayReconciliationRefreshProof(database *Database, context Context, configuration Config, record LifecycleRecord, signer PrivateKey, unavailable Error) Error {
	var request GooglePurchaseVerifyRequest
	request.PackageName = record.PackageName
	request.ProductID = record.ProductID
	request.PurchaseToken = record.PurchaseToken
	inspected := googlePlayInspectPurchase(context, configuration, request)
	if inspected.Error != nil {
		return inspected.Error
	}
	if inspected.PurchaseState == 2 {
		return errorsNew("google purchase pending")
	}
	if inspected.AccountBinding != "" && inspected.AccountBinding != googlePlayAccountBinding(record.AccountID) {
		return errorsNew("google purchase account mismatch")
	}
	if record.OrderID != "" && record.OrderID != inspected.OrderID {
		return errorsNew("google purchase order mismatch")
	}
	if inspected.PurchaseState == 1 && !inspected.HasRefundableQuantity {
		return errorsNew("google canceled purchase missing net quantity")
	}
	begun := googlePlayReconciliationBeginTransaction(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	defer ignoreCleanupError(begun.Value.Rollback)
	err := googlePlayQuantitiesRecordTx(begun.Value, context, inspected.PaymentID, inspected.Quantity)
	if err != nil {
		return err
	}
	var snapshot int64 = -1
	if inspected.HasRefundableQuantity {
		snapshot = inspected.Quantity - inspected.RefundableQuantity
	}
	err = googlePlayQuantitiesRecordProofTx(begun.Value, context, inspected.PaymentID, inspected.PaymentKind, snapshot, timeNow().UnixMilli())
	if err != nil {
		return err
	}
	err = googlePlayReconciliationApplySnapshotTx(begun.Value, context, signer, unavailable, inspected, record.AccountID, record.AppID, record.Amount)
	if err != nil {
		return err
	}
	arguments := []any{record.ReceiptID}
	err = sqlExecTx(begun.Value, context, "UPDATE referral_outbox SET done=0 WHERE receipt_id=?1", arguments).
		Error
	if err != nil {
		return err
	}
	return sqlCommit(begun.Value)
}

func googlePlayReconciliationReconcileSnapshotWatch(database *Database, context Context, configuration Config, signer PrivateKey, unavailable Error) Error {
	value_0 := "SELECT w.purchase_token FROM google_play_snapshot_watch w JOIN google_play_purchase_lifecycle g ON g.purchase_token=w.purchase_token WHERE g.state IN ('consume_pending','consumed') ORDER BY w.last_attempt,w.purchase_token LIMIT 25"
	queried := sqlQuery(database, context, value_0, nil)
	if queried.Error != nil {
		return queried.Error
	}
	var tokens []string
	for sqlNext(queried.Value) {
		token := ""
		destinations := []any{&token}
		err := sqlScanRows(queried.Value, destinations)
		if err != nil {
			sqlCloseRows(queried.Value)
			return err
		}
		tokens = append(tokens, token)
	}
	err := sqlRowsError(queried.Value)
	sqlCloseRows(queried.Value)
	if err != nil {
		return err
	}
	var failure Error
	for _, token := range tokens {
		arguments := []any{token, timeNow().UnixMilli()}
		written := sqlExec(database, context, "UPDATE google_play_snapshot_watch SET last_attempt=?2 WHERE purchase_token=?1", arguments)
		if written.Error != nil {
			return written.Error
		}
		record := googlePlayReconciliationLoadLifecycle(database, context, token)
		if record.Error != nil {
			return record.Error
		}
		if record.Found {
			refreshed := googlePlayReconciliationRefreshProof(database, context, configuration, record.Value, signer, unavailable)
			if refreshed != nil {
				failure = refreshed
			}
		}
	}
	return failure
}
