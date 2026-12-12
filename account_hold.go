package main

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
)

type HeldUntilResult struct {
	Value int64
	Error Error
}

type RestoreResult struct {
	Restored bool
	Error    Error
}

type OsFileInfo = os.FileInfo

type StatResult struct {
	Value OsFileInfo
	Error Error
}

type TextResult struct {
	Value string
	Error Error
}

type TablesResult struct {
	Value []string
	Error Error
}

type FlagResult struct {
	Value bool
	Error Error
}

func accountHoldStat(Path string) StatResult {
	var result StatResult
	result.Value, result.Error = os.Stat(Path)
	return result
}

const HoldDays = 30

var attaching Mutex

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

func accountHoldMissing(err Error) bool {
	return err == nil || errorsIs(err, fileNotExist())

}

func accountHoldDiscard(dbPath string, userID string) Error {
	file := accountHoldHeldFile(dbPath, userID)
	removed := fileRemove(file)
	if !accountHoldMissing(removed) {
		return removed
	}
	removed = fileRemove(fmt.Sprint(file, "-journal"))
	if !accountHoldMissing(removed) {
		return removed
	}
	return os.RemoveAll(accountHoldHeldBlobFolder(dbPath, userID))
}

func accountHoldText(database *Database, context Context, query string, table string) TextResult {
	var result TextResult
	arguments := [1]any{table}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRow(database, context, query, arguments[:1:1]),
		destinations[:1:1])
	return result
}

func accountHoldFlag(database *Database, context Context, query string, value string) FlagResult {
	var result FlagResult
	arguments := [1]any{value}
	var found = 0
	destinations := [1]any{&found}
	result.Error = sqlScanRow(sqlQueryRow(database, context, query, arguments[:1:1]),
		destinations[:1:1])
	result.Value = found != 0
	return result
}

func accountHoldHeldTables(database *Database, context Context) TablesResult {
	var result TablesResult
	value_0 := `WITH RECURSIVE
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
	queried := sqlQuery(database, context, value_0, nil)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	names := make([]string, 0)
	for sqlNext(rows) {
		name := ""
		destinations := []any{&name}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		names = append(names, name)
	}
	result.Value = names
	result.Error = sqlRowsError(rows)
	return result
}

func accountHoldAttach(database *Database, context Context, file string) Error {
	accountHoldDetach(database, context)
	arguments := []any{file}
	attached := sqlExec(database, context, "ATTACH DATABASE ?1 AS held", arguments)
	return attached.Error
}

func accountHoldDetach(database *Database, context Context) Error {
	detached := sqlExec(database, context, "DETACH DATABASE held", nil)
	return detached.Error
}

func accountHoldCopyRows(database *Database, context Context, tables []string, userID string) Error {
	for _, table := range tables {
		if table == "server_users" {
			owner := []any{userID}
			copied := sqlExec(database, context, "CREATE TABLE held.\"server_users\" AS SELECT * FROM main.\"server_users\" WHERE user_id_hash=?1", owner)
			if copied.Error != nil {
				return copied.Error
			}
			continue
		}
		condition := accountHoldText(database, context, `SELECT COALESCE(group_concat(clause, ' OR '), '') FROM (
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
			slog.Warn("hold account rows", "table", table, "error", errorsNew("no held parent"))
			continue
		}
		parts := []string{"CREATE TABLE held.\"", table, "\" AS SELECT * FROM main.\"", table, "\" AS item WHERE ", condition.Value}
		value_4 := strings.Join(parts, "")
		copied := sqlExec(database, context, value_4, nil)
		if copied.Error != nil {
			return copied.Error
		}
	}
	return nil
}

func accountHoldCopy(database *Database, context Context, dbPath string, userID string) Error {
	tables := accountHoldHeldTables(database, context)
	if tables.Error != nil {
		return tables.Error
	}
	err := accountHoldAttach(database, context, accountHoldHeldFile(dbPath, userID))
	if err != nil {
		return err
	}
	err = accountHoldCopyRows(database, context, tables.Value, userID)
	detached := accountHoldDetach(database, context)
	if err != nil {
		return err
	}
	return detached
}

