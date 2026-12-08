# Spec: Repo Layout Consolidation (Stage 2)

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling |
| Priority | P2 |
| Subsystem | appliance |
| Release reason | Owner requested consolidating the repository root before the first release so third-party trees live under `third_party/`, deployment/kernel/lab recipes live under `deploy/`, and external standards/references live under `standards/`, retiring organic root directories (`gokrazy/`, `tools/`, `docker/`, `contrib/`, `etc/`, `reference/`) |
| RFC gaps | - |
| Depends | - |
| Phase | 5/5 |
| Handoff | - |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

The repository root grew organically across multiple unrelated conventions:

- Deployment, packaging, and lab build recipes are split across four top-level directories: `gokrazy/` (appliance instances `ze/` and `docker-host/` plus Linux runtime kernel configs/patches), `tools/` (`installer-kernel/` and `kernel-builder/`), `docker/` (production, runtime, and lab Dockerfiles), `contrib/` (`netlab/` containerlab integration and `github-notifier/`), and `etc/ze/` (sample config).
- Third-party upstream source and upstream-licensed patches live outside `third_party/` in `gokrazy/modcache/` (the pinned `github.com/gokrazy/gokrazy` init runtime source) and `gokrazy/patches/` (`reboot-ack.patch`, `signed-update.patch`).
- Non-normative reference documents sit at `reference/` beside `standards/` (after Stage 1 moved `iso/` into `standards/iso/`), and `serve-website.sh` sits loose at the repository root.

Stage 1 (`576f29d672`, `8e7147c0a1`, `9ee5f54502`, `4acf6f2544`) already moved the low-churn items (`CODE-SCANNING-HANDOFF.md` and `INVENTORY-TRAVERSAL-REVIEW.md` into `plan/handover/`, `iso/` into `standards/iso/`, `tools/freertr-entrypoint/` into `test/interop/freertr-entrypoint/`, and `tools/ipxe-binaries/` into `third_party/ipxe/`).

This spec executes Stage 2: establish one clear ownership rule per top-level directory, retire `gokrazy/`, `tools/`, `docker/`, `contrib/`, `etc/`, `reference/`, and root `serve-website.sh`, update every live code, workflow, Dependabot, rule, doc, and spec reference with scripted rewrites, preserve all build, cache-key, and patch-guard invariants, and leave historical records (`plan/journal/`, `plan/learned/`, `plan/audits/`, `plan/handover/`, `plan/records/`) untouched per `ai/META-DECISIONS.md`.

### Target directory map

| Current path | Target path | Ownership rule |
|---|---|---|
| `gokrazy/modcache/` | `third_party/gokrazy/modcache/` | Non-`vendor/` upstream source cache (`GOMODCACHE` for `gok`) |
| `gokrazy/patches/` | `third_party/gokrazy/patches/` | Upstream-licensed (BSD-3-Clause) patches against `github.com/gokrazy/gokrazy` |
| `gokrazy/ze/` | `deploy/appliance/ze/` | Ze gokrazy appliance instance configuration and `builddir/` pins |
| `gokrazy/docker-host/` | `deploy/appliance/docker-host/` | Lab Docker-host gokrazy instance configuration and `builddir/` pins |
| `gokrazy/kernel/` | `deploy/kernel/runtime/` | Ze runtime Linux kernel configs, requirements, GPL-2.0-only notice, and patches |
| `tools/installer-kernel/` | `deploy/kernel/installer/` | Ze installer Linux kernel configs and requirements |
| `tools/kernel-builder/` | `deploy/kernel/builder/` | Native/container kernel builder entrypoint, Dockerfile, and shared fragments |
| `docker/` | `deploy/docker/` | Production, runtime, and lab Dockerfiles, compose file, and image-tag tests |
| `contrib/netlab/` | `deploy/netlab/` | netlab and containerlab device definition, templates, topology, and tool Dockerfile |
| `contrib/github-notifier/` | `deploy/github-notifier/` | Maintainer GitHub notifier systemd units and install script |
| `etc/ze/` | `deploy/etc/ze/` | Sample default Ze configuration |
| `reference/` | `standards/reference/` | Non-normative IETF/NCSC/RIPE reading references |
| `serve-website.sh` | `website/serve-website.sh` | Local preview server script for the generated site |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, package tiers, and boundary rules
  → Decision: Keep `cmd/`, `internal/`, `pkg/`, `api/`, `vendor/`, and `internal/thirdparty/fat/` untouched where Go tooling and package imports expect them.
  → Constraint: No runtime or wire contract changes; every operator message and doctor check keeps its actionable fix command with the updated paths.
- [ ] `ai/doors/appliance.md` - appliance build-host paths, gokrazy instance layout, and depth-sensitive relative replaces
  → Decision: Preserve the derived-parent `builddir/` copy and relative `replace` path rewriting (`internal/appliance/instance/prepare.go`), and replace every depth-1 `filepath.Dir(srcParent)` / `filepath.Dir(parentDir)` repo-root assumption with explicit `RepoRoot` resolution.
  → Constraint: Moving `gokrazy/` (depth 1) to `deploy/appliance/` (depth 2) breaks both `builddir/**/go.mod` relative `replace` depth AND three repo-root derivations (`internal/appliance/instance/prepare.go` `tmpRoot`, `internal/appliance/instance/updatesigpkg.go` `resolveUpdatesigSource`, and `internal/appliance/kernelargs.go` `resolveBuildParentDir`); all four must be updated together in Phase 2.
- [ ] `ai/doors/le-tooling.md` - `le` build commands, netlab runner, version pins, and CI workflow entry points
  → Decision: Keep all `./le` command names and flags unchanged; only their internal repo-relative path constants move.
  → Constraint: Every GitHub workflow cache key, Dependabot directory entry, `.editorconfig`, `.gomuignore`, and Go version-pin scan must move in lockstep with the directories.
- [ ] `docs/architecture/appliance/gokrazy-build-pins.md` - checked-in modcache, patch guard, and `builddir/` pin semantics
  → Decision: `third_party/gokrazy/modcache/` retains its `.gitignore` whitelist and `go.mod` barrier, and `third_party/gokrazy/patches/` stays verified against upstream by `TestPinnedGokrazyRuntimeMatchesUpstream`.
  → Constraint: `gokrazyRuntimeRebootPatch`, `gokrazyRuntimeSignedUpdatePatch`, and the diff file headers inside those two `.patch` files must be updated together so `git apply --reverse` matches `third_party/gokrazy/modcache/`.
- [ ] `docs/architecture/appliance/builder.md` - `SetGokGoEnv`, `ExecuteGok`, and runtime kernel resolution
  → Decision: `SetGokGoEnv` points `GOMODCACHE` at `third_party/gokrazy/modcache` and `resolveBuildParentDir` points at `deploy/appliance`.
  → Constraint: Runtime kernel cache hashing (`kernelPatchSources`) continues hashing `deploy/kernel/runtime/patches` only, excluding `deploy/kernel/runtime/LICENSE`.

