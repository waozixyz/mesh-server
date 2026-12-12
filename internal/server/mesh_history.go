package server

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"mesh/internal/date"
	"mesh/internal/dbutil"
)

type MeshHistoryRetention struct {
	MaxChanges          int
	MaxTombstones       int
	MaxPeerCursors      int
	CursorExpirySeconds int64
}

type MeshHistoryState struct {
	CompactedThrough          int64
	TombstoneCompactedThrough int64
	SnapshotEpoch             int64
	TombstonesComplete        bool
	Error                     error
}

type MeshHistoryCompactionResult struct {
	CompactedThrough          int64
	TombstoneCompactedThrough int64
	SnapshotEpoch             int64
	TombstonesComplete        bool
	TombstoneLimitExceeded    bool
	Compacted                 bool
	PeerCursorsCompacted      bool
	Error                     error
}

type MeshHistoryExportPlan struct {
	StartSequence int64
	SnapshotEpoch int64
	FullSnapshot  bool
	ResetSnapshot bool
	CursorExpired bool
	PeerEpoch     int64
	Error         error
}

type MeshHistoryPeerCursor struct {
	RawCursor     string
	SnapshotEpoch int64
	Found         bool
	Error         error
}

type MeshHistoryResurrectionResult struct {
	Blocked bool
	Error   error
}

const DefaultMaxMeshHistoryChanges = 65536
const DefaultMaxMeshHistoryTombstones = 65536
const DefaultMaxMeshHistoryPeerCursors = 4096
const DefaultMeshHistoryCursorExpirySeconds = 2592000

var StateSQL = "SELECT compacted_through,tombstone_compacted_through,snapshot_epoch,tombstones_complete FROM server_mesh_history_state WHERE singleton=1"
var ActiveCursorSQL = `SELECT MIN(sequence)
FROM server_mesh_peer_cursors
WHERE updated_at>=?1
  AND snapshot_epoch=?2
  AND sequence>0
`
var PeerCursorSQL = "SELECT cursor,snapshot_epoch FROM server_mesh_peer_cursors WHERE peer_key=?1"
var HardHistorySQL = "SELECT seq-1\nFROM server_mesh_changes\nWHERE seq>?1\nORDER BY seq DESC\nLIMIT 1 OFFSET ?2\n"
var OrphanHistorySQL = `SELECT MAX(c.seq)
FROM server_mesh_changes c
LEFT JOIN server_users u ON u.user_id_hash=c.user_id_hash
WHERE u.user_id_hash IS NULL
`
var MergeTombstonesSQL = `INSERT INTO server_mesh_history_tombstones(
    user_id_hash,collection,record_id,deleted_at,last_seq)
SELECT c.user_id_hash,c.collection,c.record_id,c.deleted_at,c.seq
FROM server_mesh_changes c
JOIN (
    SELECT user_id_hash,collection,record_id,MAX(seq) AS last_seq
    FROM server_mesh_changes
    WHERE op='delete'
    GROUP BY user_id_hash,collection,record_id
) latest ON latest.user_id_hash=c.user_id_hash
    AND latest.collection=c.collection
    AND latest.record_id=c.record_id
    AND latest.last_seq=c.seq
WHERE c.op='delete'
ON CONFLICT(user_id_hash,collection,record_id) DO UPDATE SET
    deleted_at=excluded.deleted_at,
    last_seq=excluded.last_seq
`
var CoalesceRewritesSQL = `DELETE FROM server_mesh_changes
WHERE EXISTS (
    SELECT 1 FROM server_mesh_changes newer
    WHERE newer.user_id_hash=server_mesh_changes.user_id_hash
      AND newer.collection=server_mesh_changes.collection
      AND newer.record_id=server_mesh_changes.record_id
      AND newer.seq>server_mesh_changes.seq
)
`
var DeleteHistorySQL = "DELETE FROM server_mesh_changes WHERE seq<=?1"
var DeleteOrphanHistorySQL = `DELETE FROM server_mesh_changes
WHERE NOT EXISTS (
    SELECT 1 FROM server_users u WHERE u.user_id_hash=server_mesh_changes.user_id_hash
)
`
var DeleteOrphanTombstonesSQL = `DELETE FROM server_mesh_history_tombstones
WHERE NOT EXISTS (
    SELECT 1 FROM server_users u
    WHERE u.user_id_hash=server_mesh_history_tombstones.user_id_hash
)
`
var TombstoneSummarySQL = "SELECT COUNT(*),COALESCE(MAX(last_seq),0) FROM server_mesh_history_tombstones"
var MeshHistoryTombstoneSQL = "SELECT deleted_at FROM server_mesh_history_tombstones WHERE user_id_hash=?1 AND collection=?2 AND record_id=?3"
var UpdateStateSQL = `UPDATE server_mesh_history_state
SET compacted_through=?1,
    tombstone_compacted_through=?2,
    tombstones_complete=?3,
    snapshot_epoch=?4,
    updated_at=?5
WHERE singleton=1
`
var AcknowledgeCursorSQL = `INSERT INTO server_mesh_peer_cursors(peer_key,cursor,sequence,snapshot_epoch,updated_at)
VALUES(?1,?2,?3,?4,?5)
ON CONFLICT(peer_key) DO UPDATE SET
    cursor=excluded.cursor,
    sequence=excluded.sequence,
    snapshot_epoch=excluded.snapshot_epoch,
    updated_at=excluded.updated_at
`
var PeerCursorAnchorSQL = `SELECT updated_at,peer_key
FROM server_mesh_peer_cursors
ORDER BY updated_at DESC,peer_key DESC
LIMIT ?1 OFFSET ?2
`
var DeletePeerCursorsSQL = "DELETE FROM server_mesh_peer_cursors\nWHERE updated_at<?1\n   OR (updated_at=?1 AND peer_key<=?2)\n"
var ErrMeshHistoryCursorExpired error

