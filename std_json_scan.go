package main

type JsonSpan struct {
	Start int32
	End   int32
	After int32
	Valid bool
}

type JsonNumber struct {
	Value float64
	After int32
	Valid bool
}

type JsonRange struct {
	Start int32
	End   int32
}

type JsonText struct {
	Value byteBuffer
	Valid bool
}

func jsonScanSpace(text string, at int32) int32 {
	cursor := at
	for cursor >= 0 && cursor < int32(int64(len(text))) {
		ch := text[cursor]
		if ch != 32 && ch != 9 && ch != 10 && ch != 13 {
			break
		}
		cursor = cursor + 1
	}
	return cursor
}

func jsonScanDigit(ch uint8) bool {
	return ch >= 48 && ch <= 57
}

func jsonScanHex(ch uint8) bool {
	return jsonScanDigit(ch) || (ch >= 65 && ch <= 70) || (ch >= 97 && ch <= 102)
}

func jsonScanReadString(text string, at int32) JsonSpan {
	var result JsonSpan
	if len(text) > 2147483647 || at < 0 || at >= int32(int64(len(text))) || text[at] != 34 {
		return result
	}
	result.Start = at + 1
	cursor := int32(jsonBytesJsonStringRunEnd(text, int64(result.Start)))
	for cursor < int32(int64(len(text))) {
		ch := text[cursor]
		if ch == 34 {
			result.End = cursor
			result.After = cursor + 1
			result.Valid = true
			return result
		}
		if ch < 32 {
			return result
		}
		if ch == 92 {
			cursor = cursor + 1
			if cursor >= int32(int64(len(text))) {
				return result
			}
			escaped := text[cursor]
			if escaped == 117 {
				var index int32 = 0
				for index < 4 {
					cursor = cursor + 1
					if cursor >= int32(int64(len(text))) || !jsonScanHex(text[cursor]) {
						return result
					}
					index = index + 1
				}
			} else {
				if escaped != 34 && escaped != 92 && escaped != 47 && escaped != 98 && escaped != 102 && escaped != 110 && escaped != 114 && escaped != 116 {
					return result
				}
			}
		}
		cursor = int32(jsonBytesJsonStringRunEnd(text, int64(cursor)+1))
	}
	return result
}

func jsonScanHexValue(ch uint8) int32 {
	if ch >= 48 && ch <= 57 {
		return int32(ch) - 48
	}
	if ch >= 97 && ch <= 102 {
		return int32(ch) - 87
	}
	if ch >= 65 && ch <= 70 {
		return int32(ch) - 55
	}
	return -1
}

func jsonScanReadHex4(text string, at int32, end int32) int32 {
	if at < 0 || at > end-4 {
		return -1
	}
	var value int32 = 0
	var index int32 = 0
	for index < 4 {
		digit := jsonScanHexValue(text[(at + index)])
		if digit < 0 {
			return -1
		}
		value = (value * 16) + digit
		index = index + 1
	}
	return value
}

func jsonScanAppendUtf8(output []byte, length int32, codepoint int32) int32 {
	var size int32 = 1
	if codepoint >= 128 {
		size = 2
	}
	if codepoint >= 2048 {
		size = 3
	}
	if codepoint >= 65536 {
		size = 4
	}
	if length < 0 || (length+size)+1 > int32(int64(len(output))) {
		return -1
	}
	switch size {
	case 1:
		output[length] = uint8(codepoint)
	case 2:
		output[length] = uint8((192 + (codepoint / 64)))
		output[(length + 1)] = uint8((128 + (codepoint % 64)))
	case 3:
		output[length] = uint8((224 + (codepoint / 4096)))
		output[(length + 1)] = uint8((128 + ((codepoint / 64) % 64)))
		output[(length + 2)] = uint8((128 + (codepoint % 64)))
	default:
		output[length] = uint8((240 + (codepoint / 262144)))
		output[(length + 1)] = uint8((128 + ((codepoint / 4096) % 64)))
		output[(length + 2)] = uint8((128 + ((codepoint / 64) % 64)))
		output[(length + 3)] = uint8((128 + (codepoint % 64)))
	}
	return length + size
}

func jsonScanReadStringText(text string, at int32, output []byte) int32 {
	if len(output) == 0 {
		return -1
	}
	output[0] = 0
	end := int32(int64(len(text)))
	if at < 0 || at >= end || text[at] != 34 {
		return -1
	}
	var length int32 = 0
	cursor := at + 1
	for cursor < end && length >= 0 {
		ch := text[cursor]
		if ch == 34 {
			output[length] = 0
			return length
		}
		if ch < 32 {
			break
		}
		var codepoint int32
		if ch == 92 {
			if cursor+1 >= end {
				break
			}
			escaped := text[(cursor + 1)]
			if escaped != 34 && escaped != 92 && escaped != 47 && escaped != 98 && escaped != 102 && escaped != 110 && escaped != 114 && escaped != 116 && escaped != 117 {
				break
			}
			cursor = cursor + 2
			codepoint = int32(escaped)
			if escaped == 98 {
				codepoint = 8
			}
			if escaped == 102 {
				codepoint = 12
			}
			if escaped == 110 {
				codepoint = 10
			}
			if escaped == 114 {
				codepoint = 13
			}
			if escaped == 116 {
				codepoint = 9
			}
			if escaped == 117 {
				codepoint = jsonScanReadHex4(text, cursor, end)
				if codepoint < 0 {
					break
				}
				cursor = cursor + 4
				if codepoint >= 55296 && codepoint <= 56319 && cursor+6 <= end && text[cursor] == 92 && text[(cursor+1)] == 117 {
					low := jsonScanReadHex4(text, cursor+2, end)
					if low >= 56320 && low <= 57343 {
						codepoint = (65536 + ((codepoint - 55296) * 1024)) + (low - 56320)
						cursor = cursor + 6
					}
				}
				if codepoint >= 55296 && codepoint <= 57343 {
					codepoint = 65533
				}
			}
			length = jsonScanAppendUtf8(output, length, codepoint)
		} else {
			start := cursor
			for cursor < end {
				octet := text[cursor]
				if octet == 34 || octet == 92 || octet < 32 {
					break
				}
				cursor++
			}
			size := cursor - start
			if size >= int32(int64(len(output)))-length {
				length = -1
			} else {
				{
					var range_first_78 int32 = 0
					range_last_78 := size - 1
					i := range_first_78
					for i <= range_last_78 {
						output[(length + i)] = text[(start + i)]
						if i == range_last_78 {
							break
						}
						i++
					}
				}
				length += size
			}
		}
	}
	output[0] = 0
	return -1
}

