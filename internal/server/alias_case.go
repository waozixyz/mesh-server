package server

import (
	"context"
	"database/sql"
	"errors"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/schema"
	"mesh/internal/wire"
)

type DisplayResult struct {
	Saved bool
	Alias string
	Error error
}

func aliasCaseSaveDisplay(database *sql.DB, ctx context.Context, account string, value string) DisplayResult {
	var result DisplayResult
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if octet > 127 {
			return result
		}
	}
	trimmed := wire.TrimSpace(value)
	display := wire.TrimPrefix(wire.TrimPrefix(trimmed, "@"), "@")
	canonical := protocol.AccountAliasNormalizeAccountAlias(display)
	if canonical == "" {
		return result
	}
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	current := ""
	arguments := [1]any{account}
	destinations := [1]any{&current}
	result.Error = transaction.QueryRowContext(ctx, "SELECT COALESCE(alias,'') FROM server_users WHERE user_id_hash=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil || current == "" || protocol.AccountAliasNormalizeAccountAlias(current) != canonical {
		return result
	}
	values := []any{account, display}
	updated := dbutil.ExecTx(transaction, ctx, "UPDATE server_users SET alias=?2 WHERE user_id_hash=?1", values)
	result.Error = updated.Error
	if result.Error != nil {
		return result
	}
	result.Error = transaction.Commit()
	result.Saved = result.Error == nil
	result.Alias = display
	return result
}

func aliasCaseEnsure(database *sql.DB, ctx context.Context) error {
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	statements := schema.AliasCaseSchemaBuild()
	if statements.Count == 0 {
		return errors.New("could not build alias ownership migration")
	}
	written := dbutil.ExecTx(transaction, ctx, string(statements.Data[0:statements.Count]), nil)
	if written.Error != nil {
		return written.Error
	}
	return transaction.Commit()
}
