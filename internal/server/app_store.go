package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mesh/internal/catalog"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/queries"
	"mesh/internal/wire"
)

type ManifestSequenceResult struct {
	Value int64
	Found bool
	Error error
}

type AppKeyResult struct {
	Value catalog.AppKey
	Found bool
	Error error
}

type AppKeysResult struct {
	Value []catalog.AppKey
	Error error
}

type TokenPoliciesResult struct {
	Value []catalog.TokenPolicy
	Error error
}

type TokenPolicyResult struct {
	Value catalog.TokenPolicy
	Found bool
	Error error
}

type TokenPolicyExistsResult struct {
	Value bool
	Error error
}

type AppResult struct {
	Value catalog.AppRegistration
	Found bool
	Error error
}

type AppsResult struct {
	Value []catalog.AppRegistration
	Error error
}

type CollectionsResult struct {
	Value []protocol.AppCollection
	Error error
}

type CapabilitiesResult struct {
	Value []string
	Error error
}

type ExistsResult struct {
	Value bool
	Error error
}

type appStoreTransactionResult struct {
	Value *sql.Tx
	Error error
}

type appStoreExecResult struct {
	Value sql.Result
	Error error
}

type appStoreRowsResult struct {
	Value *sql.Rows
	Error error
}

func appStoreBegin(database *sql.DB, ctx context.Context, options *sql.TxOptions) appStoreTransactionResult {
	var result appStoreTransactionResult
	result.Value, result.Error = database.BeginTx(ctx, options)
	return result
}

func appStoreDeleteByApp(transaction *sql.Tx, ctx context.Context, query string, appID string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, appID)
	return result
}

func appStoreInsertApp(transaction *sql.Tx, ctx context.Context, query string, appID string, name string, description string, homepage string, source string, key string, status string, schema int, minimum string, current string, compatibility string, features string, legacy string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, appID, name, description, homepage, source, key, status, schema, minimum, current, compatibility, features, legacy)
	return result
}

func appStoreInsertCollection(transaction *sql.Tx, ctx context.Context, query string, appID string, prefix string, visibility string, schema int, description string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, appID, prefix, visibility, schema, description)
	return result
}

func appStoreInsertCapability(transaction *sql.Tx, ctx context.Context, query string, appID string, capability string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, appID, capability)
	return result
}

func appStoreInsertPolicy(transaction *sql.Tx, ctx context.Context, query string, appID string, asset string, permission string, status string, legacy int64) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, appID, asset, permission, status, legacy)
	return result
}

func appStoreInsertManifest(transaction *sql.Tx, ctx context.Context, query string, appID string, version int, value string, hash string, signature string, approval string, expiry int64, status string) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, appID, version, value, hash, signature, approval, expiry, status)
	return result
}

func appStoreInsertKey(transaction *sql.Tx, ctx context.Context, query string, appID string, keyID string, algorithm string, key string, purpose string, status string, expiry int64) appStoreExecResult {
	var result appStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, appID, keyID, algorithm, key, purpose, status, expiry)
	return result
}

func appStoreQueryRows(database *sql.DB, ctx context.Context, query string, appID string) appStoreRowsResult {
	var result appStoreRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, appID)
	return result
}

func appStoreQueryAll(database *sql.DB, ctx context.Context, query string) appStoreRowsResult {
	var result appStoreRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query)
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
var ErrManifestOutdated error

func appStoreDecodeMetadata(features string, legacy string, app *catalog.AppRegistration) error {
	if strings.TrimSpace(features) != "" {
		err := json.Unmarshal([]byte(features), &app.Features)
		if err != nil {
			return err
		}
	}
	if strings.TrimSpace(legacy) != "" {
		err := json.Unmarshal([]byte(legacy), &app.LegacyProtocols)
		if err != nil {
			return err
		}
	}
	return nil
}

func appStoreHydrate(database *sql.DB, ctx context.Context, app *catalog.AppRegistration) error {
	collections := appStoreCollections(database, ctx, app.AppID)
	app.Collections = collections.Value
	if collections.Error != nil {
		return collections.Error
	}
	capabilities := appStoreCapabilities(database, ctx, app.AppID)
	app.Capabilities = capabilities.Value
	if capabilities.Error != nil {
		return capabilities.Error
	}
	return appStoreHydrateManifest(database, ctx, app)
}

