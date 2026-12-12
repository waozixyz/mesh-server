package main

import (
	"strings"
)

type AccountUnlock struct {
	Product   string `json:"product"`
	ReceiptId string `json:"receipt_id"`
	CreatedAt int64  `json:"created_at"`
}

type UnlockProduct struct {
	Product           string `json:"product"`
	PriceUnits        int64  `json:"price_units"`
	RegularPriceUnits int64  `json:"regular_price_units"`
	TrialUntil        int64  `json:"trial_until"`
}

type UnlockResult struct {
	Product    string `json:"product"`
	Unlocked   bool   `json:"unlocked"`
	PriceUnits int64  `json:"price_units"`
	Balance    int64  `json:"balance"`
	ReceiptId  string `json:"receipt_id"`
	Error      Error  `json:"-"`
}

type UnlocksResult struct {
	Unlocks  []AccountUnlock `json:"unlocks"`
	Products []UnlockProduct `json:"products"`
	Error    Error           `json:"-"`
}

type UnlockPrices struct {
	Products []UnlockProduct `json:"products"`
}

type UnlockOwnedResult struct {
	Value bool
	Error Error
}

type unlockOffer struct {
	Product string
	AppId   string
	Units   int64
}

var TaiChi = "inbe.practice.taichi"
var ShoveyIsland = "shovey.island"

const IslandRegularUnits = 85000000
const IslandSaleUnits = 51000000
const TrialDiscountPercent = 40

var Catalog [2]string = [2]string{"inbe.practice.taichi", "shovey.island"}

func unlockFind(product string) unlockOffer {
	var result unlockOffer
	if product == "inbe.practice.taichi" {
		result.Product = "inbe.practice.taichi"
		result.AppId = "inbe"
		result.Units = 100000000
	}
	if product == "shovey.island" {
		result.Product = "shovey.island"
		result.AppId = "shovey"
		result.Units = 85000000
	}
	return result
}

func unlockSettledTx(transaction *SQLTransaction, context Context, account string, product string, receiptID string) UnlockResult {
	var result UnlockResult
	result.Product = product
	receipt := tokenLedgerByIDTx(transaction, context, receiptID)
	result.Error = receipt.Error
	if result.Error != nil {
		return result
	}
	if !receipt.Found {
		result.Error = errorsNew("unlock receipt missing")
		return result
	}
	offer := unlockFind(product)
	value := receipt.Value
	legacyIsland := product == "shovey.island" && value.AppID == "entity"
	if value.AccountID != account || (value.AppID != offer.AppId && !legacyIsland) || value.AssetID != "waozi:token" || value.EventType != "debit" || value.SourceType != "unlock" || value.SourceRef != product || value.AmountDelta >= 0 || product == "shovey.island" && value.AmountDelta != -85000000 && value.AmountDelta != -51000000 {
		result.Error = errorsNew("invalid unlock receipt")
		return result
	}
	balance := tokenLedgerBalanceTx(transaction, context, account, "waozi:token")
	result.Error = balance.Error
	if result.Error != nil {
		return result
	}
	result.Unlocked = true
	result.PriceUnits = 0 - receipt.Value.AmountDelta
	result.Balance = balance.Value
	result.ReceiptId = receiptID
	return result
}

func unlockRegularPrice(product string) int64 {
	offer := unlockFind(product)
	return offer.Units
}

func unlockPrice(product string, now int64, trialUntil int64) int64 {
	regular := unlockRegularPrice(product)
	if product != "shovey.island" && now < trialUntil {
		return (regular * 60) / 100
	}
	return regular
}

func unlockIslandSaleUntil(start int64) int64 {
	if start <= 0 {
		return 0
	}
	return timeUnix(timeUTC(timeFromUnix(start, 0)).AddDate(0, 6, 0))
}

func unlockProductPrice(product string, now int64, trialUntil int64, islandStart int64) int64 {
	if product == "shovey.island" {
		if islandStart > 0 && now >= islandStart && now < unlockIslandSaleUntil(islandStart) {
			return 51000000
		}
		return 85000000
	}
	return unlockPrice(product, now, trialUntil)
}

func unlockProducts(now int64, trialUntil int64) []UnlockProduct {
	return unlockProductsAt(now, trialUntil, 0)
}

func unlockProductsAt(now int64, trialUntil int64, islandStart int64) []UnlockProduct {
	result := make([]UnlockProduct, 0)
	for it_index := int64(0); it_index < 2; it_index++ {
		name := Catalog[it_index]
		var item UnlockProduct
		item.Product = name
		item.PriceUnits = unlockProductPrice(name, now, trialUntil, islandStart)
		item.RegularPriceUnits = unlockRegularPrice(name)
		if name != "shovey.island" && now < trialUntil {
			item.TrialUntil = trialUntil
		}
		result = append(result, item)
	}
	return result
}

