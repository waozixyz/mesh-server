package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/protocol"
	"mesh/internal/schema"
	"mesh/internal/wire"
)

type referralClaimResult struct {
	Status           string `json:"status"`
	ReferrerId       string `json:"referrer_id"`
	AcceptedAt       string `json:"accepted_at"`
	WelcomeUnits     int64  `json:"welcome_units"`
	WelcomeReceiptId string `json:"welcome_receipt_id"`
	Error            error  `json:"-"`
}

type CodeResult struct {
	Code      string `json:"code"`
	InviteUrl string `json:"invite_url"`
	Error     error  `json:"-"`
}

type MeResult struct {
	Status             string `json:"status"`
	Authority          string `json:"authority"`
	AccountId          string `json:"account_id"`
	Code               string `json:"code"`
	InviteUrl          string `json:"invite_url"`
	ReferrerId         string `json:"referrer_id"`
	AcceptedAt         string `json:"accepted_at"`
	WelcomeReceiptId   string `json:"welcome_receipt_id"`
	AcceptedCount      int64  `json:"accepted_count"`
	EarnedUnits        int64  `json:"earned_units"`
	ReversedUnits      int64  `json:"reversed_units"`
	PendingOffsetUnits int64  `json:"pending_offset_units"`
	Error              error  `json:"-"`
}

type Accepted struct {
	AccountId   string `json:"account_id"`
	DisplayName string `json:"display_name"`
	Alias       string `json:"alias"`
	AcceptedAt  string `json:"accepted_at"`
	Cursor      int64  `json:"cursor"`
}

type AcceptedResult struct {
	Accepted   []Accepted `json:"accepted"`
	NextCursor string     `json:"next_cursor"`
	Error      error      `json:"-"`
}

var Authority = "https://api.waozi.xyz"
var WelcomeUnits int64 = 20000000

func referralNow() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05Z07:00")
}

func referralLock(transaction *sql.Tx, ctx context.Context) error {
	return dbutil.ExecTx(transaction, ctx, "UPDATE referral_state SET backfill_seq=backfill_seq WHERE id=1", nil).Error
}

func referralActiveCode(transaction *sql.Tx, ctx context.Context, account string) CodeResult {
	var result CodeResult
	arguments := [1]any{account}
	destinations := [1]any{&result.Code}
	result.Error = transaction.QueryRowContext(ctx, "SELECT code FROM referral_codes WHERE account_id=?1 AND revoked_at=''", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		generated := protocol.ResourceIdNew()
		result.Error = generated.Error
		if result.Error != nil {
			return result
		}
		result.Code = generated.Value
		values := []any{result.Code, account, referralNow()}
		result.Error = dbutil.ExecTx(transaction, ctx, "INSERT INTO referral_codes(code,account_id,created_at) VALUES(?1,?2,?3)", values).Error
	}
	result.InviteUrl = referralInviteURL(result.Code)
	return result
}

func referralNormalizeCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

func referralInviteURL(code string) string {
	parts := []string{"https://dew.waozi.xyz/invite/", code}
	return strings.Join(parts, "")
}

