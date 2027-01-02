# Plugin System Reference

How a Ze plugin is registered, what the engine does with each declared field,
and how a plugin reaches the rest of the daemon. The obligations this page
describes are stated in `ai/rules/plugins.md`; the page holds the mechanism.

The wire protocol between the engine and a plugin process is
`docs/architecture/api/process-protocol.md`. Command ownership and the folder
tests are `docs/architecture/command-ownership.md`. The structural template for
a new plugin is `ai/patterns/plugin.md`.

## Where each layer lives

| Layer | Location | Purpose |
|-------|----------|---------|
| Registry | `internal/component/plugin/registry/` | Central registry. A leaf package with no plugin dependencies |
| Family registry | `internal/core/family/` | Cross-component address-family registration: the `Family`, `AFI` and `SAFI` types plus `family.MustRegister` |
| Public SDK | `pkg/plugin/sdk/` | Callback abstraction for external plugins |
| RPC types | `pkg/plugin/rpc/` | Shared YANG RPC types and `MuxConn` for concurrent RPCs |
| Internal plugin | `internal/component/bgp/plugins/<name>/`, `internal/plugins/<name>/` | Plugin implementation plus its `register.go` |
| Composition root | `internal/component/plugin/all/` | Blank imports that trigger every `init()`. Generated |
| CLI shared | `internal/component/plugin/cli/` | `PluginConfig` and `RunPlugin()` |

<!-- source: internal/component/plugin/registry/registry.go -- Registration -->
<!-- source: internal/core/family/registry.go -- MustRegister -->
<!-- source: internal/component/plugin/cli/cli.go -- BaseConfig, PluginConfig, RunPlugin -->

## Registration fields

Each plugin registers exactly one `registry.Registration` from its `init()`. A
refused startup registration in `init()` is a compile-time Ze defect and panics
with `panic("BUG: ...")`, never `os.Exit`.

Registration happens only during package initialization. Go runs every
`init()` before `main`, and `main` in `cmd/ze` calls `registry.Seal` before it
dispatches any command, so a later `registry.Register` changes nothing and
returns an error wrapping `registry.ErrRegistrySealed` that names the plugin.
`TestMainSealsBeforeDispatch` (`cmd/ze/main_seal_test.go`) holds the order.
The other functions that only `init()` calls refuse after the seal the same
way: `AddConfigRead` returns the sealed error naming the plugin and the root,
`RegisterDataPlaneFeature` returns the sealed error naming the feature and its
config path, and `RegisterBuiltinFamilies`, `AddRPCHandlers`, `RegisterSessionFact`,
`RegisterDoctorPlatforms`, `RecordSetup`, `RegisterReactorFactory`,
`RegisterRoutingDistanceResolver`, `SetPacketDecoder`, `SetRIBDumpCallback`,
`SetMRTMessageCallback`, `SetMRTPeerCallback` and `SetFilterDeclarationCheck`,
which return nothing, panic with a `BUG:` message naming the function. A refused
call writes nothing. The setters the daemon calls while it starts (`SetEventBus`,
`SetPluginServer`, `SetMetricsRegistry`, `InjectPluginMetrics`, the
`SetRuntime*` seams, `SetPeerDeclarationsChanged`, `SetNTPSyncProvider`,
`RunBootEffects`) are runtime seams and stay callable; each says so in its
doc comment, and `TestEveryRegistryWriterIsGuardedOrASeam` derives both sets
from the package source and refuses an exported writer that is neither.

`registry.Lookup` and `registry.All` hand out deep clones, and `Register`
stores one: no slice or map of a returned registration, nested ones included,
is shared with the registry, so a caller that writes into one changes nothing
the next reader sees. Function values are shared, since a copy cannot change
them. An accessor that hands out one field's slice (`registry.ClaimsFor`,
`registry.ConfigRootsMap`, `registry.PluginDoctorChecks`,
`registry.StandaloneDataPlaneFeatures`) hands out a copy
too. A per-event caller that needs one field reads it through an accessor
that answers a value (`registry.StartOrderEdges`,
`registry.RegisteredSessionReady`) rather than paying for the clone. Tests
that seal take a `registry.Snapshot` first: it records the seal state,
`Restore` puts it back, and `Reset` clears it.

`registry.LookupWithoutYANG` and `registry.AllWithoutYANG` make detached
copies of the same registration metadata with the compiled schema omitted.
Config validation uses these copies for bus, data-plane, optional provider,
and plugin verifier declarations, and so do the delivery graph, the offline
participant walk, the BGP bus requirement checks and the declared filter
insertions of each peer population build it runs for every validated config,
where a full copy would deep-copy the plugin's compiled schema on each lookup.
The insertion path judge needs only the owning module's name, which
`registry.OwnedYANGModule` answers in place. `registry.FullHandouts` counts
the calls of `Lookup` and `All`, and a validation of a config with a BGP peer
makes none (`TestValidationCopiesNoCompiledYANG`).
A clone is a plain copy of the struct whose slices, maps and pointers are then
replaced by copies. Which fields can hold one is derived from each struct type
once and kept, so a clone does not visit the scalar fields one by one.

A transport fixture uses `registry.WrapRunnerForTest` to wrap the connection
passed to a real engine, for example to hide `DirectBridge` and exercise JSON
RPC. The wrapper replaces a cloned registration without resetting declarations,
setup results or runtime seams. It must be installed before startup; its owner
must stop and join the runner before restoring. Restoration is one-shot and
refuses to overwrite a later declaration change. This helper is for tests only.
<!-- source: internal/component/plugin/registry/seal.go -- Seal, refuseSealedLocked, panicIfSealedLocked, ErrRegistrySealed -->
<!-- source: internal/component/plugin/registry/registration_clone.go -- cloneRegistration, cloneDoctorCheck, detachReferences, referenceFields -->
<!-- source: internal/component/plugin/registry/dataplane_decl.go -- RegisterDataPlaneFeature, StandaloneDataPlaneFeatures, DataPlaneSelector, DataPlaneFeature -->
<!-- source: internal/component/plugin/registry/registry.go -- Lookup, All, ClaimsFor, ConfigRootsMap, StartOrderEdges, RegisteredSessionReady, Snapshot, Restore -->
<!-- source: internal/component/plugin/registry/registry.go -- LookupWithoutYANG, AllWithoutYANG, FullHandouts -->
<!-- source: internal/component/plugin/registry/filter_insertion.go -- OwnedYANGModule -->
<!-- source: internal/component/bgp/config/filter_insertion.go -- declaredInsertions -->
<!-- source: internal/component/config/cli/validate_registry_clone_test.go -- TestValidationCopiesNoCompiledYANG -->
<!-- source: internal/component/plugin/busgraph/delivery_graph.go -- defaultNamespaceDeclarations -->
<!-- source: internal/component/plugin/registry/runner.go -- WrapRunnerForTest -->
<!-- source: internal/component/plugin/registry/doctor.go -- PluginDoctorChecks -->
<!-- source: internal/component/plugin/registry/seal_test.go -- TestEveryRegistryWriterIsGuardedOrASeam -->
<!-- source: cmd/ze/main.go -- main -->

Owner registries outside this package publish through `registry.WithRegistration`.
It holds the same seal lock across validation and publication, so a concurrent
`Seal` cannot interleave between their guard and write. Its publication callback
must not reenter the registry. Engine operation and process-generation cleanup
registration use this guard; neither maintains a second seal.
<!-- source: internal/component/plugin/registry/extension.go -- WithRegistration -->
<!-- source: internal/component/plugin/server/register_engine_op.go -- RegisterEngineOp, RegisterProcessGenerationCleanup -->

`./le plugin registration-sites check` proves the call sites, over the
committed HEAD's Ze packages (never `vendor/`, whose import of the registry Go
refuses). Its registering functions are the registry's exported functions that
reach `refuseSealedLocked`, derived from the registry source, so a new mutator
is judged as soon as it calls the guard. Every call to one sits in a
`register*.go` file, is a direct call (never a function value, never inside a
function literal or a method), and sits in `init()`, in a package-level
initializer, or in a function whose every reference is in turn a direct call
that only such initialization reaches, across packages:
`policy.MustRegisterRIBImport` reaches `AddConfigRead` that way from each Loc-RIB
importer's `init()`. A dot import of the registry is refused. On a pass it lists
how many packages it read and every accepted site; the verify engine runs it
beside the other plugin checks.
<!-- source: internal/le/plugin/registrationsites/registrationsites.go -- Judge, registeringFunctions, judge, initializationOnly -->
<!-- source: internal/le/verify/engine/stages.go -- fullStages -->

`TestBuiltZeRegistersTheDeclaredPlugins` (Linux) proves the static list is the
runtime one. It builds `ze` from the checkout with the daemon tags
(`ze_core ze_distro` and every gate in `feature-gates.txt`), cgo off, runs its
`show plugin list` through `ze cli -c "show plugin list | json"` (answered in
that process, never by a daemon), and requires the rows to name exactly the
plugins `repoinventory.DeclaredPlugins` reads from HEAD, with equal
description, RFCs, capability codes, families, config roots, dependencies,
optional dependencies, start-after names and features, and the same answer to
whether each carries a YANG schema, an in-process NLRI decoder and an
in-process NLRI encoder: every field the row and the walk both carry. The
walk's `SourceDir` and `YANGFiles` are checkout paths a binary does not hold,
and are not compared. A plugin on one side only is
named with its side, and an empty or unparsable runtime list is refused rather
than compared. The binary is built from the working tree, so on a dirty
checkout the failure lists the uncommitted Go files.
<!-- source: internal/le/plugin/registered/registered.go -- BuildZe, ListPlugins, ParseRows, Compare -->
<!-- source: internal/le/plugin/registered/registered_linux_test.go -- TestBuiltZeRegistersTheDeclaredPlugins -->

Four fields are required; the rest are optional. `CLIHandler` is the one with an
exception: a plugin that declares `RunsInProcessOnly` may leave it nil.


| Field | Type | Purpose |
|-------|------|---------|
| `Name` | `string` | Plugin name, hyphenated (`bgp-gr`) |
| `Description` | `string` | Human-readable description for help text |
| `RunEngine` | `func(conn net.Conn) int` | Engine-mode entry point over a single connection |
| `CLIHandler` | `func(args []string) int` | Handler for `ze plugin <name>`. `Register` refuses nil (`ErrNilCLIHandler`) unless the plugin declares `RunsInProcessOnly` |

Optional metadata:

