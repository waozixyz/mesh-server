package netutil

import "net/url"

type ParseURLResult struct {
	Value *url.URL
	Error error
}

func UrlParse(value string) ParseURLResult {
	var result ParseURLResult
	result.Value, result.Error = url.Parse(value)
	return result
}
