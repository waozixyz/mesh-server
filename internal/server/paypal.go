package server

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/settings"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

const paypalRoot = "/api/v1/tokens/purchases/paypal"
const paypalDewUnits = 1000000
const paypalMinimumDew = 100
const paypalMaximumDew = 5000

// One account can buy this much in a day, which limits a stolen card.
const paypalDailyDew = 10000

type paypalOrderReply struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Dew       int64  `json:"dew"`
	Cents     int64  `json:"usd_cents"`
	CreatedAt string `json:"created_at"`
}

type paypalReply struct {
	Available  bool               `json:"available"`
	MinimumDew int64              `json:"minimum_dew"`
	MaximumDew int64              `json:"maximum_dew"`
	Orders     []paypalOrderReply `json:"orders"`
}

type paypalCreatedReply struct {
	ID      string `json:"id"`
	Dew     int64  `json:"dew"`
	Cents   int64  `json:"usd_cents"`
	PayLink string `json:"pay_url"`
}

func (server *Server) registerPayPal(mux *http.ServeMux) {
	mux.HandleFunc("GET "+paypalRoot, server.handlePayPal)
	mux.HandleFunc("POST "+paypalRoot, server.handlePayPalCreate)
	mux.HandleFunc("POST "+paypalRoot+"/webhook", server.handlePayPalWebhook)
}

// paypalPrice is the Monero price of the Dew in US cents, rounded up. It is
// zero while the node has no fresh rate.
func paypalPrice(cfg *settings.Config, dew int64, now int64) int64 {
	rate := exchangeRateCurrent(now)
	if rate.Cents <= 0 || cfg.MoneroRateAtomicAmount <= 0 || cfg.MoneroRateTokenUnits <= 0 {
		return 0
	}
	price := big.NewInt(dew)
	price.Mul(price, big.NewInt(paypalDewUnits))
	price.Mul(price, big.NewInt(cfg.MoneroRateAtomicAmount))
	price.Mul(price, big.NewInt(rate.Cents))
	divisor := new(big.Int).Mul(big.NewInt(cfg.MoneroRateTokenUnits), big.NewInt(1000000000000))
	price.Add(price, divisor)
	price.Sub(price, big.NewInt(1))
	price.Quo(price, divisor)
	if !price.IsInt64() || price.Int64() > 10000000 {
		return 0
	}
	return price.Int64()
}

func paypalAvailable(cfg *settings.Config, now int64) bool {
	return cfg.PayPal.Configured() && cfg.TokenDirectPurchasesEnabled && len(cfg.WaoziIssuerPrivateKey) == 64 &&
		paypalPrice(cfg, paypalMinimumDew, now) > 0
}

// paypalPriceAccepted keeps the price the buyer saw while the market moved by
// at most two percent.
func paypalPriceAccepted(shown int64, price int64) bool {
	difference := shown - price
	if difference < 0 {
		difference = -difference
	}
	return price > 0 && shown > 0 && difference*100 <= price*2+100
}

func (server *Server) paypalOwner(writer http.ResponseWriter, request *http.Request) string {
	user := authn.BearerUser(server.Store.Database, request, server.Cfg.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, server.Metrics, user.Authentication)
		return ""
	}
	writer.Header().Set("Cache-Control", "private, no-store")
	return user.Value
}

