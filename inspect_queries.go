package main

var UsersQuery = `
SELECT user_id_hash, hex(public_key), created_at, last_seen_at
FROM server_users
ORDER BY last_seen_at DESC
`
var UserQuery = "\nSELECT hex(public_key), created_at, last_seen_at\nFROM server_users\nWHERE user_id_hash=?1\n"
var DoctorQuery = "\nSELECT created_at,last_seen_at\nFROM server_users\nWHERE user_id_hash=?1\n"
var CompactionQuery = "\nSELECT compacted_through_version\nFROM server_sync_compaction\nWHERE user_id_hash=?1\n"
var LegacyClientsQuery = `
SELECT COUNT(*)
FROM server_clients
WHERE user_id_hash=?1 AND protocol_version>0 AND protocol_version<5
`
var PayloadsQuery = "\nSELECT COUNT(*),SUM(LENGTH(payload_json))\nFROM server_encrypted_payloads\nWHERE user_id_hash=?1\n"
var FullSnapshotsQuery = `
SELECT COUNT(*)
FROM (
	SELECT full_snapshot_required
	FROM server_sync_audit
	WHERE user_id_hash=?1
	ORDER BY id DESC
	LIMIT 8
)
WHERE full_snapshot_required!=0
`
var ClientsQuery = `
SELECT client_id,protocol_version,last_login_at,last_sync_at,last_seen_server_version,last_client_clock
FROM server_clients
WHERE user_id_hash=?1
ORDER BY last_seen_at DESC,client_id
LIMIT 12
`
var AuditQuery = `
SELECT client_id,protocol_version,server_version,remote_ops,full_snapshot_required,
       snapshot_reason,encrypted_payload,encrypted_payload_bytes,created_at
FROM server_sync_audit
WHERE user_id_hash=?1
ORDER BY id DESC
LIMIT 8
`
var HabitsQuery = `
SELECT id, name, sync_mode, sync_activity, deleted_at, updated_at
FROM server_habits
WHERE user_id_hash=?1
ORDER BY sort_order, id
LIMIT 50
`
var SessionsQuery = `
SELECT id, started_at, local_date, topic, activity, deleted_at, updated_at
FROM server_sessions
WHERE user_id_hash=?1
ORDER BY started_at DESC
LIMIT 25
`

func inspectQueriesSummaryTables() [9]string {
	values := [9]string{"server_users", "server_habits", "server_habit_days", "server_sessions", "server_session_rounds", "server_meditation_logs", "server_encrypted_records", "server_encrypted_payloads", "server_sync_audit"}
	return values
}

func inspectQueriesUserTables() [6]string {
	values := [6]string{"server_habits", "server_habit_days", "server_sessions", "server_session_rounds", "server_meditation_logs", "server_encrypted_records"}
	return values
}

func inspectQueriesDoctorTables() [9]string {
	values := [9]string{"server_habits", "server_habit_days", "server_sessions", "server_meditation_logs", "server_encrypted_records", "server_encrypted_payloads", "server_sync_ops", "server_clients", "server_sync_audit"}
	return values
}
