package main

import "strings"

type AccountSignatureResult struct {
	Value          []byte
	Authentication AuthenticationResult
}

func accountSignatureFailure(status int, message string) AccountSignatureResult {
	var result AccountSignatureResult
	result.Authentication = authenticationFailure(status, message)
	return result
}

func accountSignatureAuthenticate(database *Database, challenges *ChallengeStore, verify VerifySignature, context Context, userID string, publicKeyText string, signatureText string, signatureContext string, method string, path string, signedPayload []byte) AccountSignatureResult {
	userID = strings.ToLower(wireTextTrimSpace(userID))
	if !identityValidUserID(userID) {
		return accountSignatureFailure(400, "invalid user_id_hash")
	}
	pending := challengeOutstanding(challenges, userID)
	if len(pending) == 0 {
		return accountSignatureFailure(400, "missing or expired challenge")
	}
	account := accountKeysPublicKey(database, context, userID)
	if account.Error != nil {
		var result AccountSignatureResult
		result.Authentication = authenticationNativeFailure(account.Error)
		return result
	}
	publicKey := account.Value
	if !account.Found {
		if publicKeyText == "" {
			return accountSignatureFailure(400, "public_key required for first sync")
		}
		field := codecDecodeBinaryField(publicKeyText)
		publicKey = []byte(field.Value)
		if field.Error != "" {
			return accountSignatureFailure(400, "invalid public_key")
		}
		if len(publicKey) != 1312 {
			return accountSignatureFailure(400, "wrong public_key size")
		}
		if encryptedRecordValidateAccountKey(userID, publicKey) !=
			nil {
			return accountSignatureFailure(400, "public_key does not match user_id_hash")
		}
	} else if publicKeyText != "" {
		field := codecDecodeBinaryField(publicKeyText)
		supplied := []byte(field.Value)
		if field.Error != "" || !constantTimeConstantTimeEqual(supplied, publicKey) {
			return accountSignatureFailure(400, "public_key does not match registered user")
		}
	}
	signatureField := codecDecodeBinaryField(signatureText)
	signature := []byte(signatureField.Value)
	if signatureField.Error != "" {
		return accountSignatureFailure(400, "invalid signature")
	}
	if len(signature) != 2420 {
		return accountSignatureFailure(400, "wrong signature size")
	}
	nowUnix := timeUnix(timeNow())
	if signatureContext == "daochi-sync-v1" && nowUnix > 1828655999 {
		return accountSignatureFailure(401, "signature rejected")
	}
	for _, candidate := range pending {
		message := signingCanonicalMessageWithContext(signatureContext, candidate.Nonce, method, path, signedPayload)
		matched := verify(publicKey, []byte(message), signature)
		if !matched && signatureContext == "mesh-sync-v1" && nowUnix <= 1828655999 {
			legacy := signingCanonicalMessageWithContext("daochi-sync-v1", candidate.Nonce, method, path, signedPayload)
			matched = verify(publicKey, []byte(legacy), signature)
		}
		if !matched {
			continue
		}
		if !challengeTake(challenges, candidate.Key) {
			return accountSignatureFailure(400, "missing or expired challenge")
		}
		var result AccountSignatureResult
		result.Value = publicKey
		return result
	}
	return accountSignatureFailure(401, "signature rejected")
}
