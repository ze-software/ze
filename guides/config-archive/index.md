# Config Archive

Ze archives configuration files to local or remote destinations. Archives can be triggered manually from the CLI, automatically on every editor commit, or on a schedule.
<!-- source: internal/component/config/archive/archive.go -- archive core logic -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system and archive YANG schema -->

## Configuration

Archive destinations are named blocks under `system { archive { } }`. Each block defines one destination with its own trigger, filename format, and timeout.

```
system {
    host router1;
    domain dc1.example.com;

    archive local-backup {
        location file:///var/backups/ze;
        trigger commit;
    }

    archive offsite {
        location https://archive.example.com/configs;
        trigger daily;
        on-change true;
        timeout 10s;
        filename "{host}-{date}-{time}";
    }
}
```
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- archive list definition -->

### Fields

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `location` | string | (required) | Destination URL |
| `trigger` | enum | `manual` | When to archive: `commit`, `manual`, `daily`, `hourly` |
| `filename` | string | `{name}-{host}-{date}-{time}` | Filename format with token substitution |
| `timeout` | duration | `30s` | HTTP upload timeout, a positive Go duration such as `30s` or `2m` |
| `on-change` | boolean | `false` | Time-based triggers only: skip if config is unchanged since last archive |

### Location Schemes

| Scheme | Behavior |
|--------|----------|
| `file:///path` | Writes to local filesystem. Creates parent directories if needed. Files written with `0600` permissions. |
| `http://host/path` | HTTP POST with `text/plain` content type. Filename sent in `X-Archive-Filename` header. |
| `https://host/path` | Same as HTTP with TLS. |

Use absolute paths for `file://` locations. `file://./relative` does not work correctly in Go's URL parser.
<!-- source: internal/component/config/archive/archive.go -- ToFile, ToHTTP -->

An HTTP or HTTPS upload follows no redirect, to the same host included. The
upload carries the whole config with its reversible `$9$` secrets, so it goes
only to the location the config names, never to one a server answers with.
When the server answers a 3xx with a `Location`, the upload fails with an error
that names the status and that `Location` (any password redacted), and ends
with the command that configures it:

```
archive offsite: the archive server at https://archive.example.com/configs answered HTTP 308, a redirect to https://backup.example.com/configs, and Ze did not follow it
the upload carries the whole config with its reversible $9$ secrets, so Ze sends it only to the location you configured, never to one a server names
fix: set system archive offsite location https://backup.example.com/configs
```

Run that command only when you trust the server the redirect names. `ze doctor`
probes each HTTP or HTTPS location the same way and reports one that redirects
as `doctor-archive-redirected`, with the same fix.
<!-- source: internal/component/config/archive/archive.go -- archiveClient, redirectOf, uploadRedirect.refusal -->
<!-- source: internal/component/config/archive/doctor.go -- probeArchiveDestination, checkArchiveDestinations -->

### Validation

`ze config validate` and every commit check each archive entry, so an entry
the uploader cannot use never reaches the running config:

| Value | Refused when | Example refusal |
|-------|--------------|-----------------|
| `location` | Its scheme is not `file`, `http` or `https`, or it has no scheme | `archive location "ftp://h/" uses scheme "ftp", which Ze cannot upload to` |
| `timeout` | It is not a Go duration, or it is not above zero | `archive timeout "5 minutes" is not a Go duration; write a number and a unit, such as 30s or 2m` |

Each refusal names the entry and ends with the accepted forms. A refused
location never echoes the password of a URL with credentials in it. An entry
with no `timeout` uses `30s`; an invalid `timeout` is refused rather than
replaced by `30s`.
<!-- source: internal/component/config/validators_archive.go -- ValidateArchiveLocation, ParseArchiveTimeout -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- ze:validate archive-location, archive-timeout -->

### Triggers

| Trigger | When it fires | Fires on boot | Respects `on-change` |
|---------|---------------|---------------|----------------------|
| `commit` | After every editor commit | No | No (always archives) |
| `manual` | `ze config archive <name>` CLI command | No | No |
| `daily` | Every 24 hours from daemon start | Yes | Yes |
| `hourly` | Every hour from daemon start | Yes | Yes |

Time-based triggers (`daily`, `hourly`) always fire once on daemon boot regardless of `on-change`, establishing a baseline. Subsequent ticks respect the `on-change` flag.
<!-- source: internal/component/config/archive/archive.go -- TriggerCommit, TriggerManual, TriggerDaily, TriggerHourly -->

Shutdown and reload cancel future scheduled runs, then wait for the current
configuration read or archive to finish before releasing or replacing its
store. An upload already running retains its configured archive timeout.
<!-- source: cmd/ze/hub/main_system.go -- archiveSchedulerRun.stop, startArchiveScheduler, stopArchiveScheduler -->
<!-- source: internal/component/config/archive/scheduler.go -- Scheduler.Run -->

