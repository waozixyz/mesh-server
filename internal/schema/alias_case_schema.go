package schema

import "mesh/internal/wire"

var Canonical = "CASE WHEN length(alias)=length(CAST(alias AS BLOB)) THEN lower(trim(alias,char(9,10,11,12,13,32))) ELSE alias END"
var Ranked = `WITH named AS (
 SELECT user_id_hash,alias,created_at,rowid AS insertion_order,
 CASE WHEN length(alias)=length(CAST(alias AS BLOB))
 THEN lower(trim(alias,char(9,10,11,12,13,32))) ELSE alias END AS canonical
 FROM server_users WHERE alias IS NOT NULL
), ranked AS (
 SELECT *, ROW_NUMBER() OVER (
 PARTITION BY canonical ORDER BY COALESCE(julianday(created_at),0),insertion_order) AS position,
 FIRST_VALUE(user_id_hash) OVER (
 PARTITION BY canonical ORDER BY COALESCE(julianday(created_at),0),insertion_order) AS keeper
 FROM named WHERE canonical<>''
)
`
var Audit = `CREATE TABLE IF NOT EXISTS server_alias_case_collisions (
 account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 previous_alias TEXT NOT NULL,
 normalized_alias TEXT NOT NULL,
 retained_account_id TEXT NOT NULL,
 account_created_at TEXT NOT NULL,
 cleared_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(account_id,previous_alias)
)
`
var Archive = "INSERT OR IGNORE INTO server_alias_case_collisions(account_id,previous_alias,normalized_alias,retained_account_id,account_created_at) SELECT user_id_hash,alias,canonical,keeper,created_at FROM ranked WHERE position>1"
var Clear = "UPDATE server_users SET alias=NULL WHERE user_id_hash IN (SELECT user_id_hash FROM ranked WHERE position>1)"
var Normalize = "UPDATE server_users SET alias=NULLIF(trim(alias,char(9,10,11,12,13,32)),'') WHERE alias IS NOT NULL AND length(alias)=length(CAST(alias AS BLOB))"

func AliasCaseSchemaBuild() wire.Buffer {
	var sql wire.Buffer
	var parts [15]string
	parts[0] = `CREATE TABLE IF NOT EXISTS server_alias_case_collisions (
 account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 previous_alias TEXT NOT NULL,
 normalized_alias TEXT NOT NULL,
 retained_account_id TEXT NOT NULL,
 account_created_at TEXT NOT NULL,
 cleared_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(account_id,previous_alias)
)
`
	parts[1] = ";\n"
	parts[2] = `WITH named AS (
 SELECT user_id_hash,alias,created_at,rowid AS insertion_order,
 CASE WHEN length(alias)=length(CAST(alias AS BLOB))
 THEN lower(trim(alias,char(9,10,11,12,13,32))) ELSE alias END AS canonical
 FROM server_users WHERE alias IS NOT NULL
), ranked AS (
 SELECT *, ROW_NUMBER() OVER (
 PARTITION BY canonical ORDER BY COALESCE(julianday(created_at),0),insertion_order) AS position,
 FIRST_VALUE(user_id_hash) OVER (
 PARTITION BY canonical ORDER BY COALESCE(julianday(created_at),0),insertion_order) AS keeper
 FROM named WHERE canonical<>''
)
`
	parts[3] = "\n"
	parts[4] = "INSERT OR IGNORE INTO server_alias_case_collisions(account_id,previous_alias,normalized_alias,retained_account_id,account_created_at) SELECT user_id_hash,alias,canonical,keeper,created_at FROM ranked WHERE position>1"
	parts[5] = ";\n"
	parts[6] = `WITH named AS (
 SELECT user_id_hash,alias,created_at,rowid AS insertion_order,
 CASE WHEN length(alias)=length(CAST(alias AS BLOB))
 THEN lower(trim(alias,char(9,10,11,12,13,32))) ELSE alias END AS canonical
 FROM server_users WHERE alias IS NOT NULL
), ranked AS (
 SELECT *, ROW_NUMBER() OVER (
 PARTITION BY canonical ORDER BY COALESCE(julianday(created_at),0),insertion_order) AS position,
 FIRST_VALUE(user_id_hash) OVER (
 PARTITION BY canonical ORDER BY COALESCE(julianday(created_at),0),insertion_order) AS keeper
 FROM named WHERE canonical<>''
)
`
	parts[7] = "\n"
	parts[8] = "UPDATE server_users SET alias=NULL WHERE user_id_hash IN (SELECT user_id_hash FROM ranked WHERE position>1)"
	parts[9] = ";\n"
	parts[10] = "UPDATE server_users SET alias=NULLIF(trim(alias,char(9,10,11,12,13,32)),'') WHERE alias IS NOT NULL AND length(alias)=length(CAST(alias AS BLOB))"
	parts[11] = ";\n"
	parts[12] = "CREATE UNIQUE INDEX IF NOT EXISTS server_users_alias_case_unique ON server_users("
	parts[13] = "CASE WHEN length(alias)=length(CAST(alias AS BLOB)) THEN lower(trim(alias,char(9,10,11,12,13,32))) ELSE alias END"
	parts[14] = ") WHERE alias IS NOT NULL AND alias<>'';"
	for _, part := range parts {
		if !sql.AppendText(part) {
			return wire.Buffer{}
		}
	}
	return sql
}
