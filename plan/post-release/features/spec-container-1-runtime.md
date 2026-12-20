# Spec: container-1-runtime

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | containers |
| Release reason | A post-release feature by owner ruling (O-3 of `spec-container-0-umbrella.md`): Ze runs OCI container images itself. No shipped behavior is wrong without it. |
| RFC gaps | - |
| Depends | - |
| Phase | 9/9 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | strongest tier |
| Updated | 2026-12-20 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is the Runtime child of `plan/post-release/features/spec-container-0-umbrella.md`. The umbrella holds the owner's rulings and the approved design: the upstream runtime library used whole, behind a diff, with cgo off. This child makes one container start, stay confined, be supervised and be removed without a trace. It takes its root filesystem and its volumes from the image-store child, and it leaves the network, the image store and the words an operator types to the other children.

Symptom today: Ze has no code that creates a cgroup, enters a namespace for a child, drops capabilities for a child or installs a system-call filter, and no plugin owns a container.

Goal: a container that an operator configured runs its entrypoint inside its own namespaces and a limited cgroup, with reduced capabilities and a system-call filter. Ze restarts it under its policy, stops it with a signal then a kill, and removes every process, cgroup and mount of it.

### Rules this child takes from the owner (2026-11-16)

| Rule | What it fixes here |
|------|--------------------|
| Words | The operator-surface child (`spec-container-4-operator-surface`) holds the one table of config words and command words. Its design is settled before this child's wiring phase starts. Depends stays `-`: this child lands first, with that table's words, and designs no grammar |
| Where containers run | On the appliance and under a daemon that runs as root. A daemon that runs as an unprivileged account refuses a container config and says why. No systemd unit work is in scope |
| Capabilities | The default set is the fourteen that published images expect |
| Limits | Mandatory, with defaults: memory 512 MiB, processes 256. A hard CPU limit is offered and adds one kernel option. No I/O throttle |
| Daemon restart | When Ze restarts, including for its own update, containers are stopped and started again. A crashed daemon's leftovers are swept at the next start. Running containers are never re-adopted |
| Volumes | Stored by Ze, with no host path. They are the image-store child's |

### What this child builds

| # | Piece | Where it lands |
|---|-------|----------------|
| 1 | The upstream runtime as a module dependency, in a commit of its own | `go.mod`, `go.sum`, `vendor/` |
| 2 | The diff against the upstream release, with its review stamp and guard tests | `internal/le/vendorpatch/patches/`, the patched files under `vendor/` |
| 3 | The container init role, selected by the library's environment key before command dispatch | A new always-on leaf under `internal/core`, filled by the gated plugin |
| 4 | A pure-Go system-call filter, its per-architecture tables and the default profile | A `seccomp` package inside the plugin |
| 5 | The container description, the root overlay, the cgroup limits, the volume and memory-backed mounts | The plugin, under `internal/plugins` |
| 6 | Supervision: start, the created call, release, wait, restart, stop, cleanup, leftover sweep | The plugin |
| 7 | The plugin registration with its config root and verifier entry point, the gate, the build-tag tests, kernel enrolment, its doctor checks and codes, state keys, output capture | `feature-gates.txt`, `cmd/ze/hub`, the plugin, `pkg/zefs/keys.go` |
| 8 | The `container` functional suite, since this child lands first | A new suite directory under `test`, and its registration in `le` |

### The diff against the upstream release (runc v1.5.3)

One patch series, one module, stamped `Ze-Reviewed-Against: github.com/opencontainers/runc v1.5.3`. Each hunk is a patch file of its own: six files from this child. The shell child rewrites the file of H-3 and adds a seventh file, over the same five upstream files.

| Hunk | Upstream function or file | Change | Why |
|------|---------------------------|--------|-----|
| H-1 | `libcontainer/container_linux.go` `newInitProcess` | Sets the clone flags from the configured namespaces and a new session on the init command. Creates the container cgroup without attaching a process, opens its directory, and asks the standard library to clone init into it. Builds no bootstrap data. Refuses a namespace with a path, time offsets, identity mappings and a non-zero parent death signal | The C stage did the namespace entry. The standard library does it at clone |
| H-2 | `libcontainer/process_linux.go` `initProcess.start` | Removes the write of the bootstrap data, the read of the child pid and the wait for the first child. Uses the started process as init. Writes the out-of-memory score of init | Those three steps are the C stage's protocol |
| H-3 | `libcontainer/container_linux.go` `newSetnsProcess` | Refuses, with an error naming the missing join | Entering a running container needs the C join. The shell child owns it |
| H-4 | `libcontainer/factory_linux.go` `Create`, `Load` | Builds the cgroup v2 manager directly and refuses a host that is not in unified mode | It is the only importer of the manager constructor that links the systemd driver and the cgroup v1 manager |
| H-5 | `libcontainer/criu_linux.go`, `criu_disabled_linux.go` | Inverts the build constraint, so the checkpoint client compiles only under a tag no Ze build sets | Ze derives build tags from `feature-gates.txt` and only for the `ze_` prefix, so no Ze build can carry the upstream opt-out tag |
| H-6 | `libcontainer/seccomp/seccomp_unsupported.go` | `InitSeccomp` calls a function a Go package registers, and refuses a profile when none registered | The filter itself is Ze code, linted and tested in Ze's tree, never a file inside the patch |

### Seams with the other children

Every sibling is a package of the one `container` plugin and runs in its process, so each seam is a Go boundary inside the plugin tree.

Image store (its section "The seam to the runtime child"). The seam has one record, and both specs state it field for field.

The request, "resolve this container":

| Field | Type | Description |
|-------|------|-------------|
| instance name | text | The container's name |
| reference | text | The image reference the config names, as written |
| storage size | number | The `storage` value: the cap of the writable layer |
| volumes | list of name, destination and size | One entry for each `volume` the config holds |

The answer "ready":

| Field | Type | Description |
|-------|------|-------------|
| digest | text | The image digest the container runs |
| image folder | absolute path | The unpacked image, the read-only lower layer of the root |
| writable layer folder | absolute path | One directory for this container and this digest, holding the upper and work directories of the overlay |
| volume folders | list of name, destination and absolute path | One folder for each volume of the request, created and capped |
| entrypoint | list of text | The image's entrypoint, as fetched |
| command | list of text | The image's default command, as fetched. A list of its own, never joined to the entrypoint |
| environment | list of text | The variables the image declares |
| working directory | text | The directory the entrypoint starts in |
| user | text | The image's user as written: a name, a number, either with a group, or empty. The store resolves nothing |
| stop signal | text | The signal the image declares for a stop, empty when none |
| exposed ports | list of text | The ports the image declares, for display only |
| declared volumes | list of text | The paths the image declares as volumes. No folder is made for them |

The answer "absent" carries the completed reference and the reason: never fetched, fetch running, or the last fetch failed and why. It is never an empty value. Absent is the `waiting-image` state.

| Direction | Question or notice | Answer, and what this child does |
|-----------|--------------------|----------------------------------|
| Runtime to store | Resolve this container | Ready or absent, as above |
| Runtime to store | Hold this resolution; later, release it | Held from the start of a container to the end of its cleanup, then released. The store refuses to remove what is held |
| Store to runtime | The image for this reference is now present | Starts each container that waited for it and answers their names |
| Store to runtime | Restart this container on its new generation | Stops it, resolves again, starts it, and answers when it runs or why it does not |
| Store to runtime | Stop this container, then start it again | The same, for the clear command |

What this child does with the image's configuration, which the store hands as fetched:

| Image field | Rule |
|-------------|------|
| Entrypoint and command | The config's `entrypoint` replaces the image's entrypoint, and `argument` replaces the image's command. Each stands when the config is silent |
| Environment | The image's variables, then the config's `environment` entries, which win on the same name |
| Working directory | The image's. It is created in the root when absent |
| User | The config's `user` and `group` when set. Otherwise the image's, as written: a number is used as it is, and a name is resolved in the image's own account files, opened under a descriptor for the root. A name those files do not hold fails the start |
| Stop signal | The config's `stop-signal` when set. Otherwise the image's, or the termination signal when the image names none |
| Declared volumes | A path the image declares and the config's `volume` list does not is not mounted: it stays a directory of the writable layer, which persists until the image is updated. The image-store child states the same rule, and the owner's closing test relies on it |
| Exposed ports | Carried in the record for display. This child does not use them |
| Labels | Not in the record |

Network (its section "The seam with the runtime child", and its assumption A-3):

| # | The network child needs | This child provides |
|---|-------------------------|---------------------|
| 1 | A call after the container is created and before its entrypoint runs, with the container name and the init process id. The start continues only on success; a failure destroys the container and records the reason | The created call: each registered participant is called once, under a deadline, with the name, the init process id and the network namespace path. An error destroys the container and puts the participant's name and reason in the container's state |
| 2 | The network mode as an input when the container is built | `host-namespace` holding `network` builds no network namespace. The created call is not made for that container, because it has no network namespace of its own to attach. Its description contribution and its ended call are made as for any container |
| 3 | A call when a container has exited or is destroyed | The ended call: made once for every container this child created, after its processes are gone, and for each leftover the sweep removes |
| 4 | A place in the root for a resolver file, written before the entrypoint runs | The description contribution: before create, each participant may contribute read-only file mounts, and nothing else. The resolver file is one. The network child keeps it in a directory of its own and hands this child the host path and the path inside the container. This child mounts it read-only and removes nothing it did not create: the file and its directory are the network child's to remove |
| - | The loopback device up before call 1 | The description names the loopback device, and the library's init brings it up at the start of its sequence, before it blocks |
| 5 | Its own config nodes judged, and its config applied, in the plugin's transaction | `RegisterConfigSibling`: the sibling's parse runs inside the one rule set, after the runtime's nodes, over every section the plugin receives, and its refusal is the config's, as the sibling's own operator error. Its apply runs before the supervisor's, for a reload inside the transaction and for the boot config when the engine reports the plugin started, before any container starts. A refusal refuses the commit and puts back the siblings that applied before it; at the start it fails the plugin's startup |
| 6 | The interface and firewall roots | `RegisterSiblingConfigRead`, over the registry's `AddConfigRead`: the plugin receives the root and is never loaded by it |
| 7 | The owned bridges and links, its firewall tables, and its state keys | `RegisterEngineClientReceiver` hands the `EngineClient`, over the plugin's one engine connection, before the start-up sweep. It refuses every request until the engine started the plugin, so an ended call of the sweep gets a refusal at once |
| 8 | Its commands | `RegisterSiblingCommand`: declared at Stage 1 with the plugin's own, its proxy registered on its wire method, answered by the sibling's handler through `handleCommand`. Its YANG node is the sibling's to add to the plugin's command module |
| 9 | Its doctor checks | `RegisterSiblingDoctorCheck`: declared at Stage 1 with the runtime's checks, answered by the sibling through the plugin's doctor callback |

Shell (its assumption A-12): the supervisor keeps the library's container object for every container that is not ended, and gives it to a caller inside the plugin by container name. The drain handler ends the shell child's sessions first, then stops the containers, inside the one drain budget whose arithmetic is in Key Design Decisions. When the shell child lands, it rewrites the patch file of H-3, adds a seventh file to the series, extends the named guard test, replaces `TestPatchedLibraryRefusesToEnterAContainer`, and removes this spec's limitation about entering a container.

Operator surface: the words below, and one read function that answers this child's facts for the state view (state, reason, digest, process id, restart count, last exit status, since, the limits in force, resource use), plus the output rows.

### The words this child uses, from the operator-surface child's tables

Config nodes this child realizes, under `container instance NAME` (its table S-1, rows marked "runtime"):

| Node | What this child does with it |
|------|------------------------------|
| `enabled` | False keeps the container stopped, in the `disabled` state |
| `entrypoint`, `argument` | Merge with the image's, by the rule above |
| `environment` | The workload's variables. The owner fixed this word; a value never reaches a listing, a log line or a finding |
| `hostname` | The host name in the container's own UTS namespace. The instance name when absent |
| `restart` | `never`, `on-failure`, `always`. Default `on-failure` |
| `stop-timeout` | Seconds between the stop signal and the kill, 1 to 30 |
| `memory` | The memory limit in mebibytes. Default 512. Floor 64 |
| `shared-memory` | The size of the shared-memory mount, counted in `memory` |
| `cpu` | The hard CPU limit in percent of one core. Default 100 |
| `process-limit` | The most processes and threads at once. Default 256 |
| `capability` | Capabilities added to the default fourteen |
| `capability-drop` | Capabilities removed from the default fourteen. `all` removes the whole set, and `capability` then adds back what is named |
| `stop-signal` | The signal a stop sends, in place of the image's |
| `host-namespace` | `network`, `pid`, `cgroup`: the container shares that namespace of the host and gets none of its own |
| `user`, `group` | Numeric identity of the entrypoint, in place of the image's |
| `log` | `buffer`: the bounded output buffer. `system`: the buffer and Ze's log. `none`: the output is read and dropped |
| `sysctl` | A kernel setting written inside the container's own namespaces |
| `device` | A host device node made in the container's device directory and allowed in its device filter |
| `tmpfs` | A memory-backed mount of a mandatory size, counted in `memory` |
| `volume` (the mount only) | The folder the store answers for the volume is mounted at `destination`, read-only when `read-only` is true |

