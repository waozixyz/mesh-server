package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/signing"
)

const passwordFailureWindowSeconds = 900
const passwordFailureLimit = 10
const passwordGrantSeconds = 300
const passwordGrantBytes = 32

type passwordCredential struct {
	Salt        string
	Verifier    string
	OperationID string
	UpdatedAt   int64
	Found       bool
	Error       error
}

type passwordCharge struct {
	Locked bool
	Error  error
}

type passwordGrant struct {
	Token     string
	ExpiresAt int64
	Error     error
}

type passwordGrantUse struct {
	Account   string
	ClientID  string
	Origin    string
	ExpiresAt int64
	Found     bool
	Error     error
}

// passwordDigest is the stored verifier: SHA-256 of the 32 proof bytes, in hex.
// The proof must already be 64 lowercase hex digits.
func passwordDigest(proof string) string {
	decoded, err := hex.DecodeString(proof)
	if err != nil || len(decoded) != 32 {
		return ""
	}
	digest := sha256.Sum256(decoded)
	return hex.EncodeToString(digest[:])
}

func passwordGrantHash(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

type passwordQueryer interface {
	QueryRowContext(ctx context.Context, query string, arguments ...any) *sql.Row
}

func passwordReadCredential(database passwordQueryer, ctx context.Context, account string) passwordCredential {
	var result passwordCredential
	arguments := [1]any{account}
	destinations := [4]any{&result.Salt, &result.Verifier, &result.OperationID, &result.UpdatedAt}
	query := "SELECT salt,verifier,operation_id,updated_at FROM server_account_passwords WHERE user_id_hash=?1"
	result.Error = database.QueryRowContext(ctx, query, arguments[:]...).Scan(destinations[:]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	result.Found = result.Error == nil
	return result
}

// passwordChargeFailure counts one attempt against subject before the proof is
// compared, so parallel guesses cannot pass the limit. A full window answers
// Locked without counting; a window older than 15 minutes starts over.
func passwordChargeFailure(database *sql.DB, ctx context.Context, subject string, now int64) passwordCharge {
	var result passwordCharge
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		result.Error = opened.Error
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	pruneArguments := []any{now - passwordFailureWindowSeconds}
	pruned := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_account_password_failures WHERE window_started<=?1", pruneArguments)
	if pruned.Error != nil {
		result.Error = pruned.Error
		return result
	}
	var failures int64
	arguments := [1]any{subject}
	destinations := [1]any{&failures}
	read := transaction.QueryRowContext(ctx, "SELECT failures FROM server_account_password_failures WHERE subject=?1", arguments[:]...).Scan(destinations[:]...)
	if read != nil && !errors.Is(read, sql.ErrNoRows) {
		result.Error = read
		return result
	}
	if failures >= passwordFailureLimit {
		result.Locked = true
		return result
	}
	chargeArguments := []any{subject, now}
	charged := dbutil.ExecTx(transaction, ctx, `INSERT INTO server_account_password_failures(subject,window_started,failures)
VALUES(?1,?2,1)
ON CONFLICT(subject) DO UPDATE SET failures=failures+1
`, chargeArguments)
	if charged.Error != nil {
		result.Error = charged.Error
		return result
	}
	result.Error = transaction.Commit()
	return result
}

func passwordClearFailures(database *sql.DB, ctx context.Context, subject string) error {
	arguments := []any{subject}
	cleared := dbutil.Exec(database, ctx, "DELETE FROM server_account_password_failures WHERE subject=?1", arguments)
	return cleared.Error
}

func passwordIssueGrant(database *sql.DB, ctx context.Context, account string, clientID string, origin string, now int64) passwordGrant {
	var result passwordGrant
	var random [passwordGrantBytes]byte
	filled := signing.RandomFill(random[:])
	if filled.Error != nil {
		result.Error = filled.Error
		return result
	}
	token := base64.RawURLEncoding.EncodeToString(random[:])
	expiresAt := now + passwordGrantSeconds
	pruneArguments := []any{now}
	pruned := dbutil.Exec(database, ctx, "DELETE FROM server_account_password_grants WHERE expires_at<?1", pruneArguments)
	if pruned.Error != nil {
		result.Error = pruned.Error
		return result
	}
	arguments := []any{passwordGrantHash(token), account, clientID, origin, expiresAt}
	inserted := dbutil.Exec(database, ctx, `INSERT INTO server_account_password_grants(grant_hash,user_id_hash,client_id,origin,expires_at)
VALUES(?1,?2,?3,?4,?5)
`, arguments)
	if inserted.Error != nil {
		result.Error = inserted.Error
		return result
	}
	result.Token = token
	result.ExpiresAt = expiresAt
	return result
}

// passwordTakeGrant deletes the grant and returns what it was bound to, so a
// grant is spent by the first login that presents it, matching or not.
func passwordTakeGrant(database *sql.DB, ctx context.Context, token string) passwordGrantUse {
	var result passwordGrantUse
	arguments := [1]any{passwordGrantHash(token)}
	destinations := [4]any{&result.Account, &result.ClientID, &result.Origin, &result.ExpiresAt}
	query := "DELETE FROM server_account_password_grants WHERE grant_hash=?1 RETURNING user_id_hash,client_id,origin,expires_at"
	result.Error = database.QueryRowContext(ctx, query, arguments[:]...).Scan(destinations[:]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	result.Found = result.Error == nil
	return result
}

// passwordReplaceTx stores the new verifier, spends every outstanding grant and
// ends every session that was not issued to the changing installation.
func passwordReplaceTx(transaction *sql.Tx, ctx context.Context, account string, clientID string, operationID string, salt string, verifier string, now int64) error {
	arguments := []any{account, salt, verifier, operationID, now}
	updated := dbutil.ExecTx(transaction, ctx, `UPDATE server_account_passwords
SET salt=?2,verifier=?3,operation_id=?4,updated_at=?5
WHERE user_id_hash=?1
`, arguments)
	if updated.Error != nil {
		return updated.Error
	}
	affected := dbutil.RowsAffected(updated.Value)
	if affected.Error != nil {
		return affected.Error
	}
	if affected.Value != 1 {
		return errors.New("password credential disappeared")
	}
	grantArguments := []any{account}
	spent := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_account_password_grants WHERE user_id_hash=?1", grantArguments)
	if spent.Error != nil {
		return spent.Error
	}
	return authn.RevokeOtherClientsTx(transaction, ctx, account, clientID)
}
