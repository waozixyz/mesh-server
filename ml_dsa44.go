package main

type MLDSA44KeyPairResult struct {
	PublicKey  []byte
	PrivateKey []byte
	Error      Error
}

func mlDsa44NativeAvailable() bool {
	return cgoEnabled
}

func mlDsa44New() VerifierResult {
	if !mlDsa44NativeAvailable() {
		return VerifierResult{Error: ErrVerifierUnavailable}
	}
	return VerifierResult{Value: verifierNew(mlDsa44Verify)}
}
