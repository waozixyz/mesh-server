package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

type InspectBuffer = bytes.Buffer

func inspectTestCheckError(test *Test, err Error) {
	test.Helper()
	if err != nil {
		arguments := [1]any{err}
		testingTestFatalf(test, "%v", arguments[:1:1])
	}
}

func inspectTestInspectSummaryAndUser(test *Test) {
	dbPath := filepath.Join(testingTestTempDir(test), "ksync-inspect.db")
	opened := storeOpen(dbPath)
	inspectTestCheckError(test, opened.Error)
	store := opened.Value
	seed := InspectTestTable0
	publicKey := bytes.Repeat(seed[:1:1], 1312)
	sum := sha256.Sum256(publicKey)
	userID := hex.EncodeToString(sum[:32:32])
	var value_0 [1]Habit
	value_0[0] = Habit{ID: "habit-1", Name: "Meditate", SyncMode: 1, SyncActivity: 2, UpdatedAt: "2026-06-19T00:00:00Z"}
	habits := value_0
	var value_3 [1]Session
	value_3[0] = Session{ID: "session-1", StartedAt: "2026-06-19T00:00:00Z", LocalDate: 20260619, Topic: "0", Activity: 1, UpdatedAt: "2026-06-19T00:00:00Z"}
	sessions := value_3
	request := SyncRequest{UserIDHash: userID, Habits: habits[:1:1], Sessions: sessions[:1:1]}
	results_1_ := storeApplySync(store,
		contextBackground(),
		request, publicKey)
	applyError := results_1_.Value1
	inspectTestCheckError(test, applyError)
	results_2_ := storeStoreEncryptedPayload(store,
		contextBackground(),
		userID,
		"inspect-client", []byte("{\"v\":1,\"nonce\":\"n\",\"ciphertext\":\"c\"}"))
	payloadError := results_2_.Value1
	inspectTestCheckError(test, payloadError)
	entry := SyncAuditEntry{UserIDHash: userID, ClientID: "inspect-client", AppID: "inbe", ProtocolVersion: 5, ServerVersion: 2, Applied: SyncResult{EncryptedRecords: 1}, RemoteOps: 3, FullSnapshotRequired: true, SnapshotReason: "test", EncryptedPayload: true}
	inspectTestCheckError(test,
		storeRecordSyncAudit(store,
			contextBackground(),
			entry))
	inspectTestCheckError(test,
		storeRecordClientSync(store,
			contextBackground(),
			userID, "legacy-client", 0, 2, 2, 0),
	)
	inspectTestCheckError(test,
		storeClose(store))
	var summary InspectBuffer
	summaryArguments := [3]string{"--db", dbPath, "summary"}
	summaryOptions := InspectOptions{Out: Writer(&summary)}
	inspectTestCheckError(test,
		inspectRun(contextBackground(),
			summaryArguments[:3:3], summaryOptions))
	summaryText := summary.String()
	if !strings.Contains(summaryText, "server_users") || !strings.Contains(summaryText, "server_sessions") {
		arguments := [1]any{summaryText}
		testingTestFatalf(test, "summary missing counts:\n%s", arguments[:1:1])
	}
	var user InspectBuffer
	userArguments := [4]string{"--db", dbPath, "user", userID}
	userOptions := InspectOptions{Out: Writer(&user)}
	inspectTestCheckError(test,
		inspectRun(contextBackground(),
			userArguments[:4:4], userOptions))
	userText := user.String()
	if !strings.Contains(userText, "Meditate") || !strings.Contains(userText, "session-1") {
		arguments := [1]any{userText}
		testingTestFatalf(test, "user output missing data:\n%s", arguments[:1:1])
	}
	if strings.Contains(userText, userID) {
		arguments := [1]any{userText}
		testingTestFatalf(test, "user id should be redacted by default:\n%s", arguments[:1:1])
	}
	var doctor InspectBuffer
	doctorArguments := [4]string{"--db", dbPath, "doctor", userID}
	doctorOptions := InspectOptions{Out: Writer(&doctor)}
	inspectTestCheckError(test,
		inspectRun(contextBackground(),
			doctorArguments[:4:4], doctorOptions))
	doctorText := doctor.String()
	expected := [7]string{"Mesh doctor", "Warnings", "legacy clients below protocol 5", "server_sync_audit", "server_encrypted_payloads", "protocol=5", "full_snapshot=true"}
	{
		value_37 := expected[:7:7][:]
		loop_view_49 := value_37[:len(value_37):len(value_37)]
		loop_count_49 := int64(len(loop_view_49))
		var loop_cursor_49 int64 = 0
		for loop_cursor_49 < loop_count_49 {
			loop_index_49 := loop_cursor_49
			fragment := loop_view_49[loop_index_49]
			if !strings.Contains(doctorText, fragment) {
				arguments := [2]any{fragment, doctorText}
				testingTestFatalf(test, "doctor output missing %q:\n%s", arguments[:2:2])
			}
			loop_cursor_49++
		}
	}
	if strings.Contains(doctorText, userID) {
		arguments := [1]any{doctorText}
		testingTestFatalf(test, "doctor user id should be redacted by default:\n%s", arguments[:1:1])
	}
	{
		storeClose(store)
	}
}

func TestInspectSummaryAndUser(export_arg_0 *testing.T) {
	inspectTestInspectSummaryAndUser(export_arg_0)
}

func inspectTestInspectMissingUser(test *Test) {
	dbPath := filepath.Join(testingTestTempDir(test), "ksync-inspect.db")
	opened := storeOpen(dbPath)
	inspectTestCheckError(test, opened.Error)
	inspectTestCheckError(test, storeClose(opened.Value))
	userID := strings.Repeat("a", 64)
	var output InspectBuffer
	arguments := [4]string{"--db", dbPath, "user", userID}
	options := InspectOptions{Out: Writer(&output)}
	err := inspectRun(contextBackground(),
		arguments[:4:4], options)
	if err == nil || !strings.Contains(fmt.Sprintf("%v", err), "user not found") {
		values := [1]any{err}
		testingTestFatalf(test, "missing user error = %v", values[:1:1])
	}
	{
		storeClose(opened.Value)
	}
}

func TestInspectMissingUser(export_arg_0 *testing.T) {
	inspectTestInspectMissingUser(export_arg_0)
}

var InspectTestTable0 = [1]uint8{66}
