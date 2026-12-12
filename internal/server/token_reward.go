package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strings"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/wire"
)

type RewardResult struct {
	Account  string
	Units    int64
	Balance  int64
	Credited bool
	Place    int64
	Error    error
}

type SettleResult struct {
	Accounts int64
	Units    int64
	Error    error
}

type PlaceResult struct {
	Value int64
	Error error
}

type PaidPlace struct {
	Account string
	Units   int64
	Early   bool
}

type PaidPlacesResult struct {
	Value []PaidPlace
	Error error
}

type PaymentResult struct {
	Found bool
	Units int64
	Place int64
	Error error
}

var RewardProvider = "reward-v1"
var CountPlacesSQL = `SELECT COUNT(*) FROM token_processed_payments
WHERE provider=?1 AND substr(provider_payment_id,1,length(?2))=?2
`
var PaidPlacesSQL = `SELECT account_id,amount,created_at<?4 FROM token_processed_payments
WHERE provider=?1 AND substr(provider_payment_id,1,length(?2))=?2
ORDER BY rowid
LIMIT ?3
`

func tokenRewardPaymentID(reward string, account string) string {
	parts := []string{reward, ":", account}
	return strings.Join(parts, "")
}

func tokenRewardPaymentPrefix(reward string) string {
	parts := []string{reward, ":"}
	return strings.Join(parts, "")
}

func tokenRewardValidPlaces(places []int64, units []int64) bool {
	if len(places) == 0 || int64(len(units)) != int64(len(places))+1 {
		return false
	}
	var previous int64 = 0
	for _, place := range places {
		if place <= previous {
			return false
		}
		previous = place
	}
	for _, value := range units {
		if value <= 0 {
			return false
		}
	}
	return true
}

func tokenRewardPlaceUnits(place int64, places []int64, units []int64) int64 {
	for index := int64(0); index < int64(len(places)); index++ {
		if place <= places[index] {
			return units[index]
		}
	}
	return units[(int64(len(units)) - 1)]
}

func tokenRewardCountPlacesTx(transaction *sql.Tx, ctx context.Context, reward string) PlaceResult {
	var result PlaceResult
	arguments := [2]any{"reward-v1", tokenRewardPaymentPrefix(reward)}
	destinations := [1]any{&result.Value}
	result.Error = transaction.QueryRowContext(ctx, `SELECT COUNT(*) FROM token_processed_payments
WHERE provider=?1 AND substr(provider_payment_id,1,length(?2))=?2
`, arguments[:2:2]...).Scan(destinations[:1:1]...)
	return result
}

func tokenRewardPaidTx(transaction *sql.Tx, ctx context.Context, reward string, paymentID string) PaymentResult {
	var result PaymentResult
	arguments := [3]any{"reward-v1", paymentID, tokenRewardPaymentPrefix(reward)}
	destinations := [2]any{&result.Units, &result.Place}
	result.Error = transaction.QueryRowContext(ctx, `SELECT paid.amount,
 (SELECT COUNT(*) FROM token_processed_payments AS earlier
  WHERE earlier.provider=paid.provider
  AND substr(earlier.provider_payment_id,1,length(?3))=?3
  AND earlier.rowid<=paid.rowid)
FROM token_processed_payments AS paid
WHERE paid.provider=?1 AND paid.provider_payment_id=?2
`, arguments[:3:3]...).Scan(destinations[:2:2]...)
	if result.Error == nil {
		result.Found = true
		return result
	}
	if errors.Is(result.Error,
		sql.ErrNoRows) {
		result.Error = nil
	}
	return result
}

func tokenRewardPaidPlacesTx(transaction *sql.Tx, ctx context.Context, reward string, limit int64, before string) PaidPlacesResult {
	var result PaidPlacesResult
	arguments := [4]any{"reward-v1", tokenRewardPaymentPrefix(reward), limit, before}
	queried := dbutil.QueryTx(transaction, ctx, `SELECT account_id,amount,created_at<?4 FROM token_processed_payments
WHERE provider=?1 AND substr(provider_payment_id,1,length(?2))=?2
ORDER BY rowid
LIMIT ?3
`, arguments[:4:4])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	for queried.Value.Next() {
		var item PaidPlace
		destinations := []any{&item.Account, &item.Units, &item.Early}
		result.Error = queried.Value.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		result.Value = append(result.Value, item)
	}
	result.Error = queried.Value.Err()
	return result
}

func tokenRewardRewardEvent(account string, reward string, units int64) ledger.TokenEventInput {
	var event ledger.TokenEventInput
	event.AccountID = account
	event.EventType = "credit"
	event.AmountDelta = units
	event.SourceType = "reward"
	event.SourceRef = reward
	return event
}

