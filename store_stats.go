package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"syscall"
)

type NodeUsageResult struct {
	Value NodeUsage
	Error Error
}

type NodeStorageResult struct {
	Value NodeStorageUsage
	Error Error
}

type AppStorageResult struct {
	Value []AppStorageUsage
	Error Error
}

type StorageBytesResult struct {
	Value int64
	Error Error
}

type FilesystemStats = syscall.Statfs_t

type FileStatResult struct {
	Value OsFileInfo
	Error Error
}

type UsageQuery struct {
	Target    *int
	Query     string
	Arguments []any
}

func storeStatsStat(Path string) FileStatResult {
	var result FileStatResult
	result.Value, result.Error = os.Stat(Path)
	return result
}

func storeStatsAvailableBlocks(Stats *FilesystemStats) uint64 {
	return Stats.Bavail
}

func storeStatsBlockSize(Stats *FilesystemStats) int64 {
	return Stats.Bsize
}

func storeStatsOperatorLessOverload1(left AppStorageUsage, right AppStorageUsage) bool {
	if left.LogicalBytes != right.LogicalBytes {
		return left.LogicalBytes > right.LogicalBytes
	}
	return strings.Compare(left.AppID, right.AppID) < 0
}

func storeStatsOperatorLessOverload2(left CollectionStorageUsage, right CollectionStorageUsage) bool {
	return strings.Compare(left.Collection, right.Collection) < 0
}

func storeStatsWithSuffix(path string, suffix string) string {
	parts := []string{path, suffix}
	return strings.Join(parts, "")
}