func unlockOwned(database *Database, context Context, account string, product string) UnlockOwnedResult {
	var result UnlockOwnedResult
	receiptID := ""
	arguments := [2]any{account, product}
	destinations := [1]any{&receiptID}
	result.Error = sqlScanRow(sqlQueryRow(database, context, "SELECT receipt_id FROM account_unlocks WHERE account_id=?1 AND product=?2", arguments[:2:2]),
		destinations[:1:1])
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
		return result
	}
	result.Value = result.Error == nil
	return result
}

func unlockList(database *Database, context Context, account string, now int64, trialUntil int64) UnlocksResult {
	var result UnlocksResult
	result.Unlocks = make([]AccountUnlock, 0)
	result.Products = unlockProducts(now, trialUntil)
	arguments := []any{account}
	queried := sqlQuery(database, context, "SELECT product,receipt_id,created_at FROM account_unlocks WHERE account_id=?1 ORDER BY created_at,product", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	for sqlNext(queried.Value) {
		var item AccountUnlock
		destinations := []any{&item.Product, &item.ReceiptId, &item.CreatedAt}
		result.Error = sqlScanRows(queried.Value, destinations)
		if result.Error != nil {
			cleanup_return_0 := result
			sqlCloseRows(queried.Value)
			return cleanup_return_0
		}
		result.Unlocks = append(result.Unlocks, item)
	}
	result.Error = sqlRowsError(queried.Value)
	cleanup_return_1 := result
	sqlCloseRows(queried.Value)
	return cleanup_return_1
}

func unlockUnlock(database *Database, context Context, signer PrivateKey, account string, product string, now int64, trialUntil int64) UnlockResult {
	return unlockConfirmed(database, context, signer, account, product, now, trialUntil, 0, 0)
}

func unlockConfirmed(database *Database, context Context, signer PrivateKey, account string, product string, now int64, trialUntil int64, islandStart int64, expectedUnits int64) UnlockResult {
	var result UnlockResult
	result.Product = product
	offer := unlockFind(product)
	if offer.Units <= 0 {
		result.Error = errorsNew("unknown product")
		return result
	}
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	receiptID := ""
	arguments := [2]any{account, product}
	destinations := [1]any{&receiptID}
	existing := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT receipt_id FROM account_unlocks WHERE account_id=?1 AND product=?2", arguments[:2:2]),
		destinations[:1:1])
	if existing == nil {
		return unlockSettledTx(transaction, context, account, product, receiptID)
	}
	if !errorsIs(existing, sqlNoRows()) {
		result.Error = existing
		return result
	}
	keyParts := []string{"unlock:", product}
	key := strings.Join(keyParts, "")
	paidArguments := []any{account, offer.AppId, key}
	paid := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT receipt_id FROM token_spend_nonces WHERE account_id=?1 AND app_id=?2 AND idempotency_key=?3", paidArguments),
		destinations[:1:1])
	if product == "shovey.island" && errorsIs(paid, sqlNoRows()) {
		legacyArguments := []any{account, "entity", key}
		paid = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT receipt_id FROM token_spend_nonces WHERE account_id=?1 AND app_id=?2 AND idempotency_key=?3", legacyArguments),
			destinations[:1:1])
	}
	if paid != nil && !errorsIs(paid, sqlNoRows()) {
		result.Error = paid
		return result
	}
	if paid != nil {
		price := unlockProductPrice(product, now, trialUntil, islandStart)
		if product == "shovey.island" && (expectedUnits <= 0 || expectedUnits != price) {
			result.Error = errorsNew("price changed; confirm a fresh quote")
			return result
		}
		var event TokenEventInput
		event.AccountID = account
		event.AppID = offer.AppId
		event.EventType = "debit"
		event.AmountDelta = 0 - price
		event.SourceType = "unlock"
		event.SourceRef = product
		debit := tokenLedgerSpendTx(transaction, context, signer, event, key, errorsNew("Dew issuer unavailable"))
		result.Error = debit.Error
		if result.Error != nil {
			return result
		}
		receiptID = debit.Value.ReceiptID
	}
	saveArguments := []any{account, product, receiptID, now}
	saved := sqlExecTx(transaction, context, "INSERT INTO account_unlocks(account_id,product,receipt_id,created_at) VALUES(?1,?2,?3,?4)", saveArguments)
	result.Error = saved.Error
	if result.Error != nil {
		return result
	}
	result = unlockSettledTx(transaction, context, account, product, receiptID)
	if result.Error == nil {
		result.Error = sqlCommit(transaction)
	}
	return result
}
