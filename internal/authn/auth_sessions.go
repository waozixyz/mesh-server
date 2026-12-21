package authn

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"mesh/internal/date"
	"mesh/internal/dbutil"
	"mesh/internal/wire"
)

type SessionAuthorizationResult struct {
	Value     bool
	Bootstrap bool
	Error     error
}

type LegacyAccountResult struct {
	Value        bool
	Started      string
	AccountFound bool
	Error        error
}

type LegacyWindowResult struct {
	Deadline time.Time
	Started  string
	Error    error
}

func BearerHash(bearer string) string {
	digest := sha256.Sum256([]byte(bearer))
	return hex.EncodeToString(digest[:32:32])
}

func Initialize(database *sql.DB, ctx context.Context, legacyTTL time.Duration) error {
	err := ensureSchema(database, ctx)
	if err != nil {
		return err
	}
	arguments := []any{"legacy_v1_started"}
	started := dbutil.Exec(database, ctx, "INSERT OR IGNORE INTO server_auth_settings(name,value) VALUES(?1,CURRENT_TIMESTAMP)", arguments)
	if started.Error != nil {
		return started.Error
	}
	deadline := date.CanonicalTimestamp(time.Now().Add(legacyTTL))
	deadlineArguments := []any{"legacy_v1_deadline", deadline}
	deadlineWritten := dbutil.Exec(database, ctx, "INSERT OR IGNORE INTO server_auth_settings(name,value) VALUES(?1,?2)", deadlineArguments)
	return deadlineWritten.Error
}

func ensureSchema(database *sql.DB, ctx context.Context) error {
	var empty []any
	schema := dbutil.Exec(database, ctx, `CREATE TABLE IF NOT EXISTS server_auth_settings (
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
`, empty[:])
	return schema.Error
}

func RecordIssued(database *sql.DB, ctx context.Context, secret []byte, bearer string, clientID string) error {
	metadata := TokenInspectAuthToken(secret, bearer)
	if metadata.Error != "" || metadata.Value.Version != "v2" || !wire.ValidClientID(clientID) {
		return errors.New("invalid bearer session")
	}
	return insertSession(database, ctx, metadata.Value, BearerHash(bearer), clientID)
}

