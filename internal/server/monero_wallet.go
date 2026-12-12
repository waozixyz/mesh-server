package server

import (
	stdbytes "bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type WalletSubaddress struct {
	Major int `json:"major"`
	Minor int `json:"minor"`
}

type WalletTransfer struct {
	TxID            string           `json:"txid"`
	Amount          int64            `json:"amount"`
	Confirmations   int64            `json:"confirmations"`
	Height          int64            `json:"height"`
	UnlockTime      int64            `json:"unlock_time"`
	Locked          bool             `json:"locked"`
	DoubleSpendSeen bool             `json:"double_spend_seen"`
	SubaddrIndex    WalletSubaddress `json:"subaddr_index"`
}

type InvoicePaymentState struct {
	PaymentID       string
	SeenAtomic      int64
	ConfirmedAtomic int64
}

type InvoicePaymentResult struct {
	Value InvoicePaymentState
	Error error
}

type WalletAddressResult struct {
	Address string
	Index   int
	Error   error
}

type TokenUnitsResult struct {
	Value int64
	Error error
}

type RPCError = struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type RPCResponse = struct {
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

type RPCAddress = struct {
	Address      string `json:"address"`
	AddressIndex int    `json:"address_index"`
}

type DigestChallenge struct {
	Realm     string
	Nonce     string
	Qop       string
	Algorithm string
}

type DigestAuthorizationResult struct {
	Value string
	Error error
}

type InvoiceTransfers = struct {
	Incoming []WalletTransfer `json:"in"`
	Pool     []WalletTransfer `json:"pool"`
}

type RedirectPolicy func(*http.Request, []*http.Request) error

func moneroWalletSetRedirect(client *http.Client, policy RedirectPolicy) {
	client.CheckRedirect = policy
}

func moneroWalletLastResponse() error {
	return http.ErrUseLastResponse
}

func moneroWalletRejectRedirect(request *http.Request, previous []*http.Request) error {
	return moneroWalletLastResponse()
}

func moneroWalletSplitText(value string, separator string) []string {
	return strings.Split(value, separator)
}

func moneroWalletTrimText(value string) string {
	return strings.TrimSpace(value)
}

func moneroWalletToLowerText(value string) string {
	return strings.ToLower(value)
}

func moneroWalletRPCDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:32:32])
}

func moneroWalletSafeCredentialText(value string) bool {
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if octet < 32 || octet == 127 || octet == 34 || octet == 92 {
			return false
		}
	}
	return true
}

func moneroWalletChallengeValue(challenge string, name string) string {
	fields := moneroWalletSplitText(challenge, ",")
	var prefixParts [2]string
	prefixParts[0] = name
	prefixParts[1] = "="
	prefix := strings.Join(prefixParts[:2:2], "")
	for _, field := range fields {
		value := moneroWalletTrimText(field)
		if !strings.HasPrefix(value, prefix) {
			continue
		}
		value = moneroWalletTrimText(value[int64(len(prefix)):])
		if len(value) >= 2 && value[0] == 34 && value[(int64(len(value))-1)] == 34 {
			value = value[1:(int64(len(value)) - 1)]
		}
		return value
	}
	return ""
}

func moneroWalletParseDigestChallenge(headers http.Header) DigestChallenge {
	values := headers.Values("WWW-Authenticate")
	var challenge DigestChallenge
	for _, value := range values {
		if !strings.HasPrefix(moneroWalletToLowerText(value), "digest ") {
			continue
		}
		value = value[7:]
		challenge.Realm = moneroWalletChallengeValue(value, "realm")
		challenge.Nonce = moneroWalletChallengeValue(value, "nonce")
		challenge.Qop = moneroWalletChallengeValue(value, "qop")
		challenge.Algorithm = moneroWalletChallengeValue(value, "algorithm")
		if challenge.Algorithm != "SHA-256" {
			challenge = DigestChallenge{}
			continue
		}
		return challenge
	}
	return challenge
}

