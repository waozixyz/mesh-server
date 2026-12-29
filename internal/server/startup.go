package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"mesh/internal/authn"
	"mesh/internal/catalog"
	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/netutil"
	"mesh/internal/settings"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Worker func(*Server, context.Context)

type Workers struct {
	Walt      Worker
	PayPal    Worker
	Bitcoin   Worker
	Invoices  Worker
	Mesh      Worker
	Discovery Worker
	Retention Worker
	Rates     Worker
	Google    Worker
	Referrals Worker
}

type VerifierFactory func() authn.VerifierResult

type Listen func(*http.Server) error

type Shutdown func(*http.Server, context.Context) error

type WorkerTask struct {
	Group    *sync.WaitGroup
	Callback Worker
	Server   *Server
	Context  context.Context
}

func startupRunWorker(task WorkerTask) {
	defer task.Group.Done()
	task.Callback(task.Server, task.Context)
}

func startupStartWorker(group *sync.WaitGroup, callback Worker, server *Server, ctx context.Context) {
	if callback == nil {
		return
	}
	group.Add(1)
	go startupRunWorker(WorkerTask{Group: group, Callback: callback, Server: server, Context: ctx})
}

func startupRunInvoices(server *Server, ctx context.Context) {
	interval := settings.EnvInt("MESH_MONERO_RECONCILE_SECONDS", 60)
	if interval < 1 || interval > 2147483 {
		log.Fatal("invalid MESH_MONERO_RECONCILE_SECONDS")
	}
	moneroInvoicesRun(server.monero(), ctx, time.Duration(interval)*time.Second)
}

func startupRunReferrals(server *Server, ctx context.Context) {
	referralSettlementRun(server.Store.Database, ctx, server.Cfg)
}

func startupRunGoogle(server *Server, ctx context.Context) {
	values := server.tokens()
	googlePlayReconciliationRun(server.Store.Database, ctx, server.Cfg, values.IssuerUnavailable, time.Minute)
}

func startupRunMesh(server *Server, ctx context.Context) {
	meshRun(server.mesh(), ctx)
}

func startupRunDiscovery(server *Server, ctx context.Context) {
	discoveryRun(&server.Cfg, &server.Node, ctx, discoveryRegister, discoveryShutdown)
}

func startupRunRetention(server *Server, ctx context.Context) {
	retentionRun(server.Store.Database, ctx, time.Hour, server.Cfg.DBPath, server.Cfg.TrashPurgeDays)
}

func startupBtcRates() bool {
	return settings.Bool(settings.ConfigGetenv("MESH_BTC_RATE_REFRESH_ENABLED"), true)
}

func startupXmrRates() bool {
	return settings.Bool(settings.ConfigGetenv("MESH_XMR_RATE_REFRESH_ENABLED"), true)
}

// The listener opens only after the saved rates are in memory. Otherwise the
// first request after a restart can find them missing.
func startupLoadRates(server *Server, ctx context.Context) {
	if startupBtcRates() {
		if err := exchangeRateLoadMarket(server.Store.Database, ctx, btcMarket); err != nil {
			slog.Warn("exchange rate load failed", "error", err)
		}
	}
	if startupXmrRates() {
		if err := exchangeRateLoad(server.Store.Database, ctx); err != nil {
			slog.Warn("exchange rate load failed", "error", err)
		}
	}
}

func startupRunRates(server *Server, ctx context.Context) {
	var workers sync.WaitGroup
	if startupBtcRates() {
		workers.Add(1)
		go func() {
			defer workers.Done()
			exchangeRateRunMarket(server.Store.Database, ctx, exchangeRateBtcSources(), time.Minute, btcMarket)
		}()
	}
	defer workers.Wait()
	if !startupXmrRates() {
		return
	}
	interval := settings.EnvInt("MESH_XMR_RATE_REFRESH_INTERVAL_SECONDS", 600)
	if interval < 1 || interval > 2147483 {
		log.Fatal("invalid MESH_XMR_RATE_REFRESH_INTERVAL_SECONDS")
	}
	exchangeRateRun(server.Store.Database, ctx, exchangeRateSources(), time.Duration(interval)*time.Second)
}

func startupLocalHTTPURL(address string) string {
	split := netutil.SplitHostPort(address)
	host := split.Host
	if split.Error != nil {
		return "http://" + address
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, split.Port)
}

