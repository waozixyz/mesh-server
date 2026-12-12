package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

type accountBackupAccountBackups struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Limiter       *RateLimiter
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
	Error Error
}

type Decoy struct {
	Failures    int64
	LockedUntil int64
	LastFailure int64
}

type Decoys struct {
	Mu      Mutex
	Entries map[string]Decoy
}

type Target struct {
	Account string
	Key     string
	Error   Error
}

type StoredSalt struct {
	Value string
	Found bool
	Error Error
}

type SecretResult struct {
	Value []byte
	Error Error
}

type Attempt struct {
	Status     int
	RetryAfter int64
	Backup     string
	Missing    bool
	Error      Error
}

type Status struct {
	Stored    bool
	UpdatedAt int64
	Error     Error
}

type Removed struct {
	Deleted     bool
	Failures    int64
	LockedUntil int64
	Error       Error
}

func accountBackupDecodeHex(Value string) accountBackupHexBytes {
	var result accountBackupHexBytes
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

const PROOF_HEX_LENGTH = 64
const REFERENCE_MAX_BYTES = 64
const SALT_REQUESTS_PER_MINUTE = 60
const DECOYS_MAX = 65536

var WRONG_CREDENTIALS = "wrong username or password"
var TOO_MANY_ATTEMPTS = "too many attempts"
var decoys Decoys

func accountBackupMinuteWindow() Duration {
	return Duration(60000000000)
}

func accountBackupLowerHex(value string, length int64) bool {
	if int64(len(value)) != length {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		digit := octet >= 48 && octet <= 57
		letter := octet >= 97 && octet <= 102
		if !digit && !letter {
			return false
		}
	}
	return true
}

func accountBackupNoStore(writer ResponseWriter) {
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
}

func accountBackupTooMany(writer ResponseWriter, seconds int64) {
	if seconds < 1 {
		seconds = 1
	}
	httpSetHeader(httpResponseHeaders(writer), "Retry-After", strconv.FormatInt(int64(seconds), 10))
	responseJSON(writer, 429, accountBackupLockedOutput{Error: "too many attempts", RetryAfter: seconds})
}

func accountBackupAllowAddress(backups accountBackupAccountBackups, request *Request, route string, limit int) bool {
	fields := []string{route, clientAddressFromRequest(request)}
	key := strings.Join(fields, "")
	return requestRateAllow(backups.Limiter, backups.Counters, key, limit, accountBackupMinuteWindow())
}

func accountBackupReferenceValid(reference string) bool {
	return len(reference) > 0 && len(reference) <= 64
}

func accountBackupAccountKey(account string) string {
	parts := []string{"account:", account}
	return strings.Join(parts, "")
}

func accountBackupFind(database *Database, context Context, reference string) Target {
	var result Target
	normalized := accountAliasNormalizeAccountAlias(reference)
	resolved := accountLookupResolve(database, context, normalized)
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

func accountBackupNodeSecret(database *Database, context Context) SecretResult {
	var result SecretResult
	destinations := [1]any{&result.Value}
	query := "SELECT secret FROM server_account_backup_secret WHERE id=1"
	value_1 := &result.Error
	(*value_1) = sqlScanRow(sqlQueryRow(database, context, query, nil),
		destinations[:1:1])
	if result.Error == nil && len(result.Value) == 32 {
		return result
	}
	if result.Error != nil && !errorsIs(result.Error,
		sqlNoRows()) {
		return result
	}
	var fresh [32]uint8
	filled := randomFill(fresh[:32:32])
	if filled.Error != nil {
		result.Error = filled.Error
		return result
	}
	arguments := []any{fresh[:32:32]}
	inserted := sqlExec(database, context, "INSERT OR IGNORE INTO server_account_backup_secret(id,secret) VALUES(1,?1)", arguments)
	if inserted.Error != nil {
		result.Error = inserted.Error
		return result
	}
	value_12 := &result.Error
	(*value_12) = sqlScanRow(sqlQueryRow(database, context, query, nil),
		destinations[:1:1])
	if result.Error == nil && len(result.Value) != 32 {
		result.Error = errorsNew("account backup secret is damaged")
	}
	return result
}

func accountBackupDecoySalt(secret []byte, key string) string {
	parts := []string{"account-backup-salt\n", key}
	digest := hmacSha256HMACSHA256(secret, strings.Join(parts, ""))
	if digest.Error != "" {
		return ""
	}
	bytes := []byte(digest.Value)
	return hex.EncodeToString(bytes[:16:16])
}

func accountBackupReadSalt(database *Database, context Context, account string) StoredSalt {
	var result StoredSalt
	arguments := [1]any{account}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT salt FROM server_account_backups WHERE user_id_hash=?1", arguments[:1:1]),
		destinations[:1:1])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
		return result
	}
	result.Found = result.Error == nil
	return result
}

