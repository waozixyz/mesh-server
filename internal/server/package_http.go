package server

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"mesh/internal/catalog"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type packageHTTPDecoded struct {
	Value []byte
	Error error
}

type packageHTTPWriteResult struct {
	Count int
	Error error
}

type packageHTTPNumber struct {
	Value int64
	Error error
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
	Value catalog.ReleaseV2
	Found bool
}

type Rollout struct {
	Sequence int64 `json:"sequence"`
	Percent  int64 `json:"percent"`
	Until    int64 `json:"until"`
}

type ReleaseHistory struct {
	Versions []catalog.ReleaseV2 `json:"versions"`
}

func packageHTTPParseNumber(value string, base int, bits int) packageHTTPNumber {
	var result packageHTTPNumber
	result.Value, result.Error = strconv.ParseInt(value, base, bits)
	return result
}

func packageHTTPDecode(value string) packageHTTPDecoded {
	var result packageHTTPDecoded
	result.Value, result.Error = hex.DecodeString(value)
	return result
}

func packageHTTPWrite(writer http.ResponseWriter, bytes []byte) packageHTTPWriteResult {
	var result packageHTTPWriteResult
	result.Count, result.Error = writer.Write(bytes)
	return result
}

const HistoryRetained = 64
const HistoryOffered = 3

func packageHTTPArtifactHash(asset string) string {
	suffixes := [3]string{".zx", ".zib", ".wasm"}
	for _, suffix := range suffixes {
		hash := strings.TrimSuffix(asset, suffix)
		if asset == fmt.Sprint(hash, suffix) && catalog.PackageReleaseHashValid(hash) {
			return hash
		}
	}
	return ""
}

func packageHTTPInterface(value string) int64 {
	if value == "" {
		return 0
	}
	number := packageHTTPParseNumber(value, 10, 64)
	if number.Error != nil || number.Value < 1 || number.Value > 65535 {
		return -1
	}
	return number.Value
}

func packageHTTPBucket(request *http.Request) int64 {
	value := request.URL.Query().Get("bucket")
	if value == "" {
		return 99
	}
	number := packageHTTPParseNumber(value, 10, 64)
	if number.Error != nil || number.Value < 0 || number.Value > 99 {
		return -1
	}
	return number.Value
}

func packageHTTPHeldBack(root *os.Root, sequence int64, bucket int64) bool {
	metadata := rootedFilesReadFile(root, "rollout.json")
	if metadata.Error != nil || len(metadata.Value) > 4096 {
		return false
	}
	var rollout Rollout
	if json.Unmarshal(metadata.Value, &rollout) != nil || rollout.Sequence != sequence || rollout.Percent < 0 || rollout.Percent >= 100 || rollout.Until <=
		time.Now().Unix() {
		return false
	}
	return bucket >= rollout.Percent
}

