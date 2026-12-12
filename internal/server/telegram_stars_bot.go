package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"mesh/internal/settings"
	"mesh/internal/telegram"
	"mesh/internal/transport"
	"mesh/internal/wire"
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

func telegramStarsBotOpaqueID(value string) bool {
	if len(value) < 1 || len(value) > 256 {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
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
	for index := int64(0); index < int64(len(slug)); index++ {
		octet := slug[index]
		if (octet < 48 || octet > 57) && (octet < 65 || octet > 90) && (octet < 97 || octet > 122) && octet != 45 && octet != 95 {
			return false
		}
	}
	return true
}

func telegramStarsBotMerchant(configuration *settings.Config, node string) Merchant {
	bot := telegramInitBotID(configuration.LumiBotToken)
	var merchant Merchant
	merchant.Bot = bot
	merchant.Node = node
	merchant.Audience = strings.Clone(configuration.BaseURL)
	return merchant
}

func telegramStarsBotAnswer(ctx context.Context, token string, queryID string, accepted bool) bool {
	answer := CheckoutAnswer{ID: queryID, Ok: accepted}
	if !accepted {
		answer.Message = "This offer is unavailable. Return to the app and try again."
	}
	received := telegram.CallJSON(ctx, token, "answerPreCheckoutQuery", answer)
	var decoded telegram.TelegramAnswer
	return received.Ok && (json.Unmarshal(received.Bytes, &decoded) == nil) && decoded.Ok
}

func telegramStarsBotEnabled(configuration *settings.Config, app string) bool {
	return configuration.TelegramAccountsEnabled && configuration.LumiWebhookSecret != "" && telegramInitBotID(configuration.LumiBotToken) > 0 && tokenPolicyIssuerStatus(*(configuration)) == "ok" && configuration.TelegramStarsApps[app]
}

func telegramStarsBotProduct(configuration *settings.Config, id string) telegramStarsBotOffer {
	product := configuration.TokenProducts[id]
	price := configuration.TelegramStarsPrices[id].Amount
	if price <= 0 || !telegramStarsBotValidID(id, 1, 128) || product.ProductID != id || product.TokenUnits <= 0 || product.TokenUnits > 9007199254740991 || product.TokenUnits%1000000 != 0 {
		return telegramStarsBotOffer{}
	}
	title := [2]string{strconv.FormatInt(int64(product.TokenUnits/1000000), 10), "Dew"}
	var offer telegramStarsBotOffer
	offer.Product = id
	offer.Title = strings.Join(title[:2:2], " ")
	offer.Amount = price
	offer.Units = product.TokenUnits
	return offer
}

func telegramStarsBotValidID(value string, minimum int64, maximum int64) bool {
	if int64(len(value)) < minimum || int64(len(value)) > maximum || value == "." || value == ".." {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if (octet < 48 || octet > 57) && (octet < 65 || octet > 90) && (octet < 97 || octet > 122) && octet != 45 && octet != 46 && octet != 95 {
			return false
		}
	}
	return true
}

func telegramStarsBotCatalogProducts(configuration *settings.Config, app string) []telegramStarsBotOffer {
	result := make([]telegramStarsBotOffer, 0, 32)
	if !telegramStarsBotEnabled(configuration, app) {
		return result
	}
	{
		productIDs := make([]string, 0, len(configuration.TelegramStarsPrices))
		for productID := range configuration.TelegramStarsPrices {
			productIDs = append(productIDs, productID)
		}
		for _, id := range productIDs {
			product := telegramStarsBotProduct(configuration, id)
			if product.Product != "" {
				result = append(result, product)
			}
			if len(result) > 32 {
				return make([]telegramStarsBotOffer, 0)
			}
		}
	}
	return result
}

func telegramStarsBotOfferActive(configuration *settings.Config, invoice Invoice) bool {
	for _, offer := range telegramStarsBotCatalogProducts(configuration, invoice.App) {
		if offer.Product == invoice.Reply.Product {
			return offer.Amount == invoice.Reply.Amount && offer.Units == invoice.Reply.Units
		}
	}
	return false
}

func telegramStarsBotCreateLink(ctx context.Context, token string, invoice Invoice) string {
	payload := [2]string{"entity_stars.", invoice.Reply.ID}
	prices := [1]Price{Price{Label: invoice.Title, Amount: invoice.Reply.Amount}}
	var request CreateInvoice
	request.Title = invoice.Title
	request.Description = invoice.Title
	request.Payload = strings.Join(payload[:2:2], "")
	request.Currency = "XTR"
	request.Prices = prices
	received := telegram.CallJSON(ctx, token, "createInvoiceLink", request)
	var decoded LinkReply
	if !received.Ok || (json.Unmarshal(received.Bytes, &decoded) != nil) || !decoded.Ok || !telegramStarsBotInvoiceLink(decoded.Link) {
		return ""
	}
	return decoded.Link
}

func telegramStarsBotHandle(database *sql.DB, configuration *settings.Config, node string, writer http.ResponseWriter, request *http.Request, raw []byte) bool {
	var update Update
	if json.Unmarshal(raw, &update) != nil {
		transport.WriteError(writer, 400, "invalid Telegram update")
		return true
	}
	message := update.Message
	if update.Checkout == nil && message.Success == nil && message.Refund == nil {
		return false
	}
	if !wire.ValidStrictJSON(string(raw)) || (message.Success != nil && message.Refund != nil) || (update.Checkout != nil && (message.Success != nil || message.Refund != nil)) {
		transport.WriteError(writer, 400, "invalid Telegram payment update")
		return true
	}
	ctx := request.Context()
	merchant := telegramStarsBotMerchant(configuration, node)
	signer := ed25519.PrivateKey(configuration.WaoziIssuerPrivateKey)
	if update.Checkout != nil {
		deadline, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		query := *(update.Checkout)
		if !telegramStarsBotOpaqueID(query.ID) {
			transport.WriteError(writer, 400, "invalid Telegram checkout query")
			return true
		}
		id := telegramStarsBotPayloadID(query.Payload)
		var decision Settlement
		if id != "" && query.Currency == "XTR" && query.User.ID > 0 && !query.User.Bot && merchant.Bot > 0 && merchant.Audience != "" && tokenPolicyIssuerStatus(*(configuration)) == "ok" {
			payment := Payment{InvoiceID: id, Buyer: query.User.ID, Amount: query.Amount, Currency: query.Currency}
			record := telegramStarsStoreReadQuote(database, deadline, id)
			if record.Error == nil && record.Found && (record.Invoice.Checkout == query.ID || telegramStarsBotOfferActive(configuration, record.Invoice)) {
				decision = telegramStarsStoreApprove(database, deadline, merchant, payment, query.ID, time.Now().Unix())
			}
		}
		if !telegramStarsBotAnswer(deadline, configuration.LumiBotToken, query.ID, decision.Accepted && decision.Error == nil) {
			transport.WriteError(writer, 503, "Telegram checkout reply temporarily unavailable")
		} else {
			transport.WriteJSON(writer, 200, true)
		}
		return true
	}
	refund := message.Refund != nil
	var details *PaymentDetails
	if refund {
		details = message.Refund
	} else {
		details = message.Success
	}
	if !strings.HasPrefix(details.Payload, "entity_stars.") {
		return false
	}
	id := telegramStarsBotPayloadID(details.Payload)
	buyer := message.Sender.ID
	if refund {
		buyer = message.Chat.ID
	}
	if id == "" || buyer <= 0 || (refund && message.Chat.Kind != "private") || !refund && (message.Sender.Bot || (message.Chat.Kind == "private" && message.Chat.ID != buyer)) || details.Currency != "XTR" || details.Amount <= 0 || !telegramStarsBotOpaqueID(details.Charge) {
		transport.WriteError(writer, 400, "invalid Telegram payment")
		return true
	}
	payment := Payment{InvoiceID: id, Buyer: buyer, Amount: details.Amount, Currency: details.Currency, Charge: details.Charge}
	settled := telegramStarsStoreSettle(database, ctx, merchant, payment, signer, refund)
	if settled.Error != nil {
		transport.WriteError(writer, 503, "Telegram payment temporarily unavailable")
	} else if !settled.Accepted {
		transport.WriteError(writer, 409, "Telegram payment does not match an approved invoice")
	} else {
		transport.WriteJSON(writer, 200, true)
	}
	return true
}

func telegramStarsBotReconcile(database *sql.DB, configuration *settings.Config, node string, writer http.ResponseWriter, request *http.Request, offset int) {
	ctx := request.Context()
	merchant := telegramStarsBotMerchant(configuration, node)
	signer := ed25519.PrivateKey(configuration.WaoziIssuerPrivateKey)
	if merchant.Bot <= 0 || merchant.Audience == "" || tokenPolicyIssuerStatus(*(configuration)) != "ok" {
		transport.WriteError(writer, 503, "Telegram reconciliation unavailable")
		return
	}
	received := telegram.CallJSON(ctx, configuration.LumiBotToken, "getStarTransactions", HistoryRequest{Offset: offset, Limit: 32})
	var history History
	if !received.Ok || (json.Unmarshal(received.Bytes, &history) != nil) || !history.Ok || len(history.Transactions.Values) > 32 {
		transport.WriteError(writer, 503, "Telegram history temporarily unavailable")
		return
	}
	result := ReconcileReply{Seen: len(history.Transactions.Values), Next: (offset + len(history.Transactions.Values))}
	for _, transaction := range history.Transactions.Values {
		refund := transaction.Receiver != nil
		if (transaction.Source == nil && !refund) || (transaction.Source != nil && refund) || transaction.Fractions != 0 || !telegramStarsBotOpaqueID(transaction.ID) {
			continue
		}
		var partner *Partner
		if refund {
			partner = transaction.Receiver
		} else {
			partner = transaction.Source
		}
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
		settled := telegramStarsStoreSettle(database, ctx, merchant, payment, signer, refund)
		if settled.Error != nil {
			transport.WriteError(writer, 503, "Telegram payment temporarily unavailable")
			return
		}
		if settled.Accepted {
			result.Matched++
		}
	}
	transport.WriteJSON(writer, 200, result)
}
