package wire

type stdUtf8Decoded struct {
	Value uint32
	After int32
	Valid bool
}

type CopyResult struct {
	Count    int64
	Complete bool
}

func utf8Continuation(octet uint8) bool {
	return octet >= 128 && octet <= 191
}

func utf8Decode(text string, at int32) stdUtf8Decoded {
	var result stdUtf8Decoded
	if at < 0 {
		return result
	}
	if at >= int32(int64(len(text))) {
		result.After = int32(int64(len(text)))
		return result
	}
	first := text[at]
	result.After = at + 1
	if first < 128 {
		result.Value = uint32(first)
		result.Valid = true
		return result
	}
	result.Value = 65533
	var count int32 = 0
	var codepoint uint32 = 0
	var minimum uint32 = 0
	if first >= 194 && first <= 223 {
		count = 1
		codepoint = uint32((first & 31))
		minimum = 128
	} else if first >= 224 && first <= 239 {
		count = 2
		codepoint = uint32((first & 15))
		minimum = 2048
	} else if first >= 240 && first <= 244 {
		count = 3
		codepoint = uint32((first & 7))
		minimum = 65536
	}
	if count == 0 || at+count >= int32(int64(len(text))) {
		return result
	}
	var index int32 = 1
	for index <= count {
		part := text[(at + index)]
		if !utf8Continuation(part) {
			return result
		}
		codepoint = (codepoint << 6) | uint32((part & 63))
		index++
	}
	if codepoint < minimum || codepoint > 1114111 || (codepoint >= 55296 && codepoint <= 57343) {
		return result
	}
	result.Value = codepoint
	result.After = (at + count) + 1
	result.Valid = true
	return result
}
