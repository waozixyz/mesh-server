package queries

var CountOtherPasskeysSQL = "SELECT COUNT(*) FROM server_account_passkeys WHERE user_id_hash=?1 AND credential<>?2"
var OpenAccountPasskeySQL = "SELECT verifier,wrapper FROM server_account_passkeys WHERE user_id_hash=?1 AND credential=?2"
var ListAccountPasskeysSQL = "SELECT credential,label,created_at FROM server_account_passkeys WHERE user_id_hash=?1 ORDER BY created_at,credential"
var RemoveAccountPasskeySQL = "DELETE FROM server_account_passkeys WHERE user_id_hash=?1 AND credential=?2"
var StoreAccountPasskeySQL = `INSERT INTO server_account_passkeys(user_id_hash,credential,wrapper,verifier,label,created_at)
SELECT ?1,?2,?3,?4,?5,?6 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)
AND (SELECT COUNT(*) FROM server_account_passkeys WHERE user_id_hash=?1 AND credential<>?2)<?7
ON CONFLICT(user_id_hash,credential) DO UPDATE SET wrapper=excluded.wrapper,verifier=excluded.verifier,label=excluded.label
`
