# Spec: container-9-registry-interop

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | containers |
| Release reason | A post-release validation spec split from `spec-container-7-followup` (F-9). Adds real-server Docker and live public registry interop tests for the pull-only OCI registry client plus a minimal runnable Go hello fixture image; does not change shipped `ze` behavior. |
| RFC gaps | - |
| Depends | - |
| Phase | IMPLEMENT |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Docker and live public registry interoperability tests for the OCI registry client (`internal/plugins/container/registry`) were moved out of `spec-container-2-image-store` at closure because the earlier container-suite verification environment lacked a Docker daemon and live public internet access. They were carried as F-9 in `spec-container-7-followup` and are split here.

Items owned by this spec:
- `test/interop-container/hello/main.go` and `test/interop-container/Dockerfile.hello` building a minimal static Go HTTP server (zero Ze imports) that listens on `PORT` or `:8080`, serves HTTP `200` with `"hello\n"` on `GET /`, and shuts down cleanly on `SIGINT`/`SIGTERM`.
- `test/interop-container/Dockerfile.registry` building a pinned CNCF Distribution `v3.1.4` (`fc2200e74c2adf7378c96147770e1c13f1fb286f`) static registry binary.
- `TestRegistryInteropDistribution` (`//go:build docker`) proving `registry.Client` against a real CNCF Distribution container on loopback plain HTTP `:5000` (anonymous pull of a synthetic multi-layer OCI image and the compiled `hello` binary image, `htpasswd` bcrypt Basic auth challenge handling, and digest/size mismatch refusal), plus verifying the built `hello` container starts via `labtest.Start` and returns HTTP `200` with body `"hello\n"` on `GET /`.
- `TestRegistryInteropRedis` (`//go:build docker`) pushing the pinned Redis OCI layout from `cache/container-seed/redis` (pinned by `test/interop-container/redis.pin`) into a real CNCF Distribution container and pulling it back through `registry.Client` (running-platform index selection and full layer/config digest verification), refusing cleanly when the seed is absent under `ZE_REQUIRE_DOCKER=1`.
- `TestRegistryLivePublicPull` (`//go:build live`) pulling the pinned image from `test/interop-container/hello.pin` (when published on `ghcr.io/ze-software/ze-hello`) or falling back to `test/interop-container/redis.pin` (`docker.io`), proving live anonymous bearer token exchange, cross-host CDN blob redirect handling, platform selection, and SHA-256 verification.
- Wiring `cache/container-seed` restore/fetch/save in `.github/workflows/evidence-nightly.yml` job `docker-peers` (matching `.github/workflows/qemu-nightly.yml`) with an `internal/le/workflowcheck` test pinning that step before `./le test integration docker-peers`.

The goal: prove Ze's pull-only OCI registry client interoperates with a real CNCF Distribution `v3.1.4` registry (our minimal runnable Go `hello` image, synthetic images, and pinned Redis) and with a live public registry, while keeping nightly CI (`docker-peers`) self-contained and deterministic.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide boundaries and test rules
  → Constraint: shipped `ze` never links `internal/le` or test fixtures; `labtest` is imported only from `_test.go` files; shared Docker daemon forbids host-wide destructive Docker commands (`prune`, unowned `rm`/`rmi`).
- [ ] `internal/plugins/container/README.md` - Container plugin ownership boundary and package layout
  → Constraint: `internal/plugins/container/registry` owns reference completion, manifests, digest-verified blobs, and token/basic auth; it stores nothing and writes no log line.
- [ ] `docs/architecture/container/image-store.md` - Registry client contract, auth, redirect, mirror, and verification rules
  → Constraint: pull-only client checks manifest/config/blob sizes and SHA-256 digests strictly, retries transport/5xx errors three times, never retries mismatches, answers a 401 once per request, and sends `Authorization` only to the exact canonical host and port it was obtained for.
- [ ] `docs/architecture/testing/interop.md` - Docker interop conventions, `labtest`, build tags (`docker`, `live`), and peer-source verification rules
  → Constraint: package tests start peer containers via `labtest.Start(t, spec)` (never raw `exec.Command("docker")`), skip when Docker is absent unless `ZE_REQUIRE_DOCKER=1` is set, and cite peer source behavior read at the pinned version (`v3.1.4` Facts row in `interop.md`).
- [ ] `docs/architecture/testing/ci-workflows.md` - GitHub Actions workflow mapping and `internal/le/workflowcheck` pins
  → Constraint: steps a nightly job cannot run without are pinned by a unit test in `internal/le/workflowcheck` so the job fails loudly if a later edit removes the step.
- [ ] `docs/functional-tests.md` - Docker peer and container-seed invocation (`./le test integration docker-peers`, `./le test container-seed fetch`)
  → Decision: `docker`-tagged tests run under `./le test integration docker-peers`; `cache/container-seed/redis` is populated and verified by `./le test container-seed fetch`; `live`-tagged tests run explicitly with `-tags "... live"` and network access.

**Key insights:**
- Docker `29.9.2` IS available on `claude` outside the sandbox, and `cache/container-seed/redis` (108 MiB) is already cached locally, so both `docker`-tagged tests (and the runnable `hello` container proof) can be implemented and executed live on this host.
- `.github/workflows/evidence-nightly.yml` job `docker-peers` runs `./le test integration docker-peers` without restoring/fetching `cache/container-seed` (unlike `qemu-nightly.yml` lines 115–127), so adding `TestRegistryInteropRedis` under `//go:build docker` requires adding the seed cache/fetch step to `evidence-nightly.yml` in the same change.
- CNCF Distribution `v3.1.4` (`fc2200e74c2adf7378c96147770e1c13f1fb286f`, released 2026-12-08) builds as a static `CGO_ENABLED=0` Go binary from `./cmd/registry`; its `htpasswd` auth plugin reads bcrypt hashes only and emits `WWW-Authenticate: Basic realm=%q`.
- `buildtag.Packages(root, "docker")` in `internal/le/test/integration/dockerpeers.go` automatically discovers any package under `internal/` with a `//go:build docker` test file and runs it with `ZE_REQUIRE_DOCKER=1`; `live`-tagged files stay out of `docker-peers`.
- Placing the standalone `hello` HTTP server under `test/interop-container/hello/` mirrors `test/interop/freertr-entrypoint/main.go`: a standalone `package main` with zero Ze imports, compiled cleanly into a `FROM scratch` container image running as `65532:65532`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/container/registry/client.go` - `Config`, `New`, `TransportHTTP`/`TransportHTTPS`, `Credentials.basic`, retries, redirects, canonical host `Authorization` scoping.
- [ ] `internal/plugins/container/registry/auth.go` - `answerChallenge`, `token`, `tokenOnce`, `parseChallenge`, RFC 7235/7617 enforcement.
- [ ] `internal/plugins/container/registry/manifest.go` - `Resolve`, `acceptManifests`, `manifestSizeMax`, `configSizeMax`, `layersMax`, platform selection.
- [ ] `internal/plugins/container/registry/blob.go` - `FetchBlob`, `BlobFile`, `copyVerified` SHA-256 and exact-size verification with empty-file cleanup on failure.
- [ ] `internal/plugins/container/registry/reference.go` - `ParseReference`, `ParseDigest`, `hubName`/`hubEndpoint` mapping (`docker.io` to `registry-1.docker.io`).
- [ ] `internal/plugins/container/registry/errors.go` - `Failure` classes (`unreachable`, `auth-refused`, `not-found`, `digest-mismatch`, `refused`) and error redaction.
- [ ] `internal/plugins/container/registry/pull_test.go`, `verify_test.go`, `rfc7235_challenge_test.go`, `rfc7617_challenge_test.go` - in-process test suite using `internal/test/ociregistry`.
- [ ] `internal/test/ociregistry/layout.go` - `SeedLayoutDir`, `SeedLayoutDirFor`, `LayoutBlobPath`, `LayoutImageName`, `SeedCommand`.
- [ ] `internal/le/interoplab/labtest/labtest.go`, `container.go`, `pull_docker.go`, `pull_live.go` - `labtest.Start`, `Spec.Dockerfile`, `Spec.Entrypoint`/`Command`, `ZE_REQUIRE_DOCKER=1`, and `live` pull-skip behavior.
- [ ] `internal/le/test/integration/dockerpeers.go` - automatic package discovery for `//go:build docker` tests.
- [ ] `internal/le/test/containerseed/seed.go` - fetches and verifies `test/interop-container/*.pin` into `cache/container-seed/<name>`.
- [ ] `internal/le/workflowcheck/docker_peers_userns_test.go` - pins required setup steps before `./le test integration docker-peers` in `evidence-nightly.yml`.
- [ ] `.github/workflows/evidence-nightly.yml` - `docker-peers` job (currently lacks `cache/container-seed` restore/fetch/save).
- [ ] `.github/workflows/qemu-nightly.yml` - existing `cache/container-seed` restore/fetch/save pattern (lines 115–127).
- [ ] `test/interop-container/redis.pin` - pinned Redis index digest (`docker.io/library/redis@sha256:1f88291b4c57bdf249f02eb085a8669889b2d2954e91d4de5118a5da6b78dd53`).
- [ ] `test/interop-flowexport/Dockerfile.collectors`, `test/interop/Dockerfile.stayrtr`, `test/interop/freertr-entrypoint/main.go` - existing pinned upstream Dockerfile and standalone `test/` Go binary conventions.

