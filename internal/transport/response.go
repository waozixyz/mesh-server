package transport

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"mesh/internal/wire"
)

type ErrorResponse struct {
	Message string `json:"error"`
}

func responseVaryEncoding(headers http.Header) {
	entries := headers.Values("Vary")
	for _, entry := range entries {
		if wire.ContainsToken(entry, "*", wire.MatchesToken) || wire.ContainsToken(entry, "accept-encoding", wire.MatchesToken) {
			return
		}
	}
	vary := strings.Join(entries, ", ")
	if vary == "" {
		headers.Set("Vary", "Accept-Encoding")
	} else {
		values := []string{vary, "Accept-Encoding"}
		headers.Set("Vary", strings.Join(values, ", "))
	}
}

func WriteJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(io.Writer(writer)).Encode(value)
}

func WriteJSONBytes(writer http.ResponseWriter, status int, body []byte) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_, _ = writer.Write(body)
}

func WriteJSONRequest(writer http.ResponseWriter, request *http.Request, status int, value any) {
	headers := writer.Header()
	responseVaryEncoding(headers)
	if request.Method == "HEAD" || status == 204 || status == 304 {
		writer.WriteHeader(status)
		return
	}
	if headers.Get("Content-Encoding") != "" {
		WriteJSON(writer, status, value)
		return
	}
	accepted := strings.Join(request.Header.Values("Accept-Encoding"), ",")
	encoding := SelectEncoding(accepted)
	if encoding == "" {
		WriteError(writer, 406, "no acceptable content encoding")
		return
	}
	if status == 206 && !contentCodingAcceptsIdentity(accepted) {
		WriteError(writer, 406, "partial response requires identity encoding")
		return
	}
	if status == 206 || encoding == "identity" {
		WriteJSON(writer, status, value)
		return
	}
	encoder := AcquireEncoder(request.Context(), io.Writer(writer), encoding)
	if encoder.Error != nil {
		WriteError(writer, 503, "response encoder unavailable")
		return
	}
	defer ReleaseEncoder(&encoder)
	headers.Set("Content-Type", "application/json")
	headers.Set("Content-Encoding", encoding)
	headers.Del("Content-Length")
	writer.WriteHeader(status)
	err := json.NewEncoder(encoder.Writer).Encode(value)
	if err == nil {
		_ = finishEncoder(&encoder)
	}
}

func WriteError(writer http.ResponseWriter, status int, message string) {
	var value ErrorResponse
	value.Message = message
	WriteJSON(writer, status, value)
}
