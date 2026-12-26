# Signed encrypted sync profile

Run from the server checkout with the bundled SQLite driver and liboqs build prerequisites.

```sh
GOMAXPROCS=2 make -f Makefile test TEST_PACKAGES=./internal/server 'TEST_FLAGS=-tags=sync_profile -p=2 -count=3 -v -run=^TestEncryptedSyncProfile'
```

Each repetition opens a fresh temporary store. The test seeds 25,000 records at versions 1–25,000 in one private collection, then checks each ID and ciphertext through 200-record Zstd pages. It replays each decoded response through the JSON and JSON+Zstd writers outside the handler timer. Both directions now verify real ML-DSA-44 account and Ed25519 device signatures. The earlier profile at `6c1c03e` used a recording account verifier, so its times are not directly comparable.

Eight goroutines share one account, registered device and bearer. A barrier releases eight pre-signed protocol 6 POSTs to `/api/v1/sync`, each with 200 distinct new records, since version 25,000 and a 200-record response limit. Payloads are raw URL-base64 of 1,536 pseudorandom bytes per record (Go `math/rand` seeds 407 for the library and 408 for uploads). Keys and request expiries vary. The harness requires HTTP 200 and 200 applied records per request, then reads all 1,600 rows by account, collection and ID and compares key ID, nonce and ciphertext.

Wall time runs from barrier release through the last worker. Individual handler times include authentication, sync work and JSON response generation. Request creation, signing, response checks and database verification are outside the timer. This is an in-process `httptest` workload with synthetic ciphertext and a warm store. It excludes client encryption, networking, TLS and production traffic variation.

## Matched batch measurements

On Linux/amd64 with Go 1.27.4, SQLite 3.51.3 and the command above, median upload wall time fell from **924.60 to 243.75 ms** (74% lower). The baseline used the `e4b09bb` sync path with the same probes and SQL moved verbatim into a constant. The change prepares that SQL once per multi-record transaction. Every execution still allocates a version and runs the same conflict predicate and triggers. The separate replica preview files do not participate in this path.

All six untraced runs used a 117,563,392-byte logical database after seeding, one pooled connection, synchronous=1 and a 1,000-page automatic WAL checkpoint threshold. Each verified 25,000 downloads and 1,600 stored uploads. The three repetitions per version ran consecutively on a shared machine. Ranges overlap and the unchanged download path also varies substantially. These are local observations, not a production speedup estimate.

| Path | Upload wall ms | Aggregate pool wait ms | Download handlers ms | JSON ms | Zstd alone ms | JSON + Zstd ms |
|---|---:|---:|---:|---:|---:|---:|
| Before 1 | 924.60 | 2797 | 913.65 | 59.61 | 149.58 | 186.93 |
| Before 2 | 927.95 | 3194 | 698.73 | 76.36 | 170.28 | 230.22 |
| Before 3 | 543.09 | 2077 | 375.65 | 38.69 | 101.58 | 137.43 |
| After 1 | 164.06 | 517 | 390.10 | 36.16 | 105.45 | 133.26 |
| After 2 | 243.75 | 779 | 1601.70 | 59.06 | 146.12 | 188.97 |
| After 3 | 727.80 | 2759 | 685.77 | 60.68 | 140.03 | 180.50 |

The post-verification probe prepares and closes the actual upsert without executing it. Before the change, the median cost for 1,600 preparations was 360.18 ms versus 1.93 ms for eight. The same probe after the change measured 391.89 and 1.91 ms. This isolates the repeated setup cost but cannot explain every millisecond of the wall-time difference. `DB.Stats()` waits overlap across workers. Download pool wait was zero.

The Zstd-only replay feeds already encoded JSON through the production encoder lease, including acquisition, write, close and release. The separate writer replays include the recorder. All checks compared exact bytes (55,308,115 raw and 38,767,147 compressed per run). Independent replay times need not add up.

## SQLite locks and checkpoints

Run a separate diagnostic on Linux for each version. Keep traced times out of the table above.

```sh
GOMAXPROCS=2 make -f Makefile test TEST_PACKAGES=./internal/server 'TEST_FLAGS=-tags=sync_profile -p=2 -count=1 -v -run=^TestEncryptedSyncProfile -exec="strace -f -ttt -T -e trace=fcntl,fdatasync -o $(TMPDIR)/sync.trace"'
```

Filter trace column two to each logged Unix nanosecond window converted to seconds. Sum the durations in angle brackets for `F_SETLK` calls and count failures. For the SQLite Unix WAL shared-memory file, pair each successful one-byte `F_WRLCK` at offset 121 (checkpoint lock) with its `F_UNLCK`. Sum from acquisition return to unlock entry. The download window includes signing, verification and replay. The upload window excludes both manual PASSIVE calls, the NOOP sample and the deliberate competing writer.

| Window | Lock calls | Failed | Lock syscall ms | Automatic checkpoints | Checkpoint lock held ms |
|---|---:|---:|---:|---:|---:|
| Before download | 8006 | 0 | 21.31 | 1 | 6.90 |
| After download | 8006 | 0 | 28.32 | 1 | 5.06 |
| Before upload | 3730 | 0 | 9.92 | 2 | 97.18 |
| After upload | 3730 | 0 | 9.58 | 2 | 52.54 |

These nonblocking calls showed no OS lock contention. The single connection serializes handlers before SQLite. Checkpoint holds include I/O, nested lock calls, scheduling and tracer overhead while the connection is occupied. They estimate checkpoint stalls and cannot be added to syscall time or attributed to the optimization. In the separate positive control a second connection reached SQLITE_BUSY after about five seconds, then acquired the writer in 8–23 µs after rollback in untraced runs. No checkpoint or durability settings changed.

`TestEncryptedBatchRollbackAndConflict` under `sync_profile` checks quota rollback, stale duplicate handling, applied count and version order on retry.

## Follow-up on version allocation

Starting from `ea8c94f`, the prepared upsert still needed three SQL statements per record to allocate a version. Account setup already creates the sync state row. Multi-record sync now increments that row once with `UPDATE … RETURNING` inside the existing write transaction and assigns the range in input order. This reduces version allocation from 4,800 SQL statements to eight for this workload. A stale write consumes its position. Rollback discards the entire reservation. Single-record and delegated writes retain their existing allocation path.

The profile command above now checks all eight disjoint version ranges, record order and the final account version of 26,600. After verification it replays each 200-record batch twice under new IDs, alternating which allocator runs first. Each pass starts a transaction, prepares the same upsert, times allocation and execution, then rolls back. The separate allocation probe measures only the version operations. All durations below are totals for 1,600 records in milliseconds.

| Run | Write loop per record allocation | Write loop batch allocation | Allocation alone per record | Allocation alone per batch |
|---|---:|---:|---:|---:|
| 1 | 71.07 | 37.72 | 20.41 | 0.104 |
| 2 | 53.69 | 32.93 | 20.30 | 0.111 |
| 3 | 63.50 | 36.08 | 27.33 | 0.194 |

Median write-loop time fell **43%**, from 63.50 to 36.08 ms. The paired measurement excludes authentication, preparation, commit and checkpoint time. In separate signed handler runs, upload wall times were 942.61, 1,017.08 and 2,109.99 ms before the change and 106.63, 128.79 and 167.31 ms after it. The final runs with the paired probe after verification took 113.18, 273.82 and 417.12 ms for uploads. Machine load varied substantially across those runs, so the wall-time difference cannot be attributed to version allocation alone.
