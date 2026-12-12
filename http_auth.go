package main

import "strings"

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

func httpAuthCutPrefix(Value string, Prefix string) PrefixResult {
	var result PrefixResult
	result.Value, result.Found = strings.CutPrefix(Value, Prefix)
	return result
}

func httpAuthRequestHost(Request *Request) string {
	return Request.Host
}

func httpAuthLoopbackHost(value string) bool {
	split := netSplitHostPort(value)
	host := split.Host
	if split.Error != nil {
		host = strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")
	}
	if strings.ToLower(host) == "localhost" {
		return true
	}
	ip := netParseIP(host)
	return netValidIP(ip) && netIsLoopback(ip)

}

func httpAuthLoopbackOrigin(origin string) bool {
	plain := httpAuthCutPrefix(origin, "http://")
	if plain.Found {
		return httpAuthLoopbackHost(plain.Value)
	}
	secure := httpAuthCutPrefix(origin, "https://")
	if secure.Found {
		return httpAuthLoopbackHost(secure.Value)
	}
	return false
}

func httpAuthDirectLocalRequest(request *Request) bool {
	address := httpRemoteAddress(request)
	split := netSplitHostPort(address)
	host := split.Host
	if split.Error != nil {
		host = address
	}
	ip := netParseIP(host)
	if !netValidIP(ip) || !netIsLoopback(ip) {
		return false
	}
	proxyHeaders := [8]string{"X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP", "Forwarded", "CF-Connecting-IP", "True-Client-IP", "Via"}
	headers := httpHeaders(request)
	for _, name := range proxyHeaders {
		if wireHeadersValue(headers, name) != "" {
			return false
		}
	}
	if !httpAuthLoopbackHost(httpAuthRequestHost(request)) {
		return false
	}
	origin := strings.TrimSpace(wireHeadersValue(headers, "Origin"))
	return origin == "" || httpAuthLoopbackOrigin(origin)

}

func httpAuthHeaderAlias(request *Request, names []string) string {
	headers := httpHeaders(request)
	for _, name := range names {
		value := strings.TrimSpace(wireHeadersValue(headers, name))
		if value != "" {
			return value
		}
	}
	return ""
}

func httpAuthUserHeader(request *Request) UserHeaderResult {
	var result UserHeaderResult
	headers := httpHeaders(request)
	names := [3]string{"X-Mesh-User", "X-Ksync-User", "X-Inbe-User"}
	for _, name := range names {
		value := strings.ToLower(strings.TrimSpace(wireHeadersValue(headers, name)))
		if value != "" {
			result.Value = value
			result.Name = name
			return result
		}
	}
	return result
}

func httpAuthRequireAdmin(writer ResponseWriter, request *Request, expected string) bool {
	if expected == "" {
		responseError(writer, 403, "admin disabled")
		return false
	}
	names := []string{"X-Mesh-Admin", "X-Ksync-Admin"}
	provided := httpAuthHeaderAlias(request, names)
	if !constantTimeConstantTimeTextEqual(provided, expected) {
		responseError(writer, 401, "admin token required")
		return false
	}
	return true
}

func httpAuthRequireLocalOperator(writer ResponseWriter, request *Request, adminToken string) bool {
	if adminToken != "" {
		return httpAuthRequireAdmin(writer, request, adminToken)
	}
	if !httpAuthDirectLocalRequest(request) {
		responseError(writer, 403, "administration requires loopback access or MESH_ADMIN_TOKEN")
		return false
	}
	return true
}

func httpAuthAuthenticateToken(database *Database, request *Request, secret []byte) UserAuthenticationResult {
	var result UserAuthenticationResult
	header := strings.TrimSpace(wireHeadersValue(httpHeaders(request), "Authorization"))
	bearer := httpAuthCutPrefix(header, "Bearer ")
	if !bearer.Found || strings.TrimSpace(bearer.Value) == "" {
		result.Authentication = authenticationFailure(401, "bearer token required")
		return result
	}
	return httpAuthAuthenticateBearer(database, request, strings.TrimSpace(bearer.Value), secret)
}

func httpAuthAuthenticateBearer(database *Database, request *Request, bearer string, secret []byte) UserAuthenticationResult {
	var result UserAuthenticationResult
	verified := tokenVerifyAuthToken(secret, bearer, timeUnix(timeNow()))
	if verified.Error != "" {
		result.Authentication = authenticationFailure(401, "invalid bearer token")
		return result
	}
	context := httpContext(request)
	account := accountKeysPublicKey(database, context, verified.Value)
	if account.Error != nil {
		result.Authentication = authenticationNativeFailure(account.Error)
		return result
	}
	if !account.Found {
		if urlPath(httpRequestURL(request)) == "/api/v1/sync" {
			deleted := accountStateTombstoned(database, context, verified.Value)
			if deleted.Error != nil {
				result.Authentication = authenticationNativeFailure(deleted.Error)
				return result
			}
			if !deleted.Value {
				authorized := authSessionsAuthorizeBearer(database, context, secret, bearer, verified.Value, timeUnix(timeNow()))
				if authorized.Error != nil {
					result.Authentication = authenticationNativeFailure(authorized.Error)
					return result
				}
				if !authorized.Value {
					result.Authentication = authenticationFailure(401, "invalid bearer token")
					return result
				}
				result.Value = verified.Value
				return result
			}
		}
		result.Authentication = authenticationFailure(401, "sync account not found")
		return result
	}
	authorized := authSessionsAuthorizeBearer(database, context, secret, bearer, verified.Value, timeUnix(timeNow()))
	if authorized.Error != nil {
		result.Authentication = authenticationNativeFailure(authorized.Error)
		return result
	}
	if !authorized.Value {
		result.Authentication = authenticationFailure(401, "invalid bearer token")
		return result
	}
	result.Value = verified.Value
	return result
}

func httpAuthBearerSessionActive(database *Database, context Context, bearer string, userID string, now int64) bool {
	return authSessionsBearerSessionActive(database, context, bearer, userID, now)
}

func httpAuthBearerUser(database *Database, request *Request, secret []byte) UserAuthenticationResult {
	result := httpAuthAuthenticateToken(database, request, secret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		return result
	}
	header := httpAuthUserHeader(request)
	if header.Value != "" && header.Value != result.Value {
		result.Value = ""
		result.Authentication = authenticationFailure(401, "token user mismatch")
	}
	return result
}

func httpAuthRespond(writer ResponseWriter, counters *ServerMetrics, result AuthenticationResult) {
	authenticationErrorRespond(writer, &counters, authenticationErrorConvert(result))
}
