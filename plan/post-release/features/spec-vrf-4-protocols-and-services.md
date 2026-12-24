# Spec: vrf-4-protocols-and-services -- Routing protocols, static routes and services inside a network instance

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 4 runs routing protocols, static routes and the services of the router inside named instances, after Phase 3 made the devices, the tables and `vrfnet`. |
| RFC gaps | - |
| Depends | spec-vrf-3-linux-instances.md, `plan/release/fixes/spec-env-cli-layering-and-system-log.md` (child 4b: the variables made from a configuration path, and their form for a list entry; child 4c: the syslog hosts under `system { log }`) |
| Phase | 4 |
| Handoff | - |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 4 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. After Phase 3 a network instance (VRF) has a Linux device, a routing table, interfaces and connected routes. Nothing of Ze runs in it: no static route, no protocol, no service. This phase puts them there:

- **Static routes** in an instance, in its own table.
- **BGP, OSPF and IS-IS** in an instance, one engine for each instance that has the block.
- **Services that listen** (SSH, web, APIs and the other users of the shared `listener` grouping) in an instance. The companion spec `plan/post-release/features/spec-vrf-management-listeners.md` has their acceptance criteria.
- **Connections that the router opens** (RADIUS, TACACS+, NTP, syslog, DNS, RPKI, BMP) from an instance.
- **BFD** sessions that follow the instance of the protocol that asks for them.
- **Commands** in the form `<verb> network instance <name> <command>`, whatever the verb of the command is: `show`, `clear`, `request`, `monitor`, `update`, `create` or `delete` (P-15).
- **The table** of `inject-wire-route` and `route-metrics`. Thomas agreed on 2026-12-22: choice C-2 of `spec-vrf-2-route-tables.md`.
- **The readers that Phase 3 leaves on the default instance:** `show rib rpf`, the `show route` commands with the support bundle and the web route page, the route lookup, `show mtu`, and the DDoS check for local addresses.
- **The data plane check of a feature inside a list entry**, moved here from Phase 1: the refusal at commit and at start, with the full path of the block. The outline also asked for a start that leaves out only that feature. The ruling of 2026-11-29 refuses that (`### Correction of the umbrella`).

This spec is the design of the whole phase. It proposes eight child specs: 4a to 4d, 4e-1, 4e-2, 4f and 4g (`## Implementation Steps`). No child file exists yet.

Words used here: an **instance** is one entry of `network { instance <name> }`. The **default instance** is the router without it. An **engine** is one running copy of a protocol. An **engine set** is the engine of one instance with the plugins that serve it, for example the BGP reactor and the BGP RIB.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - the rulings on instances and the phases
  → Decision: shared components have one copy that knows the instances; only `bgp`, `ospf` and `isis` have a separate instance for each VRF, with plugin names that hold no colon (owner choice, 2026-12-21).
  → Constraint: tables are 1000 to 1999, a miss never falls back to the main table, no network namespace.
- [ ] `plan/post-release/features/spec-vrf-management-listeners.md` - services that listen
  → Decision: `leaf network-instance` in the shared `listener` grouping, default `default` (owner choice, 2026-12-21).
- [ ] `docs/architecture/cli/command-namespacing.md` - instance-first commands
  → Decision: `show network instance <name> <object>`, and the family stays a trailing filter.
- [ ] `docs/architecture/config/yang-config-design.md` - where a setting lives, YANG reuse, source addresses, lockout
  → Decision: a feature adds its block to another module's tree with `augment`; the same YANG in two places is a grouping with `import`.
  → Decision: each server that Ze contacts states its source address, or `auto` (2026-12-22).
- [ ] `docs/architecture/config/environment.md` - the order of the layers
  → Decision: command-line option, then environment variable, then configuration; an override is logged as information, never as a warning (2026-12-24).
- [ ] `docs/architecture/core-design.md`, `docs/architecture/hub-architecture.md` - what holds the start, and the apply order
  → Decision: static routes, BGP, OSPF and IS-IS hold the start. Interfaces apply first, then SSH, then the protocols by `rib distance`, one second apart.
- [ ] `docs/architecture/plugin/plugin-system.md` - registration, configuration delivery, dependencies
  → Constraint: `ConfigRoots` loads a plugin, `ConfigReads` never does. An external plugin differs from a compiled-in one only for a reason of its transport.
- [ ] `docs/architecture/bfd.md` - one loop for each instance, and the loop that opens again
- [ ] `docs/architecture/static-routes.md` - tables and the Loc-RIB
- [ ] `docs/architecture/bgp/README.md`, `docs/architecture/ospf/README.md`, `docs/architecture/ospf/ospf-ext-12-multi-instance.md`, `docs/architecture/isis/README.md`
  → Constraint: OSPF opaque consumers and redistribution bind to the base engine only.

### RFC Summaries (Scope: protocol)
- [ ] N/A for this parent - the wire format of no protocol changes. Child 4e-2, 4f and 4g list the summaries they touch.

