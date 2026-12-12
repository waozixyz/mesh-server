// Original mesh app replication from d0f286e, retained as a regression oracle.
package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"mesh/internal/catalog"
	"mesh/internal/dbutil"
	"mesh/internal/protocol"
	"mesh/internal/settings"
)

type baselineStoredManifestVersion struct {
	Version int
	Hash    string
}

func (s *Store) baselineExportMeshApps(
	ctx context.Context,
	policy protocol.NodeSyncPolicy,
) ([]catalog.SignedAppRegistrationRequest, error) {
	if !meshPolicyIncludesData(&policy, "app_registry") || len(policy.Apps) == 0 {
		return []catalog.SignedAppRegistrationRequest{}, nil
	}

	allowedApps := settings.SetsNormalize(policy.Apps)
	rows, err := s.Database.QueryContext(ctx, `
SELECT app_id,manifest_json,manifest_signature,approval_signature
FROM server_app_manifests
ORDER BY app_id`)
	if err != nil {
		return nil, err
	}
	defer dbutil.IgnoreCleanupError(rows.Close)

	registrations := make([]catalog.SignedAppRegistrationRequest, 0, len(allowedApps))
	for rows.Next() {
		var appID string
		var manifestJSON string
		var manifestSignature string
		var approvalSignature string
		if err := rows.Scan(
			&appID,
			&manifestJSON,
			&manifestSignature,
			&approvalSignature,
		); err != nil {
			return nil, err
		}
		if !allowedApps[strings.ToLower(appID)] {
			continue
		}

		var manifest catalog.AppManifest
		if err := json.Unmarshal([]byte(manifestJSON), &manifest); err != nil {
			return nil, fmt.Errorf("decode stored manifest %q: %w", appID, err)
		}
		registrations = append(registrations, catalog.SignedAppRegistrationRequest{
			Manifest:          manifest,
			ManifestSignature: manifestSignature,
			ApprovalSignature: approvalSignature,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return registrations, nil
}

func (s *Server) baselineImportMeshApps(
	ctx context.Context,
	policy protocol.NodeSyncPolicy,
	registrations []catalog.SignedAppRegistrationRequest,
) (int, error) {
	if !meshPolicyIncludesData(&policy, "app_registry") {
		return 0, nil
	}

	allowedApps := settings.SetsNormalize(policy.Apps)
	applied := 0
	for _, registration := range registrations {
		catalog.ManifestNormalize(&registration.Manifest)
		if !allowedApps[strings.ToLower(registration.Manifest.AppID)] {
			return 0, fmt.Errorf("app %q exceeds mesh policy", registration.Manifest.AppID)
		}
		if problem := catalog.ManifestValidate(registration.Manifest, time.Now().Unix()); problem != "" {
			return 0, fmt.Errorf("invalid mesh app %q: %w", registration.Manifest.AppID, errors.New(problem))
		}

		verified := catalog.Verify(registration, s.Cfg.NodeRegistryPublicKey)
		manifestBytes, manifestHash, err := verified.Value, verified.Hash, baselineAuthenticationError(verified.Authentication)
		if err != nil {
			return 0, fmt.Errorf("verify mesh app %q: %w", registration.Manifest.AppID, err)
		}

		current, found, err := s.Store.baselineLoadManifestVersion(ctx, registration.Manifest.AppID)
		if err != nil {
			return 0, err
		}
		if found && registration.Manifest.ManifestVersion < current.Version {
			continue
		}
		if found && registration.Manifest.ManifestVersion == current.Version {
			if manifestHash != current.Hash {
				return 0, fmt.Errorf(
					"conflicting app manifest %q at version %d",
					registration.Manifest.AppID,
					current.Version,
				)
			}
			continue
		}

		if err := appStoreUpsertSignedManifest(s.Store.Database,
			ctx,
			registration.Manifest,
			manifestBytes,
			manifestHash,
			registration.ManifestSignature,
			registration.ApprovalSignature,
		); err != nil {
			return 0, err
		}
		applied++
	}
	return applied, nil
}

func (s *Store) baselineLoadManifestVersion(
	ctx context.Context,
	appID string,
) (baselineStoredManifestVersion, bool, error) {
	var current baselineStoredManifestVersion
	err := s.Database.QueryRowContext(ctx, `
SELECT manifest_version,manifest_hash
FROM server_app_manifests
WHERE app_id=?1`, appID).Scan(&current.Version, &current.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return baselineStoredManifestVersion{}, false, nil
	}
	if err != nil {
		return baselineStoredManifestVersion{}, false, err
	}
	return current, true, nil
}
