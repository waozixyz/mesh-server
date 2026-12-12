package server

import (
	"crypto/ed25519"

	"mesh/internal/wire"
)

func clientSignatureVerify(key []byte, message []byte, proof []byte, now int64) bool {
	if !wire.ClientProofSize(int64(len(key)), int64(len(proof)), now) {
		return false
	}
	if len(key) == 1312 {
		return mlDsa44Verify(key, message, proof)
	}
	return ed25519.Verify(ed25519.PublicKey(key), message, proof)
}
