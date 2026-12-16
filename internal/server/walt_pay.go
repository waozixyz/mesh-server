package server

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/settings"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type waltProduct struct {
	Product string `json:"product_id"`
	Amount  string `json:"amount_atoms"`
	Units   string `json:"token_units"`
}

type waltReply struct {
	Account  string `json:"account_id"`
	App      string `json:"app_id"`
	ID       string `json:"id"`
	Status   string `json:"status"`
	Product  string `json:"product_id"`
	Currency string `json:"currency"`
	Amount   string `json:"amount_atoms"`
	Units    string `json:"token_units"`
	Expires  int64  `json:"expires_at"`
	BotURL   string `json:"bot_url,omitempty"`
	Receipt  string `json:"receipt_id,omitempty"`
}

func waltUnavailable(cfg *settings.Config, app string) string {
	switch {
	case cfg.WaltPay.Key == "" || cfg.WaltPay.Store == "":
		return "merchant_not_configured"
	case !cfg.WaltPay.Eligible:
		return "product_eligibility_unconfirmed"
	case !cfg.WaltPay.BotReady || telegramInitBotID(cfg.LumiBotToken) <= 0 || cfg.LumiWebhookSecret == "":
		return "bot_not_ready"
	case len(cfg.WaoziIssuerPrivateKey) != 64:
		return "issuer_unavailable"
	case !cfg.WaltPay.Apps[app]:
		return "app_unavailable"
	}
	return ""
}

func waltProducts(cfg *settings.Config) []waltProduct {
	products := make([]waltProduct, 0)
	for id, atoms := range cfg.WaltPay.Prices {
		product, ok := cfg.TokenProducts[id]
		if ok && product.ProductID == id && len(id) <= 80 && product.TokenUnits > 0 && atoms >= 100 && atoms <= 2100000000000000 {
			products = append(products, waltProduct{id, strconv.FormatInt(atoms, 10), strconv.FormatInt(product.TokenUnits, 10)})
		}
	}
	sort.Slice(products, func(i, j int) bool {
		return products[i].Product < products[j].Product
	})
	return products
}

func waltToken(key, id string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("walt-intent-v1:" + id))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func waltHash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func waltPublic(order waltIntent, cfg *settings.Config) waltReply {
	reply := waltReply{ID: order.ID, Status: order.State, Product: order.Product, Currency: "BTC", Amount: strconv.FormatInt(order.Amount, 10), Units: strconv.FormatInt(order.Units, 10), Expires: order.Expires, Receipt: order.Receipt}
	reply.Account = order.Account
	reply.App = order.App
	switch order.State {
	case "pending":
		reply.Status = "awaiting_payer"
		if order.Redeemed > 0 {
			reply.Status = "creating"
		}
	case "ACTIVE":
		reply.Status = "active"
	case "EXPIRED":
		reply.Status = "expired"
	case "CANCELLED":
		reply.Status = "cancelled"
	}
	// This deadline only bounds first redemption. Once claimed, the upstream
	// order may remain payable for its full timeout starting at creation.
	if order.Redeemed == 0 && order.State == "pending" && order.Expires <= time.Now().Unix() {
		reply.Status = "expired"
	}
	if order.Redeemed == 0 && reply.Status == "awaiting_payer" && order.Store == cfg.WaltPay.Store && waltUnavailable(cfg, order.App) == "" && order.Hash == waltHash(waltToken(cfg.WaltPay.Key, order.ID)) {
		reply.BotURL = "https://t.me/inlumi_bot?start=dew_" + waltToken(cfg.WaltPay.Key, order.ID)
	}
	return reply
}

func (server *Server) registerWalt(mux *http.ServeMux) {
	mux.HandleFunc("GET "+waltRoot+"/capabilities", server.handleWaltCapabilities)
	mux.HandleFunc("POST "+waltRoot+"/intents", server.handleWaltIntent)
	mux.HandleFunc("GET "+waltRoot+"/orders/{id}", server.handleWaltOrder)
	mux.HandleFunc("POST "+waltRoot+"/webhook", server.handleWaltWebhook)
}

func (server *Server) waltOwner(w http.ResponseWriter, r *http.Request) string {
	owner := authn.BearerUser(server.Store.Database, r, server.Cfg.TokenSecret)
	if owner.Authentication.Error != nil || owner.Authentication.Status != 0 {
		authn.Respond(w, server.Metrics, owner.Authentication)
		return ""
	}
	return owner.Value
}

