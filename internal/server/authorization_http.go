package server

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/settings"
	"mesh/internal/telegram"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Authorizations struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Verify        authn.VerifySignature
	Replay        error
	NodeID        string
	Limiter       *transport.RateLimiter
}

type RequestedScope struct {
	Collection string `json:"collection"`
	Read       bool   `json:"read"`
	Write      bool   `json:"write"`
}

type AuthorizationRequest struct {
	AppID    string           `json:"app_id"`
	Telegram bool             `json:"telegram"`
	Scopes   []RequestedScope `json:"scopes"`
}

type Rendezvous struct {
	RequestID     string           `json:"request_id"`
	GrantID       string           `json:"grant_id"`
	AccountID     string           `json:"account_id"`
	AppID         string           `json:"app_id"`
	NodeID        string           `json:"node_id"`
	Audience      string           `json:"audience"`
	ExpiresAt     int64            `json:"expires_at"`
	BotID         int64            `json:"bot_id"`
	TelegramID    int64            `json:"telegram_id"`
	ClientID      string           `json:"client_id"`
	SigningKey    string           `json:"signing_key"`
	EncryptionKey string           `json:"encryption_key"`
	Challenge     string           `json:"challenge"`
	Status        string           `json:"status"`
	Scopes        []RequestedScope `json:"scopes"`
}

type RendezvousChallenge struct {
	RequestID string `json:"request_id"`
	GrantID   string `json:"grant_id"`
	AppID     string `json:"app_id"`
	NodeID    string `json:"node_id"`
	Audience  string `json:"audience"`
	ExpiresAt int64  `json:"expires_at"`
	Challenge string `json:"challenge"`
	Status    string `json:"status"`
}

type RendezvousID struct {
	RequestID string `json:"request_id"`
	AppID     string `json:"app_id"`
}

type RendezvousClaim struct {
	EntryID       string `json:"entry_id,omitempty"`
	RequestID     string `json:"request_id"`
	ClientID      string `json:"client_id"`
	SigningKey    string `json:"signing_key"`
	EncryptionKey string `json:"encryption_key"`
	InitData      string `json:"init_data"`
	Proof         string `json:"proof"`
}

type ClaimIdentity struct {
	RequestID  string `json:"request_id"`
	BotID      int64  `json:"bot_id"`
	TelegramID int64  `json:"telegram_id"`
	InitDigest string `json:"init_digest"`
	NodeID     string `json:"node_id"`
	Audience   string `json:"audience"`
}

type GrantIDRequest struct {
	GrantID string `json:"grant_id"`
	AppID   string `json:"app_id"`
}

type SessionAnswer struct {
	Credential     SessionCredential `json:"credential"`
	Grant          Grant             `json:"grant"`
	OwnerPublicKey string            `json:"owner_public_key"`
}

func authorizationHTTPFailure(service Authorizations, writer http.ResponseWriter, status int, message string) {
	transport.WriteError(writer, status, message)
}

func authorizationHTTPGuard(service Authorizations, writer http.ResponseWriter, request *http.Request) bool {
	fields := []string{"authorization:", netutil.ClientAddressFromRequest(request)}
	if !transport.RequestRateAllow(service.Limiter, service.Counters, strings.Join(fields, ""), 120, time.Minute) {
		transport.WriteError(writer, 429, "authorization rate limit exceeded")
		return false
	}
	return true
}

func authorizationHTTPOwner(service Authorizations, writer http.ResponseWriter, request *http.Request, raw []byte, appID string) string {
	account := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
	if account.Authentication.Error != nil || account.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, account.Authentication)
		return ""
	}
	header := signedTxReadHeader(request)
	if header.Authentication.Error != nil || header.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, header.Authentication)
		return ""
	}
	verified := signedTxVerify(service.Database, request.Context(), request, raw, header.Value, account.Value, appID, service.Verify, service.Replay)
	if verified.Error != nil || verified.Status != 0 {
		authn.Respond(writer, service.Counters, verified)
		return ""
	}
	return account.Value
}

