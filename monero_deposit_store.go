package main

import (
	"fmt"
	"strings"
)

type AddressResult struct {
	Value MoneroAccountAddress
	Found bool
	Error Error
}

type HeightResult struct {
	Value int64
	Error Error
}

type OwnersResult struct {
	Value map[[2]int]string
	Error Error
}

type DepositResult struct {
	Value MoneroDeposit
	Error Error
}

type UpdateResult struct {
	Value int
	Error Error
}

type DepositsResult struct {
	Value []MoneroDeposit
	Error Error
}

var AddressSQL = `SELECT m.account_id,COALESCE(u.alias,''),COALESCE(u.profile_icon,0),m.address,m.account_index,m.address_index,m.created_at
FROM monero_account_addresses m
LEFT JOIN server_users u ON u.user_id_hash=m.account_id
WHERE m.account_id=?1 AND m.disabled_at=''
`
var DepositSQL = `SELECT tx_id,account_id,amount_atomic,token_units,block_height,confirmations,status,first_seen_at,
    confirmed_at,credited_at,receipt_id,account_index,address_index,unlock_time,locked,double_spend_seen,
    rate_atomic_amount,rate_token_units,usd_cents,usd_updated_at,usd_sources
FROM monero_deposits WHERE tx_id=?1 AND account_index=?2 AND address_index=?3
`
var DepositsSQL = `SELECT tx_id,account_id,amount_atomic,token_units,block_height,confirmations,status,first_seen_at,
    confirmed_at,credited_at,receipt_id,account_index,address_index,unlock_time,locked,double_spend_seen,
    rate_atomic_amount,rate_token_units,usd_cents,usd_updated_at,usd_sources
FROM monero_deposits WHERE account_id=?1 ORDER BY first_seen_at DESC LIMIT ?2
`
var ReconcileDepositsSQL = `SELECT tx_id,account_id,amount_atomic,token_units,block_height,confirmations,status,first_seen_at,
    confirmed_at,credited_at,receipt_id,account_index,address_index,unlock_time,locked,double_spend_seen,
    rate_atomic_amount,rate_token_units,usd_cents,usd_updated_at,usd_sources
FROM monero_deposits WHERE status IN ('credited','compensation_hold','conflict_hold')
ORDER BY first_seen_at,tx_id,account_index,address_index
`
var InsertDepositSQL = `INSERT INTO monero_deposits(tx_id,account_index,address_index,account_id,amount_atomic,block_height,
    confirmations,unlock_time,locked,double_spend_seen,status,rate_atomic_amount,rate_token_units,
    usd_cents,usd_updated_at,usd_sources,token_units)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13,?14,?15,?16,?17)
ON CONFLICT(tx_id,account_index,address_index) DO UPDATE SET
    amount_atomic=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.amount_atomic ELSE excluded.amount_atomic END,
    block_height=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.block_height ELSE excluded.block_height END,
    confirmations=excluded.confirmations,
    unlock_time=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.unlock_time ELSE excluded.unlock_time END,
    locked=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.locked ELSE excluded.locked END,
    double_spend_seen=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.double_spend_seen ELSE excluded.double_spend_seen END,
    status=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.status ELSE excluded.status END,
    updated_at=CURRENT_TIMESTAMP
`

func moneroDepositStoreDepositDestinations(value *MoneroDeposit) [21]any {
	var destinations [21]any
	destinations[0] = &value.TxID
	destinations[1] = &value.AccountID
	destinations[2] = &value.AmountAtomic
	destinations[3] = &value.TokenUnits
	destinations[4] = &value.BlockHeight
	destinations[5] = &value.Confirmations
	destinations[6] = &value.Status
	destinations[7] = &value.FirstSeenAt
	destinations[8] = &value.ConfirmedAt
	destinations[9] = &value.CreditedAt
	destinations[10] = &value.ReceiptID
	destinations[11] = &value.AccountIndex
	destinations[12] = &value.AddressIndex
	destinations[13] = &value.UnlockTime
	destinations[14] = &value.Locked
	destinations[15] = &value.DoubleSpendSeen
	destinations[16] = &value.RateAtomic
	destinations[17] = &value.RateTokenUnits
	destinations[18] = &value.UsdCents
	destinations[19] = &value.UsdUpdatedAt
	destinations[20] = &value.UsdSources
	return destinations
}

