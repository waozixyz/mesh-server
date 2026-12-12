package schema

import "mesh/internal/wire"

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

func storageUsageSchemaTableSize(table CountedTable) wire.Buffer {
	if table.Size == "record" {
		return storageRecordUsageRecordSizeSQL()
	}
	if table.Size == "packing" {
		return storageRecordUsagePackingSizeSQL()
	}
	var output wire.Buffer
	size := ""
	if table.Size == "list" {
		size = `LENGTH(ROW.id)+LENGTH(ROW.title)+LENGTH(ROW.items)+
(SELECT COALESCE(SUM(LENGTH(id)+LENGTH(target)+LENGTH(status)),0) FROM server_list_invitations WHERE list_id=ROW.id)+
(SELECT COALESCE(SUM(LENGTH(access)),0) FROM server_list_permissions WHERE list_id=ROW.id)
`
	} else {
		size = table.Size
	}
	if !output.AppendText(size) {
		return wire.Buffer{}
	}
	return output
}

func storageUsageSchemaAppendScan(output *wire.Buffer, account string) bool {
	if !output.AppendText("SELECT ") {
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
		var fields [4]Replacement
		var tableField Replacement
		tableField.Marker = "SIZE"
		tableField.Value = string(rowSize.Data[0:rowSize.Count])
		fields[0] = tableField
		fields[1] = Replacement{Marker: "TABLE", Value: table.Name}
		var sizeField Replacement
		sizeField.Marker = "OWNER"
		sizeField.Value = string(owner.Data[0:owner.Count])
		fields[2] = sizeField
		fields[3] = Replacement{Marker: "ACCOUNT", Value: account}
		term := "(SELECT COALESCE(SUM(SIZE),0) FROM TABLE AS item WHERE OWNER=ACCOUNT)"
		if index > 0 && !output.AppendText("+") || !sqlFragmentsAppend(output, term, fields[:4:4]) {
			return false
		}
	}
	return true
}

func storageUsageSchemaBuild() wire.Buffer {
	var output wire.Buffer
	if !output.AppendText(`CREATE TABLE IF NOT EXISTS server_storage_usage (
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
		return wire.Buffer{}
	}
	for offsetIndex := int64(0); offsetIndex < 10; offsetIndex++ {
		table := Tables[offsetIndex]
		counted := storageUsageSchemaTableSize(table)
		if counted.Count == 0 {
			return wire.Buffer{}
		}
		size := string(counted.Data[0:counted.Count])
		newOwner := sqlFragmentsReplace(table.Owner, "ROW", "NEW")
		oldOwner := sqlFragmentsReplace(table.Owner, "ROW", "OLD")
		newSize := sqlFragmentsReplace(size, "ROW", "NEW")
		oldSize := sqlFragmentsReplace(size, "ROW", "OLD")
		if newOwner.Count == 0 || oldOwner.Count == 0 || newSize.Count == 0 || oldSize.Count == 0 {
			return wire.Buffer{}
		}
		var fields [5]Replacement
		fields[0] = Replacement{Marker: "TABLE", Value: table.Name}
		var tableField Replacement
		tableField.Marker = "NEW_OWNER"
		tableField.Value = string(newOwner.Data[0:newOwner.Count])
		fields[1] = tableField
		var userField Replacement
		userField.Marker = "OLD_OWNER"
		userField.Value = string(oldOwner.Data[0:oldOwner.Count])
		fields[2] = userField
		var sizeField Replacement
		sizeField.Marker = "NEW_SIZE"
		sizeField.Value = string(newSize.Data[0:newSize.Count])
		fields[3] = sizeField
		var triggerField Replacement
		triggerField.Marker = "OLD_SIZE"
		triggerField.Value = string(oldSize.Data[0:oldSize.Count])
		fields[4] = triggerField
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
			return wire.Buffer{}
		}
	}
	return output
}

func storageUsageSchemaDropTriggers() wire.Buffer {
	var output wire.Buffer
	suffixes := [4]string{"_insert;\n", "_before_update;\n", "_after_update;\n", "_delete;\n"}
	for _, table := range Tables[:10:10] {
		for _, suffix := range suffixes {
			if !output.AppendText("DROP TRIGGER IF EXISTS server_storage_usage_") || !output.AppendText(table.Name) || !output.AppendText(suffix) {
				return wire.Buffer{}
			}
		}
	}
	return output
}

func storageUsageSchemaBackfill() wire.Buffer {
	var output wire.Buffer
	if !output.AppendText("INSERT INTO server_storage_usage(user_id_hash,used_bytes) SELECT account.user_id_hash,(") || !storageUsageSchemaAppendScan(&output, "account.user_id_hash") || !output.AppendText(") FROM server_users AS account WHERE true ON CONFLICT(user_id_hash) DO UPDATE SET used_bytes=excluded.used_bytes") {
		return wire.Buffer{}
	}
	return output
}

func storageUsageSchemaReconcile() wire.Buffer {
	var output wire.Buffer
	if !output.AppendText("INSERT INTO server_storage_usage(user_id_hash,used_bytes) SELECT user_id_hash,(") || !storageUsageSchemaAppendScan(&output, "?1") || !output.AppendText(") FROM server_users WHERE user_id_hash=?1 ON CONFLICT(user_id_hash) DO UPDATE SET used_bytes=excluded.used_bytes") {
		return wire.Buffer{}
	}
	return output
}