func referralCode(database *sql.DB, ctx context.Context, account string, requestID string) CodeResult {
	var result CodeResult
	begun := dbutil.Begin(database, ctx, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	result.Error = referralLock(transaction, ctx)
	if result.Error != nil {
		return result
	}
	if requestID != "" {
		arguments := [2]any{account, requestID}
		destinations := [1]any{&result.Code}
		result.Error = transaction.QueryRowContext(ctx, "SELECT code FROM referral_rotations WHERE account_id=?1 AND request_id=?2", arguments[:2:2]...).Scan(destinations[:1:1]...)
		if result.Error == nil {
			result.InviteUrl = referralInviteURL(result.Code)
			result.Error = transaction.Commit()
			return result
		}
		if !errors.Is(result.Error,
			sql.ErrNoRows) {
			return result
		}
		revoked := []any{account, referralNow()}
		result.Error = dbutil.ExecTx(transaction, ctx, "UPDATE referral_codes SET revoked_at=?2 WHERE account_id=?1 AND revoked_at=''", revoked).Error
		if result.Error != nil {
			return result
		}
	}
	result = referralActiveCode(transaction, ctx, account)
	if result.Error != nil {
		return result
	}
	if requestID != "" {
		values := []any{account, requestID, result.Code}
		result.Error = dbutil.ExecTx(transaction, ctx, "INSERT INTO referral_rotations(account_id,request_id,code) VALUES(?1,?2,?3)", values).Error
		if result.Error != nil {
			return result
		}
	}
	result.Error = transaction.Commit()
	return result
}

func referralClaim(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, account string, code string, requestID string, app string) referralClaimResult {
	var result referralClaimResult
	code = referralNormalizeCode(code)
	if !wire.ValidUserID(account) || !wire.ValidClientID(requestID) || len(code) != 32 || app != "" && !wire.ValidNamespace(app) {
		result.Error = errors.New("invalid_request")
		return result
	}
	begun := dbutil.Begin(database, ctx, nil)
	result.Error = begun.Error
	if result.Error != nil {
		return result
	}
	transaction := begun.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	result.Error = referralLock(transaction, ctx)
	if result.Error != nil {
		return result
	}
	existingCode := ""
	existingRequest := ""
	arguments := [1]any{account}
	destinations := [5]any{&result.ReferrerId, &result.AcceptedAt, &result.WelcomeReceiptId, &existingCode, &existingRequest}
	result.Error = transaction.QueryRowContext(ctx, "SELECT referrer_id,accepted_at,welcome_receipt_id,code,request_id FROM referral_claims WHERE account_id=?1", arguments[:1:1]...).Scan(destinations[:5:5]...)
	if result.Error == nil {
		if code != existingCode {
			result.Error = errors.New("already_bound")
			if existingRequest == requestID {
				result.Error = errors.New("request_conflict")
			}
			return result
		}
		result.Status = "already_bound"
		result.WelcomeUnits = WelcomeUnits
		result.Error = transaction.Commit()
		return result
	}
	if !errors.Is(result.Error,
		sql.ErrNoRows) {
		return result
	}
	var accountCount int64 = 0
	accountDestinations := [1]any{&accountCount}
	result.Error = transaction.QueryRowContext(ctx, "SELECT COUNT(*) FROM server_users WHERE user_id_hash=?1", arguments[:1:1]...).Scan(accountDestinations[:1:1]...)
	if result.Error != nil {
		return result
	}
	if accountCount != 1 {
		result.Error = errors.New("invalid_request")
		return result
	}
	codeArguments := [1]any{code}
	revoked := ""
	codeDestinations := [2]any{&result.ReferrerId, &revoked}
	result.Error = transaction.QueryRowContext(ctx, "SELECT c.account_id,c.revoked_at FROM referral_codes c JOIN server_users u ON u.user_id_hash=c.account_id WHERE c.code=?1", codeArguments[:1:1]...).Scan(codeDestinations[:2:2]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = errors.New("invalid_code")
	}
	if result.Error != nil {
		return result
	}
	if revoked != "" {
		result.Error = errors.New("revoked_code")
		return result
	}
	if result.ReferrerId == account {
		result.Error = errors.New("self_referral")
		return result
	}
	ancestry := [2]any{result.ReferrerId, account}
	var cycle int64 = 0
	cycleResult := [1]any{&cycle}
	result.Error = transaction.QueryRowContext(ctx, schema.ReferralSchemaWouldCycleSQL(), ancestry[:2:2]...).Scan(cycleResult[:1:1]...)
	if result.Error != nil {
		return result
	}
	if cycle != 0 {
		result.Error = errors.New("referral_cycle")
		return result
	}
	var event ledger.TokenEventInput
	event.AccountID = account
	event.EventType = "credit"
	event.AmountDelta = WelcomeUnits
	event.SourceType = "referral_welcome"
	event.SourceRef = account
	credit := tokenLedgerCreditPaymentTx(transaction, ctx, signer, "referral_welcome", account, event, errors.New("unavailable"))
	result.Error = credit.Error
	if result.Error != nil {
		return result
	}
	result.AcceptedAt = referralNow()
	result.WelcomeReceiptId = credit.Value.ReceiptID
	result.WelcomeUnits = WelcomeUnits
	values := []any{account, result.ReferrerId, code, requestID, app, result.AcceptedAt, credit.Value.ReceiptID, credit.Value.LedgerSeq}
	result.Error = dbutil.ExecTx(transaction, ctx, "INSERT INTO referral_claims(account_id,referrer_id,code,request_id,source_app_id,accepted_at,welcome_receipt_id,welcome_seq) VALUES(?1,?2,?3,?4,?5,?6,?7,?8)", values).Error
	if result.Error != nil {
		return result
	}
	result.Status = "bound"
	result.Error = transaction.Commit()
	return result
}

func referralMe(database *sql.DB, ctx context.Context, account string) MeResult {
	var result MeResult
	code := referralCode(database, ctx, account, "")
	result.Error = code.Error
	if result.Error != nil {
		return result
	}
	result.Status = "ok"
	result.Authority = "https://api.waozi.xyz"
	result.AccountId = account
	result.Code = code.Code
	result.InviteUrl = code.InviteUrl
	arguments := [1]any{account}
	destinations := [3]any{&result.ReferrerId, &result.AcceptedAt, &result.WelcomeReceiptId}
	result.Error = database.QueryRowContext(ctx, "SELECT referrer_id,accepted_at,welcome_receipt_id FROM referral_claims WHERE account_id=?1", arguments[:1:1]...).Scan(destinations[:3:3]...)
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
	}
	if result.Error != nil {
		return result
	}
	countDestinations := [1]any{&result.AcceptedCount}
	result.Error = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM referral_claims WHERE referrer_id=?1", arguments[:1:1]...).Scan(countDestinations[:1:1]...)
	if result.Error != nil {
		return result
	}
	earnings := [3]any{&result.EarnedUnits, &result.ReversedUnits, &result.PendingOffsetUnits}
	result.Error = database.QueryRowContext(ctx, "SELECT COALESCE(SUM(issued_units),0),COALESCE(SUM(reversed_units),0),COALESCE(SUM(MAX(0,issued_units-reversed_units-target_units)),0) FROM referral_commissions WHERE referrer_id=?1", arguments[:1:1]...).Scan(earnings[:3:3]...)
	return result
}

