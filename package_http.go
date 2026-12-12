package main

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

type packageHttpDecoded struct {
	Value []byte
	Error Error
}

type packageHttpWriteResult struct {
	Count int
	Error Error
}

type packageHttpNumber struct {
	Value int64
	Error Error
}

type Interfaces struct {
	Host     int64
	Oldest   int64
	Module   int64
	Revision int64
	Format   string
	Valid    bool
}

type Selected struct {
	Value ReleaseV2
	Found bool
}

type Rollout struct {
	Sequence int64 `json:"sequence"`
	Percent  int64 `json:"percent"`
	Until    int64 `json:"until"`
}

type ReleaseHistory struct {
	Versions []ReleaseV2 `json:"versions"`
}

type PayloadRead struct {
	Count int
	Error Error
}

func packageHttpParseNumber(Value string, Base int, Bits int) packageHttpNumber {
	var result packageHttpNumber
	result.Value, result.Error = strconv.ParseInt(Value, Base, Bits)
	return result
}

func packageHttpDecode(Value string) packageHttpDecoded {
	var result packageHttpDecoded
	result.Value, result.Error = hex.DecodeString(Value)
	return result
}

func packageHttpWrite(Writer ResponseWriter, Bytes []byte) packageHttpWriteResult {
	var result packageHttpWriteResult
	result.Count, result.Error = Writer.Write(Bytes)
	return result
}

func packageHttpReadAt(File *OsFile, Bytes []byte, Offset int64) PayloadRead {
	var result PayloadRead
	result.Count, result.Error = File.ReadAt(Bytes, Offset)
	return result
}

const HistoryRetained = 64
const HistoryOffered = 3

func packageHttpArtifactHash(asset string) string {
	suffixes := [3]string{".zx", ".zib", ".wasm"}
	for _, suffix := range suffixes {
		hash := strings.TrimSuffix(asset, suffix)
		if asset == fmt.Sprint(hash, suffix) && packageReleaseHashValid(hash) {
			return hash
		}
	}
	return ""
}

func packageHttpInterface(value string) int64 {
	if value == "" {
		return 0
	}
	number := packageHttpParseNumber(value, 10, 64)
	if number.Error != nil || number.Value < 1 || number.Value > 65535 {
		return -1
	}
	return number.Value
}

func packageHttpBucket(request *Request) int64 {
	value := urlValue(urlQuery(httpRequestURL(request)), "bucket")
	if value == "" {
		return 99
	}
	number := packageHttpParseNumber(value, 10, 64)
	if number.Error != nil || number.Value < 0 || number.Value > 99 {
		return -1
	}
	return number.Value
}

func packageHttpHeldBack(root *Root, sequence int64, bucket int64) bool {
	metadata := rootedFilesReadFile(root, "rollout.json")
	if metadata.Error != nil || len(metadata.Value) > 4096 {
		return false
	}
	var rollout Rollout
	if jsonUnmarshal(metadata.Value, &rollout) !=
		nil || rollout.Sequence != sequence || rollout.Percent < 0 || rollout.Percent >= 100 || rollout.Until <=
		timeUnix(timeNow()) {
		return false
	}
	return bucket >= rollout.Percent
}

func packageHttpWanted(request *Request) Interfaces {
	query := urlQuery(httpRequestURL(request))
	var result Interfaces
	result.Host = packageHttpInterface(urlValue(query, "host_api"))
	result.Oldest = packageHttpInterface(urlValue(query, "oldest_host_api"))
	result.Module = packageHttpInterface(urlValue(query, "module_api"))
	result.Revision = packageHttpInterface(urlValue(query, "zx"))
	format := urlValue(query, "format")
	result.Format = ".zib"
	if format == "zx" {
		result.Format = ".zx"
	}
	if format == "wasm" {
		result.Format = ".wasm"
	}
	known := format == "" || format == "zx" || format == "wasm"
	revisioned := result.Revision == 0 || format != ""
	ordered := result.Oldest == 0 || result.Host == 0 || result.Oldest <= result.Host
	result.Valid = result.Host >= 0 && result.Oldest >= 0 && result.Module >= 0 && result.Revision >= 0 && known && revisioned && ordered
	return result
}

