package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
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

type bitcoinStatus struct {
	Height      string `json:"bestBlockchainHeight"`
	Hash        string `json:"bestBlockchainHash"`
	FiltersLeft *int64 `json:"filtersLeft"`
	Network     string `json:"network"`
}

type bitcoinWalletInfo struct {
	Name        string `json:"walletName"`
	Fingerprint string `json:"masterKeyFingerprint"`
	Loaded      *bool  `json:"loaded"`
	State       string `json:"state"`
	WatchOnly   *bool  `json:"isWatchOnly"`
	Hardware    *bool  `json:"isHardwareWallet"`
}

func bitcoinWalletConfigured(cfg settings.Config) bool {
	return cfg.BitcoinNetwork == "mainnet" && cfg.BitcoinWalletRPCURL != "" &&
		cfg.BitcoinWalletRPCUser != "" && cfg.BitcoinWalletRPCPassword != "" &&
		cfg.BitcoinConfirmationsRequired > 0 && cfg.BitcoinMinimumAtomicAmount > 0 &&
		cfg.BitcoinMinimumAtomicAmount <= bitcoinMaximumSats
}

// This is Wasabi's native RPC, with the existing wallet selected in the URL.
// Never retry an allocation: an ambiguous HTTP failure may have allocated a key.
func bitcoinWalletRequest(ctx context.Context, cfg settings.Config, method string, params any, result any) error {
	endpoint, err := url.Parse(cfg.BitcoinWalletRPCURL)
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Scheme != "http" && endpoint.Scheme != "https") || strings.Trim(endpoint.Path, "/") == "" {
		return errors.New("bitcoin RPC requires an explicit Wasabi wallet URL")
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

func bitcoinWalletIdentity(ctx context.Context, cfg settings.Config) (string, error) {
	var info bitcoinWalletInfo
	if err := bitcoinWalletRequest(ctx, cfg, "getwalletinfo", []any{}, &info); err != nil {
		return "", err
	}
	loaded := info.Loaded != nil && *info.Loaded
	// Wasabi 2.x exposes State; current Wasabi exposes loaded. Both are native fields.
	if info.Loaded == nil {
		loaded = info.State == "Started"
	}
	if !loaded || info.Name == "" || len(info.Fingerprint) != 8 || info.WatchOnly == nil || *info.WatchOnly || info.Hardware == nil || *info.Hardware {
		return "", errors.New("bitcoin receiving requires the loaded full Wasabi wallet")
	}
	if _, err := hex.DecodeString(info.Fingerprint); err != nil {
		return "", errors.New("invalid Wasabi wallet identity")
	}
	endpoint, _ := url.Parse(cfg.BitcoinWalletRPCURL)
	name, err := url.PathUnescape(strings.Trim(endpoint.EscapedPath(), "/"))
	if err != nil || name != info.Name {
		return "", errors.New("wasabi selected wallet mismatch")
	}
	digest := sha256.Sum256([]byte(cfg.BitcoinNetwork + ":" + info.Name + ":" + info.Fingerprint))
	return hex.EncodeToString(digest[:]), nil
}

func bitcoinWalletStatus(ctx context.Context, cfg settings.Config) (bitcoinStatus, int64, error) {
	var status bitcoinStatus
	if err := bitcoinWalletRequest(ctx, cfg, "getstatus", []any{}, &status); err != nil {
		return status, 0, err
	}
	height, err := strconv.ParseInt(status.Height, 10, 64)
	if err != nil || height <= 0 || !bitcoinHashValid(status.Hash) || status.FiltersLeft == nil || *status.FiltersLeft != 0 || status.Network != "Main" {
		return status, 0, errors.New("wasabi mainnet filters are not synchronized")
	}
	return status, height, nil
}

func bitcoinHashValid(hash string) bool {
	if len(hash) != 64 || hash != strings.ToLower(hash) {
		return false
	}
	_, err := hex.DecodeString(hash)
	return err == nil
}

// getnewaddress(label,false) produces native SegWit v0 P2WPKH. Check its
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
