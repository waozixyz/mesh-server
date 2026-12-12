package main

import "unsafe"

var HEX = "0123456789abcdef"

func jsonQuoteEscape(output *byteBuffer, point int32) bool {
	if !output.appendText("\\u") {
		return false
	}
	if !output.appendOne("0123456789abcdef"[((point >> 12) & 15)]) {
		return false
	}
	if !output.appendOne("0123456789abcdef"[((point >> 8) & 15)]) {
		return false
	}
	if !output.appendOne("0123456789abcdef"[((point >> 4) & 15)]) {
		return false
	}
	if !output.appendOne("0123456789abcdef"[(point & 15)]) {
		return false
	}
	return true
}

func jsonQuoteJsonQuoteInto(output *byteBuffer, value string, ascii bool) bool {
	value_2 := output == nil || output.Count > 9223372036854775805 || int64(len(value)) > ((9223372036854775807-output.Count)-2)/6
	if !value_2 {
		var value_4 = (output.Count + 2) + int64(len(value))
		value_5 := false
		value_5 = func() (ok bool) {
			defer func() {
				if recover() != nil {
					ok = false
				}
			}()
			if value_4 < 0 {
				return false
			}
			if value_4 > output.Capacity {
				var value_3 uint8
				if uint64(value_4) > uint64(^uint(0)>>1) {
					return false
				}
				if unsafe.Sizeof(value_3) != 0 && uint64(value_4) > uint64(^uint(0)>>1)/uint64(unsafe.Sizeof(value_3)) {
					return false
				}
				if value_4 > output.Capacity {
					value_8 := output.Capacity
					if value_8 < 1 {
						value_8 = 8
					}
					for value_8 < value_4 {
						if value_8 > 4611686018427387903 {
							value_8 = value_4
							break
						}
						value_8 *= 2
					}
					value_6 := make([]byte, output.Count, value_8)
					copy(value_6, output.Data[:output.Count])
					output.Data = value_6
					output.Capacity = value_8
				}
			}
			return true
		}()
		value_2 = !value_5
	}
	if value_2 {
		return false
	}
	if !output.appendOne(uint8(34)) {
		return false
	}
	var at int64 = 0
	for at < int64(len(value)) {
		octet := value[at]
		if octet >= 32 && octet != 34 && octet != 92 && (!ascii || octet < 127) {
			end := jsonBytesJsonQuoteRunEnd(value, at, ascii)
			if !output.appendText(value[at:end]) {
				return false
			}
			at = end
			continue
		}
		if octet == 34 {
			if !output.appendText("\\\"") {
				return false
			}
			at++
			continue
		}
		if octet == 92 {
			if !output.appendText("\\\\") {
				return false
			}
			at++
			continue
		}
		if octet == 10 {
			if !output.appendText("\\n") {
				return false
			}
			at++
			continue
		}
		if octet == 13 {
			if !output.appendText("\\r") {
				return false
			}
			at++
			continue
		}
		if octet == 9 {
			if !output.appendText("\\t") {
				return false
			}
			at++
			continue
		}
		if octet == 8 {
			if !output.appendText("\\b") {
				return false
			}
			at++
			continue
		}
		if octet == 12 {
			if !output.appendText("\\f") {
				return false
			}
			at++
			continue
		}
		if octet < 32 || (ascii && octet == 127) {
			if !jsonQuoteEscape(output, int32(octet)) {
				return false
			}
			at++
			continue
		}
		if octet < 128 || !ascii {
			if !output.appendOne(octet) {
				return false
			}
			at++
			continue
		}
		point := int32(octet)
		var length int64 = 1
		if octet >= 240 && at+3 < int64(len(value)) {
			point = (((int32(octet) & 7) << 18) | ((int32(value[(at+1)]) & 63) << 12)) | ((int32(value[(at+2)]) & 63) << 6) |
				(int32(value[(at+3)]) & 63)
			length = 4
		} else if octet >= 224 && at+2 < int64(len(value)) {
			point = (((int32(octet) & 15) << 12) | ((int32(value[(at+1)]) & 63) << 6)) | (int32(value[(at+2)]) & 63)
			length = 3
		} else if octet >= 192 && at+1 < int64(len(value)) {
			point = ((int32(octet) & 31) << 6) | (int32(value[(at+1)]) & 63)
			length = 2
		}
		if point >= 65536 {
			point -= 65536
			if !jsonQuoteEscape(output, 55296+(point>>10)) {
				return false
			}
			if !jsonQuoteEscape(output, 56320+(point&1023)) {
				return false
			}
		} else {
			if !jsonQuoteEscape(output, point) {
				return false
			}
		}
		at += length
	}
	return output.appendOne(uint8(34))
}
