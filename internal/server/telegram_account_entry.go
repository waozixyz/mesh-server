package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/settings"
	"mesh/internal/telegram"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

var errTelegramEntryUnavailable = errors.New("Telegram entry unavailable") //nolint:staticcheck // ST1005: Telegram is a proper name in this message.

type AccountEntries struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Verify        authn.VerifySignature
	Replay        error
	NodeID        string
	Limiter       *transport.RateLimiter
}

type EntryChallenge struct {
	EntryID   string `json:"entry_id"`
	Mode      string `json:"mode"`
	AppID     string `json:"app_id"`
	NodeID    string `json:"node_id"`
	Audience  string `json:"audience"`
	BotID     int64  `json:"bot_id"`
	Challenge string `json:"challenge"`
	ExpiresAt int64  `json:"expires_at"`
}

type EntryIdentity struct {
	Info          EntryChallenge `json:"info"`
	TelegramID    int64          `json:"telegram_id"`
	AccountID     string         `json:"account_id"`
	Status        string         `json:"status"`
	ClientID      string         `json:"client_id"`
	SigningKey    string         `json:"signing_key"`
	EncryptionKey string         `json:"encryption_key"`
	InitDigest    string         `json:"init_digest"`
}

type EntryIssue struct {
	Info  EntryChallenge
	Error error
}

type EntryMenu struct {
	Create  EntryChallenge
	Restore EntryChallenge
	Connect EntryChallenge
	Error   error
}

type EntryID struct {
	EntryID string `json:"entry_id"`
}

type EntryVerify struct {
	EntryID       string `json:"entry_id"`
	ClientID      string `json:"client_id"`
	SigningKey    string `json:"signing_key"`
	EncryptionKey string `json:"encryption_key"`
	InitData      string `json:"init_data"`
	Proof         string `json:"proof"`
}

type EntryAction struct {
	EntryID       string `json:"entry_id"`
	ClientID      string `json:"client_id"`
	SigningKey    string `json:"signing_key"`
	EncryptionKey string `json:"encryption_key"`
	ExpiresAt     int64  `json:"expires_at"`
	Nonce         string `json:"nonce"`
	Proof         string `json:"proof"`
}

type EntryEnvironment struct {
	AppID       string `json:"app_id"`
	NodeID      string `json:"node_id"`
	Audience    string `json:"audience"`
	BotID       int64  `json:"bot_id"`
	Environment string `json:"environment"`
}

type EntryRendezvous struct {
	RequestID string `json:"request_id"`
	GrantID   string `json:"grant_id"`
	AppID     string `json:"app_id"`
	NodeID    string `json:"node_id"`
	Audience  string `json:"audience"`
	ExpiresAt int64  `json:"expires_at"`
	Challenge string `json:"challenge"`
	Status    string `json:"status"`
}

type ActionRead struct {
	Raw   []byte
	Input EntryAction
	Valid bool
}

func telegramAccountEntryValidKeys(clientID string, signingKey string, encryptionKey string) bool {
	return authorizationHexID(clientID, 64) && authorizationClientKey(signingKey, time.Now().Unix()) && authorizationHexID(encryptionKey, 2368)
}

func telegramAccountEntryCurrent(service AccountEntries, entry EntryIdentity, now int64) bool {
	return entry.Info.AppID == "inbe" && entry.Info.NodeID == service.NodeID && entry.Info.Audience == service.Configuration.BaseURL && entry.Info.ExpiresAt > now && entry.Info.BotID > 0 && entry.Info.BotID == telegramInitBotID(service.Configuration.LumiBotToken)
}

func telegramAccountEntryGuard(service AccountEntries, writer http.ResponseWriter, request *http.Request) bool {
	fields := []string{"telegram-entry:", netutil.ClientAddressFromRequest(request)}
	if !transport.RequestRateAllow(service.Limiter, service.Counters, strings.Join(fields, ""), 120, time.Minute) {
		transport.WriteError(writer, 429, "Telegram entry rate limit exceeded")
		return false
	}
	return true
}

