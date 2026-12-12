package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/protocol"
	"mesh/internal/settings"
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
	Error error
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
	Error error
}

type PurchaseResult struct {
	Receipt        protocol.TokenReceipt
	BindingMissing bool
	Created        bool
	Error          error
}

type ConsumeRetryResult struct {
	Consumed bool
	Error    error
}

type PendingConsumeResult struct {
	Attempted int64
	Consumed  int64
	Error     error
}

type RefundResult struct {
	Compensated int64
	Error       error
}

type googlePlayReconciliationTransactionResult struct {
	Value *sql.Tx
	Error error
}

func googlePlayReconciliationBeginTransaction(database *sql.DB, ctx context.Context, options *sql.TxOptions) googlePlayReconciliationTransactionResult {
	var result googlePlayReconciliationTransactionResult
	result.Value, result.Error = database.BeginTx(ctx, options)
	return result
}

var ProviderName = "google_play"
var RecentRefundMillis int64 = 2592000000

func googlePlayReconciliationStopped(value context.Context) bool {
	return value.Err() != nil
}

func googlePlayReconciliationEnsure(database *sql.DB, ctx context.Context) error {
	migrationSQL := `CREATE TABLE IF NOT EXISTS google_play_purchase_lifecycle (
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
	written := dbutil.Exec(database, ctx, migrationSQL, nil)
	if written.Error != nil {
		return written.Error
	}
	schemaSQL := GooglePlayQuantitiesSQL()
	return dbutil.Exec(database, ctx, schemaSQL, nil).Error
}

func googlePlayReconciliationRun(database *sql.DB, ctx context.Context, configuration settings.Config, unavailable error, interval time.Duration) {
	if int64(interval) <= 0 {
		interval = time.Minute
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for !googlePlayReconciliationStopped(ctx) {
		failure := googlePlayReconciliationReconcile(database, ctx, configuration, unavailable)
		if failure != nil && !googlePlayReconciliationStopped(ctx) {
			slog.Error("google purchase reconciliation failed", "error", failure)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func googlePlayReconciliationReconcile(database *sql.DB, ctx context.Context, configuration settings.Config, unavailable error) error {
	failure := googlePlayReconciliationEnsure(database, ctx)
	if failure != nil {
		return failure
	}
	issuer := tokenPolicyIssuer(configuration, unavailable)
	if issuer.Error != nil {
		return issuer.Error
	}
	var packages []string
	queried := dbutil.Query(database, ctx, "SELECT DISTINCT package_name FROM google_play_purchase_lifecycle WHERE provider='google_play' ORDER BY package_name", nil)
	if queried.Error != nil {
		return queried.Error
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	for queried.Value.Next() {
		packageName := ""
		destinations := []any{&packageName}
		failure = queried.Value.Scan(destinations...)
		if failure != nil {
			return failure
		}
		packages = append(packages, packageName)
	}
	failure = queried.Value.Err()
	if failure != nil {
		return failure
	}
	failure = queried.Value.Close()
	if failure != nil {
		return failure
	}
	pending := googlePlayReconciliationReconcilePendingConsumes(database, ctx, configuration)
	failure = pending.Error
	for _, packageName := range packages {
		refunded := googlePlayReconciliationReconcileRecentRefunds(database, ctx, configuration, packageName, issuer.Value, unavailable)
		if refunded.Error != nil {
			failure = refunded.Error
		}
	}
	watched := googlePlayReconciliationReconcileSnapshotWatch(database, ctx, configuration, issuer.Value, unavailable)
	if watched != nil {
		failure = watched
	}
	return failure
}

func googlePlayReconciliationLoadLifecycleTx(transaction *sql.Tx, ctx context.Context, purchaseToken string) LifecycleResult {
	var result LifecycleResult
	var record LifecycleRecord
	arguments := [2]any{"google_play", purchaseToken}
	destinations := [13]any{&record.Provider, &record.PurchaseToken, &record.PackageName, &record.ProductID, &record.AppID, &record.AccountID, &record.AccountBinding, &record.OrderID, &record.State, &record.Amount, &record.ReceiptID, &record.RefundReceiptID, &record.VoidedMillis}
	result.Error = transaction.QueryRowContext(ctx, `SELECT provider,purchase_token,package_name,product_id,app_id,account_id,account_binding,order_id,state,amount,receipt_id,refund_receipt_id,voided_millis
FROM google_play_purchase_lifecycle
WHERE provider=?1 AND purchase_token=?2`, arguments[:2:2]...).Scan(destinations[:13:13]...)
	if result.Error == nil {
		result.Value = record
		result.Found = true
		return result
	}
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
	}
	return result
}

func googlePlayReconciliationLoadPaymentTx(transaction *sql.Tx, ctx context.Context, paymentID string) PaymentLookup {
	var result PaymentLookup
	var record PaymentRecord
	arguments := [2]any{"google_play", paymentID}
	destinations := [4]any{&record.ReceiptID, &record.AccountID, &record.AssetID, &record.Amount}
	result.Error = transaction.QueryRowContext(ctx, `SELECT receipt_id,account_id,asset_id,amount
FROM token_processed_payments
WHERE provider=?1 AND provider_payment_id=?2`, arguments[:2:2]...).Scan(destinations[:4:4]...)
	if result.Error == nil {
		result.Value = record
		result.Found = true
		return result
	}
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
	}
	return result
}

func googlePlayReconciliationInsertMissingBindingTx(transaction *sql.Tx, ctx context.Context, inspected GooglePurchaseResult, purchase protocol.GooglePurchaseVerifyRequest, amount int64) error {
	arguments := [7]any{"google_play", inspected.PaymentID, purchase.PackageName, purchase.ProductID, "binding_missing", amount, inspected.OrderID}
	written := dbutil.ExecTx(transaction, ctx, `INSERT INTO google_play_purchase_lifecycle(provider,purchase_token,package_name,product_id,app_id,state,amount,order_id)
VALUES(?1,?2,?3,?4,'',?5,?6,?7)`, arguments[:7:7])
	return written.Error
}

func googlePlayReconciliationInsertLifecycleTx(transaction *sql.Tx, ctx context.Context, record LifecycleRecord) error {
	arguments := [13]any{record.Provider, record.PurchaseToken, record.PackageName, record.ProductID, record.AppID, record.AccountID, record.AccountBinding, record.OrderID, record.State, record.Amount, record.ReceiptID, record.RefundReceiptID, record.VoidedMillis}
	written := dbutil.ExecTx(transaction, ctx, `INSERT INTO google_play_purchase_lifecycle(provider,purchase_token,package_name,product_id,app_id,account_id,account_binding,order_id,state,amount,receipt_id,refund_receipt_id,voided_millis)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)`, arguments[:13:13])
	return written.Error
}

func googlePlayReconciliationClaimBindingTx(transaction *sql.Tx, ctx context.Context, inspected GooglePurchaseResult, accountID string, appID string, amount int64, receiptID string, state string) error {
	arguments := [7]any{appID, accountID, inspected.AccountBinding, state, receiptID, "google_play", inspected.PaymentID}
	written := dbutil.ExecTx(transaction, ctx, `UPDATE google_play_purchase_lifecycle
