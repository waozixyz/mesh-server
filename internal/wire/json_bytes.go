package wire

func jsonBytesBlocks(bytes string, count int64, ascii bool) int64 {
	var at int64 = 0
	quote := ziSplatU8x16(uint8(34))
	slash := ziSplatU8x16(uint8(92))
	control := ziSplatU8x16(uint8(32))
	for count-at >= 16 {
		value := ziLoadStringU8x16(bytes, int64(at))
		special := ziOrU8x16(ziOrU8x16(ziEqU8x16(value, quote), ziEqU8x16(value, slash)), ziLtU8x16(value, control))
		if ascii {
			special = ziOrU8x16(special, ziNotU8x16(ziLtU8x16(value, ziSplatU8x16(uint8(127)))))
		}
		if !ziAllZeroU8x16(special) {
			break
		}
		at += 16
	}
	return at
}

func jsonBytesJsonStringRunEnd(text string, start int64) int64 {
	if start < 0 || start >= int64(len(text)) {
		return start
	}
	at := start
	if int64(len(text))-at >= 16 {
		at = at + jsonBytesBlocks(text[at:], int64(len(text))-at, false)
	}
	for at < int64(len(text)) {
		octet := text[at]
		if octet < 32 || octet == 34 || octet == 92 {
			break
		}
		at++
	}
	return at
}

func jsonBytesJsonQuoteRunEnd(text string, start int64, ascii bool) int64 {
	if !ascii {
		return jsonBytesJsonStringRunEnd(text, start)
	}
	if start < 0 || start >= int64(len(text)) {
		return start
	}
	at := start
	if int64(len(text))-at >= 16 {
		at = at + jsonBytesBlocks(text[at:], int64(len(text))-at, true)
	}
	for at < int64(len(text)) {
		octet := text[at]
		if octet < 32 || octet >= 127 || octet == 34 || octet == 92 {
			break
		}
		at++
	}
	return at
}
