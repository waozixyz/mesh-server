// Package server connects the HTTP handlers, storage and background workers used
// by the command and the embedded node. Start at Server.Routes to find a handler.
package server

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"mesh/internal/authn"
	"mesh/internal/catalog"
	"mesh/internal/ledger"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/records"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

type Server struct {
	Cfg                 settings.Config
	Store               *Store
	Challenges          *authn.ChallengeStore
	Verifier            *authn.Verifier
	SyncHub             *records.SyncHub
	Limiter             *transport.RateLimiter
	Metrics             *transport.ServerMetrics
	Node                NodeIdentity
	BitcoinWalletMutex  sync.Mutex
	MoneroAddressLocks  sync.Map
	MoneroStuckNotified sync.Map
	voiceWorker         sync.Mutex
	Signer              SignPrivateKey
}

var meshSignatureContext = "mesh-sync-v1"
var legacySyncSignatureContext = "ksync-sync-v1"
var legacyInbeSignatureContext = "inbe-sync-v1"
var errSignedTxReplay error
var errAppScopeNotOwned error

func (server *Server) verify(publicKey []byte, message []byte, signature []byte) bool {
	return server.Verifier.Verify(publicKey, message, signature)
}

func (server *Server) publicStats(ctx context.Context, databasePath string) PublicStatsResult {
	var result PublicStatsResult
	result.Value, result.Error = server.Store.PublicStats(ctx, databasePath)
	if result.Error == nil {
		result.Value.SyncRequests = server.Metrics.SyncRequests.Load()
		result.Value.RateLimitedRequests = server.Metrics.RateLimitedRequests.Load()
	}
	return result
}

func serverNew(configuration settings.Config, store *Store, verifier *authn.Verifier, signer SignPrivateKey) *Server {
	var scope netutil.NetworkScope
	scope.LANOnly = configuration.NodeLANOnly
	scope.Networks = configuration.NodeLANNetworks
	networkError := netutil.Validate(scope, configuration.Addr)
	if networkError != nil {
		panic(networkError)
	}
	storedScopeError := catalog.AppNetworkStoredAllowed(scope, store.Database, context.Background())
	if storedScopeError != nil {
		panic(storedScopeError)
	}
	authSessionsError := authn.Initialize(store.Database,
		context.Background(), configuration.TokenTTL)
	if authSessionsError != nil {
		panic(authSessionsError)
	}
	twofaSchemaError := initializeTwoFactor(store.Database,
		context.Background())
	if twofaSchemaError != nil {
		panic(twofaSchemaError)
	}
	identity := nodeIdentityNew(configuration.NodeIdentityPrivateKey)
	if identity.Error != nil {
		panic(identity.Error)
	}
	server := new(Server)
	server.Cfg = configuration
	server.Store = store
	server.Challenges = authn.NewChallengeStore(configuration.ChallengeTTL)
	server.Verifier = verifier
	server.SyncHub = records.SyncHubNew()
	server.Limiter = transport.NewRateLimiter()
	server.Metrics = new(transport.ServerMetrics)
	server.Node = identity.Value
	server.Signer = signer
	return server
}

func (server *Server) access() AccountAccess {
	var result AccountAccess
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Challenges = server.Challenges
	result.Limiter = server.Limiter
	result.Counters = server.Metrics
	result.Verify = server.verify
	result.Sign = server.Signer
	return result
}

func (server *Server) operations() Operations {
	var result Operations
	result.Database = server.Store.Database
	result.Path = server.Store.Path
	result.Configuration = &server.Cfg
	result.Identity = &server.Node
	result.Notifications = server.SyncHub
	result.Counters = server.Metrics
	result.VerifierAvailable = server.Verifier != nil
	return result
}

func (server *Server) tokens() Tokens {
	var result Tokens
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	result.Verify = server.Verifier.Verify
	result.ReplayError = errSignedTxReplay
	result.IssuerUnavailable = ledger.ErrTokenIssuerReadOnly
	return result
}

