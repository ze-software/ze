# Output Formatting

A command that answers with DATA sends that answer through the pipe pipeline,
whether you're poking around interactively or scripting against ze. One operator
set, three ways to use it: set a persistent default, pipe it inline, or apply it
offline to already-captured output.

Which operators a given command owes is a property of that command, not of the
language: `ze help command --json` publishes the list per command, and an
operator the command's answer cannot support is refused by name rather than
answered wrongly. A command whose answer is text or bytes, such as `show data
cat` returning the bytes of one stored file, declares the `blob` shape: it
prints the bytes unchanged, `| json` shows them inside an envelope that names
their encoding, and every row operator is refused by name.
<!-- source: internal/plugins/help/help_command.go -- pipeOperationsFor, daemonHandlesPath -->
<!-- source: internal/component/command/pipe.go -- validateDeclaredShape -->

### The simple way: set a default once

`set cli format <name>` in the interactive CLI picks a default so every
command already displays that way, with no piping needed at all:

```
set cli format table
set cli format          # shows the current default
```

| Format | Description |
|--------|-------------|
| `text` | Space-aligned columns and key-value rows, no box-drawing (default) |
| `table` | Box-drawing table and key-value boxes |
| `json` | Pretty-printed JSON |
| `yaml` | YAML output |
| `ndjson` | One compact JSON object per line |

In `text` and `table`, a record carrying scalar totals beside a nested list
(such as `show bgp`) prints the scalar key-value block first and each nested
list full-width below under its `<key>:` heading. A list containing a single
object renders vertically as key-value rows, while multi-item lists render as
columnar tables.

Default rendering stops at a bounded depth (depth `1` for multi-row tables and
depth `2` for a single vertical record) and prints compact summaries for deeper
objects and lists. Use `| depth <n>` (`1` to `64`) or `| recursive` to expand
deeper branches. When a terminal width is available, `text` and `table` switch
from horizontal columns to a transposed layout or stacked vertical blocks rather
than wrapping borders across lines. Use `| transpose`, `| vertical`, or `| wide`
to force an orientation. Structured formats (`json`, `yaml`, `ndjson`, `raw`)
never change with terminal width or depth.
<!-- source: internal/component/command/pipe_table.go -- tableStyle.renderRecord, tableStyle.renderList -->
<!-- source: internal/component/command/pipe_table_layout.go -- tableStyle.renderTableMatrix, tableStyle.renderAutoFitMatrix, tableStyle.renderTransposedMatrix, tableStyle.renderVerticalBlocks, summarizeMap, summarizeSlice -->

The choice persists for the session via the `ze.cli.format` setting; it can
also be set permanently through YANG config.

<!-- source: internal/component/cli/model_keys.go -- handleSetCLIFormat, cliFormatLeafPath -->
<!-- source: internal/component/command/pipe.go -- ze.cli.format env registration, configuredDefault -->

### Piping inline

Append `| <operator>` to a command that answers with data, shell-like:

```
show bgp | table
show bgp | json compact
show bgp rib | match established
show bgp | first 5
```

A chain takes one format operator: `json`, `ndjson`, `table`, `text`, `yaml`
or `raw`. Two together are rejected. Filter and display operators chain freely.

A value in double quotes is one argument, after a pipe as before it:
`show log recent | match "link down"` matches the two words together, and
`| match "error|warn"` matches the text `error|warn` rather than starting a
second operator. The quotes are removed. Inside them, `\"` and `\\` stand for
a quote and a backslash. Outside quotes a backslash is an ordinary character,
so `| match a\b` matches `a\b`. A quote left open is refused with its column.
<!-- source: internal/component/command/invocation_scan.go -- scanChain -->

The complete, current set is generated from the operator catalog:
[`pipe-operators.generated.md`](pipe-operators.generated.md). It is the list to
build a tool against, and `./le doc check all` fails when it and the product
disagree. That page carries every operator's name, class, argument, repetition
and description, so this page does not list them again. A second copy is how
five surfaces came to publish five different sets.

Three of its columns are worth reading before you build against it:

- **Class** says what the operator acts on. `acts on any answer` is owed by
  every command that reaches the pipe layer. `acts on rows` is owed only where
  the answer has rows, and is refused by name where it does not. `acts on a
  stream of updates` means something only while a command keeps answering.