| Field | Type | Purpose |
|-------|------|---------|
| `HideFromSelection` | `bool` | Omits a registration from plugin-name completion. The default is false. A registration that carries a filter type or boot effect without a selectable engine declares true; runtime lookup, complete catalogs and boot effects retain it |
| `RFCs` | `[]string` | Related RFC numbers |
| `Families` | `[]string` | Address families handled, as `afi/safi` |
| `CapabilityCodes` | `[]uint8` | Capability codes this plugin decodes |
| `ConfigRoots` | `[]string` | Config roots the plugin owns. A present root auto-loads the plugin, except a path with `*`, `network/instance/*/<block>`: it gives the plugin its block in each network instance ("A block inside a network instance" below) and loads nothing by itself, so the plugin also declares a `ConfigNeeds` entry on the owner of the instance list. A reload that removes one of them stops the plugin only when the new config holds none of its roots, so the firewall, which owns `firewall` and `system/conntrack`, keeps running when `system conntrack` goes and the `firewall {}` block stays (`rootRemovalStopsOwner`). Nor does it stop a plugin that a plugin which keeps running pulls as a dependency: the reload keeps it, recorded from then on as that plugin's dependency (`keepRequiredProcesses`, `reattributeAutoLoadReasons`) |
| `ConfigReads` | `[]string` | Config roots the plugin reads but does not own. Its config verifier and its schema receive them, and they never auto-load it. `ze config validate` hands them to an in-process verifier, and the daemon's server joins them into the roots it delivers at a commit and a SIGHUP reload, where a change to any of the plugin's roots delivers all of them whole. The server resolves the entry through the plugin's compiled registration identity (`bus { endpoint rpki { internal bgp-rpki; } }` still gets `pki`, whether in-daemon or with `process separate`). A foreign `external` program has no registry row, so any read roots it needs are listed in its Stage 1 `WantsConfig`; for projected reference types such as `policy:address-member`, Ze delivers host-projected values on the plugin's own requested sections instead of granting a raw read root (see [External reference projection and failure attribution](#external-reference-projection-and-failure-attribution)). A read root is delivered and never owned: the transaction lists it as the participant's `WantsConfig`, so it reaches verify and a coarse section apply, and the operation coverage guard never counts it as the reader's (`docs/architecture/config/transaction-protocol.md`). `bgp-rpki` reads `pki` this way, so a `pki`-only config does not start BGP |
| `Dependencies` | `[]string` | Plugin names that must also load. A name this build does not register gives a `*MissingDependencyError` (`errors.Is` `ErrMissingDependency`) and refuses the load (see Dependencies) |
| `OptionalDependencies` | `[]string` | Plugin names the owner uses when present. A missing name is skipped in silence. A name a single-provider `ConfigNeeds` entry lists is pulled only when the config holds that need; a name only a need of several providers lists is never pulled; any other is pulled whenever it is registered |
| `ConfigNeeds` | `[]ConfigNeed` | Config values of the owner's that need one of its `OptionalDependencies`. Each need names a leaf or trailing list `Path` as the operator writes it, the `Value` that needs a provider (or `registry.AnyValue` to match any present value on a leaf or leaf-list), and the `Providers`, any one of which meets it. `Register` refuses a need with an empty path or path element, no value, no provider, or a provider outside `OptionalDependencies`, naming the plugin. An edge plugin may also attach a need to another plugin, the owner, via `registry.AddConfigNeed` from `init()` (used by `address-group` to attach `policy/address-group/*/url` and `policy/address-group/*/dns` with `registry.AnyValue`, and by `connected` to attach `redistribute/destination/*/import` and `network/instance/*/redistribute/destination/*/import` with `Value: "connected"` so `import connected` auto-loads `connected` without a `connected { }` block). The owner may register before or after that call: the need passes the same checks at once and waits for its owner, and `registry.Seal` panics on a need whose owner never registered. The config component judges the needs at load (`LoadConfig`) and at validate and commit (`VerifyPluginConfigMapTransition`) through one check, `refuseAbsentOptionalProviders`. A need holds when the node at `Path`, reached through containers in the `ToPluginMap` form, carries `Value` (a leaf holds `Value`, a leaf-list holds `Value` as a member, a trailing YANG list holds an entry keyed by `Value` when `Value != registry.AnyValue`, and `registry.AnyValue` holds when the leaf or leaf-list is present and non-empty); an absent node or a node of another shape means it does not hold. A path crosses a YANG list by following the list keyword with `registry.AnyEntry` (`*`), and then holds when any entry carries `Value` at the rest of the path; the refusal names each such entry (`bgp ls-export domain core source isis`). `Register` refuses `*` as the first or last element; each owner's `TestConfigNeedPathsExistInSchema` (`configneedtest.PathFault`) refuses an intermediate list not followed by `*`, and accepts a trailing list only when `Value != registry.AnyValue` (list-key match) while continuing to refuse a trailing list for `registry.AnyValue`. A held need whose providers are none of them registered in this build is refused with `ErrAbsentOptionalProvider`, naming the setting and the build tag of each provider (see `feature-gates.md`, "Naming a plugin the build left out"). The verdict is about the build only, never whether a provider is configured. The same evaluator, `config.ConfigNeedHolds`, decides the pull: `ResolveDependencies` pulls the provider of a need that names one provider only when the config holds that need. A need that names several providers names alternatives and pulls none of them, even when it holds: the source the operator configured loads from its own config root (`ConfigNeed.PullsProvider`, see Dependencies). Flow export declares one: `flow-export enrichment bgp` set to `true` needs `bgp-rib`; the BGP-LS exporter declares `bgp ls-export domain * source` set to `isis` or `ospf`, needing that IGP |
| `StartAfter` | `[]string` | Order-only prerequisites when both plugins are selected. Never auto-loads a plugin |
| `ApplyStage` | `ApplyStage` | Boot partition stage (`ApplyStageDefault` or `ApplyStageInterface`). Plugins marked `ApplyStageInterface` (`interface`, `iface-dhcp`) and their transitive dependencies handshake in Boot Stage 1 before hub Stage 2 `OnManagementReady` starts AAA and SSH |
| `RoutingDistance` | `RoutingDistanceDecl` | Declares this plugin as a routing protocol ordered by configured `rib distance` (`Key` for static keys like `"ospf"`, `"isis"`, `"static"`, `"rsvp-te"`, or `ResolveKey` for config-dependent keys like BGP's `"ebgp"` vs `"ibgp"`). Key and `ResolveKey` are mutually exclusive. Compiled-in plugins with config-dependent distance register a resolver via `RegisterRoutingDistanceResolver` in `init()` (read through `GetRoutingDistanceResolver`). External plugins declare a static `routing-distance-key` at Stage 1 |
| `Sends` | `[]rpc.MessageSendDecl` | Bus messages (events and `cli:` command prefixes) this participant sends by default, replacing the deleted lazy `EventTypes`/`SendTypes` declarations |
| `Receives` | `[]rpc.MessageReceiveDecl` | Bus messages this participant receives by default (with optional default source and tag filters). An absent sender leaves a reception dormant and named by `\| implied` and `show event delivery` (custom event/send token auto-load is deleted) |
| `Claims` | `[]string` | Exclusive runtime roles this plugin takes over from another plugin's default |
| `ClaimSessionScope` | `[]rpc.FilterSessionFact` | The BGP sessions the claims and the session-ready report apply to, such as `rs-client=true` for `bgp-rs`. Empty means every session the bus filter reaches |
| `ReplaySourceScope` | `[]rpc.FilterSessionFact` | For the owner of peer-up replay, the BGP sessions whose received UPDATEs its replay needs. Empty means every session that feeds it. A commit refuses a bus filter that keeps one of them from the store the replay reads (`checkReplayStoreRequirements`) |
| `Dissemination` | `[]rpc.DisseminationDecl` | Opaque peer-output roles and their source/destination grant requirements. A declaration creates no grant; an eligible claimant takes precedence only at that destination |
| `ProgramsFIB` | `bool` | The plugin writes or holds the routes the system RIB selects as the operator's FIB choice. A config that names one (by config root, compiled-in bus endpoint, or `--plugin`) gets no data-plane writer added to it |
| `DataPlane` | `string` | The data plane a `ProgramsFIB` plugin reaches, spelled the way `interface { backend }` names it: `kernel`, `vpp`. A data plane has one writer, and a duplicate aborts startup. Empty means the plugin reaches no data plane and is never resolved as a producer's writer: with `NoDataPlaneChoice` (`fib-dummy`) that is the operator's deliberate choice to program none, and without it (`fib-p4`) its client is not written |
| `NeedsDataPlane` | `bool` | The plugin's routes reach forwarding only through a `ProgramsFIB` plugin, so the engine loads the writer for the configured data plane |
| `DataPlaneSelector` | `*DataPlaneSelector` | Backend selector leaf (`LeafPath`), governed config roots (`Roots`), primary selector flag (`SelectsDataPlane`, unique across the registry), and backend list callback (`RegisteredBackends`) |
| `DataPlaneFeatures` | `[]DataPlaneFeature` | Forwarding-plane requirements (`Planes` or `FollowsSelector`, mutually exclusive) and active-in-config rule (`DataPlaneInUseConfigRoot`, `DataPlaneInUsePredicate`, or `DataPlaneInUseSelectedPlugin`). Subsystems with no plugin registration declare predicate features through `RegisterDataPlaneFeature` |
| `HostSideDataPlane` | `bool` | Marks that this declaration acts on the Linux host itself, beside the selected data plane; requires `DataPlane` or at least one `DataPlaneFeatures` entry |
| `PreservesForwardingState` | `func(tree map[string]any) bool` | Whether the routes this plugin installs stay in its forwarding plane when ze stops, under the given configuration. Only a FIB writer that runs is asked: the caller passes the names (`config.FIBWritersThatWillRun` at a start, `registry.LoadedPlugins` in a running daemon). So a writer whose section is absent was loaded by the engine, and answers for its defaults. `registry.ForwardingStatePreserved` answers yes when one of them does, which decides whether BGP records its routes at a planned restart. It does not decide what BGP tells its neighbors (`ForwardingStateFamilies`) |
| `ForwardingStateFamilies` | `[]family.Family` | The address families whose routes this plugin writes in its forwarding plane. `registry.WritersDeclaringFamily` answers which writers declare a family, whatever they do at a stop: the doctor check of `forwarding-state-always` asks it. The declaration alone says nothing about a restart: the routes stay only when `PreservesForwardingState` says yes, and a plugin without that function keeps none. `registry.PreservedFamilies` lists a family only when every running writer that declares it keeps its routes, and `registry.WritersLosingFamily` names the ones that do not. So a declaration without `PreservesForwardingState` keeps the Forwarding State bit of the family clear, whatever another writer keeps. A plugin that has it lists only a family that `HoldsForwardingState` can answer for, because BGP tells its neighbors that the routes of the family survived. `fib-kernel` and `fib-vpp` declare IPv4 and IPv6 unicast, and `fib-vpp` keeps none |
| `HoldsForwardingState` | `func(routes []ForwardingRoute) ([]bool, error)` | Which of the asked routes the forwarding plane holds now, read from the plane and not from a running engine. `registry.ForwardingStateHeld` asks every FIB writer that runs and preserves its routes, and counts a route as held only when each of them holds it. A preserving plugin that declares none, or fails, holds nothing, and the caller reports the error (`docs/architecture/fib/README.md`) |
| `NoDataPlaneChoice` | `bool` | Marks a `ProgramsFIB` plugin with empty `DataPlane` as the deliberate choice to program no data plane (`fib-dummy`). `validateDataPlaneDecl` refuses it without `ProgramsFIB` or with a `DataPlane`, and `evaluateDataPlaneVerdict` refuses it alongside any other `ProgramsFIB` plugin in use |
| `RunsInProcessOnly` | `bool` | The plugin reaches daemon state a forked process does not hold. Config validation refuses `process separate;` for it, the process start refuses it too, and `ze doctor` reports an `external` block that runs it (`doctor-plugin-external-unsupported`). Such a plugin registers no `CLIHandler`: `ze plugin <name>` then exits 1 and prints the problem, the reason and the `internal` endpoint to write (`cli.Run`, `inProcessOnlyError`), while a declaration query (`ZE_PLUGIN_MODE=declare`) is still answered. `l2tp-pool` alone keeps a handler, because its engine refuses a forked start with a reason of its own. A handler that only returns an exit code hides that reason, and `TestInProcessOnlyPluginsSayWhyTheyStop` refuses it over every registered plugin. A plugin that needs only the event bus does not set it. Every other selectable plugin owes a `CLIHandler` that runs it (`TestForkablePluginsHaveARealCLIHandler`) |
| `PeerUpBarrier` | `bool` | The plugin registers the peer on the peer-up event, so End-of-RIB waits for it |
| `SignalsSessionReady` | `bool` | The plugin's routes belong to a peer's initial routing update and it reports `plugin session ready` when they are out. The report counts only when the plugin also declares `FencesLiveForwards`: it then lowers the replay fence, which holds live forwards and the automatic End-of-RIB ("Session-ready reports") |
| `ExitConfirmsCleanup` | `bool` | Exit zero confirms this original engine's native cleanup. The daemon reserves reporting capacity before internal startup or accepted external Stage 1. The live declaration must agree for a compiled internal engine. |
| `FencesLiveForwards` | `bool` | The plugin replays a peer's routes on peer-up while it also forwards live changes to that peer. The engine holds the peer's live forwards and its automatic End-of-RIB until the plugin's session-ready report. Counts only with `SignalsSessionReady`. Stage 1 uses `fences-live-forwards`; bgp-rib, bgp-rs and bgp-rr declare it on both transports |
| `RelaysOnRSFastPath` | `bool` | The BGP route-server fast path forwards received UPDATEs on this plugin's behalf, in place of its cached forward. The fast path reads the compiled bus filter (`DeliveryGraph`): it relays a source only when the compiled filter delivers `bgp:update` (direction `received`) from that source to this endpoint, and reaches a destination only when the compiled filter admits `bgp:update` from this endpoint to that destination — the same filter the cached forward answers to. `registry.RelaysOnRSFastPath` resolves through the endpoint's compiled registration identity. `bgp-rs` declares it |
| `YANG` | `string` | YANG schema content |
| `Commands` | `[]rpc.CommandDecl` | The commands the plugin serves, and what each answer holds. It is the SAME slice the runner sends at Stage 1, taken from the plugin's one `commandDecls()` function, so a reader that links the composition root sees a declaration with no engine started. `./le plugin declarations check` holds the two readings together, in both directions and field by field |
| `FilterTypes` | `[]string` | YANG filter list names this plugin owns, such as `prefix-list`. Names are globally unique; a duplicate aborts startup |
| `DoctorChecks` | `[]DoctorCheckDef` | Doctor readiness checks, config phases only: a `runtime` check is declared at Stage 1 and answered by `OnDoctorCheck`, and the registry refuses it here. `Component` is set from `Name` |
| `HoldsBoot` | `bool` | If a data-plane mismatch would exclude this plugin or remove any node under its `ConfigRoots`, `ze start` refuses with the same verdict as commit. The firewall and policy plugins set it (`plan/records/ruling-essential-services-hold-boot.md`) |
| `FatalOnConfigError` | `bool` | The plugin REFUSING its configuration ends the start also when Ze could run without the plugin, because only an optional dependency loads it. A plugin that the configuration names, or that such a plugin needs, ends the start when it fails, whatever this field says (`optionalOnlyStartups`, `internal/component/plugin/server/startup_optional.go`). A failure to DELIVER the configuration (a closed connection, a timeout, a canceled context) is not a refusal, and this field does not count it (`isConfigRefusal`, `internal/component/plugin/server/startup.go`) |
| `Features` | `string` | Space-separated CLI feature flags, such as `nlri yang capa` |
| `SupportsNLRI` | `bool` | The plugin decodes NLRI from the CLI |
| `SupportsCapa` | `bool` | The plugin decodes capabilities from the CLI |

<!-- source: internal/component/config/dataplane_start_exclude.go -- leavesOutBootHolder -->
<!-- source: internal/component/plugin/registry/forwarding_held.go -- ForwardingStateHeld, ForwardingRoute -->
<!-- source: internal/component/plugin/registry/apply_order.go -- ApplyStage, ApplyStageInterface, RoutingDistanceDecl, RegisterRoutingDistanceResolver, GetRoutingDistanceResolver, validateApplyOrderDecl -->
<!-- source: internal/component/policy/register.go -- init -->
<!-- source: internal/component/policy/address_holds_boot_test.go -- TestPolicyRegistrationHoldsBoot -->

Optional handlers. Each one lets infrastructure code reach a plugin without
importing its package:

| Field | Type | Purpose |
|-------|------|---------|
| `ConfigureEngineLogger` | `func(loggerName string)` | Set the logger for in-process engine mode |
| `ConfigureMetrics` | `func(reg metrics.Registry)` | Called before `RunEngine` so the plugin registers its gauges and counters |
| `BootEffect` | `func(configName string, configData []byte)` | Work the plugin owns that runs once at daemon start, whether or not its engine ever runs. It receives the config text the daemon already read and MUST NOT read `configName` again: a `-` source is a stdin the daemon has consumed. `RunBootEffects` (`registry/boot.go`) runs every registered effect in plugin name order, once, after host tuning, and never on a config reload. Crash capture uses it to harvest the kernel crash record the previous boot left |
| `BeforeStart` | `func(input BeforeStartInput) (stop func())` | Work the plugin owns that must be done before any plugin runs. The plugin server calls it once, in the daemon process, for each registration the startup set selects, in plugin-name order, with the lowered configuration, the store and the event bus. It cannot refuse the start. The function it returns, or nil, runs when the server stops ([Work before the first plugin phase](../hub-architecture.md#work-before-the-first-plugin-phase)) |
| `ConfigureEventBus` | `func(eventBus ze.EventBus)` | Called before `RunEngine` with the bus the plugin emits on |
| `ConfigurePluginServer` | `func(server PluginServerAccessor)` | Called before `RunEngine` with the plugin server, through a leaf interface |
| `RPCHandlers` | `map[string]func(json.RawMessage) (any, error)` | RPC method name to handler, collected by the plugin server |
| `InProcessDecoder` | `func(input, output *bytes.Buffer) int` | Decode function for the CLI fallback path |
| `AttributeJSONDecoders` | `map[uint8]AttributeJSONDecoder` | Path attribute code to the JSON key and renderer `ze bgp decode` uses for an attribute the plugin owns (BGP-LS registers 29). `Register` refuses a code another plugin declared, and an entry with no key or no function |
| `InProcessNLRIDecoder` | `func(family, hex string, addPath, withdraw bool) (any, error)` | NLRI decode without RPC. `addPath` carries negotiated four-octet Path Identifier framing, including identifier zero. `withdraw` selects MP_UNREACH withdrawal semantics; false means announcement |
| `InProcessNLRIEncoder` | `func(family string, args []string) (string, error)` | NLRI encode without RPC |
| `InProcessRouteEncoder` | `func(routeCmd, family string, localAS uint32, isIBGP, asn4, addPath bool) ([]byte, []byte, error)` | Builds a full UPDATE for `ze bgp encode` |
| `InProcessConfigVerifier` | `func([]rpc.ConfigSection) error` | Side-effect-free equivalent of `OnConfigVerify`, used by static, API and CLI validation. Optimization host-bound checks (such as VPP DPDK `rx-queues`/`tx-queues` against kernel `ETHTOOL_GCHANNELS`) run only here (`InProcessConfigVerifier`) and are omitted from live `OnConfigVerify`/`parseVPPTransaction` so lowered NIC limits warn and skip at boot/reload instead of failing daemon startup |
| `InProcessConfigNLRIBuilder` | `func(matchCriteria map[string][]string, isIPv6, forVPN bool) []byte` | Builds NLRI bytes from config-format match criteria |
| `InProcessConfigRouteParser` | `func(req ConfigRouteRequest) (PluginRoute, error)` | Parses an update block's NLRI tokens, next hop and extended communities into the route's NLRI and family-specific attributes. The config dispatcher encodes every other attribute of the block itself |
| `ReloadConformance` | `*ReloadConformanceFixture` | Conformance fixture (`Trees`, `NewHarness`) exercised by `TestEveryParticipantRoundTripsApplyRollbackRestart` across `Apply(A)`, `Apply(B)`, rollback to `A`, and restart with `A`. Every `ConfigRoots`-owning compiled plugin (including `ze_vpp`-gated `vpp` and `fib-vpp`, and out-of-struct registrations via `registry.RegisterReloadConformance`) must provide one (`TestConformanceHasNoExemptParticipants`). Hosts missing an OS/kernel prerequisite (such as Linux `SO_PEERPIDFD`/`pidfs` for VPP sockets on `!linux`) surface `registry.ErrReloadConformancePrerequisite` and skip on non-Linux hosts while remaining mandatory on Linux; `internal/component/plugin/all/reload_conformance_vpp_test.go` wires `--strict` `internal/test/vppstub` under `ze_vpp` |

<!-- source: internal/component/plugin/registry/registry.go -- Registration -->
<!-- source: internal/component/plugin/registry/reload_conformance.go -- RegisterReloadConformance, ReloadConformanceFixture, ErrReloadConformancePrerequisite -->
<!-- source: internal/component/vpp/register_reload_conformance.go -- ConformanceEmulatorStarter, RegisterConformanceEmulatorStarter -->
<!-- source: internal/plugins/fib/vpp/register_reload_conformance.go -- init -->
<!-- test: internal/component/plugin/all/reload_conformance_test.go TestEveryParticipantRoundTripsApplyRollbackRestart, TestConformanceHasNoExemptParticipants -->
<!-- test: internal/component/vpp/queue_check_test.go TestOptimizationLiveVerifyCarriesNoHostRead -->

Runtime Stage 1 registration additionally distinguishes retained-source ownership
(`source-policy-owner`) from lifecycle support (`source-policy`).
`sdk.Plugin.OnSourcePolicy` declares both; an unsupported owner MUST still declare
its ownership, and observers declare neither. These are runtime registration
facts, not plugin names or a central list of state owners.

The server captures the selected declared owners as immutable process/connection
handles. Unsupported owners refuse capture before any callback; replacement
processes cannot acknowledge work for the old lifetime. Prepare follows strict
event application drain. The callback itself owes asynchronous-worker fencing
and downstream settlement under its absolute deadline, on both DirectBridge and
wire transports. The SDK runs the handler on a per-connection worker, so
event delivery continues while it waits. See the process protocol's `source-policy` contract for the
prepare/apply/abort/finalize identity and pin obligations. This transport does not
by itself implement source invalidation.
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput -->
<!-- source: pkg/plugin/sdk/sdk.go -- Plugin.Run -->
<!-- source: internal/component/plugin/server/source_policy.go -- CaptureSourcePolicyOwnersOf, SourcePolicyOwner.Call -->

An observer with deferred work registers `OnEventSettlement`. This declares its
callback at Stage 1. The global quiesce drain first joins applied events, then
waits for that callback on the same process connection. An ordinary synchronous
observer needs no callback. The RIB registers one that joins its existing selected
output dispatcher and pending final source releases; it adds no completion table.
<!-- source: pkg/plugin/sdk/sdk_event_settlement.go -- OnEventSettlement -->
<!-- source: internal/component/plugin/process/manager.go -- DrainEventDelivery -->
<!-- source: internal/component/bgp/plugins/rib/rib_event_settlement.go -- settleEvents -->


`sdk.OnDecodeNLRI` uses the same four-argument callback contract. Both RPC
directions carry the flags as `add-path` and `withdraw` in `DecodeNLRIInput`;
absent flags mean false, so an absent `withdraw` means announcement. The caller
passes negotiation and the enclosing message's action explicitly. Decoders
must not infer either from the bytes or synthesize label bytes to mimic an
announcement. Under RFC 8277 Section 2.4, a withdrawal Compatibility field is
ignored rather than treated as a label stack.

Preservation of unknown optional attributes toward a destination is a
forwarding treatment, `preserve-opaque-attributes`, which a filter in that
destination's export chain sets (`policyview.MustRegisterTreatment`); without
it the core applies ordinary RFC 4271 Section 5 treatment. The route-server
plugin owns the selection for its clients through an inserted export step
(`bgp-rs:transparency`, placed by `session rs-client`), served on both
transports; the body builder and caches consume only the resulting treatment.
Removing that plugin, or naming its step `inactive:`, leaves ordinary
treatment.

A plugin filter's metrics arrive through `Registration.ConfigureMetrics`, like
any plugin's. The engine's own counters (loop detection, the
attribute-modification contract) are wired by the reactor's metrics-enable
block: `filterapi.SetAttrModMetricsRegistry` builds the attribute-modification
counters, because their handlers run whether or not the plugin that supplied
them is running.
<!-- source: internal/component/bgp/filterapi/metrics.go -- SetAttrModMetricsRegistry -->

### A block inside a network instance

A declared config path with `*` names a block in each network instance.
`config.DeclaredRootEntries` is the one function that finds those blocks: for each
declared path it lists the instances that have the block in the previous or in the
new configuration, with the path in the tree, the table and the interfaces. A
comparison of the declared text with a path of the tree never matches, so every
reader of a declared root uses that answer. The sections of a configure, a verify
and an apply are built from it, one for each instance, and a block that went gives
an empty section for its instance. On a reload, a plugin without `ConfigReads`
receives only the instances whose block, table or interfaces changed.

A plugin holds such a path while one instance has the block
(`config.DeclaredRootPaths`). So its process stays when the top-level block goes and an
instance keeps its own, and when the block of one instance goes. It stops when the whole
list of instances goes and nothing else needs it. When that commit is rejected, the
plugin starts again with its blocks.

The operations of a commit are planned for each instance: a decomposer is asked once for
each block that changed, and each operation carries the name of its instance.

A plugin that asks for every root (`*`) receives its verify as one section, and its apply
as one change for each top-level root. A block that changed in an instance is in the
change of `network`.

The tools read the same places. `show config graph` has one section for each block,
the audit of claims reads the `*` as the entry of the list, `ze plugin test` prints one
section for each instance, and a projected reference is resolved against a config in
which that instance is the only one.
<!-- source: internal/component/config/declared_root.go -- DeclaredRootPaths, RootEntry.Resolve -->
<!-- source: internal/component/plugin/server/reload_tx.go -- operationPlan.places, operationPlace.sign, expandWildcardRoots -->
<!-- source: internal/component/config/graph.go -- addPluginRegistryEdges -->
<!-- source: internal/component/config/claims/claims.go -- schemaPath, sameSegments -->
<!-- test: internal/component/plugin/server/instance_autoload_test.go TestInstanceBlockKeepsItsOwner -->
<!-- test: internal/component/plugin/server/instance_operations_test.go TestInstanceOperationsArePlannedApart -->
<!-- source: internal/component/config/declared_root.go -- DeclaredRootEntries, RootEntry -->
<!-- source: internal/component/config/plugin_verify.go -- BuildReloadSections -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- reloadConfigSections -->
<!-- test: internal/component/config/declared_root_test.go TestDeclaredRootEntries -->

## The setup record: a plugin's second declaration

`registry.Register` says what a plugin IS. `registry.RecordSetup(name, outcome,
reason)` says what its setup ACHIEVED. Both are called from the plugin's own
`init()`, both are keyed by the plugin name, and neither reads the other, so a
plugin author never has to know that Go initializes the files of one package in
filename order.

| Outcome | Meaning | Effect on the daemon |
|---------|---------|----------------------|
| `SetupSucceeded` | The setup completed | None |
| `SetupFailedSoft` | The feature is absent and the daemon runs correctly without it | The daemon starts |
| `SetupFailedHard` | The daemon cannot run without it | `hub.run` refuses to start, naming every failing plugin |
| `SetupUnknown` | Recorded nothing. A stored state, never a valid ARGUMENT to `RecordSetup` | None |

The record is optional at the call site, so no existing registration changes.
`show plugin list` carries the outcome on each of its rows, derived from the same
registry, so a plugin that recorded nothing is listed as `unknown` rather than
dropped: absence would read as "not built into this binary", which is precisely
the silence this record exists to remove.

The reason reaches CLI output as data, so a recording site MUST NOT put a
secret in one.
<!-- source: internal/component/plugin/registry/setup.go -- RecordSetup, SetupOutcome, SetupResults -->
<!-- source: internal/plugins/memlock/register_lock.go -- init, the worked example -->

## Two commands on the plugin noun

The plugin component owns both, and each answers one question.

| Command | Question | Population |
|---------|----------|------------|
| `show plugin list` | Which plugins does this binary carry, and what did each one's `init()` record? | `registry.All` joined to `registry.SetupResults` |
| `show plugin declarations` | What does each plugin declare about its command surface? | `registry.SetupResults`, the same set the row above answers for, plus the plugin blocks of a config file named with `config <path>` |

Both are local-data commands, so both answer with no daemon and both render
through every pipe operator.

The second command's row set is wider than the first's, because a config file
can name a plugin whose code is in another binary. Reading such a plugin's
declaration means starting that binary, which is why the state is a field of
the row rather than a promise: a plugin that could not be read keeps its row.

A row's declaration comes from the binary that holds the plugin's code, and the
config block is what says which binary that is. A plugin with no config block,
and a plugin an `internal` block names, are read from the compiled-in
`registry.Registration`, and no process is started. A plugin an `external`
block names is read by starting that block's own `run` command under a shell,
even where this binary carries a plugin of the same name: the block names
another program, so answering it from the registration would put commands that
program does not serve into a row that reads `kind: external`.

`PluginConfig.RunsExternalProgram` states the rule once, and every caller
that asks whether a registration is a block's asks it: dependency expansion,
startup and removal tiers, the roots a plugin reads, and the roots a removed
plugin is recovered for.

The same rule governs DEPENDENCIES and startup ORDER. `ResolveDependencies` and
`TopologicalTiers` take the set of names an `external` block declared, and
expand neither from a compiled-in registration of that name: a named program
declares what it needs over the protocol. Before 2026-09-18 both keyed on the
name alone, so an external plugin called `ospf` started the compiled-in ospf's
`interface` dependency, which refuses on a host with no interface backend, and
the daemon never came up. The auto-load paths pass no such set because
`hasConfiguredPlugin` excludes a configured name before they resolve, and a
transaction's participants pass none because a running process is matched by
name alone there; the cost of the second is one ordering constraint too many,
never a wrong one.

The queried child is started with `ZE_PLUGIN_MODE=declare` and with every
inherited variable in the `ze.plugin.` namespace removed, under any spelling,
so it gets no hub host, no token and no CA. The spelling is load-bearing:
`env.Get` reads a dot and an underscore as one separator and `env.Set` writes
the dotted key with `os.Setenv`, so a drop matching `ZE_PLUGIN_` alone leaves
`ze.plugin.hub.token` in the child's environment. The child writes one
newline-framed Stage 1 `declare-registration` line to stdout and exits; every
other line it writes is ignored. The state field then says which of six
answers the row carries: `declared`, `declared-none`, `no-answer`,
`unstartable`, `timeout` or `not-judged`. A declaration that was read is judged
by the Stage 1 check table before the row reads `declared`: a declaration the
daemon refuses reads `unstartable` with the daemon's own reason, and a binary
that links no check table answers `not-judged`. The wait is `ze.plugin.query.timeout`, 5 seconds by
default, and a child that runs out of it is stopped with everything it started:
the fork puts the plugin in its own process group and the stop signals that
group, because a stop aimed at the shell alone leaves the plugin running its
live start past the budget.

The reader forks that run string itself rather than calling
`(*Process).startExternal`, for two reasons: `internal/component/plugin/process`
imports this package, so a call from here is an import cycle, and that path
discards the child's exit status, which is the one fact separating a plugin that
could not start from a plugin that ran and said nothing. What the two starts
share is shared in one place each: the PATH they compose in `childenv.go`, and
the process group they fork into in `NewSysProcAttr`. The query takes its stop
from `KillGroupOnCancel`, which sets the process group and the kill that
signals it together, because either half alone stops the shell and leaves the
plugin. The live start signals the same group, but on Linux only after the exit
grace `process-protocol.md` describes, so its kill is its own (`pluginGroup`).

The config file is read through a seam rather than a call. This package parses
config and imports `internal/component/plugin` for `PluginConfig`, so the plugin
package cannot import it back; the plugin package declares the reader type and
the config component registers a reader for it from an `init()`. A binary that
links no config parser refuses the `config` keyword rather than reporting that
the file names no plugin. The reader answers, beside each plugin, the declare-mode
run it made to read the file, whatever its outcome. The row is built from that
run, so one command starts a program once. A reader that made no run, as in a
daemon, leaves the start to the row builder.
<!-- source: internal/component/plugin/declarations.go -- declarationRows, declarationRowOf, ConfiguredPlugins, QueryDeclaration -->
<!-- source: internal/component/plugin/childenv.go -- ChildPathEnv, EngineBinDir -->
<!-- source: internal/component/plugin/sysproc.go -- KillGroupOnCancel -->
<!-- source: internal/component/plugin/process/exitwait_linux.go -- newPluginShell -->
<!-- source: internal/core/env/env.go -- InNamespace -->
<!-- source: internal/component/config/register_plugin_declarations.go -- readConfiguredPlugins -->
<!-- source: internal/component/plugin/registry/config_need.go -- ConfigNeed, validateConfigNeeds -->
<!-- source: internal/component/config/optional_provider.go -- refuseAbsentOptionalProviders -->

## One table of Stage 1 checks, and the conformance checker

The checks a Stage 1 declaration must pass are one ordered table,
`stage1Checks` in `internal/component/plugin/stage1/stage1_checks.go`. The
daemon takes its checks from the table: `refuseDriverChecks` runs the
driver-phase entries in `runStartupHandshake`, and `refuseSinkChecks` runs the
sink-phase entries in `onRegistration`. The order is part of the contract,
because the first failed check is the reason the plugin reads. The validator
functions stay in their own files. The table holds what the call sites held
before: the order, the wrap prefix and the log line of each refusal.
<!-- source: internal/component/plugin/stage1/stage1_checks.go -- stage1Checks, RefuseDriverChecks, RefuseSinkChecks -->

Each entry says how it is judged:

| Entry | Judged by | For a program in isolation |
|-------|-----------|----------------------------|
| `isolated` is set | The declaration and the plugin name alone | `JudgeDeclaration` runs it and answers a verdict |
| `live` is set | The daemon the startup sink belongs to | Unjudged, with the daemon state the entry names |
| Phase `stage1PhaseInline` | Its own statements in `onRegistration`, where the check and the write it guards are one step | Unjudged, with the daemon state the entry names |
| Phase `stage1PhaseReady` | The daemon at Stage 5, where a failure refuses a command and keeps the plugin | A verdict whose `KeepsPlugin` is true |
<!-- source: internal/component/plugin/stage1/stage1_checks.go -- stage1Check, stage1Phase -->

`server.JudgeDeclaration` runs the same entries for a program nobody started.
It answers one verdict for each entry that needs no daemon state, in the
daemon's order, with every failure and not only the first. The entries that
need daemon state come back as unjudged. The daemon and a checker therefore
cannot disagree about what a valid declaration is. A judge call writes no log
line: the daemon asks for the refusal log and a checker does not.
<!-- source: internal/component/plugin/stage1/stage1_checks.go -- JudgeDeclaration, stage1Check.refusal -->

The `protocol-providers` entry shows how one member splits between the two
kinds of entry. It is an isolated sink entry, after `command-declarations`,
and `validateProtocolProviderDecls` judges each provider first with
`command.ValidateProtocolProvider`, the one validator a compiled-in provider
passes from `init()`. It then runs only the checks an external plugin owes,
each for a reason the next section admits: the bounds of every list and text,
because the declaration is read off a connection; the protocol, the key and
redirect kinds, the redirect keys and the families, which the registry walk
test judges for a compiled-in provider once every `init()` has run, and which
a Stage 1 plugin arrives too late for; and the hidden command, a command of
the same message whose node in the plugin's own modules carries `ze:hidden`,
because its commands and modules arrive at Stage 1 (a compiled-in plugin's
modules are judged when ze is built). What needs the live provider registry,
a second provider of one command and protocol or a name the command already
holds, is the inline `registration-conflicts` step: `onRegistration`
registers the providers right after the pipes, and `JudgeDeclaration` answers
it unjudged.
<!-- source: internal/component/plugin/stage1/stage1_providers.go -- ValidateProtocolProviderDecls, providerBoundsRefusal, providerArrivalRefusal, providerHiddenCommandRefusal, RegisterPluginProtocolProviders -->
<!-- source: internal/component/plugin/stage1/stage1_checks.go -- stage1Checks -->

The judge reaches `internal/component/plugin` through a seam. The server
package holds the table and imports the plugin package, so the plugin package
cannot import it back. The plugin package declares `DeclarationJudge`, and the
server registers its judge with `SetDeclarationJudge` from an `init()`.
`plugin.JudgeDeclaration` answers `ErrNoDeclarationJudge` in a binary that links
no check table. An empty seam is a refusal, never a pass: `show plugin
declarations` then writes the state `not-judged`, and never `declared`.
`DeclarationJudgement.Refusal` answers the first failed verdict that refuses
the plugin, which is the reason the daemon gives.
<!-- source: internal/component/plugin/declaration_judge.go -- DeclarationJudge, SetDeclarationJudge, JudgeDeclaration, ErrNoDeclarationJudge, Refusal -->
<!-- source: internal/component/plugin/declarations.go -- queriedDeclarationRow -->

A third command on the plugin noun uses the judge:

| Command | Question | Population |
|---------|----------|------------|
| `show plugin conformance run <command> [name <plugin-name>]` | Does this program behave as a Ze plugin? | One row for each registered conformance check |

`conformance.Run` (`internal/component/plugin/conformance`) starts the run
string once with `plugin.QueryDeclaration`, the declare-mode fork `show plugin
declarations` uses, and gives the declaration to `server.JudgeDeclaration`.
Each check registers with `conformance.Register` from an `init()` and answers
its rows from that evidence, so no list names the checks. A documented behavior
that no check judges is registered too, and answers a `not-judged` row with its
reason. A report with no failed row is therefore never read as full
conformance. The rows and the exit codes are in
`docs/plugin-development/testing.md`.
<!-- source: internal/component/plugin/conformance/conformance.go -- Run, Register, Check, Evidence -->
<!-- source: internal/component/plugin/conformance/register.go -- init -->

The command is a local-data command, and it answers on the local route alone.
It starts a program that the command line names, and a daemon that did so for a
remote caller would run that caller's command under the daemon's identity.
`refuseRemoteCaller` refuses every route that is not the caller's own process,
the unmarked route included, with code 2 and the command to run in a shell. The
development launcher reaches the same `conformance.Run` through `le plugin
conformance check run <command> [name <name>]`.
<!-- source: internal/component/plugin/conformance/register.go -- dataConformance, refuseRemoteCaller -->
<!-- source: internal/le/plugin/conformance/actions.go -- runCheck -->

## Dependencies

| Field | Semantics |
|-------|-----------|
| `Dependencies` | Hard. `ResolveDependencies` returns a `*MissingDependencyError` when the named plugin is not registered, and every load path refuses: boot (config-path and unclaimed-family auto-load), a config reload, and an explicit `bus { endpoint ... }` block. The plugin is never started without its dependency. `ze config validate`, editor and API commit, and doctor refuse the same config with the same error |
| `OptionalDependencies` | Soft. The resolver skips the plugin in silence when it is not registered. When it is registered, it is pulled unless a `ConfigNeeds` entry of the owner lists it: then it is pulled only when the config holds one of those needs that names it alone. A need naming several providers is a set of alternatives and pulls none (anomaly and DDoS detection name flow export and traffic usage), because pulling every alternative would start sources nobody configured, each with its own hard dependencies. A config that holds a need whose provider is absent is refused before resolution, at load, validate and commit |
| `StartAfter` | Order only. Never expands the selected set; orders the owner after a named plugin only when both are selected |

The refusal is written for the operator, as an operator error
(`internal/core/opererr`, reached with `errors.As`). It names the plugin, the
dependency and the build tags that carry the dependency, read from the
generated gated-plugin table (`registry.GatedPluginTags`, see
`docs/architecture/plugin/feature-gates.md`, "Naming a plugin the build left
out"), and puts both fixes on its own last line:

```
plugin "a" needs plugin "bgp-bmp", and this build of ze was compiled without it
"a" does not work without "bgp-bmp", so ze refuses to start it
fix: rebuild ze with ze_bgp ze_bmp added to its -tags list, or remove the configuration that loads "a"
```

A dependency that no gate covers and no build registers (a defect in the
plugin's registration) is named as unknown to every build, with no tag: the
fix line then says to remove the configuration that loads the plugin and to
report the name.

A dependency a plugin declares at Stage 1 is checked against the plugins the
daemon runs (`process-protocol.md`, "Ordering Declaration"), and its refusal,
`registry.UnloadedDependencyError`, is the same error with a fix that names
what to configure:

| The dependency is | The fix line names |
|-------------------|--------------------|
| In this build, not loaded | `add 'bus { endpoint <name> { internal <name>; } }' to the config` |
| In no build of ze | `add 'bus { endpoint <name> { external { run "<the command that starts <name>>"; } } }' to the config` |
| Compiled out of this build | The build tags, as above |

Every row also keeps the other fix: remove the configuration that loads the
plugin.

Boot resolves every auto-load set before the first plugin starts. The unclaimed
family set loads after the explicit bus endpoints, so
`refuseUnresolvableDeferredAutoLoad` resolves it up front: a refusal found
only then would leave the earlier phases' plugins running. Explicit endpoints
may already have a held family declaration for parsing the boot configuration.
Their families and codecs enter the runtime registry when their startup tier
accepts the declaration. The preflight still checks the configured families'
internal providers against the runtime registry. Custom event-type and send-type auto-load
are deleted; an absent sender leaves a registered reception dormant and named
by `| implied` and `show event delivery`.

Resolution needs the config it resolves for, because a `ConfigNeeds` entry
decides whether its provider is pulled. Every caller passes a
`registry.NeedHolds` built by `config.ConfigNeedHolds` from that config:
`config.ExpandDependencies` from the tree `LoadConfig` parsed, boot auto-load
from `ServerConfig.ConfigNeedHolds` (the startup tree), and reload auto-load
from the new tree. A nil `NeedHolds` is refused with
`registry.ErrConfigNeedsUnanswered`, never read as "no need holds". A reload
that only changes a leaf still auto-loads: for a running plugin whose
registration declares a need, each registered provider of a need the new tree
holds is resolved and started (`appendHeldNeedProviders`), under the same single-provider rule (`ConfigNeed.PullsProvider`), so turning
`enrichment bgp` on under a running flow export starts `bgp-rib`. The owner
itself is not resolved again, because that would also start every member of
its closure that is not running.

<!-- source: internal/component/plugin/registry/config_need.go -- NeedHolds, ErrConfigNeedsUnanswered, optionalProviderPulled, ConfigNeed.PullsProvider -->
<!-- source: internal/component/config/optional_provider.go -- ConfigNeedHolds, configHoldsNeed -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- refuseUnresolvableDeferredAutoLoad, getUnclaimedFamilyPlugins, appendHeldNeedProviders -->

`ze config validate`, the editor and API commit, and doctor refuse the same
config with the same error, before any daemon runs. They resolve the set boot
starts (`config.refuseUnresolvableDependencies`, called from
`VerifyPluginConfig` and `VerifyPluginConfigTransition`): the plugins the
`bus { endpoint ... }` block declares, asked through `dependencyRequest`
exactly as `ExpandDependencies` asks, and the plugins the config's roots
select. Boot auto-load, reload auto-load and these doors read that selection
from one answer, `registry.PluginsForConfigPaths`, so a config the doors call
valid is one boot can resolve. A minimal build validating a config whose root
needs a compiled-out dependency is refused naming the missing build tag, as its
boot is. The FIB plugin boot adds for the configured data plane is the one
member these doors do not resolve.

The set those doors resolve starts from `ExtractPluginsFromTree`. When that
extraction fails, the set is unknown, so the dependency refusal is not asked:
`verifyTree` reports the extraction failure once, as a
`*config.PluginExtractionError`, and that failure refuses the config as
`LoadConfig` refuses it. Only the `bus { }` block and the command line name
plugins, so no config section can cause this failure. Every door reports it:
`ze config validate` under `config-plugin-extract`, the editor, and the
`config-semantics` check of `ze doctor`.

<!-- source: internal/component/config/loader.go -- PluginExtractionError, ExtractPluginsFromTree -->
<!-- source: internal/component/config/validate_semantic.go -- ValidateSemantics -->
<!-- source: internal/component/cli/validator.go -- Validate, pluginVerifyTransitionError -->
<!-- source: internal/component/config/cli/cmd_validate.go -- runValidation -->
<!-- source: internal/component/plugin/registry/missing_dependency.go -- MissingDependencyError, newMissingDependencyError, UnloadedDependencyError -->
<!-- source: internal/component/plugin/registry/registry.go -- ResolveDependencies, PluginsForConfigPaths -->
<!-- source: internal/component/config/plugin_verify.go -- refuseUnresolvableDependencies, verifyTree -->
<!-- source: internal/component/config/loader.go -- dependencyRequest, ExpandDependencies -->
<!-- source: internal/component/plugin/server/startup.go -- runPluginStartup, refuseBootAutoLoad -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- getConfigPathPlugins, refuseUnresolvableDeferredAutoLoad -->

All three fields reject empty strings and self-edges at registration. Cycle
detection and `TopologicalTiers` walk every edge whose endpoints are both in the
selected set. A selected cycle fails startup even when one edge is order-only.
An absent `StartAfter` target is inert, whether or not that plugin is registered.

BFD uses `StartAfter: ["interface"]`: configured interface selectors must be
published before BFD creates session keys, but a BFD-only configuration must not
activate an interface backend. This preserves raw-interface and empty-interface
BFD startup on platforms without a default interface backend. The order-only
edge does not keep a target loaded after its own configuration is removed.

Static uses `StartAfter: ["bfd"]`: BFD publishes its service in `OnStarted`,
and static asks for it once, in its own `OnStarted`. In one tier static could
start first and run every next-hop without BFD. A static-only configuration, or
a build without the bfd plugin, never loads BFD through this edge.

The DHCP, TFTP and image servers use `StartAfter: ["interface"]`: each binds its
listen-interfaces in its Stage 2 configure, and the interface plugin creates
the VLANs, bridges and dummies of ze's own `interface {}` config in its own
Stage 2 configure. In one tier the server could bind before the device exists
and serve nothing on it until the next reload. A config with no `interface`
section never loads the interface plugin through this edge.
<!-- source: internal/plugins/dhcpserver/register.go -- StartAfter -->
<!-- source: internal/plugins/tftpserver/register.go -- StartAfter -->
<!-- source: internal/plugins/imageserver/register.go -- StartAfter -->

BGP uses the edge for two plugins: `StartAfter: ["interface", "firewall"]`. It
starts after a selected firewall plugin because its Configure publishes the GTSM
filter before it opens the listeners. Without the edge, that publication could
load the default firewall backend before the firewall plugin loads the
configured one. The stop runs in the reverse order, so BGP stops before the
firewall plugin removes the tables of Ze.

For the interface plugin, BGP's Configure builds peer
settings and opens listeners after the selected interface plugin's startup
handshake. On synchronous kernel apply, this places device and address creation
before BGP reads kernel interface scopes and binds. Interface Configure can
instead leave a VPP apply owed until its backend connects; the queued VPP worker
runs that apply asynchronously. The startup graph does not wait for that work to
settle. A BGP-only configuration does not activate the interface plugin through
this edge. The peer-start barrier still waits for every selected plugin to finish
its startup handshake.
<!-- source: internal/component/bgp/plugin/register.go -- StartAfter, OnConfigure -->
<!-- source: internal/component/bgp/reactor/reactor.go -- StartWithContext, StartPeers -->
<!-- source: internal/component/iface/config_apply.go -- applyConfig, applyOwedConfig -->
<!-- source: internal/component/iface/register.go -- runEngine -->
<!-- test: internal/component/bgp/plugin/transport_startup_order_test.go TestBGPStartupPlannerWaitsForSelectedInterfaces -->
<!-- test: internal/component/bgp/plugin/transport_startup_order_test.go TestBGPStartupPlannerWaitsForASelectedFirewall -->

The daemon checks its config-path and explicit startup selections together.
Already-selected explicit prerequisites move into the config-path phase when
needed; unrelated explicit plugins remain later. Thus an explicitly selected
interface provider also publishes before auto-loaded BFD. This does not expand
the selected population or read compiled-in dependency metadata for an external
program. Edges name implementations; dispatch keeps the configured process
labels. `internal links { use interface }` therefore satisfies BFD's interface
ordering edge. When several selected aliases run the same prerequisite, every
instance finishes its handshake before the consumer. The same resolved graph
drives cycle preflight, phase promotion, per-phase handshakes, and reverse-order
configuration removal.
<!-- source: internal/component/plugin/server/startup.go -- selectedPluginGraph, startupSelectedPhases, runPluginPhase -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- stopCollectedProcesses -->

Graceful fallback belongs to the owner. `bgp-rs` is the worked example. It uses
`bgp-adj-rib-in` for replay on peer-up, dispatches the command normally, treats
the engine's `ErrUnknownCommand` string as the plugin-absent signal, logs one
`WARN` per process with `sync.Once`, skips the replay convergence loop, and
continues.

<!-- source: internal/component/plugin/registry/registry.go -- OptionalDependencies, StartAfter, ResolveDependencies, detectCycles, TopologicalTiers -->

## Address family registration

An NLRI plugin registers the families it handles with
`family.MustRegister(afi, safi, afiStr, safiStr)` at package init time. The four
RFC 4760 base families (`IPv4Unicast`, `IPv6Unicast`, `IPv4Multicast`,
`IPv6Multicast`) live in `internal/core/family/registry.go`. Every other family
is owned by its plugin's `types.go`.

| Property | Detail |
|----------|--------|
| One canonical name per family | No aliases. The `afiStr`/`safiStr` arguments form the canonical `<afi>/<safi>` string |
| Conflict is fatal | `family.MustRegister` panics when AFI or SAFI numbers collide with a different name. The same name with the same numbers is a no-op |
| The plugin owns the SAFI name | The `vpn` plugin chose `mpls-vpn`, the `flowspec` plugin chose `flow` |
| External plugins use the protocol | A forked plugin declares families in `declare-registration` at stage 1 with AFI and SAFI numbers. The engine registers their names and numbers with `family.RegisterFamilyBatch` when it accepts the declaration |
| Tests use the helper | `family.RegisterTestFamilies()` registers a SAFI no internal plugin registers |

At cold boot, the daemon has already read the declarations of external
endpoints in the configuration. While an endpoint waits for its startup
tier, BGP can use its declared family name and AFI/SAFI to parse a peer.
After all tiers settle, BGP rebuilds the peers and checks the active decoders.
An encoder-only declaration therefore lets BGP identify exactly which family
lacks a decoder. An undeclared family name is still a configuration error.
Offline validation reads the same numeric identity from the endpoint's
existing declaration query. It can check the peer without starting the
endpoint's run loop.

<!-- source: internal/component/plugin/stage1/early_stage1.go -- readEarlyDeclaration -->
<!-- source: internal/component/plugin/server/server.go -- HeldConfigFamily -->
<!-- source: internal/core/family/registry.go -- MustRegister -->
<!-- source: internal/component/plugin/server/startup.go -- registerPluginFamilies -->

## Startup phases and callbacks

A Process has one startup attempt and one cleanup lifetime. `StartWithContext`
refuses a second attempt on that same object, including after a failed start
or a completed stop. ProcessManager restart and respawn create a new Process.
The selected-output owner token is captured once on the live Process;
generation cleanup reads the same token after its lifetime ends, so it cannot
revoke a same-name successor's resources.
<!-- source: internal/component/plugin/process/process.go -- StartWithContext -->

A plugin can declare `ExitConfirmsCleanup` when its zero exit confirms that it
released its original native resources. The daemon reserves one protected
warning slot before its runner starts. A forked program reserves the slot when
Stage 1 is accepted, before `OnStarted`. A full reservation set refuses startup.
Compiled internal declarations must agree with the live Stage 1 declaration.
An external program never borrows a compiled declaration by name.
<!-- source: internal/component/plugin/process/terminal_cleanup.go -- AdmitTerminalCleanup, CheckTerminalCleanupDeclaration -->

Only the actual internal return, or a zero child exit after reaping and joined
stderr, releases an unused reservation. Failure, a signal or incomplete stderr
retains `doctor-plugin-cleanup` with the original cause and terminal outcome.
Connection closure and a healthy replacement cannot clear it. An ordinary
plugin that makes no declaration keeps its existing exit behavior.
<!-- source: internal/component/plugin/process/terminal_cleanup.go -- finishTerminalCleanup, actualForkCleanupSuccess -->
<!-- source: internal/component/plugin/process/selected_owner.go -- SelectedOwner, SelectedOwnerForCleanup -->

Stage 1 publishes each fully initialized registration record atomically. A
startup worker can inspect another process's declaration while that process
registers, without waiting for the whole dependency tier. Readers receive the
borrowed record and must not mutate it while another goroutine may read it;
publication does not clone the record. A new Process starts with an empty
record, and an explicit nil publication clears it.
<!-- source: internal/component/plugin/process/process.go -- NewProcess, Registration, SetRegistration -->

Stages 1 to 5 of the handshake run per phase. The engine loads plugins across
three phases in series: config-path auto-load, explicit bus endpoints, and
unclaimed families. Custom event-type and send-type auto-load are deleted; an
absent sender leaves a reception dormant and named by `| implied` and
`show event delivery`. It is a normal state with nothing to repair, so doctor
reports no finding for it. A plugin's `OnStarted` fires after its ready acknowledgment
within Stage 5, before plugins of a later phase are loaded. A declared
initializer must return successfully and answer runtime-ready before its tier
completes.

Declared external plugins (from `bus { endpoint <name> { external { run ...; } } }`
or the command line) take an earlier Stage 1 step before the full configuration
parse: boot runs `config.FirstPass`, starts each declared external process once
(`HoldDeclaredPlugins` -> `Manager.StartDeclared`), reads its Stage 1 `schemas`
and participant declarations while keeping the Stage 1 request unanswered on
`pendingStartup`, joins and publishes the external YANG modules once
(`PublishExternalModules`), and only then parses the full configuration and
constructs the plugin server. When the plugin's startup tier runs later,
`Manager.SpawnMore` hands back the held process and replays its kept Stage 1
request so every Stage 1 check runs against the published schema and the
process is never forked twice. External plugin declarations and their modules
are fixed for the life of the daemon: a reload that changes `external`
declarations is refused (`RefuseChangedDeclarations`), and a restarted plugin
that declares a different module set is failed at Stage 1 (`refuseChangedSchema`,
`doctor-plugin-schema-changed`), naming a restart of `ze`.
<!-- source: internal/component/plugin/stage1/early_stage1.go -- HoldDeclaredPlugins -->
<!-- source: internal/component/plugin/manager/manager.go -- StartDeclared, SpawnMore -->
<!-- source: internal/component/plugin/server/reload_declarations.go -- RefuseChangedDeclarations -->
<!-- source: internal/component/plugin/stage1/stage1_schema.go -- RefuseChangedSchema -->

`ProcessManager` stays strictly single-name (Option B2): each built-in routing
plugin runs as one VRF-aware process serving all configured network instances
with zero `(instance, name)` composite process keys and zero `declares-only`
ghost copies.

**External endpoint VRF pinning (`bus > endpoint > network-instance`).** An
operator can attach an unmodified external plugin or ExaBGP script to a named
VRF via `bus { endpoint <name> { network-instance <vrf>; external { ... } } }`.
Validation runs in two stages: `parseSingleEndpointConfig` (reached from both
`config.FirstPass`/`ExtractPluginsFromTree` and `ValidateBusConfig`) checks
label syntax (`"default"` or 1..15-byte `network-instance-label`) and refuses
`network-instance` on any `internal` endpoint with an operator error and fix,
while full-tree `ValidateBusConfig` (backed by `ze:reference "network-instance"`)
refuses undeclared VRF names. At runtime, `DeliveryGraph` delivers only `<vrf>`
events to the pinned endpoint with `omitInstance = true`, and `plugin/server`
stamps absent `network-instance` on inbound RPCs with `<vrf>` and refuses any
cross-VRF mismatch fail-closed (`doctor-plugin-request-refused`). The
dispatcher refuses another instance typed in the text of a command the same way
(`InstanceRefusal`).

**Per-VRF `FilterInsertions`.** Declared filter insertions are evaluated per
VRF `bgpTree` (`insertDeclaredFiltersInInstance`, `anyPeerHoldsInInstance`,
`insertForPeerInInstance`, `PeersForInstanceFromConfigTree`,
`PeersByInstanceFromConfigTree`) so `any-peer` conditions in one VRF never
leak into another VRF and VRF-pinned external endpoint insertions apply only
to their pinned VRF (`ProcessFilterInsertions.NetworkInstance`,
`RuntimeFilterInsertionsForInstance`, `SetRuntimeLoadedPluginsForInstance`).
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- leaf network-instance -->
<!-- source: internal/component/plugin/bus_config.go -- BusConfig, ParseBusConfigFromMap -->
<!-- source: internal/component/config/bus_validate.go -- ValidateBusConfig, parseSingleEndpointConfig -->
<!-- source: internal/component/plugin/registry/filter_declaration.go -- ProcessFilterInsertions, RuntimeFilterInsertionsForInstance, SetRuntimeLoadedPluginsForInstance -->
<!-- source: internal/component/bgp/config/filter_insertion.go -- PeersForInstanceFromConfigTree, PeersByInstanceFromConfigTree, insertDeclaredFiltersInInstance, anyPeerHoldsInInstance -->

Before the first phase starts,
the engine resolves the dependencies of the config-path and unclaimed-family
sets, and refuses startup when one names a plugin this build lacks (see
Dependencies).

One required plugin failure aborts the startup tier by owner ruling, so every
server error path calls `PluginFailed` and `proc.Stop()`. The sole boot-time
exception is a plugin loaded only by an optional dependency
(`internal/component/plugin/server/startup_optional.go`): it handshakes alone,
and if it fails Ze starts without it under `doctor-plugin-stopped`. Never widen
this exception to a plugin named in configuration. Its rollback clears its
loaded mark, so `leftOutRegistrations` is what prevents later boot phases from
re-selecting it, and the drop re-records its auto-load reason so the owning
plugin can still orphan-stop it later. A loaded chain that fails still aborts
the phase, and the "ze started without" log line waits for
`signalStartupComplete`. A reload that needs the left-out plugin starts it as
required; if that reload is refused, `holdDownOnReject` and `restoreHeldDown`
restore its prior held-down state, reason, respawn state, gauge series, and the
objects of its metrics (`ProcessManager.HeldDownOf`), while a newer accepted reload settles an older
scope's record as accepted (`finishWithLock`).
<!-- source: internal/component/plugin/server/startup_optional.go -- leftOutRegistrations, optionalOnlyStartups, holdDownOnReject, restoreHeldDown -->
<!-- source: internal/component/plugin/process/stopped.go -- ProcessManager.HeldDownOf -->
<!-- source: internal/component/plugin/server/reload_tx.go -- finishWithLock -->

Each dependency tier freezes its largest accepted Stage1 `apply-budget` when
registration completes. For the configure barrier, a positive environment
stage timeout allows at least that much work, capped at 600 seconds. An explicit
endpoint `timeout` leaf still wins, other stages keep their ordinary bounds,
and the startup context can cancel earlier. An operator or rollback restart
captures the outgoing process's accepted allowance before replacement and uses
it for the configure window of its bounded handshake. A declared `started-handler`
adds a separate initializer window with that allowance; explicit stage timeouts
still win. Unbarriered ad-hoc sessions retain their caller's lifetime as their
only bound; failure-policy restarts use `boundedRestartHandshake` under
`txLock`, honoring any accepted `apply-budget` and `started-handler` window.
Declare the time needed for initial configuration
and local initialization as well as later configuration applies.
<!-- source: internal/component/plugin/startup_budget.go -- DeclareConfigureBudget, ConfigureStall -->
<!-- source: internal/component/plugin/server/startup_budget.go -- declaredConfigureBudget, startupStageStall, previousStartupBudget, restartStartupHandshakeBound -->

The config-path phase and config reload both resolve the FIB writer through the
single judgement `registry.JudgeDataPlaneWriter`. When any plugin that will run
declares `NeedsDataPlane`, and no `ProgramsFIB` plugin is chosen by the
configuration (through a `ConfigRoots` block, a compiled-in `bus > endpoint`,
or `--plugin`), the engine adds the plugin whose `DataPlane` matches the
backend `interface { backend }` selects. A compiled-in `bus > endpoint` is a
producer that will run, in-process or `process separate`, so boot's config-path
phase counts it although the explicit phase starts it: the writer and its own
dependencies (`rib` for `fib-kernel`) start first. A foreign program an
`external { run }` block names is not the compiled registration that shares
its name, declares its own needs, and counts as no producer.

A producer that a held `ConfigNeeds` entry pulls counts when the path of the need
is configuration that the producer declares, in `ConfigRoots` or `ConfigReads`
(`registry.HeldNeedProducers`). The static routes of a network instance or of a routing
table are such configuration, so they load the writer. An IGP that `bgp ls-export` pulls
is not: the path is a setting of BGP, so the IGP runs and loads no writer at boot. `ze doctor`,
the kernel capability checks and
the offline `| implied` evaluation judge the same set. `config.FIBWritersThatWillRun` answers
which writers a start loads for a configuration, the one that the engine adds included. The kernel
capability checks use it, and so does BGP at its start, which asks before any plugin runs whether
the routes survived a restart. A plugin given with `--plugin` counts as a written one. That is the
`--plugin` of the process that asks: `ze doctor` and `ze config validate` count what their own
command line has, and not that of a daemon. An endpoint or a `--plugin` that has the name of a
FIB plugin and runs a foreign program keeps boot from adding a writer (`hasConfiguredPlugin`), so
the answer is then empty, unless the configuration chooses another FIB plugin.

That answer is not what a daemon runs after a reload, which keeps the writer that the engine
added (row 3 below). A caller in a running daemon asks `registry.LoadedPlugins`, which the plugin
server answers from its processes. BGP does so at a planned restart, before it records the routes
that the forwarding planes hold. When no plugin server answers, it records nothing and reports it.
<!-- source: internal/component/bgp/retainedroutes/record.go -- runningFIBWriters, fibWritersOfStart -->
<!-- source: internal/component/plugin/registry/filter_declaration.go -- LoadedPlugins -->
<!-- test: internal/component/plugin/server/fib_writers_boot_test.go TestFIBWritersThatWillRunAskBoot -->
<!-- test: internal/component/bgp/config/retained_routes_test.go TestStopRecordsWhatTheRunningWritersHold -->

A reload, and the undo of a rejected
one, ask `registry.HeldNeedProducers` too, for the plugins that they start (`computeWillRunProducers`), so
the commit that adds the first network instance with static routes loads the writer too. A
reload also counts each producer that already runs, whatever loaded it.
<!-- source: internal/component/config/fib_writers.go -- FIBWritersThatWillRun, PluginsThatWillRun -->
<!-- test: internal/component/config/infra/fib_writers_test.go TestFIBWritersThatWillRunMatchBoot -->
<!-- source: internal/component/plugin/registry/dataplane_writer.go -- HeldNeedProducers -->
<!-- source: internal/component/plugin/server/reload_dataplane_writer.go -- computeWillRunProducers -->
<!-- test: internal/component/plugin/server/instance_autoload_test.go TestFirstInstanceBlockLoadsFIBWriter -->
<!-- test: internal/component/plugin/server/instance_autoload_test.go TestInstanceProducerGetsFIBWriter -->

The producers that declare it are
`static`, `ospf`, `isis`, `ldp`, `rsvp-te` and BGP EPE
(`internal/component/bgp/plugins/epe`): none of them names a FIB plugin in
`Dependencies`, and `TestNoRegistrationDependsOnAFIBWriter`
(`internal/component/plugin/all/all_test.go`) refuses a registration that does.
So `static { route ... }` or `ldp { }` with no `fib { }` block loads
`fib-kernel` on a Linux host and `fib-vpp` on a VPP deployment, while an
explicit `fib { ... }` block (including `fib { dummy { } }`), a compiled-in
`ProgramsFIB` bus endpoint, or a `--plugin` FIB choice wins because it is
already chosen. The writer of a data plane owns all of its forwarding state, so
the same declaration covers routes and MPLS label entries. When no plugin
programs the selected data plane (or its writer is compiled out),
`JudgeDataPlaneWriter` refuses the load, and `ze doctor` reports the same
refusal through `plugin-dataplane-writer`.

Startup, reload and `ze doctor` read the data plane through one function,
`ConfigDataPlane`, which asks the registered primary `DataPlaneSelector`. When
no plugin registers that selector, or it cannot be read, each of them reports
the refusal for a producer that needs a writer. It is never read as "no data
plane".
<!-- source: internal/component/plugin/server/startup_autoload.go -- ConfigDataPlane, unreadDataPlane -->
<!-- source: internal/component/plugin/server/config.go -- ServerConfig.DataPlaneRefusal -->
<!-- test: internal/component/plugin/server/startup_dataplane_refusal_test.go TestUnregisteredDataPlaneSelectorIsReported -->

On config reload, `judgeReloadWriters` evaluates the whole candidate (the
producers that will run, the candidate's chosen `ProgramsFIB` plugins from the
candidate tree and `LoadConfigResult.CandidateSelection`, and the candidate's
data plane), including remove-only diffs:

1. **Chosen FIB set and producer set unchanged** (and running processes match):
   start nothing and stop nothing.
2. **One or more chosen `ProgramsFIB` plugins**: start any chosen one not
   already running (by endpoint name, compiled identity, and process mode) and
   stop every running `ProgramsFIB` process not in the candidate's chosen set
   (both displaced engine-added writers and changed or removed compiled-in
   `ProgramsFIB` bus endpoints).
3. **Zero chosen `ProgramsFIB` plugins and one or more producers will run**:
   keep an already running engine-added writer (even if `interface { backend }`
   changed); otherwise ask `registry.JudgeDataPlaneWriter` for the configured
   data plane's writer and stop any displaced `ProgramsFIB` process.
4. **Zero chosen `ProgramsFIB` plugins and zero producers will run**: stop
   every running `ProgramsFIB` process. `stopOrderGraph` orders every stopping
   `NeedsDataPlane` producer ahead of any stopping `ProgramsFIB` writer so the
   producer withdraws its routes before the writer stops.

After `stopCollectedProcesses` stops one or more `ProgramsFIB` processes, it
emits `(mpls-fib, writer-stopped)` (`mplsfib.WriterStopped`) once so any
remaining data-plane label writer triggers a targeted label replay once the
displaced writer has unsubscribed.

<!-- source: internal/component/plugin/registry/dataplane_writer.go -- JudgeDataPlaneWriter, DataPlaneWriter -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- appendDataPlaneWriterWithReason, configuredCompiledPlugins, stopCollectedProcesses -->
<!-- source: internal/component/plugin/doctor/check_dataplane_writer.go -- dataPlaneWriterRows -->
<!-- source: internal/component/plugin/server/reload_dataplane_writer.go -- judgeReloadWriters, chosenFIBPlugins, stopOrderGraph -->

| Callback | What belongs in it |
|----------|--------------------|
| `OnStarted(fn)` | Local setup: long-lived goroutines, subscriptions, per-plugin state; return only when the initialized resources are usable |
| `OnRoutingActivate(fn)` | Deferred routing protocol activation (starting BGP peers, opening OSPF or IS-IS sockets, installing static startup routes, opening RSVP-TE transport). Runs after Stage 2 management is ready and Stage 3 handshakes finish, ordered by ascending `rib distance` with a one-second start-to-start stagger across protocols |
| `OnAllPluginsReady(fn)` | Any `DispatchCommand` that targets another plugin's command at startup. The callback fires through the event loop once the dispatcher command registry is frozen, so cross-plugin dispatch resolves, and in the daemon once every engine subsystem has started, so a subsystem's command answers (`docs/architecture/hub-architecture.md`, "Startup Sequence") |

`bgp-rpki` is the reference. Its `adj-rib-in enable-validation` dispatch runs
from `OnAllPluginsReady`. From `OnStarted` it can run before `bgp-adj-rib-in`
loads and fail with "unknown command".

### Boot stage partitioning and routing activation

At boot, `partitionBootStages` splits selected plugins into Stage 1
(`ApplyStageInterface` plugins and their transitive prerequisites) and Stage 3
(all other plugins). After Stage 1 completes, the server invokes its Stage 2
`OnManagementReady` callback so the hub configures AAA and binds SSH before any
routing protocol activates.

Once Stage 3 handshakes complete, `activateBootRoutingPlugins` resolves each
routing plugin's `rib distance` and invokes `SendRoutingActivate`
(`OnRoutingActivate`) in ascending `(distance, name)` order with a one-second
start-to-start stagger. Reload-added routing plugins use `activateRoutingNames`
with the same stagger. A restarted plugin receives `SendRoutingActivate` with
zero stagger once boot routing activation has started, after its peer
declarations are admitted (`activateReplacementRouting`), because its output
calls are refused before that. This callback replaces the retired single-slot
`Coordinator.OnPostStartup` hook.

<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- OnAllPluginsReady dispatch -->
<!-- source: internal/component/plugin/server/routing_activate.go -- partitionBootStages, activateBootRoutingPlugins, activateRoutingNames, activateRoutingProcesses -->
<!-- source: internal/component/plugin/server/restart.go -- admitPeerDeclarationReplacement, activateReplacementRouting -->
<!-- source: internal/component/plugin/ipc/rpc.go -- PluginConn.SendRoutingActivate -->

## Exclusive role claims

When plugin A takes over a role that plugin B performs by default, B learns it
before it can receive its first runtime event.

| Step | What |
|------|------|
| A declares | `Claims: []string{"<role-token>"}` in its `registry.Registration` |
| The engine resolves | It unions the claims of the whole startup set and delivers them on every plugin's stage-2 configure callback (`rpc.ConfigureInput.Claims`) |
| B stands down | It reads `sdk.Plugin.ClaimActive("<role-token>")` from its `OnConfigure` handler |

Stage 2 is part of the sequential handshake, so it completes before stage-5
ready and therefore before `SignalPluginStartupComplete` reaches `StartPeers`.
The token is opaque to the engine: A and B agree on the spelling, and B spells
it itself rather than importing A's package, so deleting A leaves B building and
self-serving.

`OnAllPluginsReady` cannot resolve a role. `sendPostStartupToAll` fans that
callback out on detached goroutines immediately before peers start, so waiting
there deadlocks, and a role resolved from it races the first session by 1 to 2
milliseconds on an idle host.

An unclaimed or unresolvable role reads `false`, so B keeps doing the work. When
a claimant never reaches Running, the engine logs it through
`verifyAdvertisedClaims` and startup continues.

A claim is daemon-wide and delivery is per-peer, so the engine retracts a claim
per event. Each peer-scoped event carries the claimed roles that no process
being fed that event holds: `StructuredEvent.UnheldRoles` on the direct bridge,
and the `unheld-roles` member of the JSON event otherwise. An absent list means
every claim holds, which is the common case.

Reference: `bgp-rs` claims `bgp-peer-up-replay`, and `bgp-adj-rib-in` stands
down.

Peer dissemination has a separate configured-owner lookup. The RIB declares
`bgp-selected-output` as an ordinary role. RS and RR declare and claim that
same token. Each supplies the grant sets its own implementation needs: RIB
needs destination state, received refresh and sent UPDATEs; RS and RR need state
and received OPEN. All three require update
send permission and received UPDATEs plus state on a source of that same
configured process. Destination OPEN is what RS/RR use to capture replay
families. Config-verification and the final selected writer consume these
declarations separately. State delivery identifies the complete ordinary
destination owner for each recipient and captures the exact connection token;
observing state does not add output permission.

Static registration checks declaration shape before storing it. Namespace
and event resolution follow component initialization, at Stage 1 and owner
resolution, so Go's sibling initialization order cannot decide validity. A
runtime declaration, including an empty Claims list, is authoritative; it
never inherits a compiled claim that the process did not declare.

A replacement's Stage-5 bridge does not authorize it to use the previous
process's resolved peer roles. Its own output admission stays held until the
runtime declaration rebuild succeeds, including when a config transaction
defers that rebuild. Both JSON and typed calls use the same process gate;
setup state operations still answer. Post-startup is delivered to the exact
admitted replacement, once. An unchanged successor to a pending replacement
waits for that same reconciliation rather than inheriting the old authority.
<!-- source: internal/component/plugin/process/peer_declarations.go -- RequirePeerDeclarations -->
<!-- source: internal/component/plugin/server/reload.go -- release -->

<!-- source: internal/component/bgp/plugins/rs/register.go -- Claims -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_claims.go -- ClaimActive -->
<!-- source: internal/component/plugin/registry/dissemination.go -- CheckDisseminationDeclarations, CheckDisseminationEvents -->
<!-- source: internal/component/bgp/plugins/rib/rib_dissemination.go -- disseminationDecls -->
<!-- source: internal/component/bgp/plugins/rs/dissemination.go -- disseminationDecls -->
<!-- source: internal/component/bgp/plugins/rr/dissemination.go -- disseminationDecls -->

## Peer-up barrier

A plugin that decides, on the peer-up event, whether a peer can receive traffic
declares `PeerUpBarrier: true`. The engine then holds that peer's initial-sync
End-of-RIB until the plugin has taken delivery of the event, so "End-of-RIB
sent" implies "every barrier plugin has registered this peer".

| Step | What |
|------|------|
| The plugin declares | `PeerUpBarrier: true` in its `registry.Registration` |
| The engine counts | The barrier-declaring plugins among those the peer-up event is actually delivered to, before the first delivery |
| The engine acknowledges | Each successful delivery result signals the peer's barrier. The result is the plugin's acknowledgement that its handler ran and returned |
| The peer waits | `Peer.waitPeerUpBarrier` runs before the initial-sync End-of-RIB, once the peer-up notification has returned |

The count is taken over the delivery set rather than the registry. A plugin that
declares the barrier but subscribes to no state events never takes delivery, so
counting it would cost every peer the full timeout.

The barrier is separate from the session-ready report below. The barrier says that
a plugin has REGISTERED the peer. The report says that a plugin's peer-up replay is
out, and the last one lowers the replay fence. The End-of-RIB waits for both
([what the marker orders](../behavior/peer-lifecycle.md#what-the-end-of-rib-marker-orders-and-what-it-does-not)).
The dispatcher
delivers the peer-up event to one plugin at a time and waits for each
delivery's result on the FSM callback goroutine (`deliverPeerState`), for an
in-process plugin and an external one alike. The initial sync is started before
that notification and waits for it to return, so it reads the barrier only
afterwards. Each acknowledgement signals the barrier, and when fewer plugins
acknowledged than were counted, the dispatcher lowers the count to what was
acknowledged, which opens the barrier too. The sync therefore normally finds
the barrier open and does not wait.

A plugin may join a write from inside its peer-up handler: `bgp-adj-rib-in`
replays its stored routes there and waits for each chunk to reach the wire. A
joined writer for a session whose initial sync has not opened its gate is parked
behind that gate, and the handler cannot return before the sync has run. The
forward pool therefore tells the session that a writer waits on its gate
(`Session.noteInitialGateWaiter`), and the sync starts at once instead of
waiting for the notification. It writes Ze's own table, opens the gate, which
releases the parked replay, and then holds its End-of-RIB until the
notification has returned and the barrier is open. The order on the wire is
Ze's own table, the joined replay, the End-of-RIB. The BFD client starts before
the notification, so no plugin handler delays it.

The startup convergence hold (`update-delay`) is the exception: while it owns a
session's initial update no sync runs and the gate stays closed. The peer-up
notification waits for the release too, so no peer-up handler runs before it.
The plugins still receive the session's negotiated event, its UPDATEs, its
End-of-RIB markers and its ROUTE-REFRESH messages meanwhile, and `show bgp peer`
answers `established`. A plugin that answers a ROUTE-REFRESH must keep one that comes
before the peer-up, as `bgp-rib` does. The
release starts the sync and the notification together
(`runHeldInitialUpdates`). A session that ends during the hold gives its plugins the
peer-up and then the down. When its peer was removed, it gives them no
peer-up, so a plugin must accept a down that no peer-up came before
([the order at the end of a session](../behavior/fsm.md#reactor-notification)).
<!-- source: internal/component/bgp/reactor/update_delay.go -- holdInitialUpdateWithDelivery, runHeldInitialUpdates, runHeldPeerUpDelivery -->

The wait is bounded. A barrier still shut when the sync reaches it (the
dispatcher could not find the peer to record a signal or the lowered count)
delays the marker to `peerUpBarrierTimeout` (2 s), which releases it with a
WARN naming the peer and the shortfall. A session that ends first ends the
wait at once, with no WARN.

<!-- source: internal/component/bgp/reactor/peer_up_delivery.go -- startEstablishedSession, awaitInitialSyncStart, awaitPeerUpDeliveryForMarker -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- tryDispatchBound -->

`bgp-rs` declares the barrier because `handleState` sets `Up` and captures
`ForwardFrom` in one critical section. An UPDATE taken delivery of before that
lands at or below the peer's cut and belongs to the Adj-RIB-In replay. That
replay sends routes and no withdrawals, so it first waits until Adj-RIB-In has
taken in what each source had sent when the peer came up
([how it waits](../bgp/structural-forwarding.md#receive-validation-and-cache-changes)).
<!-- source: internal/component/bgp/plugins/rs/replay_sources.go -- waitReplaySources -->

<!-- source: internal/component/bgp/server/events.go -- countPeerUpBarrier, deliverPeerState -->
<!-- source: internal/component/bgp/reactor/peer.go -- waitPeerUpBarrier -->

## Session-ready reports

A plugin whose routes belong to a peer's INITIAL routing update declares
`SignalsSessionReady: true` and dispatches
`request peer <addr> plugin session ready session <captured-token>` through SDK
`DispatchCommand` when its replay attempts finish, including an empty replay.
The token comes from the original peer-UP event. The report does one thing: it
lowers the peer's replay fence (below) once every fence owner has reported. It
does not assert successful route delivery.

**The peer's automatic End-of-RIB waits for the fence owners, and for no other
process.** A fence owner sends a part of the peer's initial update, and RFC 4724
Section 4 wants the marker after that update. A process that only creates routes is
treated like a peer (owner ruling, 2026-09-18): it declares no fence, Ze does not wait
for it, and its routes reach the peer before or after the marker
(`docs/architecture/behavior/peer-lifecycle.md`, "What the End-of-RIB marker orders,
and what it does not").

| Step | What |
|------|------|
| The plugin declares | `SignalsSessionReady: true` in its `registry.Registration` |
| The engine names | `Peer.initialUpdateReporters` keeps a binding when the peer grants the route-push rail, the plugin declares, and the peer grants `receive [ state ]` |
| The plugin reports | One `plugin session ready` per establishment, from its peer-up handler, sent even when it had nothing to replay |
| The marker waits | `Peer.awaitFirstRoutes` holds the automatic End-of-RIB until the fence is down. With no fence owner it follows `sendInitialRoutes` directly |
| The engine fences | `Peer.raiseReplayFence` raises the replay fence (`Peer.initialUpdateOwed`) over the named processes that also declare `FencesLiveForwards`, before Established is published. While it is up, a live forwarded change for this peer waits in its forward worker's overflow, and an item marked as part of the initial update (`rpc.StoredRoute.InitialUpdate`) passes (`Peer.forwardOrderHold`) |
| The report lowers the fence | `Peer.SignalAPIReady` credits the report and, once every fence owner has reported, lowers the fence and wakes the forward worker |

The fence exists because a route server's peer-up replay and its live forwards
reach the peer on two rails with no order between them: without it, a live
withdraw could overtake the replayed announce of the same prefix and leave it
installed at the peer. An owner that never reports does not keep it up for ever: the
fence falls after 150 seconds in which no first route was written or decided against,
with a warning that names the owner
(`docs/architecture/bgp/structural-forwarding.md`, "The limit of the fence"). The next
session starts with a fresh set (`Peer.resetAPISync`).

The declaration is VOLUNTARY (owner directive, 2026-09-02). Declaring says WHEN
this plugin's routes belong, not what it may send: a plugin that pushes on its
own schedule is not part of the initial update, declares nothing, and owes no
report. An EXTERNAL plugin declares `signals-session-ready` at Stage 1, and its
report is credited the same way. Declaring `fences-live-forwards` alongside it
opts into the same live-forward hold as a built-in plugin. The daemon reads the
current authenticated Process's Stage-1 declaration, not a retained copy keyed
by its name. Removal, replacement or stop ends that process's answer; a later
external process that omits the opt-in acquires no fence from a same-named
compiled registration. Built-in runners retain their compiled defaults.
<!-- source: internal/component/plugin/server/replay_fence.go -- declaresReplayFence -->
<!-- source: internal/component/plugin/registry/replay_fence.go -- SetRuntimeReplayFence, RegisteredReplayFence -->

The in-tree declarers are `bgp-rib`, `bgp-rs`, `bgp-adj-rib-in`, `bgp-watchdog`
and `bgp-rr`, each of which replays into an establishing peer and
reports at the end of that replay. `bgp-gr` does not declare: it coordinates the
RIB and puts no route of its own into the establishing peer's update.
`redistribute-orchestrator` does not declare either, because its late-join replay
is a request onto the redistribute event bus with a 30 s TTL and no completion
event, so there is no moment at which it can say its routes are out.

The peer-state grant is the third fact for the same reason the peer-up barrier
counts over the delivery set. A process reports FROM the peer-up event, so a
binding the peer never tells about the session can neither push into that
session's initial update nor report it. Naming one used to cost that peer a
fixed 2s on every establishment, which is one of the two reasons the wait was
removed.

The report is credited to the process that SENT it, and a second report from the
same process is not credited twice. A process the expectation set does not name
is not credited, so a plugin the peer attaches for events alone cannot lower
the fence on behalf of one whose replay is still passing. A report that names
no process, or a token from another session, is refused with an error.

The lookup crosses two namespaces, and the plugin server joins them. A peer
uses its configured process name. While a server lookup is installed,
registry.SignalsSessionReady and registry.FencesLiveForwards both read that
server's current Process declaration. A compiled row under the same name cannot
override a genuine external program's flags. This includes forked in-tree
programs. They declare readiness at Stage 1, and the RIB, route server and route
reflector also declare the live-forward fence.

Only a real Internal runner can use its compiled implementation defaults.
plugin.RegistryNames resolves that runner's configured spellings. Missing or
stopped external processes declare neither readiness nor fencing. Static callers
without a runtime lookup keep their compiled answers.
<!-- source: internal/component/plugin/server/replay_fence.go -- sessionReplayDeclarations -->
<!-- source: internal/component/plugin/registry/registry.go -- SignalsSessionReady, FencesLiveForwards -->

<!-- source: internal/component/plugin/registry/registry.go -- Registration.SignalsSessionReady, registry.SignalsSessionReady -->
<!-- source: internal/component/plugin/server/events.go -- (*Server).declaresSessionReady -->
<!-- source: internal/component/plugin/resolve.go -- RegistryNames -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.initialUpdateReporters -->
<!-- source: internal/component/bgp/reactor/peer.go -- Peer.resetAPISync, Peer.raiseReplayFence, Peer.SignalAPIReady, Peer.lowerReplayFence, Peer.forwardOrderHold -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.replayFenceOwners -->
<!-- source: internal/component/plugin/registry/registry.go -- Registration.FencesLiveForwards, registry.FencesLiveForwards -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendInitialRoutes -->

## Whether the configuration asks for a component

A health row exists only for a component that the configuration asks for. The
row MUST NOT ask the component itself: one that stopped, or never started, would
lose the row that reports it. `runningconfig.Asks` answers from the
configuration instead, and `health.RegisterWhen` takes that answer as its gate.

| State | What `Asks` judges |
|-------|--------------------|
| Running | The coordinator's configuration tree, which a reload replaces only when it is accepted |
| Started without a refused block or a mismatched feature | That tree, then the configuration as the operator wrote it |
| No server, no tree, or a written text that cannot be read again | Nothing: the answer is yes, so no failure is hidden |

The hub records what a start left out, and clears the record when it accepts a
reload, because an accepted reload leaves nothing out.

<!-- source: internal/component/plugin/runningconfig/runningconfig.go -- Asks, RecordStartOmission, ClearStartOmission -->
<!-- source: internal/component/ike/engine/health.go -- ipsecHealthApplies -->
<!-- source: internal/component/l2tp/health_applies.go -- healthApplies -->

## Cross-boundary value types

A payload that crosses a plugin or component boundary is a self-contained value
type. A shared type definition such as `family.Family` or `RouteChangeBatch` is a
compile-time contract and stays allowed. What is forbidden is one plugin holding
a pointer to data another plugin allocated.

| Surface | What crosses it |
|---------|-----------------|
| Event bus (`Emit`/`Subscribe`) | Value types only: numeric IDs, `family.Family`, `netip.Prefix`, `netip.Addr`, enum `uint8` |
| Cross-plugin identifiers | Registered numeric IDs, not pointers into a shared registry |
| Cross-component IPC | `*foopkg.Something` as a payload field is refused even when `foopkg` is shared core |
| Registry surfaces | Value types only: IDs, immutable string copies, bits, not pointers to producer-allocated handles |

## Communication patterns

DirectBridge (`pkg/plugin/rpc/bridge.go`) gives typed direct function calls
between the engine and an internal plugin, and bypasses JSON serialization and
socket I/O.

**One `engineOps` entry per RPC:** Every plugin-to-engine runtime RPC lives in
one `engineOps` table entry in
`internal/component/plugin/server/dispatch_registry.go`. The JSON socket path,
the in-process Direct path, and any typed `DirectBridge` setter all derive from
that single entry; never add a second parallel path for one operation.
<!-- source: internal/component/plugin/server/dispatch_registry.go -- engineOp, engineOps -->

| Pattern | Mechanism | Use when |
|---------|-----------|----------|
| Async broadcast, one to many | EventBus (`pkg/ze/eventbus.go`) | A component notifies zero or more listeners about a state change and needs no return value. Example: `(l2tp, session-down)`, `(bgp-rib, best-change)` |
| Sync request and response, one to one | DirectBridge typed handler | The core calls a plugin function with typed arguments and waits for a typed result. Example: `ForwardCached`, `DispatchCommand`, `EmitEvent` |
| Structured event delivery | DirectBridge `DeliverStructured` | The engine delivers pre-parsed event data to internal plugins with no JSON. Example: `StructuredEvent` for BGP UPDATEs |
| Text command dispatch | `DispatchCommand`, over the bridge or the pipe | A plugin sends a text command to the engine's command registry. The slow path, for ad-hoc or external callers |

Builtin typed slots carry a `Set*`/`Has*`/call triplet. An owner operation can
instead declare `EngineOperation.Native` beside its required public JSON handler.
The server binds the actual process generation through one generic
`DirectBridge.DispatchNative` dispatcher, using the same operation registry.
Both owner adapters MUST call the same evaluator and exchange self-contained
values. Native dispatch does no JSON conversion and starts no request goroutine.
<!-- source: internal/component/plugin/server/register_engine_op.go -- EngineOperation, registerEngineOp -->
<!-- source: internal/component/plugin/server/dispatch_native.go -- dispatchPluginRPCNative -->
<!-- source: pkg/plugin/rpc/bridge_native.go -- DispatchNative -->

Structured event delivery, the event payload of each event type, and the
subscription namespace rules are in
`docs/architecture/api/process-protocol.md`.

## One plugin, two ways to reach the bus

A plugin compiled into `ze` and an external plugin are the same thing to Ze.
They differ only in how they reach the bus. A compiled-in plugin registers from
its `init()` when the program starts (`registry.Register`). An external plugin
connects when Ze starts and declares itself in its Stage 1 declaration. What
either one declares is judged by the same code: an external YANG module passes
through the loader checks a compiled-in module passes through, and its config,
commands and parameters reach the same schema, command tree and dispatch.

A rule that applies to external plugins alone exists only when it follows from
that transport, or from arriving after the compiled-in set:

| Rule for an external plugin | Reason |
|-----------------------------|--------|
| Its declaration and modules are read at Stage 1, before the full parse of the config | It reaches the bus by connecting, so its declaration travels at Stage 1 |
| Its declaration and modules change only when `ze` restarts | The set is published once at start (owner ruling) |
| With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration. Detached restore uses the available schema and refuses an unresolved selection before staging | Offline validation can query a program's declaration. The restore source is a backup and cannot authorize execution |
| A module name or namespace already in the set is refused | It arrives after the compiled-in set, so the name already exists |
| A protocol provider's protocol, key and redirect kinds, redirect keys and families are judged at Stage 1, and its lists and texts are bounded there | It arrives after the compiled-in set fixed those names and after the registry walk test judged the compiled-in providers, and its declaration is read off a connection |
<!-- source: internal/component/plugin/stage1/stage1_providers.go -- providerBoundsRefusal, providerArrivalRefusal -->

When a detached configuration restore selects a configuration from a backup,
it uses the available schema to identify the filter inputs. It refuses before
staging if that schema cannot establish the references. Reading the backup
cannot run any program declared in the selected configuration.
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- ReadSelectedRestoreSource -->

A behaviour that differs between the two kinds with no reason of this kind is a
defect. It is fixed, not documented as a limit. A design for a plugin feature
states which of the reasons above, if any, makes an external plugin behave
differently.

### External reference projection and failure attribution

When an external plugin's YANG module uses a projected reference type (such as
`policy:address-member`), Ze discovers every projected path in the joined
schema (`NewProjectionPlan`, `Resolved.WithProjections`) and records an
inferred read dependency (`ProjectionPlan.Reads`) private to that endpoint.
Inferred reads stay separate from ownership: they never enter Stage 1
`wants-config`, `WantsConfigRoots`, `ExternalConfigRoots`, doctor claims, or
auto-load, and Ze never sends raw data or diffs for the dependency root.
Instead, Ze attaches the read-only `resolved` JSON companion alongside `root`
and `data` on the plugin's requested sections during configure, verify, apply,
and rollback or compensation (`BuildEndpointSections`, `BuildReloadSections`,
`BuildEndpointDiffs`).
A path in the block of a network instance belongs to the root
`network/instance/*/<block>`, and Ze refuses a plugin that does not request it.
The `resolved` value of a section has the references of its own instance only.
<!-- source: internal/component/config/yang/projection.go -- NewProjectionPlan, Resolved.WithProjections, ProjectionPlan.Reads, ProjectionPlan.Project -->
<!-- source: internal/component/config/plugin_verify.go -- BuildEndpointSections, BuildReloadSections, BuildEndpointDiffs -->

During `ValidateReferences`, every failure on a leaf declared by an external
module records that module's endpoint in `ValidationError.ExternalEndpoint`
(`referenceWalk.appendError`). At daemon start, `excludeInvalidServiceBlocks`
(`groupScopedFailures`) never scopes an external failure into an enclosing
compiled-in service block whose path prefix happens to cover an augmented
external leaf, and `externalStartupRefusal` preserves the declaring endpoint,
leaf path, offending value, cause, and fix (including pass-2 left-out
definition refusals). Startup therefore refuses cleanly before delivery without
pruning a shared root or another owner's configuration.
<!-- source: internal/component/config/yang/validator_instance.go -- referenceWalk.appendError -->
<!-- source: internal/component/config/service_blocks.go -- groupScopedFailures, externalStartupRefusal -->

**In-process-only vs external hooks:** Some registration hooks exist only in
process or only as an in-process fast path. Check this table before relying on
a hook for a feature a third-party external plugin must also reach:

| Hook | In-process only? | External equivalent / source |
|------|------------------|------------------------------|
| `PeerUpBarrier` | Yes (`registry.RequiresPeerUpBarrier` reads the compiled registry; Stage 1 has no field for it) | None (`internal/component/plugin/registry/registry.go`, `pkg/plugin/rpc/types.go`) |
| `SignalsSessionReady` | No | Stage 1 `signals-session-ready`, recorded via `registry.SetRuntimeSessionReady` |
| `RoutingDistance` / `OnRoutingActivate` | No (`ResolveKey` is compiled-in, and static keys work across processes) | Stage 1 `routing-distance-key` and `defer-routing-activate`, callback `ze-plugin-callback:routing-activate` (`OnRoutingActivate`) |
| `Origin` of `transaction.DecomposeRequest` | Yes. The `config-operation-decompose` message has no key for it | None: the plugin is not told that a reload brings an earlier config back (`docs/architecture/config/transaction-protocol.md`) |
| Further roots of `transaction.RegisterOperationDecomposer` | Yes. Stage 1 refuses a `config-operations` entry that carries a key for them | None: the plugin is asked about its own root alone (`docs/architecture/config/apply-ordering.md`, "A decomposer that plans from further roots") |
| `InProcessNLRIDecoder`, `InProcessNLRIEncoder`, and other `InProcess*` fields | Fast path only | External plugins answer the same operations over RPC (`OnDecodeNLRI`, `OnEncodeNLRI`) |

<!-- source: internal/component/plugin/registry/registry.go -- Registration, RequiresPeerUpBarrier, SetRuntimeSessionReady -->
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput -->
<!-- source: internal/component/plugin/registry/registry.go -- Register -->
<!-- source: internal/component/config/yang/join.go -- Join -->
<!-- source: internal/component/config/yang/publish.go -- PublishExternalModules -->

## The process boundary

A compiled-in plugin runs in-daemon by default, as a goroutine sharing the
daemon's process through `startInternal`, or as a separate forked subprocess
over TLS/RPC when configured with `process separate;` — keeping the exact same
compiled registration identity, state grants, and defaults on either transport.
A foreign `external` program always runs as a forked subprocess through
`startExternal` and holds none of a compiled plugin's grants. Plugin code
reaches the engine through the SDK's RPC layer, which hides the transport
difference.

What authenticates that TLS is documented once, on
[process-protocol.md](../api/process-protocol.md), because it is a property of
the transport rather than of this boundary: `startExternal` hands the child the
engine's certificate authority root, and the child validates the chain against
it.

A plugin that instead calls a plain exported Go function in another
`internal/component/*` package reaches straight into that package's
process-local state. The call works when the plugin runs internal, because the
memory is shared. It does nothing useful when the plugin runs external: it
mutates the subprocess's own disconnected copy of that state. There is no error,
no panic and no log line, so the feature quietly never works.

`./le plugin boundary check` scans for this class. It reads every package under
`Roots`, which asks the composition-root generator for its own
`pluginDirs` list rather than declaring the roots a second time, and
it fails when a plugin package contains a call from the maintained
`dangerousCalls` list with no `.IsInternal()` or `warnIfExternal(` call anywhere
in that same package. `./le plugin boundary roots` prints the derived set. The
check is a presence heuristic: it does not prove the guard covers the call at
run time. An `allowlist` entry covers a package's own legitimate calls to its
own function.

`./le arch tier check` separately rejects production imports into another
plugin's owned implementation, using the composition generator's policy roots
and registration layout. It checks nested plugins and downstream helper imports
as well as direct callers, while preserving shared host contracts, within-owner
packages and actual composition blank imports. See
[module-tiers.md](../module-tiers.md#plugin-import-ownership) for its boundaries
and fixture coverage. `./le plugin imports check` only checks generated
composition freshness. None of these import checks detects feature policy
copied into the core without an import, or proves runtime removeability.

A plugin's COMMAND declaration crosses the same boundary and fails the same
quiet way. `Registration.Commands` is read by anything that links the
composition root, and the `sdk.Registration` a runner passes to `p.Run` is read
by a running daemon. A plugin that declares a command to the second and not the
first is served by the daemon and never named by a catalog built from the tree:
the page is short, and nothing goes red. Both readers therefore call one
`commandDecls()` function, and `./le plugin declarations check` fails with the
package and the command when they disagree.

It fails the other way too. The published catalog is generated FROM the
registration, so a command on the registration that the runner never declares is
a phantom on the website, and a `Shape` or a `Columns` the two literals spell
differently is a catalog describing an answer the daemon does not give. The
catalog reads whether a command is hidden from the `ze:hidden` of its node,
never from either literal. The gate pairs one runner literal to one registration literal per package,
and refuses a package that builds two of either rather than pooling both sides
and answering that they agree.

<!-- source: internal/component/plugin/process/process.go -- startInternal, startExternal -->
<!-- source: internal/le/plugin/boundary/pluginboundary.go -- Roots, dangerousCalls, allowlist -->
<!-- source: internal/le/plugin/declarations/plugindeclarations.go -- Check, readPackage -->
<!-- source: internal/le/plugin/imports/pluginimports.go -- PluginSearchRoots, pluginDirs -->

### Config delivery traps

- **Missing `OnConfigApply` refuses every commit:** A plugin that owns config
  and registers no `OnConfigApply` callback has the missing callback bound to
  `refuseConfigApply` (`pkg/plugin/sdk/sdk_callbacks.go`), so commits fail
  closed rather than answering OK.
- **Returning `nil` for an empty section hides removal:** A config parser that
  returns `(nil, nil)` for both "section absent" and "section emptied/removed"
  causes `OnConfigApply` to skip a real deletion and leave stale runtime or
  kernel state behind (distinguish absent from empty, as `sdk.ConfigTx` does).
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- Plugin.refuseConfigApply -->

## A registered name lives in many loose strings

A plugin or subsystem name is not a single string. It appears in places that all
have to agree, and most of them are loose strings that no compiler checks.

| Consumer | Where to grep | Looks like |
|----------|--------------|-----------|
| Plugin registration | `internal/component/bgp/plugins/*/register.go`, `internal/component/plugin/all/all.go` | `Name: "bgp-gr"` |
| Subsystem logger | `internal/core/slogutil/`, `slogutil.Logger("...")` calls | `slogutil.Logger("bgp.gr")` |
| Env var registration | `env.MustRegister("ze.log.bgp.gr", ...)` | `ze.log.<name>` |
| YANG config keys | `internal/component/*/yang/*.yang`, `grouping` and `container` names | `container gr { ... }` |
| Config consumer | `internal/component/bgp/config/`, any string-keyed lookup in the parsed tree | `tree["bgp"]["gr"]` |
| Dispatch keys | `dispatchCommand("bgp gr ...")`, command prefix matching | `"bgp gr"` |
| Test fixtures | `test/**/*.ci`, `test/**/*.conf`, env vars in tests | `option=env:var=ze.log.bgp.gr` |
| Documentation | `docs/`, `<!-- source: -->` anchors | text references |
| Problem journal | `plan/journal/*.md` | text references |

The mechanical check before a rename:

```
old_name="bgp-gr"  # what you are renaming away from
new_name="bgp.gr"  # what you are renaming to
grep -rn "$old_name" internal/ pkg/ cmd/ test/ docs/ plan/ .claude/ 2>/dev/null
```

Every match is a deliberate keep (vendored code, history, a learned summary) or
a bug.

Subsystem and log keys use dots (`bgp.gr`). Plugin names registered with
`registry.Register()` use hyphens (`bgp-gr`). The two are not the same string,
and the hub canonicalizes hyphen to dot for in-process subsystem names.

## The SDK stays generic

`pkg/plugin/sdk/` carries no plugin-specific code. Adding or removing a callback
type needs one `On*` method in `sdk_callbacks.go` that registers a handler in
the callback map. The event loops, the dispatch logic and the transport layers
are callback-agnostic: they dispatch through `map[string]callbackHandler`
without knowing which callbacks exist.

| Property | Meaning |
|----------|---------|
| No switch on method names in an event loop | Dispatch is a map lookup, not an enumeration |
| No transport-specific handler method | One handler per callback, used by the pipe and the bridge |
| Bye is the only special case | It ends the loop, checked by method name rather than by handler signature |
| A new callback is one `On*` method | `sdk_dispatch.go` and the event-loop code do not change |
| A callback that only reads can say so | Its method goes into `onlyForCaller` beside the defaults. The bridge loop looks the method up there and does not run it for a caller that stopped waiting ([process-protocol.md](../api/process-protocol.md), "A late callback") |
| A callback that takes long can leave the loop | Its `On*` method registers a worker (`setAsyncCallback`) in place of a handler, in a file of its own. The plugin asks for it where there is a choice, as with `OnConcurrentDriftCheck`, because the serial loop is what keeps a callback out of a half-applied commit ([process-protocol.md](../api/process-protocol.md), "Dataplane Drift Declaration") |

<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- On* registration -->
<!-- source: pkg/plugin/sdk/sdk_async_callback.go -- setAsyncCallback -->
<!-- source: pkg/plugin/sdk/sdk_drift_check.go -- OnConcurrentDriftCheck -->

## Proximity

Related code belongs in one folder. The mechanical check is the delete-the-folder
test in `docs/architecture/command-ownership.md`.

| Property | Meaning |
|----------|---------|
| All the code for a concern sits in its folder | Commands, handlers, registration and logic, not scattered across packages |
| No external reference to internals | Infrastructure, the reactor and other units never import a specific plugin or command module |
| A blank import is the only coupling | One `_ "package"` triggers `init()`, and removing it disables the unit cleanly |
| The engine core works with no command module | The reactor, the FSM and the wire layer function without CLI command handlers |

A doctor check follows the same rule. The check, its registration and its unit
test live in the plugin, component, backend or command package that owns the
dependency. `internal/component/doctor` keeps the runner, the user-entry
functional tests, and the checks for dependencies with no narrower owner.

## Registration metadata feeds the website catalog

The website plugin catalog in `../gh-pages/docs/features/plugins/` is generated
from `registry.Registration` fields by `./le site build`, and
`internal/le/site/plugins.go` owns the producer. `Name`, `Description`, `ConfigRoots`,
`Dependencies`, `OptionalDependencies`, `StartAfter` and `YANG` are public catalog data.

Local prose or display metadata goes in a `PLUGIN.md` next to that plugin's
`register.go`, with front matter (`area`, `summary`, `tags`) and a Markdown
body. A new machine fact goes into the registry or the extractor, and the
website renders from that data. Catalog grouping is derived from `ConfigRoots`
and the source path layout, so a package move or a config-root change changes
the generated site.

<!-- source: internal/le/site/plugins.go -- renderPluginCatalog, pluginEntries -->


### RS physical read control

Route-server backpressure dispatches pause and resume through the existing
bound `dispatch-command` operation. The request names the original Peer owner
and physical connection captured by the source worker. Shutdown resumes that
same captured tuple; an address-sharing sibling or replacement connection
cannot inherit the read-gate mutation.
<!-- source: internal/component/bgp/plugins/rs/server.go -- peerReadAction, wireFlowControl, resumeAllPaused -->


### RS cleanup admission and settlement

The RS cleanup handler decodes and seals admission on the ordinary event rail.
It does not wait there for held source workers, store pages or final output.
Its combined settlement function uses the applied request's work deadline to
join departures, UPDATE/validation workers and actual captured output. It
changes removed membership and releases empty source leases only after those
joins succeed. It joins no running peer-up replay. A page read before the
cleanup was sealed cannot send a removed route: each route is judged, and its
output enrolled, under the lock that seals the cleanup. After the cleanup, the
settlement starts each replay that is still owed and does not wait for it. A
replay that fails again, or cannot start, stays owed and does not refuse the
settlement. The cleanup subscription and
this combined callback must be registered together after the complete role
integration is in place.
<!-- source: internal/component/bgp/plugins/rs/retained_settlement.go -- sealCleanup, settleRetainedEvents -->
<!-- source: internal/component/bgp/plugins/rs/target_snapshot.go -- relayWritten -->
<!-- test: internal/component/bgp/plugins/rs/replay_purge_test.go TestPurgeDoesNotWaitForARunningReplay -->

A failed settlement keeps its current obligation and names captured target
identities. Its bounded receipt refers to `ze show bgp rs | status` for the full
current cause, leases and active or unknown output. Completed ordinary refusal
keeps its existing warning; a positive joined-failure receipt proves completion,
not useful output success. Required replay and source-policy output failures
remain current until their original useful work succeeds or its lifetime ends.
<!-- source: internal/component/bgp/plugins/rs/retained_settlement.go -- settlementFailure, lifecycleStatus -->
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- definiteOutputError, sourceRelayFailure, retryCurrentReplays -->

An unknown output is one whose delivery the plugin cannot tell: the engine
call failed without a typed receipt. It gates settlement, source lease release
and later source work until it resolves. Three typed answers are definite and
never recorded as unknown: a joined writer's completion receipt, a refusal
before dispatch, and the engine's refusal of a target session that already
retired (`rpc.ErrTargetSessionRetired`, carried as the update-route
`failure-cause`). The engine can retire a destination's session before the
plugin sees that destination's DOWN, so a source's departure toward it is
refused in that window. Nothing reached the session and its Adj-RIB-Out ended
with it, so the departure owes that target nothing more. An unknown output whose
target session is no longer live is dropped when that destination goes down and
again each time settlement or source work checks for one: no writer can still deliver to a
retired session, and a later session of the same peer is another target. The
error text is never read to decide any of this.
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- definiteOutputError, sendDepartureTo, dropEndedUnknownOutputs, unknownOutputFailure -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration | In ordinary validation, refusing a section because no daemon runs or accepting an unchecked configuration. In detached restore, running a program declared in a backup or staging with unresolved filter references | 52d4c03aec, fb60a51531 | 2026-12-01 |
| Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2): one multi-VRF BGP `Reactor`, one `bgp-rib` holding `default` and per-VRF tables for L3VPN/EVPN RT import/export, shared RPKI/IRR caches, optional `network-instance` on BGP RPCs and events (absent = `default`), and explicit `bus { endpoint <name> { network-instance <vrf>; } }` scoping for unmodified external or ExaBGP scripts | Spawning one running copy of a built-in plugin per network instance; keying `ProcessManager`, startup, restart controllers, TLS connect-back tokens, or commit participants by `(network-instance, plugin-name)`; creating `declares-only` ghost default copies of external plugins; duplicating `bgp-rpki` VRP caches or `bgp-filter-irr` compiled prefix tables per VRF | plan/records/ruling-vrf-single-process-protocols.md | 2026-12-25 |

For detached restore, the exception described in [One plugin, two ways to
reach the bus](#one-plugin-two-ways-to-reach-the-bus) applies. The available
schema must establish the filter inputs before staging.
<!-- source: internal/component/config/storage/cli/cmd_restore.go -- ReadSelectedRestoreSource -->
