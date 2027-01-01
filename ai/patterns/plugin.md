# Pattern: Plugin

Structural template for creating a Ze plugin.
Rules: `ai/rules/plugins.md`. Architecture: `docs/architecture/core-design.md`.

## Also Read

| Rule | When it applies |
|------|----------------|
| `ai/rules/goroutine-lifecycle.md` | OnStarted goroutines, worker patterns, cleanup |
| `ai/rules/plugins.md` (Cross-Boundary Value Types) | Any data crossing plugin boundaries |
| `ai/rules/plugins.md` (DirectBridge) | Sync request/response to/from engine |
| `ai/rules/plugins.md` (EventBus Typed Payloads) | Async broadcast events |
| `ai/rules/plugins.md` | Calling another `internal/component/*` package's function directly instead of through DirectBridge/DispatchCommand |
| `ai/rules/go-standards.md` | Plugin name, YANG prefix, log subsystem |
| Full navigation: `ai/INDEX.md` | |

## File Structure

```
internal/component/bgp/plugins/<name>/
  register.go         # REQUIRED: init() -> registry.Register()
  <name>.go           # REQUIRED: Package doc, logger, RunXxxPlugin()
  <name>_test.go      # Tests
  testdata/
    smoke.ci          # REQUIRED: smoke fixture verified by ./le test smoke check
  yang/               # If plugin has YANG config or command schema
    ze-<name>-conf.yang # hand-written; the only hand-written file here
    embed.go          # GENERATED: //go:embed ze-<name>-conf.yang
    register.go       # GENERATED: init() -> yang.RegisterModule()
```

After creating, run `./le repo update` to update `internal/component/plugin/all/all.go`.

A new plugin directory owes a `features/*.md` declaration that names it in `Components`, carried in the same commit: `./le commit create` refuses it otherwise (`docs/contributing/feature-maturity.md`, "What a commit is refused for").

## register.go Template

```go
package bgp_<name>

import (
    "github.com/ze-software/ze/internal/component/plugin/cli"
    "github.com/ze-software/ze/internal/component/plugin/registry"
    "github.com/ze-software/ze/internal/core/slogutil"
)

func init() {
    reg := registry.Registration{
        Name:        "bgp-<name>",
        Description: "Human-readable description",
        RunEngine:   Run<Name>Plugin,
        // CLIHandler assigned below (closure captures reg)

        // Common optional fields:
        // RFCs:            []string{"4271"},
        // Features:        "yang",           // space-separated: "nlri", "yang", "capa"
        // ConfigRoots:     []string{"bgp"},
        // YANG:            zeyang.Ze<Name>YANG,
        // CapabilityCodes: []uint8{64},
        // Dependencies:    []string{"bgp-rib"},
        // Families:        []string{"ipv4/unicast"},
        // EventTypes:      []string{"update-<name>"},
    }

    reg.CLIHandler = func(args []string) int {
        cfg := cli.BaseConfig(&reg)
        cfg.ConfigLogger = func(level string) {
            SetLogger(slogutil.PluginLogger(reg.Name, level))
        }
        return cli.RunPlugin(cfg, args)
    }

    if err := registry.Register(reg); err != nil {
        panic("BUG: " + reg.Name + ": registration failed: " + err.Error())
    }
}
```

## Main Plugin File Template

```go
// Design: docs/architecture/... -- plugin topic
//
// Package bgp_<name> implements ...
package bgp_<name>

import (
    "context"
    "log/slog"
    "net"
    "sync/atomic"

    "github.com/ze-software/ze/internal/core/slogutil"
    sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
    d := slogutil.DiscardLogger()
    loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

// SetLogger sets the package-level logger.
func SetLogger(l *slog.Logger) {
    if l != nil {
        loggerPtr.Store(l)
    }
}

// Run<Name>Plugin is the in-process entry point.
func Run<Name>Plugin(conn net.Conn) int {
    p := sdk.NewWithConn("bgp-<name>", conn)
    defer func() { _ = p.Close() }()

    p.OnConfigure(func(sections []sdk.ConfigSection) error {
        // Stage 2: receive config
        return nil
    })
    // A plugin with WantsConfig answers a reload: p.OnConfigApply (or
    // sdk.ConfigTx) when it applies a leaf live, or this declaration when it
    // holds nothing a reload can apply (docs/plugin-development/handlers.md).
    p.DeclareAppliesNothing("<why a reload has nothing for this plugin to apply>")

    p.OnEvent(func(eventText string) error {
        // Stage 5+: receive events from engine
        return nil
    })

    ctx := context.Background()
    if err := p.Run(ctx, &sdk.Registration{
        WantsConfig: []string{"bgp"},
    }); err != nil {
        logger().Error("plugin failed", "error", err)
        return 1
    }
    return 0
}
```

