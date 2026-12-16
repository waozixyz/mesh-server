package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mesh/internal/authn"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mesh/internal/protocol"
	"mesh/internal/settings"
)

type waltTransport func(*http.Request) (*http.Response, error)

func (transport waltTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return transport(r)
}

func newWaltFixture(t *testing.T) *authorizationFixture {
	t.Helper()
	fixture := authorizationSetup(t)
	cfg := &fixture.server.Cfg
	cfg.WaltPay = settings.WaltPay{Store: "synthetic-store", Key: "synthetic-merchant-key", Eligible: true, BotReady: true, Apps: map[string]bool{"inbe": true}, Prices: map[string]int64{"dew_10": 37000}}
	cfg.LumiBotToken = "123456:synthetic-only"
	cfg.LumiWebhookSecret = "synthetic-webhook-secret"
	cfg.WaoziIssuerPrivateKey = tokenLedgerSigner()
	cfg.TokenProducts = map[string]protocol.TokenProduct{"dew_10": {ProductID: "dew_10", TokenUnits: 10000000}}
	if !lumiTelegramEnsureSchema(fixture.store.Database, t.Context()) {
		t.Fatal("Lumi schema")
	}
	if _, err := fixture.store.Database.Exec("INSERT INTO server_lumi_telegram(account_id,telegram_id,linked_at) VALUES(?,1234,1)", fixture.owner.UserID); err != nil {
		t.Fatal(err)
	}
	fixture.handler = fixture.server.Routes()
	return fixture
}

func waltInput() map[string]string {
	return map[string]string{"app_id": "inbe", "product_id": "dew_10", "request_id": "attempt-123456", "expected_amount_atoms": "37000", "expected_token_units": "10000000"}
}

func waltReserve(t *testing.T, f *authorizationFixture) waltReply {
	t.Helper()
	response := f.ownerCall(t, waltRoot+"/intents", waltInput())
	var reply waltReply
	if response.Code != 201 || json.Unmarshal(response.Body.Bytes(), &reply) != nil {
		t.Fatalf("reserve: %d %s", response.Code, response.Body.String())
	}
	return reply
}

func waltProviderFixture(t *testing.T, handler func(*http.Request) string) {
	t.Helper()
	old := waltHTTPClient
	waltHTTPClient = &http.Client{Transport: waltTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "pay.walt.io" || r.Header.Get("Wpay-Store-Api-Key") != "synthetic-merchant-key" {
			t.Error("provider endpoint/auth mismatch")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(handler(r))), Header: make(http.Header)}, nil
	})}
	t.Cleanup(func() { waltHTTPClient = old })
}