func accountHoldRemoveLive(database *Database, context Context, userID string, now Time) Error {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	defer ignoreCleanupError(opened.Value.Rollback)
	err := accountStateDeleteTx(opened.Value, context, userID)
	if err != nil {
		return err
	}
	heldAt := timeUnix(now)
	purgeAfter := heldAt + 2592000
	arguments := [3]any{userID, heldAt, purgeAfter}
	recorded := sqlExecTx(opened.Value, context, `INSERT INTO server_account_holds(user_id_hash,held_at,purge_after) VALUES(?1,?2,?3)
ON CONFLICT(user_id_hash) DO UPDATE SET held_at=excluded.held_at,purge_after=excluded.purge_after
`, arguments[:3:3])
	if recorded.Error != nil {
		return recorded.Error
	}
	return sqlCommit(opened.Value)
}

func accountHoldRestoreStatements(database *Database, context Context) TablesResult {
	var result TablesResult
	tables := accountHoldHeldTables(database, context)
	if tables.Error != nil {
		result.Error = tables.Error
		return result
	}
	statements := make([]string, 0)
	for _, table := range tables.Value {
		present := accountHoldFlag(database, context, "SELECT EXISTS(SELECT 1 FROM held.sqlite_master WHERE type='table' AND name=?1)", table)
		if present.Error != nil {
			result.Error = present.Error
			return result
		}
		if !present.Value {
			continue
		}
		columns := accountHoldText(database, context, `SELECT COALESCE(group_concat('"' || kept.name || '"', ','), '')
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
		condition := accountHoldText(database, context, `SELECT COALESCE(group_concat(clause, ' AND '), '') FROM (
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

func accountHoldRestoreRows(database *Database, context Context, userID string) Error {
	statements := accountHoldRestoreStatements(database, context)
	if statements.Error != nil {
		return statements.Error
	}
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	value_0 := `UPDATE held.server_users SET alias=NULL
WHERE alias IS NOT NULL AND EXISTS(
    SELECT 1 FROM main.server_users AS other WHERE lower(other.alias)=lower(held.server_users.alias))
`
	freed := sqlExecTx(transaction, context, value_0, nil)
	if freed.Error != nil {
		return freed.Error
	}
	for _, statement := range statements.Value {
		restored := sqlExecTx(transaction, context, statement, nil)
		if restored.Error != nil {
			return restored.Error
		}
	}
	owner := [1]any{userID}
	var back = 0
	destinations := [1]any{&back}
	err := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT EXISTS(SELECT 1 FROM main.server_users WHERE user_id_hash=?1)", owner[:1:1]),
		destinations[:1:1])
	if err != nil {
		return err
	}
	if back == 0 {
		return errorsNew("held account did not come back")
	}
	released := sqlExecTx(transaction, context, "DELETE FROM server_account_holds WHERE user_id_hash=?1", owner[:1:1])
	if released.Error != nil {
		return released.Error
	}
	revived := sqlExecTx(transaction, context, "DELETE FROM server_account_tombstones WHERE user_id_hash=?1", owner[:1:1])
	if revived.Error != nil {
		return revived.Error
	}
	return sqlCommit(transaction)
}

func accountHoldPurgeOne(database *Database, context Context, dbPath string, userID string, now int64) Error {
	syncLock(&attaching)
	defer attaching.Unlock()
	arguments := [2]any{userID, now}
	var due = 0
	destinations := [1]any{&due}
	err := sqlScanRow(sqlQueryRow(database, context, "SELECT EXISTS(SELECT 1 FROM server_account_holds WHERE user_id_hash=?1 AND purge_after<=?2)", arguments[:2:2]),
		destinations[:1:1])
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
	removed := sqlExec(database, context, "DELETE FROM server_account_holds WHERE user_id_hash=?1 AND purge_after<=?2", arguments[:2:2])
	return removed.Error
}

func accountHoldDelete(database *Database, context Context, dbPath string, userID string, now Time) Error {
	if !identityValidUserID(userID) {
		return errorsNew("invalid account")
	}
	if dbPath == "" {
		return accountStateDelete(database, context, userID)
	}
	syncLock(&attaching)
	defer attaching.Unlock()
	err := fileMkdirAll(accountHoldFolder(dbPath), FileMode(448))
	if err != nil {
		return err
	}
	err = accountHoldDiscard(dbPath, userID)
	if err != nil {
		return err
	}
	err = accountHoldCopy(database, context, dbPath, userID)
	if err == nil {
		err = accountHoldRemoveLive(database, context, userID, now)
	}
	if err != nil {
		accountHoldDiscard(dbPath, userID)
		return err
	}
	live := accountStorageBlobAccountFolder(dbPath, userID)
	moved := fileRename(live, accountHoldHeldBlobFolder(dbPath, userID))
	if accountHoldMissing(moved) {
		return nil
	}
	slog.Warn("hold account blobs", "path", live, "error", moved)
	return accountStorageRemoveBlobs(dbPath, userID)
}

func accountHoldRestore(database *Database, context Context, dbPath string, userID string) RestoreResult {
	var result RestoreResult
	if !identityValidUserID(userID) || dbPath == "" {
		return result
	}
	syncLock(&attaching)
	defer attaching.Unlock()
	held := accountHoldFlag(database, context, "SELECT EXISTS(SELECT 1 FROM server_account_holds WHERE user_id_hash=?1)", userID)
	if held.Error != nil || !held.Value {
		result.Error = held.Error
		return result
	}
	live := accountHoldFlag(database, context, "SELECT EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)", userID)
	if live.Error != nil || live.Value {
		result.Error = live.Error
		return result
	}
	file := accountHoldHeldFile(dbPath, userID)
	found := accountHoldStat(file)
	if found.Error != nil && !errorsIs(found.Error, fileNotExist()) {
		result.Error = found.Error
		return result
	}
	if found.Error != nil {
		slog.Warn("restore held account", "user", userID, "error", found.Error)
		owner := []any{userID}
		ended := sqlExec(database, context, "DELETE FROM server_account_holds WHERE user_id_hash=?1", owner)
		result.Error = ended.Error
		return result
	}
	result.Error = accountHoldAttach(database, context, file)
	if result.Error != nil {
		return result
	}
	result.Error = accountHoldRestoreRows(database, context, userID)
	detached := accountHoldDetach(database, context)
	if result.Error == nil {
		result.Error = detached
	}
	if result.Error != nil {
		return result
	}
	result.Restored = true
	moved := fileRename(accountHoldHeldBlobFolder(dbPath, userID), accountStorageBlobAccountFolder(dbPath, userID))
	if !accountHoldMissing(moved) {
		slog.Warn("restore account blobs", "user", userID, "error", moved)
		return result
	}
	removed := fileRemove(file)
	if !accountHoldMissing(removed) {
		slog.Warn("remove restored hold", "user", userID, "error", removed)
	}
	return result
}

func accountHoldHeldUntil(database *Database, context Context, userID string) HeldUntilResult {
	var result HeldUntilResult
	arguments := [1]any{userID}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT COALESCE((SELECT purge_after FROM server_account_holds WHERE user_id_hash=?1),0)", arguments[:1:1]),
		destinations[:1:1])
	return result
}

func accountHoldPurge(database *Database, context Context, dbPath string, now Time) Error {
	seconds := timeUnix(now)
	arguments := []any{seconds}
	queried := sqlQuery(database, context, "SELECT user_id_hash FROM server_account_holds WHERE purge_after<=?1", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	due := make([]string, 0)
	for sqlNext(rows) {
		userID := ""
		destinations := []any{&userID}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			sqlCloseRows(rows)
			return err
		}
		due = append(due, userID)
	}
	err := sqlRowsError(rows)
	if err != nil {
		sqlCloseRows(rows)
		return err
	}
	err = sqlCloseRows(rows)
	if err != nil {
		return err
	}
	for _, userID := range due {
		if !identityValidUserID(userID) {
			continue
		}
		err = accountHoldPurgeOne(database, context, dbPath, userID, seconds)
		if err != nil {
			return err
		}
	}
	return nil
}
