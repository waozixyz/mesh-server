package queries

var HabitsSince = `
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
ORDER BY server_version,sort_order,id`
var HabitDaysSince = `
SELECT habit_id,local_date,completed,count,updated_at
FROM server_habit_days
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,habit_id,local_date`
var SessionsSince = `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1 AND server_version>?2
	ORDER BY server_version,started_at,id`
var SessionRounds = `
SELECT round_index,breaths,hold_seconds
FROM server_session_rounds
WHERE user_id_hash=?1 AND session_id=?2
ORDER BY round_index`
var MeditationsSince = `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,completed_at,id`
var SocialSince = `
SELECT kind,json,updated_at
FROM server_social_snapshots
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,kind`
var RecordsSince = `
SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id,free_bytes
FROM server_encrypted_records
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,collection,id`
var OperationsSince = `
SELECT op_id,client_id,seq,entity_type,entity_id,local_date,op_type,payload_json,created_at
FROM server_sync_ops
WHERE user_id_hash=?1 AND server_version>?2
ORDER BY server_version,client_id,seq,op_id`
var CleanHabits = `
SELECT id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at
FROM server_habits
WHERE user_id_hash=?1 AND deleted_at=0
ORDER BY sort_order,id`
var CleanHabitDays = `
SELECT hd.habit_id,h.name,hd.local_date,hd.completed,hd.count,hd.updated_at
FROM server_habit_days hd
JOIN server_habits h ON h.user_id_hash=hd.user_id_hash AND h.id=hd.habit_id
WHERE hd.user_id_hash=?1
  AND h.deleted_at=0
  AND (hd.completed!=0 OR hd.count>0)
ORDER BY hd.local_date DESC,h.sort_order,hd.habit_id`
var CleanSessions = `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1 AND deleted_at=0
	ORDER BY started_at DESC,id`
var CleanMeditations = `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1
ORDER BY completed_at DESC,id`
