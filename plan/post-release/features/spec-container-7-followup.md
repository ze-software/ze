# Spec: container-7-followup

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | containers |
| Release reason | A post-release follow-up spec for the container work, which the owner placed after the first release (O-3 of `spec-container-0-umbrella`). No shipped behavior is broken without it, and its two original dependencies (`spec-container-2-image-store` and `spec-container-3-network`) are already closed. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-20 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The container work (`spec-container-0-umbrella`) passed its closing test on 2026-11-17 (`test/container/container-redis.ci`), and both `spec-container-2-image-store` and `spec-container-3-network` are closed. This spec designs and tracks the four remaining follow-up items kept after the 2026-12-20 owner triage (F-1, F-4, F-5, F-6) and records the disposition of the five items dropped, closed, or split out:

| # | Item | Disposition (2026-12-20) | What is true today | Goal in this spec |
|---|------|--------------------------|--------------------|-------------------|
| F-1 | CI seed cache for `qemu-nightly.yml` | **Keep & design here** | `.github/workflows/qemu-nightly.yml` already runs `./le test container-seed fetch` before `test qemu all`, with no `actions/cache` step for `cache/container-seed` | Cache `cache/container-seed` in `.github/workflows/qemu-nightly.yml` keyed on `hashFiles('test/interop-container/*.pin')` to avoid Docker Hub rate limits (R-2) |
| F-2 | A plugin command declares its time bound | **Dropped (already complete)** | `CommandDecl.Timeout` (`pkg/plugin/rpc/types.go`), `CommandTimeoutCeilingSeconds = 3600`, `command-timeouts` Stage 1 check (`internal/component/plugin/server/stage1_checks.go`), `fetchCommandTimeoutSeconds` on `cmdCreateImage`/`cmdUpdateImage` (`internal/plugins/container/image_cmd.go`), and `TestFetchCommandDeclaresItsBound` are already implemented | None — closed without edits |
| F-3 | A sibling reads the applied firewall ruleset | **Closed (satisfied)** | `show firewall applied-destinations` (`internal/component/firewall/yang/ze-firewall-cmd.yang`, `internal/component/firewall/applied_destinations.go`) gives `doctor-container-port-blocked` Ze-owned applied tables and sourced/dynamic group intervals via `EngineClient.DispatchCommand`. Non-Ze raw nftables tables are intentionally out of scope (`docs/architecture/container/network.md`) | None — closed without edits |
| F-4 | A layer entry written through a link into an opaque folder | **Keep & design here** | Confirmed real in both directions in `internal/plugins/container/imagestore/apply_linux.go`: `layerState.applied` is keyed by logical archive path (`path.key()`), so `link/newfile` followed by `realdir/.wh..wh..opq` and `realdir/newfile` followed by `link/.wh..wh..opq` both miss `layer.holds` and delete same-layer entries. Nested `link/sub/file` followed by `realdir/.wh..wh..opq` has the same miss | Key `layerState.applied` on resolved parent directory identity `(dev, ino)` plus child basename (recording each traversed ancestor component along resolved handles), separate implied-folder entry counting, and add regression unit tests in `apply_whiteout_test.go` |
| F-5 | Every doctor fix line of the container work parses against the schema | **Keep & design here** | `FixLargestImage` (`"set container store largest-image SIZE"`) in `internal/plugins/container/doctor_store.go` already matches `container store largest-image` in `internal/plugins/container/yang/ze-container-conf.yang`. Nothing verifies all container, store, and network doctor fix lines and `CodeMeta.Examples` against the config and command YANG schemas | Add a schema-parsing guard test over every container, image-store, and network doctor fix line and `CodeMeta.Examples` entry against the config and command YANG schemas, classifying non-config prose fixes explicitly and repairing any stale syntax caught |
| F-6 | The seed holds more than one pinned image | **Keep & design here** | `internal/le/test/containerseed/seed.go` reads only `test/interop-container/redis.pin`; `internal/test/ociregistry/layout.go` returns a single hardcoded path `cache/container-seed/redis`; `internal/test/fixture/register_container_registry.go` accepts only `<port> [redis\|v2]` and serves only `library/redis` from the seed | Discover all `test/interop-container/*.pin` files, map each pin name to `cache/container-seed/<name>`, and let `container/registry` load and serve multiple pinned seed layouts while keeping `redis` and `v2` fully backward-compatible |
| F-7 | Tooling defects found during the work | **Split out** | `writeSpecStatus` (`internal/le/hookruntime/writeedit.go`) does not call `gatedCheckout`; `dockerStoreHostPath`/`dockerRootDir` (`internal/appliance/kernelbuilder/space.go`) fall through to `/var/lib/docker` after a single 15 s timeout | Owned by `plan/post-release/engineering/spec-le-worktree-claim-and-docker-probe.md` (`Status: skeleton`) |
| F-8 | Deferred Phase 6 capped storage | **Split out** | Writable layers and volumes remain uncapped (`caps-enforced: false`); `projquota`, `container-quota`, `doctor-container-kernel-quota-{unavailable,unknown}`, `doctor-container-storage-full`, `instance storage`, AC-15/16/22, and `./le test qemu container-store` are unbuilt | Owned by `plan/post-release/features/spec-container-8-capped-storage.md` (`Status: skeleton`, gated on `spec-appliance-perm-format, spec-appliance-perm-grows-at-install`) |
| F-9 | Docker and live registry interop tests | **Split out** | `TestRegistryInteropDistribution`, `TestRegistryInteropRedis`, `TestRegistryLivePublicPull`, and `test/interop-container/Dockerfile.registry` require a Docker daemon or live internet unavailable in this checkout | Owned by `plan/post-release/features/spec-container-9-registry-interop.md` (`Status: skeleton`) |

The goal: deliver F-1 (CI seed cache), F-4 (resolved-inode opaque-directory tracking), F-5 (schema-parsing guard over container/store/network doctor fix lines and examples), and F-6 (multi-pin seed discovery and registry fixture serving) with regression tests and updated documentation, keeping existing Redis seed and fixture invocations unchanged.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide boundaries, `ze`/`le` separation, registration rules, and error-message contract
  → Constraint: `internal/le` and `internal/test/fixture` are never linked into shipped `ze`; every user-facing fix line names a valid command
- [ ] `internal/plugins/container/README.md` - Container plugin ownership boundary and package layout
  → Constraint: container, store, and network packages own their own doctor codes, checks, and tests under `ze_container`
- [ ] `docs/architecture/container/runtime.md` - Container runtime design, doctor codes, and `ze_container` boundary
  → Constraint: runtime doctor codes and `CodeMeta.Examples` live in `internal/plugins/container/doctor.go`
- [ ] `docs/architecture/container/image-store.md` - Layer application rules, opaque marker semantics, store doctor codes, and seed fixture contract
  → Decision: an opaque marker removes every child that this layer did not apply, regardless of archive order; `moveAway` renames into `removed/` rather than unlinking before `close`
- [ ] `docs/architecture/container/network.md` - Published port doctor check, applied-destinations read, and network doctor codes
  → Decision: F-3 is satisfied by `show firewall applied-destinations` for Ze-owned tables and sourced/dynamic groups; non-Ze raw nftables tables are intentionally out of scope
- [ ] `docs/architecture/le-tooling.md` - `le` command structure, package paths, and CI workflow contracts
  → Constraint: `le test container-seed` stays under `internal/le/test/containerseed` and preserves its existing `fetch` invocation
- [ ] `docs/architecture/testing/runner-architecture.md` - Functional runner and compiled fixture contract
  → Constraint: `le test fixture container/registry` remains driven by `REPO_ROOT` (`envRepoRoot`) and `PATH`
- [ ] `docs/architecture/testing/ci-format.md` - `.ci` invocation format for background fixtures
  → Constraint: existing `test/container/*.ci` lines calling `container/registry $PORT2`, `container/registry $PORT2 redis`, and `container/registry $PORT3 v2` continue working unchanged
- [ ] `docs/functional-tests.md` - Seed documentation, cache directory layout, and CI usage
  → Constraint: `cache/container-seed/` remains the single developer-cache location shared with the QEMU guest mount
- [ ] `docs/contributing/spec-workflow.md` - Design approval and spec split conventions
  → Constraint: F-7, F-8, and F-9 live in their own `skeleton` specs; no `Split from` row is used while this spec remains active

**Key insights:**
- F-1: `.github/workflows/qemu-nightly.yml` already executes `./le test container-seed fetch` before `test qemu all`; only `actions/cache/restore` and `actions/cache/save` around `cache/container-seed` are missing (mirroring the `kernel-cache` and `docker-host-cache` pattern already in the same file).
- F-2: completely implemented (`CommandTimeoutCeilingSeconds = 3600`, `fetchCommandTimeoutSeconds`, `TestFetchCommandDeclaresItsBound`).
- F-3: satisfied by `show firewall applied-destinations` (`internal/component/firewall/applied_destinations.go`, `internal/plugins/container/network/policy.go`).
- F-4: `moveAway` uses `Renameat` into `a.removed` and never unlinks until `close()`, so directory `(dev, ino)` pairs cannot be reused within one image application.
- F-5: `FixLargestImage` already matches `ze-container-conf.yang`; however, `internal/plugins/container/network/doctor.go` mixes pure config/command strings with compound prose (`fixReapplyBridge`, `rename container network ... or remove device ...`), omits the leading `ze ` on `request container restart name ...`, and `indeterminateFix` emits `show firewall group <g>` (verify against `ze-firewall-cmd.yang` revision `2026-12-09`).
- F-6: `containerseed` already writes `io.containerd.image.name` into `index.json`, so `container/registry` can derive the served repository for non-`redis` pins directly from the layout rather than hardcoding `library/redis`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `.github/workflows/qemu-nightly.yml` - runs `./le test container-seed fetch` in `needs-linux` immediately before `test qemu all`, with no `actions/cache` step for `cache/container-seed` (unlike `kernel-cache` and `docker-host-cache` in the same job)
- [ ] `internal/plugins/container/image_cmd.go` - sets `Timeout: fetchCommandTimeoutSeconds` (`rpc.CommandTimeoutCeilingSeconds`, 3600) on `cmdCreateImage` and `cmdUpdateImage`
- [ ] `internal/plugins/container/image_cmd_test.go` - `TestFetchCommandDeclaresItsBound` checks that `cmdCreateImage` and `cmdUpdateImage` marshal `"timeout": 3600`
- [ ] `internal/plugins/container/imagestore/apply_linux.go` - `layerState.applied` is `map[string]struct{}` keyed by logical `entryPath.key()`. `applyEntry` calls `layer.add(path)` before resolving symlinks in `inParent`. `emptyOpaque` calls `layer.holds(folder, name)`, which checks `folder.key() + "/" + name` against `layer.applied`. `moveAway` renames replaced/whited-out entries into `a.removed` via `unix.Renameat`
- [ ] `internal/plugins/container/imagestore/apply_rules.go` - defines `entryPath`, `parseEntryPath`, `opaqueMarker`, and `whiteoutPrefix`
- [ ] `internal/plugins/container/imagestore/fetch.go` - defines `fetchAnswerWaitDefault` and the fetch queue/worker state
- [ ] `internal/plugins/container/imagestore/apply_whiteout_test.go` - `TestApplyOpaqueDirectoryKeepsSameLayerEntries` covers non-symlinked opaque folders only
- [ ] `internal/plugins/container/doctor_store.go` - `FixLargestImage` is `"set container store largest-image SIZE"`; registers 8 `storeDiagnosticCodes` and their `Examples`
- [ ] `internal/plugins/container/doctor.go` - defines `runtimeDoctorChecks`, `spanningDoctorChecks`, and `containerDiagnosticCodes` with `Examples`
- [ ] `internal/plugins/container/network/doctor.go` - defines 8 sibling doctor checks, `diagnosticCodes`, and fix strings including `fixReapplyBridge`, prose rename fixes, `"request container restart name "`, `"set container network ... prefix PREFIX"`, `"ze show firewall ruleset"`, and `"set container instance ... name-server ADDRESS"`
- [ ] `internal/plugins/container/network/policy.go` - `acceptingTerm` emits multi-line `set firewall table ...` + `commit now`; `indeterminateFix` emits `"update policy address-group <g>"`, `"show firewall group <g>"`, and `"show policy address-group"`
- [ ] `internal/plugins/container/yang/ze-container-conf.yang` - declares `container store` and `leaf largest-image`
- [ ] `internal/component/firewall/yang/ze-firewall-cmd.yang` - revision `2026-12-09` moved `show firewall group` name narrowing onto `| limit name`
- [ ] `internal/le/test/containerseed/seed.go` - `seedCheckout` hardcodes `test/interop-container/redis.pin` and calls `seed` with `ociregistry.SeedLayoutDir(root)`
- [ ] `internal/le/test/containerseed/seed_test.go` - tests `seed`, `parsePin`, `SeedCommand`, and `run` (rejects any arg other than `fetch` or help words)
- [ ] `internal/test/ociregistry/layout.go` - defines `SeedCommand` and `SeedLayoutDir(root)` returning `cache/container-seed/redis`
- [ ] `internal/test/fixture/register_container_registry.go` - `containerRegistryWords` accepts `<port>`, `<port> redis`, or `<port> v2`; `containerRegistryRedisImage` loads `ociregistry.SeedLayoutDir(root)` as `library/redis`
- [ ] `test/interop-container/redis.pin` - single line pinning `docker.io/library/redis@sha256:1f88291b4c57bdf249f02eb085a8669889b2d2954e91d4de5118a5da6b78dd53`
- [ ] `internal/le/hookruntime/writeedit.go` - `writeSpecStatus` omits `gatedCheckout` (evidence for F-7 split)
- [ ] `internal/appliance/kernelbuilder/space.go` - `dockerStoreHostPath`/`dockerRootDir` fall through to `dockerStateDir` on timeout (evidence for F-7 split)
- [ ] `internal/appliance/kernelbuilder/qemu.go` - defines `hostProbeTimeout = 15 * time.Second` (evidence for F-7 split)