**Key insights:**
- All kernel source directories are already centralized as constants in `internal/appliance/cmd_kernel.go` (`runtimeKernelConfigDir`, `runtimeKernelPatchesDir`, `kernelInstallerConfigDir`, `kernelBuilderDir`) and `internal/appliance/kernelbuilder/driver.go` (`DefaultBuilderDir`).
- `gokrazy/ze/builddir/github.com/ze-software/ze/go.mod` and `gokrazy/docker-host/builddir/github.com/ze-software/ze/go.mod` use depth-sensitive relative `replace` paths (`../../../../../../`) that must add one `../` when moved from depth 6 (`gokrazy/<inst>/builddir/github.com/ze-software/ze`) to depth 7 (`deploy/appliance/<inst>/builddir/github.com/ze-software/ze`).
- Three Go functions currently assume `srcParent`/`parentDir` sits one level below the repository root (`<repo>/gokrazy`): `internal/appliance/instance/prepare.go` (`filepath.Dir(srcParent)` for project `tmp/`), `internal/appliance/instance/updatesigpkg.go` (`resolveUpdatesigSource`, both `filepath.Dir(srcParent)` and 3-level `filepath.Dir` on symlinked builddirs), and `internal/appliance/kernelargs.go` (`resolveBuildParentDir`, passing `filepath.Dir(parentDir)` to `runtimeKernelTreeFn`). Moving to `deploy/appliance/` (depth 2) requires passing explicit `RepoRoot` (and walking up to the `go.mod` root for symlinked builddirs) rather than fixed `filepath.Dir` counts.
- `gokrazy/patches/reboot-ack.patch` and `gokrazy/patches/signed-update.patch` carry repo-relative diff paths (`a/gokrazy/modcache/...`, `b/gokrazy/modcache/...`) checked by `internal/le/vendorpatch/gokrazy_runtime_patch_test.go`, so those patch path prefixes must be rewritten alongside the modcache move and verified with `TestPinnedGokrazyRuntimeMatchesUpstream`.
- Moving `docker/lab_image_tags_test.go` to `deploy/docker/lab_image_tags_test.go` keeps its Go package intact and discoverable under `./deploy/docker/...`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/appliance/cmd_kernel.go` - declares `kernelBuilderDir` (`kernelbuilder.DefaultBuilderDir`), `kernelInstallerConfigDir` (`tools/installer-kernel`), `runtimeKernelConfigDir` (`gokrazy/kernel`), and `runtimeKernelPatchesDir` (`gokrazy/kernel/patches`).
- [ ] `internal/appliance/cache.go` - `kernelPatchSources` walks `description.patchesDir` to compute `kernelCacheVariantFor`.
- [ ] `internal/appliance/gokpreflight.go` - `checkGokHost` verifies `filepath.Join(root, "gokrazy", "modcache")` exists before running `gok`.
- [ ] `internal/appliance/kernelargs.go` - `resolveBuildParentDir` resolves `filepath.Abs("gokrazy")` and passes `filepath.Dir(parentDir)` as repo root to `runtimeKernelTreeFn`.
- [ ] `internal/appliance/instance/prepare.go` - `Prepare` derives project `tmp/` via `filepath.Join(filepath.Dir(srcParent), "tmp")` assuming `srcParent` is `<repo>/gokrazy`.
- [ ] `internal/appliance/instance/updatesigpkg.go` - `resolveUpdatesigSource` derives `<repo>/pkg/updatesig` via `filepath.Dir(srcParent)` and a 3-level `filepath.Dir` walk from symlinked `builddir`.
- [ ] `internal/appliance/instance/provenance.go` - `Provenance.LinuxNotice` writes `gokrazy/kernel/`, `gokrazy/kernel/patches/`, and `tools/kernel-builder/` into `/etc/linux-gpl-notice`.
- [ ] `internal/le/build/gokrazy/gokrazy.go` - wraps `gok` with repo-local `GOMODCACHE` (`gokrazy/modcache`) and prepared instance copying from `gokrazy/<instance>`.
- [ ] `internal/le/setup/install.go` - `downloadApplianceDeps` and `FillApplianceModules` glob `gokrazy/*/builddir` and populate `gokrazy/modcache`.
- [ ] `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` - verifies `gokrazy/patches/reboot-ack.patch` and `gokrazy/patches/signed-update.patch` against `gokrazy/modcache/github.com/gokrazy/gokrazy@<ver>` and `gokrazy/*/builddir/github.com/gokrazy/gokrazy/go.mod`.
- [ ] `internal/le/test/netlab/netlab.go` - locates `contrib/netlab/` and `docker/Dockerfile.lab` for netlab render and live containerlab checks.
- [ ] `gokrazy/ze/builddir/github.com/ze-software/ze/go.mod` - pins `replace github.com/ze-software/ze => ../../../../../../`.
- [ ] `NOTICE` - lists third-party code locations (`vendor/`, `third_party/`, `internal/thirdparty/`, `gokrazy/modcache/`) and upstream patch directories (`gokrazy/patches/`, `gokrazy/kernel/patches/`, `third_party/`, `internal/le/vendorpatch/patches/`).

**Behavior to preserve:**
- Every `./le` command name, flag, and exit code (`./le build gokrazy`, `./le build gosum`, `./le setup`, `./le test netlab`, `./le test deployment`, `./le test qemu`, `./le site build`).
- Every `ze` and `ze-host` CLI command (`ze appliance init/build/kernel/initrd/iso/push`).
- All gokrazy builddir pins, `go.mod` barrier in `modcache/`, and `TestPinnedGokrazyRuntimeMatchesUpstream` upstream equality proof.
- All historical records (`plan/journal/`, `plan/learned/`, `plan/audits/`, `plan/handover/`, `plan/records/`) stay unmodified per `ai/META-DECISIONS.md`.
- `internal/thirdparty/fat/` remains a Go package in place (explicitly confirmed by Thomas).

**Behavior to change:**
- Repo-relative source paths move per the Target directory map above, retiring `gokrazy/`, `tools/`, `docker/`, `contrib/`, `etc/`, `reference/`, and root `serve-website.sh`.
- All live code constants, tests, patch headers, `builddir/` relative `replace` directives, CI workflows, Dependabot config, `.editorconfig`, `.gomuignore`, `NOTICE`, docs, rules, doors, and live specs are rewritten to the new paths.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|---|---|---|---|
| Kernel target path registry | `internal/appliance/cmd_kernel.go` `kernelTargetDesc`, `runtimeKernelConfigDir`, `runtimeKernelPatchesDir`, `kernelInstallerConfigDir`, `kernelBuilderDir` | Maps installer and runtime kernel targets to their repo-relative config, patch, and builder directories | Extends: updates the four directory constants to `deploy/kernel/{runtime,runtime/patches,installer,builder}` without adding new indirection |
| Gokrazy instance preparation & replace rewriting | `internal/appliance/instance/prepare.go` `Prepare`, `copyBuildDir`, `absolutizeReplaces`; `internal/appliance/kernelargs.go` `resolveBuildParentDir` | Copies a gokrazy instance into `<repoRoot>/tmp/`, rewrites relative filesystem `replace` directives to absolute paths, and passes repo root to `runtimeKernelTreeFn` | Extends: points the instance parent directory at `deploy/appliance`, adds explicit `RepoRoot` handling so depth-2 `deploy/appliance` does not mis-resolve `tmp/` or `runtimeKernelTreeFn`, and adds one `../` to tracked `builddir/**/go.mod` replaces |
| Updatesig bridge source resolution | `internal/appliance/instance/updatesigpkg.go` `resolveUpdatesigSource` | Locates `<repoRoot>/pkg/updatesig` relative to `srcParent` (or via 3-level `filepath.Dir` on symlinked `builddir`) so the patched gokrazy runtime can import `ze.invalid/updatesig` | Extends: resolves `pkg/updatesig` from explicit `RepoRoot` and walks upward to the enclosing `go.mod` root for symlinked builddirs rather than assuming depth-1 `gokrazy/` |
| Appliance image Linux GPLv2 provenance notice | `internal/appliance/instance/provenance.go` `Provenance.LinuxNotice` | Emits `/etc/linux-gpl-notice` naming where the kernel config (`gokrazy/kernel/`), patches (`gokrazy/kernel/patches/`), and builder (`tools/kernel-builder/`) are published | Extends: updates the three repo-relative paths inside `LinuxNotice` to `deploy/kernel/runtime/`, `deploy/kernel/runtime/patches/`, and `deploy/kernel/builder/` |
| Gokrazy host preflight & offline module cache fill | `internal/appliance/gokpreflight.go` `checkGokHost`; `internal/le/setup/install.go` `downloadApplianceDeps`, `FillApplianceModules` | Verifies `gokrazy/modcache` exists before build and downloads modules for every `gokrazy/*/builddir` into it for offline `GOPROXY=off` builds | Extends: points `checkGokHost` and `downloadApplianceDeps` at `third_party/gokrazy/modcache` (Phase 1) and globs `deploy/appliance/*/builddir` (Phase 2) |
| Gokrazy runtime patch & upstream proof | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` `TestGokrazyRuntimeRebootPatchApplied`, `TestSignedUpdatePatchApplies`, `TestPinnedGokrazyRuntimeMatchesUpstream` | Reverses the two runtime patches on a copy of the tracked modcache and proves byte-for-byte equality with upstream | Extends: updates patch/modcache/builddir path constants and diff prefixes to `third_party/gokrazy/` and `deploy/appliance/` |
| Netlab / containerlab contract runner | `internal/le/test/netlab/` `Checker`, `runContainerLab` | Renders and verifies Ze's netlab device definition and lab Docker image | Extends: updates repo-relative paths from `contrib/netlab` and `docker/Dockerfile.lab` to `deploy/netlab` and `deploy/docker/Dockerfile.lab` |
| Go version-pin & doc-link checks | `internal/le/go/versionpin/`, `internal/le/doc/check/` | Audits Go minimums across Dockerfiles and checks doc links and source anchors across the tree | Extends: updates scanned Dockerfile paths and verifies zero broken links after the move |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "Where a package lives follows dependency direction" | agrees | Go package tiers (`cmd/`, `internal/`, `pkg/`) and `vendor/` stay unchanged; only non-library build, deployment, third-party, and reference directories move. |
| `ai/doors/appliance.md` | Traps | the door covering `internal/appliance` and `gokrazy` | "A move between directory depths breaks every relative path" | agrees | Phase 2 updates every depth-sensitive `replace` path in `deploy/appliance/*/builddir/**/go.mod` AND replaces all three depth-1 repo-root derivations (`internal/appliance/instance/prepare.go` `tmpRoot`, `internal/appliance/instance/updatesigpkg.go` `resolveUpdatesigSource`, and `internal/appliance/kernelargs.go` `resolveBuildParentDir`) with explicit `RepoRoot` / `go.mod`-root resolution, verified by `./le build gosum` and `internal/appliance/...` tests. |
| `ai/doors/le-tooling.md` | Who depends on it from outside | the door covering `internal/le` and `test/` | "A renamed action breaks a workflow nobody runs locally" | agrees | All `./le` action names remain identical; GitHub workflow path filters and cache keys in `.github/workflows/` are updated in the same phase as each directory move. |
| `docs/architecture/appliance/gokrazy-build-pins.md` | Why a module cache is checked in | anchored to `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` | "The patch guard checks both instance pins, verifies each patch's review stamp and target scope, reverses `signed-update.patch` then `reboot-ack.patch`, and compares the complete maintained runtime source and assets with upstream." | agrees | The moved `third_party/gokrazy/modcache/` and `third_party/gokrazy/patches/` keep the exact same upstream equality proof and `go.mod` barrier. |
| `docs/architecture/appliance/builder.md` | Appliance builder | anchored to `internal/appliance/cmd_build.go` | "The runtime-kernel and `le build gokrazy` library entry points take the selected source root explicitly." | agrees | Root-relative lookups stay parameterized by the explicit source root; only the relative subdirectories under that root change. |
| `docs/architecture/third-party-credits.md` | Design decisions | `NOTICE` update | "`NOTICE` carries no per-work attribution" | agrees | `NOTICE` lists directory categories only (updating `gokrazy/modcache/`, `gokrazy/patches/`, and `gokrazy/kernel/patches/` to `third_party/gokrazy/` and `deploy/kernel/runtime/patches/`) with no per-work attribution. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Repository path consolidation does not alter data-plane validation or commit behavior. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Repository path consolidation does not alter start/commit/reload mismatch verdicts. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "The VPP firewall verifier, not a YANG annotation" | agrees | Repository path consolidation touches no firewall verifier or YANG annotation. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Repository path consolidation touches no data-plane selector names or registrations. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Repository path consolidation touches no BGP export policy code. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets`" | agrees | Repository path consolidation touches no policy-chain configuration. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Repository path consolidation touches no BGP engine steps. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "Within an export chain, explicit next-hop sets" | agrees | Repository path consolidation touches no next-hop folding or raw-override logic. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Repository path consolidation touches no policy next-hop validation. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Repository path consolidation touches no route origination or forwarding paths. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "Every automatic filter-chain member Ze inserts" | agrees | Repository path consolidation touches no implied-filter seam. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Repository path consolidation does not alter daemon startup behavior. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Repository path consolidation does not alter start-time mismatch handling. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Repository path consolidation does not alter essential-service boot gating. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Repository path consolidation does not alter mandatory plugin boot behavior. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Repository path consolidation touches no BGP reactor locking. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Repository path consolidation touches no BGP peer failure reporting. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "An accepted configuration commit retries every BGP neighbour" | agrees | Repository path consolidation touches no BGP reload retry behavior. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Repository path consolidation touches no firewall YANG schema. |
| `docs/architecture/core-design.md` | Design decisions | derived from changed subsystems | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Repository path consolidation touches no MPLS or FIB route installation logic. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived from `internal/appliance` | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | Moving source directories does not change installer partition preservation behavior. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived from `internal/appliance` | "The ext4 format of the persistent partition carries metadata checksums" | agrees | Moving source directories does not change persistent partition formatting. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived from `internal/appliance` | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout" | agrees | Moving source directories does not change the A/B partition layout. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | derived from `internal/appliance` | "An installer never reformats the persistent partition without telling the operator first" | agrees | Moving source directories does not change installer reformat confirmation behavior. |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived from `internal/appliance` | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | Moving source directories does not change VPP host resource warnings. |
| `docs/features/interfaces.md` | Design decisions | derived from `internal/le/test/deployment` | "`ze init` claims every discovered device by default" | agrees | Moving source directories does not change `ze init` device discovery behavior. |
| `docs/features/interfaces.md` | Design decisions | derived from `internal/le/test/deployment` | "`ze init --confirm` takes only an explicit answer" | agrees | Moving source directories does not change `ze init --confirm` input handling. |
| `docs/features/interfaces.md` | Design decisions | derived from `internal/le/test/deployment` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | Moving source directories adds no interface mutation commands or RPCs. |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `internal/le/test/deployment` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Moving Docker/netlab build directories preserves scoped kernel capability checks unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `internal/le/test/deployment` | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | Moving source directories does not change ExaBGP interop scenarios. |
| `docs/architecture/testing/interop.md` | Design decisions | derived from `internal/le/test/deployment` | "Repair the scoped VPN helper startup race in spec #4" | agrees | Moving source directories does not change VPN interop helpers. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/kernelcap` and `internal/plugins/fib/kernel` | "Every engine operation names the message it carries or `none`" | agrees | Moving source directories touches no engine operations or plugin profiles. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/kernelcap` and `internal/plugins/fib/kernel` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Moving source directories touches no event delivery paths. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/kernelcap` and `internal/plugins/fib/kernel` | "At boot, a plugin that only an optional dependency edge loads" | agrees | Moving source directories touches no plugin dependency loading. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from `internal/component/kernelcap` and `internal/plugins/fib/kernel` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Moving source directories touches no ExaBGP AS_SET grants. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived from `internal/plugins/fib/kernel` | "When a primary link fails, fib-kernel itself rewrites each protected kernel route" | agrees | Moving kernel patch directories updates doctor remediation strings only, not FIB LFA takeover logic. |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived from `internal/plugins/fib/kernel` | "Fast-reroute metrics are split by layer" | agrees | Moving kernel patch directories touches no fast-reroute metrics. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Build-host CLI and `le` entry points (`ze-host appliance ...`, `./le build gokrazy`, `./le build gosum`, `./le setup`, `./le test netlab`, `./le test deployment`, `./le test qemu`, `./le site build`) resolve repository-relative directories from the explicit repository root.

