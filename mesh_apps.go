package main

import (
	"fmt"
	"strings"
)

type ManifestVersion struct {
	Version int
	Hash    string
}

type ManifestVersionResult struct {
	Value ManifestVersion
	Found bool
	Error Error
}

type MeshAppsExportResult struct {
	Value []SignedAppRegistrationRequest
	Error Error
}

type MeshAppsImportResult struct {
	Value int
	Error Error
}

type meshAppsRowsResult struct {
	Value *Rows
	Error Error
}

func meshAppsQuery(Database *Database, Context Context, Query string) meshAppsRowsResult {
	var result meshAppsRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query)
	return result
}

var VersionSQL = "SELECT manifest_version,manifest_hash\nFROM server_app_manifests\nWHERE app_id=?1\n"

func meshAppsExport(database *Database, context Context, meshPolicy NodeSyncPolicy) MeshAppsExportResult {
	var result MeshAppsExportResult
	if !meshPolicyIncludesData(&meshPolicy, "app_registry") || len(meshPolicy.Apps) == 0 {
		result.Value = make([]SignedAppRegistrationRequest, 0)
		return result
	}
	allowed := setsNormalize(meshPolicy.Apps)
	queried := meshAppsQuery(database, context, `SELECT app_id,manifest_json,manifest_signature,approval_signature
FROM server_app_manifests
ORDER BY app_id
`)
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	value_4 := int64(len(allowed))
	values := make([]SignedAppRegistrationRequest, 0, int(value_4))
	for sqlNext(rows) {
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
		var value SignedAppRegistrationRequest
		err := jsonUnmarshal([]byte(manifestJSON), &value.Manifest)
		if err != nil {
			result.Error = fmt.Errorf("decode stored manifest %q: %w", appID, err)
			return result
		}
		value.ManifestSignature = signature
		value.ApprovalSignature = approval
		values = append(values, value)
	}
	result.Error = sqlRowsError(rows)
	if result.Error == nil {
		result.Value = values
	}
	return result
}

func meshAppsImport(database *Database, context Context, registryKey Ed25519PublicKey, meshPolicy NodeSyncPolicy, registrations []SignedAppRegistrationRequest, convertError ConvertError) MeshAppsImportResult {
	return importSignedApps(database, context, registryKey, meshPolicy, registrations, convertError, func(value AppManifest, data []byte, hash, signature, approval string) error {
		return appStoreUpsertSignedManifest(database, context, value, data, hash, signature, approval)
	})
}

func importSignedApps(database importQueries, context Context, registryKey Ed25519PublicKey, meshPolicy NodeSyncPolicy, registrations []SignedAppRegistrationRequest, convertError ConvertError, save func(AppManifest, []byte, string, string, string) error) MeshAppsImportResult {
	var result MeshAppsImportResult
	if !meshPolicyIncludesData(&meshPolicy, "app_registry") {
		return result
	}
	allowed := setsNormalize(meshPolicy.Apps)
	var applied = 0
	for _, value := range registrations {
		manifestNormalize(&value.Manifest)
		if !allowed[strings.ToLower(value.Manifest.AppID)] {
			result.Error = fmt.Errorf("app %q exceeds mesh policy", value.Manifest.AppID)
			return result
		}
		problem := manifestValidate(value.Manifest,
			timeUnix(timeNow()))
		if problem != "" {
			result.Error = fmt.Errorf("invalid mesh app %q: %w", value.Manifest.AppID, errorsNew(problem))
			return result
		}
		verified := appRegistrationVerify(value, registryKey)
		err := convertError(verified.Authentication)
		if err != nil {
			result.Error = fmt.Errorf("verify mesh app %q: %w", value.Manifest.AppID, err)
			return result
		}
		current := meshAppsLoadVersion(database, context, value.Manifest.AppID)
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
			installed := appStoreInstalledSequence(database, context, value.Manifest.AppID)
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

func meshAppsLoadVersion(database importQueries, context Context, appID string) ManifestVersionResult {
	var result ManifestVersionResult
	var value ManifestVersion
	row := database.QueryRowContext(context, "SELECT manifest_version,manifest_hash\nFROM server_app_manifests\nWHERE app_id=?1\n", appID)
	err := row.Scan(&value.Version, &value.Hash)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	result.Error = err
	if err == nil {
		result.Value = value
		result.Found = true
	}
	return result
}