func moneroDepositStoreAttachReceipt(database *Database, context Context, value *MoneroDeposit) Error {
	if value.ReceiptID == "" {
		return nil
	}
	receipt := tokenLedgerByID(database, context, value.ReceiptID)
	if receipt.Error != nil {
		return receipt.Error
	}
	if receipt.Found {
		value.Receipt = &receipt.Value
	}
	return nil
}

func moneroDepositStoreAccountAddress(database *Database, context Context, accountID string) AddressResult {
	var result AddressResult
	var arguments [1]any
	arguments[0] = accountID
	row := sqlQueryRow(database, context, `SELECT m.account_id,COALESCE(u.alias,''),COALESCE(u.profile_icon,0),m.address,m.account_index,m.address_index,m.created_at
FROM monero_account_addresses m
LEFT JOIN server_users u ON u.user_id_hash=m.account_id
WHERE m.account_id=?1 AND m.disabled_at=''
`, arguments[:1:1])
	var value MoneroAccountAddress
	var destinations [7]any
	destinations[0] = &value.AccountID
	destinations[1] = &value.Alias
	destinations[2] = &value.ProfileIcon
	destinations[3] = &value.Address
	destinations[4] = &value.AccountIndex
	destinations[5] = &value.AddressIndex
	destinations[6] = &value.CreatedAt
	result.Error = sqlScanRow(row, destinations[:7:7])
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
		return result
	}
	result.Value = value
	result.Found = result.Error == nil
	return result
}

func moneroDepositStoreCreateAccountAddress(database *Database, context Context, accountID string, configuration Config, missingUser Error, unavailable Error) AddressResult {
	var result AddressResult
	if !identityValidUserID(accountID) {
		result.Error = errorsNew("invalid account id")
		return result
	}
	var arguments [1]any
	arguments[0] = accountID
	row := sqlQueryRow(database, context, "SELECT EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)", arguments[:1:1])
	var exists = 0
	var destinations [1]any
	destinations[0] = &exists
	result.Error = sqlScanRow(row, destinations[:1:1])
	if result.Error != nil {
		return result
	}
	if exists == 0 {
		result.Error = missingUser
		return result
	}
	resource := resourceIdNew()
	result.Error = resource.Error
	if result.Error != nil {
		return result
	}
	var label [2]string
	label[0] = "daochi-account-"
	label[1] = resource.Value
	allocation := moneroWalletCreateAddress(context, configuration, strings.Join(label[:2:2], ""), unavailable)
	result.Error = allocation.Error
	if result.Error != nil {
		return result
	}
	var values [4]any
	values[0] = accountID
	values[1] = allocation.Index
	values[2] = allocation.Address
	values[3] = resource.Value
	inserted := sqlExec(database, context, "INSERT INTO monero_account_addresses(account_id,account_index,address_index,address,allocation_id) VALUES(?1,0,?2,?3,?4)", values[:4:4])
	if inserted.Error != nil {
		existing := moneroDepositStoreAccountAddress(database, context, accountID)
		if existing.Error == nil && existing.Found {
			return existing
		}
		result.Error = inserted.Error
		return result
	}
	return moneroDepositStoreAccountAddress(database, context, accountID)
}

func moneroDepositStoreScanHeight(database *Database, context Context) HeightResult {
	var result HeightResult
	row := sqlQueryRow(database, context, "SELECT last_height FROM monero_wallet_state WHERE wallet_id='default'", nil)
	var destinations [1]any
	destinations[0] = &result.Value
	result.Error = sqlScanRow(row, destinations[:1:1])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
	}
	return result
}