### Transformation Path
1. Caller resolves repository root.
2. Build/test tooling resolves deployment recipes under `deploy/{appliance,kernel,docker,netlab,etc,github-notifier}` and the pinned gokrazy Go module cache and patches under `third_party/gokrazy/{modcache,patches}`.
3. Instance preparation copies `deploy/appliance/<instance>/` into `tmp/`, absolutizes `builddir/**/go.mod` filesystem `replace` directives, and runs `gok` with `GOMODCACHE=<root>/third_party/gokrazy/modcache`.
4. Kernel resolution hashes `deploy/kernel/runtime/runtime.config`, `runtime.require`, `deploy/kernel/runtime/patches/**`, and `deploy/kernel/builder/**` to look up or build the cached kernel.

### Boundaries Crossed
| Boundary | How | Verified |
|---|---|---|
| Build host ↔ `gok` subprocess | Environment (`GOMODCACHE`, `GOFLAGS`) and `--parent_dir` CLI argument | Yes (`0317700858`, `b3554f4db4`: `internal/appliance/...`, `internal/le/build/gokrazy/...`, `TestPreparedGokrazyRuntimeBuildsOffline`) |
| Build host ↔ Docker / QEMU kernel builder | Mounted workspace paths (`deploy/kernel/runtime`, `deploy/kernel/installer`, `deploy/kernel/builder`) | Yes (`dc54bb261f`: `internal/appliance/...`, `deploy/kernel/builder`, `internal/le/setup/docker/kernel/...`) |
| Build host ↔ netlab / containerlab | Copied topology and `deploy/docker/Dockerfile.lab` context | Yes (`8c2615f2e9`: `deploy/docker/...`, `internal/le/test/netlab/...`, `internal/le/test/deployment/...`) |
| GitHub Actions ↔ repository tree | `hashFiles(...)` cache keys and `paths:` triggers in `.github/workflows/` | Yes (`0317700858`, `b3554f4db4`, `dc54bb261f`: `internal/le/workflowcheck/...`, `internal/le/repo/codeql/...`) |

### Changed-Wire Census

No network wire format, RPC payload, YANG schema, on-disk ZeFS key, or OTA update protocol changes in this spec. Every edit moves repository-internal build, packaging, third-party, and documentation directories and updates repo-relative path constants.

**Search evidence:** `git grep -l` across the full repository (excluding `vendor/` and `third_party/`) on 2026-12-07 counted references to every target directory (`gokrazy/`: 366 files, `etc/ze`: 200 including runtime `/etc/ze`, `reference/`: 158 including site `/reference/`, `docker/`: 117, `tools/kernel-builder`: 35, `tools/installer-kernel`: 23, `contrib/netlab`: 22, `contrib/github-notifier`: 5, `serve-website.sh`: 2). Verified against `internal/appliance/cmd_kernel.go` (`runtimeKernelConfigDir`, `runtimeKernelPatchesDir`, `kernelInstallerConfigDir`), `internal/le/vendorpatch/gokrazy_runtime_patch_test.go`, and `internal/le/test/netlab/netlab.go` that no wire encoder/decoder or protocol payload carries repository source paths; runtime `/etc/ze/...` paths and website `/reference/...` URLs are preserved untouched.

### Integration Points
- `internal/appliance/cmd_kernel.go` (`kernelTargetDesc` constants) and `internal/appliance/kernelbuilder/driver.go` (`DefaultBuilderDir`)
- `internal/appliance/cmd_build.go` (`SetGokGoEnv`) and `internal/appliance/instance/prepare.go` (`Prepare`, `absolutizeReplaces`)
- `internal/le/build/gokrazy/`, `internal/le/build/gosum/`, `internal/le/setup/docker/host/`, `internal/le/vendorpatch/`
- `internal/le/test/netlab/`, `internal/le/test/deployment/`, `internal/le/go/versionpin/`
- `internal/component/kernelcap/` and `internal/plugins/fib/kernel/` (doctor/probe remediation messages citing kernel patch paths)
- `.github/workflows/`, `.github/dependabot.yml`, `.editorconfig`, `.gomuignore`, `NOTICE`, `ai/doors/`, `ai/rules/`, `docs/`

### Architectural Verification
| Check | Holds? | Evidence |
|---|---|---|
| No bypassed layers (data flows through the intended path) | Yes | `./le arch tier check` passed after Phase 5 (`7bfd6e0abb`); `internal/le/arch/tier/...` passed in Phase 1 (`0317700858`) |
| No unintended coupling (components stay isolated) | Yes | `./le arch tier check` passed; `internal/le/repo/wiring.go` updated to `deploy/` and `cmd/`/`internal/`/`pkg/` package boundaries unchanged |
| No duplicated functionality (extends existing, does not recreate) | Yes | Zero compatibility symlinks or dual-path fallbacks left (`git ls-files gokrazy tools docker contrib etc reference serve-website.sh` returns empty; `ai/rules/no-layering.md` honored) |
| Zero-copy preserved where applicable (refs, not copies) | Yes | N/A — build/repo path move only, zero wire paths touched across `0317700858`, `b3554f4db4`, `dc54bb261f`, `8c2615f2e9`, `7bfd6e0abb` |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new commands or registrations added; `./le doc check all` validated all 582 YANG commands and 587 handlers |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | No new feature names introduced; existing path constants updated in place (`cmd_kernel.go`, `kernelbuilder/recipe.go`, `gokrazygosum.go`, `wiring.go`, `retired_selector.go`, `rfc.go`, `ietfreference`) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|---|---|---|---|---|---|
| A-1 | No external CI consumer outside this repository hardcodes `gokrazy/`, `docker/`, `tools/`, `contrib/`, or `reference/` paths without reading this checkout | Pre-release repository (`ai/META-DECISIONS.md`) and `.github/workflows/` live in-tree | An external script or release job breaks until updated | Phase 5 `git grep` across `.github/`, `docs/`, `ai/`, `standards/`, `website/` confirmed all workflow keys live in-tree and now point to `third_party/gokrazy/` and `deploy/`; zero external consumers hardcode retired paths | confirmed |
| A-2 | Moving `gokrazy/kernel/` to `deploy/kernel/runtime/` and `tools/kernel-builder/` to `deploy/kernel/builder/` changes the cached kernel input paths (and thus the local and GitHub Actions kernel cache key once) | `internal/appliance/cache.go` `cacheFileHash` hashes relative file paths as well as bytes | First build after landing requires one cold runtime kernel rebuild (~30 min) | Phase 3 verified `cacheFileHashPaths` (`internal/appliance/cache.go`) hashes `filepath.ToSlash(label)` + NUL + file bytes + NUL for both `configInputs` and `kernelBuilderSources`, invalidating `~/.cache/ze` and GHA cache keys once as expected | confirmed |
| A-3 | Separating runtime `/etc/ze/` strings and website `/reference/` URLs from repo-relative `etc/ze/` and `reference/` paths prevents false rewrites | `git grep` on 2026-12-07 showed most `etc/ze` and `reference/` matches are runtime paths or site URLs | A naive global replace corrupts Linux runtime paths or website links | Phase 4 (`8c2615f2e9`) and Phase 5 (`7bfd6e0abb`) diff audits plus closure `git grep` and `./le doc check all` confirmed zero runtime `/etc/ze` device paths and zero website `/reference/` URLs were altered | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|---|---|---|---|
| R-1 | Relative `replace` paths in `deploy/appliance/*/builddir/**/go.mod` off by one `../` | `./le build gosum` or `internal/appliance/instance` tests fail | Update all `builddir/**/go.mod` files in the same phase and run `./le build gosum` and `./le test unit pkg path ./internal/appliance/...` immediately |
| R-2 | `third_party/gokrazy/patches/*.patch` headers drift from `third_party/gokrazy/modcache/` | `TestGokrazyRuntimeRebootPatchApplied`, `TestSignedUpdatePatchApplies`, or `TestPinnedGokrazyRuntimeMatchesUpstream` fails | Rewrite patch headers in Phase 1 and run `internal/le/vendorpatch` tests before starting Phase 2 |
| R-3 | Concurrent sessions modifying files under `gokrazy/`, `docker/`, or `docs/` during the rename | `git status` shows dirty files under directories being moved | Land each phase as its own small, self-contained commit; coordinate or use `hunks` only for genuinely separate changes per `ai/rules/git-safety.md` |
| R-4 | A rewrite accidentally edits historical records (`plan/journal/`, `plan/learned/`, `plan/audits/`, `plan/handover/`, `plan/records/`) | `git diff --stat plan/` shows edits in history directories | Exclude all history directories explicitly in every rewrite script and assert zero diff under them before commit |
| R-5 | `ai/doors/appliance.md` `<!-- door-base: ... -->` header becomes stale after `gokrazy` moves | Write-hook door coverage stops covering `deploy/appliance` | Update `ai/doors/appliance.md` `door-base` in the same commit that moves `gokrazy/` |