func accountBackupOpenStored(database *Database, context Context, account string, digest string, now int64) Attempt {
	var result Attempt
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		result.Error = opened.Error
		return result
	}
	transaction := opened.Value
	chargeArguments := []any{account, now}
	charged := sqlExecTx(transaction, context, "UPDATE server_account_backups SET failed_attempts=failed_attempts+1 WHERE user_id_hash=?1 AND locked_until<=?2", chargeArguments)
	if charged.Error != nil {
		result.Error = charged.Error
		cleanup_return_0 := result
		sqlRollback(transaction)
		return cleanup_return_0
	}
	affected := sqlRowsAffected(charged.Value)
	if affected.Error != nil {
		result.Error = affected.Error
		cleanup_return_1 := result
		sqlRollback(transaction)
		return cleanup_return_1
	}
	backup := ""
	verifier := ""
	var failures int64 = 0
	var lockedUntil int64 = 0
	arguments := [1]any{account}
	destinations := [4]any{&backup, &verifier, &failures, &lockedUntil}
	read := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT backup,verifier,failed_attempts,locked_until FROM server_account_backups WHERE user_id_hash=?1", arguments[:1:1]),
		destinations[:4:4])
	if errorsIs(read, sqlNoRows()) {
		result.Missing = true
		cleanup_return_2 := result
		sqlRollback(transaction)
		return cleanup_return_2
	}
	if read != nil {
		result.Error = read
		cleanup_return_3 := result
		sqlRollback(transaction)
		return cleanup_return_3
	}
	if affected.Value == 0 {
		result.Status = 429
		result.RetryAfter = lockedUntil - now
		cleanup_return_4 := result
		sqlRollback(transaction)
		return cleanup_return_4
	}
	if constantTimeConstantTimeTextEqual(digest, verifier) {
		cleared := sqlExecTx(transaction, context, "UPDATE server_account_backups SET failed_attempts=0,locked_until=0 WHERE user_id_hash=?1", arguments[:1:1])
		if cleared.Error != nil {
			result.Error = cleared.Error
			cleanup_return_5 := result
			sqlRollback(transaction)
			return cleanup_return_5
		}
		result.Error = sqlCommit(transaction)
		if result.Error == nil {
			result.Status = 200
			result.Backup = backup
		}
		cleanup_return_6 := result
		sqlRollback(transaction)
		return cleanup_return_6
	}
	lock := accountBackupRulesBackupLockSeconds(failures)
	if lock > 0 {
		lockArguments := []any{account, now + lock}
		locked := sqlExecTx(transaction, context, "UPDATE server_account_backups SET locked_until=?2 WHERE user_id_hash=?1", lockArguments)
		if locked.Error != nil {
			result.Error = locked.Error
			cleanup_return_7 := result
			sqlRollback(transaction)
			return cleanup_return_7
		}
	}
	result.Error = sqlCommit(transaction)
	result.Status = 403
	cleanup_return_8 := result
	sqlRollback(transaction)
	return cleanup_return_8
}

func accountBackupPruneDecoys(now int64) {
	var value_0 = decoys.Entries
	var value_1 = make([]string, 0, len(value_0))
	for value_2 := range value_0 {
		value_1 = append(value_1, value_2)
	}
	keys := value_1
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
	syncLock(&decoys.Mu)
	entry := decoys.Entries[key]
	if entry.LockedUntil > now {
		result.Status = 429
		result.RetryAfter = entry.LockedUntil - now
		cleanup_return_0 := result
		syncUnlock(&decoys.Mu)
		return cleanup_return_0
	}
	if entry.Failures == 0 && (int64(len(decoys.Entries)) >=
		65536) {
		accountBackupPruneDecoys(now)
		if int64(len(decoys.Entries)) >=
			65536 {
			result.Status = 429
			result.RetryAfter = 60
			cleanup_return_1 := result
			syncUnlock(&decoys.Mu)
			return cleanup_return_1
		}
	}
	entry.Failures++
	entry.LastFailure = now
	lock := accountBackupRulesBackupLockSeconds(entry.Failures)
	if lock > 0 {
		entry.LockedUntil = now + lock
	}
	var value_15 = &decoys.Entries
	value_16 := key
	var value_17 = entry
	if (*value_15) == nil {
		(*value_15) = make(map[string]Decoy)
	}
	(*value_15)[value_16] = value_17
	result.Status = 403
	cleanup_return_2 := result
	syncUnlock(&decoys.Mu)
	return cleanup_return_2
}

