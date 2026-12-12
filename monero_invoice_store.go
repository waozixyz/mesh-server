package main

import (
	"strconv"
	"strings"
)

type InvoiceRecord struct {
	AccountID string
	Invoice   MoneroInvoiceResponse
}

type InvoiceResult struct {
	Value MoneroInvoiceResponse
	Found bool
	Error Error
}

type InvoicesResult struct {
	Value []InvoiceRecord
	Error Error
}

var ReceiptSQL = "UPDATE token_payment_intents SET receipt_id=?3 WHERE account_id=?1 AND id=?2 AND provider='monero'"
var InvoiceSQL = `SELECT id,app_id,status,product_id,asset_id,token_units,provider_amount,provider_address,provider_ref,provider_payment_id,expires_at,receipt_id
FROM token_payment_intents
WHERE account_id=?1 AND id=?2 AND provider='monero'
`
var PendingSQL = `SELECT account_id,id,app_id,status,product_id,asset_id,token_units,provider_amount,
    provider_address,provider_ref,provider_payment_id,expires_at,receipt_id
FROM token_payment_intents
WHERE provider='monero' AND status='pending'
ORDER BY created_at
LIMIT ?1
`
var ExpiredSQL = `SELECT account_id,id,app_id,status,product_id,asset_id,token_units,provider_amount,
    provider_address,provider_ref,provider_payment_id,expires_at,receipt_id
FROM token_payment_intents
WHERE provider='monero' AND status='expired' AND receipt_id='' AND expires_at>=?1
ORDER BY created_at
LIMIT ?2
`
var InsertSQL = `INSERT INTO token_payment_intents(id,provider,account_id,app_id,product_id,asset_id,token_units,
    provider_amount,provider_address,provider_ref,status,expires_at)
VALUES(?1,'monero',?2,?3,?4,?5,?6,?7,?8,?9,'pending',?10)
`
var ExpireSQL = `UPDATE token_payment_intents
SET status='expired', updated_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND id=?2 AND provider='monero' AND status='pending'
`
var SettleExpiredSQL = `UPDATE token_payment_intents
SET status='paid', receipt_id=?3, provider_payment_id=?4, updated_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND id=?2 AND provider='monero' AND status='expired' AND receipt_id=''
`

func moneroInvoiceStoreDestinations(invoice *MoneroInvoiceResponse, receiptID *string) [12]any {
	var values [12]any
	values[0] = &invoice.ID
	values[1] = &invoice.AppID
	values[2] = &invoice.Status
	values[3] = &invoice.ProductID
	values[4] = &invoice.AssetID
	values[5] = &invoice.TokenUnits
	values[6] = &invoice.AtomicAmount
	values[7] = &invoice.Address
	values[8] = &invoice.AddressIndex
	values[9] = &invoice.PaymentID
	values[10] = &invoice.ExpiresAt
	values[11] = receiptID
	return values
}

func moneroInvoiceStoreAttachReceipt(database *Database, context Context, invoice *MoneroInvoiceResponse, receiptID string) Error {
	if receiptID == "" {
		return nil
	}
	loaded := tokenLedgerByID(database, context, receiptID)
	if loaded.Error != nil {
		return loaded.Error
	}
	if loaded.Found {
		invoice.Receipt = &loaded.Value
	}
	return nil
}

func moneroInvoiceStoreList(database *Database, context Context, query string, arguments []any, attachReceipt bool) InvoicesResult {
	var result InvoicesResult
	rows := sqlQuery(database, context, query, arguments)
	result.Error = rows.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(rows.Value.Close)
	records := make([]InvoiceRecord, 0)
	for sqlNext(rows.Value) {
		var record InvoiceRecord
		receiptID := ""
		invoiceValues := moneroInvoiceStoreDestinations(&record.Invoice, &receiptID)
		var values [13]any
		values[0] = &record.AccountID
		for index := int64(0); index <= 11; index++ {
			values[(index + 1)] = invoiceValues[index]
		}
		result.Error = sqlScanRows(rows.Value, values[:13:13])
		if result.Error != nil {
			return result
		}
		if attachReceipt {
			result.Error = moneroInvoiceStoreAttachReceipt(database, context, &record.Invoice, receiptID)
			if result.Error != nil {
				return result
			}
		}
		records = append(records, record)
	}
	result.Value = records
	result.Error = sqlRowsError(rows.Value)
	return result
}

