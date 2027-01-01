# Self-Update Guide

Ze can automatically download, verify, and install firmware updates on non-gokrazy
deployments. This guide covers server setup, client configuration, manual operations,
and fleet deployment.

## Overview

The self-update feature extends ze's periodic version check (which only reports
availability) to a full signed update cycle:

1. **Check & verify manifest:** fetch the signed JSON manifest from a configured URL, verify the OpenSSH SSHSIG signature against trusted keys under namespace `ze-update@ze-software.net`, and verify OS, arch, build flavor, and strictly newer release order (`YY.WW.DR`: ISO week-year, ISO week, ISO weekday, release within the day)
2. **Download:** fetch the signed release `.tar.gz` archive into a dot-prefixed temporary file in the Ze home (`<prefix>/lib/ze/`), stopping immediately if the body exceeds the signed statement size (capped at 500 MB)
3. **Verify:** compute streaming SHA-256 during download and compare against the signed statement digest (and re-hash the held archive again right before unpacking after any maintenance-window wait)
4. **Stage:** unpack only the members under `usr/local/lib/ze/<release>/` (or `lib/ze/<release>/`) into a dot-prefixed staging directory inside the Ze home — skipping the archive's launcher member and refusing path traversal, links, devices, FIFOs, or setuid/setgid bits — verify `<staging>/ze version`, validate the active configuration with `<staging>/ze [--plugin <name>...] config validate --local <file|->` (with `ZE_VERSION` removed and a 15-second timeout; stored configs are piped read-only over stdin `-`), and when the active configuration enables VPP (`activeConfigUsesVPP`), run the staged binary's VPP unpack (`defaultUnpackStagedVPP`) into `<staging>/vpp/runtime` BEFORE atomic rename to `<prefix>/lib/ze/<release>/` beside the running version. If the staged release refuses the configuration, Ze deletes the staging directory without renaming or restarting, records `failed-config-incompatible` in update history, and raises `doctor-update-config-incompatible` with a redacted diagnostic and fix; when a later validation passes, that warning is cleared. If unpacking VPP fails (disk full, read-only directory, missing embedded bundle, or checksum error, `errVPPUnpackFailed`), Ze likewise deletes the staging directory before renaming, keeping the running version and its existing `vpp/` files intact (and retaining earlier version directories alongside their `vpp/` files until removed with `ze uninstall version <release>`)
5. **Restart:** optionally re-execute the prefix launcher (`<prefix>/bin/ze`) with `ZE_VERSION` removed so the daemon starts the newest installed version. When VPP is enabled and the new release carries a different bundle, the new Ze stops the old VPP and starts `ze-vpp@<new-release>.service` (forwarding pauses during that VPP restart; when both releases carry the same bundle, VPP keeps running without restart)
<!-- source: internal/component/config/system/selfupdate_archive.go -- stageVersionDirectory, defaultValidateStagedConfig, defaultUnpackStagedVPP, errVPPUnpackFailed, activeConfigUsesVPP -->
<!-- source: internal/component/config/system/register_doctor_codes.go -- codeUpdateConfigIncompatible -->

Each step can fail independently. No file of the running version is ever modified,
and the root-owned launcher at `<prefix>/bin/ze` is never overwritten by the
daemon (`ze doctor` reports `doctor-launcher-outdated` when a newer release ships
an updated launcher). Every path — automatic `auto-apply`, manual `download` and
`apply`, and passive `update-check` — requires a valid signature from a trusted key.

## Server Setup

### ze update serve

Ze includes a standalone update server for build infrastructure:

```
ze update serve --archive /path/to/ze_26.50.31_linux_amd64.tar.gz --listen :8080
```

Before starting, sign the release archive on the build host so `<archive>.statement` and
`<archive>.statement.sig` sit beside it:

```bash
ssh-keygen -t ecdsa -b 384 -N "" -f ./ze-update-key
./bin/ze-host appliance sign binary /path/to/ze_26.50.31_linux_amd64.tar.gz version 26.50.31 key ./ze-update-key
```

Create the key once and keep `ze-update-key` private. The line in
`ze-update-key.pub` is the `trusted-key` value for each device. Without `key`,
the command signs through your SSH agent. `./bin/ze-host` is the build-host
command, which `./le build host-driver` builds.
<!-- source: internal/appliance/cmd_sign.go -- runSignBinary, loadBinarySigner -->

