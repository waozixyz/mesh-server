package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
)

type NodeUsageResult struct {
	Value protocol.NodeUsage
	Error error
}

type NodeStorageResult struct {
	Value protocol.NodeStorageUsage
	Error error
}

type AppStorageResult struct {
	Value []protocol.AppStorageUsage
	Error error
}

type StorageBytesResult struct {
	Value int64
	Error error
}

type FileStatResult struct {
	Value os.FileInfo
	Error error
}

type UsageQuery struct {
	Target    *int
	Query     string
	Arguments []any
}

func storeStatsStat(path string) FileStatResult {
	var result FileStatResult
	result.Value, result.Error = os.Stat(path)
	return result
}

func storeStatsOperatorLessOverload1(left protocol.AppStorageUsage, right protocol.AppStorageUsage) bool {
	if left.LogicalBytes != right.LogicalBytes {
		return left.LogicalBytes > right.LogicalBytes
	}
	return strings.Compare(left.AppID, right.AppID) < 0
}

func storeStatsOperatorLessOverload2(left protocol.CollectionStorageUsage, right protocol.CollectionStorageUsage) bool {
	return strings.Compare(left.Collection, right.Collection) < 0
}

func storeStatsWithSuffix(path string, suffix string) string {
	parts := []string{path, suffix}
	return strings.Join(parts, "")
}

func storeStatsEmptyApp(id string, displayName string) protocol.AppStorageUsage {
	var app protocol.AppStorageUsage
	app.AppID = id
	app.DisplayName = displayName
	app.Collections = make([]protocol.CollectionStorageUsage, 0)
	return app
}

func storeStatsFloorGB(bytes int64) int64 {
	if bytes <= 0 {
		return 0
	}
	return bytes / 1073741824
}

func storeStatsUsedText(gb int64) string {
	if gb <= 0 {
		return "under 1 GB"
	}
	return fmt.Sprintf("%d GB", int64(gb))
}

func storeStatsFileSizeOrZero(path string) int64 {
	info := storeStatsStat(path)
	if info.Error != nil {
		return 0
	}
	return info.Value.Size()
}

func storeStatsFileSetSize(path string) StorageBytesResult {
	var result StorageBytesResult
	paths := [3]string{path, storeStatsWithSuffix(path, "-wal"), storeStatsWithSuffix(path, "-shm")}
	var total int64 = 0
	for _, name := range paths {
		info := storeStatsStat(name)
		if info.Error == nil {
			total = total + info.Value.Size()
		} else {
			if !errors.Is(info.Error, os.ErrNotExist) {
				result.Error = info.Error
				return result
			}
		}
	}
	result.Value = total
	return result
}

func storeStatsAvailableBytes(path string) StorageBytesResult {
	var result StorageBytesResult
	directory := filepath.Dir(path)
	if directory == "" {
		directory = "."
	}
	var stats syscall.Statfs_t
	result.Error = syscall.Statfs(directory, &stats)
	if result.Error == nil {
		result.Value = int64(stats.Bavail) * stats.Bsize
	}
	return result
}

func storeStatsPublic(database *sql.DB, ctx context.Context, path string) PublicStatsResult {
	var result PublicStatsResult
	var stats PublicStats
	// SQLite parses both CURRENT_TIMESTAMP and the RFC 3339 timestamps from sync.
	row := database.QueryRowContext(ctx, `
SELECT COUNT(*),
       COUNT(*) FILTER (WHERE seen BETWEEN unixepoch('now', '-24 hours') AND unixepoch('now')),
       COUNT(*) FILTER (WHERE seen BETWEEN unixepoch('now', '-7 days') AND unixepoch('now')),
       COUNT(*) FILTER (WHERE seen BETWEEN unixepoch('now', '-30 days') AND unixepoch('now'))
FROM (SELECT unixepoch(last_seen_at) AS seen FROM server_users)`)
	result.Error = row.Scan(&stats.UserCount, &stats.Active24h, &stats.Active7d, &stats.Active30d)
	if result.Error != nil {
		return result
	}
	used := storeStatsFileSetSize(path)
	result.Error = used.Error
	if result.Error != nil {
		return result
	}
	stats.StorageUsedBytes = used.Value
	stats.StorageUsedGB = storeStatsFloorGB(used.Value)
	stats.StorageUsedText = storeStatsUsedText(stats.StorageUsedGB)
	available := storeStatsAvailableBytes(path)
	result.Error = available.Error
	if result.Error != nil {
		return result
	}
	stats.AvailableBytes = available.Value - 1073741824
	if stats.AvailableBytes < 0 {
		stats.AvailableBytes = 0
	}
	stats.AvailableGB = storeStatsFloorGB(stats.AvailableBytes)
	result.Value = stats
	return result
}

func storeStatsUsage(database *sql.DB, ctx context.Context, now time.Time) NodeUsageResult {
	var result NodeUsageResult
	cutoff := now.UTC().Add(time.Duration(-2592000000000000)).Format("2006-01-02 15:04:05")
	var usage protocol.NodeUsage
	usage.RecentActivityWindowDays = 30
	arguments := [1]any{cutoff}
	var queries [4]UsageQuery
	queries[0] = UsageQuery{Target: &usage.RegisteredUsers, Query: "SELECT COUNT(*) FROM server_users", Arguments: nil}
	queries[1] = UsageQuery{Target: &usage.ActiveUsers30d, Query: "SELECT COUNT(*) FROM server_users WHERE last_seen_at>=?1", Arguments: arguments[:1:1]}
	queries[2] = UsageQuery{Target: &usage.RegisteredClients, Query: "SELECT COUNT(*) FROM server_clients", Arguments: nil}
	queries[3] = UsageQuery{Target: &usage.ActiveClients30d, Query: "SELECT COUNT(*) FROM server_clients WHERE last_seen_at>=?1", Arguments: arguments[:1:1]}
	for _, item := range queries {
		row := database.QueryRowContext(ctx, item.Query, item.Arguments...)
		destinations := []any{item.Target}
		result.Error = row.Scan(destinations...)
		if result.Error != nil {
			return result
		}
	}
	result.Value = usage
	return result
}