func moneroWalletDigestAuthorization(challenge DigestChallenge, method string, target string, user string, password string) DigestAuthorizationResult {
	var result DigestAuthorizationResult
	if challenge.Realm == "" || challenge.Nonce == "" || challenge.Algorithm != "SHA-256" || (challenge.Qop != "" && challenge.Qop != "auth") || !moneroWalletSafeCredentialText(challenge.Realm) || !moneroWalletSafeCredentialText(challenge.Nonce) {
		result.Error = errors.New("monero rpc digest challenge invalid")
		return result
	}
	var clientNonceBytes [16]uint8
	filled := signing.RandomFill(clientNonceBytes[:16:16])
	if filled.Error != nil {
		result.Error = filled.Error
		return result
	}
	clientNonce := hex.EncodeToString(clientNonceBytes[:16:16])
	ha1 := moneroWalletRPCDigest(fmt.Sprintf("%s:%s:%s", user, challenge.Realm, password))
	ha2 := moneroWalletRPCDigest(fmt.Sprintf("%s:%s", method, target))
	response := moneroWalletRPCDigest(fmt.Sprintf("%s:%s:%s:%s:%s:%s", ha1, challenge.Nonce, "00000001", clientNonce, "auth", ha2))
	result.Value = fmt.Sprintf("Digest username=\"%s\",realm=\"%s\",nonce=\"%s\",uri=\"%s\",algorithm=SHA-256,qop=auth,nc=00000001,cnonce=\"%s\",response=\"%s\"",
		user, challenge.Realm, challenge.Nonce, target, clientNonce, response)
	return result
}

func moneroWalletCollectTransfers(state *InvoicePaymentState, seen map[string]bool, identifiers []string, transfers []WalletTransfer, configuration settings.Config, invoice protocol.MoneroInvoiceResponse) []string {
	for _, transfer := range transfers {
		if transfer.TxID == "" || transfer.Amount <= 0 || transfer.SubaddrIndex.Major != 0 || transfer.SubaddrIndex.Minor != invoice.AddressIndex {
			continue
		}
		if seen[transfer.TxID] {
			continue
		}
		if seen == nil {
			seen = make(map[string]bool)
		}
		seen[transfer.TxID] = true
		state.SeenAtomic += transfer.Amount
		identifiers = append(identifiers, transfer.TxID)
		if transfer.DoubleSpendSeen {
			continue
		}
		if transfer.Confirmations >= moneroWalletConfirmationsRequired(configuration) && !transfer.Locked && transfer.UnlockTime == 0 {
			state.ConfirmedAtomic += transfer.Amount
		}
	}
	return identifiers
}

func moneroWalletValidRate(configuration settings.Config) bool {
	return configuration.MoneroRateAtomicAmount > 0 && configuration.MoneroRateTokenUnits > 0
}

func moneroWalletConfirmationsRequired(configuration settings.Config) int64 {
	if configuration.MoneroConfirmationsRequired > 0 {
		return configuration.MoneroConfirmationsRequired
	}
	return 10
}

func moneroWalletFinalityConfirmations(configuration settings.Config) int64 {
	required := moneroWalletConfirmationsRequired(configuration)
	if required > 9223372036854775747 {
		return 9223372036854775807
	}
	return required + 60
}

func moneroWalletValidateRPCConfiguration(configuration settings.Config) error {
	target := moneroWalletTrimText(configuration.MoneroWalletRPCURL)
	if target == "" {
		return errors.New("monero rpc url required")
	}
	parsed := netutil.UrlParse(target)
	if parsed.Error != nil {
		return errors.New("monero rpc url invalid")
	}
	scheme := moneroWalletToLowerText(parsed.Value.Scheme)
	if scheme != "http" && scheme != "https" {
		return errors.New("monero rpc transport invalid")
	}
	host := parsed.Value.Host
	split := netutil.SplitHostPort(host)
	if split.Error == nil {
		host = split.Host
	}
	ip := net.ParseIP(host)
	loopback := netutil.ValidIP(ip) && ip.IsLoopback()
	if !loopback && scheme != "https" {
		return errors.New("monero rpc transport invalid")
	}
	if (configuration.MoneroWalletRPCUser == "") != (configuration.MoneroWalletRPCPassword == "") {
		return errors.New("monero rpc credentials incomplete")
	}
	if configuration.MoneroWalletRPCUser != "" && (!moneroWalletSafeCredentialText(configuration.MoneroWalletRPCUser) || !moneroWalletSafeCredentialText(configuration.MoneroWalletRPCPassword)) {
		return errors.New("monero rpc credentials invalid")
	}
	return nil
}

