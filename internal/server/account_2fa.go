package server

import (
	"context"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/chacha20poly1305"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/queries"
	"mesh/internal/transport"
)

const setupLifetime = 600

type twoFactorState struct {
	enabled           bool
	secret, pending   string
	expires, lastStep int64
}

type twoFactorAction struct {
	Code         string `json:"code"`
	TOTP         string `json:"totp_code"`
	Recovery     string `json:"recovery_code"`
	TwoFactor    string `json:"two_factor_code"`
	RevokeOthers bool   `json:"revoke_other_sessions"`
}

type twoFactorStore interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func initializeTwoFactor(db *sql.DB, ctx context.Context) error {
	_, err := db.ExecContext(ctx, queries.TwoFactorSchema)
	return err
}

func readTwoFactor(ctx context.Context, db twoFactorStore, user string) (twoFactorState, error) {
	var state twoFactorState
	err := db.QueryRowContext(ctx, queries.TwoFactorReadState, user).Scan(&state.enabled, &state.secret, &state.pending, &state.expires, &state.lastStep)
	if errors.Is(err, sql.ErrNoRows) {
		return twoFactorState{}, nil
	}
	return state, err
}

// Existing accounts store a 24-byte nonce followed by the sealed 20-byte TOTP secret.
func twoFactorCipher(secret []byte, user string) (cipher.AEAD, error) {
	if len(secret) == 0 || len(user) != 64 {
		return nil, errors.New("invalid 2fa key material")
	}
	key, err := hkdf.Key(sha256.New, secret, []byte("mesh-2fa-totp-key-v1"), user, chacha20poly1305.KeySize)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	return chacha20poly1305.NewX(key)
}

func matchTOTPStep(secret []byte, user, encrypted, code string, now, lastStep int64) (int64, error) {
	aead, err := twoFactorCipher(secret, user)
	if err != nil {
		return -1, err
	}
	data, err := hex.DecodeString(encrypted)
	if err != nil || len(data) != aead.NonceSize()+20+aead.Overhead() {
		return -1, errors.New("invalid 2fa secret")
	}
	key, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte("mesh-2fa-totp-v1\n"+user))
	if err != nil {
		return -1, err
	}
	defer clear(key)
	code = strings.NewReplacer(" ", "", "-", "").Replace(code)
	matched := int64(-1)
	for step := max(now/30-1, lastStep+1); step <= now/30+1; step++ {
		var counter [8]byte
		binary.BigEndian.PutUint64(counter[:], uint64(step))
		// RFC 6238, SHA-1, six digits, 30-second steps with one step of skew.
		mac := hmac.New(sha1.New, key)
		mac.Write(counter[:])
		digest := mac.Sum(nil)
		offset := digest[len(digest)-1] & 15
		number := (binary.BigEndian.Uint32(digest[offset:]) & 0x7fffffff) % 1000000
		if hmac.Equal([]byte(code), fmt.Appendf(nil, "%06d", number)) && matched < 0 {
			matched = step
		}
	}
	return matched, nil
}

func recoveryDigest(user, code string) string {
	digest := sha256.Sum256([]byte("mesh-2fa-recovery-v1\n" + user + "\n" + code))
	return hex.EncodeToString(digest[:])
}

func allowTwoFactor(limiter *transport.RateLimiter, r *http.Request, user string) bool {
	return transport.RateLimitAllow(limiter, "2fa:ip:"+netutil.ClientAddressFromRequest(r), 30, 15*time.Minute) && transport.RateLimitAllow(limiter, "2fa:user:"+user, 10, 15*time.Minute)
}

func twoFactorCode(r *http.Request, body string) string {
	if code := strings.TrimSpace(r.Header.Get("X-Mesh-2FA")); code != "" {
		return code
	}
	return strings.TrimSpace(body)
}

func verifyTwoFactor(db *sql.DB, ctx context.Context, limiter *transport.RateLimiter, r *http.Request, secret []byte, user, bodyCode string, now int64, w http.ResponseWriter) bool {
	state, err := readTwoFactor(ctx, db, user)
	if err != nil {
		w.Header().Set("Cache-Control", "private, no-store")
		transport.WriteError(w, 500, "2fa verification failed")
		return false
	}
	return checkTwoFactor(ctx, db, state, limiter, r, secret, user, bodyCode, now, w)
}

