# Spec: container-8-capped-storage

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | containers |
| Release reason | A post-release feature split from `spec-container-7-followup` (F-8). By the 2026-11-17 owner ruling, container storage caps were deferred post-release until `spec-appliance-perm-format` and `spec-appliance-perm-grows-at-install` landed. Both dependencies are now closed on `main` (`5968aa892a`, `9b6e1bc6eb`). |
| RFC gaps | - |
| Depends | - (`spec-appliance-perm-format`, closed in `5968aa892a`, and `spec-appliance-perm-grows-at-install`, closed in `9b6e1bc6eb`, provide the `metadata_csum` + `prjquota` persistent partition format and online growth) |
| Phase | 4/4 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | strongest tier |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Per the 2026-11-17 owner ruling recorded in `docs/architecture/container/image-store.md`, Phase 6 capped storage was deferred out of `spec-container-2-image-store` so the implemented image store could land. It was tracked as F-8 in `spec-container-7-followup` and split here so it has its own lifecycle gated on `spec-appliance-perm-format` and `spec-appliance-perm-grows-at-install`. Both dependencies have now landed and closed on `main`.

Today, writable layers and persistent volumes are uncapped, `instance storage` is absent from `yang/ze-container-conf.yang` (even though `imagestore/config_snapshot.go` already reads the `storage` leaf with default `256` MiB), `projquota` lacks a `ReadProject` helper to read a folder's existing project ID from disk, `StoreTotals` hardcodes `CapsEnforced: false`, `ListVolumes` / `InstanceStoreDetail` / `StoreTotals` measure usage via recursive `dirSize()`, and `doctor_store.go` omits `container-quota` and `container-storage-usage`.

Items owned by this spec:
- Adding `ReadProject(dir string) (uint32, error)` to `internal/core/projquota` (`FS_IOC_FSGETXATTR` on Linux, `ErrUnsupported` elsewhere) so folder project IDs are read directly from ext4 without a second state record.
- Adding the `instance storage` leaf (`uint32`, range `1..1048576` mebibytes, default `256`) to `internal/plugins/container/yang/ze-container-conf.yang` and parsing it in `internal/plugins/container/config.go` (`instanceConfig.storageMiB`, wired into `ResolveRequest.StorageMebibytes`).
- Allocating monotonically increasing ext4 project IDs in `internal/plugins/container/imagestore` from `meta/container/project-id` (`zefs.KeyContainerProjectID`, already registered and granted to the plugin), skipping any ID that already reports usage or a limit on the store filesystem, assigning ID + inherit flag on empty layer/volume folders, and applying the configured hard block limit via `projquota.SetLimit` (and preserving/re-assigning on `ClearLayer` and size changes on config apply/resolve).
- Enrolling the `container-quota` kernel capability in `internal/plugins/container/kernelcap_linux.go` (`Probe` calls `projquota.Probe(paths.DefaultDataDir())`) with diagnostic codes `doctor-container-kernel-quota-unavailable` and `doctor-container-kernel-quota-unknown`, so validate/start/reload refuse enabled containers when the data directory filesystem cannot enforce project quotas.
- Adding the runtime doctor check `container-storage-usage` (order 797, right after `container-store` at 796) and its diagnostic code `doctor-container-storage-full` in `internal/plugins/container/doctor_store.go`, reporting writable layers or volumes that have reached their cap.
- Reporting `caps-enforced: true` (derived from `projquota.Probe`, never hardcoded) in `show container store` and exact kernel quota usage (`projquota.ReadUsage`) in `show container store`, `show container volume list`, and `show container list | extensive` when enforced.
- Fulfilling deferred acceptance criteria AC-15, AC-16, and AC-22 from `spec-container-2-image-store`, and adding `./le test qemu container-store` wrapped by `test/appliance/container-store-qemu.ci`.

The goal: enforce per-instance writable layer and per-volume storage caps with Linux ext4 project quotas on every host whose data directory supports them, refuse un-cappable container configurations clearly through `container-quota`, report cap usage and full-storage findings accurately, and prove enforcement in a QEMU guest.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide registration, process-boundary, and compile-tag contracts
  → Constraint: container quota checks, capability enrolment, and codes live inside the `ze_container`-gated plugin; `projquota` stays a stdlib+`unix` core leaf with no plugin imports
- [ ] `docs/architecture/container/image-store.md` - Store layout, `StoreTotals` (`caps-enforced: false`), `meta/container/project-id`, and Phase 6 deferral notes
  → Decision: Phase 6 capped storage uses `internal/core/projquota` directly with no duplicate quota syscall code inside `imagestore`
  → Constraint: project IDs are read back from the folder (`ReadProject`), never tracked in a second state-store map
- [ ] `docs/architecture/container/operator-surface.md` - Config vocabulary (S-1..S-4), commands (C-1..C-2), and state shapes
  → Constraint: `instance storage` is `uint32 1..1048576` mebibytes, default `256`, matching table S-1
- [ ] `docs/architecture/appliance/on-device-installer.md` - Persistent partition format and quota mount options
  → Constraint: appliance `/perm` is build-formatted with `metadata_csum` and stored `prjquota`; the container store never formats partitions or calls `projquota.Enable`
  → Constraint: a container holding `CAP_SYS_RESOURCE` bypasses hard quota limits (`spec-appliance-perm-format` R-12); `defaultCapabilities` and grantable capabilities in `config_grants.go` must never include `CAP_SYS_RESOURCE`
- [ ] `docs/architecture/doctor-and-health-checks.md` - Kernel capability enrolment and runtime doctor checks
  → Constraint: `container-quota` registers `doctor-container-kernel-quota-unavailable` and `doctor-container-kernel-quota-unknown` through `kernelcap.MustRegister` with `Order: 791` (after `container-cpu-limit` at 790)

**Key insights:**
- `pkg/zefs/keys.go` already reserves `KeyContainerProjectID` (`meta/container/project-id`), and `internal/plugins/container/imagestore/register.go` already grants it via `statestore.RegisterPluginKeys`.
- `internal/plugins/container/imagestore/config_snapshot.go` already declares `leafStorage = "storage"`, `storageSizeMiBDefault uint32 = 256`, and parses `storageMebibytes` for each instance.
- `internal/plugins/container/config_grants.go` already omits `CAP_SYS_RESOURCE` from both `defaultCapabilities` and the grantable capability map, satisfying `spec-appliance-perm-format` R-12.
- `internal/core/projquota` currently exports `Probe`, `Enable`, `AssignProject`, `SetLimit`, and `ReadUsage`, and needs only `ReadProject(dir string) (uint32, error)` added to avoid a second record mapping folders to project IDs.

## Current Behavior (MANDATORY)

**Source files read:**
- `internal/core/projquota/quota.go`, `quota_linux.go`, `quota_other.go` - exports `Probe`, `Enable`, `AssignProject`, `SetLimit`, `ReadUsage`, `LimitBytesMin` (4096), `State` (`enforced`, `not-enforced`, `no-feature`, `unknown`), and `Usage`. Does not yet export `ReadProject`.
- `internal/plugins/container/yang/ze-container-conf.yang` - declares `instance volume` (`name`, `destination`, `size` uint32 `1..1048576` default `64`, `read-only`) and `store largest-image`. Does not yet declare `instance storage`.
- `internal/plugins/container/config.go` - `instanceConfig` has `memoryMiB`, `sharedMemoryMiB`, `cpuPercent`, `processLimit`, and `volumes`, but does not yet carry `storageMiB`.
- `internal/plugins/container/config_grants.go` - `defaultCapabilities` (14 entries) and grantable map `capabilityAddNames` (10 entries) do not include `CAP_SYS_RESOURCE`.
- `internal/plugins/container/kernelcap_linux.go`, `register_kernelcap_linux.go` - `containerKernelCapabilities()` currently registers only `container-cpu-limit` (`Order: 790`, `SourceBuiltIn`).
- `internal/plugins/container/doctor.go`, `doctor_store.go` - `doctor_store.go` registers 8 codes (2 for `container-store` at order 796 + 6 fetch event codes) and intentionally omits `container-quota` and `container-storage-usage` codes.
- `internal/plugins/container/storeseam.go`, `storeseam_operations.go` - `ResolveRequest` already carries `StorageMebibytes uint32` and `VolumeRequest.SizeMebibytes uint32`.
- `internal/plugins/container/imagestore/config_snapshot.go` - already parses `leafStorage` (default `256` MiB) into `configuredInstance.storageMebibytes`.
- `internal/plugins/container/imagestore/resolve.go` - creates `layers/<instance>/sha256-<hex>/` and `volumes/<instance>/<volume>/` with mode `0700`, ignoring `StorageMebibytes` and `SizeMebibytes`.
- `internal/plugins/container/imagestore/generations.go` - `ClearLayer` moves `layers/<instance>/<current>` to staging, removes it, and recreates an empty folder with mode `0700` without setting a project ID or limit.
- `internal/plugins/container/imagestore/delete.go` - `ListVolumes` and `StoreTotals` compute usage with recursive `dirSize()` and `StoreTotals` hardcodes `CapsEnforced: false`.
- `internal/plugins/container/imagestore/store.go` - `InstanceStoreDetail` computes layer/volume usage via `dirSize()`.
- `internal/plugins/container/imagestore/register.go` - already grants `zefs.KeyContainerProjectID` to the plugin.
- `internal/le/test/qemu/actions.go`, `containerboot.go` - registers `container-boot` (proving cgroup v2, overlay seal, euid 0); no `container-store` action exists yet.
- `pkg/zefs/keys.go` - already declares `KeyContainerProjectID` (`meta/container/project-id`, 4-byte counter).

