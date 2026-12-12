// Package dbutil provides shared SQL operations and cleanup for database
// connections, rows and transactions.
package dbutil

import (
	"context"
	"database/sql"
)

type AffectedRowsResult struct {
	Value int64
	Error error
}

type QueryResult struct {
	Value *sql.Rows
	Error error
}

type ColumnsResult struct {
	Value []string
	Error error
}

type ExecResult struct {
	Value sql.Result
	Error error
}

type TransactionResult struct {
	Value *sql.Tx
	Error error
}

func Begin(database *sql.DB, ctx context.Context, options *sql.TxOptions) TransactionResult {
	var result TransactionResult
	result.Value, result.Error = database.BeginTx(ctx, options)
	return result
}

func Exec(database *sql.DB, ctx context.Context, query string, arguments []any) ExecResult {
	var result ExecResult
	result.Value, result.Error = database.ExecContext(ctx, query, arguments...)
	return result
}

func ExecTx(transaction *sql.Tx, ctx context.Context, query string, arguments []any) ExecResult {
	var result ExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, arguments...)
	return result
}

func QueryTx(transaction *sql.Tx, ctx context.Context, query string, arguments []any) QueryResult {
	var result QueryResult
	result.Value, result.Error = transaction.QueryContext(ctx, query, arguments...)
	return result
}

func Query(database *sql.DB, ctx context.Context, query string, arguments []any) QueryResult {
	var result QueryResult
	result.Value, result.Error = database.QueryContext(ctx, query, arguments...)
	return result
}

func Columns(rows *sql.Rows) ColumnsResult {
	var result ColumnsResult
	result.Value, result.Error = rows.Columns()
	return result
}

func RowsAffected(result sql.Result) AffectedRowsResult {
	var affected AffectedRowsResult
	affected.Value, affected.Error = result.RowsAffected()
	return affected
}
