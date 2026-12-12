package main

type AliasResult struct {
	Value string
	Error Error
}

type IconResult struct {
	Value int
	Error Error
}

func accountProfileAlias(database *Database, context Context, userID string) AliasResult {
	var result AliasResult
	var alias NullString
	var arguments [1]any
	arguments[0] = userID
	var destinations [1]any
	destinations[0] = &alias
	row := sqlQueryRow(database, context, "SELECT alias FROM server_users WHERE user_id_hash=?1", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
		return result
	}
	if result.Error != nil || !sqlNullStringValid(alias) {
		return result
	}
	result.Value = sqlNullStringValue(alias)
	return result
}

func accountProfileSetAlias(database *Database, context Context, userID string, alias string, missingUser Error) Error {
	var arguments [3]any
	arguments[0] = userID
	arguments[1] = alias
	arguments[2] = timestampCanonicalNow()
	updated := sqlExec(database, context, "UPDATE server_users SET alias=?2,last_seen_at=?3 WHERE user_id_hash=?1", arguments[:3:3])
	if updated.Error != nil {
		return updated.Error
	}
	if accountStateAffected(updated.Value) == 0 {
		return missingUser
	}
	return nil
}

func accountProfileIcon(database *Database, context Context, userID string) IconResult {
	var result IconResult
	var arguments [1]any
	arguments[0] = userID
	var destinations [1]any
	destinations[0] = &result.Value
	row := sqlQueryRow(database, context, "SELECT profile_icon FROM server_users WHERE user_id_hash=?1", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
		return result
	}
	if result.Error != nil {
		result.Value = 0
	}
	return result
}

func accountProfileSetIcon(database *Database, context Context, userID string, icon int, missingUser Error) Error {
	var arguments [3]any
	arguments[0] = userID
	arguments[1] = icon
	arguments[2] = timestampCanonicalNow()
	updated := sqlExec(database, context, "UPDATE server_users SET profile_icon=?2,last_seen_at=?3 WHERE user_id_hash=?1", arguments[:3:3])
	if updated.Error != nil {
		return updated.Error
	}
	if accountStateAffected(updated.Value) == 0 {
		return missingUser
	}
	return nil
}
