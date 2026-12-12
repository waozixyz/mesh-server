package main

type ResultOfInt64Bool struct {
	Value0 int64
	Value1 bool
}

func textToolsTextFindLast(text string, needle string) int64 {
	at := int64(len(text)) - int64(len(needle))
	for at >= 0 {
		var index int64 = 0
		for index < int64(len(needle)) && text[(at+index)] == needle[index] {
			index++
		}
		if index == int64(len(needle)) {
			return at
		}
		at--
	}
	return -1
}

func textToolsTextHasPrefix(text string, prefix string) bool {
	if int64(len(prefix)) > int64(len(text)) {
		return false
	}
	return text[0:int64(len(prefix))] == prefix
}

func textToolsTextHasSuffix(text string, suffix string) bool {
	if int64(len(suffix)) > int64(len(text)) {
		return false
	}
	return text[(int64(len(text))-int64(len(suffix))):int64(len(text))] == suffix
}