## Logger Pattern (MANDATORY)

All plugins use `atomic.Pointer[slog.Logger]` -- NOT a plain variable.
Tests run multiple in-process plugin instances concurrently; plain variables cause data races.

```go
var loggerPtr atomic.Pointer[slog.Logger]
func init() { loggerPtr.Store(slogutil.DiscardLogger()) }
func logger() *slog.Logger { return loggerPtr.Load() }
func SetLogger(l *slog.Logger) { if l != nil { loggerPtr.Store(l) } }
```

## Metrics Pattern (When Needed)

Read `docs/plugin-development/metrics.md` first ("Design decisions", "A Series Is Always Present", "Naming Policy"): every metric has one form, and is there for as long as its object.

Same atomic pattern for metrics:

```go
var metricsPtr atomic.Pointer[<Name>Metrics]
func SetMetricsRegistry(reg metrics.Registry) {
    m := &<Name>Metrics{ /* gauges/counters */ }
    metricsPtr.Store(m)
}
```

Register in `registry.Registration`. The field is typed, so it takes the
registry directly and there is no assertion to write:
```go
ConfigureMetrics: func(reg metrics.Registry) { SetMetricsRegistry(reg) },
```
<!-- source: internal/component/plugin/registry/registry.go -- Registration.ConfigureMetrics -->
<!-- source: internal/component/bgp/plugins/role/register.go -- ConfigureMetrics call site -->

## 5-Stage Protocol

| Stage | Direction | What happens |
|-------|-----------|-------------|
| 1 | Plugin -> Engine | Declare registration (families, commands, capabilities) |
| 2 | Engine -> Plugin | Send config sections (`OnConfigure` callback) |
| 3 | Plugin -> Engine | Declare per-peer capabilities |
| 4 | Engine -> Plugin | Send command registry |
| 5 | Plugin -> Engine | Ready; enter event loop (`OnEvent` callback) |

## Event Delivery

| Plugin type | Callback | Data format |
|-------------|----------|-------------|
| Internal (goroutine) | `OnStructuredEvent` | `*rpc.StructuredEvent` (lazy attrs, zero-copy) |
| External (subprocess) | `OnEvent` | JSON text string |

## Sending Commands

Plugins send commands to the engine as text -- never import sibling plugins:

```go
status, data, err := p.DispatchCommand(ctx, "rib routes 10.0.0.0/24")
```

The engine routes by prefix to the owning plugin's CLIHandler.

## Core-to-Plugin Communication

For choosing between EventBus and DirectBridge, see
`ai/rules/plugins.md` "DirectBridge: Choosing the Right Communication Pattern".
Short version: EventBus for async broadcast, DirectBridge for sync request/response.

## Optional Capabilities

### Route Filters

A BGP route filter takes one of two routes, and the choice is decided by WHEN
the filter's name exists.

**A filter named in CONFIG declares its filter TYPE on the registration.** The
operator writes `policy { <type> NAME { ... } }` at the top-level policy root,
so the instance names are unknown at compile time and none of them can be
registered at Stage 1. `FilterTypes` names the YANG list instead, which the
filter's module adds with `augment "/policy:policy"`. `policy.BuildRegistry`
(`internal/component/policy/registry.go`) discovers each instance from the
`ze:filter` marker on that list, and a chain ref canonicalizes to
`<plugin>:NAME`. The plugin registers `ConfigRoots [policy.RootName]` and lists
`policy.PluginName` in `Dependencies`; a filter type that also reads BGP
settings adds `ConfigReads ["bgp"]` and parses both roots with
`policy.SectionsParser`. The plugin answers each dispatch through its filter
evaluator (below). This is the route `filter_modify` takes:

