# 09 - Output Formatting and Filter Pipelines

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

Both projects let the operator slice, sort and reformat the output of a show command with `|`. freeRtr has 34 filters. Ze has 29 catalogue operators, plus per-command filters and aliases. The main difference is what the pipe carries: **freeRtr filters lines of text, Ze filters records**. Each has filters the other lacks, listed below.

Paths are relative to `src/org/freertr/` for freeRtr and to the repository root for Ze.

## freeRtr: Formatting on the Line

### Table Modes

`user/userFormat.java` (1098 lines) is the table builder. Most tabular output goes through it: a handler creates one with a separator and a header, then adds rows.

```java
userFormat res = new userFormat("|", "user|state|idle|from|since");
res.add("" + cur);
```

The mode is a property of the terminal session, applied when the table is rendered:

| `tableMode` | Output |
|-------------|--------|
| `raw` | Fields and separators, no alignment |
| `normal` | Space-padded columns (the default, `execTables` in `user/userLine.java`) |
| `table` | Borders |
| `fancy` | Double-line borders |
| `json`, `csv`, `html` | Machine formats |

It is set per line with `exec tablemode <mode>`. JSON, CSV and HTML therefore come from the same rows as the human table, but the values are the strings the table shows.

### Colour and Boxes

`colorMode` has five values: `normal`, `header`, `rainbow`, `zeroes`, `prompt`. `rainbow` cycles six colours along each line with a shift per row. `zeroes` gives `0`, `o`, `O`, `3` and `@` random colours.

`boxerMode` has 15 values, from `normal` and `simple` to `cowsay`, `santa` and `cat`. It wraps output in ASCII art. It is there for fun.

### The Filter Pipeline

`user/userReader.java` splits the line at ` | ` and applies the filters in turn to a list of lines:

```java
private boolean doPutArr(List<String> lst, userFormat.colorMode color, boolean boxed) {
    lst = doFilterList(lst);
    // for each remaining filter: setNfilter(); lst = doFilterList(lst);
```

The `mode` enum has 35 values, one of which is `raw` (no filter). That makes 34 filters, reached through 42 keywords because some have a regex spelling:

| Group | Keywords |
|-------|----------|
| Keep or drop lines | `include`, `exclude`, `begin`, `end`, `section`, and `reginc`, `regexc`, `regbeg`, `regend`, `regsec` |
| Same, keeping the header | `hinclude`, `hexclude`, `hbegin`, `hlast`, `hreginc`, `hregexc`, `hregbeg` |
| Slice | `first`, `last` |
| Columns | `sort`, `revsort`, `padsort`, `repsort`, `uniq`, `hide` |
| Aggregate | `count` (lines, words, characters), `summary` (sum, average, min, max per column) |
| Config structure | `headers`, `level`, `delset`, `ccode`, `csv`, `html`, `xml` |
| Text | `remove`, `linenumbers`, `hacked`, `boxed` |
| Delivery | `redirect`, `pastebin`, `viewer`, `nomore` |

Notes:

- Plain `include` is a small language of its own: `filter2reg()` turns a space into `.*` and `|` into an alternative. `reginc` takes a full regular expression that must match the whole line.
- The pipe `csv`, `html` and `xml` filters convert a config hierarchy. For a table, set the table mode.
- There is no `json` filter: JSON is a table mode only.
- A pipe is split on ` | ` with no quoting, so a filter text cannot contain that sequence.

```
show ipv4 bgp 1 uni dat | include 10.0 | sort prefix | first 20
```

### Columns and Paging

- The last column is not padded in `normal`, `table` and `csv` modes.
- The `-=[more]=-` pager accepts Enter, Space or `f` (next), `b` (previous page), `/` (search forward), `?` (help) and `q`.

## Ze: Operators over Structured Answers

### One Tree, Many Views

Every `show` answers a data tree, and the pipe layer shapes it. The formats are renderings of that tree, not separate code paths:

```
show bgp peer                                     # text, fitted to the terminal
show bgp peer | table
show bgp peer | json
set cli format yaml                               # for the rest of the session
```

The default is `text`. It can be set per session, in configuration (`environment cli format default`) or with `ze cli --format`. An explicit pipe always wins.

### The Operator Catalogue

`internal/component/command/pipe_catalog.go` declares each operator once, with its argument, what a repeat means and which answers it applies to. The parser, completion, `ze pipe help --json` and the generated page all read it.

| Group | Operators |
|-------|-----------|
| Format | `text`, `table`, `json`, `ndjson`, `yaml`, `raw` |
| View | `status`, `summary`, `get`, `depth`, `recursive` |
| Filter | `where`, `match`, `exclude`, `count`, `first`, `last` |
| Shape | `sort`, `select`, `hide`, `fill`, `resolve`, `origin`, `transpose`, `vertical`, `wide` |
| Delivery | `save`, `log`, `no-more` |

