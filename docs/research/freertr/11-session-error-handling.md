# 11 - Session Management and Error Handling

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

This report covers terminal sessions, identity, authorisation, error reporting and command history. freeRtr models a session as a line, in the IOS sense, with its own terminal settings. Ze models an editing session with an identity, on top of an SSH server that delegates login to AAA backends. Both have per-command authorisation, and both can keep command history between sessions.

Paths are relative to `src/org/freertr/` for freeRtr and to the repository root for Ze.

## freeRtr: Line-Based Sessions

### userLine: The Session Descriptor

`user/userLine.java` (1501 lines) holds the settings of a line:

```java
public int execTimeOut = 5 * 60 * 1000;
public int execWidth = 79;
public int execHeight = 24;
public int execHistory = 64;
public boolean execHistFile = false;   // save history per user
public int execRibLines = 8192;
public userFormat.colorMode execColor = userFormat.colorMode.normal;
public userFormat.tableMode execTables = userFormat.tableMode.normal;
public String autoCommand = "";
public boolean autoHangup = false;
public int promptPrivilege = 15;
```

It also carries every prompt text, the retry count and delay, an activation character, and a `detect` flag for the terminal. All of it is configurable per line. Ze has no comparable set of per-line terminal settings.

There is also a `fake` group (`fake enable`, `fake anypass`, `fake nopass`, `fake hashmark` and a fake prompt). The names suggest a line that pretends to accept passwords or enter enable mode; its purpose is not stated in the source.

### Authentication and Authorisation

`auth/` has local, RADIUS, TACACS+, LDAP, list and constant backends behind `authGeneric`. Both exec and config mode ask it about the line before running it:

```java
authResult ntry = authorization.authUserCommand(username, a);
if (ntry.result != authResult.authSuccessful) {
    cmd.error("not authorized to configure that");
    return false;
}
```

A user's privilege is capped by the line's (`exec privilege`, 15 by default).

### Seeing and Ending Sessions

`show users` prints `user|state|idle|from|since` from the global `loggedUsers` table. `clear line <name>` disconnects a line, and `send` writes a message to logged-in users. The line also keeps who was there before (`prevUserGlb`, `prevUserLoc`) and who last configured (`prevConfiger`).

### Errors

`cmds.error()` writes one line to the session's own pipe, with a prefix:

```java
// util/cmds.java
public final static String errbeg = "% ";
public void error(String s) {
    barked++;
    if (pipe == null) {
        return;
    }
    if (cfgAll.clientShamer != null) {
        s = cfgAll.clientShamer.getOneLine() + " (" + s + ")";
    }
    pipe.linePut(errbeg + s);
}
```

It is terse and easy to grep. `barked` lets the caller know that something failed; a committed session uses it to avoid buffering a bad global line. An unfinished or unknown command gets a hint from the help system instead, such as `incomplete command, try ... ?`.

The "client shamer" (`client bullying <server>`) puts a line from a configured quote server in front of each error:

```
% a penny saved is a penny earned (no such interface)
```

### Command History

`user/userReader.java` keeps an array, newest first, 64 entries by default. A line equal to the previous one is not stored again. Ctrl-P and Ctrl-N browse, and Ctrl-S searches.

Since July 2026, `exec histfile` on a line saves it to `hist-<user>.txt` in the read-write directory:

```java
if (parent.execHistFile) {
    histF = enc7bit.decodeSafeStr(pipe.settingsGet(pipeSetting.authed, new authResult()).user);
    histF = cfgInit.getRWpath() + "hist-" + histF + ".txt";
    // load the newest entries that fit
}
```

It is off by default. The file is rewritten after every command from that session's own array.

### Lost Connections

In a normal config session nothing is lost, since each line has already applied. In a `configure committed` session the unsent buffer is not applied. In a `configure rollback` session the running config is reverted.

## Ze: Sessions with an Identity

### Reaching the CLI

The SSH server (`internal/component/ssh/`) opens a login on the operational prompt, or in the editor if `environment ssh login-mode` says so. The idle timeout is 600 seconds by default. The same model also serves `ze cli`, `ze config edit`, the console of `ze start --cli`, and the web terminal.

### Authentication, Authorisation, Accounting

`internal/component/aaa/` builds a chain from the local, RADIUS and TACACS+ backends.

- **Profiles** (`internal/component/authz/`): ordered allow and deny entries, by prefix or regular expression, in a `run` section for reading and an `edit` section for changes.
- **Editor verbs**: entering the editor and each changing verb need a permission such as `config set` or `config commit` (`internal/component/cli/config_permission.go`).
- **TACACS+**: optional per-command authorisation and START/STOP accounting, with a choice of local fallback or refusal when the servers are down.
- **Audit log**: commits, failed logins and other changes, read with `show audit`.

### EditSession

