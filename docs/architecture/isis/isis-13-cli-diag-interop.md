# IS-IS CLI, Diagnostics and Web

The presentation and verification layer over the IS-IS engine. It originates no
protocol state: it renders the engine's read-only snapshots as `show isis ...`
commands and two web pages, adds two `clear isis ...` actions, asserts the
canonical metric set, and registers config-sanity diagnostic codes.

| Concern | File |
|---------|------|
| Show and clear RPC proxies | `cmd_show.go` |
| Engine-side snapshot render and clear | `show.go` |
| Engine command dispatch | `register.go` |
| The `isis` provider of `show rib` | `show_rib_provider.go` |
| Config-sanity doctor check | `doctor.go` |
| Owned diagnostic code metadata | `codes.go` |
| SPF run log render | `spf/spflog.go` |
| Web handlers and page shell | `internal/component/web/handler_isis.go`, `page_isis.go` |

## Decision: show and clear are dispatcher proxies

Each command is registered as a central-namespace RPC (`ze-isis:show-*`,
`ze-isis:clear-*`) carrying a plugin-command declaration, so the engine can claim
the same command name without a builtin conflict. Each handler forwards through
`ForwardToPlugin`.

The engine's execute-command switch is the single authority that turns each fixed
command string into a snapshot. No protocol logic lives in the proxy.

<!-- source: internal/plugins/isis/cmd_show.go -- the show and clear RPC registrations and forwardToISIS -->
<!-- source: internal/plugins/isis/show.go -- the hostname, interface and SPF-log snapshots, clearAdjacencies, clearCounters -->
<!-- source: internal/plugins/isis/register.go -- runISISPlugin -->

An unknown request keeps the requested command in its problem line and explains
that the IS-IS plugin does not provide it. The refusal ends with
`ze help command isis`, which lists the available IS-IS commands.
<!-- source: internal/plugins/isis/register.go -- runISISPlugin -->
<!-- source: internal/plugins/help/help_command.go -- helpCommandAnswer, extractCommandFilter, filterCommands -->

**Never re-dispatch.** The builtin RPC and the engine command share the command
string, so `Dispatch` re-matches the builtin and recurses to a stack overflow.
The file header comment says so; keep it.

## Decision: IS-IS routes are the isis provider of `show rib`

IS-IS's computed routes have no `show isis` command. IS-IS registers the
`isis` protocol provider of `show rib` from `init()`. The provider is keyed by
the name IS-IS gave the redistribution protocol registry. It names the hidden
command `show isis rib` and supports `ipv4/unicast` and `ipv6/unicast`. It adds
no `| limit` key and no view. `show rib isis` and `show rib | limit protocol
isis` are forwarded to the hidden command with the stages that `show rib` and
the provider declare, less the one that selected the provider. Every other
stage (`| summary`, `| status`, `| where`, `| sort`, `| count`, a format) is a
generic pipe that never reaches the provider: it runs over the provider's
answer wherever the line's residual chain runs, in the dispatcher for a
caller that renders nothing, or in the surface that renders the chain itself
(the CLI, an SSH exec channel, the web surface, the editor), as over the
command's own answer. The hidden command's node carries `ze:hidden`, and a
builtin proxy forwards it to the plugin, as every other `show isis` command is
forwarded, so the answer is the same when IS-IS runs forked. Typed directly,
the dispatcher refuses it, and the fix is the canonical line.

The answer is `show rib`'s routes envelope, read from the IPv4 and IPv6 SPF
snapshots. Each equal-cost next hop of a route is one row. The core fields sit
at top level:

- `protocol` is `isis`.
- `family` is the canonical name (`ipv4/unicast`, `ipv6/unicast`).
- `prefix`, `next-hop`, `interface` and `metric` come from the route and its
  next hop.
- `selected` is true on every row, because SPF keeps one route per prefix.
- `ecmp-paths` is the route's next-hop count when it has two or more, and null
  otherwise.
- `distance`, `age`, `route-type` and `hidden-reason` are null.
- `hidden` is false.
- `table` is `default` for the default instance and `<name>` for a named
  network instance. Bare `show rib isis` lists routes across all configured
  instances (with `attributes.table-id` set on named-instance rows and omitted
  on default-instance rows), while `show network instance <name> rib isis`
  lists `<name>` alone (and refuses a named instance with no `isis` block
  configured rather than answering with default-instance routes). All nine
  IS-IS commands (`show isis*`, `clear isis*`, and `show isis rib`) declare
  `CommandDecl.Instance: true` in-core (`register_shapes.go` calls
  `command.RegisterDeclaredCommandDeclarations(commandDecls())`) and dispatch
  via `OnExecuteInstanceCommand` to the target `vrfISIS` in `isisRuntime`.

