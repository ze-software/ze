# Spec: refused-commit-changes-nothing-2-plugins-that-act-because-they-run

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A commit that Ze refuses can open the BGP port, announce kernel routes to neighbors, and take a working static route out of the kernel for good. The owner ruled on 2027-01-01 that a commit that fails leaves everything as it was. |
| RFC gaps | - |
| Depends | spec-refused-commit-changes-nothing-1-apply-order.md |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Every statement about the code was read on 2027-01-01. Nothing was run. Phase 1 is the run that shows the defects.

## Task

Thomas ruled on 2027-01-01 (`plan/records/ruling-refused-commit-changes-nothing.md`):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

The author's reading for this spec, not his words: a plugin that a commit starts, and that acts because it runs, does not act before every check of the commit has passed. What it did is taken back when the commit fails later.

`reloadConfig` starts the plugins that the candidate needs before the plugins that run check it. For most plugins the config decides what they do, and `spec-refused-commit-changes-nothing-3-start-on-the-running-config.md` covers them. These act whatever their config says:

| Plugin | Producing function | What it does before the checks | What a refusal leaves |
|---|---|---|---|
| `bgp` | `Reactor.StartWithContext` publishes the GTSM filter and opens the listeners, from Stage 2 | The port answers, and the kernel has Ze's filter | Nothing, but both were there during the checks |
| `connected` | `followInterfaceAddresses` asks for the address replay from `OnStarted`, and `insertPath` writes the Loc-RIB | The system RIB withdraws a route of Ze with the same prefix (`recordOSInstalledWinner`), and calls a static route proved that was not | A static route is lost. See below |
| `kernel` | `runKernelPlugin` starts its importer from `OnStarted` | It announces the kernel's routes. A running rule `import kernel` passes them to the neighbors | A withdrawal to the neighbors |
| `fib-kernel`, `fib-vpp`, `fib-p4`, `fib-dummy` | `OnStarted` | `fib-kernel` turns on IP forwarding (`emitForwardingDefaults`) and sweeps and writes routes | The routes stay unless `flush-on-stop` says otherwise, and forwarding stays on |
| `ospf` | `startAll` calls `initializeState` | It adds one to the boot count in the daemon's store | The higher count |
| Each plugin with an `OnAllPluginsReady`, such as `bgp-healthcheck` | `startAutoLoadedWithMode` sends the callback to every started plugin that waits for no activation | It begins the work that it keeps for a complete daemon | What that work made |

**The static route that is lost.** A router has `static` and no `connected`. The gateway of the route is on a connected network. The system RIB finds no route that covers the gateway, and programs the route all the same, as unproved. The refused commit starts `connected`, which adds the network, so the route becomes proved. The refusal stops `connected`, the network leaves the Loc-RIB, and `cascadeRecompute` reads "proved before, unproved now" as a lost path and withdraws the route. Nothing puts it back, because the same route announced again changes nothing. A commit that adds `bgp` does the same, because the BGP RIB loads `connected`.

Goal: each of these plugins acts after the checks, and a commit that fails leaves the kernel, the neighbors and the store as they were.

**Not in this spec.** The same route is lost when its proof goes for another reason: an accepted commit removes `connected`, as the rollback of a `commit confirmed` that added it does; its process dies; the hub rejects a commit that removes `connected`, whose process has stopped by then (`stopCollectedProcesses`); or a failed commit added and removed another route that covers the gateway. There the fault is the rule of the system RIB, and not the moment when a plugin acts. `plan/release/fixes/spec-static-route-lost-with-its-proof.md` owns these cases.

## Required Reading

- [ ] `docs/architecture/rib/unified-locrib.md` - sources and next-hop resolution
  → Constraint: a connected path names no next hop, and ends each recursive chain. Until `connected` publishes, a gateway on a connected network has no proof.
- [ ] `docs/architecture/hub-architecture.md` - activation order
  → Decision: routing protocols activate by `rib distance`, one second apart, and the gap is no timeout. `connected` and `kernel` are no protocols, so they take no second of it.
- [ ] `docs/architecture/core-design.md` - "Design decisions", 2026-12-14
  → Constraint: no new declaration is asked of a plugin for the order in which a config is applied. So this spec uses the declarations that exist.
- [ ] `docs/architecture/config/transaction-protocol.md` - phases of the apply
  → Constraint: every section of a plugin that is no routing protocol is applied in Phase 5a, and Phase 5b starts at one known index. Whatever has to run before the first protocol runs there.
- [ ] `docs/architecture/api/process-protocol.md` - `routing-activate`, `post-startup`, `bye`
  → Constraint: a plugin that waits for `routing-activate` needs a distance key today. Stage 1 refuses it without one.
- [ ] `docs/architecture/fib/README.md` - the sweep of a previous run
  → Constraint: a writer asks for a replay when it starts, so a late start loses no route. It replaces and sweeps the routes of an earlier run. So an undo has to put back what was replaced, and no sweep may come before the commit is final.
- [ ] `docs/architecture/bgp/README.md` - peers start after all plugins
  → Constraint: a router with several network instances activates BGP once for each distance.
- [ ] `docs/architecture/ospf/README.md` - index of the OSPF pages
  → Constraint: the saved state has to be read before OSPF opens a transport or subscribes to an event.

## Current Behavior

