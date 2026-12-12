package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type accountBackups struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Limiter       *transport.RateLimiter
}

type SaltInput struct {
	Account string `json:"account"`
}

type accountBackupOpenInput struct {
	Account string `json:"account"`
	Proof   string `json:"proof"`
}

type accountBackupStoreInput struct {
	Backup   string `json:"backup"`
	Salt     string `json:"salt"`
	Verifier string `json:"verifier"`
}

type SaltOutput struct {
	Salt string `json:"salt"`
}

type accountBackupOpenOutput struct {
	AccountId string `json:"account_id"`
	Backup    string `json:"backup"`
}

type accountBackupLockedOutput struct {
	Error      string `json:"error"`
	RetryAfter int64  `json:"retry_after"`
}

type StatusOutput struct {
	Stored    bool  `json:"stored"`
	UpdatedAt int64 `json:"updated_at"`
}

type DeletedOutput struct {
	Deleted bool `json:"deleted"`
}

type accountBackupHexBytes struct {
	Value []byte
	Error error
}

type Decoy struct {
	Failures    int64
	LockedUntil int64
	LastFailure int64
}

type Decoys struct {
	Mu      sync.Mutex
	Entries map[string]Decoy
}

type Target struct {
	Account string
	Key     string
	Error   error
}

type StoredSalt struct {
	Value string
	Found bool
	Error error
}

type SecretResult struct {
	Value []byte
	Error error
}

type Attempt struct {
	Status     int
	RetryAfter int64
	Backup     string
	Missing    bool
	Error      error
}

type Status struct {
	Stored    bool
	UpdatedAt int64
	Error     error
}

type Removed struct {
	Deleted     bool
	Failures    int64
	LockedUntil int64
	Error       error
}

