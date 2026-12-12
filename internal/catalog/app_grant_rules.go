package catalog

import (
	"mesh/internal/protocol"
	"mesh/internal/wire"
)

func appGrantRulesValid(source string, target string, prefix string, permission string) bool {
	return wire.ValidNamespace(source) && wire.ValidNamespace(target) && protocol.ScopeValidCollectionPrefix(prefix) && permission == "read"
}
