package main

import "time"

type Time = time.Time

type Duration = time.Duration

type Ticker = time.Ticker

type ParseResult struct {
	Value Time
	Error Error
}

func timeParseRaw(Layout string, Value string) ParseResult {
	var result ParseResult
	result.Value, result.Error = time.Parse(Layout, Value)
	return result
}

func timeTickerChannelRaw(Ticker *Ticker) any {
	return Ticker.C
}

func timeNow() Time {
	return time.Now()
}

func timeAfter(value Time, other Time) bool {
	return value.After(other)
}

func timeAdd(value Time, duration Duration) Time {
	return value.Add(duration)
}

func timeParse(layout string, value string) ParseResult {
	return timeParseRaw(layout, value)
}

func timeUTC(value Time) Time {
	return value.UTC()
}

func timeFormat(value Time, layout string) string {
	return value.Format(layout)
}

func timeUnix(value Time) int64 {
	return value.Unix()
}

func timeFromUnix(seconds int64, nanos int64) Time {
	return time.Unix(int64(seconds), int64(nanos))
}

func timeUntil(value Time) Duration {
	return time.Until(value)
}

func timeNewTicker(duration Duration) *Ticker {
	return time.NewTicker(duration)
}

func timeStopTicker(ticker *Ticker) {
	ticker.Stop()
}

func timeTickerChannel(ticker *Ticker) any {
	return timeTickerChannelRaw(ticker)
}