**Behavior to preserve:**
- `./le test container-seed fetch` with no extra arguments still fetches `test/interop-container/redis.pin` into `cache/container-seed/redis` (and any other `*.pin` files present in `test/interop-container/`).
- `le test fixture container/registry <port>`, `<port> redis`, and `<port> v2` continue working with zero changes to existing `.ci` files.
- `TestApplyWhiteoutRemovesLowerEntry` and `TestApplyOpaqueDirectoryKeepsSameLayerEntries` continue passing.
- `apply_linux.go` still resolves all paths strictly inside `a.root` using `pathrs-lite` and descriptor-relative syscalls, and never unlinks removed entries before `close()`.
- `TestFetchCommandDeclaresItsBound` and `show firewall applied-destinations` remain untouched.
- `actions/cache` never skips `./le test container-seed fetch` verification on a cache hit: running `container-seed fetch` after restore verifies existing digests locally with zero network requests and refills any missing/corrupt blob.

**Behavior to change:**
- `.github/workflows/qemu-nightly.yml` restores and saves `cache/container-seed` around `./le test container-seed fetch` using `actions/cache/restore` and `actions/cache/save` keyed on `hashFiles('test/interop-container/*.pin')`.
- `internal/plugins/container/imagestore/apply_linux.go` tracks same-layer applied children for opaque-directory protection by resolved parent directory `(dev, ino)` plus child basename (separating path-based implied-folder accounting from resolved-directory opaque protection).
- Container/store/network packages gain a schema-parsing guard test over every doctor fix line and `CodeMeta.Examples` entry against the config and command YANG schemas, fixing any invalid command/config syntax it reveals (such as verifying `show firewall group <g>` in `indeterminateFix`).
- `internal/le/test/containerseed`, `internal/test/ociregistry`, and `internal/test/fixture` generalize pin discovery, per-pin layout paths (`cache/container-seed/<name>`), and multi-pin seed serving (deriving each non-`redis` repository from the layout's `io.containerd.image.name` annotation).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `actions/cache/restore` and `actions/cache/save` | `.github/workflows/qemu-nightly.yml` (`kernel-cache`, `docker-host-cache`) | Restores and conditionally saves build caches keyed on `hashFiles(...)` | extends: adds a `container-seed-cache` pair for `cache/container-seed` keyed on `hashFiles('test/interop-container/*.pin')` |
| `layerState.applied` and `moveAway` | `internal/plugins/container/imagestore/apply_linux.go` | Tracks same-layer entries by logical path for `emptyOpaque`; renames removed entries into `a.removed` without unlinking | extends: keys `layerState.applied` by resolved parent `(dev, ino)` + child basename and relies on `moveAway` keeping inodes alive until `close()` |
| `pathrs.MkdirAllHandle` / `pathrs.OpenatInRoot` | `internal/plugins/container/imagestore/apply_linux.go` (`parentFolder`, `existingFolder`) | Resolves symlinks strictly inside `a.root` and returns directory file descriptors | extends: `unix.Fstat` on the returned descriptor yields the canonical parent `(dev, ino)` |
| Container/store/network doctor tables | `internal/plugins/container/doctor.go`, `doctor_store.go`, `network/doctor.go`, `network/policy.go` | Declare `CodeMeta`, `Examples`, `runtimeDoctorChecks`, `storeDoctorChecks`, `spanningDoctorChecks`, and sibling `doctorChecks()` | does not apply (read-only subject of the new F-5 guard test; only invalid fix/example strings caught by the guard change) |
| Config and command YANG schemas | `internal/plugins/container/yang/`, `internal/component/firewall/yang/`, `internal/component/config/` | Compiled YANG model describing valid `set`/`delete` config paths and `show`/`request`/`create`/`update`/`delete`/`clear` command paths | extends (consumed by F-5 guard test to parse and validate every fix line and example) |
| `containerseed` pin reader and resumable seeder | `internal/le/test/containerseed/seed.go` (`seedCheckout`, `parsePin`, `seed`) | Copies one pinned OCI index for `linux/amd64` and `linux/arm64` into a layout folder with `io.containerd.image.name` in `index.json` | extends: discovers all `test/interop-container/*.pin` files and optionally filters by pin name(s) passed after `fetch` |
| `ociregistry.SeedLayoutDir` and `PutLayout` | `internal/test/ociregistry/layout.go` (`SeedLayoutDir`, `PutLayout`) | Returns `cache/container-seed/redis` and serves an OCI layout directory streaming blobs from disk | extends: adds `SeedLayoutDirFor(root, name)` returning `cache/container-seed/<name>` while keeping `SeedLayoutDir(root)` delegating to `"redis"` |
| `container/registry` fixture | `internal/test/fixture/register_container_registry.go` (`containerRegistryWords`, `containerRegistryRedisImage`) | Serves `hello`, `probe` (optional `v2`), and optional seeded `redis` from `ociregistry.SeedLayoutDir(root)` | extends: accepts optional `seed:<name>` arguments (multiple allowed) alongside backward-compatible `redis` and `v2`, loading each requested layout |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/test/containerseed` | "For Codex CLI, use the in-process adapter and verified reads" | agrees | F-6 changes only `internal/le/test/containerseed` and touches no Codex CLI hook adapter or read verification path |
| `docs/architecture/container/image-store.md` | Layer application | `internal/plugins/container/imagestore` | "Each child the folder holds that this layer did not apply moves to `removed/`. A child the layer applied before the marker is held, and one after it is created after the removal, so the archive's order does not matter" | agrees | F-4 fixes the symlink aliasing bug so a child written through a link and an opaque marker on the target (or vice versa) refer to the same resolved parent directory `(dev, ino)` |
| `docs/architecture/container/network.md` | The firewall policy and the port-blocked check | `internal/plugins/container/network` | "It does not read arbitrary non-Ze nftables rules written with another tool" | agrees | F-3 is closed as satisfied by `show firewall applied-destinations` for Ze-owned tables and sourced/dynamic groups; raw non-Ze nftables rules stay out of scope |
| `standards/rfc/short/rfc7235.md` | Compliance Checklist | `internal/plugins/container/` (expands to `registry/rfc7235_challenge_test.go`) | "[RFC7235-2.1-1] [MUST] Authentication parameters are name=value pairs, where the name token is matched case-insensitively, and each parameter name MUST only occur once per challenge." | agrees | No HTTP authentication code in `internal/plugins/container/registry/` changes in this spec; F-5 only adds a doctor fix-line schema test |
| `standards/rfc/short/rfc9110.md` | Compliance Checklist | `obsoletes rfc7235` | "[RFC9110-2.2-1] [MUST NOT] A sender MUST NOT generate protocol elements that do not match the grammar defined by the corresponding ABNF rules." | agrees | Out-of-scope reference summary obsoleting RFC 7235; no HTTP message generation or parsing code changes in this spec |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Every engine operation names the" | agrees | No plugin RPC, event delivery, boot policy, or ExaBGP grant changes in this spec |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Engine-to-plugin event delivery never drops" | agrees | No plugin RPC, event delivery, boot policy, or ExaBGP grant changes in this spec |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "At boot, a plugin that" | agrees | No plugin RPC, event delivery, boot policy, or ExaBGP grant changes in this spec |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Narrow exception to the 2026-11-23" | agrees | No plugin RPC, event delivery, boot policy, or ExaBGP grant changes in this spec |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Replace `firewall domain-group` with an" | agrees | No policy address-group or history storage changes (F-3 is closed as satisfied by existing `show firewall applied-destinations`) |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Move the bounded change log" | agrees | No policy address-group or history storage changes (F-3 is closed as satisfied by existing `show firewall applied-destinations`) |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A commit fails when it" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A configuration that holds such" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The VPP firewall verifier, not" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Every data-plane selector names the" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "BGP egress next-hop rewriting belongs" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Egress export chains configure next-hop" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged`" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Within an export chain, explicit" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "{ rule <name> { set" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Auto-appended trailing `next-hop:auto` applies only" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Every automatic filter-chain member Ze" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Ze always starts. The configuration" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The rule of 2026-11-23 above," | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The two rows of 2026-11-26" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Each plugin registers its own" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "When a plugin whose `mandatory`" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Keep existing plugin failure handling." | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The two reactor commands that" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "An incomplete BGP peer definition," | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "An accepted configuration commit retries" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A firewall term's `source-address` and" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Table-0 MPLS ingress pushes flow" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Ze provides the built-in `admin`" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A BGP prefix-list entry may" | agrees | Container follow-up items F-1, F-4, F-5, F-6 touch no VPP/BGP/authz/boot-ordering/firewall-selector behavior |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The pipe wins: a command" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "of the command before it." | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "When BGP graceful restart is" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "output, a record holding scalar" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "bgp peer` and `show bgp" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Interface admin state (`up`/`down`), MTU," | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "shell commands `ze interface up`," | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Each operational subject owns one" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "are standard pipe commands across" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "fits the terminal horizontally. Ze" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Identity-keyed maps no longer exist" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`peer` vs `address` field names" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Uniform route payload shape and" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "keys declares one default selector:" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "When the one word typed" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A word left over after" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Every command declares, for each" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "and `show bgp rib`, whose" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Before the first release Ze" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A command may not register" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A configured object whose name" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The one word typed after" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "is pre-processing: it narrows the" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The BGP peers are their" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`show bgp peer` answers the" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "answers the BGP summary as" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "the state cell of each" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "names the configured peer in" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Every operational JSON key and" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "On `show bgp peer`, the" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Thomas said (voice-transcribed) “we also" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "selects peers in remote AS" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "On `show bgp peer`, `name`" | agrees | F-5 validates existing doctor fix lines against the declared grammar; no command, pipe, selector, or JSON key changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Start interfaces first, then configured" | agrees | No startup or configuration apply ordering changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Start eligible routing protocols in" | agrees | No startup or configuration apply ordering changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Start configured SSH without waiting" | agrees | No startup or configuration apply ordering changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Stagger eligible routing protocol starts" | agrees | No startup or configuration apply ordering changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The three ordering decisions of" | agrees | No startup or configuration apply ordering changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Order BGP in the routing" | agrees | No startup or configuration apply ordering changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "modifies an existing config line" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Everything on the bus is" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A `send > to` list" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A `receive > from` list" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A send and a receive" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "What is written on the" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The bus does not arbitrate" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "One display shows every registered" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Keep allowing plaintext gNMI on" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Route distribution that is not" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "An origin NLRI that carries" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The dissemination role graph is" | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "An API config session (REST," | agrees | No bus filter, gNMI, API session, or dissemination graph changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The RIB owes no order" | agrees | No RIB output ordering changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Record the exact count, latest" | agrees | No BGP refusal accounting changes |
| `docs/architecture/resolve.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Ze itself never reads or" | agrees | No DNS or `resolv.conf` changes in this spec |
| `docs/architecture/web-interface.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "No default: refuse to start" | agrees | No web UI or looking-glass auth/TLS changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Login form + session cookie" | agrees | No web UI or looking-glass auth/TLS changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Gate the JSON API under" | agrees | No web UI or looking-glass auth/TLS changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Enforce each authenticated user's RBAC" | agrees | No web UI or looking-glass auth/TLS changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A browser that presents no" | agrees | No web UI or looking-glass auth/TLS changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The shared-secret authentication mode, and" | agrees | No web UI or looking-glass auth/TLS changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The looking glass is a" | agrees | No web UI or looking-glass auth/TLS changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The RFC 8522 API follows" | agrees | No web UI or looking-glass auth/TLS changes |
| `docs/features/dns-resolver.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Ze itself never reads or" | agrees | No DNS resolver or `resolv.conf` changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Static policy groups hold values" | agrees | No firewall policy-group or dynamic-set changes (F-3 is closed as satisfied) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "All firewall tables referencing a" | agrees | No firewall policy-group or dynamic-set changes (F-3 is closed as satisfied) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Refresh the shared expiry of" | agrees | No firewall policy-group or dynamic-set changes (F-3 is closed as satisfied) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The 2026-12-13 cross-table row above" | agrees | No firewall policy-group or dynamic-set changes (F-3 is closed as satisfied) |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Preserve learned `dynamic` group entries" | agrees | No firewall policy-group or dynamic-set changes (F-3 is closed as satisfied) |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`ze init` claims every discovered" | agrees | No `ze init` or interface mutation command changes |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`ze init --confirm` takes only" | agrees | No `ze init` or interface mutation command changes |
| `docs/features/interfaces.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Interface admin state (`up`/`down`), MTU," | agrees | No `ze init` or interface mutation command changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The looking glass may serve" | agrees | No TLS listener or certificate selection changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The web and looking glass" | agrees | No TLS listener or certificate selection changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A certificate that cannot be" | agrees | No TLS listener or certificate selection changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "In `open` mode the RFC" | agrees | No TLS listener or certificate selection changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A reload that changes the" | agrees | No fleet listener or device config changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Thomas chose “Allow first provisioning" | agrees | No fleet listener or device config changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "For a declared device that" | agrees | No fleet alarm timing changes |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "When Ze does not believe" | agrees | No VPP resource check changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "With no daemon running, a" | agrees | No external plugin query-mode validation changes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Each Docker interop suite and" | agrees | No Docker interop suite changes (F-9 split to `spec-container-9-registry-interop`) |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "End the historical 4.2 api-flow" | agrees | No Docker interop suite changes (F-9 split to `spec-container-9-registry-interop`) |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Repair the scoped VPN helper" | agrees | No Docker interop suite changes (F-9 split to `spec-container-9-registry-interop`) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "peer with `rib from disable`" | agrees | No ExaBGP bridge or migration changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Use the 5.0 format for" | agrees | No ExaBGP bridge or migration changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "An ExaBGP script is an" | agrees | No ExaBGP bridge or migration changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The routes of a migrated" | agrees | No ExaBGP bridge or migration changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "ExaBGP wrapper endpoints request `base64`" | agrees | No ExaBGP bridge or migration changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "RIB code the reactor code" | agrees | No RIB family or forked-plugin changes |
| `docs/architecture/meta/role.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Follow the RFC, BIRD and" | agrees | No BGP OTC attribute changes |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Configuration restore uses the active" | agrees | No config backup/restore or restart-marker changes |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "During a live configuration restore," | agrees | No config backup/restore or restart-marker changes |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Keep the BGP graceful-restart marker" | agrees | No config backup/restore or restart-marker changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Graceful Restart and Long-Lived Graceful" | agrees | No BGP GR/LLGR or community changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Preserve LLGR_STALE on every further" | agrees | No BGP GR/LLGR or community changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Toward an IBGP neighbour without" | agrees | No BGP GR/LLGR or community changes |
| `docs/architecture/route-selection.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The BGP RIB resolves next" | agrees | No BGP next-hop resolution or `connected` loading changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Ze excludes BGP route-flap dampening" | agrees | No BGP interface watch or route-flap dampening changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Interface and neighbor change re-advertisement" | agrees | No BGP interface watch or route-flap dampening changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The unit of an interface" | agrees | No BGP interface watch or route-flap dampening changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A peer's link scope is" | agrees | No BGP interface watch or route-flap dampening changes |
| `docs/architecture/update-building.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH" | agrees | No BGP FlowSpec or direct-row rebuild changes |
| `docs/architecture/update-building.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A condition-flip rebuild of a" | agrees | No BGP FlowSpec or direct-row rebuild changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`ze_exabgp` is a dependent gate" | agrees | No `ze_exabgp`/`ze_bgp` feature-gate changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The short form at the" | agrees | No config printer, editor hint, or TCP-MD5 changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A list the printer groups" | agrees | No config printer, editor hint, or TCP-MD5 changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A validation hint whose line" | agrees | No config printer, editor hint, or TCP-MD5 changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A deactivated list entry never" | agrees | No config printer, editor hint, or TCP-MD5 changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`ze config edit -f` refuses" | agrees | No config printer, editor hint, or TCP-MD5 changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`connection md5` of a BGP" | agrees | No config printer, editor hint, or TCP-MD5 changes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The IPsec engine (the `ike`" | agrees | No IPsec/`ike` execution-mode changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "key that declares a value" | agrees | No `| limit` completion changes |
| `docs/contributing/running-commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Every Go command le starts," | agrees | No Go temp-dir or cache-age-floor changes (F-1 caches `cache/container-seed` in CI only) |
| `docs/contributing/running-commands.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The age floor below which" | agrees | No Go temp-dir or cache-age-floor changes (F-1 caches `cache/container-seed` in CI only) |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A Ze release is named" | agrees | No release naming or build-number changes |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "R in YY.WW.DR is the" | agrees | No release naming or build-number changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "D-1, a VPP API loss" | agrees | No PPPoE/VPP lifecycle changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "When Ze adopts the VPP," | agrees | No PPPoE/VPP lifecycle changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "the single VPP loss timer:" | agrees | No PPPoE/VPP lifecycle changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "D-1 (a VPP API loss" | agrees | No PPPoE/VPP lifecycle changes |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The automatic update is for" | agrees | No appliance update changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "we should use/store the hash" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A fresh download generates the" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The interactive CLI and config" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The settings a client gives" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "BGP BFD leaves (`strict`, `hold-down`," | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "BFD client grammar across BGP," | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A session editor (SSH, attached" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The adoption offer is by" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Adopting requires the `config set`" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Only the sessions of the" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The config editor's session verbs" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The allow and deny source" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "WireGuard, whose socket the kernel" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`policy { address-group <name> }`" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Refuse the commit: a deny," | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "One keyword, `none`, may stand" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A deny, drop or reject" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The row above that begins" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Every named definition a config" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "An address group names each" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A list may name a" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Keep `address-group` with `cidr`, `port-group`" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A nonempty group with no" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The longest matching prefix wins" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Equal-length matches on both service" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "A management access change that" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Protect the entire `policy` root" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Investigate chained set lookups and" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "An address group has at" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "An address group `url` accepts" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Use the group-level `invert yes`" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "`invert yes` applies to `cidr`," | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The 2026-12-12 row above is" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "{ address-pair-group <name> { pair" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "Add `external` as a 6th" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/container/` or `internal/test/fixture/` | "The two 2026-12-18 rows above" | agrees | No YANG schema, policy-group, or session-editor changes (F-5 only reads existing compiled schemas in a test) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **F-1:** GitHub Actions `qemu-nightly` workflow restores `cache/container-seed`, runs `./le test container-seed fetch`, saves `cache/container-seed` on cache miss, then runs `test qemu all`.
- **F-4:** Layer tar archive entries entering `layerApplier.applyArchive` in `internal/plugins/container/imagestore/apply_linux.go`.
- **F-5:** `go test` running the new schema-parsing guard test across `containerDiagnosticCodes`, `storeDiagnosticCodes`, `runtimeDoctorChecks`, `storeDoctorChecks`, `spanningDoctorChecks`, and `network.diagnosticCodes` / `network.doctorChecks()`.
- **F-6:** `./le test container-seed fetch [name...]` reading `test/interop-container/*.pin` and `le test fixture container/registry <port> [redis|v2|seed:<name>...]` reading `cache/container-seed/<name>`.

### Transformation Path
1. **F-1:** `actions/cache/restore` populates `cache/container-seed` keyed on `ze-container-seed-${{ hashFiles('test/interop-container/*.pin') }}` → `./le test container-seed fetch` verifies each pinned index, manifest, config, and layer digest locally (0 network calls on warm cache; fetches missing/corrupt blobs only) → `actions/cache/save` stores `cache/container-seed` when `cache-hit != 'true'`.
2. **F-4:** For each entry in `applyEntry`, implied-folder counting remains path-based for the entry-count bound (`impliedFolders`), while opaque-directory protection tracks resolved `(parentDev, parentIno, childBasename)` keys:
   - Before/during entry application, `inParent` opens/creates parent directories via `pathrs.MkdirAllHandle(a.root, ...)`.
   - When resolving ancestors from `a.root` down to the parent, each traversed directory's `(dev, ino)` and the child component name leading out of it are recorded in `layerState.applied` (so nested writes like `link/sub/file` protect `sub` inside `realdir` when `realdir/.wh..wh..opq` arrives).
   - For the leaf entry itself, `unix.Fstat(parentFD, &stat)` provides `(stat.Dev, stat.Ino)`, and `(stat.Dev, stat.Ino, base)` is recorded in `layerState.applied`.
   - When `applyOpaque` runs `emptyOpaque(handle, folder, layer)`, it runs `unix.Fstat(handle, &stat)` (failing closed via `failEntry` if `Fstat` errors) and retains each child name for which `(stat.Dev, stat.Ino, name)` is present in `layerState.applied`.
   - Entries moved away by `moveAway` stay renamed into `a.removed` until `a.close()` runs, so no `(dev, ino)` pair is recycled within the same layer.
3. **F-5:** Guard test collects every `Fix` string (invoking `Fix(sampleName)` with valid placeholder values where parameterized) and every `CodeMeta.Examples` line across runtime, store, and network packages, classifies each line as one of:
   - config statement (`set ...` / `delete ...`) validated against the merged YANG config schema,
   - operational command (`ze ...`, bare `show`/`request`/`create`/`update`/`delete`/`clear`, or pipe form) validated against the merged command YANG schema and command registry,
   - explicit allowlist entry for compound prose fixes (such as `fixReapplyBridge`, `rename container network ... or remove device ...`, and `commit now` trailing line in `acceptingTerm`) with a one-line reason per entry.
   Any unparseable config path, unknown command word, retired positional syntax (such as checking `show firewall group <g>`), or unrecognized prose line fails the test naming the code/check and offending line.
4. **F-6:**
   - `containerseed` discovers `test/interop-container/*.pin` in sorted order (deriving pin name = filename without `.pin`, validated against `[a-z0-9][a-z0-9-]*`). If args after `fetch` name specific pins, validate every requested name exists and fetch only those; if no extra args are given, fetch all discovered pins.
   - `ociregistry.SeedLayoutDirFor(root, name)` validates `name` and returns `cache/container-seed/<name>`; `ociregistry.SeedLayoutDir(root)` returns `cache/container-seed/redis` by calling it.
   - `container/registry` accepts `<port> [redis|v2|seed:<name>...]`: `redis` maps to seed name `redis` (required); `v2` sets `probeV2`; each `seed:<name>` adds `<name>` to the required seeds (deduplicated, sorted). For each seed present (and every required seed), `container/registry` reads `index.json`, extracts the repository from the `io.containerd.image.name` annotation (stripping `<registry>/` and `:<tag>`), calls `server.PutLayout(repo, "latest", layout)`, and verifies `runtime.GOARCH` is present. Missing a required seed or unreadable/bad-arch layout fails startup naming `ociregistry.SeedCommand`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| GitHub Actions ↔ Developer cache (`cache/container-seed`) | `actions/cache/restore` and `actions/cache/save` keyed on `hashFiles('test/interop-container/*.pin')` | No |
| Tar archive ↔ Staged rootfs (`imagestore/apply_linux.go`) | `pathrs-lite` in-root fd resolution + `unix.Fstat` `(dev, ino)` | No |
| Doctor code/check declarations ↔ Config & command YANG schemas | Unit test parsing every fix line and example | No |
| `le test container-seed` ↔ `cache/container-seed/<name>` ↔ `container/registry` fixture | Shared `ociregistry.SeedLayoutDirFor` and `index.json` `io.containerd.image.name` annotation | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `test/`, and `.github/` for `SeedLayoutDir`, `redis.pin`, `container-seed`, `container/registry`, and `cache/container-seed` (2026-12-20). Positive controls found: `internal/le/test/containerseed/seed.go` (`seedCheckout`, `seed`), `internal/test/ociregistry/layout.go` (`SeedLayoutDir`), `internal/test/fixture/register_container_registry.go` (`containerRegistryRedisImage`, `containerRegistryWords`), `internal/plugins/container/imagestore/redis_test.go` (`TestFetchPublishedRedisImage`), `.github/workflows/qemu-nightly.yml` (`Seed the pinned Redis image for the container suite`), and the 16 `test/container/*.ci` call sites of `le test fixture container/registry`. No Ze runtime wire protocol, plugin RPC, or BGP wire format changes in this spec; the changed contracts are the developer-cache layout, `container-seed fetch` optional selector words, and `container/registry` fixture CLI words.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `cache/container-seed/<name>/` OCI layout | writer | `internal/le/test/containerseed/seed.go` (`seedCheckout`, `seed`) | Writes `cache/container-seed/redis` today via `ociregistry.SeedLayoutDir` | Preserves `cache/container-seed/redis`; adds sibling `<name>` dirs for any additional `test/interop-container/<name>.pin` |
| `cache/container-seed/<name>/` OCI layout | reader | `internal/test/fixture/register_container_registry.go` (`containerRegistryRedisImage`) & `internal/plugins/container/imagestore/redis_test.go` (`TestFetchPublishedRedisImage`) | Calls `ociregistry.SeedLayoutDir(root)` | Preserves `SeedLayoutDir(root)` for `redis`; fixture loads each requested/present seed via `SeedLayoutDirFor(root, name)` |
| `cache/container-seed` CI cache archive | writer / reader | `.github/workflows/qemu-nightly.yml` (`container-seed-cache` restore/save steps) | Currently absent; `Seed the pinned Redis image for the container suite` runs `./le test container-seed fetch` uncached | Adds `actions/cache/restore` and `actions/cache/save` keyed on `hashFiles('test/interop-container/*.pin')`; `fetch` still runs after restore to verify digests |
| `test/interop-container/*.pin` | writer | Repository maintainers (checked-in pin files under `test/interop-container/`) | `test/interop-container/redis.pin` holds `<registry>/<repo>@sha256:<hex>\n` | Format unchanged; new pins follow the exact same single-line format |
| `test/interop-container/*.pin` | reader | `internal/le/test/containerseed/seed.go` (`seedCheckout`, `parsePin`) | Single hardcoded `redis.pin`; format `<registry>/<repo>@sha256:<hex>\n` | Format unchanged; discovery generalized to sorted `*.pin` glob |
| `index.json` `io.containerd.image.name` annotation | writer | `internal/le/test/containerseed/seed.go` (`seed`) | Writes `<registry>/<repository>:latest` into `index.json` | Unchanged; reused as the single source of truth for served repository names |
| `index.json` `io.containerd.image.name` annotation | reader | `internal/test/fixture/register_container_registry.go` (generalized seed loader) | Currently hardcodes `library/redis` | Derived from `io.containerd.image.name` (stripping registry host and tag) for every seed layout |
| `le test fixture container/registry <port> [redis\|v2\|seed:<name>...]` | writer | `test/container/*.ci` background fixture lines (16 existing callers including `container-redis.ci` and `container-image-update-rollback.ci`) | Invokes `le test fixture container/registry $PORT2`, `$PORT2 redis`, or `$PORT3 v2` | Unchanged for all 16 existing callers; future `.ci` tests may pass `seed:<name>` |
| `le test fixture container/registry <port> [redis\|v2\|seed:<name>...]` | reader | `internal/test/fixture/register_container_registry.go` (`containerRegistryWords`) | Currently accepts `<port>`, `<port> redis`, or `<port> v2` | Fully backward-compatible: bare `redis` and `v2` keep exact behavior; adds repeatable `seed:<name>` |

### Integration Points
- `.github/workflows/qemu-nightly.yml` - `container-seed-cache` restore/save steps wrapping the existing `./le test container-seed fetch` step.
- `internal/plugins/container/imagestore/apply_linux.go` - `layerState`, `applyEntry`, `applyOpaque`, `emptyOpaque`, `inParent`.
- `internal/plugins/container/doctor_store.go`, `doctor.go`, `network/doctor.go`, `network/policy.go` - subject of F-5 schema guard test (and fix for any invalid line caught, e.g., `indeterminateFix` if it disagrees with `ze-firewall-cmd.yang`).
- `internal/le/test/containerseed/seed.go` - `seedCheckout`, `run`, `usageText`.
- `internal/test/ociregistry/layout.go` - `SeedLayoutDirFor`, `SeedLayoutDir`.
- `internal/test/fixture/register_container_registry.go` - `containerRegistryWords`, `containerRegistrySeeds`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | F-4 stays inside `layerApplier` with `pathrs-lite` + descriptor-relative syscalls; F-6 reuses `ociregistry.SeedLayoutDirFor`, `PutLayout`, and `io.containerd.image.name`; F-1 reuses `container-seed fetch` |
| No unintended coupling (components stay isolated) | Yes | No `internal/le` or `internal/test/fixture` imported by shipped `ze`; `imagestore` remains independent of `container` and `network` |
| No duplicated functionality (extends existing, does not recreate) | Yes | F-6 reads `io.containerd.image.name` already written by `containerseed`; F-1 uses the same `actions/cache/restore` + `save` pattern as `kernel-cache` and `docker-host-cache` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | F-4 stores compact `(dev, ino, basename)` keys; F-6 streams layer blobs from disk via `PutLayout` |
| Registration over hardcoding, outbound | Yes | F-6 discovers pins dynamically from `test/interop-container/*.pin` instead of hardcoding `redis.pin` |
| Registration over hardcoding, inbound | Yes | F-5 iterates over existing `containerDiagnosticCodes`, `storeDiagnosticCodes`, `runtimeDoctorChecks`, `storeDoctorChecks`, `spanningDoctorChecks`, and `network.diagnosticCodes` / `network.doctorChecks()` rather than maintaining a second list of fix lines |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `.github/workflows/qemu-nightly.yml` already runs `./le test container-seed fetch` before `test qemu all` and lacks only cache restore/save | Read `.github/workflows/qemu-nightly.yml` (`Seed the pinned Redis image for the container suite`) on 2026-12-20 | F-1 would need to add the fetch step too | Direct read of `.github/workflows/qemu-nightly.yml` plus `internal/le/workflowcheck` passing (`12.906s`) after wrapping `./le test container-seed fetch` with `actions/cache/restore` and `actions/cache/save` | confirmed |
| A-2 | The opaque-directory symlink bug (F-4) is real in both directions | Read `internal/plugins/container/imagestore/apply_linux.go` (`layerState.add`, `layerState.holds`, `emptyOpaque`) on 2026-12-20 | F-4 would be dropped | New regression tests in `internal/plugins/container/imagestore/apply_whiteout_test.go` (`TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink`, `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved`, `TestApplyOpaqueDirectoryReplacedDirNewInode`), green after fix (`internal/plugins/container/...` 6/6 ok) | confirmed |
| A-3 | `moveAway` never unlinks an inode during layer application, so `(dev, ino)` cannot be reused within one layer | Read `moveAway` in `internal/plugins/container/imagestore/apply_linux.go` (`unix.Renameat` into `a.removed`, removed in `close()`) | Inode reuse could cause a replaced directory's old child record to match a new directory | Code inspection of `moveAway` plus `TestApplyOpaqueDirectoryReplacedDirNewInode` passing in `internal/plugins/container/imagestore` | confirmed |
| A-4 | `FixLargestImage` already matches `ze-container-conf.yang` | Read `doctor_store.go` (`FixLargestImage`) and `ze-container-conf.yang` (`container store`, `leaf largest-image`) on 2026-12-20 | F-5 would need to fix `FixLargestImage` too | `TestContainerDoctorFixLinesParseAgainstSchema` in `internal/plugins/container/doctor_fix_schema_test.go` passed without modifying `FixLargestImage` | confirmed |
| A-5 | Every `cache/container-seed/<name>` layout produced by `containerseed` carries `io.containerd.image.name` in `index.json` | Read `internal/le/test/containerseed/seed.go` (`seed`) on 2026-12-20 | Fixture could not derive repository name from layout | `TestSeedCheckoutDiscoversMultiplePins` (`internal/le/test/containerseed/`, `1.634s`), `TestSeedLayoutDirForValidatesName` (`internal/test/ociregistry/`, `1.147s`), and `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` (`internal/test/fixture/`, `1.412s`) all passed | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Cache invalidation in F-1 when a `*.pin` file changes or a symlinked `cache/` path confuses `actions/cache` | Workflow restores a stale layout or fails to save `cache/container-seed` | Key cache on `hashFiles('test/interop-container/*.pin')`, verify `./le test container-seed fetch` still executes after restore to validate digests and fetch only missing/new pins, and confirm whether `cache` is a real directory (not a broken symlink) on GitHub runners (check `lepath.Root()` / runner setup) |
| R-2 | CI fetches the seed from the public registry on every run and is rate-limited | Workflow run fails at the seed step with HTTP 429 | Cache `cache/container-seed` via `actions/cache` keyed on `hashFiles('test/interop-container/*.pin')`, so unchanged pins make zero registry requests |
| R-3 | Inode reuse or hardlink aliasing in F-4 `layerState.applied` | A lower-layer hardlink to the same inode as a same-layer file is falsely protected, or a symlinked intermediate directory (`link/sub/file` + `realdir/.wh..wh..opq`) loses `sub` | Key on **parent** directory `(dev, ino)` + child basename (never the child's own inode) and record every traversed ancestor `(ancestorDev, ancestorIno, component)` along the resolved path from `a.root`. Because `moveAway` renames into `a.removed` without unlinking until `close()`, no parent directory inode is reused during application |
| R-4 | Non-config / prose / placeholder fix lines in F-5 cause false positives or weaken the guard | Guard test rejects `fixReapplyBridge`, `rename container network ...`, `commit now`, or parameter placeholders like `NAME`/`SIZE`/`HOST` | Maintain a small explicit allowlist only for verified non-command prose lines (with a reason comment each), normalize known uppercase placeholders to schema-valid sample tokens during parsing, and **fix** any genuinely stale command syntax (e.g., verify `show firewall group <g>` in `indeterminateFix` and bare `request container restart name ...`) instead of allowlisting it |
| R-5 | Backward compatibility of `redis` pin and fixture arguments in F-6 | Any of the 16 `test/container/*.ci` tests or `internal/plugins/container/imagestore/redis_test.go` breaks | Keep `ociregistry.SeedLayoutDir(root)` delegating to `redis`, keep `container-seed fetch` with no extra args fetching all discovered `*.pin` files (including `redis.pin`), and keep `container/registry <port> redis` and `<port> v2` unchanged |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | F-1: nightly CI seed cache misses or fails to save (fetch still runs). F-4: opaque-marker layer extraction drops a same-layer file or preserves a stale lower-layer file. F-5: test-only guard failure (no runtime impact). F-6: `container-redis.ci` or `TestFetchPublishedRedisImage` fails to locate the seeded layout |
| How is it reverted? | Single commit revert per phase (F-1, F-4, F-5, F-6 are independent) |
| Who else touches this path? | `internal/plugins/container/imagestore/apply_linux.go` (layer extraction), `.github/workflows/qemu-nightly.yml` (nightly Linux VM CI), and all 16 `test/container/*.ci` files using `container/registry` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `layerApplier.applyArchive` (opaque marker after/before symlinked child) | → | `layerState.applied` keyed by `(parentDev, parentIno, base)` in `apply_linux.go` | `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink` |
| `go test` on container/store/network packages | → | Doctor fix & `CodeMeta.Examples` schema parser against config and command YANG | `TestContainerDoctorFixLinesParseAgainstSchema` |
| `le test container-seed fetch` | → | `seedCheckout` discovering `test/interop-container/*.pin` and writing `cache/container-seed/<name>` | `TestSeedCheckoutDiscoversMultiplePins` |
| `le test fixture container/registry <port> seed:<name>` | → | `containerRegistryWords` + `containerRegistrySeeds` calling `ociregistry.SeedLayoutDirFor` and `PutLayout` | `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` |
| `.github/workflows/qemu-nightly.yml` | → | `actions/cache/restore` + `./le test container-seed fetch` + `actions/cache/save` | `TestWorkflowCheck` (existing `internal/le/workflowcheck` validation of `qemu-nightly.yml`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `.github/workflows/qemu-nightly.yml` runs on a warm cache with unchanged `test/interop-container/*.pin` files | `actions/cache/restore` restores `cache/container-seed` keyed on `hashFiles('test/interop-container/*.pin')`, `./le test container-seed fetch` still executes to verify digests locally, and `actions/cache/save` runs only when `cache-hit != 'true'` | A fresh run or changed `*.pin` hash intentionally fetches only missing/changed objects from the registry and saves the updated cache |
| AC-2 | A layer writes `link/newfile` (where `link` is a symlink to `realdir`) and then `realdir/.wh..wh..opq`, OR writes `realdir/newfile` and then `link/.wh..wh..opq`, OR writes `link/sub/newfile` and then `realdir/.wh..wh..opq` | All lower-layer entries in `realdir` are moved to `removed/`, and all entries written by the current layer (`newfile`, or `sub/newfile`) remain present in `realdir` | None: opaque markers must preserve every same-layer entry in the target directory regardless of symlink aliasing or archive ordering |
| AC-3 | A layer writes a file in `dirA`, creates a hardlink to it in `dirB`, and applies an opaque marker in `dirB` for a *lower-layer* hardlink sharing the same inode | The same-layer entry created inside `dirB` stays, while any unrelated lower-layer entry in `dirB` sharing that inode under another name is still removed | None: keying on parent `(dev, ino)` + child basename prevents inode-level false preservation |
| AC-4 | Running the F-5 guard test over every `runtimeDoctorChecks`, `storeDoctorChecks`, `spanningDoctorChecks`, `network.doctorChecks()`, `containerDiagnosticCodes`, `storeDiagnosticCodes`, and `network.diagnosticCodes` fix line and `CodeMeta.Examples` entry | Every config statement parses against the merged config YANG schema, every command parses against the merged command YANG schema and registry, and every non-command prose fix is explicitly allowlisted with its reason; any stale command syntax found (such as `show firewall group <g>` if rejected by `ze-firewall-cmd.yang`) is repaired in the same change | Only documented prose lines (e.g., `fixReapplyBridge`, `rename container network ... or remove device ...`, and the editor terminator `commit now`) remain outside direct YANG parsing |
| AC-5 | `test/interop-container/` contains two or more `*.pin` files (e.g., `redis.pin` and a second pin) and `./le test container-seed fetch` runs with no extra arguments | Discovers all `*.pin` files in sorted order, fetches each into `cache/container-seed/<name>`, validates each pin name against `[a-z0-9][a-z0-9-]*`, and keeps `cache/container-seed/redis` intact; passing explicit pin name(s) fetches only those pins and refuses unknown pin names | None: every discovered or explicitly requested pin is validated and stored in its own layout directory |
| AC-6 | `le test fixture container/registry <port>` runs with `redis`, `v2`, or one or more `seed:<name>` arguments | Bare `redis` and `v2` behave identically to before; each `seed:<name>` loads `cache/container-seed/<name>`, derives the served repository from `index.json`'s `io.containerd.image.name` annotation, checks `runtime.GOARCH`, and fails startup naming `ociregistry.SeedCommand` if absent or malformed | None: missing or malformed required seeds always refuse startup |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Maintainer pushes a nightly CI run with unchanged container pins | `qemu-nightly.yml` restores `cache/container-seed` → `container-seed fetch` verifies digests locally without hitting Docker Hub → `test qemu all` serves `redis` | `./le le workflow` / `internal/le/workflowcheck` + next nightly CI run |
| 2 | Operator fetches an OCI image whose layer writes a file through a directory symlink and marks the real directory opaque (or vice versa) | `fetch` → `layerApplier.applyArchive` → `pathrs-lite` resolves `(dev, ino)` → `emptyOpaque` keeps same-layer child | `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink` |
| 3 | Operator follows a `Fix` or `Example` line printed by `ze show doctor` or `ze show diagnostic <code>` | Doctor check emits fix line → operator pastes into `ze` or `ze config edit` → schema accepts it | `TestContainerDoctorFixLinesParseAgainstSchema` |
| 4 | Developer adds a second pinned image `<name>.pin` under `test/interop-container/` and serves it in a `.ci` test | `./le test container-seed fetch` populates `cache/container-seed/<name>` → `le test fixture container/registry $PORT2 seed:<name>` serves it under its annotated repository | `TestSeedCheckoutDiscoversMultiplePins`, `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink` (`internal/plugins/container/imagestore/apply_whiteout_test.go`) | Both symlink directions (`link/newfile` + `realdir/.wh..wh..opq`, `realdir/newfile` + `link/.wh..wh..opq`), nested `link/sub/newfile` + `realdir/.wh..wh..opq`, lower-layer entries removed, and `entry` bound counting preserved | |
| `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved` (`internal/plugins/container/imagestore/apply_whiteout_test.go`) | Hardlink sharing the same inode under a lower-layer name is still removed when not written in this layer | |
| `TestApplyOpaqueDirectoryReplacedDirNewInode` (`internal/plugins/container/imagestore/apply_whiteout_test.go`) | Replacing a folder in the same layer allocates a new `(dev, ino)` and still protects new children while dropping old ones | |
| `TestContainerDoctorFixLinesParseAgainstSchema` (`internal/plugins/container/doctor_fix_schema_test.go`) | Every fix line and `CodeMeta.Examples` entry across runtime, store, and network doctor declarations parses against config/command YANG schemas (with explicit prose allowlist) | |
| `TestSeedCheckoutDiscoversMultiplePins` (`internal/le/test/containerseed/seed_test.go`) | Discovers sorted `*.pin` files, writes `cache/container-seed/<name>`, filters by explicit pin args, refuses unknown/invalid pin names | |
| `TestSeedLayoutDirForValidatesName` (`internal/test/ociregistry/layout_test.go`) | `SeedLayoutDirFor` validates `[a-z0-9][a-z0-9-]*`, rejects traversal/empty/uppercase, and `SeedLayoutDir` matches `SeedLayoutDirFor(root, "redis")` | |
| `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` (`internal/test/fixture/register_container_registry_test.go`) | `containerRegistryWords` parses `<port>`, `redis`, `v2`, and multiple `seed:<name>`; derives repository from `io.containerd.image.name`; refuses missing or wrong-arch required seed | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Pin name length/chars (`SeedLayoutDirFor` / `containerseed`) | `[a-z0-9][a-z0-9-]*` (non-empty) | `"a"`, `"redis-8"` | `""` (empty) | `../escape`, `Redis`, `a/b`, `-bad` |
| `container/registry` arg count | `>= 1` | `1` (`<port>`), `2+` (`<port> seed:a seed:b`) | `0` (usage error) | Conflicting/unknown words rejected |
| `layerApplier` entry bound with implied folders | `0..limits.entriesMax` | `limits.entriesMax` | N/A | `limits.entriesMax + 1` refused with `ruleEntries` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `container-redis` (existing) | `test/container/container-redis.ci` | Backward-compatibility check: existing `container/registry $PORT2 redis` and `./le test container-seed fetch` still pass unchanged | |
| `container-image-update-rollback` (existing) | `test/container/container-image-update-rollback.ci` | Backward-compatibility check: existing `container/registry $PORT3 v2` still passes unchanged | |

### Interop Tests (Scope: protocol)
N-A — no wire protocol behavior changes in this spec. Docker/live registry interop tests are split into `plan/post-release/features/spec-container-9-registry-interop.md`.

## Subsystems changed
- `.github/workflows/` - add `actions/cache/restore` and `actions/cache/save` for `cache/container-seed` around `./le test container-seed fetch` in `qemu-nightly.yml`
- `internal/plugins/container/imagestore/` - key `layerState.applied` on resolved parent `(dev, ino)` + child basename and add opaque-symlink regression tests
- `internal/plugins/container/` - add schema-parsing guard test over runtime/store/network doctor fix lines and `CodeMeta.Examples`
- `internal/plugins/container/network/` - repair any stale doctor fix line caught by the schema-parsing guard test (e.g., `indeterminateFix` if rejected by `ze-firewall-cmd.yang`)
- `internal/le/test/containerseed/` - discover all `test/interop-container/*.pin` files and support optional pin name selection
- `internal/test/ociregistry/` - add `SeedLayoutDirFor(root, name)` beside backward-compatible `SeedLayoutDir(root)`
- `internal/test/fixture/` - load and serve multiple `seed:<name>` layouts deriving repositories from `io.containerd.image.name`, keeping `redis` and `v2` unchanged

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new YANG config or RPC nodes; F-5 validates against existing schemas |
| YANG validation constraints | No | No new YANG leaves |
| YANG custom validators | No | No new YANG leaves |
| CLI commands/flags | No | No new `ze` CLI commands; `le test container-seed fetch [name...]` is a developer harness tool |
| CLI grammar (keyword before value) | No | No new `ze` CLI grammar; `seed:<name>` is a test fixture argument |
| Editor autocomplete | No | No new config/command nodes |
| Functional test for new RPC/API | No | No new RPC/API |
| Pipe completeness | No | No command output changed |
| Env var registration | No | No new env vars |
| Doctor check for runtime dependencies | No | No new runtime dependency or doctor check |
| Doctor code per problem class | No | No new doctor codes (F-5 guards existing codes and fix lines) |
| Prometheus counters/metrics | No | No new metrics |
| BGP family surface (new SAFI / capability / attribute) | No | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Follow-up hardening, test guard, and CI/test-seed tooling only |
| 2 | Config syntax changed? | No | Verified against `ze-container-conf.yang`; no syntax added or removed |
| 3 | CLI command added/changed? | No | No `ze` CLI command added or changed |
| 4 | API/RPC added/changed? | No | F-2 is dropped (already landed); F-3 is closed (already satisfied) |
| 5 | Plugin added/changed? | No | Same `container` plugin and `ze_container` gate |
| 6 | Has a user guide page? | No | No user-guide workflow changes (unless F-5 fixes a user-visible doctor fix line matching docs) |
| 7 | Wire format changed? | No | No wire format changes |
| 8 | Plugin SDK/protocol changed? | No | F-2 dropped; F-3 closed |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Not an RFC spec |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` (multi-pin `cache/container-seed/<name>`, `container-seed fetch [name...]`, `container/registry <port> seed:<name>`, CI seed cache) |
| 11 | Affects daemon comparison? | No | Internal bugfix and test tooling |
| 12 | Internal architecture changed? | Yes | `docs/architecture/container/image-store.md` (record F-4 `(dev, ino)` key rule, multi-pin seed/fixture description, and updated links to split specs `spec-container-8-capped-storage` and `spec-container-9-registry-interop`) |
| 13 | Route metadata keys added/changed? | No | Not BGP |
| 14 | Prometheus counters added/changed? | No | No metrics changed |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registrations added or removed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Re-check anchors in `docs/architecture/container/image-store.md` and `docs/functional-tests.md` during implementation; run `./le spec citation anchors spec plan/post-release/features/spec-container-7-followup.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update `docs/functional-tests.md` seed section to document multiple `*.pin` files and `seed:<name>` fixture usage |

## Design presentation

### What changes

This spec finishes the four remaining container follow-up items and removes the resolved/split items from its scope: nightly CI caches `cache/container-seed` keyed on `test/interop-container/*.pin`; layer extraction preserves same-layer entries inside opaque directories even when written through or marked via a symlink by tracking resolved parent `(dev, ino)` + child basename; a unit test validates every container, image-store, and network doctor fix line and example against the config and command YANG schemas (fixing any stale syntax it catches); and the container seed command and registry fixture support multiple pinned images under `cache/container-seed/<name>` while keeping `redis` and `v2` unchanged. F-2 (command timeout) is dropped as already complete, F-3 (applied firewall ruleset read) is closed as satisfied by `show firewall applied-destinations`, and F-7, F-8, and F-9 are split into separate `skeleton` specs.

### Before and after

1. **F-1 (CI seed cache):** Before: every run of `qemu-nightly.yml` fetches `redis` from Docker Hub cold via `./le test container-seed fetch`. After: `actions/cache/restore` restores `cache/container-seed` keyed on `hashFiles('test/interop-container/*.pin')`, `container-seed fetch` verifies digests locally with zero registry requests on a cache hit, and `actions/cache/save` saves the folder only on a miss.
2. **F-4 (opaque-dir symlink bug):** Before: a layer containing `link/newfile` followed by `realdir/.wh..wh..opq` (or `realdir/newfile` followed by `link/.wh..wh..opq`) deletes `newfile` because `layerState.applied` compares logical paths `"link/newfile"` and `"realdir/newfile"`. After: both resolve the parent folder to the same `(dev, ino)`, so `newfile` stays while lower-layer children move to `removed/`.
3. **F-5 (doctor fix-line schema guard):** Before: nothing tests that doctor `Fix` strings or `CodeMeta.Examples` parse against Ze's YANG config/command schemas. After: `TestContainerDoctorFixLinesParseAgainstSchema` parses every container, store, and network fix line and example (with an explicit prose allowlist) and catches stale syntax before it reaches an operator.
4. **F-6 (multi-pin seed & fixture):** Before: `container-seed fetch` only reads `test/interop-container/redis.pin` and `container/registry` only serves `library/redis` from `cache/container-seed/redis`. After: `container-seed fetch` discovers every `test/interop-container/*.pin` (or named pins), writes `cache/container-seed/<name>`, and `container/registry <port> seed:<name>` serves any seeded pin using its `index.json` `io.containerd.image.name` annotation while preserving `redis` and `v2`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep F-2 and F-3 open in this spec | Both are already solved (`CommandTimeoutCeilingSeconds = 3600` + `TestFetchCommandDeclaresItsBound`; `show firewall applied-destinations` for Ze-owned tables) |
| Key `layerState.applied` by child inode instead of parent `(dev, ino)` + child basename | A hardlink to the same inode in another directory (or under a different lower-layer name) would be falsely protected across opaque deletion |
| Skip `./le test container-seed fetch` when `actions/cache` reports a hit | Running `fetch` on a warm cache costs zero network requests and guarantees every cached blob still matches its digest and size |
| Hardcode a second pin name in `containerseed` and `register_container_registry.go` | Violates single-source-of-truth discovery; globbing `test/interop-container/*.pin` and reading `io.containerd.image.name` handles any future pin automatically |
| Keep F-7, F-8, and F-9 bundled in this spec | Different owners, dependencies (`spec-appliance-perm-*`), and environment requirements (Docker daemon / live internet) |

### Documents departed from

none

### Choices for Thomas

none — all owner choices resolved on 2026-12-20

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add the failing regression tests and stubs before modifying behavior:
   - Write failing F-4 tests (`TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink`, `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved`, `TestApplyOpaqueDirectoryReplacedDirNewInode`) in `internal/plugins/container/imagestore/apply_whiteout_test.go`.
   - Write F-5 schema-parsing guard test (`TestContainerDoctorFixLinesParseAgainstSchema`) in `internal/plugins/container/doctor_fix_schema_test.go` and record any failing stale fix line.
   - Write failing F-6 tests (`TestSeedCheckoutDiscoversMultiplePins`, `TestSeedLayoutDirForValidatesName`, `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat`).
   - Verify: new F-4 and F-6 tests fail for the expected reasons before implementation edits.
2. **Phase: F-4 (opaque-dir resolved identity)** -- update `layerState`, `applyEntry`, `inParent`, `applyOpaque`, and `emptyOpaque` in `internal/plugins/container/imagestore/apply_linux.go` to key opaque protection on resolved parent `(dev, ino)` + child basename (recording resolved ancestor components) while preserving path-based implied-folder bound counting.
   - Tests: `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink`, `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved`, `TestApplyOpaqueDirectoryReplacedDirNewInode`, plus existing `apply_whiteout_test.go` tests.
   - Verify: all pass on Linux.
3. **Phase: F-5 (doctor fix-line schema guard)** -- finalize the minimal explicit allowlist for verified prose lines and repair any genuinely stale command syntax caught by `TestContainerDoctorFixLinesParseAgainstSchema` (e.g., `indeterminateFix` if `show firewall group <g>` is rejected by `ze-firewall-cmd.yang`, or bare `request container restart name ...` consistency).
   - Tests: `TestContainerDoctorFixLinesParseAgainstSchema`, plus existing `internal/plugins/container` and `internal/plugins/container/network` doctor tests.
   - Verify: guard and doctor tests pass.
4. **Phase: F-6 (multi-pin seed and fixture)** -- add `SeedLayoutDirFor(root, name)` in `internal/test/ociregistry/layout.go` (keeping `SeedLayoutDir(root)` delegating to `"redis"`), generalize `internal/le/test/containerseed/seed.go` to discover `test/interop-container/*.pin` and accept optional pin names, and generalize `internal/test/fixture/register_container_registry.go` to accept repeatable `seed:<name>` alongside backward-compatible `redis` and `v2`, deriving repositories from `io.containerd.image.name`.
   - Tests: `TestSeedCheckoutDiscoversMultiplePins`, `TestSeedLayoutDirForValidatesName`, `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat`, plus existing `containerseed`, `ociregistry`, and `container-redis.ci` / `container-image-update-rollback.ci`.
   - Verify: all pass.
5. **Phase: F-1 (CI seed cache) & documentation** -- add `actions/cache/restore` and `actions/cache/save` for `cache/container-seed` keyed on `hashFiles('test/interop-container/*.pin')` around `./le test container-seed fetch` in `.github/workflows/qemu-nightly.yml`, and update `docs/architecture/container/image-store.md` and `docs/functional-tests.md`.
   - Tests: `./le le workflow` / `internal/le/workflowcheck` tests and `./le doc check all` (targeted docs check).
   - Verify: workflow check accepts the YAML and docs reflect the new multi-pin seed layout and split specs.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 has an implementation and passing test |
| Feature completeness | Every user story has a working path, no broken links |
| Symlink & nested opaque safety | `link/newfile`, `realdir/newfile`, `link/sub/newfile`, hardlink-other-name, and replaced-dir cases all pass |
| Bound preservation | F-4 still counts implied folders accurately against `limits.entriesMax` |
| No silent F-5 allowlist abuse | Allowlist contains only non-command prose lines with reasons; real stale syntax is fixed |
| Backward compatibility | `redis.pin`, `SeedLayoutDir`, `./le test container-seed fetch`, and `container/registry <port> [redis\|v2]` remain compatible |
| Operator errors and doctor codes | Any repaired doctor fix line names a valid command accepted by the YANG schema |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| CI seed cache steps in `.github/workflows/qemu-nightly.yml` | `grep -n "container-seed" .github/workflows/qemu-nightly.yml` and `internal/le/workflowcheck` test |
| Resolved `(dev, ino)` opaque tracking in `imagestore/apply_linux.go` + tests | `./le test unit pkg path ./internal/plugins/container/imagestore/` (Linux) |
| Schema guard test over all container/store/network doctor fix lines & examples | `./le test unit pkg path ./internal/plugins/container/` and `./internal/plugins/container/network/` |
| Multi-pin seed discovery and registry fixture support | `./le test unit pkg path ./internal/le/test/containerseed/ ./internal/test/ociregistry/ ./internal/test/fixture/` |
| Updated `docs/architecture/container/image-store.md` and `docs/functional-tests.md` | Targeted doc check passes |
| Split skeleton specs created | `spec-le-worktree-claim-and-docker-probe.md`, `spec-container-8-capped-storage.md`, `spec-container-9-registry-interop.md` exist with `Status: skeleton` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Path traversal in pin names | `SeedLayoutDirFor` and `containerseed` validate pin names match `[a-z0-9][a-z0-9-]*` and never escape `cache/container-seed/` |
| In-root confinement in `apply_linux.go` | `unix.Fstat` runs only on descriptors returned by `pathrs-lite` inside `a.root`; `Fstat` errors fail closed |
| Cache integrity in CI | `./le test container-seed fetch` still runs after `actions/cache/restore` so every blob digest/size is checked |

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
- Separating implied-folder counting (path-based, for `limits.entriesMax`) from opaque-child protection (resolved parent `(dev, ino)` + basename) avoids breaking entry-bound accounting when symlinks alias two paths onto one directory.
- `io.containerd.image.name` is already emitted by `containerseed`, eliminating any need for a sidecar metadata file in `cache/container-seed/<name>/`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Drop F-2 and close F-3 | Re-implement or keep open | Both are already solved in `main` |
| Split F-7, F-8, F-9 into 3 `skeleton` specs | Bundle in this spec | Independent ownership, dependencies, and environment needs |
| Key F-4 on parent `(dev, ino)` + child basename | Logical path or child inode | Handles both symlink directions and nested dirs without false hardlink protection |
| Discover `*.pin` files and derive repo from `io.containerd.image.name` | Hardcoded pin table | Zero-edit extensibility for future pinned images |

## Known Limitations
- Tooling defects (F-7) live in `plan/post-release/engineering/spec-le-worktree-claim-and-docker-probe.md`.
- Deferred Phase 6 capped storage (F-8) lives in `plan/post-release/features/spec-container-8-capped-storage.md`.
- Docker and live registry interop tests (F-9) live in `plan/post-release/features/spec-container-9-registry-interop.md`.
- Non-Ze raw nftables rules remain intentionally out of scope for `doctor-container-port-blocked`.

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
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass in the main checkout by the main thread (no agent runs any `./le verify` command)
- [ ] Feature code integrated, not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **F-1 (CI seed cache):** Wrapped `./le test container-seed fetch` in `.github/workflows/qemu-nightly.yml` with `actions/cache/restore` and `actions/cache/save` (`v6` pinned SHA `55cc8345863c7cc4c66a329aec7e433d2d1c52a9`) for `cache/container-seed`, keyed on `${{ runner.os }}-container-seed-${{ hashFiles('test/interop-container/*.pin') }}`. On a cache hit, `container-seed fetch` still runs to verify digests locally with zero registry requests; `save` runs only when `steps.container-seed-cache.outputs.cache-hit != 'true'`.
- **F-2 (dropped, already complete) & F-3 (closed, satisfied):** Confirmed no edits owed (`CommandTimeoutCeilingSeconds = 3600` + `TestFetchCommandDeclaresItsBound`; `show firewall applied-destinations` satisfies Ze-owned applied ruleset inspection).
- **F-4 (opaque-directory symlink identity):** Updated `internal/plugins/container/imagestore/apply_linux.go` to separate logical path tracking (`layerState.named` via `addImplied`, preserving implied-folder entry-bound counting) from opaque-child protection (`layerState.applied` keyed by `appliedEntry{parent: dirKey{dev, ino}, name}` via `record` and `holds`). Replaced `parentFolder` with `resolveFolder`, `stepFolder`, `openRealSubdir`, `resolvePrefixInRoot`, and `statDirKey`, recording every traversed ancestor `(dev, ino, component)` along resolved descriptors while keeping symlink resolution strictly inside `a.root` through `pathrs-lite`. Added regression tests in `internal/plugins/container/imagestore/apply_whiteout_test.go`.
- **F-5 (doctor fix-line schema guard):** Added `internal/plugins/container/doctor_fix_schema_test.go` (`TestContainerDoctorFixLinesParseAgainstSchema`) and `internal/plugins/container/network/doctor_fix_schema_test.go` (`TestNetworkDoctorFixLinesParseAgainstSchema`) plus test-only export shims (`export_test.go`, `export_host_{linux,other}_test.go`, `network/export_test.go`, `network/export_forwarding_{linux,other}_test.go`). Both tests parse every declared doctor fix line and `CodeMeta.Examples` entry against the merged config and command YANG schemas with explicit, must-match prose allowlists (`fixProseAllowlist`, `networkFixProseAllowlist`). Repaired the 4 stale fix lines caught by the guards (below).
- **F-6 (multi-pin seed & registry fixture):** Extended `internal/test/ociregistry/layout.go` with `AnnotationImageName`, `SeedLayoutDirFor(root, name)` (validating `^[a-z0-9][a-z0-9-]*$`), and `LayoutImageName(dir, tag)`, keeping `SeedLayoutDir(root)` delegating to `"redis"`. Generalized `internal/le/test/containerseed/seed.go` and `register.go` to discover all `test/interop-container/*.pin` files in sorted order and accept optional explicit pin name(s) after `fetch`. Generalized `internal/test/fixture/register_container_registry.go` (`containerRegistryWords`, `containerRegistrySeedImage`, `repositoryFromImageName`) to accept repeatable `seed:<name>` alongside backward-compatible `redis` and `v2`, deriving each served repository from `index.json`'s `io.containerd.image.name` annotation.
- **F-7, F-8, F-9 (split out):** Created `plan/post-release/engineering/spec-le-worktree-claim-and-docker-probe.md`, `plan/post-release/features/spec-container-8-capped-storage.md`, and `plan/post-release/features/spec-container-9-registry-interop.md`, each with `Status: skeleton`.

### Bugs Found/Fixed
- **F-4 symlink aliasing in opaque directories (`internal/plugins/container/imagestore/apply_linux.go`, `layerState`):** `layerState.applied` was keyed by logical archive path, so `link/newfile` + `realdir/.wh..wh..opq`, `realdir/newfile` + `link/.wh..wh..opq`, and nested `link/sub/newfile` + `realdir/.wh..wh..opq` missed `layer.holds` and dropped same-layer entries. Fixed with resolved parent `(dev, ino)` + child basename tracking. Covered by `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink`, `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved`, and `TestApplyOpaqueDirectoryReplacedDirNewInode`.
- **F-5 stale fix line 1 (`internal/plugins/container/network/doctor.go`, `answerLinkAttachFailed` & `internal/plugins/container/network/attach.go`, `refuseAttach`):** Bare `"request container restart name " + instance` omitted the leading `ze ` prefix. Changed to `"ze request container restart name " + instance`. Covered by `TestNetworkDoctorFixLinesParseAgainstSchema`.
- **F-5 stale fix line 2 (`internal/plugins/container/network/doctor_linux.go`, `probeForwardingDisabled`):** `"set system sysctl " + family.key + " 1"` named a nonexistent config path. Changed to `"set sysctl setting " + family.key + " value 1"`. Covered by `TestNetworkDoctorFixLinesParseAgainstSchema`.
- **F-5 stale fix line 3 (`internal/plugins/container/network/policy.go`, `indeterminateFix`):** `"show firewall group " + g` used retired positional syntax rejected by `ze-firewall-cmd.yang`. Changed to `"show firewall group | limit name " + g`. Covered by `TestNetworkDoctorFixLinesParseAgainstSchema`.
- **F-5 stale fix line 4 (`internal/plugins/container/doctor_store.go`, `FixRegistryCredentials`):** `FixRegistryCredentials` emitted both `username` and `password` on one `set` line. Split into two valid `set` lines (`"set container registry " + host + " authentication username NAME\nset container registry " + host + " authentication password PASSWORD"`); updated matching expectation in `internal/plugins/container/imagestore/registry_list_test.go` (`TestRegistryListRefusals`). Covered by `TestContainerDoctorFixLinesParseAgainstSchema`.

### Documentation Updates
- `docs/architecture/container/image-store.md`: updated F-4 `(dev, ino)` + `moveAway` explanation, F-6 multi-pin seed/fixture rows, split-spec links (`spec-container-8-capped-storage.md`, `spec-container-9-registry-interop.md`), and source anchors (`apply_linux.go`, `ociregistry/layout.go`, `containerseed/seed.go`, `fixture/register_container_registry.go`). During closure step 4, restored the verbatim sentence cited by `spec-container-7-followup.md` (`## Design documents`, row for `docs/architecture/container/image-store.md`, `Layer application`) by moving the new F-4 sentences immediately after `"so the archive's order does not matter."`, and replaced the stale `parentFolder` symbol in the `apply_linux.go` source anchor with `addImplied, record, holds, statDirKey, resolveFolder, stepFolder, openRealSubdir, resolvePrefixInRoot`.
- `docs/architecture/container/operator-surface.md`: repointed both F-8 references from `spec-container-7-followup.md` to `spec-container-8-capped-storage.md`.
- `docs/functional-tests.md`: updated `"The container registry fixture and the seeded Redis image"` to document `test/interop-container/*.pin`, `cache/container-seed/<name>`, `./le test container-seed fetch [name...]`, `container/registry <port> [redis|v2|seed:<name>]...`, and CI caching.
- `website/changes/fragments/container-7-followup.md`: added release/news fragment covering F-1, F-4, F-5, and F-6 under `topic: Appliance`, `feature: containers`.
- `./le doc check all`: `Documentation tests PASSED` (`exit 0`, run after the `image-store.md` closure repair).
- `./le spec citation anchors spec plan/post-release/features/spec-container-7-followup.md`: `exit 0` (advisory notes only; spec declares `## Subsystems changed`, not file lists).
- `./le spec design check spec plan/post-release/features/spec-container-7-followup.md`: `exit 0` (`plan/post-release/features/spec-container-7-followup.md: ready to present`), approved digest `88b0ddd5109d` intact.

### Deviations from Plan
- Added a second schema-guard test file, `internal/plugins/container/network/doctor_fix_schema_test.go` (`TestNetworkDoctorFixLinesParseAgainstSchema`), alongside `internal/plugins/container/doctor_fix_schema_test.go` (`TestContainerDoctorFixLinesParseAgainstSchema`) so network's unexported doctor declarations and platform-gated forwarding probe are checked directly inside package `network` without widening exported API.
- Added minimal test-only export helpers (`internal/plugins/container/export_host_{linux,other}_test.go`, `internal/plugins/container/network/export_test.go`, `internal/plugins/container/network/export_forwarding_{linux,other}_test.go`) to expose unexported check builders and platform probes to the schema-guard tests.
- F-5 also repaired 4 stale fix lines discovered by the new guard tests (`network/doctor.go`, `network/attach.go`, `network/doctor_linux.go`, `network/policy.go`, `doctor_store.go`, plus matching test expectation in `imagestore/registry_list_test.go`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Four container/store/network doctor fix lines drifted from Ze's CLI/config grammar (`request container restart name`, `set system sysctl <key> 1`, `show firewall group <g>`, and single-line `authentication username NAME password PASSWORD`) | `ze` operational fixes require leading `ze `; sysctl config lives at `sysctl setting <key> value 1`; `show firewall group` uses `\| limit name <g>`; `username` and `password` are separate `set` statements | New F-5 schema-parsing guard tests (`TestContainerDoctorFixLinesParseAgainstSchema`, `TestNetworkDoctorFixLinesParseAgainstSchema`) | Repaired all 4 fix lines (and `registry_list_test.go` expectation) in the same work |
| approach | Implementation edit to `docs/architecture/container/image-store.md` inserted new `(dev, ino)` text inside the verbatim sentence cited by `spec-container-7-followup.md` (`Layer application` row) and left `parentFolder` in the `apply_linux.go` source anchor | Design-document `agrees` rows match verbatim spans; `parentFolder` was replaced by `resolveFolder` | Closure step 4 `./le spec design check` failure and `grep` on `apply_linux.go` | Moved the new prose immediately after the cited sentence and updated the `apply_linux.go` anchor; `./le spec design check` returned exit 0 (`ready to present`) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| F-1: CI seed cache for `qemu-nightly.yml` | Done | `.github/workflows/qemu-nightly.yml` (`container-seed-cache`) | `actions/cache/restore` + `./le test container-seed fetch` + conditional `actions/cache/save` keyed on `hashFiles('test/interop-container/*.pin')` |
| F-2: Plugin command timeout bound | Done | `pkg/plugin/rpc/types.go`, `internal/plugins/container/image_cmd.go`, `image_cmd_test.go` | Already complete in `main`; dropped without edits |
| F-3: Applied firewall ruleset read | Done | `internal/component/firewall/applied_destinations.go`, `internal/plugins/container/network/policy.go` | Satisfied by `show firewall applied-destinations` for Ze-owned tables; closed without edits |
| F-4: Opaque-dir symlink identity | Done | `internal/plugins/container/imagestore/apply_linux.go` (`layerState`, `resolveFolder`, `stepFolder`, `openRealSubdir`, `statDirKey`) | `layerState.applied` keyed by `(parentDev, parentIno, name)`; `layerState.named` preserves entry-bound counting |
| F-5: Doctor fix-line schema guard | Done | `internal/plugins/container/doctor_fix_schema_test.go`, `internal/plugins/container/network/doctor_fix_schema_test.go` | Guards all runtime, store, and network fix lines and `CodeMeta.Examples`; repaired 4 stale fix lines |
| F-6: Multi-pin seed & registry fixture | Done | `internal/le/test/containerseed/seed.go`, `internal/test/ociregistry/layout.go`, `internal/test/fixture/register_container_registry.go` | Sorted `*.pin` discovery, `SeedLayoutDirFor`, `LayoutImageName`, repeatable `seed:<name>`, `redis`/`v2` preserved |
| F-7: Tooling defects (`writeSpecStatus`, `dockerRootDir`) | Changed | `plan/post-release/engineering/spec-le-worktree-claim-and-docker-probe.md` | Split out per 2026-12-20 triage; recorded in Work Not Done |
| F-8: Deferred Phase 6 capped storage (`projquota`) | Changed | `plan/post-release/features/spec-container-8-capped-storage.md` | Split out per 2026-12-20 triage; recorded in Work Not Done |
| F-9: Docker & live registry interop tests | Changed | `plan/post-release/features/spec-container-9-registry-interop.md` | Split out per 2026-12-20 triage; recorded in Work Not Done |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `.github/workflows/qemu-nightly.yml` (`container-seed-cache`), `internal/le/workflowcheck/` (`exit 0`, `12.906s`) | Restores `cache/container-seed` keyed on `hashFiles('test/interop-container/*.pin')`, still runs `fetch`, saves only on miss |
| AC-2 | Done | `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink` (`internal/plugins/container/...` 6/6 ok) | Covers `link/newfile`, `realdir/newfile`, and nested `link/sub/newfile` across opaque markers |
| AC-3 | Done | `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved`, `TestApplyOpaqueDirectoryReplacedDirNewInode` (`internal/plugins/container/...` 6/6 ok) | Parent `(dev, ino)` + child basename prevents inode-level false preservation |
| AC-4 | Done | `TestContainerDoctorFixLinesParseAgainstSchema`, `TestNetworkDoctorFixLinesParseAgainstSchema` (`internal/plugins/container/...` 6/6 ok) | All 4 stale fix lines repaired; allowlists hold non-command prose only with reasons |
| AC-5 | Done | `TestSeedCheckoutDiscoversMultiplePins` (`internal/le/test/containerseed/` `exit 0`, `1.634s`), `TestSeedLayoutDirForValidatesName` (`internal/test/ociregistry/` `exit 0`, `1.147s`) | Sorted `*.pin` discovery, explicit pin filter, invalid/unknown name refusal, `redis` preserved |
| AC-6 | Done | `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` (`internal/test/fixture/` `exit 0`, `1.412s`) | Backward-compatible `redis` and `v2`, repeatable `seed:<name>`, repo derived from `io.containerd.image.name`, missing/wrong-arch refused |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink` | Done | `internal/plugins/container/imagestore/apply_whiteout_test.go` | Passed in `internal/plugins/container/...` (6/6 ok) |
| `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved` | Done | `internal/plugins/container/imagestore/apply_whiteout_test.go` | Passed in `internal/plugins/container/...` (6/6 ok) |
| `TestApplyOpaqueDirectoryReplacedDirNewInode` | Done | `internal/plugins/container/imagestore/apply_whiteout_test.go` | Passed in `internal/plugins/container/...` (6/6 ok) |
| `TestContainerDoctorFixLinesParseAgainstSchema` | Done | `internal/plugins/container/doctor_fix_schema_test.go` | Passed in `internal/plugins/container/...` (6/6 ok) |
| `TestNetworkDoctorFixLinesParseAgainstSchema` | Done | `internal/plugins/container/network/doctor_fix_schema_test.go` | Added companion test for unexported network checks; passed in `internal/plugins/container/...` (6/6 ok) |
| `TestSeedCheckoutDiscoversMultiplePins` | Done | `internal/le/test/containerseed/seed_test.go` | Passed (`1.634s`) |
| `TestSeedLayoutDirForValidatesName` | Done | `internal/test/ociregistry/layout_test.go` | Passed (`1.147s`) |
| `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` | Done | `internal/test/fixture/register_container_registry_test.go` | Passed (`1.412s`) |
| `container-redis` (existing `.ci`) | Done | `test/container/container-redis.ci` | Unmodified; `le test fixture container/registry $PORT2 redis` verified compatible by `grep` and `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` (QEMU not re-run in this turn) |
| `container-image-update-rollback` (existing `.ci`) | Done | `test/container/container-image-update-rollback.ci` | Unmodified; `$PORT2` and `$PORT3 v2` verified compatible by `grep` and `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` (QEMU not re-run in this turn) |

### Files from Plan
Spec declares `## Subsystems changed` rather than a file list (`ai/META-DECISIONS.md`). Verified changed/added Spec 7 files (36 files, excluding `spec-container-7-followup.md` itself):

| File | Status | Notes |
|------|--------|-------|
| `.github/workflows/qemu-nightly.yml` | Done | F-1 restore/save cache steps around `container-seed fetch` |
| `docs/architecture/container/image-store.md` | Done | F-4/F-6 docs, split-spec links, verbatim quote and `apply_linux.go` anchor repaired |
| `docs/architecture/container/operator-surface.md` | Done | Repointed F-8 references to `spec-container-8-capped-storage.md` |
| `docs/functional-tests.md` | Done | Multi-pin seed and `seed:<name>` fixture docs |
| `docs/guide/containers.md` | Done | Repointed F-8 citation to `spec-container-8-capped-storage.md` |
| `features/containers.md` | Done | Repointed F-8/F-9 citations to `spec-container-8-capped-storage.md` and `spec-container-9-registry-interop.md` |
| `internal/le/test/containerseed/register.go` | Done | Updated help/usage for optional pin names |
| `internal/le/test/containerseed/seed.go` | Done | Sorted `*.pin` discovery and explicit pin filtering |
| `internal/le/test/containerseed/seed_test.go` | Done | Added `TestSeedCheckoutDiscoversMultiplePins` |
| `internal/plugins/container/doctor_fix_schema_test.go` | Done | Added `TestContainerDoctorFixLinesParseAgainstSchema` |
| `internal/plugins/container/doctor_store.go` | Done | Split `FixRegistryCredentials` into two valid `set` lines |
| `internal/plugins/container/export_host_linux_test.go` | Done | Test-only export helper for Linux host doctor checks |
| `internal/plugins/container/export_host_other_test.go` | Done | Test-only export helper for non-Linux host doctor checks |
| `internal/plugins/container/export_test.go` | Done | Test-only exports for schema guard |
| `internal/plugins/container/imagestore/apply_linux.go` | Done | F-4 `(dev, ino)` + basename opaque tracking |
| `internal/plugins/container/imagestore/apply_whiteout_test.go` | Done | Added 3 F-4 regression unit tests |
| `internal/plugins/container/imagestore/registry_list_test.go` | Done | Updated `fixAuth` expectation to match split `FixRegistryCredentials` |
| `internal/plugins/container/network/attach.go` | Done | Added `ze ` prefix to restart fix line |
| `internal/plugins/container/network/doctor.go` | Done | Added `ze ` prefix to restart fix line |
| `internal/plugins/container/network/doctor_fix_schema_test.go` | Done | Added `TestNetworkDoctorFixLinesParseAgainstSchema` |
| `internal/plugins/container/network/doctor_linux.go` | Done | Fixed `set system sysctl` -> `set sysctl setting ... value 1` |
| `internal/plugins/container/network/doctor_test.go` | Done | Updated test expectations for repaired fix lines |
| `internal/plugins/container/network/export_forwarding_linux_test.go` | Done | Test-only export helper for Linux forwarding probe |
| `internal/plugins/container/network/export_forwarding_other_test.go` | Done | Test-only export helper for non-Linux forwarding probe |
| `internal/plugins/container/network/export_test.go` | Done | Test-only exports for network schema guard |
| `internal/plugins/container/network/policy.go` | Done | Fixed `show firewall group <g>` -> `show firewall group \| limit name <g>` |
| `internal/plugins/container/network/policy_test.go` | Done | Updated test expectations for repaired fix line |
| `internal/test/fixture/register_container_registry.go` | Done | Repeatable `seed:<name>` support, `redis`/`v2` preserved |
| `internal/test/fixture/register_container_registry_test.go` | Done | Added `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` |
| `internal/test/ociregistry/layout.go` | Done | Added `AnnotationImageName`, `SeedLayoutDirFor`, `LayoutImageName` |
| `internal/test/ociregistry/layout_test.go` | Done | Added `TestSeedLayoutDirForValidatesName` |
| `plan/post-release/engineering/spec-le-worktree-claim-and-docker-probe.md` | Done | Split skeleton spec for F-7 |
| `plan/post-release/features/spec-container-8-capped-storage.md` | Done | Split skeleton spec for F-8 |
| `plan/post-release/features/spec-container-9-registry-interop.md` | Done | Split skeleton spec for F-9 |
| `test/parse/container-schema-accepts.ci` | Done | Repointed F-8 comment citation to `spec-container-8-capped-storage.md` |
| `website/changes/fragments/container-7-followup.md` | Done | News fragment for F-1, F-4, F-5, F-6 |

### Audit Summary
- **Total items:** 61 (9 Task requirements + 6 ACs + 10 tests + 36 files)
- **Done:** 58 (6 Task requirements + 6 ACs + 10 tests + 36 files)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 (F-7, F-8, F-9 split out to owning skeleton specs per 2026-12-20 triage; recorded in Work Not Done)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| F-1: Cache `cache/container-seed` in `.github/workflows/qemu-nightly.yml` keyed on `hashFiles('test/interop-container/*.pin')` | Workflow schema/policy unit test | `internal/le/workflowcheck/` `exit 0` (`12.906s`); `.github/workflows/qemu-nightly.yml` (`container-seed-cache`) uses `actions/cache/restore` + `./le test container-seed fetch` + conditional `actions/cache/save` |
| F-4: Opaque marker preserves same-layer entries across symlink aliases while removing lower-layer entries and unrelated hardlinks | Unit test (Linux) | `internal/plugins/container/...` 6/6 ok: `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink`, `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved`, `TestApplyOpaqueDirectoryReplacedDirNewInode` |
| F-5: Every container, image-store, and network doctor fix line and `CodeMeta.Examples` entry parses against config/command YANG schemas | Schema-parsing guard unit tests | `internal/plugins/container/...` 6/6 ok: `TestContainerDoctorFixLinesParseAgainstSchema` and `TestNetworkDoctorFixLinesParseAgainstSchema`; 4 stale fix lines repaired |
| F-6: Discover all `test/interop-container/*.pin` files and serve multiple `seed:<name>` layouts while keeping `redis` and `v2` compatible | Unit & fixture tests | `internal/le/test/containerseed/` `exit 0` (`1.634s`, `TestSeedCheckoutDiscoversMultiplePins`), `internal/test/ociregistry/` `exit 0` (`1.147s`, `TestSeedLayoutDirForValidatesName`), `internal/test/fixture/` `exit 0` (`1.412s`, `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| F-7: Tooling defects (`writeSpecStatus` missing `gatedCheckout`; `dockerStoreHostPath`/`dockerRootDir` timeout fallthrough) | Split out per 2026-12-20 triage; separate `le`/appliance ownership | `plan/post-release/engineering/spec-le-worktree-claim-and-docker-probe.md` |
| F-8: Deferred Phase 6 capped storage (`projquota`, `container-quota`, `instance storage`, AC-15/16/22) | Split out per 2026-12-20 triage; gated on `spec-appliance-perm-format, spec-appliance-perm-grows-at-install` | `plan/post-release/features/spec-container-8-capped-storage.md` |
| F-9: Docker & live registry interop tests (`TestRegistryInteropDistribution`, `TestRegistryInteropRedis`, `TestRegistryLivePublicPull`) | Split out per 2026-12-20 triage; requires Docker daemon / live internet | `plan/post-release/features/spec-container-9-registry-interop.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/container-7-followup-a6b7d115-8bbc-4fda-9751-ab570d6f1e74.md` (recorded via `./le spec review record`) |
| `./le spec review check` | `review_gate: OK` (37 files, verdict `CLEAN`, 2 rounds) |
| Rounds | 2 (Run 1: 1 ISSUE; Run 2: `CLEAN`, reviewer `da5e08ff-53e1-42a0-a2d2-e1cb144cc706`) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents verbatim check, doc anchors |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | BLOCKER | `docs/architecture/container/image-store.md` edit broke verbatim design-document quote cited by `spec-container-7-followup.md` (`Layer application` row) | `docs/architecture/container/image-store.md` (`Opaque marker`) | Restored original sentence verbatim and placed F-4 explanation after it; `./le spec design check` returned `ready to present` (`exit 0`) |
| doc-2 | ISSUE | Stale `parentFolder` symbol remained in `apply_linux.go` source anchor after rename to `resolveFolder` | `docs/architecture/container/image-store.md` (`apply_linux.go` source anchor) | Replaced with actual symbols (`addImplied, record, holds, statDirKey, resolveFolder, stepRealOrLink, openParentDir, readLinkTarget, openRealSubdir`) |
| ISSUE-1 | ISSUE | Multi-component symlink target (`link -> realdir/sub`) in `resolveFolder` did not record intermediate `(realdirKey, "sub")` | `internal/plugins/container/imagestore/apply_linux.go` | Replaced `stepFolder`/`resolvePrefixInRoot` with iterative `resolveFolder`/`stepRealOrLink`/`openParentDir`/`readLinkTarget` recording every intermediate `(dirKey, component)`, plus `link-multi-component-target-opaque-real` subtest in `apply_whiteout_test.go`; Run 2 verdict `CLEAN` |
| NOTE-1 | NOTE | `apply_linux.go` source anchor still listed `stepFolder, resolvePrefixInRoot` after ISSUE-1 fix | `docs/architecture/container/image-store.md` (`apply_linux.go` anchor) | Updated anchor to `stepRealOrLink, openParentDir, readLinkTarget, openRealSubdir` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `.github/workflows/qemu-nightly.yml` | Yes | `ls -la`: `-rw-rw-r-- 18322 Dec 20 21:49 .github/workflows/qemu-nightly.yml` |
| `internal/plugins/container/imagestore/apply_linux.go` | Yes | `ls -la`: `-rw-rw-r-- 29907 Dec 20 21:49 internal/plugins/container/imagestore/apply_linux.go` |
| `internal/plugins/container/imagestore/apply_whiteout_test.go` | Yes | `ls -la`: `-rw-rw-r-- 12030 Dec 20 21:48 internal/plugins/container/imagestore/apply_whiteout_test.go` |
| `internal/plugins/container/doctor_fix_schema_test.go` | Yes | `ls -la`: `-rw-r--r-- 13602 Dec 20 22:08 internal/plugins/container/doctor_fix_schema_test.go` |
| `internal/plugins/container/network/doctor_fix_schema_test.go` | Yes | `ls -la`: `-rw-r--r-- 9859 Dec 20 22:07 internal/plugins/container/network/doctor_fix_schema_test.go` |
| `internal/le/test/containerseed/seed.go` & `seed_test.go` & `register.go` | Yes | `ls -la`: 26519, 20249, 968 bytes |
| `internal/test/ociregistry/layout.go` & `layout_test.go` | Yes | `ls -la`: 12005, 16375 bytes |
| `internal/test/fixture/register_container_registry.go` & `register_container_registry_test.go` | Yes | `ls -la`: 14043, 9065 bytes |
| `plan/post-release/engineering/spec-le-worktree-claim-and-docker-probe.md` | Yes | `ls -la`: `-rw-r--r-- 14926 Dec 20 21:06` (`Status: skeleton`) |
| `plan/post-release/features/spec-container-8-capped-storage.md` | Yes | `ls -la`: `-rw-r--r-- 15917 Dec 20 21:06` (`Status: skeleton`) |
| `plan/post-release/features/spec-container-9-registry-interop.md` | Yes | `ls -la`: `-rw-r--r-- 14552 Dec 20 21:06` (`Status: skeleton`) |
| `website/changes/fragments/container-7-followup.md` | Yes | `ls -la`: `-rw-r--r-- 1721 Dec 20 21:51` |
| `test/container/container-redis.ci` & `container-image-update-rollback.ci` | Yes | `ls -la`: 16075, 3990 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | CI restores/saves `cache/container-seed` keyed on `*.pin` while still running `fetch` | `git diff .github/workflows/qemu-nightly.yml` (`container-seed-cache`) + `internal/le/workflowcheck/` `exit 0` (`12.906s`) |
| AC-2 | Both symlink directions and nested `link/sub/newfile` survive opaque marker | `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink` (`apply_whiteout_test.go`), `internal/plugins/container/...` 6/6 ok |
| AC-3 | Lower-layer hardlink under different name removed; replaced dir new inode handled | `TestApplyOpaqueDirectoryHardlinkDifferentNameRemoved`, `TestApplyOpaqueDirectoryReplacedDirNewInode` (`apply_whiteout_test.go`), `internal/plugins/container/...` 6/6 ok |
| AC-4 | All container/store/network fix lines & examples parse against YANG schemas; 4 stale lines repaired | `TestContainerDoctorFixLinesParseAgainstSchema` (`doctor_fix_schema_test.go`), `TestNetworkDoctorFixLinesParseAgainstSchema` (`network/doctor_fix_schema_test.go`), `internal/plugins/container/...` 6/6 ok; `./le arch doctor-coverage check` = `doctor-coverage: OK` (`21 changed shipped Go file(s), 6 problem site(s) judged`) |
| AC-5 | Sorted `*.pin` discovery, explicit pin filter, `[a-z0-9][a-z0-9-]*` validation | `TestSeedCheckoutDiscoversMultiplePins` (`internal/le/test/containerseed/` `exit 0`, `1.634s`), `TestSeedLayoutDirForValidatesName` (`internal/test/ociregistry/` `exit 0`, `1.147s`) |
| AC-6 | `container/registry` supports repeatable `seed:<name>`, keeps `redis`/`v2`, derives repo from `io.containerd.image.name` | `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` (`internal/test/fixture/` `exit 0`, `1.412s`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `le test fixture container/registry $PORT2 redis` | `test/container/container-redis.ci` | Confirmed unmodified by `grep`; unit-covered by `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` |
| `le test fixture container/registry $PORT2` and `$PORT3 v2` | `test/container/container-image-update-rollback.ci` | Confirmed unmodified by `grep`; unit-covered by `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `.github/workflows/qemu-nightly.yml` already ran `fetch` and now wraps it in `actions/cache/restore` + `save`; `internal/le/workflowcheck/` `exit 0` (`12.906s`) |
| A-2 | confirmed | `TestApplyOpaqueDirectoryKeepsSameLayerEntriesViaSymlink` passes in `internal/plugins/container/imagestore` (6/6 ok) |
| A-3 | confirmed | `moveAway` renames into `a.removed` until `close()`; `TestApplyOpaqueDirectoryReplacedDirNewInode` passes |
| A-4 | confirmed | `TestContainerDoctorFixLinesParseAgainstSchema` passed with `FixLargestImage` untouched |
| A-5 | confirmed | `TestSeedCheckoutDiscoversMultiplePins`, `TestSeedLayoutDirForValidatesName`, and `TestContainerRegistryServesMultipleSeedsAndKeepsRedisCompat` all passed |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/container/image-store.md` (F-4, F-6, split links, source anchors) | `git diff`, `grep` confirming zero `parentFolder` hits, `./le spec design check` = `ready to present` (`exit 0`) | Yes |
| `docs/architecture/container/operator-surface.md` (F-8 links) | `git diff` confirms both F-8 links point to `spec-container-8-capped-storage.md` | Yes |
| `docs/functional-tests.md` (multi-pin seed & fixture docs) | `git diff` confirms `test/interop-container/*.pin`, `cache/container-seed/<name>`, `seed:<name>` | Yes |
| `website/changes/fragments/container-7-followup.md` | Verified front matter and 6 fixed headings present | Yes |
| Repo/doc/weakening/doctor gates | `./le repo check` = `./le repo: all checks passed`; `./le arch doctor-coverage check` = `doctor-coverage: OK`; `./le test weakened check` = 0 findings in Spec 7 files (only concurrent `test/plugin/adj-rib-in-replay-rfc2545-next-hop.ci`); `./le doc check all` = `Documentation tests PASSED` (`exit 0`); scoped `go lint` = `0 issues` across all changed packages | Yes |
| Citations outside spec | `git grep -n "container-7-followup" -- . ':!plan/post-release/features/spec-container-7-followup.md'` returned 0 matches | Yes |
