package main

import (
	"encoding/hex"
	"log/slog"
	"strings"
)

type PrivateKeySignatureResult struct {
	Value []byte
	Error Error
}

type SignPrivateKey func([]byte, []byte) PrivateKeySignatureResult

type AccountAccess struct {
	Database      *Database
	Configuration *Config
	Challenges    *ChallengeStore
	Limiter       *RateLimiter
	Counters      *ServerMetrics
	Verify        VerifySignature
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

func accountAccessAllow(access AccountAccess, prefix string, subject string, limit int, window Duration) bool {
	parts := []string{prefix, subject}
	return requestRateAllow(access.Limiter, access.Counters, strings.Join(parts, ""), limit, window)
}

func accountAccessUserBucket(user string, request *Request) string {
	subject := user
	if !identityValidUserID(subject) {
		subject = "invalid"
	}
	parts := []string{subject, "|", clientAddressFromRequest(request)}
	return strings.Join(parts, "")
}

func accountAccessRequestSignature(access AccountAccess, request *Request, user string, publicKey string, body []byte) AccountSignatureResult {
	signed := syncRequestSignatureHeader(request)
	return accountSignatureAuthenticate(access.Database, access.Challenges, access.Verify, httpContext(request), user, publicKey, signed.Value, signed.Context, httpMethod(request), urlPath(httpRequestURL(request)), body)
}

func accountAccessWriteStatus(writer ResponseWriter, status string) {
	value := AccountStatusResponse{Status: status}
	responseJSON(writer, 200, value)
}

func accountAccessChallenge(access AccountAccess, writer ResponseWriter, request *Request) {
	user := strings.ToLower(wireTextTrimSpace(urlValue(urlQuery(httpRequestURL(request)), "user_id")))
	if !identityValidUserID(user) {
		responseError(writer, 400, "invalid user_id")
		return
	}
	window := Duration(60000000000)
	if !accountAccessAllow(access, "challenge:ip:", clientAddressFromRequest(request), 60, window) || !accountAccessAllow(access, "challenge:user:", accountAccessUserBucket(user, request), 20, window) {
		responseError(writer, 429, "rate limit exceeded")
		return
	}
	issued := challengeIssue(access.Challenges, user)
	if errorsIs(issued.Error, ErrChallengesBusy) {
		responseError(writer, 503, "challenges are busy")
		return
	}
	if issued.Error != nil {
		slog.Error("issue challenge", "error", issued.Error)
		responseError(writer, 500, "challenge failed")
		return
	}
	var value ChallengeResponse
	value.UserIDHash = user
	value.Nonce = hex.EncodeToString(issued.Nonce)
	value.ExpiresIn = int64(floatToInt(access.Configuration.ChallengeTTL.Seconds(),
		64, true))
	responseJSON(writer, 200, value)
}

func accountAccessLogin(access AccountAccess, writer ResponseWriter, request *Request) {
	read := syncRequestReadLogin(writer, request, access.Configuration.MaxBodyBytes)
	if read.Error != nil {
		responseError(writer, 400, errorsMessage(read.Error))
		return
	}
	value := read.Value
	err := syncRequestApplyHeaderUser(request, &value.UserIDHash)
	if err != nil {
		responseError(writer, 400, errorsMessage(err))
		return
	}
	if !identityValidClientID(value.ClientID) {
		responseError(writer, 400, "invalid client_id")
		return
	}
	window := Duration(60000000000)
	if !accountAccessAllow(access, "login:ip:", clientAddressFromRequest(request), 40, window) || !accountAccessAllow(access, "login:user:", accountAccessUserBucket(value.UserIDHash, request), 20, window) {
		responseError(writer, 429, "rate limit exceeded")
		return
	}
	authenticated := accountAccessRequestSignature(access, request, value.UserIDHash, value.PublicKey, read.Body)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		httpAuthRespond(writer, access.Counters, authenticated.Authentication)
		return
	}
	context := httpContext(request)
	if !verifyTwoFactor(access.Database, context, access.Limiter, request, access.Configuration.TokenSecret, value.UserIDHash, accountAccessTwoFactorBodyCode(value.TotpCode, value.RecoveryCode, value.TwoFactorCode), timeUnix(timeNow()), writer) {
		return
	}
	if value.Restore {
		restored := accountHoldRestore(access.Database, context, access.Configuration.DBPath, value.UserIDHash)
		if restored.Error != nil {
			slog.Error("restore held account", "user", logSafetyLogText(value.UserIDHash), "error", restored.Error)
			responseError(writer, 500, "restore failed")
			return
		}
	}
	err = accountStateRegister(access.Database, context, value.UserIDHash, authenticated.Value)
	if err != nil {
		slog.Error("register sync user", "user", logSafetyLogText(value.UserIDHash), "error", err)
		responseError(writer, 500, "login failed")
		return
	}
	err = syncClientsRecordLogin(access.Database, context, value.UserIDHash, value.ClientID)
	if err != nil {
		slog.Error("record login client", "user", logSafetyLogText(value.UserIDHash), "client", logSafetyLogText(value.ClientID), "error", err)
		responseError(writer, 500, "login failed")
		return
	}
	issued := tokenIssueAuthToken(access.Configuration.TokenSecret,
		value.UserIDHash,
		timeUnix(timeAdd(timeNow(),
			access.Configuration.TokenTTL)))
	if issued.Error != "" {
		slog.Error("issue auth token", "user", logSafetyLogText(value.UserIDHash), "error", issued.Error)
		responseError(writer, 500, "login failed")
		return
	}
	err = authSessionsInitialize(access.Database, context, access.Configuration.TokenTTL)
	if err != nil {
		slog.Error("initialize auth sessions", "user", logSafetyLogText(value.UserIDHash), "error", err)
		responseError(writer, 500, "login failed")
		return
	}
	err = authSessionsRecordIssued(access.Database, context, access.Configuration.TokenSecret, issued.Value, value.ClientID)
	if err != nil {
		slog.Error("record auth session", "user", logSafetyLogText(value.UserIDHash), "error", err)
		responseError(writer, 500, "login failed")
		return
	}
	alias := accountProfileAlias(access.Database, context, value.UserIDHash)
	if alias.Error != nil {
		slog.Error("load account alias", "user", logSafetyLogText(value.UserIDHash), "error", alias.Error)
		responseError(writer, 500, "alias failed")
		return
	}
	icon := accountProfileIcon(access.Database, context, value.UserIDHash)
	if icon.Error != nil {
		slog.Error("load profile icon", "user", logSafetyLogText(value.UserIDHash), "error", icon.Error)
		responseError(writer, 500, "profile icon failed")
		return
	}
	held := accountHoldHeldUntil(access.Database, context, value.UserIDHash)
	if held.Error != nil {
		slog.Error("load account hold", "user", logSafetyLogText(value.UserIDHash), "error", held.Error)
	}
	var result LoginResponse
	result.Status = "ok"
	result.HeldUntil = held.Value
	result.AuthToken = issued.Value
	result.ExpiresIn = int64(floatToInt(access.Configuration.TokenTTL.Seconds(),
		64, true))
	result.ServerTime = timeUnix(timeNow())
	result.AccountAlias = alias.Value
	result.ProfileIcon = icon.Value
	responseJSON(writer, 200, result)
}

