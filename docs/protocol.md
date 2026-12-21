# Sync protocol reference

Start with the [client quickstart](developer-quickstart.md) for the login and
sync sequence. A running node serves its API description at `/openapi.json`.
This guide covers the signed bytes, record formats and compatibility rules.

Use `X-Mesh-*` for new clients. The [migration guide](mesh-migration.md)
explains the older header names and signing domains that remain compatible.

## Client signing keys

New installations register a separate ML-DSA-44 key for each device. The account
signs the registration. Sync transactions carry two 2,420-byte signatures in
padded Base64URL. Collection key envelopes continue to use ML-KEM-768.

Older Inbe and Breeze clients can register and use Ed25519 device and delegate
keys through December 12, 2027 at 23:59:59 UTC. The server clock controls this
window. Each stored public key selects exactly one verifier. Upgraded clients
register a new device ID and keep the older installation key separate. Existing
keys can still be revoked after the cutoff. Deploy server support before
updating clients.

## Privacy model

Mesh uses the client account key for identity and authentication. A client proves control of the account by signing a short-lived challenge with ML-DSA-44, and the server then issues a bearer token for normal sync and social API calls.

The legacy typed sync surface is not end-to-end encrypted against the server. Mirrored app data is stored in SQLite as normal typed rows and JSON payloads so the service can sync, compact, export, derive friend leaderboard stats, and delete account data. This is intentional for compatibility. Operational access to the server database or a valid bearer token can read the typed data those credentials allow.

Protocol clients may also sync `encrypted_records`: opaque per-account private records identified by `collection` and `id`. Mesh stores and versions those blobs for relay, export, deletion, and diagnostics, but does not need to read their contents. Protocol v4 advertises this as the dual-write transition path: upgraded clients can keep sending legacy typed rows for compatibility while also seeding encrypted private records for future mesh-capable clients. Protocol v5 makes encrypted records the primary private-data surface for upgraded clients while legacy typed rows remain available through `include_legacy_data` for compatibility. Released legacy encrypted collections remain valid in v5 so clients do not need an immediate second backfill migration. Public/social projections such as aliases, friend requests, profile icons, and leaderboard stats remain readable server-side by design.

Clients that encrypt the whole sync payload may post an encrypted envelope to `POST /api/v1/sync` with JSON fields `v`, `nonce`, and `ciphertext`. Mesh authenticates the bearer token, stores the envelope bytes opaquely, assigns a normal `server_version`, and returns encrypted envelopes newer than `X-Mesh-Since-Version`. Existing typed clients keep using the same endpoint and JSON shape as before; the server only takes the envelope path when the request body has the explicit encrypted-envelope shape.

Each app has a manifest that declares its keys and collection scopes. Protocol
v6 requires a registered `app_id`, a signed transaction and records in that
app's collections. A bearer token alone does not grant cross-app access.

The built-in `entity` registration covers [shared account data](entity-data.md).
For compatibility, the server treats older requests without an app ID as
Inbe requests. Other apps can use v5 only when their manifests permit it.

Protocol compatibility policy: protocol v1 through v5 are valid through **2027-12-12** for legacy clients covered by app policy. When a future protocol version is deprecated, the immediately previous version must remain valid for at least one additional year, and the current protocol version must always stay valid. App manifests declare their own compatibility windows through `compatibility_until` and `legacy_protocols`.

Accounts can grant access to specific data.

- accepted friends can see the account alias and selected profile/leaderboard stats.
- user-created app grants can share `shared.*`, `friends.*`, or `public.*` encrypted record prefixes with another registered app;
- pending friend request participants can see the request metadata.

## Endpoints

- `GET /api/v1/sync/challenge?user_id=<sha256-public-key-hex>`
- `GET /api/v1/sync/diagnostics`
- `GET /api/v1/sync/ws`
- `POST /api/v1/sync/login`
- `POST /api/v1/sync`
- `POST /api/v1/account/delete`
- `POST /api/v1/account/password/salt`, `POST /api/v1/account/password/verify`, `POST /api/v1/account/password`, `POST /api/v1/account/password/change` and `GET /api/v1/account/password` when the node lists `account-password-v1` (see [account passwords](account-passwords.md))
- `GET /api/v1/apps`
- `POST /api/v1/apps` with `X-Mesh-Admin` when `MESH_ADMIN_TOKEN` is set
- `POST /api/v1/apps/register-signed`
- `GET /api/v1/apps/{app_id}`
- `GET /api/v1/apps/{app_id}/collections`
- `GET /api/v1/node`
- `POST /api/v1/node/pairing/invites`
- `POST /api/v1/node/pairing/accept`
- `POST /api/v1/node/pairing/complete`
- `GET /api/v1/node/peers`
- `POST /api/v1/link/put`, `POST /api/v1/link/get` and `POST /api/v1/link/close` relay one sealed request and response between two devices connecting by QR code; links expire after ten minutes, and a closed link stays closed until then
- `POST /api/v1/namespaces`
- `POST /api/v1/namespaces/claims`
- `GET /api/v1/namespaces/resolve?space_id=<id>&name=<name>`
- `POST /api/v1/node/mesh/export`
- `POST /api/v1/node/mesh/import`