func accountBackupDecodeHex(value string) accountBackupHexBytes {
	var result accountBackupHexBytes
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

const PROOF_HEX_LENGTH = 64
const REFERENCE_MAX_BYTES = 64
const SALT_REQUESTS_PER_MINUTE = 60
const DECOYS_MAX = 65536

var WRONG_CREDENTIALS = "wrong username or password"
var TOO_MANY_ATTEMPTS = "too many attempts"
var decoys Decoys

func accountBackupMinuteWindow() time.Duration {
	return time.Minute
}

func accountBackupLowerHex(value string, length int64) bool {
	if int64(len(value)) != length {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		digit := octet >= 48 && octet <= 57
		letter := octet >= 97 && octet <= 102
		if !digit && !letter {
			return false
		}
	}
	return true
}

func accountBackupNoStore(writer http.ResponseWriter) {
	writer.Header().Set("Cache-Control", "private, no-store")
}

func accountBackupTooMany(writer http.ResponseWriter, seconds int64) {
	if seconds < 1 {
		seconds = 1
	}
	writer.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
	transport.WriteJSON(writer, 429, accountBackupLockedOutput{Error: "too many attempts", RetryAfter: seconds})
}

func accountBackupAllowAddress(backups accountBackups, request *http.Request, route string, limit int) bool {
	fields := []string{route, netutil.ClientAddressFromRequest(request)}
	key := strings.Join(fields, "")
	return transport.RequestRateAllow(backups.Limiter, backups.Counters, key, limit, accountBackupMinuteWindow())
}

func accountBackupReferenceValid(reference string) bool {
	return len(reference) > 0 && len(reference) <= 64
}

func accountBackupAccountKey(account string) string {
	parts := []string{"account:", account}
	return strings.Join(parts, "")
}

func accountBackupFind(database *sql.DB, ctx context.Context, reference string) Target {
	var result Target
	normalized := protocol.AccountAliasNormalizeAccountAlias(reference)
	resolved := accountLookupResolve(database, ctx, normalized)
	if resolved.Error != nil {
		result.Error = resolved.Error
		return result
	}
	if resolved.Found {
		result.Account = resolved.Value
		result.Key = accountBackupAccountKey(resolved.Value)
		return result
	}
	parts := []string{"reference:", normalized}
	result.Key = strings.Join(parts, "")
	return result
}

func accountBackupNodeSecret(database *sql.DB, ctx context.Context) SecretResult {
	var result SecretResult
	destinations := [1]any{&result.Value}
	query := "SELECT secret FROM server_account_backup_secret WHERE id=1"
	result.Error = database.QueryRowContext(ctx, query).Scan(destinations[:1:1]...)
	if result.Error == nil && len(result.Value) == 32 {
		return result
	}
	if result.Error != nil && !errors.Is(result.Error,
		sql.ErrNoRows) {
		return result
	}
	var fresh [32]uint8
	filled := signing.RandomFill(fresh[:32:32])
	if filled.Error != nil {
		result.Error = filled.Error
		return result
	}
	arguments := []any{fresh[:32:32]}
	inserted := dbutil.Exec(database, ctx, "INSERT OR IGNORE INTO server_account_backup_secret(id,secret) VALUES(1,?1)", arguments)
	if inserted.Error != nil {
		result.Error = inserted.Error
		return result
	}
	result.Error = database.QueryRowContext(ctx, query).Scan(destinations[:1:1]...)
	if result.Error == nil && len(result.Value) != 32 {
		result.Error = errors.New("account backup secret is damaged")
	}
	return result
}

func accountBackupDecoySalt(secret []byte, key string) string {
	parts := []string{"account-backup-salt\n", key}
	digest := signing.HMACSHA256(secret, strings.Join(parts, ""))
	if digest.Error != "" {
		return ""
	}
	bytes := []byte(digest.Value)
	return hex.EncodeToString(bytes[:16:16])
}

func accountBackupReadSalt(database *sql.DB, ctx context.Context, account string) StoredSalt {
	var result StoredSalt
	arguments := [1]any{account}
	destinations := [1]any{&result.Value}
	result.Error = database.QueryRowContext(ctx, "SELECT salt FROM server_account_backups WHERE user_id_hash=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	result.Found = result.Error == nil
	return result
}

func accountBackupOpenStored(database *sql.DB, ctx context.Context, account string, digest string, now int64) Attempt {
	var result Attempt
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		result.Error = opened.Error
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	chargeArguments := []any{account, now}
	charged := dbutil.ExecTx(transaction, ctx, "UPDATE server_account_backups SET failed_attempts=failed_attempts+1 WHERE user_id_hash=?1 AND locked_until<=?2", chargeArguments)
	if charged.Error != nil {
		result.Error = charged.Error
		return result
	}
	affected := dbutil.RowsAffected(charged.Value)
	if affected.Error != nil {
		result.Error = affected.Error
		return result
	}
	backup := ""
	verifier := ""
	var failures int64 = 0
	var lockedUntil int64 = 0
	arguments := [1]any{account}
	destinations := [4]any{&backup, &verifier, &failures, &lockedUntil}
	read := transaction.QueryRowContext(ctx, "SELECT backup,verifier,failed_attempts,locked_until FROM server_account_backups WHERE user_id_hash=?1", arguments[:1:1]...).Scan(destinations[:4:4]...)
	if errors.Is(read, sql.ErrNoRows) {
		result.Missing = true
		return result
	}
	if read != nil {
		result.Error = read
		return result
	}
	if affected.Value == 0 {
		result.Status = 429
		result.RetryAfter = lockedUntil - now
		return result
	}
	if signing.EqualText(digest, verifier) {
		cleared := dbutil.ExecTx(transaction, ctx, "UPDATE server_account_backups SET failed_attempts=0,locked_until=0 WHERE user_id_hash=?1", arguments[:1:1])
		if cleared.Error != nil {
			result.Error = cleared.Error
			return result
		}
		result.Error = transaction.Commit()
		if result.Error == nil {
			result.Status = 200
			result.Backup = backup
		}
		return result
	}
	lock := authn.AccountBackupRulesBackupLockSeconds(failures)
	if lock > 0 {
		lockArguments := []any{account, now + lock}
		locked := dbutil.ExecTx(transaction, ctx, "UPDATE server_account_backups SET locked_until=?2 WHERE user_id_hash=?1", lockArguments)
		if locked.Error != nil {
			result.Error = locked.Error
			return result
		}
	}
	result.Error = transaction.Commit()
	result.Status = 403
	return result
}

func accountBackupPruneDecoys(now int64) {
	keys := make([]string, 0, len(decoys.Entries))
	for key := range decoys.Entries {
		keys = append(keys, key)
	}
	for _, key := range keys {
		entry := decoys.Entries[key]
		if entry.LockedUntil <= now && now-entry.LastFailure > 86400 {
			delete(decoys.Entries,
				key,
			)
		}
	}
}

func accountBackupOpenDecoy(key string, now int64) Attempt {
	var result Attempt
	decoys.Mu.Lock()
	defer decoys.Mu.Unlock()
	entry := decoys.Entries[key]
	if entry.LockedUntil > now {
		result.Status = 429
		result.RetryAfter = entry.LockedUntil - now
		return result
	}
	if entry.Failures == 0 && (int64(len(decoys.Entries)) >=
		65536) {
		accountBackupPruneDecoys(now)
		if int64(len(decoys.Entries)) >=
			65536 {
			result.Status = 429
			result.RetryAfter = 60
			return result
		}
	}
	entry.Failures++
	entry.LastFailure = now
	lock := authn.AccountBackupRulesBackupLockSeconds(entry.Failures)
	if lock > 0 {
		entry.LockedUntil = now + lock
	}
	if decoys.Entries == nil {
		decoys.Entries = make(map[string]Decoy)
	}
	decoys.Entries[key] = entry
	result.Status = 403
	return result
}

func accountBackupForgetDecoy(key string) {
	decoys.Mu.Lock()
	delete(decoys.Entries,
		key,
	)
	decoys.Mu.Unlock()
}

func accountBackupKeepDecoy(key string, failures int64, lockedUntil int64, now int64) {
	if failures == 0 && lockedUntil <= now {
		return
	}
	decoys.Mu.Lock()
	entry := Decoy{Failures: failures, LockedUntil: lockedUntil, LastFailure: now}
	if decoys.Entries == nil {
		decoys.Entries = make(map[string]Decoy)
	}
	decoys.Entries[key] = entry
	decoys.Mu.Unlock()
}

func accountBackupProofDigest(proof string) string {
	decoded := accountBackupDecodeHex(proof)
	if decoded.Error != nil || len(decoded.Value) != 32 {
		return ""
	}
	digest := sha256.Sum256(decoded.Value)
	return hex.EncodeToString(digest[:32:32])
}

func accountBackupSignedInAccount(backups accountBackups, writer http.ResponseWriter, request *http.Request) string {
	signed := authn.BearerUser(backups.Database, request, backups.Configuration.TokenSecret)
	if signed.Authentication.Error != nil || signed.Authentication.Status != 0 {
		authn.Respond(writer, backups.Counters, signed.Authentication)
		return ""
	}
	return signed.Value
}

func accountBackupReadStatus(database *sql.DB, ctx context.Context, account string) Status {
	var result Status
	arguments := [1]any{account}
	destinations := [1]any{&result.UpdatedAt}
	result.Error = database.QueryRowContext(ctx, "SELECT updated_at FROM server_account_backups WHERE user_id_hash=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	result.Stored = result.Error == nil
	return result
}

func accountBackupRemove(database *sql.DB, ctx context.Context, account string) Removed {
	var result Removed
	arguments := [1]any{account}
	destinations := [2]any{&result.Failures, &result.LockedUntil}
	result.Error = database.QueryRowContext(ctx, "DELETE FROM server_account_backups WHERE user_id_hash=?1 RETURNING failed_attempts,locked_until", arguments[:1:1]...).Scan(destinations[:2:2]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	result.Deleted = result.Error == nil
	return result
}

func accountBackupSecret(database *sql.DB, ctx context.Context) []byte {
	result := accountBackupNodeSecret(database, ctx)
	if result.Error != nil {
		var empty []byte
		return empty
	}
	return result.Value
}

func accountBackupSalt(backups accountBackups, writer http.ResponseWriter, request *http.Request) {
	accountBackupNoStore(writer)
	if !accountBackupAllowAddress(backups, request, "account-backup-salt:", 60) {
		accountBackupTooMany(writer, 60)
		return
	}
	var input SaltInput
	raw := transport.ReadJSON(writer, request, 1024)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !accountBackupReferenceValid(input.Account) {
		transport.WriteError(writer, 400, "invalid account")
		return
	}
	ctx := request.Context()
	target := accountBackupFind(backups.Database, ctx, input.Account)
	if target.Error != nil {
		transport.WriteError(writer, 500, "account backup unavailable")
		return
	}
	if target.Account != "" {
		stored := accountBackupReadSalt(backups.Database, ctx, target.Account)
		if stored.Error != nil {
			transport.WriteError(writer, 500, "account backup unavailable")
			return
		}
		if stored.Found {
			transport.WriteJSON(writer, 200, SaltOutput{Salt: stored.Value})
			return
		}
	}
	secret := accountBackupNodeSecret(backups.Database, ctx)
	if secret.Error != nil {
		transport.WriteError(writer, 500, "account backup unavailable")
		return
	}
	salt := accountBackupDecoySalt(secret.Value, target.Key)
	if salt == "" {
		transport.WriteError(writer, 500, "account backup unavailable")
		return
	}
	transport.WriteJSON(writer, 200, SaltOutput{Salt: salt})
}

func accountBackupOpen(backups accountBackups, writer http.ResponseWriter, request *http.Request) {
	accountBackupNoStore(writer)
	if !accountBackupAllowAddress(backups, request, "account-backup-open:", 20) {
		accountBackupTooMany(writer, 60)
		return
	}
	var input accountBackupOpenInput
	raw := transport.ReadJSON(writer, request, 1024)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !accountBackupReferenceValid(input.Account) {
		transport.WriteError(writer, 400, "invalid account")
		return
	}
	proof := strings.ToLower(input.Proof)
	if !accountBackupLowerHex(proof, 64) {
		transport.WriteError(writer, 400, "invalid proof")
		return
	}
	digest := accountBackupProofDigest(proof)
	ctx := request.Context()
	target := accountBackupFind(backups.Database, ctx, input.Account)
	if target.Error != nil {
		transport.WriteError(writer, 500, "account backup unavailable")
		return
	}
	now := time.Now().Unix()
	var attempt Attempt
	attempt.Missing = true
	if target.Account != "" {
		attempt = accountBackupOpenStored(backups.Database, ctx, target.Account, digest, now)
		if attempt.Error != nil {
			transport.WriteError(writer, 500, "account backup unavailable")
			return
		}
	}
	if attempt.Missing {
		attempt = accountBackupOpenDecoy(target.Key, now)
	}
	if attempt.Status == 429 {
		accountBackupTooMany(writer, attempt.RetryAfter)
		return
	}
	if attempt.Status == 200 {
		transport.WriteJSON(writer, 200, accountBackupOpenOutput{AccountId: target.Account, Backup: attempt.Backup})
		return
	}
	transport.WriteError(writer, 403, "wrong username or password")
}

func accountBackupPut(backups accountBackups, writer http.ResponseWriter, request *http.Request) {
	accountBackupNoStore(writer)
	account := accountBackupSignedInAccount(backups, writer, request)
	if account == "" {
		return
	}
	var input accountBackupStoreInput
	raw := transport.ReadJSON(writer, request, 18688)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) {
		transport.WriteError(writer, 400, "invalid account backup")
		return
	}
	input.Salt = strings.ToLower(input.Salt)
	input.Verifier = strings.ToLower(input.Verifier)
	if !authn.AccountBackupRulesBackupSealValid(input.Backup, input.Salt, input.Verifier) {
		transport.WriteError(writer, 400, "invalid account backup")
		return
	}
	now := time.Now().Unix()
	arguments := [5]any{account, input.Backup, input.Salt, input.Verifier, now}
	written := dbutil.Exec(backups.Database, request.Context(), `INSERT INTO server_account_backups(user_id_hash,backup,salt,verifier,failed_attempts,locked_until,updated_at)
SELECT ?1,?2,?3,?4,0,0,?5 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)
ON CONFLICT(user_id_hash) DO UPDATE SET backup=excluded.backup,salt=excluded.salt,verifier=excluded.verifier,
failed_attempts=0,locked_until=0,updated_at=excluded.updated_at
`, arguments[:5:5])
	if written.Error != nil {
		transport.WriteError(writer, 500, "account backup unavailable")
		return
	}
	affected := dbutil.RowsAffected(written.Value)
	if affected.Error != nil || affected.Value == 0 {
		transport.WriteError(writer, 401, "sync account not found")
		return
	}
	accountBackupForgetDecoy(accountBackupAccountKey(account))
	transport.WriteJSON(writer, 200, StatusOutput{Stored: true, UpdatedAt: now})
}

func accountBackupReport(backups accountBackups, writer http.ResponseWriter, request *http.Request) {
	accountBackupNoStore(writer)
	account := accountBackupSignedInAccount(backups, writer, request)
	if account == "" {
		return
	}
	status := accountBackupReadStatus(backups.Database, request.Context(), account)
	if status.Error != nil {
		transport.WriteError(writer, 500, "account backup unavailable")
		return
	}
	transport.WriteJSON(writer, 200, StatusOutput{Stored: status.Stored, UpdatedAt: status.UpdatedAt})
}

func accountBackupDelete(backups accountBackups, writer http.ResponseWriter, request *http.Request) {
	accountBackupNoStore(writer)
	account := accountBackupSignedInAccount(backups, writer, request)
	if account == "" {
		return
	}
	removed := accountBackupRemove(backups.Database, request.Context(), account)
	if removed.Error != nil {
		transport.WriteError(writer, 500, "account backup unavailable")
		return
	}
	if removed.Deleted {
		accountBackupKeepDecoy(accountBackupAccountKey(account), removed.Failures, removed.LockedUntil, time.Now().Unix())
	}
	transport.WriteJSON(writer, 200, DeletedOutput{Deleted: removed.Deleted})
}
