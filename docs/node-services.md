# Optional node services

A new Mesh node can sync data without any of these integrations. Operators
choose which services to offer. Clients should query the selected node and
show its current terms before asking a user to confirm a purchase.

## Operator settings

Use the node's environment (`/etc/mesh/mesh.env` for the systemd installer).
Upgrades retain the values already configured on that machine.

| Setting | What it controls |
| --- | --- |
| `MESH_ACCOUNT_PASSWORDS` | Password sign-in checks, advertised as `account-password-v1`. On by default. See [account passwords](account-passwords.md). |
| `MESH_PREMIUM_ALIASES_ENABLED` | Paid username claims. Off by default. See [username policy](premium-usernames.md). |
| `MESH_STORAGE_PLANS_ENABLED` | Prepaid storage upgrades. Off by default. |
| `MESH_DEW_GIFTS_ENABLED` | Transfers between friends. Off by default. |
| `MESH_GOOGLE_SIGNIN_CLIENT_IDS` | Google sign-in clients accepted by the node. |
| `MESH_GOOGLE_PACKAGE_NAMES` | Android apps accepted for Google Play purchases. |
| `MESH_TOKEN_PRODUCTS` | Products the node offers for sale. |
| `MESH_TOKEN_DIRECT_PURCHASES_ENABLED` | Direct purchases on a configured issuing node. |

`GET /api/v1/node` advertises `premium-usernames-v1` when the operator enables
paid claims and `google-play-purchases` when a verifier is configured. An
existing username stays with its owner when the policy changes.

## Ledger and payment endpoints

- `GET /api/v1/tokens/assets`
- `GET /api/v1/tokens/products`
- `GET /api/v1/rates` (public XMR/USD and BTC/USD quotes and the Dew funding ratio)
- `GET /api/v1/tokens/issuer`
- `GET /api/v1/tokens/balance?app_id=<optional-app-id>`
- `GET /api/v1/tokens/ledger?since=<optional-seq>&app_id=<optional-app-id>`
- `GET /api/v1/tokens/activity?before_seq=<optional-seq>&limit=<optional-count>`
- `POST /api/v1/tokens/spend`
- `POST /api/v1/tokens/gifts` (Dew to a friend)
- `POST /api/v1/tokens/purchases/google/verify`
- `POST /api/v1/tokens/purchases/monero/invoices`
- `GET /api/v1/tokens/purchases/monero/invoices/{id}`
- `GET /api/v1/tokens/purchases/monero/address` (authenticated account)
- `GET /api/v1/tokens/purchases/monero/address/{alias-or-public-id}` (gift recipient)
- `GET /api/v1/tokens/purchases/monero/deposits`
- `GET /api/v1/tokens/checkpoints/latest`
- `GET /api/v1/tokens/receipts/{receipt_id}`
- `POST /api/v1/admin/tokens/manual-credit`
- `POST /api/v1/admin/tokens/checkpoint`

## Tokens

Mesh can issue signed token receipts for registered assets. The server verifies a payment provider or admin credit, writes an append-only ledger event, and signs the receipt with the configured Ed25519 issuer key. Clients must verify the issuer key and accept only issuer and asset IDs they trust.

Self-hosted Mesh servers may use the same ledger shape for local assets later, but they cannot create receipts for an issuer without that issuer's private key. If only the issuer public key is configured, the server can expose and verify receipts but cannot credit or spend tokens.

Token ledger and payment-intent rows are financial audit records. They are scoped by account for balance and receipt lookup, but they are not included in normal account data export and are not deleted by account-data cascade.

`GET /api/v1/tokens/activity` serves the profile's Dew screen in every app. It
returns the account's current balance plus its full activity history, newest
first, across every app: deposits, purchases, spends, gifts, storage, unlocks
and rewards. Each event carries its ledger seq, receipt id, event type, source
and signed amount; Monero-backed credits additionally carry the paid atomic
amount and the deposit's USD rate snapshot through a joined `monero` object.
`before_seq` from the last returned seq pages older events, and `limit` caps a
page (default 100, at most 500).

Token purchases, spends, invoices, receipts, and spend nonces carry `app_id`, and spend or purchase flows validate that the app is registered. `GET /api/v1/tokens/balance` and `GET /api/v1/tokens/ledger` stay account-wide by default for compatibility; adding `?app_id=<app>` returns the app-scoped balance or ledger view for that account and asset.

Signed app manifests can publish token policies with `asset_id`, `permission`, `status`, and optional `legacy_unsigned_until`. If an app has no token policies, token endpoints keep the legacy registered-app behavior. If policies exist, spends and purchases require the matching policy, and unsigned legacy requests are accepted only until that policy's `legacy_unsigned_until` timestamp. The registration validator caps that unsigned grace window at 365 days.

