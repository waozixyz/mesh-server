package queries

import "mesh/internal/wire"

var QuickCheck = "PRAGMA quick_check"
var Migrated = "\nSELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='server_users')"
var UserFilter = "WHERE user_id_hash=?1"

func CountQuery(table string, where string) wire.Buffer {
	var query wire.Buffer
	if !query.AppendText("SELECT COUNT(*) FROM ") || !query.AppendText(table) {
		return wire.Buffer{}
	}
	if where != "" && (!query.AppendText(" ") || !query.AppendText(where)) {
		return wire.Buffer{}
	}
	return query
}
