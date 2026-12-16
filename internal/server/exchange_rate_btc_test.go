package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func btcBody(now int64, price string) string {
	return fmt.Sprintf(`{"price":%q,"time":%q}`, price, time.Unix(now, 0).UTC().Format(time.RFC3339Nano))
}

func TestExchangeRateBtcParsingAndValidation(t *testing.T) {
	now := time.Now().Unix()
	client := &http.Client{Timeout: time.Second}
	cases := []struct {
		name  string
		parse RateParser
		body  string
		valid bool
	}{
		{"coinbase", exchangeRateParseCoinbase, btcBody(now, "100123.45"), true},
		{"bitstamp", exchangeRateParseBitstamp, fmt.Sprintf(`{"last":"100123.45","timestamp":"%d"}`, now), true},
		{"missing", exchangeRateParseCoinbase, `{}`, false},
		{"invalid-json", exchangeRateParseBitstamp, `{`, false},
		{"missing-time", exchangeRateParseBitstamp, `{"last":"100123.45"}`, false},
		{"bad-time", exchangeRateParseCoinbase, `{"price":"100123.45","time":"yesterday"}`, false},
		{"expired", exchangeRateParseCoinbase, btcBody(now-901, "100123.45"), false},
		{"future", exchangeRateParseCoinbase, btcBody(now+120, "100123.45"), false},
		{"zero", exchangeRateParseCoinbase, btcBody(now, "0"), false},
		{"negative", exchangeRateParseCoinbase, btcBody(now, "-1"), false},
		{"nan", exchangeRateParseCoinbase, btcBody(now, "NaN"), false},
		{"infinite", exchangeRateParseCoinbase, btcBody(now, "+Inf"), false},
		{"huge", exchangeRateParseCoinbase, btcBody(now, "100000001"), false},
		{"oversize", exchangeRateParseCoinbase, btcBody(now, "100123.45") + strings.Repeat(" ", 65536), false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			source := rateSource(t, test.name, test.parse, 200, test.body)
			quote := exchangeRateFetchMarket(context.Background(), client, source, btcMarket)
			if (quote.Error == nil) != test.valid {
				t.Fatalf("quote = %+v", quote)
			}
			if test.valid && (quote.Value.Cents != 10012345 || quote.Value.UpdatedAt != now) {
				t.Fatalf("lost price precision or source timestamp: %+v", quote)
			}
		})
	}
}

func TestExchangeRateBtcIndependentLifecycleAndCompatibility(t *testing.T) {
	server, store, _ := testServer(t)
	ctx := context.Background()
	now := time.Now().Unix()
	exchangeRateRememberMarket(UsdRate{}, btcMarket)
	t.Cleanup(func() { exchangeRateRememberMarket(UsdRate{}, btcMarket) })
	xmr := []RateSource{
		rateSource(t, "coingecko", exchangeRateParseCoinGecko, 200, rateCoinGeckoBody),
		rateSource(t, "kraken", exchangeRateParseKraken, 200, rateKrakenBody),
	}
	btc := []RateSource{
		rateSource(t, "coinbase", exchangeRateParseCoinbase, 200, btcBody(now-30, "100123.45")),
		rateSource(t, "bitstamp", exchangeRateParseBitstamp, 200, fmt.Sprintf(`{"last":"100125.45","timestamp":"%d"}`, now-10)),
		rateSource(t, "failed", exchangeRateParseCoinbase, 503, `{}`),
	}
	if err := exchangeRateRefresh(ctx, store.Database, xmr, now); err != nil {
		t.Fatal(err)
	}
	if err := exchangeRateRefreshMarket(ctx, store.Database, btc, now, btcMarket); err != nil {
		t.Fatal(err)
	}
	reply, body, _ := rateReply(t, server.Routes())
	if reply.BtcUsdCents != 10012445 || reply.BtcUpdatedAt != now-30 || reply.BtcAtomicUnits != 100000000 ||
		!reflect.DeepEqual(reply.BtcSources, []string{"coinbase", "bitstamp"}) || reply.XmrUsdCents != 54256 {
		t.Fatal(body)
	}
	// Legacy clients still decode exactly their five original fields.
	var legacy struct {
		XmrUsdCents    int64    `json:"xmr_usd_cents"`
		UpdatedAt      int64    `json:"updated_at"`
		Sources        []string `json:"sources"`
		XmrAtomicUnits int64    `json:"xmr_atomic_units"`
		TokenUnits     int64    `json:"token_units"`
	}
	if err := json.Unmarshal([]byte(body), &legacy); err != nil || legacy.XmrUsdCents != 54256 || legacy.UpdatedAt != now {
		t.Fatalf("legacy decode: %+v %v", legacy, err)
	}
	// BTC failure cannot change XMR or renew BTC's timestamp.
	if err := exchangeRateRefreshMarket(ctx, store.Database, btc[:1], now+60, btcMarket); err == nil {
		t.Fatal("single source accepted")
	}
	if exchangeRateCurrent(now).Cents != 54256 || exchangeRateCurrentMarket(now, btcMarket).UpdatedAt != now-30 {
		t.Fatal("mixed failure changed quotes")
	}
	// Conversely an XMR failure leaves BTC usable.
	if err := exchangeRateRefresh(ctx, store.Database, nil, now+60); err == nil || exchangeRateCurrentMarket(now, btcMarket).Cents != 10012445 {
		t.Fatal("XMR failure affected BTC")
	}
	exchangeRateRememberMarket(UsdRate{}, btcMarket)
	if err := exchangeRateLoadMarket(store.Database, ctx, btcMarket); err != nil || exchangeRateCurrentMarket(now, btcMarket).Cents != 10012445 {
		t.Fatal("BTC restart failed", err)
	}
	if exchangeRateCurrentMarket(now+871, btcMarket).Cents != 0 || exchangeRateCurrent(now+871).Cents == 0 {
		t.Fatal("BTC did not expire independently")
	}
	// An expired stored quote is never exposed in the HTTP contract.
	exchangeRateRememberMarket(UsdRate{Cents: 10012445, UpdatedAt: now - 901, Sources: []string{"coinbase", "bitstamp"}}, btcMarket)
	reply, body, _ = rateReply(t, server.Routes())
	if reply.BtcUsdCents != 0 || reply.BtcUpdatedAt != 0 || reply.BtcSources == nil || len(reply.BtcSources) != 0 || reply.XmrUsdCents != 54256 {
		t.Fatal(body)
	}
}
