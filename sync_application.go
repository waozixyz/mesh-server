package main

type SyncApplicationResult struct {
	Value    SyncResult
	Accepted []string
	Storage  AccountStorage
	Error    Error
}

type OperationsWriteResult struct {
	Value []string
	Error Error
}

type OperationExistsResult struct {
	Value bool
	Error Error
}

func syncApplicationOperationExists(transaction *SQLTransaction, context Context, userID string, operationID string) OperationExistsResult {
	var result OperationExistsResult
	var exists = 0
	arguments := [2]any{userID, operationID}
	destinations := [1]any{&exists}
	row := sqlQueryRowTx(transaction, context, "SELECT EXISTS(SELECT 1 FROM server_sync_ops WHERE user_id_hash=?1 AND op_id=?2)", arguments[:2:2])
	result.Error = sqlScanRow(row, destinations[:1:1])
	result.Value = exists != 0
	return result
}

func syncApplicationMaterializeOperation(transaction *SQLTransaction, context Context, userID string, operation SyncOp, result *SyncResult) Error {
	bytes := []byte(operation.Payload)
	switch operation.EntityType {
	case "habit":
		if len(bytes) == 0 {
			return errorsNew("habit op missing payload")
		}
		var habit Habit
		err := jsonUnmarshal(bytes, &habit)
		if err != nil {
			return err
		}
		if habit.ID == "" {
			habit.ID = operation.EntityID
		}
		if operation.OpType == "delete" && habit.DeletedAt <= 0 {
			habit.DeletedAt = timeUnix(timeNow())
		}
		if habit.DeletedAt > 0 || operation.OpType == "delete" {
			deleted := syncWritesDeleteHabit(transaction, context, userID, habit)
			if deleted.Error != nil {
				return deleted.Error
			}
			result.Habits += deleted.Applied
			return nil
		}
		written := syncWritesUpsertHabitOp(transaction, context, userID, habit)
		if written.Error != nil {
			return written.Error
		}
		result.Habits += written.Applied
	case "habit_day":
		if len(bytes) == 0 {
			return errorsNew("habit_day op missing payload")
		}
		var day HabitDay
		err := jsonUnmarshal(bytes, &day)
		if err != nil {
			return err
		}
		if day.HabitID == "" {
			day.HabitID = operation.EntityID
		}
		if day.LocalDate == 0 {
			day.LocalDate = operation.LocalDate
		}
		if operation.OpType == "delete" {
			deleted := syncWritesDeleteHabitDay(transaction, context, userID, day)
			if deleted.Error != nil {
				return deleted.Error
			}
			result.HabitDays += deleted.Applied
			return nil
		}
		written := syncWritesUpsertDayOp(transaction, context, userID, day)
		if written.Error != nil {
			return written.Error
		}
		result.HabitDays += written.Applied
	case "session":
		if len(bytes) == 0 {
			return errorsNew("session op missing payload")
		}
		var session Session
		err := jsonUnmarshal(bytes, &session)
		if err != nil {
			return err
		}
		if session.ID == "" {
			session.ID = operation.EntityID
		}
		if operation.OpType == "delete" && session.DeletedAt <= 0 {
			session.DeletedAt = timeUnix(timeNow())
		}
		if session.DeletedAt > 0 || operation.OpType == "delete" {
			deleted := syncWritesDeleteSession(transaction, context, userID, session)
			if deleted.Error != nil {
				return deleted.Error
			}
			result.Sessions += deleted.Applied
			return nil
		}
		written := syncWritesUpsertSession(transaction, context, userID, session)
		if written.Error != nil {
			return written.Error
		}
		result.Sessions += written.Applied
	case "social_snapshots":
		return errorsNew("social_cache is server-owned")
	default:
		version := accountStateNextVersion(transaction, context, userID)
		return version.Error
	}
	return nil
}

func syncApplicationApplyOperations(transaction *SQLTransaction, context Context, userID string, operations []SyncOp, applied *SyncResult) OperationsWriteResult {
	var result OperationsWriteResult
	accepted := make([]string, 0)
	for _, operation := range operations {
		if operation.OpID == "" || operation.ClientID == "" || operation.Seq <= 0 {
			result.Error = errorsNew("invalid sync op identity")
			return result
		}
		exists := syncApplicationOperationExists(transaction, context, userID, operation.OpID)
		result.Error = exists.Error
		if result.Error != nil {
			return result
		}
		if exists.Value {
			accepted = append(accepted, operation.OpID)
			continue
		}
		result.Error = habitIdCanonicalizeOperation(transaction, context, userID, &operation)
		if result.Error != nil {
			return result
		}
		result.Error = syncApplicationMaterializeOperation(transaction, context, userID, operation, applied)
		if result.Error != nil {
			return result
		}
		version := accountStateCurrentVersionTx(transaction, context, userID)
		result.Error = version.Error
		if result.Error != nil {
			return result
		}
		if version.Value <= 0 {
			version = accountStateNextVersion(transaction, context, userID)
			result.Error = version.Error
			if result.Error != nil {
				return result
			}
		}
		payload := string([]byte(operation.Payload))
		createdAt := timestampNormalizeTime(operation.CreatedAt, "")
		arguments := [11]any{userID, operation.OpID, operation.ClientID, operation.Seq, operation.EntityType, operation.EntityID, operation.LocalDate, operation.OpType, payload, createdAt, version.Value}
		inserted := sqlExecTx(transaction, context, `
INSERT INTO server_sync_ops(user_id_hash,op_id,client_id,seq,entity_type,entity_id,local_date,op_type,payload_json,created_at,server_version)
VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11)`, arguments[:11:11])
		result.Error = inserted.Error
		if result.Error != nil {
			return result
		}
		accepted = append(accepted, operation.OpID)
	}
	result.Value = accepted
	return result
}

