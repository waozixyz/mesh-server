# Signed encrypted sync profile

Run from the server checkout with the bundled SQLite driver and liboqs build prerequisites.

```sh
GOMAXPROCS=2 make -f Makefile test TEST_PACKAGES=./internal/server 'TEST_FLAGS=-tags=sync_profile -p=2 -count=3 -v -run=^TestEncryptedSyncProfile'
```

Each repetition opens a fresh temporary store. The test seeds 25,000 records at versions 1–25,000 in one private collection, then checks each ID and ciphertext through 200-record Zstd pages. It replays each decoded response through the JSON and JSON+Zstd writers outside the handler timer. Both directions now verify real ML-DSA-44 account and Ed25519 device signatures. The earlier profile at `6c1c03e` used a recording account verifier, so its times are not directly comparable.

Eight goroutines share one account, registered device and bearer. A barrier releases eight pre-signed protocol 6 POSTs to `/api/v1/sync`, each with 200 distinct new records, since version 25,000 and a 200-record response limit. Payloads are raw URL-base64 of 1,536 pseudorandom bytes per record (Go `math/rand` seeds 407 for the library and 408 for uploads). Keys and request expiries vary. The harness requires HTTP 200 and 200 applied records per request, then reads all 1,600 rows by account, collection and ID and compares key ID, nonce and ciphertext.

Wall time runs from barrier release through the last worker. Individual handler times include authentication, sync work and JSON response generation. Request creation, signing, response checks and database verification are outside the timer. This is an in-process `httptest` workload with synthetic ciphertext and a warm store. It excludes client encryption, networking, TLS and production traffic variation.

## Local measurements

Linux/amd64, Go 1.27.4, GOMAXPROCS 2, go-sqlite3 v1.14.42, SQLite 3.51.3. All three sequential runs passed. Median upload wall time was **605.28 ms**. The spread across three runs limits performance comparisons.

| Run | Download handlers (ms) | Upload wall (ms) | Upload handler range (ms) | Pool waits during uploads | Aggregate pool wait (s) |
|---|---:|---:|---:|---:|---:|
| 1 | 427.75 | 529.24 | 68.61–521.71 | 1,719 | 1.893 |
| 2 | 401.15 | 605.28 | 86.39–603.01 | 1,748 | 2.112 |
| 3 | 908.28 | 1,191.31 | 148.42–1,181.93 | 1,753 | 4.006 |

`database/sql` reports one allowed connection. `DB.Stats()` deltas count waits for that connection across all calls, including repeated acquisitions within each request. Wait durations overlap and can exceed wall time. Download pool wait was zero. Median separate download replay took 42.22 ms for JSON and 146.32 ms with Zstd (55,308,115 and 38,767,147 bytes respectively).

### Independent SQLite observations

| Run | Pre-upload PASSIVE (ms) | Post-upload NOOP frames / backfilled | Post-upload PASSIVE (ms) | Held writer to SQLITE_BUSY (s) | Retry after rollback (µs) |
|---|---:|---:|---:|---:|---:|
| 1 | 3.80 | 11 / 0 | 2.04 | 5.005 | 12.87 |
| 2 | 28.85 | 3 / 0 | 11.20 | 5.008 | 17.68 |
| 3 | 5.37 | 3 / 0 | 22.07 | 5.010 | 9.97 |

The initial `PRAGMA wal_checkpoint(PASSIVE)` establishes a checkpointed baseline (357/357 frames each time). Immediately after the workers finish, `wal_checkpoint(NOOP)` samples the current WAL without copying frames. A separate PASSIVE then reports 11/11, 3/3 and 3/3. All checkpoint busy flags were zero. The counters describe the current WAL and can reset on reuse. The observed automatic threshold was 1,000 pages. Neither these snapshots nor the elapsed manual calls reveal how often automatic checkpoints ran or how long they stalled a handler.

The single pool connection serializes database access by the handlers. Only after verification does the test open a separate SQLite connection to the same file. With both connections checked out, the store holds `BEGIN IMMEDIATE` until the contender returns `SQLITE_BUSY` at its observed 5,000 ms busy timeout. The same contender retries successfully after rollback. These are elapsed SQL calls under deliberately imposed contention and subsequent release. They include driver overhead and cannot quantify SQLite lock wait inside uploads. No sleeps or latency thresholds determine success.
