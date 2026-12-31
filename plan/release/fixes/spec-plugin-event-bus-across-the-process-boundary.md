# Spec: plugin-event-bus-across-the-process-boundary

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A plugin that takes its EventBus from `Registration.ConfigureEventBus` holds no bus when it runs as an external process: ddos-detect refuses its config and stops the startup tier, and others drop their events with no log line. |
| RFC gaps | - |
| Depends | - |
| Phase | Design reworked 2026-12-07 after the judge's refusal (subscription route, envelope route); judge and owner approval owed |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Every plugin that reaches the EventBus works when it runs as an external
process, or refuses with a message that says what is wrong, why, and the
config that fixes it. No bus call of a forked plugin is silent.

**Symptom.** A compiled-in plugin started as a separate process (`bus {
endpoint <name> { internal <plugin>; process separate; } }`, or the test
launcher `le mock plugin-external <plugin>`) holds a nil bus. ddos-detect
refuses its Stage 2 config with "ddos-detect: event bus not configured", which
stops the startup tier. Other plugins return from their nil branch, some with a
warning and some with no log line, so their events are never emitted and never
received.

**Root cause at the producer.** `Registration.ConfigureEventBus` is called by
one function only, the in-process spawn (`internal/component/plugin/inprocess.go`
`GetInternalPluginRunner`), which hands it the daemon's bus. The forked engine
mode (`internal/component/plugin/cli/cli.go` `runPlugin`) runs
`ConfigureMetrics` through `withForkedMetrics` and never `ConfigureEventBus`.
The test launcher (`internal/test/cli/cmd_plugin_external.go`
`CmdPluginExternal`) runs `ConfigureEngineLogger` only.

**Fix.** The forked runner hands `ConfigureEventBus` a bus that carries `Emit`
and `Subscribe` over the plugin protocol, as it already hands
`ConfigureMetrics` a registry that publishes over the protocol. The production
runner and the test launcher apply the forked hooks through one function, so
the launcher cannot differ from production again.

`test/plugin/ddos-detect-external-warns.ci` masks the ddos-detect failure: it
tears down after the start warning `warnIfExternal` logs, before Config.
`test/draft/plugin/ddos-detect-external-blind.ci`
(spec-ddos-blind-detector-diagnostic, AC-9) goes green when this spec lands.

## Required Reading

- [ ] `ai/doors/system.md` - "A plugin can run in another process"
  → Constraint: code that only works internal is broken; the EventBus is one of the three boundaries that must survive a process split.
- [ ] `ai/doors/plugin-infra.md` - Boundaries
  → Constraint: every feature works over both transports; the SDK stays generic, so the forked bus carries no plugin name and no event name.
  → Constraint: a field or method name in `pkg/plugin/rpc` is wire. This design adds none and changes none.
- [ ] `ai/doors/core.md` - Boundaries
  → Constraint: an event registers its payload type once (`events.Register[T]`); `internal/core/` never imports a component, so the shared payload codec lives in `internal/core/events`.
- [ ] `docs/architecture/plugin/plugin-system.md` - "One plugin, two ways to reach the bus", "The process boundary", "Cross-boundary value types"
  → Constraint: a behavior that differs between a compiled-in and an external plugin with no transport reason is a defect that is fixed, not documented.
  → Constraint: an EventBus payload is a self-contained value type, so every registered payload is expected to cross as JSON.
- [ ] `docs/architecture/api/process-protocol.md` - "Event Delivery", "Batched Delivery", "Enveloped Delivery", "Event Subscription", "An Event Emitted Before the Subscribers Exist"
  → Constraint: a runtime emit or subscription of a plugin process is admitted only for a message its registration declares (`Sends`, `Receives`).
  → Constraint: the engine subscribes a process to every message of its Stage 1 `Receives` at ready, so a declared message reaches the process with no further request; the ready handshake itself carries no subscription.
  → Constraint: enveloped delivery is one flag for the whole process (`process.Process.SetEnvelope`), set at the ready handshake or by any later `subscribe-events`. A JSON payload inside an envelope is re-encoded (compacted, HTML characters escaped), so the bare bytes cannot be recovered from it; a text or `base64` payload can.
  → Constraint: a producer of a whole-table batch splits its domain entries before `emit-event`; the transport splits between events only.
  → Constraint: an event emitted from a configure callback reaches nobody; work that emits starts from `OnStarted` or `OnAllPluginsReady`.

## Current Behavior

**Source files read:**
- [ ] `internal/component/plugin/inprocess.go` - `GetInternalPluginRunner` is the only caller of `ConfigureEventBus`, and only when `registry.GetEventBus` answers
- [ ] `internal/component/plugin/cli/cli.go` - `runPlugin` engine mode dials back and calls `RunEngine(withForkedMetrics(cfg, conn))`; `BaseConfig` copies `ConfigureMetrics` from the registration and not `ConfigureEventBus`
- [ ] `internal/component/plugin/cli/main.go` - `Run` is `ze plugin <name>`: it answers a declaration query from the registration, then calls the registration's `CLIHandler`
- [ ] `internal/test/cli/cmd_plugin_external.go` - `CmdPluginExternal` runs `ConfigureEngineLogger`, dials with `sdk.DialTLSEnvRaw`, and calls `RunEngine`; it runs neither `ConfigureMetrics` nor `ConfigureEventBus`
- [ ] `internal/plugins/ddos/detect/register.go` - `loadBus` refuses `OnConfigure` and `OnConfigApply` when the pointer `ConfigureEventBus` fills is nil
- [ ] `pkg/ze/eventbus.go` - `EventBus` is `Emit(namespace, eventType, payload)` returning a count and an error, and `Subscribe(namespace, eventType, handler)` returning an unsubscribe function with no error
- [ ] `internal/core/events/typed.go` - `Register[T]` records the payload type of each (namespace, event type); `PayloadInfo` answers it; `Event[T].Subscribe` type-asserts and reports a mismatch once
- [ ] `internal/component/plugin/server/engine_event.go` - the daemon's `Server` is the `ze.EventBus`: `Emit` calls `deliverEvent` with no emitting process, `Subscribe` registers an engine handler that receives the typed value synchronously
- [ ] `internal/plugins/connected/eventbus.go` - `followInterfaceAddresses` is the per-plugin route already taken once: `SetEnvelope(true)`, `OnEvent`, `EmitEvent` with the payload marshaled by hand

