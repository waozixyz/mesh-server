package main

import (
	"encoding/hex"
	"log/slog"
	"strings"
)

type Operations struct {
	Database          *Database
	Path              string
	Configuration     *Config
	Identity          *NodeIdentity
	Notifications     *SyncHub
	Counters          *ServerMetrics
	VerifierAvailable bool
}

func operationalHttpPeersNil(Values []NodePeer) bool {
	return Values == nil
}

func operationalHttpLiveUsage(operations Operations, usage NodeUsage) NodeUsage {
	connected := syncHubStats(operations.Notifications)
	usage.ConnectedUsers = connected.Users
	usage.ConnectedWebSocketClients = connected.Connections
	usage.RecentActivityWindowDays = 30
	usage.WebSocketConnectionLimitPerUser = 8
	return usage
}

func operationalHttpUsage(operations Operations, context Context) NodeUsageResult {
	result := storeStatsUsage(operations.Database, context, timeNow())
	if result.Error == nil {
		result.Value = operationalHttpLiveUsage(operations, result.Value)
	}
	return result
}

func operationalHttpHealth(writer ResponseWriter, request *Request) {
	responseJSONBytes(writer, 200, []byte("{\"status\":\"ok\"}\n"))
}

func operationalHttpReady(operations Operations, writer ResponseWriter, request *Request) {
	configuration := *(operations.Configuration)
	issuer := tokenPolicyIssuerStatus(configuration)
	canPurchase := configuration.TokenDirectPurchasesEnabled && issuer == "ok"
	hasRate := canPurchase && (tokenPolicyHasMoneroProduct(configuration.TokenProducts) || moneroWalletValidRate(configuration))
	err := storeDiagnosticsHealth(operations.Database, httpContext(request))
	if err != nil {
		slog.Error("database readiness check failed", "error", err)
	}
	var value_4 ReadinessInputs
	value_4.DatabaseAvailable = err == nil
	value_4.PersistentTokenSecret = !configuration.TokenSecretEphemeral && len(configuration.TokenSecret) >= 32
	value_4.VerifierAvailable = operations.VerifierAvailable
	value_4.IssuerStatus = issuer
	value_4.DirectPurchasesEnabled = configuration.TokenDirectPurchasesEnabled
	value_4.MoneroRateOrProduct = hasRate
	value_4.MoneroWalletConfigured = hasRate && strings.TrimSpace(configuration.MoneroWalletRPCURL) != ""
	state := readinessEvaluate(value_4)
	body := readinessBody(state)
	if body.Count == 0 {
		responseError(writer, 503, "readiness response unavailable")
		return
	}
	responseJSONBytes(writer, func(value int32) int { return int(value) }(state.Status), body.Data[0:body.Count])
}

