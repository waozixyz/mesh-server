package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/date"
	"mesh/internal/dbutil"
)

type PayloadWriteResult struct {
	Version int64
	Error   error
}

type PayloadsResult struct {
	Value     []EncryptedPayload
	Truncated bool
	Error     error
}

type PayloadBytesResult struct {
	Value int64
	Error error
}

type EncryptedPayloadPruneResult struct {
	Deleted int64
}

type PayloadPruneOutcome struct {
	Value EncryptedPayloadPruneResult
	Error error
}

func encryptedPayloadsReadPayloads(rows *sql.Rows, failIncomplete bool) PayloadsResult {
	var result PayloadsResult
	values := make([]EncryptedPayload, 0)
	for rows.Next() {
		var item EncryptedPayload
		payload := ""
		destinations := []any{&item.ID, &item.ClientID, &payload, &item.CreatedAt, &item.ServerVersion}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		item.Payload = json.RawMessage([]byte(payload))
		values = append(values, item)
	}
	result.Error = rows.Err()
	if failIncomplete && result.Error != nil {
		return result
	}
	result.Value = values
	return result
}

func encryptedPayloadsStore(database *sql.DB, ctx context.Context, userID string, clientID string, payload []byte, missingUser error) PayloadWriteResult {
	var result PayloadWriteResult
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	result.Error = authn.AccountStateTouch(transaction, ctx, userID, missingUser)
	if result.Error != nil {
		return result
	}
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	arguments := [5]any{userID, clientID, string(payload), version.Value, date.CanonicalNow()}
	written := dbutil.ExecTx(transaction, ctx, `
INSERT INTO server_encrypted_payloads(user_id_hash,client_id,payload_json,server_version,created_at)
VALUES(?1,?2,?3,?4,?5)`, arguments[:5:5])
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	result.Version = version.Value
	result.Error = transaction.Commit()
	return result
}

func encryptedPayloadsSince(database *sql.DB, ctx context.Context, userID string, sinceVersion int64, limit int) PayloadsResult {
	var result PayloadsResult
	queryLimit := limit
	limitClause := ""
	if queryLimit > 0 {
		queryLimit += 1
		limitClause = " LIMIT ?3"
	}
	var parts [2]string
	parts[0] = `
SELECT id,client_id,payload_json,created_at,server_version
FROM server_encrypted_payloads
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,id`
	parts[1] = limitClause
	query := strings.Join(parts[:2:2], "")
	var queried dbutil.QueryResult
	if queryLimit > 0 {
		arguments := []any{userID, sinceVersion, queryLimit}
		queried = dbutil.Query(database, ctx, query, arguments)
	} else {
		arguments := []any{userID, sinceVersion}
		queried = dbutil.Query(database, ctx, query, arguments)
	}
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	result = encryptedPayloadsReadPayloads(rows, true)
	if result.Error != nil {
		return result
	}
	if limit > 0 && int64(len(result.Value)) > int64(limit) {
		result.Truncated = true
		result.Value = result.Value[:][0:limit:limit]
	}
	return result
}

func encryptedPayloadsRecent(database *sql.DB, ctx context.Context, userID string, limit int) PayloadsResult {
	var result PayloadsResult
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	arguments := [2]any{userID, limit}
	queried := dbutil.Query(database, ctx, `
SELECT id,client_id,payload_json,created_at,server_version
FROM server_encrypted_payloads
WHERE user_id_hash=?1
ORDER BY id DESC
LIMIT ?2`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	return encryptedPayloadsReadPayloads(rows, false)
}

func encryptedPayloadsBytes(database *sql.DB, ctx context.Context, userID string) PayloadBytesResult {
	var result PayloadBytesResult
	var total sql.NullInt64
	arguments := [1]any{userID}
	destinations := [1]any{&total}
	row := database.QueryRowContext(ctx, "\nSELECT SUM(LENGTH(payload_json))\nFROM server_encrypted_payloads\nWHERE user_id_hash=?1", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if result.Error == nil && total.Valid {
		result.Value = total.Int64
	}
	return result
}

func encryptedPayloadsPrune(database *sql.DB, ctx context.Context, userID string, maxAge time.Duration, maxBytes int64) PayloadPruneOutcome {
	var result PayloadPruneOutcome
	if int64(maxAge) <= 0 && maxBytes <= 0 {
		return result
	}
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	if int64(maxAge) > 0 {
		cutoff := date.CanonicalTimestamp(time.Now().UTC().Add(time.Duration((0 - int64(maxAge)))))
		arguments := []any{userID, cutoff}
		deleted := dbutil.ExecTx(transaction, ctx, "\nDELETE FROM server_encrypted_payloads\nWHERE user_id_hash=?1 AND created_at<?2", arguments)
		result.Error = deleted.Error
		if result.Error != nil {
			return result
		}
		affected := dbutil.RowsAffected(deleted.Value)
		result.Value.Deleted += affected.Value
	}
	if maxBytes > 0 {
		arguments := [1]any{userID}
		for {
			var total sql.NullInt64
			destinations := [1]any{&total}
			row := transaction.QueryRowContext(ctx, "\nSELECT SUM(LENGTH(payload_json))\nFROM server_encrypted_payloads\nWHERE user_id_hash=?1", arguments[:1:1]...)
			result.Error = row.Scan(destinations[:1:1]...)
			if result.Error != nil {
				return result
			}
			if !total.Valid || total.Int64 <= maxBytes {
				break
			}
			deleted := dbutil.ExecTx(transaction, ctx, `
DELETE FROM server_encrypted_payloads
WHERE id=(
	SELECT id
	FROM server_encrypted_payloads
	WHERE user_id_hash=?1
	ORDER BY server_version,id
	LIMIT 1
)`, arguments[:1:1])
			result.Error = deleted.Error
			if result.Error != nil {
				return result
			}
			affected := dbutil.RowsAffected(deleted.Value)
			if affected.Value == 0 {
				break
			}
			result.Value.Deleted += affected.Value
		}
	}
	result.Error = transaction.Commit()
	return result
}
