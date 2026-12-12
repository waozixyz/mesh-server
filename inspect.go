package main

import (
	"database/sql"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

type InspectOptions struct {
	DBPath string
	Full   bool
	Out    Writer
}

type DatabaseResult struct {
	Value *Database
	Error Error
}

type CountResult struct {
	Value int
	Error Error
}

type FlagSet = flag.FlagSet

type ErrorHandling = flag.ErrorHandling

type inspectRowsResult struct {
	Value *Rows
	Error Error
}

func inspectStandardOutput() Writer {
	return os.Stdout
}

func inspectContinueOnError() ErrorHandling {
	return flag.ContinueOnError
}

func inspectOpenDatabase(Driver string, Source string) DatabaseResult {
	var result DatabaseResult
	result.Value, result.Error = sql.Open(Driver, Source)
	return result
}

func inspectQueryAll(Database *Database, Context Context, Query string) inspectRowsResult {
	var result inspectRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query)
	return result
}

func inspectQueryUser(Database *Database, Context Context, Query string, UserID string) inspectRowsResult {
	var result inspectRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, UserID)
	return result
}

func inspectIntegerValid(Value SqlNullInt64) bool {
	return Value.Valid
}

func inspectIntegerValue(Value SqlNullInt64) int64 {
	return Value.Int64
}

func inspectWriteCount(out Writer, table string, doctor bool, count int) {
	line := inspectTextCountLine(table, doctor, int64(count))
	value_1 := string(line.Data[:line.Count])
	_, _ = fmt.Fprintf(out, "%s", value_1)
}

func inspectRun(context Context, arguments []string, options InspectOptions) Error {
	if any(options.Out) == nil {
		options.Out = inspectStandardOutput()
	}
	flags := flag.NewFlagSet("inspect", inspectContinueOnError())
	flags.SetOutput(options.Out)
	flags.StringVar(&options.DBPath, "db", options.DBPath, "SQLite database path")
	flags.BoolVar(&options.Full, "full", options.Full, "show full user IDs and public keys")
	err := flags.Parse(arguments)
	if err != nil {
		return err
	}
	if options.DBPath == "" {
		options.DBPath = configEnvString("MESH_DB", "daochi.db")
	}
	opened := inspectOpen(options.DBPath)
	if opened.Error != nil {
		return fmt.Errorf("cannot open database read-only: %w", opened.Error)
	}
	database := opened.Value
	defer ignoreCleanupError(database.Close)
	command := inspectCommandParse(flags.Args())
	if command.Usage != "" {
		return errorsNew(command.Usage)
	}
	if InspectAction(command.Action) == InspectAction(0) {
		return inspectSummary(context, database, options.Out)
	}
	if InspectAction(command.Action) == InspectAction(1) {
		return inspectUsers(context, database, options.Out, options.Full)
	}
	if InspectAction(command.Action) == InspectAction(3) {
		return inspectDoctor(context, database, options.Out, command.User, options.Full)
	}
	if InspectAction(command.Action) == InspectAction(2) {
		return inspectUser(context, database, options.Out, command.User, options.Full)
	}
	return fmt.Errorf("unknown inspect command %q", command.Name)
}

func inspectOpen(path string) DatabaseResult {
	sqliteDriverInitialize()
	result := inspectOpenDatabase("sqlite3", fmt.Sprintf("file:%s?mode=ro&_query_only=1", path))
	if result.Error != nil {
		result.Value = nil
		return result
	}
	result.Value.SetMaxOpenConns(1)
	err := result.Value.Ping()
	if err != nil {
		_ = result.Value.Close()
		result.Value = nil
		result.Error = err
	}
	return result
}

func inspectSummary(context Context, database *Database, out Writer) Error {
	_, _ = fmt.Fprintln(out, "Mesh data summary")
	tables := inspectQueriesSummaryTables()
	for _, table := range tables {
		count := inspectCount(context, database, table, "", "")
		if count.Error != nil {
			return count.Error
		}
		inspectWriteCount(out, table, false, count.Value)
	}
	return nil
}