func syncApplicationApply(database *Database, context Context, request SyncRequest, publicKey []byte, missingUser Error) SyncApplicationResult {
	return syncApplicationApplyWithinLimit(database, context, request, publicKey, missingUser, 0)
}

func syncApplicationApplyWithinLimit(database *Database, context Context, request SyncRequest, publicKey []byte, missingUser Error, storageLimit int64) SyncApplicationResult {
	var result SyncApplicationResult
	started := sqlBegin(database, context, nil)
	result.Error = started.Error
	if result.Error != nil {
		return result
	}
	transaction := started.Value
	defer ignoreCleanupError(transaction.Rollback)
	if !textIsNil(publicKey) {
		result.Error = accountStateUpsert(transaction, context, request.UserIDHash, publicKey)
	} else {
		result.Error = accountStateTouch(transaction, context, request.UserIDHash, missingUser)
	}
	if result.Error != nil {
		return result
	}
	var usedBefore int64 = 0
	if storageLimit > 0 {
		measured := accountStorageUsedTx(transaction, context, request.UserIDHash)
		result.Error = measured.Error
		if result.Error != nil {
			return result
		}
		usedBefore = measured.Value
	}
	if request.FullSyncRequested {
		result.Error = syncWritesReplaceData(transaction, context, request.UserIDHash, request.AppID)
		if result.Error != nil {
			return result
		}
	}
	if len(request.SocialCache) > 0 {
		result.Error = errorsNew("social_cache is server-owned")
		return result
	}
	for _, item := range request.EncryptedRecords {
		if !recordValidationValidForProtocol(item, request.ProtocolVersion) {
			result.Error = errorsNew("invalid encrypted record")
			return result
		}
	}
	var applied SyncResult
	var deletedHabits map[string]bool
	for _, item := range request.MeditationLogs {
		written := syncWritesUpsertMeditation(transaction, context, request.UserIDHash, item)
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
		applied.MeditationLogs += written.Applied
	}
	for _, habit := range request.Habits {
		originalID := habit.ID
		canonical := habitIdForWrite(transaction, context, request.UserIDHash, habit.ID, "legacy-write")
		result.Error = canonical.Error
		if result.Error != nil {
			return result
		}
		habit.ID = canonical.Value
		if request.Bootstrap && habit.DeletedAt > 0 {
			if deletedHabits == nil {
				deletedHabits = make(map[string]bool)
			}
			deletedHabits[habit.ID] = true
			if deletedHabits == nil {
				deletedHabits = make(map[string]bool)
			}
			deletedHabits[originalID] = true
			continue
		}
		if habit.DeletedAt > 0 {
			if deletedHabits == nil {
				deletedHabits = make(map[string]bool)
			}
			deletedHabits[habit.ID] = true
			if deletedHabits == nil {
				deletedHabits = make(map[string]bool)
			}
			deletedHabits[originalID] = true
			deleted := syncWritesDeleteHabit(transaction, context, request.UserIDHash, habit)
			result.Error = deleted.Error
			if result.Error != nil {
				return result
			}
			applied.Habits += deleted.Applied
			continue
		}
		written := syncWritesUpsertHabit(transaction, context, request.UserIDHash, habit)
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
		applied.Habits += written.Applied
	}
	for _, day := range request.HabitDays {
		if deletedHabits[day.HabitID] {
			continue
		}
		canonical := habitIdForWrite(transaction, context, request.UserIDHash, day.HabitID, "legacy-day-write")
		result.Error = canonical.Error
		if result.Error != nil {
			return result
		}
		day.HabitID = canonical.Value
		if deletedHabits[day.HabitID] {
			continue
		}
		written := syncWritesUpsertDay(transaction, context, request.UserIDHash, day)
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
		applied.HabitDays += written.Applied
	}
	for _, session := range request.Sessions {
		if request.Bootstrap && session.DeletedAt > 0 {
			continue
		}
		if session.DeletedAt > 0 {
			deleted := syncWritesDeleteSession(transaction, context, request.UserIDHash, session)
			result.Error = deleted.Error
			if result.Error != nil {
				return result
			}
			applied.Sessions += deleted.Applied
			continue
		}
		written := syncWritesUpsertSession(transaction, context, request.UserIDHash, session)
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
		applied.Sessions += written.Applied
	}
	for _, item := range request.EncryptedRecords {
		written := syncWritesUpsertRecord(transaction, context, request.UserIDHash, item)
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
		applied.EncryptedRecords += written.Applied
		result.Error = recordPackingSaveCurrent(transaction, context, request.UserIDHash, item, storageLimit)
		if result.Error != nil {
			return result
		}
	}
	operations := syncApplicationApplyOperations(transaction, context, request.UserIDHash, request.Ops, &applied)
	result.Error = operations.Error
	if result.Error != nil {
		return result
	}
	if storageLimit > 0 {
		usedAfter := accountStorageUsedTx(transaction, context, request.UserIDHash)
		result.Error = usedAfter.Error
		if result.Error != nil {
			return result
		}
		result.Storage = accountStorageReport(usedAfter.Value, storageLimit)
		if accountStorageExceeds(usedBefore, usedAfter.Value, storageLimit) {
			result.Storage = accountStorageReport(usedBefore, storageLimit)
			result.Error = ErrStorageFull
			return result
		}
	}
	result.Error = sqlCommit(transaction)
	if result.Error == nil {
		result.Value = applied
		result.Accepted = operations.Value
	}
	return result
}
