# Spec: ze-user-store-ownership-and-drop-order

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Correctness defect in the shipped binary: starting `ze start <file>` as root with `ze.user` set opens or creates `<dir>/database/` as uid 0 before `dropPrivileges()` switches euid, so post-drop `secureNode` checks reject store writes (`bootRecord.Start`, commits, `statestore`) with `ErrPermissions`, and `joinDeclaredPlugins`/`eng.Start` fork plugins while still root. |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

When `ze start` runs as root with `ze.user` configured (via OS environment `ze.user`/`ZE_USER` or config `environment { daemon { user ...; } }`):

1. **Store and sidecar ownership mismatch (`secureNode`):** `cmdStart` (`cmd/ze/ze_core_start.go`) opens or creates `<config-dir>/database/` and `database.lock` as uid 0 before `dropPrivileges()` runs in `runYANGConfig` (`cmd/ze/hub/main.go`).
   - When `database/` does not exist yet (`ze start <file>`), `storage.Create` creates `database/` (`0700`) and `database.lock` (`0600`) owned by uid 0. After `dropPrivileges()` switches all threads to `ze.user`, every post-drop store operation (`bootRecord.Start`, commits, `statestore`, reloads, `database.gr-state`, web self-signed cert, `DaemonRecovery.Apply`/`Discard`) enters `secureNode` (`internal/component/config/storage/tree.go`), which refuses any inode whose owner UID (`0`) differs from `os.Geteuid()`.
   - When `database/` already exists and is owned by `ze.user` (the standard packaging/init layout), `cmdStart` opens it while still uid 0 and `secureNode` refuses startup immediately (`owner <uid>, caller 0`).
   - Pre-drop `openAuditLog` (`cmd/ze/hub/audit.go`), `localCAForEarlyPlugins`/`activateBootLocalCA` (`cmd/ze/hub/local_ca.go`), and `crashlog.Init()` (`cmd/ze/dispatch.go`) hit the same root-before-drop ownership mismatch.
2. **Plugins forked while root:** `joinDeclaredPlugins` (`cmd/ze/hub/declared_plugins.go`) and `eng.Start` (`cmd/ze/hub/main.go`) run before `dropPrivileges()`, so initial external plugins are forked as uid 0 and remain root for the daemon's lifetime (contradicting `internal/component/hub/yang/ze-hub-conf.yang`, `cmd/ze/hub/main_system.go` `dropPrivileges`, and `docs/architecture/system-architecture.md`).

**Fix.** Move privilege dropping to the start of `ze start`, before `crashlog.Init()`, before opening or creating `database/`, and before `joinDeclaredPlugins` and `eng.Start`:
- When `os.Getuid() == 0` and OS environment `ze.user` is set, drop immediately after `startprep.Run()` in `cmdStart` (covering explicit file, bare start, stdin, managed start, and `--web-only`).
- When `os.Getuid() == 0` and OS environment `ze.user` is unset on `ze start <file>` or `ze start -`, read the config bytes and extract `environment { daemon { user ...; } }` via `config.FirstPass` before opening or creating any store; if set, pass that user with any OS `ze.group` directly to `privilege.Drop` (without writing `env.Set` before `PublishEnvironment`) before `crashlog.Init()` and store open.
- On bare `ze start` without OS environment `ze.user`, keep `secureNode` strict: if `database/` is owned by another user, surface the ownership error with a clear fix naming `ZE_USER` and running as the store owner; if `database/` is owned by root and its stored config contains `environment { daemon { user ...; } }`, refuse startup before `joinDeclaredPlugins` with an `*opererr.Error` instead of switching UID under an open root-owned disk store.
- Remove the late `dropPrivileges()` call after `eng.Start` in `runYANGConfig` (preserving the single root-without-`ze.user` warning), remove obsolete `chownPIDFileForDrop`, return an operator error if `writePIDFile` hits `EACCES`, and align docs, YANG descriptions, env descriptions, and functional tests.

Found during research of `spec-privilege-drop-keeps-capabilities` (2026-12-06; now closed, see `docs/architecture/system-architecture.md`, "Privilege Dropping (ExaBGP Pattern)"). Separated per owner decision so capability retention lands cleanly first.

## Required Reading

- [ ] `ai/doors/system.md`, `ai/doors/hub-engine.md`, `ai/doors/core.md`, `ai/doors/config-yang.md`, `ai/doors/plugin-infra.md`, `ai/doors/le-tooling.md`, `ai/doors/appliance.md`
  → Constraint: `internal/core/privilege` is core-leaf and must not import upward into `internal/component/` or `internal/plugins/`.
  → Constraint: `cmd/ze/hub` is always on and must not import compile-gated packages directly; `ze` never links `internal/le`.
  → Constraint: External plugins run in another process and inherit the UID/GID and Linux ambient capabilities (`CapAmb`) of the daemon at the moment `plugin.StartChild` forks them.
- [ ] `docs/architecture/storage-backends.md`
  → Decision: Keep BGP graceful-restart markers (`database.gr-state`, `database.gr-stage`) beside `database.lock`, outside the restorable tree (`ruling-bgp-graceful-restart-marker.md`).
  → Constraint: Tree root/subdirs (`0700`), frame files (`0600`), `database.lock` (`0600`), and `database.gr-state`/`database.gr-stage` (`0600`) must all be owned by `os.Geteuid()`, including when the caller is root; ordinary opens never transfer ownership (`TransferOwnership` is an explicit privileged installer operation).
  → Constraint: Tree writes stage `.ze-storage-database.<rand>` directly in the containing config directory `<dir>` (outside `database/`), alongside `database.lock`, `database.import-intent`, `database.gr-state`/`database.gr-stage`, and `database.recovery-tmp-*`; after privilege drop sheds `CAP_DAC_OVERRIDE`, `<dir>` must be writable by `ze.user`.
- [ ] `docs/architecture/hub-architecture.md`, `docs/architecture/system-architecture.md`, `ai/digests/hub-engine.md`
  → Decision: Linux `privilege.Drop` retains the held subset of `privilege.DaemonCapabilities` (`CAP_NET_BIND_SERVICE`, `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_BPF`) in `CapEff`, `CapPrm`, `CapInh`, and `CapAmb` across all OS threads (`0b5af21683`), so binding privileged ports, netlink/FIB/XFRM/eBPF operations, and forked plugins do not require remaining uid 0 on Linux.
  → Constraint: `docs/architecture/system-architecture.md` ("Privilege Dropping (ExaBGP Pattern)" and "Plugin Process Isolation"), `internal/component/hub/yang/ze-hub-conf.yang` (`daemon/user` and `daemon/pid`), `internal/core/privilege/drop.go`, `internal/component/config/environment.go`, and `cmd/ze/hub/main_system.go` (`dropPrivileges`) must all match the new early-drop order in the same change.
- [ ] `docs/architecture/cli/plugin-modes.md`, `## Design decisions`
  → Decision: Ze does not require root to run and runs as user `ze` holding only the capabilities its programs need; vendor-kernel module loading runs via a separate root pre-step only on root-owned package installs, never by granting `CAP_SYS_MODULE` to the long-lived daemon.

## Current Behavior

**Source files read:**
- [ ] `cmd/ze/ze_core_start.go` - `cmdStart` opens or creates `database/` (`openExplicitStore` for explicit file, `internalresolve.StorageFor("")` for bare start) and runs `runOwnedDaemonStore` before entering `hub.Run` / `hub.RunWithManagedClient` / `hub.RunWebOnly`.
- [ ] `cmd/ze/hub/main.go` - `run` binds `statestore`, runs store recoveries (`RecoverConfigFilterRestoreBeforeStart`, `recoverFileCommit`, `recoverConfirmWindow`), reads config bytes, and calls `runYANGConfig`. `runYANGConfig` runs `FirstPass` + `joinDeclaredPlugins`, `ReadConfigForStart`, `PublishEnvironment`, `applyEvolutions`, `kmodloader.LoadForStart`, `kernelcap.Refuse`, `DeferBootRecord`, `openAuditLog`, `activateBootLocalCA`, `startSmartManager`, `eng.Start`, `writePIDFile`, then `dropPrivileges()`, followed by host tuning, boot effects, standalone listeners/services, `writeReadyFile`, and `bootRecord.Start`.
- [ ] `cmd/ze/hub/main_system.go` - `dropPrivileges` reads `privilege.DropConfigFromEnv()` (`ze.user`, `ze.group`) and calls `privilege.Drop`.
- [ ] `cmd/ze/hub/pidfile.go` - `writePIDFile` creates `ze.pid.file` with `O_CREATE|O_EXCL`, then `chownPIDFileForDrop` chowns only the file (via `user.Lookup`, failing silently on numeric UIDs and ignoring `ze.group`); `removePIDFile` runs post-drop at shutdown and fails `EACCES` when the parent directory is `0755 root:root`.
- [ ] `cmd/ze/dispatch.go` - `dispatchMain` calls `crashlog.Init()` before `cmdStart`, creating `<crashDir>/.pending` (`0700`) as root.
- [ ] `internal/component/config/storage/tree.go`, `open.go`, `restart_record.go`, `ownership.go` - `secureNode` enforces `int(st.Uid) == os.Geteuid()` on `database/`, subdirs, frame files, `database.lock`, `database.gr-state`/`database.gr-stage`, and recovery/import files, with no root exemption. `installBytesChecked` stages `.ze-storage-database.<rand>` in `<dir>`.
- [ ] `internal/component/kernelcap/loader/loader.go`, `store_read_linux.go` - `LoadForStart` checks `CAP_SYS_MODULE` (outside `DaemonCapabilities`) and runs `modprobe` on vendor kernels; `cmd_kernel_module.go` (`790264d3bd`) temporarily drops effective credentials to `ze:ze` when root reads a `ze`-owned store.
- [ ] `internal/component/hub/yang/ze-hub-conf.yang` - `environment` carries `ze:first-pass;`; `daemon/user` exists (mapped to `ze.user` in `apply_env.go`), while `ze.group` is OS-env-only.
- [ ] `internal/core/privilege/drop.go`, `internal/component/config/environment.go` - both describe `ze.user` as dropping `"after port binding"` / `"after eng.Start and PID file creation"`.
- [ ] `test/plugin/privilege-drop-keeps-capabilities.ci` - omitted `option=storage:value=disk` (so `zetest` ran `storage.CreateMemory()`) and ran in a `0700 root:root` runner workdir.

**Behavior to preserve:**
- Non-root starts (`os.Getuid() != 0`) remain a no-op for privilege drop; root starts without `ze.user` keep running as root with the existing warning.
- `ze.service` (`User=ze`, `AmbientCapabilities=DaemonCapabilities`, `ExecStartPre=+ze kernel module load`, `/etc/ze` owned by `ze:ze 0700`) continues working unchanged.
- `secureNode` strict ownership and mode checks (`0700`/`0600`, exact owner match, no root bypass, ordinary opens never silently `chown` an existing foreign store).
- Linux `privilege.Drop` retains `DaemonCapabilities & CapPrm & (CapBnd | CapInh)` across all OS threads and ambient sets.
- OS environment (`ze.user`/`ze.group`) takes precedence over `environment { daemon { user ...; } }`, and omitting `daemon/user` keeps root.

