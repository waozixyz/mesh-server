package main

import "strings"

func accountAliasNormalizeAccountAlias(value string) string {
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if octet > 127 {
			return value
		}
	}
	return wireTextTrimPrefix(strings.ToLower(wireTextTrimSpace(value)), "@")
}
