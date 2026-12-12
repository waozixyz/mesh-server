// Package peers authenticates requests between trusted nodes and describes peer
// capabilities.
package peers

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mesh/internal/signing"
	"mesh/internal/wire"
)

type ParsedTimestamp struct {
	Value int64
	Error error
}

func parseInteger(value string, base int, bits int) ParsedTimestamp {
	var result ParsedTimestamp
	result.Value, result.Error = strconv.ParseInt(value, base, bits)
	return result
}

var NodeRequestContext = "mesh-node-request-v1"
var LegacyNodeRequestContext = "daochi-node-request-v1"

const NodeAuthenticationWindowSeconds = 300

func RandomHex(count int) string {
	bytes := make([]byte, int(count))
	filled := signing.RandomFill(bytes)
	if filled.Error != nil {
		panic(filled.Error)
	}
	return hex.EncodeToString(bytes)
}

func Sign(nodeID string, key ed25519.PrivateKey, request *http.Request, body []byte) {
	timestamp := strconv.FormatInt(int64(time.Now().Unix()), 10)
	nonce := RandomHex(16)
	message := signing.NodeRequestMessage("mesh-node-request-v1", nodeID, timestamp, nonce, request.Method, request.URL.EscapedPath(), body)
	signature := ed25519.Sign(key, []byte(message))
	encoded := wire.EncodeBase64(string(signature), true, false)
	header := request.Header
	header.Set("X-Mesh-Node-ID", nodeID)
	header.Set("X-Daochi-Node-ID", nodeID)
	header.Set("X-Mesh-Node-Time", timestamp)
	header.Set("X-Daochi-Node-Time", timestamp)
	header.Set("X-Mesh-Node-Nonce", nonce)
	header.Set("X-Daochi-Node-Nonce", nonce)
	header.Set("X-Mesh-Node-Signature", encoded.Value)
	header.Set("X-Daochi-Node-Signature", encoded.Value)
}

func Verify(database *sql.DB, ctx context.Context, request *http.Request, body []byte) error {
	header := request.Header
	nodeID := strings.TrimSpace(wire.HeaderValue(header, "X-Mesh-Node-ID"))
	timestampText := strings.TrimSpace(wire.HeaderValue(header, "X-Mesh-Node-Time"))
	nonce := strings.TrimSpace(wire.HeaderValue(header, "X-Mesh-Node-Nonce"))
	if !wire.ValidUserID(nodeID) || nonce == "" || len(nonce) > 128 {
		return errors.New("invalid node authentication")
	}
	timestamp := parseInteger(timestampText, 10, 64)
	if timestamp.Error != nil {
		return errors.New("invalid node authentication time")
	}
	now := time.Now().Unix()
	if timestamp.Value < now-300 || timestamp.Value > now+300 {
		return errors.New("expired node authentication")
	}
	peer := PeerTrustPublicKey(database, ctx, nodeID)
	if peer.Error != nil {
		return peer.Error
	}
	if !peer.Found {
		return errors.New("node is not paired")
	}
	signature := wire.DecodeBase64(wire.HeaderValue(header, "X-Mesh-Node-Signature"),
		true, false)
	if signature.Error != "" || len(signature.Value) != 64 {
		return errors.New("invalid node signature")
	}
	message := signing.NodeRequestMessage("mesh-node-request-v1", nodeID, timestampText, nonce, request.Method, request.URL.EscapedPath(), body)
	sigBytes := []byte(signature.Value)
	if !ed25519.Verify(peer.Value, []byte(message), sigBytes) && (now > 1826928000 || !ed25519.Verify(peer.Value, []byte(signing.NodeRequestMessage("daochi-node-request-v1", nodeID, timestampText, nonce, request.Method, request.URL.EscapedPath(), body)), sigBytes)) {
		return errors.New("invalid node signature")
	}
	return NodeNonceConsume(database, ctx, nodeID, nonce, timestamp.Value+300)
}