**Read in part, cited by symbol:**
- `internal/component/plugin/server/dispatch.go` `deliverEventCaptured`, `payloadToJSON`, `decodeTypedPayload`, `registerSubscriptions`, `buildEventEnvelope`: a plugin's emitted JSON is decoded into the registered type before an engine subscriber sees it; a typed payload is marshaled once for plugin-process subscribers; an emit by a process is not delivered back to that process; delivery to a process is bounded by the receiver's compiled filter, whatever its subscriptions say; `registerSubscriptions` sets the envelope flag for the whole process and adds subscriptions that are not marked `Runtime`; `buildEventEnvelope` embeds the bare JSON through `json.Marshal`, which compacts it and escapes HTML characters.
- `internal/component/plugin/server/startup.go` `engineStartupSink.onReady` and `internal/component/plugin/server/bus_catalog.go` `registerReceiveDeclarations`: at ready the engine subscribes the process to every message of its Stage 1 `Receives`, with no per-message gate and no refusal path, and applies the `format`, `encoding` and `envelope` fields of `ReadyInput`. `ReadyInput` has no other field (`pkg/plugin/sdk/sdk.go` `Run`).
- `internal/component/plugin/server/subscribe.go` `Subscription.Runtime`, `clearRuntimeOverrides`: only an operator's `request subscribe` is discarded at a config apply; a plugin's `subscribe-events` subscription stays.
- `internal/component/plugin/server/dispatch_registry.go` `engineOps`, `opSubscribeEvents`: `subscribe-events` and `emit-event` are gated per message. `opSubscribeEvents` is the only caller of `checkEngineOpBusReceive`.
- `internal/component/plugin/server/bus_op_gate.go` `checkEngineOpBusReceive`, `refuseUndeclaredReceive`, `refuseAllowExcludedReceive`, `ReportBusSendRefusal`: a runtime subscription is refused with an operator error unless the participant's registration declares the reception and its allow-list admits it. The two named refusals are recorded through `ReportBusSendRefusal`, which logs and raises `doctor-plugin-request-refused`; its detail text says "refused sending" for a reception. The branch for a participant with no compiled filter, and the branch where the filter does not resolve, return the refusal and record nothing.
- `pkg/plugin/sdk/sdk.go` `Run`, `activateBridge` and `pkg/plugin/sdk/report.go` `startHeldReports`: after the engine accepts ready, the SDK starts the metrics worker and the held-report worker, then calls `OnStarted`. A forked plugin's request may wait until the daemon's runtime reader starts, so `Run` does not wait for one. A delivered event string goes to the `OnEvent` handler as received; with no `OnEvent` handler it is discarded.
- `internal/component/bgp/plugins/rib/rib.go` `runRIBPlugin` and `internal/component/bgp/plugins/rib/rib_event_sdk.go` `sdkEventBus`: a forked bgp-rib replaces its bus pointer with its own bus. Its `Emit` cuts a whole-table batch into frames under `EmitEventInput.CanonicalPayloadBudget` and sends each through `EmitEvent`; its `Subscribe` refuses with `doctor-internal-defect`. bgp-rib calls `SetEnvelope(true)`.
- `internal/plugins/redistribute/register.go` `runEngine`: redistribute sets `OnStructuredEvent` and a text `OnEvent` (`SetEncoding("text")`, `parseStateEvent`) for the peer state events its `Receives` declares, and does not call `SetEnvelope(true)`.
- `internal/component/bgp/plugins/bmp/locrib_runtime.go` `validateLocRIBRuntimeConfig`, `internal/component/bgp/plugins/bmp/bmp_locrib.go` `startLocRIB`, `internal/component/bgp/plugins/bmp/register.go` `bmpBusReceives`: BMP refuses `loc-rib true` at config when its bus pointer is nil, with a message that names the internal endpoint as the fix (`test/plugin/bmp-locrib-external-refuses.ci`). `startLocRIB` subscribes to `bgp-rib:best-change` and `bgp-rib:replay-complete`, and `bmpBusReceives` declares neither.
- `internal/component/plugin/process/process.go` `buildSeparateProcessCmd`, `startSeparateProcess`: `process separate` runs `ze plugin <registration>` as a child and refuses a registration that sets `RunsInProcessOnly`.
- `internal/component/plugin/registry/registry.go` `Registration.ConfigureEventBus`, `Registration.RunsInProcessOnly`.
- `pkg/plugin/sdk/metrics.go` `ConnWithMetrics`, `metricsConn`; `pkg/plugin/sdk/sdk_engine.go` `EmitEvent`; `pkg/plugin/sdk/sdk_callbacks.go` `SetEnvelope`.
- `internal/plugins/redistribute/redistribute.go` `run`: warns "no event bus configured" and returns when its pointer is nil.

**Census of consumers at HEAD ab1b1789a4.** Search: `grep -rl ConfigureEventBus`
over `internal/`, test files excluded. Control: the search returns
`internal/plugins/ddos/detect/register.go`, the known consumer. 37 production
registrations and 5 test plugins under `internal/test/plugins/` fill a package
pointer from the hook. ddos-flowspec is not one of them: it takes the
detector's events over the plugin protocol on both transports.

| Nil-bus branch | Consumers (registration directory) |
|----------------|------------------------------------|
| Refuses the config | `internal/plugins/ddos/detect` |
| Ends the plugin with an error | `internal/plugins/flowspec-firewall`, `internal/plugins/fib/kernel` (its ready channel) |
| Warns and skips the work | `bgp/plugins/bmp`, `component/iface`, `component/ike/engine`, `l2tp/plugins/authradius`, `plugins/fib/p4`, `plugins/fib/vpp`, `plugins/ldp`, `plugins/redistribute` |
| Returns with no log line on at least one path | `bgp/plugins/rib`, `component/firewall`, `component/vpp`, `l2tp/plugins/pool`, `plugins/anomaly/detect`, `plugins/as112`, `plugins/isis`, `plugins/kernel`, `plugins/ospf`, `plugins/rsvpte`, `plugins/static` |
| No nil test found by the pattern | the remaining 15 |

The last two rows come from one pattern over the nil tests
(`bus == nil`, `eb == nil`, a nil pointer load), so they are a floor: a
consumer with a differently spelled test is in the last row. The design below
does not depend on the per-consumer answer, because no forked consumer holds a
nil bus once it lands.

Only five of the 37 registrations declare `Receives`, and 27 declare `Sends`
(count of `Sends:` and `Receives:` in each `register*.go`).

**Census of consumers that also read their own event stream.** Search, over
the 42 consumer directories above, production files only: a call of
`.Subscribe(`, a call of `.OnEvent(` or `.OnStructuredEvent(`, and
`SetEnvelope(true)`. Control: `internal/plugins/isis` shows all three.

| Consumer | Bus `Subscribe` | Own handler | `SetEnvelope(true)` |
|----------|-----------------|-------------|---------------------|
| `internal/plugins/isis`, `internal/plugins/ldp`, `internal/plugins/fib/dummy` | yes | `OnEvent` | yes |
| `internal/component/bgp/plugins/rib` | no (emits only) | `OnEvent`, `OnStructuredEvent` | yes |
| `internal/plugins/redistribute` | yes | `OnEvent` (text), `OnStructuredEvent` | no |
| `internal/component/bgp/plugins/bmp` | yes | `OnStructuredEvent` only | no |
| every other consumer | some | none | no |

redistribute is the one consumer that holds the bus and reads a bare string
stream. A structured event exists only on DirectBridge, so a forked process
never receives one and BMP's handler is outside the envelope question.

**Tests that assert today's forked behavior.** Search: `plugin-external` or
`process separate` in `test/**/*.ci`: 123 files (117 under `test/plugin/`).
Control: `test/plugin/ddos-detect-external-warns.ci`. Two of them state the
nil bus as their cause: `bmp-locrib-external-refuses.ci` expects the refusal
"event bus is unavailable", and the header of `cos-external-warns.ci` says
`ConfigureEventBus` is never invoked for an external plugin.

**Behavior to preserve:**
- The in-process spawn hands the daemon's own bus: typed values with no serialization, engine handlers called synchronously, pointer payloads shared.
- The bytes on the wire: `emit-event`, `subscribe-events`, the ready handshake and `EventEnvelope` keep their fields.
- The per-message gate: a plugin process emits and receives only what its registration declares.
- A plugin's own `OnEvent` stream: bare payloads for a plugin that did not call `SetEnvelope(true)`, envelopes for one that did. The SDK hands the handler the string the engine sent and never rewrites it.
- `Registration.RunsInProcessOnly`, the config refusal of `process separate` for it, and `doctor-plugin-external-unsupported`.
- ddos-detect warns, and does not refuse, when it runs external; `doctor-ddos-detect-blind` reports the missing rate feed.
- A forked BMP refuses `loc-rib true` at config, with the internal endpoint as the fix.
- A forked bgp-rib emits through its own framing bus.
- A plugin starts when one of its bus subscriptions is not declared, as it does in the daemon.