func authorizationHTTPReadRendezvous(transaction *sql.Tx, ctx context.Context, requestID string) Rendezvous {
	var result Rendezvous
	scopes := ""
	arguments := [1]any{requestID}
	destinations := [14]any{&result.RequestID, &result.AccountID, &result.AppID, &result.NodeID, &result.Audience, &result.ExpiresAt, &result.BotID, &result.TelegramID, &result.ClientID, &result.SigningKey, &result.EncryptionKey, &result.Challenge, &result.Status, &scopes}
	row := transaction.QueryRowContext(ctx, "SELECT request_id,account_id,app_id,node_id,audience,expires_at,bot_id,telegram_id,client_id,signing_key,encryption_key,claim_nonce,status,scopes_json FROM server_authorization_requests WHERE request_id=?1", arguments[:1:1]...)
	if row.Scan(destinations[:14:14]...) != nil || (json.Unmarshal([]byte(scopes), &result.Scopes) != nil) {
		result.Status = "unavailable"
	}
	if result.Status == "approved" {
		destinations := [1]any{&result.GrantID}
		row = transaction.QueryRowContext(ctx, "SELECT grant_id FROM server_authorization_grants WHERE request_id=?1", arguments[:1:1]...)
		if row.Scan(destinations[:1:1]...) != nil {
			result.Status = "unavailable"
		}
	}
	return result
}

func authorizationHTTPClaimMessageWithDomain(domain string, pending Rendezvous, claim RendezvousClaim, initDigest string) string {
	fields := []string{domain, pending.RequestID, pending.AppID, pending.NodeID, pending.Audience, pending.Challenge, strconv.FormatInt(int64(pending.ExpiresAt), 10), claim.ClientID, claim.SigningKey, claim.EncryptionKey, initDigest, ""}
	return strings.Join(fields, "\n")
}

func authorizationHTTPClaimMessage(pending Rendezvous, claim RendezvousClaim, initDigest string) string {
	return authorizationHTTPClaimMessageWithDomain("mesh-rendezvous-claim-v1", pending, claim, initDigest)
}

func authorizationHTTPCreateRequest(service Authorizations, writer http.ResponseWriter, request *http.Request) {
	if !authorizationHTTPGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 8192)
	var input AuthorizationRequest
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !wire.ValidNamespace(input.AppID) || len(input.Scopes) < 1 || len(input.Scopes) > 16 {
		authorizationHTTPFailure(service, writer, 400, "invalid authorization request")
		return
	}
	account := authorizationHTTPOwner(service, writer, request, raw.Value, input.AppID)
	if account == "" {
		return
	}
	var check SyncRequest
	check.AppID = input.AppID
	check.ProtocolVersion = 6
	if syncValidationValidate(service.Database, request.Context(), check) != nil {
		authorizationHTTPFailure(service, writer, 403, "app unavailable")
		return
	}
	previous := ""
	for _, scope := range input.Scopes {
		if !wire.ValidEncryptedHierarchyCollection(scope.Collection) || len(scope.Collection) > 64 || strings.HasPrefix(scope.Collection, "account.") || !authorizationSafeCollection(input.AppID, scope.Collection) || strings.Compare(scope.Collection, previous) <= 0 || (!scope.Read && !scope.Write) {
			authorizationHTTPFailure(service, writer, 400, "invalid authorization scopes")
			return
		}
		previous = scope.Collection
	}
	var result Rendezvous
	result.RequestID = telegram.Nonce()
	result.AccountID = account
	result.AppID = input.AppID
	result.NodeID = service.NodeID
	result.Audience = service.Configuration.BaseURL
	result.ExpiresAt = time.Now().Unix() + 600
	result.Challenge = telegram.Nonce()
	result.Status = "pending"
	result.Scopes = input.Scopes
	if len(result.RequestID) != 32 || len(result.Challenge) != 32 || len(service.NodeID) != 64 {
		authorizationHTTPFailure(service, writer, 503, "authorization unavailable")
		return
	}
	if input.Telegram {
		result.BotID = telegramInitBotID(service.Configuration.LumiBotToken)
		arguments := [1]any{account}
		destinations := [1]any{&result.TelegramID}
		row := service.Database.QueryRowContext(request.Context(), "SELECT telegram_id FROM server_lumi_telegram WHERE account_id=?1", arguments[:1:1]...)
		if result.BotID == 0 || (row.Scan(destinations[:1:1]...) != nil) || result.TelegramID <= 0 {
			authorizationHTTPFailure(service, writer, 409, "connect this Telegram chat before requesting Mini App access")
			return
		}
	}
	encoded := wire.MarshalJSON(input.Scopes)
	if encoded.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "authorization unavailable")
		return
	}
	arguments := []any{result.RequestID, account, input.AppID, service.NodeID, result.Audience, result.ExpiresAt, result.BotID, result.TelegramID, result.Challenge, string(encoded.Value)}
	written := dbutil.Exec(service.Database, request.Context(), "INSERT INTO server_authorization_requests(request_id,account_id,app_id,node_id,audience,expires_at,bot_id,telegram_id,claim_nonce,scopes_json) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10)", arguments)
	if written.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "authorization unavailable")
		return
	}
	transport.WriteJSON(writer, 200, result)
}

