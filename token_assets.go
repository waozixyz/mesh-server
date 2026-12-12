package main

type AssetsResult struct {
	Value []TokenAsset
	Error Error
}

type tokenAssetsExecResult struct {
	Value Result
	Error Error
}

type tokenAssetsRowsResult struct {
	Value *Rows
	Error Error
}

func tokenAssetsQuery(Database *Database, Context Context, Query string) tokenAssetsRowsResult {
	var result tokenAssetsRowsResult
	result.Value, result.Error = Database.QueryContext(Context, Query)
	return result
}

func tokenAssetsExecute(Database *Database, Context Context, Query string) tokenAssetsExecResult {
	var result tokenAssetsExecResult
	result.Value, result.Error = Database.ExecContext(Context, Query)
	return result
}

func tokenAssetsList(database *Database, context Context) AssetsResult {
	var result AssetsResult
	queried := tokenAssetsQuery(database, context, "SELECT issuer_id,asset_id,display_name,decimals,status\nFROM token_assets\nORDER BY issuer_id,asset_id")
	result.Error = queried.Error
	if result.Error != nil {
		return result
	}
	rows := queried.Value
	defer ignoreCleanupError(rows.Close)
	var values []TokenAsset
	for sqlNext(rows) {
		var item TokenAsset
		result.Error = rows.Scan(&item.IssuerID, &item.AssetID, &item.DisplayName, &item.Decimals, &item.Status)
		if result.Error != nil {
			return result
		}
		values = append(values, item)
	}
	result.Value = values
	result.Error = sqlRowsError(rows)
	return result
}

func tokenAssetsSeed(database *Database, context Context) Error {
	result := tokenAssetsExecute(database, context, `INSERT INTO token_assets(issuer_id,asset_id,display_name,decimals,status)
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