```go
// internal/component/cli/editor_session.go
type EditSession struct {
	User      string
	Origin    string    // "local" for terminal, "ssh" for SSH sessions
	ID        string    // user@origin%RFC3339time
	StartTime time.Time
}
```

The `%` stops `alice@local` matching `alicemore@local`. `ValidateUser()` accepts letters, digits, `-`, `_` and `.` only, and `sanitizeUser()` strips any path as a second barrier.

Each user has a change file (`<config>.change.<user>`), and `save` writes to a shared draft (`<config>.draft`). `show sessions` lists the sessions holding pending changes. `discard session <id>` drops another session's changes, but it closes no connection.

### Lost Connections

Pending changes outlive the session. The next login of the same user over the same access is offered them, and can `resume session <id>`, `resume session all`, or discard. Ze cannot tell a lost session from one still open elsewhere, so it asks rather than guessing.

In file mode (`ze config edit -f <file>`) an `.edit` file plays this part, and opening the file again offers to continue, discard, view or quit.

### Errors: Problem, Why, Fix

`internal/core/opererr` defines the operator error. Its constructor refuses an empty part:

```go
type Error struct {
	problem string // what went wrong
	why     string // why it matters
	fix     string // the exact command or config change
	cause   error
}
```

In the editor, the `fix:` line is written for where the operator stands, with `top` in front inside a context. Some answers are a single line instead, such as `unknown command: ...`.

Where an error appears is also fixed (`docs/architecture/cli/error-surface.md`). Two message rows sit above the prompt: the first for the result or the error, the second for help. A live view reports a fault there, never in its own output.

### Validation Feedback

```go
// internal/component/cli/validator.go
type ConfigValidationError struct {
	Line     int    // 0 if unknown
	Column   int    // 0 if unknown
	Message  string
	Severity string
	Fix      *FixCommand
	// ...
}
```

`highlightValidationIssues()` marks each line in red or yellow and can add a short hint after it (`option errors hints`). `show | errors` lists them all. Errors always block a commit; warnings block until `force`.

### Command History

`internal/component/cli/history.go` keeps one list per user and per mode in the store, under `meta/history/<user>/<mode>`:

- 100 entries by default (`meta/history/max`), 10,000 at most
- consecutive duplicates are dropped
- secrets are masked before entries are stored or recalled
- writes happen in a background worker, drained when the session closes; a killed process can lose the last ones
- a relative `set` is recalled as `top set <full path>`, so it is safe from another context

Two open sessions of one user keep separate snapshots that are not merged. No history search was found: `/` searches the configuration.

### Transcripts

With `environment cli transcript enabled` or `ze.cli.transcript`, commands and output are recorded under `$XDG_DATA_HOME/ze/transcripts/`, with credentials and private keys redacted (`internal/component/cli/transcript.go`).

## Comparison

### Sessions

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| Access | Telnet, SSH, console lines | SSH, attached console, web terminal |
| Terminal settings | Per line, very detailed | Few: login mode, idle timeout, output format |
| Who is logged in | `show users` | None in the command catalogue; `show sessions` covers editors with pending changes only |
| Disconnect a user | `clear line` | None in the catalogue |
| Message other users | `send` | None in the catalogue |
| Lost connection | Depends on the session type | Pending edits kept and offered again |
| Several editors | Last writer wins; exclusive mode is opt-in | Conflicts detected at commit |

### Authorisation

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| Operational commands | Each line, any backend | Each command, profiles or TACACS+ |
| Config changes | Text of each line, without the submode | Each verb, without the path |
| Levels | Privilege 0 to 15 | Named profiles; TACACS+ levels map to them |
| LDAP | Yes | None found in `aaa/` or `authz/` |
| Records | Command logging (`exec logging`) | TACACS+ accounting and a local audit log |

### Errors

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| Form | `% message`, one line | Problem, why, fix |
| Timing | When the line runs | While typing, at commit, or at dispatch |
| Location | The line just typed | The line in the config view, when known |
| Severity | One | Error or warning |
| Several at once | One per line typed | All together |
| Humour | Quote server | None |

### History

| Feature | freeRtr | Ze |
|---------|---------|-----|
| Default size | 64 | 100 |
| Persistent | Optional since July 2026, off by default | Yes |
| Scope | Per session, or per user with a file | Per user and per mode |
| Search | Ctrl-S | None found |
| Consecutive duplicates | Dropped | Dropped |

## Trade-offs

freeRtr's session is a terminal with settings. That suits a box reached over serial, telnet and SSH by people who need to see each other and sometimes disconnect each other. Ze's session is a set of pending changes that belongs to one user, which suits several people editing one configuration.

Ze's design helps with errors that say what to do, with keeping work after a dropped link, and with audit. freeRtr's helps with basic session operations, with history search, and with authorisation by the text of each line. Ze's command catalogue has no `show users` and no way to end another login.