**Behavior to preserve:**
- All existing in-process tests in `internal/plugins/container/registry/` continue to pass unchanged without Docker or network access.
- `registry.Client` remains pull-only, strictly digest/size-verifying, and zero-log; no shipped production code in `internal/plugins/container/registry/` changes.
- `docker-peers` excludes `live`-tagged tests so nightly `docker-peers` does not depend on external network rate limits.

**Behavior to change:**
- Add the new minimal runnable static Go HTTP greeting server and its Dockerfile under `test/interop-container/` (serves HTTP `200` `"hello\n"` on port `8080`).
- Add `Dockerfile.registry` under `test/interop-container/` (pinned CNCF Distribution `v3.1.4`).
- Add `docker`-tagged interop tests (`TestRegistryInteropDistribution`, including the runnable `hello` container check, and `TestRegistryInteropRedis`) in `internal/plugins/container/registry/`.
- Add `live`-tagged interop test (`TestRegistryLivePublicPull`) in `internal/plugins/container/registry/`.
- Add `cache/container-seed` restore/fetch/save steps to `.github/workflows/evidence-nightly.yml` job `docker-peers` and pin their ordering via a unit test in `internal/le/workflowcheck/`.
- Update `test/README.md`, `docs/architecture/container/image-store.md`, `docs/architecture/testing/interop.md`, `docs/architecture/testing/ci-workflows.md`, and `docs/functional-tests.md` once the tests land.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `ociregistry` | `internal/test/ociregistry/` | In-process OCI registry test server and OCI layout reader (`SeedLayoutDir`, `LayoutBlobPath`) | extends: reuses `SeedLayoutDir` and `LayoutBlobPath` in `TestRegistryInteropRedis`; in-process server stays for unit tests |
| `redis.pin` | `test/interop-container/redis.pin` | Pins the published Redis OCI index digest | extends: read by `TestRegistryInteropRedis`, and by `TestRegistryLivePublicPull` when `hello.pin` is not yet published |
| `labtest.Start` | `internal/le/interoplab/labtest/labtest.go` | Builds `Spec.Dockerfile`, starts a labeled container, waits on `Spec.Ready`, dumps logs on failure, removes container in `t.Cleanup` | extends: starts the Distribution `v3.1.4` peer container and the runnable `hello` container in `TestRegistryInteropDistribution` and `TestRegistryInteropRedis` |
| `docker-peers` runner | `internal/le/test/integration/dockerpeers.go` `dockerPeersArgv` | Discovers every package under `internal/` with a `//go:build docker` test file and runs it with `ZE_REQUIRE_DOCKER=1` | extends: automatically discovers `internal/plugins/container/registry` once `interop_docker_test.go` is added |
| `container-seed` | `internal/le/test/containerseed/seed.go` `seedCheckout` | Copies pinned images from `test/interop-container/*.pin` into `cache/container-seed/<name>` and verifies digests locally on hit | extends: called by `evidence-nightly.yml` `docker-peers` job before `TestRegistryInteropRedis` runs |
| `qemu-nightly` seed cache | `.github/workflows/qemu-nightly.yml` lines 115–127 | Restores, runs `./le test container-seed fetch`, and saves `cache/container-seed` keyed on `test/interop-container/*.pin` | extends: copies the exact cache/fetch/save pattern into `evidence-nightly.yml` job `docker-peers` |
| `workflowcheck` | `internal/le/workflowcheck/docker_peers_userns_test.go` | Pins required setup steps before `./le test integration docker-peers` in `evidence-nightly.yml` | extends: adds a sibling test pinning the `container-seed` step before `./le test integration docker-peers` |
| `test/` helper binaries | `test/interop/freertr-entrypoint/main.go` | Standalone zero-Ze-import `package main` Go helper compiled inside an interop Dockerfile | extends: `test/interop-container/hello/main.go` follows the exact same standalone placement and zero-Ze-import rule |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/container/image-store.md` | The registry client | `// Design:` and doc anchors of `internal/plugins/container/registry/*.go` | "A 401 is answered once per request." | agrees | `TestRegistryInteropDistribution` tests `htpasswd` Basic auth challenge handling against a real Distribution container that returns 401 with `WWW-Authenticate: Basic realm=...` once per unauthenticated request, and verifies wrong credentials fail with `FailureAuthRefused` without looping. |
| `docs/architecture/container/image-store.md` | The registry client | `// Design:` and doc anchors of `internal/plugins/container/registry/*.go` | "The authorization header goes only to the exact host and port it was obtained" | agrees | `registry.Client.follow` enforces canonical host/port scoping (proven by `TestRedirectToOtherHostDropsAuthorization`); `TestRegistryLivePublicPull` proves the live cross-host CDN blob redirect completes end-to-end. |
| `docs/architecture/testing/interop.md` | Facts | Peer source requirement in `ai/rules/interop-and-goal-validation.md` | "CNCF Distribution `v3.1.4` (`fc2200e74c2adf7378c96147770e1c13f1fb286f`) builds as a static `CGO_ENABLED=0` Go binary from `./cmd/registry`, supports `htpasswd` Basic authentication reading bcrypt hashes only and emitting `WWW-Authenticate: Basic realm=%q`, sets `Content-Type`, `Content-Length`, `Docker-Content-Digest`, and `Etag` on manifest `GET`/`HEAD`, and serves blobs through `blobServer.ServeBlob` (redirecting when `bs.redirect` and `driver.RedirectURL` return a URL)." | agrees | `Dockerfile.registry` pins commit `fc2200e74c2adf7378c96147770e1c13f1fb286f` (`v3.1.4`), `TestRegistryInteropDistribution` supplies a bcrypt `htpasswd` file for Basic auth, and digest/size checks rely on Distribution's `Content-Type`, `Content-Length`, and `Docker-Content-Digest` headers. |
| `docs/architecture/testing/interop.md` | A package test's own server container (labtest) | Peer test infrastructure convention | "A package `_test.go` that needs one real server, such as stayrtr for the RPKI client, starts it with `labtest.Start(t, spec)` from `internal/le/interoplab/labtest`, never with its own `exec.Command("docker")`." | agrees | `TestRegistryInteropDistribution` (both Distribution and `hello` containers) and `TestRegistryInteropRedis` start containers strictly through `labtest.Start` using `Spec.Dockerfile`. |
| `docs/architecture/testing/ci-workflows.md` | Where each suite runs | Primary design doc of `.github/workflows/` | "A step a job cannot run without (a binary it builds, a restriction it lifts) is pinned by a test in `internal/le/workflowcheck`, which goes red when the step leaves the workflow." | agrees | Adding `cache/container-seed` restore/fetch/save to `evidence-nightly.yml` job `docker-peers` includes a matching unit test in `internal/le/workflowcheck/` pinning that `./le test container-seed fetch` runs before `./le test integration docker-peers`. |
| `docs/architecture/le-tooling.md` | Design decisions | Primary design doc of `internal/le/workflowcheck` (`internal/le/README.md`) | "For Codex CLI, use the in-process adapter and verified reads." | agrees | This spec adds only a workflowcheck unit test and touches no Codex CLI adapter, check chain, or read-verification policy. |
| `docs/architecture/appliance/docker-host.md` | Design decisions | `// Design:` page of `internal/le/workflowcheck/docker_host_build_test.go` | "The QEMU test guest carries Python and ExaBGP, as test-only contents of the docker-host image pinned by checksum" | agrees | This spec does not modify the docker-host image, Python, or ExaBGP; it adds a pinned Distribution `v3.1.4` peer container, the minimal Go `hello` fixture image, and `evidence-nightly.yml` seed caching. |
| `standards/rfc/short/rfc7235.md` | Compliance Checklist | `RFC requirement:` tag in `internal/plugins/container/registry/rfc7235_challenge_test.go` | "[RFC7235-2.1-1] [MUST] Authentication parameters are name=value pairs, where the name token is matched case-insensitively, and each parameter name MUST only occur once per challenge. (§2.1) {superseded: unextracted §11.2; RFC 9110 Section 11.2 keeps the rule that each parameter name MUST only occur once per challenge. standards/rfc/short/rfc9110.md carries it as RFC9110-11.2-1, in an out-of-scope reference summary that binds Ze to none of its rows}" | agrees | No parser change is made; `TestRegistryInteropDistribution` exercises `parseChallenge` end-to-end against Distribution `v3.1.4`'s `Basic realm="..."` header. |
| `standards/rfc/short/rfc7617.md` | Compliance Checklist | `RFC requirement:` tag in `internal/plugins/container/registry/rfc7617_challenge_test.go` | "[RFC7617-2-3] [MUST] unknown parameters MUST be ignored by recipients (§2)" | agrees | No change to Basic challenge handling; `TestRegistryInteropDistribution` verifies real Basic auth success with valid credentials and `FailureAuthRefused` with wrong or missing credentials. |
| `standards/rfc/short/rfc9110.md` | Compliance Checklist | Obsoletes `rfc7235` in `standards/rfc/graph.tsv` | "[RFC9110-11.2-1] [MUST] Authentication parameters are name/value pairs, where the name token is matched case-insensitively and each parameter name MUST only occur once per challenge. (§11.2)" | agrees | Informational successor reference only (out-of-scope reference summary); no production HTTP or challenge-parsing behavior changes. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test integration docker-peers` discovers `internal/plugins/container/registry` via `//go:build docker` and runs `TestRegistryInteropDistribution` (which also builds/runs `Dockerfile.hello` via `labtest.Start`) and `TestRegistryInteropRedis` with `ZE_REQUIRE_DOCKER=1`.
- An explicit `go test -tags "<test-tags> live" -run TestRegistryLivePublicPull ./internal/plugins/container/registry` runs `TestRegistryLivePublicPull` with live network access.
- Both `docker`-tagged tests start a local CNCF Distribution `v3.1.4` container on plain HTTP `:5000` via `labtest.Start` built from `test/interop-container/Dockerfile.registry`.

