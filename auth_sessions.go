package main

import (
	"crypto/sha256"
	"encoding/hex"
)

type SessionAuthorizationResult struct {
	Value     bool
	Bootstrap bool
	Error     Error
}

type LegacyAccountResult struct {
	Value        bool
	Started      string
	AccountFound bool
	Error        Error
}

type LegacyWindowResult struct {
	Deadline Time
	Started  string
	Error    Error
}

func authSessionsBearerHash(bearer string) string {
	digest := sha256.Sum256([]byte(bearer))
	return hex.EncodeToString(digest[:32:32])
}

func authSessionsInitialize(database *Database, context Context, legacyTTL Duration) Error {
	err := authSessionsEnsureSchema(database, context)
	if err != nil {
		return err
	}
	arguments := []any{"legacy_v1_started"}
	started := sqlExec(database, context, "INSERT OR IGNORE INTO server_auth_settings(name,value) VALUES(?1,CURRENT_TIMESTAMP)", arguments)
	if started.Error != nil {
		return started.Error
	}
	deadline := timestampCanonicalTimestamp(timeAdd(timeNow(), legacyTTL))
	deadlineArguments := []any{"legacy_v1_deadline", deadline}
	deadlineWritten := sqlExec(database, context, "INSERT OR IGNORE INTO server_auth_settings(name,value) VALUES(?1,?2)", deadlineArguments)
	return deadlineWritten.Error
}

func authSessionsEnsureSchema(database *Database, context Context) Error {
	var empty []any
	schema := sqlExec(database, context, `CREATE TABLE IF NOT EXISTS server_auth_settings (
 name TEXT PRIMARY KEY,
 value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS server_auth_sessions (
 token_hash TEXT PRIMARY KEY,
 user_id_hash TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 session_id TEXT NOT NULL UNIQUE,
 client_id TEXT NOT NULL DEFAULT '',
 issued_at INTEGER NOT NULL,
 expires_at INTEGER NOT NULL,
 created_at TEXT NOT NULL,
 revoked_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS server_auth_sessions_device
ON server_auth_sessions(user_id_hash,client_id,revoked_at,expires_at);
CREATE TABLE IF NOT EXISTS server_auth_legacy_revocations (
 account_id TEXT PRIMARY KEY,
 invalidated_at TEXT NOT NULL
);
`, empty[:len(empty):len(empty)])
	return schema.Error
}

func authSessionsRecordIssued(database *Database, context Context, secret []byte, bearer string, clientID string) Error {
	metadata := tokenInspectAuthToken(secret, bearer)
	if metadata.Error != "" || metadata.Value.Version != "v2" || !identityValidClientID(clientID) {
		return errorsNew("invalid bearer session")
	}
	return authSessionsInsertSession(database, context, metadata.Value, authSessionsBearerHash(bearer), clientID)
}

func authSessionsAuthorizeBearer(database *Database, context Context, secret []byte, bearer string, userID string, now int64) SessionAuthorizationResult {
	var result SessionAuthorizationResult
	schemaError := authSessionsEnsureSchema(database, context)
	if schemaError != nil {
		result.Error = schemaError
		return result
	}
	metadata := tokenInspectAuthToken(secret, bearer)
	if metadata.Error != "" || metadata.Value.UserID != userID {
		result.Value = false
		return result
	}
	if metadata.Value.Version == "v1" {
		window := authSessionsLegacyWindow(database, context)
		if window.Error != nil {
			result.Error = window.Error
			return result
		}
		if now > timeUnix(window.Deadline) {
			return result
		}
		legacy := authSessionsAccountCreatedBeforeMigration(database, context, userID)
		if legacy.Error != nil {
			result.Error = legacy.Error
			return result
		}
		if authSessionsLegacyRevoked(database, context, userID) {
			return result
		}
		if !legacy.Value {
			if !legacy.AccountFound {
				result.Bootstrap = true
				result.Value = true
			}
			return result
		}
		legacyMetadata := metadata.Value
		legacyMetadata.SessionID = authSessionsBearerHash(bearer)
		existing := authSessionsSessionActive(database, context, userID, legacyMetadata.SessionID, now)
		if existing.Error != nil {
			result.Error = existing.Error
			return result
		}
		if existing.Value {
			result.Value = true
			return result
		}
		result.Error = authSessionsInsertSession(database, context, legacyMetadata, legacyMetadata.SessionID, "")
		if result.Error != nil {
			return result
		}
		active := authSessionsSessionActive(database, context, userID, legacyMetadata.SessionID, now)
		result.Error = active.Error
		result.Value = active.Value
		return result
	}
	existing := authSessionsSessionActive(database, context, userID, authSessionsBearerHash(bearer), now)
	if existing.Error != nil {
		result.Error = existing.Error
		return result
	}
	result.Value = existing.Value
	return result
}

func authSessionsBearerSessionActive(database *Database, context Context, bearer string, userID string, now int64) bool {
	active := authSessionsSessionActive(database, context, userID, authSessionsBearerHash(bearer), now)
	return active.Error == nil && active.Value
}

