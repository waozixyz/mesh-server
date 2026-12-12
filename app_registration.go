package main

import "strings"

type SignedRegistrationResult struct {
	Value SignedAppRegistrationRequest
	Error Error
}

type ManifestEncodingResult struct {
	Value []byte
	Hash  string
	Error Error
}

type ManifestVerificationResult struct {
	Value          []byte
	Hash           string
	Authentication AuthenticationResult
}

type AppDecodeResult struct {
	Value AppRegistration
	Error Error
}

type GrantDecodeResult struct {
	Value AppGrantRequest
	Error Error
}

type SignedGrantDecodeResult struct {
	Value SignedAppGrantRequest
	Body  []byte
	Error Error
}

func appRegistrationNormalizeRegistration(request *AppRegistration) Error {
	request.AppID = strings.TrimSpace(request.AppID)
	request.DisplayName = strings.TrimSpace(request.DisplayName)
	request.Description = strings.TrimSpace(request.Description)
	request.HomepageURL = strings.TrimSpace(request.HomepageURL)
	request.SourceURL = strings.TrimSpace(request.SourceURL)
	request.PublicKey = strings.TrimSpace(request.PublicKey)
	request.Status = strings.TrimSpace(request.Status)
	request.MinClientVersion = strings.TrimSpace(request.MinClientVersion)
	request.CurrentVersion = strings.TrimSpace(request.CurrentVersion)
	request.CompatibilityUntil = strings.TrimSpace(request.CompatibilityUntil)
	if request.Status == "" {
		request.Status = "active"
	}
	if !identityValidNamespace(request.AppID) {
		return errorsNew("invalid app_id")
	}
	if request.DisplayName == "" || len(request.DisplayName) > 80 {
		return errorsNew("invalid display_name")
	}
	if request.Status != "active" && request.Status != "suspended" {
		return errorsNew("invalid status")
	}
	if request.AppSchemaVersion < 0 || request.AppSchemaVersion > 65535 {
		return errorsNew("invalid app_schema_version")
	}
	if request.CompatibilityUntil != "" && !manifestValidDate(request.CompatibilityUntil) {
		return errorsNew("invalid compatibility_until")
	}
	if len(request.Collections) > 64 || len(request.Capabilities) > 64 || len(request.Features) > 128 || len(request.LegacyProtocols) > 64 || len(request.TokenPolicies) > 64 {
		return errorsNew("too many app fields")
	}
	var index int64 = 0
	for index < int64(len(request.Collections)) {
		collection := &(request.Collections[index])
		collection.AppID = request.AppID
		collection.CollectionPrefix = strings.TrimSpace(collection.CollectionPrefix)
		collection.Visibility = strings.TrimSpace(collection.Visibility)
		collection.Description = strings.TrimSpace(collection.Description)
		if collection.SchemaVersion < 0 {
			return errorsNew("invalid schema_version")
		}
		if !scopeValidCollectionPrefix(collection.CollectionPrefix) || !scopeValidAppVisibility(collection.Visibility) || !scopeAppOwnsDeclaredScope(request.AppID, request.Collections[index]) {
			return errorsNew("invalid app collection")
		}
		index++
	}
	index = 0
	for index < int64(len(request.Capabilities)) {
		request.Capabilities[index] = strings.TrimSpace(request.Capabilities[index])
		if !identityValidNamespace(request.Capabilities[index]) {
			return errorsNew("invalid capability")
		}
		index++
	}
	index = 0
	for index < int64(len(request.Features)) {
		feature := &(request.Features[index])
		feature.ID = strings.TrimSpace(feature.ID)
		feature.Description = strings.TrimSpace(feature.Description)
		if !identityValidNamespace(feature.ID) || len(feature.Collections) > 16 {
			return errorsNew("invalid app feature")
		}
		var inner int64 = 0
		for inner < int64(len(feature.Collections)) {
			feature.Collections[inner] = strings.TrimSpace(feature.Collections[inner])
			if !scopeDeclaresCollection(request.Collections, feature.Collections[inner]) {
				return errorsNew("invalid app feature collection")
			}
			inner++
		}
		index++
	}
	index = 0
	for index < int64(len(request.LegacyProtocols)) {
		legacy := &(request.LegacyProtocols[index])
		legacy.Name = strings.TrimSpace(legacy.Name)
		legacy.Status = strings.TrimSpace(legacy.Status)
		legacy.ValidUntil = strings.TrimSpace(legacy.ValidUntil)
		if !identityValidNamespace(legacy.Name) || legacy.Version < 0 || !scopeValidLegacyProtocolStatus(legacy.Status) || !manifestValidDate(legacy.ValidUntil) {
			return errorsNew("invalid legacy protocol")
		}
		index++
	}
	index = 0
	for index < int64(len(request.TokenPolicies)) {
		policy := &(request.TokenPolicies[index])
		policy.AssetID = strings.TrimSpace(policy.AssetID)
		policy.Permission = strings.TrimSpace(policy.Permission)
		policy.Status = manifestDefaultString(strings.TrimSpace(policy.Status), "active")
		if policy.AssetID == "" || !scopeValidTokenPolicyPermission(policy.Permission) || (policy.Status != "active" && policy.Status != "suspended") || policy.LegacyUnsignedUntil < 0 || policy.LegacyUnsignedUntil >
			timeUnix(timeAdd(timeNow(), Duration(31536000000000000))) {
			return errorsNew("invalid token policy")
		}
		index++
	}
	return nil
}