### Transformation Path
1. `labtest.Start` builds `test/interop-container/Dockerfile.hello` (`hello/main.go`, static `CGO_ENABLED=0`, `FROM scratch`, user `65532:65532`), starts it publishing TCP port `8080`, and `TestRegistryInteropDistribution` verifies `GET /` returns HTTP `200` with exact body `"hello\n"`.
2. In `TestRegistryInteropDistribution`, the test pushes a multi-layer OCI image (plus a single-layer OCI image carrying the compiled `hello` binary) over plain HTTP `/v2/` (`POST`/`PUT`) into the running Distribution `v3.1.4` container, then pulls both via `registry.Client.Resolve` and `registry.Client.FetchBlob`.
3. A second `labtest.Start` configuration starts Distribution with `auth.htpasswd` enabled (bcrypt hash), verifying anonymous pull fails `FailureAuthRefused`, wrong password fails `FailureAuthRefused`, and valid credentials succeed.
4. In `TestRegistryInteropRedis`, the test reads `test/interop-container/redis.pin` and `cache/container-seed/redis` (via `ociregistry.SeedLayoutDir` and `ociregistry.LayoutBlobPath`), pushes every blob, the running-architecture platform manifest, and a single-entry OCI index wrapping it into the Distribution container, then pulls via `registry.Client.Resolve` and `FetchBlob`, verifying the resolved platform manifest, config, and every layer digest/size match `cache/container-seed/redis`.
5. In `TestRegistryLivePublicPull`, the test reads `test/interop-container/hello.pin` if present (otherwise `test/interop-container/redis.pin`), builds an HTTPS anonymous `registry.Client`, calls `Resolve` and `FetchBlob` for the running architecture, and verifies SHA-256 and exact sizes against the declared descriptors.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Test HTTP client ↔ `hello` container | Plain HTTP `GET /` on loopback published TCP port `8080` via `labtest.Start` | No |
| Registry client ↔ Distribution `v3.1.4` container | Plain HTTP OCI Distribution API (`/v2/`) over loopback published port `5000` via `labtest.Start` | No |
| Registry client ↔ Public registry (`ghcr.io` via `hello.pin` once published, or `docker.io` via `redis.pin`) | HTTPS OCI Distribution API + anonymous bearer token exchange + cross-host CDN blob redirect | No |
| Test harness ↔ Local Redis seed (`cache/container-seed/redis`) | Read-only OCI layout files under `os.OpenRoot` (`ociregistry.SeedLayoutDir`, `LayoutBlobPath`) | No |
| Nightly CI (`evidence-nightly.yml`) ↔ `cache/container-seed` | `actions/cache/restore`, `./le test container-seed fetch`, `actions/cache/save` | No |

### Changed-Wire Census

No wire format, config schema, CLI grammar, or plugin protocol changes. This is a test-only and CI-workflow spec that exercises the existing pull-only OCI Distribution API client (`internal/plugins/container/registry/`) and existing `test/interop-container/redis.pin` / `cache/container-seed/redis` formats without editing any producer or parser.

**Search evidence:** Searched `internal/plugins/container/registry/`, `test/interop-container/`, `internal/le/test/integration/dockerpeers.go`, and `.github/workflows/evidence-nightly.yml` for `/v2/`, `redis.pin`, `Dockerfile.registry`, `Dockerfile.hello`, and `container-seed` (controls: `internal/plugins/container/registry/manifest.go` `acceptManifests` and `internal/le/test/containerseed/seed.go` `pinDirRel`). No existing wire writer or reader changes.