```
show bgp peer | where state == established | sort uptime desc | select name uptime
show host | get cpu
show interface | limit name eth0 | extensive
```

- `where` compares fields with `==`, `!=`, `<`, `>` and `~` (regular expression), and understands numbers and durations.
- `match` is a case-insensitive substring test on a row's values.
- `resolve` and `origin` add reverse DNS and ASN data to declared address fields.
- `save` is refused where the daemon expands the chain (SSH exec, `ze cli -c`, web), so it cannot write on the router with the daemon's rights.

An operator that has nothing to act on is refused by name. `| count` over a single document is an error, not `1`.

### Filters That Run in the Daemon

Commands declare their own operations: `| limit <key> <value>` and their own `first`, `last`, `count`, `match` or `summary`. These reach the handler before rows are produced. `show rib bgp | first 20` stops the walk at 20 rows. A freeRtr filter always sees the finished text, so the whole table is built first (`exec riblines`, 8192 by default, bounds how much of a table is shown).

Aliases name a chain: `show host | cpu` is `show host | get cpu`. External plugins can declare aliases and operations for their own commands (`internal/component/command/alias.go`, `pipe_filter_plugin.go`).

### The Editor's Own Pipes

Configuration mode has a second, smaller set, in `showPipeFilters` (`internal/component/cli/completer.go`):

| Operator | Effect |
|----------|--------|
| `blame`, `changes [all]`, `errors`, `history` | Authorship, pending changes, issues, revisions |
| `compare [committed\|saved\|rollback N\|<user>]` | Diff with `+`, `-` and `*` markers |
| `format tree\|config` | Blocks or set lines |
| `active`, `inactive`, `implied` | Filter by activation, or show implied config |
| `match`, `head`, `tail` | Text filters on lines |

The two sets differ. The editor says `head` and `tail` and its `match` is case-sensitive. Operational mode says `first` and `last` and its `match` ignores case. An operator meets both in one session.

### Fitting the Screen

The viewport scrolls, so there is no pager. Tables that do not fit switch to a transposed or stacked layout instead of wrapping. Nested data past a depth limit is summarised (`roas: 482100 entries`). Outside a session, `ze show ... | ze pipe <operator>` applies the same operators to captured JSON.

## Architectural Comparison

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| Unit of work | Line of text | Record and field |
| Sort | On the text of a column, with a padded variant for numbers | Typed: number, duration, then string |
| Pushed into the command | No | `limit`, and overrides such as `first` |
| Machine output | `json`, `csv`, `html` table modes | `json`, `ndjson`, `yaml`, `raw` |
| Unsuitable operator | Runs on whatever text it gets | Refused by name |
| Quoting in a filter | None | Double quotes |
| Paging | `-=[more]=-` with search | Scrolling viewport |
| Extending | Enum value, keyword, case branch, help line | Catalogue entry, or a declaration by the command or plugin |

### What freeRtr Has and Ze Does Not

The catalogue and the editor's filter list hold none of these:

- **`section` and `headers`** on text. Ze's `show <path>` and `edit` need the path; `section` needs only a word.
- **`begin` and `end`**: from or up to a match.
- **`uniq`** by column.
- **Column statistics.** freeRtr's `summary` gives sum, average, minimum and maximum of every numeric column. Ze's `summary` is a compact view of a subject: same word, different job.
- **CSV, HTML and XML** output.
- **`pastebin`**, and a `redirect` that works on the router.
- **`linenumbers`**, and colour modes for scanning wide tables.

### What Ze Has and freeRtr Does Not

- Field comparisons (`where`), column selection in a chosen order (`select`), zoom into a branch (`get`, `depth`).
- YAML and NDJSON, and a format switch inside one pipe.
- Reverse DNS and ASN lookup as an operator on any address field.
- A published contract per command (`ze help command '|' json`).

## Trade-offs

| Concern | freeRtr | Ze |
|---------|---------|-----|
| Works on any output | Yes, everything is lines | Only on answers with the right shape |
| Precision | Depends on how the text looks | Works on declared fields |
| Large tables | Built in full, then filtered | Can stop early where the command declares it |
| Quick arithmetic | `summary` in place | Export JSON and compute elsewhere |
| Predictability | One filter set in exec and config mode | Two sets, exec and editor, that differ |
| Maturity | Long in use | Feature files say `experimental` |

freeRtr's approach has one lasting virtue: a filter never fails to apply, because everything is text. Ze gives that up for typed operators and early termination.
