package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"mesh/internal/protocol"
)

type InspectBuffer = bytes.Buffer

func inspectTestCheckError(test *testing.T, err error) {
	test.Helper()
	if err != nil {
		arguments := [1]any{err}
		test.Fatalf("%v", arguments[:1:1]...)
	}
}

func inspectTestInspectSummaryAndUser(test *testing.T) {
	dbPath := filepath.Join(test.TempDir(), "ksync-inspect.db")
	opened := storeOpen(dbPath)
	inspectTestCheckError(test, opened.Error)
	store := opened.Value
	seed := InspectTestTable0
	publicKey := bytes.Repeat(seed[:1:1], 1312)
	sum := sha256.Sum256(publicKey)
	userID := hex.EncodeToString(sum[:32:32])
	var habits [1]protocol.Habit
	habits[0] = protocol.Habit{ID: "habit-1", Name: "Meditate", SyncMode: 1, SyncActivity: 2, UpdatedAt: "2026-06-19T00:00:00Z"}
	var sessions [1]protocol.Session
	sessions[0] = protocol.Session{ID: "session-1", StartedAt: "2026-06-19T00:00:00Z", LocalDate: 20260619, Topic: "0", Activity: 1, UpdatedAt: "2026-06-19T00:00:00Z"}
	request := SyncRequest{UserIDHash: userID, Habits: habits[:1:1], Sessions: sessions[:1:1]}
	_, applyError := store.ApplySync(
		context.Background(),
		request, publicKey)
	inspectTestCheckError(test, applyError)
	_, payloadError := store.StoreEncryptedPayload(
		context.Background(),
		userID,
		"inspect-client", []byte("{\"v\":1,\"nonce\":\"n\",\"ciphertext\":\"c\"}"))
	inspectTestCheckError(test, payloadError)
	entry := protocol.SyncAuditEntry{UserIDHash: userID, ClientID: "inspect-client", AppID: "inbe", ProtocolVersion: 5, ServerVersion: 2, Applied: protocol.SyncResult{EncryptedRecords: 1}, RemoteOps: 3, FullSnapshotRequired: true, SnapshotReason: "test", EncryptedPayload: true}
	inspectTestCheckError(test,
		store.RecordSyncAudit(
			context.Background(),
			entry))
	inspectTestCheckError(test,
		store.RecordClientSync(
			context.Background(),
			userID, "legacy-client", 0, 2, 2, 0),
	)
	inspectTestCheckError(test,
		store.Close())
	var summary InspectBuffer
	summaryArguments := [3]string{"--db", dbPath, "summary"}
	summaryOptions := InspectOptions{Out: io.Writer(&summary)}
	inspectTestCheckError(test,
		inspectRun(context.Background(),
			summaryArguments[:3:3], summaryOptions))
	summaryText := summary.String()
	if !strings.Contains(summaryText, "server_users") || !strings.Contains(summaryText, "server_sessions") {
		arguments := [1]any{summaryText}
		test.Fatalf("summary missing counts:\n%s", arguments[:1:1]...)
	}
	var user InspectBuffer
	userArguments := [4]string{"--db", dbPath, "user", userID}
	userOptions := InspectOptions{Out: io.Writer(&user)}
	inspectTestCheckError(test,
		inspectRun(context.Background(),
			userArguments[:4:4], userOptions))
	userText := user.String()
	if !strings.Contains(userText, "Meditate") || !strings.Contains(userText, "session-1") {
		arguments := [1]any{userText}
		test.Fatalf("user output missing data:\n%s", arguments[:1:1]...)
	}
	if strings.Contains(userText, userID) {
		arguments := [1]any{userText}
		test.Fatalf("user id should be redacted by default:\n%s", arguments[:1:1]...)
	}
	var doctor InspectBuffer
	doctorArguments := [4]string{"--db", dbPath, "doctor", userID}
	doctorOptions := InspectOptions{Out: io.Writer(&doctor)}
	inspectTestCheckError(test,
		inspectRun(context.Background(),
			doctorArguments[:4:4], doctorOptions))
	doctorText := doctor.String()
	expected := [7]string{"Mesh doctor", "Warnings", "legacy clients below protocol 5", "server_sync_audit", "server_encrypted_payloads", "protocol=5", "full_snapshot=true"}
	for _, fragment := range expected[:7:7][:] {
		if !strings.Contains(doctorText, fragment) {
			arguments := [2]any{fragment, doctorText}
			test.Fatalf("doctor output missing %q:\n%s", arguments[:2:2]...)
		}
	}
	if strings.Contains(doctorText, userID) {
		arguments := [1]any{doctorText}
		test.Fatalf("doctor user id should be redacted by default:\n%s", arguments[:1:1]...)
	}
	{
		_ = store.Close()
	}
}

func TestInspectSummaryAndUser(t *testing.T) {
	inspectTestInspectSummaryAndUser(t)
}

func inspectTestInspectMissingUser(test *testing.T) {
	dbPath := filepath.Join(test.TempDir(), "ksync-inspect.db")
	opened := storeOpen(dbPath)
	inspectTestCheckError(test, opened.Error)
	inspectTestCheckError(test, opened.Value.Close())
	userID := strings.Repeat("a", 64)
	var output InspectBuffer
	arguments := [4]string{"--db", dbPath, "user", userID}
	options := InspectOptions{Out: io.Writer(&output)}
	err := inspectRun(context.Background(),
		arguments[:4:4], options)
	if err == nil || !strings.Contains(fmt.Sprintf("%v", err), "user not found") {
		values := [1]any{err}
		test.Fatalf("missing user error = %v", values[:1:1]...)
	}
	{
		_ = opened.Value.Close()
	}
}

func TestInspectMissingUser(t *testing.T) {
	inspectTestInspectMissingUser(t)
}

var InspectTestTable0 = [1]uint8{66}
