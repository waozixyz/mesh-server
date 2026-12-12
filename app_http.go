package main

import (
	"log/slog"
	"strings"
)

type Registry struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Verify        VerifySignature
	ReplayError   Error
	MissingUser   Error
	ScopeNotOwned Error
	NodeID        string
}

type CollectionsResponse struct {
	Collections []AppCollection `json:"collections"`
}

type StatusResponse struct {
	Status string `json:"status"`
}

type appHttpReplayCleanup func(*Database, Context, SignedTxEnvelope, *bool)

func appHttpCleanupAtReturn(Callback appHttpReplayCleanup, Database *Database, Context Context, Transaction SignedTxEnvelope, Completed *bool) {
	Callback(Database, Context, Transaction, Completed)
}

func appHttpForgetOnFailure(database *Database, context Context, transaction SignedTxEnvelope, completed *bool) {
	if !*(completed) {
		signedTxForget(database, context, transaction)
	}
}

func appHttpBearer(registry Registry, writer ResponseWriter, request *Request) UserAuthenticationResult {
	result := httpAuthBearerUser(registry.Database, request, registry.Configuration.TokenSecret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		httpAuthRespond(writer, registry.Counters, result.Authentication)
	}
	return result
}

func appHttpGrantFailure(writer ResponseWriter, user string, err Error, message string) {
	if errorsIs(err, sqlNoRows()) {
		responseError(writer, 404, "app not found")
		return
	}
	text := errorsMessage(err)
	if strings.Contains(text, "private") || strings.Contains(text, "registered") {
		responseError(writer, 400, text)
		return
	}
	slog.Error(message, "user", logSafetyLogText(user), "error", err)
	responseError(writer, 500, "app grant failed")
}

func appHttpReadRegistration(writer ResponseWriter, request *Request, limit int64) AppDecodeResult {
	var result AppDecodeResult
	body := httpBodyReadJSON(writer, request, limit)
	if body.Error != nil {
		result.Error = body.Error
		return result
	}
	return appRegistrationDecode(body.Value)
}

func appHttpReadSignedRegistration(writer ResponseWriter, request *Request, limit int64) SignedRegistrationResult {
	var result SignedRegistrationResult
	body := httpBodyReadJSON(writer, request, limit)
	if body.Error != nil {
		result.Error = body.Error
		return result
	}
	return appRegistrationDecodeSigned(body.Value)
}

func appHttpReadGrant(writer ResponseWriter, request *Request, limit int64) GrantDecodeResult {
	var result GrantDecodeResult
	body := httpBodyReadJSON(writer, request, limit)
	if body.Error != nil {
		result.Error = body.Error
		return result
	}
	return appRegistrationDecodeGrant(body.Value)
}

func appHttpReadSignedGrant(writer ResponseWriter, request *Request, limit int64) SignedGrantDecodeResult {
	var result SignedGrantDecodeResult
	body := httpBodyReadJSON(writer, request, limit)
	if body.Error != nil {
		result.Error = body.Error
		return result
	}
	return appRegistrationDecodeSignedGrant(body.Value)
}

func appHttpAuthenticateAdmin(writer ResponseWriter, request *Request, expected string) bool {
	if expected == "" {
		responseError(writer, 403, "admin registration disabled")
		return false
	}
	names := []string{"X-Mesh-Admin", "X-Ksync-Admin"}
	if !constantTimeConstantTimeTextEqual(httpAuthHeaderAlias(request, names), expected) {
		responseError(writer, 401, "admin token required")
		return false
	}
	return true
}

func appHttpList(registry Registry, writer ResponseWriter, request *Request) {
	if httpMethod(request) == "POST" {
		appHttpRegister(registry, writer, request)
		return
	}
	listed := appStoreList(registry.Database, httpContext(request))
	if listed.Error != nil {
		slog.Error("list apps", "error", listed.Error)
		responseError(writer, 500, "apps failed")
		return
	}
	var value AppRegistryResponse
	value.Apps = listed.Value
	responseJSON(writer, 200, value)
}

