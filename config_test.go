package main

import (
	"encoding/hex"
	"strings"
	"testing"
)

func configTestLoadConfigUsesCanonicalEnv(test *Test) {
	secret := strings.Repeat("11", 32)
	testingTestSetenv(test, "MESH_TOKEN_SECRET_HEX", secret)
	testingTestSetenv(test, "MESH_ADDR", "0.0.0.0:18080")
	testingTestSetenv(test, "MESH_BASE_URL", "http://192.168.100.97:18080")
	testingTestSetenv(test, "MESH_DB", "/data/mesh.db")

	testingTestSetenv(test, "MESH_KNOWN_NODES", "Waozi=https://api.waozi.xyz;sync=pull;apps=inbe+ukuvota;collections=inbe.*+profile.public;data=encrypted_records+app_registry")
	testingTestSetenv(test, "MESH_NODE_SYNC_TOKEN", "node-secret")
	testingTestSetenv(test, "MESH_NODE_SYNC_INTERVAL_SECONDS", "30")
	testingTestSetenv(test, "MESH_NODE_SYNC_BATCH_LIMIT", "250")
	testingTestSetenv(test, "MESH_TOKEN_TTL_SECONDS", "90")
	testingTestSetenv(test, "MONERO_WALLET_RPC_URL", "http://127.0.0.1:18083")
	testingTestSetenv(test, "MONERO_RATE_ATOMIC_AMOUNT", "1000000000000")
	testingTestSetenv(test, "MONERO_RATE_TOKEN_UNITS", "5000000")
	cfg := configLoad()
	encoded := hex.EncodeToString(cfg.TokenSecret)
	if encoded != secret {

		arguments := [1]any{encoded}

		testingTestFatalf(test, "TokenSecret=%q, want MESH secret", arguments[:1:1])
	}

	if cfg.Addr != "0.0.0.0:18080" || cfg.BaseURL != "http://192.168.100.97:18080" ||
		cfg.DBPath != "/data/mesh.db" {

		arguments := [1]any{cfg}

		testingTestFatalf(test, "config did not prefer MESH env: %+v", arguments[:1:1])
	}
	if cfg.TokenTTL != Duration(90000000000) {

		arguments := [1]any{cfg.TokenTTL}

		testingTestFatalf(test, "TokenTTL=%s, want 90s", arguments[:1:1])
	}
	if cfg.NodeSyncToken != "node-secret" || cfg.NodeSyncInterval != Duration(30000000000) || cfg.NodeSyncBatchLimit != 250 {

		arguments := [3]any{cfg.NodeSyncToken, cfg.NodeSyncInterval, cfg.NodeSyncBatchLimit}

		testingTestFatalf(test, "node sync config=%q/%s/%d, want MESH values", arguments[:3:3])
	}

	if cfg.MoneroWalletRPCURL != "http://127.0.0.1:18083" || cfg.MoneroRateAtomicAmount != 1000000000000 ||
		cfg.MoneroRateTokenUnits != 5000000 {

		arguments := [1]any{cfg}

		testingTestFatalf(test, "unexpected Monero config: %+v", arguments[:1:1])
	}
	if len(cfg.KnownNodes) != 1 || (cfg.KnownNodes[0]).Name != "Waozi" || (cfg.KnownNodes[0]).URL != "https://api.waozi.xyz" {

		arguments := [1]any{cfg.KnownNodes}

		testingTestFatalf(test, "KnownNodes=%+v, want MESH_KNOWN_NODES", arguments[:1:1])
	}

	if (cfg.KnownNodes[0]).Sync == nil || ((cfg.KnownNodes[0]).Sync).Direction != "pull" ||

		strings.Join(((cfg.KnownNodes[0]).Sync).Apps, ",") != "inbe,ukuvota" ||

		strings.Join(((cfg.KnownNodes[0]).Sync).Collections, ",") != "inbe.*,profile.public" ||

		strings.Join(((cfg.KnownNodes[0]).Sync).Data, ",") != "encrypted_records,app_registry" {

		arguments := [1]any{(cfg.KnownNodes[0]).Sync}

		testingTestFatalf(test, "KnownNodes sync policy=%+v, want parsed peer policy", arguments[:1:1])
	}
}

func TestLoadConfigUsesCanonicalEnv(export_arg_0 *testing.T) {
	configTestLoadConfigUsesCanonicalEnv(export_arg_0)
}

func configTestEnvNodePeersValueKeepsLegacyPeerSyntax(test *Test) {
	peers := configValuesPeers("https://one.example,Two|https://two.example,Three=https://three.example")
	if len(peers) != 3 {

		arguments := [2]any{int64(len(peers)), peers}

		testingTestFatalf(test, "len(peers)=%d peers=%+v, want 3", arguments[:2:2])
	}
	if (peers[0]).URL != "https://one.example" || (peers[0]).Sync != nil {

		arguments := [1]any{peers[0]}

		testingTestFatalf(test, "unexpected first peer: %+v", arguments[:1:1])
	}
	if (peers[1]).Name != "Two" || (peers[1]).URL != "https://two.example" {

		arguments := [1]any{peers[1]}

		testingTestFatalf(test, "unexpected second peer: %+v", arguments[:1:1])
	}
	if (peers[2]).Name != "Three" || (peers[2]).URL != "https://three.example" {

		arguments := [1]any{peers[2]}

		testingTestFatalf(test, "unexpected third peer: %+v", arguments[:1:1])
	}
}

func TestEnvNodePeersValueKeepsLegacyPeerSyntax(export_arg_0 *testing.T) {
	configTestEnvNodePeersValueKeepsLegacyPeerSyntax(export_arg_0)
}

func configTestEnvNodePeersValueParsesSyncPolicy(test *Test) {

	peers := configValuesPeers("Local=http://192.168.100.97:18080;mode=both;app=inbe;collection=inbe.habits;type=encrypted_records,Off=https://off.example;enabled=false")
	if len(peers) != 2 {

		arguments := [2]any{int64(len(peers)), peers}

		testingTestFatalf(test, "len(peers)=%d peers=%+v, want 2", arguments[:2:2])
	}

	if (peers[0]).Sync == nil || ((peers[0]).Sync).Direction != "bidirectional" ||

		strings.Join(((peers[0]).Sync).Apps, ",") != "inbe" ||

		strings.Join(((peers[0]).Sync).Collections, ",") != "inbe.habits" ||

		strings.Join(((peers[0]).Sync).Data, ",") != "encrypted_records" {

		arguments := [1]any{(peers[0]).Sync}

		testingTestFatalf(test, "unexpected first sync policy: %+v", arguments[:1:1])
	}
	if (peers[1]).Sync == nil || ((peers[1]).Sync).Direction != "none" {

		arguments := [1]any{(peers[1]).Sync}

		testingTestFatalf(test, "unexpected disabled sync policy: %+v", arguments[:1:1])
	}
}

func TestEnvNodePeersValueParsesSyncPolicy(export_arg_0 *testing.T) {
	configTestEnvNodePeersValueParsesSyncPolicy(export_arg_0)
}
