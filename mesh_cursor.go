package main

import (
	"encoding/base64"
	"strings"
)

type CursorResult struct {
	Value MeshCursor
	Error Error
}

type CursorTextResult struct {
	Value string
	Error Error
}

type meshCursorBytesResult struct {
	Value []byte
	Error Error
}

func meshCursorRawURL() *Base64Encoding {
	return base64.RawURLEncoding
}

func meshCursorDecodeRaw(Encoding *Base64Encoding, Value string) meshCursorBytesResult {
	var result meshCursorBytesResult
	result.Value, result.Error = Encoding.DecodeString(Value)
	return result
}

func meshCursorEncode(cursor MeshCursor) CursorTextResult {
	var result CursorTextResult
	encoded := jsonMarshal(cursor)
	result.Error = encoded.Error
	if result.Error != nil {
		return result
	}
	result.Value = meshCursorRawURL().EncodeToString(encoded.Value)
	return result
}

func meshCursorDecode(raw string) CursorResult {
	var result CursorResult
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return result
	}
	decoded := meshCursorDecodeRaw(meshCursorRawURL(), raw)
	if decoded.Error != nil {
		result.Error = errorsNew("invalid mesh cursor")
		return result
	}
	var cursor MeshCursor
	if jsonUnmarshal(decoded.Value, &cursor) !=
		nil {
		result.Error = errorsNew("invalid mesh cursor")
		return result
	}
	result.Value = cursor
	return result
}

func meshCursorPeerKey(baseURL string, policy NodeSyncPolicy) string {
	encoded := jsonMarshal(policy)
	parts := []string{strings.TrimRight(baseURL, "/"), "\x00", string(encoded.Value)}
	return signingSHA256Hex([]byte(strings.Join(parts, "")))
}

func meshCursorBatchLimit(requested int, configured int) int {
	limit := configured
	if limit <= 0 {
		limit = 500
	}
	if requested > 0 && requested < limit {
		limit = requested
	}
	if limit > 2000 {
		return 2000
	}
	return limit
}
