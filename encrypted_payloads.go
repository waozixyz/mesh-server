package main

import (
	"database/sql"
	"strings"
)

type PayloadWriteResult struct {
	Version int64
	Error   Error
}

type PayloadsResult struct {
	Value     []EncryptedPayload
	Truncated bool
	Error     Error
}

type PayloadBytesResult struct {
	Value int64
	Error Error
}

type EncryptedPayloadPruneResult struct {
	Deleted int64
}

type PayloadPruneOutcome struct {
	Value EncryptedPayloadPruneResult
	Error Error
}

type PayloadByteTotal = sql.NullInt64

func encryptedPayloadsTotalValid(Value PayloadByteTotal) bool {
	return Value.Valid
}

func encryptedPayloadsTotalValue(Value PayloadByteTotal) int64 {
	return Value.Int64
}

func encryptedPayloadsReadPayloads(rows *Rows, failIncomplete bool) PayloadsResult {
	var result PayloadsResult
	values := make([]EncryptedPayload, 0)
	for sqlNext(rows) {
		var item EncryptedPayload
		payload := ""
		destinations := []any{&item.ID, &item.ClientID, &payload, &item.CreatedAt, &item.ServerVersion}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		item.Payload = RawJSON([]byte(payload))
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	if failIncomplete && result.Error != nil {
		return result
	}
	result.Value = values
	return result
}

func encryptedPayloadsStore(database *Database, context Context, userID string, clientID string, payload []byte, missingUser Error) PayloadWriteResult {
	var result PayloadWriteResult
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	result.Error = accountStateTouch(transaction, context, userID, missingUser)
	if result.Error != nil {
		return result
	}
	version := accountStateNextVersion(transaction, context, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	arguments := [5]any{userID, clientID, string(payload), version.Value, timestampCanonicalNow()}
	written := sqlExecTx(transaction, context, `
INSERT INTO server_encrypted_payloads(user_id_hash,client_id,payload_json,server_version,created_at)
VALUES(?1,?2,?3,?4,?5)`, arguments[:5:5])
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	result.Version = version.Value
	result.Error = sqlCommit(transaction)
	return result
}

func encryptedPayloadsSince(database *Database, context Context, userID string, sinceVersion int64, limit int) PayloadsResult {
	var result PayloadsResult
	queryLimit := limit
	limitClause := ""
	if queryLimit > 0 {
		queryLimit += 1
		limitClause = " LIMIT ?3"
	}
	var value_0 [2]string
	value_0[0] = `
SELECT id,client_id,payload_json,created_at,server_version
FROM server_encrypted_payloads
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,id`
	value_0[1] = limitClause
	parts := value_0
	query := strings.Join(parts[:2:2], "")
	var queried QueryResult
	if queryLimit > 0 {
		arguments := []any{userID, sinceVersion, queryLimit}
		queried = sqlQuery(database, context, query, arguments)
	} else {
		arguments := []any{userID, sinceVersion}
		queried = sqlQuery(database, context, query, arguments)
	}
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	result = encryptedPayloadsReadPayloads(rows, true)
	if result.Error != nil {
		return result
	}
	if limit > 0 && int64(len(result.Value)) > int64(limit) {
		result.Truncated = true
		value_6 := &result.Value
		value_7 := result.Value[:]
		(*value_6) = value_7[0:limit:limit]
	}
	return result
}

func encryptedPayloadsRecent(database *Database, context Context, userID string, limit int) PayloadsResult {
	var result PayloadsResult
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	arguments := [2]any{userID, limit}
	queried := sqlQuery(database, context, `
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
	defer ignoreCleanupError(rows.Close)
	return encryptedPayloadsReadPayloads(rows, false)
}

func encryptedPayloadsBytes(database *Database, context Context, userID string) PayloadBytesResult {
	var result PayloadBytesResult
	var total PayloadByteTotal
	arguments := [1]any{userID}
	destinations := [1]any{&total}
	row := sqlQueryRow(database, context, "\nSELECT SUM(LENGTH(payload_json))\nFROM server_encrypted_payloads\nWHERE user_id_hash=?1", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	if result.Error == nil && encryptedPayloadsTotalValid(total) {
		result.Value = encryptedPayloadsTotalValue(total)
	}
	return result
}

func encryptedPayloadsPrune(database *Database, context Context, userID string, maxAge Duration, maxBytes int64) PayloadPruneOutcome {
	var result PayloadPruneOutcome
	if int64(maxAge) <= 0 && maxBytes <= 0 {
		return result
	}
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	if int64(maxAge) > 0 {
		cutoff := timestampCanonicalTimestamp(timeAdd(timeUTC(timeNow()), Duration((0 - int64(maxAge)))))
		arguments := []any{userID, cutoff}
		deleted := sqlExecTx(transaction, context, "\nDELETE FROM server_encrypted_payloads\nWHERE user_id_hash=?1 AND created_at<?2", arguments)
		result.Error = deleted.Error
		if result.Error != nil {
			return result
		}
		affected := sqlRowsAffected(deleted.Value)
		result.Value.Deleted += affected.Value
	}
	if maxBytes > 0 {
		arguments := [1]any{userID}
		for {
			var total PayloadByteTotal
			destinations := [1]any{&total}
			row := sqlQueryRowTx(transaction, context, "\nSELECT SUM(LENGTH(payload_json))\nFROM server_encrypted_payloads\nWHERE user_id_hash=?1", arguments[:1:1])
			result.Error = sqlScanRow(row, destinations[:1:1])
			if result.Error != nil {
				return result
			}
			if !encryptedPayloadsTotalValid(total) || encryptedPayloadsTotalValue(total) <= maxBytes {
				break
			}
			deleted := sqlExecTx(transaction, context, `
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
			affected := sqlRowsAffected(deleted.Value)
			if affected.Value == 0 {
				break
			}
			result.Value.Deleted += affected.Value
		}
	}
	result.Error = sqlCommit(transaction)
	return result
}
