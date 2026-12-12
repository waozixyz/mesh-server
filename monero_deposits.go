package main

import (
	"fmt"
	"log/slog"
	"net/url"
	"strings"
)

type Monero struct {
	Database          *Database
	Configuration     *Config
	Counters          *ServerMetrics
	Limiter           *RateLimiter
	AddressLocks      *ConcurrentMap
	StuckNotified     *ConcurrentMap
	Verify            VerifySignature
	ReplayError       Error
	Unavailable       Error
	IssuerUnavailable Error
	MissingUser       Error
}

type TransfersResult struct {
	Value    []WalletTransfer
	Height   int64
	Rollback bool
	Error    Error
}

type ConfirmedTransfers = struct {
	Incoming []WalletTransfer `json:"in"`
	Pending  []WalletTransfer `json:"pending"`
}

type PoolTransfers = struct {
	Pool []WalletTransfer `json:"pool"`
}

type WalletHeight = struct {
	Height int64 `json:"height"`
}

type TransferLookup struct {
	Value WalletTransfer
	Found bool
}

type optionalWalletTransfer struct {
	HasValue bool
	Value    WalletTransfer
}

type optionalstring struct {
	HasValue bool
	Value    string
}

func moneroDepositsAssertMutex(Value any) *Mutex {
	return Value.(*Mutex)
}

func moneroDepositsCollectTransfers(payments map[string]WalletTransfer, transfers []WalletTransfer) {
	for _, transfer := range transfers {
		key := fmt.Sprintf("%s:%d:%d", transfer.TxID, int(transfer.SubaddrIndex.Major), int(transfer.SubaddrIndex.Minor))
		var value_0 = payments
		value_1 := key
		var value_2 optionalWalletTransfer
		value_2.Value, value_2.HasValue = value_0[value_1]
		previous := value_2
		replacement := !previous.HasValue
		if previous.HasValue && previous.Value.Height == 0 && transfer.Height > 0 && previous.Value.Amount == transfer.Amount {
			replacement = true
		}
		if previous.HasValue && previous.Value.Height == transfer.Height && previous.Value.Amount == transfer.Amount && transfer.Confirmations >= previous.Value.Confirmations {
			replacement = true
		}
		if replacement {
			if payments == nil {
				payments = make(map[string]WalletTransfer)
			}
			payments[key] = transfer
		}
	}
}

func moneroDepositsFinalityHeight(blockHeight int64, configuration Config) int64 {
	finality := moneroWalletFinalityConfirmations(configuration)
	if blockHeight <= 0 || finality > 9223372036854775807-blockHeight {
		return 9223372036854775807
	}
	return blockHeight + finality
}

func moneroDepositsLookupTransfer(transfers []WalletTransfer, transactionID string) TransferLookup {
	var result TransferLookup
	for _, transfer := range transfers {
		if transfer.TxID == transactionID {
			result.Value = transfer
			result.Found = true
			return result
		}
	}
	return result
}