func storeStatsEmptyApp(id string, displayName string) AppStorageUsage {
	var app AppStorageUsage
	app.AppID = id
	app.DisplayName = displayName
	app.Collections = make([]CollectionStorageUsage, 0)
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
			if !errorsIs(info.Error, fileNotExist()) {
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
	directory := fileDir(path)
	if directory == "" {
		directory = "."
	}
	var stats FilesystemStats
	result.Error = syscall.Statfs(directory, &stats)
	if result.Error == nil {
		result.Value = int64(storeStatsAvailableBlocks(&stats)) * storeStatsBlockSize(&stats)
	}
	return result
}

func storeStatsPublic(database *Database, context Context, path string) PublicStatsResult {
	var result PublicStatsResult
	var stats PublicStats
	destinations := [1]any{&stats.UserCount}
	row := sqlQueryRow(database, context, "SELECT COUNT(*) FROM server_users", nil)
	result.Error = sqlScanRow(row, destinations[:1:1])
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

func storeStatsUsage(database *Database, context Context, now Time) NodeUsageResult {
	var result NodeUsageResult
	cutoff := timeFormat(timeAdd(timeUTC(now), Duration(-2592000000000000)), "2006-01-02 15:04:05")
	var usage NodeUsage
	usage.RecentActivityWindowDays = 30
	arguments := [1]any{cutoff}
	var value_2 [4]UsageQuery
	value_2[0] = UsageQuery{Target: &usage.RegisteredUsers, Query: "SELECT COUNT(*) FROM server_users", Arguments: nil}
	value_2[1] = UsageQuery{Target: &usage.ActiveUsers30d, Query: "SELECT COUNT(*) FROM server_users WHERE last_seen_at>=?1", Arguments: arguments[:1:1]}
	value_2[2] = UsageQuery{Target: &usage.RegisteredClients, Query: "SELECT COUNT(*) FROM server_clients", Arguments: nil}
	value_2[3] = UsageQuery{Target: &usage.ActiveClients30d, Query: "SELECT COUNT(*) FROM server_clients WHERE last_seen_at>=?1", Arguments: arguments[:1:1]}
	queries := value_2
	for _, item := range queries {
		row := sqlQueryRow(database, context, item.Query, item.Arguments)
		destinations := []any{item.Target}
		result.Error = sqlScanRow(row, destinations)
		if result.Error != nil {
			return result
		}
	}
	result.Value = usage
	return result
}

func storeStatsApps(database *Database, context Context) AppStorageResult {
	var result AppStorageResult
	loaded := collectionScopeLoad(database, context)
	result.Error = loaded.Error
	if result.Error != nil {
		return result
	}
	matchers := loaded.Value
	value_1 := `
SELECT collection,
       COUNT(*),
       COALESCE(SUM(LENGTH(collection)+LENGTH(id)+LENGTH(key_id)+LENGTH(nonce)+LENGTH(ciphertext)+LENGTH(content_hash)+LENGTH(parent_id)),0)
FROM server_encrypted_records
GROUP BY collection
ORDER BY collection`
	queried := sqlQuery(database, context, value_1, nil)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	appsByID := make(map[string]AppStorageUsage)
	for _, matcher := range matchers {
		if _, found := appsByID[matcher.AppID]; !found {
			appsByID[matcher.AppID] = storeStatsEmptyApp(matcher.AppID, matcher.DisplayName)
		}
	}
	for sqlNext(rows) {
		collection := ""
		var count = 0
		var bytes int64 = 0
		destinations := []any{&collection, &count, &bytes}
		result.Error = sqlScanRows(rows, destinations)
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
		var item CollectionStorageUsage
		item.CollectionPrefix = prefix
		item.Collection = collection
		item.LogicalBytes = bytes
		item.RecordBytes = bytes
		item.RecordCount = count
		app.Collections = append(app.Collections, item)
		appsByID[appID] = app
	}
	result.Error = sqlRowsError(rows)
	if result.Error != nil {
		return result
	}
	value_38 := int64(len(appsByID))
	apps := make([]AppStorageUsage, 0, int(value_38))
	var value_39 = appsByID
	var value_40 = make([]string, 0, len(value_39))
	for value_41 := range value_39 {
		value_40 = append(value_40, value_41)
	}
	keys := value_40
	for _, key := range keys {
		app := appsByID[key]
		storeStatsStdSortSortForCollectionStorageUsage(app.Collections)
		apps = append(apps, app)
	}
	storeStatsStdSortSortForAppStorageUsage(apps)
	result.Value = apps
	return result
}

func storeStatsStorage(database *Database, context Context, path string) NodeStorageResult {
	var result NodeStorageResult
	var usage NodeStorageUsage
	if path != "" && path != ":memory:" {
		usage.DatabaseFileBytes = storeStatsFileSizeOrZero(path)
		usage.DatabaseWALBytes = storeStatsFileSizeOrZero(storeStatsWithSuffix(path, "-wal"))
		usage.DatabaseSHMBytes = storeStatsFileSizeOrZero(storeStatsWithSuffix(path, "-shm"))
		usage.DatabaseTotalBytes = (usage.DatabaseFileBytes + usage.DatabaseWALBytes) + usage.DatabaseSHMBytes
	}
	destinations := [1]any{&usage.SQLitePageBytes}
	row := sqlQueryRow(database, context, "SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()", nil)
	result.Error = sqlScanRow(row, destinations[:1:1])
	if result.Error != nil {
		return result
	}
	apps := storeStatsApps(database, context)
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
	value_17 := `
SELECT COUNT(*), COALESCE(SUM(LENGTH(client_id)+LENGTH(payload_json)),0)
FROM server_encrypted_payloads`
	payloadRow := sqlQueryRow(database, context, value_17, nil)
	result.Error = sqlScanRow(payloadRow, payloadDestinations[:2:2])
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

func storeStatsStdSortSortForAppStorageUsage(values []AppStorageUsage) {
	sort.Slice(values, func(i, j int) bool {
		return storeStatsOperatorLessOverload1(values[i], values[j])
	})
}

func storeStatsStdSortSortForCollectionStorageUsage(values []CollectionStorageUsage) {
	sort.Slice(values, func(i, j int) bool {
		return storeStatsOperatorLessOverload2(values[i], values[j])
	})
}
