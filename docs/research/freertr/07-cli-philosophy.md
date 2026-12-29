# CLI Design Philosophy: Cisco IOS vs VyOS/JUNOS Style

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr and Ze follow the two main traditions in network equipment interfaces.
freeRtr has a Cisco IOS style CLI: imperative commands, exec and config modes,
nested submodes, `no` to negate. Ze has a VyOS/JUNOS style CLI: `set` and
`delete` on a candidate, `edit` to move around, YANG for the schema, and an
operational mode where every command starts with a verb and every view is a pipe.

Paths below are relative to `src/org/freertr/` for freeRtr and to the repository
root for Ze.

---

## freeRtr: Cisco IOS Model

### Two Modes, Two Classes

- **Exec mode** (`user/userExec.java`, 6099 lines): `show`, `ping`,
  `traceroute`, `clear`, `telnet`. This is what users see after login.
- **Config mode** (`user/userConfig.java`, 3935 lines): `interface`,
  `router bgp4`, and so on, entered with `configure terminal`.

`userExec` holds the session's identity and the kind of config session requested:

```java
public class userExec {
    protected final pipeSide pipe;
    protected final userReader reader;
    public cmds cmd;
    public boolean privileged;
    public String username = "<nobody>";
    public authGeneric authorization;
    public boolean rollback;   // rollback protected configuration session
    public boolean committed;  // committed configuration session
    protected enum cmdRes { command, logout, config }
}
```

When a command returns `cmdRes.config`, the line handler
(`user/userLine.java`) runs the `userConfig` loop, then comes back to exec mode.

### cfgGeneric: The Config Submode Interface

```java
public interface cfgGeneric {
    public void getHelp(userHelp l);
    public List<String> getShRun(int filter); // 1=filter defaults, 2=hide secrets
    public void doCfgStr(cmds cmd);
    public String getPrompt();                // "if", "subif", "rtr", ...
}
```

45 files declare a class that implements it directly, and base classes such as
`cfgRtr` and `servGeneric` carry it to many more. Entering `router bgp4 1` sets
the matching object as the current `submode`; later lines go to its `doCfgStr()`.
The prompt follows: `(cfg)` at the top, `(cfg-rtr)` inside a router. It names the
kind of object, not which one.

### Command Processing

`userConfig.executeCommand()` checks, in order: per-command authorisation,
`exit`, `end`, `editor`, `show`, `do`, then the submode (or `commit` and the
global commands when there is no submode):

```java
if (submode != null) {
    if (commits != null) {
        commits.add(cmds.tabulator + cmd.getOriginal());
        return false;
    }
    submode.doCfgStr(cmd);
    return false;
}
```

`cmds.negated` is `"no"`. Each `doCfgStr()` handles negation itself.

### Imperative Syntax

```
configure terminal
router bgp4 1
  vrf v1
  local-as 1
  neighbor 1.1.1.2 remote-as 2
  no neighbor 1.1.1.2 shutdown
  exit
```

Each line changes the running configuration at once, unless the session was
opened with one of the safer forms below.

### Safer Ways to Configure

freeRtr is not limited to applying each line at once. `configure` takes:

| Form | Effect |
|------|--------|
| `terminal` | Lines apply immediately |
| `committed` | Lines are buffered; `commit` replays them; leaving with a non-empty buffer asks whether to discard |
| `rollback` | Lines apply immediately, but if the connection drops the running config is reverted to its state at entry |
| `replace <file>` | Diffs the file against the running config and applies the difference |
| `file`, `network`, `overwrite-network`, `reload` | Append or overwrite from a file or URL |
| `revert`, `reapply` | Return to the startup config, or replay the running one |
| `editor` | Edit a section in a full-screen editor and apply the diff |

These are opt-in, and `commit` replays lines through
`cfgInit.executeSWcommands()`, which prints an error count: it is not atomic.

### Menus

July 2026 added two full-screen front ends in exec mode:

- `user/userMenu.java`: `menu exec`, `menu show`, `menu view`, `menu watch` and
  `menu display` open a filterable menu over the command help.
- `user/userDash.java`: `menu dashboard` lists the configured dashboards
  (`cfg/cfgDshbrd.java`), filters as you type, and opens one in a viewer.

Operator-defined menus (`cfg/cfgMenuK.java`, `cfg/cfgMenuT.java`) are started
with `menu key <name>` and `menu tui <name>`.

---

## Ze: VyOS/JUNOS Style

### Two Modes, One Model

```go
// internal/component/cli/model_mode.go
const (
	ModeConfig EditorMode = iota // config editing
	ModeOperational              // operational commands
)
```

- **Operational mode** (`ze> `). A plain SSH login and `ze cli` open here. The
  leaf `environment ssh login-mode` can make logins open in the editor instead.
- **Configuration mode** (`ze# `, or `ze[bgp peer edge]# ` inside a context).
  Entered with `configure`, or by typing an editing command such as `set`.

`SetMode()` saves and restores the viewport, scroll position, status line and
history of each mode, so switching loses nothing. `run <cmd>` executes an
operational command from configuration mode, as `do` does in freeRtr.

