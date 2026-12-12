package server

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/settings"
	"mesh/internal/telegram"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Service struct {
	Database      *sql.DB
	Configuration *settings.Config
	Counters      *transport.ServerMetrics
	Limiter       *transport.RateLimiter
	Node          string
}

type LaunchRequest struct {
	App      string `json:"app_id"`
	InitData string `json:"init_data"`
}

type LaunchReply struct {
	App        string `json:"app_id"`
	StartParam string `json:"start_param,omitempty"`
	ChatType   string `json:"chat_type,omitempty"`
	Available  bool   `json:"stars_available"`
}

type CatalogReply struct {
	Currency string                  `json:"currency"`
	Products []telegramStarsBotOffer `json:"products"`
}

type CreateRequest struct {
	App       string `json:"app_id"`
	Product   string `json:"product_id"`
	RequestID string `json:"request_id"`
	InitData  string `json:"init_data"`
}

type BalanceReply struct {
	Account string `json:"account_id"`
	App     string `json:"app_id"`
	Asset   string `json:"asset_id"`
	Balance int64  `json:"balance"`
}

type Principal struct {
	Transaction *sql.Tx
	Account     string
	Grant       Grant
	Delegated   bool
}

type HistoryPage struct {
	Offset int `json:"offset"`
}

func telegramStarsMerchant(service Service) Merchant {
	var merchant Merchant
	merchant.Bot = telegramInitBotID(service.Configuration.LumiBotToken)
	merchant.Node = service.Node
	merchant.Audience = service.Configuration.BaseURL
	return merchant
}

func telegramStarsUnencodedDelegateBody(writer http.ResponseWriter, request *http.Request) bool {
	headers := request.Header
	if strings.HasPrefix(headers.Get("Authorization"), "Delegate ") && (len(headers.Values("Content-Encoding")) != 0) {
		transport.WriteError(writer, 400, "Telegram delegate requests require unencoded JSON")
		return false
	}
	return true
}

func telegramStarsEmptyBody(writer http.ResponseWriter, request *http.Request) bool {
	stream := request.Body
	defer dbutil.IgnoreCleanupError(stream.Close)
	read := transport.ReadAll(io.LimitReader(io.Reader(stream), 1))
	if read.Error != nil || len(read.Value) != 0 {
		transport.WriteError(writer, 400, "Telegram request requires an empty body")
		return false
	}
	return true
}

func telegramStarsOpen(service Service, writer http.ResponseWriter, request *http.Request, raw []byte) Principal {
	var principal Principal
	headers := request.Header
	credentials := headers.Values("Authorization")
	if len(credentials) > 1 {
		transport.WriteError(writer, 401, "ambiguous Telegram authorization")
		return Principal{}
	}
	principal.Delegated = strings.HasPrefix(headers.Get("Authorization"), "Delegate ")
	if principal.Delegated && (len(headers.Values("X-Mesh-Delegate")) != 1 || headers.Get("X-Mesh-Delegate") == "") {
		transport.WriteError(writer, 401, "one Telegram delegate proof is required")
		return Principal{}
	}
	if !principal.Delegated {
		owner := authn.BearerUser(service.Database, request, service.Configuration.TokenSecret)
		if owner.Authentication.Error != nil || owner.Authentication.Status != 0 {
			authn.Respond(writer, service.Counters, owner.Authentication)
			return Principal{}
		}
		principal.Account = owner.Value
	}
	ctx := request.Context()
	opened := dbutil.Begin(service.Database, ctx, nil)
	if opened.Error != nil {
		transport.WriteError(writer, 503, "Telegram purchases temporarily unavailable")
		return Principal{}
	}
	principal.Transaction = opened.Value
	if principal.Delegated {
		delegated := sessionAuthenticateTx(opened.Value, ctx, request, raw, service.Node, service.Configuration.BaseURL)
		if delegated.Authentication.Error != nil || delegated.Authentication.Status != 0 {
			_ = opened.Value.Rollback()
			authn.Respond(writer, service.Counters, delegated.Authentication)
			return Principal{}
		}
		principal.Grant = delegated.Grant
		principal.Account = delegated.Grant.AccountID
	}
	return principal
}

