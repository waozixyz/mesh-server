package server

import (
	"context"
	"database/sql"
	"errors"

	"mesh/internal/dbutil"
)

type GoogleRefundQuantity struct {
	Units     int64
	Quantity  int64
	Total     int64
	Refunded  int64
	Duplicate bool
	Error     error
}

func GooglePlayQuantitiesSQL() string {
	return `CREATE TABLE IF NOT EXISTS google_play_purchase_quantities(
 purchase_token TEXT PRIMARY KEY,paid_quantity INTEGER NOT NULL CHECK(paid_quantity>0),
 refunded_quantity INTEGER NOT NULL DEFAULT 0 CHECK(refunded_quantity>=0 AND refunded_quantity<=paid_quantity)
);
CREATE TABLE IF NOT EXISTS google_play_purchase_proofs(
 purchase_token TEXT PRIMARY KEY,payment_kind TEXT NOT NULL CHECK(payment_kind IN ('paid','test','promo','rewarded')),
 snapshot_refunded INTEGER NOT NULL DEFAULT -1 CHECK(snapshot_refunded>=-1),verified_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS google_play_snapshot_watch(
 purchase_token TEXT PRIMARY KEY,last_attempt INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS google_play_snapshot_watch_pending ON google_play_snapshot_watch(last_attempt,purchase_token);
CREATE TABLE IF NOT EXISTS google_play_proof_attempts(
 purchase_token TEXT PRIMARY KEY,last_attempt INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS google_play_refund_events(
 purchase_token TEXT NOT NULL,voided_millis INTEGER NOT NULL,voided_quantity INTEGER NOT NULL,
 receipt_id TEXT NOT NULL,PRIMARY KEY(purchase_token,voided_millis,voided_quantity)
);
`
}

func googlePlayQuantitiesRecordTx(transaction *sql.Tx, ctx context.Context, token string, quantity int64) error {
	if quantity < 1 {
		return errors.New("invalid google purchase quantity")
	}
	arguments := []any{token, quantity}
	written := dbutil.ExecTx(transaction, ctx, "INSERT OR IGNORE INTO google_play_purchase_quantities(purchase_token,paid_quantity) VALUES(?1,?2)", arguments)
	if written.Error != nil {
		return written.Error
	}
	var stored int64 = 0
	destinations := [1]any{&stored}
	err := transaction.QueryRowContext(ctx, "SELECT paid_quantity FROM google_play_purchase_quantities WHERE purchase_token=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if err != nil {
		return err
	}
	if stored != quantity {
		return errors.New("google purchase quantity mismatch")
	}
	return nil
}

func googlePlayQuantitiesRefundTx(transaction *sql.Tx, ctx context.Context, token string, millis int64, requested int64, paidUnits int64) GoogleRefundQuantity {
	var result GoogleRefundQuantity
	arguments := [3]any{token, millis, requested}
	var duplicates int64 = 0
	duplicateDestinations := [1]any{&duplicates}
	result.Error = transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM google_play_refund_events WHERE purchase_token=?1 AND voided_millis=?2 AND voided_quantity=?3", arguments[:3:3]...).Scan(duplicateDestinations[:1:1]...)
	if result.Error != nil {
		return result
	}
	if duplicates != 0 {
		result.Duplicate = true
		return result
	}
	var snapshot int64 = -1
	var verifiedAt int64 = 0
	snapshotDestinations := [2]any{&snapshot, &verifiedAt}
	result.Error = transaction.QueryRowContext(ctx, "SELECT snapshot_refunded,verified_at FROM google_play_purchase_proofs WHERE purchase_token=?1", arguments[:1:1]...).Scan(snapshotDestinations[:2:2]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
	}
	if result.Error != nil {
		return result
	}
	destinations := [2]any{&result.Total, &result.Refunded}
	result.Error = transaction.QueryRowContext(ctx, "SELECT paid_quantity,refunded_quantity FROM google_play_purchase_quantities WHERE purchase_token=?1", arguments[:1:1]...).Scan(destinations[:2:2]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		result.Total = 1
		result.Refunded = 0
	}
	if result.Error != nil {
		return result
	}
	if requested < 0 || requested > result.Total {
		result.Error = errors.New("invalid google refund quantity")
		return result
	}
	if snapshot >= 0 && requested != 0 {
		if millis > verifiedAt {
			result.Error = errors.New("google refund requires fresh provider snapshot")
			return result
		}
		result.Quantity = 0
		return result
	}
	result.Quantity = requested
	if requested == 0 {
		result.Quantity = result.Total - result.Refunded
	}
	if requested < 0 || result.Quantity < 1 || result.Quantity > result.Total-result.Refunded || paidUnits <= 0 || paidUnits%result.Total != 0 {
		result.Error = errors.New("invalid google refund quantity")
		return result
	}
	result.Units = (paidUnits / result.Total) * result.Quantity
	return result
}

