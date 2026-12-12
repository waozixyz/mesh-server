package transport

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"mesh/internal/dbutil"
	"mesh/internal/wire"
)

func ReadJSON(writer http.ResponseWriter, request *http.Request, limit int64) wire.JSONResult {
	result := ReadRequestBody(writer, request, limit)
	if result.Error == nil && !json.Valid(result.Value) {
		return wire.JSONResult{Error: errors.New("invalid json")}
	}
	return result
}

func ReadRequestBody(writer http.ResponseWriter, request *http.Request, limit int64) wire.JSONResult {
	var result wire.JSONResult
	body := request.Body
	defer dbutil.IgnoreCleanupError(body.Close)
	read := ReadAll(io.Reader(http.MaxBytesReader(writer, body, limit)))
	if read.Error != nil {
		result.Error = errors.New("request body too large")
		return result
	}
	encoding := RequestCoding(parseRequestCoding(strings.Join(request.Header.Values("Content-Encoding"), ",")))
	if encoding == RequestCoding(1) || encoding == RequestCoding(2) && ZstdRequestsEnabled() {
		var decoded ReadAllResult
		if encoding == RequestCoding(1) {
			decoded = decodeGzip(read.Value, limit)
		} else {
			decoded = DecodeZstd(read.Value, limit)
		}
		if decoded.Error != nil {
			result.Error = decoded.Error
			return result
		}
		read.Value = decoded.Value
	} else if encoding != RequestCoding(0) {
		result.Error = errors.New("unsupported content encoding")
		return result
	}
	result.Value = read.Value
	return result
}
