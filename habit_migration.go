package main

type MigrationResult struct {
	Changed bool
	Error   Error
}

type MigrationStringsResult struct {
	Value []string
	Error Error
}

type MigrationExistsResult struct {
	Value int
	Error Error
}

type StoredHabitOperation struct {
	ID       string
	EntityID string
	Payload  string
}

type StoredHabitOperationsResult struct {
	Value []StoredHabitOperation
	Error Error
}

type LegacyHabit struct {
	ID            string
	UpdatedAt     string
	ServerVersion int64
}

type LegacyHabitsResult struct {
	Value []LegacyHabit
	Error Error
}

var SunMarkerQuery = "\nSELECT EXISTS(SELECT 1 FROM server_habit_id_migrations WHERE user_id_hash=?1 AND old_id=?2)"
var SunHabitQuery = "\nSELECT sync_activity,deleted_at\nFROM server_habits\nWHERE user_id_hash=?1 AND id=?2"
var SunAbsentQuery = `
INSERT OR IGNORE INTO server_habit_id_migrations(user_id_hash,old_id,new_id,source)
VALUES(?1,?2,?3,'not-present')`
var SunOtherQuery = `
INSERT OR IGNORE INTO server_habit_id_migrations(user_id_hash,old_id,new_id,source)
VALUES(?1,?2,?3,'not-sun-salutation')`
var SunRenameDaysQuery = "\nUPDATE server_habit_days\nSET habit_id=?3\nWHERE user_id_hash=?1 AND habit_id=?2"
var SunCompleteQuery = `
INSERT OR REPLACE INTO server_habit_id_migrations(user_id_hash,old_id,new_id,source)
VALUES(?1,?2,?3,'protocol-v3')`

func habitMigrationReadStrings(rows *Rows) MigrationStringsResult {
	var result MigrationStringsResult
	defer ignoreCleanupError(rows.Close)
	values := make([]string, 0)
	for sqlNext(rows) {
		value := ""
		destinations := []any{&value}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, value)
	}
	result.Error = sqlRowsError(rows)
	if result.Error == nil {
		result.Value = values
	}
	return result
}

func habitMigrationReadOperations(rows *Rows) StoredHabitOperationsResult {
	var result StoredHabitOperationsResult
	defer ignoreCleanupError(rows.Close)
	values := make([]StoredHabitOperation, 0)
	for sqlNext(rows) {
		var value StoredHabitOperation
		destinations := []any{&value.ID, &value.EntityID, &value.Payload}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, value)
	}
	result.Error = sqlRowsError(rows)
	if result.Error == nil {
		result.Value = values
	}
	return result
}

func habitMigrationReadLegacyHabits(rows *Rows) LegacyHabitsResult {
	var result LegacyHabitsResult
	defer ignoreCleanupError(rows.Close)
	values := make([]LegacyHabit, 0)
	for sqlNext(rows) {
		var value LegacyHabit
		destinations := []any{&value.ID, &value.UpdatedAt, &value.ServerVersion}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		values = append(values, value)
	}
	result.Error = sqlRowsError(rows)
	if result.Error == nil {
		result.Value = values
	}
	return result
}

func habitMigrationExists(transaction *SQLTransaction, context Context, query string, userID string, id string) MigrationExistsResult {
	var result MigrationExistsResult
	arguments := [2]any{userID, id}
	destinations := [1]any{&result.Value}
	row := sqlQueryRowTx(transaction, context, query, arguments[:2:2])
	result.Error = sqlScanRow(row, destinations[:1:1])
	return result
}

func habitMigrationCleanupDays(transaction *SQLTransaction, context Context, userID string) MigrationResult {
	var result MigrationResult
	arguments := [1]any{userID}
	deleted := sqlExecTx(transaction, context, `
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
  )`, arguments[:1:1])
	result.Error = deleted.Error
	if result.Error == nil {
		result.Changed = accountStateAffected(deleted.Value) > 0
	}
	return result
}

func habitMigrationCleanup(database *Database, context Context, userID string) Error {
	started := sqlBegin(database, context, nil)
	if started.Error != nil {
		return started.Error
	}
	transaction := started.Value
	defer ignoreCleanupError(transaction.Rollback)
	cleaned := habitMigrationCleanupDays(transaction, context, userID)
	if cleaned.Error != nil {
		return cleaned.Error
	}
	if cleaned.Changed {
		version := accountStateNextVersion(transaction, context, userID)
		if version.Error != nil {
			return version.Error
		}
	}
	return sqlCommit(transaction)
}

