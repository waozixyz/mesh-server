package queries

var ReadBackupSecretSQL = "SELECT secret FROM server_account_backup_secret WHERE id=1"
var CreateBackupSecretSQL = "INSERT OR IGNORE INTO server_account_backup_secret(id,secret) VALUES(1,?1)"
var ReadBackupSaltSQL = "SELECT salt FROM server_account_backups WHERE user_id_hash=?1"
var ReadBackupStatusSQL = "SELECT updated_at FROM server_account_backups WHERE user_id_hash=?1"
var ChargeBackupAttemptSQL = "UPDATE server_account_backups SET failed_attempts=failed_attempts+1 WHERE user_id_hash=?1 AND locked_until<=?2"
var ReadBackupAttemptSQL = "SELECT backup,verifier,failed_attempts,locked_until FROM server_account_backups WHERE user_id_hash=?1"
var ClearBackupAttemptSQL = "UPDATE server_account_backups SET failed_attempts=0,locked_until=0 WHERE user_id_hash=?1"
var LockBackupAttemptSQL = "UPDATE server_account_backups SET locked_until=?2 WHERE user_id_hash=?1"
var RemoveBackupSQL = "DELETE FROM server_account_backups WHERE user_id_hash=?1 RETURNING failed_attempts,locked_until"
var StoreBackupSQL = `INSERT INTO server_account_backups(user_id_hash,backup,salt,verifier,failed_attempts,locked_until,updated_at)
SELECT ?1,?2,?3,?4,0,0,?5 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)
ON CONFLICT(user_id_hash) DO UPDATE SET backup=excluded.backup,salt=excluded.salt,verifier=excluded.verifier,
failed_attempts=0,locked_until=0,updated_at=excluded.updated_at
`
