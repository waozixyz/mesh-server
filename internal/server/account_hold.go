package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/wire"
)

type HeldUntilResult struct {
	Value int64
	Error error
}

type RestoreResult struct {
	Restored bool
	Error    error
}

type StatResult struct {
	Value os.FileInfo
	Error error
}

type TextResult struct {
	Value string
	Error error
}

type TablesResult struct {
	Value []string
	Error error
}

type FlagResult struct {
	Value bool
	Error error
}

func accountHoldStat(path string) StatResult {
	var result StatResult
	result.Value, result.Error = os.Stat(path)
	return result
}

const HoldDays = 30

var attaching sync.Mutex

func accountHoldFolder(dbPath string) string {
	return fmt.Sprint(dbPath, ".held")
}

func accountHoldHeldFile(dbPath string, userID string) string {
	parts := []string{accountHoldFolder(dbPath), "/", userID, ".db"}
	return strings.Join(parts, "")
}

func accountHoldHeldBlobFolder(dbPath string, userID string) string {
	parts := []string{accountHoldFolder(dbPath), "/", userID, ".blobs"}
	return strings.Join(parts, "")
}

func accountHoldMissing(err error) bool {
	return err == nil || errors.Is(err, os.ErrNotExist)
}

func accountHoldDiscard(dbPath string, userID string) error {
	file := accountHoldHeldFile(dbPath, userID)
	removed := os.Remove(file)
	if !accountHoldMissing(removed) {
		return removed
	}
	removed = os.Remove(fmt.Sprint(file, "-journal"))
	if !accountHoldMissing(removed) {
		return removed
	}
	return os.RemoveAll(accountHoldHeldBlobFolder(dbPath, userID))
}

func accountHoldText(database *sql.DB, ctx context.Context, query string, table string) TextResult {
	var result TextResult
	arguments := [1]any{table}
	destinations := [1]any{&result.Value}
	result.Error = database.QueryRowContext(ctx, query, arguments[:1:1]...).Scan(destinations[:1:1]...)
	return result
}

func accountHoldFlag(database *sql.DB, ctx context.Context, query string, value string) FlagResult {
	var result FlagResult
	arguments := [1]any{value}
	var found = 0
	destinations := [1]any{&found}
	result.Error = database.QueryRowContext(ctx, query, arguments[:1:1]...).Scan(destinations[:1:1]...)
	result.Value = found != 0
	return result
}

func accountHoldHeldTables(database *sql.DB, ctx context.Context) TablesResult {
	var result TablesResult
	lookupSQL := `WITH RECURSIVE
edges(child, parent) AS (
    SELECT tables.name, keys."table"
    FROM sqlite_master AS tables, pragma_foreign_key_list(tables.name, 'main') AS keys
    WHERE tables.type='table' AND keys.on_delete='CASCADE'
),
reached(name, depth) AS (
    SELECT 'server_users', 0
    UNION
    SELECT edges.child, reached.depth+1
    FROM edges JOIN reached ON edges.parent=reached.name
    WHERE reached.depth<16 AND edges.child<>'server_storage_usage'
)
SELECT name FROM reached GROUP BY name ORDER BY MAX(depth), name
`
	queried := dbutil.Query(database, ctx, lookupSQL, nil)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	names := make([]string, 0)
	for rows.Next() {
		name := ""
		destinations := []any{&name}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		names = append(names, name)
	}
	result.Value = names
	result.Error = rows.Err()
	return result
}

func accountHoldAttach(database *sql.DB, ctx context.Context, file string) error {
	_ = accountHoldDetach(database, ctx)
	arguments := []any{file}
	attached := dbutil.Exec(database, ctx, "ATTACH DATABASE ?1 AS held", arguments)
	return attached.Error
}

func accountHoldDetach(database *sql.DB, ctx context.Context) error {
	detached := dbutil.Exec(database, ctx, "DETACH DATABASE held", nil)
	return detached.Error
}

