// Package catalog validates app manifests, package releases and registration
// rules.
package catalog

import (
	"crypto/ed25519"
	"strings"

	"mesh/internal/netutil"
	"mesh/internal/protocol"
	"mesh/internal/wire"
)

type AppKey struct {
	KeyID     string `json:"key_id"`
	Algorithm string `json:"algorithm"`
	PublicKey string `json:"public_key"`
	Purpose   string `json:"purpose,omitempty"`
	Status    string `json:"status,omitempty"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
}

type TokenPolicy struct {
	AssetID             string `json:"asset_id"`
	Permission          string `json:"permission"`
	Status              string `json:"status,omitempty"`
	LegacyUnsignedUntil int64  `json:"legacy_unsigned_until,omitempty"`
}

type AppManifest struct {
	ManifestVersion    int                       `json:"manifest_version"`
	ManifestSequence   int64                     `json:"manifest_sequence,omitempty"`
	AppID              string                    `json:"app_id"`
	DisplayName        string                    `json:"display_name"`
	Description        string                    `json:"description,omitempty"`
	HomepageURL        string                    `json:"homepage_url,omitempty"`
	SourceURL          string                    `json:"source_url,omitempty"`
	Status             string                    `json:"status,omitempty"`
	ExpiresAt          int64                     `json:"expires_at,omitempty"`
	LANOnly            bool                      `json:"lan_only,omitempty"`
	LANNetworks        []string                  `json:"lan_networks,omitempty"`
	RegistrationNodeID string                    `json:"registration_node_id,omitempty"`
	AppSchemaVersion   int                       `json:"app_schema_version,omitempty"`
	MinClientVersion   string                    `json:"min_supported_client_version,omitempty"`
	CurrentVersion     string                    `json:"current_client_version,omitempty"`
	CompatibilityUntil string                    `json:"compatibility_until,omitempty"`
	Keys               []AppKey                  `json:"keys"`
	Collections        []protocol.AppCollection  `json:"collections,omitempty"`
	Capabilities       []string                  `json:"capabilities,omitempty"`
	Features           []protocol.AppFeature     `json:"features,omitempty"`
	LegacyProtocols    []protocol.LegacyProtocol `json:"legacy_protocols,omitempty"`
	TokenPolicies      []TokenPolicy             `json:"token_policies,omitempty"`
}

type SignedAppRegistrationRequest struct {
	Manifest          AppManifest `json:"manifest"`
	ManifestSignature string      `json:"manifest_signature"`
	ApprovalSignature string      `json:"approval_signature"`
}

type AppRegistration struct {
	AppID              string                    `json:"app_id"`
	DisplayName        string                    `json:"display_name"`
	Description        string                    `json:"description,omitempty"`
	HomepageURL        string                    `json:"homepage_url,omitempty"`
	SourceURL          string                    `json:"source_url,omitempty"`
	PublicKey          string                    `json:"public_key,omitempty"`
	Status             string                    `json:"status"`
	AppSchemaVersion   int                       `json:"app_schema_version,omitempty"`
	MinClientVersion   string                    `json:"min_supported_client_version,omitempty"`
	CurrentVersion     string                    `json:"current_client_version,omitempty"`
	CompatibilityUntil string                    `json:"compatibility_until,omitempty"`
	CreatedAt          string                    `json:"created_at,omitempty"`
	UpdatedAt          string                    `json:"updated_at,omitempty"`
	ManifestVersion    int                       `json:"manifest_version,omitempty"`
	ManifestHash       string                    `json:"manifest_hash,omitempty"`
	ManifestSignature  string                    `json:"manifest_signature,omitempty"`
	ApprovalSignature  string                    `json:"approval_signature,omitempty"`
	ManifestExpiresAt  int64                     `json:"manifest_expires_at,omitempty"`
	Collections        []protocol.AppCollection  `json:"collections,omitempty"`
	Capabilities       []string                  `json:"capabilities,omitempty"`
	Features           []protocol.AppFeature     `json:"features,omitempty"`
	LegacyProtocols    []protocol.LegacyProtocol `json:"legacy_protocols,omitempty"`
	Keys               []AppKey                  `json:"keys,omitempty"`
	TokenPolicies      []TokenPolicy             `json:"token_policies,omitempty"`
}

type AppRegistryResponse struct {
	Apps []AppRegistration `json:"apps"`
}

func ManifestNormalize(manifest *AppManifest) {
	manifest.AppID = strings.TrimSpace(manifest.AppID)
	manifest.DisplayName = strings.TrimSpace(manifest.DisplayName)
	manifest.Description = strings.TrimSpace(manifest.Description)
	manifest.HomepageURL = strings.TrimSpace(manifest.HomepageURL)
	manifest.SourceURL = strings.TrimSpace(manifest.SourceURL)
	manifest.RegistrationNodeID = strings.TrimSpace(manifest.RegistrationNodeID)
	var indexNetwork int64 = 0
	for indexNetwork < int64(len(manifest.LANNetworks)) {
		manifest.LANNetworks[indexNetwork] = strings.TrimSpace(manifest.LANNetworks[indexNetwork])
		indexNetwork++
	}
	manifest.Status = strings.TrimSpace(manifest.Status)
	if manifest.Status == "" {
		manifest.Status = "active"
	}
	var index int64
	var inner int64
	index = 0
	for index < int64(len(manifest.Keys)) {
		(manifest.Keys[index]).KeyID = strings.TrimSpace((manifest.Keys[index]).KeyID)
		(manifest.Keys[index]).Algorithm = strings.TrimSpace((manifest.Keys[index]).Algorithm)
		(manifest.Keys[index]).PublicKey = strings.TrimSpace((manifest.Keys[index]).PublicKey)
		(manifest.Keys[index]).Purpose = strings.TrimSpace((manifest.Keys[index]).Purpose)
		(manifest.Keys[index]).Status = strings.TrimSpace((manifest.Keys[index]).Status)
		index++
	}
	index = 0
	for index < int64(len(manifest.Collections)) {
		(manifest.Collections[index]).AppID = manifest.AppID
		(manifest.Collections[index]).CollectionPrefix = strings.TrimSpace((manifest.Collections[index]).CollectionPrefix)
		(manifest.Collections[index]).Visibility = strings.TrimSpace((manifest.Collections[index]).Visibility)
		(manifest.Collections[index]).Description = strings.TrimSpace((manifest.Collections[index]).Description)
		index++
	}
	index = 0
	for index < int64(len(manifest.Capabilities)) {
		manifest.Capabilities[index] = strings.TrimSpace(manifest.Capabilities[index])
		index++
	}
	index = 0
	for index < int64(len(manifest.Features)) {
		(manifest.Features[index]).ID = strings.TrimSpace((manifest.Features[index]).ID)
		(manifest.Features[index]).Description = strings.TrimSpace((manifest.Features[index]).Description)
		inner = 0
		for inner < int64(len((manifest.Features[index]).Collections)) {
			((manifest.Features[index]).Collections)[inner] = strings.TrimSpace(((manifest.Features[index]).Collections)[inner])
			inner++
		}
		index++
	}
	index = 0
	for index < int64(len(manifest.LegacyProtocols)) {
		(manifest.LegacyProtocols[index]).Name = strings.TrimSpace((manifest.LegacyProtocols[index]).Name)
		(manifest.LegacyProtocols[index]).Status = strings.TrimSpace((manifest.LegacyProtocols[index]).Status)
		(manifest.LegacyProtocols[index]).ValidUntil = strings.TrimSpace((manifest.LegacyProtocols[index]).ValidUntil)
		index++
	}
	manifest.MinClientVersion = strings.TrimSpace(manifest.MinClientVersion)
	manifest.CurrentVersion = strings.TrimSpace(manifest.CurrentVersion)
	manifest.CompatibilityUntil = strings.TrimSpace(manifest.CompatibilityUntil)
	index = 0
	for index < int64(len(manifest.TokenPolicies)) {
		(manifest.TokenPolicies[index]).AssetID = strings.TrimSpace((manifest.TokenPolicies[index]).AssetID)
		(manifest.TokenPolicies[index]).Permission = strings.TrimSpace((manifest.TokenPolicies[index]).Permission)
		(manifest.TokenPolicies[index]).Status = strings.TrimSpace((manifest.TokenPolicies[index]).Status)
		if (manifest.TokenPolicies[index]).Status == "" {
			(manifest.TokenPolicies[index]).Status = "active"
		}
		index++
	}
}

func ManifestValidDate(value string) bool {
	return appManifestRulesValidDate(value)
}

func ManifestDefaultString(value string, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func ManifestValidate(manifest AppManifest, now int64) string {
	if manifest.ManifestVersion != 1 {
		return "unsupported manifest_version"
	}
	if manifest.ManifestSequence < 0 {
		return "invalid manifest_sequence"
	}
	if !wire.ValidNamespace(manifest.AppID) {
		return "invalid app_id"
	}
	if manifest.DisplayName == "" || len(manifest.DisplayName) > 80 {
		return "invalid display_name"
	}
	if manifest.Status != "active" && manifest.Status != "suspended" {
		return "invalid status"
	}
	if manifest.LANOnly {
		if !netutil.ValidNetworks(manifest.LANNetworks) {
			return "LAN-only manifests require explicit private LAN networks"
		}
		if manifest.RegistrationNodeID != "" && !wire.ValidUserID(manifest.RegistrationNodeID) {
			return "invalid registration_node_id"
		}
	} else if len(manifest.LANNetworks) != 0 || manifest.RegistrationNodeID != "" {
		return "LAN restrictions require lan_only"
	}
	if len(manifest.Keys) == 0 || len(manifest.Keys) > 16 {
		return "invalid app keys"
	}
	if manifest.AppSchemaVersion < 0 || manifest.AppSchemaVersion > 65535 {
		return "invalid app_schema_version"
	}
	if manifest.CompatibilityUntil != "" && !ManifestValidDate(manifest.CompatibilityUntil) {
		return "invalid compatibility_until"
	}
	if len(manifest.Collections) > 64 || len(manifest.Capabilities) > 64 || len(manifest.Features) > 128 || len(manifest.LegacyProtocols) > 64 || len(manifest.TokenPolicies) > 64 {
		return "too many manifest fields"
	}
	var index int64 = 0
	for index < int64(len(manifest.Keys)) {
		key := manifest.Keys[index]
		if !wire.ValidClientID(key.KeyID) || !strings.EqualFold(key.Algorithm, "Ed25519") {
			return "invalid app key"
		}
		publicKey := wire.DecodeBinaryField(key.PublicKey)
		if publicKey.Error != "" || len(publicKey.Value) != 32 {
			return "invalid app public key"
		}
		if key.Status != "" && key.Status != "active" && key.Status != "suspended" {
			return "invalid app key status"
		}
		index++
	}
	index = 0
	for index < int64(len(manifest.Collections)) {
		collection := manifest.Collections[index]
		if !protocol.ScopeValidCollectionPrefix(collection.CollectionPrefix) || !protocol.ScopeValidAppVisibility(collection.Visibility) || !protocol.ScopeAppOwnsDeclaredScope(manifest.AppID, collection) {
			return "invalid app collection"
		}
		index++
	}
	index = 0
	for index < int64(len(manifest.Capabilities)) {
		if !wire.ValidNamespace(manifest.Capabilities[index]) {
			return "invalid capability"
		}
		index++
	}
	index = 0
	for index < int64(len(manifest.Features)) {
		feature := manifest.Features[index]
		if !wire.ValidNamespace(feature.ID) || len(feature.Collections) > 16 {
			return "invalid app feature"
		}
		var inner int64 = 0
		for inner < int64(len(feature.Collections)) {
			if !protocol.ScopeDeclaresCollection(manifest.Collections, feature.Collections[inner]) {
				return "invalid app feature collection"
			}
			inner++
		}
		index++
	}
	index = 0
	for index < int64(len(manifest.LegacyProtocols)) {
		legacy := manifest.LegacyProtocols[index]
		if !wire.ValidNamespace(legacy.Name) || legacy.Version < 0 || !protocol.ScopeValidLegacyProtocolStatus(legacy.Status) || !ManifestValidDate(legacy.ValidUntil) {
			return "invalid legacy protocol"
		}
		index++
	}
	index = 0
	for index < int64(len(manifest.TokenPolicies)) {
		policy := manifest.TokenPolicies[index]
		if !protocol.ScopeValidTokenPolicyPermission(policy.Permission) || strings.TrimSpace(policy.AssetID) == "" {
			return "invalid token policy"
		}
		if policy.Status != "" && policy.Status != "active" && policy.Status != "suspended" {
			return "invalid token policy status"
		}
		if policy.LegacyUnsignedUntil < 0 || (policy.LegacyUnsignedUntil > now && uint64(policy.LegacyUnsignedUntil)-uint64(now) > 31536000) {
			return "invalid legacy_unsigned_until"
		}
		index++
	}
	if manifest.ExpiresAt > 0 && now > manifest.ExpiresAt {
		return "manifest expired"
	}
	return ""
}

func ManifestSignedByActiveKey(manifest AppManifest, message []byte, signature []byte, now int64) bool {
	var index int64 = 0
	for index < int64(len(manifest.Keys)) {
		key := manifest.Keys[index]
		index++
		if ManifestDefaultString(key.Status, "active") != "active" {
			continue
		}
		if key.ExpiresAt > 0 && now > key.ExpiresAt {
			continue
		}
		if !strings.EqualFold(key.Algorithm, "Ed25519") {
			continue
		}
		decoded := wire.DecodeBinaryField(key.PublicKey)
		if decoded.Error != "" || len(decoded.Value) != 32 {
			continue
		}
		var publicKey [32]uint8
		var byteIndex int64 = 0
		for byteIndex < 32 {
			publicKey[byteIndex] = decoded.Value[byteIndex]
			byteIndex++
		}
		if ed25519.Verify(publicKey[:32:32], message, signature) {
			return true
		}
	}
	return false
}