- **Surface** says where the operator runs. `save` is `local process only`,
  because a chain the daemon expands would write on the daemon's filesystem.
- **Repeated** says what a second occurrence in one chain means: `applies again,
  in order` composes, `no effect` is idempotent, and `refused` is refused by
  name rather than silently answering the last one.

`resolve` and `origin` decorate a field the command DECLARES to hold an IP
address, and are refused over a command that declares none.

<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog, RenderOperatorReference -->
<!-- source: internal/component/command/pipe.go -- validateDeclaredShape, validateRepeats -->

A display operator changes how an answer is shown. A data operator changes what
the answer holds. The two are independent, so a display mode never suppresses a
data transform: `monitor traceroute | log` and `monitor ping | log` render
directly from hop and ping statistics rather than through `ApplyPipes`, and they
still apply `resolve` and `origin` to their legend addresses through the shared
`enrichAddr` helper.
<!-- source: internal/component/cli/model_enrich.go -- enrichAddr -->

### Scripting against the daemon: `| raw`

The SSH exec channel is two surfaces at once. An operator running
`ssh <host> 'show bgp'` gets the format `environment cli format
default` names. A program that parses the answer wants the data behind that
rendering, and it must not change the day an operator changes the default.

`| raw` is how the second caller asks. It answers the command dispatcher's JSON
byte for byte, so it is the stable contract for a script:

```
ssh ze-host 'show bgp | raw'
```

`| json` is a renderer, not this. It unwraps a single-key object holding an
array, so `{"commands": [...]}` reaches the caller as a bare `[...]`.

JSON numbers retain their exact value through pipe decoding, row selection,
metadata injection and address enrichment. `json` and `ndjson` emit integer
fields as numbers, including `9007199254740993` (2^53 + 1) and
`18446744073709551615` (the largest uint64), without float64 rounding or quotes.
The same integers render in full decimal form in `yaml`, `table` and `text`.
This guarantee applies to inline pipes, streamed records and `ze pipe` stdin;
it cannot recover precision already lost by an upstream producer.

Formatting still unwraps single-key array wrappers where documented. Malformed
JSON or trailing content is never accepted as one complete JSON value: format
operators pass it through, while line-oriented fallbacks keep their existing
behavior.
<!-- source: internal/component/command/pipe.go -- decodePipeJSON, applyJSON, applyNDJSON -->
<!-- source: internal/component/command/format.go -- formatNumber, writeScalar -->

Ze's own tooling uses the same operator. Completion, the runtime command tree
and the live dashboard each parse an exec-channel answer. Each asks for it
through one helper, rather than composing the pipe itself.

<!-- source: internal/component/cli/sshclient/client.go -- RawCommand, ExecCommandRaw -->

### The offline way: `ze pipe`

Scripts and pipelines outside an interactive session apply the same
operators to any captured JSON via `ze pipe`:

```
ze show host cpu | ze pipe table
ze show bgp | ze pipe match established
ze show bgp | ze pipe count
ze show bgp | ze pipe yaml
ze show bgp | ze pipe first 5
```

`ze pipe` reads stdin (up to 256 MB), applies the pipe chain given as
arguments, and writes the result to stdout. It reads the same catalog. `| log`
is refused there, by name, because it needs a command that keeps answering;
`| no-more` is accepted and does nothing, because paging belongs to a live
session. Standalone input carries no declaration, so `| resolve` and `| origin`
walk every field whose value parses as an address rather than the declared ones.

`ze pipe help` lists every operator, split into the three classes below.

<!-- source: cmd/ze/ze_core_pipe.go -- runPipe, pipeUsage -->

### Asking the product: `ze pipe help --json`

Do not hand-copy the operator list into a tool. `ze pipe help --json` answers
the whole language, and it is generated from the same table the parser reads,
so it cannot fall behind:

```
ze pipe help --json
```

Each entry carries the operator's `name`, its `class`, the `shapes` of answer
it acts on, whether it takes an `arg`, what a second occurrence in one chain
means (`repeat`), and a one-line `description`.

The three classes are the contract:

| Class | Meaning |
|-------|---------|
| `global` | acts on the answer whatever it holds. Every command that reaches the pipe layer owes these |
| `data` | acts on rows or fields, so a command owes it only where its answer has them |
| `stream` | acts on a SEQUENCE of answers, so it means something only where a command keeps answering. `log` is the one operator in it, and a one-shot command refuses it by name |

