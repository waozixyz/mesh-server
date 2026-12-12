package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type HabitIDResult struct {
	Value  string
	Mapped bool
	Error  error
}

type PayloadIDs struct {
	ID      string `json:"id"`
	HabitID string `json:"habit_id"`
}

type optionalAny struct {
	HasValue bool
	Value    any
}

func habitIdMapping(transaction *sql.Tx, ctx context.Context, userID string, id string) HabitIDResult {
	var result HabitIDResult
	arguments := [2]any{userID, id}
	destinations := [1]any{&result.Value}
	row := transaction.QueryRowContext(ctx, "\nSELECT new_id\nFROM server_habit_id_migrations\nWHERE user_id_hash=?1 AND old_id=?2", arguments[:2:2]...)
	result.Error = row.Scan(destinations[:1:1]...)
	return result
}

func habitIdIsCanonical(id string) bool {
	return protocol.HabitIdTextIsCanonical(id)
}

func habitIdNew() HabitIDResult {
	var result HabitIDResult
	var bytes [16]uint8
	filled := signing.RandomFill(bytes[:16:16])
	result.Error = filled.Error
	if result.Error != nil {
		return result
	}
	formatted := protocol.HabitIdTextVersion4(bytes)
	result.Value = string(formatted[:36:36])
	return result
}

func habitIdForWrite(transaction *sql.Tx, ctx context.Context, userID string, id string, source string) HabitIDResult {
	var result HabitIDResult
	normalized := strings.TrimSpace(id)
	if normalized == "" {
		result.Error = errors.New("empty habit id")
		return result
	}
	if habitIdIsCanonical(normalized) {
		result.Value = strings.ToLower(normalized)
		return result
	}
	mapped := habitIdMapping(transaction, ctx, userID, normalized)
	if mapped.Error == nil && mapped.Value != "" {
		result.Value = mapped.Value
		result.Mapped = true
		return result
	}
	if mapped.Error != nil && !errors.Is(mapped.Error, sql.ErrNoRows) {
		result.Error = mapped.Error
		return result
	}
	generated := habitIdNew()
	result.Error = generated.Error
	if result.Error != nil {
		return result
	}
	arguments := [4]any{userID, normalized, generated.Value, source}
	written := dbutil.ExecTx(transaction, ctx, `
INSERT OR REPLACE INTO server_habit_id_migrations(user_id_hash,old_id,new_id,source)
VALUES(?1,?2,?3,?4)`, arguments[:4:4])
	result.Error = written.Error
	if result.Error == nil {
		result.Value = generated.Value
		result.Mapped = true
	}
	return result
}

func habitIdForRead(transaction *sql.Tx, ctx context.Context, userID string, id string) HabitIDResult {
	var result HabitIDResult
	normalized := strings.TrimSpace(id)
	if normalized == "" || habitIdIsCanonical(normalized) {
		result.Value = strings.ToLower(normalized)
		return result
	}
	mapped := habitIdMapping(transaction, ctx, userID, normalized)
	if errors.Is(mapped.Error, sql.ErrNoRows) {
		result.Value = normalized
		return result
	}
	result.Error = mapped.Error
	if result.Error == nil {
		result.Value = mapped.Value
		result.Mapped = mapped.Value != normalized
	}
	return result
}

func habitIdRewritePayload(payload json.RawMessage, canonicalID string) json.RawMessage {
	bytes := []byte(payload)
	if len(bytes) == 0 || canonicalID == "" {
		return payload
	}
	var object map[string]any
	if json.Unmarshal(bytes, &object) != nil {
		return payload
	}
	changed := false
	var id optionalAny
	id.Value, id.HasValue = object["id"]
	if id.HasValue {
		if object == nil {
			object = make(map[string]any)
		}
		object["id"] = canonicalID
		changed = true
	}
	var habitID optionalAny
	habitID.Value, habitID.HasValue = object["habit_id"]
	if habitID.HasValue {
		if object == nil {
			object = make(map[string]any)
		}
		object["habit_id"] = canonicalID
		changed = true
	}
	if !changed {
		return payload
	}
	encoded := wire.MarshalJSON(object)
	if encoded.Error != nil {
		return payload
	}
	return json.RawMessage(encoded.Value)
}

func habitIdCanonicalizeOperation(transaction *sql.Tx, ctx context.Context, userID string, operation *SyncOp) error {
	if operation == nil {
		return nil
	}
	if operation.EntityType != "habit" && operation.EntityType != "habit_day" {
		return nil
	}
	id := strings.TrimSpace(operation.EntityID)
	bytes := []byte(operation.Payload)
	if id == "" && len(bytes) > 0 {
		var fields PayloadIDs
		if json.Unmarshal(bytes, &fields) == nil {
			if fields.HabitID != "" {
				id = fields.HabitID
			} else {
				id = fields.ID
			}
		}
	}
	if id == "" {
		return errors.New("habit op missing id")
	}
	canonical := habitIdForWrite(transaction, ctx, userID, id, "legacy-op")
	if canonical.Error != nil {
		return canonical.Error
	}
	operation.EntityID = canonical.Value
	operation.Payload = habitIdRewritePayload(operation.Payload, canonical.Value)
	return nil
}
