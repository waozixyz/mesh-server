package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strings"
	"time"

	"mesh/internal/date"
	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/protocol"
)

var errDewIssuerUnavailable = errors.New("Dew issuer unavailable") //nolint:staticcheck // ST1005: Dew is a proper name in this message.

type ReceiptResult struct {
	Value protocol.TokenReceipt
	Found bool
	Error error
}

type ReceiptsResult struct {
	Value []protocol.TokenReceipt
	Error error
}

type tokenLedgerBalanceResult struct {
	Value int64
	Error error
}

type CreditResult struct {
	Value   protocol.TokenReceipt
	Created bool
	Error   error
}

type SpendResult struct {
	Value   protocol.TokenReceipt
	Balance int64
	Created bool
	Error   error
}

type tokenLedgerTransactionResult struct {
	Value *sql.Tx
	Error error
}

type tokenLedgerRowsResult struct {
	Value *sql.Rows
	Error error
}

type tokenLedgerExecResult struct {
	Value sql.Result
	Error error
}

func tokenLedgerBegin(database *sql.DB, ctx context.Context, options *sql.TxOptions) tokenLedgerTransactionResult {
	var result tokenLedgerTransactionResult
	result.Value, result.Error = database.BeginTx(ctx, options)
	return result
}

func tokenLedgerQueryLedger(database *sql.DB, ctx context.Context, query string, accountID string, assetID string, since int64) tokenLedgerRowsResult {
	var result tokenLedgerRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, accountID, assetID, since)
	return result
}

func tokenLedgerQueryAppLedger(database *sql.DB, ctx context.Context, query string, accountID string, assetID string, appID string, since int64) tokenLedgerRowsResult {
	var result tokenLedgerRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, accountID, assetID, appID, since)
	return result
}

func tokenLedgerInsertPayment(transaction *sql.Tx, ctx context.Context, query string, provider string, paymentID string, accountID string, assetID string, amount int64, receiptID string) tokenLedgerExecResult {
	var result tokenLedgerExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, provider, paymentID, accountID, assetID, amount, receiptID)
	return result
}

func tokenLedgerInsertNonce(transaction *sql.Tx, ctx context.Context, query string, accountID string, appID string, key string, receiptID string, hash string) tokenLedgerExecResult {
	var result tokenLedgerExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, accountID, appID, key, receiptID, hash)
	return result
}

func tokenLedgerInsertReceipt(transaction *sql.Tx, ctx context.Context, query string, id string, issuer string, asset string, account string, app string, event string, amount int64, sequence int64, previous string, hash string, signature string, created string, source string, reference string) tokenLedgerExecResult {
	var result tokenLedgerExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, id, issuer, asset, account, app, event, amount, sequence, previous, hash, signature, created, source, reference)
	return result
}

var AppBalanceSQL = "SELECT SUM(amount_delta)\nFROM token_ledger\nWHERE account_id=?1 AND asset_id=?2 AND app_id=?3\n"
var LedgerSQL = `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
    previous_hash,event_hash,created_at,source_type,source_ref,signature
FROM token_ledger
WHERE account_id=?1 AND asset_id=?2 AND ledger_seq>?3
ORDER BY ledger_seq
`
var AppLedgerSQL = `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
    previous_hash,event_hash,created_at,source_type,source_ref,signature
FROM token_ledger
WHERE account_id=?1 AND asset_id=?2 AND app_id=?3 AND ledger_seq>?4
ORDER BY ledger_seq
`

func tokenLedgerReadBalance(row *sql.Row) tokenLedgerBalanceResult {
	var result tokenLedgerBalanceResult
	var nullable sql.NullInt64
	result.Error = row.Scan(&nullable)
	if result.Error == nil && nullable.Valid {
		result.Value = nullable.Int64
	}
	return result
}

