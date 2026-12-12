package main

import (
	"log/slog"
	"strings"
)

type IDsResult struct {
	Value []string
	Error Error
}

type OffsetDebt struct {
	Sequence int64
	Purchase string
	App      string
	Amount   int64
}

type GoogleOrigin struct {
	Payment string
	Product string
	Receipt string
	Order   string
	Account string
	Package string
	App     string
	Amount  int64
}

func referralSettlementListIDs(database *Database, context Context, query string) IDsResult {
	var result IDsResult
	queried := sqlQuery(database, context, query, nil)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	for sqlNext(rows) {
		value := ""
		destinations := []any{&value}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		result.Value = append(result.Value, value)
	}
	result.Error = sqlRowsError(rows)
	return result
}

func referralSettlementBackfill(database *Database, context Context) Error {
	begun := sqlBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	locked := sqlExecTx(transaction, context, "UPDATE referral_state SET backfill_seq=backfill_seq WHERE id=1", nil)
	if locked.Error != nil {
		return locked.Error
	}
	value_1 := "INSERT OR IGNORE INTO referral_outbox(receipt_id,ledger_seq) SELECT receipt_id,ledger_seq FROM token_ledger WHERE ledger_seq>(SELECT backfill_seq FROM referral_state WHERE id=1) AND ledger_seq<=(SELECT backfill_seq+1000 FROM referral_state WHERE id=1) AND source_type IN ('monero','monero_account','google_play','monero_reorg')"
	written := sqlExecTx(transaction, context, value_1, nil)
	if written.Error != nil {
		return written.Error
	}
	value_3 := "UPDATE referral_state SET backfill_seq=MIN(backfill_seq+1000,COALESCE((SELECT MAX(ledger_seq) FROM token_ledger),0)) WHERE id=1"
	updated := sqlExecTx(transaction, context, value_3, nil)
	if updated.Error != nil {
		return updated.Error
	}
	return sqlCommit(transaction)
}

