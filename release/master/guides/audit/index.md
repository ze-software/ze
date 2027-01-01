# Audit Trail

Ze keeps a local structured audit log for operator actions that change state or fail authentication. The log is append-only from the user's point of view: there is a query command, but no command to delete or truncate records.

## What Is Recorded

| Action | Surfaces |
|--------|----------|
| `config-commit` | SSH/CLI config editor, web config editor, REST config sessions, gRPC config sessions, gNMI Set (audited under the authenticated caller's username in `auth-mode user`, or `api` in `auth-mode secret`, never a hardcoded `"gnmi"` actor) |
| `config-discard` | SSH/CLI config editor, web config editor (the Discard button, the web terminal and the CLI bar, `discard <path>` included), REST config sessions, gRPC config sessions. A `rollback` in the SSH editor or the web terminal also writes one |
| `config-download` | web `GET /config/download` |
| `config-upload` | web `POST /config/upload`, once the uploaded config is applied |
| `daemon-reload` | SIGHUP, and `request reload` through the daemon on any surface |
| `data-key-change` | `delete data key` and `update data key` through the daemon on any surface, which `ze data rm` and `ze data write` also send while ze runs |
| `data-config-import` | `update data config` through the daemon on any surface, which `ze data import` also sends while ze runs. The detail holds the name and the placeholder in place of the content |
| `pki-private-key-export` | `show pki certificate bundle pem confirm \| limit name <name>` through the daemon on any surface. Records `success`, `denied` (authorization refusal or missing `confirm`), and `error` outcomes with redacted command detail and zero private-key bytes |
| `session-start`, `session-end` | An interactive session a command opens through the daemon. The start record holds the session's details. The end record holds the exit status or signal, the duration, the byte counts and the reason it ended. Neither holds what was typed or shown |
| `auth-fail` | SSH, web, REST, gRPC, gNMI (`gnmi`), looking glass (`looking-glass`), MCP. Records the attempted username for named-user logins and an empty actor for shared-secret refusals; password and secret bytes are never written to the audit log |

Each entry has `timestamp`, `actor`, `remote-addr`, `surface`, `action`, `detail`, and `outcome` fields. `detail` carries the config diff for commit and discard records when Ze has one.

The web terminal's `commit confirmed` and the CLI bar's `commit now` record
one successful `config-commit` entry after publication. The detail is the same
path-qualified, secret-masked review shown before committing. A refused commit
keeps the pending changes and records no successful commit entry.

Commit and discard records also name two changes that the review leaves out, in a list
whose order has no meaning: an entry that you moved, for example
`~ insert bgp peer edge2 before edge1`, and one that you deleted and made again as it was.
<!-- source: internal/component/cli/editor_pending_diff.go -- pendingAudit -->
<!-- test: internal/component/cli/editor_audit_row_test.go TestAuditRowNamesMoveInPlainList -->

An ordinary daemon command records an entry only when it succeeds. A refused or
failed ordinary command records nothing. Commands that register
`RequireExplicitAuthz` (such as `pki-private-key-export`) also record `denied`
when authorization or mandatory argument checks refuse the request, and `error`
when the handler refuses it. In every case, `detail` holds only the redacted
command line (never the response body), with credential values, `content`
payloads, and any private-key PEM blocks replaced by `<redacted>`.

A discard record's `detail` lists only the changes that discard dropped. When a confirmed discard (`discard force`, or the checkbox in the web editor) also took changes of other users, the record then names each of them after `also discarded, of` and lists what they lost, with secrets masked. The record of `discard session <session-id>` names that session and lists what it lost. When your file of unsaved changes cannot be read, the record of `discard all` in the SSH editor lists what you had saved, and says that the unsaved changes are not listed. `discard <path>` keeps your changes outside that path, so they are not in its record, and they appear in the commit record that later applies them. A whole discard run with nothing pending still writes a record, with an empty `detail`, on every surface, so the trail shows every discard an operator ran. A rollback record's `detail` is the rollback itself (the command in the web terminal, `rollback <backup>` in the SSH editor), a download record's is the file name, and an upload record's is `uploaded configuration`.

Before a whole web discard, Ze opens the user's saved changes to prepare its
audit detail, including after idle eviction. If that open fails, discard stops
without dropping changes or recording a successful action. For a whole web
discard, an empty detail means a successful read found no pending intent for
that user.

<!-- source: internal/core/audit/audit.go -- Entry fields and action constants -->
<!-- source: internal/component/web/handler_config_commit.go -- Discard button and commit audit recording -->
<!-- source: internal/component/web/handler_config_transfer.go -- config-download and config-upload audit recording -->
<!-- source: internal/core/audit/dropped.go -- DroppedDiff -->
<!-- source: internal/component/cli/editor_discard_question.go -- takenAudit, WithDiscardAudit -->
<!-- source: internal/component/cli/editor_pending_diff.go -- unreviewedChanges -->
<!-- source: internal/component/cli/model_commands_commit.go -- cmdDiscardSession, cmdRollback -->
<!-- source: internal/component/web/cli_terminal.go -- terminalAuditContext, terminalAuditSucceeded, executeTerminalDiscard -->
<!-- source: internal/component/web/cli_commit_audit_paths_test.go -- TestBrowserCommandCommitAudit -->
<!-- source: internal/component/web/cli.go -- HandleCLICommandWithAuthorizerAndAudit, dispatchCLICommand, discardAuditDetail -->
<!-- source: internal/component/api/rest/server.go -- REST config and auth-fail audit recording -->
<!-- source: internal/component/api/grpc/server.go -- gRPC config and auth-fail audit recording -->
<!-- source: internal/component/gnmi/auth.go -- gNMI auth-fail audit recording -->
<!-- source: internal/component/gnmi/set.go -- gNMI real-actor config-commit audit recording -->
<!-- source: internal/component/lg/auth.go -- looking-glass auth-fail audit recording -->
<!-- source: internal/component/mcp/audit.go -- MCP auth-fail audit recording -->
<!-- source: internal/component/plugin/dispatch/command.go -- recordCommandAudit, recordCommandAuditOutcome -->
<!-- source: internal/core/audit/action_pki_private_key.go -- ActionPKIPrivateKeyExport -->
<!-- source: internal/component/config/storage/cli/register_data_rpc.go -- data-key-delete AuditAction -->

## Storage

For a daemon started from a real config file, the audit log is stored next to that file in two files, readable by the user Ze runs as and by no other:

| File | Holds | Keeps |
|------|-------|-------|
| `<config-base>.audit.jsonl` | Every record except refused logins | The newest 10,000 |
| `<config-base>.audit-refused.jsonl` | Refused logins (`auth-fail`) | Up to 1,000 |

For stdin configs (`ze -`) and web-only test mode, both are kept in memory only. `show audit` answers from both, in the order of the time each record carries. If the router's clock was set back, a record written later can therefore come before an older one. When two records carry the same time, a change comes before a refused login. No setting changes how many records are kept.

A refused login is the one record a client can cause without logging in, so it has limits of its own. However many arrive, they never remove the record of who changed what.

Ze lists at most 20 refused logins a minute for each surface (SSH, the web interface, gRPC and so on), from all clients of that surface together. It counts the rest in the `detail` of the last one listed for that surface, for example `25 more refused logins on this surface in the same minute are counted here and not listed`. When the file is full, Ze drops the oldest refused login of the surface that has the most. So many refused logins on one surface never hide those on another. A username longer than 128 bytes is cut, and the cut is marked with `...`.

The count reaches the file with the next refused login that is listed, or with the first other record after its minute ends. If Ze stops before that, the refused logins listed are in the file and the count of the others is lost.

Most interfaces also limit how many logins they check. After 10 refused logins in a minute, such an interface stops checking the credentials of that client. The limit does not hold everywhere:

- SSH passwords, the web interface, gRPC, MCP and Prometheus never limit a client on the router itself (loopback). gNMI and the looking glass do.
- REST has no such limit. It listens on loopback only.
- A refused SSH public key is listed here and does not count towards the limit.
- An MCP request with no bearer token, or with a refused OAuth token, does not count.

This limit is for each interface, so a client can try the same account on each of them. Its minute starts with the first refused login and does not slide. A link-local IPv6 host has one limit for each address it uses. While no RADIUS or TACACS+ server answers, clients that share one address share the 10 logins that Ze checks at the same time.

A request with no credential is listed as a refused login in gRPC, in gNMI, and in the looking glass with `auth-mode secret`. It does not count towards the limit in any of them. See [refused-login rate limiting](../authentication/index.md#refused-login-rate-limiting).

An older Ze kept refused logins in the first file with every other record. When Ze starts with such a file, it moves them to the second one and keeps up to 1,000 of them. The second file is safely on the disk before Ze takes them out of the first, so a restart in the middle loses none and lists none twice. If a write fails, Ze starts all the same, the old refused logins stay in the first file, and Ze tries the move again with each later record it writes.

If you go back to an older Ze, it does not read the second file, so its `show audit` does not list the refused logins in it. The older Ze writes new refused logins to the first file, where they can again push out the record of a change. When this Ze starts again, it moves them to the second file.

If Ze cannot read a line of the refused logins file, it keeps every line it can read and writes a new file. It keeps the damaged file as `<config-base>.audit-refused.jsonl.damaged-<time>`, where the time is when that file was last written, and never deletes it. The file keeps its first name too until the new one takes its place, so a restart in the middle loses nothing. The log and `show errors` name the damaged file under the code `doctor-audit-record-failed`.

If Ze cannot read the refused logins file at all, for example because another user owns it, it has no line to keep, and `show audit` starts without the refused logins in it. If Ze also cannot keep that file under the second name, it leaves the file as it is and holds new refused logins in memory only, and `show doctor` reports the failure.

The first file is different: if Ze cannot read a line of it, Ze does not start, so that no record of a change is lost without notice.

The records are on the router, so an administrator who can write its files can also change them. Ze does not send audit records to another machine. Copy both files to one if you must keep them longer than these limits, or keep them out of an administrator's reach. For commands, [TACACS+ accounting](../tacacs/index.md) sends a record to the TACACS+ server as each command runs.

Each record that Ze lists rewrites its file. The first file is flushed to the
disk each time, so a power cut does not empty it or cut it short. The refused
logins file is not, so a power cut can lose or damage the last ones.

When a write fails (a full disk, a directory ze
cannot write), the action still goes ahead and the record stays in memory;
`show doctor` reports `doctor-audit-record-failed` with the file, the error,
the time and how many writes failed, whichever surface wrote. The next write
that lands rewrites the file with every record still held, and the row clears.
Each change tries both files again. A refused login that Ze lists also tries the
first file again, at most once a minute after the first try.

If the disk does not confirm a new file name, the file is in place and the row
does not appear. `show errors` names the directory under the same code, because
a power cut can then bring back an older file.

<!-- source: cmd/ze/hub/audit.go -- defaultAuditPath and openAuditLog, which publishes the log -->
<!-- source: internal/core/audit/audit.go -- retention bounds, Log.Record -->
<!-- source: internal/core/audit/refused.go -- refusedLogins.admit, refusedLogins.cut, refusedLogins.settle, refusedLoginsPath, boundActor -->
<!-- source: internal/core/audit/write_outcome.go -- WriteFailure, PublishedWriteFailure -->
<!-- source: internal/core/audit/query.go -- mergeByTime -->
<!-- source: internal/component/doctor/checks_audit.go -- checkAuditRecordFailed -->
<!-- source: internal/core/audit/store.go -- Open, recordFile.persist, recordFile.retrySpaced, syncDirectory -->
<!-- source: internal/core/audit/move.go -- splitUnmoved, releaseUnmoved, endMove -->
<!-- source: internal/core/audit/damaged.go -- keepDamaged, reportDamage -->

## Querying

Use `show audit` from the daemon CLI or `ze show audit` from the shell:

```
ze show audit
ze show audit '|' limit action config-commit
ze show audit '|' limit actor alice
ze show audit '|' limit surface web '|' first 20
ze show audit '|' limit since 2026-05-24T10:00:00Z '|' limit until 2026-05-24T11:00:00Z
```

The response is structured data with `entries` and `count`. Filters can be combined. Time filters use RFC 3339 timestamps.

<!-- source: internal/component/cmd/show/audit.go -- show audit filters -->

## Authorization Notes

Web config mutations now use the same profile authorizer as SSH, API, and MCP command dispatch. A read-only user can still open `/show/` pages, but `POST /config/set/`, add, delete, rename, commit, and discard are denied before the draft is changed.

REST, gRPC, gNMI and MCP serve only callers that logged in, reads included, on loopback too. A caller with the shared API token uses the built-in `api` identity. gNMI in `auth-mode user` enforces `show config running` on `Get`/`Subscribe` and `config edit`/`set`/`delete`/`commit` on `Set`. The looking glass is always read-only; in `auth-mode user`, every dispatched command is checked against the caller's authorization profile and returns HTTP 403 when denied (except `resolve cymru asn-name`, which degrades gracefully to bare ASNs).

<!-- source: internal/component/web/handler_config.go -- authorizeWebConfigMutation -->
<!-- source: internal/component/api/engine.go -- read-only caller enforcement -->

## Fleet Audit Trail

A Ze hub maintains a centralized, append-only fleet audit log in its live ZeFS
store. Each entry carries a monotonic sequence number (`seq`), UTC `event-time`
and `receipt-time`, `type`, `device`, `actor`, `surface`, and `outcome`.
Entries also carry optional `version` and `previous-version` hashes, safe
`diagnostic-code`, `summary`, and bounded `metadata`. Entries store version
hashes and safe metadata only. Raw configuration text and secrets never enter
the log.

### Recorded Fleet Event Types

| Event Type | When Recorded |
|------------|---------------|
| `device.connect` | A managed device completes TLS and token authentication on the hub |
| `device.disconnect` | An authenticated managed device session closes |
| `config.fetch` | The hub serves a configuration (full or diff) in answer to `config-fetch` |
| `config.push` | The hub delivers a `config-changed` notice to a connected device |
| `config.ack` | A managed device acknowledges that it applied a configuration |
| `config.reject` | A managed device refuses a configuration or reports that it holds a local edit |
| `config.held` | The hub stores a held configuration copy uploaded by a holding device |
| `divergence.adopt` | An operator adopts a device's held configuration on the running hub |
| `divergence.revert` | An operator records a revert decision for a holding device on the running hub |
| `fleet.disable` | A managed device records `request fleet disable` and delivers its receipt on reconnect |
| `fleet.enable` | A managed device records `request fleet enable` and delivers its receipt on reconnect |
| `fleet.receipt.gap` | A managed device reports that its offline receipt outbox overflowed before it reconnected |
| `command.relay` | A hub relays a command attempt to a device, or refuses a known relay command attempt before dispatch |
| `task.cancel` | An operator cancels a fleet task, one entry for each device it stopped |
| `task.retry` | An operator retries a fleet task, one entry for each device of the new task |

### Querying Fleet Audit Entries

Run `show fleet audit` on any hub command surface (CLI, SSH, REST, gRPC, MCP,
or the web command line). The command returns entries newest first and supports
these command-specific pipe operations:

| Pipe operation | Meaning |
|----------------|---------|
| `limit device <name>` | Keep only entries for one exact managed device name |
| `limit type <event-type>` | Keep only entries matching one dot-separated event type |
| `limit since <RFC3339>` | Keep only entries with `event-time` at or after this RFC 3339 instant |
| `limit until <RFC3339>` | Keep only entries with `event-time` at or before this RFC 3339 instant |
| `limit actor <name>` | Keep only entries of one exact actor: `service:managed-hub`, `device:<name>`, or the user name of an operator |
| `limit outcome <outcome>` | Keep only entries with this outcome: `success`, `error`, `holding`, `rejected`, or `denied` |
| `limit task <task-id>` | Keep only the entries of one [fleet task](../fleet-config/index.md#fleet-tasks), such as `task-12` |
| `limit cursor <cursor>` | Continue an earlier answer below its last entry |
| `first <n>` | Return at most this many entries, 1 to 1,000 |
| `count` | Return how many entries match, in place of the entries |

Examples:

```
ze show fleet audit
ze show fleet audit '|' limit device edge-01
ze show fleet audit '|' limit type config.fetch
ze show fleet audit '|' limit since 2026-11-28T00:00:00Z '|' limit until 2026-11-28T12:00:00Z
ze show fleet audit '|' limit device edge-01 '|' json compact
ze show fleet audit '|' limit outcome rejected '|' count
```

One answer holds at most 1,000 entries. `has-more` is true when older entries
match, and the answer then carries a `cursor`:

```json
{"entries":[{"seq":49212,"type":"config.ack","...":"..."}],"has-more":true,"cursor":"48213"}
```

To read the next page, repeat the command with the same filters and that cursor:

```
ze show fleet audit '|' limit device edge-01 '|' limit cursor 48213
```

Entries recorded while you read, and a restart of the hub, do not change the
pages that follow. The hub refuses a cursor newer than every
entry you may see.

Do not follow the cursor of a line that has `first` after `match` or `where`,
such as `show fleet audit | match reject | first 10`. The cursor marks the end of
the page the hub read, and the rows that `first` cut lie above it, so the next
page skips them. Narrow with `limit` keys instead: the cursor then follows the
entries you see.

`count` counts every matching entry, not only one page. Type it after the
filters. `where`, `match`, `sort` and `last` work on the entries of one page, so
a `count` after one of them counts within that page.

The log keeps a bounded number of entries (see "Retention Configuration"
below). An entry the hub has pruned is in no page and in no count.
<!-- source: internal/component/managed/cmd_audit.go -- registerAuditCommands, pageFleetAudit, countFleetAudit -->
<!-- source: internal/component/managed/hub/audit.go -- CheckCursor, FleetAuditOutcomes, FleetAuditTaskCancel, FleetAuditTaskRetry -->

### Per-Device Authorization

To read fleet audit rows, a user profile must allow both `show fleet audit` and
`show fleet device | limit name <device>` for each device the user can inspect. Ze
enforces per-device authorization before it applies pipe filters or counts. A
restricted user never sees rows for unauthorized devices or hub-wide events. An
account whose grant covers every device (whatever devices the hub holds) can
read hub-wide entries without a device name, such as refused `label` attempts
and hourly refusal count summaries. Filtering by a device the hub does not hold,
when no row matches, is refused rather than answered with an empty list, and the
refusal lists up to 16 of the devices the hub holds that the user may read. A denied device gets the same
refusal as an unknown one. `ze show fleet audit edge-01` is the short form of
`ze show fleet audit '|' limit device edge-01`.

An actor is judged the same way. When no row matches and no entry the user may
see names the actor, the command is refused and lists up to 16 of the actors
those entries name. An actor who appears only on denied devices gets the same
refusal as an unknown one. An actor who did something, but nothing the other
filters select, answers an empty list.
<!-- source: internal/component/managed/cmd_audit.go -- handleFleetAudit, unheldAuditActorRefusal -->
<!-- source: internal/component/managed/cmd_devices.go -- unheldDeviceRefusal, unknownDeviceRefusal -->

### Command Relay Audit Entries

Every `command.relay` attempt writes one `command.relay` entry on the hub,
carrying the operation identifier, command path, class, outcome, and device name
when known, without storing any words of the inner command. When a command
surface has resolved a line to a relay command, any refusal before its handler
is reported as `denied` with its `refusal-kind`. Three kinds of line write no
entry: a line refused before a surface reads it (for example REST or gRPC fields
that do not decode, a REST or gRPC parameter holding a space, a tab or a line
break, the web length limit, a refused web editor entry, an SSH exec setting,
or daemon startup), a line that names no command (such as a misspelling or an
open quote), and a line an operator withdrew at the AI assistant's `[y/N]`
prompt. A Tab completion refused by the hub writes no entry either.

Attempts of one account that send nothing to a device are listed at most 24
times per hour; the 24th entry carries a notice (`refusal-limit-until`), and
further refused attempts in that hour are counted and summarized in one hub-wide
entry when the hour ends or the hub stops (past 256 tracked accounts, further
accounts share one aggregate count entry). When the hub's audit queue has 1,024
entries waiting for disk, `ManagedAuditStore.Append` drops new entries rather than
blocking commands and reports `doctor-managed-audit-dropped`.

### Retention Configuration

The hub keeps the newest 10,000 fleet audit entries by default and prunes the
oldest entries as new batches commit. Configure the ceiling (from `100` to
`100000`) under `bus hub audit`:

```ze
bus {
    hub {
        audit {
            max-entries 25000;
        }
    }
}
```

Reloading the hub updates the ceiling live and trims older entries on the next
publication. Direct live mutation of fleet audit keys (`meta/fleet/audit/*`,
`meta/managed/audit-receipts`, and `meta/managed/audit-intent`) through
`update data key` or `delete data key` is refused while the daemon runs.

### Offline Fleet Disable and Enable Receipts

An operator can run `request fleet disable` or `request fleet enable` while a
device cannot reach its hub. The device records each transition in a bounded
local outbox (up to 1,024 receipts) guarded by a recoverable write intent. On
the next authenticated reconnect, the device replays pending receipts over
`fleet-audit-receipts` in batches of up to 32 entries. The hub stamps each row
with `actor: "device:<name>"` and records the local actor and surface in
`metadata`. It commits the entries and device cursor atomically and ignores
duplicate retries if an acknowledgement is lost in flight.

### Doctor Diagnostics

Audit write errors and queue saturation never block configuration delivery.
Run `show doctor` to inspect audit health:

- `doctor-managed-audit-write-failed` (hub): persisting audit pages or manifest
  failed. Prior published rows remain readable until a later write succeeds.
- `doctor-managed-audit-dropped` (hub): the hub's bounded audit queue dropped
  events under overload, or a device reported an offline receipt outbox gap.
- `doctor-managed-audit-corrupt` (hub): unreadable audit keys were skipped at
  startup while healthy pages remained readable.
- `doctor-managed-audit-receipt-gap` (device): the device's offline receipt
  outbox overflowed its 1,024-entry ceiling or failed to decode.

<!-- source: internal/component/managed/cmd_audit.go -- registerAuditCommands, handleFleetAudit, fleetAuditRow -->
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container audit -->
<!-- source: internal/component/managed/hub/audit.go -- ManagedAuditStore, FleetAuditEntry, FleetAuditQuery -->
<!-- source: internal/component/managed/audit_receipts.go -- executeManagedModeChange, drainAuditReceipts -->
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedAuditWrite, checkManagedAuditDropped, checkManagedAuditCorrupt -->
<!-- source: internal/component/managed/doctor.go -- managedAuditReceiptsDoctorCheck, checkManagedAuditReceipts -->


## Related tasks

- [Configure login](https://ze-software.net/release/master/guides/authentication/) — Set up a local account or SSH key.
- [Define access profiles](https://ze-software.net/release/master/guides/authorization/#defining-profiles) — Choose which commands a user may run.
- [Review logs](https://ze-software.net/release/master/guides/logging/) — Choose a logging destination and level.


## Feature overview

- [Audit Trail](https://ze-software.net/release/master/features/#feature-audit-trail) — Trace a configuration change or failed login to a time and an actor.


## Implementation evidence

- [Local Audit Trail](https://ze-software.net/release/master/reference/feature-status/#feature-local-audit-trail) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
