package main

import "database/sql"

type LegacyClientsResult struct {
	Value []string
	Error Error
}

type LegacyWritePolicyResult struct {
	Required bool
	Epoch    int64
	Error    Error
}

type SyncCompactionResult struct {
	Compacted bool
	Through   int64
	Error     Error
}

type ClientClockFloor = sql.NullInt64

func syncClientsFloorValid(Value ClientClockFloor) bool {
	return Value.Valid
}

func syncClientsFloorValue(Value ClientClockFloor) int64 {
	return Value.Int64
}

const LegacyWriteWindow = 15552000000000000
const ClientActiveRetention = 7776000000000000

func syncClientsRecordLogin(database *Database, context Context, userID string, clientID string) Error {
	arguments := [3]any{userID, clientID, timestampCanonicalNow()}
	written := sqlExec(database, context, `
INSERT INTO server_clients(user_id_hash,client_id,last_seen_at,last_login_at)
VALUES(?1,?2,?3,?3)
ON CONFLICT(user_id_hash,client_id) DO UPDATE SET
	last_seen_at=excluded.last_seen_at,
	last_login_at=excluded.last_login_at`, arguments[:3:3])
	return written.Error
}

func syncClientsRecordSync(database *Database, context Context, userID string, clientID string, sinceVersion int64, serverVersion int64, protocolVersion int, clientClock int64) Error {
	arguments := [7]any{userID, clientID, timestampCanonicalNow(), sinceVersion, serverVersion, protocolVersion, clientClock}
	written := sqlExec(database, context, `
INSERT INTO server_clients(user_id_hash,client_id,last_seen_at,last_sync_at,last_since_server_version,last_seen_server_version,protocol_version,last_client_clock)
VALUES(?1,?2,?3,?3,?4,?5,?6,?7)
ON CONFLICT(user_id_hash,client_id) DO UPDATE SET
	last_seen_at=excluded.last_seen_at,
	last_sync_at=excluded.last_sync_at,
	last_since_server_version=excluded.last_since_server_version,
	last_seen_server_version=excluded.last_seen_server_version,
	protocol_version=excluded.protocol_version,
	last_client_clock=excluded.last_client_clock`, arguments[:7:7])
	return written.Error
}

func syncClientsLegacy(database *Database, context Context, userID string, minimum int) LegacyClientsResult {
	var result LegacyClientsResult
	arguments := [2]any{userID, minimum}
	queried := sqlQuery(database, context, `
SELECT client_id
FROM server_clients
WHERE user_id_hash=?1 AND protocol_version<?2
ORDER BY last_seen_at DESC,client_id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	values := make([]string, 0)
	for sqlNext(rows) {
		id := ""
		destinations := []any{&id}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, id)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}

func syncClientsLegacyWritePolicy(database *Database, context Context, userID string) LegacyWritePolicyResult {
	var result LegacyWritePolicyResult
	cutoff := timestampCanonicalTimestamp(timeAdd(timeNow(), Duration(-15552000000000000)))
	arguments := [3]any{userID, 6, cutoff}
	var latest NullString
	destinations := [1]any{&latest}
	row := sqlQueryRow(database, context, `
SELECT MAX(last_sync_at)
FROM server_clients
WHERE user_id_hash=?1 AND protocol_version<?2 AND last_sync_at>=?3`, arguments[:3:3])
	result.Error = sqlScanRow(row, destinations[:1:1])
	if result.Error != nil {
		return result
	}
	if !sqlNullStringValid(latest) || sqlNullStringValue(latest) == "" {
		return result
	}
	parsed := timeParse("2006-01-02T15:04:05.000000000Z07:00", sqlNullStringValue(latest))
	result.Error = parsed.Error
	if result.Error == nil {
		result.Required = true
		result.Epoch = timeUnix(parsed.Value)
	}
	return result
}

func syncClientsCompacted(database *Database, context Context, userID string, clientClock int64) SyncCompactionResult {
	var result SyncCompactionResult
	arguments := [1]any{userID}
	var through int64 = 0
	destinations := [1]any{&through}
	row := sqlQueryRow(database, context, "\nSELECT compacted_through_version\nFROM server_sync_compaction\nWHERE user_id_hash=?1", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		return result
	}
	result.Through = through
	result.Compacted = through > 0 && clientClock < through
	return result
}

func syncClientsCompact(database *Database, context Context, userID string) Error {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	current := accountStateCurrentVersionTx(transaction, context, userID)
	if current.Error != nil {
		return current.Error
	}
	if current.Value <= 0 {
		return sqlCommit(transaction)
	}
	cutoff := timestampCanonicalTimestamp(timeAdd(timeUTC(timeNow()), Duration(-7776000000000000)))
	arguments := [2]any{userID, cutoff}
	var floor ClientClockFloor
	destinations := [1]any{&floor}
	row := sqlQueryRowTx(transaction, context, `
SELECT MIN(last_client_clock)
FROM server_clients
WHERE user_id_hash=?1
  AND protocol_version>=2
	AND last_client_clock>0
	AND last_seen_at>=?2`, arguments[:2:2])
	err := sqlScanRow(row, destinations[:1:1])
	if err != nil {
		return err
	}
	if !syncClientsFloorValid(floor) || syncClientsFloorValue(floor) <= 0 {
		return sqlCommit(transaction)
	}
	through := syncClientsFloorValue(floor)
	if through > current.Value {
		through = current.Value
	}
	values := []any{userID, through}
	deleted := sqlExecTx(transaction, context, "\nDELETE FROM server_sync_ops\nWHERE user_id_hash=?1 AND server_version<=?2", values)
	if deleted.Error != nil {
		return deleted.Error
	}
	updated := sqlExecTx(transaction, context, `
INSERT INTO server_sync_compaction(user_id_hash,compacted_through_version,updated_at)
VALUES(?1,?2,CURRENT_TIMESTAMP)
ON CONFLICT(user_id_hash) DO UPDATE SET
	compacted_through_version=MAX(server_sync_compaction.compacted_through_version,excluded.compacted_through_version),
	updated_at=CURRENT_TIMESTAMP`, values[:2:2])
	if updated.Error != nil {
		return updated.Error
	}
	return sqlCommit(transaction)
}
