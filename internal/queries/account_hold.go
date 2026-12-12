package queries

var HeldTables = `WITH RECURSIVE
edges(child, parent) AS (
    SELECT tables.name, keys."table"
    FROM sqlite_master AS tables, pragma_foreign_key_list(tables.name, 'main') AS keys
    WHERE tables.type='table' AND keys.on_delete='CASCADE'
),
reached(name, depth) AS (
    SELECT 'server_users', 0
    UNION
    SELECT edges.child, reached.depth+1
    FROM edges JOIN reached ON edges.parent=reached.name
    WHERE reached.depth<16 AND edges.child<>'server_storage_usage'
)
SELECT name FROM reached GROUP BY name ORDER BY MAX(depth), name
`
var HoldCondition = `SELECT COALESCE(group_concat(clause, ' OR '), '') FROM (
    SELECT 'EXISTS(SELECT 1 FROM held."' || keys."table" || '" AS parent WHERE ' ||
        group_concat('parent."' || keys."to" || '"=item."' || keys."from" || '"', ' AND ') || ')' AS clause
    FROM pragma_foreign_key_list(?1, 'main') AS keys
    WHERE keys.on_delete='CASCADE'
      AND EXISTS(SELECT 1 FROM held.sqlite_master WHERE type='table' AND name=keys."table")
    GROUP BY keys.id
)
`
var RestoreColumns = `SELECT COALESCE(group_concat('"' || kept.name || '"', ','), '')
FROM pragma_table_info(?1, 'held') AS kept
WHERE EXISTS(SELECT 1 FROM pragma_table_info(?1, 'main') AS live WHERE live.name=kept.name)
`
var RestoreCondition = `SELECT COALESCE(group_concat(clause, ' AND '), '') FROM (
    SELECT '(item."' || MIN(CASE WHEN keys.seq=0 THEN keys."from" END) ||
        '" IS NULL OR EXISTS(SELECT 1 FROM main."' || keys."table" || '" AS parent WHERE ' ||
        group_concat('parent."' || keys."to" || '"=item."' || keys."from" || '"', ' AND ') || '))' AS clause
    FROM pragma_foreign_key_list(?1, 'main') AS keys
    GROUP BY keys.id
)
`
var HeldTable = "SELECT EXISTS(SELECT 1 FROM held.sqlite_master WHERE type='table' AND name=?1)"
var AliasTaken = `UPDATE held.server_users SET alias=NULL
WHERE alias IS NOT NULL AND EXISTS(
    SELECT 1 FROM main.server_users AS other WHERE lower(other.alias)=lower(held.server_users.alias))
`
var HoldRecord = `INSERT INTO server_account_holds(user_id_hash,held_at,purge_after) VALUES(?1,?2,?3)
ON CONFLICT(user_id_hash) DO UPDATE SET held_at=excluded.held_at,purge_after=excluded.purge_after
`
var Attach = "ATTACH DATABASE ?1 AS held"
var Detach = "DETACH DATABASE held"
var HoldExists = "SELECT EXISTS(SELECT 1 FROM server_account_holds WHERE user_id_hash=?1)"
var ReleaseHold = "DELETE FROM server_account_holds WHERE user_id_hash=?1"
var DueHold = "SELECT user_id_hash FROM server_account_holds WHERE purge_after<=?1 ORDER BY purge_after,user_id_hash LIMIT 1"
var ReleaseDueHold = "DELETE FROM server_account_holds WHERE user_id_hash=?1 AND purge_after<=?2"
