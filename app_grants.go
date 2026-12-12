package main

import (
	"strings"
)

type GrantResult struct {
	Value AppGrant
	Error Error
}

type GrantsResult struct {
	Value []AppGrant
	Error Error
}

type GrantedRecordsResult struct {
	Value []EncryptedRecord
	Error Error
}

type CollectionVisibilityResult struct {
	Value string
	Found bool
	Error Error
}

type appGrantsTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

type appGrantsExecResult struct {
	Value Result
	Error Error
}

type appGrantsRowsResult struct {
	Value *Rows
	Error Error
}

func appGrantsBegin(Database *Database, Context Context, Options *TransactionOptions) appGrantsTransactionResult {
	var result appGrantsTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

func appGrantsInsertGrant(Transaction *SQLTransaction, Context Context, Query string, Id string, UserID string, Source string, Target string, Prefix string, Permission string) appGrantsExecResult {
	var result appGrantsExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Id, UserID, Source, Target, Prefix, Permission)
	return result
}

func appGrantsInsertCreateAudit(Transaction *SQLTransaction, Context Context, Query string, Id string, UserID string, Payload string) appGrantsExecResult {
	var result appGrantsExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Id, UserID, Payload)
	return result
}

func appGrantsInsertRevokeAudit(Transaction *SQLTransaction, Context Context, Query string, Id string, UserID string) appGrantsExecResult {
	var result appGrantsExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Id, UserID)
	return result
}

func appGrantsRevokeGrant(Transaction *SQLTransaction, Context Context, Query string, UserID string, Id string) appGrantsExecResult {
	var result appGrantsExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, UserID, Id)
	return result
}

func appGrantsQueryRows(Database *Database, Context Context, Query string, UserID string) appGrantsRowsResult {
	var result appGrantsRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, UserID)
	return result
}

func appGrantsQueryRecordRows(Database *Database, Context Context, Query string, UserID string, Prefix string) appGrantsRowsResult {
	var result appGrantsRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, UserID, Prefix)
	return result
}

func appGrantsQueryPrefixRows(Database *Database, Context Context, Query string, UserID string, Pattern string, Prefix string) appGrantsRowsResult {
	var result appGrantsRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, UserID, Pattern, Prefix)
	return result
}

func appGrantsAuditJSON(request AppGrantRequest) string {
	encoded := jsonMarshal(request)
	if encoded.Error != nil {
		return "{}"
	}
	return string(encoded.Value)
}

