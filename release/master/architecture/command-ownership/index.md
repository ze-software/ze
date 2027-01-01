# Command Ownership and Plugin Structure

<!-- source: ai/rules/plugins.md -- full rule -->
<!-- source: internal/component/plugin/all/all.go -- blank imports that wire init() -->
<!-- source: internal/le/plugin/imports/actions.go -- Answer -->

## The Folder Test

Every feature in Ze passes two folder tests:

**Copy test:** copy a plugin folder into the project, run codegen (`./le repo update`),
and the plugin's commands, YANG schema, and handlers are live. No manual wiring.

**Delete test:** delete a plugin folder, run codegen, and every one of its features
disappears. Every other plugin and the core keep working. No dangling references,
no broken builds.

These two tests are the load-bearing invariant of the architecture. Everything
below exists to make them hold.

## Three Directories, Three Roles

```
internal/
    core/           # shared primitives, no subsystem knowledge
    component/      # shared subsystem implementations and services
    plugins/        # self-contained command-only and full-subsystem owners
```

### `core/` -- Infrastructure Primitives

Leaf packages that provide reusable services. They depend on nothing else
internal (or only on other `core/` packages). No subsystem-specific knowledge.

Examples: `slogutil` (logging), `crashlog` (panic capture), `env` (environment
variables), `family` (address families), `health` (health registry), `metrics`
(prometheus), `events` (event bus), `diagnostic` (doctor codes), `textbuf`
(string building), `paths` (file locations).

### `component/` -- Shared Subsystem Implementations

Subsystem logic that multiple owners use can compose `core/` and other
`component/` packages. A component owns configuration YANG when its data model
belongs to the shared subsystem rather than one removable plugin.

Examples include `bgp` (BGP engine), `config` (config system), `cli` (SSH CLI
editor), `iface` (interface management), `host` (hardware detection),
`firewall`, `doctor` (readiness checks), `web`, and `l2tp`.

### `plugins/` -- Self-Contained Feature Owners

Each folder under `internal/plugins/` owns a removable feature surface. Two
plugin shapes use this directory:

- A **command-only plugin** owns command YANG, RPC handlers, and CLI
  registration. It delegates the operation to a `component/` or `core/`
  package.
- A **full-subsystem plugin** also owns its protocol or service runtime,
  configuration, lifecycle, and state in the same folder.

Both shapes can own user commands. Removing either folder removes all surfaces
that belong to that owner.

A full-subsystem plugin declares the commands it owns in one `commandDecls()`
function in its own package. Two readers call it and neither copies it: the
`registry.Registration` its `init()` builds, which a catalog generator reads
from the linked composition root, and the `sdk.Registration` its runner passes
to `p.Run`, which a running daemon reads over Stage 1. `./le plugin
declarations check` fails with the package and the command when the two
disagree.

<!-- source: internal/plugins/host-cmd/cmd/register.go -- init -->
<!-- source: internal/plugins/ospf/register.go -- runOSPFEngine, commandDecls -->
<!-- source: internal/le/plugin/declarations/plugindeclarations.go -- Check -->

## Plugin Directory Layout

```
internal/plugins/<name>/
    register.go            # lifecycle or offline CLI registration, when needed
    *.go                   # runtime, config, and state for a full-subsystem plugin
    yang/
        ze-<name>-*.yang   # hand-written command or config definitions
        compiled.go        # Generated declarations and exact source
        register.go        # Generated module registration and imports
    cmd/
        register.go        # pluginserver.RegisterRPCs() in init()
        handler.go         # RPC handler functions
```

Command-only plugins omit subsystem runtime files. Full-subsystem plugins keep
their runtime with the command and configuration surfaces that they own.

### YANG as Data, Not Code

Write the module in a `yang/` subfolder. The generator checks that source
and writes its compiled declaration in `compiled.go` and its initialization
and dependencies in `register.go`. Both files are local build output.
Supported build commands generate them when the source changes.

