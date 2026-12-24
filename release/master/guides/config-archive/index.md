# Config Archive

Ze archives configuration files to local or remote destinations. Archives can be triggered manually from the CLI, automatically on every editor commit, or on a schedule.
<!-- source: internal/component/config/archive/archive.go -- archive core logic -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system and archive YANG schema -->

## Configuration

Under `system`, define one `archive <name>` block per destination. Each destination has its own trigger, filename format and timeout.

```ze
system {
    host router1;
    domain dc1.example.com;

    archive local-backup {
        location file:///var/backups/ze;
        trigger commit;
    }

    archive offsite {
        location https://archive.example.com/configs;
        source-address auto;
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
| `location` | string | (required) | Destination URL (`file://`, `https://`, or loopback `http://`; credentials are never placed in the URL) |
| `source-address` | `auto` or IP address | (required for HTTP(S)) | Outbound source address for `http://` and `https://` uploads. Not needed for `file://` destinations |
| `username` | string | (none) | Optional HTTP Basic username (1..255 characters; no colon or control characters, RFC 7617 Section 2). Stored, shown, and archived in clear; put a single secret in `password` instead. Ignored on `file://` destinations |
| `password` | string (`ze:sensitive`) | (none) | Optional HTTP Basic password or secret (1..4096 characters; no control characters, RFC 7617 Section 2; colons allowed). Stored `$9$`-encoded on disk, in `ze config fmt`, gNMI Get, and archived copies; masked as `/* SECRET-DATA */` in `ze config show`, `show config running`, and the web UI. Ignored on `file://` destinations |
| `trigger` | enum | `manual` | When to archive: `commit`, `manual`, `daily`, `hourly` |
| `filename` | string | `{name}-{host}-{date}-{time}` | Filename format with token substitution |
| `timeout` | duration | `30s` | HTTP upload timeout, a positive Go duration such as `30s` or `2m` |
| `on-change` | boolean | `false` | Time-based triggers only: skip if config is unchanged since last archive |

### Location Schemes

| Scheme | Behavior |
|--------|----------|
| `file:///path` | Writes to local filesystem atomically. Creates parent directories if needed. Files written with `0600` permissions. |
| `https://host/path` | HTTPS POST with `text/plain` content type. Filename sent in `X-Archive-Filename` header. Required for all remote HTTP archive servers. |
| `http://127.0.0.1/path` | Plain HTTP POST accepted only for loopback hosts (`127.0.0.1`, `::1`, or `localhost`, with or without a port). Remote plain HTTP uploads are refused. |

Use absolute paths for `file://` locations. `file://./relative` does not work correctly in Go's URL parser. Never put credentials in `location` (`user:pass@` or `secret@` userinfo is refused); configure the `username` and `password` leaves instead.
<!-- source: internal/component/config/archive/archive.go -- ToFile, ToHTTP -->

An HTTP or HTTPS upload follows no redirect, to the same host included. The
upload carries the whole config with its reversible `$9$` secrets, so it goes
only to the location the config names, never to one a server answers with.
When the server answers a 3xx with a `Location`, the upload fails with an error
that names the status and that `Location` (any userinfo redacted), and ends
with the command that configures it:

```
archive offsite: the archive server at https://archive.example.com/configs answered HTTP 308, a redirect to https://backup.example.com/configs, and Ze did not follow it
the upload carries the whole config with its reversible $9$ secrets, so Ze sends it only to the location you configured, never to one a server names
fix: set system archive offsite location https://backup.example.com/configs
```

Run that command only when you trust the server the redirect names. `ze doctor`
probes each valid HTTP or HTTPS location the same way (sending unauthenticated
`HEAD` requests) and reports one that redirects as `doctor-archive-redirected`,
with the same fix. Invalid archive entries are reported individually as
`doctor-archive-invalid` without probing them, and HTTP(S) archive entries
missing or using an unusable `source-address` are skipped without probing and
reported under `doctor-service-not-started`, while valid sibling destinations
continue to be probed.
<!-- source: internal/component/config/archive/archive.go -- archiveClient, redirectOf, uploadRedirect.refusal -->
<!-- source: internal/component/config/archive/doctor.go -- probeArchiveDestination, checkArchiveDestinations -->

