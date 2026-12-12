package main

type DelegatedSyncRequest struct {
	Sync         SyncRequest `json:"sync"`
	Collection   string      `json:"collection"`
	Read         bool        `json:"read"`
	SinceVersion int64       `json:"since_version"`
	Limit        int         `json:"limit"`
}

type DelegatedSyncResponse struct {
	Collection  string            `json:"collection"`
	Records     []EncryptedRecord `json:"records"`
	NextVersion int64             `json:"next_version"`
	Truncated   bool              `json:"truncated"`
	Applied     int               `json:"applied"`
}

type BoundedRecordsResult struct {
	Value    []EncryptedRecord
	Error    Error
	TooLarge bool
}

func delegatedSyncReadRecordsWithinBudget(rows *Rows) BoundedRecordsResult {
	var result BoundedRecordsResult
	result.Value = make([]EncryptedRecord, 0)
	var responseBytes int64 = 256
	for sqlNext(rows) {
		var record EncryptedRecord
		destinations := []any{&record.Collection, &record.ID, &record.KeyID, &record.Nonce, &record.Ciphertext, &record.UpdatedAt, &record.DeletedAt, &record.ContentHash, &record.SchemaVersion, &record.ParentID, &record.FreeBytes}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		encoded := jsonMarshal(record)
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
	result.Error = sqlRowsError(rows)
	return result
}

func delegatedSyncHandle(authorizations Authorizations, writer ResponseWriter, request *Request) {
	if !authorizationHttpGuard(authorizations, writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, authorizations.Configuration.MaxBodyBytes)
	var input DelegatedSyncRequest
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || input.Limit < 1 || input.Limit > 512 || input.SinceVersion < 0 {
		responseError(writer, 400, "invalid delegated sync request")
		return
	}
	sync := input.Sync
	if sync.ProtocolVersion != 6 || sync.FullSyncRequested || sync.Bootstrap || sync.IncludeLegacyData || sync.PublicKey != "" || len(sync.Habits) != 0 || len(sync.HabitDays) != 0 || len(sync.Sessions) != 0 || len(sync.MeditationLogs) != 0 || len(sync.SocialCache) != 0 || len(sync.Ops) != 0 || sync.ClientStateHash != "" || sync.LastServerStateHash != "" || sync.SinceServerVersion != 0 || sync.ClientClock != 0 || len(sync.ClientCapabilities) != 0 {
		responseError(writer, 403, "delegation permits only scoped encrypted records")
		return
	}
	context := httpContext(request)
	if syncValidationValidate(authorizations.Database, context, sync) !=
		nil {
		responseError(writer, 400, "invalid delegated sync records or app")
		return
	}
	opened := sqlBegin(authorizations.Database, context, nil)
	if opened.Error != nil {
		responseError(writer, 503, "delegated sync unavailable")
		return
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	principal := sessionAuthenticateTx(transaction, context, request, raw.Value, authorizations.NodeID, authorizations.Configuration.BaseURL)
	if principal.Authentication.Error != nil || principal.Authentication.Status != 0 {
		httpAuthRespond(writer, authorizations.Counters, principal.Authentication)
		return
	}
	grant := principal.Grant
	if sync.UserIDHash != grant.AccountID || sync.AppID != grant.AppID || sync.ClientID != grant.ClientID || input.Read && !authorizationAllowed(grant, input.Collection, false) || len(sync.EncryptedRecords) > 0 && !authorizationAllowed(grant, input.Collection, true) || (!input.Read && len(sync.EncryptedRecords) == 0) {
		responseError(writer, 403, "delegate scope mismatch")
		return
	}
	keyID := ""
	for _, scope := range grant.Scopes {
		if scope.Collection == input.Collection {
			keyID = scope.KeyID
		}
	}
	result := DelegatedSyncResponse{Collection: input.Collection, NextVersion: input.SinceVersion}
	allowance := storagePlanLimitTx(transaction, context, grant.AccountID, authorizations.Configuration.AccountStorageLimitBytes, authorizations.Configuration.StoragePlansEnabled, timeUnix(timeNow()))
	if allowance.Error != nil {
		responseError(writer, 503, "storage unavailable")
		return
	}
	storageLimit := allowance.Value
	checkStorage := storageLimit > 0 && len(sync.EncryptedRecords) > 0
	var usedBefore int64 = 0
	if checkStorage {
		measured := accountStorageUsedTx(transaction, context, grant.AccountID)
		if measured.Error != nil {
			responseError(writer, 503, "delegated sync unavailable")
			return
		}
		usedBefore = measured.Value
	}
	for _, record := range sync.EncryptedRecords {
		if record.Collection != input.Collection || record.KeyID != keyID || record.DeletedAt != 0 {
			responseError(writer, 403, "delegate collection, key or operation mismatch")
			return
		}
		identifiers := [4]any{grant.AccountID, input.Collection, record.ID, keyID}
		var conflicting int64 = 0
		destinations := [1]any{&conflicting}
		existing := sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND id=?3 AND key_id<>?4", identifiers[:4:4])
		if sqlScanRow(existing, destinations[:1:1]) !=
			nil {
			responseError(writer, 503, "delegated sync unavailable")
			return
		}
		if conflicting != 0 {
			responseError(writer, 403, "record key generation is outside grant")
			return
		}
		written := syncWritesUpsertRecord(transaction, context, grant.AccountID, record)
		if written.Error != nil {
			responseError(writer, 503, "delegated sync unavailable")
			return
		}
		result.Applied += written.Applied
	}
	if checkStorage {
		measured := accountStorageUsedTx(transaction, context, grant.AccountID)
		if measured.Error != nil {
			responseError(writer, 503, "delegated sync unavailable")
			return
		}
		if accountStorageExceeds(usedBefore, measured.Value, storageLimit) {
			accountStorageRespondFull(writer, accountStorageReport(usedBefore, storageLimit))
			return
		}
	}
	if input.Read {
		arguments := []any{grant.AccountID, input.Collection, keyID, input.SinceVersion, input.Limit}
		queried := sqlQueryTx(transaction, context, "SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND key_id=?3 AND server_version>?4 ORDER BY server_version,id LIMIT ?5", arguments)
		if queried.Error != nil {
			responseError(writer, 503, "delegated read unavailable")
			return
		}
		rows := queried.Value
		defer ignoreCleanupError(rows.Close)
		loaded := delegatedSyncReadRecordsWithinBudget(rows)
		sqlCloseRows(rows)
		if loaded.Error != nil {
			responseError(writer, 503, "delegated read unavailable")
			return
		}
		if loaded.TooLarge {
			responseError(writer, 413, "record exceeds delegated response bound")
			return
		}
		result.Records = loaded.Value
		if len(result.Records) > 0 {
			last := result.Records[(int64(len(result.Records)) - 1)]
			cursor := [3]any{grant.AccountID, input.Collection, last.ID}
			destinations := [1]any{&result.NextVersion}
			row := sqlQueryRowTx(transaction, context, "SELECT server_version FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND id=?3", cursor[:3:3])
			if sqlScanRow(row, destinations[:1:1]) !=
				nil {
				responseError(writer, 503, "delegated cursor unavailable")
				return
			}
		}
		arguments[3] = result.NextVersion
		var remaining int64 = 0
		destinations := [1]any{&remaining}
		row := sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 AND key_id=?3 AND server_version>?4", arguments[:4:4])
		if sqlScanRow(row, destinations[:1:1]) !=
			nil {
			responseError(writer, 503, "delegated cursor unavailable")
			return
		}
		result.Truncated = remaining > 0
	}
	if sqlCommit(transaction) !=
		nil {
		responseError(writer, 503, "delegated sync unavailable")
		return
	}
	responseJSON(writer, 200, result)
}
