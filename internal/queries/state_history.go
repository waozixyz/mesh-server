package queries

const HistoryLimit = 256

var PruneSQL = `
DELETE FROM server_state_hashes
WHERE user_id_hash=?1 AND server_version <= (
    SELECT server_version FROM server_state_hashes WHERE user_id_hash=?1
    ORDER BY server_version DESC LIMIT 1 OFFSET ?2)`
var MatchSQL = `
SELECT EXISTS(SELECT 1 FROM server_state_hashes
WHERE user_id_hash=?1 AND server_version=?2 AND state_hash=lower(?3))`