func TestWaltExactMoneyAndSignature(t *testing.T) {
	// Published Go example from the official v1.2.0 schema, including slash.
	vector := `[{"eventDateTime":"2023-07-28T10:20:17.681338Z","eventId":10030477545046017,"type":"ORDER_PAID","payload":{"id":10030467668508673,"number":"XYTNJP2O","customData":"in exercitation culpa","externalId":"JDF23NN","orderAmount":{"amount":"0.100000340","currencyCode":"TON"},"selectedPaymentOption":{"amount":{"amount":"0.132653","currencyCode":"USDT"},"amountFee":{"amount":"0.001327","currencyCode":"USDT"},"amountNet":{"amount":"0.131326","currencyCode":"USDT"},"exchangeRate":"1.3265247467314987"},"orderCompletedDateTime":"2023-07-28T10:20:17.628946Z"}}]`
	if got := waltSignature("your_secret_api_key_sYIpNypce5sls6Ik", "POST", "/webhook/", "168824905680291", []byte(vector)); got != "MGfJzeEprADZbihhRcGcCY5pYTI/IEJ91ejyA+XOWAs=" {
		t.Fatal("official signature vector", got)
	}
	for _, raw := range []string{"1e-8", "0.000000001", "-1", "+1", "0", "1.", "NaN", "21000001", "9223372036854775807", " 1"} {
		if _, err := waltAtoms(waltMoney{raw, "BTC"}); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, value := range []int64{1, 100, 37000, 2100000000000000} {
		got, err := waltAtoms(waltMoney{waltBTC(value), "BTC"})
		if err != nil || got != value {
			t.Fatal(value, got, err)
		}
	}
	if _, err := waltAtoms(waltMoney{"1", "USDT"}); err == nil {
		t.Fatal("currency")
	}
	if waltSignature("key", "POST", "/hook", "168824905680291", []byte("[]")) == waltSignature("key", "POST", "/hook/", "168824905680291", []byte("[]")) {
		t.Fatal("slash ignored")
	}
	for _, link := range []string{"http://t.me/walt/start?startapp=wpay_order-x", "https://t.me.evil/walt/start?startapp=wpay_order-x", "https://user@t.me/walt/start?startapp=wpay_order-x", "https://t.me/walt?start=x"} {
		if waltPayLinkValid(link) {
			t.Fatal(link)
		}
	}
}

func TestWaltIntentAuthorizationQuoteAndRecovery(t *testing.T) {
	f := newWaltFixture(t)
	request := waltInput()
	request["expected_amount_atoms"] = "37001"
	if response := f.ownerCall(t, waltRoot+"/intents", request); response.Code != 409 {
		t.Fatal(response.Code, response.Body.String())
	}
	if response := starsRequest(f.handler, "POST", waltRoot+"/intents", f.owner.Token, "", waltInput()); response.Code != 401 {
		t.Fatal(response.Code)
	}
	first := waltReserve(t, f)
	if first.Account != f.owner.UserID || first.App != "inbe" || first.Status != "awaiting_payer" || len(first.ID) != 64 || !strings.HasPrefix(first.BotURL, "https://t.me/inlumi_bot?start=dew_") || len(strings.TrimPrefix(first.BotURL, "https://t.me/inlumi_bot?start=")) > 64 {
		t.Fatal(first)
	}
	f.server.Cfg.WaltPay.Prices["dew_10"] = 40000
	second := waltReserve(t, f)
	if first.ID != second.ID || first.Amount != second.Amount || first.BotURL != second.BotURL {
		t.Fatal("retry changed immutable order")
	}
	var hash string
	if err := f.store.Database.QueryRow("SELECT token_hash FROM walt_intents WHERE id=?", first.ID).Scan(&hash); err != nil || strings.Contains(first.BotURL, hash) {
		t.Fatal("raw token stored")
	}
	response := starsRequest(f.handler, "GET", waltRoot+"/orders/"+first.ID, "", "", nil)
	if response.Code != 401 {
		t.Fatal(response.Code)
	}
	other := authn.TokenIssueAuthToken(f.server.Cfg.TokenSecret, strings.Repeat("e", 64), time.Now().Add(time.Hour).Unix())
	if _, err := f.store.Database.Exec("INSERT INTO server_users(user_id_hash,public_key) VALUES(?,?)", strings.Repeat("e", 64), []byte{1}); err != nil {
		t.Fatal(err)
	}
	recordTestBearer(t, f.server, other.Value)
	if response := starsRequest(f.handler, "GET", waltRoot+"/orders/"+first.ID, other.Value, "", nil); response.Code != 404 {
		t.Fatal("wrong owner", response.Code)
	}
	f.server.Cfg.WaltPay.Key = ""
	response = starsRequest(f.handler, "GET", waltRoot+"/capabilities?app_id=inbe", f.owner.Token, "", nil)
	if !strings.Contains(response.Body.String(), `"available":false`) || !strings.Contains(response.Body.String(), "merchant_not_configured") {
		t.Fatal(response.Body.String())
	}
}

func TestWaltBotBindingNoIngestionAndCreateRetry(t *testing.T) {
	f := newWaltFixture(t)
	reply := waltReserve(t, f)
	var requests [][]byte
	waltProviderFixture(t, func(r *http.Request) string {
		raw, _ := io.ReadAll(r.Body)
		requests = append(requests, raw)
		var input waltCreateRequest
		if json.Unmarshal(raw, &input) != nil || input.Buyer != 1234 || input.ExternalID != reply.ID || input.Amount.Amount != "0.00037000" || input.Timeout != 900 {
			t.Error("create terms")
		}
		if len(requests) == 1 {
			return `{"status":"INTERNAL_ERROR"}`
		}
		return `{"status":"ALREADY","data":{"id":"10030467668508673","status":"ACTIVE","amount":{"amount":"0.00037000","currencyCode":"BTC"},"directPayLink":"https://t.me/walt/start?startapp=wpay_order-orderId__10030467668508673"}}`
	})
	command := "/start " + strings.TrimPrefix(reply.BotURL, "https://t.me/inlumi_bot?start=")
	update := TelegramUpdate{UpdateId: 222, Message: TelegramMessage{From: TelegramUser{ID: 999}, Chat: TelegramChat{ID: 999, Type: "private"}, Text: command}}
	call := func() *httptest.ResponseRecorder {
		return starsRequest(f.handler, "POST", starsWebhook, "", f.server.Cfg.LumiWebhookSecret, update)
	}
	if response := call(); response.Code != 200 || len(requests) != 0 {
		t.Fatal("wrong payer")
	}
	update.Message.From.ID = 1234
	update.Message.Chat.ID = 1234
	update.Message.Chat.Type = "group"
	if response := call(); response.Code != 200 || len(requests) != 0 {
		t.Fatal("group")
	}
	update.Message.Chat.Type = "private"
	if response := call(); response.Code != 503 {
		t.Fatal(response.Code, response.Body.String())
	}
	// The first create may have reached the provider. Its retry must remain
	// creating and recover the identical order after the handoff deadline.
	if _, err := f.store.Database.Exec("UPDATE walt_intents SET expires=1 WHERE id=?", reply.ID); err != nil {
		t.Fatal(err)
	}
	order, err := waltScan(f.store.Database.QueryRow("SELECT "+waltColumns+" FROM walt_intents WHERE id=?", reply.ID))
	if err != nil || waltPublic(order, &f.server.Cfg).Status != "creating" {
		t.Fatal("ambiguous creation expired locally", err)
	}
	if response := call(); response.Code != 200 || !strings.Contains(response.Body.String(), "Walt Pay") {
		t.Fatal(response.Code, response.Body.String())
	}
	if len(requests) != 2 || !bytes.Equal(requests[0], requests[1]) {
		t.Fatal("ambiguous retry changed parameters")
	}
	if response := call(); response.Code != 200 || len(requests) != 2 || strings.Contains(response.Body.String(), "sendMessage") {
		t.Fatal("duplicate update")
	}
	var count int
	if err := f.store.Database.QueryRow("SELECT COUNT(*) FROM server_lumi_updates WHERE text LIKE '%dew_%'").Scan(&count); err != nil || count != 0 {
		t.Fatal("payment token ingested", err)
	}
}

func TestWaltLateRedemptionFollowsProviderLifetime(t *testing.T) {
	for _, terminal := range []string{"PAID", "EXPIRED"} {
		t.Run(terminal, func(t *testing.T) {
			f := newWaltFixture(t)
			reply := waltReserve(t, f)
			// The user opens a fifteen-minute handoff during its last minute.
			if _, err := f.store.Database.Exec("UPDATE walt_intents SET expires=? WHERE id=?", time.Now().Unix()+60, reply.ID); err != nil {
				t.Fatal(err)
			}
			posts := 0
			state := "ACTIVE"
			waltProviderFixture(t, func(r *http.Request) string {
				if r.Method == "POST" {
					posts++
					var input waltCreateRequest
					if json.NewDecoder(r.Body).Decode(&input) != nil || input.Timeout != 900 || input.ExternalID != reply.ID {
						t.Error("late redemption changed persisted timeout")
					}
					return fmt.Sprintf(`{"status":"SUCCESS","data":{"id":"10030467668508673","status":"ACTIVE","amount":{"amount":"0.00037000","currencyCode":"BTC"},"expirationDateTime":%q,"directPayLink":"https://t.me/walt/start?startapp=wpay_order-orderId__10030467668508673"}}`, time.Now().Add(15*time.Minute).UTC().Format(time.RFC3339))
				}
				return fmt.Sprintf(`{"status":"SUCCESS","data":{"items":[{"id":10030467668508673,"externalId":%q,"customerTelegramUserId":1234,"amount":{"amount":"0.00037000","currencyCode":"BTC"},"status":%q}]}}`, reply.ID, state)
			})
			update := TelegramUpdate{UpdateId: 333, Message: TelegramMessage{From: TelegramUser{ID: 1234}, Chat: TelegramChat{ID: 1234, Type: "private"}, Text: "/start " + strings.TrimPrefix(reply.BotURL, "https://t.me/inlumi_bot?start=")}}
			bot := func() *httptest.ResponseRecorder {
				return starsRequest(f.handler, "POST", starsWebhook, "", f.server.Cfg.LumiWebhookSecret, update)
			}
			if response := bot(); response.Code != 200 || !strings.Contains(response.Body.String(), "Walt Pay") {
				t.Fatal("late first redemption", response.Code, response.Body.String())
			}
			// Simulate the handoff deadline passing while the actual provider order
			// still has fourteen minutes to pay. New updates recover its cached link.
			if _, err := f.store.Database.Exec("UPDATE walt_intents SET expires=1 WHERE id=?", reply.ID); err != nil {
				t.Fatal(err)
			}
			update.UpdateId++
			if response := bot(); response.Code != 200 || !strings.Contains(response.Body.String(), "Walt Pay") || posts != 1 {
				t.Fatal("existing order could not recover after handoff deadline", response.Code)
			}
			poll := func() waltReply {
				t.Helper()
				response := starsRequest(f.handler, "GET", waltRoot+"/orders/"+reply.ID, f.owner.Token, "", nil)
				var order waltReply
				if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &order) != nil {
					t.Fatal(response.Code, response.Body.String())
				}
				return order
			}
			active := poll()
			if active.Status != "active" || active.Expires != 1 || active.BotURL != "" || active.Receipt != "" {
				t.Fatal("handoff deadline overrode provider ACTIVE", active)
			}
			state = terminal
			result := poll()
			var credits int
			if err := f.store.Database.QueryRow("SELECT COUNT(*) FROM token_ledger WHERE source_type='walt_order'").Scan(&credits); err != nil {
				t.Fatal(err)
			}
			if terminal == "PAID" && (result.Status != "credited" || result.Receipt == "" || credits != 1) {
				t.Fatal("late payment lost", result, credits)
			}
			if terminal == "EXPIRED" && (result.Status != "expired" || result.Receipt != "" || credits != 0) {
				t.Fatal("provider expiry ignored", result, credits)
			}
		})
	}
}