**Source files read:**
- [ ] `internal/component/plugin/server/reload_dataplane_writer.go` - `autoLoadForReload`, `partitionReloadAutoLoad`
- [ ] `internal/component/plugin/server/startup_autoload.go` - `startAutoLoadedWithMode`: when a started plugin gets `post-startup`
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig`: the order of applies, stops, late starts and activations, with a coordinator and without one
- [ ] `internal/component/plugin/server/reload_tx.go` - `finishWithLock`: where a reload becomes final
- [ ] `internal/component/plugin/server/dispatch_route.go` - `withdrawPluginRoutes`: what the engine does with the routes of a process that ended
- [ ] `internal/component/config/transaction/executor.go` - `Execute`: the management hook and the one-second gap
- [ ] `internal/component/config/transaction/solver.go` - `RoutingBoundaryIndex`, `placeZone3Nodes`
- [ ] `internal/component/plugin/server/routing_activate.go` - `activateRoutingProcesses`, `resolveProcessDistanceKey`: a wait with no key is refused
- [ ] `internal/component/plugin/server/startup_removal.go` - `stopProcessRemoval`, `notifyPluginRemoval`: every stop of a running plugin says `removed`
- [ ] `internal/component/plugin/server/reload_compensation.go` - `compensateReload` refuses to undo an accepted reload. `restoreReload`, `stopForRestoration`
- [ ] `internal/component/bgp/plugin/register.go` - Stage 2 and `OnRoutingActivateInput`
- [ ] `internal/component/bgp/reactor/reactor.go` - `StartWithContext`, `StartPeers`
- [ ] `internal/plugins/connected/connected.go` - `runConnectedPluginWithStores`
- [ ] `internal/plugins/connected/eventbus.go` - `followInterfaceAddresses`
- [ ] `internal/plugins/connected/locrib.go` - `insertPath`, `withdrawLocalPaths`
- [ ] `internal/plugins/kernel/register.go` - `runKernelPlugin`. Its importer follows table 254 without any config
- [ ] `internal/component/sysrib/sysrib.go` - `recordOSInstalledWinner`, `cascadeRecompute`. A route installed as unproved is proved in place when a covering network arrives (`fibInstall`)
- [ ] `internal/component/bgp/plugins/rib/rib_aigp.go` - `runAIGPSelection`: each change of the Loc-RIB selects every stored prefix again
- [ ] `internal/plugins/fib/kernel/register.go` - `OnStarted`
- [ ] `internal/plugins/fib/kernel/fibkernel.go` - `emitForwardingDefaults`, `ownsSlotLocked`, `replaceChange`: a route of an earlier run is replaced in place, and nothing keeps what it was
- [ ] `internal/plugins/fib/p4/register.go` - reads no config: no Stage 2 handler, and a verify that answers nil
- [ ] `internal/plugins/ospf/vrf_runtime.go` - `startAll`, `activateAll`
- [ ] `internal/plugins/ospf/state.go` - `initializeState`

**Behavior to preserve:**
- The state after an accepted commit
- BGP starts no later at a boot than it does today
- A `fib` block that the operator removes keeps its routes unless `flush-on-stop` says otherwise
- The boot count of OSPF rises before the first signed packet
- At a boot, the import of the kernel's routes starts before the first BGP session

**Behavior to change:**
- When these plugins first act. BGP, `connected`, `kernel` and OSPF act on an activation at a boot too
- What the stop of a FIB writer after a failed commit takes back

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Routing activation | `internal/component/plugin/server/routing_activate.go`; SDK `OnRoutingActivate` | A plugin holds still until the checks and the earlier applies are over | Extends: `connected` and `kernel` join it, with no distance key and no gap. At a boot they lead the pass, and a reload activates them when it is accepted. BGP and OSPF do all their work in it |
| The acceptance of a reload | `internal/component/plugin/server/reload_tx.go` `DeferReloadAcceptance`, `finishWithLock` | Holds cleanup that nothing can undo until the last step of the hub has passed | Extends: `connected`, `kernel` and `post-startup` wait for it too |
| `post-startup` | `internal/component/plugin/server/startup_autoload.go` `startAutoLoadedWithMode`; SDK `OnAllPluginsReady` | A reload sends it before the transaction, except to a plugin that waits for its activation | Extends: every plugin that a reload starts gets it when the reload is accepted (`finishWithLock`) |
| The end of Phase 5a | `internal/component/config/transaction/solver.go` `RoutingBoundaryIndex`; the management hook of `OperationExecutor.Execute` | The index where the routing protocols begin. The management hook runs at the index before Phase 5a | Extends: a second hook, of the same form, at this index |
| Start after the transaction | `internal/component/plugin/server/reload_dataplane_writer.go` `partitionReloadAutoLoad` | Splits the starts of a reload in two: before the transaction, and after it when a running process has the name | Extends: a third group, the FIB writers |
| `ProgramsFIB` | `internal/component/plugin/registry/registry.go` `Registration` | Marks a FIB writer | Reused as the sign of the third group |
| Proved and unproved routes | `internal/component/sysrib/sysrib.go` `cascadeRecompute`, `fibInstall` | Proves an installed route in place when its network arrives, and withdraws a route that lost its proof | Does not change: a failed commit never gives it a network of `connected` |
| Routes of an earlier run | `internal/plugins/fib/kernel/fibkernel.go` `retained`, `staleRoutes`; `internal/plugins/fib/vpp/routesource.go` `stale` | A writer knows which routes it found, and not what they held | Extends: it keeps what it replaces or removes, until `post-startup` |
| The stale sweep | `internal/component/sysrib/stalesweep/schedule.go` `Schedule` | Says to both writers when the routes of an earlier run go | Extends: nothing goes before the `post-startup` of the writer |
| Defaults of a source in `sysctl` | `internal/component/sysctl/events/events.go` `EventClearSourceDefaults` | Takes back what one plugin asked for | Reused by an undone `fib-kernel` |
| `bye` with a reason | `internal/component/plugin/server/startup_removal.go` `notifyPluginRemoval` | Says `removed` for every stop in a running daemon | Extends: `undone` |
| In-process verifier | `InProcessConfigVerifier` of a registration | Checks a config with no process | Reused: it is the check of a writer that starts late. `fib-p4` has none and needs none, because no function of it can refuse a config |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/transaction-protocol.md` | Design decisions | decision of 2027-01-01 | "A commit or a reload that fails leaves everything as it was" | agrees | This spec makes the code do it for plugins that act because they run |
| `docs/architecture/plugin/plugin-system.md` | Dependencies | `internal/component/bgp/reactor` | "starts after a selected firewall plugin because its Configure publishes the GTSM" | departs | The activation publishes the filter and opens the listeners. The edge stays, and orders the stop |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/bgp/plugin` | "reactor, and so opens its listeners, from its own configure callback, while" | departs | BGP opens its listeners at its first activation. No peer starts before it, as today |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin/stage1` | "fields through `validateRoutingDistanceDecl`: `defer-routing-activate` requires" | departs | A plugin compiled into Ze may wait with no key. It then acts before every protocol at a boot, and at the acceptance of a reload. For any other plugin the key stays required |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin/server` | "gives no answer within 600 seconds, the longest budget a plugin may declare," | departs | A plugin with no key gets 10 seconds. One that only an optional edge loaded is then left out, and the boot goes on. A protocol keeps the 600 seconds and the refusal |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin/server` | "In a reload, a plugin that ended refuses the reload too, whatever its policy." | departs | A plugin with no key activates when the reload is accepted, so one that ended between its start and then gives a warning. A plugin with a key still refuses the reload |
| `docs/architecture/fib/README.md` | One stale sweep for each network instance | `internal/component/sysrib` | "after the writer started and the answer to its opening request (below), or 5 minutes" | departs | The sweep also waits for the `post-startup` of the writer, so that a commit that fails has swept nothing |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | `internal/plugins/fib` | "[RFC4724-4.1-6] [MUST] After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed. (Section 4.1)" | agrees | The stale routes still go. At a boot `post-startup` goes out when every plugin has started, and the other conditions of the sweep stay |
| `docs/architecture/config/transaction-protocol.md` | Zone 2 to Zone 3 management hook and Phase 5b routing stagger | `internal/component/config/transaction` | "routing bucket starts immediately. Each subsequent distinct `(owner, distance)`" | agrees | The writers start before the first bucket, and count as none |
| `docs/architecture/plugin/plugin-system.md` | Startup phases and callbacks | `internal/component/plugin/server` | "Local setup: long-lived goroutines, subscriptions, per-plugin state" | agrees | `OnStarted` of these plugins goes back to that |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | The protocols keep their order. `connected` and `kernel` speak no protocol: they report what the system holds, and have no place in it |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | The gap stays between protocols alone. The first protocol still starts at once, and no order rests on the gap |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | The dependency stays, and BGP still loads `connected`. In a reload the next hops resolve when the commit is accepted, and the BGP RIB then selects again. The engine names neither |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Requiring new declarations or a management-only recovery mode for policy groups, source lists or configuration ordering." | agrees | No new declaration. `connected` and `kernel` declare the wait that routing plugins declare today, and the writers have `ProgramsFIB` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Such a peer is reported at the activation, as today |
| `standards/rfc/short/rfc5082.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC5082-3-6] [SHOULD] SHOULD ensure that packets classified as Dangerous do not compete for resources with packets classified as Trusted or Unknown. (§3)" | agrees | The filter still goes in before the listeners open. Both move together |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC4271-8.2.1-2] [MUST] A BGP implementation MUST connect to and listen on TCP port 179 (§8.2.1)" | agrees | BGP listens from its activation on. Before it every peer is Idle, and RFC 4271 Section 8.2.2 has an Idle peer refuse connections |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/plugin/server` | "[RFC4271-9.2-2] [SHALL NOT] A route SHALL NOT be installed in the Adj-Rib-Out unless the destination, and NEXT_HOP described by this route, may be forwarded appropriately by the Routing Table. (§9.1.3)" | agrees | A new FIB writer has started before BGP activates, so BGP never announces a route on a router with no writer |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The activations keep their place after interfaces and management |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | The same order holds at a boot, in a recovery and in a commit, and no plugin is delayed for `connected` or `kernel` |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2027-01-01 | "A Ze that runs as root on its own store refuses a change that sets" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP" | agrees | Management does not wait for an activation |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply" | agrees | The distance of BGP does not change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | No process is added |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses" | agrees | The daemon runs in every path of this spec |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "the code should only import subsystem/plugin which are used" | agrees | The engine reads registrations and imports no plugin for it |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | The activation of `connected` keeps the rule: when it fails at a boot, Ze starts without `connected` if only the BGP RIB loaded it, and does not start if the config names it |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | `connected` gets each event. Before its activation it ignores them, and the replay gives their result |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | No grant changes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Its process does not change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2027-01-01 | "The traffic of a configured tunnel goes through" | agrees | What IPsec applies does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | A `bye` never flushes a table of another owner |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | No set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | No set changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve." | agrees | They also keep the routes that they serve with |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | What a boot does with a fault does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2027-01-01 | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | What IPsec applies does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature" | agrees | The general checks give that refusal first, as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is" | agrees | The verdict does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation," | agrees | The verifier does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration" | agrees | What a boot does with a fault does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry" | agrees | What a boot does with a fault does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes`" | agrees | What a boot does with a fault does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | The subscriber and its list do not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's" | agrees | The reactor lock is used as today |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | The reconcile of the peers does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib`" | agrees | The route path does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only`" | agrees | No permission changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address" | agrees | No config word changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose" | agrees | Session admission does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | What a boot does with a fault does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above" | agrees | What a boot does with a fault does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be" | agrees | No route advertisement changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving" | agrees | The hub step that does it does not change |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later" | agrees | A pushed config takes the path of a commit, as today |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "Every `policy route` rule must declare an explicit" | agrees | Only the reading of the `bye` reason changes |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "then remove order from policy route once insert" | agrees | Only the reading of the `bye` reason changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until" | agrees | The wait comes after the activation, as today |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval. A" | agrees | The refresh does not change |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "we should treat process creating routes like" | agrees | At a boot `kernel` still imports before the first session. In a reload its routes can follow the End-of-RIB, and the marker does not wait for them, as this row asks |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | No route path changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address" | agrees | No route path changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439)," | agrees | No dampening is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement" | agrees | Advertisement does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change" | agrees | Advertisement does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch" | agrees | The watch and its order do not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop" | agrees | It is about a session that runs |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH" | agrees | No message changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`)" | agrees | No message changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | No message changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour without LLGR whose" | agrees | No message changes |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart" | agrees | No config word changes |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN" | agrees | No message changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes" | agrees | No message changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile" | agrees | No address family changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "When a primary link fails, fib-kernel itself" | agrees | Only the start and an undone start of a writer change |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | decision of 2026-12-04 | "Fast-reroute metrics are split by layer: OSPF" | agrees | No metric changes |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "`fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS)" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name" | agrees | The drift check does not change |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2027-01-01 | "Drift is checked periodically, and by hand once" | agrees | The drift check does not change |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`:" | agrees | No build tag changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on" | agrees | No build tag changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | What a restore reads does not change |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the" | agrees | The firewall switches its rules in the cutover of the restore, as today |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | The marker does not change |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "A valid pushed file runs once and is removed, so a later commit on the device stays." | agrees | What a boot reads does not change |
| `docs/architecture/appliance/device-config.md` | Design decisions | decision of 2026-12-31 | "Ze runs with a fault only when it has nothing better to run." | agrees | What a boot reads does not change |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering" | agrees | No login changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-31 | "Nothing goes to a TACACS+ server for a command" | agrees | No login changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "An object that exists has every metric of its" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "Every metric of Ze's own has one form:" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The Netdata-compatible metrics keep the names" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The first row above is narrowed for a feature" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "The name from the configuration says which BGP peer" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "A label holds only values that Ze or its configuration" | agrees | No metric changes |
| `docs/plugin-development/metrics.md` | Design decisions | decision of 2027-01-01 | "Ze publishes no value" | agrees | No metric changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address" | agrees | No address group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address" | agrees | No address group changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when" | agrees | No interop suite changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in" | agrees | No interop suite changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip" | agrees | The bridge does not change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | The bridge does not change |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf`" | agrees | No name lookup changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from" | agrees | No name lookup changes |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard" | agrees | No name lookup changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands" | agrees | No command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state" | agrees | No config word changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "key that declares a value check completes" | agrees | No command changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "modifies an existing config line (such as" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the destinations" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants:" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside" | agrees | No display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No login and no listener of the API changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller" | agrees | No login and no listener of the API changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution" | agrees | No bus message and no filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | No message to a peer changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once" | agrees | The graph and its compile do not change |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits" | agrees | The session gives the same candidate to the same reload |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve" | agrees | The restart marker does not change |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "MAC address, and interface/IP migration are declarative" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "they change the machine's state directly, in place of the Unix commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Ze uses horizontal columns when they fit" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Carry both fields with distinct meanings on all five commands" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup:" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "The plugin declares it where it registers its pipe filters" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "You should have a default key for each limit for each command" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "it is judged by that type's check, the address-family registry lookup" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form, as on other routers" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the peer rows themselves," | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`." | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "matching one remote IPv4 or IPv6 address" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects a configured" | agrees | No command changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its" | agrees | It is about route announcements, and no config commit |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "has exactly two forms. (1) Inside the single" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted." | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure that" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal:" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "and used while it works; any VPP that is not Ze's own on" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Ze's own VPP build is always shipped with Ze:" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26," | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "test images included, by one path and with no setting that leaves it out. In Thomas's words" | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships" | agrees | The decision of 2026-12-30 replaced it, and this spec covers the VPP writer |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls:" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions." | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "program carries Ze's VPP and the hashes of its files" | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry" | agrees | No build changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its" | agrees | Which VPP Ze accepts does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles," | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for repeated crashes, the" | agrees | The recovery of VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "Ze detects how to start VPP, and no configuration" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-28 | "When a new Ze finds the VPP that an older Ze" | agrees | How Ze starts and restarts VPP does not change |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-31 | "Every appliance image carries Ze's VPP unless" | agrees | No build changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | The gate comes before the first apply, as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission," | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first:" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service" | agrees | Who checks a list does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers" | agrees | The firewall still enforces the list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group`" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "root against data-plane pruning at startup" | agrees | What a boot prunes does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP and HTTPS" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`," | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "2-tuples stay separate from unary" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | No address group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS in firewall" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server. It contacts no outside" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "stands with the earlier-configuration start path: startup never cuts" | agrees | What a boot does with a fault does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers: a change is" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant," | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again shows" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft that Ze cannot read" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current" | agrees | The editor does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2027-01-01 | "exchanges heartbeats over the SSH connection of the session" | agrees | Its rollback is a reload to the earlier config, in which a started plugin holds still too |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | No config text changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a config name the" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and" | agrees | The listeners get their keys when they open, as today |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single" | agrees | That refusal comes at a check, before any apply |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route" | agrees | What a boot does with a fault does not change |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable," | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first 2026-12-24" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable (with" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "organized by output type" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "`system { log { syslog { ... } } }` supports" | agrees | No setting changes |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2027-01-01 | "`environment { ... }` is legacy and is to be" | agrees | No setting changes |

## Design

### When each one acts

| Plugin | At a boot | In a reload that starts it |
|---|---|---|
| FIB writers | As today, before every activation | After the last check and the last section apply, before the first activation |
| `connected`, `kernel` | In the activation pass, before the first protocol and with no wait | When the reload is accepted |
| `bgp` | At its first activation: the GTSM filter for all peers, then every listener, then the peers of that activation | The same |
| `ospf` | At its activation: the saved state, then the subscriptions, then the sockets | The same |
| The work in `OnAllPluginsReady` | As today | When the reload is accepted, after `connected` and `kernel` |

**What a failed commit has to undo.** Of `connected` and `kernel`, nothing: they have published nothing when it fails. The same holds for the work in `OnAllPluginsReady`. BGP closes its port and takes its filter out when it stops, as today. When the hub rejects a commit after OSPF has activated, the higher boot count stays: OSPF may have signed a packet with it, and RFC 7474 Section 2 lets a count only rise. Only the FIB writers have work, which "What a stop takes back" describes.

**When a reload is accepted.** The hub accepts a reload as its last act (`acceptPublished`), after its listeners moved and the candidate was published. From then on `compensateReload` refuses to undo it, so what acts there needs no undo. A reload without the hub accepts when it returns. The server remembers which plugins the reload started. In `finishWithLock` it activates those that wait with no key, and then sends each one its `post-startup`. An accepted reload can rest on an earlier one that was rejected or is still open, and whose plugins stay. It then does the same for those plugins, as it completes their receipts today. An accepted `finishWithLock` holds no transaction lock, so it skips a plugin that left its slot meanwhile.

Two cases act at once, as today. A plugin that the restoration of the earlier config starts again is one, because it brings back what was there. That restoration also ends in `finishWithLock`, with `acquire` false, and is no acceptance. The replacement of a process that ended is the other. A reload starts such a replacement before the plugins check the candidate (`restartDownPluginsForReload`), and a `kernel` or `connected` that had crashed then acts at once (`activateReplacementRouting`). `plan/release/fixes/spec-refused-commit-changes-nothing-3-start-on-the-running-config.md` decides this case.

An activation at the acceptance cannot refuse the commit any more, and neither can a plugin that ended before it: its stop is a warning, and `ze doctor` names it. The activation gets the 10 seconds of a `post-startup`. When it fails, the plugin gets no `post-startup`, and the outcome is recorded as for one that did not arrive (`recordPostStartupOn`): a warning, and `ze doctor` names the plugin.

**Why BGP and OSPF do not wait for it.** Their activation can fail: a filter list that Ze refuses, a port or a socket that does not open. That has to refuse the commit, so it stays inside the transaction, which rolls back on it. They need nothing of `connected` for it.

**What an accepted commit loses by the wait.** The wait lasts as long as the activations that follow and the last steps of the hub, so about a second for each further protocol.

| In the meantime | What ends it |
|---|---|
| A new static route with its gateway on a connected network is programmed as unproved, as on a router without `connected` | The next cascade proves it in place. The route never leaves the plane |
| Linux can refuse a new static route that has its gateway inside another static route, and Ze then warns with `fib-sync-failure` | The proved entry names the gateway of the other route. Linux takes it, and the warning clears (`processEvent`) |
| The BGP RIB selects no route whose next hop is on a connected network | It selects again at each change of the Loc-RIB (`runAIGPSelection`). In a process of its own it asks every second |
| A neighbor that comes up at once gets its End-of-RIB before the routes of `import kernel` or `import connected` | The routes follow as updates |

**At a boot they take no turn.** `connected` and `kernel` wait for `routing-activate` and declare no distance key. A plugin compiled into Ze that does so acts at the head of the activation pass, and the one-second gap does not count it. So BGP starts no later than today. For a plugin that is not compiled into Ze, Stage 1 still refuses the wait without a key, because there it is a mistake of the author. They cannot wait for `post-startup` instead: at a boot it goes out after the activation pass (`signalStartupComplete`), when the first BGP session may already have started. And a plugin in a process of its own cannot tell a boot from a reload, so the engine chooses the moment.

**When such an activation fails at a boot.** On Linux an optional edge of the BGP RIB loads `connected` (`register_connected_linux.go`), and the failure of such a plugin may not stop Ze. So a plugin without a key gets 10 seconds here too, and not the 600 of a protocol (`sendBootRoutingActivate`). When it answers with an error, or not in time, what loaded it decides (`recordBootRouting`):

| What loaded it | The boot |
|---|---|
| Only an optional edge | Goes on. Ze leaves the plugin out as after a failed handshake (`dropOptionalStartup`), and `ze doctor` names it under `doctor-plugin-stopped` |
| The config requires it | Is refused, with an error that names the plugin |

One that ended before its activation is judged as today (`judgeEndedAtBoot`).

`connected` asks for a replay of the addresses, and the answer comes as events. So at a boot too a static route can be selected first, and is then proved in place. Before its activation `connected` drops address events, because the replay holds every address. At a boot `kernel` imports before the first BGP session, because BGP activates after it.

**The writers.** The coordinator gets a second hook, beside the management hook, at the index where the routing protocols begin. In it the server starts the writers. A commit with no routing protocol never comes to that index. The hook then runs after the last node, and after the management hook, which has the same rule today (`OperationExecutor.Execute`). When no running plugin is affected, `reloadConfig` uses no coordinator, and starts the writers before its own activations. A commit that only adds `static` takes that path.

| Start of a writer | When |
|---|---|
| The router had none, or the new one has another name | In the hook |
| The new one has the name of a running one | After the transaction, as today, because the name is taken until then. The old one programs every route until it stops |
| A writer that crashed | As today |

**BGP with several instances.** The buckets of BGP activate one after the other. The first one opens the listeners of all instances, because a peer of a later bucket is held until its own activation, as a peer is held today between Stage 2 and the activation.

### What a stop takes back

`bye` gets a second reason. The engine sends none when the daemon stops, as today.

| Reason | Sent for | The plugin |
|---|---|---|
| `removed` | An accepted commit that takes the plugin out | Does what its config says |
| `undone` | A start that a failed commit made, in `autoStopPluginNames` and in `restoreReload` | Takes back all that this run made |

An undone FIB writer leaves the plane as it found it:

| What the plane held at the start of the writer | What `undone` does |
|---|---|
| Nothing for the prefix or label | Removes what this run added |
| A route or label of an earlier run that this run replaced, or removed because the system RIB or a label source withdrew it | Puts it back as it was read |
| A route or label of an earlier run that this run did not touch | Nothing |

No sweep runs before the `post-startup` of the writer, which says that the commit is final. So an undone writer has swept nothing, and the next-hop objects of the earlier run are still there. After that callback the sweep comes when it does today.

Only a writer that finds leftovers has work here. Before it replaces or removes one, it reads the whole entry from the plane and keeps it: next hops, labels, metric and the next-hop objects that it names. It drops all of them at its `post-startup`. At a boot the same callback ends the time in which it keeps them. `fib-kernel` also clears its `sysctl` defaults.

`fib-kernel` saves the owner of each MPLS label in the daemon's store (`mplsowner.go`), and a later run needs it to take a label over or to sweep it. So an undone `fib-kernel` also puts those records back as it read them at its start.

**Where this work runs.** The engine waits 500 ms for the answer to a `bye` (`pluginRemovalGrace`), and putting many routes back can take longer. So the handler of `bye` notes the reason and answers at once, as the one of the firewall does. The work comes at the end of the plugin, after its last write and before it closes the plane. There `fib-kernel` flushes its routes today. `fib-vpp` and `fib-p4` do not wait for their worker at that point, and they will. The engine waits for the plugin to end with no such limit (`stopRemovedProcess`). A route that cannot go back is logged and reported, as one that the flush cannot remove is today.

`undone` has to reach no reader that takes an unknown word for a daemon stop. Three compare the reason with `removed`, and a firewall that reads anything else flushes the tables of every owner. They change first, in this spec: each `bye` means that the daemon goes on.

### Diagram

```
          before                                after
