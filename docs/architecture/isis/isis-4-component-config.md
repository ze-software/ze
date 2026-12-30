# IS-IS Component and Config

The IS-IS component is the wiring backbone every runtime layer builds on. It
registers the component, embeds `ze-isis-conf.yang`, resolves the top-level
`isis { ... }` subtree into typed Go structs, applies defaults, validates the NET
and system ID, runs the SDK lifecycle, and installs the PDU receive dispatcher.

| Concern | File |
|---------|------|
| Registration and SDK lifecycle | `register.go` |
| Typed config, parsing, defaults, validation | `config.go` |
| Parsed runtime config and transaction validation | `config_tx.go` |
| Shutdown drain handler and budget | `drain.go` |
| Event namespace and typed handles | `events.go` |
| PDU dispatcher and engine circuit management | `server.go` |
| Two-level SRv6 locator-originator snapshot publisher | `locator_origin.go` |
| Config schema | `yang/ze-isis-conf.yang` |

<!-- source: internal/plugins/isis/register.go -- the init registration and the SDK lifecycle hooks -->
<!-- source: internal/plugins/isis/config.go -- parseISISConfig, validateConfig, the tree coercers -->

## Decision: registration, never a switch

The component is a `registry.Registration` created in `init()`, modeled on LDP
and extended to Option B2 single-process multi-VRF operation: name `isis`, the
embedded YANG (augmenting `/network-instance:network/network-instance:instance`
with `container isis` reusing `grouping isis-instance-config` and
`policy:igp-export-filter`), `ConfigRoots ["isis", "network/instance/*/isis"]`,
`registry.AddConfigNeed("network-instance", ...)` so a named instance carrying
an `isis` block auto-loads `isis` even with no top-level `isis` block,
dependencies on `sysctl` and the policy plugin, `StartAfter ["interface"]`,
`RoutingDistance: {Key: "isis"}` (default `rib distance isis` 115),
`NeedsDataPlane` (so the engine loads the FIB writer of the configured backend,
`fib-kernel` or `fib-vpp`), and the logger, metrics, event-bus and CLI hooks.
Core and `network-instance` discover IS-IS through the registry and never import
it. The only import of the component outside itself is the generated composition
root. Inside the single `isis` process, `isisRuntime` (`instance.go`) holds one
`vrfISIS` (wrapping one `*engine`) per configured network instance.

The logger hook (`ConfigureEngineLogger` in process, `ConfigLogger` when forked)
makes one logger and hands it to the component and to the transport's
`SetLogger`. The transport's own default discards, so without the hook a
circuit whose receive path ended would leave IS-IS with no line in the log.
One logger, not one per package: each `slogutil.Logger` call registers a new
level for `isis`, and `request log level isis` would then reach only the
logger made last.
<!-- source: internal/plugins/isis/register.go -- registerISIS -->
<!-- source: internal/plugins/isis/transport_logger_test.go -- TestISISRegistrationLogsTransportWarnings -->

## Decision: the NET validators live centrally, the completion locally

The `ze:validate` names of the NET and the system ID are declared in the config
component (`isis-net`, `isis-system-id`), because the config package cannot
import the IS-IS component without an import cycle. The IS-IS component registers
only the `CompleteFn` guidance from its own registration. This split keeps
`ze:validate "isis-net"` self-contained for completion while breaking the cycle
for validation.