### Integration Points
- `internal/le/test/integration/dockerpeers.go` discovers `internal/plugins/container/registry` automatically via `//go:build docker`.
- `.github/workflows/evidence-nightly.yml` job `docker-peers` populates and verifies `cache/container-seed` before invoking `./le test integration docker-peers`.
- `internal/le/workflowcheck/docker_peers_seed_test.go` pins that step ordering.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Tests drive `registry.New`, `Client.Resolve`, and `Client.FetchBlob` directly through `labtest.Start` |
| No unintended coupling (components stay isolated) | Yes | `labtest` is imported only from `//go:build docker` `_test.go` files; `hello/main.go` imports only Go stdlib; zero shipped `ze` imports |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `labtest.Start`, `ociregistry.SeedLayoutDir`/`LayoutBlobPath`, `test/interop-container/redis.pin`, `test/interop/freertr-entrypoint` placement convention, and `qemu-nightly.yml` cache steps |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Production `registry` package untouched; tests stream layer blobs from disk without buffering full Redis layers in RAM |
| Registration over hardcoding, outbound | Yes | `docker-peers` discovers `internal/plugins/container/registry` dynamically from its `//go:build docker` constraint |
| Registration over hardcoding, inbound | Yes | No new registries, commands, or config leaves added |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Docker `29.9.2` and `cache/container-seed/redis` are available on `claude` outside the sandbox, so `docker`-tagged tests run locally here; CI (`evidence-nightly.yml`) needs the `cache/container-seed` step to run `TestRegistryInteropRedis` | Observed `docker info` returning `29.9.2` and `cache/container-seed/redis/` present on 2026-12-21; `.github/workflows/evidence-nightly.yml` lines 40–75 lacked the seed step | On a host without Docker, `labtest.Start` skips unless `ZE_REQUIRE_DOCKER=1` | Running `./le test integration docker-peers` (or scoped `go test -tags "... docker"`) on `claude` and `TestDockerPeersSeedsContainerImagesBeforeItsTests` | confirmed |
| A-2 | CNCF Distribution `v3.1.4` accepts `PUT` of OCI image manifests, indexes, and blobs over plain HTTP `/v2/` with default filesystem storage and no TLS when `http.addr` is `:5000` | `cmd/registry/config-example.yml` and `registry/handlers/manifests.go` read at `fc2200e74c2adf7378c96147770e1c13f1fb286f` | Would need TLS cert configuration in the test container | `TestRegistryInteropDistribution` and `TestRegistryInteropRedis` live push/pull runs on 2026-12-21 | confirmed |
| A-3 | Distribution `v3.1.4` runs cleanly as a non-root user (`65532:65532`) with writable storage directory (e.g. `/var/lib/registry` owned by `65532:65532` or `/tmp/registry`) | Static Go binary from `./cmd/registry` matching `test/interop-flowexport/Dockerfile.collectors` non-root convention | Adjust Dockerfile directory ownership or entrypoint config | `TestRegistryInteropDistribution` (`anonymous-and-mismatch` and `basic-auth`) and `TestRegistryInteropRedis` live container runs on 2026-12-21 | confirmed |
| A-4 | `test/interop-container/Dockerfile.hello` builds a tiny static `CGO_ENABLED=0` Go binary into `FROM scratch` and serves HTTP `200` `"hello\n"` on TCP port `8080` as user `65532:65532` | Go stdlib `net/http` only, mirroring `test/interop/freertr-entrypoint/main.go` | Adjust Dockerfile flags or port binding | `TestRegistryInteropDistribution/hello-container` PASS (`40.549s`) on 2026-12-21 | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Live public pull test is rate-limited by Docker Hub when `hello.pin` is not yet published | HTTP 429 from `registry-1.docker.io` or `auth.docker.io` | Keep `TestRegistryLivePublicPull` strictly behind `//go:build live` (excluded from `docker-peers`) and support `test/interop-container/hello.pin` on `ghcr.io` once published |
| R-2 | Nightly CI `docker-peers` job fails on missing `cache/container-seed/redis` | `TestRegistryInteropRedis` fails naming `./le test container-seed fetch` | Add `actions/cache/restore`, `./le test container-seed fetch`, and `actions/cache/save` to `.github/workflows/evidence-nightly.yml` job `docker-peers` and pin via `internal/le/workflowcheck` |
| R-3 | Distribution `v3.1.4` `htpasswd` rejects non-bcrypt hashes (e.g. SHA/MD5/plaintext) | 401 on valid credentials during `TestRegistryInteropDistribution` | Generate a bcrypt hash when configuring the auth test container |
| R-4 | Docker Hub's `redis.pin` digest is garbage-collected upstream | HTTP 404 on `TestRegistryLivePublicPull` | Test fails loudly naming `test/interop-container/redis.pin` and the refresh command; local `TestRegistryInteropRedis` remains unaffected via cache |
| R-5 | Pushing the full multi-layer Redis image (~55 MiB per arch) hits `docker-peers` 900s timeout if pushed naively | Slow test runtime in `TestRegistryInteropRedis` | Push only the running architecture's manifest + config + layers (and a single-entry index wrapping it), streaming blobs directly from `os.Open` without buffering layers in RAM |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Test-only and nightly-CI-workflow additions; zero runtime risk to shipped `ze` |
| How is it reverted? | Single commit revert |
| Who else touches this path? | `internal/plugins/container/registry/`, `test/interop-container/`, `.github/workflows/evidence-nightly.yml`, and `internal/le/workflowcheck/` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test integration docker-peers` | → | `registry.Client` (`Resolve`, `FetchBlob`, `answerChallenge`) and `hello` HTTP server | `TestRegistryInteropDistribution`, `TestRegistryInteropRedis` |
| `go test -tags "<test-tags> live" ./internal/plugins/container/registry -run TestRegistryLivePublicPull` | → | `registry.Client` (`Resolve`, `FetchBlob`, `token`, `follow`) | `TestRegistryLivePublicPull` |
| `.github/workflows/evidence-nightly.yml` (`docker-peers` job) | → | `./le test container-seed fetch` before `./le test integration docker-peers` | `TestDockerPeersSeedsContainerImagesBeforeItsTests` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Building `test/interop-container/Dockerfile.registry` via `labtest.Start` | Builds the pinned CNCF Distribution `v3.1.4` (`fc2200e74c2adf7378c96147770e1c13f1fb286f`) static binary, runs as user `65532:65532`, and answers HTTP `200` on `GET /v2/` over plain HTTP at TCP port `5000` (with no floating `latest` tag) | None: floating or unpinned registry tags break reproducibility |
| AC-2 | `TestRegistryInteropDistribution` against real Distribution `v3.1.4` (anonymous and `htpasswd` bcrypt Basic auth instances) | Anonymous pull resolves a synthetic multi-layer OCI image and an OCI image carrying the compiled `hello` binary, verifying exact config/layer SHA-256 digests and sizes; `htpasswd`-protected instance refuses missing/wrong credentials with `FailureAuthRefused` (no retry loop) and succeeds with valid credentials; a tampered manifest/blob descriptor mismatch returns `FailureDigestMismatch` leaving the destination file empty | None: every auth, digest, and size check must hold against the real peer; transport-layer retries are unaffected |
| AC-3 | `TestRegistryInteropRedis` against real Distribution `v3.1.4` loaded from `cache/container-seed/redis` and `test/interop-container/redis.pin` | Pushes the running architecture's manifest, config, and layers plus a single-entry OCI index wrapping them (so the pushed index digest differs from `redis.pin` while the resolved platform manifest, config, and every layer digest/size match `cache/container-seed/redis`); `registry.Client` resolves and fetches all objects matching exact digests and byte sizes; when `cache/container-seed/redis` is absent, fails naming `./le test container-seed fetch` (never skips) | Other-architecture manifests not needed by the running host need not be pushed (avoids doubling transfer time while still proving real index selection) |
| AC-4 | `TestRegistryLivePublicPull` (`//go:build live`) reading `test/interop-container/hello.pin` when present or `test/interop-container/redis.pin` otherwise | Performs live anonymous bearer token exchange, follows cross-host CDN redirects (with `Authorization` scoping enforced by `registry.Client.follow`), resolves running platform from the pinned index, and verifies config and layer SHA-256 digests and sizes; when run offline (DNS/dial error) without `ZE_REQUIRE_DOCKER=1`, skips naming the dial error, and with `ZE_REQUIRE_DOCKER=1`, fails loudly | Network rate-limits (HTTP 429) or outages are external failures isolated to the `live` tag and never affect `docker-peers` |
| AC-5 | `.github/workflows/evidence-nightly.yml` job `docker-peers` | Restores `cache/container-seed` keyed on `hashFiles('test/interop-container/*.pin')`, runs `./le test container-seed fetch`, and saves on cache miss before `./le test integration docker-peers`; `TestDockerPeersSeedsContainerImagesBeforeItsTests` fails if the step is removed or placed after `docker-peers` | No other workflow changes required; `qemu-nightly.yml` already has the matching steps |
| AC-6 | Building and starting `test/interop-container/Dockerfile.hello` via `labtest.Start` | Compiles `test/interop-container/hello/main.go` (stdlib-only, `CGO_ENABLED=0`) into a `FROM scratch` image running as user `65532:65532`, listens on TCP port `8080`, answers HTTP `200` with exact body `"hello\n"` on `GET /`, and shuts down cleanly on `SIGTERM` | None: the fixture image must actually boot, serve its greeting, and exit cleanly |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDockerPeersSeedsContainerImagesBeforeItsTests` (`internal/le/workflowcheck/docker_peers_seed_test.go`) | AC-5: `evidence-nightly.yml` `docker-peers` runs `./le test container-seed fetch` before `./le test integration docker-peers` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N/A | No new numeric config or API inputs | - | - | - |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| N/A (interop-only spec) | - | Existing `test/container/container-redis.ci` already covers daemon-to-registry end-to-end flow | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `TestRegistryInteropDistribution` | `internal/plugins/container/registry/` + `test/interop-container/` | CNCF Distribution `v3.1.4` + `hello` container | AC-1, AC-2, AC-6: `hello` container boots and serves HTTP `200` `"hello\n"` on `:8080`; real `/v2/` manifest/blob pull (synthetic + `hello` image), `htpasswd` bcrypt Basic auth (accept + refuse), `Docker-Content-Digest` & size mismatch refusal; discrimination proven by reverting `copyVerified` digest/size check or `Basic` auth branch | |
| `TestRegistryInteropRedis` | `internal/plugins/container/registry/` + `test/interop-container/` | CNCF Distribution `v3.1.4` (seeded Redis) | AC-3: real Distribution serves pinned Redis platform manifest/config/layers wrapped in a single-entry OCI index; `registry.Client` selects platform and verifies every digest/size; fails loudly on missing seed | |
| `TestRegistryLivePublicPull` | `internal/plugins/container/registry/` (`live` tag) | Public registry (`ghcr.io` via `hello.pin` when published, else `docker.io` via `redis.pin`) | AC-4: live anonymous bearer token exchange, cross-host CDN redirect, platform selection, and SHA-256 verification | |

## Subsystems changed
- `internal/plugins/container/registry/` - `docker`- and `live`-tagged registry interop tests
- `test/interop-container/` - `Dockerfile.registry` fixture (CNCF Distribution `v3.1.4`), `hello/main.go` standalone HTTP greeting server, and `Dockerfile.hello`
- `.github/workflows/` - `evidence-nightly.yml` `docker-peers` seed restore/fetch/save steps
- `internal/le/workflowcheck/` - unit test pinning the `container-seed` step ordering in `evidence-nightly.yml`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Test-only interop spec |
| YANG validation constraints | No | Test-only interop spec |
| YANG custom validators | No | Test-only interop spec |
| CLI commands/flags | No | Test-only interop spec |
| CLI grammar (keyword before value) | No | Test-only interop spec |
| Editor autocomplete | No | Test-only interop spec |
| Functional test for new RPC/API | No | Test-only interop spec |
| Pipe completeness | No | Test-only interop spec |
| Env var registration | No | Reuses existing `ZE_REQUIRE_DOCKER` |
| Doctor check for runtime dependencies | No | Test-only interop spec; no runtime dependency added |
| Doctor code per problem class | No | Test-only interop spec |
| Prometheus counters/metrics | No | Test-only interop spec |
| BGP family surface (new SAFI / capability / attribute) | No | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Test-only interop validation; shipped feature level unchanged |
| 2 | Config syntax changed? | No | Test-only |
| 3 | CLI command added/changed? | No | Test-only |
| 4 | API/RPC added/changed? | No | Test-only |
| 5 | Plugin added/changed? | No | Test-only |
| 6 | Has a user guide page? | No | `docs/guide/containers.md` unaffected |
| 7 | Wire format changed? | No | Exercises existing OCI Distribution client unchanged |
| 8 | Plugin SDK/protocol changed? | No | Test-only |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Existing RFC 7235 / 7617 unit tests unchanged; interop proof exercises Basic auth end-to-end |
| 10 | Test infrastructure changed? | Yes | `test/README.md`, `docs/architecture/testing/interop.md`, `docs/architecture/testing/ci-workflows.md`, `docs/functional-tests.md`, `docs/architecture/container/image-store.md` |
| 11 | Affects daemon comparison? | No | Test-only |
| 12 | Internal architecture changed? | No | Test-only |
| 13 | Route metadata keys added/changed? | No | Not routing |
| 14 | Prometheus counters added/changed? | No | Test-only |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Test-only |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/container/image-store.md` (remove deferred F-9 mention once tests land and add `<!-- test: ... -->` anchors) |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No config/CLI/API examples change |

