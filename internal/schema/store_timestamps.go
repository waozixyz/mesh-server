package schema

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"

	"mesh/internal/date"
	"mesh/internal/dbutil"
)

type storeTimestampsTransactionResult struct {
	Value *sql.Tx
	Error error
}

type storeTimestampsRowsResult struct {
	Value *sql.Rows
	Error error
}

type storeTimestampsExecResult struct {
	Value sql.Result
	Error error
}

type ColumnResult struct {
	Count int
	Error error
}

type PendingRewrite struct {
	Rowid int64
	Value string
}

func storeTimestampsBegin(database *sql.DB, ctx context.Context, options *sql.TxOptions) storeTimestampsTransactionResult {
	var result storeTimestampsTransactionResult
	result.Value, result.Error = database.BeginTx(ctx, options)
	return result
}

func storeTimestampsQueryRows(transaction *sql.Tx, ctx context.Context, query string) storeTimestampsRowsResult {
	var result storeTimestampsRowsResult
	result.Value, result.Error = transaction.QueryContext(ctx, query)
	return result
}

func storeTimestampsExecText(transaction *sql.Tx, ctx context.Context, query string) storeTimestampsExecResult {
	var result storeTimestampsExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query)
	return result
}

func storeTimestampsExecRewrite(transaction *sql.Tx, ctx context.Context, query string, rowid int64, value string) storeTimestampsExecResult {
	var result storeTimestampsExecResult
	result.Value, result.Error = transaction.ExecContext(ctx, query, rowid, value)
	return result
}

func storeTimestampsCanonicalizeColumn(ctx context.Context, transaction *sql.Tx, table string, column string) ColumnResult {
	query := fmt.Sprintf("SELECT rowid, %s FROM %s", column, table)
	queried := storeTimestampsQueryRows(transaction, ctx, query)
	var result ColumnResult
	if queried.Error != nil {
		result.Error = queried.Error
		return result
	}
	rows := queried.Value
	pending := make([]PendingRewrite, 0)
	for rows.Next() {
		var rowid int64 = 0
		var value sql.NullString
		err := rows.Scan(&rowid, &value)
		if err != nil {
			_ = rows.Close()
			result.Error = err
			return result
		}
		text := value.String
		if !value.Valid || text == "" {
			continue
		}
		parsed := date.ParseTimestamp(text)
		if !parsed.Valid {
			continue
		}
		canonical := date.CanonicalTimestamp(parsed.Value)
		if canonical != text {
			var rewrite PendingRewrite
			rewrite.Rowid = rowid
			rewrite.Value = canonical
			pending = append(pending, rewrite)
		}
	}
	err := rows.Err()
	if err != nil {
		_ = rows.Close()
		result.Error = err
		return result
	}
	_ = rows.Close()
	for _, item := range pending {
		query := fmt.Sprintf("UPDATE %s SET %s=?2 WHERE rowid=?1", table, column)
		updated := storeTimestampsExecRewrite(transaction, ctx, query, int64(item.Rowid), item.Value)
		if updated.Error != nil {
			result.Error = updated.Error
			return result
		}
	}
	result.Count = len(pending)
	return result
}

func StoreTimestampsCanonicalize(database *sql.DB, ctx context.Context) error {
	var version = 0
	row := database.QueryRowContext(ctx, "PRAGMA user_version")
	err := row.Scan(&version)
	if err != nil {
		return err
	}
	if version >= 1 {
		return nil
	}
	begun := storeTimestampsBegin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	var rewritten = 0
	for _, target := range timestampColumns[:14:14] {
		result := storeTimestampsCanonicalizeColumn(ctx, transaction, target.Table, target.Column)
		if result.Error != nil {
			return fmt.Errorf("canonicalize %s.%s: %w", target.Table, target.Column, result.Error)
		}
		rewritten += result.Count
	}
	updated := storeTimestampsExecText(transaction, ctx, "PRAGMA user_version=1")
	if updated.Error != nil {
		return updated.Error
	}
	err = transaction.Commit()
	if err != nil {
		return err
	}
	if rewritten > 0 {
		slog.Info("canonicalized stored timestamps", "values_rewritten", int(rewritten))
	}
	return nil
}
