package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type accountPasskeyAccountPasskeys struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Limiter       *transport.RateLimiter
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
	Error error
}

func accountPasskeyDecodeHex(value string) accountPasskeyHexBytes {
	var result accountPasskeyHexBytes
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

const RETRY_SECONDS = 60

var WRONG_PASSKEY = "passkey not recognized"

func accountPasskeyMinuteWindow() time.Duration {
	return time.Minute
}

func accountPasskeyNoStore(writer http.ResponseWriter) {
	writer.Header().Set("Cache-Control", "private, no-store")
}

func accountPasskeyProofDigest(proof string) string {
	decoded := accountPasskeyDecodeHex(proof)
	if decoded.Error != nil || len(decoded.Value) != 32 {
		return ""
	}
	digest := sha256.Sum256(decoded.Value)
	return hex.EncodeToString(digest[:32:32])
}

func accountPasskeySignedInAccount(passkeys accountPasskeyAccountPasskeys, writer http.ResponseWriter, request *http.Request) string {
	signed := authn.BearerUser(passkeys.Database, request, passkeys.Configuration.TokenSecret)
	if signed.Authentication.Error != nil || signed.Authentication.Status != 0 {
		authn.Respond(writer, passkeys.Counters, signed.Authentication)
		return ""
	}
	return signed.Value
}

func accountPasskeyWrapperValid(input accountPasskeyStoreInput) bool {
	return authn.AccountPasskeyRulesPasskeyWrapperValid(input.Wrapper, input.Credential) && authn.AccountPasskeyRulesLowerHex64(input.Verifier) && authn.AccountPasskeyRulesPasskeyLabelValid(input.Label)
}

func accountPasskeyCountPasskeys(database *sql.DB, ctx context.Context, account string, except string, result *int64) error {
	arguments := [2]any{account, except}
	destinations := [1]any{result}
	return database.QueryRowContext(ctx, "SELECT COUNT(*) FROM server_account_passkeys WHERE user_id_hash=?1 AND credential<>?2", arguments[:2:2]...).Scan(destinations[:1:1]...)
}

func accountPasskeyOpen(passkeys accountPasskeyAccountPasskeys, writer http.ResponseWriter, request *http.Request) {
	accountPasskeyNoStore(writer)
	fields := []string{"account-passkey-open:", netutil.ClientAddressFromRequest(request)}
	if !transport.RequestRateAllow(passkeys.Limiter, passkeys.Counters, strings.Join(fields, ""), 20, accountPasskeyMinuteWindow()) {
		writer.Header().Set("Retry-After", "60")
		transport.WriteJSON(writer, 429, accountPasskeyLockedOutput{Error: "too many attempts", RetryAfter: 60})
		return
	}
	var input accountPasskeyOpenInput
	raw := transport.ReadJSON(writer, request, 1024)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authn.AccountPasskeyRulesLowerHex64(input.Account) || !authn.AccountPasskeyRulesLowerHex64(input.Credential) || !authn.AccountPasskeyRulesLowerHex64(input.Proof) {
		transport.WriteError(writer, 400, "invalid passkey request")
		return
	}
	digest := accountPasskeyProofDigest(input.Proof)
	verifier := ""
	wrapper := ""
	arguments := [2]any{input.Account, input.Credential}
	destinations := [2]any{&verifier, &wrapper}
	found := passkeys.Database.QueryRowContext(request.Context(), "SELECT verifier,wrapper FROM server_account_passkeys WHERE user_id_hash=?1 AND credential=?2", arguments[:2:2]...).Scan(destinations[:2:2]...)
	if found != nil && !errors.Is(found, sql.ErrNoRows) {
		transport.WriteError(writer, 500, "account passkey unavailable")
		return
	}
	if found != nil || digest == "" || !signing.EqualText(digest, verifier) {
		transport.WriteError(writer, 403, "passkey not recognized")
		return
	}
	transport.WriteJSON(writer, 200, accountPasskeyOpenOutput{AccountId: input.Account, Wrapper: wrapper})
}

func accountPasskeyPut(passkeys accountPasskeyAccountPasskeys, writer http.ResponseWriter, request *http.Request) {
	accountPasskeyNoStore(writer)
	account := accountPasskeySignedInAccount(passkeys, writer, request)
	if account == "" {
		return
	}
	var input accountPasskeyStoreInput
	raw := transport.ReadJSON(writer, request, 18824)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !accountPasskeyWrapperValid(input) {
		transport.WriteError(writer, 400, "invalid passkey copy")
		return
	}
	ctx := request.Context()
	var others int64 = 0
	counted := accountPasskeyCountPasskeys(passkeys.Database, ctx, account, input.Credential, &others)
	if counted != nil {
		transport.WriteError(writer, 500, "account passkey unavailable")
		return
	}
	if others >= 8 {
		transport.WriteError(writer, 409, "too many passkeys")
		return
	}
	now := time.Now().Unix()
	arguments := [7]any{account, input.Credential, input.Wrapper, input.Verifier, input.Label, now, 8}
	written := dbutil.Exec(passkeys.Database, ctx, `INSERT INTO server_account_passkeys(user_id_hash,credential,wrapper,verifier,label,created_at)
SELECT ?1,?2,?3,?4,?5,?6 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?1)
AND (SELECT COUNT(*) FROM server_account_passkeys WHERE user_id_hash=?1 AND credential<>?2)<?7
ON CONFLICT(user_id_hash,credential) DO UPDATE SET wrapper=excluded.wrapper,verifier=excluded.verifier,label=excluded.label
`, arguments[:7:7])
	if written.Error != nil {
		transport.WriteError(writer, 500, "account passkey unavailable")
		return
	}
	affected := dbutil.RowsAffected(written.Value)
	if affected.Error == nil && affected.Value == 0 {
		recount := accountPasskeyCountPasskeys(passkeys.Database, ctx, account, input.Credential, &others)
		if recount == nil && others >= 8 {
			transport.WriteError(writer, 409, "too many passkeys")
			return
		}
	}
	if affected.Error != nil || affected.Value == 0 {
		transport.WriteError(writer, 401, "sync account not found")
		return
	}
	transport.WriteJSON(writer, 200, StoredOutput{Stored: true})
}

func accountPasskeyList(passkeys accountPasskeyAccountPasskeys, writer http.ResponseWriter, request *http.Request) {
	accountPasskeyNoStore(writer)
	account := accountPasskeySignedInAccount(passkeys, writer, request)
	if account == "" {
		return
	}
	arguments := []any{account}
	queried := dbutil.Query(passkeys.Database, request.Context(), "SELECT credential,label,created_at FROM server_account_passkeys WHERE user_id_hash=?1 ORDER BY created_at,credential", arguments)
	if queried.Error != nil {
		transport.WriteError(writer, 500, "account passkey unavailable")
		return
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	entries := make([]PasskeyEntry, 0)
	for rows.Next() {
		var entry PasskeyEntry
		destinations := []any{&entry.Credential, &entry.Label, &entry.CreatedAt}
		if rows.Scan(destinations...) != nil {
			transport.WriteError(writer, 500, "account passkey unavailable")
			return
		}
		entries = append(entries, entry)
	}
	if rows.Err() != nil {
		transport.WriteError(writer, 500, "account passkey unavailable")
		return
	}
	transport.WriteJSON(writer, 200, ListOutput{Passkeys: entries})
}

func accountPasskeyRemove(passkeys accountPasskeyAccountPasskeys, writer http.ResponseWriter, request *http.Request) {
	accountPasskeyNoStore(writer)
	account := accountPasskeySignedInAccount(passkeys, writer, request)
	if account == "" {
		return
	}
	var input RemoveInput
	raw := transport.ReadJSON(writer, request, 1024)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authn.AccountPasskeyRulesLowerHex64(input.Credential) {
		transport.WriteError(writer, 400, "invalid passkey")
		return
	}
	arguments := []any{account, input.Credential}
	removed := dbutil.Exec(passkeys.Database, request.Context(), "DELETE FROM server_account_passkeys WHERE user_id_hash=?1 AND credential=?2", arguments)
	if removed.Error != nil {
		transport.WriteError(writer, 500, "account passkey unavailable")
		return
	}
	affected := dbutil.RowsAffected(removed.Value)
	transport.WriteJSON(writer, 200, RemovedOutput{Deleted: (affected.Error == nil && affected.Value > 0)})
}
