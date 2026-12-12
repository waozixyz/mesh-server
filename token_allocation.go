package main

type tokenAllocationBalanceResult struct {
	Value int64
	Error Error
}

type tokenAllocationBalancesResult struct {
	Balance   int64
	Shared    int64
	Scoped    int64
	Spendable int64
	Error     Error
}

var AuthorizeOffsetSQL = `WITH old_rewards AS (
    SELECT MAX(CASE WHEN source_type='referral_commission' THEN ledger_seq END) AS last_credit,
           COALESCE(SUM(amount_delta),0) AS outstanding
    FROM token_ledger WHERE account_id=?1 AND source_ref=?2
        AND source_type IN ('referral_commission','referral_reversal')
), own_lots AS (
    SELECT COALESCE(SUM(MAX(remaining,0)),0) AS units
    FROM token_allocations WHERE account_id=?1 AND source_receipt_id=?2
        AND source_type='referral_commission'
), old_reserved AS (
    SELECT COALESCE(SUM(remaining),0) AS units FROM token_referral_offsets
    WHERE account_id=?1 AND source_receipt_id=?2
), new_reserved AS (
    SELECT COALESCE(SUM(remaining),0) AS units FROM token_referral_offsets
    WHERE credit_receipt_id=?3
)
SELECT MAX(0,MIN(?4,a.remaining-new_reserved.units,
                 old_rewards.outstanding-own_lots.units-old_reserved.units))
FROM token_allocations a
JOIN token_ledger new_paid ON new_paid.receipt_id=a.source_receipt_id
JOIN token_ledger old_paid ON old_paid.receipt_id=?2
JOIN old_rewards JOIN own_lots JOIN old_reserved JOIN new_reserved
WHERE a.receipt_id=?3 AND a.account_id=?1 AND a.source_type='referral_commission'
    AND a.source_receipt_id<>?2 AND a.ledger_seq>old_rewards.last_credit
    AND ((new_paid.source_type='google_play' AND old_paid.source_type='google_play' AND new_paid.app_id=old_paid.app_id)
         OR (new_paid.source_type IN ('monero','monero_account') AND old_paid.source_type IN ('monero','monero_account')))
`

func tokenAllocationPositive(value int64) int64 {
	if value > 0 {
		return value
	}
	return 0
}

func tokenAllocationReadBalances(row *Row) tokenAllocationBalancesResult {
	var result tokenAllocationBalancesResult
	destinations := []any{&result.Balance, &result.Scoped, &result.Shared, &result.Spendable}
	result.Error = sqlScanRow(row, destinations)
	return result
}

func tokenAllocationBalancesTx(transaction *SQLTransaction, context Context, accountID string, assetID string, appID string, excludedID string) tokenAllocationBalancesResult {
	arguments := [4]any{accountID, assetID, appID, excludedID}
	return tokenAllocationReadBalances(sqlQueryRowTx(transaction, context, `WITH total AS (
    SELECT COALESCE(SUM(amount_delta),0) AS units FROM token_ledger
    WHERE account_id=?1 AND asset_id=?2 AND receipt_id<>?4
), pools AS (
    SELECT COALESCE(SUM(CASE WHEN app_id<>'' THEN remaining ELSE 0 END),0) AS scoped,
           COALESCE(SUM(CASE WHEN app_id<>'' AND app_id=?3 THEN remaining ELSE 0 END),0) AS matching
    FROM token_allocations WHERE account_id=?1 AND asset_id=?2
)
SELECT total.units,pools.scoped,total.units-pools.scoped,
       MAX(total.units-pools.scoped,0)+MAX(pools.matching,0)
FROM total,pools
`, arguments[:4:4]))
}

