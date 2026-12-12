package main

import (
	"strings"
)

type ReceiptResult struct {
	Value TokenReceipt
	Found bool
	Error Error
}

type ReceiptsResult struct {
	Value []TokenReceipt
	Error Error
}

type tokenLedgerBalanceResult struct {
	Value int64
	Error Error
}

type CreditResult struct {
	Value   TokenReceipt
	Created bool
	Error   Error
}

type SpendResult struct {
	Value   TokenReceipt
	Balance int64
	Created bool
	Error   Error
}

type tokenLedgerTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

type tokenLedgerRowsResult struct {
	Value *Rows
	Error Error
}

type tokenLedgerExecResult struct {
	Value Result
	Error Error
}

func tokenLedgerBegin(Database *Database, Context Context, Options *TransactionOptions) tokenLedgerTransactionResult {
	var result tokenLedgerTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

func tokenLedgerQueryLedger(Database *Database, Context Context, Query string, AccountID string, AssetID string, Since int64) tokenLedgerRowsResult {
	var result tokenLedgerRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, AccountID, AssetID, Since)
	return result
}

func tokenLedgerQueryAppLedger(Database *Database, Context Context, Query string, AccountID string, AssetID string, AppID string, Since int64) tokenLedgerRowsResult {
	var result tokenLedgerRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, AccountID, AssetID, AppID, Since)
	return result
}

func tokenLedgerIntegerValid(Value SqlNullInt64) bool {
	return Value.Valid
}

func tokenLedgerIntegerValue(Value SqlNullInt64) int64 {
	return Value.Int64
}

func tokenLedgerInsertPayment(Transaction *SQLTransaction, Context Context, Query string, Provider string, PaymentID string, AccountID string, AssetID string, Amount int64, ReceiptID string) tokenLedgerExecResult {
	var result tokenLedgerExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Provider, PaymentID, AccountID, AssetID, Amount, ReceiptID)
	return result
}

func tokenLedgerInsertNonce(Transaction *SQLTransaction, Context Context, Query string, AccountID string, AppID string, Key string, ReceiptID string, Hash string) tokenLedgerExecResult {
	var result tokenLedgerExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AccountID, AppID, Key, ReceiptID, Hash)
	return result
}

func tokenLedgerInsertReceipt(Transaction *SQLTransaction, Context Context, Query string, Id string, Issuer string, Asset string, Account string, App string, Event string, Amount int64, Sequence int64, Previous string, Hash string, Signature string, Created string, Source string, Reference string) tokenLedgerExecResult {
	var result tokenLedgerExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Id, Issuer, Asset, Account, App, Event, Amount, Sequence, Previous, Hash, Signature, Created, Source, Reference)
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

func tokenLedgerReadBalance(row *Row) tokenLedgerBalanceResult {
	var result tokenLedgerBalanceResult
	var nullable SqlNullInt64
	result.Error = row.Scan(&nullable)
	if result.Error == nil && tokenLedgerIntegerValid(nullable) {
		result.Value = tokenLedgerIntegerValue(nullable)
	}
	return result
}