func appGrantsCreate(database *Database, context Context, userID string, request AppGrantRequest, missingUser Error) GrantResult {
	var result GrantResult
	generated := resourceIdNew()
	if generated.Error != nil {
		result.Error = generated.Error
		return result
	}
	if request.Permission == "" {
		request.Permission = "read"
	}
	source := appStoreExists(database, context, request.SourceAppID)
	result.Error = source.Error
	if source.Error != nil {
		return result
	}
	if !source.Value {
		result.Error = sqlNoRows()
		return result
	}
	target := appStoreExists(database, context, request.TargetAppID)
	result.Error = target.Error
	if target.Error != nil {
		return result
	}
	if !target.Value {
		result.Error = sqlNoRows()
		return result
	}
	visibility := appGrantsVisibility(database, context, request.SourceAppID, request.CollectionPrefix)
	result.Error = visibility.Error
	if visibility.Error != nil {
		return result
	}
	if !visibility.Found {
		result.Error = errorsNew("collection is not registered for source app")
		return result
	}
	if visibility.Value == "private" {
		result.Error = errorsNew("private collections cannot be granted across apps")
		return result
	}
	begun := appGrantsBegin(database, context, nil)
	result.Error = begun.Error
	if begun.Error != nil {
		return result
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	result.Error = accountStateTouch(transaction, context, userID, missingUser)
	if result.Error != nil {
		return result
	}
	written := appGrantsInsertGrant(transaction, context, `INSERT INTO server_app_grants(id,user_id_hash,source_app_id,target_app_id,collection_prefix,permission,status)
VALUES(?1,?2,?3,?4,?5,?6,'active')
`, generated.Value, userID, request.SourceAppID, request.TargetAppID, request.CollectionPrefix, request.Permission)
	result.Error = written.Error
	if written.Error != nil {
		return result
	}
	audited := appGrantsInsertCreateAudit(transaction, context, "INSERT INTO server_app_grant_audit(grant_id,user_id_hash,action,payload_json) VALUES(?1,?2,'create',?3)", generated.Value, userID, appGrantsAuditJSON(request))
	result.Error = audited.Error
	if audited.Error != nil {
		return result
	}
	result.Error = sqlCommit(transaction)
	if result.Error != nil {
		return result
	}
	return appGrantsByID(database, context, userID, generated.Value)
}

func appGrantsByID(database *Database, context Context, userID string, id string) GrantResult {
	var result GrantResult
	row := database.QueryRowContext(context, `SELECT id,user_id_hash,source_app_id,target_app_id,collection_prefix,permission,status,created_at,updated_at,revoked_at
FROM server_app_grants WHERE user_id_hash=?1 AND id=?2
`, userID, id)
	result.Error = row.Scan(&result.Value.ID, &result.Value.UserIDHash, &result.Value.SourceAppID, &result.Value.TargetAppID, &result.Value.CollectionPrefix, &result.Value.Permission, &result.Value.Status, &result.Value.CreatedAt, &result.Value.UpdatedAt, &result.Value.RevokedAt)
	return result
}

func appGrantsList(database *Database, context Context, userID string) GrantsResult {
	var result GrantsResult
	queried := appGrantsQueryRows(database, context, `SELECT id,user_id_hash,source_app_id,target_app_id,collection_prefix,permission,status,created_at,updated_at,revoked_at
FROM server_app_grants WHERE user_id_hash=?1 ORDER BY updated_at DESC,id
`, userID)
	result.Error = queried.Error
	if queried.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	values := make([]AppGrant, 0)
	for sqlNext(rows) {
		var grant AppGrant
		result.Error = rows.Scan(&grant.ID, &grant.UserIDHash, &grant.SourceAppID, &grant.TargetAppID, &grant.CollectionPrefix, &grant.Permission, &grant.Status, &grant.CreatedAt, &grant.UpdatedAt, &grant.RevokedAt)
		if result.Error != nil {
			return result
		}
		values = append(values, grant)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}

func appGrantsRevoke(database *Database, context Context, userID string, id string) Error {
	begun := appGrantsBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	revoked := appGrantsRevokeGrant(transaction, context, `UPDATE server_app_grants
SET status='revoked', revoked_at=CURRENT_TIMESTAMP, updated_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND id=?2 AND status='active'
`, userID, id)
	if revoked.Error != nil {
		return revoked.Error
	}
	affected := sqlRowsAffected(revoked.Value)
	if affected.Error != nil || int(affected.Value) == 0 {
		return sqlNoRows()
	}
	audited := appGrantsInsertRevokeAudit(transaction, context, "INSERT INTO server_app_grant_audit(grant_id,user_id_hash,action) VALUES(?1,?2,'revoke')", id, userID)
	if audited.Error != nil {
		return audited.Error
	}
	return sqlCommit(transaction)
}

func appGrantsAuthorizedRecords(database *Database, context Context, userID string, source string, target string, prefix string, scopeNotOwned Error, missingUser Error) GrantedRecordsResult {
	var result GrantedRecordsResult
	source = strings.TrimSpace(source)
	target = strings.TrimSpace(target)
	prefix = strings.TrimSpace(prefix)
	if source == "" || target == "" || prefix == "" {
		result.Error = errorsNew("source_app_id, target_app_id, and collection_prefix are required")
		return result
	}
	visibility := appGrantsVisibility(database, context, source, prefix)
	result.Error = visibility.Error
	if visibility.Error != nil {
		return result
	}
	if !visibility.Found {
		result.Error = scopeNotOwned
		return result
	}
	exists := appStoreExists(database, context, target)
	result.Error = exists.Error
	if exists.Error != nil {
		return result
	}
	if !exists.Value {
		result.Error = sqlNoRows()
		return result
	}
	if source != target {
		var count = 0
		row := database.QueryRowContext(context, `SELECT EXISTS(
 SELECT 1 FROM server_app_grants
 WHERE user_id_hash=?1 AND source_app_id=?2 AND target_app_id=?3
   AND collection_prefix=?4 AND permission='read' AND status='active'
)
`, userID, source, target, prefix)
		result.Error = row.Scan(&count)
		if result.Error != nil {
			return result
		}
		if count == 0 {
			result.Error = missingUser
			return result
		}
	}
	return appGrantsRecords(database, context, userID, prefix)
}

func appGrantsVisibility(database *Database, context Context, appID string, prefix string) CollectionVisibilityResult {
	var result CollectionVisibilityResult
	value := ""
	row := database.QueryRowContext(context, "SELECT visibility FROM server_app_collections WHERE app_id=?1 AND collection_prefix=?2", appID, prefix)
	err := row.Scan(&value)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	result.Error = err
	if err != nil {
		return result
	}
	result.Value = value
	result.Found = true
	return result
}

func appGrantsRecords(database *Database, context Context, userID string, prefix string) GrantedRecordsResult {
	var result GrantedRecordsResult
	var queried appGrantsRowsResult
	if strings.HasSuffix(prefix, ".*") {
		pattern := scopeLikePatternForCollectionPrefix(prefix)
		if pattern.Count == 0 {
			result.Error = errorsNew("collection pattern allocation failed")
			return result
		}
		value_3 := `SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records WHERE user_id_hash=?1 AND collection LIKE ?2 ESCAPE '\'
  AND substr(collection,1,length(?3))=?3 ORDER BY collection,id
`
		value_4 := string(pattern.Data[:pattern.Count])
		queried = appGrantsQueryPrefixRows(database, context, value_3, userID, value_4, strings.TrimSuffix(prefix, "*"))
	} else {
		queried = appGrantsQueryRecordRows(database, context, `SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 ORDER BY collection,id
`, userID, prefix)
	}
	result.Error = queried.Error
	if queried.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	values := make([]EncryptedRecord, 0)
	for sqlNext(rows) {
		var record EncryptedRecord
		result.Error = rows.Scan(&record.Collection, &record.ID, &record.KeyID, &record.Nonce, &record.Ciphertext, &record.UpdatedAt, &record.DeletedAt, &record.ContentHash, &record.SchemaVersion, &record.ParentID, &record.FreeBytes)
		if result.Error != nil {
			return result
		}
		values = append(values, record)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}