`shapes` names the answer shapes the operator applies to, using the same words
the answer head uses on the wire: `doc` for one document or one value, `map`
for rows that describe themselves, `tab` for rows read against declared column
names. `blob` names text or bytes read as they are, which no answer head
writes: a `blob` command's answer travels in a `doc` head.

<!-- source: cmd/ze/ze_core_pipe.go -- printPipeCatalogJSON -->
<!-- source: internal/component/command/pipe_catalog.go -- pipeCatalog -->

### Saving an answer: `| save <path>`

`| save` writes the answer to a file and passes it through, so the terminal
still shows it:

```
show bgp | json | save /tmp/peers.json
```

It writes the answer you are looking at, wherever `| save` sits in the chain.
A chain that names no format has the configured default appended to its end, so
a save applied in place would write the dispatcher's JSON rather than what the
terminal showed.

The file is created readable by its owner alone (`0600`), because an answer can
carry peer addresses, keys and topology. The write is atomic: a failure leaves
the destination as it was rather than truncated.

**`| save` works where your own process runs the chain**: an interactive
session, the monitors, and `ze pipe`. An interactive session is the one surface
a shell redirect cannot reach, because the answer is drawn to a terminal and
never reaches a pipe.

**It is refused over `ze cli -c`, an SSH exec channel and the web**, by name.
The daemon expands the chain on those surfaces, so the file would be written on
the daemon's filesystem, with the daemon's privileges, at a path the caller
chose. Redirect the output from your shell there; that already works.

<!-- source: internal/component/command/pipe_save.go -->

### Configuration presentation

Configuration uses the same separation between data and presentation. Operators
can inspect compact hierarchical blocks, while automation can consume one complete
`set` path per line:

```bash
ze config show router.conf bgp peer transit-a
ze config migrate format set router.conf
```

`ze config migrate format hierarchical` converts set syntax back to blocks.
Rendering both forms back to canonical set syntax provides a presentation-neutral
comparison.

<!-- source: internal/component/config/cli/cmd_show.go -- path-scoped hierarchical view -->
<!-- source: internal/component/config/cli/cmd_migrate.go -- set and hierarchical rendering -->

<!-- terminal-demo: config-views -->

### Column order

`| table` and `| text` put a command's columns in the order the command
declares, and every column it does not name after those, alphabetically. A
command that declares nothing renders every column alphabetically, as before.

`show bgp` declares the order an operator reads a peer in, and
`ze help command "show bgp" --json` prints it whole under `column-orders`. The
columns come in the order you read a peer in:

- which peer the row is about
- whether the session is up, and why it last went down
- what the session carries
- the counters you reach for only when something is wrong

`| json`, `| ndjson` and `| yaml` keep their alphabetical keys. A program reads
those three, and key order carries no meaning for a program.

A column is never hidden. Ordering decides where a key renders, never whether
it renders. A field you do not see in the order the command declared is still
in the table, after the declared ones.

Commands under `show bgp` declare an order, and so do some commands under
`show config`, `show data`, `show env`, `show schema` and `show yang`. Two
channels write them: Go compiled into the daemon, and a plugin's startup
message. Each declaration is an operator judgment about what leads, so a command
takes one as somebody makes that judgment. `ze help command "<path>" --json`
answers what one command declares, and it reads the two channels together.

<!-- source: internal/component/command/column_order.go -- RegisterColumns, ColumnsForCommand -->
<!-- source: internal/component/command/pipe_table.go -- tableStyle.orderKeys, bestColumnOrder -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerColumns -->
<!-- source: internal/component/command/answer_shape.go -- RegisterPluginShapes -->

### Choosing the columns: `| select`, `| hide`, and `| fill`

A nineteen-column table answers many questions at once. `| select` cuts it to
the question you asked, and `| hide` drops specific columns and keeps the
rest in declared order:

```
show bgp | select state peer
show bgp | hide router-id local-ip
```

With `| select`, those named columns render in that order, and no other column
does. Press Tab after `| select` or `| hide` and the CLI offers the field names
the command declared.

`| fill` brings the rest back, behind what you selected:

```
show bgp | select state | fill          # then the command's own order
show bgp | select state | fill alpha    # then by field name
show bgp | fill alpha reverse           # every column, reverse by name
```