func tokenLedgerReadReceipt(row *Row) ReceiptResult {
	var result ReceiptResult
	var item TokenReceipt
	result.Error = row.Scan(&item.ReceiptID, &item.IssuerID, &item.AssetID, &item.AccountID, &item.AppID, &item.EventType, &item.AmountDelta, &item.LedgerSeq, &item.PreviousHash, &item.EventHash, &item.CreatedAt, &item.SourceType, &item.SourceRef, &item.Signature)
	if errorsIs(result.Error, sqlNoRows()) {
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

func tokenLedgerReadReceipts(rows *Rows) ReceiptsResult {
	var result ReceiptsResult
	defer ignoreCleanupError(rows.Close)
	var values []TokenReceipt
	for sqlNext(rows) {
		var item TokenReceipt
		result.Error = rows.Scan(&item.ReceiptID, &item.IssuerID, &item.AssetID, &item.AccountID, &item.AppID, &item.EventType, &item.AmountDelta, &item.LedgerSeq, &item.PreviousHash, &item.EventHash, &item.CreatedAt, &item.SourceType, &item.SourceRef, &item.Signature)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}

func tokenLedgerBalance(database *Database, context Context, accountID string, assetID string) tokenLedgerBalanceResult {
	return tokenLedgerReadBalance(database.QueryRowContext(context, "SELECT SUM(amount_delta)\nFROM token_ledger\nWHERE account_id=?1 AND asset_id=?2\n", accountID, assetID))
}

func tokenLedgerAvailableTx(transaction *SQLTransaction, context Context, accountID string, appID string, sourceType string, sourceRef string) tokenLedgerBalanceResult {
	available := tokenAllocationAvailableTx(transaction, context, accountID, appID, sourceType, sourceRef)
	var result tokenLedgerBalanceResult
	result.Value = available.Value
	result.Error = available.Error
	return result
}

func tokenLedgerAppBalance(database *Database, context Context, accountID string, assetID string, appID string) tokenLedgerBalanceResult {
	return tokenLedgerReadBalance(database.QueryRowContext(context, "SELECT SUM(amount_delta)\nFROM token_ledger\nWHERE account_id=?1 AND asset_id=?2 AND app_id=?3\n", accountID, assetID, appID))
}

func tokenLedgerBalanceTx(transaction *SQLTransaction, context Context, accountID string, assetID string) tokenLedgerBalanceResult {
	return tokenLedgerReadBalance(transaction.QueryRowContext(context, "SELECT SUM(amount_delta)\nFROM token_ledger\nWHERE account_id=?1 AND asset_id=?2\n", accountID, assetID))
}

func tokenLedgerList(database *Database, context Context, accountID string, assetID string, since int64) ReceiptsResult {
	queried := tokenLedgerQueryLedger(database, context, `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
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

func tokenLedgerAppList(database *Database, context Context, accountID string, assetID string, appID string, since int64) ReceiptsResult {
	queried := tokenLedgerQueryAppLedger(database, context, `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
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

func tokenLedgerListPage(database *Database, context Context, accountID string, assetID string, appID string, since int64, limit int64) ReceiptsResult {
	var result ReceiptsResult
	if limit < 1 || limit > 100 {
		result.Error = errorsNew("invalid ledger limit")
		return result
	}
	arguments := []any{accountID, assetID, since, appID, limit}
	queried := sqlQuery(database, context, "SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,previous_hash,event_hash,created_at,source_type,source_ref,signature FROM token_ledger WHERE account_id=?1 AND asset_id=?2 AND ledger_seq>?3 AND (?4='' OR app_id=?4) ORDER BY ledger_seq LIMIT ?5", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	return tokenLedgerReadReceipts(queried.Value)
}

func tokenLedgerByID(database *Database, context Context, id string) ReceiptResult {
	return tokenLedgerReadReceipt(database.QueryRowContext(context, `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
    previous_hash,event_hash,created_at,source_type,source_ref,signature
FROM token_ledger
WHERE receipt_id=?1
`, id))
}

func tokenLedgerByIDTx(transaction *SQLTransaction, context Context, id string) ReceiptResult {
	return tokenLedgerReadReceipt(transaction.QueryRowContext(context, `SELECT receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,
    previous_hash,event_hash,created_at,source_type,source_ref,signature
FROM token_ledger
WHERE receipt_id=?1
`, id))
}

func tokenLedgerInsert(transaction *SQLTransaction, context Context, signer PrivateKey, input TokenEventInput, unavailable Error) ReceiptResult {
	var result ReceiptResult
	if len(signer) != 64 {
		result.Error = unavailable
		return result
	}
	result.Error = tokenReceiptValidate(input)
	if result.Error != nil {
		return result
	}
	var sequence SqlNullInt64
	var previous NullString
	result.Error = transaction.QueryRowContext(context, "SELECT ledger_seq,event_hash\nFROM token_ledger\nORDER BY ledger_seq DESC\nLIMIT 1").
		Scan(&sequence, &previous)
	if result.Error != nil && !errorsIs(result.Error, sqlNoRows()) {
		return result
	}
	generated := resourceIdNew()
	result.Error = generated.Error
	if result.Error != nil {
		return result
	}
	var payload ReceiptPayload
	payload.ReceiptID = generated.Value
	payload.IssuerID = "waozi"
	payload.AssetID = "waozi:token"
	payload.AccountID = input.AccountID
	payload.AppID = input.AppID
	payload.EventType = input.EventType
	payload.AmountDelta = input.AmountDelta
	payload.LedgerSeq = 1
	if tokenLedgerIntegerValid(sequence) {
		payload.LedgerSeq = tokenLedgerIntegerValue(sequence) + 1
	}
	payload.PreviousHash = sqlNullStringValue(previous)
	payload.CreatedAt = timeFormat(timeUTC(timeNow()), "2006-01-02T15:04:05Z07:00")
	payload.SourceType = input.SourceType
	payload.SourceRef = input.SourceRef
	payload.EventHash = tokenReceiptHash(payload)
	receipt := tokenReceiptFromPayload(payload, ed25519Sign(signer, tokenReceiptCanonical(payload)))
	written := tokenLedgerInsertReceipt(transaction, context, `INSERT INTO token_ledger(receipt_id,issuer_id,asset_id,account_id,app_id,event_type,amount_delta,ledger_seq,previous_hash,event_hash,signature,created_at,source_type,source_ref)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13,?14)`, receipt.ReceiptID, receipt.IssuerID, receipt.AssetID, receipt.AccountID, receipt.AppID, receipt.EventType, int64(receipt.AmountDelta), int64(receipt.LedgerSeq), receipt.PreviousHash, receipt.EventHash, receipt.Signature, receipt.CreatedAt, receipt.SourceType, receipt.SourceRef)
	result.Error = written.Error
	if result.Error == nil {
		result.Error = tokenAllocationRecordTx(transaction, context, receipt)
	}
	if result.Error == nil {
		result.Value = receipt
		result.Found = true
	}
	return result
}

func tokenLedgerCreditPaymentTx(transaction *SQLTransaction, context Context, signer PrivateKey, provider string, paymentID string, input TokenEventInput, unavailable Error) CreditResult {
	var result CreditResult
	receiptID := ""
	result.Error = transaction.QueryRowContext(context, "SELECT receipt_id\nFROM token_processed_payments\nWHERE provider=?1 AND provider_payment_id=?2", provider, paymentID).
		Scan(&receiptID)
	if result.Error == nil {
		accountID := ""
		assetID := ""
		var amount int64 = 0
		result.Error = transaction.QueryRowContext(context, `SELECT account_id,asset_id,amount
FROM token_processed_payments
WHERE provider=?1 AND provider_payment_id=?2`, provider, paymentID).
			Scan(&accountID, &assetID, &amount)
		if result.Error != nil {
			return result
		}
		if accountID != input.AccountID || assetID != "waozi:token" || amount != input.AmountDelta {
			result.Error = errorsNew("provider payment id collision")
			return result
		}
		existing := tokenLedgerByIDTx(transaction, context, receiptID)
		result.Error = existing.Error
		if result.Error != nil {
			return result
		}
		if !existing.Found {
			result.Error = errorsNew("processed payment receipt missing")
			return result
		}
		result.Value = existing.Value
		return result
	}
	if !errorsIs(result.Error, sqlNoRows()) {
		return result
	}
	inserted := tokenLedgerInsert(transaction, context, signer, input, unavailable)
	result.Error = inserted.Error
	if result.Error != nil {
		return result
	}
	written := tokenLedgerInsertPayment(transaction, context, `INSERT INTO token_processed_payments(provider,provider_payment_id,account_id,asset_id,amount,receipt_id)
VALUES(?1,?2,?3,?4,?5,?6)`, provider, paymentID, input.AccountID, "waozi:token", int64(input.AmountDelta), inserted.Value.ReceiptID)
	result.Error = written.Error
	if result.Error == nil {
		result.Value = inserted.Value
		result.Created = true
	}
	return result
}

func tokenLedgerCreditPayment(database *Database, context Context, signer PrivateKey, provider string, paymentID string, input TokenEventInput, unavailable Error) CreditResult {
	var result CreditResult
	if provider == "" || paymentID == "" {
		result.Error = errorsNew("provider payment id required")
		return result
	}
	begun := tokenLedgerBegin(database, context, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(begun.Value.Rollback)
	result = tokenLedgerCreditPaymentTx(begun.Value, context, signer, provider, paymentID, input, unavailable)
	if result.Error == nil {
		result.Error = sqlCommit(begun.Value)
	}
	return result
}

func tokenLedgerSpend(database *Database, context Context, signer PrivateKey, input TokenEventInput, key string, unavailable Error) SpendResult {
	return tokenLedgerAuthorizedSpend(database, context, signer, input, key, unavailable, TokenAuthorizationResult{})
}

func tokenLedgerAuthorizedSpend(database *Database, context Context, signer PrivateKey, input TokenEventInput, key string, unavailable Error, authorization TokenAuthorizationResult) SpendResult {
	begun := tokenLedgerBegin(database, context, nil)
	var result SpendResult
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(begun.Value.Rollback)
	result = tokenLedgerSpendTx(begun.Value, context, signer, input, key, unavailable)
	if result.Error == nil && authorization.Signed {
		proof := authorization.Value
		_, result.Error = begun.Value.ExecContext(context, `UPDATE server_device_keys SET last_used_at=?4 WHERE account_id=?1 AND app_id=?2 AND device_key_id=?3 AND revoked_at=''`, proof.AccountID, proof.AppID, proof.DeviceKeyID, timestampCanonicalNow())
	}
	if result.Error == nil {
		result.Error = sqlCommit(begun.Value)
	}
	return result
}

func tokenLedgerSpendTx(transaction *SQLTransaction, context Context, signer PrivateKey, input TokenEventInput, key string, unavailable Error) SpendResult {
	var result SpendResult
	if input.AmountDelta >= 0 {
		result.Error = errorsNew("spend amount must be negative")
		return result
	}
	if input.SourceType == "spend" {
		actionParts := strings.Split(input.SourceRef, ":")
		if len(actionParts) == 2 && tokenShopTitle(actionParts[0]) == input.AppID && actionParts[1] == key {
			legacyID := ""
			legacyHash := ""
			legacyError := transaction.QueryRowContext(context, "SELECT receipt_id,request_hash FROM token_spend_nonces WHERE account_id=?1 AND app_id=?2 AND idempotency_key=?3", input.AccountID, "entity", key).
				Scan(&legacyID, &legacyHash)
			if legacyError != nil && !errorsIs(legacyError, sqlNoRows()) {
				result.Error = legacyError
				return result
			}
			if legacyError == nil {
				legacy := tokenLedgerByIDTx(transaction, context, legacyID)
				if legacy.Error != nil {
					result.Error = legacy.Error
					return result
				}
				if legacy.Found && legacy.Value.AccountID == input.AccountID && legacy.Value.AppID == "entity" && legacy.Value.AssetID == "waozi:token" && legacy.Value.SourceType == input.SourceType && legacy.Value.SourceRef == input.SourceRef && legacy.Value.AmountDelta == input.AmountDelta {
					balance := tokenLedgerBalanceTx(transaction, context, input.AccountID, "waozi:token")
					result.Error = balance.Error
					result.Balance = balance.Value
					result.Value = legacy.Value
					return result
				}
			}
		}
	}
	requestHash := tokenReceiptSpendRequestHash(input)
	receiptID := ""
	previousHash := ""
	result.Error = transaction.QueryRowContext(context, `SELECT receipt_id,request_hash
FROM token_spend_nonces
WHERE account_id=?1 AND app_id=?2 AND idempotency_key=?3`, input.AccountID, input.AppID, key).
		Scan(&receiptID, &previousHash)
	if result.Error == nil {
		if previousHash != "" && previousHash != requestHash {
			result.Error = errorsNew("idempotency key reused for different spend")
			return result
		}
		existing := tokenLedgerByIDTx(transaction, context, receiptID)
		result.Error = existing.Error
		if result.Error != nil {
			return result
		}
		if !existing.Found {
			result.Error = errorsNew("spend receipt missing")
			return result
		}
		balance := tokenLedgerBalanceTx(transaction, context, input.AccountID, "waozi:token")
		result.Error = balance.Error
		if result.Error != nil {
			return result
		}
		result.Value = existing.Value
		result.Balance = balance.Value
		return result
	}
	if !errorsIs(result.Error, sqlNoRows()) {
		return result
	}
	balance := tokenLedgerBalanceTx(transaction, context, input.AccountID, "waozi:token")
	result.Error = balance.Error
	if result.Error != nil {
		return result
	}
	available := tokenLedgerAvailableTx(transaction, context, input.AccountID, input.AppID, input.SourceType, input.SourceRef)
	if available.Error != nil {
		result.Error = available.Error
		return result
	}
	if input.AmountDelta == -9223372036854775808 || (0-input.AmountDelta) > available.Value {
		result.Balance = balance.Value
		result.Error = errorsNew("insufficient balance")
		return result
	}
	inserted := tokenLedgerInsert(transaction, context, signer, input, unavailable)
	result.Error = inserted.Error
	if result.Error != nil {
		return result
	}
	written := tokenLedgerInsertNonce(transaction, context, `INSERT INTO token_spend_nonces(account_id,app_id,idempotency_key,receipt_id,request_hash)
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
