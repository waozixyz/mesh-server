package server

import (
	"context"
	"database/sql"
	"encoding/json"

	"mesh/internal/dbutil"
	"mesh/internal/queries"
)

type AccountExportResult struct {
	Value AccountExportResponse
	Error error
}

type AccountRowsResult struct {
	Value []map[string]any
	Error error
}

type ByteAssertion struct {
	Value   []byte
	Present bool
}

func accountExportAsBytes(value any) ByteAssertion {
	var result ByteAssertion
	result.Value, result.Present = value.([]byte)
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
			if json.Unmarshal(bytes.Value, &raw) == nil {
				return raw
			}
		}
		return string(bytes.Value)
	}
	return value
}

func accountExportQueryRows(database *sql.DB, ctx context.Context, query string, userID string, jsonFields map[string]bool) AccountRowsResult {
	var result AccountRowsResult
	var arguments [1]any
	arguments[0] = userID
	queried := dbutil.Query(database, ctx, query, arguments[:1:1])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	columns := dbutil.Columns(rows)
	result.Error = columns.Error
	if result.Error != nil {
		return result
	}
	output := make([]map[string]any, 0)
	for rows.Next() {
		values := make([]any, len(columns.Value))
		destinations := make([]any, len(columns.Value))
		var index int64 = 0
		for index < int64(len(values)) {
			destinations[index] = &(values[index])
			index++
		}
		result.Error = rows.Scan(destinations...)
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
	result.Error = rows.Err()
	return result
}

func accountExportExport(database *sql.DB, ctx context.Context, userID string) AccountExportResult {
	var result AccountExportResult
	var alias sql.NullString
	var response AccountExportResponse
	response.Status = "ok"
	response.UserIDHash = userID
	if response.Tables == nil {
		response.Tables = make(map[string][]map[string]any)
	}
	var arguments [1]any
	arguments[0] = userID
	var destinations [2]any
	destinations[0] = &alias
	destinations[1] = &response.ProfileIcon
	result.Error = database.QueryRowContext(ctx, "SELECT alias,profile_icon FROM server_users WHERE user_id_hash=?1", arguments[:1:1]...).Scan(destinations[:2:2]...)
	if result.Error != nil {
		return result
	}
	if alias.Valid {
		response.AccountAlias = alias.String
	}
	tableQueries := queries.AccountExportTables()
	for _, item := range tableQueries {
		var fields map[string]bool
		if item.JsonField != "" {
			if fields == nil {
				fields = make(map[string]bool)
			}
			fields[item.JsonField] = true
		}
		queried := accountExportQueryRows(database, ctx, item.Query, userID, fields)
		result.Error = queried.Error
		if result.Error != nil {
			return result
		}
		if !item.SkipEmpty || len(queried.Value) > 0 {
			if response.Tables == nil {
				response.Tables = make(map[string][]map[string]any)
			}
			response.Tables[item.Name] = queried.Value
		}
	}
	result.Value = response
	return result
}