func startupNativeWorkers() Workers {
	return Workers{
		Walt:      startupRunWalt,
		PayPal:    startupRunPayPal,
		Bitcoin:   startupRunBitcoin,
		Invoices:  startupRunInvoices,
		Mesh:      startupRunMesh,
		Discovery: startupRunDiscovery,
		Retention: startupRunRetention,
		Rates:     startupRunRates,
		Google:    startupRunGoogle,
		Referrals: startupRunReferrals,
	}
}

func startupStartWorkers(server *Server, ctx context.Context, group *sync.WaitGroup, workers Workers) {
	if server.Cfg.WaltPay.Store != "" && server.Cfg.WaltPay.Key != "" {
		startupStartWorker(group, workers.Walt, server, ctx)
	}
	if server.Cfg.PayPal.Configured() {
		startupStartWorker(group, workers.PayPal, server, ctx)
	}
	startupStartWorker(group, workers.Referrals, server, ctx)
	if server.Cfg.BitcoinWalletRPCURL != "" {
		startupStartWorker(group, workers.Bitcoin, server, ctx)
	}
	if googlePlayHasVerifier(server.Cfg) {
		startupStartWorker(group, workers.Google, server, ctx)
	}
	if server.Cfg.TokenDirectPurchasesEnabled || strings.TrimSpace(server.Cfg.MoneroWalletRPCURL) != "" {
		startupStartWorker(group, workers.Invoices, server, ctx)
	}
	startupStartWorker(group, workers.Mesh, server, ctx)
	startupStartWorker(group, workers.Discovery, server, ctx)
	startupStartWorker(group, workers.Retention, server, ctx)
	startupStartWorker(group, workers.Rates, server, ctx)
}

func startupShutdownOnCancel(server *http.Server, ctx context.Context, shutdown Shutdown) {
	<-ctx.Done()
	deadline, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err := shutdown(server, deadline)
	if err != nil {
		slog.Error("HTTP shutdown failed", "error", err)
	}
}

func startupServe(server *http.Server, configuration settings.Config, ctx context.Context, stop context.CancelFunc, group *sync.WaitGroup, listen Listen, shutdown Shutdown) {
	go startupShutdownOnCancel(server, ctx, shutdown)
	slog.Info("Mesh sync server listening", "url", startupLocalHTTPURL(configuration.Addr), "addr", configuration.Addr, "base_url", configuration.BaseURL, "db", configuration.DBPath)
	err := listen(server)
	if err != nil && err != transport.HTTPServerClosed() {
		slog.Error("serve failed", "error", err)
	}
	stop()
	group.Wait()
}

func startupWithNodeKey(configuration settings.Config) settings.Config {
	privateKey := []byte(configuration.NodeIdentityPrivateKey)
	if len(privateKey) == 0 {
		key := nodeIdentityLoadOrCreateKey(configuration.NodeIdentityKeyFile)
		if key.Error != nil {
			log.Fatalf("could not load the Mesh node identity: %v", key.Error)
		}
		configuration.NodeIdentityPrivateKey = key.Value
	}
	return configuration
}

func startupApplyRescale(configuration settings.Config, name string, factor int64) error {
	issuer := tokenPolicyIssuer(configuration, errors.New("rescaling needs the Dew issuer private key"))
	if issuer.Error != nil {
		return issuer.Error
	}
	opened := storeOpen(configuration.DBPath)
	if opened.Error != nil {
		return opened.Error
	}
	store := opened.Value
	defer dbutil.IgnoreCleanupError(store.Close)
	ctx := context.Background()
	result := tokenRescaleApply(store.Database, ctx, issuer.Value, name, factor)
	if result.Error != nil {
		return result.Error
	}
	status := "applied"
	if !result.Applied {
		status = "already applied"
	}
	fmt.Printf("Dew rescale %s: factor %d, %d accounts credited, %d units before, %d units after, %d invoices and %d deposits scaled\n",
		status, int64(result.Factor), int64(result.Accounts), int64(result.UnitsBefore), int64(result.UnitsAfter), int64(result.Intents), int64(result.Deposits))
	checkpoint := ledger.TokenCheckpointCreate(store.Database,
		ctx, issuer.Value, errDewIssuerUnavailable)
	if checkpoint.Error != nil {
		return checkpoint.Error
	}
	fmt.Printf("Dew checkpoint at ledger sequence %d, root %s\n", int64(checkpoint.Value.LedgerSeq), checkpoint.Value.LedgerRoot)
	return nil
}

func startupRescaleDew(configuration settings.Config, arguments []string) error {
	usage := errors.New("usage: mesh rescale-dew NAME FACTOR")
	if len(arguments) != 2 {
		return usage
	}
	factor := authn.TokenParseInteger(arguments[1])
	if !factor.IsOk {
		return usage
	}
	return startupApplyRescale(configuration, arguments[0], factor.Value)
}

