package main

import "strings"

type TimestampResult struct {
	Value Time
	Valid bool
}

var CanonicalTimestampLayout = "2006-01-02T15:04:05.000000000Z07:00"
var MinCanonicalTimestamp = "0001-01-01T00:00:00.000000000Z"

func timestampCanonicalNow() string {
	return timestampCanonicalTimestamp(timeNow())
}

func timestampCanonicalTimestamp(value Time) string {
	return timeFormat(timeUTC(value), "2006-01-02T15:04:05.000000000Z07:00")
}

func timestampParseTimestamp(value string) TimestampResult {
	parsed := timeParse("2006-01-02T15:04:05.999999999Z07:00", value)
	if parsed.Error == nil {
		var result TimestampResult
		result.Value = parsed.Value
		result.Valid = true
		return result
	}
	parsed = timeParse("2006-01-02 15:04:05", value)
	if parsed.Error == nil {
		var result TimestampResult
		result.Value = parsed.Value
		result.Valid = true
		return result
	}
	var result TimestampResult
	return result
}

func timestampNormalizeTime(primary string, fallback string) string {
	value := primary
	if value == "" {
		value = fallback
	}
	if value == "" {
		return timestampCanonicalNow()
	}
	parsed := timestampParseTimestamp(value)
	if parsed.Valid {
		return timestampCanonicalTimestamp(parsed.Value)
	}
	return "0001-01-01T00:00:00.000000000Z"
}

func timestampWriteTimeLimit(now Time) string {
	return timestampCanonicalTimestamp(timeAdd(now, Duration(300000000000)))
}

func timestampNormalizeWriteTime(primary string, now Time) string {
	value := timestampNormalizeTime(primary, "")
	latest := timestampWriteTimeLimit(now)
	if strings.Compare(value, latest) > 0 {
		return latest
	}
	return value
}
