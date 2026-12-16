package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBitcoinWalletConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "rpc-password")
	if err := os.WriteFile(file, []byte("fixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MESH_BITCOIN_WALLET_RPC_URL", "http://127.0.0.1:37129/")
	t.Setenv("MESH_BITCOIN_BACKEND", "electrum")
	t.Setenv("MESH_BITCOIN_WALLET_PATH", "/wallets/OwnerWallet")
	t.Setenv("MESH_BITCOIN_WALLET_RPC_USER", "fixture-user")
	t.Setenv("MESH_BITCOIN_WALLET_RPC_PASSWORD", "")
	t.Setenv("MESH_BITCOIN_WALLET_RPC_PASSWORD_FILE", file)
	t.Setenv("MESH_BITCOIN_CONFIRMATIONS_REQUIRED", "9")
	t.Setenv("MESH_BITCOIN_MINIMUM_ATOMIC_AMOUNT", "7")
	t.Setenv("MESH_BITCOIN_RECONCILE_SECONDS", "30")
	cfg := ForCommand(false)
	if cfg.BitcoinBackend != "electrum" || cfg.BitcoinWalletPath != "/wallets/OwnerWallet" || cfg.BitcoinWalletRPCURL != "http://127.0.0.1:37129/" || cfg.BitcoinWalletRPCUser != "fixture-user" || cfg.BitcoinWalletRPCPassword != "fixture-secret" || cfg.BitcoinConfirmationsRequired != 9 || cfg.BitcoinMinimumAtomicAmount != 7 || cfg.BitcoinReconcileSeconds != 30 || cfg.BitcoinNetwork != "mainnet" {
		t.Fatal("Bitcoin RPC configuration not loaded correctly")
	}
}
