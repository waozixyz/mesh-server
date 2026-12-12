package server

import (
	"context"
	"database/sql"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
)

type ActivityResult struct {
	Value []protocol.TokenActivityEvent
	Error error
}

var ActivitySQL = `SELECT l.receipt_id,l.event_type,l.app_id,l.amount_delta,l.ledger_seq,l.created_at,
    l.source_type,l.source_ref,
    d.tx_id,d.amount_atomic,d.usd_cents,d.usd_updated_at,d.usd_sources
FROM token_ledger l
LEFT JOIN monero_deposits d ON d.receipt_id=l.receipt_id
WHERE l.account_id=?1 AND l.asset_id=?2 AND l.ledger_seq<?3
ORDER BY l.ledger_seq DESC
LIMIT ?4
`

func tokenActivityReadEvent(rows *sql.Rows, event *protocol.TokenActivityEvent) error {
	var txID sql.NullString
	var atomic sql.NullInt64
	var cents sql.NullInt64
	var updatedAt sql.NullInt64
	var sources sql.NullString
	var destinations [13]any
	destinations[0] = &event.ReceiptID
	destinations[1] = &event.EventType
	destinations[2] = &event.AppID
	destinations[3] = &event.AmountDelta
	destinations[4] = &event.Seq
	destinations[5] = &event.CreatedAt
	destinations[6] = &event.SourceType
	destinations[7] = &event.SourceRef
	destinations[8] = &txID
	destinations[9] = &atomic
	destinations[10] = &cents
	destinations[11] = &updatedAt
	destinations[12] = &sources
	err := rows.Scan(destinations[:13:13]...)
	if err != nil {
		return err
	}
	if txID.Valid {
		var paid protocol.TokenActivityMonero
		paid.TxID = txID.String
		if atomic.Valid {
			paid.AmountAtomic = atomic.Int64
		}
		if cents.Valid {
			paid.UsdCents = cents.Int64
		}
		if updatedAt.Valid {
			paid.UsdUpdatedAt = updatedAt.Int64
		}
		if sources.Valid {
			paid.UsdSources = sources.String
		}
		event.Monero = &paid
	}
	return nil
}

func tokenActivityList(database *sql.DB, ctx context.Context, accountID string, assetID string, before int64, limit int) ActivityResult {
	var result ActivityResult
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var arguments [4]any
	arguments[0] = accountID
	arguments[1] = assetID
	arguments[2] = before
	arguments[3] = limit
	query := dbutil.Query(database, ctx, `SELECT l.receipt_id,l.event_type,l.app_id,l.amount_delta,l.ledger_seq,l.created_at,
    l.source_type,l.source_ref,
    d.tx_id,d.amount_atomic,d.usd_cents,d.usd_updated_at,d.usd_sources
FROM token_ledger l
LEFT JOIN monero_deposits d ON d.receipt_id=l.receipt_id
WHERE l.account_id=?1 AND l.asset_id=?2 AND l.ledger_seq<?3
ORDER BY l.ledger_seq DESC
LIMIT ?4
`, arguments[:4:4])
	result.Error = query.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(query.Value.Close)
	var values []protocol.TokenActivityEvent
	for query.Value.Next() {
		var event protocol.TokenActivityEvent
		result.Error = tokenActivityReadEvent(query.Value, &event)
		if result.Error != nil {
			return result
		}
		values = append(values, event)
	}
	result.Value = values
	result.Error = query.Value.Err()
	return result
}
