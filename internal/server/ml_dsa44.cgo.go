//go:build cgo

package server

/*
#cgo LDFLAGS: -loqs
#include <oqs/oqs.h>
#include <stdlib.h>
*/
import "C"

import (
	"unsafe"

	"mesh/internal/authn"
	"mesh/internal/wire"
)

func newMLDSA44() *C.OQS_SIG {
	name := C.CString(C.OQS_SIG_alg_ml_dsa_44)
	defer C.free(unsafe.Pointer(name))
	return C.OQS_SIG_new(name)
}

func mlDsa44Verify(publicKey, message, signature []byte) bool {
	if len(publicKey) != wire.MLDSA44PublicKeySize || len(message) == 0 || len(signature) != wire.MLDSA44SignatureSize {
		return false
	}
	sig := newMLDSA44()
	if sig == nil {
		return false
	}
	defer C.OQS_SIG_free(sig)
	if sig.length_public_key != wire.MLDSA44PublicKeySize || sig.length_signature != wire.MLDSA44SignatureSize {
		return false
	}
	return C.OQS_SIG_verify(sig, (*C.uchar)(&message[0]), C.size_t(len(message)), (*C.uchar)(&signature[0]), C.size_t(len(signature)), (*C.uchar)(&publicKey[0])) == C.OQS_SUCCESS
}

func mlDsa44Sign(message, privateKey []byte) PrivateKeySignatureResult {
	failure := PrivateKeySignatureResult{Error: authn.ErrVerifierUnavailable}
	if len(message) == 0 || len(privateKey) != wire.MLDSA44PrivateKeySize {
		return failure
	}
	sig := newMLDSA44()
	if sig == nil {
		return failure
	}
	defer C.OQS_SIG_free(sig)
	if sig.length_secret_key != wire.MLDSA44PrivateKeySize || sig.length_signature > wire.MLDSA44SignatureSize {
		return failure
	}
	signature := make([]byte, wire.MLDSA44SignatureSize)
	length := C.size_t(len(signature))
	status := C.OQS_SIG_sign(sig, (*C.uchar)(&signature[0]), &length, (*C.uchar)(&message[0]), C.size_t(len(message)), (*C.uchar)(&privateKey[0]))
	if status != C.OQS_SUCCESS || length != wire.MLDSA44SignatureSize {
		return failure
	}
	return PrivateKeySignatureResult{Value: signature}
}

func mlDsa44KeyPair() MLDSA44KeyPairResult {
	failure := MLDSA44KeyPairResult{Error: authn.ErrVerifierUnavailable}
	sig := newMLDSA44()
	if sig == nil {
		return failure
	}
	defer C.OQS_SIG_free(sig)
	if sig.length_public_key != wire.MLDSA44PublicKeySize || sig.length_secret_key != wire.MLDSA44PrivateKeySize {
		return failure
	}
	public := make([]byte, wire.MLDSA44PublicKeySize)
	private := make([]byte, wire.MLDSA44PrivateKeySize)
	if C.OQS_SIG_keypair(sig, (*C.uchar)(&public[0]), (*C.uchar)(&private[0])) != C.OQS_SUCCESS {
		return failure
	}
	return MLDSA44KeyPairResult{PublicKey: public, PrivateKey: private}
}
