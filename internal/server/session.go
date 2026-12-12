package server

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type SessionChallenge struct {
	GrantID   string `json:"grant_id"`
	Challenge string `json:"challenge"`
	NodeID    string `json:"node_id"`
	Audience  string `json:"audience"`
	ExpiresAt int64  `json:"expires_at"`
}

type SessionRequest struct {
	GrantID   string `json:"grant_id"`
	Challenge string `json:"challenge"`
	Signature string `json:"signature"`
}

type SessionCredential struct {
	SessionID string `json:"session_id"`
	GrantID   string `json:"grant_id"`
	Challenge string `json:"challenge"`
	ExpiresAt int64  `json:"expires_at"`
}

type RequestProof struct {
	Version    int    `json:"version"`
	GrantID    string `json:"grant_id"`
	SessionID  string `json:"session_id"`
	AccountID  string `json:"account_id"`
	AppID      string `json:"app_id"`
	ClientID   string `json:"client_id"`
	NodeID     string `json:"node_id"`
	Audience   string `json:"audience"`
	Challenge  string `json:"challenge"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Query      string `json:"query"`
	BodySHA256 string `json:"body_sha256"`
	ExpiresAt  int64  `json:"expires_at"`
	Nonce      string `json:"nonce"`
	Signature  string `json:"signature"`
}

type ScopedPrincipal struct {
	Grant          Grant
	ExpiresAt      int64
	Authentication authn.AuthenticationResult
}

func sessionChallengeMessageWithDomain(domain string, value SessionChallenge) string {
	fields := []string{domain, value.GrantID, value.Challenge, value.NodeID, value.Audience, strconv.FormatInt(int64(value.ExpiresAt), 10), ""}
	return strings.Join(fields, "\n")
}

func sessionChallengeMessage(value SessionChallenge) string {
	return sessionChallengeMessageWithDomain("mesh-session-v1", value)
}

func sessionProofMessageWithDomain(domain string, proof RequestProof) string {
	fields := [18]string{domain, "1", proof.GrantID, proof.SessionID, proof.AccountID, proof.AppID, proof.ClientID, proof.NodeID, proof.Audience, proof.Challenge, proof.Method, proof.Path, proof.Query, proof.BodySHA256, strconv.FormatInt(int64(proof.ExpiresAt), 10), proof.Nonce, "", ""}
	return strings.Join(fields[:17:17], "\n")
}

func sessionProofMessage(proof RequestProof) string {
	return sessionProofMessageWithDomain("mesh-delegate-request-v1", proof)
}

func sessionVerifyKeyProof(publicKey string, message string, signatureText string) bool {
	now := time.Now().Unix()
	if !authorizationClientKey(publicKey, now) || int64(len(signatureText))%2 != 0 || !wire.ClientProofSize(int64(len(publicKey))/2, int64(len(signatureText))/2, now) || !authorizationHexID(signatureText, int64(len(signatureText))) {
		return false
	}
	key := wire.DecodeBinaryField(publicKey)
	signature := wire.DecodeBinaryField(signatureText)
	return key.Error == "" && signature.Error == "" && clientSignatureVerify([]byte(key.Value), []byte(message), []byte(signature.Value), now)
}

func sessionValidQuery(request *http.Request, query string) bool {
	if query != request.URL.RawQuery {
		return false
	}
	path := request.URL.Path
	if path == "/api/v1/tokens/purchases/telegram/catalog" || path == "/api/v1/tokens/purchases/telegram/balance" {
		app := request.URL.Query().Get("app_id")
		fields := []string{"app_id=", app}
		return wire.ValidNamespace(app) && query == strings.Join(fields, "")
	}
	if path != "/api/v1/delegated/ws" {
		return query == ""
	}
	collection := request.URL.Query().Get("collection")
	fields := []string{"collection=", collection}
	return wire.ValidEncryptedHierarchyCollection(collection) && query == strings.Join(fields, "")
}

func sessionSocketHeaders(request *http.Request) bool {
	headers := request.Header
	proof := wire.HeaderValue(headers, "X-Mesh-Delegate")
	credential := wire.HeaderValue(headers, "Authorization")
	for _, protocol := range strings.Split(wire.HeaderValue(headers, "Sec-WebSocket-Protocol"), ",") {
		fields := strings.Split(wire.TrimSpace(protocol), ".")
		if len(fields) == 3 && (fields[0] == "mesh" || fields[0] == "daochi") && fields[1] == "delegate" {
			decoded := wire.DecodeBase64(fields[2], true, false)
			if decoded.Error != "" || proof != "" || len(decoded.Value) > 8192 {
				return false
			}
			proof = decoded.Value
		} else {
			if len(fields) == 3 && (fields[0] == "mesh" || fields[0] == "daochi") && fields[1] == "session" {
				if !authorizationHexID(fields[2], 32) || credential != "" {
					return false
				}
				parts := []string{"Delegate ds1.", fields[2]}
				credential = strings.Join(parts, "")
			}
		}
	}
	headers.Set("X-Mesh-Delegate", proof)
	headers.Set("Authorization", credential)
	return proof != "" && credential != ""
}

func sessionAuthenticateTx(transaction *sql.Tx, ctx context.Context, request *http.Request, body []byte, nodeID string, audience string) ScopedPrincipal {
	var result ScopedPrincipal
	headers := request.Header
	header := wire.HeaderValue(headers, "X-Mesh-Delegate")
	var proof RequestProof
	now := time.Now().Unix()
	if len(header) == 0 || len(header) > 8192 || (wire.DecodeStrictJSON([]byte(header), &proof) != nil) || proof.Version != 1 || !authorizationHexID(proof.SessionID, 32) || !authorizationHexID(proof.GrantID, 32) || !authorizationHexID(proof.Nonce, 32) || proof.NodeID != nodeID || proof.Audience != audience || proof.ExpiresAt <= now || proof.ExpiresAt > now+60 || proof.Method !=
		request.Method || proof.Path !=
		request.URL.Path || (request.URL.EscapedPath() !=
		proof.Path) || !sessionValidQuery(request, proof.Query) || proof.BodySHA256 !=
		signing.SHA256Hex(body) {
		result.Authentication = authn.AuthenticationFailure(401, "invalid delegate request proof")
		return result
	}
	credential := []string{"Delegate ds1.", proof.SessionID}
	if wire.HeaderValue(headers, "Authorization") != strings.Join(credential, "") {
		result.Authentication = authn.AuthenticationFailure(401, "delegate session required")
		return result
	}
	arguments := []any{proof.SessionID, proof.GrantID, now}
	locked := dbutil.ExecTx(transaction, ctx, "UPDATE server_authorization_sessions SET expires_at=expires_at WHERE session_id=?1 AND grant_id=?2 AND expires_at>?3", arguments)
	if locked.Error != nil {
		result.Authentication = authn.AuthenticationNativeFailure(locked.Error)
		return result
	}
	changed := dbutil.RowsAffected(locked.Value)
	if changed.Error != nil || changed.Value != 1 {
		result.Authentication = authn.AuthenticationFailure(401, "delegate session expired")
		return result
	}
	challenge := ""
	destinations := [2]any{&challenge, &result.ExpiresAt}
	row := transaction.QueryRowContext(ctx, "SELECT challenge,expires_at FROM server_authorization_sessions WHERE session_id=?1 AND grant_id=?2", arguments[:2:2]...)
	if row.Scan(destinations[:2:2]...) != nil || proof.Challenge != challenge || proof.ExpiresAt > result.ExpiresAt {
		result.Authentication = authn.AuthenticationFailure(401, "delegate session mismatch")
		return result
	}
	active := authorizationActiveGrant(transaction, ctx, proof.GrantID, nodeID, audience, now)
	result.Authentication = active.Authentication
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		return result
	}
	grant := active.Value
	if proof.AccountID != grant.AccountID || proof.AppID != grant.AppID || proof.ClientID != grant.ClientID || !sessionVerifyKeyProof(grant.SigningKey, sessionProofMessage(proof), proof.Signature) && (now > 1828655999 || !sessionVerifyKeyProof(grant.SigningKey, sessionProofMessageWithDomain("daochi-delegate-request-v1", proof), proof.Signature)) {
		result.Authentication = authn.AuthenticationFailure(401, "delegate signature rejected")
		return result
	}
	userHeader := wire.HeaderValue(headers, "X-Mesh-User")
	if userHeader != "" && userHeader != grant.AccountID {
		result.Authentication = authn.AuthenticationFailure(401, "delegate account mismatch")
		return result
	}
	arguments[0] = grant.GrantID
	arguments[1] = proof.Nonce
	arguments[2] = proof.ExpiresAt
	cutoff := []any{now}
	pruned := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_authorization_nonces WHERE expires_at<?1", cutoff)
	if pruned.Error != nil {
		result.Authentication = authn.AuthenticationNativeFailure(pruned.Error)
		return result
	}
	claimed := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_authorization_nonces(grant_id,nonce,expires_at) VALUES(?1,?2,?3) ON CONFLICT(grant_id,nonce) DO NOTHING", arguments[:3:3])
	if claimed.Error != nil {
		result.Authentication = authn.AuthenticationNativeFailure(claimed.Error)
		return result
	}
	changed = dbutil.RowsAffected(claimed.Value)
	if changed.Error != nil {
		result.Authentication = authn.AuthenticationNativeFailure(changed.Error)
		return result
	}
	if changed.Value != 1 {
		result.Authentication = authn.AuthenticationFailure(409, "delegate request replayed")
		return result
	}
	result.Grant = grant
	return result
}