**Key insights:** (minimal context to resume after compaction)
- The Loc-RIB, the system RIB, the FIB and the forked route RPCs already carry a table. The protocols, the static plugin, the command dispatcher and the redistribution do not carry an instance.
- BGP is the large part. The coordinator holds one BGP reactor, and the BGP plugins hold process-wide state.
- `vrfnet`, and the `Device` field of the shared dialer and listener, exist. No shipped caller of them sets a named instance.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` - `network { instance <name> { table; interface } }`; module prefix `network-instance`. Its text invites other modules to augment `/network/instance`.
- [ ] `internal/plugins/networkinstance/register.go`, `dataplane.go` - `network/instance` holds the start (`BootHoldRoots`), so nothing under it is left out at a start.
- [ ] `internal/component/config/plugin_verify.go` (`ExtractConfigSubtree`) - walks plain keys. A plugin can receive `network` or `network/instance`, and not one block of each entry.
- [ ] `internal/component/plugin/registry/registry.go`, `config_need.go` (`AddConfigNeed`, `ConfigNeed`, `AnyEntry`) - a need can cross a list and load its provider. `AddConfigNeed` refuses an owner that is not registered yet.
- [ ] `internal/plugins/routingtable/register.go` - the precedent: a `static` block in `routing { table <name> }` loads the static plugin through such a need.
- [ ] `internal/component/plugin/coordinator.go` (`AttachReactor`) - refuses a second BGP reactor: "reactor already attached". The coordinator methods address a peer by its IP address alone.
- [ ] `internal/component/plugin/server/command_registry.go` (`commandNameRefusal`) - refuses a command name that another process holds.
- [ ] `internal/component/bgp/plugin/register.go` (`runBGPEngine`) - one run makes one reactor from the top-level `bgp` block, and sets the process-wide reload hook `registry.SetPeerDeclarationsChanged`.
- [ ] `internal/component/bgp/reactor/reactor.go` (`newListenerFactory`, `startListenerForAddressPort`), `session.go`, `peer.go` - sockets name no device. `newListenerFactory` builds a listener without the `Device` field when a peer has MD5 or GTSM.
- [ ] `internal/component/bgp/plugins/rib/rib.go`, `rib_mrt.go` - `activeManager`, the RIB dump callback, the FlowSpec lookups and the route injector are process-wide; the RIB selects from the main table's Loc-RIB.
- [ ] `internal/plugins/ospf/multi_instance.go`, `register.go`, `spf_wiring.go` - several engines for RFC 6549 instance IDs in one process; the routes go to the main table; `routeInstallPtr` is process-wide.
- [ ] `internal/plugins/isis/register.go`, `spf_wiring.go` - one engine; the same process-wide pointers; the main table.
- [ ] `internal/plugins/static/yang/ze-static-conf.yang`, `inject.go` (`emitRouteChangeID`) - the grouping `static-routes` already serves two places; a route outside the main table reaches neither the Loc-RIB nor redistribution.
- [ ] `internal/plugins/redistribute/redistribute.go`, `internal/core/redistevents/events.go` (`RouteChangeEntry`) - the event has a `Table`, and the orchestrator selects a consumer by name only.
- [ ] `internal/component/bfd/yang/ze-bfd-conf.yang`, `reopen.go` - sessions carry `vrf`; a loop opens again when the device is made again.
- [ ] `internal/component/plugin/server/dispatch_route_metrics.go` (`opRouteMetrics`, `checkMetricsTables`) - reads the main table's Loc-RIB, and refuses a proposed route of another table. The proposed routes already carry `table-id`; the request itself does not.
- [ ] `pkg/plugin/rpc/types.go` (`InjectWireRouteInput`, `RouteMetricsInput`, `ExecuteCommandInput`, `DeclareRegistrationInput`) - no table on the first two, no instance on the last two.
- [ ] `internal/component/sysrib/show_rib_children.go` (`showRIBRPF`) - one resolver for each table exists; the command reads the main one.
- [ ] `internal/component/iface/dispatch.go` (`RouteLookup`, `AddressIsLocal`, `ListKernelRoutes`) - take no table.
- [ ] `cmd/ze/hub/listener_migrate.go` (`serviceChange`, `listenerDiff`) - compares listeners by address alone.
- [ ] `internal/core/network/network.go` (`RealDialer`, `RealListenerFactory`), `internal/core/vrfnet/vrfnet.go` (`Listen`, `Dial`) - can bind to the device of an instance.
- [ ] Clients: `internal/component/radius/client.go` (one UDP socket for each source address, shared by the servers that state it), `internal/component/tacacs/client.go`, `internal/plugins/ntp/query.go`, `lookup.go`, `doctor.go`, `internal/core/slogutil/syslog.go`, `internal/component/resolve/dns/resolver.go`, `internal/plugins/dnsresolver/forward.go`, `internal/component/bgp/plugins/rpki/rtr_session.go`, `internal/component/bgp/plugins/bmp/sender.go`, `internal/component/resolve/irr/client.go` - none names an instance.
- [ ] `internal/component/config/dataplane_verdict.go` (`presentPathSet`), `tree.go` (`CollectContainerPaths`) - a list is one path, and its entries are not walked.
- [ ] `internal/component/config/dataplane_start_exclude.go` (`leavesOutBootHolder`, `pathUnderRoot`) - an exclusion under a root that holds the start refuses the start, with the message of the commit.

**Behavior to preserve:**
- A configuration with no `network` block: the same sockets, routes, command names and output, except the BFD word of choice C-3 and the metrics label.
- Bare commands answer for the default instance.
- `CollectContainerPaths` stays as it is. A block inside an instance never loads a plugin through it.
- The refusals of VRRP, DHCP, LDP, RSVP-TE and IPsec on an interface of an instance (Phase 3).

**Behavior to change:**
- What `## Task` lists. `docs/guide/network-instances.md` ("What runs in the default instance only") loses the entries that move.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| A need that crosses a list | `internal/component/plugin/registry/config_need.go`, `ConfigNeed`, `AnyEntry` | Loads a provider when any list entry holds a block | Reused: `network instance * bgp` loads BGP, and an instance without it loads nothing |
| Configuration sections | `internal/component/config/plugin_verify.go`, `ExtractConfigSubtree` | Delivers a subtree named by plain keys | Extends: a path may cross a list with `*`, so a protocol receives its own block of each entry |
| Static routes in two places | `internal/plugins/static/yang/ze-static-conf.yang`, grouping `static-routes` | Serves `static { table default }` and `routing { table <name> { static } }` | Reused for the third place, with the same direct form as the second. The case `local` of a named table is not part of it |
| One Loc-RIB for each table | `internal/core/rib/locrib/table_set.go`, `TableSet.Table` | Holds the routes of each table | Reused by each protocol and by static |
| Route RPCs with a table | `internal/core/rib/routeinstall/sink.go`, `NewForTable` | A forked plugin installs in a named table; only `connected` uses it | Reused by forked OSPF, IS-IS, BGP RIB and static |
| Socket bind to an instance | `internal/core/vrfnet`; `internal/core/network/network.go`, `Device` | Binds with `SO_BINDTODEVICE` | Reused by BGP, the services and the clients |
| Loop that opens again | `internal/component/bfd/reopen.go`, `startReopener` | Replaces a BFD loop when the VRF device returns with another index | Extends: the part that follows the device moves to `vrfnet`, and BGP, the services and the long-lived clients use it |
| Interfaces in the wrong instance | `internal/core/networkinstance/interface_use.go`, `InterfaceUse.InInstance` | Refuses, at commit, an interface outside the instance of the feature | Reused: each block registers its interfaces |
| Several OSPF engines | `internal/plugins/ospf/multi_instance.go`, `instanceManager` | One engine for each RFC 6549 instance ID | Kept inside each engine set. The instance ID is a number on the wire, and is not a VRF |
| BGP reactor owner | `internal/component/plugin/coordinator.go`, `Coordinator` | Holds one BGP reactor | Extends: one coordinator scope for each instance |
| Command registry | `internal/component/plugin/server/command_registry.go`, `CommandRegistry` | One owner for each command name | Extends: the owner is found by instance and name |
| One engine run for each plugin | `internal/component/bgp/plugin/register.go`, `runBGPEngine` | Makes one reactor from the top-level `bgp` block | Extends: one run for each instance that has the block (K-4) |
| Process-wide holders of one engine | `internal/component/bgp/plugins/rib/rib_mrt.go`, `activeManager`; `pkg/plugin/rpc/bridge.go`, `RegisterRouteInjector`; `internal/component/plugin/registry/filter_insertion_change.go`, `SetPeerDeclarationsChanged`; `internal/plugins/ospf/register.go` and `internal/plugins/isis/register.go`, `routeInstallPtr` | Each holds the one engine of the process | Extends: each is found by its instance (K-6) |
| Authorization of a command | `internal/component/plugin/server/command.go`, `IsAuthorized` | Judges the command line against the profile of the user | Extends: the instance form is judged as the bare command, and by its full line (K-8, AC-13) |
| Consumers of redistribution | `internal/component/config/redistribute/consumer.go`, `RegisterConsumer`, `ReregisterConsumer`; `consumer_factory.go`, `RegisterConsumerFactory`; `internal/plugins/redistribute/register.go`, `constructFactoryConsumers`, `publishFactoryConsumers` | Hold one consumer for each destination name, and build the BGP one from a factory | Extends: the key is the table and the name (K-9 (1)) |
| Origin AS of a local route | `internal/core/rib/policy/rpki.go`, `SetLocalOriginAS`, `LocalOriginAS` | Holds one AS for the process, which the origin validation of a redistribution filter reads | Extends: one AS for each table that has a BGP (K-9 (3)) |
| Order of the operations of a commit | `internal/component/config/transaction/solver.go`, `placeZone3Nodes`, `routingOwnerGroups`; `executor.go`, `Execute`; `orchestrator_budget.go`, `RoutingStaggerAllowance` | Puts interfaces before SSH and SSH before the protocols. Sorts these by distance and owner name, and waits one second between two owners | Extends: the wait is between two steps, and a step is one protocol at one distance (K-13). The place of the interfaces and of SSH does not change (K-10) |
| Order of the protocols at a start | `internal/component/plugin/server/routing_activate.go`, `resolveRoutingDistancesForProcesses`, `activateRoutingProcesses`; `docs/architecture/hub-architecture.md`, "Design decisions" | Activates the protocols by distance, one second apart | Extends: the same step as in a commit (K-13) |
| Disturbed addresses | `internal/component/config/transaction/operation.go`, `DisturbedAddresses`; `depgraph.go`, `resourceIdentity`; `internal/component/plugin/server/reload_tx.go`, `operationPlannerFromTrees`; `internal/component/bgp/plugin/operation.go`, `decomposeBGPOperations`; `internal/component/iface/instance_operation.go`, `addAddressOperation`, `removeAddressOperation` | Stops the BGP peers bound to an address that a commit takes away, and starts them when it is back. An address in a named instance declares nothing | Extends: an address is named by its instance and its IP (K-19) |
| Addresses of the default instance | `internal/core/network/connected.go`, `InterfacePrefixes`; `internal/core/vrfnet`, `LinksInside`; `docs/architecture/iface/management.md`, "A host address is an address of the default network instance" | Leave out the addresses of the members of an instance | Extends: the reader names its instance, and gets the addresses of that one (K-20) |
| GTSM publisher and rules | `internal/component/bgp/reactor/gtsm_publisher.go`, `takeOverGTSMPublications`; `internal/component/gtsm/gtsm.go`, `FilterTables` | One reactor publishes the GTSM peers of the process. The rules and their names come from the address, the port and the interface of a peer | Extends: one publisher with a part for each BGP set, rules that judge one instance, and the instance in the name (K-16) |
| Restart marker | `internal/component/config/storage/restart_marker.go`, `PrepareRestartMarker`, `ConsumeRestartMarker`; `restart_record.go` | Keeps one record beside the database, which one start can use once | Extends: the record has a part for each BGP set (K-17) |
| Forwarding state over a restart | `internal/component/plugin/registry/registry.go`, `ForwardingStatePreserved` | Gives one answer for the process | Extends: the answer for an instance also needs its VRF device (K-17 (4)) |
| Start from an earlier configuration | `cmd/ze/hub/rescue.go`, `newRescueRequest` | Decides whether a refused start runs the last configuration that ran | Reused with no change (K-14) |
| Declaration of a plugin | `internal/component/plugin/registry/registry.go`, `Registration`; `pkg/plugin/rpc/types.go`, `DeclareRegistrationInput` | Say what a compiled-in and an external plugin does | Extends: one new statement, that the plugin runs once for each instance (K-15) |
| Participant names on the bus | `docs/architecture/api/architecture.md`, "Design decisions"; `internal/component/plugin/server/delivery_graph.go`, `singletonParticipantPath` | Name a participant by its configuration path | Extends: an engine set has the name of its path (K-18) |
| Plan of the `interface` root | `internal/component/iface/operation.go`, `decomposeIfaceOperations` | Compares two configurations, and plans `place-interfaces` when an instance or a member changes | Extends: it also plans that when the device of an instance is absent (K-10 (4)) |
| Redistribution | `internal/plugins/redistribute/redistribute.go`; `internal/core/redistevents` | Moves routes between protocols of the router | Extends: a route goes only to a consumer of its own table |
| Peer changes on a live router | `internal/component/bgp/reactor/reactor.go`, `ReconcilePeersWithJournal` | Adds and removes peers, and leaves the others up | Reused by the reactor of each instance |
| Listener move on reload | `cmd/ze/hub/listener_migrate.go`, `serviceChange` | Opens the added address, closes the removed one | Extends: the key is the instance and the address |
| Refusal of a feature on the wrong data plane | `internal/component/config/dataplane_verdict.go`, `backend_gate.go` | Judges paths that cross no list | Extends: judges each list entry and names it |
| Exclusion at start | `internal/component/config/dataplane_start_exclude.go`, `leavesOutBootHolder` | Leaves out a mismatched feature, except under a root that holds the start | Does not change: `network/instance` is such a root, so the start is refused (K-14) |
| Lockout check at commit | `internal/core/sourceaccess/commit_guard.go`, `CheckCommitLockout`; `internal/component/iface/instance_lockout.go` | Refuses a plain commit that would end the session that makes it | Extends: a service can listen in an instance (4b) |
| `route-metrics`, `inject-wire-route` | `internal/component/plugin/server/dispatch_route_metrics.go`, `dispatch_registry.go` | Serve the main table | Extends: the request names a table |
| One process for a plugin that filters | `internal/component/plugin/server/server.go`, `refuseAmbiguousRegistration`, `filterProcessIn`, `runningFilterProcessIn`; `internal/component/plugin/process/manager.go`, `ProcessServing`, `RunningProcessServing`, `BlocksServing` | Finds the process behind a filter by the name of the plugin. Refuses at Stage 1 a second endpoint of a plugin that declares filters or insertions | Extends: the process is found by instance and name, and the refusal stays inside one instance (K-5) |
| Capabilities of plugins | `internal/component/plugin/registration.go`, `CapabilityInjector` | Holds the capabilities of each OPEN message by code and peer selector. Refuses two owners of one code and selector | Extends: one part for each instance, with the rule of today inside each part (K-5) |
| Declarations of plugins | `internal/component/plugin/registration.go`, `PluginRegistry.Register`; `internal/component/plugin/server/startup.go`, `declarationOwner` | One owner for each command and family of the process | Extends: the copies of one plugin are one owner of what they all declare alike (`### Places that find a plugin by its name`) |
| Exclusive roles | `internal/component/plugin/server/server.go`, `advertisedClaims`; `startup_claims.go`, `UnheldRoles` | Holds the claims of the plugins for the daemon | Extends: a claim holds in the instance of the plugin that makes it |
| Plugins that are loaded | `internal/component/plugin/server/server.go`, `loadedPlugins`, `isPluginLoaded` | Starts a plugin once for the process | Extends: once for each instance, for a plugin with the statement of K-15 |
| Order in which plugins start and stop | `internal/component/plugin/server/startup.go`, `selectedPluginGraph`, `startupSelectedPhases`, `runPluginPhase`; `internal/component/plugin/registry`, `TopologicalGraphTiers` | Makes one graph with one node for each configured name, sorts it in tiers, and runs the five stages once for each node | Extends: a node is an instance and a name. Two copies with one name are one node today, and one of them would get no handshake (`### Places that find a plugin by its name`) |
| What a copy learns at its start | `pkg/plugin/rpc/declaration.go`, `DeclareRegistrationOutput`; `pkg/plugin/sdk/sdk_identity.go`, `InstanceName` | The Stage 1 answer has the configured name of the process, in `plugin-name` | Extends: it also has `network-instance` (K-4) |
| Streaming commands | `internal/component/plugin/server/handler.go`, `RegisterStreamingHandler` | Finds the handler of `monitor bgp` by a prefix of the line, in a registry of its own | Extends: the instance form works there too (K-7) |
| Report bus | `internal/core/report/report.go`, `warningKey`, `ClearSource` | Holds one entry for each source, code and subject. The subject of a BGP report is the address of the peer | Extends: the instance is a part of the key (`### Places that find a plugin by its name`) |
| Memory budget of the BGP buffers | `internal/component/bgp/reactor/session.go`, `initBufMuxBudget`, `updateBufMuxBudget` | Two pools of the process have one budget, and each reactor sets it from its own peers | Extends: one budget, with a part for each reactor (K-6) |
| Control-plane protection (CoPP) | `internal/plugins/copp/register_table_builder.go`, `buildCoppTablesFromTree`; `internal/component/config/bgp_neighbor_sources.go`, `BGPNeighborSources` | Accepts BGP from the configured neighbors and drops each other source. The neighbors come from the top-level `bgp` | Extends: the neighbors of each instance, judged in that instance (K-16 (5)) |
| Refusal of a redistribution rule | `internal/component/config/loader_redistribute.go`, `RefuseRedistributeRules`; `internal/component/config/redistribute/registry.go`, `RouteSource` | Refuses a source or a destination whose block is absent | Extends: judges the rule of an instance inside that instance, and refuses a source that has no route there (K-9 (4)) |
| Participants of a commit | `internal/component/config/transaction/topics.go`, `EventVerifyFor`, `EventApplyFor`; `orchestrator.go`, `checkOperationRootCoverage` | Find a participant by the name of its process | Extends: by the pair of instance and name (K-18) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin` | "a command that parses a config starts each declared external program in query mode" | agrees | The new Stage 1 statement (K-15) is part of the declaration that query mode reads |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/plugins/networkinstance` | "Because the protocols and services of Ze run in the default instance only." | departs | They run in each instance that has their block |
| `docs/architecture/static-routes.md` | Table selection and interface-only next hops | `internal/plugins/static` | "Routes in a non-default table are not redistributed into BGP: the emit path" | departs | Stays true for a `routing table`. A route of an instance goes to the consumers of that instance (K-9) |
| `docs/architecture/forked-route-install.md` | Scope | `internal/component/plugin` | "The metrics answer for the main table alone: a prospective entry that names" | departs | They answer for the table that the request names (AC-6) |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | `internal/component/plugin` | "current-table behavior. Metrics answer for the main table alone, so each" | departs | The same change (AC-6) |
| `docs/architecture/route-selection.md` | Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2) | `internal/component/bgp` | "a next hop up in the main route table alone. A forked RIB asks the engine through" | departs | Each BGP RIB looks a next hop up in the table of its instance (AC-6) |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "routes name no VRF, so their sessions run in the default instance, whose loops" | departs | The sessions follow the instance of the client (AC-18) |
| `docs/architecture/gtsm.md` | Entry point and data-plane registration | `internal/component/bgp` | "One reactor at a time publishes, because the kernel state belongs to the process." | departs | One publisher holds the peers of all reactors (K-16, AC-26) |
| `docs/architecture/gtsm.md` | Rules of a link-local peer | `internal/component/bgp` | "Ze has no such peer: BGP runs in the default network instance only, and a peer that names an interface of another one is refused." | departs | A BGP in `red` can have such a peer. Its rule matches the VRF device, as the sentence before it on the page asks. A-7 is the open part: two link-local peers with one address on two ports of `red` |
| `docs/architecture/gtsm.md` | Per-peer `RTAX_HOPLIMIT` host routes | `internal/component/bgp` | "Install, withdrawal and doctor find the GTSM routes of a peer the same way: by destination, in the main table, with the protocol `rtproto.GTSM`." | departs | The three still use one finder. It looks in the table of the instance of the peer, which is the main table for the default instance only (K-16 (3)) |
| `docs/architecture/gtsm.md` | Firewall table `ze_gtsm` and rule ordering | `internal/component/bgp` | "Static peer terms (and any `claimTerm` for a static peer inside a wider GTSM range) come first, followed by ranges ordered by `narrowestFirst`" | departs | The table has two parts: the rules of the named instances, then one accept for a packet from a VRF device, then the rules of the default instance. The order of the page holds inside each part (K-16 (2)) |
| `docs/architecture/gtsm.md` | What a stop leaves | `internal/component/bgp` | "A reload that removes `bgp` from a running daemon removes both." | departs | It removes the part of the set that lost its block, and the parts of the other instances stay (K-16 (1)) |
| `docs/architecture/gtsm.md` | Doctor checks and diagnostic codes | `internal/component/bgp` | "`ip -4 route flush table main proto 249; ip -6 route flush table main proto 249`" | departs | Each fix command names the table of the instance that the route is in (K-16 (3)) |
| `docs/architecture/gtsm.md` | Rules of a group with a local address | `internal/component/bgp` | "- **Names:** A port other than 179 comes first, after a hyphen: `dangerous-10-3-0-0-24-listen-1790`." | departs | The name of a rule of a named instance also has the instance. A rule of the default instance keeps its name (K-16 (4)) |
| `docs/architecture/gtsm.md` | Rules of a link-local peer | `internal/component/bgp` | "The doctor compares names, so it tells the two peers apart." | agrees | It compares names here too. Without the instance in the name, two peers with one address in two instances would have one name (K-16 (4)) |
| `docs/architecture/config/apply-ordering.md` | A change of the network instances | `internal/component/iface` | "When nothing moves, the plan is the one of a router" | departs | The plan also has `place-interfaces` and `configure-interfaces` when the device of an instance is absent, also when nothing moves (K-10 (4)) |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/iface` | "Apply interface changes first, then SSH access and" | agrees | A lost device is made again before the management hook moves SSH (K-10 (4), AC-31) |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/config` | "distinct routing owners. The first routing owner starts immediately. Each later" | departs | The second runs between two steps. A step is one protocol at one distance, and no engine set waits for another one inside it (K-13, AC-25). 4e-1 changes `Execute` |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/config` | "in Phase 5a and sort routing protocol groups in Phase 5b by ascending" | departs | The order is distance, then protocol, then owner. With distance and owner alone, two protocols at one distance could mix their sets, and one step would be cut in two (K-13) |
| `docs/architecture/config/apply-ordering.md` | A change of the network instances | `internal/component/iface` | "An address in a named instance is no address of the default one, so its two operations have" | departs | It is still no address of the default instance. Its operations declare it as an address of its own instance, because the BGP of that instance binds it (K-19, AC-32) |
| `docs/architecture/config/apply-ordering.md` | A change of the network instances | `internal/component/iface` | "from one named instance to another, or to another table" | departs | The page says that this disturbs none. It disturbs each address in the instance that it leaves (K-19, AC-32) |
| `docs/architecture/config/apply-ordering.md` | The binding context | `internal/component/config` | "unchanged. A VRF change is a disturbance of its own." | agrees | An address that goes to another instance stops the sessions of the instance that it leaves (K-19). A listener whose `network-instance` changes is closed and opened (P-4) |
| `docs/architecture/config/apply-ordering.md` | What is not built | `internal/component/config` | "**Phase 2 reaches a binder that decomposes.** BGP is the only one. What it does" | agrees | The same in an instance: the BGP sets are stopped and started. A service listener and a BFD loop get what they get in the default instance (K-19 (5)) |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/config` | "changed. The core never reads the `bgp` root, and `bgp` never reads the" | agrees | The core compares two values, the instance and the address, and reads no block of a protocol (K-19) |
| `docs/architecture/config/transaction-protocol.md` | Zone 2 to Zone 3 management hook and Phase 5b routing stagger | `internal/component/config` | "`OperationExecutor.Execute` spaces distinct routing owners by" | departs | It spaces the steps (K-13) |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/config` | "grouped by owner in ascending `(RoutingPriority, ownerName)` order. A non-routing" | departs | Distance, then protocol, then owner (K-13) |
| `docs/architecture/config/transaction-protocol.md` | Estimate Lifecycle | `internal/component/config` | "`RoutingStaggerAllowance` (`computeApplyDeadline`), which adds `(routingOwners - 1) * routingStagger`" | departs | It counts the steps, so the time limit of a commit has one second for each wait that there is (K-13) |
| `docs/architecture/config/transaction-protocol.md` | Derived edges: produces and consumes | `internal/component/config` | "name, a peer by its name, an address by its IP. The prefix length is no part of" | departs | An address and a peer are each named by the instance and that value. For the default instance the name stays as it is (K-19 (1)) |
| `docs/architecture/hub-architecture.md` | Current implementation | `cmd/ze/hub` | "key and sends `routing-activate` in ascending `(distance, name)` order with" | departs | Distance, then protocol, then name, and one second between two steps (K-13) |
| `docs/architecture/plugin/plugin-system.md` | Boot stage partitioning and routing activation | `internal/component/plugin` | "(`OnRoutingActivate`) in ascending `(distance, name)` order with a one-second" | departs | The same change (K-13) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`rib distance` order with a one-second start-to-start stagger. Once initial" | departs | The second runs between two steps, and not between two sets of one step (K-13) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "second endpoint running the same plugin, when the plugin declares filters or" | departs | The refusal holds inside one instance. The copy for another instance is no second endpoint: a filter is looked up in the instance of its peer, so it is always clear which copy judges the route (K-5, AC-34) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "two candidate owners claiming the same code and selector are refused before" | departs | The refusal holds inside one instance. The capabilities of two instances are held apart, because both can have a peer with one address (K-5, AC-34) |
| `docs/architecture/plugin/plugin-system.md` | Exclusive role claims | `internal/component/plugin` | "A claim is daemon-wide and delivery is per-peer, so the engine retracts a claim" | departs | A claim holds in the instance of the plugin that makes it. The engine still retracts it for an event that no claimant gets (`### Places that find a plugin by its name`) |
| `docs/architecture/plugin/plugin-system.md` | External reference projection and failure attribution | `internal/component/plugin` | "the plugin is asked about its own root alone" | departs | A plugin with the statement of K-15 is also asked about its own block of each instance, one request for each. It still gets no block of another feature (K-19 (3)) |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/config` | "carries its own root alone." | departs | The message carries the own root, or the own block of one instance with the name of that instance (K-19 (3)) |
| `docs/architecture/config/apply-ordering.md` | A decomposer that plans from further roots | `internal/component/config` | "message carries the plugin's own root. The `sysctl` and `interface` decomposers" | departs | The same change (K-19 (3)). The further roots stay as they are, and an external plugin still cannot name one |
| `docs/architecture/irr-owner.md` | Who may touch which key | `internal/component/resolve` | "`meta/irr-interest/bgp-filter-irr` alone (`RegisterPluginKeyInstance`)" | departs | The copy of a named instance writes a record of its own, and the owner reads all of them. With one record, the last copy that writes would drop the lists that the others need |
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | `internal/component/bgp` | "**The read covers the default network instance.** `network.InterfacePrefixes`" | departs | It covers the instance of the reactor that reads (K-20) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` | "returns the main table of that set. Every producer in the tree installs in the" | departs | A protocol or a static route of an instance installs in the table of the instance (K-9) |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "another by number. A network instance's table has a number and no name, so its" | departs | The rows of `show rib` write the instance name in `table`, as `show rib connected` does (Example 4) |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "takes the longest match of each table. Redistribution carries the prefixes of" | departs | The page goes on: the default instance only. `connected` also emits the prefixes of each instance, with its table (K-9 (2)) |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "placements answer alike. `show rib rpf` reads the main table. Every row writes" | departs | The bare command does. The instance form reads the table of the instance (AC-7) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` | "peers' addresses belong to the main table." | agrees | LDP stays in the default instance (P-1) |
| `docs/architecture/config/syntax.md` | network (network instances) | `internal/component/config` | "the missing option, `CONFIG_NET_VRF`. Any other key inside an instance (`bgp`, `ospf`, `isis`," | departs | An instance also accepts `static`, `bgp`, `ospf`, `isis` and `redistribute`. The other keys stay unknown |
| `docs/architecture/config/yang-config-design.md` | Service source access lists | `internal/component/config` | "named network instance, because the management services answer in the default" | departs | A service can answer in an instance. A move of the interface still needs `commit confirmed` (AC-15) |
| `docs/architecture/web-interface.md` | TLS | `cmd/ze/hub` | "An address of a named instance is left out, because the listener is not reached there" | departs | True for a listener of the default instance. The certificate of a wildcard listener in an instance names the addresses of that instance (K-20, AC-33) |
| `docs/architecture/iface/management.md` | A host address is an address of the default network instance | `internal/component/iface` | "A feature that chooses or checks an address of its own does it for the default network" | departs | It does it for the instance that it runs in (K-20) |
| `docs/features/interfaces.md` | Capability Table | `internal/component/iface` | "Protocols, static routes and services run in the default instance only." | departs | BGP, OSPF, IS-IS, static routes and the services with the leaf run in an instance |
| `docs/architecture/forked-route-install.md` | A sink per installer, not a remote Loc-RIB | `internal/component/plugin` | "table of a network instance for a sink of `routeinstall.NewForTable`. The connected" | agrees | An engine and a static route of an instance use such a sink, as `connected` does |
| `docs/features/dns-resolver.md` | Where the router's servers come from | `internal/component/resolve` | "A server learned in a named network instance is not one of the router's servers. The router" | agrees | 4c gives an instance to a server that the operator writes. A learned server of an instance stays left out |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | `internal/component/config` | "At startup BGP can use an unexpired permission once, after the owner durably" | agrees | A start consumes the record once, for all sets, and gives each set its part once (K-17 (1)) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of the yang we pre-compiled" | agrees | The new modules go through the same cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Git gets the YANG source of the new blocks, and no generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature X" | agrees | The BFD module adds its leaves to the peers of an instance too, and a build without BFD has none |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | The augment for an instance has the same gate |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Standardize all BFD clients on the BGP form" | agrees | Example 2 uses that form, and no instance is named at the client |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "offers adoption when it opens" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by identity (account and origin)." | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Adopting requires the `config set` permission" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs are verb first" | agrees | No session verb changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The allow and deny source lists of a service are checked by the service itself" | agrees | A service in an instance checks its lists the same way, on its own socket |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | WireGuard is not part of this phase |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is Ze's one named list of addresses and prefixes" | agrees | The blocks of an instance use the global groups by name |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "may stand alone in any address list and means nobody" | agrees | The lists of a service keep the word and its meaning in an instance |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is accepted and blocks nobody: writing `none` is explicit" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references by `@name` lives under `policy`" | agrees | `policy` stays global. An instance has no `policy` block |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each source of its members by the form of its entries" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a defined empty group alongside other members." | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A nonempty group with no address of the table’s family is refused" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | A service in an instance uses the same match |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Equal-length matches on both service lists deny access." | agrees | A service in an instance uses the same match |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | AC-15 applies it to a service and an interface that move into an instance |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `policy` is not touched, and a block of an instance gets the same protection (K-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is not part of this phase |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group has at most one membership source" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | The download of a group stays in the default instance |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The two 2026-12-18 rows above are superseded" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`, referenced as" | agrees | The row is superseded, and no group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "factor it into a reusable grouping or typedef and reach it through YANG import" | agrees | Each protocol exports a grouping, and the instance uses it. A-5 is the part not proven yet |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "for IS-IS and OSPF key references" | agrees | The blocks of an instance come from the same grouping, with `key-chain` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every service that contacts a configured server states the source address of its packets" | agrees | Example 3 states it on each entry |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The source address of the row above is set on each server, not once for the service" | agrees | The instance is set on each server too, beside the address |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Ze has no built-in server." | agrees | No server is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is not part of this phase |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Completion lists the well-known public DNS servers" | agrees | The completion of servers does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "On a service that binds its own listeners" | agrees | 4c reads the listener of the same instance as the server entry |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "The token-position rule for operational commands stays unchanged." | agrees | The command after the instance name is the bare command, word for word |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | Both stay at the top level, and an instance refuses them (C-1) |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/sysrib` | "The RIB code the reactor code are based on the same commit compile" | agrees | Each set has the reactor and the RIB of one build. The set of families is the same in both |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start interfaces first, then configured SSH independently of BGP" | agrees | K-13 and AC-25 keep it at a start with SSH in an instance. In a commit, 4a makes a lost device in the addressing part of the plan, before SSH moves (K-10 (4), AC-31) |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | K-13 |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH in an instance waits for its device only |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | One second between two steps, and none between the sets of one protocol at one distance (K-13, P-10) |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Measure one second between the beginnings of successive protocol applies." | agrees | The sets of one protocol and distance are one apply (P-10). The same row orders a live commit too: interfaces, then SSH, then the protocols. K-10 (4) and AC-31 keep that when the commit makes a lost device again |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "when any eBGP peer is configured, and by `rib distance ibgp`" | agrees | Each set reads its own peers (P-10) |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/tacacs` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | A server whose device is absent counts as one that does not answer (4c) |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/resolve` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Names go through the resolver of Ze, in the default instance |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/resolve` | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | The CLI does not change |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/resolve` | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | The CLI does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "modifies an existing config line (such as inserting automatic members into a" | agrees | The view is the same for a list inside an instance |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Everything on the bus is a participant named by its configuration path." | agrees | K-18 |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "replaces the destinations its messages have by registration" | agrees | The rule holds for the participant of an engine set |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "limits who may address a participant. Absent means everybody" | agrees | It holds inside the event scope of one set (K-5) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "exist on every participant: absent means everything declared, empty means nothing" | agrees | The rule holds for the participant of an engine set |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "compile into one filter per participant" | agrees | One filter for each engine set |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "The bus does not arbitrate between participants" | agrees | The scope of a set separates messages, and gives nobody a priority |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "One display shows every registered default beside what the operator wrote" | agrees | The display lists the participants of the instances too |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Keep allowing plaintext gNMI on loopback" | agrees | The instance does not change which listeners need TLS |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The same in an instance |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No peer of an instance gets such a setting |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "goes to a destination peer on the direct rail" | agrees | The rail runs inside one set |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "The dissemination role graph is compiled once per input generation" | agrees | One graph for each set, compiled once for each generation |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "commits its recorded changes (delta against its starting configuration)" | agrees | The commit of API sessions does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge of the tree is a screen display only." | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is the line that opens a context" | agrees | The view does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | It holds for the entries of an instance, and an inactive block starts nothing |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "refuses a config name the folder's store holds as a stored config" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The password of a configured peer is always bound to the peer's own address" | agrees | The key is bound on the listener of the instance, so two instances can have two keys for one address (A-2) |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | The check runs inside each instance. That a peer and a group of two instances do not overlap is a reading of agents (K-5) |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Every registered environment setting automatically exposes a matching command-line option" | agrees | AC-16 tests the option and the variable. The order in this row is superseded |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Configuration settings remain in their own configuration blocks" | agrees | `network-instance` stays in the entry it belongs to, and the variable made from the path of the list sets it. `spec-env-cli-layering-and-system-log.md` builds that variable (C-4) |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "precedence is strictly (1) command-line option, (2) environment variable, (3) configuration" | agrees | AC-16. `ze.web.listen` wins for the address and the port, which are all that its value holds (C-4) |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "selects which configuration file Ze uses by default" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Ze writes logs to a bounded in-memory buffer accessible from the CLI" | agrees | AC-17 uses that buffer, which `spec-env-cli-layering-and-system-log.md` builds under `system { log { buffer } }` |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "organized by output type (`stderr`, `stdout`, `kmsg`, `syslog`), with per-subsystem overrides" | agrees | 4c lands after the move to `system { log }`, and puts nothing under `environment`. Example 3 has the new form |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "supports multiple syslog hosts (each with its own address or hostname and `source-address`)" | agrees | Each `host` entry has its own `network-instance`, beside its `source-address` (Example 3) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The pipe wins: a command path names the subject and stops" | agrees | The instance is the first part of the subject, by the owner choice of 2026-12-21. Nothing is added after the command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A pipe operation works on the answer of the command before it." | agrees | The pipes work on the answer of the engine set |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "reserve storage for its restart marker before it is needed" | agrees | The reserved record has room for each set that a router can have (K-17) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "a record holding scalar keys beside a nested list renders" | agrees | The renderers do not change. Example 4 shows both forms: a list with two rows in columns, and the one record of `rib rpf` as key-value rows |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | The later row of 2026-12-14 brings `show bgp peer` back, and the design uses it |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` command" | agrees | An interface moves between instances by commit |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Each operational subject owns one rich, logically nested data tree." | agrees | The instance form answers the same tree for one instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "are standard pipe commands across subjects" | agrees | They work after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "fits the terminal horizontally" | agrees | The renderers do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Identity-keyed maps no longer exist in" | agrees | The answers are lists of rows. `show bfd` names the instance in each row |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Carry both fields with distinct meanings on all five commands" | agrees | The peer rows keep the name and the address as two fields |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Uniform route payload shape and pipe lookup" | agrees | The rows keep the fourteen core keys. `table` gets the instance name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "keys declares one default selector" | agrees | The bare command keeps its declaration, and the instance form uses it |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "When the one word typed after a command names a view that command registers" | agrees | The rewrite runs on the command after the instance name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A word left over after a command's declared grammar" | agrees | It is refused after the instance form too |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "a word typed after the command is the value of that default key, judged by that key's type" | agrees | The same after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "the value is a registered BGP address-family name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | The former BFD word gets the refusal of any unknown word (C-3) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "whose name is the name of one of that command's child commands" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A configured object whose name is the word of a child command" | agrees | The instance name has its own position. 4a gives the same warning for the peers of an instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "is an IP form and only an IP form, as on other routers" | agrees | The same after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "is pre-processing: it narrows the command's own data" | agrees | The engine set of the instance narrows its own data |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The BGP peers are their own subject, `show bgp peer`" | agrees | Example 4 uses `show network instance red bgp peer` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "answers the peer rows themselves, a list, not the overview record" | agrees | Example 4 selects columns of these rows |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | The header is the one of the engine set |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "form: the session state name when the session is not established" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The new key is `network-instance` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "On `show bgp peer`, the default key is `name`." | agrees | The same after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "matching one remote IPv4 or IPv6 address" | agrees | The match runs in one instance, where an address is unique |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "selects peers in remote AS 65001" | agrees | The same after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "selects a configured name only. A remote address, list or address pattern belongs to `ip`" | agrees | The same after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A named commit holds announcements through its own action" | agrees | The commit belongs to the BGP set that the command names |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The leaf of the instance does not change `auth-mode` |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Login form + session cookie (matching the web UI)" | agrees | Login does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Login does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | The instance form is judged as the bare command (K-8) |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "is sent to the login page and returned to the page it asked for after login" | agrees | Login does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No leaf changes its name. The rule against aliases is followed for the BFD word |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | An instance does not make an address a loopback address, so the TLS rule holds |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | It answers on the listeners of the entry, in their instance |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore does not change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Hold affected BGP evaluations while the firewall switches the complete rules and sets." | agrees | 4e-2 holds the evaluations of each BGP set |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | One marker at the same place, which serves each set (K-17) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | AC-4 applies it inside an instance |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "by one verdict that is the same at each" | agrees | AC-4: the start gives the message of the commit |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Every data-plane selector names the plane it programs" | agrees | No selector is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The peers of an instance use the same grouping and chain |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | The same chain in each set |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`)" | agrees | The same chain in each set |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "use standard last-write-wins folding" | agrees | The same chain in each set |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | The same chain in each set |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | The same chain in each set |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Every automatic filter-chain member Ze inserts" | agrees | The query answers for the engine set that is asked |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Ze makes the device at a start, before it opens a listener. A listener whose device is lost later waits, and the others serve. A commit that cannot open its listener is refused, as the same row says for a reload (K-10, AC-10, AC-29) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "is superseded for the start: ze starts, that feature stays off" | agrees | The row of 2026-11-29 limits it to the additional services. A block of an instance is not one (K-14) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | K-14 and AC-4 apply it to the blocks of an instance |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Each plugin registers its own implied entry in" | agrees | Superseded on 2026-12-14. No such entry is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "ze keeps only the management plane running" | agrees | Superseded on 2026-12-14. No such mode is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Keep existing plugin failure handling." | agrees | AC-22 applies the policy of the plugin to the set of the instance |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "reaches the peers without the reactor lock" | agrees | Each reactor publishes its own peer list |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Each reactor has its own lock |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "is reported for the affected peers. Ze remains in service" | agrees | "Live changes" states it for a set |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "An accepted configuration commit retries every BGP neighbour" | agrees | Each reactor retries its own peers |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Table-0 MPLS ingress pushes flow through" | agrees | They stay in the main table, so segment routing is refused in an instance (P-11, AC-28) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | A profile judges the instance form as the bare command (K-8) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "A BGP prefix-list entry may name an address group" | agrees | Prefix lists are global and used by name |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | The comparison runs inside one set, because two instances never share a neighbor |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Ze never starts with a policy route" | agrees | Policy routes do not change here (C-5) |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/iface` | "runs inside the daemon only, for now" | agrees | IPsec is not part of this phase |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "Every engine operation names the message it carries or `none` with a reason" | agrees | No operation is added. Requests of today get new fields (`### Changed-Wire Census`) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Each set has its own queues with that rule |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "a plugin that only an optional dependency edge loads" | agrees | The need of an instance block is a written block, so it stays strict |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "mints one internal, non-wire boolean grant" | agrees | An ExaBGP script serves the default instance only |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/plugin` | "key that declares a value check completes its value from that declaration" | agrees | The completion runs on the command after the instance name |
| `docs/architecture/fleet-config.md` | Design decisions | `cmd/ze/hub` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | The listener keeps its socket when its instance and address stay |
| `docs/architecture/fleet-config.md` | Design decisions | `cmd/ze/hub` | "An authorized operator can commit the first or a later version of a declared device" | agrees | Fleet does not change |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "checks only the kernel capabilities it actually requires" | agrees | The three `ni-*` scenarios require the VRF capability, and no other scenario does |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/plugin` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/plugin` | "Every shipped optional feature is default-on and compile-out-able" | agrees | The block of a protocol leaves with its tag (A-6) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | The same in an instance |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Certificates do not depend on the instance |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "A certificate that cannot be presented never stops ze from starting." | agrees | The same in an instance |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | The same in an instance |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Phase 3 puts the connected routes of an instance in its table, and the RIB of the set loads the same source |
| `docs/architecture/fleet-alarms.md` | Design decisions | `cmd/ze/hub` | "After the configured offline grace period from declaration" | agrees | Fleet does not change |
| `docs/architecture/mcp/overview.md` | Design decisions | `cmd/ze/hub` | "MCP gives no access to a caller that did not log in." | agrees | The same in an instance |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Replace `firewall domain-group` with an address group" | agrees | The groups do not change |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Move the bounded change log for sourced address groups" | agrees | The groups do not change |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `cmd/ze/hub` | "An enabled image server names the interfaces it listens on" | agrees | The image server stays in the default instance, and Phase 3 refuses an interface of an instance there |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Not touched |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/resolve` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | The same row as in `resolve.md` |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/plugin` | "The automatic update is for Linux only." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "An install of Ze that is not a package lives under /usr/local" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The launcher runs the latest installed version" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "Old versions are kept: installing a version removes no other." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The version commands take the spelling the CLI grammar requires" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "There is no install.sh." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "Ze does not require root to run." | agrees | The bind to a device needs the network capabilities that Phase 3 already needs to make it |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "A first-release version directory holds ze alone" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Phase 3 owns the loading of the module `vrf` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "answers a route refresh the way ExaBGP does" | agrees | A migrated script serves the default instance |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | It follows K-15 as each plugin does, and declares no support |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "UPDATE delivery at Stage 5 `ready` using Ze's positional wire grammar" | agrees | The line gets no field, because a script serves the default instance |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp` | "The RIB owes no order between different prefixes it sends together" | agrees | The tests compare sets of routes, and no order |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Static policy groups hold values without per-entry expiry." | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "restrict each `dynamic` address group to at most one firewall table" | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | The firewall does not change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Each set keeps the record of its own peers |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | The role plugin acts the same in a set |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device by default" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only an explicit answer" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "no `request interface` mutation command" | agrees | An interface moves between instances by commit |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp` | "A peer filtered by IRR does not start until its list is downloaded." | agrees | It holds for a peer of an instance. The one IRR store serves all sets |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp` | "Lists refresh at the configured interval." | agrees | The one IRR store serves all sets |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | None is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "runs the first flip immediately, then coalesces bursts" | agrees | Each reactor does it for its own peers |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "is the candidate family toward the peer whose answer changed" | agrees | Each reactor does it for its own peers |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "A peer's link scope is published by the watch fan-out" | agrees | Each reactor has its own watch, which reads the addresses of its own instance (K-20) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged." | agrees | VPP refuses an instance in this phase, so no row on VPP is touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "through a systemd unit, or by starting the binary directly, as it does with the embedded runtime" | agrees | VPP is not touched |
| `standards/rfc/short/rfc5082.md` | Compliance Checklist | `internal/component/bgp` | "[RFC5082-3-2] [MUST] RFC 3682 [RFC3682] did not specify how to handle" | agrees | The host route that gives ICMP errors their TTL goes into the table of the instance of the peer (K-16, AC-26) |
| `standards/rfc/short/rfc5082.md` | Compliance Checklist | `internal/component/bgp` | "[RFC5082-3-4] [MUST NOT] + MUST NOT drop (as part of GTSM processing) packets classified as Trusted or Unknown. (§3)" | agrees | Each rule judges the packets of one instance only. A peer with GTSM in one instance drops nothing of the same address in the other, in both directions (K-16, AC-26 cases (b) and (c)) |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | `internal/component/bgp` | "[RFC4724-4.1-4] [MUST] To re-establish the session with its peer, the Restarting Speaker MUST" | agrees | Each set that the restart recorded sets the bit, also when several sets restart together (K-17, AC-27 case (b)). A set with `restart-time` 0 has no record, so it sends no Restart State bit. That is the open point of RFC4724-4.1-4 that `rfc4724.md` lists for the one BGP of today, and this design does not close it |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | `internal/component/bgp` | "[RFC4724-4.2-6] [MUST NOT] In re-establishing the session, the" | agrees | A set with no record does not set the bit, also when another set has one, and no set sets it at a start that follows no planned restart (K-17, AC-27 cases (a) and (d)) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a failure, when the VPP process is alive, forwarding continued" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test and the loss declaration use the same time" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Blackholing during the restart is accepted." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence of data" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no withdrawal" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A process on VPP's API socket whose pidfd does not resolve" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP, the one installed with Ze." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to VPP version 26" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's VPP, test images included" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "nFPM stays the tool that assembles the package" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The first release ships the Linux kernel data plane and carries no VPP" | agrees | The VPP half of each child waits for `spec-vrf.md` |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | FlowSpec is refused in an instance (C-1) |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp` | "is a same-session write that carries the stored sent receipt" | agrees | Each set has its own RIB and receipts |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The proposed alarm defaults apply together." | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Show a new alarm only if fresh samples qualify." | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "When a critical alarm becomes visible again after its cause clears" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Leave unstarted devices on their prior version" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Add the device Alarms tab" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Do not build the fleet interface in ze by default" | agrees | Fleet does not change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | The peers of an instance use the same containers |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "Preserve LLGR_STALE on every further advertisement of a route" | agrees | The same code runs in each set |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | The same code runs in each set |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/ospf` | "fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | A repair without labels works in the table of the route. One that pushes labels needs segment routing, which an instance refuses (P-11) |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/ospf` | "Fast-reroute metrics are split by layer" | agrees | The metrics of OSPF get the label of the instance (P-5) |
| `docs/architecture/cli/command-namespacing.md` | Facts | `internal/plugins/networkinstance` | "FRR 10.7.1 takes the AS number of the BGP of a VRF from the command that opens it, `router bgp` with the AS number and `vrf` with the name." | agrees | The block of an instance states its AS, and nothing comes from the top-level `bgp` |
| `docs/architecture/cli/command-namespacing.md` | Facts | `internal/plugins/networkinstance` | "In FRR 10.7.1 the BGP or the OSPF of a VRF uses the router ID stated for it, and without one the router ID that zebra has for that VRF. Zebra takes that one from the configuration of the VRF or from the addresses of the interfaces in it, and never from the default VRF." | agrees | No router ID comes from the default instance. OSPF derives it from the interfaces of its instance. BGP in Ze states it, as at the top level, where FRR derives it |
| `docs/architecture/cli/command-namespacing.md` | Facts | `internal/plugins/networkinstance` | "In the BGP of a VRF, FRR 10.7.1 refuses each IPv4 and IPv6 address family except unicast, multicast and EVPN, so it refuses VPN, labeled unicast and flowspec. It makes the state of BGP link-state for the default instance only." | agrees | Option (a) of C-1 refuses these families and the link-state export too. It also refuses multicast and EVPN |
| `docs/architecture/cli/command-namespacing.md` | Facts | `internal/plugins/networkinstance` | "FRR 10.7.1 writes the redistribution into BGP inside the BGP instance, and that instance then gets the routes of its own VRF." | agrees | Routes stay in their table (K-9). The place of the block is C-2, and option (c) is the FRR form |
| `docs/architecture/cli/command-namespacing.md` | Facts | `internal/plugins/networkinstance` | "BIRD 3.4.1 moves routes between two routing tables with a `pipe` protocol, which names two different tables of one type." | agrees | Named in C-2. Routes between instances belong to Phase 6 |
| `docs/architecture/cli/command-namespacing.md` | Facts | `internal/plugins/networkinstance` | "FRR 10.7.1 finds a route map by its name, and a prefix list by its address family and name, with no VRF in the lookup. BIRD 3.4.1 defines a named filter as a symbol of the configuration, with no VRF." | agrees | Filters and `policy` groups stay global, and each instance uses them by name |
| `docs/architecture/cli/command-namespacing.md` | Facts | `internal/plugins/networkinstance` | "BIRD 3.4.1 names the VRF of a protocol with the option `vrf` of that protocol." | agrees | C-3 says it beside option (a) |
| `docs/architecture/bfd.md` | Facts | `internal/component/bfd` | "FRR 10.7.1 names the VRF of a BFD session that the operator writes with the word `vrf` of its `peer` command." | agrees | C-3 says it beside option (a) |
| `docs/architecture/bfd.md` | Facts | `internal/component/bfd` | "FRR 10.7.1 has one list of BFD profiles for all VRFs, and finds a profile by its name." | agrees | Profiles stay in one global list (AC-18) |
| `docs/architecture/bfd.md` | Facts | `internal/component/bfd` | "The BFD session that a BGP peer asks for gets the VRF of its BGP: FRR 10.7.1 takes it from the BGP instance of the peer, and BIRD 3.4.1 from the BGP protocol." | agrees | The session follows the instance of its client (AC-18) |
| `docs/architecture/behavior/peer-lifecycle.md` | Facts | `internal/component/bgp` | "FRR 10.7.1 opens the BGP listen socket of a VRF bound to the VRF device, and sets the password of a peer on the listen socket of the BGP instance that has the peer" | agrees | Each BGP set has its own listener, bound to its device, with the keys of its own peers (A-2) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "A TCP MD5 key set in Linux v7.3 without an interface index matches a peer in any VRF, so a socket bound to a VRF device needs no other form of the option." | agrees | The key stays on the listener of its set. The bind of that listener to the device separates the instances (A-2) |
| `docs/architecture/iface/management.md` | Facts | `internal/component/iface` | "For a packet received on a member of a VRF, Linux v7.3 compares the input interface of a routing rule with the VRF device, not with the member. The netfilter prerouting hook sees the packet twice, first with the member and then with the VRF device, and the input hook sees the VRF device. For an IPv6 packet, the input hook of Linux v6.12 sees the VRF device too." | agrees | The GTSM rules of an instance match the VRF device in the input hook (K-16). The row was read in the source and not run, so `TestGTSMRulesJudgeOneInstance` runs it on a real kernel |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "is resolved by the VPP lifecycle rules: a live VPP that Ze cannot adopt is killed and restarted" | agrees | VPP is not touched. 4a adds only the table to the route events of PPPoE |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "retained owners are read back by exact identity over the new connection of the same pidfd-proven process" | agrees | VPP is not touched. 4a adds only the table to the route events of PPPoE |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process" | agrees | VPP is not touched. 4a adds only the table to the route events of PPPoE. The next row of that page supersedes this one |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "resolves on the VPP lifecycle's two recovery forms" | agrees | VPP is not touched. 4a adds only the table to the route events of PPPoE |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "row above stands with the earlier-configuration start path: startup never cuts or prunes `policy`" | agrees | `policy` stays global and is not cut. The refusal of a block in an instance leads to the same earlier configuration (K-14) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "rows above stand with the earlier-configuration start path: a service that fails a post-parse check" | agrees | A start that refuses the text for a block in an instance leaves nothing out, and Ze runs the last configuration that ran (K-14, AC-4). An interface failure at a start is a plugin that fails while it starts, so it stops the start (K-10) |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | `internal/component/plugin` | "The engine sends each complete batch to the process that registered" | departs | It sends it to the copy in the instance of the caller (K-7) |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | `internal/component/plugin` | "The configured process name may be an alias. Command registration refuses a" | departs | The page goes on: a second owner of the same path. That holds inside one instance. The copies of one plugin in two instances are no second owner (K-7) |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | `internal/component/plugin` | "and one that names another table, for itself or" | departs | A proposed route may name the table that the request asks for (AC-6) |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | `internal/component/plugin` | "installers insert `locrib.Path` values into the process-wide Loc-RIB singleton" | agrees | One set of Loc-RIBs stays in the process. An engine of an instance takes the table of its instance from it |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin` | "then inserts the member into the import or export list of every peer whose" | departs | Of every such peer in the instance of the copy that declares the member (K-5) |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin` | "while any peer meets the config condition, the member lands on every peer's export list" | departs | An `any-peer` member lands on the export list of every peer of that instance, while one peer of that instance meets the condition (K-5) |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin` | "the member goes on every peer's export list while one peer meets it. LLGR's" | departs | The same: both the peers and the condition are of one instance (K-5) |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin` | "declares a role, every destination runs its source export-set decision," | departs | Every destination of that instance. A role in `red` changes no export of the default instance (K-5) |
| `docs/architecture/api/process-protocol.md` | OPEN Validation | `internal/component/plugin` | "`wants-validate-open` makes the process an OPEN observer for every peer, not" | departs | For every peer of its instance (K-5) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "Each configured name has one restart controller through process replacement," | departs | Each pair of instance and name has one (K-5 (4)) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "Only the current process for that configured name resumes output and receives" | departs | The current process for that pair |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "per-name restart controller, the reservations and order a failure-policy restart" | departs | A controller for each pair. A restart of the copy of `red` reserves nothing of the default instance (AC-22) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "stopped and joined within its stop bound (`StopJoinBound`), name-keyed" | departs | The key is the pair |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "cleanup removes what is keyed by the plugin's name, and each later restart of" | departs | It removes what has the pair as its key, so the entries of the other copy stay (AC-34 (c)) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`request plugin restart <name>` starts a configured plugin" | departs | It starts the copy of the default instance. The form for `red` is `request network instance red plugin restart <name>` (4e-2) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`CapabilityInjector` and records its name in `openPolicyOwedRecord`" | departs | It records the pair, so only the peers of that instance wait for the capability |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "The Stage 1 answer also carries `plugin-name`: the configured instance name" | departs | It also carries `network-instance` (K-4). The page calls the name of a process an "instance name", and the child changes that word, because an instance is a VRF here |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "The engine holds the declaration for every OPEN. A config-verify answer may" | departs | For every OPEN of the instance of the copy (K-5 (3)) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "reaches the process running the plugin whatever its endpoint is called. A" | departs | It reaches the process that runs the plugin in the instance of the peer (K-5 (1)) |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "duplicates within a plugin or across running plugins. On `show system drift` and" | departs | Two copies of one plugin are no duplicate, when both declare the same |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`StartAfter`): a `dependencies` entry must name a plugin this daemon runs or" | departs | A plugin that runs in the instance of the copy, or a shared one |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "by registration identity as well as endpoint name, so the edge holds whether a" | departs | The match runs over the copies of the same instance and the shared plugins |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "registry: a second provider of one command and protocol (the first owner keeps" | departs | The copies of one plugin are one owner. A provider of another plugin is still the second one |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "and an alias on the EXACT same command path that carries it. The two populations" | departs | The same: a copy that declares the same alias is no clash |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/config` | "Config root name" | departs | The table of the section fields gets three rows more: the instance, its table and its interfaces (K-1) |
| `docs/architecture/api/process-protocol.md` | Config Reload Protocol | `internal/component/config` | "Config root name" | departs | The same three rows in the second table |
| `docs/architecture/api/process-protocol.md` | Tier-Ordered Startup | `internal/component/plugin` | "or consumer retains its ordering. Each edge expands to every selected alias of" | departs | To every selected alias in the instance of the copy, and to the shared plugins. A copy of `red` does not wait for a provider of the default instance that has a copy in `red` |
| `docs/architecture/api/process-protocol.md` | Tier-Ordered Startup | `internal/component/plugin` | "this same process-label graph." | departs | One graph as today, and its label is the pair |
| `docs/architecture/api/process-protocol.md` | Tier-Ordered Startup | `internal/component/plugin` | "accepted config was built on the older one. The configured-name check that keeps a reload from starting" | departs | The check asks for the pair, so a copy that runs in the default instance does not keep the one of `red` from starting |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin` | "neither. The server's `CaptureSourcePolicyOwners(names)` examines the selected" | departs | The caller also states its instance, and gets the owners of that one |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin` | "with ties broken by process name, and refuses a" | departs | The order and the refusal are for the owners of one instance. With the copies of two instances in one list, the count would not match and each source policy would be refused |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin` | "`config-operation-decompose` carries both sides of the one root it asks about. A" | departs | Of the one root, or of the own block of one instance (K-19 (3)) |
| `docs/architecture/api/process-protocol.md` | Plugin to Engine | `internal/component/plugin` | "Inject a raw BGP UPDATE body into the RIB" | departs | Into the BGP RIB of the table that the request names (AC-5) |
| `docs/architecture/api/process-protocol.md` | Mode 2: Subprocess (TLS connect-back) | `internal/component/plugin` | "4. Engine validates token matches the per-plugin token generated for that name (name binding prevents impersonation)" | departs | The token is made for the pair, and says which copy connects |
| `docs/architecture/api/process-protocol.md` | A refused connect-back | `internal/component/plugin` | "`bus endpoint` name), a token that is not the one bound to the claimed" | departs | Bound to the claimed name in an instance. A token of no copy with that name is refused as today |
| `docs/architecture/api/process-protocol.md` | External Plugins (TLS connect-back) | `internal/component/plugin` | "registers the waiter for the plugin's name (`ExpectPlugin`)" | departs | For the pair, so two copies can connect at one time |
| `docs/architecture/api/process-protocol.md` | External Plugins (TLS connect-back) | `internal/component/plugin` | "5. Engine authenticates: per-plugin token lookup by name (constant-time comparison), name binding enforced" | departs | It compares the token with the one of each copy of that name. Each comparison takes constant time |
| `docs/architecture/api/process-protocol.md` | Subscription Namespace | `internal/component/plugin` | "selects all peers, and an empty list also selects all peers. A" | departs | All peers of the event scope of the subscriber, which is its instance (K-5) |
| `docs/architecture/api/process-protocol.md` | Export filter definition change | `internal/component/bgp` | "the message (`bgpBusReceives`). The reactor's engine subscriber" | departs | The subscriber of the reactor in the instance of the copy that emits |
| `docs/architecture/api/process-protocol.md` | Peer readiness change | `internal/component/bgp` | "The reactor's subscriber runs inside the emit. It leaves one wake for each named" | departs | The same: a notice of a copy in `red` wakes peers of `red` only |
| `docs/architecture/api/process-protocol.md` | Plugin problems | `internal/component/plugin` | "The engine names the source itself, from the plugin's configured name, so a" | departs | From the pair, so `show doctor` tells the copies apart |
| `docs/architecture/api/process-protocol.md` | Persistent runtime state | `internal/component/plugin` | "and no other instance of the pattern. A plugin whose key names the plugin itself takes it" | departs | A copy in a named instance gets the key with its instance in it. The key of the default instance stays |
| `docs/architecture/api/process-protocol.md` | Owned interface devices and firewall table contribution | `internal/component/plugin` | "(`metrics-publish`, `report-issue`, `release-cached`) remain keyed on the" | departs | On the pair |
| `docs/architecture/api/process-protocol.md` | Interactive command session RPC messages | `internal/component/plugin` | "`EndPluginSessions(proc.Name())`, terminating every active session owned by" | departs | It ends the sessions of that copy. The ones of the other copy stay |
| `docs/architecture/api/process-protocol.md` | Family Registration (Stage 1) | `internal/component/plugin` | "- Only ONE plugin can register for a family+mode combination" | departs | One plugin still. Its copies are one owner when they declare the same |
| `docs/architecture/api/process-protocol.md` | Family Registration (Stage 1) | `internal/component/plugin` | "- Families declared with `decode` are automatically advertised in OPEN" | departs | In the OPEN messages of the instance of the copy |
| `docs/architecture/api/process-protocol.md` | Automatic OPEN Capability Injection | `internal/component/plugin` | "**Auto-loading plugins:** When a family is configured but no plugin has claimed it," | departs | No plugin of that instance. A claim in the default instance does not count for `red` |
| `docs/architecture/plugin/plugin-system.md` | Two commands on the plugin noun | `internal/component/plugin` | "transaction's participants pass none because a running process is matched by" | departs | The page goes on: by name alone. The caller gives the implementation and the instance of each participant, because two copies have one name (K-18) |
| `docs/architecture/bfd.md` | Session lookup | `internal/component/bfd` | "`(peer, vrf, mode, interface)`" | departs | With C-3 (b), `network-instance` stands in place of `vrf`. The key stays the same four values, and with C-3 (a) the text does too |
| `docs/architecture/config/syntax.md` | network (network instances) | `internal/component/config` | "`single-hop-session` with `vrf red` is refused on an interface outside `red`." | departs | With C-3 (b), the entry says `network-instance red`. The refusal stays, and with C-3 (a) the text does too |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "`doctor-plugin-stopped` warning, whose fix is `ze request plugin restart <name>`:" | departs | For a copy of `red` the fix is `ze request network instance red plugin restart <name>` (AC-22) |
| `docs/architecture/api/process-protocol.md` | Peer readiness | `internal/component/plugin` | "`ze request plugin restart <name>`. A plugin therefore answers from what it" | departs | The reason of a waiting peer of `red` names the copy of `red` in the same way (AC-22 (b)) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` | "A static route enters only when it is in the MAIN table. A route in" | departs | A static route of an instance enters the Loc-RIB of its table. A route of a `routing table` is still written directly (K-9) |
| `docs/architecture/plugin/plugin-system.md` | Dependencies | `internal/component/plugin` | "A dependency a plugin declares at Stage 1 is checked against the plugins the" | departs | Against those of its own instance and the shared ones |
| `docs/architecture/plugin/plugin-system.md` | Dependencies | `internal/component/plugin` | "ordering edge. When several selected aliases run the same prerequisite, every" | departs | Every one in the instance of the dependent copy, and every shared one |
| `docs/architecture/plugin/plugin-system.md` | Startup phases and callbacks | `internal/component/plugin` | "parse: boot runs `config.FirstPass`, starts each declared external process once" | departs | Once for the parse, as today. That process becomes the copy of the default instance. A copy for a named instance starts later, in its tier |
| `docs/architecture/plugin/plugin-system.md` | Startup phases and callbacks | `internal/component/plugin` | "process is never forked twice. External plugin declarations and their modules" | departs | A plugin with the statement of K-15 runs once for each instance that uses it. The declaration comes from the first process, and a further copy must declare the same |
| `docs/architecture/plugin/plugin-system.md` | Exclusive role claims | `internal/component/plugin` | "It unions the claims of the whole startup set and delivers them on every plugin's stage-2 configure callback" | departs | A copy gets the claims of its own instance |
| `docs/architecture/plugin/plugin-system.md` | Session-ready reports | `internal/component/plugin` | "uses its configured process name. While a server lookup is installed," | departs | It uses the instance and the name |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin` | "A reload that removes one of them stops the plugin only when the new config holds none of its roots" | departs | Judged for each instance: a commit that removes `bgp` from `red` stops the copies of `red` only |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/config` | "with no device would name a device Ze guessed. A config with no ethernet entry" | departs | The next row has the rest of the sentence |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/config` | "reads no listing and is unaffected." | departs | With a named instance in the configuration, a commit under `network` or `interface` also reads the devices, and is refused when it cannot read them. A router with no instance is unaffected, as today (K-10 (4)) |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/config` | "**The refusal covers the commits the listing decides, and no others.** The loss" | agrees | With an instance, the listing decides whether its device is absent, so it decides these commits too (K-10 (4)) |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/config` | "its configured `rib distance` priority (using `rib distance ebgp` when any eBGP" | departs | Each BGP set looks at its own peers for that choice (K-13) |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | The neighbors come from the bgp root copp reads | `internal/plugins/copp` | "under `ConfigReads`, not `ConfigRoots`: the engine delivers the `bgp` section beside" | departs | It also reads the `bgp` block of each instance, through a `*` path in `ConfigReads` (K-1, K-16 (5), AC-37). The plugin stays opt-in |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | The ACL: neighbors in, every other source out | `internal/plugins/copp` | "TCP to a protected port, any source, any state" | departs | The order gets three parts: established and trusted sources for every instance, the neighbors of each named instance by input interface with one drop of the other packets from a VRF device, then the neighbors of the default instance and the final drop (K-16 (5)). One rate serves all of them (P-16) |
| `docs/architecture/forward-congestion-pool.md` | Total Pool Budget | `internal/component/bgp` | "The combined byte budget (`ze.fwd.pool.maxbytes`) is set to" | departs | One budget holds the sum of what all BGP sets need, with the headroom and the floor counted once. An explicit `maxbytes` is one value for the router. The overflow pool belongs to each reactor, so `ze.fwd.pool.size` counts for each set (K-6) |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/config` | "**The planner carries the set to every root that decomposes.** It decomposes" | departs | Each BGP set is asked with the disturbed addresses of its own instance. An address in the set is an instance and an IP (K-19 (1), (3)) |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | `internal/component/config` | "answers it: the session is stopped and started as soon as any address is" | departs | Any address of its own instance (K-19 (4)) |
| `docs/architecture/config/apply-ordering.md` | The pipeline | `internal/component/config` | "staggering distinct Phase 5b routing owners), then `Commit`." | departs | The stagger is between steps, and a step can hold the sets of several instances (K-13) |
| `docs/architecture/config/transaction-protocol.md` | When the operation path activates | `internal/component/config` | "second time with the set of disturbed addresses. The second pass reaches every" | departs | Each request of the second pass holds the disturbed addresses of the instance it names (K-19 (3)) |
| `docs/architecture/config/transaction-protocol.md` | Decomposition ownership | `internal/component/config` | "a peer that lets the kernel pick its source consumes every disturbed address, and nothing where none is disturbed" | departs | Every disturbed address of its own instance (K-19 (4)) |
| `docs/architecture/config/transaction-protocol.md` | Settlement waiter protocol | `internal/component/config` | "The waiter's callback checks whether the event payload contains the expected" | departs | The instance of the event must match too, also in the rule `bgp-add-peer-settles-listener-ready` (K-19 (4)) |
| `docs/architecture/config/transaction-protocol.md` | Side-Effect Events (produced during apply) | `internal/component/config` | "IP address assigned to an interface of a named network instance" | departs | The event ends a wait of its own instance, and the OSPF of that instance consumes it (K-19, K-20) |
| `docs/architecture/config/transaction-protocol.md` | 5. Plugin Load/Unload During Reload | `internal/component/config` | "Plugin participates in transaction (cleans up during apply), stopped **after** `(config, committed)`" | departs | Judged for each instance: `bgp` added to `red` starts the copies of `red`, and its removal stops them only (K-4, K-5) |
| `docs/architecture/config/transaction-protocol.md` | Phase 1: Verify | `internal/component/config` | "Emits `(config, verify-<plugin>)` per plugin with transaction ID and that plugin's filtered diffs." | departs | One event for each copy, with the instance as a value. The event names stay (K-18) |
| `docs/architecture/config/transaction-protocol.md` | Event Payloads | `internal/component/config` | "Plugin name (used by the engine to demultiplex acks)" | departs | The engine matches an ack by the instance and the name (K-18) |
| `docs/architecture/config/transaction-protocol.md` | Operation types and the constraint rule registry | `internal/component/config` | "Plugin name responsible for apply/rollback" | departs | The plugin and its instance, as two values (K-18) |
| `docs/architecture/plugin/plugin-relationships.md` | 7. Config Transaction Participation | `internal/component/plugin` | "is no subtree granularity: every plugin that wants `bgp` takes part in every" | departs | A declared path can cross the list of instances, so a change of `ospf` in `red` is no change for BGP (K-1) |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin` | "Config roots the plugin reads but does not own." | departs | A path may cross a list with `*`. A protocol names its block in `ConfigRoots`, and a reader of the block of another feature in `ConfigReads` (K-1). The table also gets the statement of K-15 |
| `docs/architecture/core-design.md` | 1. System Architecture | `internal/component/plugin` | "BGP integrates via `SetReactor` for `ReactorLifecycle` delegation" | departs | The coordinator has one scope for each instance, with one BGP reactor in it. The function is `AttachReactor`: the page is wrong about its name today |
| `docs/architecture/core-design.md` | Redistribution Bus Requirements (Replacing Derived Bindings) | `internal/component/plugin` | "`bgp:state`, and `bgp:refresh` from every peer." | departs | From every peer of the instance whose `redistribute` block it is. The check runs for the block of each instance (K-5, K-9) |
| `docs/architecture/core-design.md` | Plugin failure decisions | `internal/component/plugin` | "and run `ze request plugin restart <name>`. There is no automatic loop." | departs | For a copy of `red` the command is the instance form (AC-22). There is still no automatic loop |
| `docs/architecture/core-design.md` | 15. Operational Report Bus | `internal/component/plugin` | "keyed by `(Source, Code, Subject)`" | departs | The instance is part of the key, and also of the dedupe and of `ClearSource` (AC-38) |
| `docs/architecture/core-design.md` | Redistribute Late-Join Replay | `internal/component/plugin` | "`ReplayID` back to the one peer, applies the destination-scoped `Accept` filter, and" | departs | To the one peer of one instance, through the consumer of the table of that instance (K-9 (1), AC-21) |
| `docs/architecture/core-design.md` | Redistribute Origin ASN and Community | `internal/component/plugin` | "this feed. Its named-table routes remain excluded." | departs | True for a route of a `routing table`. A static route of an instance is emitted with its table (K-9) |
| `docs/architecture/core-design.md` | Route Metadata and Modification Accumulator | `internal/component/plugin` | "strip. Each suppression increments `ze_bgp_update_modify_failed_total{reason}`" | departs | The metric also has the label `network_instance` (P-5) |
| `docs/architecture/api/architecture.md` | The model | `internal/component/plugin` | "that declares one node is the singleton participant at that path, and a" | departs | The copy in `red` is the participant at the path of its engine set, so one plugin has one participant for each instance (K-18) |
| `docs/architecture/api/process-protocol.md` | Plugin to Engine | `internal/component/plugin` | "Read recursive next-hop costs and the engine Loc-RIB revision" | departs | Of the table that the request names (AC-6) |
| `docs/architecture/api/process-protocol.md` | Plugin to Engine | `internal/component/plugin` | "Inject route to peers" | departs | To the peers of one BGP set: the set of the calling copy, or the one that a shared caller names in `network-instance` (K-5 (1)) |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin` | "`ze request plugin restart <name>`. A subscriber whose work can fail for a passing" | departs | The refusal names the copy that failed, and for a copy of `red` the command is the instance form (AC-22) |
| `docs/architecture/api/process-protocol.md` | Tier-Ordered Startup | `internal/component/plugin` | "chain that boot did not leave out too) and the fix," | departs | For an optional plugin that boot left out in `red`, the fix is the instance form (AC-22) |
| `docs/architecture/api/commands.md` | Query RPCs | `internal/component/plugin` | "the `show rib` routes envelope of every static route (main table, named tables, skipped)" | departs | Also the routes of each instance, with the name of the instance in `table`. The instance form lists one instance (AC-8) |
| `docs/architecture/api/commands.md` | Monitor Commands | `internal/component/plugin` | "# All events, all peers" | departs | All peers of the default instance. `monitor event` belongs to the engine and has no instance form (K-5 (5), K-7). The one for `red` is `monitor network instance red bgp` (AC-39) |
| `docs/architecture/api/commands.md` | Event Subscription Commands | `internal/component/plugin` | "# All peers, state changes" | departs | All peers in the event scope of the subscriber, which is its instance (K-5) |
| `docs/architecture/api/commands.md` | Plugin Command Completion | `internal/component/plugin` | "when the configuration runs it under an endpoint," | departs | Judged in the instance of the command. An endpoint starts nothing in `red`, so the fix there is the block of the feature, or the refusal of AC-14 |
| `docs/architecture/api/commands.md` | A registered plugin command that gets no answer | `internal/component/plugin` | "`ze request plugin restart <endpoint>`, or `ze show system subsystem list` when the registration names no process" | departs | The restart of the copy that the command was sent to, in the instance form for `red` (K-7, AC-22) |
| `docs/architecture/api/commands.md` | Process Lifecycle Commands | `internal/component/plugin` | "before teardown. A daemon configured with BGP accepts it once its" | departs | Once the reactor of each BGP set has started, because it first needs the restart time of each one (K-17 (1)). A set that waits for its device has started (K-10 (3)). A second section of the page has the same name: its line for `request plugin restart` restarts the copy of the default instance or a shared plugin, and the instance form restarts the copy of `red` (AC-14) |
| `docs/architecture/api/commands.md` | System Commands | `internal/component/plugin` | "# List available subsystems with stage, running, command-count, process-mode, and pid (when forked)" | departs | The row of a copy names its instance, and counts the commands of that copy (AC-11). The rows of the default instance and of a shared plugin name none |
| `docs/architecture/api/ipc_protocol.md` | Subscription Commands | `internal/component/plugin` | "# all peers, both directions" | departs | All peers in the event scope of the subscriber, and `peer *` means the same (K-5) |
| `docs/architecture/api/ipc_protocol.md` | System Namespace | `internal/component/plugin` | "List available subsystems (`name`, `stage`, `running`, `command-count`, `process-mode`, and `pid` when forked)" | departs | The row of a copy also names its instance (AC-11) |
| `docs/architecture/api/json-format.md` | Field naming | `internal/component/plugin` | "`ttl`, `mtu`, `tcp`, `udp`, `bfd`, `rib`, `vrf`, `mpls`, `rpki`, `roa`, `vrp`," | departs | With C-3 (b) no shipped row has the key `vrf`, so the word leaves the list. With C-3 (a) nothing changes |
| `docs/architecture/cli/command-completion.md` | The three completion paths are distinct | `internal/component/plugin` | "(`request plugin restart` offers every configured plugin, saying which" | departs | Those of the default instance and the shared ones. After `request network instance red plugin restart`, the copies of `red` only (AC-14) |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/plugins/networkinstance` | "mutating commands (`clear network instance <name> <object>`," | departs | The form holds for each verb, and not for these two only (K-7, P-15) |
| `docs/architecture/static-routes.md` | Static Routes | `internal/plugins/static` | "in the MAIN table becomes a path in the shared Loc-RIB, where the system RIB ranks" | departs | So does a route of an instance, in the Loc-RIB of its table. A route of a `routing table` still goes straight to the data plane (K-9, AC-8) |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/plugins/static` | "bus, from `emitRouteChange`, which emits every main-table route: forward," | departs | It also emits each route of an instance, with its table (K-9 (2)) |
| `docs/architecture/static-routes.md` | `show rib static` is answered by the static plugin | `internal/plugins/static` | "programmed main-table route, every named-table route and every skipped route," | departs | And each route of an instance, with the name of the instance in `table` (AC-8) |
| `docs/architecture/bgp/interface-event-reactions.md` | Constraints | `internal/component/bgp` | "BGP's `bgp/listener-ready` for it, then removes the old one. BGP sends that" | departs | The event names the instance, and the wait ends on the event of the same instance (K-19 (4)) |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `internal/component/bgp` | "2. The pass then writes the interest key `meta/irr-interest/bgp-filter-irr`" | departs | Each copy writes its own record. The key of a named instance has the instance, and the key of the default one stays |
| `docs/architecture/bgp/filter-irr.md` | Constraints | `internal/component/bgp` | "`meta/irr-interest/bgp-filter-irr` alone (`register.go`," | departs | The write grant of a copy covers its own key only |
| `docs/architecture/irr-owner.md` | Stored keys and notices | `internal/component/resolve` | "The AS-SETs and ASNs the consumer enforces." | departs | One record for each copy, and the notice `irr/interest-changed` names the copy |
| `docs/architecture/meta/role.md` | Ordering | `internal/component/bgp` | "`bgp-role:otc-egress` is inserted at the head of every peer's export list" | departs | Of every peer of the instance of that copy, while a peer or a group of that instance sets `role import` (K-5) |
| `docs/architecture/behavior/peer-lifecycle.md` | The wait for a filter's data | `internal/component/bgp` | "`ze request plugin restart <name>`." | departs | For a peer of `red`, the instance form (AC-22) |
| `docs/architecture/behavior/peer-lifecycle.md` | What a refused listener tells the operator | `internal/component/bgp` | "configured address and port and what configured them (`listenOwner`: the peer" | departs | It also names the instance of the listener (AC-22) |
| `docs/architecture/plugin/rib-storage-design.md` | Condition-flip direct-row refeed and settled selected family refresh | `internal/component/bgp` | "error with `ze request plugin restart <configured-name>`)." | departs | For the RIB of `red`, the instance form (AC-22) |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | `internal/component/bgp` | "`ze_bgp_adj_rib_out_suppressed_total{peer}`" | departs | The metric also has the label `network_instance` (P-5), and so do the counters of withheld and held withdrawals on this page |
| `docs/architecture/config/syntax.md` | Peer Name Rules | `internal/component/config` | "Two peers with the same name produce a config validation error" | departs | Two peers of one instance. Two instances can each have a peer with the same name |
| `docs/architecture/bfd.md` | One session per neighbor, whatever asks for it | `internal/component/bfd` | "therefore shares the pinned `multi-hop-session` to the same peer in any VRF, and a BGP peer with no" | departs | In the instance of the BGP peer, and in no other (AC-18) |
| `docs/architecture/doctor-and-health-checks.md` | Plugin lifecycle checks | `internal/component/doctor` | "`ze request plugin restart <name>` alone as `Fix`. A candidate" | departs | The instance form for a copy of `red` (AC-22). `ConfiguredNames` holds the instance and the name (K-5 (4)) |
| `docs/architecture/doctor-and-health-checks.md` | Plugin registration and delivery checks | `internal/component/doctor` | "panics, the enricher failures per plugin name (cleared with the plugin's" | departs | Per instance and name. A role is judged inside one instance (K-5) |
| `docs/architecture/doctor-and-health-checks.md` | BGP graceful-restart storage failures | `internal/component/doctor` | "filesystem problem, `ze request plugin restart gr` retries the reservation." | departs | One record serves all BGP sets (K-17). The fix names the `gr` copy of a set that has graceful restart, in the instance form when only `red` has it |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | `internal/component/doctor` | "with fix `ze request plugin restart <plugin>`." | departs | The instance form for a copy of `red` (AC-22) |
| `docs/architecture/doctor-and-health-checks.md` | The BGP engine's runtime check | `internal/component/doctor` | "(address, the name its configuration gives it, session state, the last" | departs | It reads each running reactor. A finding names the instance of the peer, and its fix has the path or command of that instance (AC-22 (c)) |
| `docs/architecture/ospf/ospf-10-as-external-asbr.md` | Decisions | `internal/plugins/ospf` | "Loc-RIB change watcher. OSPF runs in-process and shares the `locrib.Default()`" | departs | The engine of `red` looks for the default route in the Loc-RIB of its own table (K-6, K-9) |
| `docs/architecture/ospf/ospf-4-component-config.md` | Constraints on callers | `internal/plugins/ospf` | "instance (`iface.ListDefaultInstanceInterfaces`), so no address of a named" | departs | It reads the interfaces of the instance that the engine runs in (K-20, AC-23) |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | Decisions | `internal/plugins/ospf` | "transport owns receive-side malformed IPv4 drops before dispatch, counted as" | departs | The counter also has the label `network_instance` (P-5) |
| `docs/architecture/isis/isis-3-l2-transport.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_frames_received_total{interface}`," | departs | Each metric of the section also has the label `network_instance` (P-5) |
| `docs/architecture/isis/isis-5-adjacency.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_adjacencies_up{level,interface}` and `ze_isis_adjacencies_total{level}`." | departs | Both also have the label `network_instance` (P-5) |
| `docs/architecture/isis/isis-7-flooding.md` | Decision: metrics behind one atomic pointer | `internal/plugins/isis` | "Owned series: `ze_isis_lsps_received_total{level}`," | departs | Each series also has the label `network_instance` (P-5) |
| `docs/architecture/isis/isis-8-dis-broadcast.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_dis_elections_total{level}` and `ze_isis_pseudonode_lsps{level}`." | departs | Both also have the label `network_instance` (P-5) |
| `docs/architecture/isis/isis-9-spf-rib.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_routes_installed{level,afi}` on the installer." | departs | It also has the label `network_instance` (P-5) |
| `docs/architecture/isis/isis-10-auth.md` | Owned metric | `internal/plugins/isis` | "`ze_isis_auth_failures_total{level,interface}`." | departs | It also has the label `network_instance` (P-5) |
| `docs/architecture/isis/isis-11-redistribution.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_redist_injected_total{source,afi}`," | departs | Each metric of the section also has the label `network_instance` (P-5) |
| `docs/architecture/isis/isis-12-ipv6.md` | Consequences | `internal/plugins/isis` | "`ze_isis_routes_installed{level,afi}` and the redistribution counters. Both" | departs | The label `network_instance` keeps the values of two engines apart (P-5) |
| `docs/architecture/diagnostics/path-mtu.md` | The run | `internal/component/mtu` | "(`iface.RouteLookup`, then `iface.GetInterface` for its MTU), or the route" | departs | The instance form looks the route up in the table of its instance, and its probes leave through the device of the instance (AC-12). The bare command keeps the default instance |
| `docs/architecture/web-workbench-pages.md` | Interfaces and IP | `internal/component/web` | "Routes are capped at 1000 rows and the cap is passed to `ListKernelRoutes`," | agrees | The page names the instance of each table (AC-12), and the cap stays |
| `docs/architecture/diagnostics/production-diagnostics.md` | Registrable support bundle modules (`internal/core/supportreg`) | `internal/component/support` | "`internal/component/support/register.go` registers all 20 existing static" | agrees | No module is added. The one for the routes names the instance of each table (AC-12) |
| `docs/architecture/ddos/cp-survival-5-detect-5-characterization.md` | Resolving the victim | `internal/plugins/ddos` | "this can find an address the router owns. It does not correct a wrong victim," | agrees | An address of a named instance is an address the router owns, so the check calls it local and names the instance (AC-12) |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Diagram

