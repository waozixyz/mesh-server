package server

import (
	"context"
	"database/sql"
	"time"

	"mesh/internal/authn"
	"mesh/internal/date"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
)

type CollectionNamesResult struct {
	Value []string
	Error error
}

type SyncWriteResult struct {
	Applied int
	Error   error
}

func syncWritesReadCollections(rows *sql.Rows) CollectionNamesResult {
	var result CollectionNamesResult
	defer dbutil.IgnoreCleanupError(rows.Close)
	values := make([]string, 0)
	for rows.Next() {
		value := ""
		destinations := []any{&value}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		values = append(values, value)
	}
	result.Error = rows.Err()
	if result.Error == nil {
		result.Value = values
	}
	return result
}

func syncWritesReplaceData(transaction *sql.Tx, ctx context.Context, userID string, appID string) error {
	owner := appID
	if owner == "" {
		owner = "inbe"
	}
	arguments := [1]any{userID}
	if owner == "inbe" {
		queries := [7]string{"DELETE FROM server_session_rounds WHERE user_id_hash=?1", "DELETE FROM server_sessions WHERE user_id_hash=?1", "DELETE FROM server_habit_days WHERE user_id_hash=?1", "DELETE FROM server_habits WHERE user_id_hash=?1", "DELETE FROM server_meditation_logs WHERE user_id_hash=?1", "DELETE FROM server_social_snapshots WHERE user_id_hash=?1", "DELETE FROM server_encrypted_payloads WHERE user_id_hash=?1"}
		for _, query := range queries {
			removed := dbutil.ExecTx(transaction, ctx, query, arguments[:1:1])
			if removed.Error != nil {
				return removed.Error
			}
		}
	}
	queried := dbutil.QueryTx(transaction, ctx, "SELECT DISTINCT collection FROM server_encrypted_records WHERE user_id_hash=?1", arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	collections := syncWritesReadCollections(queried.Value)
	if collections.Error != nil {
		return collections.Error
	}
	for _, collection := range collections.Value {
		collectionOwner := protocol.ScopeCollectionOwnerApp(collection)
		replaced := collectionOwner == owner || (collectionOwner == "" && owner == "inbe")
		if !replaced {
			continue
		}
		values := []any{userID, collection}
		removed := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_encrypted_records WHERE user_id_hash=?1 AND collection=?2", values)
		if removed.Error != nil {
			return removed.Error
		}
	}
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	return version.Error
}

func syncWritesUpsertSession(transaction *sql.Tx, ctx context.Context, userID string, session protocol.Session) SyncWriteResult {
	var result SyncWriteResult
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	arguments := [17]any{userID, session.ID, date.NormalizeTime(session.StartedAt, ""), session.LocalDate, session.Topic, session.Activity, session.Source, session.RoundsHash, session.MoodBefore, session.MoodAfter, session.Energy, session.Stress, session.Note, session.Tags, session.DeletedAt, date.NormalizeTime(session.UpdatedAt, ""), version.Value}
	written := dbutil.ExecTx(transaction, ctx, `
	INSERT INTO server_sessions(user_id_hash,id,started_at,local_date,topic,activity,source,
		rounds_hash,mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at,server_version)
	VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13,?14,?15,?16,?17)
	ON CONFLICT(user_id_hash,id) DO UPDATE SET
		started_at=excluded.started_at,
		local_date=excluded.local_date,
		topic=excluded.topic,
		activity=excluded.activity,
		source=excluded.source,
		rounds_hash=excluded.rounds_hash,
		mood_before=excluded.mood_before,
		mood_after=excluded.mood_after,
		energy=excluded.energy,
		stress=excluded.stress,
		note=excluded.note,
		tags=excluded.tags,
		deleted_at=excluded.deleted_at,
		updated_at=excluded.updated_at,
		server_version=excluded.server_version
	WHERE excluded.updated_at >= server_sessions.updated_at`, arguments[:17:17])
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	applied := authn.AccountStateAffected(written.Value)
	if applied == 0 || len(session.Rounds) == 0 {
		result.Applied = applied
		return result
	}
	identifiers := []any{userID, session.ID}
	cleared := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_session_rounds WHERE user_id_hash=?1 AND session_id=?2", identifiers)
	result.Error = cleared.Error
	if result.Error != nil {
		return result
	}
	for _, round := range session.Rounds {
		values := [5]any{userID, session.ID, round.RoundIndex, round.Breaths, round.HoldSeconds}
		inserted := dbutil.ExecTx(transaction, ctx, `
INSERT INTO server_session_rounds(user_id_hash,session_id,round_index,breaths,hold_seconds)
VALUES(?1,?2,?3,?4,?5)`, values[:5:5])
		result.Error = inserted.Error
		if result.Error != nil {
			return result
		}
	}
	result.Applied = applied
	return result
}

const encryptedRecordUpsertSQL = `
INSERT INTO server_encrypted_records(user_id_hash,collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,server_version,free_bytes)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?14)
ON CONFLICT(user_id_hash,collection,id) DO UPDATE SET
	key_id=excluded.key_id,
	nonce=excluded.nonce,
	ciphertext=excluded.ciphertext,
	updated_at=excluded.updated_at,
	deleted_at=excluded.deleted_at,
	content_hash=excluded.content_hash,
	schema_version=excluded.schema_version,
	parent_id=excluded.parent_id,
	free_bytes=excluded.free_bytes,
	server_version=excluded.server_version
WHERE excluded.updated_at >= server_encrypted_records.updated_at OR server_encrypted_records.updated_at > ?13`

// AccountStateTouch and AccountStateUpsert establish the row in this transaction.
// A stale write still consumes its position, just as with AccountStateNextVersion.
func reserveRecordVersions(tx *sql.Tx, ctx context.Context, userID string, count int) (int64, error) {
	var end int64
	err := tx.QueryRowContext(ctx, `UPDATE server_sync_state SET server_version=server_version+?2
 WHERE user_id_hash=?1 RETURNING server_version`, userID, count).Scan(&end)
	if err != nil {
		return 0, err
	}
	return end - int64(count), nil
}

func syncWritesUpsertRecord(transaction *sql.Tx, ctx context.Context, userID string, item protocol.EncryptedRecord) SyncWriteResult {
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	if version.Error != nil {
		return SyncWriteResult{Error: version.Error}
	}
	return syncWritesRecord(transaction, nil, ctx, userID, item, version.Value)
}

func syncWritesRecord(transaction *sql.Tx, statement *sql.Stmt, ctx context.Context, userID string, item protocol.EncryptedRecord, version int64) SyncWriteResult {
	var result SyncWriteResult
	now := time.Now()
	arguments := [14]any{userID, item.Collection, item.ID, item.KeyID, item.Nonce, item.Ciphertext, date.NormalizeWriteTime(item.UpdatedAt, now), item.DeletedAt, item.ContentHash, item.SchemaVersion, item.ParentID, version, date.WriteTimeLimit(now), item.FreeBytes}
	var written sql.Result
	if statement == nil {
		written, result.Error = transaction.ExecContext(ctx, encryptedRecordUpsertSQL, arguments[:]...)
	} else {
		written, result.Error = statement.ExecContext(ctx, arguments[:]...)
	}
	if result.Error == nil {
		result.Applied = authn.AccountStateAffected(written)
	}
	return result
}

func syncWritesDeleteHabit(transaction *sql.Tx, ctx context.Context, userID string, habit protocol.Habit) SyncWriteResult {
	var result SyncWriteResult
	updatedAt := date.NormalizeTime(habit.UpdatedAt, "")
	arguments := []any{userID, habit.ID, updatedAt}
	removed := dbutil.ExecTx(transaction, ctx, "\nDELETE FROM server_habits\nWHERE user_id_hash=?1 AND id=?2 AND updated_at<=?3", arguments)
	result.Error = removed.Error
	if result.Error != nil {
		return result
	}
	applied := authn.AccountStateAffected(removed.Value)
	if applied == 0 {
		return result
	}
	identifiers := []any{userID, habit.ID}
	children := dbutil.ExecTx(transaction, ctx, "\nDELETE FROM server_habit_days\nWHERE user_id_hash=?1 AND habit_id=?2", identifiers)
	result.Error = children.Error
	if result.Error != nil {
		return result
	}
	applied = applied + authn.AccountStateAffected(children.Value)
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error == nil {
		result.Applied = applied
	}
	return result
}

func syncWritesDeleteHabitDay(transaction *sql.Tx, ctx context.Context, userID string, day protocol.HabitDay) SyncWriteResult {
	var result SyncWriteResult
	updatedAt := date.NormalizeTime(day.UpdatedAt, "")
	arguments := [4]any{userID, day.HabitID, day.LocalDate, updatedAt}
	removed := dbutil.ExecTx(transaction, ctx, `
DELETE FROM server_habit_days
WHERE user_id_hash=?1 AND habit_id=?2 AND local_date=?3 AND updated_at<=?4`, arguments[:4:4])
	result.Error = removed.Error
	if result.Error != nil {
		return result
	}
	applied := authn.AccountStateAffected(removed.Value)
	if applied == 0 {
		return result
	}
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error == nil {
		result.Applied = applied
	}
	return result
}

func syncWritesDeleteSession(transaction *sql.Tx, ctx context.Context, userID string, session protocol.Session) SyncWriteResult {
	var result SyncWriteResult
	updatedAt := date.NormalizeTime(session.UpdatedAt, session.StartedAt)
	arguments := []any{userID, session.ID, updatedAt}
	removed := dbutil.ExecTx(transaction, ctx, "\nDELETE FROM server_sessions\nWHERE user_id_hash=?1 AND id=?2 AND updated_at<=?3", arguments)
	result.Error = removed.Error
	if result.Error != nil {
		return result
	}
	applied := authn.AccountStateAffected(removed.Value)
	if applied == 0 {
		return result
	}
	identifiers := []any{userID, session.ID}
	children := dbutil.ExecTx(transaction, ctx, "\nDELETE FROM server_session_rounds\nWHERE user_id_hash=?1 AND session_id=?2", identifiers)
	result.Error = children.Error
	if result.Error != nil {
		return result
	}
	applied = applied + authn.AccountStateAffected(children.Value)
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error == nil {
		result.Applied = applied
	}
	return result
}

func syncWritesCompletedValue(completed bool) int {
	if completed {
		return 1
	}
	return 0
}

func syncWritesNormalizedDayCount(day protocol.HabitDay) int {
	if !day.Completed {
		return 0
	}
	if day.Count > 0 {
		return day.Count
	}
	return 1
}

func syncWritesUpsertMeditation(transaction *sql.Tx, ctx context.Context, userID string, item protocol.MeditationLog) SyncWriteResult {
	var result SyncWriteResult
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	arguments := [6]any{userID, item.ID, item.SessionID, item.DurationSeconds, date.NormalizeTime(item.CompletedAt, item.Timestamp), version.Value}
	written := dbutil.ExecTx(transaction, ctx, `
INSERT INTO server_meditation_logs(user_id_hash,id,session_id,duration_seconds,completed_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6)
ON CONFLICT(user_id_hash,id) DO NOTHING`, arguments[:6:6])
	result.Error = written.Error
	if result.Error == nil {
		result.Applied = authn.AccountStateAffected(written.Value)
	}
	return result
}

func syncWritesWriteHabit(transaction *sql.Tx, ctx context.Context, userID string, habit protocol.Habit, query string) SyncWriteResult {
	var result SyncWriteResult
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	arguments := []any{userID, habit.ID, habit.Name, habit.ColorR, habit.ColorG, habit.ColorB, habit.SyncMode, habit.SyncActivity, habit.CounterEnabled, habit.SortOrder, habit.DeletedAt, date.NormalizeTime(habit.UpdatedAt, ""), version.Value}
	written := dbutil.ExecTx(transaction, ctx, query, arguments)
	result.Error = written.Error
	if result.Error == nil {
		result.Applied = authn.AccountStateAffected(written.Value)
	}
	return result
}

func syncWritesWriteDay(transaction *sql.Tx, ctx context.Context, userID string, day protocol.HabitDay, query string) SyncWriteResult {
	var result SyncWriteResult
	version := authn.AccountStateNextVersion(transaction, ctx, userID)
	result.Error = version.Error
	if result.Error != nil {
		return result
	}
	arguments := []any{userID, day.HabitID, day.LocalDate, syncWritesCompletedValue(day.Completed), syncWritesNormalizedDayCount(day), date.NormalizeTime(day.UpdatedAt, ""), version.Value}
	written := dbutil.ExecTx(transaction, ctx, query, arguments)
	result.Error = written.Error
	if result.Error == nil {
		result.Applied = authn.AccountStateAffected(written.Value)
	}
	return result
}

func syncWritesUpsertHabit(transaction *sql.Tx, ctx context.Context, userID string, habit protocol.Habit) SyncWriteResult {
	return syncWritesWriteHabit(transaction, ctx, userID, habit, `
INSERT INTO server_habits(user_id_hash,id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)
ON CONFLICT(user_id_hash,id) DO UPDATE SET
	name=excluded.name,
	color_r=excluded.color_r,
	color_g=excluded.color_g,
	color_b=excluded.color_b,
	sync_mode=excluded.sync_mode,
	sync_activity=excluded.sync_activity,
	counter_enabled=excluded.counter_enabled,
	sort_order=excluded.sort_order,
	deleted_at=excluded.deleted_at,
	updated_at=excluded.updated_at,
	server_version=excluded.server_version
WHERE excluded.updated_at >= server_habits.updated_at`)
}

func syncWritesUpsertHabitOp(transaction *sql.Tx, ctx context.Context, userID string, habit protocol.Habit) SyncWriteResult {
	return syncWritesWriteHabit(transaction, ctx, userID, habit, `
INSERT INTO server_habits(user_id_hash,id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)
ON CONFLICT(user_id_hash,id) DO UPDATE SET
	name=excluded.name,color_r=excluded.color_r,color_g=excluded.color_g,color_b=excluded.color_b,
	sync_mode=excluded.sync_mode,sync_activity=excluded.sync_activity,counter_enabled=excluded.counter_enabled,
	sort_order=excluded.sort_order,deleted_at=excluded.deleted_at,updated_at=excluded.updated_at,
	server_version=excluded.server_version
WHERE excluded.updated_at >= server_habits.updated_at`)
}

func syncWritesUpsertDay(transaction *sql.Tx, ctx context.Context, userID string, day protocol.HabitDay) SyncWriteResult {
	return syncWritesWriteDay(transaction, ctx, userID, day, `
INSERT INTO server_habit_days(user_id_hash,habit_id,local_date,completed,count,updated_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6,?7)
ON CONFLICT(user_id_hash,habit_id,local_date) DO UPDATE SET
	completed=excluded.completed,
	count=excluded.count,
	updated_at=excluded.updated_at,
	server_version=excluded.server_version
WHERE excluded.updated_at >= server_habit_days.updated_at`)
}

func syncWritesUpsertDayOp(transaction *sql.Tx, ctx context.Context, userID string, day protocol.HabitDay) SyncWriteResult {
	return syncWritesWriteDay(transaction, ctx, userID, day, `
INSERT INTO server_habit_days(user_id_hash,habit_id,local_date,completed,count,updated_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6,?7)
ON CONFLICT(user_id_hash,habit_id,local_date) DO UPDATE SET
	completed=excluded.completed,count=excluded.count,updated_at=excluded.updated_at,server_version=excluded.server_version
WHERE excluded.updated_at >= server_habit_days.updated_at`)
}
