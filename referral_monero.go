package main

import (
	"fmt"
	"strings"
)

type InvoiceMonitor struct {
	Receipt string
	Account string
	Address int
	Atomic  int64
	Payment string
	Units   int64
}

type Incoming struct {
	Transfers []WalletTransfer `json:"in"`
}

func referralMoneroReconcile(database *Database, context Context, configuration Config) Error {
	if configuration.MoneroWalletRPCURL == "" || tokenPolicyIssuerStatus(configuration) != "ok" {
		return nil
	}
	value_2 := "INSERT OR IGNORE INTO referral_monero_invoices(receipt_id) SELECT receipt_id FROM token_payment_intents WHERE provider='monero' AND status='paid' AND receipt_id<>''"
	seeded := sqlExec(database, context, value_2, nil)
	if seeded.Error != nil {
		return seeded.Error
	}
	value_4 := "SELECT i.receipt_id,i.account_id,CAST(i.provider_ref AS INTEGER),i.provider_amount,i.provider_payment_id,i.token_units FROM referral_monero_invoices m JOIN token_payment_intents i ON i.receipt_id=m.receipt_id WHERE m.state NOT IN ('finalized','compensated') ORDER BY m.checked_at,m.receipt_id LIMIT 50"
	queried := sqlQuery(database, context, value_4, nil)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	var monitors []InvoiceMonitor
	for sqlNext(rows) {
		var item InvoiceMonitor
		destinations := []any{&item.Receipt, &item.Account, &item.Address, &item.Atomic, &item.Payment, &item.Units}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		monitors = append(monitors, item)
	}
	err := sqlRowsError(rows)
	sqlCloseRows(rows)
	if err != nil {
		return err
	}
	for _, item := range monitors {
		err = referralMoneroInspect(database, context, configuration, item)
		if err != nil {
			return err
		}
	}
	return nil
}

func referralMoneroInspect(database *Database, context Context, configuration Config, item InvoiceMonitor) Error {
	parameters := make(map[string]any)
	parameters["in"] = true
	parameters["account_index"] = 0
	indices := [1]int{item.Address}
	parameters["subaddr_indices"] = indices[:1:1]
	var incoming Incoming
	err := moneroWalletRequest(context, configuration, "get_transfers", parameters, &incoming, errorsNew("monero invoice finality unavailable"))
	if err != nil {
		return err
	}
	original := strings.TrimSuffix(item.Payment, fmt.Sprintf(":0:%d", int(item.Address)))
	identifiers := strings.Split(original, "+")
	state := "monitoring"
	allFinal := true
	var total int64 = 0
	for _, id := range identifiers {
		found := false
		{
			value_11 := incoming.Transfers[:]
			loop_view_18 := value_11[:len(value_11):len(value_11)]
			loop_count_18 := int64(len(loop_view_18))
			var loop_cursor_18 int64 = 0
			for loop_cursor_18 < loop_count_18 {
				loop_index_18 := loop_cursor_18
				transfer := loop_view_18[loop_index_18]
				if transfer.TxID != id || transfer.SubaddrIndex.Major != 0 || transfer.SubaddrIndex.Minor != item.Address {
					loop_cursor_18++
					continue
				}
				found = true
				if transfer.DoubleSpendSeen {
					state = "invalid"
				}
				if transfer.Amount <= 0 || total > 9223372036854775807-transfer.Amount {
					return errorsNew("invalid monero invoice transfer amount")
				}
				total += transfer.Amount
				if transfer.Confirmations < moneroWalletFinalityConfirmations(configuration) || transfer.Locked || transfer.UnlockTime != 0 {
					allFinal = false
				}
				break
			}
		}
		if !found {
			allFinal = false
			if state != "invalid" {
				state = "conflict"
			}
		}
	}
	if total < item.Atomic && state != "invalid" {
		state = "conflict"
	}
	if allFinal && state == "monitoring" {
		state = "finalized"
	}
	values := []any{item.Receipt, state}
	written := sqlExec(database, context, "UPDATE referral_monero_invoices SET state=CASE WHEN state='invalid' THEN state ELSE ?2 END,checked_at=CURRENT_TIMESTAMP WHERE receipt_id=?1", values)
	if written.Error != nil {
		return written.Error
	}
	begun := sqlBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	status := ""
	destinations := [1]any{&status}
	err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT state FROM referral_monero_invoices WHERE receipt_id=?1", values[:1:1]),
		destinations[:1:1])
	if err != nil {
		return err
	}
	if status != "invalid" {
		return sqlCommit(transaction)
	}
	var event TokenEventInput
	paid := tokenLedgerByIDTx(transaction, context, item.Receipt)
	if paid.Error != nil || !paid.Found {
		return paid.Error
	}
	event.AccountID = paid.Value.AccountID
	event.AppID = paid.Value.AppID
	event.EventType = "debit"
	event.AmountDelta = 0 - paid.Value.AmountDelta
	event.SourceType = "monero"
	event.SourceRef = paid.Value.SourceRef
	parts := []string{"invoice-reorg-", item.Receipt}
	key := strings.Join(parts, "")
	spent := tokenLedgerSpendTx(transaction, context, configuration.WaoziIssuerPrivateKey, event, key, errorsNew("issuer unavailable"))
	if spent.Error != nil {
		if errorsMessage(spent.Error) == "insufficient balance" {
			return nil
		}
		return spent.Error
	}
	updated := sqlExecTx(transaction, context, "UPDATE referral_monero_invoices SET state='compensated' WHERE receipt_id=?1", values[:1:1])
	if updated.Error != nil {
		return updated.Error
	}
	return sqlCommit(transaction)
}
