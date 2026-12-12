package queries

import "mesh/internal/wire"

var InsertColumns = `INSERT INTO server_apps(app_id,display_name,description,homepage_url,source_url,public_key,status,app_schema_version,min_supported_client_version,current_client_version,compatibility_until,features_json,legacy_protocols_json)
`
var UpdateExisting = `ON CONFLICT(app_id) DO UPDATE SET
 display_name=excluded.display_name,
 description=excluded.description,
 homepage_url=excluded.homepage_url,
 source_url=excluded.source_url,
 public_key=excluded.public_key,
 status=excluded.status,
 app_schema_version=excluded.app_schema_version,
 min_supported_client_version=excluded.min_supported_client_version,
 current_client_version=excluded.current_client_version,
 compatibility_until=excluded.compatibility_until,
 features_json=excluded.features_json,
 legacy_protocols_json=excluded.legacy_protocols_json,
 updated_at=CURRENT_TIMESTAMP
`
var Parameters = "VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)\n"
var ClearAppCollectionsSQL = "DELETE FROM server_app_collections WHERE app_id=?1"
var ClearAppCapabilitiesSQL = "DELETE FROM server_app_capabilities WHERE app_id=?1"
var ClearAppTokenPoliciesSQL = "DELETE FROM token_app_permissions WHERE app_id=?1"
var InsertAppCollectionSQL = "INSERT INTO server_app_collections(app_id,collection_prefix,visibility,schema_version,description) VALUES(?1,?2,?3,?4,?5)"
var InsertAppCapabilitySQL = "INSERT OR IGNORE INTO server_app_capabilities(app_id,capability) VALUES(?1,?2)"
var InsertAppTokenPolicySQL = "INSERT INTO token_app_permissions(app_id,asset_id,permission,status,legacy_unsigned_until) VALUES(?1,?2,?3,?4,?5)"
var ManifestInsertSQL = `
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
var KeyInsertSQL = "INSERT INTO server_app_keys(app_id,key_id,algorithm,public_key,purpose,status,expires_at) VALUES(?1,?2,?3,?4,?5,?6,?7)"
var InstalledManifestSQL = "SELECT manifest_json FROM server_app_manifests WHERE app_id=?1"
var ClearAppKeysSQL = "DELETE FROM server_app_keys WHERE app_id=?1"

func WriteRegistration(values string) wire.Buffer {
	var statement wire.Buffer
	if !statement.AppendText(`INSERT INTO server_apps(app_id,display_name,description,homepage_url,source_url,public_key,status,app_schema_version,min_supported_client_version,current_client_version,compatibility_until,features_json,legacy_protocols_json)
`) || !statement.AppendText(values) || !statement.AppendText(`ON CONFLICT(app_id) DO UPDATE SET
 display_name=excluded.display_name,
 description=excluded.description,
 homepage_url=excluded.homepage_url,
 source_url=excluded.source_url,
 public_key=excluded.public_key,
 status=excluded.status,
 app_schema_version=excluded.app_schema_version,
 min_supported_client_version=excluded.min_supported_client_version,
 current_client_version=excluded.current_client_version,
 compatibility_until=excluded.compatibility_until,
 features_json=excluded.features_json,
 legacy_protocols_json=excluded.legacy_protocols_json,
 updated_at=CURRENT_TIMESTAMP
`) {
		return wire.Buffer{}
	}
	return statement
}
