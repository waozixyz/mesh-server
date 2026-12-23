package server

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mesh/internal/ledger"
	"mesh/internal/protocol"
	"mesh/internal/settings"
)

const bitcoinTestAddress = "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"

type bitcoinFixture struct {
	mutex         sync.Mutex
	coins         []bitcoinCoin
	allocations   int
	network       string
	fingerprint   string
	filtersLeft   int64
	failure       string
	tipCalls      int
	changeTip     bool
	address       string
	rawCoins      json.RawMessage
	snapshotPatch map[string]any
}

func newBitcoinTestServer(t *testing.T) (*Server, *Store, *bitcoinFixture, http.Handler, testIdentity) {
	t.Helper()
	server, store, _ := testServer(t)
	f := &bitcoinFixture{coins: []bitcoinCoin{}, network: "mainnet", fingerprint: strings.Repeat("1", 64), address: bitcoinTestAddress}
	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mutex.Lock()
		defer f.mutex.Unlock()
		user, password, ok := r.BasicAuth()
		if !ok || user != "fixture-user" || password != "fixture-password" || r.URL.Path != "/" {
			w.WriteHeader(401)
			return
		}
		var call struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&call); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if call.Method == f.failure {
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": "mesh-bitcoin", "error": map[string]any{"code": -32601, "message": "unsupported"}})
			return
		}
		var result any
		switch call.Method {
		case "mesh_deposit_snapshot":
			if call.Params["wallet_path"] != "/wallets/OwnerWallet" {
				t.Error("missing selected wallet")
			}
			var coins any = f.coins
			if f.rawCoins != nil {
				coins = f.rawCoins
			}
			result = map[string]any{"version": 1, "network": f.network, "wallet_id": f.fingerprint, "synchronized": f.filtersLeft == 0, "complete": !f.changeTip, "processed_height": 1000, "processed_hash": strings.Repeat("b", 64), "coins": coins}
			for key, value := range f.snapshotPatch {
				result.(map[string]any)[key] = value
			}
		case "mesh_deposit_identity":
			if call.Params["wallet_path"] != "/wallets/OwnerWallet" {
				t.Error("missing selected wallet")
			}
			result = map[string]any{"network": f.network, "wallet_id": f.fingerprint}
		case "mesh_deposit_address":
			if call.Params["wallet_path"] != "/wallets/OwnerWallet" || !strings.HasPrefix(call.Params["label"].(string), "mesh-account-") {
				t.Error("wrong Electrum address params")
			}
			f.allocations++
			result = map[string]any{"address": f.address, "wallet_id": f.fingerprint}

		default:
			t.Errorf("unexpected RPC method %q", call.Method)
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": "mesh-bitcoin", "result": result})
	}))
	t.Cleanup(rpc.Close)
	server.Cfg.BitcoinWalletRPCURL = rpc.URL + "/"
	server.Cfg.BitcoinBackend = "electrum"
	server.Cfg.BitcoinWalletPath = "/wallets/OwnerWallet"
	server.Cfg.BitcoinWalletRPCUser = "fixture-user"
	server.Cfg.BitcoinWalletRPCPassword = "fixture-password"
	server.Cfg.BitcoinNetwork = "mainnet"
	server.Cfg.BitcoinMinimumAtomicAmount = 1
	server.Cfg.BitcoinConfirmationsRequired = 6
	server.Cfg.BitcoinReconcileSeconds = 60
	server.Cfg.TokenDirectPurchasesEnabled = true
	server.Cfg.MoneroRateAtomicAmount = 1000000000000
	server.Cfg.MoneroRateTokenUnits = 10000000000
	server.Cfg.WaoziIssuerPrivateKey = tokenLedgerSigner()
	server.Cfg.WaoziIssuerPublicKey = server.Cfg.WaoziIssuerPrivateKey.Public().(ed25519.PublicKey)
	guard.Lock()
	oldBTC, oldXMR := latest[btcMarket.Pair], latest[xmrMarket.Pair]
	guard.Unlock()
	t.Cleanup(func() { exchangeRateRememberMarket(oldBTC, btcMarket); exchangeRateRememberMarket(oldXMR, xmrMarket) })
	bitcoinTestRates(4300000, 40000)
	handler := server.Routes()
	identity := newTestIdentity(t, handler, 0xB7)
	return server, store, f, handler, identity
}

