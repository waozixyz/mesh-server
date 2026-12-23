// OpenAPI oracle from 8f38545 and the public dashboard response contract.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"

	"mesh/internal/docs"
	"mesh/internal/protocol"
	"mesh/internal/transport"
)

func (s *Server) baselineHandleDocs(w http.ResponseWriter, r *http.Request, read func(context.Context, string) (PublicStats, error)) {
	if r.URL.Path != "/" {
		transport.WriteError(w, http.StatusNotFound, "not found")
		return
	}
	stats, err := read(r.Context(), s.Cfg.DBPath)
	statusHTML := `<p role="status">Stats are temporarily unavailable.</p>`
	if err != nil {
		slog.Error("load public stats", "error", err)
	} else {
		var warningClass, warning string
		if stats.RateLimitedRequests != 0 {
			warningClass = " warning"
			warning = `<p class="note warning">Possible spam or repeated retries.</p>`
		}
		var fraction float64
		if stats.StorageUsedBytes > 0 {
			fraction = float64(stats.StorageUsedBytes) / float64(stats.StorageUsedBytes+stats.AvailableBytes)
		}
		statusHTML = fmt.Sprintf(docs.StatsFormat, stats.UserCount, stats.Active24h, stats.Active7d, stats.Active30d,
			storageSize(stats.StorageUsedBytes), storageSize(stats.AvailableBytes), fraction,
			stats.SyncRequests, warningClass, stats.RateLimitedRequests, warning)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, docs.PageHeader, statusHTML, docs.PageFooter)
}

// baselineOpenAPISpecJSON marshals the spec once; it is static per process, and
// rebuilding the map tree per request was pure waste.
var baselineOpenAPISpecJSON = sync.OnceValue(func() []byte {
	encoded, err := json.Marshal(baselineOpenAPISpec())
	if err != nil {
		panic(fmt.Sprintf("marshal openapi spec: %v", err))
	}
	return append(encoded, '\n')
})

func (s *Server) baselineHandleOpenAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/vnd.oai.openapi+json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(baselineOpenAPISpecJSON())
}