// handlePayPal tells whether PayPal can be used and lists the account's latest
// payments. It first looks up the ones that are still under way.
func (server *Server) handlePayPal(writer http.ResponseWriter, request *http.Request) {
	owner := server.paypalOwner(writer, request)
	if owner == "" {
		return
	}
	now := time.Now().Unix()
	reply := paypalReply{
		Available:  paypalAvailable(&server.Cfg, now),
		MinimumDew: paypalMinimumDew,
		MaximumDew: paypalMaximumDew,
		Orders:     make([]paypalOrderReply, 0),
	}
	if !server.Cfg.PayPal.Configured() {
		transport.WriteJSON(writer, 200, reply)
		return
	}
	database := server.Store.Database
	err := paypalEnsure(request.Context(), database)
	if err == nil {
		var waiting []paypalOrder
		waiting, err = paypalList(request.Context(), database,
			"WHERE account_id=?1 AND merchant=?2 AND provider_id<>'' AND state IN ('open','pending') AND checked_at<=?3 ORDER BY created_at DESC,id LIMIT 3",
			owner, server.Cfg.PayPal.ClientID, now-10)
		paypalCheckAll(request.Context(), database, &server.Cfg, waiting)
	}
	var orders []paypalOrder
	if err == nil {
		orders, err = paypalList(request.Context(), database,
			"WHERE account_id=?1 AND state NOT IN ('open','expired') ORDER BY created_at DESC,id LIMIT 3", owner)
	}
	if err != nil {
		slog.Error("PayPal orders", "error", err)
		transport.WriteError(writer, 503, "PayPal payments unavailable")
		return
	}
	for _, order := range orders {
		reply.Orders = append(reply.Orders, paypalOrderReply{
			ID:        order.ID,
			Status:    order.State,
			Dew:       order.Units / paypalDewUnits,
			Cents:     order.Cents,
			CreatedAt: time.Unix(order.Created, 0).UTC().Format(time.RFC3339),
		})
	}
	transport.WriteJSON(writer, 200, reply)
}

func (server *Server) handlePayPalCreate(writer http.ResponseWriter, request *http.Request) {
	owner := server.paypalOwner(writer, request)
	if owner == "" {
		return
	}
	raw := transport.ReadJSON(writer, request, 4096)
	var input struct {
		Dew      int64  `json:"dew"`
		Cents    int64  `json:"usd_cents"`
		Language string `json:"language"`
	}
	if raw.Error != nil || wire.DecodeStrictJSON(raw.Value, &input) != nil || input.Dew < paypalMinimumDew || input.Dew > paypalMaximumDew {
		transport.WriteError(writer, 400, "invalid PayPal purchase")
		return
	}
	now := time.Now().Unix()
	if !paypalAvailable(&server.Cfg, now) {
		transport.WriteError(writer, 503, "PayPal purchases disabled")
		return
	}
	if !transport.RequestRateAllow(server.Limiter, server.Metrics, "paypal:"+owner, 20, time.Hour) {
		transport.WriteError(writer, 429, "too many PayPal purchases")
		return
	}
	if !paypalPriceAccepted(input.Cents, paypalPrice(&server.Cfg, input.Dew, now)) {
		transport.WriteError(writer, 409, "price changed")
		return
	}
	database := server.Store.Database
	err := paypalEnsure(request.Context(), database)
	bought := int64(0)
	if err == nil {
		err = database.QueryRowContext(request.Context(),
			"SELECT COALESCE(SUM(units),0) FROM paypal_orders WHERE account_id=?1 AND created_at>?2 AND state IN ('pending','credited')",
			owner, now-86400).Scan(&bought)
	}
	if err != nil {
		transport.WriteError(writer, 503, "PayPal payments unavailable")
		return
	}
	if bought+input.Dew*paypalDewUnits > paypalDailyDew*paypalDewUnits {
		transport.WriteError(writer, 429, "daily PayPal limit reached")
		return
	}
	random := make([]byte, 16)
	_, err = rand.Read(random)
	if err != nil {
		transport.WriteError(writer, 503, "PayPal payments unavailable")
		return
	}
	order := paypalOrder{
		ID:       hex.EncodeToString(random),
		Account:  owner,
		Merchant: server.Cfg.PayPal.ClientID,
		Units:    input.Dew * paypalDewUnits,
		Cents:    input.Cents,
	}
	var link string
	order.ProviderID, link, err = paypalCreate(request.Context(), server.Cfg.PayPal, order, input.Language)
	if err != nil {
		slog.Warn("PayPal order not created", "error", err)
		transport.WriteError(writer, 502, "PayPal is not answering")
		return
	}
	// The buyer sees the payment page only after the order is saved here.
	_, err = database.ExecContext(request.Context(),
		"INSERT INTO paypal_orders(id,account_id,merchant,units,cents,provider_id,created_at,next_check) VALUES(?1,?2,?3,?4,?5,?6,?7,?8)",
		order.ID, order.Account, order.Merchant, order.Units, order.Cents, order.ProviderID, now, now+60)
	if err != nil {
		slog.Error("save PayPal order", "error", err)
		transport.WriteError(writer, 503, "PayPal payments unavailable")
		return
	}
	transport.WriteJSON(writer, 201, paypalCreatedReply{ID: order.ID, Dew: input.Dew, Cents: order.Cents, PayLink: link})
}

