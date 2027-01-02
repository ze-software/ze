# Logging

Ze uses hierarchical, structured logging with runtime-configurable levels per subsystem.
<!-- source: internal/core/slogutil/slogutil.go -- Logger, PluginLogger, level definitions -->

## Log Levels

| Level | Description |
|-------|-------------|
| `disabled` | No output |
| `debug` | Detailed diagnostics (FSM transitions, wire events, plugin IPC) |
| `info` | Informational messages (peer up/down, config reload) |
| `warn` | Warnings and errors (default) |
| `err` | Errors only |

## Configuration

### Config File

Logging lives under `system { log { ... } }` with independent output sub-blocks
(`stderr`, `stdout`, `kmsg`, `syslog`), keyed `subsystem` lists validated
against Ze's logging catalog (refusing typos with a closest-match suggestion),
and bounded `buffer` settings shared by `show log recent` and pending syslog
delivery:

```ze
system {
    log {
        level warn;                 # base level for all subsystems
        relay warn;                 # plugin stderr relay level
        buffer {
            max-entries 4096;       # 64..1048576 (default: 4096)
            max-memory 8388608;     # 65536..268435456 bytes (default: 8 MiB)
        }
        subsystem {
            bgp info;               # subsystem-specific override
            bgp.peer debug;         # child override
            bgp.routes info;
        }
        stderr {
            enabled true;           # default: true
            color auto;             # auto | true | false
        }
        stdout {
            enabled false;          # default: false
            color auto;
        }
        kmsg {
            enabled false;          # /dev/kmsg on Linux; warns + stderr fallback if unopenable
        }
    }
}
```

<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system log config block -->
<!-- source: internal/component/config/system_log.go -- ExtractSystemLogConfig, LogSubsystemValidator -->

### Environment Variables and CLI Options

CLI options take precedence over environment variables, which take precedence
over the config file (`CLI > env > config > default`):

```bash
# Set base level via env or matching CLI flag
export ZE_LOG=debug
ze --log info start ze.conf

# Set per-subsystem level (env or dynamic CLI option)
export ZE_LOG_BGP_PEER=debug
ze --log-bgp-peer debug start ze.conf

# All env notation forms are equivalent (dot wins over underscore if both are set, with WARN):
ze.log.bgp.peer    ZE_LOG_BGP_PEER    ze_log_bgp_peer
```
<!-- source: internal/core/slogutil/slogutil.go -- ze.log, ze.log.<subsystem> env var registration -->

### CLI Flags

```bash
ze -d start example.conf                         # shorthand for ze.log=debug + ze.log.relay=debug
ze --log-color=false start example.conf          # override stderr/stdout color (also --no-color)
ze --log-destination 192.0.2.100:514 --log-source-address 192.0.2.1 start example.conf
```

### Runtime Change

Change log levels on a running daemon without restart:

```bash
ze cli -c "request log level bgp.peer debug"
ze cli -c "request log level bgp info"
ze cli -c "request log level bgp disabled"           # silence one subsystem
ze cli -c "show log levels"                          # show current levels
```

`disabled` silences the subsystem until a later `request log level` sets a
level again. `show log levels` reports it as `disabled`, and a subsystem that
started disabled through `ze.log.<subsystem>=disabled` is listed the same way,
so the runtime command can enable it. A level set at runtime survives
configuration commits and reloads, including when a commit changes that
subsystem's configured level under `system { log { ... } }`, until another
`request log level` changes it, a debug session clears it, or Ze restarts.
<!-- source: internal/plugins/log/cmd/handlers.go -- log show/set RPCs; internal/core/slogutil/slogutil.go -- SetLevel, disabledLevel, runtimeLevelOverrides; internal/core/slogutil/system_config.go -- refreshRegisteredLevels; internal/core/slogutil/debug.go -- RestoreLevel -->

A plugin's level also governs the ERROR line its panic guard writes when it
contains a Ze defect, after every start of the plugin: `request log level ospf
disabled` silences that line too. The crash record, the
`ze_task_panics_total` count and the `show errors` event are kept whatever the
level (`docs/architecture/diagnostics/crash-capture.md`, "Recovered panics").
<!-- source: internal/core/slogutil/follow.go -- Follow -->
<!-- source: internal/plugins/ospf/panic_guard.go -- newEnginePanicTasks -->

