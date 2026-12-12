package main

import (
	"strings"
)

type RewardResult struct {
	Account  string
	Units    int64
	Balance  int64
	Credited bool
	Place    int64
	Error    Error
}

type SettleResult struct {
	Accounts int64
	Units    int64
	Error    Error
}

type PlaceResult struct {
	Value int64
	Error Error
}

type PaidPlace struct {
	Account string
	Units   int64
	Early   bool
}

type PaidPlacesResult struct {
	Value []PaidPlace
	Error Error
}

type PaymentResult struct {
	Found bool
	Units int64
	Place int64
	Error Error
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

func tokenRewardCountPlacesTx(transaction *SQLTransaction, context Context, reward string) PlaceResult {
	var result PlaceResult
	arguments := [2]any{"reward-v1", tokenRewardPaymentPrefix(reward)}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, `SELECT COUNT(*) FROM token_processed_payments
WHERE provider=?1 AND substr(provider_payment_id,1,length(?2))=?2
`, arguments[:2:2]),
		destinations[:1:1])
	return result
}

func tokenRewardPaidTx(transaction *SQLTransaction, context Context, reward string, paymentID string) PaymentResult {
	var result PaymentResult
	arguments := [3]any{"reward-v1", paymentID, tokenRewardPaymentPrefix(reward)}
	destinations := [2]any{&result.Units, &result.Place}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, `SELECT paid.amount,
 (SELECT COUNT(*) FROM token_processed_payments AS earlier
  WHERE earlier.provider=paid.provider
  AND substr(earlier.provider_payment_id,1,length(?3))=?3
  AND earlier.rowid<=paid.rowid)
FROM token_processed_payments AS paid
WHERE paid.provider=?1 AND paid.provider_payment_id=?2
`, arguments[:3:3]),
		destinations[:2:2])
	if result.Error == nil {
		result.Found = true
		return result
	}
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
	}
	return result
}

func tokenRewardPaidPlacesTx(transaction *SQLTransaction, context Context, reward string, limit int64, before string) PaidPlacesResult {
	var result PaidPlacesResult
	arguments := [4]any{"reward-v1", tokenRewardPaymentPrefix(reward), limit, before}
	queried := sqlQueryTx(transaction, context, `SELECT account_id,amount,created_at<?4 FROM token_processed_payments
WHERE provider=?1 AND substr(provider_payment_id,1,length(?2))=?2
ORDER BY rowid
LIMIT ?3
`, arguments[:4:4])
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	for sqlNext(queried.Value) {
		var item PaidPlace
		destinations := []any{&item.Account, &item.Units, &item.Early}
		result.Error = sqlScanRows(queried.Value, destinations)
		if result.Error != nil {
			cleanup_return_0 := result
			sqlCloseRows(queried.Value)
			return cleanup_return_0
		}
		result.Value = append(result.Value, item)
	}
	result.Error = sqlRowsError(queried.Value)
	cleanup_return_1 := result
	sqlCloseRows(queried.Value)
	return cleanup_return_1
}

func tokenRewardRewardEvent(account string, reward string, units int64) TokenEventInput {
	var event TokenEventInput
	event.AccountID = account
	event.EventType = "credit"
	event.AmountDelta = units
	event.SourceType = "reward"
	event.SourceRef = reward
	return event
}

func tokenRewardGive(database *Database, context Context, signer PrivateKey, reward string, reference string, units int64) RewardResult {
	var result RewardResult
	result.Units = units
	if !identityValidNamespace(reward) || units <= 0 {
		result.Error = errorsNew("invalid reward")
		return result
	}
	found := accountLookupResolve(database, context, reference)
	result.Error = found.Error
	if result.Error != nil {
		return result
	}
	if !found.Found {
		result.Error = errorsNew("unknown account")
		return result
	}
	result.Account = found.Value
	credited := tokenLedgerCreditPayment(database, context, signer, "reward-v1", tokenRewardPaymentID(reward, result.Account), tokenRewardRewardEvent(result.Account, reward, units), errorsNew("Dew issuer unavailable"))
	result.Error = credited.Error
	if result.Error != nil {
		return result
	}
	result.Credited = credited.Created
	balance := tokenLedgerBalance(database, context, result.Account, "waozi:token")
	result.Error = balance.Error
	result.Balance = balance.Value
	return result
}

