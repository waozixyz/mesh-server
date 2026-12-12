package main

import "net/http"

type Server struct {
	Cfg                 Config
	Store               *Store
	Challenges          *ChallengeStore
	Verifier            *Verifier
	SyncHub             *SyncHub
	Limiter             *RateLimiter
	Metrics             *ServerMetrics
	Node                NodeIdentity
	MoneroAddressLocks  ConcurrentMap
	MoneroStuckNotified ConcurrentMap
	Signer              SignPrivateKey
}

type Mux = http.ServeMux

type HTTPCallback func(ResponseWriter, *Request)

type ServerHandler func(*Server, ResponseWriter, *Request)

type ServerVerifier func(*Server, []byte, []byte, []byte) bool

type ServerStats func(*Server, Context, string) PublicStatsResult

type ServerResultOfStringError struct {
	Value0 string
	Value1 Error
}

type ResultOfStringBool struct {
	Value0 string
	Value1 bool
}

type ResultOfAU8Error struct {
	Value0 []byte
	Value1 Error
}

type ResultOfProtocolNodeUsageError struct {
	Value0 NodeUsage
	Value1 Error
}

func serverBindHandler(Callback ServerHandler, Server *Server) HTTPCallback {
	return func(argument0 ResponseWriter, argument1 *Request) {
		Callback(Server, argument0, argument1)
	}
}

func serverBindVerifier(Callback ServerVerifier, Server *Server) VerifySignature {
	return func(argument0 []byte, argument1 []byte, argument2 []byte) bool {
		return Callback(Server, argument0, argument1, argument2)
	}
}

func serverBindStats(Callback ServerStats, Server *Server) ReadPublicStats {
	return func(argument0 Context, argument1 string) PublicStatsResult {
		return Callback(Server, argument0, argument1)
	}
}

func serverRetainPath(Value string) string {
	return Value
}

func serverRetainIdentity(Value NodeIdentity) NodeIdentity {
	return Value
}

var meshSignatureContext = "mesh-sync-v1"
var legacySyncSignatureContext = "ksync-sync-v1"
var legacyInbeSignatureContext = "inbe-sync-v1"
var errSignedTxReplay Error
var errAppScopeNotOwned Error

func serverVerify(server *Server, publicKey []byte, message []byte, signature []byte) bool {
	return server.Verifier.Verify(publicKey, message, signature)
}

func serverPublicStats(server *Server, context Context, databasePath string) PublicStatsResult {
	results_1_ := storePublicStats(server.Store, context, databasePath)
	value := results_1_.Value0
	err := results_1_.Value1
	var result PublicStatsResult
	result.Value = value
	result.Error = err
	return result
}

func serverRoute(mux *Mux, pattern string, server *Server, handler ServerHandler) {
	mux.HandleFunc(pattern, serverBindHandler(handler, server))
}

func serverNew(configuration Config, store *Store, verifier *Verifier, signer SignPrivateKey) *Server {
	var scope NetworkScope
	scope.LANOnly = configuration.NodeLANOnly
	scope.Networks = configuration.NodeLANNetworks
	networkError := networkScopeValidate(scope, configuration.Addr)
	if networkError != nil {
		panic(networkError)
	}
	storedScopeError := appNetworkStoredAllowed(scope, store.Database, contextBackground())
	if storedScopeError != nil {
		panic(storedScopeError)
	}
	authSessionsError := authSessionsInitialize(store.Database,
		contextBackground(), configuration.TokenTTL)
	if authSessionsError != nil {
		panic(authSessionsError)
	}
	twofaSchemaError := initializeTwoFactor(store.Database,
		contextBackground())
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
	server.Challenges = challengeNew(configuration.ChallengeTTL)
	server.Verifier = verifier
	server.SyncHub = syncHubNew()
	server.Limiter = rateLimitNew()
	server.Metrics = new(ServerMetrics)
	server.Node = identity.Value
	server.Signer = signer
	return server
}

func serverAccess(server *Server) AccountAccess {
	var result AccountAccess
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Challenges = server.Challenges
	result.Limiter = server.Limiter
	result.Counters = server.Metrics
	result.Verify = serverBindVerifier(serverVerify, server)
	result.Sign = server.Signer
	return result
}

func (receiver *Server) access() AccountAccess {
	return serverAccess(receiver)
}

func serverOperations(server *Server) Operations {
	var result Operations
	result.Database = server.Store.Database
	result.Path = serverRetainPath(server.Store.Path)
	result.Configuration = &server.Cfg
	result.Identity = &server.Node
	result.Notifications = server.SyncHub
	result.Counters = server.Metrics
	result.VerifierAvailable = server.Verifier != nil
	return result
}

func (receiver *Server) operations() Operations {
	return serverOperations(receiver)
}

func serverTokens(server *Server) Tokens {
	var result Tokens
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	result.Verify = server.Verifier.Verify
	result.ReplayError = errSignedTxReplay
	result.IssuerUnavailable = errTokenIssuerReadOnly
	return result
}

func (receiver *Server) tokens() Tokens {
	return serverTokens(receiver)
}

func serverMonero(server *Server) Monero {
	var result Monero
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	result.AddressLocks = &server.MoneroAddressLocks
	result.StuckNotified = &server.MoneroStuckNotified
	result.Verify = server.Verifier.Verify
	result.ReplayError = errSignedTxReplay
	result.Unavailable = errPaymentUnavailable
	result.IssuerUnavailable = errTokenIssuerReadOnly
	result.MissingUser = ErrSyncUserNotFound
	return result
}

func (receiver *Server) monero() Monero {
	return serverMonero(receiver)
}

func serverAccounts(server *Server) Accounts {
	var result Accounts
	result.Notifications = server.SyncHub
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.MissingUser = ErrSyncUserNotFound
	return result
}

