package main

import (
	"strings"
)

type ErrorResponse struct {
	Message string `json:"error"`
}

type EncoderCleanup func(*EncoderLease)

func responseReleaseAtReturn(Callback EncoderCleanup, Lease *EncoderLease) {
	Callback(Lease)
}

func responseVaryEncoding(headers HttpHeader) {
	entries := headers.Values("Vary")
	for _, entry := range entries {
		if wireTextContainsToken(entry, "*", wireTextMatchesToken) || wireTextContainsToken(entry, "accept-encoding", wireTextMatchesToken) {
			return
		}
	}
	vary := strings.Join(entries, ", ")
	if vary == "" {
		httpSetHeader(headers, "Vary", "Accept-Encoding")
	} else {
		values := []string{vary, "Accept-Encoding"}
		httpSetHeader(headers, "Vary", strings.Join(values, ", "))
	}
}

func responseJSON(writer ResponseWriter, status int, value any) {
	httpSetHeader(httpResponseHeaders(writer), "Content-Type", "application/json")
	httpWriteHeader(writer, status)
	jsonEncode(jsonNewEncoder(Writer(writer)), value)
}

func responseJSONBytes(writer ResponseWriter, status int, body []byte) {
	httpSetHeader(httpResponseHeaders(writer), "Content-Type", "application/json")
	httpWriteHeader(writer, status)
	_, _ = writer.Write(body)
}

func responseJSONRequest(writer ResponseWriter, request *Request, status int, value any) {
	headers := httpResponseHeaders(writer)
	responseVaryEncoding(headers)
	if httpMethod(request) == "HEAD" || status == 204 || status == 304 {
		httpWriteHeader(writer, status)
		return
	}
	if httpHeaderValue(headers, "Content-Encoding") != "" {
		responseJSON(writer, status, value)
		return
	}
	accepted := strings.Join(httpHeaders(request).Values("Accept-Encoding"), ",")
	encoding := contentCodingSelectEncoding(accepted)
	if encoding == "" {
		responseError(writer, 406, "no acceptable content encoding")
		return
	}
	if status == 206 && !contentCodingAcceptsIdentity(accepted) {
		responseError(writer, 406, "partial response requires identity encoding")
		return
	}
	if status == 206 || encoding == "identity" {
		responseJSON(writer, status, value)
		return
	}
	encoder := contentCodingAcquireEncoder(httpContext(request), Writer(writer), encoding)
	if encoder.Error != nil {
		responseError(writer, 503, "response encoder unavailable")
		return
	}
	defer responseReleaseAtReturn(contentCodingReleaseEncoder, &encoder)
	httpSetHeader(headers, "Content-Type", "application/json")
	httpSetHeader(headers, "Content-Encoding", encoding)
	headers.Del("Content-Length")
	httpWriteHeader(writer, status)
	err := jsonEncode(jsonNewEncoder(encoder.Writer), value)
	if err == nil {
		contentCodingFinishEncoder(&encoder)
	}
}

func responseError(writer ResponseWriter, status int, message string) {
	var value ErrorResponse
	value.Message = message
	responseJSON(writer, status, value)
}
