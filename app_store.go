package main

import (
	"strings"
)

type ManifestSequenceResult struct {
	Value int64
	Found bool
	Error Error
}

type AppKeyResult struct {
	Value AppKey
	Found bool
	Error Error
}

type AppKeysResult struct {
	Value []AppKey
	Error Error
}

type TokenPoliciesResult struct {
	Value []TokenPolicy
	Error Error
}

type TokenPolicyResult struct {
	Value TokenPolicy
	Found bool
	Error Error
}

type TokenPolicyExistsResult struct {
	Value bool
	Error Error
}

type AppResult struct {
	Value AppRegistration
	Found bool
	Error Error
}

type AppsResult struct {
	Value []AppRegistration
	Error Error
}

type CollectionsResult struct {
	Value []AppCollection
	Error Error
}

type CapabilitiesResult struct {
	Value []string
	Error Error
}

type ExistsResult struct {
	Value bool
	Error Error
}

type appStoreTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

type appStoreExecResult struct {
	Value Result
	Error Error
}

type appStoreRowsResult struct {
	Value *Rows
	Error Error
}

func appStoreBegin(Database *Database, Context Context, Options *TransactionOptions) appStoreTransactionResult {
	var result appStoreTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

func appStoreDeleteByApp(Transaction *SQLTransaction, Context Context, Query string, AppID string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AppID)
	return result
}

func appStoreInsertApp(Transaction *SQLTransaction, Context Context, Query string, AppID string, Name string, Description string, Homepage string, Source string, Key string, Status string, Schema int, Minimum string, Current string, Compatibility string, Features string, Legacy string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AppID, Name, Description, Homepage, Source, Key, Status, Schema, Minimum, Current, Compatibility, Features, Legacy)
	return result
}

func appStoreInsertCollection(Transaction *SQLTransaction, Context Context, Query string, AppID string, Prefix string, Visibility string, Schema int, Description string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AppID, Prefix, Visibility, Schema, Description)
	return result
}

func appStoreInsertCapability(Transaction *SQLTransaction, Context Context, Query string, AppID string, Capability string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AppID, Capability)
	return result
}

func appStoreInsertPolicy(Transaction *SQLTransaction, Context Context, Query string, AppID string, Asset string, Permission string, Status string, Legacy int64) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AppID, Asset, Permission, Status, Legacy)
	return result
}

func appStoreInsertManifest(Transaction *SQLTransaction, Context Context, Query string, AppID string, Version int, Value string, Hash string, Signature string, Approval string, Expiry int64, Status string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AppID, Version, Value, Hash, Signature, Approval, Expiry, Status)
	return result
}

func appStoreInsertKey(Transaction *SQLTransaction, Context Context, Query string, AppID string, KeyID string, Algorithm string, Key string, Purpose string, Status string, Expiry int64) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, AppID, KeyID, Algorithm, Key, Purpose, Status, Expiry)
	return result
}

func appStoreQueryRows(Database *Database, Context Context, Query string, AppID string) appStoreRowsResult {
	var result appStoreRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, AppID)
	return result
}

func appStoreQueryAll(Database *Database, Context Context, Query string) appStoreRowsResult {
	var result appStoreRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query)
	return result
}

var EntityAppID = "entity"
var EntityCollections = "private.entity.v1.*"
var ActiveKeySQL = `
SELECT key_id,algorithm,public_key,purpose,status,expires_at,created_at
FROM server_app_keys WHERE app_id=?1 AND key_id=?2 AND status='active'
`
var PermissionSQL = `
SELECT asset_id,permission,status,legacy_unsigned_until
FROM token_app_permissions
WHERE app_id=?1 AND asset_id=?2 AND permission=?3 AND status='active'
`
var ErrManifestOutdated Error

func appStoreDecodeMetadata(features string, legacy string, app *AppRegistration) Error {
	if strings.TrimSpace(features) != "" {
		err := jsonUnmarshal([]byte(features), &app.Features)
		if err != nil {
			return err
		}
	}
	if strings.TrimSpace(legacy) != "" {
		err := jsonUnmarshal([]byte(legacy), &app.LegacyProtocols)
		if err != nil {
			return err
		}
	}
	return nil
}