**Behavior to change:**
- Starting `ze start` as root with `ze.user` configured drops privileges before `crashlog.Init()`, before opening/creating `database/`, `database.lock`, audit log, and local CA, and before `joinDeclaredPlugins` and `eng.Start` fork any plugin.
- Bare `ze start` as root without `ZE_USER` against a root-owned `database/` whose stored config sets `environment { daemon { user ...; } }` refuses startup before forking plugins instead of switching UID under an open root-owned store.
- `writePIDFile` runs post-drop without `chownPIDFileForDrop`, failing cleanly with an operator error when the PID directory is not writable by the daemon user.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Linux capability-retaining privilege drop | `internal/core/privilege/drop_linux.go` `Drop`, `DropConfigFromEnv` | Permanently switches `setgroups`/`setgid`/`setuid` across all OS threads while retaining held `DaemonCapabilities` in `CapEff`/`CapPrm`/`CapInh`/`CapAmb` | Extends (re-orders call site): call in `cmdStart` / early stdin `hub.run` before `crashlog.Init()`, store open/create, and plugin fork so the store, sidecars, and forked plugins all run as `ze.user` with `DaemonCapabilities` |
| First-pass `environment` parser | `internal/component/config/first_pass.go` `FirstPass`, `ReadFirstPassSubtree` | Parses `ze:first-pass` roots (`environment`, `bus`) before external plugin schemas or full config load | Extends: read `environment { daemon { user ...; } }` from explicit file or stdin before opening/creating `database/` |
| Crashlog skip predicate | `internal/core/crashlog/crashlog.go` `RegisterSkipInit`, `ShouldSkipInit`, `Init` | Lets entry points skip `crashlog.Init()` in `dispatchMain` (`initOnce` guarantees single execution) | Extends: skip early root `crashlog.Init()` for root `ze start` in `dispatchMain` and call `crashlog.Init()` in `cmdStart` right after the early privilege drop |
| Strict store ownership check | `internal/component/config/storage/tree.go` `secureNode`, `open.go` `Open`/`Create` | Enforces `0700`/`0600` and `st.Uid == os.Geteuid()` on `database/` and sidecars; never transfers ownership on ordinary open | Does not apply (preserved): keep strict ownership enforcement intact; drop privileges before opening/creating the store |
| Offline store ownership transfer | `internal/component/config/storage/ownership.go` `TransferOwnership` | Root-only explicit installer/maintenance transfer of `<dir>`, `database.lock`, and descendants to `uid:gid` | Does not apply (preserved): ordinary `ze start` never transfers ownership of an existing root-owned store; operators use explicit maintenance/transfer |
| Systemd non-root service pattern | `internal/plugins/systemd/unit.go` `writeUnit`, `writeCapabilities` | Runs `ze start` from line 1 as `User=ze` with `DaemonCapabilities`, `RuntimeDirectory=ze`, and `ExecStartPre=+ze kernel module load` | Does not apply (precedent): proves `eng.Start`, listeners, plugins, and storage all work post-drop with `DaemonCapabilities` alone |
| Temporary root-to-ze store reader | `internal/component/kernelcap/loader/store_read_linux.go` `readStoredActiveConfigWithHooks` | Temporarily switches effective creds to `ze:ze` for read-only open when root runs `ze kernel module load` against a `ze`-owned store | Does not apply (set aside): bare `ze start` requires explicit `ZE_USER` or starting as `ze` rather than implicit credential toggling |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/system-architecture.md` | Privilege Dropping (ExaBGP Pattern) | `// Design:` of `cmd/ze/ze_core_start.go`, `internal/core/privilege/drop.go` | "Ze drops root privileges after engine start and PID file creation when `ze.user` is configured" | departs | Moves `privilege.Drop` ahead of `crashlog.Init()`, store open/create, `joinDeclaredPlugins`, `eng.Start`, and `writePIDFile` so the store, sidecars, and forked plugins all run as `ze.user` holding `DaemonCapabilities`; this section is updated in the same change. |
| `docs/architecture/system-architecture.md` | Capabilities without root | `// Design:` of `internal/core/privilege/capabilities.go` | "`privilege.DaemonCapabilities` is the one declaration of the capabilities a non-root daemon runs with" | agrees | Early `privilege.Drop` retains `DaemonCapabilities` across all threads and ambient sets so listeners, netlink/FIB/XFRM/eBPF, and forked plugins work post-drop without uid 0. |
| `docs/architecture/system-architecture.md` | Plugin Process Isolation | `// Design:` of `cmd/ze/ze_core_start.go` | "inherits the daemon's (already-dropped) uid/gid. All plugins run as the same unprivileged user." | agrees | Moving `privilege.Drop` before `joinDeclaredPlugins` and `eng.Start` makes live behavior match this contract. |
| `docs/architecture/hub-architecture.md` | What the daemon does at start | `// Design:` of `cmd/ze/hub/main.go` | "The daemon's environment is not written before step 5, because a block applied earlier would outlive a config the full parse refuses, and its values would win over the recovered config's." | agrees | Early `FirstPass` user extraction passes `privilege.DropConfig` directly to `privilege.Drop` without calling `env.Set`, leaving the daemon environment untouched until `PublishEnvironment` runs after the accepted configuration is selected. |
| `docs/architecture/storage-backends.md` | Opening and ownership | anchored to `cmd/ze/hub/config_source.go` | "All belong to the effective process user, including when that process is root." | agrees | Preserves `secureNode` strict owner checks with no root bypass by dropping privileges before opening or creating the store. |
| `docs/architecture/storage-backends.md` | Opening and ownership | anchored to `cmd/ze/hub/config_source.go` | "Ordinary opens never transfer ownership." | agrees | Never silently `chown`s an existing root-owned store during `ze start`; refuses with an operator error naming ownership transfer. |
| `docs/architecture/storage-backends.md` | Database keys | anchored to `cmd/ze/hub/config_source.go` | "Tree writes stage a 0600 file in the containing config directory, outside the logical key tree." | agrees | Documents and tests that the containing config directory must be writable by `ze.user` once `CAP_DAC_OVERRIDE` is shed. |
| `ai/doors/core.md` | Where it sits | door covering `internal/core/privilege` | "It imports neither `internal/component/` nor `internal/plugins/`." | agrees | `internal/core/privilege` adds no imports and only updates its doc comments and env descriptions. |
| `ai/doors/hub-engine.md` | Boundaries | door covering `cmd/ze` | "No always-on file imports a gated package." | agrees | `cmd/ze` and `cmd/ze/hub` add no gated imports. |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `cmd/ze/hub/config_source.go` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Configuration restore semantics are untouched; early drop ensures post-drop restores pass `secureNode`. |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `cmd/ze/hub/config_source.go` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Live configuration restore staging is untouched. |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `cmd/ze/hub/config_source.go` | "Keep the BGP graceful-restart marker beside the database: a private host-local record" | agrees | Keeps `database.gr-state`/`database.gr-stage` beside `database.lock`; early drop ensures `ze.user` owns both files and can publish/read them. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | VPP/kernel commit mismatch validation is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Data-plane mismatch verdicts are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | VPP firewall verification is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No data-plane selector or YANG annotation is added or changed. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | BGP egress next-hop rewriting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | BGP export policy chain authoring is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Built-in BGP engine steps are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Export-chain next-hop folding is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Policy statement next-hop address handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Forwarded vs locally originated next-hop rules are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | Implied filter-chain display is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Optional service startup isolation is untouched; startup refuses only on process-wide security/ownership failures (`privilege.Drop`, `secureNode` mismatch, or bare-start drop after root store open). |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | VPP/kernel start-time exclusion is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Essential-service boot guarantees are preserved; dropping before `eng.Start` keeps `DaemonCapabilities` for every essential service. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Mandatory-plugin failure handling is untouched; dropping early ensures the management plane and store remain writable after boot. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor locking is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | BGP peer configuration failure reporting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP neighbor commit retry behavior is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall YANG schema is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/audit.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS/sysrib route arbitration is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "An install of Ze that is not a package lives under /usr/local, as the Filesystem Hierarchy Standard says" | agrees | Install directory layout and launcher script are untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another of the installed versions." | agrees | Version selection is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Systemd unit launcher invocation is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "Old versions are kept: installing a version removes no other." | agrees | Multi-version install/uninstall retention is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "The version commands take the spelling the CLI grammar requires" | agrees | Version CLI grammar is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | Tarball layout and absence of `install.sh` are untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "Ze does not require root to run. It runs as the ze user, provided the capabilities its programs need are available" | agrees | Directly reinforces Approach A: dropping privileges before store open and plugin fork lets Ze run uniformly as the configured non-root user holding `DaemonCapabilities`. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "A first-release version directory holds ze alone: the VPP folder beside ze" | agrees | VPP post-release directory exclusion is untouched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `cmd/ze/build_tag_distro_test.go` | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Directly reinforces Approach A: the long-lived daemon never holds `CAP_SYS_MODULE`; on vendor kernels under `ze.user`, missing modules are loaded via a separate root step (`ze kernel module load` or `sudo modprobe`). |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `cmd/ze/command_help_page.go` | "The pipe wins: a command path names the subject and stops" | agrees | CLI command and pipe grammar are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `cmd/ze/command_help_page.go` | "A pipe operation works on the answer of the command before it." | agrees | Generic and command-owned pipe operations are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `cmd/ze/command_help_page.go` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Dropping before store open ensures the daemon user owns `database.gr-state` and `database.gr-stage` so graceful-restart reservation and publication succeed. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `cmd/ze/command_help_page.go` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Output formatting is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `cmd/ze/command_help_page.go` | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | BGP peer pipe operations are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `cmd/ze/command_help_page.go` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | Declarative interface configuration is untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/register_fleet_ui.go` | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline." | agrees | Fleet UI alarm defaults are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/register_fleet_ui.go` | "Thomas chose the following rule for Resource high at reconnect." | agrees | Fleet resource-high reconnect alarm rules are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/register_fleet_ui.go` | "When a critical alarm becomes visible again after its cause clears, show its toast" | agrees | Fleet critical alarm toasts are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/register_fleet_ui.go` | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”." | agrees | Fleet staged-rollout force-complete behavior is untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/register_fleet_ui.go` | "Thomas chose “Add the device Alarms tab”." | agrees | Fleet device Alarms tab is untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/register_fleet_ui.go` | "Do not build the fleet interface in ze by default; build it in zem (and zem-demo)" | agrees | Fleet UI build tags and `feature-gates.txt` are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "When `\| implied` modifies an existing config line" | agrees | Implied display comments are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "Everything on the bus is a participant named by its configuration path." | agrees | Bus participant naming and registration are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | Bus `send > to` semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "A `receive > from` list limits who may address a participant." | agrees | Bus `receive > from` semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Bus allow-lists are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Bus filter compilation is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "The bus does not arbitrate between participants: no exclusive-role rule" | agrees | Bus arbitration rules are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "One display shows every registered default beside what the operator wrote" | agrees | Effective bus display is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | gNMI TLS rules are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `cmd/ze/hub/api.go` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | Bus RIB distribution settings are untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of `cmd/ze/ze_core_start_bootstrap_test.go` | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | Managed listener certificate reload is untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of `cmd/ze/ze_core_start_bootstrap_test.go` | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”." | agrees | Fleet web config editing is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/backup_shutdown_classification_test.go` | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Looking glass auth-mode enforcement is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/backup_shutdown_classification_test.go` | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Looking glass user authentication is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/backup_shutdown_classification_test.go` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Looking glass JSON API authentication is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/backup_shutdown_classification_test.go` | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Looking glass RBAC enforcement is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/backup_shutdown_classification_test.go` | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | Web UI / looking glass login redirect is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/backup_shutdown_classification_test.go` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Shared-secret naming is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/backup_shutdown_classification_test.go` | "The looking glass is a public service that needs neither TLS nor authentication. In `open` mode" | agrees | Looking glass open-mode TLS/auth policy is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `cmd/ze/hub/backup_shutdown_classification_test.go` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | RFC 8522 API transport policy is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/build_registrations.go` | "we should use/store the hash of the yang we pre-compiled and check against it" | agrees | Editing `ze-hub-conf.yang` descriptions regenerates the local YANG cache via `./le yang glue update` with matching hash. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/build_registrations.go` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Only `.yang` source is tracked in git; generated cache files stay untracked. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `cmd/ze/hub/build_registrations.go` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays" | agrees | Interactive CLI keybindings are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` of `internal/component/config/environment.go` | "The short form at the edge of the tree is a screen display only." | agrees | Config display formatting is untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` of `internal/component/config/environment.go` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Grouped list screen display is untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` of `internal/component/config/environment.go` | "A validation hint whose line is the line that opens a context" | agrees | Validation hint view placement is untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` of `internal/component/config/environment.go` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Deactivated list entry uniqueness is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Every engine operation names the message it carries or `none` with a reason" | agrees | Engine operation declarations and bus profiles are untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Lossless event delivery is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Optional plugin boot-failure handling is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | ExaBGP `AS_SET` grant is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `cmd/ze/hub/lg_doctor.go` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Looking glass HTTP/HTTPS listener rules are untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `cmd/ze/hub/lg_doctor.go` | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Shared TLS material selection is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `cmd/ze/hub/lg_doctor.go` | "A certificate that cannot be presented never stops ze from starting." | agrees | Certificate startup isolation is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `cmd/ze/hub/lg_doctor.go` | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | RFC 8522 API listener policy is untouched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `cmd/ze/main.go` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Offline external plugin query mode is untouched; in `ze start`, early drop ensures `joinDeclaredPlugins` forks declared external plugins as `ze.user`. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `// Design:` of `cmd/ze/ze_core_autoinit.go` | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | Appliance installers are untouched. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `// Design:` of `cmd/ze/ze_core_autoinit.go` | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`)" | agrees | Appliance persistent ext4 format is untouched. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `// Design:` of `cmd/ze/ze_core_autoinit.go` | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout" | agrees | Appliance A/B partition layout is untouched. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `// Design:` of `cmd/ze/ze_core_autoinit.go` | "An installer never reformats the persistent partition without telling the operator first." | agrees | Appliance installer reformat confirmation is untouched. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | anchored to `internal/core/privilege/membership.go` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | BGP route refusal accounting is untouched. |
| `docs/architecture/appliance/self-update.md` | Design decisions | `// Design:` of `internal/component/config` | "The automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | Self-update platform scope is untouched. |
| `docs/architecture/config/system-update.md` | Design decisions | `// Design:` of `internal/component/config` | "A Ze release is named by calendar version with a two-digit year, YY.MM.DD" | agrees | Release version naming is untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` of `internal/component/config` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Docker interop kernel capability checks are untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` of `internal/component/config` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Historical ExaBGP 4.2 comparison rules are untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` of `internal/component/config` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Historical VPN helper startup race work is untouched. |
| `docs/architecture/route-selection.md` | Design decisions | `// Design:` of `internal/component/config` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | BGP RIB connected-route resolution is untouched. |
| `docs/architecture/fleet-alarms.md` | Design decisions | `// Design:` of `internal/component/config` | "For a declared device that has never connected, Thomas chose “After the configured offline grace period from declaration”." | agrees | Fleet alarm grace period is untouched. |

