# CLI Output Design, Data Trees, and Pipe Philosophy

This page explains how Ze organizes operational command output and why Ze uses a
Nushell-inspired, simpler pipe model. Read this page before you design a `show`
or `monitor` command, change a response payload, or add a pipe operator.

Other CLI pages own adjacent contracts. `command-verbs.md` sets the verb axis.
`command-namespacing.md` sets object roots and offline flags.
`root-namespace-grammar.md` documents the `R1` to `R11` grammar gates. This page
owns how data is shaped, rendered on a terminal, and filtered through pipes.

## The objective

An operator uses `show` commands during outages and daily maintenance. Two goals
govern every design choice on this surface:

1. **The bare command prints what an operator needs by default.** Running
   `show bgp peer`, `show bgp rpki`, `show interface`, or `show host` with no pipe
   MUST print a clean, screen-fitting overview. Pipes exist for narrowing,
   comparing, drilling deeper, and scripting, never to repair unreadable default
   output.
2. **One data model serves both humans and programs.** Every command returns
   structured records rather than pre-formatted text. Humans read the data
   through `| text` and `| table` on any terminal width. Scripts read the exact
   same data through `| json`, `| yaml`, `| ndjson`, or `| raw`.

The JSON that `| json` and `| ndjson` print, and the JSON any pipe operation
writes after them, keeps `<`, `>` and `&` as those characters, so a usage line
reads `request cache expire <id>` as its owner wrote it. Go's encoder escapes
them for HTML by default; the pipe layer turns that off in its one encoder.
`| raw` is the dispatcher's own bytes and is not re-encoded.

An answer whose only key holds a list is printed by `| json` as that list,
and by `| ndjson` as one line per element: `show rib nexthop`, which the
system RIB answers as `{"next-hops": [...]}`, prints as the bare row array.
An envelope that carries anything beside its list (counters, pipe metadata)
keeps every key, and `| raw` keeps the envelope. `ze cli --format json` sends
the format as `| json`, so a script reading it gets the same shape.

An answer whose envelope holds one list of rows beside other keys (such as
counters) prints through `| ndjson` in one shape at every size: one JSON line
per row, followed by one last JSON line holding every other key of the envelope
(`{"routes-total":300,...}`). An answer with zero rows prints that last line
alone. Rejected rows from record collapse (`errors`) print one per line rather
than making the envelope a two-list document, while a document holding two
lists or folded display metadata (`| first 5 | ndjson`) stays one line. An
operation that works on the printed lines (`| ndjson | count`,
`| ndjson | last 1`) reads the rows alone, never the trailing counters line.
<!-- source: internal/component/command/render_records.go -- RenderRecordsWithOptions, writeScalarsLine -->
<!-- source: internal/component/command/pipe.go -- applyJSON, applyNDJSON, applyNDJSONForChain, ndjsonEnvelope, unwrapSingleKeyArray -->
<!-- source: internal/component/cli/client/main.go -- commandWithFormat -->

<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog, AnswerShape -->
<!-- source: internal/component/command/pipe.go -- marshalPipeJSON, encodePipeJSON -->

## Why one rich data tree beats fragmented subcommands

A command tree fragments when authors invent a new subcommand for each view or
nested field. That pattern produces dozens of sibling paths that read the same
state: one per peer view, one per RPKI table, one per host section. Ze keeps
one subject per state and makes each view a pipe over it.

Fragmentation hurts operators and code in four ways:

- Operators must memorize whether a modifier sits before `|`
  (a `detail` subcommand) or after `|` (`show bgp | summary`).
- Views cannot compose. A separate health subcommand cannot combine
  with peer narrowing or custom column selection.
- Sibling handlers drift in shape and key names. One handler can emit `peers`
  as a list with `address`, while a sibling emits `peers` as an IP-keyed map.
- Every new presentation view adds a new YANG node, wire method, handler, and
  help entry instead of reusing the pipe engine.

<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerShapes, registerBgpPipes, registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, buildBgpOverviewResponse -->

The target architecture replaces fragmented views with **one rich, logically
nested data tree per subject** (`plan/records/ruling-cli-structured-tree-and-pipes.md`,
2026-12-07). Each subject owns its full operational state tree:

