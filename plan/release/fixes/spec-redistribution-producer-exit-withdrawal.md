# Spec: redistribution-producer-exit-withdrawal

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A route producer that ends while ze keeps running can leave its redistributed routes installed at consumers after the producer is gone. |
| RFC gaps | - |
| Depends | spec-plugin-event-bus-across-the-process-boundary |
| Phase | Design written 2026-12-07; judge and owner approval owed |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

When the process generation of a route producer ends while ze keeps running,
every redistribution consumer stops holding the routes that generation
announced. Routes from other sources stay, and the routes a successor
generation announces are held as usual.

**In scope.** Every end of a producer's generation in normal operation: a
reload that removes the producer, `request plugin restart`, an external
endpoint whose program ends. The cleanup runs on every generation end, so it
also runs when a producer fails.

**Out of scope.** What ze does about a plugin that failed (whether it is
started again, whether ze stops, what a reload refuses): that is post-release
by owner ruling (`ai/META-DECISIONS.md`, "Goal and scope"). This spec adds no
recovery and changes no respawn rule.

**Symptom.** A producer that ends without sending a Remove for each route it
announced leaves those routes at the consumers: a BGP peer keeps the
redistributed prefix, an IGP keeps its external route.

**Root cause at the producer.** `internal/plugins/redistribute/held.go`
`heldRoutes` releases a record only on a Remove from the source, a rejected
replacement, a reload of the import rules, or a new run of the orchestrator
(`beginRun`). Nothing tells the orchestrator that a source's process ended.
`internal/component/plugin/server/dispatch.go` `cleanupProcess` already tells
bus subscribers, through `emitParticipantExit`, and the orchestrator does not
listen.

**Fix.** The exit notice names the messages the ended participant declared
sending. The orchestrator subscribes to it and withdraws, at each consumer
instance that holds them, the routes of every source whose `route-change`
message the ended participant declared.

The constraints of the skeleton hold: no new owner object, no generation
counter, no lease and no new lifecycle state. The process pointer identifies
the generation and the run-once cleanup owns its end
(`spec-single-owner-lifecycle-1-plugin-process`, closed).

## Required Reading

- [ ] `ai/doors/system.md` - "A plugin can run in another process"
  → Constraint: the orchestrator's held set lives in the orchestrator's process, so a Go call from the daemon's cleanup into the redistribute package is the classic defect. The signal crosses on the EventBus.
- [ ] `ai/doors/plugin-infra.md` - Boundaries
  → Constraint: the engine never enumerates plugins. The exit notice carries what the participant declared, and the engine names no protocol and no feature.
  → Constraint: a field name in a bus payload is wire. The new member is additive and its name is recorded in `process-protocol.md`.
- [ ] `ai/doors/system-plugins.md` - Boundaries
  → Constraint: a plugin owns its whole surface: the retirement, its log lines and its doctor report stay in `internal/plugins/redistribute`.
- [ ] `ai/doors/core.md` - Boundaries
  → Constraint: an event registers its payload type once; the notice keeps its one type in `internal/core/events`, and core imports no component.
- [ ] `docs/architecture/api/process-protocol.md` - "Shutdown", "Original local output across process and Peer lifetimes"
  → Constraint: a whole-daemon stop emits no `bus:participant-exit`, and an endpoint whose effective `on-exit` is `keep` emits none. The retirement follows both, because it listens to that notice.
- [ ] `ai/rules/plugins.md`
  → Constraint: a payload that crosses a boundary is a self-contained value: the new member is a list of strings.

## Current Behavior

Source read at HEAD 66c0849ac7. No run in this design.

**Source files read:**
- [ ] `internal/plugins/redistribute/redistribute.go` - `handleBatch` judges each entry for each consumer and records an accepted Add through `beginDispatchedAdd` and `settleDispatchedAdd`; `run` subscribes to each producer's `route-change` through the bus pointer, then `watchConsumers`; `replayConsumers` asks every producer to send its current set again
- [ ] `internal/plugins/redistribute/held.go` - `heldRoutes` keeps one record per (consumer, source, family, prefix, source instance, table), names the consumer instance (episode) that accepted it, and releases it only when that instance confirms a withdrawal (`withdrawClaim`, `settleWithdrawal`); `retireEpisode` handles a consumer that registers again, never a producer that ends
- [ ] `internal/plugins/redistribute/register.go` - the registration declares one reception, `bgp:state`; `runPlugin` empties the held set at the first `OnConfigure` of a run (`beginRun`)
- [ ] `internal/plugins/redistribute/withdrawal_diagnostic.go` - `reportUnconfirmedWithdrawal` reports a withdrawal a consumer did not confirm as `doctor-redistribute-withdrawal-unconfirmed`
- [ ] `internal/core/redistevents/events.go` - `RouteChangeBatch` carries the protocol, the family and the entries; it names no process and no generation
- [ ] `internal/core/redistevents/registry.go` - `RegisterProducer`, `Producers`: a protocol name is the namespace of its `route-change` message
- [ ] `internal/plugins/connected/eventbus.go`, `internal/plugins/connected/lifecycle.go` - `retire`, called from `OnBye`, sends a Remove for each prefix before the Bye is acknowledged
- [ ] `internal/component/bgp/reactor/register_source_lease.go` - `sourceGenerationCleanup` is a registered generation cleanup that does bounded work inside `cleanupProcess` and writes nothing at a whole-daemon stop
- [ ] `internal/component/sysrib/register_route_view.go` - a second owner registered through `RegisterProcessGenerationCleanup`, for daemon-side state