## Design presentation

### What changes
- Adds `test/interop-container/hello/main.go` and `test/interop-container/Dockerfile.hello`: a minimal static Go stdlib-only HTTP server (`CGO_ENABLED=0`, `FROM scratch`, user `65532:65532`) listening on port `8080` and answering HTTP `200` with `"hello\n"` on `GET /`.
- Adds `test/interop-container/Dockerfile.registry`, building CNCF Distribution `v3.1.4` from pinned commit `fc2200e74c2adf7378c96147770e1c13f1fb286f` as a static non-root Go binary listening on plain HTTP port `5000`.
- Adds `internal/plugins/container/registry/interop_docker_test.go` (`//go:build docker`), containing `TestRegistryInteropDistribution` (starting `hello` and checking `"hello\n"` on `:8080`, then pushing/pulling synthetic and `hello` OCI images, `htpasswd` bcrypt Basic auth, and digest/size mismatch refusal against Distribution `v3.1.4`) and `TestRegistryInteropRedis` (pushing `cache/container-seed/redis` and pulling via `registry.Client`).
- Adds `internal/plugins/container/registry/interop_live_test.go` (`//go:build live`), containing `TestRegistryLivePublicPull` pulling `test/interop-container/hello.pin` when published (else `test/interop-container/redis.pin`) directly from its public registry.
- Adds `cache/container-seed` restore/fetch/save steps to `.github/workflows/evidence-nightly.yml` job `docker-peers` and pins them with `internal/le/workflowcheck/docker_peers_seed_test.go`.
- Updates `test/README.md`, `docs/architecture/container/image-store.md`, `docs/architecture/testing/interop.md`, `docs/architecture/testing/ci-workflows.md`, and `docs/functional-tests.md`.

