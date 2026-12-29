# Ze's Concurrent Multi-User Config Editing

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

Several users can edit one Ze configuration at the same time. Each session has its own pending changes, sees who else is editing, and finds out about conflicts when it edits and again when it commits.

freeRtr also lets any number of users configure at once, and each line applies immediately to the shared running configuration. A lock exists as an option, `client config-exclusive`.

## Session Identity

```go
// internal/component/cli/editor_session.go
type EditSession struct {
    User      string    // "alice"
    Origin    string    // "local" or "ssh"
    ID        string    // "user@origin%RFC3339time"
    StartTime time.Time
}
```

The `%` separates the identity from the start time, so `alice@local` never matches `alicemore@local`. User names become file names, so `sanitizeUser()` strips any directory part and `ValidateUser()` allows only letters, digits, hyphens, underscores and dots.

The web interface uses the same editor, so a browser session and an SSH session are two sessions like any others.

## Per-User Change Files

A session's edits go to `<config>.change.<user>`, never directly to the configuration. The file holds only what changed, and each `set` or `delete` is written at once. If the connection drops, the work is still there.

Two more names matter: `<config>.draft` holds changes that users saved with `save`, and the committed configuration is only written by a commit.

These live in the daemon's store. Editing a stored configuration runs inside the daemon, over an SSH terminal session. One account can also have several sessions sharing a change file, each owning its own entries.

## Edit Metadata

Each change carries a prefix (`internal/component/config/meta.go`):

| Prefix | Meaning | Example |
|--------|---------|---------|
| `#` | User | `#alice` |
| `@` | Connection source | `@ssh` |
| `%` | Session start time, the same for all edits of a session | `%2026-12-28T14:30:00Z` |
| `^` | Value before this change, or a record of what the change was typed against | `^65000` |

Renaming, copying, activating and deactivating an entry are recorded as operations, not as a pile of leaf changes. A rename line looks like this:

```
#user @source %time rename <parent> <list> <old> to <new>
```

`docs/architecture/config/change-file-structural-ops.md` describes the rules.

## Commands

The commands for working beside other sessions are:

| Command | Purpose |
|---------|---------|
| `show sessions` | Lists sessions holding pending changes, with a count. `*` marks your own |
| `show \| changes [all]` | Your pending changes, or everyone's |
| `show \| blame` | Who set each line |
| `discard session <id>` | Drops another session's pending changes. It does not close the connection |
| `discard <path>`, `discard all` | Drops your own |
| `resume session <id>`, `resume session all` | Takes over the changes of your own earlier sessions |
| `commit now`, `commit now force` | Commits, or commits through conflicts and warnings |
| `commit confirmed <seconds>` | Commits, and reverts unless `commit accept` follows |

`show sessions` lists sessions with pending changes only. Someone who has opened the editor and changed nothing does not appear.

Each command that changes something maps to a permission (`config_permission.go`), and `discard` needs `config discard`.

From `test/editor/session/show-sessions-two-users.et`, where Alice and Bob each made a change:

```
session=bob
input=type:text=show sessions
input=enter
expect=viewport:contains=alice@ssh
expect=viewport:contains=bob@ssh
```

## Recovering Unfinished Work

- **Stored configurations:** log in again and use `resume session`. When two of your sessions set the same leaf, the later session's value is kept and the answer says so.
- **A loose file edited locally:** the editor finds the `.edit` file and asks whether to continue, discard, view the changes or quit.

## Conflict Detection

| Type | Meaning |
|------|---------|
| `ConflictLive` | Another session has a pending change that disagrees with yours |
| `ConflictStale` | The committed value changed since you made your change |

A conflict appears on the status line after the edit that causes it, for example `(conflict with alice on ...)`. The edit itself still succeeds. At commit, a conflict refuses the whole commit, applies nothing, and shows both values with the commands that end it.

`commit now force` proceeds. For a live conflict it applies your change and discards the other user's change at that place, and their session is told. Some conflicts cannot be forced, because the change no longer fits the committed configuration (`Conflict.Unforceable`).

Detection covers more than equal paths. Deleting or renaming an entry conflicts with a change inside it. `test/editor/session/` holds 59 tests of this area, among them `conflict-live.et`, `daemon-stale-conflict.et` and the `draft-replay-*` files.

## How freeRtr Does It

Several users can be in configuration mode together. Each line changes the running configuration when it is entered, and the last writer wins. The log records who started and finished configuring (`userLine.java`: `<user> configuring from <address>`), not what they changed.

| Option | Effect |
|--------|--------|
| `client config-exclusive` | While one user is configuring, others get `operation forbidden by exclusive configuration mode` |
| `configure committed` | Buffers the session's lines until `commit`. No comparison with what others did meanwhile |
| `configure rollback` | Takes a copy of the whole configuration at the start, and reverts to it if the session is cut off |

## Comparison

| Aspect | Ze | freeRtr |
|--------|-----|---------|
| Default model | Separate pending changes, conflicts found at commit | Shared live configuration, last writer wins |
| Lock | None needed | Optional, whole configuration |
| Who is editing | `show sessions` | Log messages |
| Who changed a line | Recorded per change | Not recorded |
| Conflict detection | At edit and at commit | None |
| Unfinished work after a disconnect | Kept, resumable | Already applied, or lost in committed mode |
| Undo after losing access | `commit confirmed` | `configure rollback` |
| Complexity | High | Low |

## Assessment

Ze's model suits a team. Two engineers can prepare unrelated changes without waiting, one cannot silently overwrite the other, and each commit contains one person's work.

The price is real. Conflicts between renames, deletions, list members and saved drafts need many rules. freeRtr's model is much simpler, and for a single operator the difference hardly matters.

Neither project merges conflicting values. Ze reports the conflict and leaves the decision to the operator.
