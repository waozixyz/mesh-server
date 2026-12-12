package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

type accountPasskeyAccountPasskeys struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Limiter       *RateLimiter
}

type accountPasskeyOpenInput struct {
	Account    string `json:"account"`
	Credential string `json:"credential"`
	Proof      string `json:"proof"`
}

type accountPasskeyStoreInput struct {
	Credential string `json:"credential"`
	Label      string `json:"label"`
	Verifier   string `json:"verifier"`
	Wrapper    string `json:"wrapper"`
}

type RemoveInput struct {
	Credential string `json:"credential"`
}

type accountPasskeyOpenOutput struct {
	AccountId string `json:"account_id"`
	Wrapper   string `json:"wrapper"`
}

type StoredOutput struct {
	Stored bool `json:"stored"`
}

type RemovedOutput struct {
	Deleted bool `json:"deleted"`
}

type PasskeyEntry struct {
	Credential string `json:"credential"`
	Label      string `json:"label"`
	CreatedAt  int64  `json:"created_at"`
}

type ListOutput struct {
	Passkeys []PasskeyEntry `json:"passkeys"`
}

type accountPasskeyLockedOutput struct {
	Error      string `json:"error"`
	RetryAfter int64  `json:"retry_after"`
}

type accountPasskeyHexBytes struct {
	Value []byte
	Error Error
}