func (server *Server) monero() Monero {
	var result Monero
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	result.AddressLocks = &server.MoneroAddressLocks
	result.StuckNotified = &server.MoneroStuckNotified
	result.Verify = server.Verifier.Verify
	result.ReplayError = errSignedTxReplay
	result.Unavailable = ledger.ErrPaymentUnavailable
	result.IssuerUnavailable = ledger.ErrTokenIssuerReadOnly
	result.MissingUser = ErrSyncUserNotFound
	return result
}

func (server *Server) accounts() Accounts {
	var result Accounts
	result.Notifications = server.SyncHub
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.MissingUser = ErrSyncUserNotFound
	return result
}

func (server *Server) social() Social {
	var result Social
	result.Accounts = server.accounts()
	result.Notifications = server.SyncHub
	return result
}

func (server *Server) appRegistry() Registry {
	var result Registry
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Verify = server.Verifier.Verify
	result.ReplayError = errSignedTxReplay
	result.MissingUser = ErrSyncUserNotFound
	result.ScopeNotOwned = errAppScopeNotOwned
	result.NodeID = server.Node.ID
	return result
}

func (server *Server) devices() Devices {
	var result Devices
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Verify = server.Verifier.Verify
	result.ReplayError = errSignedTxReplay
	result.Limiter = server.Limiter
	return result
}

func (server *Server) trust() Trust {
	var result Trust
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Identity = server.Node
	return result
}

func (server *Server) mesh() Mesh {
	var result Mesh
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Identity = &server.Node
	result.ConvertError = authn.AuthenticationErrorConvert
	return result
}

func (server *Server) bearerUser(writer http.ResponseWriter, request *http.Request) (string, bool) {
	result := authn.BearerUser(server.Store.Database, request, server.Cfg.TokenSecret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		authn.Respond(writer, server.Metrics, result.Authentication)
		return "", false
	}
	return result.Value, true
}

func (server *Server) synchronization() Synchronization {
	var result Synchronization
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Notifications = server.SyncHub
	result.Verify = server.verify
	result.ReplayError = errSignedTxReplay
	result.MissingUser = ErrSyncUserNotFound
	result.Limiter = server.Limiter
	return result
}

func (server *Server) authenticateSignature(ctx context.Context, userID string, publicKey string, signed string, signatureContext string, method string, path string, payload []byte) ([]byte, error) {
	result := authn.AccountSignatureAuthenticate(server.Store.Database,
		server.Challenges,
		server.access().Verify, ctx, userID, publicKey, signed, signatureContext, method, path, payload)
	return result.Value, authn.AuthenticationErrorConvert(result.Authentication)
}

func serverWithCommonHeaders(server *Server, next http.Handler) http.Handler {
	var scope netutil.NetworkScope
	scope.LANOnly = server.Cfg.NodeLANOnly
	scope.Networks = server.Cfg.NodeLANNetworks
	return netutil.Wrap(scope,
		transport.NewMiddleware(&server.Metrics, next))
}

func (server *Server) allowRequest(request *http.Request, key string, limit int, window time.Duration) bool {
	return transport.RequestRateAllow(server.Limiter, server.Metrics, key, limit, window)
}

func (server *Server) syncSocket() SyncSocket {
	var result SyncSocket
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	result.Hub = server.SyncHub
	return result
}

func (server *Server) nodeUsage(ctx context.Context) (protocol.NodeUsage, error) {
	result := operationalHTTPUsage(server.operations(), ctx)
	return result.Value, result.Error
}

func (server *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	server.registerNode(mux)
	server.registerSync(mux)
	server.registerAccounts(mux)
	server.registerAuthorization(mux)
	server.registerApps(mux)
	server.registerSocial(mux)
	server.registerChat(mux)
	server.registerTelegram(mux)
	server.registerTokens(mux)
	server.registerRewards(mux)
	return serverWithCommonHeaders(server, http.Handler(mux))
}

func init() {
	errSignedTxReplay = errors.New("signed transaction replay")
}

func init() {
	errAppScopeNotOwned = errors.New("app does not own collection scope")
}
