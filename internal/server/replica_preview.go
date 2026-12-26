//go:build replica_preview

package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

// This separate journal has no production route or legacy record table. The
// scope and owner key come from local policy, never from the sending peer.
type replicaScope struct {
	Account, App, Collection string
}

type replicaPolicy struct {
	replicaScope
	Owner   []byte
	Enabled bool
}

type replicaGrant struct {
	From, Until int64
	Signature   []byte
}

type replicaChange struct {
	replicaScope
	ID, Operation, Previous       string
	Sequence                      int64
	Ciphertext, Signer, Signature []byte
	Grant                         *replicaGrant
}

const replicaGenesis = "initial"

var errReplicaGap = errors.New("missing replica predecessor")

func (c replicaChange) grantMessage() []byte {
	return []byte(strings.Join([]string{"mesh-replica-grant-v1", c.Account, c.App, c.Collection,
		c.Operation, signing.SHA256Hex(c.Signer), strconv.FormatInt(c.Grant.From, 10), strconv.FormatInt(c.Grant.Until, 10), ""}, "\n"))
}

func (c replicaChange) grantID() string {
	if c.Grant == nil {
		return "owner"
	}
	return signing.SHA256Hex(c.grantMessage())
}

func (c replicaChange) message() []byte {
	return []byte(strings.Join([]string{"mesh-replica-change-v1", c.Account, c.App, c.Collection, c.ID,
		c.Operation, c.Previous, strconv.FormatInt(c.Sequence, 10), signing.SHA256Hex(c.Signer), c.grantID(), signing.SHA256Hex(c.Ciphertext), ""}, "\n"))
}

func (p replicaPolicy) valid() bool {
	return p.Enabled && len(p.Owner) == wire.MLDSA44PublicKeySize && signing.SHA256Hex(p.Owner) == p.Account &&
		wire.ValidNamespaceSegment(p.App) && wire.ValidNamespace(p.Collection) && wire.ValidEncryptedHierarchyCollection(p.Collection) && protocol.ScopeCollectionOwnerApp(p.Collection) == p.App
}

func (p replicaPolicy) verify(ctx context.Context, tx *sql.Tx, c replicaChange, now int64) error {
	if c.replicaScope != p.replicaScope || !wire.ValidEncryptedRecordID(c.ID) || c.Sequence < 1 ||
		(c.Sequence == 1 && c.Previous != replicaGenesis) || (c.Sequence > 1 && !wire.ValidUserID(c.Previous)) {
		return errors.New("invalid replica scope or predecessor")
	}
	if !(c.Operation == "delete" && len(c.Ciphertext) == 0 || c.Operation == "put" && len(c.Ciphertext) > 0) {
		return errors.New("invalid replica operation or payload")
	}
	if c.Grant == nil {
		if signing.SHA256Hex(c.Signer) != p.Account {
			return errors.New("replica signer is not the owner")
		}
	} else {
		g := c.Grant
		if g.From <= 0 || now < g.From || now >= g.Until || !mlDsa44Verify(p.Owner, c.grantMessage(), g.Signature) {
			return errors.New("invalid or expired replica grant")
		}
		var revoked bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM replica_revoked
 WHERE account=? AND app=? AND collection=? AND grant_id=?)`, p.Account, p.App, p.Collection, c.grantID()).Scan(&revoked); err != nil {
			return err
		}
		if revoked {
			return errors.New("revoked replica grant")
		}
	}
	if !mlDsa44Verify(c.Signer, c.message(), c.Signature) {
		return errors.New("invalid replica signature")
	}
	return nil
}

// The append-only journal is also the applied cursor. Every row keeps the
// exact signed evidence and payload, including tombstones. Never derive the
// cursor from peer-supplied timestamps or acknowledge an uncommitted page.
const replicaJournalSchema = `
CREATE TABLE IF NOT EXISTS replica_revoked(account TEXT,app TEXT,collection TEXT,grant_id TEXT,signature BLOB NOT NULL,
 PRIMARY KEY(account,app,collection,grant_id));
CREATE TABLE IF NOT EXISTS replica_journal(
 position INTEGER PRIMARY KEY, account TEXT NOT NULL, app TEXT NOT NULL,
 collection TEXT NOT NULL, id TEXT NOT NULL, sequence INTEGER NOT NULL,
 digest TEXT NOT NULL, evidence BLOB NOT NULL,
 UNIQUE(account,app,collection,id,sequence));`

func (p replicaPolicy) appendChange(ctx context.Context, tx *sql.Tx, c replicaChange, now int64) error {
	if err := p.verify(ctx, tx, c, now); err != nil {
		return err
	}
	var sequence int64
	previous := replicaGenesis
	err := tx.QueryRowContext(ctx, `SELECT sequence,digest FROM replica_journal
 WHERE account=? AND app=? AND collection=? AND id=? ORDER BY sequence DESC LIMIT 1`, p.Account, p.App, p.Collection, c.ID).Scan(&sequence, &previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	digest := signing.SHA256Hex(c.message())
	if sequence == c.Sequence && previous == digest {
		return nil
	}
	if c.Sequence > sequence+1 {
		return fmt.Errorf("%w for %s at %d", errReplicaGap, c.ID, sequence+1)
	}
	if c.Sequence != sequence+1 || previous != c.Previous {
		return errors.New("stale or conflicting replica change")
	}
	evidence, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO replica_journal(account,app,collection,id,sequence,digest,evidence)
 VALUES(?,?,?,?,?,?,?)`, p.Account, p.App, p.Collection, c.ID, c.Sequence, digest, evidence)
	return err
}

