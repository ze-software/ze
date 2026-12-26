# Pattern: CLI Command

Structural template for adding CLI commands to Ze.
Rules: `ai/rules/cli.md`. Architecture: `docs/architecture/cli/plugin-modes.md`.

**BLOCKING:** `ai/rules/cli.md` -- action keyword before identifier, IDs as strings.
Every command grammar must place the action keyword before any user-supplied identifier.
Read the grammar rule before designing any new command.

## Also Read

| Rule | When it applies |
|------|----------------|
| `ai/rules/cli.md` | Every command producing output MUST support all pipe operators. Its response payload MUST be structured data, never text a renderer already formatted, so `\| json`, `\| yaml` and `\| table` each render it |
| `docs/architecture/cli/output-and-pipes.md` | Explains one rich data tree per subject, default bare usability, depth-limited summaries, and horizontal screen-width auto-fit. Also defines the simpler Nushell-inspired pipes (`\| select`, `\| get`, `\| where`, `\| exclude`, `\| sort`, `\| hide`, `\| status`, `\| summary`, `\| limit`, `\| depth`, `\| recursive`, `\| transpose`). |
| `ai/rules/cli.md` | If the command emits JSON: kebab-case keys and the envelope conventions |
| `ai/rules/evidence.md` | If the command lists or enumerates things (help, show, status) |
| `ai/rules/goroutine-lifecycle.md` | If the command launches background work (monitor, streaming) |
| Full navigation: `ai/INDEX.md` | |

## Two Types of Commands

| Type | Location | When to use |
|------|----------|-------------|
| **Offline** | the owner package, e.g. `internal/component/<owner>/cli/` (or `internal/plugins/<owner>/cli/`, `internal/core/<owner>/cli/`) | Tools that don't need a running daemon (config, decode, validate, yang). The command lives with the component that owns the behaviour, not under `cmd/ze`. |
| **Online** | `internal/component/cmd/<verb>/` | Commands that interact with the running daemon via RPC |

**Command ownership (`ai/rules/plugins.md`):** a command's offline
CLI, root registration, daemon RPC, schema, and doctor check live in the package
that owns the behaviour. `cmd/ze` is the process entry point only -- it consumes
registrations and keeps no-owner / process-global commands (see the no-owner
allowlist). Removing an owner package removes all its commands with no dangling
node elsewhere.


## Ownership Check Before Grammar Work

Before changing any command syntax, answer two questions from source:

1. **Who owns the operation?**
   - Config tree mutation -> engine `set` / `delete`
   - Runtime operational action -> RPC/CLI command
   - Read/query -> `show ...`
2. **Which YANG module owns the command family?**
   - Find the existing `ze:command`
   - Find the matching `RPCRegistration`
   - Edit that same module unless a broader architectural move is explicitly intended

Do not do grammar cleanup before this ownership pass.
## Command Grammar

### Offline Commands

`ze <domain> <subcommand> [flags] [args]`

```
ze config set --dry-run config.conf bgp local-as 65000
ze bgp decode FFFF...
ze yang tree bgp
ze data list
```

### Online Commands (daemon)

The YANG tree defines the dispatch path. Display commands and action commands follow two distinct selector rules, enforced by static grammar rules `R10` and `R11` (`./le cli grammar`):

- **Display commands (`show`, `monitor`):** Stop at the subject with no item selector before the pipe. Bare `show <noun>` enumerates all items in lightweight form (`show interface`, `show l2tp session`); `show bgp peer` answers every peer's full row. Single-item narrowing uses a command-declared server-side pipe operation `| limit <key> <val>` naming its registered YANG key(s) (`PipeFilter.Keys`, autocompleted on Tab after `| limit `). Full detail uses declared server-side `| extensive` (`ArgNone`), never a `detail` subcommand. Static rule `R10` forbids mandatory item-selector leaves on visible `show`/`monitor` commands (exempting Class A computation inputs like `show route lookup <ip>` and `ze:modifier` groups).
- **Action commands (`request`, `create`, `delete`, `update`, `clear`, `send`, `set`, `debug`):** Keep their mandatory selector before the pipe, because an action has no answer to narrow and an omitted pipe must never turn a mutation into a wildcard. Typed-member actions introduce the selector with a keyword (`clear interface name <n> counters`, `request plugin restart name <n>`). Peer actions keep the peer selector positionally immediately after `peer` or `send bgp` (`request peer <sel> teardown`, `delete bgp peer <sel>`, `update bgp peer <sel> prefix`, `send bgp <sel> ...`). Action commands never declare `limit` or `extensive`.

