package main

import (
	"crypto/hmac"
	"crypto/sha256"
)

type DigestResult struct {
	Value string
	Error string
}

func hmacSha256HMACSHA256(key []byte, message string) DigestResult {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	return DigestResult{Value: string(mac.Sum(nil))}
}
