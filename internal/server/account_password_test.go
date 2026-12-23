package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"

	"mesh/internal/settings"
)

type passwordHarness struct {
	t       *testing.T
	server  *Server
	store   *Store
	handler http.Handler
}

type passwordAccount struct {
	UserID    string
	PublicKey string
	Signature string
	Address   string
}

const passwordOrigin = "http://example.com"

func newPasswordHarness(t *testing.T) *passwordHarness {
	t.Helper()
	server, store, _ := testServer(t)
	server.Cfg.AccountPasswords = true
	return &passwordHarness{t: t, server: server, store: store, handler: server.Routes()}
}

func passwordHex(seed byte, digits int) string {
	return strings.Repeat(fmt.Sprintf("%02x", seed), digits/2)
}

func (harness *passwordHarness) account(seed byte) passwordAccount {
	userID, publicKey, signature := gateIdentity(harness.t, seed)
	address := fmt.Sprintf("198.51.100.%d:5000", seed)
	return passwordAccount{UserID: userID, PublicKey: publicKey, Signature: signature, Address: address}
}

func (harness *passwordHarness) serve(request *http.Request) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	harness.handler.ServeHTTP(response, request)
	return response
}

func (harness *passwordHarness) challenge(account passwordAccount) {
	harness.t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/sync/challenge?user_id="+account.UserID, nil)
	request.RemoteAddr = account.Address
	response := harness.serve(request)
	if response.Code != http.StatusOK {
		harness.t.Fatalf("challenge: %d %s", response.Code, response.Body.String())
	}
}

func (harness *passwordHarness) signedRequest(account passwordAccount, path string, body string, twoFactor string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.RemoteAddr = account.Address
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Mesh-User", account.UserID)
	request.Header.Set("X-Mesh-Signature", account.Signature)
	if twoFactor != "" {
		request.Header.Set("X-Mesh-2FA", twoFactor)
	}
	return request
}

func (harness *passwordHarness) signed(account passwordAccount, path string, body string, twoFactor string) *httptest.ResponseRecorder {
	harness.t.Helper()
	harness.challenge(account)
	return harness.serve(harness.signedRequest(account, path, body, twoFactor))
}

func passwordEnrollBody(account passwordAccount, clientID string, operation string, username string, salt string, proof string) string {
	return `{"user_id_hash":"` + account.UserID + `","public_key":"` + account.PublicKey + `","client_id":"` + clientID +
		`","operation_id":"` + operation + `","username":"` + username + `","salt":"` + salt + `","proof":"` + proof + `"}`
}

func passwordChangeBody(account passwordAccount, clientID string, operation string, proof string, salt string, newProof string) string {
	return `{"user_id_hash":"` + account.UserID + `","client_id":"` + clientID + `","operation_id":"` + operation +
		`","proof":"` + proof + `","salt":"` + salt + `","new_proof":"` + newProof + `"}`
}

func (harness *passwordHarness) enroll(account passwordAccount, clientID string, operation string, username string, salt string, proof string, twoFactor string) *httptest.ResponseRecorder {
	harness.t.Helper()
	body := passwordEnrollBody(account, clientID, operation, username, salt, proof)
	return harness.signed(account, "/api/v1/account/password", body, twoFactor)
}

func (harness *passwordHarness) change(account passwordAccount, clientID string, operation string, proof string, salt string, newProof string, twoFactor string) *httptest.ResponseRecorder {
	harness.t.Helper()
	body := passwordChangeBody(account, clientID, operation, proof, salt, newProof)
	return harness.signed(account, "/api/v1/account/password/change", body, twoFactor)
}

func (harness *passwordHarness) public(path string, body string, address string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.RemoteAddr = address
	request.Header.Set("Content-Type", "application/json")
	return harness.serve(request)
}

func (harness *passwordHarness) salt(name string) string {
	harness.t.Helper()
	response := harness.public("/api/v1/account/password/salt", `{"name":"`+name+`"}`, "203.0.113.9:7000")
	if response.Code != http.StatusOK {
		harness.t.Fatalf("salt %q: %d %s", name, response.Code, response.Body.String())
	}
	var reply passwordSaltOutput
	if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil {
		harness.t.Fatal(err)
	}
	if !passwordLowerHex(reply.Salt, 32) {
		harness.t.Fatalf("salt %q is not 32 hex digits", reply.Salt)
	}
	return reply.Salt
}

func passwordVerifyBody(name string, proof string, clientID string, origin string) string {
	return `{"name":"` + name + `","proof":"` + proof + `","client_id":"` + clientID + `","origin":"` + origin + `"}`
}

func (harness *passwordHarness) verify(name string, proof string, clientID string, origin string, address string) *httptest.ResponseRecorder {
	return harness.public("/api/v1/account/password/verify", passwordVerifyBody(name, proof, clientID, origin), address)
}

func (harness *passwordHarness) grant(name string, proof string, clientID string, origin string) passwordVerifyOutput {
	harness.t.Helper()
	response := harness.verify(name, proof, clientID, origin, "203.0.113.20:7000")
	if response.Code != http.StatusOK {
		harness.t.Fatalf("verify %q: %d %s", name, response.Code, response.Body.String())
	}
	var reply passwordVerifyOutput
	if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil {
		harness.t.Fatal(err)
	}
	return reply
}