**Behavior to change:**
- A forked compiled-in plugin holds no bus.
- The test launcher applies fewer hooks than the production forked runner (no metrics registry, no bus).
- redistribute's text `OnEvent` reads bare state events; it reads enveloped ones, on both transports.
- A refused subscription is reported as "refused sending", and two refusal branches of the receive gate record nothing.
- BMP's Loc-RIB refusal is keyed on a nil bus pointer; it is keyed on running as a separate process, which is the true cause once a forked BMP holds a bus.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `Registration.ConfigureEventBus` | `internal/component/plugin/registry/registry.go` `Registration`; `internal/component/plugin/inprocess.go` `GetInternalPluginRunner` | Hands the daemon's bus to an in-process plugin before `RunEngine` | Extends: the forked runner calls the same hook with a bus that speaks the protocol. The hook, its signature and every consumer stay |
| Forked metrics registry | `internal/component/plugin/cli/cli.go` `withForkedMetrics`; `pkg/plugin/sdk/metrics.go` `MetricsPublisher`, `ConnWithMetrics` (15979b0b53) | Runs `ConfigureMetrics` with an SDK registry and carries it to the SDK plugin on the connection | Extends: the bus takes the same seam and the same carrier shape, so one forked runner applies both hooks |
| SDK event emit | `pkg/plugin/sdk/sdk_engine.go` `EmitEvent` | Sends `emit-event`; the engine decodes the JSON into the registered type for engine subscribers | Extends: the forked bus's `Emit` is this call with the payload encoded by the shared codec |
| Startup subscription from the declaration | `plugin/server/startup.go` `engineStartupSink.onReady`; `plugin/server/bus_catalog.go` `registerReceiveDeclarations` (`process-protocol.md`, "Event Subscription") | At ready, subscribes the process to every message of its Stage 1 `Receives`, on both transports | Extends: this is what delivers a declared message to a forked bus handler. The forked bus adds no delivery route and the ready handshake gains no field |
| Runtime subscription and its gate | `subscribe-events`; `plugin/server/dispatch_registry.go` `opSubscribeEvents`; `plugin/server/bus_op_gate.go` `checkEngineOpBusReceive` | Admits a runtime subscription only for a declared, allowed reception; refuses with an operator error and a doctor record | Extends: the forked bus sends one such request per subscribed pair to obtain the engine's verdict. The engine stays the only judge |
| SDK event delivery | `OnEvent`, `deliver-batch` (`process-protocol.md`, "Batched Delivery"); `pkg/plugin/sdk/sdk.go` `activateBridge` | Hands each delivered string to the plugin's one string handler, in queue order, as received | Extends: the SDK also hands a delivered event to the bus handlers of its pair. The string handler's stream is not touched |
| SDK workers that start when engine calls are accepted | `pkg/plugin/sdk/sdk.go` `Run`; `pkg/plugin/sdk/metrics.go` `startMetrics`; `pkg/plugin/sdk/report.go` `startHeldReports` | Send requests the plugin made during the handshake once the engine accepted ready, off the caller's goroutine, in order | Extends: the bus's verdict requests are sent the same way, from the same point |
| Enveloped delivery | `pkg/plugin/rpc/types.go` `EventEnvelope`, `ParseEventEnvelope`; `SetEnvelope`; `ReadyInput.envelope` | Wraps a delivered event with its (namespace, event) identity, for the whole process, when the process opts in | Extends: a process that holds a forked bus opts in at ready, through the existing field, and the bus reads the identity from the envelope. No second identity mechanism and no per-subscription flag is added |
| A consumer that holds the bus and reads enveloped events | `internal/plugins/isis`, `internal/plugins/ldp`, `internal/plugins/fib/dummy`, `bgp/plugins/rib` | Each calls `SetEnvelope(true)` and parses the envelope in `OnEvent` | Extends: redistribute joins them. It is the rule for every plugin that holds the bus and sets `OnEvent` |
| bgp-rib's forked framing bus | `bgp/plugins/rib/rib_event_sdk.go` `sdkEventBus`; `rib.go` `runRIBPlugin` | Replaces bgp-rib's bus pointer when forked; cuts whole-table batches into frames and sends each with `EmitEvent`; refuses `Subscribe` | Does not apply: the framing is knowledge of bgp-rib's payloads (`process-protocol.md`, "Batched Delivery"), which the generic bus cannot hold. It keeps replacing the pointer the hook filled. Only its comment that the hook runs in the daemon alone is corrected |
| Forked refusal by `IsInternal` | `internal/plugins/as112`, `flowexport`, `iface/dhcp`, `trafficusage` `register.go`; `bgp/plugins/rib/rib.go` | A plugin asks the SDK whether it runs in the daemon and refuses or branches | Extends: BMP's Loc-RIB refusal takes this key in place of the nil bus pointer |
| Typed payload registry and codec | `internal/core/events/typed.go` `Register`, `PayloadInfo`; `plugin/server/dispatch.go` `payloadToJSON`, `decodeTypedPayload` | Fixes one Go type per event; the server encodes and decodes with it | Extends: the two codec functions move to `internal/core/events` and both the server and the forked bus call them. One codec, not a copy |
| Per-message bus gate | `plugin/server/bus_op_gate.go` `checkEngineOpBusReceive`, `refuseUndeclaredReceive`, `ReportBusSendRefusal` | Refuses an emit or a subscription the registration does not declare, with an operator error, and records the refusal | Does not change. It is what turns an undeclared forked bus call into a refusal with a fix instead of a silent drop |
| In-process-only declaration | `Registration.RunsInProcessOnly`; `config/bus_validate.go`; `plugin/doctor/check_external.go` | Refuses `process separate` at config validation and reports the block in `ze doctor` | Does not apply: it stays the route for a plugin that reaches daemon state other than the bus. This spec adds no second refusal route |
| Per-plugin migration to SDK calls | `internal/plugins/connected/eventbus.go`; adj-rib-in and bgp-rs in `plan/journal/process-global-read-across-the-plugin-boundary.md` | These plugins replaced their bus pointer with `EmitEvent` and `OnEvent` on both transports | Does not apply to the 37: see Alternatives set aside. They stay as they are |
| `./le plugin boundary check` | `internal/le/plugin/boundary/pluginboundary.go` `dangerousCalls` | A presence heuristic over known same-process calls | Does not apply: a forked consumer holds a bus by construction, and AC-2 proves it for every registration from the registry, so no nil-bus heuristic is added |

## Design documents

The pages below are derived from the directories of `## Subsystems changed`.
Most of their decision rows are about surfaces this fix does not reach; each
still owes its verdict. Three stand for those rows:

