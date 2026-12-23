package authn

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"mesh/internal/date"
	"mesh/internal/dbutil"
)

type accountStateExecResult struct {
	Value sql.Result
	Error error
}

type TombstoneResult struct {
	Value bool
	Error error
}

type accountStateVersionResult struct {
	Value int64
	Error error
}

func accountStateUpdateSeen(transaction *sql.Tx, ctx context.Context, query string, userID string, seen string) accountStateExecResult {
	var result accountStateExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, userID, seen)
	return result
}

func accountStateEnsureSync(transaction *sql.Tx, ctx context.Context, query string, userID string) accountStateExecResult {
	var result accountStateExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, userID)
	return result
}

func AccountStateCurrentVersion(database *sql.DB, ctx context.Context, userID string) accountStateVersionResult {
	var result accountStateVersionResult
	arguments := []any{userID}
	row := database.QueryRowContext(ctx, "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1", arguments...)
	result.Error = row.Scan(&result.Value)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Value = 0
		result.Error = nil
	}
	return result
}

func AccountStateCurrentVersionTx(transaction *sql.Tx, ctx context.Context, userID string) accountStateVersionResult {
	var result accountStateVersionResult
	row := transaction.QueryRowContext(ctx, "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1", userID)
	result.Error = row.Scan(&result.Value)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Value = 0
		result.Error = nil
	}
	return result
}

func AccountStateNextVersion(transaction *sql.Tx, ctx context.Context, userID string) accountStateVersionResult {
	var result accountStateVersionResult
	inserted := accountStateEnsureSync(transaction, ctx, "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)", userID)
	result.Error = inserted.Error
	if result.Error != nil {
		return result
	}
	updated := accountStateEnsureSync(transaction, ctx, "UPDATE server_sync_state SET server_version=server_version+1 WHERE user_id_hash=?1", userID)
	result.Error = updated.Error
	if result.Error != nil {
		return result
	}
	row := transaction.QueryRowContext(ctx, "SELECT server_version FROM server_sync_state WHERE user_id_hash=?1", userID)
	result.Error = row.Scan(&result.Value)
	return result
}

func AccountStateAffected(value sql.Result) int {
	affected := dbutil.RowsAffected(value)
	if affected.Error != nil {
		return 0
	}
	return int(affected.Value)
}

func accountStateTombstoned(database *sql.DB, ctx context.Context, userID string) TombstoneResult {
	var result TombstoneResult
	var count = 0
	row := database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_account_tombstones WHERE user_id_hash=?1)", userID)
	result.Error = row.Scan(&count)
	result.Value = count != 0
	return result
}

func AccountStateTouch(transaction *sql.Tx, ctx context.Context, userID string, missingUser error) error {
	updated := accountStateUpdateSeen(transaction, ctx, "UPDATE server_users SET last_seen_at=?2 WHERE user_id_hash=?1", userID, date.CanonicalNow())
	if updated.Error != nil {
		return updated.Error
	}
	affected := dbutil.RowsAffected(updated.Value)
	if affected.Error != nil || int(affected.Value) == 0 {
		return missingUser
	}
	inserted := accountStateEnsureSync(transaction, ctx, "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)", userID)
	return inserted.Error
}

// AccountHeldError says that this key's account was deleted and is still on
// hold. Only a login that asks to restore it may bring the account back.
type AccountHeldError struct {
	HeldUntil int64
}

func (held *AccountHeldError) Error() string {
	return "account deleted"
}

// accountStateRefuseHeld refuses to register a key whose account is on hold,
// unless a live account of that key exists already.
func accountStateRefuseHeld(transaction *sql.Tx, ctx context.Context, userID string) error {
	var heldUntil int64
	row := transaction.QueryRowContext(ctx, `SELECT purge_after FROM server_account_holds
WHERE user_id_hash=?1 AND NOT EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)`, userID)
	err := row.Scan(&heldUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if heldUntil <= time.Now().Unix() {
		return nil
	}
	return &AccountHeldError{HeldUntil: heldUntil}
}

func AccountStateUpsert(transaction *sql.Tx, ctx context.Context, userID string, publicKey []byte) error {
	var arguments [3]any
	arguments[0] = userID
	arguments[1] = publicKey
	arguments[2] = date.CanonicalNow()
	updated := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_users(user_id_hash,public_key) VALUES(?1,?2) ON CONFLICT(user_id_hash) DO UPDATE SET last_seen_at=?3", arguments[:3:3])
	if updated.Error != nil {
		return updated.Error
	}
	inserted := accountStateEnsureSync(transaction, ctx, "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)", userID)
	return inserted.Error
}

func AccountStateRegister(database *sql.DB, ctx context.Context, userID string, publicKey []byte) error {
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	err := AccountStateRegisterTx(opened.Value, ctx, userID, publicKey)
	if err != nil {
		return err
	}
	return opened.Value.Commit()
}

// AccountStateRegisterTx registers an account inside a caller's transaction,
// clearing a deletion tombstone the way a signed login does.
func AccountStateRegisterTx(transaction *sql.Tx, ctx context.Context, userID string, publicKey []byte) error {
	var arguments [1]any
	arguments[0] = userID
	removed := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_account_tombstones WHERE user_id_hash=?1", arguments[:1:1])
	if removed.Error != nil {
		return removed.Error
	}
	refused := accountStateRefuseHeld(transaction, ctx, userID)
	if refused != nil {
		return refused
	}
	return AccountStateUpsert(transaction, ctx, userID, publicKey)
}

func AccountStateDelete(database *sql.DB, ctx context.Context, userID string) error {
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	err := AccountStateDeleteTx(opened.Value, ctx, userID)
	if err != nil {
		return err
	}
	return opened.Value.Commit()
}

func AccountStateDeleteTx(transaction *sql.Tx, ctx context.Context, userID string) error {
	arguments := [1]any{userID}
	tombstone := dbutil.ExecTx(transaction, ctx, `
INSERT INTO server_account_tombstones(user_id_hash,deleted_at)
VALUES(?1,CURRENT_TIMESTAMP)
ON CONFLICT(user_id_hash) DO UPDATE SET deleted_at=CURRENT_TIMESTAMP`, arguments[:1:1])
	if tombstone.Error != nil {
		return tombstone.Error
	}
	disabled := dbutil.ExecTx(transaction, ctx, `
UPDATE monero_account_addresses SET disabled_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND disabled_at=''`, arguments[:1:1])
	if disabled.Error != nil {
		return disabled.Error
	}
	usage := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_chat_usage WHERE account_id=?1", arguments[:1:1])
	if usage.Error != nil {
		return usage.Error
	}
	backup := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_account_backups WHERE user_id_hash=?1", arguments[:1:1])
	if backup.Error != nil {
		return backup.Error
	}
	passkeys := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_account_passkeys WHERE user_id_hash=?1", arguments[:1:1])
	if passkeys.Error != nil {
		return passkeys.Error
	}
	google := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_account_google WHERE user_id_hash=?1", arguments[:1:1])
	if google.Error != nil {
		return google.Error
	}
	deleted := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_users WHERE user_id_hash=?1", arguments[:1:1])
	return deleted.Error
}