SET app_id=?1,account_id=?2,account_binding=?3,state=?4,receipt_id=?5,updated_at=CURRENT_TIMESTAMP
WHERE provider=?6 AND purchase_token=?7 AND state='binding_missing'`, arguments[:7:7])
	if written.Error != nil {
		return written.Error
	}
	affected := dbutil.RowsAffected(written.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value != 1 {
		return errors.New("google purchase lifecycle changed")
	}
	return nil
}

func googlePlayReconciliationAdoptLegacyPaymentTx(transaction *sql.Tx, ctx context.Context, inspected GooglePurchaseResult, purchase protocol.GooglePurchaseVerifyRequest, accountID string, amount int64) PurchaseResult {
	var result PurchaseResult
	if inspected.AccountBinding != "" && inspected.AccountBinding != googlePlayAccountBinding(accountID) {
		result.Error = errors.New("google purchase account mismatch")
		return result
	}
	legacy := googlePlayReconciliationLoadPaymentTx(transaction, ctx, inspected.Value)
	result.Error = legacy.Error
	if result.Error != nil || !legacy.Found {
		return result
	}
	if legacy.Value.AccountID != accountID || legacy.Value.AssetID != "waozi:token" || legacy.Value.Amount != amount {
		result.Error = errors.New("google purchase legacy account mismatch")
		return result
	}
	loaded := tokenLedgerByIDTx(transaction, ctx, legacy.Value.ReceiptID)
	result.Error = loaded.Error
	if result.Error != nil {
		return result
	}
	if !loaded.Found || loaded.Value.SourceType != "google_play" || loaded.Value.SourceRef != inspected.Value || loaded.Value.AccountID != accountID || loaded.Value.AmountDelta != amount {
		result.Error = errors.New("google purchase legacy receipt mismatch")
		return result
	}
	existing := googlePlayReconciliationLoadPaymentTx(transaction, ctx, inspected.PaymentID)
	result.Error = existing.Error
	if result.Error != nil {
		return result
	}
	if !existing.Found {
		arguments := [6]any{"google_play", inspected.PaymentID, accountID, "waozi:token", amount, legacy.Value.ReceiptID}
		written := dbutil.ExecTx(transaction, ctx, `INSERT INTO token_processed_payments(provider,provider_payment_id,account_id,asset_id,amount,receipt_id)
