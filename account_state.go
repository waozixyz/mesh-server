package main

type accountStateExecResult struct {
	Value Result
	Error Error
}

type TombstoneResult struct {
	Value bool
	Error Error
}

type accountStateVersionResult struct {
	Value int64
	Error Error
}

func accountStateUpdateSeen(Transaction *SQLTransaction, Context Context, Query string, UserID string, Seen string) accountStateExecResult {
	var result accountStateExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, UserID, Seen)
	return result
}

func accountStateEnsureSync(Transaction *SQLTransaction, Context Context, Query string, UserID string) accountStateExecResult {
	var result accountStateExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, UserID)
	return result
}

func accountStateCurrentVersion(database *Database, context Context, userID string) accountStateVersionResult {
	var result accountStateVersionResult
	arguments := []any{userID}
	row := sqlQueryRow(database, context, "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1", arguments)
	result.Error = row.Scan(&result.Value)
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Value = 0
		result.Error = nil
	}
	return result
}

func accountStateCurrentVersionTx(transaction *SQLTransaction, context Context, userID string) accountStateVersionResult {
	var result accountStateVersionResult
	row := transaction.QueryRowContext(context, "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1", userID)
	result.Error = row.Scan(&result.Value)
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Value = 0
		result.Error = nil
	}
	return result
}

func accountStateNextVersion(transaction *SQLTransaction, context Context, userID string) accountStateVersionResult {
	var result accountStateVersionResult
	inserted := accountStateEnsureSync(transaction, context, "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)", userID)
	result.Error = inserted.Error
	if result.Error != nil {
		return result
	}
	updated := accountStateEnsureSync(transaction, context, "UPDATE server_sync_state SET server_version=server_version+1 WHERE user_id_hash=?1", userID)
	result.Error = updated.Error
	if result.Error != nil {
		return result
	}
	row := transaction.QueryRowContext(context, "SELECT server_version FROM server_sync_state WHERE user_id_hash=?1", userID)
	result.Error = row.Scan(&result.Value)
	return result
}

func accountStateAffected(value Result) int {
	affected := sqlRowsAffected(value)
	if affected.Error != nil {
		return 0
	}
	return int(affected.Value)
}

func accountStateTombstoned(database *Database, context Context, userID string) TombstoneResult {
	var result TombstoneResult
	var count = 0
	row := database.QueryRowContext(context, "SELECT EXISTS(SELECT 1 FROM server_account_tombstones WHERE user_id_hash=?1)", userID)
	result.Error = row.Scan(&count)
	result.Value = count != 0
	return result
}

func accountStateTouch(transaction *SQLTransaction, context Context, userID string, missingUser Error) Error {
	updated := accountStateUpdateSeen(transaction, context, "UPDATE server_users SET last_seen_at=?2 WHERE user_id_hash=?1", userID, timestampCanonicalNow())
	if updated.Error != nil {
		return updated.Error
	}
	affected := sqlRowsAffected(updated.Value)
	if affected.Error != nil || int(affected.Value) == 0 {
		return missingUser
	}
	inserted := accountStateEnsureSync(transaction, context, "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)", userID)
	return inserted.Error
}

func accountStateUpsert(transaction *SQLTransaction, context Context, userID string, publicKey []byte) Error {
	var arguments [3]any
	arguments[0] = userID
	arguments[1] = publicKey
	arguments[2] = timestampCanonicalNow()
	updated := sqlExecTx(transaction, context, "INSERT INTO server_users(user_id_hash,public_key) VALUES(?1,?2) ON CONFLICT(user_id_hash) DO UPDATE SET last_seen_at=?3", arguments[:3:3])
	if updated.Error != nil {
		return updated.Error
	}
	inserted := accountStateEnsureSync(transaction, context, "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)", userID)
	return inserted.Error
}

func accountStateRegister(database *Database, context Context, userID string, publicKey []byte) Error {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	defer ignoreCleanupError(opened.Value.Rollback)
	var arguments [1]any
	arguments[0] = userID
	removed := sqlExecTx(opened.Value, context, "DELETE FROM server_account_tombstones WHERE user_id_hash=?1", arguments[:1:1])
	if removed.Error != nil {
		return removed.Error
	}
	err := accountStateUpsert(opened.Value, context, userID, publicKey)
	if err != nil {
		return err
	}
	return sqlCommit(opened.Value)
}

func accountStateDelete(database *Database, context Context, userID string) Error {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	defer ignoreCleanupError(opened.Value.Rollback)
	err := accountStateDeleteTx(opened.Value, context, userID)
	if err != nil {
		return err
	}
	return sqlCommit(opened.Value)
}

func accountStateDeleteTx(transaction *SQLTransaction, context Context, userID string) Error {
	arguments := [1]any{userID}
	tombstone := sqlExecTx(transaction, context, `
INSERT INTO server_account_tombstones(user_id_hash,deleted_at)
VALUES(?1,CURRENT_TIMESTAMP)
ON CONFLICT(user_id_hash) DO UPDATE SET deleted_at=CURRENT_TIMESTAMP`, arguments[:1:1])
	if tombstone.Error != nil {
		return tombstone.Error
	}
	disabled := sqlExecTx(transaction, context, `
UPDATE monero_account_addresses SET disabled_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND disabled_at=''`, arguments[:1:1])
	if disabled.Error != nil {
		return disabled.Error
	}
	usage := sqlExecTx(transaction, context, "DELETE FROM server_chat_usage WHERE account_id=?1", arguments[:1:1])
	if usage.Error != nil {
		return usage.Error
	}
	backup := sqlExecTx(transaction, context, "DELETE FROM server_account_backups WHERE user_id_hash=?1", arguments[:1:1])
	if backup.Error != nil {
		return backup.Error
	}
	passkeys := sqlExecTx(transaction, context, "DELETE FROM server_account_passkeys WHERE user_id_hash=?1", arguments[:1:1])
	if passkeys.Error != nil {
		return passkeys.Error
	}
	google := sqlExecTx(transaction, context, "DELETE FROM server_account_google WHERE user_id_hash=?1", arguments[:1:1])
	if google.Error != nil {
		return google.Error
	}
	deleted := sqlExecTx(transaction, context, "DELETE FROM server_users WHERE user_id_hash=?1", arguments[:1:1])
	return deleted.Error
}
