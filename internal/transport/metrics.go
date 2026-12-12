package transport

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"mesh/internal/protocol"
	"mesh/internal/wire"
)

type ServerMetrics struct {
	SyncRequests          atomic.Uint64
	SyncFailures          atomic.Uint64
	SyncFullSnapshots     atomic.Uint64
	SyncEncryptedRecords  atomic.Uint64
	SyncEncryptedPayloads atomic.Uint64
	RateLimitedRequests   atomic.Uint64
	WebSocketAccepted     atomic.Uint64
	WebSocketRejected     atomic.Uint64
	AuthFailures          atomic.Uint64
	LegacyClientHints     atomic.Uint64
	MoneroStuckInvoices   atomic.Uint64
	Mu                    sync.Mutex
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

func metricsDecodeRune(value string) RuneResult {
	var result RuneResult
	result.Value, result.Width = utf8.DecodeRuneInString(value)
	return result
}

func metricsEnsureMaps(metrics *ServerMetrics) {
	if metrics.HttpRequests == nil {
		if metrics.HttpRequests == nil {
			metrics.HttpRequests = make(map[string]uint64)
		}
		metrics.HttpLatencyMS = make(map[string]uint64)
		metrics.AuthFailuresBy = make(map[string]uint64)
		metrics.FullSnapshotsBy = make(map[string]uint64)
		metrics.WebSocketRejects = make(map[string]uint64)
	}
}

func metricsWriteMaps(metrics *ServerMetrics, writer http.ResponseWriter) {
	metrics.Mu.Lock()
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

func MetricsRouteLabel(path string, pattern string) string {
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
	var output wire.Buffer
	var at int64 = 0
	for at < int64(len(normalized)) {
		decoded := metricsDecodeRune(normalized[at:])
		character := decoded.Value
		var octet uint8 = 95
		if (character >= 97 && character <= 122) || (character >= 48 && character <= 57) || character == 95 || character == 45 || character == 46 {
			octet = uint8(character)
		}
		_ = output.AppendOne(octet)
		at += int64(decoded.Width)
	}
	return strings.Trim(string(output.Data[:output.Count]), "_")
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
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func MetricsRecordHTTP(metrics *ServerMetrics, method string, path string, status int, elapsed time.Duration) {
	route := metricsRoute(path)
	key := fmt.Sprintf("%s|%s|%d", method, route, int(status))
	metrics.Mu.Lock()
	metricsEnsureMaps(metrics)
	metrics.HttpRequests[key]++
	milliseconds := int64(elapsed) / 1000000
	metrics.HttpLatencyMS[key] = metrics.HttpLatencyMS[key] + uint64(milliseconds)
	metrics.Mu.Unlock()
}

func MetricsRecordAuthFailure(metrics *ServerMetrics, status int, message string) {
	metrics.AuthFailures.Add(1)
	reason := metricsReason(message)
	key := fmt.Sprintf("%d|%s", int(status), reason)
	metrics.Mu.Lock()
	metricsEnsureMaps(metrics)
	metrics.AuthFailuresBy[key]++
	metrics.Mu.Unlock()
}

func MetricsRecordFullSnapshot(metrics *ServerMetrics, reason string) {
	metrics.SyncFullSnapshots.Add(1)
	normalized := metricsReason(reason)
	if normalized == "" {
		normalized = "unspecified"
	}
	metrics.Mu.Lock()
	metricsEnsureMaps(metrics)
	metrics.FullSnapshotsBy[normalized]++
	metrics.Mu.Unlock()
}

func MetricsRecordWebSocketReject(metrics *ServerMetrics, reason string) {
	metrics.WebSocketRejected.Add(1)
	normalized := metricsReason(reason)
	if normalized == "" {
		normalized = "rejected"
	}
	metrics.Mu.Lock()
	metricsEnsureMaps(metrics)
	metrics.WebSocketRejects[normalized]++
	metrics.Mu.Unlock()
}

func metricsWriteScalar(writer http.ResponseWriter, name string, kind string, value uint64) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n%s %d\n", name, kind, name, uint64(value))
}

func metricsWriteAppStorage(writer http.ResponseWriter, name string, kind string, apps []protocol.AppStorageUsage) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n", name, kind)
	for _, app := range apps {
		_, _ = fmt.Fprintf(writer, "%s{app_id=\"%s\"} %d\n", name, metricsEscapeLabel(app.AppID), int64(metricsNonNegative(app.LogicalBytes)))
	}
}

func metricsWriteCollectionStorage(writer http.ResponseWriter, name string, kind string, apps []protocol.AppStorageUsage) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n", name, kind)
	for _, app := range apps {
		for _, collection := range app.Collections {
			_, _ = fmt.Fprintf(writer, "%s{app_id=\"%s\",collection=\"%s\"} %d\n", name, metricsEscapeLabel(app.AppID), metricsEscapeLabel(collection.Collection), int64(metricsNonNegative(collection.LogicalBytes)))
		}
	}
}

