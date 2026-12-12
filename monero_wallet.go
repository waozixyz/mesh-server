package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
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
	Error Error
}

type WalletAddressResult struct {
	Address string
	Index   int
	Error   Error
}

type TokenUnitsResult struct {
	Value int64
	Error Error
}

type RPCError = struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type RPCResponse = struct {
	Result RawJSON   `json:"result"`
	Error  *RPCError `json:"error"`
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
	Error Error
}

type InvoiceTransfers = struct {
	Incoming []WalletTransfer `json:"in"`
	Pool     []WalletTransfer `json:"pool"`
}

type BigInteger = big.Int

type RedirectPolicy func(*Request, []*Request) Error

func moneroWalletSetRedirect(Client *Client, Policy RedirectPolicy) {
	Client.CheckRedirect = Policy
}

func moneroWalletLastResponse() Error {
	return http.ErrUseLastResponse
}

func moneroWalletResponseHeaders(Response *Response) HttpHeader {
	return Response.Header
}

func moneroWalletRejectRedirect(request *Request, previous []*Request) Error {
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

func moneroWalletParseDigestChallenge(headers HttpHeader) DigestChallenge {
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
		result.Error = errorsNew("monero rpc digest challenge invalid")
		return result
	}
	var clientNonceBytes [16]uint8
	filled := randomFill(clientNonceBytes[:16:16])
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

func moneroWalletCollectTransfers(state *InvoicePaymentState, seen map[string]bool, identifiers []string, transfers []WalletTransfer, configuration Config, invoice MoneroInvoiceResponse) []string {
	for _, transfer := range transfers {
		if transfer.TxID == "" || transfer.Amount <= 0 || transfer.SubaddrIndex.Major != 0 || transfer.SubaddrIndex.Minor != invoice.AddressIndex {
			continue
		}
		if seen[transfer.TxID] {
			continue
		}
		var value_3 = &seen
		value_4 := transfer.TxID
		value_5 := true
		if (*value_3) == nil {
			(*value_3) = make(map[string]bool)
		}
		(*value_3)[value_4] = value_5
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

func moneroWalletValidRate(configuration Config) bool {
	return configuration.MoneroRateAtomicAmount > 0 && configuration.MoneroRateTokenUnits > 0
}

func moneroWalletConfirmationsRequired(configuration Config) int64 {
	if configuration.MoneroConfirmationsRequired > 0 {
		return configuration.MoneroConfirmationsRequired
	}
	return 10
}

func moneroWalletFinalityConfirmations(configuration Config) int64 {
	required := moneroWalletConfirmationsRequired(configuration)
	if required > 9223372036854775747 {
		return 9223372036854775807
	}
	return required + 60
}

func moneroWalletValidateRPCConfiguration(configuration Config) Error {
	target := moneroWalletTrimText(configuration.MoneroWalletRPCURL)
	if target == "" {
		return errorsNew("monero rpc url required")
	}
	parsed := urlParse(target)
	if parsed.Error != nil {
		return errorsNew("monero rpc url invalid")
	}
	scheme := moneroWalletToLowerText(urlScheme(parsed.Value))
	if scheme != "http" && scheme != "https" {
		return errorsNew("monero rpc transport invalid")
	}
	host := urlHost(parsed.Value)
	split := netSplitHostPort(host)
	if split.Error == nil {
		host = split.Host
	}
	ip := netParseIP(host)
	loopback := netValidIP(ip) && netIsLoopback(ip)
	if !loopback && scheme != "https" {
		return errorsNew("monero rpc transport invalid")
	}
	if (configuration.MoneroWalletRPCUser == "") != (configuration.MoneroWalletRPCPassword == "") {
		return errorsNew("monero rpc credentials incomplete")
	}
	if configuration.MoneroWalletRPCUser != "" && (!moneroWalletSafeCredentialText(configuration.MoneroWalletRPCUser) || !moneroWalletSafeCredentialText(configuration.MoneroWalletRPCPassword)) {
		return errorsNew("monero rpc credentials invalid")
	}
	return nil
}

func moneroWalletMinimumAtomicAmount(configuration Config) int64 {
	if configuration.MoneroMinimumAtomicAmount > 0 {
		return configuration.MoneroMinimumAtomicAmount
	}
	return 1
}

func moneroWalletTokenUnits(amount int64, rateAtomic int64, rateTokens int64) TokenUnitsResult {
	var result TokenUnitsResult
	if amount <= 0 || rateAtomic <= 0 || rateTokens <= 0 {
		result.Error = errorsNew("invalid monero conversion")
		return result
	}
	value := big.NewInt(int64(0))
	value.Mul(big.NewInt(int64(amount)), big.NewInt(int64(rateTokens)))
	value.Div(value, big.NewInt(int64(rateAtomic)))
	if !value.IsInt64() {
		result.Error = errorsNew("monero conversion overflow")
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
			result.Error = errorsNew("monero price overflow")
			return result
		}
		result.Value++
	}
	return result
}

func moneroWalletRequest(context Context, configuration Config, method string, parameters map[string]any, output any, unavailable Error) Error {
	trustError := moneroWalletValidateRPCConfiguration(configuration)
	if trustError != nil {
		return trustError
	}
	var envelope map[string]any
	var value_0 = &envelope
	if (*value_0) == nil {
		(*value_0) = make(map[string]any)
	}
	var value_1 = &envelope
	value_2 := "jsonrpc"
	var value_3 any = "2.0"
	if (*value_1) == nil {
		(*value_1) = make(map[string]any)
	}
	(*value_1)[value_2] = value_3
	var value_4 = &envelope
	value_5 := "id"
	var value_6 any = "0"
	if (*value_4) == nil {
		(*value_4) = make(map[string]any)
	}
	(*value_4)[value_5] = value_6
	var value_7 = &envelope
	value_8 := "method"
	var value_9 any = method
	if (*value_7) == nil {
		(*value_7) = make(map[string]any)
	}
	(*value_7)[value_8] = value_9
	var value_10 = &envelope
	value_11 := "params"
	var value_12 any = parameters
	if (*value_10) == nil {
		(*value_10) = make(map[string]any)
	}
	(*value_10)[value_11] = value_12
	body := jsonMarshal(envelope)
	var target [2]string
	value_13 := &(target[0])
	(*value_13) = moneroWalletTrimText(configuration.MoneroWalletRPCURL)
	target[1] = "/json_rpc"
	request := httpNewRequest(context, "POST", strings.Join(target[:2:2], ""), ioFromBytes(body.Value))
	if request.Error != nil {
		return request.Error
	}
	httpSetHeader(httpHeaders(request.Value), "Content-Type", "application/json")
	if configuration.MoneroWalletRPCUser != "" || configuration.MoneroWalletRPCPassword != "" {
		request.Value.SetBasicAuth(configuration.MoneroWalletRPCUser, configuration.MoneroWalletRPCPassword)
	}
	client := httpNewClient(Duration(15000000000))
	moneroWalletSetRedirect(client, moneroWalletRejectRedirect)
	response := httpDo(client, request.Value)
	if response.Error != nil {
		return unavailable
	}
	stream := httpResponseBody(response.Value)
	defer ignoreCleanupError(stream.Close)
	bytes := ioReadAll(ioLimitReader(Reader(stream), 1048576))
	status := httpStatusCode(response.Value)
	if status < 200 || status >= 300 {
		if status == 401 && configuration.MoneroWalletRPCUser != "" && configuration.MoneroWalletRPCPassword != "" {
			challenge := moneroWalletParseDigestChallenge(moneroWalletResponseHeaders(response.Value))
			if challenge.Realm != "" || challenge.Nonce != "" {
				authorization := moneroWalletDigestAuthorization(challenge, "POST", httpRequestURL(request.Value).RequestURI(), configuration.MoneroWalletRPCUser, configuration.MoneroWalletRPCPassword)
				if authorization.Error != nil {
					return authorization.Error
				}
				retry := httpNewRequest(context, "POST", strings.Join(target[:2:2], ""), ioFromBytes(body.Value))
				if retry.Error != nil {
					return retry.Error
				}
				httpSetHeader(httpHeaders(retry.Value), "Content-Type", "application/json")
				retry.Value.SetBasicAuth(configuration.MoneroWalletRPCUser, configuration.MoneroWalletRPCPassword)
				httpSetHeader(httpHeaders(retry.Value), "Authorization", authorization.Value)
				retryResponse := httpDo(client, retry.Value)
				if retryResponse.Error != nil {
					return unavailable
				}
				retryStream := httpResponseBody(retryResponse.Value)
				defer ignoreCleanupError(retryStream.Close)
				retryBytes := ioReadAll(ioLimitReader(Reader(retryStream), 1048576))
				bytes = retryBytes
				response = retryResponse
				stream = retryStream
				status = httpStatusCode(retryResponse.Value)
			}
		}
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("monero rpc status %d", int(status))
	}
	var wrapper RPCResponse
	decoded := jsonUnmarshal(bytes.Value, &wrapper)
	if decoded != nil {
		return decoded
	}
	if wrapper.Error != nil {
		return fmt.Errorf("monero rpc error: %s", wrapper.Error.Message)
	}
	return jsonUnmarshal([]byte(wrapper.Result), output)
}

func moneroWalletCreateAddress(context Context, configuration Config, label string, unavailable Error) WalletAddressResult {
	var result WalletAddressResult
	if configuration.MoneroWalletRPCURL == "" {
		result.Error = unavailable
		return result
	}
	var parameters map[string]any
	var value_1 = &parameters
	if (*value_1) == nil {
		(*value_1) = make(map[string]any)
	}
	var value_2 = &parameters
	value_3 := "account_index"
	var value_4 any = 0
	if (*value_2) == nil {
		(*value_2) = make(map[string]any)
	}
	(*value_2)[value_3] = value_4
	var value_5 = &parameters
	value_6 := "label"
	var value_7 any = label
	if (*value_5) == nil {
		(*value_5) = make(map[string]any)
	}
	(*value_5)[value_6] = value_7
	var address RPCAddress
	result.Error = moneroWalletRequest(context, configuration, "create_address", parameters, &address, unavailable)
	if result.Error != nil {
		return result
	}
	if address.Address == "" {
		result.Error = errorsNew("monero rpc missing address")
		return result
	}
	result.Address = address.Address
	result.Index = address.AddressIndex
	return result
}

func moneroWalletInspectInvoice(context Context, configuration Config, invoice MoneroInvoiceResponse, unavailable Error) InvoicePaymentResult {
	var result InvoicePaymentResult
	if configuration.MoneroWalletRPCURL == "" {
		result.Error = unavailable
		return result
	}
	var parameters map[string]any
	var value_1 = &parameters
	if (*value_1) == nil {
		(*value_1) = make(map[string]any)
	}
	var value_2 = &parameters
	value_3 := "in"
	var value_4 any = true
	if (*value_2) == nil {
		(*value_2) = make(map[string]any)
	}
	(*value_2)[value_3] = value_4
	var value_5 = &parameters
	value_6 := "pending"
	var value_7 any = true
	if (*value_5) == nil {
		(*value_5) = make(map[string]any)
	}
	(*value_5)[value_6] = value_7
	var value_8 = &parameters
	value_9 := "pool"
	var value_10 any = true
	if (*value_8) == nil {
		(*value_8) = make(map[string]any)
	}
	(*value_8)[value_9] = value_10
	var value_11 = &parameters
	value_12 := "failed"
	var value_13 any = false
	if (*value_11) == nil {
		(*value_11) = make(map[string]any)
	}
	(*value_11)[value_12] = value_13
	var value_14 = &parameters
	value_15 := "account_index"
	var value_16 any = 0
	if (*value_14) == nil {
		(*value_14) = make(map[string]any)
	}
	(*value_14)[value_15] = value_16
	var indices [1]int
	indices[0] = invoice.AddressIndex
	var value_18 = &parameters
	value_19 := "subaddr_indices"
	var value_20 any = indices[:1:1]
	if (*value_18) == nil {
		(*value_18) = make(map[string]any)
	}
	(*value_18)[value_19] = value_20
	var transfers InvoiceTransfers
	result.Error = moneroWalletRequest(context, configuration, "get_transfers", parameters, &transfers, unavailable)
	if result.Error != nil {
		return result
	}
	var seen map[string]bool
	var value_22 = &seen
	if (*value_22) == nil {
		(*value_22) = make(map[string]bool)
	}
	identifiers := make([]string, 0)
	var state InvoicePaymentState
	identifiers = moneroWalletCollectTransfers(&state, seen, identifiers, transfers.Pool, configuration, invoice)
	identifiers = moneroWalletCollectTransfers(&state, seen, identifiers, transfers.Incoming, configuration, invoice)
	if len(identifiers) > 0 {
		sort.Strings(identifiers)
		var parts [3]string
		value_23 := &(parts[0])
		(*value_23) = strings.Join(identifiers, "+")
		parts[1] = ":0:"
		value_26 := &(parts[2])
		(*value_26) = strconv.Itoa(int(invoice.AddressIndex))
		state.PaymentID = strings.Join(parts[:3:3], "")
	}
	result.Value = state
	return result
}