### Validation

`ze config validate`, editor commit, and reload check every archive entry
strictly, so an entry the uploader cannot use safely never enters a newly
committed configuration:

| Value | Refused when | Example refusal |
|-------|--------------|-----------------|
| `location` | Its scheme is not `file`, `https` or `http`, or it has no scheme; an `https://` or `http://` URL has no host; the URL carries any userinfo (`user:pass@`, `:pass@`, `user:@`, `secret@`, or empty `@`); or an `http://` URL targets any host outside loopback (`127.0.0.1`, `::1`, `localhost`) | `archive location "https://<redacted>@archive.example.com/configs" carries a username and a password in the URL` / `archive location "http://archive.example.com/configs" uploads to archive.example.com over plain http` |
| `username` | Length is outside `1..255`, or it holds a colon (`:`) or a control character (`%x00-1F`, `%x7F`, or C1 `U+0080-U+009F`, RFC 7617 Section 2) | `archive username "backup:ops" holds a colon` / `archive username "back\tup" holds the control character U+0009` |
| `password` | Length is outside `1..4096`, or it holds a control character (`%x00-1F`, `%x7F`, or C1 `U+0080-U+009F`, RFC 7617 Section 2); colons are allowed | `archive password holds a control character` (never echoes the password, its length, or character position) |
| `timeout` | It is not a Go duration, or it is not above zero | `archive timeout "5 minutes" is not a Go duration; write a number and a unit, such as 30s or 2m` |

Each refusal names the entry and ends with the exact fix or accepted forms. A
refused `location` redacts all userinfo (including bare secrets), and a refused
`password` never prints the password value. An entry with no `timeout` uses
`30s`; an invalid `timeout` is refused rather than replaced by `30s`.

At daemon startup (`ze start`), `system/archive[*]` is registered as a
start-time service block so an invalid legacy archive entry (for example, a
remote plain `http://` or userinfo `location` already on disk before an
upgrade) never blocks boot or networking. Ze isolates that entry individually
under `doctor-service-not-started`, reports its name and fix in the log and
`ze doctor`, keeps healthy sibling archive destinations running against the
accepted running configuration (with the excluded block omitted and named in
diagnostics), and leaves the original file or stored input untouched for repair.
`ze config validate`, commit, and reload still refuse the invalid entry until
corrected.
<!-- source: internal/component/config/validators_archive.go -- ValidateArchiveLocation, ArchiveUsernameValidator, ArchivePasswordValidator, ParseArchiveTimeout -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- ze:validate archive-location, archive-username, archive-password, archive-timeout -->
<!-- source: internal/component/config/archive/register.go -- init -->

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
<!-- source: cmd/ze/hub/main_system.go -- archiveGeneration.stop, startArchiveGeneration, startArchiveScheduler, stopArchiveScheduler -->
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

```ze
system {
    host router1;
    domain dc1.example.com;
}
```

Both `host` and `domain` support `$ENV` variable expansion. If the value starts with `$`, the remainder is looked up as an OS environment variable:

```ze
system {
    host $HOSTNAME;
    domain $DOMAIN;
}
```

If the environment variable is empty or unset, the literal string is kept (e.g., `$HOSTNAME` stays as-is). When `host` is not configured, it defaults to the machine's host name (`os.Hostname()`), or `unknown` when that cannot be read.
<!-- source: internal/component/config/system/system.go -- ExpandEnvValue, ExtractSystemConfig -->

## CLI Usage

Trigger a manual archive on the running daemon by destination name:

```bash
ze config archive <name>
```

Use the name of an `archive` block in the daemon's active `system`
configuration, such as `local-backup` in the example above. The CLI sends `request config archive <name>` to
the running daemon over SSH; the daemon selects the backup source itself:

- **Stored configuration start:** reads the active stored configuration version.
- **Explicit-file start (`ze -f <file>`):** reads that selected file.
- **Upgrade boot with an excluded archive block:** archives the immutable
  accepted running configuration snapshot (omitting the excluded block) and
  reports the omitted archive block name in the command answer. A subsequent
  clean reload returns archiving to the daemon's selected source.
- **Stdin start (`-`):** refused, because a stdin start has no rereadable
  source.

```bash
ze config archive local-backup
ze config archive offsite
```

The command takes the destination name alone. A config file named after it is
refused before the daemon is asked, exit code 2, because the daemon archives
the source it selected above and would ignore the file.
<!-- source: internal/component/config/cli/cmd_archive.go -- cmdArchiveImpl -->

If the named block does not exist, the command prints the available valid
archive names and exits with a non-zero status. If the named block is invalid or
was excluded at startup, the command reports its redacted validation error.
<!-- source: internal/component/config/cli/cmd_archive.go -- cmdArchiveImpl -->
<!-- source: internal/component/config/archive/cmd/archive.go -- handleArchiveTrigger, GenerationSnapshot, triggerExcludedGeneration, triggerLiveGeneration, stdinNoSourceError -->

### Exit Codes

| Code | Meaning |
|------|---------|
| 0 | Archive succeeded |
| 2 | Error (missing arguments, daemon unreachable, block not found or invalid, unavailable source, upload failure) |
<!-- source: internal/component/config/cli/main.go -- exitOK, exitError -->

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

```ze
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

For time-based triggers with `on-change true`, ze tracks config changes using SHA-256 hashes in memory. Each named archive block has its own hash. The first check after daemon start always reports "changed" (no baseline yet), so the boot archive fires unconditionally. Subsequent checks compare the current config hash against the last successfully archived hash and skip the archive if unchanged; a failed delivery does not update the baseline so the next run retries.

The tracker resets on daemon restart since hashes are in-memory only.
<!-- source: internal/component/config/archive/archive.go -- ChangeTracker, IsChanged, Record, HasChanged -->

## Examples

### Local backup on every commit

```ze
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

```ze
system {
    host router1;
    domain dc1.example.com;
    archive offsite {
        location https://archive.example.com/upload;
        source-address auto;
        trigger daily;
        on-change true;
        timeout 10s;
        filename "{host}-{domain}-{date}";
    }
}
```

On daemon boot, archives immediately. Every 24 hours, archives again only if the config has changed. Filename: `router1-dc1.example.com-20260329.conf`.

### Authenticated HTTPS archive

```ze
system {
    host router1;
    archive offsite {
        location "https://archive.example.com/configs";
        source-address auto;
        username "backup";
        password "s3cret";
        trigger commit;
    }
}
```

`ze config show`, `show config running`, and the web UI mask `password` as
`/* SECRET-DATA */` while showing `username` in clear. `ze config fmt`,
gNMI Get, and every archived copy encode `password` in
`$9$` form so plaintext passwords are never written to disk or sent in archive
bodies. When uploading to `https://archive.example.com/configs`, Ze sends the
decoded credentials in the `Authorization: Basic` header without following any
redirect.

### Multiple destinations

```ze
system {
    host edge-01;
    archive local {
        location file:///var/backups/ze;
        trigger commit;
    }
    archive central {
        location https://hub.example.com/configs;
        source-address auto;
        trigger hourly;
        on-change true;
    }
}
```

Local backup on every commit. Central server receives a copy hourly (skipped if unchanged). Manual archive to either destination via `ze config archive local` or `ze config archive central`.

### HTTP receiver

The HTTP endpoint receives a POST with:

| Header | Value |
|--------|-------|
| `Content-Type` | `text/plain` |
| `X-Archive-Filename` | Generated filename (e.g., `edge-01-router1-20260329-143045.conf`) |
| `Authorization` | `Basic <base64(username:password)>` when `username` or `password` is set; omitted when both are absent |