func telegramStarsBuyer(service Service, principal Principal, writer http.ResponseWriter, ctx context.Context, app string, purchasing bool) int64 {
	merchant := telegramStarsMerchant(service)
	if !wire.ValidNamespace(app) || merchant.Bot <= 0 || !authorizationHexID(merchant.Node, 64) || merchant.Audience == "" {
		transport.WriteError(writer, 403, "Telegram application unavailable")
		return 0
	}
	if principal.Delegated && (principal.Grant.AppID != app || principal.Grant.BotID != merchant.Bot || principal.Grant.TelegramID <= 0 || (purchasing && !principal.Grant.TelegramStars)) {
		transport.WriteError(writer, 403, "Telegram purchase permission required")
		return 0
	}
	var buyer int64 = 0
	values := [3]any{principal.Account, app, time.Now().Unix()}
	destination := [1]any{&buyer}
	row := principal.Transaction.QueryRowContext(ctx, "SELECT b.telegram_id FROM server_lumi_telegram b JOIN server_apps a ON a.app_id=?2 AND a.status='active' WHERE b.account_id=?1 AND NOT EXISTS(SELECT 1 FROM server_app_manifests m WHERE m.app_id=a.app_id AND (m.status<>'active' OR (m.expires_at>0 AND m.expires_at<=?3)))", values[:3:3]...)
	if row.Scan(destination[:1:1]...) != nil || buyer <= 0 || (principal.Delegated && buyer != principal.Grant.TelegramID) {
		transport.WriteError(writer, 403, "Telegram buyer is not linked to this account")
		return 0
	}
	return buyer
}

func telegramStarsSignedLaunch(service Service, principal Principal, writer http.ResponseWriter, ctx context.Context, app string, raw string, buyer int64, now int64) TelegramInitIdentity {
	verified := telegramInitValidate(raw, service.Configuration.LumiBotToken, now)
	if !verified.Valid || verified.UserID != buyer {
		transport.WriteError(writer, 401, "invalid Telegram launch")
		return TelegramInitIdentity{}
	}
	bound := telegramStarsStoreBindLaunch(principal.Transaction, ctx, telegramStarsMerchant(service), verified.Digest, principal.Account, app, buyer, verified.AuthDate+300, now)
	if bound.Error != nil {
		transport.WriteError(writer, 503, "Telegram launch temporarily unavailable")
		return TelegramInitIdentity{}
	}
	if !bound.Accepted {
		transport.WriteError(writer, 409, "Telegram launch is bound to another session")
		return TelegramInitIdentity{}
	}
	return verified
}

func telegramStarsCommit(principal Principal, writer http.ResponseWriter) bool {
	if principal.Transaction.Commit() != nil {
		transport.WriteError(writer, 503, "Telegram purchases temporarily unavailable")
		return false
	}
	return true
}

func telegramStarsAppQuery(request *http.Request) string {
	return request.URL.Query().Get("app_id")
}

func telegramStarsLaunch(service Service, writer http.ResponseWriter, request *http.Request) {
	if !telegramStarsUnencodedDelegateBody(writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 32768)
	var input LaunchRequest
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) {
		transport.WriteError(writer, 400, "invalid Telegram launch request")
		return
	}
	principal := telegramStarsOpen(service, writer, request, raw.Value)
	if principal.Transaction == nil {
		return
	}
	defer dbutil.IgnoreCleanupError(principal.Transaction.Rollback)
	ctx := request.Context()
	buyer := telegramStarsBuyer(service, principal, writer, ctx, input.App, false)
	if buyer == 0 {
		return
	}
	verified := telegramStarsSignedLaunch(service, principal, writer, ctx, input.App, input.InitData, buyer, time.Now().Unix())
	if !verified.Valid || !telegramStarsCommit(principal, writer) {
		return
	}
	available := (!principal.Delegated || principal.Grant.TelegramStars) && (len(telegramStarsBotCatalogProducts(service.Configuration, input.App)) > 0)
	result := LaunchReply{App: input.App, StartParam: verified.StartParam, ChatType: verified.ChatType, Available: available}
	transport.WriteJSON(writer, 200, result)
}