### Before and after
- Before: `internal/plugins/container/registry` is proven only against Ze's in-process `internal/test/ociregistry` server; `test/interop-container/` holds only `redis.pin`; there is no minimal runnable Go container fixture for verifying HTTP reachability; `.github/workflows/evidence-nightly.yml` `docker-peers` does not restore `cache/container-seed`.
- After: `./le test integration docker-peers` automatically compiles and runs `TestRegistryInteropDistribution` (verifying both the running `"hello\n"` container and Distribution `v3.1.4` push/pull/auth/mismatch checks) and `TestRegistryInteropRedis` (with `evidence-nightly.yml` caching and verifying `cache/container-seed`); `go test -tags "... live"` runs `TestRegistryLivePublicPull` against `hello.pin` (`ghcr.io`) when published or `redis.pin` (`docker.io`).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Replace CNCF Distribution with our own Go registry server | We already have `internal/test/ociregistry` for unit tests; interop requires a real independent third-party registry server (`distribution/distribution` `v3.1.4`). |
| Pull pre-built `registry:3.1.4` by digest instead of building `Dockerfile.registry` | The spec and existing `test/interop-flowexport/Dockerfile.collectors` / `test/interop/Dockerfile.stayrtr` pattern pin upstream source commits in a Dockerfile so the exact peer binary is reproducible and auditable. |
| Mount `cache/container-seed/redis` directly as Distribution's filesystem storage | Distribution stores blobs under its own `docker/registry/v2/` layout, not OCI layout (`blobs/sha256/<hex>`); pushing through `/v2/` also exercises the real server's upload/digest/manifest indexing path rather than bypassing it. |
| Put `TestRegistryLivePublicPull` under `//go:build docker` | Violates `docs/architecture/testing/interop.md` separation: `docker-peers` must not flake on external registry rate limits or internet outages. |

### Documents departed from
none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| 1 | Distribution `v3.1.4` plain HTTP vs TLS in `TestRegistryInteropDistribution` and `TestRegistryInteropRedis` (A-2, verified during implementation) | (a) recommended: plain HTTP on loopback `:5000` (keeps container startup minimal and matches `labtest.Start` TCP readiness); (b) self-signed TLS cert with `Config.TrustAnchor` | Decided 2026-12-21: **(a)** — Thomas: `"1 http is fine"` |
| 2 | Scope of `TestRegistryLivePublicPull` and minimal fixture image | (a) build our own tiny Go `"hello\n"` HTTP server (`test/interop-container/hello/main.go` + `Dockerfile.hello`), test it running on `:8080` and through Distribution `v3.1.4` in `docker-peers`, and keep `TestRegistryLivePublicPull` (`//go:build live`) manual/ad-hoc reading `hello.pin` (`ghcr.io`) when published or `redis.pin` (`docker.io`) otherwise; (b) add an advisory `live-registry` job to `evidence-nightly.yml` right now | Decided 2026-12-21: **(a)** — Thomas asked to build a small Go program in a Dockerfile that listens on a port and answers `"hello"` and verify it is accessible; `TestRegistryLivePublicPull` stays manual/ad-hoc until `hello.pin` is published to `ghcr.io` |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- Add `cache/container-seed` restore/fetch/save steps to `.github/workflows/evidence-nightly.yml` job `docker-peers` and add `TestDockerPeersSeedsContainerImagesBeforeItsTests` in `internal/le/workflowcheck/docker_peers_seed_test.go`. Verify test fails before the workflow edit and passes after.
2. **Phase: Hello fixture, Distribution Dockerfile & synthetic interop** -- Add `test/interop-container/hello/main.go`, `test/interop-container/Dockerfile.hello` (static `CGO_ENABLED=0`, `FROM scratch`, user `65532:65532`, port `8080` serving `"hello\n"`), `test/interop-container/Dockerfile.registry` (CNCF Distribution `v3.1.4` commit `fc2200e74c2adf7378c96147770e1c13f1fb286f`, non-root `65532:65532`, port `5000`), and `TestRegistryInteropDistribution` in `internal/plugins/container/registry/interop_docker_test.go` (`//go:build docker`), verifying `hello` responds HTTP `200` `"hello\n"`, anonymous pull (synthetic + `hello` image), `htpasswd` bcrypt Basic auth (missing/wrong refused, valid accepted), and digest/size mismatch refusal. Confirm discrimination by reverting one check and seeing red, then restoring green.
3. **Phase: Redis seeded interop** -- Add `TestRegistryInteropRedis` to `internal/plugins/container/registry/interop_docker_test.go`, pushing `cache/container-seed/redis` (running arch manifest/config/layers wrapped in a single-entry OCI index) to Distribution `v3.1.4` and pulling through `registry.Client`, failing loudly when the seed is missing. Run `./le test integration docker-peers` (or scoped `go test -tags "... docker" ./internal/plugins/container/registry`) on `claude` to confirm A-2, A-3, A-4, and AC-1..AC-3/AC-6.
4. **Phase: Live public pull & docs** -- Add `TestRegistryLivePublicPull` in `internal/plugins/container/registry/interop_live_test.go` (`//go:build live`) preferring `hello.pin` and falling back to `redis.pin` (skipping on DNS/dial error when `ZE_REQUIRE_DOCKER` is unset, failing when set), run if network permits, and update `test/README.md`, `docs/architecture/container/image-store.md`, `docs/architecture/testing/interop.md`, `docs/architecture/testing/ci-workflows.md`, and `docs/functional-tests.md`.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 has an implementation at file:line |
| Docker hygiene | `labtest.Start` owns container and image lifecycle; no raw `exec.Command("docker")` or destructive daemon commands |
| Discrimination | At least one forced red recorded for `TestRegistryInteropDistribution` |
| Seed safety | `TestRegistryInteropRedis` fails loudly naming `./le test container-seed fetch` when the seed is missing; never skips |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `test/interop-container/hello/main.go` + `Dockerfile.hello` | Starts via `labtest.Start` as `65532:65532` and serves HTTP `200` `"hello\n"` on port `8080` |
| `test/interop-container/Dockerfile.registry` | Builds pinned CNCF Distribution `v3.1.4` (`fc2200e74c2adf7378c96147770e1c13f1fb286f`) via `labtest.Start` |
| `internal/plugins/container/registry/interop_docker_test.go` | `TestRegistryInteropDistribution` and `TestRegistryInteropRedis` pass with `ZE_REQUIRE_DOCKER=1` |
| `internal/plugins/container/registry/interop_live_test.go` | `TestRegistryLivePublicPull` compiles with `-tags "... live"` and passes against the pinned public registry when online |
| `.github/workflows/evidence-nightly.yml` + `internal/le/workflowcheck/docker_peers_seed_test.go` | `TestDockerPeersSeedsContainerImagesBeforeItsTests` passes |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Docker hygiene | Remove only containers/images created by the test run; never prune the shared daemon |
| Credential redaction | `TestRegistryInteropDistribution` confirms `FailureAuthRefused` errors never leak the Basic password or `Authorization` header |
| Digest enforcement | `TestRegistryInteropDistribution` and `TestRegistryInteropRedis` verify SHA-256 and exact byte sizes on every manifest, config, and layer; failed blob leaves destination file empty |
| Fixture isolation | `test/interop-container/hello/main.go` runs as non-root `65532:65532`, imports only Go stdlib, and is never linked by shipped `ze` |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Add standalone Go `"hello\n"` HTTP server (`test/interop-container/hello/main.go` + `Dockerfile.hello`) | Only synthetic blob payloads | Gives a real runnable non-root container we can verify serving HTTP `200` `"hello\n"` on `:8080`, push/pull through Distribution `v3.1.4`, and later publish to `ghcr.io` as `hello.pin` |
| Build CNCF Distribution `v3.1.4` from pinned commit in `test/interop-container/Dockerfile.registry` | Pre-built `registry:3.1.4` tag/digest or custom registry server | Matches `Dockerfile.collectors` / `Dockerfile.stayrtr` reproducibility pattern and tests against a real third-party peer |
| Push seeded Redis blobs via `/v2/` API into Distribution (single-entry index for running arch) | Mount OCI layout directly | Distribution uses its own storage layout; pushing over `/v2/` tests the real peer protocol end-to-end |
| Add `cache/container-seed` restore/fetch/save to `evidence-nightly.yml` `docker-peers` | Skip when seed absent | `ai/rules/testing.md` and `docs/functional-tests.md` forbid silent skips; CI stays green without flakes |

## Known Limitations
- `TestRegistryLivePublicPull` requires live internet access and stays manual/ad-hoc (`//go:build live`) until `hello.pin` is published on `ghcr.io` to avoid Docker Hub HTTP `429` rate limits in nightly CI.

