package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"mesh/internal/ledger"
)

func TestPracticePurchases(t *testing.T) {
	server, store, handler, private := unlockFixture(t)
	server.Cfg.UnlockTrialUntil = time.Now().Unix() + 3600
	owner := newTestIdentity(t, handler, 0xb5)
	other := newTestIdentity(t, handler, 0xb6)
	creditDew(t, store, private, owner.UserID, "practice-credit", 230*UnitsPerDew)
	read := func(token string) UnlocksResult {
		t.Helper()
		res := tokenJSONRequest(t, handler, http.MethodGet, "/api/v1/unlocks", token, nil)
		var listed UnlocksResult
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &listed) != nil || listed.StarSpends == nil {
			t.Fatalf("read: %d %s", res.Code, res.Body.String())
		}
		return listed
	}
	initial := read(owner.Token)
	for i, price := range []int64{40, 20, 50, 100} {
		quote := initial.Products[i+2]
		if quote.PriceUnits != price*UnitsPerDew || quote.RegularPriceUnits != quote.PriceUnits || quote.TrialUntil != 0 {
			t.Fatalf("bad quote %+v", quote)
		}
	}
	const emberBuy = `{"product":"practice.ember","expected_units":40000000}`
	const pack = `{"product":"practice.stars.40","expected_units":20000000,"expected_stars":0}`
	postUnlock(t, handler, "", pack, 401)
	postUnlock(t, handler, other.Token, pack, 402)
	for _, stale := range []string{
		`{"product":"practice.ember","expected_units":4000000}`,
		`{"product":"practice.stars.40","expected_units":2000000,"expected_stars":0}`,
		`{"product":"practice.stars.110","expected_units":5000000,"expected_stars":0}`,
		`{"product":"practice.stars.240","expected_units":10000000,"expected_stars":0}`,
	} {
		postUnlock(t, handler, owner.Token, stale, 409)
	}
	postUnlock(t, handler, owner.Token, `{"product":"practice.ember","expected_units":1}`, 409)
	postUnlock(t, handler, owner.Token, `{"product":"practice.stars.40","expected_units":1,"expected_stars":0}`, 409)
	postUnlock(t, handler, owner.Token, `{"product":"practice.stars.40","expected_units":20000000}`, 400)
	postUnlock(t, handler, owner.Token, `{"product":"practice.stars.40","expected_units":20000000,"expected_stars":40}`, 409)
	permanent := postUnlock(t, handler, owner.Token, emberBuy, 200)
	if permanent.Balance != 190*UnitsPerDew || permanent.ReceiptID == "" || postUnlock(t, handler, owner.Token, emberBuy, 200) != permanent {
		t.Fatal("Ember charged twice or receipt missing")
	}
	first := postUnlock(t, handler, owner.Token, pack, 200)
	if first.Balance != 170*UnitsPerDew || first.ReceiptID == "" || postUnlock(t, handler, owner.Token, pack, 200) != first {
		t.Fatal("pack retry was not idempotent")
	}
	postUnlock(t, handler, owner.Token, `{"product":"practice.stars.110","expected_units":50000000,"expected_stars":0}`, 409)
	const mixed = `{"product":"practice.tidal","spend_stars":35}`
	postUnlock(t, handler, other.Token, mixed, 409)
	postUnlock(t, handler, owner.Token, `{"product":"practice.tidal","spend_stars":61}`, 400)
	postUnlock(t, handler, owner.Token, `{"product":"practice.ember","spend_stars":1}`, 400)
	postUnlock(t, handler, owner.Token, mixed, 200)
	postUnlock(t, handler, owner.Token, mixed, 200)
	postUnlock(t, handler, owner.Token, `{"product":"practice.tidal","spend_stars":1}`, 409)
	postUnlock(t, handler, owner.Token, `{"product":"practice.orbit","spend_stars":6}`, 409)
	second := postUnlock(t, handler, owner.Token, `{"product":"practice.stars.40","expected_units":20000000,"expected_stars":40}`, 200)
	if second.ReceiptID == first.ReceiptID || second.Balance != 150*UnitsPerDew {
		t.Fatal("new pack was not independently purchased")
	}
	postUnlock(t, handler, owner.Token, `{"product":"practice.stars.110","expected_units":50000000,"expected_stars":80}`, 200)
	postUnlock(t, handler, owner.Token, `{"product":"practice.stars.240","expected_units":100000000,"expected_stars":190}`, 200)
	replay := postUnlock(t, handler, owner.Token, pack, 200)
	if replay.ReceiptID != first.ReceiptID || replay.Balance != 0 {
		t.Fatalf("late replay %+v", replay)
	}
	listed := read(owner.Token)
	if listed.PurchasedStars != 430 || len(listed.StarSpends) != 1 || listed.StarSpends["practice.tidal"] != 35 || len(listed.Unlocks) != 1 || listed.Unlocks[0].Product != ember {
		t.Fatalf("account entitlements %+v", listed)
	}
	isolated := read(other.Token)
	if isolated.PurchasedStars != 0 || len(isolated.StarSpends) != 0 || len(isolated.Unlocks) != 0 {
		t.Fatal("account leaked")
	}
}

func TestPracticeReceiptsBeforePriceChange(t *testing.T) {
	_, store, handler, private := unlockFixture(t)
	owner := newTestIdentity(t, handler, 0xb7)
	creditDew(t, store, private, owner.UserID, "practice-prior-credit", 26*UnitsPerDew)
	priorReceipt := func(product, key string, price int64) string {
		t.Helper()
		event := ledger.TokenEventInput{
			AccountID: owner.UserID, AppID: "inbe", EventType: "debit",
			AmountDelta: -price * UnitsPerDew, SourceType: "unlock", SourceRef: product,
		}
		paid := tokenLedgerSpend(store.Database, context.Background(), private, event, key, ledger.ErrTokenIssuerReadOnly)
		if paid.Error != nil {
			t.Fatal(paid.Error)
		}
		return paid.Value.ReceiptID
	}
	emberID := priorReceipt(ember, "unlock:"+ember, 4)
	packID := priorReceipt("practice.stars.40", "practice-stars:0", 2)
	restored := postUnlock(t, handler, owner.Token, `{"product":"practice.ember","expected_units":4000000}`, 200)
	if restored.ReceiptID != emberID || restored.PriceUnits != 4*UnitsPerDew || restored.Balance != 20*UnitsPerDew {
		t.Fatalf("restored Ember: %+v", restored)
	}
	postUnlock(t, handler, owner.Token, `{"product":"practice.stars.40","expected_units":2000000,"expected_stars":40}`, 409)
	next := postUnlock(t, handler, owner.Token, `{"product":"practice.stars.40","expected_units":20000000,"expected_stars":40}`, 200)
	if next.ReceiptID == packID || next.Balance != 0 {
		t.Fatalf("new pack: %+v", next)
	}
	replay := postUnlock(t, handler, owner.Token, `{"product":"practice.stars.40","expected_units":2000000,"expected_stars":0}`, 200)
	if replay.ReceiptID != packID || replay.PriceUnits != 2*UnitsPerDew || replay.Balance != 0 {
		t.Fatalf("prior pack replay: %+v", replay)
	}
	postUnlock(t, handler, owner.Token, `{"product":"practice.stars.40","expected_units":2000000,"expected_stars":40}`, 409)
}
