package main

import (
	"log/slog"
)

type TableResult struct {
	Exists bool
	Error  Error
}

const ChatUsageDays = 30
const Interval = 3600000000000

func retentionStopped(value Context) bool {
	return value.Err() !=
		nil
}

func retentionLumiTables(database *Database, context Context) TableResult {
	var result TableResult
	var exists int64 = 0
	destinations := [1]any{&exists}
	value_1 := "SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='server_lumi_updates')"
	row := sqlQueryRow(database, context, value_1, nil)
	result.Error = sqlScanRow(row, destinations[:1:1])
	result.Exists = exists != 0
	return result
}

func retentionPrune(database *Database, context Context, now Time) Error {
	tables := retentionLumiTables(database, context)
	if tables.Error != nil {
		return tables.Error
	}
	if tables.Exists && !lumiTelegramEnsureSchema(database, context) {
		return errorsNew("Lumi schema unavailable")
	}
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	oldest := timeAdd(now, Duration((-2592000000000000)))
	kept := []any{timeFormat(timeUTC(oldest), "2006-01-02")}
	usage := sqlExecTx(transaction, context, "DELETE FROM server_chat_usage WHERE day<?1", kept)
	if usage.Error != nil {
		return usage.Error
	}
	value_4 := "DELETE FROM server_chat_usage WHERE account_id NOT IN ('node','lumi-group') AND NOT EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=server_chat_usage.account_id)"
	orphaned := sqlExecTx(transaction, context, value_4, nil)
	if orphaned.Error != nil {
		return orphaned.Error
	}
	if tables.Exists {
		err := lumiTelegramPrune(transaction, context, timeUnix(now))
		if err != nil {
			return err
		}
	}
	return sqlCommit(transaction)
}

func retentionPruneFiles(database *Database, context Context, dbPath string, now Time, trashDays int) Error {
	err := accountHoldPurge(database, context, dbPath, now)
	if err != nil {
		return err
	}
	return accountStoragePurgeTrashedBlobs(database, context, dbPath, timeUnix(now), trashDays)
}

func retentionRun(database *Database, context Context, interval Duration, dbPath string, trashDays int) {
	if int64(interval) <= 0 {
		interval = Duration(3600000000000)
	}
	ticker := timeNewTicker(interval)
	defer ticker.Stop()
	var cases [2]ReflectSelectCase
	cases[0] = selectReceive(contextDone(context))
	cases[1] = selectReceive(timeTickerChannel(ticker))
	for {
		now := timeNow()
		err := retentionPrune(database, context, now)
		if err != nil && !retentionStopped(context) {
			slog.Warn("data retention failed", "error", err)
		}
		err = retentionPruneFiles(database, context, dbPath, now, trashDays)
		if err != nil && !retentionStopped(context) {
			slog.Warn("held data retention failed", "error", err)
		}
		if selectSelect(cases[:2:2]).
			Chosen == 0 {
			return
		}
	}
}
