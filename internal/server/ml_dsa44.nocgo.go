//go:build !cgo

package server

import "mesh/internal/authn"

func mlDsa44Verify(publicKey, message, signature []byte) bool {
	return false
}

func mlDsa44Sign(message, privateKey []byte) PrivateKeySignatureResult {
	return PrivateKeySignatureResult{Error: authn.ErrVerifierUnavailable}
}

func mlDsa44KeyPair() MLDSA44KeyPairResult {
	return MLDSA44KeyPairResult{Error: authn.ErrVerifierUnavailable}
}
