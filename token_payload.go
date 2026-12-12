package main

type AuthTokenMetadata struct {
	UserID    string
	SessionID string
	IssuedAt  int64
	ExpiresAt int64
	Version   string
}

type AuthTokenMetadataResult struct {
	Value AuthTokenMetadata
	Error string
}

type ParsedInteger struct {
	Value int64
	IsOk  bool
}

type V2Payload struct {
	Bytes [175]uint8
	Count int64
}

func tokenPayloadFormatV2(user_id string, expires_at int64, issued_at int64, session [32]uint8) V2Payload {
	var output V2Payload
	if len(user_id) != 64 {
		return output
	}
	var expiry_buffer [21]uint8
	var issued_buffer [21]uint8
	fields := [4]string{"v2", user_id, tokenPayloadFormatTimestamp(expires_at, expiry_buffer[:21:21]), tokenPayloadFormatTimestamp(issued_at, issued_buffer[:21:21])}
	var offset int64 = 0
	{
		loop_view_8 := fields[:4:4]
		loop_count_8 := int64(len(loop_view_8))
		var loop_cursor_8 int64 = 0
		for loop_cursor_8 < loop_count_8 {
			loop_index_8 := loop_cursor_8
			field := loop_view_8[loop_index_8]
			it_index := loop_index_8
			_ = it_index
			for it_index := int64(0); it_index < int64(len(field)); it_index++ {
				octet := field[it_index]
				output.Bytes[offset] = octet
				offset++
			}
			output.Bytes[offset] = 10
			offset++
			loop_cursor_8++
		}
	}
	alphabet := "0123456789abcdef"
	for _, octet := range session {
		output.Bytes[offset] = alphabet[(octet >> 4)]
		output.Bytes[(offset + 1)] = alphabet[(octet & 15)]
		offset += 2
	}
	output.Bytes[offset] = 10
	output.Count = offset + 1
	return output
}

func tokenPayloadFormatTimestamp(value int64, buffer []byte) string {
	if value == (-9223372036854775807 - 1) {
		return "-9223372036854775808"
	}
	return numberTextFormatInteger(value, buffer)
}

func tokenPayloadParseInteger(text string) ParsedInteger {
	var result ParsedInteger
	if len(text) == 0 {
		return result
	}
	negative := text[0] == 45
	var start int64 = 0
	if negative || text[0] == 43 {
		start = 1
	}
	if start == int64(len(text)) {
		return result
	}
	var limit uint64 = 9223372036854775807
	if negative {
		limit++
	}
	var value uint64 = 0
	for start < int64(len(text)) {
		octet := text[start]
		if octet < 48 || octet > 57 {
			return result
		}
		digit := uint64((octet - 48))
		if value > (limit-digit)/10 {
			return result
		}
		value = (value * 10) + digit
		start++
	}
	value_0 := &result.Value
	var value_1 int64
	if negative && value != 0 {
		value_1 = (0 - int64((value - 1))) - 1
	} else {
		value_1 = int64(value)
	}
	(*value_0) = value_1
	result.IsOk = true
	return result
}

func tokenPayloadParse(payload string) AuthTokenMetadataResult {
	version := wireTextCut(payload, 10)
	user := wireTextCut(version.After, 10)
	expiry := wireTextCut(user.After, 10)
	if !version.Found || !user.Found || !expiry.Found || !identityValidUserID(user.Before) {
		return AuthTokenMetadataResult{Error: "invalid token payload"}
	}
	expires_at := tokenPayloadParseInteger(expiry.Before)
	if version.Before == "v1" {
		if !expires_at.IsOk {
			return AuthTokenMetadataResult{Error: "token expired"}
		}
		return AuthTokenMetadataResult{Value: AuthTokenMetadata{UserID: user.Before, ExpiresAt: expires_at.Value, Version: "v1"}}
	}
	issued := wireTextCut(expiry.After, 10)
	session := wireTextCut(issued.After, 10)
	issued_at := tokenPayloadParseInteger(issued.Before)
	if version.Before != "v2" || !issued.Found || !session.Found || session.After != "" || len(session.Before) != 64 || !binaryCodecIsHex(session.Before) || !expires_at.IsOk || !issued_at.IsOk || issued_at.Value <= 0 {
		return AuthTokenMetadataResult{Error: "invalid token payload"}
	}
	value_5 := AuthTokenMetadata{UserID: user.Before, SessionID: session.Before, IssuedAt: issued_at.Value, ExpiresAt: expires_at.Value, Version: "v2"}
	return AuthTokenMetadataResult{Value: value_5}
}
