package server

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
)

var errStarTotalChanged = errors.New("star total changed, refresh before buying")

// Count settled pack debits. These receipts survive account restoration and
// never enter account_unlocks, which is reserved for permanent purchases.
func purchasedStars(ctx context.Context, db *sql.Tx, account string) (int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT source_ref, COUNT(*) FROM token_ledger
		WHERE account_id=? AND asset_id='waozi:token' AND app_id='inbe'
		AND source_type='unlock' AND event_type='debit' AND amount_delta<0
		GROUP BY source_ref`, account)
	if err != nil {
		return 0, err
	}
	defer dbutil.IgnoreCleanupError(rows.Close)
	var total int64
	for rows.Next() {
		var product string
		var count int64
		if err := rows.Scan(&product, &count); err != nil {
			return 0, err
		}
		total += unlockFind(product).Stars * count
	}
	return total, rows.Err()
}

// The lifetime total only increases. Each confirmed total identifies one
// purchase slot, even across devices, repeated POSTs and lost responses.
func buyStars(accounts Accounts, ctx context.Context, account string, offer unlockOffer, command UnlockCommand) UnlockResult {
	opened := dbutil.Begin(accounts.Database, ctx, nil)
	if opened.Error != nil {
		return UnlockResult{Error: opened.Error}
	}
	tx := opened.Value
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	total, err := purchasedStars(ctx, tx, account)
	if err != nil {
		return UnlockResult{Error: err}
	}
	expected := *command.ExpectedStars
	key := "practice-stars:" + strconv.FormatInt(expected, 10)
	if total != expected {
		var receipt string
		err := tx.QueryRowContext(ctx, `SELECT receipt_id FROM token_spend_nonces
			WHERE account_id=? AND app_id=? AND idempotency_key=?`, account, offer.AppId, key).Scan(&receipt)
		if errors.Is(err, sql.ErrNoRows) {
			return UnlockResult{Error: errStarTotalChanged}
		}
		if err != nil {
			return UnlockResult{Error: err}
		}
		// A retry confirms the price on the original receipt, even after a catalog change.
		previous := unlockSettledTx(tx, ctx, account, offer.Product, receipt)
		if previous.Error != nil || previous.PriceUnits != command.ExpectedUnits {
			return UnlockResult{Error: errStarTotalChanged}
		}
		return previous
	}
	if command.ExpectedUnits != offer.Units {
		return UnlockResult{Error: errors.New("price changed; confirm a fresh quote")}
	}
	event := ledger.TokenEventInput{
		AccountID: account, AppID: offer.AppId, EventType: "debit",
		AmountDelta: -offer.Units, SourceType: "unlock", SourceRef: offer.Product,
	}
	debit := tokenLedgerSpendTx(tx, ctx, accounts.Configuration.WaoziIssuerPrivateKey, event, key, errDewIssuerUnavailable)
	if debit.Error != nil {
		return UnlockResult{Error: debit.Error}
	}
	result := unlockSettledTx(tx, ctx, account, offer.Product, debit.Value.ReceiptID)
	if result.Error == nil {
		result.Error = tx.Commit()
	}
	return result
}

// Only the purchased portion is held by the node. Daily rewards and the
// remainder of the price belong to Practice's local reward history.
var starPrices = map[string]int64{
	"practice.tidal": 60,
	"practice.orbit": 100,
	"practice.bloom": 120,
}

func starSpends(ctx context.Context, db *sql.Tx, account string) (map[string]int64, error) {
	rows, err := db.QueryContext(ctx, "SELECT product,stars FROM practice_star_spends WHERE account_id=?", account)
	if err != nil {
		return nil, err
	}
	defer dbutil.IgnoreCleanupError(rows.Close)
	spends := make(map[string]int64)
	for rows.Next() {
		var product string
		var amount int64
		if err := rows.Scan(&product, &amount); err != nil {
			return nil, err
		}
		spends[product] = amount
	}
	return spends, rows.Err()
}

func spendStars(accounts Accounts, ctx context.Context, account string, command UnlockCommand) UnlockResult {
	opened := dbutil.Begin(accounts.Database, ctx, nil)
	if opened.Error != nil {
		return UnlockResult{Error: opened.Error}
	}
	tx := opened.Value
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	spends, err := starSpends(ctx, tx, account)
	if err != nil {
		return UnlockResult{Error: err}
	}
	result := UnlockResult{Product: command.Product, Unlocked: true}
	if paid := spends[command.Product]; paid > 0 {
		if paid != command.SpendStars {
			return UnlockResult{Error: errStarTotalChanged}
		}
		return result
	}
	remaining, err := purchasedStars(ctx, tx, account)
	if err != nil {
		return UnlockResult{Error: err}
	}
	for _, amount := range spends {
		remaining -= amount
	}
	if remaining < command.SpendStars {
		return UnlockResult{Error: errStarTotalChanged}
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO practice_star_spends(account_id,product,stars) VALUES(?,?,?)", account, command.Product, command.SpendStars)
	if err != nil {
		return UnlockResult{Error: err}
	}
	result.Error = tx.Commit()
	return result
}
