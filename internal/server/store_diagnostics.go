package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"mesh/internal/authn"
	"mesh/internal/queries"
	"mesh/internal/records"
)

type TableCountsResult struct {
	Value map[string]int
	Error error
}

type DiagnosticReportResult struct {
	Value SyncDiagnosticReport
	Error error
}

func storeDiagnosticsHealth(database *sql.DB, ctx context.Context) error {
	err := database.PingContext(ctx)
	if err != nil {
		return err
	}
	status := ""
	statusDestinations := [1]any{&status}
	row := database.QueryRowContext(ctx, "PRAGMA quick_check")
	err = row.Scan(statusDestinations[:1:1]...)
	if err != nil {
		return err
	}
	if status != "ok" {
		return fmt.Errorf("sqlite quick_check: %s", status)
	}
	var exists = 0
	destinations := [1]any{&exists}
	tableRow := database.QueryRowContext(ctx, "\nSELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='server_users')")
	err = tableRow.Scan(destinations[:1:1]...)
	if err != nil {
		return err
	}
	if exists == 0 {
		return errors.New("schema not migrated")
	}
	return nil
}

func storeDiagnosticsTableCounts(database *sql.DB, ctx context.Context, userID string) TableCountsResult {
	var result TableCountsResult
	counts := make(map[string]int)
	arguments := [1]any{userID}
	for _, table := range queries.CountTables[:11:11] {
		bytes := queries.CountQuery(table, "WHERE user_id_hash=?1")
		query := string(bytes.Data[:bytes.Count])
		if query == "" {
			result.Error = errors.New("cannot build diagnostics count query")
			return result
		}
		var count = 0
		destinations := [1]any{&count}
		row := database.QueryRowContext(ctx, query, arguments[:1:1]...)
		result.Error = row.Scan(destinations[:1:1]...)
		if result.Error != nil {
			return result
		}
		counts[table] = count
	}
	result.Value = counts
	return result
}

func storeDiagnosticsReport(database *sql.DB, ctx context.Context, userID string) DiagnosticReportResult {
	var result DiagnosticReportResult
	version := authn.AccountStateCurrentVersion(database, ctx, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	hash := records.StateHashState(database, ctx, userID)
	result.Error = hash.Error
	if result.Error != nil {
		return result
	}
	compaction := syncClientsCompacted(database, ctx, userID, version.Value)
	result.Error = compaction.Error
	if result.Error != nil {
		return result
	}
	counts := storeDiagnosticsTableCounts(database, ctx, userID)
	result.Error = counts.Error
	if result.Error != nil {
		return result
	}
	legacy := syncClientsLegacy(database, ctx, userID, 3)
	result.Error = legacy.Error
	if result.Error != nil {
		return result
	}
	recentAudit := syncAuditRecent(database, ctx, userID, 10)
	result.Error = recentAudit.Error
	if result.Error != nil {
		return result
	}
	recentPayloads := encryptedPayloadsRecent(database, ctx, userID, 5)
	result.Error = recentPayloads.Error
	if result.Error != nil {
		return result
	}
	payloadBytes := encryptedPayloadsBytes(database, ctx, userID)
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
