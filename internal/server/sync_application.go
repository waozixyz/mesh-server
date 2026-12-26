package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"mesh/internal/authn"
	"mesh/internal/date"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
)

type SyncApplicationResult struct {
	Value    protocol.SyncResult
	Accepted []string
	Storage  AccountStorage
	Error    error
}

type OperationsWriteResult struct {
	Value []string
	Error error
}

type OperationExistsResult struct {
	Value bool
	Error error
}

func syncApplicationOperationExists(transaction *sql.Tx, ctx context.Context, userID string, operationID string) OperationExistsResult {
	var result OperationExistsResult
	var exists = 0
	arguments := [2]any{userID, operationID}
	destinations := [1]any{&exists}
	row := transaction.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM server_sync_ops WHERE user_id_hash=?1 AND op_id=?2)", arguments[:2:2]...)
	result.Error = row.Scan(destinations[:1:1]...)
	result.Value = exists != 0
	return result
}

func syncApplicationMaterializeOperation(transaction *sql.Tx, ctx context.Context, userID string, operation SyncOp, result *protocol.SyncResult) error {
	bytes := []byte(operation.Payload)
	switch operation.EntityType {
	case "habit":
		if len(bytes) == 0 {
			return errors.New("habit op missing payload")
		}
		var habit protocol.Habit
		err := json.Unmarshal(bytes, &habit)
		if err != nil {
			return err
		}
		if habit.ID == "" {
			habit.ID = operation.EntityID
		}
		if operation.OpType == "delete" && habit.DeletedAt <= 0 {
			habit.DeletedAt = time.Now().Unix()
		}
		if habit.DeletedAt > 0 || operation.OpType == "delete" {
			deleted := syncWritesDeleteHabit(transaction, ctx, userID, habit)
			if deleted.Error != nil {
				return deleted.Error
			}
			result.Habits += deleted.Applied
			return nil
		}
		written := syncWritesUpsertHabitOp(transaction, ctx, userID, habit)
		if written.Error != nil {
			return written.Error
		}
		result.Habits += written.Applied
	case "habit_day":
		if len(bytes) == 0 {
			return errors.New("habit_day op missing payload")
		}
		var day protocol.HabitDay
		err := json.Unmarshal(bytes, &day)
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
			deleted := syncWritesDeleteHabitDay(transaction, ctx, userID, day)
			if deleted.Error != nil {
				return deleted.Error
			}
			result.HabitDays += deleted.Applied
			return nil
		}
		written := syncWritesUpsertDayOp(transaction, ctx, userID, day)
		if written.Error != nil {
			return written.Error
		}
		result.HabitDays += written.Applied
	case "session":
		if len(bytes) == 0 {
			return errors.New("session op missing payload")
		}
		var session protocol.Session
		err := json.Unmarshal(bytes, &session)
		if err != nil {
			return err
		}
		if session.ID == "" {
			session.ID = operation.EntityID
		}
		if operation.OpType == "delete" && session.DeletedAt <= 0 {
			session.DeletedAt = time.Now().Unix()
		}
		if session.DeletedAt > 0 || operation.OpType == "delete" {
			deleted := syncWritesDeleteSession(transaction, ctx, userID, session)
			if deleted.Error != nil {
				return deleted.Error
			}
			result.Sessions += deleted.Applied
			return nil
		}
		written := syncWritesUpsertSession(transaction, ctx, userID, session)
		if written.Error != nil {
			return written.Error
		}
		result.Sessions += written.Applied
	case "social_snapshots":
		return errors.New("social_cache is server-owned")
	default:
		version := authn.AccountStateNextVersion(transaction, ctx, userID)
		return version.Error
	}
	return nil
}