func appStoreHydrate(database *Database, context Context, app *AppRegistration) Error {
	collections := appStoreCollections(database, context, app.AppID)
	app.Collections = collections.Value
	if collections.Error != nil {
		return collections.Error
	}
	capabilities := appStoreCapabilities(database, context, app.AppID)
	app.Capabilities = capabilities.Value
	if capabilities.Error != nil {
		return capabilities.Error
	}
	return appStoreHydrateManifest(database, context, app)
}

func appStoreReplacePolicies(transaction *SQLTransaction, context Context, appID string, policies []TokenPolicy) Error {
	deleted := appStoreDeleteByApp(transaction, context, "DELETE FROM token_app_permissions WHERE app_id=?1", appID)
	if deleted.Error != nil {
		return deleted.Error
	}
	for _, policy := range policies {
		inserted := appStoreInsertPolicy(transaction, context, "INSERT INTO token_app_permissions(app_id,asset_id,permission,status,legacy_unsigned_until) VALUES(?1,?2,?3,?4,?5)", appID, policy.AssetID, policy.Permission, manifestDefaultString(policy.Status, "active"), int64(policy.LegacyUnsignedUntil))
		if inserted.Error != nil {
			return inserted.Error
		}
	}
	return nil
}

func appStoreUpsertTransaction(transaction *SQLTransaction, context Context, app AppRegistration) Error {
	status := strings.TrimSpace(app.Status)
	features := jsonMarshal(app.Features)
	if features.Error != nil {
		return features.Error
	}
	legacy := jsonMarshal(app.LegacyProtocols)
	if legacy.Error != nil {
		return legacy.Error
	}
	if status == "" {
		status = "active"
	}
	statement := appRegistrationSqlWrite("VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)\n")
	if statement.Count == 0 {
		return errorsNew("could not build app registration statement")
	}
	var value_3 = statement.Data[0:statement.Count]
	value_4 := app.AppID
	value_5 := app.DisplayName
	value_6 := app.Description
	value_7 := app.HomepageURL
	value_8 := app.SourceURL
	value_9 := app.PublicKey
	var value_10 = app.AppSchemaVersion
	value_11 := app.MinClientVersion
	value_12 := app.CurrentVersion
	value_13 := app.CompatibilityUntil
	inserted := appStoreInsertApp(transaction, context, string(value_3), value_4, value_5, value_6, value_7, value_8, value_9, status, int(value_10), value_11, value_12, value_13, string(features.Value), string(legacy.Value))
	if inserted.Error != nil {
		return inserted.Error
	}
	collections := appStoreDeleteByApp(transaction, context, "DELETE FROM server_app_collections WHERE app_id=?1", app.AppID)
	if collections.Error != nil {
		return collections.Error
	}
	for _, collection := range app.Collections {
		written := appStoreInsertCollection(transaction, context, "INSERT INTO server_app_collections(app_id,collection_prefix,visibility,schema_version,description) VALUES(?1,?2,?3,?4,?5)", app.AppID, collection.CollectionPrefix, collection.Visibility, int(collection.SchemaVersion), collection.Description)
		if written.Error != nil {
			return written.Error
		}
	}
	capabilities := appStoreDeleteByApp(transaction, context, "DELETE FROM server_app_capabilities WHERE app_id=?1", app.AppID)
	if capabilities.Error != nil {
		return capabilities.Error
	}
	for _, capability := range app.Capabilities {
		written := appStoreInsertCapability(transaction, context, "INSERT OR IGNORE INTO server_app_capabilities(app_id,capability) VALUES(?1,?2)", app.AppID, capability)
		if written.Error != nil {
			return written.Error
		}
	}
	return appStoreReplacePolicies(transaction, context, app.AppID, app.TokenPolicies)

}

func appStoreUpsert(database *Database, context Context, app AppRegistration) Error {
	begun := appStoreBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	err := appStoreUpsertTransaction(transaction, context, app)
	if err != nil {
		return err
	}
	return sqlCommit(transaction)
}