func tokenAllocationConsumeTx(transaction *SQLTransaction, context Context, receipt TokenReceipt, appID string, sourceID string, sourceType string, amount int64) Error {
	if amount == 0 {
		return nil
	}
	arguments := []any{receipt.AccountID, receipt.AssetID, appID, sourceID, sourceType}
	queried := sqlQueryTx(transaction, context, "SELECT receipt_id,remaining FROM token_allocations WHERE account_id=?1 AND asset_id=?2 AND app_id=?3 AND remaining>0 AND (?4='' OR source_receipt_id=?4) AND (?5='' OR source_type=?5) ORDER BY ledger_seq", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	remaining := amount
	for sqlNext(rows) {
		id := ""
		var available int64 = 0
		destinations := []any{&id, &available}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		taken := available
		if taken > remaining {
			taken = remaining
		}
		values := [3]any{id, taken, receipt.ReceiptID}
		written := sqlExecTx(transaction, context, "UPDATE token_allocations SET remaining=remaining-?2 WHERE receipt_id=?1 AND remaining>=?2", values[:2:2])
		if written.Error != nil {
			return written.Error
		}
		recorded := sqlExecTx(transaction, context, "INSERT INTO token_allocation_debits(credit_receipt_id,units,debit_receipt_id) VALUES(?1,?2,?3)", values[:3:3])
		if recorded.Error != nil {
			return recorded.Error
		}
		remaining -= taken
		if remaining == 0 {
			break
		}
	}
	err := sqlRowsError(rows)
	sqlCloseRows(rows)
	if err != nil {
		return err
	}
	if remaining > 0 {
		if appID != "" || sourceID != "" {
			return errorsNew("allocation source balance unavailable")
		}
		legacy := []any{receipt.ReceiptID, "", remaining}
		return sqlExecTx(transaction, context, "INSERT INTO token_allocation_debits(debit_receipt_id,credit_receipt_id,units) VALUES(?1,?2,?3)", legacy).
			Error
	}
	return nil
}

func tokenAllocationConsumeOffsetsTx(transaction *SQLTransaction, context Context, receipt TokenReceipt, amount int64) Error {
	if amount == 0 {
		return nil
	}
	arguments := []any{receipt.AccountID, receipt.SourceRef}
	queried := sqlQueryTx(transaction, context, "SELECT o.credit_receipt_id,MIN(o.remaining,a.remaining) FROM token_referral_offsets o JOIN token_allocations a ON a.receipt_id=o.credit_receipt_id WHERE o.account_id=?1 AND o.source_receipt_id=?2 AND o.remaining>0 AND a.remaining>0 ORDER BY a.ledger_seq", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	remaining := amount
	for sqlNext(rows) {
		creditID := ""
		var available int64 = 0
		destinations := []any{&creditID, &available}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		taken := available
		if taken > remaining {
			taken = remaining
		}
		values := [4]any{creditID, taken, receipt.SourceRef, receipt.AccountID}
		updated := sqlExecTx(transaction, context, "UPDATE token_allocations SET remaining=remaining-?2 WHERE receipt_id=?1 AND remaining>=?2", values[:2:2])
		if updated.Error != nil {
			return updated.Error
		}
		authorized := sqlExecTx(transaction, context, "UPDATE token_referral_offsets SET remaining=remaining-?2 WHERE credit_receipt_id=?1 AND source_receipt_id=?3 AND account_id=?4 AND remaining>=?2", values[:4:4])
		if authorized.Error != nil {
			return authorized.Error
		}
		audit := []any{receipt.ReceiptID, creditID, taken}
		recorded := sqlExecTx(transaction, context, "INSERT INTO token_allocation_debits(debit_receipt_id,credit_receipt_id,units) VALUES(?1,?2,?3)", audit)
		if recorded.Error != nil {
			return recorded.Error
		}
		remaining -= taken
		if remaining == 0 {
			break
		}
	}
	err := sqlRowsError(rows)
	if err != nil {
		return err
	}
	if remaining != 0 {
		return errorsNew("authorized referral offset unavailable")
	}
	return nil
}

func tokenAllocationCreditTx(transaction *SQLTransaction, context Context, receipt TokenReceipt) Error {
	title := ""
	origin := receipt.ReceiptID
	switch receipt.SourceType {
	case "google_play":
		binding := [4]any{receipt.SourceRef, receipt.AccountID, receipt.AppID, receipt.AmountDelta}
		destinations := [1]any{&title}
		err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT app_id FROM token_google_origins WHERE payment_id=?1 AND account_id=?2 AND app_id=?3 AND amount=?4", binding[:4:4]),
			destinations[:1:1])
		if err != nil {
			return errorsNew("verified Google title binding required")
		}
	case "referral_commission":
		origin = receipt.SourceRef
		provider := ""
		paymentID := ""
		appID := ""
		accountID := ""
		arguments := [1]any{origin}
		destinations := [4]any{&provider, &paymentID, &appID, &accountID}
		err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT l.source_type,l.source_ref,l.app_id,l.account_id FROM token_ledger l JOIN token_processed_payments p ON p.receipt_id=l.receipt_id AND p.provider=l.source_type AND p.provider_payment_id=l.source_ref AND p.account_id=l.account_id AND p.asset_id=l.asset_id AND p.amount=l.amount_delta WHERE l.receipt_id=?1 AND l.event_type='credit' AND l.amount_delta>0 AND l.source_type IN ('google_play','monero','monero_account')", arguments[:1:1]),
			destinations[:4:4])
		if err != nil || appID != receipt.AppID {
			return errorsNew("verified referral purchase required")
		}
		if provider == "google_play" {
			binding := [3]any{paymentID, accountID, appID}
			titleDestination := [1]any{&title}
			err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT app_id FROM token_google_origins WHERE payment_id=?1 AND account_id=?2 AND app_id=?3", binding[:3:3]),
				titleDestination[:1:1])
			if err != nil {
				return errorsNew("verified Google referral title required")
			}
		}
	case "rescale":
		arguments := [2]any{receipt.AccountID, receipt.AssetID}
		var count int64 = 0
		destinations := [1]any{&count}
		err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM token_allocations WHERE account_id=?1 AND asset_id=?2 AND app_id<>'' AND remaining<>0", arguments[:2:2]),
			destinations[:1:1])
		if err != nil {
			return err
		}
		if count != 0 {
			return errorsNew("restricted allocations require source-preserving rescale")
		}
	}
	arguments := []any{receipt.ReceiptID, receipt.AccountID, receipt.AssetID, title, origin, receipt.SourceType, receipt.AmountDelta, receipt.AmountDelta, receipt.LedgerSeq, receipt.SourceRef}
	return sqlExecTx(transaction, context, "INSERT INTO token_allocations(receipt_id,account_id,asset_id,app_id,source_receipt_id,source_type,issued,remaining,ledger_seq,provider_payment_id) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10)", arguments).
		Error
}