```text
  network { instance red { table 1001; interface [ eth1 ]; static {} bgp {} redistribute {} } }
                                     |
                              commit / start
                                     |
          +--------------------------+---------------------------+
          | config: judge each block, name its full path         |
          | need "network instance * bgp" loads the BGP plugins  |
          +----+-------------------+-----------------------+-----+
               |                   |                       |
     whole section of        block of each entry,    network { instance }
     its own (shared)        with table + members          |
               |                   |                       |
        +------+-----+   +---------+-----------+    +------+-------+
        | static     |   | BGP set of default  |    | interface    |
        | (one, all  |   |  reactor, RIB, ...  |    | makes device |
        |  tables)   |   +---------------------+    | red, table   |
        +--+------+--+   | BGP set of red      |    | 1001         |
           |      |      |  reactor, RIB, ...  |    +------+-------+
           |      |      +----+-----------+----+           |
           |      |           |           |          device made again
           |      |           |      sockets bound         |
           |      |           |      to device red <-------+
           |      |           |      (BGP, BFD, SSH, RADIUS ...)
           v      v           v
     Loc-RIB 254      Loc-RIB 1001 ----> redistribution inside red only
           |                  |
           +------ sysrib ----+          show network instance red bgp peer
                     |                            |
              FIB: table main, table 1001   dispatcher: instance red,
                                            command "show bgp peer" --> BGP set of red
```

### Entry Point
- Configuration: `network { instance <name> { static | bgp | ospf | isis | redistribute } }`, and `network-instance <name>` on a service or client entry.
- Commands: `<verb> network instance <name> <command>`, for each verb (K-7).
- Kernel: the interface monitor reports that the VRF device appeared or left.

### Transformation Path
1. The parser reads the block through a grouping that the owner of the feature exports. A feature that has no `augment` for an instance does not exist there.
2. Validation runs the same checks as for the top-level block, for each entry, and names the full path.
3. A held need loads the provider. The provider receives its own block of each entry, with the table and the interfaces.
4. The plugin server starts one engine set for each instance that has the block. A shared component gets one delivery with all entries.
5. Each engine opens its sockets on the device, and writes its routes to the Loc-RIB of its table.
6. The system RIB and the FIB carry the table to the kernel, as today.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ plugin | Configure and commit sections; the path may cross a list | No |
| Plugin ↔ engine, Stage 1 | The declaration says that the plugin runs once for each instance | No |
| Engine ↔ plugin, commands | `execute-command` gains the instance | No |
| Engine ↔ plugin, routes | `route-metrics` and `inject-wire-route` gain a table; `route-install` has it. `update-route` gains the instance | No |
| Engine ↔ plugin, events | A BGP event of a peer gains the instance; a shared plugin asks for the events of every instance (K-5) | No |
| Ze ↔ kernel | `SO_BINDTODEVICE`; VRF device events | No |

### Contracts