func appStoreInstalledSequence(database importQueries, ctx Context, appID string) ManifestSequenceResult {
	return appStoreReadSequence(database.QueryRowContext(ctx, "SELECT manifest_json FROM server_app_manifests WHERE app_id=?1", appID))
}

func appStoreUpsertSignedManifest(database *Database, context Context, value AppManifest, bytes []byte, hash string, signature string, approval string) Error {
	begun := appStoreBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	if err := writeSignedManifest(transaction, context, value, bytes, hash, signature, approval); err != nil {
		return err
	}
	return transaction.Commit()
}

func writeSignedManifest(transaction *SQLTransaction, context Context, value AppManifest, bytes []byte, hash string, signature string, approval string) error {
	installed := appStoreInstalledSequence(transaction, context, value.AppID)
	if installed.Error != nil {
		return installed.Error
	}
	if installed.Found && value.ManifestSequence < installed.Value {
		return ErrManifestOutdated
	}
	status := value.Status
	if status == "" {
		status = "active"
	}
	var app AppRegistration
	app.AppID = value.AppID
	app.DisplayName = value.DisplayName
	app.Description = value.Description
	app.HomepageURL = value.HomepageURL
	app.SourceURL = value.SourceURL
	app.Status = status
	app.AppSchemaVersion = value.AppSchemaVersion
	app.MinClientVersion = value.MinClientVersion
	app.CurrentVersion = value.CurrentVersion
	app.CompatibilityUntil = value.CompatibilityUntil
	app.Collections = value.Collections
	app.Capabilities = value.Capabilities
	app.Features = value.Features
	app.LegacyProtocols = value.LegacyProtocols
	app.TokenPolicies = value.TokenPolicies
	if len(value.Keys) > 0 {
		app.PublicKey = (value.Keys[0]).PublicKey
	}
	err := appStoreUpsertTransaction(transaction, context, app)
	if err != nil {
		return err
	}
	value_18 := `
INSERT INTO server_app_manifests(app_id,manifest_version,manifest_json,manifest_hash,manifest_signature,approval_signature,expires_at,status)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8)
ON CONFLICT(app_id) DO UPDATE SET
 manifest_version=excluded.manifest_version,
 manifest_json=excluded.manifest_json,
 manifest_hash=excluded.manifest_hash,
 manifest_signature=excluded.manifest_signature,
 approval_signature=excluded.approval_signature,
 expires_at=excluded.expires_at,
 status=excluded.status,
 updated_at=CURRENT_TIMESTAMP
`
	value_19 := value.AppID
	var value_20 = value.ManifestVersion
	value_21 := string(bytes)
	written := appStoreInsertManifest(transaction, context, value_18, value_19, int(value_20), value_21, hash, signature, approval, int64(value.ExpiresAt), status)
	if written.Error != nil {
		return written.Error
	}
	deleted := appStoreDeleteByApp(transaction, context, "DELETE FROM server_app_keys WHERE app_id=?1", value.AppID)
	if deleted.Error != nil {
		return deleted.Error
	}
	for _, key := range value.Keys {
		inserted := appStoreInsertKey(transaction, context, "INSERT INTO server_app_keys(app_id,key_id,algorithm,public_key,purpose,status,expires_at) VALUES(?1,?2,?3,?4,?5,?6,?7)", value.AppID, key.KeyID, key.Algorithm, key.PublicKey, manifestDefaultString(key.Purpose, "signing"), manifestDefaultString(key.Status, "active"), int64(key.ExpiresAt))
		if inserted.Error != nil {
			return inserted.Error
		}
	}
	err = appStoreReplacePolicies(transaction, context, value.AppID, value.TokenPolicies)
	if err != nil {
		return err
	}
	return nil
}