func meshHistoryLarger(left int64, right int64) int64 {
	if left >= right {
		return left
	}
	return right
}

func meshHistoryNormalizedRetention(retention MeshHistoryRetention) MeshHistoryRetention {
	value := retention
	if value.MaxChanges <= 0 {
		value.MaxChanges = 65536
	}
	if value.MaxTombstones <= 0 {
		value.MaxTombstones = 65536
	}
	if value.MaxPeerCursors <= 0 {
		value.MaxPeerCursors = 4096
	}
	if value.CursorExpirySeconds < 0 {
		value.CursorExpirySeconds = 2592000
	}
	return value
}

func meshHistoryReadState(source *sql.DB, ctx context.Context) MeshHistoryState {
	var result MeshHistoryState
	result.TombstonesComplete = true
	var complete = 0
	destinations := [4]any{&result.CompactedThrough, &result.TombstoneCompactedThrough, &result.SnapshotEpoch, &complete}
	row := source.QueryRowContext(ctx, "SELECT compacted_through,tombstone_compacted_through,snapshot_epoch,tombstones_complete FROM server_mesh_history_state WHERE singleton=1")
	result.Error = row.Scan(destinations[:4:4]...)
	if result.Error != nil {
		return result
	}
	result.TombstonesComplete = complete != 0
	return result
}

func meshHistoryReadStateTx(transaction *sql.Tx, ctx context.Context) MeshHistoryState {
	var result MeshHistoryState
	result.TombstonesComplete = true
	var complete = 0
	destinations := [4]any{&result.CompactedThrough, &result.TombstoneCompactedThrough, &result.SnapshotEpoch, &complete}
	row := transaction.QueryRowContext(ctx, "SELECT compacted_through,tombstone_compacted_through,snapshot_epoch,tombstones_complete FROM server_mesh_history_state WHERE singleton=1")
	result.Error = row.Scan(destinations[:4:4]...)
	if result.Error != nil {
		return result
	}
	result.TombstonesComplete = complete != 0
	return result
}

