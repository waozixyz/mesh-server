package main

import "database/sql"

type Database = sql.DB

type SQLTransaction = sql.Tx

type TransactionOptions = sql.TxOptions

type Row = sql.Row

type Rows = sql.Rows

type Result = sql.Result

type NullString = sql.NullString

type AffectedRowsResult struct {
	Value int64
	Error Error
}

type QueryResult struct {
	Value *Rows
	Error Error
}

type ColumnsResult struct {
	Value []string
	Error Error
}

type stdSqlGoExecResult struct {
	Value Result
	Error Error
}

type stdSqlGoTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

func sqlNullStringValidRaw(Value NullString) bool {
	return Value.Valid
}

func sqlNullStringValueRaw(Value NullString) string {
	return Value.String
}

func sqlNoRowsRaw() Error {
	return sql.ErrNoRows
}

func sqlRowsAffectedRaw(Result Result) AffectedRowsResult {
	var result AffectedRowsResult
	result.Value, result.Error = Result.RowsAffected()
	return result
}

func sqlQueryRaw(Database *Database, Context Context, Query string, Arguments []any) QueryResult {
	var result QueryResult
	result.Value, result.Error = Database.QueryContext(Context, Query, Arguments...)
	return result
}

func sqlQueryRowRaw(Database *Database, Context Context, Query string, Arguments []any) *Row {
	return Database.QueryRowContext(Context, Query, Arguments...)
}

func sqlColumnsRaw(Rows *Rows) ColumnsResult {
	var result ColumnsResult
	result.Value, result.Error = Rows.Columns()
	return result
}

func sqlScanRowsRaw(Rows *Rows, Destinations []any) Error {
	return Rows.Scan(Destinations...)
}

func sqlScanRowRaw(Row *Row, Destinations []any) Error {
	return Row.Scan(Destinations...)
}

func sqlBeginRaw(Database *Database, Context Context, Options *TransactionOptions) stdSqlGoTransactionResult {
	var result stdSqlGoTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

func sqlExecRaw(Database *Database, Context Context, Query string, Arguments []any) stdSqlGoExecResult {
	var result stdSqlGoExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query, Arguments...)
	return result
}

func sqlExecTxRaw(Transaction *SQLTransaction, Context Context, Query string, Arguments []any) stdSqlGoExecResult {
	var result stdSqlGoExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Arguments...)
	return result
}

func sqlQueryTxRaw(Transaction *SQLTransaction, Context Context, Query string, Arguments []any) QueryResult {
	var result QueryResult
	result.Value, result.Error = Transaction.QueryContext(Context, Query, Arguments...)
	return result
}

func sqlQueryRowTxRaw(Transaction *SQLTransaction, Context Context, Query string, Arguments []any) *Row {
	return Transaction.QueryRowContext(Context, Query, Arguments...)
}

func sqlBegin(database *Database, context Context, options *TransactionOptions) stdSqlGoTransactionResult {
	return sqlBeginRaw(database, context, options)
}

func sqlExec(database *Database, context Context, query string, arguments []any) stdSqlGoExecResult {
	return sqlExecRaw(database, context, query, arguments)
}

func sqlExecTx(transaction *SQLTransaction, context Context, query string, arguments []any) stdSqlGoExecResult {
	return sqlExecTxRaw(transaction, context, query, arguments)
}

func sqlQueryTx(transaction *SQLTransaction, context Context, query string, arguments []any) QueryResult {
	return sqlQueryTxRaw(transaction, context, query, arguments)
}

func sqlQueryRowTx(transaction *SQLTransaction, context Context, query string, arguments []any) *Row {
	return sqlQueryRowTxRaw(transaction, context, query, arguments)
}

func sqlQuery(database *Database, context Context, query string, arguments []any) QueryResult {
	return sqlQueryRaw(database, context, query, arguments)
}

func sqlQueryRow(database *Database, context Context, query string, arguments []any) *Row {
	return sqlQueryRowRaw(database, context, query, arguments)
}

func sqlColumns(rows *Rows) ColumnsResult {
	return sqlColumnsRaw(rows)
}

func sqlScanRows(rows *Rows, destinations []any) Error {
	return sqlScanRowsRaw(rows, destinations)
}

func sqlScanRow(row *Row, destinations []any) Error {
	return sqlScanRowRaw(row, destinations)
}

func sqlNext(rows *Rows) bool {
	return rows.Next()
}

func sqlRowsError(rows *Rows) Error {
	return rows.Err()
}

func sqlCloseRows(rows *Rows) Error {
	return rows.Close()
}

func sqlCommit(transaction *SQLTransaction) Error {
	return transaction.Commit()
}

func sqlRollback(transaction *SQLTransaction) Error {
	return transaction.Rollback()
}

func sqlNullStringValid(value NullString) bool {
	return sqlNullStringValidRaw(value)
}

func sqlNullStringValue(value NullString) string {
	return sqlNullStringValueRaw(value)
}

func sqlNoRows() Error {
	return sqlNoRowsRaw()
}

func sqlRowsAffected(result Result) AffectedRowsResult {
	return sqlRowsAffectedRaw(result)
}
