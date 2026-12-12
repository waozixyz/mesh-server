package main

var QuickCheck = "PRAGMA quick_check"
var Migrated = "\nSELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='server_users')"
var UserFilter = "WHERE user_id_hash=?1"

func storageQueriesCountQuery(table string, where string) byteBuffer {
	var query byteBuffer
	if !query.appendText("SELECT COUNT(*) FROM ") || !query.appendText(table) {
		var value_4 byteBuffer
		return value_4
	}
	if where != "" && (!query.appendText(" ") || !query.appendText(where)) {
		var value_9 byteBuffer
		return value_9
	}
	return query

}