func startupDewRatio(configuration settings.Config, arguments []string) error {
	usage := errors.New("usage: mesh dew-ratio NAME ATOMIC UNITS [PRODUCTS]")
	if len(arguments) != 3 && len(arguments) != 4 {
		return usage
	}
	atomic := authn.TokenParseInteger(arguments[1])
	units := authn.TokenParseInteger(arguments[2])
	if !atomic.IsOk || !units.IsOk || atomic.Value <= 0 || units.Value <= 0 {
		return usage
	}
	wanted := ""
	if len(arguments) == 4 {
		wanted = arguments[3]
	}
	currentAtomic := configuration.MoneroRateAtomicAmount
	currentUnits := configuration.MoneroRateTokenUnits
	raised := currentAtomic != atomic.Value || currentUnits != units.Value
	var factor int64 = 1
	if raised {
		if currentAtomic != atomic.Value || currentUnits <= 0 || units.Value%currentUnits != 0 || units.Value/currentUnits < 2 {
			return errors.New("the Dew ratio only rises by a whole factor at the same MONERO_RATE_ATOMIC_AMOUNT")
		}
		factor = units.Value / currentUnits
	}
	rawProducts := settings.EnvString("MESH_TOKEN_PRODUCTS", "")
	var products ProductsResult
	products.Value = rawProducts
	if raised {
		products = tokenRescaleScaleProducts(rawProducts, factor)
		if products.Error != nil {
			return products.Error
		}
	}
	products = tokenRescaleAddProducts(products.Value, wanted, atomic.Value, units.Value)
	if products.Error != nil {
		return products.Error
	}
	if raised {
		err := startupApplyRescale(configuration, arguments[0], factor)
		if err != nil {
			return err
		}
		fmt.Printf("MONERO_RATE_ATOMIC_AMOUNT=%d\n", int64(atomic.Value))
		fmt.Printf("MONERO_RATE_TOKEN_UNITS=%d\n", int64(units.Value))
	} else {
		fmt.Println("Dew ratio unchanged")
	}
	if products.Value != rawProducts || (raised && rawProducts != "") {
		fmt.Printf("MESH_TOKEN_PRODUCTS=%s\n", products.Value)
	}
	return nil
}

