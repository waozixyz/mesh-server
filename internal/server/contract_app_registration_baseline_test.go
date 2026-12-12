package server

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"mesh/internal/catalog"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/wire"
)

func baselineDecodeSignedRegistration(body []byte) (catalog.SignedAppRegistrationRequest, error) {
	var req catalog.SignedAppRegistrationRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return req, errors.New("invalid json")
	}
	catalog.ManifestNormalize(&req.Manifest)
	req.ManifestSignature = strings.TrimSpace(req.ManifestSignature)
	req.ApprovalSignature = strings.TrimSpace(req.ApprovalSignature)
	if problem := catalog.ManifestValidate(req.Manifest, time.Now().Unix()); problem != "" {
		return req, errors.New(problem)
	}
	return req, nil
}

func baselineValidateSignedAppRegistration(req catalog.SignedAppRegistrationRequest, nodePublicKey ed25519.PublicKey) ([]byte, string, error) {
	if len(nodePublicKey) != ed25519.PublicKeySize {
		return nil, "", authError{status: http.StatusForbidden, message: "node registry approval unavailable"}
	}
	serialized := wire.MarshalJSON(req.Manifest)
	manifestBytes, err := serialized.Value, serialized.Error
	if err != nil {
		return nil, "", err
	}
	manifestHash := signing.SHA256Hex(manifestBytes)
	manifestSigField := wire.DecodeBinaryField(req.ManifestSignature)
	manifestSig := []byte(manifestSigField.Value)
	if manifestSigField.Error != "" || len(manifestSig) != ed25519.SignatureSize {
		return nil, "", authError{status: http.StatusBadRequest, message: "invalid manifest signature"}
	}
	manifestMsg := append([]byte(catalog.AppManifestContext+"\n"), manifestBytes...)
	if !catalog.ManifestSignedByActiveKey(req.Manifest, manifestMsg, manifestSig, time.Now().Unix()) {
		return nil, "", authError{status: http.StatusUnauthorized, message: "manifest signature rejected"}
	}
	approvalSigField := wire.DecodeBinaryField(req.ApprovalSignature)
	approvalSig := []byte(approvalSigField.Value)
	if approvalSigField.Error != "" || len(approvalSig) != ed25519.SignatureSize {
		return nil, "", authError{status: http.StatusBadRequest, message: "invalid approval signature"}
	}
	if !ed25519.Verify(nodePublicKey, []byte(signing.AppApprovalMessage(catalog.AppApprovalContext, req.Manifest.AppID, manifestHash)), approvalSig) {
		return nil, "", authError{status: http.StatusUnauthorized, message: "node approval rejected"}
	}
	return manifestBytes, manifestHash, nil
}