func authorizationHTTPRendezvousStatus(service Authorizations, writer http.ResponseWriter, request *http.Request, cancel bool) {
	if !authorizationHTTPGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 1024)
	var input RendezvousID
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authorizationHexID(input.RequestID, 32) {
		authorizationHTTPFailure(service, writer, 400, "invalid rendezvous")
		return
	}
	account := ""
	if cancel {
		account = authorizationHTTPOwner(service, writer, request, raw.Value, input.AppID)
		if account == "" {
			return
		}
	} else if request.Header.Get("Authorization") != "" {
		owner := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
		if owner.Authentication.Error != nil || owner.Authentication.Status != 0 {
			authn.Respond(writer, service.Counters, owner.Authentication)
			return
		}
		account = owner.Value
	}
	opened := dbutil.Begin(service.Database, request.Context(), nil)
	if opened.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "rendezvous unavailable")
		return
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	if cancel {
		arguments := []any{input.RequestID, account, input.AppID}
		written := dbutil.ExecTx(opened.Value, request.Context(), "UPDATE server_authorization_requests SET status='cancelled' WHERE request_id=?1 AND account_id=?2 AND app_id=?3 AND status IN ('pending','claimed')", arguments)
		if written.Error != nil {
			authorizationHTTPFailure(service, writer, 503, "rendezvous unavailable")
			return
		}
		changed := dbutil.RowsAffected(written.Value)
		if changed.Error != nil || changed.Value != 1 {
			authorizationHTTPFailure(service, writer, 409, "rendezvous cannot be cancelled")
			return
		}
	}
	result := authorizationHTTPReadRendezvous(opened.Value, request.Context(), input.RequestID)
	if result.NodeID != service.NodeID || result.Audience != service.Configuration.BaseURL || result.Status == "unavailable" || !cancel && result.ExpiresAt <= time.Now().Unix() {
		authorizationHTTPFailure(service, writer, 410, "rendezvous unavailable or expired")
		return
	}
	if account != "" && account != result.AccountID {
		authorizationHTTPFailure(service, writer, 404, "owned rendezvous not found")
		return
	}
	if opened.Value.Commit() != nil {
		authorizationHTTPFailure(service, writer, 503, "rendezvous unavailable")
		return
	}
	if account != "" {
		transport.WriteJSON(writer, 200, result)
	} else {
		public := RendezvousChallenge{RequestID: result.RequestID, GrantID: result.GrantID, AppID: result.AppID, NodeID: result.NodeID, Audience: result.Audience, ExpiresAt: result.ExpiresAt, Challenge: result.Challenge, Status: result.Status}
		transport.WriteJSON(writer, 200, public)
	}
}

