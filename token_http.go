package main

import (
	"encoding/hex"
	"log/slog"
	"sort"
	"strconv"
	"strings"
)

type Tokens struct {
	Database          *Database
	Configuration     *Config
	Counters          *ServerMetrics
	Limiter           *RateLimiter
	Verify            VerifySignature
	ReplayError       Error
	IssuerUnavailable Error
}

type tokenHttpIntegerResult struct {
	Value int64
	Error Error
}

type ManualCreditRequest struct {
	AccountID string `json:"account_id"`
	AppID     string `json:"app_id"`
	Amount    int64  `json:"amount"`
	SourceRef string `json:"source_ref"`
}

type tokenHttpReplayCleanup func(*Database, Context, TokenAuthorizationResult, *bool)

func tokenHttpCleanupAtReturn(Callback tokenHttpReplayCleanup, Database *Database, Context Context, Authorization TokenAuthorizationResult, Completed *bool) {
	Callback(Database, Context, Authorization, Completed)
}

func tokenHttpParseInt(Value string, Base int, Width int) tokenHttpIntegerResult {
	var result tokenHttpIntegerResult
	result.Value, result.Error = strconv.ParseInt(Value, Base, Width)
	return result
}

func tokenHttpOperatorLess(left TokenProduct, right TokenProduct) bool {
	return strings.Compare(left.ProductID, right.ProductID) < 0
}

func tokenHttpBearer(tokens Tokens, writer ResponseWriter, request *Request) UserAuthenticationResult {
	result := httpAuthBearerUser(tokens.Database, request, tokens.Configuration.TokenSecret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		httpAuthRespond(writer, tokens.Counters, result.Authentication)
	}
	return result
}

func tokenHttpForgetOnFailure(database *Database, context Context, authorization TokenAuthorizationResult, completed *bool) {
	if authorization.Signed && !*(completed) {
		signedTxForget(database, context, authorization.Value)
	}
}

func tokenHttpAllowReceipt(tokens Tokens, key string) bool {
	if tokens.Limiter == nil {
		return true
	}
	allowed := rateLimitAllow(tokens.Limiter, key, 60, Duration(60000000000))
	if !allowed {
		atomicAdd(&tokens.Counters.RateLimitedRequests, 1)
	}
	return allowed
}

func tokenHttpAssets(tokens Tokens, writer ResponseWriter, request *Request) {
	listed := tokenAssetsList(tokens.Database, httpContext(request))
	if listed.Error != nil {
		slog.Error("list token assets", "error", listed.Error)
		responseError(writer, 500, "token assets failed")
		return
	}
	var value TokenAssetsResponse
	value.Assets = listed.Value
	responseJSON(writer, 200, value)
}

func tokenHttpProducts(tokens Tokens, writer ResponseWriter, request *Request) {
	value_1 := int64(len(tokens.Configuration.TokenProducts))
	products := make([]TokenProduct, 0, int(value_1))
	var value_2 = tokens.Configuration.TokenProducts
	var value_3 = make([]string, 0, len(value_2))
	for value_4 := range value_2 {
		value_3 = append(value_3, value_4)
	}
	keys := value_3
	for _, key := range keys {
		product := tokens.Configuration.TokenProducts[key]
		if !tokens.Configuration.TokenDirectPurchasesEnabled {
			product.MoneroAtomicAmount = 0
		}
		products = append(products, product)
	}
	tokenHttpStdSortSortForTokenProduct(products)
	var value TokenProductsResponse
	value.Products = products
	responseJSON(writer, 200, value)
}

func tokenHttpIssuer(tokens Tokens, writer ResponseWriter, request *Request) {
	var value TokenIssuerResponse
	value.IssuerID = "waozi"
	value.PublicKey = hex.EncodeToString([]byte(tokens.Configuration.WaoziIssuerPublicKey))
	value.Algorithm = "Ed25519"
	value.Status = tokenPolicyIssuerStatus(*(tokens.Configuration))
	responseJSON(writer, 200, value)
}