func baselineDecodeAppRegistration(body []byte) (catalog.AppRegistration, error) {
	var req catalog.AppRegistration
	if err := json.Unmarshal(body, &req); err != nil {
		return req, errors.New("invalid json")
	}
	req.AppID = strings.TrimSpace(req.AppID)
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	req.Description = strings.TrimSpace(req.Description)
	req.HomepageURL = strings.TrimSpace(req.HomepageURL)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	req.PublicKey = strings.TrimSpace(req.PublicKey)
	req.Status = strings.TrimSpace(req.Status)
	req.MinClientVersion = strings.TrimSpace(req.MinClientVersion)
	req.CurrentVersion = strings.TrimSpace(req.CurrentVersion)
	req.CompatibilityUntil = strings.TrimSpace(req.CompatibilityUntil)
	if req.Status == "" {
		req.Status = appStatusActive
	}
	if !wire.ValidNamespace(req.AppID) {
		return req, errors.New("invalid app_id")
	}
	if req.DisplayName == "" || len(req.DisplayName) > 80 {
		return req, errors.New("invalid display_name")
	}
	if req.Status != appStatusActive && req.Status != appStatusSuspended {
		return req, errors.New("invalid status")
	}
	if req.AppSchemaVersion < 0 || req.AppSchemaVersion > 65535 {
		return req, errors.New("invalid app_schema_version")
	}
	if req.CompatibilityUntil != "" && !catalog.ManifestValidDate(req.CompatibilityUntil) {
		return req, errors.New("invalid compatibility_until")
	}
	if len(req.Collections) > 64 || len(req.Capabilities) > 64 ||
		len(req.Features) > 128 || len(req.LegacyProtocols) > 64 ||
		len(req.TokenPolicies) > 64 {
		return req, errors.New("too many app fields")
	}
	for i := range req.Collections {
		req.Collections[i].AppID = req.AppID
		req.Collections[i].CollectionPrefix = strings.TrimSpace(req.Collections[i].CollectionPrefix)
		req.Collections[i].Visibility = strings.TrimSpace(req.Collections[i].Visibility)
		req.Collections[i].Description = strings.TrimSpace(req.Collections[i].Description)
		if req.Collections[i].SchemaVersion < 0 {
			return req, errors.New("invalid schema_version")
		}
		if !protocol.ScopeValidCollectionPrefix(req.Collections[i].CollectionPrefix) ||
			!protocol.ScopeValidAppVisibility(req.Collections[i].Visibility) ||
			!protocol.ScopeAppOwnsDeclaredScope(req.AppID, req.Collections[i]) {
			return req, errors.New("invalid app collection")
		}
	}
	for i := range req.Capabilities {
		req.Capabilities[i] = strings.TrimSpace(req.Capabilities[i])
		if !wire.ValidNamespace(req.Capabilities[i]) {
			return req, errors.New("invalid capability")
		}
	}
	for i := range req.Features {
		req.Features[i].ID = strings.TrimSpace(req.Features[i].ID)
		req.Features[i].Description = strings.TrimSpace(req.Features[i].Description)
		if !wire.ValidNamespace(req.Features[i].ID) || len(req.Features[i].Collections) > 16 {
			return req, errors.New("invalid app feature")
		}
		for j := range req.Features[i].Collections {
			req.Features[i].Collections[j] = strings.TrimSpace(req.Features[i].Collections[j])
			if !protocol.ScopeDeclaresCollection(req.Collections, req.Features[i].Collections[j]) {
				return req, errors.New("invalid app feature collection")
			}
		}
	}
	for i := range req.LegacyProtocols {
		req.LegacyProtocols[i].Name = strings.TrimSpace(req.LegacyProtocols[i].Name)
		req.LegacyProtocols[i].Status = strings.TrimSpace(req.LegacyProtocols[i].Status)
		req.LegacyProtocols[i].ValidUntil = strings.TrimSpace(req.LegacyProtocols[i].ValidUntil)
		if !wire.ValidNamespace(req.LegacyProtocols[i].Name) ||
			req.LegacyProtocols[i].Version < 0 ||
			!protocol.ScopeValidLegacyProtocolStatus(req.LegacyProtocols[i].Status) ||
			!catalog.ManifestValidDate(req.LegacyProtocols[i].ValidUntil) {
			return req, errors.New("invalid legacy protocol")
		}
	}
	for i := range req.TokenPolicies {
		policy := &req.TokenPolicies[i]
		policy.AssetID = strings.TrimSpace(policy.AssetID)
		policy.Permission = strings.TrimSpace(policy.Permission)
		policy.Status = catalog.ManifestDefaultString(strings.TrimSpace(policy.Status), appStatusActive)
		if policy.AssetID == "" || !protocol.ScopeValidTokenPolicyPermission(policy.Permission) ||
			(policy.Status != appStatusActive && policy.Status != appStatusSuspended) ||
			policy.LegacyUnsignedUntil < 0 ||
			policy.LegacyUnsignedUntil > time.Now().Add(365*24*time.Hour).Unix() {
			return req, errors.New("invalid token policy")
		}
	}
	return req, nil
}

func baselineDecodeAppGrant(body []byte) (protocol.AppGrantRequest, error) {
	var req protocol.AppGrantRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return req, errors.New("invalid json")
	}
	req.SourceAppID = strings.TrimSpace(req.SourceAppID)
	req.TargetAppID = strings.TrimSpace(req.TargetAppID)
	req.CollectionPrefix = strings.TrimSpace(req.CollectionPrefix)
	req.Permission = strings.TrimSpace(req.Permission)
	if req.Permission == "" {
		req.Permission = appGrantRead
	}
	if !wire.ValidNamespace(req.SourceAppID) || !wire.ValidNamespace(req.TargetAppID) ||
		!protocol.ScopeValidCollectionPrefix(req.CollectionPrefix) || req.Permission != appGrantRead {
		return req, errors.New("invalid app grant")
	}
	return req, nil
}

func baselineDecodeSignedAppGrant(body []byte) (protocol.SignedAppGrantRequest, []byte, error) {
	var req protocol.SignedAppGrantRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return req, nil, errors.New("invalid json")
	}
	protocol.TransactionNormalize(&req.Tx)
	req.Grant.SourceAppID = strings.TrimSpace(req.Grant.SourceAppID)
	req.Grant.TargetAppID = strings.TrimSpace(req.Grant.TargetAppID)
	req.Grant.CollectionPrefix = strings.TrimSpace(req.Grant.CollectionPrefix)
	req.Grant.Permission = strings.TrimSpace(req.Grant.Permission)
	if req.Grant.Permission == "" {
		req.Grant.Permission = appGrantRead
	}
	if !wire.ValidNamespace(req.Grant.SourceAppID) || !wire.ValidNamespace(req.Grant.TargetAppID) ||
		!protocol.ScopeValidCollectionPrefix(req.Grant.CollectionPrefix) || req.Grant.Permission != appGrantRead {
		return req, nil, errors.New("invalid app grant")
	}
	return req, body, nil
}
