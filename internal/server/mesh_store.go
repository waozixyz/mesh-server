package server

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/date"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/wire"
)

type MeshExportResult struct {
	Records    []MeshEncryptedRecord
	Deletions  []MeshEncryptedRecordDeletion
	NextCursor string
	Truncated  bool
	Error      error
}

type MeshImportResult struct {
	Value   int
	Storage AccountStorage
	Error   error
}

type MeshQuotaAccount struct {
	UserID     string
	UsedBefore int64
	Limit      int64
}

type meshStoreExecResult struct {
	Value sql.Result
	Error error
}

type meshStoreRowsResult struct {
	Value *sql.Rows
	Error error
}

type meshStoreHexResult struct {
	Value []byte
	Error error
}

type MeshChange struct {
	Sequence int64
	Record   *MeshEncryptedRecord
	Deletion *MeshEncryptedRecordDeletion
}

type QuotaSnapshotResult struct {
	Value MeshQuotaAccount
	Seen  bool
	Error error
}

type optionalbool struct {
	HasValue bool
	Value    bool
}

func meshStoreQueryExport(database *sql.DB, ctx context.Context, query string, sequence int64) meshStoreRowsResult {
	var result meshStoreRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, sequence)
	return result
}

func meshStoreDeleteRecord(transaction *sql.Tx, ctx context.Context, query string, userID string, collection string, id string, deleted string, latest string) meshStoreExecResult {
	var result meshStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, userID, collection, id, deleted, latest)
	return result
}

func meshStoreWriteRecord(transaction *sql.Tx, ctx context.Context, query string, userID string, collection string, id string, keyID string, nonce string, ciphertext string, updated string, deleted int64, hash string, schema int, parent string, version int64, latest string, freeBytes int64) meshStoreExecResult {
	var result meshStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, userID, collection, id, keyID, nonce, ciphertext, updated, deleted, hash, schema, parent, version, latest, freeBytes)
	return result
}

func meshStoreWriteUser(transaction *sql.Tx, ctx context.Context, query string, userID string, publicKey []byte, created string, seen string) meshStoreExecResult {
	var result meshStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, userID, publicKey, created, seen)
	return result
}

func meshStoreEnsureSync(transaction *sql.Tx, ctx context.Context, query string, userID string) meshStoreExecResult {
	var result meshStoreExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, userID)
	return result
}

