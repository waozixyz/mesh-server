package main

type AccountExportResult struct {
	Value AccountExportResponse
	Error Error
}

type AccountRowsResult struct {
	Value []map[string]any
	Error Error
}

type ByteAssertion struct {
	Value   []byte
	Present bool
}

func accountExportAsBytes(Value any) ByteAssertion {
	var result ByteAssertion
	result.Value, result.Present = Value.([]byte)
	return result
}

func accountExportRowValue(column string, value any, jsonFields map[string]bool) any {
	if value == nil {
		return nil
	}
	bytes := accountExportAsBytes(value)
	if bytes.Present {
		if jsonFields[column] {
			var raw any
			if jsonUnmarshal(bytes.Value, &raw) ==
				nil {
				return raw
			}
		}
		return string(bytes.Value)
	}
	return value
}

func accountExportQueryRows(database *Database, context Context, query string, userID string, jsonFields map[string]bool) AccountRowsResult {
	var result AccountRowsResult
	var arguments [1]any
	arguments[0] = userID
	queried := sqlQuery(database, context, query, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	columns := sqlColumns(rows)
	result.Error = columns.Error
	if result.Error != nil {
		return result
	}
	output := make([]map[string]any, 0)
	for sqlNext(rows) {
		values := make([]any, len(columns.Value))
		destinations := make([]any, len(columns.Value))
		var index int64 = 0
		for index < int64(len(values)) {
			destinations[index] = &(values[index])
			index++
		}
		result.Error = sqlScanRows(rows, destinations)
		if result.Error != nil {
			return result
		}
		item := make(map[string]any)
		index = 0
		for index < int64(len(columns.Value)) {
			column := columns.Value[index]
			item[column] = accountExportRowValue(column, values[index], jsonFields)
			index++
		}
		output = append(output, item)
	}
	result.Value = output
	result.Error = sqlRowsError(rows)
	return result
}

func accountExportExport(database *Database, context Context, userID string) AccountExportResult {
	var result AccountExportResult
	var alias NullString
	var response AccountExportResponse
	response.Status = "ok"
	response.UserIDHash = userID
	var value_2 = &response.Tables
	if (*value_2) == nil {
		(*value_2) = make(map[string][]map[string]any)
	}
	var arguments [1]any
	arguments[0] = userID
	var destinations [2]any
	destinations[0] = &alias
	destinations[1] = &response.ProfileIcon
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT alias,profile_icon FROM server_users WHERE user_id_hash=?1", arguments[:1:1]),
		destinations[:2:2])
	if result.Error != nil {
		return result
	}
	if sqlNullStringValid(alias) {
		response.AccountAlias = sqlNullStringValue(alias)
	}
	tableQueries := accountExportQueriesTables()
	for _, item := range tableQueries {
		var fields map[string]bool
		if item.JsonField != "" {
			if fields == nil {
				fields = make(map[string]bool)
			}
			fields[item.JsonField] = true
		}
		queried := accountExportQueryRows(database, context, item.Query, userID, fields)
		result.Error = queried.Error
		if result.Error != nil {
			return result
		}
		if !item.SkipEmpty || len(queried.Value) > 0 {
			var value_14 = &response.Tables
			value_15 := item.Name
			var value_16 = queried.Value
			if (*value_14) == nil {
				(*value_14) = make(map[string][]map[string]any)
			}
			(*value_14)[value_15] = value_16
		}
	}
	result.Value = response
	return result
}