func inspectUsers(context Context, database *Database, out Writer, full bool) Error {
	queried := inspectQueryAll(database, context, `
SELECT user_id_hash, hex(public_key), created_at, last_seen_at
FROM server_users
ORDER BY last_seen_at DESC
`)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "Users")
	for sqlNext(rows) {
		userID := ""
		publicKey := ""
		createdAt := ""
		lastSeenAt := ""
		err := rows.Scan(&userID, &publicKey, &createdAt, &lastSeenAt)
		if err != nil {
			return err
		}
		line := inspectTextUserListLine(userID, publicKey, createdAt, lastSeenAt, full)
		value_1 := string(line.Data[:line.Count])
		_, _ = fmt.Fprintf(out, "%s", value_1)
	}
	return sqlRowsError(rows)
}

func inspectUser(context Context, database *Database, out Writer, userID string, full bool) Error {
	userID = strings.ToLower(wireTextTrimSpace(userID))
	if !identityValidUserID(userID) {
		return errorsNew("invalid user_id_hash")
	}
	publicKey := ""
	createdAt := ""
	lastSeenAt := ""
	err := database.QueryRowContext(context, "\nSELECT hex(public_key), created_at, last_seen_at\nFROM server_users\nWHERE user_id_hash=?1\n", userID).
		Scan(&publicKey, &createdAt, &lastSeenAt)
	if err == sqlNoRows() {
		return errorsNew("user not found")
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "User %s\n", inspectRedactID(userID, full))
	_, _ = fmt.Fprintf(out, "public_key=%s\n", inspectRedactID(strings.ToLower(publicKey), full))
	_, _ = fmt.Fprintf(out, "created=%s\nlast_seen=%s\n", createdAt, lastSeenAt)
	tables := inspectQueriesUserTables()
	for _, table := range tables {
		count := inspectCount(context, database, table, "WHERE user_id_hash=?1", userID)
		if count.Error != nil {
			return count.Error
		}
		inspectWriteCount(out, table, false, count.Value)
	}
	err = inspectUserHabits(context, database, out, userID)
	if err != nil {
		return err
	}
	return inspectUserSessions(context, database, out, userID)
}

func inspectDoctor(context Context, database *Database, out Writer, userID string, full bool) Error {
	userID = strings.ToLower(wireTextTrimSpace(userID))
	if !identityValidUserID(userID) {
		return errorsNew("invalid user_id_hash")
	}
	createdAt := ""
	lastSeenAt := ""
	err := database.QueryRowContext(context, "\nSELECT created_at,last_seen_at\nFROM server_users\nWHERE user_id_hash=?1\n", userID).
		Scan(&createdAt, &lastSeenAt)
	if err == sqlNoRows() {
		return errorsNew("user not found")
	}
	if err != nil {
		return err
	}
	var version int64 = 0
	_ = database.QueryRowContext(context, "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1\n", userID).
		Scan(&version)
	var compactedThrough int64 = 0
	_ = database.QueryRowContext(context, "\nSELECT compacted_through_version\nFROM server_sync_compaction\nWHERE user_id_hash=?1\n", userID).
		Scan(&compactedThrough)
	_, _ = fmt.Fprintf(out, "Mesh doctor %s\n", inspectRedactID(userID, full))
	_, _ = fmt.Fprintf(out, "status=ok server_version=%d compacted_through=%d\n", version, compactedThrough)
	_, _ = fmt.Fprintf(out, "created=%s last_seen=%s\n", createdAt, lastSeenAt)
	tables := inspectQueriesDoctorTables()
	for _, table := range tables {
		count := inspectCount(context, database, table, "WHERE user_id_hash=?1", userID)
		if count.Error != nil {
			return count.Error
		}
		inspectWriteCount(out, table, true, count.Value)
	}
	err = inspectDoctorWarnings(context, database, out, userID)
	if err != nil {
		return err
	}
	err = inspectDoctorClients(context, database, out, userID)
	if err != nil {
		return err
	}
	return inspectDoctorAudit(context, database, out, userID)
}