Only `isis-net` carries a `ValidateFn`. The system ID's form is refused by the
leaf's YANG `pattern`, whose `error-message` names the form and the fix, and
the pattern runs before any custom validator on every path. `isis-system-id` is
therefore declared with no `ValidateFn`, for completion alone: one guard, one
message (`docs/architecture/config/yang-config-design.md`, "Constraint error
messages").

<!-- source: internal/component/config/validators.go -- ISISNETValidator, ISISSystemIDValidator -->

## Decision: one transaction owns runtime config and the export chain

`sdk.ConfigTx` retains `runtimeConfig` covering the default instance and every
configured named network instance (a per-instance map of parsed IS-IS config,
routing table ID, and compiled export chain) as one value. Startup stages those
per-instance entries without opening circuits. `OnStarted` wires BGP-LS and
SRv6 locator-origin publishing (default instance only), per-table
redistribution consumers and producers, and `vrffollow.Follower` device-loss
recovery for named instances. `OnRoutingActivate` then opens circuits and raw
Layer 2 sockets (`openCircuits`) across all configured instances in ascending
configured `rib distance` order. Verify parses every default and named-instance
candidate without changing any running engine (enforcing `ni.ValidateTableID`,
`InterfaceUse.InInstance`, and instance-scoped error/fix paths). Apply
reconciles added, changed, and removed `vrfISIS` entries atomically and keeps
the value it replaced; removing a named instance closes its engine, deletes its
gauge cells, unregisters its redistribution consumer, drops its replay
subscription, and withdraws its `vrffollow` hook. Rollback reinstalls the prior
multi-instance config, circuits, and export chains. The SDK gate makes a
duplicate rollback, or one after commit, a no-op.

For dynamic network-instance removal or `table-id` rebinds, IS-IS also
declares `rpc.OperationSectionRetire` (`Decompose: false`) on
`network/instance/*/isis`. Before Zone 2 VRF teardown, `OnDrain` filters to
`input.NetworkInstances` via `drainEnginesFor` when `input.IsInstanceScoped()`
is true (flooding RFC 3787 LSP 0 Overload and Q-8 raised metrics only for target
instances across repeatable commits), and `OnConfigOperationApply` calls
`retireInstancesForTx` to close matching `vrfISIS` engines and withdraw their
Loc-RIB paths while kernel VRFs still exist. `OnConfigOperationRollback`
reconstructs and activates any retired `vrfISIS` instances via `rollbackRetired`
if Zone 2 rolls back, and `OnConfigCommitted` discards the snapshot via
`clearRetired`.

<!-- source: internal/plugins/isis/config_tx.go -- runtimeConfig, vrfRuntimeConfig, parseRuntimeConfig -->
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS, applyConfig, installLiveConfig, drainEnginesFor, retireInstancesForTx, rollbackRetired, clearRetired -->
<!-- source: internal/plugins/isis/register.go -- registerISIS, runISISPlugin, runISISPluginWithOptions, retiredInstanceNames -->
<!-- source: pkg/plugin/sdk/config_tx.go -- ConfigTx -->
<!-- source: pkg/plugin/sdk/config_tx_gate.go -- configTxGate -->
<!-- test: internal/plugins/isis/dynamic_instance_test.go TestISISScopedInstanceDrain, TestISISLiveInstanceRetireRollbackAndRecreate -->

A raw-circuit failure refuses the apply. The installer first restores the
previous config and chain itself. A failed open removes its transport
enablement, so a later link event cannot open the rejected interface.
If that repair also fails, its error wraps
`sdk.ErrRunningConfigLost`, so the SDK admits a compensating rollback. A failed
rollback returns an error instead of claiming that the old circuits run. The
transaction retains the failed undo target and marks lost runtime state, so an
equal candidate cannot bypass a necessary repair.

<!-- source: internal/plugins/isis/register.go -- runISISPlugin -->
<!-- source: internal/plugins/isis/server.go -- reconcile, reconcileResult, openCircuit -->
<!-- source: pkg/plugin/sdk/config_tx.go -- ConfigTx.Apply, ConfigTx.Rollback -->

The [combined daemon rollback test](../../../test/reload/igp-runtime-rollback.ci)
observes both IS-IS and OSPF accepting a candidate before a later participant
refuses it. After the daemon reports the failed reload complete, it checks the
original live protocol settings. The test runs in Ze's kernel guest and waits
for the runner's PID/readiness handoff before signalling the reload.

<!-- source: internal/test/fixture/register_igp_runtime_rollback.go -- runIGPRuntimeRollback -->

## Decision: a commit is written into the running circuit where it can be

The reconcile splits a changed interface in two. `applyCircuitParams` writes the
Hello timers and the DIS priority into the live `circuit.Circuit` and wakes the
per-circuit hello worker, which restarts its tickers at the new period and sends
an IIH at once. The immediate IIH is the protocol half of the change: a neighbor
holds the adjacency only for the holding time the last IIH told it (ISO/IEC 10589
clause 8.2), so a longer interval that waited for its first tick would expire the
adjacency. The metric and the per-level election priority need no write, because
origination and the DIS election read them out of `e.running` every time they
run; the reconcile re-originates once at the end so a metric change does not wait
for the next adjacency transition.

`circuitNeedsRebuild` names the three parameters that decide what the circuit IS:
the kind, the level set, and the address families. Each is read once by
`buildCircuit`, so the reconcile closes the circuit and opens it again, which
flaps every adjacency on the link. Keeping that set at three is the point of the
split.

The circuit is built from the node's system ID, NET and area addresses.
Reconcile rebuilds existing circuits when the node's system ID, NET list or
level changes, so the new identity reaches the running circuits. After the last circuit
is open, `finishWithdrawals` purges the LSPs sent under an earlier system ID and floods
the purges, except an LSP that another router has claimed (see
[`isis-6-lsdb.md`](isis-6-lsdb.md)).

Each ifindex entry pairs its adjacency circuit with the raw transport's opaque
identity. Publication checks that the raw circuit is still open while holding
the engine's circuit mutex, and treats an existing binding for the same raw
identity as a no-op so a racing `openCircuit` and `onCircuitUp` never restart a
live Hello worker. `onCircuitUp` (wired to `Transport.OnCircuitUp`) re-launches
the engine binding and Hello worker when the transport reopens an enabled
interface on link-up or periodic rescan, then refreshes connected prefixes and
re-originates. `onCircuitMoved` (wired to `Transport.OnCircuitMoved` in
`newEngineForTableSet`) handles a live rebind when a recreated control device
moves to a new kernel ifindex: under `circuitLifecycleMu` and `circuitsMu`, it
verifies the old binding and open replacement identity, moves the entry to the
new ifindex with the new raw identity, and updates `Circuit.SetIfIndex` without
touching the adjacency table, `localCircuitID`, SNPA, or Hello worker. A down
callback takes the same mutexes and removes only the binding with its own raw
identity (matching by interface name when a concurrent link-down closes a new
rebind handle before `onCircuitMoved` runs). A delayed old socket close therefore
leaves a replacement and its Hello worker alive, even at the same ifindex.
The open check also prevents publication after an earlier down callback already
retired the metadata snapshot.

Engine publication and complete retirement share a lifecycle mutex. Retirement
keeps it through the old Hello worker's exit, adjacency teardown, flooding flags
and DIS cleanup, so a replacement cannot publish state that the old callback
will clear. Construction stays outside that mutex; publication rechecks the raw
identity's open state afterwards. `closeCircuit` does not hold it while disabling
the transport, whose synchronous down callback acquires it itself. It joins the
same mutex afterwards, including when that callback already removed the binding
but still waits for its worker. Replacement raw transport therefore opens after
the old Hello worker exits, so that worker cannot send its old level on the new
handle selected by interface name.
<!-- source: internal/plugins/isis/circuits.go -- launchCircuitGoroutine, onCircuitUp, onCircuitMoved, onCircuitDown -->
<!-- source: internal/plugins/isis/circuit/circuit.go -- Circuit.IfIndex, Circuit.SetIfIndex -->
<!-- source: internal/plugins/isis/server.go -- engine, newEngineForTableSet, closeCircuit -->

<!-- source: internal/plugins/isis/server.go -- reconcile, identityChanged -->
<!-- source: internal/plugins/isis/circuits.go -- buildCircuit -->

<!-- source: internal/plugins/isis/server.go -- reconcile, circuitNeedsRebuild, circuitParamsEqual -->
<!-- source: internal/plugins/isis/circuits.go -- applyCircuitParams, launchCircuitGoroutine -->

A config with no NET is inactive at startup and after a commit. Startup and
commit verification still reject incompatible interface levels in a partial
config. Adding the first NET opens the configured circuits; removing the last
NET closes them without replacement. Required-field validation stays in
`validateConfig`, so the parser can stage a partial config.

<!-- source: internal/plugins/isis/config.go -- Present, validateConfig, validateInterfaceLevels -->
<!-- source: internal/plugins/isis/register.go -- runISISPlugin -->
<!-- source: internal/plugins/isis/config_tx.go -- parseRuntimeConfig -->
<!-- source: internal/plugins/isis/server.go -- reconcile -->

## Decision: the dispatcher reads the PDU type from the raw frame

The receive dispatcher keys on the low 5 bits of the PDU type octet read straight
from the raw frame, without round-tripping through the full header decoder. A
malformed or attacker-controlled PDU is bounds-checked and dropped with a count,
never panicked on. Handlers register at startup; each runtime layer registers its
own hello, LSP, CSNP or PSNP handler. The transport delivers a raw frame and
holds no protocol switch.

<!-- source: internal/plugins/isis/server.go -- the PDU-type dispatcher and the engine circuit lifecycle -->

## Decision: a panic in the receive worker takes down only the sender's adjacencies

The receive worker (`startReceiveLoop`, body `receiveWorker`) runs passes of
`receivePDUs`, each deferring the engine guard's `receive` task once, never once
per PDU. A panic while one PDU is handled is logged, counted in
`ze_task_panics_total{component="isis",task="receive"}` and crash-recorded with
the PDU's ifindex and source MAC. `endReceivePanic` then finds the circuit by the
frame's ifindex and calls `Circuit.TeardownNeighbor` with the source MAC: only the
adjacencies learned from that SNPA on that circuit go Down, as when a holding
timer expires (ISO/IEC 10589 Section 10.6), with nothing sent first. The worker
starts its next pass at once, every other adjacency on every circuit keeps its
state, and the neighbor's next Hello brings its adjacency back.

The purge takes the circuit's lock, so every hold of that lock on the receive
path is released by `defer`: the DIS election's hold, which runs over
Hello-derived candidates, moved into `Circuit.elect` for that reason. A panic
inside the election would otherwise leave the lock held and wedge every later
Hello, event and teardown on the circuit. The guard is one per plugin, so its
registry is set by `setMetricsRegistry`, not per engine.

<!-- source: internal/plugins/isis/panic_guard.go -- receivePDUs, endReceivePanic, describeReceivePanic -->
<!-- source: internal/plugins/isis/circuit/runtime.go -- TeardownNeighbor, teardownMatching -->
<!-- source: internal/plugins/isis/circuit/dis.go -- elect -->
<!-- source: internal/plugins/isis/register.go -- setMetricsRegistry -->

## Decision: a refused event emit is a defect, and it is warned

The `session-up`, `session-down` and `lsp-change` events are how other plugins
learn of IS-IS adjacency and database changes. The bus refuses an emit only for
an event pair its registry does not hold, and `registerISIS` registers all
three, so a refusal is a defect in Ze: the adjacency or the database is
unaffected and the engine goes on, but its consumers miss the change. A
refusal is also raised as an error event under `doctor-internal-defect`,
through the SDK (`sdk.Plugin.RaiseIssue`) behind the plugin report queue
(`issues.go`) like every IS-IS problem, never through `internal/core/report`,
whose bus in a forked process is a copy the daemon never reads. The line says
whether the queue took the raise (`report=queued`, or `report-error`), and a
raise the daemon refuses later is logged at WARN under the same code.

A refused session event logs one WARN line per refusal under
`doctor-internal-defect`, naming the event, the neighbor and the level, with
`ze show isis neighbor` (or `ze show network instance <name> isis neighbor` in a
named instance) as the fix: an adjacency changes state at most once per
Hello exchange, so the lines cannot flood. Named-instance subjects are prefixed
with `<instance>: ` so two VRFs reusing the same System ID never collide on
report-bus keys, while default-instance subjects stay verbatim. A refused
`lsp-change` is per LSP and stays refused for the life of the process, so only
its first refusal logs per engine, with `ze show isis database` (or
`ze show network instance <name> isis database`) as the fix, and
`ze_isis_lsp_change_events_refused_total{network_instance}` counts every one.

<!-- source: internal/plugins/isis/events.go -- warnSessionEventRefused, noteLSPChangeRefused -->
<!-- source: internal/plugins/isis/issues.go -- issueQueue, internalDefectRaiseFailed -->
<!-- source: internal/plugins/isis/lsdb_wiring.go -- publishLSPChange -->

## Decision: the system ID is derived from the NET

When no explicit `system-id` leaf is given, the system ID is the first NET's 6
octets before the 1-octet NSEL (ISO/IEC 10589 section 6.2). An explicit system ID
that disagrees with the NET is rejected.

## Constraint: the YANG carries maximal native validation

Every numeric, enum and identifier leaf carries `range`, `pattern`,
`enumeration`, or `length`, so out-of-range metric, priority and lifetime values
and a bad level enum are rejected at schema validation before the engine sees
them. The custom validators handle the NET and the system ID. A YANG
`leafref` checks each `key-chain` against the `key-chains` list of the same
instance. Commit refuses an unknown name because `newKeyStore` cannot
distinguish it from an absent reference. Each level has a separate chain
for LSPs and SNPs. Each circuit can select a separate Hello chain per level.

<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- circuit-level, instance-level -->
<!-- source: internal/plugins/isis/auth_keystore.go -- newKeyStore -->

One cross-leaf bound sits in Go too: under `metric-style narrow` or `transition`
a circuit `metric`, or its `level-1` / `level-2` override, above 63 is refused
at verify (`validateMetricStyleWithPrefix`), because the 6-bit narrow metric of TLV 2 and
TLV 128 cannot carry it and Ze advertises a configured metric exactly or not at
all. The leaf's YANG range stays the wide 1 to 16777215.

`drain-on-shutdown` follows the same split: `ze-isis-conf.yang` declares `uint32`
with explicit native `range "0..4294967295"`, `units seconds`, and `default 0`,
while commit verification (`validateDrainOnShutdownWithPrefix`, called on both full and
no-NET partial configs) refuses values above the Stage 1 `DrainBudget` IS-IS
declares (`isisDrainBudgetSeconds`, equal to `rpc.DrainCeilingSeconds`, 60 s) so
the daemon ceiling is not duplicated in YANG. On both `stop` and `restart`
drains (IS-IS has no graceful restart in Ze), `engine.drain` sets active drain
state, regenerates and immediately floods LSPs across active levels, and waits
up to `min(drain-on-shutdown, deadline)` while `show isis database` continues
answering on the SDK event loop.

<!-- source: internal/plugins/isis/config.go -- validateMetricStyleWithPrefix, parseMetricStyle, validateDrainOnShutdownWithPrefix -->
<!-- source: internal/plugins/isis/drain.go -- isisDrainBudgetSeconds, drain -->
<!-- source: test/isis/isis-reload-over-budget-refused.ci -- SIGHUP reload above drain budget fails closed -->

The key chains have bounds in Go as well, because YANG cannot compare two dates or read
the clock. `validateKeyChainsWithPrefix` runs on both full and partial configs. It refuses a
lifetime bound that is not in RFC 3339 format, an `end` that is not after its `start`,
and a cleartext password longer than 254 octets. In a chain that a formed level or circuit
uses, it also refuses a chain with no key, a key with no secret, a secret that cannot be
decoded and an unknown algorithm. A commit, a reload, `ze config validate` and a start all
run it, so they refuse the same mistakes with the same text. The schema refuses an unknown
algorithm before this check, in every chain and with its own text.

For a chain that a formed level or circuit uses, `parseRuntimeConfigAt` also refuses a
time between two send windows in which no key can sign, unless that time is over. This
rule depends on the clock, so the function takes the time as an argument, and
`parseRuntimeConfig` passes the current one. A commit, `ze config validate` and a reload
that changes a running IS-IS apply it. The start goes through `configParser.start`, which
logs the gap instead and lets IS-IS run. A SIGHUP reload that adds `isis` is such a start. The reasons and the fix each refusal prints are in
[`isis-10-auth.md`](isis-10-auth.md).

`setConfig` builds the key store without the chain of a level that the instance or the
circuit never forms (`withFormedChains`), so such a chain has no effect.

<!-- source: internal/plugins/isis/config_tx.go -- parseRuntimeConfig, parseRuntimeConfigAt, parseClockFreeConfig, configParser, verifyISISConfig -->
<!-- source: internal/plugins/isis/auth_keystore.go -- validateKeyChainsWithPrefix, validateKeyChainWithPrefix, sendGaps, sendGapsWithPrefix, withFormedChains -->

Defaults are mirrored as Go constants **and** asserted equal to the YANG defaults
by a test that reads the YANG file from disk, so the two cannot drift silently.

## Trap: the delivered config shape

The SDK delivers the `isis` subtree **root-wrapped** (`{"isis": {...}}`).
`Tree.ToMap` renders every leaf as a **string** (`"10"`, not `10`), keyed lists
(interfaces, key chains) as a **key-to-entry map** rather than an array, and a
single-element leaf-list (`net`) as a **bare scalar** while a multi-element one
is a slice.

The resolver has coercers for exactly this shape. Assuming native JSON numbers or
arrays breaks the parse silently: the engine reports no NET and idles. This is
the single most load-bearing fact for anyone extending the config.

## Trap: a redistribute source must register at init, not at start

`ze config validate` links in every component but does **not** start the engine.
A redistribute source registered only from `OnStarted` is therefore too late, and
`import isis` fails validation. The source registers from `init()`.

The redistribute **consumer** needs the engine handle, so it registers at
`OnStarted` and uses the re-register call, which is idempotent: an SDK reconnect
that builds a fresh engine re-wires instead of failing with a consumer conflict.

## Trap: level defaults and the per-level override container

The `level` default token is `l1-l2` in kebab case, and the parser falls through
to the dual-level value for any unrecognized string, so an omitted or empty level
is the dual-level default.

The parsed interface level stays as configured. `EnabledCircuits` resolves a
dual-level interface to the instance's level before the transport, Hello sender,
adjacency table and flooder consume it. `validateInterfaceLevels` refuses an
enabled interface with no common instance level at startup and commit. Explicit
L1 or L2 interfaces on a dual-level instance retain their level.
`interfaceSnapshot` applies the same resolution to active and passive interface
rows.

<!-- source: internal/plugins/isis/config.go -- EnabledCircuits, interfaceLevel, validateInterfaceLevels -->
<!-- source: internal/plugins/isis/show.go -- interfaceSnapshot -->

The Go zero value of `Level` remains `LevelL1`; `DefaultLevel` is an alias for
`LevelL1L2`, not zero. Internal level converters handle all three values and
assert `BUG` for an unknown numeric level. External tokens still pass through
`parseLevel`, including its dual-level fallback.

<!-- source: internal/plugins/isis/config.go -- Level, DefaultLevel, parseLevel, Level.String, Level.TransportLevel -->
<!-- source: internal/plugins/isis/circuits.go -- circuitLevels -->
<!-- source: internal/plugins/isis/lsdb_wiring.go -- originationLevels -->
<!-- source: internal/plugins/isis/server.go -- spfLevelsFor -->

A per-level interface override container uses **zero as "inherit"**, with no
defaults applied. That is distinct from the circuit-wide leaves, which do get
defaults.

## Owned diagnostic codes

`doctor-isis-net-missing`, `doctor-isis-system-id-mismatch`,
`doctor-isis-interface-level-mismatch`, and
`doctor-isis-key-chain-no-usable-key` (see [`isis-10-auth.md`](isis-10-auth.md)), plus the
`isis-config-sanity` check. `doctor-isis-hello-send-failed` is an event code:
no check can see a Hello fail before it is sent, so `registerISISDiagnosticCodes`
registers it as one and the recent-events check reports each raise (see
[`isis-5-adjacency.md`](isis-5-adjacency.md)). The raw-socket check and its code stay owned by the
transport (see [`isis-3-l2-transport.md`](isis-3-l2-transport.md)). Each
`ze_isis_*` metric series is registered by the layer that produces it; this layer
only threads the registry through.

<!-- source: internal/plugins/isis/register.go -- registerISISDoctor -->
<!-- source: internal/plugins/isis/codes.go -- isisDiagnosticCodes -->

## Decision: SRv6 locator-originator snapshots cross the EventBus

BGP-MUP Segment Discovery validation (`draft-ietf-bess-mup-safi` Sections 3.3.3
and 3.3.6) must compare received MUP next hops and ISD addresses against the IGP
originator of the SRv6 Prefix-SID locator without importing `internal/plugins/isis`
or issuing synchronous RPCs on the BGP receive path. The `default` `vrfISIS`
engine therefore publishes its two-level SRv6 locator-to-originator map on the
EventBus through `sdk.Plugin.EmitEvent` (`locator-origin:snapshot`) and replays
the current snapshot on `locator-origin:snapshot-request`. Named-instance
engines never start `locator-origin` or `bgpls`, never answer replay requests,
and never publish into the default-instance locator table (Ze holds SRv6 service
SIDs and locators in the default instance only). Using the SDK emitter keeps
internal (`DirectBridge`) and forked/external (`process separate`, TLS RPC)
IS-IS instances on the exact same wire contract.

Snapshot construction scans the configured IS-IS levels (`level`, L1 and/or L2)
for TLV 27 (SRv6 Locator, RFC 9352 Section 7.1), applying RFC 9352 Section 6 and
RFC 7794 Prefix Attribute Flags precedence (A-flag anycast marks the locator
unresolved; R/X-flag re-advertisement resolves only through a matching IPv6
Source Router ID sub-TLV 12; missing Prefix Attribute Flags sub-TLV 4 stays
unresolved rather than guessing). Each resolved originator collects its own
LSP's IPv6 addresses and local TLV 236 prefixes (excluding external, `UpDown`
leaked, and sub-TLV 4 `R`-flagged entries) as well as IPv4 addresses and local
prefixes (TLV 132, TLV 134, and local TLV 135 excluding `UpDown`, `R`, and `X`),
flagging TLV 237 presence when undecoded MT IPv6 reachability prevents safe
IPv6 mismatch proofs. On shutdown IS-IS emits an inactive snapshot (`Active: false`),
and the BGP reactor registers a `RegisterProcessGenerationCleanup` hook so an
abrupt forked IS-IS exit clears stale entries before any replacement incarnation
starts.

<!-- source: internal/plugins/isis/locator_origin.go -- startLocatorOrigin, stopLocatorOrigin, publishLocatorOrigin -->
<!-- source: internal/core/locatororigin/snapshot.go -- Namespace, EventSnapshot, EventSnapshotRequest, SnapshotEvent, SnapshotRequest, Snapshot -->
<!-- source: internal/core/locatororigin/index.go -- Index, ApplySnapshot, ClearSource, Resolve -->
<!-- source: internal/component/bgp/reactor/register_locator_origin.go -- subscribeLocatorOrigins, requestLocatorOriginReplay, locatorOriginGenerationCleanup -->