func accountAccessLogout(access AccountAccess, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(access.Database, request, access.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, access.Counters, user.Authentication)
		return
	}
	authorization := wireTextTrimSpace(httpHeaderValue(httpHeaders(request), "Authorization"))
	err := authSessionsRevokeBearer(access.Database, httpContext(request), user.Value, wireTextTrimPrefix(authorization, "Bearer "))
	if errorsIs(err, sqlNoRows()) {
		responseError(writer, 401, "invalid bearer token")
		return
	}
	if err != nil {
		slog.Error("logout auth session", "user", logSafetyLogText(user.Value), "error", err)
		responseError(writer, 500, "logout failed")
		return
	}
	accountAccessWriteStatus(writer, "ok")
}

func accountAccessDelete(access AccountAccess, writer ResponseWriter, request *Request) {
	read := syncRequestReadDelete(writer, request, access.Configuration.MaxBodyBytes)
	if read.Error != nil {
		responseError(writer, 400, errorsMessage(read.Error))
		return
	}
	value := read.Value
	err := syncRequestApplyHeaderUser(request, &value.UserIDHash)
	if err != nil {
		responseError(writer, 400, errorsMessage(err))
		return
	}
	authenticated := accountAccessRequestSignature(access, request, value.UserIDHash, "", read.Body)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		httpAuthRespond(writer, access.Counters, authenticated.Authentication)
		return
	}
	if !verifyTwoFactor(access.Database, httpContext(request), access.Limiter, request, access.Configuration.TokenSecret, value.UserIDHash, accountAccessTwoFactorBodyCode(value.TotpCode, value.RecoveryCode, value.TwoFactorCode), timeUnix(timeNow()), writer) {
		return
	}
	err = accountHoldDelete(access.Database, httpContext(request), access.Configuration.DBPath, value.UserIDHash, timeNow())
	if err != nil {
		slog.Error("delete account", "user", logSafetyLogText(value.UserIDHash), "error", err)
		responseError(writer, 500, "delete failed")
		return
	}
	accountAccessWriteStatus(writer, "deleted")
}

