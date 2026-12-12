package server

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/ledger"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type AccessTokenResult struct {
	Value string
	Error error
}

type GooglePurchaseResult struct {
	Quantity              int64
	RefundableQuantity    int64
	HasRefundableQuantity bool
	PaymentKind           string
	PaymentID             string
	AccountBinding        string
	OrderID               string
	PurchaseState         int
	ConsumptionState      int
	Value                 string
	Error                 error
}

type GoogleVoidedPage struct {
	NextPageToken string `json:"nextPageToken,omitempty"`
}

type GoogleVoidedPurchase struct {
	PurchaseToken    string `json:"purchaseToken"`
	OrderID          string `json:"orderId"`
	VoidedTimeMillis int64  `json:"voidedTimeMillis,string"`
	VoidedQuantity   int64  `json:"voidedQuantity"`
	VoidedSource     int    `json:"voidedSource"`
	VoidedState      int    `json:"voidedState"`
}

type GoogleVoidedResponse struct {
	TokenPagination GoogleVoidedPage       `json:"tokenPagination"`
	VoidedPurchases []GoogleVoidedPurchase `json:"voidedPurchases"`
}

type GoogleVoidedResult struct {
	Value []GoogleVoidedPurchase
	Error error
}

type GoogleServiceAccount struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

type GoogleOAuthClient struct {
	ClientID     string   `json:"client_id"`
	ClientSecret string   `json:"client_secret"`
	TokenURI     string   `json:"token_uri"`
	RedirectURIs []string `json:"redirect_uris"`
}

type GoogleOAuthClientFile struct {
	Web       GoogleOAuthClient `json:"web"`
	Installed GoogleOAuthClient `json:"installed"`
}

type PurchasePayload = struct {
	RefundableQuantity          *int64 `json:"refundableQuantity"`
	Quantity                    *int64 `json:"quantity"`
	PurchaseState               *int   `json:"purchaseState"`
	ConsumptionState            *int   `json:"consumptionState"`
	AcknowledgementState        int    `json:"acknowledgementState"`
	PurchaseToken               string `json:"purchaseToken"`
	ObfuscatedExternalAccountId string `json:"obfuscatedExternalAccountId"`
	OrderID                     string `json:"orderId"`
	PurchaseType                *int   `json:"purchaseType,omitempty"`
}

type TokenPayload = struct {
	AccessToken string `json:"access_token"`
}

type googlePlayPEMResult struct {
	Value *pem.Block
	Rest  []byte
}

type googlePlayPrivateKeyResult struct {
	Value any
	Error error
}

type googlePlayRSAKeyResult struct {
	Value   *rsa.PrivateKey
	Present bool
}

type SignatureResult struct {
	Value []byte
	Error error
}

func googlePlayRawURL() *base64.Encoding {
	return base64.RawURLEncoding
}

func googlePlayDecodePEM(value []byte) googlePlayPEMResult {
	var result googlePlayPEMResult
	result.Value, result.Rest = pem.Decode(value)
	return result
}

func googlePlayParsePrivateKey(value []byte) googlePlayPrivateKeyResult {
	var result googlePlayPrivateKeyResult
	result.Value, result.Error = x509.ParsePKCS8PrivateKey(value)
	return result
}

func googlePlayAsRSAKey(value any) googlePlayRSAKeyResult {
	var result googlePlayRSAKeyResult
	result.Value, result.Present = value.(*rsa.PrivateKey)
	return result
}

func googlePlaySHA256() crypto.Hash {
	return crypto.SHA256
}

func googlePlaySign(random io.Reader, key *rsa.PrivateKey, hash crypto.Hash, digest []byte) SignatureResult {
	var result SignatureResult
	result.Value, result.Error = rsa.SignPKCS1v15(random, key, hash, digest)
	return result
}

var GoogleHTTPClient *http.Client
var GoogleAPIBaseURL = "https://androidpublisher.googleapis.com/androidpublisher/v3"

func googlePlayEndpoint(request protocol.GooglePurchaseVerifyRequest) string {
	var parts [7]string
	parts[0] = GoogleAPIBaseURL
	parts[1] = "/applications/"
	parts[2] = url.PathEscape(request.PackageName)
	parts[3] = "/purchases/products/"
	parts[4] = url.PathEscape(request.ProductID)
	parts[5] = "/tokens/"
	parts[6] = url.PathEscape(request.PurchaseToken)
	return strings.Join(parts[:7:7], "")
}