func tokenAllocationRefundTx(transaction *SQLTransaction, context Context, receipt TokenReceipt, amount int64) Error {
	originalID := ""
	originalApp := ""
	var issued int64 = 0
	arguments := [4]any{receipt.AccountID, receipt.AssetID, receipt.SourceRef, receipt.SourceType}
	destinations := [3]any{&originalID, &originalApp, &issued}
	err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT l.receipt_id,l.app_id,l.amount_delta FROM token_ledger l JOIN token_processed_payments p ON p.receipt_id=l.receipt_id AND p.provider=l.source_type AND p.provider_payment_id=l.source_ref AND p.account_id=l.account_id AND p.amount=l.amount_delta AND p.asset_id=l.asset_id WHERE l.account_id=?1 AND l.asset_id=?2 AND l.source_type=?4 AND l.source_ref=?3 AND l.event_type='credit'", arguments[:4:4]),
		destinations[:3:3])
	if err != nil || originalApp != receipt.AppID {
		return errorsNew("refund purchase source mismatch")
	}
	totals := [2]any{originalID, receipt.ReceiptID}
	var refunded int64 = 0
	refundDestination := [1]any{&refunded}
	err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COALESCE(-SUM(d.amount_delta),0) FROM token_ledger d JOIN token_ledger p ON p.receipt_id=?1 WHERE d.account_id=p.account_id AND d.asset_id=p.asset_id AND d.source_type=p.source_type AND d.source_ref=p.source_ref AND d.event_type='debit' AND d.receipt_id<>?2", totals[:2:2]),
		refundDestination[:1:1])
	if err != nil {
		return err
	}
	if refunded > issued || amount > issued-refunded {
		return errorsNew("refund exceeds original purchase")
	}
	values := [3]any{originalID, amount, receipt.ReceiptID}
	written := sqlExecTx(transaction, context, "UPDATE token_allocations SET remaining=remaining-?2 WHERE receipt_id=?1", values[:2:2])
	if written.Error != nil {
		return written.Error
	}
	affected := sqlRowsAffected(written.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value == 0 {
		values[0] = ""
	}
	return sqlExecTx(transaction, context, "INSERT INTO token_allocation_debits(credit_receipt_id,units,debit_receipt_id) VALUES(?1,?2,?3)", values[:3:3]).
		Error
}

