package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strconv"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
)

const waltSchema = `CREATE TABLE IF NOT EXISTS walt_intents (
 id TEXT PRIMARY KEY, account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 app_id TEXT NOT NULL, product_id TEXT NOT NULL, request_id TEXT NOT NULL,
 store_id TEXT NOT NULL, node_id TEXT NOT NULL, bot_id INTEGER NOT NULL, buyer_id INTEGER NOT NULL,
 amount INTEGER NOT NULL CHECK(amount>=100), units INTEGER NOT NULL CHECK(units>0),
 expires INTEGER NOT NULL, token_hash TEXT NOT NULL UNIQUE, redeemed INTEGER NOT NULL DEFAULT 0,
 provider_id TEXT NOT NULL DEFAULT '', pay_link TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL DEFAULT 'pending', receipt_id TEXT NOT NULL DEFAULT '', provider_request TEXT NOT NULL,
 UNIQUE(account_id,app_id,request_id));
 CREATE UNIQUE INDEX IF NOT EXISTS walt_provider_order ON walt_intents(store_id,provider_id) WHERE provider_id<>'';
 CREATE TABLE IF NOT EXISTS walt_updates (bot_id INTEGER NOT NULL,update_id INTEGER NOT NULL,intent_id TEXT NOT NULL,delivered INTEGER NOT NULL DEFAULT 0,PRIMARY KEY(bot_id,update_id));
 CREATE TABLE IF NOT EXISTS walt_events (store_id TEXT NOT NULL,event_id INTEGER NOT NULL,body_hash TEXT NOT NULL,PRIMARY KEY(store_id,event_id));
 CREATE TABLE IF NOT EXISTS walt_cursors (store_id TEXT PRIMARY KEY,offset INTEGER NOT NULL DEFAULT 0);`

type waltIntent struct {
	ID              string
	Account         string
	App             string
	Product         string
	Request         string
	Store           string
	Node            string
	Bot             int64
	Buyer           int64
	Amount          int64
	Units           int64
	Expires         int64
	Hash            string
	Redeemed        int64
	Provider        string
	Link            string
	State           string
	Receipt         string
	ProviderRequest string
}

const waltColumns = "id,account_id,app_id,product_id,request_id,store_id,node_id,bot_id,buyer_id,amount,units,expires,token_hash,redeemed,provider_id,pay_link,state,receipt_id,provider_request"

func waltEnsure(db *sql.DB, ctx context.Context) error {
	_, err := db.ExecContext(ctx, waltSchema)
	return err
}

func waltScan(row *sql.Row) (waltIntent, error) {
	var order waltIntent
	err := row.Scan(&order.ID, &order.Account, &order.App, &order.Product, &order.Request, &order.Store, &order.Node, &order.Bot, &order.Buyer, &order.Amount, &order.Units, &order.Expires, &order.Hash, &order.Redeemed, &order.Provider, &order.Link, &order.State, &order.Receipt, &order.ProviderRequest)
	return order, err
}

// Authenticated reconciliation is independently sufficient. Webhook events only
// wake reconciliation and never serve as credit authority on their own.
func waltSettle(db *sql.DB, ctx context.Context, store, node string, item waltReconciled, signer ed25519.PrivateKey) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	if _, err = tx.ExecContext(ctx, "UPDATE walt_intents SET id=id WHERE id=?", item.ExternalID); err != nil {
		return err
	}
	order, err := waltScan(tx.QueryRowContext(ctx, "SELECT "+waltColumns+" FROM walt_intents WHERE id=?", item.ExternalID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	atoms, moneyErr := waltAtoms(item.Amount)
	if moneyErr != nil || item.ID <= 0 || item.Buyer <= 0 {
		return errors.New("invalid reconciled order")
	}
	provider := strconv.FormatInt(item.ID, 10)
	if order.Store != store || order.Node != node || order.Redeemed == 0 || order.Amount != atoms || order.Buyer != item.Buyer || (order.Provider != "" && order.Provider != provider) {
		return errors.New("reconciliation terms mismatch")
	}
	switch item.Status {
	case "ACTIVE", "EXPIRED", "CANCELLED":
		// A failed or delayed event cannot undo a credited payment.
		if order.State != "credited" {
			_, err = tx.ExecContext(ctx, "UPDATE walt_intents SET provider_id=?,state=? WHERE id=?", provider, item.Status, order.ID)
		}
	case "PAID":
		event := ledger.TokenEventInput{AccountID: order.Account, AppID: order.App, EventType: "credit", AmountDelta: order.Units, SourceType: "walt_order", SourceRef: store + ":" + provider}
		credit := tokenLedgerCreditPaymentTx(tx, ctx, signer, "walt_order", event.SourceRef, event, errors.New("issuer unavailable"))
		if credit.Error != nil {
			return credit.Error
		}
		_, err = tx.ExecContext(ctx, "UPDATE walt_intents SET provider_id=?,state='credited',receipt_id=? WHERE id=?", provider, credit.Value.ReceiptID, order.ID)
	default:
		return errors.New("unknown Walt order status")
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