| Written | The remaining columns come back |
|---------|--------------------------------|
| nothing | not at all |
| `fill` | in the order the command declares, and by name when it declares none |
| `fill alpha` | by field name, whatever the command declares |
| `fill ... reverse` | in the same way, flipped |

The two operators are independent. `| select` names the fields that lead, and
`| fill` says what happens to the ones it did not name. With no `| select`
every column is a remaining column, so `| fill alpha` sorts the whole table.
A nested record that holds none of the fields you selected is kept whole, in
the command's own order: `show bgp | select peers` keeps every peer column,
and each row still leads with the peer's address.

Each takes one type of argument, and that is deliberate: `| select` and `| hide`
take field names (including dot paths such as `attributes.local-pref`), and
`| fill` takes keywords. A token that is a field name in one position and a
keyword in another is a token you cannot complete and cannot read.

A third way was removed on 2026-08-19. `| fill overall` ordered the columns by
the width they render at, and that width is known only after every cell of the
whole answer has been rendered, so the first row could not be written until the
last had been read. A streamed answer cannot do that. `overall` is now refused
by name, and `| fill` and `| fill alpha` are unaffected.

**`| select` and `| hide` reach `| json`, `| ndjson` and `| yaml`. `| fill` does not.**
Which fields to answer with is a question you asked out loud, so a program gets
the answer you asked for. The sequence of JSON keys carries no meaning for a
program, so it stays alphabetical.

```
show bgp | select state peer | json     # two fields per peer
```

<!-- source: internal/component/command/pipe_columns.go -- parseSelect, parseHide, parseFill, applySelect, applyHide -->
<!-- source: internal/component/command/pipe_table.go -- tableStyle.orderKeys, fillKeys -->

### Filtering, sorting, zooming, and standard views

Generic data operators filter, sort, and zoom into structured answers without
per-command code:

```
show bgp | get peers | where peer-state == established | sort uptime desc
show bgp | exclude idle | count
show bgp | status
show bgp | summary
```

- `| get <field[.sub]>` extracts a nested object, list, or scalar and re-roots
  it at depth `0` so row operators act directly on it.
- `| where <field> <op> <value>` keeps matching rows using `=`, `==`, `!=`,
  `~` (case-insensitive RE2 regex), `>`, `<`, `>=`, or `<=`, with numeric and
  duration comparisons when values parse as numbers or durations.
- `| exclude <text>` drops rows matching a case-insensitive substring (the
  negation of `| match <text>`).
- `| sort <field> [asc|desc]` performs stable numeric, duration, or string
  sorting and places rows missing the field last.
- `| status` and `| summary` are standard overridable views across structured
  commands. Commands without an override get the generic flat document view.

<!-- source: internal/component/command/pipe_tree_ops.go -- applyGet, applyStatus, applySummary -->
<!-- source: internal/component/command/pipe_where_sort.go -- applyWhere, applyExclude, applySort -->

### A name for a chain: pipe aliases and standard view overrides

Some selections are worth a short name. `show bgp` answers its aggregate
fields and its peer rows side by side:

```
show bgp | peers      # the complete peer rows, as a table (alias for select peers)
show bgp | summary    # router and table counters, and a compact session table (declared override)
```

`| peers` is a pipe alias that expands to `| select peers`. `| summary` is a
standard catalog operator that `show bgp`, `show bgp rib`, `show bgp rpki`,
`show bgp rs`, `show bgp irr`, and `show bgp healthcheck` override in their
handlers. On `show bgp`, the override returns the router and table aggregates
plus the compact peer session table. On
`show bgp rpki`, the override returns the seven validation counters directly and
skips serializing `cache-servers`:

```
show bgp rpki             # the counters and one row for each cache server
show bgp rpki | summary   # the seven counters alone
```

An alias is fixed at registration, which keeps it readable:

- It takes no argument. `| peers established` is refused by name.
- It never stands for another alias, so what you see is one substitution.
- It is expanded before the command runs, so `| json`, `| text` and every other
  format carry it.

`show command help "<command>"` lists every operation a command answers to,
marked `generic`, `override`, `command`, or `alias`. A custom alias declared by
a plugin is registered in the daemon and resolves over `ze cli -c` and SSH
sessions.

