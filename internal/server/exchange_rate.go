package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/netutil"
	"mesh/internal/settings"
	"mesh/internal/transport"
)

type RatePrice struct {
	Value float64
	Error error
}

type RateParser func([]byte) RatePrice

type RateSource struct {
	Name  string
	Url   string
	Parse RateParser
}

type RateQuote struct {
	Name  string
	Cents int64
}

type RateQuoteResult struct {
	Value RateQuote
	Error error
}

type XmrRate struct {
	Cents     int64
	UpdatedAt int64
	Sources   []string
}

type RateReply struct {
	XmrUsdCents    int64    `json:"xmr_usd_cents"`
	UpdatedAt      int64    `json:"updated_at"`
	Sources        []string `json:"sources"`
	XmrAtomicUnits int64    `json:"xmr_atomic_units"`
	TokenUnits     int64    `json:"token_units"`
}

type CoinGeckoQuote struct {
	Usd float64 `json:"usd"`
}

type CoinGeckoReply struct {
	Monero CoinGeckoQuote `json:"monero"`
}

type KrakenTicker struct {
	C []string `json:"c"`
}

type KrakenResult struct {
	Pair KrakenTicker `json:"XXMRZUSD"`
}

type KrakenReply struct {
	Error  []string     `json:"error"`
	Result KrakenResult `json:"result"`
}

type PaprikaQuote struct {
	Price float64 `json:"price"`
}

type PaprikaQuotes struct {
	Usd PaprikaQuote `json:"USD"`
}

type PaprikaReply struct {
	Quotes PaprikaQuotes `json:"quotes"`
}

type FloatResult struct {
	Value float64
	Error error
}

func exchangeRateParseFloatRaw(value string, bits int) FloatResult {
	var result FloatResult
	result.Value, result.Error = strconv.ParseFloat(value, bits)
	return result
}

const RefreshInterval = 600000000000
const FreshSeconds = 7200
const MinimumCents = 100
const MaximumCents = 10000000

var Pair = "XMR/USD"
var guard sync.Mutex
var latest XmrRate

func exchangeRateStopped(value context.Context) error {
	return value.Err()
}

func exchangeRateMedian(values []int64) int64 {
	count := len(values)
	if count%2 == 1 {
		return values[(count / 2)]
	}
	return (values[((count/2)-1)] + values[(count/2)]) / 2
}

func exchangeRateSorted(quotes []RateQuote) []int64 {
	values := make([]int64, len(quotes))
	for index := range len(quotes) {
		value := (quotes[index]).Cents
		cursor := index
		for cursor > 0 && values[(cursor-1)] > value {
			values[cursor] = values[(cursor - 1)]
			cursor--
		}
		values[cursor] = value
	}
	return values
}

func exchangeRateParseCoinGecko(body []byte) RatePrice {
	var result RatePrice
	var reply CoinGeckoReply
	result.Error = json.Unmarshal(body, &reply)
	result.Value = reply.Monero.Usd
	return result
}

func exchangeRateParseKraken(body []byte) RatePrice {
	var result RatePrice
	var reply KrakenReply
	result.Error = json.Unmarshal(body, &reply)
	if result.Error != nil {
		return result
	}
	if len(reply.Error) > 0 || len(reply.Result.Pair.C) < 1 {
		result.Error = errors.New("kraken ticker unavailable")
		return result
	}
	parsed := exchangeRateParseFloatRaw(reply.Result.Pair.C[0], 64)
	result.Value = parsed.Value
	result.Error = parsed.Error
	return result
}

func exchangeRateParsePaprika(body []byte) RatePrice {
	var result RatePrice
	var reply PaprikaReply
	result.Error = json.Unmarshal(body, &reply)
	result.Value = reply.Quotes.Usd.Price
	return result
}

func exchangeRateSources() []RateSource {
	sources := []RateSource{
		{Name: "coingecko", Url: "https://api.coingecko.com/api/v3/simple/price?ids=monero&vs_currencies=usd", Parse: exchangeRateParseCoinGecko},
		{Name: "kraken", Url: "https://api.kraken.com/0/public/Ticker?pair=XMRUSD", Parse: exchangeRateParseKraken},
		{Name: "coinpaprika", Url: "https://api.coinpaprika.com/v1/tickers/xmr-monero?quotes=USD", Parse: exchangeRateParsePaprika},
	}
	for i, source := range sources {
		sources[i].Url = settings.EnvString("MESH_XMR_"+strings.ToUpper(source.Name)+"_URL", source.Url)
	}
	return sources
}

func exchangeRateCombine(quotes []RateQuote) XmrRate {
	var result XmrRate
	result.Sources = make([]string, 0)
	if len(quotes) < 2 {
		return result
	}
	median := exchangeRateMedian(exchangeRateSorted(quotes))
	var kept []RateQuote
	for _, quote := range quotes {
		difference := quote.Cents - median
		if difference < 0 {
			difference = 0 - difference
		}
		if difference*10 <= median {
			kept = append(kept, quote)
		}
	}
	if len(kept) < 2 {
		return result
	}
	result.Cents = exchangeRateMedian(exchangeRateSorted(kept))
	for _, quote := range kept {
		result.Sources = append(result.Sources, quote.Name)
	}
	return result
}

