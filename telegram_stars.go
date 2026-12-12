package main

import (
	"strings"
)

type Service struct {
	Database      *Database
	Configuration *Config
	Counters      *ServerMetrics
	Limiter       *RateLimiter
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
	Transaction *SQLTransaction
	Account     string
	Grant       Grant
	Delegated   bool
}

type HistoryPage struct {
	Offset int `json:"offset"`
}

func telegramStarsMerchant(service Service) Merchant {
	var value_0 Merchant
	value_0.Bot = telegramInitBotID(service.Configuration.LumiBotToken)
	value_0.Node = service.Node
	value_0.Audience = service.Configuration.BaseURL
	return value_0
}

func telegramStarsUnencodedDelegateBody(writer ResponseWriter, request *Request) bool {
	headers := httpHeaders(request)
	if strings.HasPrefix(httpHeaderValue(headers, "Authorization"), "Delegate ") && (len(headers.Values("Content-Encoding")) != 0) {
		responseError(writer, 400, "Telegram delegate requests require unencoded JSON")
		return false
	}
	return true
}

func telegramStarsEmptyBody(writer ResponseWriter, request *Request) bool {
	stream := httpBody(request)
	defer ignoreCleanupError(stream.Close)
	read := ioReadAll(ioLimitReader(Reader(stream), 1))
	if read.Error != nil || len(read.Value) != 0 {
		responseError(writer, 400, "Telegram request requires an empty body")
		return false
	}
	return true
}

func telegramStarsOpen(service Service, writer ResponseWriter, request *Request, raw []byte) Principal {
	var principal Principal
	headers := httpHeaders(request)
	credentials := headers.Values("Authorization")
	if len(credentials) > 1 {
		responseError(writer, 401, "ambiguous Telegram authorization")
		return Principal{}
	}
	principal.Delegated = strings.HasPrefix(httpHeaderValue(headers, "Authorization"), "Delegate ")
	if principal.Delegated && (len(headers.Values("X-Mesh-Delegate")) != 1 || httpHeaderValue(headers, "X-Mesh-Delegate") == "") {
		responseError(writer, 401, "one Telegram delegate proof is required")
		return Principal{}
	}
	if !principal.Delegated {
		owner := httpAuthBearerUser(service.Database, request, service.Configuration.TokenSecret)
		if owner.Authentication.Error != nil || owner.Authentication.Status != 0 {
			httpAuthRespond(writer, service.Counters, owner.Authentication)
			return Principal{}
		}
		principal.Account = owner.Value
	}
	context := httpContext(request)
	opened := sqlBegin(service.Database, context, nil)
	if opened.Error != nil {
		responseError(writer, 503, "Telegram purchases temporarily unavailable")
		return Principal{}
	}
	principal.Transaction = opened.Value
	if principal.Delegated {
		delegated := sessionAuthenticateTx(opened.Value, context, request, raw, service.Node, service.Configuration.BaseURL)
		if delegated.Authentication.Error != nil || delegated.Authentication.Status != 0 {
			sqlRollback(opened.Value)
			httpAuthRespond(writer, service.Counters, delegated.Authentication)
			return Principal{}
		}
		principal.Grant = delegated.Grant
		principal.Account = delegated.Grant.AccountID
	}
	return principal
}

