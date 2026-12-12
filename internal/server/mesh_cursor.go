package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type CursorResult struct {
	Value MeshCursor
	Error error
}

type CursorTextResult struct {
	Value string
	Error error
}

type meshCursorBytesResult struct {
	Value []byte
	Error error
}

func meshCursorRawURL() *base64.Encoding {
	return base64.RawURLEncoding
}

func meshCursorDecodeRaw(encoding *base64.Encoding, value string) meshCursorBytesResult {
	var result meshCursorBytesResult
	result.Value, result.Error = encoding.DecodeString(value)
	return result
}

func meshCursorEncode(cursor MeshCursor) CursorTextResult {
	var result CursorTextResult
	encoded := wire.MarshalJSON(cursor)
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
		result.Error = errors.New("invalid mesh cursor")
		return result
	}
	var cursor MeshCursor
	if json.Unmarshal(decoded.Value, &cursor) != nil {
		result.Error = errors.New("invalid mesh cursor")
		return result
	}
	result.Value = cursor
	return result
}

func meshCursorPeerKey(baseURL string, policy protocol.NodeSyncPolicy) string {
	encoded := wire.MarshalJSON(policy)
	parts := []string{strings.TrimRight(baseURL, "/"), "\x00", string(encoded.Value)}
	return signing.SHA256Hex([]byte(strings.Join(parts, "")))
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
