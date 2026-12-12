package main

type AccountKeyResult struct {
	Value []byte
	Found bool
	Error Error
}

func accountKeysPublicKey(database *Database, context Context, accountID string) AccountKeyResult {
	var result AccountKeyResult
	var key []byte
	row := database.QueryRowContext(context, "SELECT public_key FROM server_users WHERE user_id_hash=?1", accountID)
	err := row.Scan(&key)
	if errorsIs(err, sqlNoRows()) {
		return result
	}
	if err != nil {
		result.Error = err
		return result
	}
	result.Value = key
	result.Found = true
	return result
}
