package server

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type AccountGoogle struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Limiter       *transport.RateLimiter
}

type TokenInput struct {
	IdToken string `json:"id_token"`
}

type FoundOutput struct {
	AccountId string `json:"account_id"`
}

type MethodsOutput struct {
	GoogleClientId string `json:"google_client_id,omitempty"`
}

type LinkedOutput struct {
	Linked bool `json:"linked"`
}

type Claims struct {
	Issuer   string `json:"iss"`
	Audience string `json:"aud"`
	Subject  string `json:"sub"`
	Nonce    string `json:"nonce"`
	Expires  int64  `json:"exp"`
	Issued   int64  `json:"iat"`
}

type TokenHeader struct {
	Algorithm string `json:"alg"`
	Key       string `json:"kid"`
}

type Verified struct {
	Claims Claims
	Error  error
}

type accountGooglePEMResult struct {
	Value *pem.Block
	Rest  []byte
}

type CertificateResult struct {
	Value *x509.Certificate
	Error error
}

type accountGoogleRSAKeyResult struct {
	Value   *rsa.PublicKey
	Present bool
}

type DecodedBytes struct {
	Value []byte
	Error error
}

func accountGoogleRawURL() *base64.Encoding {
	return base64.RawURLEncoding
}

func accountGoogleDecodeBase64(encoding *base64.Encoding, value string) DecodedBytes {
	var result DecodedBytes
	result.Value, result.Error = encoding.DecodeString(value)
	return result
}

func accountGoogleDecodePEM(value []byte) accountGooglePEMResult {
	var result accountGooglePEMResult
	result.Value, result.Rest = pem.Decode(value)
	return result
}

func accountGoogleParseCertificate(value []byte) CertificateResult {
	var result CertificateResult
	result.Value, result.Error = x509.ParseCertificate(value)
	return result
}

func accountGoogleAsRSAKey(value any) accountGoogleRSAKeyResult {
	var result accountGoogleRSAKeyResult
	result.Value, result.Present = value.(*rsa.PublicKey)
	return result
}

func accountGoogleSHA256() crypto.Hash {
	return crypto.SHA256
}

const TOKEN_MAX_BYTES = 4096
const LOOKUP_REQUESTS_PER_MINUTE = 20
const CERTIFICATES_MAX_BYTES = 65536
const CERTIFICATES_KEEP_SECONDS = 3600
const CERTIFICATES_LAST_SECONDS = 86400
const LEEWAY_SECONDS = 60

var NO_ACCOUNT = "no account linked"
var BAD_TOKEN = "google token not accepted"
var GoogleCertificatesURL = "https://www.googleapis.com/oauth2/v1/certs"
var GoogleCertificatesClient *http.Client
var certificatesLock sync.Mutex
var certificates map[string]string
var certificatesTime int64
var certificatesTried int64

func accountGoogleMinuteWindow() time.Duration {
	return time.Minute
}

func accountGoogleNoStore(writer http.ResponseWriter) {
	writer.Header().Set("Cache-Control", "private, no-store")
}

func accountGoogleFetchCertificates(ctx context.Context) error {
	var nothing io.Reader
	request := netutil.HTTPNewRequest(ctx, "GET", GoogleCertificatesURL, nothing)
	if request.Error != nil {
		return request.Error
	}
	answered := request.Do(GoogleCertificatesClient, GoogleCertificatesURL)
	if answered.Error != nil {
		return answered.Error
	}
	stream := answered.Value.Body
	defer dbutil.IgnoreCleanupError(stream.Close)
	bytes := transport.ReadAll(io.LimitReader(io.Reader(stream), 65536))
	if bytes.Error != nil || answered.Value.StatusCode != 200 {
		return errors.New("google certificates unavailable")
	}
	var fresh map[string]string
	decoded := json.Unmarshal(bytes.Value, &fresh)
	if decoded != nil {
		return decoded
	}
	certificatesLock.Lock()
	certificates = fresh
	certificatesTime = time.Now().Unix()
	certificatesLock.Unlock()
	return nil
}

func accountGoogleCertificateFor(key string) string {
	now := time.Now().Unix()
	certificatesLock.Lock()
	refresh := now-certificatesTried >= 60 && (now-certificatesTime > 3600 || (certificates[key] ==
		""))
	if refresh {
		certificatesTried = now
	}
	certificatesLock.Unlock()
	if refresh {
		_ = accountGoogleFetchCertificates(context.Background())
	}
	certificatesLock.Lock()
	defer certificatesLock.Unlock()
	if time.Now().Unix()-
		certificatesTime > 86400 {
		return ""
	}
	return certificates[key]
}