func baselineOpenAPISpec() map[string]any {
	result := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Mesh API",
			"version":     "1.0.0",
			"description": "Mesh-native sync API for app-owned data. Protocol v1 through v5 remain valid through 2027-12-12; after any future deprecation, the immediately previous version stays valid for at least one additional year.",
			"x-mesh-protocol-policy": map[string]any{
				"min_supported_protocol":          MinSupportedProtocol,
				"latest_protocol":                 LatestProtocol,
				"v1_v5_valid_through":             protocol.CompatibilityDeadline,
				"previous_version_grace_days_min": protocol.PreviousVersionGraceDays,
			},
			"x-ksync-protocol-policy": map[string]any{
				"min_supported_protocol":          MinSupportedProtocol,
				"latest_protocol":                 LatestProtocol,
				"v1_v5_valid_through":             protocol.CompatibilityDeadline,
				"previous_version_grace_days_min": protocol.PreviousVersionGraceDays,
			},
		},
		"paths": map[string]any{
			"/healthz": map[string]any{
				"get": map[string]any{
					"summary": "Health check",
					"responses": map[string]any{
						"200": map[string]any{"description": "Server is healthy"},
					},
				},
			},
			"/readyz": map[string]any{
				"get": map[string]any{
					"summary": "Readiness check",
					"responses": map[string]any{
						"200": map[string]any{"description": "Server is ready for production traffic"},
						"503": map[string]any{"description": "Server is not ready"},
					},
				},
			},
			"/api/v1/node": map[string]any{
				"get": map[string]any{
					"summary": "Node metadata",
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Node protocol bounds, capabilities, known peer nodes, and aggregate usage counts",
							"content": map[string]any{
								"application/json": map[string]any{
									"schema": map[string]any{"$ref": "#/components/schemas/NodeInfoResponse"},
								},
							},
						},
					},
				},
			},
			"/api/v1/node/pairing/invites": map[string]any{
				"post": map[string]any{
					"summary":     "Create a signed node-pairing invite",
					"description": "Operator-only. The invite contains the node identity, addresses, expiry, and explicit replication policy.",
					"responses": map[string]any{
						"200": map[string]any{"description": "Signed pairing invite"},
						"403": map[string]any{"description": "Operator authorization required"},
					},
				},
			},
			"/api/v1/node/pairing/accept": map[string]any{
				"post": map[string]any{
					"summary":     "Accept a signed node-pairing invite",
					"description": "Operator-only. Verifies the invite, pins the peer key and policy, and rejects expired or reused invites.",
					"responses": map[string]any{
						"200": map[string]any{"description": "Trusted peer"},
						"400": map[string]any{"description": "Invalid or expired invite"},
						"409": map[string]any{"description": "Invite already consumed"},
					},
				},
			},
			"/api/v1/node/pairing/complete": map[string]any{
				"post": map[string]any{
					"summary":     "Complete reciprocal node pairing",
					"description": "Verifies a signed acceptance against a locally issued, single-use invite and stores the accepting peer with the inverse directional policy.",
					"responses": map[string]any{
						"200": map[string]any{"description": "Reciprocal peer trust established"},
						"400": map[string]any{"description": "Invalid invite or acceptance signature"},
						"409": map[string]any{"description": "Invite missing, expired, or already claimed"},
					},
				},
			},
			"/api/v1/node/peers": map[string]any{
				"get": map[string]any{
					"summary": "List paired peer nodes",
					"responses": map[string]any{
						"200": map[string]any{"description": "Trusted peers and their approved scopes"},
						"403": map[string]any{"description": "Operator authorization required"},
					},
				},
			},
			"/api/v1/namespaces": map[string]any{
				"post": map[string]any{
					"summary": "Create a local trust-space naming authority",
					"responses": map[string]any{
						"200": map[string]any{"description": "New trust space"},
						"403": map[string]any{"description": "Operator authorization required"},
					},
				},
			},
			"/api/v1/namespaces/claims": map[string]any{
				"post": map[string]any{
					"summary": "Sign or update a trust-space name claim",
					"responses": map[string]any{
						"200": map[string]any{"description": "Signed name claim"},
						"403": map[string]any{"description": "Operator authorization required"},
					},
				},
			},
			"/api/v1/namespaces/resolve": map[string]any{
				"get": map[string]any{
					"summary":     "Resolve a signed trust-space name",
					"description": "Accepts space_id and name query parameters. Trust spaces are local views and do not replace public DNS.",
					"responses": map[string]any{
						"200": map[string]any{"description": "Signed service claim"},
						"404": map[string]any{"description": "Name not found"},
					},
				},
			},
			"/api/v1/node/mesh/export": map[string]any{
				"post": map[string]any{
					"summary":     "Export approved mesh data to a trusted peer node",
					"description": "Requires a signed paired-node request or the migration node token. The response is filtered by the requested and paired sync policies.",
					"responses": map[string]any{
						"200": map[string]any{"description": "Policy-filtered app manifests, encrypted records, tombstones, and names"},
						"401": map[string]any{"description": "Invalid node token"},
						"503": map[string]any{"description": "Node sync is not configured"},
					},
				},
			},
			"/api/v1/node/mesh/import": map[string]any{
				"post": map[string]any{
					"summary":     "Import approved mesh data from a trusted peer node",
					"description": "Requires a signed paired-node request or the migration node token. Incoming objects are signature-checked, scope-checked, and applied idempotently.",
					"responses": map[string]any{
						"200": map[string]any{"description": "Import result"},
						"400": map[string]any{"description": "Invalid record payload"},
						"401": map[string]any{"description": "Invalid node token"},
						"503": map[string]any{"description": "Node sync is not configured"},
					},
				},
			},
			"/metrics": map[string]any{
				"get": map[string]any{
					"summary": "Prometheus metrics",
					"responses": map[string]any{
						"200": map[string]any{"description": "Prometheus text metrics"},
					},
				},
			},
			"/api/v1/tokens/assets": map[string]any{
				"get": map[string]any{
					"summary": "List token assets",
					"responses": map[string]any{
						"200": map[string]any{"description": "Token assets"},
					},
				},
			},
			"/api/v1/tokens/issuer": map[string]any{
				"get": map[string]any{
					"summary": "Get token issuer key",
					"responses": map[string]any{
						"200": map[string]any{"description": "Token issuer"},
					},
				},
			},
			"/api/v1/tokens/products": map[string]any{
				"get": map[string]any{
					"summary": "List configured token products",
					"responses": map[string]any{
						"200": map[string]any{"description": "Token products"},
					},
				},
			},
			"/api/v1/tokens/balance": map[string]any{
				"get": map[string]any{
					"summary":  "Get authenticated token balance",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{
						{"name": "app_id", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Token balance"},
						"401": map[string]any{"description": "Invalid bearer token"},
					},
				},
			},
			"/api/v1/tokens/ledger": map[string]any{
				"get": map[string]any{
					"summary":  "List authenticated token receipts",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{
						{"name": "since", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
						{"name": "app_id", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Token ledger events"},
					},
				},
			},
			"/api/v1/tokens/activity": map[string]any{
				"get": map[string]any{
					"summary":  "List the account's full Dew activity for the profile screen",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{
						{"name": "before_seq", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
						{"name": "limit", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Dew balance and newest-first activity events across every app"},
					},
				},
			},
			"/api/v1/tokens/spend": map[string]any{
				"post": map[string]any{
					"summary":     "Spend tokens",
					"description": "If the app has token policies, this endpoint requires the matching app asset permission. X-Mesh-Tx is validated when present.",
					"security":    []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "Signed debit receipt"},
						"401": map[string]any{"description": "Signed transaction required or rejected"},
						"409": map[string]any{"description": "Insufficient balance"},
					},
				},
			},
			"/api/v1/tokens/purchases/google/verify": map[string]any{
				"post": map[string]any{
					"summary":     "Verify app-store purchase and credit tokens",
					"description": "If the app has token policies, this endpoint requires a purchase permission. X-Mesh-Tx is validated when present.",
					"security":    []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "Signed credit receipt"},
					},
				},
			},
			"/api/v1/tokens/purchases/monero/invoices": map[string]any{
				"post": map[string]any{
					"summary":     "Create direct token invoice",
					"description": "If the app has token policies, this endpoint requires a purchase permission. X-Mesh-Tx is validated when present.",
					"security":    []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"201": map[string]any{"description": "Direct payment invoice"},
					},
				},
			},
			"/api/v1/tokens/purchases/monero/invoices/{id}": map[string]any{
				"get": map[string]any{
					"summary":  "Get or settle direct token invoice",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{
						{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Direct payment invoice status"},
						"404": map[string]any{"description": "Invoice not found"},
					},
				},
			},
			"/api/v1/tokens/purchases/monero/address": map[string]any{
				"get": map[string]any{
					"summary":  "Get permanent Monero purchase address",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "Permanent account payment address and conversion rate"},
					},
				},
			},
			"/api/v1/tokens/purchases/monero/address/{recipient}": map[string]any{
				"get": map[string]any{
					"summary": "Get permanent Monero gift address",
					"parameters": []map[string]any{
						{"name": "recipient", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Resolved recipient and permanent payment address"},
						"404": map[string]any{"description": "Recipient not found"},
					},
				},
			},
			"/api/v1/tokens/purchases/monero/deposits": map[string]any{
				"get": map[string]any{
					"summary":  "List Monero deposits",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "Detected and credited account deposits"},
					},
				},
			},
			"/api/v1/tokens/checkpoints/latest": map[string]any{
				"get": map[string]any{
					"summary": "Get latest signed token checkpoint",
					"responses": map[string]any{
						"200": map[string]any{"description": "Token checkpoint"},
						"404": map[string]any{"description": "No checkpoint exists"},
					},
				},
			},
			"/api/v1/tokens/receipts/{receipt_id}": map[string]any{
				"get": map[string]any{
					"summary": "Get token receipt",
					"parameters": []map[string]any{
						{"name": "receipt_id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Signed token receipt"},
						"404": map[string]any{"description": "Receipt not found"},
					},
				},
			},
			"/api/v1/admin/tokens/manual-credit": map[string]any{
				"post": map[string]any{
					"summary": "Admin credit tokens",
					"responses": map[string]any{
						"200": map[string]any{"description": "Signed credit receipt"},
						"401": map[string]any{"description": "Invalid admin token"},
						"403": map[string]any{"description": "Admin disabled"},
					},
				},
			},
			"/api/v1/admin/tokens/checkpoint": map[string]any{
				"post": map[string]any{
					"summary": "Create signed token checkpoint",
					"responses": map[string]any{
						"200": map[string]any{"description": "Token checkpoint"},
						"401": map[string]any{"description": "Invalid admin token"},
						"403": map[string]any{"description": "Admin disabled"},
					},
				},
			},
			"/api/v1/apps": map[string]any{
				"get": map[string]any{
					"summary": "List registered apps",
					"responses": map[string]any{
						"200": map[string]any{"description": "App registry", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/AppRegistryResponse"}}}},
					},
				},
				"post": map[string]any{
					"summary":     "Register or update an app",
					"description": "Requires the server admin token and matching X-Mesh-Admin header. X-Ksync-Admin remains accepted for compatibility.",
					"responses": map[string]any{
						"200": map[string]any{"description": "Registered app", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/AppRegistration"}}}},
						"401": map[string]any{"description": "Invalid admin token"},
						"403": map[string]any{"description": "Admin registration disabled"},
					},
				},
			},
			"/api/v1/apps/register-signed": map[string]any{
				"post": map[string]any{
					"summary":     "Register or update an app with a signed manifest",
					"description": "The manifest is signed by an active Ed25519 app key and approved by the node registry key configured on this node.",
					"responses": map[string]any{
						"200": map[string]any{"description": "Registered app", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/AppRegistration"}}}},
						"401": map[string]any{"description": "Manifest or node approval signature rejected"},
						"403": map[string]any{"description": "Node registry approval key unavailable"},
					},
				},
			},
			"/api/v1/apps/{app_id}": map[string]any{
				"get": map[string]any{
					"summary": "Get registered app",
					"parameters": []map[string]any{
						{"name": "app_id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "App registration", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/AppRegistration"}}}},
						"404": map[string]any{"description": "App not found"},
					},
				},
				"put": map[string]any{
					"summary":     "Register or update an app",
					"description": "Requires the server admin token and matching X-Mesh-Admin header. X-Ksync-Admin remains accepted for compatibility.",
					"parameters": []map[string]any{
						{"name": "app_id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Registered app", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/AppRegistration"}}}},
					},
				},
			},
			"/api/v1/apps/{app_id}/collections": map[string]any{
				"get": map[string]any{
					"summary": "List app collection prefixes",
					"parameters": []map[string]any{
						{"name": "app_id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Collection prefixes"},
						"404": map[string]any{"description": "App not found"},
					},
				},
			},
			"/api/v1/account/app-grants": map[string]any{
				"get": map[string]any{
					"summary":  "List cross-app grants",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "App grants"},
					},
				},
				"post": map[string]any{
					"summary":  "Create cross-app grant",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"201": map[string]any{"description": "Created app grant"},
						"400": map[string]any{"description": "Invalid or private collection"},
					},
				},
			},
			"/api/v1/account/app-grants/signed": map[string]any{
				"post": map[string]any{
					"summary":     "Create cross-app grant with a signed transaction",
					"description": "The grant payload is bound to an X-Mesh-Tx-equivalent transaction signed by the account key and target app key.",
					"security":    []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"201": map[string]any{"description": "Created app grant"},
						"401": map[string]any{"description": "Signed transaction rejected"},
						"409": map[string]any{"description": "Signed transaction replay"},
					},
				},
			},
			"/api/v1/account/app-records": map[string]any{
				"get": map[string]any{
					"summary":  "Read encrypted records from a granted app collection prefix",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"parameters": []map[string]any{
						{"name": "source_app_id", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
						{"name": "target_app_id", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
						{"name": "collection_prefix", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Encrypted records"},
						"403": map[string]any{"description": "Grant required"},
					},
				},
			},
			"/api/v1/sync/diagnostics": map[string]any{
				"get": map[string]any{
					"summary":  "Inspect sync state for the authenticated account",
					"security": []map[string]any{{"bearerAuth": []string{}}},
					"responses": map[string]any{
						"200": map[string]any{"description": "Sync diagnostic report", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/SyncDiagnosticReport"}}}},
						"401": map[string]any{"description": "Invalid bearer token"},
					},
				},
			},
			"/api/v1/sync/challenge": map[string]any{
				"get": map[string]any{
					"summary": "Issue sync challenge",
					"parameters": []map[string]any{
						{
							"name":     "user_id",
							"in":       "query",
							"required": true,
							"schema":   map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Challenge nonce"},
						"400": map[string]any{"description": "Invalid user id"},
					},
				},
			},
			"/api/v1/sync/logout": map[string]any{
				"post": map[string]any{
					"summary":     "Revoke current bearer session",
					"description": "Revokes the authenticated bearer session and disconnects its active sync sockets. Future requests require a fresh login.",
					"parameters":  baselineBearerHeaderParameters(),
					"responses": map[string]any{
						"200": map[string]any{"description": "Bearer session revoked"},
						"401": map[string]any{"description": "Bearer session is missing, expired or revoked"},
					},
				},
			},
			"/api/v1/sync/login": map[string]any{
				"post": map[string]any{
					"summary":     "Create bearer token",
					"description": "Body is signed through X-Mesh-Signature over the exact raw request body bytes. Legacy X-Ksync-Signature and X-Inbe-Signature headers remain accepted. The response includes server_time for client token-expiry clock skew compensation.",
					"parameters":  baselineSignedHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/LoginRequest"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Bearer token issued", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/LoginResponse"}}}},
						"400": map[string]any{"description": "Invalid request or missing challenge"},
						"401": map[string]any{"description": "Signature rejected"},
						"403": map[string]any{"description": "This key's account was deleted and is still on hold until held_until (error: account deleted). Ask its owner, then log in with restore."},
					},
				},
			},
			"/api/v1/sync": map[string]any{
				"post": map[string]any{
					"summary":     "Apply sync changes",
					"description": "Applies typed sync changes for existing clients. Protocol v6 requires app_id plus X-Mesh-Tx. If the JSON body has v, nonce, and ciphertext fields, Mesh stores and relays it as an opaque encrypted envelope authenticated by bearer token.",
					"parameters":  baselineSyncHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"oneOf": []map[string]any{
								{"$ref": "#/components/schemas/SyncRequest"},
								{"$ref": "#/components/schemas/EncryptedSyncEnvelope"},
							}}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Changes applied", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/SyncResponse"}}}},
						"400": map[string]any{"description": "Invalid request or missing challenge"},
						"401": map[string]any{"description": "Bearer token rejected"},
					},
				},
			},
			"/api/v1/sync/ws": map[string]any{
				"get": map[string]any{
					"summary":     "Subscribe to sync change events",
					"description": "WebSocket endpoint. Send Authorization: Bearer <auth_token>. Browser clients may use Sec-WebSocket-Protocol: mesh-sync-v1, bearer.<auth_token>. Legacy daochi-sync-v1, ksync-sync-v1 and inbe-sync-v1 remain accepted. The server emits sync_ready after connect and sync_changed whenever another client applies changes.",
					"parameters": []map[string]any{
						{
							"name":        "Authorization",
							"in":          "header",
							"required":    true,
							"description": "Bearer auth token returned by POST /api/v1/sync/login.",
							"schema":      map[string]any{"type": "string"},
						},
					},
					"responses": map[string]any{
						"101": map[string]any{"description": "WebSocket upgrade accepted"},
						"400": map[string]any{"description": "Invalid websocket handshake"},
						"401": map[string]any{"description": "Bearer token rejected"},
					},
				},
			},
			"/api/v1/account": map[string]any{
				"delete": map[string]any{
					"summary":     "Delete remote account data",
					"description": "Legacy signed deletion endpoint kept for older clients. New clients should use POST /api/v1/account/delete.",
					"parameters":  baselineSignedHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/DeleteRequest"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Remote data deleted"},
						"400": map[string]any{"description": "Invalid request or missing challenge"},
						"401": map[string]any{"description": "Signature rejected"},
					},
				},
			},
			"/api/v1/account/delete": map[string]any{
				"post": map[string]any{
					"summary":     "Delete remote account data",
					"description": "Deletes server-side mirrored data for the signed account without uploading the private key. The account stops syncing, counting toward storage and appearing to others at once; its data is kept on hold for 30 days and then deleted permanently. Logging in again with restore set brings it back while it is on hold.",
					"parameters":  baselineSignedHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/DeleteRequest"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Remote data deleted"},
						"400": map[string]any{"description": "Invalid request or missing challenge"},
						"401": map[string]any{"description": "Signature rejected"},
					},
				},
			},
			"/api/v1/account/export": map[string]any{
				"get": map[string]any{
					"summary":     "Export authenticated account data",
					"description": "Bearer-authenticated read-only dump of all Mesh rows owned by or directly attached to the authenticated account. Clients generate account key exports locally.",
					"parameters":  baselineBearerHeaderParameters(),
					"responses": map[string]any{
						"200": map[string]any{"description": "Account data export"},
						"401": map[string]any{"description": "Bearer token rejected"},
						"404": map[string]any{"description": "Sync account not found"},
					},
				},
			},
			"/api/v1/account/devices": map[string]any{
				"get": map[string]any{
					"summary":     "List account device keys",
					"description": "Lists installation keys registered by the authenticated account.",
					"parameters":  baselineBearerHeaderParameters(),
					"responses": map[string]any{
						"200": map[string]any{"description": "Registered device keys"},
						"401": map[string]any{"description": "Bearer token rejected"},
					},
				},
				"post": map[string]any{
					"summary":     "Register an account device key",
					"description": "Registers an ML-DSA-44 installation key with an ML-DSA-44 account signature. Older Ed25519 keys are accepted through 2027-12-12 UTC.",
					"parameters":  baselineBearerHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"type": "object"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Device key registered"},
						"400": map[string]any{"description": "Invalid registration"},
						"401": map[string]any{"description": "Account signature rejected"},
						"409": map[string]any{"description": "Registration replay"},
					},
				},
				"delete": map[string]any{
					"summary":     "Revoke an account device key",
					"description": "Revokes an installation key using a fresh ML-DSA-44 account signature.",
					"parameters":  baselineBearerHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"type": "object"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Device key revoked"},
						"400": map[string]any{"description": "Invalid revocation"},
						"401": map[string]any{"description": "Account signature rejected"},
						"409": map[string]any{"description": "Revocation replay"},
					},
				},
			},
			"/api/v1/account/delete-with-key": map[string]any{
				"post": map[string]any{
					"summary":     "Delete remote account using exported key",
					"description": "For mesh-account-key-encrypted-v1 files, decrypt locally, get a fresh nonce from GET /api/v1/sync/challenge?user_id=<user_id_hash>, and send the encrypted export with X-Mesh-Signature. Sign the mesh-sync-v1 message for POST /api/v1/account/delete-with-key using the exact JSON body and the nonce. Legacy plaintext exports remain supported. The account stops syncing and its data goes on hold for 30 days. Sign in with restore set to recover the account during the hold.",
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/DeleteWithKeyRequest"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Remote data deleted"},
						"400": map[string]any{"description": "Invalid request or exported key"},
						"401": map[string]any{"description": "Signature or legacy key rejected"},
						"404": map[string]any{"description": "Sync account not found"},
					},
				},
			},
			"/api/v1/account/alias": map[string]any{
				"post": map[string]any{
					"summary":    "Set account alias",
					"parameters": baselineBearerHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/AliasRequest"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Alias stored"},
						"400": map[string]any{"description": "Invalid alias"},
						"401": map[string]any{"description": "Bearer token rejected"},
						"409": map[string]any{"description": "Alias taken"},
					},
				},
			},
			"/api/v1/account/profile-icon": map[string]any{
				"post": map[string]any{
					"summary":    "Set account profile icon",
					"parameters": baselineBearerHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ProfileIconRequest"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Profile icon stored"},
						"400": map[string]any{"description": "Invalid icon"},
						"401": map[string]any{"description": "Bearer token rejected"},
					},
				},
			},
			"/api/v1/friends": map[string]any{
				"get": map[string]any{
					"summary":     "List accepted friends",
					"description": "Bearer-authenticated. Returns account-level Mesh friends.",
					"parameters":  baselineBearerHeaderParameters(),
					"responses": map[string]any{
						"200": map[string]any{"description": "Friends list"},
						"401": map[string]any{"description": "Bearer token rejected"},
					},
				},
			},
			"/api/v1/friends/requests": map[string]any{
				"get": map[string]any{
					"summary":    "List pending friend requests",
					"parameters": baselineBearerHeaderParameters(),
					"responses": map[string]any{
						"200": map[string]any{"description": "Incoming and outgoing requests"},
						"401": map[string]any{"description": "Bearer token rejected"},
					},
				},
				"post": map[string]any{
					"summary":    "Create friend request",
					"parameters": baselineBearerHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/FriendRequestCreateRequest"}},
						},
					},
					"responses": map[string]any{
						"201": map[string]any{"description": "Friend request created"},
						"404": map[string]any{"description": "Target account not found"},
						"409": map[string]any{"description": "Already friends or self-request"},
					},
				},
			},
			"/api/v1/friends/requests/{request_id}/accept": map[string]any{
				"post": map[string]any{
					"summary":    "Accept friend request",
					"parameters": baselineBearerHeaderParameters(),
					"responses": map[string]any{
						"200": map[string]any{"description": "Request accepted"},
						"401": map[string]any{"description": "Bearer token rejected"},
						"404": map[string]any{"description": "Request not found"},
					},
				},
			},
			"/api/v1/friends/requests/{request_id}/decline": map[string]any{
				"post": map[string]any{
					"summary":    "Decline friend request",
					"parameters": baselineBearerHeaderParameters(),
					"responses": map[string]any{
						"200": map[string]any{"description": "Request declined"},
						"401": map[string]any{"description": "Bearer token rejected"},
						"404": map[string]any{"description": "Request not found"},
					},
				},
			},
			"/api/v1/profile/stats": map[string]any{
				"put": map[string]any{
					"summary":     "Publish app-neutral profile stats",
					"description": "Bearer-authenticated aggregate stats. Mesh stores only app/practice/metric/value rows.",
					"parameters":  baselineBearerHeaderParameters(),
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/ProfileStatsRequest"}},
						},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Stats stored"},
						"400": map[string]any{"description": "Invalid stat namespace"},
					},
				},
			},
			"/api/v1/friends/stats": map[string]any{
				"get": map[string]any{
					"summary":     "List friend leaderboard stats",
					"description": "Returns the caller and accepted friends only.",
					"parameters": append(baselineBearerHeaderParameters(),
						map[string]any{"name": "app", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
						map[string]any{"name": "practice", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
						map[string]any{"name": "metric", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
					),
					"responses": map[string]any{
						"200": map[string]any{"description": "Leaderboard rows"},
						"400": map[string]any{"description": "Invalid stats query"},
					},
				},
			},
		},
		"components": map[string]any{
			"schemas": map[string]any{
				"NodeInfoResponse": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"status":       map[string]any{"type": "string"},
						"base_url":     map[string]any{"type": "string"},
						"capabilities": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"known_nodes":  map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/NodePeer"}},
						"usage":        map[string]any{"$ref": "#/components/schemas/NodeUsage"},
						"storage":      map[string]any{"$ref": "#/components/schemas/NodeStorageUsage"},
						"protocol": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"min_supported": map[string]any{"type": "integer"},
								"latest":        map[string]any{"type": "integer"},
							},
						},
					},
				},
				"NodePeer": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{"type": "string"},
						"url":  map[string]any{"type": "string"},
						"sync": map[string]any{"$ref": "#/components/schemas/NodeSyncPolicy"},
					},
				},
				"NodeSyncPolicy": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"direction":   map[string]any{"type": "string", "enum": []string{"pull", "push", "bidirectional", "none"}},
						"apps":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"collections": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"data":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
				},
				"NodeUsage": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"registered_users":                    map[string]any{"type": "integer"},
						"active_users_30d":                    map[string]any{"type": "integer"},
						"registered_clients":                  map[string]any{"type": "integer"},
						"active_clients_30d":                  map[string]any{"type": "integer"},
						"connected_users":                     map[string]any{"type": "integer"},
						"connected_websocket_clients":         map[string]any{"type": "integer"},
						"recent_activity_window_days":         map[string]any{"type": "integer"},
						"websocket_connection_limit_per_user": map[string]any{"type": "integer"},
					},
				},
				"NodeStorageUsage": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"database_file_bytes":           map[string]any{"type": "integer"},
						"database_wal_bytes":            map[string]any{"type": "integer"},
						"database_shm_bytes":            map[string]any{"type": "integer"},
						"database_total_bytes":          map[string]any{"type": "integer"},
						"sqlite_page_bytes":             map[string]any{"type": "integer"},
						"logical_bytes":                 map[string]any{"type": "integer"},
						"encrypted_record_bytes":        map[string]any{"type": "integer"},
						"encrypted_payload_bytes":       map[string]any{"type": "integer"},
						"unassigned_bytes":              map[string]any{"type": "integer"},
						"unassigned_encrypted_payloads": map[string]any{"$ref": "#/components/schemas/StorageBucketUsage"},
						"apps":                          map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/AppStorageUsage"}},
					},
				},
				"AppStorageUsage": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"app_id":        map[string]any{"type": "string"},
						"display_name":  map[string]any{"type": "string"},
						"logical_bytes": map[string]any{"type": "integer"},
						"record_bytes":  map[string]any{"type": "integer"},
						"record_count":  map[string]any{"type": "integer"},
						"collections":   map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/CollectionStorageUsage"}},
					},
				},
				"CollectionStorageUsage": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"collection_prefix": map[string]any{"type": "string"},
						"collection":        map[string]any{"type": "string"},
						"logical_bytes":     map[string]any{"type": "integer"},
						"record_bytes":      map[string]any{"type": "integer"},
						"record_count":      map[string]any{"type": "integer"},
					},
				},
				"StorageBucketUsage": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"logical_bytes": map[string]any{"type": "integer"},
						"count":         map[string]any{"type": "integer"},
					},
				},
				"FriendRequestCreateRequest": map[string]any{
					"type":     "object",
					"required": []string{"target"},
					"properties": map[string]any{
						"target": map[string]any{"type": "string", "description": "Alias with optional @ prefix or 64-character public ID hash."},
					},
				},
				"ProfileStatsRequest": map[string]any{
					"type":     "object",
					"required": []string{"app", "metrics"},
					"properties": map[string]any{
						"app":     map[string]any{"type": "string"},
						"metrics": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/ProfileMetric"}},
					},
				},
				"ProfileMetric": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"practice":   map[string]any{"type": "string"},
						"metric":     map[string]any{"type": "string"},
						"value":      map[string]any{"type": "number"},
						"label":      map[string]any{"type": "string"},
						"local_date": map[string]any{"type": "integer"},
					},
				},
				"AppRegistryResponse": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"apps": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/AppRegistration"}},
					},
				},
				"AppRegistration": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"app_id":                       map[string]any{"type": "string"},
						"display_name":                 map[string]any{"type": "string"},
						"description":                  map[string]any{"type": "string"},
						"homepage_url":                 map[string]any{"type": "string"},
						"source_url":                   map[string]any{"type": "string"},
						"status":                       map[string]any{"type": "string"},
						"app_schema_version":           map[string]any{"type": "integer"},
						"min_supported_client_version": map[string]any{"type": "string"},
						"current_client_version":       map[string]any{"type": "string"},
						"compatibility_until":          map[string]any{"type": "string", "format": "date"},
						"manifest_version":             map[string]any{"type": "integer"},
						"manifest_hash":                map[string]any{"type": "string"},
						"manifest_expires_at":          map[string]any{"type": "integer"},
						"collections":                  map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/AppCollection"}},
						"capabilities":                 map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"features":                     map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/AppFeature"}},
						"legacy_protocols":             map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/LegacyProtocol"}},
						"keys":                         map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/AppKey"}},
						"token_policies":               map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/TokenPolicy"}},
					},
				},
				"AppCollection": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"collection_prefix": map[string]any{"type": "string"},
						"visibility":        map[string]any{"type": "string"},
						"schema_version":    map[string]any{"type": "integer"},
						"description":       map[string]any{"type": "string"},
					},
				},
				"AppFeature": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":                 map[string]any{"type": "string"},
						"collections":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"requires_signed_tx": map[string]any{"type": "boolean"},
						"description":        map[string]any{"type": "string"},
					},
				},
				"LegacyProtocol": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":        map[string]any{"type": "string"},
						"version":     map[string]any{"type": "integer"},
						"status":      map[string]any{"type": "string"},
						"valid_until": map[string]any{"type": "string", "format": "date"},
					},
				},
				"AppKey": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"key_id":     map[string]any{"type": "string"},
						"algorithm":  map[string]any{"type": "string"},
						"public_key": map[string]any{"type": "string"},
						"purpose":    map[string]any{"type": "string"},
						"status":     map[string]any{"type": "string"},
						"expires_at": map[string]any{"type": "integer"},
					},
				},
				"TokenPolicy": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"asset_id":              map[string]any{"type": "string"},
						"permission":            map[string]any{"type": "string"},
						"status":                map[string]any{"type": "string"},
						"legacy_unsigned_until": map[string]any{"type": "integer", "format": "int64"},
					},
				},
				"LoginRequest": map[string]any{
					"type":     "object",
					"required": []string{"user_id_hash", "client_id"},
					"properties": map[string]any{
						"user_id_hash": map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
						"client_id":    map[string]any{"type": "string"},
						"public_key":   map[string]any{"type": "string", "description": "ML-DSA-44 public key as hex or base64; required on first login."},
						"restore":      map[string]any{"type": "boolean", "description": "Bring back this key's deleted account while it is on hold, before any new data. Without it, a login during the hold is refused with 403."},
					},
				},
				"SyncRequest": map[string]any{
					"type":     "object",
					"required": []string{"user_id_hash"},
					"properties": map[string]any{
						"protocol_version":     map[string]any{"type": "integer", "description": "Use 5 for encrypted-record primary private data, or 4 for encrypted-record dual-write transition support. Version 3 clean hierarchical data responses and versions 1-2 legacy clients remain supported."},
						"app_id":               map[string]any{"type": "string", "description": "Optional through protocol v5. Future protocol v6 requires a registered app_id and registered encrypted record collections."},
						"client_capabilities":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"include_legacy_data":  map[string]any{"type": "boolean", "description": "Protocol v5 opt-in for receiving legacy typed private rows alongside encrypted records."},
						"user_id_hash":         map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
						"client_id":            map[string]any{"type": "string"},
						"client_clock":         map[string]any{"type": "integer"},
						"since_server_version": map[string]any{"type": "integer"},
						"public_key":           map[string]any{"type": "string", "description": "ML-DSA-44 public key as hex or base64; required on first sync."},
						"habits":               map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Habit"}},
						"habit_days":           map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/HabitDay"}},
						"sessions":             map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Session"}},
						"ops":                  map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/SyncOp"}},
						"encrypted_records":    map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/EncryptedRecord"}},
					},
				},
				"EncryptedSyncEnvelope": map[string]any{
					"type":        "object",
					"description": "Opaque whole-payload encrypted sync envelope. Mesh authenticates the account and relays the JSON body unchanged as encrypted_payloads.",
					"required":    []string{"v", "nonce", "ciphertext"},
					"properties": map[string]any{
						"v":          map[string]any{"type": "integer", "enum": []int{1, 2}},
						"nonce":      map[string]any{"type": "string"},
						"ciphertext": map[string]any{"type": "string"},
					},
					"additionalProperties": true,
				},
				"LoginResponse": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"status":             map[string]any{"type": "string"},
						"auth_token":         map[string]any{"type": "string"},
						"expires_in_seconds": map[string]any{"type": "integer"},
						"server_time":        map[string]any{"type": "integer", "description": "Unix seconds from the server clock. Clients can use it to compensate for local clock skew while caching bearer tokens."},
						"account_alias":      map[string]any{"type": "string"},
						"profile_icon":       map[string]any{"type": "integer"},
						"held_until":         map[string]any{"type": "integer", "description": "Unix seconds when this key's deleted account, still on hold, is deleted permanently. Absent when nothing is on hold."},
					},
				},
				"SyncResponse": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"protocol_version":                      map[string]any{"type": "integer"},
						"status":                                map[string]any{"type": "string"},
						"server_capabilities":                   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"transition_mode":                       map[string]any{"type": "string"},
						"server_version":                        map[string]any{"type": "integer"},
						"server_clock":                          map[string]any{"type": "integer"},
						"changes":                               map[string]any{"type": "object", "description": "Legacy v1/v2 table-array changes."},
						"data":                                  map[string]any{"$ref": "#/components/schemas/CleanData"},
						"logs":                                  map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/SyncLog"}},
						"deletes":                               map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/SyncLog"}},
						"encrypted_payloads":                    map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/EncryptedPayload"}},
						"encrypted_payloads_next_since_version": map[string]any{"type": "integer"},
						"encrypted_payloads_truncated":          map[string]any{"type": "boolean"},
						"upgrade_notice":                        map[string]any{"type": "string"},
						"min_supported_protocol":                map[string]any{"type": "integer"},
						"latest_protocol":                       map[string]any{"type": "integer", "description": "Negotiated protocol for legacy clients; not an app release indicator."},
						"server_latest_protocol":                map[string]any{"type": "integer", "description": "Newest server protocol capability; not an app release indicator."},
						"legacy_clients":                        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"diagnostics":                           map[string]any{"$ref": "#/components/schemas/SyncDiagnostics"},
					},
				},
				"CleanData": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"habits":            map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Habit"}},
						"habit_days":        map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/CleanHabitDay"}},
						"sessions":          map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Session"}},
						"meditation_logs":   map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/MeditationLog"}},
						"social_cache":      map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/SocialCache"}},
						"encrypted_records": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/EncryptedRecord"}},
					},
				},
				"DeleteRequest": map[string]any{
					"type":     "object",
					"required": []string{"user_id_hash"},
					"properties": map[string]any{
						"user_id_hash": map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
					},
				},
				"DeleteWithKeyRequest": map[string]any{
					"type":     "object",
					"required": []string{"user_id_hash", "exported_key"},
					"properties": map[string]any{
						"user_id_hash": map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
						"exported_key": map[string]any{"type": "string", "description": "Full text of the encrypted mesh-account-key-encrypted-v1 export or an existing legacy plaintext export. The encrypted export public_id must match user_id_hash."},
					},
				},
				"AliasRequest": map[string]any{
					"type":     "object",
					"required": []string{"user_id_hash", "alias"},
					"properties": map[string]any{
						"user_id_hash": map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
						"alias":        map[string]any{"type": "string", "description": "Account alias (4-32 characters from a-z, 0-9 and underscore; normalized lowercase)."},
					},
				},
				"ProfileIconRequest": map[string]any{
					"type":     "object",
					"required": []string{"user_id_hash", "profile_icon"},
					"properties": map[string]any{
						"user_id_hash": map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
						"profile_icon": map[string]any{"type": "integer", "description": "Icon selector value."},
					},
				},
				"Habit": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":              map[string]any{"type": "string"},
						"name":            map[string]any{"type": "string"},
						"color_r":         map[string]any{"type": "integer"},
						"color_g":         map[string]any{"type": "integer"},
						"color_b":         map[string]any{"type": "integer"},
						"sync_mode":       map[string]any{"type": "integer"},
						"sync_activity":   map[string]any{"type": "integer"},
						"counter_enabled": map[string]any{"type": "integer"},
						"sort_order":      map[string]any{"type": "integer"},
						"deleted_at":      map[string]any{"type": "integer"},
						"updated_at":      map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"HabitDay": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"habit_id":   map[string]any{"type": "string"},
						"local_date": map[string]any{"type": "integer"},
						"completed":  map[string]any{"type": "boolean"},
						"count":      map[string]any{"type": "integer"},
						"updated_at": map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"CleanHabitDay": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"habit_id":   map[string]any{"type": "string"},
						"habit_name": map[string]any{"type": "string"},
						"local_date": map[string]any{"type": "integer"},
						"completed":  map[string]any{"type": "boolean"},
						"count":      map[string]any{"type": "integer"},
						"updated_at": map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"Session": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":          map[string]any{"type": "string"},
						"started_at":  map[string]any{"type": "string", "format": "date-time"},
						"local_date":  map[string]any{"type": "integer"},
						"topic":       map[string]any{"type": "string"},
						"activity":    map[string]any{"type": "integer"},
						"source":      map[string]any{"type": "string"},
						"rounds_hash": map[string]any{"type": "string"},
						"mood_before": map[string]any{"type": "integer"},
						"mood_after":  map[string]any{"type": "integer"},
						"energy":      map[string]any{"type": "integer"},
						"stress":      map[string]any{"type": "integer"},
						"note":        map[string]any{"type": "string"},
						"tags":        map[string]any{"type": "string"},
						"deleted_at":  map[string]any{"type": "integer"},
						"updated_at":  map[string]any{"type": "string", "format": "date-time"},
						"rounds":      map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/SessionRound"}},
					},
				},
				"SessionRound": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"round_index":  map[string]any{"type": "integer"},
						"breaths":      map[string]any{"type": "integer"},
						"hold_seconds": map[string]any{"type": "integer"},
					},
				},
				"MeditationLog": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id":               map[string]any{"type": "string"},
						"session_id":       map[string]any{"type": "string"},
						"duration_seconds": map[string]any{"type": "integer"},
						"completed_at":     map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"SocialCache": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"kind":       map[string]any{"type": "string"},
						"json":       map[string]any{"type": "object"},
						"updated_at": map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"EncryptedRecord": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"collection":     map[string]any{"type": "string"},
						"id":             map[string]any{"type": "string"},
						"key_id":         map[string]any{"type": "string"},
						"nonce":          map[string]any{"type": "string"},
						"ciphertext":     map[string]any{"type": "string"},
						"updated_at":     map[string]any{"type": "string", "format": "date-time"},
						"deleted_at":     map[string]any{"type": "integer"},
						"content_hash":   map[string]any{"type": "string", "description": "Optional lowercase SHA-256 hex hash of the canonical plaintext or ciphertext selected by the client protocol."},
						"schema_version": map[string]any{"type": "integer"},
						"parent_id":      map[string]any{"type": "string"},
					},
				},
				"EncryptedPayload": map[string]any{
					"type":        "object",
					"description": "Opaque encrypted envelope stored and relayed by server version.",
					"properties": map[string]any{
						"id":             map[string]any{"type": "integer"},
						"client_id":      map[string]any{"type": "string"},
						"payload":        map[string]any{"$ref": "#/components/schemas/EncryptedSyncEnvelope"},
						"created_at":     map[string]any{"type": "string", "format": "date-time"},
						"server_version": map[string]any{"type": "integer"},
					},
				},
				"SyncDiagnostics": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"snapshot_reason":                map[string]any{"type": "string"},
						"requested_since_server_version": map[string]any{"type": "integer"},
						"effective_since_server_version": map[string]any{"type": "integer"},
						"client_clock":                   map[string]any{"type": "integer"},
						"compacted_through_version":      map[string]any{"type": "integer"},
						"has_local_changes":              map[string]any{"type": "boolean"},
						"accepted_ops":                   map[string]any{"type": "integer"},
						"remote_ops":                     map[string]any{"type": "integer"},
						"applied_input":                  map[string]any{"type": "object"},
						"returned_changes":               map[string]any{"type": "object"},
					},
				},
				"SyncDiagnosticReport": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"status":                     map[string]any{"type": "string"},
						"user_id_hash":               map[string]any{"type": "string"},
						"server_version":             map[string]any{"type": "integer"},
						"state_hash":                 map[string]any{"type": "string"},
						"compacted_through_version":  map[string]any{"type": "integer"},
						"table_counts":               map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer"}},
						"encrypted_payload_bytes":    map[string]any{"type": "integer"},
						"legacy_clients":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"active_websocket_supported": map[string]any{"type": "boolean"},
						"recent_sync_audit":          map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/SyncAuditEntry"}},
						"recent_encrypted_payloads":  map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/EncryptedPayload"}},
					},
				},
				"SyncAuditEntry": map[string]any{
					"type":        "object",
					"description": "Metadata-only recent sync summary. It does not include typed payload contents or decrypted envelope contents.",
					"properties": map[string]any{
						"id":                      map[string]any{"type": "integer"},
						"user_id_hash":            map[string]any{"type": "string"},
						"client_id":               map[string]any{"type": "string"},
						"app_id":                  map[string]any{"type": "string"},
						"protocol_version":        map[string]any{"type": "integer"},
						"since_server_version":    map[string]any{"type": "integer"},
						"client_clock":            map[string]any{"type": "integer"},
						"server_version":          map[string]any{"type": "integer"},
						"applied":                 map[string]any{"type": "object"},
						"remote_ops":              map[string]any{"type": "integer"},
						"full_snapshot_required":  map[string]any{"type": "boolean"},
						"snapshot_reason":         map[string]any{"type": "string"},
						"encrypted_payload":       map[string]any{"type": "boolean"},
						"encrypted_payload_bytes": map[string]any{"type": "integer"},
						"created_at":              map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"SyncOp": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"op_id":       map[string]any{"type": "string"},
						"client_id":   map[string]any{"type": "string"},
						"seq":         map[string]any{"type": "integer"},
						"entity_type": map[string]any{"type": "string"},
						"entity_id":   map[string]any{"type": "string"},
						"local_date":  map[string]any{"type": "integer"},
						"op_type":     map[string]any{"type": "string"},
						"payload":     map[string]any{"type": "object"},
						"created_at":  map[string]any{"type": "string", "format": "date-time"},
					},
				},
				"SyncLog": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"server_version": map[string]any{"type": "integer"},
						"kind":           map[string]any{"type": "string"},
						"entity_type":    map[string]any{"type": "string"},
						"entity_id":      map[string]any{"type": "string"},
						"local_date":     map[string]any{"type": "integer"},
						"op_type":        map[string]any{"type": "string"},
						"payload":        map[string]any{"type": "object"},
						"created_at":     map[string]any{"type": "string", "format": "date-time"},
					},
				},
			},
		},
	}
	paths := result["paths"].(map[string]any)
	for _, fixture := range []string{"../../testdata/account_backup_paths.json", "../../testdata/account_sign_in_paths.json", "../../testdata/chat_paths.json", "../../testdata/package_paths.json", "../../testdata/blob_paths.json", "../../testdata/telegram_paths.json", "../../testdata/authorization_paths.json", "../../testdata/device_link_paths.json", "../../testdata/shared_list_paths.json", "../../testdata/storage_plan_paths.json", "../../testdata/unlock_paths.json", "../../testdata/token_gift_paths.json", "../../testdata/reward_paths.json", "../../testdata/game_evidence_paths.json", "../../testdata/game_coin_paths.json", "../../testdata/publications_paths.json", "../../testdata/exchange_rate_paths.json", "../../testdata/alias_paths.json", "../../testdata/account_password_paths.json"} {
		data, err := os.ReadFile(fixture)
		if err != nil {
			panic(err)
		}
		var additions map[string]any
		if err := json.Unmarshal(data, &additions); err != nil {
			panic(err)
		}
		for path, value := range additions {
			paths[path] = value
		}
	}
	return result
}

