package queries

var Recent = `
SELECT id,client_id,payload_json,created_at,server_version
FROM server_encrypted_payloads
WHERE user_id_hash=?1
ORDER BY id DESC
LIMIT ?2`
var Bytes = "\nSELECT SUM(LENGTH(payload_json))\nFROM server_encrypted_payloads\nWHERE user_id_hash=?1"
var Since = `
SELECT id,client_id,payload_json,created_at,server_version
FROM server_encrypted_payloads
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,id`
var PruneBefore = "\nDELETE FROM server_encrypted_payloads\nWHERE user_id_hash=?1 AND created_at<?2"