- `POST /api/v1/account/alias`
- `GET /api/v1/account/alias?alias=<name>` (authenticated availability and DEW quote)
- `POST /api/v1/account/alias/purchase` (explicit premium username purchase)
- `GET /api/v1/account/export` (authenticated account data)
- `GET /api/v1/account/app-grants`
- `POST /api/v1/account/app-grants`
- `POST /api/v1/account/app-grants/signed`
- `DELETE /api/v1/account/app-grants/{id}`
- `GET /api/v1/account/app-records?source_app_id=&target_app_id=&collection_prefix=`
- `GET /api/v1/friends`
- `GET /api/v1/friends/requests`
- `POST /api/v1/friends/requests`
- `POST /api/v1/friends/requests/{id}/accept`
- `POST /api/v1/friends/requests/{id}/decline`
- `DELETE /api/v1/friends/{user_id_hash}`
- `PUT /api/v1/profile/stats`
- `GET /api/v1/friends/stats?app=&practice=&metric=`
- `GET /api/v1/publications?format=&author=` (published level collections)
- `POST /api/v1/publications`
- `GET /api/v1/publications/{id}`
- `DELETE /api/v1/publications/{id}`
- `DELETE /api/v1/account`
- `POST /api/v1/account/delete-with-key`
- `GET /openapi.json`
- `GET /healthz`
- `GET /readyz`
- `GET /metrics`
- `GET /`

See [optional node services](node-services.md) for ledger and payment routes.

`POST /api/v1/sync` accepts up to 300 requests a minute per account across its devices; more return `429`. Blobs count toward `MESH_ACCOUNT_STORAGE_LIMIT_BYTES` like records, and deleting an account removes its blob files.

Bearer tokens are intentionally cacheable client-side credentials, not the user's durable login state. Clients should silently run the challenge/sign/login flow again when a token expires or receives a `401`, as long as the local account key still exists. Login responses include `server_time` as Unix seconds so clients can compensate for local clock skew when caching token expiry. Older clients may ignore it. Only an explicit user logout, account deletion, or local account reset should remove the account key.

The WebSocket endpoint accepts bearer auth through `Authorization: Bearer <token>`. Browser clients that cannot set custom WebSocket headers may send `Sec-WebSocket-Protocol: mesh-sync-v1, bearer.<token>`. Legacy `daochi-sync-v1`, `ksync-sync-v1` and `inbe-sync-v1` subprotocols remain accepted. Mesh rejects `?token=` WebSocket URLs so bearer tokens do not leak through request URLs, browser history, or proxy URL logs.

Encrypted envelope clients should send:

- `Authorization: Bearer <token>`
- `X-Mesh-User: <sha256-public-key-hex>`
- `X-Mesh-Client: <client-id>` when available
- `X-Mesh-Since-Version: <last-seen-server-version>` when requesting only newer envelopes
- `X-Mesh-Limit: <count>` when deliberately paging envelope deltas

`X-Ksync-*` header names remain accepted as compatibility aliases. Envelope bodies are relayed as JSON `encrypted_payloads` in the sync response. Mesh does not parse the envelope contents beyond checking that `v` is `1` or `2` and `nonce` and `ciphertext` are non-empty. If a response is paged, `encrypted_payloads_truncated` is `true` and `encrypted_payloads_next_since_version` is the next value to send as `X-Mesh-Since-Version`.

## Signature message

Clients must sign this exact byte string with ML-DSA-44:

```text
daochi-sync-v1
<HTTP_METHOD>
<HTTP_PATH>
<sha256 hex of exact raw request body bytes>
<challenge nonce hex>
```

Legacy `ksync-sync-v1` and `inbe-sync-v1` signed-message contexts remain accepted with their matching legacy signature headers.

The challenge response returns `nonce` as lowercase hex. The challenge is single-use and expires after 60 seconds by default.