func tokenAllocationRecord(transaction *SQLTransaction, context Context, receipt TokenReceipt) Error {
	arguments := [8]any{receipt.ReceiptID, receipt.EventHash, receipt.AccountID, receipt.AssetID, receipt.AppID, receipt.SourceType, receipt.SourceRef, receipt.AmountDelta}
	var sequence int64 = 0
	destinations := [1]any{&sequence}
	err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT ledger_seq FROM token_ledger WHERE receipt_id=?1 AND event_hash=?2 AND account_id=?3 AND asset_id=?4 AND app_id=?5 AND source_type=?6 AND source_ref=?7 AND amount_delta=?8", arguments[:8:8]),
		destinations[:1:1])
	if err != nil {
		return errorsNew("signed allocation receipt mismatch")
	}
	if sequence != receipt.LedgerSeq {
		return errorsNew("signed allocation sequence mismatch")
	}
	var cutoff int64 = 0
	boundary := [1]any{&cutoff}
	err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT historical_ledger_seq FROM token_allocation_migration WHERE version=1", nil),
		boundary[:1:1])
	if err != nil || sequence <= cutoff {
		return err
	}
	marker := sqlExecTx(transaction, context, "INSERT OR IGNORE INTO token_allocation_receipts(receipt_id) VALUES(?1)", arguments[:1:1])
	if marker.Error != nil {
		return marker.Error
	}
	affected := sqlRowsAffected(marker.Value)
	if affected.Error != nil || affected.Value == 0 {
		return affected.Error
	}
	if receipt.AmountDelta > 0 {
		return tokenAllocationCreditTx(transaction, context, receipt)
	}
	if receipt.AmountDelta == -9223372036854775808 {
		return errorsNew("insufficient balance")
	}
	var amount = 0 - receipt.AmountDelta
	if receipt.SourceType == "google_play" || receipt.SourceType == "telegram_stars" {
		return tokenAllocationRefundTx(transaction, context, receipt, amount)
	}
	if receipt.SourceType == "referral_reversal" {
		eligible := tokenAllocationAvailableBeforeTx(transaction, context, receipt.AccountID, receipt.AppID, receipt.SourceType, receipt.SourceRef, receipt.ReceiptID)
		if eligible.Error != nil {
			return eligible.Error
		}
		if amount > eligible.Value {
			return errorsNew("insufficient source balance")
		}
		own := tokenAllocationAvailableOwnBeforeTx(transaction, context, receipt.AccountID, receipt.AppID, receipt.SourceType, receipt.SourceRef, receipt.ReceiptID)
		if own.Error != nil {
			return own.Error
		}
		taken := own.Value
		if taken > amount {
			taken = amount
		}
		source := [2]any{receipt.AccountID, receipt.SourceRef}
		title := ""
		titleDestination := [1]any{&title}
		err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT app_id FROM token_allocations WHERE account_id=?1 AND source_receipt_id=?2 AND source_type='referral_commission' LIMIT 1", source[:2:2]),
			titleDestination[:1:1])
		if errorsIs(err, sqlNoRows()) {
			err = tokenAllocationConsumeTx(transaction, context, receipt, "", "", "", taken)
		} else if err == nil {
			err = tokenAllocationConsumeTx(transaction, context, receipt, title, receipt.SourceRef, "referral_commission", taken)
		}
		if err != nil {
			return err
		}
		return tokenAllocationConsumeOffsetsTx(transaction, context, receipt, amount-taken)
	}
	matchingApp := ""
	if receipt.SourceType == "spend" || receipt.SourceType == "unlock" {
		matchingApp = receipt.AppID
	}
	balance := tokenAllocationBalancesTx(transaction, context, receipt.AccountID, receipt.AssetID, matchingApp, receipt.ReceiptID)
	if balance.Error != nil {
		return balance.Error
	}
	matching := balance.Spendable - tokenAllocationPositive(balance.Shared)
	if amount > balance.Spendable {
		return errorsNew("insufficient balance")
	}
	taken := matching
	if taken > amount {
		taken = amount
	}
	if taken > 0 {
		err = tokenAllocationConsumeTx(transaction, context, receipt, matchingApp, "", "", taken)
		if err != nil {
			return err
		}
	}
	return tokenAllocationConsumeTx(transaction, context, receipt, "", "", "", amount-taken)
}