### Recent Entries (`show log recent`)

`show log recent` reads the daemon's shared in-memory severity-split log ring
(`system { log { buffer { max-entries 4096; max-memory 8388608; } } }`). Debug
and info records sit in the `general` sub-ring and warning and error records sit
in the `faults` sub-ring. When either `max-entries` or `max-memory` is exceeded,
oldest `debug`/`info` records rotate out before `warn`/`error` faults so
high-volume info bursts cannot evict recent faults.

When syslog targets are configured, the same ring tracks a per-target delivery
cursor. While a collector is offline or waiting for DNS resolution, buffered
records remain inspectable through `| limit state pending` and
`| limit host <address-or-socket>`, and responses include `pending-count` and
`dropped-count` summary fields. Once the collector comes online, buffered
records flush in chronological order.

```bash
ze show log recent
ze show log recent '|' limit level err '|' first 50
ze show log recent '|' limit component bgp
ze show log recent '|' limit operation <id>
ze show log recent '|' limit plugin <name>
ze show log recent '|' limit state pending
ze show log recent '|' limit state pending '|' limit host 192.0.2.100
ze show log recent '|' limit level warn '|' limit plugin <name> '|' limit operation <id>
```

Narrow results with `| limit level <debug|info|warn|err>`, `| limit component <name>`, `| first <N>`, `| limit operation <id>`, `| limit plugin <name>`, `| limit state pending`, and `| limit host <address-or-socket>`. The `| limit plugin <name>` and `| limit operation <id>` pipes compose on the same command line. When an external plugin RPC fails or times out, `| limit plugin <name>` returns a non-lethal host snapshot (`fallback: true`, `fallback-reason`, Linux `/proc/<pid>` stats, and up to 32 `stderr-tail` lines) and sends no signal to the plugin process.
<!-- source: internal/plugins/log/cmd/handlers.go -- handleLogRecent, inspectPluginLogRecent -->
<!-- source: internal/core/slogutil/ring.go -- LogRing, DefaultBufferMaxEntries, DefaultBufferMaxMemory, SnapshotWithOp, PendingSnapshot -->

### Repeated Warning and Error Backoff

Identical `warn` and `err` records match on level, message, and structured attributes. The first occurrence emits immediately. Later repeats back off exponentially so a fault does not flood the console or evict earlier entries from the fault ring. Each subsystem logger tracks up to 256 distinct recent messages, from a 2-second interval up to 15 minutes.

When a message emits again after Ze suppresses repeats, it carries `suppressed=<N>` with the skipped repeat count. After a quiet period of one minute or twice the current interval, whichever is longer, the interval resets so a later outage logs immediately. `info` records are not throttled. The `debug` level (at startup or via `request log level <subsystem> debug`) bypasses backoff and clears prior suppression state. Multi-line plugin panic dumps relayed through `plugin.relay` bypass backoff so identical stack frames stay intact.
<!-- source: internal/core/slogutil/backoff.go -- backoffHandler, WithoutBackoff, defaultBackoffInitial, defaultBackoffMax, defaultBackoffQuietReset, defaultBackoffMaxEntries -->
<!-- source: internal/core/slogutil/slogutil.go -- createHandler, PluginLogger -->
<!-- source: internal/component/plugin/process/process.go -- Process.relayStderrFrom -->

## Priority Order

Strict **CLI > env > config > default**, and most specific subsystem wins within
each layer:

1. Command-line option `--log-bgp-peer`, `--log-bgp`, `--log` (highest)
2. Environment variable `ze.log.bgp.peer` / `ZE_LOG_BGP_PEER`, then parents, then `ze.log` (dot wins over underscore if both are set, with `WARN`)
3. Config file `system { log { subsystem { bgp.peer debug; } } }`, then `system { log { level warn; } }`
4. Default: `warn`

So `ze --log debug start` wins over every level in the config file, the level of
a subsystem included.

