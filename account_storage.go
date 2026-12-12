package main

import (
	"fmt"
	"os"
	"strings"
)

type UsageResult struct {
	Value int64
	Error Error
}

type StorageFullResponse struct {
	Message        string         `json:"error"`
	Code           string         `json:"code"`
	AccountStorage AccountStorage `json:"account_storage"`
}

type TrashedBlob struct {
	User string
	App  string
	Hash string
}

type BlobStoredResult struct {
	Value bool
	Error Error
}

type TrashedBlobsResult struct {
	Value []TrashedBlob
	Error Error
}

var ErrStorageFull Error

func accountStorageLimit(database *Database, context Context, user string, baseline int64, enabled bool) UsageResult {
	var result UsageResult
	result.Value = baseline
	if !enabled {
		return result
	}
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(opened.Value.Rollback)
	limited := storagePlanLimitTx(opened.Value, context, user, baseline, enabled, timeUnix(timeNow()))
	result.Value = limited.Value
	result.Error = limited.Error
	return result
}

func accountStorageUsed(database *Database, context Context, userID string) UsageResult {
	var result UsageResult
	arguments := [1]any{userID}
	destinations := [1]any{&result.Value}
	row := sqlQueryRow(database, context, "SELECT COALESCE((SELECT used_bytes FROM server_storage_usage WHERE user_id_hash=?1),0)", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	return result
}

func accountStorageUsedTx(transaction *SQLTransaction, context Context, userID string) UsageResult {
	var result UsageResult
	arguments := [1]any{userID}
	destinations := [1]any{&result.Value}
	row := sqlQueryRowTx(transaction, context, "SELECT COALESCE((SELECT used_bytes FROM server_storage_usage WHERE user_id_hash=?1),0)", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	return result
}

func accountStorageExceeds(before int64, after int64, limit int64) bool {
	return storageUsageRulesExceeds(before, after, limit)
}

func accountStorageReport(used int64, limit int64) AccountStorage {
	var result AccountStorage
	result.UsedBytes = used
	if limit > 0 {
		result.LimitBytes = limit
	}
	return result
}

func accountStorageRespondFull(writer ResponseWriter, storage AccountStorage) {
	var value StorageFullResponse
	value.Message = "account storage limit reached"
	value.Code = "storage_full"
	value.AccountStorage = storage
	responseJSON(writer, 413, value)
}

func accountStorageBlobAccountFolder(dbPath string, userID string) string {
	return fmt.Sprint(fmt.Sprint(fmt.Sprint(dbPath, ".blobs"), "/"), userID)
}

func accountStorageBlobStored(database *Database, context Context, userID string, appID string, hash string) BlobStoredResult {
	var result BlobStoredResult
	arguments := [3]any{userID, appID, hash}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT EXISTS(SELECT 1 FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3)", arguments[:3:3]),
		destinations[:1:1])
	return result
}

func accountStorageRecordBlob(database *Database, context Context, userID string, appID string, hash string, size int64) Error {
	arguments := [4]any{userID, appID, hash, size}
	written := sqlExec(database, context, `INSERT INTO server_blobs(user_id_hash,app_id,hash,size) VALUES(?1,?2,?3,?4)
ON CONFLICT(user_id_hash,app_id,hash) DO UPDATE SET trashed_at=0 WHERE trashed_at<>0
`, arguments[:4:4])
	return written.Error
}

func accountStorageTrashBlob(database *Database, context Context, userID string, appID string, hash string, now int64) BlobStoredResult {
	result := accountStorageBlobStored(database, context, userID, appID, hash)
	if result.Error != nil || !result.Value {
		return result
	}
	arguments := []any{userID, appID, hash, now}
	written := sqlExec(database, context, "UPDATE server_blobs SET trashed_at=?4 WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3 AND trashed_at=0", arguments)
	result.Error = written.Error
	return result
}

func accountStorageBlobTrashed(database *Database, context Context, userID string, appID string, hash string) BlobStoredResult {
	var result BlobStoredResult
	arguments := [3]any{userID, appID, hash}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT EXISTS(SELECT 1 FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3 AND trashed_at<>0)", arguments[:3:3]),
		destinations[:1:1])
	return result
}

func accountStorageBlobSize(database *Database, context Context, userID string, appID string, hash string) UsageResult {
	var result UsageResult
	arguments := [3]any{userID, appID, hash}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT size FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3", arguments[:3:3]),
		destinations[:1:1])
	return result
}

func accountStorageRestoreBlob(database *Database, context Context, userID string, appID string, hash string) Error {
	arguments := []any{userID, appID, hash}
	written := sqlExec(database, context, "UPDATE server_blobs SET trashed_at=0 WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3", arguments)
	return written.Error
}

func accountStoragePurgeTrashedBlobs(database *Database, context Context, dbPath string, now int64, days int) Error {
	if days <= 0 {
		return nil
	}
	cutoff := now - (int64(days) * 86400)
	arguments := []any{cutoff}
	queried := sqlQuery(database, context, "SELECT user_id_hash,app_id,hash FROM server_blobs WHERE trashed_at<>0 AND trashed_at<=?1", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	due := accountStorageTrashedBlobsDue(queried.Value)
	if due.Error != nil {
		return due.Error
	}
	for _, blob := range due.Value {
		if !identityValidUserID(blob.User) || !identityValidNamespace(blob.App) || !accountStorageValidBlobHash(blob.Hash) {
			continue
		}
		parts := []string{dbPath, ".blobs/", blob.User, "/", blob.App, "/", blob.Hash}
		removed := os.Remove(strings.Join(parts, ""))
		if removed != nil && !os.IsNotExist(removed) {
			return removed
		}
		values := []any{blob.User, blob.App, blob.Hash, cutoff}
		forgotten := sqlExec(database, context, "DELETE FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3 AND trashed_at<>0 AND trashed_at<=?4", values)
		if forgotten.Error != nil {
			return forgotten.Error
		}
	}
	return nil
}

func accountStorageForgetBlob(database *Database, context Context, userID string, appID string, hash string) Error {
	arguments := []any{userID, appID, hash}
	written := sqlExec(database, context, "DELETE FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3", arguments)
	return written.Error
}

func accountStorageTrashedBlobsDue(rows *Rows) TrashedBlobsResult {
	var result TrashedBlobsResult
	defer ignoreCleanupError(rows.Close)
	values := make([]TrashedBlob, 0)
	for sqlNext(rows) {
		var blob TrashedBlob
		destinations := []any{&blob.User, &blob.App, &blob.Hash}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, blob)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}

func accountStorageValidBlobHash(hash string) bool {
	return blobRulesValidHash(hash)
}

func accountStorageRemoveBlobs(dbPath string, userID string) Error {
	if !identityValidUserID(userID) {
		return errorsNew("invalid blob account")
	}
	return os.RemoveAll(accountStorageBlobAccountFolder(dbPath, userID))
}

func init() {
	ErrStorageFull = errorsNew("account storage limit reached")
}
