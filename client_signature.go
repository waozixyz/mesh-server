package main

func clientSignatureVerify(key []byte, message []byte, proof []byte, now int64) bool {
	if !codecClientProofSize(int64(len(key)), int64(len(proof)), now) {
		return false
	}
	if len(key) == 1312 {
		return mlDsa44Verify(key, message, proof)
	}
	return ed25519Verify(Ed25519PublicKey(key), message, proof)
}
