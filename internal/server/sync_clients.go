package server

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"mesh/internal/authn"
	"mesh/internal/date"
	"mesh/internal/dbutil"
)

type LegacyClientsResult struct {
	Value []string
	Error error
}

type LegacyWritePolicyResult struct {
	Required bool
	Epoch    int64
	Error    error
}

type SyncCompactionResult struct {
	Compacted bool
	Through   int64
	Error     error
}

const LegacyWriteWindow = 15552000000000000
const ClientActiveRetention = 7776000000000000

func syncClientsRecordLogin(database *sql.DB, ctx context.Context, userID string, clientID string) error {
	arguments := [3]any{userID, clientID, date.CanonicalNow()}
	written := dbutil.Exec(database, ctx, `
INSERT INTO server_clients(user_id_hash,client_id,last_seen_at,last_login_at)
VALUES(?1,?2,?3,?3)
ON CONFLICT(user_id_hash,client_id) DO UPDATE SET
	last_seen_at=excluded.last_seen_at,
	last_login_at=excluded.last_login_at`, arguments[:3:3])
	return written.Error
}

func syncClientsRecordSync(database *sql.DB, ctx context.Context, userID string, clientID string, sinceVersion int64, serverVersion int64, protocolVersion int, clientClock int64) error {
	arguments := [7]any{userID, clientID, date.CanonicalNow(), sinceVersion, serverVersion, protocolVersion, clientClock}
	written := dbutil.Exec(database, ctx, `
INSERT INTO server_clients(user_id_hash,client_id,last_seen_at,last_sync_at,last_since_server_version,last_seen_server_version,protocol_version,last_client_clock)
VALUES(?1,?2,?3,?3,?4,?5,?6,?7)
ON CONFLICT(user_id_hash,client_id) DO UPDATE SET
	last_seen_at=excluded.last_seen_at,
	last_sync_at=excluded.last_sync_at,
	last_since_server_version=excluded.last_since_server_version,
	last_seen_server_version=excluded.last_seen_server_version,
	protocol_version=excluded.protocol_version,
	last_client_clock=excluded.last_client_clock`, arguments[:7:7])
	return written.Error
}

func syncClientsLegacy(database *sql.DB, ctx context.Context, userID string, minimum int) LegacyClientsResult {
	var result LegacyClientsResult
	arguments := [2]any{userID, minimum}
	queried := dbutil.Query(database, ctx, `
SELECT client_id
FROM server_clients
WHERE user_id_hash=?1 AND protocol_version<?2
ORDER BY last_seen_at DESC,client_id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	values := make([]string, 0)
	for rows.Next() {
		id := ""
		destinations := []any{&id}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		values = append(values, id)
	}
	result.Value = values
	result.Error = rows.Err()
	return result
}

func syncClientsLegacyWritePolicy(database *sql.DB, ctx context.Context, userID string) LegacyWritePolicyResult {
	var result LegacyWritePolicyResult
	cutoff := date.CanonicalTimestamp(time.Now().Add(time.Duration(-15552000000000000)))
	arguments := [3]any{userID, 6, cutoff}
	var latest sql.NullString
	destinations := [1]any{&latest}
	row := database.QueryRowContext(ctx, `
SELECT MAX(last_sync_at)
FROM server_clients
WHERE user_id_hash=?1 AND protocol_version<?2 AND last_sync_at>=?3`, arguments[:3:3]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if result.Error != nil {
		return result
	}
	if !latest.Valid || latest.String == "" {
		return result
	}
	parsed := date.Parse("2006-01-02T15:04:05.000000000Z07:00", latest.String)
	result.Error = parsed.Error
	if result.Error == nil {
		result.Required = true
		result.Epoch = parsed.Value.Unix()
	}
	return result
}

func syncClientsCompacted(database *sql.DB, ctx context.Context, userID string, clientClock int64) SyncCompactionResult {
	var result SyncCompactionResult
	arguments := [1]any{userID}
	var through int64 = 0
	destinations := [1]any{&through}
	row := database.QueryRowContext(ctx, "\nSELECT compacted_through_version\nFROM server_sync_compaction\nWHERE user_id_hash=?1", arguments[:1:1]...)
	result.Error = row.Scan(destinations[:1:1]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		return result
	}
	result.Through = through
	result.Compacted = through > 0 && clientClock < through
	return result
}

func syncClientsCompact(database *sql.DB, ctx context.Context, userID string) error {
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	current := authn.AccountStateCurrentVersionTx(transaction, ctx, userID)
	if current.Error != nil {
		return current.Error
	}
	if current.Value <= 0 {
		return transaction.Commit()
	}
	cutoff := date.CanonicalTimestamp(time.Now().UTC().Add(time.Duration(-7776000000000000)))
	arguments := [2]any{userID, cutoff}
	var floor sql.NullInt64
	destinations := [1]any{&floor}
	row := transaction.QueryRowContext(ctx, `
SELECT MIN(last_client_clock)
FROM server_clients
WHERE user_id_hash=?1
  AND protocol_version>=2
	AND last_client_clock>0
	AND last_seen_at>=?2`, arguments[:2:2]...)
	err := row.Scan(destinations[:1:1]...)
	if err != nil {
		return err
	}
	if !floor.Valid || floor.Int64 <= 0 {
		return transaction.Commit()
	}
	through := floor.Int64
	if through > current.Value {
		through = current.Value
	}
	values := []any{userID, through}
	deleted := dbutil.ExecTx(transaction, ctx, "\nDELETE FROM server_sync_ops\nWHERE user_id_hash=?1 AND server_version<=?2", values)
	if deleted.Error != nil {
		return deleted.Error
	}
	updated := dbutil.ExecTx(transaction, ctx, `
INSERT INTO server_sync_compaction(user_id_hash,compacted_through_version,updated_at)
VALUES(?1,?2,CURRENT_TIMESTAMP)
ON CONFLICT(user_id_hash) DO UPDATE SET
	compacted_through_version=MAX(server_sync_compaction.compacted_through_version,excluded.compacted_through_version),
	updated_at=CURRENT_TIMESTAMP`, values[:2:2])
	if updated.Error != nil {
		return updated.Error
	}
	return transaction.Commit()
}