- **No surface:** the fix adds or changes no config statement, command, pipe, answer shape, listener, certificate, install layout or web page.
- **No BGP route path:** the fix changes no BGP policy chain, next hop, RIB order, peer lifecycle or route refusal record.
- **No fleet path:** the fix changes no managed listener, fleet alarm or fleet page.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The bus is given to a forked plugin through the hook it already reads, so the same plugin code runs on both transports |
| `docs/architecture/plugin/plugin-system.md` | One plugin, two ways to reach the bus | `// Design:` of `internal/component/plugin/server` | "They differ only in how they reach the bus." | agrees | The forked bus is the transport difference and nothing else: the per-message gate, the typed payloads and the handler contract are the in-daemon ones |
| `docs/architecture/plugin/plugin-system.md` | Cross-boundary value types | `// Design:` of `internal/component/plugin/server` | "A payload that crosses a plugin or component boundary is a self-contained value" | agrees | AC-9 proves every registered payload crosses as JSON; a type that does not is fixed in its owning package |
| `docs/architecture/api/process-protocol.md` | Enveloped Delivery | `// Design:` of `pkg/plugin/sdk`, `internal/core/events`, `internal/component/plugin/server` | "delivery is byte-identical to before: the bare payload" | agrees | The opt-in stays the only thing that envelopes a stream. A process that holds a forked bus opts in at ready through the existing field, and the SDK hands every string to the plugin's handler as the engine sent it, never unwrapped. A plugin that sets `OnEvent` and holds the bus has called `SetEnvelope(true)` itself (AC-10 refuses the start otherwise), so no handler receives an envelope it did not ask for, and a process with no bus is untouched |
| `docs/architecture/api/process-protocol.md` | Event Subscription | `// Design:` of `pkg/plugin/sdk`, `internal/component/plugin/server` | "The engine registers them at ready, before the reactor starts peers" | agrees | A forked bus handler is fed by that registration. The design sends `subscribe-events` only for the gate's verdict, and adds nothing to the ready handshake |
| `docs/architecture/api/process-protocol.md` | Batched Delivery | `// Design:` of `pkg/plugin/sdk` | "must split its domain entries before `emit-event`" | agrees | The generic forked bus sends one payload as one event and returns the transport's error for one that does not fit (AC-16). bgp-rib, the producer of whole-table batches, keeps its own framing bus |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "starts each declared external program in query mode, never its run loop" | agrees | The forked hooks run in engine mode only; `Run` answers a declaration query before any hook, so a query still starts nothing |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `pkg/plugin/sdk` | "Every engine operation names the message it carries or `none` with a reason" | agrees | No engine operation is added; the forked bus uses `emit-event` and `subscribe-events`, which already name their messages, and the gate authorizes them from the plugin's filter |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `pkg/plugin/sdk` | "never drops events on queue overflow" | agrees | Bus events ride the same lossless queue, and every delivered event still reaches the plugin's own handler. A bus handler the plugin retired is no longer called, as on the in-daemon bus |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `pkg/plugin/sdk` | "a plugin that only an optional dependency edge loads" | agrees | A refused subscription does not fail a start. The one start failure the design adds (AC-10, a plugin defect no plugin in the tree has) goes through the existing start-failure path; which plugin may be dropped is unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `pkg/plugin/sdk` | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | No grant is added and none is read; the ExaBGP wrapper is a foreign program and holds no forked bus |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Everything on the bus is a participant named by its configuration path" | agrees | A forked plugin's bus traffic is admitted by what its registration declares; the design adds no path around the declaration |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The bus enforces them when it receives the message" | agrees | Enforcement stays in the engine gate; the SDK bus only carries the refusal back to the caller and the log |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | No surface: `\| implied` is only named as the fix of an existing refusal |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "replaces the destinations its messages have by registration" | agrees | No surface: `send > to` is compiled as before and applies to a forked plugin's emits unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "limits who may address a participant" | agrees | No surface: `receive > from` is compiled as before |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "compile into one filter per participant" | agrees | The forked bus reads no filter and adds none |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The bus does not arbitrate between participants" | agrees | The design adds no role or winner; one (namespace, event type) having one reader is a rule inside one plugin's SDK |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "One display shows every registered default beside what the operator wrote" | agrees | No surface: the display is unchanged and is the fix a refusal names |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Keep allowing plaintext gNMI on loopback" | agrees | No surface |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "is controlled on the bus only, never on a BGP peer" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "reaches the peers without the reactor lock `r.mu`" | agrees | The forked bus calls `EmitEvent` as it is and changes no emit semantics, so the cycle is not reopened and the SDK's emit is not the fix of anything here |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | A refused bus call never stops a start: the plugin runs and the refusal is reported. AC-10's refusal is a plugin's own start failure over a defect in its code, handled by the existing policy, and no service's configuration causes it |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "is superseded for the start: ze starts, that feature stays off" | agrees | No surface: no data-plane verdict is read or changed |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "hold for the additional services only" | agrees | Which plugin holds the boot is unchanged; the design only gives a forked plugin its bus |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "ze keeps only the management plane running" | agrees | What ze does when a plugin fails at boot is unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "by one verdict that is the same at each" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Every data-plane selector names the plane it programs" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "use standard last-write-wins folding" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "is published through one queryable implied-filter seam" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "is reported for the affected peers" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No BGP route path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No BGP route path; the `(mpls-fib, entry)` event keeps its payload and its in-daemon synchronous handler |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "lives under /usr/local, as the Filesystem Hierarchy Standard says" | agrees | No surface: the forked runner changes what `ze plugin <name>` does after it connects, and no file or path |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "The launcher runs the latest installed version" | agrees | No surface |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No surface |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "Old versions are kept: installing a version removes no other" | agrees | No surface |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "The version commands take the spelling the CLI grammar requires" | agrees | No surface |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "There is no install.sh" | agrees | No surface |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "Ze does not require root to run" | agrees | No surface: the forked child keeps the daemon's user |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "A first-release version directory holds ze alone" | agrees | No surface |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/component/plugin/cli` | "emits the root-privileged kernel-module loading pre-step" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/cli`, `pkg/plugin/sdk` | "The pipe wins: a command path names the subject and stops" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/cli`, `pkg/plugin/sdk` | "A pipe operation works on the answer of the command before it" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/cli`, `pkg/plugin/sdk` | "reserve storage for its restart marker before it is needed" | agrees | No BGP route path |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/cli`, `pkg/plugin/sdk` | "renders its scalar key-value block above and each nested list full-width below" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/cli`, `pkg/plugin/sdk` | "are declared command-owned pipe operations" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/cli`, `pkg/plugin/sdk` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Login form + session cookie (matching the web UI)" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Enforce each authenticated user's RBAC profile" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "is sent to the login page and returned to the page it asked for after login" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No surface |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No surface |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "use the shared `listenerTLSMaterial` precedence" | agrees | No surface: the plugin connect-back TLS is not a listener of this rule and is unchanged |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "A certificate that cannot be presented never stops ze from starting" | agrees | No surface |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No surface |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The short form at the edge of the tree is a screen display only" | agrees | No surface |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No surface |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "is not shown in the view under that context's path" | agrees | No surface |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No surface |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "store the hash of the yang we pre-compiled" | agrees | No surface: no YANG is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No surface |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "follow shell key conventions" | agrees | No surface |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "accepts fixed keywords or operator-supplied values" | agrees | No surface |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No surface |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "claims every discovered device by default" | agrees | No surface |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "takes only an explicit answer" | agrees | No surface |
| `docs/features/interfaces.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "or `MigrateInterface` RPC exists" | agrees | No surface: no RPC is added |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "answers a route refresh the way ExaBGP does" | agrees | No BGP route path |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No surface |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper is a foreign external program: it holds no forked bus and its stream is the one it has today (AC-6) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No BGP route path |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | The ready handshake keeps its fields and the wrapper's delivery format is not touched |
| `docs/architecture/route-selection.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "resolves next hops against directly connected networks without the operator writing" | agrees | No BGP route path; connected keeps its own SDK event path |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The RIB owes no order between different prefixes it sends together" | agrees | No BGP route path |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No BGP route path |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "installs it on the running listener at that reload" | agrees | No fleet path |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "An authorized operator can commit the first or a later version of a declared device" | agrees | No fleet path |
| `docs/architecture/fleet-alarms.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "After the configured offline grace period from declaration" | agrees | No fleet path |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The proposed alarm defaults apply together" | agrees | No fleet path |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Show a new alarm only if fresh samples qualify" | agrees | No fleet path |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "show its toast to an authorized viewer of the affected device" | agrees | No fleet path |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Leave unstarted devices on their prior version" | agrees | No fleet path |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "offers the same authorized alarm rows as the device filter" | agrees | No fleet path |
| `docs/architecture/fleet-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Do not build the fleet interface in ze by default" | agrees | No fleet path: no build tag is added |
| `docs/guide/graceful-restart.md` | Design decisions | `// Design:` of `internal/component/bgp/plugins/rib` | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | No surface: in that directory the fix corrects two comments about the bus hook and touches no config |
| `docs/architecture/update-building.md` | Design decisions | anchored to `internal/component/bgp/plugins/rib` | "behind an explicit per-session opt-in" | agrees | No BGP route path: no UPDATE is built or changed |
| `docs/architecture/update-building.md` | Design decisions | anchored to `internal/component/bgp/plugins/rib` | "is a same-session write that carries the stored sent receipt and no replay marker" | agrees | No BGP route path: bgp-rib keeps its own forked bus and its emissions are not touched |

## Data Flow

### Entry Point
- `bus { endpoint <name> { internal <plugin>; process separate; } }`: `startSeparateProcess` forks `ze plugin <plugin>`, which reaches `runPlugin` engine mode.
- `bus { endpoint <name> { external { run "le mock plugin-external <plugin>"; } } }` in a `.ci` test: `CmdPluginExternal`.

