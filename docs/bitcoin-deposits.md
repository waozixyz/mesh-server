# Direct Bitcoin deposits

The receiving adapter uses official Electrum 4.9.0 and the audited external
`scripts/electrum/mesh_deposit` plugin. Wallet ownership and issuer accounting
run entirely on the owner server. Remote Electrum servers supply SPV network
data; Omega, a local full node and a desktop wallet are not required. The
watch-only BIP84 account derives the existing server wallet's addresses; private
recovery material remains protected by operations. This replaces the incomplete
Wasabi RPC scan, which lacked a wallet-processing barrier. There is no automatic
backend fallback. Walt merchant payments and Play billing are separate.

`GET /api/v1/tokens/purchases/bitcoin/address` requires the account bearer token.
It returns:

```json
{
  "account_id": "<authenticated account>",
  "asset_id": "waozi:token",
  "network": "mainnet",
  "address": "<permanent wallet-generated bc1q address>",
  "uri": "bitcoin:<address>",
  "rate": {"btc_atomic_units": 1, "token_units": 10750},
  "confirmations_required": 6,
  "minimum_atomic_amount": 1
}
```

The example ratio corresponds to BTC/USD 43000, XMR/USD 400 and 10000 Dew/XMR.
One Dew is 1000000 token units. Both ratio integers are reduced by GCD and must
fit JavaScript's exact integer range. The ratio is computed using the existing
configured Monero funding ratio and independently fresh BTC/USD and XMR/USD
quotes. Credit is `floor(satoshis * token_units / btc_atomic_units)` with integer
arithmetic. Each output keeps its first available rate snapshot across retries
and reorgs. A missing rate leaves the deposit in `awaiting_rate`; a later scan
can price and credit it. There are no fixed purchase amounts or client-supplied
amounts to trust. Below-minimum or sub-microDew outputs are not credited.

`GET /api/v1/tokens/purchases/bitcoin/deposits` requires the same bearer token.
It returns `{"deposits": []}` or up to 100 deposits newest first. Each has `tx_id`,
`output_index`, `account_id`, `amount_atomic` (satoshis), `confirmations`, `status`
and `first_seen_at`. Positive `token_units`, `block_height`, `confirmed_at`,
`credited_at` and the signed `receipt` are included when available. States are
`confirming`, `awaiting_rate`, `below_minimum`, `credited`, `missing`, `reorg_hold`
and `reversed`. Both endpoints return `Cache-Control: private, no-store`.

## Exact wallet contract

The authenticated loopback Electrum daemon loads the external plugin without
modifying upstream code. Supported commands are:

- `mesh_deposit_snapshot` with named parameters `{wallet_path:absolute-path}`.
  Result: `{version:1,network:"mainnet",wallet_id:64hex,synchronized:true,
  complete:true,processed_height:integer,processed_hash:64hex,coins:[...]}`.
  Each coin has `txid`, `index`, integer satoshi `amount`, `address`, boolean
  `confirmed`, integer `confirmations`, and string `spentBy`. An empty complete
  wallet returns `coins:[]`; missing/null coins or incomplete metadata fail closed.
- `mesh_deposit_identity` with `{wallet_path:absolute-path}`. Result:
  `{network:"mainnet",wallet_id:64hex}`. Handing out an address needs only the
  wallet's name, so it does not wait for a snapshot.
- `mesh_deposit_address` with `{wallet_path:absolute-path,label:"mesh-account-…"}`.
  Result: `{address,wallet_id}`. It creates a fresh native SegWit v0 key, labels
  it and saves the native wallet DB before returning. Ambiguous allocations are
  never retried automatically and cannot reassign another account's address.

`wallet_id` is SHA256 of ASCII `mainnet:` followed by the native master public
key. Public keys and credentials are never returned in receipts or logs. The
selected wallet must be BIP84 watch-only. The adapter persists wallet identity;
a changed wallet or account ownership mismatch fails closed.

Snapshot acquisition runs on Electrum's asyncio loop. It captures the selected
interface and canonical chain tip, requires the wallet, Synchronizer and SPV
verifier to be synchronized on that interface and every address's processed
history to match the status hash the server last announced for it. It then asks
that same server again for the histories of addresses with a payment below 100
confirmations (at most eight concurrent requests), so the network cost follows
the open payments, not the addresses ever handed out. It acquires the native header-processing
`bhi_lock(priority=BHI_LOCK_PRIO_LOW)` context and wallet/ADB
RLock before checking the same interface, chain, height, hash, announced
statuses and addresses; one allocated meanwhile has no payments yet.
All refreshed histories must equal the native processed DB histories; raw
transactions must be present, confirmed transactions must have native SPV
proofs and their recorded header hashes must match the canonical chain. Missing
proofs, held transactions, queued notifications, unfinished address derivation,
startup/reconnect or disabled Merkle checking reject the entire snapshot.
The final copy contains no await, so scan/reorg callbacks cannot interleave.
Confirmation counts use the resulting processed tip. Header height alone and
cached wallet `up_to_date` alone are never accepted as processing evidence.

Native `AddressSynchronizer.get_addr_outputs` retains spent incoming outputs;
UTXO-only APIs are deliberately unsuitable. Spending a received output cannot
lose its payment identity or issue another credit. An output whose transaction
was replaced or dropped stays in Electrum as a local transaction; the snapshot
leaves it out, and it does not stop other accounts' payments. An incomplete snapshot never
reaches `bitcoinApplySnapshot`, so it cannot credit, reverse or place a hold.
Remote servers can censor or delay histories (an inherent SPV trust boundary);
Merkle proofs authenticate inclusion, not global server honesty.