Normal cross-layer overrides (`CLI > env`, `CLI > config`, `env > config`) log
an informational `INFO` line and raise no warning. At runtime, `request log
level <subsystem> <level>` overrides the resolved level for that subsystem
across commits and reloads until changed again, cleared by a debug session, or
Ze restarts.
<!-- source: internal/core/slogutil/system_config.go -- applyLogSetting, refreshRegisteredLevels; internal/core/slogutil/slogutil.go -- SetLevel, runtimeLevelOverrides; internal/core/slogutil/debug.go -- RestoreLevel -->

## Outputs

Outputs are configured independently under `system { log { ... } }` and can be
enabled simultaneously:

| Output block | Config | Description |
|--------------|--------|-------------|
| `stderr` | `stderr { enabled true; color auto; }` | Standard error (enabled by default). `color` is `auto`, `true`, or `false` (`NO_COLOR`, `TERM=dumb`, and `ze.log.color` / `--color` / `--no-color` override). |
| `stdout` | `stdout { enabled false; color auto; }` | Standard output (disabled by default). Independent color mode from `stderr`. |
| `kmsg` | `kmsg { enabled false; }` | Linux `/dev/kmsg` kernel log. Falls back to `stderr` with a warning if `/dev/kmsg` cannot be opened for writing. |
| `syslog` | `syslog { enabled true; ... }` | Local syslog daemon (`local;`), one or more Unix sockets (`socket "/dev/log";`), and one or more remote UDP collectors (`host <addr> { port 514; source-address <ip \| auto>; facility ...; network-instance <name>; }`). |
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system log outputs -->
<!-- source: internal/core/slogutil/system_config.go -- ApplySystemLogConfig, dynamicOutputHandler -->
<!-- source: internal/core/slogutil/slogutil.go -- createHandler, openKmsg -->

Multi-host syslog example:

```ze
system {
    log {
        level info;
        buffer {
            max-entries 4096;
            max-memory 8388608;
        }
        stderr {
            enabled true;
            color auto;
        }
        syslog {
            enabled true;
            facility daemon;
            subsystem {
                bgp local7;
            }
            socket "/dev/log";
            host 192.0.2.100 {
                port 514;
                source-address 192.0.2.1;
            }
            host log.example.net {
                port 514;
                source-address auto;
                facility local6;
            }
        }
    }
}
```

Every `syslog host` entry requires an explicit `source-address` (an IP address
or `auto`) and accepts an optional `network-instance` (default `"default"`).
`local` and `socket` entries need neither. When `network-instance` names a VRF,
Ze binds the collector's UDP socket to that VRF's device via `SO_BINDTODEVICE`
without falling back to `default`, and validates both `source-address` and any
link-local `%<iface>` zone in the collector address against that instance.
Remote syslog hostnames resolve strictly through Ze's shared DNS client
(`network/source.LookupHost` and `network/source.DialUDPContext`), never
through `/etc/resolv.conf`. An unreachable, unresolved, or device-less syslog
host never stops `ze start`: records accumulate in the bounded `LogRing`
(evicting `debug`/`info` before `warn`/`err` faults under `max-entries` and
`max-memory`), raise `doctor-log-syslog-pending` on the report bus and in
`ze show doctor` naming the host, whether it awaits DNS, a missing
`network-instance` device (`SyslogPendingDevice`), or connection, the buffered
count, and the `system name-server` or missing-device fix, and flush in
chronological order with exponential backoff once the collector resolves, its
VRF device arrives (`vrffollow` / `WakePendingSyslogInstance`), and the socket
connects (automatically clearing `doctor-log-syslog-pending`).
<!-- source: internal/core/slogutil/syslog.go -- dialSyslogUDPConn, dialSyslogUDPConnInDeviceWith, PendingSyslogTargets, WakePendingSyslogDNS, WakePendingSyslogInstance, SyslogPendingDevice -->
<!-- source: internal/component/config/register_syslog_zone.go -- syslogZoneUses, syslogZoneInInstanceUses -->
<!-- source: internal/core/network/register_syslog_vrf.go -- init -->
<!-- source: cmd/ze/hub/listener_follow.go -- registerSyslogVRFFollower -->
<!-- source: cmd/ze/hub/log_syslog_pending.go -- syncSyslogPendingReports, checkLogSyslogPending -->

