package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"mesh/internal/settings"
)

// paypalFake answers like PayPal: an order is created, approved by the buyer,
// captured once per request ID, and later refunded.
type paypalFake struct {
	mutex    sync.Mutex
	orders   map[string]*paypalRemoteOrder
	created  map[string]any
	captures map[string]int
	capture  string
	verified string
	event    []byte
	offline  bool
}

func paypalFakeReply(status int, value any) *http.Response {
	raw, _ := json.Marshal(value)
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(raw))), Header: make(http.Header)}
}

func (fake *paypalFake) RoundTrip(request *http.Request) (*http.Response, error) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	if request.URL.Scheme != "https" || request.URL.Host != "api-m.paypal.com" {
		return nil, fmt.Errorf("unexpected host %s", request.URL)
	}
	if fake.offline {
		return nil, io.ErrUnexpectedEOF
	}
	raw, _ := io.ReadAll(request.Body)
	if request.URL.Path == "/v1/oauth2/token" {
		user, secret, _ := request.BasicAuth()
		if user != "client" || secret != "secret" || string(raw) != "grant_type=client_credentials" {
			return paypalFakeReply(401, nil), nil
		}
		return paypalFakeReply(200, map[string]any{"access_token": "access", "expires_in": 3600}), nil
	}
	if request.Header.Get("Authorization") != "Bearer access" {
		return paypalFakeReply(401, nil), nil
	}
	if request.URL.Path == "/v1/notifications/verify-webhook-signature" {
		fake.event = raw
		return paypalFakeReply(200, map[string]any{"verification_status": fake.verified}), nil
	}
	if request.URL.Path == "/v2/checkout/orders" {
		var body struct {
			Units []paypalUnit `json:"purchase_units"`
		}
		_ = json.Unmarshal(raw, &body)
		_ = json.Unmarshal(raw, &fake.created)
		id := fmt.Sprintf("ORDER%d", len(fake.orders)+1)
		fake.orders[id] = &paypalRemoteOrder{ID: id, Status: "PAYER_ACTION_REQUIRED", Units: body.Units}
		links := []paypalLink{{Href: "https://www.paypal.com/checkoutnow?token=" + id, Rel: "payer-action"}}
		return paypalFakeReply(200, paypalRemoteOrder{ID: id, Status: "PAYER_ACTION_REQUIRED", Links: links}), nil
	}
	id, capture := strings.CutSuffix(strings.TrimPrefix(request.URL.Path, "/v2/checkout/orders/"), "/capture")
	order := fake.orders[id]
	if order == nil {
		return paypalFakeReply(404, nil), nil
	}
	if !capture {
		return paypalFakeReply(200, order), nil
	}
	if order.Status != "APPROVED" || request.Header.Get("Paypal-Request-Id") == "" {
		return paypalFakeReply(422, nil), nil
	}
	fake.captures[id]++
	order.Status = "COMPLETED"
	order.Units[0].Payments.Captures = []paypalPayment{{ID: "CAPTURE" + id, Status: fake.capture, Amount: order.Units[0].Amount}}
	return paypalFakeReply(201, order), nil
}

func (fake *paypalFake) change(id string, change func(*paypalRemoteOrder)) {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	change(fake.orders[id])
}

func paypalApprove(order *paypalRemoteOrder) {
	order.Status = "APPROVED"
}

func newPayPalFixture(t *testing.T) (*authorizationFixture, *paypalFake) {
	t.Helper()
	fixture := authorizationSetup(t)
	cfg := &fixture.server.Cfg
	cfg.PayPal = settings.PayPal{ClientID: "client", Secret: "secret", WebhookID: "hook"}
	cfg.TokenDirectPurchasesEnabled = true
	cfg.WaoziIssuerPrivateKey = tokenLedgerSigner()
	cfg.MoneroRateAtomicAmount = 1000000000000
	cfg.MoneroRateTokenUnits = 10000000000
	oldRate := exchangeRateCurrent(time.Now().Unix())
	exchangeRateRememberMarket(UsdRate{Cents: 35460, UpdatedAt: time.Now().Unix(), Sources: []string{"one", "two"}}, xmrMarket)
	fake := &paypalFake{orders: map[string]*paypalRemoteOrder{}, captures: map[string]int{}, capture: "COMPLETED", verified: "SUCCESS"}
	oldClient := paypalHTTPClient
	paypalHTTPClient = &http.Client{Transport: fake}
	t.Cleanup(func() {
		paypalHTTPClient = oldClient
		exchangeRateRememberMarket(oldRate, xmrMarket)
	})
	fixture.handler = fixture.server.Routes()
	return fixture, fake
}