Verify rules of its table V-1 that land here: V-2 (a `sysctl` outside the per-namespace settings), V-3 (memory-backed sizes above `memory`), V-7 (one path named twice), V-8 (`cpu` above 100 times the host's processors), V-10 (one capability both added and dropped) and V-11 (a container config under a daemon that does not run as root). The message of each rule is that child's table E-1. Its code and its tests are this child's, in the plugin's package. V-11 is judged the way a kernel requirement is: at `ze config validate`, at start and at reload, on the host where the command runs, and by doctor (AC-15, and the Key Design Decisions row on host privilege). The message of a validate run names the user it judged.

Commands: this child lands `request container restart name`. It stops and starts a running container, starts one in `stopped` or `failed`, and is refused for `disabled` and `waiting-image` with the fix that table names. There is no start command and no stop command: `enabled` states whether a container runs. The listing, the detail, the log and its stream are the operator-surface child's; they read this child's facts.

### Container state

The states an operator sees are the six of the operator-surface child's table T-1. This child produces them:

| State | When this child sets it | Leaves to |
|-------|-------------------------|-----------|
| `waiting-image` | The store answered absent | `running` or `failed`, when the store says the reference is present |
| `running` | The entrypoint was released. Covers a container that received its stop signal and has not ended yet | `restarting`, `stopped`, `failed` |
| `restarting` | The entrypoint ended, the policy restarts it, and the delay is running. `reason` gives the time of the next start | `running`, `failed`, `stopped` |
| `stopped` | The entrypoint ended and the policy keeps it stopped | `running`, by the restart command or a config change |
| `disabled` | `enabled` is false | `running`, by config |
| `failed` | A start step failed five times in a row, and Ze stopped trying. `reason` names the step in plain words | `running`, by the restart command or a config change |

A start in progress shows the state it left, and a failed start that will be tried again shows `restarting`. Only five failed starts in a row give `failed`. An entrypoint that keeps exiting is restarted under its policy with a growing delay and no bound, and the delay returns to one second after a run of one minute. These internal steps map onto the six states and add none: the operator-surface child's table T-1 states the six in the same words.

The boot configure arrives before the startup handshake ends, when the engine refuses a worker's calls (the kernel tunable claim among them), so it only records the desired set: the containers of a boot start when the plugin's `OnStarted` callback runs (`supervisor.begin`). A reload's apply wakes the workers at once.

### Problem classes and their doctor codes

The operator-surface child owns three of the codes that follow the state (`doctor-container-image-absent`, `doctor-container-restarting`, `doctor-container-stopped`); this child supplies the state and the reason they read. The fourth, `doctor-container-failed`, is declared by this child: the supervisor sets the `failed` state where a start fails, so the `Warn` line of that site carries the code and the runtime check `container-failed` (an error) reports the record, with the failed step's cause and fix. The operator-surface child's state view reads the same record. This child owns these:

| Problem class | Code | Phase | Fix the finding names |
|---------------|------|-------|-----------------------|
| The daemon cannot create namespaces or cgroups | `doctor-container-not-privileged` | config | Run the daemon as root |
| The cgroup v2 hierarchy is not at `/sys/fs/cgroup`, or a controller cannot be enabled | `doctor-container-cgroup-unavailable` | config | The host setting that mounts or delegates it |
| A kernel option is absent or cannot be probed | One pair of codes for each enrolled capability, as every existing enrolment has: `doctor-container-kernel-NAME-unavailable` and `doctor-container-kernel-NAME-unknown`, A capability is named `container-NAME`, and NAME in the two codes is the capability's name without its `container-` prefix: the image store's capability `container-quota` gives `quota`. Every capability this child enrols takes a name of that form, and every child uses the same rule | config, through the kernel enrolment | Rebuild the kernel with the named option |
| The init binary can only be sealed by copying it into memory | `doctor-container-seal-copies-binary` | config | The host setting that allows the overlay mount |
| A container was killed for memory | `doctor-container-out-of-memory` | runtime | `set container instance NAME memory` with a larger value |
| A container hit its process limit | `doctor-container-process-limit` | runtime | `set container instance NAME process-limit` with a larger value |
| A container ignored its stop signal and was killed | `doctor-container-stop-killed` | runtime | `set container instance NAME stop-timeout` with a larger value |
| A previous run left processes, cgroups or mounts, or a cleanup could not finish | `doctor-container-cleanup-incomplete` | runtime | `ze request container restart name NAME`, or a reboot when the kernel refuses the removal |

Where the codes live: the plugin registers every code of this table from its own package, the two kernel codes of each enrolment included, as the gated VRRP plugin does (`internal/plugins/vrrp/register.go` `registerVRRPDiagnosticCodes`, which calls `diagnostic.Register` for each code the plugin owns). No container code is added to `internal/core/diagnostic/codes.go`: that file is always-on, and a code there would put a gated feature's name in a build without it. No two enrolments share a code.

### The owner's closing test (umbrella AC-14)

The operator-surface child owns that test: the published Redis image runs as a container and is reached from outside. Nothing here prevents it, and it rests on these rows:

| What that image does | Rests on |
|----------------------|----------|
| Starts as root and switches user in its entrypoint, after changing the owner of its data directory | AC-7: the default fourteen capabilities hold the three it needs (set user, set group, change owner), and the default filter profile allows those calls. No-new-privileges does not stop it: the switch is a system call by root, not a set-user program |
| Declares a volume for its data directory, which the config may leave undeclared | The declared-volume rule above: the directory stays in the writable layer |
| Writes to its data directory and finds the data after a restart | AC-9 |
| Listens on a TCP port | AC-2: the created call gives the network child its namespace. Publishing the port is that child's |
| Runs inside the default limits | AC-3, AC-4: 512 MiB and 256 processes |

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-container-0-umbrella.md` - the approved design, the owner's rulings, and the corrections table
  → Decision: the library is used whole behind a diff, with cgo off; images are folders; the writable layer is on disk; the gate is on by default
  → Constraint: the container's link is made by Ze's interface backend at the created call, so this child never fills the library's network-device list
  → Constraint: the operator-surface child's tables hold every word, and the image-store child holds volumes, the size caps and the data directory
- [ ] `ai/doors/system.md`, `ai/doors/system-plugins.md`, `ai/doors/plugin-infra.md` - the plugin contract
  → Constraint: the plugin runs internal or forked with the same code, so state goes through the SDK state calls, the stop through the drain call, live doctor state through the doctor callback
  → Constraint: always-on code never imports the gated package, so the init role reaches the library through a registration in an always-on leaf
- [ ] `ai/doors/forwarding.md` - shared kernel state and the report bus
  → Constraint: the report bus is process-local, so the plugin raises and clears its warnings through the SDK issue calls, never through the core report package
- [ ] `ai/doors/hub-engine.md`, `docs/architecture/api/process-protocol.md` "The stop drain", "Shutdown" - how a daemon stop reaches a plugin
  → Decision: a whole-daemon stop closes connections with no `bye`, and a forked plugin is killed one second later. The only call that waits for a plugin before the stop is the drain, so containers are stopped in the drain handler
  → Constraint: Stage 1 refuses a drain budget above 60 seconds, and the budget is declared before config arrives. The stop timeout is therefore at most 30 seconds
- [ ] `ai/doors/config-yang.md` - config delivery and offline validation
  → Constraint: `ze config validate` never calls a live verify callback, so every config rule lives in one function that the in-process verifier, the live verify and the boot configure all call
  → Constraint: a removed root arrives as an empty body, which the parser reads as "stop every container", never as "no change"
- [ ] `ai/doors/core.md`, `ai/doors/appliance.md` - state and the device contract
  → Constraint: a state key and a path under the persistent partition are permanent once an image ships, so this child adds one key template and no path of its own
- [ ] `docs/contributing/patching-the-standard-library.md` "Patching a vendored module", "The review stamp" - how Ze changes a third-party module
  → Decision: the diff is a file under `internal/le/vendorpatch/patches/`, applied by `./le setup install` when it re-vendors, and the patched vendor files are committed. A vendored module is not patched at each build
  → Constraint: one patch changes one module and carries a review stamp. A module bump refuses until the upstream functions are read again and the stamp is changed
- [ ] `docs/contributing/dependency-approval.md` - the dependency commit
  → Constraint: the commit gate reads `go.mod` from HEAD, so the module lands before any commit that imports it
- [ ] `docs/architecture/plugin/feature-gates.md` - the gate
  → Decision: plugin compile-out. Manifest lines under `ze_container`, no source tag on the plugin's files, a present and an absent build-tag test
- [ ] `docs/features/ai-first.md` "Structured Diagnostics" - the design page of `internal/core/diagnostic/codes.go`, which phase 1 changed
  → Constraint: a doctor code is registered by the package that owns the dependency it judges, and `ze show diagnostic <code>` explains it, so the container codes register from the plugin and the always-on table only gains the shared example command
- [ ] `docs/architecture/doctor-and-health-checks.md` - doctor and kernel enrolment
  → Constraint: a check over the plugin's live state is declared at Stage 1 and answered by the doctor callback. A registry check function carries a config phase only
  → Constraint: a kernel enrolment that cannot be determined never refuses a start
- [ ] `ai/rules/platform-linux.md`, `docs/architecture/testing/qemu-integration.md` - the proof route
  → Decision: a `.ci` marked `option=needs-linux` runs in Ze's own-system guest through `./le test qemu ci test <path>`. The daemon binary there sits on a memory filesystem, so a claim about the squashfs root needs a booted appliance image
- [ ] `docs/architecture/testing/ci-format.md` "Options", "Choosing between `needs-linux`, `caps=`, and `skip-os`" - the marks a functional test of the `container` suite carries
  → Constraint: `option=needs-linux` sends a test to the guest, and `caps=` gates it on named capabilities. An unknown `caps=` token is refused on every host, so a test declares only tokens the page's table holds
- [ ] `ai/rules/go-standards.md`, `ai/allowed-system-commands.md` - external programs
  → Constraint: the entrypoint is a program Ze does not carry. Its register row lands in the commit that adds the init role (O-4, authorised 2026-11-16)

### Upstream source (read at the tag, outside this repository)
- [ ] `runc` v1.5.3, the files `container_linux.go` (`newParentProcess`, `newInitProcess`) and `process_linux.go` (`initProcess.start`) of its `libcontainer` package
  → Constraint: the init command is fixed to the sealed binary with the argument `init`, and the caller cannot set process attributes. Clone flags can only come from a diff
  → Constraint: the parent attaches init to its cgroup after the start, and the C stage creates the namespaces after that attach. A clone that carries the cgroup namespace flag must therefore put init in its cgroup at the clone, or the container's cgroup namespace is rooted at the daemon's cgroup
- [ ] `runc` v1.5.3, `standard_init_linux.go` (`linuxStandardInit.Init`) and the stub file of its `seccomp` package
  → Constraint: the filter is loaded by init at the library's own point, immediately before the exec when no-new-privileges is on. The stub refuses any profile
- [ ] `runc` v1.5.3 `factory_linux.go` (`Create`); the cgroups module v0.1.0, its manager constructor, its v2 default path file and its root config file
  → Decision: one hunk removes the systemd driver and the cgroup v1 manager from the link. The cgroups root package still names a systemd property type, so two modules arrive as types
  → Constraint: the library fixes the cgroup v2 mount point at `/sys/fs/cgroup`
- [ ] Go 1.27.4, the standard library's Linux process-start file, `SysProcAttr`
  → Decision: clone flags and a cgroup descriptor combine in one clone call
  → Constraint: a parent death signal makes the child compare its parent pid, which reads zero inside a new process namespace, and kill itself

**Key insights:** (minimal context to resume after compaction)
- The diff has six hunks in five upstream files, one patch file per hunk.
- The filter is Ze code behind a registration seam in the library's stub file.
- A container is killed through its cgroup, forked by the library with no death signal, and its output ends at end of file once its cgroup is empty. No file of the plugin supervisor is edited.
- The daemon stop reaches containers through the stop drain call, on both transports.
- A daemon that died leaves containers running. The next start removes them before it starts anything. Nothing is re-adopted.
- The init role runs the whole `ze` binary's start-up inside the container's cgroup, so the memory limit has a floor.
- The store's answer carries the image's configuration as fetched. This child merges it with the config and resolves a user name.
- Every word an operator types is the operator-surface child's. Tests live in the `container` suite, which this child registers.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `cmd/ze/dispatch.go` - `dispatchMain` calls `seedinit.Dispatch` first, then starts crash logging, then dispatches the command
- [ ] `internal/core/seedinit/register.go` - an always-on leaf that selects a role from an environment key and runs a handler another package registered
- [ ] `internal/core/crashlog/exec_unix.go` - the one execve wrapper, needed only where crash logging redirected standard error
- [ ] `internal/component/plugin/sysproc_linux.go` - `NewSysProcAttr` sets a process group and a death signal; `StartChild` forks from one thread that lives as long as the daemon
- [ ] `internal/component/plugin/process/exitwait_linux.go` - `waitExitedUnreaped` holds an exited pid so a group kill cannot reach a recycled pid; `newPluginShell` starts the plugin with no context so only the group kill signals it
- [ ] `internal/component/plugin/server/drain.go` - `BeginDrain` and `DrainRound.Run` ask every plugin that declared a drain budget to finish before connections close
- [ ] `internal/core/statestore/permissions.go` - `RegisterPluginKeys` grants a plugin its state keys from compiled registration
- [ ] `pkg/zefs/keys.go` - the registered key templates; a per-plugin record is a `meta/` key with one template parameter
- [ ] `internal/le/repo/featuretags/daemontags.go` - `DaemonTags` returns only the `ze_` tags of the manifest
- [ ] `cmd/ze/hub/build_tag_vpp_absent_test.go` - the shape of an absent build-tag test
- [ ] `internal/le/test/qemu/mplsboot.go`, `test/appliance/appliance-mpls-qemu.ci` - a proof that boots an appliance image with a seed config and asks the Ze CLI
- [ ] `ai/allowed-system-commands.md` - the register, with one row of the same kind today: the operator's plugin program
- [ ] `docs/contributing/patching-the-standard-library.md` - the vendor patch mechanism, its stamp and its guard tests
- [ ] `internal/plugins/vrrp/register.go` - `registerVRRP`, called from `init()`, calls `registerVRRPDiagnosticCodes`, which hands each code the gated plugin owns to `diagnostic.Register`
- [ ] `internal/core/diagnostic/registry.go` - `Register` adds one code with its explanation to a process-wide table and refuses a duplicate; any package may call it
- [ ] `internal/core/diagnostic/codes.go` - the always-on code table; the existing enrolments' pairs end `-unavailable` and `-unknown` (`CodeDoctorWireGuardUnavailable` is `doctor-wireguard-unavailable`)
- [ ] `internal/component/kernelcap/kernelcap.go` - `Capability` carries `CodeAbsent` and `CodeUnknown`, and `MustRegister` puts both on one doctor check for each capability. `validate` refuses an empty code and reads no table. The comment on `CodeAbsent` says both codes must be registered in `internal/core/diagnostic/codes.go`, which is stale for a gated plugin

**Behavior to preserve:**
- `ze init` and the session seed role keep their behavior: the container role is selected by an environment key no other caller sets, before either.
- The plugin supervisor, its respawn bounds and its stop are unchanged. No file of the plugin process package is edited.
- Every existing vendor patch still applies, and `TestEveryVendorPatchIsApplied` stays green.
- A build without `ze_container` behaves as today.

**Behavior to change:**
- None. This is a new feature behind a compile-time gate. The one always-on edit that runs is a second early dispatch call in `dispatchMain`, which answers "not handled" when the key is absent. The other always-on edit is a comment: the one on `Capability.CodeAbsent` in the kernel capability package.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Diff against a third-party module | `docs/contributing/patching-the-standard-library.md` "Patching a vendored module"; `./le setup install` | Holds one diff per change with a review stamp, applies it when the vendor tree is rebuilt, and proves with guard tests that it is applied and that the vendor tree equals upstream plus the patches | Extends: one new patch series for the runtime module and one named guard test. No new tooling |
| Appliance build bound to vendored sources | `docs/contributing/patching-the-standard-library.md` and the gokrazy build pins page, "Binding the appliance to vendored product sources" | Makes the appliance build compile the root `vendor/` tree, patches included | Extends by use: the patched runtime reaches the appliance binary with no change |
| Role selected by an environment key before startup | `cmd/ze/dispatch.go` `dispatchMain`; `internal/core/seedinit/register.go` `Dispatch`, `Register` | Runs one registered handler when its key is set, before crash logging starts | Extends: a second early dispatch through a new always-on leaf that holds roles by key, so always-on code names no feature. The seed role stays where it is: its contract checks arguments and descriptors the container role has none of |
| One execve wrapper | `internal/core/crashlog/exec_unix.go` `Exec` | Drains the crash-log pipe before any execve | Does not apply: the library performs the final exec inside the init role, which runs before crash logging starts, so no pipe exists to drain |
| Plugin process attributes and forking thread | `internal/component/plugin/sysproc_linux.go` `NewSysProcAttr`, `StartChild` | Forks a plugin in a process group with a death signal, from a thread that never exits | Does not apply: the library forks init itself and the diff refuses a death signal, so no thread binding exists. A container leaves the daemon's process group by taking a new session |
| Pid-safe group kill | `internal/component/plugin/process/exitwait_linux.go` `waitExitedUnreaped`, and the group kill its comments name | Kills a plugin's process group without reaching a recycled pid | Replaced for containers by the cgroup: every process of a container is in its cgroup whatever group it joined, and the kernel's cgroup kill reaches them all with no pid to recycle |
| Stderr relay of a forked plugin | `docs/architecture/api/process-protocol.md`, the external plugin start; the relay reader of the plugin process package | Hands the child a pipe as a file and reads it into the engine log, with an idle bound for a descendant that outlives the plugin | Model only: the same pipe-as-file shape captures a container's two streams. The idle bound does not apply, because every writer dies with the cgroup |
| Stop drain | `internal/component/plugin/server/drain.go` `BeginDrain`, `DrainRound.Run`; the SDK's `OnDrain` | Gives a plugin up to its declared budget, at most 60 seconds, before a daemon stop closes its connection, on both transports | Extends by use: the plugin declares a budget and stops every container in its drain handler |
| Failure policy and respawn bounds | `docs/architecture/api/process-protocol.md` "Failure-Policy Declaration", "A restart is bounded" | Restarts a plugin that declared `restart`, up to 5 times in 60 seconds and 20 in total | Extends by use: the plugin declares `restart`. Each new generation sweeps what the last one left |
| Restart delay loop of the VPP manager | The umbrella's row "VPP process supervisor" | Restarts VPP with a delay that doubles from 1 to 30 seconds | Model: the same numbers for a container's restart delay. Not extended as code: it belongs to another component and has no stop signal |
| Plugin state calls | The SDK's `StatePut`, `StateGet`; `internal/core/statestore/permissions.go` `RegisterPluginKeys`; `pkg/zefs/keys.go` | Persist small values under registered keys, for an internal or a forked plugin | Extends: one key template, `meta/container/{name}`, for a container's record |
| Doctor checks and codes | `docs/architecture/doctor-and-health-checks.md` "The runtime phase", "The phase decides what a check may read" | A config-phase check registers from its owner; a live-state check is answered by the plugin | Extends: the checks of the problem-class table |
| Diagnostic codes registered by a gated plugin | `internal/plugins/vrrp/register.go` `registerVRRPDiagnosticCodes`; `internal/core/diagnostic/registry.go` `Register` | A gated plugin hands the codes it owns to the code registry from its own registration, so a build without the plugin holds none of them | Extends by use: the plugin registers every code of the problem-class table the same way, from its own package |
| Kernel requirement enrolment | `docs/architecture/doctor-and-health-checks.md` "Kernel capabilities: one enrolment, three callers"; `gokrazy/kernel/runtime.config`, `gokrazy/kernel/runtime.require` | Refuses a build without a required option, and refuses validate, start and reload on a kernel that lacks one | Extends: one enrolment per option, each with its own pair of codes registered from the plugin's package, and one option added to the kernel files. The comment on `Capability.CodeAbsent` that sends both codes to the always-on code table is corrected |
| cgroup v2 mount locator | The umbrella's row "cgroup v2 mount and its locator" (`cgroup2Root` in the IKE dataplane package) | Finds the mount point from the mount table | Does not apply: the library fixes the mount point at `/sys/fs/cgroup`, so a host that mounts it elsewhere is refused with a doctor code. Nothing is moved to a core leaf |
| Feature-gate manifest and build-tag tests | `feature-gates.txt`; `cmd/ze/hub/build_tag_vpp_absent_test.go` and its siblings | Declares a gate and proves it present and absent | Extends: the plugin's lines and one test pair |
| Functional suites | `ai/doors/le-tooling.md` "Tests"; `docs/architecture/testing/qemu-integration.md` "The two entry points" | A suite is a directory under `test` that `./le test <suite>` runs, and the guest runs each suite's `needs-linux` tests | Extends: one new suite, `container`, registered in `le` and in the guest's suite list. The sibling children put their tests in it |
| Appliance boot proof | `internal/le/test/qemu/mplsboot.go` `MPLSBoot`, `buildSeededImage` | Builds an appliance image with a seed config, boots it and asks the Ze CLI | Extends: one new proof that reuses `buildSeededImage` |
| Register of external programs | `ai/allowed-system-commands.md` | Lists every program outside Ze that shipped code may run | Extends: one row for the container entrypoint, citing the owner's ruling |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config: the `container` root, delivered to the plugin as its declared root, at boot (configure), on reload (verify, apply, rollback) and offline (the in-process verifier).
- Commands: `request container restart name`, and the read function the operator-surface child's listings call.
- The store's notices: a reference is present, restart on a new generation, stop then start.
- The daemon stop: the stop drain call.
- The kernel: a container's exit, its cgroup events.

### Transformation Path
1. The config callbacks parse the root into one validated description per container. One function holds every config rule and three callers use it.
2. Apply compares the descriptions with the running set and records what must start, stop or restart. It returns before any container starts.
3. One supervisor worker per container owns its lifecycle. To start, it asks the store to resolve the container. "Absent" is the `waiting-image` state.
4. The worker merges the image's configuration with the config, and mounts the root: an overlay of the image folder below the writable layer, at a mount point under the plugin's state directory in the run-time tree.
5. The worker fills the library's container description: namespaces, default mounts, masked and read-only paths, devices, capabilities, no-new-privileges, hostname, limits, the volume folders, the memory-backed mounts, the loopback device, the filter profile, and what the participants contributed.
6. The library creates the container. The patched parent clones `ze` into the namespaces and the cgroup. The early role dispatch sees the library's key and runs the library's init, which brings the loopback device up, prepares the root and blocks before the entrypoint.
7. The worker makes the created call to each participant, with the init process id and the network namespace path.
8. The worker releases the container. Init loads the filter through the registered function and executes the entrypoint.
9. Two readers copy the container's standard output and standard error into its bounded output buffer, each line with a sequence number, a time and its stream.
10. The worker waits. On exit it records the status, reads the cgroup's events to name an out-of-memory kill, removes the cgroup and the mount, makes the ended call, releases the store's resolution, stores the record, and applies the restart policy with its delay.
11. On a stop it sends the stop signal, waits the stop timeout, kills the cgroup, and cleans up the same way.
12. At plugin start, before step 3, the plugin removes every container the previous generation left: it kills and removes each cgroup under its parent group, unmounts each root under its state directory, and makes the ended call for each.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine to plugin | Config delivery, registered commands, the drain call, the doctor callback, the state calls, the issue calls. The same on both transports | No |
| Always-on code to the gated plugin | A registration in the early-role leaf, filled from the plugin's `init()` | No |
| Library to Ze's filter | A registration in the library's patched stub file | No |
| Daemon to container init | The library's startup protocol over inherited descriptors, as changed by the diff | No |
| This child to its siblings | The seams of the Task section, inside the plugin tree | No |
| Ze to kernel | Clone, cgroup files, mounts, the filter, signals | No |

### Changed-Wire Census

**Search evidence:** searched `pkg/zefs/keys.go` and `feature-gates.txt` for `meta/container` and `ze_container`: no hit. Searched every non-vendor Go file under `internal`, `cmd` and `pkg` for `_LIBCONTAINER` and `opencontainers`: no hit, so no reader or writer of the library's protocol exists in the tree. Searched the same files for a configuration of the global `logrus` logger (`SetOutput`, `AddHook`, `StandardLogger`): no hit; the one `logrus` user found, in the VPP component, builds a private logger. The positive control is `Ze-Reviewed-Against`, which the same kind of search finds as the first line of the `vishvananda/netlink` route-probe patch in the vendor patch directory. The upstream functions were read at tag v1.5.3 in a clone of the upstream repository. The census of the config root, the command paths, the answer payloads and the state-following doctor codes is the operator-surface child's.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Library startup protocol | writer | The vendored library's `initProcess.start`, as patched | Read at v1.5.3: it writes a netlink message blob, then the init config as JSON, on one socket | Changed by H-2: the blob is no longer written. Both ends are one binary, so no version skew exists |
| Library startup protocol | reader | The vendored library's `startInitialization`, unchanged | Read at v1.5.3: it decodes JSON from the socket and never the blob, which the C stage consumed | Preserved: with the blob gone the JSON is the first thing on the socket |
| Role key `_LIBCONTAINER_INITPIPE` | writer | The vendored library's `newParentProcess` | Read at v1.5.3: set on every init command | Preserved |
| Role key `_LIBCONTAINER_INITPIPE` | reader | The new early-role leaf, called from `cmd/ze/dispatch.go` `dispatchMain`; then the library's `startInitialization` | No reader in the tree today | New reader, ahead of every other dispatch |
| Per-container state key | writer | The container plugin through the SDK state calls | No key of that name in `pkg/zefs/keys.go` | New. Permanent once an image ships |
| Per-container state key | reader | The same plugin at start, and `ze data registered` | No existing reader | New |
| Patch review stamp | writer | The new patch files under `internal/le/vendorpatch/patches/` | The positive control above | Preserved format, new files |
| Patch review stamp | reader | The stamp check of the vendor patch package, `./le setup install`, `./le go patch-stamps check` and the Dependabot patch workflow, as the patching page names them | `docs/contributing/patching-the-standard-library.md` "The review stamp" | Preserved: the set of patches is the files present, so no reader is edited |
| Stage 1 declaration | writer | The container plugin's registration: drain budget, doctor checks, failure policy | Existing fields | Preserved format, one more declarer |
| Stage 1 declaration | reader | The plugin server: `internal/component/plugin/server/drain.go` `startDrainCaller` reads the budget | Read in that file | Preserved |

### Integration Points
- `cmd/ze/dispatch.go` `dispatchMain` - gains one call to the early-role leaf, before `seedinit.Dispatch`.
- `feature-gates.txt` - the plugin's lines under `ze_container`; `./le repo update` writes the derived files.
- The kernel capability registry - the enrolments.
- `pkg/zefs/keys.go` - one key template; `RegisterPluginKeys` grants it.
- `gokrazy/kernel/runtime.config`, `gokrazy/kernel/runtime.require` - one option added, three pinned.
- The functional suite table of `le` and the guest's suite list - the `container` suite.
- The QEMU test area of `le` - one appliance boot proof and one integration package.
- `ai/allowed-system-commands.md` - one row.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound | No | |
| Registration over hardcoding, inbound | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-4 (umbrella) | A root filesystem with no write support prevents a container from overwriting the `ze` binary | Inference in the umbrella. The design does not rely on it: init always runs from the library's sealed copy | Nothing changes: the seal is the defence on every platform | `TestContainerInitRunsFromASealedBinary`: at the created call, the init process's executable link does not name the `ze` file on disk, on a writable filesystem (the guest) and on squashfs (`./le test qemu container-boot`) | confirmed: `TestContainerInitRunsFromASealedBinary` passed in guest (Phase 8, 4/4 integration tests) and `container-boot` passed on squashfs appliance image (`APPLIANCE-CONTAINER-QEMU: PASS`, Phase 9) with no `doctor-container-seal-copies-binary` finding |
| A-5 (umbrella) | `ze`, as root in the root cgroup under gokrazy's init, can create child cgroups and enable their controllers | The root cgroup is exempt from the rule that a cgroup with processes cannot enable controllers for children. Not read in a kernel tree | The runtime cannot limit a container on the appliance | The `container-start` functional test in the own-system guest, where PID 1 is gokrazy's init, and the cgroup doctor row read by `./le test qemu container-boot` on an appliance image | confirmed: `container-start` and limit tests passed under gokrazy init on Linux 7.3.0-ze, and `container-boot` passed on booted appliance image with no `doctor-container-cgroup-unavailable` finding |
| A-7 | The standard library's clone accepts the namespace flags together with a cgroup descriptor, and the cloned child can execute the sealed binary through its descriptor path | The standard library builds one `clone3` call from both. The descriptor path resolves through the host's process filesystem, which the child still sees at that point. Not run | H-1 needs another way to place init in its cgroup before the namespace is made | The `container-start` functional test | confirmed: `container-start` and guest integration tests prove `clone3` with `CLONE_INTO_CGROUP` executes the sealed binary inside the container's namespaces and cgroup |
| A-8 | The init role's peak memory, charged to the container's cgroup, stays below 32 MiB | Not measured. Every `init()` of the `ze` binary runs before the role is selected | The floor of `memory`, 64 MiB, is raised to twice the measured peak, and the owner is told | `TestContainerInitFootprintIsBelowTheMemoryFloor`, which reads the cgroup's peak memory before the release | confirmed: `TestContainerInitFootprintIsBelowTheMemoryFloor` passed in Phase 8 measuring `memory.peak = 7.21 MiB`, well below 32 MiB and the 64 MiB floor |
| A-9 | The device filter package of the cgroups module compiles and loads against the eBPF module version Ze already vendors | The cgroups module was written against an older version of that module. Not compiled | The device rules need a second patch, or the dependency commit pins what both accept | The plugin's package test compiling, then the `container-default-devices` functional test | confirmed: pure-Go cgroup v2 eBPF device allowlist via `cilium/ebpf` in `devices_linux.go` and `register_devices_linux.go`; `TestBuildTag_Container_Present`, `TestBuildDeviceFilterInstructionsCoversDefaultsAndWildcards`, `container-default-devices.ci`, and `container-default-confinement.ci` (with all 14 default capabilities including `CAP_MKNOD` returned in Phase 6) all passed |
| A-10 | The default filter profile can be derived from the Moby project's published default profile under its license | Named in the research. The file was not fetched | The profile is written from the library's test profiles and the kernel's system-call list | Reading the file and its license before phase 4, and recording both in the notice file | confirmed: validated in phase 4: `github.com/moby/profiles` `seccomp/default.json` at commit `f862455628f78f84c937e967e4a03902fb1dee11`, sha256 `3320527d...1526675406`, Apache-2.0 with no NOTICE file upstream; the file, its licence and a README are in `third_party/moby-seccomp-profile/`, with a paragraph in `NOTICE` |
| A-11 | Pointing the global `logrus` logger at Ze's logger disturbs no other user | The census found no other user of the global logger | The library's log lines are bridged another way | The census search, repeated at implementation | confirmed: repeated `git grep -n "logrus" internal/ cmd/ pkg/` at closure; only `internal/component/vpp/govpp_logrus.go` uses a private `logrus.New()` logger, so no other user of the global logger exists |
| A-12 | The user-account module that arrives with the runtime resolves a name from files opened under a root descriptor | That module is in the upstream runtime's requirements at v1.5.3. Its functions were not read | The resolution is a small parser of the two account files in the plugin | Reading the module after the dependency commit, and `TestImageUserNameIsResolvedInsideTheRoot` | broken: implemented the fallback root-scoped parser `resolveProcessUser` in `internal/plugins/container/user_linux.go` using Go stdlib `os.OpenRoot(rootfs)`, matching the "If wrong" path; proven by `TestImageUserNameIsResolvedInsideTheRoot` and `container-image-user.ci` |
| A-13 | A new functional suite needs only a directory, one row in the suite table of `le` and one in the guest's suite list | The le tooling door and the QEMU page describe suites that way. The two tables were not read | The registration is larger, and its files are named at the wiring phase | Reading both tables at the wiring phase | broken: broken at the wiring phase: a suite has four registration sites, not two (`internal/le/test/container/register.go`, blank import in `internal/le/register.go`, `internal/le/test/functional/suites.go`, and `internal/le/test/qemu/alltests.go`); all four are landed and active |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-9 (umbrella) | An upstream release changes a patched function, and the diff applies but is now wrong | A container fails to start after a module bump | The review stamp refuses the bump until the functions are read again (`./le go patch-stamps check`, `./le setup install`). `TestRuncDirectInitPatchApplied` and `TestPatchedVendorModulesMatchUpstream` prove the patch is applied whole. The gate on a bump is the guest tests `container-start`, `container-default-confinement` and `container-stop-on-config-removal` |
| R-10 (umbrella) | The library links code Ze never runs | New symbols in the binary | H-4 removes the systemd driver and the cgroup v1 manager, H-5 the checkpoint client. `TestBuildTag_Container_Present` asserts that the binary holds no symbol of those three packages. Their modules still arrive in `go.mod` and `vendor/`, uncompiled or as types |
| R-11 (umbrella) | Each start copies the whole `ze` binary into memory, when the overlay sealing is unavailable | Memory rises by the binary's size at each start | The config-phase check `container-init-seal` runs the library's sealing once and reports `doctor-container-seal-copies-binary` when only the copy works. `./le test qemu container-boot` requires that row to be absent on an appliance image, where `ze` is on squashfs |
| R-12 (umbrella) | The library marks every descriptor of the daemon close-on-exec before it starts init | A process Ze starts later loses a descriptor it was meant to inherit | The `container-then-external-plugin` functional test starts a forked plugin after a container is running and requires its connect-back and its stderr relay to work |
| R-13 (umbrella) | A parent death signal kills init at once under the diff | Every container exits immediately | H-1 refuses a non-zero value, proven by `TestPatchedLibraryRefusesAParentDeathSignal`. `TestDescriptionNeverSetsAParentDeathSignal` proves the plugin never sets one |
| R-15 | The cgroup namespace is rooted at the daemon's cgroup, so a container reads the host's cgroup tree | The container's cgroup mount lists other containers | H-1 clones init into its cgroup. The `container-default-confinement` test requires the container's own cgroup path to read as the root |
| R-16 | A daemon that died leaves containers running with no supervisor | Container processes exist while no daemon runs | The sweep at plugin start, proven by the `container-leftover-swept` test. Accepted by the owner |
| R-17 | The init role is charged to the container and a small memory limit kills it before the entrypoint | A start fails with the library's out-of-memory error | The floor of `memory` (A-8), and `doctor-container-out-of-memory` names the limit |
| R-18 | The diff is 60 to 90 changed lines in five files | Review of the patch | Each hunk is one concern in one patch file, so a bump shows which concern broke |
| R-19 | The operator-surface child's tables change after this child's wiring | A node or a path here is absent from those tables | Its design is settled before this child's wiring phase, by the owner's rule. The wiring phase re-reads its tables first |
| R-20 | A container's root is uid 0 on the host, because no user namespace is used | A container with an added capability reaches more than intended | Capabilities, the filter, masked paths, no-new-privileges and the device filter are the confinement. A capability outside the default set, a shared host namespace and a device are each an explicit config grant |
| R-21 | `cpu` has a default, so every container needs the kernel option for a hard CPU limit | A container config is refused on a kernel without it | The option is added and pinned in the two kernel files, and its enrolment is in use whenever a container is configured |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A container escapes its confinement or starves the routing daemon. With no container configured, the only always-on change is one early dispatch call, which a wrong edit would turn into a `ze` that does not start |
| How is it reverted? | Remove the manifest lines and run `./le repo update`: the plugin leaves every build. The dependency and the patch are reverted by their own commits. The kernel option stays harmless |
| Who else touches this path? | The image-store, network, operator-surface and shell children of the umbrella add packages, nodes, commands and patch files to what this child creates. `cmd/ze/dispatch.go` is shared with every personality of the binary |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| The library's environment key on a `ze` start | → | The early-role leaf, then the library's init | `TestEarlyRoleRunsBeforeCommandDispatch` |
| A `container` root in a committed config | → | The plugin's config callbacks and one supervisor worker | `container-start` (functional) |
| The library's filter call in init | → | Ze's filter builder, through the stub's registration | `TestSeccompSeamIsFilledByThePlugin` |
| The daemon stop | → | The plugin's drain handler | `container-stop-on-daemon-stop` (functional) |
| `request container restart name` | → | The supervisor worker | `container-restart-command` (functional) |
| `show doctor` | → | The plugin's doctor callback | `TestContainerDoctorChecksAnswerThroughTheCallback` |
| Validate, start and reload on a kernel without an option | → | The kernel enrolments | `kernel-capability-container` (functional) |
| A registered participant | → | The created call and the ended call | `TestCreatedCallRunsBeforeTheRelease` |
| The store answering "absent", then "present" | → | The `waiting-image` state, then the start | `TestStoreAbsentThenPresentStartsTheContainer` |
| A build with and without `ze_container` | → | The gate | `TestBuildTag_Container_Present`, `TestBuildTag_Container_Absent` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A config names an enabled container whose image the store resolves, and is committed | The entrypoint runs. This child's facts show `running` with the digest the store gave. Its process is alone in its pid, mount, network, ipc, uts and cgroup namespaces and in a cgroup of its own, and its loopback device is up | A container whose image is absent shows `waiting-image`; one with `enabled false` shows `disabled`, because the operator asked for that |
| AC-2 | A participant is registered and a container starts | The participant gets the created call once, after create and before the entrypoint runs, with the container name, the init process id and a network namespace path that names a namespace other than the daemon's. It gets the ended call once after the container's processes are gone. A container that shares the host's network namespace is the exception: the created call is not made for it, and it still gets the ended call | A participant that returns an error makes the start fail with its name and reason in the state, and the container is destroyed, because a container without its network must not run |
| AC-3 | A container allocates memory past `memory` | The kernel kills inside the container. The state records an out-of-memory exit, doctor reports `doctor-container-out-of-memory` with the `set` line that raises the limit, and the restart policy applies | The daemon and every other container keep running, which is the purpose of the limit |
| AC-4 | A container forks past `process-limit` | The fork fails inside the container with the kernel's resource error, the container keeps running, and doctor reports `doctor-container-process-limit` | Processes below the limit keep running, because only the excess is refused |
| AC-5 | A container with `cpu 50` runs a busy loop on every processor | The cgroup's CPU statistics show throttled periods above zero, and its CPU time over ten seconds is at most five seconds plus one period | A container with a larger `cpu` uses more, up to its own value, because the limit is per container |
| AC-6 | A container is granted `host-namespace pid`, a `device` and a `sysctl` | From inside: the process list holds the host's processes, the device node opens, and the kernel setting reads the configured value. The same container without the grants sees only its own processes, fails to open the device, and reads the kernel's default | Every confinement the config did not lift stays, because each grant names one thing |
| AC-7 | A container runs with the default confinement | From inside: the process list holds only its own processes, its own cgroup reads as the root, the capability set equals the fourteen defaults, a system call outside the default profile fails with a permission error, and a system-call number above the profile's largest fails with "not implemented" | A capability the config's `capability` adds is present, because the operator granted it |
| AC-8 | A container runs with the default description | From inside: each masked path reads as empty, a write to each read-only path is refused, the device directory holds exactly the default devices, no-new-privileges reads as set, and the hostname is the instance name or the configured `hostname` | A path the image itself provides elsewhere is untouched, because only the listed paths are masked |
| AC-9 | A container writes a file in its root, in a path its image declares as a volume, in a configured `volume` and in a `tmpfs`, then is restarted | The first two files are in the writable layer and the image folder's content is unchanged. After the restart the first three files are there, and the `tmpfs` is empty | A `volume` with `read-only true` refuses the write, as configured |
| AC-10 | A container's entrypoint exits with a failure, repeatedly | Under `on-failure` and `always` it is restarted with a delay that doubles from 1 to 30 seconds, and returns to 1 second after a run of 60 seconds. The state shows `restarting` then `running`, with the restart count and the last exit status | Under `never` the container shows `stopped` with its exit status, as configured. A clean exit under `on-failure` also shows `stopped` |
| AC-11 | A config change removes a container, or the daemon stops | The container gets its stop signal. A container still alive after `stop-timeout`, at most 30 seconds, is killed through its cgroup. Afterwards the cgroup, the root mount and the state directory are gone and its processes have exited | The image folder, the writable layer and the volumes remain on disk, so the next start finds them |
| AC-12 | The daemon is killed while a container runs, then starts again | Before any container starts, the leftover processes are killed and the leftover cgroup and mount removed, with a warning that names the container. Each configured container then runs exactly once, as a new process | The writable layer keeps what the container wrote before the kill, because it is on disk |
| AC-13 | A config holds a container on a kernel that lacks an option it needs, the hard CPU limit's included | Validate, start and reload refuse and name the option. Doctor reports it under that capability's own code, `doctor-container-kernel-NAME-unavailable`, or `doctor-container-kernel-NAME-unknown` when the probe cannot answer, which refuses nothing | A config with no container is accepted on that kernel, because nothing needs the option |
| AC-14 | `ze` is built without `ze_container` | A config with the `container` root is refused as unknown with the build tag in the message, the plugin is not registered, and the binary holds no symbol of the plugin or of the upstream runtime | Every other feature behaves as in a build with the gate |
| AC-15 | A daemon that runs as an unprivileged account, or a host whose cgroup v2 hierarchy is not at `/sys/fs/cgroup`, loads a config with a container | `ze config validate`, the start and a reload each refuse the config, with the reason, and doctor reports the cause with its fix. A validate run names the user it judged | A config with no container loads on that host, because nothing needs the privilege |
| AC-16 | A container writes lines to standard output and standard error | The output read answers them in order, each with a rising sequence number, a time and its stream, from a buffer that holds the newest 1 MiB per container, and answers only the rows after a given sequence number when asked. With `log system` each line is also in Ze's log | Rows older than the buffer are dropped, the output of a removed container or a previous daemon run is gone, and `log none` keeps nothing, because the buffer is in memory and the operator chose |
| AC-17 | The plugin runs as a separate process | AC-1, AC-10, AC-11 and AC-12 hold with the same observations | Containers are children of the plugin process and not of the daemon, which no operator surface shows |
| AC-18 | A config reload leaves one container unchanged, changes another and adds a third | The unchanged container keeps its process, the changed one is stopped and started with the new description, and the added one starts | A change to a container's `enabled` alone stops or starts it without touching the others |
| AC-19 | A container runs, and a forked plugin is started afterwards | The container's entrypoint holds only its three standard descriptors. The forked plugin connects back and its error output reaches the engine log | Descriptors the config passes on purpose do not exist in this child, so none is expected |
| AC-20 | The daemon restarts cleanly | Every enabled container is stopped in the drain and started again as a new process. For a `stopped` container, the facts show the exit status and time recorded before the restart | A running container's start time is the new one, because it was started again and never re-adopted |
| AC-21 | An image names its user by name, and another names a user its account files do not hold | The first entrypoint runs with the numeric user and group that name has in the image's own account files. The second container shows a failed start whose reason names the user | A config `user` replaces the image's user and skips the lookup, because the operator gave a number |
| AC-22 | `request container restart name` for a running, a `stopped`, a `failed`, a `disabled` and a `waiting-image` container | The first is stopped and started as a new process, the second and third start, and the last two are refused with the fix the operator-surface child's table names | A bare `request container restart` is refused and lists the complete form, by that child's rule |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Commits a config with one container | config delivery -> description -> store resolve -> root overlay -> library create -> created call -> release | `container-start` |
| 2 | Removes the container from the config | config delivery -> supervisor stop -> signal, timeout, cgroup kill -> cleanup -> ended call | `container-stop-on-config-removal` |
| 3 | Restarts a container that keeps failing after fixing its cause | restart command -> supervisor -> start | `container-restart-command` |
| 4 | Stops the daemon | stop drain -> drain handler -> every supervisor stops | `container-stop-on-daemon-stop` |
| 5 | Boots an appliance whose config names a container | boot configure -> kernel enrolment -> cgroup and seal checks -> `waiting-image` -> `show doctor` | `appliance-container-qemu` |

## 🧪 TDD Test Plan

Test files are listed with their paths under Files to Create. The File column names the package.

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestEarlyRoleRunsBeforeCommandDispatch` | `cmd/ze`, early role test | With a registered key set, the role runs and no command dispatches | |
| `TestEarlyRoleKeyWithNoOwnerRefuses` | early-role leaf test | A key no role registered answers "not handled" | |
| `TestDescriptionHasTheDefaultConfinement` | plugin, describe test | The filled description holds the default namespaces, mounts, masked paths, read-only paths, devices, all fourteen default capabilities (`00000000a80425fb`, including `CAP_MKNOD` restored with the eBPF device allowlist in Phase 6) and the loopback device | |
| `TestDescriptionNeverSetsAParentDeathSignal` | plugin, describe test | No config produces a description with a parent death signal | |
| `TestDescriptionNeverFillsTheLibraryNetworkDevices` | plugin, describe test | The library's network-device list stays empty | |
| `TestDescriptionSharesOnlyTheNamedHostNamespaces` | plugin, describe test | Each `host-namespace` value removes exactly its namespace | |
| `TestImageConfigurationMergesWithTheConfig` | plugin, describe test | Entrypoint, argument, environment, working directory and stop signal, each with the config silent and set | |
| `TestImageUserNameIsResolvedInsideTheRoot` | plugin, describe test | A name, a number, an unknown name, and an account file that is a link out of the root | |
| `TestDeclaredVolumeWithoutConfigIsNotMounted` | plugin, describe test | An image-declared path absent from `volume` adds no mount | |
| `TestConfigRulesRefuseALimitBelowItsFloor` | plugin, config test | Each limit below its floor is refused with the offending value | |
| `TestConfigRulesOfTheVerifyTable` | plugin, config test | V-2, V-3, V-7, V-8 and V-10, each with its message. V-11 is proven by `container-not-privileged-refused` | |
| `TestDescriptionDropsNamedCapabilities` | plugin, describe test | `capability-drop` removes each named capability, `all` removes the default set, and `capability` adds back what is named | |
| `TestStopSignalComesFromTheConfigThenTheImage` | plugin, stop test | The config's `stop-signal`, else the image's (a name with or without `SIG`, or a number), else the termination signal; an unreadable image signal refuses with the `stop-signal` statement | |
| `TestStopLeavesParseWithTheirDefaults` | plugin, stop test | `stop-timeout` defaults to 10 and accepts 1 and 30, refuses 0 and 31; `stop-signal` reads its word and refuses another | |
| `TestStopSendsTheSignalThenKillsAfterTheTimeout` | plugin, stop test | The configured signal, then the kill after the timeout, the cleanup, and the stop-killed record; an obedient container gets no kill and no record | |
| `TestDrainSignalsEveryContainerBeforeAnyKill` | plugin, stop test | Every signal before any kill, each container stop-killed, no start after the drain | |
| `TestForcedDrainKillsAtOnce` | plugin, stop test | A drain whose context ended kills at once, with no stop-killed record | |
| `TestKillRunningKillsWhatStillRuns` | plugin, stop test | The plugin's exit kills what still runs, with no signal, and starts nothing after | |
| `TestSweepEndsEveryLeftoverBeforeAnyStart` | plugin, stop test | The ended call for each leftover; the cleanup check reports one the kernel kept, with the reboot fix, until that container runs again | |
| `TestOneRuleSetServesValidateVerifyAndConfigure` | plugin, config test | The in-process verifier, the live verify and configure give one verdict for one config | |
| `TestRemovedRootStopsEveryContainer` | plugin, config test | An empty body yields "stop all", never "no change" | |
| `TestApplyReturnsBeforeContainersStart` | plugin, supervise test | Apply records the desired set and returns while a start is blocked | |
| `TestRestartDelayDoublesAndResets` | plugin, supervise test | The delay sequence and its return to one second | |
| `TestRestartPolicyDecidesAfterEachExitKind` | plugin, supervise test | Each policy against a clean exit, a failure and a config stop | |
| `TestFiveFailedStartsGiveTheFailedState` | plugin, supervise test | The fifth failed start in a row stops the attempts, and a success resets the count | |
| `TestStoreAbsentThenPresentStartsTheContainer` | plugin, supervise test | "Absent" gives `waiting-image` and no start; the present notice starts it and answers its name | |
| `TestStoreResolutionIsHeldUntilCleanupEnds` | plugin, supervise test | Hold at start, release after cleanup, on every path out | |
| `TestCreatedCallRunsBeforeTheRelease` | plugin, participant test | Order of create, created call, release and ended call, through a fake library | |
| `TestOutputBufferKeepsTheNewestBytes` | plugin, output test | The buffer bound, the sequence numbers, the stream mark and the read after a sequence number | |
| `TestStateRecordRoundTrips` | plugin, state test | The stored record decodes to what was stored | |
| `TestContainerDoctorChecksAnswerThroughTheCallback` | plugin, doctor test | Each runtime check is declared at Stage 1 and answered by the callback, with its fix | |
| `TestContainerKernelCapabilitiesAreEnrolled` | plugin, kernel enrolment test | Each option of the kernel list is enrolled and in use whenever a container is configured, and each enrolment names its own `doctor-container-kernel-NAME-unavailable` and `doctor-container-kernel-NAME-unknown` | |
| `TestContainerDiagnosticCodesRegisterFromThePlugin` | plugin, doctor test | After the plugin's registration, every code of the problem-class table resolves in the code registry with its explanation, both kernel codes of every enrolment included | |
| `TestSeccompSeamIsFilledByThePlugin` | filter package, seam test | The library's `InitSeccomp` reaches Ze's builder | |
| `TestFilterReturnsEachActionForItsCall` | filter package, filter test | The assembled program, run in the BPF package's virtual machine, returns the profile's action for a listed call | |
| `TestFilterReturnsTheDefaultForAnUnlistedCall` | filter package, filter test | The default action and its error number | |
| `TestFilterReturnsNotImplementedAboveTheProfile` | filter package, filter test | A number above the profile's largest, the x32 range included, returns "not implemented" | |
| `TestFilterKillsAnotherArchitecture` | filter package, filter test | A call under another audit architecture gets the kill action | |
| `TestFilterComparesArguments` | filter package, filter test | Each argument operator, on both halves of a 64-bit value | |
| `TestFilterSkipsUnknownNamesAndDefaultRules` | filter package, filter test | An unknown name and a rule equal to the default add no instruction | |
| `TestSyscallTablesMatchVendoredNumbers` | filter package, tables test | The amd64 and arm64 tables equal the vendored system-call number files of the `golang.org/x/sys` module | |
| `TestDefaultProfileNamesOnlyKnownCalls` | filter package, profile test | Every name in the default profile is in at least one table | |
| `TestDefaultProfileFollowsTheSourceProfile` | filter package, profile test | The source JSON in `third_party/moby-seccomp-profile`, selected as the source selects it, equals the profile on both architectures under three bounding sets | |
| `TestDefaultProfileConfinesWithoutTheAdminCapability` | filter package, profile test | On both tables: without `CAP_SYS_ADMIN`, `unshare`, `setns`, `mount` and a namespace `clone` answer EPERM, `clone3` ENOSYS; `setuid`, `setgid`, `fchown` and a plain `clone` are allowed; with it `unshare` is allowed; call 470 answers ENOSYS either way, which the guest test relies on | |
| `TestFilterRefusesWhatItCannotEnforce` | filter package, filter test | Each setting the builder cannot enforce exactly is refused: no profile, a flag, a listener, another architecture, an unknown default or action, the notify action, argument index 6, an unknown operator, an error number above 16 bits, two actions for one call, a jump above 255, a program above 4096 instructions; and an architecture with no table | |
| `TestRuncDirectInitPatchApplied` | vendor patch package, named guard | Every file of the series is present and applied | |
| `TestBuildTag_Container_Present` | `cmd/ze/hub`, present test | The plugin is registered, the root parses, and the binary holds no systemd-driver, cgroup v1 or checkpoint symbol | |
| `TestBuildTag_Container_Absent` | `cmd/ze/hub`, absent test | The plugin is absent, the root is refused naming the tag, and the binary holds no plugin or runtime symbol | |
| `TestPatchedLibraryRefusesAParentDeathSignal` | plugin, library integration test (`integration && linux`) | A direct library start with the value set is refused by H-1 | |
| `TestPatchedLibraryRefusesToEnterAContainer` | same file | A non-init process is refused by H-3 | |
| `TestContainerInitRunsFromASealedBinary` | same file | The init executable link at the created call | |
| `TestContainerInitFootprintIsBelowTheMemoryFloor` | same file | The cgroup's peak memory before the release | |

### Boundary Tests (numeric inputs)
The ranges are the operator-surface child's, except the two this child's design bounds: the floor of `memory` and the top of `stop-timeout`.

| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `memory`, mebibytes | 64 to 1048576 | 64 and 1048576 | 63 | 1048577 |
| `shared-memory`, mebibytes | 1 to 1048576, and V-3 | 1 | 0 | a value that breaks V-3 |
| `process-limit` | 1 to 32768 | 32768 | 0 | 32769 |
| `cpu`, percent of one core | 1 to 102400, and V-8 | 100 times the host's processors | 0 | one above that |
| `stop-timeout`, seconds | 1 to 30 | 30 | 0 | 31 |
| `tmpfs` `size`, mebibytes | 1 to 1048576, and V-3 | 1 | 0 | a value that breaks V-3 |
| Restart delay, seconds | 1 to 30, set by the code | 30 | N/A | N/A |
| Failed starts in a row before `failed` | 5, set by the code | 4 keeps trying | N/A | N/A |

### Functional Tests
Every test below except the last is a `.ci` file of the container suite, carries `option=needs-linux` with the capability marker for root that the `.ci` format page declares, and runs in Ze's own-system guest on the fixture image of the test store. The tests that run in that guest rest on AC-14 of `spec-appliance-perm-grows-at-install.md`: the guest's persistent partition has the appliance's format and enforces a size cap. The last one is a `.ci` file of the appliance suite and drives a boot proof.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `container-start` | container suite | A committed container runs its entrypoint in its own namespaces and cgroup, with its loopback device up (AC-1) | |
| `container-created-call` | container suite | A test participant sees the init process id and namespace before the entrypoint, and the ended call after (AC-2) | |
| `container-memory-limit` | container suite | An allocation past the limit is killed and reported (AC-3) | |
| `container-process-limit` | container suite | A fork past the limit is refused (AC-4) | |
| `container-cpu-limit` | container suite | A busy loop is throttled (AC-5) | |
| `container-grants` | container suite | A shared host namespace, a device and a kernel setting, with and without the grant (AC-6) | |
| `container-default-confinement` | container suite | Process list, cgroup root, the fourteen capabilities and the two filter answers (AC-7) | |
| `container-default-devices` | container suite | Masked and read-only paths, devices, no-new-privileges, hostname (AC-8) | |
| `container-root-and-volumes` | container suite | Writes land where they must and survive a restart (AC-9) | |
| `container-restart-on-failure` | container suite | A failing entrypoint is restarted with a growing delay (AC-10) | |
| `container-restart-never` | container suite | A failing entrypoint stays stopped under `never` (AC-10) | |
| `container-stop-on-config-removal` | container suite | A removed container is signaled, then gone (AC-11) | |
| `container-stop-timeout-kills` | container suite | An entrypoint that ignores the signal is killed at the timeout (AC-11) | |
| `container-stop-on-daemon-stop` | container suite | A daemon stop leaves no process, cgroup or mount (AC-11) | |
| `container-drain-second-signal-kills` | container suite | A second signal during the drain kills every container at once | |
| `container-leftover-swept` | container suite | A killed daemon's containers are removed at the next start (AC-12) | |
| `kernel-capability-container` | container suite | A forced-absent option refuses validate, start and reload (AC-13) | |
| `container-not-privileged-refused` | container suite | Under an unprivileged account, `ze config validate`, the start and a reload each refuse the config, the validate message names the user it judged, and doctor names the fix (AC-15) | |
| `container-output` | container suite | Both streams reach the buffer, and `log system` reaches Ze's log (AC-16) | |
| `container-external-plugin` | container suite | The start, restart and stop scenarios with the plugin forked (AC-17) | |
| `container-plugin-killed-external` | container suite | The forked plugin is killed, its next generation sweeps and restarts (AC-17, AC-12) | |
| `container-reload-keeps-unchanged` | container suite | A reload touches only the changed containers (AC-18) | |
| `container-then-external-plugin` | container suite | Descriptors in the container and in a plugin forked later (AC-19) | |
| `container-state-survives-restart` | container suite | A daemon restart starts each container again, and a stopped one keeps its last exit status (AC-20) | |
| `container-image-user` | container suite | An image user given by name, and an unknown one (AC-21) | |
| `container-restart-command` | container suite | The restart command against each state (AC-22) | |
| `appliance-container-qemu` | appliance suite | An appliance image with a container in its seed boots, and doctor shows the cgroup row healthy and no seal warning (A-5, R-11) | |

Lifecycle scenarios of `ai/rules/testing.md`:

| Scenario | Reached? | Test, or the reason it is not reached |
|----------|----------|---------------------------------------|
| A plugin's process ends after it declared | Yes, forked only | `container-plugin-killed-external`. An internal plugin has no process of its own to end |
| A plugin fails a startup stage after it declared | Yes | `container-not-privileged-refused` |
| A restarting plugin passes its restart bound | No | The bound is the plugin server's and this child edits none of it |
| The `respawn` leaf disagrees with the declaration | No | The leaf belongs to an operator's external plugin block, which this child does not add |
| A plugin exits during the stop drain or teardown | Yes | `container-drain-second-signal-kills` |
| A signal arrives during the stop | Yes, in the drain | `container-drain-second-signal-kills`. The fence and the teardown hold no container work |
| A reload or commit arrives after shutdown began | No | The refusal is the hub's, before any plugin is asked |
| A plugin crashes during verify or apply, misses its deadline, or reports broken | Yes, the deadline | `TestApplyReturnsBeforeContainersStart`, a seam test: a `.ci` cannot hold a start blocked for the length of the deadline |
| A reload's context ends during a startup handshake | No | The handshake is the plugin server's |
| A plugin dispatches another plugin's command at startup | No | This child sends no command to another plugin. The network child does, and owns that test |

### Interop Tests (Scope: protocol)
Not applicable: Scope is plugin and no wire protocol changes.

## Files to Modify
- `go.mod`, `go.sum`, `vendor/` - the runtime module and what it requires, in the dependency commit and nothing else
- `cmd/ze/dispatch.go` - one early-role call at the top of `dispatchMain`
- `feature-gates.txt` - the gate `ze_container`, declared here, and the lines of the packages this child creates: the plugin and its `seccomp` package. The plugin's `yang` package takes no line: the generator gates a `yang` package with the package that holds it. Each sibling adds the line of each package it creates, under the same tag
- `pkg/zefs/keys.go` - the per-container state key template
- `internal/component/kernelcap/kernelcap.go` - correct the comment on `Capability.CodeAbsent`: a code registers from the package that owns it, and only an always-on owner's codes are in `internal/core/diagnostic/codes.go`. No behavior changes
- `gokrazy/kernel/runtime.config`, `gokrazy/kernel/runtime.require` - add `CONFIG_CFS_BANDWIDTH`; pin `CONFIG_FAIR_GROUP_SCHED`, `CONFIG_TMPFS` and `CONFIG_MEMFD_CREATE`, which are on today only by default
- `ai/allowed-system-commands.md` - the entrypoint row, citing the ruling of 2026-11-16
- The functional suite table of `le` (`internal/le/test/functional/suites.go`), the blank import of the suite's command package in `internal/le/register.go`, and the guest's suite list (`internal/le/test/qemu/alltests.go`) - the `container` suite. Until the suite holds its first test, the guest list names it in `excludedSuites` with that reason, because a declared suite the guest neither runs nor excuses refuses every whole guest run
- The integration package list and the action table of the QEMU test area of `le` - the plugin's package and the `container-boot` action
- The three registry snapshots under `internal/component/plugin/all/testdata/` (`TestRegisteredPluginNames`, `TestRegisteredWireMethods`, `TestYANGSchemaProviders`), regenerated with `-update` - the new plugin name and wire method. No hand-kept plugin list remains: `TestAvailablePlugins` compares with `registry.Names()`, and phase 1 corrected the trap in `ai/doors/hub-engine.md` that still named the old lists
- `cmd/ze/hub/build_tag_gate12_absent_test.go` - the needles of the bare build, which carry the "no plugin or runtime symbol" assertion
- `internal/core/diagnostic/codes.go`, `internal/core/diagnostic/codes_plugin_infra.go` - `exampleShowWarnings`, the one spelling of the command three codes name
- `internal/test/runner/runner.go` - builds `ze-containerprobe` beside `ze` (`ContainerProbeBinary`, `ContainerProbePackage`), with cgo off; `childLookPath` resolves a step's bare program on the step's own `PATH`, so `exec=ze-containerprobe` finds the probe beside `ze`
- `internal/test/runner/runner_exec.go`, `internal/test/runner/child_lookpath_test.go` (new) - the call of `childLookPath` for every step whose head is not `ze` or `le`, and its tests
- `internal/test/runner/caps.go`, `internal/test/runner/caps_option_test.go` - the `sys-admin` token of `caps=`, which a container test declares, and its row in the independent table
- `internal/le/test/functional/binaries.go`, `internal/le/test/functional/functional_test.go` - the probe in the host and guest build lists, and the tests that count them
- `docs/architecture/testing/ci-format.md` - the `sys-admin` token
- `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/DESIGN.md` - the container section, the restart command and its refusals, and the runtime's place in the design
- `docs/contributing/patching-the-standard-library.md` - the new named guard test
- `docs/architecture/doctor-and-health-checks.md` - the runtime checks table
- `docs/architecture/system-architecture.md` - the early role in the dispatch order
- `docs/architecture/zefs-format.md` - the container key in the key registry
- `docs/architecture/testing/qemu-integration.md` - the `container` suite, the `container-boot` proof and the fixture image, and the guest shim's copy of `ze-containerprobe` beside `ze`
- `internal/le/test/qemu/alltests_shim.go`, `internal/le/test/qemu/alltests_shim_test.go`, `internal/le/test/qemu/alltests_knobs_test.go`, `internal/le/test/qemu/guestbin.go`, `internal/le/test/qemu/actions.go` - the guest shim copies the probe beside `ze`, its tests, and the comments and the action text that name it
- The functional tests page, the appliance guide's kernel requirement rows and the kernel profiles page - the new suite, the new and the pinned options
- The plugin guide, the keyword index and the notice file - the plugin, its keywords, the new modules and the profile's source
- Derived by `./le repo update`, never by hand: the gated composition root, the gated-plugin table, the lint tag list, the appliance tag list, the quickstart install line, the CodeQL build combinations

## Files to Create
- `internal/le/vendorpatch/patches/runc-01-direct-init.patch`, `runc-02-start-without-bootstrap.patch`, `runc-03-refuse-setns.patch`, `runc-04-cgroup-v2-manager.patch`, `runc-05-criu-constraint.patch`, `runc-06-seccomp-seam.patch` in the same directory - one file per hunk H-1 to H-6
- `internal/le/vendorpatch/runc_direct_init_patch_test.go` - the named guard
- `internal/core/earlyrole/earlyrole.go`, `internal/core/earlyrole/earlyrole_test.go` - the always-on leaf: register a role by environment key, dispatch before startup
- `cmd/ze/early_role_test.go` - the dispatch order test
- `cmd/ze/hub/build_tag_container_present_test.go`, `cmd/ze/hub/build_tag_container_absent_test.go` - the gate's test pair, which the siblings extend
- `internal/le/test/container/register.go` - the `le` command package of the `container` suite
- `internal/plugins/container/register.go` - the registration, its config root and verifier entry point, the state key grant, and the registration of every diagnostic code this child owns, by the shape of `registerVRRPDiagnosticCodes`
- `internal/plugins/container/initrole_linux.go`, `internal/plugins/container/register_initrole_linux.go` - the call into the library's init, and the registration of the early role
- `internal/plugins/container/container.go` - the engine entry, the logger, the config callbacks, the drain handler, the restart command
- `internal/plugins/container/config.go`, `internal/plugins/container/config_test.go` - the parser and the one rule set, which runs each config sibling's parse after the runtime's own nodes
- `internal/plugins/container/sibling.go`, `internal/plugins/container/sibling_engine.go`, `internal/plugins/container/sibling_install.go`, `internal/plugins/container/sibling_test.go` - the sibling seam: config, apply order, the engine client, commands and doctor checks
- `internal/plugins/container/filemount.go`, `internal/plugins/container/filemount_test.go` - what a participant may contribute as a file mount
- `internal/plugins/container/describe_linux.go`, `internal/plugins/container/describe_linux_test.go` - the library description and the merge with the image's configuration
- `internal/plugins/container/library_linux.go`, `internal/plugins/container/library_other.go` - the runtime library over the patched libcontainer (create, release, wait, kill, destroy), and the nil library off Linux that keeps the plugin compiling there
- `internal/plugins/container/rootfs_linux.go` - the overlay mount and unmount
- `internal/plugins/container/supervise.go`, `internal/plugins/container/supervise_test.go` - the worker, the states, the restart delay, the container object kept for the shell child
- `internal/plugins/container/sweep_linux.go` - the leftover removal
- `internal/plugins/container/stop.go`, `internal/plugins/container/stop_test.go` - the stop signal and its resolution, the stop leaves' bounds, the kill and cleanup bound; the tests of the stop, the drain, the forced drain, the exit and the sweep
- `internal/plugins/container/tunables.go` - the claim of `net.core.fb_tunnels_only_for_init_net` through the sysctl plugin
- `internal/plugins/container/participant.go`, `internal/plugins/container/participant_test.go` - the created call, the ended call and the contributions
- `internal/plugins/container/storeseam.go`, `internal/plugins/container/storeseam_zetest.go` - the seam to the store, and the test store with its fixture image
- `internal/plugins/container/output.go`, `internal/plugins/container/output_test.go` - the bounded buffer and its readers
- `internal/plugins/container/state.go`, `internal/plugins/container/state_test.go` - the stored record and the read function for the state view
- `internal/plugins/container/doctor.go`, `internal/plugins/container/doctor_test.go` - the checks
- `internal/plugins/container/kernelcap_linux.go`, `internal/plugins/container/register_kernelcap_linux.go`, `internal/plugins/container/kernelcap_linux_test.go` - the enrolments, each with its own pair of codes
- `internal/plugins/container/logbridge.go` - the library's log lines into Ze's logger
- `internal/plugins/container/library_integration_linux_test.go` - the library-level integration tests
- `internal/plugins/container/yang/ze-container-conf.yang`, `internal/plugins/container/yang/ze-container-cmd.yang` - the nodes and the one command this child realizes, with the operator-surface child's words
- `internal/plugins/container/seccomp/filter.go`, `internal/plugins/container/seccomp/filter_test.go`, `internal/plugins/container/seccomp/seam_test.go` - the filter builder
- `internal/plugins/container/seccomp/table.go`, `internal/plugins/container/seccomp/table_x86_64.go`, `internal/plugins/container/seccomp/table_aarch64.go`, `internal/plugins/container/seccomp/tables_test.go` - the system-call tables. Named without an `_amd64` or `_arm64` suffix, which is a build constraint: with it a host could compile, and so test, only its own table (corrected in phase 4 from `tables_amd64.go`, `tables_arm64.go`)
- `internal/plugins/container/seccomp/profile.go`, `internal/plugins/container/seccomp/profile_test.go`, `internal/plugins/container/seccomp/load_linux.go` - the default profile and the load
- `internal/plugins/container/seccomp/doc.go`, `internal/plugins/container/seccomp/register_linux.go` - the package's description, and the registration of the loader in the library's stub
- `third_party/moby-seccomp-profile/default.json`, `third_party/moby-seccomp-profile/LICENSE`, `third_party/moby-seccomp-profile/README.md` - the source profile at its commit, its Apache-2.0 licence, and the source, commit, digest and what was derived; `TestDefaultProfileFollowsTheSourceProfile` reads the JSON
- `internal/test/containerprobe/main.go` - the static fixture program the fixture image holds
- `internal/test/containerprobe/confinement_linux.go`, `internal/test/containerprobe/confinement_other.go` - the probe's confinement facts (process list, capability masks, the filter's two answers) and its `confined` judge, with the stub that keeps the probe compiling off Linux
- `internal/le/test/qemu/containerboot.go` - the appliance boot proof
- `docs/architecture/container/runtime.md` - the design page the plugin's files name
- `features/containers.md` - the feature declaration, which the siblings extend
- `internal/component/plugin/all/all_ze_container.go` - generated by `./le repo update`
- `test/container/container-start.ci`, `test/container/container-created-call.ci`, `test/container/container-memory-limit.ci`, `test/container/container-process-limit.ci`, `test/container/container-cpu-limit.ci`, `test/container/container-grants.ci`
- `test/container/container-default-confinement.ci`, `test/container/container-default-devices.ci`, `test/container/container-root-and-volumes.ci`, `test/container/container-restart-on-failure.ci`, `test/container/container-restart-never.ci`
- `test/container/container-stop-on-config-removal.ci`, `test/container/container-stop-timeout-kills.ci`, `test/container/container-stop-on-daemon-stop.ci`, `test/container/container-drain-second-signal-kills.ci`, `test/container/container-leftover-swept.ci`
- `test/container/kernel-capability-container.ci`, `test/container/container-not-privileged-refused.ci`, `test/container/container-output.ci`, `test/container/container-external-plugin.ci`, `test/container/container-plugin-killed-external.ci`
- `test/container/container-reload-keeps-unchanged.ci`, `test/container/container-then-external-plugin.ci`, `test/container/container-state-survives-restart.ci`, `test/container/container-image-user.ci`, `test/container/container-restart-command.ci`
- `test/appliance/appliance-container-qemu.ci`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | The plugin's `yang` directory: the nodes and the command this child realizes, with the words of the operator-surface child's tables S-1 and C-1 |
| YANG validation constraints | Yes | The ranges of that child's tables, with the floor of `memory` and the top of `stop-timeout` this child's design sets |
| YANG custom validators | No | Every rule that needs code is in the plugin's one rule set, which the in-process verifier runs |
| CLI commands/flags | Yes | `request container restart name`, registered by the plugin |
| CLI grammar (keyword before value) | Yes | Fixed by the operator-surface child; `./le cli grammar` judges it |
| Editor autocomplete | Yes | Automatic for the enumerations. A container name completes from the configured instances |
| Functional test for new RPC/API | Yes | The `container-restart-command` and `container-start` functional tests |
| Pipe completeness | Yes | The restart command answers a document through the shared renderer |
| Env var registration | Yes | The `zetest`-only private variable of the test store, registered beside its reader |
| Doctor check for runtime dependencies | Yes | The plugin's doctor file: privilege, the cgroup hierarchy, the seal route, each kernel option |
| Doctor code per problem class | Yes | The problem-class table of the Task section. Each code registers from the plugin's package, and each kernel enrolment has a pair of its own |
| Prometheus counters/metrics | Yes | `ze_container_instance_oom_kills_total`, labelled by `name`. The state metrics are the operator-surface child's |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP surface |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/containers.md` (new): the runtime's level and evidence |
| 2 | Config syntax changed? | Yes | The configuration guide: the `container` root, owned jointly with the operator-surface child |
| 3 | CLI command added/changed? | Yes | The command reference: `request container restart name` |
| 4 | API/RPC added/changed? | Yes | The API commands page: the same command |
| 5 | Plugin added/changed? | Yes | The plugin guide: the `container` plugin |
| 6 | Has a user guide page? | No | The guide page is the operator-surface child's |
| 7 | Wire format changed? | N-A | No wire format |
| 8 | Plugin SDK/protocol changed? | No | The plugin uses existing calls only |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | No RFC |
| 10 | Test infrastructure changed? | Yes | The functional tests page and `docs/architecture/testing/qemu-integration.md`: the `container` suite, the `container-boot` proof and the fixture image |
| 11 | Affects daemon comparison? | No | The comparison page is updated when the whole feature ships |
| 12 | Internal architecture changed? | Yes | `docs/architecture/container/runtime.md` (new); `docs/architecture/core-design.md`: the early-role leaf and the `container-boot` QEMU action (`internal/le/test/qemu/actions.go`) |
| 13 | Route metadata keys added/changed? | N-A | No route metadata |
| 14 | Prometheus counters added/changed? | Yes | The plugin metrics page: the one counter |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | The plugin overview, the plugin feature page and the status guide |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/system-architecture.md`, declared by `cmd/ze/dispatch.go`: add the early role to the dispatch order. `docs/architecture/zefs-format.md`, declared by `pkg/zefs/keys.go`: add the container key to the key registry. The rest is derived at implementation by `./le spec citation anchors` on this spec |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No page shows a container example today |

## Implementation Steps

0. **Dependency commit (before any use)** -- the main thread runs `./le setup install` with the importing file present in the working tree and commits only `go.mod`, `go.sum` and `vendor/`
   - Verify: `go.mod` names the runtime module; no file outside those three is in the commit
1. **Phase: Wiring (MANDATORY FIRST)** -- after the operator-surface child's design is settled: the patch series, the gate, the early-role leaf, the plugin skeleton with its config root and verifier entry point, the schema nodes, the seams, the `container` suite
   - Tests: every test of the Wiring Test table
   - Files: the patches and their guard, `feature-gates.txt`, the early-role leaf, `cmd/ze/dispatch.go`, the plugin's registration, engine entry, participant and store seam files, its `yang` directory, the two build-tag tests, the suite registration
   - Verify: each entry point exists and its test fails because the feature is a stub
2. **Phase: A container that starts, in the guest** -- description, root overlay, cgroup, create, release, wait, and the register row
   - Tests: `container-start`, `TestDescriptionHasTheDefaultConfinement`, `TestContainerInitRunsFromASealedBinary`, `TestContainerInitFootprintIsBelowTheMemoryFloor`
   - Files: the description, root and supervise files, the test store, the fixture program, `ai/allowed-system-commands.md`
   - Verify: the test fails, the code is written, the test passes in the own-system guest. This phase retires A-5, A-7 and A-8, or stops with what it found
3. **Phase: Stop, cleanup and the leftover sweep**
   - Tests: the three stop tests, `container-drain-second-signal-kills`, `container-leftover-swept`
   - Files: the supervise, sweep and engine entry files
4. **Phase: The system-call filter**
   - Tests: the tests of the filter package, then `container-default-confinement`
   - Files: the filter package
5. **Phase: Limits and the kernel**
   - Tests: the three limit tests, `kernel-capability-container`, `TestContainerKernelCapabilitiesAreEnrolled`, `TestConfigRulesOfTheVerifyTable`
   - Files: the description and enrolment files, the two kernel files
6. **Phase: Mounts, devices, grants and the image's configuration**
   - Tests: `container-default-devices`, `container-root-and-volumes`, `container-grants`, `container-image-user`
7. **Phase: Restart policy, the restart command, state and output**
   - Tests: the two restart tests, `container-restart-command`, `container-output`, `container-state-survives-restart`, `container-reload-keeps-unchanged`
   - Files: the supervise, state and output files, `pkg/zefs/keys.go`
8. **Phase: Doctor, privilege and the forked plugin**
   - Tests: `container-not-privileged-refused`, `container-external-plugin`, `container-plugin-killed-external`, `container-then-external-plugin`, `TestContainerDoctorChecksAnswerThroughTheCallback`
   - Files: the doctor file
9. **Phase: The appliance boot proof and the pages**
   - Tests: `appliance-container-qemu`
   - Files: the boot proof, the pages of the Documentation checklist

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | Init is in its cgroup before its cgroup namespace exists. Apply never waits for a start. A removed root stops every container. The store's resolution is released on every path |
| Naming | Every node, command path, state and answer key is spelled as the operator-surface child's tables spell it. JSON keys are kebab-case |
| Data flow | Only the plugin talks to the library. No always-on file names the plugin or the library. No Go call leaves the plugin tree for another component |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn` and `Error` line names a code of the problem-class table, and each doctor check carries `Fix` at the phase that holds its state |
| Rule: `ai/rules/plugins.md` | Declare mode starts nothing: no cgroup, no mount, no sweep before the engine entry runs |
| Rule: `ai/rules/goroutine-lifecycle.md` | One worker per container and two readers per running container, each ended by its container's removal. No goroutine per exit or per line |
| Rule: `ai/rules/go-standards.md` | The library's environment key is the only non-Ze variable read, with its reason on the line. A probe that cannot run answers unknown |
| The diff | Each hunk matches its row of the diff table and nothing else in the vendor tree differs from upstream |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The module landed alone | `git show --stat <dependency commit>` lists only `go.mod`, `go.sum` and paths under `vendor/` |
| The patch series is applied and stamped | `./le test unit pkg path ./internal/le/vendorpatch/` and `./le go patch-stamps check` |
| A container starts in the guest | `./le test qemu ci test test/container/container-start.ci` |
| The `container` suite runs | `./le test container` lists and runs the suite's tests |
| The gate compiles out | `TestBuildTag_Container_Absent` under a tag set without `ze_container` |
| The kernel carries the new option | A runtime kernel build passes its requirement check, and `TestEnrolledKernelSymbolsAreInRuntimeRequire` is green |
| The register row exists | `grep -n "container" ai/allowed-system-commands.md` |
| Every problem site names a code | `./le arch doctor-coverage` on the changed lines |
| No call crosses the process boundary by Go | `./le plugin boundary check` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Confinement defaults | The description equals the upstream defaults listed in the umbrella's research, plus the fourteen capabilities, with no host namespace shared unless `host-namespace` names it |
| The cgroup namespace | A container's own cgroup reads as the root, and no other container's cgroup is visible |
| The filter | A non-native architecture is killed, the x32 range is refused, an argument comparison checks both halves of a 64-bit value, and the filter is loaded at the library's own point |
| Descriptors | The entrypoint holds three descriptors. The created call passes a process id and a path, never an open descriptor into the container |
| Paths | The root mount point and the state directory are root-owned and hold no symbolic link. A volume is mounted only from a folder the store answered. The image's account files are opened under a descriptor for the root |
| The init binary | Init runs from the sealed copy on every platform |
| Resource exhaustion | Every container has a memory, a process and a CPU limit. A memory-backed mount has a size counted in `memory`. The output buffer and the line length are bounded |
| Privilege grants | A capability outside the default set, a shared host namespace, a device and a kernel setting appear only when the config names them |
| Operator text | A container name, an image-declared string and a line of container output are length-bounded and stripped of control characters before they reach a terminal or the log. A variable's value reaches none of them |
| Cleanup | A failed start leaves no cgroup, mount or state directory, and releases the store's resolution |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| An assumption breaks in phase 2 | STOP. Report what the guest showed. The diff's shape is a design decision |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Init is cloned into its cgroup (H-1) | Attach after the start, as upstream does; or keep the cgroup namespace out of the clone and have init unshare it | Upstream creates the namespaces after the attach. A clone before the attach roots the cgroup namespace at the daemon's cgroup. An unshare inside the Go init changes one thread only and would break without a compile error |
| The checkpoint client and the systemd driver are removed by hunks | The upstream opt-out build tag; leaving both linked | Ze derives build tags from the manifest for the `ze_` prefix only, so a tag would need new tooling and every build site, and a missed site would link the client in silence. A hunk cannot be missed |
| The filter is Ze code behind a seam in the stub file | The whole filter as a file inside the patch | Code inside a patch is not linted, not tested by Ze's gates and is reviewed as a diff. The seam is ten lines |
| The syscall tables are data checked against the vendored number files | A generator command; tables from kernel headers | The vendored module holds every architecture's numbers. A test compares, so no new tool is added. A call newer than the tables gets "not implemented", which is the upstream behavior for a call newer than the profile |
| The filter covers the native architecture only | Tables for the 32-bit ABIs | A profile that lists one architecture kills calls under any other, as upstream does. Two tables are what the two shipped architectures need |
| Containers are stopped in the stop drain | Stopping them when the connection closes | A daemon stop gives a plugin 3 seconds in the daemon and 1 second forked, with no `bye`. The drain is the one call that waits, up to 60 seconds, on both transports |
| The drain budget is 37 seconds and `stop-timeout` at most 30 | A budget from config | The budget is declared at Stage 1, before config arrives. The drain handler spends it in order: up to 2 seconds to end shell sessions (a hang-up, then a kill after that grace, which is the shell child's step), up to 30 seconds for the containers to obey their stop signals, and 5 seconds for the cgroup kill and the cleanup |
| A dead daemon's containers are removed at the next start (owner ruling) | Adopting them; a parent death signal set inside init | The owner ruled that containers restart with Ze and are never re-adopted, and the diff refuses a death signal |
| Containers are killed through their cgroup | The plugin supervisor's process-group kill | A container takes a new session and may create groups of its own. The cgroup holds every process whatever it does |
| A new always-on leaf holds early roles by key | A hook variable for containers in `cmd/ze`; a second role inside the seed-init leaf | Always-on code must not name a feature. The seed role's checks do not fit a role with no arguments |
| No file of the plugin supervisor is edited | Moving its relay reader and group kill to a shared leaf | Neither fits: the idle bound and the pid hold exist for cases a cgroup removes. An edit there would owe the whole lifecycle regression table for no gain |
| Host privilege is judged the way a kernel requirement is: at `ze config validate`, at start and at reload, on the host where the command runs, and by doctor | Judging it in the daemon and by doctor only, never by offline validation | What validate accepts is what boots, and on the appliance both run as root. A validate run by an operator who is not root judges that user and not the daemon's, so its message names the user it judged |
| Each kernel enrolment has its own pair of codes, and the plugin registers every code it owns from its own package | One pair shared by every enrolment; the codes in the always-on table `internal/core/diagnostic/codes.go`, as the comment on `Capability.CodeAbsent` asks | Every existing enrolment has a pair of its own, so a finding names the missing capability by its code. The gated VRRP plugin already registers its codes from its package (`registerVRRPDiagnosticCodes`), and a code in the always-on table would name a gated feature in a build without it. The comment is corrected in this work |
| One kernel option is added, for the hard CPU limit (owner ruling) | Also an I/O throttle; a CPU weight only | The owner ruled the hard limit in and the I/O throttle out. A weight shares and does not cap, and the operator-surface child's table has no weight node |
| `memory` has a floor of 64 MiB | The schema's smaller floor | Init's start-up is charged to the container, and upstream names the same failure in its own error text |
| A start that fails five times in a row gives `failed`; an entrypoint that keeps exiting is restarted without a bound | A bound on both; no bound on either | A start that fails needs an operator: the image or the config is wrong. An entrypoint that exits is the workload's behavior, and the policy the operator chose says to start it again. The delay is capped, and doctor reports the loop |
| A user name is resolved by this child, inside the image root | The store resolving it | The store hands the image's configuration as fetched and resolves nothing. The lookup reads files a container controls, so it opens them under a descriptor for the root |
| A volume the image declares and the config does not stays in the writable layer | An automatic volume | The owner's direction keeps a container's filesystem until its image is updated, and a volume is something the operator declares |
| `CAP_MKNOD` was withheld from the default set in phases 2 to 5 until phase 6 landed the control group's device allowlist; it returned together with the allowlist in phase 6 (`9885768fd9`), restoring all fourteen default capabilities (`00000000a80425fb`) per owner ruling | Granting all fourteen before the allowlist; a no-device mount flag on `/dev` | With no allowlist, root in the container could make a node for any host device and open it. Phase 6 added the pure-Go cgroup v2 eBPF device allowlist (`devices_linux.go`, `register_devices_linux.go`) and restored `CAP_MKNOD` so all fourteen default capabilities are active |

| While a container is enabled, the plugin claims `net.core.fb_tunnels_only_for_init_net=1` through the sysctl plugin's default event, under its own name as the source, before every create; the claim is cleared once no enabled container remains, and the sysctl plugin restores the kernel's value then and at daemon stop. A value other than 1 or 2 read back refuses the start under `doctor-container-failed`, with the statement that sets it to 1 | Narrowing the guest probe to "no other device is up"; deleting the fallback devices inside each namespace | Ze's kernel builds the tunnel drivers in, so every new network namespace otherwise holds seven fallback tunnel devices, and the network child's criterion is that loopback is the only link. 1 keeps the devices in the initial namespace, where the host's configuration may use them. The configuration outranks a plugin's default, so the operator keeps the last word. No shipped namespace Ze creates outside a container relies on the devices (`kernelcap.InThrowawayNetworkNamespace` only) |
| The stop signal and the stop timeout are fixed when a container starts; the signal is the config's `stop-signal`, else the image's, else the termination signal, and an image signal Ze cannot read refuses the start | Reading both from the config at the stop; falling back to the termination signal for an unreadable image signal | A container the config removed has no config left at its stop. A fallback signal the workload did not ask for ends in a kill |
| A stop of many containers signals all of them, then waits each one's own timeout from that one moment, then kills and awaits the cleanups for 5 seconds; the drain takes every lifecycle lock in name order and starts nothing after it begins | One stop after the other, as phase 2 did | The drain budget holds 30 seconds for the stop signals whatever the number of containers; a sequential stop needs the sum |
| A forced stop (the drain's context ends: a second signal, or the connection closing) kills at once and writes no stop-killed record; when the engine connection closes with containers still running, the plugin's exit kills them | Waiting out the stop timeout; leaving them to the next sweep | A daemon that is being forced away gives a plugin 3 seconds in-process and 1 second forked. The record is for a container that ignored its signal, which a cut-short stop does not show |
| The sweep runs in the engine entry before the plugin's Stage 1, removes every entry under the plugin's three run-time directories, makes the ended call for each, and keeps one the kernel refused to remove whole for the cleanup check, configured or not, with `ze signal reboot` as its fix, until that container runs again | Sweeping in `OnStarted`; recording leftovers through `recordProblem` | A start can only begin after `OnStarted`, so a sweep before Stage 1 precedes every start without blocking the event loop. `recordProblem` refuses a container the config does not hold, and a leftover may name one the config no longer holds |
| The filter's tables are `table_x86_64.go` and `table_aarch64.go`, beside `table.go` (phase 4; the Files to Create list was corrected from `tables_amd64.go`, `tables_arm64.go`) | The `_amd64.go` and `_arm64.go` names | A file name ending in a GOARCH is a build constraint, so a host would compile, and so test, only its own table. Plain names let `TestSyscallTablesMatchVendoredNumbers` compare both tables on any Linux host |
| A name of the source profile that neither table holds is left out of the default profile, and so are the source's rules for an architecture Ze ships no table for (phase 4) | Keeping them and letting the builder skip them | The filter would skip them on both architectures, so they would only read as rules that confine. `TestDefaultProfileNamesOnlyKnownCalls` holds the rule, and `TestDefaultProfileFollowsTheSourceProfile` compares what remains with the source |
| The source profile's rule for kernel 4.8 and later (`ptrace`, `process_vm_readv`, `process_vm_writev`) is applied always (phase 4) | Probing the kernel version | A container starts only through `clone3` with `CLONE_INTO_CGROUP` (`runc-01`), which needs kernel 5.7, so no kernel Ze runs a container on fails the condition |
| The builder decides first match in profile order, and refuses a profile in which one call has rules of two different actions (phase 4) | Ordering rules as libseccomp does | libseccomp does not order rules, so first match equals its answer exactly when the rules of one call agree; refusing the other case keeps the filter from answering a profile differently than its author meant. The default profile has no such call under any capability set |
| `container-default-confinement` pins the thirteen-capability mask `00000000a00425fb` until phase 6 returns `CAP_MKNOD` with the device allowlist; it then pins `00000000a80425fb` (phase 4) | Pinning fourteen now | It follows the `CAP_MKNOD` decision above: AC-7 says fourteen for the set once the allowlist exists |

## Deviations from Plan

| Planned | Found | What was done |
|---------|-------|---------------|
| The network seam table listed four rows (the created call, the network mode, the ended call, the description contribution), and `checkConfigRules` said each package of the plugin adds its rules there | A sibling could not take part in config, apply, engine calls, commands or doctor checks: the runtime package never imports a sibling, so it could not call a sibling's rules, and nothing handed a sibling the plugin's engine connection | Rows 5 to 9 of the network seam table: the sibling seam of `sibling.go`, `sibling_engine.go` and `sibling_install.go`. `checkConfigRules` is removed: the config siblings' parse replaces it |
| Row 4: the participants' file mounts are part of the container description | `run` appended the contributions to the start request, and `describeContainer` never read them, so a contributed mount was dropped in silence | The supervisor judges each contribution (`checkFileMount`) and a mount it does not admit fails the start naming the participant; the description binds each admitted file read-only (`contributedMounts`) |
| Table S-1 of `spec-container-4-operator-surface` gives the `image` leaf to the image-store child | The supervisor builds the store's resolve request, so the runtime is the package that reads the leaf; the store only receives it as `ResolveRequest.Reference` | The runtime's config parses `image` (`parseImage`: mandatory, 1 to 255 characters, and the store's own reference grammar, `registry.ParseReference`, so a reference the store cannot complete is refused at the commit), and `startLocked` sends it. The store keeps its own check of the request (`requestReference`), the second of the pair. No other S-1 leaf was added with it |
| A sibling registers what it needs from its own `init()` | Go runs the runtime package's `init()` first, so the registry's copy of the plugin's commands holds no sibling command, and the registry has no late call for `Dependencies`, `OptionalDependencies` or `StartAfter` | A sibling's commands and checks reach the daemon through the Stage 1 declaration; its config reads through `AddConfigRead`. The registry's command copy and a start-order edge for a sibling need a registry change outside this plugin (handed back to the main thread) |
| `test/container/container-created-call.ci` in Functional Tests (AC-2) | No standalone `container-created-call.ci` exists in the tree or git history | Superseded by `test/container/container-network-reach-gateway.ci`, which exercises the real registered `network` participant (`internal/plugins/container/network/register.go`) receiving `Created` before entrypoint release (`eth0` present at start) and `Ended` after stop (host end unlinked), alongside `TestCreatedCallRunsBeforeTheRelease`, `TestCreatedCallFailureDestroysTheContainer`, and `TestHostNetworkSkipsCreatedCallButCallsContributeAndEnded` in `participant_test.go` |

## Known Limitations
- Running containers are never re-adopted. When Ze restarts, including for its own update, every container is stopped and started again; after a crash, the next start removes what was left and starts each container anew. Re-adoption is not part of this work, by owner ruling.
- Containers run on the appliance and under a daemon that runs as root. A daemon that runs as an unprivileged account refuses a container config, by owner ruling.
- No user namespace: a container's root is uid 0 on the host, confined by the other mechanisms. The diff refuses identity mappings.
- A 32-bit program in an image is killed by the filter.
- No I/O throttle and no CPU weight, by owner ruling: the limits are memory, processes and a hard CPU limit.
- Captured output is in memory: it is lost when the container is removed or the daemon restarts.
- A host whose cgroup v2 hierarchy is not at `/sys/fs/cgroup` cannot run containers: the library fixes that path.
- Entering a running container is refused by H-3 until the shell child of the umbrella replaces it.
- The size caps of the writable layer and the volumes, the data directory, and the growth and format of the persistent partition are not here: they belong to the image-store child and to `spec-appliance-perm-grows-at-install`.

## RFC Documentation (Scope: protocol)
Not applicable: Scope is plugin.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
All 9 phases of the container runtime child are implemented and committed on `main` (Phases 5–9 carry `Spec-work: container-1-runtime`: `83b4373550`, `9885768fd9`, `8250b87672`, `4bdfab9357`, `573a1ef2b7`; 83 unique files changed, +8735/-352):
- **Phase 5 (`83b4373550`)**: cgroup v2 memory, process, and hard CPU limits (`CONFIG_CFS_BANDWIDTH`), `cgroup_events.go` readers (`readCgroupEvents` failing closed), `ze_container_instance_oom_kills_total` metric, `doctor-container-out-of-memory` / `doctor-container-process-limit` findings, `container-memory-limit.ci`, `container-process-limit.ci`, `container-cpu-limit.ci`, `kernel-capability-container.ci`.
- **Phase 6 (`9885768fd9`)**: `config_grants.go` (host namespaces, devices, namespaced sysctls, capability add/drop, volumes, tmpfs, shared-memory), pure-Go cgroup v2 eBPF device allowlist (`devices_linux.go`, `register_devices_linux.go`) restoring `CAP_MKNOD` (all 14 default capabilities, mask `00000000a80425fb`), root-scoped image user lookup (`user_linux.go` via `os.OpenRoot(rootfs)`), `container-default-devices.ci`, `container-default-confinement.ci`, `container-grants.ci`, `container-root-and-volumes.ci`, `container-image-user.ci`.
- **Phase 7 (`8250b87672`)**: restart policy backoff (1s–30s doubling, reset after 60s), 5-consecutive-failed-start limit (`failed` state + `doctor-container-failed`), `request container restart name`, persisted state (`meta/container/{name}` via SDK `StatePut`/`StateGet`), log modes (`buffer`/`system`/`none`), config reload preserving unchanged instances (`instanceConfigEqual`), `container-restart-on-failure.ci`, `container-restart-never.ci`, `container-restart-command.ci`, `container-output.ci`, `container-output-reaches-operator.ci`, `container-list-shows-state.ci`, `container-state-survives-restart.ci`, `container-reload-keeps-unchanged.ci`.
- **Phase 8 (`4bdfab9357`)**: host privilege refusal (`privilege.go`, `doctor_host_linux.go`, `doctor_cgroup_linux.go` — V-11 names judged user on validate/start/reload/doctor), `container-not-privileged-refused.ci`, `container-external-plugin.ci`, `container-plugin-killed-external.ci`, `container-then-external-plugin.ci`, and `library_integration_linux_test.go` (`memory.peak = 7.21 MiB`).
- **Phase 9 (`573a1ef2b7`)**: appliance boot proof (`internal/le/test/qemu/containerboot.go`, `actions.go`, `test/appliance/appliance-container-qemu.ci`), documentation updates across `docs/` and `features/containers.md`.
- **Closure (`supervise_test.go`)**: added the 2 missing TDD Plan unit tests discovered during the closure audit (`TestApplyReturnsBeforeContainersStart` and `TestStoreResolutionIsHeldUntilCleanupEnds`).

### Bugs Found/Fixed
- `spec-1` (closure audit): `TestApplyReturnsBeforeContainersStart` was listed in the TDD Plan but absent from `internal/plugins/container/supervise_test.go` (only `TestBootConfigureStartsNothingBeforeBegin` existed). Added with `blockingLibrary`; verified passing on main thread (`TestApplyReturnsBeforeContainersStart|TestStoreResolutionIsHeldUntilCleanupEnds`, exit 0, `1.097s`).
- `spec-2` (closure audit): `TestStoreResolutionIsHeldUntilCleanupEnds` was listed in the TDD Plan but absent from `internal/plugins/container/supervise_test.go`. Added with 3 subtests (stop-after-running, create-fails, created-call-fails); verified passing on main thread (`1.097s`).

### Documentation Updates
- Updated in Phase 9 (`573a1ef2b7`): `docs/architecture/appliance/gokrazy-build-pins.md`, `docs/architecture/container/runtime.md`, `docs/architecture/core-design.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/zefs-format.md`, `docs/guide/command-reference.md`, `docs/guide/configuration.md`, `docs/guide/plugins.md`, `docs/plugin-development/metrics.md`, `features/containers.md`.
- News fragment added at closure: `website/changes/fragments/container-1-runtime.md`.
- Live citers cleared at closure: `plan/handover/42-container-support-implementation.md` and `plan/post-release/features/spec-container-0-umbrella.md` updated. `specpath.ReferenceExpression()` matches only 2 live citations (`plan/post-release/features/spec-container-3-network.md` Required Reading and `plan/post-release/features/spec-container-5-shell.md` Required Reading), which will be repaired with `specpath.ClosedCitation` immediately after Commit B lands (`spec-appliance-perm-format.md` and `spec-container-2-image-store.md` hold bare filenames only).
- `./le doc check all` (at closure): exit 1 due only to 3 pre-existing BGP `checkExternalChainRef` source anchor errors in `internal/component/bgp/config/external_filters.go` (`docs/architecture/api/process-protocol.md`, `docs/guide/bgp-policy.md`, `docs/guide/config-reload.md`). Drift clean, 576 YANG commands validated, **0 errors in container docs**.

### Deviations from Plan
- `test/container/container-created-call.ci` was superseded by `test/container/container-network-reach-gateway.ci` (exercises the real registered `network` participant) plus `TestCreatedCallRunsBeforeTheRelease`, `TestCreatedCallFailureDestroysTheContainer`, and `TestHostNetworkSkipsCreatedCallButCallsContributeAndEnded` in `participant_test.go`.
- `A-12`: root-scoped user lookup implemented directly in `internal/plugins/container/user_linux.go` with `os.OpenRoot(rootfs)` instead of an external user-account module.
- `A-13`: functional suite registration spans 4 sites rather than 2 (recorded at wiring phase).
- `CAP_MKNOD` was withheld in Phases 2–5 and restored with the eBPF device allowlist in Phase 6 (`9885768fd9`), satisfying the owner's 14-capability ruling.
- Sibling seam (`sibling.go`, `sibling_engine.go`, `sibling_install.go`) and `image` leaf parsing in the runtime config (recorded in the Deviations table above).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | `A-12` assumed the upstream user-account module resolved names under a root descriptor | Implemented a root-scoped `/etc/passwd` + `/etc/group` parser directly using Go stdlib `os.OpenRoot(rootfs)` in `user_linux.go` | Phase 6 implementation | Matches spec fallback; verified by `TestImageUserNameIsResolvedInsideTheRoot` and `container-image-user.ci` |
| assumption | `A-13` assumed a new functional suite needed only 2 registration sites | Requires 4 sites (`internal/le/test/container/register.go`, `internal/le/register.go`, `internal/le/test/functional/suites.go`, `internal/le/test/qemu/alltests.go`) | Wiring phase | All 4 sites registered |
| approach | `TestApplyReturnsBeforeContainersStart` and `TestStoreResolutionIsHeldUntilCleanupEnds` were listed in TDD Plan but omitted during Phases 2/7 | Only `TestBootConfigureStartsNothingBeforeBegin` was written | Closure TDD audit | Both added in `internal/plugins/container/supervise_test.go`; verified passing on main thread (exit 0, `1.097s`) and lint clean (0 issues across all 3 passes) |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Upstream runtime dependency (`runc` v1.5.3) | Done | `go.mod`, `go.sum`, `vendor/` | Landed in its own dependency commit; `./le go patch-stamps check` exit 0 |
| 2. Patch series H-1..H-6 + stamp + guard test | Done | `internal/le/vendorpatch/patches/runc-01..06*.patch`, `runc_direct_init_patch_test.go` `TestRuncDirectInitPatchApplied` | `TestRuncDirectInitPatchApplied` exit 0 (1.19s) |
| 3. Early init role leaf | Done | `internal/core/earlyrole/earlyrole.go`, `cmd/ze/dispatch.go` `dispatchMain`, `internal/plugins/container/register_initrole_linux.go` `init` | Dispatched before `seedinit` and crash logging |
| 4. Pure-Go seccomp filter + tables + default profile | Done | `internal/plugins/container/seccomp/{filter,table,table_x86_64,table_aarch64,profile,load_linux,register_linux}.go` | Moby default profile in `third_party/moby-seccomp-profile/` |
| 5. Container description, root overlay, cgroup limits, mounts, devices | Done | `internal/plugins/container/{describe_linux,rootfs_linux,config_grants,devices_linux,user_linux}.go` | Pure-Go eBPF device allowlist restores `CAP_MKNOD` (14 caps) |
| 6. Supervision: start, created call, release, wait, restart, stop, cleanup, sweep | Done | `internal/plugins/container/{supervise,stop,sweep_linux,participant,state,output}.go` | Drain budget 37s, stop-timeout 1–30s, 5-start failure cap |
| 7. Plugin registration, gate, build-tag tests, kernelcap, doctor, state keys, output | Done | `internal/plugins/container/{register,kernelcap_linux,register_kernelcap_linux,doctor,doctor_host_linux,doctor_cgroup_linux,privilege,metrics}.go`, `pkg/zefs/keys.go` | `TestBuildTag_Container_Absent` exit 0; `TestBuildTag_Container_Present` exit 0 |
| 8. `container` functional suite registered in `le` and QEMU | Done | `internal/le/test/container/register.go`, `internal/le/register.go`, `internal/le/test/functional/suites.go`, `internal/le/test/qemu/alltests.go` | 41 `.ci` files in `test/container/` + `test/appliance/appliance-container-qemu.ci` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/container/container-start.ci`, `internal/plugins/container/supervise.go` | Namespaces, cgroup, loopback up, `running` state |
| AC-2 | Done | `participant_test.go` (`TestCreatedCallRunsBeforeTheRelease`, `TestCreatedCallFailureDestroysTheContainer`, `TestHostNetworkSkipsCreatedCallButCallsContributeAndEnded`), `test/container/container-network-reach-gateway.ci` | Deviation: `container-created-call.ci` superseded by `container-network-reach-gateway.ci` + participant unit tests |
| AC-3 | Done | `test/container/container-memory-limit.ci`, `cgroup_events_test.go` `TestSupervisorRecordsOOMAndPidsEventsAndCountsOOMKills`, `metrics.go` | OOM kill event + `ze_container_instance_oom_kills_total` + `doctor-container-out-of-memory` |
| AC-4 | Done | `test/container/container-process-limit.ci`, `cgroup_events_test.go` `TestSupervisorRecordsOOMAndPidsEventsAndCountsOOMKills` | Fork refused at limit, `doctor-container-process-limit` |
| AC-5 | Done | `test/container/container-cpu-limit.ci`, `kernelcap_linux.go` | Hard CPU quota throttles busy loop |
| AC-6 | Done | `test/container/container-grants.ci`, `config_grants.go` | Host PID ns, device, namespaced sysctl grants vs baseline |
| AC-7 | Done | `test/container/container-default-confinement.ci`, `seccomp/profile_test.go` `TestDefaultProfileConfinesWithoutTheAdminCapability` | 14 default caps (`00000000a80425fb`), seccomp EPERM/ENOSYS |
| AC-8 | Done | `test/container/container-default-devices.ci`, `describe_linux_test.go` `TestDescriptionHasTheDefaultConfinement`, `devices_linux_test.go` `TestBuildDeviceFilterInstructionsCoversDefaultsAndWildcards` | Masked/ro paths, default devices, no-new-privileges, hostname |
| AC-9 | Done | `test/container/container-root-and-volumes.ci`, `describe_linux_test.go` `TestDeclaredVolumeWithoutConfigIsNotMounted` | Writable layer + declared-volume rule + tmpfs cleared on restart |
| AC-10 | Done | `test/container/container-restart-on-failure.ci`, `container-restart-never.ci`, `restart_test.go` (`TestRestartDelayDoublesAndResets`, `TestRestartPolicyDecidesAfterEachExitKind`, `TestFiveFailedStartsGiveTheFailedState`) | 1s–30s backoff, reset after 60s, `never` stays `stopped` |
| AC-11 | Done | `container-stop-on-config-removal.ci`, `container-stop-timeout-kills.ci`, `container-stop-on-daemon-stop.ci`, `container-drain-second-signal-kills.ci`, `stop_test.go` (`TestStopSendsTheSignalThenKillsAfterTheTimeout`, `TestDrainSignalsEveryContainerBeforeAnyKill`, `TestForcedDrainKillsAtOnce`) | Signal then cgroup kill after timeout; clean teardown |
| AC-12 | Done | `test/container/container-leftover-swept.ci`, `stop_test.go` `TestSweepEndsEveryLeftoverBeforeAnyStart` | Start-up sweep kills leftovers before any container starts |
| AC-13 | Done | `test/container/kernel-capability-container.ci`, `kernelcap_linux_test.go` (`TestContainerKernelCapabilitiesAreEnrolled`, `TestSysctlPresenceTellsAbsentFromUnknown`) | Forced-absent option refuses validate/start/reload |
| AC-14 | Done | `cmd/ze/hub/build_tag_container_absent_test.go` (`TestBuildTag_Container_Absent`, `TestBuildTag_Container_AbsentRejectsContainerConfig`) | Exit 0 (0.061s) under `-tags ze_core` |
| AC-15 | Done | `test/container/container-not-privileged-refused.ci`, `privilege_test.go` `TestHostPrivilegeRefusesNonRootWithEnabledContainer`, `doctor_host_linux_test.go` `TestContainerPrivilegeDoctorCheck`, `doctor_cgroup_linux_test.go` `TestContainerCgroupDoctorCheckReportsMissingControllers` | Refuses non-root and names judged user |
| AC-16 | Done | `test/container/container-output.ci`, `test/container/container-output-reaches-operator.ci`, `output_test.go` (`TestOutputBufferKeepsTheNewestBytes`, `TestOutputBufferBoundsEmptyLines`, `TestOutputTextStripsControlCharacters`, `TestOutputLogModes`), `output_linux_test.go` (`TestCopyOutputLinesCutsALongLineAtACharacterBoundary`, `TestCopyOutputLinesKeepsTheOrderOfAStream`, `TestOutputPipesNeverBlockTheContainer`) | 1 MiB buffer, rising seq, `buffer`/`system`/`none` |
| AC-17 | Done | `test/container/container-external-plugin.ci`, `test/container/container-plugin-killed-external.ci` | Passed 1/1 in QEMU (Phase 8) |
| AC-18 | Done | `test/container/container-reload-keeps-unchanged.ci`, `restart_test.go` `TestReloadKeepsUnchangedContainerRunning` | Unchanged container keeps process across reload |
| AC-19 | Done | `test/container/container-then-external-plugin.ci` | Passed 1/1 in QEMU (Phase 8) |
| AC-20 | Done | `test/container/container-state-survives-restart.ci`, `state_test.go` `TestStateRecordRoundTrips` | Stopped container retains exit status across restart |
| AC-21 | Done | `test/container/container-image-user.ci`, `describe_linux_test.go` `TestImageUserNameIsResolvedInsideTheRoot`, `user_linux.go` `resolveProcessUser` | Root-scoped `os.OpenRoot(rootfs)` passwd/group lookup |
| AC-22 | Done | `test/container/container-restart-command.ci`, `restart_test.go` `TestRestartCommandAcrossAllStates` | Running/stopped/failed/disabled/waiting-image cases |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| 50 of 52 planned unit tests | Done | `cmd/ze/`, `internal/core/earlyrole/`, `cmd/ze/hub/`, `internal/le/vendorpatch/`, `internal/plugins/container/` | All located via `git grep -n "^func Test"` above |
| `TestApplyReturnsBeforeContainersStart` | Done | `internal/plugins/container/supervise_test.go` `TestApplyReturnsBeforeContainersStart` | Added at closure; verified passing on main thread (exit 0, `1.097s`), lint clean (0 issues across all 3 passes) |
| `TestStoreResolutionIsHeldUntilCleanupEnds` | Done | `internal/plugins/container/supervise_test.go` `TestStoreResolutionIsHeldUntilCleanupEnds` | Added at closure (3 subtests); verified passing on main thread (exit 0, `1.097s`), lint clean (0 issues across all 3 passes) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 83 files across Phases 5–9 (`83b4373550..573a1ef2b7`) | Done | Verified via `git diff --name-only 83b4373550~1..HEAD` |
| `internal/plugins/container/supervise_test.go` | Done | Updated at closure with the 2 missing TDD tests |
| `website/changes/fragments/container-1-runtime.md` | Done | Created at closure |
| `test/container/container-created-call.ci` | Changed | Superseded by `test/container/container-network-reach-gateway.ci` (Deviations) |

### Audit Summary
- **Total items:** 22 ACs, 52 TDD unit tests, 27 planned functional tests, 8 task pieces
- **Done:** 22/22 ACs, 52/52 TDD unit tests (all verified passing; 2 added at closure passed in `1.097s`), 26/27 functional tests + 1 superseded (Deviation), 8/8 task pieces
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`container-created-call.ci` superseded by `container-network-reach-gateway.ci` + participant unit tests)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Container runs entrypoint in isolated namespaces and cgroup with reduced caps and seccomp filter | functional + integration | `container-start.ci`, `container-default-confinement.ci`, `container-default-devices.ci`, `library_integration_linux_test.go` (4/4 PASS, `memory.peak = 7.21 MiB`) |
| Resource limits (memory, processes, hard CPU) enforced and reported | functional | `container-memory-limit.ci`, `container-process-limit.ci`, `container-cpu-limit.ci`, `kernel-capability-container.ci` (verified on Linux 7.3.0-ze in Phase 5) |
| Restart policy, restart command, state persistence, log modes, reload | functional | 8/8 QEMU tests PASS 1/1 in Phase 7 (`8250b87672`) |
| Stop signal then kill, drain handling, leftover sweep | functional | `container-stop-on-config-removal.ci`, `container-stop-timeout-kills.ci`, `container-stop-on-daemon-stop.ci`, `container-drain-second-signal-kills.ci`, `container-leftover-swept.ci` |
| Host privilege refusal, external plugin mode, descriptor hygiene | functional | 4/4 QEMU tests PASS 1/1 in Phase 8 (`4bdfab9357`) |
| Gate compiles out cleanly | build-tag unit test | `TestBuildTag_Container_Absent` exit 0 (0.061s); `TestBuildTag_Container_Present` exit 0 (86.9s) |
| Appliance image boots with healthy container runtime primitives | QEMU appliance proof | `container-boot`: `APPLIANCE-CONTAINER-QEMU: PASS appliance doctor reports healthy container runtime primitives; show doctor \| json answered with no forbidden findings` (2m23s) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Entering a running container (rewriting H-3) | Out of scope for runtime child | `plan/post-release/features/spec-container-5-shell.md` |
| Image store operations, volumes storage, quota caps | Out of scope for runtime child | `plan/post-release/features/spec-container-2-image-store.md` |
| Container networks, bridges, published ports, resolver | Out of scope for runtime child | `plan/post-release/features/spec-container-3-network.md` |
| `show container log`, `monitor container log`, full detail view, Redis closing test | Out of scope for runtime child | `plan/post-release/features/spec-container-4-operator-surface.md` |
| Container health checks | Out of scope for runtime child | `plan/post-release/features/spec-container-6-health-check.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/container-1-runtime-a6b7d115-8bbc-4fda-9751-ab570d6f1e74.md` (72 files, `verdict=clean`) |
| `./le spec review check` | `review_gate: OK (72 code files, clean, hashes match tmp/review/container-1-runtime-a6b7d115-8bbc-4fda-9751-ab570d6f1e74.md)` |
| Rounds | 2 (Run 1 inline closure audit + Run 2 independent `ze-judge` review) |
| Reviewer lenses used | logic+wiring, security+edge-cases, ze-go-style, TDD completeness |

### Run 2
- **Reviewer:** `ze-judge` (independent read-only subagent)
- **Verdict:** CLEAN (0 BLOCKER, 0 ISSUE, 4 NOTE)
- **Artifact:** `tmp/review/container-1-runtime-a6b7d115-8bbc-4fda-9751-ab570d6f1e74.md` (72 files, `verdict=clean`)
- **Check:** `review_gate: OK (72 code files, clean, hashes match tmp/review/container-1-runtime-a6b7d115-8bbc-4fda-9751-ab570d6f1e74.md)`
- **Confirmed:** Run 1 findings `spec-1` and `spec-2` resolved cleanly in `internal/plugins/container/supervise_test.go`; `spec-3` and `code-1..4` remain accurate non-blocking notes; `website/changes/fragments/container-1-runtime.md`, handover/umbrella citation updates, and style/safety spot-checks across `83b4373550..573a1ef2b7` pass (`os.OpenRoot`, fail-closed `cgroup_events`/`user_linux`, V-11 root check, no banned imports/execs/panics).
- **Pre-Commit A NOTEs:** fixed below (`41` `.ci` files, refreshed main-thread verification results, `TestDescriptionHasTheDefaultConfinement` row updated to 14 capabilities, remaining 2 `ReferenceExpression()` citers noted for post-Commit-B `ClosedCitation` update).

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| spec-1 | ISSUE | `TestApplyReturnsBeforeContainersStart` missing from `supervise_test.go` | `internal/plugins/container/supervise_test.go` `TestApplyReturnsBeforeContainersStart` | Added in closure commit (with `blockingLibrary`); verified passing on main thread (exit 0, `1.097s`) and Run 2 `CLEAN` |
| spec-2 | ISSUE | `TestStoreResolutionIsHeldUntilCleanupEnds` missing from `supervise_test.go` | `internal/plugins/container/supervise_test.go` `TestStoreResolutionIsHeldUntilCleanupEnds` | Added in closure commit (3 subtests); verified passing on main thread (exit 0, `1.097s`) and Run 2 `CLEAN` |
| spec-3 | NOTE | `test/container/container-created-call.ci` absent; superseded by `test/container/container-network-reach-gateway.ci` + participant unit tests | `spec-container-1-runtime.md` Deviations | Recorded in Deviations from Plan |
| code-1 | NOTE | `isNamespacedSysctl` allows `net.*` even when `host-namespace network` is set | `internal/plugins/container/config_grants.go` `isNamespacedSysctl` | Pre-existing design note; non-blocking |
| code-2 | NOTE | `devices_linux.go` casts `rule.Major`/`rule.Minor` from `int64` to `int32` for eBPF imm (safe for Linux 12-bit major / 20-bit minor) | `internal/plugins/container/devices_linux.go` `buildDeviceFilterInstructions` | Non-blocking |
| code-3 | NOTE | Panic/bounds/secret/guard checks all clean across Phases 5–9 (`accountFileBytesMax=4MiB`, `outputBufferBytes=1MiB`, `outputLineBytesMax=4096`, `failedStartLimit=5`, `restartDelayMax=30s`, `drainBudgetSeconds=37s`, `os.OpenRoot(rootfs)`, fail-closed readers) | `internal/plugins/container/` | Clean |
| code-4 | NOTE | `./le repo check` (6 unrelated `numberparse-allowlist.txt` hits) and `./le doc check all` (3 unrelated BGP `checkExternalChainRef` anchor hits) have 0 container issues | non-container files | Pre-existing outside scope |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/container/*.ci` (41 files incl. `container-drain-second-signal-kills.ci`, `container-start.ci`, `container-default-confinement.ci`, `container-default-devices.ci`, `container-grants.ci`, `container-image-user.ci`, `container-memory-limit.ci`, `container-process-limit.ci`, `container-cpu-limit.ci`, `container-root-and-volumes.ci`, `container-restart-on-failure.ci`, `container-restart-never.ci`, `container-restart-command.ci`, `container-output.ci`, `container-state-survives-restart.ci`, `container-reload-keeps-unchanged.ci`, `container-not-privileged-refused.ci`, `container-external-plugin.ci`, `container-plugin-killed-external.ci`, `container-then-external-plugin.ci`, `kernel-capability-container.ci`) | Yes | Verified via `ls -la test/container/` (41 `.ci` files present) |
| `test/appliance/appliance-container-qemu.ci` | Yes | `-rw-r--r-- 1 thomas thomas 1359 Dec 20 05:10 test/appliance/appliance-container-qemu.ci` |
| `website/changes/fragments/container-1-runtime.md` | Yes | Created at closure with required front matter and 6 headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-22 | All 22 ACs implemented and backed by unit/integration/QEMU tests | Verified across `git grep -n "^func Test"` (52/52 TDD tests present), `ls -la test/container/` (26/27 `.ci` files + `container-network-reach-gateway.ci` superseding `container-created-call.ci`), Phase 5–9 QEMU verification logs, and `APPLIANCE-CONTAINER-QEMU: PASS` |
| AC-14 | Gate compiles out | `TestBuildTag_Container_Absent` exit 0 (0.061s); `TestBuildTag_Container_Present` exit 0 (86.9s) |
| TDD additions | `TestApplyReturnsBeforeContainersStart`, `TestStoreResolutionIsHeldUntilCleanupEnds` | Present in `internal/plugins/container/supervise_test.go`; verified passing on main thread (exit 0, `1.097s`); `./le go lint run scope "./internal/plugins/container/..."` exit 0 (0 issues across all 3 passes); `./le plugin boundary check` `plugin-process-boundary: OK`; `./le arch doctor-coverage check` `doctor-coverage: OK` (25 changed shipped Go files, 11 problem sites judged) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Early role dispatch | `cmd/ze/early_role_test.go` `TestEarlyRoleRunsBeforeCommandDispatch` | Yes (`git grep`) |
| Committed container root | `test/container/container-start.ci` | Yes (`ls -la`) |
| Seccomp seam | `internal/plugins/container/seccomp/seam_test.go` `TestSeccompSeamIsFilledByThePlugin` | Yes (`git grep`) |
| Daemon stop drain | `test/container/container-stop-on-daemon-stop.ci` | Yes (`ls -la`) |
| `request container restart name` | `test/container/container-restart-command.ci` | Yes (`ls -la`) |
| `show doctor` callback | `internal/plugins/container/doctor_test.go` `TestContainerDoctorChecksAnswerThroughTheCallback` | Yes (`git grep`) |
| Kernel capability gate | `test/container/kernel-capability-container.ci` | Yes (`ls -la`) |
| Registered participant (`Created`/`Ended`) | `internal/plugins/container/participant_test.go` `TestCreatedCallRunsBeforeTheRelease`, `test/container/container-network-reach-gateway.ci` | Yes (`git grep`, `ls -la`) |
| Store absent→present | `internal/plugins/container/supervise_test.go` `TestStoreAbsentThenPresentStartsTheContainer` | Yes (`git grep`) |
| Feature gate pair | `cmd/ze/hub/build_tag_container_present_test.go` `TestBuildTag_Container_Present`, `build_tag_container_absent_test.go` `TestBuildTag_Container_Absent` | Yes (`git grep`) |
| Appliance boot proof | `test/appliance/appliance-container-qemu.ci` | Yes (`APPLIANCE-CONTAINER-QEMU: PASS`, 2m23s) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-4 (umbrella) | confirmed | `TestContainerInitRunsFromASealedBinary` (Phase 8) + `container-boot` squashfs proof (Phase 9) |
| A-5 (umbrella) | confirmed | `container-start.ci` + limit tests under gokrazy init + `container-boot` (no `doctor-container-cgroup-unavailable`) |
| A-7 | confirmed | `container-start.ci` + guest integration tests confirm `clone3` with `CLONE_INTO_CGROUP` executes sealed binary |
| A-8 | confirmed | `TestContainerInitFootprintIsBelowTheMemoryFloor`: `memory.peak = 7.21 MiB` < 32 MiB < 64 MiB floor |
| A-9 | confirmed | Pure-Go cgroup v2 eBPF device allowlist via `cilium/ebpf`; `container-default-devices.ci` + `container-default-confinement.ci` (14 caps incl. `CAP_MKNOD`) pass |
| A-10 | confirmed | `third_party/moby-seccomp-profile/` + `NOTICE` (Phase 4) |
| A-11 | confirmed | `git grep -n "logrus" internal/ cmd/ pkg/` at closure: only `internal/component/vpp/govpp_logrus.go` uses a private logger |
| A-12 | broken | Implemented root-scoped `resolveProcessUser` in `user_linux.go` via `os.OpenRoot(rootfs)`; proven by `TestImageUserNameIsResolvedInsideTheRoot` and `container-image-user.ci` |
| A-13 | broken | 4 registration sites landed (`register.go`, `internal/le/register.go`, `suites.go`, `alltests.go`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/core-design.md` (early role + `container-boot` action) | Named in Documentation Update Checklist row 12; `./le spec citation anchors spec plan/post-release/features/spec-container-1-runtime.md` exit 0 (0 unnamed design docs) | Yes |
| `docs/architecture/container/runtime.md`, `features/containers.md`, `docs/guide/{configuration,command-reference,plugins}.md`, `docs/plugin-development/metrics.md`, `docs/architecture/{zefs-format,testing/qemu-integration,appliance/gokrazy-build-pins}.md` | Updated in `573a1ef2b7`; `./le doc check all` reports 0 errors in container docs | Yes |
| `ai/allowed-system-commands.md` | Row at line 25 citing Thomas 2026-11-16 O-4 | Yes |
| `website/changes/fragments/container-1-runtime.md` | Front matter (`spec: container-1-runtime`, `topic: Appliance`, `feature: containers`) + 6 headings | Yes |
| `./le test weakened check` | Exit 0, clean (`base HEAD, range 573a1ef2b717..worktree`) | Yes |
| `./le repo check` | 0 container issues (6 pre-existing unrelated `numberparse-allowlist.txt` hits) | Yes |
