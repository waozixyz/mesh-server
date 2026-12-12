package queries

var SavePacking = `INSERT INTO server_record_packing(user_id_hash,collection,id,nonce,ciphertext)
SELECT user_id_hash,collection,id,?4,?5 FROM server_encrypted_records
WHERE user_id_hash=?1 AND collection=?2 AND id=?3 AND deleted_at=0
  AND key_id=?9 AND schema_version=?10
  AND ((nonce=?6 AND ciphertext=?7) OR (?8!='' AND content_hash=?8))
ON CONFLICT(user_id_hash,collection,id)
DO UPDATE SET nonce=excluded.nonce,ciphertext=excluded.ciphertext
`
