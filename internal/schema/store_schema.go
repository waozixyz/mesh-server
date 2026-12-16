// Package schema creates and migrates the SQLite tables used by a node.
package schema

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"mesh/internal/dbutil"
)

type MeditationKeysResult struct {
	UserKey int
	IdKey   int
	Error   error
}

func readMeditationKeys(rows *sql.Rows) MeditationKeysResult {
	var result MeditationKeysResult
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
		var cid = 0
		name := ""
		kind := ""
		var notNull = 0
		var defaultValue sql.NullString
		var key = 0
		destinations := []any{&cid, &name, &kind, &notNull, &defaultValue, &key}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			_ = rows.Close()
			return result
		}
		switch name {
		case "user_id_hash":
			result.UserKey = key
		case "id":
			result.IdKey = key
		}
	}
	result.Error = rows.Close()
	return result
}

func AddColumn(database *sql.DB, ctx context.Context, table string, column string, ddl string) error {
	arguments := []any{table, column}
	queried := dbutil.Query(database, ctx, "SELECT 1 FROM pragma_table_info(?1) WHERE name=?2", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	if rows.Next() {
		return nil
	}
	err := rows.Err()
	if err != nil {
		return err
	}
	written := dbutil.Exec(database, ctx, ddl, nil)
	return written.Error
}

func meshColumns(database *sql.DB, ctx context.Context) error {
	err := AddColumn(database, ctx, "server_mesh_changes", "op", "ALTER TABLE server_mesh_changes ADD COLUMN op TEXT NOT NULL DEFAULT 'upsert'")
	if err != nil {
		return err
	}
	return AddColumn(database, ctx, "server_mesh_changes", "deleted_at", "ALTER TABLE server_mesh_changes ADD COLUMN deleted_at TEXT NOT NULL DEFAULT ''")
}

func StorageSizes(database *sql.DB, ctx context.Context) error {
	err := AddColumn(database, ctx, "server_storage_plans", "size", "ALTER TABLE server_storage_plans ADD COLUMN size TEXT NOT NULL DEFAULT '1gb'")
	if err != nil {
		return err
	}
	return AddColumn(database, ctx, "server_storage_purchases", "size", "ALTER TABLE server_storage_purchases ADD COLUMN size TEXT NOT NULL DEFAULT '1gb'")
}

func MeditationKey(database *sql.DB, ctx context.Context) error {
	queried := dbutil.Query(database, ctx, "PRAGMA table_info(server_meditation_logs)", nil)
	if queried.Error != nil {
		return queried.Error
	}
	keys := readMeditationKeys(queried.Value)
	if keys.Error != nil {
		return keys.Error
	}
	if keys.UserKey == 1 && keys.IdKey == 2 {
		return nil
	}
	createSQL := `
PRAGMA foreign_keys=OFF;
BEGIN;
CREATE TABLE IF NOT EXISTS server_meditation_logs_new (
	user_id_hash TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
	id TEXT NOT NULL,
	session_id TEXT NOT NULL,
	duration_seconds INTEGER NOT NULL DEFAULT 0,
	completed_at TEXT NOT NULL,
	server_version INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY(user_id_hash, id)
);
INSERT OR IGNORE INTO server_meditation_logs_new(user_id_hash,id,session_id,duration_seconds,completed_at,server_version,created_at)
SELECT user_id_hash,id,session_id,duration_seconds,completed_at,server_version,created_at
FROM server_meditation_logs;
DROP TABLE server_meditation_logs;
ALTER TABLE server_meditation_logs_new RENAME TO server_meditation_logs;
COMMIT;
PRAGMA foreign_keys=ON;`
	written := dbutil.Exec(database, ctx, createSQL, nil)
	if written.Error != nil {
		dbutil.Exec(database, ctx, "ROLLBACK; PRAGMA foreign_keys=ON;", nil)
		return written.Error
	}
	return nil
}

func socialCache(database *sql.DB, ctx context.Context) error {
	var exists = 0
	destinations := [1]any{&exists}
	row := database.QueryRowContext(ctx, "\nSELECT EXISTS(\n\tSELECT 1 FROM sqlite_master\n\tWHERE type='table' AND name='server_social_cache'\n)")
	err := row.Scan(destinations[:1:1]...)
	if err != nil || exists == 0 {
		return err
	}
	migrateSQL := `
INSERT OR REPLACE INTO server_social_snapshots(user_id_hash,kind,json,updated_at,server_version)
SELECT user_id_hash,kind,json,updated_at,server_version
FROM server_social_cache;
DROP TABLE server_social_cache;`
	written := dbutil.Exec(database, ctx, migrateSQL, nil)
	return written.Error
}

func Ensure(database *sql.DB, ctx context.Context) error {
	pragmas := dbutil.Exec(database, ctx, "\nPRAGMA journal_mode=WAL;\nPRAGMA synchronous=NORMAL;\nPRAGMA foreign_keys=ON;\nPRAGMA temp_store=MEMORY;\nPRAGMA cache_size=-32000;\nPRAGMA mmap_size=268435456;\n", nil)
	if pragmas.Error != nil {
		return pragmas.Error
	}
	historic := schemaHistoryBuild()
	if historic.Count == 0 {
		return errors.New("could not build state history schema")
	}
	tableDefinitions := schemaSqlTables()
	featureDefinitions := schemaFeaturesStatements(string(historic.Data[0:historic.Count]))
	definitions := []string{strings.Join(tableDefinitions[:9:9], ""), strings.Join(featureDefinitions[:19:19], "")}
	schemaSQL := strings.Join(definitions, "") + BitcoinSQL
	created := dbutil.Exec(database, ctx, schemaSQL, nil)
	if created.Error != nil {
		return created.Error
	}
	backfillSQL := `
INSERT INTO server_mesh_changes(user_id_hash,collection,record_id)
SELECT r.user_id_hash,r.collection,r.id
FROM server_encrypted_records r
LEFT JOIN (SELECT DISTINCT user_id_hash,collection,record_id FROM server_mesh_changes) c
  ON c.user_id_hash=r.user_id_hash AND c.collection=r.collection AND c.record_id=r.id
WHERE c.record_id IS NULL
`
	backfilled := dbutil.Exec(database, ctx, backfillSQL, nil)
	if backfilled.Error != nil {
		return backfilled.Error
	}
	err := meshColumns(database, ctx)
	if err != nil {
		return err
	}
	err = MeditationKey(database, ctx)
	if err != nil {
		return err
	}
	err = socialCache(database, ctx)
	if err != nil {
		return err
	}
	upgrades := schemaSqlUpgrades()
	for _, statement := range upgrades {
		written := dbutil.Exec(database, ctx, statement, nil)
		if written.Error != nil && !strings.Contains(written.Error.Error(), "duplicate column") {
			return written.Error
		}
	}
	indexSQL := `
CREATE UNIQUE INDEX IF NOT EXISTS server_users_alias_unique
ON server_users(alias)
WHERE alias IS NOT NULL AND alias<>''`
	indexed := dbutil.Exec(database, ctx, indexSQL, nil)
	if indexed.Error != nil {
		return indexed.Error
	}
	indexes := schemaSqlIndexes()
	for _, statement := range indexes {
		written := dbutil.Exec(database, ctx, statement, nil)
		if written.Error != nil {
			return written.Error
		}
	}
	var schemaErr error
	return schemaErr
}
