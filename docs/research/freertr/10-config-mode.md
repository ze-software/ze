# 10 - Configuration Mode Design

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

In freeRtr, configuration is by default a stream of commands that change the running state. In Ze it is a document that is edited, checked, compared and committed. freeRtr also has buffered sessions, a session rollback, config replacement and structured diffs. They are opt-in, and they are not atomic. In Ze the daemon owns commits and the confirmed-commit window, and conflicts between users are detected.

Paths are relative to `src/org/freertr/` for freeRtr and to the repository root for Ze. Reports 22 and 23 go deeper on validation and concurrent editing.

## freeRtr: Configuration as Commands

### The cfgGeneric Interface

```java
// cfg/cfgGeneric.java
public interface cfgGeneric {
    public void getHelp(userHelp l);
    public List<String> getShRun(int filter);
    public void doCfgStr(cmds cmd);
    public String getPrompt();
}
```

| Method | Purpose |
|--------|---------|
| `getHelp` | Adds this object's commands to the help graph |
| `getShRun` | Writes the object as config lines (1 = hide defaults, 2 = hide secrets) |
| `doCfgStr` | Applies one line |
| `getPrompt` | Names the submode |

45 files declare a class implementing it directly. The running configuration is what `getShRun()` returns across all objects, so it describes the live state.

### Submode Navigation

```
router#configure terminal
router(cfg)#interface ethernet1
router(cfg-if)#ipv4 address 10.0.0.1 255.255.255.0
router(cfg-if)#exit
router(cfg)#
```

`userConfig` holds one `submode`. `exit` clears it, or leaves config mode when there is none; `end` always leaves. `show` and `do` work inside a submode, and Ctrl-G runs `show running-config this` for the current one. `editor` opens the submode's lines in the full-screen `user/userEditor.java` and applies the difference.

### Applying Lines

With `configure terminal`, each line is checked and applied at Enter. A line that fails leaves the earlier ones in place. The startup config changes only with `write memory`, unless `client config-save` is set, which saves on leaving config mode. Several users can configure at once, and the last writer wins.

### The Safer Sessions

`configure` has other forms (`user/userExec.java`, `user/userLine.java`):

- **`configure committed`** buffers lines. `commit` replays them, `show uncommitted-config` lists them, and leaving with lines pending asks whether to discard them.
- **`configure rollback`** applies lines at once but saves the running config on entry. If the connection closes before the operator leaves config mode, the difference is computed and applied:

```java
if (sesStart != null) {
    sesStart = userFilter.getDiffs(cfgAll.getShRun(1), sesStart);
    int res = cfgInit.executeSWcommands(sesStart, false);
    logger.info("configuration reverted to frozen checkpoint with " + res + " errors.");
}
```

- **`configure replace <file>`** moves the running config to a target by applying a diff.
- **`configure revert`** does the same with the startup config as the target.
- **`client config-exclusive`** is an opt-in lock: one configuring session at a time.

The first four end in `cfgInit.executeSWcommands()`, which runs the lines and returns a count of errors. Nothing is undone when some lines fail, so a commit can be partial.

### Diffs

`user/userFilter.java` parses config into sections (`text2section`) and computes the commands that turn one config into another (`getDiffs`). `show config-differences` gives startup to running, `show rollback-config` the reverse. The output is itself valid config. That is a neat property: the diff is the change.

### Authorisation

Every line goes through `authorization.authUserCommand()` before dispatch, with TACACS+, RADIUS, LDAP or local backends (`auth/`).

## Ze: Configuration as a Document

### Schema and Tree

YANG modules define the structure. `Editor` (`internal/component/cli/editor.go`) holds the parsed tree, the schema, the original text, metadata and the session. Storage is a versioned store, and a stored configuration is edited through the daemon that owns it. `ze config edit` starts a temporary daemon when none is running.

### Editing

```
ze# set bgp peer upstream1 connection remote ip 192.0.2.1
ze# edit bgp peer upstream1
ze[bgp peer upstream1]# set session asn remote 65001
ze[bgp peer upstream1]# delete session asn remote
ze[bgp peer upstream1]# top
```

| Command | Effect |
|---------|--------|
| `set`, `delete` | Change a leaf, list entry or container |
| `rename`, `copy`, `insert` | Work on list entries and ordered values |
| `deactivate`, `activate` | Keep a block in the file but out of the running config |
| `load terminal absolute merge` and its variants | Import from a file or a paste, merging or replacing |
| `edit`, `up`, `top`, `top <command>` | Move, or run one command at the root |

A path the schema does not know is refused before it is recorded. A refused value comes with the accepted values and a corrected command.

### Reviewing

Views are pipes on `show`.