**Read in part, cited by symbol:**
- `internal/component/plugin/server/dispatch.go` `cleanupProcess`: runs once per generation (`RunRuntimeCleanupOnce`), after dispatch admission stopped and admitted calls joined, and before a replacement registers name-owned state. It calls `withdrawPluginRoutes`, `emitParticipantExit`, `runProcessGenerationCleanups`.
- `internal/component/plugin/server/dispatch.go` `emitParticipantExit`: emits `(bus, participant-exit)` with the endpoint name and its participant path, unless the process keeps its state on exit (`Process.KeepsOnExit`) or the daemon is tearing down (`Server.TearingDown`).
- `internal/component/plugin/server/dispatch.go` `handleSingleProcessCommandsRPC`: `cleanupProcess` also runs for an in-process plugin that ends on its own (`EngineDone`).
- `internal/component/plugin/server/bus_catalog.go` `registerDeclaredBusSends`, `unregisterDeclaredBusSends`: the server keeps each plugin's Stage 1 `Sends` by name; they are dropped by `releasePluginRegistrations` (`restart.go`), which waits for the runtime cleanup first, so they are still present when `cleanupProcess` runs.
- `internal/component/plugin/server/bus_catalog.go` `registerReceiveDeclarations`: every declared reception becomes a subscription of the process's own event stream, on both transports.
- `internal/component/plugin/server/dispatch.go` `deliverEventCaptured`: an emit by a plugin process is admitted only for a message it declared (`checkEngineOpBusSend`).
- `internal/core/events/events.go` `ParticipantExitEvent`: `type`, `endpoint`, `participant`.
- `internal/component/bgp/reactor/reactor.go` `subscribeReplayFenceExit`, `internal/component/bgp/plugins/watchdog/watchdog.go` `parseParticipantExitEvent`: the two readers of the notice today.
- `internal/plugins/kernel/kernel.go` `routeObserver.run`: `withdrawAll` sends a Remove for each announced prefix when its context ends.
- `internal/plugins/ospf/register.go`, `internal/plugins/isis/register.go`: each registers its redistribution consumer with `configredist.ReregisterConsumer` from its own `OnStarted`.

**What happens today when a producer generation ends:**

| Producer | At a graceful end | When it ends with no chance to send |
|----------|-------------------|--------------------------------------|
| connected | `retire` sends each Remove before the Bye is acknowledged | Nothing is sent; the consumers keep every prefix |
| kernel | `withdrawAll` when its context ends | Nothing is sent |
| A producer with no retirement of its own | Nothing is sent | Nothing is sent |

The orchestrator depends on each producer retiring itself. A producer that
does not, or cannot, leaves its routes held until the orchestrator's own run
ends. A replay that omits a prefix withdraws nothing.

**Two facts that bound the design:**
- Stage 1 does not refuse a second participant that declares sending a message another participant already declared (`registerDeclaredBusSends` only checks the tags agree). The engine therefore cannot say that one source has one sender.
- The OSPF and IS-IS redistribution consumers register in a registry of the process they run in, and the orchestrator reads that registry (`configredist.ConsumerNames`, `LookupConsumer`). An orchestrator in another process sees only the consumer its own factory builds (BGP).

**Behavior to preserve:**
- A producer's own Removes: connected's `retire` and kernel's `withdrawAll` keep working and leave nothing for the retirement to do.
- A whole-daemon stop withdraws nothing through this path: each protocol ends its own sessions.
- An endpoint with `on-exit keep` keeps its routes at the consumers.
- A withdrawal goes to the consumer instance that accepted the route and the record stays until that instance confirms.
- The two readers of the exit notice (the BGP reactor, bgp-watchdog) behave as today.
- `withdrawPluginRoutes` and every registered generation cleanup.