An unsupported hop has a null `next-hop` and a null `interface`. That hop is an
Up adjacency that cannot forward the family. The IS-IS fields go under
`attributes`: `level`, `up-down`, `external`, `external-metric`,
`unsupported`, and `internal-metric` on an external-metric route only.

Beside `routes-total` (rows), `prefixes-total` (routes) and `routes-selected`,
the answer counts routes by family (`routes-ipv4`, `routes-ipv6`) and by level
(`routes-l1`, `routes-l2`). The generic `| status` and `| summary` of `show rib`
answer the top-level counters, so `show rib isis | status` and `| summary`
carry these four counts beside them. The forwarded keys `family`, `longest-match`,
`exact`, `covering`, `longer`, `prefix`, `next-hop`, `protocol`, `table` and
`table-id`, and the views `best`, `hidden`, `ecmp`, `totals` and `histogram`, narrow or replace
the rows with the meaning they have on bare `show rib`. A key or view the
provider does not know is refused. The provider builds its rows as
`ribrows.Row` and applies the keys, the views and the envelope through
`internal/core/rib/ribrows`, the package bare `show rib` uses, so it holds no
copy of them. The four IS-IS counters are its prefix counters there.

<!-- source: internal/plugins/isis/show_rib_provider.go -- ribProvider, showRIBProvider, parseRIBProviderQuery, ribProviderAnswer, appendRIBRowsForScope, ribPrefixCounters -->
<!-- source: internal/plugins/isis/cmd_show.go -- forwardShowRIBProvider -->
<!-- source: internal/component/plugin/dispatch/provider_forward.go -- Dispatcher.forwardToProvider, withoutProviderSelection -->
<!-- source: internal/component/sysrib/show_rib_pipes.go -- showRIBPipeDecls -->
<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.Dispatch, CommandContext.RendersResidualChain -->
<!-- source: internal/plugins/isis/register.go -- registerISIS, commandDecls -->

## Decision: no per-component API YANG module

Both verbs' methods carry the component's own `ze-isis:` prefix, which the
package location gives them (`ze-isis:show-neighbor`, `ze-isis:clear-adjacency`),
and each `ze:command` node in `ze-isis-cmd.yang` declares its method. So the
component ships only a command module with two separate augment-style roots, a
`show` container and a **separate** `clear` container, never nested. A
per-component API module is needed only to document an rpc that a command node
points at with `ze:rpc`, and no IS-IS command node does.

## Decision: diagnostic codes live in the component

The config-sanity codes are registered from the component rather than the
central code slice, with a comment in the central file recording that they are
deliberately absent there. Deleting the IS-IS component removes its codes.

The raw-socket code stays owned by the transport and is only surfaced here. One
code, one owner.

<!-- source: internal/plugins/isis/codes.go -- isisDiagnosticCodes -->
<!-- source: internal/plugins/isis/doctor.go -- the config-sanity check, a no-op when IS-IS is absent -->

## Decision: assert the metrics, do not register them

This layer owns no `ze_isis_*` series. Every series is registered by the
subsystem that produces it. A test wires a recording registry through every owner
and asserts the exact canonical name and label set, that none is a bare `isis_*`,
and that no unexpected `ze_isis_*` series leaks in. That is a two-way guard
against drift.

## Consequence: the show layer is removable with the component

Command tokens (the owner YANG), handlers, engine dispatch, diagnostic codes and
web views all live under the component. Two self-containment guards assert the
tokens never drift back into the central schema.

## Gap: the web routes are not mounted

The handlers and their SSE ticker exist and are unit-tested, including emit and
close on client disconnect, but nothing mounts `/isis` and `/isis/database` on
the running web server. The L2TP web surface has the identical shape and the same
gap. The handlers are implemented and tested; the route is not yet reachable.

<!-- source: internal/component/web/handler_isis.go -- ISISHandlers and the SSE ticker -->

## Trap: a functional test needs a passive interface

A passive interface advertises reachability and opens no raw circuit, so the
engine starts cleanly with no raw-socket capability and still originates its own
LSP. That is what makes `show isis database` non-empty in a functional test on a
host with no `AF_PACKET`. Live adjacency and SPF over the wire are the QEMU and
interop job.

## Trap: a one-shot command still waits for a readiness file

`ze doctor` and `ze show diagnostic` exit immediately, but the functional-test runner
treats every foreground `ze` invocation as a daemon and waits for a readiness
file the one-shot never writes. A file running several sequential explain and
doctor calls needs a generous timeout on the first command so they fit the
budget.
