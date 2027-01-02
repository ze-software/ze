# Environment Configuration Block

## TL;DR

**This block is legacy and is to be removed** (Thomas, 2027-01-01,
`plan/records/ruling-environment-block-is-legacy.md`). Add no setting to it. A new
setting goes in the block that owns it, such as `system { ssh { ... } }`, and still
takes an environment variable and an option from its path. This page describes what
the block holds until those settings move.

YANG container `environment { }` sets process options from the config file.
`ze-hub-conf` defines the container. Service modules add their settings with
YANG augments. `ze-api-conf` supplies `api-server` and its shared token.
The independently built gRPC and REST modules add their containers under it.

Ordinary settings populate env vars. `backup/directory` takes effect on commit.

<!-- source: internal/component/api/yang/ze-api-conf.yang -- api-server augment -->
<!-- source: internal/component/api/grpc/yang/ze-grpc-conf.yang -- grpc augment -->
<!-- source: internal/component/api/rest/yang/ze-rest-conf.yang -- rest augment -->

```
environment {
    daemon {
        pid "/run/ze/ze.pid";
        user "zeuser";
    }
    backup {
        directory "/srv/ze-backups";
    }
    bgp {
        openwait 60;
        announce-delay 5s;
    }
    pprof "127.0.0.1:6060";
    hide-version true;
    exabgp {
        api {
            ack false;
        }
    }
    chaos {
        seed 0;
        rate "0.1";
    }
    reactor {
        cache-ttl 60;
    }
}
```

Priority: **CLI option > OS env > config block > YANG default**.

Normal configuration settings stay in their own blocks (such as
`system { log { ... } }` and `system { dns { ... } }`) and accept
`ze.<config-path>` environment overrides and matching `--<config-path>` CLI
options. None of them moves into `environment { ... }`, and the settings still there
move out before the block is removed.

`backup/directory` selects the absolute parent of private backup uploads,
editor workspaces and download snapshots. The `ze.backup.directory` OS override
wins. The backup leaf uses the configuration commit lifecycle instead of OS
environment plumbing, so a successful commit selects a checked folder without
a restart. Preparation creates a missing parent and probes real write access
as the daemon account; rejection keeps the old effective selection. Existing
workspace and download files remain in their original roots until close or
expiry. Removing the leaf restores the existing platform data directory's
`backups` folder unless the OS override is set; unresolved development layouts
retain the OS temporary folder. The ordinary plumbed environment settings keep
their startup-only behavior.
<!-- source: internal/component/hub/yang/ze-hub-conf.yang -- backup, directory -->
<!-- source: internal/component/config/cli/register_artifact_directory.go -- prepareArtifactDirectory -->

The config loader overlays `ze.<config-path>` overrides onto the validated tree,
extracts `system { log { ... } }` via `config.ExtractSystemLogConfig` into
`slogutil.ApplySystemLogConfig`, and plumbs surviving `environment/` leaves via
`config.ApplyEnvConfig`. The live `backup/directory` leaf is excluded from env
plumbing. Each plumbed leaf writes the target env var at startup only when no
CLI option or OS env value is already set; higher-layer overrides log at `INFO`
level. The daemon reads the active configuration and any rollback candidates
without publishing these settings, then applies the accepted configuration's
settings. Read-only callers such as `ze doctor` and candidate validation also
leave the process's environment untouched.

A reload publishes in two steps. The hub's loader (`config.LoadReloadConfig`)
plumbs the `environment/` leaves that have no value yet. Once the whole reload is
accepted, the hub calls `config.PublishLogLevels`, which puts the levels of
`system { log { ... } }` in force and leaves its outputs to a restart. So a
refused commit leaves no level behind, but an `environment/` leaf that it sets for
the first time stays in the process. The BGP loaders read the same candidate for
their peers through `config.ReadCandidateConfig`, which lays the
`ze.<config-path>` overrides over the tree and publishes nothing.
<!-- source: internal/component/config/loader.go -- LoadReloadConfig, PublishLogLevels, ReadCandidateConfig -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: internal/component/bgp/config/loader_create.go -- createReloadFunc, createInstanceFileReloadFunc -->
<!-- source: internal/component/config/apply_env.go -- ApplyEnvConfig, envPlumbingTable -->
<!-- source: internal/component/config/system_log.go -- ExtractSystemLogConfig -->
<!-- source: internal/core/slogutil/system_config.go -- ApplySystemLogConfig -->
<!-- source: internal/component/config/loader.go -- ReadConfigForStart, ReadConfig, PublishEnvironment -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->

