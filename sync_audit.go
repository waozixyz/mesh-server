package main

type SyncAuditResult struct {
	Value []SyncAuditEntry
	Error Error
}

type SyncLogsResult struct {
	Value []SyncLog
	Error Error
}

func syncAuditBoolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func syncAuditRecord(database *Database, context Context, entry SyncAuditEntry) Error {
	encoded := jsonMarshal(entry.Applied)
	if encoded.Error != nil {
		return encoded.Error
	}
	arguments := [13]any{entry.UserIDHash, entry.ClientID, entry.AppID, entry.ProtocolVersion, entry.SinceServerVersion, entry.ClientClock, entry.ServerVersion, string(encoded.Value), entry.RemoteOps, syncAuditBoolInt(entry.FullSnapshotRequired), entry.SnapshotReason, syncAuditBoolInt(entry.EncryptedPayload), entry.EncryptedPayloadBytes}
	written := sqlExec(database, context, `
INSERT INTO server_sync_audit(
	user_id_hash,client_id,app_id,protocol_version,since_server_version,client_clock,
	server_version,applied_json,remote_ops,full_snapshot_required,snapshot_reason,
	encrypted_payload,encrypted_payload_bytes)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)`, arguments[:13:13])
	return written.Error
}

func syncAuditRecent(database *Database, context Context, userID string, limit int) SyncAuditResult {
	var result SyncAuditResult
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	arguments := [2]any{userID, limit}
	queried := sqlQuery(database, context, `
SELECT id,user_id_hash,client_id,app_id,protocol_version,since_server_version,client_clock,
       server_version,applied_json,remote_ops,full_snapshot_required,snapshot_reason,
       encrypted_payload,encrypted_payload_bytes,created_at
FROM server_sync_audit
WHERE user_id_hash=?1
ORDER BY id DESC
LIMIT ?2`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	values := make([]SyncAuditEntry, 0)
	for sqlNext(rows) {
		var item SyncAuditEntry
		applied := ""
		var fullSnapshot = 0
		var encryptedPayload = 0
		destinations := []any{&item.ID, &item.UserIDHash, &item.ClientID, &item.AppID, &item.ProtocolVersion, &item.SinceServerVersion, &item.ClientClock, &item.ServerVersion, &applied, &item.RemoteOps, &fullSnapshot, &item.SnapshotReason, &encryptedPayload, &item.EncryptedPayloadBytes, &item.CreatedAt}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		jsonUnmarshal([]byte(applied), &item.Applied)
		item.FullSnapshotRequired = fullSnapshot != 0
		item.EncryptedPayload = encryptedPayload != 0
		values = append(values, item)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}

func syncAuditLogs(database *Database, context Context, userID string, sinceVersion int64) SyncLogsResult {
	var result SyncLogsResult
	arguments := [2]any{userID, sinceVersion}
	queried := sqlQuery(database, context, `
SELECT server_version,entity_type,entity_id,local_date,op_type,payload_json,created_at
FROM server_sync_ops
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,client_id,seq,op_id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	values := make([]SyncLog, 0)
	for sqlNext(rows) {
		var item SyncLog
		payload := ""
		destinations := []any{&item.ServerVersion, &item.EntityType, &item.EntityID, &item.LocalDate, &item.OpType, &payload, &item.CreatedAt}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		item.Kind = "op"
		if payload != "" {
			item.Payload = RawJSON([]byte(payload))
		}
		values = append(values, item)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}

func syncAuditDeletes(database *Database, context Context, userID string, sinceVersion int64) SyncLogsResult {
	var result SyncLogsResult
	logs := syncAuditLogs(database, context, userID, sinceVersion)
	result.Error = logs.Error
	if result.Error != nil {
		return result
	}
	result.Value = make([]SyncLog, 0)
	for _, item := range logs.Value {
		if item.OpType == "delete" {
			item.Kind = "delete"
			result.Value = append(result.Value, item)
		}
	}
	return result
}