When `--archive` is omitted, `ze update serve` looks for `<executable>.tar.gz`
first and falls back to `<executable>`. If either `.statement` or `.statement.sig`
is missing, malformed, or does not match the payload's SHA-256, `ze update serve`
(and `update serve start`) refuses to start without opening a listener.

Endpoints:

| Path | Purpose |
|------|---------|
| `GET /version.json` | Signed manifest envelope (`statement`, `signature`, `paused`) |
| `GET /<goos>/<goarch>` | Signed release archive (`.tar.gz`) download |
| `GET /<goos>/<goarch>/sha256` | Hex SHA-256 digest (text/plain) |

The server reads and validates the signed statement and SHA-256 at startup. If
the archive changes on disk (rebuild), re-sign it and restart the server.

`--listen` accepts an IP address (`192.0.2.1:8080`, `[2001:db8::1]:8080`), an
empty host (`:8080`), or `localhost:<port>`. Any other hostname is refused
without performing a DNS lookup, because a listener binds a local address.

<!-- source: internal/plugins/update-cmd/cmd/serve.go -- runUpdateServe, validateUpdateServeListenFor -->
<!-- source: internal/plugins/update-cmd/cmd/serve_daemon.go -- updateServeOwner, the server under the daemon -->

### Under the daemon

A running daemon can serve the same endpoints itself, from any command surface
(`ze cli`, SSH, the web, REST, gRPC, MCP):

```
update serve                                                                # answers {"running": false, "paused": false}
update serve start listen :8080 archive /path/to/ze_26.50.31_linux_amd64.tar.gz
update serve pause                                                          # toggles the pause, answers the state it left
update serve stop                                                           # answers once the server has ended
```

`update serve` alone answers the status of the daemon's server: whether it
runs and, while it does, the address it listens on and whether it is paused.
It starts nothing. Without `listen`, the server listens on `:8080`. As with
`ze update serve --listen`, `listen` accepts only an IP address, `:port`, or
`localhost:<port>` and refuses any other hostname. Port 0 picks a free port, and
the answer names it. A daemon runs one update server at a time: a second
`update serve start` is refused until `update serve stop`. A signal sent to the
daemon reaches the daemon, not its server, so `update serve pause` takes the
place of `SIGUSR1` there. The server lives no longer than the daemon: stopping
the daemon stops its update server, and the daemon finishes stopping only once
the server has ended. A failed graceful shutdown or forced connection close is
returned to `update serve stop`. During daemon shutdown, the same failure is
retained in `StopFailure` and makes the daemon exit with failure.
<!-- source: internal/plugins/update-cmd/cmd/serve_daemon.go -- updateServeOwner.endWithDaemon -->
<!-- source: internal/plugins/update-cmd/cmd/serve_daemon.go -- updateServeOwner.status -->
<!-- source: internal/component/plugin/server/stop_hooks.go -- Server.OnStop -->

### Pause Mechanism

Two mechanisms, ORed together:

- **File:** create a file named `update-paused` in the binary's directory. Remove to unpause.
- **Signal:** send `SIGUSR1` to the foreground `ze update serve` to toggle the in-memory pause state. Logged to stderr. Under the daemon, `update serve pause` toggles it instead.

When paused, the manifest returns `"paused": true`. Clients with `auto-apply` stop
downloading. Manual commands (`update system firmware apply`) bypass pause.

### Custom Server

Any HTTPS server returning the signed manifest JSON envelope works:

```json
{
    "statement": "<base64-encoded exact bytes of BinaryStatement JSON>",
    "signature": "-----BEGIN SSH SIGNATURE-----\n...\n-----END SSH SIGNATURE-----\n",
    "paused": false,
    "download-url": "https://cdn.example.com/releases/ze-linux-amd64"
}
```

The `statement` field contains the exact signed JSON bytes encoded in base64.
Ze verifies the OpenSSH SSHSIG signature in the `ze-update@ze-software.net`
namespace with SHA-512 and an `ecdsa-sha2-nistp384` or `ssh-mldsa-87` key.
The decoded statement looks like this.

```json
{
    "format": "ze-update-statement-1",
    "version": "26.21.31",
    "os": "linux",
    "arch": "amd64",
    "flavor": "distro",
    "sha256": "a1b2c3d4...64hex",
    "size": 52428800,
    "minimum-version": "26.14.31",
    "issued": "2026-05-20T12:00:00Z"
}
```

