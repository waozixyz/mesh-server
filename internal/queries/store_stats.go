package queries

var CollectionStorageSQL = `
SELECT collection,
       COUNT(*),
       COALESCE(SUM(LENGTH(collection)+LENGTH(id)+LENGTH(key_id)+LENGTH(nonce)+LENGTH(ciphertext)+LENGTH(content_hash)+LENGTH(parent_id)),0)
FROM server_encrypted_records
GROUP BY collection
ORDER BY collection`
var PayloadStorageSQL = `
SELECT COUNT(*), COALESCE(SUM(LENGTH(client_id)+LENGTH(payload_json)),0)
FROM server_encrypted_payloads`
var PageBytesSQL = "SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()"