func AuthorizeBearer(database *sql.DB, ctx context.Context, secret []byte, bearer string, userID string, now int64) SessionAuthorizationResult {
	var result SessionAuthorizationResult
	schemaError := ensureSchema(database, ctx)
	if schemaError != nil {
		result.Error = schemaError
		return result
	}
	metadata := TokenInspectAuthToken(secret, bearer)
	if metadata.Error != "" || metadata.Value.UserID != userID {
		result.Value = false
		return result
	}
	if metadata.Value.Version == "v1" {
		window := legacyWindow(database, ctx)
		if window.Error != nil {
			result.Error = window.Error
			return result
		}
		if now > window.Deadline.Unix() {
			return result
		}
		legacy := accountCreatedBeforeMigration(database, ctx, userID)
		if legacy.Error != nil {
			result.Error = legacy.Error
			return result
		}
		if legacyRevoked(database, ctx, userID) {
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
		legacyMetadata.SessionID = BearerHash(bearer)
		existing := sessionActive(database, ctx, userID, legacyMetadata.SessionID, now)
		if existing.Error != nil {
			result.Error = existing.Error
			return result
		}
		if existing.Value {
			result.Value = true
			return result
		}
		result.Error = insertSession(database, ctx, legacyMetadata, legacyMetadata.SessionID, "")
		if result.Error != nil {
			return result
		}
		active := sessionActive(database, ctx, userID, legacyMetadata.SessionID, now)
		result.Error = active.Error
		result.Value = active.Value
		return result
	}
	existing := sessionActive(database, ctx, userID, BearerHash(bearer), now)
	if existing.Error != nil {
		result.Error = existing.Error
		return result
	}
	result.Value = existing.Value
	return result
}

func bearerSessionActive(database *sql.DB, ctx context.Context, bearer string, userID string, now int64) bool {
	active := sessionActive(database, ctx, userID, BearerHash(bearer), now)
	return active.Error == nil && active.Value
}

func RevokeBearer(database *sql.DB, ctx context.Context, userID string, bearer string) error {
	arguments := [2]any{userID, BearerHash(bearer)}
	revoked := dbutil.Exec(database, ctx, `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND token_hash=?2 AND revoked_at=''
`, arguments[:2:2])
	if revoked.Error != nil {
		return revoked.Error
	}
	affected := dbutil.RowsAffected(revoked.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func RevokeSession(database *sql.DB, ctx context.Context, userID string, sessionID string) error {
	if !wire.ValidClientID(sessionID) || len(sessionID) != 64 || !wire.IsHex(sessionID) {
		return errors.New("invalid bearer session")
	}
	arguments := [2]any{userID, sessionID}
	revoked := dbutil.Exec(database, ctx, `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND session_id=?2 AND revoked_at=''
`, arguments[:2:2])
	if revoked.Error != nil {
		return revoked.Error
	}
	affected := dbutil.RowsAffected(revoked.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// RevokeOtherClientsTx revokes every session of the account that was not issued
// to clientID, including legacy v1 bearers, which carry no client binding.
func RevokeOtherClientsTx(transaction *sql.Tx, ctx context.Context, accountID string, clientID string) error {
	arguments := [2]any{accountID, clientID}
	revoked := dbutil.ExecTx(transaction, ctx, `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND client_id<>?2 AND revoked_at=''
`, arguments[:2:2])
	if revoked.Error != nil {
		return revoked.Error
	}
	return revokeLegacyTx(transaction, ctx, accountID)
}

func revokeDeviceTx(transaction *sql.Tx, ctx context.Context, accountID string, clientID string) error {
	arguments := [2]any{accountID, clientID}
	revoked := dbutil.ExecTx(transaction, ctx, `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND client_id=?2 AND revoked_at=''
`, arguments[:2:2])
	return revoked.Error
}

func revokeLegacyTx(transaction *sql.Tx, ctx context.Context, accountID string) error {
	arguments := []any{accountID, date.CanonicalNow()}
	revoked := dbutil.ExecTx(transaction, ctx, "INSERT OR IGNORE INTO server_auth_legacy_revocations(account_id,invalidated_at) VALUES(?1,?2)", arguments)
	return revoked.Error
}

func legacyRevoked(database *sql.DB, ctx context.Context, accountID string) bool {
	arguments := [1]any{accountID}
	exists := false
	destinations := [1]any{&exists}
	err := database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_auth_legacy_revocations WHERE account_id=?1)", arguments[:1:1]...).Scan(destinations[:1:1]...)
	return err == nil && exists
}

func insertSession(database *sql.DB, ctx context.Context, metadata AuthTokenMetadata, tokenHash string, clientID string) error {
	arguments := [7]any{tokenHash, metadata.UserID, metadata.SessionID, clientID, metadata.IssuedAt, metadata.ExpiresAt, date.CanonicalNow()}
	inserted := dbutil.Exec(database, ctx, `INSERT INTO server_auth_sessions(token_hash,user_id_hash,session_id,client_id,issued_at,expires_at,created_at)
VALUES(?1,?2,?3,?4,?5,?6,?7)
ON CONFLICT(token_hash) DO NOTHING
`, arguments[:7:7])
	return inserted.Error
}

func sessionActive(database *sql.DB, ctx context.Context, userID string, tokenHash string, now int64) SessionAuthorizationResult {
	var result SessionAuthorizationResult
	arguments := [3]any{tokenHash, userID, now}
	active := false
	destinations := [1]any{&active}
	result.Error = database.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM server_auth_sessions
 WHERE token_hash=?1 AND user_id_hash=?2 AND revoked_at='' AND expires_at>=?3
)
`, arguments[:3:3]...).Scan(destinations[:1:1]...)
	result.Value = result.Error == nil && active
	return result
}

func accountCreatedBeforeMigration(database *sql.DB, ctx context.Context, userID string) LegacyAccountResult {
	var result LegacyAccountResult
	arguments := [1]any{userID}
	createdAt := ""
	startedAt := ""
	destinations := [2]any{&createdAt, &startedAt}
	result.Error = database.QueryRowContext(ctx, "SELECT u.created_at,s.value FROM server_users u,server_auth_settings s WHERE u.user_id_hash=?1 AND s.name='legacy_v1_started'", arguments[:1:1]...).Scan(destinations[:2:2]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		return result
	}
	created := date.ParseTimestamp(createdAt)
	started := date.ParseTimestamp(startedAt)
	if !created.Valid || !started.Valid {
		result.Error = errors.New("invalid bearer migration time")
		return result
	}
	result.AccountFound = true
	result.Value = started.Value.After(created.Value)
	result.Started = startedAt
	return result
}

func legacyWindow(database *sql.DB, ctx context.Context) LegacyWindowResult {
	var result LegacyWindowResult
	arguments := [1]any{"legacy_v1_deadline"}
	value := ""
	destinations := [1]any{&value}
	result.Error = database.QueryRowContext(ctx, "SELECT value FROM server_auth_settings WHERE name=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if result.Error != nil {
		return result
	}
	parsed := date.ParseTimestamp(value)
	if !parsed.Valid {
		result.Error = errors.New("invalid legacy bearer deadline")
		return result
	}
	result.Deadline = parsed.Value
	result.Started = migrationStarted(database, ctx)
	return result
}

func migrationStarted(database *sql.DB, ctx context.Context) string {
	arguments := [1]any{"legacy_v1_started"}
	value := ""
	destinations := [1]any{&value}
	err := database.QueryRowContext(ctx, "SELECT value FROM server_auth_settings WHERE name=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if err != nil {
		return ""
	}
	return value
}
