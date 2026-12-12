package server

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/signing"
	"mesh/internal/transport"
	"mesh/internal/wire"
)

type Written struct {
	Count int
	Error error
}

func blobHTTPWriteResponse(writer http.ResponseWriter, value []byte) Written {
	var result Written
	result.Count, result.Error = writer.Write(value)
	return result
}

const MaxBlobBytes = 16777216

func blobHTTPValidHash(hash string) bool {
	return protocol.BlobRulesValidHash(hash)
}

func blobHTTPOpenStore(path string, user string, app string, create bool) RootResult {
	if create {
		err := os.MkdirAll(path, os.FileMode(448))
		if err != nil {
			return RootResult{Error: err}
		}
	}
	store := rootedFilesOpenRoot(path)
	if store.Error != nil {
		return store
	}
	defer dbutil.IgnoreCleanupError(store.Value.Close)
	account := rootedFilesChild(store.Value, user, create)
	if account.Error != nil {
		return account
	}
	defer dbutil.IgnoreCleanupError(account.Value.Close)
	return rootedFilesChild(account.Value, app, create)
}

func blobHTTPSave(root *os.Root, hash string, data []byte) error {
	temporary := fmt.Sprint(".upload-", rand.Text())
	opened := rootedFilesCreate(root, temporary)
	if opened.Error != nil {
		return opened.Error
	}
	defer func() { _ = root.Remove(temporary) }()
	_, err := opened.Value.Write(data)
	if err == nil {
		err = opened.Value.Sync()
	}
	if closed := opened.Value.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	return root.Rename(temporary, hash)
}

func blobHTTPRestore(store Registry, writer http.ResponseWriter, request *http.Request, user string, app string, hash string) bool {
	ctx := request.Context()
	trashed := accountStorageBlobTrashed(store.Database, ctx, user, app, hash)
	if trashed.Error != nil {
		transport.WriteError(writer, 500, "blob storage unavailable")
		return false
	}
	if !trashed.Value {
		stored := accountStorageBlobStored(store.Database, ctx, user, app, hash)
		if stored.Error != nil {
			transport.WriteError(writer, 500, "blob storage unavailable")
			return false
		}
		if !stored.Value {
			transport.WriteError(writer, 404, "blob not found")
			return false
		}
		writer.WriteHeader(204)
		return true
	}
	allowance := accountStorageLimit(store.Database, ctx, user, store.Configuration.AccountStorageLimitBytes, store.Configuration.StoragePlansEnabled)
	if allowance.Error != nil {
		transport.WriteError(writer, 503, "storage unavailable")
		return false
	}
	if allowance.Value > 0 {
		used := accountStorageUsed(store.Database, ctx, user)
		size := accountStorageBlobSize(store.Database, ctx, user, app, hash)
		if used.Error != nil || size.Error != nil {
			transport.WriteError(writer, 500, "blob storage unavailable")
			return false
		}
		if accountStorageExceeds(used.Value, used.Value+size.Value, allowance.Value) {
			accountStorageRespondFull(writer, accountStorageReport(used.Value, allowance.Value))
			return false
		}
	}
	err := accountStorageRestoreBlob(store.Database, ctx, user, app, hash)
	if err != nil {
		transport.WriteError(writer, 500, "blob storage unavailable")
		return false
	}
	writer.WriteHeader(204)
	return true
}

