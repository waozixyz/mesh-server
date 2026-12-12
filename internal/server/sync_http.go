package server

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/peers"
	"mesh/internal/protocol"
	"mesh/internal/records"
	"mesh/internal/settings"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Synchronization struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Notifications *records.SyncHub
	Verify        authn.VerifySignature
	ReplayError   error
	MissingUser   error
	Limiter       *transport.RateLimiter
}

type SyncCompletion struct {
	Complete    bool
	Committed   bool
	Signed      bool
	Transaction protocol.SignedTxEnvelope
}

type syncHTTPIntegerResult struct {
	Value int64
	Error error
}

func syncHTTPParseInteger(value string, base int, bits int) syncHTTPIntegerResult {
	var result syncHTTPIntegerResult
	result.Value, result.Error = strconv.ParseInt(value, base, bits)
	return result
}

func syncHTTPAllowSync(sync Synchronization, user string) bool {
	parts := []string{"sync:user:", user}
	return transport.RequestRateAllow(sync.Limiter, sync.Counters, strings.Join(parts, ""), 300, time.Minute)
}

func syncHTTPFinish(completion *SyncCompletion, sync Synchronization, request *http.Request) {
	if !completion.Complete {
		sync.Counters.SyncFailures.Add(1)
		if completion.Signed && !completion.Committed {
			signedTxForget(sync.Database,
				request.Context(),
				completion.Transaction)
		}
	}
}

func syncHTTPStorageFailure(writer http.ResponseWriter, message string, user string, err error, publicMessage string) {
	slog.Error(message, "user", transport.LogText(user), "error", err)
	transport.WriteError(writer, 500, publicMessage)
}

func syncHTTPApplied(result protocol.SyncResult) bool {
	return result.MeditationLogs > 0 || result.Habits > 0 || result.HabitDays > 0 || result.Sessions > 0 || result.SocialCache > 0 || result.EncryptedRecords > 0
}

func syncHTTPChangesResult(changes SyncChanges) protocol.SyncResult {
	var result protocol.SyncResult
	result.MeditationLogs = len(changes.MeditationLogs)
	result.Habits = len(changes.Habits)
	result.HabitDays = len(changes.HabitDays)
	result.Sessions = len(changes.Sessions)
	result.SocialCache = len(changes.SocialCache)
	result.EncryptedRecords = len(changes.EncryptedRecords)
	return result
}

