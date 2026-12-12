package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/settings"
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

func referralMoneroReconcile(database *sql.DB, ctx context.Context, configuration settings.Config) error {
	if configuration.MoneroWalletRPCURL == "" || tokenPolicyIssuerStatus(configuration) != "ok" {
		return nil
	}
	seeded := dbutil.Exec(database, ctx, "INSERT OR IGNORE INTO referral_monero_invoices(receipt_id) SELECT receipt_id FROM token_payment_intents WHERE provider='monero' AND status='paid' AND receipt_id<>''", nil)
	if seeded.Error != nil {
		return seeded.Error
	}
	queried := dbutil.Query(database, ctx, "SELECT i.receipt_id,i.account_id,CAST(i.provider_ref AS INTEGER),i.provider_amount,i.provider_payment_id,i.token_units FROM referral_monero_invoices m JOIN token_payment_intents i ON i.receipt_id=m.receipt_id WHERE m.state NOT IN ('finalized','compensated') ORDER BY m.checked_at,m.receipt_id LIMIT 50", nil)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	var monitors []InvoiceMonitor
	for rows.Next() {
		var item InvoiceMonitor
		destinations := []any{&item.Receipt, &item.Account, &item.Address, &item.Atomic, &item.Payment, &item.Units}
		err := rows.Scan(destinations...)
		if err != nil {
			return err
		}
		monitors = append(monitors, item)
	}
	err := rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, item := range monitors {
		err = referralMoneroInspect(database, ctx, configuration, item)
		if err != nil {
			return err
		}
	}
	return nil
}

func referralMoneroInspect(database *sql.DB, ctx context.Context, configuration settings.Config, item InvoiceMonitor) error {
	parameters := make(map[string]any)
	parameters["in"] = true
	parameters["account_index"] = 0
	indices := [1]int{item.Address}
	parameters["subaddr_indices"] = indices[:1:1]
	var incoming Incoming
	err := moneroWalletRequest(ctx, configuration, "get_transfers", parameters, &incoming, errors.New("monero invoice finality unavailable"))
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
		for _, transfer := range incoming.Transfers[:] {
			if transfer.TxID != id || transfer.SubaddrIndex.Major != 0 || transfer.SubaddrIndex.Minor != item.Address {
				continue
			}
			found = true
			if transfer.DoubleSpendSeen {
				state = "invalid"
			}
			if transfer.Amount <= 0 || total > 9223372036854775807-transfer.Amount {
				return errors.New("invalid monero invoice transfer amount")
			}
			total += transfer.Amount
			if transfer.Confirmations < moneroWalletFinalityConfirmations(configuration) || transfer.Locked || transfer.UnlockTime != 0 {
				allFinal = false
			}
			break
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
	written := dbutil.Exec(database, ctx, "UPDATE referral_monero_invoices SET state=CASE WHEN state='invalid' THEN state ELSE ?2 END,checked_at=CURRENT_TIMESTAMP WHERE receipt_id=?1", values)
	if written.Error != nil {
		return written.Error
	}
	begun := dbutil.Begin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	status := ""
	destinations := [1]any{&status}
	err = transaction.QueryRowContext(ctx, "SELECT state FROM referral_monero_invoices WHERE receipt_id=?1", values[:1:1]...).Scan(destinations[:1:1]...)
	if err != nil {
		return err
	}
	if status != "invalid" {
		return transaction.Commit()
	}
	var event ledger.TokenEventInput
	paid := tokenLedgerByIDTx(transaction, ctx, item.Receipt)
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
	spent := tokenLedgerSpendTx(transaction, ctx, configuration.WaoziIssuerPrivateKey, event, key, errors.New("issuer unavailable"))
	if spent.Error != nil {
		if spent.Error.Error() == "insufficient balance" {
			return nil
		}
		return spent.Error
	}
	updated := dbutil.ExecTx(transaction, ctx, "UPDATE referral_monero_invoices SET state='compensated' WHERE receipt_id=?1", values[:1:1])
	if updated.Error != nil {
		return updated.Error
	}
	return transaction.Commit()
}
