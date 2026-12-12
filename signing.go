package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func signingCanonicalMessage(nonce []byte, method string, path string, payload []byte) string {
	return signingCanonicalMessageWithContext("ksync-sync-v1", nonce, method, path, payload)
}

func signingCanonicalMessageWithContext(context string, nonce []byte, method string, path string, payload []byte) string {
	sum := sha256.Sum256(payload)
	message := accountSigningMessageCanonical(context, nonce, strings.ToUpper(method), path, sum)
	return string(message.Data[0:message.Count])

}

func signingSHA256Hex(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:32:32])
}

func signingNodeRequestMessage(context string, nodeID string, timestamp string, nonce string, method string, path string, body []byte) string {
	parts := []string{context, nodeID, timestamp, nonce, strings.ToUpper(method), path, signingSHA256Hex(body), ""}
	return strings.Join(parts, "\n")
}

func signingAppApprovalMessage(context string, appID string, manifestHash string) string {
	parts := []string{context, appID, manifestHash, ""}
	return strings.Join(parts, "\n")
}
