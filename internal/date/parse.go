package date

import "time"

type ParseResult struct {
	Value time.Time
	Error error
}

func Parse(layout string, value string) ParseResult {
	var result ParseResult
	result.Value, result.Error = time.Parse(layout, value)
	return result
}