func meshHistoryActiveCursorCutoff(transaction *sql.Tx, ctx context.Context, retention MeshHistoryRetention, snapshotEpoch int64) (int64, bool, error) {
	expiry := date.CanonicalTimestamp(time.Now().UTC().Add(time.Duration(((0 - retention.CursorExpirySeconds) * 1000000000))))
	arguments := [2]any{expiry, snapshotEpoch}
	var value sql.NullInt64
	destinations := [1]any{&value}
	row := transaction.QueryRowContext(ctx, `SELECT MIN(sequence)
FROM server_mesh_peer_cursors
WHERE updated_at>=?1
  AND snapshot_epoch=?2
  AND sequence>0
`, arguments[:2:2]...)
	err := row.Scan(destinations[:1:1]...)
	if err != nil {
		return 0, false, err
	}
	if !value.Valid {
		return 0, false, nil
	}
	return value.Int64 - 1, true, nil
}

func meshHistoryReadPeerCursorTx(transaction *sql.Tx, ctx context.Context, peerKey string) MeshHistoryPeerCursor {
	var result MeshHistoryPeerCursor
	arguments := [1]any{peerKey}
	var rawCursor sql.NullString
	destinations := [2]any{&rawCursor, &result.SnapshotEpoch}
	row := transaction.QueryRowContext(ctx, "SELECT cursor,snapshot_epoch FROM server_mesh_peer_cursors WHERE peer_key=?1", arguments[:1:1]...)
	err := row.Scan(destinations[:2:2]...)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	result.Error = err
	if result.Error != nil {
		return result
	}
	if !rawCursor.Valid {
		result.Error = errors.New("invalid mesh peer cursor")
		return result
	}
	result.RawCursor = rawCursor.String
	result.Found = true
	return result
}

func meshHistoryHardHistoryCutoff(transaction *sql.Tx, ctx context.Context, floor int64, maxChanges int) (int64, bool, error) {
	arguments := [2]any{floor, int64(maxChanges) - 1}
	var value int64 = 0
	destinations := [1]any{&value}
	row := transaction.QueryRowContext(ctx, "SELECT seq-1\nFROM server_mesh_changes\nWHERE seq>?1\nORDER BY seq DESC\nLIMIT 1 OFFSET ?2\n", arguments[:2:2]...)
	err := row.Scan(destinations[:1:1]...)
	if errors.Is(err, sql.ErrNoRows) {
		return floor, false, nil
	}
	if err != nil {
		return floor, false, err
	}
	return value, true, nil
}

func meshHistoryHasOrphanHistory(transaction *sql.Tx, ctx context.Context) (bool, error) {
	var value sql.NullInt64
	destinations := [1]any{&value}
	historySQL := `SELECT MAX(c.seq)
FROM server_mesh_changes c
LEFT JOIN server_users u ON u.user_id_hash=c.user_id_hash
WHERE u.user_id_hash IS NULL
`
	row := transaction.QueryRowContext(ctx, historySQL)
	err := row.Scan(destinations[:1:1]...)
	if err != nil {
		return false, err
	}
	if !value.Valid {
		return false, nil
	}
	return true, nil
}

func meshHistoryTombstoneSummary(transaction *sql.Tx, ctx context.Context) (int, int64, error) {
	var count = 0
	var lastSequence int64 = 0
	destinations := [2]any{&count, &lastSequence}
	row := transaction.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(MAX(last_seq),0) FROM server_mesh_history_tombstones")
	err := row.Scan(destinations[:2:2]...)
	if err != nil {
		return 0, 0, err
	}
	return count, lastSequence, nil
}

