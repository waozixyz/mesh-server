package date

import (
	"strings"
	"time"
)

type TimestampResult struct {
	Value time.Time
	Valid bool
}

var CanonicalTimestampLayout = "2006-01-02T15:04:05.000000000Z07:00"
var MinCanonicalTimestamp = "0001-01-01T00:00:00.000000000Z"

func CanonicalNow() string {
	return CanonicalTimestamp(time.Now())
}

func CanonicalTimestamp(value time.Time) string {
	return value.UTC().Format("2006-01-02T15:04:05.000000000Z07:00")
}

func ParseTimestamp(value string) TimestampResult {
	parsed := Parse("2006-01-02T15:04:05.999999999Z07:00", value)
	if parsed.Error == nil {
		var result TimestampResult
		result.Value = parsed.Value
		result.Valid = true
		return result
	}
	parsed = Parse("2006-01-02 15:04:05", value)
	if parsed.Error == nil {
		var result TimestampResult
		result.Value = parsed.Value
		result.Valid = true
		return result
	}
	var result TimestampResult
	return result
}

func NormalizeTime(primary string, fallback string) string {
	value := primary
	if value == "" {
		value = fallback
	}
	if value == "" {
		return CanonicalNow()
	}
	parsed := ParseTimestamp(value)
	if parsed.Valid {
		return CanonicalTimestamp(parsed.Value)
	}
	return "0001-01-01T00:00:00.000000000Z"
}

func WriteTimeLimit(now time.Time) string {
	return CanonicalTimestamp(now.Add(5 * time.Minute))
}

func NormalizeWriteTime(primary string, now time.Time) string {
	value := NormalizeTime(primary, "")
	latest := WriteTimeLimit(now)
	if strings.Compare(value, latest) > 0 {
		return latest
	}
	return value
}