func accountGoogleKeyFromCertificate(value string) accountGoogleRSAKeyResult {
	var result accountGoogleRSAKeyResult
	block := accountGoogleDecodePEM([]byte(value))
	if block.Value == nil {
		return result
	}
	parsed := accountGoogleParseCertificate(block.Value.Bytes)
	if parsed.Error != nil {
		return result
	}
	return accountGoogleAsRSAKey(parsed.Value.PublicKey)
}

func accountGoogleAudienceAllowed(configuration *settings.Config, audience string) bool {
	for _, allowed := range configuration.GoogleSignInClientIDs {
		if allowed == audience {
			return true
		}
	}
	return false
}

func accountGoogleVerifyToken(configuration *settings.Config, token string) Verified {
	var result Verified
	result.Error = errors.New("google token not accepted")
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return result
	}
	headerBytes := accountGoogleDecodeBase64(accountGoogleRawURL(),
		parts[0])
	payloadBytes := accountGoogleDecodeBase64(accountGoogleRawURL(),
		parts[1])
	signature := accountGoogleDecodeBase64(accountGoogleRawURL(),
		parts[2])
	if headerBytes.Error != nil || payloadBytes.Error != nil || signature.Error != nil {
		return result
	}
	var header TokenHeader
	if !wire.ValidStrictJSON(string(headerBytes.Value)) || json.Unmarshal(headerBytes.Value, &header) != nil || header.Algorithm != "RS256" || header.Key == "" {
		return result
	}
	key := accountGoogleKeyFromCertificate(accountGoogleCertificateFor(header.Key))
	if !key.Present {
		return result
	}
	signed := []string{parts[0], parts[1]}
	digest := sha256.Sum256([]byte(strings.Join(signed, ".")))
	if rsa.VerifyPKCS1v15(key.Value, accountGoogleSHA256(), digest[:32:32], signature.Value) != nil {
		return result
	}
	var claims Claims
	if !wire.ValidStrictJSON(string(payloadBytes.Value)) || json.Unmarshal(payloadBytes.Value, &claims) != nil {
		return result
	}
	now := time.Now().Unix()
	issuer := claims.Issuer == "https://accounts.google.com" || claims.Issuer == "accounts.google.com"
	if !issuer || claims.Subject == "" || !accountGoogleAudienceAllowed(configuration, claims.Audience) || claims.Expires+60 < now || claims.Issued-60 > now {
		return result
	}
	result.Claims = claims
	result.Error = nil
	return result
}

func accountGoogleSubjectHash(database *sql.DB, ctx context.Context, subject string) string {
	secret := accountBackupSecret(database, ctx)
	if len(secret) != 32 {
		return ""
	}
	parts := []string{"account-google-subject\n", subject}
	digest := signing.HMACSHA256(secret, strings.Join(parts, ""))
	if digest.Error != "" {
		return ""
	}
	return digest.Value
}

func accountGoogleConfigured(google AccountGoogle, writer http.ResponseWriter) bool {
	if len(google.Configuration.GoogleSignInClientIDs) == 0 {
		transport.WriteError(writer, 404, "sign in with google is not set up on this node")
		return false
	}
	return true
}

func accountGoogleSignedInAccount(google AccountGoogle, writer http.ResponseWriter, request *http.Request) string {
	signed := authn.BearerUser(google.Database, request, google.Configuration.TokenSecret)
	if signed.Authentication.Error != nil || signed.Authentication.Status != 0 {
		authn.Respond(writer, google.Counters, signed.Authentication)
		return ""
	}
	return signed.Value
}

func accountGoogleMethods(google AccountGoogle, writer http.ResponseWriter, request *http.Request) {
	_ = request
	var output MethodsOutput
	if len(google.Configuration.GoogleSignInClientIDs) > 0 {
		output.GoogleClientId = google.Configuration.GoogleSignInClientIDs[0]
	}
	transport.WriteJSON(writer, 200, output)
}

func accountGoogleResetCertificates() {
	certificatesLock.Lock()
	var empty map[string]string
	certificates = empty
	certificatesTime = 0
	certificatesTried = 0
	certificatesLock.Unlock()
}

