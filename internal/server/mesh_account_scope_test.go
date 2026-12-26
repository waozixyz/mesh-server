package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"mesh/internal/protocol"
)

func scopedRecord(id string, seed byte) MeshEncryptedRecord {
	item := meshPortRecord(id, 1)
	key := []byte{seed, seed + 1, seed + 2}
	digest := sha256.Sum256(key)
	item.UserIDHash = hex.EncodeToString(digest[:])
	item.PublicKey = hex.EncodeToString(key)
	return item
}

func TestMeshAccountScopeCannotBeOmittedOrWidened(t *testing.T) {
	account := strings.Repeat("a", 64)
	other := strings.Repeat("b", 64)
	approved := protocol.NodeSyncPolicy{
		Direction: "bidirectional", Apps: []string{"source"},
		Data: []string{"encrypted_records"}, Accounts: []string{account},
	}
	for _, op := range []string{"import", "export"} {
		for _, requested := range []protocol.NodeSyncPolicy{
			{Apps: approved.Apps, Data: approved.Data},
			{Apps: approved.Apps, Data: approved.Data, Accounts: []string{other}},
			{Apps: approved.Apps, Data: approved.Data, Accounts: []string{account, other}},
		} {
			if meshPolicyAllowsOperation(approved, requested, op) {
				t.Fatalf("%s widened account scope: %#v", op, requested)
			}
		}
		if !meshPolicyAllowsOperation(approved, approved, op) {
			t.Fatal("exact account scope rejected")
		}
	}
	for _, invalid := range []string{"*", "account", "", strings.Repeat("z", 64)} {
		approved.Accounts = []string{invalid}
		if meshPolicyValidInbound(approved) {
			t.Fatalf("invalid account accepted: %q", invalid)
		}
	}
	legacy := protocol.NodeSyncPolicy{Direction: "bidirectional", Apps: []string{"source"}, Data: []string{"encrypted_records"}}
	encoded, err := json.Marshal(legacy)
	if err != nil || strings.Contains(string(encoded), "accounts") {
		t.Fatal("legacy policy wire shape changed", err)
	}
}

func TestMeshAccountScopedImportExportAndTombstones(t *testing.T) {
	ctx := context.Background()
	store := meshPortFixture(t)
	first, second := scopedRecord("same-id", 10), scopedRecord("same-id", 20)
	full := protocol.NodeSyncPolicy{Apps: []string{"source"}, Data: []string{"encrypted_records"}}
	imported := meshStoreImportEncryptedRecords(store.Database, ctx, full, []MeshEncryptedRecord{first, second}, 0, false)
	if imported.Error != nil || imported.Value != 2 {
		t.Fatal("fixture import failed", imported)
	}
	scoped := full
	scoped.Accounts = []string{first.UserIDHash}
	exported := meshStoreExportEncryptedRecords(store.Database, ctx, scoped, "", 1)
	if exported.Error != nil || len(exported.Records) != 1 || exported.Records[0].UserIDHash != first.UserIDHash {
		t.Fatal("export leaked another account", exported)
	}
	cursor := exported.NextCursor
	if cursor == "" {
		t.Fatal("missing initial export cursor")
	}
	remote := meshPortFixture(t)
	imported = meshStoreImportEncryptedRecords(remote.Database, ctx, scoped, []MeshEncryptedRecord{first, second}, 0, false)
	if imported.Error != nil || imported.Value != 1 {
		t.Fatal("scoped import accepted another account", imported)
	}
	var count int
	if err := remote.Database.QueryRow("SELECT COUNT(*) FROM server_users WHERE user_id_hash=?", second.UserIDHash).Scan(&count); err != nil || count != 0 {
		t.Fatal("foreign identity persisted", count, err)
	}
	deletions := []MeshEncryptedRecordDeletion{
		{UserIDHash: first.UserIDHash, Collection: first.Record.Collection, ID: first.Record.ID, DeletedAt: "2026-10-04T00:00:00Z"},
		{UserIDHash: second.UserIDHash, Collection: second.Record.Collection, ID: second.Record.ID, DeletedAt: "2026-10-04T00:00:00Z"},
	}
	deleted := meshStoreImportEncryptedBatch(store.Database, ctx, scoped, nil, deletions, 0, false)
	if deleted.Error != nil || deleted.Value != 1 {
		t.Fatal("account scoped deletion failed", deleted)
	}
	if err := store.Database.QueryRow("SELECT COUNT(*) FROM server_encrypted_records WHERE user_id_hash=? AND id=?", second.UserIDHash, second.Record.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("foreign tombstone deleted a record", count, err)
	}
	exported = meshStoreExportEncryptedRecords(store.Database, ctx, scoped, cursor, 100)
	if exported.Error != nil || len(exported.Records) != 0 || len(exported.Deletions) != 1 {
		t.Fatal("expected one deletion since the initial export", exported)
	}
	item := exported.Deletions[0]
	if item.UserIDHash != first.UserIDHash || item.Collection != first.Record.Collection || item.ID != first.Record.ID {
		t.Fatal("wrong tombstone exported", item)
	}
	for _, want := range []int{1, 0} {
		applied := meshStoreImportEncryptedBatch(remote.Database, ctx, scoped, nil, exported.Deletions, 0, false)
		if applied.Error != nil || applied.Value != want {
			t.Fatalf("applying deletion: got %+v, want %d changes", applied, want)
		}
	}
	if count := meshHistoryCount(t, remote, ctx, `SELECT COUNT(*) FROM server_encrypted_records
WHERE user_id_hash=? AND collection=? AND id=?`, first.UserIDHash, first.Record.Collection, first.Record.ID); count != 0 {
		t.Fatal("deleted record remains on replica")
	}
}