func telegramAccountEntryReadEntry(transaction *sql.Tx, ctx context.Context, entryID string) EntryIdentity {
	var entry EntryIdentity
	arguments := [1]any{entryID}
	destinations := [15]any{&entry.Info.EntryID, &entry.Info.Mode, &entry.Info.AppID, &entry.Info.NodeID, &entry.Info.Audience, &entry.Info.BotID, &entry.Info.Challenge, &entry.Info.ExpiresAt, &entry.TelegramID, &entry.AccountID, &entry.Status, &entry.ClientID, &entry.SigningKey, &entry.EncryptionKey, &entry.InitDigest}
	row := transaction.QueryRowContext(ctx, "SELECT entry_id,mode,app_id,node_id,audience,bot_id,challenge,expires_at,telegram_id,account_id,status,client_id,signing_key,encryption_key,init_digest FROM server_telegram_account_entries WHERE entry_id=?1", arguments[:1:1]...)
	if row.Scan(destinations[:15:15]...) != nil {
		entry.Status = "unavailable"
	}
	return entry
}

func telegramAccountEntryLockEntry(transaction *sql.Tx, ctx context.Context, entryID string) bool {
	arguments := []any{entryID}
	locked := dbutil.ExecTx(transaction, ctx, "UPDATE server_telegram_account_entries SET entry_id=entry_id WHERE entry_id=?1", arguments)
	if locked.Error != nil {
		return false
	}
	changed := dbutil.RowsAffected(locked.Value)
	return changed.Error == nil && changed.Value == 1
}

func telegramAccountEntryIssueTx(service AccountEntries, transaction *sql.Tx, ctx context.Context, mode string, telegramID int64, now int64) EntryIssue {
	var result EntryIssue
	botID := telegramInitBotID(service.Configuration.LumiBotToken)
	if (mode != "create" && mode != "restore" && mode != "connect") || telegramID <= 0 || telegramID > 4503599627370495 || botID <= 0 || !authorizationHexID(service.NodeID, 64) || service.Configuration.BaseURL == "" {
		result.Error = errTelegramEntryUnavailable
		return result
	}
	destination := &result.Info
	var challenge EntryChallenge
	challenge.EntryID = telegram.Nonce()
	challenge.Mode = mode
	challenge.AppID = "inbe"
	challenge.NodeID = service.NodeID
	challenge.Audience = service.Configuration.BaseURL
	challenge.BotID = botID
	challenge.Challenge = telegram.Nonce()
	challenge.ExpiresAt = now + 600
	(*destination) = challenge
	if !authorizationHexID(result.Info.EntryID, 32) || !authorizationHexID(result.Info.Challenge, 32) {
		result.Error = errTelegramEntryUnavailable
		return result
	}
	arguments := []any{result.Info.EntryID, mode, "inbe", service.NodeID, result.Info.Audience, botID, telegramID, result.Info.Challenge, result.Info.ExpiresAt}
	written := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_telegram_account_entries(entry_id,mode,app_id,node_id,audience,bot_id,telegram_id,challenge,expires_at) VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9)", arguments)
	result.Error = written.Error
	if result.Error == nil {
		changed := dbutil.RowsAffected(written.Value)
		result.Error = changed.Error
		if result.Error == nil && changed.Value != 1 {
			result.Error = errTelegramEntryUnavailable
		}
	}
	return result
}

func telegramAccountEntryEnvironment(service AccountEntries, writer http.ResponseWriter, request *http.Request) {
	if !telegramAccountEntryGuard(service, writer, request) {
		return
	}
	botID := telegramInitBotID(service.Configuration.LumiBotToken)
	if !authorizationHexID(service.NodeID, 64) || service.Configuration.BaseURL == "" || botID <= 0 {
		transport.WriteError(writer, 503, "Telegram environment unavailable")
		return
	}
	result := EntryEnvironment{AppID: "inbe", NodeID: service.NodeID, Audience: service.Configuration.BaseURL, BotID: botID, Environment: "production"}
	transport.WriteJSON(writer, 200, result)
}

