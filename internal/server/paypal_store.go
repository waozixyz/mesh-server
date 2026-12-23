package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/settings"
)

const paypalSchema = `CREATE TABLE IF NOT EXISTS paypal_orders (
 id TEXT PRIMARY KEY,
 account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 merchant TEXT NOT NULL,
 units INTEGER NOT NULL CHECK(units>0),
 cents INTEGER NOT NULL CHECK(cents>0),
 state TEXT NOT NULL DEFAULT 'open',
 provider_id TEXT NOT NULL DEFAULT '',
 capture_id TEXT NOT NULL DEFAULT '',
 receipt_id TEXT NOT NULL DEFAULT '',
 returned_units INTEGER NOT NULL DEFAULT 0,
 reversed INTEGER NOT NULL DEFAULT 0,
 created_at INTEGER NOT NULL,
 checked_at INTEGER NOT NULL DEFAULT 0,
 next_check INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS paypal_orders_account ON paypal_orders(account_id,created_at);
CREATE INDEX IF NOT EXISTS paypal_orders_next ON paypal_orders(next_check);
CREATE UNIQUE INDEX IF NOT EXISTS paypal_orders_provider ON paypal_orders(provider_id) WHERE provider_id<>'';`

const paypalColumns = "id,account_id,merchant,units,cents,state,provider_id,capture_id,receipt_id,returned_units,reversed,created_at,checked_at"

// PayPal drops an order that nobody paid after at most three days.
const paypalOpenSeconds = 4 * 86400

// A buyer can dispute a payment for 180 days.
const paypalWatchSeconds = 200 * 86400

// States: open (not paid yet), pending (PayPal still reviews the payment),
// credited, refunded, failed and expired.
type paypalOrder struct {
	ID         string
	Account    string
	Merchant   string
	Units      int64
	Cents      int64
	State      string
	ProviderID string
	CaptureID  string
	ReceiptID  string
	Returned   int64
	Reversed   bool
	Created    int64
	Checked    int64
}

type paypalRow interface {
	Scan(destinations ...any) error
}

func paypalScan(row paypalRow) (paypalOrder, error) {
	var order paypalOrder
	err := row.Scan(&order.ID, &order.Account, &order.Merchant, &order.Units, &order.Cents, &order.State,
		&order.ProviderID, &order.CaptureID, &order.ReceiptID, &order.Returned, &order.Reversed, &order.Created, &order.Checked)
	return order, err
}

func paypalEnsure(ctx context.Context, database *sql.DB) error {
	_, err := database.ExecContext(ctx, paypalSchema)
	return err
}