func paypalStatus(t *testing.T, fixture *authorizationFixture) paypalReply {
	t.Helper()
	// Skip the pause between two looks at the same payment.
	_, _ = fixture.store.Database.Exec("UPDATE paypal_orders SET checked_at=0,next_check=0")
	response := starsRequest(fixture.handler, "GET", paypalRoot, fixture.owner.Token, "", nil)
	var reply paypalReply
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &reply) != nil {
		t.Fatalf("status: %d %s", response.Code, response.Body.String())
	}
	return reply
}

func paypalBuy(t *testing.T, fixture *authorizationFixture, dew int64, cents int64) *httptest.ResponseRecorder {
	t.Helper()
	input := map[string]any{"dew": dew, "usd_cents": cents, "language": "es"}
	return starsRequest(fixture.handler, "POST", paypalRoot, fixture.owner.Token, "", input)
}

func paypalWallet(t *testing.T, fixture *authorizationFixture, want int64, receipts int) {
	t.Helper()
	var balance int64
	var count int
	err := fixture.store.Database.QueryRow("SELECT COALESCE(SUM(amount_delta),0),COUNT(*) FROM token_ledger WHERE account_id=? AND source_type='paypal'", fixture.owner.UserID).Scan(&balance, &count)
	if err != nil || balance != want || count != receipts {
		t.Fatalf("wallet has %d in %d receipts, want %d in %d (%v)", balance, count, want, receipts, err)
	}
}

func paypalHook(t *testing.T, fixture *authorizationFixture, body string) int {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, paypalRoot+"/webhook", strings.NewReader(body))
	response := httptest.NewRecorder()
	fixture.handler.ServeHTTP(response, request)
	return response.Code
}

func TestPayPalPriceAndMoney(t *testing.T) {
	fixture, _ := newPayPalFixture(t)
	now := time.Now().Unix()
	// 100 Dew are 0.01 XMR: 354.6 cents, rounded up.
	for dew, want := range map[int64]int64{100: 355, 500: 1773, 1000: 3546, 5000: 17730} {
		if got := paypalPrice(&fixture.server.Cfg, dew, now); got != want {
			t.Fatalf("%d Dew cost %d cents, want %d", dew, got, want)
		}
	}
	for shown, want := range map[int64]bool{355: true, 354: true, 362: true, 363: true, 364: false, 347: true, 346: false, 0: false} {
		if paypalPriceAccepted(shown, 355) != want {
			t.Fatalf("shown price %d", shown)
		}
	}
	for _, value := range []string{"", "1.234", "-1.00", "1e2", ".50", "1,00"} {
		if _, err := paypalCents(paypalMoney{"USD", value}); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
	if _, err := paypalCents(paypalMoney{"EUR", "1.00"}); err == nil {
		t.Fatal("accepted euros")
	}
	for value, want := range map[string]int64{"3.55": 355, "3": 300, "3.5": 350, "177.30": 17730} {
		if got, err := paypalCents(paypalMoney{"USD", value}); err != nil || got != want {
			t.Fatalf("%s is %d cents: %v", value, got, err)
		}
	}
	order := paypalOrder{Units: 100000000, Cents: 355}
	for refunded, want := range map[int64]int64{0: 0, 1: 281691, 355: 100000000, 400: 100000000} {
		if got := paypalReturnedUnits(order, refunded); got != want {
			t.Fatalf("refund of %d returns %d", refunded, got)
		}
	}
}

func TestPayPalPurchaseCreditsOnce(t *testing.T) {
	fixture, fake := newPayPalFixture(t)
	if reply := paypalStatus(t, fixture); !reply.Available || reply.MinimumDew != 100 || len(reply.Orders) != 0 {
		t.Fatalf("offer %#v", reply)
	}
	response := paypalBuy(t, fixture, 100, 355)
	var created paypalCreatedReply
	if response.Code != 201 || json.Unmarshal(response.Body.Bytes(), &created) != nil || created.PayLink != "https://www.paypal.com/checkoutnow?token=ORDER1" || created.Cents != 355 {
		t.Fatalf("created %d %s", response.Code, response.Body.String())
	}
	sent, _ := json.Marshal(fake.created)
	for _, part := range []string{`"intent":"CAPTURE"`, `"value":"3.55"`, `"custom_id":"` + created.ID + `"`, `"locale":"es-ES"`, `"shipping_preference":"NO_SHIPPING"`, `"user_action":"PAY_NOW"`} {
		if !strings.Contains(string(sent), part) {
			t.Fatalf("order misses %s: %s", part, sent)
		}
	}
	if strings.Contains(string(sent), fixture.owner.UserID) {
		t.Fatal("PayPal learned the account")
	}
	if reply := paypalStatus(t, fixture); len(reply.Orders) != 0 {
		t.Fatal("unpaid order listed")
	}
	paypalWallet(t, fixture, 0, 0)
	fake.change("ORDER1", paypalApprove)
	for range 3 {
		reply := paypalStatus(t, fixture)
		if len(reply.Orders) != 1 || reply.Orders[0].Status != "credited" || reply.Orders[0].Dew != 100 {
			t.Fatalf("after payment %#v", reply)
		}
		if err := paypalReconcile(t.Context(), fixture.store.Database, &fixture.server.Cfg); err != nil {
			t.Fatal(err)
		}
	}
	paypalWallet(t, fixture, 100000000, 1)
	if fake.captures["ORDER1"] != 1 {
		t.Fatalf("captured %d times", fake.captures["ORDER1"])
	}
}

func TestPayPalParallelChecksCreditOnce(t *testing.T) {
	fixture, fake := newPayPalFixture(t)
	if paypalBuy(t, fixture, 500, 1773).Code != 201 {
		t.Fatal("not created")
	}
	fake.change("ORDER1", paypalApprove)
	orders, err := paypalList(t.Context(), fixture.store.Database, "")
	if err != nil || len(orders) != 1 {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			// A busy database may refuse some of them. None may credit twice.
			_ = paypalCheck(t.Context(), fixture.store.Database, &fixture.server.Cfg, orders[0])
		})
	}
	group.Wait()
	paypalStatus(t, fixture)
	paypalWallet(t, fixture, 500000000, 1)
}

