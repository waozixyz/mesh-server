package server

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type PrivateKeySignatureResult struct {
	Value []byte
	Error error
}

type SignPrivateKey func([]byte, []byte) PrivateKeySignatureResult

type AccountAccess struct {
	Database      *sql.DB
	Configuration *settings.Config
	Challenges    *authn.ChallengeStore
	Limiter       *transport.RateLimiter
	Counters      *transport.ServerMetrics
	Verify        authn.VerifySignature
	Sign          SignPrivateKey
}

type AccountStatusResponse struct {
	Status string `json:"status"`
}

func accountAccessTwoFactorBodyCode(totpCode string, recoveryCode string, twoFactorCode string) string {
	if totpCode != "" {
		return totpCode
	}
	if recoveryCode != "" {
		return recoveryCode
	}
	return twoFactorCode
}

func accountAccessAllow(access AccountAccess, prefix string, subject string, limit int, window time.Duration) bool {
	parts := []string{prefix, subject}
	return transport.RequestRateAllow(access.Limiter, access.Counters, strings.Join(parts, ""), limit, window)
}

func accountAccessUserBucket(user string, request *http.Request) string {
	subject := user
	if !wire.ValidUserID(subject) {
		subject = "invalid"
	}
	parts := []string{subject, "|", netutil.ClientAddressFromRequest(request)}
	return strings.Join(parts, "")
}

func accountAccessRequestSignature(access AccountAccess, request *http.Request, user string, publicKey string, body []byte) authn.AccountSignatureResult {
	signed := syncRequestSignatureHeader(request)
	return authn.AccountSignatureAuthenticate(access.Database, access.Challenges, access.Verify, request.Context(), user, publicKey, signed.Value, signed.Context, request.Method, request.URL.Path, body)
}

func accountAccessWriteStatus(writer http.ResponseWriter, status string) {
	value := AccountStatusResponse{Status: status}
	transport.WriteJSON(writer, 200, value)
}

func accountAccessChallenge(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	user := strings.ToLower(wire.TrimSpace(request.URL.Query().Get("user_id")))
	if !wire.ValidUserID(user) {
		transport.WriteError(writer, 400, "invalid user_id")
		return
	}
	window := time.Minute
	if !accountAccessAllow(access, "challenge:ip:", netutil.ClientAddressFromRequest(request), 60, window) || !accountAccessAllow(access, "challenge:user:", accountAccessUserBucket(user, request), 20, window) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	issued := authn.ChallengeIssue(access.Challenges, user)
	if errors.Is(issued.Error, authn.ErrChallengesBusy) {
		transport.WriteError(writer, 503, "challenges are busy")
		return
	}
	if issued.Error != nil {
		slog.Error("issue challenge", "error", issued.Error)
		transport.WriteError(writer, 500, "challenge failed")
		return
	}
	var value protocol.ChallengeResponse
	value.UserIDHash = user
	value.Nonce = hex.EncodeToString(issued.Nonce)
	value.ExpiresIn = int64(floatToInt(access.Configuration.ChallengeTTL.Seconds(),
		64, true))
	transport.WriteJSON(writer, 200, value)
}

// AccountDeletedResponse answers every request that would start a deleted
// account again while it is on hold.
type AccountDeletedResponse struct {
	Message   string `json:"error"`
	HeldUntil int64  `json:"held_until"`
}

// accountAccessRespondHeld answers for a deleted account on hold and reports
// whether err was one.
func accountAccessRespondHeld(writer http.ResponseWriter, err error) bool {
	var held *authn.AccountHeldError
	if !errors.As(err, &held) {
		return false
	}
	transport.WriteJSON(writer, 403, AccountDeletedResponse{Message: held.Error(), HeldUntil: held.HeldUntil})
	return true
}