func appStoreReplacePolicies(transaction *sql.Tx, ctx context.Context, appID string, policies []catalog.TokenPolicy) error {
	deleted := appStoreDeleteByApp(transaction, ctx, "DELETE FROM token_app_permissions WHERE app_id=?1", appID)
	if deleted.Error != nil {
		return deleted.Error
	}
	for _, policy := range policies {
		inserted := appStoreInsertPolicy(transaction, ctx, "INSERT INTO token_app_permissions(app_id,asset_id,permission,status,legacy_unsigned_until) VALUES(?1,?2,?3,?4,?5)", appID, policy.AssetID, policy.Permission, catalog.ManifestDefaultString(policy.Status, "active"), int64(policy.LegacyUnsignedUntil))
		if inserted.Error != nil {
			return inserted.Error
		}
	}
	return nil
}

func appStoreUpsertTransaction(transaction *sql.Tx, ctx context.Context, app catalog.AppRegistration) error {
	status := strings.TrimSpace(app.Status)
	features := wire.MarshalJSON(app.Features)
	if features.Error != nil {
		return features.Error
	}
	legacy := wire.MarshalJSON(app.LegacyProtocols)
	if legacy.Error != nil {
		return legacy.Error
	}
	if status == "" {
		status = "active"
	}
	statement := queries.WriteRegistration("VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)\n")
	if statement.Count == 0 {
		return errors.New("could not build app registration statement")
	}
	inserted := appStoreInsertApp(transaction, ctx, string(statement.Data[0:statement.Count]), app.AppID, app.DisplayName, app.Description, app.HomepageURL, app.SourceURL, app.PublicKey, status, int(app.AppSchemaVersion), app.MinClientVersion, app.CurrentVersion, app.CompatibilityUntil, string(features.Value), string(legacy.Value))
	if inserted.Error != nil {
		return inserted.Error
	}
	collections := appStoreDeleteByApp(transaction, ctx, "DELETE FROM server_app_collections WHERE app_id=?1", app.AppID)
	if collections.Error != nil {
		return collections.Error
	}
	for _, collection := range app.Collections {
		written := appStoreInsertCollection(transaction, ctx, "INSERT INTO server_app_collections(app_id,collection_prefix,visibility,schema_version,description) VALUES(?1,?2,?3,?4,?5)", app.AppID, collection.CollectionPrefix, collection.Visibility, int(collection.SchemaVersion), collection.Description)
		if written.Error != nil {
			return written.Error
		}
	}
	capabilities := appStoreDeleteByApp(transaction, ctx, "DELETE FROM server_app_capabilities WHERE app_id=?1", app.AppID)
	if capabilities.Error != nil {
		return capabilities.Error
	}
	for _, capability := range app.Capabilities {
		written := appStoreInsertCapability(transaction, ctx, "INSERT OR IGNORE INTO server_app_capabilities(app_id,capability) VALUES(?1,?2)", app.AppID, capability)
		if written.Error != nil {
			return written.Error
		}
	}
	return appStoreReplacePolicies(transaction, ctx, app.AppID, app.TokenPolicies)
}

func appStoreUpsert(database *sql.DB, ctx context.Context, app catalog.AppRegistration) error {
	begun := appStoreBegin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	err := appStoreUpsertTransaction(transaction, ctx, app)
	if err != nil {
		return err
	}
	return transaction.Commit()
}

func appStoreInstalledSequence(database importQueries, ctx context.Context, appID string) ManifestSequenceResult {
	return appStoreReadSequence(database.QueryRowContext(ctx, "SELECT manifest_json FROM server_app_manifests WHERE app_id=?1", appID))
}

func appStoreUpsertSignedManifest(database *sql.DB, ctx context.Context, value catalog.AppManifest, bytes []byte, hash string, signature string, approval string) error {
	begun := appStoreBegin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	if err := writeSignedManifest(transaction, ctx, value, bytes, hash, signature, approval); err != nil {
		return err
	}
	return transaction.Commit()
}

