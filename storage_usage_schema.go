package main

type CountedTable struct {
	Name  string
	Owner string
	Size  string
}

var ListSize = `LENGTH(ROW.id)+LENGTH(ROW.title)+LENGTH(ROW.items)+
(SELECT COALESCE(SUM(LENGTH(id)+LENGTH(target)+LENGTH(status)),0) FROM server_list_invitations WHERE list_id=ROW.id)+
(SELECT COALESCE(SUM(LENGTH(access)),0) FROM server_list_permissions WHERE list_id=ROW.id)
`
var Definition = `CREATE TABLE IF NOT EXISTS server_storage_usage (
    user_id_hash TEXT PRIMARY KEY REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
    used_bytes INTEGER NOT NULL DEFAULT 0 CHECK(used_bytes>=0)
);
CREATE TABLE IF NOT EXISTS server_storage_usage_version (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    version INTEGER NOT NULL
);
CREATE TRIGGER IF NOT EXISTS server_storage_usage_account_insert
AFTER INSERT ON server_users
BEGIN
    INSERT INTO server_storage_usage(user_id_hash,used_bytes) VALUES(NEW.user_id_hash,0);
END;
`
var Triggers = `CREATE TRIGGER IF NOT EXISTS server_storage_usage_TABLE_insert
AFTER INSERT ON TABLE
BEGIN
    UPDATE server_storage_usage SET used_bytes=used_bytes+(NEW_SIZE) WHERE user_id_hash=NEW_OWNER;
END;
CREATE TRIGGER IF NOT EXISTS server_storage_usage_TABLE_before_update
BEFORE UPDATE ON TABLE
BEGIN
    UPDATE server_storage_usage SET used_bytes=used_bytes-(OLD_SIZE) WHERE user_id_hash=OLD_OWNER;
END;
CREATE TRIGGER IF NOT EXISTS server_storage_usage_TABLE_after_update
AFTER UPDATE ON TABLE
BEGIN
    UPDATE server_storage_usage SET used_bytes=used_bytes+(NEW_SIZE) WHERE user_id_hash=NEW_OWNER;
END;
CREATE TRIGGER IF NOT EXISTS server_storage_usage_TABLE_delete
BEFORE DELETE ON TABLE
BEGIN
    UPDATE server_storage_usage SET used_bytes=used_bytes-(OLD_SIZE) WHERE user_id_hash=OLD_OWNER;
END;
`
var BackfillPrefix = "INSERT INTO server_storage_usage(user_id_hash,used_bytes) SELECT account.user_id_hash,("
var BackfillSuffix = ") FROM server_users AS account WHERE true ON CONFLICT(user_id_hash) DO UPDATE SET used_bytes=excluded.used_bytes"
var ReconcilePrefix = "INSERT INTO server_storage_usage(user_id_hash,used_bytes) SELECT user_id_hash,("
var ReconcileSuffix = ") FROM server_users WHERE user_id_hash=?1 ON CONFLICT(user_id_hash) DO UPDATE SET used_bytes=excluded.used_bytes"

var ExistingTables = "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('server_storage_usage','server_storage_usage_version')"
var ExistingVersion = "SELECT COALESCE(MAX(version),0) FROM server_storage_usage_version"
var WriteVersion = "INSERT INTO server_storage_usage_version(singleton,version) VALUES(1,?1) ON CONFLICT(singleton) DO UPDATE SET version=excluded.version"
var Tables [10]CountedTable = [10]CountedTable{CountedTable{Name: "server_encrypted_records", Owner: "ROW.user_id_hash", Size: "record"}, CountedTable{Name: "server_encrypted_payloads", Owner: "ROW.user_id_hash", Size: "LENGTH(ROW.client_id)+LENGTH(ROW.payload_json)"}, CountedTable{Name: "server_blobs", Owner: "ROW.user_id_hash", Size: "CASE WHEN ROW.trashed_at<>0 THEN 0 ELSE ROW.size END"}, CountedTable{Name: "server_shared_lists", Owner: "ROW.owner", Size: "list"}, CountedTable{Name: "server_list_invitations", Owner: "(SELECT owner FROM server_shared_lists WHERE id=ROW.list_id)", Size: "LENGTH(ROW.id)+LENGTH(ROW.target)+LENGTH(ROW.status)"}, CountedTable{Name: "server_list_permissions", Owner: "(SELECT owner FROM server_shared_lists WHERE id=ROW.list_id)", Size: "LENGTH(ROW.access)"}, CountedTable{Name: "server_list_commands", Owner: "ROW.user_id", Size: "LENGTH(ROW.request_id)+LENGTH(ROW.body)"}, CountedTable{Name: "server_publications", Owner: "ROW.author", Size: "LENGTH(ROW.id)+LENGTH(ROW.format)+LENGTH(ROW.title)+LENGTH(ROW.document)"}, CountedTable{Name: "server_record_packing", Owner: "ROW.user_id_hash", Size: "packing"}, CountedTable{Name: "game_completions", Owner: "ROW.account_id", Size: "0"}}