func accountHoldCopyRows(database *sql.DB, ctx context.Context, tables []string, userID string) error {
	for _, table := range tables {
		if table == "server_users" {
			owner := []any{userID}
			copied := dbutil.Exec(database, ctx, "CREATE TABLE held.\"server_users\" AS SELECT * FROM main.\"server_users\" WHERE user_id_hash=?1", owner)
			if copied.Error != nil {
				return copied.Error
			}
			continue
		}
		condition := accountHoldText(database, ctx, `SELECT COALESCE(group_concat(clause, ' OR '), '') FROM (
    SELECT 'EXISTS(SELECT 1 FROM held."' || keys."table" || '" AS parent WHERE ' ||
        group_concat('parent."' || keys."to" || '"=item."' || keys."from" || '"', ' AND ') || ')' AS clause
    FROM pragma_foreign_key_list(?1, 'main') AS keys
    WHERE keys.on_delete='CASCADE'
      AND EXISTS(SELECT 1 FROM held.sqlite_master WHERE type='table' AND name=keys."table")
    GROUP BY keys.id
)
`, table)
		if condition.Error != nil {
			return condition.Error
		}
		if condition.Value == "" {
			slog.Warn("hold account rows", "table", table, "error", errors.New("no held parent"))
			continue
		}
		parts := []string{"CREATE TABLE held.\"", table, "\" AS SELECT * FROM main.\"", table, "\" AS item WHERE ", condition.Value}
		copySQL := strings.Join(parts, "")
		copied := dbutil.Exec(database, ctx, copySQL, nil)
		if copied.Error != nil {
			return copied.Error
		}
	}
	return nil
}

func accountHoldCopy(database *sql.DB, ctx context.Context, dbPath string, userID string) error {
	tables := accountHoldHeldTables(database, ctx)
	if tables.Error != nil {
		return tables.Error
	}
	err := accountHoldAttach(database, ctx, accountHoldHeldFile(dbPath, userID))
	if err != nil {
		return err
	}
	err = accountHoldCopyRows(database, ctx, tables.Value, userID)
	detached := accountHoldDetach(database, ctx)
	if err != nil {
		return err
	}
	return detached
}

func accountHoldRemoveLive(database *sql.DB, ctx context.Context, userID string, now time.Time) error {
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	err := authn.AccountStateDeleteTx(opened.Value, ctx, userID)
	if err != nil {
		return err
	}
	heldAt := now.Unix()
	purgeAfter := heldAt + 2592000
	arguments := [3]any{userID, heldAt, purgeAfter}
	recorded := dbutil.ExecTx(opened.Value, ctx, `INSERT INTO server_account_holds(user_id_hash,held_at,purge_after) VALUES(?1,?2,?3)
ON CONFLICT(user_id_hash) DO UPDATE SET held_at=excluded.held_at,purge_after=excluded.purge_after
`, arguments[:3:3])
	if recorded.Error != nil {
		return recorded.Error
	}
	return opened.Value.Commit()
}