Mesh records app-scoped token events, but it does not yet move value between separate account and app allocation pools. Treat app-filtered balances as audit views over the ledger. Explicit account-to-app allocation events are still required before calling per-app token distribution fully complete.

## Storage plans

Set `MESH_STORAGE_PLANS_ENABLED=true` on a node offering prepaid storage.
A valid fixed Monero ratio is required before upgrades can be purchased.

The node sets its free allowance with `MESH_ACCOUNT_STORAGE_LIMIT_BYTES`. Query the selected
node for plan sizes and prices.

Buying the current size extends an existing paid period or starts
immediately, with calendar month/year expiry. Buying the other size starts
now, and the unexpired time carries over converted by the monthly prices
(three days of 1 GiB become one day of 5 GiB). Plans do not renew
automatically. `GET /api/v1/storage/plan` returns the authenticated account's
balance, allowance and the plans with their Dew and XMR prices. `POST` to the
same endpoint accepts `period` (`monthly` or `yearly`), `size` (`1gb` or
`5gb`; `1gb` when missing) and a persistent `request_id`.
The signed ledger debit and paid allowance commit together; retry the same
request ID after an uncertain result to avoid a second charge.

After expiry, the account returns to the free allowance. Existing data remains available;
uploads that grow an account above its allowance are refused, while reads
and space-reducing changes remain available. Storage upgrades are opt-in on
each node; nodes without them retain their configured storage-limit behavior.

## Product grants

Unlocks are priced by the node, never by the client. `GET /api/v1/unlocks`
lists the account's unlocks and each product's current and regular price;
`POST` with `{"product":"inbe.practice.taichi"}` debits the price once (100 Dew)
and records the unlock in the same transaction. Setting
`MESH_UNLOCK_TRIAL_UNTIL` to a Unix time discounts Tai Chi by 40% until then. `POST /api/v1/unlocks/grant` returns a one-hour download grant, signed by
the Dew issuer, for a product the account has unlocked. A package artifact
with a `<sha256>.zx.product` file beside it naming a product is gated: it is
served, uncached, only at `/api/v2/packages/<app>/<sha256>.zx/<grant>` with an
unexpired grant for that product. Legacy `.zib` artifacts are gated the same way.

Practice sells `practice.ember` permanently for 40 Dew and repeatable
`practice.stars.40`, `.110` and `.240` packs for 20, 50 and 100 Dew respectively.
Confirm `expected_units` in millionths of Dew for all four. A pack also requires
`expected_stars`, the **lifetime** `purchased_stars` from the account read.
To buy the first 40 stars for 20 Dew, send
`{"product":"practice.stars.40","expected_units":20000000,"expected_stars":0}`.
New purchases at an outdated price return 409. Existing Ember unlocks and
purchased stars remain valid. Retrying the original pack confirmation returns
the same receipt even after a price change. A different pack or price at that
same total returns 409. Refresh after every purchase, including uncertain results.

Subtract `star_spends` values from the lifetime total for available purchased
stars. `{"product":"practice.tidal","spend_stars":35}` spends the purchased
portion once and records ownership. The node checks availability and caps
contributions at 60 for Tidal, 100 for `practice.orbit` and 120 for
`practice.bloom`. Practice accounts for the remaining locally earned stars.
The node cannot verify local rewards. Duplicate requests for the same skin and
amount succeed without another deduction. A different amount returns 409.

Shovey Island (`shovey.island`, app `entity`) uses the same atomic unlock
transaction at **85 Dew** regular and **51 Dew** at launch (40% off). Set
`MESH_SHOVEY_ISLAND_LAUNCH_AT` once to the actual launch's Unix seconds;
the server applies the offer from that instant until six calendar months
later in UTC, exclusively. Zero disables the offer. Island ignores the
unrelated `MESH_UNLOCK_TRIAL_UNTIL` setting. The public products endpoint
returns its current `price_units` and `regular_price_units`; Island's
`trial_until` remains zero, so clients market only the percentage, without a
duration or countdown. Clients must POST
`{"product":"shovey.island","expected_units":51000000}` (or the current
85000000 quote). A missing or mismatched confirmation returns 409 without a
debit. Already paid accounts restore their original receipt and price even
after the sale, without a second debit. Only an `unlock` receipt can restore
Island; a generic token spend cannot grant it.

## Gifts