func googlePlayVoidedEndpoint(packageName string, sinceMillis int64, pageToken string) string {
	var parts [10]string
	parts[0] = GoogleAPIBaseURL
	parts[1] = "/applications/"
	parts[2] = url.PathEscape(packageName)
	parts[3] = "/purchases/voidedpurchases?includeQuantityBasedPartialRefund=true&maxResults=100&startTime="
	parts[4] = url.QueryEscape(strconv.FormatInt(int64(sinceMillis), 10))
	if pageToken != "" {
		parts[5] = "&token="
		parts[6] = url.QueryEscape(pageToken)
	}
	return strings.Join(parts[:10:10], "")
}

func googlePlayAuthorization(token string) string {
	var parts [2]string
	parts[0] = "Bearer "
	parts[1] = token
	return strings.Join(parts[:2:2], "")
}

func googlePlayBase64JSON(value any) string {
	encoded := wire.MarshalJSON(value)
	return googlePlayRawURL().EncodeToString(encoded.Value)
}

func googlePlayFormSet(form map[string][]string, name string, value string) {
	values := make([]string, 1)
	values[0] = value
	if form == nil {
		form = make(map[string][]string)
	}
	form[name] = values
}

func googlePlayRequestToken(ctx context.Context, target string, form map[string][]string, failure string) AccessTokenResult {
	var result AccessTokenResult
	body := url.Values(form).Encode()
	request := netutil.HTTPNewRequest(ctx, "POST", target, io.Reader(strings.NewReader(body)))
	result.Error = request.Error
	if result.Error != nil {
		return result
	}
	request.Value.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := netutil.HTTPDo(GoogleHTTPClient, request.Value)
	result.Error = response.Error
	if result.Error != nil {
		return result
	}
	stream := response.Value.Body
	defer dbutil.IgnoreCleanupError(stream.Close)
	bytes := transport.ReadAll(io.LimitReader(io.Reader(stream), 1048576))
	if bytes.Error != nil {
		result.Error = errors.New("invalid google token response")
		return result
	}
	status := response.Value.StatusCode
	if status < 200 || status >= 300 {
		result.Error = errors.New(failure)
		return result
	}
	var payload TokenPayload
	result.Error = json.Unmarshal(bytes.Value, &payload)
	if result.Error != nil {
		return result
	}
	if payload.AccessToken == "" {
		result.Error = errors.New("google oauth missing access token")
		return result
	}
	result.Value = payload.AccessToken
	return result
}

func googlePlayHasVerifier(configuration settings.Config) bool {
	return configuration.GoogleServiceAccountJSON != "" || configuration.GoogleOAuthClientJSON != "" && configuration.GoogleOAuthRefreshToken != ""
}

func googlePlayAccessToken(ctx context.Context, configuration settings.Config) AccessTokenResult {
	if configuration.GoogleServiceAccountJSON != "" {
		return googlePlayServiceAccountAccessToken(ctx, configuration.GoogleServiceAccountJSON)
	}
	return googlePlayRefreshAccessToken(ctx, configuration.GoogleOAuthClientJSON, configuration.GoogleOAuthRefreshToken)
}

