# Environment Variables

Ze reads environment variables for daemon-wide settings and BGP protocol
tuning. Config-backed keys have matching paths under `environment { }`.
Bootstrap, safety, and test keys can be environment-only.
<!-- source: internal/component/config/environment.go -- env var registrations; internal/core/paths/paths.go -- ze.config.dir registration -->

See [environment.md](https://github.com/ze-software/ze/blob/main/docs/architecture/config/environment.md) for the
authoritative list.

## Priority for Config-Backed Keys

1. OS environment variable (shell, systemd `EnvironmentFile`, container runtime)
2. Config file `environment { ... }` block
3. Built-in default

An OS env var is never overwritten by a config value.

## Common Variables

| Variable | Purpose |
|----------|---------|
| `ze.user` | User to drop to after binding privileged ports |
| `ze.pid.file` | Path to PID file written at startup, removed at clean shutdown |
| `ze.pprof` | Bind pprof HTTP server (e.g. `127.0.0.1:6060`). The host must be a loopback address. Empty disables |
| `ze.hide-version` | Keep the `X-Ze-Version` build banner off every HTTP response. Default false |
| `ze.bgp.openwait` | Seconds to wait for peer OPEN after TCP connect |
| `ze.bgp.announce.delay` | Duration to block between reactor Ready and first UPDATE |
| `exabgp.api.ack` | ExaBGP bridge: emit `done`/`error` ack lines on plugin stdin |
| `ze.web.certificate` | PKI store entry the web HTTPS listener serves. Empty means self-signed |
| `ze.gnmi.auth-mode` | gNMI authentication mode: `user` (default) or `secret` |
| `ze.gnmi.secret` | gNMI shared secret when `auth-mode` is `secret` (replaces `ze.gnmi.token`, no alias) |
| `ze.looking-glass.auth-mode` | Looking glass authentication mode: `open`, `secret`, or `user` (required when enabled) |
| `ze.looking-glass.secret` | Looking glass shared secret when `auth-mode` is `secret` (replaces `ze.looking-glass.token`, no alias) |
| `ze.looking-glass.certificate` | PKI store entry the looking glass serves. Empty means self-signed |
| `ze.mcp.secret` | MCP shared secret for `auth-mode=secret` (replaces `ze.mcp.token`, no alias) |
| `ze.api-server.token` | Token of the REST and gRPC API, used when the config sets none |
| `ze.chaos.mcp.token` | Token of the MCP servers that `./le chaos run` starts. Empty means a random one, printed at start |

## Config Block Syntax

The same knobs can be expressed in the config file:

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
    log {
        level INFO
        bgp.routes debug
    }
}
```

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