func inspectDoctorWarnings(context Context, database *Database, out Writer, userID string) Error {
	var legacyClients = 0
	err := database.QueryRowContext(context, `
SELECT COUNT(*)
FROM server_clients
WHERE user_id_hash=?1 AND protocol_version>0 AND protocol_version<5
`, userID).
		Scan(&legacyClients)
	if err != nil {
		return err
	}
	var payloadCount = 0
	var payloadBytes SqlNullInt64
	err = database.QueryRowContext(context, "\nSELECT COUNT(*),SUM(LENGTH(payload_json))\nFROM server_encrypted_payloads\nWHERE user_id_hash=?1\n", userID).
		Scan(&payloadCount, &payloadBytes)
	if err != nil {
		return err
	}
	var fullSnapshots = 0
	err = database.QueryRowContext(context, `
SELECT COUNT(*)
FROM (
	SELECT full_snapshot_required
	FROM server_sync_audit
	WHERE user_id_hash=?1
	ORDER BY id DESC
	LIMIT 8
)
WHERE full_snapshot_required!=0
`, userID).Scan(&fullSnapshots)
	if err != nil {
		return err
	}
	var output byteBuffer
	var value_4 WarningCounts
	value_4.LegacyClients = int64(legacyClients)
	value_4.QueuedPayloads = int64(payloadCount)
	value_5 := inspectIntegerValid(payloadBytes)
	var value_6 int64
	if value_5 {
		value_6 = inspectIntegerValue(payloadBytes)
	} else {
		value_6 = 0
	}
	value_4.PayloadBytes = value_6
	value_4.FullSnapshots = int64(fullSnapshots)
	ends := inspectTextAppendWarnings(&output, value_4)
	value_8 := string(output.Data[:output.Count])
	text := value_8
	var start int64 = 0
	for _, end := range ends {
		if end > start {
			_, _ = fmt.Fprintf(out, "%s", text[start:end])
			start = end
		}
	}
	var value_9 Error
	return value_9
}

func inspectDoctorClients(context Context, database *Database, out Writer, userID string) Error {
	queried := inspectQueryUser(database, context, `
SELECT client_id,protocol_version,last_login_at,last_sync_at,last_seen_server_version,last_client_clock
FROM server_clients
WHERE user_id_hash=?1
ORDER BY last_seen_at DESC,client_id
LIMIT 12
`, userID)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "\nClients")
	for sqlNext(rows) {
		clientID := ""
		var loginAt NullString
		var syncAt NullString
		var protocol = 0
		var seenVersion int64 = 0
		var clientClock int64 = 0
		err := rows.Scan(&clientID, &protocol, &loginAt, &syncAt, &seenVersion, &clientClock)
		if err != nil {
			return err
		}
		line := inspectTextClientLine(clientID,
			int64(protocol),
			inspectNullText(loginAt),
			inspectNullText(syncAt),
			seenVersion, clientClock)
		value_6 := string(line.Data[:line.Count])
		_, _ = fmt.Fprintf(out, "%s", value_6)
	}
	return sqlRowsError(rows)
}

