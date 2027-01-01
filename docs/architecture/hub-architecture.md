# Hub Architecture

**Status:** Design aspiration, and the part that was built has since been removed.

The standalone orchestrator this document describes (`internal/component/hub/`,
which forked each plugin as `ze <name> --child`) was deleted on 2026-08-12.
`PluginManager` took over that job inside the one daemon in March 2026. The
orchestrator survived only as a second parser, reached by a config whose top
level held nothing but `plugin` and `env`. That parser accepted the word
`external` and refused `internal`. A config `ze config validate` accepted
therefore failed to boot. Read this document for the plugin model it describes,
not for the process model.

**Purpose:** Document the future architecture where `ze` acts as a central Hub orchestrating separate processes for BGP, RIB, GR, and third-party plugins.

---

## Vision

### What We're Building

A **plugin-based configuration system** where Ze acts as a central Hub orchestrating separate processes. Each plugin defines its own configuration schema using YANG, and the Hub routes configuration to the appropriate plugin. A plugin compiled into `ze` contributes its schema at build, and an external plugin at `ze start`, from its Stage 1 declaration (section 2 below).

### Why This Matters

| Goal | Benefit |
|------|---------|
| **Extensibility** | Anyone can write a plugin that adds config sections |
| **Type Safety** | YANG validates config before plugins see it |
| **Atomicity** | No partial config state; all-or-nothing startup |
| **Language Freedom** | Plugins can be Go, Python, Rust, shell scripts |
| **Debuggability** | Schema commands expose what config is valid |

### End State

```
# Third-party plugin adds its own config section
acme-monitor {
    endpoint "https://monitor.example.com";
    interval 30;
}

bgp {
    local-as 65001;
    router-id 1.2.3.4;
    peer transit-a {
        remote {
            ip 192.0.2.1;
            as 65002;
        }
    }
}
```

- YANG validates types, ranges, patterns
- Two-phase commit: verify all → apply all
- Hot reload: only changed blocks re-verified

---

## Implementation Progress

**Foundation already exists** (see commit `19b6564`):

| Component | Status | Location |
|-----------|--------|----------|
| Forked subsystem processes | ✅ Done | `cmd/ze-subsystem/main.go` |
| 5-stage protocol | ✅ Done | `internal/component/plugin/registration.go` |
| Bidirectional pipe communication | ✅ Done | `SubsystemHandler`, `Process` |
| Command routing to processes | ✅ Done | `SubsystemManager.FindHandler()` |
| Dynamic command registration | ✅ Done | `declare cmd <name>` in protocol |
<!-- source: internal/component/plugin/registration.go -- 5-stage protocol -->
<!-- source: internal/component/plugin/process/ -- Process management -->

**Still needed for full Hub Architecture:**

| Component | Status | Description |
|-----------|--------|-------------|
| YANG schema registration | ✅ Done | `declare schema` message type in registration.go |
| Config priority | ✅ Done | `declare priority` + Priority field in Schema |
| Verify/Apply protocol | ❌ Needed | Add `config verify`, `config apply` |
| Handler path routing | ✅ Done | SchemaRegistry.FindHandler (longest prefix) |
| libyang integration | ❌ Needed | For YANG validation |
| Live/Edit config query | ❌ Needed | `query config live/edit path "..."` |

---

## Overview

Ze will evolve to a Hub-based architecture where all subsystems are separate processes communicating via pipes. This enables:

- Third-party plugins that extend configuration schema
- Clean separation of concerns
- Independent development and testing of subsystems
- Language flexibility for plugin authors

```
ze start config.conf
      │
      ▼
┌─────────────────────────────────────────────────────────────────────────┐
│                              ze (Hub)                                    │
│                                                                         │
│   ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐   │
│   │   Schema    │  │   Config    │  │   Router    │  │     API     │   │
│   │  Registry   │  │   State     │  │             │  │    Layer    │   │
│   └─────────────┘  └─────────────┘  └─────────────┘  └─────────────┘   │
│                                                                         │
└───────────────┬─────────────────────────┬─────────────────────────────┘
                │                         │
        pipes   │                         │   pipes
                │                         │
                ▼                         ▼
         ┌───────────┐ ┌───────────┐ ┌───────────┐ ┌───────────┐
         │    BGP    │ │    RIB    │ │    GR     │ │  Third    │
         │  Plugin   │ │  Plugin   │ │  Plugin   │ │  Party    │
         └───────────┘ └───────────┘ └───────────┘ └───────────┘
```

---

### The hub owns the shared singletons

<!-- source: cmd/ze/hub/main_system.go -- newResolvers, registerPluginDNSResolver -->

Some resources must exist exactly once in the daemon, and the hub is where they
are built. The DNS resolver is the worked example: `newResolvers` constructs one
`resolve.Resolvers` at startup, and the hub then publishes it to each consumer
that needs it.

`resolvecmd.SetResolvers` publishes it to the show commands.
`registerPluginDNSResolver` publishes it to the plugin RPC layer, so a plugin
asking for a name is answered from the same resolver and the same cache that
`show dns cache` reports. The two calls sit together on purpose: separating
them is how a second cache appears, and a plugin building its own resolver
would double the query load upstream and give the two copies different views of
the same TTL.

A plugin can call `resolve-dns` from `OnStarted`. Before `Engine.Start` launches
plugins, the hub installs both handlers and calls `Prepare` to supply the
router's configured and learned servers to the shared resolver in memory without
touching `resolv.conf`. Once the engine starts and the PID file succeeds, the
hub calls `Configure`, which on non-appliance Linux hosts writes
`resolv-conf-path` when configured for other programs (Ze itself never reads or
uses `resolv.conf`, and writing is compiled out on the appliance). On any exit
the hub stops the plugin server before removing the resolver watch and closing
the cache.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: internal/component/config/system/resolv.go -- Prepare, Configure, flush -->

The publication goes through the process-wide registration in
`internal/core/network` (`network.RegisterDNSClient`) rather than a field on
the plugin server, because that package's component boundary admits `aaa` and
`audit` and nothing else, and the shared dialer reads the same registration.
The hub is the one place authorized to carry both sides.

---

## Design Principles

### 1. Single Entry Point

`ze start <config-file>` starts everything. The config file determines what gets started. (A bare `ze <config-file>` was removed from the CLI and is rejected with `unknown command`.)

### 2. Plugins Define Their Own Schema

An internal plugin's YANG module is registered at build and is part of the
schema the config is parsed with. An external plugin sends its YANG text in its
Stage 1 declaration, and the daemon reads that declaration before it parses the
full config: at `ze start` the module is joined to the compiled-in set, so a
third-party plugin extends the configuration schema without rebuilding Ze. The
order is the one "Startup Flow Diagram" draws, and "What the daemon does at
start" under it names the code.