func bitcoinTestRates(btc, xmr int64) {
	now := time.Now().Unix()
	exchangeRateRememberMarket(UsdRate{Cents: btc, UpdatedAt: now, Sources: []string{"fixture-one", "fixture-two"}}, btcMarket)
	exchangeRateRememberMarket(UsdRate{Cents: xmr, UpdatedAt: now, Sources: []string{"fixture-one", "fixture-two"}}, xmrMarket)
}

func bitcoinTestAllocate(t *testing.T, handler http.Handler, identity testIdentity) protocol.BitcoinAddressResponse {
	t.Helper()
	response := tokenJSONRequest(t, handler, http.MethodGet, "/api/v1/tokens/purchases/bitcoin/address", identity.Token, nil)
	if response.Code != 200 {
		t.Fatalf("address status=%d body=%s", response.Code, response.Body.String())
	}
	var value protocol.BitcoinAddressResponse
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func bitcoinTestCoin(index, amount, confirmations int64) bitcoinCoin {
	return bitcoinCoin{TxID: strings.Repeat("a", 64), Index: index, Amount: amount, Address: bitcoinTestAddress, Confirmed: confirmations > 0, Confirmations: confirmations}
}

func bitcoinTestBalance(t *testing.T, store *Store, account string, want int64) {
	t.Helper()
	balance := tokenLedgerBalance(store.Database, t.Context(), account, "waozi:token")
	if balance.Error != nil || balance.Value != want {
		t.Fatalf("balance=%d error=%v want=%d", balance.Value, balance.Error, want)
	}
}

func TestBitcoinAddressAuthenticationPersistenceAndWalletBinding(t *testing.T) {
	server, store, f, handler, identity := newBitcoinTestServer(t)
	unauthorized := tokenJSONRequest(t, handler, http.MethodGet, "/api/v1/tokens/purchases/bitcoin/address", "", nil)
	if unauthorized.Code != 401 || f.allocations != 0 {
		t.Fatalf("unauthorized=%d allocations=%d", unauthorized.Code, f.allocations)
	}
	value := bitcoinTestAllocate(t, handler, identity)
	if value.AccountID != identity.UserID || value.Network != "mainnet" || value.AssetID != "waozi:token" || value.Rate.AtomicAmount != 1 || value.Rate.TokenUnits != 10750 {
		t.Fatalf("address contract: %+v", value)
	}
	if again := bitcoinTestAllocate(t, handler, identity); again.Address != value.Address || f.allocations != 1 {
		t.Fatal("address was not reused")
	}
	reopened, err := OpenStore(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Error(err)
		}
	}()
	walletID, err := bitcoinWalletIdentity(t.Context(), server.Cfg)
	if err != nil {
		t.Fatal(err)
	}
	address, err := bitcoinStoredAddress(t.Context(), reopened.Database, identity.UserID, walletID)
	if err != nil || address != value.Address {
		t.Fatalf("reopened address=%s error=%v", address, err)
	}
	f.fingerprint = strings.Repeat("2", 64)
	denied := tokenJSONRequest(t, handler, http.MethodGet, "/api/v1/tokens/purchases/bitcoin/address", identity.Token, nil)
	if denied.Code != 503 || f.allocations != 1 {
		t.Fatalf("wallet mismatch status=%d allocations=%d", denied.Code, f.allocations)
	}
}

func TestBitcoinArbitraryOutputsCreditExactlyOnceAndKeepRate(t *testing.T) {
	server, store, f, handler, identity := newBitcoinTestServer(t)
	bitcoinTestAllocate(t, handler, identity)
	f.coins = []bitcoinCoin{bitcoinTestCoin(0, 12345, 0), bitcoinTestCoin(1, 7, 0)}
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	bitcoinTestBalance(t, store, identity.UserID, 0)
	bitcoinTestRates(8600000, 40000)
	f.coins[0].Confirmations = 6
	f.coins[0].Confirmed = true
	f.coins[1].Confirmations = 6
	f.coins[1].Confirmed = true
	// Repeated observations of an identical outpoint are harmless.
	f.coins = append(f.coins, f.coins[0])
	for range 3 {
		if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	bitcoinTestBalance(t, store, identity.UserID, (12345+7)*10750)
	f.coins[0].SpentBy = strings.Repeat("d", 64)
	f.coins[2].SpentBy = f.coins[0].SpentBy
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	response := tokenJSONRequest(t, handler, http.MethodGet, "/api/v1/tokens/purchases/bitcoin/deposits", identity.Token, nil)
	var deposits protocol.BitcoinDepositsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &deposits); err != nil {
		t.Fatal(err)
	}
	if len(deposits.Deposits) != 2 {
		t.Fatalf("deposits=%s", response.Body.String())
	}
	for _, d := range deposits.Deposits {
		if d.Status != "credited" || d.Receipt == nil || !ledger.TokenReceiptValidSignature(server.Cfg.WaoziIssuerPublicKey, *d.Receipt) {
			t.Fatalf("invalid deposit receipt %+v", d)
		}
	}
	other := newTestIdentity(t, handler, 0xB8)
	hidden := tokenJSONRequest(t, handler, http.MethodGet, "/api/v1/tokens/purchases/bitcoin/deposits", other.Token, nil)
	if !strings.Contains(hidden.Body.String(), `"deposits":[]`) {
		t.Fatalf("cross-account deposits: %s", hidden.Body.String())
	}
	bitcoinTestBalance(t, store, identity.UserID, (12345+7)*10750)
}

