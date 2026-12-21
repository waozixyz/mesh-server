package server

import (
	"context"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/peers"
	api "mesh/internal/protocol"
	"mesh/internal/records"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

type Operations struct {
	Database          *sql.DB
	Path              string
	Configuration     *settings.Config
	Identity          *NodeIdentity
	Notifications     *records.SyncHub
	Counters          *transport.ServerMetrics
	VerifierAvailable bool
}

func operationalHTTPPeersNil(values []api.NodePeer) bool {
	return values == nil
}

func operationalHTTPLiveUsage(operations Operations, usage api.NodeUsage) api.NodeUsage {
	connected := records.ReadHubStats(operations.Notifications)
	usage.ConnectedUsers = connected.Users
	usage.ConnectedWebSocketClients = connected.Connections
	usage.RecentActivityWindowDays = 30
	usage.WebSocketConnectionLimitPerUser = 8
	return usage
}

func operationalHTTPUsage(operations Operations, ctx context.Context) NodeUsageResult {
	result := storeStatsUsage(operations.Database, ctx, time.Now())
	if result.Error == nil {
		result.Value = operationalHTTPLiveUsage(operations, result.Value)
	}
	return result
}

func operationalHTTPHealth(writer http.ResponseWriter, request *http.Request) {
	transport.WriteJSONBytes(writer, 200, []byte("{\"status\":\"ok\"}\n"))
}

func operationalHTTPReady(operations Operations, writer http.ResponseWriter, request *http.Request) {
	configuration := *(operations.Configuration)
	issuer := tokenPolicyIssuerStatus(configuration)
	canPurchase := configuration.TokenDirectPurchasesEnabled && issuer == "ok"
	hasRate := canPurchase && (tokenPolicyHasMoneroProduct(configuration.TokenProducts) || moneroWalletValidRate(configuration))
	err := storeDiagnosticsHealth(operations.Database, request.Context())
	if err != nil {
		slog.Error("database readiness check failed", "error", err)
	}
	var inputs transport.ReadinessInputs
	inputs.DatabaseAvailable = err == nil
	inputs.PersistentTokenSecret = !configuration.TokenSecretEphemeral && len(configuration.TokenSecret) >= 32
	inputs.VerifierAvailable = operations.VerifierAvailable
	inputs.IssuerStatus = issuer
	inputs.DirectPurchasesEnabled = configuration.TokenDirectPurchasesEnabled
	inputs.MoneroRateOrProduct = hasRate
	inputs.MoneroWalletConfigured = hasRate && strings.TrimSpace(configuration.MoneroWalletRPCURL) != ""
	state := transport.ReadinessEvaluate(inputs)
	body := transport.ReadinessBody(state)
	if body.Count == 0 {
		transport.WriteError(writer, 503, "readiness response unavailable")
		return
	}
	transport.WriteJSONBytes(writer, int(state.Status), body.Data[0:body.Count])
}

func operationalHTTPNode(operations Operations, writer http.ResponseWriter, request *http.Request) {
	configuration := *(operations.Configuration)
	knownNodes := operations.Configuration.KnownNodes
	if operationalHTTPPeersNil(knownNodes) {
		knownNodes = make([]api.NodePeer, 0)
	}
	usage := operationalHTTPUsage(operations, request.Context())
	if usage.Error != nil {
		slog.Error("load node usage", "error", usage.Error)
		transport.WriteError(writer, 500, "node usage failed")
		return
	}
	storage := storeStatsStorage(operations.Database, request.Context(), operations.Path)
	if storage.Error != nil {
		slog.Error("load node storage usage", "error", storage.Error)
		transport.WriteError(writer, 500, "node storage usage failed")
		return
	}
	protocol := map[string]int{
		"min_supported": 1,
		"latest":        6,
	}
	capabilities := peers.NodeInfoCapabilities()
	if googlePlayHasVerifier(configuration) {
		capabilities = append(capabilities, "google-play-purchases")
	}
	if configuration.PremiumAliasesEnabled {
		capabilities = append(capabilities, "premium-usernames-v1")
	}
	if configuration.AccountPasswords {
		capabilities = append(capabilities, passwordCapability)
	}
	value := map[string]any{
		"status":          "ok",
		"node_id":         operations.Identity.ID,
		"node_public_key": hex.EncodeToString([]byte(operations.Identity.PublicKey)),
		"node_name":       configuration.NodeDisplayName,
		"base_url":        strings.TrimSpace(configuration.BaseURL),
		"capabilities":    capabilities,
		"known_nodes":     knownNodes,
		"usage":           usage.Value,
		"storage":         storage.Value,
		"protocol":        protocol,
		"build_version":   BuildVersion,
	}
	transport.WriteJSONRequest(writer, request, 200, value)
}

func operationalHTTPMetrics(operations Operations, writer http.ResponseWriter, request *http.Request) {
	configuration := *(operations.Configuration)
	if configuration.AdminToken != "" && !authn.RequireAdmin(writer, request, configuration.AdminToken) {
		return
	}
	usage := operationalHTTPUsage(operations, request.Context())
	if usage.Error != nil {
		slog.Error("load metrics usage", "error", usage.Error)
		var empty api.NodeUsage
		usage.Value = operationalHTTPLiveUsage(operations, empty)
	}
	storage := storeStatsStorage(operations.Database, request.Context(), operations.Path)
	if storage.Error != nil {
		slog.Error("load metrics storage usage", "error", storage.Error)
	}
	transport.MetricsPrometheus(operations.Counters, writer, usage.Value, storage.Value, BuildVersion)
}

func operationalHTTPDiagnostics(operations Operations, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(operations.Database, request, operations.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, operations.Counters, user.Authentication)
		return
	}
	report := storeDiagnosticsReport(operations.Database, request.Context(), user.Value)
	if report.Error != nil {
		slog.Error("sync diagnostics", "user", transport.LogText(user.Value), "error", report.Error)
		transport.WriteError(writer, 500, "diagnostics failed")
		return
	}
	transport.WriteJSON(writer, 200, report.Value)
}
