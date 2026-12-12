package main

type nodeNonceTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

type nodeNonceExecResult struct {
	Value Result
	Error Error
}

func nodeNonceBegin(Database *Database, Context Context, Options *TransactionOptions) nodeNonceTransactionResult {
	var result nodeNonceTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

func nodeNonceDeleteExpired(Transaction *SQLTransaction, Context Context, Query string, Now int64) nodeNonceExecResult {
	var result nodeNonceExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Now)
	return result
}

func nodeNonceInsert(Transaction *SQLTransaction, Context Context, Query string, NodeID string, Nonce string, ExpiresAt int64) nodeNonceExecResult {
	var result nodeNonceExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, NodeID, Nonce, ExpiresAt)
	return result
}

func nodeNonceConsume(database *Database, context Context, nodeID string, nonce string, expiresAt int64) Error {
	begun := nodeNonceBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	deleted := nodeNonceDeleteExpired(transaction, context, "DELETE FROM node_request_nonces WHERE expires_at<?1", int64(timeUnix(timeNow())))
	if deleted.Error != nil {
		return deleted.Error
	}
	if expiresAt < timeUnix(timeNow()) {
		return errorsNew("expired node authentication")
	}
	inserted := nodeNonceInsert(transaction, context, `INSERT INTO node_request_nonces(node_id,nonce,expires_at) VALUES(?1,?2,?3)
ON CONFLICT(node_id,nonce) DO NOTHING
`, nodeID, nonce, int64(expiresAt))
	if inserted.Error != nil {
		return errorsNew("node request replayed")
	}
	changed := sqlRowsAffected(inserted.Value)
	if changed.Error != nil {
		return changed.Error
	}
	if changed.Value != 1 {
		return errorsNew("node request replayed")
	}
	return sqlCommit(transaction)
}
