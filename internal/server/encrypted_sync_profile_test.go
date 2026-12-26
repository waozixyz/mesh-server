//go:build sync_profile

package server

import (
	"bytes"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"

	"mesh/internal/authn"
	"mesh/internal/catalog"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/transport"
)

// Match the large-library backfill fixture with synthetic opaque payloads.
func TestEncryptedSyncProfile(t *testing.T) {
	server, store, _ := testServer(t)
	server.Verifier = authn.NewVerifier(mlDsa44Verify)
	version, _, _ := sqlite3.Version()
	var threshold int
	if err := store.Database.QueryRow("PRAGMA wal_autocheckpoint").Scan(&threshold); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s %s/%s GOMAXPROCS=%d SQLite=%s wal_autocheckpoint=%d", runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.GOMAXPROCS(0), version, threshold)
	pair := mlDsa44KeyPair()
	if pair.Error != nil {
		t.Fatal(pair.Error)
	}
	user := signing.SHA256Hex(pair.PublicKey)
	if err := store.RegisterUser(t.Context(), user, pair.PublicKey); err != nil {
		t.Fatal(err)
	}
	if err := appStoreUpsert(store.Database, t.Context(), catalog.AppRegistration{
		AppID: "pageapp", DisplayName: "Page App", Status: "active",
		Collections: []protocol.AppCollection{{CollectionPrefix: "private.pageapp.v1.records.*", Visibility: "private"}},
	}); err != nil {
		t.Fatal(err)
	}
	device := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x53}, ed25519.SeedSize))
	if err := authn.DeviceKeysRegister(store.Database, t.Context(), authn.DeviceKey{
		AccountID: user, AppID: "pageapp", KeyID: "page-key", ClientID: "page-client",
		PublicKey: hex.EncodeToString(device.Public().(ed25519.PublicKey)),
	}, "page-registration", errSignedTxReplay); err != nil {
		t.Fatal(err)
	}
	client := profileClient{
		user: user, token: issueTestBearer(t, server, user, time.Now().Add(time.Hour)),
		owner: pair.PrivateKey, device: device,
	}
	const count = 25000
	seedProfileRecords(t, store, user, count)
	handler := server.Routes()
	profileRecordPages(t, handler, store, client, count)
	profileCheckpoint(t, store, "before", "PASSIVE")
	profileUploads(t, handler, store, client, count)
	profileWriter(t, store)
}

type profileClient struct {
	user, token string
	owner       []byte
	device      ed25519.PrivateKey
}