VALUES(?1,?2,?3,?4,?5,?6)`, arguments[:6:6])
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
	} else if existing.Value.ReceiptID != legacy.Value.ReceiptID {
		result.Error = errors.New("google purchase token collision")
		return result
	}
	result.Receipt = loaded.Value
	return result
}

func googlePlayReconciliationProcessPurchase(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, unavailable error, inspected GooglePurchaseResult, purchase protocol.GooglePurchaseVerifyRequest, accountID string, appID string, amount int64) PurchaseResult {
	var result PurchaseResult
	if inspected.Error != nil || inspected.PaymentID == "" || inspected.PaymentID != purchase.PurchaseToken || amount <= 0 {
		result.Error = errors.New("invalid google purchase")
		return result
	}
	begun := googlePlayReconciliationBeginTransaction(database, ctx, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(begun.Value.Rollback)
	quantity := inspected.Quantity
	if quantity == 0 {
		quantity = 1
	}
	result.Error = googlePlayQuantitiesRecordTx(begun.Value, ctx, inspected.PaymentID, quantity)
	if result.Error != nil {
		return result
	}
	var snapshot int64 = -1
	if inspected.HasRefundableQuantity {
		snapshot = quantity - inspected.RefundableQuantity
	}
	result.Error = googlePlayQuantitiesRecordProofTx(begun.Value, ctx, inspected.PaymentID, inspected.PaymentKind, snapshot, time.Now().UnixMilli())
	if result.Error != nil {
		return result
	}
	existing := googlePlayReconciliationLoadLifecycleTx(begun.Value, ctx, inspected.PaymentID)
	result.Error = existing.Error
	if result.Error != nil {
		return result
	}
	expectedBinding := googlePlayAccountBinding(accountID)
	if existing.Found {
		record := existing.Value
		if record.Provider != "google_play" || record.PurchaseToken != inspected.PaymentID || record.PackageName != purchase.PackageName || record.ProductID != purchase.ProductID || record.Amount != amount {
			result.Error = errors.New("google purchase lifecycle mismatch")
			return result
		}
		if record.OrderID != "" && inspected.OrderID != record.OrderID {
			result.Error = errors.New("google purchase order mismatch")
			return result
		}
		if record.AccountID != "" && record.AccountID != accountID {
			result.Error = errors.New("google purchase account mismatch")
			return result
		}
		if record.AccountBinding != "" && inspected.AccountBinding != "" && record.AccountBinding != inspected.AccountBinding {
			result.Error = errors.New("google purchase account mismatch")
			return result
		}
		if record.State == "refunded" {
			result.Error = errors.New("google purchase refunded")
			return result
		}
		if inspected.PurchaseState != 0 {
			result.Error = errors.New("google purchase is not purchased")
			return result
		}
		if record.State == "binding_missing" {
			if inspected.AccountBinding != "" && inspected.AccountBinding != expectedBinding {
				result.Error = errors.New("google purchase account mismatch")
				return result
			}
			legacy := googlePlayReconciliationAdoptLegacyPaymentTx(begun.Value, ctx, inspected, purchase, accountID, amount)
			if legacy.Error != nil {
				result.Error = legacy.Error
				return result
			}
			if legacy.Receipt.ReceiptID == "" && inspected.AccountBinding != expectedBinding {
				result.BindingMissing = true
				result.Error = begun.Value.Commit()
				return result
			}
			if legacy.Receipt.ReceiptID == "" && inspected.ConsumptionState == 1 {
				result.Error = errors.New("google purchase already consumed")
				return result
			}
			state := "consume_pending"
			if inspected.ConsumptionState == 1 {
				state = "consumed"
			}
			if legacy.Receipt.ReceiptID == "" {
				credited := googlePlayReconciliationCreditNewPurchase(begun.Value, ctx, signer, unavailable, inspected, purchase, accountID, appID, amount)
				if credited.Error != nil {
					result.Error = credited.Error
					return result
				}
				result.Receipt = credited.Receipt
			} else {
				result.Receipt = legacy.Receipt
			}
			result.Error = googlePlayReconciliationClaimBindingTx(begun.Value, ctx, inspected, accountID, appID, amount, result.Receipt.ReceiptID, state)
			if result.Error != nil {
				return result
			}
			result.Created = true
		} else {
			var event ledger.TokenEventInput
			event.AccountID = record.AccountID
			event.AppID = record.AppID
			event.EventType = "credit"
			event.AmountDelta = amount
			event.SourceType = "google_play"
			event.SourceRef = inspected.PaymentID
			credited := tokenLedgerCreditPaymentTx(begun.Value, ctx, signer, "google_play", inspected.PaymentID, event, unavailable)
			result.Error = credited.Error
			if result.Error != nil {
				return result
			}
			result.Receipt = credited.Value
		}
	} else {
		if inspected.PurchaseState != 0 {
			result.Error = errors.New("google purchase is not purchased")
			return result
		}
		legacy := googlePlayReconciliationAdoptLegacyPaymentTx(begun.Value, ctx, inspected, purchase, accountID, amount)
		result.Error = legacy.Error
		if result.Error != nil {
			return result
		}
		state := "consume_pending"
		if legacy.Receipt.ReceiptID == "" {
			if inspected.AccountBinding != expectedBinding {
				result.Error = googlePlayReconciliationInsertMissingBindingTx(begun.Value, ctx, inspected, purchase, amount)
				if result.Error != nil {
					return result
				}
				result.BindingMissing = true
				result.Error = begun.Value.Commit()
				return result
			}
			if inspected.ConsumptionState == 1 {
				result.Error = errors.New("google purchase already consumed")
				return result
			}
			credited := googlePlayReconciliationCreditNewPurchase(begun.Value, ctx, signer, unavailable, inspected, purchase, accountID, appID, amount)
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
		result.Error = googlePlayReconciliationInsertLifecycleTx(begun.Value, ctx, record)
		if result.Error != nil {
			return result
		}
		result.Created = legacy.Receipt.ReceiptID == ""
	}
	result.Error = googlePlayReconciliationApplySnapshotTx(begun.Value, ctx, signer, unavailable, inspected, result.Receipt.AccountID, result.Receipt.AppID, amount)
	if result.Error != nil {
		return result
	}
	result.Error = begun.Value.Commit()
	return result
}

func googlePlayReconciliationRetryConsume(database *sql.DB, ctx context.Context, configuration settings.Config, purchaseToken string) ConsumeRetryResult {
	var result ConsumeRetryResult
	record := googlePlayReconciliationLoadLifecycle(database, ctx, purchaseToken)
	result.Error = record.Error
	if result.Error != nil || !record.Found {
		return result
	}
	if record.Value.State == "consumed" {
		result.Consumed = true
		return result
	}
	if record.Value.State != "consume_pending" {
		result.Error = errors.New("google purchase not awaiting consume")
		return result
	}
	var request protocol.GooglePurchaseVerifyRequest
	request.PackageName = record.Value.PackageName
	request.ProductID = record.Value.ProductID
	request.PurchaseToken = purchaseToken
	inspected := googlePlayInspectPurchase(ctx, configuration, request)
	if inspected.Error != nil {
		result.Error = inspected.Error
		return result
	}
	if inspected.PurchaseState != 0 {
		result.Error = errors.New("google purchase is not purchased")
		return result
	}
	if inspected.ConsumptionState == 1 {
		result.Error = googlePlayReconciliationMarkConsumed(database, ctx, purchaseToken)
		result.Consumed = result.Error == nil
		return result
	}
	consumed := googlePlayConsumePurchase(ctx, configuration, request)
	if consumed != nil {
		checked := googlePlayInspectPurchase(ctx, configuration, request)
		if checked.Error != nil {
			result.Error = consumed
			return result
		}
		if checked.ConsumptionState != 1 {
			result.Error = consumed
			return result
		}
	}
	result.Error = googlePlayReconciliationMarkConsumed(database, ctx, purchaseToken)
	result.Consumed = result.Error == nil
	return result
}

func googlePlayReconciliationReconcilePendingConsumes(database *sql.DB, ctx context.Context, configuration settings.Config) PendingConsumeResult {
	var result PendingConsumeResult
	var purchaseTokens [100]string
	var tokenCount int32 = 0
	arguments := [1]any{"google_play"}
	rows := dbutil.Query(database, ctx, `SELECT purchase_token
