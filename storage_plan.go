package main

type Plan struct {
	Period     string `json:"period"`
	Size       string `json:"size"`
	ExpiresAt  int64  `json:"expires_at"`
	LimitBytes int64  `json:"limit_bytes"`
	Balance    int64  `json:"balance"`
	Error      Error  `json:"-"`
}

const PaidBytes = 1073741824
const LargeBytes = 5368709120
const UnitsPerDew = 1000000
const MaximumExpiry = 253402300799

var Sizes [2]string = [2]string{"1gb", "5gb"}

func storagePlanReadTx(transaction *SQLTransaction, context Context, user string) Plan {
	var result Plan
	arguments := [1]any{user}
	destinations := [3]any{&result.Period, &result.Size, &result.ExpiresAt}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT period,size,expires_at FROM server_storage_plans WHERE user_id=?1", arguments[:1:1]),
		destinations[:3:3])
	if errorsIs(result.Error,
		sqlNoRows()) {
		result.Error = nil
	}
	return result
}

func storagePlanSnapshotTx(transaction *SQLTransaction, context Context, user string, now int64, free int64) Plan {
	result := storagePlanReadTx(transaction, context, user)
	if result.Error != nil {
		return result
	}
	result.LimitBytes = storagePlanActiveBytes(result, now, free)
	balance := tokenLedgerBalanceTx(transaction, context, user, "waozi:token")
	result.Balance = balance.Value
	result.Error = balance.Error
	return result
}

func storagePlanSizeBytes(size string) int64 {
	if size == "1gb" {
		return 1073741824
	}
	if size == "5gb" {
		return 5368709120
	}
	return 0
}

func storagePlanActiveBytes(plan Plan, now int64, free int64) int64 {
	if plan.ExpiresAt <= now {
		return free
	}
	bytes := storagePlanSizeBytes(plan.Size)
	if bytes == 0 {
		return 1073741824
	}
	return bytes
}

func storagePlanPrice(size string, period string) int64 {
	var monthly int64 = 0
	switch size {
	case "1gb":
		monthly = 20000000
	case "5gb":
		monthly = 60000000
	}
	if period == "monthly" {
		return monthly
	}
	if period == "yearly" {
		return monthly * 10
	}
	return 0
}

func storagePlanMoneroPrice(size string, period string, atomic int64, units int64) TokenUnitsResult {
	return moneroWalletAtomicAmount(storagePlanPrice(size, period), atomic, units)
}

func storagePlanConfigurationError(value Config) Error {
	if !value.StoragePlansEnabled {
		return nil
	}
	if value.TokenSecretEphemeral || len(value.TokenSecret) < 32 {
		return errorsNew("storage billing requires a stable token secret")
	}
	if tokenPolicyIssuerStatus(value) != "ok" {
		return errorsNew("storage billing requires the Dew issuer private key")
	}
	if !storagePlanPriced(value.MoneroRateAtomicAmount, value.MoneroRateTokenUnits) {
		return errorsNew("storage billing requires valid fixed XMR prices")
	}
	if !value.TokenDirectPurchasesEnabled || value.MoneroWalletRPCURL == "" {
		return errorsNew("storage billing requires Monero top-ups")
	}
	if value.MoneroNetwork != "mainnet" && value.MoneroNetwork != "stagenet" && value.MoneroNetwork != "testnet" {
		return errorsNew("storage billing requires an explicit Monero network")
	}
	return nil
}

func storagePlanPriced(atomic int64, units int64) bool {
	for it_index := int64(0); it_index < 2; it_index++ {
		size := Sizes[it_index]
		monthly := storagePlanMoneroPrice(size, "monthly", atomic, units)
		yearly := storagePlanMoneroPrice(size, "yearly", atomic, units)
		if monthly.Error != nil || yearly.Error != nil {
			return false
		}
	}
	return true
}

func storagePlanConvertedSeconds(remaining int64, from string, to string) int64 {
	source := storagePlanPrice(from, "monthly")
	target := storagePlanPrice(to, "monthly")
	if remaining <= 0 || source == 0 || target == 0 {
		return 0
	}
	return ((remaining / target) * source) + (((remaining % target) * source) / target)
}