func tokenRewardGive(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, reward string, reference string, units int64) RewardResult {
	var result RewardResult
	result.Units = units
	if !wire.ValidNamespace(reward) || units <= 0 {
		result.Error = errors.New("invalid reward")
		return result
	}
	found := accountLookupResolve(database, ctx, reference)
	result.Error = found.Error
	if result.Error != nil {
		return result
	}
	if !found.Found {
		result.Error = errors.New("unknown account")
		return result
	}
	result.Account = found.Value
	credited := tokenLedgerCreditPayment(database, ctx, signer, "reward-v1", tokenRewardPaymentID(reward, result.Account), tokenRewardRewardEvent(result.Account, reward, units), errDewIssuerUnavailable)
	result.Error = credited.Error
	if result.Error != nil {
		return result
	}
	result.Credited = credited.Created
	balance := tokenLedgerBalance(database, ctx, result.Account, "waozi:token")
	result.Error = balance.Error
	result.Balance = balance.Value
	return result
}

func tokenRewardGiveByPlace(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, reward string, reference string, places []int64, units []int64) RewardResult {
	var result RewardResult
	if !wire.ValidNamespace(reward) || !tokenRewardValidPlaces(places, units) {
		result.Error = errors.New("invalid reward")
		return result
	}
	found := accountLookupResolve(database, ctx, reference)
	result.Error = found.Error
	if result.Error != nil {
		return result
	}
	if !found.Found {
		result.Error = errors.New("unknown account")
		return result
	}
	result.Account = found.Value
	paymentID := tokenRewardPaymentID(reward, result.Account)
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	paid := tokenRewardPaidTx(transaction, ctx, reward, paymentID)
	result.Error = paid.Error
	if result.Error != nil {
		return result
	}
	if paid.Found {
		result.Units = paid.Units
		result.Place = paid.Place
	} else {
		earlier := tokenRewardCountPlacesTx(transaction, ctx, reward)
		result.Error = earlier.Error
		if result.Error != nil {
			return result
		}
		result.Place = earlier.Value + 1
		result.Units = tokenRewardPlaceUnits(result.Place, places, units)
	}
	credited := tokenLedgerCreditPaymentTx(transaction, ctx, signer, "reward-v1", paymentID, tokenRewardRewardEvent(result.Account, reward, result.Units), errDewIssuerUnavailable)
	result.Error = credited.Error
	if result.Error != nil {
		return result
	}
	result.Credited = credited.Created
	balance := tokenLedgerBalanceTx(transaction, ctx, result.Account, "waozi:token")
	result.Error = balance.Error
	if result.Error != nil {
		return result
	}
	result.Balance = balance.Value
	result.Error = transaction.Commit()
	return result
}

func tokenRewardNextPlaceUnits(database *sql.DB, ctx context.Context, reward string, places []int64, units []int64) PlaceResult {
	var result PlaceResult
	if !tokenRewardValidPlaces(places, units) {
		result.Error = errors.New("invalid reward")
		return result
	}
	var earlier int64 = 0
	arguments := [2]any{"reward-v1", tokenRewardPaymentPrefix(reward)}
	destinations := [1]any{&earlier}
	result.Error = database.QueryRowContext(ctx, `SELECT COUNT(*) FROM token_processed_payments
WHERE provider=?1 AND substr(provider_payment_id,1,length(?2))=?2
`, arguments[:2:2]...).Scan(destinations[:1:1]...)
	if result.Error == nil {
		result.Value = tokenRewardPlaceUnits(earlier+1, places, units)
	}
	return result
}

func tokenRewardSettlePlaces(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, reward string, places []int64, units []int64, worth int64, before string) SettleResult {
	var result SettleResult
	if !wire.ValidNamespace(reward) || !tokenRewardValidPlaces(places, units) || worth <= 0 {
		result.Error = errors.New("invalid reward")
		return result
	}
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	paid := tokenRewardPaidPlacesTx(transaction, ctx, reward, places[(int64(len(places))-1)], before)
	result.Error = paid.Error
	if result.Error != nil {
		return result
	}
	topUpParts := []string{reward, ".place"}
	topUp := strings.Join(topUpParts, "")
	{
		for index := range int64(len(paid.Value)) {
			item := paid.Value[index]
			due := tokenRewardPlaceUnits(index+1, places, units)
			if !item.Early || item.Units >= due || due <= worth {
				continue
			}
			credited := tokenLedgerCreditPaymentTx(transaction, ctx, signer, "reward-v1", tokenRewardPaymentID(topUp, item.Account), tokenRewardRewardEvent(item.Account, reward, due-worth), errDewIssuerUnavailable)
			result.Error = credited.Error
			if result.Error != nil {
				return result
			}
			if credited.Created {
				result.Accounts++
				result.Units += (due - worth)
			}
		}
	}
	result.Error = transaction.Commit()
	return result
}
