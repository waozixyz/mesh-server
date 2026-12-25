//go:build sync_profile

package server

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http/httptest"
	"testing"
	"time"

	"mesh/internal/transport"
)

// Match the large-library backfill fixture. Only the opaque payloads are
// synthetic. Keep the normal store settings, bearer and signed transactions.
func TestEncryptedSyncProfile(t *testing.T) {
	server, store, identity, key := recordPageFixture(t)
	const count = 25000
	seedProfileRecords(t, store, identity.UserID, count)
	profileRecordPages(t, server, store, identity, key, count)
	profileWriterAndCheckpoint(t, store)
}

func seedProfileRecords(t *testing.T, store *Store, user string, count int) {
	random := rand.New(rand.NewSource(407))
	payload := make([]byte, 1536)
	tx, err := store.Database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO server_encrypted_records
 (user_id_hash,collection,id,key_id,nonce,ciphertext,updated_at,server_version)
 VALUES(?,'private.pageapp.v1.records.media',?,'main',?,?,?,?)`)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	for i := 1; i <= count; i++ {
		random.Read(payload)
		if _, err := stmt.Exec(user, fmt.Sprintf("item-%05d", i), fmt.Sprint(i), base64.RawURLEncoding.EncodeToString(payload), lifecycleFixtureTime, i); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	lifecycleExecute(t, store, `UPDATE server_sync_state SET server_version=? WHERE user_id_hash=?`, count, user)
}

func profileRecordPages(t *testing.T, server *Server, store *Store, identity testIdentity, key ed25519.PrivateKey, count int) {
	expected := rand.New(rand.NewSource(407))
	payload := make([]byte, 1536)
	handler := server.Routes()
	var cursor *RecordCursor
	var elapsed, encoding, compressed time.Duration
	var rawBytes, wireBytes, seen int
	stats := store.Database.Stats()
	for page := 0; ; page++ {
		body, err := json.Marshal(map[string]any{
			"protocol_version": 6, "app_id": "pageapp", "user_id_hash": identity.UserID,
			"client_id": "page-client", "encrypted_records_only": true,
			"record_cursor": cursor, "record_limit": 200,
		})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest("POST", "/api/v1/sync", bytes.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+identity.Token)
		request.Header.Set("X-Mesh-User", identity.UserID)
		request.Header.Set("X-Mesh-Tx", signedTxHeader(t, identity.UserID, "pageapp", "page-key", "POST", "/api/v1/sync", body, key, fmt.Sprintf("profile-page-%d", page)))
		request.Header.Set("Accept-Encoding", "zstd")
		result := httptest.NewRecorder()
		start := time.Now()
		handler.ServeHTTP(result, request)
		elapsed += time.Since(start)
		if result.Code != 200 || result.Header().Get("Content-Encoding") != "zstd" {
			t.Fatalf("page %d status %d", page, result.Code)
		}
		decoded := transport.DecodeZstd(result.Body.Bytes(), 4<<20)
		var response RecordSyncResponse
		if decoded.Error != nil || json.Unmarshal(decoded.Value, &response) != nil || !response.EncryptedRecordsOnly || len(response.Changes.EncryptedRecords) == 0 {
			t.Fatalf("invalid page %d", page)
		}
		for _, record := range response.Changes.EncryptedRecords {
			seen++
			expected.Read(payload)
			if record.Ciphertext != base64.RawURLEncoding.EncodeToString(payload) {
				t.Fatalf("ciphertext mismatch at %d", seen)
			}
			if seen > count || record.ID != fmt.Sprintf("item-%05d", seen) {
				t.Fatalf("unexpected record %s at %d", record.ID, seen)
			}
		}
		// Replay the same response through both production writers outside the
		// handler timer. The difference estimates incremental compression cost.
		plain := httptest.NewRecorder()
		start = time.Now()
		transport.WriteJSON(plain, 200, response)
		encoding += time.Since(start)
		coded := httptest.NewRecorder()
		start = time.Now()
		transport.WriteJSONRequest(coded, request, 200, response)
		compressed += time.Since(start)
		if !bytes.Equal(plain.Body.Bytes(), decoded.Value) || !bytes.Equal(coded.Body.Bytes(), result.Body.Bytes()) {
			t.Fatalf("response replay differs at page %d", page)
		}
		rawBytes += plain.Body.Len()
		wireBytes += coded.Body.Len()
		cursor = response.RecordCursor
		if response.ChangesComplete {
			break
		}
		if cursor == nil {
			t.Fatal("missing continuation")
		}
	}
	if seen != count || cursor != nil {
		t.Fatalf("incomplete sync after %d records", seen)
	}
	t.Logf("records=%d handler=%v pool_wait=%v JSON=%v JSON+zstd=%v bytes=%d compressed=%d", seen, elapsed, store.Database.Stats().WaitDuration-stats.WaitDuration, encoding, compressed, rawBytes, wireBytes)
}

// These probes run separately from the handler timer.
func profileWriterAndCheckpoint(t *testing.T, store *Store) {
	conn, err := store.Database.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	start := time.Now()
	if _, err := conn.ExecContext(t.Context(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	acquire := time.Since(start)
	if _, err := conn.ExecContext(t.Context(), "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	var busy, frames, copied int
	start = time.Now()
	if err := conn.QueryRowContext(t.Context(), "PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &frames, &copied); err != nil {
		t.Fatal(err)
	}
	t.Logf("writer acquisition=%v passive checkpoint=%v busy=%d frames=%d copied=%d", acquire, time.Since(start), busy, frames, copied)
}