func (server *Server) handleWaltCapabilities(w http.ResponseWriter, r *http.Request) {
	owner := server.waltOwner(w, r)
	if owner == "" {
		return
	}
	reason := waltUnavailable(&server.Cfg, r.URL.Query().Get("app_id"))
	if reason == "" {
		var buyer int64
		err := server.Store.Database.QueryRowContext(r.Context(), "SELECT b.telegram_id FROM server_lumi_telegram b JOIN server_apps a ON a.app_id=? AND a.status='active' WHERE b.account_id=?", r.URL.Query().Get("app_id"), owner).Scan(&buyer)
		if err != nil || buyer <= 0 {
			reason = "telegram_link_required"
		}
	}
	products := make([]waltProduct, 0)
	if reason == "" {
		products = waltProducts(&server.Cfg)
		if len(products) == 0 {
			reason = "products_unavailable"
		}
	}
	transport.WriteJSON(w, 200, struct {
		Available            bool          `json:"available"`
		Reason               string        `json:"reason"`
		Currency             string        `json:"currency"`
		Handoff              string        `json:"handoff"`
		Products             []waltProduct `json:"products"`
		RequiresSignedIntent bool          `json:"requires_signed_intent"`
	}{reason == "", reason, "BTC", "telegram_bot", products, true})
}