func referralSettlementSettlePurchaseTx(transaction *SQLTransaction, context Context, signer PrivateKey, purchaseID string) Error {
	purchase := tokenLedgerByIDTx(transaction, context, purchaseID)
	if purchase.Error != nil {
		return purchase.Error
	}
	if !purchase.Found || purchase.Value.EventType != "credit" || purchase.Value.AmountDelta <= 0 {
		return nil
	}
	paid := purchase.Value
	if paid.SourceType != "monero" && paid.SourceType != "monero_account" && paid.SourceType != "google_play" {
		return nil
	}
	var trusted int64 = 0
	proof := [5]any{paid.SourceType, paid.SourceRef, paid.ReceiptID, paid.AccountID, paid.AmountDelta}
	proofDestinations := [1]any{&trusted}
	err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM token_processed_payments WHERE provider=?1 AND provider_payment_id=?2 AND receipt_id=?3 AND account_id=?4 AND amount=?5 AND asset_id='waozi:token'", proof[:5:5]),
		proofDestinations[:1:1])
	if err != nil || trusted != 1 {
		return err
	}
	if paid.SourceType == "google_play" {
		var tables int64 = 0
		tableDestinations := [1]any{&tables}
		value_5 := "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='google_play_purchase_proofs'"
		err = sqlScanRow(sqlQueryRowTx(transaction, context, value_5, nil),
			tableDestinations[:1:1])
		if err != nil || tables == 0 {
			return err
		}
		var eligible int64 = 0
		destinations := [1]any{&eligible}
		args := []any{paid.ReceiptID}
		err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM google_play_purchase_proofs p JOIN google_play_purchase_lifecycle g ON g.purchase_token=p.purchase_token WHERE g.receipt_id=?1 AND p.payment_kind='paid'", args),
			destinations[:1:1])
		if err != nil || eligible != 1 {
			return err
		}
	}
	referrer := ""
	var welcomeSeq int64 = 0
	accountArgs := [1]any{paid.AccountID}
	claimDestinations := [2]any{&referrer, &welcomeSeq}
	err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT referrer_id,welcome_seq FROM referral_claims WHERE account_id=?1", accountArgs[:1:1]),
		claimDestinations[:2:2])
	if errorsIs(err, sqlNoRows()) {
		return nil
	}
	if err != nil || paid.LedgerSeq <= welcomeSeq {
		return err
	}
	net := paid.AmountDelta
	var reversals int64 = 0
	reversalArgs := [3]any{paid.AccountID, paid.SourceType, paid.SourceRef}
	reversalDestinations := [1]any{&reversals}
	err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COALESCE(SUM(-amount_delta),0) FROM token_ledger WHERE account_id=?1 AND source_type=?2 AND source_ref=?3 AND event_type='debit'", reversalArgs[:3:3]),
		reversalDestinations[:1:1])
	if err != nil {
		return err
	}
	if reversals >= net {
		net = 0
	} else {
		net -= reversals
	}
	if paid.SourceType == "monero_account" {
		status := ""
		statusArgs := [1]any{purchaseID}
		statusDestinations := [1]any{&status}
		err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT status FROM monero_deposits WHERE receipt_id=?1", statusArgs[:1:1]),
			statusDestinations[:1:1])
		if err != nil && !errorsIs(err, sqlNoRows()) {
			return err
		}
		if status == "compensation_hold" || status == "compensated" {
			net = 0
		}
		if status == "conflict_hold" {
			return nil
		}
	}
	if paid.SourceType == "monero" {
		status := ""
		statusArgs := [1]any{purchaseID}
		statusDestinations := [1]any{&status}
		err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT state FROM referral_monero_invoices WHERE receipt_id=?1", statusArgs[:1:1]),
			statusDestinations[:1:1])
		if err != nil && !errorsIs(err, sqlNoRows()) {
			return err
		}
		if status == "invalid" || status == "compensated" {
			net = 0
		}
		if status == "conflict" {
			return nil
		}
	}
	target := net / 20
	createArgs := []any{purchaseID, referrer, paid.AppID, paid.AmountDelta}
	created := sqlExecTx(transaction, context, "INSERT OR IGNORE INTO referral_commissions(purchase_receipt_id,referrer_id,app_id,paid_units) VALUES(?1,?2,?3,?4)", createArgs)
	if created.Error != nil {
		return created.Error
	}
	var issued int64 = 0
	var reversed int64 = 0
	args := [1]any{purchaseID}
	destinations := [2]any{&issued, &reversed}
	err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT issued_units,reversed_units FROM referral_commissions WHERE purchase_receipt_id=?1", args[:1:1]),
		destinations[:2:2])
	if err != nil {
		return err
	}
	difference := target - (issued - reversed)
	var event TokenEventInput
	event.AccountID = referrer
	event.AppID = paid.AppID
	event.SourceRef = purchaseID
	unavailable := errorsNew("referral issuer unavailable")
	if difference > 0 {
		event.EventType = "credit"
		event.AmountDelta = difference
		event.SourceType = "referral_commission"
		credited := tokenLedgerInsert(transaction, context, signer, event, unavailable)
		if credited.Error != nil {
			return credited.Error
		}
		offsetError := referralSettlementOffsetNewEarningsTx(transaction, context, signer, credited.Value, paid)
		if offsetError != nil {
			return offsetError
		}
		issued += difference
	} else if difference < 0 {
		balance := tokenLedgerAvailableTx(transaction, context, referrer, paid.AppID, "referral_reversal", purchaseID)
		if balance.Error != nil {
			return balance.Error
		}
		var amount = 0 - difference
		if amount > balance.Value {
			amount = balance.Value
		}
		if amount > 0 {
			event.EventType = "debit"
			event.AmountDelta = 0 - amount
			event.SourceType = "referral_reversal"
			debited := tokenLedgerInsert(transaction, context, signer, event, unavailable)
			if debited.Error != nil {
				return debited.Error
			}
			reversed += amount
		}
	}
	values := []any{purchaseID, target, issued, reversed}
	return sqlExecTx(transaction, context, "UPDATE referral_commissions SET target_units=?2,issued_units=?3,reversed_units=?4,updated_at=CURRENT_TIMESTAMP WHERE purchase_receipt_id=?1", values).
		Error
}

