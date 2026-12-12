package main

import "net/url"

type URL = url.URL

type Values = url.Values

type ParseURLResult struct {
	Value *URL
	Error Error
}

func urlParseRaw(Value string) ParseURLResult {
	var result ParseURLResult
	result.Value, result.Error = url.Parse(Value)
	return result
}

func urlHostRaw(Value *URL) string {
	return Value.Host
}

func urlSchemeRaw(Value *URL) string {
	return Value.Scheme
}

func urlPathRaw(Value *URL) string {
	return Value.Path
}

func urlParse(value string) ParseURLResult {
	return urlParseRaw(value)
}

func urlHost(value *URL) string {
	return urlHostRaw(value)
}

func urlScheme(value *URL) string {
	return urlSchemeRaw(value)
}

func urlPath(value *URL) string {
	return urlPathRaw(value)
}

func urlEscapedPath(value *URL) string {
	return value.EscapedPath()
}

func urlQuery(value *URL) Values {
	return value.Query()
}

func urlValue(values Values, name string) string {
	return values.Get(name)
}
