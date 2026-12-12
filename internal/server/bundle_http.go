package server

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Release struct {
	AppID     string `json:"app_id"`
	Sequence  int64  `json:"sequence"`
	Version   string `json:"version"`
	Runtime   string `json:"runtime"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	KeyID     string `json:"key_id"`
	Signature string `json:"signature"`
}

type bundleHTTPDecoded struct {
	Value []byte
	Error error
}

type bundleHTTPWriteResult struct {
	Count int
	Error error
}

func bundleHTTPDecode(value string) bundleHTTPDecoded {
	var result bundleHTTPDecoded
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

func bundleHTTPWrite(writer http.ResponseWriter, data []byte) bundleHTTPWriteResult {
	var result bundleHTTPWriteResult
	result.Count, result.Error = writer.Write(data)
	return result
}

func bundleHTTPSigningMessageWithDomain(domain string, release Release) string {
	return fmt.Sprint(domain, fmt.Sprintf("\n%s\n%d\n%s\n%s\n%s\n%d\n%s\n", release.AppID, int64(release.Sequence), release.Version, release.Runtime, release.SHA256, int64(release.Size), release.KeyID))
}

func bundleHTTPSigningMessage(release Release) string {
	return bundleHTTPSigningMessageWithDomain("mesh-zib-release-v1", release)
}

func bundleHTTPValid(release Release, appID string) bool {
	hash := bundleHTTPDecode(release.SHA256)
	return release.AppID == appID && wire.ValidNamespace(appID) && release.Sequence > 0 && release.Size >= 8 && release.Version != "" && !strings.ContainsAny(release.Version, "\r\n") && release.Runtime == "kryon-desktop-v1" && wire.ValidNamespace(release.KeyID) && hash.Error == nil && len(hash.Value) == 32 && hex.EncodeToString(hash.Value) == release.SHA256 && len(release.SHA256) == 64
}

func bundleHTTPRoute(registry Registry, writer http.ResponseWriter, request *http.Request) {
	path := strings.TrimPrefix(request.URL.Path, "/api/v1/packages/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || !wire.ValidNamespace(parts[0]) {
		transport.WriteError(writer, 404, "package not found")
		return
	}
	appPath := protocol.PathComponentValidate(parts[0])
	assetPath := protocol.PathComponentValidate(parts[1])
	if appPath.Error != nil || assetPath.Error != nil {
		transport.WriteError(writer, 404, "package not found")
		return
	}
	appID := appPath.Value
	asset := assetPath.Value
	app := appStoreByID(registry.Database, request.Context(), appID)
	if app.Error != nil {
		transport.WriteError(writer, 500, "package registry unavailable")
		return
	}
	if !app.Found || app.Value.Status != "active" || app.Value.ManifestExpiresAt > 0 && app.Value.ManifestExpiresAt <= time.Now().Unix() {
		transport.WriteError(writer, 404, "package not found")
		return
	}
	opened := rootedFilesOpenChildDirectory(fmt.Sprint(registry.Configuration.DBPath, ".packages"), appID)
	if opened.Error != nil {
		transport.WriteError(writer, 404, "no portable release")
		return
	}
	root := opened.Value
	defer dbutil.IgnoreCleanupError(root.Close)
	metadata := rootedFilesReadFile(root, "latest.json")
	var release Release
	if metadata.Error != nil {
		transport.WriteError(writer, 404, "no portable release")
		return
	}
	if json.Unmarshal(metadata.Value, &release) != nil || !bundleHTTPValid(release, appID) {
		transport.WriteError(writer, 503, "invalid portable release")
		return
	}
	if asset != "latest" && asset != fmt.Sprint(release.SHA256, ".zib") {
		if len(asset) != 68 || strings.ContainsAny(asset, "/\\") {
			transport.WriteError(writer, 404, "package not found")
			return
		}
		archived := rootedFilesReadFile(root, fmt.Sprint(asset, ".json"))
		if archived.Error != nil || (json.Unmarshal(archived.Value, &release) != nil) || !bundleHTTPValid(release, appID) || asset != fmt.Sprint(release.SHA256, ".zib") {
			transport.WriteError(writer, 404, "package not found")
			return
		}
	}
	key := appStoreActiveKey(registry.Database, request.Context(), appID, release.KeyID)
	public := bundleHTTPDecode(key.Value.PublicKey)
	signature := bundleHTTPDecode(release.Signature)
	nowUnix := time.Now().Unix()
	if key.Error != nil || !key.Found || key.Value.Algorithm != "ed25519" || (key.Value.ExpiresAt > 0 && key.Value.ExpiresAt <= nowUnix) || public.Error != nil || len(public.Value) != 32 || signature.Error != nil || len(signature.Value) != 64 || !ed25519.Verify(ed25519.PublicKey(public.Value), []byte(bundleHTTPSigningMessage(release)), signature.Value) && (nowUnix > 1826928000 || !ed25519.Verify(ed25519.PublicKey(public.Value), []byte(bundleHTTPSigningMessageWithDomain("daochi-zib-release-v1", release)), signature.Value)) {
		transport.WriteError(writer, 503, "untrusted portable release")
		return
	}
	if asset == "latest" {
		writer.Header().Set("Cache-Control", "no-store")
		transport.WriteJSON(writer, 200, release)
		return
	}
	bundleName := fmt.Sprint(release.SHA256, ".zib")
	gate := packGrantFileGate(rootedFilesReadFile(root, fmt.Sprint(bundleName, ".product")))
	if gate.Gated {
		transport.WriteError(writer, 403, "package grant required")
		return
	}
	bundle := rootedFilesReadFile(root, bundleName)
	if bundle.Error != nil || int64(len(bundle.Value)) != release.Size || (signing.SHA256Hex(bundle.Value) !=
		release.SHA256) {
		transport.WriteError(writer, 503, "portable release bytes do not match")
		return
	}
	writer.Header().Set("Content-Type", "application/octet-stream")
	writer.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	writer.Header().Set("ETag", fmt.Sprint("\"", fmt.Sprint(release.SHA256, "\"")))
	writer.Header().Set("Content-Length", fmt.Sprint(len(bundle.Value)))
	bundleHTTPWrite(writer, bundle.Value)
}
