# Help and Completion Systems

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

Both projects complete and explain commands in context, from different sources.
freeRtr builds a level graph of help entries in code and matches words against it
by prefix. Ze walks YANG: one tree for configuration, one for operational
commands, plus a catalogue of pipe operators. freeRtr prints help as text on a
plain terminal. Ze draws ghost text, a menu and an explanation box in a TUI.

Paths are relative to `src/org/freertr/` for freeRtr and to the repository root
for Ze.

---

## freeRtr: The Level Graph

### userHelp and userHelpData

`user/userHelp.java` (1387 lines) keeps a flat list of entries. Each one is a
node of a directed graph:

```java
class userHelpData {
    private int[] data;           // levels that may follow, -1 = end of command
    protected int level;          // level this entry belongs to
    protected String command;     // keyword, or <placeholder>, or [placeholder]
    protected String description;
    protected boolean variable;   // placeholder
    protected boolean complete;   // dynamic expansion of a placeholder
}
```

`data` holds level numbers, so an entry can go on to any level, including its own
or an earlier one. That is how repeated and optional clauses are written.

### Building the Graph

```java
hl.add(null, false, 2, new int[]{3}, "line", "disconnect line");
hl.add(null, false, 3, new int[]{-1}, "<name:lin>", "name of line");
```

The second argument marks an experimental command: its description is prefixed
with `!!!EXPERiMENTAL!!!`, and it is hidden unless `cfgAll.buggy` is set.

A search for `add(` calls with this argument shape finds about 10,000 across the
source tree. The graph is not built once. `userConfig.getHelping()` is called for
every config prompt (`user/userLine.java`), so it always matches the current
submode and the current objects.

### Dynamic Expansion

A placeholder can name a type, as in `<name:vrf>`. When `expand` is set, `add()`
also adds one `complete` entry for each existing object:

```java
if (a.equals("vrf")) {
    for (i = 0; i < cfgAll.vrfs.size(); i++) {
        cfgVrf ntry = cfgAll.vrfs.get(i);
        // ...
        userHelpData res = d.copyBytes();
        res.command = ntry.name;
        lines.add(res);
    }
    return;
}
```

`add()` handles 41 such types, among them `ifc`, `vrf`, `rtr`, `acl`, `rm`,
`rpl`, `pl`, `trk` and `lin`. Each is its own block.

### Matching

`whereAm()` takes the line one word at a time. For each word it asks
`nextWords()` for the entries allowed at this level, then `matchStr()` for the
best one, and builds the "repaired" line with every keyword written in full.

`matchStr()` compares case-insensitively and answers one of:

| Result | Meaning |
|--------|---------|
| index | One keyword starts with the typed word, or a placeholder accepts it |
| -2 | Two or more keywords match equally: ambiguous |
| -3 | No keyword matches the whole typed word |

Keywords win over placeholders. A placeholder accepts any text and is not type
checked here. This matching is what makes `sh int` work, and
`userExec.repairCommand()` uses it before dispatch.

### Error Messages

```java
return getBarkBack("ambigous command, try " + s + "?");       // spelling as in source
return getBarkBack("incomplete command, try " + cmd + " ?");
return getBarkBack("type " + r.command + " to " + r.description);
return getBarkBack("invalid command, try " + cmd + " ?");
```

`getBarkBack()` adds the optional "client bullying" quote (see report 11).

### Menus Over the Same Graph

`menu exec`, `menu show` and their siblings (`user/userMenu.java`, July 2026)
reuse the same graph. The screen lists what `userHelp.getHelp()` answers for the
line typed so far, Tab takes the selected word, and Enter runs the command once
it is complete. It shows how far a single help source can go.

---

## Ze: Completion from YANG

### Configuration Completer

`internal/component/cli/completer.go` holds only what is shared and fixed. The
candidate tree is an argument, so one completer serves many sessions:

```go
type Completer struct {
	schema   *yang.Resolved
	registry *yang.ValidatorRegistry // for ze:validate completions
	// caches for backend paths, enum summaries and the value schema
}

func (c *Completer) Complete(tree *config.Tree, input string, contextPath []string) []Completion
```

`NewCompleter()` takes the schema that `yang.DefaultLoader()` resolves once per
process. An unresolved schema is an error, not an empty completer.

`Complete()` dispatches on the first word: `set`, `delete`, `activate`,
`deactivate`, `insert`, `rename`, `copy`, `edit`, `show`, `option`, `discard`,
`resume` and `commit` each have their own completion. A first word that matches a
schema child is also offered as `set <child>`.