func telegramStarsCatalog(service Service, writer http.ResponseWriter, request *http.Request) {
	if !telegramStarsEmptyBody(writer, request) {
		return
	}
	var empty []byte
	principal := telegramStarsOpen(service, writer, request, empty)
	if principal.Transaction == nil {
		return
	}
	defer dbutil.IgnoreCleanupError(principal.Transaction.Rollback)
	app := telegramStarsAppQuery(request)
	if telegramStarsBuyer(service, principal, writer, request.Context(), app, true) == 0 || !telegramStarsCommit(principal, writer) {
		return
	}
	var result CatalogReply
	result.Currency = "XTR"
	result.Products = telegramStarsBotCatalogProducts(service.Configuration, app)
	transport.WriteJSON(writer, 200, result)
}

func telegramStarsCreate(service Service, writer http.ResponseWriter, request *http.Request) {
	if !telegramStarsUnencodedDelegateBody(writer, request) {
		return
	}
	raw := transport.ReadJSON(writer, request, 32768)
	var input CreateRequest
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &input) != nil) || !telegramStarsBotValidID(input.Product, 1, 128) || !telegramStarsBotValidID(input.RequestID, 8, 128) {
		transport.WriteError(writer, 400, "invalid Telegram invoice request")
		return
	}
	principal := telegramStarsOpen(service, writer, request, raw.Value)
	if principal.Transaction == nil {
		return
	}
	defer dbutil.IgnoreCleanupError(principal.Transaction.Rollback)
	ctx := request.Context()
	buyer := telegramStarsBuyer(service, principal, writer, ctx, input.App, true)
	if buyer == 0 {
		return
	}
	rateKey := []string{"telegram-stars:", principal.Account}
	if !transport.RequestRateAllow(service.Limiter, service.Counters, strings.Join(rateKey, ""), 30, time.Minute) {
		transport.WriteError(writer, 429, "Telegram purchase rate limit exceeded")
		return
	}
	now := time.Now().Unix()
	verified := telegramStarsSignedLaunch(service, principal, writer, ctx, input.App, input.InitData, buyer, now)
	if !verified.Valid {
		return
	}
	merchant := telegramStarsMerchant(service)
	desired := Invoice{Account: principal.Account, App: input.App, Bot: merchant.Bot, Buyer: buyer, Node: merchant.Node, Audience: merchant.Audience, RequestID: input.RequestID, Expires: (now + 900)}
	record := telegramStarsStoreForRequest(principal.Transaction, ctx, desired)
	if record.Error == nil && !record.Found {
		var selected telegramStarsBotOffer
		for _, offer := range telegramStarsBotCatalogProducts(service.Configuration, input.App) {
			if offer.Product == input.Product {
				selected = offer
				break
			}
		}
		if selected.Product == "" {
			transport.WriteError(writer, 404, "Telegram product unavailable")
			return
		}
		destination := &desired.Reply
		var reply InvoiceReply
		reply.ID = telegram.Nonce()
		reply.Product = selected.Product
		reply.Amount = selected.Amount
		reply.Units = selected.Units
		(*destination) = reply
		desired.Title = selected.Title
		if !authorizationHexID(desired.Reply.ID, 32) {
			transport.WriteError(writer, 503, "Telegram invoice temporarily unavailable")
			return
		}
		record = telegramStarsStoreReserve(principal.Transaction, ctx, desired)
	}
	if record.Error != nil || !record.Found {
		transport.WriteError(writer, 503, "Telegram invoice temporarily unavailable")
		return
	}
	invoice := record.Invoice
	if invoice.Buyer != buyer || invoice.Reply.Product != input.Product {
		transport.WriteError(writer, 409, "purchase request terms changed")
		return
	}
	result := telegramStarsStorePublicReply(invoice, now)
	if result.Status == "pending" && invoice.Checkout == "" && !telegramStarsBotOfferActive(service.Configuration, invoice) {
		transport.WriteError(writer, 404, "Telegram product unavailable")
		return
	}
	if result.Status != "pending" || result.Link != "" {
		if telegramStarsCommit(principal, writer) {
			transport.WriteJSON(writer, 200, result)
		}
		return
	}
	claim := telegramStarsStoreClaimLink(principal.Transaction, ctx, result.ID, now)
	if !claim.Accepted || claim.Error != nil {
		transport.WriteError(writer, 503, "Telegram invoice creation in progress")
		return
	}
	if !telegramStarsCommit(principal, writer) {
		return
	}
	link := telegramStarsBotCreateLink(ctx, service.Configuration.LumiBotToken, invoice)
	saved := telegramStarsStoreStoreLink(service.Database, ctx, result.ID, now, link)
	if link == "" || !saved.Accepted || saved.Error != nil {
		transport.WriteError(writer, 503, "Telegram invoice temporarily unavailable")
		return
	}
	result.Link = link
	transport.WriteJSON(writer, 201, result)
}