func exchangeRateFetch(ctx context.Context, client *http.Client, source RateSource) RateQuoteResult {
	var result RateQuoteResult
	var body io.Reader
	request := netutil.HTTPNewRequest(ctx, "GET", source.Url, body)
	result.Error = request.Error
	if result.Error != nil {
		return result
	}
	request.Value.Header.Set("Accept", "application/json")
	request.Value.Header.Set("User-Agent", "mesh-rates/1")
	reply := netutil.HTTPDo(client, request.Value)
	result.Error = reply.Error
	if result.Error != nil {
		return result
	}
	stream := reply.Value.Body
	defer dbutil.IgnoreCleanupError(stream.Close)
	bytes := transport.ReadAll(io.LimitReader(io.Reader(stream), 65536))
	result.Error = bytes.Error
	if result.Error != nil {
		return result
	}
	status := reply.Value.StatusCode
	if status < 200 || status >= 300 {
		result.Error = fmt.Errorf("rate source status %d", int(status))
		return result
	}
	price := source.Parse(bytes.Value)
	result.Error = price.Error
	if result.Error != nil {
		return result
	}
	if !(price.Value >= 1.0 && price.Value <= 100000.0) {
		result.Error = errors.New("rate out of range")
		return result
	}
	result.Value.Name = source.Name
	result.Value.Cents = int64(floatToInt(math.Round(float64(price.Value*100.0)),
		64, true))
	return result
}

func exchangeRateRemember(rate XmrRate) {
	guard.Lock()
	latest = rate
	guard.Unlock()
}

func exchangeRateCurrent(now int64) XmrRate {
	guard.Lock()
	rate := latest
	guard.Unlock()
	if rate.Cents < 100 || rate.Cents > 10000000 || now-rate.UpdatedAt > 7200 || rate.UpdatedAt-now > 300 {
		var empty XmrRate
		empty.Sources = make([]string, 0)
		return empty
	}
	return rate
}

func exchangeRateSave(database *sql.DB, ctx context.Context, rate XmrRate) error {
	arguments := []any{"XMR/USD", rate.Cents, rate.UpdatedAt, strings.Join(rate.Sources, ",")}
	written := dbutil.Exec(database, ctx, "INSERT INTO exchange_rates(pair,usd_cents,updated_at,sources) VALUES(?1,?2,?3,?4) ON CONFLICT(pair) DO UPDATE SET usd_cents=excluded.usd_cents,updated_at=excluded.updated_at,sources=excluded.sources", arguments)
	return written.Error
}

func exchangeRateLoad(database *sql.DB, ctx context.Context) error {
	var rate XmrRate
	names := ""
	arguments := [1]any{"XMR/USD"}
	destinations := [3]any{&rate.Cents, &rate.UpdatedAt, &names}
	err := database.QueryRowContext(ctx, "SELECT usd_cents,updated_at,sources FROM exchange_rates WHERE pair=?1", arguments[:1:1]...).Scan(destinations[:3:3]...)
	if errors.Is(err, sql.ErrNoRows) {
		var empty XmrRate
		exchangeRateRemember(empty)
		return nil
	}
	if err != nil {
		return err
	}
	rate.Sources = strings.Split(names, ",")
	exchangeRateRemember(rate)
	return nil
}

func exchangeRateRefresh(ctx context.Context, database *sql.DB, sources []RateSource, now int64) error {
	client := netutil.HTTPNewClient(10 * time.Second)
	var quotes []RateQuote
	for _, source := range sources {
		quote := exchangeRateFetch(ctx, client, source)
		stopped := exchangeRateStopped(ctx)
		if stopped != nil {
			return stopped
		}
		if quote.Error != nil {
			slog.Warn("exchange rate source failed", "source", source.Name, "error", quote.Error)
			continue
		}
		quotes = append(quotes, quote.Value)
	}
	rate := exchangeRateCombine(quotes)
	if rate.Cents == 0 {
		return errors.New("no two exchange rate sources agree")
	}
	rate.UpdatedAt = now
	err := exchangeRateSave(database, ctx, rate)
	if err != nil {
		return err
	}
	exchangeRateRemember(rate)
	return nil
}

func exchangeRateRun(database *sql.DB, ctx context.Context, sources []RateSource, interval time.Duration) {
	if int64(interval) <= 0 {
		interval = 10 * time.Minute
	}
	loaded := exchangeRateLoad(database, ctx)
	if exchangeRateStopped(ctx) != nil {
		return
	}
	if loaded != nil {
		slog.Warn("exchange rate load failed", "error", loaded)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		err := exchangeRateRefresh(ctx, database, sources, time.Now().Unix())
		if err != nil && (exchangeRateStopped(ctx) == nil) {
			slog.Warn("exchange rate refresh failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func exchangeRateHandle(configuration settings.Config, writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Cache-Control", "public, max-age=300")
	rate := exchangeRateCurrent(time.Now().Unix())
	var reply RateReply
	reply.XmrUsdCents = rate.Cents
	reply.UpdatedAt = rate.UpdatedAt
	reply.Sources = rate.Sources
	if configuration.MoneroRateAtomicAmount > 0 && configuration.MoneroRateTokenUnits > 0 {
		reply.XmrAtomicUnits = configuration.MoneroRateAtomicAmount
		reply.TokenUnits = configuration.MoneroRateTokenUnits
	}
	transport.WriteJSON(writer, 200, reply)
}
