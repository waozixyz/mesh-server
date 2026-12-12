package main

type Store struct {
	Database *Database
	Path     string
}

type StoreResult struct {
	Value *Store
	Error Error
}

type ResultOfSyncResultError struct {
	Value0 SyncResult
	Value1 Error
}

type ResultOfSyncResultAStringError struct {
	Value0 SyncResult
	Value1 []string
	Value2 Error
}

type StoreResultOfStringError struct {
	Value0 string
	Value1 Error
}

type ResultOfIntError struct {
	Value0 int
	Value1 Error
}

type ResultOfStringBoolError struct {
	Value0 string
	Value1 bool
	Value2 Error
}

type ResultOfFriendRequestError struct {
	Value0 FriendRequest
	Value1 Error
}

type ResultOfFriendRequestBoolError struct {
	Value0 FriendRequest
	Value1 bool
	Value2 Error
}

type ResultOfAFriendRequestAFriendRequestError struct {
	Value0 []FriendRequest
	Value1 []FriendRequest
	Value2 Error
}

type ResultOfAFriendError struct {
	Value0 []Friend
	Value1 Error
}

type ResultOfASocialSnapshotError struct {
	Value0 []SocialSnapshot
	Value1 Error
}

type ResultOfAFriendStatRowError struct {
	Value0 []FriendStatRow
	Value1 Error
}

type ResultOfInt64Error struct {
	Value0 int64
	Value1 Error
}

type ResultOfAEncryptedPayloadBoolError struct {
	Value0 []EncryptedPayload
	Value1 bool
	Value2 Error
}

type ResultOfAEncryptedPayloadError struct {
	Value0 []EncryptedPayload
	Value1 Error
}

type ResultOfPayloadsEncryptedPayloadPruneResultError struct {
	Value0 EncryptedPayloadPruneResult
	Value1 Error
}

type ResultOfASyncAuditEntryError struct {
	Value0 []SyncAuditEntry
	Value1 Error
}

type ResultOfBoolInt64Error struct {
	Value0 bool
	Value1 int64
	Value2 Error
}

type ResultOfPublicStatsError struct {
	Value0 PublicStats
	Value1 Error
}

type ResultOfSyncChangesInt64Error struct {
	Value0 SyncChanges
	Value1 int64
	Value2 Error
}

type ResultOfASyncOpError struct {
	Value0 []SyncOp
	Value1 Error
}

type ResultOfPCleanDataError struct {
	Value0 *CleanData
	Value1 Error
}

type ResultOfASyncLogError struct {
	Value0 []SyncLog
	Value1 Error
}

type ResultOfAStringError struct {
	Value0 []string
	Value1 Error
}

type ResultOfNodeUsageError struct {
	Value0 NodeUsage
	Value1 Error
}

type ResultOfNodeStorageUsageError struct {
	Value0 NodeStorageUsage
	Value1 Error
}

type ResultOfSyncDiagnosticReportError struct {
	Value0 SyncDiagnosticReport
	Value1 Error
}

var ErrSyncUserNotFound Error

