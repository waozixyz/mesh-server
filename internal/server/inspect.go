package server

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"mesh/internal/dbutil"
	"mesh/internal/inspect"
	"mesh/internal/queries"
	"mesh/internal/settings"
	"mesh/internal/wire"
)

type InspectOptions struct {
	DBPath string
	Full   bool
	Out    io.Writer
}

type DatabaseResult struct {
	Value *sql.DB
	Error error
}

type CountResult struct {
	Value int
	Error error
}

type inspectRowsResult struct {
	Value *sql.Rows
	Error error
}

func inspectStandardOutput() io.Writer {
	return os.Stdout
}

func inspectContinueOnError() flag.ErrorHandling {
	return flag.ContinueOnError
}

func inspectOpenDatabase(driver string, source string) DatabaseResult {
	var result DatabaseResult
	result.Value, result.Error = sql.Open(driver, source)
	return result
}

func inspectQueryAll(database *sql.DB, ctx context.Context, query string) inspectRowsResult {
	var result inspectRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query)
	return result
}

func inspectQueryUser(database *sql.DB, ctx context.Context, query string, userID string) inspectRowsResult {
	var result inspectRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, userID)
	return result
}

func inspectWriteCount(out io.Writer, table string, doctor bool, count int) {
	line := inspect.CountLine(table, doctor, int64(count))
	_, _ = fmt.Fprintf(out, "%s", string(line.Data[:line.Count]))
}

func inspectRun(ctx context.Context, arguments []string, options InspectOptions) error {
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
		options.DBPath = settings.EnvString("MESH_DB", "daochi.db")
	}
	opened := inspectOpen(options.DBPath)
	if opened.Error != nil {
		return fmt.Errorf("cannot open database read-only: %w", opened.Error)
	}
	database := opened.Value
	defer dbutil.IgnoreCleanupError(database.Close)
	command := inspect.Parse(flags.Args())
	if command.Usage != "" {
		return errors.New(command.Usage)
	}
	if inspect.InspectAction(command.Action) == inspect.InspectAction(0) {
		return inspectSummary(ctx, database, options.Out)
	}
	if inspect.InspectAction(command.Action) == inspect.InspectAction(1) {
		return inspectUsers(ctx, database, options.Out, options.Full)
	}
	if inspect.InspectAction(command.Action) == inspect.InspectAction(3) {
		return inspectDoctor(ctx, database, options.Out, command.User, options.Full)
	}
	if inspect.InspectAction(command.Action) == inspect.InspectAction(2) {
		return inspectUser(ctx, database, options.Out, command.User, options.Full)
	}
	return fmt.Errorf("unknown inspect command %q", command.Name)
}