FROM google_play_purchase_lifecycle
WHERE provider=?1 AND state='consume_pending'
ORDER BY created_at
LIMIT 100`, arguments[:1:1])
	result.Error = rows.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(rows.Value.Close)
	for rows.Value.Next() {
		purchaseToken := ""
		destinations := []any{&purchaseToken}
		result.Error = rows.Value.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		purchaseTokens[tokenCount] = purchaseToken
		tokenCount++
	}
	rowsError := rows.Value.Err()
	if rowsError != nil {
		result.Error = rowsError
		return result
	}
	result.Error = rows.Value.Close()
	if result.Error != nil {
		return result
	}
	var index int32 = 0
	for index < tokenCount {
		retried := googlePlayReconciliationRetryConsume(database, ctx, configuration, purchaseTokens[index])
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

func googlePlayReconciliationReconcileRefunds(database *sql.DB, ctx context.Context, configuration settings.Config, packageName string, sinceMillis int64, signer ed25519.PrivateKey, unavailable error) RefundResult {
	var result RefundResult
	result.Error = googlePlayReconciliationEnsure(database, ctx)
	if result.Error != nil {
		return result
	}
	voided := googlePlayListVoidedPurchases(ctx, configuration, packageName, sinceMillis)
	result.Error = voided.Error
	if result.Error != nil {
		return result
	}
	var failure error
	for _, record := range voided.Value {
		known := googlePlayReconciliationLoadLifecycle(database, ctx, record.PurchaseToken)
		if known.Error != nil {
			failure = known.Error
			continue
		}
		if known.Found && known.Value.AccountID != "" && known.Value.State != "refunded" && record.VoidedQuantity > 0 {
			var snapshot int64 = -1
			arguments := [1]any{record.PurchaseToken}
			destinations := [1]any{&snapshot}
			snapshotError := database.QueryRowContext(ctx, "SELECT snapshot_refunded FROM google_play_purchase_proofs WHERE purchase_token=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
			if snapshotError != nil && !errors.Is(snapshotError, sql.ErrNoRows) {
				failure = snapshotError
				continue
			}
			if snapshot >= 0 {
				queued := dbutil.Exec(database, ctx, "INSERT OR IGNORE INTO google_play_snapshot_watch(purchase_token) VALUES(?1)", arguments[:1:1])
				if queued.Error != nil {
					failure = queued.Error
					continue
				}
				refreshed := googlePlayReconciliationRefreshProof(database, ctx, configuration, known.Value, signer, unavailable)
				if refreshed != nil {
					failure = refreshed
					continue
				}
			}
		}
		compensated := googlePlayReconciliationCompensateVoided(database, ctx, record, signer, unavailable)
		if compensated != nil {
			failure = compensated
			continue
		}
		result.Compensated++
	}
	result.Error = failure
	return result
}

func googlePlayReconciliationReconcileRecentRefunds(database *sql.DB, ctx context.Context, configuration settings.Config, packageName string, signer ed25519.PrivateKey, unavailable error) RefundResult {
	since := time.Now().UnixMilli() -
		RecentRefundMillis
	return googlePlayReconciliationReconcileRefunds(database, ctx, configuration, packageName, since, signer, unavailable)
}

func googlePlayReconciliationCompensateVoided(database *sql.DB, ctx context.Context, voided GoogleVoidedPurchase, signer ed25519.PrivateKey, unavailable error) error {
	begun := googlePlayReconciliationBeginTransaction(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	defer dbutil.IgnoreCleanupError(begun.Value.Rollback)
	existing := googlePlayReconciliationLoadLifecycleTx(begun.Value, ctx, voided.PurchaseToken)
	if existing.Error != nil {
		return existing.Error
	}
	if !existing.Found || existing.Value.State == "binding_missing" || existing.Value.State == "refunded" {
		return begun.Value.Commit()
	}
	if voided.OrderID != "" && existing.Value.OrderID != "" && voided.OrderID != existing.Value.OrderID {
		return errors.New("google purchase refund order mismatch")
	}
	refund := googlePlayQuantitiesRefundTx(begun.Value, ctx, voided.PurchaseToken, voided.VoidedTimeMillis, voided.VoidedQuantity, existing.Value.Amount)
	if refund.Error != nil {
		return refund.Error
	}
	if refund.Duplicate {
		return begun.Value.Commit()
	}
	if refund.Quantity == 0 {
		audit := googlePlayQuantitiesCommitRefundTx(begun.Value, ctx, voided.PurchaseToken, voided.VoidedTimeMillis, voided.VoidedQuantity, refund, "")
		if audit != nil {
			return audit
		}
		return begun.Value.Commit()
	}
	var event ledger.TokenEventInput
	event.AccountID = existing.Value.AccountID
	event.AppID = existing.Value.AppID
	event.EventType = "debit"
	event.AmountDelta = 0 - refund.Units
	event.SourceType = "google_play"
	original := tokenLedgerByIDTx(begun.Value, ctx, existing.Value.ReceiptID)
	if original.Error != nil {
		return original.Error
	}
	if !original.Found {
		return errors.New("google refund purchase missing")
	}
	event.SourceRef = original.Value.SourceRef
	compensation := tokenLedgerInsert(begun.Value, ctx, signer, event, unavailable)
	if compensation.Error != nil {
		return compensation.Error
	}
	quantityError := googlePlayQuantitiesCommitRefundTx(begun.Value, ctx, voided.PurchaseToken, voided.VoidedTimeMillis, voided.VoidedQuantity, refund, compensation.Value.ReceiptID)
	if quantityError != nil {
		return quantityError
	}
	refundState := existing.Value.State
	if refund.Refunded+refund.Quantity == refund.Total {
		refundState = "refunded"
	}
	refundArguments := [5]any{compensation.Value.ReceiptID, voided.VoidedTimeMillis, "google_play", voided.PurchaseToken, refundState}
	written := dbutil.ExecTx(begun.Value, ctx, `UPDATE google_play_purchase_lifecycle
