package server

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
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

var StatusTemplate = "<footer class=\"status\" aria-label=\"Users: %d; Storage: %d/%d GB\">\n<span><strong>Users</strong> %d</span>\n<span><strong>Storage</strong> %d/%d GB</span>\n</footer>"
var cachedSpec CachedBytes
var pageHeader string
var pageFooter = "\n<footer class=\"footer\">&copy; 2026 <a href=\"https://ziran-lang.org\">Ziran</a></footer>\n</main>\n</body>\n</html>"

func docsPageHeader() string {
	sections := docs.PageSections()
	return strings.Join(sections[:5:5], "")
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
	statusHTML := "<p class=\"status-error\">Stats are temporarily unavailable.</p>"
	if loaded.Error != nil {
		slog.Error("load public stats", "error", loaded.Error)
	} else {
		stats := loaded.Value
		usedGB := stats.StorageUsedGB
		if stats.StorageUsedBytes > 0 && usedGB == 0 {
			usedGB = 1
		}
		totalGB := usedGB + stats.AvailableGB
		statusHTML = fmt.Sprintf("<footer class=\"status\" aria-label=\"Users: %d; Storage: %d/%d GB\">\n<span><strong>Users</strong> %d</span>\n<span><strong>Storage</strong> %d/%d GB</span>\n</footer>",
			int64(stats.UserCount), int64(usedGB), int64(totalGB), int64(stats.UserCount), int64(usedGB), int64(totalGB))
	}
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(200)
	docsWritePage(io.Writer(writer), "%s%s%s", pageHeader, statusHTML, pageFooter)
}

func init() {
	cachedSpec = sync.OnceValue(docsBuildSpecJSON)
}

func init() {
	pageHeader = docsPageHeader()
}