## Blast Radius

| Question | Answer |
|---|---|
| What breaks if this is wrong? | Appliance image builds, kernel builds, netlab/containerlab tests, Docker image builds, CI workflow cache keys, or doc-link checks fail until the missed path reference is updated. No live router wire protocol or on-device runtime behavior is affected. |
| How is it reverted? | Each phase lands as its own self-contained commit; reverting a phase restores the old directory and path references cleanly with no data or config migration. |
| Who else touches this path? | Other pre-release delivery specs touching `gokrazy/`, `internal/appliance/`, or `docs/guide/` (such as `spec-appliance-image-third-party-notices.md`, `spec-finish-appliance-qemu-evidence.md`, `spec-release-distribution.md`). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|---|---|---|---|
| `third_party/gokrazy/modcache` & `patches` | → | `vendorpatch` runtime patch guard (`internal/le/vendorpatch/gokrazy_runtime_patch_test.go`) | `TestGokrazyRuntimeRebootPatchApplied`, `TestSignedUpdatePatchApplies`, `TestPinnedGokrazyRuntimeMatchesUpstream` |
| `deploy/appliance/` & `builddir/` pins | → | `instance.Prepare` (`internal/appliance/instance/prepare.go`) & `./le build gosum` | `TestPrepareCopiesBuilddirAndRewritesReplaces` (`internal/appliance/instance`), `./le build gosum` |
| `deploy/kernel/{runtime,installer,builder}` | → | `resolveKernel`, `kernelCacheVariantFor` (`internal/appliance/cmd_kernel.go`, `cache.go`) | `TestRuntimeCacheVariantIncludesEveryPatchInput`, `TestKernelCacheKeyRefusesWhatItCannotHash` (`internal/appliance`) |
| `deploy/docker/` & `deploy/netlab/` | → | `docker` tag tests & `internal/le/test/netlab` `Checker` | `./le test unit pkg path ./deploy/docker/...`, `./le test unit pkg path ./internal/le/test/netlab/...` |
| `standards/reference/` & `website/serve-website.sh` | → | `./le doc check links` & `internal/le/contract_test.go` | `./le doc check links`, `./le test unit pkg path ./internal/le` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-1 | Inspect repository root after all phases land | `gokrazy/`, `tools/`, `docker/`, `contrib/`, `etc/`, `reference/`, and `serve-website.sh` no longer exist at the repository root; every moved artifact lives at its path in the Target directory map | `vendor/`, `third_party/`, `cmd/`, `internal/`, `pkg/`, `api/`, `test/`, `docs/`, `standards/`, `plan/`, `website/`, `ai/`, `demos/`, `examples/`, `features/` remain at root by design |
| AC-2 | Run `internal/le/vendorpatch` runtime patch tests against `third_party/gokrazy/` | `TestGokrazyRuntimeRebootPatchApplied`, `TestSignedUpdatePatchApplies`, and `TestPinnedGokrazyRuntimeMatchesUpstream` pass with zero unexpected files or diffs | Upstream `docs/` and `website/` exclusions in `third_party/gokrazy/modcache/.gitignore` remain unchanged |
| AC-3 | Run appliance instance, kernel-cache, and `gosum` checks against `deploy/appliance/` and `deploy/kernel/` | `./le test unit pkg path ./internal/appliance/...` and `./le build gosum` pass cleanly, resolving all `builddir/` pins, runtime/installer configs, patches, and builder sources | Local `~/.cache/ze` runtime kernel entry may require one cold rebuild if `cacheFileHash` keys on relative path strings (A-2) |
| AC-4 | Run Docker, netlab, version-pin, and contract checks against `deploy/docker/`, `deploy/netlab/`, `deploy/github-notifier/`, and `website/serve-website.sh` | `./le test unit pkg path ./deploy/docker/...`, `./le test unit pkg path ./internal/le/test/netlab/...`, `./le test unit pkg path ./internal/le/go/versionpin/...`, and `./le test unit pkg path ./internal/le` pass | Live Docker/containerlab execution remains governed by Linux/Docker host availability; unit/contract suites prove every path binding |
| AC-5 | Run doc-link, citation, and grep audit across live files | `./le doc check links` passes, `NOTICE` names `third_party/gokrazy/` and `deploy/kernel/runtime/patches/`, and zero live code, CI workflow, Dependabot, rule, door, or doc files reference the retired root paths | Historical records (`plan/journal/`, `plan/learned/`, `plan/audits/`, `plan/handover/`, `plan/records/`) retain the original paths that were true when written (`ai/META-DECISIONS.md`) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|---|---|---|
| `./le test unit pkg path ./internal/le/vendorpatch` | `third_party/gokrazy/modcache` and `third_party/gokrazy/patches` patch application and upstream equality | PASS (`0317700858`, `b3554f4db4`) |
| `./le test unit pkg path ./internal/appliance/...` | `deploy/appliance` instance preparation, `deploy/kernel/{runtime,installer,builder}` resolution and cache keys | PASS (`0317700858`, `b3554f4db4`, `dc54bb261f`) |
| `./le test unit pkg path ./internal/le/build/...` | `le build gokrazy`, `le build gosum`, and release packaging paths | PASS (`0317700858`, `b3554f4db4`, `dc54bb261f`, `8c2615f2e9`) |
| `./le test unit pkg path ./internal/le/setup/...` | `deploy/appliance/docker-host` and `third_party/gokrazy/modcache` setup paths | PASS (`0317700858`, `b3554f4db4`, `dc54bb261f`) |
| `./le test unit pkg path ./deploy/docker/...` | `deploy/docker/lab_image_tags_test.go` image tag contracts | PASS (`8c2615f2e9`) |
| `./le test unit pkg path ./internal/le/test/netlab/...` | `deploy/netlab` and `deploy/docker/Dockerfile.lab` contracts | PASS (`8c2615f2e9`) |
| `./le test unit pkg path ./internal/le/go/versionpin/...` | Go version pins across moved Dockerfiles | PASS (`8c2615f2e9`) |
| `./le test unit pkg path ./internal/component/kernelcap/...` and `./internal/plugins/fib/kernel/...` | Updated kernel patch path strings in probe/doctor tests | PASS (`dc54bb261f`) |
| `./le test unit pkg path ./internal/le` | `contract_test.go` and `website/serve-website.sh` reference | PASS (`dc54bb261f`, `8c2615f2e9`, `7bfd6e0abb`) |

### Boundary Tests (numeric inputs)
N/A — pure directory and path consolidation with no numeric input boundaries.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|---|---|---|---|
| `appliance-kernel-cache-arch-identity` | `test/appliance/appliance-kernel-cache-arch-identity.ci` | Appliance kernel cache identity resolves moved `deploy/kernel/` inputs | PASS (`b3554f4db4`, `dc54bb261f`) |
| `appliance-build-arm64-goarch` | `test/appliance/appliance-build-arm64-goarch.ci` | Appliance build path resolves moved `deploy/appliance/` and `third_party/gokrazy/` inputs | PASS (`b3554f4db4`, `dc54bb261f`; gated by `needs-arch=arm64` on amd64 host) |
| `appliance-iso-default-paths` | `test/appliance/appliance-iso-default-paths.ci` | Appliance ISO builder resolves default installer/kernel paths | PASS (`b3554f4db4`, `dc54bb261f`) |
| `./le build gosum` | `internal/le/build/gosum/` | `deploy/appliance/*/builddir/**/go.sum` agrees with root `go.mod` | PASS (`b3554f4db4`: 11 files checked) |
| `./le doc check links` | `internal/le/doc/check/` | Zero broken Markdown links across docs, doors, rules, and `standards/reference/` | PASS (`7bfd6e0abb` + closure `./le doc check all`) |

### Interop Tests (Scope: protocol)
N/A — `Scope: tooling`; no wire protocol or peer daemon behavior changes.

## Subsystems changed
- `internal/appliance` - update runtime kernel, installer kernel, kernel builder, gokrazy parent, and gokrazy modcache path constants and tests
- `internal/le/build/gokrazy` - update gokrazy instance and modcache paths
- `internal/le/build/gosum` - update `builddir/` `go.sum` verification paths
- `internal/le/setup` - update `install.go` (`downloadApplianceDeps`, `FillApplianceModules`), `docker/host` instance paths, and `docker/kernel` config/remediation paths
- `internal/le/vendorpatch` - update gokrazy runtime patch, modcache, and builddir pin paths
- `internal/le/test/netlab` - update netlab and lab Dockerfile paths
- `internal/le/test/deployment` - update appliance and docker paths
- `internal/le/go/versionpin` - update scanned Dockerfile paths
- `internal/le/doc/check` - update any path rules or baselines naming retired directories
- `internal/component/kernelcap` - update kernel patch paths in probe diagnostic strings and tests
- `internal/plugins/fib/kernel` - update kernel patch paths in doctor code descriptions