func storeStatsApps(database *sql.DB, ctx context.Context) AppStorageResult {
	var result AppStorageResult
	loaded := collectionScopeLoad(database, ctx)
	result.Error = loaded.Error
	if result.Error != nil {
		return result
	}
	matchers := loaded.Value
	usageSQL := `
SELECT collection,
       COUNT(*),
       COALESCE(SUM(LENGTH(collection)+LENGTH(id)+LENGTH(key_id)+LENGTH(nonce)+LENGTH(ciphertext)+LENGTH(content_hash)+LENGTH(parent_id)),0)
FROM server_encrypted_records
GROUP BY collection
ORDER BY collection`
	queried := dbutil.Query(database, ctx, usageSQL, nil)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	appsByID := make(map[string]protocol.AppStorageUsage)
	for _, matcher := range matchers {
		if _, found := appsByID[matcher.AppID]; !found {
			appsByID[matcher.AppID] = storeStatsEmptyApp(matcher.AppID, matcher.DisplayName)
		}
	}
	for rows.Next() {
		collection := ""
		var count = 0
		var bytes int64 = 0
		destinations := []any{&collection, &count, &bytes}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		matcher := collectionScopeBest(collection, matchers)
		appID := "unregistered"
		displayName := "Unregistered collections"
		prefix := ""
		if matcher != nil {
			appID = matcher.AppID
			displayName = matcher.DisplayName
			prefix = matcher.Prefix
		}
		if _, found := appsByID[appID]; !found {
			appsByID[appID] = storeStatsEmptyApp(appID, displayName)
		}
		app := appsByID[appID]
		app.LogicalBytes += bytes
		app.RecordBytes += bytes
		app.RecordCount += count
		var item protocol.CollectionStorageUsage
		item.CollectionPrefix = prefix
		item.Collection = collection
		item.LogicalBytes = bytes
		item.RecordBytes = bytes
		item.RecordCount = count
		app.Collections = append(app.Collections, item)
		appsByID[appID] = app
	}
	result.Error = rows.Err()
	if result.Error != nil {
		return result
	}
	apps := make([]protocol.AppStorageUsage, 0, int(int64(len(appsByID))))
	keys := make([]string, 0, len(appsByID))
	for key := range appsByID {
		keys = append(keys, key)
	}
	for _, key := range keys {
		app := appsByID[key]
		storeStatsStdSortSortForCollectionStorageUsage(app.Collections)
		apps = append(apps, app)
	}
	storeStatsStdSortSortForAppStorageUsage(apps)
	result.Value = apps
	return result
}

func storeStatsStorage(database *sql.DB, ctx context.Context, path string) NodeStorageResult {
	var result NodeStorageResult
	var usage protocol.NodeStorageUsage
	if path != "" && path != ":memory:" {
		usage.DatabaseFileBytes = storeStatsFileSizeOrZero(path)
		usage.DatabaseWALBytes = storeStatsFileSizeOrZero(storeStatsWithSuffix(path, "-wal"))
		usage.DatabaseSHMBytes = storeStatsFileSizeOrZero(storeStatsWithSuffix(path, "-shm"))
		usage.DatabaseTotalBytes = (usage.DatabaseFileBytes + usage.DatabaseWALBytes) + usage.DatabaseSHMBytes
	}
	destinations := [1]any{&usage.SQLitePageBytes}
	row := database.QueryRowContext(ctx, "SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()")
	result.Error = row.Scan(destinations[:1:1]...)
	if result.Error != nil {
		return result
	}
	apps := storeStatsApps(database, ctx)
	result.Error = apps.Error
	if result.Error != nil {
		return result
	}
	usage.Apps = apps.Value
	for _, app := range apps.Value {
		usage.EncryptedRecordBytes += app.RecordBytes
		usage.LogicalBytes += app.LogicalBytes
		if app.AppID == "unregistered" {
			usage.UnassignedBytes += app.LogicalBytes
		}
	}
	var payloadCount = 0
	payloadDestinations := [2]any{&payloadCount, &usage.EncryptedPayloadBytes}
	payloadSQL := `
SELECT COUNT(*), COALESCE(SUM(LENGTH(client_id)+LENGTH(payload_json)),0)
FROM server_encrypted_payloads`
	payloadRow := database.QueryRowContext(ctx, payloadSQL)
	result.Error = payloadRow.Scan(payloadDestinations[:2:2]...)
	if result.Error != nil {
		return result
	}
	usage.UnassignedEncryptedPayloads.LogicalBytes = usage.EncryptedPayloadBytes
	usage.UnassignedEncryptedPayloads.Count = payloadCount
	usage.UnassignedBytes += usage.EncryptedPayloadBytes
	usage.LogicalBytes += usage.EncryptedPayloadBytes
	result.Value = usage
	return result
}

func storeStatsStdSortSortForAppStorageUsage(values []protocol.AppStorageUsage) {
	sort.Slice(values, func(i, j int) bool {
		return storeStatsOperatorLessOverload1(values[i], values[j])
	})
}

func storeStatsStdSortSortForCollectionStorageUsage(values []protocol.CollectionStorageUsage) {
	sort.Slice(values, func(i, j int) bool {
		return storeStatsOperatorLessOverload2(values[i], values[j])
	})
}
