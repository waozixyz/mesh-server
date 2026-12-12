package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
)

type HashResult struct {
	Value string
	Error Error
}

type HashHash = hash.Hash

func stateHashHabits(database *Database, context Context, writer Writer, userID string) Error {
	arguments := [1]any{userID}
	queried := sqlQuery(database, context, `
SELECT id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at
FROM server_habits
WHERE user_id_hash=?1
ORDER BY id`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	for sqlNext(rows) {
		id := ""
		name := ""
		updatedAt := ""
		var colorR = 0
		var colorG = 0
		var colorB = 0
		var syncMode = 0
		var syncActivity = 0
		var counterEnabled = 0
		var sortOrder = 0
		var deletedAt int64 = 0
		destinations := []any{&id, &name, &colorR, &colorG, &colorB, &syncMode, &syncActivity, &counterEnabled, &sortOrder, &deletedAt, &updatedAt}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "habit\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%s\n", id, name, int(colorR), int(colorG), int(colorB), int(syncMode), int(syncActivity), int(counterEnabled), int(sortOrder), int64(deletedAt), updatedAt)
	}
	return sqlRowsError(rows)
}

func stateHashHabitDays(database *Database, context Context, writer Writer, userID string) Error {
	arguments := [1]any{userID}
	queried := sqlQuery(database, context, `
SELECT habit_id,local_date,completed,count,updated_at
FROM server_habit_days
WHERE user_id_hash=?1
ORDER BY habit_id,local_date`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	for sqlNext(rows) {
		habitID := ""
		updatedAt := ""
		var localDate = 0
		var completed = 0
		var count = 0
		destinations := []any{&habitID, &localDate, &completed, &count, &updatedAt}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "habit_day\t%s\t%d\t%d\t%d\t%s\n", habitID, int(localDate), int(completed), int(count), updatedAt)
	}
	return sqlRowsError(rows)
}

func stateHashSessions(database *Database, context Context, writer Writer, userID string) Error {
	arguments := [1]any{userID}
	queried := sqlQuery(database, context, `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1
	ORDER BY id`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	sessionIDs := make([]string, 0)
	for sqlNext(rows) {
		id := ""
		startedAt := ""
		topic := ""
		source := ""
		roundsHash := ""
		note := ""
		tags := ""
		updatedAt := ""
		var localDate = 0
		var activity = 0
		var moodBefore = 0
		var moodAfter = 0
		var energy = 0
		var stress = 0
		var deletedAt int64 = 0
		destinations := []any{&id, &startedAt, &localDate, &topic, &activity, &source, &roundsHash, &moodBefore, &moodAfter, &energy, &stress, &note, &tags, &deletedAt, &updatedAt}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "session\t%s\t%s\t%d\t%s\t%d\t%s\t%s\t%d\t%d\t%d\t%d\t%s\t%s\t%d\t%s\n", id, startedAt, int(localDate), topic, int(activity), source, roundsHash, int(moodBefore), int(moodAfter), int(energy), int(stress), note, tags, int64(deletedAt), updatedAt)
		sessionIDs = append(sessionIDs, id)
	}
	err := sqlRowsError(rows)
	if err != nil {
		return err
	}
	err = sqlCloseRows(rows)
	if err != nil {
		return err
	}
	for _, id := range sessionIDs {
		err = stateHashRounds(database, context, writer, userID, id)
		if err != nil {
			return err
		}
	}
	return nil
}

func stateHashRounds(database *Database, context Context, writer Writer, userID string, sessionID string) Error {
	arguments := [2]any{userID, sessionID}
	queried := sqlQuery(database, context, `
SELECT round_index,breaths,hold_seconds
FROM server_session_rounds
WHERE user_id_hash=?1 AND session_id=?2
ORDER BY round_index`, arguments[:2:2])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	for sqlNext(rows) {
		var roundIndex = 0
		var breaths = 0
		var holdSeconds = 0
		destinations := []any{&roundIndex, &breaths, &holdSeconds}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "round\t%s\t%d\t%d\t%d\n", sessionID, int(roundIndex), int(breaths), int(holdSeconds))
	}
	return sqlRowsError(rows)
}

func stateHashMeditations(database *Database, context Context, writer Writer, userID string) Error {
	arguments := [1]any{userID}
	queried := sqlQuery(database, context, `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1
ORDER BY id`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	for sqlNext(rows) {
		id := ""
		sessionID := ""
		completedAt := ""
		var durationSeconds = 0
		destinations := []any{&id, &sessionID, &durationSeconds, &completedAt}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "meditation_log\t%s\t%s\t%d\t%s\n", id, sessionID, int(durationSeconds), completedAt)
	}
	return sqlRowsError(rows)
}

func stateHashSocial(database *Database, context Context, writer Writer, userID string) Error {
	arguments := []any{userID}
	queried := sqlQuery(database, context, "\nSELECT kind,json,updated_at\nFROM server_social_snapshots\nWHERE user_id_hash=?1\nORDER BY kind", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	for sqlNext(rows) {
		kind := ""
		payload := ""
		updatedAt := ""
		destinations := []any{&kind, &payload, &updatedAt}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "social_cache\t%s\t%s\t%s\n", kind, payload, updatedAt)
	}
	return sqlRowsError(rows)
}

func stateHashRecords(database *Database, context Context, writer Writer, userID string) Error {
	arguments := [1]any{userID}
	queried := sqlQuery(database, context, `
SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id
FROM server_encrypted_records
WHERE user_id_hash=?1
ORDER BY collection,id`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	for sqlNext(rows) {
		collection := ""
		id := ""
		keyID := ""
		nonce := ""
		ciphertext := ""
		updatedAt := ""
		contentHash := ""
		parentID := ""
		var deletedAt int64 = 0
		var schemaVersion = 0
		destinations := []any{&collection, &id, &keyID, &nonce, &ciphertext, &updatedAt, &deletedAt, &contentHash, &schemaVersion, &parentID}
		err := sqlScanRows(rows, destinations)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "encrypted_record\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\t%d\t%s\n", collection, id, keyID, nonce, ciphertext, updatedAt, int64(deletedAt), contentHash, int(schemaVersion), parentID)
	}
	return sqlRowsError(rows)
}

func stateHashState(database *Database, context Context, userID string) HashResult {
	var result HashResult
	digest := sha256.New()
	writer := Writer(digest)
	result.Error = stateHashHabits(database, context, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = stateHashHabitDays(database, context, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = stateHashSessions(database, context, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = stateHashMeditations(database, context, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = stateHashSocial(database, context, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = stateHashRecords(database, context, writer, userID)
	if result.Error != nil {
		return result
	}
	var bytes []byte
	result.Value = hex.EncodeToString(digest.Sum(bytes))
	return result
}
