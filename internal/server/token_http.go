package server

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/ledger"
	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Tokens struct {
	Database          *sql.DB
	Configuration     *settings.Config
	Counters          *transport.ServerMetrics
	Limiter           *transport.RateLimiter
	Verify            authn.VerifySignature
	ReplayError       error
	IssuerUnavailable error
}

type tokenHTTPIntegerResult struct {
	Value int64
	Error error
}

type ManualCreditRequest struct {
	AccountID string `json:"account_id"`
	AppID     string `json:"app_id"`
	Amount    int64  `json:"amount"`
	SourceRef string `json:"source_ref"`
}

func tokenHTTPParseInt(value string, base int, width int) tokenHTTPIntegerResult {
	var result tokenHTTPIntegerResult
	result.Value, result.Error = strconv.ParseInt(value, base, width)
	return result
}

func tokenHTTPOperatorLess(left protocol.TokenProduct, right protocol.TokenProduct) bool {
	return strings.Compare(left.ProductID, right.ProductID) < 0
}

func tokenHTTPBearer(tokens Tokens, writer http.ResponseWriter, request *http.Request) authn.UserAuthenticationResult {
	result := authn.BearerUser(tokens.Database, request, tokens.Configuration.TokenSecret)
	if result.Authentication.Error != nil || result.Authentication.Status != 0 {
		authn.Respond(writer, tokens.Counters, result.Authentication)
	}
	return result
}

func tokenHTTPForgetOnFailure(database *sql.DB, ctx context.Context, authorization TokenAuthorizationResult, completed *bool) {
	if authorization.Signed && !*(completed) {
		signedTxForget(database, ctx, authorization.Value)
	}
}

func tokenHTTPAllowReceipt(tokens Tokens, key string) bool {
	if tokens.Limiter == nil {
		return true
	}
	allowed := transport.RateLimitAllow(tokens.Limiter, key, 60, time.Minute)
	if !allowed {
		tokens.Counters.RateLimitedRequests.Add(1)
	}
	return allowed
}

func tokenHTTPAssets(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	listed := ledger.TokenAssetsList(tokens.Database, request.Context())
	if listed.Error != nil {
		slog.Error("list token assets", "error", listed.Error)
		transport.WriteError(writer, 500, "token assets failed")
		return
	}
	var value protocol.TokenAssetsResponse
	value.Assets = listed.Value
	transport.WriteJSON(writer, 200, value)
}

func tokenHTTPProducts(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	products := make([]protocol.TokenProduct, 0, int(int64(len(tokens.Configuration.TokenProducts))))
	keys := make([]string, 0, len(tokens.Configuration.TokenProducts))
	for key := range tokens.Configuration.TokenProducts {
		keys = append(keys, key)
	}
	for _, key := range keys {
		product := tokens.Configuration.TokenProducts[key]
		if !tokens.Configuration.TokenDirectPurchasesEnabled {
			product.MoneroAtomicAmount = 0
		}
		products = append(products, product)
	}
	tokenHTTPStdSortSortForTokenProduct(products)
	var value protocol.TokenProductsResponse
	value.Products = products
	transport.WriteJSON(writer, 200, value)
}

func tokenHTTPIssuer(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	var value protocol.TokenIssuerResponse
	value.IssuerID = "waozi"
	value.PublicKey = hex.EncodeToString([]byte(tokens.Configuration.WaoziIssuerPublicKey))
	value.Algorithm = "Ed25519"
	value.Status = tokenPolicyIssuerStatus(*(tokens.Configuration))
	transport.WriteJSON(writer, 200, value)
}

