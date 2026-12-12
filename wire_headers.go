package main

import "strings"

func wireHeadersValue(header HttpHeader, name string) string {
	value := httpHeaderValue(header, name)
	if value == "" && strings.HasPrefix(name, "X-Mesh-") {
		return httpHeaderValue(header, strings.ReplaceAll(name, "X-Mesh-", "X-Daochi-"))
	}
	return value
}