## Settlement and reorgs

Deposit observation, payment deduplication, signed receipt and allocation changes
commit in a single SQLite transaction. Outpoints, not whole transactions, identify
deposits. Every credited output stays under reconciliation. A missing or
under-confirmed output gets an idempotent signed compensating debit. If its Dew
has already been spent and cannot be fully debited, the receipt stays in
`reorg_hold` and blocks further spending. Reconfirmation clears an unresolved
hold without issuing another credit. A fully reversed output can be credited
once again after reconfirmation, under a new durable settlement generation.
RPC errors, malformed coins, conflicting outpoints, wallet mismatches and
unfinished processing cause no ledger mutations. Account deletion disables its
durable address mapping. Existing `bitcoin_deposit_store.go` remains the sole
settlement authority; the plugin does not know Dew balances or allocate credit.
The prior Johann manual payment must not be repeated or inferred as a new
deposit; its existing owner-manual ledger source remains authoritative.

## Configuration and deployment

Defaults remain unconfigured. Explicitly set:

- `MESH_BITCOIN_BACKEND=electrum` and `MESH_BITCOIN_WALLET_PATH` to the absolute
  path of the loaded wallet. Existing Wasabi configuration alone cannot activate
  this adapter.
- `MESH_BITCOIN_WALLET_RPC_URL=http://127.0.0.1:37129/` (daemon URL without wallet
  path), `MESH_BITCOIN_WALLET_RPC_USER` and
  `MESH_BITCOIN_WALLET_RPC_PASSWORD_FILE` (or password environment variable).
- `MESH_BITCOIN_NETWORK=mainnet`, `MESH_BITCOIN_CONFIRMATIONS_REQUIRED=6`,
  `MESH_BITCOIN_MINIMUM_ATOMIC_AMOUNT=1`, `MESH_BITCOIN_RECONCILE_SECONDS=60`.
- Existing direct-purchase/issuer configuration, Monero funding ratio and fresh
  BTC/XMR quotes. Reconciliation remains active when the purchase UI is disabled.

Create the deterministic external plugin ZIP outside the checkout with
`python3 scripts/electrum/package_plugin.py /tmp/mesh-deposit-plugin.zip`.
Operations installs and authorizes it using Electrum's supported external plugin
signing key and ZIP SHA256 checks, enables `mesh_deposit`, and loads
the explicit wallet. Its authorization password in `/etc/mesh/electrum-wallet` is
root-only (0700/0600); neither service reads it, and deployments leave it alone.
The plugin is deliberately version-pinned to 4.9.0; a new
Electrum release requires source review and native tests before activation.
No seed import, signing, broadcasting or real payment is performed by the Go
adapter or plugin. Wasabi/recovery backups are preserved during cutover. Private
operations receipts describe actual installation/binding/live status separately.

## Verification and sources

Focused Go tests cover authenticated address ownership, permanent mapping,
restart, exact conversion, spent outputs, duplicate scans, atomic rollback,
reorg reversal/hold/reconfirmation and incomplete snapshot rejection.
`scripts/electrum/test_snapshot.py` uses actual Electrum 4.9.0 Standard_Wallet,
WalletDB, Transaction, Synchronizer, SPV readiness and Merkle verification, with
controlled remote interface/chain transport and the real native
`AsyncPriorityLock` throughout. It covers lock contention and failure cleanup,
spent output retention,
current headers with delayed proof or unprocessed history, a reorg during
acquisition, stale proof hashes, startup, disconnect and pending notifications.
Run it with an environment containing the verified native Electrum dependencies.
Synthetic transactions remain local; these tests do not claim real deposits.

Local verification on 2026-12-16: seven native Electrum tests passed (0.155s),
Bitcoin/Walt/startup/config regression selections passed, including `-race`
(server 16.002s, settings 1.042s), golangci-lint 2.14.0 with `mesh_embedded`
reported zero issues, and the native `make -f Makefile build` passed. These
are local checks; live binding and real payment verification are separate.

The first live plugin RPC check exposed a lock API mismatch missed by the
original `asyncio.Lock` test double. Both barriers now call Electrum's native
priority context, using its low-priority constant so header processing has
precedence. All ten native tests pass with the real `AsyncPriorityLock`
(0.209s), including contention, failure cleanup and native plugin-command
wallet-path dispatch. The wallet, DB, transaction/proof, synchronizer and lock
APIs are exercised from the installed 4.9.0 package; only remote chain/interface
transport is controlled by these tests.

Official source archive: <https://download.electrum.org/4.9.0/electrum-4.9.0.tar.gz>,
SHA256 `7a95be4b0f68b5e20dd160c00d17294bc5367841c8ec1bf2440efd5184f1ecdf`.
Native interfaces reviewed in `electrum/commands.py` (`plugin_command`),
`plugin.py` (external ZIP/hash loading), `address_synchronizer.py`
(`get_addr_outputs`, processing state), `synchronizer.py`, `verifier.py`,
`wallet_db.py`, `wallet.py` and `daemon.py` from that release. No native provider
field is invented: the versioned JSON above is the explicitly audited plugin's
own contract.
