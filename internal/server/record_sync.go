package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/peers"
	"mesh/internal/protocol"
	"mesh/internal/records"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type RecordCursor struct {
	Version    int64  `json:"version"`
	Collection string `json:"collection"`
	ID         string `json:"id"`
}

type RecordPageOptions struct {
	EncryptedRecordsOnly bool          `json:"encrypted_records_only,omitempty"`
	RecordLimit          int           `json:"record_limit,omitempty"`
	RecordCursor         *RecordCursor `json:"record_cursor,omitempty"`
	IncludeMetadata      bool          `json:"include_metadata,omitempty"`
	RecordEncoding       string        `json:"record_encoding,omitempty"`
}

type RecordPageOptionsResult struct {
	Value RecordPageOptions
	Error error
}

type RecordSyncResponse struct {
	ProtocolVersion      int                 `json:"protocol_version"`
	Status               string              `json:"status"`
	ServerVersion        int64               `json:"server_version"`
	ServerClock          int64               `json:"server_clock"`
	EncryptedRecordsOnly bool                `json:"encrypted_records_only"`
	RecordCursor         *RecordCursor       `json:"record_cursor,omitempty"`
	ChangesComplete      bool                `json:"changes_complete"`
	Changes              SyncChanges         `json:"changes"`
	Applied              protocol.SyncResult `json:"applied"`
	MinSupportedProtocol int                 `json:"min_supported_protocol"`
	LatestProtocol       int                 `json:"latest_protocol"`
	ServerLatestProtocol int                 `json:"server_latest_protocol"`
	AccountStorage       *AccountStorage     `json:"account_storage,omitempty"`
	ServerCapabilities   []string            `json:"server_capabilities,omitempty"`
	AccountAlias         *string             `json:"account_alias,omitempty"`
	ProfileIcon          *int                `json:"profile_icon,omitempty"`
	PackageSequence      int64               `json:"package_sequence,omitempty"`
}

type RecordPage struct {
	Records []protocol.EncryptedRecord
	Cursor  *RecordCursor
	Error   error
}

func recordSyncRead(bytes []byte) RecordPageOptionsResult {
	var result RecordPageOptionsResult
	result.Error = json.Unmarshal(bytes, &result.Value)
	return result
}

func recordSyncValid(input SyncRequest, options RecordPageOptions) bool {
	if input.ProtocolVersion < 6 || input.AppID == "" || input.SinceServerVersion < 0 || options.RecordLimit < 0 || options.RecordLimit > 200 || len(input.EncryptedRecords) > 200 || input.IncludeLegacyData || input.FullSyncRequested || input.Bootstrap || input.LastServerStateHash != "" || input.ClientStateHash != "" || (options.RecordEncoding != "" && options.RecordEncoding != "gzip-v1") || len(input.Ops) > 0 || len(input.Habits) > 0 || len(input.HabitDays) > 0 || len(input.Sessions) > 0 || len(input.MeditationLogs) > 0 || len(input.SocialCache) > 0 {
		return false
	}
	if options.RecordCursor != nil {
		cursor := options.RecordCursor
		return cursor.Version >= input.SinceServerVersion && cursor.Version > 0 && wire.ValidNamespace(cursor.Collection) && wire.ValidEncryptedRecordID(cursor.ID)
	}
	return true
}

func recordSyncPage(database *sql.DB, ctx context.Context, input SyncRequest, options RecordPageOptions, through int64) RecordPage {
	var result RecordPage
	result.Records = make([]protocol.EncryptedRecord, 0)
	version := input.SinceServerVersion
	collection := ""
	id := ""
	if options.RecordCursor != nil {
		version = options.RecordCursor.Version
		collection = options.RecordCursor.Collection
		id = options.RecordCursor.ID
	}
	limit := options.RecordLimit
	if limit == 0 {
		limit = 200
	}
	arguments := [8]any{input.UserIDHash, input.AppID, version, collection, id, through, limit + 1, options.RecordEncoding}
	queried := dbutil.Query(database, ctx, `
SELECT r.collection,r.id,r.key_id,
       CASE WHEN ?8='gzip-v1' AND p.nonce IS NOT NULL THEN p.nonce ELSE r.nonce END,
       CASE WHEN ?8='gzip-v1' AND p.ciphertext IS NOT NULL THEN p.ciphertext ELSE r.ciphertext END,
       r.updated_at,
       r.deleted_at,r.content_hash,r.schema_version,r.parent_id,r.server_version,r.free_bytes
FROM server_encrypted_records r
LEFT JOIN server_record_packing p
  ON p.user_id_hash=r.user_id_hash AND p.collection=r.collection AND p.id=r.id
WHERE r.user_id_hash=?1 AND r.server_version>=?3 AND r.server_version<=?6
  AND (r.server_version>?3 OR (r.server_version=?3 AND ?4!='' AND
       (r.collection>?4 OR (r.collection=?4 AND r.id>?5))))
  AND EXISTS (SELECT 1 FROM server_app_collections c WHERE (c.app_id=?2 OR c.app_id='entity')
       AND (r.collection=c.collection_prefix OR
            (substr(c.collection_prefix,-2)='.*' AND
             substr(r.collection,1,length(c.collection_prefix)-1)=
             substr(c.collection_prefix,1,length(c.collection_prefix)-1))))
ORDER BY r.server_version,r.collection,r.id LIMIT ?7
`, arguments[:8:8])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	var last RecordCursor
	var bytes int64 = 0
	for rows.Next() {
		var item protocol.EncryptedRecord
		var itemVersion int64 = 0
		destinations := []any{&item.Collection, &item.ID, &item.KeyID, &item.Nonce, &item.Ciphertext, &item.UpdatedAt, &item.DeletedAt, &item.ContentHash, &item.SchemaVersion, &item.ParentID, &itemVersion, &item.FreeBytes}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		if !protocol.RecordPageRulesRoom(int64(len(result.Records)), int64(limit), bytes, int64(len(item.Ciphertext))) {
			result.Cursor = new(RecordCursor)
			result.Cursor.Version = last.Version
			result.Cursor.Collection = last.Collection
			result.Cursor.ID = last.ID
			break
		}
		result.Records = append(result.Records, item)
		bytes += int64(len(item.Ciphertext))
		last.Version = itemVersion
		last.Collection = item.Collection
		last.ID = item.ID
	}
	result.Error = rows.Err()
	return result
}