func meshStoreDecodeHex(value string) meshStoreHexResult {
	var result meshStoreHexResult
	result.Value, result.Error = hex.DecodeString(value)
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

func meshStoreCompareRecordRepresentation(left protocol.EncryptedRecord, right protocol.EncryptedRecord) int {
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
	return strings.Compare(protocol.EncryptedRecordContentKey(left), protocol.EncryptedRecordContentKey(right))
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

func meshStoreTombstoned(transaction *sql.Tx, ctx context.Context, userID string, cache *map[string]bool) authn.TombstoneResult {
	var result authn.TombstoneResult
	var cachedUsers = *(cache)
	lookupKey := userID
	var cached optionalbool
	cached.Value, cached.HasValue = cachedUsers[lookupKey]
	if cached.HasValue {
		result.Value = cached.Value
		return result
	}
	var deleted = 0
	row := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_account_tombstones WHERE user_id_hash=?1)", userID)
	result.Error = row.Scan(&deleted)
	if result.Error != nil {
		return result
	}
	result.Value = deleted != 0
	var cachePtr = cache
	cacheKey := userID
	cacheValue := result.Value
	if (*cachePtr) == nil {
		(*cachePtr) = make(map[string]bool)
	}
	(*cachePtr)[cacheKey] = cacheValue
	return result
}

func meshStoreExportEncryptedRecords(database *sql.DB, ctx context.Context, meshPolicy protocol.NodeSyncPolicy, rawCursor string, limit int) MeshExportResult {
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
	matchers := collectionScopeLoad(database, ctx)
	result.Error = matchers.Error
	if result.Error != nil {
		return result
	}
	queried := meshStoreQueryExport(database, ctx, `SELECT e.seq,e.op,e.user_id_hash,e.collection,e.record_id,e.deleted_at,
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
	defer dbutil.IgnoreCleanupError(rows.Close)
	limit = meshCursorBatchLimit(limit, limit)
	records := make([]MeshEncryptedRecord, 0, int(limit))
	deletions := make([]MeshEncryptedRecordDeletion, 0)
	var lastSequence int64 = 0
	var emitted = 0
	for rows.Next() {
		var sequence int64 = 0
		operation := ""
		userID := ""
		collection := ""
		id := ""
		deleted := ""
		var recordID sql.NullString
		var keyID sql.NullString
		var nonce sql.NullString
		var ciphertext sql.NullString
		var updated sql.NullString
		var recordDeleted sql.NullInt64
		var hash sql.NullString
		var schema sql.NullInt64
		var parent sql.NullString
		var freeBytes sql.NullInt64
		var publicKey []byte
		var created sql.NullString
		var seen sql.NullString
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
		if !recordID.Valid || !created.Valid {
			continue
		}
		var item MeshEncryptedRecord
		item.UserIDHash = userID
		item.CreatedAt = created.String
		item.LastSeenAt = seen.String
		item.MeshVersion = sequence
		item.Record.Collection = collection
		item.Record.ID = id
		item.Record.KeyID = keyID.String
		item.Record.Nonce = nonce.String
		item.Record.Ciphertext = ciphertext.String
		item.Record.UpdatedAt = updated.String
		item.Record.DeletedAt = recordDeleted.Int64
		item.Record.ContentHash = hash.String
		item.Record.SchemaVersion = int(schema.Int64)
		item.Record.ParentID = parent.String
		item.Record.FreeBytes = freeBytes.Int64
		item.PublicKey = hex.EncodeToString(publicKey)
		records = append(records, item)
		lastSequence = sequence
		emitted++
		if emitted == limit {
			break
		}
	}
	result.Error = rows.Err()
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

func meshStoreImportEncryptedRecords(database *sql.DB, ctx context.Context, meshPolicy protocol.NodeSyncPolicy, records []MeshEncryptedRecord, storageLimit int64, storagePlansEnabled bool) MeshImportResult {
	var deletions []MeshEncryptedRecordDeletion
	return meshStoreImportEncryptedBatch(database, ctx, meshPolicy, records, deletions, storageLimit, storagePlansEnabled)
}

func meshStoreImportEncryptedBatch(database *sql.DB, ctx context.Context, meshPolicy protocol.NodeSyncPolicy, records []MeshEncryptedRecord, deletions []MeshEncryptedRecordDeletion, storageLimit int64, storagePlansEnabled bool) MeshImportResult {
	var result MeshImportResult
	if !meshPolicyIncludesData(&meshPolicy, "encrypted_records") {
		return result
	}
	matchers := collectionScopeLoad(database, ctx)
	result.Error = matchers.Error
	if result.Error != nil {
		return result
	}
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return MeshImportResult{Error: err}
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	result = importRecords(tx, ctx, meshPolicy, matchers, records, deletions, storageLimit, storagePlansEnabled)
	if result.Error == nil {
		result.Error = tx.Commit()
		if result.Error != nil {
			result.Value = 0
		}
	}
	return result
}

func importRecords(transaction *sql.Tx, ctx context.Context, meshPolicy protocol.NodeSyncPolicy, matchers MatchersResult, records []MeshEncryptedRecord, deletions []MeshEncryptedRecordDeletion, storageLimit int64, storagePlansEnabled bool) MeshImportResult {
	var result MeshImportResult
	changes := meshStoreOrderedChanges(records, deletions)
	var tombstones map[string]bool
	var quotaAccounts map[string]MeshQuotaAccount
	quotaNow := time.Now().Unix()
	var applied = 0
	for _, change := range changes {
		if change.Deletion != nil {
			if !wire.ValidUserID(change.Deletion.UserIDHash) {
				result.Error = errors.New("invalid mesh deletion user_id_hash")
				return result
			}
			if !meshPolicyAllowsAccount(meshPolicy, change.Deletion.UserIDHash) {
				continue
			}
			if !meshPolicyAllowsRecord(meshPolicy, matchers.Value, change.Deletion.Collection) {
				continue
			}
			deleted := meshStoreTombstoned(transaction, ctx, change.Deletion.UserIDHash, &tombstones)
			result.Error = deleted.Error
			if result.Error != nil {
				return result
			}
			if deleted.Value {
				continue
			}
			remembered := meshStoreRememberQuota(transaction, ctx, change.Deletion.UserIDHash, &quotaAccounts, storageLimit, storagePlansEnabled, quotaNow)
			result.Error = remembered.Error
			if result.Error != nil {
				return result
			}
			changed := meshStoreApplyDeletion(transaction, ctx, *(change.Deletion))
			result.Error = changed.Error
			if result.Error != nil {
				return result
			}
			applied += changed.Value
			continue
		}
		item := *(change.Record)
		if !wire.ValidUserID(item.UserIDHash) {
			result.Error = errors.New("invalid mesh user_id_hash")
			return result
		}
		if !meshPolicyAllowsAccount(meshPolicy, item.UserIDHash) {
			continue
		}
		key := meshStoreDecodeHex(strings.TrimSpace(item.PublicKey))
		if key.Error != nil || len(key.Value) == 0 {
			result.Error = errors.New("invalid mesh public_key")
			return result
		}
		result.Error = protocol.EncryptedRecordValidateAccountKey(item.UserIDHash, key.Value)
		if result.Error != nil {
			return result
		}
		if !protocol.RecordValidationValidForProtocol(item.Record, 5) {
			result.Error = errors.New("invalid mesh encrypted record")
			return result
		}
		if !meshPolicyAllowsRecord(meshPolicy, matchers.Value, item.Record.Collection) {
			continue
		}
		deleted := meshStoreTombstoned(transaction, ctx, item.UserIDHash, &tombstones)
		result.Error = deleted.Error
		if result.Error != nil {
			return result
		}
		if deleted.Value {
			continue
		}
		remembered := meshStoreRememberQuota(transaction, ctx, item.UserIDHash, &quotaAccounts, storageLimit, storagePlansEnabled, quotaNow)
		result.Error = remembered.Error
		if result.Error != nil {
			return result
		}
		result.Error = meshStoreUpsertUser(transaction, ctx, item, key.Value)
		if result.Error != nil {
			return result
		}
		changed := meshStoreUpsertRecord(transaction, ctx, item.UserIDHash, item.Record)
		result.Error = changed.Error
		if result.Error != nil {
			return result
		}
		applied += changed.Value
	}
	{
		accountIDs := make([]string, 0, len(quotaAccounts))
		for accountID := range quotaAccounts {
			accountIDs = append(accountIDs, accountID)
		}
		for _, userID := range accountIDs {
			snapshot := quotaAccounts[userID]
			usedAfter := accountStorageUsedTx(transaction, ctx, userID)
			result.Error = usedAfter.Error
			if result.Error != nil {
				return result
			}
			if accountStorageExceeds(snapshot.UsedBefore, usedAfter.Value, snapshot.Limit) {
				result.Storage = accountStorageReport(snapshot.UsedBefore, snapshot.Limit)
				result.Error = ErrStorageFull
				return result
			}
		}
	}
	result.Value = applied
	return result
}

func meshStoreRememberQuota(transaction *sql.Tx, ctx context.Context, userID string, quotaAccounts *map[string]MeshQuotaAccount, storageLimit int64, storagePlansEnabled bool, now int64) QuotaSnapshotResult {
	var result QuotaSnapshotResult
	existing := (*(quotaAccounts))[userID]
	if existing.UserID != "" {
		result.Value = existing
		result.Seen = true
		return result
	}
	used := accountStorageUsedTx(transaction, ctx, userID)
	result.Error = used.Error
	if result.Error != nil {
		return result
	}
	limit := storagePlanLimitTx(transaction, ctx, userID, storageLimit, storagePlansEnabled, now)
	result.Error = limit.Error
	if result.Error != nil {
		return result
	}
	result.Value = MeshQuotaAccount{UserID: userID, UsedBefore: used.Value, Limit: limit.Value}
	var accountsPtr = quotaAccounts
	accountKey := userID
	var accountValue = result.Value
	if (*accountsPtr) == nil {
		(*accountsPtr) = make(map[string]MeshQuotaAccount)
	}
	(*accountsPtr)[accountKey] = accountValue
	result.Seen = true
	return result
}

func meshStoreApplyDeletion(transaction *sql.Tx, ctx context.Context, deletion MeshEncryptedRecordDeletion) MeshImportResult {
	var result MeshImportResult
	if !wire.ValidNamespace(strings.TrimSpace(deletion.Collection)) || !wire.ValidEncryptedRecordID(strings.TrimSpace(deletion.ID)) {
		result.Error = errors.New("invalid mesh deletion target")
		return result
	}
	now := time.Now()
	deleted := date.NormalizeWriteTime(deletion.DeletedAt, now)
	written := meshStoreDeleteRecord(transaction, ctx, `DELETE FROM server_encrypted_records
WHERE user_id_hash=?1 AND collection=?2 AND id=?3 AND (updated_at<=?4 OR updated_at>?5)
`, deletion.UserIDHash, deletion.Collection, deletion.ID, deleted, date.WriteTimeLimit(now))
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	affected := authn.AccountStateAffected(written.Value)
	if affected > 0 {
		version := authn.AccountStateNextVersion(transaction, ctx, deletion.UserIDHash)
		result.Error = version.Error
		if result.Error != nil {
			return result
		}
	}
	result.Value = affected
	return result
}

func meshStoreLoadCursor(database *sql.DB, ctx context.Context, peerKey string) CursorTextResult {
	var result CursorTextResult
	value := ""
	row := database.QueryRowContext(ctx, "SELECT cursor FROM node_sync_cursors WHERE peer_key=?1", peerKey)
	err := row.Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	result.Error = err
	if err == nil {
		result.Value = value
	}
	return result
}

type cursorWriter interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func meshStoreSaveCursor(database cursorWriter, ctx context.Context, peerKey, value string) error {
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

func meshStoreUpsertUser(transaction *sql.Tx, ctx context.Context, item MeshEncryptedRecord, publicKey []byte) error {
	created := date.NormalizeTime(item.CreatedAt, "")
	seen := date.NormalizeTime(item.LastSeenAt, created)
	written := meshStoreWriteUser(transaction, ctx, `INSERT INTO server_users(user_id_hash,public_key,created_at,last_seen_at)
VALUES(?1,?2,?3,?4)
ON CONFLICT(user_id_hash) DO UPDATE SET
    last_seen_at=max(server_users.last_seen_at,excluded.last_seen_at)
`, item.UserIDHash, publicKey, created, seen)
	if written.Error != nil {
		return written.Error
	}
	synced := meshStoreEnsureSync(transaction, ctx, "INSERT OR IGNORE INTO server_sync_state(user_id_hash,server_version) VALUES(?1,0)", item.UserIDHash)
	return synced.Error
}

func meshStoreUpsertRecord(transaction *sql.Tx, ctx context.Context, userID string, item protocol.EncryptedRecord) MeshImportResult {
	var result MeshImportResult
	now := time.Now()
	updated := date.NormalizeWriteTime(item.UpdatedAt, now)
	var existing protocol.EncryptedRecord
	row := transaction.QueryRowContext(ctx, `SELECT key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records
WHERE user_id_hash=?1 AND collection=?2 AND id=?3
`, userID, item.Collection, item.ID)
	err := row.Scan(&existing.KeyID, &existing.Nonce, &existing.Ciphertext, &existing.UpdatedAt, &existing.DeletedAt, &existing.ContentHash, &existing.SchemaVersion, &existing.ParentID, &existing.FreeBytes)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		result.Error = err
		return result
	}
	if err == nil {
		existingUpdated := date.NormalizeTime(existing.UpdatedAt, "")
		frozen := strings.Compare(existingUpdated, date.WriteTimeLimit(now)) > 0
		if !frozen && (strings.Compare(updated, existingUpdated) < 0 || updated == existingUpdated && meshStoreCompareRecordRepresentation(item, existing) <= 0) {
			return result
		}
	}
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	written := meshStoreWriteRecord(transaction, ctx, `INSERT INTO server_encrypted_records(user_id_hash,collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,server_version,free_bytes)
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
`, userID, item.Collection, item.ID, item.KeyID, item.Nonce, item.Ciphertext, updated, int64(item.DeletedAt), item.ContentHash, int(item.SchemaVersion), item.ParentID, int64(version.Value), date.WriteTimeLimit(now), int64(item.FreeBytes))
	result.Error = written.Error
	if result.Error == nil {
		result.Value = authn.AccountStateAffected(written.Value)
	}
	return result
}
