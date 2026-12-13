# Running a Mesh node

Use the [local setup](../README.md#run-a-local-node) to start a single node.
For a long-running service, run `mesh serve` under its own account and persist
its database, identity key and token secret across upgrades. On an existing
installation, follow the [migration guide](mesh-migration.md) first.

## Configuration

| Variable | Purpose |
| --- | --- |
| `MESH_ADDR` | Listen address. Defaults to `127.0.0.1:8080`. |
| `MESH_BASE_URL` | Address clients and invited peers can reach. |
| `MESH_DB` | SQLite database path. Set an explicit path for each new node. |
| `MESH_NODE_NAME` | Display name advertised by the node. |
| `MESH_NODE_IDENTITY_KEY_FILE` | Persistent signing identity. Defaults to `<database>.node-key`. |
| `MESH_TOKEN_SECRET_HEX` | Stable secret for session tokens, at least 32 random bytes encoded as hex. |
| `MESH_ADMIN_TOKEN_FILE` | File holding the operator token used to administer the node. |
| `MESH_NODE_REGISTRY_PUBLIC_KEY_HEX_FILE` | Public key used to verify app approvals. |
| `MESH_LAN_DISCOVERY` | Advertise the node on the local network. Set to `0` to disable. |
| `MESH_ACCOUNT_STORAGE_LIMIT_BYTES` | Storage limit per account. Zero disables the limit. |

Account naming, purchase options and sign-in providers are [node settings](node-services.md).
They are independent of peer pairing and app registration.

Generate the token secret once with `openssl rand -hex 32`. Save it privately.
Changing the secret invalidates active sessions. The local setup stores it in
`$HOME/.local/share/mesh/token-secret`. Set `MESH_ADMIN_TOKEN_FILE` to a file
readable by the service. A nonempty `MESH_ADMIN_TOKEN` takes precedence.

`MESH_ENCRYPTED_PAYLOAD_MAX_RETURN`, `MESH_ENCRYPTED_PAYLOAD_MAX_ACCOUNT_BYTES`
and `MESH_ENCRYPTED_PAYLOAD_RETENTION_DAYS` control whole-envelope paging,
account limits and retention. Their default value of zero disables each limit.

## Health and inspection

`GET /healthz` reports whether the HTTP server responds. `GET /readyz` also
checks the database, token secret and signature verifier. `GET /api/v1/node`
reports the node identity, build version, protocol range and capabilities.

`GET /api/v1/node` includes aggregate `usage` counts for public node dashboards:
registered users, users active in the last 30 days, registered clients, clients
active in the last 30 days, distinct connected WebSocket users, and current
WebSocket client connections. `/metrics` publishes the same aggregate user and
client gauges with `mesh_*` names; legacy `ksync_*` metric aliases remain for
existing dashboards.

The `inspect` command opens the database read-only. It needs neither a server token secret nor a node identity. For an offline copy of the database, run

```sh
./mesh inspect --db /var/lib/mesh/mesh.db summary
./mesh inspect --db /var/lib/mesh/mesh.db doctor <user_id_hash>
```

`inspect doctor` prints redacted account status, sync versions, table counts, recent client protocol hints, and recent sync audit metadata. Use `--full` only when you intentionally need unredacted IDs.

## Pairing and replication

Each node retains an Ed25519 identity. LAN discovery advertises candidates
using mDNS. A discovered node needs explicit approval before it can replicate.

1. Set a reachable `MESH_BASE_URL` on each node.
2. Create a single-use invitation with `POST /api/v1/node/pairing/invites`.
   Choose the direction of transfer, apps, collections and data classes.
3. Send the invitation to the other operator. Accept it there with
   `POST /api/v1/node/pairing/accept`. That node signs the acceptance and
   returns it to the inviter.
4. Check `GET /api/v1/node/peers` on both nodes to verify the agreed scope.

When the admin token is configured, provide it in `X-Mesh-Admin` for pairing
and namespace writes. Without it, only direct loopback requests qualify.
Set the token before administering a node through a reverse proxy.

`MESH_KNOWN_NODES` lists peers to contact. Use a comma between peers and a
semicolon between a peer's settings. A peer can limit direction (`sync`),
apps, collections, trust spaces and data classes. Set `MESH_NODE_SYNC_INTERVAL_SECONDS`
to a positive interval for periodic pulls. `MESH_NODE_SYNC_BATCH_LIMIT` caps
record pages. A shared token without a node ID does not authenticate a peer.

A node verifies replicated app manifests against its own registry authority
before accepting records. Peers can exchange signed manifests, encrypted app
records, deletions and signed names within their configured scope. Payments,
account profiles and whole-request encrypted envelopes do not replicate.

A trust space gives a local authority control over labels such as
`mesh://<space-id>/home`. Approved peers can replicate signed claims. The
signing key stays on the authority node.

Deletions replicate too: exports carry record tombstones in a separate
`deletions` field, and imports apply them when the tombstone timestamp is at
least as new as the stored record. Older peers that do not know the field
ignore it, so mixed-version meshes keep working. Account deletion and full
client re-syncs (`full_sync_requested`) propagate as per-record tombstones,
and applying an imported delete re-logs it locally, letting a deletion travel
multiple hops. A full re-sync replaces only the calling app's data: Inbe
(including requests without `app_id`) clears the typed tables, envelopes,
account-wide records and its own collections, and any other app clears only
its own collections.

Records resolve by their `updated_at`, last writer wins. A client or peer may
date a record or deletion at most five minutes ahead of the receiving node's
clock; a later time is stored as that limit, so it cannot block later edits.
A stored record dated beyond the limit, written before it existed, yields to
the next edit.

## Reverse proxy

For a public node, terminate TLS at a reverse proxy and bind Mesh to loopback.
For nginx, define `$connection_upgrade` in the `http` block.

```nginx
map $http_upgrade $connection_upgrade {
    default upgrade;
    '' close;
}
```

Add this location to the TLS-enabled server block for your node.

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $connection_upgrade;
}
```

Use your normal ACME flow for TLS certificates.

Per-address rate limits trust forwarding headers only from a loopback peer. Behind Cloudflare, `CF-Connecting-IP` names the client; otherwise Mesh uses the last `X-Forwarded-For` entry, the one your proxy appended. The first entry is whatever the client sent and is never used. A proxy that does not append `$remote_addr` (or set `CF-Connecting-IP`) puts every client in one bucket.
