package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"mesh/internal/authn"
	"mesh/internal/netutil"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

type publicationsHTTPPublications struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Limiter       *transport.RateLimiter
}

type PublicationResponse struct {
	Publication PublicationMeta `json:"publication"`
}

type PublicationDocumentResponse struct {
	Publication PublicationMeta `json:"publication"`
	Document    json.RawMessage `json:"document"`
}

type PublicationListResponse struct {
	Publications []PublicationMeta `json:"publications"`
}

type UnpublishedResponse struct {
	Deleted bool `json:"deleted"`
}

type ReaderAccess struct {
	User    string
	Allowed bool
}

var PublicationPath = "/api/v1/publications/"

const PublicationRequestBytes = 67108864

func publicationsHTTPBearer(service publicationsHTTPPublications, writer http.ResponseWriter, request *http.Request) string {
	writer.Header().Set("Cache-Control", "private, no-store")
	user := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, user.Authentication)
		return ""
	}
	return user.Value
}

func publicationsHTTPReader(service publicationsHTTPPublications, writer http.ResponseWriter, request *http.Request) ReaderAccess {
	writer.Header().Add("Vary", "Authorization")
	var access ReaderAccess
	if strings.TrimSpace(request.Header.Get("Authorization")) != "" {
		access.User = publicationsHTTPBearer(service, writer, request)
		if access.User == "" {
			return access
		}
		access.Allowed = publicationsHTTPAllow(service, writer, access.User, false)
		return access
	}
	writer.Header().Set("Cache-Control", "public, max-age=15")
	parts := []string{"address:", netutil.ClientAddressFromRequest(request)}
	access.Allowed = publicationsHTTPAllow(service, writer, strings.Join(parts, ""), false)
	return access
}

func publicationsHTTPAllow(service publicationsHTTPPublications, writer http.ResponseWriter, user string, writing bool) bool {
	parts := [2]string{"publications:read:", user}
	var limit = 120
	window := time.Minute
	if writing {
		parts[0] = "publications:write:"
		limit = 60
		window = time.Hour
	}
	if !transport.RequestRateAllow(service.Limiter, service.Counters, strings.Join(parts[:2:2], ""), limit, window) {
		transport.WriteError(writer, 429, "publication rate limit exceeded")
		return false
	}
	return true
}

func publicationsHTTPRefused(writer http.ResponseWriter, result PublicationResult) bool {
	if result.Error == nil {
		return false
	}
	if errors.Is(result.Error, ErrStorageFull) {
		accountStorageRespondFull(writer, result.Storage)
		return true
	}
	if result.Status == 0 {
		slog.Error("publications", "error", result.Error)
		transport.WriteError(writer, 500, "publications unavailable")
		return true
	}
	transport.WriteError(writer, result.Status, result.Error.Error())
	return true
}

func publicationsHTTPPathID(request *http.Request) string {
	return strings.TrimPrefix(request.URL.Path, "/api/v1/publications/")
}

func publicationsHTTPPublish(service publicationsHTTPPublications, writer http.ResponseWriter, request *http.Request) {
	user := publicationsHTTPBearer(service, writer, request)
	if user == "" || !publicationsHTTPAllow(service, writer, user, true) {
		return
	}
	accepted := strings.Join(request.Header.Values("Accept-Encoding"), ",")
	if transport.SelectEncoding(accepted) == "" {
		transport.WriteError(writer, 406, "no acceptable content encoding")
		return
	}
	read := transport.ReadJSON(writer, request, PublicationRequestBytes)
	if read.Error != nil && read.Error.Error() == "request body too large" {
		transport.WriteError(writer, 413, "publication too large")
		return
	}
	var draft PublicationDraft
	if read.Error != nil || !utf8.Valid(read.Value) || (json.Unmarshal(read.Value, &draft) != nil) {
		transport.WriteError(writer, 400, "invalid publication")
		return
	}
	published := publicationsPublish(service.Database, request.Context(), *(service.Configuration), user, draft)
	if publicationsHTTPRefused(writer, published) {
		return
	}
	var output PublicationResponse
	output.Publication = published.Value
	transport.WriteJSON(writer, 200, output)
}

func publicationsHTTPUnpublish(service publicationsHTTPPublications, writer http.ResponseWriter, request *http.Request) {
	user := publicationsHTTPBearer(service, writer, request)
	if user == "" || !publicationsHTTPAllow(service, writer, user, true) {
		return
	}
	removed := publicationsUnpublish(service.Database, request.Context(), user, publicationsHTTPPathID(request))
	if publicationsHTTPRefused(writer, removed) {
		return
	}
	var output UnpublishedResponse
	output.Deleted = true
	transport.WriteJSON(writer, 200, output)
}

func publicationsHTTPList(service publicationsHTTPPublications, writer http.ResponseWriter, request *http.Request) {
	reader := publicationsHTTPReader(service, writer, request)
	if !reader.Allowed {
		return
	}
	user := reader.User
	query := request.URL.Query()
	format := strings.TrimSpace(query.Get("format"))
	author := strings.TrimSpace(query.Get("author"))
	if format != "" && !publicationsValidFormat(format) {
		transport.WriteError(writer, 400, "invalid format")
		return
	}
	ctx := request.Context()
	var output PublicationListResponse
	output.Publications = make([]PublicationMeta, 0)
	if author == "" {
		listed := publicationsRecent(service.Database, ctx, user, format)
		if listed.Error != nil {
			slog.Error("publications", "error", listed.Error)
			transport.WriteError(writer, 500, "publications unavailable")
			return
		}
		output.Publications = listed.Value
		transport.WriteJSON(writer, 200, output)
		return
	}
	resolved := accountLookupResolve(service.Database, ctx, author)
	if resolved.Error != nil {
		slog.Error("publications", "error", resolved.Error)
		transport.WriteError(writer, 500, "publications unavailable")
		return
	}
	if !resolved.Found {
		transport.WriteJSON(writer, 200, output)
		return
	}
	listed := publicationsByAuthor(service.Database, ctx, user, resolved.Value, format)
	if listed.Error != nil {
		slog.Error("publications", "error", listed.Error)
		transport.WriteError(writer, 500, "publications unavailable")
		return
	}
	output.Publications = listed.Value
	transport.WriteJSON(writer, 200, output)
}

func publicationsHTTPRead(service publicationsHTTPPublications, writer http.ResponseWriter, request *http.Request) {
	reader := publicationsHTTPReader(service, writer, request)
	if !reader.Allowed {
		return
	}
	user := reader.User
	fetched := publicationsFetch(service.Database, request.Context(), user, publicationsHTTPPathID(request))
	if publicationsHTTPRefused(writer, fetched) {
		return
	}
	// Publications carry opaque JSON. Preserve the author's exact document bytes.
	meta, err := json.Marshal(fetched.Value)
	if err != nil || !json.Valid(fetched.Document) {
		transport.WriteError(writer, 500, "invalid publication")
		return
	}
	body := append([]byte(`{"publication":`), meta...)
	body = append(body, `,"document":`...)
	body = append(body, fetched.Document...)
	transport.WriteJSONBytes(writer, 200, append(body, '}'))
}
