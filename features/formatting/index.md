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
object renders vertically as key-value rows so wide single-item answers fit the
terminal, while multi-item lists render as columnar tables.
<!-- source: internal/component/command/pipe_table.go -- tableStyle.renderRecord, tableStyle.renderList -->

The choice persists for the session via the `ze.cli.format` setting; it can
also be set permanently through YANG config.

<!-- source: internal/component/cli/model_keys.go -- handleSetCLIFormat, cliFormatLeafPath -->
<!-- source: internal/component/command/pipe.go -- ze.cli.format env registration, configuredDefault -->

### Piping inline

Append `| <operator>` to a command that answers with data, shell-like:

```
show bgp peer | table
show bgp peer | json compact
show bgp rib | match established
show bgp peer | first 5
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
[`pipe-operators.generated.md`](https://github.com/ze-software/ze/blob/main/docs/features/pipe-operators.generated.md). It is the list to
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
`ssh <host> 'show bgp peer'` gets the format `environment cli format
default` names. A program that parses the answer wants the data behind that
rendering, and it must not change the day an operator changes the default.

`| raw` is how the second caller asks. It answers the command dispatcher's JSON
byte for byte, so it is the stable contract for a script:

```
ssh ze-host 'show bgp peer | raw'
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
behaviour.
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
ze show bgp peer | ze pipe match established
ze show bgp peer | ze pipe count
ze show bgp peer | ze pipe yaml
ze show bgp peer | ze pipe first 5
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

### Demo: Render one configuration for humans and automation

Show one BGP peer as hierarchical blocks and set commands, round-trip between both with identical canonical output, then compose match and count over Ze's plugin registry.

[Download the asciicast recording](../../assets/demos/config-views.cast?v=d6617d0c82) · [Plain-text transcript](../../assets/demos/config-views.txt?v=9f1109a1a7)

Recorded with Ze 26.11.20 on macOS and Linux using Ze recorder. Duration: 1 minute 57 seconds.

```console
$ ze config show router.conf bgp peer transit-a
attach process bgp-rib {
    receive [ update state refresh ]
    send update
}
connection {
    local ip 192.0.2.1
    remote ip 192.0.2.2
}
session {
    asn {
        local 65000
        remote 65001
    }
    family ipv4/unicast {
        prefix maximum 1000000
    }
}
$ ze config migrate format set router.conf 2>/dev/null | ze pipe match 'bgp peer transit-a'
set bgp peer transit-a attach process bgp-rib receive [ update state refresh ]
set bgp peer transit-a attach process bgp-rib send update
set bgp peer transit-a connection local ip 192.0.2.1
set bgp peer transit-a connection remote ip 192.0.2.2
set bgp peer transit-a session asn local 65000
set bgp peer transit-a session asn remote 65001
set bgp peer transit-a session family ipv4/unicast prefix maximum 1000000
$ cmp -s $STATE/router.set $STATE/roundtrip.set && echo 'canonical output: identical'
canonical output: identical
$ ze show plugin list | ze pipe match flowspec
bgp-nlri-flowspec             FlowSpec NLRI encoding/decoding ...
ddos-flowspec                 DDoS FlowSpec/RTBH responder: upstream mitigation with leak-probe clear ...
flowspec-firewall             Translates BGP FlowSpec routes into nftables firewall rules ...
$ ze show plugin list | ze pipe match flowspec | ze pipe count
{"count":3,"pipe":[{"op":"count"}]}

Hierarchical and set syntax are alternate presentations of the same parsed configuration. Converting to set syntax and back produces identical canonical set commands. The standalone formatter composes the same match and count operators for shell pipelines.
```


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

### Choosing the columns: `| display` and `| fill`

A nineteen-column table answers many questions at once. `| display` cuts it to
the question you asked:

```
show bgp peer | display state name
```

Those two columns render, in that order, and no other column does. Press Tab
after `| display` and the CLI offers the field names the command declared.

`| fill` brings the rest back, behind what you displayed:

```
show bgp peer | display state | fill          # then the command's own order
show bgp peer | display state | fill alpha    # then by field name
show bgp peer | fill alpha reverse            # every column, reverse by name
```

| Written | The remaining columns come back |
|---------|--------------------------------|
| nothing | not at all |
| `fill` | in the order the command declares, and by name when it declares none |
| `fill alpha` | by field name, whatever the command declares |
| `fill ... reverse` | in the same way, flipped |

The two operators are independent. `| display` names the fields that lead, and
`| fill` says what happens to the ones it did not name. With no `| display`
every column is a remaining column, so `| fill alpha` sorts the whole table.
A nested record that holds none of the fields you displayed is kept whole, in
the command's own order: `show bgp | display peers` keeps every peer column,
and each row still leads with the peer's address.

Each takes one type of argument, and that is deliberate: `| display` takes field
names, `| fill` takes keywords. A token that is a field name in one position and
a keyword in another is a token you cannot complete and cannot read.

A third way was removed on 2026-08-19. `| fill overall` ordered the columns by
the width they render at, and that width is known only after every cell of the
whole answer has been rendered, so the first row could not be written until the
last had been read. A streamed answer cannot do that. `overall` is now refused
by name, and `| fill` and `| fill alpha` are unaffected.

**`| display` reaches `| json`, `| ndjson` and `| yaml`. `| fill` does not.**
Which fields to answer with is a question you asked out loud, so a program gets
the answer you asked for. The sequence of JSON keys carries no meaning for a
program, so it stays alphabetical.

