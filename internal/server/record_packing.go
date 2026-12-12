package server

import (
	"context"
	"database/sql"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/schema"
)

func recordPackingSchemaSQL() string {
	return `CREATE TABLE IF NOT EXISTS server_record_packing (
    user_id_hash TEXT NOT NULL,
    collection TEXT NOT NULL,
    id TEXT NOT NULL,
    nonce TEXT NOT NULL,
    ciphertext TEXT NOT NULL,
    PRIMARY KEY(user_id_hash,collection,id),
    FOREIGN KEY(user_id_hash,collection,id)
        REFERENCES server_encrypted_records(user_id_hash,collection,id) ON DELETE CASCADE
);
CREATE TRIGGER IF NOT EXISTS server_record_packing_invalidate
AFTER UPDATE OF user_id_hash,collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id
ON server_encrypted_records
BEGIN
    DELETE FROM server_record_packing
    WHERE user_id_hash=OLD.user_id_hash AND collection=OLD.collection AND id=OLD.id;
END;
`
}

func recordPackingSaveCurrent(transaction *sql.Tx, ctx context.Context, user string, record protocol.EncryptedRecord, storageLimit int64) error {
	if record.PackedCiphertext == "" {
		return nil
	}
	if storageLimit > 0 {
		used := accountStorageUsedTx(transaction, ctx, user)
		if used.Error != nil {
			return used.Error
		}
		additional := int64(len(record.PackedNonce)) + int64(len(record.PackedCiphertext))
		if !schema.StorageUsageRulesRoomForPacking(used.Value, storageLimit, additional) {
			return nil
		}
	}
	arguments := [10]any{user, record.Collection, record.ID, record.PackedNonce, record.PackedCiphertext, record.Nonce, record.Ciphertext, record.ContentHash, record.KeyID, record.SchemaVersion}
	written := dbutil.ExecTx(transaction, ctx, `INSERT INTO server_record_packing(user_id_hash,collection,id,nonce,ciphertext)
SELECT user_id_hash,collection,id,?4,?5 FROM server_encrypted_records
WHERE user_id_hash=?1 AND collection=?2 AND id=?3 AND deleted_at=0
  AND key_id=?9 AND schema_version=?10
  AND ((nonce=?6 AND ciphertext=?7) OR (?8!='' AND content_hash=?8))
ON CONFLICT(user_id_hash,collection,id)
DO UPDATE SET nonce=excluded.nonce,ciphertext=excluded.ciphertext
`, arguments[:10:10])
	return written.Error
}
