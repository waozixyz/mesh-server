package server

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"mesh/internal/authn"
	api "mesh/internal/protocol"
	"mesh/internal/records"
)

type Store struct {
	Database *sql.DB
	Path     string
}

type StoreResult struct {
	Value *Store
	Error error
}

var ErrSyncUserNotFound error

func storeOpen(path string) StoreResult {
	openedStore := openDatabase(path)
	var result StoreResult
	if openedStore.Error != nil {
		result.Error = openedStore.Error
		return result
	}
	result.Value = new(Store)
	result.Value.Database = openedStore.Value
	result.Value.Path = path
	return result
}

func (store *Store) Close() error {
	return closeDatabase(store.Database)
}

func (store *Store) ApplySync(ctx context.Context, req SyncRequest, publicKey []byte) (api.SyncResult, error) {
	result, _, err := store.ApplySyncDetailed(ctx, req, publicKey)
	return result, err
}

func (store *Store) ApplySyncDetailed(ctx context.Context, req SyncRequest, publicKey []byte) (api.SyncResult, []string, error) {
	result := syncApplicationApply(store.Database, ctx, req, publicKey, ErrSyncUserNotFound)
	return result.Value, result.Accepted, result.Error
}

func (store *Store) RegisterUser(ctx context.Context, userID string, publicKey []byte) error {
	return authn.AccountStateRegister(store.Database, ctx, userID, publicKey)
}

func (store *Store) AccountAlias(ctx context.Context, userID string) (string, error) {
	result := accountProfileAlias(store.Database, ctx, userID)
	return result.Value, result.Error
}

func (store *Store) SetAccountAlias(ctx context.Context, userID string, alias string) error {
	return accountProfileSetAlias(store.Database, ctx, userID, alias, ErrSyncUserNotFound)
}

func (store *Store) AccountProfileIcon(ctx context.Context, userID string) (int, error) {
	result := accountProfileIcon(store.Database, ctx, userID)
	return result.Value, result.Error
}

func (store *Store) SetAccountProfileIcon(ctx context.Context, userID string, profileIcon int) error {
	return accountProfileSetIcon(store.Database, ctx, userID, profileIcon, ErrSyncUserNotFound)
}

func (store *Store) ResolveAccountRef(ctx context.Context, ref string) (string, bool, error) {
	result := accountLookupResolve(store.Database, ctx, ref)
	return result.Value, result.Found, result.Error
}

func (store *Store) CreateFriendRequest(ctx context.Context, id string, requester string, target string) (api.FriendRequest, error) {
	result := friendStoreCreateRequest(store.Database, ctx, id, requester, target)
	return result.Value, result.Error
}

func (store *Store) FriendRequest(ctx context.Context, id string) (api.FriendRequest, bool, error) {
	result := friendStoreRequest(store.Database, ctx, id)
	return result.Value, result.Found, result.Error
}

func (store *Store) ListFriendRequests(ctx context.Context, userID string) ([]api.FriendRequest, []api.FriendRequest, error) {
	result := friendStoreRequests(store.Database, ctx, userID)
	return result.Incoming, result.Outgoing, result.Error
}

func (store *Store) AcceptFriendRequest(ctx context.Context, userID string, id string) (api.FriendRequest, error) {
	result := friendStoreAccept(store.Database, ctx, userID, id, ErrSyncUserNotFound)
	return result.Value, result.Error
}

func (store *Store) DeclineFriendRequest(ctx context.Context, userID string, id string) (api.FriendRequest, error) {
	result := friendStoreDecline(store.Database, ctx, userID, id, ErrSyncUserNotFound)
	return result.Value, result.Error
}

func (store *Store) ListFriends(ctx context.Context, userID string) ([]api.Friend, error) {
	result := friendStoreFriends(store.Database, ctx, userID)
	return result.Value, result.Error
}

func (store *Store) AuthoritativeSocial(ctx context.Context, userID string) ([]SocialSnapshot, error) {
	result := friendStoreAuthoritative(store.Database, ctx, userID)
	return result.Value, result.Error
}

func (store *Store) RemoveFriend(ctx context.Context, userID string, friendID string) error {
	return friendStoreRemove(store.Database, ctx, userID, friendID)
}

func (store *Store) UpsertProfileStats(ctx context.Context, userID string, app string, metrics []api.ProfileMetric) (int, error) {
	result := friendStoreUpsertStats(store.Database, ctx, userID, app, metrics)
	return result.Applied, result.Error
}

func (store *Store) FriendStats(ctx context.Context, userID string, app string, practice string, metric string) ([]api.FriendStatRow, error) {
	result := leaderboardFriends(store.Database, ctx, userID, app, practice, metric)
	return result.Value, result.Error
}

func (store *Store) RecordClientLogin(ctx context.Context, userID string, clientID string) error {
	return syncClientsRecordLogin(store.Database, ctx, userID, clientID)
}

func (store *Store) RecordClientSync(ctx context.Context, userID string, clientID string, sinceVersion int64, serverVersion int64, protocolVersion int, clientClock int64) error {
	return syncClientsRecordSync(store.Database, ctx, userID, clientID, sinceVersion, serverVersion, protocolVersion, clientClock)
}

func (store *Store) StoreEncryptedPayload(ctx context.Context, userID string, clientID string, payload []byte) (int64, error) {
	result := encryptedPayloadsStore(store.Database, ctx, userID, clientID, payload, ErrSyncUserNotFound)
	return result.Version, result.Error
}

func (store *Store) EncryptedPayloadsSince(ctx context.Context, userID string, sinceVersion int64, limit int) ([]EncryptedPayload, bool, error) {
	result := encryptedPayloadsSince(store.Database, ctx, userID, sinceVersion, limit)
	return result.Value, result.Truncated, result.Error
}

