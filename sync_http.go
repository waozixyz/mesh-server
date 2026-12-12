package main

import (
	"log/slog"
	"strconv"
	"strings"
)

type Synchronization struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Notifications *SyncHub
	Verify        VerifySignature
	ReplayError   Error
	MissingUser   Error
	Limiter       *RateLimiter
}

type SyncCompletion struct {
	Complete    bool
	Committed   bool
	Signed      bool
	Transaction SignedTxEnvelope
}

type syncHttpFinishCallback func(*SyncCompletion, Synchronization, *Request)

type syncHttpIntegerResult struct {
	Value int64
	Error Error
}

func syncHttpFinishAtReturn(Callback syncHttpFinishCallback, Completion *SyncCompletion, Sync Synchronization, Request *Request) {
	Callback(Completion, Sync, Request)
}

func syncHttpParseInteger(Value string, Base int, Bits int) syncHttpIntegerResult {
	var result syncHttpIntegerResult
	result.Value, result.Error = strconv.ParseInt(Value, Base, Bits)
	return result
}

func syncHttpAllowSync(sync Synchronization, user string) bool {
	parts := []string{"sync:user:", user}
	return requestRateAllow(sync.Limiter, sync.Counters, strings.Join(parts, ""), 300, Duration(60000000000))
}

func syncHttpFinish(completion *SyncCompletion, sync Synchronization, request *Request) {
	if !completion.Complete {
		atomicAdd(&sync.Counters.SyncFailures, 1)
		if completion.Signed && !completion.Committed {
			signedTxForget(sync.Database,
				httpContext(request),
				completion.Transaction)
		}
	}
}

func syncHttpStorageFailure(writer ResponseWriter, message string, user string, err Error, publicMessage string) {
	slog.Error(message, "user", logSafetyLogText(user), "error", err)
	responseError(writer, 500, publicMessage)
}

func syncHttpApplied(result SyncResult) bool {
	return result.MeditationLogs > 0 || result.Habits > 0 || result.HabitDays > 0 || result.Sessions > 0 || result.SocialCache > 0 || result.EncryptedRecords > 0
}

func syncHttpChangesResult(changes SyncChanges) SyncResult {
	var result SyncResult
	result.MeditationLogs = len(changes.MeditationLogs)
	result.Habits = len(changes.Habits)
	result.HabitDays = len(changes.HabitDays)
	result.Sessions = len(changes.Sessions)
	result.SocialCache = len(changes.SocialCache)
	result.EncryptedRecords = len(changes.EncryptedRecords)
	return result
}

func syncHttpProjectClean(value *SyncResponse, request SyncRequest) {
	if !syncRequestIncludeLegacyPrivateData(request) {
		value.Data.Habits = make([]Habit, 0)
		value.Data.HabitDays = make([]CleanHabitDay, 0)
		value.Data.Sessions = make([]Session, 0)
		value.Data.MeditationLogs = make([]MeditationLog, 0)
	}
	value.Changes.Habits = value.Data.Habits
	value.Changes.HabitDays = make([]HabitDay, 0, len(value.Data.HabitDays))
	for _, clean := range value.Data.HabitDays {
		var day HabitDay
		day.HabitID = clean.HabitID
		day.LocalDate = clean.LocalDate
		day.Completed = clean.Completed
		day.Count = clean.Count
		day.UpdatedAt = clean.UpdatedAt
		value.Changes.HabitDays = append(value.Changes.HabitDays, day)
	}
	value.Changes.Sessions = value.Data.Sessions
	value.Changes.MeditationLogs = value.Data.MeditationLogs
	value.Changes.SocialCache = value.Data.Social
}

