package server

import (
	"context"
	"database/sql"
	"errors"

	"mesh/internal/catalog"
	"mesh/internal/dbutil"
	"mesh/internal/netutil"
)

// Both the standalone store operations and an import transaction read these tables.
type importQueries interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

var errAppNetworkScope = errors.New("app manifest forbids this node network scope")

type peerProgress struct {
	key    string
	cursor string
}

// A peer sends one signed batch. Never expose a partial import if any app,
// record, deletion or name claim in the batch fails validation.
func importPeerBatch(mesh Mesh, ctx context.Context, batch NodeMeshImportRequest, scope netutil.NetworkScope, progress *peerProgress) MeshImportResult {
	for _, app := range batch.Apps {
		if !catalog.AppNetworkAllowed(scope, app.Manifest) {
			return MeshImportResult{Error: errAppNetworkScope}
		}
	}
	tx, err := mesh.Database.BeginTx(ctx, nil)
	if err != nil {
		return MeshImportResult{Error: err}
	}
	defer dbutil.IgnoreCleanupError(tx.Rollback)
	save := func(manifest catalog.AppManifest, data []byte, hash, signature, approval string) error {
		return writeSignedManifest(tx, ctx, manifest, data, hash, signature, approval)
	}
	apps := importSignedApps(tx, ctx, mesh.Configuration.NodeRegistryPublicKey, batch.Policy, batch.Apps, mesh.ConvertError, save)
	if apps.Error != nil {
		return MeshImportResult{Error: apps.Error}
	}
	applied := apps.Value
	if meshPolicyIncludesData(&batch.Policy, "encrypted_records") {
		matchers := collectionScopeLoad(tx, ctx)
		if matchers.Error != nil {
			return MeshImportResult{Error: matchers.Error}
		}
		records := importRecords(tx, ctx, batch.Policy, matchers, batch.Records, batch.Deletions, mesh.Configuration.AccountStorageLimitBytes, mesh.Configuration.StoragePlansEnabled)
		if records.Error != nil {
			return records
		}
		applied += records.Value
	}
	if meshPolicyIncludesData(&batch.Policy, "names") {
		names := importMeshNames(tx, ctx, batch.Policy, batch.Spaces, batch.Names)
		if names.Error != nil {
			return MeshImportResult{Error: names.Error}
		}
		applied += names.Value
	}
	// Pulls advance the cursor in the same transaction as the page it describes.
	if progress != nil {
		if err := meshStoreSaveCursor(tx, ctx, progress.key, progress.cursor); err != nil {
			return MeshImportResult{Error: err}
		}
	}
	if err := tx.Commit(); err != nil {
		return MeshImportResult{Error: err}
	}
	return MeshImportResult{Value: applied}
}
