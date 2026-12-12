package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/schema"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type UsageResult struct {
	Value int64
	Error error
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
	Error error
}

type TrashedBlobsResult struct {
	Value []TrashedBlob
	Error error
}

var ErrStorageFull error

func accountStorageLimit(database *sql.DB, ctx context.Context, user string, baseline int64, enabled bool) UsageResult {
	var result UsageResult
	result.Value = baseline
	if !enabled {
		return result
	}
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	limited := storagePlanLimitTx(opened.Value, ctx, user, baseline, enabled, time.Now().Unix())
	result.Value = limited.Value
	result.Error = limited.Error
	return result
}

func accountStorageUsed(database *sql.DB, ctx context.Context, userID string) UsageResult {
	var result UsageResult
	arguments := [1]any{userID}
	destinations := [1]any{&result.Value}
	row := database.QueryRowContext(ctx, "SELECT COALESCE((SELECT used_bytes FROM server_storage_usage WHERE user_id_hash=?1),0)", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	return result
}

func accountStorageUsedTx(transaction *sql.Tx, ctx context.Context, userID string) UsageResult {
	var result UsageResult
	arguments := [1]any{userID}
	destinations := [1]any{&result.Value}
	row := transaction.QueryRowContext(ctx, "SELECT COALESCE((SELECT used_bytes FROM server_storage_usage WHERE user_id_hash=?1),0)", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	return result
}

func accountStorageExceeds(before int64, after int64, limit int64) bool {
	return schema.StorageUsageRulesExceeds(before, after, limit)
}

func accountStorageReport(used int64, limit int64) AccountStorage {
	var result AccountStorage
	result.UsedBytes = used
	if limit > 0 {
		result.LimitBytes = limit
	}
	return result
}

func accountStorageRespondFull(writer http.ResponseWriter, storage AccountStorage) {
	var value StorageFullResponse
	value.Message = "account storage limit reached"
	value.Code = "storage_full"
	value.AccountStorage = storage
	transport.WriteJSON(writer, 413, value)
}

func accountStorageBlobAccountFolder(dbPath string, userID string) string {
	return fmt.Sprint(fmt.Sprint(fmt.Sprint(dbPath, ".blobs"), "/"), userID)
}

func accountStorageBlobStored(database *sql.DB, ctx context.Context, userID string, appID string, hash string) BlobStoredResult {
	var result BlobStoredResult
	arguments := [3]any{userID, appID, hash}
	destinations := [1]any{&result.Value}
	result.Error = database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3)", arguments[:3:3]...).Scan(destinations[:1:1]...)
	return result
}

func accountStorageRecordBlob(database *sql.DB, ctx context.Context, userID string, appID string, hash string, size int64) error {
	arguments := [4]any{userID, appID, hash, size}
	written := dbutil.Exec(database, ctx, `INSERT INTO server_blobs(user_id_hash,app_id,hash,size) VALUES(?1,?2,?3,?4)
ON CONFLICT(user_id_hash,app_id,hash) DO UPDATE SET trashed_at=0 WHERE trashed_at<>0
`, arguments[:4:4])
	return written.Error
}

func accountStorageTrashBlob(database *sql.DB, ctx context.Context, userID string, appID string, hash string, now int64) BlobStoredResult {
	result := accountStorageBlobStored(database, ctx, userID, appID, hash)
	if result.Error != nil || !result.Value {
		return result
	}
	arguments := []any{userID, appID, hash, now}
	written := dbutil.Exec(database, ctx, "UPDATE server_blobs SET trashed_at=?4 WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3 AND trashed_at=0", arguments)
	result.Error = written.Error
	return result
}

func accountStorageBlobTrashed(database *sql.DB, ctx context.Context, userID string, appID string, hash string) BlobStoredResult {
	var result BlobStoredResult
	arguments := [3]any{userID, appID, hash}
	destinations := [1]any{&result.Value}
	result.Error = database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3 AND trashed_at<>0)", arguments[:3:3]...).Scan(destinations[:1:1]...)
	return result
}

func accountStorageBlobSize(database *sql.DB, ctx context.Context, userID string, appID string, hash string) UsageResult {
	var result UsageResult
	arguments := [3]any{userID, appID, hash}
	destinations := [1]any{&result.Value}
	result.Error = database.QueryRowContext(ctx, "SELECT size FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3", arguments[:3:3]...).Scan(destinations[:1:1]...)
	return result
}

func accountStorageRestoreBlob(database *sql.DB, ctx context.Context, userID string, appID string, hash string) error {
	arguments := []any{userID, appID, hash}
	written := dbutil.Exec(database, ctx, "UPDATE server_blobs SET trashed_at=0 WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3", arguments)
	return written.Error
}

func accountStoragePurgeTrashedBlobs(database *sql.DB, ctx context.Context, dbPath string, now int64, days int) error {
	if days <= 0 {
		return nil
	}
	cutoff := now - (int64(days) * 86400)
	arguments := []any{cutoff}
	queried := dbutil.Query(database, ctx, "SELECT user_id_hash,app_id,hash FROM server_blobs WHERE trashed_at<>0 AND trashed_at<=?1", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	due := accountStorageTrashedBlobsDue(queried.Value)
	if due.Error != nil {
		return due.Error
	}
	for _, blob := range due.Value {
		if !wire.ValidUserID(blob.User) || !wire.ValidNamespace(blob.App) || !accountStorageValidBlobHash(blob.Hash) {
			continue
		}
		parts := []string{dbPath, ".blobs/", blob.User, "/", blob.App, "/", blob.Hash}
		removed := os.Remove(strings.Join(parts, ""))
		if removed != nil && !os.IsNotExist(removed) {
			return removed
		}
		values := []any{blob.User, blob.App, blob.Hash, cutoff}
		forgotten := dbutil.Exec(database, ctx, "DELETE FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3 AND trashed_at<>0 AND trashed_at<=?4", values)
		if forgotten.Error != nil {
			return forgotten.Error
		}
	}
	return nil
}

func accountStorageForgetBlob(database *sql.DB, ctx context.Context, userID string, appID string, hash string) error {
	arguments := []any{userID, appID, hash}
	written := dbutil.Exec(database, ctx, "DELETE FROM server_blobs WHERE user_id_hash=?1 AND app_id=?2 AND hash=?3", arguments)
	return written.Error
}

func accountStorageTrashedBlobsDue(rows *sql.Rows) TrashedBlobsResult {
	var result TrashedBlobsResult
	defer dbutil.IgnoreCleanupError(rows.Close)
	values := make([]TrashedBlob, 0)
	for rows.Next() {
		var blob TrashedBlob
		destinations := []any{&blob.User, &blob.App, &blob.Hash}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		values = append(values, blob)
	}
	result.Value = values
	result.Error = rows.Err()
	return result
}

func accountStorageValidBlobHash(hash string) bool {
	return protocol.BlobRulesValidHash(hash)
}

func accountStorageRemoveBlobs(dbPath string, userID string) error {
	if !wire.ValidUserID(userID) {
		return errors.New("invalid blob account")
	}
	return os.RemoveAll(accountStorageBlobAccountFolder(dbPath, userID))
}

func init() {
	ErrStorageFull = errors.New("account storage limit reached")
}