func TestPayPalRefusesBadRequests(t *testing.T) {
	fixture, fake := newPayPalFixture(t)
	if starsRequest(fixture.handler, "GET", paypalRoot, "", "", nil).Code != 401 || starsRequest(fixture.handler, "POST", paypalRoot, "", "", map[string]any{"dew": 100, "usd_cents": 355}).Code != 401 {
		t.Fatal("signed-out request accepted")
	}
	for _, purchase := range [][3]int64{{99, 352, 400}, {5001, 17734, 400}, {-100, 355, 400}, {100, 1, 409}, {5000, 355, 409}, {100, 400, 409}} {
		if code := paypalBuy(t, fixture, purchase[0], purchase[1]).Code; int64(code) != purchase[2] {
			t.Fatalf("%v answered %d", purchase, code)
		}
	}
	if len(fake.orders) != 0 {
		t.Fatal("a refused purchase reached PayPal")
	}
	fake.offline = true
	if code := paypalBuy(t, fixture, 100, 355).Code; code != 502 {
		t.Fatalf("offline PayPal answered %d", code)
	}
	fake.offline = false
	for range 2 {
		if code := paypalBuy(t, fixture, 5000, 17730).Code; code != 201 {
			t.Fatalf("purchase answered %d", code)
		}
	}
	fake.change("ORDER1", paypalApprove)
	fake.change("ORDER2", paypalApprove)
	paypalStatus(t, fixture)
	paypalWallet(t, fixture, 10000000000, 2)
	if code := paypalBuy(t, fixture, 100, 355).Code; code != 429 {
		t.Fatalf("daily limit answered %d", code)
	}
	exchangeRateRememberMarket(UsdRate{}, xmrMarket)
	if paypalStatus(t, fixture).Available || paypalBuy(t, fixture, 100, 355).Code != 503 {
		t.Fatal("sold without a price")
	}
	fixture.server.Cfg.PayPal = settings.PayPal{}
	if paypalStatus(t, fixture).Available || paypalHook(t, fixture, `{"event_type":"X"}`) != 503 {
		t.Fatal("available without a merchant")
	}
}

