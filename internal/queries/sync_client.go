// Package queries contains SQL statements shared by the server’s storage
// operations.
package queries

var RecordLogin = `
INSERT INTO server_clients(user_id_hash,client_id,last_seen_at,last_login_at)
VALUES(?1,?2,?3,?3)
ON CONFLICT(user_id_hash,client_id) DO UPDATE SET
	last_seen_at=excluded.last_seen_at,
	last_login_at=excluded.last_login_at`
var LegacySQL = `
SELECT client_id
FROM server_clients
WHERE user_id_hash=?1 AND protocol_version<?2
ORDER BY last_seen_at DESC,client_id`
var CompactedSQL = "\nSELECT compacted_through_version\nFROM server_sync_compaction\nWHERE user_id_hash=?1"
var RecordSync = `
INSERT INTO server_clients(user_id_hash,client_id,last_seen_at,last_sync_at,last_since_server_version,last_seen_server_version,protocol_version,last_client_clock)
VALUES(?1,?2,?3,?3,?4,?5,?6,?7)
ON CONFLICT(user_id_hash,client_id) DO UPDATE SET
	last_seen_at=excluded.last_seen_at,
	last_sync_at=excluded.last_sync_at,
	last_since_server_version=excluded.last_since_server_version,
	last_seen_server_version=excluded.last_seen_server_version,
	protocol_version=excluded.protocol_version,
	last_client_clock=excluded.last_client_clock`