func moneroInvoiceStoreMarkPaid(database *Database, context Context, query string, accountID string, id string, receiptID string, paymentRef string, unchanged string) Error {
	arguments := []any{accountID, id, receiptID, paymentRef}
	updated := sqlExec(database, context, query, arguments)
	if updated.Error != nil {
		return updated.Error
	}
	changed := sqlRowsAffected(updated.Value)
	if changed.Error != nil {
		return changed.Error
	}
	if changed.Value == 0 {
		return errorsNew(unchanged)
	}
	return nil
}

func moneroInvoiceStoreCreate(database *Database, context Context, accountID string, appID string, product TokenProduct, config Config, unavailable Error) InvoiceResult {
	var result InvoiceResult
	if product.MoneroAtomicAmount <= 0 {
		result.Error = errorsNew("monero amount required")
		return result
	}
	identifier := resourceIdNew()
	result.Error = identifier.Error
	if result.Error != nil {
		return result
	}
	label := []string{"daochi-", identifier.Value}
	address := moneroWalletCreateAddress(context, config, strings.Join(label, ""), unavailable)
	result.Error = address.Error
	if result.Error != nil {
		return result
	}
	expiresAt := timeFormat(timeAdd(timeUTC(timeNow()), Duration(2700000000000)), "2006-01-02T15:04:05.000000000Z07:00")
	arguments := [10]any{identifier.Value, accountID, appID, product.ProductID, "waozi:token", product.TokenUnits, product.MoneroAtomicAmount, address.Address, strconv.Itoa(int(address.Index)), expiresAt}
	inserted := sqlExec(database, context, `INSERT INTO token_payment_intents(id,provider,account_id,app_id,product_id,asset_id,token_units,
    provider_amount,provider_address,provider_ref,status,expires_at)
VALUES(?1,'monero',?2,?3,?4,?5,?6,?7,?8,?9,'pending',?10)
`, arguments[:10:10])
	result.Error = inserted.Error
	if result.Error != nil {
		return result
	}
	result.Value.ID = identifier.Value
	result.Value.AppID = appID
	result.Value.Status = "pending"
	result.Value.ProductID = product.ProductID
	result.Value.AssetID = "waozi:token"
	result.Value.TokenUnits = product.TokenUnits
	result.Value.AtomicAmount = product.MoneroAtomicAmount
	result.Value.Address = address.Address
	result.Value.AddressIndex = address.Index
	result.Value.ExpiresAt = expiresAt
	result.Found = true
	return result
}

func moneroInvoiceStoreInvoice(database *Database, context Context, accountID string, id string) InvoiceResult {
	var result InvoiceResult
	arguments := [2]any{accountID, id}
	row := sqlQueryRow(database, context, `SELECT id,app_id,status,product_id,asset_id,token_units,provider_amount,provider_address,provider_ref,provider_payment_id,expires_at,receipt_id
FROM token_payment_intents
WHERE account_id=?1 AND id=?2 AND provider='monero'
`, arguments[:2:2])
	var invoice MoneroInvoiceResponse
	receiptID := ""
	destinations := moneroInvoiceStoreDestinations(&invoice, &receiptID)
	result.Error = sqlScanRow(row, destinations[:12:12])
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		return result
	}
	result.Error = moneroInvoiceStoreAttachReceipt(database, context, &invoice, receiptID)
	if result.Error != nil {
		return result
	}
	result.Value = invoice
	result.Found = true
	return result
}

func moneroInvoiceStorePending(database *Database, context Context, limit int) InvoicesResult {
	if limit <= 0 {
		limit = 100
	}
	arguments := [1]any{limit}
	return moneroInvoiceStoreList(database, context, `SELECT account_id,id,app_id,status,product_id,asset_id,token_units,provider_amount,
    provider_address,provider_ref,provider_payment_id,expires_at,receipt_id
FROM token_payment_intents
WHERE provider='monero' AND status='pending'
ORDER BY created_at
LIMIT ?1
`, arguments[:1:1], true)
}

