package server

import "mesh/internal/authn"

type MLDSA44KeyPairResult struct {
	PublicKey  []byte
	PrivateKey []byte
	Error      error
}

func mlDsa44NativeAvailable() bool {
	return cgoEnabled
}

func mlDsa44New() authn.VerifierResult {
	if !mlDsa44NativeAvailable() {
		return authn.VerifierResult{Error: authn.ErrVerifierUnavailable}
	}
	return authn.VerifierResult{Value: authn.NewVerifier(mlDsa44Verify)}
}
