package queries

var CleanupQuery = `
DELETE FROM server_habit_days
WHERE user_id_hash=?1
  AND NOT EXISTS (
	SELECT 1 FROM server_habits h
	WHERE h.user_id_hash=server_habit_days.user_id_hash
	  AND h.id=server_habit_days.habit_id
  )
  AND (
	(completed=0 AND count=0)
	OR EXISTS (
		SELECT 1 FROM server_sync_ops op
		WHERE op.user_id_hash=server_habit_days.user_id_hash
		  AND op.entity_type='habit'
		  AND op.entity_id=server_habit_days.habit_id
		  AND op.op_type='delete'
	)
  )`
var AllAccountsQuery = "SELECT user_id_hash FROM server_users ORDER BY user_id_hash"
var AllIDsQuery = "\nSELECT id\nFROM server_habits\nWHERE user_id_hash=?1\nORDER BY sort_order,id"
var OperationsQuery = `
SELECT op_id,entity_id,payload_json
FROM server_sync_ops
WHERE user_id_hash=?1
  AND entity_type IN ('habit','habit_day')
ORDER BY server_version,op_id`
var UpdateOperationQuery = "\nUPDATE server_sync_ops\nSET entity_id=?3,payload_json=?4\nWHERE user_id_hash=?1 AND op_id=?2"
var ExistsQuery = "\nSELECT EXISTS(SELECT 1 FROM server_habits WHERE user_id_hash=?1 AND id=?2)"
var RenameQuery = "\nUPDATE server_habits\nSET id=?3\nWHERE user_id_hash=?1 AND id=?2"
var MergeHabitQuery = `
UPDATE server_habits
SET name=CASE WHEN name='' THEN (SELECT name FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2) ELSE name END,
	color_r=CASE WHEN color_r=0 THEN (SELECT color_r FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2) ELSE color_r END,
	color_g=CASE WHEN color_g=0 THEN (SELECT color_g FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2) ELSE color_g END,
	color_b=CASE WHEN color_b=0 THEN (SELECT color_b FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2) ELSE color_b END,
	sync_mode=MAX(sync_mode,(SELECT sync_mode FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2)),
	sync_activity=(sync_activity | (SELECT sync_activity FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2)),
	counter_enabled=MAX(counter_enabled,(SELECT counter_enabled FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2)),
	sort_order=MIN(sort_order,(SELECT sort_order FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2)),
	deleted_at=CASE WHEN deleted_at=0 THEN 0 ELSE MIN(deleted_at,(SELECT deleted_at FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2)) END,
	updated_at=MAX(updated_at,(SELECT updated_at FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2)),
	server_version=MAX(server_version,(SELECT server_version FROM server_habits d WHERE d.user_id_hash=?1 AND d.id=?2))
WHERE user_id_hash=?1 AND id=?3`
var DeleteHabitQuery = "\nDELETE FROM server_habits\nWHERE user_id_hash=?1 AND id=?2"
var MergeDaysQuery = `
INSERT INTO server_habit_days(user_id_hash,habit_id,local_date,completed,count,updated_at,server_version)
SELECT user_id_hash,?3,local_date,completed,count,updated_at,server_version
FROM server_habit_days
WHERE user_id_hash=?1 AND habit_id=?2
ON CONFLICT(user_id_hash,habit_id,local_date) DO UPDATE SET
	completed=MAX(server_habit_days.completed,excluded.completed),
	count=MAX(server_habit_days.count,excluded.count),
	updated_at=MAX(server_habit_days.updated_at,excluded.updated_at),
	server_version=MAX(server_habit_days.server_version,excluded.server_version)`
var DeleteDaysQuery = "\nDELETE FROM server_habit_days\nWHERE user_id_hash=?1 AND habit_id=?2"
var LegacyDaysQuery = `
SELECT hd.habit_id, MAX(hd.updated_at), MAX(hd.server_version)
FROM server_habit_days hd
WHERE hd.user_id_hash=?1
  AND (hd.completed!=0 OR hd.count>0)
  AND NOT EXISTS (
	SELECT 1 FROM server_habits h
	WHERE h.user_id_hash=hd.user_id_hash
	  AND h.id=hd.habit_id
  )
  AND NOT EXISTS (
	SELECT 1 FROM server_sync_ops op
	WHERE op.user_id_hash=hd.user_id_hash
	  AND op.entity_type='habit'
	  AND op.entity_id=hd.habit_id
	  AND op.op_type='delete'
  )
GROUP BY hd.habit_id
ORDER BY hd.habit_id`
var RecoverHabitQuery = `
INSERT INTO server_habits(user_id_hash,id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at,server_version)
VALUES(?1,?2,?3,99,196,165,0,0,0,?4,0,?5,?6)
ON CONFLICT(user_id_hash,id) DO NOTHING`