Do not expose a user-facing `selector` keyword on any command.

#### Peer Selector Mechanism

- **Display peer commands** declare their `limit` keys with `command.RegisterPipeFilters`. On `show bgp peer`, the four keys are `name` (configured peer name or `!name` exclusion), `ip` (remote IPv4 or IPv6 address, comma-separated list of addresses, IPv4 glob such as `192.0.2.*`, `*`, or `!` exclusion), `asn` (remote AS number in decimal or asdot), and `family` (registered address family). The default selector uses `command.SelectByFirstAccepting(name, ip)`, so `show bgp peer edge1` runs as `show bgp peer | limit name edge1` and `show bgp peer 127.0.0.2` runs as `show bgp peer | limit ip 127.0.0.2`. Each row must match every limit. On `show rib bgp`, `show policy chain` and `show policy test`, `peer` selects the peer whose routes or policy to inspect. Handlers read the key and selector from `ValidatedArgs.PipeOperations()` (or `rpc.ExecuteCommandInput.Pipe` for plugins).
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->
<!-- source: internal/component/command/command_scope.go -- SelectByFirstAccepting -->
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectPeerEntries, filterSessionFactPeers -->
<!-- source: internal/component/command/pipe_partition.go -- partitionPipeChain -->

- **Action peer commands** (`request peer <sel> ...`, `delete bgp peer <sel>`, `update bgp peer <sel> ...`, `clear bgp rib ... <sel>`, `send bgp <sel> ...`) declare or inherit a mandatory YANG `leaf selector` and set `RequiresSelector: true` on `RPCRegistration` so the dispatcher rejects any invocation without an explicit peer selector before the handler runs.

