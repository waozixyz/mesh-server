package main

import (
	"fmt"
	"log/slog"
)

type storeTimestampsTransactionResult struct {
	Value *SQLTransaction
	Error Error
}

type storeTimestampsRowsResult struct {
	Value *Rows
	Error Error
}

type storeTimestampsExecResult struct {
	Value Result
	Error Error
}

type ColumnResult struct {
	Count int
	Error Error
}

type PendingRewrite struct {
	Rowid int64
	Value string
}

func storeTimestampsBegin(Database *Database, Context Context, Options *TransactionOptions) storeTimestampsTransactionResult {
	var result storeTimestampsTransactionResult
	result.Value, result.Error = Database.BeginTx(Context, Options)
	return result
}

func storeTimestampsQueryRows(Transaction *SQLTransaction, Context Context, Query string) storeTimestampsRowsResult {
	var result storeTimestampsRowsResult
	result.Value, result.Error = Transaction.QueryContext(Context, Query)
	return result
}

func storeTimestampsExecText(Transaction *SQLTransaction, Context Context, Query string) storeTimestampsExecResult {
	var result storeTimestampsExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query)
	return result
}

func storeTimestampsExecRewrite(Transaction *SQLTransaction, Context Context, Query string, Rowid int64, Value string) storeTimestampsExecResult {
	var result storeTimestampsExecResult
	result.Value, result.Error = Transaction.ExecContext(Context, Query, Rowid, Value)
	return result
}

func storeTimestampsCanonicalizeColumn(context Context, transaction *SQLTransaction, table string, column string) ColumnResult {
	query := fmt.Sprintf("SELECT rowid, %s FROM %s", column, table)
	queried := storeTimestampsQueryRows(transaction, context, query)
	var result ColumnResult
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	pending := make([]PendingRewrite, 0)
	for sqlNext(rows) {
		var rowid int64 = 0
		var value NullString
		err := rows.Scan(&rowid, &value)
		if err != nil {
			sqlCloseRows(rows)
			result.Error = err
			return result
		}
		text := sqlNullStringValue(value)
		if !sqlNullStringValid(value) || text == "" {
			continue
		}
		parsed := timestampParseTimestamp(text)
		if !parsed.Valid {
			continue
		}
		canonical := timestampCanonicalTimestamp(parsed.Value)
		if canonical != text {
			var rewrite PendingRewrite
			rewrite.Rowid = rowid
			rewrite.Value = canonical
			pending = append(pending, rewrite)
		}
	}
	err := sqlRowsError(rows)
	if err != nil {
		sqlCloseRows(rows)
		result.Error = err
		return result
	}
	sqlCloseRows(rows)
	for _, item := range pending {
		query := fmt.Sprintf("UPDATE %s SET %s=?2 WHERE rowid=?1", table, column)
		updated := storeTimestampsExecRewrite(transaction, context, query, int64(item.Rowid), item.Value)
		if updated.Error != nil {
			result.Error = updated.Error
			return result
		}
	}
	result.Count = len(pending)
	return result
}

func storeTimestampsCanonicalize(database *Database, context Context) Error {
	var version = 0
	row := database.QueryRowContext(context, "PRAGMA user_version")
	err := row.Scan(&version)
	if err != nil {
		return err
	}
	if version >= 1 {
		return nil
	}
	begun := storeTimestampsBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	var rewritten = 0
	{
		loop_view_16 := timestampColumns[:14:14]
		loop_count_16 := int64(len(loop_view_16))
		var loop_cursor_16 int64 = 0
		for loop_cursor_16 < loop_count_16 {
			loop_index_16 := loop_cursor_16
			target := loop_view_16[loop_index_16]
			result := storeTimestampsCanonicalizeColumn(context, transaction, target.Table, target.Column)
			if result.Error != nil {
				return fmt.Errorf("canonicalize %s.%s: %w", target.Table, target.Column, result.Error)
			}
			rewritten += result.Count
			loop_cursor_16++
		}
	}
	updated := storeTimestampsExecText(transaction, context, "PRAGMA user_version=1")
	if updated.Error != nil {
		return updated.Error
	}
	err = sqlCommit(transaction)
	if err != nil {
		return err
	}
	if rewritten > 0 {
		slog.Info("canonicalized stored timestamps", "values_rewritten", int(rewritten))
	}
	return nil
}
