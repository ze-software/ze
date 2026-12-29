# The container runtime

How Ze runs an OCI container itself: the upstream `runc` library
(`github.com/opencontainers/runc/libcontainer`) used whole as a vendored Go
module, behind a series of seven patches, with the container's init role inside
the one `ze` binary.

**Status: runtime complete (Phases 1–9).** The patch series and its guard test,
the init role, the `container` plugin with its config root (resource limits,
grants, devices, tmpfs, volumes, `restart`, and `log`), its static verifier
(including V-11 root privilege), its restart command, the seams toward the image
store, the participants and the filter, its doctor codes, its host and runtime
doctor checks, one kernel requirement and the build gate exist, and so does the
start sequence: a configured container is described, its root mounted, created
through the library, released and watched; it is stopped with its stop signal,
then killed after its stop timeout; a daemon stop drains every container
together; what a killed daemon left is swept at the next start; and every
container runs under the default system-call filter and pure-Go cgroup v2 eBPF
device allowlist. A container's standard output and standard error are captured
according to its `log` setting (`buffer`, `system`, or `none`), and a container
that ends on its own with a failure is reported by doctor with its last lines
("The output", below). The restart policy (`never`, `on-failure`, `always`),
exponential backoff (1s to 30s, reset after 60s), 5-failure cap into `failed`,
persistent state under `meta/container/state/{name}`, config-reload diffing
keeping unchanged running containers undisturbed, `request container restart name`
across all five states, and `ze_container_instance_oom_kills_total` are implemented, along with the
operator surface ([operator-surface.md](operator-surface.md)): the full
`show container list` state view (`restart-count`, `last-exit-status`,
`| limit name <name>`, and `| extensive`), `show container log`,
`monitor container log` (streaming over SSH/CLI, one-shot sample on REST, gRPC,
MCP, and web), container name completion, the six spanning runtime doctor checks (`container-image-absent` 806,
`container-restarting` 807, `container-store-orphan` 808,
`container-session-process-survived` 809, `container-terminal-refused` 810,
`container-unhealthy` 811), and the six state and health metrics
(`ze_container_instances`, `ze_container_instance_running`,
`ze_container_instance_restarts_total`,
`ze_container_instance_last_exit_status`, `ze_container_instance_healthy`,
`ze_container_instance_health_checks_total`). The `test/container/` functional suite exercises these paths on
Linux 7.3.0-ze, and the appliance boot proof (`./le test qemu container-boot`,
`test/appliance/appliance-container-qemu.ci`) checks cgroup v2, zero-copy
overlay exe sealing, and root privilege on a booted appliance image. A build with
`ze_container`, the default daemon build and the appliance build included, links
the image store package, so its store answers a start; a `zetest` build answers
with the test store instead when its key is set (below). The image store answers all ten image store commands and supports
`registry trust-anchor`, `store largest-image`, report-bus fetch events,
non-mutating writability checks, and storage caps on writable layers and
volumes ([image-store.md](image-store.md)).
This page states what exists and grows with the work.
<!-- source: internal/component/plugin/all/all_ze_container.go -- imagestore import -->
<!-- source: internal/plugins/container/storeseam_engine.go -- engineStoreFactory -->
<!-- source: internal/plugins/container/imagestore/resolve.go -- Resolve, makeVolumeFolder -->

## Why the library needs a diff

Every Ze build has cgo off. Upstream's runtime starts its own binary again as
the container's init, and the first code that binary runs is a C stage
(`libcontainer/nsenter`), linked through cgo. The C stage reads bootstrap data
from its parent, creates or joins the namespaces, forks twice and only then
lets the Go runtime start. A `ze` binary has no C stage. Without a change, the
parent writes bootstrap data nobody reads and waits for a child pid nobody
sends.