| # | Contract | Checked at | What the code does today |
|---|----------|-----------|--------------------------|
| K-1 | A block inside an instance reaches the plugin that owns it, with the table and the interfaces of that entry, and with no block of another feature. A change to the OSPF block of `red` is no change for BGP, and the BGP passwords of `red` do not reach OSPF. Each section of a configure, verify or apply message has three new fields: `network-instance`, the table and the interfaces of the entry. With no `network-instance` it is a section of the default instance, as each section of today. `root` keeps the path that the plugin declared, and `data` holds the block of one entry. So `static`, which has one copy for all instances, gets one section for each instance and knows which one it reads. A receiver finds a section by its root and its instance. A protocol declares the `*` path in `ConfigRoots`, because the block is its own: it verifies and applies it, and the check that a commit reaches an owner is made for each root and instance. A reader of the block of another feature, as CoPP is of BGP (K-16 (5)), declares it in `ConfigReads`. An external plugin declares it in `wants-config`, where each root is its own (4a) | `ExtractConfigSubtree`; `internal/component/plugin/server/startup.go`, `joinConfigReads`; `internal/component/config/transaction/orchestrator.go`, `checkOperationRootCoverage` | Would deliver all of `network` to each reader. The `*` path is new. `checkOperationRootCoverage` counts the roots of `ConfigRoots` and not those of `ConfigReads`. Stage 1 has no field for a root that is only read, so an external plugin cannot read the block of another feature without a part in its commit. That is so today, and this phase does not change it |
| K-2 | A protocol loads only when its own block is present. An instance with only `static` starts no BGP, OSPF or IS-IS | `ConfigNeed`, `CollectContainerPaths` | Holds with a need. The `*` path of K-1 in `ConfigRoots` loads nothing by itself, because `CollectContainerPaths` has no path inside a list entry. It would break if that function walked entries or a protocol listed `network` in `ConfigRoots` |
| K-3 | The need is declared by the protocol itself, from its own `init`, and does not depend on the order of package `init` | `AddConfigNeed` | Refuses an owner that is not registered yet. 4a makes the declaration independent of the order |
| K-4 | One engine set runs for each pair (protocol, instance). The pair is two values in each message, log line and report, and is never joined into one name. A copy learns its instance in the Stage 1 answer, in the new field `network-instance` beside `plugin-name`. With no such field it is the copy of the default instance (4e-1) | `runBGPEngine`; umbrella, "Shared components, per-instance protocols" | One run for each plugin |
| K-5 | A peer address is unique inside an instance, and can repeat in another. A message of one BGP set never reaches a plugin of another set. The refusal of a peer inside the range of a dynamic group applies inside one instance. A running plugin is found by two values, its instance and its name. (1) The one who asks always knows its instance: a reactor, a copy of a plugin, a command and a part of a commit each have one. A filter reference, a filter insertion and a capability are looked up in that instance. When nothing is there, the answer is "not found", and no other instance is tried. An `update-route` request has the field `network-instance`, absent for the default instance. For a copy, the engine takes the instance from the process and refuses a request that names another one, so only a shared plugin can name one. (2) The copy for another instance is no duplicate. A second endpoint of the same plugin in one instance is refused at Stage 1 as today, and the message names both endpoints, and the instance when it is a named one. (3) The capabilities are held in one part for each instance. Two plugins that claim one code and one peer selector are refused inside one part as today. A capability that names no peer goes into the OPEN messages of its own instance only. (4) The two values are one typed key with two fields, so code that looks up a name alone does not compile. No instance means the default one, so each name and message of today stays as it is. (5) A plugin with no statement of K-15 is in the default instance only, or is shared. A BGP event that carries a peer has the field `network-instance`, absent for the default instance. A plugin with no statement gets the events of the default instance only, as today, unless its Stage 1 `receives` entry or its subscription asks for every instance. So a plugin that does not know the field never takes a peer of `red` for one of its own. `redistribute` asks for every instance. `### Places that find a plugin by its name` applies this to each other lookup | `Coordinator`, `rpc.StoredRoute.SourcePeer`, `EmitEventInput.PeerAddress`; `internal/component/plugin/server/server.go`, `refuseAmbiguousRegistration`, `filterProcessIn`, `runningFilterProcessIn`, `thirdPartyFilterInsertions`; `internal/component/plugin/process/manager.go`, `ProcessServing`, `BlocksServing`; `internal/component/plugin/registration.go`, `CapabilityInjector` | A peer is found by address alone. One coordinator and one event scope for each set keep these messages as they are. `BlocksServing` lists each process that runs a plugin, by the name of the plugin, and `refuseAmbiguousRegistration` refuses when there are two. `role`, `gr`, `rs` and `filter_community` declare filters or insertions, so their copy for `red` would be refused. `CapabilityInjector` finds a capability by code and peer address, so the `role` copies of two peers `192.0.2.2` with different roles would collide, and one global capability would be in the OPEN messages of both instances |
| K-6 | State of one engine, or of one copy of a plugin, is not process-wide. A plugin makes the statement of K-15 only when this is true for it. What stays one for the router has a part for each engine or copy, and each one changes its own part only: the report bus, whose key gets the instance, and the memory budget of the BGP buffers, which is the sum of the needs of all sets (4e-1) | `activeManager`, `rpc.RegisterRouteInjector`, `SetPeerDeclarationsChanged`, `routeInstallPtr`, `initBufMuxBudget`, `warningKey`, `ReregisterConsumer`, `SetLocalOriginAS`, `gtsmPublisher`; the other holders are in `### Places that find a plugin by its name` | Process-wide. The second engine would replace the first. K-9, K-16 and K-17 say what the last three and the restart marker become |
| K-7 | A command reaches one engine set. The instance is a value of the request, and the command name stays the same. So each command that belongs to an engine set has the form `<verb> network instance <name> <rest>`, whatever its verb is, and also when it streams, as `monitor bgp` does. The form follows from the registration of the command, and nobody keeps a list of verbs. The bare form is the default instance. `create bgp peer` and `delete bgp peer` have the form, because they change the running daemon and not the configuration. A command that writes configuration as its result writes it below `network instance <name>`: `update bgp peer <selector> prefix` into the draft, `update bgp config` into the file. `set` and `delete` in the configuration editor take a path and not a command, and the path has the instance already. 4a has the prefix, and 4e-2 the BGP commands | `commandNameRefusal`; `internal/component/plugin/server/handler.go`, `RegisterStreamingHandler`; `internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang`; `internal/component/bgp/plugins/cmd/peer/prefix_update.go` | A second process with the same command is refused. A streaming handler gets the words of the line and no instance. The two `update` commands write the top-level `bgp` |
| K-8 | The right to run a command does not depend on the instance form: what forbids `clear bgp rib out` also forbids `clear network instance red bgp rib out` | authorization, child 4a | No such command exists today |
| K-9 | An engine gives routes only to its own table, and redistribution gives them only to consumers of the same table. (1) A consumer is found by its table and its destination name, so the `bgp` of `red` and the `bgp` of the default instance are two consumers, and neither replaces the other. The `redistribute` plugin builds one BGP consumer for each table that has a BGP, from the factory that BGP registers. The updates of that consumer go to the BGP set of its table only: its `update-route` names the instance (K-5 (1)). Each OSPF and IS-IS engine registers its own consumer, with its table. A replay ID stands for one peer of one instance, because two instances can have one peer address. The `redistribute` plugin holds that pair, and a producer sees the ID alone, as today. (2) The main table has one number, 254, as the Phase 2 ruling says for the wires. Each producer states its table, and 4a changes them all (`### Producers of redistribution events`). A route with table 0 states none: it is dropped and reported, so 0 and 254 are never two tables. (3) The origin AS that a redistribution filter reads for a local route is the AS of the BGP of that table. A table with no BGP has none, and the route is then not validated. (4) An import from a source that has no route in the table of an instance is refused at commit, with the path of the leaf and the reason. Each source states at its registration that it has routes in the table of an instance: `static` and `connected` from 4a on, `bgp` from 4e-2, `ospf` from 4f and `isis` from 4g. `kernel`, `as112`, `l2tp`, `pppoe` and `ipsec` do not state it. The engine has no list of sources, and the top-level block does not change | `RouteChangeEntry.Table`, `handleBatch`; `internal/component/config/redistribute/registry.go`, `RouteSource`; `internal/component/config/loader_redistribute.go`, `RefuseRedistributeRules`; `internal/component/config/redistribute/consumer.go`, `RegisterConsumer`, `ReregisterConsumer`; `consumer_factory.go`, `RegisterConsumerFactory`; `internal/plugins/redistribute/register.go`, `constructFactoryConsumers`, `publishFactoryConsumers`; `internal/core/rib/policy/rpki.go`, `LocalOriginAS`; `internal/plugins/static/inject.go`, `emitRouteChangeID` | The consumer is chosen by name, so a route of `red` would reach the OSPF of the default instance. `RegisterConsumer` refuses a second consumer of one name. `ReregisterConsumer` replaces the first with a debug line only. The `ospf` and `isis` plugins call it themselves. BGP does not: it registers a factory (`internal/component/bgp/redistribute/register.go`), `constructFactoryConsumers` builds one consumer from it, and `publishFactoryConsumers` calls `ReregisterConsumer`. A replay finds a peer by address alone. `LocalOriginAS` is one AS for the process. Static sends table 0 for the main table, and the other producers set no table, which is 0 too, while `networkinstance.DefaultTableID` is 254. `RefuseRedistributeRules` refuses a source whose block is absent, and `RouteSource` says nothing about tables, so `import as112` in `red` would be accepted and announce nothing |
| K-10 | Ze makes the device of an instance. At a start, and in a commit that changes something under `network` or `interface`, that is before each engine, listener and client of the instance applies. Case (5) is each other commit. (1) **Start.** Ze makes the devices that are absent. If it cannot make one, the interfaces fail. They are an essential service, so the start fails as for each interface failure today, before an engine runs. (2) **Device lost later**, because something outside Ze removed it. Each engine, listener and long-lived client of the instance waits, `show doctor` names the device and the fix, and it opens when a device of that name and table is there. A device that is made again gets new sockets. (3) **A wait is not a failed essential service.** The engine accepted its whole block and runs. Its sessions are down, as with a port that has no link. Nothing is left out, and nothing runs in another instance. To stop Ze for it would also end the routing of each other instance. An engine that fails itself, for a cause other than the absent device, is a failure: its plugin policy applies (AC-22). (4) **A commit under `network`**, for example one that adds a `bgp` block to `red`: the interface component gets it and makes the lost device again, before SSH and before each engine. If it cannot, the commit is refused and names the instance, SSH stays where it is, no engine starts, and the running ones stay. For this the interface component continues to read all of `network`, and not only its own part (K-1). 4a changes the planner of that component: it also looks at the kernel. When the kernel has no VRF device with the name and the table of an instance of the new configuration, the plan has `place-interfaces` and then `configure-interfaces`, also when the commit moves no interface. When the planner cannot list the devices, or the backend is not ready, the commit is refused: no answer is not an absent device. A commit that also changes the backend keeps the rule of today (`placedByConfigure`): it has `configure-interfaces` and no `place-interfaces`, and `configure-interfaces` loads the backend and makes each device, a lost one too. An operator cannot make that commit, because Ze refuses it. Only a configuration that comes back meets it. Both operations belong to the addressing part of the plan (Zone 2). The hook that moves SSH runs when that part ends, and the section applies and the engines come after the hook (Zone 3). So one order serves SSH and the engines, and 4a adds no ordering edge. Each engine set of an instance is a routing participant with a distance, so it is in Phase 5b, and `TestInstanceEngineAppliesAfterInterfaces` holds that. (5) **A commit that opens a listener in an instance, or moves one into it,** and changes nothing under `network` or `interface` does not reach the interface component. While the device is absent it is refused and names the device, and the running listeners stay | `internal/component/iface/instance_place.go`, `placeInterfaces`; `internal/component/iface/adoption_store.go`, `applyAtStart`; `internal/component/plugin/server/startup.go`, `recordStartupFailure`; `internal/component/iface/operation.go`, `decomposeIfaceOperations`; `internal/component/iface/adopted.go`, `heldForPlan`; `internal/component/iface/instance_validate.go`, `placedByConfigure`; `internal/component/iface/instance_backend.go`, `ListInstanceDevices`; `internal/component/config/transaction/solver.go`, `ManagementBoundaryIndex`, `providesAddressing`, `placeZone3Nodes`; `cmd/ze/hub/listener_migrate.go`, `reloadSSHListener`; `internal/component/plugin/server/routing_activate.go`, `resolveRoutingDistancesForProcesses`; `docs/architecture/config/apply-ordering.md`, "Management and routing" and "A change of the network instances"; `internal/component/bfd/reopen.go`, `startReopener`; `docs/architecture/core-design.md`, "Design decisions", the rows of 2026-11-26 ("Ze always starts"), 2026-11-29 and 2026-12-14 | (1) and the device part of (4) are the code of Phase 3: `placeInterfaces` makes an absent device, and undoes its work and fails when the kernel refuses it or another device has the name. A failure in the interface stage of a start is recorded and the later stages do not run. `concernsInterfaces` is true for each change under `network` while an instance exists. The order of (4) does not hold for SSH today. The code was read and not run. For a commit that moves no interface, `decomposeIfaceOperations` compares the two configurations, finds them equal and plans nothing. The section apply of the interface component then makes the device. That is before the engines, but after the management hook, so an SSH server that the same commit moves into the instance finds no device. The planner runs in the daemon, and `heldForPlan` already lists the devices of the kernel before the two configurations are found equal, also when the configuration has no `ethernet` entry. So the change of 4a needs no new access. Two things are missing in that list. It has the type of a device and not its table, so 4a also reads `ListInstanceDevices`, which has the table. And `heldForPlan` answers "nothing" when there is no backend or the backend is not ready (`ErrBackendNotReady`), which 4a must not read as "the device is absent". `place-interfaces` declares no resource, so the solver counts it as addressing. A protocol gets its distance from its registration, so it is in Phase 5b also when its only block is in an instance. BGP reads the top-level `bgp` for the choice between `ebgp` and `ibgp`, and takes `ibgp` when there is none: the phase is right and the distance can be wrong, which K-13 corrects in 4e-1. Only BFD waits and opens again. The rulings: the interfaces, static routes, BGP and the IGPs hold the start, only the endpoint of an additional service stays down, and a reload whose configuration cannot be served stays refused |
| K-11 | A name is judged from the configuration, never by a look at the kernel | `spec-vrf-management-listeners.md` | As the listener spec says |
| K-12 | A socket with an instance never falls back to the default instance | `vrfnet.Bind` | Fails when the device is absent |
| K-13 | The apply order of the router holds with instances: interfaces, then SSH, also an SSH server in an instance, then the protocols by `rib distance`. That is so at a start and in a commit. A commit that has to make a lost device again makes it before SSH moves, by the change of 4a in K-10 (4) (AC-31). A step is one protocol at one distance, with the engine sets of each instance that has it. The order is distance, then protocol, then owner. One second runs between the starts of two steps, and no set waits for another one inside a step, so ten customer VRFs add no ten seconds. The plugins of one set keep the order that they have today. The time that a commit gets for the waits (`RoutingStaggerAllowance`) counts the steps too. 4e-1 changes `Execute`, `routingOwnerGroups` and `RoutingStaggerAllowance` for a commit, and `activateRoutingProcesses` for a start and for the engines that a commit starts. A BGP set with an eBGP peer uses the `ebgp` distance, and a set with only iBGP peers uses the `ibgp` distance. P-10 says which part of this is ruled | `hub-architecture.md`, "Design decisions"; `internal/component/config/transaction/executor.go`, `Execute`; `solver.go`, `routingOwnerGroups`; `orchestrator_budget.go`, `RoutingStaggerAllowance`; `internal/component/plugin/server/routing_activate.go`, `activateRoutingProcesses` | One owner for each protocol, so a step and an owner are the same. `Execute` waits one second each time the owner changes. `routingOwnerGroups` sorts by distance and owner name, and the allowance counts the owner names. By K-18 the BGP engine of each instance is an owner of its own, so ten BGP sets would wait nine seconds, and the sets of two protocols at one distance could mix |
| K-14 | A block in an instance is never left out in silence. A start whose data plane cannot run it refuses that configuration with the message of the commit. Ze then runs the last configuration that ran on this router, and exits 1 when none can run: `plan/release/fixes/spec-start-from-an-accepted-configuration.md` builds that, and this spec adds nothing to it. Three starts run no earlier configuration, by that spec, and keep the outcome they have today: (1) the host cannot run the data plane at all, which is a fault of the host and not of the text (its AC-9 (d)); (2) the configuration was pushed or fetched and is on trial, which has a way back of its own; (3) the configuration comes from standard input, for which nothing earlier is recorded. An explicit `interface backend vpp` with a kernel-only feature is a fault of the text, so it is none of the three | `leavesOutBootHolder`, `BootHoldRoots` of the network instance plugin; `cmd/ze/hub/rescue.go`, `newRescueRequest` | Holds for each path under `network/instance` |
| K-15 | A compiled-in plugin and an external plugin follow one rule: a plugin serves the engine sets of named instances only when it declares that it runs once for each instance. The statement is part of 4e-1, because it changes nothing for an operator: a plugin without it works as before, and no configuration can put a protocol into an instance before 4e-2, 4f and 4g. The refusal at commit of a peer that names a plugin without it comes with the block, in 4e-2 | `registry.Registration`, `DeclareRegistrationInput` | No such statement exists |
| K-16 | Kernel state that belongs to the whole process has one publisher for all BGP sets. Two cases exist: the GTSM filter and host routes, in (1) to (4), and the control-plane protection, in (5). (1) The publisher holds the peers and ranges of each set with their instance, and a set that starts or stops changes its own part only. (2) Each rule judges the packets of one instance only. Linux gives a packet of `red` to the same input hook as a packet of the default instance, with the VRF device as its input interface (`iifname`). The source is the "Facts" of `docs/architecture/iface/management.md`, for IPv4 (Linux v7.3) and IPv6 (Linux v6.12). Both were read in the kernel source and not run. `TestGTSMRulesJudgeOneInstance` proves both on a real kernel. A rule of `red` therefore matches the input interface `red`. A rule of the default instance would also match the packets of `red`, so the order in the table is: the rules of the named instances, then one rule that accepts each packet whose input interface is a VRF device, then the rules of the default instance. That accept ends the GTSM chain and no other. (3) The host route of a peer is in the table of its instance. (4) The name of a rule of a named instance has the instance in it, as a part of its own that no address, port or interface can give. A rule of the default instance keeps its name. The doctor finds a missing rule by its name, so it tells two peers with one address in two instances apart. 4e-2 does this in the change that adds the rules. (5) The control-plane protection (CoPP) is one plugin with one table already. From 4e-2 on it also reads the `bgp` block of each instance (K-1), so a commit that adds a peer to `red` changes its rules. It judges by the input interface as in (2). The order in its chain is: established sessions and each `trusted-source`, for every instance as the operator wrote them; the neighbors of each named instance, for a packet whose input interface is the VRF device of that instance; one drop of each other packet from a VRF device to a protected port; the neighbors of the default instance; the final drop. GTSM accepts at the place of that first drop, and CoPP must drop there, because a stranger in `red` is a stranger too. The names of the sets and rules of a named instance have the instance in them, as in (4). The rate limit stays one for the neighbors of all instances | `docs/architecture/gtsm.md`; `docs/architecture/traffic/cp-survival-2-copp-port179.md`; `internal/plugins/copp/translate.go`, `translatePolicy`; `internal/plugins/copp/register_table_builder.go`, `buildCoppTablesFromTree`; `internal/component/bgp/reactor/gtsm_publisher.go`, `takeOverGTSMPublications`; `internal/component/gtsm/gtsm.go`, `FilterTables`, `termName`, `claimTermName`, `listenTermName` | A reactor that starts closes the publications of the one before it, so a BGP in `red` would end the GTSM protection of the default instance. The rules match no interface, except for link-local peers. A rule name comes from the address, the port and the interface alone, so two peers with one address in two instances would have one name. The host routes are in the main table. The data plane check of GTSM reads the top-level `bgp` only. CoPP takes its neighbors from the top-level `bgp` only and matches no interface. With it, a new session from a peer of `red` would be dropped, and a neighbor of the default instance would be accepted in `red` |
| K-17 | The one graceful-restart marker beside the database serves all BGP sets. (1) `request restart` prepares it once, after it has the restart time of each set. A start consumes it once, before the first set applies, and gives each set its own part, once. (2) A set with a part sends the Restart State bit until its time ends. A set without one does not, whatever the others have. (3) The record keeps its size and gets a new layout: the time of the restart, and two bytes for each table that an instance can have, 254 and 1000 to 1999. The two bytes are the restart time of that set, at most 4095 seconds, and 0 means no restart. That is 2002 bytes of the 3992 that are free, so each possible set fits and no limit is met. (4) The Forwarding State bit of a set is true when the answer of today is true, and the start found the VRF device of the instance with its table. If the start had to make the device, the kernel had dropped its routes, and the bit is clear for that set | `docs/architecture/storage-backends.md`, "BGP graceful-restart permission"; `internal/component/config/storage/restart_marker.go`, `PrepareRestartMarker`, `ConsumeRestartMarker`; `restart_record.go`; `internal/component/plugin/registry/registry.go`, `ForwardingStatePreserved` | One record for the one BGP. A second `PrepareRestartMarker` overwrites the first, and the first `ConsumeRestartMarker` leaves nothing for a second, so two sets that did it alone would lose one record. The record is 4096 bytes: 72 are used, and 32 are the checksum. With a name and a time for each set, 166 sets would fit. `ForwardingStatePreserved(tree)` is one answer for the process, from `fib kernel` and `flush-on-stop`. By the code it is also true for the table of `red`: `startupSweep` keeps the routes that Ze left in each table, and a stop does not delete a VRF device (`deleteOwnedDevicesOnStop`). It does not see a device that was lost while Ze was down |
| K-18 | On the bus, an engine set is the participant of its configuration path, `network instance red bgp`, as each participant is named by its path. No reader splits that name to find the instance: the instance is a value of its own (K-4). A participant of a commit is smaller: it is one running plugin, found by the pair of K-5 (4), so the BGP engine, the RIB and `role` of `red` are three. The events `verify-<plugin>` and `apply-<plugin>` keep their names. They, their answers and the owner of an operation have the instance as a value, and an event reaches the copy of that instance only. What an operator reads names the engine set (4e-1) | `docs/architecture/api/architecture.md`, "Design decisions"; `internal/component/config/transaction/topics.go`, `EventVerifyFor`, `EventApplyFor`; `internal/component/plugin/server/config_tx_bridge.go` | The BGP participant is `bgp`. A participant of a commit is found by the name of its process, in the name of the event and in the field `plugin` of the answer, so the answer of `red` would count for the default instance |
| K-19 | A commit that takes an address of an instance away stops what the BGP of that instance has on it, and starts it again when the address is back. It is the mechanism of the default instance, and 4e-2 extends it to each instance. (1) An address and a peer in a plan are named by two values: the instance and the name of today. The default instance is absent, so its names stay as they are. `resourceIdentity` also names a listener, by its address and port. No code outside the tests fills such a resource, so a listener gets the instance in the same way and nothing has to be converted. (2) Each address operation of the interface component declares its address with the instance it is in, also an address that `configure-interfaces` brings. When an address goes from one instance to another, or leaves and comes back in the same one, it is disturbed in the instance that it leaves. It is also disturbed in the instance where the same commit brings it, because a program there has to bind it again: today the default instance has this rule, and each instance gets it. (3) The planner asks each BGP set with the old and the new block of its instance, the name of the instance, and the disturbed addresses of that instance only. The request holds the `bgp` block of that instance and no other key of it, so it is still the own part of the plugin. The pages say today that a request carries the own root alone, and 4e-2 changes them (`### Documents departed from`). (4) The set answers as BGP does today: the peers and the listeners on the address stop before it leaves and start after it is there. A peer with no stated local address stops for each disturbed address of its instance. An event that ends a wait (`listener-ready`, `instance-addr-added`) counts for its own instance only. (5) A service listener and a BFD loop are not stopped for a moved address in the default instance, and they get the same in a named one. A listener on `0.0.0.0` is not disturbed | `docs/architecture/config/apply-ordering.md`; `internal/component/config/transaction/operation.go`, `DisturbedAddresses`; `depgraph.go`, `resourceIdentity`; `internal/component/plugin/server/reload_tx.go`, `operationPlannerFromTrees`, `bindingRoots`; `internal/component/bgp/plugin/operation.go`, `decomposeBGPOperations`, `peerBindingDisturbed`, `peerAddressConsumes`; `internal/component/iface/instance_operation.go`, `addAddressOperation`, `removeAddressOperation` | An address is named by its IP alone. An address operation in a named instance declares nothing, because no program of the default instance binds that address, and until 4e-2 BGP is the default instance. BGP reads the top-level `bgp` block only. So with no change a commit that moves an address inside `red` would leave its sessions on an address that is gone, until their hold time ends |
| K-20 | A feature that chooses, lists or checks an address of the router does that in the instance it runs in. The readers of today that a child of this phase puts in an instance are: the address watch and the common-subnet check of each BGP reactor (4e-2), the local addresses that each BGP RIB compares with the next hop of an aggregate (4e-2), the names in the self-signed certificate of a web listener on `0.0.0.0` (4b), and the router ID of OSPF (4f). A reader that names no instance keeps the default one. An engine of a named instance takes the events `instance-addr-added` and `instance-addr-removed` with its own table, and never `addr-added` or `addr-removed`, which are of the default instance: BGP where its reactor follows an address (4e-2), and OSPF in its transport (4f). IS-IS takes no address event today, and the same holds if 4g adds one | `internal/plugins/ospf/transport/transport.go`; `docs/architecture/iface/management.md`, "A host address is an address of the default network instance"; `internal/core/network/connected.go`, `InterfacePrefixes`, `InterfaceAddrs`; `internal/core/selfcert/selfcert.go`, `WebCertHosts`; `internal/component/bgp/reactor/reactor_address_watch.go`, `startAddressWatch`; `internal/component/bgp/plugins/rib/aggregate.go`, `systemLocalInterfaceAddrs`; `internal/component/iface/instance_members.go`, `ListDefaultInstanceInterfaces` | Each of them leaves out the addresses of the members of an instance, so a BGP in `red` would find that it has no address. The transport of OSPF subscribes to `addr-added` and `addr-removed`, so an OSPF in `red` would follow the addresses of the default instance and miss its own |

**Live changes.** Adding a peer, an area, a circuit, a static route or a server entry in a running instance uses the same path as in the default instance, and the unaffected sessions stay up. A peer that cannot be built is reported for that peer, and the set runs with the others. A commit that adds a `bgp` block to an instance starts its set, and one that removes the block stops it, as for the top-level block. Phase 5 (`spec-vrf-5-dynamic.md`) keeps the graceful drain before an instance is deleted, and the change of `table` under a running protocol without loss.

**Text that `spec-vrf-management-listeners.md` needs.** Its AC-5 says that the bind fails when the device is absent. That holds for a commit, and not for a device that is lost (K-10). The row becomes three:

| Input / Condition | Expected Behavior |
|-------------------|-------------------|
| The configuration is valid, and something outside Ze removes the device of the instance, after the interfaces applied at a start or while the listener runs | The listener waits, and the other listeners serve. `show doctor` names the listener, the device and the fix. The listener opens when the device appears, with no commit |
| A commit or reload opens a listener in an instance, or moves one into it, while the device is absent. It changes nothing under `network` or `interface` | The commit is refused, the message names the listener and the device, and the running listeners stay as they were |
| The same commit or reload also changes something under `network` or `interface` | Ze makes the device again first, and the listener opens in the instance. If Ze cannot make the device, the commit is refused as in the row above |

### Producers of redistribution events

**Search evidence:** `grep` over `internal`, `pkg` and `cmd` for `RegisterProducer`, `AcquireBatch` and `RouteChangeEntry{`. Positive control: the search finds `emitRouteChangeID` of static. RSVP-TE and BMP register a protocol ID and emit nothing.

4a changes each producer in one step with the check of the consumer side, because a producer that still sends 0 loses its routes. "254" below means: the producer states the main table.

| Producer | Emitter | Table today | After 4a | Later |
|----------|---------|-------------|----------|-------|
| `static` | `internal/plugins/static/inject.go`, `emitRouteChangeID` | 0. A route outside the main table is not emitted | 254, and the table of the instance for a route of an instance. A route of a `routing table` is still not emitted | - |
| `connected` | `internal/plugins/connected/connected.go`, `emitID` | None. It has the prefixes of each table, and emits those of the main table only | 254, and the prefixes of each instance with its table, also in a replay | - |
| `kernel` | `internal/plugins/kernel/kernel.go`, `emit` | None. It follows the main table only | 254 | Other tables: Phase 6 |
| `as112` | `internal/plugins/as112/redistribute.go` | None | 254 | - |
| `l2tp`, `pppoe` | `internal/component/l2tp/route_observer.go`, `emitEntries`, `emitFramedRoutes`, `emitRemove`; `internal/component/l2tp/pppoe/redistribute.go` registers the second name | None | 254 | - |
| `ipsec` | `internal/component/ike/engine/redistribute.go` | None | 254 | - |
| `ospf` | `internal/plugins/ospf/redistribute/source.go`, `emitDelta` | None | 254 | The table of the engine (4f) |
| `isis` | `internal/plugins/isis/redistribute/source.go`, `emitDelta`; `ipv6.go`, `emitDeltaFamily` | None | 254 | The table of the engine (4g) |
| `bgp` | `internal/component/bgp/redistribute/producer.go`, `EmitBestChange`, in the daemon and in a forked RIB | None | 254 | The table of the set (4e-2) |
| Test producers | `internal/test/plugins/fakeredist`, `fakel2tp`, `fakeas112`; `internal/test/fixture/l2tp_route_overflow_fixture.go` compares entries | None | 254 | - |

The held withdrawals of `internal/plugins/redistribute/held.go` carry the table of the held route, so they need no change of their own. The comments that call table 0 the native table change with the code: `internal/core/redistevents/events.go` and `RouteRemoval` in `internal/component/config/redistribute/consumer.go`.

### Places that find a plugin by its name

**Search evidence:** `grep` over `internal/component/plugin`, `internal/component/bgp`, `internal/core/bgp`, `pkg/plugin/rpc` and `cmd/ze/hub` for `GetProcess(`, `GetRunningProcess(`, `ProcessServing(`, `BlocksServing(`, `RunningProcesses(`, `AllProcesses(`, for maps with the name of a plugin as key, and for `Register` and `Set` functions that hold one value for the process. Positive control: the search finds `refuseAmbiguousRegistration`. 4e-1 repeats it before its first change, and a place that this table does not have gets a row first.

**One rule for each row:** the table of processes has the instance and the name as its key (K-5 (4)). The compiler then shows each caller of a lookup by name, and the caller states its instance. A loop over all processes and a holder of one value do not fail to compile, so the rows below name them.

