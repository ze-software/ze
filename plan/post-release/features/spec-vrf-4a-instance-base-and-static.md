# Spec: vrf-4a-instance-base-and-static -- The base of Phase 4, and static routes inside a network instance

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). This is the first child of Phase 4: every other child needs the delivery, the command form and the redistribution by table that it builds. |
| RFC gaps | - |
| Depends | spec-vrf-3-linux-instances.md |
| Phase | 4a |
| Handoff | - |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4a of `plan/post-release/features/spec-vrf-4-protocols-and-services.md`, called "the parent" below. The parent holds the contracts (K-n), the proposals (P-n), the choices (C-n) and the full text of each criterion (AC-n). This spec cites them by their id and does not repeat them. Where the two differ, the parent is right, except for the points of `## Key Design Decisions`.

After Phase 3 an instance has a device, a table, interfaces and connected routes. Nothing else of Ze can be written in it. This child builds what each later child stands on, and proves it with the first feature that uses it, static routes:

- The block of a feature inside `network { instance <name> { ... } }` reaches the plugin that owns it, and only that plugin (K-1, K-2, K-3).
- The data plane check judges each entry of the instance list (AC-4, K-14).
- Redistribution is judged by table, and the main table has one number (K-9).
- A commit makes a lost instance device again (K-10 (4)).
- Static routes run in an instance (AC-8, AC-9, AC-10, AC-11, AC-30).
- The operator writes `redistribute` in an instance, and Ze refuses a source that has no route there (AC-36, C-2 (a)).
- A command takes the form `<verb> network instance <name> <rest>` (K-7, K-8).
- The views that read the default table only also read the table of an instance (AC-7, AC-12).
- One worker opens a socket again when the device of its instance comes back (K-10 (2)). BFD uses it here, and the listeners, clients and engines of the later children use it after that.

Not here: BGP, OSPF and IS-IS in an instance (4e, 4f, 4g), listeners (4b), clients of Ze (4c), BFD sessions that a client asks for in an instance (4d), policy routes (Phase 6, by C-5 (a)), and routes that go from one instance to another (Phase 6).

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-4-protocols-and-services.md` - the parent. Read `### Contracts`, `### Producers of redistribution events`, the census, and `### Before and after`
  → Constraint: K-1, K-2, K-3, K-7, K-8, K-9, K-10 (1), (2) and (4), K-11, K-12 and K-14 bind this child.
- [ ] `docs/architecture/api/process-protocol.md` - the messages that carry a configuration section
  → Constraint: a section of the default instance keeps the bytes that it has today.
- [ ] `docs/architecture/config/apply-ordering.md` - the zones of a commit
  → Constraint: `place-interfaces` and `configure-interfaces` run before the management boundary. This child adds no edge.
- [ ] `docs/architecture/rib/unified-locrib.md` - one Loc-RIB for each table
  → Decision: the FIB plugin is the one writer of a route that a Loc-RIB selected.
- [ ] `docs/architecture/static-routes.md` - tables, next hops and the Loc-RIB
- [ ] `docs/architecture/cli/command-namespacing.md` - instance-first commands
  → Decision: the family stays a trailing filter, and the instance stands before the object.
- [ ] `docs/architecture/config/yang-config-design.md` - `augment` and groupings
  → Decision: the same YANG in two places is a grouping, and a feature adds its block to the tree of another module with `augment`.
- [ ] `docs/architecture/diagnostics/path-mtu.md` - what one run of `show mtu` does

### RFC Summaries (Scope: protocol)
- [ ] N/A - no protocol packet and no protocol behavior changes.

