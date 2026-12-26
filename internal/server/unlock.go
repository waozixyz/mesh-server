package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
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
	Error      error  `json:"-"`
}

type UnlocksResult struct {
	StarSpends     map[string]int64 `json:"star_spends"`
	PurchasedStars int64            `json:"purchased_stars"`
	Unlocks        []AccountUnlock  `json:"unlocks"`
	Products       []UnlockProduct  `json:"products"`
	Error          error            `json:"-"`
}

type UnlockPrices struct {
	Products []UnlockProduct `json:"products"`
}

type UnlockOwnedResult struct {
	Value bool
	Error error
}

type unlockOffer struct {
	Product string
	AppId   string
	Units   int64
	Stars   int64
}

var TaiChi = "inbe.practice.taichi"
var ShoveyIsland = "shovey.island"

const IslandRegularUnits = 85000000
const IslandSaleUnits = 51000000
const TrialDiscountPercent = 40

const ember = "practice.ember"

var Catalog = [...]unlockOffer{
	{Product: TaiChi, AppId: "inbe", Units: 100 * UnitsPerDew},
	{Product: ShoveyIsland, AppId: "shovey", Units: IslandRegularUnits},
	{Product: ember, AppId: "inbe", Units: 40 * UnitsPerDew},
	{Product: "practice.stars.40", AppId: "inbe", Units: 20 * UnitsPerDew, Stars: 40},
	{Product: "practice.stars.110", AppId: "inbe", Units: 50 * UnitsPerDew, Stars: 110},
	{Product: "practice.stars.240", AppId: "inbe", Units: 100 * UnitsPerDew, Stars: 240},
}

func unlockFind(product string) unlockOffer {
	for _, offer := range Catalog {
		if offer.Product == product {
			return offer
		}
	}
	return unlockOffer{}
}

func unlockSettledTx(transaction *sql.Tx, ctx context.Context, account string, product string, receiptID string) UnlockResult {
	var result UnlockResult
	result.Product = product
	receipt := tokenLedgerByIDTx(transaction, ctx, receiptID)
	result.Error = receipt.Error
	if result.Error != nil {
		return result
	}
	if !receipt.Found {
		result.Error = errors.New("unlock receipt missing")
		return result
	}
	offer := unlockFind(product)
	value := receipt.Value
	legacyIsland := product == "shovey.island" && value.AppID == "entity"
	if value.AccountID != account || (value.AppID != offer.AppId && !legacyIsland) || value.AssetID != "waozi:token" || value.EventType != "debit" || value.SourceType != "unlock" || value.SourceRef != product || value.AmountDelta >= 0 || product == "shovey.island" && value.AmountDelta != -85000000 && value.AmountDelta != -51000000 {
		result.Error = errors.New("invalid unlock receipt")
		return result
	}
	balance := tokenLedgerBalanceTx(transaction, ctx, account, "waozi:token")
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
	if product == TaiChi && now < trialUntil {
		return (regular * 60) / 100
	}
	return regular
}

func unlockIslandSaleUntil(start int64) int64 {
	if start <= 0 {
		return 0
	}
	return time.Unix(start, 0).UTC().AddDate(0, 6, 0).Unix()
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
	for _, offer := range Catalog {
		name := offer.Product
		var item UnlockProduct
		item.Product = name
		item.PriceUnits = unlockProductPrice(name, now, trialUntil, islandStart)
		item.RegularPriceUnits = unlockRegularPrice(name)
		if name == TaiChi && now < trialUntil {
			item.TrialUntil = trialUntil
		}
		result = append(result, item)
	}
	return result
}

func unlockOwned(database *sql.DB, ctx context.Context, account string, product string) UnlockOwnedResult {
	var result UnlockOwnedResult
	receiptID := ""
	arguments := [2]any{account, product}
	destinations := [1]any{&receiptID}
	result.Error = database.QueryRowContext(ctx, "SELECT receipt_id FROM account_unlocks WHERE account_id=?1 AND product=?2", arguments[:2:2]...).Scan(destinations[:1:1]...)
	if errors.Is(result.Error, sql.ErrNoRows) {
		result.Error = nil
		return result
	}
	result.Value = result.Error == nil
	return result
}