SET state=?5,refund_receipt_id=?1,voided_millis=?2,updated_at=CURRENT_TIMESTAMP
WHERE provider=?3 AND purchase_token=?4 AND state IN ('consume_pending','consumed')`, refundArguments[:5:5])
	if written.Error != nil {
		return written.Error
	}
	affected := dbutil.RowsAffected(written.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value != 1 {
		return errors.New("google purchase refund lifecycle changed")
	}
	return begun.Value.Commit()
}

func googlePlayReconciliationCreditNewPurchase(transaction *sql.Tx, ctx context.Context, signer ed25519.PrivateKey, unavailable error, inspected GooglePurchaseResult, purchase protocol.GooglePurchaseVerifyRequest, accountID string, appID string, amount int64) PurchaseResult {
	var result PurchaseResult
	var event ledger.TokenEventInput
	event.AccountID = accountID
	event.AppID = appID
	event.EventType = "credit"
	event.AmountDelta = amount
	event.SourceType = "google_play"
	event.SourceRef = inspected.PaymentID
	result.Error = ledger.TokenAllocationBindGoogleTx(transaction, ctx, inspected.PaymentID, accountID, purchase.PackageName, appID, amount)
	if result.Error != nil {
		return result
	}
	credited := tokenLedgerCreditPaymentTx(transaction, ctx, signer, "google_play", inspected.PaymentID, event, unavailable)
	result.Error = credited.Error
	if result.Error == nil {
		result.Receipt = credited.Value
	}
	return result
}

func googlePlayReconciliationLoadLifecycle(database *sql.DB, ctx context.Context, purchaseToken string) LifecycleResult {
	begun := googlePlayReconciliationBeginTransaction(database, ctx, nil)
	var result LifecycleResult
	if begun.Error != nil {
		result.Error = begun.Error
		return result
	}
	defer dbutil.IgnoreCleanupError(begun.Value.Rollback)
	result = googlePlayReconciliationLoadLifecycleTx(begun.Value, ctx, purchaseToken)
	if result.Error == nil {
		result.Error = begun.Value.Commit()
	}
	return result
}

func googlePlayReconciliationMarkConsumed(database *sql.DB, ctx context.Context, purchaseToken string) error {
	begun := googlePlayReconciliationBeginTransaction(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	defer dbutil.IgnoreCleanupError(begun.Value.Rollback)
	consumeArguments := [2]any{"google_play", purchaseToken}
	written := dbutil.ExecTx(begun.Value, ctx, `UPDATE google_play_purchase_lifecycle
