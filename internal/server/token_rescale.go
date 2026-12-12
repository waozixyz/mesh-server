package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/wire"
)

type RescaleResult struct {
	Factor      int64
	Accounts    int64
	UnitsBefore int64
	UnitsAfter  int64
	Intents     int64
	Deposits    int64
	Applied     bool
	Error       error
}

type RescaleBalance struct {
	Account string
	Units   int64
}

type tokenRescaleBalancesResult struct {
	Value []RescaleBalance
	Error error
}

type ProductsResult struct {
	Value string
	Error error
}

const MaximumUnits = 9223372036854775807
const MaximumNameLength = 64

var NamePrefix = "rescale-"

func tokenRescaleValidName(name string) bool {
	rest := wire.TrimPrefix(name, "rescale-")
	if int64(len(rest)) == int64(len(name)) || len(rest) == 0 || len(name) > 64 {
		return false
	}
	for offsetIndex := int64(0); offsetIndex < int64(len(rest)); offsetIndex++ {
		octet := rest[offsetIndex]
		lower := octet >= 97 && octet <= 122
		digit := octet >= 48 && octet <= 57
		hyphen := octet == 45
		if !lower && !digit && !hyphen {
			return false
		}
	}
	return true
}

func tokenRescaleValidProductID(id string) bool {
	if len(id) == 0 || len(id) > 64 {
		return false
	}
	for index := int64(0); index < int64(len(id)); index++ {
		octet := id[index]
		lower := octet >= 97 && octet <= 122
		digit := octet >= 48 && octet <= 57
		separator := octet == 95 || octet == 46
		if !lower && !digit && (!separator || index == 0) {
			return false
		}
	}
	return true
}

func tokenRescaleProductIDs(raw string) map[string]bool {
	result := make(map[string]bool)
	for _, item := range strings.Split(raw, ",") {
		parts := strings.Split(wire.TrimSpace(item), ":")
		if len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
			continue
		}
		units := authn.TokenParseInteger(parts[1])
		if units.IsOk && units.Value > 0 {
			result[parts[0]] = true
		}
	}
	return result
}

func tokenRescaleTotalTx(transaction *sql.Tx, ctx context.Context) tokenLedgerBalanceResult {
	var result tokenLedgerBalanceResult
	arguments := [1]any{"waozi:token"}
	destinations := [1]any{&result.Value}
	result.Error = transaction.QueryRowContext(ctx, "SELECT COALESCE(SUM(amount_delta),0) FROM token_ledger WHERE asset_id=?1", arguments[:1:1]...).Scan(destinations[:1:1]...)
	return result
}

func tokenRescaleBalancesTx(transaction *sql.Tx, ctx context.Context) tokenRescaleBalancesResult {
	var result tokenRescaleBalancesResult
	arguments := []any{"waozi:token"}
	queried := dbutil.QueryTx(transaction, ctx, "SELECT account_id,SUM(amount_delta) FROM token_ledger WHERE asset_id=?1 GROUP BY account_id HAVING SUM(amount_delta)>0 ORDER BY account_id", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	defer dbutil.IgnoreCleanupError(queried.Value.Close)
	for queried.Value.Next() {
		var item RescaleBalance
		destinations := []any{&item.Account, &item.Units}
		result.Error = queried.Value.Scan(destinations...)
		if result.Error != nil {
			return result
		}
		result.Value = append(result.Value, item)
	}
	result.Error = queried.Value.Err()
	return result
}

func tokenRescaleOverflowTx(transaction *sql.Tx, ctx context.Context, query string, arguments []any) error {
	var count int64 = 0
	destinations := [1]any{&count}
	err := transaction.QueryRowContext(ctx, query, arguments...).Scan(destinations[:1:1]...)
	if err != nil {
		return err
	}
	if count > 0 {
		return errors.New("rescale overflow")
	}
	return nil
}

func tokenRescaleScaleTx(transaction *sql.Tx, ctx context.Context, query string, arguments []any) dbutil.AffectedRowsResult {
	var result dbutil.AffectedRowsResult
	written := dbutil.ExecTx(transaction, ctx, query, arguments)
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	return dbutil.RowsAffected(written.Value)
}

func tokenRescaleScaleProducts(raw string, factor int64) ProductsResult {
	var result ProductsResult
	items := strings.Split(raw, ",")
	{
		for index := range int64(len(items)) {
			parts := strings.Split(wire.TrimSpace(items[index]), ":")
			if len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
				continue
			}
			units := authn.TokenParseInteger(parts[1])
			if !units.IsOk || units.Value <= 0 {
				continue
			}
			if units.Value > int64(9223372036854775807)/factor {
				result.Error = errors.New("rescale overflow")
				return result
			}
			parts[1] = fmt.Sprint(int64(units.Value * factor))
			items[index] = strings.Join(parts, ":")
		}
	}
	result.Value = strings.Join(items, ",")
	return result
}