func recordSyncHandle(database *sql.DB, counters *transport.ServerMetrics, notifications *records.SyncHub, missingUser error, writer http.ResponseWriter, request *http.Request, input SyncRequest, options RecordPageOptions, publicKey []byte, storageLimit int64, committed *bool, dbPath string) bool {
	if !recordSyncValid(input, options) {
		transport.WriteError(writer, 400, "invalid encrypted record page request")
		return false
	}
	ctx := request.Context()
	before := authn.AccountStateCurrentVersion(database, ctx, input.UserIDHash)
	if before.Error != nil {
		transport.WriteError(writer, 500, "record version failed")
		return false
	}
	if input.SinceServerVersion > before.Value || (options.RecordCursor != nil && options.RecordCursor.Version > before.Value) {
		transport.WriteError(writer, 409, "record cursor is ahead of this node")
		return false
	}
	applied := syncApplicationApplyWithinLimit(database, ctx, input, publicKey, missingUser, storageLimit)
	if errors.Is(applied.Error, ErrStorageFull) {
		accountStorageRespondFull(writer, applied.Storage)
		return false
	}
	if applied.Error != nil {
		transport.WriteError(writer, 500, "record upload failed")
		return false
	}
	*(committed) = true
	current := authn.AccountStateCurrentVersion(database, ctx, input.UserIDHash)
	if current.Error != nil {
		transport.WriteError(writer, 500, "record version failed")
		return false
	}
	used := accountStorageUsed(database, ctx, input.UserIDHash)
	if used.Error != nil {
		transport.WriteError(writer, 500, "account storage failed")
		return false
	}
	page := recordSyncPage(database, ctx, input, options, current.Value)
	if page.Error != nil {
		transport.WriteError(writer, 500, "record page failed")
		return false
	}
	var value RecordSyncResponse
	value.ProtocolVersion = input.ProtocolVersion
	value.Status = "ok"
	value.ServerVersion = current.Value
	value.ServerClock = current.Value
	value.EncryptedRecordsOnly = true
	value.RecordCursor = page.Cursor
	value.ChangesComplete = page.Cursor == nil
	value.Changes = syncRequestEmptyChanges()
	value.Changes.EncryptedRecords = protocol.EncryptedRecordReadableBy(page.Records, input.ClientCapabilities)
	value.Applied = applied.Value
	value.MinSupportedProtocol = 1
	value.LatestProtocol = input.ProtocolVersion
	value.ServerLatestProtocol = 6
	if options.IncludeMetadata && page.Cursor == nil {
		alias := accountProfileAlias(database, ctx, input.UserIDHash)
		icon := accountProfileIcon(database, ctx, input.UserIDHash)
		social := friendStoreAuthoritative(database, ctx, input.UserIDHash)
		if alias.Error != nil || icon.Error != nil || social.Error != nil {
			transport.WriteError(writer, 500, "record metadata failed")
			return false
		}
		value.AccountAlias = &alias.Value
		value.ProfileIcon = &icon.Value
		value.Changes.SocialCache = social.Value
		value.ServerCapabilities = peers.NodeInfoCapabilities()
		value.PackageSequence = packageHTTPLatestSequence(dbPath, input.AppID)
	}
	accountStorage := accountStorageReport(used.Value, storageLimit)
	value.AccountStorage = &accountStorage
	if applied.Value.EncryptedRecords > 0 {
		counters.SyncEncryptedRecords.Add(uint64(applied.Value.EncryptedRecords))
		records.SyncHubPublish(notifications, input.UserIDHash, current.Value)
	}
	var entry protocol.SyncAuditEntry
	entry.UserIDHash = input.UserIDHash
	entry.ClientID = input.ClientID
	entry.AppID = input.AppID
	entry.ProtocolVersion = input.ProtocolVersion
	entry.SinceServerVersion = input.SinceServerVersion
	entry.ClientClock = input.ClientClock
	entry.ServerVersion = current.Value
	entry.Applied = applied.Value
	_ = syncAuditRecord(database, ctx, entry)
	transport.WriteJSONRequest(writer, request, 200, value)
	return true
}
