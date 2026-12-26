package server

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"mesh/internal/authn"
	"mesh/internal/protocol"
)

// Breeze 2.1.62 uses a Daochi-signed full exchange (sync_exchange.zi and
// sync_runtime.zi). The newer Entity profile uses record pages (profile/inbe.c).
// Exercise both with real account and device signatures on the same database.
func TestBreezeMixedSync(t *testing.T) {
	if time.Now().Unix() > 1828655999 {
		t.Skip("past the installed Daochi transaction compatibility window")
	}
	f := authorizationSetup(t)
	oldDevice := *f
	oldDevice.device = f.delegate
	oldClient := strings.Repeat("b", 64)
	if err := authn.DeviceKeysRegister(f.store.Database, t.Context(), authn.DeviceKey{
		AccountID: f.owner.UserID, AppID: "inbe", KeyID: "breeze-device", ClientID: oldClient,
		PublicKey: hex.EncodeToString(oldDevice.device.Public().(ed25519.PublicKey)),
	}, "breeze-registration", errSignedTxReplay); err != nil {
		t.Fatal(err)
	}
	exchange := func(legacy bool, since int64, rows ...protocol.EncryptedRecord) RecordSyncResponse {
		t.Helper()
		input := map[string]any{
			"protocol_version": 6, "app_id": "inbe", "client_id": strings.Repeat("a", 64),
			"user_id_hash": f.owner.UserID, "since_server_version": since,
			"client_capabilities": []string{"v6-device-transactions", "encrypted-primary", "content-free-deletions"},
		}
		if len(rows) > 0 {
			input["encrypted_records"] = rows
		}
		device, key := f, "owner-device"
		domain, header := TransactionContext, "X-Mesh-Tx"
		if legacy {
			device, key = &oldDevice, "breeze-device"
			input["client_id"] = oldClient
			domain, header = LegacyTransactionContext, "X-Daochi-Tx"
			input["bootstrap"] = since == 0
			input["client_clock"] = 0
		} else {
			input["encrypted_records_only"] = true
			input["record_limit"] = 128
		}
		result := device.signedOwnerCall(t, "/api/v1/sync", input, domain, header, key)
		if result.Code != http.StatusOK {
			t.Fatalf("%s sync %d: %s", header, result.Code, result.Body.String())
		}
		var page RecordSyncResponse
		if err := json.Unmarshal(result.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.ProtocolVersion != 6 || page.Status != "ok" || !page.ChangesComplete || page.EncryptedRecordsOnly == legacy || page.ServerVersion < since {
			t.Fatalf("unexpected %s response: %+v", header, page)
		}
		return page
	}
	check := func(page RecordSyncResponse, want ...protocol.EncryptedRecord) {
		t.Helper()
		got := page.Changes.EncryptedRecords
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for _, record := range want {
			if !slices.Contains(got, record) {
				t.Fatalf("missing %+v in %+v", record, got)
			}
		}
	}
	habit := protocol.EncryptedRecord{Collection: "private.inbe.v1.habits", ID: "shared-id", KeyID: "old-key", Nonce: "n1", Ciphertext: "old-habit", UpdatedAt: "2026-08-29T12:00:00.000000000Z"}
	cells := protocol.EncryptedRecord{Collection: "private.inbe.v1.cells", ID: habit.ID, KeyID: "new-key", Nonce: "n2", Ciphertext: "new-cell", UpdatedAt: "2026-08-29T12:00:01.000000000Z"}
	old := exchange(true, 0, habit)
	check(exchange(false, 0), habit)
	current := exchange(false, old.ServerVersion, cells)
	check(exchange(true, old.ServerVersion), cells)
	habit.Nonce = "n3"
	habit.Ciphertext = "edited-habit"
	habit.UpdatedAt = "2026-08-29T12:00:02.000000000Z"
	exchange(true, current.ServerVersion, habit)
	check(exchange(false, current.ServerVersion), habit)
	check(exchange(true, 0), habit, cells)
	check(exchange(false, 0), habit, cells)
	deleted := habit
	deleted.UpdatedAt = "2026-08-29T12:00:03.000000000Z"
	deleted.DeletedAt = 1788004803
	deleted.Nonce, deleted.Ciphertext, deleted.KeyID = "", "", ""
	last := exchange(true, 0)
	exchange(false, last.ServerVersion, deleted)
	check(exchange(true, last.ServerVersion), deleted)
	// A delayed pre-deletion upload must not resurrect a removed habit.
	exchange(true, last.ServerVersion, habit)
	check(exchange(false, 0), deleted, cells)
	check(exchange(true, 0), deleted, cells)
}