`statement` and `signature` are mandatory for every update path — automatic
`auto-apply`, manual `download` and `apply`, and passive version checks alike.
Unsigned manifests are always refused before any binary download.

Optional envelope fields: `paused` (server-side hold for auto-apply),
`download-url` (override download location; must be HTTPS, or HTTP on loopback).
Optional statement field: `minimum-version` (signed sequential upgrade floor).

The server answers each request where it is asked. Ze follows a redirect of
the manifest or of the binary only within the scheme and host of the request:
a redirect to another host, or from `https` to `http`, is refused, and the
target receives nothing. Configure the `url` the manifest really lives at, and
name a binary on another host in `download-url`.

## Client Configuration

When running your own update server or pinning keys, configure up to 16
`trusted-key` entries. Each entry takes one OpenSSH public key line of type
`ecdsa-sha2-nistp384` or `ssh-mldsa-87`. Ze refuses other key types,
`ssh-ed25519` included. In every example, replace the entire quoted value with
your signing key's public line.

**Configure at least one `trusted-key`.** Current builds contain no Ze release
key, so Ze refuses every update until you do. Once a build does contain release
keys, your `trusted-key` entries replace them.
<!-- source: pkg/updatesig/releasekeys/keys.go -- compiledKeys, Keys -->
<!-- source: internal/component/config/validators_update.go -- UpdateTrustedKeyValidator -->
<!-- source: pkg/updatesig/verify.go -- ParsePublicKey, SupportedKeyTypesSummary -->

### Check-only (default)

```ze-guide-update
system {
    update-check {
        url https://update.example.com/version.json
        source-address auto
        trusted-key "ecdsa-sha2-nistp384 <base64> ops@example.com"
    }
}
```

Daily signed check, report via `show system update` (including
`signing-key-fingerprint`) and `show warnings`. No download.

### Fleet (automated with scheduling)

```ze-guide-update
system {
    update-check {
        url https://update.example.com/version.json
        source-address auto
        trusted-key "ecdsa-sha2-nistp384 <base64> ops@example.com"
        interval 3600
        auto-apply true
        spread 1800
        maintenance-window {
            start 02:00
            end 06:00
        }
        restart {
            time 03:00
        }
    }
}
```

Check hourly. On new version: wait a random delay up to 30 minutes (spread),
download and verify at any time, replace binary only between 02:00 and 06:00,
restart at 03:00.

### Lab (immediate)

```ze-guide-update
system {
    update-check {
        url https://update.example.com/version.json
        source-address auto
        trusted-key "ecdsa-sha2-nistp384 <base64> ops@example.com"
        interval 300
        auto-apply true
        spread 0
        restart {
            immediate
        }
    }
}
```

Check every 5 minutes. Download immediately, stage, restart within 5 seconds.

## CLI Commands

### Status

```
show system update              # Current status
show system update history      # Last 20 update events
show warnings                   # Includes update warnings
```

### Manual Operations

```
update system firmware check       # Trigger immediate version check
update system firmware download    # Download now (bypass spread, window)
update system firmware apply       # Full cycle: download+verify+stage+restart
update system firmware restart     # Restart into staged version
update system firmware rollback    # Print the rollback commands; changes nothing
```

Manual commands bypass spread and maintenance window. `apply` and `download`
also bypass server-side pause.

When installing a release manually with `ze install release <tarball>`, the
launcher prints the command to validate your configuration with the new release
before restarting:

```
To validate your configuration before restarting:
  ZE_VERSION=<release> ze config validate --local <config-file>
```

Passing `--local` tells the new release to validate with its own schema and
local external-plugin declare mode instead of forwarding the check to the
running daemon over SSH.
<!-- source: internal/core/installlayout/launcher.sh -- handle_install_release -->
<!-- source: internal/component/config/cli/validate_route.go -- judgeConfigWithLocal -->

## Rollback

Versioned installs keep previous releases intact under `<prefix>/lib/ze/<release>/`
and never create a `.prev` backup file. A running daemon cannot remove the version
directory it runs from, so `update system firmware rollback` refuses and prints
the three rollback commands:

```
sudo systemctl stop ze.service
ze uninstall version <running-release>
sudo systemctl start ze.service
```