func authorizationHTTPClaim(service Authorizations, writer http.ResponseWriter, request *http.Request) {
	if !authorizationHTTPGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 24576)
	var input RendezvousClaim
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authorizationHexID(input.RequestID, 32) || !authorizationHexID(input.ClientID, 64) || !authorizationClientKey(input.SigningKey,
		time.Now().Unix()) || !authorizationHexID(input.EncryptionKey, 2368) || input.SigningKey == input.EncryptionKey || input.EntryID != "" && (!authorizationHexID(input.EntryID, 32) || input.InitData != "") {
		authorizationHTTPFailure(service, writer, 400, "invalid delegate claim")
		return
	}
	ctx := request.Context()
	now := time.Now().Unix()
	opened := dbutil.Begin(service.Database, ctx, nil)
	if opened.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "rendezvous unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	arguments := [5]any{input.RequestID, input.ClientID, input.SigningKey, input.EncryptionKey, now}
	locked := dbutil.ExecTx(transaction, ctx, "UPDATE server_authorization_requests SET request_id=request_id WHERE request_id=?1", arguments[:1:1])
	if locked.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "rendezvous unavailable")
		return
	}
	pending := authorizationHTTPReadRendezvous(transaction, ctx, input.RequestID)
	if pending.Status != "pending" || pending.ExpiresAt <= now || pending.NodeID != service.NodeID || pending.Audience != service.Configuration.BaseURL {
		authorizationHTTPFailure(service, writer, 409, "rendezvous expired, cancelled or already claimed")
		return
	}
	digest := ""
	if pending.BotID > 0 {
		if input.EntryID != "" {
			entryArgument := [1]any{input.EntryID}
			entryDestination := [1]any{&digest}
			row := transaction.QueryRowContext(ctx, "SELECT init_digest FROM server_telegram_account_entries WHERE entry_id=?1", entryArgument[:1:1]...)
			if row.Scan(entryDestination[:1:1]...) != nil || !authorizationHexID(digest, 64) || !telegramAccountEntryClaimTx(transaction, ctx, input.EntryID, pending.AccountID, pending.BotID, pending.TelegramID, input.ClientID, input.SigningKey, input.EncryptionKey, pending.NodeID, pending.Audience, now) {
				authorizationHTTPFailure(service, writer, 409, "verified Telegram entry does not match this request")
				return
			}
		} else {
			verified := telegramInitValidate(input.InitData, service.Configuration.LumiBotToken, now)
			if !verified.Valid || verified.BotID != pending.BotID || verified.UserID != pending.TelegramID {
				authorizationHTTPFailure(service, writer, 401, "verified Telegram sender required")
				return
			}
			digest = verified.Digest
		}
		var matches int64 = 0
		destinations := [1]any{&matches}
		binding := []any{pending.AccountID, pending.TelegramID}
		row := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM server_lumi_telegram WHERE account_id=?1 AND telegram_id=?2", binding...)
		if row.Scan(destinations[:1:1]...) != nil || matches != 1 {
			authorizationHTTPFailure(service, writer, 409, "Telegram connection changed")
			return
		}
	} else if input.InitData != "" || input.EntryID != "" {
		authorizationHTTPFailure(service, writer, 400, "unexpected Telegram claim")
		return
	}
	if !sessionVerifyKeyProof(input.SigningKey,
		authorizationHTTPClaimMessage(pending, input, digest),
		input.Proof) && (now > 1828655999 || !sessionVerifyKeyProof(input.SigningKey,
		authorizationHTTPClaimMessageWithDomain("daochi-rendezvous-claim-v1", pending, input, digest),
		input.Proof)) {
		authorizationHTTPFailure(service, writer, 401, "delegate claim proof rejected")
		return
	}
	if digest != "" && input.EntryID == "" {
		cutoff := []any{now}
		pruned := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_telegram_init_claims WHERE expires_at<?1", cutoff)
		if pruned.Error != nil {
			authorizationHTTPFailure(service, writer, 503, "claim unavailable")
			return
		}
		pruned = dbutil.ExecTx(transaction, ctx, "DELETE FROM server_telegram_init_replays WHERE expires_at<?1", cutoff[:1:1])
		globalReplay := []any{digest, now + 300}
		globalClaim := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_telegram_init_replays(digest,expires_at) VALUES(?1,?2) ON CONFLICT(digest) DO NOTHING", globalReplay)
		if pruned.Error != nil || globalClaim.Error != nil {
			authorizationHTTPFailure(service, writer, 503, "claim unavailable")
			return
		}
		globalChanged := dbutil.RowsAffected(globalClaim.Value)
		if globalChanged.Error != nil || globalChanged.Value != 1 {
			authorizationHTTPFailure(service, writer, 409, "Telegram initData already claimed")
			return
		}
		replay := []any{digest, input.RequestID, now + 300}
		claimed := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_telegram_init_claims(digest,request_id,expires_at) VALUES(?1,?2,?3) ON CONFLICT(digest) DO NOTHING", replay)
		if claimed.Error != nil {
			authorizationHTTPFailure(service, writer, 503, "claim unavailable")
			return
		}
		changed := dbutil.RowsAffected(claimed.Value)
		if changed.Error != nil || changed.Value != 1 {
			authorizationHTTPFailure(service, writer, 409, "Telegram initData already claimed")
			return
		}
	}
	written := dbutil.ExecTx(transaction, ctx, "UPDATE server_authorization_requests SET status='claimed',client_id=?2,signing_key=?3,encryption_key=?4 WHERE request_id=?1 AND status='pending' AND expires_at>?5", arguments[:5:5])
	if written.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "claim unavailable")
		return
	}
	changed := dbutil.RowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 || (transaction.Commit() != nil) {
		authorizationHTTPFailure(service, writer, 409, "claim unavailable")
		return
	}
	result := ClaimIdentity{RequestID: pending.RequestID, BotID: pending.BotID, TelegramID: pending.TelegramID, InitDigest: digest, NodeID: pending.NodeID, Audience: pending.Audience}
	transport.WriteJSON(writer, 200, result)
}