func paypalList(ctx context.Context, database *sql.DB, condition string, arguments ...any) ([]paypalOrder, error) {
	rows, err := database.QueryContext(ctx, "SELECT "+paypalColumns+" FROM paypal_orders "+condition, arguments...)
	if err != nil {
		return nil, err
	}
	defer dbutil.IgnoreCleanupError(rows.Close)
	var orders []paypalOrder
	for rows.Next() {
		order, err := paypalScan(rows)
		if err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}

// paypalResult is what a payment is worth right now.
type paypalResult struct {
	State     string
	CaptureID string
	Returned  int64
}

// paypalReturnedUnits is the share of the Dew that belongs to refunded money,
// rounded up.
func paypalReturnedUnits(order paypalOrder, refunded int64) int64 {
	if refunded >= order.Cents {
		return order.Units
	}
	share := new(big.Int).Mul(big.NewInt(order.Units), big.NewInt(refunded))
	share.Add(share, big.NewInt(order.Cents-1))
	share.Quo(share, big.NewInt(order.Cents))
	return share.Int64()
}

func paypalRefundedCents(refunds []paypalPayment) (int64, error) {
	total := int64(0)
	for _, refund := range refunds {
		if refund.Status != "COMPLETED" && refund.Status != "PENDING" {
			continue
		}
		cents, err := paypalCents(refund.Amount)
		if err != nil {
			return 0, err
		}
		total += cents
	}
	return total, nil
}

// paypalMatch refuses a PayPal order that is not exactly the one sold here.
func paypalMatch(order paypalOrder, remote paypalRemoteOrder) error {
	if remote.ID != order.ProviderID || len(remote.Units) != 1 || remote.Units[0].CustomID != order.ID {
		return errors.New("PayPal order does not match")
	}
	cents, err := paypalCents(remote.Units[0].Amount)
	if err != nil {
		return err
	}
	if cents != order.Cents {
		return errors.New("PayPal order amount does not match")
	}
	return nil
}

func paypalEvaluate(order paypalOrder, remote paypalRemoteOrder) (paypalResult, error) {
	result := paypalResult{State: order.State, CaptureID: order.CaptureID, Returned: order.Returned}
	err := paypalMatch(order, remote)
	if err != nil {
		return result, err
	}
	payments := remote.Units[0].Payments
	if len(payments.Captures) == 0 {
		if remote.Status == "VOIDED" && order.State == "open" {
			result.State = "expired"
		}
		return result, nil
	}
	if len(payments.Captures) != 1 {
		return result, errors.New("PayPal order was paid in parts")
	}
	capture := payments.Captures[0]
	cents, err := paypalCents(capture.Amount)
	if err != nil {
		return result, err
	}
	if cents != order.Cents || !paypalValidID(capture.ID) {
		return result, errors.New("PayPal payment does not match")
	}
	result.CaptureID = capture.ID
	switch capture.Status {
	case "PENDING":
		if order.ReceiptID == "" {
			result.State = "pending"
		}
		return result, nil
	case "DECLINED", "FAILED":
		result.State = "failed"
		if order.ReceiptID != "" {
			result.State = "refunded"
			result.Returned = order.Units
		}
		return result, nil
	case "REFUNDED":
		result.State = "refunded"
		result.Returned = order.Units
		return result, nil
	case "COMPLETED", "PARTIALLY_REFUNDED":
		refunded, err := paypalRefundedCents(payments.Refunds)
		if err != nil {
			return result, err
		}
		result.State = "credited"
		returned := paypalReturnedUnits(order, refunded)
		if returned > result.Returned {
			result.Returned = returned
		}
		if result.Returned == order.Units {
			result.State = "refunded"
		}
		return result, nil
	}
	return result, errors.New("unknown PayPal payment status")
}

func paypalLedgerEvent(order paypalOrder, kind string, units int64) ledger.TokenEventInput {
	return ledger.TokenEventInput{
		AccountID:   order.Account,
		EventType:   kind,
		AmountDelta: units,
		SourceType:  "paypal",
		SourceRef:   order.ID,
	}
}

// paypalSettle moves the account's Dew to what the payment is worth. The order
// is read again under the write lock, so repeated and parallel checks never
// credit or return the same Dew twice.
func paypalSettle(ctx context.Context, database *sql.DB, signer ed25519.PrivateKey, id string, evaluate func(paypalOrder) (paypalResult, error)) error {
	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	_, err = transaction.ExecContext(ctx, "UPDATE paypal_orders SET id=id WHERE id=?1", id)
	if err != nil {
		return err
	}
	order, err := paypalScan(transaction.QueryRowContext(ctx, "SELECT "+paypalColumns+" FROM paypal_orders WHERE id=?1", id))
	if err != nil {
		return err
	}
	result, err := evaluate(order)
	if err != nil {
		return err
	}
	unavailable := errors.New("PayPal issuer unavailable")
	receipt := order.ReceiptID
	if result.State == "credited" && receipt == "" {
		event := paypalLedgerEvent(order, "credit", order.Units)
		credit := tokenLedgerCreditPaymentTx(transaction, ctx, signer, "paypal", order.ID, event, unavailable)
		if credit.Error != nil {
			return credit.Error
		}
		receipt = credit.Value.ReceiptID
	}
	if receipt != "" && result.Returned > order.Returned {
		event := paypalLedgerEvent(order, "debit", order.Returned-result.Returned)
		debit := tokenLedgerInsert(transaction, ctx, signer, event, unavailable)
		if debit.Error != nil {
			return debit.Error
		}
	}
	_, err = transaction.ExecContext(ctx, "UPDATE paypal_orders SET state=?2,capture_id=?3,receipt_id=?4,returned_units=?5 WHERE id=?1",
		order.ID, result.State, result.CaptureID, receipt, result.Returned)
	if err != nil {
		return err
	}
	return transaction.Commit()
}

func paypalReversed(order paypalOrder) (paypalResult, error) {
	return paypalResult{State: "refunded", CaptureID: order.CaptureID, Returned: order.Units}, nil
}

func paypalExpired(order paypalOrder) (paypalResult, error) {
	result := paypalResult{State: order.State, CaptureID: order.CaptureID, Returned: order.Returned}
	if order.State == "open" {
		result.State = "expired"
	}
	return result, nil
}

// paypalCheck asks PayPal for the order, collects an approved payment and
// settles the result.
func paypalCheck(ctx context.Context, database *sql.DB, cfg *settings.Config, order paypalOrder) error {
	now := time.Now().Unix()
	age := now - order.Created
	next := now + min(max(age/10, 60), 86400)
	if order.State != "open" && age > paypalWatchSeconds {
		next = now + 100*365*86400
	}
	_, err := database.ExecContext(ctx, "UPDATE paypal_orders SET checked_at=?2,next_check=?3 WHERE id=?1", order.ID, now, next)
	if err != nil {
		return err
	}
	if order.Reversed {
		return paypalSettle(ctx, database, cfg.WaoziIssuerPrivateKey, order.ID, paypalReversed)
	}
	remote, err := paypalRead(ctx, cfg.PayPal, order.ProviderID)
	if errors.Is(err, errPayPalMissing) && age > paypalOpenSeconds {
		return paypalSettle(ctx, database, cfg.WaoziIssuerPrivateKey, order.ID, paypalExpired)
	}
	if err != nil {
		return err
	}
	if remote.Status == "APPROVED" && order.State == "open" {
		err = paypalMatch(order, remote)
		if err != nil {
			return err
		}
		err = paypalCapture(ctx, cfg.PayPal, order)
		if err != nil {
			return err
		}
		remote, err = paypalRead(ctx, cfg.PayPal, order.ProviderID)
		if err != nil {
			return err
		}
	}
	err = paypalSettle(ctx, database, cfg.WaoziIssuerPrivateKey, order.ID, func(current paypalOrder) (paypalResult, error) {
		return paypalEvaluate(current, remote)
	})
	if err != nil || age <= paypalOpenSeconds {
		return err
	}
	return paypalSettle(ctx, database, cfg.WaoziIssuerPrivateKey, order.ID, paypalExpired)
}

func paypalCheckAll(ctx context.Context, database *sql.DB, cfg *settings.Config, orders []paypalOrder) {
	for _, order := range orders {
		err := paypalCheck(ctx, database, cfg, order)
		if err != nil && ctx.Err() == nil {
			slog.Warn("PayPal order check failed", "order", order.ID, "error", fmt.Sprint(err))
		}
	}
}

// paypalReconcile finds payments of buyers who never came back, delayed
// payments and refunds, even when a webhook was lost.
func paypalReconcile(ctx context.Context, database *sql.DB, cfg *settings.Config) error {
	err := paypalEnsure(ctx, database)
	if err != nil {
		return err
	}
	due, err := paypalList(ctx, database,
		"WHERE merchant=?1 AND provider_id<>'' AND state IN ('open','pending','credited') AND next_check<=?2 ORDER BY next_check LIMIT 20",
		cfg.PayPal.ClientID, time.Now().Unix())
	if err != nil {
		return err
	}
	paypalCheckAll(ctx, database, cfg, due)
	return nil
}

func startupRunPayPal(server *Server, ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		err := paypalReconcile(ctx, server.Store.Database, &server.Cfg)
		if err != nil && ctx.Err() == nil {
			slog.Warn("PayPal orders unavailable", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
