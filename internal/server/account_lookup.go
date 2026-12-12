package server

import (
	"context"
	"database/sql"
	"errors"

	"mesh/internal/protocol"
	"mesh/internal/wire"
)

type AccountResult struct {
	Value string
	Found bool
	Error error
}

func accountLookupValidAliasReference(value string) bool {
	if len(value) < 1 || len(value) > 32 {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if (octet < 97 || octet > 122) && (octet < 48 || octet > 57) && octet != 95 {
			return false
		}
	}
	return true
}

func accountLookupResolve(database *sql.DB, ctx context.Context, reference string) AccountResult {
	var result AccountResult
	reference = protocol.AccountAliasNormalizeAccountAlias(reference)
	var arguments [1]any
	arguments[0] = reference
	var destinations [1]any
	if wire.ValidUserID(reference) {
		result.Value = reference
		var exists = 0
		destinations[0] = &exists
		row := database.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)", arguments[:1:1]...)
		result.Error = row.Scan(destinations[:1:1]...)
		result.Found = exists != 0
		return result
	}
	if !accountLookupValidAliasReference(reference) {
		return result
	}
	destinations[0] = &result.Value
	row := database.QueryRowContext(ctx, "SELECT user_id_hash FROM server_users WHERE alias=?1 COLLATE NOCASE ORDER BY julianday(created_at),rowid LIMIT 1", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	result.Found = true
	return result
}
