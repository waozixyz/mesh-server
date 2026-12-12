package main

import (
	"encoding/hex"
	"strconv"
	"strings"
)

type ParsedTimestamp struct {
	Value int64
	Error Error
}

func nodeAuthParseInteger(Value string, Base int, Bits int) ParsedTimestamp {
	var result ParsedTimestamp
	result.Value, result.Error = strconv.ParseInt(Value, Base, Bits)
	return result
}

var NodeRequestContext = "mesh-node-request-v1"
var LegacyNodeRequestContext = "daochi-node-request-v1"

const NodeAuthenticationWindowSeconds = 300

func nodeAuthRandomHex(count int) string {
	bytes := make([]byte, int(count))
	filled := randomFill(bytes)
	if filled.Error != nil {
		panic(filled.Error)
	}
	return hex.EncodeToString(bytes)
}

func nodeAuthSign(nodeID string, key PrivateKey, request *Request, body []byte) {
	timestamp := strconv.FormatInt(int64(timeUnix(timeNow())), 10)
	nonce := nodeAuthRandomHex(16)
	message := signingNodeRequestMessage("mesh-node-request-v1", nodeID, timestamp, nonce, httpMethod(request), urlEscapedPath(httpRequestURL(request)), body)
	signature := ed25519Sign(key, []byte(message))
	encoded := codecEncodeBase64(string(signature), true, false)
	header := httpHeaders(request)
	httpSetHeader(header, "X-Mesh-Node-ID", nodeID)
	httpSetHeader(header, "X-Daochi-Node-ID", nodeID)
	httpSetHeader(header, "X-Mesh-Node-Time", timestamp)
	httpSetHeader(header, "X-Daochi-Node-Time", timestamp)
	httpSetHeader(header, "X-Mesh-Node-Nonce", nonce)
	httpSetHeader(header, "X-Daochi-Node-Nonce", nonce)
	httpSetHeader(header, "X-Mesh-Node-Signature", encoded.Value)
	httpSetHeader(header, "X-Daochi-Node-Signature", encoded.Value)
}

func nodeAuthVerify(database *Database, context Context, request *Request, body []byte) Error {
	header := httpHeaders(request)
	nodeID := strings.TrimSpace(wireHeadersValue(header, "X-Mesh-Node-ID"))
	timestampText := strings.TrimSpace(wireHeadersValue(header, "X-Mesh-Node-Time"))
	nonce := strings.TrimSpace(wireHeadersValue(header, "X-Mesh-Node-Nonce"))
	if !identityValidUserID(nodeID) || nonce == "" || len(nonce) > 128 {
		return errorsNew("invalid node authentication")
	}
	timestamp := nodeAuthParseInteger(timestampText, 10, 64)
	if timestamp.Error != nil {
		return errorsNew("invalid node authentication time")
	}
	now := timeUnix(timeNow())
	if timestamp.Value < now-300 || timestamp.Value > now+300 {
		return errorsNew("expired node authentication")
	}
	peer := peerTrustPublicKey(database, context, nodeID)
	if peer.Error != nil {
		return peer.Error
	}
	if !peer.Found {
		return errorsNew("node is not paired")
	}
	signature := codecDecodeBase64(wireHeadersValue(header, "X-Mesh-Node-Signature"),
		true, false)
	if signature.Error != "" || len(signature.Value) != 64 {
		return errorsNew("invalid node signature")
	}
	message := signingNodeRequestMessage("mesh-node-request-v1", nodeID, timestampText, nonce, httpMethod(request), urlEscapedPath(httpRequestURL(request)), body)
	sigBytes := []byte(signature.Value)
	if !ed25519Verify(peer.Value, []byte(message), sigBytes) && (now > 1826928000 || !ed25519Verify(peer.Value, []byte(signingNodeRequestMessage("daochi-node-request-v1", nodeID, timestampText, nonce, httpMethod(request), urlEscapedPath(httpRequestURL(request)), body)), sigBytes)) {
		return errorsNew("invalid node signature")
	}
	return nodeNonceConsume(database, context, nodeID, nonce, timestamp.Value+300)
}