func baselineSignedHeaderParameters() []map[string]any {
	return []map[string]any{
		{
			"name":        "X-Mesh-User",
			"in":          "header",
			"required":    true,
			"description": "SHA-256 hash of the ML-DSA-44 public key. Legacy X-Ksync-User and X-Inbe-User are also accepted.",
			"schema":      map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
		},
		{
			"name":        "X-Mesh-Signature",
			"in":          "header",
			"required":    true,
			"description": "ML-DSA-44 signature as hex or base64. Legacy X-Ksync-Signature and X-Inbe-Signature are also accepted.",
			"schema":      map[string]any{"type": "string"},
		},
	}
}

func baselineSyncHeaderParameters() []map[string]any {
	return []map[string]any{
		{
			"name":        "Authorization",
			"in":          "header",
			"required":    true,
			"description": "Bearer auth token returned by POST /api/v1/sync/login.",
			"schema":      map[string]any{"type": "string"},
		},
		{
			"name":        "X-Mesh-User",
			"in":          "header",
			"required":    true,
			"description": "SHA-256 hash of the ML-DSA-44 public key. Legacy X-Ksync-User and X-Inbe-User are also accepted.",
			"schema":      map[string]any{"type": "string", "pattern": "^[0-9a-f]{64}$"},
		},
		{
			"name":        "X-Mesh-Client",
			"in":          "header",
			"required":    false,
			"description": "Optional client ID for encrypted envelope metadata. X-Ksync-Client remains accepted.",
			"schema":      map[string]any{"type": "string"},
		},
		{
			"name":        "X-Mesh-Since-Version",
			"in":          "header",
			"required":    false,
			"description": "Optional last-seen server version for encrypted envelope delta reads. X-Ksync-Since-Version remains accepted.",
			"schema":      map[string]any{"type": "integer"},
		},
		{
			"name":        "X-Mesh-Limit",
			"in":          "header",
			"required":    false,
			"description": "Optional encrypted envelope page size. X-Ksync-Limit remains accepted. The server may clamp this with MESH_ENCRYPTED_PAYLOAD_MAX_RETURN.",
			"schema":      map[string]any{"type": "integer"},
		},
	}
}

func baselineBearerHeaderParameters() []map[string]any {
	return []map[string]any{
		{
			"name":        "Authorization",
			"in":          "header",
			"required":    true,
			"description": "Bearer auth token returned by POST /api/v1/sync/login.",
			"schema":      map[string]any{"type": "string"},
		},
	}
}
