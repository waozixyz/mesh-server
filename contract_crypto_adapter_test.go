package main

type OQSVerifier struct{}

func (OQSVerifier) Verify(publicKey, message, signature []byte) bool {
	return mlDsa44Verify(publicKey, message, signature)
}

func NewVerifier() (*Verifier, error) {
	result := mlDsa44New()
	return result.Value, result.Error
}

func createVerifier() VerifierResult {
	return mlDsa44New()
}

func signAccountProof(message, privateKey []byte) PrivateKeySignatureResult {
	return mlDsa44Sign(message, privateKey)
}

func signWithPrivateKey(message, privateKey []byte) ([]byte, error) {
	result := mlDsa44Sign(message, privateKey)
	return result.Value, result.Error
}

func generateMLDSA44Keypair() ([]byte, []byte, error) {
	result := mlDsa44KeyPair()
	return result.PublicKey, result.PrivateKey, result.Error
}