- `show bgp` owns the speaker figures and totals beside `peers[]`, every
  configured peer's row, and declares `| summary` (the speaker header above a
  compact table of every configured peer) and `| status` (the health check).
  `show bgp peer` answers the peer rows themselves, a list, so pipes act on the
  rows; each row holds its identity (`address`, and the configured peer under
  `name`), state, counters, `capabilities`, `statistics`, `timers`,
  `messages`, and the lazy `history` and `session-facts`. `| capabilities`
  and `| statistics` are short names for a `| select` over the row.
- `show bgp rpki` owns validation settings, session and record totals,
  `cache-servers[]`, `roas[]`, and `aspas[]`, each reached by a pipe over
  `show bgp rpki`.
- `show rib` owns the unified control-plane routing table (Loc-RIB candidates
  and protocol providers such as `show rib bgp`, `show rib ospf`, `show rib isis`,
  `show rib bmp`, `show rib static`, and `show rib connected`), direction views,
  best-path views, and summaries under uniform `| limit <key> <value>` filters.
- `show host` owns host overview fields alongside `cpu`, `memory`, `nics`,
  `storage`, `thermal`, `dmi`, `kernel`, and `platform`.

## How to structure a command payload so pipes work

Data must be structured to allow filtering before the renderer formats it. Follow five payload
rules for every `show` and `monitor` command:

| Rule | Requirement | Why |
|------|-------------|-----|
| **Named envelope** | Wrap rows in a top-level object with a named list key (`{"peers": [...]}`). Return a bare array only when the subject is the row list itself and holds no aggregate: `show bgp peer` answers its peer rows as a list (`docs/architecture/api/commands.md`, Design decisions, the second 2026-12-14 row), so the command declares answer-shape `tab` and every element is a row object. | Aggregates and summary scalars sit beside the list key and row readers keep working. A subject that is the list has no aggregate to carry, and its pipes act on the rows with nothing to re-root. |
| **List of rows with identity field** | Store collections as JSON arrays where each item carries its own identity field (`address`, `name`, `id`, `prefix`). Never use a map keyed by identity. | Row operators (`\| where`, `\| sort`, `\| select`, `\| limit`) address fields by name and stream cleanly. |
| **Siblings for aggregates** | Place summary totals (`peers-configured`, `peers-established`, `vrp-count`) as top-level scalar siblings beside the list key. | `\| text` and `\| table` render scalars above and the list full-width below. `\| summary` selects totals cleanly. |
| **One vocabulary per subject** | Use the same kebab-case field name across every view of a subject. Never rename `address` to `peer`, `description` to `group`, or `next-hop` to `nexthop`. | A pipe chain written for one view works identically on every narrowed or expanded view of that subject. |
| **Declare metadata once** | Register `answer-shape` (`tab`, `map`, `doc`, `blob`), human-first `column-orders`, `address-fields`, and any table cells (`RegisterTableCells`) alongside the command. | Operators get logical column order, Tab completion after `\| select` and `\| where`, up-front operator checks, `\| resolve`/`\| origin`, and one readable cell where a human reads several fields as one, while every structured format keeps the fields apart. |

<!-- source: internal/component/command/pipe_table.go -- tableStyle.renderRecord, tableStyle.renderList -->
<!-- source: internal/component/command/pipe_table_layout.go -- tableStyle.renderTableMatrix, tableStyle.renderAutoFitMatrix, tableStyle.renderTransposedMatrix, tableStyle.renderVerticalBlocks, summarizeMap, summarizeSlice -->
<!-- source: internal/component/command/answer_shape.go -- RegisterShape, RegisterAddressFields -->
<!-- source: internal/component/command/column_order.go -- RegisterColumns -->
<!-- source: internal/component/command/commandtest/payload_contract.go -- bareRowListRefusal -->

Order declared columns in the sequence an operator reads a row:

1. **Identity** (`address`, `name`, `prefix`, `id`)
2. **Health and state** (`state`, `status`, `uptime`, `state-reason`, `last-error`)
3. **Primary operational numbers** (`remote-as`, `routes-received`, `routes-accepted`, `routes-sent`, `rx-packets`, `tx-packets`)
4. **Secondary diagnostic fields** (timers, flags, internal counters)

## Depth-limited rendering, nested summaries, and lazy evaluation

