# Development

The root Go module contains the server, CLI and embedded node. Edit the Go
files directly. The nested module in `bench/compression` isolates experimental
codecs from the server dependencies.

## Where code lives

The two Go files at the repository root expose the command and the embedded C
API. The implementation lives in [internal](../internal). Packages share one
Go module and build into the same executable.

| To change | Start here |
| --- | --- |
| Command dispatch, startup and HTTP routes | [server](../internal/server), [settings](../internal/settings) |
| Request limits, compression, metrics and WebSockets | [transport](../internal/transport), [netutil](../internal/netutil) |
| Login, device keys, bearer tokens and signatures | [authn](../internal/authn), [signing](../internal/signing) |
| Messages, scopes, identifiers and encodings | [protocol](../internal/protocol), [wire](../internal/wire) |
| Tables, migrations and SQL | [schema](../internal/schema), [queries](../internal/queries), [dbutil](../internal/dbutil) |
| Change tracking, client notifications and peer verification | [records](../internal/records), [peers](../internal/peers) |
| App registration, releases and payment records | [catalog](../internal/catalog), [ledger](../internal/ledger) |
| Bot commands and game evidence | [telegram](../internal/telegram), [shovey](../internal/shovey) |
| Inspection output, timestamps and API documentation | [inspect](../internal/inspect), [date](../internal/date), [docs](../internal/docs) |

## Following a sync request

1. [main.go](../main.go) passes the build version to the server.
   [cli.go](../internal/server/cli.go) selects a command. For `serve`,
   [startup.go](../internal/server/startup.go) loads the node identity,
   opens the database and starts the listener and background workers.
2. [Server.Routes](../internal/server/server.go) registers the routes and wraps
   them in [HTTP middleware](../internal/transport/middleware.go). Find
   `POST /api/v1/sync` in [routes_sync.go](../internal/server/routes_sync.go).
   Its `handleSync` method calls [syncHTTPHandle](../internal/server/sync_http.go).
3. The handler reads the request with [transport.ReadJSON](../internal/transport/http_body.go),
   which limits the body size, decodes compressed input and validates the JSON.
   For a request with `encrypted_records_only` set to `true`, follow
   [recordSyncHandle](../internal/server/record_sync.go) to see how the server
   reads a page of records. For changes to the full sync state, follow
   [syncApplicationApplyWithinLimit](../internal/server/sync_application.go).
4. [State history](../internal/records/state_history.go) tracks earlier versions.
   The [sync hub](../internal/records/sync_hub.go) notifies connected clients.

For an embedded node, start at [embedded_host.go](../embedded_host.go). It
exports the C functions declared in [mesh_embedded.h](../native/mesh_embedded.h).
The `mesh_embedded` build tag includes [embedded_runtime.go](../internal/server/embedded_runtime.go),
which sends in-process requests through the same router.

Keep signature domains, installed client header aliases and database keys stable.
The [OpenAPI builder](../internal/docs/openapi.go) embeds [the route descriptions](../internal/docs/openapi_paths.json).
The server and Telegram configuration script share [the command catalogue](../internal/telegram/lumi_commands.json).

## Build and test

Use the Go version specified by `go.mod`, GNU Make, a C compiler, CMake, Git
and Python 3.11 or later. SQLite and the pinned liboqs ML-DSA-44 provider use
cgo. The Makefile configures their compiler and linker flags. Go dependencies
are pinned in `go.mod` and `go.sum`. The `vendor` directory holds the liboqs
submodule, so the Go commands use `-mod=mod`.

```sh
git submodule update --init vendor/liboqs
make build
make test
make test-integration
make test-embedded
make compression-bench
```

`make build` writes `mesh` and `build/mesh.manifest.json`. `make run` starts
the node with the current environment. `make test` runs the Go suite and compiles
the independent fixtures under `testdata`. Package tests live beside the code they
exercise. Cross-package tests that need a running node or database live in
`internal/server`. `make test T=TestContractHTTPBodiesAgainstBaseline` runs
only the matching tests in `internal/server`; add `P=./internal/transport` for
another package. Plain `make test` builds the `internal/server` tests once and
runs them in small batches across four processes beside the other packages. CI
uses the same split on every push. `TEST_SHARDS=1` runs one process.
`make test-integration` runs the signed loopback API fixtures against `mesh`.
`make test-embedded` runs the tagged Go tests and links a C host to
`build/libmesh_embedded.so`. The [compression benchmark](../bench/compression/README.md)
uses a separate Go module.

The [HTTP compression guide](compression.md) describes negotiation and limits.
The [encrypted record profile](encrypted-record-profile-v1.md) defines private
record envelopes. Mesh clients supply key storage, merge policy and platform
transport. The server never receives client private keys.

## Deployment verification

The [Gitea workflow](../.gitea/workflows/ci.yml) deploys code pushes to
`waozi/mesh-server` on `master` automatically once three jobs succeed. Changes
limited to Markdown or `plans/` skip the workflow. A new push cancels outdated
validation jobs. Weekly tests run independently. Only one deployment runs at a
time, and a newer push cannot interrupt an installation or rollback.

- `checks` runs policy checks, lint and the Go suite and builds the server.
  Weekly runs add coverage and race detection.
- `native` tests the Go shared library and standalone server and builds the benchmark.
- `scans` verifies dependencies and Go source.

The deployment job packages one server executable, `mesh`, and its manifest.
The origin verifies the job results, revision and manifest before installation.
Update the origin's root-owned SSH forced command from
[deploy/gitea-origin.py](../deploy/gitea-origin.py) before deploying the first
single-binary artifact. The previous command required a second executable.
The installer backs up and removes the old `mesh-native` executable, its
manifest and the `30-runtime.conf` service override for rollback. The CLI and `mesh.service` both use `/opt/mesh/mesh`.

Every workflow job runs on Build's `build-native` host runner. Set the
repository variable `MESH_DEPLOY_READY` to `true` after verifying the runner and
provisioning the scoped `MESH_SSH_KEY`, `MESH_HOST`, `MESH_SSH_HOST_KEY` and
`MESH_USER` secrets. The workflow uses strict host-key verification and a
job-private SSH directory. The production host retains its existing node and
Google Play credentials. Restrict production workflow writes and manual runs to
trusted maintainers. The shared Build jobs take master pushes and manual or
scheduled runs. Fork code needs an isolated PR executor before adding a PR trigger.

The [website workflow](../.gitea/workflows/pages.yml) tests the static site on
`master` when the site or its publishing scripts change. Set the Gitea repository
secrets `CLOUDFLARE_ACCOUNT_ID` and `CLOUDFLARE_API_TOKEN` with a token scoped to
Cloudflare Pages Edit. Set the repository variable `MESH_PAGES_READY` to `true`
to publish the tested revision to `mesh.waozi.xyz`. The workflow verifies
the public files against that revision. DNS setup is separate.

The `scans` job runs govulncheck with and without native cryptography. Gosec
checks high-severity, high-confidence findings in Go and the native adapters.
Go-licenses checks linked Go dependencies for forbidden and unknown licenses.
Gitea stores the Gosec SARIF report as a job artifact.

The existing installer backs up the database and configuration and rolls back on
readiness or revision failure. Builds stamp `main.BuildVersion` in `main.go`. An unstamped development build reports `dev`. Verify the live
`build_version` through `/api/v1/node` and readiness through `/readyz` over
public HTTPS and link both observations to the exact Gitea run.