| Place | Finds a plugin today by | With one copy for each instance | Child |
|-------|-------------------------|---------------------------------|-------|
| **Processes.** `process/manager.go`: `GetProcess`, `GetRunningProcess`, `StartMore`, `RegistrationFor`, and the maps of configurations, processes, restarts, disabled and stopped plugins | Name. `StartMore` replaces the process that has the name | Changes: instance and name. The copy for `red` would else replace the one of the default instance. The clean-up when the process of a plugin exits (`server/dispatch.go`, `cleanupProcess`; `rpc_register.go`, `runProcessCleanupHooks`) is for that copy, and a hook gets the pair | 4e-1 |
| **Plugins that are loaded.** `server/server.go`: `loadedPlugins`, `isPluginLoaded`, `markPluginConfigLoaded`; the reasons of an automatic load; `apiShares` | Name. "Already loaded" is one answer for the process | Changes: one answer for each instance. A commit that adds `bgp` to `red` starts the copies, although each plugin already runs in the default instance. A dependency with the statement of K-15 starts in the same instance, and a shared one runs once | 4e-1 |
| **Order of the start.** `server/startup.go`: `selectedPluginGraph`, `startupSelectedPhases`, `runPluginPhase`; `routing_activate.go`, `partitionBootStages`; `startup_optional.go`: `optionalOnlyStartups`, `splitOptionalStartups`, `droppedHardDependency`, `leftOutRegistrations` | The configured name. It is the node of the graph, and the key of the early set, of the boot stages and of the optional plugins. `runPluginPhase` calls `GetProcess` once for each node | Changes: a node is an instance and a name. Two copies with one name are one node today, so one of them would never get its handshake, and the start would not see it. An edge goes to the copies of the same instance and to the shared plugins, for `Dependencies`, `OptionalDependencies` and `StartAfter` alike. An optional plugin that fails in `red` is dropped in `red` only | 4e-1 |
| **Order of a stop and of a reload.** `shutdown.go`, `shutdownPluginTiers`; `process/manager.go`, `StopInOrder`; `startup_autoload.go`, `stopCollectedProcessesMode`; `reload_dataplane_writer.go`: `stopOrderGraph`, `keepRequiredOrAll`, `autoLoadForReload`; `reload.go`, `reloadRestartDownNames`; `reload_recovery_schedule.go`: `planRecoverySchedule`, `removedCycle` | The names of the same graph | Changes: the same node. A reload that removes `bgp` from `red` stops the copies of `red` in reverse order. With the name alone it would stop the ones of the default instance, or keep both | 4e-1 |
| **Order of the rollback answers.** `internal/component/config/transaction/orchestrator.go`, `tierFn`, which calls `registry.TopologicalTiers` | The name of the participant, looked up as the name of a registration | Changes: a participant is the pair (K-18), and the caller gives the implementation and the instance of each one. `network instance red bgp` is no name of a registration, so a participant with that name would get no edge and could answer in the wrong tier | 4e-1 |
| **Participants of a commit.** `server/reload_tx.go`, `config_tx_bridge.go`; `internal/component/config/transaction`: `EventVerifyFor`, `EventApplyFor`, the answers, `ConfigOperation.Owner`, `checkOperationRootCoverage`, `participantsWithoutOperations` | Name, also as a part of the name of an event | Changes: instance and name (K-18). An answer counts for the copy that gave it, and the coverage of a root is judged for each instance. With the name alone, the default copy would hide that nobody applied the block of `red` | 4e-1 |
| **Check for a cycle at Stage 1.** `stage1_cycle.go`, `refuseStage1DependencyCycle`, `selectedEdgeGraph` | The implementation | Right already: the copies of one plugin declare the same edges, so they are one node here. The check that a dependency runs changes, and asks in the instance of the copy | 4e-1 |
| **Owners of a source policy.** `source_policy.go`, `CaptureSourcePolicyOwners`, `orderSourcePolicyOwners` | Name. It refuses when the ordered list is shorter than the list of owners | Changes: the owners of one instance. Two copies with one name would else give one entry for two owners, and the capture would be refused | 4e-1 |
| **Order of the events of a peer.** `internal/component/bgp/server/events.go`, `sortByReverseDependencyTier` | The implementation | Right already, because all receivers of one event are in one instance. A case of `TestPluginLookupsAskAnInstance` proves it | 4e-1 |
| **Rights of a plugin that sends a command.** `bus_op_gate.go`, `lookupPluginCommandProfile`; `adhoc.go`, `adHocOwners` | The name of the endpoint; the generated name of a session over SSH | The first one changes: the filter of the endpoint is found by instance and name. The second is right already, because an ad hoc session is in the default instance | 4e-1 |
| **Plugins that connect back.** `ipc/tls.go`, `PluginAcceptor`: `pluginTokens`, `pending` | Name, then the token of that name | Changes: instance and name. Each copy has its own random token, and the token says which copy connects. The message does not change | 4e-1 |
| **Filters.** `filterProcessIn`, `runningFilterProcessIn`, `refuseAmbiguousRegistration`; `peer_ready.go`, `FilterPeersWait`; the workers that push filters; in BGP the filter library, the filter chain, `policychain`, `policy_reload.go`, `policy_final_kinds.go`, `destination_marker.go`; `cmd/ze/hub/filter_restore.go` | The name in the reference `<plugin>:<filter>` | Changes: the instance of the reactor, and the name (K-5). The text of a reference does not change. The definitions under `policy` stay global, and each copy gets them | 4e-1 |
| **Insertions and filter declarations.** `registry/filter_declaration.go`, `RuntimeFilterDeclarations`, `RuntimeFilterInsertions`; `thirdPartyFilterInsertions` | A list of all processes, by name | Changes: the reader asks for one instance. It would else insert a member twice in each chain | 4e-1 |
| **Capabilities.** `registration.go`, `CapabilityInjector` | Code and peer selector, with the plugin name as owner | Changes: one part for each instance (K-5 (3)) | 4e-1 |
| **Check of an OPEN.** `internal/component/bgp/server/validate.go`, `askOpenValidators` | It asks each running process | Changes: it asks the processes of the instance of the peer. The `role` copy of the default instance would else judge a peer of `red` with the same address | 4e-1 |
| **Events and subscriptions.** `server/subscribe.go`; the delivery graph and the bus filter of BGP | The process itself, so a copy has its own subscriptions. A filter on a peer or a plugin compares an address or a name | The key is right already. The filters compare inside one event scope for each BGP set (K-5), and an event of another plugin carries its instance (K-4). A shared plugin gets the default instance only, unless it asks for every one (K-5 (5)) | 4e-1 |
| **Updates and replay of `redistribute`.** `server/dispatch_registry.go`, `handleUpdateRoute`; `internal/component/bgp/redistribute/consumer.go`; `internal/plugins/redistribute/register.go`, `redistributeReceives`, `parseStateEvent`; `replay.go`, `markPeerUp` | The one reactor, and the address of a peer | Changes: the consumer names its instance in `update-route`, the plugin asks for the peer events of every instance, and its list of peers and its replay IDs have the instance and the address (K-5, K-9 (1)) | 4e-1 for the two fields, 4e-2 for `redistribute` |
| **Claims of a role.** `advertisedClaims`, `UnheldRoles` | Token and name, for the daemon | Changes: instance, token and name. A `bgp-rs` in `red` would else stop the replay of `bgp-adj-rib-in` in the default instance | 4e-1 |
| **Commands.** `command_registry.go`; `handler.go`, `RegisterStreamingHandler`; `PluginRegistry.Register`; `dispatch-command` | One owner for each command | Changes: K-7. The two copies of one plugin are no conflict, and two different plugins still are. A command that a copy sends goes to its own instance. A shared owner gets it with the instance, and AC-14 refuses it when the owner does not support one | 4a, 4e-1 |
| **Other declarations.** `startup.go`, `declarationOwner`: families, pipes, aliases, protocol providers, answer shapes, failures, examples; `registerProxyEnrichers`; `registerPluginDriftSubsystems` | One owner by name. The enrichers and the drift subsystems refuse a second process | Changes: the copies of one plugin are one owner. A second copy must declare the same, and is refused when it does not. The declaration goes when the last copy ends, and the clean-up at the exit of another copy leaves it. A provider and an enricher answer for the instance of the command | 4e-1 |
| **YANG modules of a plugin.** `refuseChangedSchema` | Name | Right already: a copy is judged like a plugin that starts again, and must declare the same modules | - |
| **Reload, restart and failure.** `reload_tx.go`, `reloadParticipant`; `restart.go`; `failure_policy.go`; `routing_activate.go`; `peerDeclarationReplacements`; `unconfigureOnAccept`; `heldDownOnReject`; `bootRouting` | Name | Changes: instance and name. One copy can restart or fail alone (AC-22). `request plugin restart <name>` restarts the copy of the default instance (4e-1), and `request network instance red plugin restart <name>` the one of `red` (4e-2) | 4e-1, 4e-2 |
| **Routes a plugin installed.** `dispatch_route.go`, `installedByPlugin`, `recordInstalled`, `withdrawPluginRoutes` | Name, although the key of a route has its table | Changes: instance and name. The routes of the default instance would else go when the copy of `red` ends | 4e-1 |
| **Facts of a session.** `sessionReplayDeclarations`, `processRegistryNames`, `declaresSessionReady`, the lookups of the selected route, of the replay fence and of the source policy, `resolveRegistrationName` | Name, then the registration | Changes: the process is found in the instance of the peer. What the registration says about the implementation, for example `RequiresPeerUpBarrier`, is the same for each copy and is right already | 4e-1 |
| **NLRI through a plugin.** `EncodeNLRI`, `DecodeNLRI` | Family, then name | Right with any copy, because the answer depends on the bytes only. The caller names its own instance | 4e-1 |
| **The one reactor.** `coordinator.go`, `AttachReactor`, `cacheConsumers`; `SetPeerDeclarationsChanged` | One for the process. A second reactor is refused | Changes: one coordinator scope for each instance (K-5, K-6). `cacheConsumers` is then right by name | 4e-1 |
| **Holders of the BGP state for other plugins.** `internal/core/bgp/ribevents`: `RegisterValidationOwner`, `RegisterValidationLookup`, `RegisterGateDispatch`, `PublishRecovery`, `NoteSelectionDeferred`; `pkg/plugin/rpc/bridge.go`, `RegisterBatchValidator`; `internal/component/bgp/importobserve`, `Subscribe` | One value for the process. The first one stays, the last one wins, or the second is refused | Changes: one value for each instance. The RPKI result of a route of `red` would else reach the RIB of the default instance | 4e-1 |
| **Flowspec holders.** `RegisterFlowSpecLookup`, `RegisterFlowSpecRedirectLookup` | One value for the process | Right with choice C-1 (a), when only the BGP RIB of the default instance registers. The RIB of a named instance must not. With C-1 (b) they change like the row above | 4e-1 |
| **MRT.** `SetRIBDumpCallback`, `SetMRTMessageCallback`, `SetMRTPeerCallback` | One callback for the process | MRT records the BGP of the default instance only (P-14), because a recorded message names no instance. The set of a named instance registers and calls none of them | 4e-1 |
| **Variables of a plugin package.** `upstreamASNs` (role), `egressState` (gr), `installedRejectASN` (filter_path_asn), `instancesByName` (filter_family), `defsByName` (filter_remove_private_as), and what the search of R-2 finds | One value for the process | Changes before the plugin makes the statement of K-15: the state goes into the copy. Each peer address in it would else mean two peers. A logger and a metrics pointer can stay | 4e-1 |
| **State that is kept over a restart.** `statestore.RegisterPluginKeyInstance`; the interest record of the IRR filter; the graceful restart facts and the boot count of OSPF | One key for each plugin | Changes: the key of a named instance has the instance. The IRR owner already reads each interest record. The OSPF facts also have the instance. The boot count is one number for the router, and one writer keeps it | 4e-1, 4f |
| **Metrics and reports.** `dispatch_metrics.go`, `pluginMetricSet`; `dispatch_report.go`, `pluginReportRate`; the `ze_plugin_*` gauges; `DoctorCheckPlugins`; `support_modules.go`; `doctor_snapshot.go` | Name | Changes: instance and name. The two copies share one metric, and the label `network_instance` tells them apart (P-5). `show system subsystem list`, which lists the plugins that run, `show doctor` and the support bundle name the instance. The name is absent for the default instance and for a shared plugin. The `command-count` of that list is counted for each copy, where `CommandCountsByProcess` counts by name. 4e-1 changes the key. The label and the name in the output come in 4e-2, with the first configuration that can have a second copy | 4e-1, 4e-2 |
| **Report bus.** `internal/core/report/report.go`: `warningKey`, `RaiseWarning`, `RaiseError`, `ClearWarning`, `ClearSource`; `dispatch_report.go`; `process/manager.go` and `server/dispatch.go`, which clear a source | Source, code and subject. The subject of a BGP report is the address of the peer, and a source is the name of a plugin | Changes: the instance is a field of the key beside the three, and a clear names it too, also `ClearSource`. For a report of a plugin, the engine takes the instance from the process. The text of the subject stays. A peer `192.0.2.2` that recovers in `red` would else clear the warning of the one in the default instance. 4e-1 changes the key, and 4e-2 shows the instance | 4e-1, 4e-2 |
| **Memory budget of the BGP buffers.** `internal/component/bgp/reactor/session.go`: `bufMuxStd`, `bufMuxExt`, `initBufMuxBudget`, `updateBufMuxBudget`; `reactor.go`, the callback of the weight tracker | One value for the process. Each reactor that is made puts a new budget in both pools, and sizes it from its own peers | Changes: one budget, the sum of the needs of all sets, with the headroom and the lowest size counted once. A reactor that starts, changes a peer or stops changes its own part, and never replaces the budget. An explicit `ze.fwd.pool.maxbytes` stays the one value of the router. The overflow pool of the forwarding (`fwdOverflowMux`) is a field of the reactor, so each set has its own already, and an explicit `ze.fwd.pool.size` is the size of each | 4e-1 |
| **Printed commands and paths.** `process/stopped.go`; `process.go`; `server/dispatch.go`; `plugin_command_absence.go`; `startup_optional.go`; `dissemination_source.go`; in BGP `server/peer_ready.go`, `config/register.go`, `reactor/source_lease.go`, `plugins/rib/rib_failure_decls.go`, `plugins/filter_irr/window.go` and the doctor rows of the engine; `internal/component/doctor/cmd/show.go` | The bare form, for example `ze request plugin restart <name>`, `delete bgp peer <name> session family <family>` or `update bgp peer <address> prefix` | Changes, by one rule: a command or a configuration path that Ze prints about an engine set of a named instance has the instance form, or the path below `network instance <name>`. The one who prints knows the instance (K-5 (1)). The static text of a declaration, as in `rib_failure_decls.go`, gets it from the dispatcher that prints it. A shared plugin and the default instance keep the text of today. The bare form would act on the default instance | 4e-2 |
| **Compiled-in registry.** `registry.plugins`, the family index, `filterTypes`, the codecs, the attribute handlers | Name of the implementation, filled at `init` | Right already: it says what a plugin is, and not which copy runs | - |

The registry seams that take the name of a process (`internal/component/plugin/registry`) take the pair too. `ospf` and `isis` use the same table of processes, so 4f and 4g add no row but the one of the kept state.

### Changed-Wire Census

**Search evidence:** `grep` over `pkg`, `internal` and `cmd` for `RouteMetricsInput`, `MethodRouteMetrics`, `InjectWireRouteInput`, `MethodInjectWireRoute`, `ExecuteCommandInput`, `MethodDeclareRegistration`, `DeclareRegistrationOutput`, `ConfigSection`, `ConfigDiffSection`, `OriginAdmissionSnapshot`, `ConfigOperationDecomposeInput`, `ConfigOperationDecomposeEvent`, `ResourceRef`, `ConfigOperationReadiness`, `listener-ready`, `UpdateRouteInput`, `SubscribeEventsInput`, `MessageReceiveDecl`, `StructuredEvent`, `AppendStateChange`, `peerMap`, `parseStateEvent`, `EventVerifyFor`, `EventApplyFor`, `ApplyAck`, `ConfigOperation`, and for `route-metrics` and `inject-wire-route` in `.yang` and `.md` files; `grep` over `internal`, `test` and `docs` for the BFD `vrf` key. Positive control: the search finds the known pair `Plugin.RouteMetrics` and `opRouteMetrics`. Each child repeats the search before it changes a wire.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `route-metrics` request | writer | `pkg/plugin/sdk/sdk_engine.go`, `RouteMetrics`, `routeMetrics` | Encodes `RouteMetricsInput` | Adds a mandatory `table-id` (4e-2) |
| `route-metrics` request | reader | `internal/component/plugin/server/dispatch_route_metrics.go`, `opRouteMetrics` | Decodes it and reads `locrib.Default` | Reads the Loc-RIB of the table, refuses a request with none |
| `route-metrics` request | reader | `internal/core/ipc/yang/ze-plugin-engine.yang` | Describes the RPC | Adds the leaf |
| `route-metrics` request | writer | Third-party plugins, outside the repository | `docs/plugin-development/protocol.md` documents the RPC | The refusal names the missing field. No compatibility form: Ze is not released |
| `inject-wire-route` request | writer | `pkg/plugin/sdk/sdk_engine.go`, `InjectWireRoute`; `pkg/plugin/rpc/bridge.go`, `DirectBridge.InjectWireRoute` | JSON form and direct form | Both add the table (4e-2) |
| `inject-wire-route` request | reader | `internal/component/plugin/server/dispatch_registry.go`, `opInjectWireRoute`; `internal/component/bgp/plugins/rib/rib.go`, `handleInjectWireRoute` | Hands the UPDATE to the one registered RIB | Finds the RIB of the table |
| `execute-command` request | writer | `internal/component/plugin/server/command.go`, `subsystem.go` | Builds `ExecuteCommandInput` | Adds `network-instance`, absent for the default instance (4a) |
| `execute-command` request | reader | `pkg/plugin/sdk/sdk.go`, `sdk_callbacks.go`; `internal/component/plugin/ipc/rpc.go` | Decode it for the handler | A handler that did not declare support never receives a named instance |
| `declare-registration` request | writer | `pkg/plugin/sdk/sdk.go`; `pkg/plugin/rpc/declaration.go` | Encode `DeclareRegistrationInput` | Adds the statement of K-15 (4e-1). Absent means the default instance only, so a plugin of today works as before |
| `declare-registration` request | reader | `internal/component/plugin/declarations.go`; `internal/core/ipc/yang/ze-plugin-engine.yang` | Decodes it, and describes the RPC | Reads the statement, for the daemon and for query mode (4e-1) |
| `declare-registration` answer | writer | `pkg/plugin/rpc/declaration.go`, `DeclareRegistrationOutput`; `internal/core/ipc/yang/ze-plugin-engine.yang`, leaf `plugin-name` | Carries the configured name of the process | Adds `network-instance`, absent for the default instance (4e-1, K-4) |
| `declare-registration` answer | reader | `pkg/plugin/sdk/sdk_identity.go`, `InstanceName` | Gives the name to the plugin | Gives the instance too, in a function of its own (4e-1). A third-party plugin that does not read the field works as before: without the statement it has one copy |
| Configuration sections | writer | `pkg/plugin/rpc/types.go`: `ConfigSection`, `ConfigDiffSection`; `internal/component/config/plugin_verify.go`: `BuildReloadSections`, `BuildEndpointDiffs`; `internal/component/plugin/server/startup.go`, `deliverConfigRPCWithRefresh`; `reload.go`, `buildDiffSections`; `reload_compensation.go`, `reloadConfigSections`; `config_tx_bridge.go`, `diffSectionToDiffRPCSection`; `internal/component/plugin/ipc/rpc.go`: `SendConfigure`, `SendConfigVerify`, `SendConfigApply` | Write the sections of `configure`, `config-verify` and `config-apply`: a root, its data and the resolved values | Adds `network-instance`, the table and the interfaces, absent for the default instance (4a, K-1). `BuildEndpointDiffs` refuses two sections with one root, and then refuses two with one root and one instance |
| Configuration sections | reader | `pkg/plugin/sdk/sdk_callbacks.go`: `ConfigureHandler`, `ConfigVerifyHandler`, `ConfigApplyHandler`; `pkg/plugin/sdk/config_tx.go`; the plugins, which select a section by its root | Hand the sections of the three messages to the plugin | The new fields reach the handler (4a). A plugin whose declared path crosses no list gets no section of a named instance, so its code does not change |
| Configuration sections | reader | `internal/core/ipc/yang/ze-plugin-callback.yang`, `rpc configure`, `list section` | Describes `configure`, with `root` as the key of the list. It describes neither `config-verify` nor `config-apply` | Adds the leaves. The list loses its `key`, because a YANG key cannot be absent, and an absent instance is the default one (4a) |
| Configuration sections | reader | Third-party plugins, outside the repository | `docs/plugin-development/protocol.md` documents the sections | The page gets the fields. A plugin gets a section of a named instance only when it declares a path that crosses the list, so an existing plugin sees no change (4a) |
| `origin-admission-lookup` answer, `snapshot.table` | writer | `internal/component/bgp/redistribute/admission.go`, `bgpAcceptedSource` | Fills `OriginAdmissionSnapshot.Table` from `entry.Table` | Same shape. The value for the main table changes from 0 to 254 (4a), and is the table of the instance for a route of an instance (4e-2). The add and the withdrawal change in one step, because the table is part of the key of the accepted record |
| `origin-admission-lookup` answer, `snapshot.table` | reader | `internal/component/bgp/reactor/origin_admission.go`, `originSourceFromAdmission`, `acceptedCurrent` | Makes the source identity from the table and the source instance, and compares two snapshots | No code change: it compares and never tests for 0. A test proves that a route added with 254 is withdrawn with 254 (4a) |
| `origin-admission-lookup` answer, `snapshot.table` | writer and reader | `pkg/plugin/rpc/origin_admission_lookup.go`, `OriginAdmissionSnapshot`; `pkg/plugin/sdk/sdk_origin_admission_lookup.go`; `internal/core/ipc/yang/ze-plugin-callback.yang`, `origin-admission-snapshot` | Encode, decode and describe it. `table` is a required key of the JSON form | The form is unchanged. The description of the leaf says that 254 is the main table (4a) |
| `origin-admission-lookup` answer, `snapshot.table` | writer | Third-party plugins, outside the repository | `docs/plugin-development/protocol.md` documents the call | The page says that 254 is the main table (4a). No compatibility form: Ze is not released |
| BFD session row, key `vrf` | writer | `internal/component/bfd/api/snapshot.go`; `internal/component/bfd/cmd/bfd.go` | Writes `vrf` | Renamed with choice C-3 (4d) |
| BFD session row, key `vrf` | reader | `internal/test/fixture/plugin_fixture_03_bfd.go` | Reads `vrf` | Renamed in the same change |
| BFD configuration, leaf `vrf` | reader | `internal/component/bfd/config.go` | Reads `vrf` for both session lists | Renamed with choice C-3 (4d) |
| BFD configuration, leaf `vrf` | writer | Operator files; `docs/guide/bfd.md`, `docs/guide/network-instances.md` | Show `vrf red` | Pages change with the leaf. The old word gets the refusal of any unknown word |
| `config-operation-decompose` request | writer | `internal/component/config/transaction/types.go`, `ConfigOperationDecomposeEvent`; `internal/component/plugin/server/reload_tx.go`, `decomposeRoot`; `config_tx_bridge.go`; `internal/component/plugin/ipc/rpc.go`, `SendConfigOperationDecompose` | Sends one root with its two sides and the disturbed addresses | Adds `network-instance`, absent for the default instance. `disturbed-addresses` keeps its form, and holds the addresses of that instance only (4e-2, K-19 (3)) |
| `config-operation-decompose` request | reader | `pkg/plugin/rpc/types.go`, `ConfigOperationDecomposeInput`; `pkg/plugin/sdk/sdk_callbacks.go`; `internal/component/bgp/plugin/operation.go`, `decomposeBGPOperationInput` | Decodes it for the handler | Reads the instance. A plugin without the statement of K-15 gets the request of the default instance only, as today (4e-2) |
| `ResourceRef` in `produces`, `consumes` and `target` of an operation | writer | `internal/component/iface/instance_operation.go`; `internal/component/bgp/plugin/operation.go`; `internal/plugins/policyroute/operation.go`, which names no address | Fill it | Gets `network-instance`, absent for the default instance (4e-2, K-19 (1)). Policy routes do not change |
| `ResourceRef` in `produces`, `consumes` and `target` of an operation | reader | `internal/component/config/transaction/depgraph.go`, `resourceIdentity`; `operation.go`, `DisturbedAddresses` | Make the identity from the kind and one name | The instance is part of the identity (4e-2) |
| `readiness` of an operation | writer | `internal/component/bgp/plugin/operation.go`; `internal/component/iface/operation.go`, `instance_operation.go` | Name the event that ends the wait, and the address | Gets `network-instance`, absent for the default instance (4e-2, K-19 (4)) |
| `readiness` of an operation | reader | `internal/component/config/transaction/executor.go`, `payloadMatches` | Compares the address with each value of the event | The instance has to match too (4e-2) |
| `(bgp, listener-ready)` event | writer | `internal/component/bgp/reactor/reactor_iface.go`, `bgpListenerReadyPayload`; `internal/component/bgp/reactor/operation.go`, `emitOperationListenerReady` | Writes the address alone | Adds `network-instance`, absent for the default instance (4e-2) |
| `(bgp, listener-ready)` event | reader | `internal/component/config/transaction/executor.go`, `payloadMatches` | Reads the address of the payload | Reads the instance too (4e-2). An `instance-addr-added` event already has the table of its instance, and does not change |
| `update-route` request | writer | `pkg/plugin/sdk/sdk_engine.go`; `internal/component/bgp/redistribute/consumer.go` | Fill `UpdateRouteInput` | Adds `network-instance`, absent for the default instance (4e-1, K-5 (1)). The consumer of `redistribute` fills it (4e-2) |
| `update-route` request | reader | `internal/component/plugin/server/dispatch_registry.go`, `opUpdateRoute`, `handleUpdateRoute`; `internal/core/ipc/yang/ze-plugin-engine.yang` | Decodes it, and describes the RPC | Takes the instance from the process of a copy, and refuses another one. From a shared plugin it takes the field. An instance with no BGP is refused by name (4e-1) |
| `receives` of `declare-registration`, and the `subscribe-events` request | writer | `pkg/plugin/rpc/types.go`, `MessageReceiveDecl`, `SubscribeEventsInput`; `pkg/plugin/sdk`; `internal/plugins/redistribute/register.go`, `redistributeReceives` | Name the events that a plugin gets | Both get one new statement: the events of every instance. Absent means the default instance only, as today (4e-1, K-5 (5)). `redistribute` declares it in `receives` (4e-2) |
| `receives` of `declare-registration`, and the `subscribe-events` request | reader | `internal/component/plugin/server/dispatch_registry.go`, `opSubscribeEvents`; `dispatch.go`, `registerSubscriptions`; `internal/component/plugin/registry/registry.go`, `Receives`; `internal/core/ipc/yang/ze-plugin-engine.yang` | Make the subscription of the process | Read the statement. A copy that makes it is refused, because a copy has its own instance only (4e-1) |
| BGP events that carry a peer | writer | `pkg/plugin/rpc/bridge.go`, `StructuredEvent`; `internal/component/bgp/format/json.go`, `peerMap`; `text.go`, `AppendStateChange`, and the other text writers of that package | Write the typed, the JSON and the text form | Each form adds the instance, absent for the default instance, so each event of today keeps its bytes (4e-1) |
| BGP events that carry a peer | reader | `internal/plugins/redistribute/register.go`, `parseStateEvent`; the BGP plugins; third-party plugins | Find the peer by its address | `redistribute` reads the instance (4e-2). A copy gets the events of its own instance, and a plugin that does not ask gets those of the default one, so neither changes |
| `verify-<plugin>` and `apply-<plugin>` events, and their answers | writer | `internal/component/config/transaction/types.go`, `VerifyEvent`, `ApplyEvent`, `VerifyAck`, `ApplyAck` and the other answers; `internal/component/plugin/server/config_tx_bridge.go` | Name the plugin in the event type and in the field `plugin` | Add the instance, absent for the default instance (4e-1, K-18). The names of the events stay |
| `verify-<plugin>` and `apply-<plugin>` events, and their answers | reader | `internal/component/config/transaction/orchestrator.go`; `internal/component/plugin/server/config_tx_bridge.go` | Match an answer to a participant by name | Match by instance and name. The bridge gives an event to the copy of its instance (4e-1) |
| `owner` of an operation | writer and reader | `pkg/plugin/rpc/types.go`, `ConfigOperation`; `internal/component/config/transaction/orchestrator.go`, `checkOperationRootCoverage`, `participantsWithoutOperations`; `solver.go`, `routingOwnerGroups` | Names the plugin that applies it | Gets the instance beside it, absent for the default instance. The engine takes it from the copy that it asked, and refuses an operation that names another one (4e-1) |
| The new fields of `update-route`, of the events and of the subscription | writer and reader | Third-party plugins, outside the repository | `docs/plugin-development/protocol.md` documents them | The page gets the fields. A plugin that knows none of them works for the default instance, as today (4e-1) |

