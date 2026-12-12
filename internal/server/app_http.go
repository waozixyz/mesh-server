package server

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/catalog"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Registry struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Verify        authn.VerifySignature
	ReplayError   error
	MissingUser   error
	ScopeNotOwned error
	NodeID        string
}

type CollectionsResponse struct {
	Collections []protocol.AppCollection `json:"collections"`
}

type StatusResponse struct {
	Status string `json:"status"`
}

func appHTTPForgetOnFailure(database *sql.DB, ctx context.Context, transaction protocol.SignedTxEnvelope, completed *bool) {
	if !*(completed) {
		signedTxForget(database, ctx, transaction)
	}
}

func appHTTPBearer(registry Registry, writer http.ResponseWriter, request *http.Request) authn.UserAuthenticationResult {
	result := authn.BearerUser(registry.Database, request, registry.Configuration.TokenSecret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		authn.Respond(writer, registry.Counters, result.Authentication)
	}
	return result
}

func appHTTPGrantFailure(writer http.ResponseWriter, user string, err error, message string) {
	if errors.Is(err, sql.ErrNoRows) {
		transport.WriteError(writer, 404, "app not found")
		return
	}
	text := err.Error()
	if strings.Contains(text, "private") || strings.Contains(text, "registered") {
		transport.WriteError(writer, 400, text)
		return
	}
	slog.Error(message, "user", transport.LogText(user), "error", err)
	transport.WriteError(writer, 500, "app grant failed")
}

func appHTTPReadRegistration(writer http.ResponseWriter, request *http.Request, limit int64) catalog.AppDecodeResult {
	var result catalog.AppDecodeResult
	body := transport.ReadJSON(writer, request, limit)
	if body.Error != nil {
		result.Error = body.Error
		return result
	}
	return catalog.Decode(body.Value)
}

func appHTTPReadSignedRegistration(writer http.ResponseWriter, request *http.Request, limit int64) catalog.SignedRegistrationResult {
	var result catalog.SignedRegistrationResult
	body := transport.ReadJSON(writer, request, limit)
	if body.Error != nil {
		result.Error = body.Error
		return result
	}
	return catalog.DecodeSigned(body.Value)
}

func appHTTPReadGrant(writer http.ResponseWriter, request *http.Request, limit int64) catalog.GrantDecodeResult {
	var result catalog.GrantDecodeResult
	body := transport.ReadJSON(writer, request, limit)
	if body.Error != nil {
		result.Error = body.Error
		return result
	}
	return catalog.DecodeGrant(body.Value)
}

func appHTTPReadSignedGrant(writer http.ResponseWriter, request *http.Request, limit int64) catalog.SignedGrantDecodeResult {
	var result catalog.SignedGrantDecodeResult
	body := transport.ReadJSON(writer, request, limit)
	if body.Error != nil {
		result.Error = body.Error
		return result
	}
	return catalog.DecodeSignedGrant(body.Value)
}

func appHTTPAuthenticateAdmin(writer http.ResponseWriter, request *http.Request, expected string) bool {
	if expected == "" {
		transport.WriteError(writer, 403, "admin registration disabled")
		return false
	}
	names := []string{"X-Mesh-Admin", "X-Ksync-Admin"}
	if !signing.EqualText(authn.HeaderAlias(request, names), expected) {
		transport.WriteError(writer, 401, "admin token required")
		return false
	}
	return true
}

func appHTTPList(registry Registry, writer http.ResponseWriter, request *http.Request) {
	if request.Method == "POST" {
		appHTTPRegister(registry, writer, request)
		return
	}
	listed := appStoreList(registry.Database, request.Context())
	if listed.Error != nil {
		slog.Error("list apps", "error", listed.Error)
		transport.WriteError(writer, 500, "apps failed")
		return
	}
	var value catalog.AppRegistryResponse
	value.Apps = listed.Value
	transport.WriteJSON(writer, 200, value)
}

func appHTTPRoute(registry Registry, writer http.ResponseWriter, request *http.Request) {
	appID := strings.Trim(strings.TrimPrefix(request.URL.Path, "/api/v1/apps/"), "/")
	ctx := request.Context()
	if strings.HasSuffix(appID, "/collections") {
		appID = strings.Trim(strings.TrimSuffix(appID, "/collections"), "/")
		collections := appStoreCollections(registry.Database, ctx, appID)
		if collections.Error != nil {
			slog.Error("app collections", "app", transport.LogText(appID), "error", collections.Error)
			transport.WriteError(writer, 500, "apps failed")
			return
		}
		if len(collections.Value) == 0 {
			exists := appStoreExists(registry.Database, ctx, appID)
			if exists.Error != nil {
				slog.Error("app exists", "app", transport.LogText(appID), "error", exists.Error)
				transport.WriteError(writer, 500, "apps failed")
				return
			}
			if !exists.Value {
				transport.WriteError(writer, 404, "app not found")
				return
			}
		}
		var value CollectionsResponse
		value.Collections = collections.Value
		transport.WriteJSON(writer, 200, value)
		return
	}
	if request.Method == "PUT" {
		appHTTPRegister(registry, writer, request)
		return
	}
	if !wire.ValidNamespace(appID) {
		transport.WriteError(writer, 404, "app not found")
		return
	}
	app := appStoreByID(registry.Database, ctx, appID)
	if app.Error != nil {
		slog.Error("load app", "app", transport.LogText(appID), "error", app.Error)
		transport.WriteError(writer, 500, "apps failed")
		return
	}
	if !app.Found {
		transport.WriteError(writer, 404, "app not found")
		return
	}
	transport.WriteJSON(writer, 200, app.Value)
}