func meshHistoryPeerCursorAnchor(transaction *sql.Tx, ctx context.Context, maxPeerCursors int) (string, string, bool, error) {
	arguments := [2]any{int64(maxPeerCursors), int64(maxPeerCursors)}
	var updatedAt sql.NullString
	var peerKey sql.NullString
	destinations := [2]any{&updatedAt, &peerKey}
	row := transaction.QueryRowContext(ctx, `SELECT updated_at,peer_key
FROM server_mesh_peer_cursors
ORDER BY updated_at DESC,peer_key DESC
LIMIT ?1 OFFSET ?2
`, arguments[:2:2]...)
	err := row.Scan(destinations[:2:2]...)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	if !updatedAt.Valid || !peerKey.Valid {
		return "", "", false, errors.New("invalid mesh peer cursor anchor")
	}
	return updatedAt.String, peerKey.String, true, nil
}

func meshHistorySchemaSQL() string {
	return `CREATE TABLE IF NOT EXISTS server_mesh_history_state (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    compacted_through INTEGER NOT NULL DEFAULT 0,
    tombstone_compacted_through INTEGER NOT NULL DEFAULT 0,
    snapshot_epoch INTEGER NOT NULL DEFAULT 1,
    tombstones_complete INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT OR IGNORE INTO server_mesh_history_state(singleton) VALUES(1);
CREATE TABLE IF NOT EXISTS server_mesh_history_tombstones (
    user_id_hash TEXT NOT NULL,
    collection TEXT NOT NULL,
    record_id TEXT NOT NULL,
    deleted_at TEXT NOT NULL,
    last_seq INTEGER NOT NULL,
    PRIMARY KEY(user_id_hash,collection,record_id)
);
CREATE INDEX IF NOT EXISTS server_mesh_history_tombstone_sequence
    ON server_mesh_history_tombstones(last_seq,user_id_hash,collection,record_id);
CREATE INDEX IF NOT EXISTS server_mesh_changes_record_sequence
    ON server_mesh_changes(user_id_hash,collection,record_id,seq);
CREATE TABLE IF NOT EXISTS server_mesh_peer_cursors (
    peer_key TEXT PRIMARY KEY,
    cursor TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    snapshot_epoch INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS server_mesh_peer_cursor_activity
    ON server_mesh_peer_cursors(updated_at,peer_key);
CREATE TRIGGER IF NOT EXISTS server_mesh_changes_coalesce_record
AFTER INSERT ON server_mesh_changes
BEGIN
    DELETE FROM server_mesh_changes
    WHERE user_id_hash=NEW.user_id_hash
      AND collection=NEW.collection
      AND record_id=NEW.record_id
      AND seq<NEW.seq;
END;
CREATE TRIGGER IF NOT EXISTS server_mesh_changes_preserve_deletion
AFTER INSERT ON server_mesh_changes
WHEN NEW.op='delete'
BEGIN
    INSERT INTO server_mesh_history_tombstones(
        user_id_hash,collection,record_id,deleted_at,last_seq)
    VALUES(NEW.user_id_hash,NEW.collection,NEW.record_id,NEW.deleted_at,NEW.seq)
    ON CONFLICT(user_id_hash,collection,record_id) DO UPDATE SET
        deleted_at=excluded.deleted_at,
        last_seq=excluded.last_seq;
END;
`
}