func (p replicaPolicy) apply(ctx context.Context, db *sql.DB, page []replicaChange, now int64) error {
	if !p.valid() || now <= 0 || len(page) == 0 || len(page) > 100 {
		return errors.New("invalid replica policy or page")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range page {
		if err := p.appendChange(ctx, tx, c, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Read an ordered range after a durable per-record head. A receiver checks
// every link again, even when the source is another authenticated node.
func (p replicaPolicy) history(ctx context.Context, db *sql.DB, id string, after int64) ([]replicaChange, error) {
	if !p.valid() || !wire.ValidEncryptedRecordID(id) || after < 0 {
		return nil, errors.New("invalid replica history request")
	}
	rows, err := db.QueryContext(ctx, `SELECT evidence FROM replica_journal WHERE account=? AND app=? AND collection=? AND id=? AND sequence>? ORDER BY sequence LIMIT 100`, p.Account, p.App, p.Collection, id, after)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var page []replicaChange
	for rows.Next() {
		var data []byte
		var c replicaChange
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, err
		}
		if c.replicaScope != p.replicaScope || c.ID != id || c.Sequence != after+1 {
			return nil, errReplicaGap
		}
		page = append(page, c)
		after++
	}
	return page, rows.Err()
}

// Only a locally pinned owner can revoke a scoped grant. Revocations remain
// effective if the same grant is later replayed through a different peer.
func (p replicaPolicy) revocationMessage(id string) []byte {
	return []byte(strings.Join([]string{"mesh-replica-revoke-v1", p.Account, p.App, p.Collection, id, ""}, "\n"))
}

func (p replicaPolicy) revoke(ctx context.Context, db *sql.DB, id string, signature []byte) error {
	if !p.valid() || !wire.ValidUserID(id) || !mlDsa44Verify(p.Owner, p.revocationMessage(id), signature) {
		return errors.New("invalid replica revocation")
	}
	_, err := db.ExecContext(ctx, `INSERT INTO replica_revoked(account,app,collection,grant_id,signature)
 VALUES(?,?,?,?,?) ON CONFLICT(account,app,collection,grant_id) DO NOTHING`, p.Account, p.App, p.Collection, id, signature)
	return err
}