func TestBitcoinMissingRateRetryReorgReconfirmAndInsufficientHold(t *testing.T) {
	server, store, f, handler, identity := newBitcoinTestServer(t)
	bitcoinTestAllocate(t, handler, identity)
	bitcoinTestRates(0, 40000)
	f.coins = []bitcoinCoin{bitcoinTestCoin(0, 100, 6)}
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	deposits, err := bitcoinListDeposits(t.Context(), store.Database, identity.UserID)
	if err != nil || len(deposits) != 1 || deposits[0].Status != "awaiting_rate" {
		t.Fatalf("missing rate deposits=%+v err=%v", deposits, err)
	}
	bitcoinTestRates(4300000, 40000)
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	bitcoinTestBalance(t, store, identity.UserID, 1075000)
	f.coins = []bitcoinCoin{}
	for range 2 {
		if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	bitcoinTestBalance(t, store, identity.UserID, 0)
	f.coins = []bitcoinCoin{bitcoinTestCoin(0, 100, 6)}
	for range 2 {
		if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	bitcoinTestBalance(t, store, identity.UserID, 1075000)
	spend := tokenLedgerSpend(store.Database, t.Context(), server.Cfg.WaoziIssuerPrivateKey, ledger.TokenEventInput{AccountID: identity.UserID, EventType: "debit", AmountDelta: -500000, SourceType: "spend", SourceRef: "test"}, "test-spend", ledger.ErrTokenIssuerReadOnly)
	if spend.Error != nil {
		t.Fatal(spend.Error)
	}
	f.coins[0].Confirmed = false
	f.coins[0].Confirmations = 0
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	denied := tokenLedgerSpend(store.Database, t.Context(), server.Cfg.WaoziIssuerPrivateKey, ledger.TokenEventInput{AccountID: identity.UserID, EventType: "debit", AmountDelta: -1, SourceType: "spend", SourceRef: "test"}, "test-held", ledger.ErrTokenIssuerReadOnly)
	if denied.Error == nil || !strings.Contains(denied.Error.Error(), "hold") {
		t.Fatalf("spending held credit: %v", denied.Error)
	}
	f.coins[0].Confirmed = true
	f.coins[0].Confirmations = 6
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	bitcoinTestBalance(t, store, identity.UserID, 575000)
}

func TestBitcoinSnapshotFailuresCannotCreditOrReverse(t *testing.T) {
	for _, failure := range []string{"network", "sync", "tip", "rpc", "duplicate", "identity", "fractional", "version", "height", "hash", "null", "missing_sync", "missing_complete"} {
		t.Run(failure, func(t *testing.T) {
			server, store, f, handler, identity := newBitcoinTestServer(t)
			bitcoinTestAllocate(t, handler, identity)
			f.coins = []bitcoinCoin{bitcoinTestCoin(0, 100, 6)}
			if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
				t.Fatal(err)
			}
			f.coins = []bitcoinCoin{}
			switch failure {
			case "network":
				f.network = "TestNet"
			case "sync":
				f.filtersLeft = 1
			case "tip":
				f.changeTip = true
				f.tipCalls = 0
			case "rpc":
				f.failure = "mesh_deposit_snapshot"
			case "duplicate":
				f.coins = []bitcoinCoin{bitcoinTestCoin(1, 100, 6), bitcoinTestCoin(1, 101, 6)}
			case "identity":
				f.fingerprint = strings.Repeat("2", 64)
			case "fractional":
				f.rawCoins = json.RawMessage(`[{"txid":"` + strings.Repeat("a", 64) + `","index":1,"amount":1.5,"address":"` + bitcoinTestAddress + `","confirmed":true,"confirmations":6}]`)
			case "version":
				f.snapshotPatch = map[string]any{"version": 2}
			case "height":
				f.snapshotPatch = map[string]any{"processed_height": 0}
			case "hash":
				f.snapshotPatch = map[string]any{"processed_hash": "invalid"}
			case "null":
				f.snapshotPatch = map[string]any{"coins": nil}
			case "missing_sync":
				f.snapshotPatch = map[string]any{"synchronized": nil}
			case "missing_complete":
				f.snapshotPatch = map[string]any{"complete": nil}
			}
			if err := bitcoinDepositsSweep(server, t.Context()); err == nil {
				t.Fatal("invalid snapshot accepted")
			}
			bitcoinTestBalance(t, store, identity.UserID, 1075000)
		})
	}
}

func TestBitcoinConversionExactAndAddressChecksum(t *testing.T) {
	cfg := settings.Config{MoneroRateAtomicAmount: 1000000000000, MoneroRateTokenUnits: 10000000000}
	for _, prices := range [][2]int64{{4300000, 40000}, {4321987, 38791}, {10000000, 14327}} {
		rate, err := bitcoinFundingRatio(cfg, prices[0], prices[1])
		if err != nil || rate.AtomicAmount > bitcoinSafeInteger || rate.TokenUnits > bitcoinSafeInteger {
			t.Fatalf("rate=%+v error=%v", rate, err)
		}
		got, err := bitcoinTokenUnits(123456789, rate)
		expected := new(big.Int).Mul(big.NewInt(123456789), big.NewInt(prices[0]))
		expected.Mul(expected, big.NewInt(cfg.MoneroRateTokenUnits))
		expected.Quo(expected, new(big.Int).Mul(big.NewInt(100000000), big.NewInt(prices[1])))
		if err != nil || got != expected.Int64() {
			t.Fatalf("conversion=%d expected=%s error=%v", got, expected, err)
		}
	}
	if _, err := bitcoinTokenUnits(bitcoinMaximumSats, protocol.BitcoinRate{AtomicAmount: 1, TokenUnits: math.MaxInt64}); err == nil {
		t.Fatal("overflow accepted")
	}
	if !bitcoinAddressValid(bitcoinTestAddress) {
		t.Fatal("valid mainnet address rejected")
	}
	for _, address := range []string{bitcoinTestAddress[:41] + "q", strings.ToUpper(bitcoinTestAddress), "tb" + bitcoinTestAddress[2:], "bc1qfake", ""} {
		if bitcoinAddressValid(address) {
			t.Fatalf("invalid address accepted: %s", address)
		}
	}
}

// A deleted identity cannot be rebound to an old address, even after recreation.
func TestBitcoinDeletedAccountAddressDisabled(t *testing.T) {
	server, store, f, handler, identity := newBitcoinTestServer(t)
	bitcoinTestAllocate(t, handler, identity)
	if err := store.DeleteAccount(context.Background(), identity.UserID); err != nil {
		t.Fatal(err)
	}
	var disabled string
	if err := store.Database.QueryRow("SELECT disabled_at FROM bitcoin_account_addresses WHERE account_id=?1", identity.UserID).Scan(&disabled); err != nil || disabled == "" {
		t.Fatalf("deleted address disabled=%s err=%v", disabled, err)
	}
	f.coins = []bitcoinCoin{bitcoinTestCoin(0, 100, 6)}
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	bitcoinTestBalance(t, store, identity.UserID, 0)
}

func TestBitcoinSnapshotLedgerRollbackAndConcurrentAddressReuse(t *testing.T) {
	server, store, f, handler, identity := newBitcoinTestServer(t)
	bitcoinTestAllocate(t, handler, identity)
	var group sync.WaitGroup
	for range 8 {
		group.Add(1)
		go func() {
			defer group.Done()
			bitcoinTestAllocate(t, handler, identity)
		}()
	}
	group.Wait()
	if f.allocations != 1 {
		t.Fatalf("allocations=%d want=1", f.allocations)
	}
	f.coins = []bitcoinCoin{bitcoinTestCoin(0, 100, 6), bitcoinTestCoin(1, 200, 6)}
	_, err := store.Database.Exec(`CREATE TRIGGER bitcoin_fixture_failure BEFORE INSERT ON bitcoin_deposits WHEN NEW.output_index=1 BEGIN SELECT RAISE(ABORT,'fixture failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	if err := bitcoinDepositsSweep(server, t.Context()); err == nil {
		t.Fatal("expected settlement failure")
	}
	bitcoinTestBalance(t, store, identity.UserID, 0)
	var processed int
	if err := store.Database.QueryRow("SELECT COUNT(*) FROM token_processed_payments WHERE provider='bitcoin_account'").Scan(&processed); err != nil || processed != 0 {
		t.Fatalf("partial processed payments=%d err=%v", processed, err)
	}
	if _, err := store.Database.Exec("DROP TRIGGER bitcoin_fixture_failure"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	bitcoinTestBalance(t, store, identity.UserID, 3225000)
}

func TestBitcoinWorkerOnlyStartsForConfiguredWallet(t *testing.T) {
	for _, configured := range []bool{false, true} {
		server, _, _, _, _ := newBitcoinTestServer(t)
		if !configured {
			server.Cfg.BitcoinWalletRPCURL = ""
		}
		called := make(chan bool, 1)
		worker := func(*Server, context.Context) { called <- true }
		var group sync.WaitGroup
		startupStartWorkers(server, t.Context(), &group, Workers{Bitcoin: worker})
		group.Wait()
		select {
		case <-called:
			if !configured {
				t.Fatal("Bitcoin worker started without wallet configuration")
			}
		default:
			if configured {
				t.Fatal("Bitcoin worker did not start")
			}
		}
	}
}

func TestBitcoinSpentDepositAndCoinjoinKeepCustomerCredit(t *testing.T) {
	for _, operation := range []string{"ordinary-send", "coinjoin"} {
		t.Run(operation, func(t *testing.T) {
			server, store, f, handler, identity := newBitcoinTestServer(t)
			bitcoinTestAllocate(t, handler, identity)
			received := bitcoinTestCoin(0, 12345, 6)
			f.coins = []bitcoinCoin{received}
			if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
				t.Fatal(err)
			}
			// The complete snapshot retains spent outputs, preserving the original
			// outpoint, address, value and receive confirmations after the spend.
			received.SpentBy = strings.Repeat("e", 64)
			received.Confirmations = 30
			change := bitcoinCoin{TxID: received.SpentBy, Index: 0, Amount: 10000, Address: "1A1zP1eP5QGefi2DMPTfTL5SLmv7DivfNa", Confirmed: true, Confirmations: 1}
			f.coins = []bitcoinCoin{received, change}
			for range 3 {
				if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			bitcoinTestBalance(t, store, identity.UserID, 12345*10750)
			deposits, err := bitcoinListDeposits(t.Context(), store.Database, identity.UserID)
			if err != nil || len(deposits) != 1 || deposits[0].Status != "credited" {
				t.Fatalf("spent deposit=%+v err=%v", deposits, err)
			}
			var reversals int
			if err := store.Database.QueryRow("SELECT COUNT(*) FROM token_ledger WHERE source_type='bitcoin_reorg'").Scan(&reversals); err != nil || reversals != 0 {
				t.Fatalf("ordinary spend revoked Dew: reversals=%d error=%v", reversals, err)
			}
		})
	}
}

func TestBitcoinReorgHoldPersistsWhenIssuerUnavailable(t *testing.T) {
	server, store, f, handler, identity := newBitcoinTestServer(t)
	bitcoinTestAllocate(t, handler, identity)
	f.coins = []bitcoinCoin{bitcoinTestCoin(0, 100, 6)}
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	signer := server.Cfg.WaoziIssuerPrivateKey
	server.Cfg.WaoziIssuerPrivateKey = nil
	f.coins = []bitcoinCoin{}
	if err := bitcoinDepositsSweep(server, t.Context()); err == nil {
		t.Fatal("missing issuer was not reported")
	}
	// A signing-key outage must not roll back the already-observed reorg hold.
	spent := tokenLedgerSpend(store.Database, t.Context(), signer, ledger.TokenEventInput{AccountID: identity.UserID, EventType: "debit", AmountDelta: -1, SourceType: "spend", SourceRef: "test"}, "outage-spend", ledger.ErrTokenIssuerReadOnly)
	if spent.Error == nil || !strings.Contains(spent.Error.Error(), "hold") {
		t.Fatalf("reorg hold lost during issuer outage: %v", spent.Error)
	}
	server.Cfg.WaoziIssuerPrivateKey = signer
	if err := bitcoinDepositsSweep(server, t.Context()); err != nil {
		t.Fatal(err)
	}
	bitcoinTestBalance(t, store, identity.UserID, 0)
}