func telegramAccountEntryIssue(service AccountEntries, ctx context.Context, mode string, telegramID int64) EntryIssue {
	var result EntryIssue
	opened := dbutil.Begin(service.Database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	result = telegramAccountEntryIssueTx(service, opened.Value, ctx, mode, telegramID, time.Now().Unix())
	if result.Error == nil {
		result.Error = opened.Value.Commit()
	}
	return result
}

func telegramAccountEntryCreate(service AccountEntries, ctx context.Context, telegramID int64) EntryMenu {
	var result EntryMenu
	opened := dbutil.Begin(service.Database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	now := time.Now().Unix()
	created := telegramAccountEntryIssueTx(service, opened.Value, ctx, "create", telegramID, now)
	if created.Error != nil {
		result.Error = created.Error
		return result
	}
	result.Create = created.Info
	restored := telegramAccountEntryIssueTx(service, opened.Value, ctx, "restore", telegramID, now)
	if restored.Error != nil {
		result.Error = restored.Error
		return result
	}
	result.Restore = restored.Info
	connected := telegramAccountEntryIssueTx(service, opened.Value, ctx, "connect", telegramID, now)
	if connected.Error != nil {
		result.Error = connected.Error
		return result
	}
	result.Connect = connected.Info
	result.Error = opened.Value.Commit()
	return result
}

func telegramAccountEntryVerifyMessageWithDomain(domain string, info EntryChallenge, input EntryVerify, initDigest string) string {
	fields := []string{domain, info.EntryID, info.Mode, info.AppID, info.NodeID, info.Audience, strconv.FormatInt(int64(info.BotID), 10), info.Challenge, strconv.FormatInt(int64(info.ExpiresAt), 10), input.ClientID, input.SigningKey, input.EncryptionKey, initDigest, ""}
	return strings.Join(fields, "\n")
}

func telegramAccountEntryVerifyMessage(info EntryChallenge, input EntryVerify, initDigest string) string {
	return telegramAccountEntryVerifyMessageWithDomain("mesh-telegram-entry-verify-v1", info, input, initDigest)
}

func telegramAccountEntryActionMessageWithDomain(domain string, info EntryChallenge, input EntryAction, action string) string {
	fields := []string{domain, action, info.EntryID, info.Mode, info.AppID, info.NodeID, info.Audience, strconv.FormatInt(int64(info.BotID), 10), info.Challenge, strconv.FormatInt(int64(info.ExpiresAt), 10), input.ClientID, input.SigningKey, input.EncryptionKey, strconv.FormatInt(int64(input.ExpiresAt), 10), input.Nonce, ""}
	return strings.Join(fields, "\n")
}

func telegramAccountEntryActionMessage(info EntryChallenge, input EntryAction, action string) string {
	return telegramAccountEntryActionMessageWithDomain("mesh-telegram-entry-action-v1", info, input, action)
}

func telegramAccountEntryBindMessageWithDomain(domain string, entry EntryIdentity, input EntryAction, accountID string) string {
	fields := []string{telegramAccountEntryActionMessageWithDomain(domain, entry.Info, input, "bind"), accountID, entry.InitDigest, ""}
	return strings.Join(fields, "\n")
}

func telegramAccountEntryBindMessage(entry EntryIdentity, input EntryAction, accountID string) string {
	return telegramAccountEntryBindMessageWithDomain("mesh-telegram-entry-action-v1", entry, input, accountID)
}

func telegramAccountEntryEntryInfo(service AccountEntries, writer http.ResponseWriter, request *http.Request) {
	if !telegramAccountEntryGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 1024)
	var input EntryID
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authorizationHexID(input.EntryID, 32) {
		transport.WriteError(writer, 400, "invalid Telegram entry")
		return
	}
	opened := dbutil.Begin(service.Database, request.Context(), nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	entry := telegramAccountEntryReadEntry(opened.Value, request.Context(), input.EntryID)
	if !telegramAccountEntryCurrent(service, entry, time.Now().Unix()) || entry.Status != "pending" && entry.Status != "verified" && entry.Status != "bound" {
		transport.WriteError(writer, 404, "Telegram entry unavailable")
		return
	}
	if opened.Value.Commit() != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transport.WriteJSON(writer, 200, entry.Info)
}

func telegramAccountEntryVerify(service AccountEntries, writer http.ResponseWriter, request *http.Request) {
	if !telegramAccountEntryGuard(service, writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 24576)
	var input EntryVerify
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !authorizationHexID(input.EntryID, 32) || !telegramAccountEntryValidKeys(input.ClientID, input.SigningKey, input.EncryptionKey) {
		transport.WriteError(writer, 400, "invalid Telegram entry proof")
		return
	}
	ctx := request.Context()
	now := time.Now().Unix()
	opened := dbutil.Begin(service.Database, ctx, nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	if !telegramAccountEntryLockEntry(transaction, ctx, input.EntryID) {
		transport.WriteError(writer, 404, "Telegram entry unavailable")
		return
	}
	entry := telegramAccountEntryReadEntry(transaction, ctx, input.EntryID)
	if !telegramAccountEntryCurrent(service, entry, now) || entry.Status != "pending" {
		transport.WriteError(writer, 409, "Telegram entry expired or already verified")
		return
	}
	verified := telegramInitValidate(input.InitData, service.Configuration.LumiBotToken, now)
	if !verified.Valid || verified.BotID != entry.Info.BotID || verified.UserID != entry.TelegramID || !sessionVerifyKeyProof(input.SigningKey,
		telegramAccountEntryVerifyMessage(entry.Info, input, verified.Digest),
		input.Proof) && (now > 1828655999 || !sessionVerifyKeyProof(input.SigningKey,
		telegramAccountEntryVerifyMessageWithDomain("daochi-telegram-entry-verify-v1", entry.Info, input, verified.Digest),
		input.Proof)) {
		transport.WriteError(writer, 401, "Telegram sender and delegate proof required")
		return
	}
	var historical int64 = 0
	digest := [1]any{verified.Digest}
	historicalDestination := [1]any{&historical}
	row := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM server_telegram_init_claims WHERE digest=?1", digest[:1:1]...)
	if row.Scan(historicalDestination[:1:1]...) != nil {
		transport.WriteError(writer, 503, "Telegram proof unavailable")
		return
	}
	if historical != 0 {
		transport.WriteError(writer, 409, "Telegram initData already claimed")
		return
	}
	cutoff := []any{now}
	pruned := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_telegram_init_replays WHERE expires_at<?1", cutoff)
	replay := []any{verified.Digest, verified.AuthDate + 300}
	claimed := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_telegram_init_replays(digest,expires_at) VALUES(?1,?2) ON CONFLICT(digest) DO NOTHING", replay)
	if pruned.Error != nil || claimed.Error != nil {
		transport.WriteError(writer, 503, "Telegram proof unavailable")
		return
	}
	changed := dbutil.RowsAffected(claimed.Value)
	if changed.Error != nil || changed.Value != 1 {
		transport.WriteError(writer, 409, "Telegram initData already claimed")
		return
	}
	account := ""
	sender := [1]any{verified.UserID}
	destinations := [1]any{&account}
	row = transaction.QueryRowContext(ctx, "SELECT account_id FROM server_lumi_telegram WHERE telegram_id=?1", sender[:1:1]...)
	scanned := row.Scan(destinations[:1:1]...)
	if scanned != nil && scanned != sql.ErrNoRows {
		transport.WriteError(writer, 503, "Telegram binding unavailable")
		return
	}
	arguments := []any{input.EntryID, account, input.ClientID, input.SigningKey, input.EncryptionKey, verified.Digest, now, entry.Info.ExpiresAt}
	written := dbutil.ExecTx(transaction, ctx, "UPDATE server_telegram_account_entries SET status='verified',account_id=?2,client_id=?3,signing_key=?4,encryption_key=?5,init_digest=?6,verified_at=?7 WHERE entry_id=?1 AND status='pending' AND expires_at=?8 AND expires_at>?7", arguments)
	if written.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	changed = dbutil.RowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 {
		transport.WriteError(writer, 409, "Telegram entry already verified")
		return
	}
	entry = telegramAccountEntryReadEntry(transaction, ctx, input.EntryID)
	if entry.Status != "verified" || (transaction.Commit() != nil) {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transport.WriteJSON(writer, 200, entry)
}

func telegramAccountEntryReadAction(writer http.ResponseWriter, request *http.Request) ActionRead {
	var result ActionRead
	read := transport.ReadJSON(writer, request, 12288)
	if read.Error != nil || (wire.DecodeStrictJSON(read.Value, &result.Input) != nil) || !authorizationHexID(result.Input.EntryID, 32) || !telegramAccountEntryValidKeys(result.Input.ClientID, result.Input.SigningKey, result.Input.EncryptionKey) {
		transport.WriteError(writer, 400, "invalid Telegram entry action")
		return result
	}
	result.Raw = read.Value
	result.Valid = true
	return result
}

func telegramAccountEntryMatches(entry EntryIdentity, input EntryAction) bool {
	return input.EntryID == entry.Info.EntryID && input.ClientID == entry.ClientID && input.SigningKey == entry.SigningKey && input.EncryptionKey == entry.EncryptionKey
}

func telegramAccountEntryFreshAction(entry EntryIdentity, input EntryAction, now int64) bool {
	return input.ExpiresAt > now && input.ExpiresAt <= now+60 && input.ExpiresAt <= entry.Info.ExpiresAt && authorizationHexID(input.Nonce, 32)
}

func telegramAccountEntryClaimAction(transaction *sql.Tx, ctx context.Context, input EntryAction, now int64) bool {
	cutoff := []any{now}
	pruned := dbutil.ExecTx(transaction, ctx, "DELETE FROM server_telegram_entry_nonces WHERE expires_at<?1", cutoff)
	if pruned.Error != nil {
		return false
	}
	arguments := []any{input.EntryID, input.Nonce, input.ExpiresAt}
	claimed := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_telegram_entry_nonces(entry_id,nonce,expires_at) VALUES(?1,?2,?3) ON CONFLICT(entry_id,nonce) DO NOTHING", arguments)
	if claimed.Error != nil {
		return false
	}
	changed := dbutil.RowsAffected(claimed.Value)
	return changed.Error == nil && changed.Value == 1
}

func telegramAccountEntryOwner(service AccountEntries, writer http.ResponseWriter, request *http.Request, raw []byte) string {
	account := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
	if account.Authentication.Error != nil || account.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, account.Authentication)
		return ""
	}
	header := signedTxReadHeader(request)
	if header.Authentication.Error != nil || header.Authentication.Status != 0 {
		authn.Respond(writer, service.Counters, header.Authentication)
		return ""
	}
	if header.Value.ProtocolVersion != 6 {
		transport.WriteError(writer, 400, "owner protocol v6 required")
		return ""
	}
	verified := signedTxVerify(service.Database, request.Context(), request, raw, header.Value, account.Value, "inbe", service.Verify, service.Replay)
	if verified.Error != nil || verified.Status != 0 {
		authn.Respond(writer, service.Counters, verified)
		return ""
	}
	return account.Value
}

func telegramAccountEntryStatus(service AccountEntries, writer http.ResponseWriter, request *http.Request) {
	if !telegramAccountEntryGuard(service, writer, request) {
		return
	}
	read := telegramAccountEntryReadAction(writer, request)
	if !read.Valid {
		return
	}
	input := read.Input
	ctx := request.Context()
	opened := dbutil.Begin(service.Database, ctx, nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Rollback)
	if !telegramAccountEntryLockEntry(opened.Value, ctx, input.EntryID) {
		transport.WriteError(writer, 404, "Telegram entry unavailable")
		return
	}
	entry := telegramAccountEntryReadEntry(opened.Value, ctx, input.EntryID)
	now := time.Now().Unix()
	if !telegramAccountEntryCurrent(service, entry, now) || !telegramAccountEntryMatches(entry, input) || !telegramAccountEntryFreshAction(entry, input, now) || !sessionVerifyKeyProof(entry.SigningKey, telegramAccountEntryActionMessage(entry.Info, input, "status"), input.Proof) && (now > 1828655999 || !sessionVerifyKeyProof(entry.SigningKey, telegramAccountEntryActionMessageWithDomain("daochi-telegram-entry-action-v1", entry.Info, input, "status"), input.Proof)) {
		transport.WriteError(writer, 401, "verified delegate proof required")
		return
	}
	if !telegramAccountEntryClaimAction(opened.Value, ctx, input, now) {
		transport.WriteError(writer, 409, "Telegram entry proof already used")
		return
	}
	if opened.Value.Commit() != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transport.WriteJSON(writer, 200, entry)
}

func telegramAccountEntryCancel(service AccountEntries, writer http.ResponseWriter, request *http.Request) {
	if !telegramAccountEntryGuard(service, writer, request) {
		return
	}
	read := telegramAccountEntryReadAction(writer, request)
	if !read.Valid {
		return
	}
	input := read.Input
	ctx := request.Context()
	now := time.Now().Unix()
	opened := dbutil.Begin(service.Database, ctx, nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	if !telegramAccountEntryLockEntry(transaction, ctx, input.EntryID) {
		transport.WriteError(writer, 404, "Telegram entry unavailable")
		return
	}
	entry := telegramAccountEntryReadEntry(transaction, ctx, input.EntryID)
	if !telegramAccountEntryCurrent(service, entry, now) || !telegramAccountEntryMatches(entry, input) || !telegramAccountEntryFreshAction(entry, input, now) || !sessionVerifyKeyProof(entry.SigningKey, telegramAccountEntryActionMessage(entry.Info, input, "cancel"), input.Proof) && (now > 1828655999 || !sessionVerifyKeyProof(entry.SigningKey, telegramAccountEntryActionMessageWithDomain("daochi-telegram-entry-action-v1", entry.Info, input, "cancel"), input.Proof)) {
		transport.WriteError(writer, 401, "verified delegate proof required")
		return
	}
	if !telegramAccountEntryClaimAction(transaction, ctx, input, now) {
		transport.WriteError(writer, 409, "Telegram entry proof already used")
		return
	}
	arguments := []any{input.EntryID, now}
	written := dbutil.ExecTx(transaction, ctx, "UPDATE server_telegram_account_entries SET status='cancelled' WHERE entry_id=?1 AND status IN ('verified','bound') AND expires_at>?2", arguments)
	if written.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	changed := dbutil.RowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 {
		transport.WriteError(writer, 409, "Telegram entry already finished")
		return
	}
	if transaction.Commit() != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transport.WriteJSON(writer, 200, true)
}

func telegramAccountEntryBind(service AccountEntries, writer http.ResponseWriter, request *http.Request) {
	if !telegramAccountEntryGuard(service, writer, request) {
		return
	}
	read := telegramAccountEntryReadAction(writer, request)
	if !read.Valid {
		return
	}
	input := read.Input
	account := telegramAccountEntryOwner(service, writer, request, read.Raw)
	if account == "" {
		return
	}
	ctx := request.Context()
	now := time.Now().Unix()
	opened := dbutil.Begin(service.Database, ctx, nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	if !telegramAccountEntryLockEntry(transaction, ctx, input.EntryID) {
		transport.WriteError(writer, 404, "Telegram entry unavailable")
		return
	}
	entry := telegramAccountEntryReadEntry(transaction, ctx, input.EntryID)
	if !telegramAccountEntryCurrent(service, entry, now) || entry.Status != "verified" {
		transport.WriteError(writer, 409, "Telegram entry expired or already bound")
		return
	}
	if !telegramAccountEntryMatches(entry, input) || !telegramAccountEntryFreshAction(entry, input, now) || !sessionVerifyKeyProof(entry.SigningKey, telegramAccountEntryBindMessage(entry, input, account), input.Proof) && (now > 1828655999 || !sessionVerifyKeyProof(entry.SigningKey, telegramAccountEntryBindMessageWithDomain("daochi-telegram-entry-action-v1", entry, input, account), input.Proof)) {
		transport.WriteError(writer, 401, "verified delegate binding proof required")
		return
	}
	if !telegramAccountEntryClaimAction(transaction, ctx, input, now) {
		transport.WriteError(writer, 409, "Telegram entry proof already used")
		return
	}
	if entry.AccountID != "" && entry.AccountID != account {
		transport.WriteError(writer, 409, "Telegram entry belongs to another account")
		return
	}
	arguments := [4]any{input.EntryID, account, entry.TelegramID, now}
	var conflicts int64 = 0
	destinations := [1]any{&conflicts}
	row := transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM server_lumi_telegram WHERE (account_id=?2 AND telegram_id<>?3) OR (telegram_id=?3 AND account_id<>?2)", arguments[:3:3]...)
	if row.Scan(destinations[:1:1]...) != nil {
		transport.WriteError(writer, 503, "Telegram binding unavailable")
		return
	}
	if conflicts != 0 {
		transport.WriteError(writer, 409, "conflicting Telegram account")
		return
	}
	bound := dbutil.ExecTx(transaction, ctx, "INSERT INTO server_lumi_telegram(account_id,telegram_id,linked_at) VALUES(?2,?3,?4) ON CONFLICT(account_id) DO UPDATE SET telegram_id=excluded.telegram_id WHERE server_lumi_telegram.telegram_id=excluded.telegram_id", arguments[:4:4])
	if bound.Error != nil {
		transport.WriteError(writer, 503, "Telegram binding unavailable")
		return
	}
	changed := dbutil.RowsAffected(bound.Value)
	if changed.Error != nil || changed.Value != 1 {
		transport.WriteError(writer, 409, "conflicting Telegram account")
		return
	}
	written := dbutil.ExecTx(transaction, ctx, "UPDATE server_telegram_account_entries SET status='bound',account_id=?2,bound_at=?4 WHERE entry_id=?1 AND status='verified' AND expires_at>?4 AND (account_id='' OR account_id=?2)", arguments[:4:4])
	if written.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	changed = dbutil.RowsAffected(written.Value)
	if changed.Error != nil || changed.Value != 1 {
		transport.WriteError(writer, 409, "Telegram entry already bound")
		return
	}
	entry = telegramAccountEntryReadEntry(transaction, ctx, input.EntryID)
	if entry.Status != "bound" || (transaction.Commit() != nil) {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transport.WriteJSON(writer, 200, entry)
}

func telegramAccountEntryClaimTx(transaction *sql.Tx, ctx context.Context, entryID string, account string, botID int64, userID int64, clientID string, signingKey string, encryptionKey string, nodeID string, audience string, now int64) bool {
	if !authorizationHexID(entryID, 32) || !authorizationHexID(account, 64) || !authorizationHexID(nodeID, 64) || audience == "" || botID <= 0 || userID <= 0 || now <= 0 || !telegramAccountEntryValidKeys(clientID, signingKey, encryptionKey) {
		return false
	}
	arguments := []any{entryID, account, botID, userID, clientID, signingKey, encryptionKey, nodeID, audience, now, "inbe"}
	written := dbutil.ExecTx(transaction, ctx, "UPDATE server_telegram_account_entries SET status='consumed',consumed_at=?10 WHERE entry_id=?1 AND account_id=?2 AND bot_id=?3 AND telegram_id=?4 AND client_id=?5 AND signing_key=?6 AND encryption_key=?7 AND node_id=?8 AND audience=?9 AND expires_at>?10 AND app_id=?11 AND status IN ('verified','bound') AND init_digest<>'' AND EXISTS(SELECT 1 FROM server_lumi_telegram WHERE account_id=?2 AND telegram_id=?4)", arguments)
	if written.Error != nil {
		return false
	}
	changed := dbutil.RowsAffected(written.Value)
	return changed.Error == nil && changed.Value == 1
}

func telegramAccountEntryRendezvous(service AccountEntries, writer http.ResponseWriter, request *http.Request) {
	if !telegramAccountEntryGuard(service, writer, request) {
		return
	}
	read := telegramAccountEntryReadAction(writer, request)
	if !read.Valid {
		return
	}
	input := read.Input
	ctx := request.Context()
	opened := dbutil.Begin(service.Database, ctx, nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "Telegram entry unavailable")
		return
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	if !telegramAccountEntryLockEntry(transaction, ctx, input.EntryID) {
		transport.WriteError(writer, 404, "Telegram entry unavailable")
		return
	}
	entry := telegramAccountEntryReadEntry(transaction, ctx, input.EntryID)
	now := time.Now().Unix()
	if !telegramAccountEntryCurrent(service, entry, now) || !telegramAccountEntryMatches(entry, input) || !telegramAccountEntryFreshAction(entry, input, now) || (entry.Status != "verified" && entry.Status != "bound") || !sessionVerifyKeyProof(entry.SigningKey, telegramAccountEntryActionMessage(entry.Info, input, "request"), input.Proof) && (now > 1828655999 || !sessionVerifyKeyProof(entry.SigningKey, telegramAccountEntryActionMessageWithDomain("daochi-telegram-entry-action-v1", entry.Info, input, "request"), input.Proof)) {
		transport.WriteError(writer, 401, "verified delegate proof required")
		return
	}
	if !telegramAccountEntryClaimAction(transaction, ctx, input, now) {
		transport.WriteError(writer, 409, "Telegram entry proof already used")
		return
	}
	account := ""
	sender := [1]any{entry.TelegramID}
	destination := [1]any{&account}
	row := transaction.QueryRowContext(ctx, "SELECT account_id FROM server_lumi_telegram WHERE telegram_id=?1", sender[:1:1]...)
	scanned := row.Scan(destination[:1:1]...)
	if scanned != nil && scanned != sql.ErrNoRows {
		transport.WriteError(writer, 503, "Telegram binding unavailable")
		return
	}
	if entry.AccountID != "" && entry.AccountID != account {
		transport.WriteError(writer, 409, "Telegram account changed")
		return
	}
	if account != "" && entry.AccountID == "" {
		binding := []any{entry.Info.EntryID, account}
		updated := dbutil.ExecTx(transaction, ctx, "UPDATE server_telegram_account_entries SET account_id=?2 WHERE entry_id=?1 AND account_id='' AND status='verified'", binding)
		if updated.Error != nil {
			transport.WriteError(writer, 503, "Telegram binding unavailable")
			return
		}
		changed := dbutil.RowsAffected(updated.Value)
		if changed.Error != nil || changed.Value != 1 {
			transport.WriteError(writer, 409, "Telegram account changed")
			return
		}
	}
	var result EntryRendezvous
	arguments := [5]any{account, entry.Info.BotID, entry.TelegramID, service.NodeID, now}
	destinations := [7]any{&result.RequestID, &result.AppID, &result.NodeID, &result.Audience, &result.ExpiresAt, &result.Challenge, &result.Status}
	row = transaction.QueryRowContext(ctx, "SELECT request_id,app_id,node_id,audience,expires_at,claim_nonce,status FROM server_authorization_requests WHERE account_id=?1 AND bot_id=?2 AND telegram_id=?3 AND node_id=?4 AND app_id='inbe' AND status='pending' AND expires_at>?5 ORDER BY expires_at DESC,request_id LIMIT 1", arguments[:5:5]...)
	scanned = row.Scan(destinations[:7:7]...)
	if scanned != nil && scanned != sql.ErrNoRows {
		transport.WriteError(writer, 503, "Owner request unavailable")
		return
	}
	if scanned == nil && result.Audience != service.Configuration.BaseURL {
		transport.WriteError(writer, 409, "Owner request belongs to another node")
		return
	}
	if transaction.Commit() != nil {
		transport.WriteError(writer, 503, "Owner request unavailable")
		return
	}
	if scanned == sql.ErrNoRows {
		transport.WriteJSON(writer, 202, true)
		return
	}
	transport.WriteJSON(writer, 200, result)
}

func telegramAccountEntrySchemaSQL() string {
	return `CREATE TABLE IF NOT EXISTS server_telegram_account_entries (
    entry_id TEXT PRIMARY KEY,
    mode TEXT NOT NULL,
    app_id TEXT NOT NULL,
    node_id TEXT NOT NULL,
    audience TEXT NOT NULL,
    bot_id INTEGER NOT NULL,
    telegram_id INTEGER NOT NULL,
    challenge TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    account_id TEXT NOT NULL DEFAULT '',
    client_id TEXT NOT NULL DEFAULT '',
    signing_key TEXT NOT NULL DEFAULT '',
    encryption_key TEXT NOT NULL DEFAULT '',
    init_digest TEXT NOT NULL DEFAULT '',
    verified_at INTEGER NOT NULL DEFAULT 0,
    bound_at INTEGER NOT NULL DEFAULT 0,
    consumed_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS server_telegram_account_entries_expiry
ON server_telegram_account_entries(expires_at);
CREATE TABLE IF NOT EXISTS server_telegram_init_replays (
    digest TEXT PRIMARY KEY,
    expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS server_telegram_entry_nonces (
    entry_id TEXT NOT NULL REFERENCES server_telegram_account_entries(entry_id) ON DELETE CASCADE,
    nonce TEXT NOT NULL,
    expires_at INTEGER NOT NULL,
    PRIMARY KEY(entry_id,nonce)
);
`
}