SET state='consumed',updated_at=CURRENT_TIMESTAMP
WHERE provider=?1 AND purchase_token=?2 AND state='consume_pending'`, consumeArguments[:2:2])
	if written.Error != nil {
		return written.Error
	}
	affected := dbutil.RowsAffected(written.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value != 1 {
		return errors.New("google purchase consume lifecycle changed")
	}
	return begun.Value.Commit()
}

func googlePlayReconciliationApplySnapshotTx(transaction *sql.Tx, ctx context.Context, signer ed25519.PrivateKey, unavailable error, inspected GooglePurchaseResult, accountID string, appID string, amount int64) error {
	if !inspected.HasRefundableQuantity {
		return nil
	}
	refund := googlePlayQuantitiesSnapshotTx(transaction, ctx, inspected.PaymentID, inspected.Quantity, inspected.Quantity-inspected.RefundableQuantity, amount)
	if refund.Error != nil {
		return refund.Error
	}
	if refund.Quantity == 0 {
		return nil
	}
	var event ledger.TokenEventInput
	event.AccountID = accountID
	event.AppID = appID
	event.EventType = "debit"
	event.AmountDelta = 0 - refund.Units
	event.SourceType = "google_play"
	lifecycle := googlePlayReconciliationLoadLifecycleTx(transaction, ctx, inspected.PaymentID)
	if lifecycle.Error != nil {
		return lifecycle.Error
	}
	if !lifecycle.Found {
		return errors.New("google refund lifecycle missing")
	}
	original := tokenLedgerByIDTx(transaction, ctx, lifecycle.Value.ReceiptID)
	if original.Error != nil {
		return original.Error
	}
	if !original.Found {
		return errors.New("google refund purchase missing")
	}
	event.SourceRef = original.Value.SourceRef
	debited := tokenLedgerInsert(transaction, ctx, signer, event, unavailable)
	if debited.Error != nil {
		return debited.Error
	}
	err := googlePlayQuantitiesCommitSnapshotTx(transaction, ctx, inspected.PaymentID, refund.Refunded+refund.Quantity)
	if err != nil {
		return err
	}
	arguments := []any{inspected.PaymentID, debited.Value.ReceiptID, refund.Refunded + refund.Quantity, refund.Total}
	return dbutil.ExecTx(transaction, ctx, "UPDATE google_play_purchase_lifecycle SET refund_receipt_id=?2,state=CASE WHEN ?3=?4 THEN 'refunded' ELSE state END,updated_at=CURRENT_TIMESTAMP WHERE provider='google_play' AND purchase_token=?1", arguments).Error
}

func googlePlayReconciliationRefreshProof(database *sql.DB, ctx context.Context, configuration settings.Config, record LifecycleRecord, signer ed25519.PrivateKey, unavailable error) error {
	var request protocol.GooglePurchaseVerifyRequest
	request.PackageName = record.PackageName
	request.ProductID = record.ProductID
	request.PurchaseToken = record.PurchaseToken
	inspected := googlePlayInspectPurchase(ctx, configuration, request)
	if inspected.Error != nil {
		return inspected.Error
	}
	if inspected.PurchaseState == 2 {
		return errors.New("google purchase pending")
	}
	if inspected.AccountBinding != "" && inspected.AccountBinding != googlePlayAccountBinding(record.AccountID) {
		return errors.New("google purchase account mismatch")
	}
	if record.OrderID != "" && record.OrderID != inspected.OrderID {
		return errors.New("google purchase order mismatch")
	}
	if inspected.PurchaseState == 1 && !inspected.HasRefundableQuantity {
		return errors.New("google canceled purchase missing net quantity")
	}
	begun := googlePlayReconciliationBeginTransaction(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	defer dbutil.IgnoreCleanupError(begun.Value.Rollback)
	err := googlePlayQuantitiesRecordTx(begun.Value, ctx, inspected.PaymentID, inspected.Quantity)
	if err != nil {
		return err
	}
	var snapshot int64 = -1
	if inspected.HasRefundableQuantity {
		snapshot = inspected.Quantity - inspected.RefundableQuantity
	}
	err = googlePlayQuantitiesRecordProofTx(begun.Value, ctx, inspected.PaymentID, inspected.PaymentKind, snapshot, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	err = googlePlayReconciliationApplySnapshotTx(begun.Value, ctx, signer, unavailable, inspected, record.AccountID, record.AppID, record.Amount)
	if err != nil {
		return err
	}
	arguments := []any{record.ReceiptID}
	err = dbutil.ExecTx(begun.Value, ctx, "UPDATE referral_outbox SET done=0 WHERE receipt_id=?1", arguments).Error
	if err != nil {
		return err
	}
	return begun.Value.Commit()
}

func googlePlayReconciliationReconcileSnapshotWatch(database *sql.DB, ctx context.Context, configuration settings.Config, signer ed25519.PrivateKey, unavailable error) error {
	queried := dbutil.Query(database, ctx, "SELECT w.purchase_token FROM google_play_snapshot_watch w JOIN google_play_purchase_lifecycle g ON g.purchase_token=w.purchase_token WHERE g.state IN ('consume_pending','consumed') ORDER BY w.last_attempt,w.purchase_token LIMIT 25", nil)
	if queried.Error != nil {
		return queried.Error
	}
	var tokens []string
	for queried.Value.Next() {
		token := ""
		destinations := []any{&token}
		err := queried.Value.Scan(destinations...)
		if err != nil {
			_ = queried.Value.Close()
			return err
		}
		tokens = append(tokens, token)
	}
	err := queried.Value.Err()
	_ = queried.Value.Close()
	if err != nil {
		return err
	}
	var failure error
	for _, token := range tokens {
		arguments := []any{token, time.Now().UnixMilli()}
		written := dbutil.Exec(database, ctx, "UPDATE google_play_snapshot_watch SET last_attempt=?2 WHERE purchase_token=?1", arguments)
		if written.Error != nil {
			return written.Error
		}
		record := googlePlayReconciliationLoadLifecycle(database, ctx, token)
		if record.Error != nil {
			return record.Error
		}
		if record.Found {
			refreshed := googlePlayReconciliationRefreshProof(database, ctx, configuration, record.Value, signer, unavailable)
			if refreshed != nil {
				failure = refreshed
			}
		}
	}
	return failure
}