func appRegistrationNormalizeGrant(grant *AppGrantRequest) Error {
	grant.SourceAppID = strings.TrimSpace(grant.SourceAppID)
	grant.TargetAppID = strings.TrimSpace(grant.TargetAppID)
	grant.CollectionPrefix = strings.TrimSpace(grant.CollectionPrefix)
	grant.Permission = strings.TrimSpace(grant.Permission)
	if grant.Permission == "" {
		grant.Permission = "read"
	}
	if !appGrantRulesValid(grant.SourceAppID, grant.TargetAppID, grant.CollectionPrefix, grant.Permission) {
		return errorsNew("invalid app grant")
	}
	return nil
}

func appRegistrationDecode(body []byte) AppDecodeResult {
	var result AppDecodeResult
	if jsonUnmarshal(body, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	result.Error = appRegistrationNormalizeRegistration(&result.Value)
	return result
}

func appRegistrationDecodeGrant(body []byte) GrantDecodeResult {
	var result GrantDecodeResult
	if jsonUnmarshal(body, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	result.Error = appRegistrationNormalizeGrant(&result.Value)
	return result
}

func appRegistrationDecodeSignedGrant(body []byte) SignedGrantDecodeResult {
	var result SignedGrantDecodeResult
	if jsonUnmarshal(body, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	transactionNormalize(&result.Value.Tx)
	result.Error = appRegistrationNormalizeGrant(&result.Value.Grant)
	if result.Error == nil {
		result.Body = body
	}
	return result
}

func appRegistrationDecodeSigned(body []byte) SignedRegistrationResult {
	var result SignedRegistrationResult
	if jsonUnmarshal(body, &result.Value) !=
		nil {
		result.Error = errorsNew("invalid json")
		return result
	}
	manifestNormalize(&result.Value.Manifest)
	result.Value.ManifestSignature = strings.TrimSpace(result.Value.ManifestSignature)
	result.Value.ApprovalSignature = strings.TrimSpace(result.Value.ApprovalSignature)
	problem := manifestValidate(result.Value.Manifest,
		timeUnix(timeNow()))
	if problem != "" {
		result.Error = errorsNew(problem)
	}
	return result
}

func appRegistrationVerify(request SignedAppRegistrationRequest, nodeKey Ed25519PublicKey) ManifestVerificationResult {
	var result ManifestVerificationResult
	rawNodeKey := []byte(nodeKey)
	if len(rawNodeKey) != 32 {
		result.Authentication = authenticationFailure(403, "node registry approval unavailable")
		return result
	}
	encoded := jsonMarshal(request.Manifest)
	if encoded.Error != nil {
		result.Authentication = authenticationNativeFailure(encoded.Error)
		return result
	}
	hash := signingSHA256Hex(encoded.Value)
	decoded := codecDecodeBinaryField(request.ManifestSignature)
	signature := []byte(decoded.Value)
	if decoded.Error != "" || len(signature) != 64 {
		result.Authentication = authenticationFailure(400, "invalid manifest signature")
		return result
	}
	nowUnix := timeUnix(timeNow())
	parts := []string{"mesh-app-manifest-v1", string(encoded.Value)}
	message := []byte(strings.Join(parts, "\n"))
	if !manifestSignedByActiveKey(request.Manifest, message, signature, nowUnix) {
		legacyParts := []string{"daochi-app-manifest-v1", string(encoded.Value)}
		if nowUnix > 1826928000 || !manifestSignedByActiveKey(request.Manifest, []byte(strings.Join(legacyParts, "\n")), signature, nowUnix) {
			result.Authentication = authenticationFailure(401, "manifest signature rejected")
			return result
		}
	}
	decoded = codecDecodeBinaryField(request.ApprovalSignature)
	signature = []byte(decoded.Value)
	if decoded.Error != "" || len(signature) != 64 {
		result.Authentication = authenticationFailure(400, "invalid approval signature")
		return result
	}
	approval := []byte(signingAppApprovalMessage("mesh-app-approval-v1", request.Manifest.AppID, hash))
	if !ed25519Verify(nodeKey, approval, signature) && (nowUnix > 1826928000 || !ed25519Verify(nodeKey, []byte(signingAppApprovalMessage("daochi-app-approval-v1", request.Manifest.AppID, hash)), signature)) {
		result.Authentication = authenticationFailure(401, "node approval rejected")
		return result
	}
	result.Value = encoded.Value
	result.Hash = hash
	return result
}

func appRegistrationEncode(value AppManifest) ManifestEncodingResult {
	var result ManifestEncodingResult
	encoded := jsonMarshal(value)
	result.Error = encoded.Error
	if encoded.Error != nil {
		return result
	}
	result.Value = encoded.Value
	result.Hash = signingSHA256Hex(encoded.Value)
	return result
}

func appRegistrationPrepare(value AppManifest) ManifestEncodingResult {
	manifestNormalize(&value)
	problem := manifestValidate(value,
		timeUnix(timeNow()))
	if problem != "" {
		var result ManifestEncodingResult
		result.Error = errorsNew(problem)
		return result
	}
	return appRegistrationEncode(value)
}

func appRegistrationPolicyString(value TokenPolicy) string {
	parts := []string{value.AssetID, value.Permission}
	return strings.Join(parts, ":")
}