func checkTwoFactor(ctx context.Context, db twoFactorStore, state twoFactorState, limiter *transport.RateLimiter, r *http.Request, secret []byte, user, bodyCode string, now int64, w http.ResponseWriter) bool {
	if !state.enabled {
		return true
	}
	w.Header().Set("Cache-Control", "private, no-store")
	code := twoFactorCode(r, bodyCode)
	if code == "" {
		transport.WriteJSON(w, 401, map[string]any{"error": "2fa_required", "methods": []string{"totp", "recovery_code"}})
		return false
	}
	if !allowTwoFactor(limiter, r, user) {
		transport.WriteError(w, 429, "2fa rate limit exceeded")
		return false
	}
	valid, err := consumeTwoFactor(ctx, db, state, secret, user, code, now)
	if err != nil {
		transport.WriteError(w, 500, "2fa verification failed")
		return false
	}
	if !valid {
		transport.WriteError(w, 401, "invalid 2fa code")
		return false
	}
	return true
}

// A concurrent request may already have consumed the code. Only the writer wins.
func consumeTwoFactor(ctx context.Context, db twoFactorStore, state twoFactorState, secret []byte, user, code string, now int64) (bool, error) {
	if len(state.secret) != 120 {
		return false, errors.New("invalid 2fa secret")
	}
	var result sql.Result
	var err error
	normalized := strings.NewReplacer("-", "", " ", "", "\t", "").Replace(code)
	switch len(normalized) {
	case 6:
		step, openErr := matchTOTPStep(secret, user, state.secret, code, now, state.lastStep)
		if openErr != nil || step < 0 {
			return false, openErr
		}
		result, err = db.ExecContext(ctx, queries.TwoFactorAdvanceStep, user, step, now, state.secret)
	case 16:
		if _, err := hex.DecodeString(normalized); err != nil {
			return false, nil
		}
		result, err = db.ExecContext(ctx, queries.TwoFactorConsumeRecoveryCode, user, recoveryDigest(user, strings.ToUpper(normalized)), now)
	default:
		return false, nil
	}
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

func (s *Server) handleTwoFactor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var body []byte
	if r.Method == http.MethodPost {
		result := transport.ReadRequestBody(w, r, 4096)
		if result.Error != nil {
			transport.WriteError(w, 400, result.Error.Error())
			return
		}
		body = result.Value
	}
	user, ok := s.bearerUser(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	db := s.Store.Database
	now := time.Now().Unix()
	switch r.URL.Path {
	case "/api/v1/account/2fa":
		state, err := readTwoFactor(ctx, db, user)
		var count int
		if err == nil {
			err = db.QueryRowContext(ctx, queries.TwoFactorCountRecovery, user).Scan(&count)
		}
		if err != nil {
			transport.WriteError(w, 500, "2fa status failed")
			return
		}
		methods := []string{}
		if state.enabled {
			methods = []string{"totp", "recovery_code"}
		}
		transport.WriteJSON(w, 200, map[string]any{"enabled": state.enabled, "pending": state.pending != "" && state.expires >= now, "methods": methods, "recovery_codes_remaining": count})
	case "/api/v1/account/2fa/totp/setup":
		beginTwoFactorSetup(ctx, w, db, s.Cfg.TokenSecret, user, now)
	default:
		var action twoFactorAction
		if len(body) > 0 && json.Unmarshal(body, &action) != nil {
			transport.WriteError(w, 400, "invalid json")
			return
		}
		if action.Code == "" {
			action.Code = accountAccessTwoFactorBodyCode(action.TOTP, action.Recovery, action.TwoFactor)
		}
		updateTwoFactor(s, w, r, user, action, now)
	}
}

func beginTwoFactorSetup(ctx context.Context, w http.ResponseWriter, db *sql.DB, secret []byte, user string, now int64) {
	aead, err := twoFactorCipher(secret, user)
	if err != nil {
		transport.WriteError(w, 500, "2fa setup failed")
		return
	}
	raw := make([]byte, 20)
	defer clear(raw)
	rand.Read(raw)
	nonce := make([]byte, aead.NonceSize())
	rand.Read(nonce)
	sealed := aead.Seal(nonce, nonce, raw, []byte("mesh-2fa-totp-v1\n"+user))
	result, err := db.ExecContext(ctx, queries.TwoFactorUpsertPending, user, hex.EncodeToString(sealed), now+setupLifetime, now)
	if err != nil {
		transport.WriteError(w, 500, "2fa setup failed")
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		transport.WriteError(w, 500, "2fa setup failed")
		return
	}
	if changed != 1 {
		transport.WriteError(w, 409, "2fa already enabled")
		return
	}
	encoded := base32.StdEncoding.EncodeToString(raw)
	uri := "otpauth://totp/Mesh:" + user[:12] + "?secret=" + encoded + "&issuer=Mesh&algorithm=SHA1&digits=6&period=30"
	transport.WriteJSON(w, 200, map[string]any{"secret": encoded, "otpauth_uri": uri, "digits": 6, "period": 30, "expires_in_seconds": setupLifetime})
}

func updateTwoFactor(s *Server, w http.ResponseWriter, r *http.Request, user string, action twoFactorAction, now int64) {
	ctx := r.Context()
	tx, err := s.Store.Database.BeginTx(ctx, nil)
	if err != nil {
		transport.WriteError(w, 500, "2fa unavailable")
		return
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	state, err := readTwoFactor(ctx, tx, user)
	if err != nil {
		transport.WriteError(w, 500, "2fa unavailable")
		return
	}
	reply := map[string]any{}
	confirm := r.URL.Path == "/api/v1/account/2fa/totp/confirm"
	disable := r.URL.Path == "/api/v1/account/2fa/disable"
	if confirm {
		code := twoFactorCode(r, action.Code)
		if code == "" {
			transport.WriteError(w, 400, "totp code required")
			return
		}
		if !allowTwoFactor(s.Limiter, r, user) {
			transport.WriteError(w, 429, "2fa rate limit exceeded")
			return
		}
		if state.enabled {
			transport.WriteError(w, 409, "2fa already enabled")
			return
		}
		if state.pending == "" || state.expires < now {
			transport.WriteError(w, 400, "no pending 2fa setup")
			return
		}
		step, err := matchTOTPStep(s.Cfg.TokenSecret, user, state.pending, code, now, -1)
		if err != nil {
			transport.WriteError(w, 500, "2fa confirm failed")
			return
		}
		if step < 0 {
			transport.WriteError(w, 401, "invalid 2fa code")
			return
		}
		result, err := tx.ExecContext(ctx, queries.TwoFactorActivateTotp, user, state.pending, step, now)
		if err != nil {
			transport.WriteError(w, 500, "2fa confirm failed")
			return
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			transport.WriteError(w, 500, "2fa confirm failed")
			return
		}
		reply["enabled"] = true
	} else {
		if !disable && !state.enabled {
			transport.WriteError(w, 400, "2fa not enabled")
			return
		}
		if !checkTwoFactor(ctx, tx, state, s.Limiter, r, s.Cfg.TokenSecret, user, action.Code, now, w) {
			return
		}
	}
	if _, err = tx.ExecContext(ctx, queries.TwoFactorDeleteRecoveryCodes, user); err != nil {
		transport.WriteError(w, 500, "2fa update failed")
		return
	}
	if disable {
		if _, err = tx.ExecContext(ctx, queries.TwoFactorDisableAccount, user); err != nil {
			transport.WriteError(w, 500, "2fa disable failed")
			return
		}
		reply["enabled"] = false
	} else {
		codes, err := issueRecoveryCodes(ctx, tx, user)
		if err != nil {
			transport.WriteError(w, 500, "2fa update failed")
			return
		}
		reply["recovery_codes"] = codes
	}
	if action.RevokeOthers && (confirm || disable) {
		bearer := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "))
		if _, err := tx.ExecContext(ctx, queries.TwoFactorRevokeOtherSessions, user, authn.BearerHash(bearer)); err != nil {
			transport.WriteError(w, 500, "2fa update failed")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		transport.WriteError(w, 500, "2fa update failed")
		return
	}
	transport.WriteJSON(w, 200, reply)
}

func issueRecoveryCodes(ctx context.Context, tx *sql.Tx, user string) ([]string, error) {
	codes := make([]string, 10)
	for i := range codes {
		var raw [8]byte
		rand.Read(raw[:])
		code := strings.ToUpper(hex.EncodeToString(raw[:]))
		clear(raw[:])
		if _, err := tx.ExecContext(ctx, queries.TwoFactorInsertRecoveryCode, user, recoveryDigest(user, code)); err != nil {
			return nil, err
		}
		codes[i] = strings.Join([]string{code[:4], code[4:8], code[8:12], code[12:]}, "-")
	}
	return codes, nil
}