func tokenAllocationBindGoogleTx(transaction *SQLTransaction, context Context, paymentID string, accountID string, packageName string, appID string, amount int64) Error {
	if paymentID == "" || accountID == "" || packageName == "" || appID == "" || amount <= 0 {
		return errorsNew("verified Google origin required")
	}
	arguments := []any{paymentID, accountID, packageName, appID, amount}
	written := sqlExecTx(transaction, context, "INSERT OR IGNORE INTO token_google_origins(payment_id,account_id,package_name,app_id,amount) VALUES(?1,?2,?3,?4,?5)", arguments)
	if written.Error != nil {
		return written.Error
	}
	var count int64 = 0
	destinations := [1]any{&count}
	err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM token_google_origins WHERE payment_id=?1 AND account_id=?2 AND package_name=?3 AND app_id=?4 AND amount=?5", arguments[:5:5]),
		destinations[:1:1])
	if err != nil {
		return err
	}
	if count != 1 {
		return errorsNew("Google origin binding collision")
	}
	return nil
}

func tokenAllocationBalances(database *Database, context Context, accountID string, assetID string, appID string) tokenAllocationBalancesResult {
	arguments := [4]any{accountID, assetID, appID, ""}
	return tokenAllocationReadBalances(sqlQueryRow(database, context, `WITH total AS (
    SELECT COALESCE(SUM(amount_delta),0) AS units FROM token_ledger
    WHERE account_id=?1 AND asset_id=?2 AND receipt_id<>?4
), pools AS (
    SELECT COALESCE(SUM(CASE WHEN app_id<>'' THEN remaining ELSE 0 END),0) AS scoped,
           COALESCE(SUM(CASE WHEN app_id<>'' AND app_id=?3 THEN remaining ELSE 0 END),0) AS matching
    FROM token_allocations WHERE account_id=?1 AND asset_id=?2
)
SELECT total.units,pools.scoped,total.units-pools.scoped,
       MAX(total.units-pools.scoped,0)+MAX(pools.matching,0)
FROM total,pools
`, arguments[:4:4]))
}

func tokenAllocationAvailableOwnBeforeTx(transaction *SQLTransaction, context Context, accountID string, appID string, sourceType string, sourceRef string, excludedID string) tokenAllocationBalanceResult {
	var result tokenAllocationBalanceResult
	title := ""
	if sourceType == "spend" || sourceType == "unlock" {
		title = appID
	}
	balance := tokenAllocationBalancesTx(transaction, context, accountID, "waozi:token", title, excludedID)
	result.Error = balance.Error
	result.Value = balance.Spendable
	if result.Error != nil || sourceType != "referral_reversal" {
		return result
	}
	purchaseApp := ""
	purchase := [1]any{sourceRef}
	purchaseDestination := [1]any{&purchaseApp}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT app_id FROM token_ledger WHERE receipt_id=?1 AND asset_id='waozi:token' AND event_type='credit' AND source_type IN ('google_play','monero','monero_account')", purchase[:1:1]),
		purchaseDestination[:1:1])
	if result.Error != nil {
		return result
	}
	if purchaseApp != appID {
		result.Error = errorsNew("referral reversal title mismatch")
		return result
	}
	arguments := [3]any{accountID, sourceRef, excludedID}
	var count int64 = 0
	destinations := [2]any{&count, &result.Value}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COUNT(*),COALESCE(SUM(MAX(remaining,0)),0) FROM token_allocations WHERE account_id=?1 AND source_receipt_id=?2 AND source_type='referral_commission'", arguments[:2:2]),
		destinations[:2:2])
	if result.Error != nil || count > 0 {
		return result
	}
	var outstanding int64 = 0
	historical := [1]any{&outstanding}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COALESCE(SUM(amount_delta),0) FROM token_ledger WHERE account_id=?1 AND source_ref=?2 AND source_type IN ('referral_commission','referral_reversal') AND receipt_id<>?3", arguments[:3:3]),
		historical[:1:1])
	result.Value = tokenAllocationPositive(balance.Shared)
	if result.Value >
		tokenAllocationPositive(outstanding) {
		result.Value = tokenAllocationPositive(outstanding)
	}
	return result
}

