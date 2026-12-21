package schema

// AccountPasswordSQL adds the password credential tables. A credential and its
// grants belong to the account and leave with it; failure windows are keyed by
// sign-in name so unknown names are throttled exactly like real ones.
var AccountPasswordSQL = `
CREATE TABLE IF NOT EXISTS server_account_passwords (
 user_id_hash TEXT PRIMARY KEY REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 salt TEXT NOT NULL,
 verifier TEXT NOT NULL,
 version INTEGER NOT NULL,
 operation_id TEXT NOT NULL,
 created_at INTEGER NOT NULL,
 updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS server_account_password_grants (
 grant_hash TEXT PRIMARY KEY,
 user_id_hash TEXT NOT NULL REFERENCES server_users(user_id_hash) ON DELETE CASCADE,
 client_id TEXT NOT NULL,
 origin TEXT NOT NULL,
 expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS server_account_password_grants_account
ON server_account_password_grants(user_id_hash);
CREATE INDEX IF NOT EXISTS server_account_password_grants_expiry
ON server_account_password_grants(expires_at);
CREATE TABLE IF NOT EXISTS server_account_password_failures (
 subject TEXT PRIMARY KEY,
 window_started INTEGER NOT NULL,
 failures INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS server_account_password_failures_window
ON server_account_password_failures(window_started);
`
