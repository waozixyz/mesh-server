package schema

type TimestampColumn struct {
	Table  string
	Column string
}

const TimestampSchemaVersion = 1

var timestampColumns [14]TimestampColumn = [14]TimestampColumn{TimestampColumn{Table: "server_habits", Column: "updated_at"}, TimestampColumn{Table: "server_habit_days", Column: "updated_at"}, TimestampColumn{Table: "server_sessions", Column: "updated_at"}, TimestampColumn{Table: "server_sessions", Column: "started_at"}, TimestampColumn{Table: "server_meditation_logs", Column: "completed_at"}, TimestampColumn{Table: "server_encrypted_records", Column: "updated_at"}, TimestampColumn{Table: "server_social_snapshots", Column: "updated_at"}, TimestampColumn{Table: "server_sync_ops", Column: "created_at"}, TimestampColumn{Table: "server_users", Column: "created_at"}, TimestampColumn{Table: "server_users", Column: "last_seen_at"}, TimestampColumn{Table: "server_clients", Column: "last_seen_at"}, TimestampColumn{Table: "server_clients", Column: "last_login_at"}, TimestampColumn{Table: "server_clients", Column: "last_sync_at"}, TimestampColumn{Table: "server_encrypted_payloads", Column: "created_at"}}