func accountBackupForgetDecoy(key string) {
	syncLock(&decoys.Mu)
	delete(decoys.Entries,
		key,
	)
	syncUnlock(&decoys.Mu)
}

func accountBackupKeepDecoy(key string, failures int64, lockedUntil int64, now int64) {
	if failures == 0 && lockedUntil <= now {
		return
	}
	syncLock(&decoys.Mu)
	entry := Decoy{Failures: failures, LockedUntil: lockedUntil, LastFailure: now}
	var value_0 = &decoys.Entries
	value_1 := key
	var value_2 = entry
	if (*value_0) == nil {
		(*value_0) = make(map[string]Decoy)
	}
	(*value_0)[value_1] = value_2
	syncUnlock(&decoys.Mu)
}

func accountBackupProofDigest(proof string) string {
	decoded := accountBackupDecodeHex(proof)
	if decoded.Error != nil || len(decoded.Value) != 32 {
		return ""
	}
	digest := sha256.Sum256(decoded.Value)
	return hex.EncodeToString(digest[:32:32])
}

func accountBackupSignedInAccount(backups accountBackupAccountBackups, writer ResponseWriter, request *Request) string {
	signed := httpAuthBearerUser(backups.Database, request, backups.Configuration.TokenSecret)
	if signed.Authentication.Error != nil || signed.Authentication.Status != 0 {
		httpAuthRespond(writer, backups.Counters, signed.Authentication)
		return ""
	}
	return signed.Value
}

func accountBackupReadStatus(database *Database, context Context, account string) Status {
	var result Status
	arguments := [1]any{account}
	destinations := [1]any{&result.UpdatedAt}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT updated_at FROM server_account_backups WHERE user_id_hash=?1", arguments[:1:1]),
		destinations[:1:1])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
		return result
	}
	result.Stored = result.Error == nil
	return result
}

func accountBackupRemove(database *Database, context Context, account string) Removed {
	var result Removed
	arguments := [1]any{account}
	destinations := [2]any{&result.Failures, &result.LockedUntil}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "DELETE FROM server_account_backups WHERE user_id_hash=?1 RETURNING failed_attempts,locked_until", arguments[:1:1]),
		destinations[:2:2])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
		return result
	}
	result.Deleted = result.Error == nil
	return result
}

func accountBackupSecret(database *Database, context Context) []byte {
	result := accountBackupNodeSecret(database, context)
	if result.Error != nil {
		var empty []byte
		return empty
	}
	return result.Value
}

func accountBackupSalt(backups accountBackupAccountBackups, writer ResponseWriter, request *Request) {
	accountBackupNoStore(writer)
	if !accountBackupAllowAddress(backups, request, "account-backup-salt:", 60) {
		accountBackupTooMany(writer, 60)
		return
	}
	var input SaltInput
	raw := httpBodyReadJSON(writer, request, 1024)
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !accountBackupReferenceValid(input.Account) {
		responseError(writer, 400, "invalid account")
		return
	}
	context := httpContext(request)
	target := accountBackupFind(backups.Database, context, input.Account)
	if target.Error != nil {
		responseError(writer, 500, "account backup unavailable")
		return
	}
	if target.Account != "" {
		stored := accountBackupReadSalt(backups.Database, context, target.Account)
		if stored.Error != nil {
			responseError(writer, 500, "account backup unavailable")
			return
		}
		if stored.Found {
			responseJSON(writer, 200, SaltOutput{Salt: stored.Value})
			return
		}
	}
	secret := accountBackupNodeSecret(backups.Database, context)
	if secret.Error != nil {
		responseError(writer, 500, "account backup unavailable")
		return
	}
	salt := accountBackupDecoySalt(secret.Value, target.Key)
	if salt == "" {
		responseError(writer, 500, "account backup unavailable")
		return
	}
	responseJSON(writer, 200, SaltOutput{Salt: salt})
}

