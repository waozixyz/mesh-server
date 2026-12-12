package main

import (
	"encoding/hex"
	"strconv"
	"strings"
)

type Authorizations struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Verify        VerifySignature
	Replay        Error
	NodeID        string
	Limiter       *RateLimiter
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

func authorizationHttpFailure(service Authorizations, writer ResponseWriter, status int, message string) {
	responseError(writer, status, message)
}

func authorizationHttpGuard(service Authorizations, writer ResponseWriter, request *Request) bool {
	fields := []string{"authorization:", clientAddressFromRequest(request)}
	if !requestRateAllow(service.Limiter, service.Counters, strings.Join(fields, ""), 120, Duration(60000000000)) {
		responseError(writer, 429, "authorization rate limit exceeded")
		return false
	}
	return true
}

func authorizationHttpOwner(service Authorizations, writer ResponseWriter, request *Request, raw []byte, appID string) string {
	account := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
	if account.Authentication.Error != nil || account.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, account.Authentication)
		return ""
	}
	header := signedTxReadHeader(request)
	if header.Authentication.Error != nil || header.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, header.Authentication)
		return ""
	}
	verified := signedTxVerify(service.Database, httpContext(request), request, raw, header.Value, account.Value, appID, service.Verify, service.Replay)
	if verified.Error != nil || verified.Status != 0 {
		httpAuthRespond(writer, service.Counters, verified)
		return ""
	}
	return account.Value
}

func authorizationHttpReadRendezvous(transaction *SQLTransaction, context Context, requestID string) Rendezvous {
	var result Rendezvous
	scopes := ""
	arguments := [1]any{requestID}
	destinations := [14]any{&result.RequestID, &result.AccountID, &result.AppID, &result.NodeID, &result.Audience, &result.ExpiresAt, &result.BotID, &result.TelegramID, &result.ClientID, &result.SigningKey, &result.EncryptionKey, &result.Challenge, &result.Status, &scopes}
	row := sqlQueryRowTx(transaction, context, "SELECT request_id,account_id,app_id,node_id,audience,expires_at,bot_id,telegram_id,client_id,signing_key,encryption_key,claim_nonce,status,scopes_json FROM server_authorization_requests WHERE request_id=?1", arguments[:1:1])
	if sqlScanRow(row, destinations[:14:14]) !=
		nil || (jsonUnmarshal([]byte(scopes), &result.Scopes) !=
		nil) {
		result.Status = "unavailable"
	}
	if result.Status == "approved" {
		destinations := [1]any{&result.GrantID}
		row = sqlQueryRowTx(transaction, context, "SELECT grant_id FROM server_authorization_grants WHERE request_id=?1", arguments[:1:1])
		if sqlScanRow(row, destinations[:1:1]) !=
			nil {
			result.Status = "unavailable"
		}
	}
	return result
}

func authorizationHttpClaimMessageWithDomain(domain string, pending Rendezvous, claim RendezvousClaim, initDigest string) string {
	fields := []string{domain, pending.RequestID, pending.AppID, pending.NodeID, pending.Audience, pending.Challenge, strconv.FormatInt(int64(pending.ExpiresAt), 10), claim.ClientID, claim.SigningKey, claim.EncryptionKey, initDigest, ""}
	return strings.Join(fields, "\n")
}

func authorizationHttpClaimMessage(pending Rendezvous, claim RendezvousClaim, initDigest string) string {
	return authorizationHttpClaimMessageWithDomain("mesh-rendezvous-claim-v1", pending, claim, initDigest)
}

