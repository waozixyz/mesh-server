package authn

import (
	"context"
	"database/sql"
	"net"
	"net/http"
	"strings"
	"time"

	"mesh/internal/netutil"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type UserHeaderResult struct {
	Value string
	Name  string
}

type UserAuthenticationResult struct {
	Value          string
	Authentication AuthenticationResult
}

type PrefixResult struct {
	Value string
	Found bool
}

func cutPrefix(value string, prefix string) PrefixResult {
	var result PrefixResult
	result.Value, result.Found = strings.CutPrefix(value, prefix)
	return result
}

func loopbackHost(value string) bool {
	split := netutil.SplitHostPort(value)
	host := split.Host
	if split.Error != nil {
		host = strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")
	}
	if strings.ToLower(host) == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return netutil.ValidIP(ip) && ip.IsLoopback()
}

func loopbackOrigin(origin string) bool {
	plain := cutPrefix(origin, "http://")
	if plain.Found {
		return loopbackHost(plain.Value)
	}
	secure := cutPrefix(origin, "https://")
	if secure.Found {
		return loopbackHost(secure.Value)
	}
	return false
}

func DirectLocalRequest(request *http.Request) bool {
	address := request.RemoteAddr
	split := netutil.SplitHostPort(address)
	host := split.Host
	if split.Error != nil {
		host = address
	}
	ip := net.ParseIP(host)
	if !netutil.ValidIP(ip) || !ip.IsLoopback() {
		return false
	}
	proxyHeaders := [8]string{"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP", "Forwarded", "CF-Connecting-IP", "True-Client-IP", "Via"}
	headers := request.Header
	for _, name := range proxyHeaders {
		if wire.HeaderValue(headers, name) != "" {
			return false
		}
	}
	if !loopbackHost(request.Host) {
		return false
	}
	origin := strings.TrimSpace(wire.HeaderValue(headers, "Origin"))
	return origin == "" || loopbackOrigin(origin)
}

func HeaderAlias(request *http.Request, names []string) string {
	headers := request.Header
	for _, name := range names {
		value := strings.TrimSpace(wire.HeaderValue(headers, name))
		if value != "" {
			return value
		}
	}
	return ""
}

func UserHeader(request *http.Request) UserHeaderResult {
	var result UserHeaderResult
	headers := request.Header
	names := [3]string{"X-Mesh-User", "X-Ksync-User", "X-Inbe-User"}
	for _, name := range names {
		value := strings.ToLower(strings.TrimSpace(wire.HeaderValue(headers, name)))
		if value != "" {
			result.Value = value
			result.Name = name
			return result
		}
	}
	return result
}

func RequireAdmin(writer http.ResponseWriter, request *http.Request, expected string) bool {
	if expected == "" {
		transport.WriteError(writer, 403, "admin disabled")
		return false
	}
	names := []string{"X-Mesh-Admin", "X-Ksync-Admin"}
	provided := HeaderAlias(request, names)
	if !signing.EqualText(provided, expected) {
		transport.WriteError(writer, 401, "admin token required")
		return false
	}
	return true
}

func RequireLocalOperator(writer http.ResponseWriter, request *http.Request, adminToken string) bool {
	if adminToken != "" {
		return RequireAdmin(writer, request, adminToken)
	}
	if !DirectLocalRequest(request) {
		transport.WriteError(writer, 403, "administration requires loopback access or MESH_ADMIN_TOKEN")
		return false
	}
	return true
}

func AuthenticateToken(database *sql.DB, request *http.Request, secret []byte) UserAuthenticationResult {
	var result UserAuthenticationResult
	header := strings.TrimSpace(wire.HeaderValue(request.Header, "Authorization"))
	bearer := cutPrefix(header, "Bearer ")
	if !bearer.Found || strings.TrimSpace(bearer.Value) == "" {
		result.Authentication = AuthenticationFailure(401, "bearer token required")
		return result
	}
	return AuthenticateBearer(database, request, strings.TrimSpace(bearer.Value), secret)
}

func AuthenticateBearer(database *sql.DB, request *http.Request, bearer string, secret []byte) UserAuthenticationResult {
	var result UserAuthenticationResult
	verified := TokenVerifyAuthToken(secret, bearer, time.Now().Unix())
	if verified.Error != "" {
		result.Authentication = AuthenticationFailure(401, "invalid bearer token")
		return result
	}
	ctx := request.Context()
	account := AccountKeysPublicKey(database, ctx, verified.Value)
	if account.Error != nil {
		result.Authentication = AuthenticationNativeFailure(account.Error)
		return result
	}
	if !account.Found {
		if request.URL.Path == "/api/v1/sync" {
			deleted := accountStateTombstoned(database, ctx, verified.Value)
			if deleted.Error != nil {
				result.Authentication = AuthenticationNativeFailure(deleted.Error)
				return result
			}
			if !deleted.Value {
				authorized := AuthorizeBearer(database, ctx, secret, bearer, verified.Value, time.Now().Unix())
				if authorized.Error != nil {
					result.Authentication = AuthenticationNativeFailure(authorized.Error)
					return result
				}
				if !authorized.Value {
					result.Authentication = AuthenticationFailure(401, "invalid bearer token")
					return result
				}
				result.Value = verified.Value
				return result
			}
		}
		result.Authentication = AuthenticationFailure(401, "sync account not found")
		return result
	}
	authorized := AuthorizeBearer(database, ctx, secret, bearer, verified.Value, time.Now().Unix())
	if authorized.Error != nil {
		result.Authentication = AuthenticationNativeFailure(authorized.Error)
		return result
	}
	if !authorized.Value {
		result.Authentication = AuthenticationFailure(401, "invalid bearer token")
		return result
	}
	result.Value = verified.Value
	return result
}

func BearerSessionActive(database *sql.DB, ctx context.Context, bearer string, userID string, now int64) bool {
	return bearerSessionActive(database, ctx, bearer, userID, now)
}

func BearerUser(database *sql.DB, request *http.Request, secret []byte) UserAuthenticationResult {
	result := AuthenticateToken(database, request, secret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		return result
	}
	header := UserHeader(request)
	if header.Value != "" && header.Value != result.Value {
		result.Value = ""
		result.Authentication = AuthenticationFailure(401, "token user mismatch")
	}
	return result
}

func Respond(writer http.ResponseWriter, counters *transport.ServerMetrics, result AuthenticationResult) {
	AuthenticationErrorRespond(writer, &counters, AuthenticationErrorConvert(result))
}