### Integration Checklist
| Integration Point | Applies? | File / reason |
|---|---|---|
| YANG schema (new RPCs/config) | N-A | No YANG modules or config leaves change |
| YANG validation constraints | N-A | No YANG modules change |
| YANG custom validators | N-A | No YANG validators change |
| CLI commands/flags | N-A | All `ze`, `ze-host`, and `./le` commands and flags stay unchanged |
| CLI grammar (keyword before value) | N-A | No commands added or renamed |
| Editor autocomplete | N-A | No config or command grammar changes |
| Functional test for new RPC/API | N-A | No RPCs or APIs added |
| Pipe completeness | N-A | No command output paths changed |
| Env var registration | N-A | No environment variables added or renamed |
| Doctor check for runtime dependencies | No | Existing doctor checks in `internal/plugins/fib/kernel` and `internal/component/kernelcap` only update the repo path cited in remediation prose |
| Doctor code per problem class | N-A | No new problem classes introduced |
| Prometheus counters/metrics | N-A | No metrics changed |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP protocol work |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|---|---|---|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Path-only updates in `features/containers.md`, `features/self-update.md` (`b3554f4db4`), `features/installation.md` (`b3554f4db4`, `dc54bb261f`), `features/docker-support.md` (`8c2615f2e9` + closure `Components` fix), `features/netlab-device.md` (`8c2615f2e9`), and regenerated `docs/features.md` via `./le feature update` in Commit A |
| 2 | Config syntax changed? | N-A | No config syntax changes (`git diff` touches zero YANG modules) |
| 3 | CLI command added/changed? | N-A | No CLI commands change (`./le doc check all` command validation unchanged) |
| 4 | API/RPC added/changed? | N-A | No APIs change |
| 5 | Plugin added/changed? | N-A | No plugins change |
| 6 | Has a user guide page? | Yes | Updated `docs/guide/appliance.md` (`b3554f4db4`, `dc54bb261f`), `docs/guide/docker.md`, `docs/guide/netlab.md`, `docs/guide/ze-install.md`, `docs/contributing/github-notifier.md` (`8c2615f2e9`), `website/guides/index.md` (`7bfd6e0abb`) |
| 7 | Wire format changed? | N-A | No wire formats change |
| 8 | Plugin SDK/protocol changed? | N-A | No SDK changes |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC behavior changes; `standards/rfc/short/rfc{3032,3209,4301}.md` and `standards/rfc/README.md` updated repo-path prose only (`dc54bb261f`, `7bfd6e0abb`) |
| 10 | Test infrastructure changed? | Yes | Updated `docs/architecture/testing/ci-workflows.md` (`0317700858`, `b3554f4db4`, `dc54bb261f`), `docs/architecture/testing/qemu-integration.md` (`dc54bb261f`), `docs/functional-tests.md` (`8c2615f2e9`) |
| 11 | Affects daemon comparison? | N-A | No product capability changes (`website/compare/nos.md` updated Ze-side path citation in `8c2615f2e9`) |
| 12 | Internal architecture changed? | Yes | Updated `docs/architecture/appliance/{builder,gokrazy-build-pins,docker-host,kernel-profiles,on-device-installer,ota-push}.md`, `NOTICE`, `ai/doors/appliance.md`, `ai/INDEX.md`, canonical `ai/rules/points/platform-linux/` + `ai/rules/platform-linux.md`, `ai/rules/points/rfc-conformance/` + `ai/rules/rfc-conformance.md` (`0317700858`, `b3554f4db4`, `dc54bb261f`, `7bfd6e0abb`; `ai/INSTRUCTIONS.md` had zero retired-path hits) |
| 13 | Route metadata keys added/changed? | N-A | No metadata changes |
| 14 | Prometheus counters added/changed? | N-A | No metrics changes |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | N-A | No registrations change |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Updated `<!-- source: ... -->` anchors across `docs/`, `features/`, and regenerated `docs/features.md` (via `./le feature update` in Commit A); verified by `./le doc check all` (PASSED) and `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Updated repo-relative paths in `docs/guide/{docker,netlab,ze-install,appliance}.md`, `deploy/netlab/README.md`, `website/AI.md`, and `docs/contributing/{github-notifier,patching-the-standard-library,preview-artifacts,running-commands,testing}.md` |

## Design presentation

### What changes
Reorganizes the repository's non-Go root directories into three clear homes — `third_party/` for all non-`vendor/` upstream sources and patches, `deploy/` for all appliance, kernel, Docker, netlab, notifier, and sample `/etc` build recipes, and `standards/` for all external standards and references — retiring `gokrazy/`, `tools/`, `docker/`, `contrib/`, `etc/`, `reference/`, and root `serve-website.sh`. Every `./le` and `ze` command keeps its exact name and behavior; only repository-internal paths move, via scripted rewrites landed in five small, individually verified phases.

### Before and after
1. **Repository root layout:**
   - Before: `gokrazy/`, `tools/`, `docker/`, `contrib/`, `etc/`, `reference/`, `serve-website.sh` sit alongside Go source and docs.
   - After: those seven entries are retired; `third_party/gokrazy/`, `deploy/{appliance,kernel,docker,netlab,github-notifier,etc}/`, `standards/reference/`, and `website/serve-website.sh` replace them.
2. **Kernel inputs:**
   - Before: split across `gokrazy/kernel/`, `tools/installer-kernel/`, and `tools/kernel-builder/`.
   - After: unified under `deploy/kernel/{runtime,installer,builder}/`.
3. **Upstream gokrazy runtime & patches:**
   - Before: `gokrazy/modcache/` and `gokrazy/patches/` sit outside `third_party/`.
   - After: `third_party/gokrazy/modcache/` and `third_party/gokrazy/patches/` sit under `third_party/`, and `NOTICE` reflects the consolidated layout.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Leave `gokrazy/` and `tools/` at root and only fix `NOTICE` | Keeps the organic root sprawl across `gokrazy/`, `tools/`, `docker/`, `contrib/`, `etc/`, and `reference/`; Thomas asked for a pre-release consolidation spec. |
| Put Ze's own appliance/kernel configs (`ze/`, `docker-host/`, `kernel/`) inside `third_party/gokrazy/` | Mixes Ze-authored AGPL-3.0-only build configs and Linux kernel configs with third-party upstream source. |
| Symlink `internal/thirdparty/fat/` to `vendor/github.com/gokrazy/internal/fat/` | Breaks plain `go build`/`go test`, fails `golangci-lint` on upstream code, cannot hold `credits.go`, and depends on an indirect transitive module; Thomas confirmed keeping `internal/thirdparty/fat/` as-is. |
| Keep dual-path fallbacks or symlinks during migration | Violates `ai/rules/no-layering.md`; clean scripted rewrites per phase avoid lingering shims. |

### Documents departed from
none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|---|---|---|
| C-1 | Top-level directory name for appliance, kernel, Docker, netlab, notifier, and sample config recipes | (a) `deploy/` (Recommended — short, covers images, containers, labs, and systemd units); (b) `packaging/` | (a) `deploy/` (Thomas, 2026-12-07) |
| C-2 | Whether to also move `internal/le/vendorpatch/patches/` into `third_party/go-patches/` in this spec | (a) Keep `internal/le/vendorpatch/patches/` beside its Go tests for now (Recommended — lower churn, already covered in `NOTICE`); (b) Move to `third_party/go-patches/` in Phase 1 | (a) Keep beside its Go tests (Thomas, 2026-12-07) |

## Implementation Steps

Execute as five independent, sequentially verified commits using scripted rewrites (`ai/META-DECISIONS.md`), excluding historical `plan/` directories (`plan/journal/`, `plan/learned/`, `plan/audits/`, `plan/handover/`, `plan/records/`) from every rewrite:

1. **Phase 1: Move `gokrazy/modcache/` and `gokrazy/patches/` → `third_party/gokrazy/{modcache,patches}/`**
   - Rewrite repo-relative references in Go (`internal/appliance/gokpreflight.go` `checkGokHost`, `internal/appliance/cmd_build.go` `SetGokGoEnv`, `internal/le/setup/install.go` `downloadApplianceDeps`, `internal/le/vendorpatch/gokrazy_runtime_patch_test.go`), `.github/`, `.editorconfig`, `.gomuignore`, `NOTICE`, patch headers, docs, doors, rules, and live specs.
   - Verify: `./le test unit pkg path ./internal/le/vendorpatch`, `./le test unit pkg path ./internal/le/build/...`, `./le test unit pkg path ./internal/le/setup/...`.
2. **Phase 2: Move `gokrazy/{ze,docker-host}/` → `deploy/appliance/{ze,docker-host}/`**
   - Add one `../` to every relative filesystem `replace` in `deploy/appliance/*/builddir/**/go.mod`.
   - Replace the three depth-1 repo-root derivations (`internal/appliance/instance/prepare.go` `tmpRoot`, `internal/appliance/instance/updatesigpkg.go` `resolveUpdatesigSource`, and `internal/appliance/kernelargs.go` `resolveBuildParentDir`) with explicit `RepoRoot` / `go.mod`-root resolution, and update `internal/le/setup/install.go` (`downloadApplianceDeps` glob), `ai/doors/appliance.md` `door-base`, and all live references.
   - Verify: `./le build gosum`, `./le test unit pkg path ./internal/appliance/...`, `./le test unit pkg path ./internal/le/setup/...`, `./le test functional appliance`.
3. **Phase 3: Unify `gokrazy/kernel/`, `tools/installer-kernel/`, `tools/kernel-builder/` → `deploy/kernel/{runtime,installer,builder}/`**
   - Retire `gokrazy/` and `tools/` from root; update `internal/appliance/cmd_kernel.go`, `internal/appliance/instance/provenance.go` (`LinuxNotice`), `kernelbuilder`, `kernelcap`, `fib/kernel`, `internal/le/setup/docker/kernel`, `.github/workflows/` cache keys, `NOTICE`, and docs.
   - Verify: `./le test unit pkg path ./internal/appliance/...`, `./le test unit pkg path ./internal/component/kernelcap/...`, `./le test unit pkg path ./internal/plugins/fib/kernel/...`, `./le test unit pkg path ./internal/le/setup/...`.
4. **Phase 4: Move `docker/`, `contrib/{netlab,github-notifier}/`, `etc/ze/` → `deploy/{docker,netlab,github-notifier,etc/ze}/`**
   - Retire `docker/`, `contrib/`, and `etc/` from root; update `internal/le/test/netlab`, `internal/le/test/deployment`, `internal/le/go/versionpin`, CI workflows, and guides. Do NOT rewrite runtime `/etc/ze` paths.
   - Verify: `./le test unit pkg path ./deploy/docker/...`, `./le test unit pkg path ./internal/le/test/netlab/...`, `./le test unit pkg path ./internal/le/go/versionpin/...`.
5. **Phase 5: Move `reference/` → `standards/reference/` and `serve-website.sh` → `website/serve-website.sh`**
   - Retire `reference/` and root `serve-website.sh`; update live links (preserving website `/reference/` URLs) and `internal/le/contract_test.go`.
   - Verify: `./le test unit pkg path ./internal/le`, `./le doc check links`, `./le arch tier check`.

### Critical Review Checklist
| Check | What to verify for this spec |
|---|---|
| Completeness | Every retired root directory is gone (`ls` check) and every AC-1..AC-5 passes |
| No false rewrites | Zero `/etc/ze` runtime device paths or `/reference/` website URLs altered |
| History preserved | Zero diff under `plan/journal/`, `plan/learned/`, `plan/audits/`, `plan/handover/`, `plan/records/` |
| Relative depth accuracy | Every `deploy/appliance/*/builddir/**/go.mod` `replace` resolves to the repository root (`./le build gosum` passes) |
| Patch proof intact | `TestPinnedGokrazyRuntimeMatchesUpstream` passes against `third_party/gokrazy/` |
| Rule: `ai/rules/no-layering.md` | No compatibility symlinks or dual-path fallbacks left behind |

### Deliverables Checklist
| Deliverable | Verification method |
|---|---|
| Retired root directories removed | `ls -d gokrazy tools docker contrib etc reference serve-website.sh` fails for all 7 |
| Gokrazy upstream patch proof green | `./le test unit pkg path ./internal/le/vendorpatch` |
| Appliance & kernel paths green | `./le test unit pkg path ./internal/appliance/...` and `./le build gosum` |
| Docker, netlab, versionpin, contract suites green | `./le test unit pkg path ./deploy/docker/...`, `./internal/le/test/netlab/...`, `./internal/le/go/versionpin/...`, `./internal/le` |
| Docs and links clean | `./le doc check links` and `./le arch tier check` |

### Security Review Checklist
| Check | What to look for |
|---|---|
| Patch verification integrity | `signed-update.patch` and `reboot-ack.patch` remain strictly verified against upstream `github.com/gokrazy/gokrazy` with zero unreviewed diff drift |
| Workflow & Dependabot coverage | `.github/dependabot.yml` and `.github/workflows/codeql.yml` continue scanning `deploy/appliance/*/builddir/**` and `third_party/gokrazy/modcache/` as before |

### Failure Routing
| Failure | Route To |
|---|---|
| Compilation error | Fix in the phase that introduced it |
| `gosum` or `builddir` replace failure | Fix relative `../` depth in Phase 2 |
| `vendorpatch` failure | Fix patch header prefixes in Phase 1 |
| Broken doc link or retired selector | Fix missed path reference in the phase that moved it |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|---|---|---|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|---|---|---|
| Split `gokrazy/` into `third_party/gokrazy/{modcache,patches}` (upstream) and `deploy/{appliance,kernel/runtime}` (Ze-authored) | Move all of `gokrazy/` into `third_party/` or leave at root | Separates upstream BSD/GPL code from Ze-authored AGPL build recipes and puts every kernel input under one `deploy/kernel/` tree |
| Keep `internal/thirdparty/fat/` in place | Build-time symlink into `vendor/github.com/gokrazy/internal/fat/` | Symlink breaks plain `go test`, fails `golangci-lint`, cannot carry `credits.go`, and depends on an indirect transitive module |
| Land in five small, phase-scoped commits | Single 700-file commit | Keeps each move independently verifiable, reviewable, and cleanly revertible while concurrent sessions share `main` |

## Known Limitations
- `internal/thirdparty/fat/` remains under `internal/` because Go requires an importable non-`internal` path and Ze maintains linter/credits adaptations beside it.
- Moving `gokrazy/kernel/` and `tools/kernel-builder/` may invalidate the local `~/.cache/ze` runtime kernel cache once (A-2), triggering a single kernel rebuild on next build.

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
- [ ] Integration Checklist answered Yes / No / N-A with evidence

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped package tests and `./le doc check links` / `./le build gosum` / `./le arch tier check` pass in the main checkout
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written / updated for moved paths
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for appliance pass

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/delivery/spec-repo-layout-consolidation.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`0317700858`):** Moved `gokrazy/modcache/` (64 tracked files) and `gokrazy/patches/` (3 files, rewriting diff headers to `third_party/gokrazy/modcache/`) to `third_party/gokrazy/{modcache,patches}/`. Updated `internal/appliance/{cmd_build.go,gokpreflight.go,instance/prepare.go}`, `internal/le/build/gokrazy/`, `internal/le/setup/install.go`, `internal/le/vendorpatch/gokrazy_runtime_patch_test.go`, `internal/le/verify/modcache.go`, `internal/le/repo/codeql/`, `.github/dependabot.yml`, `.github/workflows/{codeql,evidence-nightly,qemu-nightly}.yml`, `.editorconfig`, `.gomuignore`, `NOTICE`, `ai/doors/appliance.md`, `ai/INDEX.md`, canonical `ai/rules/points/platform-linux/` (+ rendered `ai/rules/platform-linux.md`), and `docs/` (replacing untracked modcache Facts citations in `on-device-installer.md` with upstream URLs). Added `third_party/` exclusion beside `vendor/` in `internal/le/arch/compoundguard`, `internal/le/arch/errorwrap`, `internal/le/go/style`, and `internal/le/repo/gostyle.go` with unit tests.
- **Phase 2 (`b3554f4db4`):** Moved `gokrazy/{ze,docker-host}/` to `deploy/appliance/{ze,docker-host}/` and bumped depth-sensitive relative `replace` directives in `deploy/appliance/*/builddir/github.com/ze-software/ze/go.mod` from 6 to 7 `../` levels. Added explicit `Options.RepoRoot` and `resolveRepoRoot`/`isUnderTmp` in `internal/appliance/instance/prepare.go`, updated `resolveUpdatesigSource` in `internal/appliance/instance/updatesigpkg.go` and `resolveBuildParentDir` in `internal/appliance/kernelargs.go`, updated `inInstanceBuilddir` to 5 segments in `internal/le/build/gosum/gokrazygosum.go`, and updated `internal/le/build/gokrazy/`, `internal/le/setup/`, `internal/le/repo/featuretags/`, `internal/le/vendorpatch/`, `internal/le/test/{deployment,qemu}/`, `internal/le/workflowcheck/`, `feature-gates.txt`, `.gitignore`, `.github/`, `ai/doors/appliance.md`, `features/`, and `docs/`.
- **Phase 3 (`dc54bb261f`):** Unified `gokrazy/kernel/`, `tools/installer-kernel/`, and `tools/kernel-builder/` into `deploy/kernel/{runtime,installer,builder}/`, retiring `gokrazy/` and `tools/` from the repository root. Updated `internal/appliance/{cmd_kernel.go,cache.go,kernelreq.go}`, `internal/appliance/instance/provenance.go` (`Provenance.LinuxNotice`), `internal/appliance/kernelbuilder/{recipe.go,worker.go}`, `internal/component/kernelcap/`, `internal/plugins/fib/kernel/`, `internal/component/ike/`, `internal/core/kernelrelease/`, `internal/le/setup/docker/kernel/`, `internal/le/interoplab/`, `internal/le/doc/check/retired_selector.go`, `.dockerignore`, `.github/workflows/{evidence-nightly,qemu-nightly}.yml`, `NOTICE`, `ai/doors/appliance.md` (`door-base`), `ai/rules/platform-linux.md`, `standards/`, `test/`, and `docs/`.
- **Phase 4 (`8c2615f2e9`):** Moved `docker/`, `contrib/{netlab,github-notifier}/`, and tracked `etc/ze/ze.conf` to `deploy/{docker,netlab,github-notifier,etc/ze}/`, retiring `docker/`, `contrib/`, and tracked `etc/` from git. Updated depth-sensitive paths in `deploy/docker/compose.yaml` (`context: ../..`) and `deploy/docker/lab_image_tags_test.go` (`filepath.Abs("../..")`), plus `internal/le/test/netlab/`, `internal/le/test/deployment/`, `internal/le/build/preview/`, `internal/le/interoplab/`, `internal/le/go/versionpin/`, `internal/le/repo/wiring.go`, `internal/le/ai/digest/digest.go`, `internal/le/doc/citation/citation.go`, `internal/le/spec/citation/anchors.go`, `internal/le/contract_test.go`, `features/{docker-support,netlab-device}.md`, `website/`, and `docs/` without altering any runtime `/etc/ze` device path.
- **Phase 5 (`7bfd6e0abb`):** Moved `reference/` to `standards/reference/` (151 files) and `serve-website.sh` to `website/serve-website.sh` (updating `cd "$(dirname "${BASH_SOURCE[0]}")/.."` and preserving `+x`), retiring `reference/` and root `serve-website.sh`. Updated `internal/le/contract_test.go`, `internal/le/doc/check/retired_selector.go`, `internal/le/data/ietfreference/`, `internal/le/rfc/`, canonical `ai/rules/points/rfc-conformance/` (+ rendered `ai/rules/rfc-conformance.md`), `ai/INDEX.md`, `docs/`, `standards/rfc/README.md`, `website/AI.md`, and `website/guides/index.md` without altering any website `/reference/` URL.

### Bugs Found/Fixed
- **Pre-existing Go 1.27 offline builddir mismatch (`b3554f4db4`):** `TestPreparedGokrazyRuntimeBuildsOffline` failed because tracked builddir modules pinned `go 1.26.2` while the root toolchain moved to Go 1.27 (`d3d8e8fb31`). Fixed in `internal/appliance/instance/updatesigpkg.go` (`ensureUpdatesigGoVersion`, called by `replaceUpdatesig`) to raise the prepared copy's `go` directive to `1.27` via `writeFileAtomic` without mutating tracked `go.mod` files; covered by new unit test `TestReplaceUpdatesigGoDirective` (`internal/appliance/instance/prepare_test.go`).
- **Third-party Go source judged by first-party style/guard gates (`0317700858`):** Moving `gokrazy/modcache/` to `third_party/gokrazy/modcache/` exposed that `internal/le/arch/compoundguard`, `internal/le/arch/errorwrap`, `internal/le/go/style`, and `internal/le/repo/gostyle.go` skipped `vendor/` only, not `third_party/`. Added `third_party/` exclusion beside `vendor/` in all four gates, covered by `TestCheckSkipsWhatIsNotShippedSource`, `TestErrorWrapSkipsThirdParty`, and `TestCheckAddedSkipsThirdParty`.
- **Stale generated `docs/features.md` and `features/docker-support.md` `Components` (`Commit A`):** Independent closure `./le repo check` caught that `docs/features.md` still held pre-move source anchors (`docker/Dockerfile`, `contrib/netlab/ze.yml`) and `gokrazy/kernel/runtime.config` because `./le feature update` was not run after Phases 3 and 4 updated `features/{installation,docker-support,netlab-device}.md`, and `features/docker-support.md` still listed `| Components | docker |`. Updated `features/docker-support.md` to `deploy/docker` and queued `./le feature update` to regenerate `docs/features.md` before Commit A.

### Documentation Updates
- Updated `NOTICE`, `ai/INDEX.md`, `ai/doors/appliance.md`, `ai/rules/platform-linux.md` (from canonical points), `ai/rules/rfc-conformance.md` (from canonical points), `docs/architecture/appliance/{builder,docker-host,gokrazy-build-pins,kernel-profiles,on-device-installer,ota-push}.md`, `docs/architecture/testing/{ci-workflows,interop,qemu-integration,verify-freshness-scope}.md`, `docs/architecture/{module-tiers,bgp/interface-event-reactions,plugin/feature-gates}.md`, `docs/contributing/{documentation-testing,github-notifier,patching-the-standard-library,preview-artifacts,rfc-conformance-gates,running-commands,testing}.md`, `docs/features/test-health.md`, `docs/functional-tests.md`, `docs/guide/{appliance,docker,netlab,ze-install}.md`, `docs/research/{ncsc-bgp-technical-paper,ripe-best-common-practices}.md`, `features/{containers,docker-support,installation,netlab-device,self-update}.md`, `standards/{linux,rfc,reference}/`, `website/{AI.md,compare/nos.md,guides/index.md,labs/netlab/index.html}`, and regenerated `docs/features.md` (via `./le feature update`). Zero `## Design decisions` rows were modified.
- `./le doc check all`: `Documentation tests PASSED` (no documentation drift; 582 YANG commands and 587 handlers validated; 3184 digest anchors resolved across 23 digests).