func tokenAllocationAvailableBeforeTx(transaction *SQLTransaction, context Context, accountID string, appID string, sourceType string, sourceRef string, excludedID string) tokenAllocationBalanceResult {
	result := tokenAllocationAvailableOwnBeforeTx(transaction, context, accountID, appID, sourceType, sourceRef, excludedID)
	if result.Error != nil || sourceType != "referral_reversal" {
		return result
	}
	arguments := [4]any{accountID, sourceRef, result.Value, excludedID}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT MIN(?3+COALESCE(SUM(MIN(o.remaining,MAX(a.remaining,0))),0),MAX(COALESCE((SELECT SUM(amount_delta) FROM token_ledger WHERE account_id=?1 AND source_ref=?2 AND source_type IN ('referral_commission','referral_reversal') AND receipt_id<>?4),0),0)) FROM token_referral_offsets o JOIN token_allocations a ON a.receipt_id=o.credit_receipt_id WHERE o.account_id=?1 AND o.source_receipt_id=?2", arguments[:4:4]),
		destinations[:1:1])
	return result
}

func tokenAllocationAuthorizeReferralOffsetTx(transaction *SQLTransaction, context Context, accountID string, oldPurchaseID string, newCommissionReceiptID string, amount int64) tokenAllocationBalanceResult {
	var result tokenAllocationBalanceResult
	if amount <= 0 {
		return result
	}
	arguments := [4]any{accountID, oldPurchaseID, newCommissionReceiptID, amount}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT MIN(o.remaining,MAX(a.remaining,0),?4) FROM token_referral_offsets o JOIN token_allocations a ON a.receipt_id=o.credit_receipt_id WHERE o.account_id=?1 AND o.source_receipt_id=?2 AND o.credit_receipt_id=?3", arguments[:4:4]),
		destinations[:1:1])
	if result.Error == nil {
		return result
	}
	if !errorsIs(result.Error,
		sqlNoRows()) {
		return result
	}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, `WITH old_rewards AS (
    SELECT MAX(CASE WHEN source_type='referral_commission' THEN ledger_seq END) AS last_credit,
           COALESCE(SUM(amount_delta),0) AS outstanding
    FROM token_ledger WHERE account_id=?1 AND source_ref=?2
        AND source_type IN ('referral_commission','referral_reversal')
), own_lots AS (
    SELECT COALESCE(SUM(MAX(remaining,0)),0) AS units
    FROM token_allocations WHERE account_id=?1 AND source_receipt_id=?2
        AND source_type='referral_commission'
), old_reserved AS (
    SELECT COALESCE(SUM(remaining),0) AS units FROM token_referral_offsets
    WHERE account_id=?1 AND source_receipt_id=?2
), new_reserved AS (
    SELECT COALESCE(SUM(remaining),0) AS units FROM token_referral_offsets
    WHERE credit_receipt_id=?3
)
SELECT MAX(0,MIN(?4,a.remaining-new_reserved.units,
                 old_rewards.outstanding-own_lots.units-old_reserved.units))
FROM token_allocations a
JOIN token_ledger new_paid ON new_paid.receipt_id=a.source_receipt_id
JOIN token_ledger old_paid ON old_paid.receipt_id=?2
JOIN old_rewards JOIN own_lots JOIN old_reserved JOIN new_reserved
WHERE a.receipt_id=?3 AND a.account_id=?1 AND a.source_type='referral_commission'
    AND a.source_receipt_id<>?2 AND a.ledger_seq>old_rewards.last_credit
    AND ((new_paid.source_type='google_play' AND old_paid.source_type='google_play' AND new_paid.app_id=old_paid.app_id)
         OR (new_paid.source_type IN ('monero','monero_account') AND old_paid.source_type IN ('monero','monero_account')))
`, arguments[:4:4]),
		destinations[:1:1])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
		result.Value = 0
	}
	if result.Error != nil || result.Value == 0 {
		return result
	}
	values := []any{accountID, oldPurchaseID, newCommissionReceiptID, result.Value}
	result.Error = sqlExecTx(transaction, context, "INSERT INTO token_referral_offsets(account_id,source_receipt_id,credit_receipt_id,units,remaining) VALUES(?1,?2,?3,?4,?4)", values).
		Error
	return result
}

