# Account passwords

A Mesh account is its ML-DSA-44 key. A password is an extra credential for
one node: it lets an installation check the password before it uses the key,
but it never opens encrypted data or starts sync on its own. Every session
still comes from a signed login.

The node offers passwords when `GET /api/v1/node` lists `account-password-v1`.
The `MESH_ACCOUNT_PASSWORDS` setting controls this and is on by default. With
it off, the routes below are not registered and a login carrying
`password_grant` is refused with `400 invalid password grant`. Clients use the
routes only when the capability is listed.

## Names

A sign-in name is the account's 64-hex public ID (any case) or its current
username, normalized as usernames are: surrounding space and a leading `@`
removed, letters lowercased. After a rename the old username stops resolving.
The public ID always works.

## Client derivation

The password is the exact UTF-8 bytes typed, 1 to 1024 bytes, with no
trimming, normalization or character rules. The client picks 16 random salt
bytes at enrollment and at every change.

```text
derived = Argon2id v1.3(password, salt, memory 65536 KiB, passes 3, lanes 1, 32 bytes)
proof   = SHA-256("mesh-account-password-v1\n" || derived)
```

The proof travels as 64 lowercase hex digits and the salt as 32. The node
stores only `SHA-256(proof bytes)` and compares it in constant time. Passwords
never reach the node, and proofs and grants never appear in its logs.

Test vector: the password `Pässwörd 🔑 with spaces ` (UTF-8, with the final
space) and the salt `000102030405060708090a0b0c0d0e0f` give `derived`
`9c233fa652a13aaf332a8f27f18e20f1c35fdd5b4bdf05b1bf62905571422d3e`, `proof`
`d6fb9277f1bdba2ea33652d6223781ad1d2693415788174e89a456e7f84a69fd` and a
stored verifier of
`3d50dc00d0b8f8a00c5fad576f387b5a8d4a74dddb6423e4fd830bfe0f47bf23`.

## Routes

Bodies are strict JSON of at most 4096 bytes; unknown or repeated fields are
refused. Replies carry `Cache-Control: private, no-store`.

| Route | Authentication | Purpose |
| --- | --- | --- |
| `POST /api/v1/account/password/salt` | none | `{"name"}` → `{"salt"}` |
| `POST /api/v1/account/password/verify` | none | proof → single-use grant |
| `POST /api/v1/account/password` | challenge signature | enroll |
| `POST /api/v1/account/password/change` | challenge signature | change |
| `GET /api/v1/account/password` | bearer | `{"enrolled", "updated_at"}` |

**Salt.** The reply is the credential's salt, or a stable decoy when the name
is unknown or its account has no password. The decoy is the first 16 bytes of
`HMAC-SHA256(token secret, "mesh-password-salt\n" || key)`. The key is the
account's public ID whenever the name resolves, so a username and its ID
answer alike; otherwise it is the normalized name. Invalid names answer
`400 invalid name`.

**Verify.** Send `{"name", "proof", "client_id", "origin"}`. The origin is the
`scheme://host[:port]` the client used. The node accepts its own origin and
its configured `MESH_BASE_URL` origin. Its own origin is the `Host` header,
with `https` when the connection is TLS or when a proxy on the same host sends
`X-Forwarded-Proto`. Forwarded headers from other peers are ignored. A match
answers
`{"account_id", "alias", "grant", "expires_at"}`. An unknown name, an account
without a password and a wrong proof all answer `401 invalid password`.
Malformed input answers `400` with `invalid json`, `invalid name`,
`invalid proof`, `invalid client_id` or `invalid origin`.

**Grant.** A grant is 32 random bytes in unpadded base64url. The node stores
only its SHA-256, together with the account, client ID, origin and an expiry
five minutes ahead. It is not a bearer token, and every bearer route refuses
it. A login spends it by adding `"password_grant"` to the usual signed body.
The node consumes it after the signature and 2FA checks, so a `2fa_required`
or `invalid 2fa code` reply leaves it usable. The grant must be unused,
unexpired and bound to the same `user_id_hash` and `client_id`, and its origin
must be one this request is served under. Otherwise the reply is
`401 invalid password grant`, and the grant is spent either way. Without
`password_grant`, login is unchanged.

**Enroll.** Sign it like login over `/api/v1/account/password`, with 2FA in
`X-Mesh-2FA`. Send `{"user_id_hash", "public_key", "client_id",
"operation_id": 32 hex, "username", "salt", "proof"}`. One transaction does
the following:

1. Registers the account on first use.
2. Applies the username. An empty username keeps the current one, or none.
   An existing username must match: `409 username mismatch`. A new claim
   follows the free-claim rules: `400 invalid username` or
   `409 username taken`, plus `409 username premium` for a catalog name when
   premium usernames are on (buy it with the separate purchase).
3. Stores the credential. If one exists, a retry with the same `operation_id`
   and proof succeeds again; anything else is `409 password exists`.

The reply is the login response plus `account_id`, with a new session.

**Change.** Sign it over `/api/v1/account/password/change`, with 2FA. Send
`{"user_id_hash", "client_id", "operation_id", "proof": current,
"salt": new, "new_proof"}`. A retry of the last change, with the same
`operation_id` and `new_proof`, succeeds again. Otherwise the current proof
must match (`401 invalid password`, `404 no password`). One transaction then
replaces the salt and verifier, spends every outstanding grant and revokes
every session not issued to this `client_id`, including legacy bearers. The
reply is `{"status":"ok"}`.

## Limits

Salt answers 60 requests a minute per address and verify 20. Enrollment and
change follow login: 40 a minute per address and 20 per account. Ten wrong
proofs for one account, or one unknown name, within 15 minutes lock verify
and change for that subject until the window passes. Wrong current proofs
during a change count too. Any limit answers `429 rate limit exceeded`.

A credential belongs to its account: deleting the account holds it with the
rest of the account, and a restoring login brings it back.

`tests/native/check_account_password.py` drives these routes on a disposable
node with real keys and Argon2id proofs; it needs PyNaCl.
