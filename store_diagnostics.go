package main

import (
	"fmt"
)

type TableCountsResult struct {
	Value map[string]int
	Error Error
}

type DiagnosticReportResult struct {
	Value SyncDiagnosticReport
	Error Error
}

func storeDiagnosticsHealth(database *Database, context Context) Error {
	err := database.PingContext(context)
	if err != nil {
		return err
	}
	status := ""
	statusDestinations := [1]any{&status}
	row := sqlQueryRow(database, context, "PRAGMA quick_check", nil)
	err = sqlScanRow(row, statusDestinations[:1:1])
	if err != nil {
		return err
	}
	if status != "ok" {
		return fmt.Errorf("sqlite quick_check: %s", status)
	}
	var exists = 0
	destinations := [1]any{&exists}
	value_3 := "\nSELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='server_users')"
	tableRow := sqlQueryRow(database, context, value_3, nil)
	err = sqlScanRow(tableRow, destinations[:1:1])
	if err != nil {
		return err
	}
	if exists == 0 {
		return errorsNew("schema not migrated")
	}
	return nil
}

func storeDiagnosticsTableCounts(database *Database, context Context, userID string) TableCountsResult {
	var result TableCountsResult
	counts := make(map[string]int)
	arguments := [1]any{userID}
	{
		loop_view_4 := CountTables[:11:11]
		loop_count_4 := int64(len(loop_view_4))
		var loop_cursor_4 int64 = 0
		for loop_cursor_4 < loop_count_4 {
			loop_index_4 := loop_cursor_4
			table := loop_view_4[loop_index_4]
			bytes := storageQueriesCountQuery(table, "WHERE user_id_hash=?1")
			value_3 := string(bytes.Data[:bytes.Count])
			query := value_3
			if query == "" {
				result.Error = errorsNew("cannot build diagnostics count query")
				return result
			}
			var count = 0
			destinations := [1]any{&count}
			row := sqlQueryRow(database, context, query, arguments[:1:1])
			result.Error = sqlScanRow(row, destinations[:1:1])
			if result.Error != nil {
				return result
			}
			counts[table] = count
			loop_cursor_4++
		}
	}
	result.Value = counts
	return result
}

func storeDiagnosticsReport(database *Database, context Context, userID string) DiagnosticReportResult {
	var result DiagnosticReportResult
	version := accountStateCurrentVersion(database, context, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	hash := stateHashState(database, context, userID)
	result.Error = hash.Error
	if result.Error != nil {
		return result
	}
	compaction := syncClientsCompacted(database, context, userID, version.Value)
	result.Error = compaction.Error
	if result.Error != nil {
		return result
	}
	counts := storeDiagnosticsTableCounts(database, context, userID)
	result.Error = counts.Error
	if result.Error != nil {
		return result
	}
	legacy := syncClientsLegacy(database, context, userID, 3)
	result.Error = legacy.Error
	if result.Error != nil {
		return result
	}
	recentAudit := syncAuditRecent(database, context, userID, 10)
	result.Error = recentAudit.Error
	if result.Error != nil {
		return result
	}
	recentPayloads := encryptedPayloadsRecent(database, context, userID, 5)
	result.Error = recentPayloads.Error
	if result.Error != nil {
		return result
	}
	payloadBytes := encryptedPayloadsBytes(database, context, userID)
	result.Error = payloadBytes.Error
	if result.Error != nil {
		return result
	}
	var report SyncDiagnosticReport
	report.Status = "ok"
	report.UserIDHash = userID
	report.ServerVersion = version.Value
	report.StateHash = hash.Value
	report.CompactedThroughVersion = compaction.Through
	report.TableCounts = counts.Value
	report.EncryptedPayloadBytes = payloadBytes.Value
	report.LegacyClients = legacy.Value
	report.ActiveWebSocketSupported = true
	report.RecentSyncAudit = recentAudit.Value
	report.RecentEncryptedPayloads = recentPayloads.Value
	result.Value = report
	return result
}