```go
FilterTypes: []string{"modify"},   // the YANG list name under the policy root
```

A list type that a BGP chain judges in the daemon registers no filter type: it
registers a `match` condition, and a chain reaches the list through a `match`
instance naming it. `filter_prefix`, `filter_aspath`, `filter_aspath_length`,
`filter_community_match` and `filter_path_asn` take this route
(`docs/guide/route-policy.md`, "The `match` conditions").

**A check a feature's config implies is inserted, never required of the
operator.** No config rule refuses a peer for omitting a filter from its
chain. The plugin that owns the procedure declares the member as a filter
insertion (below), and the config loader places it: the RFC 7454 Section 9
upstream check a declared RFC 9234 role implies is `bgp-role:upstream-asn`,
inserted by `bgp-role` (`internal/component/bgp/plugins/role/upstream.go`,
`upstreamInsertions`).

**A filter the plugin's own config implies is a declared insertion.** The
plugin sets `FilterInsertions` (`rpc.FilterInsertion`: the reference it
serves, `import` or `export`, a priority 0-9999, one condition, and a reason
when `Required`) on both `registry.Registration` and the `sdk.Registration`.
The condition is a `config` path under a peer, optionally with values, and for
a compiled-in plugin it MUST name config its own YANG module augments
(`config.CheckFilterInsertionPaths`). Config load places the member on the
peers whose resolved config meets it; no engine or config code names the
plugin (`docs/architecture/api/process-protocol.md`, "Filter Insertion";
`internal/test/plugins/fakefilter` is the worked example).

**A plugin filter registers one evaluator for both transports**, with
`p.OnFilter(eval)`. Running internal, the SDK installs `eval` as the typed
`DirectBridge` filter slot at Stage 5, and the engine calls it on its own
goroutines with its lazy view of the route. Running forked, `answerFilterBatch`
calls it once per route of each `filter-update` batch, in request order. An
error `eval` returns, or a nil verdict, fails that route alone under the
filter's `on-error`:

```go
p.OnFilter(func(route *sdk.FilterRoute) (*sdk.FilterUpdateOutput, error) {
    return judge(route) // reads route.Fields(), route.Raw()
})
```

`eval` honors the fast-path contract: non-blocking and bounded, safe for
concurrent calls, keeping no route or slice past its return, and reading its
state from an atomically swapped snapshot. Its test passes
`sdk.CheckFilterConformance(t, name, eval, routes)` under `-race`, which
checks each clause on both transports
(`docs/plugin-development/handlers.md`, "Route filters").

`OnFilter` is the only filter registration. An evaluator that needs one
`FilterUpdateInput` value calls `route.Input()`, which returns the declared
fields and raw bytes, or a field-read error. It still meets the fast-path
contract.
<!-- source: pkg/plugin/rpc/filter_slot.go -- FilterRoute.Input -->

**Every plugin filter, whatever fixes its name, is an `OnFilter` evaluator.**
No compiled-in filter registry exists: a procedure the plugin's config implies
is a declared filter insertion (`Registration.FilterInsertions`), placed in the
peer's filter list by the config loader, and the operator's filters are named
in that list. Both use the same evaluator: the typed slot when internal and
the `filter-update` batch when forked.
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnFilter, answerFilterBatch -->

### Interface Names in the Config

A feature that works in the default network instance only, and whose config
names an interface or a local address, registers an `InterfaceUse` from
`init()`. The check of the `network` block then refuses a config in which the
feature names an interface of a named instance, because the feature would act in
the wrong instance or not at all. Do not write that check in the plugin.

```go
networkinstance.RegisterInterfaceUse(networkinstance.InterfaceUse{
    Feature:     "a routing rule",              // starts the reason of the refusal
    SchemaPaths: []string{"routing/rule/input-interface"}, // one owner per path
    Kind:        networkinstance.InterfaceUseName,  // or InterfaceUsePattern, InterfaceUseLocalAddress
    Values:      ruleInterfaces,                // the values one config holds, in a fixed order
})
```

It returns an error for an incomplete use and for a path another feature
covers; panic on it with a `BUG:` message, as for every other registration.
<!-- source: internal/core/networkinstance/interface_use.go -- InterfaceUse, RegisterInterfaceUse, ValidateInterfaceUses -->

