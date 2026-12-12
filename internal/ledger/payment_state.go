package ledger

import "errors"

var ErrTokenIssuerReadOnly error
var ErrPaymentUnavailable error

func init() {
	ErrTokenIssuerReadOnly = errors.New("token issuer private key unavailable")
}

func init() {
	ErrPaymentUnavailable = errors.New("payment verifier unavailable")
}
