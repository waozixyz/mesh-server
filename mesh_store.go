package main

import (
	"database/sql"
	"encoding/hex"
	"strings"
)

type MeshExportResult struct {
	Records    []MeshEncryptedRecord
	Deletions  []MeshEncryptedRecordDeletion
	NextCursor string
	Truncated  bool
	Error      Error
}

type MeshImportResult struct {
	Value   int
	Storage AccountStorage
	Error   Error
}

type MeshQuotaAccount struct {
	UserID     string
	UsedBefore int64
	Limit      int64
}

type meshStoreExecResult struct {
	Value Result
	Error Error
}

type meshStoreRowsResult struct {
	Value *Rows
	Error Error
}

type meshStoreHexResult struct {
	Value []byte
	Error Error
}

type SqlNullInt64 = sql.NullInt64

type MeshChange struct {
	Sequence int64
	Record   *MeshEncryptedRecord
	Deletion *MeshEncryptedRecordDeletion
}

type QuotaSnapshotResult struct {
	Value MeshQuotaAccount
	Seen  bool
	Error Error
}

type optionalbool struct {
	HasValue bool
	Value    bool
}

func meshStoreIntegerValue(Value SqlNullInt64) int64 {
	return Value.Int64
}

func meshStoreQueryExport(Database *Database, Context Context, Query string, Sequence int64) meshStoreRowsResult {
	var result meshStoreRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, Sequence)
	return result
}

func meshStoreDeleteRecord(Transaction *SQLTransaction, Context Context, Query string, UserID string, Collection string, Id string, Deleted string, Latest string) meshStoreExecResult {
	var result meshStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, UserID, Collection, Id, Deleted, Latest)
	return result
}

func meshStoreWriteRecord(Transaction *SQLTransaction, Context Context, Query string, UserID string, Collection string, Id string, KeyID string, Nonce string, Ciphertext string, Updated string, Deleted int64, Hash string, Schema int, Parent string, Version int64, Latest string, FreeBytes int64) meshStoreExecResult {
	var result meshStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, UserID, Collection, Id, KeyID, Nonce, Ciphertext, Updated, Deleted, Hash, Schema, Parent, Version, Latest, FreeBytes)
	return result
}

func meshStoreWriteUser(Transaction *SQLTransaction, Context Context, Query string, UserID string, PublicKey []byte, Created string, Seen string) meshStoreExecResult {
	var result meshStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, UserID, PublicKey, Created, Seen)
	return result
}

func meshStoreEnsureSync(Transaction *SQLTransaction, Context Context, Query string, UserID string) meshStoreExecResult {
	var result meshStoreExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, UserID)
	return result
}