func moneroDepositsReconcileFinality(monero Monero, context Context, deposits []MoneroDeposit) Error {
	parameters := make(map[string]any)
	var height WalletHeight
	heightError := moneroWalletRequest(context, *(monero.Configuration), "get_height", parameters, &height, monero.Unavailable)
	if heightError != nil {
		return heightError
	}
	issuer := tokenPolicyIssuer(*(monero.Configuration), monero.IssuerUnavailable)
	if issuer.Error != nil {
		return issuer.Error
	}
	for _, deposit := range deposits {
		if height.Height > 0 && deposit.BlockHeight > 0 && height.Height < deposit.BlockHeight {
			return errorsNew("monero wallet height moved before credited deposit")
		}
		clear(parameters)
		parameters["in"] = true
		parameters["account_index"] = deposit.AccountIndex
		var indices [1]int
		indices[0] = deposit.AddressIndex
		parameters["subaddr_indices"] = indices[:1:1]
		var confirmed ConfirmedTransfers
		rpcError := moneroWalletRequest(context, *(monero.Configuration), "get_transfers", parameters, &confirmed, monero.Unavailable)
		if rpcError != nil {
			return rpcError
		}
		lookup := moneroDepositsLookupTransfer(confirmed.Incoming, deposit.TxID)
		transfer := lookup.Value
		found := lookup.Found
		finalityHeight := moneroDepositsFinalityHeight(deposit.BlockHeight, *(monero.Configuration))
		if found && transfer.DoubleSpendSeen {
			held := moneroDepositStoreCompensationHold(monero.Database, context, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex)
			if held.Error != nil {
				return held.Error
			}
			compensated := moneroDepositStoreCompensateDeposit(monero.Database, context, issuer.Value, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex, monero.IssuerUnavailable)
			if compensated.Error != nil {
				return compensated.Error
			}
			continue
		}
		if !found {
			held := moneroDepositStoreConflictHold(monero.Database, context, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex)
			if held.Error != nil {
				return held.Error
			}
			continue
		}
		consistent := transfer.Amount == deposit.AmountAtomic && transfer.Height == deposit.BlockHeight && transfer.UnlockTime == deposit.UnlockTime && transfer.Locked == deposit.Locked && transfer.SubaddrIndex.Major == deposit.AccountIndex && transfer.SubaddrIndex.Minor == deposit.AddressIndex
		if !consistent || transfer.Confirmations < height.Height-transfer.Height {
			held := moneroDepositStoreConflictHold(monero.Database, context, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex)
			if held.Error != nil {
				return held.Error
			}
			continue
		}
		if height.Height >= finalityHeight && transfer.Confirmations >= moneroWalletFinalityConfirmations(*(monero.Configuration)) {
			finalized := moneroDepositStoreFinalizeDeposit(monero.Database, context, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex)
			if finalized.Error != nil {
				return finalized.Error
			}
			continue
		}
	}
	return nil
}

func moneroDepositsAddress(monero Monero, writer ResponseWriter, request *Request) {
	if !monero.Configuration.TokenDirectPurchasesEnabled || !moneroWalletValidRate(*(monero.Configuration)) || strings.TrimSpace(monero.Configuration.MoneroWalletRPCURL) == "" {
		responseError(writer, 503, "monero purchases disabled")
		return
	}
	var parts [2]string
	parts[0] = "monero-address:"
	parts[1] = clientAddressFromRequest(request)
	if !rateLimitAllow(monero.Limiter, strings.Join(parts[:2:2], ""), 60, Duration(3600000000000)) {
		responseError(writer, 429, "too many address requests")
		return
	}
	path := urlPath(httpRequestURL(request))
	reference := strings.TrimSpace(strings.TrimPrefix(path, "/api/v1/tokens/purchases/monero/address/"))
	accountID := ""
	if path == "/api/v1/tokens/purchases/monero/address" || reference == "" {
		user := httpAuthBearerUser(monero.Database, request, monero.Configuration.TokenSecret)
		if user.Authentication.Error != nil || user.Authentication.Status != 0 {
			httpAuthRespond(writer, monero.Counters, user.Authentication)
			return
		}
		accountID = user.Value
	} else {
		recipient := accountLookupResolve(monero.Database, httpContext(request), reference)
		if recipient.Error != nil {
			slog.Error("resolve monero recipient", "error", recipient.Error)
			responseError(writer, 500, "recipient lookup failed")
			return
		}
		if !recipient.Found {
			responseError(writer, 404, "recipient not found")
			return
		}
		accountID = recipient.Value
	}
	loaded := syncLoadOrStore(monero.AddressLocks, accountID, new(Mutex))
	lock := moneroDepositsAssertMutex(loaded.Value)
	syncLock(lock)
	allocated := moneroDepositStoreAccountAddress(monero.Database, httpContext(request), accountID)
	if allocated.Error == nil && !allocated.Found {
		allocated = moneroDepositStoreCreateAccountAddress(monero.Database, httpContext(request), accountID, *(monero.Configuration), monero.MissingUser, monero.Unavailable)
	}
	syncUnlock(lock)
	if allocated.Error != nil {
		slog.Error("allocate monero account address", "account", logSafetyLogText(accountID), "error", allocated.Error)
		responseError(writer, 500, "monero address unavailable")
		return
	}
	network := strings.ToLower(strings.TrimSpace(monero.Configuration.MoneroNetwork))
	if network != "mainnet" && network != "stagenet" && network != "testnet" {
		network = "mainnet"
	}
	var value MoneroAddressResponse
	value.AccountID = allocated.Value.AccountID
	value.Alias = allocated.Value.Alias
	value.ProfileIcon = allocated.Value.ProfileIcon
	value.AssetID = "waozi:token"
	value.Address = allocated.Value.Address
	parts[0] = "monero:"
	parts[1] = url.PathEscape(allocated.Value.Address)
	value.URI = strings.Join(parts[:2:2], "")
	value.Network = network
	value.ConfirmationsRequired = moneroWalletConfirmationsRequired(*(monero.Configuration))
	value.MinimumAtomicAmount = moneroWalletMinimumAtomicAmount(*(monero.Configuration))
	value.Rate.AtomicAmount = monero.Configuration.MoneroRateAtomicAmount
	value.Rate.TokenUnits = monero.Configuration.MoneroRateTokenUnits
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	responseJSON(writer, 200, value)
}