func accountAccessDeleteWithKey(access AccountAccess, writer ResponseWriter, request *Request) {
	read := syncRequestReadDeleteWithKey(writer, request, access.Configuration.MaxBodyBytes)
	if read.Error != nil {
		responseError(writer, 400, errorsMessage(read.Error))
		return
	}
	value := read.Value
	window := Duration(3600000000000)
	if !accountAccessAllow(access, "delete-key:ip:", clientAddressFromRequest(request), 8, window) || !accountAccessAllow(access, "delete-key:user:", value.UserIDHash, 4, window) {
		responseError(writer, 429, "rate limit exceeded")
		return
	}
	account := accountKeysPublicKey(access.Database, httpContext(request), value.UserIDHash)
	if account.Error != nil {
		slog.Error("load account key", "user", logSafetyLogText(value.UserIDHash), "error", account.Error)
		responseError(writer, 500, "delete failed")
		return
	}
	if !account.Found {
		responseError(writer, 404, "sync account not found")
		return
	}
	exported := syncRequestParseExportedKey(value.ExportedKey)
	if exported.Error != nil {
		responseError(writer, 400, errorsMessage(exported.Error))
		return
	}
	if exported.Value.PublicID != "" && exported.Value.PublicID != value.UserIDHash {
		responseError(writer, 400, "exported key public_id does not match user_id_hash")
		return
	}
	if exported.Value.Encrypted {
		if syncRequestSignatureHeader(request).
			Value == "" {
			responseError(writer, 400, "missing X-Mesh-Signature")
			return
		}
		authenticated := accountAccessRequestSignature(access, request, value.UserIDHash, "", read.Body)
		if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
			httpAuthRespond(writer, access.Counters, authenticated.Authentication)
			return
		}
	} else {
		parts := []string{"inbe-delete-account-v1\n", value.UserIDHash, "\n"}
		message := []byte(strings.Join(parts, ""))
		signed := access.Sign(message, exported.Value.PrivateKey)
		if signed.Error != nil || !access.Verify(account.Value, message, signed.Value) {
			responseError(writer, 401, "exported key does not match sync account")
			return
		}
	}
	if !verifyTwoFactor(access.Database, httpContext(request), access.Limiter, request, access.Configuration.TokenSecret, value.UserIDHash, accountAccessTwoFactorBodyCode(value.TotpCode, value.RecoveryCode, value.TwoFactorCode), timeUnix(timeNow()), writer) {
		return
	}
	err := accountHoldDelete(access.Database, httpContext(request), access.Configuration.DBPath, value.UserIDHash, timeNow())
	if err != nil {
		slog.Error("delete account with key", "user", logSafetyLogText(value.UserIDHash), "error", err)
		responseError(writer, 500, "delete failed")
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
