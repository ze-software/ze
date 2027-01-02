# Ze Environment Variables

**Source:** `internal/component/config/environment.go`
<!-- source: internal/component/config/environment.go -- env var registrations -->
**Purpose:** Reference of ze environment variables.

---

## Overview

Ze environment variables are registered centrally in
`internal/component/config/environment.go` and in each owning package
(reactor, L2TP, privilege drop, SSH, paths, slogutil). Every runtime lookup via
`internal/core/env.Get*` MUST hit a registered key; unregistered keys
abort the process.

Every registered environment setting automatically derives a matching GNU
`--<kebab>` process option on `ze` (plus `--no-<kebab>` for booleans, and
declared `CLIAliases` for legacy short spellings) without hand-wiring flags per
setting. Writable YANG configuration paths (`config true`) also accept
`ze.<config-path>` environment overrides (and matching `--<config-path>` CLI
options) in their own config blocks rather than moving leaves into
`environment { ... }`. The remaining `environment/<section>/<option>` leaves
plumb into `env` via `config.ApplyEnvConfig`. The live
`environment/backup/directory` leaf uses commit preparation and accepted
selection; it never writes its OS override variable.
<!-- source: internal/core/env/cli_layer.go -- CLIFlagName, SetCLI, ScanInherited -->
<!-- source: internal/component/config/apply_env.go -- ApplyEnvConfig -->
<!-- source: internal/component/config/config_path_override.go -- ApplyConfigPathOverrides, ScanEnvironmentFindings, ReportBootEnvironmentScan -->
<!-- source: cmd/ze/ze_core_dispatch.go -- buildCLIEnvFlagTable, zeParseGlobalFlags -->

**Priority:** Command-line option (`--<kebab>`) > OS environment variable (dot beats underscore; canonical beats alias) > configuration file > default.

A higher-priority layer is NEVER overwritten by a lower-priority layer. Normal
cross-layer overrides (`CLI > env`, `CLI > config`, `env > config`) log an
informational `INFO` line (redacting `Secret: true` values) and never raise a
warning or doctor finding. Overlapping OS environment keys for the same setting
(such as dotted and underscore spellings set together, or canonical and alias
keys set together) emit a `WARN` line and a `doctor-env-key-overlap` finding
while dot still wins over underscore.
<!-- source: internal/component/config/apply_env.go -- lookupPlumbValue -->

**Classification** (Class column in tables below):

| Class | Meaning |
|-------|---------|
| YANG | Has YANG backing, correct placement |
| ENV | Correctly env-only (debug, bootstrap, safety, test) |
| PROMOTE | Should be YANG config but currently env-only |
| DEPR | Deprecated, superseded by another var |

See `ai/rules/config.md` for the YANG vs env-only decision framework.

---

## Top-Level Variables