func telegramStarsInvoice(service Service, writer http.ResponseWriter, request *http.Request, cancel bool) {
	id := request.PathValue("invoice_id")
	if !authorizationHexID(id, 32) {
		transport.WriteError(writer, 404, "Telegram invoice not found")
		return
	}
	if !telegramStarsEmptyBody(writer, request) {
		return
	}
	var empty []byte
	principal := telegramStarsOpen(service, writer, request, empty)
	if principal.Transaction == nil {
		return
	}
	defer dbutil.IgnoreCleanupError(principal.Transaction.Rollback)
	ctx := request.Context()
	now := time.Now().Unix()
	record := telegramStarsStoreRead(principal.Transaction, ctx, id)
	if record.Error != nil {
		transport.WriteError(writer, 503, "Telegram invoice temporarily unavailable")
		return
	}
	invoice := record.Invoice
	merchant := telegramStarsMerchant(service)
	if !record.Found || invoice.Account != principal.Account || invoice.Bot != merchant.Bot || invoice.Node != merchant.Node || invoice.Audience != merchant.Audience || (principal.Delegated && (principal.Grant.AppID != invoice.App || !principal.Grant.TelegramStars)) {
		transport.WriteError(writer, 404, "Telegram invoice not found")
		return
	}
	buyer := telegramStarsBuyer(service, principal, writer, ctx, invoice.App, true)
	if buyer == 0 {
		return
	}
	if buyer != invoice.Buyer {
		transport.WriteError(writer, 404, "Telegram invoice not found")
		return
	}
	if cancel && invoice.Reply.Status == "pending" && invoice.Expires > now {
		cancelled := telegramStarsStoreCancel(principal.Transaction, ctx, id, now)
		if cancelled.Error != nil {
			transport.WriteError(writer, 503, "Telegram cancellation temporarily unavailable")
			return
		}
		if !cancelled.Accepted {
			transport.WriteError(writer, 409, "Telegram checkout already approved")
			return
		}
		invoice.Reply.Status = "cancelled"
	}
	if telegramStarsCommit(principal, writer) {
		result := telegramStarsStorePublicReply(invoice, now)
		if result.Link != "" && invoice.Checkout == "" && !telegramStarsBotOfferActive(service.Configuration, invoice) {
			result.Link = ""
		}
		transport.WriteJSON(writer, 200, result)
	}
}

func telegramStarsBalance(service Service, writer http.ResponseWriter, request *http.Request) {
	if !telegramStarsEmptyBody(writer, request) {
		return
	}
	var empty []byte
	principal := telegramStarsOpen(service, writer, request, empty)
	if principal.Transaction == nil {
		return
	}
	defer dbutil.IgnoreCleanupError(principal.Transaction.Rollback)
	app := telegramStarsAppQuery(request)
	ctx := request.Context()
	if telegramStarsBuyer(service, principal, writer, ctx, app, true) == 0 {
		return
	}
	balance := tokenLedgerBalanceTx(principal.Transaction, ctx, principal.Account, "waozi:token")
	if balance.Error != nil {
		transport.WriteError(writer, 503, "Telegram wallet balance temporarily unavailable")
		return
	}
	if telegramStarsCommit(principal, writer) {
		transport.WriteJSON(writer, 200, BalanceReply{Account: principal.Account, App: app, Asset: "waozi:token", Balance: balance.Value})
	}
}

func telegramStarsReconcile(service Service, writer http.ResponseWriter, request *http.Request) {
	if !authn.RequireLocalOperator(writer, request, service.Configuration.AdminToken) {
		return
	}
	raw := transport.ReadJSON(writer, request, 128)
	var page HistoryPage
	if raw.Error != nil || (wire.DecodeStrictJSON(raw.Value, &page) != nil) || page.Offset < 0 || page.Offset > 1000000 {
		transport.WriteError(writer, 400, "invalid Telegram history offset")
		return
	}
	telegramStarsBotReconcile(service.Database, service.Configuration, service.Node, writer, request, page.Offset)
}
