package server

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mesh/internal/authn"
	"mesh/internal/catalog"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
)

type ManifestVersion struct {
	Version int
	Hash    string
}

type ManifestVersionResult struct {
	Value ManifestVersion
	Found bool
	Error error
}

type MeshAppsExportResult struct {
	Value []catalog.SignedAppRegistrationRequest
	Error error
}

type MeshAppsImportResult struct {
	Value int
	Error error
}

type meshAppsRowsResult struct {
	Value *sql.Rows
	Error error
}

func meshAppsQuery(database *sql.DB, ctx context.Context, query string) meshAppsRowsResult {
	var result meshAppsRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query)
	return result
}

var VersionSQL = "SELECT manifest_version,manifest_hash\nFROM server_app_manifests\nWHERE app_id=?1\n"

func meshAppsExport(database *sql.DB, ctx context.Context, meshPolicy protocol.NodeSyncPolicy) MeshAppsExportResult {
	var result MeshAppsExportResult
	if !meshPolicyIncludesData(&meshPolicy, "app_registry") || len(meshPolicy.Apps) == 0 {
		result.Value = make([]catalog.SignedAppRegistrationRequest, 0)
		return result
	}
	allowed := settings.SetsNormalize(meshPolicy.Apps)
	queried := meshAppsQuery(database, ctx, `SELECT app_id,manifest_json,manifest_signature,approval_signature
FROM server_app_manifests
ORDER BY app_id
`)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	values := make([]catalog.SignedAppRegistrationRequest, 0, int(int64(len(allowed))))
	for rows.Next() {
		appID := ""
		manifestJSON := ""
		signature := ""
		approval := ""
		result.Error = rows.Scan(&appID, &manifestJSON, &signature, &approval)
		if result.Error != nil {
			return result
		}
		if !allowed[strings.ToLower(appID)] {
			continue
		}
		var value catalog.SignedAppRegistrationRequest
		err := json.Unmarshal([]byte(manifestJSON), &value.Manifest)
		if err != nil {
			result.Error = fmt.Errorf("decode stored manifest %q: %w", appID, err)
			return result
		}
		value.ManifestSignature = signature
		value.ApprovalSignature = approval
		values = append(values, value)
	}
	result.Error = rows.Err()
	if result.Error == nil {
		result.Value = values
	}
	return result
}

func meshAppsImport(database *sql.DB, ctx context.Context, registryKey ed25519.PublicKey, meshPolicy protocol.NodeSyncPolicy, registrations []catalog.SignedAppRegistrationRequest, convertError authn.ConvertError) MeshAppsImportResult {
	return importSignedApps(database, ctx, registryKey, meshPolicy, registrations, convertError, func(value catalog.AppManifest, data []byte, hash, signature, approval string) error {
		return appStoreUpsertSignedManifest(database, ctx, value, data, hash, signature, approval)
	})
}

func importSignedApps(database importQueries, ctx context.Context, registryKey ed25519.PublicKey, meshPolicy protocol.NodeSyncPolicy, registrations []catalog.SignedAppRegistrationRequest, convertError authn.ConvertError, save func(catalog.AppManifest, []byte, string, string, string) error) MeshAppsImportResult {
	var result MeshAppsImportResult
	if !meshPolicyIncludesData(&meshPolicy, "app_registry") {
		return result
	}
	allowed := settings.SetsNormalize(meshPolicy.Apps)
	var applied = 0
	for _, value := range registrations {
		catalog.ManifestNormalize(&value.Manifest)
		if !allowed[strings.ToLower(value.Manifest.AppID)] {
			result.Error = fmt.Errorf("app %q exceeds mesh policy", value.Manifest.AppID)
			return result
		}
		problem := catalog.ManifestValidate(value.Manifest,
			time.Now().Unix())
		if problem != "" {
			result.Error = fmt.Errorf("invalid mesh app %q: %w", value.Manifest.AppID, errors.New(problem))
			return result
		}
		verified := catalog.Verify(value, registryKey)
		err := convertError(verified.Authentication)
		if err != nil {
			result.Error = fmt.Errorf("verify mesh app %q: %w", value.Manifest.AppID, err)
			return result
		}
		current := meshAppsLoadVersion(database, ctx, value.Manifest.AppID)
		result.Error = current.Error
		if result.Error != nil {
			return result
		}
		if current.Found && value.Manifest.ManifestVersion < current.Value.Version {
			continue
		}
		if current.Found && value.Manifest.ManifestVersion == current.Value.Version {
			if verified.Hash == current.Value.Hash {
				continue
			}
			installed := appStoreInstalledSequence(database, ctx, value.Manifest.AppID)
			result.Error = installed.Error
			if result.Error != nil {
				return result
			}
			if value.Manifest.ManifestSequence < installed.Value {
				continue
			}
			if value.Manifest.ManifestSequence == installed.Value {
				result.Error = fmt.Errorf("conflicting app manifest %q at version %d", value.Manifest.AppID, int(current.Value.Version))
				return result
			}
		}
		result.Error = save(value.Manifest, verified.Value, verified.Hash, value.ManifestSignature, value.ApprovalSignature)
		if result.Error != nil {
			return result
		}
		applied++
	}
	result.Value = applied
	return result
}

func meshAppsLoadVersion(database importQueries, ctx context.Context, appID string) ManifestVersionResult {
	var result ManifestVersionResult
	var value ManifestVersion
	row := database.QueryRowContext(ctx, "SELECT manifest_version,manifest_hash\nFROM server_app_manifests\nWHERE app_id=?1\n", appID)
	err := row.Scan(&value.Version, &value.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return result
	}
	result.Error = err
	if err == nil {
		result.Value = value
		result.Found = true
	}
	return result
}