func tokenRescaleAddProducts(raw string, wanted string, rateAtomic int64, rateTokens int64) ProductsResult {
	var result ProductsResult
	result.Value = raw
	selling := tokenRescaleProductIDs(raw)
	for _, item := range strings.Split(wanted, ",") {
		trimmed := wire.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		parts := strings.Split(trimmed, ":")
		if len(parts) != 2 || !tokenRescaleValidProductID(parts[0]) {
			result.Error = errors.New("each Dew product is id:Dew")
			return result
		}
		dew := authn.TokenParseInteger(parts[1])
		if !dew.IsOk || dew.Value <= 0 || dew.Value > 9223372036854 {
			result.Error = errors.New("each Dew product is id:Dew")
			return result
		}
		if selling[parts[0]] {
			continue
		}
		units := dew.Value * 1000000
		price := moneroWalletAtomicAmount(units, rateAtomic, rateTokens)
		if price.Error != nil {
			result.Error = price.Error
			return result
		}
		var product [3]string
		product[0] = parts[0]
		product[1] = fmt.Sprint(int64(units))
		product[2] = fmt.Sprint(int64(price.Value))
		var added [2]string
		added[0] = result.Value
		added[1] = strings.Join(product[:3:3], ":")
		if result.Value == "" {
			result.Value = added[1]
		} else {
			result.Value = strings.Join(added[:2:2], ",")
		}
		if selling == nil {
			selling = make(map[string]bool)
		}
		selling[parts[0]] = true
	}
	return result
}

func tokenRescaleApply(database *sql.DB, ctx context.Context, signer ed25519.PrivateKey, name string, factor int64) RescaleResult {
	var result RescaleResult
	result.Factor = factor
	if !tokenRescaleValidName(name) {
		result.Error = errors.New("rescale name must be rescale- and lowercase letters, digits or hyphens")
		return result
	}
	if factor < 2 {
		result.Error = errors.New("rescale factor must be at least 2")
		return result
	}
	opened := dbutil.Begin(database, ctx, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer dbutil.IgnoreCleanupError(transaction.Rollback)
	var previous RescaleResult
	markerArguments := [1]any{name}
	markerDestinations := [6]any{&previous.Factor, &previous.Accounts, &previous.UnitsBefore, &previous.UnitsAfter, &previous.Intents, &previous.Deposits}
	marker := transaction.QueryRowContext(ctx, "SELECT factor,accounts,units_before,units_after,intents,deposits FROM token_rescales WHERE provider=?1", markerArguments[:1:1]...).Scan(markerDestinations[:6:6]...)
	if marker == nil {
		if previous.Factor != factor {
			result.Error = fmt.Errorf("this rescale already applied factor %d", int64(previous.Factor))
			return result
		}
		return previous
	}
	if !errors.Is(marker, sql.ErrNoRows) {
		result.Error = marker
		return result
	}
	before := tokenRescaleTotalTx(transaction, ctx)
	result.Error = before.Error
	if result.Error != nil {
		return result
	}
	result.UnitsBefore = before.Value
	balances := tokenRescaleBalancesTx(transaction, ctx)
	result.Error = balances.Error
	if result.Error != nil {
		return result
	}
	for _, balance := range balances.Value {
		if balance.Units > int64(9223372036854775807)/factor {
			result.Error = errors.New("rescale overflow")
			return result
		}
		var event ledger.TokenEventInput
		event.AccountID = balance.Account
		event.EventType = "credit"
		event.AmountDelta = balance.Units * (factor - 1)
		event.SourceType = "rescale"
		event.SourceRef = name
		credited := tokenLedgerCreditPaymentTx(transaction, ctx, signer, name, balance.Account, event, errDewIssuerUnavailable)
		result.Error = credited.Error
		if result.Error != nil {
			return result
		}
		result.Accounts++
	}
	limit := int64(9223372036854775807) / factor
	intentArguments := []any{limit, "waozi:token"}
	result.Error = tokenRescaleOverflowTx(transaction, ctx, "SELECT COUNT(*) FROM token_payment_intents WHERE token_units>?1 AND receipt_id='' AND status IN ('pending','expired') AND asset_id=?2", intentArguments)
	if result.Error != nil {
		return result
	}
	depositArguments := []any{limit}
	result.Error = tokenRescaleOverflowTx(transaction, ctx, "SELECT COUNT(*) FROM monero_deposits WHERE (token_units>?1 OR rate_token_units>?1) AND receipt_id=''", depositArguments)
	if result.Error != nil {
		return result
	}
	scaleArguments := []any{factor, "waozi:token"}
	intents := tokenRescaleScaleTx(transaction, ctx, "UPDATE token_payment_intents SET token_units=token_units*?1,updated_at=CURRENT_TIMESTAMP WHERE receipt_id='' AND status IN ('pending','expired') AND asset_id=?2", scaleArguments)
	result.Error = intents.Error
	if result.Error != nil {
		return result
	}
	result.Intents = intents.Value
	factorArguments := []any{factor}
	deposits := tokenRescaleScaleTx(transaction, ctx, "UPDATE monero_deposits SET token_units=token_units*?1,rate_token_units=rate_token_units*?1,updated_at=CURRENT_TIMESTAMP WHERE receipt_id=''", factorArguments)
	result.Error = deposits.Error
	if result.Error != nil {
		return result
	}
	result.Deposits = deposits.Value
	after := tokenRescaleTotalTx(transaction, ctx)
	result.Error = after.Error
	if result.Error != nil {
		return result
	}
	result.UnitsAfter = after.Value
	saveArguments := []any{name, factor, result.Accounts, result.UnitsBefore, result.UnitsAfter, result.Intents, result.Deposits}
	saved := dbutil.ExecTx(transaction, ctx, "INSERT INTO token_rescales(provider,factor,accounts,units_before,units_after,intents,deposits) VALUES(?1,?2,?3,?4,?5,?6,?7)", saveArguments)
	result.Error = saved.Error
	if result.Error != nil {
		return result
	}
	result.Error = transaction.Commit()
	result.Applied = result.Error == nil
	return result
}
