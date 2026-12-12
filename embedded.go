package main

type EmbeddedCore struct {
	Server *Server
	Store  *Store
}

type EmbeddedCoreResult struct {
	Value EmbeddedCore
	Error Error
}

func embeddedOpen(config Config) EmbeddedCoreResult {
	var result EmbeddedCoreResult
	privateKey := []byte(config.NodeIdentityPrivateKey)
	if len(config.TokenSecret) < 32 || len(privateKey) != 64 || config.MaxBodyBytes < 1 || config.DBPath == "" {
		result.Error = errorsNew("invalid embedded node configuration")
		return result
	}
	opened := storeOpen(config.DBPath)
	if opened.Error != nil {
		result.Error = opened.Error
		return result
	}
	verifier := mlDsa44New()
	if verifier.Error != nil {
		storeClose(opened.Value)
		result.Error = verifier.Error
		return result
	}
	result.Value.Store = opened.Value
	result.Value.Server = serverNew(config, opened.Value, verifier.Value, mlDsa44Sign)
	return result
}

func embeddedClose(core EmbeddedCore) Error {
	return storeClose(core.Store)
}

func embeddedAllowedPath(path string) bool {
	return embeddedRoutesAllowed(path)
}
