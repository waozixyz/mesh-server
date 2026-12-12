package queries

var Active = `SELECT EXISTS(
 SELECT 1 FROM server_auth_sessions
 WHERE token_hash=?1 AND user_id_hash=?2 AND revoked_at='' AND expires_at>=?3
)
`
var Setting = "SELECT value FROM server_auth_settings WHERE name=?1"
var AccountCreated = "SELECT created_at FROM server_users WHERE user_id_hash=?1"
var AccountCreatedAndMigration = "SELECT u.created_at,s.value FROM server_users u,server_auth_settings s WHERE u.user_id_hash=?1 AND s.name='legacy_v1_started'"
var LegacyRevoked = "SELECT EXISTS(SELECT 1 FROM server_auth_legacy_revocations WHERE account_id=?1)"
var AccountTombstoned = "SELECT EXISTS(SELECT 1 FROM server_account_tombstones WHERE user_id_hash=?1)"
var RevokeBearer = `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND token_hash=?2 AND revoked_at=''
`
var RevokeSession = `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND session_id=?2 AND revoked_at=''
`
var RevokeDevice = `UPDATE server_auth_sessions
SET revoked_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND client_id=?2 AND revoked_at=''
`
var InitializeStarted = "INSERT OR IGNORE INTO server_auth_settings(name,value) VALUES(?1,CURRENT_TIMESTAMP)"
var InitializeDeadline = "INSERT OR IGNORE INTO server_auth_settings(name,value) VALUES(?1,?2)"
var RevokeLegacy = "INSERT OR IGNORE INTO server_auth_legacy_revocations(account_id,invalidated_at) VALUES(?1,?2)"