func moneroWalletMinimumAtomicAmount(configuration settings.Config) int64 {
	if configuration.MoneroMinimumAtomicAmount > 0 {
		return configuration.MoneroMinimumAtomicAmount
	}
	return 1
}

func moneroWalletTokenUnits(amount int64, rateAtomic int64, rateTokens int64) TokenUnitsResult {
	var result TokenUnitsResult
	if amount <= 0 || rateAtomic <= 0 || rateTokens <= 0 {
		result.Error = errors.New("invalid monero conversion")
		return result
	}
	value := big.NewInt(int64(0))
	value.Mul(big.NewInt(int64(amount)), big.NewInt(int64(rateTokens)))
	value.Div(value, big.NewInt(int64(rateAtomic)))
	if !value.IsInt64() {
		result.Error = errors.New("monero conversion overflow")
		return result
	}
	result.Value = value.Int64()
	return result
}

func moneroWalletAtomicAmount(units int64, rateAtomic int64, rateTokens int64) TokenUnitsResult {
	result := moneroWalletTokenUnits(units, rateTokens, rateAtomic)
	if result.Error != nil {
		return result
	}
	var credited TokenUnitsResult
	if result.Value > 0 {
		credited = moneroWalletTokenUnits(result.Value, rateAtomic, rateTokens)
		if credited.Error != nil {
			return credited
		}
	}
	if credited.Value < units {
		if result.Value == 9223372036854775807 {
			result.Error = errors.New("monero price overflow")
			return result
		}
		result.Value++
	}
	return result
}

func moneroWalletRequest(ctx context.Context, configuration settings.Config, method string, parameters map[string]any, output any, unavailable error) error {
	trustError := moneroWalletValidateRPCConfiguration(configuration)
	if trustError != nil {
		return trustError
	}
	envelope := make(map[string]any)
	envelope["jsonrpc"] = "2.0"
	envelope["id"] = "0"
	envelope["method"] = method
	envelope["params"] = parameters
	body := wire.MarshalJSON(envelope)
	var target [2]string
	target[0] = moneroWalletTrimText(configuration.MoneroWalletRPCURL)
	target[1] = "/json_rpc"
	request := netutil.HTTPNewRequest(ctx, "POST", strings.Join(target[:2:2], ""), stdbytes.NewReader(body.Value))
	if request.Error != nil {
		return request.Error
	}
	request.Value.Header.Set("Content-Type", "application/json")
	if configuration.MoneroWalletRPCUser != "" || configuration.MoneroWalletRPCPassword != "" {
		request.Value.SetBasicAuth(configuration.MoneroWalletRPCUser, configuration.MoneroWalletRPCPassword)
	}
	client := netutil.HTTPNewClient(15 * time.Second)
	moneroWalletSetRedirect(client, moneroWalletRejectRedirect)
	response := netutil.HTTPDo(client, request.Value)
	if response.Error != nil {
		return unavailable
	}
	stream := response.Value.Body
	defer dbutil.IgnoreCleanupError(stream.Close)
	bytes := transport.ReadAll(io.LimitReader(io.Reader(stream), 1048576))
	status := response.Value.StatusCode
	if status < 200 || status >= 300 {
		if status == 401 && configuration.MoneroWalletRPCUser != "" && configuration.MoneroWalletRPCPassword != "" {
			challenge := moneroWalletParseDigestChallenge(response.Value.Header)
			if challenge.Realm != "" || challenge.Nonce != "" {
				authorization := moneroWalletDigestAuthorization(challenge, "POST", request.Value.URL.RequestURI(), configuration.MoneroWalletRPCUser, configuration.MoneroWalletRPCPassword)
				if authorization.Error != nil {
					return authorization.Error
				}
				retry := netutil.HTTPNewRequest(ctx, "POST", strings.Join(target[:2:2], ""), stdbytes.NewReader(body.Value))
				if retry.Error != nil {
					return retry.Error
				}
				retry.Value.Header.Set("Content-Type", "application/json")
				retry.Value.SetBasicAuth(configuration.MoneroWalletRPCUser, configuration.MoneroWalletRPCPassword)
				retry.Value.Header.Set("Authorization", authorization.Value)
				retryResponse := netutil.HTTPDo(client, retry.Value)
				if retryResponse.Error != nil {
					return unavailable
				}
				retryStream := retryResponse.Value.Body
				defer dbutil.IgnoreCleanupError(retryStream.Close)
				retryBytes := transport.ReadAll(io.LimitReader(io.Reader(retryStream), 1048576))
				bytes = retryBytes
				response = retryResponse
				stream = retryStream
				status = retryResponse.Value.StatusCode
			}
		}
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("monero rpc status %d", int(status))
	}
	var wrapper RPCResponse
	decoded := json.Unmarshal(bytes.Value, &wrapper)
	if decoded != nil {
		return decoded
	}
	if wrapper.Error != nil {
		return fmt.Errorf("monero rpc error: %s", wrapper.Error.Message)
	}
	return json.Unmarshal([]byte(wrapper.Result), output)
}

