package authn

import "mesh/internal/wire"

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

func tokenPayloadFormatV2(userId string, expiresAt int64, issuedAt int64, session [32]uint8) V2Payload {
	var output V2Payload
	if len(userId) != 64 {
		return output
	}
	var expiryBuffer [21]uint8
	var issuedBuffer [21]uint8
	fields := [4]string{"v2", userId, tokenPayloadFormatTimestamp(expiresAt, expiryBuffer[:21:21]), tokenPayloadFormatTimestamp(issuedAt, issuedBuffer[:21:21])}
	var offset int64 = 0
	for _, field := range fields[:4:4] {
		for index := int64(0); index < int64(len(field)); index++ {
			octet := field[index]
			output.Bytes[offset] = octet
			offset++
		}
		output.Bytes[offset] = 10
		offset++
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
	return wire.FormatInteger(value, buffer)
}

func TokenPayloadParseInteger(text string) ParsedInteger {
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
	destination := &result.Value
	var signedValue int64
	if negative && value != 0 {
		signedValue = (0 - int64((value - 1))) - 1
	} else {
		signedValue = int64(value)
	}
	(*destination) = signedValue
	result.IsOk = true
	return result
}

func tokenPayloadParse(payload string) AuthTokenMetadataResult {
	version := wire.Cut(payload, 10)
	user := wire.Cut(version.After, 10)
	expiry := wire.Cut(user.After, 10)
	if !version.Found || !user.Found || !expiry.Found || !wire.ValidUserID(user.Before) {
		return AuthTokenMetadataResult{Error: "invalid token payload"}
	}
	expiresAt := TokenPayloadParseInteger(expiry.Before)
	if version.Before == "v1" {
		if !expiresAt.IsOk {
			return AuthTokenMetadataResult{Error: "token expired"}
		}
		return AuthTokenMetadataResult{Value: AuthTokenMetadata{UserID: user.Before, ExpiresAt: expiresAt.Value, Version: "v1"}}
	}
	issued := wire.Cut(expiry.After, 10)
	session := wire.Cut(issued.After, 10)
	issuedAt := TokenPayloadParseInteger(issued.Before)
	if version.Before != "v2" || !issued.Found || !session.Found || session.After != "" || len(session.Before) != 64 || !wire.BinaryCodecIsHex(session.Before) || !expiresAt.IsOk || !issuedAt.IsOk || issuedAt.Value <= 0 {
		return AuthTokenMetadataResult{Error: "invalid token payload"}
	}
	metadata := AuthTokenMetadata{UserID: user.Before, SessionID: session.Before, IssuedAt: issuedAt.Value, ExpiresAt: expiresAt.Value, Version: "v2"}
	return AuthTokenMetadataResult{Value: metadata}
}
