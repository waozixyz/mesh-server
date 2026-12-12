package server

import (
	"context"
	"database/sql"
	"errors"

	"mesh/internal/authn"
	"mesh/internal/date"
	"mesh/internal/dbutil"
)

type AliasResult struct {
	Value string
	Error error
}

type IconResult struct {
	Value int
	Error error
}

func accountProfileAlias(database *sql.DB, ctx context.Context, userID string) AliasResult {
	var result AliasResult
	var alias sql.NullString
	var arguments [1]any
	arguments[0] = userID
	var destinations [1]any
	destinations[0] = &alias
	row := database.QueryRowContext(ctx, "SELECT alias FROM server_users WHERE user_id_hash=?1", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil || !alias.Valid {
		return result
	}
	result.Value = alias.String
	return result
}

func accountProfileSetAlias(database *sql.DB, ctx context.Context, userID string, alias string, missingUser error) error {
	var arguments [3]any
	arguments[0] = userID
	arguments[1] = alias
	arguments[2] = date.CanonicalNow()
	updated := dbutil.Exec(database, ctx, "UPDATE server_users SET alias=?2,last_seen_at=?3 WHERE user_id_hash=?1", arguments[:3:3])
	if updated.Error != nil {
		return updated.Error
	}
	if authn.AccountStateAffected(updated.Value) == 0 {
		return missingUser
	}
	return nil
}

func accountProfileIcon(database *sql.DB, ctx context.Context, userID string) IconResult {
	var result IconResult
	var arguments [1]any
	arguments[0] = userID
	var destinations [1]any
	destinations[0] = &result.Value
	row := database.QueryRowContext(ctx, "SELECT profile_icon FROM server_users WHERE user_id_hash=?1", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		result.Value = 0
	}
	return result
}

func accountProfileSetIcon(database *sql.DB, ctx context.Context, userID string, icon int, missingUser error) error {
	var arguments [3]any
	arguments[0] = userID
	arguments[1] = icon
	arguments[2] = date.CanonicalNow()
	updated := dbutil.Exec(database, ctx, "UPDATE server_users SET profile_icon=?2,last_seen_at=?3 WHERE user_id_hash=?1", arguments[:3:3])
	if updated.Error != nil {
		return updated.Error
	}
	if authn.AccountStateAffected(updated.Value) == 0 {
		return missingUser
	}
	return nil
}