func referralListAccepted(database *sql.DB, ctx context.Context, account string, cursor int64, limit int64) AcceptedResult {
	var result AcceptedResult
	result.Accepted = make([]Accepted, 0)
	if cursor < 0 || limit < 1 || limit > 100 {
		result.Error = errors.New("invalid_request")
		return result
	}
	arguments := []any{account, cursor, limit + 1}
	queried := dbutil.Query(database, ctx, "SELECT c.account_id,COALESCE(u.alias,''),c.accepted_at,c.seq FROM referral_claims c LEFT JOIN server_users u ON u.user_id_hash=c.account_id WHERE c.referrer_id=?1 AND c.seq>?2 ORDER BY c.seq LIMIT ?3", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	for rows.Next() {
		var item Accepted
		destinations := []any{&item.AccountId, &item.Alias, &item.AcceptedAt, &item.Cursor}
		result.Error = rows.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		if int64(len(result.Accepted)) == limit {
			result.NextCursor = strconv.FormatInt(int64((result.Accepted[(int64(len(result.Accepted)) - 1)]).Cursor), 10)
			return result
		}
		item.DisplayName = item.Alias
		if item.DisplayName == "" {
			item.DisplayName = item.AccountId
		}
		result.Accepted = append(result.Accepted, item)
	}
	result.Error = rows.Err()
	return result
}