What it offers after a path:

- schema children, enum values with their own summaries, type hints such as
  `<ip-address>`
- existing list keys, and enumeration keys not yet configured
- entries a reference may name, judged by the same check commit runs
- values a plugin suggests, which never restrict what may be typed

Nodes marked `ze:backend` are hidden when the active backend is not listed, for
configuration and for operational commands alike.

### The Completion Record

```go
// internal/component/cli/contract
type Completion struct {
	Text, ShortHelp, Description, Type, Group string
	Suggested                                 bool
}
```

`Type` is `command`, `keyword`, `value`, `list-key`, `hint`, `search`, `error`,
or, from the operational tree, `pipe` and `selector`. `Group` sorts pipe
operators into `view`, `filter`, `shape` and `format`.

### Operational Completer

`CommandCompleter` (`completer_command.go`) wraps `command.TreeCompleter`
(`internal/component/command/completer.go`). The tree comes from the YANG command
modules and plugin registrations, and the daemon supplies runtime arguments:
peer names, or the plugins `request plugin restart` can take.

After a pipe, the completer offers only operators the command accepts, then their
arguments: field names after `| select`, `| hide`, `| where` and `| sort`, keys
and values after `| limit`. The catalogue behind it is `pipe_catalog.go`.

### Ghost Text, Menu, Explanation

- **Ghost text** (`Completer.GhostText`): the rest of the word when one candidate
  matches, or the common prefix of several.
- **Menu** (`renderDropdownBox`): a bordered box above the prompt with names only.
  Arrow keys move the selection; the second message line shows its summary whole.
- **Explanation box**: `?` on a highlighted candidate, or Tab on a complete
  command, opens the long YANG `description`. A command without one says so.

Every command and key therefore has two texts, a one-line `ze:help` summary and a
long `description`, bounded at 96 characters and 4096 bytes
(`internal/component/command/node.go`).

### Search and Shells

- In configuration mode, `/` searches the candidate as set lines. Each word is a
  prefix, in order: `/a r` finds `asn remote` lines. At most 50 results
  (`internal/component/cli/model_search.go`).
- `internal/plugins/completion/` generates completion for bash, zsh, fish and
  nushell, so `ze show ...` completes from the operator's own shell. A search of
  freeRtr's `src/` and `misc/` for shell completion scripts found none.

---

## Comparison

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| Source | `add()` calls in code | YANG modules and registrations |
| When built | At each prompt | Schema once per process; candidate read per call |
| Matching | Unique prefix, runs abbreviated | Prefix filter for completion; dispatch needs whole words |
| Live values | 41 object types | List keys, references, daemon-side arguments |
| Type check while typing | No, in the handler | Yes, for configuration values |
| Backend filtering | None found | `ze:backend` on config and commands |
| Help display | Aligned text, `<cr>` at the end | Menu, summary line, explanation box |
| Inline preview | None | Ghost text |
| Pipe completion | Same list after every command | Per command, with fields and keys |
| Config search | `section` and `include` filters | `/` search over the candidate |
| Shell completion | None | bash, zsh, fish, nushell |
| Dumb terminals | Works anywhere, serial included | Needs an ANSI terminal; `ze cli -c` for the rest |

### Where freeRtr's Design Helps

**Abbreviations.** An IOS operator types `sh ipv4 bgp 1 sum` and it runs. Ze
refuses anything but whole words, so a pasted or remembered abbreviation fails.

**Any syntax.** The graph can express loops and optional clauses in any order. Ze
needs YANG extensions (`ze:modifier`, `ze:inherit`) for some of these shapes.

**No second language.** Help, handler and emitter sit in one Java class. A Ze
command spans a YANG module, a registration and a handler.

### Where Ze's Design Helps

**One source.** The same schema gives completion, validation, help and the web
editor. In freeRtr the help tree and `doCfgStr()` are written separately.

**Earlier refusals.** A value outside its type is refused as it is typed, with
what the leaf accepts and a corrected command. freeRtr's placeholders accept any
text until the handler runs.

**Per-command pipes.** An operator that cannot act on an answer is not offered,
and is refused by name if typed.

### Scaling

freeRtr rebuilds its lists at each prompt, which is cheap in absolute terms and
keeps them current. Ze pays at start, when it resolves every module, and then
walks only the part of the tree the line names. Neither cost was measured here.
