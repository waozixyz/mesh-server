package peers

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
)

type PeerKeyResult struct {
	Value ed25519.PublicKey
	Found bool
	Error error
}

func PeerTrustPublicKey(database *sql.DB, ctx context.Context, nodeID string) PeerKeyResult {
	var result PeerKeyResult
	var key []byte
	row := database.QueryRowContext(ctx, "SELECT public_key FROM trusted_node_peers WHERE node_id=?1 AND revoked_at=''", nodeID)
	err := row.Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	if len(key) != 32 {
		result.Error = errors.New("stored peer key is invalid")
		return result
	}
	result.Value = ed25519.PublicKey(key)
	result.Found = true
	return result
}