func unlockList(database *sql.DB, ctx context.Context, account string, now int64, trialUntil int64) UnlocksResult {
	var result UnlocksResult
	result.Unlocks = make([]AccountUnlock, 0)
	result.Products = unlockProducts(now, trialUntil)
	// Keep the pack total, spends and permanent unlocks on one snapshot.
	opened := dbutil.Begin(database, ctx, nil)
	if opened.Error != nil {
		result.Error = opened.Error
		return result
	}
	tx := opened.Value
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	result.StarSpends, result.Error = starSpends(ctx, tx, account)
	if result.Error != nil {
		return result
	}
	result.PurchasedStars, result.Error = purchasedStars(ctx, tx, account)
	if result.Error != nil {
		return result
	}
	arguments := []any{account}
	queried := dbutil.QueryTx(tx, ctx, "SELECT product,receipt_id,created_at FROM account_unlocks WHERE account_id=?1 ORDER BY created_at,product", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	for queried.Value.Next() {
		var item AccountUnlock
		destinations := []any{&item.Product, &item.ReceiptId, &item.CreatedAt}
		result.Error = queried.Value.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		result.Unlocks = append(result.Unlocks, item)
	}
	result.Error = queried.Value.Err()
	return result
}

func unlock(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, account string, product string, now int64, trialUntil int64) UnlockResult {
	return unlockConfirmed(database, ctx, signer, account, product, now, trialUntil, 0, 0)
}

func unlockConfirmed(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, account string, product string, now int64, trialUntil int64, islandStart int64, expectedUnits int64) UnlockResult {
	var result UnlockResult
	result.Product = product
	offer := unlockFind(product)
	if offer.Units <= 0 || offer.Stars != 0 {
		result.Error = errors.New("unknown product")
		return result
	}
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	receiptID := ""
	arguments := [2]any{account, product}
	destinations := [1]any{&receiptID}
	existing := transaction.QueryRowContext(ctx, "SELECT receipt_id FROM account_unlocks WHERE account_id=?1 AND product=?2", arguments[:2:2]...).Scan(destinations[:1:1]...)
	if existing == nil {
		return unlockSettledTx(transaction, ctx, account, product, receiptID)
	}
	if !errors.Is(existing, sql.ErrNoRows) {
		result.Error = existing
		return result
	}
	keyParts := []string{"unlock:", product}
	key := strings.Join(keyParts, "")
	paidArguments := []any{account, offer.AppId, key}
	paid := transaction.QueryRowContext(ctx, "SELECT receipt_id FROM token_spend_nonces WHERE account_id=?1 AND app_id=?2 AND idempotency_key=?3", paidArguments...).Scan(destinations[:1:1]...)
	if product == "shovey.island" && errors.Is(paid, sql.ErrNoRows) {
		legacyArguments := []any{account, "entity", key}
		paid = transaction.QueryRowContext(ctx, "SELECT receipt_id FROM token_spend_nonces WHERE account_id=?1 AND app_id=?2 AND idempotency_key=?3", legacyArguments...).Scan(destinations[:1:1]...)
	}
	if paid != nil && !errors.Is(paid, sql.ErrNoRows) {
		result.Error = paid
		return result
	}
	if paid != nil {
		price := unlockProductPrice(product, now, trialUntil, islandStart)
		if (product == ShoveyIsland || product == ember) && (expectedUnits <= 0 || expectedUnits != price) {
			result.Error = errors.New("price changed; confirm a fresh quote")
			return result
		}
		var event ledger.TokenEventInput
		event.AccountID = account
		event.AppID = offer.AppId
		event.EventType = "debit"
		event.AmountDelta = 0 - price
		event.SourceType = "unlock"
		event.SourceRef = product
		debit := tokenLedgerSpendTx(transaction, ctx, signer, event, key, errDewIssuerUnavailable)
		result.Error = debit.Error
		if result.Error != nil {
			return result
		}
		receiptID = debit.Value.ReceiptID
	}
	saveArguments := []any{account, product, receiptID, now}
	saved := dbutil.ExecTx(transaction, ctx, "INSERT INTO account_unlocks(account_id,product,receipt_id,created_at) VALUES(?1,?2,?3,?4)", saveArguments)
	result.Error = saved.Error
	if result.Error != nil {
		return result
	}
	result = unlockSettledTx(transaction, ctx, account, product, receiptID)
	if result.Error == nil {
		result.Error = transaction.Commit()
	}
	return result
}
