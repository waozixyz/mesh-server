package authn

import (
	"context"
	"database/sql"
	"errors"
)

type AccountKeyResult struct {
	Value []byte
	Found bool
	Error error
}

func AccountKeysPublicKey(database *sql.DB, ctx context.Context, accountID string) AccountKeyResult {
	var result AccountKeyResult
	var key []byte
	row := database.QueryRowContext(ctx, "SELECT public_key FROM server_users WHERE user_id_hash=?1", accountID)
	err := row.Scan(&key)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	result.Value = key
	result.Found = true
	return result
}
