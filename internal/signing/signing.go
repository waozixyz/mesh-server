// Package signing builds the exact messages that clients and nodes sign and
// provides signature and MAC helpers.
package signing

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func CanonicalMessage(nonce []byte, method string, path string, payload []byte) string {
	return CanonicalMessageWithContext("ksync-sync-v1", nonce, method, path, payload)
}

func CanonicalMessageWithContext(context string, nonce []byte, method string, path string, payload []byte) string {
	sum := sha256.Sum256(payload)
	message := accountSigningMessageCanonical(context, nonce, strings.ToUpper(method), path, sum)
	return string(message.Data[0:message.Count])
}

func SHA256Hex(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:32:32])
}

func NodeRequestMessage(context string, nodeID string, timestamp string, nonce string, method string, path string, body []byte) string {
	parts := []string{context, nodeID, timestamp, nonce, strings.ToUpper(method), path, SHA256Hex(body), ""}
	return strings.Join(parts, "\n")
}

func AppApprovalMessage(context string, appID string, manifestHash string) string {
	parts := []string{context, appID, manifestHash, ""}
	return strings.Join(parts, "\n")
}
