package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/transport"
)

func (server *Server) handleBitcoinAddress(writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(server.Store.Database, request, server.Cfg.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, server.Metrics, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	if !server.Cfg.TokenDirectPurchasesEnabled || !bitcoinWalletConfigured(server.Cfg) {
		transport.WriteError(writer, 503, "bitcoin purchases disabled")
		return
	}
	if !transport.RateLimitAllow(server.Limiter, "bitcoin-address:"+user.Value, 300, time.Hour) {
		transport.WriteError(writer, 429, "too many address requests")
		return
	}
	rate, err := bitcoinFundingRate(server.Cfg, time.Now().Unix())
	if err != nil {
		transport.WriteError(writer, 503, "bitcoin funding rates unavailable")
		return
	}
	server.BitcoinWalletMutex.Lock()
	defer server.BitcoinWalletMutex.Unlock()
	identity, err := bitcoinWalletIdentity(request.Context(), server.Cfg)
	if err == nil {
		_, _, err = bitcoinWalletStatus(request.Context(), server.Cfg)
	}
	if err != nil {
		slog.Warn("Bitcoin receiving wallet unavailable", "error", err)
		transport.WriteError(writer, 503, "bitcoin wallet unavailable")
		return
	}
	tx, err := server.Store.Database.BeginTx(request.Context(), nil)
	if err == nil {
		err = bitcoinBindWallet(request.Context(), tx, identity)
		if err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
	}
	if err != nil {
		transport.WriteError(writer, 503, "bitcoin wallet identity unavailable")
		return
	}
	address, err := bitcoinStoredAddress(request.Context(), server.Store.Database, user.Value, identity)
	if err == nil && address == "" {
		allocation := protocol.ResourceIdNew()
		err = allocation.Error
		if err == nil {
			var result struct {
				Address string `json:"address"`
			}
			err = bitcoinWalletRequest(request.Context(), server.Cfg, "getnewaddress", []any{"mesh-account-" + allocation.Value, false}, &result)
			if err == nil && !bitcoinAddressValid(result.Address) {
				err = errors.New("Wasabi returned invalid mainnet receiving address")
			}
			if err == nil {
				address = result.Address
				err = bitcoinSaveAddress(request.Context(), server.Store.Database, user.Value, identity, address, allocation.Value)
			}
		}
	}
	if err != nil {
		slog.Error("Bitcoin address allocation failed", "error", err)
		transport.WriteError(writer, 503, "bitcoin address unavailable")
		return
	}
	transport.WriteJSON(writer, 200, protocol.BitcoinAddressResponse{AccountID: user.Value, AssetID: "waozi:token", Network: server.Cfg.BitcoinNetwork, Address: address, URI: "bitcoin:" + address, Rate: rate, ConfirmationsRequired: server.Cfg.BitcoinConfirmationsRequired, MinimumAtomicAmount: server.Cfg.BitcoinMinimumAtomicAmount})
}

func (server *Server) handleBitcoinDeposits(writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(server.Store.Database, request, server.Cfg.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, server.Metrics, user.Authentication)
		return
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	deposits, err := bitcoinListDeposits(request.Context(), server.Store.Database, user.Value)
	if err != nil {
		transport.WriteError(writer, 500, "bitcoin deposits unavailable")
		return
	}
	transport.WriteJSON(writer, 200, protocol.BitcoinDepositsResponse{Deposits: deposits})
}

func bitcoinDepositsSweep(server *Server, ctx context.Context) error {
	if !bitcoinWalletConfigured(server.Cfg) {
		return errors.New("Bitcoin Wasabi receiving is not configured")
	}
	server.BitcoinWalletMutex.Lock()
	defer server.BitcoinWalletMutex.Unlock()
	identity, err := bitcoinWalletIdentity(ctx, server.Cfg)
	if err != nil {
		return err
	}
	before, height, err := bitcoinWalletStatus(ctx, server.Cfg)
	if err != nil {
		return err
	}
	// Wasabi listcoins calls CoinsRegistry.AsAllCoinsView(), including its
	// spent registry. SpentBy is deliberately not an invalidation condition:
	// an ordinary send or coinjoin leaves the incoming payment confirmed.
	var coins []bitcoinCoin
	if err := bitcoinWalletRequest(ctx, server.Cfg, "listcoins", []any{}, &coins); err != nil {
		return err
	}
	if coins == nil {
		return errors.New("Wasabi listcoins must return an array")
	}
	after, _, err := bitcoinWalletStatus(ctx, server.Cfg)
	if err != nil {
		return err
	}
	if before.Height != after.Height || before.Hash != after.Hash {
		return errors.New("Wasabi tip changed during deposit scan")
	}
	observations := make(map[string]bitcoinCoin)
	for _, coin := range coins {
		if !bitcoinHashValid(coin.TxID) || coin.Index < 0 || coin.Index > 4294967295 || coin.Amount <= 0 || coin.Amount > bitcoinMaximumSats ||
			coin.Address == "" || coin.Confirmations < 0 || coin.Confirmations > height || coin.Confirmed != (coin.Confirmations > 0) {
			return errors.New("malformed Wasabi coin observation")
		}
		key := bitcoinOutpoint(coin.TxID, coin.Index)
		if previous, found := observations[key]; found && previous != coin {
			return errors.New("conflicting Wasabi outpoint observations")
		}
		observations[key] = coin
	}
	rate, _ := bitcoinFundingRate(server.Cfg, time.Now().Unix())
	return bitcoinApplySnapshot(ctx, server.Store.Database, server.Cfg, identity, height, observations, rate)
}

func startupRunBitcoin(server *Server, ctx context.Context) {
	seconds := server.Cfg.BitcoinReconcileSeconds
	if seconds < 1 || seconds > 2147483 {
		slog.Error("invalid Bitcoin reconcile interval")
		return
	}
	ticker := time.NewTicker(time.Duration(seconds) * time.Second)
	defer ticker.Stop()
	for {
		if err := bitcoinDepositsSweep(server, ctx); err != nil && ctx.Err() == nil {
			slog.Warn("Bitcoin deposit reconciliation failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
