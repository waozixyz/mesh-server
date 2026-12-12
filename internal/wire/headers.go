package wire

import (
	"net/http"
	"strings"
)

func HeaderValue(header http.Header, name string) string {
	value := header.Get(name)
	if value == "" && strings.HasPrefix(name, "X-Mesh-") {
		return header.Get(strings.ReplaceAll(name, "X-Mesh-", "X-Daochi-"))
	}
	return value
}