func TestPayPalIgnoresForeignMoney(t *testing.T) {
	fixture, fake := newPayPalFixture(t)
	if paypalBuy(t, fixture, 5000, 17730).Code != 201 {
		t.Fatal("not created")
	}
	changes := []func(*paypalRemoteOrder){
		func(order *paypalRemoteOrder) { order.Units[0].Amount.Value = "1.00" },
		func(order *paypalRemoteOrder) { order.Units[0].Amount = paypalMoney{"JPY", "177.30"} },
		func(order *paypalRemoteOrder) {
			order.Units[0].Amount = paypalMoney{"USD", "177.30"}
			order.Units[0].CustomID = "other"
		},
	}
	for index, change := range changes {
		fake.change("ORDER1", func(order *paypalRemoteOrder) {
			change(order)
			order.Status = "APPROVED"
		})
		paypalStatus(t, fixture)
		if fake.captures["ORDER1"] != 0 {
			t.Fatalf("change %d was captured", index)
		}
	}
	paypalWallet(t, fixture, 0, 0)
}

func TestPayPalPendingDeclinedAndExpired(t *testing.T) {
	fixture, fake := newPayPalFixture(t)
	fake.capture = "PENDING"
	for range 2 {
		if paypalBuy(t, fixture, 100, 355).Code != 201 {
			t.Fatal("not created")
		}
	}
	fake.change("ORDER1", paypalApprove)
	fake.change("ORDER2", paypalApprove)
	for _, order := range paypalStatus(t, fixture).Orders {
		if order.Status != "pending" {
			t.Fatalf("reviewed payment is %s", order.Status)
		}
	}
	paypalWallet(t, fixture, 0, 0)
	fake.change("ORDER1", func(order *paypalRemoteOrder) { order.Units[0].Payments.Captures[0].Status = "COMPLETED" })
	fake.change("ORDER2", func(order *paypalRemoteOrder) { order.Units[0].Payments.Captures[0].Status = "DECLINED" })
	paypalStatus(t, fixture)
	paypalWallet(t, fixture, 100000000, 1)
	var failed int
	if err := fixture.store.Database.QueryRow("SELECT COUNT(*) FROM paypal_orders WHERE state='failed'").Scan(&failed); err != nil || failed != 1 {
		t.Fatal("declined payment not marked", err)
	}
	// Nobody paid the third one, and PayPal forgot it.
	if paypalBuy(t, fixture, 100, 355).Code != 201 {
		t.Fatal("not created")
	}
	fake.mutex.Lock()
	delete(fake.orders, "ORDER3")
	fake.mutex.Unlock()
	if _, err := fixture.store.Database.Exec("UPDATE paypal_orders SET created_at=created_at-5*86400 WHERE provider_id='ORDER3'"); err != nil {
		t.Fatal(err)
	}
	paypalStatus(t, fixture)
	var state string
	if err := fixture.store.Database.QueryRow("SELECT state FROM paypal_orders WHERE provider_id='ORDER3'").Scan(&state); err != nil || state != "expired" {
		t.Fatalf("forgotten order is %s: %v", state, err)
	}
}

