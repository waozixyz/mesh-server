package main

func textLowerASCII(value uint8) uint8 {
	if value >= 65 && value <= 90 {
		return value + 32
	}
	return value
}

func textStartsWithFoldASCII(value string, prefix string) bool {
	if int32(int64(len(prefix))) > int32(int64(len(value))) {
		return false
	}
	var index int32 = 0
	for index < int32(int64(len(prefix))) {
		if textLowerASCII(value[index]) != textLowerASCII(prefix[index]) {
			return false
		}
		index = index + 1
	}
	return true
}
