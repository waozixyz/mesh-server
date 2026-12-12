package authn

import "errors"

type Verifier struct {
	Verify VerifySignature
}

type VerifierResult struct {
	Value *Verifier
	Error error
}

var ErrVerifierUnavailable error

func NewVerifier(verify VerifySignature) *Verifier {
	verifier := new(Verifier)
	verifier.Verify = verify
	return verifier
}

func init() {
	ErrVerifierUnavailable = errors.New("ML-DSA-44 verifier unavailable")
}
