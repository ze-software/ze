# Output Formatting

A command that answers with DATA sends that answer through the pipe pipeline,
whether you're poking around interactively or scripting against ze. This page
covers how that answer is rendered and delivered: the output formats, a
persistent default, the stable contract for scripts, the offline `ze pipe`,
saving an answer, and column order. Choosing which data you see (zooming into a
branch, expanding depth, narrowing, filtering, sorting and choosing columns) is
taught in the CLI guide, [Reading command output](../../guides/cli/index.md#reading-command-output).

Which operators a given command owes is a property of that command, not of the
language: `ze help command '|' json` publishes the list per command, and an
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

`text` and `table` lay out records, lists, nested summaries and the
orientation that fits the terminal as the CLI guide describes
([Start with the bare command](../../guides/cli/index.md#start-with-the-bare-command),
[Fit the screen](../../guides/cli/index.md#fit-the-screen-transpose-vertical-and-wide)).
Structured formats (`json`, `yaml`, `ndjson`, `raw`) never change with
terminal width or depth.
<!-- source: internal/component/command/pipe_table.go -- tableStyle.renderRecord, tableStyle.renderList -->
<!-- source: internal/component/command/pipe_table_layout.go -- tableStyle.renderTableMatrix, tableStyle.renderAutoFitMatrix, tableStyle.renderTransposedMatrix, tableStyle.renderVerticalBlocks, summarizeMap, summarizeSlice -->

The choice persists for the session via the `ze.cli.format` setting; it can
also be set permanently through YANG config.

<!-- source: internal/component/cli/model_keys.go -- handleSetCLIFormat, cliFormatLeafPath -->
<!-- source: internal/component/command/pipe.go -- ze.cli.format env registration, configuredDefault -->

### Picking a format inline

Append a format operator to one command, shell-like:

```
show bgp peer | table
show bgp peer | json compact
```

A chain takes one format operator: `json`, `ndjson`, `table`, `text`, `yaml`
or `raw`. Two together are rejected.

### The operator list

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
byte for byte, so it is the stable contract for a script. A `show` answer that
holds rows is one JSON object with the rows under a named key, beside any
totals, as in `show interface`'s `{"interfaces": [...]}` or `show bfd`'s
`{"sessions": [...]}`:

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
behavior.
<!-- source: internal/component/command/pipe.go -- decodePipeJSON, applyJSON, applyNDJSON -->
<!-- source: internal/component/command/format.go -- formatNumber, writeScalar -->
<!-- source: internal/component/iface/show_interface.go -- showInterfaceEnvelope -->
<!-- source: internal/component/bfd/cmd/bfd.go -- handleShowBFD -->

Ze's own tooling uses the same operator. Completion, the runtime command tree
and the live dashboard each parse an exec-channel answer. Each asks for it
through one helper, rather than composing the pipe itself.

<!-- source: internal/component/cli/sshclient/client.go -- RawCommand, ExecCommandRaw -->

### The offline way: `ze pipe`

Scripts and pipelines outside an interactive session apply the same
operators to any captured JSON via `ze pipe`:

```
ze show host | ze pipe table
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
show bgp peer | json | save /tmp/peers.json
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

[Download the asciicast recording](../../assets/demos/config-views.cast?v=1bf7ab4c04) · [Plain-text transcript](../../assets/demos/config-views.txt?v=50dfd3fb49)

Recorded with Ze dev-26.51.50 on macOS and Linux using Ze recorder. Duration: 1 minute 53 seconds.

```console
$ ze config show router.conf bgp peer transit-a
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
`| select`, `| hide` and `| fill` change that order for one answer
([Choose the columns](../../guides/cli/index.md#choose-the-columns-select-hide-and-fill)).

`show bgp peer` declares the order an operator reads a peer in, and
`ze help command "show bgp peer" '|' json` prints it whole under `column-orders`. The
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

Commands under `show bgp` declare an order, and so do subjects such as
`show interface`, `show bfd` and `show vpn ipsec`, and some commands under
`show config`, `show data`, `show env`, `show schema` and `show yang`. Two
channels write them: Go compiled into the daemon, and a plugin's startup
message. Each declaration is an operator judgment about what leads, so a
command takes one as somebody makes that judgment.
`ze help command "<path>" '|' json` answers what one command declares, and it
reads the two channels together.

<!-- source: internal/component/command/column_order.go -- RegisterColumns, ColumnsForCommand -->
<!-- source: internal/component/command/pipe_table.go -- tableStyle.orderKeys, bestColumnOrder -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerColumns -->
<!-- source: internal/component/iface/cmd/show_interface.go -- init -->
<!-- source: internal/component/iface/show_interface.go -- NewShowInterfaceQuery -->
<!-- source: internal/component/bfd/cmd/bfd.go -- handleShowBFD -->
<!-- source: internal/component/ike/cmd/show_ipsec.go -- handleShowVPNIPsec -->
<!-- source: internal/component/command/answer_shape.go -- RegisterPluginShapes -->