**Behavior to change:**
- The exit notice names the messages the ended participant declared sending.
- The orchestrator withdraws what its consumers hold from a source whose producer generation ended.
- `process separate` for the orchestrator is refused with a message (see `### Choices for Thomas`).

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Participant exit notice | `internal/component/plugin/server/dispatch.go` `emitParticipantExit`; `internal/core/events/events.go` `ParticipantExitEvent`; `process-protocol.md`, "Shutdown" | Tells bus subscribers that an endpoint's generation ended, so each releases what it holds for it; silent on `on-exit keep` and at daemon stop | Extends: the notice gains the list of messages the participant declared sending. It stays the one exit signal; no second one is added |
| Run-once process cleanup | `dispatch.go` `cleanupProcess` | Releases one generation after dispatch drained and before a replacement registers | Does not change. It already emits the notice at the point the ordering needs |
| Declared bus sends | `bus_catalog.go` `registerDeclaredBusSends`; `dispatch.go` `checkEngineOpBusSend` | Records each plugin's Stage 1 `Sends` and admits a process emit only for a declared message | Extends by one reader: the notice reads the ended plugin's entry. It is the authenticated link between a process and the protocols it produces |
| Generation cleanup registration | `register_engine_op.go` `RegisterProcessGenerationCleanup` | Calls owners in the daemon with the exact process | Does not apply: the held set lives in the orchestrator's process, and a hook is a Go call in the daemon. It also would be a second exit signal beside the notice |
| RPC route cleanup | `dispatch_route.go` `withdrawPluginRoutes` | Removes Loc-RIB paths a plugin installed through `route-install` | Does not change. It releases no redistribution-held record |
| Held-route records | `internal/plugins/redistribute/held.go` `heldRoutes`, `claimRemove`, `withdrawClaim`, `settleWithdrawal` | Records what each consumer instance holds and withdraws it there, keeping an unconfirmed one | Extends: one more trigger claims the records of a source. The claim, the dispatch and the settlement are the existing ones |
| Consumer replay | `redistribute.go` `replayConsumers`; `replay.go` `replayCoordinator.onConsumerRegistered` | Asks every producer to send its current set, and sends a consumer only what changed | Extends by one caller: after a retirement, so a second live sender of the same source restores its routes |
| Unconfirmed withdrawal report | `withdrawal_diagnostic.go` `reportUnconfirmedWithdrawal`, `doctor-redistribute-withdrawal-unconfirmed` | Reports a withdrawal a consumer did not confirm | Extends by use: a retirement that a consumer does not confirm is reported the same way. No new doctor code |
| Producer self-retirement | `internal/plugins/connected/lifecycle.go` `retire`; `internal/plugins/kernel/kernel.go` `withdrawAll` | Sends Removes at a graceful end | Does not change, and is no longer what correctness rests on |
| In-process-only declaration | `Registration.RunsInProcessOnly`; `config/bus_validate.go`; `plugin/doctor/check_external.go` | Refuses `process separate` for a plugin that reaches daemon state other than the bus, and reports it in `ze doctor` | Extends by use: the orchestrator declares it, because it reads the consumer registry of its own process |

## Design documents

The pages below are derived from the directories of `## Subsystems changed`.
Most of their decision rows are about surfaces this fix does not reach; each
still owes its verdict. Three stand for those rows:

- **No surface:** the fix adds or changes no config statement, command, pipe, answer shape, listener, certificate, install layout or web page.
- **No BGP policy path:** the fix changes no BGP policy chain, next-hop rule, RIB order, peer lifecycle or route refusal record. A retired route leaves through the withdrawal an accepted Remove already takes.
- **No fleet path:** the fix changes no managed listener, fleet alarm or fleet page.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The exit signal crosses on the EventBus, so the orchestrator hears it wherever the producer runs. The orchestrator itself declares that it runs in the daemon only, through the existing declaration, where today it fails with no message |
| `docs/architecture/api/process-protocol.md` | Shutdown | `// Design:` of `internal/component/plugin/server` | "emits no `bus:participant-exit`" | agrees | The retirement listens to that notice and to nothing else, so a whole-daemon stop withdraws nothing through it |
| `docs/architecture/api/process-protocol.md` | Original local output across process and Peer lifetimes | `// Design:` of `internal/component/plugin/server` | "the default is `withdraw`" | agrees | An endpoint with `on-exit keep` sends no notice and keeps its redistributed routes; every other one is retired |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "starts each declared external program in query mode, never its run loop" | agrees | A declaration query starts no process generation, so it ends none and sends no notice |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Every engine operation names the message it carries or `none` with a reason" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "never drops events on queue overflow" | agrees | The design relies on it: a subscriber in another process receives the notice in the engine's order, after the ended generation's last batch |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "a plugin that only an optional dependency edge loads" | agrees | Which plugin may be left out at boot is unchanged; one left out held no route, so its notice retires nothing |
| `docs/architecture/api/process-protocol.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | No grant is added and none is read |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Everything on the bus is a participant named by its configuration path" | agrees | The notice names the ended participant by that path and adds what its registration declared sending |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The bus enforces them when it receives the message" | agrees | The list in the notice is the declaration the bus enforced on that participant's emits, read from the same record |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | No surface |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "replaces the destinations its messages have by registration" | agrees | No surface: the notice is engine-emitted and `send > to` is compiled as before |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "limits who may address a participant" | agrees | No surface |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "compile into one filter per participant" | agrees | The design reads no filter and adds none |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The bus does not arbitrate between participants" | agrees | The engine does not decide which of two senders of one message owns a route: the orchestrator retires the source and asks every live sender to send its set again |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "One display shows every registered default beside what the operator wrote" | agrees | No surface |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Keep allowing plaintext gNMI on loopback" | agrees | No surface |
| `docs/architecture/api/architecture.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "is controlled on the bus only, never on a BGP peer" | agrees | The fix adds no setting anywhere. Whether an ended endpoint's routes are kept is its `on-exit`, written on the bus endpoint and read as before |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "reaches the peers without the reactor lock `r.mu`" | agrees | The retirement withdraws through the consumer's existing withdrawal and adds no call under a reactor lock |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | The design adds no refusal of its own. The orchestrator takes the existing in-process-only declaration, whose handling at start, at commit and at reload is the one that declaration already has (A-6) |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "is superseded for the start: ze starts, that feature stays off" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "hold for the additional services only" | agrees | Which plugin holds the boot is unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "ze keeps only the management plane running" | agrees | What ze does when a plugin fails is unchanged and out of scope |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "by one verdict that is the same at each" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "Every data-plane selector names the plane it programs" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP policy path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | No BGP policy path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No BGP policy path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "use standard last-write-wins folding" | agrees | No BGP policy path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP policy path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No BGP policy path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "is published through one queryable implied-filter seam" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "is reported for the affected peers" | agrees | No BGP policy path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No BGP policy path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No surface |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server`, `internal/plugins/redistribute` | "flow through `locrib` and `sysrib` in the hybrid router model" | agrees | The fix changes no path through the Loc-RIB or the system RIB; it withdraws at redistribution consumers only |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The pipe wins: a command path names the subject and stops" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "A pipe operation works on the answer of the command before it" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "reserve storage for its restart marker before it is needed" | agrees | No BGP policy path: the retirement runs on a plugin's end, never on a restart of ze, and touches no marker |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "renders its scalar key-value block above and each nested list full-width below" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "are declared command-owned pipe operations" | agrees | No surface |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Login form + session cookie (matching the web UI)" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Enforce each authenticated user's RBAC profile" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "is sent to the login page and returned to the page it asked for after login" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No surface |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No surface |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No surface |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "use the shared `listenerTLSMaterial` precedence" | agrees | No surface |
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
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "answers a route refresh the way ExaBGP does" | agrees | No BGP policy path |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No surface |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper's exit notice gains the same member as any endpoint's. It declares no `route-change` send, so its exit retires no redistributed route, and its `on-exit` is read as before |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No BGP policy path |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | The ready handshake is not touched |
| `docs/architecture/route-selection.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "resolves next hops against directly connected networks without the operator writing" | agrees | connected keeps its own retirement and its event path; next-hop resolution reads the Loc-RIB, which this fix does not touch |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "The RIB owes no order between different prefixes it sends together" | agrees | The retirement promises no order between the prefixes it withdraws. The order of one prefix is kept: its withdrawal, then the successor's announcement |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No BGP policy path |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "installs it on the running listener at that reload" | agrees | No fleet path |
| `docs/architecture/fleet-config.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "An authorized operator can commit the first or a later version of a declared device" | agrees | No fleet path |
| `docs/architecture/fleet-alarms.md` | Design decisions | `// Design:` of `internal/component/plugin/server` | "After the configured offline grace period from declaration" | agrees | No fleet path |

