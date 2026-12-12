package main

import (
	"strings"
)

func httpBodyReadJSON(writer ResponseWriter, request *Request, limit int64) JSONResult {
	result := readRequestBody(writer, request, limit)
	if result.Error == nil && !jsonValid(result.Value) {
		return JSONResult{Error: errorsNew("invalid json")}
	}
	return result
}

func readRequestBody(writer ResponseWriter, request *Request, limit int64) JSONResult {
	var result JSONResult
	body := httpBody(request)
	defer ignoreCleanupError(body.Close)
	read := ioReadAll(Reader(httpMaxBytesReader(writer, body, limit)))
	if read.Error != nil {
		result.Error = errorsNew("request body too large")
		return result
	}
	encoding := RequestCoding(encodingPreferencesRequest(strings.Join(httpHeaders(request).Values("Content-Encoding"), ",")))
	if encoding == RequestCoding(1) || encoding == RequestCoding(2) && contentCodingZstdRequestsEnabled() {
		var decoded ReadAllResult
		if encoding == RequestCoding(1) {
			decoded = contentCodingDecodeGzip(read.Value, limit)
		} else {
			decoded = contentCodingDecodeZstd(read.Value, limit)
		}
		if decoded.Error != nil {
			result.Error = decoded.Error
			return result
		}
		read.Value = decoded.Value
	} else if encoding != RequestCoding(0) {
		result.Error = errorsNew("unsupported content encoding")
		return result
	}
	result.Value = read.Value
	return result
}
