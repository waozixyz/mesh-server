package main

import "strings"

type HabitIDResult struct {
	Value  string
	Mapped bool
	Error  Error
}

type PayloadIDs struct {
	ID      string `json:"id"`
	HabitID string `json:"habit_id"`
}

type optionalAny struct {
	HasValue bool
	Value    any
}

func habitIdMapping(transaction *SQLTransaction, context Context, userID string, id string) HabitIDResult {
	var result HabitIDResult
	arguments := [2]any{userID, id}
	destinations := [1]any{&result.Value}
	row := sqlQueryRowTx(transaction, context, "\nSELECT new_id\nFROM server_habit_id_migrations\nWHERE user_id_hash=?1 AND old_id=?2", arguments[:2:2])
	result.Error = sqlScanRow(row, destinations[:1:1])
	return result
}

func habitIdIsCanonical(id string) bool {
	return habitIdTextIsCanonical(id)
}

func habitIdNew() HabitIDResult {
	var result HabitIDResult
	var bytes [16]uint8
	filled := randomFill(bytes[:16:16])
	result.Error = filled.Error
	if result.Error != nil {
		return result
	}
	formatted := habitIdTextVersion4(bytes)
	result.Value = string(formatted[:36:36])
	return result
}

func habitIdForWrite(transaction *SQLTransaction, context Context, userID string, id string, source string) HabitIDResult {
	var result HabitIDResult
	normalized := strings.TrimSpace(id)
	if normalized == "" {
		result.Error = errorsNew("empty habit id")
		return result
	}
	if habitIdIsCanonical(normalized) {
		result.Value = strings.ToLower(normalized)
		return result
	}
	mapped := habitIdMapping(transaction, context, userID, normalized)
	if mapped.Error == nil && mapped.Value != "" {
		result.Value = mapped.Value
		result.Mapped = true
		return result
	}
	if mapped.Error != nil && !errorsIs(mapped.Error, sqlNoRows()) {
		result.Error = mapped.Error
		return result
	}
	generated := habitIdNew()
	result.Error = generated.Error
	if result.Error != nil {
		return result
	}
	arguments := [4]any{userID, normalized, generated.Value, source}
	written := sqlExecTx(transaction, context, `
INSERT OR REPLACE INTO server_habit_id_migrations(user_id_hash,old_id,new_id,source)
VALUES(?1,?2,?3,?4)`, arguments[:4:4])
	result.Error = written.Error
	if result.Error == nil {
		result.Value = generated.Value
		result.Mapped = true
	}
	return result
}

func habitIdForRead(transaction *SQLTransaction, context Context, userID string, id string) HabitIDResult {
	var result HabitIDResult
	normalized := strings.TrimSpace(id)
	if normalized == "" || habitIdIsCanonical(normalized) {
		result.Value = strings.ToLower(normalized)
		return result
	}
	mapped := habitIdMapping(transaction, context, userID, normalized)
	if errorsIs(mapped.Error, sqlNoRows()) {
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

func habitIdRewritePayload(payload RawJSON, canonicalID string) RawJSON {
	bytes := []byte(payload)
	if len(bytes) == 0 || canonicalID == "" {
		return payload
	}
	var object map[string]any
	if jsonUnmarshal(bytes, &object) !=
		nil {
		return payload
	}
	changed := false
	var value_1 = object
	value_2 := "id"
	var value_3 optionalAny
	value_3.Value, value_3.HasValue = value_1[value_2]
	id := value_3
	if id.HasValue {
		var value_4 = &object
		value_5 := "id"
		var value_6 any = canonicalID
		if (*value_4) == nil {
			(*value_4) = make(map[string]any)
		}
		(*value_4)[value_5] = value_6
		changed = true
	}
	var value_7 = object
	value_8 := "habit_id"
	var value_9 optionalAny
	value_9.Value, value_9.HasValue = value_7[value_8]
	habitID := value_9
	if habitID.HasValue {
		var value_10 = &object
		value_11 := "habit_id"
		var value_12 any = canonicalID
		if (*value_10) == nil {
			(*value_10) = make(map[string]any)
		}
		(*value_10)[value_11] = value_12
		changed = true
	}
	if !changed {
		return payload
	}
	encoded := jsonMarshal(object)
	if encoded.Error != nil {
		return payload
	}
	return RawJSON(encoded.Value)
}

func habitIdCanonicalizeOperation(transaction *SQLTransaction, context Context, userID string, operation *SyncOp) Error {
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
		if jsonUnmarshal(bytes, &fields) ==
			nil {
			if fields.HabitID != "" {
				id = fields.HabitID
			} else {
				id = fields.ID
			}
		}
	}
	if id == "" {
		return errorsNew("habit op missing id")
	}
	canonical := habitIdForWrite(transaction, context, userID, id, "legacy-op")
	if canonical.Error != nil {
		return canonical.Error
	}
	operation.EntityID = canonical.Value
	operation.Payload = habitIdRewritePayload(operation.Payload, canonical.Value)
	return nil
}
