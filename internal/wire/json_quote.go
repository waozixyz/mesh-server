package wire

var HEX = "0123456789abcdef"

func jsonQuoteEscape(output *Buffer, point int32) bool {
	if !output.AppendText("\\u") {
		return false
	}
	if !output.AppendOne("0123456789abcdef"[((point >> 12) & 15)]) {
		return false
	}
	if !output.AppendOne("0123456789abcdef"[((point >> 8) & 15)]) {
		return false
	}
	if !output.AppendOne("0123456789abcdef"[((point >> 4) & 15)]) {
		return false
	}
	if !output.AppendOne("0123456789abcdef"[(point & 15)]) {
		return false
	}
	return true
}

func AppendQuotedJSON(output *Buffer, value string, ascii bool) bool {
	if output == nil || output.Count > 9223372036854775805 || int64(len(value)) > (9223372036854775807-output.Count-2)/6 {
		return false
	}
	if !output.AppendOne(uint8(34)) {
		return false
	}
	var at int64 = 0
	for at < int64(len(value)) {
		octet := value[at]
		if octet >= 32 && octet != 34 && octet != 92 && (!ascii || octet < 127) {
			end := jsonBytesJsonQuoteRunEnd(value, at, ascii)
			if !output.AppendText(value[at:end]) {
				return false
			}
			at = end
			continue
		}
		if octet == 34 {
			if !output.AppendText("\\\"") {
				return false
			}
			at++
			continue
		}
		if octet == 92 {
			if !output.AppendText("\\\\") {
				return false
			}
			at++
			continue
		}
		if octet == 10 {
			if !output.AppendText("\\n") {
				return false
			}
			at++
			continue
		}
		if octet == 13 {
			if !output.AppendText("\\r") {
				return false
			}
			at++
			continue
		}
		if octet == 9 {
			if !output.AppendText("\\t") {
				return false
			}
			at++
			continue
		}
		if octet == 8 {
			if !output.AppendText("\\b") {
				return false
			}
			at++
			continue
		}
		if octet == 12 {
			if !output.AppendText("\\f") {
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
			if !output.AppendOne(octet) {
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
	return output.AppendOne(uint8(34))
}
