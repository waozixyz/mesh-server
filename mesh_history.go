package main

import (
	"database/sql"
	"strings"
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
	Error                     Error
}

type MeshHistoryCompactionResult struct {
	CompactedThrough          int64
	TombstoneCompactedThrough int64
	SnapshotEpoch             int64
	TombstonesComplete        bool
	TombstoneLimitExceeded    bool
	Compacted                 bool
	PeerCursorsCompacted      bool
	Error                     Error
}

type MeshHistoryExportPlan struct {
	StartSequence int64
	SnapshotEpoch int64
	FullSnapshot  bool
	ResetSnapshot bool
	CursorExpired bool
	PeerEpoch     int64
	Error         Error
}

type MeshHistoryPeerCursor struct {
	RawCursor     string
	SnapshotEpoch int64
	Found         bool
	Error         Error
}

type MeshHistoryResurrectionResult struct {
	Blocked bool
	Error   Error
}

type NullableInteger = sql.NullInt64

type ResultOfInt64BoolError struct {
	Value0 int64
	Value1 bool
	Value2 Error
}

type ResultOfBoolError struct {
	Value0 bool
	Value1 Error
}

type ResultOfIntInt64Error struct {
	Value0 int
	Value1 int64
	Value2 Error
}

type ResultOfStringStringBoolError struct {
	Value0 string
	Value1 string
	Value2 bool
	Value3 Error
}

func meshHistoryNullableIntegerValid(Value NullableInteger) bool {
	return Value.Valid
}

