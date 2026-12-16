# Walt Pay merchant backend

Implemented 2026-12-16 against the public [official OpenAPI schema](https://docs.walt.io/pay/integration-schema.yaml), version 1.2.0, server `https://pay.walt.io`. Fetched schema SHA256: `2b6f022caccd6d16f342763106dc022bdce112a2f3a74d66be05a7ef8cb37e2a`. See `/mnt/storage/Projects/waozi/breeze/docs/telegram-wallet.md` for distribution, policy and withdrawal findings. This implementation does not diagnose or change Walt's BTC address validator. A valid bc1p rejection remains unresolved; no unsupported-address claim is made here.

## Current provider contract

`POST /wpay/store-api/v1/order` uses server-only `Wpay-Store-Api-Key`. We send only documented fields: `amount:{amount:decimal-string,currencyCode:"BTC"}`, `externalId`, `description`, `timeoutSeconds:900`, and integer `customerTelegramUserId`. Persisted JSON is reused for ambiguous retries. `SUCCESS` and `ALREADY` carry an order preview; `CONFLICT` and every other result fail closed. Preview `id` is a string, while reconciliation `id` and webhook `eventId`/payload `id` are int64. No floating-point IDs or amounts are used. We validate `directPayLink` as HTTPS `t.me/walt/start` with `startapp=wpay_order-…`; we never construct it or expose it as a native checkout URL.

`GET /wpay/store-api/v1/reconciliation/order-list?offset=N&count=100` uses the same key. Its `data.items` carry `id`, `externalId`, `customerTelegramUserId`, `amount` and `status`. Only `PAID`, matching the persisted store/issuer/account-bound order, payer and exact BTC pricing amount, can credit. Unknown unrelated merchant orders are ignored. An immutable local mismatch fails the page for investigation. Fiat prices and selected payer currencies are not implemented. BTC here is the pricing currency, not a promise of any external blockchain withdrawal or selected payer asset/network.

The configured webhook is exactly `POST /api/v1/tokens/purchases/walt/webhook`, without a trailing slash or query. Raw bodies are limited to 256 KiB and batches to 100 events. Signature is standard-base64 HMAC-SHA256 with the Store API key over `METHOD.path.timestamp.base64(raw-body)`; `WalletPay-Signature` is compared in constant time. `WalletPay-Timestamp` is an exact signed int64 string. The schema calls it “Nano time”; its public example does not establish Unix clock units. We do not invent a clock conversion or reject late payments with a guessed age window. Durable `(store,eventId)` content digests reject conflicting replay; repeated identical events may safely re-run authenticated reconciliation. Neither webhook payload, bot reply, deep link nor return creates credit by itself.

## Local authenticated API

All client endpoints require the existing account bearer. Intent creation additionally requires the existing account/device signed `X-Mesh-Tx` purchase authorization over the exact request body and path.

| Method and path under `/api/v1/tokens/purchases/walt` | Contract |
| --- | --- |
| `GET /capabilities?app_id=inbe` | `{available,reason,currency:"BTC",handoff:"telegram_bot",requires_signed_intent:true,products:[{product_id,amount_atoms:string,token_units:string}]}`. No payable products while disabled. |
| `POST /intents` | `{app_id,product_id,request_id,expected_amount_atoms:string,expected_token_units:string}`. Same account/app/request recovers original immutable terms. New stale quotes return 409 `quote_changed`; changed retry terms return 409. |
| `GET /orders/{id}` | Original owner/issuer only. Advances one bounded reconciliation page for redeemed orders, then returns normalized state and ledger receipt reference. Provider failure returns 503, preserving the order. |

Intent/order replies have `id` (64 lowercase hex), `account_id`, `app_id`, `product_id`, `currency:"BTC"`, `amount_atoms` and `token_units` as decimal integer strings, `expires_at` in Unix seconds, and `status`. `expires_at` is exclusively the deadline for first redemption of the bot handoff, not the provider order expiry. Only an unredeemed pending intent derives `expired` from that deadline. Once redeemed, `creating` and `active` remain pending regardless of that timestamp until authenticated provider status resolves the order. Clients must follow `status`, not expire redeemed orders from `expires_at`. The official provider preview separately documents `expirationDateTime`; this implementation does not expose or approximate it using the handoff deadline. Status is `awaiting_payer`, `creating`, `active`, `expired`, `cancelled` or `credited`. Only `credited` has nonempty `receipt_id`; the ordinary issuer receipt endpoint resolves that signed receipt. A still-unredeemed unexpired intent has `bot_url=https://t.me/inlumi_bot?start=dew_<43-base64url-characters>`. No client-supplied price or token-unit value sets the quote; expected values only verify review consistency.

Reasons: `merchant_not_configured`, `product_eligibility_unconfirmed`, `bot_not_ready`, `issuer_unavailable`, `app_unavailable`, `telegram_link_required`, `products_unavailable`. Clients must independently enforce immutable distribution gates: exclude F-Droid and Play, preserve Play billing, deny unknown editions. An edition string supplied over HTTP is not attestation.

## Persistence and recovery

`walt_intents` binds account, app/product, store, issuer node, registered Lumi bot, verified linked payer, quote, expiry, hashed handoff token and exact provider request before network I/O. Token material is deterministically recovered using a domain-separated HMAC of the random intent ID with the merchant key; only its SHA256 is stored. Key rotation invalidates pending handoffs and requires explicit operational reconciliation; no other key/store is tried automatically.

The existing authenticated Lumi webhook preserves Stars dispatch, then consumes only `/start dew_…` payment commands. Groups, bots, foreign commands, wrong payer, changed links and expired first redemptions cannot create an order. Payment commands never enter Lumi queues, models or support conversations. Same-payer retry recovers the same external ID. A durable `(bot,updateId)` claim suppresses repeated replies. The only future delivery is a webhook-response `sendMessage` with the provider link in a regular first inline URL button labeled `👛 Walt Pay`. No outgoing bot call or real message was used during implementation/tests. Telegram webhook-response delivery has no acknowledgement: if a response is lost, repeat the saved handoff as a new Telegram update to recover the same order. No credit depends on that reply.

The server lifecycle runs one reconciliation page per minute while a store/key is configured, including when new intents are disabled. Owner polling and signed webhooks also advance the durable store cursor. At the end it cycles to zero so older unpaid/expired orders are revisited. There is no separate service. An expired first redemption cannot create an order. A durably redeemed intent can recover its cached provider link or retry an ambiguous create after the handoff deadline using the exact persisted JSON and external ID; it never allocates another attempt. `ALREADY` recovers an existing upstream order, and `SUCCESS` may complete a previously redeemed attempt that never reached the provider. For example, redemption at minute 14 may produce an order payable until minute 29; it must not appear expired at minute 15. Only provider `EXPIRED` ends that redeemed order as expired. Provider-paid orders remain creditable after local close/expiry, even if a create response was lost. Issuer unavailability and transaction failure leave the page/order retryable.

Settlement locks the local order, calls existing `tokenLedgerCreditPaymentTx` with provider/source `walt_order` and stable `store:provider-order-id`, then writes the receipt/state in the same SQLite transaction. The ledger's independent payment uniqueness also prevents double credit across different event IDs, poll races and crashes. `ACTIVE`, `EXPIRED` and `CANCELLED` cannot undo a receipt. Account deletion cascades pending local intents, so deleted accounts cannot receive later credit.

## Configuration and activation boundary

Defaults are unavailable. Configuration names are `MESH_WALT_STORE_ID`, `MESH_WALT_API_KEY` or `MESH_WALT_API_KEY_FILE`, `MESH_WALT_APPS` (existing comma-separated set format), `MESH_WALT_PRICES_SATS` (existing `product:integer` map format, minimum 100 sat), `MESH_WALT_DEW_ELIGIBLE=true`, and `MESH_WALT_BOT_READY=true`. Existing issuer signer, token products, Lumi credentials and linked accounts are also required. Configure only the store registered to `@inlumi_bot`; the bot token alone is not merchant approval. Price and Dew units are positive int64 values with no conversion/rounding. BTC prices cannot exceed Bitcoin's maximum supply.

Do not set eligibility until merchant/store approval and a product-specific answer covering Dew's native-to-bot digital-goods handoff exist. Eligibility also requires a reviewed refund/reversal operational policy. This schema has **no refund API or refunded status**, so this backend cannot observe manual merchant refunds. Merchant-side manual refunds must not occur until a separately verified issuer hold/reversal procedure has removed spendable credit; automated refund safety is not claimed. No automatic refund, cancellation, wallet swap, Stars substitute or network fallback is implemented. Closing the UI never cancels an upstream order.

This milestone changes no live environment, sends no payment, performs no login, deployment, installation or release. Credentials and merchant/product approval block activation, not local backend implementation.

## Focused checks

`make -f Makefile test TEST_PACKAGES=./internal/server TEST_FLAGS='-run ^TestWalt -count=1 -timeout=3m'` uses the verified current liboqs build and repository CGO settings. Synthetic transport fixtures intercept all merchant traffic; Telegram fixtures do not contact a real bot. Tests cover exact decimals/overflow, signature raw bytes, unsafe links, signed account authorization, stale quotes, immutable retries, payer/group rejection, no token ingestion, ambiguous create recovery, durable update replay, issuer failure rollback, paid-after-expiry, concurrent single receipt, failed-state ordering, forged webhook bodies and reconciliation corroboration.

Local verification passed on 2026-12-16 after the handoff-expiry correction:
Walt plus existing Telegram Stars, Lumi Telegram, startup and configuration
regression selections (2.242 seconds); all seven Walt tests with `-race`
(1.393 seconds); golangci-lint 2.14.0 with `mesh_embedded` (zero issues);
and the native executable build
using `make -f Makefile build GOFLAGS='-mod=mod -p=2'`. The published official
signature vector, durable pagination, expired first redemption, unrelated store
currencies and simulated failure between ledger/order persistence also pass.
The added lifetime regression redeems during the handoff's last minute, recovers
the cached link after that deadline without another create, retains `active`,
and separately verifies later `PAID` credit and provider `EXPIRED`. Ambiguous
creation also recovers the identical request after the handoff deadline.
`gofmt` and `git diff --check` passed. These are local checks, not CI or live
merchant/payment verification. The build used the current dirty source tree;
its pre-commit manifest is not a release/deployment attestation.
