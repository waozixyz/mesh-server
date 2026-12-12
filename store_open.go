package main

import (
	"database/sql"
	"strings"
)

type StoreOpenResult struct {
	Value *Database
	Error Error
}

func storeOpenOpenRaw(Driver string, Source string) StoreOpenResult {
	var result StoreOpenResult
	result.Value, result.Error = sql.Open(Driver, Source)
	return result
}

func storeOpenInitialize(database *Database, context Context) Error {
	err := storeSchemaEnsure(database, context)
	if err != nil {
		return err
	}
	value_0 := referralSchemaSchemaSQL()
	referralSchema := sqlExec(database, context, value_0, nil)
	if referralSchema.Error != nil {
		return referralSchema.Error
	}
	err = aliasCaseEnsure(database, context)
	if err != nil {
		return err
	}
	err = rewardMigrationEnsure(database, context)
	if err != nil {
		return err
	}
	value_2 := recordPackingSchemaSQL()
	packed := sqlExec(database, context, value_2, nil)
	if packed.Error != nil {
		return packed.Error
	}
	err = storageUsageEnsure(database, context)
	if err != nil {
		return err
	}
	value_4 := "CREATE INDEX IF NOT EXISTS server_record_page_order ON server_encrypted_records(user_id_hash,server_version,collection,id)"
	indexed := sqlExec(database, context, value_4, nil)
	if indexed.Error != nil {
		return indexed.Error
	}
	err = storeSchemaStorageSizes(database, context)
	if err != nil {
		return err
	}
	err = trustStoreEnsureSchema(database, context)
	if err != nil {
		return err
	}
	err = storeTimestampsCanonicalize(database, context)
	if err != nil {
		return err
	}
	err = habitMigrationAllAccounts(database, context)
	if err != nil {
		return err
	}
	err = tokenAssetsSeed(database, context)
	if err != nil {
		return err
	}
	err = appStoreSeedBuiltin(database, context)
	if err != nil {
		return err
	}
	return appStoreSeedEntity(database, context)
}

func storeOpenOpen(path string) StoreOpenResult {
	sqliteDriverInitialize()
	parts := []string{path, "?_busy_timeout=5000&_foreign_keys=on&_recursive_triggers=on"}
	opened := storeOpenOpenRaw("sqlite3", strings.Join(parts, ""))
	if opened.Error != nil {
		return opened
	}
	database := opened.Value
	database.SetMaxOpenConns(1)
	err := storeOpenInitialize(database, contextBackground())
	if err != nil {
		_ = database.Close()
		var result StoreOpenResult
		result.Error = err
		return result
	}
	return opened
}

func storeOpenClose(database *Database) Error {
	return database.Close()
}