func accountAccessLogin(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	read := syncRequestReadLogin(writer, request, access.Configuration.MaxBodyBytes)
	if read.Error != nil {
		transport.WriteError(writer, 400, read.Error.Error())
		return
	}
	value := read.Value
	err := syncRequestApplyHeaderUser(request, &value.UserIDHash)
	if err != nil {
		transport.WriteError(writer, 400, err.Error())
		return
	}
	if !wire.ValidClientID(value.ClientID) {
		transport.WriteError(writer, 400, "invalid client_id")
		return
	}
	if value.PasswordGrant != "" && !access.Configuration.AccountPasswords {
		transport.WriteError(writer, 400, "invalid password grant")
		return
	}
	window := time.Minute
	if !accountAccessAllow(access, "login:ip:", netutil.ClientAddressFromRequest(request), 40, window) || !accountAccessAllow(access, "login:user:", accountAccessUserBucket(value.UserIDHash, request), 20, window) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	authenticated := accountAccessRequestSignature(access, request, value.UserIDHash, value.PublicKey, read.Body)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		authn.Respond(writer, access.Counters, authenticated.Authentication)
		return
	}
	ctx := request.Context()
	if !verifyTwoFactor(access.Database, ctx, access.Limiter, request, access.Configuration.TokenSecret, value.UserIDHash, accountAccessTwoFactorBodyCode(value.TotpCode, value.RecoveryCode, value.TwoFactorCode), time.Now().Unix(), writer) {
		return
	}
	if value.PasswordGrant != "" {
		err = accountPasswordUseGrant(access, request, value.PasswordGrant, value.UserIDHash, value.ClientID)
		if err != nil {
			passwordWriteFailure(writer, err, "use password grant", value.UserIDHash)
			return
		}
	}
	if value.Restore {
		restored := accountHoldRestore(access.Database, ctx, access.Configuration.DBPath, value.UserIDHash)
		if restored.Error != nil {
			slog.Error("restore held account", "user", transport.LogText(value.UserIDHash), "error", restored.Error)
			transport.WriteError(writer, 500, "restore failed")
			return
		}
	}
	err = authn.AccountStateRegister(access.Database, ctx, value.UserIDHash, authenticated.Value)
	if accountAccessRespondHeld(writer, err) {
		return
	}
	if err != nil {
		slog.Error("register sync user", "user", transport.LogText(value.UserIDHash), "error", err)
		transport.WriteError(writer, 500, "login failed")
		return
	}
	result, issued := accountAccessIssueSession(access, writer, ctx, value.UserIDHash, value.ClientID)
	if !issued {
		return
	}
	transport.WriteJSON(writer, 200, result)
}

// accountAccessIssueSession records the installation's login and issues its
// bearer session. On failure it has already written the error reply.
func accountAccessIssueSession(access AccountAccess, writer http.ResponseWriter, ctx context.Context, user string, clientID string) (protocol.LoginResponse, bool) {
	var result protocol.LoginResponse
	err := syncClientsRecordLogin(access.Database, ctx, user, clientID)
	if err != nil {
		slog.Error("record login client", "user", transport.LogText(user), "client", transport.LogText(clientID), "error", err)
		transport.WriteError(writer, 500, "login failed")
		return result, false
	}
	issued := authn.TokenIssueAuthToken(access.Configuration.TokenSecret,
		user,
		time.Now().Add(access.Configuration.TokenTTL).Unix())
	if issued.Error != "" {
		slog.Error("issue auth token", "user", transport.LogText(user), "error", issued.Error)
		transport.WriteError(writer, 500, "login failed")
		return result, false
	}
	err = authn.Initialize(access.Database, ctx, access.Configuration.TokenTTL)
	if err != nil {
		slog.Error("initialize auth sessions", "user", transport.LogText(user), "error", err)
		transport.WriteError(writer, 500, "login failed")
		return result, false
	}
	err = authn.RecordIssued(access.Database, ctx, access.Configuration.TokenSecret, issued.Value, clientID)
	if err != nil {
		slog.Error("record auth session", "user", transport.LogText(user), "error", err)
		transport.WriteError(writer, 500, "login failed")
		return result, false
	}
	alias := accountProfileAlias(access.Database, ctx, user)
	if alias.Error != nil {
		slog.Error("load account alias", "user", transport.LogText(user), "error", alias.Error)
		transport.WriteError(writer, 500, "alias failed")
		return result, false
	}
	icon := accountProfileIcon(access.Database, ctx, user)
	if icon.Error != nil {
		slog.Error("load profile icon", "user", transport.LogText(user), "error", icon.Error)
		transport.WriteError(writer, 500, "profile icon failed")
		return result, false
	}
	held := accountHoldHeldUntil(access.Database, ctx, user)
	if held.Error != nil {
		slog.Error("load account hold", "user", transport.LogText(user), "error", held.Error)
	}
	result.Status = "ok"
	result.HeldUntil = held.Value
	result.AuthToken = issued.Value
	result.ExpiresIn = int64(floatToInt(access.Configuration.TokenTTL.Seconds(),
		64, true))
	result.ServerTime = time.Now().Unix()
	result.AccountAlias = alias.Value
	result.ProfileIcon = icon.Value
	return result, true
}

func accountAccessLogout(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(access.Database, request, access.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, access.Counters, user.Authentication)
		return
	}
	authorization := wire.TrimSpace(request.Header.Get("Authorization"))
	err := authn.RevokeBearer(access.Database, request.Context(), user.Value, wire.TrimPrefix(authorization, "Bearer "))
	if errors.Is(err, sql.ErrNoRows) {
		transport.WriteError(writer, 401, "invalid bearer token")
		return
	}
	if err != nil {
		slog.Error("logout auth session", "user", transport.LogText(user.Value), "error", err)
		transport.WriteError(writer, 500, "logout failed")
		return
	}
	accountAccessWriteStatus(writer, "ok")
}