func appStoreActiveKey(database *Database, context Context, appID string, keyID string) AppKeyResult {
	var result AppKeyResult
	var key AppKey
	row := database.QueryRowContext(context, `
SELECT key_id,algorithm,public_key,purpose,status,expires_at,created_at
FROM server_app_keys WHERE app_id=?1 AND key_id=?2 AND status='active'
`, appID, keyID)
	err := row.Scan(&key.KeyID, &key.Algorithm, &key.PublicKey, &key.Purpose, &key.Status, &key.ExpiresAt, &key.CreatedAt)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	if key.ExpiresAt > 0 && (timeUnix(timeNow()) >
		key.ExpiresAt) {
		return result
	}
	result.Value = key
	result.Found = true
	return result
}

func appStoreHydrateManifest(database *Database, context Context, app *AppRegistration) Error {
	manifestJSON := ""
	row := database.QueryRowContext(context, `
SELECT manifest_version,manifest_json,manifest_hash,manifest_signature,approval_signature,expires_at
FROM server_app_manifests WHERE app_id=?1 AND status='active'
`, app.AppID)
	err := row.Scan(&app.ManifestVersion, &manifestJSON, &app.ManifestHash, &app.ManifestSignature, &app.ApprovalSignature, &app.ManifestExpiresAt)
	if err != nil && !errorsIs(err,
		sqlNoRows()) {
		return err
	}
	if manifestJSON != "" {
		var value AppManifest
		err = jsonUnmarshal([]byte(manifestJSON), &value)
		if err != nil {
			return err
		}
		app.AppSchemaVersion = value.AppSchemaVersion
		app.MinClientVersion = value.MinClientVersion
		app.CurrentVersion = value.CurrentVersion
		app.CompatibilityUntil = value.CompatibilityUntil
		app.Features = value.Features
		app.LegacyProtocols = value.LegacyProtocols
	}
	keys := appStoreKeys(database, context, app.AppID)
	if keys.Error != nil {
		return keys.Error
	}
	app.Keys = keys.Value
	policies := appStorePolicies(database, context, app.AppID)
	if policies.Error != nil {
		return policies.Error
	}
	app.TokenPolicies = policies.Value
	return nil
}