## Data Flow

### Entry Point
- `ze start [<config-file> | -]` invoked as root (`os.Getuid() == 0`) with `ze.user` set in OS environment (`ze.user`/`ZE_USER`) or `environment { daemon { user ...; } }` in the configuration.

### Transformation Path (Proposed)
1. `dispatchMain` (`cmd/ze/dispatch.go`) skips immediate `crashlog.Init()` only when `ze start` runs as `os.Getuid() == 0` so `<crashDir>/.pending` is not created as `0700 root:root` before privilege drop.
2. `cmdStart` (`cmd/ze/ze_core_start.go`) parses flags and runs `startprep.Run()` (appliance-only `coldplug`).
3. Before calling `crashlog.Init()` or opening any store:
   - If `os.Getuid() == 0` and `privilege.DropConfigFromEnv().User != ""`, `cmdStart` calls `privilege.Drop(cfg)` immediately (retaining held `DaemonCapabilities` in `CapEff`/`CapPrm`/`CapInh`/`CapAmb` across all OS threads). Any failure prints the operator error and exits 1 before touching disk or forking plugins.
   - Otherwise, if `os.Getuid() == 0` and an explicit file path (`configPath != "" && configPath != "-"`) is given, `cmdStart` resolves `configPath`, reads its bytes, and parses only the `environment` subtree via `config.FirstPass` (`ze:first-pass`); if `daemon.user` is present, it builds `privilege.DropConfig` with that user and any OS `ze.group` and calls `privilege.Drop(cfg)` immediately without writing the daemon environment (`PublishEnvironment` still runs at step 5).
   - For `ze start -` (stdin) when `os.Getuid() == 0` and OS env `ze.user` is unset, `hub.run` reads stdin bytes first (before `internalresolve.StorageFor("-")`), checks `environment/daemon/user` via `config.FirstPass`, and calls `privilege.Drop(cfg)` directly (without calling `env.Set`) before calling `crashlog.Init()` and `StorageFor("-")`.
4. `crashlog.Init()` runs now (idempotent via `initOnce`), creating `<crashDir>/.pending` as the dropped user.
5. `openExplicitStore` / `StorageFor("")` / `StorageFor("-")` opens or creates `database/` and `database.lock` as the dropped user. On bare `ze start` as root without `ZE_USER`, if `StorageFor("")` returns `storage.ErrPermissions`, `cmdStart` surfaces the ownership error with a fix naming `ZE_USER` or starting as the store owner.
6. Inside `runYANGConfig` (`cmd/ze/hub/main.go`), before `joinDeclaredPlugins`:
   - If `os.Getuid() == 0` and either `firstPass.Environment` or `PublishEnvironment` yields a non-empty `ze.user`: if a disk store is already open (bare `ze start` against a root-owned store whose stored config sets `daemon { user }`), refuse startup with an `*opererr.Error` explaining that `ze` cannot switch users after opening a root-owned database and naming the exact fix (transfer ownership and start with `ZE_USER=<user>` or run as `<user>`). If no disk store is open (nil or in-memory store), drop privileges right there before `joinDeclaredPlugins`.
   - If `os.Getuid() == 0` and `ze.user == ""`, log the existing warning (`warning: running as root, set ze.user to drop privileges`) once.
7. `joinDeclaredPlugins`, `openAuditLog`, `activateBootLocalCA`, `eng.Start`, `writePIDFile`, `bootRecord.Start`, commits, `statestore`, reloads, `removePIDFile`, and `DaemonRecovery.Apply`/`Discard` all execute as `ze.user` with `DaemonCapabilities`, and every forked external plugin inherits `ze.user`'s UID/GID and `CapAmb`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `cmd/ze` -> `internal/core/privilege` | `privilege.DropConfigFromEnv()` / `privilege.Drop(cfg)` before store open | Yes (`TestEarlyDropUserFromConfig`, `privilege-drop-disk-store-and-plugins.ci`) |
| `cmd/ze` -> `internal/component/config` | `config.FirstPass` for early `environment/daemon/user` extraction | Yes (`TestEarlyDropUserFromConfig`, `privilege-drop-disk-store-and-plugins.ci`) |
| `cmd/ze` -> `internal/core/crashlog` | `crashlog.RegisterSkipInit` / `crashlog.Init` deferred past early drop for root `ze start` | Yes (`TestSkipCrashlogInitForRootStart`, `privilege-drop-disk-store-and-plugins.ci`) |
| `cmd/ze` -> `internal/component/config/storage` | `openExplicitStore` / `StorageFor` / `DaemonRecovery` -> `secureNode` (post-drop) | Yes (`TestBareStartRootPermissionHint`, `privilege-drop-disk-store-and-plugins.ci`) |
| `cmd/ze/hub` -> `internal/component/plugin/manager` | `joinDeclaredPlugins` / `eng.Start` -> `plugin.StartChild` (post-drop, ambient caps) | Yes (`TestRefuseLateDropWithRootOwnedDiskStore`, `privilege-drop-disk-store-and-plugins.ci`) |

### Integration Points
- `cmd/ze/dispatch.go` (`dispatchMain`), `cmd/ze/ze_core_start.go` (`cmdStart`), `cmd/ze/hub/main.go` (`run`, `runYANGConfig`), `cmd/ze/hub/main_system.go` (`dropPrivileges`), `cmd/ze/hub/pidfile.go` (`writePIDFile`, `removePIDFile`), `internal/core/privilege/drop.go`, `internal/component/config/environment.go`, `internal/component/hub/yang/ze-hub-conf.yang`.

### Changed-Wire Census

**Search evidence:** Ran `git grep -n -E 'ze\.user|ze_user|dropPrivileges|TransferOwnership|secureNode' test/ internal/ cmd/` (known producer/consumer control: `cmd/ze/hub/main_system.go` `dropPrivileges`, `internal/core/privilege/drop.go` `DropConfigFromEnv`, `internal/component/config/apply_env.go` `envPlumbingTable`, `internal/component/config/storage/tree.go` `secureNode`, `test/plugin/privilege-drop-keeps-capabilities.ci`).

