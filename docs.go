package main

import (
	"fmt"
	"log/slog"
	"strings"
	"sync"
)

type ReadPublicStats func(Context, string) PublicStatsResult

type CachedBytes func() []byte

type docsWriteResult struct {
	Count int
	Error Error
}

func docsWrite(Writer Writer, Value []byte) docsWriteResult {
	var result docsWriteResult
	result.Count, result.Error = Writer.Write(Value)
	return result
}

func docsWritePage(Writer Writer, Format string, Before string, Status string, After string) docsWriteResult {
	var result docsWriteResult
	result.Count, result.Error = fmt.Fprintf(Writer, Format, Before, Status, After)
	return result
}

var StatusTemplate = "<footer class=\"status\" aria-label=\"Users: %d; Storage: %d/%d GB\">\n<span><strong>Users</strong> %d</span>\n<span><strong>Storage</strong> %d/%d GB</span>\n</footer>"
var cachedSpec CachedBytes
var pageHeader string
var pageFooter = "\n<footer class=\"footer\">&copy; 2026 <a href=\"https://ziran-lang.org\">Ziran</a></footer>\n</main>\n</body>\n</html>"

func docsPageHeader() string {
	sections := docsPagePageSections()
	return strings.Join(sections[:5:5], "")
}

func docsBuildSpecJSON() []byte {
	encoded := jsonMarshal(docsSpec())
	if encoded.Error != nil {
		panic(fmt.Sprintf("marshal openapi spec: %v", encoded.Error))
	}
	return append(encoded.Value, uint8(10))
}

func docsOpenAPI(writer ResponseWriter, request *Request) {
	httpSetHeader(httpResponseHeaders(writer), "Content-Type", "application/vnd.oai.openapi+json")
	httpWriteHeader(writer, 200)
	var value_0 = cachedSpec
	docsWrite(Writer(writer), value_0())
}

func docsHandle(writer ResponseWriter, request *Request, databasePath string, read ReadPublicStats) {
	if urlPath(httpRequestURL(request)) != "/" {
		responseError(writer, 404, "not found")
		return
	}
	loaded := read(httpContext(request), databasePath)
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
	httpSetHeader(httpResponseHeaders(writer), "Content-Type", "text/html; charset=utf-8")
	httpWriteHeader(writer, 200)
	docsWritePage(Writer(writer), "%s%s%s", pageHeader, statusHTML, pageFooter)
}

func init() {
	cachedSpec = sync.OnceValue(docsBuildSpecJSON)
}

func init() {
	pageHeader = docsPageHeader()
}
