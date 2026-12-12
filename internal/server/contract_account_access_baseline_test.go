package server

// Original account access and signature orchestration at 10e14c2.
import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

func (s *Server) baselineAccessHandleChallenge(w http.ResponseWriter, r *http.Request) {
	userID := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("user_id")))
	if !wire.ValidUserID(userID) {
		transport.WriteError(w, http.StatusBadRequest, "invalid user_id")
		return
	}
	if !s.baselineAccessAllowRequest(r, "challenge:ip:"+netutil.ClientAddressFromRequest(r), 60, time.Minute) ||
		!s.baselineAccessAllowRequest(r, "challenge:user:"+baselineUserBucket(userID, r), 20, time.Minute) {
		transport.WriteError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	issued := authn.ChallengeIssue(s.Challenges, userID)
	nonce, err := issued.Nonce, issued.Error
	if err != nil {
		slog.Error("issue challenge", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "challenge failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, protocol.ChallengeResponse{
		UserIDHash: userID,
		Nonce:      hex.EncodeToString(nonce),
		ExpiresIn:  int64(s.Cfg.ChallengeTTL.Seconds()),
	})
}

func (s *Server) baselineAccessHandleLogin(w http.ResponseWriter, r *http.Request) {
	read := syncRequestReadLogin(w, r, s.Cfg.MaxBodyBytes)
	body, req, err := read.Body, read.Value, read.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := syncRequestApplyHeaderUser(r, &req.UserIDHash); err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !wire.ValidClientID(req.ClientID) {
		transport.WriteError(w, http.StatusBadRequest, "invalid client_id")
		return
	}
	if !s.baselineAccessAllowRequest(r, "login:ip:"+netutil.ClientAddressFromRequest(r), 40, time.Minute) ||
		!s.baselineAccessAllowRequest(r, "login:user:"+baselineUserBucket(req.UserIDHash, r), 20, time.Minute) {
		transport.WriteError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	signed := syncRequestSignatureHeader(r)
	signature, ctx := signed.Value, signed.Context
	publicKey, err := s.baselineAccessAuthenticateSignature(r.Context(), req.UserIDHash, req.PublicKey, signature, ctx, r.Method, r.URL.Path, body)
	if err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	if err := s.Store.RegisterUser(r.Context(), req.UserIDHash, publicKey); err != nil {
		slog.Error("register sync user", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "login failed")
		return
	}
	if err := s.Store.RecordClientLogin(r.Context(), req.UserIDHash, req.ClientID); err != nil {
		slog.Error("record login client", "user", transport.LogText(req.UserIDHash), "client", transport.LogText(req.ClientID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "login failed")
		return
	}
	token := authn.TokenIssueAuthToken(s.Cfg.TokenSecret, req.UserIDHash, time.Now().Add(s.Cfg.TokenTTL).Unix())
	if token.Error != "" {
		slog.Error("issue auth token", "user", transport.LogText(req.UserIDHash), "error", token.Error)
		transport.WriteError(w, http.StatusInternalServerError, "login failed")
		return
	}
	if err := authn.Initialize(s.Store.Database, r.Context(), s.Cfg.TokenTTL); err != nil {
		slog.Error("initialize auth sessions", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "login failed")
		return
	}
	if err := authn.RecordIssued(s.Store.Database, r.Context(), s.Cfg.TokenSecret, token.Value, req.ClientID); err != nil {
		slog.Error("record auth session", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "login failed")
		return
	}
	accountAlias, err := s.Store.AccountAlias(r.Context(), req.UserIDHash)
	if err != nil {
		slog.Error("load account alias", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "alias failed")
		return
	}
	profileIcon, err := s.Store.AccountProfileIcon(r.Context(), req.UserIDHash)
	if err != nil {
		slog.Error("load profile icon", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "profile icon failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, protocol.LoginResponse{
		Status:       "ok",
		AuthToken:    token.Value,
		ExpiresIn:    int64(s.Cfg.TokenTTL.Seconds()),
		ServerTime:   time.Now().Unix(),
		AccountAlias: accountAlias,
		ProfileIcon:  profileIcon,
	})
}

func (s *Server) baselineAccessHandleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	read := syncRequestReadDelete(w, r, s.Cfg.MaxBodyBytes)
	body, req, err := read.Body, read.Value, read.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := syncRequestApplyHeaderUser(r, &req.UserIDHash); err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	signed := syncRequestSignatureHeader(r)
	signature, ctx := signed.Value, signed.Context
	_, err = s.baselineAccessAuthenticateSignature(r.Context(), req.UserIDHash, "", signature, ctx, r.Method, r.URL.Path, body)
	if err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	if err := s.Store.DeleteAccount(r.Context(), req.UserIDHash); err != nil {
		slog.Error("delete account", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "delete failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) baselineAccessHandleDeleteAccountWithKey(w http.ResponseWriter, r *http.Request, sign func([]byte, []byte) ([]byte, error)) {
	read := syncRequestReadDeleteWithKey(w, r, s.Cfg.MaxBodyBytes)
	req, err := read.Value, read.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.baselineAccessAllowRequest(r, "delete-key:ip:"+netutil.ClientAddressFromRequest(r), 8, time.Hour) ||
		!s.baselineAccessAllowRequest(r, "delete-key:user:"+req.UserIDHash, 4, time.Hour) {
		transport.WriteError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	account := authn.AccountKeysPublicKey(s.Store.Database, r.Context(), req.UserIDHash)
	publicKey, found, err := account.Value, account.Found, account.Error
	if err != nil {
		slog.Error("load account key", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "delete failed")
		return
	}
	if !found {
		transport.WriteError(w, http.StatusNotFound, "sync account not found")
		return
	}
	parsed := syncRequestParseExportedKey(req.ExportedKey)
	exportedKey, err := parsed.Value, parsed.Error
	if err != nil {
		transport.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if exportedKey.PublicID != "" && exportedKey.PublicID != req.UserIDHash {
		transport.WriteError(w, http.StatusBadRequest, "exported key public_id does not match user_id_hash")
		return
	}
	message := []byte("inbe-delete-account-v1\n" + req.UserIDHash + "\n")
	signature, err := sign(message, exportedKey.PrivateKey)
	if err != nil || !s.Verifier.Verify(publicKey, []byte(message), signature) {
		transport.WriteError(w, http.StatusUnauthorized, "exported key does not match sync account")
		return
	}
	if err := s.Store.DeleteAccount(r.Context(), req.UserIDHash); err != nil {
		slog.Error("delete account with key", "user", transport.LogText(req.UserIDHash), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "delete failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) baselineAccessAuthenticateSignature(ctx context.Context, userID, publicKeyText, signatureText, signatureContext, method, path string, signedPayload []byte) ([]byte, error) {
	userID = strings.ToLower(strings.TrimSpace(userID))
	if !wire.ValidUserID(userID) {
		return nil, authError{status: http.StatusBadRequest, message: "invalid user_id_hash"}
	}
	pending := authn.ChallengeOutstanding(s.Challenges, userID)
	if len(pending) == 0 {
		return nil, authError{status: http.StatusBadRequest, message: "missing or expired challenge"}
	}
	account := authn.AccountKeysPublicKey(s.Store.Database, ctx, userID)
	publicKey, found, err := account.Value, account.Found, account.Error
	if err != nil {
		return nil, err
	}
	if !found {
		if publicKeyText == "" {
			return nil, authError{status: http.StatusBadRequest, message: "public_key required for first sync"}
		}
		publicKeyField := wire.DecodeBinaryField(publicKeyText)
		publicKey = []byte(publicKeyField.Value)
		if publicKeyField.Error != "" {
			return nil, authError{status: http.StatusBadRequest, message: "invalid public_key"}
		}
		if len(publicKey) != wire.MLDSA44PublicKeySize {
			return nil, authError{status: http.StatusBadRequest, message: "wrong public_key size"}
		}
		if err := protocol.EncryptedRecordValidateAccountKey(userID, publicKey); err != nil {
			return nil, authError{status: http.StatusBadRequest, message: "public_key does not match user_id_hash"}
		}
	} else if publicKeyText != "" {
		suppliedField := wire.DecodeBinaryField(publicKeyText)
		supplied := []byte(suppliedField.Value)
		if suppliedField.Error != "" || subtle.ConstantTimeCompare(supplied, publicKey) != 1 {
			return nil, authError{status: http.StatusBadRequest, message: "public_key does not match registered user"}
		}
	}
	signatureField := wire.DecodeBinaryField(signatureText)
	signature := []byte(signatureField.Value)
	if signatureField.Error != "" {
		return nil, authError{status: http.StatusBadRequest, message: "invalid signature"}
	}
	if len(signature) != wire.MLDSA44SignatureSize {
		return nil, authError{status: http.StatusBadRequest, message: "wrong signature size"}
	}
	for _, candidate := range pending {
		message := signing.CanonicalMessageWithContext(signatureContext, candidate.Nonce, method, path, signedPayload)
		if !s.Verifier.Verify(publicKey, []byte(message), signature) {
			continue
		}
		if !authn.ChallengeTake(s.Challenges, candidate.Key) {
			return nil, authError{status: http.StatusBadRequest, message: "missing or expired challenge"}
		}
		return publicKey, nil
	}
	return nil, authError{status: http.StatusUnauthorized, message: "signature rejected"}
}

func (s *Server) baselineAccessAllowRequest(r *http.Request, key string, limit int, window time.Duration) bool {
	if s.Limiter == nil {
		return true
	}
	allowed := transport.RateLimitAllow(s.Limiter, key, limit, window)
	if !allowed {
		s.Metrics.RateLimitedRequests.Add(1)
	}
	return allowed
}

// Since the 2026-10-13 security fix the per-account challenge and login
// buckets also carry the client address, so strangers cannot exhaust them.
func baselineUserBucket(user string, r *http.Request) string {
	if !wire.ValidUserID(user) {
		user = "invalid"
	}
	return user + "|" + netutil.ClientAddressFromRequest(r)
}
