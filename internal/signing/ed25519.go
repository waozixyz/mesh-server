package signing

import (
	"crypto/ed25519"
	"crypto/rand"
)

type KeyPairResult struct {
	PublicKey  ed25519.PublicKey
	PrivateKey ed25519.PrivateKey
	Error      error
}

func Ed25519GenerateKey() KeyPairResult {
	var result KeyPairResult
	result.PublicKey, result.PrivateKey, result.Error = ed25519.GenerateKey(rand.Reader)
	return result
}