func tokenLedgerReadReceipt(row *sql.Row) ReceiptResult {
	var result ReceiptResult
	var item protocol.TokenReceipt
	result.Error = row.Scan(&item.ReceiptID, &item.IssuerID, &item.AssetID, &item.AccountID, &item.AppID, &item.EventType, &item.AmountDelta, &item.LedgerSeq, &item.PreviousHash, &item.EventHash, &item.CreatedAt, &item.SourceType, &item.SourceRef, &item.Signature)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		return result
	}
	result.Value = item
	result.Found = true
	return result
}

func tokenLedgerReadReceipts(rows *sql.Rows) ReceiptsResult {
	var result ReceiptsResult
	defer dbutil.IgnoreCleanupError(rows.Close)
	var values []protocol.TokenReceipt
	for rows.Next() {
		var item protocol.TokenReceipt
		result.Error = rows.Scan(&item.ReceiptID, &item.IssuerID, &item.AssetID, &item.AccountID, &item.AppID, &item.EventType, &item.AmountDelta, &item.LedgerSeq, &item.PreviousHash, &item.EventHash, &item.CreatedAt, &item.SourceType, &item.SourceRef, &item.Signature)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Value = values
	result.Error = rows.Err()
	return result
}

func tokenLedgerBalance(database *sql.DB, ctx context.Context, accountID string, assetID string) tokenLedgerBalanceResult {
	return tokenLedgerReadBalance(database.QueryRowContext(ctx, "SELECT SUM(amount_delta)\nFROM token_ledger\nWHERE account_id=?1 AND asset_id=?2\n", accountID, assetID))
}

func tokenLedgerAvailableTx(transaction *sql.Tx, ctx context.Context, accountID string, appID string, sourceType string, sourceRef string) tokenLedgerBalanceResult {
	if sourceType != "bitcoin_reorg" {
		var held bool
		err := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM bitcoin_deposits WHERE account_id=?1 AND status='reorg_hold' AND receipt_id<>'')", accountID).Scan(&held)
		if err != nil {
			return tokenLedgerBalanceResult{Error: err}
		}
		if held {
			return tokenLedgerBalanceResult{Error: errors.New("Bitcoin deposit reorganization hold")}
		}
	}

	available := ledger.TokenAllocationAvailableTx(transaction, ctx, accountID, appID, sourceType, sourceRef)
	var result tokenLedgerBalanceResult
	result.Value = available.Value
	result.Error = available.Error
	return result
}

func tokenLedgerAppBalance(database *sql.DB, ctx context.Context, accountID string, assetID string, appID string) tokenLedgerBalanceResult {
	return tokenLedgerReadBalance(database.QueryRowContext(ctx, "SELECT SUM(amount_delta)\nFROM token_ledger\nWHERE account_id=?1 AND asset_id=?2 AND app_id=?3\n", accountID, assetID, appID))
}

func tokenLedgerBalanceTx(transaction *sql.Tx, ctx context.Context, accountID string, assetID string) tokenLedgerBalanceResult {
	return tokenLedgerReadBalance(transaction.QueryRowContext(ctx, "SELECT SUM(amount_delta)\nFROM token_ledger\nWHERE account_id=?1 AND asset_id=?2\n", accountID, assetID))
}

func tokenLedgerList(database *sql.DB, ctx context.Context, accountID string, assetID string, since int64) ReceiptsResult {
	queried := tokenLedgerQueryLedger(database, ctx, `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
    previous_hash,event_hash,created_at,source_type,source_ref,signature
FROM token_ledger
WHERE account_id=?1 AND asset_id=?2 AND ledger_seq>?3
ORDER BY ledger_seq
`, accountID, assetID, int64(since))
	if queried.Error != nil {
		var result ReceiptsResult
		result.Error = queried.Error
		return result
	}
	return tokenLedgerReadReceipts(queried.Value)
}

func tokenLedgerAppList(database *sql.DB, ctx context.Context, accountID string, assetID string, appID string, since int64) ReceiptsResult {
	queried := tokenLedgerQueryAppLedger(database, ctx, `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
    previous_hash,event_hash,created_at,source_type,source_ref,signature
FROM token_ledger
WHERE account_id=?1 AND asset_id=?2 AND app_id=?3 AND ledger_seq>?4
ORDER BY ledger_seq
`, accountID, assetID, appID, int64(since))
	if queried.Error != nil {
		var result ReceiptsResult
		result.Error = queried.Error
		return result
	}
	return tokenLedgerReadReceipts(queried.Value)
}