func moneroInvoiceStoreExpired(database *Database, context Context, limit int) InvoicesResult {
	if limit <= 0 {
		limit = 50
	}
	cutoff := timeFormat(timeAdd(timeUTC(timeNow()), Duration(-2592000000000000)), "2006-01-02T15:04:05.000000000Z07:00")
	arguments := [2]any{cutoff, limit}
	return moneroInvoiceStoreList(database, context, `SELECT account_id,id,app_id,status,product_id,asset_id,token_units,provider_amount,
    provider_address,provider_ref,provider_payment_id,expires_at,receipt_id
FROM token_payment_intents
WHERE provider='monero' AND status='expired' AND receipt_id='' AND expires_at>=?1
ORDER BY created_at
LIMIT ?2
`, arguments[:2:2], false)
}

func moneroInvoiceStoreMarkPendingPaid(database *Database, context Context, accountID string, id string, receiptID string, paymentRef string) Error {
	return moneroInvoiceStoreMarkPaid(database, context, `UPDATE token_payment_intents
SET status='paid', receipt_id=?3, provider_payment_id=?4, updated_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND id=?2 AND provider='monero' AND status='pending'
`, accountID, id, receiptID, paymentRef, "invoice not pending")
}

func moneroInvoiceStoreMarkExpired(database *Database, context Context, accountID string, id string) Error {
	arguments := [2]any{accountID, id}
	changed := sqlExec(database, context, `UPDATE token_payment_intents
SET status='expired', updated_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND id=?2 AND provider='monero' AND status='pending'
`, arguments[:2:2])
	return changed.Error
}

func moneroInvoiceStoreSettleExpired(database *Database, context Context, accountID string, id string, receiptID string, paymentRef string) Error {
	return moneroInvoiceStoreMarkPaid(database, context, `UPDATE token_payment_intents
SET status='paid', receipt_id=?3, provider_payment_id=?4, updated_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND id=?2 AND provider='monero' AND status='expired' AND receipt_id=''
`, accountID, id, receiptID, paymentRef, "expired invoice no longer unsettled")
}

func moneroInvoiceStoreCreditPaid(database *Database, context Context, signer PrivateKey, accountID string, id string, paymentRef string, event TokenEventInput, expired bool, unavailable Error) CreditResult {
	var result CreditResult
	begun := sqlBegin(database, context, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	query := `UPDATE token_payment_intents
SET status='paid', receipt_id=?3, provider_payment_id=?4, updated_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND id=?2 AND provider='monero' AND status='pending'
`
	unchanged := "invoice not pending"
	if expired {
		query = `UPDATE token_payment_intents
SET status='paid', receipt_id=?3, provider_payment_id=?4, updated_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND id=?2 AND provider='monero' AND status='expired' AND receipt_id=''
`
		unchanged = "expired invoice no longer unsettled"
	}
	claim := []any{accountID, id, "", paymentRef}
	claimed := sqlExecTx(transaction, context, query, claim)
	result.Error = claimed.Error
	if result.Error != nil {
		return result
	}
	changed := sqlRowsAffected(claimed.Value)
	result.Error = changed.Error
	if result.Error != nil {
		return result
	}
	if changed.Value == 0 {
		result.Error = errorsNew(unchanged)
		return result
	}
	credited := tokenLedgerCreditPaymentTx(transaction, context, signer, "monero", paymentRef, event, unavailable)
	if credited.Error != nil {
		result.Error = credited.Error
		return result
	}
	receipt := []any{accountID, id, credited.Value.ReceiptID}
	written := sqlExecTx(transaction, context, "UPDATE token_payment_intents SET receipt_id=?3 WHERE account_id=?1 AND id=?2 AND provider='monero'", receipt)
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	result.Error = sqlCommit(transaction)
	if result.Error != nil {
		return result
	}
	return credited
}
