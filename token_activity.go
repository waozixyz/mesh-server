package main

type ActivityResult struct {
	Value []TokenActivityEvent
	Error Error
}

func tokenActivityIntegerValid(Value SqlNullInt64) bool {
	return Value.Valid
}

func tokenActivityIntegerValue(Value SqlNullInt64) int64 {
	return Value.Int64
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

func tokenActivityReadEvent(rows *Rows, event *TokenActivityEvent) Error {
	var txID NullString
	var atomic SqlNullInt64
	var cents SqlNullInt64
	var updatedAt SqlNullInt64
	var sources NullString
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
	err := sqlScanRows(rows, destinations[:13:13])
	if err != nil {
		return err
	}
	if sqlNullStringValid(txID) {
		var paid TokenActivityMonero
		paid.TxID = sqlNullStringValue(txID)
		if tokenActivityIntegerValid(atomic) {
			paid.AmountAtomic = tokenActivityIntegerValue(atomic)
		}
		if tokenActivityIntegerValid(cents) {
			paid.UsdCents = tokenActivityIntegerValue(cents)
		}
		if tokenActivityIntegerValid(updatedAt) {
			paid.UsdUpdatedAt = tokenActivityIntegerValue(updatedAt)
		}
		if sqlNullStringValid(sources) {
			paid.UsdSources = sqlNullStringValue(sources)
		}
		event.Monero = &paid
	}
	return nil
}

func tokenActivityList(database *Database, context Context, accountID string, assetID string, before int64, limit int) ActivityResult {
	var result ActivityResult
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var arguments [4]any
	arguments[0] = accountID
	arguments[1] = assetID
	arguments[2] = before
	arguments[3] = limit
	query := sqlQuery(database, context, `SELECT l.receipt_id,l.event_type,l.app_id,l.amount_delta,l.ledger_seq,l.created_at,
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
	defer ignoreCleanupError(query.Value.Close)
	var values []TokenActivityEvent
	for sqlNext(query.Value) {
		var event TokenActivityEvent
		result.Error = tokenActivityReadEvent(query.Value, &event)
		if result.Error != nil {
			return result
		}
		values = append(values, event)
	}
	result.Value = values
	result.Error = sqlRowsError(query.Value)
	return result
}