func blobHTTPRoute(store Registry, writer http.ResponseWriter, request *http.Request) {
	user := authn.BearerUser(store.Database, request, store.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		authn.Respond(writer, store.Counters, user.Authentication)
		return
	}
	parts := strings.Split(strings.TrimPrefix(request.URL.Path, "/api/v1/blobs/"), "/")
	action := ""
	if len(parts) == 3 {
		action = parts[2]
	}
	if (len(parts) != 2 && len(parts) != 3) || (len(parts) == 3 && action != "trash" && action != "restore") || !wire.ValidNamespace(parts[0]) || !blobHTTPValidHash(parts[1]) {
		transport.WriteError(writer, 400, "invalid blob address")
		return
	}
	appPath := protocol.PathComponentValidate(parts[0])
	hashPath := protocol.PathComponentValidate(parts[1])
	userPath := protocol.PathComponentValidate(user.Value)
	if appPath.Error != nil || hashPath.Error != nil || userPath.Error != nil {
		transport.WriteError(writer, 400, "invalid blob address")
		return
	}
	appID := appPath.Value
	hash := hashPath.Value
	app := appStoreByID(store.Database, request.Context(), appID)
	if app.Error != nil {
		transport.WriteError(writer, 500, "blob registry unavailable")
		return
	}
	if !app.Found || app.Value.Status != "active" || app.Value.ManifestExpiresAt > 0 && app.Value.ManifestExpiresAt <= time.Now().Unix() {
		transport.WriteError(writer, 403, "active app required")
		return
	}
	method := request.Method
	if (action == "" && method != "PUT" && method != "GET" && method != "HEAD" && method != "DELETE") || (action != "" && method != "POST") {
		transport.WriteError(writer, 405, "unsupported blob method")
		return
	}
	var data []byte
	if method == "PUT" {
		bounded := http.MaxBytesReader(writer, request.Body, 16777216)
		read := transport.ReadAll(io.Reader(bounded))
		_ = bounded.Close()
		if read.Error != nil || len(read.Value) == 0 || len(read.Value) > 16777216 {
			transport.WriteError(writer, 413, "blob exceeds limit or is empty")
			return
		}
		data = read.Value
		if signing.SHA256Hex(data) != hash {
			transport.WriteError(writer, 400, "blob hash mismatch")
			return
		}
	}
	header := signedTxReadHeader(request)
	if header.Authentication.Error != nil || header.Authentication.Status != 0 {
		authn.Respond(writer, store.Counters, header.Authentication)
		return
	}
	signer := appID
	if appID == "entity" {
		signer = header.Value.AppID
		owner := appStoreByID(store.Database, request.Context(), signer)
		if owner.Error != nil {
			transport.WriteError(writer, 500, "blob registry unavailable")
			return
		}
		if !owner.Found || owner.Value.Status != "active" || owner.Value.ManifestExpiresAt > 0 && owner.Value.ManifestExpiresAt <= time.Now().Unix() {
			transport.WriteError(writer, 403, "active app required")
			return
		}
	}
	verified := signedTxVerify(store.Database, request.Context(), request, data, header.Value, user.Value, signer, store.Verify, store.ReplayError)
	if verified.Error != nil || verified.Status != 0 {
		authn.Respond(writer, store.Counters, verified)
		return
	}
	rootPath := fmt.Sprint(store.Configuration.DBPath, ".blobs")
	writer.Header().Set("Cache-Control", "private, no-store")
	if method == "PUT" {
		ctx := request.Context()
		stored := accountStorageBlobStored(store.Database, ctx, user.Value, appID, hash)
		if stored.Error != nil {
			signedTxForget(store.Database, ctx, header.Value)
			transport.WriteError(writer, 500, "blob storage unavailable")
			return
		}
		trashed := accountStorageBlobTrashed(store.Database, ctx, user.Value, appID, hash)
		if trashed.Error != nil {
			signedTxForget(store.Database, ctx, header.Value)
			transport.WriteError(writer, 500, "blob storage unavailable")
			return
		}
		allowance := accountStorageLimit(store.Database, ctx, user.Value, store.Configuration.AccountStorageLimitBytes, store.Configuration.StoragePlansEnabled)
		if allowance.Error != nil {
			signedTxForget(store.Database, ctx, header.Value)
			transport.WriteError(writer, 503, "storage unavailable")
			return
		}
		limit := allowance.Value
		if (!stored.Value || trashed.Value) && limit > 0 {
			used := accountStorageUsed(store.Database, ctx, user.Value)
			if used.Error != nil {
				signedTxForget(store.Database, ctx, header.Value)
				transport.WriteError(writer, 500, "blob storage unavailable")
				return
			}
			if accountStorageExceeds(used.Value, used.Value+int64(len(data)), limit) {
				signedTxForget(store.Database, ctx, header.Value)
				accountStorageRespondFull(writer, accountStorageReport(used.Value, limit))
				return
			}
		}
		opened := blobHTTPOpenStore(rootPath, userPath.Value, appID, true)
		if opened.Error != nil {
			signedTxForget(store.Database, ctx, header.Value)
			transport.WriteError(writer, 507, "could not store blob")
			return
		}
		defer dbutil.IgnoreCleanupError(opened.Value.Close)
		err := blobHTTPSave(opened.Value, hash, data)
		if err != nil {
			signedTxForget(store.Database, ctx, header.Value)
			transport.WriteError(writer, 507, "could not store blob")
			return
		}
		err = accountStorageRecordBlob(store.Database, ctx, user.Value, appID, hash, int64(len(data)))
		if err != nil {
			_ = rootedFilesRemove(opened.Value, hash)
			signedTxForget(store.Database, ctx, header.Value)
			transport.WriteError(writer, 507, "could not store blob")
			return
		}
		writer.WriteHeader(204)
		return
	}
	if action == "trash" {
		moved := accountStorageTrashBlob(store.Database, request.Context(), user.Value, appID, hash, time.Now().Unix())
		if moved.Error != nil {
			transport.WriteError(writer, 500, "blob storage unavailable")
			return
		}
		if !moved.Value {
			transport.WriteError(writer, 404, "blob not found")
			return
		}
		writer.WriteHeader(204)
		return
	}
	if action == "restore" {
		if !blobHTTPRestore(store, writer, request, user.Value, appID, hash) {
			signedTxForget(store.Database, request.Context(), header.Value)
		}
		return
	}
	opened := blobHTTPOpenStore(rootPath, userPath.Value, appID, false)
	if method == "DELETE" {
		// Stage the deletion beside the blob so a failed database update can be undone.
		temp := ".delete-" + rand.Text()
		err := opened.Error
		if err == nil {
			defer dbutil.IgnoreCleanupError(opened.Value.Close)
			err = opened.Value.Rename(hash, temp)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			signedTxForget(store.Database, request.Context(), header.Value)
			transport.WriteError(writer, 507, "could not delete blob")
			return
		}
		staged := err == nil
		if err := accountStorageForgetBlob(store.Database, request.Context(), user.Value, appID, hash); err != nil {
			if staged {
				if restoreErr := opened.Value.Rename(temp, hash); restoreErr != nil {
					slog.Error("restore blob after database rollback", "error", restoreErr)
				}
			}
			signedTxForget(store.Database, request.Context(), header.Value)
			transport.WriteError(writer, 500, "blob storage unavailable")
			return
		}
		if staged {
			if err := opened.Value.Remove(temp); err != nil {
				slog.Error("remove deleted blob", "error", err)
			}
		}
		writer.WriteHeader(204)
		return
	}
	if opened.Error != nil {
		transport.WriteError(writer, 404, "blob not found")
		return
	}
	defer dbutil.IgnoreCleanupError(opened.Value.Close)
	read := rootedFilesReadFile(opened.Value, hash)
	if read.Error != nil {
		transport.WriteError(writer, 404, "blob not found")
		return
	}
	if len(read.Value) > 16777216 || signing.SHA256Hex(read.Value) != hash {
		transport.WriteError(writer, 503, "blob integrity failure")
		return
	}
	writer.Header().Set("Content-Type", "application/octet-stream")
	writer.Header().Set("Content-Length", fmt.Sprint(int64(len(read.Value))))
	if method == "HEAD" {
		writer.WriteHeader(200)
		return
	}
	blobHTTPWriteResponse(writer, read.Value)
}
