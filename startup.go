package main

import (
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type WorkerGroup = sync.WaitGroup

type Worker func(*Server, Context)

type Workers struct {
	Invoices  Worker
	Mesh      Worker
	Discovery Worker
	Retention Worker
	Rates     Worker
	Google    Worker
	Referrals Worker
}

type VerifierFactory func() VerifierResult

type Listen func(*HTTPServer) Error

type Shutdown func(*HTTPServer, Context) Error

type Signal = os.Signal

type startupCancelCallback func(CancelFunc)

type CloseCallback func(*Store)

type WorkerTask struct {
	Group    *WorkerGroup
	Callback Worker
	Server   *Server
	Context  Context
}

type ShutdownTask struct {
	Server   *HTTPServer
	Context  Context
	Shutdown Shutdown
}

type WorkerCallback func(WorkerTask)

type ShutdownCallback func(ShutdownTask)

func startupArguments() []string {
	return os.Args
}

func startupInterrupt() Signal {
	return os.Interrupt
}

func startupTerminate() Signal {
	return syscall.SIGTERM
}

func startupNotifyContext(Parent Context, Interrupt Signal, Terminate Signal) Cancellation {
	var result Cancellation
	result.Value, result.Cancel = signal.NotifyContext(Parent, Interrupt, Terminate)
	return result
}

func startupCancelAtReturn(Callback startupCancelCallback, Cancel CancelFunc) {
	Callback(Cancel)
}

func startupCloseAtReturn(Callback CloseCallback, Store *Store) {
	Callback(Store)
}

func startupSpawnWorker(Callback WorkerCallback, Task WorkerTask) {
	go Callback(Task)
}

func startupSpawnShutdown(Callback ShutdownCallback, Task ShutdownTask) {
	go Callback(Task)
}

const Second = 1000000000

func startupGetenv(key string) string {
	return configEnvString(key, "")
}

func startupCloseStore(store *Store) {
	storeClose(store)
}

func startupRunWorker(task WorkerTask) {
	defer task.Group.Done()
	task.Callback(task.Server, task.Context)
}

func startupStartWorker(group *WorkerGroup, callback Worker, server *Server, context Context) {
	if callback == nil {
		return
	}
	var task WorkerTask
	task.Group = group
	task.Callback = callback
	task.Server = server
	task.Context = context
	group.Add(1)
	startupSpawnWorker(startupRunWorker, task)
}

func startupRunShutdown(task ShutdownTask) {
	startupShutdownOnCancel(task.Server, task.Context, task.Shutdown)
}

func startupRunInvoices(server *Server, context Context) {
	interval := configEnvInt("MESH_MONERO_RECONCILE_SECONDS", 60)
	if interval < 1 || interval > 2147483 {
		log.Fatal("invalid MESH_MONERO_RECONCILE_SECONDS")
	}
	moneroInvoicesRun(serverMonero(server), context, time.Duration(interval)*time.Second)
}

func startupRunReferrals(server *Server, context Context) {
	referralSettlementRun(server.Store.Database, context, server.Cfg)
}

func startupRunGoogle(server *Server, context Context) {
	values := serverTokens(server)
	googlePlayReconciliationRun(server.Store.Database, context, server.Cfg, values.IssuerUnavailable, Duration(60000000000))
}

func startupRunMesh(server *Server, context Context) {
	meshRun(serverMesh(server), context)
}

func startupRunDiscovery(server *Server, context Context) {
	discoveryRun(&server.Cfg, &server.Node, context, discoveryRegister, discoveryShutdown)
}

func startupRunRetention(server *Server, context Context) {
	retentionRun(server.Store.Database, context, Duration(3600000000000), server.Cfg.DBPath, server.Cfg.TrashPurgeDays)
}

func startupRunRates(server *Server, context Context) {
	if !configValuesBool(configGetenv("MESH_XMR_RATE_REFRESH_ENABLED"), true) {
		return
	}
	interval := configEnvInt("MESH_XMR_RATE_REFRESH_INTERVAL_SECONDS", 600)
	if interval < 1 || interval > 2147483 {
		log.Fatal("invalid MESH_XMR_RATE_REFRESH_INTERVAL_SECONDS")
	}
	exchangeRateRun(server.Store.Database, context, exchangeRateSources(), time.Duration(interval)*time.Second)
}

func startupLocalHTTPURL(address string) string {
	split := netSplitHostPort(address)
	host := split.Host
	if split.Error != nil {
		parts := []string{"http://", address}
		return strings.Join(parts, "")
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	parts := []string{"http://", net.JoinHostPort(host, split.Port)}
	return strings.Join(parts, "")
}

func startupNativeWorkers() Workers {
	var result Workers
	result.Invoices = startupRunInvoices
	result.Mesh = startupRunMesh
	result.Discovery = startupRunDiscovery
	result.Retention = startupRunRetention
	result.Rates = startupRunRates
	result.Referrals = startupRunReferrals
	result.Google = startupRunGoogle
	return result
}

func startupStartWorkers(server *Server, context Context, group *WorkerGroup, workers Workers) {
	startupStartWorker(group, workers.Referrals, server, context)
	if googlePlayHasVerifier(server.Cfg) {
		startupStartWorker(group, workers.Google, server, context)
	}
	if server.Cfg.TokenDirectPurchasesEnabled || strings.TrimSpace(server.Cfg.MoneroWalletRPCURL) != "" {
		startupStartWorker(group, workers.Invoices, server, context)
	}
	startupStartWorker(group, workers.Mesh, server, context)
	startupStartWorker(group, workers.Discovery, server, context)
	startupStartWorker(group, workers.Retention, server, context)
	startupStartWorker(group, workers.Rates, server, context)
}

func startupShutdownOnCancel(server *HTTPServer, context Context, shutdown Shutdown) {
	var cases [1]ReflectSelectCase
	cases[0] = selectReceive(contextDone(context))
	selectSelect(cases[:1:1])
	deadline := contextWithTimeout(contextBackground(), Duration(15000000000))
	defer startupCancelAtReturn(contextCancel, deadline.Cancel)
	err := shutdown(server, deadline.Value)
	if err != nil {
		slog.Error("HTTP shutdown failed", "error", err)
	}
}

func startupServe(server *HTTPServer, configuration Config, context Context, stop CancelFunc, group *WorkerGroup, listen Listen, shutdown Shutdown) {
	var task ShutdownTask
	task.Server = server
	task.Context = context
	task.Shutdown = shutdown
	startupSpawnShutdown(startupRunShutdown, task)
	slog.Info("Mesh sync server listening", "url", startupLocalHTTPURL(configuration.Addr), "addr", configuration.Addr, "base_url", configuration.BaseURL, "db", configuration.DBPath)
	err := listen(server)
	if err != nil && err != httpServerClosed() {
		slog.Error("serve failed", "error", err)
	}
	contextCancel(stop)
	group.Wait()
}

func startupWithNodeKey(configuration Config) Config {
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

func startupApplyRescale(configuration Config, name string, factor int64) Error {
	issuer := tokenPolicyIssuer(configuration, errorsNew("rescaling needs the Dew issuer private key"))
	if issuer.Error != nil {
		return issuer.Error
	}
	opened := storeOpen(configuration.DBPath)
	if opened.Error != nil {
		return opened.Error
	}
	store := opened.Value
	defer startupCloseAtReturn(startupCloseStore, store)
	context := contextBackground()
	result := tokenRescaleApply(store.Database, context, issuer.Value, name, factor)
	if result.Error != nil {
		return result.Error
	}
	status := "applied"
	if !result.Applied {
		status = "already applied"
	}
	fmt.Printf("Dew rescale %s: factor %d, %d accounts credited, %d units before, %d units after, %d invoices and %d deposits scaled\n",
		status, int64(result.Factor), int64(result.Accounts), int64(result.UnitsBefore), int64(result.UnitsAfter), int64(result.Intents), int64(result.Deposits))
	checkpoint := tokenCheckpointCreate(store.Database,
		context, issuer.Value, errorsNew("Dew issuer unavailable"))
	if checkpoint.Error != nil {
		return checkpoint.Error
	}
	fmt.Printf("Dew checkpoint at ledger sequence %d, root %s\n", int64(checkpoint.Value.LedgerSeq), checkpoint.Value.LedgerRoot)
	return nil
}

func startupRescaleDew(configuration Config, arguments []string) Error {
	usage := errorsNew("usage: mesh rescale-dew NAME FACTOR")
	if len(arguments) != 2 {
		return usage
	}
	factor := tokenParseInteger(arguments[1])
	if !factor.IsOk {
		return usage
	}
	return startupApplyRescale(configuration, arguments[0], factor.Value)
}

func startupDewRatio(configuration Config, arguments []string) Error {
	usage := errorsNew("usage: mesh dew-ratio NAME ATOMIC UNITS [PRODUCTS]")
	if len(arguments) != 3 && len(arguments) != 4 {
		return usage
	}
	atomic := tokenParseInteger(arguments[1])
	units := tokenParseInteger(arguments[2])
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
			return errorsNew("the Dew ratio only rises by a whole factor at the same MONERO_RATE_ATOMIC_AMOUNT")
		}
		factor = units.Value / currentUnits
	}
	rawProducts := startupGetenv("MESH_TOKEN_PRODUCTS")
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

func startupRewardDew(configuration Config, arguments []string) Error {
	usage := errorsNew("usage: mesh reward-dew REWARD ACCOUNT DEW")
	if len(arguments) != 3 {
		return usage
	}
	dew := tokenParseInteger(arguments[2])
	if !dew.IsOk || dew.Value <= 0 || dew.Value > 1000000 {
		return usage
	}
	issuer := tokenPolicyIssuer(configuration, errorsNew("rewards need the Dew issuer private key"))
	if issuer.Error != nil {
		return issuer.Error
	}
	opened := storeOpen(configuration.DBPath)
	if opened.Error != nil {
		return opened.Error
	}
	store := opened.Value
	defer startupCloseAtReturn(startupCloseStore, store)
	context := contextBackground()
	reward := arguments[0]
	if !identityValidNamespace(reward) {
		return errorsNew("invalid reward")
	}
	found := accountLookupResolve(store.Database, context, arguments[1])
	if found.Error != nil {
		return found.Error
	}
	if !found.Found {
		return errorsNew("unknown account")
	}
	account := found.Value
	tx, err := store.Database.BeginTx(context, nil)
	if err != nil {
		return err
	}
	defer ignoreCleanupError(tx.Rollback)
	unavailable := errorsNew("Dew issuer unavailable")
	credited := tokenLedgerCreditPaymentTx(tx, context, issuer.Value, "reward-v1", tokenRewardPaymentID(reward, account), tokenRewardRewardEvent(account, reward, dew.Value*1000000), unavailable)
	if credited.Error != nil {
		return credited.Error
	}
	balance := tokenLedgerBalanceTx(tx, context, account, "waozi:token")
	if balance.Error != nil {
		return balance.Error
	}
	checkpoint := tokenCheckpointCreateTx(tx, context, issuer.Value, unavailable)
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

func startupSettleCampaign(configuration Config, store *Store) {
	issuer := tokenPolicyIssuer(configuration, errorsNew("rewards need the Dew issuer private key"))
	if issuer.Error != nil {
		return
	}
	settled := rewardHttpSettleCampaign(store.Database,
		contextBackground(), issuer.Value)
	if settled.Error != nil {
		slog.Error("settle campaign reward places", "error", settled.Error)
		return
	}
	if settled.Accounts > 0 {
		slog.Info("campaign reward places settled", "accounts", int64(settled.Accounts), "units", int64(settled.Units))
	}
}

func startupRunPrepared(configuration Config, arguments []string, createVerifier VerifierFactory, signer SignPrivateKey) {
	if len(arguments) > 1 && arguments[1] == "inspect" {
		var options InspectOptions
		options.DBPath = configuration.DBPath
		err := inspectRun(contextBackground(),
			arguments[2:int64(len(arguments)):int64(len(arguments))], options)
		if err != nil {
			log.Fatalf("inspect: %v", err)
		}
		return
	}
	if len(arguments) > 1 && arguments[1] == "reward-dew" {
		err := startupRewardDew(configuration, arguments[2:int64(len(arguments)):int64(len(arguments))])
		if err != nil {
			log.Fatalf("reward-dew: %v", err)
		}
		return
	}
	if len(arguments) > 1 && arguments[1] == "rescale-dew" {
		err := startupRescaleDew(configuration, arguments[2:int64(len(arguments)):int64(len(arguments))])
		if err != nil {
			log.Fatalf("rescale-dew: %v", err)
		}
		return
	}
	if len(arguments) > 1 && arguments[1] == "dew-ratio" {
		err := startupDewRatio(configuration, arguments[2:int64(len(arguments)):int64(len(arguments))])
		if err != nil {
			log.Fatalf("dew-ratio: %v", err)
		}
		return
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
	defer startupCloseAtReturn(startupCloseStore, store)
	startupSettleCampaign(configuration, store)
	verifier := createVerifier()
	if verifier.Error != nil {
		if errorsIs(verifier.Error, ErrVerifierUnavailable) {
			log.Fatal("ML-DSA-44 verifier unavailable: build with CGO_ENABLED=1 and liboqs installed")
		}
		log.Fatalf("create verifier: %v", verifier.Error)
	}
	if endpoint := configGetenv("MESH_GOOGLE_SIGNIN_TEST_CERTIFICATES_URL"); endpoint != "" {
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
	if !lumiTelegramEnsureSchema(store.Database, contextBackground()) {
		log.Fatal("could not initialize Telegram tables")
	}
	scope := NetworkScope{LANOnly: configuration.NodeLANOnly, Networks: configuration.NodeLANNetworks}
	if err := networkScopeValidate(scope, configuration.Addr); err != nil {
		log.Fatal(err)
	}
	if err := appNetworkStoredAllowed(scope, store.Database, contextBackground()); err != nil {
		log.Fatal(err)
	}
	server := serverNew(configuration, store, verifier.Value, signer)
	runtime := startupNotifyContext(contextBackground(), startupInterrupt(), startupTerminate())
	defer startupCancelAtReturn(contextCancel, runtime.Cancel)
	var group WorkerGroup
	// Retire expired files before reporting that this node is ready.
	if err := retentionPruneFiles(store.Database, runtime.Value, configuration.DBPath, timeNow(), configuration.TrashPurgeDays); err != nil {
		log.Fatalf("initial data retention: %v", err)
	}
	startupStartWorkers(server, runtime.Value, &group, startupNativeWorkers())
	http := httpServerNew(configuration.Addr, serverRoutes(server))
	startupServe(http, configuration, runtime.Value, runtime.Cancel, &group, httpServerListen, httpServerShutdown)
}

func startupRun(configuration Config, arguments []string, createVerifier VerifierFactory, signer SignPrivateKey) {
	startupRunPrepared(startupWithNodeKey(configuration), arguments, createVerifier, signer)
}

func startupMain(createVerifier VerifierFactory, signer SignPrivateKey) {
	configuration := startupWithNodeKey(configLoad())
	startupRunPrepared(configuration, startupArguments(), createVerifier, signer)
}
