package server

// Original operational HTTP handlers at 6cd0e7e.
import (
	"context"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/records"
	"mesh/internal/transport"
)

const baselineOpsRecentWindowDays = 30
const baselineOpsConnectionLimitPerUser = 8

var baselineOpsCapabilities = []string{
	"aliases",
	"friends",
	"v3-typed-sync",
	"v4-encrypted-records",
	"v4-dual-write-transition",
	"v5-encrypted-primary",
	"v5-private-hierarchy",
	"v5-dual-read",
	"v5-legacy-encrypted-collections",
	"protocol-v1-v5-valid-through-2027-12-12",
	"protocol-previous-version-grace-days-365",
	"v6-signed-transactions",
	"v6-signed-app-manifests",
	"profile-stats",
	"pub-relay",
	"node-mesh-encrypted-records",
	"node-identity-v1",
	"node-pairing-v1",
	"trust-space-names-v1",
	"monero-account-addresses",
	"monero-gifts",
	"record-pages-metadata-v1",
	"http-gzip-v1",
	"record-gzip-v1",
	"basic-storage-free-v1",
	"http-zstd-v1",
}

func (s *Server) baselineOpsHandleHealth(w http.ResponseWriter, r *http.Request) {
	transport.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) baselineOpsHandleReady(w http.ResponseWriter, r *http.Request) {
	checks := map[string]string{
		"database":     "ok",
		"token_secret": "ok",
		"verifier":     "ok",
		"token_issuer": tokenPolicyIssuerStatus(s.Cfg),
	}
	status := http.StatusOK
	if s.Cfg.TokenSecretEphemeral || len(s.Cfg.TokenSecret) < 32 {
		checks["token_secret"] = "ephemeral"
		status = http.StatusServiceUnavailable
	}
	if s.Verifier == nil {
		checks["verifier"] = "missing"
		status = http.StatusServiceUnavailable
	}
	if s.Cfg.TokenDirectPurchasesEnabled {
		checks["token_direct_purchases"] = "ok"
		if tokenPolicyIssuerStatus(s.Cfg) != "ok" {
			checks["token_direct_purchases"] = "issuer_private_key_missing"
			status = http.StatusServiceUnavailable
		} else if !tokenPolicyHasMoneroProduct(s.Cfg.TokenProducts) && !moneroWalletValidRate(s.Cfg) {
			checks["token_direct_purchases"] = "monero_rate_or_product_missing"
			status = http.StatusServiceUnavailable
		} else if strings.TrimSpace(s.Cfg.MoneroWalletRPCURL) == "" {
			checks["token_direct_purchases"] = "monero_wallet_rpc_missing"
			status = http.StatusServiceUnavailable
		}
	}
	if err := s.Store.Health(r.Context()); err != nil {
		// Since the 2026-10-13 security fix the details are logged, not served.
		slog.Error("database readiness check failed", "error", err)
		checks["database"] = "unavailable"
		status = http.StatusServiceUnavailable
	}
	transport.WriteJSON(w, status, map[string]any{
		"status": baselineOpsStatusText(status == http.StatusOK),
		"checks": checks,
	})
}

func (s *Server) baselineOpsHandleNodeInfo(w http.ResponseWriter, r *http.Request) {
	knownNodes := s.Cfg.KnownNodes
	if knownNodes == nil {
		knownNodes = []protocol.NodePeer{}
	}
	usage, err := s.baselineOpsNodeUsage(r.Context())
	if err != nil {
		slog.Error("load node usage", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "node usage failed")
		return
	}
	storage, err := s.Store.NodeStorageUsage(r.Context())
	if err != nil {
		slog.Error("load node storage usage", "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "node storage usage failed")
		return
	}
	transport.WriteJSONRequest(w, r, http.StatusOK, map[string]any{
		"status":          "ok",
		"node_id":         s.Node.ID,
		"node_public_key": hex.EncodeToString(s.Node.PublicKey),
		"node_name":       s.Cfg.NodeDisplayName,
		"base_url":        strings.TrimSpace(s.Cfg.BaseURL),
		"build_version":   BuildVersion,
		"capabilities":    baselineOpsCapabilities,
		"known_nodes":     knownNodes,
		"usage":           usage,
		"storage":         storage,
		"protocol": map[string]int{
			"min_supported": MinSupportedProtocol,
			"latest":        LatestProtocol,
		},
	})
}

func (s *Server) baselineOpsHandleMetrics(w http.ResponseWriter, r *http.Request) {
	// Metrics expose user counts, traffic, and topology; when an admin
	// token is configured, require it. Deployments without one keep the
	// historical public endpoint (health checks use /healthz and /readyz).
	if s.Cfg.AdminToken != "" && !authn.RequireAdmin(w, r, s.Cfg.AdminToken) {
		return
	}
	usage, err := s.baselineOpsNodeUsage(r.Context())
	if err != nil {
		slog.Error("load metrics usage", "error", err)
		usage = protocol.NodeUsage{RecentActivityWindowDays: baselineOpsRecentWindowDays}
		stats := records.ReadHubStats(s.SyncHub)
		usage.ConnectedUsers = stats.Users
		usage.ConnectedWebSocketClients = stats.Connections
		usage.WebSocketConnectionLimitPerUser = baselineOpsConnectionLimitPerUser
	}
	storage, err := s.Store.NodeStorageUsage(r.Context())
	if err != nil {
		slog.Error("load metrics storage usage", "error", err)
	}
	transport.MetricsPrometheus(s.Metrics, w, usage, storage, BuildVersion)
}

func (s *Server) baselineOpsNodeUsage(ctx context.Context) (protocol.NodeUsage, error) {
	usage, err := s.Store.NodeUsage(ctx, time.Now())
	if err != nil {
		return protocol.NodeUsage{}, err
	}
	stats := records.ReadHubStats(s.SyncHub)
	usage.ConnectedUsers = stats.Users
	usage.ConnectedWebSocketClients = stats.Connections
	usage.RecentActivityWindowDays = baselineOpsRecentWindowDays
	usage.WebSocketConnectionLimitPerUser = baselineOpsConnectionLimitPerUser
	return usage, nil
}

func (s *Server) baselineOpsHandleSyncDiagnostics(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.baselineBearerUser(w, r)
	if !ok {
		return
	}
	report, err := s.Store.SyncDiagnosticReport(r.Context(), userID)
	if err != nil {
		slog.Error("sync diagnostics", "user", transport.LogText(userID), "error", err)
		transport.WriteError(w, http.StatusInternalServerError, "diagnostics failed")
		return
	}
	transport.WriteJSON(w, http.StatusOK, report)
}

func baselineOpsStatusText(ok bool) string {
	if ok {
		return "ok"
	}
	return "not_ready"
}