An account can send Dew to a friend: `POST /api/v1/tokens/gifts` with the
friend's `recipient` account ID, `units` (millionths of Dew) and a persistent
`request_id`. The sender's signed debit and the friend's signed credit commit
together, both with `source_type` `gift`. Only accepted friends receive gifts;
a gift to oneself, above the balance or to anyone else is refused and moves
nothing. Retry the same request ID after an uncertain result: it never sends
twice and answers with the first result even after the friendship ends, while
the same ID with another recipient or amount is refused.

## Payment providers

An issuer uses `MESH_TOKEN_ISSUER_PRIVATE_KEY_HEX_FILE` for signing. Nodes that
only verify receipts can set `MESH_TOKEN_ISSUER_PUBLIC_KEY_HEX_FILE` instead.
Use `MESH_GOOGLE_SERVICE_ACCOUNT_JSON_FILE` or the OAuth client and refresh
files (`MESH_GOOGLE_OAUTH_CLIENT_JSON_FILE` and `MESH_GOOGLE_OAUTH_REFRESH_TOKEN_FILE`)
for Google Play verification.

`POST /api/v1/tokens/purchases/google/verify` credits a Google Play purchase of
a `MESH_TOKEN_PRODUCTS` product once per order and then consumes it, so Play
and Monero buy the same Dew. `MESH_GOOGLE_PACKAGE_NAMES` limits the Android
apps it accepts. `GET /api/v1/node` lists the `google-play-purchases` capability when a verifier is configured.

### Wallet and settlement

Set `MONERO_WALLET_RPC_URL`, `MONERO_WALLET_RPC_USER` and
`MONERO_WALLET_RPC_PASSWORD_FILE` on the issuing node. Configure its network,
minimum amount and confirmations before accepting deposits.

Wallet RPC Digest authentication requires a SHA-256 challenge. Mesh rejects
MD5-only challenges; use a wallet RPC version supporting SHA-256. RPC credentials
are sent only to the configured HTTPS or literal loopback destination, and
redirects are refused.

When `MONERO_RATE_ATOMIC_AMOUNT` and `MONERO_RATE_TOKEN_UNITS` are set, every
Mesh account receives one permanent Monero subaddress on first use. Sending
XMR to that address credits the account at the configured integer ratio after
the transfer reaches `MONERO_CONFIRMATIONS_REQUIRED`, is unlocked, has zero
`unlock_time`, and has not been marked as a double spend. Looking up an alias or
public ID returns the same address, so purchasing for yourself and gifting use
the same payment flow. Rate values are snapshotted when a transfer is first
observed. Each deposit also snapshots the node's public XMR/USD display rate at
first observation (`usd_cents`, `usd_rate_time`, `usd_sources`), so every
credited deposit keeps the fiat value at receipt as an audit record; the
snapshot stays zero while no fresh rate exists and never affects the Dew
amount. Existing product invoices remain available during migration.

The background reconciler runs whenever `MONERO_WALLET_RPC_URL` is configured,
even with `MESH_TOKEN_DIRECT_PURCHASES_ENABLED` unset, so confirmed deposits
keep settling while purchase creation is disabled. The deposit scan keeps a
persisted height bookmark and only fetches transfers from that height onward,
plus the mempool. Fixed-price invoices accept partial payments that
accumulate across transfers until they cover the price. A payment that lands
after an invoice expired is still credited by the expired-invoice sweep;
partial funds on an expired invoice cannot be credited or refunded
automatically from a view-only wallet, so they are reported once through the
`mesh_monero_stuck_invoices_total` metric and a warning log for manual
disposition.

The wallet RPC should open a view-only wallet, bind only to loopback, and
require RPC authentication. Mesh needs the wallet-state-changing
`create_address` method, so do not enable `--restricted-rpc`; the view-only
wallet itself prevents spending. The full wallet, mnemonic seed, private spend
key, and their backups must never be copied to the Mesh node.

Create the cold wallet and encrypted view-only deployment bundle on the trusted
computer with:

```sh
MONERO_NETWORK=stagenet MONERO_RESTORE_HEIGHT=0 \
  ./scripts/create_monero_merchant_wallet.sh
```

The script generates independent random wallet and RPC passwords, displays the
mnemonic only through the Monero CLI for offline transcription, and creates two
GPG-encrypted files under `secrets/monero/`. The cold archive contains the
spend-capable wallet. The node archive contains only the view-only wallet and
its runtime credentials. For mainnet, restore the mnemonic offline and verify
the primary address before deploying the view-only archive.

