package main

var errTokenIssuerReadOnly Error
var errPaymentUnavailable Error

func init() {
	errTokenIssuerReadOnly = errorsNew("token issuer private key unavailable")
}

func init() {
	errPaymentUnavailable = errorsNew("payment verifier unavailable")
}