func packageHttpModuleHash(value ReleaseV2) string {
	for _, artifact := range value.Artifacts {
		if artifact.Variant == "module" {
			return artifact.SHA256
		}
	}
	return ""
}

func packageHttpRevisionFits(root *Root, name string, wanted Interfaces) bool {
	opened := rootedFilesOpenRegular(root, name)
	if opened.Error != nil {
		return false
	}
	defer ignoreCleanupError(opened.Value.Close)
	var header [8]uint8
	read := packageHttpReadAt(opened.Value, header[:8:8], int64(0))
	return read.Count == 8 && packageZxFits(header[:8:8], wanted.Revision, wanted.Host > 0 || wanted.Oldest > 0)

}

func packageHttpFits(value ReleaseV2, wanted Interfaces) bool {
	return (wanted.Host == 0 || value.HostAPI <= wanted.Host) && (wanted.Oldest == 0 || value.HostAPI >= wanted.Oldest) && (wanted.Module == 0 || value.ModuleAPI == wanted.Module)
}

func packageHttpSameRelease(variant ReleaseV2, value ReleaseV2) bool {
	return variant.AppID == value.AppID && variant.Sequence == value.Sequence && variant.Version == value.Version && variant.Runtime == value.Runtime && variant.HostAPI == value.HostAPI && variant.ModuleAPI == value.ModuleAPI && variant.DataSchema == value.DataSchema && variant.KeyID == value.KeyID && variant.Channel == value.Channel && len(variant.Artifacts) == 1 && len(variant.Dependencies) == 0 && len(value.Dependencies) == 0
}

func packageHttpWasmVariant(context Registry, request *Request, root *Root, value ReleaseV2) Selected {
	var result Selected
	name := fmt.Sprint(fmt.Sprint("release-", fmt.Sprint(int64(value.Sequence))), ".wasm.json")
	metadata := rootedFilesReadFile(root, name)
	if metadata.Error != nil || len(metadata.Value) > 65536 {
		return result
	}
	var variant ReleaseV2
	if jsonUnmarshal(metadata.Value, &variant) !=
		nil || !packageReleaseValid(variant, value.AppID) || !packageHttpSameRelease(variant, value) {
		return result
	}
	module := fmt.Sprint((variant.Artifacts[0]).SHA256, ".wasm")
	if !rootedFilesRegular(root, module) || !packageHttpTrusted(context, request, variant) {
		return result
	}
	result.Value = variant
	result.Found = true
	return result
}

func packageHttpOffered(context Registry, request *Request, root *Root, value ReleaseV2, wanted Interfaces) Selected {
	var result Selected
	module := packageHttpModuleHash(value)
	if module == "" {
		return result
	}
	if wanted.Format == ".zib" {
		result.Value = value
		result.Found = rootedFilesRegular(root, fmt.Sprint(module, ".zib"))
		return result
	}
	executable := fmt.Sprint(module, ".zx")
	if !packageHttpRevisionFits(root, executable, wanted) {
		return result
	}
	if wanted.Format == ".wasm" {
		return packageHttpWasmVariant(context, request, root, value)
	}
	result.Value = value
	result.Found = true
	return result
}

func packageHttpTrusted(context Registry, request *Request, value ReleaseV2) bool {
	key := appStoreActiveKey(context.Database, httpContext(request), value.AppID, value.KeyID)
	public := packageHttpDecode(key.Value.PublicKey)
	signature := packageHttpDecode(value.Signature)
	nowUnix := timeUnix(timeNow())
	return key.Error == nil && key.Found && key.Value.Algorithm == "ed25519" && (key.Value.ExpiresAt <= 0 || key.Value.ExpiresAt > nowUnix) && public.Error == nil && len(public.Value) == 32 && signature.Error == nil && len(signature.Value) == 64 && (ed25519Verify(Ed25519PublicKey(public.Value), []byte(packageReleaseSigningMessage(value)), signature.Value) || nowUnix <= 1826928000 && ed25519Verify(Ed25519PublicKey(public.Value), []byte(packageReleaseSigningMessageWithDomain("daochi-zib-release-v2", value)), signature.Value))

}