func accountHoldRestoreStatements(database *sql.DB, ctx context.Context) TablesResult {
	var result TablesResult
	tables := accountHoldHeldTables(database, ctx)
	if tables.Error != nil {
		result.Error = tables.Error
		return result
	}
	statements := make([]string, 0)
	for _, table := range tables.Value {
		present := accountHoldFlag(database, ctx, "SELECT EXISTS(SELECT 1 FROM held.sqlite_master WHERE type='table' AND name=?1)", table)
		if present.Error != nil {
			result.Error = present.Error
			return result
		}
		if !present.Value {
			continue
		}
		columns := accountHoldText(database, ctx, `SELECT COALESCE(group_concat('"' || kept.name || '"', ','), '')
FROM pragma_table_info(?1, 'held') AS kept
WHERE EXISTS(SELECT 1 FROM pragma_table_info(?1, 'main') AS live WHERE live.name=kept.name)
`, table)
		if columns.Error != nil {
			result.Error = columns.Error
			return result
		}
		if columns.Value == "" {
			continue
		}
		condition := accountHoldText(database, ctx, `SELECT COALESCE(group_concat(clause, ' AND '), '') FROM (
    SELECT '(item."' || MIN(CASE WHEN keys.seq=0 THEN keys."from" END) ||
        '" IS NULL OR EXISTS(SELECT 1 FROM main."' || keys."table" || '" AS parent WHERE ' ||
        group_concat('parent."' || keys."to" || '"=item."' || keys."from" || '"', ' AND ') || '))' AS clause
    FROM pragma_foreign_key_list(?1, 'main') AS keys
    GROUP BY keys.id
)
`, table)
		if condition.Error != nil {
			result.Error = condition.Error
			return result
		}
		filter := condition.Value
		if filter == "" {
			filter = "1"
		}
		parts := []string{"INSERT OR IGNORE INTO main.\"", table, "\"(", columns.Value, ") SELECT ", columns.Value, " FROM held.\"", table, "\" AS item WHERE "}
		statement := fmt.Sprint(strings.Join(parts, ""), filter)
		statements = append(statements, statement)
	}
	result.Value = statements
	return result
}

func accountHoldRestoreRows(database *sql.DB, ctx context.Context, userID string) error {
	statements := accountHoldRestoreStatements(database, ctx)
	if statements.Error != nil {
		return statements.Error
	}
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	releaseSQL := `UPDATE held.server_users SET alias=NULL
WHERE alias IS NOT NULL AND EXISTS(
    SELECT 1 FROM main.server_users AS other WHERE lower(other.alias)=lower(held.server_users.alias))
`
	freed := dbutil.ExecTx(transaction, ctx, releaseSQL, nil)
	if freed.Error != nil {
		return freed.Error
	}
	for _, statement := range statements.Value {
		restored := dbutil.ExecTx(transaction, ctx, statement, nil)
		if restored.Error != nil {
			return restored.Error
		}
	}
	owner := [1]any{userID}
	var back = 0
	destinations := [1]any{&back}
	err := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM main.server_users WHERE user_id_hash=?1)", owner[:1:1]...).Scan(destinations[:1:1]...)
	if err != nil {
		return err
	}
	if back == 0 {
		return errors.New("held account did not come back")
	}
	released := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_account_holds WHERE user_id_hash=?1", owner[:1:1])
	if released.Error != nil {
		return released.Error
	}
	revived := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_account_tombstones WHERE user_id_hash=?1", owner[:1:1])
	if revived.Error != nil {
		return revived.Error
	}
	return transaction.Commit()
}

func accountHoldPurgeOne(database *sql.DB, ctx context.Context, dbPath string, userID string, now int64) error {
	attaching.Lock()
	defer attaching.Unlock()
	arguments := [2]any{userID, now}
	var due = 0
	destinations := [1]any{&due}
	err := database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_account_holds WHERE user_id_hash=?1 AND purge_after<=?2)", arguments[:2:2]...).Scan(destinations[:1:1]...)
	if err != nil {
		return err
	}
	if due == 0 {
		return nil
	}
	err = accountHoldDiscard(dbPath, userID)
	if err != nil {
		return err
	}
	removed := dbutil.Exec(database, ctx, "DELETE FROM server_account_holds WHERE user_id_hash=?1 AND purge_after<=?2", arguments[:2:2])
	return removed.Error
}

func accountHoldDelete(database *sql.DB, ctx context.Context, dbPath string, userID string, now time.Time) error {
	if !wire.ValidUserID(userID) {
		return errors.New("invalid account")
	}
	if dbPath == "" {
		return authn.AccountStateDelete(database, ctx, userID)
	}
	attaching.Lock()
	defer attaching.Unlock()
	err := os.MkdirAll(accountHoldFolder(dbPath), os.FileMode(448))
	if err != nil {
		return err
	}
	err = accountHoldDiscard(dbPath, userID)
	if err != nil {
		return err
	}
	err = accountHoldCopy(database, ctx, dbPath, userID)
	if err == nil {
		err = accountHoldRemoveLive(database, ctx, userID, now)
	}
	if err != nil {
		_ = accountHoldDiscard(dbPath, userID)
		return err
	}
	live := accountStorageBlobAccountFolder(dbPath, userID)
	moved := os.Rename(live, accountHoldHeldBlobFolder(dbPath, userID))
	if accountHoldMissing(moved) {
		return nil
	}
	slog.Warn("hold account blobs", "path", live, "error", moved)
	return accountStorageRemoveBlobs(dbPath, userID)
}

