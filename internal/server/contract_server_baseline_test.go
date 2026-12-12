package server

import (
	"context"
	"net/http"
	"sync"

	"mesh/internal/authn"
	"mesh/internal/ledger"
	"mesh/internal/records"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

// Original Server construction, dependency getters and routes at 665d300.
type baselineVerifier interface {
	Verify(publicKey, message, signature []byte) bool
}

type baselineServer struct {
	cfg        settings.Config
	store      *Store
	challenges *authn.ChallengeStore
	verifier   baselineVerifier
	syncHub    *records.SyncHub
	limiter    *transport.RateLimiter
	metrics    *transport.ServerMetrics
	node       NodeIdentity
	// Per-account Monero address allocation locks; key is account ID.
	moneroAddressLocks sync.Map
	// Invoice IDs already reported as carrying uncredited funds, so the
	// expired-invoice sweep logs and counts each one once per process.
	moneroStuckNotified sync.Map
}

func baselineNewServer(cfg settings.Config, store *Store, verifier baselineVerifier) *baselineServer {
	node := nodeIdentityNew(cfg.NodeIdentityPrivateKey)
	if node.Error != nil {
		panic(node.Error)
	}
	return &baselineServer{
		cfg:        cfg,
		store:      store,
		challenges: authn.NewChallengeStore(cfg.ChallengeTTL),
		verifier:   verifier,
		syncHub:    records.SyncHubNew(),
		limiter:    transport.NewRateLimiter(),
		metrics:    &transport.ServerMetrics{},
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
		IssuerUnavailable: ledger.ErrTokenIssuerReadOnly,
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
		Unavailable:       ledger.ErrPaymentUnavailable,
		IssuerUnavailable: ledger.ErrTokenIssuerReadOnly,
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
		trustHTTPCreateInvite(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/node/pairing/accept", func(w http.ResponseWriter, r *http.Request) {
		trustHTTPAcceptInvite(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/node/pairing/complete", func(w http.ResponseWriter, r *http.Request) {
		trustHTTPCompletePairing(s.trust(), w, r)
	})
	mux.HandleFunc("GET /api/v1/node/peers", func(w http.ResponseWriter, r *http.Request) {
		trustHTTPListPeers(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/namespaces", func(w http.ResponseWriter, r *http.Request) {
		trustHTTPCreateSpace(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/namespaces/claims", func(w http.ResponseWriter, r *http.Request) {
		trustHTTPRegisterName(s.trust(), w, r)
	})
	mux.HandleFunc("GET /api/v1/namespaces/resolve", func(w http.ResponseWriter, r *http.Request) {
		trustHTTPResolveName(s.trust(), w, r)
	})
	mux.HandleFunc("POST /api/v1/node/mesh/export", func(w http.ResponseWriter, r *http.Request) {
		meshExport(s.mesh(), w, r)
	})
	mux.HandleFunc("POST /api/v1/node/mesh/import", func(w http.ResponseWriter, r *http.Request) {
		meshImport(s.mesh(), w, r)
	})
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		appHTTPList(s.appRegistry(), w, r)
	})
	mux.HandleFunc("POST /api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		appHTTPList(s.appRegistry(), w, r)
	})
	mux.HandleFunc("POST /api/v1/apps/register-signed", func(w http.ResponseWriter, r *http.Request) {
		appHTTPRegisterSigned(s.appRegistry(), w, r)
	})
	mux.HandleFunc("GET /api/v1/apps/", func(w http.ResponseWriter, r *http.Request) {
		appHTTPRoute(s.appRegistry(), w, r)
	})
	mux.HandleFunc("PUT /api/v1/apps/", func(w http.ResponseWriter, r *http.Request) {
		appHTTPRoute(s.appRegistry(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/assets", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPAssets(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/products", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPProducts(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/issuer", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPIssuer(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/balance", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPBalance(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/ledger", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPLedger(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/tokens/spend", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPSpend(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/tokens/purchases/google/verify", func(w http.ResponseWriter, r *http.Request) {
		googlePlayHTTPVerify(s.tokens(), w, r)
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
		tokenHTTPLatestCheckpoint(s.tokens(), w, r)
	})
	mux.HandleFunc("GET /api/v1/tokens/receipts/", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPReceipt(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/admin/tokens/manual-credit", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPManualCredit(s.tokens(), w, r)
	})
	mux.HandleFunc("POST /api/v1/admin/tokens/checkpoint", func(w http.ResponseWriter, r *http.Request) {
		tokenHTTPCreateCheckpoint(s.tokens(), w, r)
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
		accountHTTPAlias(s.accounts(), w, r)
	})
	mux.HandleFunc("POST /api/v1/account/profile-icon", func(w http.ResponseWriter, r *http.Request) {
		accountHTTPProfileIcon(s.accounts(), w, r)
	})
	mux.HandleFunc("GET /api/v1/account/export", func(w http.ResponseWriter, r *http.Request) {
		accountHTTPExport(s.accounts(), w, r)
	})
	mux.HandleFunc("GET /api/v1/account/devices", func(w http.ResponseWriter, r *http.Request) {
		deviceHTTPRoute(s.devices(), w, r)
	})
	mux.HandleFunc("POST /api/v1/account/devices", func(w http.ResponseWriter, r *http.Request) {
		deviceHTTPRoute(s.devices(), w, r)
	})
	mux.HandleFunc("DELETE /api/v1/account/devices", func(w http.ResponseWriter, r *http.Request) {
		deviceHTTPRoute(s.devices(), w, r)
	})
	mux.HandleFunc("GET /api/v1/account/app-grants", func(w http.ResponseWriter, r *http.Request) {
		appHTTPGrants(s.appRegistry(), w, r)
	})
	mux.HandleFunc("POST /api/v1/account/app-grants", func(w http.ResponseWriter, r *http.Request) {
		appHTTPGrants(s.appRegistry(), w, r)
	})
	mux.HandleFunc("POST /api/v1/account/app-grants/signed", func(w http.ResponseWriter, r *http.Request) {
		appHTTPGrantSigned(s.appRegistry(), w, r)
	})
	mux.HandleFunc("DELETE /api/v1/account/app-grants/", func(w http.ResponseWriter, r *http.Request) {
		appHTTPGrantRoute(s.appRegistry(), w, r)
	})
	mux.HandleFunc("GET /api/v1/account/app-records", func(w http.ResponseWriter, r *http.Request) {
		appHTTPRecords(s.appRegistry(), w, r)
	})
	mux.HandleFunc("DELETE /api/v1/account", s.handleDeleteAccount)
	mux.HandleFunc("POST /api/v1/account/delete", s.handleDeleteAccount)
	mux.HandleFunc("POST /api/v1/account/delete-with-key", s.handleDeleteAccountWithKey)
	mux.HandleFunc("GET /api/v1/friends", func(w http.ResponseWriter, r *http.Request) {
		socialHTTPFriends(s.social(), w, r)
	})
	mux.HandleFunc("DELETE /api/v1/friends/", func(w http.ResponseWriter, r *http.Request) {
		socialHTTPRemoveFriend(s.social(), w, r)
	})
	mux.HandleFunc("GET /api/v1/friends/requests", func(w http.ResponseWriter, r *http.Request) {
		socialHTTPRequests(s.social(), w, r)
	})
	mux.HandleFunc("POST /api/v1/friends/requests", func(w http.ResponseWriter, r *http.Request) {
		socialHTTPCreateRequest(s.social(), w, r)
	})
	mux.HandleFunc("POST /api/v1/friends/requests/", func(w http.ResponseWriter, r *http.Request) {
		socialHTTPRequestAction(s.social(), w, r)
	})
	mux.HandleFunc("PUT /api/v1/profile/stats", func(w http.ResponseWriter, r *http.Request) {
		socialHTTPPutStats(s.social(), w, r)
	})
	mux.HandleFunc("GET /api/v1/friends/stats", func(w http.ResponseWriter, r *http.Request) {
		socialHTTPFriendStats(s.social(), w, r)
	})
	return s.withCommonHeaders(mux)
}

func (s *baselineServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	operationalHTTPHealth(w, r)
}

func (s *baselineServer) handleReady(w http.ResponseWriter, r *http.Request) {
	operationalHTTPReady(s.operations(), w, r)
}

func (s *baselineServer) handleNodeInfo(w http.ResponseWriter, r *http.Request) {
	operationalHTTPNode(s.operations(), w, r)
}

func (s *baselineServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	operationalHTTPMetrics(s.operations(), w, r)
}

func (s *baselineServer) handleSyncDiagnostics(w http.ResponseWriter, r *http.Request) {
	operationalHTTPDiagnostics(s.operations(), w, r)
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
	syncHTTPHandle(s.synchronization(), w, r)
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
	return transport.NewMiddleware(&s.metrics, next)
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