func syncHttpHandle(sync Synchronization, writer ResponseWriter, request *Request) {
	atomicAdd(&sync.Counters.SyncRequests, 1)
	var completion SyncCompletion
	defer syncHttpFinishAtReturn(syncHttpFinish, &completion, sync, request)
	read := httpBodyReadJSON(writer, request, sync.Configuration.MaxBodyBytes)
	if read.Error != nil {
		responseError(writer,
			400, errorsMessage(read.Error))
		return
	}
	if syncRequestIsEncryptedEnvelope(read.Value) {
		if syncHttpEncryptedEnvelope(sync, writer, request, read.Value) {
			completion.Complete = true
		}
		return
	}
	parsed := syncRequestParseSync(read.Value)
	if parsed.Error != nil {
		responseError(writer,
			400, errorsMessage(parsed.Error))
		return
	}
	input := parsed.Value
	err := syncRequestApplyHeaderUser(request, &input.UserIDHash)
	if err != nil {
		responseError(writer,
			400, errorsMessage(err))
		return
	}
	if !identityValidClientID(input.ClientID) {
		responseError(writer, 400, "invalid client_id")
		return
	}
	authenticated := httpAuthAuthenticateToken(sync.Database, request, sync.Configuration.TokenSecret)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		httpAuthRespond(writer, sync.Counters, authenticated.Authentication)
		return
	}
	if authenticated.Value != input.UserIDHash {
		responseError(writer, 401, "token user mismatch")
		return
	}
	if !syncHttpAllowSync(sync, input.UserIDHash) {
		responseError(writer, 429, "rate limit exceeded")
		return
	}
	publicKey := syncRequestPublicKey(input)
	if publicKey.Error != nil {
		responseError(writer,
			400, errorsMessage(publicKey.Error))
		return
	}
	context := httpContext(request)
	if len(input.SocialCache) > 0 {
		responseError(writer, 400, "social_cache is server-owned")
		return
	}
	err = syncValidationValidate(sync.Database, context, input)
	if err != nil {
		responseError(writer,
			400, errorsMessage(err))
		return
	}
	if input.ProtocolVersion >= 6 {
		header := signedTxReadHeader(request)
		if header.Authentication.Error != nil || header.Authentication.Status != 0 {
			httpAuthRespond(writer, sync.Counters, header.Authentication)
			return
		}
		verified := signedTxVerify(sync.Database, context, request, read.Value, header.Value, input.UserIDHash, input.AppID, sync.Verify, sync.ReplayError)
		if verified.Error != nil || verified.Status != 0 {
			httpAuthRespond(writer, sync.Counters, verified)
			return
		}
		completion.Signed = true
		completion.Transaction = header.Value
	}
	syncRequestNormalizeMeditationDurations(input.MeditationLogs)
	pageInput := recordSyncRead(read.Value)
	if pageInput.Error != nil {
		responseError(writer, 400, "invalid encrypted record page options")
		return
	}
	allowance := accountStorageLimit(sync.Database, context, input.UserIDHash, sync.Configuration.AccountStorageLimitBytes, sync.Configuration.StoragePlansEnabled)
	if allowance.Error != nil {
		syncHttpStorageFailure(writer, "load storage allowance", input.UserIDHash, allowance.Error, "storage unavailable")
		return
	}
	if pageInput.Value.EncryptedRecordsOnly {
		completion.Complete = recordSyncHandle(sync.Database, sync.Counters, sync.Notifications, sync.MissingUser, writer, request, input, pageInput.Value, publicKey.Value, allowance.Value, &completion.Committed, sync.Configuration.DBPath)
		return
	}
	base := stateHashState(sync.Database, context, input.UserIDHash)
	if base.Error != nil {
		syncHttpStorageFailure(writer, "hash sync state", input.UserIDHash, base.Error, "state hash failed")
		return
	}
	var result SyncResult
	accepted := make([]string, 0)
	remote := make([]SyncOp, 0)
	fullSnapshot := false
	completeChanges := true
	sinceVersion := input.SinceServerVersion
	recordedClock := input.ClientClock
	snapshotReason := ""
	var compactedThrough int64 = 0
	apply := true
	storageLimit := allowance.Value
	staleHash := input.LastServerStateHash != "" && !strings.EqualFold(input.LastServerStateHash, base.Value) && !input.FullSyncRequested
	if staleHash {
		known := stateHistoryMatches(sync.Database, context, input.UserIDHash, input.SinceServerVersion, input.LastServerStateHash)
		if known.Error != nil {
			syncHttpStorageFailure(writer, "match sync state history", input.UserIDHash, known.Error, "state hash failed")
			return
		}
		staleHash = !known.Value
	}
	if staleHash {
		fullSnapshot = true
		completeChanges = false
		sinceVersion = 0
		snapshotReason = "state_hash_mismatch"
		apply = false
	} else if input.ProtocolVersion >= 2 && !input.FullSyncRequested {
		compacted := syncClientsCompacted(sync.Database, context, input.UserIDHash, input.ClientClock)
		if compacted.Error != nil {
			syncHttpStorageFailure(writer, "check sync op compaction", input.UserIDHash, compacted.Error, "compaction check failed")
			return
		}
		compactedThrough = compacted.Through
		if compacted.Compacted {
			fullSnapshot = true
			completeChanges = false
			sinceVersion = 0
			snapshotReason = "sync_ops_compacted"
			apply = false
		}
	}
	if apply {
		applied := syncApplicationApplyWithinLimit(sync.Database, context, input, publicKey.Value, sync.MissingUser, storageLimit)
		if errorsIs(applied.Error, ErrStorageFull) {
			accountStorageRespondFull(writer, applied.Storage)
			return
		}
		if applied.Error != nil {
			syncHttpStorageFailure(writer, "apply sync", input.UserIDHash, applied.Error, "sync failed")
			return
		}
		completion.Committed = true
		result = applied.Value
		accepted = applied.Accepted
	}
	if fullSnapshot && syncRequestHasLocalChanges(input) {
		applied := syncApplicationApplyWithinLimit(sync.Database, context, input, publicKey.Value, sync.MissingUser, storageLimit)
		if errorsIs(applied.Error, ErrStorageFull) {
			accountStorageRespondFull(writer, applied.Storage)
			return
		}
		if applied.Error != nil {
			syncHttpStorageFailure(writer, "apply stale sync uploads", input.UserIDHash, applied.Error, "sync failed")
			return
		}
		completion.Committed = true
		result = applied.Value
		accepted = applied.Accepted
	}
	used := accountStorageUsed(sync.Database, context, input.UserIDHash)
	if used.Error != nil {
		syncHttpStorageFailure(writer, "load account storage", input.UserIDHash, used.Error, "account storage failed")
		return
	}
	if fullSnapshot {
		metricsRecordFullSnapshot(sync.Counters, snapshotReason)
	}
	loaded := syncViewsChanges(sync.Database, context, input.UserIDHash, sinceVersion)
	if loaded.Error != nil {
		syncHttpStorageFailure(writer, "load sync changes", input.UserIDHash, loaded.Error, "changes failed")
		return
	}
	changes := loaded.Value
	changes.EncryptedRecords = encryptedRecordReadableBy(changes.EncryptedRecords, input.ClientCapabilities)
	serverVersion := loaded.Version
	social := friendStoreAuthoritative(sync.Database, context, input.UserIDHash)
	if social.Error != nil {
		syncHttpStorageFailure(writer, "load authoritative social state", input.UserIDHash, social.Error, "social state failed")
		return
	}
	changes.SocialCache = social.Value
	if input.ProtocolVersion >= 2 {
		if fullSnapshot {
			remote = make([]SyncOp, 0)
			recordedClock = serverVersion
		} else {
			operations := syncViewsOperationsSince(sync.Database, context, input.UserIDHash, input.ClientClock)
			if operations.Error != nil {
				syncHttpStorageFailure(writer, "load sync ops", input.UserIDHash, operations.Error, "ops failed")
				return
			}
			remote = operations.Value
		}
	}
	serverHash := stateHashState(sync.Database, context, input.UserIDHash)
	if serverHash.Error != nil {
		syncHttpStorageFailure(writer, "hash sync response", input.UserIDHash, serverHash.Error, "state hash failed")
		return
	}
	err = syncClientsRecordSync(sync.Database, context, input.UserIDHash, input.ClientID, input.SinceServerVersion, serverVersion, input.ProtocolVersion, recordedClock)
	if err != nil {
		slog.Error("record sync client", "user", logSafetyLogText(input.UserIDHash), "client", logSafetyLogText(input.ClientID), "error", err)
		responseError(writer, 500, "client state failed")
		return
	}
	if input.ProtocolVersion >= 2 {
		err = syncClientsCompact(sync.Database, context, input.UserIDHash)
		if err != nil {
			syncHttpStorageFailure(writer, "compact sync ops", input.UserIDHash, err, "compaction failed")
			return
		}
	}
	if syncHttpApplied(result) {
		syncHubPublish(sync.Notifications, input.UserIDHash, serverVersion)
	}
	alias := accountProfileAlias(sync.Database, context, input.UserIDHash)
	if alias.Error != nil {
		syncHttpStorageFailure(writer, "load account alias", input.UserIDHash, alias.Error, "alias failed")
		return
	}
	icon := accountProfileIcon(sync.Database, context, input.UserIDHash)
	if icon.Error != nil {
		syncHttpStorageFailure(writer, "load profile icon", input.UserIDHash, icon.Error, "profile icon failed")
		return
	}
	var value SyncResponse
	value.ProtocolVersion = input.ProtocolVersion
	value.Status = "ok"
	value.ServerCapabilities = nodeInfoCapabilities()
	value.TransitionMode = syncRequestTransitionMode(input)
	value.Applied = result
	accountStorage := accountStorageReport(used.Value, storageLimit)
	value.AccountStorage = &accountStorage
	value.PackageSequence = packageHttpLatestSequence(sync.Configuration.DBPath, input.AppID)
	value.AccountAlias = alias.Value
	value.ProfileIcon = icon.Value
	value.ServerVersion = serverVersion
	value.ServerClock = serverVersion
	value.ServerStateHash = serverHash.Value
	value.BaseStateHash = base.Value
	value.ChangesComplete = completeChanges
	value.FullSnapshotRequired = fullSnapshot
	value.AcceptedOps = accepted
	value.Ops = remote
	value.Changes = changes
	value.MinSupportedProtocol = 1
	value.LatestProtocol = input.ProtocolVersion
	value.ServerLatestProtocol = 6
	var diagnostics SyncDiagnostics
	diagnostics.SnapshotReason = snapshotReason
	diagnostics.RequestedSinceServerVersion = input.SinceServerVersion
	diagnostics.EffectiveSinceServerVersion = sinceVersion
	diagnostics.ClientClock = input.ClientClock
	diagnostics.CompactedThroughVersion = compactedThrough
	diagnostics.HasLocalChanges = syncRequestHasLocalChanges(input)
	diagnostics.AcceptedOps = len(accepted)
	diagnostics.RemoteOps = len(remote)
	diagnostics.AppliedInput = result
	diagnostics.ReturnedChanges = syncHttpChangesResult(changes)
	value.Diagnostics = &diagnostics
	if input.ProtocolVersion >= 3 {
		err = habitMigrationForProtocol(sync.Database, context, input.UserIDHash, input.ProtocolVersion)
		if err != nil {
			syncHttpStorageFailure(writer, "auto migrate account", input.UserIDHash, err, "migration failed")
			return
		}
		current := accountStateCurrentVersion(sync.Database, context, input.UserIDHash)
		if current.Error != nil {
			syncHttpStorageFailure(writer, "load migrated server version", input.UserIDHash, current.Error, "version failed")
			return
		}
		migratedHash := stateHashState(sync.Database, context, input.UserIDHash)
		if migratedHash.Error != nil {
			syncHttpStorageFailure(writer, "hash migrated sync response", input.UserIDHash, migratedHash.Error, "state hash failed")
			return
		}
		value.ServerVersion = current.Value
		value.ServerClock = current.Value
		value.ServerStateHash = migratedHash.Value
		clean := syncViewsCleanWithin(sync.Database, context, input.UserIDHash, fullSnapshot)
		if clean.Error != nil {
			syncHttpStorageFailure(writer, "load clean data", input.UserIDHash, clean.Error, "clean data failed")
			return
		}
		value.Data = clean.Value
		value.Data.EncryptedRecords = encryptedRecordReadableBy(value.Data.EncryptedRecords, input.ClientCapabilities)
		syncHttpProjectClean(&value, input)
		logEntries := syncAuditLogs(sync.Database, context, input.UserIDHash, input.ClientClock)
		if logEntries.Error != nil {
			syncHttpStorageFailure(writer, "load sync logs", input.UserIDHash, logEntries.Error, "logs failed")
			return
		}
		value.Logs = logEntries.Value
		deleted := syncAuditDeletes(sync.Database, context, input.UserIDHash, input.ClientClock)
		if deleted.Error != nil {
			syncHttpStorageFailure(writer, "load delete logs", input.UserIDHash, deleted.Error, "delete logs failed")
			return
		}
		value.Deletes = deleted.Value
		legacy := syncClientsLegacy(sync.Database, context, input.UserIDHash, 6)
		if legacy.Error != nil {
			syncHttpStorageFailure(writer, "load legacy clients", input.UserIDHash, legacy.Error, "legacy clients failed")
			return
		}
		value.LegacyClients = legacy.Value
		if len(legacy.Value) > 0 {
			atomicAdd(&sync.Counters.LegacyClientHints, uint64(int64(len(legacy.Value))))
		}
	}
	policy := syncClientsLegacyWritePolicy(sync.Database, context, input.UserIDHash)
	if policy.Error != nil {
		syncHttpStorageFailure(writer, "load legacy write policy", input.UserIDHash, policy.Error, "legacy write policy failed")
		return
	}
	value.LegacyWriteRequired = policy.Required
	value.LegacyProjectionEpoch = policy.Epoch
	if value.Diagnostics != nil {
		value.Diagnostics.ReturnedChanges = syncHttpChangesResult(value.Changes)
	}
	if result.EncryptedRecords > 0 {
		atomicAdd(&sync.Counters.SyncEncryptedRecords, uint64(result.EncryptedRecords))
	}
	var entry SyncAuditEntry
	entry.UserIDHash = input.UserIDHash
	entry.ClientID = input.ClientID
	entry.AppID = input.AppID
	entry.ProtocolVersion = input.ProtocolVersion
	entry.SinceServerVersion = input.SinceServerVersion
	entry.ClientClock = input.ClientClock
	entry.ServerVersion = value.ServerVersion
	entry.Applied = result
	entry.RemoteOps = len(remote)
	entry.FullSnapshotRequired = fullSnapshot
	entry.SnapshotReason = snapshotReason
	err = stateHistoryRecord(sync.Database, context, input.UserIDHash, value.ServerVersion, value.ServerStateHash)
	if err != nil {
		slog.Error("record sync state history", "user", logSafetyLogText(input.UserIDHash), "client", logSafetyLogText(input.ClientID), "error", err)
	}
	err = syncAuditRecord(sync.Database, context, entry)
	if err != nil {
		slog.Error("record sync audit", "user", logSafetyLogText(input.UserIDHash), "client", logSafetyLogText(input.ClientID), "error", err)
	}
	completion.Complete = true
	responseJSONRequest(writer, request, 200, value)
}

