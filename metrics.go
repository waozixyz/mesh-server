package main

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

type ServerMetrics struct {
	SyncRequests          Uint64
	SyncFailures          Uint64
	SyncFullSnapshots     Uint64
	SyncEncryptedRecords  Uint64
	SyncEncryptedPayloads Uint64
	RateLimitedRequests   Uint64
	WebSocketAccepted     Uint64
	WebSocketRejected     Uint64
	AuthFailures          Uint64
	LegacyClientHints     Uint64
	MoneroStuckInvoices   Uint64
	Mu                    Mutex
	HttpRequests          map[string]uint64
	HttpLatencyMS         map[string]uint64
	AuthFailuresBy        map[string]uint64
	FullSnapshotsBy       map[string]uint64
	WebSocketRejects      map[string]uint64
}

type RuneResult struct {
	Value int32
	Width int
}

func metricsDecodeRune(Value string) RuneResult {
	var result RuneResult
	result.Value, result.Width = utf8.DecodeRuneInString(Value)
	return result
}

func metricsEnsureMaps(metrics *ServerMetrics) {
	if metrics.HttpRequests == nil {
		var value_0 = &metrics.HttpRequests
		if (*value_0) == nil {
			(*value_0) = make(map[string]uint64)
		}
		metrics.HttpLatencyMS = nil
		var value_2 = &metrics.HttpLatencyMS
		if (*value_2) == nil {
			(*value_2) = make(map[string]uint64)
		}
		metrics.AuthFailuresBy = nil
		var value_4 = &metrics.AuthFailuresBy
		if (*value_4) == nil {
			(*value_4) = make(map[string]uint64)
		}
		metrics.FullSnapshotsBy = nil
		var value_6 = &metrics.FullSnapshotsBy
		if (*value_6) == nil {
			(*value_6) = make(map[string]uint64)
		}
		metrics.WebSocketRejects = nil
		var value_8 = &metrics.WebSocketRejects
		if (*value_8) == nil {
			(*value_8) = make(map[string]uint64)
		}
	}
}

func metricsWriteMaps(metrics *ServerMetrics, writer ResponseWriter) {
	syncLock(&metrics.Mu)
	defer metrics.Mu.Unlock()
	metricsEnsureMaps(metrics)
	metricsWriteLabelMap(writer, "mesh_http_requests_total", "counter", "method,route,status", metrics.HttpRequests)
	metricsWriteLabelMap(writer, "mesh_http_request_duration_milliseconds_total", "counter", "method,route,status", metrics.HttpLatencyMS)
	metricsWriteLabelMap(writer, "mesh_auth_failures_by_reason_total", "counter", "status,reason", metrics.AuthFailuresBy)
	metricsWriteSingleLabelMap(writer, "mesh_sync_full_snapshots_by_reason_total", "counter", "reason", metrics.FullSnapshotsBy)
	metricsWriteSingleLabelMap(writer, "mesh_websocket_rejected_by_reason_total", "counter", "reason", metrics.WebSocketRejects)
	metricsWriteLabelMap(writer, "ksync_http_requests_total", "counter", "method,route,status", metrics.HttpRequests)
	metricsWriteLabelMap(writer, "ksync_http_request_duration_milliseconds_total", "counter", "method,route,status", metrics.HttpLatencyMS)
	metricsWriteLabelMap(writer, "ksync_auth_failures_by_reason_total", "counter", "status,reason", metrics.AuthFailuresBy)
	metricsWriteSingleLabelMap(writer, "ksync_sync_full_snapshots_by_reason_total", "counter", "reason", metrics.FullSnapshotsBy)
	metricsWriteSingleLabelMap(writer, "ksync_websocket_rejected_by_reason_total", "counter", "reason", metrics.WebSocketRejects)
}

func metricsRouteLabel(path string, pattern string) string {
	route := metricsRoute(path)
	if route != path {
		return route
	}
	patternPath := pattern
	parts := strings.Split(pattern, " ")
	if len(parts) == 2 {
		patternPath = parts[1]
	}
	if patternPath == "" || (patternPath == "/" && path != "/") {
		return "unmatched"
	}
	return patternPath
}

