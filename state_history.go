package main

import "strings"

type MatchResult struct {
	Value bool
	Error Error
}

func stateHistoryRecord(database *Database, context Context, userID string, version int64, hash string) Error {
	if version <= 0 || hash == "" {
		return nil
	}
	arguments := [3]any{userID, version, strings.ToLower(hash)}
	written := sqlExec(database, context, `
INSERT INTO server_state_hashes(user_id_hash,server_version,state_hash)
VALUES(?1,?2,?3)
ON CONFLICT(user_id_hash,server_version) DO UPDATE SET state_hash=excluded.state_hash`, arguments[:3:3])
	if written.Error != nil {
		return written.Error
	}
	bounds := [2]any{userID, 256}
	pruned := sqlExec(database, context, `
DELETE FROM server_state_hashes
WHERE user_id_hash=?1 AND server_version <= (
    SELECT server_version FROM server_state_hashes WHERE user_id_hash=?1
    ORDER BY server_version DESC LIMIT 1 OFFSET ?2)`, bounds[:2:2])
	return pruned.Error
}

func stateHistoryMatches(database *Database, context Context, userID string, version int64, hash string) MatchResult {
	var result MatchResult
	if version <= 0 || hash == "" {
		return result
	}
	var found = 0
	arguments := [3]any{userID, version, hash}
	destinations := [1]any{&found}
	row := sqlQueryRow(database, context, `
SELECT EXISTS(SELECT 1 FROM server_state_hashes
WHERE user_id_hash=?1 AND server_version=?2 AND state_hash=lower(?3))`, arguments[:3:3])
	result.Error = sqlScanRow(row, destinations[:1:1])
	result.Value = result.Error == nil && found != 0
	return result
}
