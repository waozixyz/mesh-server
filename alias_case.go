package main

type DisplayResult struct {
	Saved bool
	Alias string
	Error Error
}

func aliasCaseSaveDisplay(database *Database, context Context, account string, value string) DisplayResult {
	var result DisplayResult
	for it_index := int64(0); it_index < int64(len(value)); it_index++ {
		octet := value[it_index]
		if octet > 127 {
			return result
		}
	}
	trimmed := wireTextTrimSpace(value)
	display := wireTextTrimPrefix(wireTextTrimPrefix(trimmed, "@"), "@")
	canonical := accountAliasNormalizeAccountAlias(display)
	if canonical == "" {
		return result
	}
	opened := sqlBegin(database, context, nil)
	result.Error = opened.Error
	if result.Error != nil {
		return result
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	current := ""
	arguments := [1]any{account}
	destinations := [1]any{&current}
	result.Error = sqlScanRow(sqlQueryRowTx(transaction, context, "SELECT COALESCE(alias,'') FROM server_users WHERE user_id_hash=?1", arguments[:1:1]),
		destinations[:1:1])
	if errorsIs(result.Error, sqlNoRows()) {
		result.Error = nil
		return result
	}
	if result.Error != nil || current == "" || accountAliasNormalizeAccountAlias(current) != canonical {
		return result
	}
	values := []any{account, display}
	updated := sqlExecTx(transaction, context, "UPDATE server_users SET alias=?2 WHERE user_id_hash=?1", values)
	result.Error = updated.Error
	if result.Error != nil {
		return result
	}
	result.Error = sqlCommit(transaction)
	result.Saved = result.Error == nil
	result.Alias = display
	return result
}

func aliasCaseEnsure(database *Database, context Context) Error {
	opened := sqlBegin(database, context, nil)
	if opened.Error != nil {
		return opened.Error
	}
	transaction := opened.Value
	defer ignoreCleanupError(transaction.Rollback)
	statements := aliasCaseSchemaBuild()
	if statements.Count == 0 {
		return errorsNew("could not build alias ownership migration")
	}
	var value_3 = statements.Data[0:statements.Count]
	written := sqlExecTx(transaction, context, string(value_3), nil)
	if written.Error != nil {
		return written.Error
	}
	return sqlCommit(transaction)

}
