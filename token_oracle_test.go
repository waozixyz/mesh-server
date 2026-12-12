package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"hash"
	"regexp"
	"strconv"
	"strings"
)

type TokenOracleHash = hash.Hash

type TokenOracleFactory func() TokenOracleHash

type TokenOracleEncoding = base64.Encoding

type TokenOraclePattern = regexp.Regexp

type TokenOracleBytes struct {
	Value []byte
	Error Error
}

type TokenOracleWrite struct {
	Count int
	Error Error
}

type TokenOracleInteger struct {
	Value int64
	Error Error
}

func tokenOracleTestWriteRaw(Digest TokenOracleHash, Value []byte) TokenOracleWrite {
	var result TokenOracleWrite
	result.Count, result.Error = Digest.Write(Value)
	return result
}

func tokenOracleTestRawURLRaw() *TokenOracleEncoding {
	return base64.RawURLEncoding
}

func tokenOracleTestDecodeRaw(Encoding *TokenOracleEncoding, Value string) TokenOracleBytes {
	var result TokenOracleBytes
	result.Value, result.Error = Encoding.DecodeString(Value)
	return result
}

func tokenOracleTestParseIntegerRaw(Value string, Base int, Width int) TokenOracleInteger {
	var result TokenOracleInteger
	result.Value, result.Error = strconv.ParseInt(Value, Base, Width)
	return result
}

func tokenOracleTestNewHash() TokenOracleHash {
	return sha256.New()
}

func tokenOracleTestMAC(secret []byte, payload []byte) []byte {
	digest := hmac.New(tokenOracleTestNewHash, secret)
	tokenOracleTestWriteRaw(digest, payload)
	var prefix []byte
	return digest.Sum(prefix)
}

func tokenOracleTestIssue(secret []byte, payload string) string {
	bytes := []byte(payload)
	encoding := tokenOracleTestRawURLRaw()
	var value_0 [2]string
	value_0[0] = encoding.EncodeToString(bytes)
	value_0[1] = encoding.EncodeToString(tokenOracleTestMAC(secret, bytes))
	parts := value_0
	return strings.Join(parts[:2:2], ".")
}

func tokenOracleTestVerify(secret []byte, value string, now int64) AuthTokenResult {
	var result AuthTokenResult
	parts := strings.Split(value, ".")
	if len(parts) != 2 || len(secret) == 0 {
		result.Error = "invalid token"
		return result
	}
	encoding := tokenOracleTestRawURLRaw()
	payload := tokenOracleTestDecodeRaw(encoding, parts[0])
	if payload.Error != nil {
		result.Error = "invalid token payload"
		return result
	}
	signature := tokenOracleTestDecodeRaw(encoding, parts[1])
	if signature.Error != nil || !hmac.Equal(signature.Value, tokenOracleTestMAC(secret, payload.Value)) {
		result.Error = "invalid token signature"
		return result
	}
	fields := strings.Split(string(payload.Value), "\n")
	if len(fields) < 4 || fields[0] != "v1" || !regexp.MustCompile("^[0-9a-f]{64}$").
		MatchString(fields[1]) {
		result.Error = "invalid token payload"
		return result
	}
	expires := tokenOracleTestParseIntegerRaw(fields[2], 10, 64)
	if expires.Error != nil || now > expires.Value {
		result.Error = "token expired"
		return result
	}
	result.Value = fields[1]
	return result
}