func accountBackupOpen(backups accountBackupAccountBackups, writer ResponseWriter, request *Request) {
	accountBackupNoStore(writer)
	if !accountBackupAllowAddress(backups, request, "account-backup-open:", 20) {
		accountBackupTooMany(writer, 60)
		return
	}
	var input accountBackupOpenInput
	raw := httpBodyReadJSON(writer, request, 1024)
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !accountBackupReferenceValid(input.Account) {
		responseError(writer, 400, "invalid account")
		return
	}
	proof := strings.ToLower(input.Proof)
	if !accountBackupLowerHex(proof, 64) {
		responseError(writer, 400, "invalid proof")
		return
	}
	digest := accountBackupProofDigest(proof)
	context := httpContext(request)
	target := accountBackupFind(backups.Database, context, input.Account)
	if target.Error != nil {
		responseError(writer, 500, "account backup unavailable")
		return
	}
	now := timeUnix(timeNow())
	var attempt Attempt
	attempt.Missing = true
	if target.Account != "" {
		attempt = accountBackupOpenStored(backups.Database, context, target.Account, digest, now)
		if attempt.Error != nil {
			responseError(writer, 500, "account backup unavailable")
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
		responseJSON(writer, 200, accountBackupOpenOutput{AccountId: target.Account, Backup: attempt.Backup})
		return
	}
	responseError(writer, 403, "wrong username or password")
}

func accountBackupPut(backups accountBackupAccountBackups, writer ResponseWriter, request *Request) {
	accountBackupNoStore(writer)
	account := accountBackupSignedInAccount(backups, writer, request)
	if account == "" {
		return
	}
	var input accountBackupStoreInput
	raw := httpBodyReadJSON(writer, request, 18688)
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) {
		responseError(writer, 400, "invalid account backup")
		return
	}
	input.Salt = strings.ToLower(input.Salt)
	input.Verifier = strings.ToLower(input.Verifier)
	if !accountBackupRulesBackupSealValid(input.Backup, input.Salt, input.Verifier) {
		responseError(writer, 400, "invalid account backup")
		return
	}
	now := timeUnix(timeNow())
	arguments := [5]any{account, input.Backup, input.Salt, input.Verifier, now}
	written := sqlExec(backups.Database, httpContext(request), `INSERT INTO server_account_backups(user_id_hash,backup,salt,verifier,failed_attempts,locked_until,updated_at)
SELECT ?1,?2,?3,?4,0,0,?5 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)
ON CONFLICT(user_id_hash) DO UPDATE SET backup=excluded.backup,salt=excluded.salt,verifier=excluded.verifier,
failed_attempts=0,locked_until=0,updated_at=excluded.updated_at
`, arguments[:5:5])
	if written.Error != nil {
		responseError(writer, 500, "account backup unavailable")
		return
	}
	affected := sqlRowsAffected(written.Value)
	if affected.Error != nil || affected.Value == 0 {
		responseError(writer, 401, "sync account not found")
		return
	}
	accountBackupForgetDecoy(accountBackupAccountKey(account))
	responseJSON(writer, 200, StatusOutput{Stored: true, UpdatedAt: now})
}

func accountBackupReport(backups accountBackupAccountBackups, writer ResponseWriter, request *Request) {
	accountBackupNoStore(writer)
	account := accountBackupSignedInAccount(backups, writer, request)
	if account == "" {
		return
	}
	status := accountBackupReadStatus(backups.Database, httpContext(request), account)
	if status.Error != nil {
		responseError(writer, 500, "account backup unavailable")
		return
	}
	responseJSON(writer, 200, StatusOutput{Stored: status.Stored, UpdatedAt: status.UpdatedAt})
}

func accountBackupDelete(backups accountBackupAccountBackups, writer ResponseWriter, request *Request) {
	accountBackupNoStore(writer)
	account := accountBackupSignedInAccount(backups, writer, request)
	if account == "" {
		return
	}
	removed := accountBackupRemove(backups.Database, httpContext(request), account)
	if removed.Error != nil {
		responseError(writer, 500, "account backup unavailable")
		return
	}
	if removed.Deleted {
		accountBackupKeepDecoy(accountBackupAccountKey(account), removed.Failures, removed.LockedUntil, timeUnix(timeNow()))
	}
	responseJSON(writer, 200, DeletedOutput{Deleted: removed.Deleted})
}
