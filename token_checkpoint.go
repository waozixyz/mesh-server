package main

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"fmt"
)

type checkpointStore interface {
	QueryContext(Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(Context, string, ...any) *sql.Row
	ExecContext(Context, string, ...any) (sql.Result, error)
}

type CheckpointResult struct {
	Value TokenCheckpoint
	Found bool
	Error Error
}

type Buffer = bytes.Buffer

type tokenCheckpointRowsResult struct {
	Value *Rows
	Error Error
}

type tokenCheckpointExecResult struct {
	Value Result
	Error Error
}

type tokenCheckpointWriteResult struct {
	Count int
	Error Error
}

func tokenCheckpointQueryRows(Database checkpointStore, Context Context, Query string, IssuerID string, AssetID string) tokenCheckpointRowsResult {
	var result tokenCheckpointRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query, IssuerID, AssetID)
	return result
}

func tokenCheckpointWriteString(Buffer *Buffer, Value string) tokenCheckpointWriteResult {
	var result tokenCheckpointWriteResult
	result.Count, result.Error = Buffer.WriteString(Value)
	return result
}

func tokenCheckpointInsert(Database checkpointStore, Context Context, Query string, Sequence int64, IssuerID string, AssetID string, Root string, Signature string) tokenCheckpointExecResult {
	var result tokenCheckpointExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query, Sequence, IssuerID, AssetID, Root, Signature)
	return result
}

var ErrCheckpointConflict Error

func tokenCheckpointLatest(database checkpointStore, context Context) CheckpointResult {
	var result CheckpointResult
	var item TokenCheckpoint
	result.Error = database.QueryRowContext(context, `SELECT ledger_seq,issuer_id,asset_id,ledger_root,signature,created_at
FROM token_checkpoints
ORDER BY ledger_seq DESC
LIMIT 1`).Scan(&item.LedgerSeq, &item.IssuerID, &item.AssetID, &item.LedgerRoot, &item.Signature, &item.CreatedAt)
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
		return result
	}
	if result.Error == nil {
		result.Value = item
		result.Found = true
	}
	return result
}

func tokenCheckpointCreate(database *Database, context Context, signer PrivateKey, unavailable Error) CheckpointResult {
	tx, err := database.BeginTx(context, nil)
	if err != nil {
		return CheckpointResult{Error: err}
	}
	defer ignoreCleanupError(tx.Rollback)
	result := tokenCheckpointCreateTx(tx, context, signer, unavailable)
	if result.Error == nil {
		result.Error = tx.Commit()
	}
	return result
}

func tokenCheckpointCreateTx(database *SQLTransaction, context Context, signer PrivateKey, unavailable Error) CheckpointResult {
	var result CheckpointResult
	if len(signer) != 64 {
		result.Error = unavailable
		return result
	}
	queried := tokenCheckpointQueryRows(database, context, `SELECT ledger_seq,event_hash
FROM token_ledger
WHERE issuer_id=?1 AND asset_id=?2
ORDER BY ledger_seq`, "waozi", "waozi:token")
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	var initial []byte
	buffer := bytes.NewBuffer(initial)
	var sequence int64 = 0
	for sqlNext(rows) {
		hash := ""
		result.Error = rows.Scan(&sequence, &hash)
		if result.Error != nil {
			return result
		}
		tokenCheckpointWriteString(buffer, hash)
		buffer.WriteByte(uint8(10))
	}
	result.Error = sqlRowsError(rows)
	if result.Error != nil {
		return result
	}
	root := signingSHA256Hex(buffer.Bytes())
	existing := tokenCheckpointLatest(database, context)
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
	signature := hex.EncodeToString(ed25519Sign(signer, message))
	written := tokenCheckpointInsert(database, context, `INSERT INTO token_checkpoints(ledger_seq,issuer_id,asset_id,ledger_root,signature)
VALUES(?1,?2,?3,?4,?5)`, int64(sequence), "waozi", "waozi:token", root, signature)
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	return tokenCheckpointLatest(database, context)
}

func init() {
	ErrCheckpointConflict = errorsNew("token checkpoint conflict")
}