A scheduled archive has no command to answer, so its failure is reported in two
places: a warning in the log, and an error event in `ze show errors` that the
recent-events row of `ze show doctor` also lists. Both carry the code
`doctor-archive-scheduled-failed`, the archive block (or `config` when the
config file could not be read), the error, and the command that fixes it:
`ze config validate <file>` for a config that could not be read or parsed, and
`ze config archive <name>` for a copy that could not be written or old copies
that could not be removed. The next scheduled run tries again.
<!-- source: internal/component/config/archive/scheduler.go -- reportScheduled, readFailure, archiveFix -->
<!-- source: internal/component/config/archive/register.go -- init -->

### Filename Tokens

| Token | Value | Example |
|-------|-------|---------|
| `{name}` | Config file basename without extension | `router` |
| `{host}` | `system.host` value | `router1` |
| `{domain}` | `system.domain` value | `dc1.example.com` |
| `{date}` | Date as `YYYYMMDD` | `20260329` |
| `{time}` | Time as `HHMMSS` | `143045` |
| `{archive}` | Archive block name | `local-backup` |

The `.conf` extension is always appended. With the default format `{name}-{host}-{date}-{time}`, a file named `router.conf` on host `router1` produces `router-router1-20260329-143045.conf`.
<!-- source: internal/component/config/archive/archive.go -- FormatFilename, DefaultFilenameFormat -->

## System Identity

The `system` block provides hostname and domain values used in archive filenames and elsewhere.

```
system {
    host router1;
    domain dc1.example.com;
}
```

Both `host` and `domain` support `$ENV` variable expansion. If the value starts with `$`, the remainder is looked up as an OS environment variable:

```
system {
    host $HOSTNAME;
    domain $DOMAIN;
}
```

If the environment variable is empty or unset, the literal string is kept (e.g., `$HOSTNAME` stays as-is). When `host` is not configured, it defaults to the machine's host name (`os.Hostname()`), or `unknown` when that cannot be read.
<!-- source: internal/component/config/system/system.go -- ExpandEnvValue, ExtractSystemConfig -->

## CLI Usage

Archive a configuration to a named destination:

```bash
ze config archive <name> <config-file>
```

The `<name>` must match a named block under `system { archive { } }` in the config file. The command parses the config, extracts the named block's settings, and uploads.

```bash
ze config archive local-backup router.conf
ze config archive offsite router.conf
```

Reading from stdin is supported with `-` as the config file:

```bash
cat router.conf | ze config archive local-backup -
```

If the named block does not exist, the command prints the available archive names and exits with code 1.
<!-- source: internal/component/config/cli/cmd_archive.go -- cmdArchiveImpl -->

### Exit Codes

| Code | Meaning |
|------|---------|
| 0 | Archive succeeded |
| 1 | Error (missing arguments, block not found, parse failure, upload failure) |
<!-- source: internal/component/config/cli/cmd_archive.go -- exitOK, exitError -->

## Editor Integration

When the editor starts, it reads archive blocks from the config. Blocks with `trigger commit` are wired into the editor's commit path. After every successful `commit`, the editor archives the current config content to all `trigger commit` destinations.

Archive errors during commit are non-fatal. The commit succeeds and the editor reports the number of archive failures in the status line. Other trigger types (`manual`, `daily`, `hourly`) are not fired by the editor.
<!-- source: internal/component/config/cli/cmd_edit.go -- Wire archive notifier -->
<!-- source: internal/component/cli/model_commands.go -- cmdCommit archive dispatch -->

Archive locations are read from the config at editor startup. Adding an `archive` block during an editing session requires restarting the editor for it to take effect.

## Fan-Out Behavior

All configured destinations are attempted regardless of individual failures. Errors are collected per destination. A failure uploading to one location does not prevent archiving to other locations.
<!-- source: internal/component/config/archive/archive.go -- NewNotifier -->

## Pruning Old Archives

`commit-revisions` caps the number of archive files a `file://` location keeps.
It is a `system` leaf, so one value applies to every archive block.

```
system {
    host router1;
    commit-revisions 20;
    archive local {
        location file:///var/backups/ze;
        trigger commit;
    }
}
```
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- leaf commit-revisions -->

| Rule | Detail |
|------|--------|
| Range | 0 to 1000. The default is 0, which keeps every file |
| When | After each successful write by an archive block: an editor commit, `ze config archive <name>`, and each `daily` or `hourly` archive, the boot archive included |
| What counts | The files in the block's `file://` directory whose whole name matches the block's filename format plus `.conf`: `{date}` as 8 digits, `{time}` as 6 digits, every other token as its value. Subdirectories and files of another name are not counted. A copy lands in a subdirectory, and is never counted, when the format or a token value holds `/` |
| What goes | The files with the oldest modification time, until the count is down to the cap. Files with the same time go in name order |
| Failure | A filename format, host, domain, block name or config file name that is not valid UTF-8, a directory that cannot be read, and a file that cannot be removed are each reported: as an error of the archive block for an editor commit and `ze config archive <name>`, and, for a scheduled archive, as a warning in the log and an event in `ze show errors`, both under `doctor-archive-scheduled-failed`. The copy just written stays |
| HTTP | An `http://` or `https://` location is never pruned. The receiving server decides what to keep |
<!-- source: internal/component/config/archive/archive.go -- NewNotifier, pruneAfterWrite, ArchiveMatcher, PruneFileArchives -->
<!-- source: internal/component/config/archive/scheduler.go -- Scheduler boot archive and fireByTrigger -->

