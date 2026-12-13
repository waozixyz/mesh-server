# Mesh

Mesh is a self-hosted sync server for apps that work offline. An app saves
changes on the device, then sends them to a Mesh node when it reconnects.
Other devices can fetch just the changes made since their last sync.

One Go executable runs the server and stores records in SQLite. You can use
one node on its own or pair it with other nodes and choose which apps and
collections they share.

[Source code](https://git.waozi.xyz/ziran/mesh-server) · [Report an issue](https://git.waozi.xyz/ziran/mesh-server/issues)

## Run a local node

You need Git, Go 1.26.12 or later, GNU Make, CMake, a C compiler, Python 3.11+
and OpenSSL. From the repository root, build the server and start it on
`127.0.0.1:8080`.

```sh
git submodule update --init vendor/liboqs
make build

umask 077
node_dir="$HOME/.local/share/mesh"
mkdir -p "$node_dir"
if [ ! -f "$node_dir/token-secret" ]; then
    openssl rand -hex 32 > "$node_dir/token-secret"
fi
export MESH_TOKEN_SECRET_HEX="$(cat "$node_dir/token-secret")"
export MESH_DB="$node_dir/mesh.db"
export MESH_ADDR=127.0.0.1:8080
export MESH_BASE_URL=http://127.0.0.1:8080
export MESH_LAN_DISCOVERY=0
./mesh serve
```

In another terminal, check that the node is ready and inspect its capabilities.

```sh
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS http://127.0.0.1:8080/api/v1/node
```

A ready node returns `"status":"ok"`. Stop it with Ctrl+C. Running the same
commands again reuses the database, node identity and token secret.

## Connect an app

The [client quickstart](docs/developer-quickstart.md) walks through signing in,
registering an app and syncing an encrypted record. A running node serves its
API description at [`/openapi.json`](http://127.0.0.1:8080/openapi.json).

For private data, encrypt records on the device before uploading them. The
node can see record IDs, collection names and sync versions. It can read
plaintext fields sent through older sync formats. See the [encrypted record
format](docs/encrypted-record-profile-v1.md) for the exact bytes to encrypt.

## Guides

- [Run and pair nodes](docs/node-configuration.md) · [Operate a small node](docs/operations-small-node.md)
- [Sync protocol](docs/protocol.md) · [Signed app packages](docs/portable-apps.md)
- [Upgrade an existing node](docs/mesh-migration.md) · [Optional node services](docs/node-services.md)
- [Build, test and embed Mesh](docs/development.md) · [Changelog](CHANGELOG.md)
