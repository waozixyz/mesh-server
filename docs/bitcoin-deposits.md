# Direct Bitcoin deposits

Live receiving remains unbound. Wasabi 2.8.5's native RPC does not expose an
ongoing wallet scan barrier or a coin snapshot tied to a processed block hash.
The current checks cannot establish the completeness required for automatic
credits and reorg reversals. Installing and initially synchronizing the wallet
does not resolve this capability gap.

Bitcoin receiving uses a full Wasabi wallet through Wasabi's native authenticated
JSON-RPC. The dedicated server wallet runs independently of Omega; it does not
copy the owner's desktop wallet or seed. Other-coin swaps belong to Trocador; Bitcoin
receiving never calls a swap provider. The Monero implementation remains in place.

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

The server calls `getwalletinfo`, `getstatus`, `getnewaddress(label,false)` and
`listcoins`. It checks the explicit wallet name, non-watch-only/non-hardware
wallet, mainnet, native SegWit checksum, filter-header synchronization and a stable
filter-header tip around the snapshot. These checks do not establish ongoing
wallet scan completeness. `listcoins` includes spent outputs, unlike
`listunspentcoins`, so spending or coinjoining a received output cannot lose or
repeat its credit. The native `CoinsRegistry.Spend` moves a received coin into
its spent registry; `AsAllCoinsView` concatenates both registries, and that is
what the RPC returns. `spentBy` never invalidates a confirmed deposit.
Wallet identity is persisted; changing wallets fails closed.
Account deletion disables the durable receiving mapping and stops new credits.

Deposit observation, payment deduplication, signed receipt and allocation changes
commit in a single SQLite transaction. Outpoints, not whole transactions, identify
deposits. Every credited output stays under reconciliation. A missing or
under-confirmed output gets an idempotent signed compensating debit. If its Dew
has already been spent and cannot be fully debited, the receipt stays in
`reorg_hold` and blocks further spending. Reconfirmation clears an unresolved
hold without issuing another credit. A fully reversed output can be credited
once again after reconfirmation, under a new durable settlement generation.
An RPC failure, unloaded wallet, incomplete filter headers, changed tip, malformed
response, conflicting outpoint or wallet mismatch makes no balance changes.
An incomplete wallet scan after initial loading is not detectable by these RPC
checks, so production binding must remain disabled.

In the official [2.8.5 RPC implementation](https://github.com/WalletWasabi/WalletWasabi/blob/v2.8.5/WalletWasabi.Client/Rpc/WasabiJsonRpcService.cs),
`getstatus` reads `Global.FilterHeaders`; `listcoins` checks only `Loaded` and
reads the coin registry, deriving confirmations from the server's header height.
It neither waits for wallet processing nor returns its processed height/hash.
[Wallet.Loaded](https://github.com/WalletWasabi/WalletWasabi/blob/v2.8.5/WalletWasabi/Wallets/Wallet.cs)
is set after initial synchronization and remains true during subsequent scans.
The [wallet filter processor](https://github.com/WalletWasabi/WalletWasabi/blob/v2.8.5/WalletWasabi/Wallets/WalletFilterProcessor.cs)
processes filters and reorgs separately; its private reorg lock is not acquired by
`listcoins`. Matching headers before and after the call cannot exclude a partial
scan or stale coins during a reorg. No alternate backend or invented RPC field
is used to hide this limitation.

The exposed failure surface is `bitcoinDepositsSweep`: it passes the coin array
to `bitcoinApplySnapshot` after checking stable filter headers. Missing coins
can trigger compensating debits, and stale coins can receive confirmation counts
from a newer header tip before wallet processing has caught up. Synthetic RPC
fixtures test bookkeeping behavior; they do not verify native scan completeness.

Before production activation, the native snapshot contract must identify the
wallet and mainnet chain, and return a coherent complete coin set together with
its processed canonical block height and hash. Filter matching, matched-block
transaction processing and reorg undo must all finish for that same chain state.
Snapshot acquisition must exclude concurrent scan/reorg mutation or reject and
retry it before any ledger transaction. Confirmation counts must use that
processed tip, and incomplete/stale synchronization must be reported explicitly.
The set must retain spent incoming outputs. Verification must exercise delayed
wallet processing with current headers, a reorg during snapshot acquisition,
startup and reconnection, proving that incomplete snapshots cause no credits,
reversals or holds. None of these guarantees is supplied by an empty `listcoins`
array or by `loaded=true` alone.

## Configuration and live status

The implementation does not create, recover, load or start wallets, enable RPC,
broadcast transactions, start coinjoin, or use an alternate backend. The existing
wallet must be loaded and synchronized in Wasabi with its RPC enabled. A separate
operations provisioner installs the official headless daemon, creates the new
wallet and verifies a protected recovery backup. Configure:

- `MESH_BITCOIN_WALLET_RPC_URL`: exact wallet URL, e.g. `http://127.0.0.1:37128/WalletName`.
- `MESH_BITCOIN_WALLET_RPC_USER` and `MESH_BITCOIN_WALLET_RPC_PASSWORD_FILE`
  (or `MESH_BITCOIN_WALLET_RPC_PASSWORD`): the existing Wasabi RPC credentials.
- `MESH_BITCOIN_NETWORK=mainnet` (the only supported receiving network).
- `MESH_BITCOIN_CONFIRMATIONS_REQUIRED=6`, `MESH_BITCOIN_MINIMUM_ATOMIC_AMOUNT=1`
  and `MESH_BITCOIN_RECONCILE_SECONDS=60` (defaults).
- Existing `MESH_TOKEN_DIRECT_PURCHASES_ENABLED`, issuer signing configuration,
  valid Monero funding ratio and fresh BTC/XMR quotes for address availability
  and credits. Reconciliation continues for tracked deposits even if the
  purchase UI is disabled.

The server wallet uses official Wasabi 2.8.5 `wassabeed`, with RPC restricted to
authenticated loopback access. Automatic CoinJoin is disabled. It obtains network
data through Wasabi's remote Bitcoin connectivity without a local full node.
Setting `DustThreshold` to zero preserves visibility of small incoming outputs;
Mesh applies its own configured credit minimum. The daemon and Mesh application
are separate services. Installing the daemon does not enable Mesh public payment
capability: binding the live Mesh configuration, synchronization checks and a
verified recovery backup are separate deployment checks.

Owner recovery material includes the twelve words, exact passphrase, encrypted
native wallet JSON, checksums and a README. Recovery verification uses Wasabi's
native `recoverwallet` on a temporary unloaded wallet and compares its master
fingerprint, BIP84/BIP86 account public keys and chain code with the original.
The temporary wallet is removed while the daemon is stopped. An independent
owner-controlled backup protects against loss of the server. Credentials and
recovery words must never enter source control, logs or chat. Server paths and
installation receipts belong in the private operations repository.

Wasabi documents these native calls at
<https://docs.wasabiwallet.io/using-wasabi/RPC.html>; current source is
<https://github.com/WalletWasabi/WalletWasabi/blob/master/WalletWasabi.Client/Rpc/WasabiJsonRpcService.cs>.

Spent-coin retention source:
<https://github.com/WalletWasabi/WalletWasabi/blob/master/WalletWasabi/Blockchain/TransactionOutputs/CoinsRegistry.cs>.