func tokenHTTPBalance(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	user := tokenHTTPBearer(tokens, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	filter := ledger.PaymentRequestAppFilter(request)
	if filter.Error != nil {
		transport.WriteError(writer, 400, filter.Error.Error())
		return
	}
	var balance tokenLedgerBalanceResult
	if filter.Scoped {
		balance = tokenLedgerAppBalance(tokens.Database, request.Context(), user.Value, "waozi:token", filter.Value)
	} else {
		balance = tokenLedgerBalance(tokens.Database, request.Context(), user.Value, "waozi:token")
	}
	if balance.Error != nil {
		slog.Error("token balance", "user", transport.LogText(user.Value), "error", balance.Error)
		transport.WriteError(writer, 500, "token balance failed")
		return
	}
	pools := ledger.TokenAllocationBalances(tokens.Database, request.Context(), user.Value, "waozi:token", filter.Value)
	if pools.Error != nil {
		transport.WriteError(writer, 500, "token balance failed")
		return
	}
	var value protocol.TokenBalanceResponse
	value.AccountID = user.Value
	value.AssetID = "waozi:token"
	value.AppID = filter.Value
	value.Balance = balance.Value
	value.SharedBalance = pools.Shared
	value.ScopedBalance = pools.Scoped
	value.SpendableBalance = pools.Spendable
	transport.WriteJSON(writer, 200, value)
}

func tokenHTTPLedger(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	user := tokenHTTPBearer(tokens, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	since := tokenHTTPParseInt(strings.TrimSpace(request.URL.Query().Get("since")), 10, 64)
	filter := ledger.PaymentRequestAppFilter(request)
	if filter.Error != nil {
		transport.WriteError(writer, 400, filter.Error.Error())
		return
	}
	var listed ReceiptsResult
	pageSize := strings.TrimSpace(request.URL.Query().Get("limit"))
	if pageSize != "" {
		limit := tokenHTTPParseInt(pageSize, 10, 64)
		if limit.Error != nil || limit.Value < 1 || limit.Value > 100 {
			transport.WriteError(writer, 400, "invalid ledger limit")
			return
		}
		listed = tokenLedgerListPage(tokens.Database, request.Context(), user.Value, "waozi:token", filter.Value, since.Value, limit.Value)
	} else if filter.Scoped {
		listed = tokenLedgerAppList(tokens.Database, request.Context(), user.Value, "waozi:token", filter.Value, since.Value)
	} else {
		listed = tokenLedgerList(tokens.Database, request.Context(), user.Value, "waozi:token", since.Value)
	}
	if listed.Error != nil {
		slog.Error("token ledger", "user", transport.LogText(user.Value), "error", listed.Error)
		transport.WriteError(writer, 500, "token ledger failed")
		return
	}
	var value protocol.TokenLedgerResponse
	value.Events = listed.Value
	transport.WriteJSON(writer, 200, value)
}

func tokenHTTPActivity(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	user := tokenHTTPBearer(tokens, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	ctx := request.Context()
	parsed := tokenHTTPParseInt(strings.TrimSpace(request.URL.Query().Get("before_seq")), 10, 64)
	before := parsed.Value
	if parsed.Error != nil || before <= 0 {
		before = 9223372036854775807
	}
	limit := tokenHTTPParseInt(strings.TrimSpace(request.URL.Query().Get("limit")), 10, 64)
	listed := tokenActivityList(tokens.Database, ctx, user.Value, "waozi:token", before, int(limit.Value))
	if listed.Error != nil {
		slog.Error("token activity", "user", transport.LogText(user.Value), "error", listed.Error)
		transport.WriteError(writer, 500, "token activity failed")
		return
	}
	balance := tokenLedgerBalance(tokens.Database, ctx, user.Value, "waozi:token")
	if balance.Error != nil {
		slog.Error("token activity balance", "user", transport.LogText(user.Value), "error", balance.Error)
		transport.WriteError(writer, 500, "token activity failed")
		return
	}
	var value protocol.TokenActivityResponse
	value.AccountID = user.Value
	value.AssetID = "waozi:token"
	value.Balance = balance.Value
	value.Events = listed.Value
	transport.WriteJSON(writer, 200, value)
}

func tokenHTTPReceipt(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	receiptID := strings.TrimPrefix(request.URL.Path, "/api/v1/tokens/receipts/")
	if !wire.ValidResourceID(receiptID) {
		transport.WriteError(writer, 400, "invalid receipt_id")
		return
	}
	parts := []string{"token-receipt:", netutil.ClientAddressFromRequest(request)}
	if !tokenHTTPAllowReceipt(tokens, strings.Join(parts, "")) {
		transport.WriteError(writer, 429, "too many receipt requests")
		return
	}
	receipt := tokenLedgerByID(tokens.Database, request.Context(), receiptID)
	if receipt.Error != nil {
		slog.Error("token receipt", "receipt", transport.LogText(receiptID), "error", receipt.Error)
		transport.WriteError(writer, 500, "token receipt failed")
		return
	}
	if !receipt.Found {
		transport.WriteError(writer, 404, "receipt not found")
		return
	}
	transport.WriteJSON(writer, 200, receipt.Value)
}

func tokenHTTPSpend(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	user := tokenHTTPBearer(tokens, writer, request)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		return
	}
	decoded := ledger.PaymentRequestReadSpend(writer, request, tokens.Configuration.MaxBodyBytes)
	if decoded.Error != nil {
		transport.WriteError(writer, 400, decoded.Error.Error())
		return
	}
	shopError := ledger.TokenShopValidate(decoded.Value)
	if shopError != nil {
		transport.WriteError(writer, 400, shopError.Error())
		return
	}
	signer := tokenPolicyIssuer(*(tokens.Configuration), tokens.IssuerUnavailable)
	if signer.Error != nil {
		transport.WriteError(writer, 503, "token issuer unavailable")
		return
	}
	value := decoded.Value
	if value.AssetID != "waozi:token" {
		transport.WriteError(writer, 400, "unsupported asset_id")
		return
	}
	ctx := request.Context()
	existence := appStoreExists(tokens.Database, ctx, value.AppID)
	if existence.Error != nil {
		slog.Error("token spend app lookup", "app", transport.LogText(value.AppID), "error", existence.Error)
		transport.WriteError(writer, 500, "token spend failed")
		return
	}
	if !existence.Value {
		transport.WriteError(writer, 400, "unknown app_id")
		return
	}
	authorization := tokenPolicyAuthorize(tokens.Database, ctx, request, decoded.Body, user.Value, value.AppID, value.AssetID, "spend", tokens.Verify, tokens.ReplayError)
	if authorization.Authentication.Error != nil || authorization.Authentication.Status != 0 {
		if authorization.Signed {
			signedTxForget(tokens.Database, ctx, authorization.Value)
		}
		authn.Respond(writer, tokens.Counters, authorization.Authentication)
		return
	}
	completed := false
	defer tokenHTTPForgetOnFailure(tokens.Database, ctx, authorization, &completed)
	parts := []string{value.Action, ":", value.IdempotencyKey}
	sourceRef := strings.Join(parts, "")
	if value.Metadata != "" {
		metadata := []string{sourceRef, ":", tokenPolicyShortHash(value.Metadata)}
		sourceRef = strings.Join(metadata, "")
	}
	var input ledger.TokenEventInput
	input.AccountID = user.Value
	input.AppID = value.AppID
	input.EventType = "debit"
	input.AmountDelta = 0 - value.Amount
	input.SourceType = "spend"
	input.SourceRef = sourceRef
	spent := tokenLedgerAuthorizedSpend(tokens.Database, ctx, signer.Value, input, value.IdempotencyKey, tokens.IssuerUnavailable, authorization)
	if spent.Error != nil {
		message := spent.Error.Error()
		if strings.Contains(message, "insufficient balance") {
			transport.WriteError(writer, 409, "insufficient balance")
			return
		}
		if strings.Contains(message, "idempotency key reused") {
			transport.WriteError(writer, 409, message)
			return
		}
		slog.Error("token spend", "user", transport.LogText(user.Value), "error", spent.Error)
		transport.WriteError(writer, 500, "token spend failed")
		return
	}
	completed = true
	var reply protocol.TokenSpendResponse
	reply.Status = "ok"
	reply.Balance = spent.Balance
	reply.Receipt = spent.Value
	transport.WriteJSON(writer, 200, reply)
}

func tokenHTTPLatestCheckpoint(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	checkpoint := ledger.TokenCheckpointLatest(tokens.Database, request.Context())
	if checkpoint.Error != nil {
		slog.Error("token checkpoint", "error", checkpoint.Error)
		transport.WriteError(writer, 500, "token checkpoint failed")
		return
	}
	if !checkpoint.Found {
		transport.WriteError(writer, 404, "checkpoint not found")
		return
	}
	transport.WriteJSON(writer, 200, checkpoint.Value)
}

func tokenHTTPManualCredit(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireAdmin(writer, request, tokens.Configuration.AdminToken) {
		return
	}
	read := transport.ReadJSON(writer, request, tokens.Configuration.MaxBodyBytes)
	if read.Error != nil {
		transport.WriteError(writer, 400, read.Error.Error())
		return
	}
	var value ManualCreditRequest
	if json.Unmarshal(read.Value, &value) != nil {
		transport.WriteError(writer, 400, "invalid json")
		return
	}
	value.AccountID = strings.ToLower(strings.TrimSpace(value.AccountID))
	value.AppID = strings.TrimSpace(value.AppID)
	value.SourceRef = strings.TrimSpace(value.SourceRef)
	signer := tokenPolicyIssuer(*(tokens.Configuration), tokens.IssuerUnavailable)
	if signer.Error != nil {
		transport.WriteError(writer, 503, "token issuer unavailable")
		return
	}
	if value.SourceRef == "" {
		parts := []string{"manual:", time.Now().UTC().Format("2006-01-02T15:04:05.999999999Z07:00")}
		value.SourceRef = strings.Join(parts, "")
	}
	var input ledger.TokenEventInput
	input.AccountID = value.AccountID
	input.AppID = value.AppID
	input.EventType = "credit"
	input.AmountDelta = value.Amount
	input.SourceType = "admin"
	input.SourceRef = value.SourceRef
	ctx := request.Context()
	credited := tokenLedgerCreditPayment(tokens.Database, ctx, signer.Value, "admin", value.SourceRef, input, tokens.IssuerUnavailable)
	if credited.Error != nil {
		transport.WriteError(writer, 400, credited.Error.Error())
		return
	}
	balance := tokenLedgerBalance(tokens.Database, ctx, value.AccountID, "waozi:token")
	if balance.Error != nil {
		transport.WriteError(writer, 500, "token balance failed")
		return
	}
	var reply protocol.TokenPurchaseResponse
	reply.Status = "ok"
	reply.Balance = balance.Value
	reply.Receipt = credited.Value
	transport.WriteJSON(writer, 200, reply)
}

func tokenHTTPCreateCheckpoint(tokens Tokens, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireAdmin(writer, request, tokens.Configuration.AdminToken) {
		return
	}
	signer := tokenPolicyIssuer(*(tokens.Configuration), tokens.IssuerUnavailable)
	if signer.Error != nil {
		transport.WriteError(writer, 503, "token issuer unavailable")
		return
	}
	checkpoint := ledger.TokenCheckpointCreate(tokens.Database, request.Context(), signer.Value, tokens.IssuerUnavailable)
	if checkpoint.Error != nil {
		if errors.Is(checkpoint.Error, ledger.ErrCheckpointConflict) {
			transport.WriteError(writer, 409, "token checkpoint conflict")
			return
		}
		slog.Error("create token checkpoint", "error", checkpoint.Error)
		transport.WriteError(writer, 500, "token checkpoint failed")
		return
	}
	transport.WriteJSON(writer, 200, checkpoint.Value)
}

func tokenHTTPStdSortSortForTokenProduct(values []protocol.TokenProduct) {
	sort.Slice(values, func(i, j int) bool {
		return tokenHTTPOperatorLess(values[i], values[j])
	})
}
