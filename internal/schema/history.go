package schema

import "mesh/internal/wire"

var ForgetOnDelete = `
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_TABLE_delete
AFTER DELETE ON TABLE
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=OLD.user_id_hash;
END;
`
var ForgetOnStaleWrite = `
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_TABLE_insert
AFTER INSERT ON TABLE
WHEN NEW.server_version <= (SELECT COALESCE(MAX(server_version),0) FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash)
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash;
END;
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_TABLE_update
AFTER UPDATE ON TABLE
WHEN NEW.server_version <= (SELECT COALESCE(MAX(server_version),0) FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash)
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash;
END;
`
var RoundsSchema = `
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_server_session_rounds_write
AFTER INSERT ON server_session_rounds
WHEN COALESCE((SELECT server_version FROM server_sessions s WHERE s.user_id_hash=NEW.user_id_hash AND s.id=NEW.session_id),0) <=
    (SELECT COALESCE(MAX(server_version),0) FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash)
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash;
END;
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_server_session_rounds_delete
AFTER DELETE ON server_session_rounds
WHEN COALESCE((SELECT server_version FROM server_sessions s WHERE s.user_id_hash=OLD.user_id_hash AND s.id=OLD.session_id),0) <=
    (SELECT COALESCE(MAX(server_version),0) FROM server_state_hashes WHERE user_id_hash=OLD.user_id_hash)
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=OLD.user_id_hash;
END;
`
var TableSchema = `
CREATE TABLE IF NOT EXISTS server_state_hashes (
    user_id_hash TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
    server_version INTEGER NOT NULL,
    state_hash TEXT NOT NULL,
    PRIMARY KEY(user_id_hash,server_version)
);
`
var VersionedTables [6]string = [6]string{"server_habits", "server_habit_days", "server_sessions", "server_meditation_logs", "server_social_snapshots", "server_encrypted_records"}

func schemaHistoryAppendTriggers(output *wire.Buffer, template string, table string) bool {
	marker := "TABLE"
	var start int64 = 0
	var index int64 = 0
	for index <= int64(len(template))-int64(len(marker)) {
		if template[index:(index+int64(len(marker)))] == marker {
			if !output.AppendText(template[start:index]) || !output.AppendText(table) {
				return false
			}
			index += int64(len(marker))
			start = index
		} else {
			index++
		}
	}
	return output.AppendText(template[start:])
}

func schemaHistoryBuild() wire.Buffer {
	var sql wire.Buffer
	if !sql.AppendText(`
CREATE TABLE IF NOT EXISTS server_state_hashes (
    user_id_hash TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
    server_version INTEGER NOT NULL,
    state_hash TEXT NOT NULL,
    PRIMARY KEY(user_id_hash,server_version)
);
`) {
		return wire.Buffer{}
	}
	for offsetIndex := int64(0); offsetIndex < 6; offsetIndex++ {
		table := VersionedTables[offsetIndex]
		if !schemaHistoryAppendTriggers(&sql, `
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_TABLE_delete
AFTER DELETE ON TABLE
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=OLD.user_id_hash;
END;
`, table) || !schemaHistoryAppendTriggers(&sql, `
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_TABLE_insert
AFTER INSERT ON TABLE
WHEN NEW.server_version <= (SELECT COALESCE(MAX(server_version),0) FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash)
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash;
END;
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_TABLE_update
AFTER UPDATE ON TABLE
WHEN NEW.server_version <= (SELECT COALESCE(MAX(server_version),0) FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash)
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash;
END;
`, table) {
			return wire.Buffer{}
		}
	}
	if !sql.AppendText(`
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_server_session_rounds_write
AFTER INSERT ON server_session_rounds
WHEN COALESCE((SELECT server_version FROM server_sessions s WHERE s.user_id_hash=NEW.user_id_hash AND s.id=NEW.session_id),0) <=
    (SELECT COALESCE(MAX(server_version),0) FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash)
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=NEW.user_id_hash;
END;
CREATE TRIGGER IF NOT EXISTS server_state_hashes_forget_server_session_rounds_delete
AFTER DELETE ON server_session_rounds
WHEN COALESCE((SELECT server_version FROM server_sessions s WHERE s.user_id_hash=OLD.user_id_hash AND s.id=OLD.session_id),0) <=
    (SELECT COALESCE(MAX(server_version),0) FROM server_state_hashes WHERE user_id_hash=OLD.user_id_hash)
BEGIN
    DELETE FROM server_state_hashes WHERE user_id_hash=OLD.user_id_hash;
END;
`) {
		return wire.Buffer{}
	}
	return sql
}
