package main

type IssuerResult struct {
	Value PrivateKey
	Error Error
}

type TokenAuthorizationResult struct {
	Value          SignedTxEnvelope
	Signed         bool
	Authentication AuthenticationResult
}

func tokenPolicyIssuerStatus(configuration Config) string {
	if len(configuration.WaoziIssuerPrivateKey) == 64 {
		return "ok"
	}
	if len(configuration.WaoziIssuerPublicKey) == 32 {
		return "read_only"
	}
	return "disabled"
}

func tokenPolicyIssuer(configuration Config, unavailable Error) IssuerResult {
	var result IssuerResult
	if len(configuration.WaoziIssuerPrivateKey) != 64 {
		result.Error = unavailable
		return result
	}
	result.Value = configuration.WaoziIssuerPrivateKey
	return result
}

func tokenPolicyHasMoneroProduct(products map[string]TokenProduct) bool {
	var value_0 = products
	var value_1 = make([]string, 0, len(value_0))
	for value_2 := range value_0 {
		value_1 = append(value_1, value_2)
	}
	keys := value_1
	for _, key := range keys {
		product := products[key]
		if product.TokenUnits > 0 && product.MoneroAtomicAmount > 0 {
			return true
		}
	}
	return false
}

func tokenPolicyShortHash(value string) string {
	value_0 := signingSHA256Hex([]byte(value))
	return value_0[0:16]
}

func tokenPolicyAuthorize(database *Database, context Context, request *Request, body []byte, accountID string, appID string, assetID string, permission string, verify VerifySignature, replayError Error) TokenAuthorizationResult {
	var result TokenAuthorizationResult
	hasSignature := wireTextTrimSpace(wireHeadersValue(httpHeaders(request), "X-Mesh-Tx")) != ""
	if hasSignature {
		header := signedTxReadHeader(request)
		result.Authentication = header.Authentication
		if result.Authentication.Error != nil || result.Authentication.Status != 0 {
			return result
		}
		result.Authentication = signedTxVerifyRequest(database, context, request, body, header.Value, accountID, appID, verify, replayError, permission != "spend")
		if result.Authentication.Error != nil || result.Authentication.Status != 0 {
			return result
		}
		result.Value = header.Value
	}
	result.Signed = hasSignature
	if !scopeValidTokenPolicyPermission(permission) {
		result.Authentication = authenticationFailure(400, "invalid token permission")
		return result
	}
	policyExists := appStoreHasPolicy(database, context, appID)
	if policyExists.Error != nil {
		result.Authentication = authenticationNativeFailure(policyExists.Error)
		return result
	}
	if !policyExists.Value {
		return result
	}
	permissionResult := appStorePermission(database, context, appID, assetID, permission)
	if permissionResult.Error != nil {
		result.Authentication = authenticationNativeFailure(permissionResult.Error)
		return result
	}
	if !permissionResult.Found {
		result.Authentication = authenticationFailure(403, "app token permission denied")
		return result
	}
	if !hasSignature && (permissionResult.Value.LegacyUnsignedUntil == 0 || timeUnix(timeNow()) > permissionResult.Value.LegacyUnsignedUntil) {
		result.Authentication = authenticationFailure(401, "signed transaction required")
	}
	return result
}