func packageHttpOlder(context Registry, request *Request, root *Root, appID string, latest int64, wanted Interfaces) Selected {
	var result Selected
	retained := rootedFilesReadFile(root, "history-v2.json")
	if retained.Error == nil {
		var history ReleaseHistory
		if len(retained.Value) > 262144 || (jsonUnmarshal(retained.Value, &history) !=
			nil) || len(history.Versions) == 0 || len(history.Versions) > 64 {
			return result
		}
		var previous int64 = 9223372036854775807
		for _, value := range history.Versions {
			if value.Sequence >= previous || !packageReleaseValid(value, appID) {
				return result
			}
			previous = value.Sequence
		}
		for _, value := range history.Versions {
			if value.Sequence < latest && packageHttpFits(value, wanted) && packageHttpTrusted(context, request, value) && !packageHttpHeldBack(root, value.Sequence, packageHttpBucket(request)) {
				offered := packageHttpOffered(context, request, root, value, wanted)
				if offered.Found {
					return offered
				}
			}
		}
		return result
	}
	sequence := latest - 1
	for sequence > 0 && sequence > latest-256 {
		metadata := rootedFilesReadFile(root, fmt.Sprint(fmt.Sprint("release-", fmt.Sprint(int64(sequence))), ".json"))
		if metadata.Error == nil && len(metadata.Value) <= 65536 {
			var value ReleaseV2
			if jsonUnmarshal(metadata.Value, &value) ==
				nil && value.Sequence == sequence && packageReleaseValid(value, appID) && packageHttpFits(value, wanted) && packageHttpTrusted(context, request, value) {
				offered := packageHttpOffered(context, request, root, value, wanted)
				if offered.Found {
					return offered
				}
			}
		}
		sequence--
	}
	return result
}

func packageHttpHistory(context Registry, writer ResponseWriter, request *Request, root *Root, appID string) {
	wanted := packageHttpWanted(request)
	bucket := packageHttpBucket(request)
	if !wanted.Valid || bucket < 0 {
		responseError(writer, 400, "invalid interface version, format or bucket")
		return
	}
	metadata := rootedFilesReadFile(root, "history-v2.json")
	var history ReleaseHistory
	var fallback [1]ReleaseV2
	if metadata.Error != nil {
		metadata = rootedFilesReadFile(root, "latest-v2.json")
		if metadata.Error != nil || len(metadata.Value) > 65536 || (jsonUnmarshal(metadata.Value, &(fallback[0])) !=
			nil) {
			responseError(writer, 404, "portable history unavailable")
			return
		}
		history.Versions = fallback[:1:1]
	} else {
		if len(metadata.Value) > 262144 || (jsonUnmarshal(metadata.Value, &history) !=
			nil) {
			responseError(writer, 503, "invalid portable history")
			return
		}
	}
	if len(history.Versions) == 0 || len(history.Versions) > 64 {
		responseError(writer, 503, "invalid portable history")
		return
	}
	var selected [3]ReleaseV2
	var count int64 = 0
	var previous int64 = 9223372036854775807
	for _, value := range history.Versions {
		if value.Sequence >= previous || !packageReleaseValid(value, appID) {
			responseError(writer, 503, "invalid portable history")
			return
		}
		previous = value.Sequence
		if count < 3 && packageHttpFits(value, wanted) && packageHttpTrusted(context, request, value) && !packageHttpHeldBack(root, value.Sequence, bucket) {
			offered := packageHttpOffered(context, request, root, value, wanted)
			if offered.Found {
				selected[count] = offered.Value
				count++
			}
		}
	}
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "no-store")
	responseJSON(writer, 200, ReleaseHistory{Versions: selected[0:count:count]})
}

func packageHttpLatestSequence(dbPath string, appID string) int64 {
	if !identityValidNamespace(appID) {
		return 0
	}
	opened := rootedFilesOpenChildDirectory(fmt.Sprint(dbPath, ".packages"), appID)
	if opened.Error != nil {
		return 0
	}
	root := opened.Value
	defer ignoreCleanupError(root.Close)
	metadata := rootedFilesReadFile(root, "latest-v2.json")
	var value ReleaseV2
	if metadata.Error != nil || len(metadata.Value) > 65536 || (jsonUnmarshal(metadata.Value, &value) !=
		nil) || value.AppID != appID || value.Sequence < 0 {
		return 0
	}
	return value.Sequence
}

