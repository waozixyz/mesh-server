package main

import (
	"strings"
)

type MeditationKeysResult struct {
	UserKey int
	IdKey   int
	Error   Error
}

func storeSchemaReadMeditationKeys(rows *Rows) MeditationKeysResult {
	var result MeditationKeysResult
	defer ignoreCleanupError(rows.Close)
	for sqlNext(rows) {
		var cid = 0
		name := ""
		kind := ""
		var notNull = 0
		var defaultValue NullString
		var key = 0
		destinations := []any{&cid, &name, &kind, &notNull, &defaultValue, &key}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			sqlCloseRows(rows)
			return result
		}
		switch name {
		case "user_id_hash":
			result.UserKey = key
		case "id":
			result.IdKey = key
		}
	}
	result.Error = sqlCloseRows(rows)
	return result
}

func storeSchemaAddColumn(database *Database, context Context, table string, column string, ddl string) Error {
	arguments := []any{table, column}
	queried := sqlQuery(database, context, "SELECT 1 FROM pragma_table_info(?1) WHERE name=?2", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	if sqlNext(rows) {
		return nil
	}
	err := sqlRowsError(rows)
	if err != nil {
		return err
	}
	written := sqlExec(database, context, ddl, nil)
	return written.Error
}

func storeSchemaMeshColumns(database *Database, context Context) Error {
	err := storeSchemaAddColumn(database, context, "server_mesh_changes", "op", "ALTER TABLE server_mesh_changes ADD COLUMN op TEXT NOT NULL DEFAULT 'upsert'")
	if err != nil {
		return err
	}
	return storeSchemaAddColumn(database, context, "server_mesh_changes", "deleted_at", "ALTER TABLE server_mesh_changes ADD COLUMN deleted_at TEXT NOT NULL DEFAULT ''")
}

func storeSchemaStorageSizes(database *Database, context Context) Error {
	err := storeSchemaAddColumn(database, context, "server_storage_plans", "size", "ALTER TABLE server_storage_plans ADD COLUMN size TEXT NOT NULL DEFAULT '1gb'")
	if err != nil {
		return err
	}
	return storeSchemaAddColumn(database, context, "server_storage_purchases", "size", "ALTER TABLE server_storage_purchases ADD COLUMN size TEXT NOT NULL DEFAULT '1gb'")
}

func storeSchemaMeditationKey(database *Database, context Context) Error {
	queried := sqlQuery(database, context, "PRAGMA table_info(server_meditation_logs)", nil)
	if queried.Error != nil {
		return queried.Error
	}
	keys := storeSchemaReadMeditationKeys(queried.Value)
	if keys.Error != nil {
		return keys.Error
	}
	if keys.UserKey == 1 && keys.IdKey == 2 {
		return nil
	}
	value_1 := `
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
	written := sqlExec(database, context, value_1, nil)
	if written.Error != nil {
		sqlExec(database, context, "ROLLBACK; PRAGMA foreign_keys=ON;", nil)
		return written.Error
	}
	return nil
}

func storeSchemaSocialCache(database *Database, context Context) Error {
	var exists = 0
	destinations := [1]any{&exists}
	value_1 := "\nSELECT EXISTS(\n\tSELECT 1 FROM sqlite_master\n\tWHERE type='table' AND name='server_social_cache'\n)"
	row := sqlQueryRow(database, context, value_1, nil)
	err := sqlScanRow(row, destinations[:1:1])
	if err != nil || exists == 0 {
		return err
	}
	value_3 := `
INSERT OR REPLACE INTO server_social_snapshots(user_id_hash,kind,json,updated_at,server_version)
SELECT user_id_hash,kind,json,updated_at,server_version
FROM server_social_cache;
DROP TABLE server_social_cache;`
	written := sqlExec(database, context, value_3, nil)
	return written.Error
}

func storeSchemaEnsure(database *Database, context Context) Error {
	value_0 := "\nPRAGMA journal_mode=WAL;\nPRAGMA synchronous=NORMAL;\nPRAGMA foreign_keys=ON;\nPRAGMA temp_store=MEMORY;\nPRAGMA cache_size=-32000;\nPRAGMA mmap_size=268435456;\n"
	pragmas := sqlExec(database, context, value_0, nil)
	if pragmas.Error != nil {
		return pragmas.Error
	}
	historic := schemaHistoryBuild()
	if historic.Count == 0 {
		return errorsNew("could not build state history schema")
	}
	tableDefinitions := schemaSqlTables()
	featureDefinitions := schemaFeaturesStatements(string(historic.Data[0:historic.Count]))
	definitions := []string{strings.Join(tableDefinitions[:9:9], ""), strings.Join(featureDefinitions[:18:18], "")}
	value_9 := strings.Join(definitions, "")
	created := sqlExec(database, context, value_9, nil)
	if created.Error != nil {
		return created.Error
	}
	value_12 := `
INSERT INTO server_mesh_changes(user_id_hash,collection,record_id)
SELECT r.user_id_hash,r.collection,r.id
FROM server_encrypted_records r
LEFT JOIN (SELECT DISTINCT user_id_hash,collection,record_id FROM server_mesh_changes) c
  ON c.user_id_hash=r.user_id_hash AND c.collection=r.collection AND c.record_id=r.id
WHERE c.record_id IS NULL
`
	backfilled := sqlExec(database, context, value_12, nil)
	if backfilled.Error != nil {
		return backfilled.Error
	}
	err := storeSchemaMeshColumns(database, context)
	if err != nil {
		return err
	}
	err = storeSchemaMeditationKey(database, context)
	if err != nil {
		return err
	}
	err = storeSchemaSocialCache(database, context)
	if err != nil {
		return err
	}
	upgrades := schemaSqlUpgrades()
	for _, statement := range upgrades {
		written := sqlExec(database, context, statement, nil)
		if written.Error != nil && !strings.Contains(errorsMessage(written.Error), "duplicate column") {
			return written.Error
		}
	}
	value_23 := `
CREATE UNIQUE INDEX IF NOT EXISTS server_users_alias_unique
ON server_users(alias)
WHERE alias IS NOT NULL AND alias<>''`
	indexed := sqlExec(database, context, value_23, nil)
	if indexed.Error != nil {
		return indexed.Error
	}
	indexes := schemaSqlIndexes()
	for _, statement := range indexes {
		written := sqlExec(database, context, statement, nil)
		if written.Error != nil {
			return written.Error
		}
	}
	var value_28 Error
	return value_28
}