For early-boot `crashlog` and single-destination bootstrap overrides before
config load, `ze.log.destination` (`--log-destination`) and
`ze.log.source-address` (`--log-source-address`) obey `CLI > env > default`.
With a host destination and an absent, `0.0.0.0`, `::`, invalid, or `listener`
source, Ze opens no network socket and writes to stderr.

### Restart Required for `system log` Output Changes (`doctor-log-syslog-restart`)

The running daemon and its forked plugins keep the `system log` outputs (syslog
collectors, local sockets, streams, facilities, and buffer settings) they opened
at launch until Ze restarts.

Log levels need no restart. Once a commit or a reload is accepted, its base level
and the level of each subsystem are in force in the daemon, and a level that it
deleted returns to the default. A refused commit changes no level. A level given
on the command line, in the environment or with `request log level` still wins
([Priority Order](#priority-order)). The `relay` level follows a commit too. A
plugin that runs as its own process reads its own levels when it starts.

A setting of the `environment` block that Ze holds as an environment variable
keeps the value Ze already runs with until Ze restarts. One that had no value is
taken at the first commit or reload that sets it.
<!-- source: internal/core/slogutil/system_config.go -- ApplySystemLogLevels, applyLogLevels -->
<!-- source: internal/component/config/loader.go -- PublishLogLevels, publishReloadEnvironment -->
<!-- source: internal/component/config/apply_env.go -- ApplyEnvConfig -->

After each accepted reload, Ze compares the boot-time active `system log`
outputs against the newly committed configuration:

- **Unchanged (or unconfigured router):** if the committed configuration matches
  the running outputs, or if neither the boot configuration nor the reloaded
  configuration sets `system log` (for example, logging set solely through
  environment variables), Ze emits no warning and clears any active
  `doctor-log-syslog-restart` finding.
- **Changed (added, edited, deleted, or overridden at start by env/CLI):** Ze
  emits one `WARN` log line per new difference with
  `code=doctor-log-syslog-restart`, surfaces the finding in `ze show doctor`
  until Ze restarts or the configuration is reverted, and appends the advisory
  warning to both SSH (`commit now`, `commit confirmed`, `commit monitored`) and
  web commit answers. The warning names the running outputs, the configured outputs,
  `fix: run request restart`, and notes that a start-time `ze.system.log.*`
  (or `ze.log.destination` / `ze.log.source-address`) environment or CLI
  override wins over the configuration unless overridden on the CLI.
<!-- source: cmd/ze/hub/log_restart_report.go -- recordBootSystemLog, reconcileLogSyslogRestartFromTree, checkLogSyslogRestart -->
<!-- source: internal/component/cli/model_commands_commit.go -- RegisterPostReloadCommitWarnings, PostReloadCommitWarnings -->
<!-- source: internal/component/web/editor.go -- commitWithOrigin -->

### Syslog facility and severity

Each syslog record carries the severity of its level: `debug` is sent as
debug, `info` as info, `warn` as warning and `err` as err. A collector can
select records by facility and severity.
<!-- source: internal/core/slogutil/syslog.go -- syslogDispatcher, syslogSeverityForLevel -->

Every subsystem goes out on the `daemon` facility unless a per-subsystem
override (`syslog/subsystem`), a per-host `facility` leaf, or `syslog/facility`
names another one. Ze matches `syslog/subsystem` entries longest name first
(for example `bgp` covers `bgp.server` until `bgp.server` is named too), then
any per-host `facility` override, then `syslog/facility`, then `daemon`.
Subsystem names are validated against Ze's logging catalog (unknown names are
refused with a closest-match suggestion). Facility names are `kern`, `user`,
`mail`, `daemon`, `auth`, `syslog`, `lpr`, `news`, `uucp`, `cron`, `authpriv`,
`ftp` and `local0` to `local7`.
<!-- source: internal/core/slogutil/syslog.go -- syslogFacilities, facilityFor, facilityForTarget -->

The level of a facility is the level of the subsystems it carries. To send
everything at `info` on `daemon`, and the BGP subsystems at `debug` on
`local7`:

```ze
system {
    log {
        level info;
        subsystem {
            bgp debug;
        }
        syslog {
            enabled true;
            facility daemon;
            subsystem {
                bgp local7;
            }
            host 192.0.2.100 {
                source-address auto;
            }
        }
    }
}
```

To send everything on one facility, set only the leaf:

```ze
system {
    log {
        level info;
        syslog {
            enabled true;
            facility local7;
            local;
        }
    }
}
```

The environment variable `ze.log.syslog.facility` (`--log-syslog-facility`)
overrides `syslog/facility`, and `ze.log.syslog.<subsystem>` overrides a
subsystem entry (`ZE_LOG_SYSLOG_BGP=local7`). A word that names no facility is
refused with a warning on stderr, and the subsystem keeps the facility of the
next shorter name.
<!-- source: internal/core/slogutil/system_config.go -- ApplySystemLogConfig, SystemLogEnvEntries -->

## Plugin Stderr Relay

External plugins (forked processes) write to stderr. Ze captures this output and relays it through the logging system tagged with subsystem `plugin.relay`.

```bash
# See all plugin stderr: both levels must let debug through
export ZE_LOG_RELAY=debug
export ZE_LOG_PLUGIN_RELAY=debug

# Silence plugin output
export ZE_LOG_RELAY=disabled
```

`ze.log.relay` (config leaf `relay`) sets which plugin lines Ze relays. Its
default is `warn`. The level of the `plugin.relay` subsystem then applies to the
relayed lines, as it does for any other subsystem.
<!-- source: internal/core/slogutil/slogutil.go -- RelayLevel -->
<!-- source: internal/component/plugin/process/process.go -- stderrLogger -->

The relay keeps the LAST line a plugin wrote. Ze attaches a parent-owned pipe to
the child and drains it after reaping the process, with a bounded grace period,
so a verdict written immediately before the plugin exits still reaches the log. A
grandchild holding the descriptor open cannot hold the drain open forever.
<!-- source: internal/component/plugin/process/process.go -- monitorCmd, parent-owned stderr pipe -->

A quoted value in a relayed line arrives decoded. The parser reads the escapes
the structured logger wrote, so a backslash no longer doubles at every relay hop.
A value that ends in a backslash no longer runs the scan past its own closing
quote and into the attributes after it.
<!-- source: internal/core/slogutil/parse.go -- unquoteValue, findClosingQuote -->

A fatal diagnostic from a dying process goes to the real stderr rather than to
the crash-capture pipe. Crash capture redirects `os.Stderr` into a pipe whose
reader goroutine dies with the process, so a fatal message written there existed,
was written, and reached no one. The last thing a dying process says now reaches
the terminal.
<!-- source: internal/core/env/env.go -- fatalOut, SetFatalOutput -->
<!-- source: internal/core/crashlog/crashlog.go -- SetFatalOutput called with the pre-redirect descriptor -->

## Naming Convention

Subsystem names follow `<domain>.<component>[.<concern>]`:

| Domain | Covers |
|--------|--------|
| `bgp` | BGP protocol (`bgp`, `bgp.session`, `bgp.peer`, `bgp.cache`, `bgp.forward`, `bgp.config`, `bgp.filter`, `bgp.routes`, `bgp.server`) |
| `chaos` | Chaos fault injection |
| `cli` | CLI, SSH sessions (`cli.session`), and config editor |
| `config` | Configuration loading, validation, overrides, and transactions |
| `daemon` | Daemon lifecycle (`daemon`, `daemon.startup`, `daemon.reload`, `daemon.services`, `daemon.managed`, `daemon.managed.server`) |
| `dns` | DNS stub resolver (`dns`), DNS server harness (`dns.server`), and resolv.conf / reverse lookup (`dns.resolv`) |
| `plugin` | Plugin infrastructure |
| `resolve` | Non-DNS resolution (`resolve.irr`, `resolve.irr.store`) |
| `update` | Release checks (`update.check`) and automated self-update (`update.apply`) |
| `web` | Web UI |

Setting a parent level applies to all children. `ze.log.bgp=debug` enables debug for every `bgp.*` subsystem. `ze.log.daemon=info` enables info for every `daemon.*` subsystem. `ze.log.dns=debug` covers `dns`, `dns.server`, and `dns.resolv`.
<!-- source: internal/core/slogutil/slogutil.go -- getLogEnv hierarchical lookup -->

## Subsystems

Subsystems self-register their canonical dot-separated name and one-line
description at `init()` (`slogutil.RegisterSubsystem`, `LazyLoggerWithDesc`,
`LoggerWithDesc`, and compiled-in plugin `registry.Register`). Hyphenated
plugin registry names (`bgp-gr`, `rsvp-te`, `bgp-filter-community`) normalize
to dot-separated names (`bgp.gr`, `rsvp.te`, `bgp.filter.community`) in both
in-process and forked plugin execution. Run `ze env list` or `ze cli -c "show log levels"` to see the full catalog. The table below lists common subsystems:

| Subsystem | Description |
|-----------|-------------|
| `bgp` | BGP protocol event loop and peer management |
| `bgp.attributes` | BGP storage of received and sent route attributes |
| `bgp.cache` | BGP UPDATE cache gap-based eviction |
| `bgp.config` | BGP configuration parsing and loading |
| `bgp.filter` | BGP route filtering and policy statements |
| `bgp.filter.community` | Community-based route filtering plugin |
| `bgp.forward` | BGP per-peer forward worker pool |
| `bgp.gr` | BGP graceful restart marker handling |
| `bgp.peer` | BGP peer lifecycle and FSM transitions |
| `bgp.routes` | BGP route processing and announcements |
| `bgp.server` | BGP TCP server and connection handling |
| `bgp.session` | BGP session wire protocol handling |
| `bgp.watchdog` | Watchdog timer plugin |
| `chaos` | Chaos fault injection orchestration |
| `cli.editor.draft` | Config editor draft persistence |
| `cli.session` | Interactive SSH and CLI session lifecycle |
| `config` | Configuration loading, validation, and overrides |
| `daemon` | Daemon lifecycle and startup management |
| `daemon.managed` | Managed-mode fleet client connection |
| `daemon.managed.server` | Managed-mode fleet hub server |
| `daemon.reload` | Live configuration reload and listener migration |
| `daemon.services` | Daemon service registry startup and shutdown |
| `daemon.startup` | Daemon startup schema evolution and infrastructure setup |
| `dns` | Built-in DNS stub resolver and TTL cache |
| `dns.resolv` | Router resolv.conf writer and reverse DNS lookups |
| `dns.server` | Authoritative and recursive DNS server harness |
| `plugin` | Plugin process lifecycle and event delivery |
| `plugin.coordinator` | Plugin startup stage coordination |
| `plugin.manager` | Multi-plugin lifecycle coordination and respawn |
| `plugin.relay` | Forked plugin stderr relay to daemon log |
| `plugin.server` | Plugin RPC server and five-stage handshake |
| `resolve.irr` | IRR AS-SET and prefix resolution |
| `resolve.irr.store` | In-memory IRR prefix store |
| `update.apply` | Automated self-update staging and restart |
| `update.check` | Release update manifest polling and verification |
| `web.auth` | Web UI authentication and session cookies |
| `web.fleet` | Fleet interface (only in a build that has it, such as `zem`) |
| `web.server` | Web UI HTTP/TLS server and certificates |
<!-- source: internal/core/slogutil/slogutil.go -- RegisterSubsystem, RegisteredSubsystems, LazyLoggerWithDesc, CanonicalSubsystemName -->
<!-- source: internal/component/plugin/registry/registry.go -- Register -->

## Inspecting Current Configuration

```bash
ze env list -v                 # show all env vars with current values
ze env get ze.log              # show specific var details
ze cli -c "show log levels"    # show runtime log levels
```


## Feature overviews

- [Audit Trail](https://ze-software.net/release/master/features/#feature-audit-trail)
- [Crash Capture](https://ze-software.net/release/master/features/#feature-crash-capture)
- [Operational Reports](https://ze-software.net/release/master/features/#feature-reports)
- [Debug Tracing](https://ze-software.net/release/master/features/#feature-debug)


## Main guides

- [Audit Trail guide](https://ze-software.net/release/master/guides/audit/)
- [Crash Capture guide](https://ze-software.net/release/master/guides/operations/#crash-capture)
- [Operational Reports guide](https://ze-software.net/release/master/guides/operational-reports/)
- [Debug Tracing guide](https://ze-software.net/release/master/guides/debugging-tools/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