func authorizationHttpCreateRequest(service Authorizations, writer ResponseWriter, request *Request) {
	if !authorizationHttpGuard(service, writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 8192)
	var input AuthorizationRequest
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !identityValidNamespace(input.AppID) || len(input.Scopes) < 1 || len(input.Scopes) > 16 {
		authorizationHttpFailure(service, writer, 400, "invalid authorization request")
		return
	}
	account := authorizationHttpOwner(service, writer, request, raw.Value, input.AppID)
	if account == "" {
		return
	}
	var check SyncRequest
	check.AppID = input.AppID
	check.ProtocolVersion = 6
	if syncValidationValidate(service.Database, httpContext(request), check) !=
		nil {
		authorizationHttpFailure(service, writer, 403, "app unavailable")
		return
	}
	previous := ""
	for _, scope := range input.Scopes {
		if !identityValidEncryptedHierarchyCollection(scope.Collection) || len(scope.Collection) > 64 || strings.HasPrefix(scope.Collection, "account.") || !authorizationSafeCollection(input.AppID, scope.Collection) || strings.Compare(scope.Collection, previous) <= 0 || (!scope.Read && !scope.Write) {
			authorizationHttpFailure(service, writer, 400, "invalid authorization scopes")
			return
		}
		previous = scope.Collection
	}
	var value_18 Rendezvous
	value_18.RequestID = telegramTransportNonce()
	value_18.AccountID = account
	value_18.AppID = input.AppID
	value_18.NodeID = service.NodeID
	value_18.Audience = service.Configuration.BaseURL
	value_18.ExpiresAt = timeUnix(timeNow()) + 600
	value_18.Challenge = telegramTransportNonce()
	value_18.Status = "pending"
	value_18.Scopes = input.Scopes
	result := value_18
	if len(result.RequestID) != 32 || len(result.Challenge) != 32 || len(service.NodeID) != 64 {
		authorizationHttpFailure(service, writer, 503, "authorization unavailable")
		return
	}
	if input.Telegram {
		result.BotID = telegramInitBotID(service.Configuration.LumiBotToken)
		arguments := [1]any{account}
		destinations := [1]any{&result.TelegramID}
		row := sqlQueryRow(service.Database, httpContext(request), "SELECT telegram_id FROM server_lumi_telegram WHERE account_id=?1", arguments[:1:1])
		if result.BotID == 0 || (sqlScanRow(row, destinations[:1:1]) !=
			nil) || result.TelegramID <= 0 {
			authorizationHttpFailure(service, writer, 409, "connect this Telegram chat before requesting Mini App access")
			return
		}
	}
	encoded := jsonMarshal(input.Scopes)
	if encoded.Error != nil {
		authorizationHttpFailure(service, writer, 503, "authorization unavailable")
		return
	}
	arguments := []any{result.RequestID, account, input.AppID, service.NodeID, result.Audience, result.ExpiresAt, result.BotID, result.TelegramID, result.Challenge, string(encoded.Value)}
	written := sqlExec(service.Database, httpContext(request), "INSERT INTO server_authorization_requests(request_id,account_id,app_id,node_id,audience,expires_at,bot_id,telegram_id,claim_nonce,scopes_json) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10)", arguments)
	if written.Error != nil {
		authorizationHttpFailure(service, writer, 503, "authorization unavailable")
		return
	}
	responseJSON(writer, 200, result)
}

