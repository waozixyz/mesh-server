package server

import (
	"mesh/internal/authn"
	"mesh/internal/settings"
)

// Native test fixtures retain their original verifier implementations.
func testVerifier(value any) *authn.Verifier {
	if value == nil {
		return nil
	}
	if verifier, ok := value.(*authn.Verifier); ok {
		return verifier
	}
	return authn.NewVerifier(value.(baselineVerifier).Verify)
}

func NewServer(configuration settings.Config, store *Store, verifier any) *Server {
	return serverNew(configuration, store, testVerifier(verifier), signAccountProof)
}