## Implementation Summary

### What Was Implemented
- `cfba926d93` (Phase 1 — Wiring): added `cache/container-seed` restore, `./le test container-seed fetch`, and save steps to `.github/workflows/evidence-nightly.yml` job `docker-peers`, pinned by `internal/le/workflowcheck/docker_peers_seed_test.go` (`TestDockerPeersSeedsContainerImagesBeforeItsTests`).
- `543a043c34` (Phases 2–4):
  - Added `test/interop-container/hello/main.go` (standalone stdlib-only Go HTTP server, zero Ze imports, named `waitForShutdown`, `run() int`, listening on `PORT` or `:8080`, serving HTTP `200` `"hello\n"` on `GET /`).
  - Added `test/interop-container/Dockerfile.hello` (`golang:1.27-alpine3.24` builder to `FROM scratch`, user `65532:65532`, port `8080`).
  - Added `test/interop-container/Dockerfile.registry` (CNCF Distribution `v3.1.4`, commit `fc2200e74c2adf7378c96147770e1c13f1fb286f`, non-root `65532:65532`, baked `config-anon.yml` and `config-basic.yml` with bcrypt `htpasswd`, port `5000`).
  - Added `internal/plugins/container/registry/interop_docker_test.go` (`//go:build docker`): `TestRegistryInteropDistribution` (`hello-container`, `anonymous-and-mismatch`, `basic-auth`) and `TestRegistryInteropRedis` (missing-seed refusal + running-arch Redis push/pull from `cache/container-seed/redis`).
  - Added `internal/plugins/container/registry/interop_live_test.go` (`//go:build live`): `TestRegistryLivePublicPull` preferring `hello.pin` and falling back to `redis.pin`.
  - Updated `test/README.md`, `docs/architecture/container/image-store.md`, `docs/architecture/testing/interop.md`, `docs/architecture/testing/ci-workflows.md`, and `docs/functional-tests.md`.

### Bugs Found/Fixed
- In the first live run of `TestRegistryInteropDistribution/anonymous-and-mismatch/digest-and-size-mismatch`, requesting `sha256:0000...` directly from Distribution `v3.1.4` returned `404 BLOB_UNKNOWN` because Distribution does not store that digest. Replaced with a 1-byte-flipping reverse proxy (`httputil.NewSingleHostReverseProxy`) in front of Distribution so `copyVerified` receives HTTP `200` with corrupted bytes of identical size. Verified RED when disabling `copyVerified`'s SHA-256 check (`error = <nil>, want a registry Error of class digest-mismatch`, `9.569s`) and GREEN after restoring (`10.122s`).
- Fixed `gocritic` `exitAfterDefer` lint finding in `test/interop-container/hello/main.go` by extracting `run() int` so `main()` calls `os.Exit(run())`. Re-verified `TestRegistryInteropDistribution/hello-container` PASS (`40.549s`).

### Documentation Updates
- `test/README.md`: added `interop-container/hello` entry beside `interop/freertr-entrypoint`.
- `docs/architecture/container/image-store.md`: replaced deferred `spec-container-9-registry-interop.md` sentence with landed interop test description and added `<!-- test: ... -->` anchors for `interop_docker_test.go` and `interop_live_test.go`.
- `docs/architecture/testing/interop.md`: updated CNCF Distribution `v3.1.4` Facts row to record live container runs on 2026-12-21 and added source/test anchors for `hello/main.go`, `Dockerfile.registry`, `TestRegistryInteropDistribution`, and `TestRegistryInteropRedis`.
- `docs/architecture/testing/ci-workflows.md`: added `TestDockerPeersSeedsContainerImagesBeforeItsTests` source anchor.
- `docs/functional-tests.md`: updated `Docker peers` row to name `TestRegistryInteropDistribution`, `TestRegistryInteropRedis`, and `TestRegistryLivePublicPull`.
- `./le doc check all`: 0 errors on all 5 touched docs.