Bearer-authenticated `POST /api/v1/sync` requests must include `Authorization: Bearer <token>`, `X-Mesh-User: <sha256-public-key-hex>`, and `Content-Type: application/json`. Legacy account headers remain accepted.

Protocol v6 `POST /api/v1/sync` requests must also include `X-Mesh-Tx`. The header is either raw JSON or base64url JSON with:

- `protocol_version: 6`
- `tx_id` and `nonce`, both replay-protected per account
- `account_id`, matching the bearer account
- `app_id`, matching the request body app ID
- `device_key_id`, matching an active installation key for the account and app
- `method`, `path`, and `body_sha256` for the exact HTTP request
- `expires_at`, no more than 15 minutes in the future
- `signature`, an ML-DSA-44 account signature over the canonical transaction message
- `device_signature`, a signature from the registered device over the same message

Current clients set `signature_context` to `mesh-tx-v1` and sign the following lines with a final LF.

```text
mesh-tx-v1
<protocol_version>
<tx_id>
<account_id>
<app_id>
<device_key_id>
<HTTP_METHOD>
<HTTP_PATH>
<sha256 hex of exact raw request body bytes>
<nonce>
<expires_at unix seconds>
```

Signed `POST /api/v1/account/delete` and legacy `DELETE /api/v1/account` requests must include:

- `X-Mesh-User: <sha256-public-key-hex>`
- `X-Mesh-Signature: <ML-DSA-44 signature>`
- `Content-Type: application/json`

Signed JSON bodies still include `user_id_hash` for compatibility. The server accepts `public_key` and signatures as either base64 or lowercase/uppercase hex. This matches the current C client account storage, which keeps ML-DSA-44 keys as hex strings.

The preferred account deletion endpoint is `POST /api/v1/account/delete`, using the same challenge/signature scheme as login and sync so the private key never leaves the device. `DELETE /api/v1/account` remains supported for older clients that already shipped with that wire shape.

Clients create `mesh-account-key-encrypted-v1` exports locally. The file uses these ASCII lines in order, separated by LF, with an optional final LF.

```text
mesh-account-key-encrypted-v1
algorithm=ML-DSA-44
public_id=<64 lowercase hex characters>
kdf=Argon2id
memory_kib=65536
passes=3
lanes=1
salt=<32 lowercase hex characters>
nonce=<48 lowercase hex characters>
ciphertext=<5152 lowercase hex characters>
```

`public_id` is the SHA-256 digest of the account public key. Derive a 32-byte key from the UTF-8 passphrase with Argon2id v19 (version `0x13`) and a fresh random 16-byte salt. Seal the raw 2560-byte ML-DSA-44 private key with XChaCha20-Poly1305 and a fresh random 24-byte nonce. Encode the ciphertext followed by its 16-byte authentication tag. The associated data is the exact first three lines, including the LF after `public_id`.

To delete with an encrypted export, open it locally and fetch a fresh nonce from `GET /api/v1/sync/challenge?user_id=<public_id>`. Send `POST /api/v1/account/delete-with-key` with `Content-Type: application/json` and a body containing `user_id_hash` and `exported_key` (the full encrypted file text). Use the decrypted key to sign the following LF-terminated message, with the SHA-256 digest of the exact JSON body and the challenge nonce in lowercase hex. Send the resulting signature as hex or base64 in `X-Mesh-Signature`. The node verifies it against the registered account key and consumes the challenge on successful verification.

```text
mesh-sync-v1
POST
/api/v1/account/delete-with-key
<sha256 hex of exact JSON body bytes>
<challenge nonce hex>
```

Existing plaintext exports (`ksync-account-key-v1`, `lyra-account-key-v1`, `account-key-v1`, and `inbe-sync-key-v1`) still work with the same JSON fields. For these files, Mesh verifies possession using the uploaded key and discards it after the request.

## Paging encrypted records

For large v6 encrypted libraries, `POST /api/v1/sync` accepts
`encrypted_records_only: true` and `record_limit` (1–200, default 200).
This signed app-scoped exchange excludes legacy data and account snapshots.
Continue incomplete pages with the returned `record_cursor` (version, collection,
id), retaining `since_server_version` until `changes_complete` is true. Then
checkpoint `server_version` and clear the cursor. Persist records and their
checkpoint atomically. Each response contains at most 200 records and 4 MiB
of ciphertext. Clients must verify `encrypted_records_only` in the response;
older nodes do not implement this mode. Full replacements, legacy writes,
operations and state-hash reconciliation must use the existing sync mode.

