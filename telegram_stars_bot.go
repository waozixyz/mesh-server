package main

import (
	"strconv"
	"strings"
)

type telegramStarsBotOffer struct {
	Product string `json:"product_id"`
	Title   string `json:"title"`
	Amount  int64  `json:"amount"`
	Units   int64  `json:"units"`
}

type Price struct {
	Label  string `json:"label"`
	Amount int64  `json:"amount"`
}

type CreateInvoice struct {
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Payload       string   `json:"payload"`
	ProviderToken string   `json:"provider_token"`
	Currency      string   `json:"currency"`
	Prices        [1]Price `json:"prices"`
}

type LinkReply struct {
	Ok   bool   `json:"ok"`
	Link string `json:"result"`
}

type User struct {
	ID  int64 `json:"id"`
	Bot bool  `json:"is_bot"`
}

type telegramStarsBotChat struct {
	ID   int64  `json:"id"`
	Kind string `json:"type"`
}

type PreCheckout struct {
	ID       string `json:"id"`
	User     User   `json:"from"`
	Currency string `json:"currency"`
	Amount   int64  `json:"total_amount"`
	Payload  string `json:"invoice_payload"`
}

type PaymentDetails struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"total_amount"`
	Payload  string `json:"invoice_payload"`
	Charge   string `json:"telegram_payment_charge_id"`
}

type Message struct {
	Chat    telegramStarsBotChat `json:"chat"`
	Sender  User                 `json:"from"`
	Success *PaymentDetails      `json:"successful_payment"`
	Refund  *PaymentDetails      `json:"refunded_payment"`
}

type Update struct {
	Message  Message      `json:"message"`
	Checkout *PreCheckout `json:"pre_checkout_query"`
}

type CheckoutAnswer struct {
	ID      string `json:"pre_checkout_query_id"`
	Ok      bool   `json:"ok"`
	Message string `json:"error_message,omitempty"`
}

type HistoryRequest struct {
	Offset int `json:"offset"`
	Limit  int `json:"limit"`
}

type Partner struct {
	Kind        string `json:"type"`
	Transaction string `json:"transaction_type"`
	User        User   `json:"user"`
	Payload     string `json:"invoice_payload"`
}

type telegramStarsBotTransaction struct {
	ID        string   `json:"id"`
	Amount    int64    `json:"amount"`
	Fractions int64    `json:"nanostar_amount"`
	Source    *Partner `json:"source"`
	Receiver  *Partner `json:"receiver"`
}

type Transactions struct {
	Values []telegramStarsBotTransaction `json:"transactions"`
}

type History struct {
	Ok           bool         `json:"ok"`
	Transactions Transactions `json:"result"`
}

type ReconcileReply struct {
	Seen    int `json:"seen"`
	Matched int `json:"matched"`
	Next    int `json:"next_offset"`
}

type telegramStarsBotCancelCallback func(CancelFunc)

func telegramStarsBotCancelAtReturn(Callback telegramStarsBotCancelCallback, Cancel CancelFunc) {
	Callback(Cancel)
}

func telegramStarsBotOpaqueID(value string) bool {
	if len(value) < 1 || len(value) > 256 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if octet < 33 || octet > 126 {
			return false
		}
	}
	return true
}

func telegramStarsBotPayloadID(payload string) string {
	if !strings.HasPrefix(payload, "entity_stars.") {
		return ""
	}
	id := strings.TrimPrefix(payload, "entity_stars.")
	if !authorizationHexID(id, 32) {
		return ""
	}
	return id
}

func telegramStarsBotInvoiceLink(link string) bool {
	slug := strings.TrimPrefix(link, "https://t.me/$")
	if slug == link {
		slug = strings.TrimPrefix(link, "https://t.me/invoice/")
	}
	if slug == link || len(slug) < 1 || len(slug) > 128 {
		return false
	}
	for it_index := int64(0); it_index < int64(len(slug)); it_index++ {
		octet := slug[it_index]
		if (octet < 48 || octet > 57) && (octet < 65 || octet > 90) && (octet < 97 || octet > 122) && octet != 45 && octet != 95 {
			return false
		}
	}
	return true
}

func telegramStarsBotMerchant(configuration *Config, node string) Merchant {
	bot := telegramInitBotID(configuration.LumiBotToken)
	var value_0 Merchant
	value_0.Bot = bot
	value_0.Node = node
	value_0.Audience = strings.Clone(configuration.BaseURL)
	return value_0
}

func telegramStarsBotAnswer(context Context, token string, queryID string, accepted bool) bool {
	answer := CheckoutAnswer{ID: queryID, Ok: accepted}
	if !accepted {
		answer.Message = "This offer is unavailable. Return to the app and try again."
	}
	received := telegramTransportCallJSON(context, token, "answerPreCheckoutQuery", answer)
	var decoded TelegramAnswer
	return received.Ok && (jsonUnmarshal(received.Bytes, &decoded) ==
		nil) && decoded.Ok
}

func telegramStarsBotEnabled(configuration *Config, app string) bool {
	return configuration.TelegramAccountsEnabled && configuration.LumiWebhookSecret != "" && telegramInitBotID(configuration.LumiBotToken) > 0 && tokenPolicyIssuerStatus(*(configuration)) == "ok" && configuration.TelegramStarsApps[app]

}

func telegramStarsBotProduct(configuration *Config, id string) telegramStarsBotOffer {
	product := configuration.TokenProducts[id]
	price := configuration.TelegramStarsPrices[id].
		Amount
	if price <= 0 || !telegramStarsBotValidID(id, 1, 128) || product.ProductID != id || product.TokenUnits <= 0 || product.TokenUnits > 9007199254740991 || product.TokenUnits%1000000 != 0 {
		return telegramStarsBotOffer{}
	}
	title := [2]string{strconv.FormatInt(int64(product.TokenUnits/1000000), 10), "Dew"}
	var value_11 telegramStarsBotOffer
	value_11.Product = id
	value_11.Title = strings.Join(title[:2:2], " ")
	value_11.Amount = price
	value_11.Units = product.TokenUnits
	return value_11
}

func telegramStarsBotValidID(value string, minimum int64, maximum int64) bool {
	if int64(len(value)) < minimum || int64(len(value)) > maximum || value == "." || value == ".." {
		return false
	}
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if (octet < 48 || octet > 57) && (octet < 65 || octet > 90) && (octet < 97 || octet > 122) && octet != 45 && octet != 46 && octet != 95 {
			return false
		}
	}
	return true
}

func telegramStarsBotCatalogProducts(configuration *Config, app string) []telegramStarsBotOffer {
	result := make([]telegramStarsBotOffer, 0, 32)
	if !telegramStarsBotEnabled(configuration, app) {
		return result
	}
	{
		value_1 := configuration.TelegramStarsPrices
		value_2 := make([]string, 0, len(value_1))
		for value_3 := range value_1 {
			value_2 = append(value_2, value_3)
		}
		loop_items_4 := value_2
		loop_view_4 := loop_items_4[:len(loop_items_4):len(loop_items_4)]
		loop_count_4 := int64(len(loop_view_4))
		var loop_cursor_4 int64 = 0
		for loop_cursor_4 < loop_count_4 {
			loop_index_4 := loop_cursor_4
			id := loop_view_4[loop_index_4]
			product := telegramStarsBotProduct(configuration, id)
			if product.Product != "" {
				result = append(result, product)
			}
			if len(result) > 32 {
				return make([]telegramStarsBotOffer, 0)
			}
			loop_cursor_4++
		}
	}
	return result
}

func telegramStarsBotOfferActive(configuration *Config, invoice Invoice) bool {
	{
		loop_items_0 := telegramStarsBotCatalogProducts(configuration, invoice.App)
		loop_view_0 := loop_items_0[:len(loop_items_0):len(loop_items_0)]
		loop_count_0 := int64(len(loop_view_0))
		var loop_cursor_0 int64 = 0
		for loop_cursor_0 < loop_count_0 {
			loop_index_0 := loop_cursor_0
			offer := loop_view_0[loop_index_0]
			if offer.Product == invoice.Reply.Product {
				return offer.Amount == invoice.Reply.Amount && offer.Units == invoice.Reply.Units
			}
			loop_cursor_0++
		}
	}
	return false
}

func telegramStarsBotCreateLink(context Context, token string, invoice Invoice) string {
	payload := [2]string{"entity_stars.", invoice.Reply.ID}
	prices := [1]Price{Price{Label: invoice.Title, Amount: invoice.Reply.Amount}}
	var value_2 CreateInvoice
	value_2.Title = invoice.Title
	value_2.Description = invoice.Title
	value_2.Payload = strings.Join(payload[:2:2], "")
	value_2.Currency = "XTR"
	value_2.Prices = prices
	request := value_2
	received := telegramTransportCallJSON(context, token, "createInvoiceLink", request)
	var decoded LinkReply
	if !received.Ok || (jsonUnmarshal(received.Bytes, &decoded) !=
		nil) || !decoded.Ok || !telegramStarsBotInvoiceLink(decoded.Link) {
		return ""
	}
	return decoded.Link
}

func telegramStarsBotHandle(database *Database, configuration *Config, node string, writer ResponseWriter, request *Request, raw []byte) bool {
	var update Update
	if jsonUnmarshal(raw, &update) !=
		nil {
		responseError(writer, 400, "invalid Telegram update")
		return true
	}
	message := update.Message
	if update.Checkout == nil && message.Success == nil && message.Refund == nil {
		return false
	}
	if !strictJsonValid(string(raw)) || (message.Success != nil && message.Refund != nil) || (update.Checkout != nil && (message.Success != nil || message.Refund != nil)) {
		responseError(writer, 400, "invalid Telegram payment update")
		return true
	}
	context := httpContext(request)
	merchant := telegramStarsBotMerchant(configuration, node)
	signer := PrivateKey(configuration.WaoziIssuerPrivateKey)
	if update.Checkout != nil {
		deadline := contextWithTimeout(context, Duration(8000000000))
		defer telegramStarsBotCancelAtReturn(contextCancel, deadline.Cancel)
		query := *(update.Checkout)
		if !telegramStarsBotOpaqueID(query.ID) {
			responseError(writer, 400, "invalid Telegram checkout query")
			return true
		}
		id := telegramStarsBotPayloadID(query.Payload)
		var decision Settlement
		if id != "" && query.Currency == "XTR" && query.User.ID > 0 && !query.User.Bot && merchant.Bot > 0 && merchant.Audience != "" && tokenPolicyIssuerStatus(*(configuration)) == "ok" {
			payment := Payment{InvoiceID: id, Buyer: query.User.ID, Amount: query.Amount, Currency: query.Currency}
			record := telegramStarsStoreReadQuote(database, deadline.Value, id)
			if record.Error == nil && record.Found && (record.Invoice.Checkout == query.ID || telegramStarsBotOfferActive(configuration, record.Invoice)) {
				decision = telegramStarsStoreApprove(database, deadline.Value, merchant, payment, query.ID, timeUnix(timeNow()))
			}
		}
		if !telegramStarsBotAnswer(deadline.Value, configuration.LumiBotToken, query.ID, decision.Accepted && decision.Error == nil) {
			responseError(writer, 503, "Telegram checkout reply temporarily unavailable")
		} else {
			responseJSON(writer, 200, true)
		}
		return true
	}
	refund := message.Refund != nil
	var value_11 *PaymentDetails
	if refund {
		value_11 = message.Refund
	} else {
		value_11 = message.Success
	}
	details := value_11
	if !strings.HasPrefix(details.Payload, "entity_stars.") {
		return false
	}
	id := telegramStarsBotPayloadID(details.Payload)
	buyer := message.Sender.ID
	if refund {
		buyer = message.Chat.ID
	}
	if id == "" || buyer <= 0 || (refund && message.Chat.Kind != "private") || !refund && (message.Sender.Bot || (message.Chat.Kind == "private" && message.Chat.ID != buyer)) || details.Currency != "XTR" || details.Amount <= 0 || !telegramStarsBotOpaqueID(details.Charge) {
		responseError(writer, 400, "invalid Telegram payment")
		return true
	}
	payment := Payment{InvoiceID: id, Buyer: buyer, Amount: details.Amount, Currency: details.Currency, Charge: details.Charge}
	settled := telegramStarsStoreSettle(database, context, merchant, payment, signer, refund)
	if settled.Error != nil {
		responseError(writer, 503, "Telegram payment temporarily unavailable")
	} else if !settled.Accepted {
		responseError(writer, 409, "Telegram payment does not match an approved invoice")
	} else {
		responseJSON(writer, 200, true)
	}
	return true
}

func telegramStarsBotReconcile(database *Database, configuration *Config, node string, writer ResponseWriter, request *Request, offset int) {
	context := httpContext(request)
	merchant := telegramStarsBotMerchant(configuration, node)
	signer := PrivateKey(configuration.WaoziIssuerPrivateKey)
	if merchant.Bot <= 0 || merchant.Audience == "" || tokenPolicyIssuerStatus(*(configuration)) != "ok" {
		responseError(writer, 503, "Telegram reconciliation unavailable")
		return
	}
	received := telegramTransportCallJSON(context, configuration.LumiBotToken, "getStarTransactions", HistoryRequest{Offset: offset, Limit: 32})
	var history History
	if !received.Ok || (jsonUnmarshal(received.Bytes, &history) !=
		nil) || !history.Ok || len(history.Transactions.Values) > 32 {
		responseError(writer, 503, "Telegram history temporarily unavailable")
		return
	}
	result := ReconcileReply{Seen: len(history.Transactions.Values), Next: (offset + len(history.Transactions.Values))}
	for _, transaction := range history.Transactions.Values {
		refund := transaction.Receiver != nil
		if (transaction.Source == nil && !refund) || (transaction.Source != nil && refund) || transaction.Fractions != 0 || !telegramStarsBotOpaqueID(transaction.ID) {
			continue
		}
		var value_9 *Partner
		if refund {
			value_9 = transaction.Receiver
		} else {
			value_9 = transaction.Source
		}
		partner := value_9
		if partner.Kind != "user" || partner.User.Bot || partner.User.ID <= 0 || partner.Transaction != "invoice_payment" && (!refund || partner.Transaction != "" || partner.Payload != "") {
			continue
		}
		id := telegramStarsBotPayloadID(partner.Payload)
		if (id == "" && (!refund || partner.Payload != "")) || transaction.Amount == -9223372036854775808 {
			continue
		}
		amount := transaction.Amount
		if refund && amount < 0 {
			amount = 0 - amount
		}
		if amount <= 0 {
			continue
		}
		payment := Payment{InvoiceID: id, Buyer: partner.User.ID, Amount: amount, Currency: "XTR", Charge: transaction.ID}
		settled := telegramStarsStoreSettle(database, context, merchant, payment, signer, refund)
		if settled.Error != nil {
			responseError(writer, 503, "Telegram payment temporarily unavailable")
			return
		}
		if settled.Accepted {
			result.Matched++
		}
	}
	responseJSON(writer, 200, result)
}