## Data Flow

### Entry Point
- A producer's process generation ends while ze runs: a reload stops its plugin, an operator runs `request plugin restart <name>`, or the process ends on its own. Every one of these reaches `cleanupProcess`.

### Transformation Path
1. `cleanupProcess` runs once for the generation, after its admitted calls drained. `emitParticipantExit` builds the notice: the endpoint, its participant path, and the message names that plugin's Stage 1 registration declared sending, read from the server's record of declared sends. With `on-exit keep`, or at a whole-daemon stop, it sends nothing, as today.
2. The orchestrator holds a subscription to `(bus, participant-exit)` on the same bus it reads `route-change` from, taken in `run` after it subscribed to the producers.
3. For each message of the notice named `<protocol>:route-change` where `<protocol>` is a registered protocol, that source has ended. Every other message is ignored.
4. For each ended source, the orchestrator claims every record held from it: for every consumer, every family, the current instance and the earlier instances. A record another caller is already withdrawing is left to that caller.
5. Each claim is withdrawn at the consumer instance that holds it, through `withdrawClaim`: the dispatch an accepted Remove takes, counted in `ze_bgp_redistribute_withdrawals`. A confirmed withdrawal releases the record. An unconfirmed one keeps it as unconfirmed and is reported.
6. When the notice withdrew at least one route, the orchestrator fires the consumer replay (`replayConsumers`). A live sender of the same source sends its set again and its routes are held again; a consumer that already holds a route unchanged is sent nothing.
7. The successor generation starts after `cleanupProcess` returned. Its Adds arrive after the retirement and are recorded as new records.

### Why the order holds without a generation counter
The notice travels the path the batches travel, so the engine's order is the
orchestrator's order. In the daemon, a bus handler runs inside the emit:
the retirement completes inside `cleanupProcess`, before a replacement
registers. No batch of the ended generation follows it, because `cleanupProcess`
runs after that generation's admitted calls joined. Everything held from the
source when the notice is handled therefore belongs to the ended generation or
to another live sender of the same source, and step 6 restores the second.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon cleanup → bus subscribers | `(bus, participant-exit)`, existing event, one added member | No |
| Bus → orchestrator | The orchestrator's bus subscription, as for `route-change` | No |
| Orchestrator → consumer instance | `WithdrawRoute` through `withdrawClaim`, existing | No |
| Orchestrator → producers | `(redistribute, replay-request)`, existing | No |

### Integration Points
- `events.BusParticipantExit`: the typed handle the BGP reactor already subscribes with.
- `heldRoutes`: one new claim, by source, beside `claimRemove` and `claimRejected`.
- `redistevents.ProtocolIDOf`: decides whether a message namespace is a route source.

### Changed-Wire Census

