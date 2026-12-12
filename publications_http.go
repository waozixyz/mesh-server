package main

import (
	"encoding/json"
	"log/slog"
	"strings"
	"unicode/utf8"
)

type publicationsHttpPublications struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Limiter       *RateLimiter
}

type PublicationResponse struct {
	Publication PublicationMeta `json:"publication"`
}

type PublicationDocumentResponse struct {
	Publication PublicationMeta `json:"publication"`
	Document    RawJSON         `json:"document"`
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

func publicationsHttpBearer(service publicationsHttpPublications, writer ResponseWriter, request *Request) string {
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	user := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, user.Authentication)
		return ""
	}
	return user.Value
}

func publicationsHttpReader(service publicationsHttpPublications, writer ResponseWriter, request *Request) ReaderAccess {
	writer.Header().Add("Vary", "Authorization")
	var access ReaderAccess
	if strings.TrimSpace(httpHeaderValue(httpHeaders(request), "Authorization")) != "" {
		access.User = publicationsHttpBearer(service, writer, request)
		if access.User == "" {
			return access
		}
		access.Allowed = publicationsHttpAllow(service, writer, access.User, false)
		return access
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "public, max-age=15")
	parts := []string{"address:", clientAddressFromRequest(request)}
	access.Allowed = publicationsHttpAllow(service, writer, strings.Join(parts, ""), false)
	return access
}

func publicationsHttpAllow(service publicationsHttpPublications, writer ResponseWriter, user string, writing bool) bool {
	parts := [2]string{"publications:read:", user}
	var limit = 120
	window := Duration(60000000000)
	if writing {
		parts[0] = "publications:write:"
		limit = 60
		window = Duration(3600000000000)
	}
	if !requestRateAllow(service.Limiter, service.Counters, strings.Join(parts[:2:2], ""), limit, window) {
		responseError(writer, 429, "publication rate limit exceeded")
		return false
	}
	return true
}

func publicationsHttpRefused(writer ResponseWriter, result PublicationResult) bool {
	if result.Error == nil {
		return false
	}
	if errorsIs(result.Error, ErrStorageFull) {
		accountStorageRespondFull(writer, result.Storage)
		return true
	}
	if result.Status == 0 {
		slog.Error("publications", "error", result.Error)
		responseError(writer, 500, "publications unavailable")
		return true
	}
	responseError(writer, result.Status, errorsMessage(result.Error))
	return true
}

func publicationsHttpPathID(request *Request) string {
	return strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v1/publications/")
}

func publicationsHttpPublish(service publicationsHttpPublications, writer ResponseWriter, request *Request) {
	user := publicationsHttpBearer(service, writer, request)
	if user == "" || !publicationsHttpAllow(service, writer, user, true) {
		return
	}
	accepted := strings.Join(request.Header.Values("Accept-Encoding"), ",")
	if contentCodingSelectEncoding(accepted) == "" {
		responseError(writer, 406, "no acceptable content encoding")
		return
	}
	read := httpBodyReadJSON(writer, request, PublicationRequestBytes)
	if read.Error != nil && errorsMessage(read.Error) == "request body too large" {
		responseError(writer, 413, "publication too large")
		return
	}
	var draft PublicationDraft
	if read.Error != nil || !utf8.Valid(read.Value) || (jsonUnmarshal(read.Value, &draft) !=
		nil) {
		responseError(writer, 400, "invalid publication")
		return
	}
	published := publicationsPublish(service.Database, httpContext(request), *(service.Configuration), user, draft)
	if publicationsHttpRefused(writer, published) {
		return
	}
	var output PublicationResponse
	output.Publication = published.Value
	responseJSON(writer, 200, output)
}

func publicationsHttpUnpublish(service publicationsHttpPublications, writer ResponseWriter, request *Request) {
	user := publicationsHttpBearer(service, writer, request)
	if user == "" || !publicationsHttpAllow(service, writer, user, true) {
		return
	}
	removed := publicationsUnpublish(service.Database, httpContext(request), user, publicationsHttpPathID(request))
	if publicationsHttpRefused(writer, removed) {
		return
	}
	var output UnpublishedResponse
	output.Deleted = true
	responseJSON(writer, 200, output)
}

func publicationsHttpList(service publicationsHttpPublications, writer ResponseWriter, request *Request) {
	reader := publicationsHttpReader(service, writer, request)
	if !reader.Allowed {
		return
	}
	user := reader.User
	query := urlQuery(httpRequestURL(request))
	format := strings.TrimSpace(urlValue(query, "format"))
	author := strings.TrimSpace(urlValue(query, "author"))
	if format != "" && !publicationsValidFormat(format) {
		responseError(writer, 400, "invalid format")
		return
	}
	context := httpContext(request)
	var output PublicationListResponse
	output.Publications = make([]PublicationMeta, 0)
	if author == "" {
		listed := publicationsRecent(service.Database, context, user, format)
		if listed.Error != nil {
			slog.Error("publications", "error", listed.Error)
			responseError(writer, 500, "publications unavailable")
			return
		}
		output.Publications = listed.Value
		responseJSON(writer, 200, output)
		return
	}
	resolved := accountLookupResolve(service.Database, context, author)
	if resolved.Error != nil {
		slog.Error("publications", "error", resolved.Error)
		responseError(writer, 500, "publications unavailable")
		return
	}
	if !resolved.Found {
		responseJSON(writer, 200, output)
		return
	}
	listed := publicationsByAuthor(service.Database, context, user, resolved.Value, format)
	if listed.Error != nil {
		slog.Error("publications", "error", listed.Error)
		responseError(writer, 500, "publications unavailable")
		return
	}
	output.Publications = listed.Value
	responseJSON(writer, 200, output)
}

func publicationsHttpRead(service publicationsHttpPublications, writer ResponseWriter, request *Request) {
	reader := publicationsHttpReader(service, writer, request)
	if !reader.Allowed {
		return
	}
	user := reader.User
	fetched := publicationsFetch(service.Database, httpContext(request), user, publicationsHttpPathID(request))
	if publicationsHttpRefused(writer, fetched) {
		return
	}
	// Publications carry opaque JSON. Preserve the author's exact document bytes.
	meta, err := json.Marshal(fetched.Value)
	if err != nil || !json.Valid(fetched.Document) {
		responseError(writer, 500, "invalid publication")
		return
	}
	body := append([]byte(`{"publication":`), meta...)
	body = append(body, `,"document":`...)
	body = append(body, fetched.Document...)
	responseJSONBytes(writer, 200, append(body, '}'))
}