func authorizationHttpRendezvousStatus(service Authorizations, writer ResponseWriter, request *Request, cancel bool) {
	if !authorizationHttpGuard(service, writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 1024)
	var input RendezvousID
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !authorizationHexID(input.RequestID, 32) {
		authorizationHttpFailure(service, writer, 400, "invalid rendezvous")
		return
	}
	account := ""
	if cancel {
		account = authorizationHttpOwner(service, writer, request, raw.Value, input.AppID)
		if account == "" {
			return
		}
	} else if httpHeaderValue(httpHeaders(request), "Authorization") != "" {
		owner := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
		if owner.Authentication.Error != nil || owner.Authentication.Status != 0 {
			httpAuthRespond(writer, service.Counters, owner.Authentication)
			return
		}
		account = owner.Value
	}
	opened := sqlBegin(service.Database, httpContext(request), nil)
	if opened.Error != nil {
		authorizationHttpFailure(service, writer, 503, "rendezvous unavailable")
		return
	}
	defer ignoreCleanupError(opened.Value.Rollback)
	if cancel {
		arguments := []any{input.RequestID, account, input.AppID}
		written := sqlExecTx(opened.Value, httpContext(request), "UPDATE server_authorization_requests SET status='cancelled' WHERE request_id=?1 AND account_id=?2 AND app_id=?3 AND status IN ('pending','claimed')", arguments)
		if written.Error != nil {
			authorizationHttpFailure(service, writer, 503, "rendezvous unavailable")
			return
		}
		changed := sqlRowsAffected(written.Value)
		if changed.Error != nil || changed.Value != 1 {
			authorizationHttpFailure(service, writer, 409, "rendezvous cannot be cancelled")
			return
		}
	}
	result := authorizationHttpReadRendezvous(opened.Value, httpContext(request), input.RequestID)
	if result.NodeID != service.NodeID || result.Audience != service.Configuration.BaseURL || result.Status == "unavailable" || !cancel && result.ExpiresAt <= timeUnix(timeNow()) {
		authorizationHttpFailure(service, writer, 410, "rendezvous unavailable or expired")
		return
	}
	if account != "" && account != result.AccountID {
		authorizationHttpFailure(service, writer, 404, "owned rendezvous not found")
		return
	}
	if sqlCommit(opened.Value) !=
		nil {
		authorizationHttpFailure(service, writer, 503, "rendezvous unavailable")
		return
	}
	if account != "" {
		responseJSON(writer, 200, result)
	} else {
		public := RendezvousChallenge{RequestID: result.RequestID, GrantID: result.GrantID, AppID: result.AppID, NodeID: result.NodeID, Audience: result.Audience, ExpiresAt: result.ExpiresAt, Challenge: result.Challenge, Status: result.Status}
		responseJSON(writer, 200, public)
	}
}