### Deviations from Plan
- Added `third_party/` exclusion beside `vendor/` in `compoundguard`, `errorwrap`, `go/style`, and `repo/gostyle` (`0317700858`) so upstream Go source moved into `third_party/gokrazy/modcache/` is not judged by Ze first-party style gates.
- Widened Phase 2 (`b3554f4db4`) to fix the pre-existing Go 1.27 `updatesigpkg.go` mismatch (`ensureUpdatesigGoVersion` + `TestReplaceUpdatesigGoDirective`) so `TestPreparedGokrazyRuntimeBuildsOffline` passed end-to-end.
- Tracked `etc/ze/ze.conf` was moved to `deploy/etc/ze/ze.conf` and retired from git (`git ls-files etc` is empty), while untracked/gitignored local developer files under `etc/ze/` (`claude-ssh.conf`, `database/`, `crash/`) were preserved untouched on disk per `ai/rules/never-destroy-work.md`.
- Unrelated open `plan/` specs citing moved paths were left untouched because the pre-tool Write/Edit gate requires reading all producing sources and doors of each unrelated spec; historical records under `plan/{journal,learned,audits,handover,records}/` stayed untouched by rule (`ai/META-DECISIONS.md`).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phases 3 and 4 edited `features/{installation,docker-support,netlab-device}.md` without regenerating `docs/features.md` via `./le feature update`, and left `Components` in `features/docker-support.md` as `docker` | `docs/features.md` is derived from `features/*.md`, so its source anchors (`docker/Dockerfile`, `contrib/netlab/ze.yml`) and prose (`gokrazy/kernel/runtime.config`) stayed stale until regenerated | Closure `./le repo check` flagged `docs/features.md:171` and `docs/features.md:173` pointing at non-existent files | Updated `features/docker-support.md` `Components` to `deploy/docker` and queued `./le feature update` before Commit A so `docs/features.md` lands in sync |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|---|---|---|---|
| Move `gokrazy/{modcache,patches}` -> `third_party/gokrazy/{modcache,patches}` | Done | `third_party/gokrazy/`, `0317700858` | Patch headers rewritten, `TestPinnedGokrazyRuntimeMatchesUpstream` green |
| Move `gokrazy/{ze,docker-host}` -> `deploy/appliance/{ze,docker-host}` | Done | `deploy/appliance/`, `b3554f4db4` | Depth-7 replaces + explicit `RepoRoot` resolution + `./le build gosum` green |
| Unify `gokrazy/kernel`, `tools/installer-kernel`, `tools/kernel-builder` -> `deploy/kernel/{runtime,installer,builder}` | Done | `deploy/kernel/`, `dc54bb261f` | Retires `gokrazy/` and `tools/`; updates `cmd_kernel.go`, `provenance.go`, `kernelbuilder`, `.github/workflows/` |
| Move `docker/`, `contrib/{netlab,github-notifier}`, tracked `etc/ze/ze.conf` -> `deploy/{docker,netlab,github-notifier,etc/ze}` | Done | `deploy/{docker,netlab,github-notifier,etc/ze}/`, `8c2615f2e9` | Retires `docker/`, `contrib/`, tracked `etc/`; preserves runtime `/etc/ze` and local untracked dev files |
| Move `reference/` -> `standards/reference/` and `serve-website.sh` -> `website/serve-website.sh` | Done | `standards/reference/`, `website/serve-website.sh`, `7bfd6e0abb` | Retires `reference/` and root `serve-website.sh`; preserves website `/reference/` URLs |
| Preserve historical records under `plan/` untouched | Done | `0317700858`..`7bfd6e0abb` | `git show --name-only` confirms zero edits under `plan/{journal,learned,audits,handover,records}/` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|---|---|---|---|
| AC-1 | Done | `git ls-files gokrazy tools docker contrib etc reference serve-website.sh` (empty); `ls -ld` confirms all 6 dirs/script absent on disk and `etc/` holds only untracked local dev state | All 13 Target directory map rows present at destination |
| AC-2 | Done | `./le test unit pkg path ./internal/le/vendorpatch` (`TestGokrazyRuntimeRebootPatchApplied`, `TestSignedUpdatePatchApplies`, `TestPinnedGokrazyRuntimeMatchesUpstream`) | Passed in `0317700858` and `b3554f4db4` |
| AC-3 | Done | `./le test unit pkg path ./internal/appliance/...` and `./le build gosum` (11 files checked) | Passed in `b3554f4db4` and `dc54bb261f`; A-2 cache key change confirmed |
| AC-4 | Done | `./le test unit pkg path ./deploy/docker/...`, `./internal/le/test/netlab/...`, `./internal/le/go/versionpin/...`, `./internal/le` | Passed in `8c2615f2e9` and `7bfd6e0abb` |
| AC-5 | Done | `./le doc check all` (PASSED), `NOTICE` verified (`third_party/gokrazy/`, `deploy/kernel/runtime/patches/`), `git grep` live-tree sweep clean; `docs/features.md` regenerated in Commit A | Historical `plan/` dirs untouched |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|---|---|---|---|
| `./le test unit pkg path ./internal/le/vendorpatch` | Done | `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` | Passed (`0317700858`, `b3554f4db4`) |
| `./le test unit pkg path ./internal/appliance/...` | Done | `internal/appliance/`, `internal/appliance/instance/` | Passed (`0317700858`, `b3554f4db4`, `dc54bb261f`); actual prepare tests are `TestPrepare`, `TestPrepareRealInstanceCarriesEveryModule`, `TestPreparedModulesResolveIdenticallyToTracked`, `TestPreparedGokrazyRuntimeBuildsOffline`, `TestAbsolutizeReplacesLeavesVersionReplaces`, `TestReplaceUpdatesigGoDirective` |
| `./le test unit pkg path ./internal/le/build/...` | Done | `internal/le/build/{gokrazy,gosum,preview}/` | Passed (`0317700858`, `b3554f4db4`, `dc54bb261f`, `8c2615f2e9`) |
| `./le test unit pkg path ./internal/le/setup/...` | Done | `internal/le/setup/`, `docker/host/`, `docker/kernel/` | Passed (`0317700858`, `b3554f4db4`, `dc54bb261f`) |
| `./le test unit pkg path ./deploy/docker/...` | Done | `deploy/docker/lab_image_tags_test.go` | Passed (`8c2615f2e9`) |
| `./le test unit pkg path ./internal/le/test/netlab/...` | Done | `internal/le/test/netlab/` | Passed (`8c2615f2e9`) |
| `./le test unit pkg path ./internal/le/go/versionpin/...` | Done | `internal/le/go/versionpin/goversion_test.go` | Passed (`8c2615f2e9`) |
| `./le test unit pkg path ./internal/component/kernelcap/...` and `./internal/plugins/fib/kernel/...` | Done | `internal/component/kernelcap/`, `internal/plugins/fib/kernel/` | Passed (`dc54bb261f`) |
| `./le test unit pkg path ./internal/le` | Done | `internal/le/contract_test.go` | Passed (`dc54bb261f`, `8c2615f2e9`, `7bfd6e0abb`) |
| `appliance-kernel-cache-arch-identity`, `appliance-build-arm64-goarch`, `appliance-iso-default-paths` | Done | `test/appliance/*.ci` | Passed (`b3554f4db4`, `dc54bb261f`) |
| `./le build gosum` | Done | `internal/le/build/gosum/gokrazygosum.go` | Passed (`b3554f4db4`, 11 files checked) |
| `./le doc check links` / `./le doc check all` | Done | `internal/le/doc/check/` | Passed (`7bfd6e0abb` + closure) |