func syncHttpEncryptedEnvelope(sync Synchronization, writer ResponseWriter, request *Request, bytes []byte) bool {
	header := httpAuthUserHeader(request)
	user := header.Value
	if user == "" {
		responseError(writer, 400, "missing X-Mesh-User")
		return false
	}
	if !identityValidUserID(user) {
		parts := [2]string{"invalid ", header.Name}
		responseError(writer,
			400, strings.Join(parts[:2:2], ""))
		return false
	}
	authenticated := httpAuthAuthenticateToken(sync.Database, request, sync.Configuration.TokenSecret)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		httpAuthRespond(writer, sync.Counters, authenticated.Authentication)
		return false
	}
	if authenticated.Value != user {
		httpAuthRespond(writer,
			sync.Counters,
			authenticationFailure(401, "token user mismatch"))
		return false
	}
	if !syncHttpAllowSync(sync, user) {
		responseError(writer, 429, "rate limit exceeded")
		return false
	}
	clientNames := []string{"X-Mesh-Client", "X-Ksync-Client"}
	client := httpAuthHeaderAlias(request, clientNames)
	if client != "" && !identityValidClientID(client) {
		responseError(writer, 400, "invalid X-Mesh-Client")
		return false
	}
	var sinceVersion int64 = 0
	versionNames := []string{"X-Mesh-Since-Version", "X-Ksync-Since-Version"}
	versionText := httpAuthHeaderAlias(request, versionNames)
	if versionText != "" {
		parsed := syncHttpParseInteger(versionText, 10, 64)
		if parsed.Error != nil || parsed.Value < 0 {
			responseError(writer, 400, "invalid X-Mesh-Since-Version")
			return false
		}
		sinceVersion = parsed.Value
	}
	limit := syncRequestEncryptedPayloadLimit(request, sync.Configuration.EncryptedPayloadMaxReturn)
	if limit.Error != nil {
		responseError(writer,
			400, errorsMessage(limit.Error))
		return false
	}
	context := httpContext(request)
	if sync.Configuration.EncryptedPayloadMaxAccountBytes > 0 {
		usage := encryptedPayloadsBytes(sync.Database, context, user)
		if usage.Error != nil {
			syncHttpStorageFailure(writer, "load encrypted payload usage", user, usage.Error, "encrypted sync failed")
			return false
		}
		if int64(len(bytes)) > sync.Configuration.EncryptedPayloadMaxAccountBytes || usage.Value+int64(len(bytes)) > sync.Configuration.EncryptedPayloadMaxAccountBytes {
			responseError(writer, 413, "encrypted payload quota exceeded")
			return false
		}
	}
	allowance := accountStorageLimit(sync.Database, context, user, sync.Configuration.AccountStorageLimitBytes, sync.Configuration.StoragePlansEnabled)
	if allowance.Error != nil {
		syncHttpStorageFailure(writer, "load storage allowance", user, allowance.Error, "storage unavailable")
		return false
	}
	storageLimit := allowance.Value
	if storageLimit > 0 {
		used := accountStorageUsed(sync.Database, context, user)
		if used.Error != nil {
			syncHttpStorageFailure(writer, "load account storage", user, used.Error, "encrypted sync failed")
			return false
		}
		if accountStorageExceeds(used.Value, used.Value+int64(len(bytes)), storageLimit) {
			accountStorageRespondFull(writer,
				accountStorageReport(used.Value, storageLimit))
			return false
		}
	}
	alias := accountProfileAlias(sync.Database, context, user)
	if alias.Error != nil {
		syncHttpStorageFailure(writer, "load encrypted sync account alias", user, alias.Error, "alias failed")
		return false
	}
	icon := accountProfileIcon(sync.Database, context, user)
	if icon.Error != nil {
		syncHttpStorageFailure(writer, "load encrypted sync profile icon", user, icon.Error, "profile icon failed")
		return false
	}
	social := friendStoreAuthoritative(sync.Database, context, user)
	if social.Error != nil {
		syncHttpStorageFailure(writer, "load encrypted sync social state", user, social.Error, "social state failed")
		return false
	}
	stored := encryptedPayloadsStore(sync.Database, context, user, client, bytes, sync.MissingUser)
	if stored.Error != nil {
		if errorsIs(stored.Error, sync.MissingUser) {
			responseError(writer, 404, "sync account not found")
			return false
		}
		syncHttpStorageFailure(writer, "store encrypted payload", user, stored.Error, "encrypted sync failed")
		return false
	}
	pruned := encryptedPayloadsPrune(sync.Database, context, user, sync.Configuration.EncryptedPayloadRetention, 0)
	if pruned.Error != nil {
		slog.Error("prune encrypted payloads", "user", logSafetyLogText(user), "error", pruned.Error)
	} else if pruned.Value.Deleted > 0 {
		slog.Info("pruned encrypted payloads", "user", logSafetyLogText(user), "deleted", int64(pruned.Value.Deleted))
	}
	loaded := encryptedPayloadsSince(sync.Database, context, user, sinceVersion, limit.Value)
	if loaded.Error != nil {
		syncHttpStorageFailure(writer, "load encrypted payloads", user, loaded.Error, "encrypted sync failed")
		return false
	}
	err := syncClientsRecordSync(sync.Database, context, user, client, sinceVersion, stored.Version, 6, stored.Version)
	if err != nil {
		slog.Error("record encrypted sync client", "user", logSafetyLogText(user), "client", logSafetyLogText(client), "error", err)
	}
	var entry SyncAuditEntry
	entry.UserIDHash = user
	entry.ClientID = client
	entry.ProtocolVersion = 6
	entry.SinceServerVersion = sinceVersion
	entry.ClientClock = sinceVersion
	entry.ServerVersion = stored.Version
	entry.EncryptedPayload = true
	entry.EncryptedPayloadBytes = int64(len(bytes))
	err = syncAuditRecord(sync.Database, context, entry)
	if err != nil {
		slog.Error("record encrypted sync audit", "user", logSafetyLogText(user), "client", logSafetyLogText(client), "error", err)
	}
	atomicAdd(&sync.Counters.SyncEncryptedPayloads, 1)
	syncHubPublish(sync.Notifications, user, stored.Version)
	var value SyncResponse
	value.ProtocolVersion = 6
	value.Status = "ok"
	value.ServerCapabilities = nodeInfoCapabilities()
	value.TransitionMode = "encrypted_payload"
	value.AccountAlias = alias.Value
	value.ProfileIcon = icon.Value
	value.ServerVersion = stored.Version
	value.ServerClock = stored.Version
	value.ChangesComplete = true
	value.Changes = syncRequestEmptyChanges()
	value.EncryptedPayloads = loaded.Value
	value.MinSupportedProtocol = 1
	value.ServerLatestProtocol = 6
	value.Changes.SocialCache = social.Value
	if loaded.Truncated {
		value.EncryptedPayloadsTruncated = true
		value.EncryptedPayloadsNextSinceVersion = (loaded.Value[(int64(len(loaded.Value)) - 1)]).ServerVersion
	}
	responseJSONRequest(writer, request, 200, value)
	return true
}