func startupRewardDew(configuration settings.Config, arguments []string) error {
	usage := errors.New("usage: mesh reward-dew REWARD ACCOUNT DEW")
	if len(arguments) != 3 {
		return usage
	}
	dew := authn.TokenParseInteger(arguments[2])
	if !dew.IsOk || dew.Value <= 0 || dew.Value > 1000000 {
		return usage
	}
	issuer := tokenPolicyIssuer(configuration, errors.New("rewards need the Dew issuer private key"))
	if issuer.Error != nil {
		return issuer.Error
	}
	opened := storeOpen(configuration.DBPath)
	if opened.Error != nil {
		return opened.Error
	}
	store := opened.Value
	defer dbutil.IgnoreCleanupError(store.Close)
	ctx := context.Background()
	reward := arguments[0]
	if !wire.ValidNamespace(reward) {
		return errors.New("invalid reward")
	}
	found := accountLookupResolve(store.Database, ctx, arguments[1])
	if found.Error != nil {
		return found.Error
	}
	if !found.Found {
		return errors.New("unknown account")
	}
	account := found.Value
	tx, err := store.Database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	unavailable := errDewIssuerUnavailable
	credited := tokenLedgerCreditPaymentTx(tx, ctx, issuer.Value, "reward-v1", tokenRewardPaymentID(reward, account), tokenRewardRewardEvent(account, reward, dew.Value*1000000), unavailable)
	if credited.Error != nil {
		return credited.Error
	}
	balance := tokenLedgerBalanceTx(tx, ctx, account, "waozi:token")
	if balance.Error != nil {
		return balance.Error
	}
	checkpoint := ledger.TokenCheckpointCreateTx(tx, ctx, issuer.Value, unavailable)
	if checkpoint.Error != nil {
		return checkpoint.Error
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	status := "credited"
	if !credited.Created {
		status = "already credited"
	}
	fmt.Printf("Dew reward %s %s: %d Dew to account %s, balance now %d units\n", reward, status, dew.Value, account, balance.Value)
	fmt.Printf("Dew checkpoint at ledger sequence %d, root %s\n", int64(checkpoint.Value.LedgerSeq), checkpoint.Value.LedgerRoot)
	return nil
}

func startupSettleCampaign(configuration settings.Config, store *Store) {
	issuer := tokenPolicyIssuer(configuration, errors.New("rewards need the Dew issuer private key"))
	if issuer.Error != nil {
		return
	}
	settled := rewardHTTPSettleCampaign(store.Database,
		context.Background(), issuer.Value)
	if settled.Error != nil {
		slog.Error("settle campaign reward places", "error", settled.Error)
		return
	}
	if settled.Accounts > 0 {
		slog.Info("campaign reward places settled", "accounts", int64(settled.Accounts), "units", int64(settled.Units))
	}
}

func startupRunPrepared(configuration settings.Config, arguments []string, createVerifier VerifierFactory, signer SignPrivateKey) {
	if len(arguments) > 1 {
		args := arguments[2:]
		switch arguments[1] {
		case "inspect":
			if err := inspectRun(context.Background(), args, InspectOptions{DBPath: configuration.DBPath}); err != nil {
				log.Fatalf("inspect: %v", err)
			}
			return
		case "reward-dew":
			if err := startupRewardDew(configuration, args); err != nil {
				log.Fatalf("reward-dew: %v", err)
			}
			return
		case "rescale-dew":
			if err := startupRescaleDew(configuration, args); err != nil {
				log.Fatalf("rescale-dew: %v", err)
			}
			return
		case "dew-ratio":
			if err := startupDewRatio(configuration, args); err != nil {
				log.Fatalf("dew-ratio: %v", err)
			}
			return
		}
	}
	billingError := storagePlanConfigurationError(configuration)
	if billingError != nil {
		log.Fatalf("storage billing configuration: %v", billingError)
	}
	opened := storeOpen(configuration.DBPath)
	if opened.Error != nil {
		log.Fatalf("open store: %v", opened.Error)
	}
	store := opened.Value
	defer dbutil.IgnoreCleanupError(store.Close)
	startupSettleCampaign(configuration, store)
	verifier := createVerifier()
	if verifier.Error != nil {
		if errors.Is(verifier.Error, authn.ErrVerifierUnavailable) {
			log.Fatal("ML-DSA-44 verifier unavailable: build with CGO_ENABLED=1 and liboqs installed")
		}
		log.Fatalf("create verifier: %v", verifier.Error)
	}
	if endpoint := settings.ConfigGetenv("MESH_GOOGLE_SIGNIN_TEST_CERTIFICATES_URL"); endpoint != "" {
		parsed, err := url.Parse(endpoint)
		if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.User != nil || parsed.Path == "" {
			log.Fatal("invalid Google sign-in test certificate URL")
		}
		port, err := strconv.ParseUint(parsed.Port(), 10, 16)
		if err != nil || port == 0 {
			log.Fatal("invalid Google sign-in test certificate port")
		}
		GoogleCertificatesURL = endpoint
	}
	if !lumiTelegramEnsureSchema(store.Database, context.Background()) {
		log.Fatal("could not initialize Telegram tables")
	}
	scope := netutil.NetworkScope{LANOnly: configuration.NodeLANOnly, Networks: configuration.NodeLANNetworks}
	if err := netutil.Validate(scope, configuration.Addr); err != nil {
		log.Fatal(err)
	}
	if err := catalog.AppNetworkStoredAllowed(scope, store.Database, context.Background()); err != nil {
		log.Fatal(err)
	}
	server := serverNew(configuration, store, verifier.Value, signer)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var group sync.WaitGroup
	// Retire expired files before reporting that this node is ready.
	if err := retentionPruneFiles(store.Database, ctx, configuration.DBPath, time.Now(), configuration.TrashPurgeDays); err != nil {
		log.Fatalf("initial data retention: %v", err)
	}
	startupLoadRates(server, ctx)
	startupStartWorkers(server, ctx, &group, startupNativeWorkers())
	listener := transport.HTTPServerNew(configuration.Addr, server.Routes())
	startupServe(listener, configuration, ctx, stop, &group, transport.HTTPServerListen, transport.HTTPServerShutdown)
}

func startupRun(configuration settings.Config, arguments []string, createVerifier VerifierFactory, signer SignPrivateKey) {
	startupRunPrepared(startupWithNodeKey(configuration), arguments, createVerifier, signer)
}

func startupMain(createVerifier VerifierFactory, signer SignPrivateKey) {
	configuration := startupWithNodeKey(settings.Load())
	startupRunPrepared(configuration, os.Args, createVerifier, signer)
}