```
show bgp peer | display state name | json     # two fields per peer
```

<!-- source: internal/component/command/pipe_columns.go -- parseDisplay, parseFill, applyDisplaySelect -->
<!-- source: internal/component/command/pipe_table.go -- tableStyle.orderKeys, fillKeys -->

### A name for a chain: pipe aliases

Some selections are worth a name. `show bgp` answers its aggregate
fields and its peer rows side by side, and an operator usually wants either the
rows alone or a compact view of both:

```
show bgp | peers      # the complete peer rows, as a table
show bgp | summary    # router and table counters, and a compact session table
```

Each is a name for a `| display` you would otherwise type in full. `| peers` is
`| display peers`. `| summary` names the router and table aggregates and the
session columns of each peer row: state, peer state, reason, up/down time,
message counters, queue depths and prefix counts. Press Tab after the pipe
character and both are offered beside the operators.

An alias is fixed at registration, which keeps it readable:

- It takes no argument. `| peers established` is refused by name.
- It never stands for another alias, so what you see is one substitution.
- It is expanded before the command runs, so `| json`, `| text` and every other
  format carry it.

A plugin names an alias for its own commands too. The BGP RPKI plugin declares
`summary` on `show bgp rpki`, so the counters come back without the cache server
rows:

```
show bgp rpki             # the counters and one row for each cache server
show bgp rpki | summary   # the counters alone
```

`command help "show bgp rpki"` lists the aliases a command answers to, with the
chain each one stands for.

A plugin's alias is registered in the daemon, and one client does not read it.
`ze cli` with no command argument runs its own copy of the interactive model and
expands the chain itself. A plugin's alias comes back there as
`pipe error: unknown pipe operator: summary`, and Tab does not offer it. Use
`ze cli -c "show bgp rpki | summary"`, or the interactive session a plain ssh
client reaches. The aliases built into Ze itself, `| summary` and `| peers` on
`show bgp`, resolve in every client.

<!-- source: internal/component/command/alias.go -- RegisterAliases, RegisterPluginAliases, AliasesForCommand -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerAliases -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- overviewCommand, summaryAliasExpansion -->
<!-- source: internal/component/cli/model_mode.go -- executeOperationalCommand -->

### Command-specific filters

Some commands extend the generic set with their own filter vocabulary,
handed to the command's own handler rather than applied to its answer. `show bgp
rib`, for example, adds:

| Filter | Description |
|--------|-------------|
| `received` / `advertised` (`sent` is another spelling) / `sent-received` | Select the Adj-RIB-In side, the Adj-RIB-Out side, or both (the default) |
| `candidates` | Select accepted BGP paths and local origination contributions. A local row identifies the destination to which its origination applies |
| `limit peer <selector>` | Narrow to routes for matching peer(s) |
| `family <afi/safi>` | Filter by address family |
| `prefix <pattern>` | Filter by prefix |
| `covering <address>` / `exact <prefix>` | Received routes whose prefix contains the address, or of exactly that prefix |
| `detail <prefix-or-address>` | Show the available paths, the learned-path decision and advertised peers for an exact prefix or the longest match for an address |
| `path <pattern>` (`aspath` is another spelling) | Filter by AS path |
| `regexp <expression>` | Match an RE2 expression against space-separated decimal ASNs. A plain underscore matches a boundary |
| `cidr-only` | Select IPv4 unicast prefixes whose lengths differ from their natural IPv4 class masks |
| `community <value>` | Filter by standard community |
| `community-list <name>` / `as-path-list <name>` | On `show bgp rib` and `show bgp peer rib`, select routes the named Ze policy list permits. These filters read candidates by default and also take the `received` scope |
| `match <pattern>` | An override of the generic `match`, with the generic's meaning: it keeps the routes whose row holds the pattern as a case-insensitive substring of the row's values. The row is the one the command answers for the route, so every value it shows is searched (the direction on `show bgp rib`, the large and extended communities in the text the row shows) and nothing the row does not show |
| `count` | Count matching routes without serializing rows, an override of the generic `count` |
| `first <n>` / `last <n>` | Take first or last N routes, overrides of the generic `first` and `last` |
| `histogram` | Count routes by family and prefix length |
| `graph` | Answer the AS-path topology as `nodes` and `edges`; the text format draws it as a box diagram and `\| json` shows the structure. More than 100 ASes is refused: narrow it with a filter first |
| `reason` | Explain best-path selection (`show bgp rib best` only) |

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
already produced. A command filter stops it being produced. The `path`
pattern, with its `^` and `$` anchors, is described in the
[CLI guide](../../guides/cli/index.md#route-commands).

An override answers what its generic answers (`count` one object with an
integer `count`, `first N` at most N rows), so a script reads the same shape
either way. `show bgp rib protocol <protocol>` takes the same set without a
scope word, and `show bgp rib best` takes neither a scope word nor `covering`
and `exact`, and adds `reason`. `show command help "<command>"` lists every operation a command
takes after the pipe, each marked `generic`, `override`, `command` or `alias`.

<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- registerPipeFilters, ribScopeFilters, ribAttributeFilters, ribSourceFilters, ribRouteReducers, ribBestReducers -->
<!-- source: internal/component/bgp/plugins/rib/rib_topology.go -- graphTerminal, renderGraphText -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain, lookupFilter, validateDeclaredArgument -->