func packageHttpRoute(context Registry, writer ResponseWriter, request *Request) {
	path := strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v2/packages/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 && len(parts) != 3 || !identityValidNamespace(parts[0]) {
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
	grant := ""
	if len(parts) == 3 {
		grant = parts[2]
		if asset == "latest" || asset == "history" || grant == "" {
			responseError(writer, 404, "package not found")
			return
		}
	}
	app := appStoreByID(context.Database, httpContext(request), appID)
	if app.Error != nil {
		responseError(writer, 500, "package registry unavailable")
		return
	}
	if !app.Found || app.Value.Status != "active" || app.Value.ManifestExpiresAt > 0 && app.Value.ManifestExpiresAt <= timeUnix(timeNow()) {
		responseError(writer, 404, "package not found")
		return
	}
	opened := rootedFilesOpenChildDirectory(fmt.Sprint(context.Configuration.DBPath, ".packages"), appID)
	if opened.Error != nil {
		responseError(writer, 404, "package not found")
		return
	}
	root := opened.Value
	defer ignoreCleanupError(root.Close)
	if asset == "history" {
		packageHttpHistory(context, writer, request, root, appID)
		return
	}
	filename := "latest-v2.json"
	hash := ""
	if asset != "latest" {
		hash = packageHttpArtifactHash(asset)
		if hash == "" {
			responseError(writer, 404, "package not found")
			return
		}
		filename = fmt.Sprint(asset, ".release-v2.json")
	}
	metadata := rootedFilesReadFile(root, filename)
	if metadata.Error != nil {
		responseError(writer, 404, "portable release unavailable")
		return
	}
	var value ReleaseV2
	if len(metadata.Value) > 65536 || (jsonUnmarshal(metadata.Value, &value) !=
		nil) || !packageReleaseValid(value, appID) {
		responseError(writer, 503, "invalid portable release")
		return
	}
	if !packageHttpTrusted(context, request, value) {
		responseError(writer, 503, "untrusted portable release")
		return
	}
	if asset == "latest" {
		wanted := packageHttpWanted(request)
		bucket := packageHttpBucket(request)
		if !wanted.Valid || bucket < 0 {
			responseError(writer, 400, "invalid interface version, format or bucket")
			return
		}
		var offered Selected
		if packageHttpFits(value, wanted) && !packageHttpHeldBack(root, value.Sequence, bucket) {
			offered = packageHttpOffered(context, request, root, value, wanted)
		}
		if !offered.Found {
			offered = packageHttpOlder(context, request, root, appID, value.Sequence, wanted)
		}
		if !offered.Found {
			responseError(writer, 404, "no release for this app version")
			return
		}
		httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "no-store")
		responseJSON(writer, 200, offered.Value)
		return
	}
	var expected int64 = 0
	for _, artifact := range value.Artifacts {
		if artifact.SHA256 == hash {
			expected = artifact.Size
		}
	}
	if expected == 0 {
		responseError(writer, 404, "package not found")
		return
	}
	gate := packGrantFileGate(rootedFilesReadFile(root, fmt.Sprint(asset, ".product")))
	if gate.Gated && !packGrantValid(context.Configuration.WaoziIssuerPublicKey,
		grant, gate.Product, timeUnix(timeNow())) {
		responseError(writer, 403, "package grant required")
		return
	}
	bundle := rootedFilesReadFile(root, asset)
	if bundle.Error != nil || int64(len(bundle.Value)) != expected || signingSHA256Hex(bundle.Value) != hash {
		responseError(writer, 503, "portable release bytes do not match")
		return
	}
	caching := "public, max-age=31536000, immutable"
	if gate.Gated {
		caching = "private, no-store"
	}
	content := "application/octet-stream"
	if strings.TrimSuffix(asset, ".wasm") != asset {
		content = "application/wasm"
	}
	httpSetHeader(httpResponseHeaders(writer), "Content-Type", content)
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", caching)
	httpSetHeader(httpResponseHeaders(writer), "ETag", fmt.Sprint("\"", fmt.Sprint(hash, "\"")))
	writer.Header().Set("Content-Length", fmt.Sprint(len(bundle.Value)))
	packageHttpWrite(writer, bundle.Value)
}
