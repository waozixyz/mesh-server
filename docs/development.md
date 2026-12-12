# Development

The root Go module contains the server, CLI and embedded node. Edit the Go
files directly. The nested module in `bench/compression` isolates experimental
codecs from the server dependencies.

## Following a request

1. [main.go](../main.go) dispatches CLI commands. When serving HTTP,
   [startup.go](../startup.go) loads the node identity, opens the store and
   starts background workers.
2. [server.go](../server.go) registers feature routes on the HTTP mux. For
   example, [routes_sync.go](../routes_sync.go) connects the sync handlers and
   [routes_accounts.go](../routes_accounts.go) registers account management.
3. [middleware.go](../middleware.go) handles shared HTTP policy. Handlers use
   [http_body.go](../http_body.go) for bounded reads. Keep protocol domains,
   client header aliases and database keys stable across upgrades.
4. [embedded_host.go](../embedded_host.go) exports the C entry points in
   [mesh_embedded.h](../native/mesh_embedded.h). The `mesh_embedded` build tag
   adds the profile manager and the embedded runtime to the same Go package.

The public API description lives in [openapi.go](../openapi.go) and
[openapi_paths.json](../openapi_paths.json). The server and the Telegram
configuration tool share [lumi_commands.json](../lumi_commands.json).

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
the node with the current environment. `make test` runs the Go suite and
compiles the independent fixtures under `testdata`. To select Go tests, use
`make test TEST_FLAGS='-run TestContractHTTPBodiesAgainstBaseline'`.
`make test-integration` runs the signed loopback API fixtures against `mesh`.
`make test-embedded` runs the tagged Go tests and links a C host to
`build/libmesh_embedded.so`. The [compression benchmark](../bench/compression/README.md)
uses a separate Go module.

The [HTTP compression guide](compression.md) describes negotiation and limits.
The [encrypted record profile](encrypted-record-profile-v1.md) defines private
record envelopes. Mesh clients supply key storage, merge policy and platform
transport. The server never receives client private keys.

## Deployment verification

The [Gitea workflow](../.gitea/workflows/ci.yml) requires three jobs. `checks`
runs policy checks, lint and the Go suite and builds the server. Weekly runs add
coverage and race detection. `native` tests the Go shared library and standalone
server and builds the benchmark. `scans` verifies dependencies and Go source.

The deployment job packages one server executable, `mesh`, and its manifest.
The origin verifies the job results, revision and manifest before installation.
Update the origin's root-owned SSH forced command from
[deploy/gitea-origin.py](../deploy/gitea-origin.py) before deploying the first
single-binary artifact. The previous command required a second executable.
The installer backs up and removes the old `mesh-native` executable, its
manifest and the `30-runtime.conf` service override for rollback. The CLI and `mesh.service` both use `/opt/mesh/mesh`.

Every workflow job runs natively on Build's `build-native` host runner; there
is no Docker image job and no `MESH_CONTAINER_RUNNER` or `MESH_DEPLOY_RUNNER`
variable. Set the
repository variable `MESH_DEPLOY_READY` to `true` after verifying the runner and
provisioning the scoped `MESH_SSH_KEY`, `MESH_SSH_HOST`, `MESH_SSH_HOST_KEY` and
`MESH_SSH_USER` secrets. The workflow uses strict host-key verification and a
job-private SSH directory. The production host retains its existing node and
Google Play credentials. Restrict production workflow writes and manual runs to
trusted maintainers. The shared Build jobs take master pushes and manual or
scheduled runs. Fork code needs an isolated PR executor before adding a PR trigger.

Website publishing follows site paths and uses its separate Cloudflare credential.
Enable the Gitea Pages deploy job with `MESH_PAGES_READY` after provisioning that
credential and retiring the mirror’s site trigger.

Gosec checks high-severity, high-confidence findings in Go and the
native adapters. Go-licenses checks linked Go dependencies for forbidden and
unknown licenses. These checks replace the GitHub-native CodeQL and dependency
review integrations, with different rules and coverage. The container scan
retains its high and critical Trivy gate. SARIF reports are Gitea job artifacts.

The existing installer backs up the database and configuration and rolls back on
readiness or revision failure. Builds stamp `main.BuildVersion` in `version.go`. An unstamped development build reports `dev`. Verify the live
`build_version` through `/api/v1/node` and readiness through `/readyz` over
public HTTPS and link both observations to the exact Gitea run.