func metricsRoute(path string) string {
	if path == "" {
		return "/"
	}
	if strings.HasPrefix(path, "/api/v1/friends/requests/") {
		return "/api/v1/friends/requests/{id}"
	}
	if strings.HasPrefix(path, "/api/v1/friends/") {
		return "/api/v1/friends/{user_id_hash}"
	}
	if strings.HasPrefix(path, "/api/v1/apps/") {
		if strings.HasSuffix(path, "/collections") {
			return "/api/v1/apps/{app_id}/collections"
		}
		return "/api/v1/apps/{app_id}"
	}
	if strings.HasPrefix(path, "/api/v1/account/app-grants/") {
		return "/api/v1/account/app-grants/{id}"
	}
	if strings.HasPrefix(path, "/api/v1/tokens/purchases/monero/invoices/") {
		return "/api/v1/tokens/purchases/monero/invoices/{id}"
	}
	if strings.HasPrefix(path, "/api/v1/tokens/purchases/monero/address/") {
		return "/api/v1/tokens/purchases/monero/address/{recipient}"
	}
	if strings.HasPrefix(path, "/api/v1/tokens/receipts/") {
		return "/api/v1/tokens/receipts/{receipt_id}"
	}
	return path
}

func metricsReason(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	var output byteBuffer
	var at int64 = 0
	for at < int64(len(normalized)) {
		decoded := metricsDecodeRune(normalized[at:])
		character := decoded.Value
		var octet uint8 = 95
		if (character >= 97 && character <= 122) || (character >= 48 && character <= 57) || character == 95 || character == 45 || character == 46 {
			octet = uint8(character)
		}
		_ = output.appendOne(octet)
		at += int64(decoded.Width)
	}
	value_6 := string(output.Data[:output.Count])
	return strings.Trim(value_6, "_")

}

func metricsEscapeLabel(value string) string {
	escaped := strings.ReplaceAll(value, "\\", "\\\\")
	escaped = strings.ReplaceAll(escaped, "\n", "\\n")
	return strings.ReplaceAll(escaped, "\"", "\\\"")
}

func metricsNonNegative(value int64) int64 {
	if value < 0 {
		return 0
	}
	return value
}

func metricsSortedKeys(values map[string]uint64) []string {
	var value_0 = values
	var value_1 = make([]string, 0, len(value_0))
	for value_2 := range value_0 {
		value_1 = append(value_1, value_2)
	}
	keys := value_1
	sort.Strings(keys)
	return keys
}

func metricsRecordHTTP(metrics *ServerMetrics, method string, path string, status int, elapsed Duration) {
	route := metricsRoute(path)
	key := fmt.Sprintf("%s|%s|%d", method, route, int(status))
	syncLock(&metrics.Mu)
	metricsEnsureMaps(metrics)
	var value_0 = &metrics.HttpRequests
	value_1 := key
	var value_2 = metrics.HttpRequests[key] + 1
	if (*value_0) == nil {
		(*value_0) = make(map[string]uint64)
	}
	(*value_0)[value_1] = value_2
	milliseconds := int64(elapsed) / 1000000
	var value_6 = &metrics.HttpLatencyMS
	value_7 := key
	var value_8 = metrics.HttpLatencyMS[key] + uint64(milliseconds)
	if (*value_6) == nil {
		(*value_6) = make(map[string]uint64)
	}
	(*value_6)[value_7] = value_8
	syncUnlock(&metrics.Mu)
}

func metricsRecordAuthFailure(metrics *ServerMetrics, status int, message string) {
	atomicAdd(&metrics.AuthFailures, 1)
	reason := metricsReason(message)
	key := fmt.Sprintf("%d|%s", int(status), reason)
	syncLock(&metrics.Mu)
	metricsEnsureMaps(metrics)
	var value_0 = &metrics.AuthFailuresBy
	value_1 := key
	var value_2 = metrics.AuthFailuresBy[key] + 1
	if (*value_0) == nil {
		(*value_0) = make(map[string]uint64)
	}
	(*value_0)[value_1] = value_2
	syncUnlock(&metrics.Mu)
}

func metricsRecordFullSnapshot(metrics *ServerMetrics, reason string) {
	atomicAdd(&metrics.SyncFullSnapshots, 1)
	normalized := metricsReason(reason)
	if normalized == "" {
		normalized = "unspecified"
	}
	syncLock(&metrics.Mu)
	metricsEnsureMaps(metrics)
	var value_0 = &metrics.FullSnapshotsBy
	value_1 := normalized
	var value_2 = metrics.FullSnapshotsBy[normalized] + 1
	if (*value_0) == nil {
		(*value_0) = make(map[string]uint64)
	}
	(*value_0)[value_1] = value_2
	syncUnlock(&metrics.Mu)
}

