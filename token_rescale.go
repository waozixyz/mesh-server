package main

import (
	"fmt"
	"strings"
)

type RescaleResult struct {
	Factor      int64
	Accounts    int64
	UnitsBefore int64
	UnitsAfter  int64
	Intents     int64
	Deposits    int64
	Applied     bool
	Error       Error
}

type RescaleBalance struct {
	Account string
	Units   int64
}

type tokenRescaleBalancesResult struct {
	Value []RescaleBalance
	Error Error
}

type ProductsResult struct {
	Value string
	Error Error
}

const MaximumUnits = 9223372036854775807
const MaximumNameLength = 64

var NamePrefix = "rescale-"

func tokenRescaleValidName(name string) bool {
	rest := wireTextTrimPrefix(name, "rescale-")
	if int64(len(rest)) == int64(len(name)) || len(rest) == 0 || len(name) > 64 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(rest)); it_index++ {
		octet := rest[it_index]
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
		parts := strings.Split(wireTextTrimSpace(item), ":")
		if len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
			continue
		}
		units := tokenParseInteger(parts[1])
		if units.IsOk && units.Value > 0 {
			result[parts[0]] = true
		}
	}
	return result
}

func tokenRescaleTotalTx(transaction *SQLTransaction, context Context) tokenLedgerBalanceResult {
	var result tokenLedgerBalanceResult
	arguments := [1]any{"waozi:token"}
	destinations := [1]any{&result.Value}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COALESCE(SUM(amount_delta),0) FROM token_ledger WHERE asset_id=?1", arguments[:1:1]),
		destinations[:1:1])
	return result
}

