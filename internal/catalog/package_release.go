package catalog

import (
	"encoding/hex"
	"fmt"
	"strings"

	"mesh/internal/wire"
)

type Artifact struct {
	Variant string `json:"variant"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

type Dependency struct {
	AppID   string `json:"app_id"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

type ReleaseV2 struct {
	AppID        string       `json:"app_id"`
	Sequence     int64        `json:"sequence"`
	Version      string       `json:"version"`
	Runtime      string       `json:"runtime"`
	HostAPI      int64        `json:"host_api"`
	ModuleAPI    int64        `json:"module_api"`
	DataSchema   int64        `json:"data_schema"`
	KeyID        string       `json:"key_id"`
	Artifacts    []Artifact   `json:"artifacts"`
	Dependencies []Dependency `json:"dependencies"`
	Signature    string       `json:"signature"`
	Channel      string       `json:"channel,omitempty"`
}

type packageReleaseDecoded struct {
	Value []byte
	Error error
}

func packageReleaseDecode(value string) packageReleaseDecoded {
	var result packageReleaseDecoded
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

func packageReleaseVersionValid(value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if len(part) == 0 || len(part) > 9 || (len(part) > 1 && part[0] == 48) {
			return false
		}
		for offsetIndex := int64(0); offsetIndex < int64(len(part)); offsetIndex++ {
			octet := part[offsetIndex]
			if octet < 48 || octet > 57 {
				return false
			}
		}
	}
	return true
}

func PackageReleaseHashValid(value string) bool {
	decoded := packageReleaseDecode(value)
	return len(value) == 64 && decoded.Error == nil && len(decoded.Value) == 32 && hex.EncodeToString(decoded.Value) == value
}

func PackageReleaseValid(release ReleaseV2, appID string) bool {
	if release.AppID != appID || !wire.ValidNamespace(appID) || release.Sequence <= 0 || !packageReleaseVersionValid(release.Version) || release.Runtime != "kryon-app-v1" || release.HostAPI <= 0 || release.ModuleAPI <= 0 || release.DataSchema < 0 || !wire.ValidNamespace(release.KeyID) || len(release.Artifacts) < 1 || len(release.Artifacts) > 2 || len(release.Dependencies) > 64 || (release.Channel != "" && release.Channel != "beta") {
		return false
	}
	var index int64 = 0
	for index < int64(len(release.Artifacts)) {
		artifact := release.Artifacts[index]
		expected := ""
		if index == 0 {
			expected = "module"
		} else {
			expected = "standalone"
		}
		if artifact.Variant != expected || artifact.Size < 8 || !PackageReleaseHashValid(artifact.SHA256) {
			return false
		}
		index++
	}
	index = 0
	for index < int64(len(release.Dependencies)) {
		dependency := release.Dependencies[index]
		if !wire.ValidNamespace(dependency.AppID) || dependency.AppID == appID || !packageReleaseVersionValid(dependency.Version) || dependency.Size < 8 || !PackageReleaseHashValid(dependency.SHA256) {
			return false
		}
		if index > 0 && strings.Compare((release.Dependencies[(index-1)]).AppID, dependency.AppID) >= 0 {
			return false
		}
		index++
	}
	return true
}

func PackageReleaseSigningMessageWithDomain(domain string, release ReleaseV2) string {
	result := fmt.Sprintf("%s\n%s\n%d\n%s\n%s\n%d\n%d\n%d\n%s\n%d\n", domain, release.AppID, int64(release.Sequence), release.Version, release.Runtime, int64(release.HostAPI), int64(release.ModuleAPI), int64(release.DataSchema), release.KeyID, int64(len(release.Artifacts)))
	for _, artifact := range release.Artifacts {
		result = fmt.Sprintf("%s%s\n%s\n%d\n", result, artifact.Variant, artifact.SHA256, int64(artifact.Size))
	}
	result = fmt.Sprintf("%s%d\n", result, int64(len(release.Dependencies)))
	for _, dependency := range release.Dependencies {
		result = fmt.Sprintf("%s%s\n%s\n%s\n%d\n", result, dependency.AppID, dependency.Version, dependency.SHA256, int64(dependency.Size))
	}
	return result
}

func PackageReleaseSigningMessage(release ReleaseV2) string {
	return PackageReleaseSigningMessageWithDomain("mesh-zib-release-v2", release)
}
