package schema

// Addresses and receipts deliberately survive account deletion. A reused public
// identity must never inherit the former account's receiving address or receipts.
const BitcoinSQL = `
CREATE TABLE IF NOT EXISTS bitcoin_wallet_identity (
 id INTEGER PRIMARY KEY CHECK(id=1), identity TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS bitcoin_account_addresses (
 account_id TEXT PRIMARY KEY, address TEXT NOT NULL UNIQUE,
 wallet_identity TEXT NOT NULL, allocation_id TEXT NOT NULL UNIQUE,
 created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 disabled_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS bitcoin_deposits (
 tx_id TEXT NOT NULL, output_index INTEGER NOT NULL,
 account_id TEXT NOT NULL, amount_atomic INTEGER NOT NULL,
 block_height INTEGER NOT NULL DEFAULT 0, confirmations INTEGER NOT NULL DEFAULT 0,
 status TEXT NOT NULL DEFAULT 'confirming',
 rate_atomic_amount INTEGER NOT NULL DEFAULT 0, rate_token_units INTEGER NOT NULL DEFAULT 0,
 token_units INTEGER NOT NULL DEFAULT 0, receipt_id TEXT NOT NULL DEFAULT '',
 generation INTEGER NOT NULL DEFAULT 0,
 first_seen_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 confirmed_at TEXT NOT NULL DEFAULT '', credited_at TEXT NOT NULL DEFAULT '',
 updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 PRIMARY KEY(tx_id,output_index)
);
CREATE INDEX IF NOT EXISTS bitcoin_deposits_account ON bitcoin_deposits(account_id,first_seen_at);
CREATE TRIGGER IF NOT EXISTS bitcoin_disable_deleted_account BEFORE DELETE ON server_users
BEGIN
 UPDATE bitcoin_account_addresses SET disabled_at=CURRENT_TIMESTAMP
 WHERE account_id=OLD.user_id_hash AND disabled_at='';
END;
`
