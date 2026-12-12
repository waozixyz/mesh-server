package ledger

import (
	"context"
	"database/sql"

	"mesh/internal/dbutil"
	"mesh/internal/protocol"
)

type AssetsResult struct {
	Value []protocol.TokenAsset
	Error error
}

type tokenAssetsExecResult struct {
	Value sql.Result
	Error error
}

type tokenAssetsRowsResult struct {
	Value *sql.Rows
	Error error
}

func tokenAssetsQuery(database *sql.DB, ctx context.Context, query string) tokenAssetsRowsResult {
	var result tokenAssetsRowsResult
	result.Value, result.Error = database.QueryContext(ctx, query)
	return result
}

func tokenAssetsExecute(database *sql.DB, ctx context.Context, query string) tokenAssetsExecResult {
	var result tokenAssetsExecResult
	result.Value, result.Error = database.ExecContext(ctx, query)
	return result
}

func TokenAssetsList(database *sql.DB, ctx context.Context) AssetsResult {
	var result AssetsResult
	queried := tokenAssetsQuery(database, ctx, "SELECT issuer_id,asset_id,display_name,decimals,status\nFROM token_assets\nORDER BY issuer_id,asset_id")
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer dbutil.IgnoreCleanupError(rows.Close)
	var values []protocol.TokenAsset
	for rows.Next() {
		var item protocol.TokenAsset
		result.Error = rows.Scan(&item.IssuerID, &item.AssetID, &item.DisplayName, &item.Decimals, &item.Status)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Value = values
	result.Error = rows.Err()
	return result
}

func TokenAssetsSeed(database *sql.DB, ctx context.Context) error {
	result := tokenAssetsExecute(database, ctx, `INSERT INTO token_assets(issuer_id,asset_id,display_name,decimals,status)
VALUES('waozi','waozi:token','Dew',6,'active')
ON CONFLICT(asset_id) DO UPDATE SET
    issuer_id=excluded.issuer_id,
    display_name=excluded.display_name,
    decimals=excluded.decimals,
    status=excluded.status,
    updated_at=CURRENT_TIMESTAMP
`)
	return result.Error
}