func (harness *passwordHarness) login(account passwordAccount, clientID string, grant string, twoFactor string, host string) *httptest.ResponseRecorder {
	harness.t.Helper()
	body := `{"user_id_hash":"` + account.UserID + `","client_id":"` + clientID + `","public_key":"` + account.PublicKey + `"`
	if grant != "" {
		body += `,"password_grant":"` + grant + `"`
	}
	body += "}"
	harness.challenge(account)
	request := harness.signedRequest(account, "/api/v1/sync/login", body, twoFactor)
	if host != "" {
		request.Host = host
	}
	return harness.serve(request)
}

func (harness *passwordHarness) bearer(method string, path string, token string, account passwordAccount, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.RemoteAddr = account.Address
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Mesh-User", account.UserID)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	return harness.serve(request)
}

func passwordToken(t *testing.T, response *httptest.ResponseRecorder) string {
	t.Helper()
	var reply passwordEnrollOutput
	if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil || reply.AuthToken == "" {
		t.Fatalf("no session in reply: %d %s", response.Code, response.Body.String())
	}
	return reply.AuthToken
}

func passwordExpect(t *testing.T, label string, response *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if response.Code != status || response.Body.String() != body+"\n" {
		t.Fatalf("%s: got %d %q, want %d %q", label, response.Code, response.Body.String(), status, body)
	}
	if status != http.StatusMethodNotAllowed && response.Header().Get("Cache-Control") == "" {
		t.Fatalf("%s: reply has no Cache-Control", label)
	}
}

func passwordExpectStatus(t *testing.T, label string, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("%s: got %d %s, want %d", label, response.Code, response.Body.String(), status)
	}
}

func passwordDecoy(secret []byte, key string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte("mesh-password-salt\n" + key))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// The contract's client derivation, checked with Go's Argon2id against the
// vector computed with libsodium, so Mesh clients can test their own.
func TestAccountPasswordProofVector(t *testing.T) {
	password := []byte("Pässwörd 🔑 with spaces ")
	salt, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	derived := argon2.IDKey(password, salt, 3, 65536, 1, 32)
	if hex.EncodeToString(derived) != "9c233fa652a13aaf332a8f27f18e20f1c35fdd5b4bdf05b1bf62905571422d3e" {
		t.Fatalf("derived = %x", derived)
	}
	digest := sha256.Sum256(append([]byte("mesh-account-password-v1\n"), derived...))
	proof := hex.EncodeToString(digest[:])
	if proof != "d6fb9277f1bdba2ea33652d6223781ad1d2693415788174e89a456e7f84a69fd" {
		t.Fatalf("proof = %s", proof)
	}
	if passwordDigest(proof) != "3d50dc00d0b8f8a00c5fad576f387b5a8d4a74dddb6423e4fd830bfe0f47bf23" {
		t.Fatalf("verifier = %s", passwordDigest(proof))
	}
}

func TestAccountPasswordSettingDefaultsOn(t *testing.T) {
	clearConfigEnvironment(t)
	if !settings.Load().AccountPasswords {
		t.Fatal("password credentials are off by default")
	}
	t.Setenv("MESH_ACCOUNT_PASSWORDS", "0")
	if settings.Load().AccountPasswords {
		t.Fatal("MESH_ACCOUNT_PASSWORDS=0 left password credentials on")
	}
}

