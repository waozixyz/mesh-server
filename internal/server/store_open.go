package server

import (
	"context"
	"database/sql"
	"strings"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/schema"
)

type StoreOpenResult struct {
	Value *sql.DB
	Error error
}

// recordSizeIndexSQL covers the storage totals of the public node report, so
// that a report does not read every ciphertext on the only connection. SQLite
// uses it only while the expression matches the sum in storeStatsApps.
const recordSizeIndexSQL = `CREATE INDEX IF NOT EXISTS server_record_sizes ON server_encrypted_records(collection,
	LENGTH(collection)+LENGTH(id)+LENGTH(key_id)+LENGTH(nonce)+LENGTH(ciphertext)+LENGTH(content_hash)+LENGTH(parent_id))`

func storeOpenOpenRaw(driver string, source string) StoreOpenResult {
	var result StoreOpenResult
	result.Value, result.Error = sql.Open(driver, source)
	return result
}

func storeOpenInitialize(database *sql.DB, ctx context.Context) error {
	err := schema.Ensure(database, ctx)
	if err != nil {
		return err
	}
	referralSQL := schema.ReferralSQL()
	referralSchema := dbutil.Exec(database, ctx, referralSQL, nil)
	if referralSchema.Error != nil {
		return referralSchema.Error
	}
	err = aliasCaseEnsure(database, ctx)
	if err != nil {
		return err
	}
	err = rewardMigrationEnsure(database, ctx)
	if err != nil {
		return err
	}
	packedSQL := recordPackingSchemaSQL()
	packed := dbutil.Exec(database, ctx, packedSQL, nil)
	if packed.Error != nil {
		return packed.Error
	}
	err = schema.StorageUsageEnsure(database, ctx)
	if err != nil {
		return err
	}
	indexed := dbutil.Exec(database, ctx, "CREATE INDEX IF NOT EXISTS server_record_page_order ON server_encrypted_records(user_id_hash,server_version,collection,id)", nil)
	if indexed.Error != nil {
		return indexed.Error
	}
	sized := dbutil.Exec(database, ctx, recordSizeIndexSQL, nil)
	if sized.Error != nil {
		return sized.Error
	}
	err = schema.StorageSizes(database, ctx)
	if err != nil {
		return err
	}
	err = trustStoreEnsureSchema(database, ctx)
	if err != nil {
		return err
	}
	passwords := dbutil.Exec(database, ctx, schema.AccountPasswordSQL, nil)
	if passwords.Error != nil {
		return passwords.Error
	}
	err = schema.StoreTimestampsCanonicalize(database, ctx)
	if err != nil {
		return err
	}
	err = habitMigrationAllAccounts(database, ctx)
	if err != nil {
		return err
	}
	err = ledger.TokenAssetsSeed(database, ctx)
	if err != nil {
		return err
	}
	err = appStoreSeedBuiltin(database, ctx)
	if err != nil {
		return err
	}
	return appStoreSeedEntity(database, ctx)
}

func openDatabase(path string) StoreOpenResult {
	// The server has about 400 fixed queries. The cache never evicts, so its
	// size leaves room for all of them.
	parts := []string{path, "?_busy_timeout=5000&_foreign_keys=on&_recursive_triggers=on&_stmt_cache_size=512"}
	opened := storeOpenOpenRaw("sqlite3", strings.Join(parts, ""))
	if opened.Error != nil {
		return opened
	}
	database := opened.Value
	database.SetMaxOpenConns(1)
	err := storeOpenInitialize(database, context.Background())
	if err != nil {
		_ = database.Close()
		var result StoreOpenResult
		result.Error = err
		return result
	}
	return opened
}

func closeDatabase(database *sql.DB) error {
	return database.Close()
}
