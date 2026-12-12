package main

type AuthTokenResult struct {
	Value string
	Error string
}

func tokenParseInteger(text string) ParsedInteger {
	return tokenPayloadParseInteger(text)
}

func tokenIssueAuthToken(secret []byte, userID string, expiresAt int64) AuthTokenResult {
	var result AuthTokenResult
	if len(secret) == 0 || !identityValidUserID(userID) {
		result.Error = "invalid token input"
		return result
	}
	var sessionBytes [32]uint8
	filled := randomFill(sessionBytes[:32:32])
	if filled.Error != nil {
		result.Error = "secure session allocation failed"
		return result
	}
	formatted := tokenPayloadFormatV2(userID, expiresAt, timeUnix(timeNow()), sessionBytes)
	if formatted.Count == 0 {
		result.Error = "invalid token input"
		return result
	}
	var value_6 = formatted.Count
	signed := tokenWireSign(secret, string(formatted.Bytes[0:value_6:value_6]), tokenHmacCompute)
	if signed.Error != "" {
		return AuthTokenResult{Error: signed.Error}
	}
	bytes := signed.Value
	value_11 := &result.Value
	value_12 := string(bytes.Data[:bytes.Count])
	(*value_11) = value_12
	return result

}

func tokenVerifyAuthToken(secret []byte, token string, now int64) AuthTokenResult {
	var result AuthTokenResult
	metadata := tokenInspectAuthToken(secret, token)
	if metadata.Error != "" {
		result.Error = metadata.Error
		return result
	}
	if now > metadata.Value.ExpiresAt {
		result.Error = "token expired"
		return result
	}
	result.Value = metadata.Value.UserID
	return result
}

func tokenInspectAuthToken(secret []byte, token string) AuthTokenMetadataResult {
	payload := tokenWireVerify(secret, token, tokenHmacCompute)
	if payload.Error != "" {
		return AuthTokenMetadataResult{Error: payload.Error}
	}
	bytes := payload.Value
	value_3 := string(bytes.Data[:bytes.Count])
	return tokenPayloadParse(value_3)

}