func packageHTTPWanted(request *http.Request) Interfaces {
	query := request.URL.Query()
	var result Interfaces
	result.Host = packageHTTPInterface(query.Get("host_api"))
	result.Oldest = packageHTTPInterface(query.Get("oldest_host_api"))
	result.Module = packageHTTPInterface(query.Get("module_api"))
	if len(query["zx"]) > 1 || len(query["format"]) > 1 {
		return result
	}
	result.Revision = packageHTTPInterface(query.Get("zx"))
	format := query.Get("format")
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

func packageImageHeader(root *os.Root, name string) ([8]byte, bool) {
	var header [8]byte
	opened := rootedFilesOpenRegular(root, name)
	if opened.Error != nil {
		return header, false
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Close)
	_, err := io.ReadFull(opened.Value, header[:])
	return header, err == nil
}

func packageDependencyMatches(store string, dependency catalog.Dependency, image [8]byte) bool {
	opened := rootedFilesOpenChildDirectory(store, dependency.AppID)
	if opened.Error != nil {
		return false
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Close)
	header, ok := packageImageHeader(opened.Value, dependency.SHA256+".zx")
	return ok && header == image
}

// Every executable the client can open must target the same loader. The
// validated release lists its module first, followed by an optional standalone.
func packageImagesFit(root *os.Root, store string, value catalog.ReleaseV2, wanted Interfaces) bool {
	if wanted.Format == ".zib" {
		for _, artifact := range value.Artifacts {
			header, ok := packageImageHeader(root, artifact.SHA256+".zib")
			if !ok || string(header[:4]) != "ZIB\x00" {
				return false
			}
		}
		return true
	}
	module, ok := packageImageHeader(root, value.Artifacts[0].SHA256+".zx")
	if !ok || !catalog.PackageZxFits(module[:], wanted.Revision, wanted.Host > 0 || wanted.Oldest > 0) {
		return false
	}
	for _, artifact := range value.Artifacts[1:] {
		header, ok := packageImageHeader(root, artifact.SHA256+".zx")
		if !ok || header != module {
			return false
		}
	}
	for _, dependency := range value.Dependencies {
		if !packageDependencyMatches(store, dependency, module) {
			return false
		}
	}
	return true
}

func packageHTTPFits(value catalog.ReleaseV2, wanted Interfaces) bool {
	return (wanted.Host == 0 || value.HostAPI <= wanted.Host) && (wanted.Oldest == 0 || value.HostAPI >= wanted.Oldest) && (wanted.Module == 0 || value.ModuleAPI == wanted.Module)
}

func packageHTTPSameRelease(variant catalog.ReleaseV2, value catalog.ReleaseV2) bool {
	return variant.AppID == value.AppID && variant.Sequence == value.Sequence && variant.Version == value.Version && variant.Runtime == value.Runtime && variant.HostAPI == value.HostAPI && variant.ModuleAPI == value.ModuleAPI && variant.DataSchema == value.DataSchema && variant.KeyID == value.KeyID && variant.Channel == value.Channel && len(variant.Artifacts) == 1 && len(variant.Dependencies) == 0 && len(value.Dependencies) == 0
}

func packageHTTPWasmVariant(context Registry, request *http.Request, root *os.Root, value catalog.ReleaseV2) Selected {
	var result Selected
	name := fmt.Sprint(fmt.Sprint("release-", fmt.Sprint(int64(value.Sequence))), ".wasm.json")
	metadata := rootedFilesReadFile(root, name)
	if metadata.Error != nil || len(metadata.Value) > 65536 {
		return result
	}
	var variant catalog.ReleaseV2
	if json.Unmarshal(metadata.Value, &variant) != nil || !catalog.PackageReleaseValid(variant, value.AppID) || !packageHTTPSameRelease(variant, value) {
		return result
	}
	module := fmt.Sprint((variant.Artifacts[0]).SHA256, ".wasm")
	if !rootedFilesRegular(root, module) || !packageHTTPTrusted(context, request, variant) {
		return result
	}
	result.Value = variant
	result.Found = true
	return result
}

func packageHTTPOffered(context Registry, request *http.Request, root *os.Root, value catalog.ReleaseV2, wanted Interfaces) Selected {
	if !packageImagesFit(root, context.Configuration.DBPath+".packages", value, wanted) {
		return Selected{}
	}
	if wanted.Format == ".wasm" {
		return packageHTTPWasmVariant(context, request, root, value)
	}
	return Selected{Value: value, Found: true}
}

func packageHTTPTrusted(context Registry, request *http.Request, value catalog.ReleaseV2) bool {
	key := appStoreActiveKey(context.Database, request.Context(), value.AppID, value.KeyID)
	public := packageHTTPDecode(key.Value.PublicKey)
	signature := packageHTTPDecode(value.Signature)
	nowUnix := time.Now().Unix()
	return key.Error == nil && key.Found && key.Value.Algorithm == "ed25519" && (key.Value.ExpiresAt <= 0 || key.Value.ExpiresAt > nowUnix) && public.Error == nil && len(public.Value) == 32 && signature.Error == nil && len(signature.Value) == 64 && (ed25519.Verify(ed25519.PublicKey(public.Value), []byte(catalog.PackageReleaseSigningMessage(value)), signature.Value) || nowUnix <= 1826928000 && ed25519.Verify(ed25519.PublicKey(public.Value), []byte(catalog.PackageReleaseSigningMessageWithDomain("daochi-zib-release-v2", value)), signature.Value))
}

func packageHTTPOlder(context Registry, request *http.Request, root *os.Root, appID string, latest int64, wanted Interfaces) Selected {
	var result Selected
	retained := rootedFilesReadFile(root, "history-v2.json")
	if retained.Error == nil {
		var history ReleaseHistory
		if len(retained.Value) > 262144 || (json.Unmarshal(retained.Value, &history) != nil) || len(history.Versions) == 0 || len(history.Versions) > 64 {
			return result
		}
		var previous int64 = 9223372036854775807
		for _, value := range history.Versions {
			if value.Sequence >= previous || !catalog.PackageReleaseValid(value, appID) {
				return result
			}
			previous = value.Sequence
		}
		for _, value := range history.Versions {
			if value.Sequence < latest && packageHTTPFits(value, wanted) && packageHTTPTrusted(context, request, value) && !packageHTTPHeldBack(root, value.Sequence, packageHTTPBucket(request)) {
				offered := packageHTTPOffered(context, request, root, value, wanted)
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
			var value catalog.ReleaseV2
			if json.Unmarshal(metadata.Value, &value) == nil && value.Sequence == sequence && catalog.PackageReleaseValid(value, appID) && packageHTTPFits(value, wanted) && packageHTTPTrusted(context, request, value) {
				offered := packageHTTPOffered(context, request, root, value, wanted)
				if offered.Found {
					return offered
				}
			}
		}
		sequence--
	}
	return result
}

func packageHTTPHistory(context Registry, writer http.ResponseWriter, request *http.Request, root *os.Root, appID string) {
	wanted := packageHTTPWanted(request)
	bucket := packageHTTPBucket(request)
	if !wanted.Valid || bucket < 0 {
		transport.WriteError(writer, 400, "invalid interface version, format or bucket")
		return
	}
	metadata := rootedFilesReadFile(root, "history-v2.json")
	var history ReleaseHistory
	var fallback [1]catalog.ReleaseV2
	if metadata.Error != nil {
		metadata = rootedFilesReadFile(root, "latest-v2.json")
		if metadata.Error != nil || len(metadata.Value) > 65536 || (json.Unmarshal(metadata.Value, &(fallback[0])) != nil) {
			transport.WriteError(writer, 404, "portable history unavailable")
			return
		}
		history.Versions = fallback[:1:1]
	} else {
		if len(metadata.Value) > 262144 || (json.Unmarshal(metadata.Value, &history) != nil) {
			transport.WriteError(writer, 503, "invalid portable history")
			return
		}
	}
	if len(history.Versions) == 0 || len(history.Versions) > 64 {
		transport.WriteError(writer, 503, "invalid portable history")
		return
	}
	var selected [3]catalog.ReleaseV2
	var count int64 = 0
	var previous int64 = 9223372036854775807
	for _, value := range history.Versions {
		if value.Sequence >= previous || !catalog.PackageReleaseValid(value, appID) {
			transport.WriteError(writer, 503, "invalid portable history")
			return
		}
		previous = value.Sequence
		if count < 3 && packageHTTPFits(value, wanted) && packageHTTPTrusted(context, request, value) && !packageHTTPHeldBack(root, value.Sequence, bucket) {
			offered := packageHTTPOffered(context, request, root, value, wanted)
			if offered.Found {
				selected[count] = offered.Value
				count++
			}
		}
	}
	writer.Header().Set("Cache-Control", "no-store")
	transport.WriteJSON(writer, 200, ReleaseHistory{Versions: selected[0:count:count]})
}

func packageHTTPLatestSequence(dbPath string, appID string) int64 {
	if !wire.ValidNamespace(appID) {
		return 0
	}
	opened := rootedFilesOpenChildDirectory(fmt.Sprint(dbPath, ".packages"), appID)
	if opened.Error != nil {
		return 0
	}
	root := opened.Value
	defer dbutil.IgnoreCleanupError(root.Close)
	metadata := rootedFilesReadFile(root, "latest-v2.json")
	var value catalog.ReleaseV2
	if metadata.Error != nil || len(metadata.Value) > 65536 || (json.Unmarshal(metadata.Value, &value) != nil) || value.AppID != appID || value.Sequence < 0 {
		return 0
	}
	return value.Sequence
}

func packageHTTPRoute(context Registry, writer http.ResponseWriter, request *http.Request) {
	path := strings.TrimPrefix(request.URL.Path, "/api/v2/packages/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 && len(parts) != 3 || !wire.ValidNamespace(parts[0]) {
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
	grant := ""
	if len(parts) == 3 {
		grant = parts[2]
		if asset == "latest" || asset == "history" || grant == "" {
			transport.WriteError(writer, 404, "package not found")
			return
		}
	}
	app := appStoreByID(context.Database, request.Context(), appID)
	if app.Error != nil {
		transport.WriteError(writer, 500, "package registry unavailable")
		return
	}
	if !app.Found || app.Value.Status != "active" || app.Value.ManifestExpiresAt > 0 && app.Value.ManifestExpiresAt <= time.Now().Unix() {
		transport.WriteError(writer, 404, "package not found")
		return
	}
	opened := rootedFilesOpenChildDirectory(fmt.Sprint(context.Configuration.DBPath, ".packages"), appID)
	if opened.Error != nil {
		transport.WriteError(writer, 404, "package not found")
		return
	}
	root := opened.Value
	defer dbutil.IgnoreCleanupError(root.Close)
	if asset == "history" {
		packageHTTPHistory(context, writer, request, root, appID)
		return
	}
	filename := "latest-v2.json"
	hash := ""
	if asset != "latest" {
		hash = packageHTTPArtifactHash(asset)
		if hash == "" {
			transport.WriteError(writer, 404, "package not found")
			return
		}
		filename = fmt.Sprint(asset, ".release-v2.json")
	}
	metadata := rootedFilesReadFile(root, filename)
	if metadata.Error != nil {
		transport.WriteError(writer, 404, "portable release unavailable")
		return
	}
	var value catalog.ReleaseV2
	if len(metadata.Value) > 65536 || (json.Unmarshal(metadata.Value, &value) != nil) || !catalog.PackageReleaseValid(value, appID) {
		transport.WriteError(writer, 503, "invalid portable release")
		return
	}
	if !packageHTTPTrusted(context, request, value) {
		transport.WriteError(writer, 503, "untrusted portable release")
		return
	}
	if asset == "latest" {
		wanted := packageHTTPWanted(request)
		bucket := packageHTTPBucket(request)
		if !wanted.Valid || bucket < 0 {
			transport.WriteError(writer, 400, "invalid interface version, format or bucket")
			return
		}
		var offered Selected
		if packageHTTPFits(value, wanted) && !packageHTTPHeldBack(root, value.Sequence, bucket) {
			offered = packageHTTPOffered(context, request, root, value, wanted)
		}
		if !offered.Found {
			offered = packageHTTPOlder(context, request, root, appID, value.Sequence, wanted)
		}
		if !offered.Found {
			transport.WriteError(writer, 404, "no release for this app version")
			return
		}
		writer.Header().Set("Cache-Control", "no-store")
		transport.WriteJSON(writer, 200, offered.Value)
		return
	}
	var expected int64 = 0
	for _, artifact := range value.Artifacts {
		if artifact.SHA256 == hash {
			expected = artifact.Size
		}
	}
	if expected == 0 {
		transport.WriteError(writer, 404, "package not found")
		return
	}
	gate := packGrantFileGate(rootedFilesReadFile(root, fmt.Sprint(asset, ".product")))
	if gate.Gated && !packGrantValid(context.Configuration.WaoziIssuerPublicKey,
		grant, gate.Product, time.Now().Unix()) {
		transport.WriteError(writer, 403, "package grant required")
		return
	}
	bundle := rootedFilesReadFile(root, asset)
	if bundle.Error != nil || int64(len(bundle.Value)) != expected || signing.SHA256Hex(bundle.Value) != hash {
		transport.WriteError(writer, 503, "portable release bytes do not match")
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
	writer.Header().Set("Content-Type", content)
	writer.Header().Set("Cache-Control", caching)
	writer.Header().Set("ETag", fmt.Sprint("\"", fmt.Sprint(hash, "\"")))
	writer.Header().Set("Content-Length", fmt.Sprint(len(bundle.Value)))
	packageHTTPWrite(writer, bundle.Value)
}