### Transformation Path
1. The forked runner dials back, then applies the registration's hooks in one function: the engine logger under the canonical subsystem name, the metrics registry, and the bus. It passes `RunEngine` a connection that carries the registry and the bus to the SDK plugin, as `ConnWithMetrics` does today.
2. `ConfigureEventBus` stores the bus in the plugin's package pointer, exactly as in-process. The plugin code that follows is the same on both transports.
3. The SDK plugin built on that connection attaches the bus. From then on the bus calls the engine through that plugin. Before Stage 1, `Run` refuses a plugin that holds the bus and set `OnEvent` without calling `SetEnvelope(true)`.
4. Ready: the SDK of a plugin that holds the bus sends `envelope` true in the existing ready handshake. The engine subscribes the process to every message of its Stage 1 `Receives`, as it does for every plugin, and delivers them enveloped.
5. `Emit`: the bus encodes the payload with the shared codec and sends `emit-event`. The engine gate admits the declared message, decodes the JSON into the registered type, calls the engine subscribers, and queues the event for the other plugin processes that subscribed. The bus then calls the plugin's own live handlers of that pair with the emitted value, because the engine does not deliver a process its own emission and the in-daemon bus does. The bus returns the engine's count or its error.
6. `Subscribe`: the bus records the handler and returns. It sends nothing from the caller's goroutine. For the first handler of a (namespace, event type), the SDK's bus worker sends one `subscribe-events` request for that pair once the engine accepts requests: the worker starts where the metrics and held-report workers start, and sends in the order of the `Subscribe` calls. The request exists for the gate's verdict. A declared pair is already delivered since ready, so an accepted request changes no delivery; the engine holds a second, equal subscription, and a process receives an event once. A refused pair is never delivered, and the SDK logs the engine's refusal.
7. Delivery: the engine queues the event for the process and delivers it in a batch. For each delivered string, in queue order, the SDK first parses the envelope and, when the pair has a live bus handler, decodes the payload with the shared codec into the registered type and calls each live handler; it then hands the string, unchanged, to the plugin's own `OnEvent` handler when one is set. A string that is not an envelope (a sent UPDATE) goes to `OnEvent` alone.

The second delivery of step 7 is the in-daemon behavior, not an addition: in
the daemon a plugin that declares a reception receives the message on its
process stream, and a handler it registered on the bus pointer receives it as
well.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Forked runner → plugin package | `ConfigureEventBus(ze.EventBus)` before `RunEngine` | No |
| Forked runner → SDK plugin | The connection carries the bus, as `metricsConn` carries the publisher | No |
| Plugin process → engine | `emit-event`, `subscribe-events`, the ready handshake: existing wire, no new field | No |
| Engine → plugin process | `deliver-batch` of enveloped events: existing wire | No |
| JSON ↔ typed payload | The shared codec in `internal/core/events`, keyed by the type registry | No |

### Integration Points
- `registry.Registration.ConfigureEventBus` and each consumer's package bus pointer: unchanged.
- `cli.BaseConfig`: carries `ConfigureEventBus` beside `ConfigureMetrics`, so every `register.go` that builds its CLI from `BaseConfig` needs no edit.
- `events.PayloadInfo`: the forked bus reads the registered type the same way the server does.

### Changed-Wire Census

**Search evidence:** scope: every `*.go` of the tree, and every `*.ci`, `*.py`, `*.sh` and `*.pl` under `test`, `internal`, `pkg`, `cmd` and `scripts`; terms `MethodEmitEvent`, `MethodSubscribeEvents`, `SubscribeEventsInput`, `ReadyInput`, `EventEnvelope`, `ParseEventEnvelope`, `SetEnvelope`, `payloadToJSON`, `decodeTypedPayload`, and the wire words `emit-event`, `subscribe-events`, `envelope`; known producer `pkg/plugin/sdk/sdk_engine.go` `EmitEvent`, known consumer `internal/component/plugin/server/dispatch_registry.go` `opEmitEvent`.

No wire changes: no field, method name or JSON tag is added, removed or given
a new meaning, and `ReadyInput` keeps its four fields. What changes is who
sends three existing messages, each in its existing form:

- The ready handshake's `envelope` field, written by `pkg/plugin/sdk/sdk.go` `Run` from `SetEnvelope` and read by `registerReceiveDeclarations`: the SDK of a plugin that holds a forked bus also sets it.
- `subscribe-events`, written today by `sdk_engine.go` `UpdateEventFormat` and by the script in `test/plugin/rpki-decorator-register.ci`, and read by `opSubscribeEvents`: the forked bus also sends it, with a namespace and one event, and no format, encoding or envelope flag.
- `emit-event`, written by `EmitEvent`, `EmitEventApplied`, bgp-rib's `sdkEventBus` and scripts in `test/**/*.ci`, and read by `opEmitEvent`: the forked bus also sends it, through `EmitEvent`.

The forked bus reads the existing `EventEnvelope` through
`rpc.ParseEventEnvelope`, as the 42 non-test Go files that name that function
or `UnwrapUpdateText` do; `buildEventEnvelope` and `updateEnvelopeCache.wrap`
write the same bytes. The JSON of a typed payload stays the one
`payloadToJSON` writes and `decodeTypedPayload` reads, because both ends call
the one moved codec. 32 files under `test` hold a script that speaks these
messages raw: each is a foreign program with no forked bus, so it sends and
receives what it does today. A plugin written in another language, and a Go
plugin built outside the tree, see no difference.

## The forked bus contract