func moneroDepositStoreScanFrom(database *Database, context Context, bookmark int64) HeightResult {
	var result HeightResult
	arguments := []any{bookmark}
	row := sqlQueryRow(database, context, "SELECT COALESCE(MIN(block_height),?1) FROM monero_deposits WHERE receipt_id='' AND status IN ('confirming','confirmed') AND block_height>0 AND block_height<?1", arguments)
	destinations := []any{&result.Value}
	result.Error = sqlScanRow(row, destinations)
	if result.Error == nil && result.Value > 0 {
		result.Value--
	}
	return result
}

func moneroDepositStoreSaveScanHeight(database *Database, context Context, height int64) Error {
	if height <= 0 {
		return nil
	}
	var arguments [2]any
	arguments[0] = height
	arguments[1] = timestampCanonicalNow()
	updated := sqlExec(database, context, "INSERT INTO monero_wallet_state(wallet_id,last_height,updated_at) VALUES('default',?1,?2) ON CONFLICT(wallet_id) DO UPDATE SET last_height=CASE WHEN excluded.last_height<monero_wallet_state.last_height THEN 0 ELSE excluded.last_height END,updated_at=excluded.updated_at", arguments[:2:2])
	return updated.Error
}

func moneroDepositStoreReconcileDeposits(database *Database, context Context) DepositsResult {
	var result DepositsResult
	value_0 := `SELECT tx_id,account_id,amount_atomic,token_units,block_height,confirmations,status,first_seen_at,
    confirmed_at,credited_at,receipt_id,account_index,address_index,unlock_time,locked,double_spend_seen,
    rate_atomic_amount,rate_token_units,usd_cents,usd_updated_at,usd_sources
FROM monero_deposits WHERE status IN ('credited','compensation_hold','conflict_hold')
ORDER BY first_seen_at,tx_id,account_index,address_index
`
	query := sqlQuery(database, context, value_0, nil)
	result.Error = query.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(query.Value.Close)
	var values []MoneroDeposit
	for sqlNext(query.Value) {
		var item MoneroDeposit
		destinations := moneroDepositStoreDepositDestinations(&item)
		result.Error = sqlScanRows(query.Value, destinations[:21:21])
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = sqlCloseRows(query.Value)
	if result.Error != nil {
		return result
	}
	result.Error = sqlRowsError(query.Value)
	if result.Error != nil {
		return result
	}
	result.Value = values
	return result
}

func moneroDepositStoreRollbackHoldDeposits(database *Database, context Context) Error {
	value_0 := "UPDATE monero_deposits SET status='rollback_hold',updated_at=CURRENT_TIMESTAMP WHERE status IN ('credited','compensation_hold','conflict_hold')"
	updated := sqlExec(database, context, value_0, nil)
	return updated.Error
}

func moneroDepositStoreAddressOwners(database *Database, context Context) OwnersResult {
	var result OwnersResult
	value_0 := "SELECT account_index,address_index,account_id FROM monero_account_addresses WHERE disabled_at=''"
	query := sqlQuery(database, context, value_0, nil)
	result.Error = query.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(query.Value.Close)
	owners := make(map[[2]int]string)
	for sqlNext(query.Value) {
		var indices [2]int
		accountID := ""
		var destinations [3]any
		destinations[0] = &(indices[0])
		destinations[1] = &(indices[1])
		destinations[2] = &accountID
		result.Error = sqlScanRows(query.Value, destinations[:3:3])
		if result.Error != nil {
			return result
		}
		owners[indices] = accountID
	}
	result.Value = owners
	result.Error = sqlRowsError(query.Value)
	return result
}

func moneroDepositStoreDeposit(database *Database, context Context, transactionID string, account int, address int) DepositResult {
	var result DepositResult
	var arguments [3]any
	arguments[0] = transactionID
	arguments[1] = account
	arguments[2] = address
	row := sqlQueryRow(database, context, `SELECT tx_id,account_id,amount_atomic,token_units,block_height,confirmations,status,first_seen_at,
    confirmed_at,credited_at,receipt_id,account_index,address_index,unlock_time,locked,double_spend_seen,
    rate_atomic_amount,rate_token_units,usd_cents,usd_updated_at,usd_sources
FROM monero_deposits WHERE tx_id=?1 AND account_index=?2 AND address_index=?3
`, arguments[:3:3])
	var value MoneroDeposit
	destinations := moneroDepositStoreDepositDestinations(&value)
	result.Error = sqlScanRow(row, destinations[:21:21])
	if result.Error != nil {
		return result
	}
	result.Error = moneroDepositStoreAttachReceipt(database, context, &value)
	if result.Error == nil {
		result.Value = value
	}
	return result
}

func moneroDepositStoreUpsertDeposit(database *Database, context Context, accountID string, transfer WalletTransfer, status string, configuration Config) DepositResult {
	var result DepositResult
	conversion := moneroWalletTokenUnits(transfer.Amount, configuration.MoneroRateAtomicAmount, configuration.MoneroRateTokenUnits)
	quote := exchangeRateCurrent(timeUnix(timeNow()))
	var arguments [17]any
	arguments[0] = transfer.TxID
	arguments[1] = transfer.SubaddrIndex.Major
	arguments[2] = transfer.SubaddrIndex.Minor
	arguments[3] = accountID
	arguments[4] = transfer.Amount
	arguments[5] = transfer.Height
	arguments[6] = transfer.Confirmations
	arguments[7] = transfer.UnlockTime
	arguments[8] = transfer.Locked
	arguments[9] = transfer.DoubleSpendSeen
	arguments[10] = status
	arguments[11] = configuration.MoneroRateAtomicAmount
	arguments[12] = configuration.MoneroRateTokenUnits
	arguments[13] = quote.Cents
	arguments[14] = quote.UpdatedAt
	arguments[15] = strings.Join(quote.Sources, ",")
	arguments[16] = conversion.Value
	inserted := sqlExec(database, context, `INSERT INTO monero_deposits(tx_id,account_index,address_index,account_id,amount_atomic,block_height,
    confirmations,unlock_time,locked,double_spend_seen,status,rate_atomic_amount,rate_token_units,
    usd_cents,usd_updated_at,usd_sources,token_units)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13,?14,?15,?16,?17)
ON CONFLICT(tx_id,account_index,address_index) DO UPDATE SET
    amount_atomic=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.amount_atomic ELSE excluded.amount_atomic END,
    block_height=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.block_height ELSE excluded.block_height END,
    confirmations=excluded.confirmations,
    unlock_time=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.unlock_time ELSE excluded.unlock_time END,
    locked=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.locked ELSE excluded.locked END,
    double_spend_seen=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.double_spend_seen ELSE excluded.double_spend_seen END,
    status=CASE WHEN monero_deposits.status IN ('credited','compensation_hold','conflict_hold','rollback_hold','compensated','finalized')
        THEN monero_deposits.status ELSE excluded.status END,
    updated_at=CURRENT_TIMESTAMP
`, arguments[:17:17])
	result.Error = inserted.Error
	if result.Error != nil {
		return result
	}
	return moneroDepositStoreDeposit(database, context, transfer.TxID, transfer.SubaddrIndex.Major, transfer.SubaddrIndex.Minor)
}

func moneroDepositStoreCreditDeposit(database *Database, context Context, signer PrivateKey, transactionID string, account int, address int, issuerUnavailable Error) CreditResult {
	var result CreditResult
	started := sqlBegin(database, context, nil)
	result.Error = started.Error
	if result.Error != nil {
		return result
	}
	transaction := started.Value
	defer ignoreCleanupError(transaction.Rollback)
	accountID := ""
	status := ""
	receiptID := ""
	var units int64 = 0
	var arguments [3]any
	arguments[0] = transactionID
	arguments[1] = account
	arguments[2] = address
	row := sqlQueryRowTx(transaction, context, "SELECT account_id,status,token_units,receipt_id FROM monero_deposits WHERE tx_id=?1 AND account_index=?2 AND address_index=?3", arguments[:3:3])
	var destinations [4]any
	destinations[0] = &accountID
	destinations[1] = &status
	destinations[2] = &units
	destinations[3] = &receiptID
	result.Error = sqlScanRow(row, destinations[:4:4])
	if result.Error != nil {
		return result
	}
	if receiptID != "" {
		receipt := tokenLedgerByIDTx(transaction, context, receiptID)
		result.Error = receipt.Error
		if result.Error != nil {
			return result
		}
		if !receipt.Found {
			result.Error = errorsNew("monero deposit receipt missing")
			return result
		}
		result.Value = receipt.Value
		result.Error = sqlCommit(transaction)
		return result
	}
	if status != "confirmed" || units <= 0 {
		result.Error = errorsNew("monero deposit is not creditable")
		return result
	}
	paymentID := fmt.Sprintf("%s:%d:%d", transactionID, int(account), int(address))
	var event TokenEventInput
	event.AccountID = accountID
	event.EventType = "credit"
	event.AmountDelta = units
	event.SourceType = "monero_account"
	event.SourceRef = paymentID
	credited := tokenLedgerCreditPaymentTx(transaction, context, signer, "monero_account", paymentID, event, issuerUnavailable)
	result.Error = credited.Error
	if result.Error != nil {
		return result
	}
	var values [4]any
	values[0] = transactionID
	values[1] = account
	values[2] = address
	values[3] = credited.Value.ReceiptID
	updated := sqlExecTx(transaction, context, "UPDATE monero_deposits SET status='credited',receipt_id=?4,confirmed_at=CASE WHEN confirmed_at='' THEN CURRENT_TIMESTAMP ELSE confirmed_at END,credited_at=CASE WHEN credited_at='' THEN CURRENT_TIMESTAMP ELSE credited_at END,updated_at=CURRENT_TIMESTAMP WHERE tx_id=?1 AND account_index=?2 AND address_index=?3 AND receipt_id=''", values[:4:4])
	result.Error = updated.Error
	if result.Error != nil {
		return result
	}
	if accountStateAffected(updated.Value) != 1 {
		result.Error = errorsNew("monero deposit settlement race")
		return result
	}
	result.Value = credited.Value
	result.Created = credited.Created
	result.Error = sqlCommit(transaction)
	return result
}

func moneroDepositStoreCompensationHold(database *Database, context Context, transactionID string, account int, address int) UpdateResult {
	var result UpdateResult
	var arguments [3]any
	arguments[0] = transactionID
	arguments[1] = account
	arguments[2] = address
	updated := sqlExec(database, context, "UPDATE monero_deposits SET status='compensation_hold',updated_at=CURRENT_TIMESTAMP WHERE tx_id=?1 AND account_index=?2 AND address_index=?3 AND status IN ('credited','compensation_hold','conflict_hold')", arguments[:3:3])
	result.Error = updated.Error
	if result.Error == nil {
		result.Value = accountStateAffected(updated.Value)
	}
	return result
}

func moneroDepositStoreConflictHold(database *Database, context Context, transactionID string, account int, address int) UpdateResult {
	var result UpdateResult
	var arguments [3]any
	arguments[0] = transactionID
	arguments[1] = account
	arguments[2] = address
	updated := sqlExec(database, context, "UPDATE monero_deposits SET status='conflict_hold',updated_at=CURRENT_TIMESTAMP WHERE tx_id=?1 AND account_index=?2 AND address_index=?3 AND status IN ('credited','compensation_hold','conflict_hold')", arguments[:3:3])
	result.Error = updated.Error
	if result.Error == nil {
		result.Value = accountStateAffected(updated.Value)
	}
	return result
}

func moneroDepositStoreFinalizeDeposit(database *Database, context Context, transactionID string, account int, address int) UpdateResult {
	var result UpdateResult
	var arguments [3]any
	arguments[0] = transactionID
	arguments[1] = account
	arguments[2] = address
	updated := sqlExec(database, context, "UPDATE monero_deposits SET status='finalized',updated_at=CURRENT_TIMESTAMP WHERE tx_id=?1 AND account_index=?2 AND address_index=?3 AND status IN ('credited','compensation_hold','conflict_hold')", arguments[:3:3])
	result.Error = updated.Error
	if result.Error == nil {
		result.Value = accountStateAffected(updated.Value)
	}
	return result
}

func moneroDepositStoreCompensateDeposit(database *Database, context Context, signer PrivateKey, transactionID string, account int, address int, issuerUnavailable Error) SpendResult {
	var result SpendResult
	started := sqlBegin(database, context, nil)
	result.Error = started.Error
	if result.Error != nil {
		return result
	}
	transaction := started.Value
	defer ignoreCleanupError(transaction.Rollback)
	accountID := ""
	status := ""
	var units int64 = 0
	var arguments [3]any
	arguments[0] = transactionID
	arguments[1] = account
	arguments[2] = address
	row := sqlQueryRowTx(transaction, context, "SELECT account_id,status,token_units FROM monero_deposits WHERE tx_id=?1 AND account_index=?2 AND address_index=?3", arguments[:3:3])
	var destinations [3]any
	destinations[0] = &accountID
	destinations[1] = &status
	destinations[2] = &units
	result.Error = sqlScanRow(row, destinations[:3:3])
	if result.Error != nil {
		return result
	}
	if status == "compensated" {
		result.Error = sqlCommit(transaction)
		return result
	}
	if status != "compensation_hold" || units <= 0 {
		result.Error = errorsNew("monero deposit is not compensable")
		return result
	}
	key := fmt.Sprintf("monero_reorg:%s:%d:%d", transactionID, int(account), int(address))
	var event TokenEventInput
	event.AccountID = accountID
	event.EventType = "debit"
	event.AmountDelta = 0 - units
	event.SourceType = "monero_reorg"
	event.SourceRef = key
	spent := tokenLedgerSpendTx(transaction, context, signer, event, key, issuerUnavailable)
	result.Error = spent.Error
	if result.Error != nil {
		return result
	}
	var values [3]any
	values[0] = transactionID
	values[1] = account
	values[2] = address
	updated := sqlExecTx(transaction, context, "UPDATE monero_deposits SET status='compensated',updated_at=CURRENT_TIMESTAMP WHERE tx_id=?1 AND account_index=?2 AND address_index=?3 AND status='compensation_hold'", values[:3:3])
	result.Error = updated.Error
	if result.Error != nil {
		return result
	}
	if accountStateAffected(updated.Value) != 1 {
		result.Error = errorsNew("monero deposit compensation race")
		return result
	}
	result.Value = spent.Value
	result.Balance = spent.Balance
	result.Created = spent.Created
	result.Error = sqlCommit(transaction)
	return result
}

func moneroDepositStoreDeposits(database *Database, context Context, accountID string, limit int) DepositsResult {
	var result DepositsResult
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var arguments [2]any
	arguments[0] = accountID
	arguments[1] = limit
	query := sqlQuery(database, context, `SELECT tx_id,account_id,amount_atomic,token_units,block_height,confirmations,status,first_seen_at,
    confirmed_at,credited_at,receipt_id,account_index,address_index,unlock_time,locked,double_spend_seen,
    rate_atomic_amount,rate_token_units,usd_cents,usd_updated_at,usd_sources
FROM monero_deposits WHERE account_id=?1 ORDER BY first_seen_at DESC LIMIT ?2
`, arguments[:2:2])
	result.Error = query.Error
	if result.Error != nil {
		return result
	}
	values := make([]MoneroDeposit, 0)
	for sqlNext(query.Value) {
		var item MoneroDeposit
		destinations := moneroDepositStoreDepositDestinations(&item)
		result.Error = sqlScanRows(query.Value, destinations[:21:21])
		if result.Error != nil {
			sqlCloseRows(query.Value)
			return result
		}
		values = append(values, item)
	}
	result.Error = sqlCloseRows(query.Value)
	if result.Error != nil {
		return result
	}
	result.Error = sqlRowsError(query.Value)
	if result.Error != nil {
		return result
	}
	for index := int64(0); index < int64(len(values)); index++ {
		result.Error = moneroDepositStoreAttachReceipt(database, context, &(values[index]))
		if result.Error != nil {
			return result
		}
	}
	result.Value = values
	return result
}