func telegramStarsBuyer(service Service, principal Principal, writer ResponseWriter, context Context, app string, purchasing bool) int64 {
	merchant := telegramStarsMerchant(service)
	if !identityValidNamespace(app) || merchant.Bot <= 0 || !authorizationHexID(merchant.Node, 64) || merchant.Audience == "" {
		responseError(writer, 403, "Telegram application unavailable")
		return 0
	}
	if principal.Delegated && (principal.Grant.AppID != app || principal.Grant.BotID != merchant.Bot || principal.Grant.TelegramID <= 0 || (purchasing && !principal.Grant.TelegramStars)) {
		responseError(writer, 403, "Telegram purchase permission required")
		return 0
	}
	var buyer int64 = 0
	values := [3]any{principal.Account, app, timeUnix(timeNow())}
	destination := [1]any{&buyer}
	row := sqlQueryRowTx(principal.Transaction, context, "SELECT b.telegram_id FROM server_lumi_telegram b JOIN server_apps a ON a.app_id=?2 AND a.status='active' WHERE b.account_id=?1 AND NOT EXISTS(SELECT 1 FROM server_app_manifests m WHERE m.app_id=a.app_id AND (m.status<>'active' OR (m.expires_at>0 AND m.expires_at<=?3)))", values[:3:3])
	if sqlScanRow(row, destination[:1:1]) !=
		nil || buyer <= 0 || (principal.Delegated && buyer != principal.Grant.TelegramID) {
		responseError(writer, 403, "Telegram buyer is not linked to this account")
		return 0
	}
	return buyer
}

func telegramStarsSignedLaunch(service Service, principal Principal, writer ResponseWriter, context Context, app string, raw string, buyer int64, now int64) TelegramInitIdentity {
	verified := telegramInitValidate(raw, service.Configuration.LumiBotToken, now)
	if !verified.Valid || verified.UserID != buyer {
		responseError(writer, 401, "invalid Telegram launch")
		return TelegramInitIdentity{}
	}
	bound := telegramStarsStoreBindLaunch(principal.Transaction, context, telegramStarsMerchant(service), verified.Digest, principal.Account, app, buyer, verified.AuthDate+300, now)
	if bound.Error != nil {
		responseError(writer, 503, "Telegram launch temporarily unavailable")
		return TelegramInitIdentity{}
	}
	if !bound.Accepted {
		responseError(writer, 409, "Telegram launch is bound to another session")
		return TelegramInitIdentity{}
	}
	return verified
}

func telegramStarsCommit(principal Principal, writer ResponseWriter) bool {
	if sqlCommit(principal.Transaction) !=
		nil {
		responseError(writer, 503, "Telegram purchases temporarily unavailable")
		return false
	}
	return true
}

func telegramStarsAppQuery(request *Request) string {
	return urlValue(urlQuery(httpRequestURL(request)), "app_id")
}

func telegramStarsLaunch(service Service, writer ResponseWriter, request *Request) {
	if !telegramStarsUnencodedDelegateBody(writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 32768)
	var input LaunchRequest
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) {
		responseError(writer, 400, "invalid Telegram launch request")
		return
	}
	principal := telegramStarsOpen(service, writer, request, raw.Value)
	if principal.Transaction == nil {
		return
	}
	defer ignoreCleanupError(principal.Transaction.Rollback)
	context := httpContext(request)
	buyer := telegramStarsBuyer(service, principal, writer, context, input.App, false)
	if buyer == 0 {
		return
	}
	verified := telegramStarsSignedLaunch(service, principal, writer, context, input.App, input.InitData, buyer, timeUnix(timeNow()))
	if !verified.Valid || !telegramStarsCommit(principal, writer) {
		return
	}
	available := (!principal.Delegated || principal.Grant.TelegramStars) && (len(telegramStarsBotCatalogProducts(service.Configuration, input.App)) > 0)
	result := LaunchReply{App: input.App, StartParam: verified.StartParam, ChatType: verified.ChatType, Available: available}
	responseJSON(writer, 200, result)
}

func telegramStarsCatalog(service Service, writer ResponseWriter, request *Request) {
	if !telegramStarsEmptyBody(writer, request) {
		return
	}
	var empty []byte
	principal := telegramStarsOpen(service, writer, request, empty)
	if principal.Transaction == nil {
		return
	}
	defer ignoreCleanupError(principal.Transaction.Rollback)
	app := telegramStarsAppQuery(request)
	if telegramStarsBuyer(service, principal, writer, httpContext(request), app, true) == 0 || !telegramStarsCommit(principal, writer) {
		return
	}
	var value_5 CatalogReply
	value_5.Currency = "XTR"
	value_5.Products = telegramStarsBotCatalogProducts(service.Configuration, app)
	result := value_5
	responseJSON(writer, 200, result)
}