### Integration Points
- `registry.Registration` and `DeclareRegistrationInput` - one new statement: this plugin runs once for each instance. The BGP, OSPF and IS-IS plugins, and the BGP plugins that support an instance, make it. All others are shared, or serve the default instance only.
- `networkinstance.InterfaceUse` - each protocol registers the interfaces of its block.
- `sourceaccess` commit guard - learns that a service can listen in an instance (4b).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Judged in each child |
| No unintended coupling (components stay isolated) | No | The network instance plugin names no protocol: the protocol declares its need and its augment |
| No duplicated functionality (extends existing, does not recreate) | No | `## Existing Mechanisms` |
| Zero-copy preserved where applicable (refs, not copies) | No | The UPDATE path of a reactor does not change |
| Registration over hardcoding, outbound | No | No list of protocols in the dispatcher, the config loader or the instance plugin |
| Registration over hardcoding, inbound | No | 4e-2 lists each reader of the top-level `bgp` root before it starts |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A second run of a compiled-in plugin in one process is possible once its state is not process-wide | `RunEngine` takes its own connection | 4e-2, 4f and 4g need one process for each instance | 4e-1: two BGP sets in one process, in a test (`TestTwoCopiesOfOneNameBothHandshake`, `TestTwoBGPSetsShareNoState`) | unvalidated |
| A-2 | A TCP MD5 key on a listener bound to the device serves only that instance | "Facts" of `docs/architecture/behavior/peer-lifecycle.md`: FRR sets the key of a peer on the listener of its own BGP instance, which is bound to the VRF device. "Facts" of `docs/architecture/iface/management.md`: the key itself names no VRF, so only the bind separates the instances | Two peers with the same address and different keys clash | Interop test of 4e-2 with FRR | unvalidated |
| A-3 | Raw OSPF sockets and IS-IS packet sockets need no change, because each is bound to one interface | `internal/plugins/ospf/transport/backend_linux.go`, `internal/plugins/isis/transport/backend_linux.go` | 4f and 4g bind to the device too | Interop tests of 4f and 4g | unvalidated |
| A-4 | No sysctl needs a value for each instance | Linux has the settings for each interface, and the VRF device is an interface | 4a adds a setting | Research of 4a | unvalidated |
| A-5 | The `augment` and `leafref` lines of the BGP modules can be written a second time for the instance path through groupings, without a second copy of the YANG | `static-routes` does it with one `augment` inside `uses` | The YANG compiler needs work first | 4e-1: the BGP modules move their blocks into groupings, which only the top level uses, and a YANG module of a test uses them under an instance. Then `./le yang duplicates check` | unvalidated |
| A-6 | The `network` block and the protocols can be compiled separately | `yang-config-design.md`: the settings of a feature come from its own module, and a build without it does not have them | A build without instances still carries the augment | 4a, build without the tag | unvalidated |
| A-7 | A GTSM rule for a link-local peer of `red` can find the port that the packet came in on. `iifname` is `red` there, and not the port | None yet. `docs/architecture/gtsm.md` ("VRF") says that a rule with the name of the port would match nothing | Two link-local peers with one address on two ports of `red` cannot be told apart. 4e-2 then refuses GTSM on a link-local peer of a named instance, by name | Research of 4e-2, then a test on a real kernel | unvalidated |
| A-8 | The routes of table 1001 stay in the kernel while Ze restarts | Read in the code, not run: `startupSweep` lists each table, `deleteOwnedDevicesOnStop` leaves a VRF device, and a start takes over a device with the same table | The Forwarding State bit of an instance stays clear, and the peers drop the routes during a restart | AC-27, case (b) | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A reader of the top-level `bgp` root is missed, and a check does not run for the BGP of an instance | A fault that the default instance refuses is accepted in `red` | About 40 shipped files read the root. 4e-2 moves them to one walk that yields each BGP block, and a test runs each refusal in both places |
| R-2 | BGP state stays process-wide, and routes of one instance appear in another | Same prefix with two next hops in the two-set test | About 40 BGP files hold a package variable. 4e-1 judges each one, before any configuration can start a second set |
| R-3 | Memory and start time grow with each BGP set | Measure with 1, 10 and 50 instances | Sets hold only the plugins that the block needs; attribute pools stay shared; one apply step serves all sets of one distance (K-13) |
| R-4 | A management service moved into an instance locks the operator out | The session of the commit ends | The commit needs `commit confirmed`, by the ruling of 2026-12-12 (AC-15) |
| R-5 | A redistributed route of `red` reaches the default instance | A route in the default OSPF database with a next hop of `red` | K-9 lands in 4a, before any protocol |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Routes of a customer reach another customer, or a management service answers outside its instance. A mistake in 4e-1 or 4e-2 can also stop the BGP of the default instance |
| How is it reverted? | Each child reverts alone. A configuration that uses the new blocks is then refused with the path of each block |
| Who else touches this path? | `plan/release/fixes/spec-env-cli-layering-and-system-log.md` (the variables made from a path, and `system { log }`; lands before 4b and 4c), `plan/release/fixes/spec-outbound-source-address-explicit.md` (the same client entries, lands first), `plan/release/fixes/spec-names-never-through-resolv-conf.md` (the lookups), `spec-vrf-5-dynamic.md`, `spec-vrf-6-redistribution.md`, `spec-vrf-8b-l3vpn-pe.md` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red { static { } } }` | → | the need loads static; the route is in Loc-RIB 1001 and in the kernel | `test/plugin/ni-static.ci` |
| `show network instance red rib rpf` | → | dispatcher, system RIB resolver of table 1001 | `test/plugin/ni-cli.ci` |
| `environment { ssh { server x { network-instance mgmt } } }` | → | listener bound to the device | `test/plugin/vrf-mgmt-listener.ci` |
| `radius { server <address> { network-instance mgmt } }` | → | client socket bound to the device | `test/plugin/ni-clients.ci` |
| `network { instance red { bgp { } } }` | → | BGP set of `red` | `test/plugin/ni-basic.ci` |
| `network { instance red { ospf { } } }` | → | OSPF engine of `red` | `test/plugin/ni-ospf.ci` |
| `network { instance red { isis { } } }` | → | IS-IS engine of `red` | `test/plugin/ni-isis.ci` |

## Acceptance Criteria

AC-1 to AC-7 keep the numbers they had in the outline. The child that owns a row stands first in its condition.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | (4e-2, 4f, 4g) `red` and `blue` each hold `static` and one protocol block, then all of them | Each engine receives its own block, forms its sessions on the interfaces of its instance, and installs its routes in the table of that instance alone. Names in logs and reports show the plugin and the instance as two values | The shared components serve both, by the ruling of 2026-12-21 |
| AC-2 | (4a, 4e-2) The peer `192.0.2.2` exists in the default instance and in `red`. The operator runs `request network instance red peer 192.0.2.2 teardown 4`, `clear network instance red bgp rib out 192.0.2.2`, then `show network instance red bgp peer`. 4a proves the form with the commands that its features have: the command reaches its owner with the instance `red`, and the bare one with none | The session in `red` closes and comes up again, and the routes are sent again in `red` only. The one in the default instance keeps its uptime and counters. The `show` answer holds the rows of `red` | Bare commands keep the default instance, by the ruling on commands |
| AC-3 | (4c) RADIUS, TACACS+, NTP, DNS, RPKI, BMP and syslog each name `network-instance mgmt`, and the server is reachable only through `mgmt` | Each one gets its answer, and a capture shows the packets on the interface of `mgmt` | A client without the leaf uses the default instance |
| AC-4 | (4a) A kernel-only feature, or a secondary backend selector, stands inside `instance red` with `interface backend vpp` | Commit, reload and `ze config validate` refuse it, and the message names `network/instance[red]/...`. A start refuses that configuration with the same message, and leaves out no block of `red`. With no earlier configuration recorded, Ze exits 1. With one, Ze runs it. A start from standard input, or of a pushed or fetched configuration on trial, runs no earlier one and ends as it does today, and so does a start on a host that cannot run the data plane at all (K-14) | `CollectContainerPaths` stays as it is, because it decides which plugins load |
| AC-5 | (4e-2) BGP runs in the default instance and in `red`. A plugin sends `inject-wire-route` with the same protocol, peer key and prefix for table `254` and for `1001`, then withdraws the one for `1001`. Repeated with the plugin forked, and with the BGP RIB forked | Each BGP RIB holds the route injected for its table, and the one for `254` stays. A request with no table, or for a table where no BGP runs, is refused with an error that says which, and each RIB keeps its content | None: a default for a missing table would hide a wrong plugin |
| AC-6 | (4e-2) `192.0.2.1` has a cover of metric 10 in `254` and of 20 in `1001`. The BGP RIB of each instance asks `route-metrics`, with and without a proposed route. The cover in `1001` then changes | The default instance gets the cost from `254`, `red` the cost from `1001`. A proposed route counts in the table asked for. After the change `red` selects again and the default instance keeps its selection. A request with no table is refused | None. This lifts the Phase 2 refusal of another table |
| AC-7 | (4a) `10.0.0.0/8` is in `254` and in `1001` with different next hops, `172.16.0.0/12` in `254` only, and `red` has no default route. The operator runs `show network instance red rib rpf family ipv4/unicast address 10.0.0.1`, the same for `172.16.0.1`, and both bare forms, with the system RIB in the daemon and forked. Then `red` gets a static `0.0.0.0/0`, and the operator asks for `172.16.0.1` again | The first names the next hop of `1001`. The second answers `found` false with each lookup field null. The bare forms answer from `254`. With the default route the answer is `found` true, with `0.0.0.0/0` as the matched prefix and its next hop | The bare form keeps the main table. The unreachable default of Phase 3 is not in the Loc-RIB, so it is never the matched prefix |
| AC-8 | (4a) `red` holds `static { route 0.0.0.0/0 { next { hop 192.0.2.254 { } } } }`, with a next hop on the network of its interface | Kernel table 1001 holds the route, a host behind `red` reaches an address beyond the next hop, and `show network instance red rib static` lists the route as selected | The unreachable default of Phase 3 stays below it with a high metric |
| AC-9 | (4a) A commit adds one static route to `red`, changes the next hop of another, and removes a third, while traffic uses a fourth | The table holds the new state, and the traffic of the fourth route has no loss | None: the other routes are not part of the change |
| AC-10 | (4a, 4b, 4c, 4d, 4e-2, 4f, 4g) (a) The device of `red` is absent when Ze starts. (b) While Ze runs, the device is deleted by hand, and later made again by hand with the same table and another index. (c) Ze starts while a device of another type has the name `red` | (a) Ze makes the device, and each engine, listener and long-lived client opens on it. (b) Ze stays up. `show doctor` names the device and the fix, and each one waits. Each one opens on the new device with no commit. The sessions of the default instance keep their uptime. (c) The start fails, and the message names the instance and the device, as after Phase 3 | (b) Sessions through the old device end, because Linux removed it |
| AC-11 | (4a, 4e-2) The configuration has `network { instance red { table; interface; static } }` and no protocol | The static plugin runs. `show system subsystem list`, which lists the plugins that run, has no row for BGP, OSPF or IS-IS. In 4e-2, with BGP in the default instance and in `red`, it has one row for each copy, and the row of a copy of `red` names `red` | The network instance and interface plugins run, as in Phase 3 |
| AC-12 | (4a) `show network instance red route`, the support bundle, the web route page, the route lookup and `show mtu` for an address in both tables; a DDoS event for an address that only an interface of `red` holds | Each view answers from the table asked for, and the bundle and the page name the instance of each table. The probes of `show mtu` leave through the device of `red`, and its cached path MTU is that of `red` (K-12), so the figure is of the path in `red`. The DDoS check calls the address local and names `red` | The bare forms keep the default instance |
| AC-13 | (4a) A user profile denies `clear bgp`. The user types `clear network instance red bgp rib out 192.0.2.2`. The right is judged before the command goes to its owner, so 4a proves this with no BGP in `red` | The command is refused as `clear bgp rib out` is, and the audit log records the full line | A profile can still allow or deny one instance by the full line |
| AC-14 | (4a) The operator types a command that has no answer for an instance: `show network instance red ldp` | The refusal names the command and the instance, and completion after `red` offers the commands that answer | The bare command keeps its answer |
| AC-15 | (4b) An SSH session through `eth0` commits a move of `eth0` into `mgmt`, first with no SSH server in `mgmt`, then with one in the same commit | Both need `commit confirmed`. After the second, a new SSH session through `eth0` works before the deadline | A plain commit from the console, which the move does not end |
| AC-16 | (4b) `ze.web.listen` is set in the environment, then as a command-line option, and the configuration has a web server in `mgmt` | The option wins over the variable, and the variable over the configuration. The web server stays in `mgmt`, at the new address and port. One line at information level names what was replaced, with its instance. `ze.environment.web.server="mgmt ip 0.0.0.0 port 3443 network-instance default"` moves the server out of `mgmt`. That is the form of a whole list entry in `spec-env-cli-layering-and-system-log.md`, approved on 2026-12-24 as its choice C-3 (a). With web servers in two instances `ze.web.listen` changes nothing: the servers run as configured, and one warning, also in `show doctor`, names the variable of the list (P-13) | None |
| AC-17 | (4c) A `host` of `system { log { syslog } }` names `mgmt`, another one names no instance, and the device of `mgmt` appears after the first log lines. Then a commit gives the host of `mgmt` a link-local address whose zone is an interface of `mgmt`, and another commit one whose zone is an interface of the default instance | The lines for the first host wait in the buffer of `system { log { buffer } }`, one report names the wait, and all lines reach its collector in order once the device is there. The other host gets its lines at once. The first commit is accepted. The second is refused and names the host, the interface and the instance | Lines that the buffer dropped because it was full |
| AC-18 | (4d, 4e-2, 4f) A static next hop (4d), a BGP peer (4e-2) and an OSPF interface (4f) in `red` each ask for BFD with a profile. The same peer address has a session in the default instance | Each session runs in `red` with no instance named at the client. `show bfd` lists both sessions with their instance. A fault in `red` ends the session of `red`, and the one of the default instance stays up | Profiles stay in one global list, used by name |
| AC-19 | (4e-2) A commit adds a peer to `red` while three peers of `red` and two of the default instance are up; another commit removes it | The new session comes up, and the five others keep their uptime | None: no unaffected session may restart |
| AC-20 | (4e-2) `red` holds a BGP block with a family or a feature outside the supported set of choice C-1, or a peer that names a plugin without the statement of K-15 | The commit is refused, and the message names the path, the feature or plugin, and that it runs in the default instance only. The answer is the same for a compiled-in and an external plugin | The same block at the top level is accepted |
| AC-21 | (4a, 4e-2, 4f, 4g) `red` redistributes static into BGP. The same prefix is a static route of the default instance, where BGP and OSPF redistribute static. The two BGP sets have different local AS numbers, the import of each has a filter on the RPKI state, and the prefix is valid for the AS of `red` only. The BGP of `red` starts second, then first | The BGP of `red` announces the route of `red`, and the OSPF of the default instance announces its own. The BGP of the default instance does not announce it, because its own AS is not valid for the prefix. A replay to a new peer keeps this, and the order of the starts changes nothing | Leaking between instances belongs to Phase 6 |
| AC-22 | (4e-2) (a) The BGP set of `red` stops with a fault. (b) A peer of `red` waits for the data of a filter whose copy in `red` has stopped. (c) The runtime check of the BGP engine reports a peer of `red`, for example prefix limits that are too old | (a) The BGP of the default instance keeps its sessions, `show doctor` names the plugin and `red`, and the failure policy of the plugin applies to `red`. In (a) and in the reason of the peer in (b), the fix is `ze request network instance red plugin restart <name>`, and it starts the copy of `red` only. (c) The fix is `ze update network instance red bgp peer 192.0.2.2 prefix`, and each configuration path that a fix names is below `network instance red`. For a copy of the default instance and for a shared plugin, each text is that of today | A fault that ends the whole daemon process ends both, as today for each compiled-in plugin |
| AC-23 | (4f) `red` runs OSPFv2 and OSPFv3 with no `router-id`, next to an OSPF in the default instance | The router ID comes from the interfaces of `red`, the neighbors reach `full`, and the routes are in 1001. An interface of `red` that gets its address late then opens in the OSPF of `red`, and the same event in the default instance changes nothing in `red` (K-20) | A stated `router-id` wins |
| AC-24 | (4g) `red` runs IS-IS on level 1 and 2 with its own `net` | The adjacencies come up on the interfaces of `red`, and the routes are in 1001 | The default instance can use the same system ID, because the two never share a link |
| AC-25 | (4e-2, 4f, 4g) The router starts with SSH in `mgmt`, OSPF in the default instance and in `red`, and an eBGP peer in ten instances | SSH in `mgmt` answers before the first protocol applies. The ten BGP sets apply in one step, and the OSPF engines in one step, one second or more after it. Then one commit changes the BGP block of the ten instances and the OSPF block of the default one: no BGP set waits for another one, the OSPF applies one second or more after the BGP step began, and the commit gets one second for that wait and not ten | Ze makes each device before the first engine applies. A set whose device is lost later waits alone (AC-10) |
| AC-26 | (4e-2) The peer address `192.0.2.2` is in the default instance and in `red`. The BGP of `red` starts second. (a) Both peers have GTSM. (b) Only the peer of the default instance has it. (c) Only the peer of `red` has it. In each case a SYN with a low TTL from `192.0.2.2` arrives in each instance. Then a commit removes the `bgp` block of `red` | The SYN is dropped in an instance whose peer has GTSM. In (b) the same SYN in `red` is not dropped and gets its SYN-ACK, and in (c) the same holds in the default instance. The host route of each GTSM peer is in the table of its instance. After the commit the default instance still drops the SYN in (a) and (b), and keeps its host route | None: a set that stops takes away its own part only |
| AC-27 | (4e-2) Both BGP sets have graceful restart, and the operator runs `request restart`. (a) `restart-time` is 120 in `red` and 0 in the default instance, so only `red` has a record. (b) It is 120 in both. (c) As (b), and the device of `red` is deleted by hand while Ze is down. (d) After (b), Ze stops and starts with no `request restart` | (a) The OPEN of each peer in `red` has the Restart State bit. The OPEN of the default instance has the capability without the bit. (b) Both have the Restart State and Forwarding State bits, and the routes of table 1001 stay in the kernel during the restart. (c) Both have the Restart State bit, and only the default instance has the Forwarding State bit. (d) No OPEN has the Restart State bit | None |
| AC-28 | (4f) `red` holds OSPF with `segment-routing` | The commit is refused, and the message names the path and that segment routing runs in the default instance only | The same block at the top level is accepted |
| AC-29 | (4b) The device of `mgmt` was deleted by hand. A commit moves the SSH server from the default instance into `mgmt`, and changes nothing else. Then the device is back, and the same commit runs again | The first commit is refused and names the SSH server and the device, and SSH still answers in the default instance. The second one moves it | At a start with the same configuration and no device, Ze makes the device first, and the SSH server opens (AC-10) |
| AC-30 | (4a, 4e-2, 4f, 4g) The device of `red` was deleted by hand. A commit adds the block of the child to `red` (`static`, `bgp`, `ospf` or `isis`) and changes nothing else. (a) Nothing has the name `red`. (b) A device of another type has it | (a) Ze makes the device again and puts the interfaces of `red` in it, and the new block works on it. (b) The commit is refused, the message names the instance and the device, and no engine of the new block runs. In both cases the default instance keeps its sessions | None |
| AC-31 | (4a for the plan, 4b for SSH) The device of `mgmt` was deleted by hand. One commit adds a static route to `red`, which moves no interface, and moves the SSH server from the default instance into `mgmt`. (a) Nothing has the name `mgmt`. (b) A device of another type has it | (a) The commit succeeds. Ze makes the device again and puts the interfaces of `mgmt` in it, and then SSH opens in `mgmt` and answers there. (b) The commit is refused, the message names the instance and the device, and SSH still answers in the default instance | A commit that moves SSH only is refused while the device is absent (AC-29) |
| AC-32 | (4e-2) A peer of `red` is bound to `192.0.2.1` on `eth1`, and another peer of `red` to `198.51.100.1` on `eth2`. A peer of the default instance and one of `blue` are bound to their own `192.0.2.1`. One commit (a) moves the address of `red` from `eth1` to `eth2`, (b) changes its prefix length, (c) deletes it, or (d) takes `eth1` with its address out of `red` and puts it in `blue`, whose own `192.0.2.1` the same commit removes | The session of `red` on `192.0.2.1` closes before the address leaves the kernel. In (a) and (b) it comes up again once the address is back, in the same commit. In (c) and (d) it stays down until the address exists in `red` again. In (d) the peer of `blue` stops before its old address leaves, and starts on the new one. The session on `198.51.100.1` and each session of an instance that the case does not name keep their uptime | A service listener and a BFD loop on a moved address are not stopped, as in the default instance (K-19 (5)) |
| AC-33 | (4b) A web server listens on `0.0.0.0` in `mgmt` with no named certificate, and another one on `0.0.0.0` in the default instance | The self-signed certificate that the first one presents names the addresses of `mgmt`, and none of the default instance. The one of the second is as today | None |
| AC-34 | (4e-2 with a configuration; 4e-1 has the same cases in a test that gives the plugin server the block of `red` itself) The peer `192.0.2.2` is in the default instance and in `red`. Each has another BGP `role`, another `restart-time`, and an import chain with a filter of `role` and one of an external plugin that states K-15. The BGP of `red` is added by a commit while the default instance runs. (a) Both sessions come up. (b) `bgp-rs` runs in the default instance only, then in `red` only. (c) The `role` copy of `red` stops, and starts again. (d) A second endpoint that runs the same external plugin is added in `red` | (a) The commit starts a copy of each plugin for `red`, and no copy is refused as a duplicate. The OPEN in each instance has the role and the restart time of that instance only. The OPEN and the routes of a peer are judged by the copies of its instance. (b) The replay to a new peer still runs in the instance that has no `bgp-rs`. (c) The capabilities, commands, filters and routes of the default instance stay, and its session keeps its uptime. (d) The second endpoint is refused at Stage 1, and the message names both endpoints and `red`. All of it is the same with `role` and `gr` in the daemon and forked | A plugin without the statement of K-15 runs in the default instance only (AC-20) |
| AC-35 | (4e-1) (a) A test starts the BGP set of the default instance and one for `red`, each plugin with the same name in both, together with one shared plugin. Then the `role` copy of `red` ends. (b) A router runs a configuration of today, with BGP, OSPF and IS-IS in the default instance | (a) Each copy passes the five stages, and none waits for a copy of the other instance. Each copy knows its instance from the Stage 1 answer. The two sets share no peer, route or capability. The memory budget of BGP grows by the need of the second set, and shrinks by it when that set stops. The copy that ends leaves each entry of the other one. A stop ends each copy once, a dependent before its provider. (b) The plugin names, commands, logs, metrics, messages and apply times are those of before the change, and the existing tests pass with no edit of what they expect | None |
| AC-36 | (4a) `red` holds `redistribute { destination bgp { import as112; } }`, then the same with `kernel`, `l2tp`, `pppoe` and `ipsec` | The commit is refused. The message names the path of the leaf, and says that the source has no route in the table of an instance. That check comes before the one of the destination, so 4a gives this message with no BGP in `red` | The same lines in the top-level `redistribute` are accepted when the block of the source exists, as today, and `static` and `connected` are accepted in `red` once it has the destination |
| AC-37 | (4e-2) `control-plane-protection` is on. `192.0.2.2` is a neighbor in `red` and not in the default instance. It opens a new BGP session in `red`, then one that arrives through the default instance. Then a commit adds the peer `192.0.2.3` to `red`. Then a `trusted-source` opens a connection in each instance | The session in `red` comes up. The packets that arrive through the default instance are dropped and counted. The session of `192.0.2.3` comes up after the commit. The trusted source is accepted in both. A source in `red` that is no neighbor of `red` is dropped, also when it is a neighbor of the default instance | One rate limit holds for the neighbors of all instances (K-16 (5)) |
| AC-38 | (4e-1 in a test, 4e-2 with a configuration) The peer `192.0.2.2` is in the default instance and in `red`, and both have the same warning. The one of `red` recovers. Then the plugin that reported in `red` stops | There are two entries, and the one of `red` names `red`. After the recovery the entry of the default instance is still there. The stop clears the reports of the copy of `red` only | None |
| AC-39 | (4a for the form, 4e-2 for BGP) BGP runs in the default instance and in `red`, both with a peer `192.0.2.2`. The operator runs `create network instance red bgp peer` for a new peer, `update network instance red bgp peer 192.0.2.2 prefix`, `monitor network instance red bgp`, then `delete network instance red bgp peer` for the new peer | The new peer runs in `red` only, until the delete. The new limits are in the draft below `network instance red bgp`, and wait for a commit as the bare command does. The monitor shows the peers of `red` only. The default instance has no change in its peers, its draft and its sessions | Each bare command answers for the default instance |

The companion spec has the criteria of the listeners: its AC-1 to AC-10 belong to child 4b.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Gives a customer VRF a default route | config -> static -> Loc-RIB 1001 -> kernel | `ni-static` |
| 2 | Adds a BGP customer with BFD to a VRF | config -> BGP set of `red` -> socket on `red` -> RIB -> table 1001 | `ni-basic`, interop `ni-bgp-frr` |
| 3 | Moves the management of the router into a VRF | listeners and clients bound to `mgmt` | `vrf-mgmt-listener`, `ni-clients` |
| 4 | Asks for the state of one VRF | dispatcher -> engine set of the instance | `ni-cli` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestNestedInstanceConfigDelivery` | AC-1, AC-11, K-1: own block, table and interfaces, and no other block | |
| `TestPerInstanceProtocolPluginNames` | AC-1, K-4: the pair stays two values | |
| `TestInstanceNeedIndependentOfInitOrder` | K-3 | |
| `TestDataPlaneVerdictListNestedWiring` | AC-4 | |
| `TestDataPlaneStartRefusesInstanceBlock` | AC-4, K-14 | |
| `TestInstanceCommandUsesBareAuthorization` | AC-13 | |
| `TestInstanceCommandRefusedWithoutSupport` | AC-14 | |
| `TestRedistributionStaysInTable` | AC-21 | |
| `TestRedistributionConsumerPerTable` | AC-21, K-9 (1): two consumers of one name, registered in both orders, and two BGP consumers that the `redistribute` plugin builds from one factory | |
| `TestRedistributionMainTableIsOneTable` | K-9 (2): each producer of `### Producers of redistribution events` sends 254 for the main table, and a route with table 0 is dropped and reported | |
| `TestConnectedEmitsInstanceTables` | K-9 (2): the connected prefixes of `red` are emitted and replayed with table 1001 | |
| `TestOriginAdmissionTableIsMainTable` | K-9 (2), census row `snapshot.table`: a main-table route is accepted and withdrawn with table 254 | |
| `TestReplayTargetsPeerOfInstance` | AC-21, K-9 (1): one peer address in two instances | |
| `TestLostDevicePlansPlaceInterfaces` | AC-31, AC-30, K-10 (4), 4a: a commit under `network` moves no interface. With the device absent, the plan has `place-interfaces` and `configure-interfaces`, and both are before the management boundary. A device of another type, or with another table, gives the same plan. With the device there, the plan has neither. The same with a configuration that has no `ethernet` entry. A list of the devices that fails, and a backend that is not ready, refuse the commit. A configuration that comes back with another backend plans `configure-interfaces` and no `place-interfaces` | |
| `TestBlockCommitMakesLostDevice` | AC-30, K-10 (4): the device is deleted by hand, and `place-interfaces` makes it again and puts its interfaces in it | |
| `TestInstanceEngineAppliesAfterInterfaces` | AC-30, K-10 (4): a commit that adds only a block to `red` applies the interface component first, then the engine, for an engine that runs and for one that the commit starts, with no top-level block of the protocol. 4a has it for `static`, and 4e-2, 4f and 4g add their protocol | |
| `TestLocalOriginASPerTable` | AC-21, K-9 (3) | |
| `TestGTSMRulesJudgeOneInstance` | AC-26, RFC5082-3-4: one address in two instances with GTSM in one, both ways round, over a real kernel. The rules of the two have two names, and the doctor names the right one when one is missing (K-16 (4)) | |
| `TestRestartMarkerServesEachSet` | AC-27, K-17, RFC4724-4.1-4, RFC4724-4.2-6: one prepare and one consume for all sets, a set without a part, and the 1001 tables of the largest router | |
| `TestForwardingStatePerInstance` | AC-27 case (c), K-17 (4) | |
| `TestInjectWireRoutePerTable` | AC-5 | |
| `TestRouteMetricsPerTable` | AC-6 | |
| `TestShowRIBRPFAnswersInstanceTable` | AC-7 | |
| `TestBGPChecksRunForInstanceBlocks` | AC-20, R-1: each BGP refusal in both places | |
| `TestPluginWithoutInstanceSupportRefused` | AC-20, K-15: compiled-in and external. 4e-1 has the statement, and that such a plugin gets no copy for `red`. 4e-2 has the refusal at commit | |
| `TestTwoBGPSetsShareNoState` | AC-1, AC-22, R-2 | |
| `TestPluginCopyPerInstance` | AC-34, K-5: `role` and `gr` in the default instance and in `red`, with one peer address and different values. Both copies pass Stage 1, and each OPEN has the values of its own instance. The OPEN and the routes go to the copy of the instance. In the daemon and forked | |
| `TestSecondEndpointInOneInstanceRefused` | AC-34 (d), K-5 (2): the refusal of today, in the default instance and in `red`. Two owners of one capability code and selector in one instance are refused, and in two instances they are not | |
| `TestPluginLookupsAskAnInstance` | AC-34, `### Places that find a plugin by its name`: one case for each row that changes. A copy that ends leaves the entries of the other one, and a name that only the default instance has is not found from `red` | |
| `TestTwoCopiesOfOneNameBothHandshake` | AC-35, A-1: two copies with one name in two instances, each with a provider that also has a copy in both, and one shared provider. Both copies finish the five stages. Each one waits for the provider of its own instance and for the shared one, and for no other. The order of a stop holds both copies. A reload that removes `red` stops only its copies. Compiled-in and external, where each copy connects with its own token (4e-1) | |
| `TestConfigSectionNamesItsInstance` | K-1: a plugin whose path crosses the list gets one section for each instance in `configure`, `config-verify` and `config-apply`, with the instance, the table and the interfaces. The section of the default instance has the bytes of today, and two sections with one root and one instance are refused (4a) | |
| `TestIRRInterestPerInstance` | The IRR filter of two instances asks for different lists, and the owner keeps both | |
| `TestRoutingApplyOrderWithInstances` | AC-25, K-13: a start, and a live commit that changes the BGP of ten instances and one OSPF. No wait between the ten, one second before the OSPF, and the allowance counts two steps. Two protocols with one distance do not mix their sets, and each is a step. 4e-1 has it for BGP, and 4f and 4g add their protocol | |
| `TestDisturbedAddressStaysInItsInstance` | AC-32, K-19: one address and one peer name in two instances, the four cases of AC-32, a change of `table`, a peer with no stated local address, and a `listener-ready` of another instance that ends no wait | |
| `TestReactorReadsAddressesOfItsInstance` | K-20: the address watch, the common-subnet check and the aggregate next hop in `red` see the addresses of `red`, and those of the default instance are not changed by them (4e-2) | |
| `TestWebCertificateNamesInstanceAddresses` | AC-33, K-20 | |
| `TestClientSessionFollowsInstance` | AC-18: one case for each client. 4d has the static next hop, 4e-2 adds the BGP peer, and 4f the OSPF interface | |
| `TestInstanceFormForEachVerb` | AC-39, K-7: a command of a test plugin under each verb, and one that streams, reach their owner with the instance, and the bare form with none. The dispatcher has no list of verbs (4a). The BGP commands in `red`, and the draft path that `update` writes (4e-2) | |
| `TestRedistributeSourceWithoutInstanceRouteRefused` | AC-36, K-9 (4): each registered source, in an instance and at the top level. A source that states nothing is refused in an instance (4a) | |
| `TestUpdateRouteReachesItsInstance` | K-5 (1): one peer address in two instances. A copy reaches its own set, and is refused when it names another one. A shared plugin reaches the one that it names, and the default one with no name (4e-1) | |
| `TestSharedPluginAsksForEveryInstance` | K-5 (5): a plugin that does not ask gets no event of `red`, also with one peer address in both. One that asks gets both, with the instance in the typed, the JSON and the text form. An event of the default instance has the bytes of today. A copy that asks is refused (4e-1) | |
| `TestCommitParticipantIsInstanceAndName` | K-18: two copies with one name verify and apply in one commit. The answer of `red` does not count for the default instance, an operation belongs to the copy that was asked, and a block of `red` that no copy applies fails the coverage check (4e-1) | |
| `TestReportNamesItsInstance` | AC-38: `192.0.2.2` in both instances, and one recovers. `ClearSource` of the copy of `red` leaves the entries of the default instance (4e-1) | |
| `TestBufferBudgetIsSumOfSets` | AC-35 (a), K-6: a second reactor with one peer starts, and the budget grows. The bytes in use stay counted. It adds a peer, then stops, and the budget follows (4e-1) | |
| `TestPrintedCommandNamesInstance` | AC-22, `### Places that find a plugin by its name`, "Printed commands and paths": each producer of that row for a copy of `red`, for one of the default instance and for a shared plugin (4e-2) | |
| `TestCoppJudgesOneInstance` | AC-37, K-16 (5), over a real kernel: a neighbor in one instance and not in the other, both ways round, a trusted source, and a peer that a commit adds. IPv4 and IPv6 (4e-2) | |
| `TestOSPFFollowsAddressesOfItsInstance` | AC-23, K-20: `instance-addr-added` with the table of `red` opens the interface, and `addr-added` or the event of another table does not. The same for a removal (4f) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `table-id` of `route-metrics` and `inject-wire-route` | 254, 1000 to 1999 | 1999 | 999, and 0 for absent | 2000 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-static` | `test/plugin/ni-static.ci` | AC-8, AC-9, AC-10, AC-11, AC-30 | |
| `ni-cli` | `test/plugin/ni-cli.ci` | AC-7, AC-12, AC-13, AC-14, AC-36 (4a). Of AC-2 and AC-39 it proves the form only: the command reaches its owner in `red`, and the bare one stays on the default instance | |
| `vrf-mgmt-listener` | `test/plugin/vrf-mgmt-listener.ci` | AC-10 for the listeners, AC-15, AC-16, AC-29, AC-31, AC-33, and the criteria of the companion spec that need a running router | |
| `vrf-listener-missing` | `test/parse/vrf-listener-missing.ci` | AC-3 and AC-4 of the companion spec: a name that no instance has is refused from the configuration alone, so the test starts no router | |
| `ni-clients` | `test/plugin/ni-clients.ci` | AC-3, AC-10 for the clients, AC-17 | |
| `ni-bfd-clients` | `test/plugin/ni-bfd-clients.ci` | AC-10 for the BFD sessions. AC-18: the static next hop (4d), then the BGP peer (4e-2) and the OSPF interface (4f) | |
| `ni-basic` | `test/plugin/ni-basic.ci` | AC-1, AC-2, AC-10 for BGP, AC-11 for the rows of the copies, AC-19, AC-20, AC-21, AC-22, AC-25, AC-26, AC-27, AC-30, AC-34, AC-37, AC-38, AC-39. AC-28 is in `ni-ospf` | |
| `ni-bgp-route-tables` | `test/plugin/ni-bgp-route-tables.ci` | AC-5, AC-6, with the BGP RIB in the daemon and forked | |
| `ni-address-move` | `test/reload/ni-address-move.ci` | AC-32 | |
| `ni-ospf` | `test/plugin/ni-ospf.ci` | AC-1, AC-10, AC-21 and AC-25 for OSPF, AC-23, AC-28, AC-30 | |
| `ni-isis` | `test/plugin/ni-isis.ci` | AC-1, AC-10, AC-21 and AC-25 for IS-IS, AC-24, AC-30 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ni-bgp-frr` | `test/interop/scenarios/` | FRR | Same peer address in two instances, with MD5 keys that differ, and BFD (AC-2, AC-18, A-2) | |
| `ni-ospf-frr` | `test/interop/scenarios/` | FRR | OSPFv2 and OSPFv3 in an instance (AC-23, A-3) | |
| `ni-isis-frr` | `test/interop/scenarios/` | FRR | IS-IS in an instance (AC-24, A-3) | |

