package server

// Golden wire transcript for the account routes that the password credential
// must leave untouched: challenge, login (restore, 2FA, rate limits), logout,
// account-backup and passkey copies, Google lookup, server copies, alias
// quotes and purchases, node capabilities, and the password paths that an
// old node does not register. Every reply must match
// testdata/account_wire_golden.json byte for byte after volatile values
// (nonces, bearer tokens, clocks, TOTP codes) are checked and replaced by
// placeholders. Set MESH_WRITE_ACCOUNT_WIRE_GOLDEN=1 only to record the
// transcript of a deliberate wire change.

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/wire"
)

const accountWireGoldenPath = "../../testdata/account_wire_golden.json"

type accountWireExchange struct {
	Name           string            `json:"name"`
	Request        string            `json:"request"`
	RequestHeaders map[string]string `json:"request_headers,omitempty"`
	RequestBody    string            `json:"request_body,omitempty"`
	Signed         string            `json:"signed,omitempty"`
	Status         int               `json:"status"`
	Headers        map[string]string `json:"headers"`
	Body           string            `json:"body"`
}

type accountWireActor struct {
	Label     string
	UserID    string
	PublicKey string
	Signature string
	Address   string
}

type accountWireCall struct {
	Name    string
	Actor   *accountWireActor
	Method  string
	Path    string
	Headers map[string]string
	Body    string
	Mask    map[string]string
	Signed  bool
	Quiet   bool
}

type accountWireRecorder struct {
	t         *testing.T
	server    *Server
	store     *Store
	verifier  *recordingVerifier
	handler   http.Handler
	started   int64
	literals  map[string]string
	exchanges []accountWireExchange
}

var accountWireClockFields = regexp.MustCompile(`"(server_time|updated_at|held_until|created_at|expires_at)":([0-9]+)`)
var accountWireNonceField = regexp.MustCompile(`"nonce":"([0-9a-f]{64})"`)
var accountWireTokenField = regexp.MustCompile(`"auth_token":"([^"]*)"`)
var accountWireRetryField = regexp.MustCompile(`"retry_after":([0-9]+)`)
var accountWireSignedNonce = regexp.MustCompile(`[0-9a-f]{64}\n$`)

func newAccountWireRecorder(t *testing.T) *accountWireRecorder {
	t.Helper()
	server, store, verifier := testServer(t)
	recorder := &accountWireRecorder{
		t:        t,
		server:   server,
		store:    store,
		verifier: verifier,
		handler:  server.Routes(),
		started:  time.Now().Unix(),
		literals: map[string]string{},
	}
	// A fixed node secret makes account-backup decoy salts reproducible.
	secret := bytes.Repeat([]byte{0x5a}, 32)
	if _, err := store.Database.Exec("INSERT INTO server_account_backup_secret(id,secret) VALUES(1,?1)", secret); err != nil {
		t.Fatal(err)
	}
	return recorder
}

func (recorder *accountWireRecorder) actor(label string, seed byte, address string) *accountWireActor {
	userID, publicKey, signature := gateIdentity(recorder.t, seed)
	recorder.literals[publicKey] = "<public key " + label + ">"
	return &accountWireActor{Label: label, UserID: userID, PublicKey: publicKey, Signature: signature, Address: address}
}

func (recorder *accountWireRecorder) checkClock(field string, text string) {
	value, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		recorder.t.Fatalf("%s is not an integer: %q", field, text)
	}
	now := time.Now().Unix()
	if value < recorder.started-5 || value > now+31*86400 {
		recorder.t.Fatalf("%s=%d is outside the test clock window", field, value)
	}
}

