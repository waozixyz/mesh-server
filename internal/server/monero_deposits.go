package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"mesh/internal/authn"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

type Monero struct {
	Database          *sql.DB
	Configuration     *settings.Config
	Counters          *transport.ServerMetrics
	Limiter           *transport.RateLimiter
	AddressLocks      *sync.Map
	StuckNotified     *sync.Map
	Verify            authn.VerifySignature
	ReplayError       error
	Unavailable       error
	IssuerUnavailable error
	MissingUser       error
}

type TransfersResult struct {
	Value    []WalletTransfer
	Height   int64
	Rollback bool
	Error    error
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

func moneroDepositsAssertMutex(value any) *sync.Mutex {
	return value.(*sync.Mutex)
}

func moneroDepositsCollectTransfers(payments map[string]WalletTransfer, transfers []WalletTransfer) {
	for _, transfer := range transfers {
		key := fmt.Sprintf("%s:%d:%d", transfer.TxID, int(transfer.SubaddrIndex.Major), int(transfer.SubaddrIndex.Minor))
		var previous optionalWalletTransfer
		previous.Value, previous.HasValue = payments[key]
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

func moneroDepositsFinalityHeight(blockHeight int64, configuration settings.Config) int64 {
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

func moneroDepositsReconcileFinality(monero Monero, ctx context.Context, deposits []protocol.MoneroDeposit) error {
	parameters := make(map[string]any)
	var height WalletHeight
	heightError := moneroWalletRequest(ctx, *(monero.Configuration), "get_height", parameters, &height, monero.Unavailable)
	if heightError != nil {
		return heightError
	}
	issuer := tokenPolicyIssuer(*(monero.Configuration), monero.IssuerUnavailable)
	if issuer.Error != nil {
		return issuer.Error
	}
	for _, deposit := range deposits {
		if height.Height > 0 && deposit.BlockHeight > 0 && height.Height < deposit.BlockHeight {
			return errors.New("monero wallet height moved before credited deposit")
		}
		clear(parameters)
		parameters["in"] = true
		parameters["account_index"] = deposit.AccountIndex
		var indices [1]int
		indices[0] = deposit.AddressIndex
		parameters["subaddr_indices"] = indices[:1:1]
		var confirmed ConfirmedTransfers
		rpcError := moneroWalletRequest(ctx, *(monero.Configuration), "get_transfers", parameters, &confirmed, monero.Unavailable)
		if rpcError != nil {
			return rpcError
		}
		lookup := moneroDepositsLookupTransfer(confirmed.Incoming, deposit.TxID)
		transfer := lookup.Value
		found := lookup.Found
		finalityHeight := moneroDepositsFinalityHeight(deposit.BlockHeight, *(monero.Configuration))
		if found && transfer.DoubleSpendSeen {
			held := moneroDepositStoreCompensationHold(monero.Database, ctx, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex)
			if held.Error != nil {
				return held.Error
			}
			compensated := moneroDepositStoreCompensateDeposit(monero.Database, ctx, issuer.Value, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex, monero.IssuerUnavailable)
			if compensated.Error != nil {
				return compensated.Error
			}
			continue
		}
		if !found {
			held := moneroDepositStoreConflictHold(monero.Database, ctx, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex)
			if held.Error != nil {
				return held.Error
			}
			continue
		}
		consistent := transfer.Amount == deposit.AmountAtomic && transfer.Height == deposit.BlockHeight && transfer.UnlockTime == deposit.UnlockTime && transfer.Locked == deposit.Locked && transfer.SubaddrIndex.Major == deposit.AccountIndex && transfer.SubaddrIndex.Minor == deposit.AddressIndex
		if !consistent || transfer.Confirmations < height.Height-transfer.Height {
			held := moneroDepositStoreConflictHold(monero.Database, ctx, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex)
			if held.Error != nil {
				return held.Error
			}
			continue
		}
		if height.Height >= finalityHeight && transfer.Confirmations >= moneroWalletFinalityConfirmations(*(monero.Configuration)) {
			finalized := moneroDepositStoreFinalizeDeposit(monero.Database, ctx, deposit.TxID, deposit.AccountIndex, deposit.AddressIndex)
			if finalized.Error != nil {
				return finalized.Error
			}
			continue
		}
	}
	return nil
}

func moneroDepositsAddress(monero Monero, writer http.ResponseWriter, request *http.Request) {
	if !monero.Configuration.TokenDirectPurchasesEnabled || !moneroWalletValidRate(*(monero.Configuration)) || strings.TrimSpace(monero.Configuration.MoneroWalletRPCURL) == "" {
		transport.WriteError(writer, 503, "monero purchases disabled")
		return
	}
	var parts [2]string
	parts[0] = "monero-address:"
	parts[1] = netutil.ClientAddressFromRequest(request)
	if !transport.RateLimitAllow(monero.Limiter, strings.Join(parts[:2:2], ""), 60, time.Hour) {
		transport.WriteError(writer, 429, "too many address requests")
		return
	}
	path := request.URL.Path
	reference := strings.TrimSpace(strings.TrimPrefix(path, "/api/v1/tokens/purchases/monero/address/"))
	accountID := ""
	if path == "/api/v1/tokens/purchases/monero/address" || reference == "" {
		user := authn.BearerUser(monero.Database, request, monero.Configuration.TokenSecret)
		if user.Authentication.Error != nil || user.Authentication.Status != 0 {
			authn.Respond(writer, monero.Counters, user.Authentication)
			return
		}
		accountID = user.Value
	} else {
		recipient := accountLookupResolve(monero.Database, request.Context(), reference)
		if recipient.Error != nil {
			slog.Error("resolve monero recipient", "error", recipient.Error)
			transport.WriteError(writer, 500, "recipient lookup failed")
			return
		}
		if !recipient.Found {
			transport.WriteError(writer, 404, "recipient not found")
			return
		}
		accountID = recipient.Value
	}
	loaded := syncLoadOrStore(monero.AddressLocks, accountID, new(sync.Mutex))
	lock := moneroDepositsAssertMutex(loaded.Value)
	lock.Lock()
	allocated := moneroDepositStoreAccountAddress(monero.Database, request.Context(), accountID)
	if allocated.Error == nil && !allocated.Found {
		allocated = moneroDepositStoreCreateAccountAddress(monero.Database, request.Context(), accountID, *(monero.Configuration), monero.MissingUser, monero.Unavailable)
	}
	lock.Unlock()
	if allocated.Error != nil {
		slog.Error("allocate monero account address", "account", transport.LogText(accountID), "error", allocated.Error)
		transport.WriteError(writer, 500, "monero address unavailable")
		return
	}
	network := strings.ToLower(strings.TrimSpace(monero.Configuration.MoneroNetwork))
	if network != "mainnet" && network != "stagenet" && network != "testnet" {
		network = "mainnet"
	}
	var value protocol.MoneroAddressResponse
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
	writer.Header().Set("Cache-Control", "private, no-store")
	transport.WriteJSON(writer, 200, value)
}

func moneroDepositsDeposits(monero Monero, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(monero.Database, request, monero.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, monero.Counters, user.Authentication)
		return
	}
	deposits := moneroDepositStoreDeposits(monero.Database, request.Context(), user.Value, 100)
	if deposits.Error != nil {
		slog.Error("list monero deposits", "account", transport.LogText(user.Value), "error", deposits.Error)
		transport.WriteError(writer, 500, "monero deposits unavailable")
		return
	}
	var value protocol.MoneroDepositsResponse
	value.Deposits = deposits.Value
	transport.WriteJSON(writer, 200, value)
}

func moneroDepositsTransfers(monero Monero, ctx context.Context) TransfersResult {
	var result TransfersResult
	bookmark := moneroDepositStoreScanHeight(monero.Database, ctx)
	result.Error = bookmark.Error
	if result.Error != nil {
		return result
	}
	scan := moneroDepositStoreScanFrom(monero.Database, ctx, bookmark.Value)
	result.Error = scan.Error
	if result.Error != nil {
		return result
	}
	parameters := make(map[string]any)
	var height WalletHeight
	result.Error = moneroWalletRequest(ctx, *(monero.Configuration), "get_height", parameters, &height, monero.Unavailable)
	if result.Error != nil {
		return result
	}
	if height.Height > 0 && height.Height < bookmark.Value {
		scan.Value = 0
		result.Rollback = true
		result.Error = moneroDepositStoreRollbackHoldDeposits(monero.Database, ctx)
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
	result.Error = moneroWalletRequest(ctx, *(monero.Configuration), "get_transfers", parameters, &confirmed, monero.Unavailable)
	if result.Error != nil {
		return result
	}
	clear(parameters)
	parameters["pool"] = true
	parameters["account_index"] = 0
	var pool PoolTransfers
	result.Error = moneroWalletRequest(ctx, *(monero.Configuration), "get_transfers", parameters, &pool, monero.Unavailable)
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
	transfers := make([]WalletTransfer, 0, int(int64(len(payments))))
	{
		paymentKeys := make([]string, 0, len(payments))
		for paymentKey := range payments {
			paymentKeys = append(paymentKeys, paymentKey)
		}
		for _, key := range paymentKeys {
			transfers = append(transfers, payments[key])
		}
	}
	result.Value = transfers
	result.Height = maximum
	return result
}

func moneroDepositsSettleDeposit(monero Monero, ctx context.Context, accountID string, transfer WalletTransfer) error {
	conversion := moneroWalletTokenUnits(transfer.Amount, monero.Configuration.MoneroRateAtomicAmount, monero.Configuration.MoneroRateTokenUnits)
	previous := moneroDepositStoreDeposit(monero.Database, ctx, transfer.TxID, transfer.SubaddrIndex.Major, transfer.SubaddrIndex.Minor)
	if previous.Error != nil && !errors.Is(previous.Error, sql.ErrNoRows) {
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
	deposit := moneroDepositStoreUpsertDeposit(monero.Database, ctx, accountID, transfer, status, *(monero.Configuration))
	if deposit.Error != nil || status != "confirmed" || deposit.Value.Receipt != nil {
		return deposit.Error
	}
	issuer := tokenPolicyIssuer(*(monero.Configuration), monero.IssuerUnavailable)
	if issuer.Error != nil {
		return issuer.Error
	}
	credited := moneroDepositStoreCreditDeposit(monero.Database, ctx, issuer.Value, transfer.TxID, transfer.SubaddrIndex.Major, transfer.SubaddrIndex.Minor, monero.IssuerUnavailable)
	return credited.Error
}

func moneroDepositsReconcile(monero Monero, ctx context.Context) error {
	if !moneroWalletValidRate(*(monero.Configuration)) {
		return nil
	}
	owners := moneroDepositStoreAddressOwners(monero.Database, ctx)
	if owners.Error != nil {
		return owners.Error
	}
	if int64(len(owners.Value)) ==
		0 {
		return nil
	}
	transfers := moneroDepositsTransfers(monero, ctx)
	if transfers.Error != nil {
		return transfers.Error
	}
	var settlementError error
	for _, transfer := range transfers.Value {
		if transfer.TxID == "" || transfer.Amount <= 0 {
			continue
		}
		var indices [2]int
		indices[0] = transfer.SubaddrIndex.Major
		indices[1] = transfer.SubaddrIndex.Minor
		var owner optionalstring
		owner.Value, owner.HasValue = owners.Value[indices]
		if !owner.HasValue {
			continue
		}
		settled := moneroDepositsSettleDeposit(monero, ctx, owner.Value, transfer)
		if settled != nil {
			slog.Warn("monero account deposit settlement failed", "account", transport.LogText(owner.Value), "tx", transport.LogText(transfer.TxID), "error", settled)
			if settlementError == nil {
				settlementError = settled
			}
		}
	}
	if settlementError != nil {
		return settlementError
	}
	credited := moneroDepositStoreReconcileDeposits(monero.Database, ctx)
	if credited.Error != nil {
		return credited.Error
	}
	if len(credited.Value) > 0 {
		finalityError := moneroDepositsReconcileFinality(monero, ctx, credited.Value)
		if finalityError != nil {
			return finalityError
		}
	}
	return moneroDepositStoreSaveScanHeight(monero.Database, ctx, transfers.Height)
}