func authorizationHttpClaim(service Authorizations, writer ResponseWriter, request *Request) {
	if !authorizationHttpGuard(service, writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 24576)
	var input RendezvousClaim
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !authorizationHexID(input.RequestID, 32) || !authorizationHexID(input.ClientID, 64) || !authorizationClientKey(input.SigningKey,
		timeUnix(timeNow())) || !authorizationHexID(input.EncryptionKey, 2368) || input.SigningKey == input.EncryptionKey || input.EntryID != "" && (!authorizationHexID(input.EntryID, 32) || input.InitData != "") {
		authorizationHttpFailure(service, writer, 400, "invalid delegate claim")
		return
	}
	context := httpContext(request)
	now := timeUnix(timeNow())
	opened := sqlBegin(service.Database, context, nil)
	if opened.Error != nil {
		authorizationHttpFailure(service, writer, 503, "rendezvous unavailable")
		return
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	arguments := [5]any{input.RequestID, input.ClientID, input.SigningKey, input.EncryptionKey, now}
	locked := sqlExecTx(transaction, context, "UPDATE server_authorization_requests SET request_id=request_id WHERE request_id=?1", arguments[:1:1])
	if locked.Error != nil {
		authorizationHttpFailure(service, writer, 503, "rendezvous unavailable")
		return
	}
	pending := authorizationHttpReadRendezvous(transaction, context, input.RequestID)
	if pending.Status != "pending" || pending.ExpiresAt <= now || pending.NodeID != service.NodeID || pending.Audience != service.Configuration.BaseURL {
		authorizationHttpFailure(service, writer, 409, "rendezvous expired, cancelled or already claimed")
		return
	}
	digest := ""
	if pending.BotID > 0 {
		if input.EntryID != "" {
			entryArgument := [1]any{input.EntryID}
			entryDestination := [1]any{&digest}
			row := sqlQueryRowTx(transaction, context, "SELECT init_digest FROM server_telegram_account_entries WHERE entry_id=?1", entryArgument[:1:1])
			if sqlScanRow(row, entryDestination[:1:1]) !=
				nil || !authorizationHexID(digest, 64) || !telegramAccountEntryClaimTx(transaction, context, input.EntryID, pending.AccountID, pending.BotID, pending.TelegramID, input.ClientID, input.SigningKey, input.EncryptionKey, pending.NodeID, pending.Audience, now) {
				authorizationHttpFailure(service, writer, 409, "verified Telegram entry does not match this request")
				return
			}
		} else {
			verified := telegramInitValidate(input.InitData, service.Configuration.LumiBotToken, now)
			if !verified.Valid || verified.BotID != pending.BotID || verified.UserID != pending.TelegramID {
				authorizationHttpFailure(service, writer, 401, "verified Telegram sender required")
				return
			}
			digest = verified.Digest
		}
		var matches int64 = 0
		destinations := [1]any{&matches}
		binding := []any{pending.AccountID, pending.TelegramID}
		row := sqlQueryRowTx(transaction, context, "SELECT COUNT(*) FROM server_lumi_telegram WHERE account_id=?1 AND telegram_id=?2", binding)
		if sqlScanRow(row, destinations[:1:1]) !=
			nil || matches != 1 {
			authorizationHttpFailure(service, writer, 409, "Telegram connection changed")
			return
		}
	} else if input.InitData != "" || input.EntryID != "" {
		authorizationHttpFailure(service, writer, 400, "unexpected Telegram claim")
		return
	}
	if !sessionVerifyKeyProof(input.SigningKey,
		authorizationHttpClaimMessage(pending, input, digest),
		input.Proof) && (now > 1828655999 || !sessionVerifyKeyProof(input.SigningKey,
		authorizationHttpClaimMessageWithDomain("daochi-rendezvous-claim-v1", pending, input, digest),
		input.Proof)) {
		authorizationHttpFailure(service, writer, 401, "delegate claim proof rejected")
		return
	}
	if digest != "" && input.EntryID == "" {
		cutoff := []any{now}
		pruned := sqlExecTx(transaction, context, "DELETE FROM server_telegram_init_claims WHERE expires_at<?1", cutoff)
		if pruned.Error != nil {
			authorizationHttpFailure(service, writer, 503, "claim unavailable")
			return
		}
		pruned = sqlExecTx(transaction, context, "DELETE FROM server_telegram_init_replays WHERE expires_at<?1", cutoff[:1:1])
		globalReplay := []any{digest, now + 300}
		globalClaim := sqlExecTx(transaction, context, "INSERT INTO server_telegram_init_replays(digest,expires_at) VALUES(?1,?2) ON CONFLICT(digest) DO NOTHING", globalReplay)
		if pruned.Error != nil || globalClaim.Error != nil {
			authorizationHttpFailure(service, writer, 503, "claim unavailable")
			return
		}
		globalChanged := sqlRowsAffected(globalClaim.Value)
		if globalChanged.Error != nil || globalChanged.Value != 1 {
			authorizationHttpFailure(service, writer, 409, "Telegram initData already claimed")
			return
		}
		replay := []any{digest, input.RequestID, now + 300}
		claimed := sqlExecTx(transaction, context, "INSERT INTO server_telegram_init_claims(digest,request_id,expires_at) VALUES(?1,?2,?3) ON CONFLICT(digest) DO NOTHING", replay)
		if claimed.Error != nil {
			authorizationHttpFailure(service, writer, 503, "claim unavailable")
			return
		}
		changed := sqlRowsAffected(claimed.Value)
		if changed.Error != nil || changed.Value != 1 {
			authorizationHttpFailure(service, writer, 409, "Telegram initData already claimed")
			return
		}
	}
	written := sqlExecTx(transaction, context, "UPDATE server_authorization_requests SET status='claimed',client_id=?2,signing_key=?3,encryption_key=?4 WHERE request_id=?1 AND status='pending' AND expires_at>?5", arguments[:5:5])
	if written.Error != nil {
		authorizationHttpFailure(service, writer, 503, "claim unavailable")
		return
	}
	changed := sqlRowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 || (sqlCommit(transaction) !=
		nil) {
		authorizationHttpFailure(service, writer, 409, "claim unavailable")
		return
	}
	result := ClaimIdentity{RequestID: pending.RequestID, BotID: pending.BotID, TelegramID: pending.TelegramID, InitDigest: digest, NodeID: pending.NodeID, Audience: pending.Audience}
	responseJSON(writer, 200, result)
}

func authorizationHttpApprove(service Authorizations, writer ResponseWriter, request *Request) {
	if !authorizationHttpGuard(service, writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 262144)
	var grant Grant
	if raw.Error != nil || (strictJsonDecode(raw.Value, &grant) !=
		nil) {
		authorizationHttpFailure(service, writer, 400, "invalid authorization grant")
		return
	}
	owner := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
	if owner.Authentication.Error != nil || owner.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, owner.Authentication)
		return
	}
	verified := authorizationVerifyGrant(service.Database, httpContext(request), grant, owner.Value, service.NodeID, service.Configuration.BaseURL, service.Verify)
	if verified.Error != nil || verified.Status != 0 {
		httpAuthRespond(writer, service.Counters, verified)
		return
	}
	opened := sqlBegin(service.Database, httpContext(request), nil)
	if opened.Error != nil {
		authorizationHttpFailure(service, writer, 503, "approval unavailable")
		return
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	arguments := [10]any{grant.GrantID, grant.AccountID, grant.RequestID, grant.AppID, grant.NodeID, grant.Audience, grant.NotBefore, grant.ExpiresAt, grant.Nonce, string(raw.Value)}
	claim := []any{grant.RequestID, timeUnix(timeNow())}
	written := sqlExecTx(transaction, httpContext(request), "UPDATE server_authorization_requests SET status='approved' WHERE request_id=?1 AND status='claimed' AND expires_at>?2", claim)
	if written.Error != nil {
		authorizationHttpFailure(service, writer, 503, "approval unavailable")
		return
	}
	changed := sqlRowsAffected(written.Value)
	pending := authorizationHttpReadRendezvous(transaction, httpContext(request), grant.RequestID)
	if changed.Error != nil || changed.Value != 1 || pending.AccountID != grant.AccountID || pending.AppID != grant.AppID || pending.NodeID != grant.NodeID || pending.Audience != grant.Audience || pending.ClientID != grant.ClientID || pending.SigningKey != grant.SigningKey || pending.EncryptionKey != grant.EncryptionKey || pending.BotID != grant.BotID || pending.TelegramID != grant.TelegramID || int64(len(pending.Scopes)) != int64(len(grant.Scopes)) {
		authorizationHttpFailure(service, writer, 409, "approval does not match verified delegate request")
		return
	}
	for index := int64(0); index < int64(len(grant.Scopes)); index++ {
		expected := pending.Scopes[index]
		approved := grant.Scopes[index]
		if expected.Collection != approved.Collection || expected.Read != approved.Read || expected.Write != approved.Write {
			authorizationHttpFailure(service, writer, 403, "approval scope mismatch")
			return
		}
	}
	written = sqlExecTx(transaction, httpContext(request), "INSERT INTO server_authorization_grants(grant_id,account_id,request_id,app_id,node_id,audience,not_before,expires_at,nonce,grant_json) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10)", arguments[:10:10])
	if written.Error != nil {
		authorizationHttpFailure(service, writer, 409, "authorization grant already issued")
		return
	}
	registration := []any{grant.AccountID, grant.ClientID}
	written = sqlExecTx(transaction, httpContext(request), "INSERT INTO server_clients(user_id_hash,client_id,protocol_version) VALUES(?1,?2,6) ON CONFLICT(user_id_hash,client_id) DO UPDATE SET protocol_version=6", registration)
	if written.Error != nil {
		authorizationHttpFailure(service, writer, 503, "delegate client registration unavailable")
		return
	}
	active := authorizationActiveGrant(transaction, httpContext(request), grant.GrantID, service.NodeID, service.Configuration.BaseURL, timeUnix(timeNow()))
	if active.Authentication.Error != nil || active.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, active.Authentication)
		return
	}
	if sqlCommit(transaction) !=
		nil {
		authorizationHttpFailure(service, writer, 503, "approval unavailable")
		return
	}
	responseJSON(writer, 200, true)
}