### Verb-First Operational Commands

`internal/component/command/verbs.go` holds the one list of verbs: `show`,
`monitor`, `resolve`, `set`, `delete`, `clear`, `request`, `commit`, `update`,
`cache`, `create`, `send` and `debug`. The generated catalogue
(`docs/guide/command-catalogue.md`) counts 552 commands, 294 of them under `show`.

The subject comes after the verb, and a view is a pipe rather than another
subcommand:

```
show bgp peer
show bgp peer | where state == established | sort uptime desc
show bgp | summary
show rib bgp | limit peer 192.0.2.1 | first 20
request peer upstream1 teardown 2
```

There is no `show bgp neighbor` and no `show ip bgp`. The reasoning is in
`docs/architecture/cli/output-and-pipes.md`: one data tree per subject instead
of many sibling commands that drift apart.

### Declarative Set and Delete

```
set bgp peer upstream1 connection remote ip 192.0.2.1
set bgp peer upstream1 session asn remote 65001
delete bgp peer upstream1
```

Peers are named list entries, not addresses. `set` is checked against the YANG
schema when typed; a refusal gives the accepted values and a corrected command.
`delete` takes a path and never a value. The editor also has `rename`, `copy`,
`insert`, `activate` and `deactivate`.

### Navigation

```
edit bgp peer upstream1
set session asn remote 65001
top set bgp router-id 192.0.2.9    # one command at the root, then back here
up
top
```

### Candidate Workflow

1. `set` / `delete`: change the candidate
2. `show | compare`, `show | changes`: review it
3. `show | errors` or `commit verify`: check it
4. `commit now`, or `commit confirmed <seconds>` then `commit accept`
5. `discard all`, `discard <path>` or `rollback <N>` to go back

A bare `commit` is refused, so a typo never applies a configuration. The commands
come from one table, `editorCommands` in `internal/component/cli/editor_help.go`,
which feeds completion, the help overlay and `ze config edit --help`.

---

## Where the Schema Lives

### freeRtr: Code

```java
hl.add(null, false, 1, new int[]{2, -1}, "configure", "enter configuration mode");
hl.add(null, false, 2, new int[]{3}, "replace", "overwrite the running configuration");
hl.add(null, false, 3, new int[]{-1}, "<file>", "source file");
```

Each entry has a level, its next levels, a keyword and a description. A new
config command touches the help tree, the handler and the emitter (`getShRun`),
usually in the same class. There is no external schema.

### Ze: YANG

Configuration and operational commands are both declared in YANG modules that
components and plugins register. `NewCompleter()`
(`internal/component/cli/completer.go`) takes the process-wide resolved schema.
A module yields completion, type checks and help. It does not yield behaviour: a
Go handler still has to read the config or answer the command.

---

## Operator Familiarity

freeRtr keeps the IOS habits: `configure terminal`, `no`, `exit`, `do show`, `?`,
and unique-prefix abbreviations (`sh int`), which `userHelp.whereAm()` expands.
An IOS operator needs little retraining, although some names differ
(`show ipv4 bgp 1 summary`, `router bgp4`).

Ze is familiar to JUNOS and VyOS users: `set`, `delete`, `edit`, `commit
confirmed`, `rollback`, `| compare`. Two things will surprise them: `commit`
needs a subcommand, and views sit after the pipe. Ze does not accept abbreviated
commands: dispatch matches whole words
(`internal/component/plugin/dispatch/handler.go`), and Tab does the shortening.

---

## Validation Timing

**freeRtr** validates each line as it executes it, inside `doCfgStr()`. In a
committed session the help tree still checks the syntax of a submode line, but its
effect is judged only when `commit` replays it.

**Ze** validates the candidate 100 ms after the last keystroke
(`validationDebounce` in `internal/component/cli/model.go`) and again at commit.
Errors always block. Warnings block until `force`. With a daemon attached,
`commit verify` also runs the plugins' verify step without applying.

---

## Trade-offs

| Aspect | freeRtr (Cisco IOS) | Ze (VyOS/JUNOS) |
|--------|-------------------|----------------|
| Familiarity | Large IOS-trained audience | JUNOS and VyOS audience |
| Config application | Immediate by default, buffered on request | Always staged |
| Protection from lockout | `configure rollback`, on a dropped connection | `commit confirmed`, on a timer held by the daemon |
| Negation | `no` prefix, per handler | `delete <path>` |
| Schema source | Code | YANG modules |
| Validation | Per line, at execution | On the candidate, blocks commit |
| Navigation | Submodes, one level at a time | `edit`, `up`, `top`, `top <command>` |
| Exec from config | `do <cmd>` | `run <cmd>` |
| Abbreviations | Yes | No |
| Menus | Command menus, dashboards, custom menus | Built-in live views only (`monitor bgp`, ping, traceroute) |
| Maturity | Long history (changelog starts in 2012) | Pre-release; the CLI features are declared `experimental` |

freeRtr's model is direct and cheap: one class owns an object's help, handler
and output. Ze's model guarantees that an invalid candidate is not
committed, and pays for it with a large editor: sessions, drafts, conflicts and
recovery.