func accountGoogleLinkNonce(account string) string {
	parts := []string{"waozi-google-link-v1\n", account}
	digest := sha256.Sum256([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(digest[:32:32])
}

func accountGoogleLookup(google AccountGoogle, writer http.ResponseWriter, request *http.Request) {
	accountGoogleNoStore(writer)
	if !accountGoogleConfigured(google, writer) {
		return
	}
	fields := []string{"account-google-lookup:", netutil.ClientAddressFromRequest(request)}
	if !transport.RequestRateAllow(google.Limiter, google.Counters, strings.Join(fields, ""), 20, accountGoogleMinuteWindow()) {
		writer.Header().Set("Retry-After", "60")
		transport.WriteError(writer, 429, "too many attempts")
		return
	}
	var input TokenInput
	raw := transport.ReadJSON(writer, request, 4096)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) {
		transport.WriteError(writer, 400, "invalid google token")
		return
	}
	ctx := request.Context()
	verified := accountGoogleVerifyToken(google.Configuration, input.IdToken)
	if verified.Error != nil {
		transport.WriteError(writer, 401, "google token not accepted")
		return
	}
	subject := accountGoogleSubjectHash(google.Database, ctx, verified.Claims.Subject)
	if subject == "" {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	account := ""
	arguments := [1]any{subject}
	destinations := [1]any{&account}
	found := google.Database.QueryRowContext(ctx, "SELECT user_id_hash FROM server_account_google WHERE subject_hash=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if errors.Is(found, sql.ErrNoRows) {
		transport.WriteError(writer, 404, "no account linked")
		return
	}
	if found != nil {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	transport.WriteJSON(writer, 200, FoundOutput{AccountId: account})
}

func accountGoogleLink(google AccountGoogle, writer http.ResponseWriter, request *http.Request) {
	accountGoogleNoStore(writer)
	if !accountGoogleConfigured(google, writer) {
		return
	}
	account := accountGoogleSignedInAccount(google, writer, request)
	if account == "" {
		return
	}
	var input TokenInput
	raw := transport.ReadJSON(writer, request, 4096)
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) {
		transport.WriteError(writer, 400, "invalid google token")
		return
	}
	ctx := request.Context()
	verified := accountGoogleVerifyToken(google.Configuration, input.IdToken)
	if verified.Error != nil || verified.Claims.Nonce != accountGoogleLinkNonce(account) {
		transport.WriteError(writer, 401, "google token not accepted")
		return
	}
	subject := accountGoogleSubjectHash(google.Database, ctx, verified.Claims.Subject)
	if subject == "" {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	tx, err := google.Database.BeginTx(ctx, nil)
	if err != nil {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	var owner string
	err = tx.QueryRowContext(ctx, "SELECT user_id_hash FROM server_account_google WHERE subject_hash=?", subject).Scan(&owner)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	if err == nil && owner != account {
		transport.WriteError(writer, 409, "google account linked to another account")
		return
	}
	written, err := tx.ExecContext(ctx, `INSERT INTO server_account_google(subject_hash,user_id_hash,created_at)
 SELECT ?1,?2,?3 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?2)
 ON CONFLICT(user_id_hash) DO UPDATE SET subject_hash=excluded.subject_hash,created_at=excluded.created_at`, subject, account, time.Now().Unix())
	if err != nil {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	affected, err := written.RowsAffected()
	if err != nil || affected == 0 {
		transport.WriteError(writer, 401, "sync account not found")
		return
	}
	if err := tx.Commit(); err != nil {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	transport.WriteJSON(writer, 200, LinkedOutput{Linked: true})
}

func accountGoogleReport(google AccountGoogle, writer http.ResponseWriter, request *http.Request) {
	accountGoogleNoStore(writer)
	account := accountGoogleSignedInAccount(google, writer, request)
	if account == "" {
		return
	}
	var created int64 = 0
	arguments := [1]any{account}
	destinations := [1]any{&created}
	found := google.Database.QueryRowContext(request.Context(), "SELECT created_at FROM server_account_google WHERE user_id_hash=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if found != nil && !errors.Is(found, sql.ErrNoRows) {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	transport.WriteJSON(writer, 200, LinkedOutput{Linked: (found == nil)})
}

func accountGoogleUnlink(google AccountGoogle, writer http.ResponseWriter, request *http.Request) {
	accountGoogleNoStore(writer)
	account := accountGoogleSignedInAccount(google, writer, request)
	if account == "" {
		return
	}
	tx, err := google.Database.BeginTx(request.Context(), nil)
	if err == nil {
		defer dbutil.IgnoreCleanupError(tx.Rollback)
		_, err = tx.ExecContext(request.Context(), "DELETE FROM server_account_google WHERE user_id_hash=?", account)
		if err == nil {
			err = tx.Commit()
		}
	}
	if err != nil {
		transport.WriteError(writer, 500, "account google unavailable")
		return
	}
	transport.WriteJSON(writer, 200, LinkedOutput{Linked: false})
}

func init() {
	GoogleCertificatesClient = netutil.HTTPNewClient(10 * time.Second)
	GoogleCertificatesClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
}