func (server *Server) handleWaltIntent(w http.ResponseWriter, r *http.Request) {
	owner := server.waltOwner(w, r)
	if owner == "" {
		return
	}
	raw := transport.ReadJSON(w, r, 4096)
	var input struct {
		App            string `json:"app_id"`
		Product        string `json:"product_id"`
		Request        string `json:"request_id"`
		ExpectedAmount string `json:"expected_amount_atoms"`
		ExpectedUnits  string `json:"expected_token_units"`
	}
	if raw.Error != nil || wire.DecodeStrictJSON(raw.Value, &input) != nil || !wire.ValidNamespace(input.App) || !telegramStarsBotValidID(input.Request, 8, 128) {
		transport.WriteError(w, 400, "invalid Walt intent")
		return
	}
	if waltUnavailable(&server.Cfg, input.App) != "" {
		transport.WriteError(w, 503, "Walt unavailable")
		return
	}
	if r.Header.Get("X-Mesh-Tx") == "" {
		transport.WriteError(w, 401, "signed transaction required")
		return
	}
	tokens := server.tokens()
	authorization := tokenPolicyAuthorize(tokens.Database, r.Context(), r, raw.Value, owner, input.App, "waozi:token", "purchase", tokens.Verify, tokens.ReplayError)
	if authorization.Authentication.Error != nil || authorization.Authentication.Status != 0 {
		if authorization.Signed {
			signedTxForget(tokens.Database, r.Context(), authorization.Value)
		}
		authn.Respond(w, server.Metrics, authorization.Authentication)
		return
	}
	completed := false
	defer tokenHTTPForgetOnFailure(tokens.Database, r.Context(), authorization, &completed)
	if !transport.RequestRateAllow(server.Limiter, server.Metrics, "walt:"+owner, 30, time.Minute) || waltEnsure(tokens.Database, r.Context()) != nil {
		transport.WriteError(w, 503, "Walt intents temporarily unavailable")
		return
	}
	tx, err := tokens.Database.BeginTx(r.Context(), nil)
	if err != nil {
		transport.WriteError(w, 503, "Walt store unavailable")
		return
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	var buyer int64
	err = tx.QueryRowContext(r.Context(), "SELECT b.telegram_id FROM server_lumi_telegram b JOIN server_apps a ON a.app_id=? AND a.status='active' WHERE b.account_id=? AND NOT EXISTS(SELECT 1 FROM server_app_manifests m WHERE m.app_id=a.app_id AND (m.status<>'active' OR (m.expires_at>0 AND m.expires_at<=?)))", input.App, owner, time.Now().Unix()).Scan(&buyer)
	if err != nil || buyer <= 0 {
		transport.WriteError(w, 403, "verified Telegram link required")
		return
	}
	order, err := waltScan(tx.QueryRowContext(r.Context(), "SELECT "+waltColumns+" FROM walt_intents WHERE account_id=? AND app_id=? AND request_id=?", owner, input.App, input.Request))
	if errors.Is(err, sql.ErrNoRows) {
		var selected waltProduct
		for _, product := range waltProducts(&server.Cfg) {
			if product.Product == input.Product {
				selected = product
			}
		}
		if selected.Product == "" {
			transport.WriteError(w, 404, "Walt product unavailable")
			return
		}
		if selected.Amount != input.ExpectedAmount || selected.Units != input.ExpectedUnits {
			transport.WriteError(w, 409, "quote_changed")
			return
		}
		nonce := make([]byte, 32)
		if _, err = rand.Read(nonce); err != nil {
			transport.WriteError(w, 503, "Walt entropy unavailable")
			return
		}
		id := hex.EncodeToString(nonce)
		amount, _ := strconv.ParseInt(selected.Amount, 10, 64)
		units, _ := strconv.ParseInt(selected.Units, 10, 64)
		order = waltIntent{ID: id, Account: owner, App: input.App, Product: input.Product, Request: input.Request, Store: server.Cfg.WaltPay.Store, Node: server.Node.ID, Bot: telegramInitBotID(server.Cfg.LumiBotToken), Buyer: buyer, Amount: amount, Units: units, Expires: time.Now().Unix() + 900, Hash: waltHash(waltToken(server.Cfg.WaltPay.Key, id)), State: "pending"}
		providerRequest, _ := json.Marshal(waltCreateRequest{Amount: waltMoney{waltBTC(order.Amount), "BTC"}, ExternalID: order.ID, Description: "Dew purchase " + order.Product, Timeout: 900, Buyer: order.Buyer})
		order.ProviderRequest = string(providerRequest)
		_, err = tx.ExecContext(r.Context(), "INSERT INTO walt_intents(id,account_id,app_id,product_id,request_id,store_id,node_id,bot_id,buyer_id,amount,units,expires,token_hash,provider_request) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)", order.ID, order.Account, order.App, order.Product, order.Request, order.Store, order.Node, order.Bot, order.Buyer, order.Amount, order.Units, order.Expires, order.Hash, order.ProviderRequest)
	}
	if err != nil {
		transport.WriteError(w, 503, "Walt intent persistence failed")
		return
	}
	if order.Product != input.Product || strconv.FormatInt(order.Amount, 10) != input.ExpectedAmount || strconv.FormatInt(order.Units, 10) != input.ExpectedUnits || order.Buyer != buyer || order.Store != server.Cfg.WaltPay.Store || order.Node != server.Node.ID || order.Bot != telegramInitBotID(server.Cfg.LumiBotToken) {
		transport.WriteError(w, 409, "Walt request terms changed")
		return
	}
	if tx.Commit() != nil {
		transport.WriteError(w, 503, "Walt intent persistence failed")
		return
	}
	completed = true
	transport.WriteJSON(w, 201, waltPublic(order, &server.Cfg))
}

func (server *Server) handleWaltOrder(w http.ResponseWriter, r *http.Request) {
	owner := server.waltOwner(w, r)
	if owner == "" {
		return
	}
	db := server.Store.Database
	if waltEnsure(db, r.Context()) != nil {
		transport.WriteError(w, 503, "Walt store unavailable")
		return
	}
	order, err := waltScan(db.QueryRowContext(r.Context(), "SELECT "+waltColumns+" FROM walt_intents WHERE id=? AND account_id=? AND node_id=?", r.PathValue("id"), owner, server.Node.ID))
	if errors.Is(err, sql.ErrNoRows) {
		transport.WriteError(w, 404, "Walt order not found")
		return
	}
	if err != nil {
		transport.WriteError(w, 503, "Walt order unavailable")
		return
	}
	if order.State != "credited" && order.Store == server.Cfg.WaltPay.Store && server.Cfg.WaltPay.Key != "" && order.Redeemed > 0 {
		// Existing orders must recover even when new checkout is disabled.
		if waltReconcile(db, r.Context(), &server.Cfg, server.Node.ID) != nil {
			transport.WriteError(w, 503, "Walt reconciliation pending")
			return
		}
		order, err = waltScan(db.QueryRowContext(r.Context(), "SELECT "+waltColumns+" FROM walt_intents WHERE id=?", order.ID))
		if err != nil {
			transport.WriteError(w, 503, "Walt order unavailable")
			return
		}
	}
	transport.WriteJSON(w, 200, waltPublic(order, &server.Cfg))
}

// Each call advances one bounded page. The durable cursor cycles to revisit
// unpaid orders, so late payment and missed webhooks remain recoverable.
func waltReconcile(db *sql.DB, ctx context.Context, cfg *settings.Config, node string) error {
	if err := waltEnsure(db, ctx); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO walt_cursors(store_id) VALUES(?) ON CONFLICT DO NOTHING", cfg.WaltPay.Store); err != nil {
		return err
	}
	var offset int64
	if err := db.QueryRowContext(ctx, "SELECT offset FROM walt_cursors WHERE store_id=?", cfg.WaltPay.Store).Scan(&offset); err != nil {
		return err
	}
	var response struct {
		Status string `json:"status"`
		Data   struct {
			Items []waltReconciled `json:"items"`
		} `json:"data"`
	}
	path := "/wpay/store-api/v1/reconciliation/order-list?offset=" + strconv.FormatInt(offset, 10) + "&count=100"
	if err := waltCall(ctx, cfg.WaltPay.Key, "GET", path, nil, &response); err != nil {
		return err
	}
	if response.Status != "SUCCESS" || response.Data.Items == nil || len(response.Data.Items) > 100 {
		return errors.New("invalid reconciliation page")
	}
	for _, item := range response.Data.Items {
		if err := waltSettle(db, ctx, cfg.WaltPay.Store, node, item, cfg.WaoziIssuerPrivateKey); err != nil {
			return err
		}
	}
	next := offset + int64(len(response.Data.Items))
	if len(response.Data.Items) < 100 {
		next = 0
	}
	_, err := db.ExecContext(ctx, "UPDATE walt_cursors SET offset=? WHERE store_id=? AND offset=?", next, cfg.WaltPay.Store, offset)
	return err
}