func writeSignedManifest(transaction *sql.Tx, ctx context.Context, value catalog.AppManifest, bytes []byte, hash string, signature string, approval string) error {
	installed := appStoreInstalledSequence(transaction, ctx, value.AppID)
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
	var app catalog.AppRegistration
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
	err := appStoreUpsertTransaction(transaction, ctx, app)
	if err != nil {
		return err
	}
	manifestSQL := `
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
	written := appStoreInsertManifest(transaction, ctx, manifestSQL, value.AppID, int(value.ManifestVersion), string(bytes), hash, signature, approval, int64(value.ExpiresAt), status)
	if written.Error != nil {
		return written.Error
	}
	deleted := appStoreDeleteByApp(transaction, ctx, "DELETE FROM server_app_keys WHERE app_id=?1", value.AppID)
	if deleted.Error != nil {
		return deleted.Error
	}
	for _, key := range value.Keys {
		inserted := appStoreInsertKey(transaction, ctx, "INSERT INTO server_app_keys(app_id,key_id,algorithm,public_key,purpose,status,expires_at) VALUES(?1,?2,?3,?4,?5,?6,?7)", value.AppID, key.KeyID, key.Algorithm, key.PublicKey, catalog.ManifestDefaultString(key.Purpose, "signing"), catalog.ManifestDefaultString(key.Status, "active"), int64(key.ExpiresAt))
		if inserted.Error != nil {
			return inserted.Error
		}
	}
	err = appStoreReplacePolicies(transaction, ctx, value.AppID, value.TokenPolicies)
	if err != nil {
		return err
	}
	return nil
}

func appStoreActiveKey(database *sql.DB, ctx context.Context, appID string, keyID string) AppKeyResult {
	var result AppKeyResult
	var key catalog.AppKey
	row := database.QueryRowContext(ctx, `
SELECT key_id,algorithm,public_key,purpose,status,expires_at,created_at
FROM server_app_keys WHERE app_id=?1 AND key_id=?2 AND status='active'
`, appID, keyID)
	err := row.Scan(&key.KeyID, &key.Algorithm, &key.PublicKey, &key.Purpose, &key.Status, &key.ExpiresAt, &key.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	if key.ExpiresAt > 0 && (time.Now().Unix() >
		key.ExpiresAt) {
		return result
	}
	result.Value = key
	result.Found = true
	return result
}

func appStoreHydrateManifest(database *sql.DB, ctx context.Context, app *catalog.AppRegistration) error {
	manifestJSON := ""
	row := database.QueryRowContext(ctx, `
SELECT manifest_version,manifest_json,manifest_hash,manifest_signature,approval_signature,expires_at
FROM server_app_manifests WHERE app_id=?1 AND status='active'
`, app.AppID)
	err := row.Scan(&app.ManifestVersion, &manifestJSON, &app.ManifestHash, &app.ManifestSignature, &app.ApprovalSignature, &app.ManifestExpiresAt)
	if err != nil && !errors.Is(err,
		sql.ErrNoRows) {
		return err
	}
	if manifestJSON != "" {
		var value catalog.AppManifest
		err = json.Unmarshal([]byte(manifestJSON), &value)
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
	keys := appStoreKeys(database, ctx, app.AppID)
	if keys.Error != nil {
		return keys.Error
	}
	app.Keys = keys.Value
	policies := appStorePolicies(database, ctx, app.AppID)
	if policies.Error != nil {
		return policies.Error
	}
	app.TokenPolicies = policies.Value
	return nil
}

func appStoreKeys(database *sql.DB, ctx context.Context, appID string) AppKeysResult {
	var result AppKeysResult
	queried := appStoreQueryRows(database, ctx, `
SELECT key_id,algorithm,public_key,purpose,status,expires_at,created_at
FROM server_app_keys WHERE app_id=?1 ORDER BY key_id
`, appID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	var keys []catalog.AppKey
	for rows.Next() {
		var key catalog.AppKey
		result.Error = rows.Scan(&key.KeyID, &key.Algorithm, &key.PublicKey, &key.Purpose, &key.Status, &key.ExpiresAt, &key.CreatedAt)
		if result.Error != nil {
			return result
		}
		keys = append(keys, key)
	}
	result.Value = keys
	result.Error = rows.Err()
	return result
}

func appStorePolicies(database *sql.DB, ctx context.Context, appID string) TokenPoliciesResult {
	var result TokenPoliciesResult
	queried := appStoreQueryRows(database, ctx, `
SELECT asset_id,permission,status,legacy_unsigned_until
FROM token_app_permissions WHERE app_id=?1 ORDER BY asset_id,permission
`, appID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	var policies []catalog.TokenPolicy
	for rows.Next() {
		var policy catalog.TokenPolicy
		result.Error = rows.Scan(&policy.AssetID, &policy.Permission, &policy.Status, &policy.LegacyUnsignedUntil)
		if result.Error != nil {
			return result
		}
		policies = append(policies, policy)
	}
	result.Value = policies
	result.Error = rows.Err()
	return result
}

func appStorePermission(database *sql.DB, ctx context.Context, appID string, asset string, permission string) TokenPolicyResult {
	var result TokenPolicyResult
	var policy catalog.TokenPolicy
	row := database.QueryRowContext(ctx, `
SELECT asset_id,permission,status,legacy_unsigned_until
FROM token_app_permissions
WHERE app_id=?1 AND asset_id=?2 AND permission=?3 AND status='active'
`, appID, asset, permission)
	err := row.Scan(&policy.AssetID, &policy.Permission, &policy.Status, &policy.LegacyUnsignedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	result.Value = policy
	result.Found = err == nil
	result.Error = err
	return result
}

func appStoreHasPolicy(database *sql.DB, ctx context.Context, appID string) TokenPolicyExistsResult {
	var result TokenPolicyExistsResult
	var count = 0
	row := database.QueryRowContext(ctx, "SELECT COUNT(*) FROM token_app_permissions WHERE app_id=?1", appID)
	result.Error = row.Scan(&count)
	result.Value = count > 0
	return result
}

func appStoreList(database *sql.DB, ctx context.Context) AppsResult {
	var result AppsResult
	queried := appStoreQueryAll(database, ctx, `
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
	defer dbutil.IgnoreCleanupError(rows.Close)
	apps := make([]catalog.AppRegistration, 0)
	for rows.Next() {
		var app catalog.AppRegistration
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
	result.Error = rows.Err()
	if result.Error != nil {
		return result
	}
	var index int64 = 0
	for index < int64(len(apps)) {
		result.Error = appStoreHydrate(database, ctx, &(apps[index]))
		if result.Error != nil {
			return result
		}
		index++
	}
	result.Value = apps
	return result
}

func appStoreByID(database *sql.DB, ctx context.Context, appID string) AppResult {
	var result AppResult
	var app catalog.AppRegistration
	features := ""
	legacy := ""
	row := database.QueryRowContext(ctx, `
SELECT app_id,display_name,description,homepage_url,source_url,public_key,status,
       app_schema_version,min_supported_client_version,current_client_version,
       compatibility_until,features_json,legacy_protocols_json,created_at,updated_at
FROM server_apps WHERE app_id=?1
`, appID)
	err := row.Scan(&app.AppID, &app.DisplayName, &app.Description, &app.HomepageURL, &app.SourceURL, &app.PublicKey, &app.Status, &app.AppSchemaVersion, &app.MinClientVersion, &app.CurrentVersion, &app.CompatibilityUntil, &features, &legacy, &app.CreatedAt, &app.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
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
	result.Error = appStoreHydrate(database, ctx, &app)
	if result.Error != nil {
		return result
	}
	result.Value = app
	result.Found = true
	return result
}

func appStoreExists(database *sql.DB, ctx context.Context, appID string) ExistsResult {
	var result ExistsResult
	var count = 0
	row := database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_apps WHERE app_id=?1 AND status='active')", appID)
	result.Error = row.Scan(&count)
	result.Value = count != 0
	return result
}

func appStoreAllowsLegacyProtocol(database *sql.DB, ctx context.Context, appID string, version int) ExistsResult {
	var result ExistsResult
	loaded := appStoreByID(database, ctx, appID)
	result.Error = loaded.Error
	if loaded.Error != nil || !loaded.Found {
		return result
	}
	today := time.Now().UTC().Format("2006-01-02")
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

func appStoreCollections(database *sql.DB, ctx context.Context, appID string) CollectionsResult {
	var result CollectionsResult
	queried := appStoreQueryRows(database, ctx, `
SELECT app_id,collection_prefix,visibility,schema_version,description,created_at
FROM server_app_collections WHERE app_id=?1 ORDER BY collection_prefix
`, appID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	collections := make([]protocol.AppCollection, 0)
	for rows.Next() {
		var collection protocol.AppCollection
		result.Error = rows.Scan(&collection.AppID, &collection.CollectionPrefix, &collection.Visibility, &collection.SchemaVersion, &collection.Description, &collection.CreatedAt)
		if result.Error != nil {
			return result
		}
		collections = append(collections, collection)
	}
	result.Value = collections
	result.Error = rows.Err()
	return result
}

func appStoreCapabilities(database *sql.DB, ctx context.Context, appID string) CapabilitiesResult {
	var result CapabilitiesResult
	queried := appStoreQueryRows(database, ctx, "SELECT capability FROM server_app_capabilities WHERE app_id=?1 ORDER BY capability", appID)
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	values := make([]string, 0)
	for rows.Next() {
		value := ""
		result.Error = rows.Scan(&value)
		if result.Error != nil {
			return result
		}
		values = append(values, value)
	}
	result.Value = values
	result.Error = rows.Err()
	return result
}

func appStoreOwnsCollection(database *sql.DB, ctx context.Context, appID string, collection string) ExistsResult {
	var result ExistsResult
	loaded := appStoreCollections(database, ctx, appID)
	result.Error = loaded.Error
	if loaded.Error != nil {
		return result
	}
	for _, item := range loaded.Value {
		if protocol.ScopeCollectionMatchesPrefix(collection, item.CollectionPrefix) {
			result.Value = true
			return result
		}
	}
	return result
}

func appStoreSeedRegistration(database *sql.DB, ctx context.Context, seedJSON string) error {
	var app catalog.AppRegistration
	decoded := json.Unmarshal([]byte(seedJSON), &app)
	if decoded != nil {
		return decoded
	}
	var signed = 0
	row := database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_app_manifests WHERE app_id=?1 AND status='active')", app.AppID)
	err := row.Scan(&signed)
	if err != nil || signed != 0 {
		return err
	}
	return appStoreUpsert(database, ctx, app)
}

func appStoreSeedBuiltin(database *sql.DB, ctx context.Context) error {
	return appStoreSeedRegistration(database, ctx, "{\n  \"app_id\": \"inbe\",\n  \"display_name\": \"Inner Breeze\",\n  \"description\": \"Breathing, meditation, and habit data.\",\n  \"homepage_url\": \"https://inbe.waozi.xyz/\",\n  \"source_url\": \"https://github.com/waozixyz/inbe\",\n  \"status\": \"active\",\n  \"app_schema_version\": 1,\n  \"min_supported_client_version\": \"0.0.0\",\n  \"current_client_version\": \"next\",\n  \"compatibility_until\": \"2027-12-12\",\n  \"collections\": [\n    {\"collection_prefix\":\"inbe.habits\",\"visibility\":\"private\",\"schema_version\":4,\"description\":\"Released v4 encrypted habit records.\"},\n    {\"collection_prefix\":\"inbe.habit_days\",\"visibility\":\"private\",\"schema_version\":4,\"description\":\"Released v4 encrypted habit-day records.\"},\n    {\"collection_prefix\":\"inbe.sessions\",\"visibility\":\"private\",\"schema_version\":4,\"description\":\"Released v4 encrypted session records.\"},\n    {\"collection_prefix\":\"private.inbe.v1.*\",\"visibility\":\"private\",\"schema_version\":1,\"description\":\"Future private Inbe records.\"},\n    {\"collection_prefix\":\"private.inbe.v1.elist-lists\",\"visibility\":\"private\",\"schema_version\":1,\"description\":\"Encrypted Inbe EList list records.\"},\n    {\"collection_prefix\":\"private.inbe.v1.elist-items\",\"visibility\":\"private\",\"schema_version\":1,\"description\":\"Encrypted Inbe EList item records.\"},\n    {\"collection_prefix\":\"shared.inbe.v1.*\",\"visibility\":\"shared\",\"schema_version\":1,\"description\":\"User-grantable Inbe records.\"},\n    {\"collection_prefix\":\"friends.inbe.v1.*\",\"visibility\":\"friends\",\"schema_version\":1,\"description\":\"Friend-visible Inbe records.\"},\n    {\"collection_prefix\":\"public.inbe.v1.*\",\"visibility\":\"public\",\"schema_version\":1,\"description\":\"Public Inbe records.\"},\n    {\"collection_prefix\":\"private.inbe.v2.lumi\",\"visibility\":\"private\",\"schema_version\":2,\"description\":\"Isolated encrypted Lumi history.\"}\n  ],\n  \"capabilities\": [\"sync\", \"encrypted-records\", \"profile-stats\", \"leaderboard\"],\n  \"features\": [\n    {\"id\":\"sync.private_records\",\"collections\":[\"private.inbe.v1.*\",\"inbe.habits\",\"inbe.habit_days\",\"inbe.sessions\",\"private.inbe.v2.lumi\"],\"requires_signed_tx\":true},\n    {\"id\":\"sync.elist\",\"collections\":[\"private.inbe.v1.elist-lists\",\"private.inbe.v1.elist-items\"],\"requires_signed_tx\":true},\n    {\"id\":\"sync.shared_records\",\"collections\":[\"shared.inbe.v1.*\"],\"requires_signed_tx\":true},\n    {\"id\":\"profile.stats\"}\n  ],\n  \"legacy_protocols\": [\n    {\"name\":\"inbe-typed-sync\",\"version\":5,\"status\":\"compatibility\",\"valid_until\":\"2027-12-12\"},\n    {\"name\":\"ksync-headers\",\"version\":5,\"status\":\"compatibility\",\"valid_until\":\"2027-12-12\"}\n  ],\n  \"token_policies\": [\n    {\"asset_id\":\"waozi:token\",\"permission\":\"spend\",\"status\":\"active\",\"legacy_unsigned_until\":1819756800},\n    {\"asset_id\":\"waozi:token\",\"permission\":\"purchase\",\"status\":\"active\",\"legacy_unsigned_until\":1819756800}\n  ]\n}\n")
}

func appStoreSeedEntity(database *sql.DB, ctx context.Context) error {
	return appStoreSeedRegistration(database, ctx, "{\n  \"app_id\": \"entity\",\n  \"display_name\": \"Entity\",\n  \"description\": \"The account's own data, shared by every app it uses.\",\n  \"source_url\": \"https://github.com/waozixyz/entity\",\n  \"status\": \"active\",\n  \"app_schema_version\": 1,\n  \"min_supported_client_version\": \"0.0.0\",\n  \"current_client_version\": \"next\",\n  \"collections\": [\n    {\"collection_prefix\":\"private.entity.v1.*\",\"visibility\":\"private\",\"schema_version\":1,\"description\":\"Private account data shared by the account's apps.\"}\n  ],\n  \"capabilities\": [\"sync\", \"encrypted-records\"],\n  \"features\": [\n    {\"id\":\"sync.entity_records\",\"collections\":[\"private.entity.v1.*\"],\"requires_signed_tx\":true}\n  ]\n}\n")
}

func appStoreReadSequence(row *sql.Row) ManifestSequenceResult {
	var result ManifestSequenceResult
	encoded := ""
	destinations := []any{&encoded}
	err := row.Scan(destinations...)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	result.Error = err
	if err != nil {
		return result
	}
	var installed catalog.AppManifest
	result.Error = json.Unmarshal([]byte(encoded), &installed)
	if result.Error != nil {
		return result
	}
	result.Value = installed.ManifestSequence
	result.Found = true
	return result
}

func init() {
	ErrManifestOutdated = errors.New("app manifest is older than the installed manifest")
}