func (client profileClient) request(t *testing.T, id string, input any) *http.Request {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	tx := protocol.SignedTxEnvelope{
		ProtocolVersion: 6, TxID: id, AccountID: client.user, AppID: "pageapp", DeviceKeyID: "page-key",
		Method: "POST", Path: "/api/v1/sync", BodySHA256: signing.SHA256Hex(body), Nonce: id + "-nonce", ExpiresAt: time.Now().Add(time.Minute).Unix(),
	}
	message := []byte(protocol.TransactionCanonicalMessage(TransactionContext, tx))
	signature := mlDsa44Sign(message, client.owner)
	if signature.Error != nil {
		t.Fatal(signature.Error)
	}
	tx.Signature = hex.EncodeToString(signature.Value)
	tx.DeviceSignature = hex.EncodeToString(ed25519.Sign(client.device, message))
	header, err := json.Marshal(tx)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(tx.Method, tx.Path, bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+client.token)
	request.Header.Set("X-Mesh-User", client.user)
	request.Header.Set("X-Mesh-Tx", base64.RawURLEncoding.EncodeToString(header))
	return request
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

func profileRecordPages(t *testing.T, handler http.Handler, store *Store, client profileClient, count int) {
	expected := rand.New(rand.NewSource(407))
	payload := make([]byte, 1536)
	var cursor *RecordCursor
	var elapsed, encoding, compressed time.Duration
	var rawBytes, wireBytes, seen int
	stats := store.Database.Stats()
	for page := 0; ; page++ {
		request := client.request(t, fmt.Sprintf("profile-page-%d", page), map[string]any{
			"protocol_version": 6, "app_id": "pageapp", "user_id_hash": client.user,
			"client_id": "page-client", "encrypted_records_only": true,
			"record_cursor": cursor, "record_limit": 200,
		})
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

func profileUploads(t *testing.T, handler http.Handler, store *Store, client profileClient, since int) {
	const workers = 8
	const batch = 200
	const collection = "private.pageapp.v1.records.media"
	random := rand.New(rand.NewSource(408))
	payload := make([]byte, 1536)
	var requests [workers]*http.Request
	var results [workers]*httptest.ResponseRecorder
	var durations [workers]time.Duration
	var records [workers][batch]protocol.EncryptedRecord
	for i := range requests {
		for j := range records[i] {
			random.Read(payload)
			id := fmt.Sprintf("upload-%d-%03d", i, j)
			records[i][j] = protocol.EncryptedRecord{Collection: collection, ID: id, KeyID: "main", Nonce: id,
				Ciphertext: base64.RawURLEncoding.EncodeToString(payload), UpdatedAt: lifecycleFixtureTime}
		}
		requests[i] = client.request(t, fmt.Sprintf("profile-upload-%d", i), map[string]any{
			"protocol_version": 6, "app_id": "pageapp", "user_id_hash": client.user, "client_id": "page-client",
			"encrypted_records_only": true, "since_server_version": since, "record_limit": 200, "encrypted_records": records[i],
		})
		results[i] = httptest.NewRecorder()
	}
	start := make(chan struct{})
	var ready sync.WaitGroup
	var done sync.WaitGroup
	ready.Add(workers)
	for i := range requests {
		done.Go(func() {
			ready.Done()
			<-start
			begin := time.Now()
			handler.ServeHTTP(results[i], requests[i])
			durations[i] = time.Since(begin)
		})
	}
	ready.Wait()
	before := store.Database.Stats()
	begin := time.Now()
	close(start)
	done.Wait()
	elapsed := time.Since(begin)
	after := store.Database.Stats()
	profileCheckpoint(t, store, "after", "NOOP")
	profileCheckpoint(t, store, "after", "PASSIVE")
	for i, result := range results {
		var response RecordSyncResponse
		if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &response) != nil || !response.EncryptedRecordsOnly || response.Applied.EncryptedRecords != batch {
			t.Fatalf("upload %d status=%d applied=%d body=%.160s", i, result.Code, response.Applied.EncryptedRecords, result.Body.Bytes())
		}
		for _, record := range records[i] {
			var key, nonce, ciphertext string
			err := store.Database.QueryRow(`SELECT key_id,nonce,ciphertext FROM server_encrypted_records
 WHERE user_id_hash=? AND collection=? AND id=?`, client.user, collection, record.ID).Scan(&key, &nonce, &ciphertext)
			if err != nil {
				t.Fatal(err)
			}
			if key != record.KeyID || nonce != record.Nonce || ciphertext != record.Ciphertext {
				t.Fatalf("stored payload mismatch for %s", record.ID)
			}
		}
	}
	t.Logf("uploads=%d verified=%d wall=%v handlers=%v pool_limit=%d waits=%d pool_wait=%v", workers, workers*batch, elapsed, durations, before.MaxOpenConnections, after.WaitCount-before.WaitCount, after.WaitDuration-before.WaitDuration)
}

func profileCheckpoint(t *testing.T, store *Store, phase, mode string) {
	var busy, frames, copied int
	start := time.Now()
	if err := store.Database.QueryRow("PRAGMA wal_checkpoint("+mode+")").Scan(&busy, &frames, &copied); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s uploads %s=%v busy=%d frames=%d backfilled=%d", phase, mode, time.Since(start), busy, frames, copied)
}

// Hold the writer through the competing connection's entire busy timeout.
// Both connections are checked out before timing either BEGIN.
func profileWriter(t *testing.T, store *Store) {
	ctx := t.Context()
	holder, err := store.Database.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	db, err := sql.Open("sqlite3", store.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	contender, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer contender.Close()
	var timeout int
	if err := contender.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil {
		t.Fatal(err)
	}
	if _, err := holder.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, busyErr := contender.ExecContext(ctx, "BEGIN IMMEDIATE")
	blocked := time.Since(start)
	if _, err := holder.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	var failure sqlite3.Error
	if !errors.As(busyErr, &failure) || failure.Code != sqlite3.ErrBusy {
		t.Fatalf("expected SQLITE_BUSY, got %v", busyErr)
	}
	start = time.Now()
	if _, err := contender.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	acquire := time.Since(start)
	if _, err := contender.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	t.Logf("independent writer timeout_ms=%d SQLITE_BUSY=%v uncontended retry=%v", timeout, blocked, acquire)
}
