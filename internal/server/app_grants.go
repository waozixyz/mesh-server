package server

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/wire"
)

type GrantResult struct {
	Value protocol.AppGrant
	Error error
}

type GrantsResult struct {
	Value []protocol.AppGrant
	Error error
}

type GrantedRecordsResult struct {
	Value []protocol.EncryptedRecord
	Error error
}

type CollectionVisibilityResult struct {
	Value string
	Found bool
	Error error
}

type appGrantsTransactionResult struct {
	Value *sql.Tx
	Error error
}

type appGrantsExecResult struct {
	Value sql.Result
	Error error
}

type appGrantsRowsResult struct {
	Value *sql.Rows
	Error error
}

func appGrantsBegin(database *sql.DB, ctx context.Context, options *sql.TxOptions) appGrantsTransactionResult {
	var result appGrantsTransactionResult
	result.Value, result.Error = database.BeginTx(ctx, options)
	return result
}

func appGrantsInsertGrant(transaction *sql.Tx, ctx context.Context, query string, id string, userID string, source string, target string, prefix string, permission string) appGrantsExecResult {
	var result appGrantsExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, id, userID, source, target, prefix, permission)
	return result
}

func appGrantsInsertCreateAudit(transaction *sql.Tx, ctx context.Context, query string, id string, userID string, payload string) appGrantsExecResult {
	var result appGrantsExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, id, userID, payload)
	return result
}

func appGrantsInsertRevokeAudit(transaction *sql.Tx, ctx context.Context, query string, id string, userID string) appGrantsExecResult {
	var result appGrantsExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, id, userID)
	return result
}

func appGrantsRevokeGrant(transaction *sql.Tx, ctx context.Context, query string, userID string, id string) appGrantsExecResult {
	var result appGrantsExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, userID, id)
	return result
}

func appGrantsQueryRows(database *sql.DB, ctx context.Context, query string, userID string) appGrantsRowsResult {
	var result appGrantsRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, userID)
	return result
}

func appGrantsQueryRecordRows(database *sql.DB, ctx context.Context, query string, userID string, prefix string) appGrantsRowsResult {
	var result appGrantsRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, userID, prefix)
	return result
}

func appGrantsQueryPrefixRows(database *sql.DB, ctx context.Context, query string, userID string, pattern string, prefix string) appGrantsRowsResult {
	var result appGrantsRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, userID, pattern, prefix)
	return result
}

func appGrantsAuditJSON(request protocol.AppGrantRequest) string {
	encoded := wire.MarshalJSON(request)
	if encoded.Error != nil {
		return "{}"
	}
	return string(encoded.Value)
}

