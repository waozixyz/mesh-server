package ledger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
)

type checkpointStore interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type CheckpointResult struct {
	Value protocol.TokenCheckpoint
	Found bool
	Error error
}

type tokenCheckpointRowsResult struct {
	Value *sql.Rows
	Error error
}

type tokenCheckpointExecResult struct {
	Value sql.Result
	Error error
}

type tokenCheckpointWriteResult struct {
	Count int
	Error error
}

func tokenCheckpointQueryRows(database checkpointStore, ctx context.Context, query string, issuerID string, assetID string) tokenCheckpointRowsResult {
	var result tokenCheckpointRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query, issuerID, assetID)
	return result
}

func tokenCheckpointWriteString(buffer *bytes.Buffer, value string) tokenCheckpointWriteResult {
	var result tokenCheckpointWriteResult
	result.Count, result.Error = buffer.WriteString(value)
	return result
}

func tokenCheckpointInsert(database checkpointStore, ctx context.Context, query string, sequence int64, issuerID string, assetID string, root string, signature string) tokenCheckpointExecResult {
	var result tokenCheckpointExecResult
	result.Value, result.Error = database.ExecContext(ctx, query, sequence, issuerID, assetID, root, signature)
	return result
}

var ErrCheckpointConflict error

func TokenCheckpointLatest(database checkpointStore, ctx context.Context) CheckpointResult {
	var result CheckpointResult
	var item protocol.TokenCheckpoint
	result.Error = database.QueryRowContext(ctx, `SELECT ledger_seq,issuer_id,asset_id,ledger_root,signature,created_at
FROM token_checkpoints
ORDER BY ledger_seq DESC
LIMIT 1`).Scan(&item.LedgerSeq, &item.IssuerID, &item.AssetID, &item.LedgerRoot, &item.Signature, &item.CreatedAt)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	if result.Error == nil {
		result.Value = item
		result.Found = true
	}
	return result
}

func TokenCheckpointCreate(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, unavailable error) CheckpointResult {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return CheckpointResult{Error: err}
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	result := TokenCheckpointCreateTx(tx, ctx, signer, unavailable)
	if result.Error == nil {
		result.Error = tx.Commit()
	}
	return result
}

func TokenCheckpointCreateTx(database *sql.Tx, ctx context.Context, signer ed25519.PrivateKey, unavailable error) CheckpointResult {
	var result CheckpointResult
	if len(signer) != 64 {
		result.Error = unavailable
		return result
	}
	queried := tokenCheckpointQueryRows(database, ctx, `SELECT ledger_seq,event_hash
FROM token_ledger
WHERE issuer_id=?1 AND asset_id=?2
ORDER BY ledger_seq`, "waozi", "waozi:token")
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	var initial []byte
	buffer := bytes.NewBuffer(initial)
	var sequence int64 = 0
	for rows.Next() {
		hash := ""
		result.Error = rows.Scan(&sequence, &hash)
		if result.Error != nil {
			return result
		}
		tokenCheckpointWriteString(buffer, hash)
		buffer.WriteByte(uint8(10))
	}
	result.Error = rows.Err()
	if result.Error != nil {
		return result
	}
	root := signing.SHA256Hex(buffer.Bytes())
	existing := TokenCheckpointLatest(database, ctx)
	if existing.Error != nil {
		result.Error = existing.Error
		return result
	}
	if existing.Found {
		if existing.Value.LedgerSeq > sequence {
			result.Error = ErrCheckpointConflict
			return result
		}
		if existing.Value.LedgerSeq == sequence {
			if existing.Value.IssuerID == "waozi" && existing.Value.AssetID == "waozi:token" && existing.Value.LedgerRoot == root {
				return existing
			}
			result.Error = ErrCheckpointConflict
			return result
		}
	}
	message := []byte(fmt.Sprintf("ksync-token-checkpoint-v1\n%s\n%s\n%d\n%s\n", "waozi", "waozi:token", int64(sequence), root))
	signature := hex.EncodeToString(ed25519.Sign(signer, message))
	written := tokenCheckpointInsert(database, ctx, `INSERT INTO token_checkpoints(ledger_seq,issuer_id,asset_id,ledger_root,signature)
VALUES(?1,?2,?3,?4,?5)`, int64(sequence), "waozi", "waozi:token", root, signature)
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	return TokenCheckpointLatest(database, ctx)
}

func init() {
	ErrCheckpointConflict = errors.New("token checkpoint conflict")
}
