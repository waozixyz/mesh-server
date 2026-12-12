package main

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"strings"
)

type AccountGoogle struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Limiter       *RateLimiter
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
	Error  Error
}

type Certificate = x509.Certificate

type RSAPublicKey = rsa.PublicKey

type accountGooglePEMResult struct {
	Value *PemBlock
	Rest  []byte
}

type CertificateResult struct {
	Value *Certificate
	Error Error
}

type accountGoogleRSAKeyResult struct {
	Value   *RSAPublicKey
	Present bool
}

type DecodedBytes struct {
	Value []byte
	Error Error
}

func accountGoogleRawURL() *Base64Encoding {
	return base64.RawURLEncoding
}

func accountGoogleDecodeBase64(Encoding *Base64Encoding, Value string) DecodedBytes {
	var result DecodedBytes
	result.Value, result.Error = Encoding.DecodeString(Value)
	return result
}

func accountGoogleDecodePEM(Value []byte) accountGooglePEMResult {
	var result accountGooglePEMResult
	result.Value, result.Rest = pem.Decode(Value)
	return result
}

func accountGooglePEMBytes(Block *PemBlock) []byte {
	return Block.Bytes
}

func accountGoogleParseCertificate(Value []byte) CertificateResult {
	var result CertificateResult
	result.Value, result.Error = x509.ParseCertificate(Value)
	return result
}

func accountGoogleCertificateKey(Certificate *Certificate) any {
	return Certificate.PublicKey
}

func accountGoogleAsRSAKey(Value any) accountGoogleRSAKeyResult {
	var result accountGoogleRSAKeyResult
	result.Value, result.Present = Value.(*RSAPublicKey)
	return result
}

