package main

type ChangesResult struct {
	Value   SyncChanges
	Version int64
	Error   Error
}

type CleanResult struct {
	Value *CleanData
	Error Error
}

type HabitsResult struct {
	Value []Habit
	Error Error
}

type HabitDaysResult struct {
	Value []HabitDay
	Error Error
}

type CleanHabitDaysResult struct {
	Value []CleanHabitDay
	Error Error
}

type SessionsResult struct {
	Value []Session
	Error Error
}

type RoundsResult struct {
	Value []SessionRound
	Error Error
}

type MeditationsResult struct {
	Value []MeditationLog
	Error Error
}

type SocialSnapshotsResult struct {
	Value []SocialSnapshot
	Error Error
}

type RecordsResult struct {
	Value []EncryptedRecord
	Error Error
}

type OperationsResult struct {
	Value []SyncOp
	Error Error
}

func syncViewsReadHabits(rows *Rows, withVersion bool) HabitsResult {
	var result HabitsResult
	values := make([]Habit, 0)
	for sqlNext(rows) {
		var item Habit
		var version int64 = 0
		destinations := [12]any{&item.ID, &item.Name, &item.ColorR, &item.ColorG, &item.ColorB, &item.SyncMode, &item.SyncActivity, &item.CounterEnabled, &item.SortOrder, &item.DeletedAt, &item.UpdatedAt, &version}
		count := 11
		if withVersion {
			count = 12
		}
		result.Error = sqlScanRows(rows, destinations[0:count:count])
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	result.Value = values
	return result
}

func syncViewsReadHabitDays(rows *Rows) HabitDaysResult {
	var result HabitDaysResult
	values := make([]HabitDay, 0)
	for sqlNext(rows) {
		var item HabitDay
		var completed = 0
		destinations := []any{&item.HabitID, &item.LocalDate, &completed, &item.Count, &item.UpdatedAt}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		item.Completed = completed != 0
		if item.Count <= 0 && item.Completed {
			item.Count = 1
		}
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	result.Value = values
	return result
}

func syncViewsReadCleanHabitDays(rows *Rows) CleanHabitDaysResult {
	var result CleanHabitDaysResult
	values := make([]CleanHabitDay, 0)
	for sqlNext(rows) {
		var item CleanHabitDay
		var completed = 0
		destinations := []any{&item.HabitID, &item.HabitName, &item.LocalDate, &completed, &item.Count, &item.UpdatedAt}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		item.Completed = completed != 0
		if item.Count <= 0 && item.Completed {
			item.Count = 1
		}
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	result.Value = values
	return result
}

func syncViewsReadSessions(rows *Rows) SessionsResult {
	var result SessionsResult
	values := make([]Session, 0)
	for sqlNext(rows) {
		var item Session
		destinations := []any{&item.ID, &item.StartedAt, &item.LocalDate, &item.Topic, &item.Activity, &item.Source, &item.RoundsHash, &item.MoodBefore, &item.MoodAfter, &item.Energy, &item.Stress, &item.Note, &item.Tags, &item.DeletedAt, &item.UpdatedAt}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	if result.Error != nil {
		return result
	}
	result.Value = values
	return result
}

func syncViewsReadRounds(rows *Rows) RoundsResult {
	var result RoundsResult
	values := make([]SessionRound, 0)
	for sqlNext(rows) {
		var item SessionRound
		destinations := []any{&item.RoundIndex, &item.Breaths, &item.HoldSeconds}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	result.Value = values
	return result
}

func syncViewsReadMeditations(rows *Rows) MeditationsResult {
	var result MeditationsResult
	values := make([]MeditationLog, 0)
	for sqlNext(rows) {
		var item MeditationLog
		destinations := []any{&item.ID, &item.SessionID, &item.DurationSeconds, &item.CompletedAt}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	result.Value = values
	return result
}

func syncViewsReadSocial(rows *Rows) SocialSnapshotsResult {
	var result SocialSnapshotsResult
	values := make([]SocialSnapshot, 0)
	for sqlNext(rows) {
		var item SocialSnapshot
		payload := ""
		destinations := []any{&item.Kind, &payload, &item.UpdatedAt}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		if payload == "" {
			payload = "{}"
		}
		item.JSON = RawJSON([]byte(payload))
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	result.Value = values
	return result
}

func syncViewsReadRecords(rows *Rows) RecordsResult {
	var result RecordsResult
	values := make([]EncryptedRecord, 0)
	for sqlNext(rows) {
		var item EncryptedRecord
		destinations := []any{&item.Collection, &item.ID, &item.KeyID, &item.Nonce, &item.Ciphertext, &item.UpdatedAt, &item.DeletedAt, &item.ContentHash, &item.SchemaVersion, &item.ParentID, &item.FreeBytes}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	result.Value = values
	return result
}

func syncViewsReadOperations(rows *Rows) OperationsResult {
	var result OperationsResult
	values := make([]SyncOp, 0)
	for sqlNext(rows) {
		var item SyncOp
		payload := ""
		destinations := []any{&item.OpID, &item.ClientID, &item.Seq, &item.EntityType, &item.EntityID, &item.LocalDate, &item.OpType, &payload, &item.CreatedAt}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		if payload != "" {
			item.Payload = RawJSON([]byte(payload))
		}
		values = append(values, item)
	}
	result.Error = sqlRowsError(rows)
	result.Value = values
	return result
}

func syncViewsReadSessionQuery(database *Database, context Context, userID string, query string, arguments []any) SessionsResult {
	var result SessionsResult
	queried := sqlQuery(database, context, query, arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	loaded := syncViewsReadSessions(rows)
	result.Error = loaded.Error
	if result.Error != nil {
		return result
	}
	sqlCloseRows(rows)
	var index int64 = 0
	for index < int64(len(loaded.Value)) {
		rounds := syncViewsSessionRounds(database, context, userID, (loaded.Value[index]).ID)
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

func syncViewsHabitsSince(database *Database, context Context, userID string, sinceVersion int64) HabitsResult {
	arguments := [2]any{userID, sinceVersion}
	var result HabitsResult
	queried := sqlQuery(database, context, `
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
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadHabits(queried.Value, true)
}

func syncViewsHabitDaysSince(database *Database, context Context, userID string, sinceVersion int64) HabitDaysResult {
	arguments := [2]any{userID, sinceVersion}
	var result HabitDaysResult
	queried := sqlQuery(database, context, `
SELECT habit_id,local_date,completed,count,updated_at
FROM server_habit_days
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,habit_id,local_date`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadHabitDays(queried.Value)
}

func syncViewsSessionsSince(database *Database, context Context, userID string, sinceVersion int64) SessionsResult {
	arguments := [2]any{userID, sinceVersion}
	return syncViewsReadSessionQuery(database, context, userID, `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1 AND server_version>?2
	ORDER BY server_version,started_at,id`, arguments[:2:2])
}

func syncViewsSessionRounds(database *Database, context Context, userID string, sessionID string) RoundsResult {
	arguments := [2]any{userID, sessionID}
	var result RoundsResult
	queried := sqlQuery(database, context, `
SELECT round_index,breaths,hold_seconds
FROM server_session_rounds
WHERE user_id_hash=?1 AND session_id=?2
ORDER BY round_index`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadRounds(queried.Value)
}

func syncViewsMeditationsSince(database *Database, context Context, userID string, sinceVersion int64) MeditationsResult {
	arguments := [2]any{userID, sinceVersion}
	var result MeditationsResult
	queried := sqlQuery(database, context, `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,completed_at,id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadMeditations(queried.Value)
}

func syncViewsSocialSince(database *Database, context Context, userID string, sinceVersion int64) SocialSnapshotsResult {
	arguments := [2]any{userID, sinceVersion}
	var result SocialSnapshotsResult
	queried := sqlQuery(database, context, `
SELECT kind,json,updated_at
FROM server_social_snapshots
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,kind`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadSocial(queried.Value)
}

func syncViewsRecordsSince(database *Database, context Context, userID string, sinceVersion int64) RecordsResult {
	arguments := [2]any{userID, sinceVersion}
	var result RecordsResult
	queried := sqlQuery(database, context, `
SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,collection,id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadRecords(queried.Value)
}

func syncViewsOperationsSince(database *Database, context Context, userID string, sinceVersion int64) OperationsResult {
	arguments := [2]any{userID, sinceVersion}
	var result OperationsResult
	queried := sqlQuery(database, context, `
SELECT op_id,client_id,seq,entity_type,entity_id,local_date,op_type,payload_json,created_at
FROM server_sync_ops
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,client_id,seq,op_id`, arguments[:2:2])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadOperations(queried.Value)
}

func syncViewsCleanHabits(database *Database, context Context, userID string) HabitsResult {
	arguments := [1]any{userID}
	var result HabitsResult
	queried := sqlQuery(database, context, `
SELECT id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at
FROM server_habits
WHERE user_id_hash=?1 AND deleted_at=0
ORDER BY sort_order,id`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadHabits(queried.Value, false)
}

func syncViewsCleanHabitDays(database *Database, context Context, userID string) CleanHabitDaysResult {
	arguments := [1]any{userID}
	var result CleanHabitDaysResult
	queried := sqlQuery(database, context, `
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
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadCleanHabitDays(queried.Value)
}

func syncViewsCleanSessions(database *Database, context Context, userID string) SessionsResult {
	arguments := [1]any{userID}
	return syncViewsReadSessionQuery(database, context, userID, `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1 AND deleted_at=0
	ORDER BY started_at DESC,id`, arguments[:1:1])
}

func syncViewsCleanMeditations(database *Database, context Context, userID string) MeditationsResult {
	arguments := [1]any{userID}
	var result MeditationsResult
	queried := sqlQuery(database, context, `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1
ORDER BY completed_at DESC,id`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(queried.Value.Close)
	return syncViewsReadMeditations(queried.Value)
}

func syncViewsChanges(database *Database, context Context, userID string, sinceVersion int64) ChangesResult {
	var result ChangesResult
	habits := syncViewsHabitsSince(database, context, userID, sinceVersion)
	result.Value.Habits = habits.Value
	result.Error = habits.Error
	if result.Error != nil {
		return result
	}
	days := syncViewsHabitDaysSince(database, context, userID, sinceVersion)
	result.Value.HabitDays = days.Value
	result.Error = days.Error
	if result.Error != nil {
		return result
	}
	sessions := syncViewsSessionsSince(database, context, userID, sinceVersion)
	result.Value.Sessions = sessions.Value
	result.Error = sessions.Error
	if result.Error != nil {
		return result
	}
	meditations := syncViewsMeditationsSince(database, context, userID, sinceVersion)
	result.Value.MeditationLogs = meditations.Value
	result.Error = meditations.Error
	if result.Error != nil {
		return result
	}
	social := syncViewsSocialSince(database, context, userID, sinceVersion)
	result.Value.SocialCache = social.Value
	result.Error = social.Error
	if result.Error != nil {
		return result
	}
	records := syncViewsRecordsSince(database, context, userID, sinceVersion)
	result.Value.EncryptedRecords = records.Value
	result.Error = records.Error
	if result.Error != nil {
		return result
	}
	version := accountStateCurrentVersion(database, context, userID)
	result.Error = version.Error
	if result.Error == nil {
		result.Version = version.Value
	}
	return result
}

func syncViewsClean(database *Database, context Context, userID string) CleanResult {
	return syncViewsCleanWithin(database, context, userID, true)
}

func syncViewsCleanWithin(database *Database, context Context, userID string, includeRecords bool) CleanResult {
	var result CleanResult
	habits := syncViewsCleanHabits(database, context, userID)
	result.Error = habits.Error
	if result.Error != nil {
		return result
	}
	days := syncViewsCleanHabitDays(database, context, userID)
	result.Error = days.Error
	if result.Error != nil {
		return result
	}
	sessions := syncViewsCleanSessions(database, context, userID)
	result.Error = sessions.Error
	if result.Error != nil {
		return result
	}
	meditations := syncViewsCleanMeditations(database, context, userID)
	result.Error = meditations.Error
	if result.Error != nil {
		return result
	}
	social := friendStoreAuthoritative(database, context, userID)
	result.Error = social.Error
	if result.Error != nil {
		return result
	}
	var records RecordsResult
	if includeRecords {
		records = syncViewsRecordsSince(database, context, userID, 0)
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
	value.Friends = RawJSON([]byte("{\"friends\":[]}"))
	value.FriendRequests = RawJSON([]byte("{\"incoming\":[],\"outgoing\":[]}"))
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