Putting all of a subject's data in one rich tree creates two risks. The renderer
can print unreadable tables inside table cells. The handler can also serialize
huge collections such as 500,000 RPKI ROAs on a bare command. Depth limiting
and lazy evaluation prevent both.

### Default depth limit and nested summaries

Default rendering stops at a bounded nesting depth (depth `1` for tables, depth
`2` for a single vertical record). Deeper fields hold nested objects or nested
tables. For those fields, the renderer prints a **compact summary** instead of
a nested table or raw JSON blob:

```text
validation-enabled   true
aspa-enabled         true
sessions             2/2 established, 2 synced
vrp-count            482100
aspa-records         1420

cache-servers:
address        port  state        synced  version  details
192.0.2.10     3323  established  true    1        serial 412, timers 3600/600/7200
192.0.2.11     3323  established  true    1        serial 412, timers 3600/600/7200

roas:   482100 entries (use | get roas or | roas)
aspas:  1420 entries (use | get aspas or | aspas)
```

Operators expand nested data in two explicit ways:

- **Expand inline by depth:** `| depth <n>` expands nested objects and tables up
  to level `<n>`. `| recursive` removes the depth cap and expands all nested
  branches.
- **Zoom into one branch:** `| get <field>` (or a short command alias such as
  `| roas`, `| aspas`, `| capabilities`, `| history`) extracts that nested
  object or table and re-roots it at depth `0`. Because the branch sits at
  depth `0`, it renders full-width and every row operator (`| limit`, `| where`,
  `| match`, `| exclude`, `| sort`, `| count`, `| first`, `| transpose`) acts
  directly on its rows.

