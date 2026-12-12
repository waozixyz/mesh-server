package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/date"
	"mesh/internal/dbutil"
)

type SnapshotWriteResult struct {
	Applied int
	Error   error
}

func socialCacheUpsert(transaction *sql.Tx, ctx context.Context, userID string, item SocialSnapshot) SnapshotWriteResult {
	var result SnapshotWriteResult
	kind := strings.TrimSpace(item.Kind)
	payload := []byte(item.JSON)
	if kind == "" || len(kind) > 96 {
		result.Error = errors.New("invalid social_cache kind")
		return result
	}
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	if !json.Valid(payload) {
		result.Error = errors.New("invalid social_cache json")
		return result
	}
	var same = 0
	var arguments [3]any
	arguments[0] = userID
	arguments[1] = kind
	arguments[2] = string(payload)
	var destinations [1]any
	destinations[0] = &same
	row := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_social_snapshots WHERE user_id_hash=?1 AND kind=?2 AND json=?3)", arguments[:3:3]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if result.Error != nil || same != 0 {
		return result
	}
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	var values [5]any
	values[0] = userID
	values[1] = kind
	values[2] = string(payload)
	values[3] = date.NormalizeTime(item.UpdatedAt, "")
	values[4] = version.Value
	written := dbutil.ExecTx(transaction, ctx, `
INSERT INTO server_social_snapshots(user_id_hash,kind,json,updated_at,server_version)
VALUES(?1,?2,?3,?4,?5)
ON CONFLICT(user_id_hash,kind) DO UPDATE SET
	json=excluded.json,
	updated_at=excluded.updated_at,
	server_version=excluded.server_version
WHERE excluded.json != server_social_snapshots.json`, values[:5:5])
	result.Error = written.Error
	if result.Error == nil {
		result.Applied = authn.AccountStateAffected(written.Value)
	}
	return result
}

func socialCacheSet(database *sql.DB, ctx context.Context, userID string, kind string, payload []byte) SnapshotWriteResult {
	var result SnapshotWriteResult
	started := dbutil.Begin(database, ctx, nil)
	result.Error = started.Error
	if result.Error != nil {
		return result
	}
	transaction := started.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	var item SocialSnapshot
	item.Kind = kind
	item.JSON = json.RawMessage(payload)
	written := socialCacheUpsert(transaction, ctx, userID, item)
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	result.Error = transaction.Commit()
	if result.Error == nil {
		result.Applied = written.Applied
	}
	return result
}