func googlePlayServiceAccountAccessToken(ctx context.Context, raw string) AccessTokenResult {
	var result AccessTokenResult
	var account GoogleServiceAccount
	result.Error = json.Unmarshal([]byte(raw), &account)
	if result.Error != nil {
		return result
	}
	if account.TokenURI == "" {
		account.TokenURI = "https://oauth2.googleapis.com/token"
	}
	block := googlePlayDecodePEM([]byte(account.PrivateKey))
	if block.Value == nil {
		result.Error = errors.New("invalid google private key")
		return result
	}
	parsed := googlePlayParsePrivateKey(block.Value.Bytes)
	result.Error = parsed.Error
	if result.Error != nil {
		return result
	}
	key := googlePlayAsRSAKey(parsed.Value)
	if !key.Present {
		result.Error = errors.New("google private key must be rsa")
		return result
	}
	now := time.Now().Unix()
	header := map[string]string{"alg": "RS256", "typ": "JWT"}
	claims := map[string]any{
		"iss":   account.ClientEmail,
		"scope": "https://www.googleapis.com/auth/androidpublisher",
		"aud":   account.TokenURI,
		"iat":   now,
		"exp":   now + 3600,
	}
	var parts [3]string
	parts[0] = googlePlayBase64JSON(header)
	parts[1] = googlePlayBase64JSON(claims)
	message := strings.Join(parts[:2:2], ".")
	digest := sha256.Sum256([]byte(message))
	var random io.Reader
	signature := googlePlaySign(random, key.Value, googlePlaySHA256(), digest[:32:32])
	result.Error = signature.Error
	if result.Error != nil {
		return result
	}
	parts[2] = googlePlayRawURL().EncodeToString(signature.Value)
	form := make(map[string][]string)
	googlePlayFormSet(form, "grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	googlePlayFormSet(form, "assertion", strings.Join(parts[:3:3], "."))
	return googlePlayRequestToken(ctx, account.TokenURI, form, "google oauth rejected")
}

func googlePlayRefreshAccessToken(ctx context.Context, rawClient string, refreshToken string) AccessTokenResult {
	var result AccessTokenResult
	var file GoogleOAuthClientFile
	result.Error = json.Unmarshal([]byte(rawClient), &file)
	if result.Error != nil {
		return result
	}
	client := file.Web
	if client.ClientID == "" {
		client = file.Installed
	}
	if client.ClientID == "" || client.ClientSecret == "" {
		result.Error = errors.New("invalid google oauth client")
		return result
	}
	if client.TokenURI == "" {
		client.TokenURI = "https://oauth2.googleapis.com/token"
	}
	form := make(map[string][]string)
	googlePlayFormSet(form, "grant_type", "refresh_token")
	googlePlayFormSet(form, "client_id", client.ClientID)
	googlePlayFormSet(form, "client_secret", client.ClientSecret)
	googlePlayFormSet(form, "refresh_token", strings.TrimSpace(refreshToken))
	return googlePlayRequestToken(ctx, client.TokenURI, form, "google oauth refresh rejected")
}

func googlePlayVerifyPurchase(ctx context.Context, configuration settings.Config, purchase protocol.GooglePurchaseVerifyRequest) GooglePurchaseResult {
	result := googlePlayInspectPurchase(ctx, configuration, purchase)
	if result.Error != nil {
		return result
	}
	if result.PurchaseState != 0 {
		result.Error = errors.New("google purchase is not purchased")
		return result
	}
	if result.ConsumptionState == 1 {
		result.Error = errors.New("google purchase already consumed")
		return result
	}
	return result
}

func googlePlayAccountBinding(accountID string) string {
	return signing.SHA256Hex([]byte(accountID))
}

func googlePlayInspectPurchase(ctx context.Context, configuration settings.Config, purchase protocol.GooglePurchaseVerifyRequest) GooglePurchaseResult {
	var result GooglePurchaseResult
	if !googlePlayHasVerifier(configuration) {
		result.Error = ledger.ErrPaymentUnavailable
		return result
	}
	token := googlePlayAccessToken(ctx, configuration)
	if token.Error != nil {
		result.Error = ledger.ErrPaymentUnavailable
		return result
	}
	var body io.Reader
	request := netutil.HTTPNewRequest(ctx, "GET", googlePlayEndpoint(purchase), body)
	result.Error = request.Error
	if result.Error != nil {
		return result
	}
	request.Value.Header.Set("Authorization", googlePlayAuthorization(token.Value))
	response := netutil.HTTPDo(GoogleHTTPClient, request.Value)
	if response.Error != nil {
		result.Error = ledger.ErrPaymentUnavailable
		return result
	}
	stream := response.Value.Body
	defer dbutil.IgnoreCleanupError(stream.Close)
	bytes := transport.ReadAll(io.LimitReader(io.Reader(stream), 1048576))
	status := response.Value.StatusCode
	if bytes.Error != nil {
		result.Error = errors.New("invalid google purchase response")
		return result
	}
	if status < 200 || status >= 300 {
		result.Error = errors.New("google purchase rejected")
		return result
	}
	var payload PurchasePayload
	result.Error = json.Unmarshal(bytes.Value, &payload)
	if result.Error != nil {
		result.Error = errors.New("invalid google purchase response")
		return result
	}
	if payload.PurchaseState == nil || payload.ConsumptionState == nil {
		result.Error = errors.New("invalid google purchase response")
		return result
	}
	result.PurchaseState = *(payload.PurchaseState)
	result.ConsumptionState = *(payload.ConsumptionState)
	if result.PurchaseState < 0 || result.PurchaseState > 2 || result.ConsumptionState < 0 || result.ConsumptionState > 1 {
		result.Error = errors.New("invalid google purchase response")
		return result
	}
	result.Quantity = 1
	if payload.Quantity != nil {
		result.Quantity = *(payload.Quantity)
	}
	if result.Quantity < 1 || result.Quantity > 2147483647 {
		result.Error = errors.New("invalid google purchase quantity")
		return result
	}
	result.RefundableQuantity = result.Quantity
	result.HasRefundableQuantity = payload.RefundableQuantity != nil
	if result.HasRefundableQuantity {
		result.RefundableQuantity = *(payload.RefundableQuantity)
	}
	if result.Quantity > 1 && !result.HasRefundableQuantity {
		result.Error = errors.New("google multi-quantity purchase missing net proof")
		return result
	}
	if result.RefundableQuantity < 0 || result.RefundableQuantity > result.Quantity {
		result.Error = errors.New("invalid google refundable quantity")
		return result
	}
	result.PaymentKind = "paid"
	if payload.PurchaseType != nil {
		kind := *(payload.PurchaseType)
		switch kind {
		case 0:
			result.PaymentKind = "test"
		case 1:
			result.PaymentKind = "promo"
		case 2:
			result.PaymentKind = "rewarded"
		default:
			result.Error = errors.New("unknown google purchase type")
			return result
		}
	}
	result.OrderID = payload.OrderID
	result.AccountBinding = payload.ObfuscatedExternalAccountId
	result.PaymentID = payload.PurchaseToken
	if result.PaymentID == "" {
		result.PaymentID = purchase.PurchaseToken
	}
	if result.PaymentID != purchase.PurchaseToken {
		result.Error = errors.New("google purchase token mismatch")
		return result
	}
	if result.PaymentID == "" {
		result.Error = errors.New("google purchase token required")
		return result
	}
	reference := payload.OrderID
	if reference == "" {
		reference = tokenPolicyShortHash(purchase.PurchaseToken)
	}
	var parts [5]string
	parts[0] = purchase.PackageName
	parts[1] = ":"
	parts[2] = purchase.ProductID
	parts[3] = ":"
	parts[4] = reference
	result.Value = strings.Join(parts[:5:5], "")
	return result
}

func googlePlayListVoidedPurchases(ctx context.Context, configuration settings.Config, packageName string, sinceMillis int64) GoogleVoidedResult {
	var result GoogleVoidedResult
	if !googlePlayHasVerifier(configuration) {
		result.Error = ledger.ErrPaymentUnavailable
		return result
	}
	token := googlePlayAccessToken(ctx, configuration)
	if token.Error != nil {
		result.Error = ledger.ErrPaymentUnavailable
		return result
	}
	pageToken := ""
	for page := int64(0); page <= 9; page++ {
		var body io.Reader
		request := netutil.HTTPNewRequest(ctx, "GET", googlePlayVoidedEndpoint(packageName, sinceMillis, pageToken), body)
		result.Error = request.Error
		if result.Error != nil {
			return result
		}
		request.Value.Header.Set("Authorization", googlePlayAuthorization(token.Value))
		response := netutil.HTTPDo(GoogleHTTPClient, request.Value)
		result.Error = response.Error
		if result.Error != nil {
			result.Error = ledger.ErrPaymentUnavailable
			return result
		}
		stream := response.Value.Body
		defer dbutil.IgnoreCleanupError(stream.Close)
		bytes := transport.ReadAll(io.LimitReader(io.Reader(stream), 1048576))
		if bytes.Error != nil {
			result.Error = errors.New("invalid google voided purchase response")
			return result
		}
		status := response.Value.StatusCode
		if status < 200 || status >= 300 {
			result.Error = errors.New("google voided purchase list rejected")
			return result
		}
		var payload GoogleVoidedResponse
		result.Error = json.Unmarshal(bytes.Value, &payload)
		if result.Error != nil {
			result.Error = errors.New("invalid google voided purchase response")
			return result
		}
		for _, record := range payload.VoidedPurchases {
			if record.PurchaseToken == "" || record.VoidedTimeMillis <= 0 {
				result.Error = errors.New("invalid google voided purchase response")
				return result
			}
			result.Value = append(result.Value, record)
		}
		pageToken = payload.TokenPagination.NextPageToken
		if pageToken == "" {
			return result
		}
	}
	result.Error = errors.New("google voided purchase pagination limit exceeded")
	return result
}

func googlePlayConsumePurchase(ctx context.Context, configuration settings.Config, purchase protocol.GooglePurchaseVerifyRequest) error {
	if !googlePlayHasVerifier(configuration) {
		return ledger.ErrPaymentUnavailable
	}
	token := googlePlayAccessToken(ctx, configuration)
	if token.Error != nil {
		return token.Error
	}
	var parts [2]string
	parts[0] = googlePlayEndpoint(purchase)
	parts[1] = ":consume"
	var body io.Reader
	request := netutil.HTTPNewRequest(ctx, "POST", strings.Join(parts[:2:2], ""), body)
	if request.Error != nil {
		return request.Error
	}
	request.Value.Header.Set("Authorization", googlePlayAuthorization(token.Value))
	response := netutil.HTTPDo(GoogleHTTPClient, request.Value)
	if response.Error != nil {
		return response.Error
	}
	defer dbutil.IgnoreCleanupError(response.Value.Body.Close)
	status := response.Value.StatusCode
	if status < 200 || status >= 300 {
		return fmt.Errorf("google consume status %d", int(status))
	}
	return nil
}

func init() {
	GoogleHTTPClient = netutil.HTTPNewClient(20 * time.Second)
}