## Sections

| Section | Option | Env var | Default | Notes |
|---------|--------|---------|---------|-------|
| `daemon` | `pid` | `ze.pid.file` | "" | Hub writes the PID file after privilege drop and removes it at clean shutdown. When `daemon/user` is set, the parent directory must be writable by that user (for example `/run/ze/ze.pid`). |
| `daemon` | `user` | `ze.user` | "" (keeps root) | Drops root privileges early in `ze start`, before crashlog initialization, store open or create, plugin forks, engine start, and PID file creation, retaining Linux `DaemonCapabilities`. Omitting this leaf keeps root (the YANG schema `default "zeuser"` is not materialized when the leaf is absent). The containing config directory and PID directory must be writable by this user. A Ze that runs as root on its own store, such as an appliance, refuses a commit of this leaf, because the store is open before Ze reads it. A start that finds it stored ignores it, stays root and reports it in `ze doctor`. Set `ZE_USER` there, on a store that this user owns. |
| `bgp` | `openwait` | `ze.bgp.openwait` | 120 | Seconds to wait for peer OPEN (1-3600) |
| `bgp` | `announce-delay` | `ze.bgp.announce.delay` | 0s | Duration to delay first UPDATE after reactor Ready |
| `pprof` | (top-level leaf) | `ze.pprof` | "" | pprof HTTP server address, e.g. `127.0.0.1:6060`, loopback only |
| `hide-version` | (top-level leaf) | `ze.hide-version` | false | Keeps `X-Ze-Version` off the web and looking-glass responses |
| `chaos` | `seed` | `ze.bgp.chaos.seed` | 0 | PRNG seed (0 = disabled) |
| `chaos` | `rate` | `ze.bgp.chaos.rate` | "0.1" | Fault probability (0.0-1.0) |
| `reactor` | `speed`, `cache-ttl`, `cache-max`, `update-groups`, `forward-queue-size`, `forward-batch-limit`, `forward-pool-max-bytes`, `forward-pool-headroom`, `forward-teardown-grace`, `read-buffer-size`, `write-buffer-size` | `ze.bgp.reactor.*` / `ze.fwd.*` / `ze.buf.*` | per-leaf | Reactor tuning |
| `exabgp/api` | `ack` | `exabgp.api.ack` | true | ExaBGP bridge ack emission |
<!-- source: internal/component/hub/yang/ze-hub-conf.yang -- environment container -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- environment augment -->

Logging configuration moved out of `environment { ... }` into
`system { log { ... } }` (`internal/component/config/system/yang/ze-system-conf.yang`),
with output sub-blocks (`stderr`, `stdout`, `kmsg`, `syslog`), keyed `subsystem`
lists validated against `slogutil`'s catalog, bounded in-memory `buffer`
settings, and multi-host syslog forwarding. See [logging.md](../../guide/logging.md).

## Retired Keys

The ExaBGP-compat containers `environment/tcp`, `environment/cache`,
`environment/api`, `environment/debug` were removed in 2026-04.
Operators with legacy ExaBGP INI configs can convert via
`ze exabgp migrate --env <file>`: surviving keys become YANG blocks,
dropped keys become `# <key> -- no longer supported` comments.
<!-- source: internal/exabgp/migration/env.go -- mapEnvKnownKey -->

See [environment-variables.md](../../guide/environment-variables.md)
for the retiree list and rename table.