A module's `import` or `include` of a module another `yang/` package holds
becomes a blank Go import of that package in the generated `register.go`. The
YANG statement is the one declaration of the dependency, and the Go import
makes every binary that links a module also link the modules it needs, which
the generator checks: an unresolved import or include fails generation. `TestYANGImportsFollowGoImports` (`internal/component/plugin/all`)
checks the same property over the registered set.
<!-- source: internal/le/yang/glue/compiled_source.go -- renderCompiledRegistration -->

This means adding a YANG command schema to a plugin is:

1. Write `ze-<name>-cmd.yang` in the plugin's `yang/` folder
2. Run `./le repo update`
3. Done: the command generates `compiled.go`, `register.go`, and updates `all.go`

### How Codegen Enables the Folder Test

The codegen (`internal/le/plugin/imports.Write`) scans the directory tree for:

- Packages containing `yang.RegisterCompiledModule` calls -> adds to `all.go` (or their feature-gate `all_<tag>.go`) schema imports, except an opt-in schema package
- Packages containing `pluginserver.RegisterRPCs` calls -> adds to `all.go` RPC imports
- Packages calling a `command` or `command/registry` registrar that `commandRegistrars` lists, resolved through the file's imports -> adds to `all.go` CLI command imports
- Packages under `internal/component/` calling `config.RegisterServiceBlock` or `config.RegisterServiceChildren`, resolved through the file's imports -> adds to `all.go` (or their feature-gate `all_<tag>.go`) service block imports
- `yang/` directories containing `.yang` files -> generates `compiled.go` and `register.go`

Because discovery is directory-based, copying a plugin folder in (or deleting it)
and re-running codegen is all that's needed to wire (or unwire) the plugin.

