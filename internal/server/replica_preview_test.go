//go:build replica_preview

package server

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"mesh/internal/signing"
)

func previewDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec(replicaJournalSchema); err != nil {
		t.Fatal(err)
	}
	return db
}

func previewSign(t *testing.T, key MLDSA44KeyPairResult, message []byte) []byte {
	t.Helper()
	signed := mlDsa44Sign(message, key.PrivateKey)
	if signed.Error != nil {
		t.Fatal(signed.Error)
	}
	return signed.Value
}

func previewOwner(t *testing.T) (replicaPolicy, MLDSA44KeyPairResult, replicaChange) {
	t.Helper()
	owner := newRecordProvenanceFixture(t)
	scope := replicaScope{owner.accountID, "entity", "private.entity.v2.levels"}
	p := replicaPolicy{scope, owner.key.PublicKey, true}
	c := replicaChange{replicaScope: scope, ID: "level", Operation: "put", Sequence: 1, Previous: replicaGenesis, Ciphertext: []byte{1, 2, 3}, Signer: p.Owner}
	c.Signature = previewSign(t, owner.key, c.message())
	return p, owner.key, c
}

func TestReplicaPreviewOfflineCatchup(t *testing.T) {
	ctx := t.Context()
	p, key, first := previewOwner(t)
	source := previewDatabase(t, filepath.Join(t.TempDir(), "source.db"))
	path := filepath.Join(t.TempDir(), "replica.db")
	db := previewDatabase(t, path)
	second := first
	second.Sequence = 2
	second.Previous = signing.SHA256Hex(first.message())
	second.Ciphertext = []byte{4, 5, 6}
	second.Signature = previewSign(t, key, second.message())
	deletion := second
	deletion.Sequence = 3
	deletion.Previous = signing.SHA256Hex(second.message())
	deletion.Operation = "delete"
	deletion.Ciphertext = nil
	deletion.Signature = previewSign(t, key, deletion.message())
	if err := p.apply(ctx, source, []replicaChange{first, second, deletion}, 10); err != nil {
		t.Fatal(err)
	}
	if err := p.apply(ctx, db, []replicaChange{first, deletion}, 10); !errors.Is(err, errReplicaGap) {
		t.Fatal("missing link", err)
	}
	if page, err := p.history(ctx, db, first.ID, 0); err != nil || len(page) != 0 {
		t.Fatal("partial commit", err)
	}
	if err := p.apply(ctx, db, []replicaChange{first}, 10); err != nil {
		t.Fatal(err)
	}
	page, err := p.history(ctx, source, first.ID, 1)
	if err != nil || len(page) != 2 {
		t.Fatal("catchup", err)
	}
	if _, err := db.Exec(`CREATE TRIGGER interrupt BEFORE INSERT ON replica_journal WHEN NEW.sequence=3 BEGIN SELECT RAISE(ABORT,'interrupted'); END`); err != nil {
		t.Fatal(err)
	}
	if err := p.apply(ctx, db, page, 10); err == nil {
		t.Fatal("interrupted write succeeded")
	}
	if _, err := db.Exec(`DROP TRIGGER interrupt`); err != nil {
		t.Fatal(err)
	}
	if rows, err := p.history(ctx, db, first.ID, 1); err != nil || len(rows) != 0 {
		t.Fatal("advanced after interruption", err)
	}
	if err := p.apply(ctx, db, page, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`VACUUM`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = previewDatabase(t, path)
	if err := p.apply(ctx, db, []replicaChange{deletion}, 11); err != nil {
		t.Fatal(err)
	}
	conflict := deletion
	conflict.Operation = "put"
	conflict.Ciphertext = []byte{7}
	conflict.Signature = previewSign(t, key, conflict.message())
	fork := conflict
	fork.Sequence = 4
	fork.Signature = previewSign(t, key, fork.message())
	for _, bad := range []replicaChange{first, second, conflict, fork} {
		if err := p.apply(ctx, db, []replicaChange{bad}, 11); err == nil {
			t.Fatal("accepted stale or conflicting successor")
		}
	}
	rows, err := p.history(ctx, db, first.ID, 0)
	if err != nil || len(rows) != 3 || rows[2].Operation != "delete" || len(rows[2].Ciphertext) != 0 {
		t.Fatal("lost tombstone", err)
	}
}

func TestReplicaPreviewPermissions(t *testing.T) {
	p, owner, first := previewOwner(t)
	device := newRecordProvenanceFixture(t).key
	delegated := first
	delegated.Signer = device.PublicKey
	delegated.Grant = &replicaGrant{From: 10, Until: 20}
	delegated.Grant.Signature = previewSign(t, owner, delegated.grantMessage())
	delegated.Signature = previewSign(t, device, delegated.message())
	for _, test := range []struct {
		name   string
		change replicaChange
		now    int64
		allow  bool
	}{
		{"owner", first, 10, true}, {"device", delegated, 10, true}, {"expired", delegated, 20, false}, {"early", delegated, 9, false},
		{"revoked", delegated, 11, false}, {"disabled", first, 11, false}, {"no-grant", delegated, 11, false}, {"forged-grant", delegated, 11, false},
		{"unsigned", first, 11, false}, {"unsigned-delete", first, 11, false}, {"substituted", first, 11, false}, {"wrong-scope", first, 11, false},
		{"wrong-operation", delegated, 11, false}, {"malformed", first, 11, false}, {"wrong-account", first, 11, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := previewDatabase(t, filepath.Join(t.TempDir(), "journal.db"))
			policy, c := p, test.change
			switch test.name {
			case "revoked":
				id := c.grantID()
				message := p.revocationMessage(id)
				if err := p.revoke(t.Context(), db, id, previewSign(t, device, message)); err == nil {
					t.Fatal("delegate revoked a grant without owner authority")
				}
				if err := p.revoke(t.Context(), db, id, previewSign(t, owner, message)); err != nil {
					t.Fatal(err)
				}
			case "disabled":
				policy.Enabled = false
			case "no-grant":
				c.Grant = nil
				c.Signature = previewSign(t, device, c.message())
			case "forged-grant":
				g := *c.Grant
				g.Signature = previewSign(t, device, c.grantMessage())
				c.Grant = &g
			case "unsigned":
				c.Signature = nil
			case "unsigned-delete":
				c.Operation = "delete"
				c.Ciphertext = nil
				c.Signature = nil
			case "substituted":
				c.Ciphertext = []byte{2}
			case "wrong-scope":
				c.Collection = "private.entity.v2.other"
				c.Signature = previewSign(t, owner, c.message())
			case "wrong-account":
				c.Account = signing.SHA256Hex(device.PublicKey)
				c.Signature = previewSign(t, owner, c.message())
			case "wrong-operation":
				c.Operation = "delete"
				c.Ciphertext = nil
				c.Signature = previewSign(t, device, c.message())
			case "malformed":
				c.ID = "a\nb"
				c.Signature = previewSign(t, owner, c.message())
			}
			err := policy.apply(t.Context(), db, []replicaChange{c}, test.now)
			if (err == nil) != test.allow {
				t.Fatalf("allowed=%v error=%v", test.allow, err)
			}
			rows, err := p.history(t.Context(), db, first.ID, 0)
			if err != nil || (len(rows) == 1) != test.allow {
				t.Fatal("journal mismatch", err)
			}
		})
	}
}