func (receiver *Server) accounts() Accounts {
	return serverAccounts(receiver)
}

func serverSocial(server *Server) Social {
	var result Social
	result.Accounts = serverAccounts(server)
	result.Notifications = server.SyncHub
	return result
}

func (receiver *Server) social() Social {
	return serverSocial(receiver)
}

func serverAppRegistry(server *Server) Registry {
	var result Registry
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Verify = server.Verifier.Verify
	result.ReplayError = errSignedTxReplay
	result.MissingUser = ErrSyncUserNotFound
	result.ScopeNotOwned = errAppScopeNotOwned
	result.NodeID = serverRetainPath(server.Node.ID)
	return result
}

func (receiver *Server) appRegistry() Registry {
	return serverAppRegistry(receiver)
}

func serverDevices(server *Server) Devices {
	var result Devices
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Verify = server.Verifier.Verify
	result.ReplayError = errSignedTxReplay
	result.Limiter = server.Limiter
	return result
}

func (receiver *Server) devices() Devices {
	return serverDevices(receiver)
}

func serverTrust(server *Server) Trust {
	var result Trust
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Identity = serverRetainIdentity(server.Node)
	return result
}

func (receiver *Server) trust() Trust {
	return serverTrust(receiver)
}

func serverMesh(server *Server) Mesh {
	var result Mesh
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Identity = &server.Node
	result.ConvertError = authenticationErrorConvert
	return result
}

func (receiver *Server) mesh() Mesh {
	return serverMesh(receiver)
}

func serverBearerUser(server *Server, writer ResponseWriter, request *Request) ResultOfStringBool {
	result := httpAuthBearerUser(server.Store.Database, request, server.Cfg.TokenSecret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		httpAuthRespond(writer, server.Metrics, result.Authentication)
		return ResultOfStringBool{Value0: "", Value1: false}
	}
	return ResultOfStringBool{Value0: result.Value, Value1: true}
}

func (receiver *Server) bearerUser(argument1 ResponseWriter, argument2 *Request) (string, bool) {
	result := serverBearerUser(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func serverSynchronization(server *Server) Synchronization {
	var result Synchronization
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Notifications = server.SyncHub
	result.Verify = serverBindVerifier(serverVerify, server)
	result.ReplayError = errSignedTxReplay
	result.MissingUser = ErrSyncUserNotFound
	result.Limiter = server.Limiter
	return result
}

func (receiver *Server) synchronization() Synchronization {
	return serverSynchronization(receiver)
}

func serverAuthenticateSignature(server *Server, context Context, userID string, publicKey string, signed string, signatureContext string, method string, path string, payload []byte) ResultOfAU8Error {
	result := accountSignatureAuthenticate(server.Store.Database,
		server.Challenges,
		serverAccess(server).
			Verify, context, userID, publicKey, signed, signatureContext, method, path, payload)
	var value_5 ResultOfAU8Error
	value_5.Value0 = result.Value
	value_5.Value1 = authenticationErrorConvert(result.Authentication)
	return value_5
}

func (receiver *Server) authenticateSignature(argument1 Context, argument2 string, argument3 string, argument4 string, argument5 string, argument6 string, argument7 string, argument8 []byte) ([]byte, Error) {
	result := serverAuthenticateSignature(receiver, argument1, argument2, argument3, argument4, argument5, argument6, argument7, argument8)
	return result.Value0, result.Value1
}

func serverWithCommonHeaders(server *Server, next Handler) Handler {
	var scope NetworkScope
	scope.LANOnly = server.Cfg.NodeLANOnly
	scope.Networks = server.Cfg.NodeLANNetworks
	return networkScopeWrap(scope,
		middlewareNew(&server.Metrics, next))
}

func serverAllowRequest(server *Server, request *Request, key string, limit int, window Duration) bool {
	return requestRateAllow(server.Limiter, server.Metrics, key, limit, window)
}

func (receiver *Server) allowRequest(argument1 *Request, argument2 string, argument3 int, argument4 Duration) bool {
	return serverAllowRequest(receiver, argument1, argument2, argument3, argument4)
}

func serverSyncSocket(server *Server) SyncSocket {
	var result SyncSocket
	result.Database = server.Store.Database
	result.Configuration = &server.Cfg
	result.Counters = server.Metrics
	result.Limiter = server.Limiter
	result.Hub = server.SyncHub
	return result
}

func (receiver *Server) syncSocket() SyncSocket {
	return serverSyncSocket(receiver)
}

func serverNodeUsage(server *Server, context Context) ResultOfProtocolNodeUsageError {
	result := operationalHttpUsage(serverOperations(server), context)
	return ResultOfProtocolNodeUsageError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Server) nodeUsage(argument1 Context) (NodeUsage, Error) {
	result := serverNodeUsage(receiver, argument1)
	return result.Value0, result.Value1
}

func serverRoutes(server *Server) Handler {
	mux := http.NewServeMux()
	serverRegisterNode(mux, server)
	serverRegisterSync(mux, server)
	serverRegisterAccounts(mux, server)
	serverRegisterAuthorization(mux, server)
	serverRegisterApps(mux, server)
	serverRegisterSocial(mux, server)
	serverRegisterChat(mux, server)
	serverRegisterTelegram(mux, server)
	serverRegisterTokens(mux, server)
	serverRegisterRewards(mux, server)
	return serverWithCommonHeaders(server, Handler(mux))
}

func (receiver *Server) Routes() Handler {
	return serverRoutes(receiver)
}

func init() {
	errSignedTxReplay = errorsNew("signed transaction replay")
}

func init() {
	errAppScopeNotOwned = errorsNew("app does not own collection scope")
}
