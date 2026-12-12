package queries

var EnsureVersion = "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)"
var ReadVersion = "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1"
var ReadNewVersion = "SELECT server_version FROM server_sync_state WHERE user_id_hash=?1"
var Touch = "UPDATE server_users SET last_seen_at=?2 WHERE user_id_hash=?1"
var ClearTombstone = "DELETE FROM server_account_tombstones WHERE user_id_hash=?1"
var WriteTombstone = `
INSERT INTO server_account_tombstones(user_id_hash,deleted_at)
VALUES(?1,CURRENT_TIMESTAMP)
ON CONFLICT(user_id_hash) DO UPDATE SET deleted_at=CURRENT_TIMESTAMP`
var DisableMoneroAddresses = `
UPDATE monero_account_addresses SET disabled_at=CURRENT_TIMESTAMP
WHERE account_id=?1 AND disabled_at=''`
var DeleteChatUsage = "DELETE FROM server_chat_usage WHERE account_id=?1"
var DeleteBackup = "DELETE FROM server_account_backups WHERE user_id_hash=?1"
var DeletePasskeys = "DELETE FROM server_account_passkeys WHERE user_id_hash=?1"
var DeleteGoogleLinks = "DELETE FROM server_account_google WHERE user_id_hash=?1"
var DeleteUser = "DELETE FROM server_users WHERE user_id_hash=?1"