type paypalEvent struct {
	Type     string `json:"event_type"`
	Resource struct {
		ID            string       `json:"id"`
		Links         []paypalLink `json:"links"`
		Supplementary struct {
			Related struct {
				OrderID   string `json:"order_id"`
				CaptureID string `json:"capture_id"`
			} `json:"related_ids"`
		} `json:"supplementary_data"`
	} `json:"resource"`
}

// paypalEventIDs lists every PayPal ID of an event that can name an order. A
// refund names its payment only in a link.
func paypalEventIDs(event paypalEvent) []string {
	related := event.Resource.Supplementary.Related
	candidates := []string{event.Resource.ID, related.OrderID, related.CaptureID}
	for _, link := range event.Resource.Links {
		if link.Rel == "up" {
			candidates = append(candidates, link.Href[strings.LastIndex(link.Href, "/")+1:])
		}
	}
	var ids []string
	for _, candidate := range candidates {
		if paypalValidID(candidate) {
			ids = append(ids, candidate)
		}
	}
	return ids
}

func (server *Server) paypalEventOrder(request *http.Request, event paypalEvent) (paypalOrder, error) {
	for _, id := range paypalEventIDs(event) {
		row := server.Store.Database.QueryRowContext(request.Context(),
			"SELECT "+paypalColumns+" FROM paypal_orders WHERE merchant=?1 AND (provider_id=?2 OR capture_id=?2)",
			server.Cfg.PayPal.ClientID, id)
		order, err := paypalScan(row)
		if !errors.Is(err, sql.ErrNoRows) {
			return order, err
		}
	}
	return paypalOrder{}, sql.ErrNoRows
}

// handlePayPalWebhook only wakes the check of one order. PayPal's own answer
// decides about the Dew, except for a payment that PayPal took back.
func (server *Server) handlePayPalWebhook(writer http.ResponseWriter, request *http.Request) {
	if !server.Cfg.PayPal.Configured() {
		transport.WriteError(writer, 503, "PayPal purchases disabled")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(request.Body, 262145))
	var event paypalEvent
	if err != nil || len(raw) > 262144 || json.Unmarshal(raw, &event) != nil || event.Type == "" {
		transport.WriteError(writer, 400, "invalid PayPal event")
		return
	}
	database := server.Store.Database
	err = paypalEnsure(request.Context(), database)
	if err != nil {
		transport.WriteError(writer, 503, "PayPal payments unavailable")
		return
	}
	order, err := server.paypalEventOrder(request, event)
	if errors.Is(err, sql.ErrNoRows) {
		// Other sales of the same PayPal account are none of our business.
		transport.WriteJSON(writer, 200, true)
		return
	}
	if err != nil {
		transport.WriteError(writer, 503, "PayPal payments unavailable")
		return
	}
	err = paypalVerifyEvent(request.Context(), server.Cfg.PayPal, request.Header, raw)
	if errors.Is(err, errPayPalRejected) {
		transport.WriteError(writer, 401, "invalid PayPal signature")
		return
	}
	if err == nil && event.Type == "PAYMENT.CAPTURE.REVERSED" {
		_, err = database.ExecContext(request.Context(), "UPDATE paypal_orders SET reversed=1 WHERE id=?1", order.ID)
		order.Reversed = true
	}
	if err == nil {
		err = paypalCheck(request.Context(), database, &server.Cfg, order)
	}
	if err != nil {
		// PayPal sends the event again.
		slog.Warn("PayPal event not settled", "order", order.ID, "error", err)
		transport.WriteError(writer, 503, "PayPal payment pending")
		return
	}
	transport.WriteJSON(writer, 200, true)
}
