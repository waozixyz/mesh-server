package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
)

type Ed25519PublicKey = ed25519.PublicKey

type PrivateKey = ed25519.PrivateKey

type KeyPairResult struct {
	PublicKey  Ed25519PublicKey
	PrivateKey PrivateKey
	Error      Error
}

type RandomSource = io.Reader

func ed25519ReaderRaw() RandomSource {
	return rand.Reader
}

func ed25519GenerateRaw(Source RandomSource) KeyPairResult {
	var result KeyPairResult
	result.PublicKey, result.PrivateKey, result.Error = ed25519.GenerateKey(Source)
	return result
}

func ed25519GenerateKey() KeyPairResult {
	return ed25519GenerateRaw(ed25519ReaderRaw())
}

func ed25519NewKeyFromSeed(seed []byte) PrivateKey {
	return ed25519.NewKeyFromSeed(seed)
}

func ed25519Sign(key PrivateKey, message []byte) []byte {
	return ed25519.Sign(key, message)
}

func ed25519Verify(key Ed25519PublicKey, message []byte, signature []byte) bool {
	return ed25519.Verify(key, message, signature)
}

func ed25519Equal(key Ed25519PublicKey, other Ed25519PublicKey) bool {
	return key.Equal(other)
}
