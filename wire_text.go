package main

type wireTextCutResult struct {
	Before string
	After  string
	Found  bool
}

type TokenEqual func(string, string) bool

func wireTextWhitespaceWidth(input string, at int64) int64 {
	octet := input[at]
	if octet < 128 {
		if octet == 32 || (octet >= 9 && octet <= 13) {
			return 1
		}
		return 0
	}
	end := at + 4
	if end > int64(len(input)) {
		end = int64(len(input))
	}
	decoded := utf8Decode(input[at:end], 0)
	point := decoded.Value
	if point == 133 || point == 160 || point == 5760 || (point >= 8192 && point <= 8202) || point == 8232 || point == 8233 || point == 8239 || point == 8287 || point == 12288 {
		return int64(decoded.After)
	}
	return 0
}

func wireTextTrimPrefix(input string, prefix string) string {
	if textToolsTextHasPrefix(input, prefix) {
		return input[int64(len(prefix)):]
	}
	return input
}

func wireTextCut(value string, separator uint8) wireTextCutResult {
	var index int64 = 0
	for index < int64(len(value)) {
		if value[index] == separator {
			return wireTextCutResult{Before: value[:index], After: value[(index + 1):], Found: true}
		}
		index++
	}
	return wireTextCutResult{Before: value}
}

func wireTextContainsToken(header string, token string, equal TokenEqual) bool {
	remaining := header
	for {
		part := wireTextCut(remaining, 44)
		if equal(wireTextTrimSpace(part.Before), token) {
			return true
		}
		if !part.Found {
			return false
		}
		remaining = part.After
	}
}

func wireTextTrimSpace(input string) string {
	var start int64 = 0
	for start < int64(len(input)) {
		width := wireTextWhitespaceWidth(input, start)
		if width == 0 {
			break
		}
		start += width
	}
	end := int64(len(input))
	for end > start {
		last := end - 1
		for last > start && end-last < 4 && input[last] >= 128 && input[last] <= 191 {
			last--
		}
		if wireTextWhitespaceWidth(input[:end], last) != end-last {
			break
		}
		end = last
	}
	return input[start:end]
}

func wireTextMatchesToken(input string, lower string) bool {
	var at int64 = 0
	for it_index := int64(0); it_index < int64(len(lower)); it_index++ {
		expected := lower[it_index]
		if at == int64(len(input)) {
			return false
		}
		octet := input[at]
		if octet >= 65 && octet <= 90 {
			octet += 32
		}
		if octet == expected {
			at++
		} else if expected == 115 && int64(len(input))-at >= 2 && input[at:(at+2)] == "ſ" {
			at += 2
		} else if expected == 107 && int64(len(input))-at >= 3 && input[at:(at+3)] == "K" {
			at += 3
		} else {
			return false
		}
	}
	return at == int64(len(input))
}