func appHTTPRegister(registry Registry, writer http.ResponseWriter, request *http.Request) {
	if !appHTTPAuthenticateAdmin(writer, request, registry.Configuration.AdminToken) {
		return
	}
	decoded := appHTTPReadRegistration(writer, request, registry.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		transport.WriteError(writer, 400, decoded.Error.Error())
		return
	}
	pathID := ""
	path := request.URL.Path
	if strings.HasPrefix(path, "/api/v1/apps/") {
		pathID = strings.Trim(strings.TrimPrefix(path, "/api/v1/apps/"), "/")
	}
	if pathID != "" && pathID != decoded.Value.AppID {
		transport.WriteError(writer, 400, "app_id path mismatch")
		return
	}
	ctx := request.Context()
	err := appStoreUpsert(registry.Database, ctx, decoded.Value)
	if err != nil {
		slog.Error("register app", "app", transport.LogText(decoded.Value.AppID), "error", err)
		transport.WriteError(writer, 500, "app registration failed")
		return
	}
	app := appStoreByID(registry.Database, ctx, decoded.Value.AppID)
	if app.Error != nil {
		slog.Error("load registered app", "app", transport.LogText(decoded.Value.AppID), "error", app.Error)
		transport.WriteError(writer, 500, "app registration failed")
		return
	}
	transport.WriteJSON(writer, 200, app.Value)
}

func appHTTPRegisterSigned(registry Registry, writer http.ResponseWriter, request *http.Request) {
	decoded := appHTTPReadSignedRegistration(writer, request, registry.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		transport.WriteError(writer, 400, decoded.Error.Error())
		return
	}
	value := decoded.Value
	var nodeScope netutil.NetworkScope
	nodeScope.LANOnly = registry.Configuration.NodeLANOnly
	nodeScope.Networks = registry.Configuration.NodeLANNetworks
	if !catalog.AppNetworkAllowed(nodeScope, value.Manifest) || value.Manifest.RegistrationNodeID != "" && value.Manifest.RegistrationNodeID != registry.NodeID {
		transport.WriteError(writer, 403, "app manifest is restricted to its local node and LAN")
		return
	}
	verified := catalog.Verify(value, registry.Configuration.NodeRegistryPublicKey)
	if verified.Authentication.Error != nil || verified.Authentication.Status != 0 {
		authn.Respond(writer, registry.Counters, verified.Authentication)
		return
	}
	ctx := request.Context()
	err := appStoreUpsertSignedManifest(registry.Database, ctx, value.Manifest, verified.Value, verified.Hash, value.ManifestSignature, value.ApprovalSignature)
	if errors.Is(err, ErrManifestOutdated) {
		transport.WriteError(writer, 409, err.Error())
		return
	}
	if err != nil {
		slog.Error("register signed app manifest", "app", transport.LogText(value.Manifest.AppID), "error", err)
		transport.WriteError(writer, 500, "app registration failed")
		return
	}
	app := appStoreByID(registry.Database, ctx, value.Manifest.AppID)
	if app.Error != nil {
		slog.Error("load signed app manifest", "app", transport.LogText(value.Manifest.AppID), "error", app.Error)
		transport.WriteError(writer, 500, "app registration failed")
		return
	}
	transport.WriteJSON(writer, 200, app.Value)
}