func syncHTTPProjectClean(value *SyncResponse, request SyncRequest) {
	if !syncRequestIncludeLegacyPrivateData(request) {
		value.Data.Habits = make([]protocol.Habit, 0)
		value.Data.HabitDays = make([]protocol.CleanHabitDay, 0)
		value.Data.Sessions = make([]protocol.Session, 0)
		value.Data.MeditationLogs = make([]protocol.MeditationLog, 0)
	}
	value.Changes.Habits = value.Data.Habits
	value.Changes.HabitDays = make([]protocol.HabitDay, 0, len(value.Data.HabitDays))
	for _, clean := range value.Data.HabitDays {
		var day protocol.HabitDay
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

func syncHTTPHandle(sync Synchronization, writer http.ResponseWriter, request *http.Request) {
	sync.Counters.SyncRequests.Add(1)
	var completion SyncCompletion
	defer syncHTTPFinish(&completion, sync, request)
	read := transport.ReadJSON(writer, request, sync.Configuration.MaxBodyBytes)
	if read.Error != nil {
		transport.WriteError(writer,
			400, read.Error.Error())
		return
	}
	if syncRequestIsEncryptedEnvelope(read.Value) {
		if syncHTTPEncryptedEnvelope(sync, writer, request, read.Value) {
			completion.Complete = true
		}
		return
	}
	parsed := syncRequestParseSync(read.Value)
	if parsed.Error != nil {
		transport.WriteError(writer,
			400, parsed.Error.Error())
		return
	}
	input := parsed.Value
	err := syncRequestApplyHeaderUser(request, &input.UserIDHash)
	if err != nil {
		transport.WriteError(writer,
			400, err.Error())
		return
	}
	if !wire.ValidClientID(input.ClientID) {
		transport.WriteError(writer, 400, "invalid client_id")
		return
	}
	authenticated := authn.AuthenticateToken(sync.Database, request, sync.Configuration.TokenSecret)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		authn.Respond(writer, sync.Counters, authenticated.Authentication)
		return
	}
	if authenticated.Value != input.UserIDHash {
		transport.WriteError(writer, 401, "token user mismatch")
		return
	}
	if !syncHTTPAllowSync(sync, input.UserIDHash) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return
	}
	publicKey := syncRequestPublicKey(input)
	if publicKey.Error != nil {
		transport.WriteError(writer,
			400, publicKey.Error.Error())
		return
	}
	ctx := request.Context()
	if len(input.SocialCache) > 0 {
		transport.WriteError(writer, 400, "social_cache is server-owned")
		return
	}
	err = syncValidationValidate(sync.Database, ctx, input)
	if err != nil {
		transport.WriteError(writer,
			400, err.Error())
		return
	}
	if input.ProtocolVersion >= 6 {
		header := signedTxReadHeader(request)
		if header.Authentication.Error != nil || header.Authentication.Status != 0 {
			authn.Respond(writer, sync.Counters, header.Authentication)
			return
		}
		verified := signedTxVerify(sync.Database, ctx, request, read.Value, header.Value, input.UserIDHash, input.AppID, sync.Verify, sync.ReplayError)
		if verified.Error != nil || verified.Status != 0 {
			authn.Respond(writer, sync.Counters, verified)
			return
		}
		completion.Signed = true
		completion.Transaction = header.Value
	}
	syncRequestNormalizeMeditationDurations(input.MeditationLogs)
	pageInput := recordSyncRead(read.Value)
	if pageInput.Error != nil {
		transport.WriteError(writer, 400, "invalid encrypted record page options")
		return
	}
	allowance := accountStorageLimit(sync.Database, ctx, input.UserIDHash, sync.Configuration.AccountStorageLimitBytes, sync.Configuration.StoragePlansEnabled)
	if allowance.Error != nil {
		syncHTTPStorageFailure(writer, "load storage allowance", input.UserIDHash, allowance.Error, "storage unavailable")
		return
	}
	if pageInput.Value.EncryptedRecordsOnly {
		completion.Complete = recordSyncHandle(sync.Database, sync.Counters, sync.Notifications, sync.MissingUser, writer, request, input, pageInput.Value, publicKey.Value, allowance.Value, &completion.Committed, sync.Configuration.DBPath)
		return
	}
	base := records.StateHashState(sync.Database, ctx, input.UserIDHash)
	if base.Error != nil {
		syncHTTPStorageFailure(writer, "hash sync state", input.UserIDHash, base.Error, "state hash failed")
		return
	}
	var result protocol.SyncResult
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
		known := records.StateHistoryMatches(sync.Database, ctx, input.UserIDHash, input.SinceServerVersion, input.LastServerStateHash)
		if known.Error != nil {
			syncHTTPStorageFailure(writer, "match sync state history", input.UserIDHash, known.Error, "state hash failed")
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
		compacted := syncClientsCompacted(sync.Database, ctx, input.UserIDHash, input.ClientClock)
		if compacted.Error != nil {
			syncHTTPStorageFailure(writer, "check sync op compaction", input.UserIDHash, compacted.Error, "compaction check failed")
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
		applied := syncApplicationApplyWithinLimit(sync.Database, ctx, input, publicKey.Value, sync.MissingUser, storageLimit)
		if errors.Is(applied.Error, ErrStorageFull) {
			accountStorageRespondFull(writer, applied.Storage)
			return
		}
		if applied.Error != nil {
			syncHTTPStorageFailure(writer, "apply sync", input.UserIDHash, applied.Error, "sync failed")
			return
		}
		completion.Committed = true
		result = applied.Value
		accepted = applied.Accepted
	}
	if fullSnapshot && syncRequestHasLocalChanges(input) {
		applied := syncApplicationApplyWithinLimit(sync.Database, ctx, input, publicKey.Value, sync.MissingUser, storageLimit)
		if errors.Is(applied.Error, ErrStorageFull) {
			accountStorageRespondFull(writer, applied.Storage)
			return
		}
		if applied.Error != nil {
			syncHTTPStorageFailure(writer, "apply stale sync uploads", input.UserIDHash, applied.Error, "sync failed")
			return
		}
		completion.Committed = true
		result = applied.Value
		accepted = applied.Accepted
	}
	used := accountStorageUsed(sync.Database, ctx, input.UserIDHash)
	if used.Error != nil {
		syncHTTPStorageFailure(writer, "load account storage", input.UserIDHash, used.Error, "account storage failed")
		return
	}
	if fullSnapshot {
		transport.MetricsRecordFullSnapshot(sync.Counters, snapshotReason)
	}
	loaded := syncViewsChanges(sync.Database, ctx, input.UserIDHash, sinceVersion)
	if loaded.Error != nil {
		syncHTTPStorageFailure(writer, "load sync changes", input.UserIDHash, loaded.Error, "changes failed")
		return
	}
	changes := loaded.Value
	changes.EncryptedRecords = protocol.EncryptedRecordReadableBy(changes.EncryptedRecords, input.ClientCapabilities)
	serverVersion := loaded.Version
	social := friendStoreAuthoritative(sync.Database, ctx, input.UserIDHash)
	if social.Error != nil {
		syncHTTPStorageFailure(writer, "load authoritative social state", input.UserIDHash, social.Error, "social state failed")
		return
	}
	changes.SocialCache = social.Value
	if input.ProtocolVersion >= 2 {
		if fullSnapshot {
			remote = make([]SyncOp, 0)
			recordedClock = serverVersion
		} else {
			operations := syncViewsOperationsSince(sync.Database, ctx, input.UserIDHash, input.ClientClock)
			if operations.Error != nil {
				syncHTTPStorageFailure(writer, "load sync ops", input.UserIDHash, operations.Error, "ops failed")
				return
			}
			remote = operations.Value
		}
	}
	serverHash := records.StateHashState(sync.Database, ctx, input.UserIDHash)
	if serverHash.Error != nil {
		syncHTTPStorageFailure(writer, "hash sync response", input.UserIDHash, serverHash.Error, "state hash failed")
		return
	}
	err = syncClientsRecordSync(sync.Database, ctx, input.UserIDHash, input.ClientID, input.SinceServerVersion, serverVersion, input.ProtocolVersion, recordedClock)
	if err != nil {
		slog.Error("record sync client", "user", transport.LogText(input.UserIDHash), "client", transport.LogText(input.ClientID), "error", err)
		transport.WriteError(writer, 500, "client state failed")
		return
	}
	if input.ProtocolVersion >= 2 {
		err = syncClientsCompact(sync.Database, ctx, input.UserIDHash)
		if err != nil {
			syncHTTPStorageFailure(writer, "compact sync ops", input.UserIDHash, err, "compaction failed")
			return
		}
	}
	if syncHTTPApplied(result) {
		records.SyncHubPublish(sync.Notifications, input.UserIDHash, serverVersion)
	}
	alias := accountProfileAlias(sync.Database, ctx, input.UserIDHash)
	if alias.Error != nil {
		syncHTTPStorageFailure(writer, "load account alias", input.UserIDHash, alias.Error, "alias failed")
		return
	}
	icon := accountProfileIcon(sync.Database, ctx, input.UserIDHash)
	if icon.Error != nil {
		syncHTTPStorageFailure(writer, "load profile icon", input.UserIDHash, icon.Error, "profile icon failed")
		return
	}
	var value SyncResponse
	value.ProtocolVersion = input.ProtocolVersion
	value.Status = "ok"
	value.ServerCapabilities = peers.NodeInfoCapabilities()
	value.TransitionMode = syncRequestTransitionMode(input)
	value.Applied = result
	accountStorage := accountStorageReport(used.Value, storageLimit)
	value.AccountStorage = &accountStorage
	value.PackageSequence = packageHTTPLatestSequence(sync.Configuration.DBPath, input.AppID)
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
	var diagnostics protocol.SyncDiagnostics
	diagnostics.SnapshotReason = snapshotReason
	diagnostics.RequestedSinceServerVersion = input.SinceServerVersion
	diagnostics.EffectiveSinceServerVersion = sinceVersion
	diagnostics.ClientClock = input.ClientClock
	diagnostics.CompactedThroughVersion = compactedThrough
	diagnostics.HasLocalChanges = syncRequestHasLocalChanges(input)
	diagnostics.AcceptedOps = len(accepted)
	diagnostics.RemoteOps = len(remote)
	diagnostics.AppliedInput = result
	diagnostics.ReturnedChanges = syncHTTPChangesResult(changes)
	value.Diagnostics = &diagnostics
	if input.ProtocolVersion >= 3 {
		err = habitMigrationForProtocol(sync.Database, ctx, input.UserIDHash, input.ProtocolVersion)
		if err != nil {
			syncHTTPStorageFailure(writer, "auto migrate account", input.UserIDHash, err, "migration failed")
			return
		}
		current := authn.AccountStateCurrentVersion(sync.Database, ctx, input.UserIDHash)
		if current.Error != nil {
			syncHTTPStorageFailure(writer, "load migrated server version", input.UserIDHash, current.Error, "version failed")
			return
		}
		migratedHash := records.StateHashState(sync.Database, ctx, input.UserIDHash)
		if migratedHash.Error != nil {
			syncHTTPStorageFailure(writer, "hash migrated sync response", input.UserIDHash, migratedHash.Error, "state hash failed")
			return
		}
		value.ServerVersion = current.Value
		value.ServerClock = current.Value
		value.ServerStateHash = migratedHash.Value
		clean := syncViewsCleanWithin(sync.Database, ctx, input.UserIDHash, fullSnapshot)
		if clean.Error != nil {
			syncHTTPStorageFailure(writer, "load clean data", input.UserIDHash, clean.Error, "clean data failed")
			return
		}
		value.Data = clean.Value
		value.Data.EncryptedRecords = protocol.EncryptedRecordReadableBy(value.Data.EncryptedRecords, input.ClientCapabilities)
		syncHTTPProjectClean(&value, input)
		logEntries := syncAuditLogs(sync.Database, ctx, input.UserIDHash, input.ClientClock)
		if logEntries.Error != nil {
			syncHTTPStorageFailure(writer, "load sync logs", input.UserIDHash, logEntries.Error, "logs failed")
			return
		}
		value.Logs = logEntries.Value
		deleted := syncAuditDeletes(sync.Database, ctx, input.UserIDHash, input.ClientClock)
		if deleted.Error != nil {
			syncHTTPStorageFailure(writer, "load delete logs", input.UserIDHash, deleted.Error, "delete logs failed")
			return
		}
		value.Deletes = deleted.Value
		legacy := syncClientsLegacy(sync.Database, ctx, input.UserIDHash, 6)
		if legacy.Error != nil {
			syncHTTPStorageFailure(writer, "load legacy clients", input.UserIDHash, legacy.Error, "legacy clients failed")
			return
		}
		value.LegacyClients = legacy.Value
		if len(legacy.Value) > 0 {
			sync.Counters.LegacyClientHints.Add(uint64(int64(len(legacy.Value))))
		}
	}
	policy := syncClientsLegacyWritePolicy(sync.Database, ctx, input.UserIDHash)
	if policy.Error != nil {
		syncHTTPStorageFailure(writer, "load legacy write policy", input.UserIDHash, policy.Error, "legacy write policy failed")
		return
	}
	value.LegacyWriteRequired = policy.Required
	value.LegacyProjectionEpoch = policy.Epoch
	if value.Diagnostics != nil {
		value.Diagnostics.ReturnedChanges = syncHTTPChangesResult(value.Changes)
	}
	if result.EncryptedRecords > 0 {
		sync.Counters.SyncEncryptedRecords.Add(uint64(result.EncryptedRecords))
	}
	var entry protocol.SyncAuditEntry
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
	err = records.StateHistoryRecord(sync.Database, ctx, input.UserIDHash, value.ServerVersion, value.ServerStateHash)
	if err != nil {
		slog.Error("record sync state history", "user", transport.LogText(input.UserIDHash), "client", transport.LogText(input.ClientID), "error", err)
	}
	err = syncAuditRecord(sync.Database, ctx, entry)
	if err != nil {
		slog.Error("record sync audit", "user", transport.LogText(input.UserIDHash), "client", transport.LogText(input.ClientID), "error", err)
	}
	completion.Complete = true
	transport.WriteJSONRequest(writer, request, 200, value)
}

func syncHTTPEncryptedEnvelope(sync Synchronization, writer http.ResponseWriter, request *http.Request, bytes []byte) bool {
	header := authn.UserHeader(request)
	user := header.Value
	if user == "" {
		transport.WriteError(writer, 400, "missing X-Mesh-User")
		return false
	}
	if !wire.ValidUserID(user) {
		parts := [2]string{"invalid ", header.Name}
		transport.WriteError(writer,
			400, strings.Join(parts[:2:2], ""))
		return false
	}
	authenticated := authn.AuthenticateToken(sync.Database, request, sync.Configuration.TokenSecret)
	if authenticated.Authentication.Error != nil || authenticated.Authentication.Status != 0 {
		authn.Respond(writer, sync.Counters, authenticated.Authentication)
		return false
	}
	if authenticated.Value != user {
		authn.Respond(writer,
			sync.Counters,
			authn.AuthenticationFailure(401, "token user mismatch"))
		return false
	}
	if !syncHTTPAllowSync(sync, user) {
		transport.WriteError(writer, 429, "rate limit exceeded")
		return false
	}
	clientNames := []string{"X-Mesh-Client", "X-Ksync-Client"}
	client := authn.HeaderAlias(request, clientNames)
	if client != "" && !wire.ValidClientID(client) {
		transport.WriteError(writer, 400, "invalid X-Mesh-Client")
		return false
	}
	var sinceVersion int64 = 0
	versionNames := []string{"X-Mesh-Since-Version", "X-Ksync-Since-Version"}
	versionText := authn.HeaderAlias(request, versionNames)
	if versionText != "" {
		parsed := syncHTTPParseInteger(versionText, 10, 64)
		if parsed.Error != nil || parsed.Value < 0 {
			transport.WriteError(writer, 400, "invalid X-Mesh-Since-Version")
			return false
		}
		sinceVersion = parsed.Value
	}
	limit := syncRequestEncryptedPayloadLimit(request, sync.Configuration.EncryptedPayloadMaxReturn)
	if limit.Error != nil {
		transport.WriteError(writer,
			400, limit.Error.Error())
		return false
	}
	ctx := request.Context()
	if sync.Configuration.EncryptedPayloadMaxAccountBytes > 0 {
		usage := encryptedPayloadsBytes(sync.Database, ctx, user)
		if usage.Error != nil {
			syncHTTPStorageFailure(writer, "load encrypted payload usage", user, usage.Error, "encrypted sync failed")
			return false
		}
		if int64(len(bytes)) > sync.Configuration.EncryptedPayloadMaxAccountBytes || usage.Value+int64(len(bytes)) > sync.Configuration.EncryptedPayloadMaxAccountBytes {
			transport.WriteError(writer, 413, "encrypted payload quota exceeded")
			return false
		}
	}
	allowance := accountStorageLimit(sync.Database, ctx, user, sync.Configuration.AccountStorageLimitBytes, sync.Configuration.StoragePlansEnabled)
	if allowance.Error != nil {
		syncHTTPStorageFailure(writer, "load storage allowance", user, allowance.Error, "storage unavailable")
		return false
	}
	storageLimit := allowance.Value
	if storageLimit > 0 {
		used := accountStorageUsed(sync.Database, ctx, user)
		if used.Error != nil {
			syncHTTPStorageFailure(writer, "load account storage", user, used.Error, "encrypted sync failed")
			return false
		}
		if accountStorageExceeds(used.Value, used.Value+int64(len(bytes)), storageLimit) {
			accountStorageRespondFull(writer,
				accountStorageReport(used.Value, storageLimit))
			return false
		}
	}
	alias := accountProfileAlias(sync.Database, ctx, user)
	if alias.Error != nil {
		syncHTTPStorageFailure(writer, "load encrypted sync account alias", user, alias.Error, "alias failed")
		return false
	}
	icon := accountProfileIcon(sync.Database, ctx, user)
	if icon.Error != nil {
		syncHTTPStorageFailure(writer, "load encrypted sync profile icon", user, icon.Error, "profile icon failed")
		return false
	}
	social := friendStoreAuthoritative(sync.Database, ctx, user)
	if social.Error != nil {
		syncHTTPStorageFailure(writer, "load encrypted sync social state", user, social.Error, "social state failed")
		return false
	}
	stored := encryptedPayloadsStore(sync.Database, ctx, user, client, bytes, sync.MissingUser)
	if stored.Error != nil {
		if errors.Is(stored.Error, sync.MissingUser) {
			transport.WriteError(writer, 404, "sync account not found")
			return false
		}
		syncHTTPStorageFailure(writer, "store encrypted payload", user, stored.Error, "encrypted sync failed")
		return false
	}
	pruned := encryptedPayloadsPrune(sync.Database, ctx, user, sync.Configuration.EncryptedPayloadRetention, 0)
	if pruned.Error != nil {
		slog.Error("prune encrypted payloads", "user", transport.LogText(user), "error", pruned.Error)
	} else if pruned.Value.Deleted > 0 {
		slog.Info("pruned encrypted payloads", "user", transport.LogText(user), "deleted", int64(pruned.Value.Deleted))
	}
	loaded := encryptedPayloadsSince(sync.Database, ctx, user, sinceVersion, limit.Value)
	if loaded.Error != nil {
		syncHTTPStorageFailure(writer, "load encrypted payloads", user, loaded.Error, "encrypted sync failed")
		return false
	}
	err := syncClientsRecordSync(sync.Database, ctx, user, client, sinceVersion, stored.Version, 6, stored.Version)
	if err != nil {
		slog.Error("record encrypted sync client", "user", transport.LogText(user), "client", transport.LogText(client), "error", err)
	}
	var entry protocol.SyncAuditEntry
	entry.UserIDHash = user
	entry.ClientID = client
	entry.ProtocolVersion = 6
	entry.SinceServerVersion = sinceVersion
	entry.ClientClock = sinceVersion
	entry.ServerVersion = stored.Version
	entry.EncryptedPayload = true
	entry.EncryptedPayloadBytes = int64(len(bytes))
	err = syncAuditRecord(sync.Database, ctx, entry)
	if err != nil {
		slog.Error("record encrypted sync audit", "user", transport.LogText(user), "client", transport.LogText(client), "error", err)
	}
	sync.Counters.SyncEncryptedPayloads.Add(1)
	records.SyncHubPublish(sync.Notifications, user, stored.Version)
	var value SyncResponse
	value.ProtocolVersion = 6
	value.Status = "ok"
	value.ServerCapabilities = peers.NodeInfoCapabilities()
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
	transport.WriteJSONRequest(writer, request, 200, value)
	return true
}