| Variable | Type | Default | Class | Description |
|----------|------|---------|-------|-------------|
| `ze.user` | string | (unset) | YANG | User to drop to after port binding |
| `ze.group` | string | (user's primary group) | YANG | Group to drop to after port binding |
| `ze.pid.file` | string | (unset) | YANG | PID file path written at hub startup, removed at clean shutdown |
| `ze.pprof` | string | (unset) | YANG | pprof HTTP server address (e.g. `127.0.0.1:6060`), loopback only; empty disables |
| `ze.hide-version` | bool | false | YANG | Hide the `X-Ze-Version` banner on every HTTP response |
| `ze.ready.file` | string | (unset) | ENV | Test infrastructure: signal file written when hub is ready |
| `ze.config.dir` | string | (unset) | ENV | Override default config directory (`--config-dir`); when unset the directory is derived from the binary location |
| `ze.config.file` | string | (unset) | ENV | Override default config filename (`--config-file`); relative paths resolve inside `DefaultConfigDir()`, absolute paths are used as written; no YANG leaf exists inside the config file |
| `ze.version` | string | (unset) | ENV | Select a specific installed Ze release through the `<prefix>/bin/ze` launcher (`ZE_VERSION`); exported to child processes so subprocesses run the parent's release |
| `ze.removal.report` | int | (unset) | ENV | Exit status on which the launcher deletes the installation (`ZE_REMOVAL_REPORT`). The launcher sets it on its `ze uninstall all` call only, a version refuses complete removal without it, and the first read clears it (private) |
| `ze.internal.config.rescue` | string | (unset) | ENV | Private single-exec handoff mark carrying safe refusal metadata (config path, reason, setting path, line; never the refused value) when `ze start` runs an earlier configuration. Hidden from `ze env list`, read from the initial `StartupEnviron()` snapshot, and cleared from both OS env and cache before any plugin starts |
| `ze.data.dir` | string | (unset) | ENV | Override default data directory, where container images, layers and volumes are stored; when unset the directory is derived from the binary location, beside the config directory: `/perm/var/lib/ze` on the appliance, `/var/lib/ze` under a system prefix, `<prefix>/var/lib/ze` under another prefix. A binary in no known layout has no data directory, and the container store refuses every operation until this is set |
| `ze.backup.directory` | string | platform data directory + `/backups` | YANG | OS override of the absolute parent for private backup workspaces and downloads. `environment/backup/directory` is prepared and selected after successful commits without writing this OS variable. Removing the leaf restores the default unless the override is set. Unknown unconfigured development layouts retain the OS temporary folder |
<!-- source: internal/component/config/environment.go -- env var registrations -->
<!-- source: internal/core/installlayout/layout.go -- EnvVersion, EnvRemovalReport -->
<!-- source: internal/core/paths/paths.go -- ze.config.dir, ConfigFileKey, DefaultConfigDir, DefaultConfigFile, dataDirKey, DataDirFromBinary, DefaultDataDir -->
<!-- source: internal/core/resolve/resolve.go -- DefaultConfig -->
<!-- source: internal/core/paths/backup.go -- BackupDirectoryKey -->
<!-- source: internal/component/config/artifact/directory.go -- configuredBackupParent, backupDirectory -->
<!-- source: cmd/ze/hub/pidfile.go -- writePIDFile, removePIDFile -->

When `ze.user` is not set, no privilege dropping occurs.
<!-- source: internal/core/privilege/drop.go -- DropConfigFromEnv -->

**Test isolation trap (`DefaultConfigDir`):** Unless `ze.config.dir` is set,
`DefaultConfigDir` resolves the config directory from the running binary's path.
Tests that omit an isolated `ze.config.dir` can share the developer's real store
or read and mutate state left behind by another test.
<!-- source: internal/core/paths/paths.go -- DefaultConfigDir -->

---

## BGP Protocol Variables

| Variable | YANG Path | Default | Class | Description |
|----------|-----------|---------|-------|-------------|
| `ze.bgp.openwait` | `environment/bgp/openwait` | 120 (seconds) | YANG | Seconds to wait for peer OPEN after TCP connect (1-3600) |
| `ze.bgp.announce.delay` | `environment/bgp/announce-delay` | 0s (duration) | YANG | Delay between reactor Ready and first UPDATE (staged announcement gate) |
<!-- source: internal/component/bgp/reactor/session_connection.go -- openwait consumer -->
<!-- source: internal/component/bgp/reactor/reactor.go -- announce-delay consumer -->

## BGP Reactor Tuning

| Variable | Default | Class | Description |
|----------|---------|-------|-------------|
| `ze.bgp.reactor.speed` | "1.0" | YANG | Reactor loop time multiplier (0.1-10.0) |
| `ze.bgp.reactor.cache-ttl` | 60 | YANG | UPDATE cache TTL in seconds (0=immediate) |
| `ze.bgp.reactor.cache-max` | 1000000 | YANG | UPDATE cache max entries (0=unlimited) |
| `ze.bgp.reactor.update-groups` | true | YANG | Cross-peer UPDATE grouping |

## Chaos Fault Injection

| Variable | Default | Class | Description |
|----------|---------|-------|-------------|
| `ze.bgp.chaos.seed` | 0 | YANG | PRNG seed (0 = disabled, -1 = time-based) |
| `ze.bgp.chaos.rate` | "0.1" | YANG | Fault probability per operation (0.0-1.0) |

## Forward Pool / Buffers

Promoted vars are **deprecated**. Use YANG `environment { reactor { } }` instead.

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- reactor forward/buffer leaves -->
<!-- source: internal/component/config/apply_env.go -- envPlumbingTable reactor entries -->

| Variable | YANG Leaf | Default | Description |
|----------|-----------|---------|-------------|
| `ze.fwd.chan.size` | `forward-queue-size` | 256 | Per-destination forward worker channel capacity |
| `ze.fwd.write.deadline` | (none) | 30s | Write budget of every route write to a BGP session (UPDATE, raw message, ROUTE-REFRESH, forward pool batch). A peer that accepts no data for this long has its session closed and logged under `doctor-bgp-peer-not-reading`. Zero or a negative value means the default |
| `ze.fwd.pool.size` | (none) | 0 | **Deprecated:** use `forward-pool-max-bytes` YANG leaf |
| `ze.fwd.pool.maxbytes` | `forward-pool-max-bytes` | 0 | Combined byte budget for 4K+64K buffer pools (0 = unlimited) |
| `ze.fwd.batch.limit` | `forward-batch-limit` | 1024 | Max items per forward batch |
| `ze.fwd.teardown.grace` | `forward-teardown-grace` | 5s | Grace period before forced teardown |
| `ze.fwd.pool.headroom` | `forward-pool-headroom` | 0 | Extra bytes beyond auto-sized pool baseline |
| `ze.buf.read.size` | `read-buffer-size` | 65536 | Per-session TCP read buffer size |
| `ze.buf.write.size` | `write-buffer-size` | 16384 | Per-session TCP write buffer size |
| `ze.cache.safety.valve` | (none) | 5m | UPDATE cache gap-based eviction duration |
| `ze.metrics.interval` | (none) | 10s | Periodic metrics refresh interval |

## Route Server

| Variable | Default | Class | Description |
|----------|---------|-------|-------------|
| `ze.bgp.route-server.worker-queue-size` | 4096 | YANG | Per-source-peer worker channel capacity (overrides YANG `route-server/worker-queue-size`) |

---

## Log Variables

See [logging.md](../../guide/logging.md) for the full list. Logging configuration
lives under `system { log { ... } }` rather than `environment { log { ... } }`.

`ze.log.destination` (`--log-destination`) and `ze.log.source-address`
(`--log-source-address`, IP address or `auto`) are bootstrap logging overrides
shared by `slogutil` and `crashlog` under the standard `CLI > env > config > default`
precedence and automatic GNU CLI option derivation.
<!-- source: internal/core/slogutil/system_config.go -- ApplySystemLogConfig -->
<!-- source: internal/core/crashlog/crashlog.go -- Init -->

---

## Plugin Start

| Variable | Default | Class | Description |
|----------|---------|-------|-------------|
| `ze.plugin.connect-back.timeout` | 30s | ENV | How long the daemon waits, from the fork, for a forked plugin to connect back over TLS and authenticate; a zero, negative or unparsable value means the default. A start that passes it names the plugin, the bound and this key ([process-protocol.md](../api/process-protocol.md#the-connect-back-bound)) (private) |
<!-- source: internal/component/plugin/process/connect_back.go -- connectBackTimeoutKey, connectBackTimeout -->

---

## SSH Client Trust

The SSH client's host-key trust file is caller-side bootstrap input.
`ze.ssh.known.hosts` (`ZE_SSH_KNOWN_HOSTS`) selects the file before any remote
configuration is read, so this setting is env-only and has no daemon YANG leaf.
See [Operations](../../guide/operations.md#override-hostport) for the default
trust path and verification guidance.
<!-- source: internal/component/cli/sshclient/host_keys.go -- knownHostsPath, knownHostKeyCallback -->

The client also reads `ze.ssh.handshake.timeout` (`ZE_SSH_HANDSHAKE_TIMEOUT`)
before authentication. The TCP connection has a 10-second limit. Once TCP
connects, the client allows another 10 seconds by default for SSH key exchange
and authentication. A positive duration such as `90s` sets that second limit.
An unset, malformed, zero or negative value selects the default. A caller's
earlier deadline applies to both stages.
<!-- source: internal/component/cli/sshclient/client.go -- handshakeTimeout; internal/component/cli/sshclient/answer.go -- dialDaemonContext -->

## SSH Server

| Variable | YANG Path | Default | Class | Description |
|----------|-----------|---------|-------|-------------|
| `ze.ssh.idle-timeout` | `environment/ssh/idle-timeout` | 600 (seconds) | YANG | Seconds an SSH connection can stay silent before Ze closes it; `0` disables the idle timeout. Read at SSH server startup before the configured leaf. A negative, overflowing, or unparsable value falls back to the configured leaf (or 600) and is reported under `doctor-env-invalid-value` |
| `ze.ssh.login-mode` | `environment/ssh/login-mode` | operational | YANG | Mode a plain SSH login (one whose client asks for no mode) opens in: `operational` or `configuration`. `ze cli` and `ze config edit` ask for their own mode and are not affected. The daemon reads the env var at each login before the committed leaf; a value naming no mode opens the login operational and shows a warning naming the value and its fix |
<!-- source: internal/component/ssh/idle_timeout.go -- IdleTimeoutEnvKey, resolveIdleTimeout -->
<!-- source: internal/component/ssh/login_mode.go -- LoginModeEnvKey, ResolveLoginMode -->
<!-- source: cmd/ze/hub/session_factory.go -- configuredLoginMode -->

---

## Listener Service Variables

Listener services (web, MCP, looking glass, API) use compound
`ip:port` format (multiple endpoints comma-separated, IPv6 bracket
notation supported). See [configuration.md](../../guide/configuration.md).

| Family | Listen | Enabled | Secret | Auth Mode | Class |
|--------|--------|---------|--------|-----------|-------|
| Web | `ze.web.listen` | `ze.web.enabled`, `ze.web.insecure` | - | - | YANG |
| MCP | `ze.mcp.listen` | `ze.mcp.enabled` | `ze.mcp.secret` | - | YANG |
| gNMI | `ze.gnmi.listen` | `ze.gnmi.enabled` | `ze.gnmi.secret` | `ze.gnmi.auth-mode` | YANG |
| Looking glass | `ze.looking-glass.listen` | `ze.looking-glass.enabled` | `ze.looking-glass.secret` | `ze.looking-glass.auth-mode` | YANG |
| API REST | `ze.api-server.rest.listen` | `ze.api-server.rest.enabled` | `ze.api-server.token` | - | YANG |
| API gRPC | `ze.api-server.grpc.listen` | `ze.api-server.grpc.enabled` | `ze.api-server.token` | - | YANG |
<!-- source: internal/component/config/environment.go -- env var registrations -->

MCP has no variable for the other leaves of its block. Set `auth-mode`,
`bind-remote`, `oauth` and `tls` under `environment mcp` in the configuration.
<!-- source: cmd/ze/hub/source_access.go -- planMCPStartup -->

MCP, REST and gRPC open no listener without a credential, on loopback either.
`ze.mcp.secret` and `ze.api-server.token` each supply one. For REST and gRPC, a
local user is a credential too.
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, filterAPIConfig, mcpMgmtListener -->

### Listen Variables and Named Network Instances

Both the daemon (`cmd/ze/hub`) and `ze doctor` / `show doctor` resolve
management service listeners (SSH, web, looking glass, gNMI, MCP, REST, gRPC,
Prometheus) through one shared function,
`config.ResolveManagementServiceListeners`. Derived GNU CLI options such as
`--web-listen` or `--environment-web-server` are accepted both before and after
`ze start`, take priority over OS environment variables, and go through the same
resolver:

- **Zero configured entries (or entries only in `default`):** `ze.<service>.listen`
  (or `--<service>-listen`) binds in the default network instance.
- **Configured entries in one named network instance:** `ze.<service>.listen`
  (or `--<service>-listen`) replaces only the address and port while keeping
  that network instance, and logs an informational line naming the replaced
  entries and the kept instance. If the variable, derived CLI option, or
  `ze.<service>.enabled=true` (through a loopback default such as MCP
  `127.0.0.1:8080`) resolves to a loopback address in that named instance, Ze
  refuses to bind, does not fall back to the default instance, and reports an
  error naming the variable or flag and its fix.
- **Configured entries in two or more network instances:** the listen variable
  (or derived CLI option) is ignored so Ze never collapses multi-instance
  listeners into one instance. All configured entries stay active and Ze emits
  a `doctor-listen-variable-ignored` warning naming the variable and every
  configured entry.
- **Moving an entry between instances from the environment:** use a list-entry
  config-path override (for example
  `ze.environment.web.server="mgmt ip 0.0.0.0 port 3443 network-instance default"`),
  which updates the list entry in memory before listener resolution runs at
  start, reload, and read-only doctor checks.

<!-- source: internal/component/config/mgmt_listener_resolve.go -- ResolveAllManagementListeners, ResolveManagementServiceListeners, applyMgmtListenOverride -->
<!-- source: internal/component/config/config_path_override.go -- ApplyConfigPathOverrides, ApplyConfigPathOverridesReadOnly -->
<!-- source: cmd/ze/ze_core_dispatch.go -- applyDerivedCLIArg, zeParseGlobalFlags -->
<!-- source: cmd/ze/ze_core_start.go -- startConfigPath, cmdStart -->
<!-- test: internal/component/config/mgmt_listener_resolve_test.go TestResolveManagementListenersAC17AndAC18, TestResolveManagementListenersCLIFlagBeatsEnvAndKeepsInstance -->
<!-- test: cmd/ze/vrf_listen_override_test.go TestAC19WebListEntryEnvOverrideAndCLIFlagPrecedence -->

---

## L2TP

| Variable | Default | Class | Description |
|----------|---------|-------|-------------|
| `ze.l2tp.auth.timeout` | 30s | PROMOTE | PPP auth-phase timeout |
| `ze.l2tp.auth.reauth-interval` | 0s | PROMOTE | PPP periodic re-auth interval (0 disables) |
| `ze.log.l2tp` | warn | ENV | L2TP subsystem log level (private) |
| `ze.l2tp.skip-kernel-probe` | false | ENV | Test-only: skip kernel module probe (private) |
| `ze.l2tp.cqm.echo-interval` | 1s | ENV | LCP echo interval for CQM RTT and loss sampling, applied only when CQM is enabled; an invalid or non-positive value falls back to 1s |
| `ze.l2tp.metrics.poll-interval` | 30s | ENV | Interval between pppN interface stats reads for Prometheus counters |

---

## ExaBGP Compatibility Wrapper

| Variable | Default | Class | Description |
|----------|---------|-------|-------------|
| `exabgp.api.ack` | true | YANG | Wrapper emits `done`/`error` lines on script stdin after each dispatched command |
| `exabgp.api.version` | auto | YANG | ExaBGP API version of each script: `auto` detects from the script's first deciding command, `4` or `6` holds the script from its start |

The `ze exabgp plugin` wrapper reads `exabgp.api.ack` and `exabgp.api.version`
through `env.Get` (every binary that links the wrapper links the config
component, which registers them), so ExaBGP's underscore spellings
`exabgp_api_ack` and `exabgp_api_version` reach it too, and the dotted spelling
wins when both are set, as in ExaBGP (`Environment.setup`: "Priority: env var
(dot) > env var (underscore) > INI file > default"). The parent Ze process
writes them via `config.ApplyEnvConfig` when the operator sets
`environment { exabgp { api { ack <bool>; version auto|4|6; } } }` (an
`environment` subcontainer, distinct from the retired top-level `exabgp` root).
A version value ExaBGP refuses stops the wrapper at start with ExaBGP's own
reason, and `ze exabgp migrate` carries ExaBGP's `api.version` (its `0` written
`auto`).
<!-- source: internal/exabgp/bridge/bridge_ack.go -- AckMode -->
<!-- source: internal/exabgp/bridge/bridge_version.go -- APIVersionFromEnv, ParseAPIVersion -->
<!-- source: internal/exabgp/migration/env.go -- mapEnvKnownKey -->

---

## Test Infrastructure

| Variable | Default | Class | Description |
|----------|---------|-------|-------------|
| `ze.test.bgp.port` | 179 | ENV | BGP TCP port (`le test peer` and the harness; private) |
| `ze.bfd.test-parallel` | false | ENV | BFD parallel test mode (private) |
| `ze.test.bgp.bmp.transmit-queue-bytes` | 268435456 | ENV | Lowers the BMP sender's per-collector transmit-queue byte bound so a functional test reaches the overflow reset; a value below one 65588-byte page or above the default is refused with a warning and the default applies (private) |

<!-- source: internal/component/bgp/plugins/bmp/txqueue.go -- envKeyTxQueueLimit, txQueueLimit -->

### Harness variables

Every harness command is `le test <name>`, so the harness is the `le` process
itself and no variable names a harness file. The runner, a stress repro and
l2tp scale run their own executable. A QEMU guest and the VPP evidence
container run a linux `le` built by `internal/le/linuxle`. One harness variable
remains, under its `le.` spelling only: nothing registers or reads a `ze.`
spelling of it.

| Variable | Default | Description |
|----------|---------|-------------|
| `le.test.no.build` | false | Skip the runner's in-process `ze` build and require a pre-built `ze`. Registered in `internal/test/runner` |

The harness binary-path variables are gone: the runner, l2tp scale and the
QEMU action each run or build their own `le`. `internal/le/le/retired` lists each retired
key, so `le doc check retired-commands` refuses a line that names one.

`ze.test.bgp.port` keeps its `ze.` key: the daemon reads it too, so it is a
product setting.

<!-- source: internal/test/runner/runner.go -- NoBuild -->
<!-- source: internal/le/le/retired/retired.go -- retirements -->

---

## Boolean Values

Accepted: `true`/`false`, `yes`/`no`, `on`/`off`, `enable`/`disable`,
`enabled`/`disabled`, `1`/`0`, in any case. Any other value is an invalid
value (below).
<!-- source: internal/core/env/env.go -- parseBool -->

---

## Config-Path Overrides (`ze.<config-path>`)

Normal configuration leaves stay in their own configuration blocks rather than
moving under `environment { ... }`. Any writable (`config true`) YANG leaf,
leaf-list, presence flag/container, or list with sub-leaves can be overridden
from the environment by prepending `ze.` to its schema path (accepting dotted or
underscore spellings, with dotted winning over underscore) or from the command
line with `--<config-path>`:

| Node kind | Example override |
|-----------|------------------|
| Scalar leaf | `ze.system.dns.timeout=5` or `ZE_SYSTEM_DNS_TIMEOUT=5` or `--system-dns-timeout 5` |
| Leaf-list | `ze.system.conntrack.module="ftp,tftp"` (comma-separated members) |
| Presence flag / container | `ze.system.log.syslog.local=true` or `--no-system-log-syslog-local` |
| List with sub-leaves | `ze.system.name-server="192.0.2.53 source-address 192.0.2.1, 2001:db8::53 source-address auto"` or `ze.environment.web.server="mgmt ip 0.0.0.0 port 3443 network-instance default"` (comma-separated entry specs parsed by Ze's config entry parser) |

<!-- source: internal/component/config/config_path_override.go -- ApplyConfigPathOverrides, ApplyConfigPathOverridesReadOnly, LookupCLIConfigFlag, parseListOverrideEntries -->

The daemon applies an override to the configuration it loads. The SSH client has
no loaded configuration, so for `system ssh heartbeat` it applies the same
override to the operator's own `ze.conf`, or to an empty configuration when there
is none. It never sends a YANG default, because a value that the operator did not
set is the router's to choose.
<!-- source: internal/component/cli/sshclient/heartbeat_settings.go -- operatorHeartbeatSettings -->

### Lists that only the configuration can hold

A list marked `ze:no-override` takes no override. This covers the list, one
entry of it (`ze.<list>.<entry>`) and a leaf of an entry. No shipped module uses
the mark yet.

| Given as | Ze does |
|----------|---------|
| Environment variable | Keeps the list of the configuration and warns under `doctor-env-non-overridable` |
| Option, before or after `start` | Refuses the option and exits 1. The refusal names the option and where to write the entry |

`LookupCLIConfigFlag` therefore has three answers: settable, refused and unknown.
It asks for a marked list only after the ordinary lookup found nothing. The two
readers of the command line that run before the refusal (`startConfigPath` and
`shouldDeferCrashlogForRootStart`) step over a refused option and its value, so
the value is never taken for a path or a command.
<!-- source: internal/component/config/config_path_override.go -- LookupCLIConfigFlag, noOverrideList, noOverrideListFinding, noOverrideOptionRefusal -->
<!-- source: cmd/ze/ze_core_dispatch.go -- lookupCLIEnvOrConfigFlag, takesNextWord, applyDerivedCLIArg -->
<!-- source: cmd/ze/ze_core_start.go -- startConfigPath -->
<!-- source: cmd/ze/ze_core_start_drop.go -- shouldDeferCrashlogForRootStart -->
<!-- test: internal/component/config/config_path_override_test.go TestOverrideNoOverrideList -->
<!-- test: internal/component/config/config_path_override_test.go TestLookupMarkedListRefused -->
<!-- test: cmd/ze/cli_auto_flags_test.go TestCLIOverrideMarkedList -->

### Values that can hold a secret

An override of a list carries whole entries, so its value can hold the secret of
a leaf far below the list. `isSecretSchemaNode` answers yes for a node that is,
or contains at any depth, a `ze:sensitive`, `ze:bcrypt` or `ze:config-template`
leaf. For such a node:

- the log line and the stored record of the override hold no value;
- the finding for an invalid value names the variable and the path, and hides the
  value and the reason, because the reason can quote the value;
- the refusal of an option names the option and hides both too;
- an option with a value gets the warning about process listings;
- a forked plugin does not get the value of an option. A `ze.<config-path>`
  variable in the daemon's own environment still reaches it, with its value.

The command line in a crash report shows no option value, whatever the option
([crash-capture.md](../diagnostics/crash-capture.md)).

An option that no schema knows, such as a misspelled one, gives Ze nothing to
judge its value by. Where it stands decides what Ze prints:

| Place | What Ze does |
|-------|--------------|
| Before `start` | Refuses the option by its name alone. The text after its `=` and the word after it are not printed |
| After `start`, with `=` | Ignores the option and prints nothing of it |
| After `start`, with a separate value | Ignores the option and reads the next word as the path of the configuration, unless a path came before it. The error for that path prints the word on the terminal and in the log, so a secret typed there is shown |
<!-- source: internal/component/config/config_path_override.go -- isSecretSchemaNode, invalidEnvValueFinding, recordAndLogConfigOverride -->
<!-- source: internal/core/env/cli_layer.go -- SetCLISecret -->
<!-- source: internal/core/env/env.go -- ShellSafe -->
<!-- source: cmd/ze/ze_core_dispatch.go -- shownOptionValue, unknownRootWord -->
<!-- source: cmd/ze/ze_core_start.go -- cmdStart, startConfigPath -->
<!-- test: internal/component/config/config_path_override_test.go TestOverrideListValueHidden -->
<!-- test: internal/core/env/cli_layer_test.go TestCrossLayerOverrideHidesSecretPath, TestShellSafeLeavesOutSecretPath -->
<!-- test: cmd/ze/cli_auto_flags_test.go TestCLIOverrideRefusalHidesValue -->

---

## Boot-Time Environment Scan and Values ze Could Not Use

At daemon startup (once the full YANG schema and subsystem catalog are linked,
and before services dial or accept traffic), `config.ReportBootEnvironmentScan`
scans `env.StartupEnviron()` for all `ze.*` / `ZE_*` variables (ignoring `le.*`
harness variables) and logs `WARN` lines tagged with registered doctor codes.
The runtime `env-values` doctor check (`internal/component/doctor`) and
`ze config validate --limit environment` report the same four finding classes:

| Finding class | Doctor code | Meaning |
|---------------|-------------|---------|
| Invalid or out-of-range value | `doctor-env-invalid-value` | Value fails type, range, or YANG validation; Ze ignores the override or uses default |
| Unrecognized key | `doctor-env-unknown-key` | Variable matches no `EnvEntry`, no logging subsystem, and no writable YANG path; suggests closest valid key |
| Non-overridable path | `doctor-env-non-overridable` | Variable targets a `config false` operational path, a non-presence container without a value, or a list that only the configuration can hold (`ze:no-override`) |
| Overlapping env keys | `doctor-env-key-overlap` | Two or more OS variables set the same setting (dot + underscore, canonical + alias, or log shorthand + `system.log.subsystem`); higher-priority spelling wins and fix names `unset` for the shadowed key |

A typed getter (`GetInt`, `GetInt64`, `GetDuration`, `GetBool`, `IsEnabled`)
that reads a value its type cannot parse answers its caller's default, so ze
keeps running, and records the key, the value, the type and the default it
used. A reader that replaces a value outside the range it accepts records that
too, with `env.RecordOutOfRange(key, minimum, maximum, used)`: the report bus
does it for `ze.report.warnings.max` and `ze.report.errors.max`, whether it
clamps a cap above 10000 or answers a cap of 0 or less with the default, and
each start-up log line carries the code `doctor-env-invalid-value`.
`env.InvalidValues()` answers those records, and also judges every registered
entry against its declared `Type` (`env.TypeInt`, `TypeInt64`, `TypeDuration`,
`TypeBool`; `TypeString` takes any text), so a value no reader has read yet is
listed with the entry's registered default. These constants are the one
declaration of the type vocabulary: the config package's YANG
`ValueType.String` and its env registrations use them too. A read record is
answered only while the key still holds the value it judged: after `Set` or a
rebuilt cache gives the key another value, that value is judged instead, so a
corrected key reads clean. Judging never clears a secret from the OS
environment, and a `Secret` key's record carries no value.

Normal cross-layer overrides (`CLI > env`, `CLI > config`, `env > config`)
are logged at `INFO` level only (omitting `Secret: true` values and the values
of [settings that can hold a secret](#values-that-can-hold-a-secret)) and never
appear as warnings or doctor findings. Parent and child log keys (`ze.log=warn`
and `ze.log.bgp=debug`) are specificity levels, not overlaps.

The `env-values` doctor check (runtime phase, `internal/component/doctor`)
reports each finding in `show doctor` with a plain-language explanation and an
exact shell `fix` command. It runs only in the daemon, because the daemon's
environment is the one that matters, and the local `ze doctor` process never
saw it.
<!-- source: internal/core/env/invalid.go -- InvalidValues, RecordOutOfRange, recordUnparsable, newInvalidValue, peek -->
<!-- source: internal/core/env/cli_layer.go -- ScanInherited -->
<!-- source: internal/component/config/config_path_override.go -- ScanEnvironmentFindings, ReportBootEnvironmentScan -->
<!-- source: internal/component/doctor/checks_env_values.go -- envValuesCheck, checkEnvValues, envValueDiagnostic -->
<!-- source: internal/component/config/cli/config_environment.go -- environmentValidationAnswer -->
<!-- test: internal/core/env/env_test.go TestEnvInvalidValueRecorded -->
<!-- test: internal/component/config/config_path_override_test.go TestConfigPathOverrideDotBeatsUnderscoreAndWarnsOverlap -->
<!-- test: internal/component/doctor/env_scan_doctor_test.go TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable -->

---

## Env Var Registry

All Ze env vars are registered via `env.MustRegister()` at package init
time. Calling `env.Get()` with an unregistered key calls `mustBeRegistered`,
which aborts the process with exit code 2.
<!-- source: internal/core/env/registry.go -- MustRegister, EnvEntry -->
<!-- source: internal/core/env/env.go -- mustBeRegistered -->

**Registration traps:**

- **Duplicate identical keys overwrite by link order:** While `validateSpellings`
  panics when two *different* keys normalize to the same spelling, calling
  `env.MustRegister` twice with the *exact same* `Key` overwrites the map entry
  without error. The last `init()` wins, so the active default or flags can
  differ per binary.
- **Register every key beside its reader:** Reading a key whose registration
  package is not linked into the current binary (for example, an SDK key read
  where the SDK is not linked, or a literal key listed in `envPlumbingTable`
  without a matching `env.MustRegister`) exits 2 on the first `env.Get` or
  `env.Set`.
<!-- source: internal/component/config/apply_env.go -- envPlumbingTable -->

**Registration flags:**

| Flag | Meaning |
|------|---------|
| `Private` | Hidden from `ze env list` (tokens, test-only keys) |
| `Secret` | Cleared from OS environment after first `env.Get()`; value remains in the in-process cache |
| `Aliases` | Alternative keys that resolve to the same entry (for YANG-aligned names during promotion) |
| `Deprecated` | Prints a one-time warning to stderr on first use when the var is set, suggesting the replacement key |

**Aliases:** When a setting is promoted from env-only to YANG config, the old
abbreviated env var key stays for backward compatibility and the new
YANG-aligned key is registered as an alias (or vice versa). `Get()` and
`Set()` resolve aliases to the canonical key transparently. Precedence:
canonical key value > alias key value. See `ai/rules/config.md`.

**OS spellings:** Lookup ignores case and treats a dot, an underscore and a
hyphen as one separator. The key `ze.test.doctor.procfs-root` answers to
`ZE_TEST_DOCTOR_PROCFS_ROOT`, to `ze_test_doctor_procfs-root` and to
`ZE.TEST.DOCTOR.PROCFS-ROOT`, so every registered key has a spelling that is a
shell identifier and can be set with `export`. Because two keys that differ
only by separator would read one variable, `MustRegister` panics when a key or
an alias normalizes to the spelling of another key. When several spellings
occur in the inherited environment, a spelling with a dot wins over one
without, whatever their order, which is ExaBGP's own precedence for its
`exabgp.*` settings, even when the dotted value is empty; among spellings of the
same kind the last entry wins. This is separate from registered alias precedence.
`LookupIn(environ, key)` answers the same reading over a child's environment
rather than this process's: one function (`effectiveValues`) builds both the
cache and its answer, so a parent that checks what its child will read cannot
disagree with the child's `Get`. It resolves no alias and needs no
registration, because the key belongs to the child's registry; the compiled
test fixtures use it to find the store root a daemon they start will open.
<!-- source: internal/core/env/env.go -- LookupIn, effectiveValues -->
`Set()` removes other spellings of the canonical key and publishes one canonical
OS entry, so a cache reset or a child process sees the value just written.
`SetFromConfig()` does the same for a value of the configuration file and records
that origin, which `IsFromConfig()` answers until another `Set()`, `Unset()` or
`ResetCache()`. Log levels use it: a later commit replaces the level an earlier
configuration wrote, and never one the operator gave.
<!-- source: internal/core/env/env.go -- SetFromConfig, IsFromConfig -->
<!-- source: internal/core/slogutil/system_config.go -- applyLogSetting -->
`ResetCache()` rereads the environment; it does not remove inherited values.
Tests that use `t.Setenv` directly MUST remove every conflicting spelling before
setting an alias-only fixture and resetting the cache. Setting a dotted key to
`""` does not remove it and still overrides an underscore value. Register cache
cleanup before the `t.Setenv` restoration callbacks: cleanup runs in reverse
order, so the cache is invalidated only after the inherited environment is restored.

`Without()` creates a child environment with all case/separator spellings of
the requested exact keys removed. It leaves the parent environment unchanged
and does not remove neighboring keys or distinct registered aliases.
<!-- source: internal/core/env/env.go -- normalize, ensureCache, Set, ResetCache, Without -->
<!-- source: internal/core/env/registry.go -- MustRegister, validateSpellings, recordSpellings -->

**The shell spelling:** a forked plugin's `run` string is started through
`/bin/sh -c`, and dash drops every inherited variable whose name is not a shell
identifier, so a dotted key (the spelling `Set()` writes) or a hyphenated key
never reached the plugin and the plugin read the key's default. `ShellSafe()`
rewrites a child environment so each ze key arrives once under an identifier:
a variable in the `ze.` namespace becomes its upper-case underscore form
(`ze.log.bgp-rib` becomes `ZE_LOG_BGP_RIB`). A spelling of a registered key in
another namespace that a shell would drop becomes its lower-case underscore
form (`exabgp.api.ack` becomes `exabgp_api_ack`), the only form ExaBGP reads
besides the dotted one, since ExaBGP matches the case written. A spelling of
such a key that is already an identifier keeps its name and case, so a
registered upper-case alias such as `TIME` or `REV` arrives as written. Entries
with the same normalized key become one child entry: the dotted spelling wins,
then the last entry. The winning entry supplies both its value and its shell
spelling. Thus `exabgp.api.ack=true` takes precedence over
`EXABGP_API_ACK=false` in either order and reaches the child once as
`exabgp_api_ack=true`, so the child's `Get()` reads the same value as the parent.
A variable that is no registered key and not in the `ze.` namespace passes
unchanged. A command-line option replaces the entry of its key. The value of an
option that [can hold a secret](#values-that-can-hold-a-secret), or whose key is
registered `Secret`, is left out, and the child then sees what the environment
of the daemon holds for that key, if anything. The live plugin start and the declaration query both build the child
environment through it, and the live start then appends the
`ZE_PLUGIN_*` connect-back variables, which replace any inherited value of the
same name.
<!-- source: internal/core/env/env.go -- ShellSafe, shellName -->
<!-- source: internal/component/plugin/process/process.go -- startExternal -->
<!-- source: internal/component/plugin/declarations.go -- queryChildEnv -->

**Deprecation:** When an env var is superseded (e.g., `ze.fwd.pool.size` by
`ze.fwd.pool.maxbytes`), mark it with `Deprecated: "replacement.key"`.
The warning only fires when the deprecated var is actually set (non-empty),
avoiding noise on every startup.

## Env Completion Catalog

The `internal/core/envcatalog` package provides a shared public env-key
catalog for shell and operational CLI completion. It merges `env.Entries()`
(excludes Private, skips angle-bracket template keys) with concrete
`ze.log.<subsystem>` rows expanded from `slogutil.RegisteredSubsystems()`
merged with runtime `slogutil.Subsystems()`, carrying each entry's derived
GNU `--<kebab>` CLI flag name (`CatalogEntry.CLIFlag`).
<!-- source: internal/core/envcatalog/catalog.go -- VisibleEntries -->

Completion never calls `env.Get()` or any typed getter, so it cannot
mutate `Secret` entries or leak current values. The catalog is metadata-only.

`LookupLogSubsystem()` resolves a concrete `ze.log.<name>` key (canonicalizing
hyphens to dots via `slogutil.CanonicalSubsystemName`) to its
`slogutil.SubsystemInfo`, enabling `ze env get ze.log.bgp` or
`ze env get ze.log.bgp.peer` to return metadata for log keys that are not in
the static env registry.
<!-- source: internal/core/envcatalog/catalog.go -- LookupLogSubsystem -->

---

## Env Var Debt

### PROMOTE Backlog

Env-only vars that operators tune in change tickets; should have YANG backing.
Tracked spec: `spec-l2tp-env-promote` (L2TP).

Reactor forward/buffer vars and RS worker-queue-size have been promoted
(see Forward Pool and Route Server sections above). Web `ui-mode` promoted
in `9a951f717`.

| Env var | Target YANG leaf | Priority | Spec |
|---------|-----------------|----------|------|
| `ze.l2tp.auth.timeout` | `l2tp/auth-timeout` | Medium | spec-l2tp-env-promote |
| `ze.l2tp.auth.reauth-interval` | `l2tp/reauth-interval` | Medium | spec-l2tp-env-promote |

### Naming Violations

| Category | Count | Examples |
|----------|-------|---------|
| Abbreviations in key | 11 | `fwd`, `chan`, `buf`, `rs`, `dest`, `cap` |
| Path doesn't mirror YANG | 4 | `ze.pid.file` vs `daemon/pid`, `ze.bgp.chaos.*` vs `environment/chaos/*` |
| Missing unit suffix | 2 | `teardown.grace`, `auth.timeout` |
| Leaf segment mismatch | 1 | `ze.bgp.announce.delay` (dots) vs `announce-delay` (kebab) |

Naming fixes are paired with PROMOTE work: when a var gets a YANG leaf, register
the YANG-aligned name as an alias and mark the old abbreviated name deprecated.
See `ai/rules/config.md`.

### Deprecation

| Env var | Replacement | Reason |
|---------|-------------|--------|
| `ze.fwd.pool.size` | `ze.fwd.pool.maxbytes` | Legacy overlap, confusing semantics |

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Whenever a setting has an environment variable, precedence is strictly: (1) command-line option, (2) environment variable, (3) configuration (then default, if any) — updated from the initial env-first order by the third 2026-12-24 row (`plan/records/ruling-cli-over-env-precedence-and-overlap-logging.md`). Every registered environment setting automatically exposes a matching GNU `--<kebab>` command-line option derived from its name rather than wiring flags one by one. | Letting an environment variable override a command-line option, letting configuration override either one, or adding an environment variable setting without an automatic matching command-line option. | plan/records/ruling-env-cli-config-precedence.md, plan/records/ruling-cli-over-env-precedence-and-overlap-logging.md | 2026-12-24 |
| Configuration settings remain in their own configuration blocks rather than being placed under `environment { ... }` solely to expose an environment variable; only truly environment-specific settings remain in `environment { ... }`. A configuration path is overridden from the environment by prepending `ze.` to its path (for example `ze.system.name-server`), accepting both dot and underscore separators with dot taking priority over underscore (as ExaBGP does). At startup, Ze parses all `ze.*` / `ZE_*` environment variables and warns if any variable is invalid, unrecognized, or cannot override a setting so an operator is never silently misled. In Thomas's words (voice-transcribed, 2026-12-24; "ARM section" for "`environment` section", "pass all the environment, found them all" for "parse all the environment, find them all"): "I believe perhaps having an ARM section for things which are part of the configuration block is confusing, but we may we should be able to prepend And have for example env ze.system.name-server. To reference the part of the configuration we want to override by env is probably nicer and neater. However, it means that we need to pass all the environment, found them all, and if one is invalid, warn at the boot time that an environment is set up, which the user may think will change something, but that it will not work. Environment value which are only in the environment value may remain in the env section." and "We should allow underscore or dot for the separation on the environment. with the dot taking priority on the underscore, which is what ExabgP does." | Moving normal configuration leaves into `environment { ... }` just to give them an environment variable override, rejecting dot or underscore separator spellings or giving underscore priority over dot, or silently ignoring invalid or unrecognized `ze.*` / `ZE_*` environment variables at startup without a boot-time warning. | plan/records/ruling-env-config-path-override.md | 2026-12-24 |
| The precedence order in the first 2026-12-24 row above is superseded: precedence is strictly (1) command-line option, (2) environment variable, (3) configuration (then default, if any), while automatic command-line options derived from environment settings stay required. When two overlapping environment keys are set for the same setting (such as dotted and underscore spellings, or canonical and alias keys), Ze raises a warning (`WARN`) while dot still takes priority over underscore. When a higher-priority layer overrides a lower-priority layer (such as a command-line option overriding an environment variable or configuration), Ze logs that at informational (`INFO`) level, never as a warning. In Thomas's words (voice-transcribed, 2026-12-24; "client" for "CLI"): "Again, if there is an overlap of two keys for the same thing, we should raise it as a warning. Also we should inform that an environment value was overrided by a conf a command line argument, but that is normal. Use case, it should not be flagged as something worrisome, it should just informational." and "No, the client is first, the env is second, the config is third." | Giving an environment variable higher precedence than a command-line option, letting configuration override either one, failing to warn when overlapping environment keys are set for the same setting, or flagging a normal cross-layer override as a warning instead of informational. | plan/records/ruling-cli-over-env-precedence-and-overlap-logging.md | 2026-12-24 |
| An environment-only bootstrap variable (with its automatic matching command-line option under `CLI > env` precedence, beside existing `ze.config.dir`) selects which configuration file Ze uses by default. It has no leaf inside the configuration file itself, because it is read before the file is opened. In Thomas's words (voice-transcribed, 2026-12-24): "We should probably have another env value to change what configuration is being used by default. And obviously, it should also be a CLI. But there's no point to have it in the file because if you found the file you found the file." | Putting a default-config-file selector leaf inside the configuration file itself, or exposing it only as an env var without its matching CLI option. | plan/records/ruling-cli-standard-ze-conf-and-config-file-env.md | 2026-12-24 |
| Syslog accepts hostnames as well as addresses (resolving them through Ze's own DNS client once available, never via `/etc/resolv.conf`). While syslog is not yet online (at early boot before DNS is ready or during a collector outage), Ze writes logs to a bounded in-memory buffer accessible from the CLI and pushes them to syslog once it comes online; if syslog never comes online, the buffer rotates under memory pressure rather than growing unboundedly. The buffer carries a configuration setting, and it does not live under `environment { ... }` because `environment { ... }` is being redesigned for environment-only settings. In Thomas's words (voice-transcribed, 2026-12-24): "I think we should log to a buffer, memory buffer we can access via a command line/cli until we can push it to the syslog if the syslog never come online, we will rotate when memory pressure exists." and "But yes, require a setting. And it shouldn't be under environment because we're redesigning it." | Refusing hostnames for syslog destinations, dropping early boot syslog entries without buffering them for flush once syslog comes online, hiding buffered entries from the CLI, letting the pending syslog buffer grow unboundedly without a configurable bound, or placing the new logging/buffer setting under `environment { ... }`. | plan/records/ruling-syslog-memory-buffer-flush.md | 2026-12-24 |
| Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`), organized by output type (`stderr`, `stdout`, `kmsg`, `syslog`), with per-subsystem overrides grouped under `subsystem` and a configurable memory `buffer`. Ze's logging subsystem names do not preserve ExaBGP's old environment spellings (`ze exabgp migrate` maps ExaBGP topics onto Ze's canonical names) and omit internal implementation words such as `reactor` (`bgp.reactor.session` becomes `bgp.session`, and similarly for `bgp.peer`, `bgp.cache`, `bgp.forward`). In Thomas's words (voice-transcribed, 2026-12-24): "If we have something, it should be system log and something like the type under log.", "In that case I will accept it.", "But I will not mind to break backwards compatibility with the eNV, it doesn't have to be.", "I don't think we need the word reactor.", and "bgp.reactor.session -> bgp.session". | Keeping logging configuration under `environment { ... }`, distorting Ze's logging subsystem names for ExaBGP env backward compatibility, or exposing internal implementation words like `reactor` in operator-facing BGP logging subsystem names. | plan/records/ruling-system-log-block-and-subsystem-names.md | 2026-12-24 |
| `system { log { syslog { ... } } }` supports multiple syslog hosts (each with its own address or hostname and `source-address`), and ExaBGP compatibility for logging/log-subsystem naming is dropped rather than maintained. In Thomas's words (voice-transcribed, 2026-12-24): "And drop EXABGP compatibility on that If we have it, we do not need it. We need to allow multiple sysloghosts." | Restricting `system { log { syslog { ... } } }` to a single remote syslog host, or keeping ExaBGP compatibility code/mappings for logging and log subsystem names. | plan/records/ruling-syslog-multiple-hosts-no-exabgp-log-compat.md | 2026-12-24 |
| `environment { ... }` is legacy and is to be removed: no setting is added to it, and what it holds moves to the block that owns it, under `system` for a service of the router such as SSH. A setting there still takes its environment variable and its command-line option from its path. This supersedes the 2026-12-24 row above that starts "Configuration settings remain in" only where it lets environment-specific settings stay in `environment { ... }`. In Thomas's words (voice-transcribed): "We have stopped using environment as a place to store data, and its legacy and to be removed." and "it's probably under system you want to have it, and systems can still lead to environment based on the location" | A new setting, or a new block, under `environment { ... }`; keeping `environment { ... }` as the home of any setting once it has moved; an alias that accepts the old place | plan/records/ruling-environment-block-is-legacy.md | 2027-01-01 |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The syslog client of Go 1.27.5's standard library, `log/syslog`, takes no source address: `Dial` receives a network, a remote address, a priority and a tag, and the connection is opened with `net.Dial`, which lets the operating system choose the local address. | https://github.com/golang/go go1.27.5 src/log/syslog/syslog.go Dial, https://github.com/golang/go go1.27.5 src/log/syslog/syslog.go connect | verified: read in the source of an installed go1.27.5, not run | 2026-12-22 |
| Given an empty network, `log/syslog` of Go 1.27.5 never reaches a remote address: it does not use the address it was given. On Unix systems it tries a `unixgram` socket, then a `unix` one, each at `/dev/log`, `/var/run/syslog` and `/var/run/log` in that order, and keeps the first that opens. When none opens, `Dial` returns an error. | https://github.com/golang/go go1.27.5 src/log/syslog/syslog.go Dial, https://github.com/golang/go go1.27.5 src/log/syslog/syslog.go connect, https://github.com/golang/go go1.27.5 src/log/syslog/syslog_unix.go unixSyslog | verified: read the three functions whole in the source of an installed go1.27.5, not run | 2026-12-23 |

---

**Last Updated:** 2026-06-12
