package main

// Native test fixtures retain their original verifier implementations.
func testVerifier(value any) *Verifier {
	if value == nil {
		return nil
	}
	if verifier, ok := value.(*Verifier); ok {
		return verifier
	}
	return verifierNew(value.(baselineVerifier).Verify)
}

func NewServer(configuration Config, store *Store, verifier any) *Server {
	return serverNew(configuration, store, testVerifier(verifier), signAccountProof)
}