**Search evidence:** scope the whole tree outside `.git` and `tmp`, Go and non-Go; terms `participant-exit`, `ParticipantExit`; known producer `internal/component/plugin/server/dispatch.go` `emitParticipantExit`, known consumer `internal/component/bgp/plugins/watchdog/watchdog.go` `parseParticipantExitEvent`. Non-Go hits are pages only (`docs/architecture/api/process-protocol.md`, `docs/architecture/exabgp-bridge.md`) and one journal file; no shell, Python or `.ci` body reads the payload.

The one wire is the JSON payload of `bus:participant-exit`. It gains the
member `sends`, a list of message names, omitted when empty.

| Wire | Role (writer / reader) | Carrier (file + symbol, or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-------------------------------------------|-----------------|----------------------------------------|
| `bus:participant-exit` payload | writer | `internal/component/plugin/server/dispatch.go` `emitParticipantExit` | The only `EmitEngineEvent` call for `events.EventParticipantExit` | Changed: fills `sends` from the ended plugin's declared sends |
| `bus:participant-exit` payload | writer and reader (the type) | `internal/core/events/events.go` `ParticipantExitEvent` | The registered payload type of the message | Changed: gains the member |
| `bus:participant-exit` payload | reader | `internal/component/bgp/reactor/reactor.go` `subscribeReplayFenceExit` | Typed subscription, reads `Endpoint` | Preserved: reads no new member |
| `bus:participant-exit` payload | reader | `internal/component/bgp/plugins/watchdog/watchdog.go` `parseParticipantExitEvent` | Decodes the bare payload and the enveloped one into the shared type, reads `endpoint` | Preserved: an added member decodes into the same type |
| `bus:participant-exit` payload | reader | `internal/plugins/redistribute`, the new subscription | Added by this spec | New: reads `sends` |
| `bus:participant-exit` payload | reader | A plugin outside the repository that declares the reception | `ai/doors/plugin-infra.md`, the JSON events contract | Preserved: one more member in a JSON object; the page records it |

## The retirement contract

| Condition | Result |
|-----------|--------|
| The notice names `<protocol>:route-change` and consumers hold routes from that source | Each held route is withdrawn once at the instance holding it; confirmed, its record is gone |
| The notice names no `route-change` message, or none of a registered protocol | Nothing is withdrawn, nothing is replayed |
| The source holds nothing (its producer sent its own Removes first) | Nothing is withdrawn, nothing is replayed |
| A consumer instance answers the withdrawal with an error | The record stays unconfirmed, `doctor-redistribute-withdrawal-unconfirmed` reports it, and the next trigger (a Remove, a reload, another exit notice of that source) withdraws it there again |
| The same prefix is held from another source | That record is not claimed: the source is part of the record's key |
| A record of the source is already being withdrawn | It is left to the caller withdrawing it |
| `on-exit keep`, or a whole-daemon stop | No notice, so nothing is withdrawn |
| At least one route was withdrawn | One consumer replay is fired after the withdrawals |

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Every route producer that runs as a plugin process declares its `<protocol>:route-change` send | Eight registrations were found declaring it (ike, bgp-rib, connected, as112, ospf, kernel, static, isis); the producers of l2tp, pppoe and rsvpte and the test producer `fakeredist` were not checked | `TestEveryRouteChangeProducerDeclaresItsSend` walks `redistevents.Producers()` in a package that links the composition root. A producer with a plugin process and no declaration gains it in its registration, in this spec. `fakeredist` gains it for the functional tests | unvalidated |
| A-2 | An in-process producer emits no batch after its `RunEngine` returned | `ai/rules/goroutine-lifecycle.md`: workers are joined before the engine returns; a plugin-process producer is covered by the dispatch drain | `TestProducerExitThenLateBatchIsNotHeldAsCurrent` documents the order the orchestrator relies on; a producer found emitting after its end is fixed in its package | unvalidated |
| A-3 | The declared sends of a plugin are still recorded when `cleanupProcess` emits the notice | `releasePluginRegistrations` waits for the runtime cleanup before `unregisterDeclaredBusSends` | `TestParticipantExitCarriesDeclaredSends` runs the restart path and the reload-removal path | unvalidated |
| A-4 | The replay coordinator's memory of removed routes does not stop a successor's routes from being held | `noteIncremental` was not read | `TestProducerExitThenSuccessorReplayIsHeld`. Where the memory blocks it, the retirement clears that source's entries in the coordinator | unvalidated |
| A-5 | A consumer's `WithdrawRoute` called from inside `cleanupProcess` does not wait on the ended process | The ended process is the producer; the BGP consumer writes on the orchestrator's connection. `sourceGenerationCleanup` already does bounded peer work in the same cleanup | `redistribute-producer-exit-withdraw.ci` ends with the daemon answering commands; a hang is the early signal. Where one is found, the consumer's wait is bounded as `sourceGenerationCleanup` bounds its own | unvalidated |
| A-6 | The existing in-process-only declaration refuses `process separate` at config validation, commit and reload, and at start does what `core-design.md` rules for a service that cannot be served | `config/bus_validate.go` and `plugin/doctor/check_external.go` were named by the sibling spec and not read here | The implementation reads both before the declaration is added; `redistribute-orchestrator-separate-refused.ci` asserts the validation refusal | unvalidated |
| R-1 | Two live participants send one source's `route-change` | Stage 1 does not refuse it | Step 6: the replay restores the live sender's routes. The cost is one withdraw and one announce of those routes |
| R-2 | The retirement lengthens a restart by the time the withdrawals take | A restart of a producer with many held routes is slow | The withdrawals are the ones its own Removes would have cost; nothing is added per route |
| R-3 | A reader of the notice breaks on the new member | bgp-watchdog decodes into the shared type | `TestParticipantExitReadersIgnoreSends` runs both readers on a notice that carries the member |
| R-4 | The orchestrator started as a separate process drops OSPF and IS-IS redistribution with no message | The consumer registry is per process | `RunsInProcessOnly` on its registration: the config is refused with the fix. See `### Choices for Thomas` |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A producer in the daemon is restarted with `request plugin restart` while a BGP peer holds its redistributed route | → | `emitParticipantExit`, the orchestrator's retirement, the BGP consumer's withdrawal | `test/plugin/redistribute-producer-exit-withdraw.ci` |
| The same with the producer started as a separate process | → | The same path, the producer on the socket transport | `test/plugin/redistribute-producer-exit-withdraw-forked.ci` |
| An external producer endpoint with `on-exit keep` ends | → | No notice, routes kept | `test/plugin/redistribute-producer-exit-keep.ci` |
| A config with `bus { endpoint x { internal redistribute-orchestrator; process separate; } }` | → | The in-process-only refusal | `test/parse/redistribute-orchestrator-separate-refused.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A producer announces a route a consumer accepts and holds, then its generation ends with no Remove sent | The consumer instance holding the route receives its withdrawal, and the held set has no record of it | A route whose withdrawal the consumer did not confirm stays recorded as unconfirmed: the consumer still holds it, and AC-6 reports it |
| AC-2 | The same prefix is held from a second source when the first source's producer ends | Only the first source's contribution is withdrawn. The consumer still holds the prefix from the second source and still announces it | The second source's record, because its producer is running |
| AC-3 | A producer is restarted and its successor announces the same prefix | The predecessor's route is withdrawn before the successor's Add is recorded, the successor's route is held and announced, and no later withdrawal removes it | The successor's record: it was announced by a live generation |
| AC-4 | The producer runs in the daemon (DirectBridge) and as a separate process (socket transport), with the orchestrator in the daemon | On both, the route is installed at the destination before the end and withdrawn after it, and a second source's route stays | The second source's route, as in AC-2 |
| AC-5 | A real daemon with a BGP peer: a producer's route is redistributed into BGP and received by the peer, then the producer is restarted | The peer receives the UPDATE, then the withdrawal of that prefix, then the successor's UPDATE for the prefix the successor announces. A prefix from a second source is never withdrawn | The second source's prefix and the successor's prefix |
| AC-6 | A consumer instance answers a retirement withdrawal with an error | The record stays unconfirmed, `show doctor` reports `doctor-redistribute-withdrawal-unconfirmed` for it, and the next exit notice of that source withdraws it there again | The unconfirmed record, until its instance confirms |
| AC-7 | An external producer endpoint with `on-exit keep` ends, and separately the whole daemon stops | No retirement runs: with `keep` the consumers still hold and announce the routes; at daemon stop no withdrawal is sent before each protocol ends its own sessions | Every route of the endpoint, because the operator wrote `keep`; every route at daemon stop, because nothing exited |
| AC-8 | Every protocol with a registered producer that runs as a plugin process | A registration declares sending its `route-change` message, so its exit notice names it | A producer that runs in no plugin process (a subsystem): it has no generation to end, and its routes end with the daemon |
| AC-9 | The exit notice of a plugin that declared sends | The notice carries those message names; the BGP reactor and bgp-watchdog act on it as before | None |
| AC-10 | A notice withdrew at least one route of a source that another live participant also sends | The orchestrator fires one consumer replay after the withdrawals, and the live sender's routes are held and announced again | The live sender's routes |
| AC-11 | A config that starts the redistribute orchestrator as a separate process | `ze config validate` and a commit refuse it, naming the plugin, the reason (it reads the consumer registry of its own process) and the fix (remove `process separate`), and `ze doctor` reports `doctor-plugin-external-unsupported` | None: the orchestrator in the daemon is the supported form |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestProducerExitWithdrawsHeldRoutesOfItsSource` | AC-1: red today, nothing listens to the notice | |
| `TestProducerExitLeavesOtherSources` | AC-2 | |
| `TestProducerExitThenSuccessorAddIsHeld` | AC-3 | |
| `TestProducerExitThenSuccessorReplayIsHeld` | AC-3, A-4 | |
| `TestProducerExitThenLateBatchIsNotHeldAsCurrent` | A-2 | |
| `TestProducerExitWithdrawsAtEveryConsumerInstance` | AC-1 for a route an earlier consumer instance holds | |
| `TestProducerExitUnconfirmedWithdrawalIsKeptAndReported` | AC-6 | |
| `TestProducerExitIgnoresOtherMessages` | The contract's second row | |
| `TestProducerExitWithNothingHeldFiresNoReplay` | The contract's third row | |
| `TestProducerExitFiresOneReplayAfterWithdrawals` | AC-10 | |
| `TestParticipantExitCarriesDeclaredSends` (plugin server) | AC-9, A-3 | |
| `TestParticipantExitStaysSilentOnKeepAndTeardown` (plugin server) | AC-7 at the writer | |
| `TestParticipantExitReadersIgnoreSends` | AC-9, R-3 | |
| `TestEveryRouteChangeProducerDeclaresItsSend` (in a package that links the composition root) | AC-8, A-1 | |
| `TestOrchestratorRunsInProcessOnly` | AC-11 at the registration | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `redistribute-producer-exit-withdraw` | `test/plugin/redistribute-producer-exit-withdraw.ci` | AC-4 (DirectBridge), AC-5: two fake producers, one restarted; the peer sees announce, withdraw, the successor's announce, and never a withdraw of the second source | |
| `redistribute-producer-exit-withdraw-forked` | `test/plugin/redistribute-producer-exit-withdraw-forked.ci` | AC-4 (socket transport): the restarted producer runs through `le mock plugin-external` | |
| `redistribute-producer-exit-keep` | `test/plugin/redistribute-producer-exit-keep.ci` | AC-7: the endpoint ends with `on-exit keep` and the peer receives no withdrawal | |
| `redistribute-orchestrator-separate-refused` | `test/parse/redistribute-orchestrator-separate-refused.ci` | AC-11 | |

Each `.ci` is drafted and proven through `/ze-test`. The forked test needs the
fake producer to hold a bus as a separate process, which
`spec-plugin-event-bus-across-the-process-boundary` delivers; that spec leaves
the forked proof of redistribution to this one, and this test is that proof
for the producer side. Each functional test is shown red with the fix reverted
before it is claimed (`ai/rules/interop-and-goal-validation.md`).

## Subsystems changed
- `internal/component/plugin/server` - the exit notice carries the ended plugin's declared sends
- `internal/core/events` - the exit notice's payload gains the member
- `internal/plugins/redistribute` - the subscription to the notice, the claim of a source's records, the replay after a retirement, the in-process-only declaration
- `internal/test/plugins/fakeredist` - the test producer declares its `route-change` send
- Any producer registration A-1 finds without its declaration - the missing `Sends` entry

### Integration Checklist
- [ ] YANG, CLI grammar, env var: N-A, no config, command or setting is added
- [ ] Doctor: no new code. `doctor-redistribute-withdrawal-unconfirmed` reports a retirement a consumer did not confirm (AC-6); `doctor-plugin-external-unsupported` reports the orchestrator configured as a separate process (AC-11)
- [ ] Functional test: Yes, the four `.ci` files of the test plan
- [ ] Prometheus: no new counter. A retired route is counted in `ze_bgp_redistribute_withdrawals`, whose help text gains the producer end as a cause
- [ ] Public SDK: N-A, no `pkg/` type changes. The bus payload change is documented for plugin authors

### Documentation Update Checklist
- [ ] `docs/architecture/api/process-protocol.md`, "Shutdown" and "Original local output across process and Peer lifetimes": the notice's `sends` member and that redistribution reads it
- [ ] `docs/architecture/core-design.md`, the redistribute orchestrator section: a source whose producer generation ends is retired, and the order argument
- [ ] `docs/guide/redistribution.md`, "Startup Order Does Not Decide the Outcome" and "When Redistribution Cannot Work": what a destination sees when a source's plugin is restarted or removed, `on-exit keep`, and the refusal of the orchestrator as a separate process
- [ ] `docs/plugin-development/`: a producer declares its `route-change` send, and what the engine does with it at exit
- [ ] `docs/architecture/exabgp-bridge.md`: the notice's new member where the page describes it
- [ ] `plan/journal/retained-entry-still-answers-lookups.md`: the 2026-11-13 row is marked fixed with the commit
- [ ] Source anchors of every page edited: `./le doc check all`

## Design presentation

### What changes
- When a route source's plugin is restarted, removed by a reload, or ends, the routes it had redistributed are withdrawn from every destination, whether or not the plugin sent its own withdrawals.
- Routes from other sources, and the routes the restarted plugin announces again, are untouched.
- The exit notice other plugins can subscribe to now says which messages the ended participant declared sending.
- Starting the redistribute orchestrator as a separate process is refused with a message, where today it starts and drops OSPF and IS-IS redistribution without one.

### Before and after
- **Before:** `redistribute { destination bgp { import static; } }`, a BGP peer holds `10.9.0.0/24`. The static plugin ends without sending its withdrawals. The peer keeps `10.9.0.0/24` until the orchestrator itself is restarted.
- **After:** the peer receives the withdrawal of `10.9.0.0/24` when the plugin's generation ends. When the plugin is running again and announces the prefix, the peer receives it again. A prefix imported from connected is never withdrawn.
- **Before:** a destination that fails to withdraw leaves no trace of the stale route.
- **After:** `show doctor` reports `doctor-redistribute-withdrawal-unconfirmed` with the source, the destination and the prefix.
- **Unchanged:** `bus { endpoint feeder { external { run "..."; } on-exit keep; } }` keeps its routes at the destinations when the program ends, and `ze stop` sends no withdrawal ahead of each protocol's own session end.

### Alternatives set aside
- **A registered generation cleanup that withdraws** (`RegisterProcessGenerationCleanup`). It is a Go call in the daemon, and the held set lives in the orchestrator's process. It would also be a second exit signal beside the notice that exists for exactly this.
- **A generation number on every batch.** The skeleton forbids a generation counter, and the engine's ordering already separates the generations: the notice is handled after the last batch of the ended generation and before the first of the next.
- **Each producer retires itself** (`OnBye`, as connected does). It is kept, but it cannot be what correctness rests on: a producer that ends with no chance to send leaves its routes, and every new producer would owe the same code.
- **Map the endpoint to its protocols from the compiled registry in the orchestrator.** An endpoint name can differ from the registration it runs, and a plugin ze does not carry is in no registry. The engine holds the declaration and sends it.
- **Withdraw from a queue after the cleanup returned.** A successor's Add could then be handled before its predecessor's withdrawal, and the withdrawal would remove the successor's route at the consumer.

### Documents departed from
none

### Choices for Thomas
- **The redistribute orchestrator as a separate process.**
  The sibling spec `spec-plugin-event-bus-across-the-process-boundary` leaves the proof that redistribution works forked to this spec. Two facts stand in its way. The OSPF and IS-IS consumers register in a registry of the process they run in, so a forked orchestrator sees only the BGP consumer and drops the other two with no message. And the orchestrator declares no reception of the producers' `route-change` messages, so a forked one is refused each subscription; declaring them makes the engine also queue every batch, JSON-encoded, to the orchestrator's own event stream when it runs in the daemon.
  - **Option A (designed above, AC-11):** declare the orchestrator in-process-only now. `process separate` for it is refused at config validation with the fix, through the existing declaration, and making it work forked becomes a spec of its own after the release.
    Example: `bus { endpoint r { internal redistribute-orchestrator; process separate; } }` fails `ze config validate` with the plugin's name, the reason and "remove `process separate`".
  - **Option B:** make it work forked in this spec: move the consumer registry behind the plugin protocol for OSPF and IS-IS, and choose how the orchestrator takes batches on both transports. It is a design of its own and delays this fix.
  - **Recommendation: A.** The release rule keeps a spec in the release only for a feature that does not work as advertised; a forked orchestrator is not advertised, and A turns a silent loss into a refusal with its fix.

## Implementation Steps

1. **Phase: Exit notice** - write `TestParticipantExitCarriesDeclaredSends`, `TestParticipantExitStaysSilentOnKeepAndTeardown` and `TestParticipantExitReadersIgnoreSends` red, then add the member and fill it from the server's record of declared sends. Update `process-protocol.md` in the same phase.
2. **Phase: Producer declarations** - write `TestEveryRouteChangeProducerDeclaresItsSend`, add each missing declaration it names, and the one of `fakeredist`.
3. **Phase: Retirement** - write the orchestrator unit tests red, then the subscription, the claim by source, the withdrawals and the replay after them. Read `noteIncremental` first (A-4). Update `core-design.md` and the counter's help text.
4. **Phase: In-process-only** - read the declaration's handling (A-6), write `TestOrchestratorRunsInProcessOnly` and the parse test red, then add the declaration.
5. **Phase: Functional proof** - the three `test/plugin` files through `/ze-test`, each shown red with the retirement reverted, and `docs/guide/redistribution.md`.

Each phase ends with its owed commands handed to the main thread: the scoped
package tests (`./le test unit pkg path <dir>/`), the changed-code lint
(`./le go lint run scope "<dir>"`), `./le plugin boundary check`,
`./le plugin declarations check`, `./le arch tier check`, and
`./le test functional plugin` for the named `.ci` files.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `retained-entry-still-answers-lookups` | 2026-11-13 | redistribution `consumerHeld` after unexpected producer exit |

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | 66c0849ac7 |
| Verdict | REWORK |
| Evidence | `internal/plugins/redistribute/held.go` `heldRoutes`: no path releases a record when a source's process ends, so the defect stands |
| Evidence | `held.go` `forgetConsumer`, named by the skeleton, is gone; `retireEpisode` and per-instance withdrawal replaced it (668a254aec) |
| Evidence | `internal/component/plugin/server/dispatch.go` `emitParticipantExit` already signals a generation's end on the bus; the skeleton did not list it |
| Evidence | `ai/META-DECISIONS.md`, "Goal and scope": how ze behaves when a plugin fails is post-release |

The goal holds: at HEAD nothing withdraws what consumers hold from a producer
whose process ended. The skeleton's framing did not fit `main` in three ways.
It was written around an unexpected exit, and the owner has since ruled that
plugin-failure recovery is post-release, so the release claim is restated for
a producer that ends while ze keeps running, with the failure case riding the
same cleanup and no recovery added. It named a held-set function that no
longer exists. And it left the association between a process and its
protocols open, when the engine already records each plugin's declared sends
and already emits an exit notice. The redesign is the one above, and its
"Design Work Owed" list is replaced by the design, the red-first test plan and
the doctor answer in the Integration Checklist.

## Review Gate

| Run | Scope | Lenses | BLOCKER | ISSUE | NOTE | Result |
|-----|-------|--------|---------|-------|------|--------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path <dir>/` and `./le go lint run scope "<dir>"`
- [ ] The four `.ci` files green, each shown red with the fix reverted
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
