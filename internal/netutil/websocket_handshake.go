package netutil

import (
	"crypto/sha1"
	"encoding/base64"

	"mesh/internal/wire"
)

var GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

func websocketHandshakeExact(value string, token string) bool {
	return value == token
}

func WebSocketHandshakeUpgradeRequested(upgrade string, connection string) bool {
	return wire.MatchesToken(upgrade, "websocket") && wire.ContainsToken(connection, "upgrade", wire.MatchesToken)
}

func WebSocketHandshakeProtocolRequested(header string, protocol string) bool {
	return wire.ContainsToken(header, protocol, websocketHandshakeExact)
}

func websocketHandshakeSelectProtocol(header string) string {
	protocols := [4]string{"mesh-sync-v1", "daochi-sync-v1", "ksync-sync-v1", "inbe-sync-v1"}
	for _, protocol := range protocols {
		if WebSocketHandshakeProtocolRequested(header, protocol) {
			return protocol
		}
	}
	return ""
}

func WebSocketHandshakeBearerToken(header string) string {
	prefix := "bearer."
	remaining := header
	for {
		part := wire.Cut(remaining, 44)
		token := wire.TrimSpace(part.Before)
		if int64(len(token)) > int64(len(prefix)) && token[:int64(len(prefix))] == prefix {
			return token[int64(len(prefix)):]
		}
		if !part.Found {
			return ""
		}
		remaining = part.After
	}
}

func WebSocketHandshakeValidKey(key string) bool {
	decoded := wire.BinaryCodecDecodeBase64(key, false, true)
	return decoded.Error == "" && decoded.Value.Count == 16
}

// RFC 6455 fixes SHA-1 and the GUID for the WebSocket handshake.
func WebSocketHandshakeAcceptKey(key string) wire.Buffer {
	digest := sha1.Sum([]byte(key + GUID))
	return wire.BufferFromString(base64.StdEncoding.EncodeToString(digest[:]))
}

func WebSocketHandshakeUpgradeReply(key, protocols string) wire.Buffer {
	response := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + string(WebSocketHandshakeAcceptKey(key).Data)
	if protocol := websocketHandshakeSelectProtocol(protocols); protocol != "" {
		response += "\r\nSec-WebSocket-Protocol: " + protocol
	}
	return wire.BufferFromString(response + "\r\n\r\n")
}
