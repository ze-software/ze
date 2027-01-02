# Ze System Architecture

**Status:** Superseded / legacy design note (kept for background only)
**Last Updated:** 2026-01-30
**Purpose:** Describes Ze's hub/orchestrator mode with separate plugin processes

---

> **Legacy document.** The hub/orchestrator concepts below are still broadly
> accurate, but several concrete details have changed and its examples no longer
> match the shipping system:
>
> - The daemon is started with `ze start <config-file>`. The bare `ze <config-file>`
>   launch form was removed from the CLI; the examples below have been corrected to
>   the surviving form.
> - The configuration examples use `session asn` for AS numbers and `group` for
>   peer groups. See [configuration syntax changes](../../reference/deprecations/index.md)
>   and [config syntax](https://github.com/ze-software/ze/blob/main/docs/architecture/config/syntax.md).
> - Some shipped plugins support their own process via `internal <name>;` with
>   `process separate;`. For the system RIB, write `internal rib; process
>   separate;`. Its selected view and forwarding publication use the
>   authenticated process protocol described below.
> - The source tree is organised under `internal/core`, `internal/component`, and
>   `internal/plugins`; there is no `internal/bgp/...` layout as sketched below.
>
> For the current architecture see [Core Design](https://github.com/ze-software/ze/blob/main/docs/architecture/core-design.md) (canonical) and
> [Hub Architecture](https://github.com/ze-software/ze/blob/main/docs/architecture/hub-architecture.md).

---

## System RIB process boundary

The daemon's Loc-RIB applies import policy and selects across protocols once.
The system RIB consumes that selection inside the daemon or in a subprocess.
An internal instance reads the authority directly. An external instance holds
a read-only selected projection and runs the same recursive resolver and
forwarding worker. Candidate commands query the daemon's full candidate state.
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewMonitoredClient -->
<!-- source: internal/component/sysrib/route_view_worker.go -- consume -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- candidates -->

The daemon acknowledges distance changes after authoritative reselection. It
also fences forwarding output by process generation and consumed cursor.
Reset or process loss withdraws only that session's outstanding output. A
replacement waits for cleanup, then reconstructs its view before publishing.
The [unified Loc-RIB](https://github.com/ze-software/ze/blob/main/docs/architecture/rib/unified-locrib.md#authoritative-selected-views)
and [process protocol](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#system-routing-views) specify
the ordering and retention bounds.
<!-- source: internal/component/sysrib/route_view_distances.go -- applyDistances -->
<!-- source: internal/component/sysrib/route_view.go -- open, cleanupLocked -->
<!-- source: internal/component/sysrib/route_view_output.go -- publish, withdraw -->

## Build personalities

The repository builds `ze` and `le` from the one `cmd/ze` codebase. The root
`./ze` launcher executes the cached `bin/ze` personality and builds it only
when that cache is absent. The root `./zem` and `./zem-demo` scripts do the
same for `bin/zem` and `bin/zem-demo`, the fleet manager: `cmd/ze` with the
core, the web and SSH servers and the fleet interface, and no protocol, the
demo adding the sample estate to the fleet pages
(`docs/architecture/fleet-interface.md`, "Building and starting the fleet
manager: `./zem` and `./zem-demo`"). The three scripts share their build
steps through the sourced root file `launcher-lib`. On Linux, `./ze` alone also
embeds the cached VPP bundle, or says that this ze has none
(`docs/architecture/appliance/build-artifacts.md`, "Embedding the bundle in a
local build").
<!-- source: ze -- the launcher_build call -->
<!-- source: zem -- the zem_tags line -->
<!-- source: zem-demo -- the zem_demo_tags line -->
<!-- source: launcher-lib -- launcher_build -->

The root `./le` is a dispatcher, and `bin/le` is an identical copy of it that
`./le` installs by rename whenever the two differ. Both run the newest build in
`bin/builds/<UTC commit time>-<short sha>/le`. A build is compiled from a
`git archive` export of HEAD, never from the working tree, so no session's
half-written edit reaches the le every other session runs. Each build records
its input key, the git tree hash of le's inputs (`internal cmd pkg api vendor
go.mod go.sum feature-gates.txt feature-tags`) at its commit. When HEAD's key
differs and the newest build landed 15 minutes ago or more, one call starts a detached candidate build and still runs the newest;
the candidate is smoke-tested in a dot-prefixed staging directory and renamed
into place only once it passes. A build that does not start is moved aside to
`bin/builds/.failed-<name>` and the next newest runs, and `./le rollback` does
the same on demand. `--update` is gone and says so with exit 2.
`docs/contributing/running-commands.md`, "Launcher builds do not overwrite
running binaries", carries the whole behaviour.

`./le --name <name>` takes one session off the shared builds. The launcher
consumes the option, builds `bin/le-<name>/le` from the working tree with the
same tags and toolchain pin as the shared build, and rebuilds it on every call;
`--name session` derives the name from the session id. The file keeps the name
`le` because `defaultDispatch` selects the personality with
`registry.LookupRoot(binaryName())`, so the session name goes on the directory.
The launcher carries the name into the process, and `refuseWrongBuildName`
refuses to answer when the running binary is a different build.
<!-- source: le -- choose_build, start_candidate, set_aside, session_name -->
<!-- source: cmd/ze/le_build_name.go -- refuseWrongBuildName -->

The same selection lets `le` run inside a container. The perf runner
cross-builds `le` for linux with `CGO_ENABLED=0` and the tags of the launcher's
build, and mounts it at `/usr/local/bin/le` in the sender container, where
`le perf send` measures the DUT. The file is named `le`, so it selects root
`le`. The container starts with no launcher environment, so
`ZE_LE_BUILD_NAME` is unset and `refuseWrongBuildName` answers 0.
<!-- source: internal/test/perfrunner/run.go -- buildLinuxBinary -->
<!-- source: internal/test/perfrunner/run.go -- runPerf -->

A Go test process is a new fixture boundary, not a continuation of the named
le build. Native test environments remove every spelling of the outer build
name and checkout root. Fixture binaries receive their own explicit environment;
functional suite binaries likewise drop the outer build name but retain their
selected checkout. These boundaries do not change `refuseWrongBuildName`: an
explicit wrong identity still refuses the child.
<!-- source: internal/le/go/toolchain/gotoolchain.go -- Environment -->
<!-- source: internal/le/test/functional/binaries.go -- BinarySet.Environment -->


### A role taken before command dispatch

A `ze` process is not always answering a command line. Two roles replace it,
and `dispatchMain` selects each from the environment before crash logging,
version stamping, flag parsing and command dispatch, in this order:

| Order | Selected by | Role | Owner |
|-------|-------------|------|-------|
| 1 | An environment key a package registered with `earlyrole.Register` | Whatever that package registered. The process is another program's child, so none of ze's own startup applies to it | The registering package |
| 2 | The session seed directory key | The session seed init (`docs/contributing/running-commands.md`) | `internal/core/seedinit` |

`internal/core/earlyrole` is an always-on leaf that names no feature. A role's
owner registers its key and its function from its own `init()`, so a build
without the owner holds no such role, and `earlyrole.Dispatch` answers "not
handled" for every environment. A key selects its role by being present,
whatever its value: the role judges the value, and a damaged one is never read
as an ordinary command line. Two registered keys in one environment are
refused before either role runs.

The one role registered today is the container init: the runtime library
starts `ze` again as a container's first process and marks it with its own
environment key, and the container plugin registers that key
(`docs/architecture/container/runtime.md`, "The init role"). The seed role
stays a leaf of its own, because its contract checks arguments and inherited
descriptors that an early role has none of.

<!-- source: cmd/ze/dispatch.go -- dispatchMain -->
<!-- source: internal/core/earlyrole/earlyrole.go -- Register, Dispatch -->
<!-- source: internal/plugins/container/register_initrole_linux.go -- libraryInitKey, runInitRole -->

### Composition roots

Both personalities use the command registry and pipe engine. Their composition
roots remain separate: a normal `ze` build imports no `internal/le` package,
while the non-default `ze_le` build companion imports `internal/le/register.go`
and exposes its inventory under `ze le`. Shipped builds do not enable `ze_le`.

<!-- source: cmd/ze/ze_le_register.go -->
<!-- source: internal/le/le/root/dispatch.go -- Dispatch -->

Root help combines registered root commands with the YANG command tree. Each
top-level name appears once: a registered root keeps its declared section and
summary, and YANG verbs without a root declaration appear under Operations
with their generated summaries.
<!-- source: cmd/ze/ze_core_usage.go -- zeUsage -->

---

## Overview

Ze supports two operating modes:

| Mode | Trigger | Description |
|------|---------|-------------|
| **In-process** | `bgp { }` block in config | BGP daemon with in-process plugins (simpler, default) |
| **Hub mode** | `bus { endpoint ... { external { ... } } }` or `process separate;` | Hub orchestrates separate plugin processes (this doc) |

**This document describes Hub mode.**

In hub mode, Ze runs as a **hub process** (`ze`) that orchestrates separate **plugin processes** communicating via pipes. This architecture enables:
<!-- source: internal/component/plugin/server/ -- plugin server orchestration -->

- Language freedom (plugins can be Go, Python, Rust, etc.)
- Crash isolation (BGP crash doesn't kill RIB)
- Independent development and testing
- Third-party extensibility

### Request Metadata Ownership

Request-scoped metadata is owned by the transport wiring, not by command
payloads. REST, gRPC, SSH exec, and SSH interactive sessions extract trusted
caller information (`username`, `remoteAddr`, request cancellation context)
at the edge, then pass it through the shared API engine or dispatcher.

The hub composition root converts that metadata into
`pluginserver.CommandContext`; builtin handlers, subsystem dispatch, and plugin
RPC routing derive child contexts from it. Plugin JSON payloads and command
strings do not carry or override identity metadata.

```
                           ┌─────────────────────┐
                           │ ze start config.conf│
                           │      (hub)          │
                           └──────────┬──────────┘
                                      │
           ┌──────────────────────────┼──────────────────────────┐
           │                          │                          │
           ▼                          ▼                          ▼
    ┌─────────────┐           ┌─────────────┐           ┌─────────────┐
    │   ze bgp    │           │   ze rib    │           │  ze gr      │
    │  (process)  │           │  (process)  │           │  (process)  │
    └─────────────┘           └─────────────┘           └─────────────┘
```

---

## Running Ze

### Basic Usage

```bash
# Start Ze with a config file
ze start config.conf

# The hub process:
# 1. Parses the config file
# 2. Forks plugin processes (ze bgp, ze rib, etc.)
# 3. Routes config to each plugin
# 4. Coordinates startup via 5-stage protocol
# 5. Routes commands and events between plugins
```

### Process Hierarchy

When running, you'll see these processes:

```
$ ps aux | grep ze
user  1234  ze start config.conf    # Hub process
user  1235  ze bgp                  # BGP protocol handler
user  1236  ze rib                  # Adj-RIB tracking
user  1237  ze gr                   # Graceful Restart
user  1238  /opt/acme/plugin        # Third-party plugin
```

---

## Configuration File

The hub parses the entire config file (like VyOS):
1. Parse config syntax
2. Validate against combined YANG schema (all plugins)
3. Convert to internal map-of-maps structure
4. Route JSON subtrees to plugins based on handler registration

The config file has three sections, parsed in order:

### Section 1: Environment

Global settings applied before forking processes. The block is `environment`,
modeled in `ze-hub-conf.yang` like every other top-level block.

```ze
environment {
    daemon {
        pid /var/run/ze.pid
    }
}
```

An older `env { }` block existed for a second runtime that parsed the config
itself. That runtime is deleted, and `env { }` is not a top-level keyword: it
fails `ze config validate` and it fails at boot, with the same message.

### Section 2: Bus Endpoint Declarations

The `bus` block names the plugins and selects their placement. BGP runs
in the daemon. This example starts the BGP RIB separately and keeps
Graceful Restart in the daemon.

```ze
bus {
    endpoint rib {
        internal bgp-rib;
        process separate;
    }
    endpoint gr {
        internal bgp-gr;
    }
}
```

A plugin declares in its Stage-1 registration what its own failure means:
`restart`, `ignore` or `fatal`. That declaration decides what ze does. The
`respawn` leaf states what the operator expects, and it can only ask for less
than the declaration permits: `respawn false` leaves a plugin stopped that would
have been started again, and `respawn true` against a plugin that declares it
must not be restarted stops ze at startup with an error naming both sides.

### Section 3: Plugin Configuration

Configuration for each plugin. Routed by the hub to the appropriate process.

```ze
bgp {
    router-id 192.0.2.2;
    session { asn { local 65001; } }
    group upstream {
        peer transit-a {
            connection {
                local { ip 192.0.2.2; accept true; }
                remote { ip 192.0.2.1; connect false; }
            }
            session {
                asn { remote 65002; }
                family {
                    ipv4/unicast { prefix { maximum 1000000; } }
                }
                capability {
                    graceful-restart {
                        short-lived { restart-time 120; }
                    }
                }
            }
        }
    }
}
```

---

## Plugin Types

### Built-in Plugins

Shipped with Ze, same binary:

| Plugin | Binary | Purpose |
|--------|--------|---------|
| `bgp` | `ze bgp` | BGP protocol, sessions, FSM, peer-to-peer routing |
| `rib` | `ze rib` | Adj-RIB-Out tracking, sent-route replay on reconnect |
| `adj-rib-in` | `ze adj-rib-in` | Adj-RIB-In storage in binary records, received-route replay |
| `gr` | `ze gr` | Graceful Restart capability injection |

### Third-Party Plugins

Replace `./configured-plugin` with an installed executable that speaks the
plugin protocol and declares the `my-plugin` configuration root. Validation
queries the executable for its declaration. In this example, the plugin's YANG
module defines a boolean `enabled` leaf.

```ze-bus-external
bus {
    endpoint my-plugin {
        external {
            run "./configured-plugin";
            respawn true;   # Only if the plugin declares failure-policy restart
        }
    }
}

my-plugin {
    # Config routed here based on plugin's YANG schema
    enabled true;
}
```

### Augmenting Plugins

The Graceful Restart plugin extends the BGP schema. For a peer outside a
group, `ze-graceful-restart.yang` attaches its configuration to the peer's
session.

```yang
augment "/bgp:bgp/bgp:peer/bgp:session/bgp:capability" {
    uses graceful-restart-config;
}
```

The same grouping applies to a group or a peer inside one. Here a standalone
peer advertises a restart time of 120 seconds.

```ze
bgp {
    router-id 192.0.2.2;
    peer transit-a {
        connection {
            local { ip 192.0.2.2; }
            remote { ip 192.0.2.1; }
        }
        session {
            asn { local 65001; remote 65002; }
            family {
                ipv4/unicast { prefix { maximum 1000000; } }
            }
            capability {
                graceful-restart {
                    short-lived { restart-time 120; }
                }
            }
        }
    }
}
```

The plugin registers for the `bgp` configuration root. The peer's
`session capability graceful-restart` block controls the capability Ze
sends in its OPEN message. See [Graceful Restart](../../guides/graceful-restart/index.md)
for the restart timer and address family settings.
<!-- source: internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang -- graceful-restart-config -->
<!-- source: internal/component/bgp/plugins/gr/register.go -- init -->

### GR Plugin Coordination

GR plugin coordinates with BGP and RIB via commands and events:

```
ze gr                         ze (hub)                      ze bgp
   │                             │                             │
   │◄── config (JSON subtree) ───│                             │
   │                             │                             │
   │── capability hex 64 ... ───►│─── (routes to BGP) ────────►│
   │   peer 192.168.1.1          │      (BGP stores for OPEN)  │
   │                             │                             │
   │── request subscribe bgp.peer.*►│                             │
   │                             │                             │
   │                             │◄── event bgp.peer.restart ──│
   │◄── event bgp.peer.restart ──│                             │
   │                             │                             │
   │── rib defer peer X ────────►│─────────────────────────────│──► ze rib
   │                             │                             │
```

**Key points:**
- GR uses `capability hex <code> <value> peer <addr>` format
- Hub routes capability commands to BGP
- GR subscribes to peer events (restart, up, down)
- GR coordinates with RIB for route deferral during restart

---

## CLI Commands

See [Command Ownership](../command-ownership/index.md) for the plugin self-containment
pattern: how each component owns its CLI commands, YANG schema, and tests.

### Command Routing

The `ze` binary can answer some commands locally. For example, these commands
list the registered schemas and print the BGP configuration module in a
build that includes BGP.

```bash
ze schema list
ze schema show ze-bgp-conf
```
<!-- source: internal/component/config/schema/cli/main.go -- cmdList, cmdShow, buildSchemaRegistry -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- module ze-bgp-conf -->

### How CLI Works

For live state, the CLI sends the command to the daemon over SSH. The
daemon uses the registered command path to select the handler. For example,
`show bgp peer` lists configured peers. To limit the response to a peer
named `upstream1`, pass the whole command to `ze cli -c` in quotes so the
shell leaves the pipe for Ze.

```bash
ze show bgp peer
ze cli -c "show bgp peer | limit name upstream1"
ze show rib bgp
```
<!-- source: internal/component/cli/client/main.go -- runBGP, newCLIClient, runOne -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- show bgp peer -->
<!-- source: internal/component/sysrib/yang/ze-sysrib-cmd.yang -- show rib -->

The last command reads the BGP routing information base (RIB). To
re-advertise routes to a peer, see the `clear bgp rib out` entry in the
[command reference](../../guides/command-reference/index.md).
<!-- source: internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang -- clear bgp rib out -->

### System Commands

`ze signal status` requests the daemon's status over SSH. After you edit the
file that the daemon started from, `ze signal reload` asks the daemon to
read it again. The daemon checks the new configuration before it applies
the changes.
<!-- source: internal/plugins/signal/main.go -- commands, Run -->
<!-- source: cmd/ze/hub/main_reload.go -- newRequestReloadFunc, signalReload, runReloadContext -->

---

## Event Flow

Plugins communicate via events routed through the hub.

### Event Subscription

Plugins subscribe to events during startup:

```
# ze rib subscribes to BGP events
request subscribe bgp event update
```

### Event Publishing

When something happens, plugins publish events:

```
# ze bgp publishes peer state change
event bgp.peer.up peer=192.0.2.1 asn=65002
```

### Event Routing

Hub routes events to subscribers:

```
ze bgp                        ze (hub)                      ze rib
   │                             │                             │
   │ (peer establishes)          │                             │
   │── event bgp.peer.up ───────>│                             │
   │   peer=192.0.2.1            │                             │
   │                             │── event bgp.peer.up ───────>│
   │                             │   peer=192.0.2.1            │
   │                             │                             │
   │ (UPDATE received)           │                             │
   │── event bgp.update ────────>│                             │
   │   {...}                     │── event bgp.update ────────>│
   │                             │   {...}                     │
```

---

## Startup Sequence

### 10-Step Protocol

```
1. Hub parses environment { }      → Set global settings (api-socket, log level, etc.)
2. Hub parses bus { } block        → Build endpoint list from ze-plugin-conf.yang
3. Hub forks each plugin           → ze bgp, ze rib, ze gr, third-party, ...
4. Each plugin: Stage 1            → Declare YANG module + handlers
5. Hub registers schemas           → Build handler routing table (SchemaRegistry)
6. Hub parses remaining config     → Full parse, validate against combined YANG
7. Hub converts to JSON            → Map-of-maps structure
8. Hub routes JSON to plugins      → Each plugin gets its subtree (Stage 2)
9. Plugins: Stage 3-4              → Capability declarations, registry sharing
10. Plugins: Stage 5               → Ready, start operating
```

Plugins subscribe to events for runtime coordination after startup.

### 5-Stage Protocol (Per Plugin)

Each plugin runs the five-stage startup with the hub, every stage a YANG RPC
over the plugin's one connection: registration, config, capability, registry,
ready. The RPC of each stage, its input and its answer are in
`docs/architecture/api/process-protocol.md`, "5-Stage Startup Protocol".
An earlier text-line form of these stages (`declare schema ...`,
`config verify`, `config done`, `capability hex ...`, `registry cmd ...`,
`ready`) is retired, and the daemon reads none of it.
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput -->

---

## Config Notification to Plugins

A plugin receives only the config roots it declares. At start they arrive in
the Stage 2 `configure` callback, and a later change arrives as a transaction:
verify, apply and rollback callbacks, each plugin answering for its own roots
(`docs/architecture/config/transaction-protocol.md`). The hub does not answer
config queries from plugins, and no shared diff library exists.

---

## YANG Schema

See [Command Ownership](../command-ownership/index.md) for how command YANG schemas use
container merge to live in their owning component rather than a central verb
package.

### What YANG Provides

- Type validation (ranges, patterns, enums)
- Cross-reference validation by `leafref` and `instance-identifier`, whose
  referred instance must exist in the whole config (RFC 7950 Section 9.9.3);
  a reference no YANG path can express is a string a `ze:validate` function
  checks
- Schema-driven config routing

### Schema Registration

During Stage 1, a plugin brings its YANG modules in the `schemas` field of
`declare-registration`, one `SchemaDecl` per module text
(`docs/plugin-development/schema.md`). A compiled-in plugin sends none: its
yang package embeds its modules and registers them from `init()`
(`docs/architecture/config/yang-config-design.md`, "Module Loading").
<!-- source: pkg/plugin/rpc/types.go -- SchemaDecl -->

### Existing YANG Modules

| Module | Location | Defines |
|--------|----------|---------|
| `ze-types` | `yang/ze-types.yang` | Common types (asn, ip-address, etc.) |
| `ze-bgp-conf` | `internal/component/bgp/yang/ze-bgp-conf.yang` | `container bgp` with peers, families |
| `ze-plugin-conf` | `internal/component/plugin/yang/` | `container plugin` for process declarations <!-- source: internal/component/bgp/yang/ -- BGP YANG schemas --> <!-- source: internal/component/plugin/yang/ -- plugin YANG schemas --> |
| `ze-rib` | `internal/component/bgp/plugins/rib/yang/ze-rib.yang` | Augments `ze-bgp-conf` with `container rib` |
| `ze-graceful-restart` | `internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang` | Augments `ze-bgp-conf` for graceful-restart |
| `ze-hostname` | `internal/component/bgp/plugins/hostname/yang/ze-hostname.yang` | Augments `ze-bgp-conf` for FQDN capability |

**Note:** Plugin YANG schemas augment `ze-bgp-conf` to extend the configuration tree. Each plugin owns its YANG in a `schema/` subdirectory.

### YANG Augment Merging

Plugins can augment other plugins' YANG schemas. Hub merges all YANG modules into a single consistent view:

1. Each plugin declares its YANG module in Stage 1
2. Hub collects all modules
3. Hub merges augments into base modules
4. Hub validates combined schema is consistent

**Conflict handling:** If two plugins define conflicting augments (same path, different definitions), hub refuses to start. The plugins are incompatible.

---

## Package Structure

**Planned (aspirational).** This is the target package structure, not the current layout. See `docs/architecture/overview.md` for the actual directory structure.


```
internal/
├── hub/                    # Hub/orchestrator (protocol-agnostic)
│   ├── hub.go              # Core hub
│   ├── process.go          # Fork and manage child processes
│   ├── router.go           # Route commands/events
│   └── config.go           # Parse env and plugin blocks
│
├── plugin/
│   ├── bgp/                # BGP plugin (moved from internal/bgp/)
│   │   ├── message/        # BGP wire format
│   │   ├── attribute/      # Path attributes
│   │   ├── nlri/           # NLRI types
│   │   ├── capability/     # BGP capabilities
│   │   ├── fsm/            # State machine
│   │   ├── rib/            # Peer-to-peer routing (moved from internal/rib/)
│   │   └── reactor/        # BGP-specific reactor (moved from internal/reactor/)
│   │
│   ├── rib/                # Adj-RIB tracking plugin
│   │   ├── rib.go
│   │   └── storage/
│   │
│   ├── gr/                 # Graceful Restart plugin
│   │
│   ├── server.go           # Plugin server (reused by hub)
│   ├── handler.go          # Command/event dispatch
│   ├── schema.go           # SchemaRegistry
│   └── subsystem.go        # 5-stage protocol
│
├── yang/                   # YANG loader and validator
│   ├── loader.go
│   └── validator.go
│
└── config/                 # Config parsing (shared)
```

---

## Signals

| Signal | Handler | Action |
|--------|---------|--------|
| `SIGHUP` | Hub | Reload configuration |
| `SIGTERM` | Hub | Graceful shutdown (notify all plugins) |
| `SIGINT` | Hub | Graceful shutdown |
| `SIGUSR1` | Hub | Dump state/metrics |

### Config Reload (SIGHUP)

```
1. Hub receives SIGHUP
2. Hub re-parses config file
3. Hub diffs current vs new config
4. Hub sends verify/apply for changes to affected plugins
5. Plugins apply changes (add/remove peers, etc.)
```

---

## Benefits of This Architecture

| Benefit | Description |
|---------|-------------|
| **Crash Isolation** | BGP crash doesn't affect RIB; processes restart independently |
| **Language Freedom** | Plugins can be written in any language |
| **Independent Development** | Test and develop plugins separately |
| **Third-Party Extensibility** | Anyone can write plugins |
| **Resource Limits** | Each process can have memory/CPU limits |
| **Debugging** | Attach debugger to single process |
| **Hot Reload** | Replace plugin binary without full restart (future) |

---

## Security Model

### Privilege Dropping (ExaBGP Pattern)

When `ze.user` is configured, `ze start` drops root privileges early: before
`crashlog.Init()`, before it opens or creates `database/`, before
`joinDeclaredPlugins` and `eng.Start`, and before `writePIDFile`.

1. `ze start` reads `ze.user` and `ze.group` from the OS environment first
   (`privilege.DropConfigFromEnv`). For an explicit file (`ze start <file>`) or
   stdin (`ze start -`) when OS environment `ze.user` is unset, `config.FirstPass`
   reads `environment { daemon { user ...; } }` and does not write the daemon
   environment before step 5 (`PublishEnvironment`).
2. `privilege.Drop` switches supplementary groups, primary group, and user ID in
   the canonical order `setgroups` -> `setgid` -> `setuid`.
3. On Linux, `privilege.Drop` retains and narrows `CapEff`, `CapPrm`, `CapInh`,
   and `CapAmb` across every OS thread in the process to the held subset of
   `privilege.DaemonCapabilities` (`DaemonCapabilities & CapPrm & (CapBnd |
   CapInh)`), shedding all other root capabilities:
   - pre-checks `PR_GET_SECUREBITS` before `setuid` so `SECURE_KEEP_CAPS_LOCKED`
     (with `SECURE_KEEP_CAPS` unset) or `SECURE_NO_CAP_AMBIENT_RAISE` refuses
     before any irreversible credential switch.
   - sets `PR_SET_KEEPCAPS` across all OS threads when not already enabled,
     switches credentials, and clears `PR_SET_KEEPCAPS` afterward only if `Drop`
     enabled it.
   - applies two-word `LINUX_CAPABILITY_VERSION_3` `SYS_CAPSET` and
     `PR_CAP_AMBIENT` across all OS threads through `syscall.AllThreadsSyscall` /
     `AllThreadsSyscall6` so every thread and every forked plugin inherits the
     ambient set.
   - leaves `CapBnd` and `PR_SET_NO_NEW_PRIVS` untouched so restricted root
     environments without `CAP_SETPCAP` and external file-capability helpers
     continue to work.
   - verifies UID, GID, and all four capability sets from `/proc/self/status`,
     refusing startup with an `*opererr.Error` carrying
     `privilege.CapabilityRemedy` when keeping or raising the held set fails.
4. After `privilege.Drop`, `crashlog.Init()` arms crash capture, `ze start`
   opens or creates `database/` and `database.lock`, `joinDeclaredPlugins` and
   `eng.Start` fork plugins and bind listeners, and `writePIDFile` writes the
   PID file, all as `ze.user` holding `DaemonCapabilities`.

On bare `ze start` without `ZE_USER` in the OS environment, Ze keeps strict
store ownership checks (`secureNode`), and it cannot switch UID under an open
root-owned store. A Ze that runs as root on a store on disk therefore refuses each
change that sets `environment { daemon { user ...; } }`: a commit, an import, a
reload and a fleet push. A start that finds the setting stored ignores it, stays
root and reports it under `doctor-service-not-started`, so that the router can
still be reached and corrected.
<!-- source: cmd/ze/hub/daemon_user.go -- settleDaemonUser, verifyDaemonUser -->

Because `privilege.Drop` sheds `CAP_DAC_OVERRIDE` and `CAP_SYS_MODULE`, the
containing config directory and any PID file directory must be writable by
`ze.user`. On vendor Linux kernels, `kmodloader.LoadForStart` runs post-drop
without `CAP_SYS_MODULE`, so load missing kernel modules beforehand with
`ze kernel module load` or `modprobe` (matching `ze.service`).

The target user and group are configured through environment variables (or
`environment { daemon { user ...; } }` for the user):

| Variable | Underscore form | Purpose |
|----------|-----------------|---------|
| `ze.user` | `ze_user` | User to switch to early in `ze start`, before crashlog initialization, store open or create, plugin forks, engine start, and PID file creation |
| `ze.group` | `ze_group` | Group to switch to (default: primary group of user) |

When `ze.user` is not set, no privilege dropping occurs. When the process is
already non-root, `Drop` returns `nil` without changing credentials.

Implementation: `internal/core/privilege/` (`drop_linux.go` on Linux, and
`drop_unix.go` on Darwin and the BSDs for UID/GID switching only).
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/pidfile.go -- writePIDFile -->
<!-- source: internal/core/privilege/drop.go -- DropConfigFromEnv -->
<!-- source: internal/core/privilege/drop_linux.go -- Drop, applyRetainedCapabilities -->
<!-- source: internal/core/privilege/drop_caps.go -- parseStatusCapabilities, retainedDaemonCapabilityMask, checkDropSecurebits, verifyDroppedCapabilities -->
<!-- source: internal/core/privilege/drop_unix.go -- Drop -->

### Capabilities without root

`privilege.DaemonCapabilities` is the one declaration of the capabilities a
non-root daemon runs with: `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`
and `CAP_BPF`, each with its kernel bit and what Ze needs it for. The systemd unit
grants exactly that set, ambient and bounding alike; `privilege.Drop` on Linux
reads the same set as the exact capability ceiling retained in `CapEff`, `CapPrm`,
`CapInh`, and `CapAmb` across a `ze.user` privilege drop; `CheckPrivileges` takes
the generic inventory of the ones this process lacks, reading the effective set
of a root process like any other; the per-test netns mode of
`./le test qemu all` runs ze with the same set (`netnsDaemonCapBits`); and a unit
capability test (`unit_capabilities_integration_linux_test.go` in the package
that owns the program, for traffic-usage, the IPsec ESP form fast path and the
IPsec application override guard) loads each eBPF program from a non-root
process holding exactly it, which is how the verifier's unprivileged rules are
proven. Each kernel bit is written out, because
`golang.org/x/sys/unix` declares the `CAP_` constants on Linux alone, and
`TestDaemonCapabilityBitsAreTheKernels` compares it with that constant.

A missing capability is not a problem by itself, because the inventory is taken
before the config is read and a config that uses nothing the capability serves
runs without it: an interfaces-and-SSH config starts with `CAP_NET_ADMIN` alone.
So the inventory is information. The hub logs it at debug at start
(`logDaemonCapabilities`), with no doctor code and no remedy, and the
`daemon-capabilities` runtime check shows it in `show doctor` as an `info` row
under `doctor-daemon-capability-missing` that never makes the box not ready
(`docs/architecture/doctor-and-health-checks.md`, "Three severities"). A process
whose set cannot be read is logged and shown as one whose capabilities Ze cannot
determine. Each configured feature that needs a capability checks for it at
start and reload, or when an on-demand operation is invoked, and reports its own
impact under its own code.

Every site that reports a missing capability takes its remedy from
`privilege.CapabilityRemedy`, so the operator reads one wording everywhere. The
remedy depends on `privilege.DaemonServiceMembership`, read from the cgroup v2
line of `/proc/self/cgroup`:

| Membership | When | Remedy |
|------------|------|--------|
| `ze.service` | the cgroup path's last element is `privilege.ServiceUnit`, the unit the installer writes | `DaemonCapabilitiesFix` (`sudo systemctl stop ze && sudo ze install systemd --force --start`) when the unit's set holds every capability named; a `sudo systemctl edit ze` drop-in for one outside it |
| other | the path was read and names another unit, a session, a container root | restart ze as root, or holding the capabilities named: ambient capabilities from whatever starts ze, or `setcap` on the binary |
| unknown | no cgroup v2 line, an unreadable file, or not Linux | the same as other, after saying Ze could not tell whether it runs under `ze.service`, and why |

A systemd command is offered only when Ze establishes that the process runs
under `ze.service`: for any other process the unit is not what started it, and
reinstalling it changes nothing. The same membership gate governs every other
fix that mentions `systemctl` through `privilege.ServiceRemedy` (choosing
between a `ze.service` command and a non-systemd remedy) and
`privilege.RestartRemedy` (returning `sudo systemctl restart ze` under
`ze.service`, and otherwise explaining that no single command restarts an
unsupervised daemon and naming `ze signal stop` followed by starting `ze`
again).
<!-- source: internal/core/privilege/capabilities.go -- DaemonCapabilities, DaemonCapabilitiesFix -->
<!-- source: internal/core/privilege/check_linux.go -- CheckPrivileges, effectiveCapabilities -->
<!-- source: internal/core/privilege/membership.go -- ServiceUnit, DaemonServiceMembership, membershipFromCgroup, CapabilityRemedy, ServiceRemedy, RestartRemedy -->
<!-- source: cmd/ze/hub/main.go -- logDaemonCapabilities -->
<!-- source: internal/component/doctor/checks_daemon_capabilities.go -- daemonCapabilitiesCheck, checkDaemonCapabilities -->
<!-- test: internal/core/privilege/membership_test.go TestMembershipFromCgroup -->
<!-- test: internal/core/privilege/membership_test.go TestCapabilityRemedy -->
<!-- test: internal/core/privilege/membership_test.go TestServiceRemedy -->
<!-- test: internal/core/privilege/membership_test.go TestRestartRemedy -->
<!-- test: cmd/ze/hub/capabilities_log_test.go TestLogDaemonCapabilitiesNeverWarns -->
<!-- source: internal/plugins/systemd/unit.go -- writeCapabilities -->
<!-- source: internal/test/runner/caps.go -- netnsDaemonCapBits, daemonCapBits -->

### Plugin TLS Transport

External plugins connect back to the engine via TLS. The engine binds TLS listeners (configured via `bus { hub { server <name> { ip ...; port ...; secret ...; } } }`), forks child processes with `ZE_PLUGIN_HUB_HOST`/`ZE_PLUGIN_HUB_PORT`/`ZE_PLUGIN_HUB_TOKEN`/`ZE_PLUGIN_CA_PEM` env vars, and waits for authenticated connect-back. `ZE_PLUGIN_CA_PEM` carries the certificate authority root that issued the listener's certificate, and the SDK validates the chain against it and nothing else; the full contract is in [Process Protocol](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md). Each plugin uses a single bidirectional TLS connection with MuxConn for concurrent RPCs.
<!-- source: internal/component/plugin/acceptor.go -- hub TLS listener -->
<!-- source: pkg/plugin/rpc/ -- MuxConn for concurrent RPCs -->

### Plugin Process Isolation

Each external plugin runs in its own process group (`Setpgid`) for clean signal handling and inherits the daemon's already-dropped uid, gid, and Linux ambient `DaemonCapabilities` from the start. All plugins run as the same unprivileged user.
<!-- source: internal/component/plugin/process/ -- process isolation -->

---

## Example Session

This example assumes a configuration that enables SSH and BGP, and an account
with permission to reload the daemon. Check the file before you start Ze.

```bash
ze config validate /etc/ze/config.conf
ze start /etc/ze/config.conf
```
<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->

In a second terminal, check the daemon, the BGP sessions and the routes.

```bash
ze signal status
ze show bgp peer
ze show rib bgp
```
<!-- source: internal/plugins/signal/main.go -- commands -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang -- show bgp peer -->
<!-- source: internal/component/sysrib/yang/ze-sysrib-cmd.yang -- show rib -->

After you edit `/etc/ze/config.conf`, request a reload only if the file
passes validation.

```bash
ze config validate /etc/ze/config.conf && ze signal reload
```
<!-- source: cmd/ze/hub/main_reload.go -- newRequestReloadFunc, signalReload -->

To shut down the daemon at the end of the session, use `ze signal stop`.
<!-- source: internal/plugins/signal/main.go -- commands -->

---

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| `golang.org/x/sys/unix.Capset` and `unix.Prctl` invoke single-thread `RawSyscall`/`Syscall6` on Linux, whereas Go's `syscall.Setgroups`, `syscall.Setgid`, and `syscall.Setuid` apply across all OS threads through `syscall.AllThreadsSyscall`. | vendor/golang.org/x/sys/unix/zsyscall_linux.go Capset, vendor/golang.org/x/sys/unix/zsyscall_linux.go Prctl, vendor/golang.org/x/sys/unix/syscall_linux.go PrctlRetInt | verified: read vendored `golang.org/x/sys v0.50.0` and Go 1.27.4 `syscall/syscall_linux.go` (`AllThreadsSyscall`) | 2026-12-06 |
| `plugin.StartChild` locks an OS thread (`runSpawner`) on the first plugin fork, and Go's runtime creates multiple OS threads before `Drop` runs, so Linux `Drop` uses all-threads syscalls (`syscall.AllThreadsSyscall` / `AllThreadsSyscall6`) to cover every OS thread. | internal/component/plugin/sysproc_linux.go runSpawner, internal/core/privilege/drop_linux.go Drop | verified: read `runSpawner` (`runtime.LockOSThread`) and `Drop` all-threads capability syscalls | 2026-12-07 |
| `CAP_BPF` is Linux capability bit 39 (`>= 32`), which sits in word 1 (`data[1]`, bit `1 << 7`) of Linux's two-word `LINUX_CAPABILITY_VERSION_3` `[2]unix.CapUserData` array. | internal/core/privilege/capabilities.go daemonCapabilities | verified: read `daemonCapabilities` bit declaration and `capabilities_linux_test.go` (`unix.CAP_BPF`) | 2026-12-06 |
| When a thread switches real, effective, and saved UID from 0 to all non-zero values, Linux's `cap_emulate_setxuid` clears `cap_ambient` unconditionally, clears `cap_effective` when `euid` leaves 0, and clears `cap_permitted` unless `SECURE_KEEP_CAPS` is set (`PR_SET_KEEPCAPS` sets or clears `SECURE_KEEP_CAPS` and returns `-EPERM` if `SECURE_KEEP_CAPS_LOCKED` is set). | https://github.com/torvalds/linux v7.3 security/commoncap.c cap_emulate_setxuid, https://github.com/torvalds/linux v7.3 security/commoncap.c cap_task_prctl | verified: read `cap_emulate_setxuid`, `cap_task_fix_setuid`, and `cap_task_prctl` (`PR_SET_KEEPCAPS`) in Linux `v7.3` `security/commoncap.c` | 2026-12-06 |
| Linux's `cap_capset` requires `new->cap_inheritable` to be a subset of `old->cap_inheritable \| old->cap_bset` unconditionally (even with `CAP_SETPCAP`), requires `new->cap_inheritable` to be a subset of `old->cap_inheritable \| old->cap_permitted` without `CAP_SETPCAP`, requires `new->cap_permitted` to be a subset of `old->cap_permitted`, and requires `new->cap_effective` to be a subset of `new->cap_permitted`. | https://github.com/torvalds/linux v7.3 security/commoncap.c cap_capset | verified: read `cap_capset` whole in Linux `v7.3` `security/commoncap.c` | 2026-12-06 |
| Linux's `PR_CAP_AMBIENT` with `PR_CAP_AMBIENT_RAISE` returns `-EPERM` unless the capability is raised in both `cap_permitted` and `cap_inheritable` and `SECURE_NO_CAP_AMBIENT_RAISE` is not set. | https://github.com/torvalds/linux v7.3 security/commoncap.c cap_task_prctl | verified: read `cap_task_prctl` (`PR_CAP_AMBIENT`) whole in Linux `v7.3` `security/commoncap.c` | 2026-12-06 |
| Linux's `PR_CAPBSET_DROP` checks `ns_capable(current_user_ns(), CAP_SETPCAP)` and returns `-EPERM` when the thread does not hold `CAP_SETPCAP` in its effective set. | https://github.com/torvalds/linux v7.3 security/commoncap.c cap_prctl_drop | verified: read `cap_prctl_drop` whole in Linux `v7.3` `security/commoncap.c` | 2026-12-06 |

---

## Related Documents

- [Core Design](https://github.com/ze-software/ze/blob/main/docs/architecture/core-design.md) - Canonical architecture (describes in-process mode)
- [Hub Architecture](https://github.com/ze-software/ze/blob/main/docs/architecture/hub-architecture.md) - Hub mode internal design details
- [Process Protocol](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md) - 5-stage protocol specification
- [YANG Config Design](https://github.com/ze-software/ze/blob/main/docs/architecture/config/yang-config-design.md) - Schema design
- Config Dispatch - mode selection by config content (completed). This was summary 189, retired on 2026-08-01 and not carried into [Design History](https://github.com/ze-software/ze/blob/main/plan/learned/DESIGN-HISTORY.md), whose header gives the git-recovery route

---

**Last Updated:** 2026-01-30