**Behavior to preserve:**
- Store layout under `<data-dir>/container/` (`images/`, `layers/`, `volumes/`, `blobs/`, `staging/`, mode `0700`) and `os.Root` containment.
- Existing `container-store` doctor check (order 796: `doctor-container-store-unwritable`, `doctor-container-store-full`) and 6 fetch event codes.
- Volume persistence across image updates, rollbacks, and `clear container layer name`.
- `CAP_SYS_RESOURCE` stays absent from both `defaultCapabilities` and `capabilityAddNames`.
- Non-Linux builds compile cleanly via `quota_other.go` and `!linux` guards without linking Linux quota syscalls.
- Existing `show container store`, `show container volume list`, and `show container list | extensive` kebab-case JSON keys stay unchanged.

**Behavior to change:**
- Add `ReadProject(dir string) (uint32, error)` to `internal/core/projquota` (`quota_linux.go`, `quota_other.go`).
- Add `instance storage` leaf to `yang/ze-container-conf.yang` and `instanceConfig.storageMiB` in `config.go` (passed into `ResolveRequest.StorageMebibytes`).
- Assign project IDs from `meta/container/project-id` and apply hard block limits in `imagestore` (`resolve.go`, `generations.go`, new `quota.go`) on writable layers and volumes.
- Enrol `container-quota` in `kernelcap_linux.go` with `doctor-container-kernel-quota-unavailable` and `doctor-container-kernel-quota-unknown`.
- Add `container-storage-usage` (order 797) and `doctor-container-storage-full` in `doctor_store.go`.
- Replace hardcoded `CapsEnforced: false` with the live `projquota.Probe` result and report `projquota.ReadUsage` for capped folders when enforced.
- Add `./le test qemu container-store` wrapped by `test/appliance/container-store-qemu.ci`, proving enforcement, refusal of writes past cap, and survival across reboot on a real appliance image.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `projquota` leaf | `internal/core/projquota/quota_linux.go` (`Probe`, `Enable`, `AssignProject`, `SetLimit`, `ReadUsage`) | Calls Linux `quotactl_fd` and `FS_IOC_FSGETXATTR`/`FS_IOC_FSSETXATTR` | Extends: adds `ReadProject(dir string) (uint32, error)` so `imagestore` reads a folder's existing project ID directly from ext4; `imagestore` never duplicates quota syscalls or calls `Enable` |
| `KeyContainerProjectID` | `pkg/zefs/keys.go` (`KeyContainerProjectID`) | Reserves `meta/container/project-id` (4-byte counter), already granted in `imagestore/register.go` | Extends by use: `imagestore/quota.go` reads and increments this counter to allocate monotonic non-zero project IDs |
| `kernelcap.MustRegister` | `internal/plugins/container/kernelcap_linux.go` (`containerKernelCapabilities`), `register_kernelcap_linux.go` | Enrols `container-cpu-limit` (order 790) with `-unavailable`/`-unknown` codes | Extends: adds `container-quota` (order 791) calling `projquota.Probe` on the data directory (walking up to the nearest existing ancestor if `<data-dir>/container` does not exist yet) |
| `storeDoctorChecks` | `internal/plugins/container/doctor_store.go` (`storeDoctorChecks`, `storeDiagnosticCodes`) | Registers `container-store` (order 796) and its 2 codes plus 6 fetch event codes | Extends: adds `container-storage-usage` (order 797) and `doctor-container-storage-full`, plus the 2 `container-quota` codes |
| `instanceConfig` & `ze-container-conf.yang` | `internal/plugins/container/yang/ze-container-conf.yang`, `config.go`, `imagestore/config_snapshot.go` | Declares `volume size`; `config_snapshot.go` already parses `leafStorage` (default `256` MiB) | Extends: adds `instance storage` (`uint32 1..1048576`, default `256`) to YANG and `instanceConfig.storageMiB` in `config.go` |
| `Store.Resolve` & `Store.ClearLayer` | `internal/plugins/container/imagestore/resolve.go`, `generations.go` | Creates `layers/<instance>/<digest>/` and `volumes/<instance>/<volume>/` with mode `0700` uncapped | Extends: ensures project ID assignment (only when empty or missing) and sets/updates the hard limit on every resolve and recreated layer |
| `Store.StoreTotals` & `Store.ListVolumes` & `Store.InstanceStoreDetail` | `internal/plugins/container/imagestore/delete.go`, `store.go` | Computes usage with `dirSize()` and hardcodes `CapsEnforced: false` | Extends: reports `CapsEnforced` from `projquota.Probe`, and reads `Used` from `projquota.ReadUsage` for folders carrying a project ID when enforced (keeping `dirSize()` fallback only for folders without a project ID or when probe is not enforced) |
| `container-boot` QEMU proof | `internal/le/test/qemu/containerboot.go`, `actions.go` | Builds a seeded appliance image, boots in QEMU, queries `show doctor` over SSH | Extends pattern: adds sibling `container_store.go` (`container-store` verb in `actions.go`) and `test/appliance/container-store-qemu.ci` booting a seeded image with a capped container and proving quota enforcement and `caps-enforced: true` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Before you write code in a subsystem | the door every change reads | "3. Grep for the pattern that already exists before you design one" | agrees | Extends `projquota`, `kernelcap`, `storeDoctorChecks`, `KeyContainerProjectID`, and `config_snapshot.go` (Existing Mechanisms) |
| `docs/architecture/container/image-store.md` | Where it is today | anchored to `doctor_store.go`, `imagestore/*`; a page this spec modifies | "By the 2026-11-17 owner ruling, Phase 6 capped storage" | agrees | Implements the deferred Phase 6 items now that both dependencies closed on `main`, and updates this page in the same work |
| `docs/architecture/container/image-store.md` | The data directory and the store layout | `// Design:` page of `layout.go` | "The folder names are the field contract: an appliance in the field holds them" | agrees | Adds no new folder names under `<data-dir>/container/` |
| `docs/architecture/container/operator-surface.md` | S-1. `container instance <name>` | config vocabulary; a page this spec modifies | "deferred post-release" | agrees | Adds the `instance storage` leaf with exact type `uint32 1..1048576` mebibytes, default `256`, matching S-1 |
| `docs/architecture/doctor-and-health-checks.md` | Kernel capabilities: one enrolment, three callers | `// Design:` page of `kernelcap_linux.go` | "A subsystem needs a kernel feature the host can lack." | agrees | `container-quota` probes `projquota.Probe` only when an enabled container instance is configured |
| `docs/architecture/le-tooling.md` | Design decisions | decision row of 2026-12-14 | "For Codex CLI, use the in-process adapter and verified reads. Keep" | agrees | No le tooling or hook code changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision row of 2026-11-23 | "Every engine operation names the message it carries or `none` with a" | agrees | No engine wire operation or event delivery policy changes; state store uses existing registered KeyContainerProjectID |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision row of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow;" | agrees | No engine wire operation or event delivery policy changes; state store uses existing registered KeyContainerProjectID |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision row of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one" | agrees | No engine wire operation or event delivery policy changes; state store uses existing registered KeyContainerProjectID |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision row of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule:" | agrees | No engine wire operation or event delivery policy changes; state store uses existing registered KeyContainerProjectID |
| `docs/architecture/address-group-owner.md` | Design decisions | decision row of 2026-12-11 | "Replace `firewall domain-group` with an address group: a list fed by" | agrees | No address-group config or change-log code changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision row of 2026-12-14 | "Move the bounded change log for sourced address groups from" | agrees | No address-group config or change-log code changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "A commit fails when it configures a feature that programs only the" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-04 | "Egress export chains configure next-hop rewriting through one" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged`" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`," | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-04 | "Explicit next-hop addresses in" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-26 | "Ze always starts. The configuration of one service never makes" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-14 | "Keep existing plugin failure handling. This supersedes both plugin" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-18 | "The two reactor commands that write to a peer's session under the" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision row of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | No BGP, VPP, firewall, policy, authz, MPLS, or plugin failure-handling rule changes |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope," | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-11-30 | "A pipe operation works on the answer of the command before it. It may" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-06 | "In `\| text` and `\| table` output, a record holding scalar keys" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC address, and" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay:" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-07 | "`\| status` and `\| summary` are standard pipe commands across" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-07 | "Human rendering (`\| text` and `\| table`) fits the terminal" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-08 | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-11-24 | "`peer` vs `address` field names across all five `show bgp` peer-row" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-17 | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-09 | "Every command that has `\| limit` keys declares one default selector:" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-09 | "When the one word typed after a command names a view that command" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-09 | "A word left over after a command's declared grammar, and after the" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-10 | "Every command declares, for each of its `\| limit` keys, the type of" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-10 | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its own" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-10 | "A command may not register a view (a pipe operation or a pipe alias" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-11 | "A configured object whose name is the word of a child command, below" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-12 | "The one word typed after `show bgp rib` is an IP form and only an IP" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-12 | "`\| limit` is pre-processing: it narrows the command's own data, in" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-14 | "The BGP peers are their own subject, `show bgp peer`, singular as" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-14 | "`show bgp peer` answers the peer rows themselves, a list, not the" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-14 | "`show bgp \| summary` answers the BGP summary as the summary command" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-14 | "the state cell of each peer of" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-15 | "A transition row of `show bgp peer \| history` names the configured" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-19 | "On `show bgp peer`, the default key is `name`. `show bgp peer Check`" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-19 | "Thomas said (voice-transcribed) “we also want to be able to filter" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-19 | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | decision row of 2026-12-19 | "On `show bgp peer`, `name` selects a configured name only. A remote" | agrees | No command path, pipe operator, or JSON key naming rule changes; show container store and show container volume list keep their existing kebab-case keys |
| `docs/architecture/testing/interop.md` | Design decisions | decision row of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel" | agrees | No Docker interop suite changes; capped storage proof runs in `./le test qemu container-store` |
| `docs/architecture/testing/interop.md` | Design decisions | decision row of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has" | agrees | No Docker interop suite changes; capped storage proof runs in `./le test qemu container-store` |
| `docs/architecture/testing/interop.md` | Design decisions | decision row of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4. Thomas chose" | agrees | No Docker interop suite changes; capped storage proof runs in `./le test qemu container-store` |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk" | agrees | The container store consumes the build-formatted, grown metadata_csum/prjquota /perm partition and never formats, repairs, or grows partitions |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-28 | "The ext4 format of the persistent partition carries metadata" | agrees | The container store consumes the build-formatted, grown metadata_csum/prjquota /perm partition and never formats, repairs, or grows partitions |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers) installs the" | agrees | The container store consumes the build-formatted, grown metadata_csum/prjquota /perm partition and never formats, repairs, or grows partitions |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-11-29 | "An installer never reformats the persistent partition without telling" | agrees | The container store consumes the build-formatted, grown metadata_csum/prjquota /perm partition and never formats, repairs, or grows partitions |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-12-18 | "The partition table of an appliance disk is grown in an order that" | agrees | The container store consumes the build-formatted, grown metadata_csum/prjquota /perm partition and never formats, repairs, or grows partitions |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision row of 2026-12-20 | "The appliance persistent partition (/perm) is formatted at image" | agrees | The container store consumes the build-formatted, grown metadata_csum/prjquota /perm partition and never formats, repairs, or grows partitions |
| `standards/rfc/short/rfc7235.md` | Compliance Checklist | derived governing standard (from `internal/plugins/container/registry/rfc7235_challenge_test.go`) | "[RFC7235-2.1-1] [MUST] Authentication parameters are name=value pairs, where the name token is matched case-insensitively, and each parameter name MUST only occur once per challenge." | agrees | Capped storage does not touch HTTP registry authentication or challenge parsing under `internal/plugins/container/registry/` |
| `standards/rfc/short/rfc9110.md` | Compliance Checklist | derived governing standard (obsoletes `rfc7235`) | "[RFC9110-11.2-1] [MUST] Authentication parameters are name/value pairs, where the name token is matched case-insensitively and each parameter name MUST only occur once per challenge." | agrees | Reference summary only (out of scope per 2026-12-11 ruling); capped storage does not touch HTTP authentication or `internal/plugins/container/registry/` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config validation, daemon start, and reload: `container-quota` kernel capability (`kernelcap.MustRegister`) checks `projquota.Probe` on the data directory whenever an enabled container instance is configured.
- Container resolve and layer clear: `Store.Resolve` and `Store.ClearLayer` assign/read project IDs and apply hard block limits.
- Operator inspection and doctor: `show container store`, `show container volume list`, `show container list | extensive`, and `container-storage-usage` doctor check (order 797).