func storeOpen(path string) StoreResult {
	openedStore := storeOpenOpen(path)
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

func storeClose(store *Store) Error {
	return storeOpenClose(store.Database)
}

func (receiver *Store) Close() Error {
	return storeClose(receiver)
}

func storeApplySync(store *Store, context Context, req SyncRequest, publicKey []byte) ResultOfSyncResultError {
	results_1_ := storeApplySyncDetailed(store, context, req, publicKey)
	result := results_1_.Value0
	err := results_1_.Value2
	return ResultOfSyncResultError{Value0: result, Value1: err}
}

func (receiver *Store) ApplySync(argument1 Context, argument2 SyncRequest, argument3 []byte) (SyncResult, Error) {
	result := storeApplySync(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeApplySyncDetailed(store *Store, context Context, req SyncRequest, publicKey []byte) ResultOfSyncResultAStringError {
	result := syncApplicationApply(store.Database, context, req, publicKey, ErrSyncUserNotFound)
	return ResultOfSyncResultAStringError{Value0: result.Value, Value1: result.Accepted, Value2: result.Error}
}

func (receiver *Store) ApplySyncDetailed(argument1 Context, argument2 SyncRequest, argument3 []byte) (SyncResult, []string, Error) {
	result := storeApplySyncDetailed(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1, result.Value2
}

func storeRegisterUser(store *Store, context Context, userID string, publicKey []byte) Error {
	return accountStateRegister(store.Database, context, userID, publicKey)
}

func (receiver *Store) RegisterUser(argument1 Context, argument2 string, argument3 []byte) Error {
	return storeRegisterUser(receiver, argument1, argument2, argument3)
}

func storeAccountAlias(store *Store, context Context, userID string) StoreResultOfStringError {
	result := accountProfileAlias(store.Database, context, userID)
	return StoreResultOfStringError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) AccountAlias(argument1 Context, argument2 string) (string, Error) {
	result := storeAccountAlias(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeSetAccountAlias(store *Store, context Context, userID string, alias string) Error {
	return accountProfileSetAlias(store.Database, context, userID, alias, ErrSyncUserNotFound)
}

func (receiver *Store) SetAccountAlias(argument1 Context, argument2 string, argument3 string) Error {
	return storeSetAccountAlias(receiver, argument1, argument2, argument3)
}

func storeAccountProfileIcon(store *Store, context Context, userID string) ResultOfIntError {
	result := accountProfileIcon(store.Database, context, userID)
	return ResultOfIntError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) AccountProfileIcon(argument1 Context, argument2 string) (int, Error) {
	result := storeAccountProfileIcon(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeSetAccountProfileIcon(store *Store, context Context, userID string, profileIcon int) Error {
	return accountProfileSetIcon(store.Database, context, userID, profileIcon, ErrSyncUserNotFound)
}

func (receiver *Store) SetAccountProfileIcon(argument1 Context, argument2 string, argument3 int) Error {
	return storeSetAccountProfileIcon(receiver, argument1, argument2, argument3)
}

func storeResolveAccountRef(store *Store, context Context, ref string) ResultOfStringBoolError {
	result := accountLookupResolve(store.Database, context, ref)
	return ResultOfStringBoolError{Value0: result.Value, Value1: result.Found, Value2: result.Error}
}

func (receiver *Store) ResolveAccountRef(argument1 Context, argument2 string) (string, bool, Error) {
	result := storeResolveAccountRef(receiver, argument1, argument2)
	return result.Value0, result.Value1, result.Value2
}

func storeCreateFriendRequest(store *Store, context Context, id string, requester string, target string) ResultOfFriendRequestError {
	result := friendStoreCreateRequest(store.Database, context, id, requester, target)
	return ResultOfFriendRequestError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) CreateFriendRequest(argument1 Context, argument2 string, argument3 string, argument4 string) (FriendRequest, Error) {
	result := storeCreateFriendRequest(receiver, argument1, argument2, argument3, argument4)
	return result.Value0, result.Value1
}

func storeFriendRequest(store *Store, context Context, id string) ResultOfFriendRequestBoolError {
	result := friendStoreRequest(store.Database, context, id)
	return ResultOfFriendRequestBoolError{Value0: result.Value, Value1: result.Found, Value2: result.Error}
}

func (receiver *Store) FriendRequest(argument1 Context, argument2 string) (FriendRequest, bool, Error) {
	result := storeFriendRequest(receiver, argument1, argument2)
	return result.Value0, result.Value1, result.Value2
}

func storeListFriendRequests(store *Store, context Context, userID string) ResultOfAFriendRequestAFriendRequestError {
	result := friendStoreRequests(store.Database, context, userID)
	return ResultOfAFriendRequestAFriendRequestError{Value0: result.Incoming, Value1: result.Outgoing, Value2: result.Error}
}

func (receiver *Store) ListFriendRequests(argument1 Context, argument2 string) ([]FriendRequest, []FriendRequest, Error) {
	result := storeListFriendRequests(receiver, argument1, argument2)
	return result.Value0, result.Value1, result.Value2
}

func storeAcceptFriendRequest(store *Store, context Context, userID string, id string) ResultOfFriendRequestError {
	result := friendStoreAccept(store.Database, context, userID, id, ErrSyncUserNotFound)
	return ResultOfFriendRequestError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) AcceptFriendRequest(argument1 Context, argument2 string, argument3 string) (FriendRequest, Error) {
	result := storeAcceptFriendRequest(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeDeclineFriendRequest(store *Store, context Context, userID string, id string) ResultOfFriendRequestError {
	result := friendStoreDecline(store.Database, context, userID, id, ErrSyncUserNotFound)
	return ResultOfFriendRequestError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) DeclineFriendRequest(argument1 Context, argument2 string, argument3 string) (FriendRequest, Error) {
	result := storeDeclineFriendRequest(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeListFriends(store *Store, context Context, userID string) ResultOfAFriendError {
	result := friendStoreFriends(store.Database, context, userID)
	return ResultOfAFriendError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) ListFriends(argument1 Context, argument2 string) ([]Friend, Error) {
	result := storeListFriends(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeAuthoritativeSocial(store *Store, context Context, userID string) ResultOfASocialSnapshotError {
	result := friendStoreAuthoritative(store.Database, context, userID)
	return ResultOfASocialSnapshotError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) AuthoritativeSocial(argument1 Context, argument2 string) ([]SocialSnapshot, Error) {
	result := storeAuthoritativeSocial(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeRemoveFriend(store *Store, context Context, userID string, friendID string) Error {
	return friendStoreRemove(store.Database, context, userID, friendID)
}

func (receiver *Store) RemoveFriend(argument1 Context, argument2 string, argument3 string) Error {
	return storeRemoveFriend(receiver, argument1, argument2, argument3)
}

func storeUpsertProfileStats(store *Store, context Context, userID string, app string, metrics []ProfileMetric) ResultOfIntError {
	result := friendStoreUpsertStats(store.Database, context, userID, app, metrics)
	return ResultOfIntError{Value0: result.Applied, Value1: result.Error}
}

func (receiver *Store) UpsertProfileStats(argument1 Context, argument2 string, argument3 string, argument4 []ProfileMetric) (int, Error) {
	result := storeUpsertProfileStats(receiver, argument1, argument2, argument3, argument4)
	return result.Value0, result.Value1
}

func storeFriendStats(store *Store, context Context, userID string, app string, practice string, metric string) ResultOfAFriendStatRowError {
	result := leaderboardFriends(store.Database, context, userID, app, practice, metric)
	return ResultOfAFriendStatRowError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) FriendStats(argument1 Context, argument2 string, argument3 string, argument4 string, argument5 string) ([]FriendStatRow, Error) {
	result := storeFriendStats(receiver, argument1, argument2, argument3, argument4, argument5)
	return result.Value0, result.Value1
}

func storeRecordClientLogin(store *Store, context Context, userID string, clientID string) Error {
	return syncClientsRecordLogin(store.Database, context, userID, clientID)
}

func (receiver *Store) RecordClientLogin(argument1 Context, argument2 string, argument3 string) Error {
	return storeRecordClientLogin(receiver, argument1, argument2, argument3)
}

func storeRecordClientSync(store *Store, context Context, userID string, clientID string, sinceVersion int64, serverVersion int64, protocolVersion int, clientClock int64) Error {
	return syncClientsRecordSync(store.Database, context, userID, clientID, sinceVersion, serverVersion, protocolVersion, clientClock)
}

func (receiver *Store) RecordClientSync(argument1 Context, argument2 string, argument3 string, argument4 int64, argument5 int64, argument6 int, argument7 int64) Error {
	return storeRecordClientSync(receiver, argument1, argument2, argument3, argument4, argument5, argument6, argument7)
}

func storeStoreEncryptedPayload(store *Store, context Context, userID string, clientID string, payload []byte) ResultOfInt64Error {
	result := encryptedPayloadsStore(store.Database, context, userID, clientID, payload, ErrSyncUserNotFound)
	return ResultOfInt64Error{Value0: result.Version, Value1: result.Error}
}

func (receiver *Store) StoreEncryptedPayload(argument1 Context, argument2 string, argument3 string, argument4 []byte) (int64, Error) {
	result := storeStoreEncryptedPayload(receiver, argument1, argument2, argument3, argument4)
	return result.Value0, result.Value1
}

func storeEncryptedPayloadsSince(store *Store, context Context, userID string, sinceVersion int64, limit int) ResultOfAEncryptedPayloadBoolError {
	result := encryptedPayloadsSince(store.Database, context, userID, sinceVersion, limit)
	return ResultOfAEncryptedPayloadBoolError{Value0: result.Value, Value1: result.Truncated, Value2: result.Error}
}

func (receiver *Store) EncryptedPayloadsSince(argument1 Context, argument2 string, argument3 int64, argument4 int) ([]EncryptedPayload, bool, Error) {
	result := storeEncryptedPayloadsSince(receiver, argument1, argument2, argument3, argument4)
	return result.Value0, result.Value1, result.Value2
}

func storeRecentEncryptedPayloads(store *Store, context Context, userID string, limit int) ResultOfAEncryptedPayloadError {
	result := encryptedPayloadsRecent(store.Database, context, userID, limit)
	return ResultOfAEncryptedPayloadError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) RecentEncryptedPayloads(argument1 Context, argument2 string, argument3 int) ([]EncryptedPayload, Error) {
	result := storeRecentEncryptedPayloads(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeEncryptedPayloadBytes(store *Store, context Context, userID string) ResultOfInt64Error {
	result := encryptedPayloadsBytes(store.Database, context, userID)
	return ResultOfInt64Error{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) EncryptedPayloadBytes(argument1 Context, argument2 string) (int64, Error) {
	result := storeEncryptedPayloadBytes(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storePruneEncryptedPayloads(store *Store, context Context, userID string, maxAge Duration, maxBytes int64) ResultOfPayloadsEncryptedPayloadPruneResultError {
	result := encryptedPayloadsPrune(store.Database, context, userID, maxAge, maxBytes)
	return ResultOfPayloadsEncryptedPayloadPruneResultError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) PruneEncryptedPayloads(argument1 Context, argument2 string, argument3 Duration, argument4 int64) (EncryptedPayloadPruneResult, Error) {
	result := storePruneEncryptedPayloads(receiver, argument1, argument2, argument3, argument4)
	return result.Value0, result.Value1
}

func storeRecordSyncAudit(store *Store, context Context, entry SyncAuditEntry) Error {
	return syncAuditRecord(store.Database, context, entry)
}

func (receiver *Store) RecordSyncAudit(argument1 Context, argument2 SyncAuditEntry) Error {
	return storeRecordSyncAudit(receiver, argument1, argument2)
}

func storeRecentSyncAudit(store *Store, context Context, userID string, limit int) ResultOfASyncAuditEntryError {
	result := syncAuditRecent(store.Database, context, userID, limit)
	return ResultOfASyncAuditEntryError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) RecentSyncAudit(argument1 Context, argument2 string, argument3 int) ([]SyncAuditEntry, Error) {
	result := storeRecentSyncAudit(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeSyncOpsCompacted(store *Store, context Context, userID string, clientClock int64) ResultOfBoolInt64Error {
	result := syncClientsCompacted(store.Database, context, userID, clientClock)
	return ResultOfBoolInt64Error{Value0: result.Compacted, Value1: result.Through, Value2: result.Error}
}

func (receiver *Store) SyncOpsCompacted(argument1 Context, argument2 string, argument3 int64) (bool, int64, Error) {
	result := storeSyncOpsCompacted(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1, result.Value2
}

func storeCompactSyncOps(store *Store, context Context, userID string) Error {
	return syncClientsCompact(store.Database, context, userID)
}

func (receiver *Store) CompactSyncOps(argument1 Context, argument2 string) Error {
	return storeCompactSyncOps(receiver, argument1, argument2)
}

func storeDeleteAccount(store *Store, context Context, userID string) Error {
	return accountStateDelete(store.Database, context, userID)
}

func (receiver *Store) DeleteAccount(argument1 Context, argument2 string) Error {
	return storeDeleteAccount(receiver, argument1, argument2)
}

func storePublicStats(store *Store, context Context, dbPath string) ResultOfPublicStatsError {
	result := storeStatsPublic(store.Database, context, dbPath)
	return ResultOfPublicStatsError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) PublicStats(argument1 Context, argument2 string) (PublicStats, Error) {
	result := storePublicStats(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeChangesSince(store *Store, context Context, userID string, sinceVersion int64) ResultOfSyncChangesInt64Error {
	result := syncViewsChanges(store.Database, context, userID, sinceVersion)
	return ResultOfSyncChangesInt64Error{Value0: result.Value, Value1: result.Version, Value2: result.Error}
}

func (receiver *Store) ChangesSince(argument1 Context, argument2 string, argument3 int64) (SyncChanges, int64, Error) {
	result := storeChangesSince(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1, result.Value2
}

func storeOpsSince(store *Store, context Context, userID string, sinceVersion int64) ResultOfASyncOpError {
	result := syncViewsOperationsSince(store.Database, context, userID, sinceVersion)
	return ResultOfASyncOpError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) OpsSince(argument1 Context, argument2 string, argument3 int64) ([]SyncOp, Error) {
	result := storeOpsSince(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeCleanData(store *Store, context Context, userID string) ResultOfPCleanDataError {
	result := syncViewsClean(store.Database, context, userID)
	return ResultOfPCleanDataError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) CleanData(argument1 Context, argument2 string) (*CleanData, Error) {
	result := storeCleanData(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeSyncLogs(store *Store, context Context, userID string, sinceVersion int64) ResultOfASyncLogError {
	result := syncAuditLogs(store.Database, context, userID, sinceVersion)
	return ResultOfASyncLogError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) SyncLogs(argument1 Context, argument2 string, argument3 int64) ([]SyncLog, Error) {
	result := storeSyncLogs(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeDeleteLogs(store *Store, context Context, userID string, sinceVersion int64) ResultOfASyncLogError {
	result := syncAuditDeletes(store.Database, context, userID, sinceVersion)
	return ResultOfASyncLogError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) DeleteLogs(argument1 Context, argument2 string, argument3 int64) ([]SyncLog, Error) {
	result := storeDeleteLogs(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeLegacyClients(store *Store, context Context, userID string, minProtocol int) ResultOfAStringError {
	result := syncClientsLegacy(store.Database, context, userID, minProtocol)
	return ResultOfAStringError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) LegacyClients(argument1 Context, argument2 string, argument3 int) ([]string, Error) {
	result := storeLegacyClients(receiver, argument1, argument2, argument3)
	return result.Value0, result.Value1
}

func storeLegacyWritePolicy(store *Store, context Context, userID string) ResultOfBoolInt64Error {
	result := syncClientsLegacyWritePolicy(store.Database, context, userID)
	return ResultOfBoolInt64Error{Value0: result.Required, Value1: result.Epoch, Value2: result.Error}
}

func (receiver *Store) LegacyWritePolicy(argument1 Context, argument2 string) (bool, int64, Error) {
	result := storeLegacyWritePolicy(receiver, argument1, argument2)
	return result.Value0, result.Value1, result.Value2
}

func storeCleanupOrphanHabitDays(store *Store, context Context, userID string) Error {
	return habitMigrationCleanup(store.Database, context, userID)
}

func (receiver *Store) CleanupOrphanHabitDays(argument1 Context, argument2 string) Error {
	return storeCleanupOrphanHabitDays(receiver, argument1, argument2)
}

func storeAutoMigrateAccountForProtocol(store *Store, context Context, userID string, protocol int) Error {
	return habitMigrationForProtocol(store.Database, context, userID, protocol)
}

func (receiver *Store) AutoMigrateAccountForProtocol(argument1 Context, argument2 string, argument3 int) Error {
	return storeAutoMigrateAccountForProtocol(receiver, argument1, argument2, argument3)
}

func storeAutoMigrateAllAccounts(store *Store, context Context) Error {
	return habitMigrationAllAccounts(store.Database, context)
}

func (receiver *Store) AutoMigrateAllAccounts(argument1 Context) Error {
	return storeAutoMigrateAllAccounts(receiver, argument1)
}

func storeStateHash(store *Store, context Context, userID string) StoreResultOfStringError {
	result := stateHashState(store.Database, context, userID)
	return StoreResultOfStringError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) StateHash(argument1 Context, argument2 string) (string, Error) {
	result := storeStateHash(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeSetSocialCacheJSON(store *Store, context Context, userID string, kind string, payload []byte) ResultOfIntError {
	result := socialCacheSet(store.Database, context, userID, kind, payload)
	return ResultOfIntError{Value0: result.Applied, Value1: result.Error}
}

func (receiver *Store) SetSocialCacheJSON(argument1 Context, argument2 string, argument3 string, argument4 []byte) (int, Error) {
	result := storeSetSocialCacheJSON(receiver, argument1, argument2, argument3, argument4)
	return result.Value0, result.Value1
}

func storeCurrentVersion(store *Store, context Context, userID string) ResultOfInt64Error {
	result := accountStateCurrentVersion(store.Database, context, userID)
	return ResultOfInt64Error{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) currentUserVersion(argument1 Context, argument2 string) (int64, Error) {
	result := storeCurrentVersion(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeHealth(store *Store, context Context) Error {
	return storeDiagnosticsHealth(store.Database, context)
}

func (receiver *Store) Health(argument1 Context) Error {
	return storeHealth(receiver, argument1)
}

func storeNodeUsage(store *Store, context Context, now Time) ResultOfNodeUsageError {
	result := storeStatsUsage(store.Database, context, now)
	return ResultOfNodeUsageError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) NodeUsage(argument1 Context, argument2 Time) (NodeUsage, Error) {
	result := storeNodeUsage(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func storeNodeStorageUsage(store *Store, context Context) ResultOfNodeStorageUsageError {
	result := storeStatsStorage(store.Database, context, store.Path)
	return ResultOfNodeStorageUsageError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) NodeStorageUsage(argument1 Context) (NodeStorageUsage, Error) {
	result := storeNodeStorageUsage(receiver, argument1)
	return result.Value0, result.Value1
}

func storeSyncDiagnosticReport(store *Store, context Context, userID string) ResultOfSyncDiagnosticReportError {
	result := storeDiagnosticsReport(store.Database, context, userID)
	return ResultOfSyncDiagnosticReportError{Value0: result.Value, Value1: result.Error}
}

func (receiver *Store) SyncDiagnosticReport(argument1 Context, argument2 string) (SyncDiagnosticReport, Error) {
	result := storeSyncDiagnosticReport(receiver, argument1, argument2)
	return result.Value0, result.Value1
}

func init() {
	ErrSyncUserNotFound = errorsNew("sync user not found")
}