func authorizationHTTPApprove(service Authorizations, writer http.ResponseWriter, request *http.Request) {
	if !authorizationHTTPGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 262144)
	var grant Grant
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &grant) != nil) {
		authorizationHTTPFailure(service, writer, 400, "invalid authorization grant")
		return
	}
	owner := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
	if owner.Authentication.Error != nil || owner.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, owner.Authentication)
		return
	}
	verified := authorizationVerifyGrant(service.Database, request.Context(), grant, owner.Value, service.NodeID, service.Configuration.BaseURL, service.Verify)
	if verified.Error != nil || verified.Status != 0 {
		authn.Respond(writer, service.Counters, verified)
		return
	}
	opened := dbutil.Begin(service.Database, request.Context(), nil)
	if opened.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "approval unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	arguments := [10]any{grant.GrantID, grant.AccountID, grant.RequestID, grant.AppID, grant.NodeID, grant.Audience, grant.NotBefore, grant.ExpiresAt, grant.Nonce, string(raw.Value)}
	claim := []any{grant.RequestID, time.Now().Unix()}
	written := dbutil.ExecTx(transaction, request.Context(), "UPDATE server_authorization_requests SET status='approved' WHERE request_id=?1 AND status='claimed' AND expires_at>?2", claim)
	if written.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "approval unavailable")
		return
	}
	changed := dbutil.RowsAffected(written.Value)
	pending := authorizationHTTPReadRendezvous(transaction, request.Context(), grant.RequestID)
	if changed.Error != nil || changed.Value != 1 || pending.AccountID != grant.AccountID || pending.AppID != grant.AppID || pending.NodeID != grant.NodeID || pending.Audience != grant.Audience || pending.ClientID != grant.ClientID || pending.SigningKey != grant.SigningKey || pending.EncryptionKey != grant.EncryptionKey || pending.BotID != grant.BotID || pending.TelegramID != grant.TelegramID || int64(len(pending.Scopes)) != int64(len(grant.Scopes)) {
		authorizationHTTPFailure(service, writer, 409, "approval does not match verified delegate request")
		return
	}
	for index := int64(0); index < int64(len(grant.Scopes)); index++ {
		expected := pending.Scopes[index]
		approved := grant.Scopes[index]
		if expected.Collection != approved.Collection || expected.Read != approved.Read || expected.Write != approved.Write {
			authorizationHTTPFailure(service, writer, 403, "approval scope mismatch")
			return
		}
	}
	written = dbutil.ExecTx(transaction, request.Context(), "INSERT INTO server_authorization_grants(grant_id,account_id,request_id,app_id,node_id,audience,not_before,expires_at,nonce,grant_json) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10)", arguments[:10:10])
	if written.Error != nil {
		authorizationHTTPFailure(service, writer, 409, "authorization grant already issued")
		return
	}
	registration := []any{grant.AccountID, grant.ClientID}
	written = dbutil.ExecTx(transaction, request.Context(), "INSERT INTO server_clients(user_id_hash,client_id,protocol_version) VALUES(?1,?2,6) ON CONFLICT(user_id_hash,client_id) DO UPDATE SET protocol_version=6", registration)
	if written.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "delegate client registration unavailable")
		return
	}
	active := authorizationActiveGrant(transaction, request.Context(), grant.GrantID, service.NodeID, service.Configuration.BaseURL, time.Now().Unix())
	if active.Authentication.Error != nil || active.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, active.Authentication)
		return
	}
	if transaction.Commit() != nil {
		authorizationHTTPFailure(service, writer, 503, "approval unavailable")
		return
	}
	transport.WriteJSON(writer, 200, true)
}

