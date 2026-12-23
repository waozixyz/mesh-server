package server

// Password credential (account-password-v1). Clients derive a proof from the
// password with Argon2id and a per-credential salt; the node stores only the
// SHA-256 of that proof. A matching proof yields a short single-use grant that
// a signed login consumes, so a password alone never opens data or starts
// sync. Passwords never reach the node, and proofs and grants are never logged.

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
	"mesh/internal/catalog"
	"mesh/internal/date"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

const passwordBodyBytes = 4096
const passwordCapability = "account-password-v1"

type passwordSaltInput struct {
	Name string `json:"name"`
}

type passwordSaltOutput struct {
	Salt string `json:"salt"`
}

type passwordVerifyInput struct {
	Name     string `json:"name"`
	Proof    string `json:"proof"`
	ClientID string `json:"client_id"`
	Origin   string `json:"origin"`
}

type passwordVerifyOutput struct {
	AccountID string `json:"account_id"`
	Alias     string `json:"alias"`
	Grant     string `json:"grant"`
	ExpiresAt int64  `json:"expires_at"`
}

type passwordEnrollInput struct {
	UserIDHash    string `json:"user_id_hash"`
	PublicKey     string `json:"public_key"`
	ClientID      string `json:"client_id"`
	OperationID   string `json:"operation_id"`
	Username      string `json:"username"`
	Salt          string `json:"salt"`
	Proof         string `json:"proof"`
	TwoFactorCode string `json:"two_factor_code"`
}

type passwordEnrollOutput struct {
	protocol.LoginResponse
	AccountID string `json:"account_id"`
}

type passwordChangeInput struct {
	UserIDHash    string `json:"user_id_hash"`
	ClientID      string `json:"client_id"`
	OperationID   string `json:"operation_id"`
	Proof         string `json:"proof"`
	Salt          string `json:"salt"`
	NewProof      string `json:"new_proof"`
	TwoFactorCode string `json:"two_factor_code"`
}

type passwordStatusOutput struct {
	Enrolled  bool  `json:"enrolled"`
	UpdatedAt int64 `json:"updated_at"`
}

type passwordSubject struct {
	Account string
	Key     string
	Error   error
}

// passwordFailure is an expected refusal: an HTTP status and its error text.
type passwordFailure struct {
	Status  int
	Message string
}

func (failure *passwordFailure) Error() string {
	return failure.Message
}

func passwordRefuse(status int, message string) error {
	return &passwordFailure{Status: status, Message: message}
}

func (server *Server) handleAccountPasswordSalt(writer http.ResponseWriter, request *http.Request) {
	accountPasswordSalt(server.access(), writer, request)
}

func (server *Server) handleAccountPasswordVerify(writer http.ResponseWriter, request *http.Request) {
	accountPasswordVerify(server.access(), writer, request)
}

func (server *Server) handleAccountPasswordEnroll(writer http.ResponseWriter, request *http.Request) {
	accountPasswordEnroll(server.access(), writer, request)
}

func (server *Server) handleAccountPasswordChange(writer http.ResponseWriter, request *http.Request) {
	accountPasswordChange(server.access(), writer, request)
}

func (server *Server) handleAccountPasswordStatus(writer http.ResponseWriter, request *http.Request) {
	accountPasswordStatus(server.access(), writer, request)
}

func passwordNoStore(writer http.ResponseWriter) {
	writer.Header().Set("Cache-Control", "private, no-store")
}

func passwordLowerHex(value string, length int) bool {
	return accountBackupLowerHex(value, int64(length))
}

// passwordCanonicalName lowercases an account ID or normalizes an alias the
// way aliases are stored; it returns "" for anything that names neither.
func passwordCanonicalName(name string) string {
	normalized := protocol.AccountAliasNormalizeAccountAlias(name)
	if wire.ValidUserID(normalized) {
		return normalized
	}
	if accountLookupValidAliasReference(normalized) {
		return normalized
	}
	return ""
}

// passwordResolve finds the account behind a canonical name. Its key, used
// for decoy salts and failure windows, is the account ID when the name
// resolves and the name itself otherwise, so an account's ID and its alias
// answer alike while unknown names stay distinct.
func passwordResolve(database *sql.DB, ctx context.Context, canonical string) passwordSubject {
	var result passwordSubject
	resolved := accountLookupResolve(database, ctx, canonical)
	if resolved.Error != nil {
		result.Error = resolved.Error
		return result
	}
	if resolved.Found {
		result.Account = resolved.Value
		result.Key = resolved.Value
		return result
	}
	result.Key = canonical
	return result
}