start     bgp: port open, filter in             bgp: reads its config
          connected: networks in Loc-RIB        connected, kernel: hold still
          fib-kernel, kernel: act               fib-kernel: not started
check     others refuse > stop                  others refuse > stop, nothing to undo
apply                                           operations, sections
writers                                         fib-kernel starts
activate  static > 1 s > bgp                    static > 1 s > bgp: filter, port, peers
hub       listeners, publication                the same. A failure here stops and undoes all of the above
accepted                                        connected, kernel: publish
                                                post-startup: fib-kernel drops what it kept, and may sweep
```

## Data Flow

### Entry Point
- Each path that reaches `reloadConfig`, and the boot for `bgp`, `connected`, `kernel` and `ospf`

### Transformation Path
1. General checks, then the start of every plugin except the writers
2. Section verify, operation verify, then the applies up to the end of Phase 5a
3. FIB writers start, and each one asks the system RIB for a replay
4. The routing protocols activate or apply by distance, one second apart
5. The stops and the late starts of today, then the last steps of the hub
6. The reload is accepted: `connected` and `kernel` activate, then `post-startup` goes to each plugin that the reload started. Or it fails: `undone` to each of them, producers before writers

With no affected plugin there is no coordinator: step 2 has no apply, and the stops of step 5 come before step 3, as today.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | `routing-activate` to `connected` and `kernel`, in the daemon and in a process of their own; `bye` with `undone` | No |

### Changed-Wire Census

**Search evidence:** searched `OnBye(`, `SendBye`, `byeReasonRemoved` and `"removed"` in the Go files of `internal/` and `pkg/`. Positive control: `policyroute` compares with `removed`, and `notifyPluginRemoval` sends it. All are Go only. `routing-activate` and `post-startup` keep their form. `defer-routing-activate` of Stage 1 keeps its form, and its check is a row below.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `bye` reason | writer | `internal/component/plugin/server/startup_removal.go` `notifyPluginRemoval` | sends `removed` always | Changes: `undone` for a start that a failed commit made |
| `bye` reason | reader | `internal/component/firewall/engine.go` `runEngine` | compares with `removed` | Changes: any reason means that the daemon goes on |
| `bye` reason | reader | `internal/plugins/policyroute/register.go` | compares with `removed` | Changes: the same |
| `bye` reason | reader | `internal/plugins/flowspec-firewall/engine.go` | compares with `removed` | Changes: the same |
| `bye` reason | reader | `internal/plugins/fib` (the kernel, VPP and P4 writers) | no handler | Changes: `undone` |
| `bye` reason | reader | `internal/plugins/connected/eventbus.go`, `internal/plugins/fib/dummy/register.go`, `internal/plugins/ldp/register.go`, `internal/plugins/isis/register.go`, `internal/plugins/ntp/register.go`, `internal/plugins/dhcpserver/register.go`, `internal/plugins/dnsresolver/register.go`, `internal/plugins/ddos`, `internal/component/l2tp/plugins/pool/register.go`, `internal/component/bgp/plugins/epe/epe_plugin.go`, `internal/component/bgp/plugins/ls_export/export_plugin.go`, `internal/component/bgp/plugins/adj_rib_in/rib.go` | take the reason and do not read it: each one withdraws what it published | Preserved: that is also what `undone` asks |
| `bye` reason | reader | a plugin of a third party | the protocol page calls it optional | Preserved, and the page lists the words |
| `defer-routing-activate` | writer | `pkg/plugin/sdk/sdk.go`, for a plugin with `OnRoutingActivate` | sets it at Stage 1 | Preserved |
| `defer-routing-activate` | reader | `internal/component/plugin/stage1/stage1_validators.go`, `internal/component/plugin/server/routing_activate.go` | refuse it without a key | Changes: accepted without a key from a plugin compiled into Ze, in either placement |

### Integration Points
- `partitionReloadAutoLoad` - takes `ProgramsFIB` from the registry
- `RoutingBoundaryIndex` - the place of the new hook
- `appendDeferredRoutingNames` - keeps a plugin that the reload started and that waits with no key out of `affected`, as today, and now also out of the activations of the transaction
- `resolveProcessDistanceKey` - answers that a plugin that waits with no key is no routing protocol, in place of an error. `buildTxInputsWithDeferred` calls it for running plugins too, so an error would fail a later commit
- `finishWithLock` - activates those plugins and sends each `post-startup`
- `ReloadRoutingStaggerAllowance` - does not count a plugin that waits with no key

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | No plugin needs a FIB writer to start first, so no other plugin starts late because of one | `TestNoRegistrationDependsOnAFIBWriter` | That test | unvalidated |
| A-2 | A listener that opens at the activation loses nothing | Peers are held until the activation today, so an early connection has no session | The BGP and graceful-restart suites | unvalidated |
| A-3 | The replay holds every address, so dropping earlier events loses none | `connected` relies on it today at its start | AC-5 | unvalidated |
| A-4 | The list of plugins that act because they run is complete | A search of the registrations and their `OnStarted`. The owners of a config root that were not read are caught by the conformance step of spec 3 | That step | unvalidated |
| A-5 | No check, no apply and no step of the hub needs a started plugin to have had its `post-startup` | A participant filter is admitted with that callback (`deliverPostStartup`), so a filter that a commit adds is admitted when the commit is accepted | `TestReloadPassesBeforeItsStartedPluginsAreReady`, and the filter suites | unvalidated |
| A-6 | A writer can read an entry of an earlier run and write the same entry back: a multipath route with its next-hop objects, a label entry, and a route of VPP | The kernel lists whole routes (`listZeRoutes`). For VPP the writer reads only the keys today (`readLeftovers`), and the reply of the dump has the paths | `TestUndoneWriterPutsBackWhatItReplaced` on the kernel, and `TestVPPUndoneWriterDeployment` on a real VPP v26.06 | unvalidated |
| A-7 | No activation of a routing protocol fails because no network of `connected` is in the Loc-RIB | The BGP reactor reads the Loc-RIB for AIGP and at a planned restart alone. `activateVRF` of OSPF opens its sockets from its config | AC-5 and the BGP and OSPF suites | unvalidated |
| R-1 | A writer that starts inside the transaction takes longer than the apply budget, and the commit fails | A start that waits for VPP | The start keeps its own stage timeout, and the deadline of the apply grows by it, as it grows for the one-second gaps | open |
| R-2 | A route that a new writer replaces while the commit runs carries traffic another way until the undo | AC-8 compares before and after, not during | A commit that passed every check fails seldom, and the prefix always has a route | open |
| R-3 | At a boot with very many leftovers the kept entries take memory until `post-startup` | The memory of the daemon at the start | Only what is replaced is kept, and BGP replaces its routes after its sessions come up | open |
| R-4 | A commit that is accepted and adds static routes over other static routes warns with `fib-sync-failure` for the time until its acceptance | The warning stands after the commit | It clears when the proved entry is in the kernel. AC-5 asks for it. The error event stays in the log | open |
| R-5 | A privileged port that Ze cannot open is now refused at the activation | `test/plugin/bgp-listen-privileged-port-refused.ci` | The text and the exit stay. The activation refuses a boot and a reload too | open |
| R-6 | A routing protocol of Ze waits for its activation and forgets its key. It then acts before all others at a boot, and after the commit in a reload | Such a plugin in the registry | `TestOnlySystemSourcesActivateWithoutADistance`, over the registry. For other plugins Stage 1 still refuses it | open |
| R-7 | The activation of `connected` or `kernel` fails after the commit was accepted, so the router runs without their routes | The warning of `recordPostStartupOn`, and `ze doctor` | AC-12. A restart of the plugin activates it again (`activateReplacementRouting`) | open |
| R-8 | A writer never gets its `post-startup`, so it never sweeps, and the routes of an earlier run go on forwarding | The engine gives up after 10 seconds, warns, and `ze doctor` names the plugin (`recordPostStartupOutcome`) | A restart of the plugin sends the callback again | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A reload that adds `connected`: refused, rejected at the end, and accepted | → | `finishWithLock`, the activation of `connected` | `test/reload/refused-commit-keeps-static-route.ci` |
| A reload that adds `bgp` and is refused | → | the activation of BGP | `test/reload/refused-commit-opens-no-bgp-port.ci` |
| A reload that adds `static` and that the hub rejects at the end | → | the start of the writer before the activations, and `undone` | `TestUndoneWriterStartLeavesTheKernelAsItWas` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | No `connected` runs. Static route B has its gateway on a connected network, and static route A has its gateway inside B. A commit adds `connected`. In one run a running plugin refuses it, and in another the hub rejects it after the last activation. Both again with `connected` in a process of its own, and with the system RIB in one | `ip route` gives the same text before, during and after the commit, with B in it | B: the config holds it. A is absent before and after, because Linux refuses its gateway |
| AC-2 | The same router. A commit adds `bgp`, with the same two runs | `ip route` is as in AC-1. In the first run a connection to port 179 gets a reset before, during and after, and `nft list ruleset` does not change. In the second the two are after the commit as they were before it | None: the config that runs has no BGP |
| AC-5 | A commit adds `connected`, `bgp`, and the static routes of AC-1, and is accepted | BGP activates one second after `static`, and `connected` when the commit is accepted. B stays in the kernel from its first install on. At the end A is in the kernel over the gateway of B, `show rib nexthop` lists both gateways as resolved, and no `fib-sync-failure` warning stands. A BGP route whose next hop is on the connected network is selected | None: all are new |
| AC-6 | BGP runs with the rule `import kernel`, and no `kernel` block exists. A commit adds it. In one run a check refuses it, and in another the hub rejects it at the end | The neighbor gets no UPDATE during the commit, and keeps the routes that it had | The routes that Ze announced before |
| AC-7 | The same commit, accepted. Then a boot with the same config | The neighbor gets the routes of the kernel each time. At the boot they come before the End-of-RIB | None: each route of table 254 that the rule takes is announced |
| AC-8 | A router has no FIB writer, and the kernel holds three routes of an earlier run. A commit adds `static` with one of these prefixes over another next hop, and a new prefix. The hub rejects the commit after the applies | `ip route show table all`, `ip nexthop` and `net.ipv4.conf.all.forwarding` give the same text before and after, with `flush-on-stop` at its default | The three routes, each with the next hop and metric that it had. They are of an earlier run, which the operator did not ask to flush |
| AC-9 | An accepted commit removes a `fib kernel` block with `flush-on-stop` at its default | The routes stay in the kernel, as today | The routes of Ze, because the operator did not ask for a flush |
| AC-10 | A commit adds `ospf` with a cryptographic key chain and is refused. The same commit is then corrected | The stored boot count is unchanged after the refusal, and one higher after the accepted commit | None: one start of OSPF is one count |
| AC-11 | A router boots with `bgp`, `static` and a peer that has TTL security | The GTSM filter is in the kernel before port 179 answers, and the sessions come up as today | None: the result of a boot does not change |
| AC-12 | A commit adds `connected` and is accepted, and the activation of `connected` answers with an error, or not within 10 seconds. Again with the process of `connected` ended between its start and the acceptance | The commit stays accepted, a warning names the plugin, and `ze doctor` lists it until a restart of the plugin publishes the networks | The rest of the commit: it runs |
| AC-13 | A commit starts a plugin that has an `OnAllPluginsReady`: refused by a check, rejected by the hub after the applies, and accepted | The handler runs once, after the accepted commit became final | None: a refused or rejected commit never calls it |
| AC-17 | A router has no FIB writer. A commit adds `static` and `bgp` | The writer listens for routes before the first routing protocol activates, so BGP activates on a router that programs its routes. The static route reaches the kernel | None: both are new |
| AC-18 | A router boots with `connected`, `kernel`, `static` and `bgp`, and again without the first two | The time between the activation of `static` and that of BGP is the same one second in both. `static` is the first to start the gap | None: nothing else moves |
| AC-21 | A router has no routing protocol. A commit adds `fib kernel` and `connected`, and changes an interface | The writer starts once, after the last apply. `show rib connected` lists the networks after the commit has returned. The addresses come as events after the activation, so the test waits for that state | None: both are new |
| AC-24 | A router boots with a `bgp` block and no `connected` block, and the activation of `connected` answers with an error, or not within 10 seconds. The same again with a `connected` block | Without the block Ze starts, BGP activates, and `ze doctor` lists `connected` under `doctor-plugin-stopped`. With the block Ze does not start, and the error names `connected` | Without the block, all but `connected`: the config does not name it. With the block, none |

The numbers 3, 4, 14 to 16, 19, 20, 22 and 23 were criteria of an earlier draft. What they still need moved to `plan/release/fixes/spec-static-route-lost-with-its-proof.md`.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestConnectedHoldsStillBeforeItsActivation` (`internal/plugins/connected`) | AC-1, AC-5 | |
| `TestKernelHoldsStillBeforeItsActivation` (`internal/plugins/kernel`) | AC-6, AC-7 | |
| `TestSystemSourcesActivateWhenTheReloadIsAccepted` (`internal/component/plugin/server`) | AC-1, AC-5, AC-6. The activation comes after the last step of the outer scope and before `post-startup`, with a coordinator and without one, and for a plugin of an earlier scope, rejected or still open, that the accepted one keeps. A plugin that left its slot is skipped. A refused, a rejected and a restoring scope send none for the plugins that the failed commit started. A plugin that a restoration starts again is activated at once | |
| `TestActivationThatFailsAfterTheAcceptance` (`internal/component/plugin/server`) | AC-12 | |
| `TestBootActivationWithoutADistanceThatFails` (`internal/component/plugin/server`) | AC-24: an error and no answer, each for a plugin that only an optional edge loaded and for one that the config requires | |
| `TestOnlySystemSourcesActivateWithoutADistance` (`internal/component/plugin/all`) | R-6, over the registry | |
| `TestWaitWithoutADistanceIsRefusedForAnExternalPlugin` (`internal/component/plugin/stage1`) | The check of Stage 1 that stays | |
| `TestActivationWithoutADistanceTakesNoTurn` (`internal/component/plugin/server`) | AC-18, with an injected clock, at a boot | |
| `TestFIBWritersStartBeforeTheFirstActivation` (`internal/component/plugin/server`) | AC-17, over the registry, with a coordinator and without one | |
| `TestHookRunsWithoutARoutingProtocol` (`internal/component/config/transaction`) | AC-21: once, after the last node and after the management hook | |
| `TestStartedPluginsAreReadyWhenTheReloadIsAccepted` (`internal/component/plugin/server`) | AC-13 | |
| `TestReloadPassesBeforeItsStartedPluginsAreReady` (`internal/component/plugin/server`) | A-5: a commit adds a filter plugin and a peer that uses it. The checks, the applies and the acceptance pass with no `post-startup` sent. A session that comes up before the acceptance sends no route past the filter | |
| `TestUndoneStartSaysUndone` (`internal/component/plugin/server`) | The reason for each kind of stop | |
| `TestUndoneWriterStartLeavesTheKernelAsItWas` (`internal/plugins/fib/kernel`, in a network namespace) | AC-8, AC-9 | |
| `TestUndoneWriterPutsBackWhatItReplaced` (`internal/plugins/fib/kernel`, in a network namespace) | AC-8 and A-6: a route with one next hop, one with several, a label entry, and each of them withdrawn instead of replaced. The label case also compares the saved owner of the label in the store. With more routes than 500 ms can put back | |
| `TestUndoneVPPWriterPutsBackWhatItReplaced` (`internal/plugins/fib/vpp`) | AC-8 for VPP, on the fake | |
| `TestVPPUndoneWriterDeployment` (`internal/plugins/fib/vpp`, tag `integration`) | AC-8 and A-6 on a real VPP v26.06 in a container, as `TestVPPHiddenLeftoverDeployment` has it: the same three kinds of entry, and a dump before and after | |
| `TestNoSweepBeforePostStartup` (`internal/component/sysrib/stalesweep`) | No stale route goes before the callback, and each one goes after it | |
| `TestBGPOpensNothingBeforeItsActivation` (`internal/component/bgp/plugin`) | AC-2, AC-11, with two instances at two distances | |
| `TestOSPFReadsItsStateAtItsActivation` (`internal/plugins/ospf`) | AC-10 | |
| `TestEveryByeKeepsTheOtherOwnersTables` (`internal/component/firewall`) | No reason is read as a daemon stop | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `refused-commit-keeps-static-route` | `test/reload/refused-commit-keeps-static-route.ci` | AC-1, and AC-5 as its last part. It records the routes with `ip monitor route` during the commit | |
| `refused-commit-opens-no-bgp-port` | `test/reload/refused-commit-opens-no-bgp-port.ci` | AC-2 | |
| `refused-commit-announces-no-kernel-route` | `test/reload/refused-commit-announces-no-kernel-route.ci` | AC-6, AC-7 | |

## Subsystems changed
- `internal/component/plugin/server` - when a reload starts the FIB writers, which plugins activate at its acceptance, when `post-startup` goes out, and the reason of a `bye`
- `internal/component/plugin/stage1` - the wait for an activation without a distance key
- `internal/component/config/transaction` - one hook between the last section apply and the first routing protocol, which also runs when there is none
- `internal/component/bgp/plugin` - what Stage 2 and the activation do
- `internal/component/bgp/reactor` - the filter and the listeners leave `StartWithContext`
- `internal/plugins/connected` - its activation
- `internal/plugins/kernel` - its activation
- `internal/component/sysrib/stalesweep` - a stale sweep that waits for `post-startup`
- `internal/plugins/fib` - what an undone writer removes and puts back
- `internal/plugins/ospf` - the saved state at the activation
- `internal/component/firewall` - the reason of a `bye`
- `internal/plugins/policyroute` - the same
- `internal/plugins/flowspec-firewall` - the same

### Integration Checklist
- [ ] YANG, CLI grammar, metrics: N-A, no config word, command or state is added
- [ ] Doctor: N-A, no dependency is added. The refusals keep their codes

### Documentation Update Checklist
- [ ] `docs/architecture/plugin/plugin-system.md`, "Dependencies": the activation of BGP
- [ ] `docs/architecture/api/process-protocol.md`: when BGP opens its listeners, the wait without a distance key and what its failure does at a boot and in a reload, when a reload sends `post-startup`, and the reasons of a `bye`
- [ ] `docs/architecture/config/transaction-protocol.md` and `docs/architecture/config/apply-ordering.md`: the hook before Phase 5b, and what acts when a reload is accepted
- [ ] `docs/architecture/hub-architecture.md`: what comes before the first protocol in the activation pass of a boot
- [ ] `docs/architecture/rib/unified-locrib.md`: when `connected` publishes
- [ ] `docs/architecture/fib/README.md` and `docs/architecture/fib/fib-vpp-route-ownership.md`: what an undone writer removes and puts back, and that no sweep comes before `post-startup`
- [ ] `docs/architecture/gtsm.md`: when the filter goes in
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rule 3: every `bye` is a stop with the daemon running
- [ ] `./le spec citation anchors spec <path>` at the start of each phase

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: no capability is added | nothing known |
| User documentation (`docs/guide/`, `docs/features/`) | not searched yet: the last phase searches `docs/guide` for `connected`, `import kernel` and `flush-on-stop` | nothing known |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | not searched yet: the same search | nothing known |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: a correction | nothing known |
| Wiki, updated by the wiki sync | follows `docs/` | nothing known |

## Design presentation

### What changes

A plugin that a commit starts holds still until every check has passed. Then the FIB writers start, and the routing protocols follow in their order, with BGP opening its port. None of this makes BGP start later. When the commit still fails, each of them takes back what it made, and a FIB writer puts back the older routes that it replaced.

`connected` and the kernel import wait longer: they begin when the commit can no longer fail. So a failed commit that adds them has nothing of theirs to take back, and it changes no static route through them. In a commit that is accepted, BGP can run for a moment, about a second for each further protocol, before the routes of these two arrive.

A static route can still be lost in four other ways, and `plan/release/fixes/spec-static-route-lost-with-its-proof.md` owns them:
- An accepted commit removes `connected`. The rollback of a `commit confirmed` that added it is such a commit.
- The process of `connected` dies.
- A commit that removes `connected` is rejected at the end. The route is away until `connected` runs again.
- A failed commit added and removed another route that covers the gateway.

### Before and after

A router runs this, and the operator adds BGP with a mistake in another block:

```
static {
	route 198.51.100.0/24 {
		next {
			hop 192.0.2.1;
		}
	}
}
```

| | Before | After |
|---|---|---|
| During the checks | Port 179 answers | A connection to port 179 is refused |
| After the refusal | The route to 198.51.100.0/24 is gone, and stays away until it is removed from the config and added again | The route was never touched |

### Alternatives set aside
- `connected` and `kernel` publish before the first protocol in a reload too: the hub can still reject the commit, and the system RIB would need to remember what each route was before, to put it back.
- The process of `connected` starts when the commit is accepted: the BGP RIB and the redistribution need it, so they would start late too, and a start that fails could not refuse the commit.
- `connected` always runs, beside `static` too: it loads the interface component on a router that has no `interface` block.
- BGP and OSPF wait for the acceptance too: a port or a socket that does not open could not refuse the commit.
- The FIB writers start last, after the transaction: BGP could announce a route that no writer has programmed.
- An undone writer flushes all routes of Ze: the routes of an earlier run would go too.
- A distance key for `connected` and `kernel`: BGP would start one or two seconds later, and the gap would prove nothing.
- A leaf `rib distance kernel`: a config word that ranks no route.
- A new registration field for a plugin that acts as soon as it runs: a new declaration, which the decision of 2026-12-14 sets aside for the order of a config.
- `connected` and `kernel` act in `OnAllPluginsReady`, which a reload sends at the same moment: at a boot that callback has no order against the first session, so the routes could come after the End-of-RIB.
- Every removed writer flushes its routes: it would end `flush-on-stop`.

### Documents departed from

These sentences are the pages' own, and no decision of Thomas.

| Page and section | Before | After |
|---|---|---|
| `docs/architecture/api/process-protocol.md`, 5-Stage Startup Protocol | BGP "starts its reactor, and so opens its listeners, from its own configure callback, while other plugins are still in their stages" | BGP creates its reactor in its configure callback, and opens its listeners at its first activation, when no plugin is in a stage any more |
| `docs/architecture/api/process-protocol.md`, 5-Stage Startup Protocol | "`defer-routing-activate` requires a distance key" | `defer-routing-activate` requires a distance key, except from a plugin compiled into Ze. Such a plugin then acts before every routing protocol at a boot, and when the reload that started it is accepted |
| `docs/architecture/api/process-protocol.md`, 5-Stage Startup Protocol | "A live plugin that answers with an error refuses the boot. One that gives no answer within 600 seconds, the longest budget a plugin may declare, refuses it too" | The same for a plugin with a distance key. One without a key gets 10 seconds. An error or no answer then refuses the boot only when the config requires the plugin. One that only an optional dependency loaded is left out, and `doctor-plugin-stopped` reports it |
| `docs/architecture/api/process-protocol.md`, 5-Stage Startup Protocol | "In a reload, a plugin that ended refuses the reload too, whatever its policy." | In a reload, a plugin with a distance key that ended refuses the reload too, whatever its policy. One without a key activates when the reload is accepted. When it ended before that, the reload stays accepted, a warning names the plugin, and `ze doctor` lists it |
| `docs/architecture/plugin/plugin-system.md`, Dependencies | BGP "starts after a selected firewall plugin because its Configure publishes the GTSM filter before it opens the listeners" | BGP activates after a selected firewall plugin, because its activation publishes the GTSM filter before it opens the listeners |
| `docs/architecture/fib/README.md`, One stale sweep for each network instance | With nothing from BGP, the stale routes go "At the later of `sweep-delay` after the writer started and the answer to its opening request" | They go at that time, and not before the writer got its `post-startup`. The other rows of the table get the same limit |

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Wiring** -- the three `.ci` files, red for the reasons in `## Task`
2. **Phase: reasons of a `bye`** -- the three readers first, then `undone`
3. **Phase: writers** -- the hook, `post-startup` at the acceptance, the sweep after it, and what an undone writer removes and puts back. A-6 is proved first, for both planes
4. **Phase: `connected` and `kernel`** -- the activation without a distance key, at the head of the boot pass and at the acceptance of a reload
5. **Phase: BGP** -- the filter and the listeners in the first activation
6. **Phase: OSPF** -- the saved state
7. **Phase: pages** -- the searches of `### Public Pages`

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: the package tests and the lint of each directory of `## Subsystems changed`, `./le test functional reload`, and the BGP suites that `./le repo changed scope print both` names
- [ ] `TestVPPUndoneWriterDeployment` run on a real VPP: the image from `./le build vpp deployment`, then the test through `./le job run`, as `docs/architecture/testing/interop.md` says
- [ ] Every A-N confirmed or broken
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
