package main

import (
	"crypto/sha1"
	"encoding/base64"
)

var GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

func websocketHandshakeExact(value string, token string) bool {
	return value == token
}

func websocketHandshakeUpgradeRequested(upgrade string, connection string) bool {
	return wireTextMatchesToken(upgrade, "websocket") && wireTextContainsToken(connection, "upgrade", wireTextMatchesToken)

}

func websocketHandshakeProtocolRequested(header string, protocol string) bool {
	return wireTextContainsToken(header, protocol, websocketHandshakeExact)
}

func websocketHandshakeSelectProtocol(header string) string {
	protocols := [4]string{"mesh-sync-v1", "daochi-sync-v1", "ksync-sync-v1", "inbe-sync-v1"}
	for _, protocol := range protocols {
		if websocketHandshakeProtocolRequested(header, protocol) {
			return protocol
		}
	}
	return ""
}

func websocketHandshakeBearerToken(header string) string {
	prefix := "bearer."
	remaining := header
	for {
		part := wireTextCut(remaining, 44)
		token := wireTextTrimSpace(part.Before)
		if int64(len(token)) > int64(len(prefix)) && token[:int64(len(prefix))] == prefix {
			return token[int64(len(prefix)):]
		}
		if !part.Found {
			return ""
		}
		remaining = part.After
	}
}

func websocketHandshakeValidKey(key string) bool {
	decoded := binaryCodecDecodeBase64(key, false, true)
	return decoded.Error == "" && decoded.Value.Count == 16

}

// RFC 6455 fixes SHA-1 and the GUID for the WebSocket handshake.
func websocketHandshakeAcceptKey(key string) byteBuffer {
	digest := sha1.Sum([]byte(key + GUID))
	return bufferFromString(base64.StdEncoding.EncodeToString(digest[:]))
}

func websocketHandshakeUpgradeReply(key, protocols string) byteBuffer {
	response := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + string(websocketHandshakeAcceptKey(key).Data)
	if protocol := websocketHandshakeSelectProtocol(protocols); protocol != "" {
		response += "\r\nSec-WebSocket-Protocol: " + protocol
	}
	return bufferFromString(response + "\r\n\r\n")
}
