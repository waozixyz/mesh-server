package main

func storageUsageEnsure(database *Database, context Context) Error {
	configured := sqlExec(database, context, "PRAGMA recursive_triggers=ON", nil)
	if configured.Error != nil {
		return configured.Error
	}
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	var tables int32 = 0
	destinations := [1]any{&tables}
	value_2 := "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('server_storage_usage','server_storage_usage_version')"
	err := sqlScanRow(sqlQueryRowTx(transaction, context, value_2, nil),
		destinations[:1:1])
	if err != nil {
		return err
	}
	var version int32 = 0
	if tables == 2 {
		versions := [1]any{&version}
		err = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COALESCE(MAX(version),0) FROM server_storage_usage_version", nil),
			versions[:1:1])
		if err != nil {
			return err
		}
	}
	if version > 5 {
		return sqlCommit(transaction)
	}
	if version != 5 {
		drops := storageUsageSchemaDropTriggers()
		if drops.Count == 0 {
			return errorsNew("could not build storage accounting migration")
		}
		var value_11 = drops.Data[0:drops.Count]
		removed := sqlExecTx(transaction, context, string(value_11), nil)
		if removed.Error != nil {
			return removed.Error
		}
	}
	triggers := storageUsageSchemaBuild()
	if triggers.Count == 0 {
		return errorsNew("could not build storage accounting schema")
	}
	var value_17 = triggers.Data[0:triggers.Count]
	created := sqlExecTx(transaction, context, string(value_17), nil)
	if created.Error != nil {
		return created.Error
	}
	if version != 5 {
		backfill := storageUsageSchemaBackfill()
		if backfill.Count == 0 {
			return errorsNew("could not build storage accounting backfill")
		}
		var value_23 = backfill.Data[0:backfill.Count]
		filled := sqlExecTx(transaction, context, string(value_23), nil)
		if filled.Error != nil {
			return filled.Error
		}
		versions := []any{5}
		recorded := sqlExecTx(transaction, context, "INSERT INTO server_storage_usage_version(singleton,version) VALUES(1,?1) ON CONFLICT(singleton) DO UPDATE SET version=excluded.version", versions)
		if recorded.Error != nil {
			return recorded.Error
		}
	}
	return sqlCommit(transaction)

}

func storageUsageReconcile(database *Database, context Context, user string) Error {
	arguments := [1]any{user}
	statement := storageUsageSchemaReconcile()
	if statement.Count == 0 {
		return errorsNew("could not build storage accounting reconciliation")
	}
	written := sqlExec(database, context, string(statement.Data[0:statement.Count]), arguments[:1:1])
	return written.Error

}