func (recorder *accountWireRecorder) normalize(text string) string {
	keys := make([]string, 0, len(recorder.literals))
	for key := range recorder.literals {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(left, right int) bool {
		return len(keys[left]) > len(keys[right])
	})
	for _, key := range keys {
		text = strings.ReplaceAll(text, key, recorder.literals[key])
	}
	text = accountWireTokenField.ReplaceAllStringFunc(text, func(match string) string {
		token := accountWireTokenField.FindStringSubmatch(match)[1]
		verified := authn.TokenVerifyAuthToken(recorder.server.Cfg.TokenSecret, token, time.Now().Unix())
		if verified.Error != "" {
			recorder.t.Fatalf("reply carried an invalid bearer token: %s", verified.Error)
		}
		return `"auth_token":"<auth_token>"`
	})
	text = accountWireNonceField.ReplaceAllString(text, `"nonce":"<nonce>"`)
	text = accountWireClockFields.ReplaceAllStringFunc(text, func(match string) string {
		parts := accountWireClockFields.FindStringSubmatch(match)
		if parts[2] == "0" {
			return match
		}
		recorder.checkClock(parts[1], parts[2])
		return `"` + parts[1] + `":<unix>`
	})
	text = accountWireRetryField.ReplaceAllStringFunc(text, func(match string) string {
		seconds, _ := strconv.Atoi(accountWireRetryField.FindStringSubmatch(match)[1])
		if seconds < 55 || seconds > 60 {
			recorder.t.Fatalf("retry_after=%d is not the first one-minute lock", seconds)
		}
		return `"retry_after":<first lock>`
	})
	return text
}

func accountWireMask(text string, mask map[string]string) string {
	for secret, placeholder := range mask {
		text = strings.ReplaceAll(text, secret, placeholder)
	}
	return text
}

func (recorder *accountWireRecorder) requestHeader(name string, value string) string {
	if name == "Authorization" {
		bearer := strings.TrimPrefix(value, "Bearer ")
		inspected := authn.TokenInspectAuthToken(recorder.server.Cfg.TokenSecret, bearer)
		if inspected.Error == "" {
			return "Bearer <auth_token>"
		}
		return value
	}
	if name == "X-Mesh-Signature" {
		if len(value) == 2*wire.MLDSA44SignatureSize {
			return "<signature>"
		}
		return fmt.Sprintf("<signature of %d hex digits>", len(value))
	}
	return recorder.normalize(value)
}

func (recorder *accountWireRecorder) replyHeaders(header http.Header) map[string]string {
	result := map[string]string{}
	for name, values := range header {
		joined := strings.Join(values, ", ")
		if name == "Retry-After" {
			seconds, _ := strconv.Atoi(joined)
			if seconds >= 55 && seconds <= 60 {
				joined = "<first lock>"
			}
		}
		result[name] = joined
	}
	return result
}

func (recorder *accountWireRecorder) send(call accountWireCall) *httptest.ResponseRecorder {
	recorder.t.Helper()
	request := httptest.NewRequest(call.Method, call.Path, strings.NewReader(call.Body))
	if call.Body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if call.Actor != nil {
		request.RemoteAddr = call.Actor.Address
	}
	for name, value := range call.Headers {
		request.Header.Set(name, value)
	}
	recorder.verifier.message = recorder.verifier.message[:0]
	response := httptest.NewRecorder()
	recorder.handler.ServeHTTP(response, request)
	if call.Quiet {
		return response
	}
	exchange := accountWireExchange{
		Name:        call.Name,
		Request:     call.Method + " " + recorder.normalize(call.Path),
		RequestBody: recorder.normalize(accountWireMask(call.Body, call.Mask)),
		Status:      response.Code,
		Headers:     recorder.replyHeaders(response.Header()),
		Body:        recorder.normalize(response.Body.String()),
	}
	if len(call.Headers) > 0 {
		exchange.RequestHeaders = map[string]string{}
		for name, value := range call.Headers {
			exchange.RequestHeaders[name] = recorder.requestHeader(name, accountWireMask(value, call.Mask))
		}
	}
	if call.Signed {
		signed := string(recorder.verifier.message)
		if signed == "" {
			recorder.t.Fatalf("%s: the node verified no signed message", call.Name)
		}
		bodyDigest := sha256.Sum256([]byte(call.Body))
		bodyHex := hex.EncodeToString(bodyDigest[:])
		if !strings.Contains(signed, "\n"+bodyHex+"\n") {
			recorder.t.Fatalf("%s: signed message does not carry the body digest", call.Name)
		}
		signed = strings.Replace(signed, "\n"+bodyHex+"\n", "\n<sha256 of request body>\n", 1)
		exchange.Signed = accountWireSignedNonce.ReplaceAllString(signed, "<nonce>\n")
	}
	recorder.exchanges = append(recorder.exchanges, exchange)
	return response
}

