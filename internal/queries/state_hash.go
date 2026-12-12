package queries

var HabitsSQL = `
SELECT id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at
FROM server_habits
WHERE user_id_hash=?1
ORDER BY id`
var HabitDaysSQL = `
SELECT habit_id,local_date,completed,count,updated_at
FROM server_habit_days
WHERE user_id_hash=?1
ORDER BY habit_id,local_date`
var SessionsSQL = `
	SELECT id,started_at,local_date,topic,activity,source,rounds_hash,
	       mood_before,mood_after,energy,stress,note,tags,deleted_at,updated_at
	FROM server_sessions
	WHERE user_id_hash=?1
	ORDER BY id`
var RoundsSQL = `
SELECT round_index,breaths,hold_seconds
FROM server_session_rounds
WHERE user_id_hash=?1 AND session_id=?2
ORDER BY round_index`
var MeditationsSQL = `
SELECT id,session_id,duration_seconds,completed_at
FROM server_meditation_logs
WHERE user_id_hash=?1
ORDER BY id`
var SocialSQL = "\nSELECT kind,json,updated_at\nFROM server_social_snapshots\nWHERE user_id_hash=?1\nORDER BY kind"
var RecordsSQL = `
SELECT collection,id,key_id,nonce,ciphertext,updated_at,deleted_at,content_hash,schema_version,parent_id
FROM server_encrypted_records
WHERE user_id_hash=?1
ORDER BY collection,id`
var AllRoundsSQL = `SELECT r.session_id,r.round_index,r.breaths,r.hold_seconds
FROM server_session_rounds r JOIN server_sessions s
    ON s.user_id_hash=r.user_id_hash AND s.id=r.session_id
WHERE s.user_id_hash=?1 ORDER BY s.id,r.round_index
`
var HabitsFormat = "habit\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%s\n"
var HabitDaysFormat = "habit_day\t%s\t%d\t%d\t%d\t%s\n"
var SessionsFormat = "session\t%s\t%s\t%d\t%s\t%d\t%s\t%s\t%d\t%d\t%d\t%d\t%s\t%s\t%d\t%s\n"
var RoundsFormat = "round\t%s\t%d\t%d\t%d\n"
var MeditationsFormat = "meditation_log\t%s\t%s\t%d\t%s\n"
var SocialFormat = "social_cache\t%s\t%s\t%s\n"
var RecordsFormat = "encrypted_record\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\t%d\t%s\n"