func operationalHttpNode(operations Operations, writer ResponseWriter, request *Request) {
	configuration := *(operations.Configuration)
	knownNodes := operations.Configuration.KnownNodes
	if operationalHttpPeersNil(knownNodes) {
		knownNodes = make([]NodePeer, 0)
	}
	usage := operationalHttpUsage(operations, httpContext(request))
	if usage.Error != nil {
		slog.Error("load node usage", "error", usage.Error)
		responseError(writer, 500, "node usage failed")
		return
	}
	storage := storeStatsStorage(operations.Database, httpContext(request), operations.Path)
	if storage.Error != nil {
		slog.Error("load node storage usage", "error", storage.Error)
		responseError(writer, 500, "node storage usage failed")
		return
	}
	var protocol map[string]int
	var value_0 = &protocol
	value_1 := "min_supported"
	var value_2 = 1
	if (*value_0) == nil {
		(*value_0) = make(map[string]int)
	}
	(*value_0)[value_1] = value_2
	var value_3 = &protocol
	value_4 := "latest"
	var value_5 = 6
	if (*value_3) == nil {
		(*value_3) = make(map[string]int)
	}
	(*value_3)[value_4] = value_5
	capabilities := nodeInfoCapabilities()
	if googlePlayHasVerifier(configuration) {
		capabilities = append(capabilities, "google-play-purchases")
	}
	if configuration.PremiumAliasesEnabled {
		capabilities = append(capabilities, "premium-usernames-v1")
	}
	var value map[string]any
	var value_6 = &value
	value_7 := "status"
	var value_8 any = "ok"
	if (*value_6) == nil {
		(*value_6) = make(map[string]any)
	}
	(*value_6)[value_7] = value_8
	var value_9 = &value
	value_10 := "node_id"
	var value_11 any = operations.Identity.ID
	if (*value_9) == nil {
		(*value_9) = make(map[string]any)
	}
	(*value_9)[value_10] = value_11
	var value_12 = &value
	value_13 := "node_public_key"
	var value_14 any = hex.EncodeToString([]byte(operations.Identity.PublicKey))
	if (*value_12) == nil {
		(*value_12) = make(map[string]any)
	}
	(*value_12)[value_13] = value_14
	var value_16 = &value
	value_17 := "node_name"
	var value_18 any = configuration.NodeDisplayName
	if (*value_16) == nil {
		(*value_16) = make(map[string]any)
	}
	(*value_16)[value_17] = value_18
	var value_19 = &value
	value_20 := "base_url"
	var value_21 any = strings.TrimSpace(configuration.BaseURL)
	if (*value_19) == nil {
		(*value_19) = make(map[string]any)
	}
	(*value_19)[value_20] = value_21
	var value_23 = &value
	value_24 := "capabilities"
	var value_25 any = capabilities
	if (*value_23) == nil {
		(*value_23) = make(map[string]any)
	}
	(*value_23)[value_24] = value_25
	var value_26 = &value
	value_27 := "known_nodes"
	var value_28 any = knownNodes
	if (*value_26) == nil {
		(*value_26) = make(map[string]any)
	}
	(*value_26)[value_27] = value_28
	var value_29 = &value
	value_30 := "usage"
	var value_31 any = usage.Value
	if (*value_29) == nil {
		(*value_29) = make(map[string]any)
	}
	(*value_29)[value_30] = value_31
	var value_32 = &value
	value_33 := "storage"
	var value_34 any = storage.Value
	if (*value_32) == nil {
		(*value_32) = make(map[string]any)
	}
	(*value_32)[value_33] = value_34
	var value_35 = &value
	value_36 := "protocol"
	var value_37 any = protocol
	if (*value_35) == nil {
		(*value_35) = make(map[string]any)
	}
	(*value_35)[value_36] = value_37
	var value_38 = &value
	value_39 := "build_version"
	var value_40 any = BuildVersion
	if (*value_38) == nil {
		(*value_38) = make(map[string]any)
	}
	(*value_38)[value_39] = value_40
	responseJSONRequest(writer, request, 200, value)
}

func operationalHttpMetrics(operations Operations, writer ResponseWriter, request *Request) {
	configuration := *(operations.Configuration)
	if configuration.AdminToken != "" && !httpAuthRequireAdmin(writer, request, configuration.AdminToken) {
		return
	}
	usage := operationalHttpUsage(operations, httpContext(request))
	if usage.Error != nil {
		slog.Error("load metrics usage", "error", usage.Error)
		var empty NodeUsage
		usage.Value = operationalHttpLiveUsage(operations, empty)
	}
	storage := storeStatsStorage(operations.Database, httpContext(request), operations.Path)
	if storage.Error != nil {
		slog.Error("load metrics storage usage", "error", storage.Error)
	}
	metricsPrometheus(operations.Counters, writer, usage.Value, storage.Value, BuildVersion)
}

func operationalHttpDiagnostics(operations Operations, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(operations.Database, request, operations.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, operations.Counters, user.Authentication)
		return
	}
	report := storeDiagnosticsReport(operations.Database, httpContext(request), user.Value)
	if report.Error != nil {
		slog.Error("sync diagnostics", "user", logSafetyLogText(user.Value), "error", report.Error)
		responseError(writer, 500, "diagnostics failed")
		return
	}
	responseJSON(writer, 200, report.Value)
}