func tokenHttpBalance(tokens Tokens, writer ResponseWriter, request *Request) {
	user := tokenHttpBearer(tokens, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	filter := paymentRequestAppFilter(request)
	if filter.Error != nil {
		responseError(writer, 400, errorsMessage(filter.Error))
		return
	}
	var balance tokenLedgerBalanceResult
	if filter.Scoped {
		balance = tokenLedgerAppBalance(tokens.Database, httpContext(request), user.Value, "waozi:token", filter.Value)
	} else {
		balance = tokenLedgerBalance(tokens.Database, httpContext(request), user.Value, "waozi:token")
	}
	if balance.Error != nil {
		slog.Error("token balance", "user", logSafetyLogText(user.Value), "error", balance.Error)
		responseError(writer, 500, "token balance failed")
		return
	}
	pools := tokenAllocationBalances(tokens.Database, httpContext(request), user.Value, "waozi:token", filter.Value)
	if pools.Error != nil {
		responseError(writer, 500, "token balance failed")
		return
	}
	var value TokenBalanceResponse
	value.AccountID = user.Value
	value.AssetID = "waozi:token"
	value.AppID = filter.Value
	value.Balance = balance.Value
	value.SharedBalance = pools.Shared
	value.ScopedBalance = pools.Scoped
	value.SpendableBalance = pools.Spendable
	responseJSON(writer, 200, value)
}

func tokenHttpLedger(tokens Tokens, writer ResponseWriter, request *Request) {
	user := tokenHttpBearer(tokens, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	since := tokenHttpParseInt(strings.TrimSpace(urlValue(urlQuery(httpRequestURL(request)), "since")), 10, 64)
	filter := paymentRequestAppFilter(request)
	if filter.Error != nil {
		responseError(writer, 400, errorsMessage(filter.Error))
		return
	}
	var listed ReceiptsResult
	pageSize := strings.TrimSpace(urlValue(urlQuery(httpRequestURL(request)), "limit"))
	if pageSize != "" {
		limit := tokenHttpParseInt(pageSize, 10, 64)
		if limit.Error != nil || limit.Value < 1 || limit.Value > 100 {
			responseError(writer, 400, "invalid ledger limit")
			return
		}
		listed = tokenLedgerListPage(tokens.Database, httpContext(request), user.Value, "waozi:token", filter.Value, since.Value, limit.Value)
	} else if filter.Scoped {
		listed = tokenLedgerAppList(tokens.Database, httpContext(request), user.Value, "waozi:token", filter.Value, since.Value)
	} else {
		listed = tokenLedgerList(tokens.Database, httpContext(request), user.Value, "waozi:token", since.Value)
	}
	if listed.Error != nil {
		slog.Error("token ledger", "user", logSafetyLogText(user.Value), "error", listed.Error)
		responseError(writer, 500, "token ledger failed")
		return
	}
	var value TokenLedgerResponse
	value.Events = listed.Value
	responseJSON(writer, 200, value)
}

func tokenHttpActivity(tokens Tokens, writer ResponseWriter, request *Request) {
	user := tokenHttpBearer(tokens, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	context := httpContext(request)
	parsed := tokenHttpParseInt(strings.TrimSpace(urlValue(urlQuery(httpRequestURL(request)), "before_seq")), 10, 64)
	before := parsed.Value
	if parsed.Error != nil || before <= 0 {
		before = 9223372036854775807
	}
	limit := tokenHttpParseInt(strings.TrimSpace(urlValue(urlQuery(httpRequestURL(request)), "limit")), 10, 64)
	listed := tokenActivityList(tokens.Database, context, user.Value, "waozi:token", before, int(limit.Value))
	if listed.Error != nil {
		slog.Error("token activity", "user", logSafetyLogText(user.Value), "error", listed.Error)
		responseError(writer, 500, "token activity failed")
		return
	}
	balance := tokenLedgerBalance(tokens.Database, context, user.Value, "waozi:token")
	if balance.Error != nil {
		slog.Error("token activity balance", "user", logSafetyLogText(user.Value), "error", balance.Error)
		responseError(writer, 500, "token activity failed")
		return
	}
	var value TokenActivityResponse
	value.AccountID = user.Value
	value.AssetID = "waozi:token"
	value.Balance = balance.Value
	value.Events = listed.Value
	responseJSON(writer, 200, value)
}

func tokenHttpReceipt(tokens Tokens, writer ResponseWriter, request *Request) {
	receiptID := strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v1/tokens/receipts/")
	if !identityValidResourceID(receiptID) {
		responseError(writer, 400, "invalid receipt_id")
		return
	}
	parts := []string{"token-receipt:", clientAddressFromRequest(request)}
	if !tokenHttpAllowReceipt(tokens, strings.Join(parts, "")) {
		responseError(writer, 429, "too many receipt requests")
		return
	}
	receipt := tokenLedgerByID(tokens.Database, httpContext(request), receiptID)
	if receipt.Error != nil {
		slog.Error("token receipt", "receipt", logSafetyLogText(receiptID), "error", receipt.Error)
		responseError(writer, 500, "token receipt failed")
		return
	}
	if !receipt.Found {
		responseError(writer, 404, "receipt not found")
		return
	}
	responseJSON(writer, 200, receipt.Value)
}

func tokenHttpSpend(tokens Tokens, writer ResponseWriter, request *Request) {
	user := tokenHttpBearer(tokens, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	decoded := paymentRequestReadSpend(writer, request, tokens.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		responseError(writer, 400, errorsMessage(decoded.Error))
		return
	}
	shopError := tokenShopValidate(decoded.Value)
	if shopError != nil {
		responseError(writer, 400, errorsMessage(shopError))
		return
	}
	signer := tokenPolicyIssuer(*(tokens.Configuration), tokens.IssuerUnavailable)
	if signer.Error != nil {
		responseError(writer, 503, "token issuer unavailable")
		return
	}
	value := decoded.Value
	if value.AssetID != "waozi:token" {
		responseError(writer, 400, "unsupported asset_id")
		return
	}
	context := httpContext(request)
	existence := appStoreExists(tokens.Database, context, value.AppID)
	if existence.Error != nil {
		slog.Error("token spend app lookup", "app", logSafetyLogText(value.AppID), "error", existence.Error)
		responseError(writer, 500, "token spend failed")
		return
	}
	if !existence.Value {
		responseError(writer, 400, "unknown app_id")
		return
	}
	authorization := tokenPolicyAuthorize(tokens.Database, context, request, decoded.Body, user.Value, value.AppID, value.AssetID, "spend", tokens.Verify, tokens.ReplayError)
	if authorization.Authentication.Error != nil || authorization.Authentication.Status != 0 {
		if authorization.Signed {
			signedTxForget(tokens.Database, context, authorization.Value)
		}
		httpAuthRespond(writer, tokens.Counters, authorization.Authentication)
		return
	}
	completed := false
	defer tokenHttpCleanupAtReturn(tokenHttpForgetOnFailure, tokens.Database, context, authorization, &completed)
	parts := []string{value.Action, ":", value.IdempotencyKey}
	sourceRef := strings.Join(parts, "")
	if value.Metadata != "" {
		metadata := []string{sourceRef, ":", tokenPolicyShortHash(value.Metadata)}
		sourceRef = strings.Join(metadata, "")
	}
	var input TokenEventInput
	input.AccountID = user.Value
	input.AppID = value.AppID
	input.EventType = "debit"
	input.AmountDelta = 0 - value.Amount
	input.SourceType = "spend"
	input.SourceRef = sourceRef
	spent := tokenLedgerAuthorizedSpend(tokens.Database, context, signer.Value, input, value.IdempotencyKey, tokens.IssuerUnavailable, authorization)
	if spent.Error != nil {
		message := errorsMessage(spent.Error)
		if strings.Contains(message, "insufficient balance") {
			responseError(writer, 409, "insufficient balance")
			return
		}
		if strings.Contains(message, "idempotency key reused") {
			responseError(writer, 409, message)
			return
		}
		slog.Error("token spend", "user", logSafetyLogText(user.Value), "error", spent.Error)
		responseError(writer, 500, "token spend failed")
		return
	}
	completed = true
	var reply TokenSpendResponse
	reply.Status = "ok"
	reply.Balance = spent.Balance
	reply.Receipt = spent.Value
	responseJSON(writer, 200, reply)
}

func tokenHttpLatestCheckpoint(tokens Tokens, writer ResponseWriter, request *Request) {
	checkpoint := tokenCheckpointLatest(tokens.Database, httpContext(request))
	if checkpoint.Error != nil {
		slog.Error("token checkpoint", "error", checkpoint.Error)
		responseError(writer, 500, "token checkpoint failed")
		return
	}
	if !checkpoint.Found {
		responseError(writer, 404, "checkpoint not found")
		return
	}
	responseJSON(writer, 200, checkpoint.Value)
}

func tokenHttpManualCredit(tokens Tokens, writer ResponseWriter, request *Request) {
	if !httpAuthRequireAdmin(writer, request, tokens.Configuration.AdminToken) {
		return
	}
	read := httpBodyReadJSON(writer, request, tokens.Configuration.MaxBodyBytes)
	if read.Error != nil {
		responseError(writer, 400, errorsMessage(read.Error))
		return
	}
	var value ManualCreditRequest
	if jsonUnmarshal(read.Value, &value) !=
		nil {
		responseError(writer, 400, "invalid json")
		return
	}
	value.AccountID = strings.ToLower(strings.TrimSpace(value.AccountID))
	value.AppID = strings.TrimSpace(value.AppID)
	value.SourceRef = strings.TrimSpace(value.SourceRef)
	signer := tokenPolicyIssuer(*(tokens.Configuration), tokens.IssuerUnavailable)
	if signer.Error != nil {
		responseError(writer, 503, "token issuer unavailable")
		return
	}
	if value.SourceRef == "" {
		parts := []string{"manual:", timeFormat(timeUTC(timeNow()), "2006-01-02T15:04:05.999999999Z07:00")}
		value.SourceRef = strings.Join(parts, "")
	}
	var input TokenEventInput
	input.AccountID = value.AccountID
	input.AppID = value.AppID
	input.EventType = "credit"
	input.AmountDelta = value.Amount
	input.SourceType = "admin"
	input.SourceRef = value.SourceRef
	context := httpContext(request)
	credited := tokenLedgerCreditPayment(tokens.Database, context, signer.Value, "admin", value.SourceRef, input, tokens.IssuerUnavailable)
	if credited.Error != nil {
		responseError(writer, 400, errorsMessage(credited.Error))
		return
	}
	balance := tokenLedgerBalance(tokens.Database, context, value.AccountID, "waozi:token")
	if balance.Error != nil {
		responseError(writer, 500, "token balance failed")
		return
	}
	var reply TokenPurchaseResponse
	reply.Status = "ok"
	reply.Balance = balance.Value
	reply.Receipt = credited.Value
	responseJSON(writer, 200, reply)
}

func tokenHttpCreateCheckpoint(tokens Tokens, writer ResponseWriter, request *Request) {
	if !httpAuthRequireAdmin(writer, request, tokens.Configuration.AdminToken) {
		return
	}
	signer := tokenPolicyIssuer(*(tokens.Configuration), tokens.IssuerUnavailable)
	if signer.Error != nil {
		responseError(writer, 503, "token issuer unavailable")
		return
	}
	checkpoint := tokenCheckpointCreate(tokens.Database, httpContext(request), signer.Value, tokens.IssuerUnavailable)
	if checkpoint.Error != nil {
		if errorsIs(checkpoint.Error, ErrCheckpointConflict) {
			responseError(writer, 409, "token checkpoint conflict")
			return
		}
		slog.Error("create token checkpoint", "error", checkpoint.Error)
		responseError(writer, 500, "token checkpoint failed")
		return
	}
	responseJSON(writer, 200, checkpoint.Value)
}

func tokenHttpStdSortSortForTokenProduct(values []TokenProduct) {
	sort.Slice(values, func(i, j int) bool {
		return tokenHttpOperatorLess(values[i], values[j])
	})
}