func meshHistoryNullableIntegerValue(Value NullableInteger) int64 {
	return Value.Int64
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
var ErrMeshHistoryCursorExpired Error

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

func meshHistoryReadState(source *Database, context Context) MeshHistoryState {
	var result MeshHistoryState
	result.TombstonesComplete = true
	var complete = 0
	destinations := [4]any{&result.CompactedThrough, &result.TombstoneCompactedThrough, &result.SnapshotEpoch, &complete}
	value_2 := "SELECT compacted_through,tombstone_compacted_through,snapshot_epoch,tombstones_complete FROM server_mesh_history_state WHERE singleton=1"
	row := sqlQueryRow(source, context, value_2, nil)
	result.Error = sqlScanRow(row, destinations[:4:4])
	if result.Error != nil {
		return result
	}
	result.TombstonesComplete = complete != 0
	return result
}

func meshHistoryReadStateTx(transaction *SQLTransaction, context Context) MeshHistoryState {
	var result MeshHistoryState
	result.TombstonesComplete = true
	var complete = 0
	destinations := [4]any{&result.CompactedThrough, &result.TombstoneCompactedThrough, &result.SnapshotEpoch, &complete}
	value_2 := "SELECT compacted_through,tombstone_compacted_through,snapshot_epoch,tombstones_complete FROM server_mesh_history_state WHERE singleton=1"
	row := sqlQueryRowTx(transaction, context, value_2, nil)
	result.Error = sqlScanRow(row, destinations[:4:4])
	if result.Error != nil {
		return result
	}
	result.TombstonesComplete = complete != 0
	return result
}

func meshHistoryActiveCursorCutoff(transaction *SQLTransaction, context Context, retention MeshHistoryRetention, snapshotEpoch int64) ResultOfInt64BoolError {
	expiry := timestampCanonicalTimestamp(timeAdd(timeUTC(timeNow()), Duration(((0 - retention.CursorExpirySeconds) * 1000000000))))
	arguments := [2]any{expiry, snapshotEpoch}
	var value NullableInteger
	destinations := [1]any{&value}
	row := sqlQueryRowTx(transaction, context, `SELECT MIN(sequence)
FROM server_mesh_peer_cursors
WHERE updated_at>=?1
  AND snapshot_epoch=?2
  AND sequence>0
`, arguments[:2:2])
	err := sqlScanRow(row, destinations[:1:1])
	if err != nil {
		return ResultOfInt64BoolError{Value0: 0, Value1: false, Value2: err}
	}
	if !meshHistoryNullableIntegerValid(value) {
		return ResultOfInt64BoolError{Value0: 0, Value1: false, Value2: nil}
	}
	var value_7 ResultOfInt64BoolError
	value_7.Value0 = meshHistoryNullableIntegerValue(value) - 1
	value_7.Value1 = true
	value_7.Value2 = nil
	return value_7
}

func meshHistoryReadPeerCursorTx(transaction *SQLTransaction, context Context, peerKey string) MeshHistoryPeerCursor {
	var result MeshHistoryPeerCursor
	arguments := [1]any{peerKey}
	var rawCursor NullString
	destinations := [2]any{&rawCursor, &result.SnapshotEpoch}
	row := sqlQueryRowTx(transaction, context, "SELECT cursor,snapshot_epoch FROM server_mesh_peer_cursors WHERE peer_key=?1", arguments[:1:1])
	err := sqlScanRow(row, destinations[:2:2])
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	result.Error = err
	if result.Error != nil {
		return result
	}
	if !sqlNullStringValid(rawCursor) {
		result.Error = errorsNew("invalid mesh peer cursor")
		return result
	}
	result.RawCursor = sqlNullStringValue(rawCursor)
	result.Found = true
	return result
}

func meshHistoryHardHistoryCutoff(transaction *SQLTransaction, context Context, floor int64, maxChanges int) ResultOfInt64BoolError {
	arguments := [2]any{floor, int64(maxChanges) - 1}
	var value int64 = 0
	destinations := [1]any{&value}
	row := sqlQueryRowTx(transaction, context, "SELECT seq-1\nFROM server_mesh_changes\nWHERE seq>?1\nORDER BY seq DESC\nLIMIT 1 OFFSET ?2\n", arguments[:2:2])
	err := sqlScanRow(row, destinations[:1:1])
	if errorsIs(err, sqlNoRows()) {
		return ResultOfInt64BoolError{Value0: floor, Value1: false, Value2: nil}
	}
	if err != nil {
		return ResultOfInt64BoolError{Value0: floor, Value1: false, Value2: err}
	}
	return ResultOfInt64BoolError{Value0: value, Value1: true, Value2: nil}
}

func meshHistoryHasOrphanHistory(transaction *SQLTransaction, context Context) ResultOfBoolError {
	var value NullableInteger
	destinations := [1]any{&value}
	value_3 := `SELECT MAX(c.seq)
FROM server_mesh_changes c
LEFT JOIN server_users u ON u.user_id_hash=c.user_id_hash
WHERE u.user_id_hash IS NULL
`
	row := sqlQueryRowTx(transaction, context, value_3, nil)
	err := sqlScanRow(row, destinations[:1:1])
	if err != nil {
		return ResultOfBoolError{Value0: false, Value1: err}
	}
	if !meshHistoryNullableIntegerValid(value) {
		return ResultOfBoolError{Value0: false, Value1: nil}
	}
	return ResultOfBoolError{Value0: true, Value1: nil}
}

func meshHistoryTombstoneSummary(transaction *SQLTransaction, context Context) ResultOfIntInt64Error {
	var count = 0
	var lastSequence int64 = 0
	destinations := [2]any{&count, &lastSequence}
	row := sqlQueryRowTx(transaction, context, "SELECT COUNT(*),COALESCE(MAX(last_seq),0) FROM server_mesh_history_tombstones", nil)
	err := sqlScanRow(row, destinations[:2:2])
	if err != nil {
		return ResultOfIntInt64Error{Value0: 0, Value1: 0, Value2: err}
	}
	return ResultOfIntInt64Error{Value0: count, Value1: lastSequence, Value2: nil}
}

func meshHistoryPeerCursorAnchor(transaction *SQLTransaction, context Context, maxPeerCursors int) ResultOfStringStringBoolError {
	arguments := [2]any{int64(maxPeerCursors), int64(maxPeerCursors)}
	var updatedAt NullString
	var peerKey NullString
	destinations := [2]any{&updatedAt, &peerKey}
	row := sqlQueryRowTx(transaction, context, `SELECT updated_at,peer_key
FROM server_mesh_peer_cursors
ORDER BY updated_at DESC,peer_key DESC
LIMIT ?1 OFFSET ?2
`, arguments[:2:2])
	err := sqlScanRow(row, destinations[:2:2])
	if errorsIs(err, sqlNoRows()) {
		return ResultOfStringStringBoolError{Value0: "", Value1: "", Value2: false, Value3: nil}
	}
	if err != nil {
		return ResultOfStringStringBoolError{Value0: "", Value1: "", Value2: false, Value3: err}
	}
	if !sqlNullStringValid(updatedAt) || !sqlNullStringValid(peerKey) {
		var value_10 ResultOfStringStringBoolError
		value_10.Value0 = ""
		value_10.Value1 = ""
		value_10.Value2 = false
		value_10.Value3 = errorsNew("invalid mesh peer cursor anchor")
		return value_10
	}
	var value_12 ResultOfStringStringBoolError
	value_12.Value0 = sqlNullStringValue(updatedAt)
	value_12.Value1 = sqlNullStringValue(peerKey)
	value_12.Value2 = true
	value_12.Value3 = nil
	return value_12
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

func meshHistoryCompactMeshHistory(database *Database, context Context, retention MeshHistoryRetention) MeshHistoryCompactionResult {
	var result MeshHistoryCompactionResult
	result.TombstonesComplete = true
	settings := meshHistoryNormalizedRetention(retention)
	begun := sqlBegin(database, context, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	state := meshHistoryReadStateTx(transaction, context)
	result.Error = state.Error
	if result.Error != nil {
		return result
	}
	results_1_ := meshHistoryActiveCursorCutoff(transaction, context, settings, state.SnapshotEpoch)
	activeCutoff := results_1_.Value0
	hasActiveCursor := results_1_.Value1
	activeError := results_1_.Value2
	result.Error = activeError
	if result.Error != nil {
		return result
	}
	value_8 := `INSERT INTO server_mesh_history_tombstones(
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
	merged := sqlExecTx(transaction, context, value_8, nil)
	result.Error = merged.Error
	if result.Error != nil {
		return result
	}
	value_11 := `DELETE FROM server_mesh_changes
WHERE EXISTS (
    SELECT 1 FROM server_mesh_changes newer
    WHERE newer.user_id_hash=server_mesh_changes.user_id_hash
      AND newer.collection=server_mesh_changes.collection
      AND newer.record_id=server_mesh_changes.record_id
      AND newer.seq>server_mesh_changes.seq
)
`
	coalesced := sqlExecTx(transaction, context, value_11, nil)
	result.Error = coalesced.Error
	if result.Error != nil {
		return result
	}
	coalescedRows := sqlRowsAffected(coalesced.Value)
	result.Error = coalescedRows.Error
	if result.Error != nil {
		return result
	}
	compacted := coalescedRows.Value > 0
	results_2_ := meshHistoryHardHistoryCutoff(transaction, context, state.CompactedThrough, settings.MaxChanges)
	hardCutoff := results_2_.Value0
	hasHardCutoff := results_2_.Value1
	hardError := results_2_.Value2
	result.Error = hardError
	if result.Error != nil {
		return result
	}
	results_3_ := meshHistoryHasOrphanHistory(transaction, context)
	hasOrphans := results_3_.Value0
	_ = hasOrphans
	orphanError := results_3_.Value1
	result.Error = orphanError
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
	results_4_ := meshHistoryTombstoneSummary(transaction, context)
	tombstoneCount := results_4_.Value0
	tombstoneSequence := results_4_.Value1
	tombstoneError := results_4_.Value2
	result.Error = tombstoneError
	if result.Error != nil {
		return result
	}
	tombstoneLimitExceeded := tombstoneCount > settings.MaxTombstones
	cutoffArguments := []any{cutoff}
	deletedHistory := sqlExecTx(transaction, context, "DELETE FROM server_mesh_changes WHERE seq<=?1", cutoffArguments)
	result.Error = deletedHistory.Error
	if result.Error != nil {
		return result
	}
	value_20 := `DELETE FROM server_mesh_changes
WHERE NOT EXISTS (
    SELECT 1 FROM server_users u WHERE u.user_id_hash=server_mesh_changes.user_id_hash
)
`
	deletedOrphans := sqlExecTx(transaction, context, value_20, nil)
	result.Error = deletedOrphans.Error
	if result.Error != nil {
		return result
	}
	value_23 := `DELETE FROM server_mesh_history_tombstones
WHERE NOT EXISTS (
    SELECT 1 FROM server_users u
    WHERE u.user_id_hash=server_mesh_history_tombstones.user_id_hash
)
`
	deletedOrphanTombstones := sqlExecTx(transaction, context, value_23, nil)
	result.Error = deletedOrphanTombstones.Error
	if result.Error != nil {
		return result
	}
	compacted = compacted || cutoff > state.CompactedThrough
	results_5_ := meshHistoryPeerCursorAnchor(transaction, context, settings.MaxPeerCursors)
	peerUpdatedAt := results_5_.Value0
	peerKey := results_5_.Value1
	hasPeerAnchor := results_5_.Value2
	peerError := results_5_.Value3
	result.Error = peerError
	if result.Error != nil {
		return result
	}
	if hasPeerAnchor {
		peerArguments := []any{peerUpdatedAt, peerKey}
		deletedPeers := sqlExecTx(transaction, context, "DELETE FROM server_mesh_peer_cursors\nWHERE updated_at<?1\n   OR (updated_at=?1 AND peer_key<=?2)\n", peerArguments)
		result.Error = deletedPeers.Error
		if result.Error != nil {
			return result
		}
		result.PeerCursorsCompacted = true
	}
	finalTombstoneCutoff := meshHistoryLarger(state.TombstoneCompactedThrough, tombstoneSequence)
	nextEpoch := state.SnapshotEpoch
	arguments := [5]any{cutoff, finalTombstoneCutoff, true, nextEpoch, timestampCanonicalNow()}
	updated := sqlExecTx(transaction, context, `UPDATE server_mesh_history_state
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
	result.Error = sqlCommit(transaction)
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
		result.Error = errorsNew("unsupported mesh protocol version")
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

func meshHistoryPrepareExport(database *Database, context Context, peerKey string, rawCursor string, protocolVersion int) MeshHistoryExportPlan {
	var result MeshHistoryExportPlan
	if strings.TrimSpace(peerKey) == "" {
		result.Error = errorsNew("mesh peer identity is required")
		return result
	}
	begun := sqlBegin(database, context, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	state := meshHistoryReadStateTx(transaction, context)
	if state.Error != nil {
		result.Error = state.Error
		return result
	}
	peer := meshHistoryReadPeerCursorTx(transaction, context, peerKey)
	if peer.Error != nil {
		result.Error = peer.Error
		return result
	}
	return meshHistoryPlanFromState(state, peer, rawCursor, protocolVersion)
}

func meshHistoryPrepareExportTx(transaction *SQLTransaction, context Context, peerKey string, rawCursor string, protocolVersion int) MeshHistoryExportPlan {
	var result MeshHistoryExportPlan
	if strings.TrimSpace(peerKey) == "" {
		result.Error = errorsNew("mesh peer identity is required")
		return result
	}
	state := meshHistoryReadStateTx(transaction, context)
	if state.Error != nil {
		result.Error = state.Error
		return result
	}
	peer := meshHistoryReadPeerCursorTx(transaction, context, peerKey)
	if peer.Error != nil {
		result.Error = peer.Error
		return result
	}
	return meshHistoryPlanFromState(state, peer, rawCursor, protocolVersion)
}

func meshHistoryAcknowledgeCursor(database *Database, context Context, peerKey string, rawCursor string, snapshotEpoch int64) Error {
	if strings.TrimSpace(peerKey) == "" {
		return errorsNew("mesh peer identity is required")
	}
	if strings.TrimSpace(rawCursor) == "" {
		return nil
	}
	begun := sqlBegin(database, context, nil)
	if begun.Error != nil {
		return begun.Error
	}
	transaction := begun.Value
	defer ignoreCleanupError(transaction.Rollback)
	state := meshHistoryReadStateTx(transaction, context)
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
	peer := meshHistoryReadPeerCursorTx(transaction, context, peerKey)
	if peer.Error != nil {
		return peer.Error
	}
	if peer.Found {
		previous := meshCursorDecode(peer.RawCursor)
		if previous.Error != nil {
			return previous.Error
		}
		if previous.Value.Seq > decoded.Value.Seq {
			return errorsNew("mesh cursor acknowledgment cannot regress")
		}
	}
	cursorArguments := [5]any{peerKey, rawCursor, decoded.Value.Seq, snapshotEpoch, timestampCanonicalNow()}
	written := sqlExecTx(transaction, context, `INSERT INTO server_mesh_peer_cursors(peer_key,cursor,sequence,snapshot_epoch,updated_at)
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
	return sqlCommit(transaction)
}

func meshHistoryResurrectionBlocked(transaction *SQLTransaction, context Context, userID string, collection string, recordID string, updatedAt string) MeshHistoryResurrectionResult {
	var result MeshHistoryResurrectionResult
	arguments := [3]any{userID, collection, recordID}
	var deletedAt NullString
	destinations := [1]any{&deletedAt}
	row := sqlQueryRowTx(transaction, context, "SELECT deleted_at FROM server_mesh_history_tombstones WHERE user_id_hash=?1 AND collection=?2 AND record_id=?3", arguments[:3:3])
	err := sqlScanRow(row, destinations[:1:1])
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	result.Error = err
	if result.Error != nil {
		return result
	}
	if !sqlNullStringValid(deletedAt) {
		result.Error = errorsNew("invalid mesh deletion provenance")
		return result
	}
	updated := timestampNormalizeTime(updatedAt, "")
	deleted := timestampNormalizeTime(sqlNullStringValue(deletedAt), "")
	result.Blocked = strings.Compare(updated, deleted) <= 0
	return result
}

func meshHistoryLoadState(database *Database, context Context) MeshHistoryState {
	return meshHistoryReadState(database, context)
}

func init() {
	ErrMeshHistoryCursorExpired = errorsNew("mesh cursor expired; full snapshot recovery required")
}
