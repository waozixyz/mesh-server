package main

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

func aliasCaseSchemaBuild() byteBuffer {
	var sql byteBuffer
	var value_1 [15]string
	value_1[0] = `CREATE TABLE IF NOT EXISTS server_alias_case_collisions (
 account_id TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 previous_alias TEXT NOT NULL,
 normalized_alias TEXT NOT NULL,
 retained_account_id TEXT NOT NULL,
 account_created_at TEXT NOT NULL,
 cleared_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(account_id,previous_alias)
)
`
	value_1[1] = ";\n"
	value_1[2] = `WITH named AS (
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
	value_1[3] = "\n"
	value_1[4] = "INSERT OR IGNORE INTO server_alias_case_collisions(account_id,previous_alias,normalized_alias,retained_account_id,account_created_at) SELECT user_id_hash,alias,canonical,keeper,created_at FROM ranked WHERE position>1"
	value_1[5] = ";\n"
	value_1[6] = `WITH named AS (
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
	value_1[7] = "\n"
	value_1[8] = "UPDATE server_users SET alias=NULL WHERE user_id_hash IN (SELECT user_id_hash FROM ranked WHERE position>1)"
	value_1[9] = ";\n"
	value_1[10] = "UPDATE server_users SET alias=NULLIF(trim(alias,char(9,10,11,12,13,32)),'') WHERE alias IS NOT NULL AND length(alias)=length(CAST(alias AS BLOB))"
	value_1[11] = ";\n"
	value_1[12] = "CREATE UNIQUE INDEX IF NOT EXISTS server_users_alias_case_unique ON server_users("
	value_1[13] = "CASE WHEN length(alias)=length(CAST(alias AS BLOB)) THEN lower(trim(alias,char(9,10,11,12,13,32))) ELSE alias END"
	value_1[14] = ") WHERE alias IS NOT NULL AND alias<>'';"
	parts := value_1
	for _, part := range parts {
		if !sql.appendText(part) {
			var value_10 byteBuffer
			return value_10
		}
	}
	return sql

}