func accountGoogleSHA256() CryptoHash {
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
var GoogleCertificatesClient *Client
var certificates_lock Mutex
var certificates map[string]string
var certificates_time int64
var certificates_tried int64

func accountGoogleMinuteWindow() Duration {
	return Duration(60000000000)
}

func accountGoogleNoStore(writer ResponseWriter) {
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
}

func accountGoogleFetchCertificates(context Context) Error {
	var nothing Reader
	request := httpNewRequest(context, "GET", GoogleCertificatesURL, nothing)
	if request.Error != nil {
		return request.Error
	}
	answered := httpDo(GoogleCertificatesClient, request.Value)
	if answered.Error != nil {
		return answered.Error
	}
	stream := httpResponseBody(answered.Value)
	defer ignoreCleanupError(stream.Close)
	bytes := ioReadAll(ioLimitReader(Reader(stream), 65536))
	if bytes.Error != nil || httpStatusCode(answered.Value) != 200 {
		return errorsNew("google certificates unavailable")
	}
	var fresh map[string]string
	decoded := jsonUnmarshal(bytes.Value, &fresh)
	if decoded != nil {
		return decoded
	}
	syncLock(&certificates_lock)
	certificates = fresh
	certificates_time = timeUnix(timeNow())
	syncUnlock(&certificates_lock)
	return nil
}

func accountGoogleCertificateFor(key string) string {
	now := timeUnix(timeNow())
	syncLock(&certificates_lock)
	refresh := now-certificates_tried >= 60 && (now-certificates_time > 3600 || (certificates[key] ==
		""))
	if refresh {
		certificates_tried = now
	}
	syncUnlock(&certificates_lock)
	if refresh {
		accountGoogleFetchCertificates(contextBackground())
	}
	syncLock(&certificates_lock)
	if timeUnix(timeNow())-
		certificates_time > 86400 {
		cleanup_return_0 := ""
		syncUnlock(&certificates_lock)
		return cleanup_return_0
	}
	cleanup_return_1 := certificates[key]
	syncUnlock(&certificates_lock)
	return cleanup_return_1
}

func accountGoogleKeyFromCertificate(value string) accountGoogleRSAKeyResult {
	var result accountGoogleRSAKeyResult
	block := accountGoogleDecodePEM([]byte(value))
	if block.Value == nil {
		return result
	}
	parsed := accountGoogleParseCertificate(accountGooglePEMBytes(block.Value))
	if parsed.Error != nil {
		return result
	}
	return accountGoogleAsRSAKey(accountGoogleCertificateKey(parsed.Value))
}

func accountGoogleAudienceAllowed(configuration *Config, audience string) bool {
	for _, allowed := range configuration.GoogleSignInClientIDs {
		if allowed == audience {
			return true
		}
	}
	return false
}

func accountGoogleVerifyToken(configuration *Config, token string) Verified {
	var result Verified
	result.Error = errorsNew("google token not accepted")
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
	if !strictJsonValid(string(headerBytes.Value)) || jsonUnmarshal(headerBytes.Value, &header) !=
		nil || header.Algorithm != "RS256" || header.Key == "" {
		return result
	}
	key := accountGoogleKeyFromCertificate(accountGoogleCertificateFor(header.Key))
	if !key.Present {
		return result
	}
	signed := []string{parts[0], parts[1]}
	digest := sha256.Sum256([]byte(strings.Join(signed, ".")))
	if rsa.VerifyPKCS1v15(key.Value, accountGoogleSHA256(), digest[:32:32], signature.Value) !=
		nil {
		return result
	}
	var claims Claims
	if !strictJsonValid(string(payloadBytes.Value)) || jsonUnmarshal(payloadBytes.Value, &claims) !=
		nil {
		return result
	}
	now := timeUnix(timeNow())
	issuer := claims.Issuer == "https://accounts.google.com" || claims.Issuer == "accounts.google.com"
	if !issuer || claims.Subject == "" || !accountGoogleAudienceAllowed(configuration, claims.Audience) || claims.Expires+60 < now || claims.Issued-60 > now {
		return result
	}
	result.Claims = claims
	result.Error = nil
	return result
}

func accountGoogleSubjectHash(database *Database, context Context, subject string) string {
	secret := accountBackupSecret(database, context)
	if len(secret) != 32 {
		return ""
	}
	parts := []string{"account-google-subject\n", subject}
	digest := hmacSha256HMACSHA256(secret, strings.Join(parts, ""))
	if digest.Error != "" {
		return ""
	}
	return digest.Value
}

func accountGoogleConfigured(google AccountGoogle, writer ResponseWriter) bool {
	if len(google.Configuration.GoogleSignInClientIDs) == 0 {
		responseError(writer, 404, "sign in with google is not set up on this node")
		return false
	}
	return true
}

func accountGoogleSignedInAccount(google AccountGoogle, writer ResponseWriter, request *Request) string {
	signed := httpAuthBearerUser(google.Database, request, google.Configuration.TokenSecret)
	if signed.Authentication.Error != nil || signed.Authentication.Status != 0 {
		httpAuthRespond(writer, google.Counters, signed.Authentication)
		return ""
	}
	return signed.Value
}

func accountGoogleMethods(google AccountGoogle, writer ResponseWriter, request *Request) {
	_ = request
	var output MethodsOutput
	if len(google.Configuration.GoogleSignInClientIDs) > 0 {
		output.GoogleClientId = google.Configuration.GoogleSignInClientIDs[0]
	}
	responseJSON(writer, 200, output)
}

func accountGoogleResetCertificates() {
	syncLock(&certificates_lock)
	var empty map[string]string
	certificates = empty
	certificates_time = 0
	certificates_tried = 0
	syncUnlock(&certificates_lock)
}

func accountGoogleLinkNonce(account string) string {
	parts := []string{"waozi-google-link-v1\n", account}
	digest := sha256.Sum256([]byte(strings.Join(parts, "")))
	return hex.EncodeToString(digest[:32:32])
}

func accountGoogleLookup(google AccountGoogle, writer ResponseWriter, request *Request) {
	accountGoogleNoStore(writer)
	if !accountGoogleConfigured(google, writer) {
		return
	}
	fields := []string{"account-google-lookup:", clientAddressFromRequest(request)}
	if !requestRateAllow(google.Limiter, google.Counters, strings.Join(fields, ""), 20, accountGoogleMinuteWindow()) {
		httpSetHeader(httpResponseHeaders(writer), "Retry-After", "60")
		responseError(writer, 429, "too many attempts")
		return
	}
	var input TokenInput
	raw := httpBodyReadJSON(writer, request, 4096)
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) {
		responseError(writer, 400, "invalid google token")
		return
	}
	context := httpContext(request)
	verified := accountGoogleVerifyToken(google.Configuration, input.IdToken)
	if verified.Error != nil {
		responseError(writer, 401, "google token not accepted")
		return
	}
	subject := accountGoogleSubjectHash(google.Database, context, verified.Claims.Subject)
	if subject == "" {
		responseError(writer, 500, "account google unavailable")
		return
	}
	account := ""
	arguments := [1]any{subject}
	destinations := [1]any{&account}
	found := sqlScanRow(sqlQueryRow(google.Database, context, "SELECT user_id_hash FROM server_account_google WHERE subject_hash=?1", arguments[:1:1]),
		destinations[:1:1])
	if errorsIs(found, sqlNoRows()) {
		responseError(writer, 404, "no account linked")
		return
	}
	if found != nil {
		responseError(writer, 500, "account google unavailable")
		return
	}
	responseJSON(writer, 200, FoundOutput{AccountId: account})
}