func authorizationHttpRevoke(service Authorizations, writer ResponseWriter, request *Request) {
	if !authorizationHttpGuard(service, writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 1024)
	var input GrantIDRequest
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !authorizationHexID(input.GrantID, 32) {
		authorizationHttpFailure(service, writer, 400, "invalid grant revocation")
		return
	}
	owner := authorizationHttpOwner(service, writer, request, raw.Value, input.AppID)
	if owner == "" {
		return
	}
	arguments := []any{input.GrantID, owner, input.AppID, timeUnix(timeNow())}
	written := sqlExec(service.Database, httpContext(request), "UPDATE server_authorization_grants SET revoked_at=CASE WHEN revoked_at=0 THEN ?4 ELSE revoked_at END WHERE grant_id=?1 AND account_id=?2 AND app_id=?3", arguments)
	if written.Error != nil {
		authorizationHttpFailure(service, writer, 503, "revocation unavailable")
		return
	}
	changed := sqlRowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 {
		authorizationHttpFailure(service, writer, 404, "authorization grant not found")
		return
	}
	responseJSON(writer, 200, true)
}

func authorizationHttpChallenge(service Authorizations, writer ResponseWriter, request *Request) {
	if !authorizationHttpGuard(service, writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 1024)
	var input GrantIDRequest
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !authorizationHexID(input.GrantID, 32) {
		authorizationHttpFailure(service, writer, 400, "invalid session challenge request")
		return
	}
	now := timeUnix(timeNow())
	opened := sqlBegin(service.Database, httpContext(request), nil)
	if opened.Error != nil {
		authorizationHttpFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	lock := []any{input.GrantID}
	locked := sqlExecTx(transaction, httpContext(request), "UPDATE server_authorization_grants SET grant_id=grant_id WHERE grant_id=?1", lock)
	if locked.Error != nil {
		authorizationHttpFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	grant := authorizationActiveGrant(transaction, httpContext(request), input.GrantID, service.NodeID, service.Configuration.BaseURL, now)
	if grant.Authentication.Error != nil || grant.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, grant.Authentication)
		return
	}
	var value_11 SessionChallenge
	value_11.GrantID = input.GrantID
	value_11.Challenge = telegramTransportNonce()
	value_11.NodeID = service.NodeID
	value_11.Audience = service.Configuration.BaseURL
	value_11.ExpiresAt = now + 90
	result := value_11
	if len(result.Challenge) != 32 {
		authorizationHttpFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	arguments := [3]any{result.Challenge, result.GrantID, result.ExpiresAt}
	cutoff := []any{now}
	pruned := sqlExecTx(transaction, httpContext(request), "DELETE FROM server_authorization_challenges WHERE expires_at<?1", cutoff)
	if pruned.Error != nil {
		authorizationHttpFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	written := sqlExecTx(transaction, httpContext(request), "INSERT INTO server_authorization_challenges(challenge,grant_id,expires_at) VALUES(?1,?2,?3)", arguments[:3:3])
	if written.Error != nil || (sqlCommit(transaction) !=
		nil) {
		authorizationHttpFailure(service, writer, 503, "session challenge unavailable")
		return
	}
	responseJSON(writer, 200, result)
}

func authorizationHttpIssueSession(service Authorizations, writer ResponseWriter, request *Request) {
	if !authorizationHttpGuard(service, writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 6144)
	var input SessionRequest
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !authorizationHexID(input.GrantID, 32) || !authorizationHexID(input.Challenge, 32) {
		authorizationHttpFailure(service, writer, 400, "invalid session request")
		return
	}
	now := timeUnix(timeNow())
	context := httpContext(request)
	opened := sqlBegin(service.Database, context, nil)
	if opened.Error != nil {
		authorizationHttpFailure(service, writer, 503, "session unavailable")
		return
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	arguments := []any{input.Challenge, input.GrantID, now}
	claimed := sqlExecTx(transaction, context, "UPDATE server_authorization_challenges SET consumed_at=?3 WHERE challenge=?1 AND grant_id=?2 AND consumed_at=0 AND expires_at>?3", arguments)
	if claimed.Error != nil {
		authorizationHttpFailure(service, writer, 503, "session unavailable")
		return
	}
	changed := sqlRowsAffected(claimed.Value)
	if changed.Error != nil || changed.Value != 1 {
		authorizationHttpFailure(service, writer, 409, "session challenge expired or reused")
		return
	}
	grant := authorizationActiveGrant(transaction, context, input.GrantID, service.NodeID, service.Configuration.BaseURL, now)
	if grant.Authentication.Error != nil || grant.Authentication.Status != 0 {
		httpAuthRespond(writer, service.Counters, grant.Authentication)
		return
	}
	challenge := SessionChallenge{GrantID: input.GrantID, Challenge: input.Challenge, NodeID: service.NodeID, Audience: service.Configuration.BaseURL}
	destinations := [1]any{&challenge.ExpiresAt}
	row := sqlQueryRowTx(transaction, context, "SELECT expires_at FROM server_authorization_challenges WHERE challenge=?1 AND grant_id=?2", arguments[:2:2])
	if sqlScanRow(row, destinations[:1:1]) !=
		nil || !sessionVerifyKeyProof(grant.Value.SigningKey, sessionChallengeMessage(challenge), input.Signature) && (now > 1828655999 || !sessionVerifyKeyProof(grant.Value.SigningKey, sessionChallengeMessageWithDomain("daochi-session-v1", challenge), input.Signature)) {
		authorizationHttpFailure(service, writer, 401, "session key proof rejected")
		return
	}
	var result SessionAnswer
	result.Grant = grant.Value
	var ownerKey []byte
	ownerArguments := [1]any{grant.Value.AccountID}
	ownerDestinations := [1]any{&ownerKey}
	row = sqlQueryRowTx(transaction, context, "SELECT public_key FROM server_users WHERE user_id_hash=?1", ownerArguments[:1:1])
	if sqlScanRow(row, ownerDestinations[:1:1]) !=
		nil {
		authorizationHttpFailure(service, writer, 503, "session unavailable")
		return
	}
	result.OwnerPublicKey = hex.EncodeToString(ownerKey)
	value_28 := &result.Credential
	var value_29 SessionCredential
	value_29.SessionID = telegramTransportNonce()
	value_29.GrantID = input.GrantID
	value_29.Challenge = telegramTransportNonce()
	value_29.ExpiresAt = now + 300
	(*value_28) = value_29
	if result.Credential.ExpiresAt > grant.Value.ExpiresAt {
		result.Credential.ExpiresAt = grant.Value.ExpiresAt
	}
	if len(result.Credential.SessionID) != 32 || len(result.Credential.Challenge) != 32 {
		authorizationHttpFailure(service, writer, 503, "session unavailable")
		return
	}
	values := []any{result.Credential.SessionID, input.GrantID, result.Credential.Challenge, result.Credential.ExpiresAt}
	written := sqlExecTx(transaction, context, "INSERT INTO server_authorization_sessions(session_id,grant_id,challenge,expires_at) VALUES(?1,?2,?3,?4)", values)
	if written.Error != nil || (sqlCommit(transaction) !=
		nil) {
		authorizationHttpFailure(service, writer, 503, "session unavailable")
		return
	}
	responseJSON(writer, 200, result)
}