func habitMigrationMergeRows(transaction *SQLTransaction, context Context, userID string, keeperID string, duplicateID string) Error {
	if keeperID == duplicateID {
		return nil
	}
	keeper := habitMigrationExists(transaction, context, "\nSELECT EXISTS(SELECT 1 FROM server_habits WHERE user_id_hash=?1 AND id=?2)", userID, keeperID)
	if keeper.Error != nil {
		return keeper.Error
	}
	duplicate := habitMigrationExists(transaction, context, "\nSELECT EXISTS(SELECT 1 FROM server_habits WHERE user_id_hash=?1 AND id=?2)", userID, duplicateID)
	if duplicate.Error != nil {
		return duplicate.Error
	}
	arguments := [3]any{userID, duplicateID, keeperID}
	if duplicate.Value != 0 {
		if keeper.Value == 0 {
			renamed := sqlExecTx(transaction, context, "\nUPDATE server_habits\nSET id=?3\nWHERE user_id_hash=?1 AND id=?2", arguments[:3:3])
			if renamed.Error != nil {
				return renamed.Error
			}
		} else {
			merged := sqlExecTx(transaction, context, `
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
WHERE user_id_hash=?1 AND id=?3`, arguments[:3:3])
			if merged.Error != nil {
				return merged.Error
			}
			removed := sqlExecTx(transaction, context, "\nDELETE FROM server_habits\nWHERE user_id_hash=?1 AND id=?2", arguments[:2:2])
			if removed.Error != nil {
				return removed.Error
			}
		}
	}
	days := sqlExecTx(transaction, context, `
INSERT INTO server_habit_days(user_id_hash,habit_id,local_date,completed,count,updated_at,server_version)
SELECT user_id_hash,?3,local_date,completed,count,updated_at,server_version
FROM server_habit_days
WHERE user_id_hash=?1 AND habit_id=?2
ON CONFLICT(user_id_hash,habit_id,local_date) DO UPDATE SET
	completed=MAX(server_habit_days.completed,excluded.completed),
	count=MAX(server_habit_days.count,excluded.count),
	updated_at=MAX(server_habit_days.updated_at,excluded.updated_at),
	server_version=MAX(server_habit_days.server_version,excluded.server_version)`, arguments[:3:3])
	if days.Error != nil {
		return days.Error
	}
	deleted := sqlExecTx(transaction, context, "\nDELETE FROM server_habit_days\nWHERE user_id_hash=?1 AND habit_id=?2", arguments[:2:2])
	return deleted.Error
}