```
# Display commands (selector narrows through a pipe):
show bgp peer                                       # every peer's row, with every detail field
show bgp peer | limit name edge1                    # edge1's row alone
show bgp peer | limit ip 192.0.2.1                  # all peers at this remote address
show bgp peer | limit asn 65001                     # all peers in remote AS 65001
show bgp peer | limit name edge1 | capabilities     # negotiated capabilities for edge1
show bgp peer | limit name edge1 | history          # FSM transition history for edge1
show rib bgp | limit peer 10.0.0.1                  # RIB routes for 10.0.0.1

# Action commands (mandatory positional selector before the pipe):
request peer 192.168.1.1 teardown 2
delete bgp peer edge1
send bgp 10.0.0.1 unicast 192.0.2.0/24 next-hop 10.0.0.2
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->

Accepted peer selector values for `peer`-keyed commands (`show rib bgp`, `show policy chain`, `show policy test`) and action peer commands (`peersel.ParseDefault`): `*` (all), `192.168.1.1` (IPv4), `10.0.0.*` (glob), `2001:db8::1` (IPv6), `10.0.0.1,10.0.0.2` (comma-separated), `!edge1` (exclusion), `as65001` (ASN), or a named peer. On `show bgp peer`, `| limit name` uses `peersel.ParsePeerName` (configured names and `!name` exclusions only; names like `as65001` stay literal), `| limit ip` uses `peersel.ParsePeerIP` (remote addresses, lists, IPv4 globs, `*`, and `!` exclusions), and `| limit asn` parses the remote AS number.
<!-- source: internal/core/selector/selector.go -- ParseDefault, ParsePeerName, ParsePeerIP -->

#### Command Classes

| Class | Pattern | Examples |
|-------|---------|----------|
| **Display query** | `show\|monitor <subject> [\| limit <key> <val>] [\| extensive]` | `show version`, `show bgp peer`, `show bgp peer \| limit name edge1`, `show interface \| limit name eth0 \| extensive`, `show interface \| limit type dummy`, `show l2tp session \| limit id 42` |
| **Display Class A (subject input)** | `show\|monitor <subject> <input-args>` | `show route lookup <ip>`, `show tcp-check <host> <port>` |
| **Typed-selector action** | `ACTION <subject> <selector-kind> <val> [ARGS]` | `create interface dummy name d0`, `clear interface name eth0 counters`, `request plugin restart name bgp-rs`, `update fleet divergence name edge-01 adopt version <hash>` |
| **Peer-scoped action** | `ACTION peer <sel> <verb> [ARGS]` / `send bgp <sel> <form>` | `request peer 192.0.2.1 teardown`, `delete bgp peer edge1`, `update bgp peer * prefix`, `send bgp * unicast <prefix>` |
| **System / meta** | `system\|request <action> [ARGS]` | `system command list`, `system command help <cmd>`, `request subscribe <type>`, `request log level <logger> <level>` |

#### Full Command Inventory (Examples)

**show (read-only display — bare enumeration + `| limit <key> <val>` / `| extensive`):**
```
show version
show bgp                         show bgp | summary           show bgp | status
show bgp peer                    show bgp peer | limit name <name>
show bgp peer | limit ip <addr>  show bgp peer | limit asn <number>
show bgp peer | limit family <afi/safi>
show bgp peer | limit name <name> | capabilities
show bgp peer | limit name <name> | statistics
show bgp peer | limit name <name> | history
show rib bgp | limit peer <sel>
show policy chain [import|export] | limit peer <sel>
show policy test <import|export> update <hex> | limit peer <sel>
show bgp warnings                show bgp decode              show bgp encode
show env list                    show env get | limit name <key>    show env registered
show schema list                 show schema methods          show schema events
show schema handlers             show schema protocol
show yang tree [module]          show yang completion         show yang doc
show data list                   show data cat | limit key <key>    show data registered
show config dump                 show config diff             show config history
show config list                 show config cat | limit id <id>    show config fmt
show interface                   show interface | limit name <name> | extensive
show interface | limit type <type>
show interface | counters | limit name <name>
```

**action / meta:**
```
request peer <sel> teardown      request peer <sel> flush     request peer <sel> disable
delete bgp peer <sel>            update bgp peer <sel> prefix send bgp <sel> unicast ...
request cache retain <id>        request cache release <id>   request cache expire <id>
request commit                   request log level <logger> <level>
request subscribe <type>         request unsubscribe
system command list              system command help <cmd>
```

## Offline Command: File Structure

```
internal/component/<owner>/cli/      # the owner package, NOT cmd/ze
  register.go      # init() -> registry.MustRegisterRootHandler + show-shortcuts
  main.go          # Run() + dispatch + usage()
  cmd_<sub>.go     # One file per subcommand handler
```

### main.go Template

```go
package cli

func Run(args []string) int {
    if len(args) < 1 { usage(); return 1 }
    switch args[0] {
    case "help", "-h", "--help":
        usage(); return 0
    case "sub1":
        return cmdSub1(args[1:])
    // ...
    default:
        if s := suggest.Command(args[0], candidates); s != "" {
            var tb textbuf.Buffer
            tb.Str("hint: did you mean '").Str(s).Str("'?\n").StdErr()
        }
        usage(); return 1
    }
}
```

**Map-based dispatch** (>5 subcommands, e.g., `config/`, `data/`):

```go
var handlers = map[string]func([]string) int{
    "list": cmdList, "edit": cmdEdit, "show": cmdShow,
}
// In Run(): if h, ok := handlers[args[0]]; ok { return h(args[1:]) }
```

### cmd_<sub>.go Template

```go
func cmd<Name>(args []string) int {
    fs := flag.NewFlagSet("<domain> <sub>", flag.ExitOnError)
    dryRun := fs.Bool("dry-run", false, "preview changes")

    fs.Usage = func() {
        var tb textbuf.Buffer
        tb.Str("Usage: ze <domain> <sub> [options] <required-arg>\n\nOptions:\n").StdErr()
        fs.PrintDefaults()
        tb.Reset().Str("\nExamples:\n  ze <domain> <sub> example.conf\n").StdErr()
    }

    if err := fs.Parse(args); err != nil { return exitError }
    if fs.NArg() < 1 {
        var tb textbuf.Buffer
        tb.Str("error: requires <file>\n").StdErr()
        fs.Usage()
        return exitError
    }

    // Implementation...
    if err != nil {
        var tb textbuf.Buffer
        tb.Str("error: ").Str(err.Error()).Byte('\n').StdErr()
        return exitError
    }
    return exitOK
}
```

## Online Command: File Structure

The central `cmd/<verb>/` layout below is for **generic** cross-system verbs only.

```
internal/component/cmd/<verb>/
  <verb>.go                    # init() -> pluginserver.RegisterRPCs()
  schema/ze-cli-<verb>-cmd.yang  # CLI tree definition