func passwordDecoySalt(secret []byte, key string) string {
	digest := signing.HMACSHA256(secret, "mesh-password-salt\n"+key)
	if digest.Error != "" || len(digest.Value) < 16 {
		return ""
	}
	return hex.EncodeToString([]byte(digest.Value)[:16])
}

func passwordAllow(access AccountAccess, prefix string, subject string, limit int) bool {
	return accountAccessAllow(access, prefix, subject, limit, time.Minute)
}

func passwordReadInput(writer http.ResponseWriter, request *http.Request, target any) error {
	read := transport.ReadJSON(writer, request, passwordBodyBytes)
	if read.Error != nil {
		return read.Error
	}
	return wire.DecodeStrictJSON(read.Value, target)
}

func accountPasswordSalt(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	passwordNoStore(writer)
	if !passwordAllow(access, "password-salt:ip:", netutil.ClientAddressFromRequest(request), 60) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	var input passwordSaltInput
	if passwordReadInput(writer, request, &input) != nil {
		transport.WriteError(writer, 400, "invalid name")
		return
	}
	canonical := passwordCanonicalName(input.Name)
	if canonical == "" {
		transport.WriteError(writer, 400, "invalid name")
		return
	}
	ctx := request.Context()
	subject := passwordResolve(access.Database, ctx, canonical)
	if subject.Error != nil {
		slog.Error("resolve password name", "error", subject.Error)
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	if subject.Account != "" {
		credential := passwordReadCredential(access.Database, ctx, subject.Account)
		if credential.Error != nil {
			slog.Error("read password salt", "user", transport.LogText(subject.Account), "error", credential.Error)
			transport.WriteError(writer, 500, "password unavailable")
			return
		}
		if credential.Found {
			transport.WriteJSON(writer, 200, passwordSaltOutput{Salt: credential.Salt})
			return
		}
	}
	salt := passwordDecoySalt(access.Configuration.TokenSecret, subject.Key)
	if salt == "" {
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	transport.WriteJSON(writer, 200, passwordSaltOutput{Salt: salt})
}

func accountPasswordVerify(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	passwordNoStore(writer)
	if !passwordAllow(access, "password-verify:ip:", netutil.ClientAddressFromRequest(request), 20) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	var input passwordVerifyInput
	if passwordReadInput(writer, request, &input) != nil {
		transport.WriteError(writer, 400, "invalid json")
		return
	}
	canonical := passwordCanonicalName(input.Name)
	if canonical == "" {
		transport.WriteError(writer, 400, "invalid name")
		return
	}
	proof := strings.ToLower(input.Proof)
	if !passwordLowerHex(proof, 64) {
		transport.WriteError(writer, 400, "invalid proof")
		return
	}
	if !wire.ValidClientID(input.ClientID) {
		transport.WriteError(writer, 400, "invalid client_id")
		return
	}
	origin := accountPasswordNormalizeOrigin(input.Origin)
	if !accountPasswordServesOrigin(access.Configuration, request, origin) {
		transport.WriteError(writer, 400, "invalid origin")
		return
	}
	ctx := request.Context()
	subject := passwordResolve(access.Database, ctx, canonical)
	if subject.Error != nil {
		slog.Error("resolve password name", "error", subject.Error)
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	now := time.Now().Unix()
	charge := passwordChargeFailure(access.Database, ctx, subject.Key, now)
	if charge.Error != nil {
		slog.Error("count password attempt", "error", charge.Error)
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	if charge.Locked {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	if subject.Account == "" {
		transport.WriteError(writer, 401, "invalid password")
		return
	}
	credential := passwordReadCredential(access.Database, ctx, subject.Account)
	if credential.Error != nil {
		slog.Error("read password credential", "user", transport.LogText(subject.Account), "error", credential.Error)
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	if !credential.Found || !signing.EqualText(passwordDigest(proof), credential.Verifier) {
		transport.WriteError(writer, 401, "invalid password")
		return
	}
	err := passwordClearFailures(access.Database, ctx, subject.Key)
	if err != nil {
		slog.Error("clear password attempts", "user", transport.LogText(subject.Account), "error", err)
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	grant := passwordIssueGrant(access.Database, ctx, subject.Account, input.ClientID, origin, now)
	if grant.Error != nil {
		slog.Error("issue password grant", "user", transport.LogText(subject.Account), "error", grant.Error)
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	alias := accountProfileAlias(access.Database, ctx, subject.Account)
	if alias.Error != nil {
		slog.Error("load account alias", "user", transport.LogText(subject.Account), "error", alias.Error)
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	var output passwordVerifyOutput
	output.AccountID = subject.Account
	output.Alias = alias.Value
	output.Grant = grant.Token
	output.ExpiresAt = grant.ExpiresAt
	transport.WriteJSON(writer, 200, output)
}

// accountPasswordUseGrant spends a login's password grant. It runs after the
// signature and 2FA checks, so a 2FA refusal leaves the grant usable.
func accountPasswordUseGrant(access AccountAccess, request *http.Request, token string, user string, clientID string) error {
	if len(token) != 43 {
		return passwordRefuse(401, "invalid password grant")
	}
	used := passwordTakeGrant(access.Database, request.Context(), token)
	if used.Error != nil {
		return used.Error
	}
	if !used.Found {
		return passwordRefuse(401, "invalid password grant")
	}
	if used.ExpiresAt < time.Now().Unix() || used.Account != user || used.ClientID != clientID {
		return passwordRefuse(401, "invalid password grant")
	}
	if !accountPasswordServesOrigin(access.Configuration, request, used.Origin) {
		return passwordRefuse(401, "invalid password grant")
	}
	return nil
}

func passwordWriteFailure(writer http.ResponseWriter, err error, action string, user string) {
	var failure *passwordFailure
	if errors.As(err, &failure) {
		transport.WriteError(writer, failure.Status, failure.Message)
		return
	}
	if accountAccessRespondHeld(writer, err) {
		return
	}
	slog.Error(action, "user", transport.LogText(user), "error", err)
	transport.WriteError(writer, 500, "password unavailable")
}

func passwordValidateEnroll(input *passwordEnrollInput) error {
	input.OperationID = strings.ToLower(input.OperationID)
	input.Salt = strings.ToLower(input.Salt)
	input.Proof = strings.ToLower(input.Proof)
	if !wire.ValidClientID(input.ClientID) {
		return passwordRefuse(400, "invalid client_id")
	}
	if !passwordLowerHex(input.OperationID, 32) {
		return passwordRefuse(400, "invalid operation_id")
	}
	if !passwordLowerHex(input.Salt, 32) {
		return passwordRefuse(400, "invalid salt")
	}
	if !passwordLowerHex(input.Proof, 64) {
		return passwordRefuse(400, "invalid proof")
	}
	return nil
}

func passwordValidateChange(input *passwordChangeInput) error {
	input.OperationID = strings.ToLower(input.OperationID)
	input.Proof = strings.ToLower(input.Proof)
	input.Salt = strings.ToLower(input.Salt)
	input.NewProof = strings.ToLower(input.NewProof)
	if !wire.ValidClientID(input.ClientID) {
		return passwordRefuse(400, "invalid client_id")
	}
	if !passwordLowerHex(input.OperationID, 32) {
		return passwordRefuse(400, "invalid operation_id")
	}
	if !passwordLowerHex(input.Proof, 64) {
		return passwordRefuse(400, "invalid proof")
	}
	if !passwordLowerHex(input.Salt, 32) {
		return passwordRefuse(400, "invalid salt")
	}
	if !passwordLowerHex(input.NewProof, 64) {
		return passwordRefuse(400, "invalid new_proof")
	}
	return nil
}

// passwordClaimUsernameTx applies the enrollment username: empty keeps the
// current alias, an existing alias must match, and a new claim follows the
// free-claim rules. Premium names go through the separate purchase.
func passwordClaimUsernameTx(transaction *sql.Tx, ctx context.Context, premiumEnabled bool, account string, username string) error {
	if username == "" {
		return nil
	}
	requested := protocol.AccountAliasNormalizeAccountAlias(username)
	current := ""
	arguments := [1]any{account}
	destinations := [1]any{&current}
	err := transaction.QueryRowContext(ctx, "SELECT COALESCE(alias,'') FROM server_users WHERE user_id_hash=?1", arguments[:]...).Scan(destinations[:]...)
	if err != nil {
		return err
	}
	if current != "" {
		if protocol.AccountAliasNormalizeAccountAlias(current) != requested {
			return passwordRefuse(409, "username mismatch")
		}
		return nil
	}
	if !wire.ValidAccountAlias(requested) {
		return passwordRefuse(400, "invalid username")
	}
	owner := ""
	ownerArguments := [1]any{requested}
	ownerDestinations := [1]any{&owner}
	taken := transaction.QueryRowContext(ctx, "SELECT user_id_hash FROM server_users WHERE alias=?1 COLLATE NOCASE", ownerArguments[:]...).Scan(ownerDestinations[:]...)
	if taken == nil {
		return passwordRefuse(409, "username taken")
	}
	if !errors.Is(taken, sql.ErrNoRows) {
		return taken
	}
	if premiumEnabled && catalog.AliasCatalogFind(requested).Units > 0 {
		return passwordRefuse(409, "username premium")
	}
	updateArguments := []any{account, requested, date.CanonicalNow()}
	updated := dbutil.ExecTx(transaction, ctx, "UPDATE server_users SET alias=?2,last_seen_at=?3 WHERE user_id_hash=?1", updateArguments)
	if updated.Error != nil && strings.Contains(updated.Error.Error(), "UNIQUE") {
		return passwordRefuse(409, "username taken")
	}
	return updated.Error
}

// passwordStoreCredentialTx creates the credential, or accepts a retry of the
// same operation with the same verifier after a dropped response.
func passwordStoreCredentialTx(transaction *sql.Tx, ctx context.Context, account string, input passwordEnrollInput, now int64) error {
	verifier := passwordDigest(input.Proof)
	existing := passwordReadCredential(transaction, ctx, account)
	if existing.Error != nil {
		return existing.Error
	}
	if existing.Found {
		if existing.OperationID == input.OperationID && signing.EqualText(existing.Verifier, verifier) {
			return nil
		}
		return passwordRefuse(409, "password exists")
	}
	arguments := []any{account, input.Salt, verifier, input.OperationID, now}
	inserted := dbutil.ExecTx(transaction, ctx, `INSERT INTO server_account_passwords(user_id_hash,salt,verifier,version,operation_id,created_at,updated_at)
VALUES(?1,?2,?3,1,?4,?5,?5)
`, arguments)
	return inserted.Error
}

func passwordEnrollTx(access AccountAccess, ctx context.Context, input passwordEnrollInput, publicKey []byte) error {
	opened := dbutil.Begin(access.Database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	err := authn.AccountStateRegisterTx(transaction, ctx, input.UserIDHash, publicKey)
	if err != nil {
		return err
	}
	err = passwordClaimUsernameTx(transaction, ctx, access.Configuration.PremiumAliasesEnabled, input.UserIDHash, input.Username)
	if err != nil {
		return err
	}
	err = passwordStoreCredentialTx(transaction, ctx, input.UserIDHash, input, time.Now().Unix())
	if err != nil {
		return err
	}
	return transaction.Commit()
}

func passwordSignedLimits(access AccountAccess, request *http.Request, route string, user string) bool {
	address := netutil.ClientAddressFromRequest(request)
	if !passwordAllow(access, route+":ip:", address, 40) {
		return false
	}
	return passwordAllow(access, route+":user:", accountAccessUserBucket(user, request), 20)
}

func accountPasswordEnroll(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	passwordNoStore(writer)
	read := transport.ReadJSON(writer, request, passwordBodyBytes)
	var input passwordEnrollInput
	if read.Error != nil || wire.DecodeStrictJSON(read.Value, &input) != nil {
		transport.WriteError(writer, 400, "invalid json")
		return
	}
	input.UserIDHash = strings.ToLower(strings.TrimSpace(input.UserIDHash))
	err := syncRequestApplyHeaderUser(request, &input.UserIDHash)
	if err != nil {
		transport.WriteError(writer, 400, err.Error())
		return
	}
	err = passwordValidateEnroll(&input)
	if err != nil {
		passwordWriteFailure(writer, err, "validate password enrollment", input.UserIDHash)
		return
	}
	if !passwordSignedLimits(access, request, "password-enroll", input.UserIDHash) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	authenticated := accountAccessRequestSignature(access, request, input.UserIDHash, strings.TrimSpace(input.PublicKey), read.Value)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		authn.Respond(writer, access.Counters, authenticated.Authentication)
		return
	}
	ctx := request.Context()
	if !verifyTwoFactor(access.Database, ctx, access.Limiter, request, access.Configuration.TokenSecret, input.UserIDHash, input.TwoFactorCode, time.Now().Unix(), writer) {
		return
	}
	err = passwordEnrollTx(access, ctx, input, authenticated.Value)
	if err != nil {
		passwordWriteFailure(writer, err, "enroll password", input.UserIDHash)
		return
	}
	session, issued := accountAccessIssueSession(access, writer, ctx, input.UserIDHash, input.ClientID)
	if !issued {
		return
	}
	var output passwordEnrollOutput
	output.LoginResponse = session
	output.AccountID = input.UserIDHash
	transport.WriteJSON(writer, 200, output)
}

func passwordChangeTx(access AccountAccess, ctx context.Context, input passwordChangeInput, now int64) error {
	opened := dbutil.Begin(access.Database, ctx, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	err := passwordReplaceTx(transaction, ctx, input.UserIDHash, input.ClientID, input.OperationID, input.Salt, passwordDigest(input.NewProof), now)
	if err != nil {
		return err
	}
	return transaction.Commit()
}

// passwordCheckCurrent answers nil when the change may proceed, and a refusal
// for a missing credential, a lock or a wrong current proof. A retry of the
// change that already succeeded is reported through retried.
func passwordCheckCurrent(access AccountAccess, ctx context.Context, input passwordChangeInput, now int64) (bool, error) {
	credential := passwordReadCredential(access.Database, ctx, input.UserIDHash)
	if credential.Error != nil {
		return false, credential.Error
	}
	if !credential.Found {
		return false, passwordRefuse(404, "no password")
	}
	if credential.OperationID == input.OperationID && signing.EqualText(credential.Verifier, passwordDigest(input.NewProof)) {
		return true, nil
	}
	charge := passwordChargeFailure(access.Database, ctx, input.UserIDHash, now)
	if charge.Error != nil {
		return false, charge.Error
	}
	if charge.Locked {
		return false, passwordRefuse(429, "rate limit exceeded")
	}
	if !signing.EqualText(passwordDigest(input.Proof), credential.Verifier) {
		return false, passwordRefuse(401, "invalid password")
	}
	return false, passwordClearFailures(access.Database, ctx, input.UserIDHash)
}

func accountPasswordChange(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	passwordNoStore(writer)
	read := transport.ReadJSON(writer, request, passwordBodyBytes)
	var input passwordChangeInput
	if read.Error != nil || wire.DecodeStrictJSON(read.Value, &input) != nil {
		transport.WriteError(writer, 400, "invalid json")
		return
	}
	input.UserIDHash = strings.ToLower(strings.TrimSpace(input.UserIDHash))
	err := syncRequestApplyHeaderUser(request, &input.UserIDHash)
	if err != nil {
		transport.WriteError(writer, 400, err.Error())
		return
	}
	err = passwordValidateChange(&input)
	if err != nil {
		passwordWriteFailure(writer, err, "validate password change", input.UserIDHash)
		return
	}
	if !passwordSignedLimits(access, request, "password-change", input.UserIDHash) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	authenticated := accountAccessRequestSignature(access, request, input.UserIDHash, "", read.Value)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		authn.Respond(writer, access.Counters, authenticated.Authentication)
		return
	}
	ctx := request.Context()
	now := time.Now().Unix()
	if !verifyTwoFactor(access.Database, ctx, access.Limiter, request, access.Configuration.TokenSecret, input.UserIDHash, input.TwoFactorCode, now, writer) {
		return
	}
	retried, err := passwordCheckCurrent(access, ctx, input, now)
	if err != nil {
		passwordWriteFailure(writer, err, "check current password", input.UserIDHash)
		return
	}
	if !retried {
		err = authn.Initialize(access.Database, ctx, access.Configuration.TokenTTL)
		if err != nil {
			passwordWriteFailure(writer, err, "initialize auth sessions", input.UserIDHash)
			return
		}
		err = passwordChangeTx(access, ctx, input, now)
		if err != nil {
			passwordWriteFailure(writer, err, "change password", input.UserIDHash)
			return
		}
	}
	accountAccessWriteStatus(writer, "ok")
}

func accountPasswordStatus(access AccountAccess, writer http.ResponseWriter, request *http.Request) {
	passwordNoStore(writer)
	user := authn.BearerUser(access.Database, request, access.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, access.Counters, user.Authentication)
		return
	}
	credential := passwordReadCredential(access.Database, request.Context(), user.Value)
	if credential.Error != nil {
		slog.Error("read password status", "user", transport.LogText(user.Value), "error", credential.Error)
		transport.WriteError(writer, 500, "password unavailable")
		return
	}
	var output passwordStatusOutput
	output.Enrolled = credential.Found
	output.UpdatedAt = credential.UpdatedAt
	transport.WriteJSON(writer, 200, output)
}