func metricsRecordWebSocketReject(metrics *ServerMetrics, reason string) {
	atomicAdd(&metrics.WebSocketRejected, 1)
	normalized := metricsReason(reason)
	if normalized == "" {
		normalized = "rejected"
	}
	syncLock(&metrics.Mu)
	metricsEnsureMaps(metrics)
	var value_0 = &metrics.WebSocketRejects
	value_1 := normalized
	var value_2 = metrics.WebSocketRejects[normalized] + 1
	if (*value_0) == nil {
		(*value_0) = make(map[string]uint64)
	}
	(*value_0)[value_1] = value_2
	syncUnlock(&metrics.Mu)
}

func metricsWriteScalar(writer ResponseWriter, name string, kind string, value uint64) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n%s %d\n", name, kind, name, uint64(value))
}

func metricsWriteAppStorage(writer ResponseWriter, name string, kind string, apps []AppStorageUsage) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n", name, kind)
	for _, app := range apps {
		_, _ = fmt.Fprintf(writer, "%s{app_id=\"%s\"} %d\n", name, metricsEscapeLabel(app.AppID), int64(metricsNonNegative(app.LogicalBytes)))
	}
}

func metricsWriteCollectionStorage(writer ResponseWriter, name string, kind string, apps []AppStorageUsage) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n", name, kind)
	for _, app := range apps {
		for _, collection := range app.Collections {
			_, _ = fmt.Fprintf(writer, "%s{app_id=\"%s\",collection=\"%s\"} %d\n", name, metricsEscapeLabel(app.AppID), metricsEscapeLabel(collection.Collection), int64(metricsNonNegative(collection.LogicalBytes)))
		}
	}
}

func metricsWriteLabelMap(writer ResponseWriter, name string, kind string, labels string, values map[string]uint64) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n", name, kind)
	keys := metricsSortedKeys(values)
	names := strings.Split(labels, ",")
	for _, key := range keys {
		parts := strings.Split(key, "|")
		_, _ = fmt.Fprintf(writer, "%s{", name)
		for index := int64(0); index < int64(len(names)); index++ {
			label := names[index]
			if index > 0 {
				_, _ = fmt.Fprint(writer, ",")
			}
			value := ""
			if index < int64(len(parts)) {
				value = parts[index]
			}
			_, _ = fmt.Fprintf(writer, "%s=\"%s\"", label, metricsEscapeLabel(value))
		}
		_, _ = fmt.Fprintf(writer, "} %d\n", uint64(values[key]))
	}
}

func metricsWriteSingleLabelMap(writer ResponseWriter, name string, kind string, label string, values map[string]uint64) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n", name, kind)
	keys := metricsSortedKeys(values)
	for _, key := range keys {
		var value_2 = values[key]
		_, _ = fmt.Fprintf(writer, "%s{%s=\"%s\"} %d\n", name, label, metricsEscapeLabel(key), uint64(value_2))
	}
}

