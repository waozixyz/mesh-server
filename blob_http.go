package main

import (
	"crypto/rand"
	"fmt"
	"log/slog"
	"strings"
)

type Written struct {
	Count int
	Error Error
}

func blobHttpWriteResponse(Writer ResponseWriter, Value []byte) Written {
	var result Written
	result.Count, result.Error = Writer.Write(Value)
	return result
}

const MaxBlobBytes = 16777216

func blobHttpValidHash(hash string) bool {
	return blobRulesValidHash(hash)
}

func blobHttpOpenStore(path string, user string, app string, create bool) RootResult {
	if create {
		err := fileMkdirAll(path, FileMode(448))
		if err != nil {
			return RootResult{Error: err}
		}
	}
	store := rootedFilesOpenRoot(path)
	if store.Error != nil {
		return store
	}
	defer ignoreCleanupError(store.Value.Close)
	account := rootedFilesChild(store.Value, user, create)
	if account.Error != nil {
		return account
	}
	defer ignoreCleanupError(account.Value.Close)
	return rootedFilesChild(account.Value, app, create)
}

func blobHttpSave(root *Root, hash string, data []byte) Error {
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

func blobHttpRestore(store Registry, writer ResponseWriter, request *Request, user string, app string, hash string) bool {
	context := httpContext(request)
	trashed := accountStorageBlobTrashed(store.Database, context, user, app, hash)
	if trashed.Error != nil {
		responseError(writer, 500, "blob storage unavailable")
		return false
	}
	if !trashed.Value {
		stored := accountStorageBlobStored(store.Database, context, user, app, hash)
		if stored.Error != nil {
			responseError(writer, 500, "blob storage unavailable")
			return false
		}
		if !stored.Value {
			responseError(writer, 404, "blob not found")
			return false
		}
		httpWriteHeader(writer, 204)
		return true
	}
	allowance := accountStorageLimit(store.Database, context, user, store.Configuration.AccountStorageLimitBytes, store.Configuration.StoragePlansEnabled)
	if allowance.Error != nil {
		responseError(writer, 503, "storage unavailable")
		return false
	}
	if allowance.Value > 0 {
		used := accountStorageUsed(store.Database, context, user)
		size := accountStorageBlobSize(store.Database, context, user, app, hash)
		if used.Error != nil || size.Error != nil {
			responseError(writer, 500, "blob storage unavailable")
			return false
		}
		if accountStorageExceeds(used.Value, used.Value+size.Value, allowance.Value) {
			accountStorageRespondFull(writer, accountStorageReport(used.Value, allowance.Value))
			return false
		}
	}
	err := accountStorageRestoreBlob(store.Database, context, user, app, hash)
	if err != nil {
		responseError(writer, 500, "blob storage unavailable")
		return false
	}
	httpWriteHeader(writer, 204)
	return true
}

func blobHttpRoute(store Registry, writer ResponseWriter, request *Request) {
	user := httpAuthBearerUser(store.Database, request, store.Configuration.TokenSecret)
	if user.Authentication.Error != nil || user.Authentication.Status != 0 {
		httpAuthRespond(writer, store.Counters, user.Authentication)
		return
	}
	parts := strings.Split(strings.TrimPrefix(urlPath(httpRequestURL(request)), "/api/v1/blobs/"), "/")
	action := ""
	if len(parts) == 3 {
		action = parts[2]
	}
	if (len(parts) != 2 && len(parts) != 3) || (len(parts) == 3 && action != "trash" && action != "restore") || !identityValidNamespace(parts[0]) || !blobHttpValidHash(parts[1]) {
		responseError(writer, 400, "invalid blob address")
		return
	}
	appPath := pathComponentValidate(parts[0])
	hashPath := pathComponentValidate(parts[1])
	userPath := pathComponentValidate(user.Value)
	if appPath.Error != nil || hashPath.Error != nil || userPath.Error != nil {
		responseError(writer, 400, "invalid blob address")
		return
	}
	appID := appPath.Value
	hash := hashPath.Value
	app := appStoreByID(store.Database, httpContext(request), appID)
	if app.Error != nil {
		responseError(writer, 500, "blob registry unavailable")
		return
	}
	if !app.Found || app.Value.Status != "active" || app.Value.ManifestExpiresAt > 0 && app.Value.ManifestExpiresAt <= timeUnix(timeNow()) {
		responseError(writer, 403, "active app required")
		return
	}
	method := httpMethod(request)
	if (action == "" && method != "PUT" && method != "GET" && method != "HEAD" && method != "DELETE") || (action != "" && method != "POST") {
		responseError(writer, 405, "unsupported blob method")
		return
	}
	var data []byte
	if method == "PUT" {
		bounded := httpMaxBytesReader(writer, httpBody(request), 16777216)
		read := ioReadAll(Reader(bounded))
		ioClose(bounded)
		if read.Error != nil || len(read.Value) == 0 || len(read.Value) > 16777216 {
			responseError(writer, 413, "blob exceeds limit or is empty")
			return
		}
		data = read.Value
		if signingSHA256Hex(data) != hash {
			responseError(writer, 400, "blob hash mismatch")
			return
		}
	}
	header := signedTxReadHeader(request)
	if header.Authentication.Error != nil || header.Authentication.Status != 0 {
		httpAuthRespond(writer, store.Counters, header.Authentication)
		return
	}
	signer := appID
	if appID == "entity" {
		signer = header.Value.AppID
		owner := appStoreByID(store.Database, httpContext(request), signer)
		if owner.Error != nil {
			responseError(writer, 500, "blob registry unavailable")
			return
		}
		if !owner.Found || owner.Value.Status != "active" || owner.Value.ManifestExpiresAt > 0 && owner.Value.ManifestExpiresAt <= timeUnix(timeNow()) {
			responseError(writer, 403, "active app required")
			return
		}
	}
	verified := signedTxVerify(store.Database, httpContext(request), request, data, header.Value, user.Value, signer, store.Verify, store.ReplayError)
	if verified.Error != nil || verified.Status != 0 {
		httpAuthRespond(writer, store.Counters, verified)
		return
	}
	rootPath := fmt.Sprint(store.Configuration.DBPath, ".blobs")
	httpSetHeader(httpResponseHeaders(writer), "Cache-Control", "private, no-store")
	if method == "PUT" {
		context := httpContext(request)
		stored := accountStorageBlobStored(store.Database, context, user.Value, appID, hash)
		if stored.Error != nil {
			signedTxForget(store.Database, context, header.Value)
			responseError(writer, 500, "blob storage unavailable")
			return
		}
		trashed := accountStorageBlobTrashed(store.Database, context, user.Value, appID, hash)
		if trashed.Error != nil {
			signedTxForget(store.Database, context, header.Value)
			responseError(writer, 500, "blob storage unavailable")
			return
		}
		allowance := accountStorageLimit(store.Database, context, user.Value, store.Configuration.AccountStorageLimitBytes, store.Configuration.StoragePlansEnabled)
		if allowance.Error != nil {
			signedTxForget(store.Database, context, header.Value)
			responseError(writer, 503, "storage unavailable")
			return
		}
		limit := allowance.Value
		if (!stored.Value || trashed.Value) && limit > 0 {
			used := accountStorageUsed(store.Database, context, user.Value)
			if used.Error != nil {
				signedTxForget(store.Database, context, header.Value)
				responseError(writer, 500, "blob storage unavailable")
				return
			}
			if accountStorageExceeds(used.Value, used.Value+int64(len(data)), limit) {
				signedTxForget(store.Database, context, header.Value)
				accountStorageRespondFull(writer, accountStorageReport(used.Value, limit))
				return
			}
		}
		opened := blobHttpOpenStore(rootPath, userPath.Value, appID, true)
		if opened.Error != nil {
			signedTxForget(store.Database, context, header.Value)
			responseError(writer, 507, "could not store blob")
			return
		}
		defer ignoreCleanupError(opened.Value.Close)
		err := blobHttpSave(opened.Value, hash, data)
		if err != nil {
			signedTxForget(store.Database, context, header.Value)
			responseError(writer, 507, "could not store blob")
			return
		}
		err = accountStorageRecordBlob(store.Database, context, user.Value, appID, hash, int64(len(data)))
		if err != nil {
			rootedFilesRemove(opened.Value, hash)
			signedTxForget(store.Database, context, header.Value)
			responseError(writer, 507, "could not store blob")
			return
		}
		httpWriteHeader(writer, 204)
		return
	}
	if action == "trash" {
		moved := accountStorageTrashBlob(store.Database, httpContext(request), user.Value, appID, hash, timeUnix(timeNow()))
		if moved.Error != nil {
			responseError(writer, 500, "blob storage unavailable")
			return
		}
		if !moved.Value {
			responseError(writer, 404, "blob not found")
			return
		}
		httpWriteHeader(writer, 204)
		return
	}
	if action == "restore" {
		if !blobHttpRestore(store, writer, request, user.Value, appID, hash) {
			signedTxForget(store.Database, request.Context(), header.Value)
		}
		return
	}
	opened := blobHttpOpenStore(rootPath, userPath.Value, appID, false)
	if method == "DELETE" {
		// Stage the deletion beside the blob so a failed database update can be undone.
		temp := ".delete-" + rand.Text()
		err := opened.Error
		if err == nil {
			defer ignoreCleanupError(opened.Value.Close)
			err = opened.Value.Rename(hash, temp)
		}
		if err != nil && !errorsIs(err, fileNotExist()) {
			signedTxForget(store.Database, request.Context(), header.Value)
			responseError(writer, 507, "could not delete blob")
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
			responseError(writer, 500, "blob storage unavailable")
			return
		}
		if staged {
			if err := opened.Value.Remove(temp); err != nil {
				slog.Error("remove deleted blob", "error", err)
			}
		}
		httpWriteHeader(writer, 204)
		return
	}
	if opened.Error != nil {
		responseError(writer, 404, "blob not found")
		return
	}
	defer ignoreCleanupError(opened.Value.Close)
	read := rootedFilesReadFile(opened.Value, hash)
	if read.Error != nil {
		responseError(writer, 404, "blob not found")
		return
	}
	if len(read.Value) > 16777216 || signingSHA256Hex(read.Value) != hash {
		responseError(writer, 503, "blob integrity failure")
		return
	}
	httpSetHeader(httpResponseHeaders(writer), "Content-Type", "application/octet-stream")
	httpSetHeader(httpResponseHeaders(writer), "Content-Length", fmt.Sprint(int64(len(read.Value))))
	if method == "HEAD" {
		httpWriteHeader(writer, 200)
		return
	}
	blobHttpWriteResponse(writer, read.Value)
}