func authorizationHTTPRevoke(service Authorizations, writer http.ResponseWriter, request *http.Request) {
	if !authorizationHTTPGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 1024)
	var input GrantIDRequest
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authorizationHexID(input.GrantID, 32) {
		authorizationHTTPFailure(service, writer, 400, "invalid grant revocation")
		return
	}
	owner := authorizationHTTPOwner(service, writer, request, raw.Value, input.AppID)
	if owner == "" {
		return
	}
	arguments := []any{input.GrantID, owner, input.AppID, time.Now().Unix()}
	written := dbutil.Exec(service.Database, request.Context(), "UPDATE server_authorization_grants SET revoked_at=CASE WHEN revoked_at=0 THEN ?4 ELSE revoked_at END WHERE grant_id=?1 AND account_id=?2 AND app_id=?3", arguments)
	if written.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "revocation unavailable")
		return
	}
	changed := dbutil.RowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 {
		authorizationHTTPFailure(service, writer, 404, "authorization grant not found")
		return
	}
	transport.WriteJSON(writer, 200, true)
}

func authorizationHTTPChallenge(service Authorizations, writer http.ResponseWriter, request *http.Request) {
	if !authorizationHTTPGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 1024)
	var input GrantIDRequest
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authorizationHexID(input.GrantID, 32) {
		authorizationHTTPFailure(service, writer, 400, "invalid session challenge request")
		return
	}
	now := time.Now().Unix()
	opened := dbutil.Begin(service.Database, request.Context(), nil)
	if opened.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	lock := []any{input.GrantID}
	locked := dbutil.ExecTx(transaction, request.Context(), "UPDATE server_authorization_grants SET grant_id=grant_id WHERE grant_id=?1", lock)
	if locked.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	grant := authorizationActiveGrant(transaction, request.Context(), input.GrantID, service.NodeID, service.Configuration.BaseURL, now)
	if grant.Authentication.Error != nil || grant.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, grant.Authentication)
		return
	}
	var result SessionChallenge
	result.GrantID = input.GrantID
	result.Challenge = telegram.Nonce()
	result.NodeID = service.NodeID
	result.Audience = service.Configuration.BaseURL
	result.ExpiresAt = now + 90
	if len(result.Challenge) != 32 {
		authorizationHTTPFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	arguments := [3]any{result.Challenge, result.GrantID, result.ExpiresAt}
	cutoff := []any{now}
	pruned := dbutil.ExecTx(transaction, request.Context(), "DELETE FROM server_authorization_challenges WHERE expires_at<?1", cutoff)
	if pruned.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	written := dbutil.ExecTx(transaction, request.Context(), "INSERT INTO server_authorization_challenges(challenge,grant_id,expires_at) VALUES(?1,?2,?3)", arguments[:3:3])
	if written.Error != nil || (transaction.Commit() != nil) {
		authorizationHTTPFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	transport.WriteJSON(writer, 200, result)
}

func authorizationHTTPIssueSession(service Authorizations, writer http.ResponseWriter, request *http.Request) {
	if !authorizationHTTPGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 6144)
	var input SessionRequest
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authorizationHexID(input.GrantID, 32) || !authorizationHexID(input.Challenge, 32) {
		authorizationHTTPFailure(service, writer, 400, "invalid session request")
		return
	}
	now := time.Now().Unix()
	ctx := request.Context()
	opened := dbutil.Begin(service.Database, ctx, nil)
	if opened.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "session unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	arguments := []any{input.Challenge, input.GrantID, now}
	claimed := dbutil.ExecTx(transaction, ctx, "UPDATE server_authorization_challenges SET consumed_at=?3 WHERE challenge=?1 AND grant_id=?2 AND consumed_at=0 AND expires_at>?3", arguments)
	if claimed.Error != nil {
		authorizationHTTPFailure(service, writer, 503, "session unavailable")
		return
	}
	changed := dbutil.RowsAffected(claimed.Value)
	if changed.Error != nil || changed.Value != 1 {
		authorizationHTTPFailure(service, writer, 409, "session challenge expired or reused")
		return
	}
	grant := authorizationActiveGrant(transaction, ctx, input.GrantID, service.NodeID, service.Configuration.BaseURL, now)
	if grant.Authentication.Error != nil || grant.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, grant.Authentication)
		return
	}
	challenge := SessionChallenge{GrantID: input.GrantID, Challenge: input.Challenge, NodeID: service.NodeID, Audience: service.Configuration.BaseURL}
	destinations := [1]any{&challenge.ExpiresAt}
	row := transaction.QueryRowContext(ctx, "SELECT expires_at FROM server_authorization_challenges WHERE challenge=?1 AND grant_id=?2", arguments[:2:2]...)
	if row.Scan(destinations[:1:1]...) != nil || !sessionVerifyKeyProof(grant.Value.SigningKey, sessionChallengeMessage(challenge), input.Signature) && (now > 1828655999 || !sessionVerifyKeyProof(grant.Value.SigningKey, sessionChallengeMessageWithDomain("daochi-session-v1", challenge), input.Signature)) {
		authorizationHTTPFailure(service, writer, 401, "session key proof rejected")
		return
	}
	var result SessionAnswer
	result.Grant = grant.Value
	var ownerKey []byte
	ownerArguments := [1]any{grant.Value.AccountID}
	ownerDestinations := [1]any{&ownerKey}
	row = transaction.QueryRowContext(ctx, "SELECT public_key FROM server_users WHERE user_id_hash=?1", ownerArguments[:1:1]...)
	if row.Scan(ownerDestinations[:1:1]...) != nil {
		authorizationHTTPFailure(service, writer, 503, "session unavailable")
		return
	}
	result.OwnerPublicKey = hex.EncodeToString(ownerKey)
	destination := &result.Credential
	var credential SessionCredential
	credential.SessionID = telegram.Nonce()
	credential.GrantID = input.GrantID
	credential.Challenge = telegram.Nonce()
	credential.ExpiresAt = now + 300
	(*destination) = credential
	if result.Credential.ExpiresAt > grant.Value.ExpiresAt {
		result.Credential.ExpiresAt = grant.Value.ExpiresAt
	}
	if len(result.Credential.SessionID) != 32 || len(result.Credential.Challenge) != 32 {
		authorizationHTTPFailure(service, writer, 503, "session unavailable")
		return
	}
	values := []any{result.Credential.SessionID, input.GrantID, result.Credential.Challenge, result.Credential.ExpiresAt}
	written := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_authorization_sessions(session_id,grant_id,challenge,expires_at) VALUES(?1,?2,?3,?4)", values)
	if written.Error != nil || (transaction.Commit() != nil) {
		authorizationHTTPFailure(service, writer, 503, "session unavailable")
		return
	}
	transport.WriteJSON(writer, 200, result)
}
