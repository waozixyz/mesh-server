package server

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"mesh/internal/protocol"
	"mesh/internal/settings"
)

const bitcoinMaximumSats int64 = 2100000000000000
const bitcoinSafeInteger int64 = 9007199254740991

type bitcoinCoin struct {
	TxID          string `json:"txid"`
	Index         int64  `json:"index"`
	Amount        int64  `json:"amount"`
	Address       string `json:"address"`
	Confirmed     bool   `json:"confirmed"`
	Confirmations int64  `json:"confirmations"`
	SpentBy       string `json:"spentBy"`
}

type bitcoinSnapshot struct {
	Version      int           `json:"version"`
	Network      string        `json:"network"`
	WalletID     string        `json:"wallet_id"`
	Synchronized bool          `json:"synchronized"`
	Complete     bool          `json:"complete"`
	Height       int64         `json:"processed_height"`
	Hash         string        `json:"processed_hash"`
	Coins        []bitcoinCoin `json:"coins"`
}

func bitcoinWalletConfigured(cfg settings.Config) bool {
	return cfg.BitcoinBackend == "electrum" && filepath.IsAbs(cfg.BitcoinWalletPath) && cfg.BitcoinNetwork == "mainnet" && cfg.BitcoinWalletRPCURL != "" &&
		cfg.BitcoinWalletRPCUser != "" && cfg.BitcoinWalletRPCPassword != "" &&
		cfg.BitcoinConfirmationsRequired > 0 && cfg.BitcoinMinimumAtomicAmount > 0 &&
		cfg.BitcoinMinimumAtomicAmount <= bitcoinMaximumSats
}

