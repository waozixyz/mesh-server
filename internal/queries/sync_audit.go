package queries

var InsertSyncAuditSQL = `
INSERT INTO server_sync_audit(
	user_id_hash,client_id,app_id,protocol_version,since_server_version,client_clock,
	server_version,applied_json,remote_ops,full_snapshot_required,snapshot_reason,
	encrypted_payload,encrypted_payload_bytes)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)`
var RecentSQL = `
SELECT id,user_id_hash,client_id,app_id,protocol_version,since_server_version,client_clock,
       server_version,applied_json,remote_ops,full_snapshot_required,snapshot_reason,
       encrypted_payload,encrypted_payload_bytes,created_at
FROM server_sync_audit
WHERE user_id_hash=?1
ORDER BY id DESC
LIMIT ?2`