func tokenLedgerListPage(database *sql.DB, ctx context.Context, accountID string, assetID string, appID string, since int64, limit int64) ReceiptsResult {
	var result ReceiptsResult
	if limit < 1 || limit > 100 {
		result.Error = errors.New("invalid ledger limit")
		return result
	}
	arguments := []any{accountID, assetID, since, appID, limit}
	queried := dbutil.Query(database, ctx, "SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,previous_hash,event_hash,created_at,source_type,source_ref,signature FROM token_ledger WHERE account_id=?1 AND asset_id=?2 AND ledger_seq>?3 AND (?4='' OR app_id=?4) ORDER BY ledger_seq LIMIT ?5", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	return tokenLedgerReadReceipts(queried.Value)
}

func tokenLedgerByID(database *sql.DB, ctx context.Context, id string) ReceiptResult {
	return tokenLedgerReadReceipt(database.QueryRowContext(ctx, `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
    previous_hash,event_hash,created_at,source_type,source_ref,signature
FROM token_ledger
WHERE receipt_id=?1
`, id))
}

func tokenLedgerByIDTx(transaction *sql.Tx, ctx context.Context, id string) ReceiptResult {
	return tokenLedgerReadReceipt(transaction.QueryRowContext(ctx, `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
    previous_hash,event_hash,created_at,source_type,source_ref,signature
FROM token_ledger
WHERE receipt_id=?1
`, id))
}

func tokenLedgerInsert(transaction *sql.Tx, ctx context.Context, signer ed25519.PrivateKey, input ledger.TokenEventInput, unavailable error) ReceiptResult {
	var result ReceiptResult
	if len(signer) != 64 {
		result.Error = unavailable
		return result
	}
	result.Error = ledger.TokenReceiptValidate(input)
	if result.Error != nil {
		return result
	}
	var sequence sql.NullInt64
	var previous sql.NullString
	result.Error = transaction.QueryRowContext(ctx, "SELECT ledger_seq,event_hash\nFROM token_ledger\nORDER BY ledger_seq DESC\nLIMIT 1").Scan(&sequence, &previous)
	if result.Error != nil && !errors.Is(result.Error, sql.ErrNoRows) {
		return result
	}
	generated := protocol.ResourceIdNew()
	result.Error = generated.Error
	if result.Error != nil {
		return result
	}
	var payload ledger.ReceiptPayload
	payload.ReceiptID = generated.Value
	payload.IssuerID = "waozi"
	payload.AssetID = "waozi:token"
	payload.AccountID = input.AccountID
	payload.AppID = input.AppID
	payload.EventType = input.EventType
	payload.AmountDelta = input.AmountDelta
	payload.LedgerSeq = 1
	if sequence.Valid {
		payload.LedgerSeq = sequence.Int64 + 1
	}
	payload.PreviousHash = previous.String
	payload.CreatedAt = time.Now().UTC().Format("2006-01-02T15:04:05Z07:00")
	payload.SourceType = input.SourceType
	payload.SourceRef = input.SourceRef
	payload.EventHash = ledger.TokenReceiptHash(payload)
	receipt := ledger.TokenReceiptFromPayload(payload, ed25519.Sign(signer, ledger.TokenReceiptCanonical(payload)))
	written := tokenLedgerInsertReceipt(transaction, ctx, `INSERT INTO token_ledger(receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,previous_hash,event_hash,signature,created_at,source_type,source_ref)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13,?14)`, receipt.ReceiptID, receipt.IssuerID, receipt.AssetID, receipt.AccountID, receipt.AppID, receipt.EventType, int64(receipt.AmountDelta), int64(receipt.LedgerSeq), receipt.PreviousHash, receipt.EventHash, receipt.Signature, receipt.CreatedAt, receipt.SourceType, receipt.SourceRef)
	result.Error = written.Error
	if result.Error == nil {
		result.Error = ledger.TokenAllocationRecordTx(transaction, ctx, receipt)
	}
	if result.Error == nil {
		result.Value = receipt
		result.Found = true
	}
	return result
}

func tokenLedgerCreditPaymentTx(transaction *sql.Tx, ctx context.Context, signer ed25519.PrivateKey, provider string, paymentID string, input ledger.TokenEventInput, unavailable error) CreditResult {
	var result CreditResult
	receiptID := ""
	result.Error = transaction.QueryRowContext(ctx, "SELECT receipt_id\nFROM token_processed_payments\nWHERE provider=?1 AND provider_payment_id=?2", provider, paymentID).Scan(&receiptID)
	if result.Error == nil {
		accountID := ""
		assetID := ""
		var amount int64 = 0
		result.Error = transaction.QueryRowContext(ctx, `SELECT account_id,asset_id,amount
FROM token_processed_payments
WHERE provider=?1 AND provider_payment_id=?2`, provider, paymentID).Scan(&accountID, &assetID, &amount)
		if result.Error != nil {
			return result
		}
		if accountID != input.AccountID || assetID != "waozi:token" || amount != input.AmountDelta {
			result.Error = errors.New("provider payment id collision")
			return result
		}
		existing := tokenLedgerByIDTx(transaction, ctx, receiptID)
		result.Error = existing.Error
		if result.Error != nil {
			return result
		}
		if !existing.Found {
			result.Error = errors.New("processed payment receipt missing")
			return result
		}
		result.Value = existing.Value
		return result
	}
	if !errors.Is(result.Error, sql.ErrNoRows) {
		return result
	}
	inserted := tokenLedgerInsert(transaction, ctx, signer, input, unavailable)
	result.Error = inserted.Error
	if result.Error != nil {
		return result
	}
	written := tokenLedgerInsertPayment(transaction, ctx, `INSERT INTO token_processed_payments(provider,provider_payment_id,account_id,asset_id,amount,receipt_id)
VALUES(?1,?2,?3,?4,?5,?6)`, provider, paymentID, input.AccountID, "waozi:token", int64(input.AmountDelta), inserted.Value.ReceiptID)
	result.Error = written.Error
	if result.Error == nil {
		result.Value = inserted.Value
		result.Created = true
	}
	return result
}

func tokenLedgerCreditPayment(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, provider string, paymentID string, input ledger.TokenEventInput, unavailable error) CreditResult {
	var result CreditResult
	if provider == "" || paymentID == "" {
		result.Error = errors.New("provider payment id required")
		return result
	}
	begun := tokenLedgerBegin(database, ctx, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(begun.Value.Rollback)
	result = tokenLedgerCreditPaymentTx(begun.Value, ctx, signer, provider, paymentID, input, unavailable)
	if result.Error == nil {
		result.Error = begun.Value.Commit()
	}
	return result
}

func tokenLedgerSpend(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, input ledger.TokenEventInput, key string, unavailable error) SpendResult {
	return tokenLedgerAuthorizedSpend(database, ctx, signer, input, key, unavailable, TokenAuthorizationResult{})
}

func tokenLedgerAuthorizedSpend(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, input ledger.TokenEventInput, key string, unavailable error, authorization TokenAuthorizationResult) SpendResult {
	begun := tokenLedgerBegin(database, ctx, nil)
	var result SpendResult
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(begun.Value.Rollback)
	result = tokenLedgerSpendTx(begun.Value, ctx, signer, input, key, unavailable)
	if result.Error == nil && authorization.Signed {
		proof := authorization.Value
		_, result.Error = begun.Value.ExecContext(ctx, `UPDATE server_device_keys SET last_used_at=?4 WHERE account_id=?1 AND app_id=?2 AND device_key_id=?3 AND revoked_at=''`, proof.AccountID, proof.AppID, proof.DeviceKeyID, date.CanonicalNow())
	}
	if result.Error == nil {
		result.Error = begun.Value.Commit()
	}
	return result
}

func tokenLedgerSpendTx(transaction *sql.Tx, ctx context.Context, signer ed25519.PrivateKey, input ledger.TokenEventInput, key string, unavailable error) SpendResult {
	var result SpendResult
	if input.AmountDelta >= 0 {
		result.Error = errors.New("spend amount must be negative")
		return result
	}
	if input.SourceType == "spend" {
		actionParts := strings.Split(input.SourceRef, ":")
		if len(actionParts) == 2 && ledger.TokenShopTitle(actionParts[0]) == input.AppID && actionParts[1] == key {
			legacyID := ""
			legacyHash := ""
			legacyError := transaction.QueryRowContext(ctx, "SELECT receipt_id,request_hash FROM token_spend_nonces WHERE account_id=?1 AND app_id=?2 AND idempotency_key=?3", input.AccountID, "entity", key).Scan(&legacyID, &legacyHash)
			if legacyError != nil && !errors.Is(legacyError, sql.ErrNoRows) {
				result.Error = legacyError
				return result
			}
			if legacyError == nil {
				legacy := tokenLedgerByIDTx(transaction, ctx, legacyID)
				if legacy.Error != nil {
					result.Error = legacy.Error
					return result
				}
				if legacy.Found && legacy.Value.AccountID == input.AccountID && legacy.Value.AppID == "entity" && legacy.Value.AssetID == "waozi:token" && legacy.Value.SourceType == input.SourceType && legacy.Value.SourceRef == input.SourceRef && legacy.Value.AmountDelta == input.AmountDelta {
					balance := tokenLedgerBalanceTx(transaction, ctx, input.AccountID, "waozi:token")
					result.Error = balance.Error
					result.Balance = balance.Value
					result.Value = legacy.Value
					return result
				}
			}
		}
	}
	requestHash := ledger.TokenReceiptSpendRequestHash(input)
	receiptID := ""
	previousHash := ""
	result.Error = transaction.QueryRowContext(ctx, `SELECT receipt_id,request_hash
FROM token_spend_nonces
WHERE account_id=?1 AND app_id=?2 AND idempotency_key=?3`, input.AccountID, input.AppID, key).Scan(&receiptID, &previousHash)
	if result.Error == nil {
		if previousHash != "" && previousHash != requestHash {
			result.Error = errors.New("idempotency key reused for different spend")
			return result
		}
		existing := tokenLedgerByIDTx(transaction, ctx, receiptID)
		result.Error = existing.Error
		if result.Error != nil {
			return result
		}
		if !existing.Found {
			result.Error = errors.New("spend receipt missing")
			return result
		}
		balance := tokenLedgerBalanceTx(transaction, ctx, input.AccountID, "waozi:token")
		result.Error = balance.Error
		if result.Error != nil {
			return result
		}
		result.Value = existing.Value
		result.Balance = balance.Value
		return result
	}
	if !errors.Is(result.Error, sql.ErrNoRows) {
		return result
	}
	balance := tokenLedgerBalanceTx(transaction, ctx, input.AccountID, "waozi:token")
	result.Error = balance.Error
	if result.Error != nil {
		return result
	}
	available := tokenLedgerAvailableTx(transaction, ctx, input.AccountID, input.AppID, input.SourceType, input.SourceRef)
	if available.Error != nil {
		result.Error = available.Error
		return result
	}
	if input.AmountDelta == -9223372036854775808 || (0-input.AmountDelta) > available.Value {
		result.Balance = balance.Value
		result.Error = errors.New("insufficient balance")
		return result
	}
	inserted := tokenLedgerInsert(transaction, ctx, signer, input, unavailable)
	result.Error = inserted.Error
	if result.Error != nil {
		return result
	}
	written := tokenLedgerInsertNonce(transaction, ctx, `INSERT INTO token_spend_nonces(account_id,app_id,idempotency_key,receipt_id,request_hash)
VALUES(?1,?2,?3,?4,?5)`, input.AccountID, input.AppID, key, inserted.Value.ReceiptID, requestHash)
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	result.Value = inserted.Value
	result.Balance = balance.Value + input.AmountDelta
	result.Created = true
	return result
}
