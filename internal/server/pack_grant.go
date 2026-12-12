package server

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"strconv"
	"strings"

	"mesh/internal/wire"
)

type PackGrant struct {
	Grant     string `json:"grant"`
	ExpiresAt int64  `json:"expires_at"`
	Error     error  `json:"-"`
}

type PackGate struct {
	Gated   bool
	Product string
}

type packGrantBytesResult struct {
	Value []byte
	Error error
}

type packGrantNumber struct {
	Value int64
	Error error
}

func packGrantRawURL() *base64.Encoding {
	return base64.RawURLEncoding
}

func packGrantDecodeRaw(encoding *base64.Encoding, value string) packGrantBytesResult {
	var result packGrantBytesResult
	result.Value, result.Error = encoding.DecodeString(value)
	return result
}

func packGrantParseInteger(value string, base int, bits int) packGrantNumber {
	var result packGrantNumber
	result.Value, result.Error = strconv.ParseInt(value, base, bits)
	return result
}

var GrantPrefix = "mesh-pack-grant-v1"
var LegacyGrantPrefix = "daochi-pack-grant-v1"

const GrantSeconds = 3600

func packGrantPayload(product string, expiresAt int64) string {
	fields := []string{"mesh-pack-grant-v1", product, strconv.FormatInt(int64(expiresAt), 10)}
	return strings.Join(fields, "\n")
}

func packGrantDecode(value string) packGrantBytesResult {
	result := packGrantDecodeRaw(packGrantRawURL(), value)
	if result.Error == nil && packGrantRawURL().EncodeToString(result.Value) != value {
		result.Error = errors.New("non-canonical grant encoding")
	}
	return result
}

func packGrantIssue(signer ed25519.PrivateKey, product string, expiresAt int64, unavailable error) PackGrant {
	var result PackGrant
	if len(signer) != 64 {
		result.Error = unavailable
		return result
	}
	if !wire.ValidNamespace(product) || expiresAt <= 0 {
		result.Error = errors.New("invalid pack grant")
		return result
	}
	payload := []byte(packGrantPayload(product, expiresAt))
	parts := []string{packGrantRawURL().EncodeToString(payload), packGrantRawURL().EncodeToString(ed25519.Sign(signer, payload))}
	result.Grant = strings.Join(parts, ".")
	result.ExpiresAt = expiresAt
	return result
}

func packGrantValid(publicKey ed25519.PublicKey, grant string, product string, now int64) bool {
	if len(publicKey) != 32 || !wire.ValidNamespace(product) {
		return false
	}
	parts := strings.Split(grant, ".")
	if len(parts) != 2 {
		return false
	}
	payload := packGrantDecode(parts[0])
	signature := packGrantDecode(parts[1])
	if payload.Error != nil || signature.Error != nil || len(signature.Value) != 64 {
		return false
	}
	if !ed25519.Verify(publicKey, payload.Value, signature.Value) {
		return false
	}
	fields := strings.Split(string(payload.Value), "\n")
	validPrefix := len(fields) == 3 && (fields[0] == "mesh-pack-grant-v1" || (now <= 1826928000 && fields[0] == "daochi-pack-grant-v1"))
	if !validPrefix || fields[1] != product {
		return false
	}
	expiry := packGrantParseInteger(fields[2], 10, 64)
	if expiry.Error != nil || (strconv.FormatInt(int64(expiry.Value), 10) !=
		fields[2]) {
		return false
	}
	return now < expiry.Value
}

func packGrantFileGate(named FileReadResult) PackGate {
	var result PackGate
	if errors.Is(named.Error, os.ErrNotExist) {
		return result
	}
	result.Gated = true
	if named.Error != nil || len(named.Value) > 256 {
		return result
	}
	product := strings.TrimSpace(string(named.Value))
	if wire.ValidNamespace(product) {
		result.Product = product
	}
	return result
}