func appHttpRoute(registry Registry, writer ResponseWriter, request *Request) {
	appID := strings.Trim(strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v1/apps/"), "/")
	context := httpContext(request)
	if strings.HasSuffix(appID, "/collections") {
		appID = strings.Trim(strings.TrimSuffix(appID, "/collections"), "/")
		collections := appStoreCollections(registry.Database, context, appID)
		if collections.Error != nil {
			slog.Error("app collections", "app", logSafetyLogText(appID), "error", collections.Error)
			responseError(writer, 500, "apps failed")
			return
		}
		if len(collections.Value) == 0 {
			exists := appStoreExists(registry.Database, context, appID)
			if exists.Error != nil {
				slog.Error("app exists", "app", logSafetyLogText(appID), "error", exists.Error)
				responseError(writer, 500, "apps failed")
				return
			}
			if !exists.Value {
				responseError(writer, 404, "app not found")
				return
			}
		}
		var value CollectionsResponse
		value.Collections = collections.Value
		responseJSON(writer, 200, value)
		return
	}
	if httpMethod(request) == "PUT" {
		appHttpRegister(registry, writer, request)
		return
	}
	if !identityValidNamespace(appID) {
		responseError(writer, 404, "app not found")
		return
	}
	app := appStoreByID(registry.Database, context, appID)
	if app.Error != nil {
		slog.Error("load app", "app", logSafetyLogText(appID), "error", app.Error)
		responseError(writer, 500, "apps failed")
		return
	}
	if !app.Found {
		responseError(writer, 404, "app not found")
		return
	}
	responseJSON(writer, 200, app.Value)
}

func appHttpRegister(registry Registry, writer ResponseWriter, request *Request) {
	if !appHttpAuthenticateAdmin(writer, request, registry.Configuration.AdminToken) {
		return
	}
	decoded := appHttpReadRegistration(writer, request, registry.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		responseError(writer, 400, errorsMessage(decoded.Error))
		return
	}
	pathID := ""
	path := urlPath(httpRequestURL(request))
	if strings.HasPrefix(path, "/api/v1/apps/") {
		pathID = strings.Trim(strings.TrimPrefix(path, "/api/v1/apps/"), "/")
	}
	if pathID != "" && pathID != decoded.Value.AppID {
		responseError(writer, 400, "app_id path mismatch")
		return
	}
	context := httpContext(request)
	err := appStoreUpsert(registry.Database, context, decoded.Value)
	if err != nil {
		slog.Error("register app", "app", logSafetyLogText(decoded.Value.AppID), "error", err)
		responseError(writer, 500, "app registration failed")
		return
	}
	app := appStoreByID(registry.Database, context, decoded.Value.AppID)
	if app.Error != nil {
		slog.Error("load registered app", "app", logSafetyLogText(decoded.Value.AppID), "error", app.Error)
		responseError(writer, 500, "app registration failed")
		return
	}
	responseJSON(writer, 200, app.Value)
}

func appHttpRegisterSigned(registry Registry, writer ResponseWriter, request *Request) {
	decoded := appHttpReadSignedRegistration(writer, request, registry.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		responseError(writer, 400, errorsMessage(decoded.Error))
		return
	}
	value := decoded.Value
	var nodeScope NetworkScope
	nodeScope.LANOnly = registry.Configuration.NodeLANOnly
	nodeScope.Networks = registry.Configuration.NodeLANNetworks
	if !appNetworkAllowed(nodeScope, value.Manifest) || value.Manifest.RegistrationNodeID != "" && value.Manifest.RegistrationNodeID != registry.NodeID {
		responseError(writer, 403, "app manifest is restricted to its local node and LAN")
		return
	}
	verified := appRegistrationVerify(value, registry.Configuration.NodeRegistryPublicKey)
	if verified.Authentication.Error != nil || verified.Authentication.Status != 0 {
		httpAuthRespond(writer, registry.Counters, verified.Authentication)
		return
	}
	context := httpContext(request)
	err := appStoreUpsertSignedManifest(registry.Database, context, value.Manifest, verified.Value, verified.Hash, value.ManifestSignature, value.ApprovalSignature)
	if errorsIs(err, ErrManifestOutdated) {
		responseError(writer, 409, errorsMessage(err))
		return
	}
	if err != nil {
		slog.Error("register signed app manifest", "app", logSafetyLogText(value.Manifest.AppID), "error", err)
		responseError(writer, 500, "app registration failed")
		return
	}
	app := appStoreByID(registry.Database, context, value.Manifest.AppID)
	if app.Error != nil {
		slog.Error("load signed app manifest", "app", logSafetyLogText(value.Manifest.AppID), "error", app.Error)
		responseError(writer, 500, "app registration failed")
		return
	}
	responseJSON(writer, 200, app.Value)
}

func appHttpGrants(registry Registry, writer ResponseWriter, request *Request) {
	user := appHttpBearer(registry, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	context := httpContext(request)
	if httpMethod(request) == "POST" {
		decoded := appHttpReadGrant(writer, request, registry.Configuration.MaxBodyBytes)
		if decoded.Error != nil {
			responseError(writer, 400, errorsMessage(decoded.Error))
			return
		}
		created := appGrantsCreate(registry.Database, context, user.Value, decoded.Value, registry.MissingUser)
		if created.Error != nil {
			appHttpGrantFailure(writer, user.Value, created.Error, "create app grant")
			return
		}
		responseJSON(writer, 201, created.Value)
		return
	}
	listed := appGrantsList(registry.Database, context, user.Value)
	if listed.Error != nil {
		slog.Error("list app grants", "user", logSafetyLogText(user.Value), "error", listed.Error)
		responseError(writer, 500, "app grants failed")
		return
	}
	var value AppGrantsResponse
	value.Grants = listed.Value
	responseJSON(writer, 200, value)
}

func appHttpGrantSigned(registry Registry, writer ResponseWriter, request *Request) {
	user := appHttpBearer(registry, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	decoded := appHttpReadSignedGrant(writer, request, registry.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		responseError(writer, 400, errorsMessage(decoded.Error))
		return
	}
	value := decoded.Value
	encoded := jsonMarshal(value.Grant)
	if encoded.Error != nil {
		responseError(writer, 400, "invalid app grant")
		return
	}
	hash := signingSHA256Hex(encoded.Value)
	if value.Tx.BodySHA256 != "" && value.Tx.BodySHA256 != hash {
		responseError(writer, 400, "signed transaction body hash must cover grant payload")
		return
	}
	if value.Tx.BodySHA256 == "" {
		value.Tx.BodySHA256 = hash
	}
	context := httpContext(request)
	verified := signedTxVerify(registry.Database, context, request, encoded.Value, value.Tx, user.Value, value.Grant.TargetAppID, registry.Verify, registry.ReplayError)
	if verified.Error != nil || verified.Status != 0 {
		httpAuthRespond(writer, registry.Counters, verified)
		return
	}
	completed := false
	defer appHttpCleanupAtReturn(appHttpForgetOnFailure, registry.Database, context, value.Tx, &completed)
	created := appGrantsCreate(registry.Database, context, user.Value, value.Grant, registry.MissingUser)
	if created.Error != nil {
		appHttpGrantFailure(writer, user.Value, created.Error, "create signed app grant")
		return
	}
	completed = true
	responseJSON(writer, 201, created.Value)
}

func appHttpGrantRoute(registry Registry, writer ResponseWriter, request *Request) {
	user := appHttpBearer(registry, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	id := strings.Trim(strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v1/account/app-grants/"), "/")
	if id == "" {
		responseError(writer, 404, "app grant not found")
		return
	}
	err := appGrantsRevoke(registry.Database, httpContext(request), user.Value, id)
	if err != nil {
		if errorsIs(err, sqlNoRows()) {
			responseError(writer, 404, "app grant not found")
			return
		}
		slog.Error("revoke app grant", "user", logSafetyLogText(user.Value), "grant", logSafetyLogText(id), "error", err)
		responseError(writer, 500, "app grant failed")
		return
	}
	var value StatusResponse
	value.Status = "revoked"
	responseJSON(writer, 200, value)
}

func appHttpRecords(registry Registry, writer ResponseWriter, request *Request) {
	user := appHttpBearer(registry, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	query := urlQuery(httpRequestURL(request))
	source := strings.TrimSpace(urlValue(query, "source_app_id"))
	target := strings.TrimSpace(urlValue(query, "target_app_id"))
	prefix := strings.TrimSpace(urlValue(query, "collection_prefix"))
	if !identityValidNamespace(source) || !identityValidNamespace(target) || !scopeValidCollectionPrefix(prefix) {
		responseError(writer, 400, "invalid app records query")
		return
	}
	header := signedTxReadHeader(request)
	if header.Authentication.Error != nil || header.Authentication.Status != 0 {
		httpAuthRespond(writer, registry.Counters, header.Authentication)
		return
	}
	context := httpContext(request)
	var emptyBody []byte
	verified := signedTxVerify(registry.Database, context, request, emptyBody, header.Value, user.Value, target, registry.Verify, registry.ReplayError)
	if verified.Error != nil || verified.Status != 0 {
		httpAuthRespond(writer, registry.Counters, verified)
		return
	}
	completed := false
	defer appHttpCleanupAtReturn(appHttpForgetOnFailure, registry.Database, context, header.Value, &completed)
	records := appGrantsAuthorizedRecords(registry.Database, context, user.Value, source, target, prefix, registry.ScopeNotOwned, registry.MissingUser)
	if records.Error != nil {
		if errorsIs(records.Error, registry.MissingUser) {
			responseError(writer, 403, "app grant required")
			return
		}
		if errorsIs(records.Error, registry.ScopeNotOwned) {
			responseError(writer, 400, "source app does not own collection scope")
			return
		}
		if errorsIs(records.Error, sqlNoRows()) {
			responseError(writer, 404, "app not found")
			return
		}
		slog.Error("read app records", "user", logSafetyLogText(user.Value), "source_app", logSafetyLogText(source), "target_app", logSafetyLogText(target), "error", records.Error)
		responseError(writer, 500, "app records failed")
		return
	}
	completed = true
	var value AppRecordsResponse
	value.Records = records.Value
	responseJSON(writer, 200, value)
}
