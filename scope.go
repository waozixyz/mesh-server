package main

func scopeValidAppVisibility(value string) bool {
	return value == "private" || value == "shared" || value == "friends" || value == "public"
}

func scopeValidLegacyProtocolStatus(value string) bool {
	return value == "compatibility" || value == "deprecated" || value == "active"
}

func scopeValidTokenPolicyPermission(value string) bool {
	return value == "spend" || value == "purchase"
}

func scopeValidCollectionPrefix(input string) bool {
	value := wireTextTrimSpace(input)
	if value == "" {
		return false
	}
	if identityValidLegacyEncryptedCollection(value) {
		return true
	}
	if textToolsTextHasSuffix(value, ".*") {
		return scopeValidCollectionPrefixWildcardBase(value[:(int64(len(value)) - 2)])
	}
	return identityValidEncryptedHierarchyCollection(value)
}

func scopeValidCollectionPrefixWildcardBase(value string) bool {
	visibility := wireTextCut(wireTextTrimSpace(value), 46)
	if !visibility.Found {
		return false
	}
	if visibility.Before == "account" {
		return identityValidVersionSegment(visibility.After)
	}
	app := wireTextCut(visibility.After, 46)
	version := wireTextCut(app.After, 46)
	if !scopeValidAppVisibility(visibility.Before) || !app.Found || !identityValidNamespaceSegment(app.Before) || !identityValidVersionSegment(version.Before) {
		return false
	}
	remaining := version
	for remaining.Found {
		remaining = wireTextCut(remaining.After, 46)
		if !identityValidNamespaceSegment(remaining.Before) {
			return false
		}
	}
	return true
}

func scopeCollectionOwnerApp(collection string) string {
	value := wireTextTrimSpace(collection)
	if identityValidLegacyEncryptedCollection(value) {
		return "inbe"
	}
	visibility := wireTextCut(value, 46)
	app := wireTextCut(visibility.After, 46)
	if app.Found && scopeValidAppVisibility(visibility.Before) {
		return app.Before
	}
	return ""
}

func scopeAppOwnsDeclaredScope(appID string, collection AppCollection) bool {
	if appID == "inbe" && identityValidLegacyEncryptedCollection(collection.CollectionPrefix) {
		return collection.Visibility == "private"
	}
	prefix := collection.CollectionPrefix
	if textToolsTextHasSuffix(prefix, ".*") {
		prefix = prefix[:(int64(len(prefix)) - 2)]
	}
	visibility := wireTextCut(prefix, 46)
	app := wireTextCut(visibility.After, 46)
	return app.Found && app.Before == appID && visibility.Before == collection.Visibility
}

func scopeDeclaresCollection(collections []AppCollection, prefix string) bool {
	var index int64 = 0
	for index < int64(len(collections)) {
		if (collections[index]).CollectionPrefix == prefix {
			return true
		}
		index++
	}
	return false
}

func scopeCollectionMatchesPrefix(collection string, prefix string) bool {
	if collection == prefix {
		return true
	}
	if textToolsTextHasSuffix(prefix, ".*") {
		return textToolsTextHasPrefix(collection, prefix[:(int64(len(prefix))-1)])
	}
	return false
}

func scopeLikePatternForCollectionPrefix(prefix string) byteBuffer {
	base := prefix
	if textToolsTextHasSuffix(base, ".*") {
		base = base[:(int64(len(base)) - 2)]
	}
	var pattern byteBuffer
	for it_index := int64(0); it_index < int64(len(base)); it_index++ {
		octet := base[it_index]
		if octet == 92 || octet == 37 || octet == 95 {
			if !pattern.appendOne(uint8(92)) {
				var value_5 byteBuffer
				return value_5
			}
		}
		if !pattern.appendOne(octet) {
			var value_10 byteBuffer
			return value_10
		}
	}
	if !pattern.appendOne(uint8(46)) || !pattern.appendOne(uint8(37)) {
		var value_20 byteBuffer
		return value_20
	}
	return pattern

}
