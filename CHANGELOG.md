# Changelog

## [Unreleased]

- Add password credentials (`account-password-v1`, `MESH_ACCOUNT_PASSWORDS`, on
  by default). Clients derive an Argon2id proof; the node stores its SHA-256 and
  answers decoy salts for unknown names. A matching proof yields a five-minute,
  single-use grant bound to the account, installation and origin. A signed login
  spends it and nothing else accepts it. Enrollment claims the username and
  stores the credential in one transaction. A change revokes the account's other
  sessions. Existing login, logout, backup, alias and 2FA replies are frozen by a
  golden wire transcript. See docs/account-passwords.md.

- Document the existing Entity profile and game-progress record kinds.

- Move the Mesh server repository to [waozi/mesh-server](https://git.waozi.xyz/waozi/mesh-server)
  because it owns Waozi account, payment, token and app policies. Production and
  website deployment gates now require the new repository path.

- Document private Telegram support images and the Electrum receiving backend;
  refresh intentional API contract additions and stabilize dashboard route checks
  against changing filesystem capacity.

- Fix Electrum snapshot acquisition to enter the native priority-lock context;
  exercise the real lock in all plugin tests, including contention and cleanup.

- Replace the incomplete Wasabi deposit scan with an explicit Electrum 4.9.0
  adapter and audited external snapshot plugin, retaining spent incoming
  outputs and rejecting unfinished history, proof, reconnect and reorg states
  before issuer accounting. Existing Bitcoin ledger settlement remains in use.

- Keep redeemed Walt orders pending beyond the bot handoff deadline. Recover
  the same immutable provider request after ambiguous creation and use provider
  status, rather than the handoff timestamp, to expire active orders.

- Add disabled-by-default Walt Pay merchant intents, the existing Lumi bot bridge,
  authenticated webhooks and bounded reconciliation with atomic issuer receipts.
  Preserve direct Bitcoin funding and Play billing; activation requires merchant
  credentials and confirmed product/bot eligibility. See docs/walt-pay.md.

- Check database cleanup failures and report interrupted Lumi feedback recovery
  errors. Keep Bitcoin and Telegram media code passing the embedded CI linter.

- Add opt-in Telegram Lumi support conversations with a maintainer-visible
  disclosure, explicit start/end and expiry, natural AI follow-ups, bounded
  screenshot analysis and an authenticated private Breeze feedback inbox.
  Ordinary Telegram and in-app Lumi conversations are not collected as feedback.

- Receive arbitrary Bitcoin amounts into persistent account addresses from the
  configured full Wasabi wallet. Credit confirmed satoshis to Dew through signed,
  idempotent ledger receipts, with exact BTC/XMR funding conversion, reorg
  reversal and spending holds. Receiving stays unavailable without wallet RPC
  configuration and fresh rates; this change does not enable a live wallet.

- Add independent, timestamp-validated BTC/USD quotes to the existing public
  rates endpoint, using Coinbase and Bitstamp. Preserve the XMR/Dew fields and
  funding ratio.

- Transcribe signed-in Lumi voice messages on the node with a local Whisper model. Audio submitted for transcription stays out of account storage.

- Show active users over 24 hours, 7 days and 30 days, database storage,
  sync traffic and possible spam warnings above a collapsed API reference.

- Allow the web game at `https://shovey.xyz` to sign in and sync progress.

- License the Mesh server under BSD-3-Clause.

- Run the server tests in four parallel processes on every push and keep Go in
  the runner's shared tool cache, so CI finishes several minutes sooner. Tests
  that replace the default logger now also restore the `log` package output.

- Keep a readable, append-only game coin log per account at
  `/api/v1/game-coins`. Replayed events are kept once, each game holds up to
  20000 events, and the log is part of account export and deletion. It is a
  record only and changes no Dew, unlock or balance.

- Let new pushes replace outdated validation jobs while an active server
  deployment finishes safely.

- Move Mesh server development, issue tracking and website publishing to
  [Gitea](https://git.waozi.xyz/waozi/mesh-server). The GitHub archive preserves
  the last mirrored revision.

- Preserve the operator's username policy, app IDs and sign-in settings during
  upgrades. Apply pricing migrations only when configured on that node.

- Keep outbound requests and redirects on the configured service or selected peer.

- Build the server and container with Go 1.26.12 and update `golang.org/x/net`
  to v0.64.0 for the latest HTTP fixes.

- Organize the Go server by responsibility under `internal/`. Keep the command
  and embedded host at the root. Register HTTP handlers directly and use Go
  channels for compression and worker shutdown.

- Accept ML-DSA-44 device registrations, sync transactions and delegated proofs.
  Older Inbe and Breeze clients can use Ed25519 through December 12, 2027 UTC.

- Maintain the Mesh HTTP server, CLI, embedded node and compression benchmark
  directly in Go. Build and deploy one server binary. Preserve TOTP enrollment,
  recovery codes, signed peer imports and the embedded host ABI.

- Offer ZX02 packages only to clients that explicitly request revision 2.
  Keep compatible releases available to older Breeze versions and reject
  packages that mix executable formats or revisions.

- Support encrypted account key exports and client-signed account deletion, with compatibility for existing plaintext exports.

- Allow signed sync requests from Jungle at dejungle.si and jungle.waozi.xyz.

- Prove the pull client's legacy peer headers with a fixture that accepts only `X-Daochi-Node-*` and verifies the request signature.

- Run `mesh.service` as a dedicated non-root `mesh` account with `NoNewPrivileges`, `ProtectSystem=strict`, `ReadWritePaths` and `PrivateTmp`, restoring ownership on a failed deploy.

- Keep a single persistent node identity when Go startups share a new identity path.

- Recheck signed peer request expiry when reserving its nonce and speed up expired delegated nonce cleanup.

- Refuse startup when an explicitly configured Ed25519 node identity is invalid or unreadable, preserving the persisted fallback identity.

- Verify Telegram Mini App launches and settle Telegram Stars Dew purchases and refunds in the existing account wallet.

- Parse HTTP compression preferences in one pass.

- Return linked Lumi replies to the exact originating private Telegram message, with a replay-safe delivery receipt.

- Relay private Lumi developer turns for the configured Mesh owner account.

- Rename Daochi to Mesh at mesh.ziran-lang.org, preserving existing account keys, encrypted records and installed-client access.

- Offer each host only package releases it can run: the ZX revision it names (`zx=R`, read from each stored `.zx` header), revisions before 28 for released hosts that name none, and nothing older than its `oldest_host_api`. Serve a release's signed WebAssembly variant to web hosts that ask with `format=wasm`. Package staging keeps every archived release and blob, and the history keeps the newest release of every format, revision and interface.

- Have node-hosted Lumi read every referenced list item and propose one complete developer report with a single Send/Cancel preview; carry expanded tool arguments without truncation.

- Accept full Lumi developer reports up to 32 KiB of UTF-8 text without truncation, preserving account privacy and retry identity.

- Refuse an account backup upload unless it holds only the nonce and sealed bytes after its header, so a plain key can't be stored as a backup.

- Accept Sign in with Google tokens from the Waozi web client on the production node.

- Answer an empty Monero deposit list as an empty array, so the Dew site no longer says the node is not answering for accounts without deposits.

- Keep a password-sealed account backup the node cannot open, released for a login proof; unknown accounts get the same answer as wrong passwords.

- Store passkey-sealed account copies the node can't open, and find an account from a linked Google account when a node sets `MESH_GOOGLE_SIGNIN_CLIENT_IDS`.

- Add Shovey Island as an account unlock with a confirmed Dew price, a 40% launch offer and purchase restoration across devices.

- Require SHA-256 wallet RPC Digest authentication and canonical filesystem components for blob and package requests.

- Count daily Wurm check-ins by the node's UTC clock and grant each daily Dew reward once per account.

- Revoke signed-in sessions durably on logout and device revocation, including active sync connections.
- Bind Google Play credits to the purchasing account and recover pending consumption and refunds in the background.
- Enforce storage allowances atomically across mesh imports and preserve paid deposits when wallet results are incomplete.
- Verify complete gameplay evidence before granting new rewards; retain imported legacy progress without treating unverified marks as proof.
