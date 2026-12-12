package server

import (
	"database/sql"
	"net/http"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type DelegatedSyncRequest struct {
	Sync         SyncRequest `json:"sync"`
	Collection   string      `json:"collection"`
	Read         bool        `json:"read"`
	SinceVersion int64       `json:"since_version"`
	Limit        int         `json:"limit"`
}

type DelegatedSyncResponse struct {
	Collection  string                     `json:"collection"`
	Records     []protocol.EncryptedRecord `json:"records"`
	NextVersion int64                      `json:"next_version"`
	Truncated   bool                       `json:"truncated"`
	Applied     int                        `json:"applied"`
}

type BoundedRecordsResult struct {
	Value    []protocol.EncryptedRecord
	Error    error
	TooLarge bool
}

func delegatedSyncReadRecordsWithinBudget(rows *sql.Rows) BoundedRecordsResult {
	var result BoundedRecordsResult
	result.Value = make([]protocol.EncryptedRecord, 0)
	var responseBytes int64 = 256
	for rows.Next() {
		var record protocol.EncryptedRecord
		destinations := []any{&record.Collection, &record.ID, &record.KeyID, &record.Nonce, &record.Ciphertext, &record.UpdatedAt, &record.DeletedAt, &record.ContentHash, &record.SchemaVersion, &record.ParentID, &record.FreeBytes}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		encoded := wire.MarshalJSON(record)
		result.Error = encoded.Error
		if result.Error != nil {
			return result
		}
		if (responseBytes+int64(len(encoded.Value)))+1 > 1000000 {
			result.TooLarge = len(result.Value) == 0
			return result
		}
		responseBytes += (int64(len(encoded.Value)) + 1)
		result.Value = append(result.Value, record)
	}
	result.Error = rows.Err()
	return result
}

func delegatedSyncHandle(authorizations Authorizations, writer http.ResponseWriter, request *http.Request) {
	if !authorizationHTTPGuard(authorizations, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, authorizations.Configuration.MaxBodyBytes)
	var input DelegatedSyncRequest
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || input.Limit < 1 || input.Limit > 512 || input.SinceVersion < 0 {
		transport.WriteError(writer, 400, "invalid delegated sync request")
		return
	}
	sync := input.Sync
	if sync.ProtocolVersion != 6 || sync.FullSyncRequested || sync.Bootstrap || sync.IncludeLegacyData || sync.PublicKey != "" || len(sync.Habits) != 0 || len(sync.HabitDays) != 0 || len(sync.Sessions) != 0 || len(sync.MeditationLogs) != 0 || len(sync.SocialCache) != 0 || len(sync.Ops) != 0 || sync.ClientStateHash != "" || sync.LastServerStateHash != "" || sync.SinceServerVersion != 0 || sync.ClientClock != 0 || len(sync.ClientCapabilities) != 0 {
		transport.WriteError(writer, 403, "delegation permits only scoped encrypted records")
		return
	}
	ctx := request.Context()
	if syncValidationValidate(authorizations.Database, ctx, sync) != nil {
		transport.WriteError(writer, 400, "invalid delegated sync records or app")
		return
	}
	opened := dbutil.Begin(authorizations.Database, ctx, nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "delegated sync unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	principal := sessionAuthenticateTx(transaction, ctx, request, raw.Value, authorizations.NodeID, authorizations.Configuration.BaseURL)
	if principal.Authentication.Error != nil || principal.Authentication.Status != 0 {
		authn.Respond(writer, authorizations.Counters, principal.Authentication)
		return
	}
	grant := principal.Grant
	if sync.UserIDHash != grant.AccountID || sync.AppID != grant.AppID || sync.ClientID != grant.ClientID || input.Read && !authorizationAllowed(grant, input.Collection, false) || len(sync.EncryptedRecords) > 0 && !authorizationAllowed(grant, input.Collection, true) || (!input.Read && len(sync.EncryptedRecords) == 0) {
		transport.WriteError(writer, 403, "delegate scope mismatch")
		return
	}
	keyID := ""
	for _, scope := range grant.Scopes {
		if scope.Collection == input.Collection {
			keyID = scope.KeyID
		}
	}
	result := DelegatedSyncResponse{Collection: input.Collection, NextVersion: input.SinceVersion}
	allowance := storagePlanLimitTx(transaction, ctx, grant.AccountID, authorizations.Configuration.AccountStorageLimitBytes, authorizations.Configuration.StoragePlansEnabled, time.Now().Unix())
	if allowance.Error != nil {
		transport.WriteError(writer, 503, "storage unavailable")
		return
	}
	storageLimit := allowance.Value
	checkStorage := storageLimit > 0 && len(sync.EncryptedRecords) > 0
	var usedBefore int64 = 0
	if checkStorage {
		measured := accountStorageUsedTx(transaction, ctx, grant.AccountID)
		if measured.Error != nil {
			transport.WriteError(writer, 503, "delegated sync unavailable")
			return
		}
		usedBefore = measured.Value
	}
	for _, record := range sync.EncryptedRecords {
		if record.Collection != input.Collection || record.KeyID != keyID || record.DeletedAt != 0 {
			transport.WriteError(writer, 403, "delegate collection, key or operation mismatch")
			return
		}
		identifiers := [4]any{grant.AccountID, input.Collection, record.ID, keyID}
		var conflicting int64 = 0
		destinations := [1]any{&conflicting}
		existing := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND id=?3 AND key_id<>?4", identifiers[:4:4]...)
		if existing.Scan(destinations[:1:1]...) != nil {
			transport.WriteError(writer, 503, "delegated sync unavailable")
			return
		}
		if conflicting != 0 {
			transport.WriteError(writer, 403, "record key generation is outside grant")
			return
		}
		written := syncWritesUpsertRecord(transaction, ctx, grant.AccountID, record)
		if written.Error != nil {
			transport.WriteError(writer, 503, "delegated sync unavailable")
			return
		}
		result.Applied += written.Applied
	}
	if checkStorage {
		measured := accountStorageUsedTx(transaction, ctx, grant.AccountID)
		if measured.Error != nil {
			transport.WriteError(writer, 503, "delegated sync unavailable")
			return
		}
		if accountStorageExceeds(usedBefore, measured.Value, storageLimit) {
			accountStorageRespondFull(writer, accountStorageReport(usedBefore, storageLimit))
			return
		}
	}
	if input.Read {
		arguments := []any{grant.AccountID, input.Collection, keyID, input.SinceVersion, input.Limit}
		queried := dbutil.QueryTx(transaction, ctx, "SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND key_id=?3 AND server_version>?4 ORDER BY server_version,id LIMIT ?5", arguments)
		if queried.Error != nil {
			transport.WriteError(writer, 503, "delegated read unavailable")
			return
		}
		rows := queried.Value
		defer dbutil.IgnoreCleanupError(rows.Close)
		loaded := delegatedSyncReadRecordsWithinBudget(rows)
		_ = rows.Close()
		if loaded.Error != nil {
			transport.WriteError(writer, 503, "delegated read unavailable")
			return
		}
		if loaded.TooLarge {
			transport.WriteError(writer, 413, "record exceeds delegated response bound")
			return
		}
		result.Records = loaded.Value
		if len(result.Records) > 0 {
			last := result.Records[(int64(len(result.Records)) - 1)]
			cursor := [3]any{grant.AccountID, input.Collection, last.ID}
			destinations := [1]any{&result.NextVersion}
			row := transaction.QueryRowContext(ctx, "SELECT server_version FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND id=?3", cursor[:3:3]...)
			if row.Scan(destinations[:1:1]...) != nil {
				transport.WriteError(writer, 503, "delegated cursor unavailable")
				return
			}
		}
		arguments[3] = result.NextVersion
		var remaining int64 = 0
		destinations := [1]any{&remaining}
		row := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND key_id=?3 AND server_version>?4", arguments[:4:4]...)
		if row.Scan(destinations[:1:1]...) != nil {
			transport.WriteError(writer, 503, "delegated cursor unavailable")
			return
		}
		result.Truncated = remaining > 0
	}
	if transaction.Commit() != nil {
		transport.WriteError(writer, 503, "delegated sync unavailable")
		return
	}
	transport.WriteJSON(writer, 200, result)
}