func inspectDoctorAudit(context Context, database *Database, out Writer, userID string) Error {
	queried := inspectQueryUser(database, context, `
SELECT client_id,protocol_version,server_version,remote_ops,full_snapshot_required,
       snapshot_reason,encrypted_payload,encrypted_payload_bytes,created_at
FROM server_sync_audit
WHERE user_id_hash=?1
ORDER BY id DESC
LIMIT 8
`, userID)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "\nRecent sync audit")
	for sqlNext(rows) {
		clientID := ""
		snapshotReason := ""
		createdAt := ""
		var protocol = 0
		var remoteOps = 0
		var fullSnapshot = 0
		var encryptedPayload = 0
		var version int64 = 0
		var encryptedBytes int64 = 0
		err := rows.Scan(&clientID, &protocol, &version, &remoteOps, &fullSnapshot, &snapshotReason, &encryptedPayload, &encryptedBytes, &createdAt)
		if err != nil {
			return err
		}
		line := inspectTextAuditLine(clientID, int64(protocol), version, int64(remoteOps), fullSnapshot != 0, snapshotReason, encryptedPayload != 0, encryptedBytes, createdAt)
		value_2 := string(line.Data[:line.Count])
		_, _ = fmt.Fprintf(out, "%s", value_2)
	}
	return sqlRowsError(rows)
}

func inspectUserHabits(context Context, database *Database, out Writer, userID string) Error {
	queried := inspectQueryUser(database, context, `
SELECT id, name, sync_mode, sync_activity, deleted_at, updated_at
FROM server_habits
WHERE user_id_hash=?1
ORDER BY sort_order, id
LIMIT 50
`, userID)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "\nHabits")
	for sqlNext(rows) {
		id := ""
		name := ""
		updatedAt := ""
		var syncMode = 0
		var syncActivity = 0
		var deletedAt = 0
		err := rows.Scan(&id, &name, &syncMode, &syncActivity, &deletedAt, &updatedAt)
		if err != nil {
			return err
		}
		line := inspectTextHabitLine(id,
			strconv.Quote(name),
			int64(syncMode), int64(syncActivity), int64(deletedAt), updatedAt)
		value_4 := string(line.Data[:line.Count])
		_, _ = fmt.Fprintf(out, "%s", value_4)
	}
	return sqlRowsError(rows)
}

func inspectUserSessions(context Context, database *Database, out Writer, userID string) Error {
	queried := inspectQueryUser(database, context, `
SELECT id, started_at, local_date, topic, activity, deleted_at, updated_at
FROM server_sessions
WHERE user_id_hash=?1
ORDER BY started_at DESC
LIMIT 25
`, userID)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "\nRecent sessions")
	for sqlNext(rows) {
		id := ""
		startedAt := ""
		topic := ""
		updatedAt := ""
		var localDate = 0
		var activity = 0
		var deletedAt = 0
		err := rows.Scan(&id, &startedAt, &localDate, &topic, &activity, &deletedAt, &updatedAt)
		if err != nil {
			return err
		}
		line := inspectTextSessionLine(id, startedAt, int64(localDate), topic, int64(activity), int64(deletedAt), updatedAt)
		value_2 := string(line.Data[:line.Count])
		_, _ = fmt.Fprintf(out, "%s", value_2)
	}
	return sqlRowsError(rows)
}

func inspectCount(context Context, database *Database, table string, where string, userID string) CountResult {
	var result CountResult
	bytes := storageQueriesCountQuery(table, where)
	value_1 := string(bytes.Data[:bytes.Count])
	query := value_1
	if query == "" {
		result.Error = errorsNew("cannot build inspection count query")
		return result
	}
	if where != "" {
		result.Error = database.QueryRowContext(context, query, userID).Scan(&result.Value)
	} else {
		result.Error = database.QueryRowContext(context, query).Scan(&result.Value)
	}
	return result

}

func inspectRedactID(value string, full bool) string {
	if full || len(value) <= 16 {
		return value
	}
	var output byteBuffer
	inspectTextAppendID(&output, value, full)
	value_1 := string(output.Data[:output.Count])
	return value_1

}

func inspectNullText(value NullString) string {
	if !sqlNullStringValid(value) || sqlNullStringValue(value) == "" {
		return "-"
	}
	return sqlNullStringValue(value)
}

func inspectEmptyText(value string, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