func tokenRescaleBalancesTx(transaction *SQLTransaction, context Context) tokenRescaleBalancesResult {
	var result tokenRescaleBalancesResult
	arguments := []any{"waozi:token"}
	queried := sqlQueryTx(transaction, context, "SELECT account_id,SUM(amount_delta) FROM token_ledger WHERE asset_id=?1 GROUP BY account_id HAVING SUM(amount_delta)>0 ORDER BY account_id", arguments)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	for sqlNext(queried.Value) {
		var item RescaleBalance
		destinations := []any{&item.Account, &item.Units}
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

func tokenRescaleOverflowTx(transaction *SQLTransaction, context Context, query string, arguments []any) Error {
	var count int64 = 0
	destinations := [1]any{&count}
	err := sqlScanRow(sqlQueryRowTx(transaction, context, query, arguments),
		destinations[:1:1])
	if err != nil {
		return err
	}
	if count > 0 {
		return errorsNew("rescale overflow")
	}
	return nil
}

func tokenRescaleScaleTx(transaction *SQLTransaction, context Context, query string, arguments []any) AffectedRowsResult {
	var result AffectedRowsResult
	written := sqlExecTx(transaction, context, query, arguments)
	result.Error = written.Error
	if result.Error != nil {
		return result
	}
	return sqlRowsAffected(written.Value)
}

func tokenRescaleScaleProducts(raw string, factor int64) ProductsResult {
	var result ProductsResult
	items := strings.Split(raw, ",")
	{
		var range_first_2 int64 = 0
		range_last_2 := int64(len(items)) - 1
		index := range_first_2
		for index <= range_last_2 {
			parts := strings.Split(wireTextTrimSpace(items[index]), ":")
			if len(parts) < 2 || len(parts) > 3 || parts[0] == "" {
				if index == range_last_2 {
					break
				}
				index++
				continue
			}
			units := tokenParseInteger(parts[1])
			if !units.IsOk || units.Value <= 0 {
				if index == range_last_2 {
					break
				}
				index++
				continue
			}
			if units.Value > int64(9223372036854775807)/factor {
				result.Error = errorsNew("rescale overflow")
				return result
			}
			parts[1] = fmt.Sprint(int64(units.Value * factor))
			items[index] = strings.Join(parts, ":")
			if index == range_last_2 {
				break
			}
			index++
		}
	}
	result.Value = strings.Join(items, ",")
	return result
}

func tokenRescaleAddProducts(raw string, wanted string, rateAtomic int64, rateTokens int64) ProductsResult {
	var result ProductsResult
	result.Value = raw
	selling := tokenRescaleProductIDs(raw)
	{
		loop_items_3 := strings.Split(wanted, ",")
		loop_view_3 := loop_items_3[:len(loop_items_3):len(loop_items_3)]
		loop_count_3 := int64(len(loop_view_3))
		var loop_cursor_3 int64 = 0
		for loop_cursor_3 < loop_count_3 {
			loop_index_3 := loop_cursor_3
			item := loop_view_3[loop_index_3]
			trimmed := wireTextTrimSpace(item)
			if trimmed == "" {
				loop_cursor_3++
				continue
			}
			parts := strings.Split(trimmed, ":")
			if len(parts) != 2 || !tokenRescaleValidProductID(parts[0]) {
				result.Error = errorsNew("each Dew product is id:Dew")
				return result
			}
			dew := tokenParseInteger(parts[1])
			if !dew.IsOk || dew.Value <= 0 || dew.Value > 9223372036854 {
				result.Error = errorsNew("each Dew product is id:Dew")
				return result
			}
			if selling[parts[0]] {
				loop_cursor_3++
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
			var value_20 = &selling
			value_21 := parts[0]
			value_22 := true
			if (*value_20) == nil {
				(*value_20) = make(map[string]bool)
			}
			(*value_20)[value_21] = value_22
			loop_cursor_3++
		}
	}
	return result
}

func tokenRescaleApply(database *Database, context Context, signer PrivateKey, name string, factor int64) RescaleResult {
	var result RescaleResult
	result.Factor = factor
	if !tokenRescaleValidName(name) {
		result.Error = errorsNew("rescale name must be rescale- and lowercase letters, digits or hyphens")
		return result
	}
	if factor < 2 {
		result.Error = errorsNew("rescale factor must be at least 2")
		return result
	}
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	var previous RescaleResult
	markerArguments := [1]any{name}
	markerDestinations := [6]any{&previous.Factor, &previous.Accounts, &previous.UnitsBefore, &previous.UnitsAfter, &previous.Intents, &previous.Deposits}
	marker := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT factor,accounts,units_before,units_after,intents,deposits FROM token_rescales WHERE provider=?1", markerArguments[:1:1]),
		markerDestinations[:6:6])
	if marker == nil {
		if previous.Factor != factor {
			result.Error = fmt.Errorf("this rescale already applied factor %d", int64(previous.Factor))
			return result
		}
		return previous
	}
	if !errorsIs(marker, sqlNoRows()) {
		result.Error = marker
		return result
	}
	before := tokenRescaleTotalTx(transaction, context)
	result.Error = before.Error
	if result.Error != nil {
		return result
	}
	result.UnitsBefore = before.Value
	balances := tokenRescaleBalancesTx(transaction, context)
	result.Error = balances.Error
	if result.Error != nil {
		return result
	}
	for _, balance := range balances.Value {
		if balance.Units > int64(9223372036854775807)/factor {
			result.Error = errorsNew("rescale overflow")
			return result
		}
		var event TokenEventInput
		event.AccountID = balance.Account
		event.EventType = "credit"
		event.AmountDelta = balance.Units * (factor - 1)
		event.SourceType = "rescale"
		event.SourceRef = name
		credited := tokenLedgerCreditPaymentTx(transaction, context, signer, name, balance.Account, event, errorsNew("Dew issuer unavailable"))
		result.Error = credited.Error
		if result.Error != nil {
			return result
		}
		result.Accounts++
	}
	limit := int64(9223372036854775807) / factor
	intentArguments := []any{limit, "waozi:token"}
	result.Error = tokenRescaleOverflowTx(transaction, context, "SELECT COUNT(*) FROM token_payment_intents WHERE token_units>?1 AND receipt_id='' AND status IN ('pending','expired') AND asset_id=?2", intentArguments)
	if result.Error != nil {
		return result
	}
	depositArguments := []any{limit}
	result.Error = tokenRescaleOverflowTx(transaction, context, "SELECT COUNT(*) FROM monero_deposits WHERE (token_units>?1 OR rate_token_units>?1) AND receipt_id=''", depositArguments)
	if result.Error != nil {
		return result
	}
	scaleArguments := []any{factor, "waozi:token"}
	intents := tokenRescaleScaleTx(transaction, context, "UPDATE token_payment_intents SET token_units=token_units*?1,updated_at=CURRENT_TIMESTAMP WHERE receipt_id='' AND status IN ('pending','expired') AND asset_id=?2", scaleArguments)
	result.Error = intents.Error
	if result.Error != nil {
		return result
	}
	result.Intents = intents.Value
	factorArguments := []any{factor}
	deposits := tokenRescaleScaleTx(transaction, context, "UPDATE monero_deposits SET token_units=token_units*?1,rate_token_units=rate_token_units*?1,updated_at=CURRENT_TIMESTAMP WHERE receipt_id=''", factorArguments)
	result.Error = deposits.Error
	if result.Error != nil {
		return result
	}
	result.Deposits = deposits.Value
	after := tokenRescaleTotalTx(transaction, context)
	result.Error = after.Error
	if result.Error != nil {
		return result
	}
	result.UnitsAfter = after.Value
	saveArguments := []any{name, factor, result.Accounts, result.UnitsBefore, result.UnitsAfter, result.Intents, result.Deposits}
	saved := sqlExecTx(transaction, context, "INSERT INTO token_rescales(provider,factor,accounts,units_before,units_after,intents,deposits) VALUES(?1,?2,?3,?4,?5,?6,?7)", saveArguments)
	result.Error = saved.Error
	if result.Error != nil {
		return result
	}
	result.Error = sqlCommit(transaction)
	result.Applied = result.Error == nil
	return result
}