func authSessionsRevokeBearer(database *Database, context Context, userID string, bearer string) Error {
	arguments := [2]any{userID, authSessionsBearerHash(bearer)}
	revoked := sqlExec(database, context, `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND token_hash=?2 AND revoked_at=''
`, arguments[:2:2])
	if revoked.Error != nil {
		return revoked.Error
	}
	affected := sqlRowsAffected(revoked.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value == 0 {
		return sqlNoRows()
	}
	return nil
}

func authSessionsRevokeSession(database *Database, context Context, userID string, sessionID string) Error {
	if !identityValidClientID(sessionID) || len(sessionID) != 64 || !codecIsHex(sessionID) {
		return errorsNew("invalid bearer session")
	}
	arguments := [2]any{userID, sessionID}
	revoked := sqlExec(database, context, `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND session_id=?2 AND revoked_at=''
`, arguments[:2:2])
	if revoked.Error != nil {
		return revoked.Error
	}
	affected := sqlRowsAffected(revoked.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value == 0 {
		return sqlNoRows()
	}
	return nil
}

func authSessionsRevokeDeviceTx(transaction *SQLTransaction, context Context, accountID string, clientID string) Error {
	arguments := [2]any{accountID, clientID}
	revoked := sqlExecTx(transaction, context, `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND client_id=?2 AND revoked_at=''
`, arguments[:2:2])
	return revoked.Error
}

func authSessionsRevokeLegacyTx(transaction *SQLTransaction, context Context, accountID string) Error {
	arguments := []any{accountID, timestampCanonicalNow()}
	revoked := sqlExecTx(transaction, context, "INSERT OR IGNORE INTO server_auth_legacy_revocations(account_id,invalidated_at) VALUES(?1,?2)", arguments)
	return revoked.Error
}

func authSessionsLegacyRevoked(database *Database, context Context, accountID string) bool {
	arguments := [1]any{accountID}
	exists := false
	destinations := [1]any{&exists}
	err := sqlScanRow(sqlQueryRow(database, context, "SELECT EXISTS(SELECT 1 FROM server_auth_legacy_revocations WHERE account_id=?1)", arguments[:1:1]),
		destinations[:1:1])
	return err == nil && exists
}

func authSessionsInsertSession(database *Database, context Context, metadata AuthTokenMetadata, tokenHash string, clientID string) Error {
	arguments := [7]any{tokenHash, metadata.UserID, metadata.SessionID, clientID, metadata.IssuedAt, metadata.ExpiresAt, timestampCanonicalNow()}
	inserted := sqlExec(database, context, `INSERT INTO server_auth_sessions(token_hash,user_id_hash,session_id,client_id,issued_at,expires_at,created_at)
VALUES(?1,?2,?3,?4,?5,?6,?7)
ON CONFLICT(token_hash) DO NOTHING
`, arguments[:7:7])
	return inserted.Error
}

func authSessionsSessionActive(database *Database, context Context, userID string, tokenHash string, now int64) SessionAuthorizationResult {
	var result SessionAuthorizationResult
	arguments := [3]any{tokenHash, userID, now}
	active := false
	destinations := [1]any{&active}
	result.Error = sqlScanRow(sqlQueryRow(database, context, `SELECT EXISTS(
 SELECT 1 FROM server_auth_sessions
 WHERE token_hash=?1 AND user_id_hash=?2 AND revoked_at='' AND expires_at>=?3
)
`, arguments[:3:3]),
		destinations[:1:1])
	result.Value = result.Error == nil && active
	return result
}

func authSessionsAccountCreatedBeforeMigration(database *Database, context Context, userID string) LegacyAccountResult {
	var result LegacyAccountResult
	arguments := [1]any{userID}
	createdAt := ""
	startedAt := ""
	destinations := [2]any{&createdAt, &startedAt}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT u.created_at,s.value FROM server_users u,server_auth_settings s WHERE u.user_id_hash=?1 AND s.name='legacy_v1_started'", arguments[:1:1]),
		destinations[:2:2])
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		return result
	}
	created := timestampParseTimestamp(createdAt)
	started := timestampParseTimestamp(startedAt)
	if !created.Valid || !started.Valid {
		result.Error = errorsNew("invalid bearer migration time")
		return result
	}
	result.AccountFound = true
	result.Value = timeAfter(started.Value, created.Value)
	result.Started = startedAt
	return result
}

func authSessionsLegacyWindow(database *Database, context Context) LegacyWindowResult {
	var result LegacyWindowResult
	arguments := [1]any{"legacy_v1_deadline"}
	value := ""
	destinations := [1]any{&value}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT value FROM server_auth_settings WHERE name=?1", arguments[:1:1]),
		destinations[:1:1])
	if result.Error != nil {
		return result
	}
	parsed := timestampParseTimestamp(value)
	if !parsed.Valid {
		result.Error = errorsNew("invalid legacy bearer deadline")
		return result
	}
	result.Deadline = parsed.Value
	result.Started = authSessionsMigrationStarted(database, context)
	return result
}

func authSessionsMigrationStarted(database *Database, context Context) string {
	arguments := [1]any{"legacy_v1_started"}
	value := ""
	destinations := [1]any{&value}
	err := sqlScanRow(sqlQueryRow(database, context, "SELECT value FROM server_auth_settings WHERE name=?1", arguments[:1:1]),
		destinations[:1:1])
	if err != nil {
		return ""
	}
	return value
}
