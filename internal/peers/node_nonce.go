package peers

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"mesh/internal/dbutil"
)

type nodeNonceTransactionResult struct {
	Value *sql.Tx
	Error error
}

type nodeNonceExecResult struct {
	Value sql.Result
	Error error
}

func nodeNonceBegin(database *sql.DB, ctx context.Context, options *sql.TxOptions) nodeNonceTransactionResult {
	var result nodeNonceTransactionResult
	result.Value, result.Error = database.BeginTx(ctx, options)
	return result
}

func nodeNonceDeleteExpired(transaction *sql.Tx, ctx context.Context, query string, now int64) nodeNonceExecResult {
	var result nodeNonceExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, now)
	return result
}

func nodeNonceInsert(transaction *sql.Tx, ctx context.Context, query string, nodeID string, nonce string, expiresAt int64) nodeNonceExecResult {
	var result nodeNonceExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, nodeID, nonce, expiresAt)
	return result
}

func NodeNonceConsume(database *sql.DB, ctx context.Context, nodeID string, nonce string, expiresAt int64) error {
	begun := nodeNonceBegin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	deleted := nodeNonceDeleteExpired(transaction, ctx, "DELETE FROM node_request_nonces WHERE expires_at<?1", int64(time.Now().Unix()))
	if deleted.Error != nil {
		return deleted.Error
	}
	if expiresAt < time.Now().Unix() {
		return errors.New("expired node authentication")
	}
	inserted := nodeNonceInsert(transaction, ctx, `INSERT INTO node_request_nonces(node_id,nonce,expires_at) VALUES(?1,?2,?3)
ON CONFLICT(node_id,nonce) DO NOTHING
`, nodeID, nonce, int64(expiresAt))
	if inserted.Error != nil {
		return errors.New("node request replayed")
	}
	changed := dbutil.RowsAffected(inserted.Value)
	if changed.Error != nil {
		return changed.Error
	}
	if changed.Value != 1 {
		return errors.New("node request replayed")
	}
	return transaction.Commit()
}