func referralSettlementProcess(database *Database, context Context, signer PrivateKey, id string, outbox bool) Error {
	begun := sqlBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	locked := sqlExecTx(transaction, context, "UPDATE referral_state SET backfill_seq=backfill_seq WHERE id=1", nil)
	if locked.Error != nil {
		return locked.Error
	}
	purchaseID := id
	if outbox {
		event := tokenLedgerByIDTx(transaction, context, id)
		if event.Error != nil {
			return event.Error
		}
		if !event.Found {
			return errorsNew("referral outbox receipt missing")
		}
		source := event.Value.SourceType
		reference := event.Value.SourceRef
		if source == "monero_reorg" {
			source = "monero_account"
			reference = strings.TrimPrefix(reference, "monero_reorg:")
		}
		lookup := [2]any{source, reference}
		destinations := [1]any{&purchaseID}
		err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT receipt_id FROM token_processed_payments WHERE provider=?1 AND provider_payment_id=?2", lookup[:2:2]),
			destinations[:1:1])
		if err != nil && !errorsIs(err, sqlNoRows()) {
			return err
		}
		if errorsIs(err, sqlNoRows()) {
			purchaseID = ""
		}
	}
	if purchaseID != "" {
		err := referralSettlementSettlePurchaseTx(transaction, context, signer, purchaseID)
		if err != nil {
			return err
		}
	}
	if outbox {
		arguments := []any{id}
		written := sqlExecTx(transaction, context, "UPDATE referral_outbox SET done=1 WHERE receipt_id=?1", arguments)
		if written.Error != nil {
			return written.Error
		}
	}
	value_9 := "SELECT purchase_receipt_id FROM referral_commissions WHERE issued_units-reversed_units>target_units ORDER BY updated_at,purchase_receipt_id LIMIT 100"
	queried := sqlQueryTx(transaction, context, value_9, nil)
	if queried.Error != nil {
		return queried.Error
	}
	var debts []string
	for sqlNext(queried.Value) {
		debt := ""
		destinations := []any{&debt}
		err := sqlScanRows(queried.Value, destinations)
		if err != nil {
			sqlCloseRows(queried.Value)
			return err
		}
		debts = append(debts, debt)
	}
	err := sqlRowsError(queried.Value)
	sqlCloseRows(queried.Value)
	if err != nil {
		return err
	}
	for _, debt := range debts {
		err = referralSettlementSettlePurchaseTx(transaction, context, signer, debt)
		if err != nil {
			return err
		}
	}
	return sqlCommit(transaction)
}

func referralSettlementReconcile(database *Database, context Context, configuration Config) Error {
	if configuration.BaseURL != "https://api.waozi.xyz" || tokenPolicyIssuerStatus(configuration) != "ok" {
		return nil
	}
	err := referralSettlementBackfill(database, context)
	if err != nil {
		return err
	}
	err = referralSettlementBackfillGoogleOrigins(database, context, configuration)
	if err != nil {
		return err
	}
	pending := referralSettlementListIDs(database, context, "SELECT receipt_id FROM referral_outbox WHERE done=0 ORDER BY ledger_seq LIMIT 100")
	if pending.Error != nil {
		return pending.Error
	}
	for _, id := range pending.Value {
		err = referralSettlementProcess(database, context, configuration.WaoziIssuerPrivateKey, id, true)
		if err != nil {
			return err
		}
	}
	debts := referralSettlementListIDs(database, context, "SELECT purchase_receipt_id FROM referral_commissions WHERE issued_units-reversed_units>target_units ORDER BY updated_at,purchase_receipt_id LIMIT 100")
	if debts.Error != nil {
		return debts.Error
	}
	for _, id := range debts.Value {
		err = referralSettlementProcess(database, context, configuration.WaoziIssuerPrivateKey, id, false)
		if err != nil {
			return err
		}
	}
	return nil
}