### NLRI Codec

```go
Families: []string{"ipv4/my-safi"},
Features: "nlri",
InProcessNLRIDecoder: func(family, hex string, addPath bool) (any, error) { ... },
InProcessNLRIEncoder: func(family string, args []string) (string, error) { ... },
```

### In-Process Decoder (for `ze bgp decode`)

```go
InProcessDecoder: func(input, output *bytes.Buffer) int {
    return RunDecodeMode(input, output)
},
```

## Features String

Space-separated flags: `"nlri yang capa"`.

| Flag | Meaning |
|------|---------|
| `nlri` | Plugin provides NLRI encode/decode |
| `yang` | Plugin has YANG schema |
| `capa` | Plugin handles capabilities |

## Plugin vs Component vs Subsystem

| | Plugin | Component | Subsystem |
|-|--------|-----------|-----------|
| Registration | `registry.Register()` in `init()` | Wired in startup code | Hard-coded in reactor |
| Coupling | Loose (discovered via registry) | Tight (direct imports) | Tightest (global state) |
| Removal test | Remove blank import in all.go | Cascade of import errors | Immediate panic |
| Config | Via SDK `OnConfigure` callback | Compiled from built-in YANG | Passed as args |

## Reference Implementations

| Variant | File | Notes |
|---------|------|-------|
| Full-featured (RIB, filters, metrics) | `plugins/rib/register.go` | Reference for complex plugins |
| Capability + decode | `plugins/gr/register.go` | GR plugin with CapabilityCodes |
| Attribute modifier | `plugins/role/register.go` | OTC attribute handling |
| Minimal with filters | `plugins/filter_community/register.go` | Simple filter plugin |
| NLRI codec | `plugins/nlri_ipv4/register.go` | NLRI decode/encode |

## Checklist

```
[ ] Create plugins/<name>/register.go with init() -> registry.Register()
[ ] Create plugins/<name>/<name>.go with atomic logger + Run<Name>Plugin()
[ ] Run ./le repo update (updates all.go)
[ ] Regenerate the snapshots TestRegisteredPluginNames reads, in testdata/:
    go test -tags '<ze_core + features>' ./internal/component/plugin/all/ -update
    (the package path comes BEFORE -update; a package named after a flag the go
     command does not know is read as an argument for the test binary instead)
[ ] If the plugin owns a filter type: add its row to the TestFilterTypeMappings
    expected map, which is exhaustive in both directions
[ ] If YANG config or commands: add the .yang source in yang/ and generate the local compiled Go with ./le yang glue update
[ ] If capabilities: set CapabilityCodes, Features: "capa"
[ ] If NLRI codec: set Families, InProcessNLRIDecoder/Encoder, Features: "nlri"
[ ] If the plugin produces custom event types: set EventTypes (e.g. ["update-rpki"])
[ ] If the plugin adds a runtime dependency: set DoctorChecks (see ai/rules/repo-maintenance.md)
[ ] If the config names an interface or a local address, and the feature works in the default network instance only: register an InterfaceUse
[ ] If route metadata: register keys in docs/architecture/meta/README.md, and create docs/architecture/meta/<name>.md from the template there
[ ] Functional tests in test/plugin/
[ ] Smoke fixture at <package>/testdata/smoke.ci waking plugin workers, verified by ./le test smoke check and ./le test smoke run plugin <name>
[ ] No imports of sibling plugins (use DispatchCommand for inter-plugin communication)
```

`./le repo update` populates the rest: CLI dispatch, plugin runners,
YANG embed and register glue, config roots, family and capability maps, and
decoder maps.

## Sub-Dispatcher Registration

A command group with sub-actions registers each handler rather than switching on
`args[0]`. The dispatcher then owns help, the unknown-command error, and the
"did you mean" suggestion.

```go
var fooDispatcher = newFooDispatcher()

func newFooDispatcher() *subdispatch.Dispatcher {
    d := subdispatch.New("foo", "Foo operations")
    d.Register("bar", runBar, subdispatch.SubMeta{Desc: "Do bar"})
    d.Register("baz", runBaz, subdispatch.SubMeta{Desc: "Do baz"})
    return d
}

func runFoo(args []string) int {
    return fooDispatcher.Dispatch(args)
}
```
