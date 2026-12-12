package records

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"

	"mesh/internal/dbutil"
)

type HashResult struct {
	Value string
	Error error
}

func StateHashHabits(database *sql.DB, ctx context.Context, writer io.Writer, userID string) error {
	arguments := [1]any{userID}
	queried := dbutil.Query(database, ctx, `
SELECT id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at
FROM server_habits
WHERE user_id_hash=?1
ORDER BY id`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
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
		err := rows.Scan(destinations...)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "habit\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%s\n", id, name, int(colorR), int(colorG), int(colorB), int(syncMode), int(syncActivity), int(counterEnabled), int(sortOrder), int64(deletedAt), updatedAt)
	}
	return rows.Err()
}

func StateHashHabitDays(database *sql.DB, ctx context.Context, writer io.Writer, userID string) error {
	arguments := [1]any{userID}
	queried := dbutil.Query(database, ctx, `
SELECT habit_id,local_date,completed,count,updated_at
FROM server_habit_days
WHERE user_id_hash=?1
ORDER BY habit_id,local_date`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
		habitID := ""
		updatedAt := ""
		var localDate = 0
		var completed = 0
		var count = 0
		destinations := []any{&habitID, &localDate, &completed, &count, &updatedAt}
		err := rows.Scan(destinations...)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "habit_day\t%s\t%d\t%d\t%d\t%s\n", habitID, int(localDate), int(completed), int(count), updatedAt)
	}
	return rows.Err()
}

func StateHashSessions(database *sql.DB, ctx context.Context, writer io.Writer, userID string) error {
	arguments := [1]any{userID}
	queried := dbutil.Query(database, ctx, `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1
	ORDER BY id`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	sessionIDs := make([]string, 0)
	for rows.Next() {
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
		err := rows.Scan(destinations...)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "session\t%s\t%s\t%d\t%s\t%d\t%s\t%s\t%d\t%d\t%d\t%d\t%s\t%s\t%d\t%s\n", id, startedAt, int(localDate), topic, int(activity), source, roundsHash, int(moodBefore), int(moodAfter), int(energy), int(stress), note, tags, int64(deletedAt), updatedAt)
		sessionIDs = append(sessionIDs, id)
	}
	err := rows.Err()
	if err != nil {
		return err
	}
	err = rows.Close()
	if err != nil {
		return err
	}
	for _, id := range sessionIDs {
		err = StateHashRounds(database, ctx, writer, userID, id)
		if err != nil {
			return err
		}
	}
	return nil
}

func StateHashRounds(database *sql.DB, ctx context.Context, writer io.Writer, userID string, sessionID string) error {
	arguments := [2]any{userID, sessionID}
	queried := dbutil.Query(database, ctx, `
SELECT round_index,breaths,hold_seconds
FROM server_session_rounds
WHERE user_id_hash=?1 AND session_id=?2
ORDER BY round_index`, arguments[:2:2])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
		var roundIndex = 0
		var breaths = 0
		var holdSeconds = 0
		destinations := []any{&roundIndex, &breaths, &holdSeconds}
		err := rows.Scan(destinations...)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "round\t%s\t%d\t%d\t%d\n", sessionID, int(roundIndex), int(breaths), int(holdSeconds))
	}
	return rows.Err()
}

func StateHashMeditations(database *sql.DB, ctx context.Context, writer io.Writer, userID string) error {
	arguments := [1]any{userID}
	queried := dbutil.Query(database, ctx, `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1
ORDER BY id`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
		id := ""
		sessionID := ""
		completedAt := ""
		var durationSeconds = 0
		destinations := []any{&id, &sessionID, &durationSeconds, &completedAt}
		err := rows.Scan(destinations...)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "meditation_log\t%s\t%s\t%d\t%s\n", id, sessionID, int(durationSeconds), completedAt)
	}
	return rows.Err()
}

func StateHashSocial(database *sql.DB, ctx context.Context, writer io.Writer, userID string) error {
	arguments := []any{userID}
	queried := dbutil.Query(database, ctx, "\nSELECT kind,json,updated_at\nFROM server_social_snapshots\nWHERE user_id_hash=?1\nORDER BY kind", arguments)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
		kind := ""
		payload := ""
		updatedAt := ""
		destinations := []any{&kind, &payload, &updatedAt}
		err := rows.Scan(destinations...)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "social_cache\t%s\t%s\t%s\n", kind, payload, updatedAt)
	}
	return rows.Err()
}

func StateHashRecords(database *sql.DB, ctx context.Context, writer io.Writer, userID string) error {
	arguments := [1]any{userID}
	queried := dbutil.Query(database, ctx, `
SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id
FROM server_encrypted_records
WHERE user_id_hash=?1
ORDER BY collection,id`, arguments[:1:1])
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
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
		err := rows.Scan(destinations...)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(writer, "encrypted_record\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\t%d\t%s\n", collection, id, keyID, nonce, ciphertext, updatedAt, int64(deletedAt), contentHash, int(schemaVersion), parentID)
	}
	return rows.Err()
}

func StateHashState(database *sql.DB, ctx context.Context, userID string) HashResult {
	var result HashResult
	digest := sha256.New()
	writer := io.Writer(digest)
	result.Error = StateHashHabits(database, ctx, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = StateHashHabitDays(database, ctx, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = StateHashSessions(database, ctx, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = StateHashMeditations(database, ctx, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = StateHashSocial(database, ctx, writer, userID)
	if result.Error != nil {
		return result
	}
	result.Error = StateHashRecords(database, ctx, writer, userID)
	if result.Error != nil {
		return result
	}
	var bytes []byte
	result.Value = hex.EncodeToString(digest.Sum(bytes))
	return result
}
