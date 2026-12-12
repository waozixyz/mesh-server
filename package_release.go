package main

import (
	"encoding/hex"
	"fmt"
	"strings"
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
	Error Error
}

func packageReleaseDecode(Value string) packageReleaseDecoded {
	var result packageReleaseDecoded
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

func packageReleaseVersionValid(value string) bool {
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return false
	}
	{
		loop_view_4 := parts[:len(parts):len(parts)]
		loop_count_4 := int64(len(loop_view_4))
		var loop_cursor_4 int64 = 0
		for loop_cursor_4 < loop_count_4 {
			loop_index_4 := loop_cursor_4
			part := loop_view_4[loop_index_4]
			it_index := loop_index_4
			_ = it_index
			if len(part) == 0 || len(part) > 9 || (len(part) > 1 && part[0] == 48) {
				return false
			}
			for it_index := int64(0); it_index < int64(len(part)); it_index++ {
				octet := part[it_index]
				if octet < 48 || octet > 57 {
					return false
				}
			}
			loop_cursor_4++
		}
	}
	return true
}

func packageReleaseHashValid(value string) bool {
	decoded := packageReleaseDecode(value)
	return len(value) == 64 && decoded.Error == nil && len(decoded.Value) == 32 && hex.EncodeToString(decoded.Value) == value

}

func packageReleaseValid(release ReleaseV2, appID string) bool {
	if release.AppID != appID || !identityValidNamespace(appID) || release.Sequence <= 0 || !packageReleaseVersionValid(release.Version) || release.Runtime != "kryon-app-v1" || release.HostAPI <= 0 || release.ModuleAPI <= 0 || release.DataSchema < 0 || !identityValidNamespace(release.KeyID) || len(release.Artifacts) < 1 || len(release.Artifacts) > 2 || len(release.Dependencies) > 64 || (release.Channel != "" && release.Channel != "beta") {
		return false
	}
	var index int64 = 0
	for index < int64(len(release.Artifacts)) {
		artifact := release.Artifacts[index]
		value_8 := ""
		if index == 0 {
			value_8 = "module"
		} else {
			value_8 = "standalone"
		}
		expected := value_8
		if artifact.Variant != expected || artifact.Size < 8 || !packageReleaseHashValid(artifact.SHA256) {
			return false
		}
		index++
	}
	index = 0
	for index < int64(len(release.Dependencies)) {
		dependency := release.Dependencies[index]
		if !identityValidNamespace(dependency.AppID) || dependency.AppID == appID || !packageReleaseVersionValid(dependency.Version) || dependency.Size < 8 || !packageReleaseHashValid(dependency.SHA256) {
			return false
		}
		if index > 0 && strings.Compare((release.Dependencies[(index-1)]).AppID, dependency.AppID) >= 0 {
			return false
		}
		index++
	}
	return true
}

func packageReleaseSigningMessageWithDomain(domain string, release ReleaseV2) string {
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

func packageReleaseSigningMessage(release ReleaseV2) string {
	return packageReleaseSigningMessageWithDomain("mesh-zib-release-v2", release)
}