func accountHoldRestore(database *sql.DB, ctx context.Context, dbPath string, userID string) RestoreResult {
	var result RestoreResult
	if !wire.ValidUserID(userID) || dbPath == "" {
		return result
	}
	attaching.Lock()
	defer attaching.Unlock()
	held := accountHoldFlag(database, ctx, "SELECT EXISTS(SELECT 1 FROM server_account_holds WHERE user_id_hash=?1)", userID)
	if held.Error != nil || !held.Value {
		result.Error = held.Error
		return result
	}
	live := accountHoldFlag(database, ctx, "SELECT EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)", userID)
	if live.Error != nil || live.Value {
		result.Error = live.Error
		return result
	}
	file := accountHoldHeldFile(dbPath, userID)
	found := accountHoldStat(file)
	if found.Error != nil && !errors.Is(found.Error, os.ErrNotExist) {
		result.Error = found.Error
		return result
	}
	if found.Error != nil {
		slog.Warn("restore held account", "user", userID, "error", found.Error)
		owner := []any{userID}
		ended := dbutil.Exec(database, ctx, "DELETE FROM server_account_holds WHERE user_id_hash=?1", owner)
		result.Error = ended.Error
		return result
	}
	result.Error = accountHoldAttach(database, ctx, file)
	if result.Error != nil {
		return result
	}
	result.Error = accountHoldRestoreRows(database, ctx, userID)
	detached := accountHoldDetach(database, ctx)
	if result.Error == nil {
		result.Error = detached
	}
	if result.Error != nil {
		return result
	}
	result.Restored = true
	moved := os.Rename(accountHoldHeldBlobFolder(dbPath, userID), accountStorageBlobAccountFolder(dbPath, userID))
	if !accountHoldMissing(moved) {
		slog.Warn("restore account blobs", "user", userID, "error", moved)
		return result
	}
	removed := os.Remove(file)
	if !accountHoldMissing(removed) {
		slog.Warn("remove restored hold", "user", userID, "error", removed)
	}
	return result
}

func accountHoldHeldUntil(database *sql.DB, ctx context.Context, userID string) HeldUntilResult {
	var result HeldUntilResult
	arguments := [1]any{userID}
	destinations := [1]any{&result.Value}
	result.Error = database.QueryRowContext(ctx, "SELECT COALESCE((SELECT purge_after FROM server_account_holds WHERE user_id_hash=?1),0)", arguments[:1:1]...).Scan(destinations[:1:1]...)
	return result
}

func accountHoldPurge(database *sql.DB, ctx context.Context, dbPath string, now time.Time) error {
	seconds := now.Unix()
	arguments := []any{seconds}
	queried := dbutil.Query(database, ctx, "SELECT user_id_hash FROM server_account_holds WHERE purge_after<=?1", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	due := make([]string, 0)
	for rows.Next() {
		userID := ""
		destinations := []any{&userID}
		err := rows.Scan(destinations...)
		if err != nil {
			_ = rows.Close()
			return err
		}
		due = append(due, userID)
	}
	err := rows.Err()
	if err != nil {
		_ = rows.Close()
		return err
	}
	err = rows.Close()
	if err != nil {
		return err
	}
	for _, userID := range due {
		if !wire.ValidUserID(userID) {
			continue
		}
		err = accountHoldPurgeOne(database, ctx, dbPath, userID, seconds)
		if err != nil {
			return err
		}
	}
	return nil
}