func accountGoogleLink(google AccountGoogle, writer ResponseWriter, request *Request) {
	accountGoogleNoStore(writer)
	if !accountGoogleConfigured(google, writer) {
		return
	}
	account := accountGoogleSignedInAccount(google, writer, request)
	if account == "" {
		return
	}
	var input TokenInput
	raw := httpBodyReadJSON(writer, request, 4096)
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) {
		responseError(writer, 400, "invalid google token")
		return
	}
	context := httpContext(request)
	verified := accountGoogleVerifyToken(google.Configuration, input.IdToken)
	if verified.Error != nil || verified.Claims.Nonce != accountGoogleLinkNonce(account) {
		responseError(writer, 401, "google token not accepted")
		return
	}
	subject := accountGoogleSubjectHash(google.Database, context, verified.Claims.Subject)
	if subject == "" {
		responseError(writer, 500, "account google unavailable")
		return
	}
	tx, err := google.Database.BeginTx(context, nil)
	if err != nil {
		responseError(writer, 500, "account google unavailable")
		return
	}
	defer ignoreCleanupError(tx.Rollback)
	var owner string
	err = tx.QueryRowContext(context, "SELECT user_id_hash FROM server_account_google WHERE subject_hash=?", subject).Scan(&owner)
	if err != nil && !errorsIs(err, sqlNoRows()) {
		responseError(writer, 500, "account google unavailable")
		return
	}
	if err == nil && owner != account {
		responseError(writer, 409, "google account linked to another account")
		return
	}
	written, err := tx.ExecContext(context, `INSERT INTO server_account_google(subject_hash,user_id_hash,created_at)
 SELECT ?1,?2,?3 WHERE EXISTS(SELECT 1 FROM server_users WHERE user_id_hash=?2)
 ON CONFLICT(user_id_hash) DO UPDATE SET subject_hash=excluded.subject_hash,created_at=excluded.created_at`, subject, account, timeNow().Unix())
	if err != nil {
		responseError(writer, 500, "account google unavailable")
		return
	}
	affected, err := written.RowsAffected()
	if err != nil || affected == 0 {
		responseError(writer, 401, "sync account not found")
		return
	}
	if err := tx.Commit(); err != nil {
		responseError(writer, 500, "account google unavailable")
		return
	}
	responseJSON(writer, 200, LinkedOutput{Linked: true})
}

func accountGoogleReport(google AccountGoogle, writer ResponseWriter, request *Request) {
	accountGoogleNoStore(writer)
	account := accountGoogleSignedInAccount(google, writer, request)
	if account == "" {
		return
	}
	var created int64 = 0
	arguments := [1]any{account}
	destinations := [1]any{&created}
	found := sqlScanRow(sqlQueryRow(google.Database, httpContext(request), "SELECT created_at FROM server_account_google WHERE user_id_hash=?1", arguments[:1:1]),
		destinations[:1:1])
	if found != nil && !errorsIs(found, sqlNoRows()) {
		responseError(writer, 500, "account google unavailable")
		return
	}
	responseJSON(writer, 200, LinkedOutput{Linked: (found == nil)})
}

func accountGoogleUnlink(google AccountGoogle, writer ResponseWriter, request *Request) {
	accountGoogleNoStore(writer)
	account := accountGoogleSignedInAccount(google, writer, request)
	if account == "" {
		return
	}
	tx, err := google.Database.BeginTx(request.Context(), nil)
	if err == nil {
		defer ignoreCleanupError(tx.Rollback)
		_, err = tx.ExecContext(request.Context(), "DELETE FROM server_account_google WHERE user_id_hash=?", account)
		if err == nil {
			err = tx.Commit()
		}
	}
	if err != nil {
		responseError(writer, 500, "account google unavailable")
		return
	}
	responseJSON(writer, 200, LinkedOutput{Linked: false})
}

func init() {
	GoogleCertificatesClient = httpNewClient(Duration(10000000000))
	GoogleCertificatesClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
}