func accountPasskeyDecodeHex(Value string) accountPasskeyHexBytes {
	var result accountPasskeyHexBytes
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

const RETRY_SECONDS = 60

var WRONG_PASSKEY = "passkey not recognized"

func accountPasskeyMinuteWindow() Duration {
	return Duration(60000000000)
}

func accountPasskeyNoStore(writer ResponseWriter) {
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
}

func accountPasskeyProofDigest(proof string) string {
	decoded := accountPasskeyDecodeHex(proof)
	if decoded.Error != nil || len(decoded.Value) != 32 {
		return ""
	}
	digest := sha256.Sum256(decoded.Value)
	return hex.EncodeToString(digest[:32:32])
}

func accountPasskeySignedInAccount(passkeys accountPasskeyAccountPasskeys, writer ResponseWriter, request *Request) string {
	signed := httpAuthBearerUser(passkeys.Database, request, passkeys.Configuration.TokenSecret)
	if signed.Authentication.Error != nil || signed.Authentication.Status != 0 {
		httpAuthRespond(writer, passkeys.Counters, signed.Authentication)
		return ""
	}
	return signed.Value
}

func accountPasskeyWrapperValid(input accountPasskeyStoreInput) bool {
	return accountPasskeyRulesPasskeyWrapperValid(input.Wrapper, input.Credential) && accountPasskeyRulesLowerHex64(input.Verifier) && accountPasskeyRulesPasskeyLabelValid(input.Label)

}

func accountPasskeyCountPasskeys(database *Database, context Context, account string, except string, result *int64) Error {
	arguments := [2]any{account, except}
	destinations := [1]any{result}
	return sqlScanRow(sqlQueryRow(database, context, "SELECT COUNT(*) FROM server_account_passkeys WHERE user_id_hash=?1 AND credential<>?2", arguments[:2:2]),
		destinations[:1:1])
}

func accountPasskeyOpen(passkeys accountPasskeyAccountPasskeys, writer ResponseWriter, request *Request) {
	accountPasskeyNoStore(writer)
	fields := []string{"account-passkey-open:", clientAddressFromRequest(request)}
	if !requestRateAllow(passkeys.Limiter, passkeys.Counters, strings.Join(fields, ""), 20, accountPasskeyMinuteWindow()) {
		httpSetHeader(httpResponseHeaders(writer), "Retry-After", "60")
		responseJSON(writer, 429, accountPasskeyLockedOutput{Error: "too many attempts", RetryAfter: 60})
		return
	}
	var input accountPasskeyOpenInput
	raw := httpBodyReadJSON(writer, request, 1024)
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !accountPasskeyRulesLowerHex64(input.Account) || !accountPasskeyRulesLowerHex64(input.Credential) || !accountPasskeyRulesLowerHex64(input.Proof) {
		responseError(writer, 400, "invalid passkey request")
		return
	}
	digest := accountPasskeyProofDigest(input.Proof)
	verifier := ""
	wrapper := ""
	arguments := [2]any{input.Account, input.Credential}
	destinations := [2]any{&verifier, &wrapper}
	found := sqlScanRow(sqlQueryRow(passkeys.Database, httpContext(request), "SELECT verifier,wrapper FROM server_account_passkeys WHERE user_id_hash=?1 AND credential=?2", arguments[:2:2]),
		destinations[:2:2])
	if found != nil && !errorsIs(found, sqlNoRows()) {
		responseError(writer, 500, "account passkey unavailable")
		return
	}
	if found != nil || digest == "" || !constantTimeConstantTimeTextEqual(digest, verifier) {
		responseError(writer, 403, "passkey not recognized")
		return
	}
	responseJSON(writer, 200, accountPasskeyOpenOutput{AccountId: input.Account, Wrapper: wrapper})
}

func accountPasskeyPut(passkeys accountPasskeyAccountPasskeys, writer ResponseWriter, request *Request) {
	accountPasskeyNoStore(writer)
	account := accountPasskeySignedInAccount(passkeys, writer, request)
	if account == "" {
		return
	}
	var input accountPasskeyStoreInput
	raw := httpBodyReadJSON(writer, request, 18824)
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !accountPasskeyWrapperValid(input) {
		responseError(writer, 400, "invalid passkey copy")
		return
	}
	context := httpContext(request)
	var others int64 = 0
	counted := accountPasskeyCountPasskeys(passkeys.Database, context, account, input.Credential, &others)
	if counted != nil {
		responseError(writer, 500, "account passkey unavailable")
		return
	}
	if others >= 8 {
		responseError(writer, 409, "too many passkeys")
		return
	}
	now := timeUnix(timeNow())
	arguments := [7]any{account, input.Credential, input.Wrapper, input.Verifier, input.Label, now, 8}
	written := sqlExec(passkeys.Database, context, `INSERT INTO server_account_passkeys(user_id_hash,credential,wrapper,verifier,label,created_at)
SELECT ?1,?2,?3,?4,?5,?6 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)
AND (SELECT COUNT(*) FROM server_account_passkeys WHERE user_id_hash=?1 AND credential<>?2)<?7
ON CONFLICT(user_id_hash,credential) DO UPDATE SET wrapper=excluded.wrapper,verifier=excluded.verifier,label=excluded.label
`, arguments[:7:7])
	if written.Error != nil {
		responseError(writer, 500, "account passkey unavailable")
		return
	}
	affected := sqlRowsAffected(written.Value)
	if affected.Error == nil && affected.Value == 0 {
		recount := accountPasskeyCountPasskeys(passkeys.Database, context, account, input.Credential, &others)
		if recount == nil && others >= 8 {
			responseError(writer, 409, "too many passkeys")
			return
		}
	}
	if affected.Error != nil || affected.Value == 0 {
		responseError(writer, 401, "sync account not found")
		return
	}
	responseJSON(writer, 200, StoredOutput{Stored: true})
}

func accountPasskeyList(passkeys accountPasskeyAccountPasskeys, writer ResponseWriter, request *Request) {
	accountPasskeyNoStore(writer)
	account := accountPasskeySignedInAccount(passkeys, writer, request)
	if account == "" {
		return
	}
	arguments := []any{account}
	queried := sqlQuery(passkeys.Database, httpContext(request), "SELECT credential,label,created_at FROM server_account_passkeys WHERE user_id_hash=?1 ORDER BY created_at,credential", arguments)
	if queried.Error != nil {
		responseError(writer, 500, "account passkey unavailable")
		return
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	entries := make([]PasskeyEntry, 0)
	for sqlNext(rows) {
		var entry PasskeyEntry
		destinations := []any{&entry.Credential, &entry.Label, &entry.CreatedAt}
		if sqlScanRows(rows, destinations) !=
			nil {
			responseError(writer, 500, "account passkey unavailable")
			return
		}
		entries = append(entries, entry)
	}
	if sqlRowsError(rows) !=
		nil {
		responseError(writer, 500, "account passkey unavailable")
		return
	}
	responseJSON(writer, 200, ListOutput{Passkeys: entries})
}

func accountPasskeyRemove(passkeys accountPasskeyAccountPasskeys, writer ResponseWriter, request *Request) {
	accountPasskeyNoStore(writer)
	account := accountPasskeySignedInAccount(passkeys, writer, request)
	if account == "" {
		return
	}
	var input RemoveInput
	raw := httpBodyReadJSON(writer, request, 1024)
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !accountPasskeyRulesLowerHex64(input.Credential) {
		responseError(writer, 400, "invalid passkey")
		return
	}
	arguments := []any{account, input.Credential}
	removed := sqlExec(passkeys.Database, httpContext(request), "DELETE FROM server_account_passkeys WHERE user_id_hash=?1 AND credential=?2", arguments)
	if removed.Error != nil {
		responseError(writer, 500, "account passkey unavailable")
		return
	}
	affected := sqlRowsAffected(removed.Value)
	responseJSON(writer, 200, RemovedOutput{Deleted: (affected.Error == nil && affected.Value > 0)})
}