```
show | compare                 # against the committed config
show | compare rollback 2
show | changes all             # every session's pending changes
show | blame                   # who set each line, and when
show | errors
show | history
```

`show | compare` marks lines `+`, `-` or `*` (value changed). A tree-aware diff (`diff_tree.go`) keeps containers whole; a line diff by longest common subsequence (`diff.go`) handles text that has no tree. Secrets are masked.

### Committing

`commit` always takes a word, so a typo cannot apply a config:

| Command | Effect |
|---------|--------|
| `commit now` | Validate, publish, reload the daemon |
| `commit now force` | The same, past warnings and most conflicts, never past errors |
| `commit confirmed <1-3600>` | Commit, then revert unless accepted in time |
| `commit accept`, `commit abort` | Keep it, or revert at once |
| `commit verify` | Check only |
| `rollback <N>` | Load revision N into the candidate, to review and commit |
| `discard all`, `discard <path>` | Drop pending changes |

The confirmed-commit window belongs to the daemon and to the user, not to the SSH session (`internal/component/config/confirm/confirm.go`). It survives a dropped connection, and a restart reverts an unaccepted commit. While it is open, other writers (REST, gNMI, restore) are refused.

`docs/guide/config-editor.md` documents what a revert covers.

### Validation

`ConfigValidator` checks the candidate 100 ms after typing stops and draws errors in red and warnings in yellow on the line concerned. Commit runs it again. With a daemon attached, plugins also verify the change, and one that puts the operator's own remote session at risk stops a plain `commit now` with a fix that names `commit confirmed`.

### Several Editors at Once

Each user has a change file, and each session an identity, `user@origin%start`. A commit publishes only that session's changes. It stops on two kinds of conflict:

- **LIVE**: another user has a pending change on the same setting, or inside an entry this one deletes.
- **STALE**: somebody committed the setting after this session read it.

The refusal shows both sides and the commands that settle it. When `commit now force` overrides a pending change, its author is told.

### Formats

The braces form is for reading:

```
bgp {
    peer upstream1 {
        connection { remote { ip 192.0.2.1; } }
        session { asn { remote 65001; } }
    }
}
```

The committed config is stored as `set` lines, and each leaf a session committed carries its author and time. The metadata prefixes are `#user`, `@source` and `%time` (`internal/component/config/meta.go`). `ze config migrate format set` and `... hierarchical` convert between the forms.

## Structural Comparison

### Lifecycle

| Phase | freeRtr | Ze |
|-------|---------|-----|
| Enter | `configure terminal`, `committed` or `rollback` | `configure`, `ze config edit`, web |
| Change | Applies at once, or buffered on request | Candidate only |
| Validate | Per line, when executed | Continuously, at commit, and by plugins |
| Review | `show config-differences`, `show uncommitted-config` | `show \| compare`, `changes`, `blame` |
| Apply | On Enter, or `commit` (not atomic) | `commit now` |
| Undo | `configure revert`, `replace`, reload | `rollback <N>`, `discard` |
| Lost connection | `configure rollback` reverts | `commit confirmed` reverts; pending edits are kept |
| Persist | `write memory`, or automatic | Part of commit |
| Several users | Last writer wins, or one at a time | Per-session changes, conflicts reported |
| Authorisation | Per line | Per editor verb (`config set`, `config commit`, ...) |

### Negation

freeRtr leaves `no` to each `doCfgStr()`, so what `no X` or `no X Y` removes depends on the handler. Ze's `delete` always names a path. It refuses a trailing value, and suggests the closest name for an unknown one.

### Granularity of Authorisation

freeRtr's authorizer sees the text of the line, so a policy can refuse `interface ethernet1` and allow `interface ethernet2`. It does not see the submode: a `shutdown` looks the same everywhere. Ze's editor checks the verb, and the name of the stored configuration when there is one, but not the path being set (`internal/component/cli/config_permission.go`). For an operator who wants rights per object, freeRtr does more.

## Trade-offs

| Concern | freeRtr | Ze |
|---------|---------|-----|
| Simplicity | One interface, one class per object | Editor, store, sessions, conflicts, confirm window |
| Safe by default | No, the operator must pick the session type | Yes |
| Partial application | Possible in every mode | A config that fails validation is not published |
| Lockout protection | Tied to the session, no timer to choose | Tied to a timer, held by the daemon |
| Quick fix on a live box | One line and it is done | At least `set` and `commit now` |
| Config replacement | `configure replace`, by diff | `load` in its `replace` form, then commit |
| Maturity | Long history | Pre-release |

freeRtr's design is small and direct: the config is the state, and a diff is a list of commands. Ze carries far more machinery to promise that what is committed was checked as a whole.