### Deviations from Plan
- `digest-and-size-mismatch` uses a local reverse proxy that flips one byte in transit so Distribution serves HTTP `200` with wrong SHA-256 rather than `404 BLOB_UNKNOWN`.
- Baked both `config-anon.yml` and `config-basic.yml` (plus bcrypt `htpasswd`) into `Dockerfile.registry` because `labtest.Spec` has no `Mounts` or `Env` fields (per design judge note 1).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `digest-and-size-mismatch` initially requested `sha256:0000...` directly from Distribution | Distribution legitimately returns `404 BLOB_UNKNOWN` for unstored digests instead of serving mismatched bytes | First live Docker run (`task-2780`) | Placed a 1-byte-flipping `httputil.NewSingleHostReverseProxy` in front of Distribution and verified discrimination RED -> GREEN |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `test/interop-container/hello/main.go` + `Dockerfile.hello` | Done | `test/interop-container/hello/main.go` (`main`, `run`, `waitForShutdown`), `test/interop-container/Dockerfile.hello` | Static `CGO_ENABLED=0`, `FROM scratch`, `65532:65532`, port `8080`, `"hello\n"` |
| `test/interop-container/Dockerfile.registry` | Done | `test/interop-container/Dockerfile.registry` | Pinned CNCF Distribution `v3.1.4` (`fc2200e74c2adf7378c96147770e1c13f1fb286f`) |
| `TestRegistryInteropDistribution` | Done | `internal/plugins/container/registry/interop_docker_test.go`, `TestRegistryInteropDistribution` | `hello-container`, `anonymous-and-mismatch`, `basic-auth` all PASS |
| `TestRegistryInteropRedis` | Done | `internal/plugins/container/registry/interop_docker_test.go`, `TestRegistryInteropRedis` | Missing-seed refusal + live Redis pull from `cache/container-seed/redis` PASS (`15.45s`) |
| `TestRegistryLivePublicPull` | Done | `internal/plugins/container/registry/interop_live_test.go`, `TestRegistryLivePublicPull` | Live `docker.io` pull PASS (`2.374s`, 7 layers) |
| `evidence-nightly.yml` seed caching + pin test | Done | `.github/workflows/evidence-nightly.yml` (`docker-peers`), `internal/le/workflowcheck/docker_peers_seed_test.go`, `TestDockerPeersSeedsContainerImagesBeforeItsTests` | TDD RED -> GREEN (`15.8s`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestRegistryInteropDistribution/anonymous-and-mismatch` | Distribution `v3.1.4` static binary runs as `65532:65532` and serves HTTP `200` on `GET /v2/` at `:5000` |
| AC-2 | Done | `TestRegistryInteropDistribution` (`anonymous-and-mismatch` `17.087s`, `basic-auth` `10.00s`) | Synthetic + `hello` images, bcrypt `htpasswd` accept/refuse/redact, 1-byte-flipped proxy digest mismatch + size mismatch leaving 0-byte file; discrimination RED (`9.569s`) -> GREEN (`10.122s`) |
| AC-3 | Done | `TestRegistryInteropRedis` (`15.45s`) | Missing seed fails naming `./le test container-seed fetch`; single-entry index wrapping running-arch Redis manifest/config/layers verified byte-for-byte |
| AC-4 | Done | `TestRegistryLivePublicPull` (`2.374s`) | Verified `docker.io/library/redis@sha256:1f88291b...` -> `sha256:e2728231...` (7 layers) over HTTPS |
| AC-5 | Done | `TestDockerPeersSeedsContainerImagesBeforeItsTests` (`15.8s`) | Observed RED before edit, GREEN after |
| AC-6 | Done | `TestRegistryInteropDistribution/hello-container` (`40.549s`) | `FROM scratch` container runs as `65532:65532` and answers HTTP `200` `"hello\n"` on `GET /` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestDockerPeersSeedsContainerImagesBeforeItsTests` | Done | `internal/le/workflowcheck/docker_peers_seed_test.go`, `TestDockerPeersSeedsContainerImagesBeforeItsTests` | RED -> GREEN (`15.8s`) |
| `TestRegistryInteropDistribution` | Done | `internal/plugins/container/registry/interop_docker_test.go`, `TestRegistryInteropDistribution` | Live Docker PASS + discrimination RED -> GREEN |
| `TestRegistryInteropRedis` | Done | `internal/plugins/container/registry/interop_docker_test.go`, `TestRegistryInteropRedis` | Live Docker PASS (`15.45s`) |
| `TestRegistryLivePublicPull` | Done | `internal/plugins/container/registry/interop_live_test.go`, `TestRegistryLivePublicPull` | Live `docker.io` PASS (`2.374s`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `.github/workflows/evidence-nightly.yml` | Done | Committed in `cfba926d93` |
| `internal/le/workflowcheck/docker_peers_seed_test.go` | Done | Committed in `cfba926d93` |
| `test/interop-container/hello/main.go` | Done | Committed in `543a043c34` |
| `test/interop-container/Dockerfile.hello` | Done | Committed in `543a043c34` |
| `test/interop-container/Dockerfile.registry` | Done | Committed in `543a043c34` |
| `internal/plugins/container/registry/interop_docker_test.go` | Done | Committed in `543a043c34` |
| `internal/plugins/container/registry/interop_live_test.go` | Done | Committed in `543a043c34` |
| `test/README.md`, `docs/architecture/container/image-store.md`, `docs/architecture/testing/interop.md`, `docs/architecture/testing/ci-workflows.md`, `docs/functional-tests.md` | Done | Committed in `543a043c34` |

### Audit Summary
- **Total items:** 6 ACs, 4 test functions, 12 files
- **Done:** 100%
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (test setup adjustment for `digest-and-size-mismatch` recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Minimal runnable Go `hello` container serves `"hello\n"` on `:8080` | interop test | `TestRegistryInteropDistribution/hello-container` PASS (`40.549s`) against `Dockerfile.hello` (`FROM scratch`, `65532:65532`) |
| `registry.Client` interoperates with real CNCF Distribution `v3.1.4` | interop test + discrimination | `TestRegistryInteropDistribution` (`anonymous-and-mismatch` `17.087s`, `basic-auth` `10.00s`); discrimination RED (`error = <nil>, want a registry Error of class digest-mismatch`, `9.569s`) -> GREEN (`10.122s`) |
| `registry.Client` pulls pinned Redis image from real Distribution `v3.1.4` | interop test | `TestRegistryInteropRedis` PASS (`15.45s`) using `cache/container-seed/redis` |
| `registry.Client` pulls from live public registry | live interop test | `TestRegistryLivePublicPull` PASS (`2.374s`, `docker.io/library/redis@sha256:1f88291b...` -> `sha256:e2728231...`, 7 layers) |
| Nightly CI `docker-peers` stays self-contained with Redis seed | unit test | `TestDockerPeersSeedsContainerImagesBeforeItsTests` observed RED before edit, GREEN (`15.8s`) after |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Publishing `test/interop-container/hello` to `ghcr.io/ze-software/ze-hello` and adding `hello.pin` | Deferred to owner publication decision (no push performed); `TestRegistryLivePublicPull` already supports `hello.pin` automatically when present and passes against `redis.pin` today | None required (no code defect; optional follow-up if Thomas chooses to publish the fixture image) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/container-9-registry-interop-bcddb813-ca39-4193-9717-7e21b01d499e.md` |
| `./le spec review check` | clean (12 files, verdict=clean) |
| Rounds | 2 |
| Reviewer lenses used | logic+wiring, security+edge-cases, docs+style |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| rev-1 | ISSUE | `TestDockerPeersSeedsContainerImagesBeforeItsTests` omitted `fetch > save`, `id: container-seed-cache`, and the cache-miss guard | `internal/le/workflowcheck/docker_peers_seed_test.go`, `TestDockerPeersSeedsContainerImagesBeforeItsTests` | Added `id: container-seed-cache`, `if: steps.container-seed-cache.outputs.cache-hit != 'true'`, and `restore > fetch \|\| fetch > save \|\| save > tests` |
| rev-2 | NOTE | `Related:` comments used three `../` levels instead of four | `internal/plugins/container/registry/interop_docker_test.go`, `interop_live_test.go` | Fixed to `../../../../test/interop-container/...` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/interop-container/hello/main.go` | Yes | Committed in `543a043c34` (76 lines) |
| `test/interop-container/Dockerfile.hello` | Yes | Committed in `543a043c34` (13 lines) |
| `test/interop-container/Dockerfile.registry` | Yes | Committed in `543a043c34` (65 lines) |
| `internal/plugins/container/registry/interop_docker_test.go` | Yes | Committed in `543a043c34` (752 lines) |
| `internal/plugins/container/registry/interop_live_test.go` | Yes | Committed in `543a043c34` (97 lines) |
| `internal/le/workflowcheck/docker_peers_seed_test.go` | Yes | Committed in `cfba926d93` (58 lines) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Distribution `v3.1.4` non-root serves HTTP `200` on `/v2/` `:5000` | `TestRegistryInteropDistribution/anonymous-and-mismatch` PASS (`17.087s`) |
| AC-2 | Anonymous, Basic auth accept/refuse/redact, mismatch empty file | `anonymous-and-mismatch` PASS (`17.087s`), `basic-auth` PASS (`10.00s`), discrimination RED (`9.569s`) -> GREEN (`10.122s`) |
| AC-3 | Redis seed pull + missing-seed failure | `TestRegistryInteropRedis` PASS (`15.45s`) |
| AC-4 | Live public pull + offline handling | `TestRegistryLivePublicPull` PASS (`2.374s`, 7 layers) |
| AC-5 | `evidence-nightly.yml` `docker-peers` seed order | `TestDockerPeersSeedsContainerImagesBeforeItsTests` RED -> GREEN (`15.8s`) |
| AC-6 | `hello` container serves `"hello\n"` on `:8080` as `65532:65532` | `TestRegistryInteropDistribution/hello-container` PASS (`40.549s`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le test integration docker-peers` | N/A (`//go:build docker` package tests) | Discovers `internal/plugins/container/registry` via `buildtag.Packages(root, "docker")` |
| `go test -tags "... live" ./internal/plugins/container/registry -run TestRegistryLivePublicPull` | N/A (`//go:build live` package test) | Verified live PASS (`2.374s`) |
| `.github/workflows/evidence-nightly.yml` (`docker-peers`) | N/A (`workflowcheck` unit test) | `TestDockerPeersSeedsContainerImagesBeforeItsTests` PASS (`15.8s`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Docker `29.9.2` + `cache/container-seed/redis` verified locally; `evidence-nightly.yml` seed step pinned by `TestDockerPeersSeedsContainerImagesBeforeItsTests` |
| A-2 | confirmed | Plain HTTP `:5000` push/pull verified in `TestRegistryInteropDistribution` and `TestRegistryInteropRedis` |
| A-3 | confirmed | Non-root `65532:65532` verified in `TestRegistryInteropDistribution` and `TestRegistryInteropRedis` |
| A-4 | confirmed | `hello` `FROM scratch` `65532:65532` served HTTP `200` `"hello\n"` in `hello-container` (`40.549s`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/container/image-store.md` removes deferred F-9 mention and anchors both new test files | `./le doc check all` clean; `./le spec citation check` 0 broken `container-9` citations | Yes |
| `docs/architecture/testing/interop.md` Distribution `v3.1.4` Facts row live-verified + source/test anchors | `./le doc check all` clean | Yes |
| `test/README.md`, `docs/architecture/testing/ci-workflows.md`, `docs/functional-tests.md` | `./le doc check all` clean | Yes |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-6 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Interop tests pass on a Docker-capable / networked host with discrimination verified
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Interop tests with discrimination proof

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