func metricsWriteLabelMap(writer http.ResponseWriter, name string, kind string, labels string, values map[string]uint64) {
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

func metricsWriteSingleLabelMap(writer http.ResponseWriter, name string, kind string, label string, values map[string]uint64) {
	_, _ = fmt.Fprintf(writer, "# TYPE %s %s\n", name, kind)
	keys := metricsSortedKeys(values)
	for _, key := range keys {
		_, _ = fmt.Fprintf(writer, "%s{%s=\"%s\"} %d\n", name, label, metricsEscapeLabel(key), uint64(values[key]))
	}
}

func MetricsPrometheus(metrics *ServerMetrics, writer http.ResponseWriter, usage protocol.NodeUsage, storage protocol.NodeStorageUsage, version string) {
	writer.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = fmt.Fprintf(writer, "# TYPE mesh_build_info gauge\nmesh_build_info{version=%q} 1\n", version)
	metricsWriteScalar(writer,
		"mesh_sync_requests_total", "counter", metrics.SyncRequests.Load())
	metricsWriteScalar(writer,
		"mesh_sync_failures_total", "counter", metrics.SyncFailures.Load())
	metricsWriteScalar(writer,
		"mesh_sync_full_snapshots_total", "counter", metrics.SyncFullSnapshots.Load())
	metricsWriteScalar(writer,
		"mesh_sync_encrypted_records_applied_total", "counter", metrics.SyncEncryptedRecords.Load())
	metricsWriteScalar(writer,
		"mesh_sync_encrypted_payloads_applied_total", "counter", metrics.SyncEncryptedPayloads.Load())
	metricsWriteScalar(writer,
		"mesh_rate_limited_requests_total", "counter", metrics.RateLimitedRequests.Load())
	metricsWriteScalar(writer,
		"mesh_auth_failures_total", "counter", metrics.AuthFailures.Load())
	metricsWriteScalar(writer,
		"mesh_legacy_client_hints_total", "counter", metrics.LegacyClientHints.Load())
	metricsWriteScalar(writer,
		"mesh_websocket_accepted_total", "counter", metrics.WebSocketAccepted.Load())
	metricsWriteScalar(writer,
		"mesh_websocket_rejected_total", "counter", metrics.WebSocketRejected.Load())
	metricsWriteScalar(writer,
		"mesh_monero_stuck_invoices_total", "counter", metrics.MoneroStuckInvoices.Load())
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
		"ksync_sync_requests_total", "counter", metrics.SyncRequests.Load())
	metricsWriteScalar(writer,
		"ksync_sync_failures_total", "counter", metrics.SyncFailures.Load())
	metricsWriteScalar(writer,
		"ksync_sync_full_snapshots_total", "counter", metrics.SyncFullSnapshots.Load())
	metricsWriteScalar(writer,
		"ksync_sync_encrypted_records_applied_total", "counter", metrics.SyncEncryptedRecords.Load())
	metricsWriteScalar(writer,
		"ksync_sync_encrypted_payloads_applied_total", "counter", metrics.SyncEncryptedPayloads.Load())
	metricsWriteScalar(writer,
		"ksync_rate_limited_requests_total", "counter", metrics.RateLimitedRequests.Load())
	metricsWriteScalar(writer,
		"ksync_auth_failures_total", "counter", metrics.AuthFailures.Load())
	metricsWriteScalar(writer,
		"ksync_legacy_client_hints_total", "counter", metrics.LegacyClientHints.Load())
	metricsWriteScalar(writer,
		"ksync_websocket_accepted_total", "counter", metrics.WebSocketAccepted.Load())
	metricsWriteScalar(writer,
		"ksync_websocket_rejected_total", "counter", metrics.WebSocketRejected.Load())
	metricsWriteScalar(writer, "ksync_websocket_active", "gauge", uint64(usage.ConnectedWebSocketClients))
	metricsWriteMaps(metrics, writer)
}