An answer whose bare text must show values below the depth limit registers its
own text drawing instead (`docs/architecture/api/commands.md`, "A drawing for an
answer: the registered text renderer"): `show config diff` prints each changed
leaf as `~ path: old -> new`, where the summary would print the pair as
`2 fields`.
<!-- source: internal/component/config/cli/config_data.go -- renderConfigDiffText -->

### Lazy server-side evaluation for heavy collections

Heavy child collections (such as `roas` in `show bgp rpki` or full FSM history
in `show bgp peer`) MUST NOT serialize hundreds of thousands of rows when the
operator runs the bare command. The handler reads the parsed command-owned pipe
operations before it builds the response:

- On a bare command, the handler emits summary metadata for heavy branches
  (count, sync state, or summary object) and skips row materialization.
- When the chain zooms into that branch (`| get roas`, `| roas`) or requests
  `| recursive`, the handler materializes only the selected branch and applies
  any server-side `| limit <key> <value>` filter before serialization.

<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, renderDepthInOps -->
<!-- source: internal/component/command/pipe_filter.go -- PipeDepth, PipeGetPaths -->

## Horizontal screen-width fitting and table orientation

Scrolling down a terminal is easy. Wrapping wide tables horizontally breaks
column alignment and makes output unreadable. Human formats (`| text` and
`| table`) therefore adapt layout to the width of the screen that shows them. Structured formats
(`| json`, `| yaml`, `| ndjson`, `| raw`) keep their exact shape.

| Orientation | Shape | When Ze uses it |
|-------------|-------|-----------------|
| **Horizontal table** | Fields across the top, one item per row | Default whenever the full column width fits the terminal width |
| **Transposed table** | Items across the top, fields down the left | Automatically when horizontal columns overflow but items fit side by side. With one item, this produces a vertical key-value block |
| **Stacked vertical blocks** | One key-value block per item, stacked down the screen | Automatically when both horizontal columns and side-by-side items overflow the terminal width |

That screen is the terminal stdout is connected to. When stdout is a pipe, it is
the terminal the command was typed at, so `ze thanks | more` fits the screen as
`ze thanks` does. A pipe is not taken as a sign of a script: a padded table has
spaces inside its values and nothing marking an empty one, so a script cannot
split it and reads `| json` or `| ndjson` instead. Filter rows with `| match`
inside Ze rather than `grep`, which sees one line of a stacked block. With no
terminal at all (cron, CI) or with stdout sent to a file, the width is unknown
and the table stays horizontal at full width; `| wide` asks for that layout
anywhere.
<!-- source: internal/core/cliio/width.go -- ScreenWidth -->

A value longer than the room beside its field name wraps at its spaces, and its
later lines align under the first. A word longer than the room, such as a URL,
is never cut.
<!-- source: internal/component/command/pipe_table_layout.go -- tableStyle.wrapValue -->

An example of flipped columns and rows for three peers on a narrow screen:

```text
                edge1        edge2        edge3
address         192.0.2.1    192.0.2.2    192.0.2.3
remote-as       65001        65002        65003
state           established  established  active
uptime          4d 02:15:00  1d 11:04:12  0s
capabilities    6 items      6 items      0 items
```

Operators override auto-fit with three explicit presentation pipes:

- `| transpose` forces items across the top and fields down the left. If the
  items are wider than the terminal, Ze prints them in width-fitted bands.
- `| vertical` forces one stacked key-value block per item.
- `| wide` forces standard horizontal columns without width-based flipping
  (useful with `| save` or wide displays).

<!-- source: internal/component/command/pipe_table.go -- tableStyle.renderRecord, tableStyle.renderList -->
<!-- source: internal/component/command/pipe_table_layout.go -- tableStyle.renderTableMatrix, tableStyle.renderAutoFitMatrix, tableStyle.renderTransposedMatrix, tableStyle.renderVerticalBlocks, summarizeMap, summarizeSlice -->

## A value never drives the terminal

A peer or a fleet device chooses some of the text an answer holds, and JSON carries a
control character escaped. `| text` and `| table` remove every control character of a
value but newline and tab before they print it. The structured formats keep the value as
it is.
<!-- source: internal/component/command/pipe_table.go -- terminalText, cellFromString -->
<!-- test: internal/component/command/pipe_table_control_test.go TestTableRemovesControlCharacters -->

## A cell shows the word the data holds

A human rendering may combine several fields into one cell, but it does not
respell a state name. A state name in `| text` or `| table` is the same
lower-case word the answer's field holds, so an operator can filter on exactly
what they read.

The state cell of `show bgp | summary` is the case in point. It takes the
Junos `State|#Active/Received/Accepted/Damped` form, and Junos capitalises the
state names (`Active`, `Idle`). Ze writes them in lower case, as the peer row's
`state` field holds them:

```text
address     remote-as  ...  state
192.0.2.1   65001      ...  -/10/8/0
192.0.2.2   65002      ...  disabled
192.0.2.3   65003      ...  active
```

`edge3` reads `active`, and `show bgp peer | where state == active` selects
it; a cell reading `Active` would name a value no filter matches. A session
that is not established shows its state name, with a reason in brackets when
there is one (`idle (<reason>)`). An administratively disabled peer reads
`disabled`. An established one shows its active, received, accepted and damped
route counts. Structured formats (`| json`, `| yaml`, `| ndjson`, `| raw`)
carry the separate fields, never the combined cell
(`docs/architecture/api/commands.md`, Design decisions, the fourth 2026-12-14
row).

The cell is the peer command's registered table cell
(`docs/architecture/api/commands.md`, "Per-command declarations"): anchored on
the `state` column, declared for the `| summary` view
of `show bgp` alone, it replaces the `peer-state`, `state-reason` and
`administrative-down` columns, while `routes-received`, `routes-accepted`,
`routes-sent` and every other field of the compact table stay their own
columns. `routes-received` is the routes a peer holds before import policy,
counted by the BGP engine's peer session; `routes-accepted` is the RIB's count
after it, and a count the RIB did not answer reads `-` in its position, never
`0` (`-/10/-/0`). Ze does not count a peer's active routes yet, so the active
position of the cell reads `-`, and the damped count is always `0`, because Ze
does no route flap damping. A configured peer with no session reads `idle`.

`| match` and `| exclude` search what the screen shows: on a chain that renders
`| text` or `| table`, `show bgp | summary | match disabled` keeps the peer
whose cell reads `disabled`, and `| match idle` no longer keeps it. On a chain
ending in a structured format they search the raw fields
(`show bgp | summary | match operator-shutdown | json`). A `| select` that
leaves out a field the cell reads (`| select name state`), or names a column it
replaces, shows the raw columns instead, so the raw `state` words read
`established`, `idle` and `active`.
<!-- source: internal/component/bgp/plugins/cmd/peer/state_cell.go -- registerTableCells, renderSummaryStateCell -->
<!-- source: internal/component/command/table_cell.go -- RegisterTableCells, tableCellSuppressed, projectTableRow -->
<!-- source: test/ui/show-bgp-peer-subject.ci -- show bgp summary headings and state cell -->
<!-- source: test/ui/pipe-stage2-operators.ci -- transpose and wide headings -->

## The pipe language: Nushell, but simpler

Ze's pipe pipeline carries structured records, inspired by Nushell, but omits
programming syntax (`$it`, closures, or sigils) so network operators learn the
whole language in minutes. Every generic operator lives in one catalog
(`internal/component/command/pipe_catalog.go`).

| Goal | Operator | Behavior | Status |
|------|----------|----------|--------|
| **Standard views** | `\| status`, `\| summary` | Subject health (`\| status`) and compact overview/totals (`\| summary`), replacing path-baked `status`, `summary`, and `brief` subcommands | Shipped (`show bgp`, `show rib bgp`, `show bgp rpki`, `show bgp rs`, `show bgp irr`, and `show bgp healthcheck` declare `status` and `summary` overrides, and so do the non-BGP subjects such as `show interface`, `show host`, `show ospf`, `show isis`, `show bfd`, `show vrrp`, `show vpn ipsec` and `show ddos`; subjects that keep counters add `\| statistics`, `\| counters` or `\| errors` the same way) |
| **Zoom into branch** | `\| get <field[.sub]>` | Extracts a nested object or table and re-roots it at depth `0` (short command aliases expand to it) | Shipped |
| **Depth control** | `\| depth <n>`, `\| recursive` | Expands nested structures to depth `<n>` or fully, overriding the default nested summary | Shipped |
| **Orientation** | `\| transpose`, `\| vertical`, `\| wide` | Flips columns and rows, stacks vertical cards, or disables auto-fit | Shipped |
| **Indexed server narrow** | `\| limit <key> <value>` | Narrows rows in the daemon or plugin before serialization on declared `PipeFilter.Keys` | Shipped |
| **Field-aware filter** | `\| where <field> <op> <value>` | Filters rows generically on any field. Accepts `=` and `==`, plus `!=`, `~`, `>`, `<`, `>=`, `<=` | Shipped |
| **Text search** | `\| match <text>`, `\| exclude <text>` | Case-insensitive substring include (`\| match`) or exclude (`\| exclude`) over row values, never field names; on a chain rendering `\| text` or `\| table`, over the row as it is rendered, a registered table cell's text in place of the fields it shows | Shipped |
| **Sort, slice, count** | `\| sort <field> [desc]`, `\| first <n>`, `\| last <n>`, `\| count` | Numeric/duration-aware sorting, head/tail slicing, and row count | Shipped |
| **Column shaping** | `\| select <fields...>`, `\| hide <fields...>`, `\| fill [alpha] [reverse]` | Selects columns (`\| select` replaced `\| display`), drops columns (`\| hide`), or appends remaining columns (`\| fill`) | Shipped |
| **IP enrichment** | `\| resolve`, `\| origin` | Adds reverse DNS or ASN/network fields on declared `address-fields` | Shipped |
| **Format and delivery** | `\| text`, `\| table`, `\| json`, `\| yaml`, `\| ndjson`, `\| raw`, `\| no-more`, `\| save <path>`, `\| log` | Universal rendering, paging, local atomic file write, and stream logging | Shipped |

<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog -->
<!-- source: internal/component/command/pipe.go -- applyMatch, applyCount, applyTake -->
<!-- source: internal/component/command/pipe_columns.go -- applySelect, applyHide, selectRecord -->
<!-- source: internal/component/command/pipe_tree_ops.go -- applyGet, applyStatus, applySummary -->
<!-- source: internal/component/command/pipe_where_sort.go -- applyWhere, applyExcludeShown, applySort -->

### Grouped Tab completion

After a pipe character, Tab orders candidates into four groups: command views and branches, filters and search, shaping and orientation, and formats.
Inside each group, candidates stay in alphabetical order, with command-owned views and aliases listed ahead of generic views in group 1.
After `| select`, `| hide`, `| get`, `| where`, `| sort`, and `| limit`, Tab suggests declared field or key names, comparison operators after `| where <field>`, and `desc` or `asc` after `| sort <field>`.
After a view (`| status`, `| summary`, `| count`, or a view of the command's own name), Tab offers only the operations the pipe partition accepts there: the catalog operations and the formats, never `| limit` or another operation of the command's own name, which the line would refuse (`docs/architecture/cli/command-completion.md`).

<!-- source: internal/component/command/completer.go -- pipeCompletionGroupForEntry, completePipeForCommand, completePipeArg, completeCommandFields, completeWhereArg, completeSortArg -->

### Why both `| limit` and `| where` exist

`| limit <key> <value>` runs inside the daemon or plugin **before** rows are
serialized. On a 1,000,000-route BGP RIB or a 500,000-entry RPKI ROA table,
server-side narrowing avoids serializing unwanted rows across the wire.

`| where <field> <op> <value>` runs generically over any command's row output
with zero per-command code. It supports equality (`=` and `==`), inequality
(`!=`), substring or regex match (`~`), and numeric/duration comparisons (`>`,
`<`, `>=`, `<=`). A command that has a fast index can override `where` and keep
the exact same syntax and answer shape.

### Why `| select` and `| get` are two operators

`| select <fields...>` keeps specific columns inside each row and preserves
the table structure (`show bgp peer | select name address state uptime`).
`| get <field>` descends into one nested object or list and makes that branch
the new root (`show bgp rpki | get roas | limit prefix 203.0.113.0/24`). Keeping
the two operations separate prevents ambiguity when a record holds both scalar
fields and nested lists.

### One word after a command: the default selector

The pipe form is the canonical spelling, and one word after a command is a
shorthand for it. A command can declare one default selector with its pipe
filters. It selects a `| limit` key or a `| first` count. When the selector
lists several keys, the dispatcher uses the first key that accepts the word.
The dispatcher rewrites the word into the pipe form before the handler runs.
<!-- source: internal/component/command/command_scope.go -- SelectByKey, SelectByFirstAccepting, SelectFirst -->

| Typed | Runs as |
|-------|---------|
| `show bgp peer Ze2` | `show bgp peer \| limit name Ze2` |
| `show bgp peer 127.0.0.2` | `show bgp peer \| limit ip 127.0.0.2` |
| `show interface eth0` | `show interface \| limit name eth0` |
| `show firewall group web-servers` | `show firewall group \| limit name web-servers` |
| `show l2tp session 7` | `show l2tp session \| limit id 7` |
| `show traffic control eth0` | `show traffic control \| limit name eth0` |
| `show log recent 50` | `show log recent \| first 50` |
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/command/tail_judgment.go -- CanonicalLine -->

A word that names a view the command registers, one of its pipe operations
or pipe aliases, runs that view, by the same rewrite into the pipe form:

| Typed | Runs as |
|-------|---------|
| `show bmp peers` | `show bmp \| peers` |
| `show l2tp statistics` | `show l2tp \| statistics` |

The word is judged in this order: a registered child command first, then a
view of the command, then the value of its default selector. A registered
child command wins over the word: `show pki certificate pem` is the `pem`
child, and a certificate named `pem` is `show pki certificate | limit name pem`.
A peer or an interface whose name is a view's name is reached with the full
pipe: `show interface | limit name summary`. Two words are refused with the
`| limit` form as the fix. A command that declares no default selector
refuses a word that names none of its views (`show l2tp listeners eth0`): the
refusal lists the command's views, so `show host bogus` names `cpu`, `kernel`
and the other sections, and its fix is the `| limit` form where the command
has `| limit` keys, else its first view in pipe form. Help
shows both spellings, and the pipe stays the canonical one in help and
documentation.

These are Thomas's two decisions of 2026-12-09, recorded as rows of the
`## Design decisions` table in `docs/architecture/api/commands.md`. The
dispatcher rewrites a lone view word into its pipe stage today, refuses a pipe
operation typed inside a longer line with the pipe form as its fix, and
rewrites or refuses every other word left after a command's declared grammar,
whatever the command declares (`command.CanonicalLine`, `commands.md`, "Every
route validates"): no word reaches a handler unless a leaf of the command
takes it.
<!-- source: internal/component/command/pipe_filter.go -- RegisterPipeFilters -->
<!-- source: internal/component/command/argbind.go -- ValidateArgs -->
<!-- source: internal/component/command/tail_judgment.go -- CanonicalLine -->

### One command for many protocols: protocol providers

A command its owner opens to protocol providers answers for every protocol
without naming one. Each protocol's plugin registers a provider on it, keyed
by the command and the protocol, and `| limit protocol <p>` (or the one word
`<command> <p>` its default selector rewrites to that stage) hands the whole
query to `<p>`'s provider. `show rib` is the command open to providers: its
owner, `sysrib`, opens it, IS-IS registers the `isis` provider on it
(`docs/architecture/isis/isis-13-cli-diag-interop.md`), and OSPF the `ospf`
provider, whose `| fast-reroute` view only a line selecting OSPF takes
(`docs/architecture/ospf/ospf-13-cli-diag-interop.md`).

The line, not the command path, decides what may follow a pipe. A line that
selects `<p>` reads one merged set: the command's own `| limit` keys and views
plus the keys (each with its value kind) and views `<p>`'s provider adds, and,
when the provider declares the address families it answers, `| limit family`
narrowed to them. A line that selects no protocol, or another one, reads the
command's own set, and a key or view only some provider declares is refused
naming the protocol that owns it, the fix being the line that selects it. The
partition, the `| limit` value judgment, Tab and `show command help` read that
one answer, so Tab never offers what the line would refuse; help lists each
provider's keys and views under its protocol, and so does the command catalog
(`ze help command | json`, the wiki and the website), each entry carrying the
protocol a line selects to reach it. The stages of that merged set
travel to the provider, less the one that selected it, and the provider
answers with the command's data format. Every other operation of the line,
one neither the command nor the provider declares (a generic the provider
did not override, a format), never reaches the provider: it runs over its
answer wherever the line's residual chain runs, in the dispatcher for a
caller that renders nothing, or in the surface that renders the chain itself
(the CLI, an SSH exec channel, the web surface, the editor), as over the
command's own answer.

What the command's envelope derives from its rows is written once, by the
command's owner. The owner registers a finisher beside the command it opens,
and the dispatcher hands it every provider's answer before any reader, pipe
operation or renderer sees one. `show rib`'s finisher, registered by `sysrib`,
adds the counters a provider did not write (`routes-total`, `prefixes-total`,
`routes-selected`; `docs/architecture/rib/unified-locrib.md`). A provider that
streams its rows, as a full BGP table does, therefore answers the counters of a
short table. The finisher counts the rows as they pass, so the counters describe
every row of the answer, whatever an operation after it selects: `show rib bgp |
first 5` prints five rows and the counters of the whole answer. A walk that
failed before its end states no counter, because a count of the rows that
arrived would read as the table's.
<!-- source: internal/component/command/provider_finisher.go -- RegisterProviderAnswerFinisher, ProviderAnswerFinisher -->
<!-- source: internal/component/plugin/dispatch/provider_finish.go -- finishProviderAnswer, finishedRecords -->
<!-- source: internal/component/sysrib/show_rib_finisher.go -- showRIBFinisher -->

The answer is the provider's, so it renders by the declarations of the
provider's hidden command, never by the command's: its shape, column orders,
table cells and address fields. The partition names that one
path (`pipePartition.renderCommand`: the hidden command on a line that selects
a provider, the command part on any other), and every reader takes it: each
renderer builds its table style from it, the residual `| resolve` and
`| origin` are bound to its address fields, the admission of the residual
chain judges against its shape and address fields, and Tab offers its column
names and the generics it admits. There is no fallback to the command's
declarations, so `show rib ospf | fast-reroute | resolve` names the OSPF
`backup`, which only `show ospf rib` declares as an address, and a provider
whose hidden command declares no address field gets `| resolve` refused.
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- Dispatcher.forwardToProvider, withoutProviderSelection -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, pipePartition.renderCommand, pipePartition.renderStyle -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.Dispatch, CommandContext.RendersResidualChain -->

The canonical line puts the protocol first. Every `| limit` stage narrows the
command's data before any view, so the order of the `| limit` stages changes
no answer, and the line reader moves a `| limit protocol <p>` stage typed
after other `| limit` stages to the front: `show rib | limit family
ipv4/unicast | limit protocol bgp` reads as `show rib | limit protocol bgp |
limit family ipv4/unicast`, as does `show rib bgp | limit family
ipv4/unicast`. Authorization then matches one prefix whatever order the
operator typed. The stage moves only past `| limit` stages: one typed after a
view or another operation stays where it was typed, for the refusal of a
`| limit` typed after a view that replaces the answer to judge, and two
protocols on one line are refused, since one provider answers a line. On a command no owner opened, nothing moves.

A second word after the protocol is refused and never run, whatever it names:
`show rib bgp received` is fixed as `show rib bgp | received`, the pipe form
of the view. The full order of these refusals is in
`docs/architecture/api/commands.md`, "Every route validates"; the registration
is in "Per-command declarations: what a command says about itself".
<!-- source: internal/component/command/provider_merge.go -- operationsForProtocol, readLineOperations, protocolFirstLine, lineOperations.familyRefusal, providerOperationEntries -->
<!-- source: internal/component/command/leftover_redirect.go -- providerWordRefusal -->
<!-- source: internal/component/command/protocol_provider.go -- RegisterProviderCommand, RegisterProtocolProvider -->

## Checklist for agents adding or updating a display command

Follow these rules whenever you add or change a `show` or `monitor` command:

1. **Attach to the existing subject tree first.** Do not add a subcommand for
   `status`, `summary`, `brief`, `detail`, `statistics`, `counters`, `errors`,
   `all`, or a nested section. Put the data in the parent subject's tree and
   expose a pipe view or branch instead.
2. **Make the bare output immediately useful.** Choose default fields and
   nesting depth so a human running the bare command sees the answer they need
   without horizontal wrapping.
3. **Use the uniform envelope.** Emit a top-level object with scalar summary
   fields beside a named JSON array of row objects, each carrying its identity
   as a field. A subject that is the row list itself, with no aggregate,
   answers the bare array of rows (the "Named envelope" rule above).
4. **Declare all metadata in registration.** Declare `answer-shape`, human-first
   `column-orders`, `address-fields` for IP addresses, `limit` keys
   (`PipeFilter.Keys`), and any short branch aliases. An answer with host
   addresses can also declare its prefix fields. Omit `address-fields` when
   the answer has only CIDR prefixes and identifiers. The `| resolve` and
   `| origin` operators need a host address.
5. **Keep heavy branches lazy.** Summarize large nested tables on bare calls and
   materialize rows only when selected by `| get` / branch alias or expanded
   with `| depth` / `| recursive`.
6. **Verify every alias and column against emitted JSON.** Write a test proving
   every declared column name, address field, and alias expansion matches the
   exact kebab-case keys the handler writes.
7. **Run the command and doc gates.** Run `./le cli grammar`,
   `./le cli catalog check`, and `./le doc check all`.
<!-- source: internal/component/command/pipe_operations.go -- genericAvailability -->
<!-- source: internal/component/command/pipe_resolve.go -- isIPAddress, resolveJSON -->
<!-- source: internal/component/command/pipe_origin.go -- originJSON -->

## Where the surface stands

Every operational family follows this model. The three grammar debt ledgers
that `./le cli grammar` reads (`displayMetadataDebt`, `displayPathDebt` and
`pipeNamingDebt`) hold no entry, BGP or otherwise: no `show` command is
excused from a named envelope, declared display metadata, the
subject-then-pipe grammar, or keyed `| limit <key> <value>` narrowing. An
exception is a grammar violation, never a ledger row.
<!-- source: internal/le/cli/grammar/displaydebt.go -- displayMetadataDebt, displayPathDebt, pipeNamingDebt -->

The operator-facing account of this model, task by task with examples, is the
CLI guide's [Reading command output](../../guide/cli.md#reading-command-output).
Output formats and scripting are in
[Output Formatting](../../features/formatting.md), and the complete operator
list is generated into
[pipe operators](../../features/pipe-operators.generated.md).

## See also

- `docs/architecture/api/commands.md` for the authoritative `## Design decisions`
  table, local-data routing, and pipe partitioning.
- `docs/architecture/cli/command-verbs.md` for the verb axis and read vs action
  selector placement.
- `docs/architecture/cli/root-namespace-grammar.md` for the `R1` to `R11` and
  `F1` to `F4` grammar feeders.
- `plan/records/ruling-cli-structured-tree-and-pipes.md` for Thomas's 2026-12-07
  rulings that established this model.
