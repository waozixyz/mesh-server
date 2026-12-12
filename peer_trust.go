package main

type PeerKeyResult struct {
	Value Ed25519PublicKey
	Found bool
	Error Error
}

func peerTrustPublicKey(database *Database, context Context, nodeID string) PeerKeyResult {
	var result PeerKeyResult
	var key []byte
	row := database.QueryRowContext(context, "SELECT public_key FROM trusted_node_peers WHERE node_id=?1 AND revoked_at=''", nodeID)
	err := row.Scan(&key)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	if len(key) != 32 {
		result.Error = errorsNew("stored peer key is invalid")
		return result
	}
	result.Value = Ed25519PublicKey(key)
	result.Found = true
	return result
}