func (server *Server) handleWaltWebhook(w http.ResponseWriter, r *http.Request) {
	cfg := &server.Cfg
	if cfg.WaltPay.Key == "" || cfg.WaltPay.Store == "" {
		transport.WriteError(w, 503, "Walt merchant unavailable")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 262145))
	timestamp := r.Header.Get("WalletPay-Timestamp")
	_, timestampErr := strconv.ParseInt(timestamp, 10, 64)
	signature := r.Header.Get("WalletPay-Signature")
	if err != nil || len(raw) > 262144 || timestampErr != nil || len(timestamp) > 20 || len(r.Header.Values("WalletPay-Timestamp")) != 1 || len(r.Header.Values("WalletPay-Signature")) != 1 || r.URL.RawQuery != "" || !hmac.Equal([]byte(signature), []byte(waltSignature(cfg.WaltPay.Key, r.Method, r.URL.EscapedPath(), timestamp, raw))) {
		transport.WriteError(w, 401, "invalid Walt signature")
		return
	}
	var events []json.RawMessage
	if json.Unmarshal(raw, &events) != nil || len(events) == 0 || len(events) > 100 {
		transport.WriteError(w, 400, "invalid Walt events")
		return
	}
	db := server.Store.Database
	if waltEnsure(db, r.Context()) != nil {
		transport.WriteError(w, 503, "Walt event store unavailable")
		return
	}
	tx, err := db.BeginTx(r.Context(), nil)
	if err != nil {
		transport.WriteError(w, 503, "Walt event store unavailable")
		return
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	for _, rawEvent := range events {
		var event waltEvent
		if json.Unmarshal(rawEvent, &event) != nil || event.ID <= 0 || event.Payload.ID <= 0 || event.Payload.ExternalID == "" || (event.Type != "ORDER_PAID" && event.Type != "ORDER_FAILED") {
			transport.WriteError(w, 400, "invalid Walt event")
			return
		}
		var compact bytes.Buffer
		if json.Compact(&compact, rawEvent) != nil {
			transport.WriteError(w, 400, "invalid Walt event")
			return
		}
		digest := waltHash(compact.String())
		_, err = tx.ExecContext(r.Context(), "INSERT INTO walt_events(store_id,event_id,body_hash) VALUES(?,?,?) ON CONFLICT DO NOTHING", cfg.WaltPay.Store, event.ID, digest)
		var saved string
		if err == nil {
			err = tx.QueryRowContext(r.Context(), "SELECT body_hash FROM walt_events WHERE store_id=? AND event_id=?", cfg.WaltPay.Store, event.ID).Scan(&saved)
		}
		if err != nil || saved != digest {
			transport.WriteError(w, 409, "Walt event collision")
			return
		}
	}
	if tx.Commit() != nil {
		transport.WriteError(w, 503, "Walt event persistence failed")
		return
	}
	// A retryable provider/issuer failure returns non-200 while durable events and
	// immutable local orders survive. Replaying a signed batch cannot mint twice.
	if waltReconcile(db, r.Context(), cfg, server.Node.ID) != nil {
		transport.WriteError(w, 503, "Walt reconciliation pending")
		return
	}
	transport.WriteJSON(w, 200, true)
}