## Signed app registration

Nodes can accept self-contained, app-owned manifests through `POST /api/v1/apps/register-signed`. The request body contains:

- `manifest`, including `manifest_version`, an optional `manifest_sequence`, `app_id`, display metadata, Ed25519 app keys, collection prefixes, capabilities, and optional token policies;
- `manifest_signature`, an Ed25519 signature from one active app key over `daochi-app-manifest-v1\n<canonical manifest json>`;
- `approval_signature`, an Ed25519 signature from the node registry key over `daochi-app-approval-v1\n<app_id>\n<manifest_hash>\n`.

An approved manifest stays signed after a newer one replaces it, and anyone may submit it. Give each approval a higher `manifest_sequence` (it sits right after `manifest_version` in the canonical JSON): a node then refuses, with `409`, any manifest whose sequence is lower than the installed one, so an old approval cannot undo a later suspension or key revocation. Mesh peers skip such stale copies. Manifests without the field keep their previous behaviour and hash. A revoked device key ID also stays revoked; registering it again returns `409`.

Each node decides which registry approval key it trusts through `MESH_NODE_REGISTRY_PUBLIC_KEY_HEX` or `MESH_NODE_REGISTRY_PUBLIC_KEY_HEX_FILE`. That keeps registration cross-platform: CLI, TUI, web, mobile, and desktop apps all submit the same signed JSON manifest, and no platform-specific package name is the root of authority.

## Encrypted hierarchy

Protocol v5 clients should put all new private app data in `encrypted_records` and use typed sync only as a backward-compatibility mirror. Existing released legacy encrypted collections are grandfathered.

New v5 collection names use a dotted hierarchy:

- `account.v1.manifest` for the per-account hierarchy manifest;
- `private.<app>.v<version>.<collection>` for encrypted private app records;
- `private.entity.v<version>.<kind>` for the account's own data, such as photos
  or game levels, that every app of the account shares instead of keeping a copy;
- `shared.<app>.v<version>.<collection>` for user-grantable cross-app records;
- `friends.<app>.v<version>.<collection>` for friend-visible app records;
- `public.<app>.v<version>.<collection>` for intentionally public encrypted/public-record namespaces.

The app ID in every declared collection scope must match the manifest's `app_id`, and the first segment must match the declared visibility. Features may reference only scopes declared in that same manifest. This prevents one app from claiming or describing another app's data.

Future private features should add or extend encrypted collections first. Existing v4 encrypted collections may continue to sync without another migration; new private namespaces should use the v5 hierarchy. Legacy typed schema additions are reserved for compatibility with older clients or for public/server-readable projections.

## Publications

People can publish collections of custom game levels for others to find and
play. `POST /api/v1/publications` publishes one from a `format` (1-64
characters of `a-z0-9.-`), a `title` (1-80 bytes of text), a `visibility` and
the `document`, a JSON object of at most 256 KiB that the node keeps as it is. A
`public` publication is for everyone, `friends` for the author's friends, and
`private` for the author alone. Send its `id` to replace one of your own; to
anyone else it answers 404. An account keeps at most 100 publications, and
their documents count toward its storage. `GET /api/v1/publications` lists the
newest public ones, or with `author` (an alias or account ID) the ones that
author lets you see; `format` keeps one kind. Reads need no account: without
an `Authorization` header they see public publications only, limited per
address and cacheable for 15 seconds, so a game can load its published levels
for every player. `GET /api/v1/publications/{id}`
returns a visible publication with its document, and its author removes it
with `DELETE`. Each publication reports its `levels`, the length of the
document's top-level `levels` array. An account may publish or unpublish 60
times an hour and read 120 times a minute.

## Data model

SQLite tables mirror the app data:

- `server_users`
- `server_meditation_logs`
- `server_habits`
- `server_habit_days`
- `server_sessions` including session check-in fields such as mood, energy, stress, notes, and tags
- `server_session_rounds`
- `server_friend_requests`
- `server_friendships`
- `server_apps`
- `server_app_collections`
- `server_app_capabilities`
- `server_app_grants`
- `server_app_grant_audit`
- `server_encrypted_payloads`
- `server_sync_audit`
- `server_profile_stats`
- `token_assets`
- `token_ledger`
- `token_processed_payments`
- `token_spend_nonces`
- `token_payment_intents`
- `token_checkpoints`

Deleting an account removes app sync, social, profile, and governance rows through foreign-key cascade, and its daily chat counts. Token financial audit rows are retained as described above.
