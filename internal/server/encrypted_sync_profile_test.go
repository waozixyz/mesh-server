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
	"io"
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
	var pages, size, synchronous int
	for pragma, value := range map[string]*int{"page_count": &pages, "page_size": &size, "synchronous": &synchronous} {
		if err := store.Database.QueryRow("PRAGMA " + pragma).Scan(value); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("database_bytes=%d synchronous=%d", pages*size, synchronous)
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
	var elapsed, encoding, compressed, compressionOnly time.Duration
	begin := time.Now()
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
		var output bytes.Buffer
		start = time.Now()
		lease := transport.AcquireEncoder(request.Context(), &output, "zstd")
		if lease.Error != nil {
			t.Fatal(lease.Error)
		}
		_, err := lease.Writer.Write(plain.Body.Bytes())
		if err == nil {
			err = lease.Writer.(io.Closer).Close()
		}
		lease.Finished = err == nil
		transport.ReleaseEncoder(&lease)
		compressionOnly += time.Since(start)
		if err != nil || !bytes.Equal(output.Bytes(), result.Body.Bytes()) {
			t.Fatalf("compression replay page %d: %v", page, err)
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
	t.Logf("download_window_ns=%d..%d zstd_only=%v", begin.UnixNano(), time.Now().UnixNano(), compressionOnly)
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
	t.Logf("upload_window_ns=%d..%d", begin.UnixNano(), begin.Add(elapsed).UnixNano())
	after := store.Database.Stats()
	profileCheckpoint(t, store, "after", "NOOP")
	profileCheckpoint(t, store, "after", "PASSIVE")
	var assigned [workers]bool
	for i, result := range results {
		var response RecordSyncResponse
		if result.Code != http.StatusOK || json.Unmarshal(result.Body.Bytes(), &response) != nil || !response.EncryptedRecordsOnly || response.Applied.EncryptedRecords != batch {
			t.Fatalf("upload %d status=%d applied=%d body=%.160s", i, result.Code, response.Applied.EncryptedRecords, result.Body.Bytes())
		}
		var first int
		for j, record := range records[i] {
			var version int
			var key, nonce, ciphertext string
			err := store.Database.QueryRow(`SELECT key_id,nonce,ciphertext,server_version FROM server_encrypted_records
 WHERE user_id_hash=? AND collection=? AND id=?`, client.user, collection, record.ID).Scan(&key, &nonce, &ciphertext, &version)
			if err != nil {
				t.Fatal(err)
			}
			if j == 0 {
				first = version
				offset := first - since - 1
				if offset < 0 || offset >= workers*batch || offset%batch != 0 || assigned[offset/batch] {
					t.Fatalf("unexpected first version %d for upload %d", first, i)
				}
				assigned[offset/batch] = true
			}
			if version != first+j {
				t.Fatalf("version %d for %s, want %d", version, record.ID, first+j)
			}
			if key != record.KeyID || nonce != record.Nonce || ciphertext != record.Ciphertext {
				t.Fatalf("stored payload mismatch for %s", record.ID)
			}
		}
	}
	var current int
	if err := store.Database.QueryRow(`SELECT server_version FROM server_sync_state WHERE user_id_hash=?`, client.user).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != since+workers*batch {
		t.Fatalf("unexpected final version %d", current)
	}
	// Alternate order to balance cache warming. Both paths insert the same new IDs.
	var individual, grouped time.Duration
	for i := range records {
		for j := range records[i] {
			records[i][j].ID = "probe-" + records[i][j].ID
		}
		for pass := range 2 {
			groupedVersions := (i+pass)%2 == 0
			duration := profileRecordWrites(t, store, client.user, records[i][:], groupedVersions)
			if groupedVersions {
				grouped += duration
			} else {
				individual += duration
			}
		}
	}
	t.Logf("write_loop_individual=%v write_loop_grouped=%v", individual, grouped)
	// Estimate statement setup in isolation without executing another write.
	tx, err := store.Database.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, n := range []int{workers * batch, workers} {
		start := time.Now()
		for range n {
			stmt, err := tx.PrepareContext(t.Context(), encryptedRecordUpsertSQL)
			if err != nil {
				t.Fatal(err)
			}
			if err := stmt.Close(); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("upsert_prepare_close=%d elapsed=%v", n, time.Since(start))
	}
	// Compare version allocation on the same connection without committing.
	for _, batchSize := range []int{1, batch} {
		start := time.Now()
		for range workers * batch / batchSize {
			if batchSize == 1 {
				version := authn.AccountStateNextVersion(tx, t.Context(), client.user)
				if version.Error != nil {
					t.Fatal(version.Error)
				}
			} else {
				if _, err := reserveRecordVersions(tx, t.Context(), client.user, batchSize); err != nil {
					t.Fatal(err)
				}
			}
		}
		t.Logf("version_batch=%d elapsed=%v", batchSize, time.Since(start))
	}
	t.Logf("uploads=%d verified=%d wall=%v handlers=%v pool_limit=%d waits=%d pool_wait=%v", workers, workers*batch, elapsed, durations, before.MaxOpenConnections, after.WaitCount-before.WaitCount, after.WaitDuration-before.WaitDuration)
}

// Roll back each pass so its partner starts at the same account version.
func profileRecordWrites(t *testing.T, store *Store, user string, records []protocol.EncryptedRecord, grouped bool) time.Duration {
	ctx := t.Context()
	tx, err := store.Database.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, encryptedRecordUpsertSQL)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	var version int64
	start := time.Now()
	if grouped {
		version, err = reserveRecordVersions(tx, ctx, user, len(records))
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, record := range records {
		if grouped {
			version++
		} else {
			next := authn.AccountStateNextVersion(tx, ctx, user)
			if next.Error != nil {
				t.Fatal(next.Error)
			}
			version = next.Value
		}
		result := syncWritesRecord(tx, stmt, ctx, user, record, version)
		if result.Error != nil || result.Applied != 1 {
			t.Fatalf("probe write: %+v", result)
		}
	}
	return time.Since(start)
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

func TestEncryptedBatchRollbackAndConflict(t *testing.T) {
	server, store, _ := testServer(t)
	user := newTestIdentity(t, server.Routes(), 42).UserID
	first := protocol.EncryptedRecord{Collection: "private.pageapp.v1.records.media", ID: "first", KeyID: "main", Nonce: "one", Ciphertext: "original", UpdatedAt: "2025-01-02T00:00:00Z"}
	stale := first
	stale.Ciphertext = "stale"
	stale.UpdatedAt = "2025-01-01T00:00:00Z"
	last := first
	last.ID = "last"
	last.Nonce = "two"
	last.Ciphertext = "second"
	request := SyncRequest{ProtocolVersion: 6, UserIDHash: user, AppID: "pageapp", EncryptedRecords: []protocol.EncryptedRecord{first, stale, last}}
	apply := func(limit int64) SyncApplicationResult {
		return syncApplicationApplyWithinLimit(store.Database, t.Context(), request, nil, errors.New("missing account"), limit)
	}
	if result := apply(1); !errors.Is(result.Error, ErrStorageFull) {
		t.Fatalf("quota rollback: %v", result.Error)
	}
	var count int
	if err := store.Database.QueryRow(`SELECT count(*) FROM server_encrypted_records WHERE user_id_hash=?`, user).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rollback left %d records", count)
	}
	if result := apply(0); result.Error != nil || result.Value.EncryptedRecords != 2 {
		t.Fatalf("batch result: %+v", result)
	}
	for version, record := range map[int]protocol.EncryptedRecord{1: first, 3: last} {
		var ciphertext string
		err := store.Database.QueryRow(`SELECT ciphertext FROM server_encrypted_records WHERE user_id_hash=? AND collection=? AND id=? AND server_version=?`, user, record.Collection, record.ID, version).Scan(&ciphertext)
		if err != nil || ciphertext != record.Ciphertext {
			t.Fatalf("record %s at version %d: %q, %v", record.ID, version, ciphertext, err)
		}
	}
}