func storageUsageSchemaTableSize(table CountedTable) byteBuffer {
	if table.Size == "record" {
		return storageRecordUsageRecordSizeSQL()
	}
	if table.Size == "packing" {
		return storageRecordUsagePackingSizeSQL()
	}
	var output byteBuffer
	value_1 := ""
	if table.Size == "list" {
		value_1 = `LENGTH(ROW.id)+LENGTH(ROW.title)+LENGTH(ROW.items)+
(SELECT COALESCE(SUM(LENGTH(id)+LENGTH(target)+LENGTH(status)),0) FROM server_list_invitations WHERE list_id=ROW.id)+
(SELECT COALESCE(SUM(LENGTH(access)),0) FROM server_list_permissions WHERE list_id=ROW.id)
`
	} else {
		value_1 = table.Size
	}
	size := value_1
	if !output.appendText(size) {
		var value_4 byteBuffer
		return value_4
	}
	return output

}

func storageUsageSchemaAppendScan(output *byteBuffer, account string) bool {
	if !output.appendText("SELECT ") {
		return false
	}
	for index := int64(0); index < 10; index++ {
		table := Tables[index]
		counted := storageUsageSchemaTableSize(table)
		if counted.Count == 0 {
			return false
		}
		size := string(counted.Data[0:counted.Count])
		if table.Name == "server_shared_lists" {
			size = "LENGTH(ROW.id)+LENGTH(ROW.title)+LENGTH(ROW.items)"
		}
		rowSize := sqlFragmentsReplace(size, "ROW", "item")
		owner := sqlFragmentsReplace(table.Owner, "ROW", "item")
		if rowSize.Count == 0 || owner.Count == 0 {
			return false
		}
		var value_8 [4]Replacement
		var value_9 Replacement
		value_9.Marker = "SIZE"
		value_9.Value = string(rowSize.Data[0:rowSize.Count])
		value_8[0] = value_9
		value_8[1] = Replacement{Marker: "TABLE", Value: table.Name}
		var value_12 Replacement
		value_12.Marker = "OWNER"
		value_12.Value = string(owner.Data[0:owner.Count])
		value_8[2] = value_12
		value_8[3] = Replacement{Marker: "ACCOUNT", Value: account}
		fields := value_8
		term := "(SELECT COALESCE(SUM(SIZE),0) FROM TABLE AS item WHERE OWNER=ACCOUNT)"
		if index > 0 && !output.appendText("+") || !sqlFragmentsAppend(output, term, fields[:4:4]) {
			return false
		}
	}
	return true
}

