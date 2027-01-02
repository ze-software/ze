# Environment Variables

Ze reads environment variables and auto-derived GNU command-line options for
daemon-wide settings, bootstrap selectors, and schema-driven `ze.<config-path>`
overrides of writable YANG configuration nodes. Bootstrap, safety, and test
keys can be environment-only (`ze.config.dir`, `ze.config.file`).
<!-- source: internal/component/config/environment.go -- env var registrations; internal/core/paths/paths.go -- ze.config.dir, ConfigFileKey; internal/component/config/config_path_override.go -- ApplyConfigPathOverrides -->

See [environment.md](https://github.com/ze-software/ze/blob/main/docs/architecture/config/environment.md) for the
authoritative list.

## Priority Order

Every setting that accepts an environment variable follows one strict order:

1. Command-line option (`--<kebab>` / `--no-<kebab>`, automatically derived from the setting name)
2. OS environment variable (shell, systemd `EnvironmentFile`, container runtime; dotted spelling beats underscore spelling, canonical beats alias)
3. Configuration file
4. Built-in or YANG default

A higher-priority layer is never overwritten by a lower-priority layer. Normal
cross-layer overrides (`CLI > env`, `CLI > config`, `env > config`) log an
informational `INFO` message (never echoing secret values) and raise no warning
or doctor finding.

## Automatic GNU CLI Options

Every registered `ze.*` environment variable automatically gets a matching GNU
long option on `ze` by stripping `ze.` and replacing `.` / `_` with `-` (plus
`--no-<kebab>` for booleans). Writable YANG configuration paths accept the same
`--<config-path>` spelling before the command verb:

```sh
ze --config-file /etc/ze/edge.conf --system-dns-timeout 3 start
ze --mcp 9718 --mcp-secret "$SECRET" start
```

Passing a secret via a CLI option prints a stderr warning about process-list
visibility without echoing the secret; prefer the environment variable or config
file in production.

## Config-Path Overrides (`ze.<config-path>`)

Normal configuration settings stay in their own configuration blocks rather than
moving into `environment { ... }`. Override any writable leaf, leaf-list,
presence flag, or list with sub-leaves by prepending `ze.` (or `ZE_`):

```sh
# Scalar leaf under system { dns { timeout ...; } }
export ZE_SYSTEM_DNS_TIMEOUT=5

# Leaf-list (comma-separated members)
export ZE_SYSTEM_CONNTRACK_MODULE="ftp,tftp"

# Presence container / flag
export ZE_SYSTEM_LOG_SYSLOG_LOCAL=true

# List with sub-leaves (comma-separated entries)
export ZE_SYSTEM_NAME_SERVER="192.0.2.53 source-address 192.0.2.1, 2001:db8::53 source-address auto"
export ZE_SYSTEM_LOG_SYSLOG_HOST="192.0.2.100 port 514 source-address 192.0.2.1"
```

Some lists can be written in the configuration only. Ze refuses an option for
such a list and exits 1. It ignores an environment variable for one, and warns.

When a setting can hold a secret, such as a list whose entries contain one, Ze
does not print the value you gave: not in the log, not when it refuses it, and
not in a crash report.

Two ways to see the value remain:

- Other users of the host can read an option and its value in the process list.
- When you misspell an option after `ze start` and give its value as a separate
  word, Ze takes that word for the path of the configuration file. The error for
  the missing file shows it. Write `--<option>=<value>` to avoid this.
<!-- source: internal/component/config/config_path_override.go -- LookupCLIConfigFlag, noOverrideListFinding, isSecretSchemaNode -->
<!-- source: internal/core/crashlog/crashlog.go -- appendCommand -->
<!-- source: cmd/ze/ze_core_start.go -- startConfigPath -->

## Boot-Time Environment Scan

At startup, Ze scans all `ze.*` / `ZE_*` variables (`le.*` harness variables are
ignored) and logs a `WARN` line — also reported by `ze show doctor` and
`ze config validate --limit environment` — for four fault classes:

- **`doctor-env-invalid-value`:** unparsable, out-of-range, or schema-invalid value
- **`doctor-env-unknown-key`:** unrecognized key (with a "did you mean?" suggestion)
- **`doctor-env-non-overridable`:** read-only (`config false`) path, container-only path, or a list that only the configuration can hold. Ze keeps the list of the configuration
- **`doctor-env-key-overlap`:** two or more env variables set for the same setting (such as `ze.system.dns.timeout` and `ZE_SYSTEM_DNS_TIMEOUT`; dot still wins and the fix names `unset` for the shadowed variable)

## Common Variables

| Variable | CLI Option | Purpose |
|----------|------------|---------|
| `ze.config.dir` | `--config-dir` | Override default config directory |
| `ze.config.file` | `--config-file` | Override default config filename (env/CLI only; no config-file leaf). Also selects the standard local `ze.conf` that offline CLI commands read for `system { name-server }` |
| `ze.system.name-server` (`ZE_SYSTEM_NAME_SERVER`) | `--system-name-server` | Override router and offline CLI DNS servers under `CLI > env > config` precedence using comma-separated entry specs (for example `"192.0.2.53 source-address auto"`). Never reads `/etc/resolv.conf`; hostnames as DNS servers are refused |
| `ze.user` | `--user` | User Ze drops root privileges to early in `ze start`, before it opens the store and starts plugins |
| `ze.pid.file` | `--pid-file` | Path to PID file written at startup, removed at clean shutdown |
| `ze.pprof` | `--pprof` | Bind pprof HTTP server (e.g. `127.0.0.1:6060`). The host must be a loopback address. Empty disables |
| `ze.hide-version` | `--hide-version` | Keep the `X-Ze-Version` build banner off every HTTP response. Default false |
| `ze.bgp.openwait` | `--bgp-openwait` | Seconds to wait for peer OPEN after TCP connect |
| `ze.bgp.announce.delay` | `--bgp-announce-delay` | Duration to block between reactor Ready and first UPDATE |
| `exabgp.api.ack` | `--exabgp-api-ack` | ExaBGP bridge: emit `done`/`error` ack lines on plugin stdin |
| `ze.web.certificate` | `--web-certificate` | PKI store entry the web HTTPS listener serves. Empty means self-signed |
| `ze.gnmi.auth-mode` | `--gnmi-auth-mode` | gNMI authentication mode: `user` (default) or `secret` |
| `ze.gnmi.secret` | `--gnmi-secret` | gNMI shared secret when `auth-mode` is `secret` (replaces `ze.gnmi.token`, no alias) |
| `ze.looking-glass.auth-mode` | `--looking-glass-auth-mode` | Looking glass authentication mode: `open`, `secret`, or `user` (required when enabled) |
| `ze.looking-glass.secret` | `--looking-glass-secret` | Looking glass shared secret when `auth-mode` is `secret` (replaces `ze.looking-glass.token`, no alias) |
| `ze.looking-glass.certificate` | `--looking-glass-certificate` | PKI store entry the looking glass serves. Empty means self-signed |
| `ze.mcp.secret` | `--mcp-secret` | MCP shared secret for `auth-mode=secret` (replaces `--mcp-token` and `ze.mcp.token`, no alias) |
| `ze.api-server.token` | `--api-server-token` | Token of the REST and gRPC API, used when the config sets none |
| `ze.chaos.mcp.token` | `--chaos-mcp-token` | Token of the MCP servers that `./le chaos run` starts. Empty means a random one, printed at start |

## Config Block Syntax

Daemon-bootstrap environment knobs live in `environment { ... }` (logging lives
under `system { log { ... } }`):

```ze
environment {
    daemon {
        pid "/run/ze.pid"
        user "zeuser"
    }
    bgp {
        openwait 60
        announce-delay 5s
    }
    pprof "127.0.0.1:6060"
    hide-version true
    exabgp {
        api {
            ack false
        }
    }
    chaos {
        seed 0
        rate "0.1"
    }
    reactor {
        cache-ttl 60
    }
}
```

`daemon user` works when root starts Ze from a configuration file. A Ze that runs as root on
its own store, such as an appliance, refuses it: set `ZE_USER` instead, on a store that this
user owns.
<!-- source: cmd/ze/hub/daemon_user.go -- verifyDaemonUser -->

## VPP Reply Timeouts

Each of these variables limits how long Ze waits for one answer from VPP. A VPP
that goes silent makes the call fail and does not stop Ze.

| Variable | Used by | Default | Range |
|----------|---------|---------|-------|
| `ze.vpp.reply-timeout` | Every other request to VPP: interfaces, static routes in a named table, IPsec ([VPP](../vpp/index.md)) | `10s` | `1s` to `60s` |
| `ze.fib.vpp.reply-timeout` | `fib vpp`, for each route change ([VPP](../vpp/index.md)) | `10s` | `1s` to `60s` |
| `ze.firewall.vpp.reply-timeout` | The firewall on VPP ([Firewall](../firewall/index.md)) | `10s` | `1s` to `60s` |
| `ze.traffic.vpp.reply-timeout` | Traffic control on VPP ([Traffic control](../traffic-control/index.md)) | `10s` | `1s` to `60s` |
<!-- source: internal/component/vpp/reply_timeout.go -- ReplyTimeout -->
<!-- source: internal/plugins/fib/vpp/reply_timeout.go -- vppReplyTimeout -->

A value above about 6 seconds seldom helps a slow VPP
([When VPP does not answer](../vpp/index.md#when-vpp-does-not-answer)).
<!-- source: internal/component/vpp/conn_health.go -- connectionProbeTimeout -->

## Discoverability

Shell completion offers env-key suggestions after `ze env get` and
`ze env registered` using canonical dot-form keys. Concrete
`ze.log.<subsystem>` keys (visible in `ze env list`) are completable
and inspectable via `ze env get`.
<!-- source: internal/core/envcatalog/catalog.go -- VisibleEntries -->

In the interactive CLI operational mode, `show env get` and
`show env registered` also offer env-key completion through the
shared command tree. `wireEnvHints` spells the `show` in those two paths
as `command.VerbShow`, the verb registry's own constant, so renaming the
read verb moves the completion paths with it.
<!-- source: internal/component/command/valuehints.go -- wireEnvHints -->
<!-- source: internal/component/command/verbs.go -- VerbShow -->

## Changes in 2026-04

The ExaBGP compatibility surface was trimmed. Every
`ze.bgp.daemon.*`, `ze.bgp.log.*`, `ze.bgp.tcp.*`, `ze.bgp.api.*`, and
`ze.bgp.debug.*` variable was either renamed, dropped, or plumbed from
a YANG leaf to a new env key:

| Old | New / Action |
|-----|--------------|
| `ze.bgp.daemon.pid` | Plumbed to `ze.pid.file` (YANG leaf kept) |
| `ze.bgp.daemon.user` | Plumbed to `ze.user` (YANG leaf kept) |
| `ze.bgp.daemon.daemonize`, `drop`, `umask` | Dropped (use systemd unit file) |
| `ze.bgp.log.level`, `destination`, `short` | Dropped (slogutil owns `ze.log.*`) |
| `ze.bgp.tcp.attempts` | Dropped (test harness sends SIGTERM) |
| `ze.bgp.tcp.delay` | Dropped; new `ze.bgp.announce.delay` duration |
| `ze.bgp.tcp.port` | Renamed `ze.test.bgp.port` (test infrastructure only) |
| `ze.bgp.tcp.acl` | Dropped (experimental, unimplemented) |
| `ze.bgp.bgp.openwait` | Renamed `ze.bgp.openwait` |
| `ze.bgp.cache.attributes` | Dropped (caching is architectural) |
| `ze.bgp.debug.pprof` | Renamed `ze.pprof` (process-wide) |
| `ze.bgp.debug.*` (pdb/memory/rotate/etc.) | Dropped (use `go tool pprof`, `ze.log`) |
| `ze.bgp.api.ack` | Dropped; `exabgp.api.ack` handles bridge ack |
| `ze.bgp.api.chunk`, `encoder`, `respawn`, ... | Dropped (Ze manages plugins) |

The `ze exabgp migrate --env` tool converts surviving keys to Ze YANG
blocks and emits `# <key> -- no longer supported` comments for dropped
ones so an operator can audit an ExaBGP env file before commit.


## Related tasks

- [Configuration model](https://ze-software.net/release/master/guides/configuration-model/) — Find the settings for a subsystem.
- [Open the CLI](https://ze-software.net/release/master/guides/cli/) — Connect to Ze and explore commands.
- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.


## Feature overview

- [Environment Variables](https://ze-software.net/release/master/features/#feature-environment) — Change selected runtime defaults for a Ze process.


## Implementation evidence

- [Environment Variables](https://ze-software.net/release/master/reference/feature-status/#feature-environment-variables) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