func meshHistoryCompactMeshHistory(database *sql.DB, ctx context.Context, retention MeshHistoryRetention) MeshHistoryCompactionResult {
	var result MeshHistoryCompactionResult
	result.TombstonesComplete = true
	settings := meshHistoryNormalizedRetention(retention)
	begun := dbutil.Begin(database, ctx, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	state := meshHistoryReadStateTx(transaction, ctx)
	result.Error = state.Error
	if result.Error != nil {
		return result
	}
	activeCutoff, hasActiveCursor, activeError := meshHistoryActiveCursorCutoff(transaction, ctx, settings, state.SnapshotEpoch)
	result.Error = activeError
	if result.Error != nil {
		return result
	}
	mergeSQL := `INSERT INTO server_mesh_history_tombstones(
    user_id_hash,collection,record_id,deleted_at,last_seq)
SELECT c.user_id_hash,c.collection,c.record_id,c.deleted_at,c.seq
FROM server_mesh_changes c
JOIN (
    SELECT user_id_hash,collection,record_id,MAX(seq) AS last_seq
    FROM server_mesh_changes
    WHERE op='delete'
    GROUP BY user_id_hash,collection,record_id
) latest ON latest.user_id_hash=c.user_id_hash
    AND latest.collection=c.collection
    AND latest.record_id=c.record_id
    AND latest.last_seq=c.seq
WHERE c.op='delete'
ON CONFLICT(user_id_hash,collection,record_id) DO UPDATE SET
    deleted_at=excluded.deleted_at,
    last_seq=excluded.last_seq
`
	merged := dbutil.ExecTx(transaction, ctx, mergeSQL, nil)
	result.Error = merged.Error
	if result.Error != nil {
		return result
	}
	coalesceSQL := `DELETE FROM server_mesh_changes
WHERE EXISTS (
    SELECT 1 FROM server_mesh_changes newer
    WHERE newer.user_id_hash=server_mesh_changes.user_id_hash
      AND newer.collection=server_mesh_changes.collection
      AND newer.record_id=server_mesh_changes.record_id
      AND newer.seq>server_mesh_changes.seq
)
`
	coalesced := dbutil.ExecTx(transaction, ctx, coalesceSQL, nil)
	result.Error = coalesced.Error
	if result.Error != nil {
		return result
	}
	coalescedRows := dbutil.RowsAffected(coalesced.Value)
	result.Error = coalescedRows.Error
	if result.Error != nil {
		return result
	}
	compacted := coalescedRows.Value > 0
	hardCutoff, hasHardCutoff, hardError := meshHistoryHardHistoryCutoff(transaction, ctx, state.CompactedThrough, settings.MaxChanges)
	result.Error = hardError
	if result.Error != nil {
		return result
	}
	_, result.Error = meshHistoryHasOrphanHistory(transaction, ctx)
	if result.Error != nil {
		return result
	}
	cutoff := state.CompactedThrough
	if hasActiveCursor {
		cutoff = meshHistoryLarger(cutoff, activeCutoff)
	}
	if hasHardCutoff {
		cutoff = meshHistoryLarger(cutoff, hardCutoff)
	}
	tombstoneCount, tombstoneSequence, tombstoneError := meshHistoryTombstoneSummary(transaction, ctx)
	result.Error = tombstoneError
	if result.Error != nil {
		return result
	}
	tombstoneLimitExceeded := tombstoneCount > settings.MaxTombstones
	cutoffArguments := []any{cutoff}
	deletedHistory := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_mesh_changes WHERE seq<=?1", cutoffArguments)
	result.Error = deletedHistory.Error
	if result.Error != nil {
		return result
	}
	deleteOrphansSQL := `DELETE FROM server_mesh_changes
WHERE NOT EXISTS (
    SELECT 1 FROM server_users u WHERE u.user_id_hash=server_mesh_changes.user_id_hash
)
`
	deletedOrphans := dbutil.ExecTx(transaction, ctx, deleteOrphansSQL, nil)
	result.Error = deletedOrphans.Error
	if result.Error != nil {
		return result
	}
	deleteTombstonesSQL := `DELETE FROM server_mesh_history_tombstones
WHERE NOT EXISTS (
    SELECT 1 FROM server_users u
    WHERE u.user_id_hash=server_mesh_history_tombstones.user_id_hash
)
`
	deletedOrphanTombstones := dbutil.ExecTx(transaction, ctx, deleteTombstonesSQL, nil)
	result.Error = deletedOrphanTombstones.Error
	if result.Error != nil {
		return result
	}
	compacted = compacted || cutoff > state.CompactedThrough
	peerUpdatedAt, peerKey, hasPeerAnchor, peerError := meshHistoryPeerCursorAnchor(transaction, ctx, settings.MaxPeerCursors)
	result.Error = peerError
	if result.Error != nil {
		return result
	}
	if hasPeerAnchor {
		peerArguments := []any{peerUpdatedAt, peerKey}
		deletedPeers := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_mesh_peer_cursors\nWHERE updated_at<?1\n   OR (updated_at=?1 AND peer_key<=?2)\n", peerArguments)
		result.Error = deletedPeers.Error
		if result.Error != nil {
			return result
		}
		result.PeerCursorsCompacted = true
	}
	finalTombstoneCutoff := meshHistoryLarger(state.TombstoneCompactedThrough, tombstoneSequence)
	nextEpoch := state.SnapshotEpoch
	arguments := [5]any{cutoff, finalTombstoneCutoff, true, nextEpoch, date.CanonicalNow()}
	updated := dbutil.ExecTx(transaction, ctx, `UPDATE server_mesh_history_state
SET compacted_through=?1,
    tombstone_compacted_through=?2,
    tombstones_complete=?3,
    snapshot_epoch=?4,
    updated_at=?5
WHERE singleton=1
`, arguments[:5:5])
	result.Error = updated.Error
	if result.Error != nil {
		return result
	}
	result.Error = transaction.Commit()
	if result.Error != nil {
		return result
	}
	result.CompactedThrough = cutoff
	result.TombstoneCompactedThrough = finalTombstoneCutoff
	result.SnapshotEpoch = nextEpoch
	result.TombstonesComplete = true
	result.TombstoneLimitExceeded = tombstoneLimitExceeded
	result.Compacted = compacted
	return result
}

func meshHistoryPlanFromState(state MeshHistoryState, peer MeshHistoryPeerCursor, rawCursor string, protocolVersion int) MeshHistoryExportPlan {
	var result MeshHistoryExportPlan
	if protocolVersion < 1 || protocolVersion > 6 {
		result.Error = errors.New("unsupported mesh protocol version")
		return result
	}
	result.SnapshotEpoch = state.SnapshotEpoch
	result.PeerEpoch = state.SnapshotEpoch
	decoded := meshCursorDecode(rawCursor)
	result.Error = decoded.Error
	if result.Error != nil {
		return result
	}
	epochMismatch := peer.Found && peer.SnapshotEpoch != state.SnapshotEpoch
	if decoded.Value.Seq == 0 {
		if state.CompactedThrough > 0 || epochMismatch || !state.TombstonesComplete {
			result.FullSnapshot = true
			result.ResetSnapshot = true
			result.CursorExpired = state.CompactedThrough > 0 || epochMismatch
			if protocolVersion < 6 {
				result.FullSnapshot = false
				result.ResetSnapshot = false
				result.Error = ErrMeshHistoryCursorExpired
			}
		}
		return result
	}
	if epochMismatch || decoded.Value.Seq <= state.CompactedThrough {
		result.CursorExpired = true
		result.FullSnapshot = true
		result.ResetSnapshot = true
		if protocolVersion < 6 {
			result.FullSnapshot = false
			result.ResetSnapshot = false
			result.Error = ErrMeshHistoryCursorExpired
		}
		return result
	}
	result.StartSequence = decoded.Value.Seq
	return result
}

func meshHistoryPrepareExport(database *sql.DB, ctx context.Context, peerKey string, rawCursor string, protocolVersion int) MeshHistoryExportPlan {
	var result MeshHistoryExportPlan
	if strings.TrimSpace(peerKey) == "" {
		result.Error = errors.New("mesh peer identity is required")
		return result
	}
	begun := dbutil.Begin(database, ctx, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	state := meshHistoryReadStateTx(transaction, ctx)
	if state.Error != nil {
		result.Error = state.Error
		return result
	}
	peer := meshHistoryReadPeerCursorTx(transaction, ctx, peerKey)
	if peer.Error != nil {
		result.Error = peer.Error
		return result
	}
	return meshHistoryPlanFromState(state, peer, rawCursor, protocolVersion)
}

func meshHistoryPrepareExportTx(transaction *sql.Tx, ctx context.Context, peerKey string, rawCursor string, protocolVersion int) MeshHistoryExportPlan {
	var result MeshHistoryExportPlan
	if strings.TrimSpace(peerKey) == "" {
		result.Error = errors.New("mesh peer identity is required")
		return result
	}
	state := meshHistoryReadStateTx(transaction, ctx)
	if state.Error != nil {
		result.Error = state.Error
		return result
	}
	peer := meshHistoryReadPeerCursorTx(transaction, ctx, peerKey)
	if peer.Error != nil {
		result.Error = peer.Error
		return result
	}
	return meshHistoryPlanFromState(state, peer, rawCursor, protocolVersion)
}

func meshHistoryAcknowledgeCursor(database *sql.DB, ctx context.Context, peerKey string, rawCursor string, snapshotEpoch int64) error {
	if strings.TrimSpace(peerKey) == "" {
		return errors.New("mesh peer identity is required")
	}
	if strings.TrimSpace(rawCursor) == "" {
		return nil
	}
	begun := dbutil.Begin(database, ctx, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	state := meshHistoryReadStateTx(transaction, ctx)
	if state.Error != nil {
		return state.Error
	}
	if snapshotEpoch != state.SnapshotEpoch {
		return ErrMeshHistoryCursorExpired
	}
	decoded := meshCursorDecode(rawCursor)
	if decoded.Error != nil {
		return decoded.Error
	}
	if decoded.Value.Seq <= state.CompactedThrough {
		return ErrMeshHistoryCursorExpired
	}
	peer := meshHistoryReadPeerCursorTx(transaction, ctx, peerKey)
	if peer.Error != nil {
		return peer.Error
	}
	if peer.Found {
		previous := meshCursorDecode(peer.RawCursor)
		if previous.Error != nil {
			return previous.Error
		}
		if previous.Value.Seq > decoded.Value.Seq {
			return errors.New("mesh cursor acknowledgment cannot regress")
		}
	}
	cursorArguments := [5]any{peerKey, rawCursor, decoded.Value.Seq, snapshotEpoch, date.CanonicalNow()}
	written := dbutil.ExecTx(transaction, ctx, `INSERT INTO server_mesh_peer_cursors(peer_key,cursor,sequence,snapshot_epoch,updated_at)
VALUES(?1,?2,?3,?4,?5)
ON CONFLICT(peer_key) DO UPDATE SET
    cursor=excluded.cursor,
    sequence=excluded.sequence,
    snapshot_epoch=excluded.snapshot_epoch,
    updated_at=excluded.updated_at
`, cursorArguments[:5:5])
	if written.Error != nil {
		return written.Error
	}
	return transaction.Commit()
}

func meshHistoryResurrectionBlocked(transaction *sql.Tx, ctx context.Context, userID string, collection string, recordID string, updatedAt string) MeshHistoryResurrectionResult {
	var result MeshHistoryResurrectionResult
	arguments := [3]any{userID, collection, recordID}
	var deletedAt sql.NullString
	destinations := [1]any{&deletedAt}
	row := transaction.QueryRowContext(ctx, "SELECT deleted_at FROM server_mesh_history_tombstones WHERE user_id_hash=?1 AND collection=?2 AND record_id=?3", arguments[:3:3]...)
	err := row.Scan(destinations[:1:1]...)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	result.Error = err
	if result.Error != nil {
		return result
	}
	if !deletedAt.Valid {
		result.Error = errors.New("invalid mesh deletion provenance")
		return result
	}
	updated := date.NormalizeTime(updatedAt, "")
	deleted := date.NormalizeTime(deletedAt.String, "")
	result.Blocked = strings.Compare(updated, deleted) <= 0
	return result
}

func meshHistoryLoadState(database *sql.DB, ctx context.Context) MeshHistoryState {
	return meshHistoryReadState(database, ctx)
}

func init() {
	ErrMeshHistoryCursorExpired = errors.New("mesh cursor expired; full snapshot recovery required")
}
