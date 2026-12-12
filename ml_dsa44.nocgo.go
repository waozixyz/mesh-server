//go:build !cgo

package main

func mlDsa44Verify(publicKey, message, signature []byte) bool {
	return false
}

func mlDsa44Sign(message, privateKey []byte) PrivateKeySignatureResult {
	return PrivateKeySignatureResult{Error: ErrVerifierUnavailable}
}

func mlDsa44KeyPair() MLDSA44KeyPairResult {
	return MLDSA44KeyPairResult{Error: ErrVerifierUnavailable}
}