func telegramStarsCreate(service Service, writer ResponseWriter, request *Request) {
	if !telegramStarsUnencodedDelegateBody(writer, request) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 32768)
	var input CreateRequest
	if raw.Error != nil || (strictJsonDecode(raw.Value, &input) !=
		nil) || !telegramStarsBotValidID(input.Product, 1, 128) || !telegramStarsBotValidID(input.RequestID, 8, 128) {
		responseError(writer, 400, "invalid Telegram invoice request")
		return
	}
	principal := telegramStarsOpen(service, writer, request, raw.Value)
	if principal.Transaction == nil {
		return
	}
	defer ignoreCleanupError(principal.Transaction.Rollback)
	context := httpContext(request)
	buyer := telegramStarsBuyer(service, principal, writer, context, input.App, true)
	if buyer == 0 {
		return
	}
	rateKey := []string{"telegram-stars:", principal.Account}
	if !requestRateAllow(service.Limiter, service.Counters, strings.Join(rateKey, ""), 30, Duration(60000000000)) {
		responseError(writer, 429, "Telegram purchase rate limit exceeded")
		return
	}
	now := timeUnix(timeNow())
	verified := telegramStarsSignedLaunch(service, principal, writer, context, input.App, input.InitData, buyer, now)
	if !verified.Valid {
		return
	}
	merchant := telegramStarsMerchant(service)
	desired := Invoice{Account: principal.Account, App: input.App, Bot: merchant.Bot, Buyer: buyer, Node: merchant.Node, Audience: merchant.Audience, RequestID: input.RequestID, Expires: (now + 900)}
	record := telegramStarsStoreForRequest(principal.Transaction, context, desired)
	if record.Error == nil && !record.Found {
		var selected telegramStarsBotOffer
		{
			loop_items_34 := telegramStarsBotCatalogProducts(service.Configuration, input.App)
			loop_view_34 := loop_items_34[:len(loop_items_34):len(loop_items_34)]
			loop_count_34 := int64(len(loop_view_34))
			var loop_cursor_34 int64 = 0
			for loop_cursor_34 < loop_count_34 {
				loop_index_34 := loop_cursor_34
				offer := loop_view_34[loop_index_34]
				if offer.Product == input.Product {
					selected = offer
					break
				}
				loop_cursor_34++
			}
		}
		if selected.Product == "" {
			responseError(writer, 404, "Telegram product unavailable")
			return
		}
		value_13 := &desired.Reply
		var value_14 InvoiceReply
		value_14.ID = telegramTransportNonce()
		value_14.Product = selected.Product
		value_14.Amount = selected.Amount
		value_14.Units = selected.Units
		(*value_13) = value_14
		desired.Title = selected.Title
		if !authorizationHexID(desired.Reply.ID, 32) {
			responseError(writer, 503, "Telegram invoice temporarily unavailable")
			return
		}
		record = telegramStarsStoreReserve(principal.Transaction, context, desired)
	}
	if record.Error != nil || !record.Found {
		responseError(writer, 503, "Telegram invoice temporarily unavailable")
		return
	}
	invoice := record.Invoice
	if invoice.Buyer != buyer || invoice.Reply.Product != input.Product {
		responseError(writer, 409, "purchase request terms changed")
		return
	}
	result := telegramStarsStorePublicReply(invoice, now)
	if result.Status == "pending" && invoice.Checkout == "" && !telegramStarsBotOfferActive(service.Configuration, invoice) {
		responseError(writer, 404, "Telegram product unavailable")
		return
	}
	if result.Status != "pending" || result.Link != "" {
		if telegramStarsCommit(principal, writer) {
			responseJSON(writer, 200, result)
		}
		return
	}
	claim := telegramStarsStoreClaimLink(principal.Transaction, context, result.ID, now)
	if !claim.Accepted || claim.Error != nil {
		responseError(writer, 503, "Telegram invoice creation in progress")
		return
	}
	if !telegramStarsCommit(principal, writer) {
		return
	}
	link := telegramStarsBotCreateLink(context, service.Configuration.LumiBotToken, invoice)
	saved := telegramStarsStoreStoreLink(service.Database, context, result.ID, now, link)
	if link == "" || !saved.Accepted || saved.Error != nil {
		responseError(writer, 503, "Telegram invoice temporarily unavailable")
		return
	}
	result.Link = link
	responseJSON(writer, 201, result)
}