### Transformation Path
1. **Capability probe (`container-quota`):** finds the data directory via `paths.DefaultDataDir()`, walks up to the nearest existing ancestor if `<data-dir>/container` does not yet exist, and calls `projquota.Probe`. `StateEnforced` maps to `StatePresent`; `StateNotEnforced` and `StateNoFeature` map to `StateAbsent` with the exact remediation (`export ZE_DATA_DIR=<ext4-with-prjquota>`); `StateUnknown` maps to `StateUnknown` carrying `status.Reason`.
2. **Project ID allocation (`imagestore/quota.go`):** protected by a mutex inside `Store` (serialized across concurrent resolves in one process). Reads the 4-byte big-endian counter from `meta/container/project-id` (`zefs.KeyContainerProjectID`); initializes at `projectIDBase` (`1000`, leaving low IDs untouched for any host use) when absent. Loops incrementing candidate ID, checking `projquota.ReadUsage(storePath, candidate)` — skips any candidate with non-zero `UsedBytes` or non-zero `LimitBytes` — then persists the next counter via `StatePut` before assigning the folder.
3. **Folder quota enforcement (`applyFolderCap`):** calls `projquota.ReadProject(folder)`. If project ID is `0`, allocates a new ID and calls `projquota.AssignProject(folder, id)` (only succeeds on empty folders — newly created layer/volume folders are always empty; an existing non-empty folder with ID `0` returns an actionable operator error refusing to run uncapped). Then calls `projquota.SetLimit(storePath, id, uint64(sizeMiB)<<20)` so resizing a cap in config takes effect on the next resolve or clear.
4. **Layer clear (`ClearLayer`):** moves the layer folder to staging and removes it, recreates an empty `0700` folder, and runs `applyFolderCap` with the instance's configured `storageMebibytes`.
5. **Usage & full-storage reporting:** `StoreTotals`, `ListVolumes`, and `InstanceStoreDetail` probe `projquota.Probe(s.path)`. When `StateEnforced`, `StoreTotals.CapsEnforced` is `true`, and each folder whose `ReadProject` returns a non-zero ID reports `Used` from `projquota.ReadUsage` (`UsedBytes`). The runtime check `container-storage-usage` (order 797) flags any capped writable layer or declared volume where `LimitBytes > 0 && UsedBytes >= LimitBytes` with `doctor-container-storage-full` (warning, naming the instance/volume, usage/limit, and fix: `ze clear container layer name <instance>` for a layer or `set container instance <instance> volume <vol> size <SIZE>` for a volume).
6. **Non-enforcing hosts:** when `projquota.Probe` is not `StateEnforced`, `StoreTotals.CapsEnforced` stays `false` and usage stays measured via `dirSize()`. No fallback "measured cap" is ever substituted for kernel enforcement.

### Design

| Topic | Decision |
|-------|----------|
| Project ID base & counter | Start at `1000` (4-byte counter at `meta/container/project-id`), persist next ID via `StatePut` before returning, skip IDs with existing usage or limit |
| Project ID lookup | Always read directly from the folder via `projquota.ReadProject(dir)` (`FS_IOC_FSGETXATTR`); never maintain a second state-store map of folder -> ID |
| Existing non-empty uncapped folder | If an existing folder has `projectID == 0` and is non-empty when quota is enforced, refuse with an operator error naming the folder and remediation (`ze clear container layer name <inst>` or delete/recreate volume) rather than silently running uncapped |
| `CAP_SYS_RESOURCE` guard | Keep `CAP_SYS_RESOURCE` absent from `defaultCapabilities` and `capabilityAddNames` (`config_grants.go`), verified by unit test |
| `container-quota` probe path | Probe `paths.DefaultDataDir()` (walking up to nearest existing parent when not yet created) so `ze doctor` and `ze config validate` work before the store folder exists |
| `container-quota` codes | `doctor-container-kernel-quota-unavailable` (`StateAbsent`) and `doctor-container-kernel-quota-unknown` (`StateUnknown`), registered in `doctor_store.go` |
| `container-storage-usage` check | Runtime doctor check at order `797`, reporting `doctor-container-storage-full` (warning) when a layer or volume reaches its hard limit (`UsedBytes >= LimitBytes`) |
| `ClearLayer` cap preservation | Always assigns a fresh project ID and applies the current `storageMebibytes` limit to the recreated empty layer folder |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Container plugin ↔ State store (`meta/container/project-id`) | SDK `StateGet` / `StatePut` via existing `engineLink` | No |
| Image store ↔ `internal/core/projquota` | Direct Go calls (`Probe`, `ReadProject`, `AssignProject`, `SetLimit`, `ReadUsage`) | No |
| `internal/core/projquota` ↔ Linux kernel | `quotactl_fd(2)` and `FS_IOC_FSGETXATTR`/`FS_IOC_FSSETXATTR` ioctls | No |
| Host config / operator surface ↔ `container-quota` | `kernelcap.MustRegister` (order 791) | No |

### Changed-Wire Census

