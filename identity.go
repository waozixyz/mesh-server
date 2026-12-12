package main

func identityValidUserID(value string) bool {
	if len(value) != 64 {
		return false
	}
	var index int64 = 0
	for index < int64(len(value)) {
		octet := value[index]
		if (octet < 48 || octet > 57) && (octet < 97 || octet > 102) {
			return false
		}
		index++
	}
	return true
}

func identityNormalizeUserID(user string, output []byte) bool {
	value := wireTextTrimSpace(user)
	if len(output) != 64 || int64(len(value)) != int64(len(output)) {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		value_0 := &(output[index])
		var value_1 uint8
		if octet >= 65 && octet <= 70 {
			value_1 = octet + 32
		} else {
			value_1 = octet
		}
		(*value_0) = value_1
	}
	return identityValidUserID(string(output))
}

func identityValidID(value string, minimum int64, maximum int64) bool {
	if int64(len(value)) < minimum || int64(len(value)) > maximum {
		return false
	}
	var index int64 = 0
	for index < int64(len(value)) {
		octet := value[index]
		if octet >= 65 && octet <= 90 {
			index++
			continue
		}
		if octet >= 97 && octet <= 122 {
			index++
			continue
		}
		if octet >= 48 && octet <= 57 {
			index++
			continue
		}
		if octet != 46 && octet != 95 && octet != 58 && octet != 45 {
			return false
		}
		index++
	}
	return true
}

func identityValidClientID(value string) bool {
	return identityValidID(value, 8, 128)
}

func identityValidResourceID(value string) bool {
	return identityValidID(value, 4, 128)
}

func identityValidNamespace(value string) bool {
	if value == "." || value == ".." {
		return false
	}
	return identityValidID(value, 1, 64)
}

func identityValidEncryptedRecordID(value string) bool {
	return identityValidID(value, 1, 160)
}

func identityValidAccountAlias(value string) bool {
	if len(value) < 4 || len(value) > 32 {
		return false
	}
	var index int64 = 0
	for index < int64(len(value)) {
		octet := value[index]
		if (octet < 97 || octet > 122) && (octet < 48 || octet > 57) && octet != 95 {
			return false
		}
		index++
	}
	return true
}

func identityValidNamespaceSegment(value string) bool {
	if !identityValidNamespace(value) {
		return false
	}
	var index int64 = 0
	for index < int64(len(value)) {
		if value[index] == 46 {
			return false
		}
		index++
	}
	return true
}

func identityValidVersionSegment(value string) bool {
	if len(value) < 2 || len(value) > 5 {
		return false
	}
	if value[0] != 118 || value[1] < 49 || value[1] > 57 {
		return false
	}
	var index int64 = 2
	for index < int64(len(value)) {
		if value[index] < 48 || value[index] > 57 {
			return false
		}
		index++
	}
	return true
}

func identityValidEncryptedHierarchyCollection(collection string) bool {
	scope := wireTextCut(wireTextTrimSpace(collection), 46)
	if !scope.Found {
		return false
	}
	if scope.Before == "account" {
		version := wireTextCut(scope.After, 46)
		return version.Found && identityValidVersionSegment(version.Before) && identityValidNamespaceSegment(version.After)
	}
	if scope.Before != "private" && scope.Before != "shared" && scope.Before != "friends" && scope.Before != "public" {
		return false
	}
	app := wireTextCut(scope.After, 46)
	version := wireTextCut(app.After, 46)
	if !app.Found || !version.Found || !identityValidNamespaceSegment(app.Before) || !identityValidVersionSegment(version.Before) {
		return false
	}
	remaining := version.After
	for len(remaining) > 0 {
		segment := wireTextCut(remaining, 46)
		if !identityValidNamespaceSegment(segment.Before) {
			return false
		}
		if !segment.Found {
			return true
		}
		remaining = segment.After
	}
	return false
}

func identityValidLegacyEncryptedCollection(collection string) bool {
	value := wireTextTrimSpace(collection)
	return value == "inbe.habits" || value == "inbe.habit_days" || value == "inbe.sessions"
}