```

Handler implementation lives in `internal/component/bgp/plugins/cmd/<noun>/`.

**Owner-specific commands do NOT use the central `cmd/<verb>/` layout.** Put the
handler `init()` + `RegisterRPCs` and a container-merge schema module in the
package that owns the behaviour (the one whose code the handler calls), per
`ai/rules/plugins.md` ("Finding the Owner", "How to carve a
command into its owner"). The owner schema lives in `<owner>/yang/ze-<x>-cmd.yang`
(top level, sibling of `cli`/`cmd`), re-declaring `container <verb> { container <x> {...} }`
so the loader merges it onto the verb tree with no central edit. Determine the
owner from the handler's dependencies. The `ze-<owner>:` WireMethod prefix then
follows from where the handler registers (see "WireMethod Naming" below), so
moving a handler to its owner moves its prefix with it.

### RPC Registration

For a **display command** (`show`/`monitor`), stop the YANG path at the subject and declare `limit` (with its registered YANG `Keys`) and optional `extensive` via `command.RegisterPipeFilters`. `partitionPipeChain` validates `<key> <val>`, autocompletes registered keys after `| limit `, and delivers declared operations in `validated.PipeOperations()` (and `rpc.ExecuteCommandInput.Pipe` for external plugins). Do NOT set `RequiresSelector: true` on display commands.

```go
func init() {
    pluginserver.RegisterRPCs(
        pluginserver.RPCRegistration{
            WireMethod: "ze-<owner>:<noun>", // kebab-case; <owner> from this package's directory
            Handler:    handleShowNoun,
        },
    )
    command.RegisterPipeFilters("show <noun>",
        command.PipeFilter{
            Name:        "limit",
            Description: "Narrow to items matching <key> <value>",
            Argument:    command.ArgText,
            Keys:        []string{"name"}, // registered YANG key(s), offered on Tab after `| limit `
        },
        command.PipeFilter{
            Name:        "extensive",
            Description: "Include full detail fields",
            Argument:    command.ArgNone,
        },
    )
}
```

For an **action command** (`request`, `create`, `delete`, `update`, `clear`, `send`), keep the mandatory selector in YANG (`leaf selector { mandatory true; }` for peer actions, or a mandatory typed leaf such as `leaf name { mandatory true; }`) and set `RequiresSelector: true` on peer actions:

```go
func init() {
    pluginserver.RegisterRPCs(
        pluginserver.RPCRegistration{
            WireMethod:       "ze-<owner>:<noun>-<action>", // kebab-case; <owner> from this package's directory
            Handler:          handler.HandleMyAction,
            RequiresSelector: true, // mandatory peer selector on action commands only
        },
    )
}
```

### YANG Tree Definition

```yang
container <verb> {
    config false;
    container bgp {
        config false;
        container peer {
            config false;
            ze:command "ze-<owner>:<noun>-<action>";
            ze:help "One-line summary every listing prints.";
            description "The long explanation the command's own help page prints.";
        }
    }
}
```

**Invariant:** Container nesting mirrors the CLI path.
`show bgp peer` = `container show > container bgp > container peer`.

### WireMethod Naming

Format: `ze-<owner>:<name>` (kebab-case throughout). The prefix names the
subsystem whose package registers the handler, never the verb: `ze-` and the
directory directly under `internal/component/` or `internal/plugins/`, with a
`-cmd` suffix dropped, so every BGP plugin declares `ze-bgp:`. The verb, when it
is needed to tell two commands apart, goes in the name (`ze-cmd:show-version`).
A local command with no builtin handler takes the prefix of the package that
registers its YANG module. The command-contract gate
(`./le doc yang-contract command-contract`) refuses any other prefix. Full rule:
`docs/architecture/api/wire-format.md`, "Method Naming".

| WireMethod | YANG path | Selector? |
|------------|-----------|-----------|
| `ze-bgp:peers` | `show bgp peer` | No. Narrow with `\| limit name <name>`, `\| limit ip <addr>`, `\| limit asn <number>` or `\| limit family <afi/safi>`. Expand lazy branches with `\| depth <n>` or `\| recursive`. |
| `ze-bgp:peer-teardown` | `request peer teardown` | Yes (`RequiresSelector: true`) |
| `ze-cmd:show-version` | `show version` | No |
| `ze-cmd:show-warnings` | `show warnings` | No |
| `ze-env:show-list` | `show env list` | No (local handler; `ze-env-cmd.yang` is registered from `internal/plugins/env/yang`) |

<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- wireBgpPeers, handleBgpPeers -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/plugin/all/testdata/wire-methods.snapshot -- ze-bgp:peers, ze-bgp:peer-teardown -->
<!-- source: internal/component/plugin/dispatch/rpc_register.go -- OwnerPrefix -->

## Conventions

| Rule | Detail |
|------|--------|
| Exit codes | `0` = success, `1` = general error, `2` = file not found |
| Exit constants | `const exitOK = 0; const exitError = 1` (or 2 for file I/O) |
| Errors | Always to stderr via `textbuf.Buffer`: `tb.Str("error: ").Str(err.Error()).Byte('\n').StdErr()` |
| No os.Exit() | Return exit code from handler. Never call `os.Exit()` in a handler |
| Suggest | Unknown subcommand: `suggest.Command(arg, candidates)` + hint to stderr |
| Help | Handle `help`, `-h`, `--help` at parent level BEFORE dispatch |
| Stdin/stdout | `-` means stdin (read) / stdout (write). Read/write a user-supplied path through `internal/core/cliio` (`ReadFile`/`OpenReader`/`Create`/`WriteFile`), NEVER a raw `os` call -- `./le cli stdio check` enforces it |
| JSON output | `\| json` over a structured payload. A `--json` flag is legitimate only on a tool that reaches no pipe layer -- see `ai/rules/cli.md` "`--flag` or Keyword" |

### Flag spellings

A flag that already has a meaning here keeps it. A new flag takes a spelling no
row below uses.

| Short | Meaning | Short | Meaning |
|-------|---------|-------|---------|
| `-v` | Verbose | `-q` | Quiet |
| `-o` | Output file | `-f` | Family/file |
| `-i` | Enable feature | `-a` | Local AS |
| `-z` | Peer AS | `-n` | Dry run/count |

| Long | Meaning | Long | Meaning |
|------|---------|------|---------|
| `--dry-run` | Preview | `--socket` | Unix socket path |
| `--log-level` | Logging level | `--no-header` | Exclude headers |

A rendering flag (`--json`, `--text`, `--yaml`, `--format`, `--no-header`) is a
pipe operator's second spelling and exists on no command. Register the answer
and the pipe layer renders it.

## Command Registration (BLOCKING)

The owner package owns a `register.go` whose `init()` registers its root
command with the importable command registry
`internal/component/command/registry`, and any `show X` offline shortcuts with
`internal/component/command`. The registry **dispatches** owner-backed
roots, so the owner can live anywhere under `internal/` without `cmd/ze`
importing it directly. **Do not** add a dispatch case to `cmd/ze/main.go`'s
static switch for an owner-backed command, and do not register from `main.go`.

### Why a dedicated leaf registry package

`internal/component/command/registry` imports only the standard library, so any
owner (`internal/component/*`, `internal/plugins/*`, `internal/core/*`) can
import it from `init()` with no import cycle. It must never import a concrete
owner, storage, the plugin server, the CLI package, or the hub package;
dispatch-time dependencies (storage, plugin list, process flags) flow through
`RuntimeContext`, whose heavy types are exposed as function values so the
package stays leaf-like.

All callers import `internal/component/command/registry` directly. The local
handlers (`command.MustRegisterLocal` and its siblings) live one level up, in
`internal/component/command`, because they judge their arguments against the
YANG model before the handler runs (`command.InvokeLocal`).

### Per-owner `register.go` template

```go
// internal/component/<owner>/cli/register.go
package cli

import (
    "github.com/ze-software/ze/internal/component/command"
    "github.com/ze-software/ze/internal/component/command/registry"
)

func init() {
    // 1. Root command: handler + metadata. The registry dispatches it.
    registry.MustRegisterRootHandler("<name>", func(_ *registry.RuntimeContext, args []string) int {
        return Run(args)
    }, registry.Meta{
        ShortHelp:   "<short one-liner>",
        Mode:        "offline",            // or "daemon", "setup", "read-only"
        Section:     registry.SectionConfiguration,
        Subs:        "<example sub-paths>", // shown in help
    })

    // 2. `show X` offline shortcuts dispatched by path.
    command.MustRegisterLocal("show <owner> <op>", func(args command.ValidatedArgs) int {
        return Run(append([]string{"<op>"}, args.Tokens()...))
    })
}
```

The owner package needs its `init()` linked into the binary. Run
`./le plugin imports update`: it finds every package that calls a `command` or
`command/registry` registrar that `commandRegistrars` lists and blank-imports it
from the generated `internal/component/plugin/all/all.go`, and
`./le plugin imports check` reports an owner nothing reaches
(`docs/architecture/command-ownership.md`).

### Commands with subcommands: `subdispatch.Dispatcher`

When a root command has its own subcommands (install, uninstall, analyze, perf),
use `internal/core/subdispatch.Dispatcher` instead of a hand-rolled switch/case.
The dispatcher provides map-based lookup, derived usage text via `helpfmt`, and
typo suggestions.

See `ai/patterns/registration.md` "Subcommand Dispatch" section for the full template.

Existing examples: `cmd/ze/install/dispatch.go`, `cmd/ze/uninstall/dispatch.go`.

### Binary personalities (the developer builds)

Binary personalities are build-tagged variants of `cmd/ze/`. Their domain code
belongs in `internal/`, not in `cmd/ze/`. The cmd/ze file is a build-tagged
blank import only:

```go
//go:build ze_le
package main
import _ "github.com/ze-software/ze/internal/le"
```

See `ai/patterns/registration.md` "Binary Personality Registration" section.

### Registry API (`internal/component/command/registry`)

| Call | Use |
|------|-----|
| `registry.RegisterRootHandler(name, handler, meta)` / `MustRegisterRootHandler` | **Owner-backed** `ze <name>`: handler + metadata, **dispatched by the registry**. Rejects empty name / nil handler / duplicate owner |
| `registry.RegisterRoot(name, meta)` | **No-owner / process-global** `ze <name>` metadata only; dispatch stays in `cmd/ze/main.go` (start, version, help, ...) |
| `registry.RootHandler` = `func(rctx *RuntimeContext, args []string) int` | Owner root handler signature; ignore `rctx` if no process deps needed |
| `registry.RuntimeContext` | Process-entry deps built by `main.go` (plugin list, config override, version printer, web/MCP flags). It carries no store: a command opens the store itself (see "Storage-dependent commands") |
| `command.RegisterLocal` / `MustRegisterLocal` / `RegisterLocalMeta` / `MustRegisterLocalMeta` | Path-keyed local handler (`"show bgp decode"`) for offline shortcuts, `func(args command.ValidatedArgs) int`, the arguments already judged against the YANG leaves by `command.InvokeLocal`. The handler returns an exit code and prints for itself |
| `command.RegisterLocalData` / `MustRegisterLocalData` | Path-keyed local handler that returns DATA (`func(args command.ValidatedArgs) command.LocalAnswer`, the arguments already judged against the YANG leaves; the handler writes nothing itself and passes a `*opererr.Error` to `command.LocalRefusal(code, refusal)` for an operation that failed and uses `command.LocalUsage(code, text)` for help and parser diagnostics) and a renderer, normally `command.RenderLocalAnswer`. Use it whenever the command answers rows or an object, because the pipe layer then renders `\| json`, `\| yaml` and `\| table` from one payload |
| `registry.LookupRoot(name)` / `command.LookupLocal(words, declared)` | Dispatch lookups used by `main.go`; a local handler runs through `command.InvokeLocal(path, handler, args)` |
| `command.ListLocal()` / `registry.ListRoot()` / `ListRootBySection()` | Enumerate everything; used by `help ai` |
| `command.HasLocal` / `ResetLocalForTest`, `registry.HasRootHandler` / `ResetForTest` | Test helpers (do not `ResetForTest` from `cmd/ze` tests -- it wipes init-registered roots; use sentinel names) |

### Registration shape per command class

| Command shape | Example | Register |
|---------------|---------|----------|
| Root `ze <name> ...` (owner-backed) | `ze bgp decode` | `MustRegisterRootHandler("bgp", wrap(Run), Meta)` in `internal/component/bgp/cli/register.go`; **registry-dispatched** |
| Root `ze <name> ...` (no-owner) | `ze start`, `ze version` | `RegisterRoot("start", Meta)` from `cmd/ze`; dispatched by `main.go` static switch (allowlisted) |
| `show X` offline shortcut | `ze show bgp decode` | `MustRegisterLocal("show bgp decode", wrapper)` in the owner package; reached via YANG tree or `LookupLocal` |
| `show X` offline shortcut answering DATA | `ze show plugin list` | `MustRegisterLocalData("show plugin list", handler, Meta{Mode: "offline"}, command.RenderLocalAnswer)`, plus `command.RegisterShape` and `command.RegisterColumns`, in the owner package. Template: `internal/component/plugin/register.go` |
| Online RPC | `show interface \| limit name <name> \| extensive` | `pluginserver.RegisterRPCs(...)` + `command.RegisterPipeFilters(...)` in the owner's `init()` (see Online Command section). Independent of the command registry |

### Local-data commands: what the route owes

A local-data command is served in any `ze` process with no daemon, because its
handler reads a registry that `init()` already filled. Four declarations go
together, and the last one is enforced by a gate.

| Declaration | Call | Why |
|-------------|------|-----|
| The command and its handler | `command.MustRegisterLocalData(path, handler, meta, command.RenderLocalAnswer)` | The path MUST be a string literal at the call: `./le doc yang-contract command-contract` parses this file and reads literals, so a `const` identifier reaches it as no path at all |
| The answer shape | `command.RegisterShape([]string{path}, command.ShapeTab)` | The published pipe catalog can then say which operators apply before the command runs |
| The column order | `command.RegisterColumns([]string{path}, command.ColumnOrder{...})` | Without it `\| table` orders columns alphabetically |
| The runtime evidence | One row in `internal/test/localdatacoverage.Evidence()`, plus an assertion in the same package's walk | `TestEveryLocalDataRegistrationHasAFunctionalCase` (`internal/component/command/registry`) derives production registrations from the Go AST and fails when one has no row. The row's command MUST carry a real pipe |

Adding a row also moves three counts that are declared beside it: the two
totals in `TestLocalDataCoverageEvidenceIsNonVacuousAndComplete`,
`localdatacoverage.CompletionMarker`, and the ordered marker list in
`test/ui/pipe-local-command.ci`.

A local-data command registers no RPC, so it owes NO `wire-methods.snapshot`
row and no `RequiresSelector`.

### Storage-dependent commands

Storage is opened only after global flag parsing, so never open it from
`init()`. There is no process-wide store handle: each command opens the store
it needs when it runs and closes it when it is done. `resolve.StoreDir(path)`
(`internal/core/resolve`) names the store folder (the config file's folder, or
`ze.config.dir`, or the default), `storage.OpenReadOnly(dir, shown)` opens it
for a read (any number of readers beside a running daemon), and
`resolve.StorageFor(path)` opens the one writable handle (refused with
`storage.ErrBusy` while a daemon owns it).

```go
// internal/component/config/cli/cmd_history.go: a read-only offline command
// dir is opened and shown is named in a refusal: a command holding one
// spelling passes it twice, a daemon handler the resolved path and the typed one.
store, err := storage.OpenReadOnly(resolve.StoreDir(fs.Arg(0)), resolve.StoreDir(fs.Arg(0)))
if err != nil { /* report; the folder is named in err */ return 1 }
defer store.Close() //nolint:errcheck // read-only handle