func (store *Store) RecentEncryptedPayloads(ctx context.Context, userID string, limit int) ([]EncryptedPayload, error) {
	result := encryptedPayloadsRecent(store.Database, ctx, userID, limit)
	return result.Value, result.Error
}

func (store *Store) EncryptedPayloadBytes(ctx context.Context, userID string) (int64, error) {
	result := encryptedPayloadsBytes(store.Database, ctx, userID)
	return result.Value, result.Error
}

func (store *Store) PruneEncryptedPayloads(ctx context.Context, userID string, maxAge time.Duration, maxBytes int64) (EncryptedPayloadPruneResult, error) {
	result := encryptedPayloadsPrune(store.Database, ctx, userID, maxAge, maxBytes)
	return result.Value, result.Error
}

func (store *Store) RecordSyncAudit(ctx context.Context, entry api.SyncAuditEntry) error {
	return syncAuditRecord(store.Database, ctx, entry)
}

func (store *Store) RecentSyncAudit(ctx context.Context, userID string, limit int) ([]api.SyncAuditEntry, error) {
	result := syncAuditRecent(store.Database, ctx, userID, limit)
	return result.Value, result.Error
}

func (store *Store) SyncOpsCompacted(ctx context.Context, userID string, clientClock int64) (bool, int64, error) {
	result := syncClientsCompacted(store.Database, ctx, userID, clientClock)
	return result.Compacted, result.Through, result.Error
}

func (store *Store) CompactSyncOps(ctx context.Context, userID string) error {
	return syncClientsCompact(store.Database, ctx, userID)
}

func (store *Store) DeleteAccount(ctx context.Context, userID string) error {
	return authn.AccountStateDelete(store.Database, ctx, userID)
}

func (store *Store) PublicStats(ctx context.Context, dbPath string) (PublicStats, error) {
	result := storeStatsPublic(store.Database, ctx, dbPath)
	return result.Value, result.Error
}

func (store *Store) ChangesSince(ctx context.Context, userID string, sinceVersion int64) (SyncChanges, int64, error) {
	result := syncViewsChanges(store.Database, ctx, userID, sinceVersion)
	return result.Value, result.Version, result.Error
}

func (store *Store) OpsSince(ctx context.Context, userID string, sinceVersion int64) ([]SyncOp, error) {
	result := syncViewsOperationsSince(store.Database, ctx, userID, sinceVersion)
	return result.Value, result.Error
}

func (store *Store) CleanData(ctx context.Context, userID string) (*CleanData, error) {
	result := syncViewsClean(store.Database, ctx, userID)
	return result.Value, result.Error
}

func (store *Store) SyncLogs(ctx context.Context, userID string, sinceVersion int64) ([]SyncLog, error) {
	result := syncAuditLogs(store.Database, ctx, userID, sinceVersion)
	return result.Value, result.Error
}

func (store *Store) DeleteLogs(ctx context.Context, userID string, sinceVersion int64) ([]SyncLog, error) {
	result := syncAuditDeletes(store.Database, ctx, userID, sinceVersion)
	return result.Value, result.Error
}

func (store *Store) LegacyClients(ctx context.Context, userID string, minProtocol int) ([]string, error) {
	result := syncClientsLegacy(store.Database, ctx, userID, minProtocol)
	return result.Value, result.Error
}

func (store *Store) LegacyWritePolicy(ctx context.Context, userID string) (bool, int64, error) {
	result := syncClientsLegacyWritePolicy(store.Database, ctx, userID)
	return result.Required, result.Epoch, result.Error
}

func (store *Store) CleanupOrphanHabitDays(ctx context.Context, userID string) error {
	return habitMigrationCleanup(store.Database, ctx, userID)
}

func (store *Store) AutoMigrateAccountForProtocol(ctx context.Context, userID string, protocol int) error {
	return habitMigrationForProtocol(store.Database, ctx, userID, protocol)
}

func (store *Store) AutoMigrateAllAccounts(ctx context.Context) error {
	return habitMigrationAllAccounts(store.Database, ctx)
}

func (store *Store) StateHash(ctx context.Context, userID string) (string, error) {
	result := records.StateHashState(store.Database, ctx, userID)
	return result.Value, result.Error
}

func (store *Store) SetSocialCacheJSON(ctx context.Context, userID string, kind string, payload []byte) (int, error) {
	result := socialCacheSet(store.Database, ctx, userID, kind, payload)
	return result.Applied, result.Error
}

func (store *Store) currentUserVersion(ctx context.Context, userID string) (int64, error) {
	result := authn.AccountStateCurrentVersion(store.Database, ctx, userID)
	return result.Value, result.Error
}

func (store *Store) Health(ctx context.Context) error {
	return storeDiagnosticsHealth(store.Database, ctx)
}

func (store *Store) NodeUsage(ctx context.Context, now time.Time) (api.NodeUsage, error) {
	result := storeStatsUsage(store.Database, ctx, now)
	return result.Value, result.Error
}

func (store *Store) NodeStorageUsage(ctx context.Context) (api.NodeStorageUsage, error) {
	result := storeStatsStorage(store.Database, ctx, store.Path)
	return result.Value, result.Error
}

func (store *Store) SyncDiagnosticReport(ctx context.Context, userID string) (SyncDiagnosticReport, error) {
	result := storeDiagnosticsReport(store.Database, ctx, userID)
	return result.Value, result.Error
}

func init() {
	ErrSyncUserNotFound = errors.New("sync user not found")
}