func googlePlayQuantitiesCommitRefundTx(transaction *sql.Tx, ctx context.Context, token string, millis int64, requested int64, refund GoogleRefundQuantity, receiptID string) error {
	arguments := []any{token, millis, requested, receiptID}
	written := dbutil.ExecTx(transaction, ctx, "INSERT INTO google_play_refund_events(purchase_token,voided_millis,voided_quantity,receipt_id) VALUES(?1,?2,?3,?4)", arguments)
	if written.Error != nil {
		return written.Error
	}
	values := [3]any{token, refund.Total, refund.Refunded + refund.Quantity}
	if requested == 0 {
		updated := dbutil.ExecTx(transaction, ctx, "UPDATE google_play_purchase_proofs SET snapshot_refunded=CASE WHEN snapshot_refunded>=0 THEN ?2 ELSE snapshot_refunded END WHERE purchase_token=?1", values[:2:2])
		if updated.Error != nil {
			return updated.Error
		}
	}
	return dbutil.ExecTx(transaction, ctx, "INSERT INTO google_play_purchase_quantities(purchase_token,paid_quantity,refunded_quantity) VALUES(?1,?2,?3) ON CONFLICT(purchase_token) DO UPDATE SET refunded_quantity=?3", values[:3:3]).Error
}

func googlePlayQuantitiesRecordProofTx(transaction *sql.Tx, ctx context.Context, token string, kind string, snapshot int64, verifiedAt int64) error {
	if snapshot < -1 {
		return errors.New("invalid google refund snapshot")
	}
	if kind != "paid" && kind != "test" && kind != "promo" && kind != "rewarded" {
		return errors.New("unverified google payment kind")
	}
	arguments := []any{token, kind, snapshot, verifiedAt}
	written := dbutil.ExecTx(transaction, ctx, "INSERT INTO google_play_purchase_proofs(purchase_token,payment_kind,snapshot_refunded,verified_at) VALUES(?1,?2,?3,?4) ON CONFLICT(purchase_token) DO UPDATE SET snapshot_refunded=MAX(snapshot_refunded,?3),verified_at=?4 WHERE payment_kind=?2", arguments)
	if written.Error != nil {
		return written.Error
	}
	affected := dbutil.RowsAffected(written.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value != 1 {
		return errors.New("google purchase type changed")
	}
	return nil
}

func googlePlayQuantitiesSnapshotTx(transaction *sql.Tx, ctx context.Context, token string, total int64, snapshotRefunded int64, paidUnits int64) GoogleRefundQuantity {
	var result GoogleRefundQuantity
	result.Total = total
	arguments := [1]any{token}
	destinations := [1]any{&result.Refunded}
	result.Error = transaction.QueryRowContext(ctx, "SELECT refunded_quantity FROM google_play_purchase_quantities WHERE purchase_token=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if result.Error != nil {
		return result
	}
	if total < 1 || snapshotRefunded < 0 || snapshotRefunded > total || paidUnits <= 0 || paidUnits%total != 0 {
		result.Error = errors.New("invalid google refund snapshot")
		return result
	}
	if snapshotRefunded > result.Refunded {
		result.Quantity = snapshotRefunded - result.Refunded
	}
	result.Units = (paidUnits / total) * result.Quantity
	return result
}

func googlePlayQuantitiesCommitSnapshotTx(transaction *sql.Tx, ctx context.Context, token string, refunded int64) error {
	arguments := []any{token, refunded}
	return dbutil.ExecTx(transaction, ctx, "UPDATE google_play_purchase_quantities SET refunded_quantity=MAX(refunded_quantity,?2) WHERE purchase_token=?1", arguments).Error
}