func syncApplicationApplyOperations(transaction *sql.Tx, ctx context.Context, userID string, operations []SyncOp, applied *protocol.SyncResult) OperationsWriteResult {
	var result OperationsWriteResult
	accepted := make([]string, 0)
	for _, operation := range operations {
		if operation.OpID == "" || operation.ClientID == "" || operation.Seq <= 0 {
			result.Error = errors.New("invalid sync op identity")
			return result
		}
		exists := syncApplicationOperationExists(transaction, ctx, userID, operation.OpID)
		result.Error = exists.Error
		if result.Error != nil {
			return result
		}
		if exists.Value {
			accepted = append(accepted, operation.OpID)
			continue
		}
		result.Error = habitIdCanonicalizeOperation(transaction, ctx, userID, &operation)
		if result.Error != nil {
			return result
		}
		result.Error = syncApplicationMaterializeOperation(transaction, ctx, userID, operation, applied)
		if result.Error != nil {
			return result
		}
		version := authn.AccountStateCurrentVersionTx(transaction, ctx, userID)
		result.Error = version.Error
		if result.Error != nil {
			return result
		}
		if version.Value <= 0 {
			version = authn.AccountStateNextVersion(transaction, ctx, userID)
			result.Error = version.Error
			if result.Error != nil {
				return result
			}
		}
		payload := string([]byte(operation.Payload))
		createdAt := date.NormalizeTime(operation.CreatedAt, "")
		arguments := [11]any{userID, operation.OpID, operation.ClientID, operation.Seq, operation.EntityType, operation.EntityID, operation.LocalDate, operation.OpType, payload, createdAt, version.Value}
		inserted := dbutil.ExecTx(transaction, ctx, `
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

func syncApplicationApply(database *sql.DB, ctx context.Context, request SyncRequest, publicKey []byte, missingUser error) SyncApplicationResult {
	return syncApplicationApplyWithinLimit(database, ctx, request, publicKey, missingUser, 0)
}

func syncApplicationApplyWithinLimit(database *sql.DB, ctx context.Context, request SyncRequest, publicKey []byte, missingUser error, storageLimit int64) SyncApplicationResult {
	var result SyncApplicationResult
	started := dbutil.Begin(database, ctx, nil)
	result.Error = started.Error
	if result.Error != nil {
		return result
	}
	transaction := started.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	if publicKey != nil {
		result.Error = authn.AccountStateUpsert(transaction, ctx, request.UserIDHash, publicKey)
	} else {
		result.Error = authn.AccountStateTouch(transaction, ctx, request.UserIDHash, missingUser)
	}
	if result.Error != nil {
		return result
	}
	var usedBefore int64 = 0
	if storageLimit > 0 {
		measured := accountStorageUsedTx(transaction, ctx, request.UserIDHash)
		result.Error = measured.Error
		if result.Error != nil {
			return result
		}
		usedBefore = measured.Value
	}
	if request.FullSyncRequested {
		result.Error = syncWritesReplaceData(transaction, ctx, request.UserIDHash, request.AppID)
		if result.Error != nil {
			return result
		}
	}
	if len(request.SocialCache) > 0 {
		result.Error = errors.New("social_cache is server-owned")
		return result
	}
	for _, item := range request.EncryptedRecords {
		if !protocol.RecordValidationValidForProtocol(item, request.ProtocolVersion) {
			result.Error = errors.New("invalid encrypted record")
			return result
		}
	}
	var applied protocol.SyncResult
	var deletedHabits map[string]bool
	for _, item := range request.MeditationLogs {
		written := syncWritesUpsertMeditation(transaction, ctx, request.UserIDHash, item)
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
		applied.MeditationLogs += written.Applied
	}
	for _, habit := range request.Habits {
		originalID := habit.ID
		canonical := habitIdForWrite(transaction, ctx, request.UserIDHash, habit.ID, "legacy-write")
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
			deleted := syncWritesDeleteHabit(transaction, ctx, request.UserIDHash, habit)
			result.Error = deleted.Error
			if result.Error != nil {
				return result
			}
			applied.Habits += deleted.Applied
			continue
		}
		written := syncWritesUpsertHabit(transaction, ctx, request.UserIDHash, habit)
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
		canonical := habitIdForWrite(transaction, ctx, request.UserIDHash, day.HabitID, "legacy-day-write")
		result.Error = canonical.Error
		if result.Error != nil {
			return result
		}
		day.HabitID = canonical.Value
		if deletedHabits[day.HabitID] {
			continue
		}
		written := syncWritesUpsertDay(transaction, ctx, request.UserIDHash, day)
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
			deleted := syncWritesDeleteSession(transaction, ctx, request.UserIDHash, session)
			result.Error = deleted.Error
			if result.Error != nil {
				return result
			}
			applied.Sessions += deleted.Applied
			continue
		}
		written := syncWritesUpsertSession(transaction, ctx, request.UserIDHash, session)
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
		applied.Sessions += written.Applied
	}
	// Compile the upsert and its triggers once for a multi-record batch.
	var upsert *sql.Stmt
	var version int64
	if len(request.EncryptedRecords) > 1 {
		upsert, result.Error = transaction.PrepareContext(ctx, encryptedRecordUpsertSQL)
		if result.Error != nil {
			return result
		}
		defer dbutil.IgnoreCleanupError(upsert.Close)
		version, result.Error = reserveRecordVersions(transaction, ctx, request.UserIDHash, len(request.EncryptedRecords))
		if result.Error != nil {
			return result
		}
	}
	for _, item := range request.EncryptedRecords {
		var written SyncWriteResult
		if upsert == nil {
			written = syncWritesUpsertRecord(transaction, ctx, request.UserIDHash, item)
		} else {
			version++
			written = syncWritesRecord(transaction, upsert, ctx, request.UserIDHash, item, version)
		}
		result.Error = written.Error
		if result.Error != nil {
			return result
		}
		applied.EncryptedRecords += written.Applied
		result.Error = recordPackingSaveCurrent(transaction, ctx, request.UserIDHash, item, storageLimit)
		if result.Error != nil {
			return result
		}
	}
	operations := syncApplicationApplyOperations(transaction, ctx, request.UserIDHash, request.Ops, &applied)
	result.Error = operations.Error
	if result.Error != nil {
		return result
	}
	if storageLimit > 0 {
		usedAfter := accountStorageUsedTx(transaction, ctx, request.UserIDHash)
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
	result.Error = transaction.Commit()
	if result.Error == nil {
		result.Value = applied
		result.Accepted = operations.Value
	}
	return result
}