func passwordCapabilities(t *testing.T, handler http.Handler) []string {
	t.Helper()
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/node", nil))
	var reply struct {
		Capabilities []string `json:"capabilities"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil {
		t.Fatal(err)
	}
	return reply.Capabilities
}

func TestAccountPasswordCapabilityGatesRoutes(t *testing.T) {
	server, _, _ := testServer(t)
	off := &passwordHarness{t: t, server: server, store: server.Store, handler: server.Routes()}
	for _, capability := range passwordCapabilities(t, off.handler) {
		if capability == passwordCapability {
			t.Fatal("capability listed while the setting is off")
		}
	}
	status := httptest.NewRecorder()
	off.handler.ServeHTTP(status, httptest.NewRequest(http.MethodGet, "/api/v1/account/password", nil))
	passwordExpect(t, "status while off", status, 404, `{"error":"not found"}`)
	for _, path := range []string{"/api/v1/account/password", "/api/v1/account/password/salt", "/api/v1/account/password/verify", "/api/v1/account/password/change"} {
		passwordExpectStatus(t, path+" while off", off.public(path, `{}`, "203.0.113.1:1"), http.StatusMethodNotAllowed)
	}
	account := off.account(0x21)
	grant := strings.Repeat("A", 43)
	passwordExpect(t, "login grant while off", off.login(account, "pw-client-a", grant, "", ""), 400, `{"error":"invalid password grant"}`)
	passwordExpectStatus(t, "login without grant while off", off.login(account, "pw-client-a", "", "", ""), 200)

	on := newPasswordHarness(t)
	capabilities := passwordCapabilities(t, on.handler)
	if capabilities[len(capabilities)-1] != passwordCapability {
		t.Fatalf("capabilities = %v", capabilities)
	}
}

func TestAccountPasswordEnrollVerifyAndLogin(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	harness := newPasswordHarness(t)
	alpha := harness.account(0x22)
	salt := passwordHex(0x31, 32)
	proof := passwordHex(0x41, 64)
	operation := passwordHex(0x51, 32)

	enrolled := harness.enroll(alpha, "pw-device-a", operation, "PW_Alpha", salt, proof, "")
	passwordExpectStatus(t, "enroll", enrolled, 200)
	if enrolled.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("enroll cache-control = %q", enrolled.Header().Get("Cache-Control"))
	}
	var session passwordEnrollOutput
	if err := json.Unmarshal(enrolled.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	if session.Status != "ok" || session.AccountID != alpha.UserID || session.AccountAlias != "pw_alpha" || session.ExpiresIn != 3600 {
		t.Fatalf("enroll reply = %s", enrolled.Body.String())
	}
	if !strings.HasSuffix(strings.TrimSpace(enrolled.Body.String()), `,"account_id":"`+alpha.UserID+`"}`) {
		t.Fatalf("account_id is not the last field: %s", enrolled.Body.String())
	}
	var stored, verifier string
	var version int
	row := harness.store.Database.QueryRow("SELECT salt,verifier,version FROM server_account_passwords WHERE user_id_hash=?1", alpha.UserID)
	if err := row.Scan(&stored, &verifier, &version); err != nil {
		t.Fatal(err)
	}
	if stored != salt || verifier != passwordDigest(proof) || verifier == proof || version != 1 {
		t.Fatalf("stored credential = %s %s %d", stored, verifier, version)
	}

	status := harness.bearer(http.MethodGet, "/api/v1/account/password", session.AuthToken, alpha, "")
	passwordExpectStatus(t, "status", status, 200)
	if !strings.HasPrefix(status.Body.String(), `{"enrolled":true,"updated_at":`) {
		t.Fatalf("status = %s", status.Body.String())
	}

	for _, name := range []string{"pw_alpha", "@PW_Alpha", alpha.UserID, strings.ToUpper(alpha.UserID)} {
		if got := harness.salt(name); got != salt {
			t.Fatalf("salt for %q = %s", name, got)
		}
	}

	issued := harness.grant("PW_Alpha", proof, "pw-device-b", passwordOrigin)
	if issued.AccountID != alpha.UserID || issued.Alias != "pw_alpha" || len(issued.Grant) != 43 {
		t.Fatalf("verify reply = %#v", issued)
	}
	if issued.ExpiresAt < time.Now().Unix()+290 || issued.ExpiresAt > time.Now().Unix()+300 {
		t.Fatalf("grant expires at %d", issued.ExpiresAt)
	}
	login := harness.login(alpha, "pw-device-b", issued.Grant, "", "")
	passwordExpectStatus(t, "login with grant", login, 200)
	replay := harness.login(alpha, "pw-device-b", issued.Grant, "", "")
	passwordExpect(t, "replayed grant", replay, 401, `{"error":"invalid password grant"}`)

	logged := logs.String()
	for _, secret := range []string{proof, verifier, issued.Grant, session.AuthToken} {
		if strings.Contains(logged, secret) {
			t.Fatal("a proof, verifier, grant or token reached the log")
		}
	}
}

func TestAccountPasswordMalformedAndUnauthorized(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x23)
	salt := passwordHex(0x31, 32)
	proof := passwordHex(0x41, 64)
	operation := passwordHex(0x51, 32)
	path := "/api/v1/account/password"

	body := passwordEnrollBody(alpha, "pw-device-a", operation, "", salt, proof)
	missingUser := harness.signedRequest(alpha, path, body, "")
	missingUser.Header.Del("X-Mesh-User")
	passwordExpect(t, "enroll without user", harness.serve(missingUser), 400, `{"error":"missing X-Mesh-User"}`)
	passwordExpect(t, "enroll without challenge", harness.serve(harness.signedRequest(alpha, path, body, "")), 400, `{"error":"missing or expired challenge"}`)
	harness.challenge(alpha)
	unsigned := harness.signedRequest(alpha, path, body, "")
	unsigned.Header.Del("X-Mesh-Signature")
	passwordExpect(t, "enroll without signature", harness.serve(unsigned), 400, `{"error":"invalid signature"}`)
	short := harness.signedRequest(alpha, path, body, "")
	short.Header.Set("X-Mesh-Signature", alpha.Signature[:len(alpha.Signature)-2])
	passwordExpect(t, "enroll with short signature", harness.serve(short), 400, `{"error":"wrong signature size"}`)

	cases := []struct {
		label string
		body  string
		want  string
	}{
		{"truncated json", body[:20], `{"error":"invalid json"}`},
		{"unknown field", strings.TrimSuffix(body, "}") + `,"password":"x"}`, `{"error":"invalid json"}`},
		{"oversized", strings.TrimSuffix(body, "}") + `,"username":"` + strings.Repeat("a", 4096) + `"}`, `{"error":"invalid json"}`},
		{"client", passwordEnrollBody(alpha, "", operation, "", salt, proof), `{"error":"invalid client_id"}`},
		{"operation", passwordEnrollBody(alpha, "pw-device-a", "abc", "", salt, proof), `{"error":"invalid operation_id"}`},
		{"salt", passwordEnrollBody(alpha, "pw-device-a", operation, "", "xyz", proof), `{"error":"invalid salt"}`},
		{"proof", passwordEnrollBody(alpha, "pw-device-a", operation, "", salt, proof[:62]), `{"error":"invalid proof"}`},
	}
	for _, item := range cases {
		passwordExpect(t, "enroll "+item.label, harness.serve(harness.signedRequest(alpha, path, item.body, "")), 400, item.want)
	}
	changeCases := []struct {
		label string
		body  string
		want  string
	}{
		{"unknown field", `{"user_id_hash":"` + alpha.UserID + `","extra":true}`, `{"error":"invalid json"}`},
		{"new proof", passwordChangeBody(alpha, "pw-device-a", operation, proof, salt, "00"), `{"error":"invalid new_proof"}`},
		{"current proof", passwordChangeBody(alpha, "pw-device-a", operation, "zz", salt, proof), `{"error":"invalid proof"}`},
	}
	for _, item := range changeCases {
		request := harness.signedRequest(alpha, "/api/v1/account/password/change", item.body, "")
		passwordExpect(t, "change "+item.label, harness.serve(request), 400, item.want)
	}

	saltCases := []string{`{}`, `{"name":"pw alpha"}`, `{"name":"pw_alpha","extra":1}`, `{"name":"` + strings.Repeat("a", 33) + `"}`, `[`}
	for _, item := range saltCases {
		passwordExpect(t, "salt "+item, harness.public("/api/v1/account/password/salt", item, "203.0.113.2:1"), 400, `{"error":"invalid name"}`)
	}
	verifyCases := []struct {
		body string
		want string
	}{
		{`{"name":"pw_alpha"`, `{"error":"invalid json"}`},
		{`{"name":"pw_alpha","proof":"` + proof + `","client_id":"pw-device-a","origin":"` + passwordOrigin + `","x":1}`, `{"error":"invalid json"}`},
		{passwordVerifyBody("", proof, "pw-device-a", passwordOrigin), `{"error":"invalid name"}`},
		{passwordVerifyBody("pw_alpha", "12", "pw-device-a", passwordOrigin), `{"error":"invalid proof"}`},
		{passwordVerifyBody("pw_alpha", proof, "", passwordOrigin), `{"error":"invalid client_id"}`},
		{passwordVerifyBody("pw_alpha", proof, "pw-device-a", "https://evil.example"), `{"error":"invalid origin"}`},
		{passwordVerifyBody("pw_alpha", proof, "pw-device-a", passwordOrigin+"/path"), `{"error":"invalid origin"}`},
		{passwordVerifyBody("pw_alpha", proof, "pw-device-a", "ftp://example.com"), `{"error":"invalid origin"}`},
		{passwordVerifyBody("pw_alpha", proof, "pw-device-a", ""), `{"error":"invalid origin"}`},
	}
	for _, item := range verifyCases {
		passwordExpect(t, "verify "+item.body, harness.public("/api/v1/account/password/verify", item.body, "203.0.113.3:1"), 400, item.want)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/v1/account/password", nil)
	passwordExpect(t, "status without bearer", harness.serve(request), 401, `{"error":"bearer token required"}`)
	nobody := harness.account(0x24)
	changed := harness.change(nobody, "pw-device-a", operation, proof, salt, proof, "")
	if changed.Code == http.StatusOK {
		t.Fatalf("change for an unknown account: %s", changed.Body.String())
	}
	harness.login(alpha, "pw-device-a", "", "", "")
	passwordExpect(t, "change without password", harness.change(alpha, "pw-device-a", operation, proof, salt, proof, ""), 404, `{"error":"no password"}`)
	passwordExpect(t, "verify without password", harness.verify(alpha.UserID, proof, "pw-device-a", passwordOrigin, "203.0.113.4:1"), 401, `{"error":"invalid password"}`)
	passwordExpect(t, "verify unknown name", harness.verify("pw_nobody", proof, "pw-device-a", passwordOrigin, "203.0.113.4:1"), 401, `{"error":"invalid password"}`)
}

func TestAccountPasswordGrantBinding(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x25)
	beta := harness.account(0x26)
	proof := passwordHex(0x42, 64)
	passwordExpectStatus(t, "enroll alpha", harness.enroll(alpha, "pw-device-a", passwordHex(0x52, 32), "pw_bind_alpha", passwordHex(0x32, 32), proof, ""), 200)
	passwordExpectStatus(t, "enroll beta", harness.enroll(beta, "pw-device-b", passwordHex(0x53, 32), "", passwordHex(0x33, 32), proof, ""), 200)
	invalid := `{"error":"invalid password grant"}`

	expired := harness.grant("pw_bind_alpha", proof, "pw-device-a", passwordOrigin)
	if _, err := harness.store.Database.Exec("UPDATE server_account_password_grants SET expires_at=?1", time.Now().Unix()-1); err != nil {
		t.Fatal(err)
	}
	passwordExpect(t, "expired grant", harness.login(alpha, "pw-device-a", expired.Grant, "", ""), 401, invalid)

	otherAccount := harness.grant("pw_bind_alpha", proof, "pw-device-b", passwordOrigin)
	passwordExpect(t, "grant of another account", harness.login(beta, "pw-device-b", otherAccount.Grant, "", ""), 401, invalid)
	passwordExpect(t, "grant spent by a mismatched login", harness.login(alpha, "pw-device-b", otherAccount.Grant, "", ""), 401, invalid)

	otherClient := harness.grant("pw_bind_alpha", proof, "pw-device-a", passwordOrigin)
	passwordExpect(t, "grant of another client", harness.login(alpha, "pw-device-c", otherClient.Grant, "", ""), 401, invalid)

	otherOrigin := harness.grant(alpha.UserID, proof, "pw-device-a", passwordOrigin)
	passwordExpect(t, "grant from another origin", harness.login(alpha, "pw-device-a", otherOrigin.Grant, "", "other.example"), 401, invalid)
	base := harness.grant(alpha.UserID, proof, "pw-device-a", "http://127.0.0.1:0")
	passwordExpectStatus(t, "grant for the base origin", harness.login(alpha, "pw-device-a", base.Grant, "", "other.example"), 200)
	spelled := harness.grant(alpha.UserID, proof, "pw-device-a", "HTTP://Example.COM:80")
	passwordExpectStatus(t, "grant for a normalized origin", harness.login(alpha, "pw-device-a", spelled.Grant, "", ""), 200)

	passwordExpect(t, "malformed grant", harness.login(alpha, "pw-device-a", "short", "", ""), 401, invalid)
	passwordExpect(t, "unknown grant", harness.login(alpha, "pw-device-a", strings.Repeat("B", 43), "", ""), 401, invalid)

	forwarded := httptest.NewRequest(http.MethodPost, "/api/v1/account/password/verify", strings.NewReader(passwordVerifyBody(alpha.UserID, proof, "pw-device-a", "https://api.mesh.test")))
	forwarded.RemoteAddr = "127.0.0.1:9000"
	forwarded.Host = "api.mesh.test"
	forwarded.Header.Set("X-Forwarded-Proto", "https")
	passwordExpectStatus(t, "verify behind a loopback proxy", harness.serve(forwarded), 200)
	spoofed := httptest.NewRequest(http.MethodPost, "/api/v1/account/password/verify", strings.NewReader(passwordVerifyBody(alpha.UserID, proof, "pw-device-a", "https://api.mesh.test")))
	spoofed.RemoteAddr = "203.0.113.50:9000"
	spoofed.Host = "api.mesh.test"
	spoofed.Header.Set("X-Forwarded-Proto", "https")
	passwordExpect(t, "forwarded proto from a remote peer", harness.serve(spoofed), 400, `{"error":"invalid origin"}`)
}

func TestAccountPasswordGrantIsNotBearer(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x27)
	proof := passwordHex(0x43, 64)
	passwordExpectStatus(t, "enroll", harness.enroll(alpha, "pw-device-a", passwordHex(0x54, 32), "", passwordHex(0x34, 32), proof, ""), 200)
	issued := harness.grant(alpha.UserID, proof, "pw-device-a", passwordOrigin)
	routes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/account/password", ""},
		{http.MethodGet, "/api/v1/account/backup", ""},
		{http.MethodGet, "/api/v1/account/2fa", ""},
		{http.MethodGet, "/api/v1/account/alias?alias=pw_alpha", ""},
		{http.MethodGet, "/api/v1/account/export", ""},
		{http.MethodGet, "/api/v1/account/passkeys", ""},
		{http.MethodGet, "/api/v1/sync/diagnostics", ""},
		{http.MethodPost, "/api/v1/sync/logout", ""},
		{http.MethodPost, "/api/v1/sync", `{"user_id_hash":"` + alpha.UserID + `","client_id":"pw-device-a"}`},
	}
	for _, route := range routes {
		response := harness.bearer(route.method, route.path, issued.Grant, alpha, route.body)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s accepted a password grant: %d %s", route.method, route.path, response.Code, response.Body.String())
		}
	}
	passwordExpectStatus(t, "grant still spends on login", harness.login(alpha, "pw-device-a", issued.Grant, "", ""), 200)
}

func TestAccountPasswordTwoFactor(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x28)
	raw := bytes.Repeat([]byte{0x42}, 20)
	passwordExpectStatus(t, "first login", harness.login(alpha, "pw-device-a", "", "", ""), 200)
	gateEnableTotp(t, harness.store, alpha.UserID, raw)
	required := `{"error":"2fa_required","methods":["totp","recovery_code"]}`
	salt := passwordHex(0x35, 32)
	proof := passwordHex(0x44, 64)
	operation := passwordHex(0x55, 32)

	passwordExpect(t, "enroll without code", harness.enroll(alpha, "pw-device-a", operation, "", salt, proof, ""), 401, required)
	passwordExpect(t, "enroll with wrong code", harness.enroll(alpha, "pw-device-a", operation, "", salt, proof, "999999"), 401, `{"error":"invalid 2fa code"}`)
	code := gateHOTP(raw, uint64(time.Now().Unix()/30))
	passwordExpectStatus(t, "enroll with code", harness.enroll(alpha, "pw-device-a", operation, "", salt, proof, code), 200)

	issued := harness.grant(alpha.UserID, proof, "pw-device-a", passwordOrigin)
	passwordExpect(t, "grant login without code", harness.login(alpha, "pw-device-a", issued.Grant, "", ""), 401, required)
	passwordExpect(t, "grant login with wrong code", harness.login(alpha, "pw-device-a", issued.Grant, "999999", ""), 401, `{"error":"invalid 2fa code"}`)
	gateResetStep(t, harness.store, alpha.UserID)
	passwordExpectStatus(t, "grant survives 2fa refusals", harness.login(alpha, "pw-device-a", issued.Grant, code, ""), 200)

	newProof := passwordHex(0x45, 64)
	passwordExpect(t, "change without code", harness.change(alpha, "pw-device-a", passwordHex(0x56, 32), proof, salt, newProof, ""), 401, required)
	gateResetStep(t, harness.store, alpha.UserID)
	passwordExpectStatus(t, "change with code", harness.change(alpha, "pw-device-a", passwordHex(0x56, 32), proof, salt, newProof, code), 200)
}

func TestAccountPasswordEnrollmentRetryAndConflicts(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x29)
	salt := passwordHex(0x36, 32)
	proof := passwordHex(0x46, 64)
	operation := passwordHex(0x57, 32)

	first := harness.enroll(alpha, "pw-device-a", operation, "pw_retry", salt, proof, "")
	passwordExpectStatus(t, "enroll", first, 200)
	retry := harness.enroll(alpha, "pw-device-a", operation, "pw_retry", salt, proof, "")
	passwordExpectStatus(t, "retried enroll", retry, 200)
	if passwordToken(t, first) == passwordToken(t, retry) {
		t.Fatal("a retried enrollment reused the session")
	}
	exists := `{"error":"password exists"}`
	passwordExpect(t, "second operation", harness.enroll(alpha, "pw-device-a", passwordHex(0x58, 32), "", salt, proof, ""), 409, exists)
	passwordExpect(t, "same operation, other proof", harness.enroll(alpha, "pw-device-a", operation, "", salt, passwordHex(0x47, 64), ""), 409, exists)
	var credentials int
	if err := harness.store.Database.QueryRow("SELECT COUNT(*) FROM server_account_passwords").Scan(&credentials); err != nil || credentials != 1 {
		t.Fatalf("credentials = %d %v", credentials, err)
	}

	// The alias claim and the credential commit together.
	gamma := harness.account(0x2a)
	passwordExpectStatus(t, "enroll without username", harness.enroll(gamma, "pw-device-g", passwordHex(0x59, 32), "", salt, proof, ""), 200)
	passwordExpect(t, "claim with a refused credential", harness.enroll(gamma, "pw-device-g", passwordHex(0x5a, 32), "pw_rolled_back", salt, proof, ""), 409, exists)
	var alias any
	if err := harness.store.Database.QueryRow("SELECT alias FROM server_users WHERE user_id_hash=?1", gamma.UserID).Scan(&alias); err != nil || alias != nil {
		t.Fatalf("alias after a refused enrollment = %v %v", alias, err)
	}
	if harness.salt("pw_rolled_back") != passwordDecoy(harness.server.Cfg.TokenSecret, "pw_rolled_back") {
		t.Fatal("a refused enrollment left its username behind")
	}
}

func TestAccountPasswordUsernames(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x2b)
	beta := harness.account(0x2c)
	salt := passwordHex(0x37, 32)
	proof := passwordHex(0x48, 64)
	operation := passwordHex(0x5b, 32)
	passwordExpectStatus(t, "alpha claims", harness.enroll(alpha, "pw-device-a", operation, "pw_names", salt, proof, ""), 200)

	passwordExpect(t, "collision", harness.enroll(beta, "pw-device-b", operation, "@PW_Names", salt, proof, ""), 409, `{"error":"username taken"}`)
	passwordExpect(t, "too short", harness.enroll(beta, "pw-device-b", operation, "ab", salt, proof, ""), 400, `{"error":"invalid username"}`)
	passwordExpect(t, "bad characters", harness.enroll(beta, "pw-device-b", operation, "pw-names", salt, proof, ""), 400, `{"error":"invalid username"}`)
	harness.server.Cfg.PremiumAliasesEnabled = true
	passwordExpect(t, "premium brand", harness.enroll(beta, "pw-device-b", operation, "google", salt, proof, ""), 409, `{"error":"username premium"}`)
	passwordExpect(t, "premium four characters", harness.enroll(beta, "pw-device-b", operation, "wxyz", salt, proof, ""), 409, `{"error":"username premium"}`)
	harness.server.Cfg.PremiumAliasesEnabled = false
	free := harness.enroll(beta, "pw-device-b", operation, "wxyz", salt, proof, "")
	passwordExpectStatus(t, "four characters stay free without premium pricing", free, 200)
	if !strings.Contains(free.Body.String(), `"account_alias":"wxyz"`) {
		t.Fatalf("free claim reply = %s", free.Body.String())
	}
	passwordExpect(t, "mismatch with the current alias", harness.enroll(alpha, "pw-device-a", operation, "pw_other", salt, proof, ""), 409, `{"error":"username mismatch"}`)
	passwordExpectStatus(t, "current alias in another spelling", harness.enroll(alpha, "pw-device-a", operation, "@PW_NAMES", salt, proof, ""), 200)

	delta := harness.account(0x2d)
	token := passwordToken(t, harness.login(delta, "pw-device-d", "", "", ""))
	passwordExpectStatus(t, "alias set", harness.bearer(http.MethodPost, "/api/v1/account/alias", token, delta, `{"alias":"pw_kept"}`), 200)
	kept := harness.enroll(delta, "pw-device-d", operation, "", salt, proof, "")
	passwordExpectStatus(t, "empty username keeps the alias", kept, 200)
	if !strings.Contains(kept.Body.String(), `"account_alias":"pw_kept"`) {
		t.Fatalf("kept alias reply = %s", kept.Body.String())
	}
}

func TestAccountPasswordRenameAndDecoys(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x2e)
	salt := passwordHex(0x38, 32)
	proof := passwordHex(0x49, 64)
	enrolled := harness.enroll(alpha, "pw-device-a", passwordHex(0x5c, 32), "pw_before", salt, proof, "")
	passwordExpectStatus(t, "enroll", enrolled, 200)
	token := passwordToken(t, enrolled)
	secret := harness.server.Cfg.TokenSecret

	unknown := harness.salt("pw_unknown")
	if unknown != passwordDecoy(secret, "pw_unknown") || harness.salt("@PW_Unknown") != unknown {
		t.Fatal("unknown-name decoy is not the keyed digest of the canonical name")
	}
	plain := harness.account(0x2f)
	plainToken := passwordToken(t, harness.login(plain, "pw-device-p", "", "", ""))
	passwordExpectStatus(t, "plain alias", harness.bearer(http.MethodPost, "/api/v1/account/alias", plainToken, plain, `{"alias":"pw_plain"}`), 200)
	decoy := passwordDecoy(secret, plain.UserID)
	if harness.salt("pw_plain") != decoy || harness.salt(plain.UserID) != decoy {
		t.Fatal("an account without a password must answer one decoy for its alias and its ID")
	}

	passwordExpectStatus(t, "rename", harness.bearer(http.MethodPost, "/api/v1/account/alias", token, alpha, `{"alias":"pw_after"}`), 200)
	if harness.salt("pw_before") != passwordDecoy(secret, "pw_before") {
		t.Fatal("the old alias still resolves after a rename")
	}
	if harness.salt("pw_after") != salt {
		t.Fatal("the new alias does not resolve")
	}
	passwordExpect(t, "old alias", harness.verify("pw_before", proof, "pw-device-a", passwordOrigin, "203.0.113.30:1"), 401, `{"error":"invalid password"}`)
	renamed := harness.grant("pw_after", proof, "pw-device-a", passwordOrigin)
	if renamed.Alias != "pw_after" {
		t.Fatalf("alias after rename = %q", renamed.Alias)
	}
	harness.grant(alpha.UserID, proof, "pw-device-a", passwordOrigin)
}

func TestAccountPasswordChangeRevokesOtherSessions(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x30)
	oldSalt := passwordHex(0x39, 32)
	oldProof := passwordHex(0x4a, 64)
	newSalt := passwordHex(0x3a, 32)
	newProof := passwordHex(0x4b, 64)
	operation := passwordHex(0x5d, 32)

	enrolled := harness.enroll(alpha, "pw-device-a", passwordHex(0x5e, 32), "", oldSalt, oldProof, "")
	passwordExpectStatus(t, "enroll", enrolled, 200)
	callerEnrolled := passwordToken(t, enrolled)
	other := passwordToken(t, harness.login(alpha, "pw-device-b", "", "", ""))
	caller := passwordToken(t, harness.login(alpha, "pw-device-a", "", "", ""))
	outstanding := harness.grant(alpha.UserID, oldProof, "pw-device-a", passwordOrigin)

	passwordExpect(t, "wrong current password", harness.change(alpha, "pw-device-a", operation, passwordHex(0x4c, 64), newSalt, newProof, ""), 401, `{"error":"invalid password"}`)
	passwordExpect(t, "change", harness.change(alpha, "pw-device-a", operation, oldProof, newSalt, newProof, ""), 200, `{"status":"ok"}`)
	passwordExpect(t, "retried change", harness.change(alpha, "pw-device-a", operation, oldProof, newSalt, newProof, ""), 200, `{"status":"ok"}`)
	passwordExpect(t, "stale proof under a new operation", harness.change(alpha, "pw-device-a", passwordHex(0x5f, 32), oldProof, newSalt, newProof, ""), 401, `{"error":"invalid password"}`)

	passwordExpect(t, "other installation", harness.bearer(http.MethodGet, "/api/v1/account/password", other, alpha, ""), 401, `{"error":"invalid bearer token"}`)
	for label, token := range map[string]string{"enrollment session": callerEnrolled, "caller session": caller} {
		passwordExpectStatus(t, label, harness.bearer(http.MethodGet, "/api/v1/account/password", token, alpha, ""), 200)
	}
	passwordExpect(t, "grant issued before the change", harness.login(alpha, "pw-device-a", outstanding.Grant, "", ""), 401, `{"error":"invalid password grant"}`)

	if harness.salt(alpha.UserID) != newSalt {
		t.Fatal("salt was not replaced")
	}
	passwordExpect(t, "old password", harness.verify(alpha.UserID, oldProof, "pw-device-a", passwordOrigin, "203.0.113.40:1"), 401, `{"error":"invalid password"}`)
	fresh := harness.grant(alpha.UserID, newProof, "pw-device-c", passwordOrigin)
	passwordExpectStatus(t, "new password signs in", harness.login(alpha, "pw-device-c", fresh.Grant, "", ""), 200)
}

func TestAccountPasswordThrottle(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x31)
	salt := passwordHex(0x3b, 32)
	proof := passwordHex(0x4d, 64)
	wrong := passwordHex(0x4e, 64)
	passwordExpectStatus(t, "enroll", harness.enroll(alpha, "pw-device-a", passwordHex(0x60, 32), "pw_locked", salt, proof, ""), 200)
	limited := `{"error":"rate limit exceeded"}`

	for attempt := 0; attempt < 5; attempt++ {
		address := fmt.Sprintf("203.0.113.%d:1", 100+attempt)
		passwordExpect(t, "wrong verify", harness.verify("pw_locked", wrong, "pw-device-a", passwordOrigin, address), 401, `{"error":"invalid password"}`)
	}
	for attempt := 0; attempt < 5; attempt++ {
		operation := passwordHex(byte(0x61+attempt), 32)
		passwordExpect(t, "wrong change", harness.change(alpha, "pw-device-a", operation, wrong, salt, proof, ""), 401, `{"error":"invalid password"}`)
	}
	passwordExpect(t, "locked verify", harness.verify(alpha.UserID, proof, "pw-device-a", passwordOrigin, "203.0.113.120:1"), 429, limited)
	passwordExpect(t, "locked change", harness.change(alpha, "pw-device-a", passwordHex(0x70, 32), proof, salt, proof, ""), 429, limited)

	if _, err := harness.store.Database.Exec("UPDATE server_account_password_failures SET window_started=window_started-?1", passwordFailureWindowSeconds); err != nil {
		t.Fatal(err)
	}
	harness.grant("pw_locked", proof, "pw-device-a", passwordOrigin)

	for attempt := 0; attempt < 10; attempt++ {
		address := fmt.Sprintf("203.0.113.%d:1", 130+attempt)
		passwordExpect(t, "unknown name", harness.verify("pw_absent", wrong, "pw-device-a", passwordOrigin, address), 401, `{"error":"invalid password"}`)
	}
	passwordExpect(t, "unknown name locks like a real one", harness.verify("pw_absent", wrong, "pw-device-a", passwordOrigin, "203.0.113.150:1"), 429, limited)

	for attempt := 0; attempt < 20; attempt++ {
		name := fmt.Sprintf("pw_spray_%02d", attempt)
		passwordExpectStatus(t, "spray", harness.verify(name, wrong, "pw-device-a", passwordOrigin, "203.0.113.200:1"), 401)
	}
	passwordExpect(t, "address limit", harness.verify("pw_spray_99", wrong, "pw-device-a", passwordOrigin, "203.0.113.200:1"), 429, limited)
}

func TestAccountPasswordFollowsAccountHold(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x32)
	salt := passwordHex(0x3c, 32)
	proof := passwordHex(0x4f, 64)
	passwordExpectStatus(t, "enroll", harness.enroll(alpha, "pw-device-a", passwordHex(0x71, 32), "pw_held", salt, proof, ""), 200)
	harness.challenge(alpha)
	deleted := harness.serve(harness.signedRequest(alpha, "/api/v1/account/delete", `{"user_id_hash":"`+alpha.UserID+`"}`, ""))
	passwordExpect(t, "delete", deleted, 200, `{"status":"deleted"}`)
	if harness.salt(alpha.UserID) == salt {
		t.Fatal("a held account still answers its salt")
	}
	passwordExpect(t, "verify while held", harness.verify(alpha.UserID, proof, "pw-device-a", passwordOrigin, "203.0.113.60:1"), 401, `{"error":"invalid password"}`)
	restored := `{"user_id_hash":"` + alpha.UserID + `","client_id":"pw-device-a","public_key":"` + alpha.PublicKey + `","restore":true}`
	harness.challenge(alpha)
	passwordExpectStatus(t, "restore login", harness.serve(harness.signedRequest(alpha, "/api/v1/sync/login", restored, "")), 200)
	if harness.salt("pw_held") != salt {
		t.Fatal("restoring the account did not restore its password")
	}
	harness.grant("pw_held", proof, "pw-device-a", passwordOrigin)
}

func TestPasswordEnrollRefusesADeletedAccountOnHold(t *testing.T) {
	harness := newPasswordHarness(t)
	alpha := harness.account(0x61)
	enroll := func(operation byte) *httptest.ResponseRecorder {
		return harness.enroll(alpha, "client-a", passwordHex(operation, 32), "alpha", passwordHex(0x11, 32), passwordHex(0x21, 64), "")
	}
	if response := enroll(1); response.Code != http.StatusOK {
		t.Fatalf("enroll: %d %s", response.Code, response.Body.String())
	}
	deleted := harness.signed(alpha, "/api/v1/account/delete", `{"user_id_hash":"`+alpha.UserID+`"}`, "")
	if deleted.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body.String())
	}
	refused := enroll(2)
	if refused.Code != http.StatusForbidden || !strings.Contains(refused.Body.String(), `"error":"account deleted"`) {
		t.Fatalf("enroll during the hold: %d %s", refused.Code, refused.Body.String())
	}
	if holdCount(t, harness.store.Database, "SELECT COUNT(*) FROM server_users") != 0 {
		t.Fatal("setting a password started the deleted account again")
	}
}