func habitMigrationCanonicalizeOperations(transaction *SQLTransaction, context Context, userID string) MigrationResult {
	var result MigrationResult
	arguments := [1]any{userID}
	queried := sqlQueryTx(transaction, context, `
SELECT op_id,entity_id,payload_json
FROM server_sync_ops
WHERE user_id_hash=?1
  AND entity_type IN ('habit','habit_day')
ORDER BY server_version,op_id`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	operations := habitMigrationReadOperations(queried.Value)
	result.Error = operations.Error
	if result.Error != nil {
		return result
	}
	changed := false
	for _, operation := range operations.Value {
		canonical := habitIdForRead(transaction, context, userID, operation.EntityID)
		result.Error = canonical.Error
		if result.Error != nil {
			return result
		}
		if !canonical.Mapped {
			continue
		}
		payload := habitIdRewritePayload(RawJSON([]byte(operation.Payload)), canonical.Value)
		values := []any{userID, operation.ID, canonical.Value, string([]byte(payload))}
		updated := sqlExecTx(transaction, context, "\nUPDATE server_sync_ops\nSET entity_id=?3,payload_json=?4\nWHERE user_id_hash=?1 AND op_id=?2", values)
		result.Error = updated.Error
		if result.Error != nil {
			return result
		}
		changed = changed || accountStateAffected(updated.Value) > 0
	}
	result.Changed = changed
	return result
}

func habitMigrationCanonicalizeIDs(transaction *SQLTransaction, context Context, userID string) MigrationResult {
	var result MigrationResult
	arguments := []any{userID}
	queried := sqlQueryTx(transaction, context, "\nSELECT id\nFROM server_habits\nWHERE user_id_hash=?1\nORDER BY sort_order,id", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	identifiersToMigrate := habitMigrationReadStrings(queried.Value)
	result.Error = identifiersToMigrate.Error
	if result.Error != nil {
		return result
	}
	changed := false
	for _, oldID := range identifiersToMigrate.Value {
		if oldID == "" || habitIdIsCanonical(oldID) {
			continue
		}
		canonical := habitIdForWrite(transaction, context, userID, oldID, "protocol-v3-canonical")
		result.Error = canonical.Error
		if result.Error != nil {
			return result
		}
		if canonical.Value == oldID {
			continue
		}
		result.Error = habitMigrationMergeRows(transaction, context, userID, canonical.Value, oldID)
		if result.Error != nil {
			return result
		}
		changed = changed || canonical.Mapped
	}
	operations := habitMigrationCanonicalizeOperations(transaction, context, userID)
	result.Error = operations.Error
	if result.Error == nil {
		result.Changed = changed || operations.Changed
	}
	return result
}

func habitMigrationDisplayName(id string) string {
	name := habitRecoveryNameDisplayName(id)
	return string(name.Data[0:name.Count])

}

func habitMigrationMaterializeDays(transaction *SQLTransaction, context Context, userID string) MigrationResult {
	var result MigrationResult
	arguments := [1]any{userID}
	queried := sqlQueryTx(transaction, context, `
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
ORDER BY hd.habit_id`, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	habits := habitMigrationReadLegacyHabits(queried.Value)
	result.Error = habits.Error
	if result.Error != nil {
		return result
	}
	changed := false
	{
		value_4 := habits.Value[:]
		loop_view_13 := value_4[:len(value_4):len(value_4)]
		loop_count_13 := int64(len(loop_view_13))
		var loop_cursor_13 int64 = 0
		for loop_cursor_13 < loop_count_13 {
			loop_index_13 := loop_cursor_13
			habit := loop_view_13[loop_index_13]
			index := loop_index_13
			updatedAt := timestampNormalizeTime(habit.UpdatedAt, "")
			if updatedAt == "" {
				updatedAt = timeFormat(timeUTC(timeNow()), "2006-01-02T15:04:05Z07:00")
			}
			canonical := habitIdForWrite(transaction, context, userID, habit.ID, "protocol-v3-orphan")
			result.Error = canonical.Error
			if result.Error != nil {
				return result
			}
			values := [6]any{userID, canonical.Value, habitMigrationDisplayName(habit.ID), 1000 + int(index), updatedAt, habit.ServerVersion}
			written := sqlExecTx(transaction, context, `
INSERT INTO server_habits(user_id_hash,id,name,color_r,color_g,color_b,sync_mode,sync_activity,counter_enabled,sort_order,deleted_at,updated_at,server_version)
VALUES(?1,?2,?3,99,196,165,0,0,0,?4,0,?5,?6)
ON CONFLICT(user_id_hash,id) DO NOTHING`, values[:6:6])
			result.Error = written.Error
			if result.Error != nil {
				return result
			}
			changed = changed || accountStateAffected(written.Value) > 0
			result.Error = habitMigrationMergeRows(transaction, context, userID, canonical.Value, habit.ID)
			if result.Error != nil {
				return result
			}
			loop_cursor_13++
		}
	}
	result.Changed = changed
	return result
}

func habitMigrationAccount(database *Database, context Context, userID string) Error {
	started := sqlBegin(database, context, nil)
	if started.Error != nil {
		return started.Error
	}
	transaction := started.Value
	defer ignoreCleanupError(transaction.Rollback)
	canonicalized := habitMigrationCanonicalizeIDs(transaction, context, userID)
	if canonicalized.Error != nil {
		return canonicalized.Error
	}
	materialized := habitMigrationMaterializeDays(transaction, context, userID)
	if materialized.Error != nil {
		return materialized.Error
	}
	cleaned := habitMigrationCleanupDays(transaction, context, userID)
	if cleaned.Error != nil {
		return cleaned.Error
	}
	if canonicalized.Changed || materialized.Changed || cleaned.Changed {
		version := accountStateNextVersion(transaction, context, userID)
		if version.Error != nil {
			return version.Error
		}
	}
	return sqlCommit(transaction)
}

func habitMigrationForProtocol(database *Database, context Context, userID string, protocol int) Error {
	if protocol < 3 {
		return nil
	}
	return habitMigrationAccount(database, context, userID)
}

func habitMigrationAllAccounts(database *Database, context Context) Error {
	queried := sqlQuery(database, context, "SELECT user_id_hash FROM server_users ORDER BY user_id_hash", nil)
	if queried.Error != nil {
		return queried.Error
	}
	users := habitMigrationReadStrings(queried.Value)
	if users.Error != nil {
		return users.Error
	}
	for _, userID := range users.Value {
		err := habitMigrationAccount(database, context, userID)
		if err != nil {
			return err
		}
	}
	return nil
}

func habitMigrationSunSalutation(transaction *SQLTransaction, context Context, userID string) MigrationResult {
	var result MigrationResult
	oldID := "yoga"
	newID := "sun-salutation"
	marker := habitMigrationExists(transaction, context, "\nSELECT EXISTS(SELECT 1 FROM server_habit_id_migrations WHERE user_id_hash=?1 AND old_id=?2)", userID, oldID)
	result.Error = marker.Error
	if result.Error != nil || marker.Value != 0 {
		return result
	}
	var activity = 0
	var deletedAt int64 = 0
	arguments := [3]any{userID, oldID, newID}
	destinations := [2]any{&activity, &deletedAt}
	row := sqlQueryRowTx(transaction, context, "\nSELECT sync_activity,deleted_at\nFROM server_habits\nWHERE user_id_hash=?1 AND id=?2", arguments[:2:2])
	scanned := sqlScanRow(row, destinations[:2:2])
	if errorsIs(scanned, sqlNoRows()) {
		written := sqlExecTx(transaction, context, `
INSERT OR IGNORE INTO server_habit_id_migrations(user_id_hash,old_id,new_id,source)
VALUES(?1,?2,?3,'not-present')`, arguments[:3:3])
		result.Error = written.Error
		return result
	}
	result.Error = scanned
	if result.Error != nil {
		return result
	}
	if deletedAt != 0 || (activity&4) == 0 {
		written := sqlExecTx(transaction, context, `
INSERT OR IGNORE INTO server_habit_id_migrations(user_id_hash,old_id,new_id,source)
VALUES(?1,?2,?3,'not-sun-salutation')`, arguments[:3:3])
		result.Error = written.Error
		return result
	}
	existing := habitMigrationExists(transaction, context, "\nSELECT EXISTS(SELECT 1 FROM server_habits WHERE user_id_hash=?1 AND id=?2)", userID, newID)
	result.Error = existing.Error
	if result.Error != nil {
		return result
	}
	if existing.Value == 0 {
		renamed := sqlExecTx(transaction, context, "\nUPDATE server_habits\nSET id=?3\nWHERE user_id_hash=?1 AND id=?2", arguments[:3:3])
		result.Error = renamed.Error
		if result.Error != nil {
			return result
		}
		days := sqlExecTx(transaction, context, "\nUPDATE server_habit_days\nSET habit_id=?3\nWHERE user_id_hash=?1 AND habit_id=?2", arguments[:3:3])
		result.Error = days.Error
		if result.Error != nil {
			return result
		}
	} else {
		days := sqlExecTx(transaction, context, `
INSERT INTO server_habit_days(user_id_hash,habit_id,local_date,completed,count,updated_at,server_version)
SELECT user_id_hash,?3,local_date,completed,count,updated_at,server_version
FROM server_habit_days
WHERE user_id_hash=?1 AND habit_id=?2
ON CONFLICT(user_id_hash,habit_id,local_date) DO UPDATE SET
	completed=MAX(server_habit_days.completed,excluded.completed),
	count=MAX(server_habit_days.count,excluded.count),
	updated_at=MAX(server_habit_days.updated_at,excluded.updated_at),
	server_version=MAX(server_habit_days.server_version,excluded.server_version)`, arguments[:3:3])
		result.Error = days.Error
		if result.Error != nil {
			return result
		}
		removedDays := sqlExecTx(transaction, context, "\nDELETE FROM server_habit_days\nWHERE user_id_hash=?1 AND habit_id=?2", arguments[:2:2])
		result.Error = removedDays.Error
		if result.Error != nil {
			return result
		}
		removedHabit := sqlExecTx(transaction, context, "\nDELETE FROM server_habits\nWHERE user_id_hash=?1 AND id=?2", arguments[:2:2])
		result.Error = removedHabit.Error
		if result.Error != nil {
			return result
		}
	}
	completed := sqlExecTx(transaction, context, `
INSERT OR REPLACE INTO server_habit_id_migrations(user_id_hash,old_id,new_id,source)
VALUES(?1,?2,?3,'protocol-v3')`, arguments[:3:3])
	result.Error = completed.Error
	result.Changed = result.Error == nil
	return result
}
