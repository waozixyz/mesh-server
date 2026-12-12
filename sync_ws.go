package main

import (
	"context"
	"strings"
	"time"
)

type SyncSocket struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Limiter       *RateLimiter
	Hub           *SyncHub
}

type syncWsVersionResult struct {
	Value int64
	Error Error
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

func syncWsCutTextPrefix(Value string, Prefix string) TextPrefixResult {
	var result TextPrefixResult
	result.Value, result.Found = strings.CutPrefix(Value, Prefix)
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
	allowed := rateLimitAllow(value.Limiter, key, limit, Duration(60000000000))
	if !allowed {
		atomicAdd(&value.Counters.RateLimitedRequests, 1)
	}
	return allowed
}

func syncWsCurrentVersion(value SyncSocket, context Context, userID string) syncWsVersionResult {
	var result syncWsVersionResult
	result.Error = value.Database.QueryRowContext(context, "\nSELECT server_version\nFROM server_sync_state\nWHERE user_id_hash=?1", userID).
		Scan(&result.Value)
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Value = 0
		result.Error = nil
	}
	return result
}

// Only the handler writes to the socket, so control frames cannot interleave
// with a notification. The reader exits when its connection closes.
func readSocketPings(ctx context.Context, socket AcceptedSocket, cancel context.CancelFunc) <-chan []byte {
	pings := make(chan []byte)
	go func() {
		defer cancel()
		for {
			if err := socket.Connection.SetReadDeadline(time.Now().Add(ReadWindow)); err != nil {
				return
			}
			frame := websocketReadClientFrame(socket.Buffer.Reader)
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

func syncWsAuthenticate(value SyncSocket, request *Request) UserAuthenticationResult {
	var result UserAuthenticationResult
	if urlValue(urlQuery(httpRequestURL(request)), "token") != "" {
		result.Authentication = authenticationFailure(401, "websocket query tokens are not accepted")
		return result
	}
	bearer := websocketBearerToken(httpHeaderValue(httpHeaders(request), "Sec-WebSocket-Protocol"))
	if bearer != "" {
		return httpAuthAuthenticateBearer(value.Database, request, bearer, value.Configuration.TokenSecret)
	}
	return httpAuthAuthenticateToken(value.Database, request, value.Configuration.TokenSecret)
}

func syncWsRequestBearer(request *Request) string {
	bearer := websocketBearerToken(httpHeaderValue(httpHeaders(request), "Sec-WebSocket-Protocol"))
	if bearer != "" {
		return bearer
	}
	header := strings.TrimSpace(httpHeaderValue(httpHeaders(request), "Authorization"))
	prefixed := syncWsCutTextPrefix(header, "Bearer ")
	if !prefixed.Found {
		return ""
	}
	return strings.TrimSpace(prefixed.Value)
}

func syncWsBearerExpiry(value SyncSocket, userID string, bearer string) BearerExpiryResult {
	var result BearerExpiryResult
	metadata := tokenInspectAuthToken(value.Configuration.TokenSecret, bearer)
	if metadata.Error != "" || metadata.Value.UserID != userID {
		return result
	}
	result.Value = metadata.Value.ExpiresAt
	result.Valid = true
	return result
}

func syncWsCredentialFor(value SyncSocket, request *Request, userID string) Credential {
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

func syncWsCredentialActive(value SyncSocket, context Context, credential Credential) bool {
	if !credential.Valid || credential.Bearer == "" {
		return false
	}
	now := timeUnix(timeNow())
	verified := tokenVerifyAuthToken(value.Configuration.TokenSecret, credential.Bearer, now)
	if verified.Error != "" || verified.Value != credential.UserID {
		return false
	}
	account := accountKeysPublicKey(value.Database, context, credential.UserID)
	if account.Error != nil {
		return false
	}
	return account.Found && httpAuthBearerSessionActive(value.Database, context, credential.Bearer, credential.UserID, now)

}

func syncWsHandle(value SyncSocket, writer ResponseWriter, request *Request) {
	if httpMethod(request) != "GET" {
		responseError(writer, 405, "method not allowed")
		return
	}
	authenticated := syncWsAuthenticate(value, request)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		metricsRecordWebSocketReject(value.Counters, "auth")
		httpAuthRespond(writer, value.Counters, authenticated.Authentication)
		return
	}
	userID := authenticated.Value
	credential := syncWsCredentialFor(value, request, userID)
	if !credential.Valid {
		metricsRecordWebSocketReject(value.Counters, "auth")
		responseError(writer, 401, "invalid bearer token")
		return
	}
	if !syncWsAllow(value,
		websocketAddText("ws:ip:", clientAddressFromRequest(request)), 120) || !syncWsAllow(value,
		websocketAddText("ws:user:", userID), 40) {
		metricsRecordWebSocketReject(value.Counters, "rate_limited")
		responseError(writer, 429, "rate limit exceeded")
		return
	}
	if syncHubCount(value.Hub, userID) >= 8 {
		metricsRecordWebSocketReject(value.Counters, "too_many_connections")
		responseError(writer, 429, "too many websocket connections")
		return
	}
	accepted := websocketAccept(writer, request)
	if accepted.Error != nil {
		metricsRecordWebSocketReject(value.Counters, "handshake")
		return
	}
	atomicAdd(&value.Counters.WebSocketAccepted, 1)
	defer ignoreCleanupError(accepted.Connection.Close)
	events := syncHubSubscribe(value.Hub, userID)
	defer syncHubUnsubscribe(value.Hub, userID, events)
	if !syncWsCredentialActive(value,
		httpContext(request),
		credential) {
		return
	}
	version := syncWsCurrentVersion(value,
		httpContext(request),
		userID)
	if version.Error == nil {
		var ready SyncEvent
		ready.Type = "sync_ready"
		ready.UserIDHash = userID
		ready.ServerVersion = version.Value
		websocketWriteJSON(accepted.Connection, ready)
	}
	ctx, cancel := context.WithCancel(request.Context())
	defer cancel()
	pings := readSocketPings(ctx, accepted, cancel)
	ticker := time.NewTicker(PingInterval)
	defer ticker.Stop()
	validation := time.NewTicker(ValidationInterval)
	defer validation.Stop()
	for {
		var event SyncEvent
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
			err = websocketWriteJSON(accepted.Connection, event)
		} else {
			err = websocketWriteFrame(accepted.Connection, opcode, payload)
		}
		if err != nil {
			return
		}
	}
}
