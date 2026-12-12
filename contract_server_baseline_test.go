package main

import (
	"context"
	"net/http"
	"sync"
)

// Original Server construction, dependency getters and routes at 665d300.
type baselineVerifier interface {
	Verify(publicKey, message, signature []byte) bool
}

type baselineServer struct {
	cfg        Config
	store      *Store
	challenges *ChallengeStore
	verifier   baselineVerifier
	syncHub    *SyncHub
	limiter    *RateLimiter
	metrics    *ServerMetrics
	node       NodeIdentity
	// Per-account Monero address allocation locks; key is account ID.
	moneroAddressLocks sync.Map
	// Invoice IDs already reported as carrying uncredited funds, so the
	// expired-invoice sweep logs and counts each one once per process.
	moneroStuckNotified sync.Map
}

func baselineNewServer(cfg Config, store *Store, verifier baselineVerifier) *baselineServer {
	node := nodeIdentityNew(cfg.NodeIdentityPrivateKey)
	if node.Error != nil {
		panic(node.Error)
	}
	return &baselineServer{
		cfg:        cfg,
		store:      store,
		challenges: challengeNew(cfg.ChallengeTTL),
		verifier:   verifier,
		syncHub:    syncHubNew(),
		limiter:    rateLimitNew(),
		metrics:    &ServerMetrics{},
		node:       node.Value,
	}
}

func (s *baselineServer) access() AccountAccess {
	return AccountAccess{
		Database:      s.store.Database,
		Configuration: &s.cfg,
		Challenges:    s.challenges,
		Limiter:       s.limiter,
		Counters:      s.metrics,
		Verify: func(publicKey, message, signature []byte) bool {
			return s.verifier.Verify(publicKey, message, signature)
		},
		Sign: signAccountProof,
	}
}

func (s *baselineServer) operations() Operations {
	return Operations{
		Database:          s.store.Database,
		Path:              s.store.Path,
		Configuration:     &s.cfg,
		Identity:          &s.node,
		Notifications:     s.syncHub,
		Counters:          s.metrics,
		VerifierAvailable: s.verifier != nil,
	}
}

func (s *baselineServer) tokens() Tokens {
	return Tokens{
		Database:          s.store.Database,
		Configuration:     &s.cfg,
		Counters:          s.metrics,
		Limiter:           s.limiter,
		Verify:            s.verifier.Verify,
		ReplayError:       errSignedTxReplay,
		IssuerUnavailable: errTokenIssuerReadOnly,
	}
}

func (s *baselineServer) monero() Monero {
	return Monero{
		Database:          s.store.Database,
		Configuration:     &s.cfg,
		Counters:          s.metrics,
		Limiter:           s.limiter,
		AddressLocks:      &s.moneroAddressLocks,
		StuckNotified:     &s.moneroStuckNotified,
		Verify:            s.verifier.Verify,
		ReplayError:       errSignedTxReplay,
		Unavailable:       errPaymentUnavailable,
		IssuerUnavailable: errTokenIssuerReadOnly,
		MissingUser:       ErrSyncUserNotFound,
	}
}

func (s *baselineServer) accounts() Accounts {
	return Accounts{
		Database:      s.store.Database,
		Configuration: &s.cfg,
		Counters:      s.metrics,
		MissingUser:   ErrSyncUserNotFound,
	}
}

func (s *baselineServer) social() Social {
	return Social{Accounts: s.accounts(), Notifications: s.syncHub}
}

func (s *baselineServer) appRegistry() Registry {
	return Registry{
		Database:      s.store.Database,
		Configuration: &s.cfg,
		Counters:      s.metrics,
		Verify:        s.verifier.Verify,
		ReplayError:   errSignedTxReplay,
		MissingUser:   ErrSyncUserNotFound,
		ScopeNotOwned: errAppScopeNotOwned,
	}
}

func (s *baselineServer) devices() Devices {
	return Devices{
		Database:      s.store.Database,
		Configuration: &s.cfg,
		Counters:      s.metrics,
		Verify:        s.verifier.Verify,
		ReplayError:   errSignedTxReplay,
	}
}

func (s *baselineServer) trust() Trust {
	return Trust{
		Database:      s.store.Database,
		Configuration: &s.cfg,
		Identity:      s.node,
	}
}

func (s *baselineServer) mesh() Mesh {
	return Mesh{
		Database:      s.store.Database,
		Configuration: &s.cfg,
		Identity:      &s.node,
		ConvertError:  baselineAuthenticationError,
	}
}