// Electrum uses authenticated daemon RPC with explicit wallet_path parameters.
// Never retry an allocation: an ambiguous HTTP failure may have allocated a key.
func bitcoinWalletRequest(ctx context.Context, cfg settings.Config, method string, params any, result any) error {
	endpoint, err := url.Parse(cfg.BitcoinWalletRPCURL)
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Scheme != "http" && endpoint.Scheme != "https") || strings.Trim(endpoint.Path, "/") != "" {
		return errors.New("bitcoin RPC requires an Electrum daemon URL without a wallet path")
	}
	payload, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "mesh-bitcoin", "method": method, "params": params})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(payload))
	if err != nil {
		return errors.New("invalid Bitcoin RPC request")
	}
	request.Header.Set("Content-Type", "application/json")
	request.SetBasicAuth(cfg.BitcoinWalletRPCUser, cfg.BitcoinWalletRPCPassword)
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("bitcoin wallet RPC unavailable")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("bitcoin wallet RPC HTTP status %d", response.StatusCode)
	}
	const maximum = 32 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, maximum+1))
	if err != nil {
		return errors.New("bitcoin wallet RPC read failed")
	}
	if len(data) > maximum {
		return errors.New("bitcoin wallet RPC result too large")
	}
	var reply struct {
		Version string          `json:"jsonrpc"`
		ID      string          `json:"id"`
		Result  json.RawMessage `json:"result"`
		Error   *RPCError       `json:"error"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return errors.New("invalid Bitcoin wallet RPC response")
	}
	if reply.Error != nil {
		return fmt.Errorf("bitcoin wallet RPC %s failed (%d)", method, reply.Error.Code)
	}
	if reply.Version != "2.0" || reply.ID != "mesh-bitcoin" || len(reply.Result) == 0 || string(reply.Result) == "null" {
		return errors.New("incomplete Bitcoin wallet RPC response")
	}
	if err := json.Unmarshal(reply.Result, result); err != nil {
		return errors.New("malformed Bitcoin wallet RPC result")
	}
	return nil
}

func bitcoinWalletSnapshot(ctx context.Context, cfg settings.Config) (bitcoinSnapshot, error) {
	var snapshot bitcoinSnapshot
	err := bitcoinWalletRequest(ctx, cfg, "mesh_deposit_snapshot", map[string]any{"wallet_path": cfg.BitcoinWalletPath}, &snapshot)
	if err != nil {
		return snapshot, err
	}
	if snapshot.Version != 1 || snapshot.Network != "mainnet" || !snapshot.Synchronized || !snapshot.Complete || snapshot.Height <= 0 || !bitcoinHashValid(snapshot.Hash) || !bitcoinHashValid(snapshot.WalletID) || snapshot.Coins == nil {
		return snapshot, errors.New("incomplete Electrum processed wallet snapshot")
	}
	return snapshot, nil
}

func bitcoinWalletIdentity(ctx context.Context, cfg settings.Config) (string, error) {
	// Handing out an address needs the wallet's name only, not its payments.
	var named struct {
		Network  string `json:"network"`
		WalletID string `json:"wallet_id"`
	}
	err := bitcoinWalletRequest(ctx, cfg, "mesh_deposit_identity", map[string]any{"wallet_path": cfg.BitcoinWalletPath}, &named)
	if err != nil {
		return "", err
	}
	if named.Network != "mainnet" || !bitcoinHashValid(named.WalletID) {
		return "", errors.New("invalid Electrum wallet identity")
	}
	return named.WalletID, nil
}

func bitcoinHashValid(hash string) bool {
	if len(hash) != 64 || hash != strings.ToLower(hash) {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

// The deposit plugin allocates native SegWit v0 P2WPKH. Check its
// mainnet Bech32 checksum and 20-byte witness program before returning it.
func bitcoinAddressValid(address string) bool {
	if len(address) != 42 || !strings.HasPrefix(address, "bc1q") || strings.ToLower(address) != address {
		return false
	}
	const alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	values := []byte{3, 3, 0, 2, 3} // Bech32 HRP expansion for bc.
	for _, c := range address[3:] {
		index := strings.IndexRune(alphabet, c)
		if index < 0 {
			return false
		}
		values = append(values, byte(index))
	}
	checksum := uint32(1)
	generators := [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}
	for _, value := range values {
		top := checksum >> 25
		checksum = (checksum&0x1ffffff)<<5 ^ uint32(value)
		for bit, generator := range generators {
			if (top>>bit)&1 != 0 {
				checksum ^= generator
			}
		}
	}
	return checksum == 1
}

func bitcoinFundingRate(cfg settings.Config, now int64) (protocol.BitcoinRate, error) {
	btc := exchangeRateCurrentMarket(now, btcMarket)
	xmr := exchangeRateCurrentMarket(now, xmrMarket)
	return bitcoinFundingRatio(cfg, btc.Cents, xmr.Cents)
}

func bitcoinFundingRatio(cfg settings.Config, btcCents, xmrCents int64) (protocol.BitcoinRate, error) {
	var rate protocol.BitcoinRate
	if btcCents <= 0 || xmrCents <= 0 || cfg.MoneroRateAtomicAmount <= 0 || cfg.MoneroRateTokenUnits <= 0 {
		return rate, errors.New("bitcoin funding rates unavailable")
	}
	numerator := new(big.Int)
	denominator := new(big.Int)
	// The configured ratio is token units per MoneroRateAtomicAmount piconero.
	numerator.SetInt64(btcCents)
	numerator.Mul(numerator, big.NewInt(1000000000000))
	numerator.Mul(numerator, big.NewInt(cfg.MoneroRateTokenUnits))
	denominator.SetInt64(100000000)
	denominator.Mul(denominator, big.NewInt(xmrCents))
	denominator.Mul(denominator, big.NewInt(cfg.MoneroRateAtomicAmount))
	divisor := new(big.Int).GCD(nil, nil, numerator, denominator)
	numerator.Quo(numerator, divisor)
	denominator.Quo(denominator, divisor)
	if !numerator.IsInt64() || !denominator.IsInt64() || numerator.Int64() > bitcoinSafeInteger || denominator.Int64() > bitcoinSafeInteger {
		return rate, errors.New("bitcoin funding ratio exceeds exact client integer range")
	}
	rate.AtomicAmount = denominator.Int64()
	rate.TokenUnits = numerator.Int64()
	return rate, nil
}

func bitcoinTokenUnits(amount int64, rate protocol.BitcoinRate) (int64, error) {
	if amount <= 0 || amount > bitcoinMaximumSats || rate.AtomicAmount <= 0 || rate.TokenUnits <= 0 {
		return 0, errors.New("invalid Bitcoin conversion")
	}
	units := new(big.Int).Mul(big.NewInt(amount), big.NewInt(rate.TokenUnits))
	units.Quo(units, big.NewInt(rate.AtomicAmount))
	if !units.IsInt64() {
		return 0, errors.New("bitcoin conversion overflow")
	}
	return units.Int64(), nil
}