## Subsystems changed
- `internal/component/config` - path through a list, checks for each entry, data plane verdict, consumers of redistribution by table, refusal of a source with no route in an instance (4a); zone check of a syslog host (4c); apply order in steps, order of the rollback answers, participants by instance and name (4e-1); layout of the restart marker, the instance of an address and a peer in a plan, the BGP neighbors of each instance for CoPP (4e-2)
- `internal/component/plugin` - needs, the instance of a section, command routing for each verb (4a); the key of instance and name for each lookup, the graph of the start and the stop, coordinator scope, steps of a start, the instance of `update-route` and of an event (4e-1); one engine set for each block, disturbed addresses of each instance, the instance in the list of running plugins and in a printed fix (4e-2)
- `internal/core/report` - the instance in the key of an entry (4e-1), and in the output (4e-2)
- `internal/plugins/copp` - the neighbors of each instance (4e-2)
- `internal/component/doctor` - the instance form in a printed fix (4e-2)
- `internal/core/bgp` - the holders of the BGP state for other plugins, one value for each instance (4e-1)
- `internal/core/statestore` - the grant of a key that has an instance (4e-1, 4f)
- `pkg/plugin` - instance on `execute-command` and on a section (4a); the Stage 1 statement, the instance in the Stage 1 answer, the batch validator of each instance, the instance on `update-route`, on an event of a peer and on the owner of an operation, the statement that a plugin asks for every instance (4e-1); table on `route-metrics` and `inject-wire-route`, instance on `config-operation-decompose`, on a resource and on a wait (4e-2)
- `internal/core/ipc` - the YANG of these RPCs (4a, 4e-1, 4e-2)
- `internal/core/network` - the addresses of a named instance (4e-2)
- `internal/core/selfcert` - the names of a web listener in an instance (4b)
- `internal/core/sourceaccess` - the lockout check knows that a service can listen in an instance (4b)
- `internal/component/web` - the route page names the instance of each table (4a)
- `internal/component/support` - the route file of the bundle names the instance of each table (4a)
- `internal/component/mtu` - `show mtu` looks a route up in the table of an instance, and probes from its device (4a)
- `internal/core/probe` - a probe socket and the read of the cached path MTU take a device (4a)
- `internal/plugins/ddos` - an address of a named instance is local (4a)
- `internal/plugins/networkinstance` - the command prefix (4a)
- `internal/core/networkinstance` - interfaces of each block (4a)
- `internal/core/vrfnet` - the follower of the device (4a)
- `internal/plugins/static` - routes of an instance (4a)
- `internal/plugins/redistribute` - consumers of one table, and one BGP consumer for each table that has a BGP (4a); the peers of every instance, and replay by instance and peer (4e-2)
- `internal/component/sysrib` - `show rib rpf` of an instance (4a)
- `internal/component/iface` - table of the route list, the lookup and the local address check (4a); reads all of `network`, also a block of a protocol (4a); the plan makes a lost device again (4a); lockout check (4b); address operations name their instance (4e-2)
- `cmd/ze/hub` - listeners by instance and address (4b)
- `internal/component/radius` - instance of each server (4c)
- `internal/component/tacacs` - instance of each server (4c)
- `internal/plugins/ntp` - instance of each server (4c)
- `internal/core/slogutil` - instance of each syslog host (4c)
- `internal/component/resolve` - instance of the DNS and IRR servers (4c)
- `internal/plugins/dnsresolver` - instance of each forward server (4c)
- `internal/component/bfd` - rename, sessions of clients (4d)
- `internal/component/bgp` - the table of each redistribution event (4a); RPKI and BMP as clients (4c); groupings, and the state of one set in place of the state of the process (4e-1); the block, sockets, RIB by table (4e-2)
- `internal/component/gtsm` - peers, rules and host routes of each instance (4e-2)
- `internal/core/rib` - the origin AS of each table (4a)
- `internal/plugins/connected` - the table of each event, and the prefixes of the instances (4a)
- `internal/plugins/kernel` - the table of each event (4a)
- `internal/plugins/as112` - the table of each event (4a)
- `internal/component/l2tp` - the table of each event, L2TP and PPPoE (4a)
- `internal/component/ike` - the table of each event (4a)
- `internal/core/redistevents` - a route with table 0 states no table (4a)
- `internal/test/plugins` - the table of each event of the test producers (4a)
- `internal/plugins/ospf` - the table of each event (4a); engine for each instance (4f)
- `internal/plugins/isis` - the table of each event (4a); engine for each instance (4g)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Each owner's `yang/`: an augment of `/network/instance`, and the leaf on service and client entries |
| YANG validation constraints | Yes | `network-instance-name` for each leaf that names an instance |
| YANG custom validators | Yes | The BGP checks run for each block (4e-2) |
| CLI commands/flags | Yes | `<verb> network instance <name>` for each verb (K-7) |
| CLI grammar (keyword before value) | Yes | The ruled form of `command-namespacing.md` |
| Editor autocomplete | Yes | Comes with the grouping; the instance name completes from the reference source of Phase 3 |
| Functional test for new RPC/API | Yes | `ni-bgp-route-tables` |
| Pipe completeness | Yes | The inner command keeps its own pipes |
| Env var registration | Yes | None registered here. The instance of a listener or of a syslog host is set by the variable made from its path, which `spec-env-cli-layering-and-system-log.md` builds with its command-line option |
| Doctor check for runtime dependencies | Yes | An engine, listener or client that waits for its device |
| Doctor code per problem class | Yes | One code for each class: waiting for the device, bind refused, engine set failed. Names in each child |
| Prometheus counters/metrics | Yes | Label `network_instance` on the metrics of each engine (proposal P-5) |
| BGP family surface (new SAFI / capability / attribute) | No | No new family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md`, `features/bfd-liveness-detection.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `docs/guide/cli.md`, `docs/guide/authorization.md`, `docs/architecture/cli/command-namespacing.md`, `docs/architecture/cli/command-completion.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/api/json-format.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`, `docs/features/plugins.md` |
| 6 | Has a user guide page? | Yes | Each `docs/guide/` and `docs/features/` page of `### Public Pages` |
| 7 | Wire format changed? | No | No protocol packet changes |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/plugin-development/handlers.md`, `docs/plugin-development/README.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The protocols keep their behavior |
| 10 | Test infrastructure changed? | No | The existing suites run the tests |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `### Public Pages` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/plugin/plugin-system.md`, `docs/architecture/hub-architecture.md`, `docs/architecture/bgp/README.md`, `docs/architecture/bfd.md`, `docs/architecture/static-routes.md`, `docs/architecture/forked-route-install.md`, `docs/architecture/gtsm.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/bgp/interface-event-reactions.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/route-selection.md`, `docs/architecture/web-interface.md`, `docs/architecture/iface/management.md`, `docs/architecture/irr-owner.md`, `docs/architecture/traffic/cp-survival-2-copp-port179.md`, `docs/architecture/forward-congestion-pool.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/core-design.md`, `docs/architecture/plugin/plugin-relationships.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/architecture.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/bgp/filter-irr.md`, `docs/architecture/meta/role.md`, `docs/architecture/update-building.md`, `docs/architecture/diagnostics/path-mtu.md`, `docs/architecture/ospf/ospf-3-ip-transport.md`, `docs/architecture/ospf/ospf-4-component-config.md`, `docs/architecture/ospf/ospf-10-as-external-asbr.md`, the eight IS-IS pages of `### Documents departed from`, `docs/features/interfaces.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md`, `docs/guide/status.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Each child runs `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The BFD examples with `vrf` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/bfd-liveness-detection.md` | Protocols, static and services run in the default instance only | each child |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/network-instances.md` | The list "What runs in the default instance only", the services that answer there only, the refusals, the listener on `0.0.0.0`, and `vrf red` | each child |
| User documentation | `docs/guide/static-routes.md` | "Static routes work in the default instance only", the redistribution of non-default tables, the import filters, and `table` in `show rib static` | 4a |
| User documentation | `docs/guide/configuration.md` | The protocols and services run in the instance `default`. A redistribution rule moves routes inside one instance (4a). `ze.web.listen` and its siblings replace the address and the port, keep the instance, and do nothing with servers in two instances (AC-16, P-13; 4b) | 4a, 4b |
| User documentation | `docs/guide/redistribution.md` | A rule belongs to one instance, and has no word on the others | 4a |
| User documentation | `docs/guide/bfd.md` | The word `vrf` in the configuration, the JSON, the sort order, the metric label and the examples, as C-3 decides | 4d |
| User documentation | `docs/guide/tacacs.md` | "TACACS+ has no VRF setting" | 4c |
| User documentation | `docs/guide/radius.md`, `docs/guide/logging.md` | No word on the instance of a server | 4c |
| User documentation | `docs/guide/command-reference.md`, `docs/guide/cli.md` | The rows of `show rib static` (4a). `request plugin restart` "offers every configured plugin", and `show system subsystem list` has no instance (4e-2) | 4a, 4e-2 |
| User documentation | `docs/guide/command-catalogue.md` | Its commands have no instance form. The page is generated from the help of the commands, so the child regenerates it | 4a, 4e-2 |
| User documentation | `docs/guide/plugins.md`, `docs/features/plugins.md` | A claim holds for the daemon (4e-1). The restart command starts any plugin that is down (4e-2). Only a main-table static route uses the Loc-RIB (4a) | 4a, 4e-1, 4e-2 |
| User documentation | `docs/guide/authorization.md` | The entry with `regex true` does not say whether it covers the instance form, or how to write an entry for one instance (K-8, AC-13) | 4a |
| User documentation | `docs/guide/as112.md` | An import of `as112` in a named instance is refused, and its routes go to the peers of the default instance. The same holds for `kernel`, `l2tp`, `pppoe` and `ipsec` (K-9 (4), AC-36) | 4a |
| User documentation | `docs/features/dns-resolver.md` | The router "runs in the default instance": the reason of this rule changes, and the rule stays | 4c |
| User documentation | `docs/guide/bgp-peering.md` | Peers exist in the default instance only | 4e-2 |
| User documentation | `docs/guide/bmp.md` | A collector can name an instance (4c). The routes that BMP reports stay those of the default instance (C-1), and Ze has more than one Loc-RIB (4e-2) | 4c, 4e-2 |
| User documentation | `docs/guide/rpki.md` | A cache server can name an instance (4c). The peers of each instance get the validation (4e-2) | 4c, 4e-2 |
| User documentation | `docs/guide/firewall.md` | The neighbors and the drop of CoPP are those of each instance. The rate is one, and the trusted sources hold everywhere | 4e-2 |
| User documentation | `docs/guide/mrt-analysis.md` | "records messages from every peer": of the default instance only (P-14) | 4e-2 |
| User documentation | `docs/guide/bgp-role.md` | The filter is in "every peer's export list": of the peers of one instance | 4e-2 |
| User documentation | `docs/guide/graceful-restart.md` | One Restart State and one Forwarding State for the router, where each instance has its own answer (K-17). The restart command of `gr` | 4e-2 |
| User documentation | `docs/guide/operational-reports.md`, `docs/guide/health-checks.md` | A peer address does not name one peer, and the fixes have no instance form | 4e-2 |
| User documentation | `docs/guide/ospf.md` | "OSPF runs in the default instance only" | 4f |
| User documentation | `docs/guide/isis.md` | IS-IS runs in the default instance only | 4g |
| Plugin documentation (`docs/plugin-development/`) | `protocol.md` | The fields of a section (4a). The empty peer list and the new field of `update-route`, the fields of a peer event, and the statement that asks for the events of every instance (4e-1). The decompose request, and the table of `inject-wire-route` and `route-metrics` (4e-2) | 4a, 4e-1, 4e-2 |
| Plugin documentation | `handlers.md` | The comments find a section by its root alone, and the instance is part of it | 4a |
| Plugin documentation | `README.md` | "The token is bound to the plugin name": to the instance and the name | 4e-1 |
| Plugin documentation | `metrics.md` | The label `network_instance` (P-5), and a gauge of the process that needs one value for each instance | 4e-2, 4f, 4g |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/guides/index.md` | Names network instances; read it for the scope | 4a, 4e-2 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | all three | VRF support for each protocol | 4a, 4e-2, 4f, 4g |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `bfd.md`, `cli.md`, `command-reference.md`, `comparison.md`, `configuration-reference.md` | Follow the pages above | wiki sync |

## Design presentation

### What changes

The operator writes the static routes and the protocols of a VRF inside its `network { instance <name> }` block, with the words of the top level. The services and the clients of the router stay where they are today, and each entry can name an instance. The commands of a VRF are the usual ones, with `network instance <name>` after the verb: `show bgp peer` becomes `show network instance red bgp peer`. Each VRF has its own BGP, OSPF and IS-IS engine with its own peers, routes and table, so two customers can use the same addresses. A bare command and a block without an instance keep the default instance.

The leaves, commands, outputs and messages below are the design. None exists today, except where the text says so.

### Before and after

**1. A customer VRF with a static default route (4a).** Today the `static` block is refused: `instance` knows only `table` and `interface`.

```text
interface {
    ethernet eth1 { unit 0 { ipv4 { address [ 192.0.2.1/24 ] } } }
}
network {
    instance red {
        table 1001;
        interface [ eth1 ];
        static {
            route 0.0.0.0/0 {
                next { hop 192.0.2.254 { interface eth1; } }
            }
        }
    }
}
```

`static` holds `route` directly, as it does in `routing { table <name> { static { route ... } } }` today.

**2. The same VRF with a second route, two BGP customers and BFD (4d, 4e-2).** The default instance can have a peer with the same address.

```text
bfd {
    enabled true;
    profile fast { }
}
network {
    instance red {
        table 1001;
        interface [ eth1 ];
        static {
            route 0.0.0.0/0 {
                next { hop 192.0.2.254 { interface eth1; } }
            }
            route 203.0.113.0/24 { blackhole { } }
        }
        bgp {
            router-id 192.0.2.1;
            session { asn { local 65000; } }
            peer customer-a {
                connection {
                    local { ip 192.0.2.1; }
                    remote { ip 192.0.2.2; }
                    bfd { profile fast; }
                }
                session {
                    asn { remote 65010; }
                    family { ipv4/unicast { prefix { maximum 1000; } } }
                }
                filter { import { final accept; } export { final accept; } }
            }
            peer customer-b {
                connection {
                    local { ip 192.0.2.1; }
                    remote { ip 192.0.2.3; }
                }
                session {
                    asn { remote 65020; }
                    family { ipv4/unicast { prefix { maximum 1000; } } }
                }
                filter { import { final accept; } export { final accept; } }
            }
        }
        redistribute {
            destination bgp { import static; }
        }
    }
}
```

`router-id` and the local AS are written in the block. Nothing comes from the top-level `bgp`. `filter` is there because an eBGP peer with no policy exchanges no routes (RFC 8212), as at the top level. The BFD session runs in `red`, because the peer does. `profile`, filters and `policy` groups are global, and the block uses them by name. The place of `redistribute` is choice C-2.

**3. A management VRF (4b, 4c).**

```text
network {
    instance mgmt {
        table 1000;
        interface [ eth0 ];
        static { route 0.0.0.0/0 { next { hop 10.0.0.254 { } } } }
    }
}
environment {
    ssh {
        enabled true;
        server mgmt { ip 0.0.0.0; port 22; network-instance mgmt; }
    }
    web {
        enabled true;
        server mgmt { ip 10.0.0.1; port 8443; network-instance mgmt; }
    }
    ntp {
        enabled true;
        server time1 { address 10.0.0.20; source-address auto; network-instance mgmt; }
    }
}
system {
    authentication {
        radius {
            server 10.0.0.10 { port 1812; key "secret"; source-address auto; network-instance mgmt; }
        }
    }
    log {
        syslog {
            enabled true;
            host 10.0.0.30 {
                port 514;
                source-address auto;
                network-instance mgmt;
            }
        }
    }
}
```

`0.0.0.0` in `mgmt` is each address of `mgmt`, and no other. The `system { log }` block, with several syslog hosts, comes from `spec-env-cli-layering-and-system-log.md`, by your rulings of 2026-12-24. That spec lands before 4c, and 4c adds `network-instance` to each `host`. `source-address` comes from `spec-outbound-source-address-explicit.md`, which lands first. With `auto`, the operating system chooses the address.

**4. Commands (4a, 4e-2).** They run on the `red` of example 2. The keys are those of the bare command.

```text
ze> show network instance red rib static | select prefix next-hop interface selected table
prefix           next-hop      interface   selected   table
0.0.0.0/0        192.0.2.254   eth1        true       red
203.0.113.0/24                             true       red

ze> show network instance red bgp peer | select name address remote-as state
name         address     remote-as   state
customer-a   192.0.2.2   65010       established
customer-b   192.0.2.3   65020       established

ze> show network instance red rib rpf family ipv4/unicast address 172.16.0.1
source           172.16.0.1
family           ipv4/unicast
found            true
matched-prefix   0.0.0.0/0
next-hop         192.0.2.254
distance         10
metric           0

ze> request network instance red peer 192.0.2.2 teardown 4

ze> show bfd | select peer network-instance state profile
peer        network-instance   state   profile
192.0.2.2   red                up      fast
192.0.2.2   default            up      fast
```

`show bfd` lists all instances with a column, as `show rib connected` does today. The name of the column is choice C-3. The rows of `show rib` have a `table` key today, and it is empty for a route of an instance. 4a writes the instance name there, as `show rib connected` does.

**5. Refusals.** Each is refused at commit, and the last line is the fix.

| The operator writes | The answer |
|---------------------|-----------|
| `instance red { bgp { bmp { ... } } }` | `network instance red bgp bmp: BMP runs in the default instance only` / `fix: delete network instance red bgp bmp` |
| a peer of `red` that names the plugin `my-filter`, which does not declare support | `network instance red bgp peer customer-a process my-filter: the plugin runs in the default instance only` / `fix: delete network instance red bgp peer customer-a process my-filter` |
| `instance red { ldp { ... } }` | `network instance red ldp: LDP runs in the default instance only` / `fix: delete network instance red ldp` |
| `instance red { bgp { } }` with no router ID | `network instance red bgp router-id: missing, and every peer needs one` / `fix: set network instance red bgp router-id <address>` |
| an OSPF interface `eth2` in `red`, and `eth2` is not in `red` | `network instance red ospf interface eth2: the interface is in the default instance` / `fix: set network instance red interface eth2` |
| `instance red { redistribute { destination bgp { import as112; } } }` | `network instance red redistribute destination bgp import as112: as112 has no route in the table of a network instance` / `fix: delete network instance red redistribute destination bgp import as112` |
| `server mgmt { network-instance mgnt; }` | `environment ssh server mgmt: no network instance has the name mgnt` / `fix: set environment ssh server mgmt network-instance mgmt` |
| `show network instance red ldp` | `show ldp has no answer for a network instance` / `fix: show ldp` |
| `show network instance green bgp` | `no network instance has the name green` / `fix: show network instance` |
| `bfd { single-hop-session 192.0.2.2 { vrf red; } }`, with choice C-3 (b) | The refusal that each unknown word gets, with the words that the entry accepts, `network-instance` among them. Ze recognizes no former word, by the rulings of 2026-11-30 and 2026-12-13 |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One BGP process and one set of BGP plugins for all instances, with the instance on each message | The ruling of 2026-12-21 asks for separate instances of the protocols. The plugin messages also name a peer by address alone, so each plugin, those of other people too, would need the instance to be correct |
| A name such as `bgp-red` for the plugin of an instance | It can clash with a real plugin name, and each reader would have to split it. The pair is two values |
| Give each protocol all of `network` | Works today with no change, and gives OSPF the BGP passwords, and each protocol a commit for each change of another |
| A second copy of the protocol YANG for the instance | Refused by `yang-config-design.md` and by `./le yang duplicates check` |
| Take `router-id` and the AS from the default instance when they are missing | A hidden value. FRR takes neither from the default VRF ("Facts" of `command-namespacing.md`) |
| Static routes of an instance in the form `static { table default { route } }` | `default` would name another table than it says |
| A forwarder that sends any command to any plugin with the instance | A command that ignores the instance would answer for the default one, and the operator would not know |
| A start that leaves out one block of an instance on the wrong data plane | Static routes and the protocols hold the start by ruling, and the rest of `red` would forward without what the operator wrote |

### Documents departed from

No ruling is departed from. The pages below describe the state of today, and the child that changes the behavior changes the page:

| Page | It says today | After | Child |
|------|---------------|-------|-------|
| `docs/architecture/plugin/plugin-system.md` | "Two commands on the plugin noun": the participants of a transaction pass no implementation, "because a running process is matched by name alone" | The caller gives the implementation and the instance of each participant, because `red` has a participant with the same name (K-18) | 4e-1 |
| `docs/architecture/bfd.md` | "Session lookup": the key of a session is `(peer, vrf, mode, interface)` | With C-3 (b), the key has `network-instance` in place of `vrf`. With C-3 (a) nothing changes | 4d |
| `docs/architecture/config/syntax.md` | A `single-hop-session` with `vrf red` "is refused on an interface outside `red`" | With C-3 (b), the entry says `network-instance red`, and the refusal stays. With C-3 (a) nothing changes | 4d |
| `docs/architecture/api/process-protocol.md` | The fix of `doctor-plugin-stopped`, and the reason of a peer that waits for a plugin, are `ze request plugin restart <name>` | For a copy of `red`, both are `ze request network instance red plugin restart <name>` (AC-22). For the default instance and a shared plugin nothing changes | 4e-2 |
| `docs/architecture/rib/unified-locrib.md` | "A static route enters only when it is in the MAIN table." | A static route of an instance enters the Loc-RIB of its table too. A route of a `routing table` is still written directly | 4a |
| `docs/architecture/cli/command-namespacing.md` | "Because the protocols and services of Ze run in the default instance only." | They run in each instance that has their block | 4a to 4g |
| `docs/architecture/static-routes.md` | "Routes in a non-default table are not redistributed into BGP" | True for a `routing table`. A route in the table of an instance goes to the consumers of that instance | 4a |
| `docs/architecture/forked-route-install.md`, `docs/architecture/api/process-protocol.md` | The metrics answer "for the main table alone" | They answer for the table that the request names | 4e-2 |
| `docs/architecture/route-selection.md` | BGP looks a next hop up "in the main route table alone" | In the table of its instance | 4e-2 |
| `docs/architecture/bfd.md` | "routes name no VRF, so their sessions run in the default instance, whose loops" the worker never touches | The sessions follow the instance of the client, and the client asks again when the loop is replaced, as the page already demands | 4d |
| `docs/architecture/gtsm.md` | "One reactor at a time publishes" | One publisher for the reactors of all instances (K-16) | 4e-2 |
| `docs/architecture/gtsm.md` | A link-local peer in a VRF does not exist, because "BGP runs in the default network instance only" | The BGP of an instance can have one, and its rule matches the VRF device | 4e-2 |
| `docs/architecture/gtsm.md` | The GTSM host routes are found "by destination, in the main table" | In the table of the instance of the peer | 4e-2 |
| `docs/architecture/gtsm.md` | "Static peer terms" come first in `ze_gtsm`, "followed by ranges ordered by `narrowestFirst`" | The rules of the named instances, one accept for a packet from a VRF device, then the rules of the default instance. The order of today holds inside each part | 4e-2 |
| `docs/architecture/gtsm.md` | "Entry point": BGP publishes one empty set when it stops while the daemon runs on | A set that stops withdraws its own part. The parts of the other instances stay | 4e-2 |
| `docs/architecture/gtsm.md` | "Routes of an earlier run": the first publication "reads every main-table route tagged `rtproto.GTSM`" | It reads the main table and the table of each instance | 4e-2 |
| `docs/architecture/gtsm.md` | "What a stop leaves": "A reload that removes `bgp` from a running daemon removes both", the host routes and the table | It removes the part of the set that lost its block. The table goes with the last part, and a router with `bgp` in an instance only runs BGP | 4e-2 |
| `docs/architecture/gtsm.md` | "Doctor checks and diagnostic codes": the fix commands name `table main` | They name the table of the instance that the route is in | 4e-2 |
| `docs/architecture/gtsm.md` | "Rules of a group with a local address", "Names": the name of a rule comes from the address, the port and the interface | The name of a rule of a named instance also has the instance. A rule of the default instance keeps its name (K-16 (4)) | 4e-2 |
| `docs/architecture/api/process-protocol.md` | "A second endpoint running the same plugin, when the plugin declares filters or insertions, is refused at its Stage 1 naming both endpoints" | That holds inside one instance. The copy for another instance is no second endpoint, and a filter reference is looked up in the instance of its peer (K-5) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "two candidate owners claiming the same code and selector are refused" | That holds inside one instance. The capabilities of two instances are held apart (K-5) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "Forked route install": a batch goes to "the process that registered" `batch-validate`, and "Command registration refuses a second owner of the same path" | It goes to the copy in the instance of the caller. The refusal holds inside one instance (K-7) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "Filter Insertion": an `any-peer` member lands on "every peer's export list", and a member goes into the lists of "every peer whose" configuration meets the condition | Every peer of the instance of the copy, and the condition is met by a peer of that instance (K-5) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "OPEN Validation": `wants-validate-open` makes the process an observer "for every peer" | For every peer of its instance (K-5) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "5-Stage Startup Protocol": "Each configured name has one restart controller", and the current process, the stop bound and the cleanup are found by that name | Each pair of instance and name has one, and the pair is the key of the others (K-5 (4)) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "Tier-Ordered Startup": "Each edge expands to every selected alias of its target implementation", in one "process-label graph", and a reload checks the "configured-name" | To the copies of its own instance and to the shared plugins. The label of the graph and the check of a reload have the instance and the name | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "Mode 2", "A refused connect-back" and "External Plugins": the token and the waiter are bound to the name | They are bound to the pair, so the token says which copy connects | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "Subscription Namespace": `"*"` or an empty `peers` list "selects all peers" | All peers of the event scope of the subscriber, which is its instance (K-5) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | The Stage 1 answer carries `plugin-name`, "the configured instance name" | It also carries `network-instance`, and the page calls the other one the name of the process (K-4) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | A declaration, a family, a provider or an alias has one plugin as owner, and a second one is refused | The copies of one plugin are one owner when they declare the same. A capability or a family of a copy goes into the OPEN messages of its instance, and a plugin loads for a family when none of that instance has it | 4e-1 |
| `docs/architecture/api/process-protocol.md` | A filter reference reaches "the process running the plugin", a `dependencies` entry names "a plugin this daemon runs", and `CaptureSourcePolicyOwners(names)` judges one list | In the instance of the one who asks. A dependency can also be a shared plugin | 4e-1 |
| `docs/architecture/api/process-protocol.md` | A change of an export filter, and a notice that a peer is ready, reach "the reactor's" subscriber | The reactor in the instance of the copy that emits | 4e-1 |
| `docs/architecture/api/process-protocol.md` | Problems, kept state, metrics, devices, firewall tables and command sessions are keyed on the name of the plugin | On the pair. For the default instance each key stays as it is | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "`request plugin restart <name>` starts a configured plugin" | It starts the copy of the default instance, and `request network instance red plugin restart <name>` the one of `red` | 4e-2 |
| `docs/architecture/api/process-protocol.md` | A proposed route of another table is refused, and `inject-wire-route` injects "into the RIB" | The request names the table, and reaches the RIB of that table (AC-5, AC-6) | 4e-2 |
| `docs/architecture/api/process-protocol.md` | A section has a root, its data and the resolved values | It also has the instance, its table and its interfaces (K-1) | 4a |
| `docs/architecture/plugin/plugin-system.md` | "A claim is daemon-wide" | A claim holds in the instance of the plugin that makes it | 4e-1 |
| `docs/architecture/plugin/plugin-system.md` | Dependencies, the claims that a plugin gets, and the reports of a ready session use the plugins of the daemon and the name of the process | Those of the instance, the shared plugins, and the pair | 4e-1 |
| `docs/architecture/plugin/plugin-system.md` | Boot "starts each declared external process once", and a "process is never forked twice" | That process is the copy of the default instance and gives the declaration. A plugin with the statement of K-15 has one more process for each instance that uses it | 4e-1 |
| `docs/architecture/plugin/plugin-system.md` | A reload stops a plugin "only when the new config holds none of its roots" | Judged for each instance | 4e-2 |
| `docs/architecture/config/apply-ordering.md` | A configuration "with no ethernet entry" reads no listing of the devices, "and is unaffected" | True for a router with no named instance. With one, a commit under `network` or `interface` reads the devices, and is refused when it cannot (K-10 (4)) | 4a |
| `docs/architecture/config/apply-ordering.md` | BGP takes the distance `ebgp` "when any eBGP" peer is configured | Each BGP set looks at its own peers (K-13) | 4e-1 |
| `docs/architecture/plugin/plugin-system.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/config/apply-ordering.md` | A decompose request carries the plugin's "own root alone" | It carries the own root, or the own block of one instance with the name of that instance. No block of another feature is in it (K-19 (3)) | 4e-2 |
| `docs/architecture/irr-owner.md` | `bgp-filter-irr` writes "`meta/irr-interest/bgp-filter-irr` alone" | The copy of a named instance writes a record of its own, with the instance in the key | 4e-1 |
| `docs/architecture/config/apply-ordering.md` | "When nothing moves, the plan is the one of a router with no instance" | The plan also has `place-interfaces` and `configure-interfaces` when the device of an instance is absent (K-10 (4)) | 4a |
| `docs/architecture/config/apply-ordering.md`, `docs/architecture/config/transaction-protocol.md` | One second between two "distinct routing owners", and `RoutingStaggerAllowance` adds "(routingOwners - 1) * routingStagger" | One second between two steps. A step is one protocol at one distance. There is no wait between the engine sets inside it, and the allowance counts the steps (K-13) | 4e-1 |
| The same two pages | Routing groups are sorted by distance and owner name | By distance, then protocol, then owner, so that one step is never cut in two (K-13) | 4e-1 |
| `docs/architecture/hub-architecture.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/process-protocol.md` | At a start, the protocols activate in "ascending `(distance, name)` order", one second apart | The same steps as in a commit (K-13) | 4e-1 |
| `docs/architecture/config/apply-ordering.md` | An address operation in a named instance declares nothing, and a move from one named instance to another, or to another table, disturbs no address | It declares the address in its instance. The BGP of the instance that the address leaves stops on it, and starts again when it is back (K-19) | 4e-2 |
| `docs/architecture/config/transaction-protocol.md` | A resource is "a peer by its name, an address by its IP" | By its instance and that name. In the default instance nothing changes (K-19 (1)) | 4e-2 |
| `docs/architecture/bgp/interface-event-reactions.md` | "The read covers the default network instance." | It covers the instance of the reactor that reads (K-20) | 4e-2 |
| `docs/architecture/iface/management.md` | A feature chooses or checks an address of its own "for the default network" instance | For the instance that it runs in (K-20) | 4b, 4e-2, 4f |
| `docs/architecture/web-interface.md` | The self-signed certificate leaves out an address of a named instance | The certificate of a listener in an instance has the addresses of that instance, and no other (K-20) | 4b |
| `docs/architecture/rib/unified-locrib.md` | Each producer installs in the main table of the set | Static routes and the protocols of an instance install in its table | 4a, 4e-2, 4f, 4g |
| `docs/architecture/rib/unified-locrib.md` | The table of an instance has no name in a row, connected prefixes are redistributed in the default instance only, and "`show rib rpf` reads the main table" | The row has the name of the instance, the prefixes of each instance reach its own consumers, and `show rib rpf` has a form for an instance | 4a |
| `docs/architecture/config/syntax.md` | Any key in an instance besides `table` and `interface` is unknown | `static`, `bgp`, `ospf`, `isis` and `redistribute` are keys of an instance | 4a, 4e-2, 4f, 4g |
| `docs/architecture/config/yang-config-design.md` | "the management services answer in the default" instance only | They answer in the instance that their entry names | 4b |
| `docs/features/interfaces.md` | "Protocols, static routes and services run in the default instance only." | Each child takes its part out of this sentence | 4a, 4b, 4c, 4e-2, 4f, 4g |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | CoPP reads the `bgp` section, and its terms have one fixed order: established, trusted sources, neighbors, drop | It also reads the `bgp` block of each instance. The neighbors of a named instance match on the input interface, and one drop of the other packets from a VRF device comes before the neighbors of the default instance. The sets and rules of a named instance carry its name (K-16 (5)) | 4e-2 |
| `docs/architecture/forward-congestion-pool.md` | "The combined byte budget (`ze.fwd.pool.maxbytes`) is set to" the need of the peers of one reactor, and the guaranteed tier is "across all peers" | The budget is the sum of the needs of all BGP sets. The overflow pool is one for each reactor (K-6) | 4e-1 |
| `docs/architecture/config/apply-ordering.md`, `docs/architecture/config/transaction-protocol.md` | The second pass gives every root that decomposes the whole set of disturbed addresses, and a peer with no source address stops for any of them | Each request holds the addresses of the instance it names, and a peer stops for those of its own instance (K-19) | 4e-2 |
| `docs/architecture/config/transaction-protocol.md` | "Settlement waiter protocol" and "Side-Effect Events": a wait ends on the address in the event. Only the address reactions of today are listed | The instance must match too. The OSPF of an instance consumes the address events of that instance | 4e-2, 4f |
| `docs/architecture/config/transaction-protocol.md` | "5. Plugin Load/Unload During Reload": a root that comes or goes starts or stops its plugin | Judged for each instance, on the copies of that instance | 4e-1, 4e-2 |
| `docs/architecture/config/transaction-protocol.md` | An event, an ack and an operation name the plugin | They name the plugin and its instance. The names of the events stay (K-18) | 4e-1 |
| `docs/architecture/plugin/plugin-relationships.md` | "is no subtree granularity: every plugin that wants `bgp` takes part in every" change under it | A path can cross the list of instances, so a plugin takes part in a change of its own block only (K-1) | 4a |
| `docs/architecture/plugin/plugin-system.md` | `ConfigRoots` and `ConfigReads` name a root | They can name a path that crosses a list with `*` (4a). The table of the fields also has the statement of K-15 (4e-1) | 4a, 4e-1 |
| `docs/architecture/core-design.md` | "BGP integrates via `SetReactor`", one reactor for the daemon | One coordinator scope for each instance, each with one BGP reactor. The page gets the right name, `AttachReactor` | 4e-1 |
| `docs/architecture/core-design.md` | "Redistribution Bus Requirements": the redistribution of BGP listens to "every peer" | To every peer of the instance of the block, and the check runs for the block of each instance | 4e-2 |
| `docs/architecture/core-design.md` | "15. Operational Report Bus": a report is "keyed by `(Source, Code, Subject)`" | The instance is part of the key, of the dedupe and of `ClearSource` (4e-1). The outputs show it (4e-2) | 4e-1, 4e-2 |
| `docs/architecture/core-design.md` | "Redistribute Late-Join Replay": a replay goes "back to the one peer". "Redistribute Origin ASN and Community": the "named-table routes remain excluded" | To the one peer of one instance (4e-2). A static route of an instance is emitted with its table, and a route of a `routing table` stays excluded (4a) | 4a, 4e-2 |
| `docs/architecture/api/architecture.md` | "The model": a plugin that declares one node "is the singleton participant at that path" | It has one participant for each instance, at the path of the engine set (K-18) | 4e-1 |
| `docs/architecture/api/process-protocol.md` | "Plugin to Engine": `update-route` sends to the peers of the daemon | To the peers of one BGP set. The field `network-instance` is for a shared caller | 4e-1, 4e-2 |
| `docs/architecture/api/process-protocol.md`, `docs/architecture/api/commands.md`, `docs/architecture/core-design.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/plugin/rib-storage-design.md` | A refusal, a report or a wait gives the fix `ze request plugin restart <name>` | For a copy of `red`, it is `ze request network instance red plugin restart <name>` (AC-22). For the default instance and a shared plugin nothing changes | 4e-2 |
| `docs/architecture/api/commands.md` | "Query RPCs": `show rib static` lists the "main table, named tables, skipped" routes | Also the routes of each instance, and the instance form lists one (AC-8) | 4a |
| `docs/architecture/api/commands.md` | "Monitor Commands": `monitor event` shows "All events, all peers" | The events of the default instance. The page adds `monitor network instance red bgp` (AC-39) | 4e-2 |
| `docs/architecture/api/commands.md`, `docs/architecture/api/ipc_protocol.md` | "Event Subscription Commands" and "Subscription Commands": `peer *` is "All peers" | All peers of the instance of the subscriber (K-5) | 4e-1 |
| `docs/architecture/api/commands.md` | "Plugin Command Completion": the fix for a plugin that does not run is its block, or an endpoint | An endpoint starts nothing in `red`. The fix there is the block of the feature, or the refusal of AC-14 | 4a, 4e-2 |
| `docs/architecture/api/commands.md` | "Process Lifecycle Commands": a restart of the router is accepted once "its" BGP reactor has started | Once the reactor of each BGP set has started, or waits for its device (K-10 (3), K-17 (1)) | 4e-2 |
| `docs/architecture/api/commands.md`, `docs/architecture/api/ipc_protocol.md` | A row of `show system subsystem list` has a name, a stage, a command count and a process | The row of a copy also has its instance, and counts the commands of that copy (AC-11) | 4e-2 |
| `docs/architecture/api/json-format.md` | "Field naming" lists `vrf` among the short words of the keys | With C-3 (b) the word leaves the list. With C-3 (a) nothing changes | 4d |
| `docs/architecture/cli/command-completion.md` | "`request plugin restart` offers every configured plugin" | Those of the default instance and the shared ones. The instance form offers the copies of its instance (AC-14) | 4e-2 |
| `docs/architecture/cli/command-namespacing.md` | The instance form is given for the verbs `clear` and `request` | It holds for each verb (K-7, P-15) | 4a, 4e-2 |
| `docs/architecture/static-routes.md` | Only a route "in the MAIN table" enters the Loc-RIB, is emitted for redistribution, or is a "programmed main-table route" of `show rib static` | So is a route of an instance, in its own table and with the name of its instance (AC-8, K-9) | 4a |
| `docs/architecture/bgp/interface-event-reactions.md` | A move of an address waits for "`bgp/listener-ready`" of that address | The event names the instance, and the wait is for the event of the same instance (K-19 (4)) | 4e-2 |
| `docs/architecture/bgp/filter-irr.md`, `docs/architecture/irr-owner.md` | One interest record, `meta/irr-interest/bgp-filter-irr`, and one notice for it | One record for each copy. The key of a named instance and the notice have the instance, and a copy can write its own key only | 4e-1 |
| `docs/architecture/meta/role.md` | "`bgp-role:otc-egress` is inserted at the head of every peer's export list" | Of every peer of the instance of the copy (K-5) | 4e-1 |
| `docs/architecture/behavior/peer-lifecycle.md` | A refused listener is reported with its "configured address and port" and its peer | Also with its instance | 4e-2 |
| `docs/architecture/config/syntax.md` | "Two peers with the same name produce a config validation error" | Two peers of one instance do | 4e-2 |
| `docs/architecture/bfd.md` | A multi-hop BGP peer shares a pinned session "to the same peer in any VRF" | In the instance of the BGP peer only | 4d |
| `docs/architecture/doctor-and-health-checks.md` | The plugin checks are keyed on the name of the plugin | On the instance and the name. The findings and fixes show the instance (4e-2) | 4e-1, 4e-2 |
| `docs/architecture/doctor-and-health-checks.md` | "BGP graceful-restart storage failures": one `gr` plugin holds the reservation | One record serves all BGP sets, and the fix names the `gr` copy of a set with graceful restart (K-17) | 4e-2 |
| `docs/architecture/doctor-and-health-checks.md` | "The BGP engine's runtime check" reads one reactor | It reads each running reactor, and a finding names the instance of the peer | 4e-2 |
| `docs/architecture/ospf/ospf-10-as-external-asbr.md` | OSPF "shares the `locrib.Default()`" and looks there for the default route | The engine of an instance uses the Loc-RIB of its table | 4f |
| `docs/architecture/ospf/ospf-4-component-config.md` | OSPF reads the interfaces of the default instance | Those of the instance that the engine runs in (K-20) | 4f |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | The metrics of the transport have no label for the instance | They have the label `network_instance` (P-5) | 4f |
| `docs/architecture/isis/isis-3-l2-transport.md`, `docs/architecture/isis/isis-5-adjacency.md`, `docs/architecture/isis/isis-7-flooding.md`, `docs/architecture/isis/isis-8-dis-broadcast.md`, `docs/architecture/isis/isis-9-spf-rib.md`, `docs/architecture/isis/isis-10-auth.md`, `docs/architecture/isis/isis-11-redistribution.md`, `docs/architecture/isis/isis-12-ipv6.md` | The metrics of IS-IS have the labels of today, such as `level` and `interface` | They also have the label `network_instance` (P-5) | 4g |
| `docs/architecture/diagnostics/path-mtu.md` | "The run": `show mtu` finds the interface with one route lookup, in the default instance | The instance form looks in the table of its instance, and its probes leave through the device of the instance (AC-12) | 4a |
| `docs/architecture/update-building.md`, `docs/architecture/core-design.md` | The BGP metrics of these pages have the labels `peer` or `reason` | They also have the label `network_instance` (P-5) | 4e-2 |

### What the rulings already answer

| Question | Answer | Source |
|----------|--------|--------|
| Where do the protocols of a VRF stand? | Inside `network { instance <name> }` | Umbrella, owner choice 2026-12-21 |
| Where do services and clients stand? | Where they are, with `network-instance <name>` on each entry, default `default` | Umbrella and listener spec, owner choice 2026-12-21 |
| One protocol process for all VRFs? | No: separate protocol instances, one copy of each shared component | Umbrella, owner choice 2026-12-21 |
| Do router ID and AS come from the default instance? | No. BGP states them, as at the top level. OSPF derives the router ID from the interfaces of its instance, IS-IS has its `net` | No hidden values (`ai/META-DECISIONS.md`). FRR 10.7.1 takes neither from the default VRF, but its BGP derives a router ID that is not stated from the interfaces of the VRF ("Facts" of `command-namespacing.md`) |
| One copy of filters, `policy` groups and BFD profiles? | Yes, global, used by name | `yang-config-design.md`. Filters are global in FRR and BIRD too ("Facts" of `command-namespacing.md`), and BFD profiles in FRR ("Facts" of `bfd.md`) |
| Does the BFD session of a peer name its instance? | No, it follows the peer | A second leaf could only be wrong. FRR and BIRD do the same for a BGP peer ("Facts" of `bfd.md`) |
| Can two instances listen on the same address and port? | Yes | Umbrella, owner choice 2026-12-21 |
| Does a peer added to a VRF restart others? | No | `ai/META-DECISIONS.md`: peers are added live |
| Can a route go from one VRF to another? | Not in this phase | Phase 6 |
| Where is the name of a server resolved? | In the default instance | `spec-names-never-through-resolv-conf.md` |
| Which layer wins for a listen address? | Command-line option, then environment, then configuration. An override is information, not a warning. The variable replaces what its value holds, so `ze.web.listen` replaces the address and the port, and the server stays in its instance | `environment.md`, 2026-12-24 |
| How does a variable change the instance of one listener entry? | With the variable made from the path of the list, which holds whole entries | `spec-env-cli-layering-and-system-log.md`. You approved the form on 2026-12-24, as choice C-3 (a) of that spec: whole entries, separated by commas |
| Does a commit that would end its own session need `commit confirmed`? | Yes | `yang-config-design.md`, 2026-12-12 |
| Does each client entry state a source address? | Yes, an address or `auto` | `yang-config-design.md`, 2026-12-22 |
| Do static routes, BGP and the IGPs of the router hold the start? | Yes | `core-design.md`, 2026-11-29. `### Correction of the umbrella` applies it to the blocks of an instance |
| In which order do the protocols apply? | By `rib distance`, one second apart, after the interfaces and SSH. BGP uses `ebgp` when it has an eBGP peer, and `ibgp` when it has none | `hub-architecture.md`, 2026-12-13 and 2026-12-14 |
| Does moving or removing an address in a VRF stop the BGP sessions on it, and start them again? | Yes, those of that VRF only, as in the default instance (K-19) | `hub-architecture.md`, 2026-12-14, which forbids "skipping the stops needed before an address move" |

