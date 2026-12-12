package server

import (
	"context"
	"database/sql"
	"encoding/json"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
)

type ChangesResult struct {
	Value   SyncChanges
	Version int64
	Error   error
}

type CleanResult struct {
	Value *CleanData
	Error error
}

type HabitsResult struct {
	Value []protocol.Habit
	Error error
}

type HabitDaysResult struct {
	Value []protocol.HabitDay
	Error error
}

type CleanHabitDaysResult struct {
	Value []protocol.CleanHabitDay
	Error error
}

type SessionsResult struct {
	Value []protocol.Session
	Error error
}

type RoundsResult struct {
	Value []protocol.SessionRound
	Error error
}

type MeditationsResult struct {
	Value []protocol.MeditationLog
	Error error
}

type SocialSnapshotsResult struct {
	Value []SocialSnapshot
	Error error
}

type RecordsResult struct {
	Value []protocol.EncryptedRecord
	Error error
}

type OperationsResult struct {
	Value []SyncOp
	Error error
}

func syncViewsReadHabits(rows *sql.Rows, withVersion bool) HabitsResult {
	var result HabitsResult
	values := make([]protocol.Habit, 0)
	for rows.Next() {
		var item protocol.Habit
		var version int64 = 0
		destinations := [12]any{&item.ID, &item.Name, &item.ColorR, &item.ColorG, &item.ColorB, &item.SyncMode, &item.SyncActivity, &item.CounterEnabled, &item.SortOrder, &item.DeletedAt, &item.UpdatedAt, &version}
		count := 11
		if withVersion {
			count = 12
		}
		result.Error = rows.Scan(destinations[0:count:count]...)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = rows.Err()
	result.Value = values
	return result
}

func syncViewsReadHabitDays(rows *sql.Rows) HabitDaysResult {
	var result HabitDaysResult
	values := make([]protocol.HabitDay, 0)
	for rows.Next() {
		var item protocol.HabitDay
		var completed = 0
		destinations := []any{&item.HabitID, &item.LocalDate, &completed, &item.Count, &item.UpdatedAt}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		item.Completed = completed != 0
		if item.Count <= 0 && item.Completed {
			item.Count = 1
		}
		values = append(values, item)
	}
	result.Error = rows.Err()
	result.Value = values
	return result
}

func syncViewsReadCleanHabitDays(rows *sql.Rows) CleanHabitDaysResult {
	var result CleanHabitDaysResult
	values := make([]protocol.CleanHabitDay, 0)
	for rows.Next() {
		var item protocol.CleanHabitDay
		var completed = 0
		destinations := []any{&item.HabitID, &item.HabitName, &item.LocalDate, &completed, &item.Count, &item.UpdatedAt}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		item.Completed = completed != 0
		if item.Count <= 0 && item.Completed {
			item.Count = 1
		}
		values = append(values, item)
	}
	result.Error = rows.Err()
	result.Value = values
	return result
}

func syncViewsReadSessions(rows *sql.Rows) SessionsResult {
	var result SessionsResult
	values := make([]protocol.Session, 0)
	for rows.Next() {
		var item protocol.Session
		destinations := []any{&item.ID, &item.StartedAt, &item.LocalDate, &item.Topic, &item.Activity, &item.Source, &item.RoundsHash, &item.MoodBefore, &item.MoodAfter, &item.Energy, &item.Stress, &item.Note, &item.Tags, &item.DeletedAt, &item.UpdatedAt}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = rows.Err()
	if result.Error != nil {
		return result
	}
	result.Value = values
	return result
}

func syncViewsReadRounds(rows *sql.Rows) RoundsResult {
	var result RoundsResult
	values := make([]protocol.SessionRound, 0)
	for rows.Next() {
		var item protocol.SessionRound
		destinations := []any{&item.RoundIndex, &item.Breaths, &item.HoldSeconds}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = rows.Err()
	result.Value = values
	return result
}

func syncViewsReadMeditations(rows *sql.Rows) MeditationsResult {
	var result MeditationsResult
	values := make([]protocol.MeditationLog, 0)
	for rows.Next() {
		var item protocol.MeditationLog
		destinations := []any{&item.ID, &item.SessionID, &item.DurationSeconds, &item.CompletedAt}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = rows.Err()
	result.Value = values
	return result
}

func syncViewsReadSocial(rows *sql.Rows) SocialSnapshotsResult {
	var result SocialSnapshotsResult
	values := make([]SocialSnapshot, 0)
	for rows.Next() {
		var item SocialSnapshot
		payload := ""
		destinations := []any{&item.Kind, &payload, &item.UpdatedAt}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		if payload == "" {
			payload = "{}"
		}
		item.JSON = json.RawMessage([]byte(payload))
		values = append(values, item)
	}
	result.Error = rows.Err()
	result.Value = values
	return result
}

func syncViewsReadRecords(rows *sql.Rows) RecordsResult {
	var result RecordsResult
	values := make([]protocol.EncryptedRecord, 0)
	for rows.Next() {
		var item protocol.EncryptedRecord
		destinations := []any{&item.Collection, &item.ID, &item.KeyID, &item.Nonce, &item.Ciphertext, &item.UpdatedAt, &item.DeletedAt, &item.ContentHash, &item.SchemaVersion, &item.ParentID, &item.FreeBytes}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = rows.Err()
	result.Value = values
	return result
}

func syncViewsReadOperations(rows *sql.Rows) OperationsResult {
	var result OperationsResult
	values := make([]SyncOp, 0)
	for rows.Next() {
		var item SyncOp
		payload := ""
		destinations := []any{&item.OpID, &item.ClientID, &item.Seq, &item.EntityType, &item.EntityID, &item.LocalDate, &item.OpType, &payload, &item.CreatedAt}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		if payload != "" {
			item.Payload = json.RawMessage([]byte(payload))
		}
		values = append(values, item)
	}
	result.Error = rows.Err()
	result.Value = values
	return result
}

func syncViewsReadSessionQuery(database *sql.DB, ctx context.Context, userID string, query string, arguments []any) SessionsResult {
	var result SessionsResult
	queried := dbutil.Query(database, ctx, query, arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	loaded := syncViewsReadSessions(rows)
	result.Error = loaded.Error
	if result.Error != nil {
		return result
	}
	_ = rows.Close()
	var index int64 = 0
	for index < int64(len(loaded.Value)) {
		rounds := syncViewsSessionRounds(database, ctx, userID, (loaded.Value[index]).ID)
		result.Error = rounds.Error
		if result.Error != nil {
			return result
		}
		(loaded.Value[index]).Rounds = rounds.Value
		index++
	}
	result.Value = loaded.Value
	return result
}

func syncViewsHabitsSince(database *sql.DB, ctx context.Context, userID string, sinceVersion int64) HabitsResult {
	arguments := [2]any{userID, sinceVersion}
	var result HabitsResult
	queried := dbutil.Query(database, ctx, `
SELECT id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at,server_version
FROM (
	SELECT id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at,server_version
	FROM server_habits
	WHERE user_id_hash=?1 AND server_version>?2
	UNION ALL
	SELECT hd.habit_id,
	       'Recovered ' || hd.habit_id,
	       99,196,165,
	       0,0,0,
	       1000,
	       0,
	       MAX(hd.updated_at),
	       MAX(hd.server_version)
	FROM server_habit_days hd
	WHERE hd.user_id_hash=?1
	  AND hd.server_version>?2
	  AND NOT EXISTS (
		SELECT 1 FROM server_habits h
		WHERE h.user_id_hash=hd.user_id_hash AND h.id=hd.habit_id
	  )
	GROUP BY hd.habit_id
)
ORDER BY server_version,sort_order,id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadHabits(queried.Value, true)
}

func syncViewsHabitDaysSince(database *sql.DB, ctx context.Context, userID string, sinceVersion int64) HabitDaysResult {
	arguments := [2]any{userID, sinceVersion}
	var result HabitDaysResult
	queried := dbutil.Query(database, ctx, `
SELECT habit_id,local_date,completed,count,updated_at
FROM server_habit_days
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,habit_id,local_date`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadHabitDays(queried.Value)
}

func syncViewsSessionsSince(database *sql.DB, ctx context.Context, userID string, sinceVersion int64) SessionsResult {
	arguments := [2]any{userID, sinceVersion}
	return syncViewsReadSessionQuery(database, ctx, userID, `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1 AND server_version>?2
	ORDER BY server_version,started_at,id`, arguments[:2:2])
}

func syncViewsSessionRounds(database *sql.DB, ctx context.Context, userID string, sessionID string) RoundsResult {
	arguments := [2]any{userID, sessionID}
	var result RoundsResult
	queried := dbutil.Query(database, ctx, `
SELECT round_index,breaths,hold_seconds
FROM server_session_rounds
WHERE user_id_hash=?1 AND session_id=?2
ORDER BY round_index`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadRounds(queried.Value)
}

func syncViewsMeditationsSince(database *sql.DB, ctx context.Context, userID string, sinceVersion int64) MeditationsResult {
	arguments := [2]any{userID, sinceVersion}
	var result MeditationsResult
	queried := dbutil.Query(database, ctx, `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,completed_at,id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadMeditations(queried.Value)
}

func syncViewsSocialSince(database *sql.DB, ctx context.Context, userID string, sinceVersion int64) SocialSnapshotsResult {
	arguments := [2]any{userID, sinceVersion}
	var result SocialSnapshotsResult
	queried := dbutil.Query(database, ctx, `
SELECT kind,json,updated_at
FROM server_social_snapshots
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,kind`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadSocial(queried.Value)
}

func syncViewsRecordsSince(database *sql.DB, ctx context.Context, userID string, sinceVersion int64) RecordsResult {
	arguments := [2]any{userID, sinceVersion}
	var result RecordsResult
	queried := dbutil.Query(database, ctx, `
SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,collection,id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadRecords(queried.Value)
}

func syncViewsOperationsSince(database *sql.DB, ctx context.Context, userID string, sinceVersion int64) OperationsResult {
	arguments := [2]any{userID, sinceVersion}
	var result OperationsResult
	queried := dbutil.Query(database, ctx, `
SELECT op_id,client_id,seq,entity_type,entity_id,local_date,op_type,payload_json,created_at
FROM server_sync_ops
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,client_id,seq,op_id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadOperations(queried.Value)
}

func syncViewsCleanHabits(database *sql.DB, ctx context.Context, userID string) HabitsResult {
	arguments := [1]any{userID}
	var result HabitsResult
	queried := dbutil.Query(database, ctx, `
SELECT id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at
FROM server_habits
WHERE user_id_hash=?1 AND deleted_at=0
ORDER BY sort_order,id`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadHabits(queried.Value, false)
}

func syncViewsCleanHabitDays(database *sql.DB, ctx context.Context, userID string) CleanHabitDaysResult {
	arguments := [1]any{userID}
	var result CleanHabitDaysResult
	queried := dbutil.Query(database, ctx, `
SELECT hd.habit_id,h.name,hd.local_date,hd.completed,hd.count,hd.updated_at
FROM server_habit_days hd
JOIN server_habits h ON h.user_id_hash=hd.user_id_hash AND h.id=hd.habit_id
WHERE hd.user_id_hash=?1
  AND h.deleted_at=0
  AND (hd.completed!=0 OR hd.count>0)
ORDER BY hd.local_date DESC,h.sort_order,hd.habit_id`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadCleanHabitDays(queried.Value)
}

func syncViewsCleanSessions(database *sql.DB, ctx context.Context, userID string) SessionsResult {
	arguments := [1]any{userID}
	return syncViewsReadSessionQuery(database, ctx, userID, `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1 AND deleted_at=0
	ORDER BY started_at DESC,id`, arguments[:1:1])
}

func syncViewsCleanMeditations(database *sql.DB, ctx context.Context, userID string) MeditationsResult {
	arguments := [1]any{userID}
	var result MeditationsResult
	queried := dbutil.Query(database, ctx, `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1
ORDER BY completed_at DESC,id`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	return syncViewsReadMeditations(queried.Value)
}

func syncViewsChanges(database *sql.DB, ctx context.Context, userID string, sinceVersion int64) ChangesResult {
	var result ChangesResult
	habits := syncViewsHabitsSince(database, ctx, userID, sinceVersion)
	result.Value.Habits = habits.Value
	result.Error = habits.Error
	if result.Error != nil {
		return result
	}
	days := syncViewsHabitDaysSince(database, ctx, userID, sinceVersion)
	result.Value.HabitDays = days.Value
	result.Error = days.Error
	if result.Error != nil {
		return result
	}
	sessions := syncViewsSessionsSince(database, ctx, userID, sinceVersion)
	result.Value.Sessions = sessions.Value
	result.Error = sessions.Error
	if result.Error != nil {
		return result
	}
	meditations := syncViewsMeditationsSince(database, ctx, userID, sinceVersion)
	result.Value.MeditationLogs = meditations.Value
	result.Error = meditations.Error
	if result.Error != nil {
		return result
	}
	social := syncViewsSocialSince(database, ctx, userID, sinceVersion)
	result.Value.SocialCache = social.Value
	result.Error = social.Error
	if result.Error != nil {
		return result
	}
	records := syncViewsRecordsSince(database, ctx, userID, sinceVersion)
	result.Value.EncryptedRecords = records.Value
	result.Error = records.Error
	if result.Error != nil {
		return result
	}
	version := authn.AccountStateCurrentVersion(database, ctx, userID)
	result.Error = version.Error
	if result.Error == nil {
		result.Version = version.Value
	}
	return result
}

func syncViewsClean(database *sql.DB, ctx context.Context, userID string) CleanResult {
	return syncViewsCleanWithin(database, ctx, userID, true)
}

func syncViewsCleanWithin(database *sql.DB, ctx context.Context, userID string, includeRecords bool) CleanResult {
	var result CleanResult
	habits := syncViewsCleanHabits(database, ctx, userID)
	result.Error = habits.Error
	if result.Error != nil {
		return result
	}
	days := syncViewsCleanHabitDays(database, ctx, userID)
	result.Error = days.Error
	if result.Error != nil {
		return result
	}
	sessions := syncViewsCleanSessions(database, ctx, userID)
	result.Error = sessions.Error
	if result.Error != nil {
		return result
	}
	meditations := syncViewsCleanMeditations(database, ctx, userID)
	result.Error = meditations.Error
	if result.Error != nil {
		return result
	}
	social := friendStoreAuthoritative(database, ctx, userID)
	result.Error = social.Error
	if result.Error != nil {
		return result
	}
	var records RecordsResult
	if includeRecords {
		records = syncViewsRecordsSince(database, ctx, userID, 0)
		result.Error = records.Error
		if result.Error != nil {
			return result
		}
	}
	value := new(CleanData)
	value.Habits = habits.Value
	value.HabitDays = days.Value
	value.Sessions = sessions.Value
	value.MeditationLogs = meditations.Value
	value.Social = social.Value
	value.EncryptedRecords = records.Value
	value.Friends = json.RawMessage([]byte("{\"friends\":[]}"))
	value.FriendRequests = json.RawMessage([]byte("{\"incoming\":[],\"outgoing\":[]}"))
	for _, item := range social.Value {
		switch item.Kind {
		case "friends.list":
			value.Friends = item.JSON
		case "friends.requests":
			value.FriendRequests = item.JSON
		}
	}
	result.Value = value
	return result
}