func (s *baselineServer) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		docsHandle(w, r, s.cfg.DBPath, func(ctx context.Context, databasePath string) PublicStatsResult {
			value, err := s.store.PublicStats(ctx, databasePath)
			return PublicStatsResult{Value: value, Error: err}
		})
	})
	mux.HandleFunc("GET /openapi.json", docsOpenAPI)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.HandleFunc("GET /api/v1/node", s.handleNodeInfo)
	mux.HandleFunc("POST /api/v1/node/pairing/invites", func(w http.ResponseWriter, r *http.Request) {
		trustHttpCreateInvite(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/node/pairing/accept", func(w http.ResponseWriter, r *http.Request) {
		trustHttpAcceptInvite(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/node/pairing/complete", func(w http.ResponseWriter, r *http.Request) {
		trustHttpCompletePairing(s.trust(), w, r)
	})
	mux.HandleFunc("GET /api/v1/node/peers", func(w http.ResponseWriter, r *http.Request) {
		trustHttpListPeers(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/namespaces", func(w http.ResponseWriter, r *http.Request) {
		trustHttpCreateSpace(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/namespaces/claims", func(w http.ResponseWriter, r *http.Request) {
		trustHttpRegisterName(s.trust(), w, r)
	})
	mux.HandleFunc("GET /api/v1/namespaces/resolve", func(w http.ResponseWriter, r *http.Request) {
		trustHttpResolveName(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/node/mesh/export", func(w http.ResponseWriter, r *http.Request) {
		meshExport(s.mesh(), w, r)
	})
	mux.HandleFunc("POST /api/v1/node/mesh/import", func(w http.ResponseWriter, r *http.Request) {
		meshImport(s.mesh(), w, r)
	})
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		appHttpList(s.appRegistry(), w, r)
	})
	mux.HandleFunc("POST /api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		appHttpList(s.appRegistry(), w, r)
	})
	mux.HandleFunc("POST /api/v1/apps/register-signed", func(w http.ResponseWriter, r *http.Request) {
		appHttpRegisterSigned(s.appRegistry(), w, r)
	})
	mux.HandleFunc("GET /api/v1/apps/", func(w http.ResponseWriter, r *http.Request) {
		appHttpRoute(s.appRegistry(), w, r)
	})
	mux.HandleFunc("PUT /api/v1/apps/", func(w http.ResponseWriter, r *http.Request) {
		appHttpRoute(s.appRegistry(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/assets", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpAssets(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/products", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpProducts(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/issuer", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpIssuer(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/balance", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpBalance(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/ledger", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpLedger(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/tokens/spend", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpSpend(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/tokens/purchases/google/verify", func(w http.ResponseWriter, r *http.Request) {
		googlePlayHttpVerify(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/tokens/purchases/monero/invoices", func(w http.ResponseWriter, r *http.Request) {
		moneroInvoicesCreate(s.monero(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/purchases/monero/invoices/", func(w http.ResponseWriter, r *http.Request) {
		moneroInvoicesRead(s.monero(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/purchases/monero/address", func(w http.ResponseWriter, r *http.Request) { moneroDepositsAddress(s.monero(), w, r) })
	mux.HandleFunc("GET /api/v1/tokens/purchases/monero/address/", func(w http.ResponseWriter, r *http.Request) { moneroDepositsAddress(s.monero(), w, r) })
	mux.HandleFunc("GET /api/v1/tokens/purchases/monero/deposits", func(w http.ResponseWriter, r *http.Request) { moneroDepositsDeposits(s.monero(), w, r) })
	mux.HandleFunc("GET /api/v1/tokens/checkpoints/latest", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpLatestCheckpoint(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/receipts/", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpReceipt(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/admin/tokens/manual-credit", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpManualCredit(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/admin/tokens/checkpoint", func(w http.ResponseWriter, r *http.Request) {
		tokenHttpCreateCheckpoint(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/sync/diagnostics", s.handleSyncDiagnostics)
	mux.HandleFunc("GET /api/v1/sync/challenge", s.handleChallenge)
	mux.HandleFunc("GET /api/v1/sync/ws", s.handleSyncWebSocket)
	mux.HandleFunc("POST /api/v1/sync/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/sync/logout", func(w http.ResponseWriter, r *http.Request) {
		accountAccessLogout(s.access(), w, r)
	})
	mux.HandleFunc("POST /api/v1/sync", s.handleSync)
	mux.HandleFunc("POST /api/v1/account/alias", func(w http.ResponseWriter, r *http.Request) {
		accountHttpAlias(s.accounts(), w, r)
	})
	mux.HandleFunc("POST /api/v1/account/profile-icon", func(w http.ResponseWriter, r *http.Request) {
		accountHttpProfileIcon(s.accounts(), w, r)
	})
	mux.HandleFunc("GET /api/v1/account/export", func(w http.ResponseWriter, r *http.Request) {
		accountHttpExport(s.accounts(), w, r)
	})
	mux.HandleFunc("GET /api/v1/account/devices", func(w http.ResponseWriter, r *http.Request) {
		deviceHttpRoute(s.devices(), w, r)
	})
	mux.HandleFunc("POST /api/v1/account/devices", func(w http.ResponseWriter, r *http.Request) {
		deviceHttpRoute(s.devices(), w, r)
	})
	mux.HandleFunc("DELETE /api/v1/account/devices", func(w http.ResponseWriter, r *http.Request) {
		deviceHttpRoute(s.devices(), w, r)
	})
	mux.HandleFunc("GET /api/v1/account/app-grants", func(w http.ResponseWriter, r *http.Request) {
		appHttpGrants(s.appRegistry(), w, r)
	})
	mux.HandleFunc("POST /api/v1/account/app-grants", func(w http.ResponseWriter, r *http.Request) {
		appHttpGrants(s.appRegistry(), w, r)
	})
	mux.HandleFunc("POST /api/v1/account/app-grants/signed", func(w http.ResponseWriter, r *http.Request) {
		appHttpGrantSigned(s.appRegistry(), w, r)
	})
	mux.HandleFunc("DELETE /api/v1/account/app-grants/", func(w http.ResponseWriter, r *http.Request) {
		appHttpGrantRoute(s.appRegistry(), w, r)
	})
	mux.HandleFunc("GET /api/v1/account/app-records", func(w http.ResponseWriter, r *http.Request) {
		appHttpRecords(s.appRegistry(), w, r)
	})
	mux.HandleFunc("DELETE /api/v1/account", s.handleDeleteAccount)
	mux.HandleFunc("POST /api/v1/account/delete", s.handleDeleteAccount)
	mux.HandleFunc("POST /api/v1/account/delete-with-key", s.handleDeleteAccountWithKey)
	mux.HandleFunc("GET /api/v1/friends", func(w http.ResponseWriter, r *http.Request) {
		socialHttpFriends(s.social(), w, r)
	})
	mux.HandleFunc("DELETE /api/v1/friends/", func(w http.ResponseWriter, r *http.Request) {
		socialHttpRemoveFriend(s.social(), w, r)
	})
	mux.HandleFunc("GET /api/v1/friends/requests", func(w http.ResponseWriter, r *http.Request) {
		socialHttpRequests(s.social(), w, r)
	})
	mux.HandleFunc("POST /api/v1/friends/requests", func(w http.ResponseWriter, r *http.Request) {
		socialHttpCreateRequest(s.social(), w, r)
	})
	mux.HandleFunc("POST /api/v1/friends/requests/", func(w http.ResponseWriter, r *http.Request) {
		socialHttpRequestAction(s.social(), w, r)
	})
	mux.HandleFunc("PUT /api/v1/profile/stats", func(w http.ResponseWriter, r *http.Request) {
		socialHttpPutStats(s.social(), w, r)
	})
	mux.HandleFunc("GET /api/v1/friends/stats", func(w http.ResponseWriter, r *http.Request) {
		socialHttpFriendStats(s.social(), w, r)
	})
	return s.withCommonHeaders(mux)
}

func (s *baselineServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	operationalHttpHealth(w, r)
}

func (s *baselineServer) handleReady(w http.ResponseWriter, r *http.Request) {
	operationalHttpReady(s.operations(), w, r)
}

func (s *baselineServer) handleNodeInfo(w http.ResponseWriter, r *http.Request) {
	operationalHttpNode(s.operations(), w, r)
}

func (s *baselineServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	operationalHttpMetrics(s.operations(), w, r)
}

func (s *baselineServer) handleSyncDiagnostics(w http.ResponseWriter, r *http.Request) {
	operationalHttpDiagnostics(s.operations(), w, r)
}

func (s *baselineServer) handleChallenge(w http.ResponseWriter, r *http.Request) {
	accountAccessChallenge(s.access(), w, r)
}

func (s *baselineServer) synchronization() Synchronization {
	return Synchronization{
		Database:      s.store.Database,
		Configuration: &s.cfg,
		Counters:      s.metrics,
		Notifications: s.syncHub,
		Verify: func(publicKey, message, signature []byte) bool {
			return s.verifier.Verify(publicKey, message, signature)
		},
		ReplayError: errSignedTxReplay,
		MissingUser: ErrSyncUserNotFound,
	}
}

func (s *baselineServer) handleSync(w http.ResponseWriter, r *http.Request) {
	syncHttpHandle(s.synchronization(), w, r)
}

func (s *baselineServer) handleLogin(w http.ResponseWriter, r *http.Request) {
	accountAccessLogin(s.access(), w, r)
}

func (s *baselineServer) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	accountAccessDelete(s.access(), w, r)
}

func (s *baselineServer) handleDeleteAccountWithKey(w http.ResponseWriter, r *http.Request) {
	accountAccessDeleteWithKey(s.access(), w, r)
}

func (s *baselineServer) withCommonHeaders(next http.Handler) http.Handler {
	return middlewareNew(&s.metrics, next)
}

func (s *baselineServer) syncSocket() SyncSocket {
	return SyncSocket{
		Database:      s.store.Database,
		Configuration: &s.cfg,
		Counters:      s.metrics,
		Limiter:       s.limiter,
		Hub:           s.syncHub,
	}
}

func (s *baselineServer) handleSyncWebSocket(w http.ResponseWriter, r *http.Request) {
	syncWsHandle(s.syncSocket(), w, r)
}