**Key insights:** (minimal context to resume after compaction)
- The Loc-RIB, the system RIB, the kernel FIB and the forked route RPCs carry a table already. What has no table or instance is the delivery of configuration, the dispatcher, the redistribution, and the static plugin.
- In the static plugin, table 0 means two things at once: "the main table" and "goes through a Loc-RIB". A route of an instance is the second and not the first.
- `CollectContainerPaths` never goes into a list entry. It decides which plugins load, so it stays as it is, and each check that must see an entry gets its own walk.
- The interface planner returns early for a commit under `network` that moves no interface. That is the place where a lost device is missed.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/component/config/plugin_verify.go` - `BuildReloadSections` makes one section for each root. `extractVisibleSubtree` splits the root on `/` and walks plain keys, so a path that crosses a list needs the name of an entry. `BuildEndpointDiffs` refuses a second diff for one root.
- [ ] `internal/component/plugin/server/startup.go` - `joinConfigReads` adds the roots that a plugin only reads. `deliverConfigRPCWithRefresh` builds the sections of `configure`.
- [ ] `internal/component/plugin/server/reload.go` - `rootHasChanges`, `matchingDeclaredRoots` and `rootUnderAncestor` compare a diff key with a plain root. `buildDiffSections` files each key under each declared root that matches.
- [ ] `internal/component/plugin/server/reload_tx.go`, `reload_compensation.go`, `config_tx_bridge.go` - the diff map, the participants and the section of a commit are keyed by the root.
- [ ] `internal/component/config/transaction/orchestrator.go` - `FilterDiffs` and `OwnedDiffs` find the sections of a participant by an exact root. `checkOperationRootCoverage` checks an owner for each root.
- [ ] `internal/component/plugin/server/startup_autoload.go`, `autoload_required.go`, `startup_removal.go`, `reload_dataplane_writer.go` - `navigateNestedMap` walks plain keys and has four users: `rootRemovalStopsOwner`, `autoLoadForNewConfigPaths`, `heldConfigRoot` and `collectNonFIBAddedPlugins`. They decide which plugin stops, which one starts, and why one stays. After a commit that fails, `restoreRemovedPlugin` starts a stopped plugin again through `autoLoadForNewConfigPaths`, and gives a plugin that refused its removal the committed sections through `BuildEndpointSections`.
- [ ] `internal/component/plugin/server/startup_autoload.go`, `autoload_reasons.go`; `internal/component/kernelcap/predicate.go`; `internal/component/plugin/doctor/check_dataplane_writer.go`; `internal/plugins/fib/dummy/doctor.go` - `getConfigPathAutoLoaded` judges the FIB writer before it resolves the needs, so a boot does not count a producer that only a need loads. `EvaluateImpliedEndpoints`, `pluginsThatWillRun`, `dataPlaneWriterRows` and `selectedDataPlaneProducers` count as the boot does. A reload (`computeWillRunProducers`) counts each producer that runs, whatever loaded it. For the plugins that it starts, it finds the provider of a need only when the owner of the need already runs, so it misses the provider when the same commit starts both.
- [ ] `internal/component/bgp/plugins/ls_export/register.go`, `internal/plugins/routingtable/register.go`, `internal/plugins/static/register.go`, `internal/plugins/ospf/register.go`, `internal/plugins/isis/register.go` - only three producers with `NeedsDataPlane` are the provider of a need: `static`, `ospf` and `isis`. `ls-export` declares `bgp/ls-export` as its own root, so the path of its need stands in configuration of the OWNER, as the path of the need of `routing-table` does. The PROVIDER tells the two apart: static declares that it reads `routing`, and OSPF and IS-IS declare nothing below `bgp`. `Registration.ConfigSectionRoots` answers the roots that a plugin owns and reads, and the registry is sealed before the boot judges the writer, so both sides are known at that moment.
- [ ] `internal/component/config/claims/claims.go`, `internal/component/config/graph.go`, `internal/component/config/yang/projection.go`, `internal/component/plugin/cli/test_cmd.go` - `auditPhantomClaims` finds no schema node for a path with a `*`, and reports it. `addPluginRegistryEdges` makes one graph node for each root. `matchProjectionRoot`, `rootMatchSpecificity` and `neededProjectionRoot` compare a plain path, and `addressableNodes` stops at the first list. `ze plugin test` prints what a plugin receives, through `ExtractConfigSubtree`.
- [ ] `internal/component/plugin/registry/config_need.go`, `registry.go` - `AddConfigNeed` refuses an owner that is not registered yet, and refuses each call after the registry is sealed.
- [ ] `internal/component/config/dataplane_verdict.go`, `backend_gate.go`, `dataplane_start_exclude.go` - the verdict asks a set of container paths, which has no list entry. `walkBackendListMap` does walk entries. `pathUnderRoot` accepts a path with an entry, so `leavesOutBootHolder` holds for `network/instance[red]/...`.
- [ ] `internal/plugins/redistribute/redistribute.go`, `config.go`, `register.go`, `replay.go`, `held.go` - `handleBatch` offers a route to each consumer by name. The import rules of the process stand in one evaluator with no table.
- [ ] `internal/component/config/redistribute/consumer.go`, `consumer_factory.go`, `registry.go`, `evaluator.go`; `internal/component/config/loader_redistribute.go` - consumers, sources and rules, each found by name only. `RefuseRedistributeRules` reads the top-level block. `refuseRedistributeRulesMap` (`internal/component/config/plugin_verify.go`), which validate and commit call, returns early when there is no top-level `redistribute`.
- [ ] `internal/core/rib/policy/rpki.go` - `LocalOriginAS` is one value for the process.
- [ ] `internal/plugins/static/config.go`, `model.go`, `register.go`, `inject.go`, `locrib.go`, `restored.go`, `show_rib_provider.go` - a route with a table other than 0 is written directly to the kernel and is not redistributed. `emitRouteChangeID` sends table 0.
- [ ] `internal/plugins/connected/connected.go`, `instance.go` - `routeStore` already opens the Loc-RIB of each instance. `emitID` sends the prefixes of the default instance only, with no table.
- [ ] `internal/component/iface/operation.go`, `adopted.go`, `instance_validate.go`, `instance_place.go` - `decomposeIfaceOperations` returns no operation in two cases: no key changed and the `network` root is the same on both sides, or no key changed and no interface moved. `heldForPlan` answers an empty list when the backend is not ready.
- [ ] `internal/component/config/transaction/solver.go` - `ManagementBoundaryIndex` puts the boundary after the last operation that adds addressing.
- [ ] `internal/component/plugin/server/command.go`, `handler.go` - `Dispatch` resolves, accounts and authorizes one line. `GetStreamingHandlerRendered` finds a streaming handler by the first words of its line. Neither knows an instance.
- [ ] `internal/component/authz/authz.go` - `Section.evaluate` answers the action of the first entry that matches a line, and else the default of the profile. A caller cannot tell the two apart. `authorizeDetail` walks all profiles of a user in this way, and falls to the default of the first one.
- [ ] `internal/component/aaa/command_args.go`, `login_profiles.go`; `internal/component/tacacs/authorizer.go`; `internal/component/authz/register.go`; `cmd/ze/hub/aaa_lifecycle.go` - an authorizer is wrapped several times between the dispatcher and the profiles. `AuthorizeLocalScope` is a question that each wrapper hands on, and that never asks a server.
- [ ] `internal/component/plugin/server/server.go`, `interactive.go`, `system.go`, `dispatch.go`, `provider_forward.go`; `cmd/ze/hub/ssh_monitor_session.go`, `service_ssh.go`, `server_stream.go`, `api.go` - the other places that match, account or authorize a typed line. Step 7 lists them.
- [ ] `internal/component/sysrib/show_rib_children.go`, `register.go` - `show rib rpf` asks the resolver of the main table, though `nhResolvers` has one for each table.
- [ ] `internal/plugins/iface/netlink/route_linux.go` - `ListKernelRoutes` lists the main table. `RouteLookup` and `AddressIsLocal` ask the kernel with no device.
- [ ] `internal/component/mtu/cmd/run.go`, `search.go`; `internal/core/probe/socket.go`, `socket_linux.go`, `errqueue_linux.go` - `OpenICMP` and `KernelPathMTU` open sockets that no device holds.
- [ ] `internal/component/web/page_ip_routes.go`, `internal/component/support/support.go`, `internal/plugins/ddos/detect/detector.go` - three readers of the default table.
- [ ] `internal/component/bfd/reopen.go` - `startReopener` follows the device of an instance, for the loops of BFD only.
- [ ] `internal/plugins/fib/kernel/monitor.go` - `handleExternalChange` writes a route again when the kernel dropped it, and a new connected route of the kernel starts a recovery. Each key has a table.

**Behavior to preserve:**
- A router with no named instance sends the same bytes to each plugin, plans the same operations, and gives the same answers. One exception: when a `routing { table <name> }` block holds the only static routes, the boot also loads the FIB writer, as a reload after that boot does today (step 1).
- A setting that exports a topology does not make the boot load the FIB writer. `bgp ls-export domain <x> source ospf` or `source isis` with no block of that IGP loads the IGP by a need, and the IGP declares `NeedsDataPlane`. The boot does not count it, today and after step 1.
- A route of a `routing { table <name> }` block is written directly and is not redistributed.
- A plugin whose declared path crosses no list gets no section of a named instance.

**Behavior to change:**
- The list under `## Task`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Extraction of a declared subtree | `internal/component/config/plugin_verify.go`, `extractVisibleSubtree` | One subtree for one plain path, in its full path | Extends: a `*` in the path stands for each entry of a list. One function lists the entries, and every caller of a declared root uses it |
| Provider needs | `internal/component/plugin/registry/config_need.go`, `ConfigNeed` with `AnyEntry` | A path that crosses a list pulls a provider | Extends: only the moment of the declaration changes. The path form exists |
| Walk of the `ze:backend` annotations | `internal/component/config/backend_gate.go`, `walkBackendListMap` | Judges each list entry and names it in the path | Extends: the features and the secondary selectors get the same walk |
| A question to the local profiles only | `internal/component/aaa/command_args.go`, `AuthorizeLocalScope` | Goes through each wrapper of the authorizer and asks no server | Extends: the second look of D-4 takes the same way. It is a question of its own, because `AuthorizeLocalScope` applies the default of the profile |
| Boot holder check | `internal/component/config/dataplane_start_exclude.go`, `leavesOutBootHolder` | A start refuses instead of leaving out what holds the start | Used as it is: it holds for a path below `network/instance` |
| Static routes of a named table | `internal/plugins/static/config.go`, `parseRoutingTableStaticRoutes`; YANG grouping `static-routes` | `static { route ... }` inside `routing { table <name> }` | Extends: the same grouping and the same parser, a third place |
| One Loc-RIB for each table | `internal/core/rib/locrib/table_set.go`, `TableSet.Table`; `internal/core/rib/routeinstall/sink.go`, `NewForTable` | `connected` publishes the prefixes of each instance | Used as it is, by static, in the way of `internal/plugins/connected/instance.go` |
| Consumer factories | `internal/component/config/redistribute/consumer_factory.go`, `ConsumerFactory` | `redistribute` builds the BGP consumer | Extends: one consumer for each table that has the destination |
| Interface uses | `internal/core/networkinstance/interface_use.go`, `InterfaceUse.InInstance` | Judges the interfaces that a feature names inside an instance | Used as it is, by static |
| The line reader and the resolver | `internal/component/plugin/server/command.go`, `resolveLine`; `handler.go`, `ReadStreamLine` | One place answers which command a line names, for each surface | Extends: this place takes the instance out of the line, so accounting, authorization, dispatch and streams agree |
| The opener of the BFD loops | `internal/component/bfd/reopen.go`, `startReopener` | Opens a loop again when the device returns | Replaces: the worker moves to a new core package, `internal/core/vrffollow`, and BFD becomes its first user. A second worker beside it would be a copy |
| Doctor check of the instance devices | `internal/component/iface/doctor_instance.go`, `checkInstances` | Names a device that is absent, and the fix | Used as it is: static adds no second message for the same fault |
| Kernel route recovery | `internal/plugins/fib/kernel/monitor.go`, `handleExternalChange` | Writes back a route that the kernel dropped | Used as it is: static programs nothing itself for an instance |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/plugins/networkinstance` | "Because the routing protocols and services of Ze run in the default instance only. An" | agrees | True after 4a: a static route is no protocol, and it runs in each instance that has the block. Protocols and services follow in 4b to 4g |
| `docs/architecture/static-routes.md` | Static Routes | `internal/plugins/static` | "in the MAIN table, or in the table of a network instance, becomes a path in the" | agrees | The page says so since step 5. A route of a `routing table` still goes straight to the data plane |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/plugins/static` | "bus, from `emitRouteChange`, which emits every main-table route: forward," | agrees | The next section, "A route of a network instance goes the same way, in its own table", says that this also holds for a route of an instance, and that a batch names its table |
| `docs/architecture/static-routes.md` | `show rib static` is answered by the static plugin | `internal/plugins/static` | "programmed main-table route, every named-table route and every skipped route," | agrees | The section says that `table` is the name of the instance for a route of an instance (D-6), and what the instance form lists |
| `docs/architecture/static-routes.md` | Table selection and interface-only next hops | `internal/plugins/static` | "Routes in a named routing table are not redistributed: the emit path returns early" | agrees | A route of an instance is in no `routing table`: it goes to the consumers of that instance |
| `docs/architecture/static-routes.md` | Startup ordering and emit rules | `internal/plugins/static` | "The plugin loads when the config carries a top-level `static { }` root, OR" | agrees | The section also says since step 5 that a `static` block in an instance loads it, by a need that static declares |
| `docs/architecture/aaa-tacacs.md` | Authorization arguments are enforced | `internal/component/tacacs` | "A line typed with a pipe chain is authorized as the dispatcher reads it: after" | agrees | The section says since step 7 that a line for one instance is authorized as the bare command (D-4). The chain stays on it |
| `docs/architecture/aaa-tacacs.md` | Accounting hangs off one dispatch point | `internal/component/tacacs` | "line for one network instance: the records keep the instance, and the server judged" | agrees | For the instance form, accounting gets the full line, and authorization the bare one (D-4) |
| `docs/architecture/aaa-tacacs.md` | Authorization arguments are enforced | `internal/component/tacacs` | "The server also reads a line without its network instance, and the words of the" | agrees | The instance is taken out of the line for the server (step 7) |
| `docs/architecture/aaa-tacacs.md` | Authorization arguments are enforced | `internal/component/tacacs` | "local fallback judges the same tokens." | agrees | The section says since step 7 that the local profiles are more than the fallback for the instance form (D-4) |
| `docs/architecture/config/apply-ordering.md` | A change of the network instances | `internal/component/iface` | "device is before and after the commit. When nothing moves and each named instance has its VRF" | agrees | The page says since step 4 that an absent device adds the two operations |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/iface` | "Apply interface changes first, then SSH access and" | agrees | A lost device is made in the part that changes interfaces (AC-31) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` | "main table. Two of them, `connected` and `static`, also install the routes of a" | agrees | A static route of an instance installs in the table of that instance, and the page says so (step 5) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` | "A static route enters when it is in the MAIN table or in a" | agrees | The page says since step 5 that a static route of an instance enters the Loc-RIB of its table |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` | "peers' addresses belong to the main table." | agrees | LDP stays in the default instance |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "network instance's table has a number and no name, so its" | agrees | A row of `show rib` for an instance writes `table` null, and the number in `attributes.table-id`. A forked system RIB has no name for a table. `show rib static` and `show rib connected` write the name |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "with its table, once for the first address that covers it, and withdrawn there with" | agrees | The page says since step 6 that `connected` also emits the prefixes of each instance, with its table |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "placements answer alike. `show rib rpf` reads the main table, and" | agrees | The page says since step 7 that the instance form reads the table of the instance (AC-7) |
| `docs/architecture/forked-route-install.md` | A sink per installer, not a remote Loc-RIB | `internal/component/plugin` | "table of a network instance for a sink of `routeinstall.NewForTable`. The connected" | agrees | Static uses such a sink when it is forked, as `connected` does |
| `docs/architecture/config/syntax.md` | network (network instances) | `internal/component/config` | "the missing option, `CONFIG_NET_VRF`. Any other key inside an instance (`bgp`, `ospf`, `isis`," | agrees | The page says since steps 5 and 6 that an instance accepts `static` and `redistribute`. The other keys stay unknown until their child |
| `docs/features/interfaces.md` | Capability Table | `internal/component/iface` | "Routing protocols and services run in the default instance only, so a `redistribute` rule of an instance is refused." | agrees | True after 4a: an operator can commit no rule in an instance before 4e-2 |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/config` | "Config root name" | agrees | The table of the section fields has three rows more since step 1: the instance, its table and its interfaces |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "Removal remains provisional until the whole reload is accepted. On rejection," | agrees | It holds for a plugin whose only block stands in an instance: the restore finds that block with the function of step 1 |
| `docs/architecture/api/process-protocol.md` | Config Reload Protocol | `internal/component/config` | "Config root name" | agrees | The second table has the same three rows |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin` | "Config roots the plugin reads but does not own." | agrees | The page says in "A block inside a network instance", since step 1, that a declared path may cross the list of instances with `*` |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin` | "Config roots the plugin owns. A present root auto-loads the plugin, except a path with `*`" | agrees | The need that goes with such a path loads the plugin (K-2) |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin` | "The owner may register before or after that call: the need passes the same checks at once and waits for its owner" | agrees | The seal refuses a need whose owner never came (K-3) |
| `docs/architecture/plugin/plugin-system.md` | Startup phases and callbacks | `internal/component/plugin` | "single judgement `registry.JudgeDataPlaneWriter`. When any plugin that will run" | agrees | The section says since step 1 that a producer that a need loads counts only when the path of the need is configuration that it declares. An IGP that `ls-export` loads runs and is not counted at boot |
| `docs/architecture/doctor-and-health-checks.md` | The predicate decides more than the refusal | `internal/component/kernelcap` | "No FIB writer chosen, a plugin that declares `NeedsDataPlane` (LDP, RSVP-TE and others), and `interface { backend }` is `kernel` or absent" | agrees | The two rows below it, added in step 1, say when a producer that a need loads counts |
| `docs/architecture/doctor-and-health-checks.md` | Plugin lifecycle checks | `internal/component/plugin` | "hold a `NeedsDataPlane` producer, no `ProgramsFIB` plugin is selected or configured" | agrees | The row also counts the producers that own the block of a held need, since step 1 |
| `docs/architecture/doctor-and-health-checks.md` | Event codes | `internal/component/bfd` | "while they cannot be opened on their VRF device, and an error event when the sockets on the old" | agrees | The page says since step 9 that only the old sockets give the event. BFD can always follow the device |
| `docs/architecture/iface/management.md` | The doctor compares the kernel with the applied config | `internal/component/iface` | "`ip` or `sysctl` command that puts the one thing back, or `ze request restart` where Ze has" | agrees | The section says since step 4 that a commit that changes `network` or `interface` also makes a lost device again. The restart stays a correct fix |
| `docs/architecture/plugin/plugin-relationships.md` | 7. Config Transaction Participation | `internal/component/plugin` | "(`network/instance/*/<block>`) takes part when that block, the table or the" | agrees | A change of one block concerns its owner only, since step 1 |
| `docs/architecture/core-design.md` | Redistribute Origin ASN and Community | `internal/component/plugin` | "this feed. Its named-table routes remain excluded." | agrees | True for a `routing table`. The next sentence says since step 5 that a route of an instance is sent with its table |
| `docs/architecture/core-design.md` | Redistribute Late-Join Replay | `internal/component/plugin` | "`ReplayID` back to the one peer, applies the destination-scoped `Accept` filter, and" | agrees | "Redistribution stays in one routing table", added in step 3, says that the target of a replay and each import rule belong to a table |
| `docs/architecture/api/commands.md` | Query RPCs | `internal/component/plugin` | "the `show rib` routes envelope of every static route (main table, named tables, network instances, skipped)" | agrees | The page says so since step 5. The instance form lists one instance |
| `docs/architecture/api/commands.md` | The stream route partitions in one lookup | `internal/component/plugin` | "accounts and authorizes the line as read (`command.StreamLine.Text`), chain" | agrees | The section says since step 7 that a line for one instance is accounted whole and authorized as the bare command (D-4) |
| `docs/architecture/api/commands.md` | The dispatcher takes the line with its pipe chain | `internal/component/plugin` | "Accounting, authorization and audit then see one command whatever letters were" | agrees | The sentence is about letters. "A line for one network instance", added in step 7, says which line each of the three reads (D-4) |
| `docs/architecture/api/commands.md` | The dispatcher takes the line with its pipe chain | `internal/component/plugin` | "a string authorizer receives the line as read; a typed one the command, its arguments, then the chain tokens, for authorization only." | agrees | The same row says since step 7 what holds for a line for one instance (D-4) |
| `docs/architecture/api/commands.md` | Per-command declarations: what a command says about itself | `internal/component/plugin` | "provider-selected a second time, so a profile is judged on the canonical line" | agrees | For the instance form the bare canonical line decides, and a deny entry for one instance can refuse the full one (D-4). "A line for one network instance" says so, and that a provider answers in the instance |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin` | "provider, typed or rewritten from `show rib <p>`, is authorized as read and" | agrees | The page says since step 7 that the bare line is authorized for one instance, and that the forwarded request names the instance |
| `docs/architecture/web-interface.md` | Per-User Editor | `cmd/ze/hub` | "schema checks, remote pipe validation, original command authorization and START/STOP" | agrees | No stream declares the instance form in 4a, so step 7 left the page as it is |
| `docs/architecture/diagnostics/path-mtu.md` | The run | `internal/component/mtu` | "(`iface.RouteLookup`, then `iface.GetInterface` for its MTU), or the route" | agrees | True for the bare command. "The run in a network instance", added in step 8, says that the route and the probes are those of the instance |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "routes name no VRF, so their sessions run in the default instance, whose loops" | agrees | It stays true in 4a, and D-1 refuses the leaf that would make it wrong in an instance |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "worker looks on its clock, after 1 second at first, then after twice as long each" | agrees | The worker also runs in a process with no event bus. A missing device keeps the session waiting and fails no commit (step 9, D-8) |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "that, the interface monitor publishes `created` for each new link, and the" | agrees | With no event bus the worker looks on its clock alone (step 9, D-8) |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/component/bfd` | "BFD cannot close the old sockets" | agrees | It is the only event that stays: BFD can always follow the device (step 9) |
| `docs/architecture/web-workbench-pages.md` | Interfaces and IP | `internal/component/web` | "Routes are capped at 1000 rows and the cap is passed to `ListKernelRoutes`," | agrees | The page names the instance of its table, and the cap stays |
| `docs/architecture/diagnostics/production-diagnostics.md` | Registrable support bundle modules (`internal/core/supportreg`) | `internal/component/support` | "`internal/component/support/register.go` registers all 20 existing static" | agrees | No module is added. The one for the routes names the instance of each table |
| `docs/architecture/ddos/cp-survival-5-detect-5-characterization.md` | Resolving the victim | `internal/plugins/ddos` | "this can find an address the router owns. It does not correct a wrong victim," | agrees | An address of a named instance is an address that the router owns |
| `standards/rfc/short/rfc8893.md` | Compliance Checklist | `internal/plugins/redistribute` | "[RFC8893-3-1] [MUST] BGP implementations supporting RPKI-based origin validation MUST provide the same policy configuration primitives" | agrees | A redistribution filter keeps its validation test. The origin AS that it uses is the one of the table (K-9 (3)) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin` | "a command that parses a config starts each declared external program" | agrees | How a program is started does not change. A program with a path below an instance gets sections |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of the yang we pre-compiled" | agrees | The new YANG goes through the same cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Git gets the YANG source, and no generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature X" | agrees | The BFD leaf of a static next hop comes with the grouping. In an instance it is refused, and no other module defines it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BGP leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Standardize all BFD clients on the BGP form" | agrees | The refusal of D-1 follows the spelling in force: `bfd-profile` today, `bfd { profile }` after that work |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "offers adoption when it opens" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by identity (account and origin)." | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Adopting requires the `config set` permission" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the same user and the same origin are offered for" | agrees | Editing sessions do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs are verb first" | agrees | No session verb changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The allow and deny source lists of a service are checked by the service" | agrees | No service changes (4b) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same allow and" | agrees | WireGuard does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is Ze's one named list of addresses and prefixes" | agrees | A static block names no address list, and a redistribution filter uses the global groups by name |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "a deny, drop or reject rule that names an empty address group is" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "may stand alone in any address list and means nobody" | agrees | No address list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is accepted and blocks nobody: writing `none` is explicit" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is superseded where it refuses a blocking rule naming a group that" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references by `@name` lives under" | agrees | `policy` stays global. An instance has no `policy` block |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each source of its members by the form of its" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a defined empty group alongside other members." | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A nonempty group with no address of the table’s family is refused" | agrees | No firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The longest matching prefix wins across service `allow-from` and" | agrees | No service changes (4b) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Equal-length matches on both service lists deny access." | agrees | No service changes (4b) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A management access change that would lock out the committing session" | agrees | No service moves in this child. The check of the interface component stays |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `policy` is not touched, and a block of an instance gets the same protection (K-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "row above stands with the earlier-configuration start path: startup" | agrees | The refusal of a block in an instance leads to the same earlier configuration (K-14) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Investigate chained set lookups and XFRM marks" | agrees | IPsec policies do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group has at most one membership source" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use the group-level `invert yes` modifier for the complement of" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The two 2026-12-18 rows above are superseded" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "beside `address-group`, `port-group`, `interface-group`, `mark-group`" | agrees | The groups do not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "factor it into a reusable grouping or typedef and reach it through" | agrees | `static` uses its grouping a third time, and `redistribute` gets one (steps 5 and 6) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "for IS-IS and OSPF key references" | agrees | No key reference is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every service that contacts a configured server states the source" | agrees | No client changes (4c) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The source address of the row above is set on each server, not once" | agrees | No client changes (4c) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Ze has no built-in server." | agrees | No server is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An IPsec peer that Ze connects to follows the source address rule of a" | agrees | IPsec does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Completion lists the well-known public DNS servers" | agrees | The completion of servers does not change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "On a service that binds its own listeners" | agrees | No listener changes (4b) |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "The token-position rule for operational commands stays unchanged." | agrees | The command after the instance name is the bare command, word for word |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "configuration paths are `bgp epe` and `bgp ls-export`" | agrees | Both stay at the top level |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/sysrib` | "The RIB code the reactor code are based on the same commit compile" | agrees | Neither the RIB of BGP nor its reactor changes its set of families |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start interfaces first, then configured SSH independently of BGP" | agrees | A lost device is made in the part of a commit that changes interfaces, before SSH |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start eligible routing protocols in ascending order of configured" | agrees | No protocol is started for an instance yet |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start configured SSH without waiting for VPP firewall programming." | agrees | The start of SSH does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Stagger eligible routing protocol starts by one second, starting the" | agrees | The order of the starts does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Measure one second between the beginnings of successive protocol" | agrees | The order of the starts does not change |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "when any eBGP peer is configured, and by `rib distance ibgp`" | agrees | The order of the starts does not change |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/tacacs` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR" | agrees | No client changes (4c). The rights of a user are judged by the same server answers |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/resolve` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Name resolution does not change |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/resolve` | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Name resolution does not change. `show mtu host` takes an address only |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/resolve` | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Name resolution does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "modifies an existing config line (such as inserting automatic members" | agrees | No automatic member is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Everything on the bus is a participant named by its configuration path." | agrees | Static stays one participant. A participant for each instance is of 4e (K-18) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "replaces the destinations its messages have by registration" | agrees | No destination on the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "limits who may address a participant. Absent means everybody" | agrees | No rule on the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "exist on every participant: absent means everything declared, empty" | agrees | No rule on the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "compile into one filter per participant" | agrees | No filter on the bus changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "The bus does not arbitrate between participants" | agrees | The table of a route change selects a consumer, and gives nobody a priority |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "One display shows every registered default beside what the operator" | agrees | The display does not change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Keep allowing plaintext gNMI on loopback" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | The instance form is judged after the login, as the bare form is |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "Route distribution that is not normal BGP distribution is controlled" | agrees | No BGP distribution changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "goes to a destination peer on the direct rail" | agrees | No BGP distribution changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "The dissemination role graph is compiled once per input generation" | agrees | No BGP distribution changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin` | "commits its recorded changes (delta against its starting configuration)" | agrees | The commit of API sessions does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge of the tree is a screen display only." | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | The printer does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is the line that opens a context" | agrees | The view does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares its key with another entry of" | agrees | An inactive block or instance gives no section |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "refuses a config name the folder's store holds as a stored config" | agrees | The editor does not change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The password of a configured peer is always bound to the peer's own" | agrees | No peer changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A BGP configuration where the address of a single peer is inside the" | agrees | No peer changes |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Every registered environment setting automatically exposes a matching" | agrees | No environment setting is added |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Configuration settings remain in their own configuration blocks" | agrees | `static` and `redistribute` stand in the block of their instance |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "precedence is strictly (1) command-line option, (2) environment" | agrees | No environment setting is added |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "selects which configuration file Ze uses by default" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Ze writes logs to a bounded in-memory buffer accessible from the CLI" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "organized by output type (`stderr`, `stdout`, `kmsg`, `syslog`), with" | agrees | Not touched |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "supports multiple syslog hosts (each with its own address or hostname" | agrees | Not touched (4c) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The pipe wins: a command path names the subject and stops" | agrees | The instance is the first part of the subject. Nothing is added after the command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A pipe operation works on the answer of the command before it." | agrees | The pipes work on the answer of the instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker does not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "a record holding scalar keys beside a nested list renders" | agrees | The renderers do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "and interface/IP migration are declarative through configuration" | agrees | A static route enters or leaves an instance by commit |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Each operational subject owns one rich, logically nested data tree." | agrees | The instance form answers the same tree for one instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "are standard pipe commands across subjects" | agrees | They work after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "fits the terminal horizontally" | agrees | The renderers do not change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Identity-keyed maps no longer exist in" | agrees | The answers are lists of rows |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Uniform route payload shape and pipe lookup" | agrees | The rows keep the fourteen core keys. `table` gets the instance name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "keys declares one default selector" | agrees | The bare command keeps its declaration, and the instance form uses it |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "When the one word typed after a command names a view that command" | agrees | The rewrite runs on the command after the instance name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A word left over after a command's declared grammar" | agrees | It is refused after the instance form too |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "a word typed after the command is the value of that default key," | agrees | The same after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "the value is a registered BGP address-family name only" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Before the first release Ze owes no backward compatibility to its own" | agrees | The table number 0 of an event gets no second meaning and no bridge |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "whose name is the name of one of that command's child commands" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A configured object whose name is the word of a child command" | agrees | The instance name has its own position, after the word `instance` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "is an IP form and only an IP form, as on other routers" | agrees | The same after the instance form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "is pre-processing: it narrows the command's own data" | agrees | The owner narrows the rows of the instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "The BGP peers are their own subject, `show bgp peer`" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "form: the session state name when the session is not established" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "Every operational JSON key and every displayed CLI table heading is" | agrees | A new key is `network-instance` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "On `show bgp peer`, the default key is `name`." | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "matching one remote IPv4 or IPv6 address" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "selects peers in remote AS 65001" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "selects a configured name only. A remote address, list or address" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin` | "A named commit holds announcements through its own action" | agrees | No BGP command changes |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | The looking glass does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Login form + session cookie (matching the web UI)" | agrees | Login does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Login does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Enforce each authenticated user's RBAC profile against the underlying" | agrees | The bare command decides, on the web page too. Only a deny entry written for the instance form refuses more (AC-13, D-4) |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "is sent to the login page and returned to the page it asked for after" | agrees | Login does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "The shared-secret authentication mode, and the leaf that holds its" | agrees | Login does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "The looking glass is a public service that needs neither TLS nor" | agrees | The looking glass does not change |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The looking glass does not change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an" | agrees | Restore does not change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Hold affected BGP evaluations while the firewall switches the complete" | agrees | BGP evaluations do not change |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "or that reads only what the Linux kernel sees of the traffic, while" | agrees | AC-4 applies it inside an instance |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "by one verdict that is the same at each" | agrees | AC-4: the start gives the message of the commit |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | The firewall does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Every data-plane selector names the plane it programs" | agrees | No selector is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "BGP egress next-hop rewriting belongs exclusively in the export filter" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "are BGP engine steps compiled into `policychain.Chain` (parallel to" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "use standard last-write-wins folding" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "applies only to forwarded routes and preserves the originator-chosen" | agrees | No BGP filter changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Every automatic filter-chain member Ze inserts" | agrees | No member is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The configuration of one service never makes `ze start` exit or refuse" | agrees | No service changes. A static route is no additional service |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "is superseded for the start: ze starts, that feature stays off" | agrees | The row of 2026-11-29 limits it to the additional services. A block of an instance is not one (K-14) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | K-14 and AC-4 apply it to the blocks of an instance |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "rows above stand with the earlier-configuration start path: a service" | agrees | A start that refuses a block in an instance leaves nothing out, and Ze runs the last configuration that ran |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Each plugin registers its own implied entry in" | agrees | Superseded on 2026-12-14. No such entry is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "ze keeps only the management plane running" | agrees | Superseded on 2026-12-14. No such mode is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Keep existing plugin failure handling." | agrees | One static plugin serves all instances, and its failure is handled as today |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "reaches the peers without the reactor lock" | agrees | The reactor does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "The two reactor commands that write to a peer's session under the" | agrees | The reactor does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "is reported for the affected peers. Ze remains in service" | agrees | No peer changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "An accepted configuration commit retries every BGP neighbour" | agrees | A commit of a block in an instance is a commit, so it retries them too |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "are leaf-lists, so the config editor adds, removes and places one" | agrees | The firewall does not change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Table-0 MPLS ingress pushes flow through" | agrees | They stay in the main table |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Both profiles judge the instance form as the bare command (K-8). A deny entry that matches the bare command too is skipped on the full line, so it takes no right away (D-4) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "A BGP prefix-list entry may name an address group" | agrees | Prefix lists are global and used by name |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Ze accepts by default a second BGP session whose neighbor presents a" | agrees | No peer changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin` | "Ze never starts with a policy route" | agrees | Policy routes do not change |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "runs inside the daemon only, for now" | agrees | Only the table in its route events changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "Every engine operation names the message it carries or `none` with a" | agrees | No operation is added. Requests of today get new fields |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | The queues do not change |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "a plugin that only an optional dependency edge loads" | agrees | The need of an instance block is a written block, so it stays strict |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin` | "mints one internal, non-wire boolean grant" | agrees | The grant does not change |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/plugin` | "key that declares a value check completes its value from that" | agrees | The completion runs on the command after the instance name |
| `docs/architecture/fleet-config.md` | Design decisions | `cmd/ze/hub` | "A reload that changes the certificate a serving hub's managed listener" | agrees | Fleet does not change |
| `docs/architecture/fleet-config.md` | Design decisions | `cmd/ze/hub` | "An authorized operator can commit the first or a later version of a" | agrees | Fleet does not change |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "checks only the kernel capabilities it actually requires" | agrees | No interop scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/plugin` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/plugin` | "Every shipped optional feature is default-on and compile-out-able" | agrees | No feature is added that needs a tag. Network instances and static have none today (A-2) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "The looking glass may serve plain HTTP, because what it publishes is" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "The web and looking glass use the shared `listenerTLSMaterial`" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "A certificate that cannot be presented never stops ze from starting." | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "answers on every listener the operator configures, HTTP or HTTPS, and" | agrees | No listener changes |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp` | "The BGP RIB resolves next hops against directly connected networks" | agrees | The BGP RIB stays in the main table, whose connected routes do not change |
| `docs/architecture/fleet-alarms.md` | Design decisions | `cmd/ze/hub` | "After the configured offline grace period from declaration" | agrees | Fleet does not change |
| `docs/architecture/mcp/overview.md` | Design decisions | `cmd/ze/hub` | "MCP gives no access to a caller that did not log in." | agrees | The instance form is judged after the login, as the bare form is |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Replace `firewall domain-group` with an address group" | agrees | The groups do not change |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Move the bounded change log for sourced address groups" | agrees | The groups do not change |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `cmd/ze/hub` | "An enabled image server names the interfaces it listens on" | agrees | The image server does not change |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Not touched |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/resolve` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Name resolution does not change |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/plugin` | "The automatic update is for Linux only." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "An install of Ze that is not a package lives under /usr/local" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The launcher runs the latest installed version" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "Old versions are kept: installing a version removes no other." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "The version commands take the spelling the CLI grammar requires" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "There is no install.sh." | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "Ze does not require root to run." | agrees | A bind to a device needs the network capabilities that making the device needs already |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "A first-release version directory holds ze alone" | agrees | Installation does not change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin` | "the generated ze.service unit emits the root-privileged kernel-module" | agrees | Phase 3 owns the loading of the module `vrf` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "answers a route refresh the way ExaBGP does" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | It declares no path below an instance, so it gets no new section |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "The routes of a migrated ExaBGP script skip the RIB, and the switch is" | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin` | "UPDATE delivery at Stage 5 `ready` using Ze's positional wire grammar" | agrees | Not touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp` | "The RIB owes no order between different prefixes it sends together" | agrees | The tests compare sets of routes, and no order |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Static policy groups hold values without per-entry expiry." | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "All firewall tables referencing a dynamic policy group share its" | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Refresh the shared expiry of a learned address on each successful" | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "restrict each `dynamic` address group to at most one firewall table" | agrees | The firewall does not change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin` | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | The firewall does not change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp` | "Record the exact count, latest reason and time for each peer and route" | agrees | BGP forwarding does not change |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | The role plugin does not change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device by default" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only an explicit answer" | agrees | Not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "no `request interface` mutation command" | agrees | A lost device comes back by commit, and no command makes it |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp` | "A peer filtered by IRR does not start until its list is downloaded." | agrees | No peer changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp` | "Lists refresh at the configured interval." | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in" | agrees | None is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "runs the first flip immediately, then coalesces bursts" | agrees | The reactor does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "is the candidate family toward the peer whose answer changed" | agrees | The reactor does not change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "A peer's link scope is published by the watch fan-out" | agrees | The reactor does not change |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib` | "When a primary link fails, fib-kernel itself rewrites each protected kernel route" | agrees | The kernel writer does not change. Only the doctor check of the dummy writer counts one producer more |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib` | "Fast-reroute metrics are split by layer: OSPF reports the backups SPF computed" | agrees | No metric changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged." | agrees | VPP refuses a named instance, so no row on VPP is touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "through a systemd unit, or by starting the binary directly, as it does" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a failure, when the VPP process is alive, forwarding continued" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze reflects it in its own model and makes sure IGP and BGP peers are" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Blackholing during the restart is accepted." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze cannot be sure that an OS update will not change the unit's settings" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence of data" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop limit (N restarts inside a" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no withdrawal" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts VPP only in a way that it controls" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Who starts VPP and which VPP runs are two questions." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | VPP is not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "A commit that removes an address BGP uses is refused" | agrees | BGP runs in the default instance only until 4e-2, and 4a changes no peer |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp` | "The loss of its local address does not stop an established session" | agrees | 4a changes no peer. The contract K-19 of the parent follows both decisions |
| `docs/research/l2tpv2-ze-integration.md` | Design decisions | `internal/component/l2tp` | "The rate of a subscriber has one setting for every backend" | agrees | No setting of a subscriber rate changes. L2TP only states the table of its routes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze's own VPP build is always installed with Ze: no installation of Ze" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP, the one installed with Ze." | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to VPP version 26" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's VPP, test images included" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "nFPM stays the tool that assembles the package" | agrees | VPP is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The first release ships the Linux kernel data plane and carries no VPP" | agrees | This child builds the Linux half only |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Not touched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp` | "is a same-session write that carries the stored sent receipt" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The proposed alarm defaults apply together." | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Show a new alarm only if fresh samples qualify." | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "When a critical alarm becomes visible again after its cause clears" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Leave unstarted devices on their prior version" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Add the device Alarms tab" | agrees | Fleet does not change |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Do not build the fleet interface in ze by default" | agrees | Fleet does not change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | Graceful restart does not change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "Preserve LLGR_STALE on every further advertisement of a route" | agrees | Graceful restart does not change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp` | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by" | agrees | Graceful restart does not change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "is resolved by the VPP lifecycle rules: a live VPP that Ze cannot" | agrees | VPP is not touched. Only the table in the route events of PPPoE changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "retained owners are read back by exact identity over the new connection of the same pidfd-proven process, and cleaned there" | agrees | VPP is not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "Adoption happens only inside the single VPP loss timer: a reconnect to" | agrees | VPP is not touched. The next row of that page supersedes this one |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/component/l2tp` | "resolves on the VPP lifecycle's two recovery forms" | agrees | VPP is not touched |
| `docs/architecture/container/image-store.md` | Design decisions | `internal/component/command` | "warns when a container's writable layer or volume reaches 90% of its storage cap" | agrees | No storage check changes |
| `docs/architecture/container/image-store.md` | Design decisions | `internal/component/command` | "proposes a larger cap first, and the command that clears the layer only when" | agrees | No storage check changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration: a block below `network/instance/<name>`, in a file, a commit or a reload.
- Command: a line whose verb is followed by `network instance <name>`, from SSH, the CLI, the web page or the API.
- Kernel: a link event for a VRF device.

### Transformation Path
1. The checks of the configuration judge the tree: YANG, the instance validator, the data plane verdict and the redistribution rules.
2. The engine lists the entries of each declared path with a `*`, and makes one section for each entry that has the block.
3. The static plugin parses each section into routes with the table of the instance.
4. Each selected next hop set becomes a path in the Loc-RIB of that table. The system RIB selects, and the kernel FIB writes the route to that table.
5. Static also emits a route change with that table. `redistribute` offers it to the consumers of that table only.
6. A command line is read once. The reader takes the instance out. Accounting and the audit log get the full line, the bare command is authorized, and the owner gets the command and the instance.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | The section messages and `execute-command` get new fields (census below) | No |
| Plugin ↔ Plugin | `RouteChangeEntry.Table` on the event bus, and a consumer found by table and name | No |
| Ze ↔ Kernel | Lookups and probe sockets that name the device of the instance | No |

### Changed-Wire Census

**Search evidence:** the census of the parent, checked again for this child over `pkg`, `internal` and `cmd` with the terms `ConfigSection`, `ConfigDiffSection`, `ExecuteCommandInput`, `CommandDecl`, `OriginAdmissionSnapshot` and `RouteChangeEntry`. Positive control: the search finds the known pair of `dispatcher.routeToProcessWithEvents`, which builds the `execute-command` request, and `pkg/plugin/sdk/sdk.go`, which reads it. An implementer repeats the search before the step that changes the wire.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Configuration sections | writer | `pkg/plugin/rpc/types.go`, `ConfigSection`, `ConfigDiffSection`; `internal/component/config/plugin_verify.go`, `BuildReloadSections`, `BuildEndpointDiffs`; `internal/component/plugin/server/startup.go`, `deliverConfigRPCWithRefresh`; `reload.go`, `buildDiffSections`; `reload_compensation.go`, `reloadConfigSections`; `config_tx_bridge.go`, `diffSectionToDiffRPCSection` | Each builds a section from a root | Step 1 adds the instance, its table and its interfaces, absent for the default instance. The section of the default instance keeps its bytes |
| Configuration sections | reader | `pkg/plugin/sdk/sdk_callbacks.go`, `ConfigureHandler`, `ConfigVerifyHandler`, `ConfigApplyHandler`; `pkg/plugin/sdk/config_tx.go`; the plugins | A plugin finds its section by the root | Step 1 hands the fields on. A plugin whose path crosses no list sees no change |
| Configuration sections | reader | `internal/core/ipc/yang/ze-plugin-callback.yang`, `rpc configure`, `list section` | The list has `root` as its key | Step 1 adds the leaves, and the list loses its key (parent census) |
| Configuration sections | reader | Third-party plugins, outside the repository | `docs/plugin-development/protocol.md` documents them | No change until a plugin declares a path that crosses the list |
| `execute-command` request | writer | `internal/component/plugin/server/command.go`, `routeToProcessWithEvents`; `system.go`, the completion request; `subsystem.go` | Each builds `ExecuteCommandInput` | Step 7 adds the instance, absent for the default instance |
| `execute-command` request | reader | `pkg/plugin/sdk/sdk.go`, `sdk_callbacks.go`; `internal/component/plugin/ipc/rpc.go` | Decode it for the handler of the plugin | Step 7. A named instance reaches only a command that declared support |
| Stage 1 registration, `commands` | writer | `pkg/plugin/rpc/types.go`, `CommandDecl`, filled by each plugin through `pkg/plugin/sdk` | A plugin declares each command that it owns | Step 7 adds the statement that the command answers in an instance. Absent means that it does not |
| Stage 1 registration, `commands` | reader | `internal/component/plugin/server/command_registry.go`; `internal/core/ipc/yang/ze-plugin-callback.yang` and the registration schema beside it | The dispatcher keeps the declaration for each command | Step 7 reads the statement. An existing plugin declares nothing and keeps its behavior |
| `origin-admission-lookup` answer, `snapshot.table` | writer | `internal/component/bgp/redistribute/admission.go`, `bgpAcceptedSource` | Copies the table of the entry | Step 3: the value for the main table goes from 0 to 254. The shape is the same |
| `origin-admission-lookup` answer, `snapshot.table` | reader | `internal/component/bgp/reactor/origin_admission.go`, `originSourceFromAdmission`, `acceptedCurrent` | Compares two snapshots and never tests for 0 | No code change. A test adds and withdraws with 254 |
| Route change events | writer | The producers of the parent's table "Producers of redistribution events" | Only static sets a table, and it sets 0 | Step 3 makes each one state 254. Step 5 and step 6 add the tables of the instances |
| Route change events | reader | `internal/plugins/redistribute/redistribute.go`, `handleBatch`; `replay.go` | Offers each entry to each consumer by name | Step 3 reads the table, drops 0 and reports it |

### Integration Points
- `internal/component/config/plugin_verify.go`, `BuildEndpointSections` - gets the expanded paths, for a boot, a commit and a reload.
- `internal/component/plugin/server/command.go`, `resolveLine` - answers the bare command and the instance.
- `internal/core/rib/locrib/table_set.go`, `TableSet.Table` - static publishes here for an instance.
- `internal/core/vrfnet` - the bind of the probe sockets.
- `internal/core/vrffollow` - the follower.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | A route of an instance goes through its Loc-RIB, the system RIB and the FIB plugin, as a route of the main table does |
| No unintended coupling (components stay isolated) | Yes | `vrffollow` is in `internal/core` and imports no component: the bus, the clock and the reader of the links are given to the follower |
| No duplicated functionality (extends existing, does not recreate) | Yes | One worker follows devices, one grouping holds the static YANG, one function expands a path |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No packet path changes. The redistribution batch keeps its pool |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | A plugin declares its path, a source declares that it has routes in an instance, a command declares that it answers in one |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The dispatcher has no list of verbs (K-7). The engine has no list of sources (K-9 (4)). Completion reads the statement of each command |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No sysctl needs a value for each instance (parent A-4) | The settings of Linux are for each interface, and a VRF device is an interface | Step 5 adds a setting | `ni-static.ci` forwards traffic through `red` | unvalidated |
| A-2 | Each build of Ze has the network instance plugin, so the augment of static and its need always find their target. The parent's A-6 names a build without it, and no such build exists | `feature-gates.txt` has no row for the network instance plugin or for the static plugin (only for the VPP backend of static), and `internal/component/plugin/all/all.go` imports both with no build tag | A later tag on network instances also has to cover the augment and the need. The seal of step 1 refuses a need whose owner never registers, so such a build says so at its start | Read in the source on 2026-12-24. There is no build to run | validated |
| A-3 | When an operator makes the device again by hand and puts the interface back, the FIB plugin writes the static routes of the table again, with no help from static | `handleExternalChange` starts a recovery for each connected route that the kernel adds, and its key has the table | Static asks for its routes again from the follower | `ni-static.ci`, case (b) of AC-10 | unvalidated |
| A-4 | A socket bound to the VRF device reads the cached path MTU of the table of that device | The kernel keeps the exception on the route, and the route lookup of a bound socket uses the table of the device | `KernelPathMTU` has to ask with a route request that names the device | `ni-cli.ci`, with two different path MTUs for one address | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | One reader of a declared root is missed in step 1, so a boot delivers a block and a reload does not | A commit that changes only the block of `red` reaches no plugin | `TestNestedInstanceConfigDelivery` runs the four ways: boot, change of one leaf, an instance added or removed whole, and a removal that is undone. Step 1 lists each reader. An instance that is new arrives as one key, `network` or `network/instance/red`, and not as the path of the block |
| R-2 | A producer still sends table 0 after step 3, and its routes disappear | The report for table 0 is raised in a test of that producer | All producers change in one step, and one test asks each registered producer for its table |
| R-3 | The instance form gives a right that the bare form refuses | `TestInstanceCommandUsesBareAuthorization` | The instance is taken out before the one place that authorizes. Each surface that streams uses the same reader. An authorizer that cannot answer the second look of D-4 refuses the instance form, so a wrapper that is missed gives no right |
| R-4 | A redistributed route of `red` reaches the default instance (parent R-5) | `TestRedistributionStaysInTable` | Step 3 lands before static has a route in an instance |
| R-5 | The planner of step 4 asks the kernel on each commit and refuses a commit that has nothing to do with an instance | A commit on a router with no named instance is refused | The look happens only when the candidate has a named instance |
| R-6 | In step 5 a place that tests "is this the main table" keeps the old meaning, and a route of `red` is written twice: directly and by the FIB plugin | `ni-static.ci` finds two routes with one prefix, or a route that stays after its removal | The two questions become two functions, and the old one is removed, so each caller must choose |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Step 1 and step 7 are on the path of each plugin and each command. A fault there reaches a router with no instance. Step 3 can stop redistribution in the default instance |
| How is it reverted? | One commit for each step. No step changes the form of a configuration that is accepted today |
| Who else touches this path? | `spec-vrf-3-linux-instances.md` (interface component, in progress), and the children 4b to 4g, which start after this one |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A block of a test plugin inside an instance, at a boot, a commit and a reload | → | `BuildEndpointSections`, `buildDiffSections` | `TestNestedInstanceConfigDelivery` |
| `network { instance red { static { ... } } }` in a file | → | static parse, the Loc-RIB of the table, the kernel table | `test/plugin/ni-static.ci` |
| `show network instance red rib static` over SSH | → | `resolveLine`, `routeToProcessWithEvents`, the provider of static | `test/plugin/ni-cli.ci` |
| `network { instance red { redistribute { ... } } }` | → | `RefuseRedistributeRules` | `TestRedistributeSourceWithoutInstanceRouteRefused` |

## Acceptance Criteria

The numbers are those of the parent, and its text governs. A row here says what part of the criterion 4a proves. AC-101 to AC-103 belong to this child.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-2 | A command that has an answer in `red`, in the instance form and in the bare form | The owner gets the command with the instance `red`, and the bare one with none. The answer for `red` holds the rows of `red` | The BGP commands of the parent row belong to 4e-2 |
| AC-4 | As the parent says | As the parent says: the commit, the reload and `ze config validate` refuse it, the start too, and the message names `network/instance[red]/...` | As the parent says |
| AC-7 | As the parent says | As the parent says, for `show rib rpf` in the daemon and forked | The bare form keeps the main table |
| AC-8 | As the parent says | As the parent says | The unreachable default of Phase 3 stays below the static one |
| AC-9 | As the parent says | As the parent says | None: the other routes are not part of the change |
| AC-10 | Cases (a), (b) and (c) of the parent, with static routes and one BFD loop in `red` | (a) Ze makes the device and the static routes of `red` are in its table. (b) Ze stays up, `show doctor` names the device, and the routes and the loop come back on the new device with no commit. (c) The start fails and names the instance and the device | The listeners, clients and engines of the parent row belong to 4b to 4g |
| AC-11 | An instance with `static` and no protocol | The static plugin runs, and `show system subsystem list` lists no BGP, OSPF or IS-IS | The network instance and interface plugins run, as after Phase 3 |
| AC-12 | As the parent says | As the parent says | The bare forms keep the default instance |
| AC-13 | As the parent says | The command is refused as the bare one is, and the audit log has the full line. A command that is allowed bare is allowed in the instance form | A profile that allows the bare command can deny one instance, with an entry that matches the full line and not the bare command. It cannot allow one instance alone (D-4) |
| AC-14 | As the parent says | The refusal names the command and gives the bare form as the fix. Completion after `red` offers the commands that answer | The bare command keeps its answer |
| AC-21 | The same prefix as a static route of the default instance and of `red`, with one test consumer for each table | Each consumer gets the route of its own table, in each order of the starts, and a replay keeps this. The origin AS that a filter reads is the one of the table | The BGP, OSPF and IS-IS engines of the parent row belong to 4e-2, 4f and 4g |
| AC-30 | As the parent says, with a `static` block | As the parent says | The other blocks belong to 4e-2, 4f and 4g |
| AC-31 | A commit adds a static route to `red` while the device of `mgmt` is absent | The plan has `place-interfaces`, then `configure-interfaces`, both before the management boundary. With a device of another type under that name the commit is refused | The move of SSH belongs to 4b |
| AC-36 | As the parent says | As the parent says | As the parent says |
| AC-39 | A test plugin has one command under each verb, and one that streams | Each one reaches its owner with the instance, and the bare one with none | The BGP commands and the draft belong to 4e-2 |
| AC-101 | A next hop of a static route in `red` has a `bfd-profile` | Commit, reload, start and `ze config validate` refuse it. The message is `network instance red static route 0.0.0.0/0 next hop 192.0.2.254 bfd-profile: a BFD session of a static route runs in the default instance only`, and the fix is the `delete` of that leaf | The same leaf in the top-level `static` and in a `routing table` keeps its behavior. 4d lifts the refusal |
| AC-102 | A router with no named instance redistributes each source of the parent's producer table | Each consumer gets the routes that it gets today, and a route that is withdrawn goes away | None: the change of the number is internal |
| AC-103 | The device of `red` is made again with another index while a BFD loop waits, with the event bus and with none | The loop opens on the new device. With no bus it opens at the next look of the worker | Without a bus the wait can be as long as the longest retry of the worker |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Gives a customer VRF a default route | commit → section of `red` → static → Loc-RIB 1001 → system RIB → kernel table 1001 | `ni-static.ci` |
| 2 | Asks for the routes of the VRF | line → bare command and instance → static or the kernel → rows | `ni-cli.ci` |
| 3 | Deletes the VRF device by mistake, then commits | planner looks at the kernel → `place-interfaces` → `configure-interfaces` → static | `ni-static.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestNestedInstanceConfigDelivery` in `internal/component/plugin/server` | Step 1, K-1: a boot, a changed leaf, an instance added whole and removed whole, and no block of another feature. A removal undone: a rejected `delete network` whose plugin had stopped, and one whose plugin had refused, each give the plugin its block in `red` again. The top-level block removed while `red` keeps its own: the plugin stays and gets an empty section of the default instance. Only the block of `red` removed: the plugin stays and gets an empty section of `red` | |
| `TestInstanceProducerGetsFIBWriter` in `internal/component/plugin/server` | Step 1: a producer that only a need in its own configuration loads gets the FIB writer at a boot and at a reload, and `show config running \| implied`, the doctor check and the kernel check name the same one. The cases are `static` in a `routing table` and in an instance. One case must NOT load the writer at a boot: a need of another feature for a producer, as `bgp ls-export domain <x> source ospf` with no `ospf` block. There the producer runs, and the three offline answers name no writer | |
| `TestNestedRootInConfigTools` in `internal/component/config` | Step 1: a declared path with a `*` is no phantom claim, has its node in the graph, and is projected for each entry | |
| `TestConfigSectionNamesItsInstance` in `internal/component/plugin/server` | Step 1, K-1: the three messages, the bytes of the default section, and the refusal of a pair of root and instance that comes twice | |
| `TestInstanceNeedIndependentOfInitOrder` in `internal/component/plugin/registry` | Step 1, K-3: the need before and after its owner, and an owner that never registers | |
| `TestInstanceBlockLoadsItsOwnerOnly` in `internal/component/config` | Step 1, K-2, AC-11 | |
| `TestDataPlaneVerdictListNestedWiring` in `internal/component/config` | Step 2, AC-4: a feature, a secondary selector and an annotation, in two entries | |
| `TestDataPlaneStartRefusesInstanceBlock` in `internal/component/config` | Step 2, AC-4, K-14 | |
| `TestRedistributionMainTableIsOneTable` in `internal/plugins/redistribute` | Step 3, AC-102: each registered producer states 254, and an entry with 0 is dropped and reported | |
| `TestRedistributionStaysInTable` in `internal/plugins/redistribute` | Step 3, AC-21 | |
| `TestRedistributionConsumerPerTable` in `internal/component/config/redistribute` | Step 3, AC-21: two consumers of one name, in each order, and a replay | |
| `TestRedistributionRulesPerTable` in `internal/component/config/redistribute` | Step 3, D-2: an import rule of `red` accepts nothing for the main table | |
| `TestOriginAdmissionTableIsMainTable` in `internal/component/bgp/redistribute` | Step 3: a route that was added with 254 is withdrawn with 254 | |
| `TestLocalOriginASPerTable` in `internal/core/rib/policy` | Step 3, K-9 (3) | |
| `TestLostDevicePlansPlaceInterfaces` in `internal/component/iface` | Step 4, AC-30, AC-31: each case of the parent's row | |
| `TestBlockCommitMakesLostDevice` in `internal/component/iface` | Step 4, AC-30: the device is made and has its interfaces | |
| `TestInstanceEngineAppliesAfterInterfaces` in `internal/component/plugin/server` | Step 4 and step 5: the interface component applies first, then static | |
| `TestStaticInstanceRouteUsesItsLocRIB` in `internal/plugins/static` | Step 5, AC-8, AC-9: the path is in the store of the table, nothing is written directly, and a `routing table` route still is | |
| `TestStaticInstanceBFDProfileRefused` in `internal/plugins/static` | Step 5, AC-101, with the full message | |
| `TestStaticInstanceInterfaceOutsideRefused` in `internal/plugins/static` | Step 5: an interface or a zone of another instance | |
| `TestRedistributeSourceWithoutInstanceRouteRefused` in `internal/component/config` | Step 6, AC-36: each registered source. Also a rule that stands only in `red`, with no top-level `redistribute`, through validate and through a commit | |
| `TestInstanceRedistributeLoadsOrchestrator` in `internal/component/plugin/server` | Step 6: a `redistribute` block that stands only in `red` loads the orchestrator, at a boot and at a reload | |
| `TestConnectedEmitsInstanceTables` in `internal/plugins/connected` | Step 6: also in a replay | |
| `TestInstanceFormForEachVerb` in `internal/component/plugin/server` | Step 7, AC-39, AC-2 | |
| `TestInstanceCommandUsesBareAuthorization` in `internal/component/plugin/server` | Step 7, AC-13, D-4: also for a stream, the API, an interactive session, the completion of an argument and a command that one plugin sends to another. Profiles that refuse the instance form: a deny of the bare command with a broad allow before and after it, and a deny of one instance, alone and after a broad deny that is skipped. Profiles that allow it: a default of deny with an allow of the bare command, `allow "show rib"` then `deny "show"`, and an allow of the bare command then a last `regex` deny of `.*`. Accounting gets the full line and authorization the bare one | |
| `TestInstanceDenyThroughEachAuthorizer` in `cmd/ze/hub` | Step 7, D-4: each wrapper hands the second look on, a TACACS+ server is asked once and with the bare command, and an authorizer without the second look refuses | |
| `TestInstanceCommandRefusedWithoutSupport` in `internal/component/plugin/server` | Step 7, AC-14 | |
| `TestShowRIBRPFAnswersInstanceTable` in `internal/component/sysrib` | Step 7, AC-7, in the daemon and forked | |
| `TestReadersAnswerInstanceTable` in `internal/component/iface` | Step 8, AC-12: the list, the lookup and the local address, with a backend of the test | |
| `TestDDoSLocalAddressOfInstance` in `internal/plugins/ddos/detect` | Step 8, AC-12 | |
| `TestFollowerOpensOnReturnedDevice` in `internal/core/vrffollow` | Step 9, AC-103: with and without a bus, on a fake clock | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Table of a route change event | 254, 1000-1999 | 1999 | 0 (no table stated), 999 | 2000 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-static` | `test/plugin/ni-static.ci`, with `needs-linux` as `ni-last-instance.ci` has it | AC-8, AC-9, AC-10, AC-11, AC-30 on a real kernel, in the daemon and with forked RIB plugins. One case has no `fib` block and no top-level `static`: the boot loads the FIB writer, and the routes of `red` are in the kernel | |
| `ni-cli` | `test/plugin/ni-cli.ci`, with `needs-linux` | AC-7, AC-12, AC-13, AC-14, AC-36, and the form of AC-2 and AC-39 | |
| `ni-static-refused` | `test/parse/ni-static-refused.ci`, on any machine | AC-101: `ze config validate` gives the message and the fix | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | - | - | No packet of a protocol changes | |

## Subsystems changed
- `internal/component/config` - expansion of a declared path, the data plane verdict for a list entry, redistribution rules, sources and consumers with a table
- `internal/component/plugin` - sections, diffs, participants, needs, and the instance form in the dispatcher and the stream reader
- `internal/component/command` - completion after the name of an instance
- `internal/component/authz` - says whether a deny entry matches the full line and not the bare command
- `internal/component/aaa` - hands this question on to the local profiles
- `internal/component/tacacs` - answers this question from the local profiles, and asks the server about the bare command
- `internal/component/cli` - the choice between a stream, a live view and one answer for the instance form
- `internal/component/ssh` - the same choice for a line of SSH exec
- `internal/component/kernelcap` - counts a producer that a need loads
- `internal/plugins/fib` - the doctor check of the dummy writer counts it too
- `pkg/plugin` - the new fields of a section, of `execute-command` and of a command declaration
- `internal/core/ipc` - the YANG that describes these messages
- `internal/core/networkinstance` - the name of the instance that has a table
- `internal/core/vrffollow` - the follower of a device, a new package. `vrfnet` cannot hold it: the logger opens its sockets through `vrfnet`, so that package imports nothing that logs
- `internal/core/probe` - a probe socket and a path MTU read that a device holds
- `internal/core/redistevents` - the table of an event is always stated
- `internal/core/rib/policy` - the origin AS for each table
- `internal/component/iface` - the planner makes a lost device again; the route list, the lookup and the local address of an instance
- `internal/plugins/iface` - the three kernel reads for a table or a device
- `internal/component/sysrib` - `show rib` and `show rib rpf` for an instance
- `internal/component/bfd` - its worker moves to `vrffollow`
- `internal/component/bgp/redistribute` - the producer, the factory consumer and the admission state a table
- `internal/component/bgp/reactor` - sets the origin AS of its table
- `internal/component/l2tp` - the producers state their table
- `internal/component/ike/engine` - the producer states its table
- `internal/component/mtu` - `show mtu host` in an instance
- `internal/component/support` - the bundle has the routes of each instance
- `internal/component/web` - the route page chooses the instance
- `internal/plugins/static` - static routes in an instance
- `internal/plugins/redistribute` - consumers, rules and replays for each table
- `internal/plugins/connected` - emits the prefixes of each instance
- `internal/plugins/kernel` - the producer states its table
- `internal/plugins/as112` - the producer states its table
- `internal/plugins/ospf/redistribute` - the producer states its table
- `internal/plugins/isis/redistribute` - the producer states its table
- `internal/plugins/networkinstance` - the help of the list, and the boundary of `show network instance`
- `internal/plugins/ddos/detect` - an address of an instance is local
- `cmd/ze/hub` - the surfaces that start a stream, a monitor or a session, and the wrappers of the authorizer
- `internal/test/plugins` - the test producers and consumers

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/static/yang/`, `internal/component/config/redistribute/yang/`: one augment of the instance list in each |
| YANG validation constraints | Yes | They come with the groupings |
| YANG custom validators | Yes | The redistribution rules run for each instance |
| CLI commands/flags | Yes | The instance form of each command that declares it. No new command |
| CLI grammar (keyword before value) | Yes | `network instance <name>` after the verb |
| Editor autocomplete | Yes | From the groupings. The dispatcher completes the instance name and then the commands that answer |
| Functional test for new RPC/API | Yes | `ni-static.ci`, `ni-cli.ci` |
| Pipe completeness | Yes | The inner command keeps its pipes, because the instance is taken out before the chain is judged |
| Env var registration | N-A | No leaf under `environment` |
| Doctor check for runtime dependencies | Yes | The device check of Phase 3 covers static. The code of the BFD loop stays. Its event for a device that BFD cannot follow goes away (step 9) |
| Doctor code per problem class | Yes | One new code, for a route change that states no table: an internal defect, raised once for each producer |
| Prometheus counters/metrics | N-A | The metrics of each engine belong to its child (P-5) |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/cli.md`, `docs/guide/command-catalogue.md`, `docs/architecture/cli/command-namespacing.md`, `docs/architecture/cli/command-completion.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`, `docs/architecture/api/ipc_protocol.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`, `docs/features/plugins.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/network-instances.md`, `docs/guide/static-routes.md`, `docs/guide/redistribution.md`, `docs/guide/bfd.md`, `docs/guide/health-checks.md`, `docs/guide/tacacs.md` |
| 7 | Wire format changed? | No | No protocol packet changes |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/plugin-development/handlers.md`, `docs/plugin-development/commands.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No protocol behavior changes |
| 10 | Test infrastructure changed? | No | The existing suites run the tests |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `### Public Pages` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/static-routes.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/plugin/plugin-relationships.md`, `docs/architecture/core-design.md`, `docs/architecture/bfd.md`, `docs/architecture/aaa-tacacs.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/iface/management.md`, `docs/architecture/diagnostics/path-mtu.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/command-catalogue.md` is generated again in step 7 and step 8 |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Each step runs `./le spec citation anchors` for this spec |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The examples of the pages in row 6 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md` | Says that nothing but connected routes runs in an instance | 5 |
| User documentation | `docs/guide/network-instances.md`, `docs/features/interfaces.md` | How a lost device comes back (4), the keys of an instance and what runs in it (5), `redistribute` (6), the command form (7), the views (8) | 4, 5, 6, 7, 8 |
| User documentation | `docs/guide/static-routes.md` | "A configuration whose static routes are all in named tables needs no FIB plugin": the boot loads one (1). "Static routes work in the default instance only", "Every route in the default table is redistributed", the redistribution of other tables, `table` in `show rib static`, and the refusal of `bfd-profile` (5) | 1, 5 |
| User documentation | `docs/guide/configuration.md` | The keys of an instance (5, 6). "Static routes and routing protocols do not run in a named instance", and that static "auto-loads when the config contains a `static { }` section" (5) | 5, 6 |
| User documentation | `docs/guide/redistribution.md`, `docs/guide/as112.md` | The row of the source `static` names the default table only (5). A rule belongs to one instance, five sources are refused in a named one, `connected` has the prefixes of each instance, and a block in an instance loads the orchestrator (6) | 5, 6 |
| User documentation | `docs/guide/plugins.md`, `docs/features/plugins.md` | Only a main-table static route uses the Loc-RIB (5). The orchestrator loads for a top-level `redistribute` only (6) | 5, 6 |
| User documentation | `docs/guide/command-reference.md`, `docs/guide/cli.md`, `docs/guide/command-catalogue.md` | The rows of `show rib static`, and that the plugin loads for two places only (5). No instance form (7, 8) | 5, 7, 8 |
| User documentation | `docs/guide/authorization.md` | How an entry covers the instance form, and how to write one for a single instance | 7 |
| User documentation | `docs/guide/tacacs.md` | The profiles "apply only as the fallback when the server is unreachable": a local deny entry for one instance also refuses what the server permitted | 7 |
| User documentation | none: `docs/guide/monitoring.md` was read in step 7 | A view is "authorized as the command you typed". No stream declares the instance form in 4a, so this stays true and the page is unchanged. The child that gives a stream the form corrects it | - |
| User documentation | `docs/guide/health-checks.md` | No row for the code of a route change with no table (3). The row of `doctor-bfd-instance-loop` says that BFD in a process of its own cannot follow the device (9) | 3, 9 |
| User documentation | `docs/guide/bfd.md` | "There are two exceptions, and both need a restart of Ze": the first goes away. The second, a socket of the default instance that is bound to an interface, stays | 9 |
| Plugin documentation (`docs/plugin-development/`) | `docs/plugin-development/protocol.md`, `docs/plugin-development/handlers.md`, `docs/plugin-development/commands.md` | The fields of a section (1), the table 254 (3), the instance of a command, its field in `execute-command`, the statement of support, and which line a profile judges (7) | 1, 3, 7 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/guides/index.md` | Names network instances: read it for the scope | 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | all three | Static routes in a VRF | 5 |
| Wiki (`grep -il "network instance" ../wiki/*.md`) | the pages that follow the pages above | As above | wiki sync |

## Design presentation

### What changes

An operator writes `static` inside a network instance, and the routes are in the table of that instance. The operator puts `network instance <name>` after the verb of a command, and gets the answer of that instance. A route that Ze redistributes stays inside its instance. A VRF device that somebody deleted comes back at the next commit that changes `network` or `interface`. The parts that later children need, such as the delivery of a block to its plugin and the worker that follows a device, are built once here.

### Before and after

Examples 1 and 4, and the refusals of example 5 for `as112`, `ldp` and an unknown instance, are in the parent, and 4a builds them. What this child adds:

**1. BFD on a static route in an instance.** Before, `static` is an unknown word there. After:

```text
network instance red static route 0.0.0.0/0 next hop 192.0.2.254 bfd-profile: a BFD session of a static route runs in the default instance only
fix: delete network instance red static route 0.0.0.0/0 next hop 192.0.2.254 bfd-profile
```

**2. The path MTU in an instance.** `show network instance red mtu host 198.51.100.7` measures the path from `red`. Without `host`, the instance form is refused, because the outer packets of each tunnel leave from the default instance:

```text
show mtu measures the tunnels of the default instance only
fix: show network instance red mtu host <address>
```

**3. All static routes.** `show rib static` lists the routes of each instance with its name in `table`, as `show rib connected` does today. `show network instance red rib static` lists those of `red`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Accept `bfd-profile` in an instance and start the session where BFD runs today | The session would run in the default instance and judge another path. The route would then follow a neighbor that is not its own |
| Accept `bfd-profile` and start no session until 4d | The operator would believe that the next hop is watched |
| Land redistribution by table together with static in an instance | A route of `red` could reach the default instance if one producer was missed, and the change would be too large to review |
| Give the static plugin all of `network` | It would get the blocks of the other features, passwords among them (K-1) |
| A second follower for each user of a device | Four copies of one worker by the end of the phase |

### Documents departed from

No decision of Thomas is departed from.

Before 4a, the pages below described the state after Phase 3. The step in brackets corrected each one, so its rows above say `agrees`:

- `docs/architecture/cli/command-namespacing.md`: static routes run in an instance (5), and the command form is built (7).
- `docs/architecture/static-routes.md`: a route of an instance uses the Loc-RIB of its table, is redistributed there, and is a row of `show rib static`. A `static` block in an instance loads the plugin (5).
- `docs/architecture/aaa-tacacs.md`: before, the server authorizes the line that accounting gets. After, for `show network instance red rib static`, accounting gets that line and authorization gets `show rib static`. Before, the local profiles judge a line only when the server does not answer. After, a local deny entry for one instance also refuses a line that a TACACS+ server permitted, because the server is asked about the bare command only (7).
- `docs/architecture/bfd.md`: before, BFD in a process with no event bus cannot follow a VRF device. A missing device fails the commit there, and a warning tells the operator to restart Ze. After, the worker runs there too, on its clock: the session waits and opens when the device is back (9).
- `docs/architecture/doctor-and-health-checks.md`: the checks of the FIB writer count a producer that a need loads for its own configuration (1), a route change with no table has a code (3), and the event for a device that BFD cannot follow goes away (9).
- `docs/architecture/iface/management.md`: before, the fix for a lost device is a restart. After, a commit that changes `network` or `interface` also makes it again (4).
- `docs/architecture/config/apply-ordering.md`: a lost device adds two operations to the plan (4).
- `docs/architecture/rib/unified-locrib.md`: static installs in the table of an instance (5), `connected` redistributes there (6), and `show rib` and `show rib rpf` have an instance form (7). A row of `show rib` has the number of the table and no name, as the page says.
- `docs/architecture/config/syntax.md`: an instance accepts `static` (5) and `redistribute` (6).
- `docs/features/interfaces.md`: static routes run in an instance (5).
- `docs/architecture/api/process-protocol.md`: a section has three fields more (1), and a command names its instance and is authorized as the bare one (7).
- `docs/architecture/plugin/plugin-system.md`: a declared path may cross a list, and such a path loads nothing by itself. `ConfigNeeds` says that an edge plugin attaches a need "to an existing owner": after K-3 the owner can come later, and the seal refuses a need whose owner never came. The boot counts a producer that a need loads for its own configuration (1).
- `docs/architecture/plugin/plugin-relationships.md`: a change of one block concerns its owner only (1).
- `docs/architecture/core-design.md`: a replay belongs to a table (3), and a static route of an instance is emitted (5).
- `docs/architecture/api/commands.md`: `show rib static` has the routes of each instance (5). Before, accounting and authorization get one line, on the one-shot route, on the stream route and for a forwarded provider command. After, authorization gets the bare command of an instance form, and accounting the full line (7).
- `docs/architecture/diagnostics/path-mtu.md`: the run in an instance (8).

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | `bfd-profile` on a static next hop inside an instance | (a) refused at commit in 4a, with the full path and the fix, and 4d lifts the refusal; (b) 4a waits for 4d | (a), decided by the main thread while Thomas is away |

## Implementation Steps

Each step compiles, lands alone and has its own tests. A router with no named instance behaves the same after each step.

1. **Phase: Wiring. A block in an instance reaches its plugin.** Contracts K-1, K-2, K-3.
   - Today: `extractVisibleSubtree` and `BuildEndpointDiffs` (`plugin_verify.go`), `rootHasChanges`, `matchingDeclaredRoots`, `rootUnderAncestor` and `buildDiffSections` (`reload.go`), `buildTxInputsWithDeferred` (`reload_tx.go`), `reloadConfigSections` (`reload_compensation.go`), `FilterDiffs`, `OwnedDiffs` and `checkOperationRootCoverage` (`orchestrator.go`) each compare a plain root. `AddConfigNeed` refuses an owner that comes later. These readers of a declared root do the same:
     - Start, stop and undo: `navigateNestedMap` and its users `rootRemovalStopsOwner` and `autoLoadForNewConfigPaths` (`startup_autoload.go`), `heldConfigRoot` (`autoload_required.go`) and `collectNonFIBAddedPlugins` (`reload_dataplane_writer.go`), and the callers `collectNonFIBRemovedProcesses` and `restoreRemovedPlugin` (`startup_removal.go`). `firstMatchingConfigRoot` writes the reason of a load.
     - The operations of a commit: `decomposesRoot`, `decomposeRoots`, `marshalOperationRoot`, `expandWildcardRoots` and the owner roots of a restore (`reload_tx.go`, `restore_reload.go`).
     - Tools: `addPluginRegistryEdges` (`config/graph.go`), `covers`, `hasClaimBelow` and `auditPhantomClaims` (`claims.go`), `ProjectionPlan` with `matchProjectionRoot`, `rootMatchSpecificity`, `addressableNodes` and `neededProjectionRoot` (`yang/projection.go`), and `ze plugin test` (`plugin/cli/test_cmd.go`).
     - The FIB writer: `getConfigPathAutoLoaded`, `EvaluateImpliedEndpoints`, `pluginsThatWillRun`, `dataPlaneWriterRows` and `selectedDataPlaneProducers` do not count a producer that only a need loads.
   - Change: one function lists, for a declared path with a `*`, each entry that has the block, in the old tree and in the new one. All of the places above use its answer, and their key becomes the root and the instance. A block that was there and is gone gives an empty section for that entry, as a root does today. The three fields are added to the two section types, the SDK and the callback YANG. A need whose owner is absent waits for it, and the seal of the registry refuses a need whose owner never came.
     - Start, stop and undo: a plugin holds its path while one entry has the block. It stops when no declared root of it is left and one of them, or a parent such as `network`, was removed. When only the `static` block of `red` is removed, static withdraws the routes and stays, with nothing to do. This is intended: a commit in one entry stops no plugin. A rejected removal finds the block of the entry in the committed configuration, so it starts the plugin again or delivers that block again.
     - A lone `*` keeps its meaning, every root, in `expandWildcardRoots` and in a claim. A `*` inside a path stands for the entries of a list. The schema walks (`auditPhantomClaims`, `addressableNodes`) go through that list, and the projection has one part for each entry.
     - The FIB writer: before they judge it, the five functions also count the provider of a held need, but only when the path of the need stands in configuration that the provider itself declares, as an owner or as a reader (`Registration.ConfigSectionRoots`). So `static` counts for a block in `red` and for one in a `routing table`. An IGP that `bgp ls-export` loads does not count, because a setting that exports a topology must not make the router write routes to its kernel. The rule names no plugin and no feature. Without it, a router whose only producer is `static` in `red` starts with no FIB writer, and its routes stay in the Loc-RIB.
     - A reload and its undo (`computeWillRunProducers`) count the same providers for the plugins that they start. Today they count a provider only when it runs or when the owner of the need runs. So the first commit with a `static` block in `red` starts `static` with no FIB writer, and the undo of a rejected `delete network` brings no writer back. A reload still counts each producer that runs, so a later reload on a router with such an `ls-export` loads the FIB writer, though its boot does not.
     - Not changed: `PluginsForConfigPaths` and `discoverParticipants` (`bus_validate.go`), because a path with a `*` loads nothing by itself: the need does (K-2). `readFurtherRoots` and `ChildConfigRoots` see no root that crosses a list, and `GatedConfigRootRequirements` holds the roots of features with a build tag. The `schema` commands only show the declared text.
   - Tests: `TestNestedInstanceConfigDelivery`, `TestInstanceProducerGetsFIBWriter`, `TestNestedRootInConfigTools`, `TestConfigSectionNamesItsInstance`, `TestInstanceNeedIndependentOfInitOrder`, `TestInstanceBlockLoadsItsOwnerOnly`, with a test plugin that owns a block below the instance.
   - Pages: `process-protocol.md` (two tables), `plugin-system.md` (the rows `ConfigRoots`, `ConfigReads` and `ConfigNeeds`, and the paragraph on the FIB writer), `doctor-and-health-checks.md` (the table of what loads `fib-kernel`, and the row `plugin-dataplane-writer`), `plugin-relationships.md`, `docs/guide/static-routes.md`, `docs/plugin-development/protocol.md`, `handlers.md`.
   - Risk: R-1.
2. **Phase: The data plane check sees each entry.** AC-4, K-14.
   - Today: `presentPathSet` holds container paths, and `firstPresentRoot`, `firstPresentSelectorRoot`, `selectorLeafWritten` and `evaluateFeatureInUse` (`dataplane_verdict.go`) ask it. `applyDataPlaneExclusion` (`dataplane_start_exclude.go`) removes the declared roots of a feature, and `entryTouchesRoot` and `pathUnderRoot` compare a finding with the root of a holder.
   - Change: these four also try each entry of a list that a declared path crosses, and the finding carries the path with the entry. `CollectContainerPaths` stays. `leavesOutBootHolder` stays, and the test proves that it refuses: the holder `network/instance` matches the path of the entry, so the start never comes to the removal of a root with a `*`.
   - Tests: `TestDataPlaneVerdictListNestedWiring`, `TestDataPlaneStartRefusesInstanceBlock`.
   - Pages: none is wrong. The sentence on nested features is in the parent's rows on `dataplane_start_exclude.go`.
   - Risk: a feature is reported twice, once for the root and once for an entry. The test counts the findings.
3. **Phase: Redistribution by table, and the main table is 254.** K-9 (1) to (3), AC-21, AC-102.
   - Today: `handleBatch` loops over `ConsumerNames`. `RegisterConsumer`, `ReregisterConsumer`, `LookupConsumer` and `SetConsumerObserver` (`consumer.go`) have a name only. `ruleState` (`redistribute/config.go`) fills one evaluator. `SetLocalOriginAS` has one value. No producer but static states a table.
   - Change: each producer of the parent's table states 254. An entry with table 0 is dropped and reported. A consumer, its watcher, an import rule, a replay and the origin AS each belong to a table. All of them use 254 in this step, so nothing changes for the operator.
   - Tests: `TestRedistributionMainTableIsOneTable`, `TestRedistributionStaysInTable`, `TestRedistributionConsumerPerTable`, `TestRedistributionRulesPerTable`, `TestOriginAdmissionTableIsMainTable`, `TestLocalOriginASPerTable`, and the `redistribute-*.ci` and `bgp-redistribute-*.ci` tests of today, unchanged.
   - Pages: `docs/plugin-development/protocol.md` (254 is the main table), `docs/architecture/core-design.md` (the late-join replay: its consumer and its `Accept` belong to a table), and the new doctor code in `docs/architecture/doctor-and-health-checks.md` and `docs/guide/health-checks.md`.
   - Risk: R-2, R-4.
4. **Phase: A commit makes a lost device again.** K-10 (4), AC-30, AC-31.
   - Today: `decomposeIfaceOperations` (`operation.go`) returns nothing when `keys` is empty and the layout did not move. `heldForPlan` (`adopted.go`) takes a backend that is not ready for an empty list.
   - Change: with a named instance in the candidate, the planner asks `ListInstanceDevices`. A device that is absent, or has another type or another table, counts as a move, so the plan has both operations. A list that fails, and a backend that is not ready, refuse the commit. `placedByConfigure` keeps its rule. `placeInterfaces` already refuses a device of another type, so (b) of AC-30 needs only the plan.
   - Tests: `TestLostDevicePlansPlaceInterfaces`, `TestBlockCommitMakesLostDevice`, `TestInstanceEngineAppliesAfterInterfaces` with a test plugin.
   - Pages: `docs/architecture/config/apply-ordering.md`, `docs/architecture/iface/management.md` (its section "The doctor compares the kernel with the applied config"), `docs/guide/network-instances.md`.
   - Risk: R-5.
5. **Phase: Static routes in an instance.** AC-8, AC-9, AC-10, AC-11, AC-30, AC-101.
   - Today: `parseStaticConfig` and `parseRoutingTableStaticRoutes` (`config.go`), `applyStaticSection` and `checkBFDProfiles` (`register.go`), `inMainTable`, `applyProgrammed` and `insertPathLocked` (`locrib.go`), `emitRouteChangeID` and `reemitAll` (`inject.go`), `appendRows` (`show_rib_provider.go`), and the restore paths in `restored.go`.
   - Change: a third use of the grouping `static-routes`, below the instance and without `local`. Static declares the path in `ConfigRoots`, and a need for it, so a block in an instance loads the plugin when there is no top-level `static`. The parser takes the table and the name from the section. `inMainTable` splits into two questions: does the route go through a Loc-RIB, and is it in the main table. An instance route goes through the Loc-RIB of its table, in the way of `connected/instance.go`, and is emitted with its table. The rows write the name of the instance in `table`. `checkBFDProfiles` refuses the leaf (AC-101). Two uses with `InInstance` judge the interface of a next hop and the zone of a link-local gateway.
   - Tests: the three `TestStaticInstance*` tests, `TestInstanceEngineAppliesAfterInterfaces` for static, `ni-static.ci`, `ni-static-refused.ci`.
   - Pages: `static-routes.md` (its section "Startup ordering and emit rules" gets the load by an instance block), `unified-locrib.md`, `config/syntax.md`, `docs/features/interfaces.md`, `core-design.md`, `command-namespacing.md`, `api/commands.md`, and the rows marked 5 of Public Pages.
   - Risk: R-6, A-1, A-3.
6. **Phase: `redistribute` in an instance.** AC-36, K-9 (4), C-2 (a).
   - Today: `ExtractRedistributeRules` and `RefuseRedistributeRules` (`loader_redistribute.go`) read the top-level block. `refuseRedistributeRulesMap` (`plugin_verify.go`), the way of validate and commit to the second one, returns early when there is no top-level `redistribute`. The orchestrator declares the root `redistribute` only. `RouteSource` says nothing about tables. `emitID` (`connected.go`) sends no prefix of an instance.
   - Change: the YANG list of destinations becomes a grouping, which the top level and the instance use. The two functions run for each instance, and an import rule gets the table of its instance. `refuseRedistributeRulesMap` returns early only when no instance has the block either, so validate and commit judge a rule that stands only in `red`. The orchestrator declares the path below the instance and a need for it, as static does in step 5, so a block that stands only in `red` loads it. `RouteSource` gets the statement of K-9 (4), which static and connected make. The check of the source comes before the one of the destination. A destination must have its block in the same instance, so an operator can commit no rule in an instance before 4e-2. `connected` emits the prefixes of each instance, also in a replay.
   - Tests: `TestRedistributeSourceWithoutInstanceRouteRefused`, `TestInstanceRedistributeLoadsOrchestrator`, `TestConnectedEmitsInstanceTables`.
   - Pages: `config/syntax.md`, `unified-locrib.md`, and the rows marked 6 of Public Pages.
   - Risk: a rule that is refused for the missing destination hides the message on the source. The order of the two checks is in the test.
7. **Phase: The instance form of a command.** K-7, K-8, AC-2, AC-7, AC-13, AC-14, AC-39.
   - Today: `Dispatch`, `resolveLine`, `dispatchLine`, `isAuthorized`, `isAuthorizedCommandArgs`, `recordCommandAudit` and `routeToProcessWithEvents` (`command.go`), `ReadStreamLine` and `GetStreamingHandlerRendered` (`handler.go`), and the callers in `cmd/ze/hub/server_stream.go`, `service_ssh.go` and `api.go`. `showRIBRPF` gets `resolvers.main` (`sysrib/register.go`). These places also match, account, authorize or audit a line:
     - In `internal/component/plugin/server`: `isAuthorizedExplicit`, `recordCommandAuditOutcome` and `recordSessionAudit`, `wrapHandler` (`server.go`), `openWithDispatcher` (`interactive.go`), `handleArgComplete` (`system.go`), `dispatchCommandArgsResponse` with `beginAccountingArgs` and `commandSpelling` (`dispatch.go`), and `forwardToProvider` (`provider_forward.go`).
     - Which kind of command a line is: `IsStreamingCommand` and `GetMonitorProvider` (`handler.go`), `IsInteractiveCommand` (`interactive.go`, `interactive_plugin.go`) and `ResolveViewKey` (`internal/component/cli/view_registry.go`), with their callers in the SSH server, the CLI client and the monitor model.
     - In `cmd/ze/hub`: `sshMonitorSessionFactory`, `sshLiveViewAdmission` and `admitSSHAILiveView` (`ssh_monitor_session.go`), and `admitSSHStream` (`service_ssh.go`).
     - The wrappers of an authorizer: `acceptedGenerationAuthorizer` (`aaa/login_profiles.go`), `tacacsAuthorizer` (`tacacs/authorizer.go`), `StoreAuthorizer` and `boundStoreAuthorizer` (`authz/register.go`), and in `cmd/ze/hub/aaa_lifecycle.go` `liveLocalAuthorizer`, `liveLocalProfileAuthorizer`, `acceptedLocalGenerationAuthorizer`, `acceptedLocalGenerationProfileFallback`, `liveAAABundleAuthorizer` and `liveAAABundleProfileAuthorizer`.
   - Change: the resolver takes `network instance <name>` out of the line when a word follows the name, and answers the bare command and the instance. All of the places above use that answer, so none of them matches the typed words itself. The bare command decides the right, and a deny entry that matches the full line and not the bare command refuses it too (D-4). `authz` gets a question for that second look, because the answer of `Authorize` mixes an entry with the default of the profile. Each wrapper hands the question on to the local profiles, as it does for `AuthorizeLocalScope`, and asks no server. An authorizer that cannot answer it refuses the instance form. With no authorization configured, or with no local profile for the user, the answer is that no entry denies, though `AuthorizeLocalScope` refuses in these cases. Accounting gets the full line, authorization the bare one, each with the pipe chain. The audit log has the full line. A provider that gets a forwarded command gets the instance with it.
     - Not changed, because no instance form reaches them: `maySend` (`bgp/plugins/cmd/commit/send.go`), which judges a `send bgp` line that it builds itself, until 4e-2; and the callers that judge a fixed text, which are gNMI, the writes of the configuration by REST, gRPC and the web, `authorizeAIAction` and the fleet scope.
     - A command states whether it answers in an instance. One that does not is refused, and so is an unknown name. Completion offers the names, then the commands that answer. `show network instance red` with no further word keeps its answer of Phase 3. The first users are `show rib static`, `show rib connected`, `show rib` and `show rib rpf`.
   - Tests: `TestInstanceFormForEachVerb`, `TestInstanceCommandUsesBareAuthorization`, `TestInstanceDenyThroughEachAuthorizer`, `TestInstanceCommandRefusedWithoutSupport`, `TestShowRIBRPFAnswersInstanceTable`, `ni-cli.ci`.
   - Pages: `aaa-tacacs.md` (the two sections of `### Documents departed from`), `command-namespacing.md`, `command-completion.md`, `api/commands.md` (the four places of `## Design documents` that say which line is authorized), `ipc_protocol.md`, `process-protocol.md`, `unified-locrib.md`, and the rows marked 7 of Public Pages. `web-interface.md` and `docs/guide/monitoring.md` stay as they are: they speak of streams, and no stream declares the instance form in 4a.
   - Risk: R-3.
8. **Phase: The readers of the default table.** AC-12.
   - Today: `ListKernelRoutes`, `RouteLookup` and `AddressIsLocal` (`iface/dispatch.go`, `backend.go` and the backends in `internal/plugins/iface`). Callers: `show_route.go`, `show_route_lookup.go`, `HandleRoutesPage`, `collectRoutes`, `routeInterfaceOf` in `mtu/cmd/run.go`, `classifyDirection` in the DDoS detector, and `iface/cli/routes.go`. `OpenICMP` and `KernelPathMTU` in `internal/core/probe`.
   - Change: the three reads take an instance, and the netlink backend asks the kernel for the table or through the device. The two probe functions take the device and use `vrfnet.Bind`, so a probe of `red` leaves through the device of `red` or fails (K-12). The bundle has one block for each instance, and the page has a choice of instance. The DDoS check asks the instance that holds the interface the attack comes in on, because an address that is local in one instance can be a forwarded host in another. Only when that interface cannot be placed, as with a port of a bridge, it asks the default instance and then each named one. It names the one that has the address.
   - Tests: `TestReadersAnswerInstanceTable`, `TestDDoSLocalAddressOfInstance`, `ni-cli.ci` with a different path MTU in each table.
   - Pages: `path-mtu.md`, `docs/features/interfaces.md`, and the rows marked 8 of Public Pages.
   - Risk: A-4.
9. **Phase: One worker follows the devices.** K-10 (2), AC-10, AC-103.
   - Today: `startReopener`, `onCreatedLink`, `reopenOn` and `reopenInstanceLoops` (`bfd/reopen.go`). There is no worker when the event bus is absent, which is the case in a forked process, and `warnUnfollowed` tells the operator to restart Ze.
   - Change: the worker moves to the new package `internal/core/vrffollow` with the bus, the clock and the reader of the links as its inputs. A user registers an instance, and a function that opens. With no bus the worker looks on its clock alone, so `warnUnfollowed` and its report go away. BFD registers its loops and keeps its doctor code.
   - Tests: `TestFollowerOpensOnReturnedDevice`, and the tests of `bfd/reopen.go`. Those stay as they are, except three that hold the state of a process with no worker: `TestOwnProcessWarnsThatItFollowsNoDevice`, `TestUnfollowedInstanceIsRaised` and `TestMissingInstanceDeviceFailsWithNoWorker`. They now expect the session to wait and the loop to open, which is more than they prove today. `/ze-test-judge` judges that change.
   - Pages:
     - `docs/architecture/bfd.md`, section "A loop follows the VRF device of its instance": the paragraph "A process with no event bus has no worker" goes away, the list says that the worker also looks on its clock, the row "BFD cannot follow the device" keeps its second half, and the anchors name the new file of the worker.
     - `docs/architecture/doctor-and-health-checks.md`: the sentence on `doctor-bfd-instance-loop` below "Event codes".
     - `docs/guide/bfd.md`: the first bullet below "There are two exceptions". `docs/guide/health-checks.md`: the row of `doctor-bfd-instance-loop`.
   - Risk: a loop opens twice. The old worker goes away in the same step.

Step 2, step 4 and step 9 depend on no other step. Step 5 needs 1, 3 and 4. Step 6 needs 1 and 3. Step 7 needs 5 for its tests, and step 8 needs 7. `ni-static.ci` gets the BFD loop of AC-10 in step 9.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | No place still takes table 0 for the main table in an event, and no declared root is compared with `==` after step 1 |
| Naming | `network-instance` in each message and row |
| Data flow | Static writes nothing to the kernel for an instance |
| Operator errors and doctor codes | Each refusal starts with the path of the leaf and ends with its fix |
| Rule: `ai/rules/plugins.md` | No shared package has the name of a feature, a verb or a source |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Static routes in an instance | `./le test qemu ci test test/plugin/ni-static.ci` |
| The instance form and the readers | `./le test qemu ci test test/plugin/ni-cli.ci` |
| No change without an instance | The `redistribute-*`, `show-rib-*` and `static-*` tests of `test/plugin`, unchanged |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Rights | The instance form is refused for each user whose bare command is refused, on SSH, the web page, the API and a stream |
| Secrets | A section of one feature holds no block of another |
| Isolation | A probe with an instance never leaves from the default instance |

### Failure Routing

| Failure | Route To |
|---------|----------|
| A test of a router with no instance is red | Back to the step that is under work: it must change nothing there |
| `ni-static.ci` is red in case (b) of AC-10 | A-3 is wrong: back to design |
| 3 fix attempts fail | Stop, report all three approaches, ask the user |

## Design Insights

- `inMainTable` in static answered two questions with one value. The comment beside it still says that the Loc-RIB has no table. Step 5 corrects it.

## Key Design Decisions

| ID | Decision | Reason and evidence |
|----|----------|---------------------|
| D-1 | A `bfd-profile` on a static next hop inside an instance is refused at commit in 4a. 4d lifts the refusal. If the leaf has become `bfd { profile }` by then, the refusal names that path | `setupBFDLocked` (`static/inject.go`) asks for a session with a peer, an interface and a profile, and no instance. The session would run in the default instance |
| D-2 | An import rule belongs to the table of its instance | K-9 names the consumers, the producers and the origin AS. The evaluator (`internal/component/config/redistribute/evaluator.go`) and `ruleState` are one for the process. Without a table, `import static` in `red` would also accept for the default instance |
| D-3 | A command states its support in its declaration, and the instance reaches a handler that asked for it. The handler form of today gets no named instance | The census of the parent says that a handler with no support never receives one, and names no place for the statement. The callback of the SDK has five arguments and no instance |
| D-4 | The bare command decides the right. Then the local profiles of the user are read once more, on the full line, in their order. A deny entry that also matches the bare command is skipped, and the look goes on to the next entry. A deny entry that matches the full line only refuses. An allow entry that matches ends the look, and gives no right that the bare command does not have. The default action of a profile is not applied to the full line, and a user with no local profile has no second look. A TACACS+ server is asked about the bare command only. Accounting and the audit log get the full line | K-8 needs the first rule. With `allow "show rib"` then `deny "show"`, the bare `show rib static` is allowed, but the first match on `show network instance red rib static` is the deny. Without the skip, that profile would refuse each instance form. A deny that covers the bare command says nothing about an instance, and the entries before it have already decided the bare command. `Section.evaluate` (`internal/component/authz/authz.go`) falls to the default of the profile, so a profile that denies by default and allows `show rib` would refuse each instance form if the full line had to be allowed as well. An allow by the full line, which the last column of AC-13 names, would break K-8: `allow "clear"` matches `clear network instance red bgp ...`, though `clear bgp` is denied |
| D-5 | `local` is not a word of a static route in an instance | The grouping `static-routes` does not have it. Only the `routing table` place adds it, for a proxy |
| D-6 | The bare `show rib static` lists each instance, with its name in `table` | It lists each `routing table` today, `show rib connected` lists each instance, and example 4 of the parent puts the name in `table` |
| D-7 | `show network instance <name> mtu` needs `host <address>` | The tunnels of `show mtu` send their outer packets from the default instance |
| D-8 | The follower works without an event bus, on its clock | `startReopener` starts no worker then, so a forked BFD never opens again. K-10 (2) has no such exception. `docs/architecture/bfd.md` describes the exception, and step 9 corrects it |

## Known Limitations

- An operator can commit no `redistribute` rule in a named instance until 4e-2 brings the first destination. 4a proves the rules with test consumers.
- A plugin whose last block in an instance is removed keeps running with nothing to do, until its top-level block or `network` is removed (step 1).
- `show ping` and `show traceroute` have no instance form, as the parent says.
- On VPP a named instance is refused, as after Phase 3.
- A row of `show rib` for an instance has the number of its table in `attributes.table-id`, and `table` is null, because a forked system RIB knows no name. `show rib static` and `show rib connected` write the name.
- The DDoS responders do not tell instances apart. A local drop acts in each instance, and a FlowSpec rule names none, so with one address in two instances the drop also hits the traffic of the one that is not attacked.

## Checklist

### Goal Gates (MUST pass)
- [ ] Each AC has a test that was red before the change
- [ ] `ni-static.ci` and `ni-cli.ci` pass on a real kernel

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] `/ze-close` run

## Implementation Summary

### What Was Implemented
- A block inside `network { instance <name> }` reaches the plugin that owns it, at a start, a commit, a reload and an undo (3f5120be9e, 086b253e0f).
- The data plane check judges each entry of the instance list and names it (0295e5252b).
- Redistribution is judged by table. The main table is 254, and a change with table 0 is dropped and reported (cdba315287).
- A commit makes a lost instance device again (4c90cebb21).
- Static routes run in an instance, through the Loc-RIB of its table (cdba315287).
- `redistribute` is accepted in an instance, and its rules are judged there (2ee37d0995).
- The command form `<verb> network instance <name> <rest>`, with its authorization, accounting, audit and completion (55651a420d), and `| limit table <name>` (7e2ba19fcc).
- The route list, route lookup, path MTU, support archive, web route page, offline route list and DDoS direction answer for an instance (ab6c975b8a).
- One worker, `internal/core/vrffollow`, opens the BFD loops of an instance again, with and without an event bus (cf2dce502b, 5a1296929f).

### Bugs Found/Fixed
- A VPP route kept its MPLS label after the label went away: ab22bb3971, seen red with the fix taken out.
- The FIB writer did not load when `static` in an instance or in a named table was the only producer: `TestInstanceProducerGetsFIBWriter`, and `ni-static.ci`, whose config has no `fib` block.
- `ni-static.ci` deleted the connected routes too before a restart, and failed once under load: a fault of the test, fixed in b23561d0a4. A second fault of the same test, a packet that joined an unanswered neighbour lookup, was fixed in 338937cafc.

### Documentation Updates
- 6367fc5ddb and the commit of each step changed the pages of the Documentation Update Checklist (finding doc-1: writing the generated command catalogue again changes nothing for this spec).
- Closing commit: `website/data/comparisons/nos.json` and `website/compare/nos.md` said that Ze has no VRF; `features/network-instance.md` said that no functional test creates an instance.
- Read and still right: `website/guides/index.md`, `docs/guide/policy-routing.md`, the static route line of `website/use-cases/site-to-site-vpn/index.md`. `website/compare/bgp.md` names no VRF but MAC-VRF (search for `vrf`).
- `./le doc pages list spec vrf-4a-instance-base-and-static` lists 56 pages that this closure answers for. The work changed 15 of them. An independent reader judged the other 41: 38 are right, and `docs/guide/route-policy.md`, `docs/features/cli-commands.md` and `docs/plugin-development/schema.md` were incomplete and are corrected in the closing commit.
- `./le doc consistency check` exits 1 with 1298 errors in the whole tree on 2026-12-25. None of them names this spec. Seven are decision rows with a Source that does not resolve, on four pages of the checklist of this spec, and this work wrote none of the seven rows.
- Wiki pages behind until the next sync: the pages of `../wiki/` that name a VRF or a network instance, among them bfd, cli, command-reference, comparison, configuration-reference, fib-kernel, health-checks, plugins, policy-routing, show-commands, tacacs and vpp.

### Deviations from Plan
- The follower is in the new package `vrffollow` and not in `vrfnet`, because the logger opens its sockets through `vrfnet`.
- AC-36 is proven by `test/parse/ni-redistribute-refused.ci`, which the plan did not name. The plan gave it to `ni-cli.ci`.
- The step 9 line "`ni-static.ci` gets the BFD loop of AC-10" was done in `ni-bfd-session.ci` seq 13-19 instead, which already has both ends of a session (c77ef4303c, finding test-1).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `ni-static.ci` left the BFD loop out: "no config can ask for one yet" | A BFD session takes `vrf red` since Phase 3, and `ni-bfd-session.ci` uses it | Closing review | c77ef4303c, `ni-bfd-session.ci` seq 13-19 |
| approach | The comparison data still said that Ze has no VRF, two phases after it had one | Phase 3 planned the edit "after the commit" and nobody made it | Closing review | Corrected in the closing commit |
| approach | `docs/guide/command-catalogue.md` was not generated again in steps 7 and 8 | The checklist row 15 asks for it | Closing review | Checked: the generated page has no line that this spec changes |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| The block reaches its owner only | Done | `internal/component/config/declared_root.go`, `internal/component/plugin/server` | K-1 to K-3 |
| Data plane check for each entry | Done | `internal/component/config/dataplane_entries.go` | K-14 |
| Redistribution by table | Done | `internal/plugins/redistribute`, `internal/component/config/redistribute` | K-9 |
| A commit makes a lost device again | Done | `internal/component/iface/operation.go`, `instance_validate.go` | K-10 (4) |
| Static routes in an instance | Done | `internal/plugins/static/instance.go` | |
| `redistribute` in an instance | Done | `internal/component/config/loader_redistribute.go`, `internal/plugins/redistribute/instance.go` | No rule can be committed before 4e-2 |
| The instance form of a command | Done | `internal/component/command/instance_line.go`, `internal/component/plugin/server/instance_command.go` | K-7, K-8 |
| Views of the table of an instance | Done | `internal/component/iface/cmd/route_instance.go`, `internal/component/mtu/cmd/instance.go`, `internal/core/probe/instance_linux.go` | |
| One worker follows the devices | Done | `internal/core/vrffollow/follower.go` | `ni-bfd-session.ci` seq 13-19 |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-2 | Done | `TestInstanceFormForEachVerb`, `ni-cli.ci` seq 5-14 | |
| AC-4 | Done | `TestDataPlaneVerdictListNestedWiring`, `TestDataPlaneStartRefusesInstanceBlock` | |
| AC-7 | Done | `TestShowRIBRPFAnswersInstanceTable`, internal and forked; the instance form through SSH by `ni-cli.ci` | No daemon test asks `rib rpf` in an instance |
| AC-8 | Done | `ni-static.ci` seq 25-36, forked seq 80-90 | |
| AC-9 | Done | `ni-static.ci` seq 40-47 | |
| AC-10 | Done | Routes: `ni-static.ci` seq 25-36 (a), 50-59 (b), 21-24 (c). Loop: `TestInstanceLoopReopensOnANewDevice`, `TestVRFDeviceEventWakesTheReopener`; `ni-bfd-session.ci` seq 9-12 after a commit, seq 13-19 with no commit | |
| AC-11 | Done | `ni-static.ci` seq 25-36 | |
| AC-12 | Done | `ni-cli.ci` seq 24-37, `TestReadersAnswerInstanceTable`, `TestDDoSLocalAddressOfInstance` | See "What the evidence does not show" |
| AC-13 | Done | `ni-cli.ci` seq 17-23 and 39-44, `TestInstanceCommandUsesBareAuthorization`, `TestInstanceDenyThroughEachAuthorizer` | |
| AC-14 | Done | `ni-cli.ci` seq 16, `TestInstanceCommandRefusedWithoutSupport`, `TestCompletionAfterInstance` | |
| AC-21 | Done | `TestRedistributionStaysInTable`, `TestRedistributionConsumerPerTable`, `TestLocalOriginASPerTable` | |
| AC-30 | Done | `ni-static.ci` seq 60-77, `TestBlockCommitMakesLostDevice` | |
| AC-31 | Done | `TestLostDevicePlansPlaceInterfaces`, `TestInstanceEngineAppliesAfterInterfaces` | |
| AC-36 | Done | `ni-redistribute-refused.ci`, `TestRedistributeSourceWithoutInstanceRouteRefused` | |
| AC-39 | Done | `TestInstanceFormForEachVerb` | |
| AC-101 | Done | `ni-static-refused.ci`, `TestStaticInstanceBFDProfileRefused` | |
| AC-102 | Done | `TestRedistributionMainTableIsOneTable`, `TestOriginAdmissionTableIsMainTable`, the `redistribut*` tests | |
| AC-103 | Done | `TestFollowerOpensOnReturnedDevice`, `TestOwnProcessFollowsTheDevice` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| The 8 tests of `internal/component/plugin/server` | Done | `instance_delivery_test.go`, `instance_autoload_test.go`, `reload_instance_device_test.go`, `instance_redistribute_test.go`, `instance_command_test.go` | Exact names found |
| The 5 tests of `internal/component/config` | Done | `declared_root_tools_test.go`, `declared_root_test.go`, `dataplane_entries_test.go`, `loader_redistribute_instance_test.go` | Exact names found |
| `TestRedistributionConsumerPerTable`, `TestRedistributionRulesPerTable`, `TestRedistributionMainTableIsOneTable`, `TestRedistributionStaysInTable` | Done | the two `table_scope_test.go` | |
| `TestInstanceNeedIndependentOfInitOrder`, `TestOriginAdmissionTableIsMainTable`, `TestLocalOriginASPerTable` | Done | `config_need_order_test.go`, `bgp/redistribute/main_table_test.go`, `rpki_table_test.go` | |
| `TestLostDevicePlansPlaceInterfaces`, `TestBlockCommitMakesLostDevice`, `TestReadersAnswerInstanceTable` | Done | `internal/component/iface/instance_lost_test.go`, `readers_instance_test.go` | |
| The 3 `TestStaticInstance*` tests, `TestConnectedEmitsInstanceTables` | Done | `internal/plugins/static/instance_test.go`, `internal/plugins/connected/instance_redistribute_test.go` | |
| `TestInstanceDenyThroughEachAuthorizer`, `TestShowRIBRPFAnswersInstanceTable`, `TestDDoSLocalAddressOfInstance`, `TestFollowerOpensOnReturnedDevice` | Done | `cmd/ze/hub/aaa_full_line_test.go`, `show_rib_instance_test.go`, `direction_instance_test.go`, `internal/core/vrffollow/follower_test.go` | |
| `ni-static` | Done | `test/plugin/ni-static.ci` | The BFD loop is in `ni-bfd-session.ci` |
| `ni-cli`, `ni-static-refused` | Done | `test/plugin/ni-cli.ci`, `test/parse/ni-static-refused.ci` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The subsystems of `## Subsystems changed` | Done | 438 paths in 18 commits. Each planned test file and `.ci` exists |
| Pages of the Documentation Update Checklist | Done | |

### Audit Summary
- **Total items:** 9 requirements, 18 criteria, 31 unit tests, 3 functional tests
- **Done:** 9 requirements, 18 criteria, 31 unit tests, 3 functional tests
- **Partial:** none
- **Skipped:** none
- **Changed:** 3, recorded in Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A customer VRF gets a default route, and traffic follows it | functional, Linux 7.4 | `ni-static.ci` seq 19: the host gets no answer before Ze starts. Seq 25-36: it gets an answer after. 12 of 12 with the fixed test (run 33) |
| A command answers for one instance, and rights hold | functional, Linux 7.4 | `ni-cli.ci`, PASS in runs 28 to 32, under load in run 29 (12 rounds, 4 parallel) |
| A deleted device comes back by a commit | functional, Linux 7.4 | `ni-static.ci` seq 60-67 |
| Nothing changes without an instance | functional | `redistribut*` at 2ee37d0995: 31 of 31 in `test/plugin` (3 skipped, as before), 11 of 11 in `test/parse` |
| The whole family at the last code commit | functional, Linux 7.4 | Run 36 at 14b494bc6b: 77 results, `ni-cli` and `ni-bfd-session` among the green ones. Two tests were red, both by a fault of the test: `ni-static` sent into an unanswered neighbour lookup of its own (corrected in 338937cafc), and `redistribute-as112-announce` had no IPv6 address in its namespace (corrected in the test runner, 35fec4f0fe). Run 37 at e47ed84c8d: `ni-static` and `ni-bfd-session` pass once, and 12 times with 4 at a time |

### What the evidence does not show
Three Linux-only parts of step 8 passed their integration tests in run 32, but nobody has seen those tests fail with the code broken, because the shell guard refuses a test build from substituted source files. The other evidence for each:
- The readers of a VRF table: `ni-cli.ci` seq 32-37 (a route and a lookup that only `red` has), and `TestReadersAnswerInstanceTable` for the callers.
- The probe sockets in a VRF: `ni-cli.ci` seq 24-30 (1300 in `red` and 1200 in `blue`, for one address).
- The local-address lookup without a path, and `openHostBackend`: the passing integration tests of run 32 only. `TestDDoSLocalAddressOfInstance` covers the caller, with a test backend.

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| A BFD session for a static route in an instance | AC-101 refuses it here, and child 4d lifts the refusal | `plan/post-release/features/spec-vrf-4d-bfd.md` |
| A redistribution rule that an operator can commit in an instance | It needs a destination in the instance, which child 4e-2 brings | `plan/post-release/features/spec-vrf-4-protocols-and-services.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | The record that `./le spec review record` writes, made just before the closing commit |
| `./le spec review check` | Run just before the closing commit, on the files it holds |
| Rounds | 2. Round 2 found no fault left in the code, and its three ISSUEs are fixed |
| Reviewer lenses used | logic and wiring, authorization, tables, reload with undo and start, operator messages, documentation, tests |

Round 1 read the production diff of the 18 commits. It read the bodies of a sample of the unit tests, and of the four `.ci` files, and not every test. It did not read the README and the design page of every subsystem. `./le repo check` gave 23 lines, one of them of this work (code-1). `./le test weakened check` named 5 units, none of this work.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | A new number parse is not in the allow list, so `./le repo check` is red | `internal/component/config/loader_redistribute.go`, `redistributeBlocks`; `internal/le/repo/numberparse-allowlist.txt` | Fixed in c77ef4303c |
| test-1 | ISSUE | No daemon test shows that a BFD loop comes back on a device made by hand, with no commit (AC-10 (b)) | `test/plugin/ni-static.ci` | Test written in c77ef4303c, green in runs 35, 36 and 37 |
| doc-1 | ISSUE | The generated command catalogue was not written again | `docs/guide/command-catalogue.md` | No fault: writing it again changes nothing for this spec |
| r2-1 | ISSUE | The page as another session left it would undo a correction | `docs/guide/command-catalogue.md` | Left out of the closure |
| r2-2 | ISSUE | The Linux run was older than the last code commit | this section | Runs 36 and 37 |
| r2-3 | ISSUE | `network` was offered in a session with no command to follow it, `TestInterfaceUsesCoverSchemaLeaves` was red since 2ee37d0995, and the L2TP overflow fixture lacked the table number | `internal/component/command/instance_line.go`; two tests | Fixed in 49dc573108, which has the trailer of vrf-4d-bfd |
| r2-4 to r2-6 | NOTE | Three texts said too much or too little | `ni-bfd-session.ci`, `command-completion.md`, the news fragment | Reworded |
| doc-2 | ISSUE | The comparison said that Ze has no VRF | `website/data/comparisons/nos.json`, `website/compare/nos.md` | The closing commit |
| doc-3 | NOTE | The declaration said that no functional test creates an instance | `features/network-instance.md` | The closing commit |
| doc-4 | ISSUE | Three public pages were incomplete about instances | `docs/guide/route-policy.md`, `docs/features/cli-commands.md`, `docs/plugin-development/schema.md` | The closing commit |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/ni-static.ci`, `test/plugin/ni-cli.ci`, `test/parse/ni-static-refused.ci`, `test/parse/ni-redistribute-refused.ci` | Yes | `ls`: 17K, 16K, 2.0K, 2.6K |
| The other 97 files that the commits add | 95 of 97 | A loop over the 101 added paths names two as gone: `internal/core/vrfnet/follower.go` and `follower_test.go`, which moved to `internal/core/vrffollow/` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-8, AC-9, AC-11, AC-30 | Static routes in the table of `red` on a kernel | `ni-static` once and 12 of 12 at e47ed84c8d (run 37) |
| AC-10 | Routes and loop come back | Routes: as above. Loop: `ni-bfd-session` once and 12 of 12 at e47ed84c8d (run 37) |
| AC-2, AC-12, AC-13, AC-14 | The command form over SSH | `ni-cli` PASS at 14b494bc6b (run 36), 12 of 12 in run 34 |
| AC-101 | `bfd-profile` is refused with its fix | `ni-static-refused` passes |
| AC-36, AC-102 | Rules in an instance, and no change without one | parse `redistribut` 11 of 11, plugin `redistribut*` 31 of 31 at 2ee37d0995 |
| AC-4, AC-7, AC-21, AC-31, AC-39, AC-103 | Unit tests of the table above | Each name found at 698ed2bd7c. The packages were green when their commits landed, but for two tests that the review found red later: see r2-3 |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `network { instance red { static { ... } } }` in a file | `test/plugin/ni-static.ci` | Read: the route has protocol 250 in table 1001, and a packet follows it |
| `show network instance red rib static` over SSH | `test/plugin/ni-cli.ci` | Read: the rows of `red`, a refused user, and the accounting record |
| `network { instance red { redistribute { ... } } }` | `test/parse/ni-redistribute-refused.ci` | Read: the refusal and its fix |
| A block of a test plugin inside an instance | none, `TestNestedInstanceConfigDelivery` | The plan names a unit test. `ni-static.ci` takes the same way with a real plugin |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | validated | `ni-static.ci` seq 34-35, 42, 46-47: traffic crosses `red` with no new setting |
| A-2 | validated | `feature-gates.txt` has no row for either plugin, and the seal refuses a need with no owner |
| A-3 | validated | `ni-static.ci` seq 50-59: the routes come back with no commit |
| A-4 | validated | `ni-cli.ci` seq 24-30: 1300 in `red`, 1200 in `blue` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| The bare command decides, and a deny entry can refuse one instance (`authorization.md`, `tacacs.md`) | `internal/component/authz/full_line.go`, `internal/component/tacacs/full_line.go` | Yes |
| The commands that answer in an instance (`network-instances.md`) | the declarations of static, connected, the system RIB, `route`, `route lookup` and `mtu` | Yes |
| A lost device comes back with the next commit under `network` or `interface` | `internal/component/iface/instance_validate.go`, `lostInstance` | Yes |
| Comparison with other routers | `ze-network-instance-conf.yang`, `internal/plugins/static/instance.go` | Yes, corrected |
| Wire format, RFC, metrics, route metadata: no | The diff changes no protocol packet, no RFC summary and no counter. It renews one proof record, `RFC8893-3-1`, for the origin AS of each table | Yes |

## Core Insight

A right belongs to a command and not to the place where it runs. So the plain command decides, and the full line can only take a right away. A new instance then opens nothing that a profile or a TACACS+ server did not open already.