| Call | Condition | Result |
|------|-----------|--------|
| `Emit` | The plugin has reached ready, the message is declared in `Sends` | The engine's delivered count, nil error. Engine subscribers have run when it returns |
| `Emit` | The message is not declared | The engine's operator error, returned to the caller. Nothing is delivered |
| `Emit` | Before the plugin reached ready, or after its connection closed | An error that names the event and says the plugin is not connected to the engine, and to emit from `OnStarted` or later. Nothing is queued for later |
| `Emit` | The payload does not encode | The encode error, returned. Nothing is sent |
| `Emit` | The plugin itself holds a live handler of the pair, and the engine accepted the emit | Those handlers are called with the emitted value on the caller's goroutine before `Emit` returns, as on the in-daemon bus |
| `Emit` | The encoded payload does not fit one event frame | The transport's error, returned. The bus does not split a payload |
| `Subscribe` | Nil handler | A no-op unsubscribe, nothing registered (the interface contract) |
| `Subscribe` | Any time, before or after ready | The handler is recorded and `Subscribe` returns without a request on the caller's goroutine |
| `Subscribe` | The pair is declared in `Receives` and allowed | The handler receives every event of the pair the engine delivers to the process from ready on, or from the call on when it is later, as the registered type. The verdict request is accepted and changes nothing |
| `Subscribe` | The engine refuses the pair (not declared, or removed by the operator's `receive allow`) | The handler is never called, because the engine never delivers the pair. The SDK logs the refusal once for the pair at error level with the engine's problem, reason and fix. The engine has recorded it, and `show doctor` reports `doctor-plugin-request-refused`. The plugin keeps running and its other subscriptions are not affected |
| `Subscribe` | The verdict request fails for another reason (the connection closed) | The SDK logs the error once for the pair at error level, naming the pair |
| Unsubscribe | Any time, any number of times | The handler is retired without blocking; a delivery already running finishes. The process subscription stays |
| Delivery | Any delivered string | The plugin's own `OnEvent` handler, when set, receives it exactly as the engine sent it, whether or not a bus handler also received the event |
| Delivery | The envelope's payload does not decode as the registered type | The bus handler is not called; the SDK logs it at error level once for each event type, with `doctor-internal-defect` |
| `Run` | The plugin holds the bus, set `OnEvent`, and did not call `SetEnvelope(true)` | `Run` returns an error before Stage 1 that names the plugin, says its event handler would receive enveloped events it does not read, and gives the fix: call `SetEnvelope(true)` and read the envelope with `rpc.ParseEventEnvelope` |

The handler contract of `pkg/ze/eventbus.go` holds: a handler does not block on
I/O and treats the payload as read-only. Forked, each subscriber receives its
own decoded value.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Every registered event payload crosses as JSON and decodes back to an equal value | `plugin-system.md`, "Cross-boundary value types"; the server already marshals every payload for plugin-process subscribers | `TestEveryRegisteredEventPayloadCrossesTheProcessBoundary` walks the type registry. A type that fails breaks the cross-boundary rule and is fixed in its owning package in this spec | unvalidated |
| A-2 | A `subscribe-events` request for a pair the process already holds from its Stage 1 `Receives` changes no delivery | `registerSubscriptions` adds a subscription that is not `Runtime`, so a config apply keeps it; `process-protocol.md`, "Subscription Namespace": overlapping subscriptions deliver an event once for each process; `deliverEventCaptured` bounds delivery by the receiver's compiled filter | `TestForkedBusSubscribeVerdictChangesNoDelivery`: one event emitted, one delivery to the process, before and after a config apply | unvalidated |
| A-3 | A refusal recorded through `ReportBusSendRefusal` reaches `show doctor` | Read: `deliverEventCaptured` calls `checkEngineOpBusSend` for an emit, and `refuseUndeclaredReceive` and `refuseAllowExcludedReceive` call `ReportBusSendRefusal`, which raises `doctor-plugin-request-refused` on the report bus. The two receive branches that record nothing are fixed by AC-13 | `forked-bus-undeclared.ci` asserts the doctor row for a refused emit and a refused subscription | validated by reading; the `.ci` proves it |
| A-4 | redistribute is the only consumer that holds the bus and reads a bare string stream | The census under Current Behavior | AC-10's refusal fails the start of any consumer the census missed, in the first forked run of that plugin, with the fix in the message | unvalidated |
| A-5 | An `emit-event` payload over the frame limit returns an error from `EmitEvent` | `process-protocol.md`, "Batched Delivery": the transport splits between events, not inside one. The writer's behavior for one oversized request was not read | `TestForkedBusEmitErrors` has the oversized case. Where the writer does not refuse, the bus refuses before it sends, by `EmitEventInput.CanonicalPayloadBudget` | unvalidated |
| A-6 | BMP can ask the SDK whether it runs in the daemon where it validates `loc-rib` | bgp-rib and adj-rib-in branch on `p.IsInternal()` | `test/plugin/bmp-locrib-external-refuses.ci` stays green with its one corrected line; `bmp-locrib` proves the in-daemon feed | unvalidated |
| R-1 | A consumer written later holds the bus, sets `OnEvent` and reads bare strings | It works in the daemon and fails its first forked start | AC-10's message names the fix. `docs/plugin-development/` and the plugin-infra door state the rule |
| R-2 | A consumer emits from its configure callback | The contract's "before ready" error appears in a forked run | That emit already reaches nobody in-process (`process-protocol.md`, "An Event Emitted Before the Subscribers Exist"); move it to `OnStarted`. Small, fixed where it is met |
| R-3 | The envelope flag changes a foreign plugin's stream | A third-party plugin holds no forked bus: only the compiled-in runner attaches one | AC-6 covers a process with no bus: its stream is unchanged |
| R-4 | Many consumers have their subscriptions refused forked because they declare no `Receives` | 32 of 37 declare none | Each refusal names the message and the fix, which is the Task's second branch, and it is proven by AC-5; the plugin still starts and its emits and declared subscriptions work. This spec adds no `Receives` to any consumer. A declaration is not a free registration edit: `registerReceiveDeclarations` subscribes the process's own stream to every declared message on both transports, so in the daemon the message is also encoded for the plugin's process stream and reaches its `OnEvent` handler beside the bus handler. Declaring a reception is therefore a change to that plugin, designed in the work that needs that consumer forked. redistribute declares both already; its forked route proof belongs to `spec-redistribution-producer-exit-withdrawal`, whose AC-4 runs the socket transport |
| R-5 | A handler that takes a lock the emitting callback holds deadlocks forked | In-process the handler runs on the emitter's goroutine; forked it runs on the SDK's delivery path, but for the plugin's own emission, where it runs on the emitter's goroutine as in the daemon | Same rule as the interface states: a handler guards its state under its own lock and does not wait on the emitter |
| R-7 | The verdict request is sent while the daemon's runtime reader has not started | A `Subscribe` before ready, in every forked start | The request is sent by the bus worker, never by `Run` or by the caller, so nothing waits on it; delivery of a declared pair does not depend on it |
| R-8 | A bus handler and the plugin's `OnEvent` both act on one event | A consumer subscribes on the bus to a pair its `OnEvent` also handles | It does the same in the daemon today, so the plugin already handles it; redistribute's `OnEvent` ignores an event that is not a peer state |
| R-9 | A consumer's nil-bus branch was its only forked diagnosis | The census rows "Warns and skips" and "Ends the plugin with an error" | Forked, the branch no longer runs: a declared bus call works, and an undeclared one is refused by the engine with a log line and a doctor record, whether or not the caller reads `Emit`'s error. BMP is the one consumer whose branch is a designed config refusal with a test, and AC-14 keeps it |
| R-6 | Two sessions edit `runPlugin` | `withForkedMetrics` is recent | The change is one function beside it; commit whole files (`ai/rules/git-safety.md`) |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| External ddos-detect, `ze -` with a `bus` endpoint | → | The forked runner's bus reaches `loadBus` | `test/plugin/ddos-detect-external-blind.ci` (promoted from `test/draft/plugin/`) |
| External fake producer and in-daemon subscriber | → | `Emit` over `emit-event`, typed decode in the daemon | `test/plugin/forked-bus-emit.ci` |
| In-daemon producer and external fake subscriber | → | `Subscribe`, enveloped delivery, typed decode in the plugin | `test/plugin/forked-bus-subscribe.ci` |
| External plugin subscribing to an undeclared message | → | The gate's refusal, the SDK's log line, the doctor row | `test/plugin/forked-bus-undeclared.ci` |
| External redistribute, a BGP peer comes up | → | The enveloped text state event reaches `parseStateEvent` and the replay runs | `test/plugin/redistribute-external-peer-up.ci` |
| External BMP with `loc-rib true` | → | The config refusal keyed on running as a separate process | `test/plugin/bmp-locrib-external-refuses.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | ddos-detect runs external with `ddos detect enabled true` | Stage 2 config is accepted, the detector arms, and `show doctor` reports `doctor-ddos-detect-blind` with the external cause | The start warning and the blind report stay: the rate feed is a same-process call, which this spec does not change |
| AC-2 | Every registration that sets `ConfigureEventBus`, taken from the registry | The forked runner calls the hook with a non-nil bus before `RunEngine`, and the production runner and the test launcher run the same function | None: a registration added later is covered with no edit to the test |
| AC-3 | A forked plugin emits a declared typed event; another forked plugin and an in-daemon subscriber are subscribed | Both receive a value of the registered Go type equal to the one emitted; `Emit` returns the count of plugin-process subscribers and nil | None |
| AC-4 | A forked plugin calls `Emit` for an undeclared message, before ready, or with a payload that does not encode | `Emit` returns an error that names the event and the cause; no subscriber receives anything | None |
| AC-5 | A forked plugin calls `Subscribe`, before or after it reaches ready, for a message its registration does not declare | The plugin starts and keeps running. The handler is never called. The SDK logs the engine's refusal once at error level, and `show doctor` reports `doctor-plugin-request-refused` for that participant with the message and the fix. A declared subscription of the same plugin receives its events | The start is not failed: the same plugin starts in the daemon, and the refusal has a log line and a doctor row |
| AC-6 | A forked plugin that called `SetEnvelope(true)`, set `OnEvent` and holds the bus, with and without a bus handler for a delivered pair; BGP UPDATEs in the JSON, text and `base64` forms, both directions, and a typed bus event | `OnEvent` receives, for every delivered event, the same bytes as a control process that called `SetEnvelope(true)` and holds no bus. A bus handler of the pair receives the event too | A sent UPDATE stays bare for both, as `process-protocol.md` states |
| AC-7 | The same plugins run in-process | Behavior is unchanged: the hook receives the daemon's bus, and handlers receive the publisher's own value synchronously | None |
| AC-8 | A registered plugin run through `le mock plugin-external` | Its metrics reach `show metrics values`, as they do under `ze plugin <name>` | None |
| AC-9 | Every payload type in the event type registry | It encodes to JSON and decodes to an equal value through the shared codec | None: a type that cannot cross is fixed in its owning package |
| AC-10 | A forked plugin that holds the bus, set `OnEvent` and did not call `SetEnvelope(true)` | `Run` returns an error before Stage 1 that names the plugin, the cause and the fix; no event is delivered to the handler | A plugin with no `OnEvent` handler, and one that holds no bus, start as today |
| AC-11 | redistribute runs external and a BGP peer reaches Established | The peer receives the current redistribute route set, as it does when redistribute runs in the daemon. In the daemon the same enveloped text path is covered by a unit test | The structured path of the daemon is unchanged |
| AC-12 | A forked plugin emits a declared event for which it holds its own bus handler | Its handler is called once with the emitted value before `Emit` returns, and an emit the engine refused calls no handler | None |
| AC-13 | The engine refuses a `subscribe-events` request, in each of its four branches: undeclared, removed by the allow-list, no compiled filter, filter not resolved | Each refusal is logged and raises `doctor-plugin-request-refused`, and its text says the participant was refused receiving the message | The refusal of an emit keeps the word sending |
| AC-14 | BMP runs external with `loc-rib true` | Its config is refused with a message that says Loc-RIB monitoring cannot run in a separate process because the RIB's best-path events do not reach it there, and that gives `bus { endpoint bmp { internal bgp-bmp; } }` as the fix. The daemon stays available | BMP's other functions keep their forked behavior |
| AC-15 | The 123 `.ci` files that start a registered plugin with `le mock plugin-external` or `process separate` | Each is green. One expectation of `bmp-locrib-external-refuses.ci` follows AC-14's wording, and the header of `cos-external-warns.ci` no longer says the bus hook is never invoked | The change of that one expectation is judged by `ze-test-judge` before it lands |
| AC-16 | A forked plugin emits a payload that does not fit one event frame | `Emit` returns an error that names the event; nothing is delivered | bgp-rib's whole-table batches keep their own framing |
| AC-17 | A plugin that runs in the daemon emits or subscribes to a message its registration does not declare, or one the operator's allow-list removes (taken on 2026-12-30, not designed yet). Today `GetInternalPluginRunner` hands it the server itself, whose `Emit` and `Subscribe` carry no plugin name and ask no gate | The same verdict, log line and doctor row as the forked plugin of AC-4 and AC-5 gets, because `plugin-system.md` says the two differ only in how they reach the bus. A declared and allowed message is delivered as AC-7 states | Ze's own components, which are not plugins and call the server directly |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestForkedRunnerHandsEveryConsumerABus` (in a package that links the composition root) | AC-2: red today, the forked runner never calls the hook | |
| `TestForkedRunnerIsSharedByTheMockLauncher` | AC-2, AC-8: the launcher applies the logger, metrics and bus hooks | |
| `TestForkedBusEmitRoundTripsTypedPayload` | AC-3: emit through the protocol decodes to the registered type | |
| `TestForkedBusEmitErrors` | AC-4, AC-16: undeclared, before ready, after close, unencodable, oversized | |
| `TestForkedBusSubscribeNeverBlocksTheCaller` | The `Subscribe` rows of the contract: before ready and after it, no request on the caller's goroutine, requests sent in call order by the worker | |
| `TestForkedBusSubscribeVerdictChangesNoDelivery` | A-2: a declared pair is delivered once, before and after the verdict and a config apply | |
| `TestForkedBusSubscribeRefusedIsReported` | AC-5: one log line, handler never called, plugin running, a declared subscription still served | |
| `TestForkedBusUnsubscribeRetiresWithoutBlocking` | The unsubscribe row of the contract | |
| `TestForkedBusKeepsOwnEventStream` | AC-6: byte-equal `OnEvent` stream against a control process with no bus | |
| `TestForkedBusOwnEmissionReachesOwnHandler` | AC-12 | |
| `TestRunRefusesBareEventHandlerWithBus` | AC-10: the error and its three parts; the two permitted survivors start | |
| `TestReceiveRefusalIsRecordedInEveryBranch` | AC-13: four branches, the doctor event and the word receiving | |
| `TestRedistributeStateEventReadsEnvelope` | AC-11: the enveloped text state event, up and down, and a foreign envelope ignored | |
| `TestBMPLocRIBRefusedInSeparateProcess` | AC-14: refused when not internal with a bus present; accepted in the daemon | |
| `TestInProcessRunnerStillHandsTheDaemonBus` | AC-7 | |
| `TestEveryRegisteredEventPayloadCrossesTheProcessBoundary` (in a package that links the composition root) | AC-9, A-1 | |
| `TestSharedPayloadCodecMatchesServerDelivery` | The moved codec answers what `payloadToJSON` and `decodeTypedPayload` answered, signal and nil payload included | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ddos-detect-external-blind` | `test/plugin/ddos-detect-external-blind.ci` | AC-1; draft today, red until this spec lands | |
| `ddos-detect-external-warns` | `test/plugin/ddos-detect-external-warns.ci` | AC-1: asserts the detector armed, past Config, where it stopped at the start warning | |
| `forked-bus-emit` | `test/plugin/forked-bus-emit.ci` | AC-3 | |
| `forked-bus-subscribe` | `test/plugin/forked-bus-subscribe.ci` | AC-3, AC-6 | |
| `forked-bus-undeclared` | `test/plugin/forked-bus-undeclared.ci` | AC-4, AC-5, AC-13 | |
| `redistribute-external-peer-up` | `test/plugin/redistribute-external-peer-up.ci` | AC-11 | |
| `bmp-locrib-external-refuses` | `test/plugin/bmp-locrib-external-refuses.ci` | AC-14: one expectation follows the corrected cause | |
| The other external-plugin tests | The files `grep -rlE "plugin-external\|process separate" test --include=*.ci` lists | AC-15 | |

`ddos-detect-external-warns.ci` gains an assertion and loses none. Each new
`.ci` is drafted and proven through `/ze-test`. The changed expectation of
`bmp-locrib-external-refuses.ci` goes to `ze-test-judge` with the reason: the
old text names a nil bus, which no forked plugin has once this spec lands, and
the new text proves the same refusal with its true cause.

## Subsystems changed
- `internal/component/plugin/cli` - the forked runner applies the engine logger, metrics and bus hooks in one function; `BaseConfig` carries `ConfigureEventBus`
- `pkg/plugin/sdk` - the forked bus (a `ze.EventBus` over the protocol), its carrier on the connection, its worker for the verdict requests, the delivery of an event to bus handlers beside the plugin's own handler, and `Run`'s refusal of a bare event handler with a bus
- `internal/core/events` - the payload codec shared by the server and the forked bus
- `internal/component/plugin/server` - calls the shared codec; records a receive refusal in every branch of the receive gate, worded as a reception
- `internal/test/cli` - the test launcher calls the shared forked runner
- `internal/plugins/ddos/detect` - the comment on `warnIfExternal` that describes the refusal
- `internal/plugins/redistribute` - calls `SetEnvelope(true)`; its text event handler reads the envelope
- `internal/component/bgp/plugins/bmp` - the Loc-RIB config refusal is keyed on running as a separate process, and its message states that cause
- `internal/component/bgp/plugins/rib` - the comments that say `ConfigureEventBus` runs only in the daemon

### Integration Checklist
- [ ] YANG, CLI grammar, env var: N-A, no config, command or setting is added
- [ ] Doctor: no new code. `doctor-plugin-request-refused` and `doctor-internal-defect` exist; AC-13 makes every receive refusal raise the first, and AC-5 proves it reaches `show doctor`
- [ ] Functional test: Yes, the `.ci` files of the test plan
- [ ] Public SDK: Yes, `pkg/plugin/sdk` gains the forked bus and its connection carrier; `docs/plugin-development/` states that a Go plugin built outside the tree keeps using `EmitEvent` and `OnEvent`, and that a plugin holding the bus reads enveloped events in `OnEvent`

### Documentation Update Checklist
- [ ] `docs/architecture/plugin/plugin-system.md`, "The process boundary": the bus a forked compiled-in plugin holds, and that an undeclared message is refused with its fix
- [ ] `docs/architecture/api/process-protocol.md`, "Mode 2: Subprocess (TLS connect-back)", "Enveloped Delivery" and "Event Subscription": the forked runner's hooks; a process that holds a forked bus opts into envelopes at ready; the bus's `subscribe-events` request and what its refusal reports
- [ ] `docs/architecture/cli/plugin-modes.md`: engine mode applies the logger, metrics and bus hooks
- [ ] `docs/architecture/testing/ci-format.md`: `le mock plugin-external` runs the production forked runner
- [ ] `docs/plugin-development/handlers.md`: a plugin that holds the bus and sets `OnEvent` calls `SetEnvelope(true)`
- [ ] `docs/guide/bmp.md`: the cause the forked Loc-RIB refusal states
- [ ] `ai/doors/plugin-infra.md`, Traps: a consumer of the bus declares what it sends and receives, or the call is refused forked; a bare `OnEvent` beside the bus fails the forked start; a `Receives` entry also feeds the process's own stream
- [ ] `plan/journal/process-global-read-across-the-plugin-boundary.md`: the 2026-11-10 row is marked fixed with the commit
- [ ] Source anchors of every page edited: `./le doc check all`

## Design presentation

### What changes
- A compiled-in plugin started as a separate process receives an event bus that works over the plugin protocol, so its events are emitted and received as they are in-daemon.
- A bus call the plugin's registration does not declare is refused with the message, the reason and the fix, in the log and in `show doctor`, where it was dropped with no log line. The plugin keeps running, as it does in the daemon.
- A refused subscription is reported as a refused reception, from every branch of the engine's gate.
- A plugin that holds the bus and has its own event handler reads enveloped events; redistribute is converted, and a plugin that does not is refused at its forked start with the fix.
- An external BMP still refuses `loc-rib true`, and now states the true cause.
- `le mock plugin-external` starts a plugin exactly as production does.

### Before and after
- **Before:** a config with `bus { endpoint ddos-detect { external { run "le mock plugin-external ddos-detect"; } } }` and `ddos { detect { enabled true; } }` fails to start: the plugin answers Stage 2 with `ddos-detect: event bus not configured` and the startup tier stops.
- **After:** the same config starts. The log carries the existing warning that an external ddos-detect receives no rate signal, and `show doctor` reports `doctor-ddos-detect-blind` with the fix to remove the `external` block.
- **Before:** an external plugin whose registration declares no reception subscribes to nothing and logs nothing.
- **After:** the plugin runs, its log carries the refusal, and `show doctor` reports `doctor-plugin-request-refused` for that endpoint: `participant <path> refused receiving <message>: participant <path> cannot receive <message>: its registration does not declare receiving <message>`, with the fix `show config running | implied`.
- **Before and after, unchanged for the operator:** an external BMP with `loc-rib true` is refused at config and told to use `bus { endpoint bmp { internal bgp-bmp; } }`. The stated cause changes from "the BGP RIB event bus is unavailable in this process" to the RIB's best-path events not reaching a separate process.

### Alternatives set aside
- **Convert each consumer to SDK calls** (`EmitEvent`, `OnEvent`, `SetEnvelope`), as connected, adj-rib-in and bgp-rs did. It is the same transport, but it rewrites the event code of 37 plugins and leaves two idioms in the tree until the last one is done. The forked bus reaches the same wire with one consumer edit (redistribute).
- **Refuse every consumer external** with `RunsInProcessOnly`. The system door forbids it: the EventBus is a boundary that survives a process split, and a plugin that uses nothing else must run forked.
- **Carry bus subscriptions in the ready handshake** (a new `ReadyInput` field, gated at ready, a refusal failing the start). Pre-release allows the wire change, but it buys nothing: the engine already subscribes the process to every declared message at ready, and the gate admits declared messages only, so the field could only carry refusals. A `Subscribe` after ready would still need `subscribe-events`, giving two routes with two results. A refusal that fails the start would stop the startup tier for a plugin that starts in the daemon.
- **Judge a subscription in the SDK**, against the plugin's own Stage 1 `Receives`, with no request. It is a second judge beside the engine's gate: it cannot see the operator's `receive allow` list, it repeats the gate's messages, and it leaves no doctor record.
- **The SDK unwraps the envelope for the plugin's own handler** (the refused design). The engine re-encodes a JSON payload inside an envelope, so the handler would receive JSON-equal bytes, not the bytes it receives today, and the SDK would have to guess which deliveries are envelopes, because a sent UPDATE is never one. It departs from "byte-identical" in `process-protocol.md` to save one consumer edit.
- **A per-subscription envelope on the wire**, so that only bus pairs are enveloped. The engine matches processes, not subscriptions, and delivers an event once for each process, so it needs a new field, a change on the delivery path, and a rule for a pair held both ways. Four consumers already hold the bus and read envelopes; redistribute joins them instead.
- **Make BMP Loc-RIB work forked** by declaring its two receptions. A declaration also feeds BMP's process stream in the daemon, so every best-path batch would be encoded for a stream BMP discards. That is a design of its own on a hot path; this spec keeps the existing refusal and its fix.
- **Extend `./le plugin boundary check` to refuse a nil-bus read** (the skeleton's proposal). Not needed: no forked consumer holds a nil bus, and AC-2 proves that from the registry instead of from a source pattern.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Shared codec** - move the payload encode and decode to `internal/core/events`, the server calls it, `TestSharedPayloadCodecMatchesServerDelivery` and `TestEveryRegisteredEventPayloadCrossesTheProcessBoundary` pass. No behavior change.
2. **Phase: Engine refusal record** - `TestReceiveRefusalIsRecordedInEveryBranch` red, then the receive gate records every branch and words it as a reception (AC-13).
3. **Phase: Consumers** - redistribute reads enveloped state events on both transports (`TestRedistributeStateEventReadsEnvelope`); BMP's Loc-RIB refusal takes its new key and message (`TestBMPLocRIBRefusedInSeparateProcess`); the bgp-rib and ddos-detect comments. These land before the forked runner, so no commit leaves redistribute refused at a forked start or BMP accepting a feed it cannot receive.
4. **Phase: Forked bus** - the failing SDK tests of the contract table, then the forked bus with its connection carrier, its worker, its delivery beside the plugin's own handler, and `Run`'s refusal (AC-10).
5. **Phase: Forked runner** - write `TestForkedRunnerHandsEveryConsumerABus` red, then the one runner function, `BaseConfig`, and the test launcher on it.
6. **Phase: Functional proof** - promote `ddos-detect-external-blind.ci`, extend `ddos-detect-external-warns.ci`, add the four new `.ci` files through `/ze-test`, take the one changed expectation of `bmp-locrib-external-refuses.ci` to `ze-test-judge`, run the external-plugin tests of AC-15, and update the pages of the Documentation Update Checklist with each phase's change.

Each phase ends with its owed commands handed to the main thread: the scoped
package tests (`./le test unit pkg path <dir>/`), the changed-code lint
(`./le go lint run scope "<dir>"`), `./le plugin boundary check`,
`./le plugin declarations check`, `./le arch tier check`, and
`./le test functional plugin` for the named `.ci` files.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `process-global-read-across-the-plugin-boundary` | 2026-11-10 | ddos-detect `loadBus` refuses Config when forked: `ConfigureEventBus` runs only in-process |
| `announced-state-never-replayed` | 2026-12-30 | `collectBestPaths`: a replayed best path has no labels, SRv6 SID or route type |
| `bound-too-small-for-its-own-burst` | 2026-12-31 | `replayBestPaths`: one event holds a whole address family, and a forked plugin gets at most 16 MiB |

## Review Gate

| Run | Scope | Lenses | BLOCKER | ISSUE | NOTE | Result |
|-----|-------|--------|---------|-------|------|--------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path <dir>/` and `./le go lint run scope "<dir>"`
- [ ] `test/draft/plugin/ddos-detect-external-blind.ci` promoted and green
- [ ] `test/plugin/ddos-detect-external-warns.ci` asserts past Config
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