No network protocol, IPC, config-file syntax, or plugin-RPC wire format changes: this fix only changes local startup privilege-drop ordering, PID file creation error handling, and documentation/YANG descriptions. Existing repo consumer `test/plugin/privilege-drop-keeps-capabilities.ci` is updated in the same change to place its config and PID file in a `sshd`-owned subdirectory.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | On Linux, every listener, plugin, and subsystem started by `joinDeclaredPlugins` and `eng.Start` works post-drop with `privilege.DaemonCapabilities` (`CAP_NET_BIND_SERVICE`, `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_BPF`) and does not need `uid == 0`. | Production `ze.service` (`internal/plugins/systemd/unit.go`) already runs `ze start` from line 1 as `User=ze` with only `DaemonCapabilities`. | Guest-root QEMU `.ci` test (`privilege-drop-disk-store-and-plugins.ci`) starting `ze start <file>` as root with `ze.user`, `option=storage:value=disk`, an external plugin, and SSH/BGP listeners. | confirmed |
| A-2 | For `ze start <file>` / `ze start -`, `<file>` (or stdin) can be read and its `environment` block parsed via `config.FirstPass` before opening/creating `database/`. | `ze-hub-conf.yang` marks `environment` with `ze:first-pass;`; `internal/component/config/first_pass.go` needs no store or external plugin schema. | Unit tests for early user extraction + QEMU `.ci` test with `environment { daemon { user "sshd"; } }` and no `ZE_USER` env var. | confirmed |
| A-3 | Bare `ze start` (no file argument) without `ZE_USER` in OS env cannot safely switch UID after opening a root-owned disk store and cannot open a foreign-owned disk store as root. | `storage/tree.go` (`secureNode`) enforces `st.Uid == os.Geteuid()` on every op, and `storage-backends.md` forbids transferring ownership on ordinary opens. | Unit test + QEMU `.ci` test verifying clean refusal with operator fix for both cases. | confirmed |
| A-4 | Dropping before `ReadConfigForStart` sheds `CAP_SYS_MODULE` before `kmodloader.LoadForStart` runs on vendor kernels. | `internal/component/kernelcap/loader/loader.go` checks `CAP_SYS_MODULE` in `CapEff`; `joinDeclaredPlugins` must fork post-drop and precedes `ReadConfigForStart` and `LoadForStart`. | Matches `ze.service` and `docs/architecture/cli/plugin-modes.md` (`## Design decisions`, 2026-12-06); `kernelcap.Refuse` still prints exact `modprobe` commands; document in `system-architecture.md` and `ze-hub-conf.yang`. | confirmed |
| A-5 | Dropping before `writePIDFile` requires the PID file's parent directory to be writable by `ze.user`. | `cmd/ze/hub/pidfile.go` opens `ze.pid.file` with `O_CREATE|O_EXCL`; post-drop `removePIDFile` already required parent dir writability at shutdown. | Remove `chownPIDFileForDrop`, return `*opererr.Error` on `EACCES` advising a `ze.user`-writable directory (e.g. `/run/ze/ze.pid`), and cover in unit test + `.ci`. | confirmed |
| A-6 | A live disk store running post-drop as `ze.user` requires the containing config directory `<dir>` to be writable by `ze.user` because `database.lock`, `.ze-storage-database.<rand>`, `database.gr-state`/`database.gr-stage`, `database.import-intent`, and `database.recovery-tmp-*` are created directly in `<dir>`. | Verified in `storage/tree.go` (`installBytesChecked`), `storage/open.go` (`lockStoreFile`), `storage/restart_record.go` (`reserveRestartFiles`); `Drop` sheds `CAP_DAC_OVERRIDE`. | Document in `docs/architecture/storage-backends.md` and verify with `option=storage:value=disk` `.ci` test. | confirmed |
| A-7 | `crashlog.Init()` runs in `dispatchMain` (`cmd/ze/dispatch.go`) before `cmdStart` and creates `<crashDir>/.pending` (`0700`) as uid 0 when invoked as root. | Verified in `cmd/ze/dispatch.go` (`dispatchMain`) and `internal/core/crashlog/crashout.go` (`armCrashOutput`). | Defer `crashlog.Init()` for root `ze start` until right after early drop in `cmdStart` (and early stdin drop in `hub.run`), verified by unit test and disk `.ci` test. | confirmed |
| A-8 | Non-Linux Unix (`darwin`/BSD) `privilege.Drop` (`drop_unix.go`) has no ambient capabilities, so dropping before `eng.Start` cannot bind ports <1024 on non-Linux hosts. | `internal/core/privilege/drop_unix.go` runs only `setgroups`/`setgid`/`setuid`; production target is Linux (`ai/META-DECISIONS.md`). | Verify `./le go vet-platforms darwin` and host unit tests pass; document Linux-only capability retention. | confirmed |
| R-1 | `ze start <file>` with a syntax error in the config causes `config.FirstPass` to fail during early user lookup. | Malformed config text passed to `FirstPass` returns a parse error before full load. | When `FirstPass` fails and OS env `ze.user` is unset, do not swallow or guess; fall through to normal `ReadConfigForStart` error reporting (and ensure `crashlog.Init()` still runs). | mitigated |
| R-2 | Existing `test/plugin/privilege-drop-keeps-capabilities.ci` runs in a `0700 root:root` runner workdir, so post-drop config reads or `daemon.pid` writes fail `EACCES`. | `internal/test/runner/runner_exec.go` creates `workDir` with `os.MkdirTemp` (`0700`). | Update `test/plugin/privilege-drop-keeps-capabilities.ci` in the same change to prepare a `sshd`-owned config directory (re-validated in QEMU). | mitigated |
| R-3 | `ze start <file>` called with an explicit config file that is `0600 root:root` fails post-drop when `hub.run` reads it. | Early drop sheds `CAP_DAC_OVERRIDE` before `ReadConfigSource` and SIGHUP reloads. | Already required for reloads and commits; `ReadConfigSource` surfaces the exact path and permission error. | mitigated |
| R-4 | A `cmdStart` early return (invalid flag, missing file, drop refusal) before `crashlog.Init()` runs on a root `ze start`. | Deferring `crashlog.Init()` past flag parsing and early drop skips crash dir creation on fast flag errors. | Only skip `crashlog.Init()` in `dispatchMain` for root `ze start`, and call `crashlog.Init()` immediately after the early drop point (before store open, `RunWebOnly`, `cmdStartManaged`, and `hub.Run`), so every running daemon has crash capture armed. | mitigated |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start <file>` as root with `ze.user` (config or OS env) on disk storage | → | `cmd/ze/ze_core_start.go` `cmdStart` early drop → `privilege.Drop` → `openExplicitStore` → `hub.runYANGConfig` (`joinDeclaredPlugins`, `eng.Start`, `writePIDFile`, `bootRecord.Start`) | `test/plugin/privilege-drop-disk-store-and-plugins.ci` and `test/plugin/privilege-drop-keeps-capabilities.ci` (guest-root QEMU `.ci`) |
| `ze start` (bare) as root with root-owned disk store whose config sets `daemon { user }` | → | `cmd/ze/hub/main.go` `runYANGConfig` late-drop refusal guard | `TestRefuseLateDropWithRootOwnedDiskStore` (`cmd/ze/hub/`) and `test/plugin/privilege-drop-disk-store-and-plugins.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `ze start <file>` invoked as root on Linux with `ze.user` configured (via config `environment { daemon { user "sshd"; } }` without `ZE_USER`, and via `ZE_USER=sshd`), with `option=storage:value=disk` and a `sshd`-writable config directory, both on a fresh directory (absent `database/`) and on a subsequent start against the existing `sshd`-owned `database/` | Ze drops to `sshd` retaining `DaemonCapabilities` before `crashlog.Init()` and before `openExplicitStore`. `<dir>/database/` (`0700`), `database.lock` (`0600`), audit log, and crash `.pending` are created owned by `sshd`. Post-drop `bootRecord.Start`, live config commits/writes, `statestore`, and restart against the existing `sshd`-owned `database/` all succeed with zero `ErrPermissions` and zero `doctor-daemon-capability-missing` diagnostics. | None: no store directory, lock file, frame file, audit file, or crash `.pending` created during `ze start` under `ze.user` may be owned by uid 0. |
| AC-2 | `ze start <file>` invoked as root on Linux with `ze.user` configured and an external plugin declared in `bus { endpoint <name> { external { run ...; } } }` | Both the early Stage-1 fork (`joinDeclaredPlugins`) and engine-managed plugin lifecycle (`eng.Start`) run the external plugin process as `ze.user`'s UID/GID (not uid 0), inheriting `DaemonCapabilities` in `CapEff`, `CapPrm`, `CapInh`, and `CapAmb`. | None: no external plugin process forked by `ze start` under `ze.user` may run as uid 0. |
| AC-3 | (a) Bare `ze start` as root without `ZE_USER` against an existing `ze.user`-owned `database/`; (b) bare `ze start` as root without `ZE_USER` against an existing root-owned `database/` whose stored config sets `environment { daemon { user ...; } }`; (c) `ze start <file>` as root with `ZE_USER=<user>` against an existing root-owned `database/` | Startup refuses cleanly before forking any external plugin or writing the store, returning an operator error naming the ownership conflict and exact fix (`ZE_USER`, ownership transfer, or running as the store owner). Existing store inodes and permissions remain untouched. | Existing store ownership and permissions remain unchanged because ordinary opens never transfer ownership (`docs/architecture/storage-backends.md`). |
| AC-4 | (a) Bare `ze start` as root with `ZE_USER` against a `ze.user`-owned store, `ze start -` (stdin with `environment { daemon { user ...; } }`), and `ze start --web-only` with `ZE_USER`; (b) PID file creation/removal in a `ze.user`-writable directory vs `EACCES` in an unwritable directory; (c) non-root start, root start without `ze.user`, non-Linux build, and documentation/YANG comments | (a) All three modes drop privileges before opening storage; (b) PID file is created and cleanly removed at shutdown as `ze.user` without `chownPIDFileForDrop`, and unwritable PID directories fail startup with an `*opererr.Error` naming a user-writable path such as `/run/ze/ze.pid`; (c) non-root remains a no-op, root without `ze.user` prints its single warning, Darwin builds/vet pass, and `system-architecture.md`, `storage-backends.md`, `hub-architecture.md`, `environment-block.md`, `ze-hub-conf.yang`, `drop.go`, `environment.go`, and `main_system.go` match live behavior. | Non-Linux Unix (`darwin`/BSD) keeps uid/gid-only drop because Linux capabilities exist only on Linux (`ai/META-DECISIONS.md`). |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEarlyDropUserFromConfig` (`cmd/ze/`) | Extracts `environment { daemon { user ...; } }` via `config.FirstPass`, respects OS env `ze.user` precedence over config, returns empty when leaf is omitted, and falls through cleanly on malformed config (AC-1, AC-4) | PASS (`./le test unit pkg path ./cmd/ze/` on `36911fc854`) |
| `TestSkipCrashlogInitForRootStart` (`cmd/ze/`) | Defers `crashlog.Init()` in `dispatchMain` only when running `ze start` as uid 0, and leaves non-root and non-start commands unaffected (AC-1, AC-4) | PASS (`./le test unit pkg path ./cmd/ze/` on `36911fc854`) |
| `TestRefuseLateDropWithRootOwnedDiskStore` (`cmd/ze/hub/`) | Refuses startup with `*opererr.Error` when uid 0 has an open disk store and config sets `daemon { user }`, while allowing nil/memory stores to drop before `joinDeclaredPlugins` (AC-3) | PASS (`./le test unit pkg path ./cmd/ze/hub/` on `36911fc854`) |
| `TestWritePIDFilePermissionErrorGuidesOperator` (`cmd/ze/hub/pidfile_test.go`) | Verifies `writePIDFile` returns `*opererr.Error` naming the parent directory and a user-writable path on `EACCES`, and verifies `writePIDFile`/`removePIDFile` succeed without `chownPIDFileForDrop` (AC-4) | PASS (`./le test unit pkg path ./cmd/ze/hub/` on `36911fc854`) |
| `TestBareStartRootPermissionHint` (`cmd/ze/`) | Verifies bare `ze start` as root getting `storage.ErrPermissions` appends the operator hint naming `ZE_USER` and running as the store owner (AC-3) | PASS (`./le test unit pkg path ./cmd/ze/` on `36911fc854`) |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `privilege-drop-keeps-capabilities` (updated) | `test/plugin/privilege-drop-keeps-capabilities.ci` | Boots `ze start` as root with `environment { daemon { user "sshd"; pid ...; } }` in a `sshd`-owned config dir; verifies all threads hold `sshd` UID/GID and exact `DaemonCapabilities` and `show doctor` reports zero missing daemon capabilities (AC-1, AC-4) | PASS (QEMU 7.3.0-ze, 8.3s, `36911fc854`) |
| `privilege-drop-disk-store-and-plugins` (new) | `test/plugin/privilege-drop-disk-store-and-plugins.ci` (`option=storage:value=disk`, `option=needs-linux:caps=net-admin,net-raw,net-bind,bpf`) | Starts `ze start <file>` as root with `environment { daemon { user "sshd"; } }` and a declared external plugin on real disk storage: verifies `<dir>/database/` and `database.lock` are owned by `sshd`, external plugin runs as `sshd` with `DaemonCapabilities`, `bootRecord` + live config commit succeed without `ErrPermissions`, restarting against the existing `sshd`-owned `database/` succeeds, and starting against a root-owned `database/` refuses cleanly without modifying ownership (AC-1, AC-2, AC-3, AC-4) | RED (`8d080f375e`: `storage node .../cfg/database: permission denied`, `extprobe` `Uid=0`) -> PASS (QEMU 7.3.0-ze, 7.0s, `d8e6e4426c`) |

## Subsystems changed

- `cmd/ze` - drop privileges before `crashlog.Init()` and store open/create in `cmdStart` (and before `StorageFor("-")` for stdin in `hub.run`), handle early `environment { daemon { user ...; } }` extraction via `config.FirstPass`, refuse late drop after opening a root-owned disk store on bare start, add `ZE_USER` hint on bare-start root `ErrPermissions`, remove late `dropPrivileges()` after `eng.Start`, and remove obsolete `chownPIDFileForDrop` with clear PID directory operator errors.
- `internal/core/privilege` - align `drop.go` package comment and `ze.user`/`ze.group` env descriptions with early drop order.
- `internal/component/config` - align `environment.go` `ze.user` env description with early drop order.
- `internal/component/hub/yang` - align `ze-hub-conf.yang` `daemon/user` and `daemon/pid` descriptions with early drop order, containing-dir/PID-dir requirements, and vendor-kernel module-loading expectations.
- `test/plugin` - update `privilege-drop-keeps-capabilities.ci` to use a `sshd`-owned config directory and add `privilege-drop-disk-store-and-plugins.ci` (`option=storage:value=disk`) proving disk-store ownership, post-drop writes/restarts, external plugin UID/capabilities, and root-store refusal.

### Integration Checklist
- [ ] YANG schema / validation: Yes (`internal/component/hub/yang/ze-hub-conf.yang` descriptions updated; no leaf added/renamed; run `./le yang glue update` / `./le yang glue check`).
- [ ] CLI grammar / completion: N-A (no CLI verb, flag, or completion changed).
- [ ] Doctor check / diagnostic code: N-A (no new runtime dependency or doctor code; existing `daemon-capabilities` check and startup `*opererr.Error` cover refusals).
- [ ] Functional test: Yes (`test/plugin/privilege-drop-keeps-capabilities.ci` updated, `test/plugin/privilege-drop-disk-store-and-plugins.ci` added).
- [ ] Env var: Yes (`ze.user` and `ze.group` descriptions updated in `internal/core/privilege/drop.go` and `internal/component/config/environment.go`; no key added or renamed).

### Documentation Update Checklist
- [ ] `docs/architecture/system-architecture.md` - update "Privilege Dropping (ExaBGP Pattern)" (departure), "Plugin Process Isolation", and the `runSpawner` `## Facts` row to match early drop order.
- [ ] `docs/architecture/storage-backends.md` - document in "Opening and ownership" / "Database keys" that a live writable store running as a dropped user requires the containing config directory to be writable by that user.
- [ ] `docs/architecture/hub-architecture.md` - align startup/boot-effect ordering notes where touched and verify anchors via `./le doc check all`.
- [ ] `docs/architecture/config/environment-block.md` - clarify `daemon/user` absence keeps root (no implicit `"zeuser"` default materialized at runtime) and early drop behavior.
- [ ] Verify all anchors via `./le doc check all` and `./le spec citation anchors spec plan/release/fixes/spec-ze-user-store-ownership-and-drop-order.md`.