<!-- source: internal/component/command/alias.go -- RegisterAliases, RegisterPluginAliases, AliasesForCommand -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerAliases -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, projectSummaryPeerRow -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- pipeDecls, handleCommandWithPipes, summaryCommand -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_command.go -- showRPKICommand, overviewCommand -->
<!-- source: internal/component/cli/model_mode.go -- executeOperationalCommand -->

### Command-specific filters

Some commands extend the generic set with their own filter vocabulary,
handed to the command's own handler rather than applied to its answer. `show bgp
rib`, for example, adds:

| Filter | Description |
|--------|-------------|
| `received` / `advertised` (`sent` is another spelling) / `sent-received` | Select the Adj-RIB-In side, the Adj-RIB-Out side, or both (the default) |
| `candidates` | Select accepted BGP paths and local origination contributions. A local row identifies the destination to which its origination applies |
| `best` / `reason` | Select the winning best path for each prefix, and explain best-path selection (`\| best \| reason`) |
| `adj-rib-in` / `pre-policy` | Select raw Adj-RIB-In routes or pre-import retained routes from `bgp-adj-rib-in` |
| `status` / `summary` | Show RIB or Adj-RIB-In status (`\| status`) or compact RIB totals (`\| summary`) |
| `limit peer <selector>` | Narrow to routes for matching peer(s) |
| `limit family <afi/safi>` | Narrow by address family |
| `limit prefix <pattern>` | Narrow by prefix text |
| `limit covering <address>` / `limit exact <prefix>` | Received routes whose prefix contains the address, or of exactly that prefix. Combine with `\| recursive` (or `\| depth 2`) to attach route provenance, learned-path selection, and advertised peers |
| `limit path <pattern>` / `limit regexp <expression>` | Narrow by AS path pattern or bounded RE2 expression over space-separated decimal ASNs |
| `limit community <value>` | Narrow by standard community |
| `limit community-list <name>` / `limit as-path-list <name>` | Select routes that the named Ze policy list permits. These filters read candidates by default and also take the `received` scope |
| `limit protocol <name>` | Narrow to received routes stored for one protocol RIB (such as `bmp`) |
| `cidr-only` | Select IPv4 unicast prefixes whose lengths differ from their natural IPv4 class masks |
| `match <pattern>` | An override of the generic `match`, with the generic's meaning: it keeps the routes whose row holds the pattern as a case-insensitive substring of the row's values. The row is the one the command answers for the route, so every value it shows is searched (the direction on `show bgp rib`, the large and extended communities in the text the row shows) and nothing the row does not show |
| `count` | Count matching routes without serializing rows, an override of the generic `count` |
| `first <n>` / `last <n>` | Take first or last N routes, overrides of the generic `first` and `last` |
| `totals` | Count distinct destinations and individual matching paths |
| `histogram` | Count routes by family and prefix length |
| `graph` | Answer the AS-path topology as `nodes` and `edges`. The text format draws it as a box diagram and `\| json` shows the structure. More than 100 ASes is refused: narrow it with a filter first |

These are parsed and validated the same way as generic pipes, but handed to
the command as its declared operations before it runs, rather than filtering
output afterward. The command line is never rewritten: typing one as an
argument (`show bgp rib received count`) is refused with the pipe form as the
fix. A command filter comes before the first generic operator:
`show bgp rib | table | limit peer 10.0.0.1` is refused with the reordered line, and
`count`, `first`, `last` or `match` typed after a generic operator runs as the
generic over the answer in hand. `show bgp rib | limit peer 10.0.0.1 | count` counts only that peer's
routes in the RIB iterator. It does not serialize every route and count the
answer. Both kinds run in the daemon. A generic pipe filters what the command
already produced. A command filter stops it being produced. The `limit path`
pattern, with its `^` and `$` anchors, is described in the
[CLI guide](../guide/cli.md#route-commands).

An override answers what its generic answers (`count` one object with an
integer `count`, `first N` at most N rows), so a script reads the same shape
either way. `show bgp rib | limit protocol <protocol>` rejects scope words,
and `show bgp rib | best` rejects scope words and `limit covering` / `limit exact`,
and accepts `reason`. `show command help "<command>"` lists every operation a command
takes after the pipe, each marked `generic`, `override`, `command` or `alias`.

<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- registerPipeFilters -->
<!-- source: internal/component/bgp/plugins/rib/rib_topology.go -- graphTerminal, renderGraphText -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, lookupFilter, validateDeclaredArgument -->
