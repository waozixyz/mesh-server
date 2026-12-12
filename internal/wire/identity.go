package wire

func ValidUserID(value string) bool {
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

func normalizeUserID(user string, output []byte) bool {
	value := TrimSpace(user)
	if len(output) != 64 || int64(len(value)) != int64(len(output)) {
		return false
	}
	for index := int64(0); index < int64(len(value)); index++ {
		octet := value[index]
		if octet >= 65 && octet <= 70 {
			output[index] = octet + 32
		} else {
			output[index] = octet
		}
	}
	return ValidUserID(string(output))
}

func ValidID(value string, minimum int64, maximum int64) bool {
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

func ValidClientID(value string) bool {
	return ValidID(value, 8, 128)
}

func ValidResourceID(value string) bool {
	return ValidID(value, 4, 128)
}

func ValidNamespace(value string) bool {
	if value == "." || value == ".." {
		return false
	}
	return ValidID(value, 1, 64)
}

func ValidEncryptedRecordID(value string) bool {
	return ValidID(value, 1, 160)
}

func ValidAccountAlias(value string) bool {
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

func ValidNamespaceSegment(value string) bool {
	if !ValidNamespace(value) {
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

func ValidVersionSegment(value string) bool {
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

func ValidEncryptedHierarchyCollection(collection string) bool {
	scope := Cut(TrimSpace(collection), 46)
	if !scope.Found {
		return false
	}
	if scope.Before == "account" {
		version := Cut(scope.After, 46)
		return version.Found && ValidVersionSegment(version.Before) && ValidNamespaceSegment(version.After)
	}
	if scope.Before != "private" && scope.Before != "shared" && scope.Before != "friends" && scope.Before != "public" {
		return false
	}
	app := Cut(scope.After, 46)
	version := Cut(app.After, 46)
	if !app.Found || !version.Found || !ValidNamespaceSegment(app.Before) || !ValidVersionSegment(version.Before) {
		return false
	}
	remaining := version.After
	for len(remaining) > 0 {
		segment := Cut(remaining, 46)
		if !ValidNamespaceSegment(segment.Before) {
			return false
		}
		if !segment.Found {
			return true
		}
		remaining = segment.After
	}
	return false
}

func ValidLegacyEncryptedCollection(collection string) bool {
	value := TrimSpace(collection)
	return value == "inbe.habits" || value == "inbe.habit_days" || value == "inbe.sessions"
}
