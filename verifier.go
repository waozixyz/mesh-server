package main

type Verifier struct {
	Verify VerifySignature
}

type VerifierResult struct {
	Value *Verifier
	Error Error
}

var ErrVerifierUnavailable Error

func verifierNew(verify VerifySignature) *Verifier {
	verifier := new(Verifier)
	verifier.Verify = verify
	return verifier
}

func init() {
	ErrVerifierUnavailable = errorsNew("ML-DSA-44 verifier unavailable")
}