func moneroDepositsDeposits(monero Monero, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(monero.Database, request, monero.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, monero.Counters, user.Authentication)
		return
	}
	deposits := moneroDepositStoreDeposits(monero.Database, httpContext(request), user.Value, 100)
	if deposits.Error != nil {
		slog.Error("list monero deposits", "account", logSafetyLogText(user.Value), "error", deposits.Error)
		responseError(writer, 500, "monero deposits unavailable")
		return
	}
	var value MoneroDepositsResponse
	value.Deposits = deposits.Value
	responseJSON(writer, 200, value)
}

func moneroDepositsTransfers(monero Monero, context Context) TransfersResult {
	var result TransfersResult
	bookmark := moneroDepositStoreScanHeight(monero.Database, context)
	result.Error = bookmark.Error
	if result.Error != nil {
		return result
	}
	scan := moneroDepositStoreScanFrom(monero.Database, context, bookmark.Value)
	result.Error = scan.Error
	if result.Error != nil {
		return result
	}
	parameters := make(map[string]any)
	var height WalletHeight
	result.Error = moneroWalletRequest(context, *(monero.Configuration), "get_height", parameters, &height, monero.Unavailable)
	if result.Error != nil {
		return result
	}
	if height.Height > 0 && height.Height < bookmark.Value {
		scan.Value = 0
		result.Rollback = true
		result.Error = moneroDepositStoreRollbackHoldDeposits(monero.Database, context)
		if result.Error != nil {
			return result
		}
	}
	parameters["in"] = true
	parameters["pending"] = true
	parameters["failed"] = false
	parameters["account_index"] = 0
	parameters["filter_by_height"] = true
	parameters["min_height"] = scan.Value
	var confirmed ConfirmedTransfers
	result.Error = moneroWalletRequest(context, *(monero.Configuration), "get_transfers", parameters, &confirmed, monero.Unavailable)
	if result.Error != nil {
		return result
	}
	clear(parameters)
	parameters["pool"] = true
	parameters["account_index"] = 0
	var pool PoolTransfers
	result.Error = moneroWalletRequest(context, *(monero.Configuration), "get_transfers", parameters, &pool, monero.Unavailable)
	if result.Error != nil {
		return result
	}
	maximum := bookmark.Value
	if result.Rollback {
		maximum = height.Height
	} else if height.Height > maximum {
		maximum = height.Height
	}
	for _, transfer := range confirmed.Incoming {
		if transfer.Height > maximum {
			maximum = transfer.Height
		}
	}
	payments := make(map[string]WalletTransfer)
	moneroDepositsCollectTransfers(payments, pool.Pool)
	moneroDepositsCollectTransfers(payments, confirmed.Incoming)
	moneroDepositsCollectTransfers(payments, confirmed.Pending)
	value_37 := int64(len(payments))
	transfers := make([]WalletTransfer, 0, int(value_37))
	{
		var value_38 = payments
		var value_39 = make([]string, 0, len(value_38))
		for value_40 := range value_38 {
			value_39 = append(value_39, value_40)
		}
		loop_items_63 := value_39
		loop_view_63 := loop_items_63[:len(loop_items_63):len(loop_items_63)]
		loop_count_63 := int64(len(loop_view_63))
		var loop_cursor_63 int64 = 0
		for loop_cursor_63 < loop_count_63 {
			loop_index_63 := loop_cursor_63
			key := loop_view_63[loop_index_63]
			transfers = append(transfers, payments[key])
			loop_cursor_63++
		}
	}
	result.Value = transfers
	result.Height = maximum
	return result
}