The body is a restorable, secret-aware serialization of the configuration in its
source format (hierarchical, `set`, or `set` with metadata), preserving comments
and session metadata while encoding every `ze:sensitive` leaf in `$9$` form.
When a source file contains a plaintext password, the delivered bytes therefore
differ from the raw file because Ze encodes the secret before writing local
`file://` copies, uploading over HTTP(S), or emitting `config:archive` bus
events; all three receive the exact same restorable payload. If Ze started with
an excluded invalid archive block, every healthy destination receives the
accepted running configuration with that excluded block omitted.

Any HTTP 2xx response is treated as success. A 3xx redirect is a failure, never
followed (see "Location Schemes"), so neither the config body nor the
`Authorization` header ever leaves the configured URL.
<!-- source: internal/component/config/archive/archive.go -- PrepareContent, PrepareTreeContent, ToHTTP -->

## Facts

What the libraries and the other implementations the archive design rests on
do, read at the versions named.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Go's HTTP client sends the userinfo of a request URL as HTTP Basic authentication: when `req.URL.User` is set and the request has no `Authorization` header, `send` sets `Authorization: Basic` from the URL's username and password. An archive `location` with userinfo therefore puts its credentials on the wire as a Basic header, and a header set with `Request.SetBasicAuth` takes precedence over the URL. | Go 1.27.4 (the `go` directive of `go.mod`) `src/net/http/client.go` `send` and `basicAuth` | verified: read the `req.URL.User` branch of `send` and `basicAuth` in the go1.27.4 toolchain source | 2026-11-29 |
| VyOS T6304 (vyos-1x commit `575f265da`, 2026-09-25) replaces the free-form `commit-archive location <url>` with a named location per destination that selects one protocol, and nests the credentials in an `authentication` node under it, with `username` and `password` leaves as its children: they are not flat leaves of the location. The commit verify requires `username` whenever `authentication` is present, except for `ftp` and `ftps`, and leaves `password` optional. Its `username` constraint is `[[:ascii:]]{1,128}`, which refuses no colon and no control character. | vyos-1x `575f265da` `interface-definitions/include/config-management/remote-auth.xml.i`, `interface-definitions/include/generic-username.xml.i`, `src/conf_mode/system_config-management.py` | verified: read the three files at `575f265da` | 2026-11-29 |
| From Go 1.27, `crypto/x509` on macOS honours `SSL_CERT_FILE` and `SSL_CERT_DIR`: when either is set, `loadSystemRoots` loads the roots from disk and the platform verifier is not used, unless `GODEBUG=x509sslcertoverrideplatform=0` restores the old behavior. Before Go 1.27 macOS ignored both variables. Ze's `go.mod` declares `go 1.27.4` and sets no `godebug`, so a test CA named by `SSL_CERT_FILE` is trusted on macOS as on Linux. | Go 1.27.4 `src/crypto/x509/root.go` `loadSystemRoots`, `src/crypto/x509/cert_pool.go` `SystemCertPool` doc comment ("This changed in Go 1.27"), `src/crypto/x509/root_darwin.go` | verified: read `loadSystemRoots` and the `SystemCertPool` comment in the go1.27.4 toolchain source; not run on a macOS host | 2026-11-29 |


## Related tasks

- [Roll back a change](https://ze-software.net/release/master/guides/config-editor/#rollback) — Return to a previous configuration.
- [Back up the store](https://ze-software.net/release/master/guides/operations/#offline-data-access) — Choose a configuration restore or a full recovery.
- [Plan a recovery](https://ze-software.net/release/master/guides/lifecycle/) — Follow the recovery order for the running system.


## Feature overview

- [Configuration Archives](https://ze-software.net/release/master/features/#feature-archive) — Keep a history of committed configurations outside the live store.


## Implementation evidence

- [Archive Pruning](https://ze-software.net/release/master/reference/feature-status/#feature-archive-pruning) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