**Search evidence:** searched `internal/plugins/container/`, `pkg/zefs/`, `internal/core/projquota/`, and `internal/le/test/qemu/` for `KeyContainerProjectID`, `CapsEnforced`, `StorageMebibytes`, `doctor-container-kernel-quota`, `doctor-container-storage-full`, and `container-store`. Positive control: `CapsEnforced` hits `imagestore/delete.go` `StoreTotals` and `storeseam_operations.go` `StoreTotals`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `meta/container/project-id` | writer | `internal/plugins/container/imagestore/quota.go` `allocateProjectID` | Registered in `pkg/zefs/keys.go` `KeyContainerProjectID`, granted in `imagestore/register.go` `init()` | Newly used: 4-byte big-endian uint32 counter |
| `meta/container/project-id` | reader | `internal/plugins/container/imagestore/quota.go` `allocateProjectID` | Same key grant in `imagestore/register.go` `init()` | Newly used: reads counter before incrementing |
| ext4 `i_projid` / `FS_XFLAG_PROJINHERIT` | writer | `internal/core/projquota/quota_linux.go` `AssignProject` | Existing `projquota` leaf | Reused unchanged |
| ext4 `i_projid` / `FS_XFLAG_PROJINHERIT` | reader | `internal/core/projquota/quota_linux.go` `ReadProject` | New helper using `FS_IOC_FSGETXATTR` | Added so folder IDs are read from ext4 with no second map |
| `show container store` JSON | writer | `internal/plugins/container/imagestore/delete.go` `StoreTotals` | Field `caps-enforced` already exists | Preserved shape; `caps-enforced` flips to `true` when enforced |
| `show container store` JSON | reader | CLI/API operators and `internal/le/test/qemu/container_store.go` | Existing command surface (`show container store`) | Unchanged keys; reads `caps-enforced` and `layers[].used` |
| `show container volume list` JSON | writer | `internal/plugins/container/imagestore/delete.go` `ListVolumes` | Fields `size`, `used`, `state` already exist | Preserved shape; `used` reads kernel quota when enforced |
| `show container volume list` JSON | reader | CLI/API operators and `internal/le/test/qemu/container_store.go` | Existing command surface (`show container volume list`) | Unchanged keys; reads `used` from kernel quota when enforced |
| `ze-container-conf.yang` (`instance storage`) | writer | `internal/plugins/container/yang/ze-container-conf.yang` (`leaf storage`) | `imagestore/config_snapshot.go` `leafStorage` already expects `storage` | Extended: adds `uint32 1..1048576` mebibytes, default `256` |
| `ze-container-conf.yang` (`instance storage`) | reader | `internal/plugins/container/config.go` (`instanceConfig.storageMiB`) and `imagestore/config_snapshot.go` `parseConfiguredInstance` | `ResolveRequest.StorageMebibytes` already exists in `storeseam.go` | Wires parsed leaf through to `Resolve` |

