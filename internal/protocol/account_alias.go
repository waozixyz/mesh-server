package protocol

import (
	"strings"

	"mesh/internal/wire"
)

func AccountAliasNormalizeAccountAlias(value string) string {
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if octet > 127 {
			return value
		}
	}
	return wire.TrimPrefix(strings.ToLower(wire.TrimSpace(value)), "@")
}