func (recorder *accountWireRecorder) challenge(actor *accountWireActor) {
	recorder.t.Helper()
	response := recorder.send(accountWireCall{
		Actor:  actor,
		Method: http.MethodGet,
		Path:   "/api/v1/sync/challenge?user_id=" + actor.UserID,
		Quiet:  true,
	})
	if response.Code != http.StatusOK {
		recorder.t.Fatalf("challenge for %s: %d %s", actor.Label, response.Code, response.Body.String())
	}
}

func (recorder *accountWireRecorder) signedHeaders(actor *accountWireActor, twoFactor string) map[string]string {
	headers := map[string]string{
		"X-Mesh-User":      actor.UserID,
		"X-Mesh-Signature": actor.Signature,
	}
	if twoFactor != "" {
		headers["X-Mesh-2FA"] = twoFactor
	}
	return headers
}

func (recorder *accountWireRecorder) login(name string, actor *accountWireActor, twoFactor string, extra string) *httptest.ResponseRecorder {
	recorder.t.Helper()
	return recorder.loginMasked(name, actor, twoFactor, extra, "")
}

// loginMasked records code as <totp> in this request only, so a six-digit code
// never rewrites digits elsewhere in the transcript.
func (recorder *accountWireRecorder) loginMasked(name string, actor *accountWireActor, twoFactor string, extra string, code string) *httptest.ResponseRecorder {
	recorder.t.Helper()
	mask := map[string]string{}
	if code != "" {
		mask[code] = "<totp>"
	}
	recorder.challenge(actor)
	body := `{"user_id_hash":"` + actor.UserID + `","client_id":"wire-client-` + actor.Label + `","public_key":"` + actor.PublicKey + `"` + extra + `}`
	return recorder.send(accountWireCall{
		Name:    name,
		Actor:   actor,
		Method:  http.MethodPost,
		Path:    "/api/v1/sync/login",
		Headers: recorder.signedHeaders(actor, twoFactor),
		Body:    body,
		Mask:    mask,
		Signed:  true,
		Quiet:   name == "",
	})
}

func (recorder *accountWireRecorder) token(response *httptest.ResponseRecorder) string {
	recorder.t.Helper()
	var reply protocol.LoginResponse
	if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil || reply.AuthToken == "" {
		recorder.t.Fatalf("login reply has no token: %d %s", response.Code, response.Body.String())
	}
	return reply.AuthToken
}

func (recorder *accountWireRecorder) bearer(name string, actor *accountWireActor, token string, method string, path string, body string) *httptest.ResponseRecorder {
	recorder.t.Helper()
	headers := map[string]string{
		"Authorization": "Bearer " + token,
		"X-Mesh-User":   actor.UserID,
	}
	return recorder.send(accountWireCall{Name: name, Actor: actor, Method: method, Path: path, Headers: headers, Body: body, Quiet: name == ""})
}

func (recorder *accountWireRecorder) public(name string, actor *accountWireActor, method string, path string, body string) *httptest.ResponseRecorder {
	recorder.t.Helper()
	return recorder.send(accountWireCall{Name: name, Actor: actor, Method: method, Path: path, Body: body})
}

func accountWireTotp(raw []byte) string {
	return gateHOTP(raw, uint64(time.Now().Unix()/30))
}