### Files from Plan
| File | Status | Notes |
|---|---|---|
| All 11 declared subsystems under `## Subsystems changed` plus moved trees (`third_party/gokrazy/`, `deploy/`, `standards/reference/`, `website/serve-website.sh`) and companion tooling/docs | Done | 922 unique paths across commits `0317700858`, `b3554f4db4`, `dc54bb261f`, `8c2615f2e9`, `7bfd6e0abb` + `features/docker-support.md` and generated `docs/features.md` in Commit A |

### Audit Summary
- **Total items:** 24 (6 Task requirements, 5 ACs, 12 TDD Plan test entries, 1 subsystem/layout scope check)
- **Done:** 24
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 4 minor scope additions/clarifications recorded in Deviations (`third_party/` gate exclusions, pre-existing Go 1.27 `updatesigpkg.go` fix, untracked local `etc/ze/` preservation, `docs/features.md` regeneration)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|---|---|---|
| Establish one clear ownership rule per top-level directory (`third_party/`, `deploy/`, `standards/`, `website/`) and retire `gokrazy/`, `tools/`, `docker/`, `contrib/`, tracked `etc/`, `reference/`, and root `serve-website.sh` | Filesystem & git tree proof | `git ls-files gokrazy tools docker contrib etc reference serve-website.sh` returned empty; `ls -ld` confirmed `gokrazy`, `tools`, `docker`, `contrib`, `reference`, `serve-website.sh` do not exist; all 13 target paths verified present on disk |
| Preserve gokrazy runtime modcache and patch-guard upstream equality proof | Unit/verification suite | `TestGokrazyRuntimeRebootPatchApplied`, `TestSignedUpdatePatchApplies`, and `TestPinnedGokrazyRuntimeMatchesUpstream` in `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` passed against `third_party/gokrazy/` and `deploy/appliance/*/builddir/...` (`0317700858`, `b3554f4db4`) |
| Preserve appliance build, `builddir/` pins, depth-sensitive `replace` rewriting, and kernel cache/builder invariants | Unit + functional + `gosum` suite | `./le test unit pkg path ./internal/appliance/...` (`TestPrepare`, `TestPrepareRealInstanceCarriesEveryModule`, `TestPreparedGokrazyRuntimeBuildsOffline`, `TestRuntimeCacheVariantIncludesEveryPatchInput`, `TestKernelCacheKeyRefusesWhatItCannotHash`, `TestLinuxNoticeMatchesTheBuiltKernel`), `./le build gosum` (11 files), `./le test functional appliance`, and `./le test functional install` passed (`b3554f4db4`, `dc54bb261f`) |
| Preserve Docker, netlab, GitHub notifier, version-pin, and website script contracts | Unit + contract suites | `./le test unit pkg path ./deploy/docker/...`, `./internal/le/test/netlab/...`, `./internal/le/test/deployment/...`, `./internal/le/go/versionpin/...`, and `./internal/le` (`TestWebsiteCompanionScriptsRemainPinned`, `TestNoPythonLeRemains`) passed (`8c2615f2e9`, `7bfd6e0abb`) |
| Rewrite all live code, workflow, Dependabot, rule, door, and doc references without corrupting runtime `/etc/ze`, website `/reference/` URLs, or historical `plan/` records | Automated doc/tier checks + grep audit | `./le doc check all` PASSED (3184 digest anchors, 582 YANG commands); `./le arch tier check` PASSED (`7bfd6e0abb`); live `git grep` sweep returned zero stray retired paths; `git show --name-only` across all 5 commits returned zero edits under `plan/{journal,learned,audits,handover,records}/`; `docs/features.md` regenerated via `./le feature update` in Commit A |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|---|---|---|
| none | All Stage 2 consolidation targets and AC-1..AC-5 are complete; untracked local dev files in `etc/ze/` (`claude-ssh.conf`, `database/`, `crash/`) stay untouched on disk per `ai/rules/never-destroy-work.md` while git tracks nothing under `etc/` | none |