func jsonScanReadNumber(text string, at int32) JsonNumber {
	var result JsonNumber
	cursor := at
	if cursor < 0 || cursor >= int32(int64(len(text))) {
		return result
	}
	negative := false
	if text[cursor] == 45 {
		negative = true
		cursor = cursor + 1
		if cursor >= int32(int64(len(text))) {
			return result
		}
	}
	if text[cursor] == 48 {
		cursor = cursor + 1
		if cursor < int32(int64(len(text))) && jsonScanDigit(text[cursor]) {
			return result
		}
	} else {
		if text[cursor] < 49 || text[cursor] > 57 {
			return result
		}
		for cursor < int32(len(text)) && jsonScanDigit(text[cursor]) {
			result.Value = (result.Value * 10.0) + float64((text[cursor] - 48))
			cursor = cursor + 1
		}
	}
	if cursor < int32(int64(len(text))) && text[cursor] == 46 {
		cursor = cursor + 1
		if cursor >= int32(int64(len(text))) || !jsonScanDigit(text[cursor]) {
			return result
		}
		scale := 0.1
		for cursor < int32(len(text)) && jsonScanDigit(text[cursor]) {
			result.Value = result.Value + (float64((text[cursor] - 48)) * scale)
			scale = scale * 0.1
			cursor = cursor + 1
		}
	}
	if cursor < int32(int64(len(text))) && (text[cursor] == 101 || text[cursor] == 69) {
		cursor = cursor + 1
		exponent_negative := false
		if cursor < int32(int64(len(text))) && (text[cursor] == 45 || text[cursor] == 43) {
			exponent_negative = text[cursor] == 45
			cursor = cursor + 1
		}
		if cursor >= int32(int64(len(text))) || !jsonScanDigit(text[cursor]) {
			return result
		}
		var exponent int32 = 0
		for cursor < int32(len(text)) && jsonScanDigit(text[cursor]) {
			if exponent > 30 {
				return result
			}
			exponent = (exponent * 10) + int32((text[cursor] - 48))
			if exponent > 308 {
				return result
			}
			cursor = cursor + 1
		}
		for exponent > 0 {
			if exponent_negative {
				result.Value = result.Value / 10.0
			} else {
				result.Value = result.Value * 10.0
			}
			exponent = exponent - 1
		}
	}
	if result.Value > 1.7976931348623157e308 {
		return result
	}
	if negative {
		result.Value = -result.Value
	}
	result.After = cursor
	result.Valid = true
	return result
}

func jsonScanMatchLiteral(text string, at int32, literal string) bool {
	if at < 0 || int32(int64(len(literal))) > int32(int64(len(text)))-at {
		return false
	}
	var index int32 = 0
	for index < int32(int64(len(literal))) {
		if text[(at+index)] != literal[index] {
			return false
		}
		index = index + 1
	}
	return true
}

func jsonScanValueEnd(text string, at int32, depth int32) int32 {
	cursor := jsonScanSpace(text, at)
	if depth > 64 || cursor < 0 || cursor >= int32(int64(len(text))) {
		return -1
	}
	ch := text[cursor]
	if ch == 34 {
		span := jsonScanReadString(text, cursor)
		if span.Valid {
			return span.After
		}
		return -1
	}
	if ch == 123 || ch == 91 {
		object := ch == 123
		var closeFunc uint8 = 93
		if object {
			closeFunc = 125
		}
		cursor = jsonScanSpace(text, cursor+1)
		if cursor < int32(int64(len(text))) && text[cursor] == closeFunc {
			return cursor + 1
		}
		for cursor < int32(int64(len(text))) {
			if object {
				key := jsonScanReadString(text, cursor)
				if !key.Valid {
					return -1
				}
				cursor = jsonScanSpace(text, key.After)
				if cursor >= int32(int64(len(text))) || text[cursor] != 58 {
					return -1
				}
				cursor = cursor + 1
			}
			cursor = jsonScanValueEnd(text, cursor, depth+1)
			if cursor < 0 {
				return -1
			}
			cursor = jsonScanSpace(text, cursor)
			if cursor >= int32(int64(len(text))) {
				return -1
			}
			if text[cursor] == closeFunc {
				return cursor + 1
			}
			if text[cursor] != 44 {
				return -1
			}
			cursor = jsonScanSpace(text, cursor+1)
		}
		return -1
	}
	if jsonScanMatchLiteral(text, cursor, "true") {
		return cursor + 4
	}
	if jsonScanMatchLiteral(text, cursor, "false") {
		return cursor + 5
	}
	if jsonScanMatchLiteral(text, cursor, "null") {
		return cursor + 4
	}
	number := jsonScanReadNumber(text, cursor)
	if number.Valid {
		return number.After
	}
	return -1
}
