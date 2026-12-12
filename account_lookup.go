package main

type AccountResult struct {
	Value string
	Found bool
	Error Error
}

func accountLookupValidAliasReference(value string) bool {
	if len(value) < 1 || len(value) > 32 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if (octet < 97 || octet > 122) && (octet < 48 || octet > 57) && octet != 95 {
			return false
		}
	}
	return true
}

func accountLookupResolve(database *Database, context Context, reference string) AccountResult {
	var result AccountResult
	reference = accountAliasNormalizeAccountAlias(reference)
	var arguments [1]any
	arguments[0] = reference
	var destinations [1]any
	if identityValidUserID(reference) {
		result.Value = reference
		var exists = 0
		destinations[0] = &exists
		row := sqlQueryRow(database, context, "SELECT EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)", arguments[:1:1])
		result.Error = sqlScanRow(row, destinations[:1:1])
		result.Found = exists != 0
		return result
	}
	if !accountLookupValidAliasReference(reference) {
		return result
	}
	destinations[0] = &result.Value
	row := sqlQueryRow(database, context, "SELECT user_id_hash FROM server_users WHERE alias=?1 COLLATE NOCASE ORDER BY julianday(created_at),rowid LIMIT 1", arguments[:1:1])
	result.Error = sqlScanRow(row, destinations[:1:1])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
		return result
	}
	result.Found = true
	return result
}