func accountWireSyncScript(recorder *accountWireRecorder) {
	t := recorder.t
	alpha := recorder.actor("alpha", 0x51, "192.0.2.51:4000")
	gamma := recorder.actor("gamma", 0x53, "192.0.2.53:4000")
	delta := recorder.actor("delta", 0x54, "192.0.2.54:4000")
	epsilon := recorder.actor("epsilon", 0x55, "192.0.2.55:4000")
	zeta := recorder.actor("zeta", 0x56, "192.0.2.56:4000")

	recorder.send(accountWireCall{Name: "challenge", Actor: alpha, Method: http.MethodGet, Path: "/api/v1/sync/challenge?user_id=" + alpha.UserID})
	recorder.send(accountWireCall{Name: "challenge invalid user", Actor: alpha, Method: http.MethodGet, Path: "/api/v1/sync/challenge?user_id=nothex"})

	first := recorder.login("login registers account", alpha, "", "")
	alphaToken := recorder.token(first)
	recorder.challenge(alpha)
	recorder.send(accountWireCall{Name: "login invalid json", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/login", Headers: recorder.signedHeaders(alpha, ""), Body: `{"user_id_hash":`})
	recorder.send(accountWireCall{Name: "login invalid client", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/login", Headers: recorder.signedHeaders(alpha, ""), Body: `{"user_id_hash":"` + alpha.UserID + `","client_id":"","public_key":"` + alpha.PublicKey + `"}`})
	recorder.send(accountWireCall{Name: "login missing signature", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/login", Headers: map[string]string{"X-Mesh-User": alpha.UserID}, Body: `{"user_id_hash":"` + alpha.UserID + `","client_id":"wire-client-alpha","public_key":"` + alpha.PublicKey + `"}`})
	shortSignature := recorder.signedHeaders(alpha, "")
	shortSignature["X-Mesh-Signature"] = alpha.Signature[:len(alpha.Signature)-2]
	recorder.send(accountWireCall{Name: "login short signature", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/login", Headers: shortSignature, Body: `{"user_id_hash":"` + alpha.UserID + `","client_id":"wire-client-alpha","public_key":"` + alpha.PublicKey + `"}`})
	recorder.send(accountWireCall{Name: "login with the challenge rejected requests left", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/login", Headers: recorder.signedHeaders(alpha, ""), Body: `{"user_id_hash":"` + alpha.UserID + `","client_id":"wire-client-alpha","public_key":"` + alpha.PublicKey + `"}`, Signed: true})
	recorder.send(accountWireCall{Name: "login with the challenge fetched first", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/login", Headers: recorder.signedHeaders(alpha, ""), Body: `{"user_id_hash":"` + alpha.UserID + `","client_id":"wire-client-alpha","public_key":"` + alpha.PublicKey + `"}`, Signed: true})
	recorder.send(accountWireCall{Name: "login without outstanding challenge", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/login", Headers: recorder.signedHeaders(alpha, ""), Body: `{"user_id_hash":"` + alpha.UserID + `","client_id":"wire-client-alpha","public_key":"` + alpha.PublicKey + `"}`})

	recorder.bearer("alias set", alpha, alphaToken, http.MethodPost, "/api/v1/account/alias", `{"user_id_hash":"`+alpha.UserID+`","alias":"Wire_Alpha"}`)
	recorder.login("login returns alias", alpha, "", "")
	recorder.login("login restore without hold", alpha, "", `,"restore":true`)

	second := recorder.token(recorder.login("", alpha, "", ""))
	logoutHeaders := map[string]string{"Authorization": "Bearer " + second, "X-Mesh-User": alpha.UserID}
	recorder.send(accountWireCall{Name: "logout", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/logout", Headers: logoutHeaders})
	recorder.send(accountWireCall{Name: "logout again", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/logout", Headers: logoutHeaders})
	recorder.send(accountWireCall{Name: "logout without bearer", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/logout"})
	mismatched := map[string]string{"Authorization": "Bearer " + alphaToken, "X-Mesh-User": gamma.UserID}
	recorder.send(accountWireCall{Name: "logout user mismatch", Actor: alpha, Method: http.MethodPost, Path: "/api/v1/sync/logout", Headers: mismatched})

	raw := bytes.Repeat([]byte{0x42}, 20)
	recorder.login("", gamma, "", "")
	gateEnableTotp(t, recorder.store, gamma.UserID, raw)
	recorder.login("login 2fa required", gamma, "", "")
	recorder.login("login invalid 2fa body code", gamma, "", `,"totp_code":"999999"`)
	code := accountWireTotp(raw)
	recorder.loginMasked("login 2fa header code", gamma, code, "", code)
	gateResetStep(t, recorder.store, gamma.UserID)
	code = accountWireTotp(raw)
	recorder.loginMasked("login 2fa totp_code", gamma, "", `,"totp_code":"`+code+`"`, code)
	gateResetStep(t, recorder.store, gamma.UserID)
	code = accountWireTotp(raw)
	recorder.loginMasked("login 2fa two_factor_code", gamma, "", `,"two_factor_code":"`+code+`"`, code)
	canonical := "A1B2C3D4E5F60718"
	digest := sha256.Sum256([]byte("mesh-2fa-recovery-v1\n" + gamma.UserID + "\n" + canonical))
	if _, err := recorder.store.Database.Exec("INSERT INTO server_account_2fa_recovery(user_id_hash, code_hash, used_at) VALUES(?1, ?2, 0)", gamma.UserID, hex.EncodeToString(digest[:])); err != nil {
		t.Fatal(err)
	}
	recorder.login("login 2fa recovery_code", gamma, "", `,"recovery_code":"a1b2-c3d4 e5f6-0718"`)
	recorder.login("login 2fa recovery reuse", gamma, "", `,"recovery_code":"`+canonical+`"`)

	recorder.login("", delta, "", "")
	gateEnableTotp(t, recorder.store, delta.UserID, raw)
	for attempt := 1; attempt <= 9; attempt++ {
		recorder.login("", delta, "", `,"totp_code":"999999"`)
	}
	recorder.login("login 2fa tenth failure", delta, "", `,"totp_code":"999999"`)
	recorder.login("login 2fa rate limit", delta, "", `,"totp_code":"999999"`)

	for attempt := 1; attempt <= 20; attempt++ {
		recorder.login("", epsilon, "", "")
	}
	recorder.send(accountWireCall{Name: "challenge rate limit", Actor: epsilon, Method: http.MethodGet, Path: "/api/v1/sync/challenge?user_id=" + epsilon.UserID})
	recorder.send(accountWireCall{Name: "login rate limit", Actor: epsilon, Method: http.MethodPost, Path: "/api/v1/sync/login", Headers: recorder.signedHeaders(epsilon, ""), Body: `{"user_id_hash":"` + epsilon.UserID + `","client_id":"wire-client-epsilon","public_key":"` + epsilon.PublicKey + `"}`})

	recorder.login("", zeta, "", "")
	recorder.challenge(zeta)
	recorder.send(accountWireCall{Name: "account delete", Actor: zeta, Method: http.MethodPost, Path: "/api/v1/account/delete", Headers: recorder.signedHeaders(zeta, ""), Body: `{"user_id_hash":"` + zeta.UserID + `"}`, Signed: true})
	recorder.login("login held account without restore", zeta, "", "")
	recorder.challenge(zeta)
	recorder.send(accountWireCall{Name: "account delete again", Actor: zeta, Method: http.MethodPost, Path: "/api/v1/account/delete", Headers: recorder.signedHeaders(zeta, ""), Body: `{"user_id_hash":"` + zeta.UserID + `"}`, Signed: true})
	recorder.login("login held account with restore", zeta, "", `,"restore":true`)
}

func accountWireBackupScript(recorder *accountWireRecorder) {
	alpha := recorder.actor("alpha", 0x51, "192.0.2.61:4000")
	beta := recorder.actor("beta", 0x52, "192.0.2.62:4000")
	alphaToken := recorder.token(recorder.login("", alpha, "", ""))
	recorder.bearer("", alpha, alphaToken, http.MethodPost, "/api/v1/account/alias", `{"alias":"wire_alpha"}`)
	betaToken := recorder.token(recorder.login("", beta, "", ""))

	salt := strings.Repeat("1", 32)
	proof := strings.Repeat("2", 64)
	proofBytes, _ := hex.DecodeString(proof)
	verifierDigest := sha256.Sum256(proofBytes)
	verifier := hex.EncodeToString(verifierDigest[:])
	seal := authn.BackupSealPrefix + salt + "\nnonce=" + strings.Repeat("3", 24) + "\nciphertext=" + strings.Repeat("4", 40)
	stored, _ := json.Marshal(map[string]string{"backup": seal, "salt": salt, "verifier": verifier})

	recorder.bearer("backup status empty", alpha, alphaToken, http.MethodGet, "/api/v1/account/backup", "")
	recorder.bearer("backup store", alpha, alphaToken, http.MethodPost, "/api/v1/account/backup", string(stored))
	recorder.bearer("backup store invalid", alpha, alphaToken, http.MethodPost, "/api/v1/account/backup", `{"backup":"x","salt":"00","verifier":"00"}`)
	recorder.bearer("backup status stored", alpha, alphaToken, http.MethodGet, "/api/v1/account/backup", "")
	recorder.public("backup status without bearer", alpha, http.MethodGet, "/api/v1/account/backup", "")

	recorder.public("backup salt by alias", alpha, http.MethodPost, "/api/v1/account-backup/salt", `{"account":"@Wire_Alpha"}`)
	recorder.public("backup salt by account id", alpha, http.MethodPost, "/api/v1/account-backup/salt", `{"account":"`+alpha.UserID+`"}`)
	recorder.public("backup salt unknown", alpha, http.MethodPost, "/api/v1/account-backup/salt", `{"account":"wire_nobody"}`)
	recorder.public("backup salt unknown again", alpha, http.MethodPost, "/api/v1/account-backup/salt", `{"account":"wire_nobody"}`)
	recorder.public("backup salt account without copy", beta, http.MethodPost, "/api/v1/account-backup/salt", `{"account":"`+beta.UserID+`"}`)
	recorder.public("backup salt invalid", alpha, http.MethodPost, "/api/v1/account-backup/salt", `{"account":""}`)
	recorder.public("backup salt unknown field", alpha, http.MethodPost, "/api/v1/account-backup/salt", `{"account":"wire_alpha","extra":1}`)

	recorder.public("backup open", alpha, http.MethodPost, "/api/v1/account-backup/open", `{"account":"wire_alpha","proof":"`+proof+`"}`)
	recorder.public("backup open invalid proof", alpha, http.MethodPost, "/api/v1/account-backup/open", `{"account":"wire_alpha","proof":"12"}`)
	wrong := strings.Repeat("9", 64)
	for attempt := 1; attempt <= 4; attempt++ {
		recorder.public("backup open wrong proof "+strconv.Itoa(attempt), alpha, http.MethodPost, "/api/v1/account-backup/open", `{"account":"wire_alpha","proof":"`+wrong+`"}`)
	}
	recorder.public("backup open fifth wrong proof locks", alpha, http.MethodPost, "/api/v1/account-backup/open", `{"account":"wire_alpha","proof":"`+wrong+`"}`)
	recorder.public("backup open while locked", alpha, http.MethodPost, "/api/v1/account-backup/open", `{"account":"wire_alpha","proof":"`+proof+`"}`)
	recorder.public("backup open unknown name", beta, http.MethodPost, "/api/v1/account-backup/open", `{"account":"wire_nobody","proof":"`+proof+`"}`)

	credential := strings.Repeat("c", 64)
	wrapper := authn.PasskeyWrapperPrefix + credential + "\nsealed-copy"
	passkey, _ := json.Marshal(map[string]string{"credential": credential, "label": "Wire key", "verifier": verifier, "wrapper": wrapper})
	recorder.bearer("passkey store", alpha, alphaToken, http.MethodPost, "/api/v1/account/passkeys", string(passkey))
	recorder.bearer("passkey list", alpha, alphaToken, http.MethodGet, "/api/v1/account/passkeys", "")
	recorder.public("passkey open", beta, http.MethodPost, "/api/v1/account-backup/passkey/open", `{"account":"`+alpha.UserID+`","credential":"`+credential+`","proof":"`+proof+`"}`)
	recorder.public("passkey open wrong proof", beta, http.MethodPost, "/api/v1/account-backup/passkey/open", `{"account":"`+alpha.UserID+`","credential":"`+credential+`","proof":"`+wrong+`"}`)
	recorder.public("passkey open invalid", beta, http.MethodPost, "/api/v1/account-backup/passkey/open", `{"account":"x","credential":"","proof":""}`)
	recorder.bearer("passkey remove", alpha, alphaToken, http.MethodPost, "/api/v1/account/passkeys/remove", `{"credential":"`+credential+`"}`)

	recorder.public("sign-in methods", beta, http.MethodGet, "/api/v1/account-backup/methods", "")
	recorder.public("google lookup unconfigured", beta, http.MethodPost, "/api/v1/account-backup/google", `{"id_token":"wire"}`)

	recorder.bearer("alias rename", alpha, alphaToken, http.MethodPost, "/api/v1/account/alias", `{"alias":"wire_alpha_two"}`)
	recorder.public("backup salt old alias after rename", beta, http.MethodPost, "/api/v1/account-backup/salt", `{"account":"wire_alpha"}`)
	recorder.public("backup salt new alias after rename", beta, http.MethodPost, "/api/v1/account-backup/salt", `{"account":"wire_alpha_two"}`)

	recorder.bearer("backup delete", alpha, alphaToken, http.MethodDelete, "/api/v1/account/backup", "")
	recorder.bearer("backup delete again", alpha, alphaToken, http.MethodDelete, "/api/v1/account/backup", "")
	recorder.bearer("backup status after delete", beta, betaToken, http.MethodGet, "/api/v1/account/backup", "")
}

func accountWireAliasScript(recorder *accountWireRecorder) {
	alpha := recorder.actor("alpha", 0x51, "192.0.2.71:4000")
	beta := recorder.actor("beta", 0x52, "192.0.2.72:4000")
	alphaToken := recorder.token(recorder.login("", alpha, "", ""))
	betaToken := recorder.token(recorder.login("", beta, "", ""))

	recorder.bearer("alias quote free", beta, betaToken, http.MethodGet, "/api/v1/account/alias?alias=Wire_Beta", "")
	recorder.bearer("alias quote owned", alpha, alphaToken, http.MethodGet, "/api/v1/account/alias?alias=wire_alpha_two", "")
	recorder.bearer("alias quote taken", beta, betaToken, http.MethodGet, "/api/v1/account/alias?alias=wire_alpha_two", "")
	recorder.bearer("alias quote invalid", beta, betaToken, http.MethodGet, "/api/v1/account/alias?alias=ab", "")
	recorder.public("alias quote without bearer", beta, http.MethodGet, "/api/v1/account/alias?alias=wire_beta", "")
	recorder.bearer("alias claim taken", beta, betaToken, http.MethodPost, "/api/v1/account/alias", `{"alias":"wire_alpha_two"}`)
	recorder.bearer("alias claim invalid", beta, betaToken, http.MethodPost, "/api/v1/account/alias", `{"alias":"ab"}`)
	recorder.bearer("alias claim premium name while free", beta, betaToken, http.MethodPost, "/api/v1/account/alias", `{"alias":"zeta"}`)
	recorder.bearer("alias purchase free", beta, betaToken, http.MethodPost, "/api/v1/account/alias/purchase", `{"alias":"wire_beta","price_units":0,"request_id":"wire-claim-0001"}`)

	recorder.server.Cfg.PremiumAliasesEnabled = true
	recorder.server.Cfg.WaoziIssuerPrivateKey = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x07}, 32))
	recorder.bearer("alias quote premium", beta, betaToken, http.MethodGet, "/api/v1/account/alias?alias=google", "")
	recorder.bearer("alias quote four characters", beta, betaToken, http.MethodGet, "/api/v1/account/alias?alias=wxyz", "")
	recorder.bearer("alias claim premium", beta, betaToken, http.MethodPost, "/api/v1/account/alias", `{"alias":"google"}`)
	recorder.bearer("alias claim keeps current", beta, betaToken, http.MethodPost, "/api/v1/account/alias", `{"alias":"wire_beta"}`)
	recorder.bearer("alias purchase insufficient balance", beta, betaToken, http.MethodPost, "/api/v1/account/alias/purchase", `{"alias":"google","price_units":1000000000,"request_id":"wire-claim-0002"}`)
	recorder.bearer("alias purchase changed price", beta, betaToken, http.MethodPost, "/api/v1/account/alias/purchase", `{"alias":"google","price_units":5,"request_id":"wire-claim-0003"}`)
	recorder.bearer("alias purchase standard", beta, betaToken, http.MethodPost, "/api/v1/account/alias/purchase", `{"alias":"wire_beta_two","price_units":0,"request_id":"wire-claim-0004"}`)
	recorder.bearer("alias purchase invalid", beta, betaToken, http.MethodPost, "/api/v1/account/alias/purchase", `{"alias":"wire_beta_two","price_units":0,"request_id":"x"}`)
	recorder.bearer("alias purchase taken", beta, betaToken, http.MethodPost, "/api/v1/account/alias/purchase", `{"alias":"wire_alpha_two","price_units":0,"request_id":"wire-claim-0005"}`)
}

func accountWireNodeScript(recorder *accountWireRecorder) {
	visitor := &accountWireActor{Label: "visitor", Address: "192.0.2.81:4000"}
	recorder.server.Cfg.PremiumAliasesEnabled = false
	recorder.nodeCapabilities("node capabilities", visitor)
	recorder.server.Cfg.PremiumAliasesEnabled = true
	recorder.nodeCapabilities("node capabilities with premium usernames", visitor)

	recorder.public("password status on an old node", visitor, http.MethodGet, "/api/v1/account/password", "")
	recorder.public("password enrollment on an old node", visitor, http.MethodPost, "/api/v1/account/password", `{}`)
	recorder.public("password salt on an old node", visitor, http.MethodPost, "/api/v1/account/password/salt", `{"name":"wire_alpha"}`)
	recorder.public("password verify on an old node", visitor, http.MethodPost, "/api/v1/account/password/verify", `{}`)
	recorder.public("password change on an old node", visitor, http.MethodPost, "/api/v1/account/password/change", `{}`)
}

func (recorder *accountWireRecorder) nodeCapabilities(name string, actor *accountWireActor) {
	recorder.t.Helper()
	response := recorder.send(accountWireCall{Method: http.MethodGet, Path: "/api/v1/node", Actor: actor, Quiet: true})
	var reply struct {
		Status       string   `json:"status"`
		Capabilities []string `json:"capabilities"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &reply); err != nil {
		recorder.t.Fatal(err)
	}
	summary, err := json.Marshal(reply)
	if err != nil {
		recorder.t.Fatal(err)
	}
	recorder.exchanges = append(recorder.exchanges, accountWireExchange{
		Name:    name,
		Request: "GET /api/v1/node (status and capabilities only)",
		Status:  response.Code,
		Headers: recorder.replyHeaders(response.Header()),
		Body:    string(summary),
	})
}

func accountWireTranscript(t *testing.T) []accountWireExchange {
	recorder := newAccountWireRecorder(t)
	accountWireSyncScript(recorder)
	accountWireBackupScript(recorder)
	accountWireAliasScript(recorder)
	accountWireNodeScript(recorder)
	return recorder.exchanges
}

func TestContractAccountWireGolden(t *testing.T) {
	actual := accountWireTranscript(t)
	encoded, err := json.MarshalIndent(actual, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	if os.Getenv("MESH_WRITE_ACCOUNT_WIRE_GOLDEN") == "1" {
		if err := os.WriteFile(accountWireGoldenPath, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	golden, err := os.ReadFile(accountWireGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	var expected []accountWireExchange
	if err := json.Unmarshal(golden, &expected); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < len(actual) && index < len(expected); index++ {
		left, _ := json.Marshal(expected[index])
		right, _ := json.Marshal(actual[index])
		if !bytes.Equal(left, right) {
			t.Fatalf("exchange %d %q changed\nwant %s\n got %s", index, expected[index].Name, left, right)
		}
	}
	if len(actual) != len(expected) {
		t.Fatalf("transcript has %d exchanges, golden has %d", len(actual), len(expected))
	}
	if !bytes.Equal(encoded, golden) {
		t.Fatal("transcript bytes differ from the golden file")
	}
}