## Design presentation

### What changes
When `ze start` runs as root with `ze.user` configured (in OS environment `ZE_USER`/`ze.user` or in `environment { daemon { user ...; } }` of an explicit config file or stdin), Ze now drops privileges **before** initializing crash logging, opening or creating `database/`, forking declared external plugins (`joinDeclaredPlugins`), starting the engine (`eng.Start`), and writing the PID file. On Linux, `privilege.Drop` already preserves `DaemonCapabilities` (`CAP_NET_BIND_SERVICE`, `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_BPF`) across all OS threads and in `CapAmb`, so listeners, netlink/FIB/XFRM/eBPF operations, and forked plugins work without uid 0, while `database/`, `database.lock`, graceful-restart markers, audit logs, local CA files, crash `.pending`, and external plugins are all created and run as `ze.user`. On bare `ze start` without `ZE_USER`, if a root-owned store holds `daemon { user }`, Ze refuses startup before forking plugins with an explicit ownership-transfer fix rather than switching UID under an open root-owned store.

### Before and after
1. **Starting `ze start /etc/ze/router.conf` as root with `environment { daemon { user "ze"; } }` and a `ze`-owned `/etc/ze`:**
   - **Before:** `cmdStart` creates `/etc/ze/database/` and `database.lock` as uid 0 (or fails immediately with `ErrPermissions` if `database/` is already owned by `ze`). `joinDeclaredPlugins` and `eng.Start` fork external plugins as uid 0. After `dropPrivileges()` switches to `ze`, `bootRecord.Start`, commits, `statestore`, graceful-restart markers, and shutdown recovery all fail `secureNode` with `ErrPermissions`, while initial external plugins remain root for the daemon's lifetime.
   - **After:** `cmdStart` reads `router.conf`'s `environment` block via `config.FirstPass`, drops to `ze` (retaining `DaemonCapabilities` in `CapEff`/`CapPrm`/`CapInh`/`CapAmb`), initializes crash logging as `ze`, opens or creates `/etc/ze/database/` and `database.lock` as `ze`, forks all external plugins as `ze` with ambient `DaemonCapabilities`, and completes `bootRecord.Start`, commits, reloads, and clean restarts with zero permission errors.
2. **Starting bare `ze start` as root without `ZE_USER` against a root-owned `/etc/ze/database` whose stored config sets `environment { daemon { user "ze"; } }`:**
   - **Before:** Ze opens `database/` as root, forks plugins as root, drops to `ze`, and then fails every post-drop store write with `ErrPermissions`.
   - **After:** Ze refuses startup before forking any plugin with an `*opererr.Error` explaining that it cannot switch to `ze` after opening a root-owned database and giving the exact fix (transfer ownership to `ze`, then start with `ZE_USER=ze ze start` or run as `ze`).
3. **Configuring `environment { daemon { user "ze"; pid "/var/run/ze.pid"; } }`:**
   - **Before:** Ze creates `/var/run/ze.pid` as root, chowns only the file, drops to `ze`, and fails `removePIDFile` with `EACCES` at shutdown (leaving a stale PID file that blocks the next start).
   - **After:** Ze creates the PID file post-drop as `ze`; a root-only directory like `/var/run` fails immediately at startup with an `*opererr.Error` advising a `ze`-writable directory such as `/run/ze/ze.pid`, where both creation and shutdown removal succeed.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Keep root through store open and `writePIDFile`, auto-`chown` `database/` or toggle `seteuid` temporarily, and drop right before `joinDeclaredPlugins` (Approach B) | Still cannot keep `CAP_SYS_MODULE` for `kmodloader.LoadForStart` (which needs the full tree parsed *after* `joinDeclaredPlugins`); violates `docs/architecture/storage-backends.md` ("Ordinary opens never transfer ownership" and no root bypass); multi-threaded `seteuid` toggling in Go is fragile and leaves audit log, local CA, crashlog, and `--web-only` as separate special cases. |
| Automatically inspect `database/`'s owner UID on bare `ze start` as root and implicitly drop to it | Implicit privilege switching without explicit `ze.user` configuration violates principle of least surprise and contradicts `storage-backends.md` (explicit `ZE_USER` or systemd `User=ze` is the clean contract). |

### Documents departed from
- `docs/architecture/system-architecture.md`, section `Privilege Dropping (ExaBGP Pattern)`:
  - **Before:** *"Ze drops root privileges after engine start and PID file creation when `ze.user` is configured"* (steps 1-2 describe `eng.Start`, `joinDeclaredPlugins`, and `writePIDFile` running as root before `dropPrivileges`).
  - **After:** Ze drops root privileges in `ze start` before crashlog initialization, store open/create, `joinDeclaredPlugins`, `eng.Start`, and `writePIDFile` (reading `environment { daemon { user ...; } }` via first-pass parsing for explicit file/stdin when OS env `ze.user` is unset), retaining `DaemonCapabilities` across all threads and ambient sets; vendor-kernel module loading (`CAP_SYS_MODULE`) runs beforehand via `ze kernel module load` or `modprobe` (matching `ze.service`), and the config directory and PID directory must be writable by `ze.user`.