An opt-in schema package is one that a hand-written file blank-imports under a
build line no shipped `ze` satisfies, and that no tagged file of a shipped `ze`
imports. That file links the package, and no generated file names it.
[Feature gates](https://github.com/ze-software/ze/blob/main/docs/architecture/plugin/feature-gates.md), "The schema of an opt-in package",
states how a build line is judged and what a wrong import does.
<!-- source: internal/le/plugin/imports/optin_schema.go -- optInSchemas -->

Discovery classifies paths relative to the checkout, so an absolute path and
`.` generate the same product imports. The `zetest` build links the schemas and
handlers under `internal/test/plugins` through its own composition root.
<!-- source: internal/le/plugin/imports/pluginimports.go -- derive, discoveryPath, isTestTree -->
<!-- source: cmd/ze/plugins_zetest.go -- test-only composition root -->

`le go module move ... apply` refreshes the moved tree through that same
`pluginimports.Write` producer. It does not execute the generator's Go source:
the generator is a library package, not a standalone program. A generation
error retains its cause in the diagnostic and returns a failing move result.
<!-- source: internal/le/go/module/move.go -- runPluginGenerator, applyMove -->

### The CLI command owner

A package whose `init()` calls `registry.MustRegisterRootHandler`,
`registry.RegisterRoot`, `command.MustRegisterLocal` or any other registrar that
`commandRegistrars` (`internal/le/plugin/imports`) lists owns a command, and
nothing else in the product imports it. Without a blank import it compiles,
links nowhere and registers nothing: `ze <command>` answers "unknown command"
while the build, the lint and every gate stay green. `./le plugin imports check`
reports such a package, and the walk is deliberately NOT scoped by the plugin
search roots, because a command owner legitimately lives outside every one of
them.

A registrar of the same two packages that declares no command, such as
`command.RegisterValueKind`, is not on that list, so a package that calls nothing
else is no owner and this rule does not link it. `TestEveryCommandRegistrarIsMatched`
refuses a registrar that neither that list nor the test's own list of exceptions
names.
<!-- source: internal/le/plugin/imports/pluginimports.go -- commandRegistrars -->

Three reasons stop the composition root from naming a command owner, and
`cmd/ze/ze_core_dispatch.go` blank-imports those by hand with the reason beside
each line:

| Reason | How it is recognised | Example |
|--------|----------------------|---------|
| The package reaches `plugin/all` | computed from the import graph | `internal/component/config/yang/cli`, `internal/plugins/completion` |
| Another composition root owns it | the `codegen:skip` marker and its reason | `internal/perf/cli`, which only le links |
| The package IS a composition root | its directory is named `all` | `internal/component/aaa/all` |

## YANG Container Merge

Owners declare their commands by re-stating the path from the verb root:

```yang
module ze-host-cmd {
    namespace "urn:ze:host:cmd";
    prefix hostcmd;
    import ze-extensions { prefix ze; }

    container show {
        container host {
            container cpu {
                ze:command "ze-host:show-cpu";
            }
        }
    }
}
```

The YANG loader unions same-named top-level containers across all registered
modules. The owner module needs no `import` or `augment` of the central verb
schema. Give each module a unique `namespace` and `prefix`.

A leaf that a shared container declares reaches every command below it,
whichever module declares the command. A module whose command needs such a leaf
from another owner's module depends on that module, and it MUST `import` it.
The import becomes the Go import that links the leaf into every binary that
links the command. `ze-update-cmd`, `ze-cli-cache-cmd` and
`ze-cli-announce-cmd` import `ze-raw-cmd` for the `send bgp` selector. Without
the import, a binary that links the command alone registers it with
`RequiresSelector` and no selector leaf, and `NewServer` refuses to start.
<!-- source: internal/component/config/yang/command.go -- inheritArgDefs -->
<!-- source: internal/component/plugin/dispatch/command.go -- RegisterWithOptions -->

## Verb-Root Anchors

Multi-owner verbs (`show`, `clear`, `monitor`, `delete`, `set`, `update`) keep a
bare anchor in the central package `internal/component/cmd/<verb>/`. The anchor
declares only truly generic commands (cross-plugin aggregations, process-global
introspection). Each owner container-merges its subtree onto the verb root.

A central self-containment test bans every migrated token to prevent drift back.

### What Stays Central

A command stays in the central verb package only when it has no single removable
owner:

- Aggregates a cross-plugin registry (`show policy list`, `show metrics name`)
- Reads the generic core system (`show version`, `show health`, `show uptime`)
- Is process-global (`show system memory`, `show system goroutines`)

## Self-Containment Invariant

Two tests enforce the invariant per verb:

**Central guard** (e.g. `cmd/show/yang/self_containment_test.go`):
a banned-token map listing every owner-migrated command. If any banned token
appears in the central YANG, the test fails.

**Owner presence** (e.g. `plugins/host/yang/self_containment_test.go`):
asserts the owner's YANG declares its commands. If the owner is deleted, the
presence test vanishes with it (correct). If someone moves the command back to
central, the presence test fails (incorrect, caught).

When carving a new command out of a central schema:

1. Add the banned token to the central guard test
2. Add the presence assertion to the owner's YANG test
3. Both halves must exist before the carve is complete

## Handler Registration

Handlers register via `pluginserver.RegisterRPCs()` in an `init()` function, either inside the plugin's `cmd/` package or in the plugin's own package beside its `registry.Register` call (`internal/plugins/as112`, `internal/plugins/cos`):

```go
func init() {
    pluginserver.RegisterRPCs(
        pluginserver.RPCRegistration{
            WireMethod: "ze-host:show-cpu",
            Handler:    handleShowHostCPU,
        },
    )
}
```

The package must be blank-imported (directly or transitively) from
`internal/component/plugin/all/all.go`. The codegen scans for packages
containing `pluginserver.RegisterRPCs` or `yang.RegisterCompiledModule` calls, a
call to a `command` or `command/registry` registrar that `commandRegistrars`
lists, or a `config.RegisterServiceBlock` / `config.RegisterServiceChildren` call
under `internal/component/`, and generates the import list.
A registrar call counts when its qualifier names an import of one of those two
packages (under any alias, or unqualified through a dot import); the two
declaring packages are never owners themselves.

## What the Removal Test Forbids

| Anti-pattern | Why it fails the removal test |
|--------------|-------------------------------|
| A plugin's command spelling in generic dispatch (`internal/component/plugin/server`) | Deleting the plugin leaves dead BGP or iface knowledge in shared code |
| A plugin's subtree in a central verb schema, such as `show bgp ...` in `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | Deleting the plugin leaves a `show bgp` branch with no handler |
| Plugin handlers registered from a central verb package (`internal/component/cmd/show`, `internal/component/cmd/delete`) | Deleting the plugin leaves the central package referencing gone symbols |
| Help, usage or inventory strings that hardcode a plugin's commands in a generic package | Deleting the plugin leaves help advertising commands that no longer exist |
| The CLI helper (`cmd/ze/internal/cmdutil`) special-casing a plugin's selectors | Selector handling is generic, and per-plugin knowledge belongs to the owner |

### What shared code may carry

Generic command plumbing carries selector scope, not command spelling. The
dispatcher extracts a typed selector value because a YANG `ArgDef` declares it,
and it contains no plugin grammar: not the word `peer`, `bgp` or `bfd`. The
classification rule is ownership before grammar.

<!-- source: internal/component/plugin/dispatch/command.go -- ArgDef selector extraction -->

## Finding the Owner: follow the code, not the wire method

The `ze-<owner>:` prefix on a `WireMethod` names the package that registers the
handler (`docs/architecture/api/wire-format.md`, "Method Naming"), and the
command-contract gate enforces it. That records where the handler lives, which
is not yet proof that it lives with its owner: a handler still in a central
package carries `ze-cmd:`. The owner is what the handler actually calls, and
carving the handler into that owner moves its prefix with it.

| Command (WireMethod) | What the handler calls | Owner |
|----------------------|------------------------|-------|
| `ze-iface:show-route`, `ze-iface:show-neighbor` | `iface.ListKernelRoutes`, `iface.ListNeighbors` (kernel tables through the iface backend) | `internal/component/iface`, not central `show` and not the BGP RIB |
| `ze-bgp:pool-stats` | `bgp/plugins/rib/pool` attribute-pool metrics | The BGP RIB plugin |
| `ze-cmd:bgp-metrics-values`, `ze-cmd:bgp-metrics-list` | The generic core Prometheus registry (`internal/core/metrics`) | Generic, stays central |
| `ze-cmd:bgp-subscribe`, `ze-cmd:bgp-unsubscribe` | The generic `pluginserver` subscription manager | Generic, stays central |
| `ze-cmd:show-policy-list` | The cross-plugin filter-type registry (`registry.FilterTypesMap`) | Generic, stays central |

A command is generic, and stays central, only when it has no single removable
owner: it aggregates a cross-plugin registry, reads a generic core system, or is
process-global (`show warnings`, `show health`, `subscribe`). Everything that
reads one plugin's or one component's state belongs to that owner, even while
its WireMethod still carries the central `ze-cmd:` prefix.

## Carving a Command Into Its Owner

1. **Handler.** Add `func init() { pluginserver.RegisterRPCs(...) }` and the
   handler in the owner package. When the owner package is already
   blank-imported, because it has a `register.go` the generator's `pluginDirs`
   finds or it sits in `rpcDirs`, the registration links with no generator and
   no manual-island change. The handler imports `plugin` and `pluginserver` plus
   the owner's own API, so it creates no import cycle.
2. **Schema, by container merge rather than `augment`.** Add
   `<owner>/yang/ze-<x>-cmd.yang`, a standalone module that re-declares the path
   from the root. The YANG loader unions same-named top-level containers across
   every registered module, so the owner module needs no `import` or `augment`
   of the central schema and has no base-module coupling. Give it a unique
   `namespace` and `prefix`, `import ze-extensions`, and add the embed var and
   the `yang.RegisterCompiledModule` call. A new `<owner>/yang/` package whose
   `register.go` imports `config/yang` is auto-discovered, so re-run the plugin
   import generator to refresh `internal/component/plugin/all/all.go`.
3. **Schema location.** The command YANG lives in `<owner>/yang/`, a sibling of
   `cli` and `cmd`, and never under `<owner>/cmd/yang/`.
4. **Both halves of the invariant.** The owner `yang/` gets a presence test
   asserting its command tokens are declared, and the central verb schema test
   bans the moved tokens.

### Unowned verb roots

A verb whose subcommands belong to several owners, such as `monitor bgp`,
`monitor vpn ipsec` and `monitor ping`, does not declare its root container
inside any one plugin. Declaring it there means deleting that plugin deletes the
whole verb. The root lives in a central, plugin-free package
`internal/component/cmd/<verb>`: a `doc.go` that blank-imports its `yang/`
subpackage. Each owner container-merges only its own subtree onto that root, and
the central package holds no handlers.

The root anchor stays even when it declares zero commands. Once every subcommand
of a verb has carved out, the central verb schema is a bare `container <verb>`
with no `ze:command` leaf of its own. `internal/component/cmd/clear` is the
precedent: `clear interface counters` (iface), `clear dns cache` (resolve),
`clear vpn ipsec sa` (ike), `clear l2tp ...` (l2tp) and `clear bgp rib ...`
(bgp) are all owner-owned, so `ze-cli-clear-cmd.yang` declares only the bare
anchor. Owners attach to it two ways, and the second has a hard dependency on
it:

- **Container merge.** The owner declares its own
  `container <verb> { container <noun> ... }` and the YANG loader unions
  same-named roots. iface, resolve and ike use this for `clear`. New carves use
  this shape, because it creates no base-module coupling.
- **Augment.** The owner declares `augment "/<prefix>:<verb>"` against the
  anchor module. l2tp and bgp use this for `clear`, through
  `augment "/cliclearcmd:clear"`. An augment names its target module, so
  deleting the anchor breaks every augmenting owner's build. That is the
  concrete reason the bare anchor remains.

### Dedicated feature modules

When one feature spreads across several verbs, a one-shot root command, a `show`
view, a `monitor` stream and a `resolve` variant, the feature gets its own
module `internal/component/<feature>` that owns every one of those commands,
rather than scattering them across the verb packages. When two such modules
would share low-level primitives, ping and traceroute both build ICMP echo
packets and resolve targets, those primitives are extracted to an
`internal/core/<x>` package such as `internal/core/probe`, so neither feature
module depends on the other or on a central verb package.

## Registration Over Hardcoding: the CLI client too

The registration discipline covers the CLI client model, not only the daemon's
command and schema tree. The daemon registers streaming views generically with
`pluginserver.RegisterMonitorProvider(MonitorProvider{Prefix, CreateFn})` and
`RegisterStreamingHandler(prefix, handler)`, resolved by longest-prefix
`matchesPrefix`. The Bubble Tea client mirrors this with its own view registry.

The anti-pattern is each rich live view (dashboard, traceroute, ping, traffic)
adding its own field, factory, state and dispatch to the core `cli.Model`, wired
one at a time in `cmd/ze/hub/session_factory.go` and
`internal/component/cli/client/main.go`. Every new view then edits the core
struct in four or five places, which is the opposite of a core that discovers
features through a registry.

The shape in the tree is the client-side view registry in
`internal/component/cli/view_registry.go`: `RegisterView(viewSpec{key, prefix,
matches, start})`, `RegisteredViews()`, and a longest-prefix `resolveView`
copied from `matchesPrefix`. Each view registers from its own
`register_view_*.go` `init()` and hangs its session state off the single
`Model.activeView` handle plus the generic `Model.viewFactories` store, with no
per-feature field. Consumers iterate `cli.RegisteredViews()` and inject each
factory by key through `SetViewFactory` rather than through typed setters. The
`TestModelHasNoPerFeatureViewField` reflection guard fails when a per-feature
field returns.

The same owner registration may declare browser controls through its `browser`
projection. `ViewInfo.Browser` reports that capability; adapters do not keep a
second command inventory. `RunBrowserView` drives the existing `Model` and
`activeView` with a headless Bubble Tea program. Control IDs map to the owner's
existing key handlers, so numeric sorting, stable selection and detail targeting
remain the dashboard's responsibility. The transport authorizes and accounts
the monitor before opening it, and supplies the existing factories/executor
bound to the original caller and request context.

`BrowserViewAvailable` exposes that same argument/pipe-aware selector to the
transport. Hub `view_factory.go` supplies the factory composition for both SSH
and web builds; `view_web.go` installs the original caller's dispatcher for
summary and detail requests. The web action route carries only opaque handles
and declared control IDs, so it cannot select a new command or authorization
policy.

The runner accepts at most eight queued actions, keeps one detached plain-text
frame of at most 64 KiB, and bounds a frame to sixteen controls. It uses no
terminal input, renderer or signal handler. One bounded command worker handles
the registered poll/timer chain, with generation-tagged results. Cancellation
joins the program and worker, explicitly releases the active view, and closes
the model. Probe drains yield after 256 items so incoming data cannot starve
actions. An undeclared action, unsupported command result or exceeded bound
ends the request with an explicit error.

<!-- source: internal/component/cli/view_registry.go -- RegisterView, RegisteredViews, resolveView -->
<!-- source: cmd/ze/hub/view_factory.go -- injectViewFactories -->
<!-- source: cmd/ze/hub/view_web.go -- webViewBinding -->
<!-- source: internal/component/cli/view_browser.go -- RunBrowserView, browserViewCommands -->
<!-- source: internal/component/plugin/dispatch/handler.go -- matchesPrefix -->
<!-- source: internal/component/cli/model_test.go -- TestModelHasNoPerFeatureViewField -->

## The Removal-Compliance Guards In The Tree

The first instance is `TestShowSchemaHasNoBGPPluginCommands` in
`internal/component/cmd/show/yang/self_containment_test.go`. It asserts the
central `show` verb schema declares no part of the `show bgp ...` subtree
(`ze-rib-api:`, `ze-bgp:peer-`, `ze-bgp:show-decode`, `ze-bgp:show-encode`),
because `show rib bgp ...` and `show bgp peer` (and its peer actions) are owned by
`internal/component/bgp/plugins/cmd/{rib,peer}/yang`, and the offline
`show bgp decode` and `show bgp encode` diagnostics are owned by
`internal/component/bgp/cli/yang`. The owner half is
`TestBGPToolsSchemaOwnsDecodeEncode`, which asserts the surface moved rather
than vanished.

Non-BGP owners share one general central guard,
`TestShowSchemaHasNoMigratedOwnerCommands` in the same file. Its banned-token
map grows by one entry per carved owner: flow export, RSVP-TE, LDP, policy
routes, static, VPN IPsec, VPP, the iface kernel reads. Each owner's `yang/`
package holds the matching presence test, such as
`TestRSVPTECmdSchemaOwnsShowRSVPTE`. For `clear`, the pair is
`TestClearSchemaHasNoMigratedOwnerCommands` and, for example,
`TestResolveCmdSchemaOwnsClearDNSCache`.

An owner whose every command is its own, such as static and connected, whose
only commands are the hidden commands of their `show rib` providers, is banned
by its whole wire-method prefix (`"ze-static:`, `"ze-connected:`), so no command
of that owner can drift into the central schema under any name.
<!-- source: internal/component/cmd/show/yang/self_containment_test.go -- TestShowSchemaHasNoBGPPluginCommands, TestShowSchemaHasNoMigratedOwnerCommands -->
<!-- source: internal/component/vpp/yang/ze-vpp-status-cmd.yang -- show vpp container merge -->
<!-- source: internal/plugins/connected/yang/self_containment_test.go -- TestConnectedCmdSchemaOwnsShowRIBProvider -->

## Summary: Where Things Go

| Artifact | Location | Hand-written? |
|----------|----------|---------------|
| Implementation library | Shared code: `component/<name>/` or `core/<name>/`<br>Full-subsystem plugin: `plugins/<name>/` | Yes |
| Config YANG (data model) | Shared subsystem: `component/<name>/yang/`<br>Full-subsystem plugin: `plugins/<name>/yang/` | Yes |
| Command YANG (CLI tree) | `plugins/<name>/yang/`, never `<owner>/cmd/yang/` | Yes (`.yang` only) |
| YANG embed + register | `plugins/<name>/yang/` | Generated |
| RPC handlers | `plugins/<name>/cmd/`, or the owner package | Yes |
| Offline CLI registration | `plugins/<name>/register.go` | Yes |
| Help, usage and completion | Derived from the owner's registry and schema | Derived |
| Doctor check and its unit test | The owner package | Yes |
| Blank imports | `all.go` | Generated |
