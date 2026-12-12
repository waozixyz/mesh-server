package main

// Original account access and signature orchestration at 10e14c2.
import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

func (s *Server) baselineAccessHandleChallenge(w http.ResponseWriter, r *http.Request) {
	userID := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("user_id")))
	if !identityValidUserID(userID) {
		responseError(w, http.StatusBadRequest, "invalid user_id")
		return
	}
	if !s.baselineAccessAllowRequest(r, "challenge:ip:"+clientAddressFromRequest(r), 60, time.Minute) ||
		!s.baselineAccessAllowRequest(r, "challenge:user:"+baselineUserBucket(userID, r), 20, time.Minute) {
		responseError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	issued := challengeIssue(s.Challenges, userID)
	nonce, err := issued.Nonce, issued.Error
	if err != nil {
		slog.Error("issue challenge", "error", err)
		responseError(w, http.StatusInternalServerError, "challenge failed")
		return
	}
	responseJSON(w, http.StatusOK, ChallengeResponse{
		UserIDHash: userID,
		Nonce:      hex.EncodeToString(nonce),
		ExpiresIn:  int64(s.Cfg.ChallengeTTL.Seconds()),
	})
}

func (s *Server) baselineAccessHandleLogin(w http.ResponseWriter, r *http.Request) {
	read := syncRequestReadLogin(w, r, s.Cfg.MaxBodyBytes)
	body, req, err := read.Body, read.Value, read.Error
	if err != nil {
		responseError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := syncRequestApplyHeaderUser(r, &req.UserIDHash); err != nil {
		responseError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !identityValidClientID(req.ClientID) {
		responseError(w, http.StatusBadRequest, "invalid client_id")
		return
	}
	if !s.baselineAccessAllowRequest(r, "login:ip:"+clientAddressFromRequest(r), 40, time.Minute) ||
		!s.baselineAccessAllowRequest(r, "login:user:"+baselineUserBucket(req.UserIDHash, r), 20, time.Minute) {
		responseError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	signed := syncRequestSignatureHeader(r)
	signature, context := signed.Value, signed.Context
	publicKey, err := s.baselineAccessAuthenticateSignature(r.Context(), req.UserIDHash, req.PublicKey, signature, context, r.Method, r.URL.Path, body)
	if err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	if err := s.Store.RegisterUser(r.Context(), req.UserIDHash, publicKey); err != nil {
		slog.Error("register sync user", "user", logSafetyLogText(req.UserIDHash), "error", err)
		responseError(w, http.StatusInternalServerError, "login failed")
		return
	}
	if err := s.Store.RecordClientLogin(r.Context(), req.UserIDHash, req.ClientID); err != nil {
		slog.Error("record login client", "user", logSafetyLogText(req.UserIDHash), "client", logSafetyLogText(req.ClientID), "error", err)
		responseError(w, http.StatusInternalServerError, "login failed")
		return
	}
	token := tokenIssueAuthToken(s.Cfg.TokenSecret, req.UserIDHash, time.Now().Add(s.Cfg.TokenTTL).Unix())
	if token.Error != "" {
		slog.Error("issue auth token", "user", logSafetyLogText(req.UserIDHash), "error", token.Error)
		responseError(w, http.StatusInternalServerError, "login failed")
		return
	}
	if err := authSessionsInitialize(s.Store.Database, r.Context(), s.Cfg.TokenTTL); err != nil {
		slog.Error("initialize auth sessions", "user", logSafetyLogText(req.UserIDHash), "error", err)
		responseError(w, http.StatusInternalServerError, "login failed")
		return
	}
	if err := authSessionsRecordIssued(s.Store.Database, r.Context(), s.Cfg.TokenSecret, token.Value, req.ClientID); err != nil {
		slog.Error("record auth session", "user", logSafetyLogText(req.UserIDHash), "error", err)
		responseError(w, http.StatusInternalServerError, "login failed")
		return
	}
	accountAlias, err := s.Store.AccountAlias(r.Context(), req.UserIDHash)
	if err != nil {
		slog.Error("load account alias", "user", logSafetyLogText(req.UserIDHash), "error", err)
		responseError(w, http.StatusInternalServerError, "alias failed")
		return
	}
	profileIcon, err := s.Store.AccountProfileIcon(r.Context(), req.UserIDHash)
	if err != nil {
		slog.Error("load profile icon", "user", logSafetyLogText(req.UserIDHash), "error", err)
		responseError(w, http.StatusInternalServerError, "profile icon failed")
		return
	}
	responseJSON(w, http.StatusOK, LoginResponse{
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
		responseError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := syncRequestApplyHeaderUser(r, &req.UserIDHash); err != nil {
		responseError(w, http.StatusBadRequest, err.Error())
		return
	}
	signed := syncRequestSignatureHeader(r)
	signature, context := signed.Value, signed.Context
	_, err = s.baselineAccessAuthenticateSignature(r.Context(), req.UserIDHash, "", signature, context, r.Method, r.URL.Path, body)
	if err != nil {
		s.baselineWriteAuthError(w, err)
		return
	}
	if err := s.Store.DeleteAccount(r.Context(), req.UserIDHash); err != nil {
		slog.Error("delete account", "user", logSafetyLogText(req.UserIDHash), "error", err)
		responseError(w, http.StatusInternalServerError, "delete failed")
		return
	}
	responseJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) baselineAccessHandleDeleteAccountWithKey(w http.ResponseWriter, r *http.Request, sign func([]byte, []byte) ([]byte, error)) {
	read := syncRequestReadDeleteWithKey(w, r, s.Cfg.MaxBodyBytes)
	req, err := read.Value, read.Error
	if err != nil {
		responseError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.baselineAccessAllowRequest(r, "delete-key:ip:"+clientAddressFromRequest(r), 8, time.Hour) ||
		!s.baselineAccessAllowRequest(r, "delete-key:user:"+req.UserIDHash, 4, time.Hour) {
		responseError(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}
	account := accountKeysPublicKey(s.Store.Database, r.Context(), req.UserIDHash)
	publicKey, found, err := account.Value, account.Found, account.Error
	if err != nil {
		slog.Error("load account key", "user", logSafetyLogText(req.UserIDHash), "error", err)
		responseError(w, http.StatusInternalServerError, "delete failed")
		return
	}
	if !found {
		responseError(w, http.StatusNotFound, "sync account not found")
		return
	}
	parsed := syncRequestParseExportedKey(req.ExportedKey)
	exportedKey, err := parsed.Value, parsed.Error
	if err != nil {
		responseError(w, http.StatusBadRequest, err.Error())
		return
	}
	if exportedKey.PublicID != "" && exportedKey.PublicID != req.UserIDHash {
		responseError(w, http.StatusBadRequest, "exported key public_id does not match user_id_hash")
		return
	}
	message := []byte("inbe-delete-account-v1\n" + req.UserIDHash + "\n")
	signature, err := sign(message, exportedKey.PrivateKey)
	if err != nil || !s.Verifier.Verify(publicKey, []byte(message), signature) {
		responseError(w, http.StatusUnauthorized, "exported key does not match sync account")
		return
	}
	if err := s.Store.DeleteAccount(r.Context(), req.UserIDHash); err != nil {
		slog.Error("delete account with key", "user", logSafetyLogText(req.UserIDHash), "error", err)
		responseError(w, http.StatusInternalServerError, "delete failed")
		return
	}
	responseJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) baselineAccessAuthenticateSignature(ctx context.Context, userID, publicKeyText, signatureText, signatureContext, method, path string, signedPayload []byte) ([]byte, error) {
	userID = strings.ToLower(strings.TrimSpace(userID))
	if !identityValidUserID(userID) {
		return nil, authError{status: http.StatusBadRequest, message: "invalid user_id_hash"}
	}
	pending := challengeOutstanding(s.Challenges, userID)
	if len(pending) == 0 {
		return nil, authError{status: http.StatusBadRequest, message: "missing or expired challenge"}
	}
	account := accountKeysPublicKey(s.Store.Database, ctx, userID)
	publicKey, found, err := account.Value, account.Found, account.Error
	if err != nil {
		return nil, err
	}
	if !found {
		if publicKeyText == "" {
			return nil, authError{status: http.StatusBadRequest, message: "public_key required for first sync"}
		}
		publicKeyField := codecDecodeBinaryField(publicKeyText)
		publicKey = []byte(publicKeyField.Value)
		if publicKeyField.Error != "" {
			return nil, authError{status: http.StatusBadRequest, message: "invalid public_key"}
		}
		if len(publicKey) != mlDSA44PublicKeySize {
			return nil, authError{status: http.StatusBadRequest, message: "wrong public_key size"}
		}
		if err := encryptedRecordValidateAccountKey(userID, publicKey); err != nil {
			return nil, authError{status: http.StatusBadRequest, message: "public_key does not match user_id_hash"}
		}
	} else if publicKeyText != "" {
		suppliedField := codecDecodeBinaryField(publicKeyText)
		supplied := []byte(suppliedField.Value)
		if suppliedField.Error != "" || subtle.ConstantTimeCompare(supplied, publicKey) != 1 {
			return nil, authError{status: http.StatusBadRequest, message: "public_key does not match registered user"}
		}
	}
	signatureField := codecDecodeBinaryField(signatureText)
	signature := []byte(signatureField.Value)
	if signatureField.Error != "" {
		return nil, authError{status: http.StatusBadRequest, message: "invalid signature"}
	}
	if len(signature) != mlDSA44SignatureSize {
		return nil, authError{status: http.StatusBadRequest, message: "wrong signature size"}
	}
	for _, candidate := range pending {
		message := signingCanonicalMessageWithContext(signatureContext, candidate.Nonce, method, path, signedPayload)
		if !s.Verifier.Verify(publicKey, []byte(message), signature) {
			continue
		}
		if !challengeTake(s.Challenges, candidate.Key) {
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
	allowed := rateLimitAllow(s.Limiter, key, limit, window)
	if !allowed {
		s.Metrics.RateLimitedRequests.Add(1)
	}
	return allowed
}

// Since the 2026-10-13 security fix the per-account challenge and login
// buckets also carry the client address, so strangers cannot exhaust them.
func baselineUserBucket(user string, r *http.Request) string {
	if !identityValidUserID(user) {
		user = "invalid"
	}
	return user + "|" + clientAddressFromRequest(r)
}