func meshStoreDecodeHex(Value string) meshStoreHexResult {
	var result meshStoreHexResult
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

var TombstoneSQL = "SELECT EXISTS(SELECT 1 FROM server_account_tombstones WHERE user_id_hash=?1)"
var DeleteSQL = `DELETE FROM server_encrypted_records
WHERE user_id_hash=?1 AND collection=?2 AND id=?3 AND (updated_at<=?4 OR updated_at>?5)
`
var CursorSQL = "SELECT cursor FROM node_sync_cursors WHERE peer_key=?1"
var UserSQL = `INSERT INTO server_users(user_id_hash,public_key,created_at,last_seen_at)
VALUES(?1,?2,?3,?4)
ON CONFLICT(user_id_hash) DO UPDATE SET
    last_seen_at=max(server_users.last_seen_at,excluded.last_seen_at)
`
var SyncSQL = "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)"
var RecordUpsertSQL = `INSERT INTO server_encrypted_records(user_id_hash,collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,server_version,free_bytes)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?14)
ON CONFLICT(user_id_hash,collection,id) DO UPDATE SET
    key_id=excluded.key_id,
    nonce=excluded.nonce,
    ciphertext=excluded.ciphertext,
    updated_at=excluded.updated_at,
    deleted_at=excluded.deleted_at,
    content_hash=excluded.content_hash,
    schema_version=excluded.schema_version,
    parent_id=excluded.parent_id,
    free_bytes=excluded.free_bytes,
    server_version=excluded.server_version
WHERE excluded.updated_at >= server_encrypted_records.updated_at OR server_encrypted_records.updated_at > ?13
`

func meshStoreCompareRecordRepresentation(left EncryptedRecord, right EncryptedRecord) int {
	if (left.DeletedAt != 0) != (right.DeletedAt != 0) {
		if left.DeletedAt != 0 {
			return 1
		}
		return int(-1)
	}
	sameContent := left.ContentHash != "" && left.ContentHash == right.ContentHash && left.KeyID == right.KeyID && left.SchemaVersion == right.SchemaVersion && left.ParentID == right.ParentID && left.DeletedAt == right.DeletedAt
	if sameContent && left.FreeBytes > 0 && right.FreeBytes == 0 {
		return 1
	}
	if sameContent && left.FreeBytes == 0 && right.FreeBytes > 0 {
		return int(-1)
	}
	return strings.Compare(encryptedRecordContentKey(left), encryptedRecordContentKey(right))
}

func meshStoreOrderedChanges(records []MeshEncryptedRecord, deletions []MeshEncryptedRecordDeletion) []MeshChange {
	count := int64(len(records)) + int64(len(deletions))
	changes := make([]MeshChange, 0, int(count))
	var index int64 = 0
	for index < int64(len(records)) {
		changes = append(changes, MeshChange{Sequence: (records[index]).MeshVersion, Record: &(records[index])})
		index++
	}
	index = 0
	for index < int64(len(deletions)) {
		changes = append(changes, MeshChange{Sequence: (deletions[index]).MeshVersion, Deletion: &(deletions[index])})
		index++
	}
	if count < 2 {
		return changes
	}
	scratch := make([]MeshChange, int(count))
	var width int64 = 1
	for width < count {
		var start int64 = 0
		for start < count {
			middle := start + width
			if middle > count {
				middle = count
			}
			end := middle + width
			if end > count {
				end = count
			}
			left := start
			right := middle
			destination := start
			for destination < end {
				if left < middle && (right >= end || (changes[left]).Sequence <= (changes[right]).Sequence) {
					scratch[destination] = changes[left]
					left++
				} else {
					scratch[destination] = changes[right]
					right++
				}
				destination++
			}
			start = end
		}
		saved := changes
		changes = scratch
		scratch = saved
		if width >= count-width {
			break
		}
		width *= 2
	}
	return changes
}

func meshStoreTombstoned(transaction *SQLTransaction, context Context, userID string, cache *map[string]bool) TombstoneResult {
	var result TombstoneResult
	var value_0 = *(cache)
	value_1 := userID
	var value_2 optionalbool
	value_2.Value, value_2.HasValue = value_0[value_1]
	cached := value_2
	if cached.HasValue {
		result.Value = cached.Value
		return result
	}
	var deleted = 0
	row := transaction.QueryRowContext(context, "SELECT EXISTS(SELECT 1 FROM server_account_tombstones WHERE user_id_hash=?1)", userID)
	result.Error = row.Scan(&deleted)
	if result.Error != nil {
		return result
	}
	result.Value = deleted != 0
	var value_6 = cache
	value_7 := userID
	value_8 := result.Value
	if (*value_6) == nil {
		(*value_6) = make(map[string]bool)
	}
	(*value_6)[value_7] = value_8
	return result
}

func meshStoreExportEncryptedRecords(database *Database, context Context, meshPolicy NodeSyncPolicy, rawCursor string, limit int) MeshExportResult {
	var result MeshExportResult
	decoded := meshCursorDecode(rawCursor)
	result.Error = decoded.Error
	if result.Error != nil {
		return result
	}
	if !meshPolicyIncludesData(&meshPolicy, "encrypted_records") {
		result.Records = make([]MeshEncryptedRecord, 0)
		return result
	}
	matchers := collectionScopeLoad(database, context)
	result.Error = matchers.Error
	if result.Error != nil {
		return result
	}
	queried := meshStoreQueryExport(database, context, `SELECT e.seq,e.op,e.user_id_hash,e.collection,e.record_id,e.deleted_at,
       r.id,r.key_id,r.nonce,r.ciphertext,r.updated_at,r.deleted_at,
       r.content_hash,r.schema_version,r.parent_id,r.free_bytes,u.public_key,u.created_at,u.last_seen_at
FROM server_mesh_changes e
LEFT JOIN server_encrypted_records r
  ON e.op!='delete' AND r.user_id_hash=e.user_id_hash AND r.collection=e.collection AND r.id=e.record_id
LEFT JOIN server_users u ON u.user_id_hash=e.user_id_hash
WHERE e.seq>?1
ORDER BY e.seq
`, int64(decoded.Value.Seq))
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	limit = meshCursorBatchLimit(limit, limit)
	records := make([]MeshEncryptedRecord, 0, int(limit))
	deletions := make([]MeshEncryptedRecordDeletion, 0)
	var lastSequence int64 = 0
	var emitted = 0
	for sqlNext(rows) {
		var sequence int64 = 0
		operation := ""
		userID := ""
		collection := ""
		id := ""
		deleted := ""
		var recordID NullString
		var keyID NullString
		var nonce NullString
		var ciphertext NullString
		var updated NullString
		var recordDeleted SqlNullInt64
		var hash NullString
		var schema SqlNullInt64
		var parent NullString
		var freeBytes SqlNullInt64
		var publicKey []byte
		var created NullString
		var seen NullString
		result.Error = rows.Scan(&sequence, &operation, &userID, &collection, &id, &deleted, &recordID, &keyID, &nonce, &ciphertext, &updated, &recordDeleted, &hash, &schema, &parent, &freeBytes, &publicKey, &created, &seen)
		if result.Error != nil {
			return result
		}
		if !meshPolicyAllowsAccount(meshPolicy, userID) {
			continue
		}
		if !meshPolicyAllowsRecord(meshPolicy, matchers.Value, collection) {
			continue
		}
		if operation == "delete" {
			deletions = append(deletions, MeshEncryptedRecordDeletion{UserIDHash: userID, Collection: collection, ID: id, DeletedAt: deleted, MeshVersion: sequence})
			lastSequence = sequence
			emitted++
			if emitted == limit {
				break
			}
			continue
		}
		if !sqlNullStringValid(recordID) || !sqlNullStringValid(created) {
			continue
		}
		var item MeshEncryptedRecord
		item.UserIDHash = userID
		item.CreatedAt = sqlNullStringValue(created)
		item.LastSeenAt = sqlNullStringValue(seen)
		item.MeshVersion = sequence
		item.Record.Collection = collection
		item.Record.ID = id
		item.Record.KeyID = sqlNullStringValue(keyID)
		item.Record.Nonce = sqlNullStringValue(nonce)
		item.Record.Ciphertext = sqlNullStringValue(ciphertext)
		item.Record.UpdatedAt = sqlNullStringValue(updated)
		item.Record.DeletedAt = meshStoreIntegerValue(recordDeleted)
		item.Record.ContentHash = sqlNullStringValue(hash)
		item.Record.SchemaVersion = int(meshStoreIntegerValue(schema))
		item.Record.ParentID = sqlNullStringValue(parent)
		item.Record.FreeBytes = meshStoreIntegerValue(freeBytes)
		item.PublicKey = hex.EncodeToString(publicKey)
		records = append(records, item)
		lastSequence = sequence
		emitted++
		if emitted == limit {
			break
		}
	}
	result.Error = sqlRowsError(rows)
	if result.Error != nil {
		return result
	}
	if emitted >= limit {
		next := meshCursorEncode(MeshCursor{Seq: lastSequence})
		result.Error = next.Error
		if result.Error != nil {
			return result
		}
		result.NextCursor = next.Value
		result.Truncated = true
	}
	result.Records = records
	result.Deletions = deletions
	return result
}

func meshStoreImportEncryptedRecords(database *Database, context Context, meshPolicy NodeSyncPolicy, records []MeshEncryptedRecord, storageLimit int64, storagePlansEnabled bool) MeshImportResult {
	var deletions []MeshEncryptedRecordDeletion
	return meshStoreImportEncryptedBatch(database, context, meshPolicy, records, deletions, storageLimit, storagePlansEnabled)
}

func meshStoreImportEncryptedBatch(database *Database, context Context, meshPolicy NodeSyncPolicy, records []MeshEncryptedRecord, deletions []MeshEncryptedRecordDeletion, storageLimit int64, storagePlansEnabled bool) MeshImportResult {
	var result MeshImportResult
	if !meshPolicyIncludesData(&meshPolicy, "encrypted_records") {
		return result
	}
	matchers := collectionScopeLoad(database, context)
	result.Error = matchers.Error
	if result.Error != nil {
		return result
	}
	tx, err := database.BeginTx(context, nil)
	if err != nil {
		return MeshImportResult{Error: err}
	}
	defer ignoreCleanupError(tx.Rollback)
	result = importRecords(tx, context, meshPolicy, matchers, records, deletions, storageLimit, storagePlansEnabled)
	if result.Error == nil {
		result.Error = tx.Commit()
		if result.Error != nil {
			result.Value = 0
		}
	}
	return result
}

func importRecords(transaction *SQLTransaction, context Context, meshPolicy NodeSyncPolicy, matchers MatchersResult, records []MeshEncryptedRecord, deletions []MeshEncryptedRecordDeletion, storageLimit int64, storagePlansEnabled bool) MeshImportResult {
	var result MeshImportResult
	changes := meshStoreOrderedChanges(records, deletions)
	var tombstones map[string]bool
	var quotaAccounts map[string]MeshQuotaAccount
	quotaNow := timeUnix(timeNow())
	var applied = 0
	for _, change := range changes {
		if change.Deletion != nil {
			if !identityValidUserID(change.Deletion.UserIDHash) {
				result.Error = errorsNew("invalid mesh deletion user_id_hash")
				return result
			}
			if !meshPolicyAllowsAccount(meshPolicy, change.Deletion.UserIDHash) {
				continue
			}
			if !meshPolicyAllowsRecord(meshPolicy, matchers.Value, change.Deletion.Collection) {
				continue
			}
			deleted := meshStoreTombstoned(transaction, context, change.Deletion.UserIDHash, &tombstones)
			result.Error = deleted.Error
			if result.Error != nil {
				return result
			}
			if deleted.Value {
				continue
			}
			remembered := meshStoreRememberQuota(transaction, context, change.Deletion.UserIDHash, &quotaAccounts, storageLimit, storagePlansEnabled, quotaNow)
			result.Error = remembered.Error
			if result.Error != nil {
				return result
			}
			changed := meshStoreApplyDeletion(transaction, context, *(change.Deletion))
			result.Error = changed.Error
			if result.Error != nil {
				return result
			}
			applied += changed.Value
			continue
		}
		item := *(change.Record)
		if !identityValidUserID(item.UserIDHash) {
			result.Error = errorsNew("invalid mesh user_id_hash")
			return result
		}
		if !meshPolicyAllowsAccount(meshPolicy, item.UserIDHash) {
			continue
		}
		key := meshStoreDecodeHex(strings.TrimSpace(item.PublicKey))
		if key.Error != nil || len(key.Value) == 0 {
			result.Error = errorsNew("invalid mesh public_key")
			return result
		}
		result.Error = encryptedRecordValidateAccountKey(item.UserIDHash, key.Value)
		if result.Error != nil {
			return result
		}
		if !recordValidationValidForProtocol(item.Record, 5) {
			result.Error = errorsNew("invalid mesh encrypted record")
			return result
		}
		if !meshPolicyAllowsRecord(meshPolicy, matchers.Value, item.Record.Collection) {
			continue
		}
		deleted := meshStoreTombstoned(transaction, context, item.UserIDHash, &tombstones)
		result.Error = deleted.Error
		if result.Error != nil {
			return result
		}
		if deleted.Value {
			continue
		}
		remembered := meshStoreRememberQuota(transaction, context, item.UserIDHash, &quotaAccounts, storageLimit, storagePlansEnabled, quotaNow)
		result.Error = remembered.Error
		if result.Error != nil {
			return result
		}
		result.Error = meshStoreUpsertUser(transaction, context, item, key.Value)
		if result.Error != nil {
			return result
		}
		changed := meshStoreUpsertRecord(transaction, context, item.UserIDHash, item.Record)
		result.Error = changed.Error
		if result.Error != nil {
			return result
		}
		applied += changed.Value
	}
	{
		var value_22 = quotaAccounts
		var value_23 = make([]string, 0, len(value_22))
		for value_24 := range value_22 {
			value_23 = append(value_23, value_24)
		}
		loop_items_102 := value_23
		loop_view_102 := loop_items_102[:len(loop_items_102):len(loop_items_102)]
		loop_count_102 := int64(len(loop_view_102))
		var loop_cursor_102 int64 = 0
		for loop_cursor_102 < loop_count_102 {
			loop_index_102 := loop_cursor_102
			userID := loop_view_102[loop_index_102]
			snapshot := quotaAccounts[userID]
			usedAfter := accountStorageUsedTx(transaction, context, userID)
			result.Error = usedAfter.Error
			if result.Error != nil {
				return result
			}
			if accountStorageExceeds(snapshot.UsedBefore, usedAfter.Value, snapshot.Limit) {
				result.Storage = accountStorageReport(snapshot.UsedBefore, snapshot.Limit)
				result.Error = ErrStorageFull
				return result
			}
			loop_cursor_102++
		}
	}
	result.Value = applied
	return result
}

func meshStoreRememberQuota(transaction *SQLTransaction, context Context, userID string, quotaAccounts *map[string]MeshQuotaAccount, storageLimit int64, storagePlansEnabled bool, now int64) QuotaSnapshotResult {
	var result QuotaSnapshotResult
	existing := (*(quotaAccounts))[userID]
	if existing.UserID != "" {
		result.Value = existing
		result.Seen = true
		return result
	}
	used := accountStorageUsedTx(transaction, context, userID)
	result.Error = used.Error
	if result.Error != nil {
		return result
	}
	limit := storagePlanLimitTx(transaction, context, userID, storageLimit, storagePlansEnabled, now)
	result.Error = limit.Error
	if result.Error != nil {
		return result
	}
	result.Value = MeshQuotaAccount{UserID: userID, UsedBefore: used.Value, Limit: limit.Value}
	var value_8 = quotaAccounts
	value_9 := userID
	var value_10 = result.Value
	if (*value_8) == nil {
		(*value_8) = make(map[string]MeshQuotaAccount)
	}
	(*value_8)[value_9] = value_10
	result.Seen = true
	return result
}

func meshStoreApplyDeletion(transaction *SQLTransaction, context Context, deletion MeshEncryptedRecordDeletion) MeshImportResult {
	var result MeshImportResult
	if !identityValidNamespace(strings.TrimSpace(deletion.Collection)) || !identityValidEncryptedRecordID(strings.TrimSpace(deletion.ID)) {
		result.Error = errorsNew("invalid mesh deletion target")
		return result
	}
	now := timeNow()
	deleted := timestampNormalizeWriteTime(deletion.DeletedAt, now)
	written := meshStoreDeleteRecord(transaction, context, `DELETE FROM server_encrypted_records
WHERE user_id_hash=?1 AND collection=?2 AND id=?3 AND (updated_at<=?4 OR updated_at>?5)
`, deletion.UserIDHash, deletion.Collection, deletion.ID, deleted, timestampWriteTimeLimit(now))
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	affected := accountStateAffected(written.Value)
	if affected > 0 {
		version := accountStateNextVersion(transaction, context, deletion.UserIDHash)
		result.Error = version.Error
		if result.Error != nil {
			return result
		}
	}
	result.Value = affected
	return result
}

func meshStoreLoadCursor(database *Database, context Context, peerKey string) CursorTextResult {
	var result CursorTextResult
	value := ""
	row := database.QueryRowContext(context, "SELECT cursor FROM node_sync_cursors WHERE peer_key=?1", peerKey)
	err := row.Scan(&value)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	result.Error = err
	if err == nil {
		result.Value = value
	}
	return result
}

type cursorWriter interface {
	ExecContext(Context, string, ...any) (sql.Result, error)
}

func meshStoreSaveCursor(database cursorWriter, ctx Context, peerKey, value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	_, err := database.ExecContext(ctx, `INSERT INTO node_sync_cursors(peer_key,cursor,updated_at)
VALUES(?1,?2,CURRENT_TIMESTAMP)
ON CONFLICT(peer_key) DO UPDATE SET
    cursor=excluded.cursor,
    updated_at=CURRENT_TIMESTAMP
`, peerKey, value)
	return err
}

func meshStoreUpsertUser(transaction *SQLTransaction, context Context, item MeshEncryptedRecord, publicKey []byte) Error {
	created := timestampNormalizeTime(item.CreatedAt, "")
	seen := timestampNormalizeTime(item.LastSeenAt, created)
	written := meshStoreWriteUser(transaction, context, `INSERT INTO server_users(user_id_hash,public_key,created_at,last_seen_at)
VALUES(?1,?2,?3,?4)
ON CONFLICT(user_id_hash) DO UPDATE SET
    last_seen_at=max(server_users.last_seen_at,excluded.last_seen_at)
`, item.UserIDHash, publicKey, created, seen)
	if written.Error != nil {
		return written.Error
	}
	synced := meshStoreEnsureSync(transaction, context, "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)", item.UserIDHash)
	return synced.Error
}

func meshStoreUpsertRecord(transaction *SQLTransaction, context Context, userID string, item EncryptedRecord) MeshImportResult {
	var result MeshImportResult
	now := timeNow()
	updated := timestampNormalizeWriteTime(item.UpdatedAt, now)
	var existing EncryptedRecord
	row := transaction.QueryRowContext(context, `SELECT key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records
WHERE user_id_hash=?1 AND collection=?2 AND id=?3
`, userID, item.Collection, item.ID)
	err := row.Scan(&existing.KeyID, &existing.Nonce, &existing.Ciphertext, &existing.UpdatedAt, &existing.DeletedAt, &existing.ContentHash, &existing.SchemaVersion, &existing.ParentID, &existing.FreeBytes)
	if err != nil && !errorsIs(err, sqlNoRows()) {
		result.Error = err
		return result
	}
	if err == nil {
		existingUpdated := timestampNormalizeTime(existing.UpdatedAt, "")
		frozen := strings.Compare(existingUpdated, timestampWriteTimeLimit(now)) > 0
		if !frozen && (strings.Compare(updated, existingUpdated) < 0 || updated == existingUpdated && meshStoreCompareRecordRepresentation(item, existing) <= 0) {
			return result
		}
	}
	version := accountStateNextVersion(transaction, context, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	written := meshStoreWriteRecord(transaction, context, `INSERT INTO server_encrypted_records(user_id_hash,collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,server_version,free_bytes)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?14)
ON CONFLICT(user_id_hash,collection,id) DO UPDATE SET
    key_id=excluded.key_id,
    nonce=excluded.nonce,
    ciphertext=excluded.ciphertext,
    updated_at=excluded.updated_at,
    deleted_at=excluded.deleted_at,
    content_hash=excluded.content_hash,
    schema_version=excluded.schema_version,
    parent_id=excluded.parent_id,
    free_bytes=excluded.free_bytes,
    server_version=excluded.server_version
WHERE excluded.updated_at >= server_encrypted_records.updated_at OR server_encrypted_records.updated_at > ?13
`, userID, item.Collection, item.ID, item.KeyID, item.Nonce, item.Ciphertext, updated, int64(item.DeletedAt), item.ContentHash, int(item.SchemaVersion), item.ParentID, int64(version.Value), timestampWriteTimeLimit(now), int64(item.FreeBytes))
	result.Error = written.Error
	if result.Error == nil {
		result.Value = accountStateAffected(written.Value)
	}
	return result
}