func storagePlanPeriodEnd(start int64, period string) int64 {
	value := timeUTC(timeFromUnix(start, 0))
	var value_0 int
	if period == "yearly" {
		value_0 = 12
	} else {
		value_0 = 1
	}
	var months = value_0
	first := value.AddDate(0, int(months), int(1-value.Day()))
	last := first.AddDate(0, 1, int(-1))
	day := value.Day()
	if day > last.Day() {
		day = last.Day()
	}
	return timeUnix(first.AddDate(0, 0, int(day-1)))
}

func storagePlanLimitTx(transaction *SQLTransaction, context Context, user string, baseline int64, enabled bool, now int64) tokenLedgerBalanceResult {
	var result tokenLedgerBalanceResult
	result.Value = baseline
	if !enabled {
		return result
	}
	plan := storagePlanReadTx(transaction, context, user)
	result.Error = plan.Error
	result.Value = storagePlanActiveBytes(plan, now, baseline)
	return result
}

func storagePlanRead(database *Database, context Context, user string, now int64, free int64) Plan {
	var result Plan
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	defer ignoreCleanupError(opened.Value.Rollback)
	return storagePlanSnapshotTx(opened.Value, context, user, now, free)
}

func storagePlanPurchase(database *Database, context Context, signer PrivateKey, user string, size string, period string, key string, now int64, free int64) Plan {
	var result Plan
	price := storagePlanPrice(size, period)
	if price == 0 {
		result.Error = errorsNew("invalid storage plan")
		return result
	}
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	arguments := [2]any{user, key}
	destinations := [3]any{&result.Period, &result.Size, &result.ExpiresAt}
	previous := sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT period,size,expires_at FROM server_storage_purchases WHERE user_id=?1 AND request_id=?2", arguments[:2:2]),
		destinations[:3:3])
	if previous == nil {
		if result.Period != period || result.Size != size {
			result.Error = errorsNew("storage request id reused")
			return result
		}
		return storagePlanSnapshotTx(transaction, context, user, now, free)
	}
	if !errorsIs(previous, sqlNoRows()) {
		result.Error = previous
		return result
	}
	result = storagePlanReadTx(transaction, context, user)
	if result.Error != nil {
		return result
	}
	start := now
	if result.ExpiresAt > now {
		current := result.Size
		if storagePlanSizeBytes(current) == 0 {
			current = "1gb"
		}
		if current == size {
			start = result.ExpiresAt
		} else {
			start = now + storagePlanConvertedSeconds(result.ExpiresAt-now, current, size)
		}
	}
	expiry := storagePlanPeriodEnd(start, period)
	if expiry <= start || expiry > 253402300799 {
		result.Error = errorsNew("storage expiry out of range")
		return result
	}
	var event TokenEventInput
	event.AccountID = user
	event.AppID = "inbe"
	event.EventType = "debit"
	event.AmountDelta = 0 - price
	event.SourceType = "storage"
	event.SourceRef = key
	debit := tokenLedgerSpendTx(transaction, context, signer, event, key, errorsNew("Dew issuer unavailable"))
	result.Error = debit.Error
	if result.Error != nil {
		return result
	}
	result.Period = period
	result.Size = size
	result.ExpiresAt = expiry
	result.LimitBytes = storagePlanSizeBytes(size)
	result.Balance = debit.Balance
	planArguments := []any{user, period, result.ExpiresAt, size}
	saved := sqlExecTx(transaction, context, "INSERT INTO server_storage_plans(user_id,period,expires_at,size) VALUES(?1,?2,?3,?4) ON CONFLICT(user_id) DO UPDATE SET period=excluded.period,expires_at=excluded.expires_at,size=excluded.size", planArguments)
	result.Error = saved.Error
	if result.Error != nil {
		return result
	}
	purchaseArguments := []any{user, key, period, result.ExpiresAt, debit.Value.ReceiptID, size}
	saved = sqlExecTx(transaction, context, "INSERT INTO server_storage_purchases(user_id,request_id,period,expires_at,receipt_id,size) VALUES(?1,?2,?3,?4,?5,?6)", purchaseArguments)
	result.Error = saved.Error
	if result.Error == nil {
		result.Error = sqlCommit(transaction)
	}
	return result
}
