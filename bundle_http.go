package main

import (
	"encoding/hex"
	"fmt"
	"strings"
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

type bundleHttpDecoded struct {
	Value []byte
	Error Error
}

type bundleHttpWriteResult struct {
	Count int
	Error Error
}

func bundleHttpDecode(Value string) bundleHttpDecoded {
	var result bundleHttpDecoded
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

func bundleHttpWrite(Writer ResponseWriter, Data []byte) bundleHttpWriteResult {
	var result bundleHttpWriteResult
	result.Count, result.Error = Writer.Write(Data)
	return result
}

func bundleHttpSigningMessageWithDomain(domain string, release Release) string {
	return fmt.Sprint(domain, fmt.Sprintf("\n%s\n%d\n%s\n%s\n%s\n%d\n%s\n", release.AppID, int64(release.Sequence), release.Version, release.Runtime, release.SHA256, int64(release.Size), release.KeyID))
}

func bundleHttpSigningMessage(release Release) string {
	return bundleHttpSigningMessageWithDomain("mesh-zib-release-v1", release)
}

func bundleHttpValid(release Release, appID string) bool {
	hash := bundleHttpDecode(release.SHA256)
	return release.AppID == appID && identityValidNamespace(appID) && release.Sequence > 0 && release.Size >= 8 && release.Version != "" && !strings.ContainsAny(release.Version, "\r\n") && release.Runtime == "kryon-desktop-v1" && identityValidNamespace(release.KeyID) && hash.Error == nil && len(hash.Value) == 32 && hex.EncodeToString(hash.Value) == release.SHA256 && len(release.SHA256) == 64
}

func bundleHttpRoute(registry Registry, writer ResponseWriter, request *Request) {
	path := strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v1/packages/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 || !identityValidNamespace(parts[0]) {
		responseError(writer, 404, "package not found")
		return
	}
	appPath := pathComponentValidate(parts[0])
	assetPath := pathComponentValidate(parts[1])
	if appPath.Error != nil || assetPath.Error != nil {
		responseError(writer, 404, "package not found")
		return
	}
	appID := appPath.Value
	asset := assetPath.Value
	app := appStoreByID(registry.Database, httpContext(request), appID)
	if app.Error != nil {
		responseError(writer, 500, "package registry unavailable")
		return
	}
	if !app.Found || app.Value.Status != "active" || app.Value.ManifestExpiresAt > 0 && app.Value.ManifestExpiresAt <= timeUnix(timeNow()) {
		responseError(writer, 404, "package not found")
		return
	}
	opened := rootedFilesOpenChildDirectory(fmt.Sprint(registry.Configuration.DBPath, ".packages"), appID)
	if opened.Error != nil {
		responseError(writer, 404, "no portable release")
		return
	}
	root := opened.Value
	defer ignoreCleanupError(root.Close)
	metadata := rootedFilesReadFile(root, "latest.json")
	var release Release
	if metadata.Error != nil {
		responseError(writer, 404, "no portable release")
		return
	}
	if jsonUnmarshal(metadata.Value, &release) !=
		nil || !bundleHttpValid(release, appID) {
		responseError(writer, 503, "invalid portable release")
		return
	}
	if asset != "latest" && asset != fmt.Sprint(release.SHA256, ".zib") {
		if len(asset) != 68 || strings.ContainsAny(asset, "/\\") {
			responseError(writer, 404, "package not found")
			return
		}
		archived := rootedFilesReadFile(root, fmt.Sprint(asset, ".json"))
		if archived.Error != nil || (jsonUnmarshal(archived.Value, &release) !=
			nil) || !bundleHttpValid(release, appID) || asset != fmt.Sprint(release.SHA256, ".zib") {
			responseError(writer, 404, "package not found")
			return
		}
	}
	key := appStoreActiveKey(registry.Database, httpContext(request), appID, release.KeyID)
	public := bundleHttpDecode(key.Value.PublicKey)
	signature := bundleHttpDecode(release.Signature)
	nowUnix := timeUnix(timeNow())
	if key.Error != nil || !key.Found || key.Value.Algorithm != "ed25519" || (key.Value.ExpiresAt > 0 && key.Value.ExpiresAt <= nowUnix) || public.Error != nil || len(public.Value) != 32 || signature.Error != nil || len(signature.Value) != 64 || !ed25519Verify(Ed25519PublicKey(public.Value), []byte(bundleHttpSigningMessage(release)), signature.Value) && (nowUnix > 1826928000 || !ed25519Verify(Ed25519PublicKey(public.Value), []byte(bundleHttpSigningMessageWithDomain("daochi-zib-release-v1", release)), signature.Value)) {
		responseError(writer, 503, "untrusted portable release")
		return
	}
	if asset == "latest" {
		httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "no-store")
		responseJSON(writer, 200, release)
		return
	}
	bundleName := fmt.Sprint(release.SHA256, ".zib")
	gate := packGrantFileGate(rootedFilesReadFile(root, fmt.Sprint(bundleName, ".product")))
	if gate.Gated {
		responseError(writer, 403, "package grant required")
		return
	}
	bundle := rootedFilesReadFile(root, bundleName)
	if bundle.Error != nil || int64(len(bundle.Value)) != release.Size || (signingSHA256Hex(bundle.Value) !=
		release.SHA256) {
		responseError(writer, 503, "portable release bytes do not match")
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Content-Type", "application/octet-stream")
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "public, max-age=31536000, immutable")
	httpSetHeader(httpResponseHeaders(writer), "ETag", fmt.Sprint("\"", fmt.Sprint(release.SHA256, "\"")))
	writer.Header().Set("Content-Length", fmt.Sprint(len(bundle.Value)))
	bundleHttpWrite(writer, bundle.Value)
}