### Integration Points
- `internal/core/projquota/quota_linux.go`, `quota_other.go` - `ReadProject`.
- `internal/plugins/container/yang/ze-container-conf.yang`, `config.go`, `container.go` - `instance storage` leaf and `ResolveRequest.StorageMebibytes`.
- `internal/plugins/container/imagestore/{quota,resolve,generations,delete,store}.go` - ID allocation, cap enforcement, live `CapsEnforced`, quota `ReadUsage`.
- `internal/plugins/container/kernelcap_linux.go`, `doctor_store.go`, `storeseam_operations.go` - `container-quota` enrolment, `container-storage-usage` check, 3 new diagnostic codes.
- `internal/le/test/qemu/{actions,container_store}.go`, `test/appliance/container-store-qemu.ci` - `container-store` QEMU proof.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | `imagestore` delegates all kernel quota calls to `internal/core/projquota`; no raw `quotactl` or `ioctl` in plugin code |
| No unintended coupling (components stay isolated) | Yes | `container` runtime talks to `imagestore` through existing `Store` / `StoreChecker` / `StoreDetail` / `ImageOperations` seams |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `KeyContainerProjectID`, `projquota`, `kernelcap.MustRegister`, `storeDoctorChecks`, and `imagestore/config_snapshot.go` `leafStorage` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No packet/wire buffer path touched |
| Registration over hardcoding, outbound | Yes | `container-quota` registers via `kernelcap.MustRegister`; `container-storage-usage` and 3 codes register from `doctor_store.go` |
| Registration over hardcoding, inbound | Yes | No central switch, doctor table, or command table edited outside `internal/plugins/container` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Appliance `/perm` provides `metadata_csum` + `prjquota`-enabled ext4 | `docs/architecture/appliance/on-device-installer.md` (closed `5968aa892a` and `9b6e1bc6eb`), verified by `storage-grow-qemu.ci` reporting `project-quota: "enforced"` | Appliance caps cannot be enforced | Already confirmed on `main`; re-verified by `test/appliance/container-store-qemu.ci` | confirmed |
| A-2 | `FS_IOC_FSGETXATTR` reads back the `ProjID` written by `AssignProject` even on non-empty folders | Linux `fs/ext4/ioctl.c` `ext4_ioctl_getxattr` (same ioctl `AssignProject` calls) | `ReadProject` could not recover a folder's ID across restarts | `TestReadProjectMatchesAssignedID` PASS (`15.77s`) in QEMU guest on `7.3.0-ze` | confirmed |
| A-3 | Capped containers cannot bypass hard quota limits because `CAP_SYS_RESOURCE` is absent | `internal/plugins/container/config_grants.go` omits `CAP_SYS_RESOURCE` from `defaultCapabilities` and `capabilityAddNames` | Container could write past configured cap | `TestNoCapSysResourceInContainerCapabilities` PASS and `./le test qemu container-store` PASS (`APPLIANCE-CONTAINER-STORE-QEMU: PASS`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Non-appliance distribution hosts lack `prjquota` mount option on `/var/lib/ze` | `container-quota` probe reports `StateAbsent` or `StateUnknown` | Refuse config cleanly with exact diagnostic code and `ZE_DATA_DIR` fix; never substitute a fake cap |
| R-2 | Pre-existing non-empty layer/volume folder upgraded from uncapped store has `projectID == 0` | `AssignProject` refuses with `ErrFolderNotEmpty` | Return actionable operator error naming folder and clear/recreate command |
| R-3 | Concurrent `Resolve` calls race on `meta/container/project-id` counter | Duplicate project ID assigned to two folders | Serialize allocation under a `Store.quotaMu` mutex inside `imagestore` and verify candidate ID via `ReadUsage` |
| R-4 | A container runs with `storage` reduced below current usage | `UsedBytes >= LimitBytes` immediately after `SetLimit` | Kernel refuses further writes with `EDQUOT`, and `container-storage-usage` reports `doctor-container-storage-full` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Containers could exceed configured disk limits, or fail to start on hosts without `prjquota` (intended when enabled containers exist) |
| How is it reverted? | Revert commits; existing layer/volume folders keep their data and stay readable without quota enforcement |
| Who else touches this path? | `internal/plugins/container`, `internal/plugins/container/imagestore`, `internal/core/projquota`, `internal/le/test/qemu` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `set container instance <name> storage <MiB>` | → | `ze-container-conf.yang` → `config.go` → `ResolveRequest.StorageMebibytes` → `imagestore.Store.Resolve` → `applyFolderCap` | `TestInstanceStorageConfigAndResolve` |
| `ze doctor` / `ze config validate` with enabled container on non-quota host | → | `kernelcap.MustRegister` (`container-quota`) → `projquota.Probe` | `TestContainerQuotaCapabilityStates` |
| `show doctor` when layer/volume hits cap | → | `storeDoctorChecks` (`container-storage-usage`) → `projquota.ReadUsage` | `TestContainerStorageUsageDoctorCheck` |
| `show container store` / `show container volume list` | → | `StoreTotals` / `ListVolumes` → `projquota.Probe` & `projquota.ReadUsage` | `TestStoreTotalsAndVolumesReportQuota` |
| End-to-end appliance boot with capped container | → | `./le test qemu container-store` | `test/appliance/container-store-qemu.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 (former AC-15) | A container instance is configured with `storage <MiB>` (default `256`) and/or a volume with `size <MiB>` (default `64`) on an ext4 filesystem enforcing project quota | The store allocates distinct non-zero project IDs from `meta/container/project-id`, assigns them with inherit flag, sets the hard block limit in bytes (`MiB << 20`), and the kernel refuses writes past either cap with `EDQUOT`. `ClearLayer` recreates the layer with a project ID and the configured limit. Updating `storage` or `volume size` applies the new limit on the next resolve without losing data | A folder already carrying a non-zero project ID reuses its ID; usage reported by `ReadUsage` is rounded to filesystem blocks |
| AC-2 (former AC-16) | A config contains an enabled container instance on a host whose data directory filesystem cannot enforce project quota (`StateNotEnforced`, `StateNoFeature`, or `StateUnknown`) | `container-quota` reports `doctor-container-kernel-quota-unavailable` (absent) or `doctor-container-kernel-quota-unknown` (unknown) with the exact `ZE_DATA_DIR` / kernel-log fix, and validate, start, and reload refuse the config. No measured fallback cap is used | Configs with no enabled container instance do not probe `container-quota` and are not refused |
| AC-3 (former AC-22) | `test/appliance/container-store-qemu.ci` (`./le test qemu container-store`) builds and boots a real appliance image with an enabled capped container and volume | `show container store | json` reports `caps-enforced: true`, `show doctor | json` reports no `container-quota` failure, writing past the layer or volume cap fails with quota exceeded, and a healthy container within cap survives reboot | None |
| AC-4 | A container's writable layer or declared volume reaches its configured hard limit (`UsedBytes >= LimitBytes`) | `container-storage-usage` (order 797) reports a warning under `doctor-container-storage-full` naming the instance/volume, used/limit bytes, and exact remediation command (`ze clear container layer name <instance>` or `set container instance <instance> volume <vol> size <SIZE>`) | Below limit reports no finding |
| AC-5 | Existing `CAP_SYS_RESOURCE` check | Neither `defaultCapabilities` nor `capabilityAddNames` in `config_grants.go` include `CAP_SYS_RESOURCE`, preventing capped containers from bypassing hard limits (`docs/architecture/appliance/on-device-installer.md`, closed `5968aa892a`) | None |
| AC-6 | Pre-existing non-empty layer or volume folder with `projectID == 0` when quota is enforced | `Resolve` refuses with an operator error naming the folder and remediation rather than silently starting uncapped | Empty folders are assigned a project ID cleanly |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Sets `storage 64` and `volume data size 32` on a container and writes past the limit | YANG config → `imagestore` quota allocation → Linux `projquota` → `EDQUOT` and `doctor-container-storage-full` | `test/appliance/container-store-qemu.ci` |
| 2 | Enables a container on a host whose `/var/lib/ze` lacks `prjquota` | `container-quota` probe → `doctor-container-kernel-quota-unavailable` refusal with `ZE_DATA_DIR` fix | `TestContainerQuotaCapabilityStates` |
| 3 | Inspects `show container store` and `show container volume list` on an appliance | `StoreTotals` (`caps-enforced: true`) and `ListVolumes` reading kernel quota usage | `test/appliance/container-store-qemu.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestReadProjectMatchesAssignedID` (`internal/core/projquota`) | Guest integration: `ReadProject` returns `0` before assignment and the assigned ID after `AssignProject` (including on a non-empty folder, A-2) | |
| `TestReadProjectUnsupportedOffLinux` (`internal/core/projquota`) | Returns `ErrUnsupported` on `!linux` | |
| `TestInstanceStorageConfigAndResolve` (`internal/plugins/container`) | `instance storage` YANG range `1..1048576`, default `256`, parsed into `instanceConfig.storageMiB` and forwarded to `ResolveRequest.StorageMebibytes` | |
| `TestNoCapSysResourceInContainerCapabilities` (`internal/plugins/container`) | `CAP_SYS_RESOURCE` absent from `defaultCapabilities` and `capabilityAddNames` (AC-5, A-3) | |
| `TestContainerQuotaCapabilityStates` (`internal/plugins/container`) | `StateEnforced` → `StatePresent`; `StateNotEnforced`/`StateNoFeature` → `StateAbsent` with `doctor-container-kernel-quota-unavailable`; `StateUnknown` → `StateUnknown` with `doctor-container-kernel-quota-unknown`; disabled-only configs skip probe (AC-2) | |
| `TestAllocateProjectIDSkipsUsedIDs` (`internal/plugins/container/imagestore`) | Allocates from `meta/container/project-id` starting at `1000`, skips IDs with non-zero usage or limit, persists next counter before returning, safe under concurrency (AC-1, R-3) | |
| `TestApplyFolderCapAssignsAndResizes` (`internal/plugins/container/imagestore`) | Assigns ID on empty folder with `projectID == 0`, reuses existing non-zero ID, calls `SetLimit` with `MiB << 20`, refuses non-empty folder with `projectID == 0` (AC-1, AC-6) | |
| `TestClearLayerReappliesCap` (`internal/plugins/container/imagestore`) | Recreated layer folder after `ClearLayer` receives a project ID and configured `storageMebibytes` limit (AC-1) | |
| `TestStoreTotalsAndVolumesReportQuota` (`internal/plugins/container/imagestore`) | `CapsEnforced` follows `projquota.Probe`; `Used` comes from `ReadUsage` when enforced and `dirSize()` otherwise (AC-1, AC-3) | |
| `TestContainerStorageUsageDoctorCheck` (`internal/plugins/container`) | Reports `doctor-container-storage-full` warning when `UsedBytes >= LimitBytes`, naming instance/volume and exact fix; silent below limit (AC-4) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `instance storage` | `1..1048576` MiB | `1` MiB, `1048576` MiB | `0` (refused by YANG) | `1048577` (refused by YANG) |
| `volume size` | `1..1048576` MiB | `1` MiB, `1048576` MiB | `0` (existing YANG refusal) | `1048577` (existing YANG refusal) |
| Project ID counter | `1000..MaxUint32` | `1000`, `MaxUint32` | `0` (never allocated) | Wraparound refused with operator error |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `container-store-qemu` | `test/appliance/container-store-qemu.ci` | Wraps `./le test qemu container-store`: boots an appliance image with a capped container and volume, checks `caps-enforced: true`, proves write past cap fails with quota error, checks `doctor-container-storage-full`, and verifies survival across reboot (AC-1, AC-3, AC-4) | |

## Subsystems changed
- `internal/core/projquota/` - `ReadProject` helper (`quota_linux.go`, `quota_other.go`, guest test)
- `internal/plugins/container/` - `container-quota` kernel enrolment, `container-storage-usage` doctor check, 3 codes, `instanceConfig.storageMiB`, `CAP_SYS_RESOURCE` regression test
- `internal/plugins/container/imagestore/` - project ID allocation (`quota.go`), enforcement on `Resolve` and `ClearLayer`, live `CapsEnforced` and `ReadUsage` reporting
- `internal/plugins/container/yang/` - `instance storage` configuration leaf
- `internal/le/test/qemu/` - `container-store` QEMU proof action

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/container/yang/ze-container-conf.yang` (`instance storage`) |
| YANG validation constraints | Yes | `type uint32 { range "1..1048576"; }`, `units "mebibytes"`, `default 256` |
| YANG custom validators | No | Standard range covers all bounds |
| CLI commands/flags | No | Reuses existing `show container store`, `show container volume list`, `show container list | extensive` |
| CLI grammar (keyword before value) | No | No new command added |
| Editor autocomplete | Yes | Derived automatically from `ze-container-conf.yang` |
| Functional test for new RPC/API | Yes | `test/appliance/container-store-qemu.ci` |
| Pipe completeness | No | Existing JSON shapes preserved |
| Env var registration | No | Reuses existing `ze.data.dir` |
| Doctor check for runtime dependencies | Yes | `container-quota` (order 791), `container-storage-usage` (order 797) |
| Doctor code per problem class | Yes | `doctor-container-kernel-quota-unavailable`, `doctor-container-kernel-quota-unknown`, `doctor-container-storage-full` |
| Prometheus counters/metrics | No | Out of scope; `show container store` exposes totals |
| BGP family surface (new SAFI / capability / attribute) | No | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/containers.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/containers.md` (`instance storage`) |
| 3 | CLI command added/changed? | No | Existing commands gain enforced values only |
| 4 | API/RPC added/changed? | No | Existing shapes kept |
| 5 | Plugin added/changed? | No | Existing container plugin extended |
| 6 | Has a user guide page? | Yes | `docs/guide/containers.md`, `docs/guide/health-checks.md` |
| 7 | Wire format changed? | No | No wire format changed |
| 8 | Plugin SDK/protocol changed? | No | Reuses `StateGet`/`StatePut` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Not an RFC protocol feature |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/qemu-integration.md` (`container-store` action) |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `docs/architecture/container/image-store.md`, `docs/architecture/container/operator-surface.md`, `docs/architecture/doctor-and-health-checks.md` |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/doctor-and-health-checks.md` (new `container-quota` capability and `container-storage-usage` check) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/container/image-store.md`, `docs/architecture/container/operator-surface.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/containers.md` |

## Design presentation

### What changes

Capped storage turns on Linux ext4 project-quota enforcement for container writable layers and persistent volumes using the `projquota` leaf and the build-formatted, grown `/perm` partition (`docs/architecture/appliance/on-device-installer.md`, closed `5968aa892a` and `9b6e1bc6eb`). Operators configure `instance storage` (default `256` MiB) beside `volume size` (default `64` MiB). Hosts whose data directory cannot enforce project quotas refuse enabled container configurations through `container-quota`, and layers/volumes hitting their cap emit `doctor-container-storage-full`.

### Before and after

1. `container instance app`: before, no `storage` leaf in YANG and writable layers are uncapped; after, `storage` defaults to `256` MiB (`1..1048576`) and both writable layers and volumes are hard-capped by Linux ext4 project quotas.
2. `show container store | json`: before, `caps-enforced: false` and `dirSize()` walk; after, `caps-enforced: true` when enforced and exact `projquota.ReadUsage` figures.
3. Host without `prjquota`: before, containers start uncapped; after, `container-quota` refuses with `doctor-container-kernel-quota-unavailable` (or `-unknown`) and names `ZE_DATA_DIR`.
4. Full layer/volume: before, silent until the whole filesystem fills; after, `EDQUOT` on write and `doctor-container-storage-full` warning naming the clear/resize fix.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Track folder → project ID in a second state-store map | Risk of drift after restarts/crashes; ext4 stores `i_projid` directly on the folder (`ReadProject`) |
| Fall back to periodic `dirSize()` enforcement on hosts without `prjquota` | Owner ruled kernel-enforced caps only; no measured fake cap |
| Call `projquota.Enable` from `imagestore` at startup | Appliance `/perm` already stores `prjquota` at build; `imagestore` never mutates mount/quota state |
| Allow `CAP_SYS_RESOURCE` on capped containers | Bypasses hard quota limits (`docs/architecture/appliance/on-device-installer.md`, closed `5968aa892a`) |

### Documents departed from
none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Enforce `container-quota` refusal on every host with an enabled container instance (including dev hosts whose `/var/lib/ze` is not on a `prjquota` ext4 filesystem) | (a) Hard refusal via `container-quota` (`StateAbsent` → error) matching the 2026-11-17 design, recommended; (b) Soft warning (`Degrades`) on non-appliance hosts | (a) recommended — matches `docs/architecture/container/image-store.md` deferred Phase 6 design; confirm or override before claiming |
| C-2 | Starting value for `meta/container/project-id` counter | (a) Start at `1000` (avoiding low IDs), skip any ID with existing usage/limit, recommended; (b) Start at `1` | (a) recommended — simple and avoids colliding with any manual host project quota |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `ReadProject` stub/impl in `internal/core/projquota`, add `instance storage` leaf to `ze-container-conf.yang` and `instanceConfig.storageMiB` in `config.go`, wire `container-quota` and `container-storage-usage` codes in `doctor_store.go`.
2. **Phase: Quota allocation & enforcement (`imagestore`)** -- add `imagestore/quota.go` (monotonic counter over `meta/container/project-id`, `ReadProject`/`AssignProject`/`SetLimit` with injectable seam for unit tests), wire into `Resolve` and `ClearLayer`, refuse non-empty uncapped folders.
3. **Phase: Capability, doctor check & reporting** -- enrol `container-quota` (order 791) in `kernelcap_linux.go`, add `container-storage-usage` (order 797) in `doctor_store.go`, replace hardcoded `CapsEnforced: false` and wire `projquota.ReadUsage` into `StoreTotals`, `ListVolumes`, and `InstanceStoreDetail`.
4. **Phase: QEMU proof & docs** -- add `./le test qemu container-store` (`internal/le/test/qemu/container_store.go`) and `test/appliance/container-store-qemu.ci`, run unit tests + guest `projquota.test` (`ReadProject`) + `container-store` QEMU proof, and update `docs/architecture/container/{image-store,operator-surface}.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/testing/qemu-integration.md`, `docs/guide/{containers,health-checks}.md`, and `features/containers.md`.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 has producing code and a passing test |
| No duplicate quota syscalls | Only `internal/core/projquota` calls `quotactl_fd` or `FS_IOC_FS*XATTR` |
| Fail-closed | `StateUnknown` never reads as `StatePresent`; non-empty uncapped folders refuse cleanly |
| `CAP_SYS_RESOURCE` | Absent from `defaultCapabilities` and `capabilityAddNames` |
| Concurrency | Project ID allocation is mutex-serialized and persists before assignment |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `ReadProject` in `internal/core/projquota` | Guest test `TestReadProjectMatchesAssignedID` |
| `instance storage` leaf & config wiring | `TestInstanceStorageConfigAndResolve` |
| Quota allocation, enforcement, clear & reporting | `./le test unit pkg path ./internal/plugins/container/imagestore/` |
| `container-quota` & `container-storage-usage` | `./le test unit pkg path ./internal/plugins/container/` |
| End-to-end appliance proof | `test/appliance/container-store-qemu.ci` (`./le test qemu container-store`) |
| Docs accurate | `./le doc check all` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Resource exhaustion | Hard project quota blocks unbounded writes on layers and volumes; counter overflow fails closed |
| Capability bypass | `CAP_SYS_RESOURCE` stays absent from container capabilities |
| Symlink/path safety | Every folder access stays inside `os.Root` |
| Fail-open state | `StateUnknown` refuses via `container-quota`, never reports `caps-enforced: true` |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read source in Current Behavior |
| Lint failure | Fix inline |
| Functional/QEMU test fails | Check AC and guest image key |
| 3 fix attempts failed | STOP and ask the user |

## Design Insights

- Because `imagestore/config_snapshot.go` already parses `leafStorage` with default `256` MiB and `pkg/zefs/keys.go` already registers/grants `meta/container/project-id`, the smallest possible change completes the entire deferred Phase 6 design without adding any new store keys or folder layout changes.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Read project IDs from ext4 via `projquota.ReadProject` | Maintain a second state-store map of folder -> ID | Single source of truth; zero drift across restarts or manual clears |
| Refuse non-empty uncapped folders (`projectID == 0`) | Silently skip or run uncapped | Kernel only applies project inheritance to newly created entries |
| Hard refusal via `container-quota` when quota is unavailable | Soft warning or measured fallback | Matches the 2026-11-17 owner ruling for kernel-enforced caps |

## Known Limitations
- Pre-existing non-empty layer/volume folders written before capped storage require clearing (`ze clear container layer name <instance>`) or recreating the volume before quota enforcement can apply.
- On non-Linux builds, `projquota` returns `ErrUnsupported` / `StateUnknown`.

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
- [ ] Scoped unit tests and `./le test qemu container-store` pass
- [ ] Feature code integrated, not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` / QEMU tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- `internal/core/projquota/` (`724d674fba`): added `ReadProject(dir string) (uint32, error)` using `FS_IOC_FSGETXATTR` on Linux (`quota_linux.go`) and returning `0, ErrUnsupported` off Linux (`quota_other.go`), with guest test `TestReadProjectMatchesAssignedID` (`quota_integration_linux_test.go`) and non-Linux test `TestReadProjectUnsupportedOffLinux` (`quota_other_test.go`).
- `internal/plugins/container/yang/ze-container-conf.yang`, `config.go`, `supervise.go` (`724d674fba`): added `instance storage` (`uint32 1..1048576` mebibytes, default `256`), parsed into `instanceConfig.storageMiB`, compared in `instanceConfigEqual`, and passed into `ResolveRequest.StorageMebibytes` in `supervisor.startLocked`.
- `internal/plugins/container/imagestore/` (`03abee10ca`): added `quota.go` (`quotaOps`, `realQuotaOps`, mutex-serialized `allocateProjectID` over `meta/container/project-id` starting at `1000` with `projectIDProbeLimit = 10000`, `applyFolderCap`, `folderUsage`, `CheckStorageUsage`), wired `applyFolderCap` outside `withRoot` in `resolve.go` (`readyAnswer`) and `generations.go` (`ClearLayer`), replaced hardcoded `CapsEnforced: false` with live `projquota.Probe` and `folderUsage` in `delete.go` (`ListVolumes`, `StoreTotals`) and `store.go` (`InstanceStoreDetail`), and added `StoreUsageChecker` / `StorageUsageFinding` in `storeseam_operations.go`.
- `internal/plugins/container/kernelcap_linux.go`, `doctor_store.go` (`724d674fba`, `52e902c009`): enrolled `container-quota` (order `791`, `CONFIG_QUOTA`) probing `paths.DefaultDataDir()` via `probeQuotaDir`, added `container-storage-usage` (order `812`, `DoctorPhaseRuntime`, `doctor-container-storage-full`), and registered `doctor-container-kernel-quota-unavailable`, `doctor-container-kernel-quota-unknown`, and `doctor-container-storage-full`.
- `internal/le/test/qemu/container_store.go`, `actions.go`, `internal/test/containerprobe/fill.go`, `test/appliance/container-store-qemu.ci` (`1730b3f2d0`, `1722bacd9b`): added `./le test qemu container-store` proving Boot 1 (fetch, `caps-enforced: true`, layer/volume byte caps, clean doctor, `EDQUOT` on fills past layer and volume caps, `doctor-container-storage-full`, `clear container layer`) and Boot 2 (reboot persistence on same disk image).
- `plan/post-release/features/spec-container-8-capped-storage.md` (`1730b3f2d0`, `2135187fa5`): confirmed `A-2` and `A-3`.
- Closure edits: updated `features/containers.md` to bare stem `spec-container-8-capped-storage` with Phase 4 QEMU proof and source anchors; updated stale comment in `test/parse/container-schema-accepts.ci`; added `website/changes/fragments/container-8-capped-storage.md`.

### Bugs Found/Fixed
- `1722bacd9b` (`internal/le/test/qemu/container_store.go`): `judgeContainerVolume` and `judgeContainerRunning` originally unmarshaled `show container volume list | json` and `show container list | json` as wrapped objects instead of bare JSON arrays; fixed both decoders and `container_store_test.go`.

### Documentation Updates
- `docs/architecture/container/image-store.md` (`52e902c009`): updated status, doctor codes table, `quota.go` and `projquota.ReadProject` source anchors.
- `docs/architecture/container/operator-surface.md` (`52e902c009`): marked `instance storage` implemented in S-1.
- `docs/architecture/doctor-and-health-checks.md` (`52e902c009`): added `container-storage-usage` (order `812`) and `container-quota` (order `791`) with source anchors.
- `docs/architecture/testing/qemu-integration.md` (`1730b3f2d0`): documented `./le test qemu container-store` and `test/appliance/container-store-qemu.ci` with source anchors.
- `docs/guide/containers.md` (`52e902c009`): added `storage 256`, live `caps-enforced`, `container-quota` (`791`), and `container-storage-usage` (`812`).
- `features/containers.md` (`52e902c009` + closure edit): updated Doc review, description, and anchors to bare stem `spec-container-8-capped-storage` including Phase 4 QEMU proof.
- `test/parse/container-schema-accepts.ci` (closure edit): updated stale comment in the header notes (no test command or assertion changed).
- `website/changes/fragments/container-8-capped-storage.md` (closure edit): operator news fragment (`topic: Storage`, `feature: containers`, `pages: docs/guide/containers.md`, `compare: none: ...`).
- `./le doc check all`: documentation drift, YANG/handler contract (585 commands), command usage, command help shape (4372 config nodes), source anchors (7424 paths), discovery indexes, hierarchy, coverage baseline, and digest anchors (3198 anchors) all passed. One unrelated pre-existing failure remains in `internal/le/feature/register.go` (`feature check` has no `// ze point:` binding in its package).
- `./le spec citation check`: zero dangling citations to `spec-container-8-capped-storage` (8 unrelated dangling references elsewhere in `plan/`).

### Deviations from Plan
- `container-storage-usage` runs at `Order: 812` in `internal/plugins/container/doctor_store.go` (`storeDoctorChecks`) instead of the drafted `797`, because `container-stopped` already owns `797` in `DoctorPhaseRuntime` (`internal/plugins/container/doctor.go`, `runtimeDoctorChecks`), and `812` follows `orderUnhealthy = 811`. All updated docs reflect `812`.
- `folderCapFix` in `internal/plugins/container/imagestore/quota.go` returns `delete container instance <inst> volume <vol>` for an uncapped non-empty volume (`ErrFolderNotEmpty`), whereas `answerStorageUsage` in `doctor_store.go` returns `set container instance <inst> volume <vol> size <SIZE>` for a full capped volume — matching the two distinct operator remediations.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Spec drafted `container-storage-usage` at order `797` | `container-stopped` already owns order `797` in `DoctorPhaseRuntime` (`doctor.go`, `runtimeDoctorChecks`) | Phase 3 implementation | Assigned order `812` (after `orderUnhealthy = 811`) and updated all docs |
| approach | `features/containers.md` and `test/parse/container-schema-accepts.ci` retained stale `spec-container-8-capped-storage.md` citations after Phase 4 landed | Bare stem `spec-container-8-capped-storage` is required before Commit B removes the spec | Closure citation grep (`git grep -n container-8-capped-storage`) | Updated both files in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `ReadProject(dir string) (uint32, error)` in `internal/core/projquota` | Done | `internal/core/projquota/quota_linux.go` `ReadProject`, `quota_other.go` `ReadProject` | Verified in QEMU guest (`TestReadProjectMatchesAssignedID`) and darwin build |
| `instance storage` leaf (`1..1048576`, default `256`) and `instanceConfig.storageMiB` | Done | `internal/plugins/container/yang/ze-container-conf.yang` `leaf storage`, `config.go` `parseInstance`, `supervise.go` `supervisor.startLocked` | Passed through `ResolveRequest.StorageMebibytes` |
| Monotonic project ID allocation from `meta/container/project-id`, assign/limit, `ClearLayer` reapply | Done | `internal/plugins/container/imagestore/quota.go` `allocateProjectID`, `resolve.go` `readyAnswer`, `generations.go` `ClearLayer` | Starts at `1000`, skips used/limited IDs, persists before assigning |
| `container-quota` capability enrolment with `-unavailable` and `-unknown` codes | Done | `internal/plugins/container/kernelcap_linux.go` `containerKernelCapabilities`, `doctor_store.go` `storeDiagnosticCodes` | Order `791`, probes `paths.DefaultDataDir()` ancestor |
| `container-storage-usage` runtime doctor check and `doctor-container-storage-full` | Done | `internal/plugins/container/doctor_store.go` `storeDoctorChecks`, `imagestore/quota.go` `CheckStorageUsage` | Order `812` (see Deviations) |
| Live `caps-enforced` and `projquota.ReadUsage` reporting | Done | `internal/plugins/container/imagestore/delete.go` `ListVolumes` / `StoreTotals`, `store.go` `InstanceStoreDetail` | `dirSize()` fallback only when unenforced or `projectID == 0` |
| Fulfill deferred AC-15, AC-16, AC-22 and add QEMU proof | Done | `internal/le/test/qemu/container_store.go`, `test/appliance/container-store-qemu.ci` | `APPLIANCE-CONTAINER-STORE-QEMU: PASS` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 (former AC-15) | Done | `TestAllocateProjectIDSkipsUsedIDs`, `TestApplyFolderCapAssignsAndResizes`, `TestClearLayerReappliesCap`, `TestStoreTotalsAndVolumesReportQuota`, `container-store-qemu.ci` | Boot 1 verified `EDQUOT` on layer and volume fills and `clear container layer` |
| AC-2 (former AC-16) | Done | `TestContainerQuotaCapabilityStates` (`kernelcap_linux_test.go`) | Covers `StateEnforced`, `StateNotEnforced`, `StateNoFeature`, `StateUnknown`, `StateUnspecified`, empty `dataDir`, missing child, disabled-only skip |
| AC-3 (former AC-22) | Done | `./le test qemu container-store` (`test/appliance/container-store-qemu.ci`) | `APPLIANCE-CONTAINER-STORE-QEMU: PASS` across Boot 1 and Boot 2 |
| AC-4 | Done | `TestCheckStorageUsageReportsFullFolders`, `TestContainerStorageUsageDoctorCheck`, `container-store-qemu.ci` | Order `812`; warning names instance/volume, used/limit bytes, and fix command |
| AC-5 | Done | `TestNoCapSysResourceInContainerCapabilities` (`config_test.go`) | Neither `defaultCapabilities` nor `capabilityAddNames` includes `CAP_SYS_RESOURCE` |
| AC-6 | Done | `TestApplyFolderCapAssignsAndResizes` (`quota_test.go`) | Refuses `ErrFolderNotEmpty` on `projectID == 0` with actionable operator error |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestReadProjectMatchesAssignedID` | Done | `internal/core/projquota/quota_integration_linux_test.go` | PASS (`15.77s`) in QEMU guest (`7.3.0-ze`) |
| `TestReadProjectUnsupportedOffLinux` | Done | `internal/core/projquota/quota_other_test.go` | PASS (`GOOS=darwin`) |
| `TestInstanceStorageConfigAndResolve` | Done | `internal/plugins/container/config_test.go` | PASS |
| `TestNoCapSysResourceInContainerCapabilities` | Done | `internal/plugins/container/config_test.go` | PASS |
| `TestContainerQuotaCapabilityStates` | Done | `internal/plugins/container/kernelcap_linux_test.go` | PASS |
| `TestAllocateProjectIDSkipsUsedIDs` | Done | `internal/plugins/container/imagestore/quota_test.go` | PASS |
| `TestApplyFolderCapAssignsAndResizes` | Done | `internal/plugins/container/imagestore/quota_test.go` | PASS |
| `TestClearLayerReappliesCap` | Done | `internal/plugins/container/imagestore/quota_test.go` | PASS |
| `TestStoreTotalsAndVolumesReportQuota` | Done | `internal/plugins/container/imagestore/quota_test.go` | PASS |
| `TestContainerStorageUsageDoctorCheck` | Done | `internal/plugins/container/doctor_store_check_test.go` | PASS |
| `container-store-qemu` | Done | `test/appliance/container-store-qemu.ci` | PASS (`APPLIANCE-CONTAINER-STORE-QEMU: PASS`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 33 non-spec files from `724d674fba..2135187fa5` | Done | Verified present and covered by `tmp/review/container-8-capped-storage-bcddb813-ca39-4193-9717-7e21b01d499e.md` |
| `test/parse/container-schema-accepts.ci` | Changed | Closure comment update removing stale `.md` spec citation |
| `website/changes/fragments/container-8-capped-storage.md` | Done | Closure operator news fragment |

### Audit Summary
- **Total items:** 24 (7 Task requirements, 6 ACs, 11 TDD tests)
- **Done:** 24
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (order `812` vs `797`, distinct `folderCapFix` vs `answerStorageUsage` remediation strings)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Enforce per-instance writable layer and per-volume storage caps with Linux ext4 project quotas | QEMU end-to-end test | `./le test qemu container-store` exited 0: `APPLIANCE-CONTAINER-STORE-QEMU: PASS appliance enforces container layer and volume project quotas across writes, doctor, layer clear, and reboot` (Boot 1 steps 1–9, Boot 2 steps 10–12 on same disk) |
| Refuse un-cappable container configurations clearly through `container-quota` | Unit test | `TestContainerQuotaCapabilityStates` PASS in `internal/plugins/container/kernelcap_linux_test.go` covering `StateNotEnforced`, `StateNoFeature`, `StateUnknown`, `StateUnspecified`, empty `dataDir`, missing child, and disabled-only skip |
| Report cap usage and full-storage findings accurately | Unit + QEMU end-to-end test | `TestStoreTotalsAndVolumesReportQuota`, `TestCheckStorageUsageReportsFullFolders`, `TestContainerStorageUsageDoctorCheck` PASS; `container-store-qemu` verified `caps-enforced: true`, byte caps, and `doctor-container-storage-full` warning |
| Prove enforcement and persistence in a QEMU guest | Guest integration + QEMU proof | `TestReadProjectMatchesAssignedID` PASS (`15.77s`) on `7.3.0-ze`; `test/appliance/container-store-qemu.ci` (`./le test qemu container-store`) PASS across reboot |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope items of `spec-container-8-capped-storage` are implemented and verified | — |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/container-8-capped-storage-bcddb813-ca39-4193-9717-7e21b01d499e.md` |
| `./le spec review check` | `review_gate: OK (28 code files, clean, hashes match tmp/review/container-8-capped-storage-bcddb813-ca39-4193-9717-7e21b01d499e.md)` |
| Rounds | 1 (0 BLOCKER, 0 ISSUE, 2 NOTE) |
| Reviewer lenses used | wiring + top-down walkthrough, removed-behavior audit, guard audit, allocation safety, security review (symlink/root, overflow, `CAP_SYS_RESOURCE`, fail-closed), Ze Go style pass (7 questions), design-documents lens (34 pages / 74 rows), spec completeness (`/ze-review-spec`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| note-1 | NOTE | `container-storage-usage` uses order `812` rather than drafted `797` because `container-stopped` owns `797` | `internal/plugins/container/doctor_store.go` `storeDoctorChecks` | Documented in Deviations; all docs already match `812` |
| note-2 | NOTE | Stale `spec-container-8-capped-storage.md` citations in `features/containers.md` and `test/parse/container-schema-accepts.ci` | `features/containers.md`, `test/parse/container-schema-accepts.ci` | Updated both to bare stem `spec-container-8-capped-storage` in Commit A |

### Style and Pre-Check Summary
- `./le test weakened check base 724d674fba~1`: clean (71 changed test files examined).
- `./le repo check`: 0 issues in touched files (2 unrelated pre-existing issues in `internal/component/bgp/plugins/watchdog/`).
- Ze Go style pass (7 questions): 0 `panic()` calls in changed non-test Go files; all loops bounded (`projectIDProbeLimit = 10000`, root walk in `probeQuotaDir`, `target` in `fillFile`); names carry concepts/units; lifecycle/concurrency obligations stated; `leafStorage` mirrors existing package-boundary pattern; `projquota.State` switch covers all named variants plus fail-closed `default`; return types minimal.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/container/imagestore/quota.go` | Yes | `-rw-r--r-- 1 thomas thomas 11653 Dec 21 02:50` |
| `internal/plugins/container/imagestore/quota_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 20402 Dec 21 02:56` |
| `internal/core/projquota/quota_other_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 845 Dec 21 02:31` |
| `internal/plugins/container/doctor_store_check_test.go` | Yes | `-rw-rw-r-- 1 thomas thomas 13079 Dec 21 03:01` |
| `internal/plugins/container/kernelcap_linux_test.go` | Yes | `-rw-rw-r-- 1 thomas nogroup 10386 Dec 21 03:02` |
| `internal/le/test/qemu/container_store.go` | Yes | `-rw-r--r-- 1 thomas thomas 29884 Dec 21 04:30` |
| `internal/le/test/qemu/container_store_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 5300 Dec 21 04:30` |
| `internal/test/containerprobe/fill.go` | Yes | `-rw-r--r-- 1 thomas thomas 3242 Dec 21 03:35` |
| `internal/test/containerprobe/fill_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 1599 Dec 21 03:13` |
| `test/appliance/container-store-qemu.ci` | Yes | `-rw-r--r-- 1 thomas thomas 1353 Dec 21 03:15` |
| `test/parse/container-schema-accepts.ci` | Yes | `-rw-r--r-- 1 thomas thomas 3913 Dec 21 09:32` |
| `website/changes/fragments/container-8-capped-storage.md` | Yes | `-rw-r--r-- 1 thomas thomas 2374 Dec 21 09:32` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Allocates project IDs from `meta/container/project-id`, enforces hard caps on layers/volumes, reapplies on `ClearLayer`, resizes on resolve | `internal/plugins/container/imagestore/quota.go` (`allocateProjectID`, `applyFolderCap`), `resolve.go` `readyAnswer`, `generations.go` `ClearLayer`; unit tests + `container-store-qemu.ci` PASS |
| AC-2 | Refuses enabled containers on hosts without `prjquota` via `container-quota` | `internal/plugins/container/kernelcap_linux.go` `probeQuotaDir`; `TestContainerQuotaCapabilityStates` PASS; `kernelcap.go` `unknownDiagnostic` confirms `StateUnknown` renders as warning |
| AC-3 | Appliance QEMU proof passes `caps-enforced: true`, `EDQUOT`, doctor warning, `clear container layer`, and reboot | `./le test qemu container-store` exit 0: `APPLIANCE-CONTAINER-STORE-QEMU: PASS` |
| AC-4 | `container-storage-usage` reports `doctor-container-storage-full` warning at cap with fix command | `internal/plugins/container/doctor_store.go` `storeDoctorChecks` (order `812`), `imagestore/quota.go` `CheckStorageUsage`; `TestContainerStorageUsageDoctorCheck` + `container-store-qemu.ci` PASS |
| AC-5 | `CAP_SYS_RESOURCE` absent from container default and grantable capabilities | `git grep -n CAP_SYS_RESOURCE internal/plugins/container/` hits only `config_test.go` (`TestNoCapSysResourceInContainerCapabilities` PASS) |
| AC-6 | Refuses pre-existing non-empty folder with `projectID == 0` when quota enforced | `internal/plugins/container/imagestore/quota.go` `applyFolderCap` checks `errors.Is(assignErr, projquota.ErrFolderNotEmpty)`; `TestApplyFolderCapAssignsAndResizes` PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `set container instance <name> storage <MiB>` → `yang` → `config.go` → `supervise.go` → `imagestore.Resolve` → `applyFolderCap` | `test/appliance/container-store-qemu.ci` | Yes (Boot 1 sets `storage 2`, verifies `size == 2097152` and `EDQUOT`) |
| `ze doctor` / `ze config validate` with enabled container → `container-quota` → `projquota.Probe` | `test/appliance/container-store-qemu.ci` (plus `TestContainerQuotaCapabilityStates`) | Yes (Boot 1 verifies no `doctor-container-kernel-quota-*` finding; negative states unit-tested) |
| `show doctor` when layer/volume hits cap → `container-storage-usage` → `CheckStorageUsage` | `test/appliance/container-store-qemu.ci` | Yes (Boot 1 asserts `doctor-container-storage-full` warning after fills) |
| `show container store` / `show container volume list` → `StoreTotals` / `ListVolumes` → `folderUsage` | `test/appliance/container-store-qemu.ci` | Yes (Boot 1 and Boot 2 verify `caps-enforced: true`, layer/volume sizes, `in-use`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `storage-grow-qemu.ci` (`project-quota: "enforced"`) and `test/appliance/container-store-qemu.ci` (`APPLIANCE-CONTAINER-STORE-QEMU: PASS`) |
| A-2 | confirmed | `TestReadProjectMatchesAssignedID` PASS (`15.77s`) in QEMU guest on `7.3.0-ze` |
| A-3 | confirmed | `TestNoCapSysResourceInContainerCapabilities` PASS and `test/appliance/container-store-qemu.ci` PASS (`EDQUOT` enforced inside container) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `features/containers.md` | Updated to bare stem `spec-container-8-capped-storage`, Phase 4 QEMU proof, and anchors for `container_store.go`, `container-store-qemu.ci`, `fill.go` | Yes |
| `docs/guide/containers.md` | `52e902c009`: `storage 256`, live `caps-enforced`, `container-quota` (`791`), `container-storage-usage` (`812`) | Yes |
| `docs/architecture/container/image-store.md` | `52e902c009`: updated status, doctor table, `quota.go`/`projquota.ReadProject` anchors | Yes |
| `docs/architecture/container/operator-surface.md` | `52e902c009`: S-1 `storage` row marked implemented | Yes |
| `docs/architecture/doctor-and-health-checks.md` | `52e902c009`: `container-storage-usage` (`812`) and `container-quota` (`791`) | Yes |
| `docs/architecture/testing/qemu-integration.md` | `1730b3f2d0`: `./le test qemu container-store` section and anchors | Yes |
| `website/changes/fragments/container-8-capped-storage.md` | Written with `topic: Storage`, `feature: containers`, `pages: docs/guide/containers.md`, `compare: none: ...`, all 6 headings | Yes |
| `docs/comparison.md` / `website/compare/` | `git grep -in "container"` shows no claim lacking ext4 project-quota storage caps | Yes (no update needed) |
| `docs/guide/health-checks.md` | `git grep -n "container-" docs/guide/health-checks.md` returns only `doctor-platform-container-ro` (container checks live in `docs/guide/containers.md`) | Yes (no update needed) |