The change Ze needs is kept as a diff against the upstream release, applied to
the vendored tree, never as a fork (`ai/META-DECISIONS.md`, "Code and
dependencies"; `docs/contributing/patching-the-standard-library.md`, "Patching
a vendored module").

## The diff

One series, one module, every file stamped
`Ze-Reviewed-Against: github.com/opencontainers/runc v1.5.3`. Each hunk is a
patch file of its own under `internal/le/vendorpatch/patches/`, so a module
bump shows which concern broke.

| Patch | Upstream function or file | What it changes |
|-------|---------------------------|-----------------|
| `runc-01-direct-init.patch` | `container_linux.go` `newInitProcess` | Sets the clone flags of the init command from the configured namespaces, and a new session. Creates the container cgroup with no process, opens its directory and has the standard library clone init into it. Builds no bootstrap data |
| `runc-02-start-without-bootstrap.patch` | `process_linux.go` `initProcess.start` | Removes the write of the bootstrap data, the read of the child pid and the wait for the first child. The started process is init. Writes init's out-of-memory score, which the C stage wrote |
| `runc-03-refuse-setns.patch` | `container_linux.go` `newSetnsProcess` | Rewritten under entry design A1 to prepare a second process entering a running container: sets `_LIBCONTAINER_INITTYPE=setns`, enables `Setsid`, builds no bootstrap data, verifies `state.InitProcessPid > 0`, opens `/proc/<initPid>/ns/mnt` (`O_RDONLY|O_CLOEXEC`) into `p.clonedExes` and `cmd.ExtraFiles`, and passes its descriptor number in `_ZE_CONTAINER_MNTNS_FD` |
| `runc-04-cgroup-v2-manager.patch` | `factory_linux.go` `Create`, `Load` | Builds the cgroup v2 manager directly, so the package that links the systemd driver and the cgroup v1 manager is not imported |
| `runc-05-criu-constraint.patch` | `criu_linux.go`, `criu_disabled_linux.go` | The checkpoint client compiles only under the tag `runc_criu`, which no Ze build sets. Upstream builds it unless `runc_nocriu` is set |
| `runc-06-seccomp-seam.patch` | `seccomp/seccomp_unsupported.go` | `RegisterInit` stores the function that builds and loads a filter, and `InitSeccomp` calls it for a profile |
| `runc-07-second-process-start.patch` | `process_linux.go` `RegisterSecondProcessStarter`, `setnsProcess.startWithCgroupFD`, `setnsProcess.start` | Adds the registration seam for entering a running container's namespaces in Go code (panics on nil or double registration; refuses when unregistered), removes bootstrap data copy and `execSetns` wait/pid-read, sets `p.process.ops = p`, and writes `OomScoreAdj` when configured |

<!-- source: internal/le/vendorpatch/runc_direct_init_patch_test.go -- TestRuncDirectInitPatchApplied, runcDirectInitSeries -->
<!-- source: internal/le/vendorpatch/patches/runc-03-refuse-setns.patch -- newSetnsProcess -->
<!-- source: internal/le/vendorpatch/patches/runc-07-second-process-start.patch -- RegisterSecondProcessStarter, startWithCgroupFD, start -->

### What the patched library refuses

A request only the C stage could serve is refused with an error. It is never
ignored, because an ignored request would start a container with less than its
description asked for.

| Request | Refused by | Why |
|---------|------------|-----|
| A namespace with a path (join an existing namespace) | `runc-01` | The standard library creates namespaces at clone and cannot join one |
| Time namespace offsets | `runc-01` | Nothing writes them before init runs |
| User and group identity mappings | `runc-01` | Nothing writes them before init runs. Upstream's validation accepts a user namespace only with a path or mappings, so a user namespace is refused too |
| A parent death signal | `runc-01` | The standard library makes the child compare its parent pid with the one read before the clone. Inside a new pid namespace that pid reads 0, so init would kill itself at once |
| A process started inside a running container without a registered starter | `runc-07` | Entering a running container requires the Go second-process starter registered by `register_initrole_linux.go` |
| A cgroup config that asks for the systemd driver | `runc-04` | Only the cgroup v2 filesystem manager is built |
| A host that is not in cgroup v2 unified mode | `runc-04` | The same |
| A seccomp profile when no filter is registered | `runc-06` | As upstream does with cgo off |

### Init is cloned into its cgroup

A cgroup namespace is rooted at the cgroup its creator is in at that moment.
Upstream starts init, attaches it to the container's cgroup from the parent,
and lets the C stage unshare the cgroup namespace afterwards. A clone that
carries the cgroup namespace flag has no "afterwards": init would be in the
daemon's cgroup when its namespace is made, and the container would read the
host's cgroup tree.

`runc-01` therefore creates the cgroup first, with no process in it, and
clones init straight into it through the standard library's cgroup descriptor
(`CLONE_INTO_CGROUP`). The descriptor of the cgroup directory is closed once
init is spawned, with the library's sealed copy of the binary.

`runc-02` leaves upstream's later attach of init in place. It writes a pid
that is already in the cgroup, which changes nothing.

### The filter seam

Upstream's filter needs libseccomp through cgo, so with cgo off the library
compiles a stub that refuses every profile. Ze's filter is Go code in Ze's own
tree, where it is linted and tested, never a file inside a patch. `runc-06`
adds the seam only: one registration function in the stub. A nil function or a
second registration panics, so nothing replaces the loader after start-up.
The stub's `Enabled`, `FlagSupported` and `Version` are unchanged and still
answer that libseccomp is absent.

### The system-call filter

The package `internal/plugins/container/seccomp` fills the seam. Its
`buildAndLoad` takes the profile of the container's description, builds a
classic BPF program for the native architecture and loads it, so a call the
profile refuses fails in every process of the container.

| Part | File | What it does |
|------|------|--------------|
| Default profile | `profile.go`: `DefaultProfile` | Moby's default profile (source, commit and digest in `third_party/moby-seccomp-profile/README.md`): EPERM for an unlisted call, the calls it allows, and the rules of a capability, selected by the container's bounding set as the source selects them. `describeContainer` gives it the container's own set, so without `CAP_SYS_ADMIN` `unshare`, `mount` and `setns` are refused, `clone` is refused a new namespace, and `clone3` answers ENOSYS so a C library falls back to `clone` |
| Tables | `table.go`, `table_x86_64.go`, `table_aarch64.go` | The call numbers of x86-64 and AArch64, generated from the vendored `golang.org/x/sys/unix` `zsysnum_linux_amd64.go` and `zsysnum_linux_arm64.go`. The files carry no `_amd64` suffix, which would be a build constraint: a host of either architecture compiles and tests both |
| Builder | `filter.go`: `assembleFilter` | A call under another audit architecture kills the process: a 32-bit program in an image is killed. A number above the largest the profile names answers ENOSYS, the x32 range included. Then one block per rule in profile order, the first match deciding, then the default. An argument is compared on both 32-bit halves of its 64-bit value. A name the table lacks, or a rule equal to the default, adds no instruction |
| Load | `load_linux.go`: `loadFilter` | The `seccomp` call with the flag that applies the filter to every thread of the init, after no-new-privileges is set |

The profile differs from its source in three ways. A name neither table holds
is left out (the 32-bit calls such as `chown32` and the `*_time64` calls,
`umount`, `stime`), and so are the rules for an architecture Ze ships no
table for. The rule the source applies from kernel 4.8 (`ptrace`,
`process_vm_readv`, `process_vm_writev`) is applied always, because a
container starts only through a clone into its control group, which needs
kernel 5.7.

The builder refuses what it cannot enforce exactly, and a refusal fails the
init, so a container never runs less confined than its description: a flag,
a notify listener or action, another architecture, an argument index above
5, an unknown operator or action, an error number above 16 bits, one call
with rules of two different actions, a jump above 255 and a program longer
than the kernel's 4096 instructions.

<!-- source: internal/plugins/container/seccomp/profile.go -- DefaultProfile, defaultProfileFor, buildSourceRules -->
<!-- source: internal/plugins/container/seccomp/table.go -- syscallTable, nativeTable -->
<!-- source: internal/plugins/container/seccomp/filter.go -- assembleFilter, ruleBlocks, argumentSteps, actionReturn -->
<!-- source: internal/plugins/container/seccomp/load_linux.go -- loadFilter -->
<!-- test: internal/plugins/container/seccomp/filter_test.go TestFilterComparesArguments -->
<!-- test: internal/plugins/container/seccomp/profile_test.go TestDefaultProfileFollowsTheSourceProfile -->
<!-- test: internal/plugins/container/seccomp/tables_test.go TestSyscallTablesMatchVendoredNumbers -->

## The init role

The library starts `/proc/self/exe`, sealed, with the argument `init` and its
own environment keys. In a `ze` binary that process is `ze`. The one call that
turns it into a container's init is `libcontainer.Init`, which reads the
init configuration from the inherited socket, prepares the root and the
confinement, and executes the entrypoint. It never returns.

<!-- source: internal/plugins/container/initrole_linux.go -- runLibraryInit -->

The library marks the process it starts with the environment key
`_LIBCONTAINER_INITPIPE`. The plugin registers that key with the always-on
leaf `internal/core/earlyrole`, and `dispatchMain` asks the leaf before
anything else of `ze` starts (`docs/architecture/system-architecture.md`, "A
role taken before command dispatch"). No always-on file names the plugin or
the library, so a build without `ze_container` holds no such role. The init
role links the filter package, because it is the process that loads a filter.

<!-- source: internal/plugins/container/register_initrole_linux.go -- libraryInitKey, runInitRole -->

## Entering a running container (entry design A1)

Container shell sessions (`request container shell name`,
`show container session list`, `delete container session id`, documented for
operators in [docs/guide/container-shell.md](../../guide/container-shell.md))
enter a running container as a second `ze` process (`Init: false`) using the
rewritten `runc-03-refuse-setns.patch` and `runc-07-second-process-start.patch`:

- **Disposable locked OS thread (`shell_join_linux.go`):**
  `register_initrole_linux.go` registers `startSecondProcess` via
  `libcontainer.RegisterSecondProcessStarter`. It opens a `pidfd` for `initPid`,
  locks a goroutine to its OS thread (if scheduled onto `m0`, keeps `m0` clean
  and delegates to a nested goroutine), joins `net`, `ipc`, `uts`, `cgroup`,
  and `pid` via `setns` (falling back to opening all `/proc/<initPid>/ns/*`
  descriptors with `O_RDONLY|O_CLOEXEC` first on `EINVAL`/`ENOSYS`), calls
  `cmd.Start()`, and returns without unlocking so Go destroys the tainted
  thread.
- **Sealed binary and mount namespace entry (`initrole_linux.go`,
  `shell_join_linux.go`):** The child runs from a sealed copy of `ze` with
  `_LIBCONTAINER_INITTYPE=setns`. Before calling `libcontainer.Init`,
  `prepareSecondProcessInit` sets `PR_SET_DUMPABLE` to `0`, locks its main
  thread and unshares `CLONE_FS`, reads and unsets `_ZE_CONTAINER_MNTNS_FD`,
  joins `CLONE_NEWNS`, closes the descriptor, and `chdir("/")`s. Runtime
  descriptors are opened with `O_CLOEXEC` and higher inherited descriptors are
  swept by `libcontainer/utils.CloseExecFrom`.
- **`CAP_SYS_PTRACE` / `all` refusal (`shell.go`):** Because a trace-capable
  container could attach to an entering process under A1 before privileges drop,
  `traceCapableGrant` refuses shells into any container granting
  `CAP_SYS_PTRACE` or `all` (`CAP_ALL`).
- **`/dev/pts` mountinfo verification (`shell_linux.go`):** When a PTY is
  requested, `verifyContainerPTS` parses `/proc/<initPid>/mountinfo` and
  requires the last mount at `/dev/pts` to be `devpts` (`hasDevptsMountAt`), so
  a `tmpfs` shadowing `/dev/pts` is refused, and confirms `/dev/pts` is a
  directory.
- **Console socket and PTY master verification (`shell_terminal_linux.go`):**
  `listenConsoleSocket` creates a mode-`0700` Unix socket directory.
  `receiveConsoleMaster` reads with `MSG_CMSG_CLOEXEC`, rejects truncated
  control messages or descriptor counts other than `1`, and calls
  `verifyTerminalMaster` (`S_IFCHR`, `TCGETS`, `TIOCGPTN`). Invalid descriptors
  are closed immediately, the entering process is killed via `pidfd`/signal, and
  the refusal records `doctor-container-terminal-refused`.
- **Relay drain and `closeByID` wait (`shell_linux.go`, `shell_sessions.go`):**
  `linuxShellProcess.wait` drains piped `stdout` and `stderr` relays to EOF
  before closing read ends (for PTYs, gives the relay up to `250 ms` to hit
  `EIO` before force-closing). `shellSessionTable.closeByID` invokes `closeFn`
  and waits up to `shellDrainGrace + 1s` on the session's `ended` channel so an
  immediate `show container session list` reflects the closed session.
- **Shutdown drain (`supervise.go`, `shell_sessions.go`):**
  `supervisor.drain` calls `sessions.drainAll(ctx, shellDrainGrace)` first (2 s
  budget reserved in the 37 s drain budget) before stopping containers.

<!-- source: internal/plugins/container/register_initrole_linux.go -- init, runInitRole -->
<!-- source: internal/plugins/container/initrole_linux.go -- runLibraryInit -->
<!-- source: internal/plugins/container/shell.go -- shellCommandDecl, checkShellPreconditions, traceCapableGrant, handleShellOpen -->
<!-- source: internal/plugins/container/shell_join_linux.go -- startSecondProcess, startSecondProcessLocked, joinNonMountNamespaces, prepareSecondProcessInit -->
<!-- source: internal/plugins/container/shell_linux.go -- linuxShellLauncher.start, linuxShellLauncher.startTTY, linuxShellLauncher.startPiped, linuxShellProcess.wait, verifyContainerPTS, hasDevptsMountAt -->
<!-- source: internal/plugins/container/shell_terminal_linux.go -- listenConsoleSocket, receiveConsoleMaster, verifyTerminalMaster, resizeTerminal -->
<!-- source: internal/plugins/container/shell_sessions.go -- shellSessionTable.admit, shellSessionTable.closeByID, shellSessionTable.drainAll -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.drain -->
<!-- source: vendor/github.com/opencontainers/runc/libcontainer/utils/utils_unix.go -- CloseExecFrom -->
<!-- source: test/container/container-shell-session-list-and-close.ci -- session list, remote-address, cap of 4, and single-session delete -->

## Periodic health-check probes

An instance with a `health-check` presence container (`command`, `interval`
`1..3600` s default `30`, `timeout` `1..300` s default `5` with
`timeout <= interval`, `retries` `1..20` default `3`, optional `start-period`
`1..3600` s) runs periodic probes inside the running container without
introducing a second namespace-entry path (`health_config.go`, `health_probe.go`,
`health.go`).

- **Reuses A1 piped entry (`shell_linux.go`, `shell_other.go`):**
  `newHealthProbeLauncher` returns a `linuxShellLauncher` whose
  `runHealthProbe` calls `startPipedProcess` (`Init: false`, `Setsid: true`,
  sealed runtime binary) and closes `stdin` immediately. On non-Linux hosts,
  `otherShellLauncher.runHealthProbe` refuses with an operator error.
- **No operator shell session footprint:** Probes run directly from the
  supervisor without touching `shellSessionTable`, `show container session list`,
  shell session caps (`session-limit` and daemon cap `16`), shell audit records,
  or `ze_container_shell_*` metrics.
- **Refuses trace-capable containers:** `parseHealthCheck` calls
  `refuseHealthCheckTraceCapable` (via `traceCapableGrant`) at config parse and
  verify, and the runtime probe runner refuses again before launching if a
  trace-capable grant is present.
- **Bounded capture and sanitized output (`health_probe.go`):** Each stream
  reader (`drainPipeBounded`) writes into a `boundedCapture` capped at
  `healthOutputCapBytes = 4096` bytes per stream, discarding excess bytes so a
  noisy probe never stalls on a full pipe. `formatHealthProbeOutput` sanitizes
  via `outputText` (replacing invalid UTF-8 and stripping control characters
  other than tab) and truncates on a UTF-8 rune boundary to at most
  `endedOutputLineBytesMax = 200` bytes for `last-output` and doctor findings.
- **Process-group kill and bounded drain (`shell_linux.go`):** Because
  `runc-03-refuse-setns.patch` sets `Setsid: true`, each probe leads its own
  session and process group (`pgid == pid`). On timeout or cancellation,
  `waitHealthProbe` invokes `killProcessGroup` (`SIGKILL` to `-pgid`, never
  pid `<= 1` or `initPid`). `waitHealthRelays` caps post-exit pipe draining to
  `healthDrainGrace = 250ms` before closing read ends so a detached grandchild
  holding stdout or stderr open cannot stall the probe loop, container stop, or
  the 37-second drain budget.
- **Supervisor loop, live reload, and ephemeral state (`health.go`):**
  `startHealthLoopLocked`, `scheduleHealthProbeLocked`, `fireHealthProbe`,
  `launchHealthProbeLocked`, and `execHealthProbe` run single-flight probes
  using `s.now()` and `s.afterFunc`, guarded by a monotonic generation counter
  (`gen`) so stale completions never overwrite newer state. `health-check` is
  excluded from `instanceConfigEqual` and compared via `healthCheckEqual` in
  `supervisor.install`, so editing `health-check` live-reconfigures probes and
  resets status to `starting` (measuring `start-period` from reload time)
  without restarting the running container. Removing `health-check` calls
  `stopHealthLoopLocked`, clears `codeUnhealthy`, and deletes both health
  metrics. `supervisor.drain` cancels active probe loops and calls
  `waitProbeDones` within the shared 2-second pre-stop grace window alongside
  `sessions.drainAll`. `classifyHealthProbeResult` maps outcomes into
  `healthy`, `unhealthy`, `timeout`, or `error`; `applyHealthOutcomeLocked`
  applies report-only transitions (never restarting the container). Health state
  is strictly in memory and is never persisted in `meta/container/state/{name}`.

<!-- source: internal/plugins/container/health_config.go -- healthConfig, parseHealthCheckField, parseHealthCheck, healthCheckEqual, refuseHealthCheckTraceCapable -->
<!-- source: internal/plugins/container/health_probe.go -- healthOutputCapBytes, healthDrainGrace, healthProbeSpec, healthProbeResult, healthProbeLauncher, boundedCapture, formatHealthProbeOutput -->
<!-- source: internal/plugins/container/shell_linux.go -- newHealthProbeLauncher, linuxShellLauncher.runHealthProbe, startPipedProcess, waitHealthProbe, drainPipeBounded, waitHealthRelays, killProcessGroup -->
<!-- source: internal/plugins/container/shell_other.go -- otherShellLauncher.runHealthProbe -->
<!-- source: internal/plugins/container/health.go -- healthRuntime, startHealthLoopLocked, stopHealthLoopLocked, scheduleHealthProbeLocked, fireHealthProbe, launchHealthProbeLocked, execHealthProbe, classifyHealthProbeResult, applyHealthOutcomeLocked, healthDetailSnapshot, waitProbeDones -->

## The plugin

The plugin is `container`, in `internal/plugins/container`, gated by
`ze_container` in `feature-gates.txt` with its filter package. It owns the
`container` config root and reaches the engine by registration only.

| Piece | What it does today |
|-------|--------------------|
| Config root | `container instance NAME` with `image` (mandatory, 1 to 255 characters: a short name, a whole reference or a reference by digest), `enabled`, `restart` (`never`, `on-failure`, `always`, default `on-failure`), `log` (`buffer`, `system`, `none`, default `buffer`), `stop-timeout` (1 to 30 seconds, default 10), `stop-signal` (`term`, `int`, `quit`, `hup`, `usr1`, `usr2`; absent, the image's signal, else `term`), `memory` (64 to 1048576 mebibytes, default 512), `shared-memory` (1 to 1048576 mebibytes, default 64), `cpu` (1 to 102400 percent of one core, default 100), `process-limit` (1 to 32768, default 256), `entrypoint`, `argument`, `environment` (key `name`, choice `value` or sensitive `secret`), `hostname`, `capability`, `capability-drop`, `host-namespace` (`network`, `pid`, `cgroup`), `user`, `group`, `sysctl`, `device`, `tmpfs`, and `volume`. Cross-leaf and host rules enforce V-2 (per-namespace sysctl allowlist: `kernel.shm*`, `kernel.msg*`, `kernel.sem`, `kernel.hostname`, `kernel.domainname`, `fs.mqueue.*`, `net.*`), V-3 (`shared-memory` plus all `tmpfs` sizes must not exceed `memory`), V-7 (unique cleaned container paths across `volume`/`tmpfs`/`device`, absolute, no `..`), V-8 (`cpu` must not exceed 100 times the host's processors), V-10 (no capability in both `capability` and `capability-drop`; `all` clears defaults before `capability` adds back), and V-11 (any enabled container requires effective UID 0, naming the judged account and UID in the refusal). Every other node of the container work lands with the package that realizes it |
| The image leaf | The schema refuses an instance without it. `parseImage` is the second check of the pair and also runs the store's reference grammar (`registry.ParseReference`), so a reference the store could not complete is refused at the commit, with `set container instance NAME image REFERENCE` as the fix. The runtime parses the leaf, not the image store, because the supervisor builds the resolve request: the value is its `Reference`, as written, and the store completes it again at each resolve. A changed image restarts a running container on the new image, as any other changed runtime setting does ("Restart policy, backoff, reload diffing, and persistent state", below) |
| One rule set | `parseContainerSections` parses and judges a delivery: the runtime's own nodes, then the parse of each config sibling, which judges the sibling's nodes ("The seams inside the plugin", below). `parseContainerSectionsWithPrivilege` runs that parser and then enforces V-11 whenever an enabled container is present; the registration's static verifier (`verifyContainerSections`), reload verify, and boot configure all call it, so `ze config validate` accepts exactly what starts and a non-root process refuses enabled containers while accepting disabled-only or empty configs. The V-11 refusal is marked a host verdict (`diagnostic.HostVerdict`), because it judges the process and not the file, so `ze config validate` reports it under `config-host-backend` rather than `config-plugin-verify`, and a sweep of the repository's configs run as an ordinary user counts it apart from config defects. On boot configure, `tx.Configure` runs before `ensureInitialized`, so a refused config never triggers the start-up sweep |
| A removed root | Arrives as an empty body and parses to a config with no container. Installing that config stops every container. Only a delivery with no container section means "unchanged" |
| Apply | Each config sibling applies its part first, then the supervisor records the desired set, wakes the worker of each container concerned and returns. It never waits for a start. The boot configure arrives before the startup handshake ends, when the engine refuses a worker's calls, so it only records: the plugin's `OnStarted` callback applies the siblings' part, then wakes the workers (`configInstaller.begin`, `supervisor.begin`) |
| Dependency | The `sysctl` plugin, which writes the kernel tunable a container's network namespace needs (below) |
| `request container restart name NAME` | A YANG command node bound to a wire method the plugin's package proxies to the plugin's process. Stops and starts a `running` container (resetting failed-start count and backoff), starts a `stopped` or `failed` container, refuses `disabled` with `set container instance NAME enabled true`, refuses `waiting-image` with `ze create container image reference REFERENCE`, and refuses an unknown container name. Returns JSON with `name`, `state`, and `process-id` |
| `show container list` | The command node `ze-container:show-list` of the same module, proxied the same way and answered from the supervisor's records (`list_cmd.go`): rows under `containers`, below |
| The image commands | Ten more command nodes of the same module, proxied the same way. `handleCommand` looks each up in the image store's table (`image_cmd.go`) before the restart ([image-store.md](image-store.md)), then a sibling's command in the siblings' table |
| Daemon stop | The plugin declares a drain budget of 37 seconds and stops every running container together in its drain handler, the one call of a daemon stop that waits for a plugin (below, "The stop") |
| Plugin start and exit | On first Stage 2 `OnConfigure` (after Stage 1 succeeds and before any container starts in `OnStarted`), the sweep removes what a previous run left. Once an initialized plugin's engine connection closes, whatever still runs is killed at once; a Stage 1 abort neither sweeps nor kills host containers |
| Failure policy | `restart` |

A disabled container is accepted and held in the `disabled` state; an enabled
one is started by its worker.

<!-- source: internal/plugins/container/register.go -- registerContainer, verifyContainerSections -->
<!-- source: internal/plugins/container/config.go -- parseContainerSections, parseSectionsWith -->
<!-- source: internal/plugins/container/container.go -- runContainerEngine, handleCommand -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.install, supervisor.apply, supervisor.restart, supervisor.drain -->

### The container listing

`show container list` answers one row for each configured container, sorted
by name, with the keys `name`, `state`, `reason`, `image`, `digest`,
`restart-count`, `last-exit-status`, and `since`. Adding `| limit name <name>`
(or a positional `<name>` via `DefaultSelector: "name"`) narrows to one
container, and `| extensive` expands each row with `process-id`,
`previous-digest`, `description`, `limits`, `storage-used`, `capabilities`,
`environment` (names only), `attachments`, `ports`, and `volumes`
([operator-surface.md](operator-surface.md)). The rows are read under one hold
of the supervisor's lock, so a state and the record that details it come from
the same moment, and never under a container's lifecycle lock, so a start or a
stop in progress never delays it.

| State | What the row carries |
|-------|----------------------|
| `running` | `digest`, the image the run started from, and `since`, when its entrypoint was released |
| `waiting-image` | `reason` names the reference the store waits for and why it does not hold it, from the store's absent answer: never fetched, a fetch running, a fetch that failed (with its error) or an image the store lost (with the digest and the fetch that brings it back) |
| `failed` | `reason` is the failed record's cause, the step that failed and why, on one line |
| `disabled` | Nothing more |
| `restarting` | `reason` names the next start time, restart count, and last exit status when known |
| `stopped` | `reason` names the last exit status, exit time, and policy keeping it stopped when an exit was recorded |

`image` is the whole reference the container's image leaf completes to, in
every state. An enabled container no start has ended for holds no state yet;
a start in progress shows the state it left, so it is listed as `stopped`
with the reason that no start of it has ended. A container still in
`waiting-image` once the present notice or a changed image ended its wait
says that a start of it is in progress.

<!-- source: internal/plugins/container/list_cmd.go -- listCommandDecl, containerPipeDecls, listCommandRPC, answerContainerList, supervisor.containerRows, waitingReason -->
<!-- source: internal/plugins/container/command_detail.go -- buildDetailRows, buildDetailRow, ContainerLimits, environmentNamesOnly -->
<!-- source: internal/plugins/container/state_view.go -- stateViewOf, extractSingleLimitName, unknownContainerError -->
<!-- source: internal/plugins/container/completion.go -- completeContainerName, containerCandidatesFromTree -->
<!-- test: internal/plugins/container/list_cmd_test.go TestContainerListShowsEachState -->

## The start sequence

Each configured container has one worker, a goroutine that lives while the
container is in the config. Apply wakes it, and it converges the container to
its config: a start when the container is enabled and neither runs nor waits
for its image, a restart when its config changed, a stop when it runs and the
config removed or disabled it. The sequences of one container are serialized
by its lifecycle lock, so the worker, the restart command and the store's
notices never interleave.

| Step | What it does |
|------|--------------|
| Resolve | The supervisor asks the store for the container's name and its configured `image`. The store answers `Ready` or `Absent`. Absent is the `waiting-image` state, and the store's present notice for the completed reference starts the container later |
| Hold | The store keeps the image and the folders until the cleanup ended |
| Contribute | Each participant may add read-only file mounts |
| Root | `mountRoot` mounts an overlay: the image folder is the read-only lower layer, and the upper and work directories are in the writable folder, so what the container writes lands on disk and the image never changes. The mount point is `/run/ze-container/root/NAME` |
| Describe | `describeContainer` fills the library's description: its own pid, mount, network, ipc, uts and cgroup namespaces (omitting any namespace named in `host-namespace`; sharing `network` also omits the loopback setup and skips the participant `created` call while keeping contributions and `ended`), the library's default mounts plus contributed files, `tmpfs` mounts (`mode=1777,size=<N>k,nosuid,nodev,noexec`), and store-provided `volume` bind mounts (`read-only` respected; undeclared image volumes stay in the writable layer), masked and read-only paths, the default and operator-configured device nodes, fourteen capabilities (including `CAP_MKNOD` alongside the default-deny cgroup v2 eBPF device allowlist; `capability-drop` removes named grants or clears all before `capability` adds back), no-new-privileges, the default system-call profile of that capability set ("The system-call filter"), the configured `hostname` or instance name, configured `sysctl` entries, the loopback device, and the control group `/ze-container/NAME` with the configured limits (`Memory` and `MemorySwap` equal to `memory`, `PidsLimit` equal to `process-limit`, `CpuPeriod` 100000 us and `CpuQuota` equal to `cpu` times 1000 us), the cgroup v2 device rules, and `/dev/shm` sized to `shared-memory`. `describeEntrypoint` merges configured `entrypoint`/`argument` (each replacing the image field independently when non-empty) and `environment` (config overrides image by name), with the image's working directory and `resolveProcessUser` (config `user`/`group` override image; named image users/groups resolve inside the mounted overlay root via `os.OpenRoot(rootfs)` refusing symlinks escaping root and failing start naming the unknown user/group) |
| Claim | The kernel tunable `net.core.fb_tunnels_only_for_init_net` is claimed at 1 (below), under the lock that keeps a release from falling between the claim and the create |
| Create | `libcontainer.Create`, then `Container.Start`: the patched parent clones `ze` into the namespaces and the control group, and init blocks before the entrypoint |
| Created call | Each participant gets the init process id and the network namespace path |
| Release | `Container.Exec` lets init execute the entrypoint. The state is `running` |
| Output | Before the start, two pipes become the entrypoint's standard output and standard error, and one reader per pipe copies its lines into the container's output buffer ("The output", below). Standard input is not connected: the library opens `/dev/null` |
| Watch | One goroutine per running container waits for init to exit, then cleans up: destroy (the control group and the library's state directory), unmount the root, wait for the output readers, the ended calls, release the hold. An end of its own with a status other than 0 is recorded for the `container-stopped` check |

A failed step after the create destroys the container, makes the ended calls
and releases the hold. A failed `Container.Start` is destroyed by the library
wrapper itself: the patched parent made the control group before init started,
and the library's own cleanup is not in place yet at that point. A destroy
that fails is recorded as `doctor-container-cleanup-incomplete`.

The cgroup v2 device allowlist is implemented in pure Go (`devices_linux.go`)
using `github.com/cilium/ebpf`, `ebpf/asm`, and `ebpf/link` (`ebpf.CGroupDevice`,
`link.AttachCgroup` with `ebpf.AttachCGroupDevice`), registered into
`cgroups.DevicesSetV2` from `register_devices_linux.go`. It enforces
default-deny in last-match-wins order while allowing the six default char
devices (`/dev/null` 1:3, `/dev/zero` 1:5, `/dev/full` 1:7, `/dev/random` 1:8,
`/dev/urandom` 1:9, `/dev/tty` 5:0), `/dev/ptmx` (5:2), `/dev/pts/*` (136:*),
and any operator-configured `device` nodes resolved from the host with
`os.Stat` at start. Attached `link.Link` handles are retained per cgroup path
for the container's lifetime and closed on failure or in `libraryContainer.destroy()`.
Named image users and groups are resolved inside the mounted rootfs via
`os.OpenRoot(rootfs)` (`user_linux.go`), refusing symlinks that escape the root
and failing start with an operator error naming the unknown user or group.

<!-- source: internal/plugins/container/supervise.go -- supervisor.work, supervisor.converge, supervisor.startLocked, supervisor.run, supervisor.watch, supervisor.cleanup, supervisor.stopLocked -->
<!-- source: internal/plugins/container/library_linux.go -- patchedLibrary.create, libraryContainer.kill, libraryContainer.destroy -->
<!-- source: internal/plugins/container/describe_linux.go -- describeContainer, describeNamespaces, effectiveCapabilities, describeEntrypoint, mergeEnvironment -->
<!-- source: internal/plugins/container/devices_linux.go -- defaultDeviceRules, resolveHostDevice, setDevicesV2, closeDeviceFilter, buildDeviceFilterInstructions -->
<!-- source: internal/plugins/container/register_devices_linux.go -- init -->
<!-- source: internal/plugins/container/user_linux.go -- resolveProcessUser, lookupPasswdInRoot, lookupGroupInRoot -->
<!-- source: internal/plugins/container/config_grants.go -- parseInstanceGrants, isNamespacedSysctl, checkUniqueContainerPaths -->
<!-- source: internal/plugins/container/rootfs_linux.go -- mountRoot, unmountRoot -->
<!-- test: internal/plugins/container/describe_linux_test.go TestDescriptionHasTheDefaultConfinement, TestDescriptionSharesOnlyTheNamedHostNamespaces, TestImageConfigurationMergesWithTheConfig, TestImageUserNameIsResolvedInsideTheRoot, TestDeclaredVolumeWithoutConfigIsNotMounted, TestDescriptionDropsNamedCapabilities -->
<!-- test: internal/plugins/container/devices_linux_test.go TestBuildDeviceFilterInstructionsCoversDefaultsAndWildcards, TestResolveHostDeviceRefusesMissingAndRegularFiles -->

### The output

The create makes two pipes and hands their write ends to the library's
process as the entrypoint's descriptors 1 and 2, the shape the plugin process
package uses for a forked plugin's stderr: a pipe the command did not create
is never closed by its wait, so a reader sees every byte. The daemon closes
its copy of the write ends once the start returned, so only the container's
processes hold them, and each reader reaches end of file once the control
group is empty. No idle bound applies: every writer dies with the group.

Each reader cuts its stream into lines and adds one row per line to the
container's buffer: a sequence number rising by one from 1, the time, the
stream and the line without its line end. A line longer than 4096 bytes
becomes several rows, cut at a character boundary, so nothing is lost and no
character is split. A byte sequence that is not UTF-8 becomes the replacement
character, and every control character but the tab is stripped, the carriage
return of a CRLF line end and the escape of a terminal sequence included, so
a row can neither drive a terminal nor forge a line of Ze's log.

The buffer holds the newest 1 MiB of rows; each row costs its line and 64
bytes, so a stream of empty lines is bounded too. A reader only copies into
memory, and the buffer drops its oldest rows to make room, so a container
never waits on its output. A read after a sequence number answers the rows
after it and how many rows after it were dropped, so a reader that fell
behind learns how much it missed. A container keeps its buffer across its
starts and loses it when it leaves the configuration; the buffer is in
memory, so a daemon restart loses it too. The `log` leaf selects what happens to each sanitized, length-bounded line:
- `buffer` (default): capture into the 1 MiB bounded in-memory ring buffer.
- `system`: capture into the buffer and emit each sanitized line to Ze's logger (`s.log.Info` with `"name"`, `"stream"`, and `"line"`).
- `none`: drain both pipes without buffering or logging; switching to `none` on reload clears any previously buffered rows.

`show container log` reads sanitized rows from the buffer (optional `lines`
`1..10000` default `100`, optional `after` sequence cursor, selected via
`| limit name <name>` or positional `<name>`), and `monitor container log`
polls every 250 ms over SSH/CLI while serving a one-shot sample of the newest
100 rows on REST, gRPC, MCP, and web (`command_log.go`, `register_stream.go`).

The destroy waits for both readers, so once the cleanup ended every line the
container wrote is in its buffer. A container whose entrypoint ended on its
own, with no stop asked for, takes the `stopped` state; with a status other
than 0 the watcher records it for the `container-stopped` check and logs it
at `Warn` under `doctor-container-stopped`, both carrying the status and the
newest five rows, each cut at 200 bytes, so the operator reads the
container's own explanation. The record lasts as long as the stopped state.
An end that a stop asked for (a config change, the restart command, the drain
or the plugin's exit) is not recorded.

<!-- source: internal/plugins/container/output.go -- outputBuffer, outputText, runeCut, outputSet, endedCause, copyOutputLinesWithMode -->
<!-- source: internal/plugins/container/output_linux.go -- attachOutput, containerOutput -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.watch, supervisor.recordFailedExitLocked -->
<!-- test: internal/plugins/container/output_test.go TestOutputBufferKeepsTheNewestBytes, TestOutputBufferBoundsEmptyLines, TestOutputTextStripsControlCharacters, TestContainerEndedOnItsOwnIsReportedWithItsOutput -->
<!-- test: internal/plugins/container/output_linux_test.go TestCopyOutputLinesCutsALongLineAtACharacterBoundary, TestCopyOutputLinesKeepsTheOrderOfAStream, TestOutputPipesNeverBlockTheContainer -->

### The stop

A stop, whether a config change removed or disabled the container, the
restart command asked for it or the daemon stops, sends the container's init
its stop signal: the config's `stop-signal`, else the signal the image
declares (a name, with or without `SIG`, or a number), else the termination
signal. An image signal Ze cannot read refuses the start, with the
`stop-signal` statement as the fix, rather than a guess that would end in a
kill. The signal and the stop timeout are fixed when the container starts, so
the stop of a container the config no longer holds still has them.

The stop then waits the container's `stop-timeout`. A container still running
after it is killed through its control group (`cgroup.kill`), which reaches
every process of it whatever session or group it joined, and the stop waits up
to 5 seconds for the cleanup. A container killed at its timeout is logged at
`Warn` and recorded for the `container-stop-killed` check
(`doctor-container-stop-killed`, with the `stop-timeout` statement as its
fix). Init of a pid namespace gets no signal it set no handler for, so a
workload that installs none is killed at its timeout.

The stop drain is the one call of a daemon stop that waits for a plugin, and
its budget of 37 seconds is declared at Stage 1, before any config. The drain
handler spends it in order: up to 2 seconds for the shell sessions (the shell
work's), up to 30 seconds for the stop signals, which is why `stop-timeout` is
at most 30, and 5 seconds for the kills and the cleanups. It stops every
container together: each gets its stop signal first, then each is waited for
until its own timeout counted from the same moment, so the drain waits the
longest timeout among them, never their sum. From the drain's start no
container starts, and the drain takes every container's lifecycle lock, so a
start in progress ends before the set to stop is read. A second signal during
the drain aborts it: the engine stops waiting and closes the connection, the
drain's context ends, and every container still running is killed at once,
with no stop-killed record, because its stop was cut short. When the
engine connection closes with containers still running, because the stop
skipped the drain, the plugin's exit kills them at once (`killRunning`).

<!-- source: internal/plugins/container/stop.go -- stopSignalOf, killCleanupTimeout -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.stopTogether, awaitEnd, supervisor.drain, supervisor.killRunning -->
<!-- test: internal/plugins/container/stop_test.go TestStopSendsTheSignalThenKillsAfterTheTimeout, TestDrainSignalsEveryContainerBeforeAnyKill, TestForcedDrainKillsAtOnce -->

### The sweep of what a previous run left

A daemon that was killed or crashed leaves its containers running, because a
container takes a session of its own and the patched library refuses a
parent death signal. Containers are never adopted (the owner's ruling): on first Stage 2
`OnConfigure`, after Stage 1 succeeds and before any container starts in
`OnStarted`, the sweep reads the plugin's own directories, the control groups
under `/sys/fs/cgroup/ze-container`, the root mounts under
`/run/ze-container/root` and the library's state directories under
`/run/ze-container/state`, and for each container it finds there it kills the
processes of its control group, waits up to 5 seconds for the group to empty,
removes it, unmounts the root, removes the mount point and removes the state
directory, which would otherwise refuse a new container of the same name. A
Stage 1 abort never sweeps or kills host containers. Each participant gets the
ended call for each leftover. Each is logged
at `Warn` by name under `doctor-container-cleanup-incomplete`. One the kernel
refused to remove whole is kept for the `container-cleanup-incomplete` check,
configured or not, with `ze signal reboot` as its fix, until that container
runs again. A configured container is then started as a new process when the
plugin has started, as at any boot.

<!-- source: internal/plugins/container/sweep_linux.go -- sweepLeftovers, sweepContainer, killControlGroup, removeRootMount -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.sweep, supervisor.problemsOf -->
<!-- test: internal/plugins/container/stop_test.go TestSweepEndsEveryLeftoverBeforeAnyStart -->

### The kernel's fallback tunnel devices

Ze's kernel builds the tunnel drivers in, and the kernel gives every new
network namespace one fallback device of each tunnel kind (`gre0`, `gretap0`,
`erspan0`, `ip6gre0`, `ip6tnl0`, `sit0`, `tunl0`) unless the host-wide tunable
`net.core.fb_tunnels_only_for_init_net` says otherwise: 0 creates them in every
namespace, 1 in the initial namespace only, 2 in none. The kernel reads the
value when it creates a namespace. A container sees only the links Ze gives
it, its loopback device and its network attachments, so before every create
the plugin claims the value 1 through the `sysctl` plugin's default event,
under its own name as the source (`sysctlClaim`, `tunables.go`). 1 keeps the
devices in the initial namespace, where the host's own configuration may use
them. The emit reaches the `sysctl` plugin's handler before it returns, so the
claim reads the kernel's value back: a value other than 1 or 2 refuses the
start. The configuration outranks a plugin's default, so an operator who sets
the key to 0 sees each enabled container in the `failed` state, and `ze show
doctor` reports `doctor-container-failed` with the statement that sets it back
to 1. Once the configuration holds no enabled container, a worker clears the
claim and the `sysctl` plugin restores the kernel's original value, as it does
when the daemon stops. No other shipped code relies on the fallback devices in
a namespace it creates: the only namespaces Ze creates outside a container are
the throwaway namespaces of the kernel capability probes
(`kernelcap.InThrowawayNetworkNamespace`: the MPLS label space and the xfrm
interface kind), which ask for neither.

<!-- source: internal/plugins/container/tunables.go -- sysctlClaim, fallbackTunnelsKey -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.createWithTunables, supervisor.releaseTunablesWhenIdle, supervisor.begin -->
<!-- test: internal/plugins/container/supervise_test.go TestTunablesAreClaimedBeforeEveryCreate, TestBootConfigureStartsNothingBeforeBegin -->

### The test store and its fixture image

A functional test needs an image and no network. A `zetest` build, the
functional-test daemon, has a test store (`storeseam_zetest.go`): every
container resolves to one fixture image, a folder holding `ze-containerprobe`,
which the harness builds beside `ze` and the store copies into the image. The
private key `ze.test.container.store` names the store's directory: the image
is `image/` and each container's writable layer `layer/NAME`. The key also
chooses the store: the engine entry builds the test store when the key is set
and the image store package's store otherwise (`engineStoreFactory`), so a
`zetest` daemon links both and registers only one, and a test that names no
fixture store runs the real store. The probe's `run` mode is the entrypoint: it
appends a line to `/starts`, writes what it sees to `/report`, and records its
stop signal in `/signals` before it exits. A container whose name starts with
`stubborn` gets the `run-ignoring-stop` mode, which records every stop signal
and keeps running until it is killed. A container whose name starts with
`talking` gets the `run-talking` mode, which writes one known line to each of
its standard output and standard error and exits with status 3; on the host,
`stopped-finding` waits until the daemon's doctor answer holds its stopped
finding with both lines. On the host, `verify` judges the report,
`confined` judges the default confinement in it (only its own process, its
cgroup as the root, the default capability mask, and the filter's EPERM for
`unshare(0)` and ENOSYS for call 470, after making both calls on the host to
show the host answers otherwise), `gone` waits until a container left no control group, root mount or library
state and judges the time from its stop signal to its end, `starts` counts
its starts and the processes of its control group, and `drive` runs a daemon
itself, for a second signal during the drain or a config reload.

A test puts its store at `/run/ze-container-test-$PORT`, never in its work
directory. In the QEMU guest the work directory is on the 9p share of the
checkout, and an overlay cannot take a 9p directory as its upper layer; `/run`
is tmpfs there and on the appliance. The probe's `reset` mode runs before the
daemon starts and removes the store, so a report an earlier run left behind
cannot pass the test. It refuses any path outside `/run/ze-container-test-*`.

`ze-containerprobe` also provides `run-oom`, `run-forkbomb` (with `hold`), and `run-cpuburn` for container names prefixed `oom`, `forkbomb`, and `cpuburn`, paired with the host verifiers `limit-finding`, `process-limit-ok`, and `cpu-limit` (`internal/test/containerprobe/limits.go`).

A container test runs no shell or Python helper of its own
(`docs/architecture/testing/ci-format.md`, "A step never runs a script of its
own"), so what such a helper did is a probe mode, named in one table
(`extraModes`, `hostcheck.go`) and listed by the probe's usage line:

| Mode | What it does |
|------|--------------|
| `absent PATH...` | Requires each path to be absent now, a removed resolver file, bridge or volume folder |
| `no-marked TEXT` | Requires no host network device to carry TEXT in its alias, where the owned-device mark lives |
| `shared-netns STORE NAME` | Requires a host-network container's report to name the host's network namespace |
| `fds NAME` | Prints every descriptor of the container's entrypoint and requires each to be `/dev/null` at 0, a pipe at 1 and 2, or a runtime event or `cpu.max` descriptor |
| `resolver NAME exact\|prefix\|has SERVER...` | Judges the container's `/etc/resolv.conf`, read through `/proc/PID/root`, against its host file under `/run/ze-container/resolv` |
| `bridge-filter TABLE CHAIN BRIDGE` | Reads the same-bridge rule's counter and requires it to agree with `bridge-nf-call-iptables` |
| `host-end-of NAME BRIDGE END-FILE [PID-FILE]`, `kept NAME BRIDGE PID-FILE END-FILE DROPPED-END-FILE` | Record the bridge member whose ifindex is the container's `eth0` iflink, then require the kept container's process and host end and the dropped host end gone |
| `swap-file LIVE BACKUP SOURCE`, `restore-file LIVE BACKUP` | Replace a host file for the test and put it back, or remove it when it did not exist |
| `stage-unprivileged DIR UID FILE...`, `as UID GID PROGRAM...` | Stage a copy of ze and the configs an unprivileged account can read, and run a program as that account with no supplementary group |
| `kill-process RECORD WORD...`, `respawned RECORD WORD...` | SIGKILL the one process whose arguments hold the words (a declare-mode process excluded), and wait for exactly one other to replace it (`process.go`) |
| `inside NAME read\|blocked ADDRESS PORT`, `inside NAME resolve SERVER QNAME ADDRESS`, `read ADDRESS PORT` | Dial or query from the container's network namespace, entered by `setns` on the probe's locked thread, or from the namespace `ip netns exec` started the probe in (`inside.go`) |
| `peer-line ADDRESS PORT LINE`, `peer-source ADDRESS PORT` | A peer for `ip netns exec`, answering each connection with LINE or with the address it came from |
| `layers mark\|updated\|rolled-back\|cleared DATA NAME MARKER`, `volume-kept write\|updated\|rolled-back DATA NAME`, `image-delete ready\|check UNUSED USED NAME` | Judge the writable layers, a volume and the image listing across an image update, its rollback, a layer clear and an image deletion (`generations.go`) |
| `health-wait NAME SECS [KEY=VAL...]`, `doctor-absent CODE NAME SECS`, `session-count COUNT NAME`, `metrics-wait URL SECS SUBSTR...`, `metrics-absent URL SECS SUBSTR...` | Host-side health-check verifiers (`health.go`): poll `show container list \| limit name NAME \| extensive \| json` for matching health/detail/same-run predicates, poll `show doctor \| json` until a finding disappears, verify `show container session list \| json` count and owner, and poll Prometheus `/metrics` until required series appear or removed series disappear |

Inside the container mini-shell (`shell_modes.go`), health-check tests also use
five built-in subcommands: `health-file <path>` (exits `0` with `health=ok` when
the path exists, `1` with `health=missing` otherwise), `touch <path>`,
`rm <path>`, `health-noisy <exit-code>` (emits >4 KiB per stream with ANSI
escapes and an invalid UTF-8 byte before exiting with `<exit-code>`), and
`health-hang-grandchild <ms>` (spawns a detached `Setsid` child holding stdout
and stderr open while both sleep `<ms>` milliseconds).

<!-- source: internal/plugins/container/storeseam_zetest.go -- engineStoreFactory, testStore.Resolve, installProbe -->
<!-- source: internal/plugins/container/cgroup_events.go -- cgroupEvents, readCgroupEvents, parseCgroupEventKey -->
<!-- source: internal/plugins/container/metrics.go -- bindMetrics, addOOMKills, metricOOMKillsTotal -->
<!-- source: internal/test/containerprobe/limits.go -- runOOM, runForkbomb, runHold, runCPUBurn, limitFinding, processLimitOK, cpuLimit -->
<!-- test: internal/plugins/container/cgroup_events_test.go TestParseCgroupEventKey, TestReadCgroupEventsFromDirectory, TestSupervisorRecordsOOMAndPidsEventsAndCountsOOMKills -->
<!-- test: internal/plugins/container/config_test.go TestConfigRulesRefuseALimitBelowItsFloor, TestConfigRulesOfTheVerifyTable -->
<!-- test: internal/plugins/container/describe_linux_test.go TestDescriptionAppliesConfiguredLimits -->
<!-- source: internal/plugins/container/storeseam_engine.go -- engineStoreFactory -->
<!-- source: internal/test/containerprobe/main.go -- observe, verify, reset, storePrefix -->
<!-- source: internal/test/containerprobe/hostcheck.go -- extraModes, runExtraMode, absent, noMarked, sharedNetns, fds, resolver, bridgeFilter, hostEndOf, kept, swapFile, restoreFile, stageUnprivileged, asUser -->
<!-- source: internal/test/containerprobe/process.go -- killProcess, respawned, matchingProcesses -->
<!-- source: internal/test/containerprobe/inside.go -- inside, insideRead, resolve, dnsQuery, dnsAnswers, peer -->
<!-- source: internal/test/containerprobe/netns_linux.go -- enterNetwork -->
<!-- source: internal/test/containerprobe/generations.go -- layers, volumeKept, imageDelete -->
<!-- source: internal/test/containerprobe/health.go -- runHealthWait, runDoctorAbsent, runSessionCount, runMetricsAbsent -->
<!-- source: internal/test/containerprobe/shell_modes.go -- shellHealthFile, shellTouch, shellRm, shellHealthNoisy, shellHealthHangGrandchild -->
<!-- test: internal/test/containerprobe/hostcheck_test.go TestFdAllowed, TestHoldsRunAndDeclaring, TestResolverChecks, TestBridgeCounterAndAgreement, TestDNSQueryAndAnswers, TestImageListingJudges, TestLayerJudges, TestExtraModesTable -->
<!-- source: internal/test/containerprobe/confinement_linux.go -- observeConfinement, confined -->
<!-- source: test/container/container-default-confinement.ci -- default confinement functional test (14 capabilities incl. CAP_MKNOD) -->
<!-- source: test/container/container-memory-limit.ci -- AC-3 memory OOM kill and doctor finding functional test -->
<!-- source: test/container/container-process-limit.ci -- AC-4 process-limit EAGAIN and doctor finding functional test -->
<!-- source: test/container/container-cpu-limit.ci -- AC-5 CFS bandwidth cpu.max throttling functional test -->
<!-- source: test/container/kernel-capability-container.ci -- AC-13 forced-absent CONFIG_CFS_BANDWIDTH refusal functional test -->
<!-- source: test/container/container-default-devices.ci -- AC-8 masked/read-only paths, default devices, no-new-privileges, hostname test -->
<!-- source: test/container/container-root-and-volumes.ci -- AC-9 overlay writable layer, undeclared volume, tmpfs reset test -->
<!-- source: test/container/container-grants.ci -- AC-6 host-namespace pid, device grant, and namespaced sysctl functional test -->
<!-- source: test/container/container-image-user.ci -- AC-21 root-scoped passwd user resolution and unknown user failure test -->
<!-- source: test/container/container-output-reaches-operator.ci -- stopped container output in doctor finding test -->
<!-- source: test/container/container-list-shows-state.ci -- show container list waiting-image and running state test -->
<!-- source: test/container/container-restart-on-failure.ci -- AC-10 on-failure exponential backoff restart test -->
<!-- source: test/container/container-restart-never.ci -- AC-10 restart never stays stopped test -->
<!-- source: test/container/container-restart-command.ci -- AC-22 request container restart name across states test -->
<!-- source: test/container/container-output.ci -- AC-16 log system and log none functional test -->
<!-- source: test/container/container-state-survives-restart.ci -- AC-20 persistent exit status across daemon restart test -->
<!-- source: test/container/container-reload-keeps-unchanged.ci -- AC-18 reload keeps unchanged container running test -->
<!-- source: test/container/container-not-privileged-refused.ci -- AC-15 V-11 non-root refusal across validate, doctor, start, and reload -->
<!-- source: test/container/container-external-plugin.ci -- AC-17 forked container plugin lifecycle test -->
<!-- source: test/container/container-plugin-killed-external.ci -- AC-17 and AC-12 killed forked plugin sweep and restart test -->
<!-- source: test/container/container-then-external-plugin.ci -- AC-19 no leaked fds and external plugin restart after container start -->
<!-- source: internal/le/test/qemu/containerboot.go -- appliance container boot proof -->
<!-- source: test/appliance/appliance-container-qemu.ci -- appliance container boot QEMU wrapper -->
<!-- source: internal/test/containerprobe/network.go -- observeNetwork, reachFact, defaultRoute, judgeNetwork, hostEnd, unlinked -->

## Doctor codes, runtime checks and the kernel requirement

The plugin registers every code it owns from its own package
(`registerContainerDiagnosticCodes`), never from the always-on code table, so
a build without `ze_container` holds none of them. `ze show diagnostic <code>`
explains each one.

| Code | Problem | Reported by |
|------|---------|-------------|
| `doctor-container-not-privileged` | The process that judged a container config does not run as root | Post-config check `container-privilege` |
| `doctor-container-cgroup-unavailable` | The cgroup v2 hierarchy is not at `/sys/fs/cgroup`, or a controller cannot be enabled | Post-config check `container-cgroup` |
| `doctor-container-seal-copies-binary` | The init binary can only be sealed by copying it into memory | Post-config check `container-seal` |
| `doctor-container-out-of-memory` | A container was killed for memory | Runtime check `container-out-of-memory` |
| `doctor-container-process-limit` | A container reached its process limit | Runtime check `container-process-limit` |
| `doctor-container-stop-killed` | A container ignored its stop signal and was killed | Runtime check `container-stop-killed` |
| `doctor-container-cleanup-incomplete` | A container left processes, a control group or a mount behind | Runtime check `container-cleanup-incomplete` |
| `doctor-container-failed` | A container the configuration enables does not run: its last start failed | Runtime check `container-failed`, as an error |
| `doctor-container-stopped` | A container's entrypoint ended on its own with a status other than 0, and the container stays stopped | Runtime check `container-stopped`, with the status and the last output ("The output") |
| `doctor-container-port-blocked` | A published port is blocked by the operator's firewall policy: a base chain at the forward hook has policy drop and no accepting term names the network's bridge or the container's address | The network package's check `container-port-blocked`, as a warning, with the accepting term as `set firewall` lines (`network.md`, "The firewall policy and the port-blocked check") |
| `doctor-container-image-absent` | A container is in `waiting-image` because its image is absent from the store | Spanning runtime check `container-image-absent` (order 806), as a warning, with `ze create container image reference REFERENCE` as fix |
| `doctor-container-restarting` | A container restarted three or more times since its last 60 s stable run | Spanning runtime check `container-restarting` (order 807), as a warning, with `ze show container log \| limit name NAME` as fix |
| `doctor-container-store-orphan` | The image store holds a writable layer or volume that the configuration no longer declares | Spanning runtime check `container-store-orphan` (order 808), as a warning, with `ze clear container layer name NAME` or `ze delete container volume name VOLUME instance NAME` as fix |
| `doctor-container-session-process-survived` | A shell session process remained alive after `SIGHUP` and `SIGKILL` | Spanning runtime check `container-session-process-survived` (order 809), as a warning, with `ze request container restart name NAME` as fix |
| `doctor-container-terminal-refused` | A container sent a non-PTY-master descriptor on the console socket | Spanning runtime check `container-terminal-refused` (order 810), as a warning, with `ze show container log \| limit name NAME` as fix |
| `doctor-container-unhealthy` | A running container's configured `health-check` reached `retries` consecutive failures past `start-period` | Spanning runtime check `container-unhealthy` (order 811), as a warning, with `ze show container list \| limit name NAME \| extensive` as fix |
| `doctor-container-kernel-cpu-limit-unavailable`, `doctor-container-kernel-cpu-limit-unknown` | The kernel has no hard CPU limit, or Ze could not tell | The kernel enrolment `container-cpu-limit` |

The three host checks (`container-privilege`, `container-seal`, and
`container-cgroup`) run in the `post-config` phase on Linux whenever a
container is enabled (`containerInUse`). `container-privilege` shares
`checkHostPrivilege` with V-11 and reports `doctor-container-not-privileged`
at error severity, naming the account (or decimal UID fallback) and UID it
judged. `container-seal` returns silently for non-root callers (where
`container-privilege` owns the error) and otherwise probes whether
`/proc/self/exe` is already a sealed memfd (`exeseal.IsSelfExeCloned`) or
whether a read-only lower-only `fsopen("overlay")` mount succeeds without
copying the binary; failure emits `doctor-container-seal-copies-binary` at
warning severity.

<!-- source: internal/plugins/container/privilege.go -- currentEuid, currentUsername, checkHostPrivilege, checkContainerPrivilege, parseContainerSectionsWithPrivilege -->
<!-- source: internal/plugins/container/doctor_host_linux.go -- registerHostDoctorChecks, checkContainerPrivilegeDoctor, checkContainerSeal, probeInitSeal, probeOverlaySeal -->
<!-- source: internal/plugins/container/doctor_cgroup_linux.go -- checkContainerCgroup, probeCgroupV2, checkCgroupControllers -->
<!-- source: internal/plugins/container/register_kernelcap_linux.go -- init -->
<!-- test: internal/plugins/container/privilege_test.go TestHostPrivilegeRefusesNonRootWithEnabledContainer -->
<!-- test: internal/plugins/container/doctor_host_linux_test.go TestContainerHostDoctorChecksAreRegistered, TestContainerPrivilegeDoctorCheck, TestContainerSealDoctorCheck -->
<!-- test: internal/plugins/container/doctor_cgroup_linux_test.go TestContainerCgroupDoctorCheckIsRegistered, TestContainerCgroupDoctorCheckReportsMissingControllers -->

### Library integration tests

`internal/plugins/container/library_integration_linux_test.go` and
`internal/plugins/container/shell_join_linux_test.go` (build tag
`integration && linux`, included in the QEMU integration package list) run
directly against the patched `libcontainer` with a `TestMain` that calls
`earlyrole.Dispatch()` so the re-executed test binary enters the container
init role:

| Test | Verifies |
|------|----------|
| `TestPatchedLibraryRefusesAParentDeathSignal` | H-1 refuses a container config with `ParentDeathSignal` set |
| `TestPatchedLibraryStartsSecondProcessInContainer` | H-3 and H-7 start a non-init process (`Init: false`) inside an existing container in its non-mount namespaces |
| `TestContainerInitRunsFromASealedBinary` | At the created call (before `Exec`), init's `/proc/<pid>/exe` neither resolves to nor matches the on-disk test binary |
| `TestContainerInitFootprintIsBelowTheMemoryFloor` | Init's cgroup v2 `memory.peak` before `Exec` stays below the 64 MiB memory floor |
| `TestShellRunsFromASealedBinary` | Entering a running container (`Init: false`) runs from a sealed binary rather than the on-disk binary |
| `TestNoDaemonThreadStaysInContainerNamespaces` | After 100 joins, no live OS thread of the parent process remains in a container namespace |

<!-- test: internal/plugins/container/library_integration_linux_test.go TestPatchedLibraryRefusesAParentDeathSignal, TestPatchedLibraryStartsSecondProcessInContainer, TestContainerInitRunsFromASealedBinary, TestContainerInitFootprintIsBelowTheMemoryFloor -->
<!-- test: internal/plugins/container/shell_join_linux_test.go TestShellRunsFromASealedBinary, TestNoDaemonThreadStaysInContainerNamespaces -->

### Runtime checks

The six runtime checks are declared in the plugin's Stage 1 registration
(`engineRegistration`) at the `runtime` phase and answered by its doctor
callback (`supervisor.answerDoctorCheck`), because the records they read live
in the plugin's process, internal and forked alike
(`docs/architecture/doctor-and-health-checks.md`, "The runtime phase"). One
table, `runtimeDoctorChecks`, holds each check's declaration, the problem it
reports and its fix, so a declared check is an answered check. A name the
plugin did not declare is refused, never answered as healthy.

Each finding names the container and carries the command that fixes it: the
`set container instance NAME` statement of the limit or the stop timeout to
raise, or `ze request container restart name NAME` for a cleanup that did not
finish. A container that runs, or ran, is reported as a warning; a container
the configuration enables and that does not run is an error.

The supervisor holds the records: one entry for each container and kind of
problem (`supervisor.recordProblem`, `supervisor.problemsOf`). A record is
refused for a container the configuration does not hold, and a container that
leaves the configuration takes its records with it. The cleanup writes the
`container-cleanup-incomplete` record when a destroy fails or a stop does not
end. Where a start fails, `supervisor.setFailed` sets the `failed` state,
logs the failure at `Warn` under `doctor-container-failed` and writes the
`container-failed` record with its detail: the step that failed, why, the
underlying error, and the fix the refusal names (`failureDetail`). The record
lasts exactly as long as the state: a later start that runs or waits for its
image clears it, and so does a configuration that disables or removes the
container. Ze starts a failed container again at the next configuration commit
and at the restart command. The stop writes the `container-stop-killed`
record when it kills a container at its stop timeout, and the sweep keeps
each leftover it could not remove for the `container-cleanup-incomplete`
check (above). The out-of-memory and process-limit records are populated by sampling cgroup v2 `memory.events` (`oom_kill`) and `pids.events` (`max`) in `supervisor.sampleContainerEvents` (`cgroup_events.go`): once in `watch` after `wait()` returns and before `destroy()` removes the control group, and live from `answerDoctorCheck` whenever `container-out-of-memory` or `container-process-limit` is queried for running containers. Newly observed `oom_kill` deltas also increment the Prometheus counter `ze_container_instance_oom_kills_total` (labelled by `name`, registered via `Registration.ConfigureMetrics` in `metrics.go`) without double-counting across live doctor queries and exit sampling.

The six spanning runtime checks (`container-image-absent`, order 806;
`container-restarting`, order 807; `container-store-orphan`, order 808;
`container-session-process-survived`, order 809; `container-terminal-refused`,
order 810; `container-unhealthy`, order 811) are declared in
`spanningDoctorChecks` beside `runtimeDoctorChecks` and `storeDoctorChecks`,
with report-bus event codes registered by `registerSpanningEventCodes`.
Alongside `ze_container_instance_oom_kills_total`, `metrics.go` exports the
state and health metrics (`ze_container_instances`,
`ze_container_instance_running`, `ze_container_instance_restarts_total`,
`ze_container_instance_last_exit_status`, `ze_container_instance_healthy`, and
`ze_container_instance_health_checks_total`) updated by `syncStateMetrics` and
probe completion, and cleaned up by `deleteInstanceMetrics` and
`deleteInstanceHealthMetrics` ([operator-surface.md](operator-surface.md)).

<!-- source: internal/plugins/container/doctor.go -- containerDiagnosticCodes, runtimeDoctorChecks, spanningDoctorChecks, orderImageAbsent, orderRestarting, orderStoreOrphan, orderUnhealthy, codeUnhealthy, registerSpanningEventCodes, runtimeDoctorCheckDecls, supervisor.answerDoctorCheck, supervisor.answerUnhealthy -->
<!-- source: internal/plugins/container/metrics.go -- bindMetrics, syncStateMetrics, deleteInstanceMetrics, setInstanceHealthy, incInstanceHealthCheck, deleteInstanceHealthMetrics, addOOMKills, incRestarts -->
<!-- source: internal/plugins/container/register.go -- registerContainerDiagnosticCodes -->
<!-- source: internal/plugins/container/container.go -- engineRegistration -->
<!-- source: internal/plugins/container/supervise.go -- supervisor.recordProblem, supervisor.problemsOf, supervisor.setFailed, failureDetail -->
<!-- test: internal/plugins/container/doctor_test.go TestContainerDoctorChecksAnswerThroughTheCallback, TestContainerDiagnosticCodesRegisterFromThePlugin, TestFailedStartIsReportedWhileTheContainerIsFailed -->

### The kernel requirement

A container's hard CPU limit needs CPU bandwidth control
(`CONFIG_CFS_BANDWIDTH`): without it a control group has no `cpu.max` file.
The plugin enrols it as the kernel capability `container-cpu-limit`
(`docs/architecture/doctor-and-health-checks.md`, "Kernel capabilities: one
enrolment, three callers"), so `ze config validate`, the start and a reload
refuse a configuration that holds a container to run on a kernel without it,
and doctor names it. A configuration whose containers are all disabled is not
judged: nothing runs.

A capability of this plugin is named `container-NAME`, and its two codes are
`doctor-container-kernel-NAME-unavailable` and
`doctor-container-kernel-NAME-unknown`. The probe reads whether
`/proc/sys/kernel/sched_cfs_bandwidth_slice_us` exists, a setting the
scheduler registers only under that option. It answers unknown, never absent,
when `/proc/sys/kernel` cannot be read, and unknown refuses nothing.

`deploy/kernel/runtime/runtime.config` requests `CONFIG_CFS_BANDWIDTH` and
`CONFIG_FAIR_GROUP_SCHED`, which it depends on. `deploy/kernel/runtime/runtime.require`
declares both, with `CONFIG_TMPFS` and `CONFIG_MEMFD_CREATE`, so a kernel
build that loses one fails. A runtime kernel built before this change holds
no `CONFIG_CFS_BANDWIDTH`.

<!-- source: internal/plugins/container/kernelcap_linux.go -- containerKernelCapabilities, containerInUse, cpuLimitProbe, sysctlPresence -->
<!-- source: internal/plugins/container/register_kernelcap_linux.go -- init -->
<!-- test: internal/plugins/container/kernelcap_linux_test.go TestContainerKernelCapabilitiesAreEnrolled, TestSysctlPresenceTellsAbsentFromUnknown -->

## The seams inside the plugin

The image store, the container networks and the shell are sibling packages of
this plugin and run in its process. Each registers from its own `init()`, and
the runtime package imports none of them.

| Seam | Declared in | Direction |
|------|-------------|-----------|
| Image store | `storeseam.go`: `Store`, `StoreNotices`, `SetStoreFactory`; `storeseam_operations.go`: `ImageOperations` | The runtime asks the store to resolve and hold a container (`Ready` or `Absent`, never an empty answer). The store tells the runtime that an image is present, or to restart a container. The image commands ask a store that is also an `ImageOperations`, and refuse when it is not ([image-store.md](image-store.md)) |
| Participants | `participant.go`: `Participant`, `RegisterParticipant` | Before create, a participant contributes read-only file mounts. After create and before the entrypoint runs it gets the created call, with the container's name, its init process id and its network namespace path. After the container's processes are gone it gets the ended call |
| Contributed mounts | `filemount.go`: `checkFileMount`; `describe_linux.go`: `contributedMounts` | The supervisor admits a contribution only when it is a regular host file (a symbolic link is refused), both paths are absolute and clean, the container path is not the root, lies under none of `/dev`, `/proc` and `/sys`, where the runtime mounts its own filesystems, and no other contribution names it. Anything else fails the start before the create, naming the participant. The description binds each admitted file at its container path, read-only, with no execution, no set-user program and no device |
| Config siblings | `sibling.go`: `RegisterConfigSibling`; `sibling_install.go`: `configInstaller` | A sibling's parse runs inside the plugin's one rule set, after the runtime's own nodes, over every section the plugin receives; its refusal is the config's, as the sibling's own operator error. Its apply runs before the supervisor's (below) |
| Config reads | `register.go`: `RegisterSiblingConfigRead` | A sibling adds a root the plugin receives without owning it, through the registry's `AddConfigRead`. A read root never loads the plugin |
| Engine client | `sibling_engine.go`: `EngineClient`; `sibling.go`: `RegisterEngineClientReceiver` | The owned bridges and links, the firewall tables, the state of the keys a sibling granted, and `EmitEvent` on the engine's event bus, which carries a sibling's sysctl defaults to the sysctl plugin (the networks' forwarding defaults, [network.md](network.md)), over the plugin's one engine connection. It is handed before the start-up sweep, and refuses every request at once until the engine started the plugin |
| Sibling commands | `sibling.go`: `RegisterSiblingCommand` | A sibling's command is declared at Stage 1 with the plugin's own, the answer shape, column order and address fields its declaration names are declared in-core from that same declaration when it registers (as `register_shapes.go` declares the plugin's own), its proxy is registered on its wire method, and `handleCommand` answers it with the sibling's handler. The YANG node that binds the wire method is the sibling's to add to `yang/ze-container-cmd.yang` |
| Sibling doctor checks | `sibling.go`: `RegisterSiblingDoctorCheck` | A sibling's check is declared at Stage 1 with the runtime's, and the doctor callback answers it with the sibling's answer. The sibling registers the explanation of each of its codes itself |
| Runtime library | `supervise.go`: `runtimeLibrary`, `createdContainer` | The supervisor orders create, release, wait, kill and destroy through an interface, so the order of a start is proven with a library that creates nothing. `library_linux.go` implements it over the patched library; off Linux there is none and a start is refused |
| Filter | `seccomp/register_linux.go`: `initFilter` | The library's `InitSeccomp` calls the function the filter package registered, which builds and loads the filter of the profile ("The system-call filter", above) |

<!-- source: internal/plugins/container/storeseam.go -- Store, StoreNotices, SetStoreFactory -->
<!-- source: internal/plugins/container/storeseam_operations.go -- ImageOperations -->
A sibling's apply runs before the supervisor's, in registration order, so
what the network makes (its bridges and tables) exists before a container of
the new config starts. The supervisor's apply returns before any container of
the old config stops, so a sibling keeps what a running container uses until
that container's ended call, and removes it then. A sibling's apply is called
at every install and is idempotent. The boot configure arrives before the
engine answers the plugin's requests, so the siblings' part of the boot config
is applied when the engine reports the plugin started, before the supervisor
starts any container; a refusal then fails the plugin's startup, as a boot
config the plugin cannot install does. A refusal at a reload refuses the
commit: the siblings that applied before it get their previous config back,
the supervisor's apply is not made, and when a put-back fails too the error
carries the SDK's running-config-lost mark, so the rollback installs the
running config again.

Go runs the runtime package's `init()` before any sibling's, because a
sibling imports the runtime. The registration the plugin hands the plugin
registry is built in that `init()`, so its command list holds no sibling
command: a sibling's command reaches a running daemon through the Stage 1
declaration only, and the registry's copy (read by the command catalog)
lacks it. The same order keeps a sibling from adding a start-order edge: the
registry has a late call for a config read (`AddConfigRead`) and none for
`Dependencies`, `OptionalDependencies` or `StartAfter`.

<!-- source: internal/plugins/container/participant.go -- Participant, RegisterParticipant -->
<!-- source: internal/plugins/container/filemount.go -- checkFileMount, runtimeMountPoints -->
<!-- source: internal/plugins/container/describe_linux.go -- contributedMounts -->
<!-- source: internal/plugins/container/register.go -- RegisterSiblingConfigRead -->
<!-- source: internal/plugins/container/sibling.go -- RegisterConfigSibling, RegisterSiblingCommand, RegisterSiblingDoctorCheck, RegisterEngineClientReceiver -->
<!-- source: internal/plugins/container/sibling_engine.go -- EngineClient, startedEngine -->
<!-- source: internal/plugins/container/sibling_install.go -- configInstaller -->
<!-- test: internal/plugins/container/sibling_test.go TestSiblingParseRefusalRefusesTheConfig, TestSiblingApplyRunsBeforeTheSupervisorsApply, TestSiblingApplyFailureRefusesTheCommit, TestSiblingCommandIsDeclaredAndDispatched, TestSiblingDoctorCheckIsDeclaredAndAnswered, TestEngineClientIsHandedAndRefusesUntilStarted -->
<!-- test: internal/plugins/container/filemount_test.go TestCheckFileMountAdmitsOnlyAReadOnlyRegularFile, TestAdmittedContributionReachesTheCreate, TestInadmissibleContributionFailsTheStart -->
<!-- test: internal/plugins/container/describe_linux_test.go TestDescriptionMountsContributedFilesReadOnly, TestRuntimeMountPointsCoverTheDefaultMounts -->
<!-- source: internal/plugins/container/supervise.go -- runtimeLibrary, createdContainer -->
<!-- source: internal/plugins/container/seccomp/register_linux.go -- initFilter, installFilter -->

## Restart policy, backoff, reload diffing, and persistent state

The supervisor evaluates each container's `restart` policy when its entrypoint exits (`shouldRestartAfterExit`):

- `never`: never auto-restarts; stays `stopped` with its exit status, time, and cause recorded.
- `on-failure` (default): auto-restarts after non-zero, signal, or unreadable exits; clean exit (`0`) or a requested stop stays `stopped`.
- `always`: auto-restarts after clean (`0`) and failure exits alike; a requested stop stays `stopped`.

Automatic retries and transient start failures (attempts 1 through 4) enter `StateRestarting` with exponential backoff (`nextRestartDelay`): `1s, 2s, 4s, 8s, 16s, 30s`, capped at `30s`. Running continuously for at least `60s` resets the backoff delay back to `1s`. A 5th consecutive failed start transitions to `StateFailed` and stops retrying until `request container restart name` or a configuration change resets the counter.

On configuration reload (`supervisor.install` / `supervisor.converge`), `instanceConfigEqual` compares normalized runtime fields and grants across the old and new desired sets. An unchanged running container keeps its running process undisturbed; a changed container is stopped and restarted with the new configuration; added containers start; removed containers stop; toggling `enabled` touches only that container.

A commit that arrives while a container starts takes effect once that start ends: a changed container is restarted once on the new configuration, and a disabled or removed one is stopped (`settleStartLocked`). A start whose image is absent does not wait for an image the commit no longer asks for (`recordWaiting`).
<!-- source: internal/plugins/container/supervise.go -- supervisor.install, supervisor.converge, supervisor.run, supervisor.settleStartLocked, supervisor.recordWaiting -->
<!-- test: internal/plugins/container/supervise_test.go TestCommitDuringStartRestartsOnTheNewConfig, TestCommitDuringStartLeavesAnUnchangedContainerRunning, TestCommitDuringStartStopsADisabledOrRemovedContainer, TestCommitDuringStartWakesNoWorkerAfterClose, TestCommitDuringResolveEndsTheWaitForTheOldImage -->

Per-container runtime state (`state`, `last-exit-status`, `last-exit-time`, `restart-count`, `last-cause`) is persisted under `meta/container/state/{name}` (`zefs.KeyContainerState`) through the SDK state calls (`state.go`), granted via `statestore.RegisterPluginKeys` in `register.go`. On plugin start (`supervisor.begin`), `loadSavedStates` restores prior exit metadata (and the `stopped` latch for containers that exited under policy before a restart). Running containers are never re-adopted: they always start fresh with a new start time. `containerFacts` exposes these facts inside the plugin for the operator-surface state views.

<!-- source: internal/plugins/container/state.go -- containerStateRecord, ContainerFacts, saveStateRecord, loadStateRecord, supervisor.persistState, supervisor.loadSavedStates, supervisor.containerFacts -->
<!-- source: internal/plugins/container/supervise.go -- nextRestartDelay, shouldRestartAfterExit, supervisor.scheduleRetryLocked, supervisor.recordStartFailure, supervisor.restart -->
<!-- test: internal/plugins/container/state_test.go TestStateRecordRoundTrips -->
<!-- test: internal/plugins/container/restart_test.go TestRestartDelayDoublesAndResets, TestRestartPolicyDecidesAfterEachExitKind, TestFiveFailedStartsGiveTheFailedState, TestReloadKeepsUnchangedContainerRunning, TestRestartCommandAcrossAllStates -->
<!-- test: internal/plugins/container/output_test.go TestOutputLogModes -->
<!-- test: internal/plugins/container/config_test.go TestRestartAndLogLeavesParseWithDefaults -->

## What a module bump owes

The review stamp refuses a new `runc` version until each patched function is
read again at that version
(`docs/contributing/patching-the-standard-library.md`, "The review stamp").
Read these, then restamp or regenerate each patch:

| File of `libcontainer` | Functions |
|------------------------|-----------|
| `container_linux.go` | `newParentProcess`, `newInitProcess`, `newSetnsProcess`, `bootstrapData` |
| `process_linux.go` | `initProcess.start`, `getChildPid`, `waitForChildExit`, `setnsProcess.prepareCgroupFD` |
| `factory_linux.go` | `Create`, `Load` |
| `init_linux.go` | `Init`, `startInitialization` |
| `criu_linux.go`, `criu_disabled_linux.go` | The build constraints |
| `seccomp/seccomp_unsupported.go` | The whole file |

Also read `manager/new.go` (`NewWithPaths`) and `fs2/fs2.go` (`Manager.Apply`)
of `github.com/opencontainers/cgroups` at the version the bump brings:
`runc-04` copies the checks of the first, and `runc-01` relies on the second
creating a cgroup with no process when the pid is -1.

A bump of `golang.org/x/sys` can add or renumber a system call:
`TestSyscallTablesMatchVendoredNumbers` then fails until the two tables of the
filter are regenerated from the new `zsysnum_linux_amd64.go` and
`zsysnum_linux_arm64.go`. A refresh of the default profile from a newer Moby
commit replaces `third_party/moby-seccomp-profile/default.json` and its
README, and `TestDefaultProfileFollowsTheSourceProfile` fails until
`profile.go` follows it.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Container workloads ship in the first release ("container go in first release"). | Listing containers as a post-release or future-scope feature on the first-release roadmap or feature catalog | plan/records/ruling-2026-12-29-handover-decisions.md | 2026-12-29 |