func telegramStarsInvoice(service Service, writer ResponseWriter, request *Request, cancel bool) {
	id := request.PathValue("invoice_id")
	if !authorizationHexID(id, 32) {
		responseError(writer, 404, "Telegram invoice not found")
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
	defer ignoreCleanupError(principal.Transaction.Rollback)
	context := httpContext(request)
	now := timeUnix(timeNow())
	record := telegramStarsStoreRead(principal.Transaction, context, id)
	if record.Error != nil {
		responseError(writer, 503, "Telegram invoice temporarily unavailable")
		return
	}
	invoice := record.Invoice
	merchant := telegramStarsMerchant(service)
	if !record.Found || invoice.Account != principal.Account || invoice.Bot != merchant.Bot || invoice.Node != merchant.Node || invoice.Audience != merchant.Audience || (principal.Delegated && (principal.Grant.AppID != invoice.App || !principal.Grant.TelegramStars)) {
		responseError(writer, 404, "Telegram invoice not found")
		return
	}
	buyer := telegramStarsBuyer(service, principal, writer, context, invoice.App, true)
	if buyer == 0 {
		return
	}
	if buyer != invoice.Buyer {
		responseError(writer, 404, "Telegram invoice not found")
		return
	}
	if cancel && invoice.Reply.Status == "pending" && invoice.Expires > now {
		cancelled := telegramStarsStoreCancel(principal.Transaction, context, id, now)
		if cancelled.Error != nil {
			responseError(writer, 503, "Telegram cancellation temporarily unavailable")
			return
		}
		if !cancelled.Accepted {
			responseError(writer, 409, "Telegram checkout already approved")
			return
		}
		invoice.Reply.Status = "cancelled"
	}
	if telegramStarsCommit(principal, writer) {
		result := telegramStarsStorePublicReply(invoice, now)
		if result.Link != "" && invoice.Checkout == "" && !telegramStarsBotOfferActive(service.Configuration, invoice) {
			result.Link = ""
		}
		responseJSON(writer, 200, result)
	}
}

func telegramStarsBalance(service Service, writer ResponseWriter, request *Request) {
	if !telegramStarsEmptyBody(writer, request) {
		return
	}
	var empty []byte
	principal := telegramStarsOpen(service, writer, request, empty)
	if principal.Transaction == nil {
		return
	}
	defer ignoreCleanupError(principal.Transaction.Rollback)
	app := telegramStarsAppQuery(request)
	context := httpContext(request)
	if telegramStarsBuyer(service, principal, writer, context, app, true) == 0 {
		return
	}
	balance := tokenLedgerBalanceTx(principal.Transaction, context, principal.Account, "waozi:token")
	if balance.Error != nil {
		responseError(writer, 503, "Telegram wallet balance temporarily unavailable")
		return
	}
	if telegramStarsCommit(principal, writer) {
		responseJSON(writer, 200, BalanceReply{Account: principal.Account, App: app, Asset: "waozi:token", Balance: balance.Value})
	}
}

func telegramStarsReconcile(service Service, writer ResponseWriter, request *Request) {
	if !httpAuthRequireLocalOperator(writer, request, service.Configuration.AdminToken) {
		return
	}
	raw := httpBodyReadJSON(writer, request, 128)
	var page HistoryPage
	if raw.Error != nil || (strictJsonDecode(raw.Value, &page) !=
		nil) || page.Offset < 0 || page.Offset > 1000000 {
		responseError(writer, 400, "invalid Telegram history offset")
		return
	}
	telegramStarsBotReconcile(service.Database, service.Configuration, service.Node, writer, request, page.Offset)
}
