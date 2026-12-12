package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/records"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

type SyncSocket struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Limiter       *transport.RateLimiter
	Hub           *records.SyncHub
}

type syncWsVersionResult struct {
	Value int64
	Error error
}

type Credential struct {
	UserID    string
	Bearer    string
	ExpiresAt int64
	Valid     bool
}

type BearerExpiryResult struct {
	Value int64
	Valid bool
}

type TextPrefixResult struct {
	Value string
	Found bool
}

func syncWsCutTextPrefix(value string, prefix string) TextPrefixResult {
	var result TextPrefixResult
	result.Value, result.Found = strings.CutPrefix(value, prefix)
	return result
}

const ReadWindow = 90000000000
const WriteWindow = 10000000000
const PingInterval = 30000000000
const ValidationInterval = 500000000

func syncWsAllow(value SyncSocket, key string, limit int) bool {
	if value.Limiter == nil {
		return true
	}
	allowed := transport.RateLimitAllow(value.Limiter, key, limit, time.Minute)
	if !allowed {
		value.Counters.RateLimitedRequests.Add(1)
	}
	return allowed
}

func syncWsCurrentVersion(value SyncSocket, ctx context.Context, userID string) syncWsVersionResult {
	var result syncWsVersionResult
	result.Error = value.Database.QueryRowContext(ctx, "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1", userID).Scan(&result.Value)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Value = 0
		result.Error = nil
	}
	return result
}