func appGrantsCreate(database *sql.DB, ctx context.Context, userID string, request protocol.AppGrantRequest, missingUser error) GrantResult {
	var result GrantResult
	generated := protocol.ResourceIdNew()
	if generated.Error != nil {
		result.Error = generated.Error
		return result
	}
	if request.Permission == "" {
		request.Permission = "read"
	}
	source := appStoreExists(database, ctx, request.SourceAppID)
	result.Error = source.Error
	if source.Error != nil {
		return result
	}
	if !source.Value {
		result.Error = sql.ErrNoRows
		return result
	}
	target := appStoreExists(database, ctx, request.TargetAppID)
	result.Error = target.Error
	if target.Error != nil {
		return result
	}
	if !target.Value {
		result.Error = sql.ErrNoRows
		return result
	}
	visibility := appGrantsVisibility(database, ctx, request.SourceAppID, request.CollectionPrefix)
	result.Error = visibility.Error
	if visibility.Error != nil {
		return result
	}
	if !visibility.Found {
		result.Error = errors.New("collection is not registered for source app")
		return result
	}
	if visibility.Value == "private" {
		result.Error = errors.New("private collections cannot be granted across apps")
		return result
	}
	begun := appGrantsBegin(database, ctx, nil)
	result.Error = begun.Error
	if begun.Error != nil {
		return result
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	result.Error = authn.AccountStateTouch(transaction, ctx, userID, missingUser)
	if result.Error != nil {
		return result
	}
	written := appGrantsInsertGrant(transaction, ctx, `INSERT INTO server_app_grants(id,user_id_hash,source_app_id,target_app_id,collection_prefix,permission,status)
VALUES(?1,?2,?3,?4,?5,?6,'active')
`, generated.Value, userID, request.SourceAppID, request.TargetAppID, request.CollectionPrefix, request.Permission)
	result.Error = written.Error
	if written.Error != nil {
		return result
	}
	audited := appGrantsInsertCreateAudit(transaction, ctx, "INSERT INTO server_app_grant_audit(grant_id,user_id_hash,action,payload_json) VALUES(?1,?2,'create',?3)", generated.Value, userID, appGrantsAuditJSON(request))
	result.Error = audited.Error
	if audited.Error != nil {
		return result
	}
	result.Error = transaction.Commit()
	if result.Error != nil {
		return result
	}
	return appGrantsByID(database, ctx, userID, generated.Value)
}

func appGrantsByID(database *sql.DB, ctx context.Context, userID string, id string) GrantResult {
	var result GrantResult
	row := database.QueryRowContext(ctx, `SELECT id,user_id_hash,source_app_id,target_app_id,collection_prefix,permission,status,created_at,updated_at,revoked_at
FROM server_app_grants WHERE user_id_hash=?1 AND id=?2
`, userID, id)
	result.Error = row.Scan(&result.Value.ID, &result.Value.UserIDHash, &result.Value.SourceAppID, &result.Value.TargetAppID, &result.Value.CollectionPrefix, &result.Value.Permission, &result.Value.Status, &result.Value.CreatedAt, &result.Value.UpdatedAt, &result.Value.RevokedAt)
	return result
}

func appGrantsList(database *sql.DB, ctx context.Context, userID string) GrantsResult {
	var result GrantsResult
	queried := appGrantsQueryRows(database, ctx, `SELECT id,user_id_hash,source_app_id,target_app_id,collection_prefix,permission,status,created_at,updated_at,revoked_at
FROM server_app_grants WHERE user_id_hash=?1 ORDER BY updated_at DESC,id
`, userID)
	result.Error = queried.Error
	if queried.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	values := make([]protocol.AppGrant, 0)
	for rows.Next() {
		var grant protocol.AppGrant
		result.Error = rows.Scan(&grant.ID, &grant.UserIDHash, &grant.SourceAppID, &grant.TargetAppID, &grant.CollectionPrefix, &grant.Permission, &grant.Status, &grant.CreatedAt, &grant.UpdatedAt, &grant.RevokedAt)
		if result.Error != nil {
			return result
		}
		values = append(values, grant)
	}
	result.Value = values
	result.Error = rows.Err()
	return result
}

func appGrantsRevoke(database *sql.DB, ctx context.Context, userID string, id string) error {
	begun := appGrantsBegin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	revoked := appGrantsRevokeGrant(transaction, ctx, `UPDATE server_app_grants
SET status='revoked', revoked_at=CURRENT_TIMESTAMP, updated_at=CURRENT_TIMESTAMP
WHERE user_id_hash=?1 AND id=?2 AND status='active'
`, userID, id)
	if revoked.Error != nil {
		return revoked.Error
	}
	affected := dbutil.RowsAffected(revoked.Value)
	if affected.Error != nil || int(affected.Value) == 0 {
		return sql.ErrNoRows
	}
	audited := appGrantsInsertRevokeAudit(transaction, ctx, "INSERT INTO server_app_grant_audit(grant_id,user_id_hash,action) VALUES(?1,?2,'revoke')", id, userID)
	if audited.Error != nil {
		return audited.Error
	}
	return transaction.Commit()
}

func appGrantsAuthorizedRecords(database *sql.DB, ctx context.Context, userID string, source string, target string, prefix string, scopeNotOwned error, missingUser error) GrantedRecordsResult {
	var result GrantedRecordsResult
	source = strings.TrimSpace(source)
	target = strings.TrimSpace(target)
	prefix = strings.TrimSpace(prefix)
	if source == "" || target == "" || prefix == "" {
		result.Error = errors.New("source_app_id, target_app_id, and collection_prefix are required")
		return result
	}
	visibility := appGrantsVisibility(database, ctx, source, prefix)
	result.Error = visibility.Error
	if visibility.Error != nil {
		return result
	}
	if !visibility.Found {
		result.Error = scopeNotOwned
		return result
	}
	exists := appStoreExists(database, ctx, target)
	result.Error = exists.Error
	if exists.Error != nil {
		return result
	}
	if !exists.Value {
		result.Error = sql.ErrNoRows
		return result
	}
	if source != target {
		var count = 0
		row := database.QueryRowContext(ctx, `SELECT EXISTS(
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
	return appGrantsRecords(database, ctx, userID, prefix)
}

func appGrantsVisibility(database *sql.DB, ctx context.Context, appID string, prefix string) CollectionVisibilityResult {
	var result CollectionVisibilityResult
	value := ""
	row := database.QueryRowContext(ctx, "SELECT visibility FROM server_app_collections WHERE app_id=?1 AND collection_prefix=?2", appID, prefix)
	err := row.Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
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

func appGrantsRecords(database *sql.DB, ctx context.Context, userID string, prefix string) GrantedRecordsResult {
	var result GrantedRecordsResult
	var queried appGrantsRowsResult
	if strings.HasSuffix(prefix, ".*") {
		pattern := protocol.ScopeLikePatternForCollectionPrefix(prefix)
		if pattern.Count == 0 {
			result.Error = errors.New("collection pattern allocation failed")
			return result
		}
		grantSQL := `SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records WHERE user_id_hash=?1 AND collection LIKE ?2 ESCAPE '\'
  AND substr(collection,1,length(?3))=?3 ORDER BY collection,id
`
		queried = appGrantsQueryPrefixRows(database, ctx, grantSQL, userID, string(pattern.Data[:pattern.Count]), strings.TrimSuffix(prefix, "*"))
	} else {
		queried = appGrantsQueryRecordRows(database, ctx, `SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2 ORDER BY collection,id
`, userID, prefix)
	}
	result.Error = queried.Error
	if queried.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	values := make([]protocol.EncryptedRecord, 0)
	for rows.Next() {
		var record protocol.EncryptedRecord
		result.Error = rows.Scan(&record.Collection, &record.ID, &record.KeyID, &record.Nonce, &record.Ciphertext, &record.UpdatedAt, &record.DeletedAt, &record.ContentHash, &record.SchemaVersion, &record.ParentID, &record.FreeBytes)
		if result.Error != nil {
			return result
		}
		values = append(values, record)
	}
	result.Value = values
	result.Error = rows.Err()
	return result
}