func moneroDepositsSettleDeposit(monero Monero, context Context, accountID string, transfer WalletTransfer) Error {
	conversion := moneroWalletTokenUnits(transfer.Amount, monero.Configuration.MoneroRateAtomicAmount, monero.Configuration.MoneroRateTokenUnits)
	previous := moneroDepositStoreDeposit(monero.Database, context, transfer.TxID, transfer.SubaddrIndex.Major, transfer.SubaddrIndex.Minor)
	if previous.Error != nil && !errorsIs(previous.Error, sqlNoRows()) {
		return previous.Error
	}
	units := conversion.Value
	if previous.Error == nil {
		units = previous.Value.TokenUnits
	}
	status := "confirming"
	if transfer.DoubleSpendSeen {
		status = "double_spend"
	} else {
		if transfer.Amount < moneroWalletMinimumAtomicAmount(*(monero.Configuration)) || units <= 0 {
			status = "below_minimum"
		} else {
			if transfer.Confirmations >= moneroWalletConfirmationsRequired(*(monero.Configuration)) && !transfer.Locked && transfer.UnlockTime == 0 {
				status = "confirmed"
			}
		}
	}
	deposit := moneroDepositStoreUpsertDeposit(monero.Database, context, accountID, transfer, status, *(monero.Configuration))
	if deposit.Error != nil || status != "confirmed" || deposit.Value.Receipt != nil {
		return deposit.Error
	}
	issuer := tokenPolicyIssuer(*(monero.Configuration), monero.IssuerUnavailable)
	if issuer.Error != nil {
		return issuer.Error
	}
	credited := moneroDepositStoreCreditDeposit(monero.Database, context, issuer.Value, transfer.TxID, transfer.SubaddrIndex.Major, transfer.SubaddrIndex.Minor, monero.IssuerUnavailable)
	return credited.Error
}

func moneroDepositsReconcile(monero Monero, context Context) Error {
	if !moneroWalletValidRate(*(monero.Configuration)) {
		return nil
	}
	owners := moneroDepositStoreAddressOwners(monero.Database, context)
	if owners.Error != nil {
		return owners.Error
	}
	if int64(len(owners.Value)) ==
		0 {
		return nil
	}
	transfers := moneroDepositsTransfers(monero, context)
	if transfers.Error != nil {
		return transfers.Error
	}
	var settlementError Error
	for _, transfer := range transfers.Value {
		if transfer.TxID == "" || transfer.Amount <= 0 {
			continue
		}
		var indices [2]int
		indices[0] = transfer.SubaddrIndex.Major
		indices[1] = transfer.SubaddrIndex.Minor
		var value_6 = owners.Value
		var value_7 = indices
		var value_8 optionalstring
		value_8.Value, value_8.HasValue = value_6[value_7]
		owner := value_8
		if !owner.HasValue {
			continue
		}
		settled := moneroDepositsSettleDeposit(monero, context, owner.Value, transfer)
		if settled != nil {
			slog.Warn("monero account deposit settlement failed", "account", logSafetyLogText(owner.Value), "tx", logSafetyLogText(transfer.TxID), "error", settled)
			if settlementError == nil {
				settlementError = settled
			}
		}
	}
	if settlementError != nil {
		return settlementError
	}
	credited := moneroDepositStoreReconcileDeposits(monero.Database, context)
	if credited.Error != nil {
		return credited.Error
	}
	if len(credited.Value) > 0 {
		finalityError := moneroDepositsReconcileFinality(monero, context, credited.Value)
		if finalityError != nil {
			return finalityError
		}
	}
	return moneroDepositStoreSaveScanHeight(monero.Database, context, transfers.Height)
}
