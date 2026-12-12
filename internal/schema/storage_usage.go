package schema

import (
	"context"
	"database/sql"
	"errors"

	"mesh/internal/dbutil"
)

func StorageUsageEnsure(database *sql.DB, ctx context.Context) error {
	configured := dbutil.Exec(database, ctx, "PRAGMA recursive_triggers=ON", nil)
	if configured.Error != nil {
		return configured.Error
	}
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	var tables int32 = 0
	destinations := [1]any{&tables}
	err := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('server_storage_usage','server_storage_usage_version')").Scan(destinations[:1:1]...)
	if err != nil {
		return err
	}
	var version int32 = 0
	if tables == 2 {
		versions := [1]any{&version}
		err = transaction.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM server_storage_usage_version").Scan(versions[:1:1]...)
		if err != nil {
			return err
		}
	}
	if version > 5 {
		return transaction.Commit()
	}
	if version != 5 {
		drops := storageUsageSchemaDropTriggers()
		if drops.Count == 0 {
			return errors.New("could not build storage accounting migration")
		}
		removed := dbutil.ExecTx(transaction, ctx, string(drops.Data[0:drops.Count]), nil)
		if removed.Error != nil {
			return removed.Error
		}
	}
	triggers := storageUsageSchemaBuild()
	if triggers.Count == 0 {
		return errors.New("could not build storage accounting schema")
	}
	created := dbutil.ExecTx(transaction, ctx, string(triggers.Data[0:triggers.Count]), nil)
	if created.Error != nil {
		return created.Error
	}
	if version != 5 {
		backfill := storageUsageSchemaBackfill()
		if backfill.Count == 0 {
			return errors.New("could not build storage accounting backfill")
		}
		filled := dbutil.ExecTx(transaction, ctx, string(backfill.Data[0:backfill.Count]), nil)
		if filled.Error != nil {
			return filled.Error
		}
		versions := []any{5}
		recorded := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_storage_usage_version(singleton,version) VALUES(1,?1) ON CONFLICT(singleton) DO UPDATE SET version=excluded.version", versions)
		if recorded.Error != nil {
			return recorded.Error
		}
	}
	return transaction.Commit()
}

func StorageUsageReconcile(database *sql.DB, ctx context.Context, user string) error {
	arguments := [1]any{user}
	statement := storageUsageSchemaReconcile()
	if statement.Count == 0 {
		return errors.New("could not build storage accounting reconciliation")
	}
	written := dbutil.Exec(database, ctx, string(statement.Data[0:statement.Count]), arguments[:1:1])
	return written.Error
}
