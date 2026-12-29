# Ze's .et TUI Testing Format

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## The Problem

An interactive terminal interface is hard to test. `expect`-style scripts compare screen output and break on cosmetic changes. Ze's configuration editor has completion, ghost text, dropdowns, validation highlighting, several modes and concurrent sessions, so testing it by hand does not scale.

Ze's answer is the `.et` (Editor Test) file: it feeds keystrokes to the real editor model, without a terminal, and checks the model's state. There are 261 such files.

## The File Format

The parser is `internal/component/cli/testing/parser.go`. It accepts eight actions and refuses anything else.

| Action | Purpose |
|--------|---------|
| `tmpfs=` | Embeds a file, up to a terminator line |
| `option=` | Configures the test |
| `input=` | Sends keys |
| `expect=` | Checks state |
| `wait=` | Waits for validation, timers or a time |
| `session=` | Creates or switches editing session |
| `restart=` | Closes and reopens the editor |
| `fixture=` | Changes the candidate or the committed configuration behind the editor's back |

The validation tests use `fixture=`: the editor refuses a bad value at entry, so they need another way to put one in the candidate.

### Options

```
option=file:path=test.conf
option=timeout:value=10s
option=width:value=120
option=session:user=alice:origin=ssh
option=reload:mode=success
option=confirm-window
option=history:store
option=mode:value=operational
option=storage:value=blob
```

`reload` simulates a daemon that accepts or fails a reload. `confirm-window` adds the daemon's confirmed-commit window. A test that declares no timeout gets 30 seconds.

### Input

`input=type:text=...` sends one key message per character. Single words cover the special keys: `tab`, `enter`, `up`, `down`, `left`, `right`, `esc`, `backspace`, `delete`, `home`, `end`, `pgup`, `pgdn`, `space`. Others use `input=ctrl:key=u` and `input=key:name=...`.

### Expectations

`expect.go` registers 20 types:

| Type | Checks |
|------|--------|
| `input`, `prompt`, `mode`, `context` | The prompt line, the mode (`config` or `operational`) and the position in the tree |
| `completion`, `ghost`, `dropdown`, `hint`, `explanation` | Completion: contents, order, count, and help texts |
| `dirty`, `content`, `viewport`, `template` | Unsaved state, candidate text, displayed text |
| `error`, `status`, `errors`, `warnings` | The last command's result, and validation issues |
| `timer` | Whether a commit confirmation is counting down |
| `file`, `key` | A file in the test directory, or an entry in the daemon's store |

`key` exists because configurations and change files live in the store:

```
expect=key:path=file/active/test.conf:contains=65001
expect=key:path=file/active/test.conf.change.alice:absent
```

### Waits

`wait=validation`, `wait=ms:100`, `wait=timer:drain` and `wait=timer:expire`. The last one lets a test watch a confirmed commit time out and revert.

## Headless Simulation

`headlessModel` (`headless.go`) wraps the same `cli.Model` the terminal runs:

```go
type headlessModel struct {
    model   cli.Model
    editor  *cli.Editor
    store   storage.Storage
    pending []pendingTick
    ...
}
```

It sends messages to `model.Update()` and applies the commands that come back. A session test builds its editor with `cli.NewSessionEditor`, the constructor used for SSH sessions, against one simulated daemon shared by every session in the test.

### Timers

Timers declare themselves, so a slow command on a loaded machine is not mistaken for one. The model returns a `cli.TimerMsg` for work that waits, and only that runs in the background. Every other command runs to completion before the next step:

```go
func (hm *headlessModel) processCmd(cmd tea.Cmd) {
    if cmd != nil {
        hm.processMsg(cmd())
    }
}
```

Before each expectation, `settleWait()` waits for a pending validation, so a test never reads the state from before the check.

Asynchronous work is thus classified by declaration, not by how long it takes.

## Test Execution

1. Parse the file and compute the time budget.
2. Create a temporary directory, write the embedded files, refuse a path that leaves the directory.
3. Create one store and one simulated daemon.
4. Run the steps in the order written.
5. Close every model, and fail the test if closing fails.

A cooperative wait stops at the deadline. A command that blocks cannot be interrupted in-process, so the native suite runs each test in a process it can kill. A timeout saves the goroutine stacks to a file.

## Test Organisation

| Directory under `test/editor/` | Files | Covers |
|--------------------------------|-------|--------|
| `session/` | 59 | Concurrent editing, conflicts, drafts, resume, confirmed commit |
| `lifecycle/` | 49 | Commit, rollback, load, discard, exit |
| `completion/` | 47 | Commands, fields, values, ordering |
| `commands/` | 40 | set, delete, show, compare, history |
| `validation/` | 19 | Refusals, boundaries, hints |
| `pipe/` | 15 | grep, head, tail, format |
| `navigation/`, `workflow/` | 13 each | Moving in the tree, multi-step edits |
| `mode/` | 3 | Switching modes |
| top level | 3 | Single cases |

## Example: Commit Isolation

From `test/editor/session/commit.et`, shortened. Two users edit, one commits:

```
session=alice:user=alice,origin=local
input=type:text=set bgp session asn local 65001
input=enter

session=bob:user=bob,origin=ssh
input=type:text=set bgp router-id 5.6.7.8
input=enter

session=alice
input=type:text=commit now
input=enter
expect=dirty:false
expect=status:contains=1 change(s) applied
expect=key:path=file/active/test.conf:contains=65001
expect=key:path=file/active/test.conf:not-contains=5.6.7.8

session=bob
expect=dirty:true
```

## Limits

- **State is not pixels.** `viewport` checks the text of the content area. Colours, wrapping and the position of the dropdown on a real terminal are not covered here.
- **The daemon is simulated.** Nothing proves that a committed change reaches the network. The `.ci` tests and the labs do that.
- **An empty result can mislead.** A test that expects no completion would also pass if the command tree failed to load. The harness refuses to start with an empty tree for that reason.

## Comparison With freeRtr

freeRtr has interactive features too: a command line with help and completion (`userReader.java`, `userHelp.java`), and a full-screen editor (`userEditor.java`) that the configuration-mode command `editor` opens on the current section.

What it lacks is a way to test them. A `.tst` file can type into a router with `send`, wait for text with `read`, and send one raw character with `char`. In the 4,530 files, 395 use `send`, 132 use `read` and 5 use `char`. Those five are interop tests (SSH, TACACS+, RADIUS, DNS) and one for virtual device contexts, not tests of the interface.

| Aspect | Ze `.et` | freeRtr `.tst` |
|--------|----------|----------------|
| Scope | One editor, possibly several sessions | One or more routers |
| Runs | The model in a Go process | Router processes connected by UDP |
| Asserts | Model state and stored data | Ping results, counters |
| Question answered | Does the editor behave? | Does the network work? |
| Dependencies | None | Java, and images for interop tests |

The two formats do not compete. The Ze layer that matches `.tst` is the interop labs, described in [12-testing.md](12-testing.md).

## Assessment

The approach works because Bubble Tea keeps the interface in one model with one update function, so a test can drive it directly. It would be hard to add to a design that writes to the terminal as it goes.

Its best use is in the sessions directory. Conflicts between two users are awkward to reproduce by hand, and a 40-line file does it exactly.