func inspectOpen(path string) DatabaseResult {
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

func inspectSummary(ctx context.Context, database *sql.DB, out io.Writer) error {
	_, _ = fmt.Fprintln(out, "Mesh data summary")
	tables := queries.SummaryTables()
	for _, table := range tables {
		count := inspectCount(ctx, database, table, "", "")
		if count.Error != nil {
			return count.Error
		}
		inspectWriteCount(out, table, false, count.Value)
	}
	return nil
}

func inspectUsers(ctx context.Context, database *sql.DB, out io.Writer, full bool) error {
	queried := inspectQueryAll(database, ctx, `
SELECT user_id_hash, hex(public_key), created_at, last_seen_at
FROM server_users
ORDER BY last_seen_at DESC
`)
	if queried.Error != nil {
		return queried.Error
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "Users")
	for rows.Next() {
		userID := ""
		publicKey := ""
		createdAt := ""
		lastSeenAt := ""
		err := rows.Scan(&userID, &publicKey, &createdAt, &lastSeenAt)
		if err != nil {
			return err
		}
		line := inspect.UserListLine(userID, publicKey, createdAt, lastSeenAt, full)
		_, _ = fmt.Fprintf(out, "%s", string(line.Data[:line.Count]))
	}
	return rows.Err()
}

func inspectUser(ctx context.Context, database *sql.DB, out io.Writer, userID string, full bool) error {
	userID = strings.ToLower(wire.TrimSpace(userID))
	if !wire.ValidUserID(userID) {
		return errors.New("invalid user_id_hash")
	}
	publicKey := ""
	createdAt := ""
	lastSeenAt := ""
	err := database.QueryRowContext(ctx, "\nSELECT hex(public_key), created_at, last_seen_at\nFROM server_users\nWHERE user_id_hash=?1\n", userID).Scan(&publicKey, &createdAt, &lastSeenAt)
	if err == sql.ErrNoRows {
		return errors.New("user not found")
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "User %s\n", inspectRedactID(userID, full))
	_, _ = fmt.Fprintf(out, "public_key=%s\n", inspectRedactID(strings.ToLower(publicKey), full))
	_, _ = fmt.Fprintf(out, "created=%s\nlast_seen=%s\n", createdAt, lastSeenAt)
	tables := queries.UserTables()
	for _, table := range tables {
		count := inspectCount(ctx, database, table, "WHERE user_id_hash=?1", userID)
		if count.Error != nil {
			return count.Error
		}
		inspectWriteCount(out, table, false, count.Value)
	}
	err = inspectUserHabits(ctx, database, out, userID)
	if err != nil {
		return err
	}
	return inspectUserSessions(ctx, database, out, userID)
}

func inspectDoctor(ctx context.Context, database *sql.DB, out io.Writer, userID string, full bool) error {
	userID = strings.ToLower(wire.TrimSpace(userID))
	if !wire.ValidUserID(userID) {
		return errors.New("invalid user_id_hash")
	}
	createdAt := ""
	lastSeenAt := ""
	err := database.QueryRowContext(ctx, "\nSELECT created_at,last_seen_at\nFROM server_users\nWHERE user_id_hash=?1\n", userID).Scan(&createdAt, &lastSeenAt)
	if err == sql.ErrNoRows {
		return errors.New("user not found")
	}
	if err != nil {
		return err
	}
	var version int64 = 0
	_ = database.QueryRowContext(ctx, "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1\n", userID).Scan(&version)
	var compactedThrough int64 = 0
	_ = database.QueryRowContext(ctx, "\nSELECT compacted_through_version\nFROM server_sync_compaction\nWHERE user_id_hash=?1\n", userID).Scan(&compactedThrough)
	_, _ = fmt.Fprintf(out, "Mesh doctor %s\n", inspectRedactID(userID, full))
	_, _ = fmt.Fprintf(out, "status=ok server_version=%d compacted_through=%d\n", version, compactedThrough)
	_, _ = fmt.Fprintf(out, "created=%s last_seen=%s\n", createdAt, lastSeenAt)
	tables := queries.DoctorTables()
	for _, table := range tables {
		count := inspectCount(ctx, database, table, "WHERE user_id_hash=?1", userID)
		if count.Error != nil {
			return count.Error
		}
		inspectWriteCount(out, table, true, count.Value)
	}
	err = inspectDoctorWarnings(ctx, database, out, userID)
	if err != nil {
		return err
	}
	err = inspectDoctorClients(ctx, database, out, userID)
	if err != nil {
		return err
	}
	return inspectDoctorAudit(ctx, database, out, userID)
}

func inspectDoctorWarnings(ctx context.Context, database *sql.DB, out io.Writer, userID string) error {
	var legacyClients = 0
	err := database.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM server_clients
WHERE user_id_hash=?1 AND protocol_version>0 AND protocol_version<5
`, userID).Scan(&legacyClients)
	if err != nil {
		return err
	}
	var payloadCount = 0
	var payloadBytes sql.NullInt64
	err = database.QueryRowContext(ctx, "\nSELECT COUNT(*),SUM(LENGTH(payload_json))\nFROM server_encrypted_payloads\nWHERE user_id_hash=?1\n", userID).Scan(&payloadCount, &payloadBytes)
	if err != nil {
		return err
	}
	var fullSnapshots = 0
	err = database.QueryRowContext(ctx, `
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
	var output wire.Buffer
	var warnings inspect.WarningCounts
	warnings.LegacyClients = int64(legacyClients)
	warnings.QueuedPayloads = int64(payloadCount)
	validPayloadSize := payloadBytes.Valid
	var payloadSize int64
	if validPayloadSize {
		payloadSize = payloadBytes.Int64
	} else {
		payloadSize = 0
	}
	warnings.PayloadBytes = payloadSize
	warnings.FullSnapshots = int64(fullSnapshots)
	ends := inspect.AppendWarnings(&output, warnings)
	text := string(output.Data[:output.Count])
	var start int64 = 0
	for _, end := range ends {
		if end > start {
			_, _ = fmt.Fprintf(out, "%s", text[start:end])
			start = end
		}
	}
	var scanErr error
	return scanErr
}

func inspectDoctorClients(ctx context.Context, database *sql.DB, out io.Writer, userID string) error {
	queried := inspectQueryUser(database, ctx, `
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
	defer dbutil.IgnoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "\nClients")
	for rows.Next() {
		clientID := ""
		var loginAt sql.NullString
		var syncAt sql.NullString
		var protocol = 0
		var seenVersion int64 = 0
		var clientClock int64 = 0
		err := rows.Scan(&clientID, &protocol, &loginAt, &syncAt, &seenVersion, &clientClock)
		if err != nil {
			return err
		}
		line := inspect.ClientLine(clientID,
			int64(protocol),
			inspectNullText(loginAt),
			inspectNullText(syncAt),
			seenVersion, clientClock)
		_, _ = fmt.Fprintf(out, "%s", string(line.Data[:line.Count]))
	}
	return rows.Err()
}

func inspectDoctorAudit(ctx context.Context, database *sql.DB, out io.Writer, userID string) error {
	queried := inspectQueryUser(database, ctx, `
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
	defer dbutil.IgnoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "\nRecent sync audit")
	for rows.Next() {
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
		line := inspect.AuditLine(clientID, int64(protocol), version, int64(remoteOps), fullSnapshot != 0, snapshotReason, encryptedPayload != 0, encryptedBytes, createdAt)
		_, _ = fmt.Fprintf(out, "%s", string(line.Data[:line.Count]))
	}
	return rows.Err()
}

func inspectUserHabits(ctx context.Context, database *sql.DB, out io.Writer, userID string) error {
	queried := inspectQueryUser(database, ctx, `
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
	defer dbutil.IgnoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "\nHabits")
	for rows.Next() {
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
		line := inspect.HabitLine(id,
			strconv.Quote(name),
			int64(syncMode), int64(syncActivity), int64(deletedAt), updatedAt)
		_, _ = fmt.Fprintf(out, "%s", string(line.Data[:line.Count]))
	}
	return rows.Err()
}

func inspectUserSessions(ctx context.Context, database *sql.DB, out io.Writer, userID string) error {
	queried := inspectQueryUser(database, ctx, `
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
	defer dbutil.IgnoreCleanupError(rows.Close)
	_, _ = fmt.Fprintln(out, "\nRecent sessions")
	for rows.Next() {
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
		line := inspect.SessionLine(id, startedAt, int64(localDate), topic, int64(activity), int64(deletedAt), updatedAt)
		_, _ = fmt.Fprintf(out, "%s", string(line.Data[:line.Count]))
	}
	return rows.Err()
}

func inspectCount(ctx context.Context, database *sql.DB, table string, where string, userID string) CountResult {
	var result CountResult
	bytes := queries.CountQuery(table, where)
	query := string(bytes.Data[:bytes.Count])
	if query == "" {
		result.Error = errors.New("cannot build inspection count query")
		return result
	}
	if where != "" {
		result.Error = database.QueryRowContext(ctx, query, userID).Scan(&result.Value)
	} else {
		result.Error = database.QueryRowContext(ctx, query).Scan(&result.Value)
	}
	return result
}

func inspectRedactID(value string, full bool) string {
	if full || len(value) <= 16 {
		return value
	}
	var output wire.Buffer
	inspect.AppendID(&output, value, full)
	return string(output.Data[:output.Count])
}

func inspectNullText(value sql.NullString) string {
	if !value.Valid || value.String == "" {
		return "-"
	}
	return value.String
}

func inspectEmptyText(value string, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