func TestWaltSettlementMismatchRollbackExpiryAndRace(t *testing.T) {
	f := newWaltFixture(t)
	reply := waltReserve(t, f)
	db := f.store.Database
	if _, err := db.Exec("UPDATE walt_intents SET redeemed=1,expires=1 WHERE id=?", reply.ID); err != nil {
		t.Fatal(err)
	}
	item := waltReconciled{ID: 10030467668508673, ExternalID: reply.ID, Buyer: 1234, Amount: waltMoney{"0.00037000", "BTC"}, Status: "PAID"}
	for _, change := range []func(*waltReconciled){func(i *waltReconciled) { i.Buyer++ }, func(i *waltReconciled) { i.Amount.Amount = "0.00037001" }, func(i *waltReconciled) { i.Amount.Currency = "TON" }, func(i *waltReconciled) { i.Status = "REFUNDED" }} {
		bad := item
		change(&bad)
		if err := waltSettle(db, t.Context(), f.server.Cfg.WaltPay.Store, f.server.Node.ID, bad, f.server.Cfg.WaoziIssuerPrivateKey); err == nil {
			t.Fatal("mismatch accepted")
		}
	}
	if err := waltSettle(db, t.Context(), f.server.Cfg.WaltPay.Store, f.server.Node.ID, item, nil); err == nil {
		t.Fatal("unavailable issuer")
	}
	if _, err := db.Exec("CREATE TRIGGER walt_test_fail BEFORE UPDATE OF receipt_id ON walt_intents WHEN NEW.receipt_id<>'' BEGIN SELECT RAISE(ABORT,'synthetic disk failure'); END"); err != nil {
		t.Fatal(err)
	}
	if err := waltSettle(db, t.Context(), f.server.Cfg.WaltPay.Store, f.server.Node.ID, item, f.server.Cfg.WaoziIssuerPrivateKey); err == nil {
		t.Fatal("persistence failure accepted")
	}
	var rolledBack int
	if err := db.QueryRow("SELECT COUNT(*) FROM token_ledger WHERE source_type='walt_order'").Scan(&rolledBack); err != nil || rolledBack != 0 {
		t.Fatal("credit survived failed order persistence", err)
	}
	if _, err := db.Exec("DROP TRIGGER walt_test_fail"); err != nil {
		t.Fatal(err)
	}
	var receipt string
	if err := db.QueryRow("SELECT receipt_id FROM walt_intents WHERE id=?", reply.ID).Scan(&receipt); err != nil || receipt != "" {
		t.Fatal("partial settlement")
	}
	var workers sync.WaitGroup
	for range 6 {
		workers.Go(func() {
			if err := waltSettle(db, t.Context(), f.server.Cfg.WaltPay.Store, f.server.Node.ID, item, f.server.Cfg.WaoziIssuerPrivateKey); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM token_ledger WHERE source_type='walt_order'").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	item.Status = "EXPIRED"
	if err := waltSettle(db, t.Context(), f.server.Cfg.WaltPay.Store, f.server.Node.ID, item, f.server.Cfg.WaoziIssuerPrivateKey); err != nil {
		t.Fatal(err)
	}
	var state string
	if err := db.QueryRow("SELECT state,receipt_id FROM walt_intents WHERE id=?", reply.ID).Scan(&state, &receipt); err != nil || state != "credited" || receipt == "" {
		t.Fatal("receipt lost", err)
	}
}

func TestWaltWebhookRawSignatureAndReconciliation(t *testing.T) {
	f := newWaltFixture(t)
	reply := waltReserve(t, f)
	if _, err := f.store.Database.Exec("UPDATE walt_intents SET redeemed=1 WHERE id=?", reply.ID); err != nil {
		t.Fatal(err)
	}
	paid := false
	waltProviderFixture(t, func(r *http.Request) string {
		if r.Method != "GET" || r.URL.Path != "/wpay/store-api/v1/reconciliation/order-list" || r.URL.Query().Get("count") != "100" {
			t.Error("reconciliation contract")
		}
		status := "ACTIVE"
		if paid {
			status = "PAID"
		}
		return fmt.Sprintf(`{"status":"SUCCESS","data":{"items":[{"id":10030467668508673,"externalId":%q,"customerTelegramUserId":1234,"amount":{"amount":"0.00037000","currencyCode":"BTC"},"status":%q}]}}`, reply.ID, status)
	})
	body := fmt.Sprintf(`[{"eventId":10030477545046017,"type":"ORDER_PAID","payload":{"id":10030467668508673,"externalId":%q,"orderAmount":{"amount":"0.00037000","currencyCode":"BTC"}}}]`, reply.ID)
	call := func(raw, path, signature string) *httptest.ResponseRecorder {
		request := httptest.NewRequest("POST", path, strings.NewReader(raw))
		request.Header.Set("WalletPay-Timestamp", "168824905680291")
		request.Header.Set("WalletPay-Signature", signature)
		response := httptest.NewRecorder()
		f.handler.ServeHTTP(response, request)
		return response
	}
	sign := waltSignature(f.server.Cfg.WaltPay.Key, "POST", waltRoot+"/webhook", "168824905680291", []byte(body))
	for _, raw := range []string{body + " ", "[]"} {
		if response := call(raw, waltRoot+"/webhook", sign); response.Code != 401 {
			t.Fatal("tampering", response.Code)
		}
	}
	if response := call(body, waltRoot+"/webhook", sign); response.Code != 200 {
		t.Fatal(response.Code, response.Body.String())
	}
	var count int
	if err := f.store.Database.QueryRow("SELECT count(*) FROM token_ledger WHERE source_type='walt_order'").Scan(&count); err != nil || count != 0 {
		t.Fatal("webhook alone credited")
	}
	paid = true
	for range 3 {
		if response := call(body, waltRoot+"/webhook", sign); response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	if err := f.store.Database.QueryRow("SELECT count(*) FROM token_ledger WHERE source_type='walt_order'").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	changed := strings.Replace(body, "ORDER_PAID", "ORDER_FAILED", 1)
	changedSignature := waltSignature(f.server.Cfg.WaltPay.Key, "POST", waltRoot+"/webhook", "168824905680291", []byte(changed))
	if response := call(changed, waltRoot+"/webhook", changedSignature); response.Code != 409 {
		t.Fatal("conflicting event replay", response.Code)
	}
	response := starsRequest(f.handler, "GET", waltRoot+"/orders/"+reply.ID, f.owner.Token, "", nil)
	var receipt waltReply
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &receipt) != nil || receipt.Status != "credited" || receipt.Receipt == "" {
		t.Fatal(response.Code, response.Body.String())
	}
	// Closing/expiry never erase a verified receipt.
	if _, err := f.store.Database.Exec("UPDATE walt_intents SET expires=? WHERE id=?", time.Now().Unix()-1, reply.ID); err != nil {
		t.Fatal(err)
	}
}

func TestWaltBoundedReconciliationCursorAndDisabledBridge(t *testing.T) {
	f := newWaltFixture(t)
	reply := waltReserve(t, f)
	calls := 0
	waltProviderFixture(t, func(r *http.Request) string {
		calls++
		if calls == 1 {
			if r.URL.Query().Get("offset") != "0" {
				t.Error("initial cursor")
			}
			// Unrelated historical store orders may use other currencies and must not
			// prevent the BTC page cursor from making progress.
			items := make([]waltReconciled, 100)
			for index := range items {
				items[index] = waltReconciled{ID: int64(index + 1), ExternalID: fmt.Sprintf("unrelated-%d", index), Amount: waltMoney{"1", "USDT"}, Status: "PAID"}
			}
			raw, _ := json.Marshal(map[string]any{"status": "SUCCESS", "data": map[string]any{"items": items}})
			return string(raw)
		}
		if r.URL.Query().Get("offset") != "100" {
			t.Error("durable cursor not advanced")
		}
		return `{"status":"SUCCESS","data":{"items":[]}}`
	})
	for range 2 {
		if err := waltReconcile(f.store.Database, t.Context(), &f.server.Cfg, f.server.Node.ID); err != nil {
			t.Fatal(err)
		}
	}
	var offset int64
	if err := f.store.Database.QueryRow("SELECT offset FROM walt_cursors").Scan(&offset); err != nil || offset != 0 {
		t.Fatal("cursor did not cycle", err)
	}
	f.server.Cfg.WaltPay.Eligible = false
	update := TelegramUpdate{UpdateId: 999, Message: TelegramMessage{From: TelegramUser{ID: 1234}, Chat: TelegramChat{ID: 1234, Type: "private"}, Text: "/start " + strings.TrimPrefix(reply.BotURL, "https://t.me/inlumi_bot?start=")}}
	response := starsRequest(f.handler, "POST", starsWebhook, "", f.server.Cfg.LumiWebhookSecret, update)
	if response.Code != 200 || strings.Contains(response.Body.String(), "sendMessage") || calls != 2 {
		t.Fatal("disabled bridge initiated payment")
	}
	f.server.Cfg.WaltPay.Eligible = true
	if _, err := f.store.Database.Exec("UPDATE walt_intents SET expires=1 WHERE id=?", reply.ID); err != nil {
		t.Fatal(err)
	}
	response = starsRequest(f.handler, "POST", starsWebhook, "", f.server.Cfg.LumiWebhookSecret, update)
	if response.Code != 200 || calls != 2 {
		t.Fatal("expired first redemption initiated order")
	}
}