func tokenAllocationAvailableTx(transaction *SQLTransaction, context Context, accountID string, appID string, sourceType string, sourceRef string) tokenAllocationBalanceResult {
	return tokenAllocationAvailableBeforeTx(transaction, context, accountID, appID, sourceType, sourceRef, "")
}

func tokenAllocationRecordTx(transaction *SQLTransaction, context Context, receipt TokenReceipt) Error {
	err := tokenAllocationRecord(transaction, context, receipt)
	if err == nil {
		balance := tokenAllocationBalancesTx(transaction, context, receipt.AccountID, receipt.AssetID, receipt.AppID, "")
		err = balance.Error
	}
	if err != nil {
		sqlRollback(transaction)
	}
	return err
}

func tokenAllocationSchemaSQL() string {
	return `CREATE TABLE IF NOT EXISTS token_allocation_migration (
    version INTEGER PRIMARY KEY CHECK(version=1),
    historical_ledger_seq INTEGER NOT NULL
);
INSERT OR IGNORE INTO token_allocation_migration(version,historical_ledger_seq)
SELECT 1,COALESCE(MAX(ledger_seq),0) FROM token_ledger;
CREATE TABLE IF NOT EXISTS token_google_origins (
    payment_id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    package_name TEXT NOT NULL CHECK(package_name<>''),
    app_id TEXT NOT NULL CHECK(app_id<>''),
    amount INTEGER NOT NULL CHECK(amount>0)
);
CREATE TABLE IF NOT EXISTS token_allocation_receipts (
    receipt_id TEXT PRIMARY KEY REFERENCES token_ledger(receipt_id)
);
CREATE TABLE IF NOT EXISTS token_allocations (
    receipt_id TEXT PRIMARY KEY REFERENCES token_ledger(receipt_id),
    account_id TEXT NOT NULL,
    asset_id TEXT NOT NULL,
    app_id TEXT NOT NULL,
    source_receipt_id TEXT NOT NULL REFERENCES token_ledger(receipt_id),
    source_type TEXT NOT NULL,
    provider_payment_id TEXT NOT NULL,
    issued INTEGER NOT NULL CHECK(issued>0),
    remaining INTEGER NOT NULL CHECK(remaining<=issued),
    ledger_seq INTEGER NOT NULL UNIQUE
);
CREATE INDEX IF NOT EXISTS token_allocation_pool ON token_allocations(account_id,asset_id,app_id,ledger_seq);
CREATE INDEX IF NOT EXISTS token_allocation_source ON token_allocations(account_id,source_receipt_id,source_type);
CREATE UNIQUE INDEX IF NOT EXISTS token_allocation_google_payment ON token_allocations(provider_payment_id) WHERE source_type='google_play';
CREATE TABLE IF NOT EXISTS token_allocation_debits (
    debit_receipt_id TEXT NOT NULL REFERENCES token_ledger(receipt_id),
    credit_receipt_id TEXT NOT NULL,
    units INTEGER NOT NULL CHECK(units>0),
    PRIMARY KEY(debit_receipt_id,credit_receipt_id)
);
CREATE TABLE IF NOT EXISTS token_referral_offsets (
    account_id TEXT NOT NULL,
    source_receipt_id TEXT NOT NULL REFERENCES token_ledger(receipt_id),
    credit_receipt_id TEXT NOT NULL REFERENCES token_allocations(receipt_id),
    units INTEGER NOT NULL CHECK(units>0),
    remaining INTEGER NOT NULL CHECK(remaining>=0 AND remaining<=units),
    PRIMARY KEY(account_id,source_receipt_id,credit_receipt_id)
);
`
}
