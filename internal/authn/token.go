// Package authn authenticates accounts and devices using challenges, device keys
// and bearer tokens.
package authn

import (
	"time"

	"mesh/internal/signing"
	"mesh/internal/wire"
)

type AuthTokenResult struct {
	Value string
	Error string
}

func TokenParseInteger(text string) ParsedInteger {
	return TokenPayloadParseInteger(text)
}

func TokenIssueAuthToken(secret []byte, userID string, expiresAt int64) AuthTokenResult {
	var result AuthTokenResult
	if len(secret) == 0 || !wire.ValidUserID(userID) {
		result.Error = "invalid token input"
		return result
	}
	var sessionBytes [32]uint8
	filled := signing.RandomFill(sessionBytes[:32:32])
	if filled.Error != nil {
		result.Error = "secure session allocation failed"
		return result
	}
	formatted := tokenPayloadFormatV2(userID, expiresAt, time.Now().Unix(), sessionBytes)
	if formatted.Count == 0 {
		result.Error = "invalid token input"
		return result
	}
	var length = formatted.Count
	signed := signToken(secret, string(formatted.Bytes[0:length:length]), tokenHmacCompute)
	if signed.Error != "" {
		return AuthTokenResult{Error: signed.Error}
	}
	bytes := signed.Value
	result.Value = string(bytes.Data[:bytes.Count])
	return result
}

func TokenVerifyAuthToken(secret []byte, token string, now int64) AuthTokenResult {
	var result AuthTokenResult
	metadata := TokenInspectAuthToken(secret, token)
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

func TokenInspectAuthToken(secret []byte, token string) AuthTokenMetadataResult {
	payload := tokenWireVerify(secret, token, tokenHmacCompute)
	if payload.Error != "" {
		return AuthTokenMetadataResult{Error: payload.Error}
	}
	bytes := payload.Value
	return tokenPayloadParse(string(bytes.Data[:bytes.Count]))
}