### Choices for Thomas
| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Privilege-drop architecture and handling of bare `ze start`, PID directory, and vendor-kernel `modprobe` | (a) Single early drop before store open & plugin fork (refuse late drop after root-owned store open on bare start; PID dir must be `ze.user`-writable; vendor-kernel `modprobe` matches `ze.service`); (b) Keep PID pre-drop or alternate bare-start handling; (c) Deferred/split drop with ownership transfer or `seteuid` | (a) Approved by Thomas at Design Gate (2026-12-07) |

## Implementation Steps

1. **Phase 1: Unit tests and QEMU functional tests (red first)** -- add unit tests in `cmd/ze/` and `cmd/ze/hub/` covering early `FirstPass` user extraction, root `ze start` crashlog deferral, bare-start root-store late-drop refusal, bare-start root `ErrPermissions` hint, and PID-file `EACCES` operator error; update `test/plugin/privilege-drop-keeps-capabilities.ci` for a `sshd`-owned config dir and add `test/plugin/privilege-drop-disk-store-and-plugins.ci` (`option=storage:value=disk`) proving disk-store ownership, post-drop writes/restarts, external plugin UID/caps, and root-store refusal; confirm tests fail red on current code.
2. **Phase 2: Early privilege drop and startup ordering** -- wire root `ze start` crashlog skip in `cmd/ze/dispatch.go` + `crashlog.Init()` after early drop in `cmd/ze/ze_core_start.go`; add early `ze.user` resolution (OS env first, then `config.FirstPass` on explicit file in `cmdStart` and on stdin before `StorageFor("-")` in `hub.run`) and call `privilege.Drop` before opening storage; add bare-start root `ErrPermissions` hint in `cmdStart` and pre-`joinDeclaredPlugins` late-drop refusal guard in `cmd/ze/hub/main.go`; remove late `dropPrivileges()` after `eng.Start` (keeping single root warning) and remove `chownPIDFileForDrop` in `cmd/ze/hub/pidfile.go` with `*opererr.Error` on `EACCES`; confirm unit tests, QEMU `.ci` tests, lint, and `./le go vet-platforms darwin` pass.
3. **Phase 3: YANG, env descriptions, and documentation alignment** -- update `internal/component/hub/yang/ze-hub-conf.yang`, `internal/core/privilege/drop.go`, `internal/component/config/environment.go`, `cmd/ze/hub/main_system.go`, `docs/architecture/system-architecture.md`, `docs/architecture/storage-backends.md`, `docs/architecture/hub-architecture.md`, and `docs/architecture/config/environment-block.md`; run `./le yang glue update`, `./le yang glue check`, `./le doc check all`, and `./le arch tier check`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `container-build-leaves-root-owned-scratch.md` | 2026-12-06 | `cmdStart` opens `database/` as root before `dropPrivileges` switches euid to `ze.user` |

## Checklist

- [x] Tests written (`cmd/ze/ze_core_start_drop_test.go`, `cmd/ze/hub/drop_guard_test.go`, `cmd/ze/hub/pidfile_test.go`, `test/plugin/privilege-drop-keeps-capabilities.ci`, `test/plugin/privilege-drop-disk-store-and-plugins.ci`)
- [x] Tests FAIL before fix (`8d080f375e` in QEMU 7.3.0-ze: `privilege-drop-disk-store-and-plugins.ci` failed with `storage node .../cfg/database: permission denied` on `hub.ssh`/`hub.managed-server`/`hub.config` and `extprobe-plugin.status Uid=0 0 0 0 want 22`, `CapEff=000001ffffffffff`)
- [x] Tests PASS after fix (QEMU 7.3.0-ze: `privilege-drop-keeps-capabilities.ci` 1/1 PASS 8.3s on `36911fc854`, `privilege-drop-disk-store-and-plugins.ci` 1/1 PASS 7.0s on `d8e6e4426c`; unit tests PASS on `36911fc854`)
- [x] Scoped verification run by main thread: `./le test unit pkg path ./cmd/ze/` (exit 0), `./le test unit pkg path ./cmd/ze/hub/ run "TestRefuseLateDrop|TestWritePIDFile|TestPIDFile"` (exit 0), `./le test unit pkg path ./internal/core/privilege/` (exit 0), `./le test unit pkg path ./internal/component/config/ run "TestApplyEnv|TestEnvironment"` (exit 0), `./le go lint run scope "./cmd/ze ./cmd/ze/hub ./internal/core/privilege"` (0 issues across 11 flavors), `./le go vet-platforms darwin` (exit 0), `./le go style check`, `./le yang glue check`, `./le doc yang-contract help-shape`, `./le arch tier check`, `./le doc ste check`, `./le arch error-inventory check`, and QEMU 7.3.0-ze `.ci` tests
- [x] Closure: appended `plan/templates/TEMPLATE-CLOSURE.md`, completed independent `/ze-review` + `/ze-review-spec` gate (`CLEAN`), wrote operator news fragment and resolved owned journal row; Commit A + Commit B ready for main thread

---

## Implementation Summary

### What Was Implemented
- Deferred `crashlog.Init()` for root `ze start` / `ze -f <file>` via `cmd/ze/register_crashlog_drop.go` (`init` -> `crashlog.RegisterSkipInit`) and `shouldDeferCrashlogForRootStart` (`cmd/ze/ze_core_start_drop.go`), then armed `crashlog.Init()` immediately after the early privilege drop in `cmdStart` (`cmd/ze/ze_core_start.go`) and early stdin drop in `hub.run` (`cmd/ze/hub/main.go`).
- Moved `privilege.Drop` in `cmdStart` (`cmd/ze/ze_core_start.go`) ahead of `crashlog.Init()`, store open/create, `--web-only`, and managed start when OS `ze.user` is set, and extracted `environment { daemon { user ...; } }` via `config.FirstPass` (without calling `env.Set`) for explicit-file (`cmdStart`) and stdin (`hub.run`) starts when OS `ze.user` is unset.
- Added `bareStartStorePermissionError` (`cmd/ze/ze_core_start_drop.go`) to wrap `storage.ErrPermissions` on bare root `ze start` into an `*opererr.Error` naming `ZE_USER` and running as the store owner.
- Added `guardLatePrivilegeDrop`, `earlyDropConfigFromFirstPass`, `earlyDropConfigFromBytes`, `diskStoreInfo`, `privilegeDropOperatorError`, and `readConfigOperatorError` (`cmd/ze/hub/drop_guard.go`) invoked in `hub.run` and `hub.runYANGConfig` (`cmd/ze/hub/main.go`) before `joinDeclaredPlugins` and after `PublishEnvironment`, refusing late privilege drops when a root-owned disk store is already open while allowing nil/memory stores to drop pre-plugin and preserving the single root-without-`ze.user` warning.
- Removed the late `dropPrivileges()` call from `runYANGConfig` and `cmd/ze/hub/main_system.go`, removed obsolete `chownPIDFileForDrop` from `cmd/ze/hub/pidfile.go`, and added `writePIDFileWithOpener` returning an `*opererr.Error` on `os.ErrPermission` advising a daemon-writable PID directory such as `/run/ze/ze.pid`.
- Aligned env var descriptions in `internal/core/privilege/drop.go` and `internal/component/config/environment.go`, YANG descriptions in `internal/component/hub/yang/ze-hub-conf.yang`, architecture documentation (`docs/architecture/system-architecture.md`, `docs/architecture/storage-backends.md`, `docs/architecture/hub-architecture.md`, `docs/architecture/config/environment-block.md`), and updated/added unit and QEMU functional tests (`25f0c60c43`, `4ddc944077`, `36911fc854`, `d8e6e4426c`, `b319391998`).

### Bugs Found/Fixed
- `cmdStart` / `dispatchMain` created `<crashDir>/.pending` and `<dir>/database/` + `database.lock` as uid 0 before `privilege.Drop`, causing post-drop `secureNode` rejections (`ErrPermissions`) and leaving external plugins forked by `joinDeclaredPlugins`/`eng.Start` running as uid 0 (`test/plugin/privilege-drop-disk-store-and-plugins.ci` RED `8d080f375e` -> PASS `d8e6e4426c`).
- Lint cleanup (`4ddc944077`): shared `flagColor`/`flagNoColor` constants across `cmd/ze/ze_core_dispatch.go`, `cmd/ze/ze_core_usage.go`, and `cmd/ze/ze_core_start_drop.go`; removed unreachable case in `shouldDeferCrashlogForRootStart`; avoided literal path separators in `cmd/ze/hub/pidfile_test.go` (`36911fc854`).

### Documentation Updates
- `docs/architecture/system-architecture.md` (`25f0c60c43`): updated departed section `Privilege Dropping (ExaBGP Pattern)` (anchored to `cmd/ze/ze_core_start.go` `cmdStart`, `cmd/ze/hub/main.go` `runYANGConfig`, `cmd/ze/hub/pidfile.go` `writePIDFile`, `internal/core/privilege/drop.go` `DropConfigFromEnv`, `drop_linux.go`, `drop_caps.go`, `drop_unix.go`), updated `Plugin Process Isolation`, and updated the `runSpawner` `## Facts` row.
- `docs/architecture/storage-backends.md` (`25f0c60c43`): documented containing config directory write access requirement for live post-drop stores under `Opening and ownership` (anchored to `tree.go`, `check_tree_unix.go`, `ownership.go`).
- `docs/architecture/hub-architecture.md` (`25f0c60c43`): aligned `Boot effects` and `What the daemon does at start` text.
- `docs/architecture/config/environment-block.md` (`25f0c60c43`): updated example PID path to `/run/ze/ze.pid` and `daemon/pid` and `daemon/user` table rows.
- `./le doc check all`: zero failures in any doc or anchor touched by this spec (`checked 6567 code paths, 952 packages`; `checked 3184 anchors across 23 digests, all resolve`; the only 3 tree-wide findings belong to unrelated concurrent sessions: `docs/guide/dataplane-features.md`, `internal/le/cli/catalog/catalog.go`, `docs/functional-tests.md` `runUILimitCompletesAfterPipe`). `./le doc check links`: zero broken links in any file touched by this spec.