### Correction of the umbrella

The umbrella says that a start leaves out one feature inside an instance when the data plane cannot run it, and that the rest of the instance runs (its Phase 4 row and its AC-2, and three more places that name the same mechanism). Your ruling of 2026-11-29 refuses that: static routes, BGP, OSPF and IS-IS are essential, and Ze does not start in service without them. Example: `instance red` holds a kernel-only feature, and the interfaces run on VPP. Ze refuses that configuration at the start with the message of the commit, and does not run `red` with a part missing. By your ruling of 2026-12-24 it then runs the last configuration that ran on this router. Phase 3 already does this for each path under `network/instance`.

This is no new decision. The umbrella needs this text when the design is approved:

| Place | It says today | It becomes |
|-------|---------------|------------|
| Phase 1 row | "list-nested `DataPlaneFeature` / selector walk (`dataplane_start_exclude.go` wildcard removal paths included)" | "list-nested `DataPlaneFeature` / selector walk" |
| Phase 4 row | "`dataplane_start_exclude.go` wildcard (`"*"`) removal paths" | Removed. The start refuses a mismatch inside an instance |
| Existing Mechanisms, "Config loader & verdict gate", what it does today | "start exclusion lacks `"*"` wildcard paths" | "the start refuses a mismatch under `network/instance`, because that root holds the start" |
| The same row, last column | "Phase 4 adds nested component delivery, list-nested `DataPlaneFeature`/selector walk, and wildcard `"*"` start exclusion" | "Phase 4 adds nested component delivery and the list-nested `DataPlaneFeature`/selector walk. The start exclusion does not change" |
| Files to Modify, first entry | "nested component delivery loader, `dataplane_verdict.go`, `backend_gate.go`, `dataplane_start_exclude.go` in Phase 4" | "nested component delivery loader, `dataplane_verdict.go`, `backend_gate.go` in Phase 4" |
| AC-2 | "excludes mismatched nested features via `dataplane_start_exclude.go` wildcard `"*"` removal paths" | "refuses that configuration at the start with the message of the commit" |

If you choose C-5 (a), the umbrella needs this text too. With C-5 (b) nothing more changes.

| Place | It says today | It becomes |
|-------|---------------|------------|
| Matrix row "`policy route` (`then { network-instance }`) and `routing rule`", last column | "Phase 3 (`spec-vrf-3-linux-instances.md`) for the priorities, the guard and policies on members; Phase 4 for `then { network-instance }`" | The same, with "Phase 6 (`spec-vrf-6-redistribution.md`)" for "Phase 4" |
| Phase 4 row | "shared `static`, `sysctl`, `policy route` (`then { network-instance }`), metrics labels" | "shared `static`, `sysctl`, metrics labels" |
| Phase 6 row | Nothing about `policy route` | At the end of its content: "; `policy route` (`then { network-instance }`), moved here from Phase 4" |

### Proposals that Thomas never confirmed

Agents wrote these in the umbrella, in the outline of this spec, or here. They are not rulings. Approval of the design approves them. P-3 is now the correction above, and P-12 is now K-16 and K-17, because rulings and RFCs already decide both.

| # | Statement |
|---|-----------|
| P-1 | The refusals of VRRP, DHCP, LDP, RSVP-TE and IPsec in an instance stay for this phase |
| P-2 | `show rib rpf` answers for an instance through the instance-first form |
| P-4 | A listener moves on reload by the pair of instance and address |
| P-5 | Metrics of an engine carry the label `network_instance`, with the value `default` for the default instance |
| P-6 | A block added to a running instance starts its engine at commit. Phase 5 keeps the graceful drain, and the change of `table` without loss |
| P-7 | A deny of a bare command also denies its instance form (K-8) |
| P-8 | A plugin, compiled-in or external, serves the peers of a named instance only when it declares that it runs once for each instance. Ze then starts one copy for each instance. A peer of `red` that names another plugin is refused (K-15) |
| P-9 | The split into 4a to 4d, 4e-1, 4e-2, 4f and 4g, and the order. BGP has two children: 4e-1 makes two copies of one plugin possible and changes nothing for you, and 4e-2 gives you BGP in a VRF |
| P-10 | Your rulings order the protocols by distance, one second apart, and speak of one BGP. The new part is how that reads with several VRFs. (1) The BGP of ten VRFs with the same distance counts as one step, so it starts at one time and not over ten seconds. The same holds for a commit that changes the BGP of ten VRFs. Two protocols with the same distance stay two steps. (2) Each VRF looks at its own peers: a VRF with an eBGP peer starts its BGP at the `ebgp` distance, and a VRF with only iBGP peers at the `ibgp` distance (K-13) |
| P-11 | Segment routing of OSPF, the SRv6 locators of IS-IS and the OSPF opaque consumers stay in the default instance, because Ze has MPLS labels and service SIDs for the main table only |
| P-13 | With web servers in two instances, `ze.web.listen` cannot say which one it means. It changes nothing, the servers run as configured, and Ze warns and names the variable of the list (C-4, AC-16) |
| P-14 | MRT records the BGP of the default instance only. A recorded message has the address of the peer and no name of an instance, so a reader could not tell two peers `192.0.2.2` apart. A dump of the routes has room for a name in its header, and Ze leaves it empty today. A later spec can give each instance its own file |
| P-15 | You agreed the form for `show`, `clear` and `request`. It holds for each other command of a protocol too, whatever its verb is: `update network instance red bgp peer 192.0.2.2 prefix` refreshes the prefix limits of that peer in `red`, and `monitor network instance red bgp` watches the BGP of `red`. Without it, no command could do either in a VRF. The command with no instance stays on the default instance (K-7, AC-39) |
| P-16 | The control-plane protection has one rate limit for the BGP neighbors of all VRFs together, and a `trusted-source` is trusted in each VRF, because you write both once for the router (K-16 (5), AC-37) |

### Choices for Thomas

Each choice is explained below the table. A VRF is one `network { instance <name> }` block. The default instance is the router without it.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Which part of BGP runs in a VRF first? | (a) Internet routes with their filters, **recommended**. (b) All of BGP. (c) Internet routes without RPKI and IRR | |
| C-2 | Where does the operator write redistribution inside a VRF? | (a) In a `redistribute` block of the VRF, **recommended**. (b) In the top-level `redistribute`. (c) Inside each protocol | |
| C-3 | Which word names the VRF of a BFD session? | (a) `vrf`, as today. (b) `network-instance`, **recommended**. (c) No word: the sessions move into the VRF block | |
| C-4 | Nothing to choose here | - | Answered by your rulings of 2026-12-24 and by `spec-env-cli-layering-and-system-log.md` |
| C-5 | Is sending selected traffic into a VRF with a policy route part of this phase? | (a) No, it moves to Phase 6, **recommended**. (b) Yes | |
| C-6 | After static routes and commands, which part is built first? | (a) The management VRF. (b) BGP for customers, **recommended** | |

#### C-1. Which part of BGP runs in a VRF first?

A customer VRF needs IPv4 and IPv6 routes from its peers. BGP in Ze does more than that: VPN, EVPN, flowspec, monitoring (BMP) and link-state export. Most of these are functions of the provider network, which is the default instance. FRR 10.7.1 refuses the VPN, labeled unicast and flowspec families in a VRF, and has BGP link-state in the default VRF only. It accepts EVPN and multicast there ("Facts" of `docs/architecture/cli/command-namespacing.md`).

| Option | Example | What it rules out |
|--------|---------|-------------------|
| (a) IPv4 and IPv6 unicast, with policy, communities, graceful restart, role, RPKI, IRR filters, route server and dynamic groups. **Recommended** | `instance red { bgp { peer x { session { family { ipv4/unicast { } } } } } }` works. `l2vpn/evpn` in the same place is refused with "EVPN runs in the default instance only" | VPN, EVPN, flowspec, the other families, `bmp`, `ls-export`, `epe` and `healthcheck` in a VRF, until a later spec adds them |
| (b) All of BGP | `l2vpn/evpn` works in `red` too | A small first step. Some parts have no meaning in a VRF and need a design first |
| (c) IPv4 and IPv6 unicast, with no RPKI and no IRR filters | A peer in `red` with an RPKI filter is refused | Filtering a customer in a VRF as you filter one outside it |

Recommendation: (a). It is what a customer VRF needs, and each part can be added later without a change to a working configuration. Graceful restart keeps its full meaning in a VRF: the routes of the VRF stay in the kernel while Ze restarts. If the Linux device of a VRF was deleted while Ze was down, its routes are gone, and Ze tells the peers of that VRF so. This is read in the code and not yet run (A-8).

#### C-2. Where does the operator write redistribution inside a VRF?

Redistribution announces the routes of one protocol through another, for example the static routes of `red` to the BGP peers of `red`. Your list of blocks for a VRF has the protocols and not this one. FRR 10.7.1 writes the one into BGP inside the BGP of the VRF. BIRD 3.4.1 connects two tables with a `pipe` ("Facts" of `docs/architecture/cli/command-namespacing.md`).

| Option | Example | What it rules out |
|--------|---------|-------------------|
| (a) A block of the VRF. **Recommended** | `network { instance red { redistribute { destination bgp { import static; } } } }` | Nothing. It adds one block to your list |
| (b) The top-level block, with the name of the VRF | `redistribute { network-instance red { destination bgp { import static; } } }` | Reading all of `red` in one place |
| (c) Inside the protocol, as FRR | `network { instance red { bgp { redistribute static; } } }` | One form of redistribution in Ze: the top level would keep the other |

Recommendation: (a). It is the block of today with the same words, and all of `red` stays in one place.

#### C-3. Which word names the VRF of a BFD session?

A BFD session that the operator writes by hand names its VRF with `vrf`. Services and clients will name it with `network-instance`, by your choice of 2026-12-21. The umbrella has the rename of the BFD word, and you never confirmed it. FRR 10.7.1 writes `vrf` for a BFD session, and BIRD 3.4.1 writes `vrf` for each protocol ("Facts" of `docs/architecture/bfd.md` and of `docs/architecture/cli/command-namespacing.md`).

| Option | Example | What it rules out |
|--------|---------|-------------------|
| (a) Keep `vrf` | `bfd { single-hop-session 192.0.2.2 { vrf red; } }` | One word for one thing: an SSH server says `network-instance mgmt` |
| (b) `network-instance`. **Recommended** | `bfd { single-hop-session 192.0.2.2 { network-instance red; } }` | Loading a configuration that writes `vrf` |
| (c) No word: the sessions move into the VRF | `network { instance red { bfd { single-hop-session 192.0.2.2 { } } } }` | One list of all BFD sessions beside their profiles |

What (b) costs: `vrf` is part of the key of both session lists, so each entry that writes `vrf red` today is refused after the change, until the operator writes the new word. Ze has no converter, because it is not released. An entry with no `vrf` does not change. The column of `show bfd` gets the new word too. So does the text of `docs/architecture/bfd.md` that gives the identity of a session as `(peer, vrf, mode, interface)`.

Recommendation: (b). The change is cheap only before the first release.

#### C-4. No question any more

Your rulings of 2026-12-24 answer it. A variable wins over the configuration for what its value holds, and `ze.web.listen` holds an address and a port. So the web server gets them and stays in its instance (AC-16). To change the instance, the operator sets the variable made from the path of the list, which holds whole entries, for example `ze.environment.web.server="mgmt ip 0.0.0.0 port 3443 network-instance default"`. `spec-env-cli-layering-and-system-log.md` designs and builds those variables, and you approved their form on 2026-12-24 (its choice C-3 (a)). This spec asks nothing about them, and 4b does not build them.

#### C-5. Is sending selected traffic into a VRF with a policy route part of this phase?

A policy route picks packets, for example by source address, and sends them another way. With a VRF as the target, a packet that arrives in the default instance leaves through the table of `red`. The umbrella lists this here, and you never confirmed it.

| Option | Example | What it rules out |
|--------|---------|-------------------|
| (a) Move it to Phase 6. **Recommended** | `policy { route x { ... then { network-instance red; } } }` stays refused until Phase 6 | Steering traffic into a VRF before Phase 6 |
| (b) Build it in 4a | The same lines work after 4a | One design for traffic that crosses VRFs: Phase 6 designs the same rules again for `next-table` |

Recommendation: (a). The packet crosses from one VRF to another, and the answer has to find its way back. Phase 6 designs that way back.

#### C-6. After static routes and commands, which part is built first?

The first part (4a) gives a VRF static routes and commands. Two parts can come next, and neither needs the other.

| Option | Example | What it rules out |
|--------|---------|-------------------|
| (a) The management VRF first | SSH, web, RADIUS, time and logs in `mgmt`. BGP after it | Learning early whether several BGP engines can run in one Ze |
| (b) BGP for customers first, with its BFD. **Recommended** | A customer in `red` has a BGP session. BFD (4d) comes first, then BGP in two parts (4e-1, 4e-2). RADIUS, time and logs in `mgmt` come later | The full management VRF as the first result. SSH and web in `mgmt` can still be built at the same time |

Recommendation: (b). BGP has the largest risk: about 40 files hold state for the whole process. OSPF and IS-IS reuse what it builds.

## Implementation Steps

Each step is a child spec with its own design check. The VPP half of each child waits for `spec-vrf.md` and `spec-bgp-netns.md`, and VPP refuses the block until then.

| Child | Content | Needs | Criteria | The operator gets |
|-------|---------|-------|----------|-------------------|
| 4a | Delivery of a block in an instance, needs, data plane check, command prefix, device follower, redistribution by table (K-9), static routes, the readers of the default table | `spec-vrf-3-linux-instances.md` | AC-2 for the commands, AC-4, AC-7 to AC-14, AC-21 for the redistribution, AC-30, AC-31 for the plan, AC-36, AC-39 for the form | A VRF with static routes, and its commands |
| 4b | Listeners: `spec-vrf-management-listeners.md`, with the lockout check, and `ze.web.listen` and its siblings with their options for entries with an instance | Phase 3; device follower of 4a; `spec-env-cli-layering-and-system-log.md` for the last case of AC-16 | AC-10, AC-15, AC-16, AC-29, AC-31 for SSH, AC-33, and AC-1 to AC-10 of that spec | SSH, web and APIs in a management VRF |
| 4c | Clients: RADIUS, TACACS+, NTP, DNS, syslog, RPKI, BMP. A RADIUS or TACACS+ server whose device is absent counts as a server that does not answer. The check of a link-local zone in the address of a syslog host (`register_syslog_zone.go`) judges the zone in the instance of that host, where it refuses each named instance today | Phase 3; device follower of 4a; `spec-outbound-source-address-explicit.md`; `spec-env-cli-layering-and-system-log.md` for the syslog hosts | AC-3, AC-10, AC-17 | Authentication, time and logs through it |
| 4d | BFD word, and sessions that follow their client | 4a; C-3 | AC-10, AC-18 for the mechanism and the static next hop | BFD for static next hops of a VRF |
| 4e-1 | Two copies of one plugin in two instances: each lookup of a running plugin by instance and name, with the graph of the start and the stop, and the clean-up at the exit of one copy (K-4, K-5, K-7, `### Places that find a plugin by its name`); the instance in the Stage 1 answer, on `update-route` and on the events of a peer; the Stage 1 statement (K-15); one coordinator scope for each instance; the BGP state of the process moves into the set (K-6), with the key of the report bus and one budget for the BGP buffers; the record of the IRR filter; the names on the bus and the participants of a commit (K-18); apply order in steps (K-13); the BGP YANG in groupings (A-5) | 4a | AC-35, and the cases of AC-34 and AC-38 in a test | Nothing new. No configuration can start a second set yet |
| 4e-2 | BGP in an instance: the block, sockets, the GTSM publisher and the control-plane protection (K-16), the restart marker (K-17), the RIB of the table with the two RPC tables, disturbed addresses of an instance (K-19), the readers of the addresses (K-20), redistribution (K-9), commands under each verb (K-7), printed commands and paths in the instance form, the label of the metrics | 4e-1, 4d; C-1, C-2 | AC-1, AC-2, AC-5, AC-6, AC-10, AC-11 for the rows of the copies, AC-18 for BGP, AC-19 to AC-22, AC-25 to AC-27, AC-30, AC-32, AC-34, AC-37 to AC-39 | BGP customers in a VRF |
| 4f | OSPFv2 and OSPFv3, without segment routing; the address events of the instance (K-20); the graceful restart facts of each instance under their own key | 4a, 4d, 4e-1 | AC-1, AC-10, AC-18 for OSPF, AC-21, AC-23, AC-25, AC-28, AC-30 | OSPF in a VRF |
| 4g | IS-IS | 4a, 4e-1 | AC-1, AC-10, AC-21, AC-24, AC-25, AC-30 | IS-IS in a VRF |

Order: 4a first. Then choice C-6. For the customer VRF the order is 4a, 4d, 4e-1, 4e-2. 4f and 4g need 4e-1 and not 4e-2, and can run side by side. Four parts of 4e-2 serve each protocol: the label of the metrics, the instance in the output about plugins and reports, `request network instance <name> plugin restart`, and the rule for printed commands and paths. If 4f or 4g lands before 4e-2, that child builds them. A criterion that has two protocols, such as AC-25, is complete when the last of its children lands.

4e-1 has no entry point for an operator. Its tests give the plugin server the block of `red` themselves. They look at the state inside each set and not at the Loc-RIB, because a BGP RIB uses the table of its instance from 4e-2 on. The steps of K-13 change nothing for a router with one engine of each protocol: there a step and an owner are the same.

1. **Phase: Wiring (MANDATORY FIRST)** -- in each child, the entry point and its failing `.ci` test. In 4e-1, the failing test is `TestTwoCopiesOfOneNameBothHandshake`
   - Tests: the row of the child in `## Wiring Test`
   - Verify: the entry point is reachable, and the test fails because the feature is a stub
2. **Phase: Content** -- the rows of the child above, in the order written
   - Tests: the tests that name its criteria
   - Verify: tests fail → implement → tests pass

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Each AC has a child that owns it |
| Correctness | Each test uses the same address in two instances. A test with different addresses does not prove the separation |
| Naming | `network-instance` in configuration and JSON, `network_instance` in metrics |
| Data flow | No engine reads the main table's Loc-RIB when it runs in an instance |
| Lookups | No plugin, filter, command, capability, claim or subscription is found by the name of the plugin alone, and no loop over all processes crosses an instance (`### Places that find a plugin by its name`) |
| Operator errors and doctor codes | Each refusal names the full path with the instance, and its fix |
| Rule: features register themselves | The network instance plugin and the dispatcher name no protocol |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Eight child specs after approval | `ls plan/post-release/features/spec-vrf-4*` |
| Guide without the moved entries | `grep -n "default instance only" docs/guide/network-instances.md` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | The instance form goes round no deny rule (AC-13) |
| Exposure | A service with an instance never listens in the default one, also when the device is absent |
| Secrets | A plugin receives the passwords of its own block only (K-1) |
| Separation | No event, metric or answer of one instance reaches a peer or a plugin set of another |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Test fails on behavior mismatch | Read the source in Current Behavior again. If misunderstood → RESEARCH |
| A process-wide variable cannot move into the set | DESIGN of 4e-1: a process for each instance |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- A grouping does not carry the `augment` lines that other modules add to its target. The search for BGP, OSPF and IS-IS targets finds 71 lines in 22 modules, all for BGP, one of them a test module. A BGP feature is therefore absent in an instance until its owner adds it there. This is the refusal list of choice C-1, and it needs no central list.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One engine set for each instance | One set that knows the instances | The ruling, and peer addresses stay unique inside a set |
| The need and the augment stand in the module of the protocol | A list in the network instance plugin | A build without a protocol has no trace of it |
| The device follower stands in `vrfnet` | One in each protocol | BFD already has the only correct one |
| One statement for compiled-in and external plugins | No external plugin in an instance | `plugin-system.md` calls a difference with no reason of the transport a defect |

## Known Limitations
- The names of servers are resolved in the default instance (`spec-names-never-through-resolv-conf.md`).
- `radius` and `tacacs` key a server by its address, so one address cannot be a server in two instances.
- LDP, RSVP-TE, VRRP, DHCP and IPsec stay in the default instance. The umbrella has them in its matrix of features that no phase owns.
- Routes between instances: `spec-vrf-6-redistribution.md`. L3VPN: `spec-vrf-8a-l3vpn-dataplane.md`, `spec-vrf-8b-l3vpn-pe.md`.
- `show ping` and `show traceroute` send from the default instance. No spec owns this yet.
- MRT records the BGP of the default instance only (P-14).

## Checklist

### Goal Gates (MUST pass)
- [ ] Each AC demonstrated by the child that owns it
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS: `./le test unit pkg path <package>` for each directory of `## Subsystems changed` that the child edits, `./le test functional plugin` for the `ni-*` and `vrf-*` tests, and the interop scenarios `ni-bgp-frr`, `ni-ospf-frr` and `ni-isis-frr`

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
