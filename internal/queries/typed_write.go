package queries

var UpsertSession = `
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
	WHERE excluded.updated_at >= server_sessions.updated_at`
var InsertRound = `
INSERT INTO server_session_rounds(user_id_hash,session_id,round_index,breaths,hold_seconds)
VALUES(?1,?2,?3,?4,?5)`
var DeleteHabit = "\nDELETE FROM server_habits\nWHERE user_id_hash=?1 AND id=?2 AND updated_at<=?3"
var DeleteHabitDays = "\nDELETE FROM server_habit_days\nWHERE user_id_hash=?1 AND habit_id=?2"
var DeleteHabitDay = `
DELETE FROM server_habit_days
WHERE user_id_hash=?1 AND habit_id=?2 AND local_date=?3 AND updated_at<=?4`
var DeleteSession = "\nDELETE FROM server_sessions\nWHERE user_id_hash=?1 AND id=?2 AND updated_at<=?3"
var DeleteSessionRounds = "\nDELETE FROM server_session_rounds\nWHERE user_id_hash=?1 AND session_id=?2"
var UpsertMeditation = `
INSERT INTO server_meditation_logs(user_id_hash,id,session_id,duration_seconds,completed_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6)
ON CONFLICT(user_id_hash,id) DO NOTHING`
var UpsertHabit = `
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
WHERE excluded.updated_at >= server_habits.updated_at`
var UpsertDay = `
INSERT INTO server_habit_days(user_id_hash,habit_id,local_date,completed,count,updated_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6,?7)
ON CONFLICT(user_id_hash,habit_id,local_date) DO UPDATE SET
	completed=excluded.completed,
	count=excluded.count,
	updated_at=excluded.updated_at,
	server_version=excluded.server_version
WHERE excluded.updated_at >= server_habit_days.updated_at`
var UpsertDayOp = `
INSERT INTO server_habit_days(user_id_hash,habit_id,local_date,completed,count,updated_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6,?7)
ON CONFLICT(user_id_hash,habit_id,local_date) DO UPDATE SET
	completed=excluded.completed,count=excluded.count,updated_at=excluded.updated_at,server_version=excluded.server_version
WHERE excluded.updated_at >= server_habit_days.updated_at`
var UpsertHabitOp = `
INSERT INTO server_habits(user_id_hash,id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13)
ON CONFLICT(user_id_hash,id) DO UPDATE SET
	name=excluded.name,color_r=excluded.color_r,color_g=excluded.color_g,color_b=excluded.color_b,
	sync_mode=excluded.sync_mode,sync_activity=excluded.sync_activity,counter_enabled=excluded.counter_enabled,
	sort_order=excluded.sort_order,deleted_at=excluded.deleted_at,updated_at=excluded.updated_at,
	server_version=excluded.server_version
WHERE excluded.updated_at >= server_habits.updated_at`