// Only the handler writes to the socket, so control frames cannot interleave
// with a notification. The reader exits when its connection closes.
func readSocketPings(ctx context.Context, socket transport.AcceptedSocket, cancel context.CancelFunc) <-chan []byte {
	pings := make(chan []byte)
	go func() {
		defer cancel()
		for {
			if err := socket.Connection.SetReadDeadline(time.Now().Add(ReadWindow)); err != nil {
				return
			}
			frame := transport.WebSocketReadClientFrame(socket.Buffer.Reader)
			if frame.Error != nil {
				return
			}
			if frame.Opcode == 9 {
				select {
				case pings <- frame.Payload:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return pings
}

func syncWsAuthenticate(value SyncSocket, request *http.Request) authn.UserAuthenticationResult {
	var result authn.UserAuthenticationResult
	if request.URL.Query().Get("token") != "" {
		result.Authentication = authn.AuthenticationFailure(401, "websocket query tokens are not accepted")
		return result
	}
	bearer := transport.WebSocketBearerToken(request.Header.Get("Sec-WebSocket-Protocol"))
	if bearer != "" {
		return authn.AuthenticateBearer(value.Database, request, bearer, value.Configuration.TokenSecret)
	}
	return authn.AuthenticateToken(value.Database, request, value.Configuration.TokenSecret)
}

func syncWsRequestBearer(request *http.Request) string {
	bearer := transport.WebSocketBearerToken(request.Header.Get("Sec-WebSocket-Protocol"))
	if bearer != "" {
		return bearer
	}
	header := strings.TrimSpace(request.Header.Get("Authorization"))
	prefixed := syncWsCutTextPrefix(header, "Bearer ")
	if !prefixed.Found {
		return ""
	}
	return strings.TrimSpace(prefixed.Value)
}

func syncWsBearerExpiry(value SyncSocket, userID string, bearer string) BearerExpiryResult {
	var result BearerExpiryResult
	metadata := authn.TokenInspectAuthToken(value.Configuration.TokenSecret, bearer)
	if metadata.Error != "" || metadata.Value.UserID != userID {
		return result
	}
	result.Value = metadata.Value.ExpiresAt
	result.Valid = true
	return result
}

func syncWsCredentialFor(value SyncSocket, request *http.Request, userID string) Credential {
	var result Credential
	result.UserID = userID
	result.Bearer = syncWsRequestBearer(request)
	expiry := syncWsBearerExpiry(value, userID, result.Bearer)
	if !expiry.Valid {
		return result
	}
	result.ExpiresAt = expiry.Value
	result.Valid = true
	return result
}

func syncWsCredentialActive(value SyncSocket, ctx context.Context, credential Credential) bool {
	if !credential.Valid || credential.Bearer == "" {
		return false
	}
	now := time.Now().Unix()
	verified := authn.TokenVerifyAuthToken(value.Configuration.TokenSecret, credential.Bearer, now)
	if verified.Error != "" || verified.Value != credential.UserID {
		return false
	}
	account := authn.AccountKeysPublicKey(value.Database, ctx, credential.UserID)
	if account.Error != nil {
		return false
	}
	return account.Found && authn.BearerSessionActive(value.Database, ctx, credential.Bearer, credential.UserID, now)
}

func syncWsHandle(value SyncSocket, writer http.ResponseWriter, request *http.Request) {
	if request.Method != "GET" {
		transport.WriteError(writer, 405, "method not allowed")
		return
	}
	authenticated := syncWsAuthenticate(value, request)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		transport.MetricsRecordWebSocketReject(value.Counters, "auth")
		authn.Respond(writer, value.Counters, authenticated.Authentication)
		return
	}
	userID := authenticated.Value
	credential := syncWsCredentialFor(value, request, userID)
	if !credential.Valid {
		transport.MetricsRecordWebSocketReject(value.Counters, "auth")
		transport.WriteError(writer, 401, "invalid bearer token")
		return
	}
	if !syncWsAllow(value,
		transport.WebSocketAddText("ws:ip:", netutil.ClientAddressFromRequest(request)), 120) || !syncWsAllow(value,
		transport.WebSocketAddText("ws:user:", userID), 40) {
		transport.MetricsRecordWebSocketReject(value.Counters, "rate_limited")
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	if records.SyncHubCount(value.Hub, userID) >= 8 {
		transport.MetricsRecordWebSocketReject(value.Counters, "too_many_connections")
		transport.WriteError(writer, 429, "too many websocket connections")
		return
	}
	accepted := transport.WebSocketAccept(writer, request)
	if accepted.Error != nil {
		transport.MetricsRecordWebSocketReject(value.Counters, "handshake")
		return
	}
	value.Counters.WebSocketAccepted.Add(1)
	defer dbutil.IgnoreCleanupError(accepted.Connection.Close)
	events := records.SyncHubSubscribe(value.Hub, userID)
	defer records.SyncHubUnsubscribe(value.Hub, userID, events)
	if !syncWsCredentialActive(value,
		request.Context(),
		credential) {
		return
	}
	version := syncWsCurrentVersion(value,
		request.Context(),
		userID)
	if version.Error == nil {
		var ready records.SyncEvent
		ready.Type = "sync_ready"
		ready.UserIDHash = userID
		ready.ServerVersion = version.Value
		_ = transport.WebSocketWriteJSON(accepted.Connection, ready)
	}
	ctx, cancel := context.WithCancel(request.Context())
	defer cancel()
	pings := readSocketPings(ctx, accepted, cancel)
	ticker := time.NewTicker(PingInterval)
	defer ticker.Stop()
	validation := time.NewTicker(ValidationInterval)
	defer validation.Stop()
	for {
		var event records.SyncEvent
		var payload []byte
		var opcode byte
		select {
		case <-ctx.Done():
			return
		case event = <-events.Channel:
			opcode = 1
		case <-ticker.C:
			opcode = 9
		case payload = <-pings:
			opcode = 10
		case <-validation.C:
		}
		if !syncWsCredentialActive(value, ctx, credential) {
			return
		}
		if opcode == 0 {
			continue
		}
		if err := accepted.Connection.SetWriteDeadline(time.Now().Add(WriteWindow)); err != nil {
			return
		}
		var err error
		if opcode == 1 {
			err = transport.WebSocketWriteJSON(accepted.Connection, event)
		} else {
			err = transport.WebSocketWriteFrame(accepted.Connection, opcode, payload)
		}
		if err != nil {
			return
		}
	}
}