// internal/component/config/cli/cmd_rollback.go: a command that writes
store, err := resolve.StorageFor(fs.Arg(1))
if err != nil { /* ErrBusy names the daemon that holds it */ return 1 }
defer store.Close() //nolint:errcheck // releases the writer lock
```

### How `help ai` consumes the registry

`aihelp.CLISubcommands()` (`internal/component/aihelp/aihelp.go`), which
`internal/plugins/help/help_ai.go` renders, enumerates:

1. YANG verb subtree (show, set, del, update, ...).
2. `registry.ListRoot()` for top-level subcommands.

De-dupe on root-name collisions. No static list. Adding a new
subcommand package means adding its `register.go`; help picks it up
automatically.

`le help ai` is the le side of the same idea and shares no code path with
`ze help ai` beyond the renderer: `internal/le/le/root/helpai.go` fills a
`reference.Reference` (`internal/component/aihelp/reference`) from the derived
tree and the action tables, so a new area or action appears with no edit
there. `le completion words` answers from the same tables
(`leroot.Complete`, `internal/le/le/root/complete.go`).

## Reference Implementations

| Variant | File | Notes |
|---------|------|-------|
| Switch dispatch | `internal/component/bgp/cli/main.go` | Standard pattern |
| Map dispatch | `internal/component/config/cli/main.go` | Many subcommands, storage-aware |
| Map dispatch (simple) | `internal/component/config/storage/cli/main.go` | Stateless subcommands (`ze data`) |
| **Root handler registration** | `internal/component/bgp/cli/register.go` | Canonical owner `register.go` (RegisterRootHandler + `show` shortcuts) |
| **Root + owner schema** | `internal/component/bgp/cli/register.go` + `internal/component/bgp/cli/yang/` | Owner-owned YANG tools schema, blank-imported by the owner |
| **Storage-bound** | `internal/component/config/cli/cmd_history.go`, `cmd_rollback.go` | `storage.OpenReadOnly(resolve.StoreDir(...), ...)` for a read, `resolve.StorageFor(...)` for a write |
| **No-owner / process-global** | `internal/plugins/skills/register.go` | `RegisterRoot` metadata + `MustRegisterLocalMeta` for commands with no component owner |
| Online RPC | `internal/component/cmd/show/show.go` | Read-only verb |
| Online RPC | `internal/component/cmd/set/set.go` | Write verb |

## Checklist

```
[ ] Handler: cmd<Name>(args []string) int
[ ] flag.NewFlagSet with fs.Usage including examples
[ ] Handle help/-h/--help at parent level
[ ] Check required positional args after fs.Parse()
[ ] Errors to stderr, proper exit codes (0/1/2)
[ ] Register in parent dispatch (switch/map/registry)
[ ] Unknown subcommand: suggest + usage + return 1
[ ] Owner package: register.go in internal/component/<owner>/cli (NOT cmd/ze) -- owner is cmd/ze-free
[ ] register.go: registry.MustRegisterRootHandler(<name>, wrap(Run), Meta{...}) for `ze <name>` (registry-dispatched)
[ ] register.go: command.MustRegisterLocal(<path>, handler) for every `show X` shortcut
[ ] Owner init() linked: run `./le repo update`, which writes the blank import into internal/component/plugin/all
[ ] If storage-dependent: open the store in the command (storage.OpenReadOnly for a read, resolve.StorageFor for a write) and close it there; never from init()
[ ] No-owner / process-global only: stays in cmd/ze with RegisterRoot + main.go switch (allowlist)
[ ] If online display (`show`/`monitor`): no mandatory item selector in YANG (passes `R10` in `./le cli grammar`); declare `answer-shape`, `column-orders` (for `tab`/`map`), `address-fields` (if any), `limit` (`PipeFilter.Keys`), optional `extensive`, and canonical examples via `command.RegisterExamples` (or `CommandDecl.Examples`)
[ ] If online display (`show`/`monitor`): verify emitted JSON against declarations in a unit test with `commandtest.AssertCommandPayloadContract` (or `CheckCommandPayloadContract`)
[ ] If online action (`request`/`delete`/`update`/`clear`/`send`): YANG tree with `ze:command`, mandatory selector leaf, `RequiresSelector: true` on peer actions (never `limit`/`extensive`)
[ ] If online: WireMethod in kebab-case matching YANG
[ ] Functional tests (test/parse/ for offline, test/plugin/ for online)
[ ] If local-data: MustRegisterLocalData + RegisterShape + RegisterColumns + RegisterExamples (when canonical examples help operators)
[ ] If local-data: an Evidence row and a walk assertion in internal/test/localdatacoverage,
    and the three counts that move with it (see "Local-data commands: what the route owes")
```
<!-- source: internal/component/command/commandtest/payload_contract.go -- AssertCommandPayloadContract, CheckCommandPayloadContract -->