With no daemon running, an external plugin cannot serve commands (owner
ruling, Thomas, 2026-11-16: "plugin command requiring external plugins which
can not be started from the code when no daemon is running to pass it to are
not available, for command built-in then yes you should run them as we can
look them up in the yang hardcoded in the binary").

An offline command can still validate a configuration that includes an
external plugin. For such a file, `ze config validate` asks the running Ze
first. If no daemon answers, `config.SchemaWithDeclaredPlugins` uses the
first pass to identify the external programs. Each runs in declaration mode
and exits after sending its Stage 1 declaration. Ze joins the returned YANG
modules and checks each plugin's requested sections before the full parse.
Ze then checks references and resolves the values the plugin would receive
from that same configuration. Validation invokes neither configure nor
verify. A failed query or join stops validation. The running daemon uses
the declarations it already holds.
`docs/architecture/config/yang-config-design.md`, "Who publishes", holds the
cases.
<!-- source: internal/component/config/declared_schemas.go -- SchemaWithDeclaredPlugins -->
<!-- source: internal/component/config/yang/publish.go -- ModuleSetFixed -->
<!-- source: cmd/ze/hub/declared_plugins.go -- joinDeclaredPlugins -->
<!-- source: internal/component/config/yang_schema.go -- PublishExternalModules -->

### 3. Hub Validates Against Combined Schema

The Hub validates the config file against the schema of every compiled-in
module (see section 2 for external plugins). This enables:

- Type validation (ranges, patterns, enums)
- Semantic validation via verify/apply protocol

Ze checks leafref, identityref and instance-identifier values: a leafref or
instance-identifier with require-instance true must refer to an instance the
whole config holds, or to a leaf whose default is in use (under an absent
non-presence container, or in the case of a choice that is in effect, RFC 7950
Section 7.6.1), and an identityref must name an identity derived from its base.
A case is in effect when it alone holds data, or when no case does and it is
the default case; with data in two cases of one choice, no case's default is
in use. Values compare in canonical form, so an integer `01` equals `1` and a
decimal64 `1.50` equals `1.5`.
The instance check is one walk over every section
(`Validator.ValidateReferences`). It enters only the schema subtrees that hold
a reference, resolves each leafref type once, indexes the instances a path
reaches once per start node, and reads a list a key predicate selects in
through an index of its key values, built once per list and key, for a list of
one key or of several. Its cost grows linearly with the config. A
position predicate (`[2]`) counts entries in the order the config holds them.
A failure is a `reference` error (diagnostic `config-yang-reference`) naming
the value, the path, and what to configure, and the editor's commit reports it
for every section, bgp included. The failures are listed sorted by path, the
same order on every run.
<!-- source: internal/component/config/yang/validator_instance.go -- ValidateReferences -->
<!-- source: internal/component/config/yang/validator_default.go -- defaultInUse, CaseInEffect -->
<!-- source: internal/component/cli/validator.go -- editorReportsSectionFailure -->
<!-- source: internal/component/config/yang/compiled_identity_validation.go -- validateIdentityref -->

### 4. Verify Before Apply

Configuration changes go through two phases:

1. **Verify** - Plugin validates proposed change (can reject)
2. **Apply** - Plugin applies validated change (after all verify pass)

---

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The hub owns Stage 2 AAA and SSH startup uniformly through `setupHubManagement` and `OnManagementReady`, regardless of whether BGP is configured. | cmd/ze/hub/main.go runYANGConfig, cmd/ze/hub/infra_setup.go setupHubManagement startHubManagement installHubAAADispatch | verified: traced Stage 2 management callback and removed BGP branch | 2026-12-16 |
| A startup runner failure triggers manager cleanup. On success the engine starts its subsystems and releases the ready callback after the last one. | internal/component/plugin/manager/startup_runner.go startAll, internal/component/engine/engine.go Start, cmd/ze/hub/ready_announcement.go announceReadyAfterSubsystems | verified: traced the error and success paths from the runner to the engine callback | 2026-12-13 |
| The plugin server calls `SpawnMore` on the phase before it waits at a tier barrier. | internal/component/plugin/server/startup.go runPluginPhaseWithin | verified: checked the call order before tier processing | 2026-12-13 |
| Hard setup failures can name plugins that have no registration. | internal/component/plugin/registry/setup.go SetupResults HardSetupFailures | verified: compared the setup records with the registered names | 2026-12-13 |
| systemd starts a service again when its main process ends with a status listed in `RestartForceExitStatus`, whatever `Restart` says. It assembles the environment of each process it starts from its own configuration, the unit file, the files the unit names and PAM. What the ended process had set in its own environment is not one of these sources. | https://github.com/systemd/systemd v257 man/systemd.service.xml RestartForceExitStatus, https://github.com/systemd/systemd v257 man/systemd.exec.xml Environment Variables in Spawned Processes | verified: both passages of the manual read at that tag. The code of systemd was not read, and nothing was run | 2026-12-23 |

<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/ready_announcement.go -- announceReadyAfterSubsystems -->
<!-- source: internal/component/plugin/manager/startup_runner.go -- startAll -->
<!-- source: internal/component/engine/engine.go -- Start -->
<!-- source: internal/component/plugin/server/startup.go -- runPluginPhaseWithin -->
<!-- source: internal/component/plugin/registry/setup.go -- SetupResults, HardSetupFailures -->

## Startup Sequence

### Management before routing

The [startup ruling](../../plan/records/ruling-essential-services-hold-boot.md#startup-order-2026-12-13)
sets the [configuration apply order](config/apply-ordering.md#management-and-routing)
on boot, recovery and live commits. Plugin processes may start in any
order their dependencies allow. Skip unchanged work.

| Order | Configuration | When Ze may proceed |
|-------|-------------|---------------------|
| 1 | Interfaces | Configure the management interface and its address, including DHCP when configured. |
| 2 | SSH | The hub prepares authentication, authorization and accounting, applies the configured access restrictions and starts the configured listener. Start without waiting for VPP firewall programming. Skip a disabled or blocked SSH service. |
| 3 | Routing protocols | Apply eligible protocol changes in routing priority order. Begin the first immediately and space subsequent applies one second apart. |

<!-- source: plan/records/ruling-essential-services-hold-boot.md -- Startup order, 2026-12-13 -->

[SSH admission](../../plan/records/ruling-essential-services-hold-boot.md#ssh-while-vpp-is-pending-2026-12-13)
is local to the service. While VPP is connecting, an allowed source can
log in over a reachable management interface. SSH rejects a denied source
from the first connection. If its configured source list cannot be built,
[service blocking](../../plan/post-release/features/spec-service-source-access-lists.md)
keeps SSH down, including the ephemeral listener. Report the failed service.
The [VPP firewall](firewall/fw-6-firewall-vpp.md#links-wait-for-their-acls)
keeps each link that Ze sets up down until its ACLs are installed, PPPoE
sessions included. Two cases are outside this: a link that is already up when
Ze connects to an external VPP stays up and is filtered from the first firewall
apply on, and while the firewall plugin restarts, links that are already up stay
up without rules. A pending backend is distinct from a failed plugin startup.
SSH needs no firewall plugin.
<!-- source: plan/records/ruling-essential-services-hold-boot.md -- requirement 15 -->

The hub owns SSH throughout. Applying BGP configuration must leave an
existing SSH session connected. [Plugin failure handling](core-design.md#plugin-failure-decisions)
remains unchanged.
<!-- source: plan/records/ruling-essential-services-hold-boot.md -- requirement 13 -->

[Routing priority](../../plan/records/ruling-essential-services-hold-boot.md#routing-priority-2026-12-13)
comes from `rib distance` in the configuration file. Apply changes to the eligible
protocol with the lowest distance first. For omitted values, use the same
YANG defaults as route selection. For BGP, use `rib distance ebgp` (default 20)
when any eBGP peer is configured, and `rib distance ibgp` (default 200) when
only iBGP peers are configured. With both protocols ready, Ze normally
configures OSPF (110) before IS-IS (115). This example puts IS-IS first
and also gives its routes preference over OSPF routes for the same prefix.

```text
rib {
    distance {
        isis 90;
    }
}
```

<!-- source: internal/component/config/rib_distance.go -- ResolveRIBDistances -->
<!-- source: internal/component/bgp/config/distance_key.go -- ResolveBGPDistanceKey -->
<!-- source: internal/component/sysrib/sysrib.go -- parseAdminDistanceConfig -->
<!-- source: internal/component/sysrib/yang/ze-rib-conf.yang -- container distance -->

[Leave one second between routing configuration changes](../../plan/records/ruling-essential-services-hold-boot.md#stagger-routing-starts-2026-12-13).
In the example above, Ze configures IS-IS immediately after SSH.
It begins applying OSPF configuration one second later if its prerequisites are ready, even if IS-IS
is still initializing and has installed no routes. This gives preferred
routes a chance to reach the RIB first and can avoid replacing routes.
It does not guarantee arrival order. Keep the existing startup timeouts.
<!-- source: plan/records/ruling-essential-services-hold-boot.md -- requirement 16 -->

### Current implementation

Boot runs one hub-owned management path regardless of whether BGP is configured.
`runYANGConfig` calls `setupHubManagement`, which registers
`hubManagementOwner.Start` as the plugin server's Stage 2 `OnManagementReady`
callback. During Stage 2, `hubManagementOwner.Start` runs `startHubManagement`
and installs live AAA dispatch through `installHubAAADispatch`. The former
BGP-versus-standalone branching (`hasBGPBlock`, `sshBuildStandalone`, and
`installNoBGPAAADispatch`) is deleted.

`runPluginStartup` partitions selected plugins with `partitionBootStages`:

1. **Stage 1 (Interfaces):** Plugins declaring `ApplyStageInterface`
   (`interface`, `iface-dhcp`) and their transitive dependencies handshake and
   configure addresses first.
2. **Stage 2 (Management):** `OnManagementReady` runs `startHubManagement`. It
   builds AAA, enforces SSH source access control, and binds the SSH listener.
   It does not wait for VPP firewall programming or routing protocols. SSH
   lifetime binds strictly to the plugin server stop hook. An SSH listener in a
   named network instance opens on the VRF device that Stage 1 made. If the
   device is gone by then, that listener waits for it and the others serve.
   `runYANGConfig` starts the one follower of these devices
   (`startListenerFollower`) before this stage, and stops it after the servers
   ([how a listener follows its device](bfd.md#a-listener-follows-the-vrf-device-of-its-instance)).
3. **Stage 3 (Remaining plugins and staggered routing activation):** Remaining
   plugins complete their 5-stage handshakes. Deferred routing protocols hold
   active sessions and sockets behind `OnRoutingActivate`. Once handshakes
   finish, `activateBootRoutingPlugins` resolves each protocol's `rib distance`
   key and sends `routing-activate` in ascending `(distance, name)` order with
   a one-second start-to-start stagger driven by `clock.Clock`.

The narrowed `infraSetup` hook no longer constructs SSH or AAA. When a BGP
reactor starts during Stage 3, `infraSetup` only attaches graceful-restart
lifecycle callbacks, lazy login warnings, and response formatting through
`hubManagementOwner.AttachReactor`.

The hub binds plugin startup as the plugin manager's runner before
`Engine.Start`. `startAll` joins all three boot stages before the engine starts
registered subsystems. Single-slot `Coordinator.OnPostStartup` is retired. Every
deferred routing protocol (BGP, OSPF, IS-IS, static, RSVP-TE) activates through
the uniform `OnRoutingActivate` callback.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/listener_follow.go -- startListenerFollower -->
<!-- source: cmd/ze/hub/infra_setup.go -- setupHubManagement, hubManagementOwner.Start, hubManagementOwner.AttachReactor, startHubManagement, installHubAAADispatch, infraSetup -->
<!-- source: internal/component/plugin/server/startup.go -- runPluginStartup, signalStartupComplete -->
<!-- source: internal/component/plugin/server/routing_activate.go -- SetOnManagementReady, partitionBootStages, activateBootRoutingPlugins -->
<!-- source: internal/component/plugin/manager/startup_runner.go -- startAll -->

### Build flavors

The repository defines five shipped build flavors in
`internal/le/repo/compiles/matrix.go` (`buildMatrix`), verified by
`./le repo compiles check`:

| Flavor | Build tags | Target | Role |
|--------|------------|--------|------|
| `distro` | `ze_core ze_distro` (+ feature gates) | `./cmd/ze` | Standard `bin/ze` daemon build |
| `appliance` | `ze_core ze_appliance` (+ feature gates) | `./cmd/ze` | On-device binary packed into the gokrazy appliance image |
| `setup` | `ze_setup` | `./cmd/ze` | `bin/ze-setup` (`setup_dispatch.go` disjoint dispatch) |
| `host` | `ze_core ze_setup` | `./cmd/ze` | `bin/ze-host` build driver carrying `ze appliance ...` |
| `installer` | `ze_installer` (`GOOS=linux`) | `./cmd/ze-installer` | Linux-only installer initrd PID 1 |

<!-- source: internal/le/repo/compiles/matrix.go -- buildMatrix, Flavors -->

The boot order is:

1. Stage 1 interface plugins configure addresses, Stage 2 `OnManagementReady`
   starts hub AAA and SSH, Stage 3 remaining plugins handshake and freeze
   registries, and `activateBootRoutingPlugins` activates routing protocols in
   ascending `rib distance` order with a one-second start-to-start stagger.
   `StartAll` then returns.
2. The engine starts each registered subsystem, in registration order.
3. The plugins are told that the daemon started: the `post-startup` callback,
   which a plugin handles in `OnAllPluginsReady`.

Step 3 comes last because a subsystem registers its commands when the binary
loads and answers them only once it has started. A plugin told that everything
is ready before step 2 could dispatch such a command and be refused with
"subsystem not running". The hub therefore holds the callback in the plugin
server before the plugins start (`HoldPostStartup`) and binds its release to
`Engine.OnStarted`, which `Engine.Start` runs after its last subsystem
started. A start that fails never releases it, so a daemon that is rolling
its start back tells no plugin that it is ready. The engine names no subsystem
and no plugin for this: it runs one callback.
<!-- source: cmd/ze/hub/ready_announcement.go -- announceReadyAfterSubsystems -->
<!-- source: internal/component/engine/engine.go -- Start, OnStarted -->
<!-- source: internal/component/plugin/server/poststartup.go -- HoldPostStartup, releasePostStartup -->
<!-- test: internal/component/engine/started_callback_test.go TestStartRunsStartedCallbackAfterEverySubsystem -->
<!-- test: internal/component/plugin/server/poststartup_hold_test.go TestHeldPostStartupWaitsForItsRelease -->

The hold does not gate an operator. The CLI, SSH, the web UI and the API
dispatch as soon as the plugin startup completes, so an operator command can
still reach a subsystem in step 2. The held fan-out is the one fact true in
that window, and `Server.SubsystemsStarting` reports it. A subsystem command
that finds no service answers through `SubsystemAbsence`, an operator error
whose first line stays `<subsystem>: subsystem not running`:

| Phase | Why | Fix |
|-------|-----|-----|
| Step 2 still running | ze is still starting its subsystems; a configured subsystem answers once started, so run the command again | The subsystem's status command (`show l2tp`, `show pppoe`) |
| Every subsystem started, and this one refused to start | It is configured and could not start; `ze doctor` reports why and names the fix | `ze doctor` |
| Every subsystem started | The subsystem's own reason: not configured, idle, its block refused at start (`ze doctor` names why), or ze stopping | The config that enables it (`set l2tp enabled true`, then a restart; `set pppoe enabled true`) |
| No server to ask | ze cannot tell the two apart, then the subsystem's reason | The config that enables it |

Each subsystem declares its own reason and fix, because only it knows how it
is enabled. The engine publishes a service before it releases the hold, so a
handler can read no service just before the publish and the phase just after
the release. The answer therefore reads the service again once the phase says
started, and a service found then is answered as a start still settling.

The mark behind the second row and the finding of `ze doctor` are cleared
together when the hub starts again in the same process, so no answer sends the
operator to an empty report.

A start that leaves a refused block out also keeps the configuration as it was
written, so `show health` still has the row of the service it took down. An
accepted reload ends that record.
<!-- source: cmd/ze/hub/start_omission.go -- recordStartOmission -->
<!-- source: internal/component/plugin/dispatch/subsystem_absence.go -- SubsystemPhaseOf, SubsystemAbsence -->
<!-- source: internal/component/plugin/server/subsystem_absence.go -- SubsystemsStarting -->
<!-- source: internal/component/plugin/dispatch/subsystem_refusal.go -- SetSubsystemStartRefused, SubsystemStartRefused, ResetSubsystemStartRefused -->
<!-- source: cmd/ze/hub/service_not_started.go -- resetServicesNotStarted -->
<!-- source: internal/component/l2tp/service_absence.go -- serviceAbsence, ServiceUnavailableResponse -->
<!-- source: internal/component/l2tp/pppoe/cmd/pppoe.go -- serviceAbsence -->
<!-- test: internal/component/plugin/server/subsystem_absence_test.go TestSubsystemAbsenceWhileStartingNamesTheStatusCommand -->
<!-- test: internal/component/plugin/server/subsystem_absence_test.go TestSubsystemAbsenceAfterRefusedStartNamesDoctor -->
<!-- test: internal/component/l2tp/cmd/l2tp_unavailable_test.go TestL2TPCommandWhileStartingNamesTheStatusCommand -->

### Store ownership and configuration authority

The daemon owns one writable tree at `<config-folder>/database/` until exit.
`resolve.StorageFor` selects the explicit file's folder, then `ze.config.dir`,
then the default config folder. `ze start <file>` creates an absent tree and
refuses a blob, invalid permissions, corruption or another owner. A bare start
opens an existing store. Appliance first boot explicitly imports its seed through
`gokrazyAutoInit`; the importer also retires the seed and recovers interrupted imports.

### Boot effects

After host tuning and before the trend monitor starts, the hub runs the boot
effect every registered plugin declared (`Registration.BootEffect`), once, in
plugin name order, with the config text the daemon started from and the name
it read that text from. An effect never reads the source again, because a `-`
source is a stdin the daemon has already consumed. A later call runs nothing,
so a reload never repeats one. Crash capture uses it to harvest the kernel's
crash records at daemon start; the hub names no plugin for it.
<!-- source: cmd/ze/hub/main.go -- registry.RunBootEffects call -->
<!-- source: internal/component/plugin/registry/boot.go -- RunBootEffects -->

### Work before the first plugin phase

A plugin can own work that must be done before any plugin runs. It declares it
as `Registration.BeforeStart`. The plugin server calls the hook of each
registration the startup set selects, once each, in plugin-name order, before
Stage 1. The hook receives the lowered configuration, the daemon's store and the
event bus. It runs in the daemon process, also when the plugin itself runs in a
process of its own.

The hook cannot refuse the start: it reports its own failure, and the start goes
on. It returns a function that ends what it left running, or nil. The server
calls that function when it stops, after the plugins ended, and also when a phase
failed after the hook. When the server is already stopping, it calls the function
at once and no further hook.

A start that is refused because a plugin's dependency is missing calls no hook.
A reload calls none, and a plugin that only an unclaimed address family loads is
selected too late for one.
<!-- source: internal/component/plugin/registry/before_start.go -- BeforeStartInput -->
<!-- source: internal/component/plugin/server/before_start.go -- runBeforeStart, beforeStartRegistrations -->
<!-- test: internal/component/plugin/server/before_start_test.go TestBeforeStartRunsBeforeFirstPhase, TestBeforeStartEndsWorkOfAStoppingServer -->

`bgp` declares the hook. It uses up the graceful restart record, the only place a
start does so, and keeps what it learned for the first reactor. The record says
two separate things: whether BGP ran with graceful restart on this database
before, and the grant of a planned restart when one is still valid
(`docs/architecture/storage-backends.md`, "BGP graceful-restart permission"). The
first makes the start a restarting one, whatever ended the last run and however
long ago. The reactor reads it as `RestartingStart`. The retained routes follow the
grant alone. The Forwarding State bit follows the grant and what the hook learned: a
valid record, the families whose forwarding table every FIB writer of this start which
programs it keeps (`FamilyPreserved`), and the recorded routes that are missing from
that forwarding table (`Lost`). Unicast and labeled unicast of one address family use one
table, so a missing route counts for both. The bit ends with
the wait that the hook started: `StaleState` answers `StaleSelectionOver` for a family
once the table below ended it, and always `StaleNeverWaited` where `max-delay` is 0. When
the end of one of these two families removes a stale route, `StaleState` answers
`StaleTableSwept` for the other one, which still waits. It does so before the first route
goes, so no OPEN claims a table that is being swept. The
log names each of the three in its own words. A reload that gives a named instance
another table drops the grant of that instance. One that makes its VRF device
again, undone or not, leaves the grant and clears the bit there: the reactor asks
`networkinstance.InstanceForwardingPreserved` for each OPEN.
<!-- source: internal/component/bgp/reactor/peer_gr_flags.go -- forwardingStateKept -->
<!-- source: internal/component/bgp/retainedroutes/start.go -- StaleState, Lost -->
<!-- source: internal/component/bgp/retainedroutes/wait.go -- familyComplete, staleState -->
<!-- test: internal/component/bgp/retainedroutes/start_test.go TestLostRouteCountsForEveryFamilyOfItsTable, TestFamilyEndCountsForTheOtherFamilyOfItsTable -->
<!-- source: internal/component/bgp/reactor/instance_reconcile.go -- reconcileInstanceWithJournal -->
<!-- source: internal/component/bgp/reactor/operation.go -- ensureInstanceForOperation -->

A later reactor of the same daemon asks the storage owner itself and puts no route
back. The record is running by then, so when the first BGP ran with graceful
restart, the later one is a restarting start with no grant.

The hook puts the retained routes of the default instance back in the Loc-RIB as
stale candidates, before a route of another protocol can arrive. It does so for a
route the forwarding planes still hold (`registry.ForwardingStateHeld`), and only
where `update-delay max-delay` defers route selection. A recorded route they no
longer hold is noted as missing. The routes of a named instance wait until BGP is
configured, because only then is it known whether the device of the instance
outlived the restart. So does a route of the default table that redirects into a
named instance. When the device was made again, all of them are missing.

At every start that can defer, the hook also tells `fib-kernel` to hold its sweep:
for each network instance, for the longest `max-delay` plus 30 seconds. Where
`max-delay` is not written, a restarting start counts 120 seconds
(`DefaultMaxDelay`) and any other start counts none. The hook runs before a plugin
can say that a peer has graceful restart, so the reactor can decide a shorter bound
later: it does so once, before its first peer starts, and tells the hook the
longest one (`BoundsDecided`). The wait
then ends in one of these ways, and each one removes the stale candidates it
covers and clears the note of its instance:

| What happens | What ends |
|--------------|-----------|
| `bgp-rib/family-selection-complete` | One address family of one instance. The note stays |
| `bgp-rib/selection-complete` | One instance |
| The longest bound is zero when the reactor starts its peers | Every instance |
| The timer: the longest bound plus 30 seconds, from the hook, and again from the start of the peers | Every instance |
| The server stops | Every instance |

`bgp-rib` sends both events for every network instance, one with no `bgp` block
included. An instance that imports routes of another one is complete only when
that one has released too (`docs/architecture/plugin/rib-storage-design.md`,
"When a family and an instance are complete").
<!-- source: internal/component/bgp/retainedroutes/start.go -- BeforeStart, TakeStart, WithoutHook, RanBefore, JudgeNamedInstances -->
<!-- source: internal/component/bgp/reactor/restart_start.go -- RestartingStart -->
<!-- source: internal/component/bgp/retainedroutes/wait.go -- deferralBounds, startWait, familyComplete, instanceComplete, boundsDecided, expired -->
<!-- source: internal/component/bgp/plugin/register.go -- applyStartupGRMarkers -->
<!-- test: internal/component/bgp/retainedroutes/rfc4724_start_test.go TestStartHookSeedsOnlyHeldPrefixes -->
<!-- test: internal/component/bgp/retainedroutes/start_test.go TestRetainedStaleSweepOnEventsAndTimer, TestStartHookNotesDeferralForKernelSweep, TestRestartingStartNeedsNoWindow -->
<!-- test: internal/component/bgp/config/restarting_start_test.go TestCutOffRunMakesARestartingStart, TestSecondBGPStartAsksTheStorageOwner -->
<!-- test: internal/component/bgp/plugin/retained_instance_test.go TestNamedInstanceSeedNeedsItsDeviceAndTable -->
<!-- test: internal/component/bgp/config/retained_routes_test.go TestStartConsumesTheRecordOnce, TestStartHookHandsRecordValidFact -->

The launch records a `ConfigSource` on the shared storage handle. Explicit-file
starts always read that file and refresh stored history; bare starts read the
stored active version. Reload, archive and BGP readers retain that decision,
with one boot-upgrade exception for archiving: when startup excludes an invalid
`system/archive[*]` block (`LoadConfigForStart`), manual and scheduled
archiving for that generation serialize and back up the accepted post-evolution
running configuration snapshot once (with sensitive leaves `$9$`-encoded,
naming the omitted entry in manual diagnostics, and leaving the raw file or
stored input untouched for repair) rather than rereading the rejected source.
A failed reload retains that snapshot and its omissions; a clean reload that
applies and promotes durably replaces the generation and returns archiving to
the startup-selected source. Both shutdown and reload replacement drain
in-flight manual archive reads and scheduled runs before releasing or replacing
the borrowed store. An SSH or web commit stages a candidate, then the hub
compares the explicit file with the accepted bytes. An external change refuses
the commit.

A SIGHUP, or a `request reload` (`ze config edit --reload`), stages the
explicit file itself as the candidate. Both run one implementation, one reload
at a time. Once that reload has applied, the hub records the candidate as the
accepted version and never writes the file or a file-commit intent, because the
operator wrote it. An edit made while the reload ran neither fails nor rolls it
back: the trigger that announced the edit stages the file again next. The
reload's caller names which rule applies (`reloadSource`), because the bytes
cannot: a file written back to the accepted bytes is identical to an untouched
one, and reading it that way once overwrote the operator's edit with the
reload's own candidate.
<!-- source: cmd/ze/hub/config_source.go -- promoteSignalCandidate, promoteConfigCandidate -->
<!-- source: cmd/ze/hub/main_reload.go -- reloadSource, signalReload, promoteReloadCandidate -->

Publishing the candidate is where a change is saved: the config transaction
writes no file. During a live reload in `runReloadContext`, the hub extends the
outer reload context timeout by `ReloadRoutingStaggerAllowance` so a
multi-protocol Phase 5b stagger does not trigger a false outer timeout. When
AAA, SSH, or local-user settings changed, `runReloadContext` passes a
`ManagementApplyHook` through `WithManagementApplyHook`. The transaction
executor runs that hook at the Zone 2 to Zone 3 boundary once Zone 2 address
operations settle and ahead of Phase 5b protocol changes. It runs the returned
undo callback on rollback. When publication fails after the runtime applied, the hub puts
the previous runtime back (including pending management undo) and refuses the
change with an operator error that says the change could not be saved, carries
the cause, and names `ze doctor` as the fix. A restore that also fails takes
its own line before the fix.
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext, promotionRefusal -->
<!-- source: internal/component/plugin/server/routing_activate.go -- WithManagementApplyHook, ReloadRoutingStaggerAllowance -->
<!-- source: internal/component/plugin/server/reload_tx.go -- RunPendingManagementUndo -->

The staging reads the source and writes the candidate under one hold of the
config lock (`storage.StageSourceCandidate`). A commit holds the candidate from
the moment it stages until the source carries its bytes, so it either finishes
before the staging reads the source, and the SIGHUP applies the committed
configuration, or it is refused because the SIGHUP's candidate is staged. A
staging that read the source before taking the lock could let a whole commit
land in between, and the reload then applied, and recorded, the configuration
the commit had replaced.
<!-- source: internal/component/config/storage/pointer.go -- StageSourceCandidate -->
<!-- source: cmd/ze/hub/main_reload.go -- stageSIGHUPCandidate -->

The BGP reactor factory builds from the exact configuration map selected for
that Configure lifetime. The caller resolves the startup, reload or recovery
source before invoking the factory. Bootstrap carries infrastructure and schema
selectors, not configuration bytes. The factory never reopens the loose file or
selects a stored version, so an external edit cannot change that selected map.
<!-- source: internal/component/bgp/config/register.go -- createReactorFromCoordinator -->

Startup first recovers any selected configuration restore from the installed
active stamp. It settles the selected filter records and any explicit file
before ordinary file-commit and confirmed-commit recovery can run.
<!-- source: internal/component/config/storage/restore_publication.go -- RecoverConfigFilterRestoreBeforeStart -->

Before publishing an explicit-file commit, the hub persists a file-commit
intent containing the expected bytes, candidate bytes and version stamp. It
writes the file before promoting stored history, and retires the intent last.
Startup recovers an interrupted publication before candidate cleanup. Recovery
accepts only the recorded old or new file content and refuses a third value,
so a restart cannot overwrite an intervening external edit. Recovery writes the
file through `storage.WriteConfigFile` with the owned store, which refuses a
config file outside the store's folder, so a frame a crash leaves while writing
it is one the next owner open sweeps (`docs/architecture/storage-backends.md`).

Startup then reverts a confirmed-commit window the last daemon left open, after
the file-commit recovery and before the configuration is read, so the daemon
boots the configuration from before the unconfirmed commit. The running hub
constructs the empty window before it binds the shared mutation runtime. That
runtime retains the window after shutdown withdraws the public pointer, so a
stopped window still refuses uploads and source commits. The hub stops the
window before it closes commit reloads, because a revert needs that reload.
A window still open at shutdown stays recorded in the store for the next start.
<!-- source: cmd/ze/hub/confirm_window.go -- recoverConfirmWindow, startConfirmWindow, stopConfirmWindow -->
<!-- source: cmd/ze/hub/config_upload.go -- configMutationOwner.bind, configMutationRuntime.commit -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->

Runtime state, editor drafts, command history and SSH credentials use the same
owned handle. Read-only clients may inspect the tree while it runs; another
writer cannot acquire ownership. A truly storeless stdin start names the
unavailable persistence features and creates one in-memory CA for its lifetime.
Unreadable persistent state never selects this mode.

<!-- source: internal/component/config/storage/source.go -- ConfigSource, BindConfigSource, ReadConfigSource -->
<!-- source: cmd/ze/hub/config_source.go -- initializeConfigSource, promoteConfigCandidate, recoverFileCommit -->
<!-- source: cmd/ze/hub/main_system.go -- startArchiveGeneration, stopArchiveScheduler, readConfigWithStorage -->
<!-- source: cmd/ze/hub/main.go -- run, runYANGConfig -->
<!-- source: cmd/ze/ze_core_autoinit.go -- gokrazyAutoInit -->

### SSH session model factory

`buildSessionModelFactory` builds the model of each interactive SSH session.
Authentication binds one authorizer to the connection, the profile policy of
the accepted generation, and the factory hands it to two places: the
operational command executor, and the editor's config-mode gate. The factory
checks `config enter` before attaching an editor. A denied login gets only
the operational model unless the client explicitly requested the editor or
a named configuration, in which case the request fails. Both `configure`
and implicit entry check the permission before switching modes. Every
config-mode mutation (`set`, `delete`, `commit`, `rollback`, ...) is
authorized against the user's profile, in the edit section, with the same
permission strings the web editor, the web terminal and the API use
(`config set`, `config commit`, ...). A session that names another stored
configuration asks for the same string followed by the configuration's name
(`config commit client-edge.conf`), so an existing entry still covers it and an
entry naming the file restricts that file alone. The daemon's own configuration
asks for the bare strings. A refused line answers
`command restricted by access control: <permission>` and leaves the candidate,
the store and the running configuration untouched. Once inside the editor, navigation and
display need no further grant.

The gate fails closed. A connection that carries no authorizer gets
`sshSessionPolicy`'s deny-all, the same rule the SSH executor and the SSH config
upload apply. A daemon with no `system.authorization` still binds an authorizer
that allows, so it stays permissive. The attached console (`ze start --cli`)
shares `newSessionEditor` but not this factory: it authenticates nobody and
keeps every verb. The confirmed-commit window's automatic revert runs on the
window's worker and never passes through the editor's dispatch, so it still
runs for a user whose profile lost the edit section while the window was open.
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory, sessionConfigAuthorizer -->
<!-- source: cmd/ze/hub/service_ssh.go -- sshSessionPolicy -->
<!-- source: cmd/ze/hub/confirm_window.go -- confirmRevert -->

### ze-cli SSH subsystem

Alongside `ze-config-upload`, `sshBuildImpl` registers the `"ze-cli"` session
subsystem (`registerCLISubsystem`), sharing `sessionParams`, `reloadFn`,
`ReloadWithOrigin`, `LiveVerify`, and `audit.Recorder` with the interactive PTY
session factory (`buildSessionModelFactoryWithHooks`) so policy, masking, and
reload behavior stay identical across local-render and daemon-rendered SSH
clients.

`cliSubsystemBackend` delegates operational execution, dynamic tab completion,
and masked `cli.History` to `ExecutorForUser`, `newPluginAwareCommandCompleter`,
and the store-backed history log. `cliSubsystemEditor` wraps `newSessionEditorWithHooks`
and `cli.NewModel` with `sessionConfigAuthorizer` entry/verb gates, secret
masking (`DisplayContentAtPath`), `CommitOrigin{SupportsConfirm: true}`, and
candidate snapshots (`CandidateLines`) so `ServerSession` computes `tree-delta`
line patches automatically. `cliSubsystemStreams` admits multiplexed `!<sid>`
streams (`dashboard`, `ping`, `traceroute`, `monitor`, `confirm`, `ai`, `editor`) strictly
through `admitSSHStream`, `admitSSHAILiveView`, or `AuthorizeEntry` before
spawning bounded workers that close their accounting intervals on stream end.
<!-- source: cmd/ze/hub/cli_subsystem.go -- registerCLISubsystem, cliSubsystemBackend -->
<!-- source: cmd/ze/hub/cli_subsystem_editor.go -- cliSubsystemEditor -->
<!-- source: cmd/ze/hub/cli_subsystem_streams.go -- cliSubsystemStreams -->

Shutdown keeps plugin connections and storage open until the SIGHUP worker has
returned. After the shutdown grace, it cancels the worker and waits for cleanup.
A second termination signal can force exit during this wait. Commit-driven
reloads (an SSH or web commit, an API full reload, a managed commit, the revert
of a confirmed commit) run on request goroutines and pass through a second gate,
`reloadGate`: after the SIGHUP worker returned, shutdown stops the
confirmed-commit window, closes the gate and waits for every admitted reload to
return, because each one ends in `promoteConfigCandidate`, which writes the
store. The gate also holds a cancel for each reload it admitted. A reload still
running after the same 3-second grace is stood down with the shutdown cause, so
its transaction ends without a rollback and without restarting a plugin, and its
caller is answered that the stop interrupted the change; shutdown then waits for
it to return (`docs/architecture/config/transaction-protocol.md`, "Shutdown
while a transaction runs"). A commit that reaches the gate after shutdown began
is refused with `daemon is shutting down; config reload refused` and never
starts. In-process storage guards are released before plugin callbacks run. The
lifetime `database.lock` remains held until the store closes.
<!-- source: cmd/ze/hub/main_reload.go -- handleSIGHUPReload, awaitReloadWorker, reloadGate, fenceCommitReloads -->

The hub also cancels and joins the complete outbound managed client, because its
callbacks can read or write storage before reload admission. A managed start
holds that client in one owner, which `request fleet disable` and `enable` also
stop and start; at shutdown the owner joins the running client and refuses
every later start. It retains the
managed server and joins its active config requests and notifications through
`Stop`. Reloads prepare managed listener addresses, certificates, and client
declarations at the certificate gate (`prepareManagedReload`) and apply them
after promotion (`ApplyManagedListeners`) without restarting the daemon. Both
owners finish before the hub returns its store to the launcher.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: cmd/ze/hub/managed_owner.go -- managedClientOwner, shutdown -->
<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer, prepareManagedReload -->
<!-- source: internal/component/managed/hub/managed_apply.go -- ApplyManagedListeners -->
<!-- source: internal/component/managed/hub/managed_serve.go -- Stop -->

Once the reload gate is closed, the hub ends the background drift monitor, so the
routes that the drain withdraws are not reported as drift. The once-only stop owner
ends it too, before the plugin server, which covers every start that fails.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, stopAPI -->
<!-- test: cmd/ze/hub/drift_monitor_test.go TestHubDriftMonitorStopsBeforeDrain, TestHubDriftMonitorStopsBeforePluginsOnRefusedStart -->

Then, and before gNMI, the API servers or any plugin
is stopped, the hub runs the drain phase: the plugin server sends one `drain`
RPC, in parallel, to every plugin that declared a drain budget, and the hub
waits for each answer until that plugin's own budget has passed, never past a
deadline counted from the start of the stop (at most 60 s). Management, the
reactor and every plugin connection are still up while it waits. The hub names no protocol: it drains whoever registered,
and with none registered the stop is as fast as before. The RPC, the budget
and the deadline are in `docs/architecture/api/process-protocol.md`, "The stop
drain".

Live reloads that delete a named network instance or change its kernel table
ID (`networkinstance.RemovedOrTableChangedInstances`) run an ordered
pre-teardown hook inside the transaction coordinator
(`pluginserver.WithPreTeardownHook`) strictly **after** Zone 1 candidate
verification passes and **before** Phase 2 retire or Zone 2 interface/VRF
teardown begins. The hub extends `reloadCtx` by `removedInstanceDrainBudget`
from the removed instances' configured `drain-on-shutdown` timers (capped at
`rpc.DrainCeilingSeconds`), runs repeatable instance-scoped
`Server.BeginInstanceDrain` across `instanceAware` plugins (aborted cleanly
with `transaction.ErrShutdown` if whole-daemon stop is signaled), and closes
listeners bound to removed instances via
`listenerMigrator.closeRemovedInstanceListeners` while keeping surviving and
`default` listeners open. If Zone 2/3, listener migration, or candidate
publication subsequently fails, rollback restores VRF devices first and then
idempotently restores the closed instance listeners through
`PreTeardownUndo` / `RunPendingPreTeardownUndo` and the reload unwind tail.
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext, removedInstanceDrainBudget, rollbackReload -->
<!-- source: cmd/ze/hub/listener_migrate.go -- listenerMigrator.closeRemovedInstanceListeners -->
<!-- source: internal/component/plugin/server/drain.go -- Server.BeginInstanceDrain -->
<!-- source: internal/core/networkinstance/config.go -- RemovedOrTableChangedInstances -->

Every stop enters the hub the same way. `request shutdown`, `quit`, SSH `stop`
and a plugin failure under the `fatal` policy stop nothing themselves: they
hand the stop to the hub through the daemon shutdown function, so BGP sends
its Cease from teardown, after the drain. Those stops, and SIGTERM, carry kind
`stop`. When teardown completes, `run` returns 1 if a plugin caused the stop
or any engine, API transport, registered service or daemon-owned resource
reported a cleanup failure. Every owner still runs after another fails, and the
final diagnostic retains all reported causes with `ze doctor` as the next step.
The final result is selected after deferred service cleanup: only a clean stop
can return 75 for an intentional in-place restart or 0 for an ordinary stop.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/api_infra.go -- apiServerHandle -->
The same once-only stop owner joins every built API transport before stopping
the plugin server, including a startup that fails after acquiring a transport.
A start that fails at a subsystem runs it from the engine's own cleanup
(`serverStopsPlugins`), so the plugins stop in order there as well. L2TP and
PPPoE never fail the start: one that refuses stays down, ze runs with the
others, and the log, the terminal and `ze doctor` report it under
`doctor-service-not-started` with its reason and its fix. A `pppoe` block that
validation refuses at start is reported the same way, but PPPoE then starts idle
and the engine knows of no refusal. The hub itself drops that finding when an
accepted reload leaves PPPoE running.
<!-- source: cmd/ze/hub/bng_start_refused.go -- subsystemAvailability, startRefused, clearStartedPPPoE -->
<!-- test: cmd/ze/hub/bng_trial_revert_test.go TestAcceptedReloadClearsFindingOfStartedPPPoE -->
<!-- test: cmd/ze/hub/bng_start_refused_test.go TestBNGStartRefusalLeavesZeRunning -->
<!-- source: cmd/ze/hub/plugin_stop_order.go -- serverStopsPlugins -->

The supervisor restarts exit 75; the generated systemd unit marks it successful
and forces restart,
and gokrazy's normal supervision loop retries nonzero exits other than 125.
A foreground process exits 75 and needs its caller to start it again.

Full-store recovery uses that same restart contract. Its command verifies an
independent private source before acceptance and captures the installed restart
action. Response completion triggers the action; it does not replace the live
store. The outer launcher waits for the complete hub call, including service
and history defers, then closes the original writer. Only a clean restart result
and successful close permit the existing durable keep-source import. An unclean
runtime result discards the pending source. Failed recovery retains the source
and reports its exact recovery command. A runtime without that outer live-tree
lifetime refuses full recovery.
<!-- source: internal/component/config/storage/cli/data_rpc_full_restore.go -- AcceptFullRestoreWriter, acceptFullRestore -->
<!-- source: internal/component/config/storage/daemon_recovery.go -- DaemonRecovery.Close, ClosedRecovery.Apply, ClosedRecovery.Discard -->
<!-- source: internal/component/plugin/server/daemon_restart.go -- Server.CaptureRestartCompletion -->
`request restart`, `request reboot`, SSH `restart` and SSH `reboot`
record kind `restart` with the cause `in-place` (daemon restart) or `reboot`.
On a daemon with BGP they record it before they stop BGP in silence for
graceful restart, and refuse until the BGP reactor has started; on a daemon
whose config holds no `bgp` block, `runYANGConfig` installs both actions at
boot, and they record the cause and stop no session. After teardown a reboot
calls the host reboot, with or without BGP, and the daemon exits as an
ordinary stop does. From the stop signal (`SignalShutdownRequested`), a plugin
that exits during the config fence, the drain, or teardown is not started
again; already-admitted commit reloads finish during the config fence, and once
`BeginDrain` runs no reload or startup phase starts.
<!-- source: internal/component/plugin/server/daemon_restart.go -- handleDaemonRestart -->
<!-- source: internal/component/plugin/server/system.go -- handleDaemonReboot -->
<!-- source: cmd/ze/hub/infra_setup.go -- infraSetup -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, rebootHost -->
<!-- source: cmd/ze/hub/drain.go -- requestRestartStop, requestRebootStop -->
<!-- source: internal/component/plugin/server/server.go -- Server.Stop, Server.StopFailure -->

A signal during the stop follows one table. During the config fence it skips
the drain and the fence goes on ("drain skipped by signal"); during the drain
it aborts the round and teardown goes on ("drain aborted by signal"); after
either, or once teardown has begun, it forces exit 1. The value
`request shutdown` injects is not an operator's signal, so after it the first
Ctrl+C is the one that aborts the drain. Each phase prints what the next
Ctrl+C does: "Stopping: finishing config changes (Ctrl+C again to skip the
drain)...", "Draining routing protocols for up to N s (Ctrl+C again to stop
now)..." and "Shutting down (Ctrl+C again to force)...".
<!-- source: cmd/ze/hub/main.go -- run, runStopDrain after fenceCommitReloads -->
<!-- source: cmd/ze/hub/drain.go -- runStopDrain, stopSignals, requestRestartStop -->
<!-- source: internal/component/plugin/server/system.go -- handleDaemonShutdown, handleDaemonQuit -->
<!-- source: internal/component/plugin/process/manager.go -- RefuseRespawns -->

The hub also answers store commands beside `request reload`: the three
`request data` RPCs, `delete data key`, `update data key`, `update data config` and
`show data check`. The
storage component owns their YANG and registers their handlers
(`internal/component/config/storage/cli/register_data_rpc.go`), so the command
contract sees them wherever the component is linked. They act on the store the
hub owns through a target the hub passes to `InstallDataRPC`, which it publishes once the commit reload exists and
clears before the store closes. `request data backup` walks that store under its write lock.
`request data restore ... config` stages the artifact's config as the candidate
and calls the same commit reload, so the SIGHUP acceptance chain runs and
promotion stays last. `delete data key <key>` removes one runtime-state key
(`storage.RuntimeKey`: under `meta/` outside `meta/config/`) through the same
handle, so the owner lock is never lifted and no second writer opens the
store; it refuses a configuration key, and a key whose granted plugin runs,
before the store is touched. `update data key <key> content <base64>` writes
one runtime-state key through the same handle, with the same two refusals, from
the bytes its base64 `content` decodes to. `update data config name <name>
content <base64>` imports one config: the hub's own config takes the path of
`request data restore ... config` (staged as the candidate, promoted by the
commit reload, refused while a confirmed or a monitored commit is open), and any other
name is committed as a new version with no reload. A `client-<name>.conf` name
is the config the hub serves to that managed client: the write observer pushes
`config-changed` to it, as for a client restore, and like that restore the
import requires a client entry under `bus hub server`. Even with no listeners,
the running hub keeps its managed registry so a reload can add the first
client. Restoring or importing an undeclared client's config reports the
missing entry and leaves that client's storage untouched.
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- unservedClientRefusal -->
<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer -->
`request data repair path <file>` writes a
salvage copy of that store to a new path on the hub's host: the walk over the
live tree runs under one guard that holds the configuration and runtime-state
locks (`storage.HoldWrites`), so a write or a removal the hub makes meanwhile
waits for it, and the live store is not changed. `show data check` is a
local-data command; on the hub its handler checks the same tree under the
same guard.
<!-- source: internal/component/config/storage/cli/data_rpc.go -- InstallDataRPC, handleDataBackup, handleDataRestore, handleDataKeyDelete, runningOwnerError -->
<!-- source: internal/component/config/storage/cli/data_rpc_repair.go -- handleDataRepair -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- handleDataConfigUpdate, importDaemonConfig, importOtherConfig -->
<!-- source: internal/component/config/storage/cli/storage_data.go -- dataCheck -->
<!-- source: cmd/ze/hub/main.go -- storagecli.InstallDataRPC -->


### Before Anything: the plugin setup gate

The first statement of `hub.run` reads the plugin setup registry and refuses to
start when any plugin recorded a HARD setup failure in its own `init()`. It
precedes storage registration and stdin-store resolution. An explicit-file
start has already acquired its store before entering `run`.

The refusal names EVERY failing plugin and its reason, not the first, because
an operator who repairs one fault and restarts to meet the next pays a whole
boot for each fault after the first. It uses the same shape as every other
startup refusal in the file: one stderr line, one `logStartupFailure` (the
kmsg-visible half, which is what an appliance console sees), and `return 1`.

`RunWebOnly` does not go through `run`, so `ze start --web-only` does not
consult the registry. It runs no protocol and programs nothing.

A CLI verb never reaches `run` either, which is deliberate: `show plugin list`
is the command that reports the fault, and it has to keep working on a host
where the daemon will not boot.
<!-- source: cmd/ze/hub/main.go -- run, the gate at its first statement -->
<!-- source: cmd/ze/hub/startup_gate.go -- hardSetupFailure -->

### Current 5-Stage Protocol (Already Implemented)

The existing subsystem infrastructure uses this protocol (see `internal/component/plugin/subsystem.go`):

```
Stage 1: DECLARATION    Plugin → Engine: declare cmd/encoding/...
                                         declare done
Stage 2: CONFIG         Engine → Plugin: config <key> <value>
                                         config done
Stage 3: CAPABILITY     Plugin → Engine: capability hex <code> <value>
                                         capability done
Stage 4: REGISTRY       Engine → Plugin: registry cmd <name>
                                         registry done
Stage 5: READY          Plugin → Engine: ready
```

### Extended 5-Stage Protocol (Hub Architecture)

The existing 5-stage protocol is **extended**, not replaced. Schema declarations are added to Stage 1. Stage 2 waits for initial commit before proceeding.

**Key principle:** Config is only sent to plugins on explicit commit:
- **Startup:** Initial commit after Stage 1 completes
- **SIGHUP:** Reload triggers new commit
- **CLI:** `ze config commit` command

```
┌─────────────────────────────────────────────────────────────────────────┐
│                         EXTENDED 5-STAGE PROTOCOL                        │
├─────────────────────────────────────────────────────────────────────────┤
│                                                                         │
│  STAGE 1: DECLARATION (extended with schema)                            │
│  ──────────────────────────────────────────                             │
│  Plugin → Hub: declare schema module <name> namespace <ns>              │
│  Plugin → Hub: declare schema yang "<yang-text>"                        │
│  Plugin → Hub: declare schema handler <path>                            │
│  Plugin → Hub: declare priority <number>                                │
│  Plugin → Hub: declare cmd <command>                                    │
│  Plugin → Hub: declare done                                             │
│                                                                         │
│  ─── BARRIER: All plugins declared ───                                  │
│                                                                         │
│  STAGE 2: INITIAL COMMIT (VyOS-inspired verify/apply)                   │
│  ─────────────────────────────────────────────────────                  │
│  Hub parses config file against combined YANG                           │
│  Hub stores config as edit state (live is empty at startup)             │
│  Hub performs commit (same as SIGHUP reload or CLI commit):             │
│                                                                         │
│  For each plugin (ordered by priority):                                 │
│    Hub → Plugin: #1 config verify                                       │
│    Plugin → Hub: #2 query config live path "..."                        │
│    Hub → Plugin: @2 done data '{}'  (empty at startup)                  │
│    Plugin → Hub: #3 query config edit path "..."                        │
│    Hub → Plugin: @3 done data '{...}'                                   │
│    Plugin computes diff, validates                                      │
│    Plugin → Hub: @1 done (or @1 error <reason>)                         │
│                                                                         │
│  If all verify pass:                                                    │
│    For each plugin (ordered by priority):                               │
│      Hub → Plugin: #4 config apply                                      │
│      Plugin queries config, applies changes                             │
│      Plugin → Hub: @4 done                                              │
│    Hub: edit becomes live                                               │
│                                                                         │
│  Hub → All Plugins: config done                                         │
│                                                                         │
│  ─── BARRIER: Initial commit complete ───                               │
│                                                                         │
│  STAGE 3: CAPABILITY (unchanged)                                        │
│  STAGE 4: REGISTRY (unchanged)                                          │
│  STAGE 5: READY (unchanged)                                             │
│                                                                         │
└─────────────────────────────────────────────────────────────────────────┘
```

### Startup Flow Diagram

```
┌─────────────────────────────────────────────────────────────────────────┐
│ 1. ze start config.conf                                                  │
│    Hub starts, reads config file (minimal parse - just plugin blocks)   │
└─────────────────────────────────────────────────────────────────────────┘
                                │
                                ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ 2. Fork plugins from config (EXISTING - uses SubsystemManager)          │
│    - ze-subsystem --mode=bgp                                            │
│    - bgp-rib                                                        │
│    - /path/to/third-party-plugin                                        │
└─────────────────────────────────────────────────────────────────────────┘
                                │
                                ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ 3. STAGE 1: DECLARATION (extended)                                       │
│    Each plugin sends:                                                   │
│      declare schema module ze-bgp-conf namespace urn:ze:bgp:conf                  │
│      declare schema yang "module ze-bgp-conf { ... }"                        │
│      declare schema handler bgp                                         │
│      declare schema handler bgp.peer                                    │
│      declare priority 100                                               │
│      declare cmd bgp peer list                                          │
│      declare done                                                       │
│    Hub collects all schemas, builds priority order                      │
│    ─── BARRIER: All plugins declared ───                                │
└─────────────────────────────────────────────────────────────────────────┘
                                │
                                ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ 4. STAGE 2: CONFIG (VyOS-inspired verify/apply)                          │
│    Hub parses full config against combined YANG                         │
│    Hub stores as edit state                                             │
│    For each plugin (by priority):                                       │
│      Hub sends: config verify                                           │
│      Plugin queries live/edit config                                    │
│      Plugin computes diff, validates                                    │
│      Plugin responds: done or error                                     │
│    If all pass:                                                         │
│      For each plugin (by priority):                                     │
│        Hub sends: config apply                                          │
│        Plugin applies changes                                           │
│      Hub: edit becomes live                                             │
│    Hub sends: config done (to all plugins)                              │
│    ─── BARRIER: Config applied ───                                      │
└─────────────────────────────────────────────────────────────────────────┘
                                │
                                ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ 5. STAGES 3-5: CAPABILITY, REGISTRY, READY (unchanged)                   │
│    (EXISTING - already implemented in SubsystemHandler.completeProtocol)│
└─────────────────────────────────────────────────────────────────────────┘
                                │
                                ▼
┌─────────────────────────────────────────────────────────────────────────┐
│ 6. BGP peers start                                                       │
└─────────────────────────────────────────────────────────────────────────┘
```

#### What the daemon does at start

The diagram is the load order, and `ze start` follows it for the external
plugins a config declares. The names below are the code.

| Step | What runs | Where |
|------|-----------|-------|
| 1. Read the startup declarations | The first pass reads plugin declarations, environment settings and `pki local-ca`, then merges the plugins named on the command line. It skips other config for the full parse after Stage 1 | `config.FirstPass` |
| 2. Run each declared external plugin | Ze activates the selected CA and prepares the actual TLS acceptor before the manager forks any external plugin. An unusable issuer stops this start before any plugin receives its public certificate. The manager records other individual fork failures with their causes | `localCAForEarlyPlugins`, `Manager.PrepareDeclaredTransport`, `Manager.StartDeclared` |
| 3. Stage 1 and the barrier | The daemon reads each plugin's Stage 1 request and keeps it unanswered. The plugin waits for that answer: this is the barrier, and no stage timer measures it, because no startup tier exists yet. A plugin that connected and stays silent is stopped after its stage timeout (`timeout` of its block, else `ze.plugin.stage.timeout`) | `pluginserver.HoldDeclaredPlugins`, `PluginConn.HoldStartupRequest` |
| 4. Join and publish | The modules the declarations carry are joined to the compiled-in set and published to the process, once. A module that does not compile or clashes refuses the start, naming the plugin | `joinDeclaredPlugins`, `config.PublishExternalModules` |
| 5. Full parse | Ze parses config against the joined schema. Downgrade recovery may select a compatible version that preserves the same trust anchor. The accepted config supplies the daemon environment. After config evolution, `kmodloader.LoadForStart` loads kernel modules declared by in-use capability enrolments on vendor kernels (doing nothing on Ze's `-ze` kernel, and running without `CAP_SYS_MODULE` after an early `ze.user` drop so missing modules are loaded beforehand with `ze kernel module load` or `modprobe`) immediately before `kernelcap.Refuse` judges the host; `applyConntrackConfig` validates helper names and emits conntrack sysctls without invoking `modprobe`. A config that required no early fork activates its CA after the full parse | `runYANGConfig`, `recoverBootConfig`, `applyConntrackConfig` |
| 6. Stage 2 and later | The plugin's startup tier takes the held process, forks nothing, reads the kept Stage 1 request, runs every Stage 1 check and answers it; the stages after it are unchanged. A plugin that did not declare is refused there with the kept reason, and is not run a second time | `Manager.SpawnMore`, `runStartupHandshake` |

A config that declares no external plugin skips steps 2 through 4. Ze takes
the same issuer from boot to shutdown. The plugin acceptor and unnamed
managed listener use that issuer, while a valid named managed certificate
supplies its own identity. If the local CA is unavailable, an explicit plugin
acceptor and an unnamed managed listener stay down and report the cause.
Independent services can start when plugin startup has no transport dependency.
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/managed_server.go -- startManagedServer -->
<!-- source: internal/component/plugin/manager/manager.go -- ensureAcceptor -->

The `environment` block reaches a plugin forked in step 2 although the daemon
applies the block to its own environment only in step 5, once the config is
accepted. Step 2 hands each fork the block's settings
(`config.EnvironmentEntries`), and the fork lays them under the daemon's
environment for that child alone (`Process.SetConfigEnvironment`,
`env.WithDefaults`): a variable the operator's environment sets wins, as it
does when the block is applied. The daemon's environment is not written
before step 5, because a block applied earlier would outlive a config the
full parse refuses, and its values would win over the recovered config's. A
plugin started again later (a respawn, `request plugin restart`) is forked
from the daemon's environment, which holds the block by then.
<!-- source: cmd/ze/hub/declared_plugins.go -- joinDeclaredPlugins -->
<!-- source: internal/component/config/apply_env.go -- EnvironmentEntries -->
<!-- source: internal/component/plugin/process/process.go -- SetConfigEnvironment, inheritedEnvironment -->
<!-- source: internal/core/env/env.go -- WithDefaults -->

Everything that keeps the module set for the life of the process (the plugin
server, a gNMI server, a parsed interface name) is built after step 4. The
start path in `cmd/ze` therefore gives no full verdict on a config before boot
when an external plugin is declared: a pushed config and the config a managed
edge fetches on first boot are judged by boot. The managed edge cached its config
before the boot, so a refusal there undoes that through `hub.ConfigRefused` and
ends the process, because the plugins a config declares change only when `ze`
restarts. A pushed text is not stored before Ze serves, so there is nothing to
undo: Ze executes itself once and runs the stored configuration
(`appliance/device-config.md`, "Boot inbox").
<!-- source: cmd/ze/hub/pushed_try.go -- PushedTry -->

External plugin declarations and the `pki local-ca` selection are fixed for
the running daemon. To change the issuer, validate a startup configuration
with the desired selection and start Ze explicitly with it. Live reloads also
protect the restart-only looking-glass and gNMI settings listed below.

| What changes | What ze does | Where |
|--------------|--------------|-------|
| A reload (SIGHUP, `request reload`, a commit, a managed push) reads a config whose external plugins differ from the ones the daemon started with: one added, one removed, or one whose `run`, `encoding`, `respawn`, `timeout`, `on-exit`, or `delivery-queue-max` changed | The reload is refused whole, before the full parse, with one operator error that names each plugin and what changed, and whose fix is `restart ze`. It is logged and raised as `doctor-config-reload-refused`, the running config is unchanged, and nothing else in the same config is applied. A reload that leaves those declarations as they were is not affected. The plugins named on the command line are the same at boot and at every reload | `diskConfigLoaders`, `pluginserver.RefuseChangedDeclarations` |
| A reload changes the effective `rib to` setting of any currently running endpoint (internal or external, whether written under `bus > endpoint` or `bus > participant`) | The reload is refused whole, naming each changed endpoint, `rib to`, and `restart ze`, logged and raised as `doctor-config-reload-refused`, leaving the running config unchanged because routes the endpoint already sent sit on one rail while later withdrawals would take the other. Changing `rib from` alone on a running endpoint, or changing `rib to` on an endpoint that is not running, applies live | `Server.RefuseChangedEndpointRIBTo` |
| A reload changes or cannot read `pki local-ca` | The whole candidate is refused before publishing environment settings. The daemon retains the issuer and CA declaration selected at boot, including a compatible downgrade recovery | `parseReloadConfigText`, `refuseLocalCAReload` |
| A reload changes the running looking glass's `environment looking-glass auth-mode` or `secret`, or the running gNMI server's `auth-mode`, `secret`, `tls cert`, or `tls key` | The reload is refused before candidate PKI installation (`zepki.Load`) and before `ReloadConfigWithSelection`, naming the changed leaf and the platform restart remedy (`privilege.RestartRemedy()`), clearing the staged candidate with zero plugin callbacks and leaving running listeners, PKI, and request identity intact. An unchanged `auth-mode open` looking glass remains free to migrate to another public address on reload, and changing `environment gnmi enabled`, gNMI `server` entries, or `telemetry prometheus` `enabled`/`server` entries applies live through `listenerMigrator` (closing removed listeners and keeping the server alive so re-enabling or rollback reopens them) | `runReloadContext`, `checkLGAuthReload`, `checkGNMIAuthReload`, `listenerMigrator` |
| A plugin the daemon starts again (a respawn, `request plugin restart`) declares other YANG modules (config, command or rpc modules) than the ones boot published for it | The plugin is refused at Stage 1 and is not run, with an operator error that says what differs and whose fix is `restart ze`. The warning `doctor-plugin-schema-changed` names it. The published set, the running config and every other plugin are unchanged; a later start that declares the published modules is accepted and clears the warning | `refuseChangedSchema`, the `schema-unchanged` entry of `stage1Checks` |
| An external plugin brings a command module with a `ze:command` node that is not routed to a command it declares at Stage 1: the dispatcher sends a line to the longest registered command it starts with on a word boundary (`longestReach`), among the names `Register` accepts (`commandNameRefusal`), so a node is served only when that command is the plugin's; the daemon counts the builtins and the commands other plugins registered before this Stage 1, and `ze show plugin conformance run`, which runs one program, judges the declaration alone | The plugin is refused at Stage 1, at its first start as at a restart, with an operator error that names the plugin, the command and the module, and whose fix adds the command to its declaration. This is the rule `./le doc yang-contract command-contract` holds a compiled-in module to when ze is built (every `ze:command` node has a handler) | `refuseUnservedCommandNodes`, the `command-nodes-served` entry of `stage1Checks`, judged in isolation |
| An external plugin declares a command at Stage 1 that is the path of no `ze:command` node: none in a module it brings, and none in ze's own modules (a node of a module another external plugin brings is that plugin's). With no node, no grammar would describe the words typed after the command, so the dispatcher would refuse every one | The plugin is refused at Stage 1, at its first start as at a restart, with an operator error that names the plugin and the command, and whose fix declares the node in the plugin's `-cmd` module with a leaf for each word its handler reads. A compiled-in plugin is held to the same rule when ze is built: `TestEveryPluginCommandIsItsNodePath` fails for each command it declares, or a builtin forwards to, that is not the path of a `ze:command` node | `refuseNodelessCommands`, the `commands-are-nodes` entry of `stage1Checks`, judged in isolation |

Boot also records what each started plugin declared: a module, none, or no
declaration at all (`config.RecordStartedPlugins`). A command the daemon
serves reads the record so that, beside a name no schema defines, it names
only the declared plugins that could define it.

Two outcomes of that step have a doctor code of their own, raised by boot
through the plugin server's reporters.

| Outcome at boot | What ze does | Where the code is read |
|-----------------|--------------|------------------------|
| A declared external plugin gave no declaration: it could not be started, it sent nothing within its bound, or its connection ended first | Logs and raises the warning `doctor-plugin-schema-undeclared` about the plugin, with the reason and the conformance check as the fix. The boot goes on: a plugin that did not declare refuses nothing by itself | On the log line at once. In `ze show doctor` when the daemon starts, which it does when the config holds no section only that plugin defines. When the full parse is then refused (the next row), no daemon runs: boot writes the plugin to the last-stop record (`recordUndeclaredSchemaStops`, `RecordUndeclaredSchemaStop`), and the local `ze doctor` reports it from that record under the same code until ze next starts cleanly |
| The full parse refuses a name no schema defines | Beside the refusal, one operator error for each plugin that gave no declaration and one for each plugin whose declaration carries no YANG module (the same code, `SchemalessRefusal`). The start ends with exit 1 | On the terminal and in the log. No daemon runs afterwards, so `ze doctor` reads each of those plugins from the last-stop record boot wrote before it exited |
| The join refuses a declared module (invalid YANG, a name or namespace clash, a redefined top-level node, an unheld validator, a module that adds nothing) | Logs and raises the error `doctor-plugin-schema-refused` with the join's operator error, stops the held plugins, and the start ends with exit 1 | On the terminal and in the log. No daemon runs afterwards, so `ze doctor` reads the refusal from the last-stop record boot wrote (`RecordRefusedSchemaStop`) and reports it under the same code until ze next starts cleanly. The conformance check of the plugin's run line shows the declaration |

The roots a running external plugin declared it wants are kept by the plugin
server (`pluginserver.ExternalConfigRoots`) from its accepted Stage 1 until its
process ends. Doctor's config-claims check counts them as claims, so a section
under an external plugin's own root is not reported as delivered to nobody,
and a root whose plugin ended, or that no running plugin wants, still is. The
schema command the daemon serves, `show schema list`, lists each published
module with those roots, from the published set and with no second read of
the plugin; `show yang tree config` shows the module's nodes.
<!-- source: internal/component/plugin/stage1/external_schema_report.go -- ReportUndeclaredSchema, ReportRefusedSchema, SchemalessRefusal -->
<!-- source: internal/component/plugin/server/last_stop.go -- RecordRefusedSchemaStop, RecordUndeclaredSchemaStop -->
<!-- source: internal/component/plugin/stage1/external_roots.go -- ExternalConfigRoots -->
<!-- source: internal/component/doctor/checks_config_claims.go -- checkConfigClaims -->
<!-- source: internal/component/config/schema/cli/main.go -- buildSchemaRegistry, registerPublishedYANG -->
<!-- source: cmd/ze/hub/declared_plugins.go -- schemalessPlugins, schemalessPluginLines, recordUndeclaredSchemaStops -->
<!-- source: cmd/ze/hub/main_reload.go -- diskConfigLoaders, unreadDeclarationsRefusal -->
<!-- source: internal/component/plugin/server/reload_declarations.go -- RefuseChangedDeclarations, RefuseChangedEndpointRIBTo, declarationChanges, externalDeclarationsEqual, changedLeaves -->
<!-- source: internal/component/plugin/stage1/stage1_schema.go -- RefuseChangedSchema -->
<!-- source: cmd/ze/hub/declared_plugins.go -- startedPlugins -->
<!-- source: internal/component/plugin/server/reload_declarations_test.go -- TestDeclarationChangesNamesEachDifference, TestRefuseChangedDeclarationsRefusesTheReload -->
<!-- source: cmd/ze/hub/reload_declarations_test.go -- TestReloadLoaderRefusesChangedPluginDeclarations -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/declared_plugins.go -- joinDeclaredPlugins, undeclaredPluginLines, ConfigRefused -->
<!-- source: internal/component/plugin/stage1/early_stage1.go -- HoldDeclaredPlugins -->
<!-- source: internal/component/plugin/manager/manager.go -- StartDeclared, SpawnMore -->
<!-- source: cmd/ze/pushed_config.go -- judgeConfigBeforeBoot -->
<!-- source: internal/component/plugin/stage1/stage1_commands.go -- RefuseUnservedCommandNodes -->
<!-- source: internal/component/command/tail_judgment.go -- judgeCommandTail, judgeTailWords, leftoverRefusal -->
<!-- source: internal/component/plugin/server/grammar_audit_test.go -- TestEveryPluginCommandIsItsNodePath -->

### Stage 1: Declaration Messages

**Schema declaration (NEW):**

Schema declarations use `declare schema` prefix (consistent with `declare cmd`):

```
declare schema module ze-bgp-conf
declare schema namespace urn:ze:bgp:conf
declare schema handler bgp
declare schema handler bgp.peer
declare schema yang <<EOF
module ze-bgp-conf {
  namespace "urn:ze:bgp:conf";
  prefix bgp;
  ...
}
EOF
```

**Command declaration (EXISTING):**

```
declare cmd bgp peer list
declare cmd bgp peer detail
declare encoding json
declare done
```

**Key points:**
- `declare schema` prefix matches `declare cmd` pattern
- `declare schema handler <path>` - register config handler paths (longest-prefix routing)
- `declare schema yang <<EOF...EOF` - YANG content inline via heredoc
- Hub stores YANG content for config validation
<!-- source: internal/component/plugin/registration.go -- declare schema parsing -->

**Failure policy (Stage 1):**

The same message carries what the plugin asks ze to do when the plugin fails:
`restart`, `ignore` or `fatal`. It is what makes a plugin phase able to STOP the
daemon rather than carry on without a plugin. A plugin that declares `fatal` and
fails a startup stage after declaring stops ze, and so does a `respawn true`
leaf against a plugin that declares it must not be restarted. Every other
startup failure leaves the daemon running without that plugin, as before.
That policy applies while the server lifetime remains live. If Stop enters
before final startup publication, or parent cancellation is observed before
that publication, startup completion reports the terminal outcome and skips
the remaining readiness steps and last-stop settlement. Success is decided
at the final lifetime check. Stop admission is serialized with publication;
parent cancellation after that check does not change the historical result.
`docs/architecture/api/process-protocol.md` carries the three values and the
bounds a restart runs under.
<!-- source: internal/component/plugin/server/startup.go -- (*Server).runPluginPhase, engineStartupSink.onRegistration -->
<!-- source: internal/component/plugin/server/failure_policy.go -- (*Server).stopDaemonOnStartupFailure -->

**Schema debugging (CLI):**
```bash
$ ze bgp schema show
module ze-bgp-conf {
  namespace "urn:ze:bgp:conf";
  prefix bgp;
  ...
}
```

Same content available via CLI for human debugging.

### Stage 2: Verify/Apply Message Flow (VyOS-inspired)

Plugins pull config from hub, compute diff, validate and apply. All messages use `#serial command` format.

```
Hub                                        Plugin (BGP)
 │                                              │
 │  (Hub parsed config, stored as edit)         │
 │                                              │
 │── #1 config verify ─────────────────────────>│
 │                                              │
 │<── #2 query config live path "bgp" ──────────│
 │                                              │
 │── @2 done data '{...current config...}' ────>│
 │                                              │
 │<── #3 query config edit path "bgp" ──────────│
 │                                              │
 │── @3 done data '{...new config...}' ────────>│
 │                                              │
 │                        (plugin computes diff) │
 │                        (plugin validates)     │
 │                                              │
 │<── @1 done ──────────────────────────────────│
 │                                              │
 │     (all plugins verified - ordered by priority)
 │                                              │
 │── #4 config apply ──────────────────────────>│
 │                                              │
 │<── #5 query config edit path "bgp.peer" ─────│
 │                                              │
 │── @5 done data '{...}' ─────────────────────>│
 │                                              │
 │                        (plugin applies changes)
 │                                              │
 │<── @4 done ──────────────────────────────────│
 │                                              │
 │  (Hub: edit becomes live)                    │
 │                                              │
 │── config done ──────────────────────────────>│
```

**Key points:**
- Hub notifies plugin to verify/apply
- Plugin queries hub for live and edit config
- Plugin computes diff using shared library (`internal/component/config/diff/`)
- Plugin validates and applies
- Plugins processed in priority order (lower = first)

### Building on Existing Code

**SubsystemHandler extension (hub-side):**

The existing `SubsystemHandler.completeProtocol()` in `internal/component/plugin/subsystem.go` needs extension:

1. Stage 1 loop already parses `declare cmd <name>`
2. Add parsing for `declare schema module <name>`
3. Add parsing for `declare schema handler <path>`
4. Add heredoc parsing for `declare schema yang <<EOF...EOF`
5. Store collected schemas in SubsystemHandler

**ze-subsystem extension (plugin-side):**

The existing `ze-subsystem` binary needs extension:

1. Send `declare schema module <name>` before other declarations
2. Send `declare schema namespace <uri>`
3. Send `declare schema handler <path>` for each config path handled
4. Send `declare priority <number>` for config ordering
5. Send `declare schema yang <<EOF...EOF` with full YANG content
6. Continue with existing `declare cmd` and `declare done`

---

## Schema Storage

### Schema Fields

Hub stores schema information collected from plugins:

| Field | Description |
|-------|-------------|
| Module | YANG module name (from `declare schema module`) |
| Namespace | YANG namespace URI (from `declare schema namespace`) |
| Yang | Full YANG module text (from `declare schema yang`) |
| Handlers | Handler paths (from `declare schema handler`) |
| Priority | Config ordering (from `declare priority`, lower = first) |
| Plugin | Name of plugin that registered this schema |

### Handler Routing

The Hub routes config events based on handler prefix using **longest prefix match**:

| Handler path | Routed to |
|--------------|-----------|
| `bgp.*` | BGP engine |
| `rib.*` | RIB plugin |
| `acme.*` | Third-party ACME plugin |

### Handler Path Syntax

Handler paths use dot-separated segments with optional key syntax for list instances:

| Type | Format | Example |
|------|--------|---------|
| Container | `segment.segment` | `bgp` |
| List item | `segment[key=value]` | `bgp.peer[address=192.0.2.1]` |
| Nested | `segment.segment[key=value]` | `bgp.peer[address=192.0.2.1].capability` |

**Mapping from config syntax:**
```
bgp {                            → handler: bgp
    peer transit-a { ... }       → handler: bgp.peer
                                   path: bgp.peer[name=transit-a]
}
```

**Routing example:**
- Request for `bgp.peer[name=transit-a]`
- Registered handlers: `bgp`, `bgp.peer`
- Longest match: `bgp.peer` → routes to BGP plugin

---

## Config Verification Protocol (VyOS-inspired)

### Message Formats

All messages follow standard IPC protocol patterns. Plugins pull config from hub.

**Hub → Plugin: verify notification**
```
#1 config verify
```

**Plugin → Hub: query live config**
```
#2 query config live path "bgp"
```

**Hub → Plugin: live config response**
```
@2 done data '{"local-as": 65001, "peer": [...]}'
```

**Plugin → Hub: query edit config**
```
#3 query config edit path "bgp"
```

**Hub → Plugin: edit config response**
```
@3 done data '{"local-as": 65001, "peer": [...new peer...]}'
```

**Plugin → Hub: verify response (after computing diff)**
```
@1 done
```
or
```
@1 error peer-as cannot equal local-as
```

**Hub → Plugin: apply notification (after all verify pass)**
```
#4 config apply
```

**Plugin → Hub: apply response (after applying changes)**
```
@4 done
```

**Hub → Plugin: config complete**
```
config done
```

**Key consistency points:**
- Commands use `#serial command args` format
- Responses use `@serial status [data]` format
- Status values: `done`, `error` (standard IPC values)
- Plugins pull config, hub doesn't push diffs
- Plugins use shared diff library to compute changes

### Priority Ordering

Plugins declare priority during Stage 1. Hub processes verify/apply in priority order:

| Priority | Plugin | Typical Use |
|----------|--------|-------------|
| 100 | BGP | Core protocol |
| 200 | RIB | Depends on BGP config |
| 300 | GR | Augments BGP |
| 1000 | Third-party | After core |

Lower priority = processed first. This ensures dependencies are configured before dependents.

### Handler Interface (Plugin Side)

Plugins implement verify and apply handlers. They query hub for config, compute diff, validate and apply.

**Verify handler:**
1. Receive `#serial config verify`
2. Query hub for live config: `#N query config live path "<handler-path>"`
3. Query hub for edit config: `#N query config edit path "<handler-path>"`
4. Compute diff using shared library (`internal/component/config/diff/`)
5. Perform semantic validation (YANG already validated types)
6. Return `@serial done` or `@serial error <message>`

**Example semantic validations:**
- peer-as cannot equal local-as for eBGP
- address must not already exist (for create action)
- referenced objects must exist

**Apply handler:**
1. Receive `#serial config apply`
2. Query hub for edit config (new state)
3. Apply the validated changes to internal state
4. Return `@serial done` or `@serial error <message>`

### Hub Implementation

**Startup sequence:**

1. **Fork all plugins** - Start each plugin process
2. **Stage 1: Collect declarations** - Read until each sends `declare done`
   - Collect schemas from all plugins
   - Collect priorities for ordering
   - BARRIER: wait for all plugins
3. **Stage 2: Config (VyOS-inspired verify/apply)**
   - Hub parses full config against combined YANG
   - Hub stores config as edit state
   - For each plugin (by priority, lower first):
     - Send `#serial config verify`
     - Handle `query config live/edit` requests
     - Wait for `@serial done/error` response
   - If all verify pass:
     - For each plugin (by priority):
       - Send `#serial config apply`
       - Handle query requests
       - Wait for response
     - Hub: edit becomes live
   - Send `config done` to all plugins
   - BARRIER: config applied
4. **Stages 3-5** - Continue normal protocol (unchanged)

**Handler routing:**
- Use longest prefix match for handler path
- Example: `bgp.peer.timers` matches handler `bgp.peer` (not `bgp`)
- Unknown handler → error response

**Failure handling:**
- Verify failure → abort startup, return error
- Apply failure → abort startup, system does not run

---

## YANG and leafref

### What is leafref?

leafref is a YANG type that references another leaf's value, like a foreign key in a database.

```yang
list peer {
  key "address";
  leaf address { type inet:ip-address; }
  leaf peer-as { type uint32; }
}

// Third-party plugin referencing BGP peer
leaf monitored-peer {
  type leafref {
    path "/bgp:bgp/bgp:peer/bgp:address";
  }
}
```

### Config Example

```
bgp {
    peer transit-a {
        remote {
            ip 192.0.2.1;
            as 65000;
        }
    }
}

acme-monitor {
    monitored-peer transit-a;   # Valid - peer exists
    monitored-peer no-such;     # INVALID - leafref target not found
}
```

### Cross-Plugin leafref

Plugins can reference config from other plugins:

```yang
// In third-party plugin
leaf upstream-peer {
  type leafref {
    path "/bgp:bgp/bgp:peer/bgp:address";
  }
}
```

This requires all YANG modules to be loaded together in the Hub.

---

## CLI Schema Discovery

External developers need to know the expected format. Uses `system` namespace (consistent with `system command list`):

```bash
# Query protocol version and format
$ ze system schema protocol
version: 2.1
schema_format: yang-text
message_format: text
transport: stdio

# List registered schemas
$ ze system schema list
ze-bgp-conf: bgp, bgp.peer
ze-rib: rib

# Show specific schema
$ ze system schema show ze-bgp-conf
module ze-bgp-conf {
  namespace "urn:ze:bgp:conf";
  ...
}

# Show example messages
$ ze system schema example verify
$ ze system schema example apply
```

**Note:** All commands use text protocol, human-readable output.

---

## Hub Config Processing (VyOS-inspired)

Hub handles all config processing internally (no separate Config Reader process).

### Config Notification (Pull Model)

**Hub never sends config data. Hub only notifies plugins, plugins query for config.**

| Trigger | Hub Action |
|---------|------------|
| **Startup** | Notifies plugins: `config verify` then `config apply` |
| **SIGHUP** | Notifies plugins: `config verify` then `config apply` |
| **CLI commit** | Notifies plugins: `config verify` then `config apply` |

Plugins respond to notifications by querying hub for live/edit config, computing diff, and applying changes themselves.
<!-- source: internal/component/config/diff.go -- config diff computation -->

### Responsibilities

1. Parse config file using existing tokenizer
2. Validate against combined YANG schema (collected from plugins)
3. Store config as live/edit states
4. On commit: notify plugins (`config verify`, `config apply`)
5. Respond to plugin config queries (hub never pushes config)

### Config States

| State | Description |
|-------|-------------|
| **live** | Current running configuration |
| **edit** | Candidate configuration (being committed) |

On startup, live is empty, edit is loaded from file, then edit becomes live after all plugins apply.
On reload/commit, new edit is loaded, verified, then becomes live.

### Query Protocol

Plugins query config using text protocol:

```
#N query config <state> path "<handler-path>"
@N done data '<json>'
```

Where:
- `<state>` = `live` or `edit`
- `<handler-path>` = dot-separated path like `bgp.peer`

### Commit Cycle (Startup, SIGHUP, or CLI)

On any commit trigger:

1. Hub parses config file (or uses already-loaded edit)
2. Hub stores as edit state
3. Hub sends `config verify` to each plugin (by priority)
4. Each plugin queries live/edit, computes diff, validates
5. If all pass: Hub sends `config apply` to each plugin
6. Plugins apply changes
7. Hub: edit becomes live
8. Hub sends `config done` to all plugins

### Command Handling

| Command | Handler |
|---------|---------|
| `config commit` | Hub handles internally (verify + apply) |
| `config reload` | Hub re-reads file, then commits |
| `config validate` | Hub handles internally (verify only, no apply) |

---

## Internal Mechanics

### Process Topology

```
┌─────────────────────────────────────────────────────────────────────────┐
│                              ze (Hub Process)                            │
│                                                                         │
│  ┌─────────────────┐  ┌─────────────────┐  ┌─────────────────┐         │
│  │ SubsystemManager│  │  SchemaRegistry │  │   Config State  │         │
│  │                 │  │                 │  │                 │         │
│  │ plugins: map    │  │ modules: map    │  │ live: map       │         │
│  │   name → Handler│  │   name → Schema │  │ edit: map       │         │
│  │ priorities: map │  │ handlers: map   │  │                 │         │
│  │                 │  │   path → Plugin │  │                 │         │
│  └────────┬────────┘  └────────┬────────┘  └─────────────────┘         │
│           │                    │                                        │
│           │    ┌───────────────┴───────────────┐                       │
│           │    │        Handler Router         │                       │
│           │    │  FindHandler(path) → Plugin   │                       │
│           │    │  (longest prefix match)       │                       │
│           │    └───────────────────────────────┘                       │
│           │                                                             │
└───────────┼─────────────────────────────────────────────────────────────┘
            │
    ┌───────┴───────┬───────────────┬───────────────┐
    │ stdin/stdout  │ stdin/stdout  │ stdin/stdout  │
    │    pipes      │    pipes      │    pipes      │
    ▼               ▼               ▼               ▼
┌────────┐    ┌────────┐    ┌────────┐    ┌─────────────┐
│  BGP   │    │  RIB   │    │   GR   │    │ Third-Party │
│ Plugin │    │ Plugin │    │ Plugin │    │   Plugin    │
└────────┘    └────────┘    └────────┘    └─────────────┘
```

### Data Structures

**SchemaRegistry** stores schema information indexed by module:

| Field | Description |
|-------|-------------|
| `modules` | Map of module name -> Schema (module, namespace, yang, handlers, plugin) |
| `handlerIndex` | Map of handler path -> plugin name (for routing) |
<!-- source: internal/component/plugin/registration.go -- schema storage -->

**SubsystemHandler** tracks each plugin process:

| Field | Description |
|-------|-------------|
| `name` | Plugin identifier |
| `process` | OS process handle |
| `stdin/stdout` | Pipe endpoints for communication |
| `serialCounter` | Atomic counter for request/response matching |
| `pending` | Map of serial → response channel (for async matching) |
| `schemas` | Schemas this plugin declared |
| `commands` | Commands this plugin declared |

### Handler Routing (Longest Prefix Match)

```
Registered handlers:
  "bgp"      → bgp plugin
  "bgp.peer" → bgp plugin
  "rib"      → rib plugin

FindHandler("bgp.peer[address=192.0.2.1]"):
  1. Try exact match "bgp.peer[address=192.0.2.1]" → not found
  2. Strip key: "bgp.peer" → FOUND → return "bgp" plugin

FindHandler("bgp.peer[address=192.0.2.1].capability"):
  1. Try "bgp.peer[address=192.0.2.1].capability" → not found
  2. Strip segment: "bgp.peer[address=192.0.2.1]" → not found
  3. Strip key: "bgp.peer" → FOUND → return "bgp" plugin

FindHandler("unknown.path"):
  1. No matches found → return error UNKNOWN_HANDLER
```

### Freeze-After-Init (Lock-Free Dispatch)

<!-- source: internal/component/plugin/stage1/schema.go -- frozenSchema -->
<!-- source: internal/component/plugin/server/subsystem.go -- frozenSubsystems -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- frozenCommands -->

All three registries (SchemaRegistry, SubsystemManager, CommandRegistry) are populated during startup and never mutated during normal operation. After startup completes, each registry's `Freeze()` method creates an immutable snapshot stored via `atomic.Pointer`. Hot-path lookups (`FindHandler`, `Get`, `Lookup`) use `atomic.Load` on the frozen snapshot instead of acquiring a read lock.

| Registry | Hot-path method | Used by |
|----------|----------------|---------|
| SchemaRegistry | `FindHandler` | Nothing in the daemon calls it |
| SubsystemManager | `FindHandler` | Dispatcher.Dispatch (CLI/API) |
| CommandRegistry | `Lookup` | Dispatcher.Dispatch (CLI/API) |

Pre-freeze reads fall back to the RLock path. Post-freeze mutations (e.g., `Unregister` during plugin crash recovery) rebuild and republish the frozen snapshot atomically.

### Serial Matching (Concurrent Requests)

Hub maintains pending requests per plugin for concurrent operations:

```
Send request:
    serial := nextSerial()           // atomic increment → "a"
    pending[serial] = make(chan)     // create response channel
    write(stdin, "#a config verify ...")
    response := <-pending[serial]    // block until @a received
    delete(pending, serial)
    return response

Receive response (goroutine per plugin):
    for line := range stdout {
        serial, status, data := parse(line)  // "@a done" → "a", "done", ""
        if ch, ok := pending[serial]; ok {
            ch <- Response{status, data}
        }
    }
```

This enables concurrent verify/apply to different plugins while maintaining request/response correlation.

### Config Reload Flow

```
SIGHUP or "config reload" command
         │
         ▼
┌─────────────────────────────────────────────────────┐
│                       Hub                           │
│                                                     │
│  1. Re-read config file                             │
│  2. Parse against combined YANG                     │
│  3. Store as new edit state                         │
│  4. For each plugin (by priority):                  │
│       - Send: config verify                         │
│       - Handle query requests                       │
│       - Wait for done/error                         │
│  5. If all pass:                                    │
│       - For each plugin: Send config apply          │
│       - Edit becomes live                           │
│  6. Send: config done                               │
└─────────────────────────────────────────────────────┘
```

### YANG Validation (Hub Internal)

```
┌─────────────────────────────────────────────────────────────┐
│                       Hub Config Processing                 │
│                                                             │
│  ┌──────────────┐    ┌──────────────┐    ┌──────────────┐  │
│  │ YANG Loader  │    │  Validator   │    │   Tokenizer  │  │
│  │  (goyang)    │───▶│ schema tree  │    │ config file  │  │
│  └──────────────┘    └──────┬───────┘    └──────┬───────┘  │
│                             │                   │          │
│                             ▼                   ▼          │
│                      ┌─────────────────────────────┐       │
│                      │      Config Processor       │       │
│                      │                             │       │
│                      │  For each block:            │       │
│                      │  1. Parse tokens → data     │       │
│                      │  2. Map to handler path     │       │
│                      │  3. Validate vs YANG:       │       │
│                      │     - Type check            │       │
│                      │     - Range check           │       │
│                      │     - Pattern check         │       │
│                      │     - Mandatory fields      │       │
│                      │  4. Leafref validation      │       │
│                      │  5. Store in edit state     │       │
│                      └─────────────────────────────┘       │
└─────────────────────────────────────────────────────────────┘
```

---

## Error Codes

| Code | Meaning |
|------|---------|
| `INVALID_YANG` | YANG schema syntax error |
| `DUPLICATE_HANDLER` | Handler already registered by another plugin |
| `UNKNOWN_HANDLER` | No plugin handles this path |
| `VALIDATION_FAILED` | Semantic validation failed in handler |
| `LEAFREF_MISSING` | Referenced value doesn't exist |
| `TYPE_ERROR` | Value doesn't match YANG type |
| `RANGE_ERROR` | Value outside allowed range |
| `PATTERN_ERROR` | Value doesn't match pattern |
| `PARSE_ERROR` | Config file syntax error |

---

## Example: Third-Party Plugin

### Plugin YANG Schema

```yang
module acme-monitor {
  namespace "urn:acme:monitor";
  prefix acme;

  container acme-monitor {
    leaf endpoint {
      type string;
      mandatory true;
    }
    leaf interval {
      type uint32 {
        range "10..3600";
      }
      default 60;
    }
  }
}
```

### Config File

```
bus {
    endpoint acme {
        external {
            run "/opt/acme/monitor-plugin";
        }
    }
}

acme-monitor {
    endpoint "https://monitor.acme.example.com";
    interval 30;
}

bgp {
    peer transit-a {
        remote {
            ip 192.0.2.1;
            as 65002;
        }
    }
}
```

### Startup Flow

1. Hub forks `/opt/acme/monitor-plugin` (and ze bgp, etc.)
2. Each plugin sends `declare schema` messages with YANG content and priority
3. Hub collects all schemas, validates combined YANG
4. Hub parses config against combined schema, stores as edit
5. Hub sends `config verify` to each plugin (by priority)
6. Each plugin queries live/edit config, validates
7. All pass → Hub sends `config apply` to each plugin
8. Plugins apply changes, Hub promotes edit to live
9. Hub sends `config done` to all plugins

---

## Migration Path

**Hub separation phases are tracked in the umbrella spec `plan/spec-arch-0-system-boundaries.md`.**

### Dependency Diagram

```
Phase 1: Hub Foundation ──────► Phase 2: Config Parsing
                                        │
                                        ▼
                                Phase 3: Schema Routing
                                        │
                                        ▼
                                Phase 4: BGP Process Separation
                                        │
                                        ▼
                                Phase 5: Event/Command Routing
                                        │
                                        ▼
                                Phase 6: GR Plugin
                                        │
                                        ▼
                                Phase 7: Cleanup
```

### Foundation ✅ COMPLETE

**Already implemented** (see `internal/component/plugin/`):

- ✅ Forked subsystem processes (`cmd/ze-subsystem/`)
- ✅ 5-stage protocol via pipes (`internal/component/plugin/registration.go`)
- ✅ Bidirectional communication
- ✅ Command routing to forked processes
- ✅ SchemaRegistry with Register, FindHandler
<!-- source: internal/component/plugin/registration.go -- protocol implementation -->
<!-- source: internal/component/plugin/server/ -- plugin server -->

### Phase Overview

| Phase | Spec | Description |
|-------|------|-------------|
| 1 | `spec-hub-phase1-foundation.md` | Create `internal/component/hub/`, basic fork/pipe |
| 2 | `spec-hub-phase2-config.md` | Parse 3-section config, env handling |
| 3 | `spec-hub-phase3-schema-routing.md` | YANG validation, JSON delivery, query protocol |
| 4 | `spec-hub-phase4-bgp-process.md` | Move BGP code, ze bgp as child |
| 5 | `spec-hub-phase5-routing.md` | Event/command routing, SSH interface |
| 6 | `spec-hub-phase6-gr-plugin.md` | ze-gr.yang, capability injection |
| 7 | `spec-hub-phase7-cleanup.md` | Remove old code, update docs |

---

## Open Questions

| # | Question | Options |
|---|----------|---------|
| 1 | YANG validation library | libyang (C) vs goyang + custom (Go) |
| 2 | Schema format in messages | Raw YANG text vs file reference |
| 3 | Transaction rollback | Auto-rollback on apply failure vs partial state |

---

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order. | Waiting for a BGP reactor or a routing session before serving SSH. Starting routing before configured management access. Giving BGP ownership of SSH startup or teardown. | plan/records/ruling-essential-services-hold-boot.md | 2026-12-13 |
| Start eligible routing protocols in ascending order of configured `rib distance`. | Ignoring configured distances or maintaining a separate startup priority list. | plan/records/ruling-essential-services-hold-boot.md | 2026-12-13 |
| Start configured SSH without waiting for VPP firewall programming. Enforce service access rules from the first connection. | Blocking SSH on VPP readiness or bypassing a blocked SSH service. | plan/records/ruling-essential-services-hold-boot.md | 2026-12-13 |
| Stagger eligible routing protocol starts by one second, starting the first immediately. | Waiting for an independent protocol to finish startup or install routes before launching the next. Treating the gap as a timeout. | plan/records/ruling-essential-services-hold-boot.md | 2026-12-13 |
| The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits. Apply interfaces, then SSH, then eligible routing changes by configured RIB distance. Measure one second between the beginnings of successive protocol applies. | Ordering process launches instead of applying configuration in order. Delaying unrelated plugins or skipping the stops needed before an address move. | plan/records/ruling-essential-services-hold-boot.md | 2026-12-14 |
| Order BGP in the routing configuration apply sequence by `rib distance ebgp` (default 20) when any eBGP peer is configured, and by `rib distance ibgp` (default 200) when only iBGP peers are configured. | Always applying BGP at a fixed distance that ignores whether eBGP peers exist in the configuration. | plan/records/ruling-essential-services-hold-boot.md | 2026-12-14 |
| A Ze that runs as root on its own store refuses a change that sets `environment daemon user`, because it cannot change user once the store is open. A start that finds the setting stored goes on as root, ignores the setting and reports it. The reason is the rule that Ze always starts (`core-design.md`, 2026-11-26). The wording of this row is the main session's, not Thomas's. | Accepting the setting on such a Ze. Ending a start over it, except for the text of a pushed file. Ignoring it with no report. Refusing the other changes of a router that started with it. | plan/records/ruling-ze-always-starts.md | 2027-01-01 |

<!-- source: cmd/ze/hub/daemon_user.go -- settleDaemonUser, holdRootStore, verifyDaemonUser -->
<!-- source: internal/component/hub/yang/ze-hub-conf.yang -- leaf user -->

## Starting from an earlier accepted configuration

When `runYANGConfig` refuses startup configuration text (local CA block, plugin
module schema, load/parse/validation failure including policy routes, invalid
`plugin hub`, or failed schema evolution), it finishes teardown (stopping held
plugins and closing the store lock) and, if no stop signal is waiting and
cleanup succeeded, invokes `ConfigRescue`. The launcher executes the running
binary once in place (`crashlog.Exec`) with `env.StartupEnviron()` plus the
private `ze.internal.config.rescue` mark carrying only safe refusal metadata
(config path, reason, setting path, and line — never the refused value).

The second process clears the mark before starting any plugin, reads the
`recovery` pointer (`storage.ReadRecoveryConfig`), skips store-writing startup
steps (`TakePushedConfig`, downgrade recovery, and `BootRecord`), and installs a two-answer view on the bound store
handle (`storage.SetRescueRunning`). The refused text remains untouched.

That is the way back from the stored configuration and from an explicit file.
When the boot refuses the text of a pushed file, `RescueRequest.Pushed` is set and
the launcher executes the binary without the mark (`execAfterRefusedTry`). The new
process is an ordinary start: it keeps the file as `config-pushed.conf.refused`,
runs the stored configuration and accepts commits. When Ze refuses that one too,
this section applies to it.
<!-- source: cmd/ze/ze_core_start_recovery.go -- execAfterRefusedTry -->

During this state:

- `confirm.Window` enforces a `RescueGate` at the start of `Now`, `Confirmed`,
  and `WriteOutside` before any comparison. Changes (`WriteChange`) are always
  refused; replacements (`WriteReplacement`) are refused for explicit files and
  allowed for stored configurations; fleet hub pushes (`WriteHubPush`) are
  allowed.
- `activateAndReportRescue` populates `activeRescue` with the source mode,
  any excluded service blocks or data-plane features, and the 1-based rollback
  revision for stored configurations. `buildRescueReport` drives the terminal
  notice, one error log line under `doctor-config-rescue`, the runtime doctor
  check `hub-config-rescue` (`Order: 2800`), the `configuration` row of
  `show health` (degraded, with the doctor message), and SSH login warnings. All
  surfaces say "earlier configuration" and never expose refused values or the
  word "rescue" outside `doctor-config-rescue`.
- An accepted reload, import, rollback, restore, or hub push calls `endRescue`
  (clearing the overlay, `activeRescue`, and the window gate) and then moves
  the `recovery` pointer via `recordRecoveryIfSettled`.

Downgrade recovery does not set `activeRescue`: it publishes the saved
configuration as the active one, so nothing is refused. `recoverBootConfig`
records it, and the same doctor check and health row report it, under
`doctor-config-downgraded`. An accepted reload or the next start clears it.

<!-- source: cmd/ze/hub/earlier_config_health.go -- earlierConfigFindings, checkEarlierConfigHealth, recordDowngradeRecovery -->
<!-- source: cmd/ze/hub/rescue.go -- BuildRescueMark, newRescueGate, endRescue, recordRecoveryIfSettled -->
<!-- source: cmd/ze/hub/rescue_report.go -- buildRescueReport, activateAndReportRescue, checkConfigRescue, rescueLoginWarning -->
<!-- source: cmd/ze/hub/register_config_rescue.go -- init -->
<!-- source: cmd/ze/ze_core_start_recovery.go -- execRescueOrReport -->

## Related Documents

### Architecture

- [IPC Protocol](api/ipc_protocol.md) - Wire format, event structure
- [Process Protocol](api/process-protocol.md) - Plugin lifecycle, 5-stage startup
- [YANG Config Design](config/yang-config-design.md) - VyOS-inspired YANG design
- [VyOS Research](config/vyos-research.md) - VyOS configuration architecture

### Implementation

- [Design History](../../plan/learned/DESIGN-HISTORY.md), "Plugin system: architecture" - subsystem infrastructure history (retired summary 149). Its Abandoned approaches subsection records the two shapes this protocol replaced: a separate registry for internal handlers, and a central `RegisterDefaultHandlers()`

### Source Code

- `cmd/ze-subsystem/main.go` - Forked subsystem binary
- `internal/component/plugin/registration.go` - 5-stage protocol parsing
- `internal/component/plugin/process/` - Process pipe communication
- `internal/component/plugin/server/` - Plugin server
<!-- source: internal/component/plugin/registration.go -- protocol parsing -->
<!-- source: internal/component/plugin/process/ -- process management -->

---

**Last Updated:** 2026-01-25
