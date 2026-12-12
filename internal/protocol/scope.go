package protocol

import (
	"strings"

	"mesh/internal/wire"
)

func ScopeValidAppVisibility(value string) bool {
	return value == "private" || value == "shared" || value == "friends" || value == "public"
}

func ScopeValidLegacyProtocolStatus(value string) bool {
	return value == "compatibility" || value == "deprecated" || value == "active"
}

func ScopeValidTokenPolicyPermission(value string) bool {
	return value == "spend" || value == "purchase"
}

func ScopeValidCollectionPrefix(input string) bool {
	value := wire.TrimSpace(input)
	if value == "" {
		return false
	}
	if wire.ValidLegacyEncryptedCollection(value) {
		return true
	}
	if strings.HasSuffix(value, ".*") {
		return scopeValidCollectionPrefixWildcardBase(value[:(int64(len(value)) - 2)])
	}
	return wire.ValidEncryptedHierarchyCollection(value)
}

func scopeValidCollectionPrefixWildcardBase(value string) bool {
	visibility := wire.Cut(wire.TrimSpace(value), 46)
	if !visibility.Found {
		return false
	}
	if visibility.Before == "account" {
		return wire.ValidVersionSegment(visibility.After)
	}
	app := wire.Cut(visibility.After, 46)
	version := wire.Cut(app.After, 46)
	if !ScopeValidAppVisibility(visibility.Before) || !app.Found || !wire.ValidNamespaceSegment(app.Before) || !wire.ValidVersionSegment(version.Before) {
		return false
	}
	remaining := version
	for remaining.Found {
		remaining = wire.Cut(remaining.After, 46)
		if !wire.ValidNamespaceSegment(remaining.Before) {
			return false
		}
	}
	return true
}

func ScopeCollectionOwnerApp(collection string) string {
	value := wire.TrimSpace(collection)
	if wire.ValidLegacyEncryptedCollection(value) {
		return "inbe"
	}
	visibility := wire.Cut(value, 46)
	app := wire.Cut(visibility.After, 46)
	if app.Found && ScopeValidAppVisibility(visibility.Before) {
		return app.Before
	}
	return ""
}

func ScopeAppOwnsDeclaredScope(appID string, collection AppCollection) bool {
	if appID == "inbe" && wire.ValidLegacyEncryptedCollection(collection.CollectionPrefix) {
		return collection.Visibility == "private"
	}
	prefix := collection.CollectionPrefix
	if strings.HasSuffix(prefix, ".*") {
		prefix = prefix[:(int64(len(prefix)) - 2)]
	}
	visibility := wire.Cut(prefix, 46)
	app := wire.Cut(visibility.After, 46)
	return app.Found && app.Before == appID && visibility.Before == collection.Visibility
}

func ScopeDeclaresCollection(collections []AppCollection, prefix string) bool {
	var index int64 = 0
	for index < int64(len(collections)) {
		if (collections[index]).CollectionPrefix == prefix {
			return true
		}
		index++
	}
	return false
}

func ScopeCollectionMatchesPrefix(collection string, prefix string) bool {
	if collection == prefix {
		return true
	}
	if strings.HasSuffix(prefix, ".*") {
		return strings.HasPrefix(collection, prefix[:(int64(len(prefix))-1)])
	}
	return false
}

func ScopeLikePatternForCollectionPrefix(prefix string) wire.Buffer {
	base := prefix
	if strings.HasSuffix(base, ".*") {
		base = base[:(int64(len(base)) - 2)]
	}
	var pattern wire.Buffer
	for offsetIndex := int64(0); offsetIndex < int64(len(base)); offsetIndex++ {
		octet := base[offsetIndex]
		if octet == 92 || octet == 37 || octet == 95 {
			if !pattern.AppendOne(uint8(92)) {
				return wire.Buffer{}
			}
		}
		if !pattern.AppendOne(octet) {
			return wire.Buffer{}
		}
	}
	if !pattern.AppendOne(uint8(46)) || !pattern.AppendOne(uint8(37)) {
		return wire.Buffer{}
	}
	return pattern
}
