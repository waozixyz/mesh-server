package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"

	"mesh/internal/docs"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type ReadPublicStats func(context.Context, string) PublicStatsResult

type CachedBytes func() []byte

type docsWriteResult struct {
	Count int
	Error error
}

func docsWrite(writer io.Writer, value []byte) docsWriteResult {
	var result docsWriteResult
	result.Count, result.Error = writer.Write(value)
	return result
}

func docsWritePage(writer io.Writer, format string, before string, status string, after string) docsWriteResult {
	var result docsWriteResult
	result.Count, result.Error = fmt.Fprintf(writer, format, before, status, after)
	return result
}

var cachedSpec CachedBytes

func storageSize(bytes int64) string {
	for _, unit := range []struct {
		size int64
		name string
	}{
		{1 << 40, "TiB"},
		{1 << 30, "GiB"},
		{1 << 20, "MiB"},
		{1 << 10, "KiB"},
	} {
		if bytes >= unit.size {
			return fmt.Sprintf("%.1f %s", float64(bytes)/float64(unit.size), unit.name)
		}
	}
	return fmt.Sprintf("%d B", bytes)
}

func docsStats(stats PublicStats) string {
	var fraction float64
	if stats.StorageUsedBytes > 0 {
		used := float64(stats.StorageUsedBytes)
		fraction = used / (used + float64(stats.AvailableBytes))
	}
	var warningClass, warning string
	if stats.RateLimitedRequests > 0 {
		warningClass = " warning"
		warning = docs.SpamWarning
	}
	return fmt.Sprintf(docs.StatsFormat,
		stats.UserCount, stats.Active24h, stats.Active7d, stats.Active30d,
		storageSize(stats.StorageUsedBytes), storageSize(stats.AvailableBytes), fraction,
		stats.SyncRequests, warningClass, stats.RateLimitedRequests, warning)
}

func docsBuildSpecJSON() []byte {
	encoded := wire.MarshalJSON(docs.Spec())
	if encoded.Error != nil {
		panic(fmt.Sprintf("marshal openapi spec: %v", encoded.Error))
	}
	return append(encoded.Value, uint8(10))
}

func docsOpenAPI(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Content-Type", "application/vnd.oai.openapi+json")
	writer.WriteHeader(200)
	docsWrite(io.Writer(writer), cachedSpec())
}

func docsHandle(writer http.ResponseWriter, request *http.Request, databasePath string, read ReadPublicStats) {
	if request.URL.Path != "/" {
		transport.WriteError(writer, 404, "not found")
		return
	}
	loaded := read(request.Context(), databasePath)
	statusHTML := docs.StatsUnavailable
	if loaded.Error != nil {
		slog.Error("load public stats", "error", loaded.Error)
	} else {
		statusHTML = docsStats(loaded.Value)
	}
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(200)
	docsWritePage(io.Writer(writer), "%s%s%s", docs.PageHeader, statusHTML, docs.PageFooter)
}

func init() {
	cachedSpec = sync.OnceValue(docsBuildSpecJSON)
}
