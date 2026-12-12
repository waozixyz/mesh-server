package server

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"mesh/internal/dbutil"
)

var errLumiSchemaUnavailable = errors.New("Lumi schema unavailable") //nolint:staticcheck // ST1005: Lumi is a proper name in this message.

type TableResult struct {
	Exists bool
	Error  error
}

const ChatUsageDays = 30
const Interval = 3600000000000

func retentionStopped(value context.Context) bool {
	return value.Err() != nil
}

func retentionLumiTables(database *sql.DB, ctx context.Context) TableResult {
	var result TableResult
	var exists int64 = 0
	destinations := [1]any{&exists}
	row := database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='server_lumi_updates')")
	result.Error = row.Scan(destinations[:1:1]...)
	result.Exists = exists != 0
	return result
}

func retentionPrune(database *sql.DB, ctx context.Context, now time.Time) error {
	tables := retentionLumiTables(database, ctx)
	if tables.Error != nil {
		return tables.Error
	}
	if tables.Exists && !lumiTelegramEnsureSchema(database, ctx) {
		return errLumiSchemaUnavailable
	}
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	oldest := now.Add(time.Duration((-2592000000000000)))
	kept := []any{oldest.UTC().Format("2006-01-02")}
	usage := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_chat_usage WHERE day<?1", kept)
	if usage.Error != nil {
		return usage.Error
	}
	orphaned := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_chat_usage WHERE account_id NOT IN ('node','lumi-group') AND NOT EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=server_chat_usage.account_id)", nil)
	if orphaned.Error != nil {
		return orphaned.Error
	}
	if tables.Exists {
		err := lumiTelegramPrune(transaction, ctx, now.Unix())
		if err != nil {
			return err
		}
	}
	return transaction.Commit()
}

func retentionPruneFiles(database *sql.DB, ctx context.Context, dbPath string, now time.Time, trashDays int) error {
	err := accountHoldPurge(database, ctx, dbPath, now)
	if err != nil {
		return err
	}
	return accountStoragePurgeTrashedBlobs(database, ctx, dbPath, now.Unix(), trashDays)
}

func retentionRun(database *sql.DB, ctx context.Context, interval time.Duration, dbPath string, trashDays int) {
	if int64(interval) <= 0 {
		interval = time.Hour
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		now := time.Now()
		err := retentionPrune(database, ctx, now)
		if err != nil && !retentionStopped(ctx) {
			slog.Warn("data retention failed", "error", err)
		}
		err = retentionPruneFiles(database, ctx, dbPath, now, trashDays)
		if err != nil && !retentionStopped(ctx) {
			slog.Warn("held data retention failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