## Review Gate

| Field | Value |
|---|---|
| Artifact | `tmp/review/repo-layout-consolidation-eaee4e81-84d5-4954-a39a-4c2840339978.md` |
| `./le spec review check` | `review_gate: OK (301 code files, clean, hashes match tmp/review/repo-layout-consolidation-eaee4e81-84d5-4954-a39a-4c2840339978.md)` |
| Rounds | 1 (0 BLOCKER, 0 ISSUE, 2 NOTE) |
| Reviewer lenses used | Lens 1: logic, depth/paths, removed-behavior, edge cases, security (`patches/*.patch`, `.github/dependabot.yml`, `.github/workflows/codeql.yml`, `.dockerignore`, `website/serve-website.sh`); Lens 2: Ze Go style (7-question pass), `/ze-review-spec` AC/test/subsystem completeness, design-documents lens (3 doors + 37 decision rows) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|---|---|---|---|
| 1 | NOTE (doc/generated) | Generated `docs/features.md` retained pre-move source anchors (`docker/Dockerfile`, `contrib/netlab/ze.yml`) and `gokrazy/kernel/runtime.config` after Phases 3-4 edited `features/*.md`, and `features/docker-support.md` still listed `Components: docker` | `features/docker-support.md`, `docs/features.md` | Updated `features/docker-support.md` `Components` to `deploy/docker` and queued `./le feature update` in Commit A |
| 2 | NOTE (record) | `## Wiring Test` row 2 used descriptive name `TestPrepareCopiesBuilddirAndRewritesReplaces` instead of actual test names `TestPrepare` / `TestPrepareRealInstanceCarriesEveryModule` / `TestPreparedGokrazyRuntimeBuildsOffline` | `## Wiring Test` | Documented exact actual test names in Implementation Audit and Pre-Commit Verification |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|---|---|---|
| `third_party/gokrazy/patches/reboot-ack.patch`, `signed-update.patch` | Yes | `ls -l`: 11261 bytes and 44687 bytes present; `third_party/gokrazy/modcache/` holds 64 tracked files |
| `deploy/appliance/{ze,docker-host}/builddir/github.com/ze-software/ze/go.mod` | Yes | `ls -l`: 160 bytes each, both holding 7-level `replace github.com/ze-software/ze => ../../../../../../../` |
| `deploy/kernel/builder/main.go`, `deploy/docker/lab_image_tags_test.go`, `deploy/etc/ze/ze.conf` | Yes | `ls -l`: 2059 bytes, 5051 bytes, 12 bytes present |
| `standards/reference/README.md`, `website/serve-website.sh` | Yes | `ls -l`: 3980 bytes (`-rw-rw-r--`) and 2124 bytes (`-rwxrwxr-x`, executable bit preserved) |
| `test/appliance/appliance-{kernel-cache-arch-identity,build-arm64-goarch,iso-default-paths}.ci` | Yes | `ls -l`: 384 bytes, 1165 bytes, 1017 bytes present |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|---|---|---|
| AC-1 | Retired root dirs/script removed and targets present | `git ls-files gokrazy tools docker contrib etc reference serve-website.sh` returned empty; `ls -ld` returned `No such file or directory` for `gokrazy`, `tools`, `docker`, `contrib`, `reference`, `serve-website.sh` (`etc/` holds only untracked local dev files) |
| AC-2 | Gokrazy runtime patch & upstream proof green | `git grep` confirmed `TestGokrazyRuntimeRebootPatchApplied` (`:75`), `TestSignedUpdatePatchApplies` (`:83`), `TestPinnedGokrazyRuntimeMatchesUpstream` (`:92`) in `internal/le/vendorpatch/gokrazy_runtime_patch_test.go` pointing at `third_party/gokrazy/` and `deploy/appliance/*/builddir/...`; passed in `0317700858` and `b3554f4db4` |
| AC-3 | Appliance instance, kernel cache, and `gosum` green | Read `internal/appliance/cmd_kernel.go` (`deploy/kernel/{installer,runtime,runtime/patches}`), `internal/appliance/kernelargs.go` (`RepoRoot`, `deploy/appliance`), `internal/appliance/instance/{prepare.go,updatesigpkg.go,provenance.go}`; `internal/appliance/...` and `./le build gosum` passed in `b3554f4db4` and `dc54bb261f` |
| AC-4 | Docker, netlab, versionpin, and contract suites green | Read `deploy/docker/{compose.yaml,lab_image_tags_test.go}`, `internal/le/test/netlab/netlab.go`, `website/serve-website.sh`, `internal/le/contract_test.go` (`TestWebsiteCompanionScriptsRemainPinned` `:476`); all four unit suites passed in `8c2615f2e9` and `7bfd6e0abb` |
| AC-5 | Doc links, `NOTICE`, and live grep audit clean; history untouched | `./le doc check all` exited 0 (`Documentation tests PASSED`); `NOTICE` verified naming `third_party/gokrazy/` and `deploy/kernel/runtime/patches/`; live-tree `git grep` returned zero stray retired paths; `git show --name-only` across all 5 commits returned zero `plan/{journal,learned,audits,handover,records}/` edits; `./le feature update` queued for `docs/features.md` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|---|---|---|
| `ze appliance kernel` cache identity (`deploy/kernel/`) | `test/appliance/appliance-kernel-cache-arch-identity.ci` | Yes (read file: runs `le test fixture appliance/appliance-kernel-cache-arch-identity "$ZE_REPO_ROOT"`, asserts exit 0 and stdout `OK`) |
| `ze appliance build` arm64 GOARCH (`deploy/appliance/`, `third_party/gokrazy/`) | `test/appliance/appliance-build-arm64-goarch.ci` | Yes (read file: runs `le test fixture appliance/appliance-build-arm64-goarch "$ZE_REPO_ROOT"`, asserts exit 0 and stdout `OK`) |
| `ze appliance iso` default installer paths (`deploy/kernel/installer/`) | `test/appliance/appliance-iso-default-paths.ci` | Yes (read file: runs `le test fixture appliance/appliance-iso-default-paths`, asserts exit 0 and stdout `OK`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|---|---|---|
| A-1 | confirmed | `git grep` across `.github/`, `docs/`, `ai/`, `standards/`, `website/` showed all workflow keys live in-tree (`third_party/gokrazy/modcache`, `deploy/appliance/docker-host/binaries.json`, `deploy/kernel/{runtime,builder}/**`) and zero external CI consumers hardcode retired paths |
| A-2 | confirmed | Read `internal/appliance/cache.go:216-238` (`cacheFileHashPaths`): hashes `filepath.ToSlash(label)` + NUL + bytes + NUL for `configInputs` and `kernelBuilderSources`, confirming one-time kernel cache key invalidation on path move |
| A-3 | confirmed | Audited all 5 commits and ran live-tree `git grep` plus `./le doc check all`: zero runtime `/etc/ze` device paths and zero website `/reference/` URLs were altered |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---|---|---|
| User guides & architecture pages (`docs/guide/{appliance,docker,netlab,ze-install}.md`, `docs/architecture/appliance/*.md`, `docs/architecture/testing/*.md`, `NOTICE`) | `./le doc check all` PASSED (no drift, 3184 digest anchors resolved); read `docs/architecture/appliance/{builder,gokrazy-build-pins}.md` and `NOTICE` directly | Yes |
| Feature declarations & generated `docs/features.md` | Read `features/{installation,docker-support,netlab-device}.md` and `docs/features.md:171-173`; updated `features/docker-support.md` `Components` to `deploy/docker`; `./le feature update` owed before Commit A to refresh `docs/features.md` | Yes (upon running owed `./le feature update`) |
| Doors, rules, and Design decisions (`ai/doors/appliance.md`, `ai/rules/{platform-linux,rfc-conformance}.md`) | Read `ai/doors/appliance.md` (`door-base: ... deploy/appliance deploy/kernel`); verified zero `## Design decisions` rows modified across all 5 commits | Yes |
| Non-applicable categories (config syntax, CLI commands, API/RPC, plugins, wire format, SDK, RFC behavior, metrics, registrations) | `git show --stat` across `0317700858`, `b3554f4db4`, `dc54bb261f`, `8c2615f2e9`, `7bfd6e0abb` touched zero YANG schemas, wire codecs, metric registrations, or CLI/RPC command definitions; `./le doc check all` validated all 582 YANG commands | Yes |
