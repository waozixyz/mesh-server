package main

import (
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
)

type RatePrice struct {
	Value float64
	Error Error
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
	Error Error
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
	Error Error
}

func exchangeRateParseFloatRaw(Value string, Bits int) FloatResult {
	var result FloatResult
	result.Value, result.Error = strconv.ParseFloat(Value, Bits)
	return result
}

const RefreshInterval = 600000000000
const FreshSeconds = 7200
const MinimumCents = 100
const MaximumCents = 10000000

var Pair = "XMR/USD"
var guard Mutex
var latest XmrRate

func exchangeRateStopped(value Context) Error {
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
	{
		range_first_1 := 0
		range_last_1 := len(quotes) - 1
		index := range_first_1
		for index <= range_last_1 {
			value := (quotes[index]).Cents
			cursor := index
			for cursor > 0 && values[(cursor-1)] > value {
				values[cursor] = values[(cursor - 1)]
				cursor--
			}
			values[cursor] = value
			if index == range_last_1 {
				break
			}
			index++
		}
	}
	return values
}

func exchangeRateParseCoinGecko(body []byte) RatePrice {
	var result RatePrice
	var reply CoinGeckoReply
	result.Error = jsonUnmarshal(body, &reply)
	result.Value = reply.Monero.Usd
	return result
}

func exchangeRateParseKraken(body []byte) RatePrice {
	var result RatePrice
	var reply KrakenReply
	result.Error = jsonUnmarshal(body, &reply)
	if result.Error != nil {
		return result
	}
	if len(reply.Error) > 0 || len(reply.Result.Pair.C) < 1 {
		result.Error = errorsNew("kraken ticker unavailable")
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
	result.Error = jsonUnmarshal(body, &reply)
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
		sources[i].Url = configEnvString("MESH_XMR_"+strings.ToUpper(source.Name)+"_URL", source.Url)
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

func exchangeRateFetch(context Context, client *Client, source RateSource) RateQuoteResult {
	var result RateQuoteResult
	var body Reader
	request := httpNewRequest(context, "GET", source.Url, body)
	result.Error = request.Error
	if result.Error != nil {
		return result
	}
	httpSetHeader(httpHeaders(request.Value), "Accept", "application/json")
	httpSetHeader(httpHeaders(request.Value), "User-Agent", "mesh-rates/1")
	reply := httpDo(client, request.Value)
	result.Error = reply.Error
	if result.Error != nil {
		return result
	}
	stream := httpResponseBody(reply.Value)
	defer ignoreCleanupError(stream.Close)
	bytes := ioReadAll(ioLimitReader(Reader(stream), 65536))
	result.Error = bytes.Error
	if result.Error != nil {
		return result
	}
	status := httpStatusCode(reply.Value)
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
		result.Error = errorsNew("rate out of range")
		return result
	}
	result.Value.Name = source.Name
	result.Value.Cents = int64(floatToInt(math.Round(float64(price.Value*100.0)),
		64, true))
	return result
}

func exchangeRateRemember(rate XmrRate) {
	syncLock(&guard)
	latest = rate
	syncUnlock(&guard)
}

func exchangeRateCurrent(now int64) XmrRate {
	syncLock(&guard)
	rate := latest
	syncUnlock(&guard)
	if rate.Cents < 100 || rate.Cents > 10000000 || now-rate.UpdatedAt > 7200 || rate.UpdatedAt-now > 300 {
		var empty XmrRate
		empty.Sources = make([]string, 0)
		return empty
	}
	return rate
}

func exchangeRateSave(database *Database, context Context, rate XmrRate) Error {
	arguments := []any{"XMR/USD", rate.Cents, rate.UpdatedAt, strings.Join(rate.Sources, ",")}
	written := sqlExec(database, context, "INSERT INTO exchange_rates(pair,usd_cents,updated_at,sources) VALUES(?1,?2,?3,?4) ON CONFLICT(pair) DO UPDATE SET usd_cents=excluded.usd_cents,updated_at=excluded.updated_at,sources=excluded.sources", arguments)
	return written.Error
}

func exchangeRateLoad(database *Database, context Context) Error {
	var rate XmrRate
	names := ""
	arguments := [1]any{"XMR/USD"}
	destinations := [3]any{&rate.Cents, &rate.UpdatedAt, &names}
	err := sqlScanRow(sqlQueryRow(database, context, "SELECT usd_cents,updated_at,sources FROM exchange_rates WHERE pair=?1", arguments[:1:1]),
		destinations[:3:3])
	if errorsIs(err, sqlNoRows()) {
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

func exchangeRateRefresh(context Context, database *Database, sources []RateSource, now int64) Error {
	client := httpNewClient(Duration(10000000000))
	var quotes []RateQuote
	for _, source := range sources {
		quote := exchangeRateFetch(context, client, source)
		stopped := exchangeRateStopped(context)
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
		return errorsNew("no two exchange rate sources agree")
	}
	rate.UpdatedAt = now
	err := exchangeRateSave(database, context, rate)
	if err != nil {
		return err
	}
	exchangeRateRemember(rate)
	return nil
}

func exchangeRateRun(database *Database, context Context, sources []RateSource, interval Duration) {
	if int64(interval) <= 0 {
		interval = Duration(600000000000)
	}
	loaded := exchangeRateLoad(database, context)
	if exchangeRateStopped(context) !=
		nil {
		return
	}
	if loaded != nil {
		slog.Warn("exchange rate load failed", "error", loaded)
	}
	ticker := timeNewTicker(interval)
	defer ticker.Stop()
	var cases [2]ReflectSelectCase
	cases[0] = selectReceive(contextDone(context))
	cases[1] = selectReceive(timeTickerChannel(ticker))
	for {
		err := exchangeRateRefresh(context, database, sources, timeUnix(timeNow()))
		if err != nil && (exchangeRateStopped(context) ==
			nil) {
			slog.Warn("exchange rate refresh failed", "error", err)
		}
		if selectSelect(cases[:2:2]).
			Chosen == 0 {
			return
		}
	}
}

func exchangeRateHandle(configuration Config, writer ResponseWriter, request *Request) {
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "public, max-age=300")
	rate := exchangeRateCurrent(timeUnix(timeNow()))
	var reply RateReply
	reply.XmrUsdCents = rate.Cents
	reply.UpdatedAt = rate.UpdatedAt
	reply.Sources = rate.Sources
	if configuration.MoneroRateAtomicAmount > 0 && configuration.MoneroRateTokenUnits > 0 {
		reply.XmrAtomicUnits = configuration.MoneroRateAtomicAmount
		reply.TokenUnits = configuration.MoneroRateTokenUnits
	}
	responseJSON(writer, 200, reply)
}