func appStoreKeys(database *Database, context Context, appID string) AppKeysResult {
	var result AppKeysResult
	queried := appStoreQueryRows(database, context, `
SELECT key_id,algorithm,public_key,purpose,status,expires_at,created_at
FROM server_app_keys WHERE app_id=?1 ORDER BY key_id
`, appID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	var keys []AppKey
	for sqlNext(rows) {
		var key AppKey
		result.Error = rows.Scan(&key.KeyID, &key.Algorithm, &key.PublicKey, &key.Purpose, &key.Status, &key.ExpiresAt, &key.CreatedAt)
		if result.Error != nil {
			return result
		}
		keys = append(keys, key)
	}
	result.Value = keys
	result.Error = sqlRowsError(rows)
	return result
}

func appStorePolicies(database *Database, context Context, appID string) TokenPoliciesResult {
	var result TokenPoliciesResult
	queried := appStoreQueryRows(database, context, `
SELECT asset_id,permission,status,legacy_unsigned_until
FROM token_app_permissions WHERE app_id=?1 ORDER BY asset_id,permission
`, appID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	var policies []TokenPolicy
	for sqlNext(rows) {
		var policy TokenPolicy
		result.Error = rows.Scan(&policy.AssetID, &policy.Permission, &policy.Status, &policy.LegacyUnsignedUntil)
		if result.Error != nil {
			return result
		}
		policies = append(policies, policy)
	}
	result.Value = policies
	result.Error = sqlRowsError(rows)
	return result
}

func appStorePermission(database *Database, context Context, appID string, asset string, permission string) TokenPolicyResult {
	var result TokenPolicyResult
	var policy TokenPolicy
	row := database.QueryRowContext(context, `
SELECT asset_id,permission,status,legacy_unsigned_until
FROM token_app_permissions
WHERE app_id=?1 AND asset_id=?2 AND permission=?3 AND status='active'
`, appID, asset, permission)
	err := row.Scan(&policy.AssetID, &policy.Permission, &policy.Status, &policy.LegacyUnsignedUntil)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	result.Value = policy
	result.Found = err == nil
	result.Error = err
	return result
}

func appStoreHasPolicy(database *Database, context Context, appID string) TokenPolicyExistsResult {
	var result TokenPolicyExistsResult
	var count = 0
	row := database.QueryRowContext(context, "SELECT COUNT(*) FROM token_app_permissions WHERE app_id=?1", appID)
	result.Error = row.Scan(&count)
	result.Value = count > 0
	return result
}

func appStoreList(database *Database, context Context) AppsResult {
	var result AppsResult
	queried := appStoreQueryAll(database, context, `
SELECT app_id,display_name,description,homepage_url,source_url,public_key,status,
       app_schema_version,min_supported_client_version,current_client_version,
       compatibility_until,features_json,legacy_protocols_json,created_at,updated_at
FROM server_apps ORDER BY app_id
`)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	apps := make([]AppRegistration, 0)
	for sqlNext(rows) {
		var app AppRegistration
		features := ""
		legacy := ""
		result.Error = rows.Scan(&app.AppID, &app.DisplayName, &app.Description, &app.HomepageURL, &app.SourceURL, &app.PublicKey, &app.Status, &app.AppSchemaVersion, &app.MinClientVersion, &app.CurrentVersion, &app.CompatibilityUntil, &features, &legacy, &app.CreatedAt, &app.UpdatedAt)
		if result.Error != nil {
			return result
		}
		result.Error = appStoreDecodeMetadata(features, legacy, &app)
		if result.Error != nil {
			return result
		}
		apps = append(apps, app)
	}
	result.Error = sqlRowsError(rows)
	if result.Error != nil {
		return result
	}
	var index int64 = 0
	for index < int64(len(apps)) {
		result.Error = appStoreHydrate(database, context, &(apps[index]))
		if result.Error != nil {
			return result
		}
		index++
	}
	result.Value = apps
	return result
}

func appStoreByID(database *Database, context Context, appID string) AppResult {
	var result AppResult
	var app AppRegistration
	features := ""
	legacy := ""
	row := database.QueryRowContext(context, `
SELECT app_id,display_name,description,homepage_url,source_url,public_key,status,
       app_schema_version,min_supported_client_version,current_client_version,
       compatibility_until,features_json,legacy_protocols_json,created_at,updated_at
FROM server_apps WHERE app_id=?1
`, appID)
	err := row.Scan(&app.AppID, &app.DisplayName, &app.Description, &app.HomepageURL, &app.SourceURL, &app.PublicKey, &app.Status, &app.AppSchemaVersion, &app.MinClientVersion, &app.CurrentVersion, &app.CompatibilityUntil, &features, &legacy, &app.CreatedAt, &app.UpdatedAt)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	result.Error = appStoreDecodeMetadata(features, legacy, &app)
	if result.Error != nil {
		return result
	}
	result.Error = appStoreHydrate(database, context, &app)
	if result.Error != nil {
		return result
	}
	result.Value = app
	result.Found = true
	return result
}

func appStoreExists(database *Database, context Context, appID string) ExistsResult {
	var result ExistsResult
	var count = 0
	row := database.QueryRowContext(context, "SELECT EXISTS(SELECT 1 FROM server_apps WHERE app_id=?1 AND status='active')", appID)
	result.Error = row.Scan(&count)
	result.Value = count != 0
	return result
}

func appStoreAllowsLegacyProtocol(database *Database, context Context, appID string, version int) ExistsResult {
	var result ExistsResult
	loaded := appStoreByID(database, context, appID)
	result.Error = loaded.Error
	if loaded.Error != nil || !loaded.Found {
		return result
	}
	today := timeFormat(timeUTC(timeNow()), "2006-01-02")
	for _, legacy := range loaded.Value.LegacyProtocols {
		if legacy.Status != "compatibility" && legacy.Status != "active" {
			continue
		}
		if legacy.Version > 0 && version > legacy.Version {
			continue
		}
		if strings.Compare(legacy.ValidUntil, today) >= 0 {
			result.Value = true
			return result
		}
	}
	result.Value = loaded.Value.CompatibilityUntil != "" && strings.Compare(loaded.Value.CompatibilityUntil, today) >= 0
	return result
}

func appStoreCollections(database *Database, context Context, appID string) CollectionsResult {
	var result CollectionsResult
	queried := appStoreQueryRows(database, context, `
SELECT app_id,collection_prefix,visibility,schema_version,description,created_at
FROM server_app_collections WHERE app_id=?1 ORDER BY collection_prefix
`, appID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	collections := make([]AppCollection, 0)
	for sqlNext(rows) {
		var collection AppCollection
		result.Error = rows.Scan(&collection.AppID, &collection.CollectionPrefix, &collection.Visibility, &collection.SchemaVersion, &collection.Description, &collection.CreatedAt)
		if result.Error != nil {
			return result
		}
		collections = append(collections, collection)
	}
	result.Value = collections
	result.Error = sqlRowsError(rows)
	return result
}

func appStoreCapabilities(database *Database, context Context, appID string) CapabilitiesResult {
	var result CapabilitiesResult
	queried := appStoreQueryRows(database, context, "SELECT capability FROM server_app_capabilities WHERE app_id=?1 ORDER BY capability", appID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	values := make([]string, 0)
	for sqlNext(rows) {
		value := ""
		result.Error = rows.Scan(&value)
		if result.Error != nil {
			return result
		}
		values = append(values, value)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}

func appStoreOwnsCollection(database *Database, context Context, appID string, collection string) ExistsResult {
	var result ExistsResult
	loaded := appStoreCollections(database, context, appID)
	result.Error = loaded.Error
	if loaded.Error != nil {
		return result
	}
	for _, item := range loaded.Value {
		if scopeCollectionMatchesPrefix(collection, item.CollectionPrefix) {
			result.Value = true
			return result
		}
	}
	return result
}

func appStoreSeedRegistration(database *Database, context Context, seedJSON string) Error {
	var app AppRegistration
	decoded := jsonUnmarshal([]byte(seedJSON), &app)
	if decoded != nil {
		return decoded
	}
	var signed = 0
	row := database.QueryRowContext(context, "SELECT EXISTS(SELECT 1 FROM server_app_manifests WHERE app_id=?1 AND status='active')", app.AppID)
	err := row.Scan(&signed)
	if err != nil || signed != 0 {
		return err
	}
	return appStoreUpsert(database, context, app)
}

func appStoreSeedBuiltin(database *Database, context Context) Error {
	return appStoreSeedRegistration(database, context, "{\n  \"app_id\": \"inbe\",\n  \"display_name\": \"Inner Breeze\",\n  \"description\": \"Breathing, meditation, and habit data.\",\n  \"homepage_url\": \"https://inbe.waozi.xyz/\",\n  \"source_url\": \"https://github.com/waozixyz/inbe\",\n  \"status\": \"active\",\n  \"app_schema_version\": 1,\n  \"min_supported_client_version\": \"0.0.0\",\n  \"current_client_version\": \"next\",\n  \"compatibility_until\": \"2027-12-12\",\n  \"collections\": [\n    {\"collection_prefix\":\"inbe.habits\",\"visibility\":\"private\",\"schema_version\":4,\"description\":\"Released v4 encrypted habit records.\"},\n    {\"collection_prefix\":\"inbe.habit_days\",\"visibility\":\"private\",\"schema_version\":4,\"description\":\"Released v4 encrypted habit-day records.\"},\n    {\"collection_prefix\":\"inbe.sessions\",\"visibility\":\"private\",\"schema_version\":4,\"description\":\"Released v4 encrypted session records.\"},\n    {\"collection_prefix\":\"private.inbe.v1.*\",\"visibility\":\"private\",\"schema_version\":1,\"description\":\"Future private Inbe records.\"},\n    {\"collection_prefix\":\"private.inbe.v1.elist-lists\",\"visibility\":\"private\",\"schema_version\":1,\"description\":\"Encrypted Inbe EList list records.\"},\n    {\"collection_prefix\":\"private.inbe.v1.elist-items\",\"visibility\":\"private\",\"schema_version\":1,\"description\":\"Encrypted Inbe EList item records.\"},\n    {\"collection_prefix\":\"shared.inbe.v1.*\",\"visibility\":\"shared\",\"schema_version\":1,\"description\":\"User-grantable Inbe records.\"},\n    {\"collection_prefix\":\"friends.inbe.v1.*\",\"visibility\":\"friends\",\"schema_version\":1,\"description\":\"Friend-visible Inbe records.\"},\n    {\"collection_prefix\":\"public.inbe.v1.*\",\"visibility\":\"public\",\"schema_version\":1,\"description\":\"Public Inbe records.\"},\n    {\"collection_prefix\":\"private.inbe.v2.lumi\",\"visibility\":\"private\",\"schema_version\":2,\"description\":\"Isolated encrypted Lumi history.\"}\n  ],\n  \"capabilities\": [\"sync\", \"encrypted-records\", \"profile-stats\", \"leaderboard\"],\n  \"features\": [\n    {\"id\":\"sync.private_records\",\"collections\":[\"private.inbe.v1.*\",\"inbe.habits\",\"inbe.habit_days\",\"inbe.sessions\",\"private.inbe.v2.lumi\"],\"requires_signed_tx\":true},\n    {\"id\":\"sync.elist\",\"collections\":[\"private.inbe.v1.elist-lists\",\"private.inbe.v1.elist-items\"],\"requires_signed_tx\":true},\n    {\"id\":\"sync.shared_records\",\"collections\":[\"shared.inbe.v1.*\"],\"requires_signed_tx\":true},\n    {\"id\":\"profile.stats\"}\n  ],\n  \"legacy_protocols\": [\n    {\"name\":\"inbe-typed-sync\",\"version\":5,\"status\":\"compatibility\",\"valid_until\":\"2027-12-12\"},\n    {\"name\":\"ksync-headers\",\"version\":5,\"status\":\"compatibility\",\"valid_until\":\"2027-12-12\"}\n  ],\n  \"token_policies\": [\n    {\"asset_id\":\"waozi:token\",\"permission\":\"spend\",\"status\":\"active\",\"legacy_unsigned_until\":1819756800},\n    {\"asset_id\":\"waozi:token\",\"permission\":\"purchase\",\"status\":\"active\",\"legacy_unsigned_until\":1819756800}\n  ]\n}\n")
}

func appStoreSeedEntity(database *Database, context Context) Error {
	return appStoreSeedRegistration(database, context, "{\n  \"app_id\": \"entity\",\n  \"display_name\": \"Entity\",\n  \"description\": \"The account's own data, shared by every app it uses.\",\n  \"source_url\": \"https://github.com/waozixyz/entity\",\n  \"status\": \"active\",\n  \"app_schema_version\": 1,\n  \"min_supported_client_version\": \"0.0.0\",\n  \"current_client_version\": \"next\",\n  \"collections\": [\n    {\"collection_prefix\":\"private.entity.v1.*\",\"visibility\":\"private\",\"schema_version\":1,\"description\":\"Private account data shared by the account's apps.\"}\n  ],\n  \"capabilities\": [\"sync\", \"encrypted-records\"],\n  \"features\": [\n    {\"id\":\"sync.entity_records\",\"collections\":[\"private.entity.v1.*\"],\"requires_signed_tx\":true}\n  ]\n}\n")
}

func appStoreReadSequence(row *Row) ManifestSequenceResult {
	var result ManifestSequenceResult
	encoded := ""
	destinations := []any{&encoded}
	err := sqlScanRow(row, destinations)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	result.Error = err
	if err != nil {
		return result
	}
	var installed AppManifest
	result.Error = jsonUnmarshal([]byte(encoded), &installed)
	if result.Error != nil {
		return result
	}
	result.Value = installed.ManifestSequence
	result.Found = true
	return result
}

func init() {
	ErrManifestOutdated = errorsNew("app manifest is older than the installed manifest")
}