`GET /api/v1/rates` is public and lets an app show what Dew and XMR amounts
are worth in US dollars. It returns `xmr_usd_cents` (US cents per XMR),
`updated_at`, the agreeing `sources`, and the node's fixed funding ratio
`xmr_atomic_units` per `token_units` (0 when `MONERO_RATE_*` is unset). Every
ten minutes the node reads CoinGecko, Kraken and CoinPaprika, drops a source
more than 10% from the median, and keeps the median of at least two that
agree; the last rate is stored, so a restart serves it at once. Without a rate
newer than two hours, `xmr_usd_cents` and `updated_at` are 0 and `sources` is
empty. The USD rate is display only: it never sets a price, a charge or a
Dew credit, which all follow the fixed funding ratio.

The same response adds `btc_usd_cents` (integer US cents per BTC),
`btc_updated_at` (Unix seconds of the oldest agreeing exchange quote),
`btc_sources` (agreeing exchange names), and `btc_atomic_units` (always
100000000 satoshis per BTC). BTC uses the same fetch, median, outlier rejection
and `exchange_rates` storage as XMR, under the independent `BTC/USD` pair.
It reads the [Coinbase BTC-USD ticker](https://docs.cdp.coinbase.com/api-reference/exchange-api/rest-api/products/get-product-ticker)
and [Bitstamp btcusd ticker](https://www.bitstamp.net/api/) every minute.
Both must agree within the existing 10% median tolerance; no single-source
quote is published. Nonfinite, nonpositive, malformed, oversized or out-of-range
prices are rejected (BTC range: $1–$100000000). Exchange timestamps must be
present, at most 15 minutes old and no more than 60 seconds in the future.
Refreshing never renews an old exchange timestamp. A valid stored quote survives
a restart or a failed refresh only until its original expiry. After expiry,
`btc_usd_cents` and `btc_updated_at` are 0 and `btc_sources` is `[]`.
XMR and BTC refresh and expire independently; a failure for either pair does
not discard or renew the other. Responses use `Cache-Control: no-store` so
an HTTP cache cannot extend an expired quote's lifetime.

For a Dew amount expressed as `U` integer token units (millionths of Dew),
an indicative BTC amount in satoshis is:

```text
U * xmr_atomic_units * xmr_usd_cents * btc_atomic_units
--------------------------------------------------
token_units * 1000000000000 * btc_usd_cents
```

Use wide integer/rational arithmetic to avoid overflow, and convert the final
result to integer satoshis. Both quotes and the funding ratio must be nonzero
and fresh before calculating; recheck timestamps when using a saved response
(XMR: two hours, BTC: 15 minutes). Prices retain cents precision without
presentation rounding. A UI can round a final agreed payable amount cleanly;
that does not change the quoted market rates or the Dew units credited.
This endpoint provides pricing only, not an invoice, guaranteed exchange rate,
BTC deposit address, payment detection or automatic credit.

`MESH_BTC_RATE_REFRESH_ENABLED=false` disables BTC loading and refresh for this
process. `MESH_BTC_COINBASE_URL` and `MESH_BTC_BITSTAMP_URL` override the market
endpoints, primarily for loopback verification. Existing `MESH_XMR_*` settings
retain their XMR-only scope.

### Applying a pricing change

Routine updates preserve the node's rates, balances and products. To request
a migration during a systemd upgrade, the operator can supply a root-owned
`/etc/mesh/dew-ratio.env` with one literal `NAME=value` per line. Specify
`MONERO_RATE_ATOMIC_AMOUNT`, `MONERO_RATE_TOKEN_UNITS` and a unique
`DEW_RESCALE` name. Optional `DEW_PRODUCTS` entries use `id:Dew`, separated by
commas. The installer applies the migration while the service is stopped.
An increase by a whole factor rescales balances once for that migration name.
A failure restores the previous database, environment and binary.

The migration records a signed credit for each positive balance and scales
uncredited invoices and deposits in the same transaction. Reusing the same
migration name does not apply the change twice. Keep the original file and
backup until you have verified the new balances. Do not also run a manual
rescale for the same change.

### Individual credits

To reward one person with Dew, for example as thanks for a past donation, stop
the service and run `mesh reward-dew REWARD ACCOUNT DEW` with the node's
environment. ACCOUNT is the person's alias (`@name`) or account ID. The Dew is
a signed credit with `REWARD:account` as its payment ID, and a new checkpoint
is signed. The same REWARD never credits that account twice, and reusing it
with a different amount is refused. There is no command that credits every
account.

## Other integrations

See [Telegram Mini Apps and Stars](telegram-stars.md) for authentication and payment recovery.

PayPal is optional and off by default. See [Dew with PayPal](paypal.md).