func moneroWalletCreateAddress(ctx context.Context, configuration settings.Config, label string, unavailable error) WalletAddressResult {
	var result WalletAddressResult
	if configuration.MoneroWalletRPCURL == "" {
		result.Error = unavailable
		return result
	}
	parameters := make(map[string]any)
	parameters["account_index"] = 0
	parameters["label"] = label
	var address RPCAddress
	result.Error = moneroWalletRequest(ctx, configuration, "create_address", parameters, &address, unavailable)
	if result.Error != nil {
		return result
	}
	if address.Address == "" {
		result.Error = errors.New("monero rpc missing address")
		return result
	}
	result.Address = address.Address
	result.Index = address.AddressIndex
	return result
}

func moneroWalletInspectInvoice(ctx context.Context, configuration settings.Config, invoice protocol.MoneroInvoiceResponse, unavailable error) InvoicePaymentResult {
	var result InvoicePaymentResult
	if configuration.MoneroWalletRPCURL == "" {
		result.Error = unavailable
		return result
	}
	parameters := make(map[string]any)
	parameters["in"] = true
	parameters["pending"] = true
	parameters["pool"] = true
	parameters["failed"] = false
	parameters["account_index"] = 0
	var indices [1]int
	indices[0] = invoice.AddressIndex
	parameters["subaddr_indices"] = indices[:1:1]
	var transfers InvoiceTransfers
	result.Error = moneroWalletRequest(ctx, configuration, "get_transfers", parameters, &transfers, unavailable)
	if result.Error != nil {
		return result
	}
	seen := make(map[string]bool)
	identifiers := make([]string, 0)
	var state InvoicePaymentState
	identifiers = moneroWalletCollectTransfers(&state, seen, identifiers, transfers.Pool, configuration, invoice)
	identifiers = moneroWalletCollectTransfers(&state, seen, identifiers, transfers.Incoming, configuration, invoice)
	if len(identifiers) > 0 {
		sort.Strings(identifiers)
		var parts [3]string
		parts[0] = strings.Join(identifiers, "+")
		parts[1] = ":0:"
		parts[2] = strconv.Itoa(int(invoice.AddressIndex))
		state.PaymentID = strings.Join(parts[:3:3], "")
	}
	result.Value = state
	return result
}