Once the bad release directory is removed, starting `ze.service` runs the prefix
launcher, which selects the next-latest installed release automatically.

To prevent further devices from updating to a bad release, pause the server:

```
touch /path/to/update-paused    # on the update server
```

## Fleet Deployment

### Spread

Spread prevents all devices from downloading simultaneously. Each device computes
a deterministic delay from its identity (machine-id or hostname) and the target
version string. The delay is stable across restarts (as long as the identity source
is stable).

Default: 3600 seconds (1 hour). A fleet of 100 devices distributes downloads
over approximately 1 hour.

### Maintenance Windows

The maintenance window gates only binary replacement (the rename step). Download
and verification proceed at any time. This ensures the binary is ready the moment
the window opens.

Windows crossing midnight are valid: `start 22:00` / `end 06:00`.

### Sequential Upgrades

If the server sets `minimum-version` in the manifest, devices running a version
older than the minimum are blocked from updating. They report:

> upgrade to [version] requires intermediate version [minimum-version] first

The operator must update those devices to the intermediate version before they
can reach the target release.

## Troubleshooting

| Symptom | Check |
|---------|-------|
| "not configured" | No `url` in `update-check` config |
| "source-address" / `doctor-service-not-started` | `update-check` with `url` requires explicit `source-address` (`auto` or an IP address matching the URL's family); set `set system update-check source-address auto` |
| "sent no signature" | Server manifest lacks `statement` or `signature`; sign with `ze appliance sign binary <path> version <v>` |
| "which this router does not trust" | Signing key fingerprint is not in `trusted-key`; add it with `set system update-check trusted-key "<key line>"` |
| "no update key is trusted" | No `trusted-key` is configured, and current builds contain no release key; configure `set system update-check trusted-key "<key line>"` |
| "not newer than the running" | Signed release is equal to or older than the running version; use `update system firmware rollback` for the three-step rollback procedure |
| "waiting for spread" | Spread delay not elapsed; wait or use `update system firmware download` |
| "waiting for maintenance window" | Outside configured window; wait or use `update system firmware apply` |
| "paused by server" | Server manifest has `paused: true`; remove pause file, send SIGUSR1, or run `update serve pause` on a daemon's server |
| "checksum mismatch" | Downloaded archive or held temp file does not match the signed SHA-256 digest; re-sign the archive and restart `ze update serve` |
| "insufficient disk space" | Need 2x archive size free on the Ze home filesystem |
| "Ze home ... is not writable" | `<prefix>/lib/ze` is root-owned or read-only; run `sudo ze install systemd` (or `sudo chown -R ze:ze <prefix>/lib/ze`) and verify with `ze doctor` |
| "disallowed member / link / special file / setuid / setgid" | Release archive failed safety validation before staging; verify and re-sign the archive on the update server |
| "update to ... blocked: the new release refused" (`failed-config-incompatible` / `doctor-update-config-incompatible`) | The staged release rejected the active configuration before rename; inspect `show system update history` and `ze show doctor`, fix the reported line (or run `ze config migrate`), then retry `update system firmware apply` |
| "staging directory and Ze home are on different filesystems" | Staging directories and release directories must live on the same filesystem for atomic rename |
| "upgrade requires intermediate version" | Running version too old for direct upgrade; update to the intermediate version first |
| "in-place firmware rollback is not supported" | Run the three commands printed by the refusal: `sudo systemctl stop ze.service`, `ze uninstall version <release>`, `sudo systemctl start ze.service` |
| "redirects to ..., and Ze did not follow it" | The server redirected the manifest or the binary to another host or to `http`. Follow the error's `fix:` line: it sets `url` to the final manifest location, or asks the server to publish the binary's location as `download-url`, or to answer over `https` with no redirect |

History (`show system update history`) shows the result of each update attempt,
including failures with their reason. History survives restarts.


## Related tasks

- [Check before startup](https://ze-software.net/release/master/guides/system-readiness/#offline-ze-doctor) — Run the offline checks with ze doctor.
- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/) — Follow the recovery order for the running system.


## Feature overview

- [Self-Update](https://ze-software.net/release/master/features/#feature-self-update) — Update a deployed Ze binary and check the router after the change.


## Implementation evidence

- [Self-Update](https://ze-software.net/release/master/reference/feature-status/#feature-self-update) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
