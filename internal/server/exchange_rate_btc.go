package server

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"mesh/internal/settings"
)

// BTC uses exchange timestamps so a successful request cannot renew an old quote.
func exchangeRateParseCoinbase(body []byte) RatePrice {
	var reply struct {
		Price string `json:"price"`
		Time  string `json:"time"`
	}
	var result RatePrice
	result.Error = json.Unmarshal(body, &reply)
	if result.Error != nil {
		return result
	}
	result.Value, result.Error = strconv.ParseFloat(reply.Price, 64)
	if result.Error != nil {
		return result
	}
	stamp, err := time.Parse(time.RFC3339Nano, reply.Time)
	result.Error = err
	result.UpdatedAt = stamp.Unix()
	return result
}

func exchangeRateParseBitstamp(body []byte) RatePrice {
	var reply struct {
		Last      string `json:"last"`
		Timestamp string `json:"timestamp"`
	}
	var result RatePrice
	result.Error = json.Unmarshal(body, &reply)
	if result.Error != nil {
		return result
	}
	result.Value, result.Error = strconv.ParseFloat(reply.Last, 64)
	if result.Error != nil {
		return result
	}
	result.UpdatedAt, result.Error = strconv.ParseInt(reply.Timestamp, 10, 64)
	return result
}

func exchangeRateBtcSources() []RateSource {
	sources := []RateSource{
		{Name: "coinbase", Url: "https://api.exchange.coinbase.com/products/BTC-USD/ticker", Parse: exchangeRateParseCoinbase},
		{Name: "bitstamp", Url: "https://www.bitstamp.net/api/v2/ticker/btcusd/", Parse: exchangeRateParseBitstamp},
	}
	for i, source := range sources {
		sources[i].Url = settings.EnvString("MESH_BTC_"+strings.ToUpper(source.Name)+"_URL", source.Url)
	}
	return sources
}