func referralSettlementRun(database *Database, context Context, configuration Config) {
	ticker := timeNewTicker(Duration(10000000000))
	defer ticker.Stop()
	var cases [2]ReflectSelectCase
	cases[0] = selectReceive(contextDone(context))
	cases[1] = selectReceive(timeTickerChannel(ticker))
	for {
		err := referralSettlementReconcile(database, context, configuration)
		if err != nil {
			slog.Error("referral settlement failed", "error", err)
		}
		if selectSelect(cases[:2:2]).
			Chosen == 0 {
			return
		}
	}
}

func referralSettlementOffsetNewEarningsTx(transaction *SQLTransaction, context Context, signer PrivateKey, credit TokenReceipt, paid TokenReceipt) Error {
	budget := credit.AmountDelta
	var cursor int64 = 0
	for budget > 0 {
		arguments := []any{credit.AccountID, paid.SourceType, paid.AppID, paid.ReceiptID, cursor}
		queried := sqlQueryTx(transaction, context, "SELECT p.ledger_seq,c.purchase_receipt_id,c.app_id,c.issued_units-c.reversed_units-c.target_units FROM referral_commissions c JOIN token_ledger p ON p.receipt_id=c.purchase_receipt_id WHERE c.referrer_id=?1 AND ((?2='google_play' AND p.source_type='google_play' AND p.app_id=?3) OR (?2 IN ('monero','monero_account') AND p.source_type IN ('monero','monero_account'))) AND c.purchase_receipt_id<>?4 AND p.ledger_seq>?5 AND c.issued_units-c.reversed_units>c.target_units ORDER BY p.ledger_seq LIMIT 100", arguments)
		if queried.Error != nil {
			return queried.Error
		}
		var debts []OffsetDebt
		for sqlNext(queried.Value) {
			var item OffsetDebt
			destinations := []any{&item.Sequence, &item.Purchase, &item.App, &item.Amount}
			err := sqlScanRows(queried.Value, destinations)
			if err != nil {
				sqlCloseRows(queried.Value)
				return err
			}
			debts = append(debts, item)
		}
		err := sqlRowsError(queried.Value)
		sqlCloseRows(queried.Value)
		if err != nil {
			return err
		}
		if len(debts) == 0 {
			break
		}
		for _, debt := range debts {
			cursor = debt.Sequence
			amount := debt.Amount
			if amount > budget {
				amount = budget
			}
			if amount <= 0 {
				break
			}
			authorized := tokenAllocationAuthorizeReferralOffsetTx(transaction, context, credit.AccountID, debt.Purchase, credit.ReceiptID, amount)
			if authorized.Error != nil {
				return authorized.Error
			}
			amount = authorized.Value
			if amount <= 0 {
				continue
			}
			var event TokenEventInput
			event.AccountID = credit.AccountID
			event.AppID = debt.App
			event.EventType = "debit"
			event.AmountDelta = 0 - amount
			event.SourceType = "referral_reversal"
			event.SourceRef = debt.Purchase
			debited := tokenLedgerInsert(transaction, context, signer, event, errorsNew("issuer unavailable"))
			if debited.Error != nil {
				return debited.Error
			}
			values := []any{debt.Purchase, amount}
			written := sqlExecTx(transaction, context, "UPDATE referral_commissions SET reversed_units=reversed_units+?2,updated_at=CURRENT_TIMESTAMP WHERE purchase_receipt_id=?1", values)
			if written.Error != nil {
				return written.Error
			}
			budget -= amount
		}
	}
	return nil
}