func accountAccessDelete(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	read := syncRequestReadDelete(writer, request, access.Configuration.MaxBodyBytes)
	if read.Error != nil {
		transport.WriteError(writer, 400, read.Error.Error())
		return
	}
	value := read.Value
	err := syncRequestApplyHeaderUser(request, &value.UserIDHash)
	if err != nil {
		transport.WriteError(writer, 400, err.Error())
		return
	}
	authenticated := accountAccessRequestSignature(access, request, value.UserIDHash, "", read.Body)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		authn.Respond(writer, access.Counters, authenticated.Authentication)
		return
	}
	if !verifyTwoFactor(access.Database, request.Context(), access.Limiter, request, access.Configuration.TokenSecret, value.UserIDHash, accountAccessTwoFactorBodyCode(value.TotpCode, value.RecoveryCode, value.TwoFactorCode), time.Now().Unix(), writer) {
		return
	}
	err = accountHoldDelete(access.Database, request.Context(), access.Configuration.DBPath, value.UserIDHash, time.Now())
	if err != nil {
		slog.Error("delete account", "user", transport.LogText(value.UserIDHash), "error", err)
		transport.WriteError(writer, 500, "delete failed")
		return
	}
	accountAccessWriteStatus(writer, "deleted")
}

func accountAccessDeleteWithKey(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	read := syncRequestReadDeleteWithKey(writer, request, access.Configuration.MaxBodyBytes)
	if read.Error != nil {
		transport.WriteError(writer, 400, read.Error.Error())
		return
	}
	value := read.Value
	window := time.Hour
	if !accountAccessAllow(access, "delete-key:ip:", netutil.ClientAddressFromRequest(request), 8, window) || !accountAccessAllow(access, "delete-key:user:", value.UserIDHash, 4, window) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	account := authn.AccountKeysPublicKey(access.Database, request.Context(), value.UserIDHash)
	if account.Error != nil {
		slog.Error("load account key", "user", transport.LogText(value.UserIDHash), "error", account.Error)
		transport.WriteError(writer, 500, "delete failed")
		return
	}
	if !account.Found {
		transport.WriteError(writer, 404, "sync account not found")
		return
	}
	exported := syncRequestParseExportedKey(value.ExportedKey)
	if exported.Error != nil {
		transport.WriteError(writer, 400, exported.Error.Error())
		return
	}
	if exported.Value.PublicID != "" && exported.Value.PublicID != value.UserIDHash {
		transport.WriteError(writer, 400, "exported key public_id does not match user_id_hash")
		return
	}
	if exported.Value.Encrypted {
		if syncRequestSignatureHeader(request).Value == "" {
			transport.WriteError(writer, 400, "missing X-Mesh-Signature")
			return
		}
		authenticated := accountAccessRequestSignature(access, request, value.UserIDHash, "", read.Body)
		if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
			authn.Respond(writer, access.Counters, authenticated.Authentication)
			return
		}
	} else {
		parts := []string{"inbe-delete-account-v1\n", value.UserIDHash, "\n"}
		message := []byte(strings.Join(parts, ""))
		signed := access.Sign(message, exported.Value.PrivateKey)
		if signed.Error != nil || !access.Verify(account.Value, message, signed.Value) {
			transport.WriteError(writer, 401, "exported key does not match sync account")
			return
		}
	}
	if !verifyTwoFactor(access.Database, request.Context(), access.Limiter, request, access.Configuration.TokenSecret, value.UserIDHash, accountAccessTwoFactorBodyCode(value.TotpCode, value.RecoveryCode, value.TwoFactorCode), time.Now().Unix(), writer) {
		return
	}
	err := accountHoldDelete(access.Database, request.Context(), access.Configuration.DBPath, value.UserIDHash, time.Now())
	if err != nil {
		slog.Error("delete account with key", "user", transport.LogText(value.UserIDHash), "error", err)
		transport.WriteError(writer, 500, "delete failed")
		return
	}
	accountAccessWriteStatus(writer, "deleted")
}

// floatToInt converts x to a w-bit integer, panicking when it does not fit.
func floatToInt(x float64, w uint, signed bool) uint64 {
	bits := w
	if signed {
		bits--
	}
	bound := float64(uint64(1)<<(bits-1)) * 2
	lower := float64(0)
	if signed {
		lower = -bound
	}
	if !(x >= lower && x < bound) {
		panic("float conversion out of range")
	}
	if signed {
		return uint64(int64(x))
	}
	return uint64(x)
}
