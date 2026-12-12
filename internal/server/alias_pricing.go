package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strings"

	"mesh/internal/catalog"
	"mesh/internal/date"
	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/protocol"
	"mesh/internal/wire"
)

type AliasQuote struct {
	Alias         string `json:"alias"`
	Enabled       bool   `json:"enabled"`
	Available     bool   `json:"available"`
	Owned         bool   `json:"owned"`
	Premium       bool   `json:"premium"`
	Category      string `json:"category"`
	PriceUnits    int64  `json:"price_units"`
	UnitsPerDew   int64  `json:"units_per_dew"`
	MinimumLength int64  `json:"minimum_length"`
	MaximumLength int64  `json:"maximum_length"`
	Error         error  `json:"-"`
}

type AliasClaimResult struct {
	Alias      string `json:"alias"`
	PriceUnits int64  `json:"price_units"`
	ReceiptId  string `json:"receipt_id,omitempty"`
	Error      error  `json:"-"`
}

func aliasPricingPrice(database *sql.DB, ctx context.Context, account string, alias string, enabled bool) AliasQuote {
	var result AliasQuote
	result.Alias = alias
	result.Enabled = enabled
	result.UnitsPerDew = 1000000
	result.MinimumLength = 4
	result.MaximumLength = 32
	owner := ""
	arguments := [1]any{alias}
	destinations := [1]any{&owner}
	result.Error = database.QueryRowContext(ctx, "SELECT user_id_hash FROM server_users WHERE alias=?1 COLLATE NOCASE", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		result.Available = true
	} else if result.Error != nil {
		return result
	} else {
		result.Owned = owner == account
	}
	if alias == "" || (!wire.ValidAccountAlias(alias) && !result.Owned) {
		result.Error = errors.New("invalid alias")
		return result
	}
	result.Category = "standard"
	if enabled {
		offer := catalog.AliasCatalogFind(alias)
		result.Category = offer.Category
		result.Premium = offer.Units > 0
		if !result.Owned {
			result.PriceUnits = offer.Units
		}
	}
	return result
}

func aliasPricingClaim(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, account string, alias string, enabled bool, confirmedUnits int64, requestID string) AliasClaimResult {
	var result AliasClaimResult
	result.Alias = alias
	if requestID != "" && !wire.ValidID(requestID, 8, 128) {
		result.Error = errors.New("invalid request_id")
		return result
	}
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	current := ""
	arguments := [1]any{account}
	destinations := [1]any{&current}
	result.Error = transaction.QueryRowContext(ctx, "SELECT COALESCE(alias,'') FROM server_users WHERE user_id_hash=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = errors.New("sync account not found")
	}
	if result.Error != nil {
		return result
	}
	keyParts := []string{"username:", requestID}
	key := strings.Join(keyParts, "")
	if requestID != "" {
		receiptID := ""
		paidArguments := [2]any{account, key}
		paidDestinations := [1]any{&receiptID}
		paid := transaction.QueryRowContext(ctx, "SELECT receipt_id FROM token_spend_nonces WHERE account_id=?1 AND app_id='entity' AND idempotency_key=?2", paidArguments[:2:2]...).Scan(paidDestinations[:1:1]...)
		if paid == nil {
			receipt := tokenLedgerByIDTx(transaction, ctx, receiptID)
			result.Error = receipt.Error
			if result.Error != nil {
				return result
			}
			if !receipt.Found || receipt.Value.SourceType != "username" || receipt.Value.SourceRef != alias || receipt.Value.AmountDelta != (0-confirmedUnits) {
				result.Error = errors.New("request_id reused for a different claim")
				return result
			}
			if protocol.AccountAliasNormalizeAccountAlias(current) != alias {
				result.Error = errors.New("claim already completed; alias changed")
				return result
			}
			result.PriceUnits = 0 - receipt.Value.AmountDelta
			result.ReceiptId = receiptID
			return result
		}
		if !errors.Is(paid, sql.ErrNoRows) {
			result.Error = paid
			return result
		}
	}
	if current != "" && protocol.AccountAliasNormalizeAccountAlias(current) == alias {
		return result
	}
	if !wire.ValidAccountAlias(alias) {
		result.Error = errors.New("invalid alias")
		return result
	}
	owner := ""
	ownerArguments := [1]any{alias}
	ownerDestinations := [1]any{&owner}
	taken := transaction.QueryRowContext(ctx, "SELECT user_id_hash FROM server_users WHERE alias=?1 COLLATE NOCASE", ownerArguments[:1:1]...).Scan(ownerDestinations[:1:1]...)
	if taken == nil {
		result.Error = errors.New("alias unavailable")
		return result
	}
	if !errors.Is(taken, sql.ErrNoRows) {
		result.Error = taken
		return result
	}
	if enabled {
		offer := catalog.AliasCatalogFind(alias)
		result.PriceUnits = offer.Units
	}
	if result.PriceUnits > 0 && (requestID == "" || confirmedUnits == 0) {
		result.Error = errors.New("premium alias requires explicit purchase at the quoted price")
		return result
	}
	if confirmedUnits != result.PriceUnits {
		result.Error = errors.New("alias price changed; request a new quote")
		return result
	}
	if result.PriceUnits > 0 && len(signer) != 64 {
		result.Error = errDewIssuerUnavailable
		return result
	}
	updateArguments := []any{account, alias, date.CanonicalNow()}
	updated := dbutil.ExecTx(transaction, ctx, "UPDATE server_users SET alias=?2,last_seen_at=?3 WHERE user_id_hash=?1", updateArguments)
	result.Error = updated.Error
	if result.Error != nil {
		if strings.Contains(result.Error.Error(), "UNIQUE") {
			result.Error = errors.New("alias unavailable")
		}
		return result
	}
	if result.PriceUnits > 0 {
		var event ledger.TokenEventInput
		event.AccountID = account
		event.AppID = "entity"
		event.EventType = "debit"
		event.AmountDelta = 0 - result.PriceUnits
		event.SourceType = "username"
		event.SourceRef = alias
		debit := tokenLedgerSpendTx(transaction, ctx, signer, event, key, errDewIssuerUnavailable)
		result.Error = debit.Error
		if result.Error != nil {
			return result
		}
		result.ReceiptId = debit.Value.ReceiptID
	}
	result.Error = transaction.Commit()
	return result
}

func aliasPricingStatus(err error) int {
	message := err.Error()
	if message == "invalid alias" || message == "invalid request_id" {
		return 400
	}
	if message == "sync account not found" {
		return 404
	}
	if message == "insufficient balance" || message == "premium alias requires explicit purchase at the quoted price" {
		return 402
	}
	if message == "alias unavailable" || message == "request_id reused for a different claim" || message == "claim already completed; alias changed" || message == "alias price changed; request a new quote" {
		return 409
	}
	return 503
}
