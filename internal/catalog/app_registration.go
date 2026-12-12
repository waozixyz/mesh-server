package catalog

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

type SignedRegistrationResult struct {
	Value SignedAppRegistrationRequest
	Error error
}

type ManifestEncodingResult struct {
	Value []byte
	Hash  string
	Error error
}

type ManifestVerificationResult struct {
	Value          []byte
	Hash           string
	Authentication authn.AuthenticationResult
}

type AppDecodeResult struct {
	Value AppRegistration
	Error error
}

type GrantDecodeResult struct {
	Value protocol.AppGrantRequest
	Error error
}

type SignedGrantDecodeResult struct {
	Value protocol.SignedAppGrantRequest
	Body  []byte
	Error error
}

func normalizeRegistration(request *AppRegistration) error {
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
	if !wire.ValidNamespace(request.AppID) {
		return errors.New("invalid app_id")
	}
	if request.DisplayName == "" || len(request.DisplayName) > 80 {
		return errors.New("invalid display_name")
	}
	if request.Status != "active" && request.Status != "suspended" {
		return errors.New("invalid status")
	}
	if request.AppSchemaVersion < 0 || request.AppSchemaVersion > 65535 {
		return errors.New("invalid app_schema_version")
	}
	if request.CompatibilityUntil != "" && !ManifestValidDate(request.CompatibilityUntil) {
		return errors.New("invalid compatibility_until")
	}
	if len(request.Collections) > 64 || len(request.Capabilities) > 64 || len(request.Features) > 128 || len(request.LegacyProtocols) > 64 || len(request.TokenPolicies) > 64 {
		return errors.New("too many app fields")
	}
	var index int64 = 0
	for index < int64(len(request.Collections)) {
		collection := &(request.Collections[index])
		collection.AppID = request.AppID
		collection.CollectionPrefix = strings.TrimSpace(collection.CollectionPrefix)
		collection.Visibility = strings.TrimSpace(collection.Visibility)
		collection.Description = strings.TrimSpace(collection.Description)
		if collection.SchemaVersion < 0 {
			return errors.New("invalid schema_version")
		}
		if !protocol.ScopeValidCollectionPrefix(collection.CollectionPrefix) || !protocol.ScopeValidAppVisibility(collection.Visibility) || !protocol.ScopeAppOwnsDeclaredScope(request.AppID, request.Collections[index]) {
			return errors.New("invalid app collection")
		}
		index++
	}
	index = 0
	for index < int64(len(request.Capabilities)) {
		request.Capabilities[index] = strings.TrimSpace(request.Capabilities[index])
		if !wire.ValidNamespace(request.Capabilities[index]) {
			return errors.New("invalid capability")
		}
		index++
	}
	index = 0
	for index < int64(len(request.Features)) {
		feature := &(request.Features[index])
		feature.ID = strings.TrimSpace(feature.ID)
		feature.Description = strings.TrimSpace(feature.Description)
		if !wire.ValidNamespace(feature.ID) || len(feature.Collections) > 16 {
			return errors.New("invalid app feature")
		}
		var inner int64 = 0
		for inner < int64(len(feature.Collections)) {
			feature.Collections[inner] = strings.TrimSpace(feature.Collections[inner])
			if !protocol.ScopeDeclaresCollection(request.Collections, feature.Collections[inner]) {
				return errors.New("invalid app feature collection")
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
		if !wire.ValidNamespace(legacy.Name) || legacy.Version < 0 || !protocol.ScopeValidLegacyProtocolStatus(legacy.Status) || !ManifestValidDate(legacy.ValidUntil) {
			return errors.New("invalid legacy protocol")
		}
		index++
	}
	index = 0
	for index < int64(len(request.TokenPolicies)) {
		policy := &(request.TokenPolicies[index])
		policy.AssetID = strings.TrimSpace(policy.AssetID)
		policy.Permission = strings.TrimSpace(policy.Permission)
		policy.Status = ManifestDefaultString(strings.TrimSpace(policy.Status), "active")
		if policy.AssetID == "" || !protocol.ScopeValidTokenPolicyPermission(policy.Permission) || (policy.Status != "active" && policy.Status != "suspended") || policy.LegacyUnsignedUntil < 0 || policy.LegacyUnsignedUntil >
			time.Now().Add(365*24*time.Hour).Unix() {
			return errors.New("invalid token policy")
		}
		index++
	}
	return nil
}

func normalizeGrant(grant *protocol.AppGrantRequest) error {
	grant.SourceAppID = strings.TrimSpace(grant.SourceAppID)
	grant.TargetAppID = strings.TrimSpace(grant.TargetAppID)
	grant.CollectionPrefix = strings.TrimSpace(grant.CollectionPrefix)
	grant.Permission = strings.TrimSpace(grant.Permission)
	if grant.Permission == "" {
		grant.Permission = "read"
	}
	if !appGrantRulesValid(grant.SourceAppID, grant.TargetAppID, grant.CollectionPrefix, grant.Permission) {
		return errors.New("invalid app grant")
	}
	return nil
}

func Decode(body []byte) AppDecodeResult {
	var result AppDecodeResult
	if json.Unmarshal(body, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Error = normalizeRegistration(&result.Value)
	return result
}

func DecodeGrant(body []byte) GrantDecodeResult {
	var result GrantDecodeResult
	if json.Unmarshal(body, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	result.Error = normalizeGrant(&result.Value)
	return result
}

func DecodeSignedGrant(body []byte) SignedGrantDecodeResult {
	var result SignedGrantDecodeResult
	if json.Unmarshal(body, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	protocol.TransactionNormalize(&result.Value.Tx)
	result.Error = normalizeGrant(&result.Value.Grant)
	if result.Error == nil {
		result.Body = body
	}
	return result
}

func DecodeSigned(body []byte) SignedRegistrationResult {
	var result SignedRegistrationResult
	if json.Unmarshal(body, &result.Value) != nil {
		result.Error = errors.New("invalid json")
		return result
	}
	ManifestNormalize(&result.Value.Manifest)
	result.Value.ManifestSignature = strings.TrimSpace(result.Value.ManifestSignature)
	result.Value.ApprovalSignature = strings.TrimSpace(result.Value.ApprovalSignature)
	problem := ManifestValidate(result.Value.Manifest,
		time.Now().Unix())
	if problem != "" {
		result.Error = errors.New(problem)
	}
	return result
}

func Verify(request SignedAppRegistrationRequest, nodeKey ed25519.PublicKey) ManifestVerificationResult {
	var result ManifestVerificationResult
	rawNodeKey := []byte(nodeKey)
	if len(rawNodeKey) != 32 {
		result.Authentication = authn.AuthenticationFailure(403, "node registry approval unavailable")
		return result
	}
	encoded := wire.MarshalJSON(request.Manifest)
	if encoded.Error != nil {
		result.Authentication = authn.AuthenticationNativeFailure(encoded.Error)
		return result
	}
	hash := signing.SHA256Hex(encoded.Value)
	decoded := wire.DecodeBinaryField(request.ManifestSignature)
	signature := []byte(decoded.Value)
	if decoded.Error != "" || len(signature) != 64 {
		result.Authentication = authn.AuthenticationFailure(400, "invalid manifest signature")
		return result
	}
	nowUnix := time.Now().Unix()
	parts := []string{"mesh-app-manifest-v1", string(encoded.Value)}
	message := []byte(strings.Join(parts, "\n"))
	if !ManifestSignedByActiveKey(request.Manifest, message, signature, nowUnix) {
		legacyParts := []string{"daochi-app-manifest-v1", string(encoded.Value)}
		if nowUnix > 1826928000 || !ManifestSignedByActiveKey(request.Manifest, []byte(strings.Join(legacyParts, "\n")), signature, nowUnix) {
			result.Authentication = authn.AuthenticationFailure(401, "manifest signature rejected")
			return result
		}
	}
	decoded = wire.DecodeBinaryField(request.ApprovalSignature)
	signature = []byte(decoded.Value)
	if decoded.Error != "" || len(signature) != 64 {
		result.Authentication = authn.AuthenticationFailure(400, "invalid approval signature")
		return result
	}
	approval := []byte(signing.AppApprovalMessage("mesh-app-approval-v1", request.Manifest.AppID, hash))
	if !ed25519.Verify(nodeKey, approval, signature) && (nowUnix > 1826928000 || !ed25519.Verify(nodeKey, []byte(signing.AppApprovalMessage("daochi-app-approval-v1", request.Manifest.AppID, hash)), signature)) {
		result.Authentication = authn.AuthenticationFailure(401, "node approval rejected")
		return result
	}
	result.Value = encoded.Value
	result.Hash = hash
	return result
}

func Encode(value AppManifest) ManifestEncodingResult {
	var result ManifestEncodingResult
	encoded := wire.MarshalJSON(value)
	result.Error = encoded.Error
	if encoded.Error != nil {
		return result
	}
	result.Value = encoded.Value
	result.Hash = signing.SHA256Hex(encoded.Value)
	return result
}

func Prepare(value AppManifest) ManifestEncodingResult {
	ManifestNormalize(&value)
	problem := ManifestValidate(value,
		time.Now().Unix())
	if problem != "" {
		var result ManifestEncodingResult
		result.Error = errors.New(problem)
		return result
	}
	return Encode(value)
}

func PolicyString(value TokenPolicy) string {
	parts := []string{value.AssetID, value.Permission}
	return strings.Join(parts, ":")
}