func storageUsageSchemaBuild() byteBuffer {
	var output byteBuffer
	if !output.appendText(`CREATE TABLE IF NOT EXISTS server_storage_usage (
    user_id_hash TEXT PRIMARY KEY REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
    used_bytes INTEGER NOT NULL DEFAULT 0 CHECK(used_bytes>=0)
);
CREATE TABLE IF NOT EXISTS server_storage_usage_version (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    version INTEGER NOT NULL
);
CREATE TRIGGER IF NOT EXISTS server_storage_usage_account_insert
AFTER INSERT ON server_users
BEGIN
    INSERT INTO server_storage_usage(user_id_hash,used_bytes) VALUES(NEW.user_id_hash,0);
END;
`) {
		var value_3 byteBuffer
		return value_3
	}
	for it_index := int64(0); it_index < 10; it_index++ {
		table := Tables[it_index]
		counted := storageUsageSchemaTableSize(table)
		if counted.Count == 0 {
			var value_5 byteBuffer
			return value_5
		}
		size := string(counted.Data[0:counted.Count])
		newOwner := sqlFragmentsReplace(table.Owner, "ROW", "NEW")
		oldOwner := sqlFragmentsReplace(table.Owner, "ROW", "OLD")
		newSize := sqlFragmentsReplace(size, "ROW", "NEW")
		oldSize := sqlFragmentsReplace(size, "ROW", "OLD")
		if newOwner.Count == 0 || oldOwner.Count == 0 || newSize.Count == 0 || oldSize.Count == 0 {
			var value_12 byteBuffer
			return value_12
		}
		var value_13 [5]Replacement
		value_13[0] = Replacement{Marker: "TABLE", Value: table.Name}
		var value_14 Replacement
		value_14.Marker = "NEW_OWNER"
		value_14.Value = string(newOwner.Data[0:newOwner.Count])
		value_13[1] = value_14
		var value_17 Replacement
		value_17.Marker = "OLD_OWNER"
		value_17.Value = string(oldOwner.Data[0:oldOwner.Count])
		value_13[2] = value_17
		var value_20 Replacement
		value_20.Marker = "NEW_SIZE"
		value_20.Value = string(newSize.Data[0:newSize.Count])
		value_13[3] = value_20
		var value_23 Replacement
		value_23.Marker = "OLD_SIZE"
		value_23.Value = string(oldSize.Data[0:oldSize.Count])
		value_13[4] = value_23
		fields := value_13
		if !sqlFragmentsAppend(&output, `CREATE TRIGGER IF NOT EXISTS server_storage_usage_TABLE_insert
AFTER INSERT ON TABLE
BEGIN
    UPDATE server_storage_usage SET used_bytes=used_bytes+(NEW_SIZE) WHERE user_id_hash=NEW_OWNER;
END;
CREATE TRIGGER IF NOT EXISTS server_storage_usage_TABLE_before_update
BEFORE UPDATE ON TABLE
BEGIN
    UPDATE server_storage_usage SET used_bytes=used_bytes-(OLD_SIZE) WHERE user_id_hash=OLD_OWNER;
END;
CREATE TRIGGER IF NOT EXISTS server_storage_usage_TABLE_after_update
AFTER UPDATE ON TABLE
BEGIN
    UPDATE server_storage_usage SET used_bytes=used_bytes+(NEW_SIZE) WHERE user_id_hash=NEW_OWNER;
END;
CREATE TRIGGER IF NOT EXISTS server_storage_usage_TABLE_delete
BEFORE DELETE ON TABLE
BEGIN
    UPDATE server_storage_usage SET used_bytes=used_bytes-(OLD_SIZE) WHERE user_id_hash=OLD_OWNER;
END;
`, fields[:5:5]) {
			var value_28 byteBuffer
			return value_28
		}
	}
	return output

}

func storageUsageSchemaDropTriggers() byteBuffer {
	var output byteBuffer
	suffixes := [4]string{"_insert;\n", "_before_update;\n", "_after_update;\n", "_delete;\n"}
	{
		loop_view_2 := Tables[:10:10]
		loop_count_2 := int64(len(loop_view_2))
		var loop_cursor_2 int64 = 0
		for loop_cursor_2 < loop_count_2 {
			loop_index_2 := loop_cursor_2
			table := loop_view_2[loop_index_2]
			it_index := loop_index_2
			_ = it_index
			for _, suffix := range suffixes {
				if !output.appendText("DROP TRIGGER IF EXISTS server_storage_usage_") || !output.appendText(table.Name) || !output.appendText(suffix) {
					var value_7 byteBuffer
					return value_7
				}
			}
			loop_cursor_2++
		}
	}
	return output

}

func storageUsageSchemaBackfill() byteBuffer {
	var output byteBuffer
	if !output.appendText("INSERT INTO server_storage_usage(user_id_hash,used_bytes) SELECT account.user_id_hash,(") || !storageUsageSchemaAppendScan(&output, "account.user_id_hash") || !output.appendText(") FROM server_users AS account WHERE true ON CONFLICT(user_id_hash) DO UPDATE SET used_bytes=excluded.used_bytes") {
		var value_8 byteBuffer
		return value_8
	}
	return output

}

func storageUsageSchemaReconcile() byteBuffer {
	var output byteBuffer
	if !output.appendText("INSERT INTO server_storage_usage(user_id_hash,used_bytes) SELECT user_id_hash,(") || !storageUsageSchemaAppendScan(&output, "?1") || !output.appendText(") FROM server_users WHERE user_id_hash=?1 ON CONFLICT(user_id_hash) DO UPDATE SET used_bytes=excluded.used_bytes") {
		var value_7 byteBuffer
		return value_7
	}
	return output

}