func appHTTPGrants(registry Registry, writer http.ResponseWriter, request *http.Request) {
	user := appHTTPBearer(registry, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	ctx := request.Context()
	if request.Method == "POST" {
		decoded := appHTTPReadGrant(writer, request, registry.Configuration.MaxBodyBytes)
		if decoded.Error != nil {
			transport.WriteError(writer, 400, decoded.Error.Error())
			return
		}
		created := appGrantsCreate(registry.Database, ctx, user.Value, decoded.Value, registry.MissingUser)
		if created.Error != nil {
			appHTTPGrantFailure(writer, user.Value, created.Error, "create app grant")
			return
		}
		transport.WriteJSON(writer, 201, created.Value)
		return
	}
	listed := appGrantsList(registry.Database, ctx, user.Value)
	if listed.Error != nil {
		slog.Error("list app grants", "user", transport.LogText(user.Value), "error", listed.Error)
		transport.WriteError(writer, 500, "app grants failed")
		return
	}
	var value protocol.AppGrantsResponse
	value.Grants = listed.Value
	transport.WriteJSON(writer, 200, value)
}

func appHTTPGrantSigned(registry Registry, writer http.ResponseWriter, request *http.Request) {
	user := appHTTPBearer(registry, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	decoded := appHTTPReadSignedGrant(writer, request, registry.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		transport.WriteError(writer, 400, decoded.Error.Error())
		return
	}
	value := decoded.Value
	encoded := wire.MarshalJSON(value.Grant)
	if encoded.Error != nil {
		transport.WriteError(writer, 400, "invalid app grant")
		return
	}
	hash := signing.SHA256Hex(encoded.Value)
	if value.Tx.BodySHA256 != "" && value.Tx.BodySHA256 != hash {
		transport.WriteError(writer, 400, "signed transaction body hash must cover grant payload")
		return
	}
	if value.Tx.BodySHA256 == "" {
		value.Tx.BodySHA256 = hash
	}
	ctx := request.Context()
	verified := signedTxVerify(registry.Database, ctx, request, encoded.Value, value.Tx, user.Value, value.Grant.TargetAppID, registry.Verify, registry.ReplayError)
	if verified.Error != nil || verified.Status != 0 {
		authn.Respond(writer, registry.Counters, verified)
		return
	}
	completed := false
	defer appHTTPForgetOnFailure(registry.Database, ctx, value.Tx, &completed)
	created := appGrantsCreate(registry.Database, ctx, user.Value, value.Grant, registry.MissingUser)
	if created.Error != nil {
		appHTTPGrantFailure(writer, user.Value, created.Error, "create signed app grant")
		return
	}
	completed = true
	transport.WriteJSON(writer, 201, created.Value)
}

func appHTTPGrantRoute(registry Registry, writer http.ResponseWriter, request *http.Request) {
	user := appHTTPBearer(registry, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	id := strings.Trim(strings.TrimPrefix(request.URL.Path, "/api/v1/account/app-grants/"), "/")
	if id == "" {
		transport.WriteError(writer, 404, "app grant not found")
		return
	}
	err := appGrantsRevoke(registry.Database, request.Context(), user.Value, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			transport.WriteError(writer, 404, "app grant not found")
			return
		}
		slog.Error("revoke app grant", "user", transport.LogText(user.Value), "grant", transport.LogText(id), "error", err)
		transport.WriteError(writer, 500, "app grant failed")
		return
	}
	var value StatusResponse
	value.Status = "revoked"
	transport.WriteJSON(writer, 200, value)
}

func appHTTPRecords(registry Registry, writer http.ResponseWriter, request *http.Request) {
	user := appHTTPBearer(registry, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	query := request.URL.Query()
	source := strings.TrimSpace(query.Get("source_app_id"))
	target := strings.TrimSpace(query.Get("target_app_id"))
	prefix := strings.TrimSpace(query.Get("collection_prefix"))
	if !wire.ValidNamespace(source) || !wire.ValidNamespace(target) || !protocol.ScopeValidCollectionPrefix(prefix) {
		transport.WriteError(writer, 400, "invalid app records query")
		return
	}
	header := signedTxReadHeader(request)
	if header.Authentication.Error != nil || header.Authentication.Status != 0 {
		authn.Respond(writer, registry.Counters, header.Authentication)
		return
	}
	ctx := request.Context()
	var emptyBody []byte
	verified := signedTxVerify(registry.Database, ctx, request, emptyBody, header.Value, user.Value, target, registry.Verify, registry.ReplayError)
	if verified.Error != nil || verified.Status != 0 {
		authn.Respond(writer, registry.Counters, verified)
		return
	}
	completed := false
	defer appHTTPForgetOnFailure(registry.Database, ctx, header.Value, &completed)
	records := appGrantsAuthorizedRecords(registry.Database, ctx, user.Value, source, target, prefix, registry.ScopeNotOwned, registry.MissingUser)
	if records.Error != nil {
		if errors.Is(records.Error, registry.MissingUser) {
			transport.WriteError(writer, 403, "app grant required")
			return
		}
		if errors.Is(records.Error, registry.ScopeNotOwned) {
			transport.WriteError(writer, 400, "source app does not own collection scope")
			return
		}
		if errors.Is(records.Error, sql.ErrNoRows) {
			transport.WriteError(writer, 404, "app not found")
			return
		}
		slog.Error("read app records", "user", transport.LogText(user.Value), "source_app", transport.LogText(source), "target_app", transport.LogText(target), "error", records.Error)
		transport.WriteError(writer, 500, "app records failed")
		return
	}
	completed = true
	var value protocol.AppRecordsResponse
	value.Records = records.Value
	transport.WriteJSON(writer, 200, value)
}