func metricsPrometheus(metrics *ServerMetrics, writer ResponseWriter, usage NodeUsage, storage NodeStorageUsage, version string) {
	httpSetHeader(httpResponseHeaders(writer), "Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintf(writer, "# TYPE mesh_build_info gauge\nmesh_build_info{version=%q} 1\n", version)
	metricsWriteScalar(writer,
		"mesh_sync_requests_total", "counter", atomicLoad(&metrics.SyncRequests))
	metricsWriteScalar(writer,
		"mesh_sync_failures_total", "counter", atomicLoad(&metrics.SyncFailures))
	metricsWriteScalar(writer,
		"mesh_sync_full_snapshots_total", "counter", atomicLoad(&metrics.SyncFullSnapshots))
	metricsWriteScalar(writer,
		"mesh_sync_encrypted_records_applied_total", "counter", atomicLoad(&metrics.SyncEncryptedRecords))
	metricsWriteScalar(writer,
		"mesh_sync_encrypted_payloads_applied_total", "counter", atomicLoad(&metrics.SyncEncryptedPayloads))
	metricsWriteScalar(writer,
		"mesh_rate_limited_requests_total", "counter", atomicLoad(&metrics.RateLimitedRequests))
	metricsWriteScalar(writer,
		"mesh_auth_failures_total", "counter", atomicLoad(&metrics.AuthFailures))
	metricsWriteScalar(writer,
		"mesh_legacy_client_hints_total", "counter", atomicLoad(&metrics.LegacyClientHints))
	metricsWriteScalar(writer,
		"mesh_websocket_accepted_total", "counter", atomicLoad(&metrics.WebSocketAccepted))
	metricsWriteScalar(writer,
		"mesh_websocket_rejected_total", "counter", atomicLoad(&metrics.WebSocketRejected))
	metricsWriteScalar(writer,
		"mesh_monero_stuck_invoices_total", "counter", atomicLoad(&metrics.MoneroStuckInvoices))
	metricsWriteScalar(writer, "mesh_websocket_active", "gauge", uint64(usage.ConnectedWebSocketClients))
	metricsWriteScalar(writer, "mesh_connected_users", "gauge", uint64(usage.ConnectedUsers))
	metricsWriteScalar(writer, "mesh_registered_users", "gauge", uint64(usage.RegisteredUsers))
	metricsWriteScalar(writer, "mesh_active_users_30d", "gauge", uint64(usage.ActiveUsers30d))
	metricsWriteScalar(writer, "mesh_registered_clients", "gauge", uint64(usage.RegisteredClients))
	metricsWriteScalar(writer, "mesh_active_clients_30d", "gauge", uint64(usage.ActiveClients30d))
	metricsWriteScalar(writer, "mesh_websocket_connection_limit_per_user", "gauge", uint64(usage.WebSocketConnectionLimitPerUser))
	metricsWriteScalar(writer,
		"mesh_storage_database_total_bytes", "gauge", uint64(metricsNonNegative(storage.DatabaseTotalBytes)))
	metricsWriteScalar(writer,
		"mesh_storage_sqlite_page_bytes", "gauge", uint64(metricsNonNegative(storage.SQLitePageBytes)))
	metricsWriteScalar(writer,
		"mesh_storage_logical_bytes", "gauge", uint64(metricsNonNegative(storage.LogicalBytes)))
	metricsWriteScalar(writer,
		"mesh_storage_encrypted_record_bytes", "gauge", uint64(metricsNonNegative(storage.EncryptedRecordBytes)))
	metricsWriteScalar(writer,
		"mesh_storage_encrypted_payload_bytes", "gauge", uint64(metricsNonNegative(storage.EncryptedPayloadBytes)))
	metricsWriteAppStorage(writer, "mesh_storage_app_logical_bytes", "gauge", storage.Apps)
	metricsWriteCollectionStorage(writer, "mesh_storage_collection_logical_bytes", "gauge", storage.Apps)
	metricsWriteScalar(writer,
		"ksync_sync_requests_total", "counter", atomicLoad(&metrics.SyncRequests))
	metricsWriteScalar(writer,
		"ksync_sync_failures_total", "counter", atomicLoad(&metrics.SyncFailures))
	metricsWriteScalar(writer,
		"ksync_sync_full_snapshots_total", "counter", atomicLoad(&metrics.SyncFullSnapshots))
	metricsWriteScalar(writer,
		"ksync_sync_encrypted_records_applied_total", "counter", atomicLoad(&metrics.SyncEncryptedRecords))
	metricsWriteScalar(writer,
		"ksync_sync_encrypted_payloads_applied_total", "counter", atomicLoad(&metrics.SyncEncryptedPayloads))
	metricsWriteScalar(writer,
		"ksync_rate_limited_requests_total", "counter", atomicLoad(&metrics.RateLimitedRequests))
	metricsWriteScalar(writer,
		"ksync_auth_failures_total", "counter", atomicLoad(&metrics.AuthFailures))
	metricsWriteScalar(writer,
		"ksync_legacy_client_hints_total", "counter", atomicLoad(&metrics.LegacyClientHints))
	metricsWriteScalar(writer,
		"ksync_websocket_accepted_total", "counter", atomicLoad(&metrics.WebSocketAccepted))
	metricsWriteScalar(writer,
		"ksync_websocket_rejected_total", "counter", atomicLoad(&metrics.WebSocketRejected))
	metricsWriteScalar(writer, "ksync_websocket_active", "gauge", uint64(usage.ConnectedWebSocketClients))
	metricsWriteMaps(metrics, writer)
}