Two blocks that write to the same directory with the same filename format share
one count. Put `{archive}` in the format to give each block its own count.
<!-- source: internal/component/config/archive/archive.go -- FormatFilename, DefaultFilenameFormat -->

A format that starts with `{date}` or `{time}` is matched the same way, so a
`.conf` file whose name differs from the format is never counted or removed. A
file you name in the same shape, such as `20260101.conf` beside the format
`{date}`, counts as one of the block's copies and can be removed.
<!-- source: internal/component/config/archive/archive.go -- ArchiveMatcher -->

## Change Detection

For time-based triggers with `on-change true`, ze tracks config changes using SHA-256 hashes in memory. Each named archive block has its own hash. The first check after daemon start always reports "changed" (no baseline yet), so the boot archive fires unconditionally. Subsequent checks compare the current config hash against the last archived hash and skip the archive if unchanged.

The tracker resets on daemon restart since hashes are in-memory only.
<!-- source: internal/component/config/archive/archive.go -- ChangeTracker, HasChanged -->

## Examples

### Local backup on every commit

```
system {
    host $HOSTNAME;
    archive local {
        location file:///var/backups/ze;
        trigger commit;
    }
}
```

Every editor `commit` writes a timestamped copy to `/var/backups/ze/`.

### Daily offsite with change detection

```
system {
    host router1;
    domain dc1.example.com;
    archive offsite {
        location https://archive.example.com/upload;
        trigger daily;
        on-change true;
        timeout 10s;
        filename "{host}-{domain}-{date}";
    }
}
```

On daemon boot, archives immediately. Every 24 hours, archives again only if the config has changed. Filename: `router1-dc1.example.com-20260329.conf`.

### Multiple destinations

```
system {
    host edge-01;
    archive local {
        location file:///var/backups/ze;
        trigger commit;
    }
    archive central {
        location https://hub.example.com/configs;
        trigger hourly;
        on-change true;
    }
}
```

Local backup on every commit. Central server receives a copy hourly (skipped if unchanged). Manual archive to either destination via `ze config archive local edge-01.conf` or `ze config archive central edge-01.conf`.

### HTTP receiver

The HTTP endpoint receives a POST with:

| Header | Value |
|--------|-------|
| `Content-Type` | `text/plain` |
| `X-Archive-Filename` | Generated filename (e.g., `edge-01-router1-20260329-143045.conf`) |

The body is the raw config file content. Any HTTP 2xx response is treated as success. A 3xx redirect is a failure, never followed (see "Location Schemes"), so the receiver answers at the URL the archive block names.

## Facts

What the libraries and the other implementations the archive design rests on
do, read at the versions named.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Go's HTTP client sends the userinfo of a request URL as HTTP Basic authentication: when `req.URL.User` is set and the request has no `Authorization` header, `send` sets `Authorization: Basic` from the URL's username and password. An archive `location` with userinfo therefore puts its credentials on the wire as a Basic header, and a header set with `Request.SetBasicAuth` takes precedence over the URL. | Go 1.27.4 (the `go` directive of `go.mod`) `src/net/http/client.go` `send` and `basicAuth` | verified: read the `req.URL.User` branch of `send` and `basicAuth` in the go1.27.4 toolchain source | 2026-11-29 |
| VyOS T6304 (vyos-1x commit `575f265da`, 2026-09-25) replaces the free-form `commit-archive location <url>` with a named location per destination that selects one protocol, and nests the credentials in an `authentication` node under it, with `username` and `password` leaves as its children: they are not flat leaves of the location. The commit verify requires `username` whenever `authentication` is present, except for `ftp` and `ftps`, and leaves `password` optional. Its `username` constraint is `[[:ascii:]]{1,128}`, which refuses no colon and no control character. | vyos-1x `575f265da` `interface-definitions/include/config-management/remote-auth.xml.i`, `interface-definitions/include/generic-username.xml.i`, `src/conf_mode/system_config-management.py` | verified: read the three files at `575f265da` | 2026-11-29 |
| From Go 1.27, `crypto/x509` on macOS honours `SSL_CERT_FILE` and `SSL_CERT_DIR`: when either is set, `loadSystemRoots` loads the roots from disk and the platform verifier is not used, unless `GODEBUG=x509sslcertoverrideplatform=0` restores the old behavior. Before Go 1.27 macOS ignored both variables. Ze's `go.mod` declares `go 1.27.4` and sets no `godebug`, so a test CA named by `SSL_CERT_FILE` is trusted on macOS as on Linux. | Go 1.27.4 `src/crypto/x509/root.go` `loadSystemRoots`, `src/crypto/x509/cert_pool.go` `SystemCertPool` doc comment ("This changed in Go 1.27"), `src/crypto/x509/root_darwin.go` | verified: read `loadSystemRoots` and the `SystemCertPool` comment in the go1.27.4 toolchain source; not run on a macOS host | 2026-11-29 |