### Deviations from Plan
- None in product behavior. All four acceptance criteria, all five TDD unit tests, both QEMU functional tests, and all four documentation updates landed as designed.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Early drop on root `ze start` when OS `ze.user` is set (explicit file, bare, stdin, managed, `--web-only`) | Done | `cmd/ze/ze_core_start.go`, `cmdStart` | Calls `privilege.Drop` immediately after `startprep.Run()` before `crashlog.Init()` and store open |
| Early `FirstPass` `daemon.user` extraction without `env.Set` for `ze start <file>` and `ze start -` | Done | `cmd/ze/ze_core_start.go` `cmdStart`, `cmd/ze/ze_core_start_drop.go` `earlyDropConfigFromBytes`, `cmd/ze/hub/main.go` `run`, `cmd/ze/hub/drop_guard.go` `earlyDropConfigFromBytes` / `earlyDropConfigFromFirstPass` | OS `ze.user` wins; OS `ze.group` carried; `env.Set` untouched until `PublishEnvironment` |
| Defer `crashlog.Init()` past early drop for root `ze start` / `ze -f` | Done | `cmd/ze/register_crashlog_drop.go` `init`, `cmd/ze/ze_core_start_drop.go` `shouldDeferCrashlogForRootStart`, `cmd/ze/ze_core_start.go` `cmdStart`, `cmd/ze/hub/main.go` `run` | Prevents `0700 root:root` `<crashDir>/.pending` creation before drop |
| Bare `ze start` without `ZE_USER`: strict `secureNode` + `ZE_USER` hint on foreign store; refuse late drop on root-owned disk store | Done | `cmd/ze/ze_core_start.go` `cmdStart`, `cmd/ze/ze_core_start_drop.go` `bareStartStorePermissionError`, `cmd/ze/hub/main.go` `runYANGConfig`, `cmd/ze/hub/drop_guard.go` `guardLatePrivilegeDrop` / `diskStoreInfo` | Refuses before `joinDeclaredPlugins` with `*opererr.Error` naming ownership transfer and `ZE_USER` |
| Remove late `dropPrivileges()` after `eng.Start` (keep single root warning), remove `chownPIDFileForDrop`, `*opererr.Error` on PID `EACCES` | Done | `cmd/ze/hub/main.go` `runYANGConfig`, `cmd/ze/hub/main_system.go` (removed `dropPrivileges`), `cmd/ze/hub/pidfile.go` `writePIDFile` / `writePIDFileWithOpener` | Post-drop PID create and shutdown remove run under `ze.user` |
| Align YANG, env descriptions, docs, and functional tests | Done | `internal/component/hub/yang/ze-hub-conf.yang` (`daemon/pid`, `daemon/user`), `internal/core/privilege/drop.go`, `internal/component/config/environment.go`, `docs/architecture/{system-architecture,storage-backends,hub-architecture,config/environment-block}.md`, `test/plugin/privilege-drop-*.ci` | Verified against source and anchors |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/plugin/privilege-drop-disk-store-and-plugins.ci` (PASS QEMU 7.3.0-ze, 7.0s, `d8e6e4426c`), `test/plugin/privilege-drop-keeps-capabilities.ci` (PASS QEMU 7.3.0-ze, 8.3s, `36911fc854`), `TestEarlyDropUserFromConfig`, `TestSkipCrashlogInitForRootStart` | Fresh create + live write (`update data key`) + clean restart against existing `sshd`-owned store; all store/lock/crash/audit inodes owned by `sshd`; zero `ErrPermissions`, zero `doctor-daemon-capability-missing` |
| AC-2 | Done | `test/plugin/privilege-drop-disk-store-and-plugins.ci` (`check-first-start.sh`; RED `8d080f375e` showed `Uid=0`, PASS `d8e6e4426c` showed `Uid=22` and `0000008000003400`) | Both `ze exabgp plugin` (`extprobe-plugin.status`) and child (`extprobe-child.status`) run as `sshd` holding exact `DaemonCapabilities` in `CapInh`/`CapPrm`/`CapEff`/`CapAmb` |
| AC-3 | Done | `TestBareStartRootPermissionHint` (`cmd/ze/ze_core_start_drop_test.go`), `TestRefuseLateDropWithRootOwnedDiskStore` (`cmd/ze/hub/drop_guard_test.go`), `test/plugin/privilege-drop-disk-store-and-plugins.ci` (`check-root-store-refused.sh`) | Covers (a) bare root against foreign store, (b) bare root against root store with `daemon.user`, (c) `ZE_USER=sshd ze start rootcfg/running.conf` against root store leaving `uid=0 drwx------` untouched |
| AC-4 | Done | `cmd/ze/ze_core_start.go` `cmdStart`, `cmd/ze/hub/main.go` `run` / `runYANGConfig`, `TestWritePIDFilePermissionErrorGuidesOperator` (`cmd/ze/hub/pidfile_test.go`), `test/plugin/privilege-drop-disk-store-and-plugins.ci` (`check-after-stop.sh`), `./le go vet-platforms darwin` (exit 0), `./le doc check all` | Covers bare+`ZE_USER`, stdin `-`, `--web-only`+`ZE_USER`, post-drop PID create/remove + `EACCES` `*opererr.Error`, non-root no-op, root warning, Darwin build, and all 4 docs + YANG + env descriptions |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestEarlyDropUserFromConfig` | Done | `cmd/ze/ze_core_start_drop_test.go` | PASS (`./le test unit pkg path ./cmd/ze/` on `36911fc854`) |
| `TestSkipCrashlogInitForRootStart` | Done | `cmd/ze/ze_core_start_drop_test.go` | PASS (`./le test unit pkg path ./cmd/ze/` on `36911fc854`) |
| `TestBareStartRootPermissionHint` | Done | `cmd/ze/ze_core_start_drop_test.go` | PASS (`./le test unit pkg path ./cmd/ze/` on `36911fc854`) |
| `TestRefuseLateDropWithRootOwnedDiskStore` | Done | `cmd/ze/hub/drop_guard_test.go` | PASS (`./le test unit pkg path ./cmd/ze/hub/` on `36911fc854`) |
| `TestWritePIDFilePermissionErrorGuidesOperator` | Done | `cmd/ze/hub/pidfile_test.go` | PASS (`./le test unit pkg path ./cmd/ze/hub/` on `36911fc854`) |
| `privilege-drop-keeps-capabilities` | Done | `test/plugin/privilege-drop-keeps-capabilities.ci` | PASS (QEMU 7.3.0-ze, 8.3s, `36911fc854`) |
| `privilege-drop-disk-store-and-plugins` | Done | `test/plugin/privilege-drop-disk-store-and-plugins.ci` | RED (`8d080f375e`) -> PASS (QEMU 7.3.0-ze, 7.0s, `d8e6e4426c`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `cmd/ze/ze_core_start.go`, `cmd/ze/ze_core_start_drop.go`, `cmd/ze/ze_core_start_drop_test.go`, `cmd/ze/register_crashlog_drop.go`, `cmd/ze/ze_core_dispatch.go`, `cmd/ze/ze_core_usage.go` | Done | Under declared subsystem `cmd/ze` |
| `cmd/ze/hub/main.go`, `cmd/ze/hub/main_system.go`, `cmd/ze/hub/drop_guard.go`, `cmd/ze/hub/drop_guard_test.go`, `cmd/ze/hub/pidfile.go`, `cmd/ze/hub/pidfile_test.go` | Done | Under declared subsystem `cmd/ze` |
| `internal/core/privilege/drop.go` | Done | Under declared subsystem `internal/core/privilege` |
| `internal/component/config/environment.go` | Done | Under declared subsystem `internal/component/config` |
| `internal/component/hub/yang/ze-hub-conf.yang` | Done | Under declared subsystem `internal/component/hub/yang` |
| `test/plugin/privilege-drop-keeps-capabilities.ci`, `test/plugin/privilege-drop-disk-store-and-plugins.ci` | Done | Under declared subsystem `test/plugin` |
| `docs/architecture/{system-architecture,storage-backends,hub-architecture,config/environment-block}.md` | Done | All four pages named in Documentation Update Checklist |

### Audit Summary
- **Total items:** 24 (6 task requirements, 4 ACs, 7 planned tests, 7 file groups)
- **Done:** 24
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Store, lock, crashlog, audit log, and PID file are created and used as `ze.user` (never uid 0) with zero `secureNode` `ErrPermissions`, on fresh start, live write, and restart | Functional test (Linux QEMU 7.3.0-ze, `option=storage:value=disk`) | `test/plugin/privilege-drop-disk-store-and-plugins.ci` failed RED on `8d080f375e` (`storage node .../cfg/database: permission denied` on `hub.ssh`/`hub.managed-server`/`hub.config`) and passed GREEN on `d8e6e4426c` (`1/1 PASS`, 7.0s): verified `cfg/database` (`drwx------`), `cfg/database.lock` (`-rw-------`), `cfg/crash/.pending` (`drwx------`), `cfg/daemon.pid`, `update data key meta/test/drop-write` persistence, PID removal on SIGTERM, and clean second root start against existing `sshd`-owned store |
| Declared and engine-managed external plugins fork post-drop as `ze.user` inheriting `DaemonCapabilities` (`0000008000003400`), never uid 0 | Functional test (Linux QEMU 7.3.0-ze) | `test/plugin/privilege-drop-disk-store-and-plugins.ci` failed RED on `8d080f375e` (`extprobe-plugin.status Uid=0 0 0 0 want 22`, `CapEff=000001ffffffffff`) and passed GREEN on `d8e6e4426c`: both `extprobe-plugin.status` (`ze exabgp plugin`) and `extprobe-child.status` held `Uid=22`, `Gid=22`, and `CapInh=CapPrm=CapEff=CapAmb=0000008000003400` on first and second starts; `test/plugin/privilege-drop-keeps-capabilities.ci` passed (`1/1 PASS`, 8.3s, `36911fc854`) |
| Bare root start without `ZE_USER` keeps `secureNode` strict, guides operator on foreign store, refuses late drop under root-owned disk store before plugin fork, and never transfers ownership | Negative unit + functional tests | `TestBareStartRootPermissionHint` (`cmd/ze/ze_core_start_drop_test.go`, PASS on `36911fc854`), `TestRefuseLateDropWithRootOwnedDiskStore` (`cmd/ze/hub/drop_guard_test.go`, PASS on `36911fc854`), and `check-root-store-refused.sh` in `test/plugin/privilege-drop-disk-store-and-plugins.ci` (`OK: root-store-refused`, `rootcfg/database` kept `uid=0 drwx------`) |
| Post-drop PID file creation/removal works without `chownPIDFileForDrop` and unwritable PID directories fail startup with `*opererr.Error` guidance; Darwin build, YANG, and docs align | Unit test + cross-platform vet + lint + doc checks | `TestWritePIDFilePermissionErrorGuidesOperator` (`cmd/ze/hub/pidfile_test.go`, PASS on `36911fc854`), `check-after-stop.sh` in `privilege-drop-disk-store-and-plugins.ci`, `./le go vet-platforms darwin` (exit 0), `./le go lint run scope "./cmd/ze ./cmd/ze/hub ./internal/core/privilege"` (0 issues across 11 flavors), `./le yang glue check`, `./le arch tier check`, `./le doc check all` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — every in-scope item is complete | All acceptance criteria, tests, documentation, and journal resolution landed in this spec | n/a |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ze-user-store-ownership-and-drop-order-e1aa879d-ddbe-4b81-8d57-978ee5c021f8.md` |
| `./le spec review check` | clean (`review_gate: OK (16 code files, clean, hashes match ...)` + `cmd/ze/ze_core_usage.go` pinned to committed HEAD blob `7fccb249d6897a32a8e84f17946649b86904e8f4` mode `100644` because another concurrent session holds an unrelated dirty edit on `cmd/ze/ze_core_usage.go`) |
| Rounds | 1 (0 BLOCKER, 0 ISSUE, 3 NOTEs) |
| Reviewer lenses used | wiring + spec completeness (`/ze-review-spec`) + design documents; security + edge cases + guard/removed-behavior audit (`/ze-review`); Go style (`docs/contributing/ze-go-style.md`) + documentation drift + test shape |

### Run 1
| Lens | Scope | Findings | Verdict |
|------|-------|----------|---------|
| Wiring + Spec Completeness + Design Documents | Complete diff across `25f0c60c43`, `4ddc944077`, `36911fc854`, `d8e6e4426c`, `b319391998` (17 code/YANG/test files + 4 docs) | 0 BLOCKER, 0 ISSUE (all 17 code files wired to user entry points, all 4 ACs and 7 planned tests verified, approved `departs` row on `docs/architecture/system-architecture.md` updated in `25f0c60c43`) | CLEAN |
| Security + Edge Cases + Guard & Removed-Behavior Audit | `cmd/ze/{ze_core_start,ze_core_start_drop,register_crashlog_drop,ze_core_dispatch}.go`, `cmd/ze/hub/{main,main_system,drop_guard,pidfile}.go`, `test/plugin/privilege-drop-*.ci` | 0 BLOCKER, 0 ISSUE (all guards fail closed; `diskStoreInfo` fails closed on non-`ErrUnsupported` errors; `shouldDeferCrashlogForRootStart` has 1:1 flag parity with `zeParseGlobalFlags`; `O_CREATE\|O_EXCL\|O_WRONLY` symlink defense intact; `./le test weakened check base origin/main` clean) | CLEAN |
| Go Style + Documentation Drift + Test Shape | All changed `.go`, `.yang`, `.ci`, and `docs/architecture/*.md` files | 0 BLOCKER, 0 ISSUE, 3 NOTEs (NOTE 1: parallel package-private `earlyDropConfigFromBytes`/`privilegeDropOperatorError` in `cmd/ze` and `cmd/ze/hub` preserve core-leaf tier isolation; NOTE 2: `test/plugin/privilege-drop-keeps-capabilities.ci` header comment still mentions `dropPrivileges()`; NOTE 3: `internal/test/runner/runner_exec.go` and `runner_exec_util.go` comments outside this spec still mention `dropPrivileges`) | CLEAN |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| - | none | 0 BLOCKER, 0 ISSUE | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `cmd/ze/ze_core_start_drop.go` | Yes | `-rw-r--r--@ 1 thomas staff 4001 7 Dec 02:36 cmd/ze/ze_core_start_drop.go` |
| `cmd/ze/ze_core_start_drop_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 8296 7 Dec 01:24 cmd/ze/ze_core_start_drop_test.go` |
| `cmd/ze/register_crashlog_drop.go` | Yes | `-rw-r--r--@ 1 thomas staff 532 7 Dec 01:40 cmd/ze/register_crashlog_drop.go` |
| `cmd/ze/hub/drop_guard.go` | Yes | `-rw-r--r--@ 1 thomas staff 4857 7 Dec 01:59 cmd/ze/hub/drop_guard.go` |
| `cmd/ze/hub/drop_guard_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3844 7 Dec 01:26 cmd/ze/hub/drop_guard_test.go` |
| `test/plugin/privilege-drop-disk-store-and-plugins.ci` | Yes | `-rw-r--r--@ 1 thomas staff 13643 7 Dec 09:07 test/plugin/privilege-drop-disk-store-and-plugins.ci` |
| `test/plugin/privilege-drop-keeps-capabilities.ci` | Yes | `-rw-r--r--@ 1 thomas staff 5909 7 Dec 01:40 test/plugin/privilege-drop-keeps-capabilities.ci` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Early drop before `crashlog.Init()` and `openExplicitStore`; store/lock/crash/audit owned by `ze.user`; post-drop writes and restart succeed | Read `cmd/ze/ze_core_start.go` `cmdStart` and `cmd/ze/register_crashlog_drop.go` `init`; verified `TestEarlyDropUserFromConfig` & `TestSkipCrashlogInitForRootStart` PASS (`36911fc854`) and `test/plugin/privilege-drop-disk-store-and-plugins.ci` PASS (`d8e6e4426c`, 7.0s) |
| AC-2 | External plugins forked by `joinDeclaredPlugins` and `eng.Start` run as `ze.user` with `DaemonCapabilities` | Read `cmd/ze/hub/main.go` `runYANGConfig` (`guardLatePrivilegeDrop` before `joinDeclaredPlugins`); verified `test/plugin/privilege-drop-disk-store-and-plugins.ci` (`extprobe-plugin.status` & `extprobe-child.status` `Uid=22`, `0000008000003400`, PASS `d8e6e4426c`) |
| AC-3 | Bare/explicit root starts refuse ownership conflicts cleanly without modifying store ownership | Read `cmd/ze/ze_core_start_drop.go` `bareStartStorePermissionError` and `cmd/ze/hub/drop_guard.go` `guardLatePrivilegeDrop`; verified `TestBareStartRootPermissionHint`, `TestRefuseLateDropWithRootOwnedDiskStore` PASS (`36911fc854`), and `check-root-store-refused.sh` PASS (`d8e6e4426c`) |
| AC-4 | Bare+`ZE_USER`, stdin `-`, `--web-only`+`ZE_USER`, PID create/remove + `EACCES` `*opererr.Error`, non-root/root-no-user/darwin/docs/YANG | Read `cmd/ze/ze_core_start.go` `cmdStart`, `cmd/ze/hub/main.go` `run` / `runYANGConfig`, `cmd/ze/hub/pidfile.go` `writePIDFile` / `writePIDFileWithOpener`; verified `TestWritePIDFilePermissionErrorGuidesOperator` PASS (`36911fc854`), `./le go vet-platforms darwin` (exit 0), `./le yang glue check`, `./le doc check all` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze start <file>` as root with `ze.user` on disk storage -> `cmdStart` early drop -> `privilege.Drop` -> `crashlog.Init` -> `openExplicitStore` -> `joinDeclaredPlugins` -> `eng.Start` -> `writePIDFile` -> `bootRecord.Start` | `test/plugin/privilege-drop-disk-store-and-plugins.ci`, `test/plugin/privilege-drop-keeps-capabilities.ci` | Yes — read both `.ci` files in full; both invoke real `ze start cfg/running.conf` as guest root in QEMU 7.3.0-ze (`1/1 PASS`, 7.0s and 8.3s) |
| Bare/root-owned disk store refusal -> `guardLatePrivilegeDrop` / `secureNode` | `test/plugin/privilege-drop-disk-store-and-plugins.ci` (`check-root-store-refused.sh`) + `TestRefuseLateDropWithRootOwnedDiskStore` | Yes — read `test/plugin/privilege-drop-disk-store-and-plugins.ci` `check-root-store-refused.sh` and `cmd/ze/hub/drop_guard_test.go` `TestRefuseLateDropWithRootOwnedDiskStore` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `privilege-drop-disk-store-and-plugins.ci` and `privilege-drop-keeps-capabilities.ci` PASS in QEMU 7.3.0-ze with SSH listener, external plugin, and disk store post-drop holding `0000008000003400` |
| A-2 | confirmed | `TestEarlyDropUserFromConfig` (`cmd/ze/ze_core_start_drop_test.go`) PASS and `privilege-drop-disk-store-and-plugins.ci` (no `ZE_USER`, config `daemon { user "sshd"; }`) PASS |
| A-3 | confirmed | `TestBareStartRootPermissionHint`, `TestRefuseLateDropWithRootOwnedDiskStore` PASS and `check-root-store-refused.sh` PASS |
| A-4 | confirmed | Documented in `docs/architecture/system-architecture.md` (`Privilege Dropping (ExaBGP Pattern)`) and `internal/component/hub/yang/ze-hub-conf.yang` (`daemon/user`), matching `docs/architecture/cli/plugin-modes.md` |
| A-5 | confirmed | `TestWritePIDFilePermissionErrorGuidesOperator` PASS and `check-after-stop.sh` confirms `cfg/daemon.pid` removal on SIGTERM |
| A-6 | confirmed | Documented in `docs/architecture/storage-backends.md` (`Opening and ownership`) and proven by `privilege-drop-disk-store-and-plugins.ci` (`option=storage:value=disk`) |
| A-7 | confirmed | `TestSkipCrashlogInitForRootStart` PASS and `check-first-start.sh` confirms `cfg/crash/.pending` (`drwx------`, `sshd`) with `run-*.log` owned by `sshd` |
| A-8 | confirmed | `./le go vet-platforms darwin` exit 0; Linux-only capability retention documented in `docs/architecture/system-architecture.md` (`Privilege Dropping (ExaBGP Pattern)`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture design (`docs/architecture/system-architecture.md`, departed section `Privilege Dropping (ExaBGP Pattern)`, `Plugin Process Isolation`, `## Facts`) | Read sections against `cmd/ze/ze_core_start.go` `cmdStart`, `cmd/ze/hub/main.go` `runYANGConfig`, `cmd/ze/hub/pidfile.go` `writePIDFile`, `internal/core/privilege/drop.go` `DropConfigFromEnv` | Yes (`./le doc check all` source anchors clean for this file) |
| Storage ownership (`docs/architecture/storage-backends.md`, `Opening and ownership`) | Read `Opening and ownership` against `internal/component/config/storage/tree.go` `secureNode` / `openFolderMode` | Yes (`./le doc check all` clean) |
| Hub startup (`docs/architecture/hub-architecture.md`) | Read `Boot effects` and `What the daemon does at start` against `cmd/ze/hub/main.go` `runYANGConfig` | Yes (`./le doc check all` clean) |
| Config env block (`docs/architecture/config/environment-block.md`) | Read `daemon/pid` and `daemon/user` rows against `internal/component/hub/yang/ze-hub-conf.yang` and `cmd/ze/hub/pidfile.go` `writePIDFile` | Yes (`./le doc check all` clean) |
| Feature list / CLI / API / SDK / wire / RFC / comparison (No update required) | No feature level, CLI verb, RPC, SDK type, wire format, or RFC requirement changed (`git show --stat 25f0c60c43 4ddc944077 36911fc854 d8e6e4426c`) | Yes |