func tokenRewardGiveByPlace(database *Database, context Context, signer PrivateKey, reward string, reference string, places []int64, units []int64) RewardResult {
	var result RewardResult
	if !identityValidNamespace(reward) || !tokenRewardValidPlaces(places, units) {
		result.Error = errorsNew("invalid reward")
		return result
	}
	found := accountLookupResolve(database, context, reference)
	result.Error = found.Error
	if result.Error != nil {
		return result
	}
	if !found.Found {
		result.Error = errorsNew("unknown account")
		return result
	}
	result.Account = found.Value
	paymentID := tokenRewardPaymentID(reward, result.Account)
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	paid := tokenRewardPaidTx(transaction, context, reward, paymentID)
	result.Error = paid.Error
	if result.Error != nil {
		return result
	}
	if paid.Found {
		result.Units = paid.Units
		result.Place = paid.Place
	} else {
		earlier := tokenRewardCountPlacesTx(transaction, context, reward)
		result.Error = earlier.Error
		if result.Error != nil {
			return result
		}
		result.Place = earlier.Value + 1
		result.Units = tokenRewardPlaceUnits(result.Place, places, units)
	}
	credited := tokenLedgerCreditPaymentTx(transaction, context, signer, "reward-v1", paymentID, tokenRewardRewardEvent(result.Account, reward, result.Units), errorsNew("Dew issuer unavailable"))
	result.Error = credited.Error
	if result.Error != nil {
		return result
	}
	result.Credited = credited.Created
	balance := tokenLedgerBalanceTx(transaction, context, result.Account, "waozi:token")
	result.Error = balance.Error
	if result.Error != nil {
		return result
	}
	result.Balance = balance.Value
	result.Error = sqlCommit(transaction)
	return result
}

func tokenRewardNextPlaceUnits(database *Database, context Context, reward string, places []int64, units []int64) PlaceResult {
	var result PlaceResult
	if !tokenRewardValidPlaces(places, units) {
		result.Error = errorsNew("invalid reward")
		return result
	}
	var earlier int64 = 0
	arguments := [2]any{"reward-v1", tokenRewardPaymentPrefix(reward)}
	destinations := [1]any{&earlier}
	result.Error = sqlScanRow(sqlQueryRow(database, context, `SELECT COUNT(*) FROM token_processed_payments
WHERE provider=?1 AND substr(provider_payment_id,1,length(?2))=?2
`, arguments[:2:2]),
		destinations[:1:1])
	if result.Error == nil {
		result.Value = tokenRewardPlaceUnits(earlier+1, places, units)
	}
	return result
}

func tokenRewardSettlePlaces(database *Database, context Context, signer PrivateKey, reward string, places []int64, units []int64, worth int64, before string) SettleResult {
	var result SettleResult
	if !identityValidNamespace(reward) || !tokenRewardValidPlaces(places, units) || worth <= 0 {
		result.Error = errorsNew("invalid reward")
		return result
	}
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	paid := tokenRewardPaidPlacesTx(transaction, context, reward, places[(int64(len(places))-1)], before)
	result.Error = paid.Error
	if result.Error != nil {
		return result
	}
	topUpParts := []string{reward, ".place"}
	topUp := strings.Join(topUpParts, "")
	{
		var range_first_19 int64 = 0
		range_last_19 := int64(len(paid.Value)) - 1
		index := range_first_19
		for index <= range_last_19 {
			item := paid.Value[index]
			due := tokenRewardPlaceUnits(index+1, places, units)
			if !item.Early || item.Units >= due || due <= worth {
				if index == range_last_19 {
					break
				}
				index++
				continue
			}
			credited := tokenLedgerCreditPaymentTx(transaction, context, signer, "reward-v1", tokenRewardPaymentID(topUp, item.Account), tokenRewardRewardEvent(item.Account, reward, due-worth), errorsNew("Dew issuer unavailable"))
			result.Error = credited.Error
			if result.Error != nil {
				return result
			}
			if credited.Created {
				result.Accounts++
				result.Units += (due - worth)
			}
			if index == range_last_19 {
				break
			}
			index++
		}
	}
	result.Error = sqlCommit(transaction)
	return result
}