func TestPayPalWebhookAndRefunds(t *testing.T) {
	fixture, fake := newPayPalFixture(t)
	for range 2 {
		if paypalBuy(t, fixture, 100, 355).Code != 201 {
			t.Fatal("not created")
		}
	}
	fake.change("ORDER1", paypalApprove)
	fake.change("ORDER2", paypalApprove)
	approved := `{"event_type":"CHECKOUT.ORDER.APPROVED",  "note":"<kept as sent>","resource":{"id":"ORDER1"}}`
	fake.verified = "FAILURE"
	if code := paypalHook(t, fixture, approved); code != 401 {
		t.Fatalf("forged event answered %d", code)
	}
	paypalWallet(t, fixture, 0, 0)
	fake.verified = "SUCCESS"
	if code := paypalHook(t, fixture, approved); code != 200 || !strings.Contains(string(fake.event), `"webhook_event":`+approved+`}`) || !json.Valid(fake.event) {
		t.Fatalf("event answered %d, verified as %s", code, fake.event)
	}
	if paypalHook(t, fixture, `{"event_type":"PAYMENT.CAPTURE.COMPLETED","resource":{"id":"CAPTUREORDER2","supplementary_data":{"related_ids":{"order_id":"ORDER2"}}}}`) != 200 {
		t.Fatal("payment event refused")
	}
	paypalWallet(t, fixture, 200000000, 2)

	fake.event = nil
	if paypalHook(t, fixture, `{"event_type":"PAYMENT.CAPTURE.COMPLETED","resource":{"id":"FOREIGN"}}`) != 200 || fake.event != nil {
		t.Fatal("another sale of the merchant was not ignored")
	}

	// A refund of one dollar, twice reported, then the rest.
	refund := func(value string) string {
		fake.change("ORDER1", func(order *paypalRemoteOrder) {
			payments := &order.Units[0].Payments
			payments.Captures[0].Status = "PARTIALLY_REFUNDED"
			payments.Refunds = append(payments.Refunds, paypalPayment{ID: "R", Status: "COMPLETED", Amount: paypalMoney{"USD", value}})
		})
		return `{"event_type":"PAYMENT.CAPTURE.REFUNDED","resource":{"id":"R","links":[{"rel":"up","href":"https://api-m.paypal.com/v2/payments/captures/CAPTUREORDER1"}]}}`
	}
	event := refund("1.00")
	for range 2 {
		if paypalHook(t, fixture, event) != 200 {
			t.Fatal("refund refused")
		}
	}
	// 100000000 * 100 / 355, rounded up, goes back.
	paypalWallet(t, fixture, 200000000-28169015, 3)
	if paypalHook(t, fixture, refund("2.55")) != 200 {
		t.Fatal("second refund refused")
	}
	paypalWallet(t, fixture, 100000000, 4)

	// PayPal takes the second payment back while its order still looks paid.
	reversed := `{"event_type":"PAYMENT.CAPTURE.REVERSED","resource":{"id":"X","links":[{"rel":"up","href":"https://api-m.paypal.com/v2/payments/captures/CAPTUREORDER2"}]}}`
	for range 2 {
		if paypalHook(t, fixture, reversed) != 200 {
			t.Fatal("reversal refused")
		}
	}
	paypalWallet(t, fixture, 0, 5)
	for _, order := range paypalStatus(t, fixture).Orders {
		if order.Status != "refunded" {
			t.Fatalf("returned payment is %s", order.Status)
		}
	}
}

func TestPayPalRefundAfterSpendingLeavesDebt(t *testing.T) {
	fixture, fake := newPayPalFixture(t)
	if paypalBuy(t, fixture, 100, 355).Code != 201 {
		t.Fatal("not created")
	}
	fake.change("ORDER1", paypalApprove)
	paypalStatus(t, fixture)
	response := fixture.ownerCall(t, "/api/v1/tokens/spend", map[string]any{"app_id": "inbe", "asset_id": "waozi:token", "amount": 90000000, "action": "unlock.item", "idempotency_key": "paypal-spend"})
	if response.Code != 200 && response.Code != 201 {
		t.Fatalf("spend %d %s", response.Code, response.Body.String())
	}
	fake.change("ORDER1", func(order *paypalRemoteOrder) { order.Units[0].Payments.Captures[0].Status = "REFUNDED" })
	paypalStatus(t, fixture)
	// The server finds the refund by itself, without a webhook.
	if err := paypalReconcile(t.Context(), fixture.store.Database, &fixture.server.Cfg); err != nil {
		t.Fatal(err)
	}
	paypalWallet(t, fixture, 0, 2)
	var balance int64
	if err := fixture.store.Database.QueryRow("SELECT SUM(amount_delta) FROM token_ledger WHERE account_id=?", fixture.owner.UserID).Scan(&balance); err != nil || balance != -90000000 {
		t.Fatalf("balance %d %v", balance, err)
	}
}

func TestPayPalCredentials(t *testing.T) {
	t.Setenv("MESH_TOKEN_SECRET_HEX", strings.Repeat("11", 32))
	for raw, want := range map[string]bool{
		"":                               false,
		"{":                              false,
		`{"client_id":"a","secret":"b"}`: false,
		`{"client_id":"a","secret":"b","webhook_id":"c"}`: true,
	} {
		t.Setenv("MESH_PAYPAL_CREDENTIALS", raw)
		merchant := settings.Load().PayPal
		if merchant.Configured() != want || (!want && merchant != settings.PayPal{}) {
			t.Fatalf("%q gave configured=%v", raw, merchant.Configured())
		}
	}
}