func referralSettlementBackfillGoogleOrigins(database *Database, context Context, configuration Config) Error {
	var exists int64 = 0
	existsDestinations := [1]any{&exists}
	value_1 := "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='google_play_purchase_lifecycle'"
	err := sqlScanRow(sqlQueryRow(database, context, value_1, nil),
		existsDestinations[:1:1])
	if err != nil || exists == 0 {
		return err
	}
	err = googlePlayReconciliationEnsure(database, context)
	if err != nil {
		return err
	}
	value_4 := "SELECT g.purchase_token,g.product_id,g.receipt_id,g.order_id,g.account_id,g.package_name,g.app_id,g.amount FROM google_play_purchase_lifecycle g JOIN referral_claims c ON c.account_id=g.account_id JOIN token_ledger l ON l.receipt_id=g.receipt_id LEFT JOIN google_play_proof_attempts a ON a.purchase_token=g.purchase_token WHERE l.ledger_seq>c.welcome_seq AND g.state IN ('consume_pending','consumed','refunded') AND (NOT EXISTS(SELECT 1 FROM token_google_origins o WHERE o.payment_id=g.purchase_token) OR NOT EXISTS(SELECT 1 FROM google_play_purchase_proofs p WHERE p.purchase_token=g.purchase_token)) ORDER BY COALESCE(a.last_attempt,0),l.ledger_seq LIMIT 100"
	queried := sqlQuery(database, context, value_4, nil)
	if queried.Error != nil {
		return queried.Error
	}
	var origins []GoogleOrigin
	for sqlNext(queried.Value) {
		var item GoogleOrigin
		destinations := []any{&item.Payment, &item.Product, &item.Receipt, &item.Order, &item.Account, &item.Package, &item.App, &item.Amount}
		err = sqlScanRows(queried.Value, destinations)
		if err != nil {
			sqlCloseRows(queried.Value)
			return err
		}
		origins = append(origins, item)
	}
	err = sqlRowsError(queried.Value)
	sqlCloseRows(queried.Value)
	if err != nil {
		return err
	}
	for _, origin := range origins {
		attemptArgs := []any{origin.Payment, timeUnix(timeNow())}
		attempted := sqlExec(database, context, "INSERT INTO google_play_proof_attempts(purchase_token,last_attempt) VALUES(?1,?2) ON CONFLICT(purchase_token) DO UPDATE SET last_attempt=?2", attemptArgs)
		if attempted.Error != nil {
			return attempted.Error
		}
		trustedApp := configGoogleApp(configuration, origin.Package)
		if trustedApp == "" || trustedApp != origin.App {
			slog.Error("historical Google package title binding required", "error", errorsNew("package mapping unavailable"))
			continue
		}
		if !googlePlayHasVerifier(configuration) {
			continue
		}
		var record LifecycleRecord
		record.PurchaseToken = origin.Payment
		record.ProductID = origin.Product
		record.PackageName = origin.Package
		record.ReceiptID = origin.Receipt
		record.OrderID = origin.Order
		record.AccountID = origin.Account
		record.AppID = origin.App
		record.Amount = origin.Amount
		verified := googlePlayReconciliationRefreshProof(database, context, configuration, record, configuration.WaoziIssuerPrivateKey, errorsNew("referral issuer unavailable"))
		if verified != nil {
			slog.Error("historical Google purchase verification deferred", "error", verified)
			continue
		}
		begun := sqlBegin(database, context, nil)
		if begun.Error != nil {
			return begun.Error
		}
		err = tokenAllocationBindGoogleTx(begun.Value, context, origin.Payment, origin.Account, origin.Package, trustedApp, origin.Amount)
		if err != nil {
			sqlRollback(begun.Value)
			return err
		}
		err = sqlCommit(begun.Value)
		if err != nil {
			return err
		}
	}
	return nil
}
