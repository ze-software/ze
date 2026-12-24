# Spec: vrf-2-route-tables -- One prefix in several route tables, from every producer to the FIB writers

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); this spec owns the table-addressed route contract every later VRF phase builds on, decoupled from the VRF-independent FIB work in `spec-fib-nexthop-objects-vpp-metric.md`. |
| RFC gaps | - |
| Depends | - |
| Phase | 2 |
| Handoff | - |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 2 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Today a route is identified by its address family and its prefix alone, at every stage: the shared Loc-RIB, the route RPCs a forked plugin uses, the system RIB, the route-view protocol a forked system RIB reads, and the state of the FIB writers. Two routes to `10.0.0.0/8` that belong to two route tables therefore compete as one route. This phase makes the route table part of a route's address at each of those stages, so the same prefix is installed, updated and withdrawn independently in each table, on the Linux kernel and on VPP, with the system RIB inside the daemon or forked.

What this phase delivers:

- **One spelling of a table.** A table is named by its number. `254` is the main table, the table of the `default` instance, on every route wire, in the Loc-RIB, in the system RIB and in the FIB writers, as `networkinstance.DefaultTableID` already says. `0` names no table there and is refused wherever a route enters. Two private zeros stay, because neither leaves its owner: the static plugin and the routing-table registry write `0` for the main table in their own state, and the label channel's `TableID` has a zero of its own. The tables a route may name in this phase are `254` and the range reserved for network instances, `1000..1999` (`iprule.VRFTables`), whether or not an instance is configured for the number, because named instances stay refused until Phase 3.
- **A Loc-RIB per table.** The shared Loc-RIB becomes a set of Loc-RIBs, one per table, each exactly the store of today. Selection, the import gate, distances and the change stream work per table, and every change says which table it happened in.
- **Table-addressed route RPCs.** `route-install` and `route-remove` entries carry `table-id`. A `route-install` entry may also carry `next-hop-table-id`, the table its next hop is resolved in when that is not the route's own. The engine applies each entry to the table it names, tracks what each plugin installed per table, and withdraws it per table when the plugin disconnects.
- **A system RIB per table, in both placements.** Forwarding state, recursive next-hop resolution, equal-cost groups, publication order and the output ledger are kept per table. The route-view protocol carries the table, so a forked system RIB resolves and publishes exactly as the in-process one does. Every published forwarding change names its table.
- **FIB writers own a route per table and prefix.** `fib-kernel`, `fib-vpp` and `fib-dummy` hold and program one route per table and prefix. A second table for a prefix is a second route, never a move. `fib-vpp` maps the main table to the VPP table `fib vpp table-id` names, for an IP route, a labeled route and an SRv6 route alike.
- **SRv6 routes on VPP follow the same rule.** The steering of a prefix goes into the VPP table of its route, and two tables steer one prefix independently. Ze resolves the Service SID in the main table, whatever table the route is in, and VPP looks the encapsulated packet up there. Linux keeps today's lookup, its routing rules, which end in the main table unless a rule matches the encapsulated packet ("Known Limitations").
- **`show rib` answers one table, and says when others hold routes.** Bare `show rib` lists the main table. A new `| limit table-id <number>` key lists any table by its number, named or not. A counter of the answer says how many tables other than the one it lists hold a route in the Loc-RIB.
- **The kernel route importer stops misattributing.** A kernel route in a table other than main is no longer announced as a main-table route. It is not imported at all in this phase, where the umbrella says it is imported with its table: choice C-4.
- **The refusal of a missing table lands last.** No commit leaves an in-tree producer whose routes are refused.

The phase also delivers four things that the first form of the design did not hold, for faults found while it was built and tested. AC-31 to AC-39 are their criteria, and items 12 to 20 of "Before and after" show each with an example. Thomas approved the design that holds them on 2026-12-22, recorded in `9582dba34e`:

- **The kernel route importer announces what the main table holds.** The importer is the part of Ze that hands routes of other programs to redistribution, for `redistribute { destination bgp { import kernel; } }`. It withdraws its routes when it stops, repeats them for a BGP peer that comes up later, leaves out an IPv6 route that serves one source prefix only, announces the best of several routes to one prefix, and notices a route that Linux drops without saying so (AC-31 to AC-35).
- **The importer says when its routes can be out of date.** `ze show doctor` reports a main table that Ze cannot follow or read, and `ze show errors` lists the events that Linux dropped (AC-36, AC-37).
- **A warning about SRv6 steering left in the old VPP table.** After a change of `fib vpp table-id` and a restart, `ze show doctor` names each prefix that VPP still steers in the table the main table used before (AC-38).
- **A home router stops calling itself a default router when its last default route is gone.** This concerns a LAN that takes its IPv6 prefix from the provider. Ze now also notices a default route that went without a message from Linux, and `ze show doctor` warns when Ze cannot read the routes (AC-39).

What this phase does not deliver, and where it lives:

- The table of `inject-wire-route` and of `route-metrics`. Both are inputs of the BGP RIB, which has one instance until Phase 4 (`spec-vrf-4-protocols-and-services.md`). Choice C-2.
- The static `next-table` path, a route that names a table and no next hop. The umbrella gives it to Phase 6: its static `next-table` row (owner choice, 2026-12-21) defines the path, and its Phase 6 row owns it (`spec-vrf-6-redistribution.md`).
- Devices, VPP tables, `ip rule` layout and configured instances: Phase 3 (`spec-vrf.md`).
- Static routes in an operator-named table (`routing { table }`): they keep their direct kernel write, unchanged.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/rib/unified-locrib.md` - the shared Loc-RIB, the system RIB in both placements, `show rib`
  → Decision: the system RIB works "both from internal and external correctly" (owner requirement, 2026-11-12): every table behaviour of this spec is proven in both placements.
  → Constraint: `OnChange` handlers run under the shard write lock and the insert path allocates nothing with no chain configured: the table reaches a change as a value already held by the store, never computed per insert.
  → Constraint: the external projection is a reader, never a second Loc-RIB: it gains a table in its key and nothing else.
- [ ] `docs/architecture/forked-route-install.md` - route RPCs, the sink, disconnect withdrawal
  → Constraint: a persistent RPC failure closes the plugin's connection and the engine withdraws all of its routes, so a refusal of a missing table must never meet an in-tree producer.
  → Constraint: the wire carries names the engine resolves; an unknown protocol is refused, never registered. A table follows the same rule: validated, never created from a request outside the valid set.
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - the `ze-fib-vpp` source and the stale sweep
  → Decision: one FIB source for every Ze run; the sweep lists every table VPP holds under that source.
- [ ] `docs/architecture/fib/fib-depth-4-srv6.md` - SRv6 encapsulation in the FIB writers, "VPP backend" and "Ownership and restart"
  → Constraint: a VPP policy names the table of the outer IPv6 lookup and is shared by every prefix that uses its SID; the steering entry names the table of the destination prefix. Only the second is the route's table.
  → Constraint: SRv6 steering is never swept: the durable records keep it until an explicit change for its prefix, so a record left under an earlier `fib vpp table-id` needs a rule of its own.
  → Constraint: Linux looks an encapsulated packet up by the routing rules and the packet's mark unless the encapsulation names a table, which Ze's does not ("Facts"). The kernel compares that table when a route is deleted, and the netlink library does not show it, so naming it would also change how Ze deletes a route.
- [ ] `docs/architecture/static-routes.md` - main-table routes through the Loc-RIB, named tables written directly
  → Constraint: a named operator table has one writer and keeps the direct write (`RTPROT_STATIC`); this phase leaves it alone and corrects the page's reason ("the Loc-RIB carries no table").
  → Constraint: `show rib static` already writes a table's name in `table` and its number in `table-id` under `attributes`; `show rib` follows the same two keys.
- [ ] `docs/architecture/core-design.md` - "Which protocols insert, and what winning means", "FIB Kernel", "Facts"
  → Constraint: the startup sweep and the stop flush of `fib-kernel` list Ze's routes in every routing table, by owner mark.
  → Constraint: two statements there change with this phase: the Loc-RIB "carries no table", and a producer may name the main table "as 0 or 254".
- [ ] `docs/architecture/api/commands.md` and `docs/architecture/cli/command-completion.md` - what a `| limit` key owes
  → Constraint: a key declares one value kind, whose check and enumeration read one source; a value the kind refuses is an error, never an empty answer.
- [ ] `docs/architecture/plugin/plugin-system.md` - one `engineOps` entry per RPC, cross-boundary value types
  → Constraint: no new engine operation; the existing entries gain fields, and both the JSON and the native adapters read them through one evaluator.
- [ ] `ai/doors/system.md` - `pkg/` is a published contract; a plugin can run in another process
  → Constraint: the wire change is made on purpose, with its pages, and no version gate keeps an older plugin working (pre-release).
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - the owner's VRF choices
  → Decision: shared components keyed by table, per-instance protocols only (owner choice, 2026-12-21); table IDs are manual, in `1000..1999` (owner choice, 2026-12-21).

### RFC Summaries
- [ ] `standards/rfc/short/rfc9252.md` - the SRv6 Service SID of a BGP route, and the check that the SID is reachable
  → Constraint: RFC 9252 Section 5 (`standards/rfc/full/rfc9252.txt`): "If the SRv6 SID is reachable via more than one forwarding table, local policy is used to determine which table to use." Ze's policy is the main table, for a route of any table.
- [ ] `standards/rfc/short/rfc7084.md` - when an IPv6 customer edge (CE) router may call itself a default router on its LAN (AC-39)
  → Constraint: RFC 7084 G-4 (Section 4.1): "By default, an IPv6 CE router that has no default router(s) on its WAN interface MUST NOT advertise itself as an IPv6 default router on its LAN interfaces." The full text goes on: "That is, the "Router Lifetime" field is set to zero in all Router Advertisement messages it originates".
  → Constraint: RFC 7084 G-5 (Section 4.1): a CE router that loses its default routers "MUST explicitly invalidate itself as an IPv6 default router on each of its advertising interfaces by immediately transmitting one or more Router Advertisement messages with the "Router Lifetime" field set to zero".
- [ ] `standards/rfc/short/rfc4861.md` - how close together two router advertisements may be (AC-39)
  → Constraint: RFC 4861 Section 6.2.6: "consecutive Router Advertisements sent to the all-nodes multicast address MUST be rate limited to no more than one advertisement every MIN_DELAY_BETWEEN_RAS seconds." Section 10 sets that constant to 3 seconds, so "immediately" in G-5 waits for it.
- AC-39 changes how the router advertisement sender learns that a default route is gone, and stops it from counting one limited to a source prefix. It changes no message format and no timer. No other protocol behaviour changes in this phase; RFC 4364 work is Phases 8a and 8b.

**Key insights:** (those on the code before phase 2 say "before this work")
- Before this work `fib-kernel` compared tables and treated a changed table for a prefix as a move. `fib-vpp` keyed IP routes by table and prefix but not labeled ones, and sent `254` to VPP as VPP table 254.
- Before this work no producer could name a table: only the system RIB's withdraw path copied a table, and its validation admitted `0` and `254` only.
- Twenty-six fixture files under `internal/test/fixture` and one interop helper build `route-install` or `route-remove` entries by hand. They are producers, so the refusal of a missing table had to land with their conversion.
- `show rib | limit table 1001` is refused today: the `table` key takes a table's NAME, which the routing-table registry resolves, and an instance table has no name before Phase 3.
- The valid tables have one source in Go, `networkinstance.DefaultTableID` and `iprule.VRFTables`. A YANG range is static text and cannot read it, so this spec writes no table number in YANG.
- The system RIB's resolver reads through a small reader interface that a Loc-RIB and the forked projection both satisfy, so a resolver per table needs no new abstraction.
- An SRv6 route on VPP involves two tables: the one its destination prefix is steered in, and the one the encapsulated packet is looked up in. Before this work the first was any non-zero number, unchanged, so main named as `254` would have landed in VPP table 254.
- Before this work `fib-vpp` guessed the table of an SRv6 withdrawal that named none, and refused a labeled fallback outside the configured table. Both existed only because a change could name no table and a labeled route was keyed by prefix alone. Both are gone.

## Current Behavior (MANDATORY)

This section describes the code before phase 2, which is what the design started from. "Today" and the present tense mean that code, here and in "Existing Mechanisms". "Progress" says what has landed since.

**Source files read:**
- [ ] `internal/core/rib/locrib/manager.go` - `RIB.families` maps a family to its shards; `insert` looks the family up, runs the import gate, upserts under the shard lock and dispatches a `Change` holding family, prefix and best path. `RemoveKey` carries family, prefix, source and instance.
- [ ] `internal/core/rib/locrib/default.go` - `Default` returns the one process-wide Loc-RIB, nil in a forked plugin.
- [ ] `internal/core/rib/locrib/metrics.go` - shard metrics carry the labels `family` and `shard`; the shard label text is precomputed so no insert formats a number.
- [ ] `internal/core/rib/routeinstall/sink.go` - `InsertForward` and `Remove` build wire entries with no table; `send` retries three times, then closes the client.
- [ ] `pkg/plugin/rpc/types.go` - `RouteInstallEntry`, `RouteRemoveEntry`, `RouteMetricsInput` and `InjectWireRouteInput` carry no table.
- [ ] `pkg/plugin/rpc/route_view.go` - `RouteViewEntry` and `RouteViewCandidatesInput` identify a route by AFI, SAFI and prefix.
- [ ] `internal/component/plugin/server/dispatch_route.go` - `routeKey` is family, prefix, source, instance; `parseRouteInstall` validates a whole batch before `applyRouteInstall` writes; `withdrawPluginRoutes` removes a plugin's keys from `locrib.Default()`.
- [ ] `internal/component/sysrib/sysrib.go` - `prefixKey` is family and prefix; `resolvedFibEntry` resolves the winner's gateway through the one resolver, and `srv6SIDResolvable` asks the same resolver whether the Service SID is reachable.
- [ ] `internal/component/sysrib/nhresolver.go` - `newNHResolver` takes one reader; `Resolve` follows a recursive chain by longest match on family and address.
- [ ] `internal/component/sysrib/fibimport.go` - `fibChange` builds the published entry and sets no table.
- [ ] `internal/component/sysrib/route_view_output.go` - `routeViewValidateOutputEntry` refuses a table other than `0` or `254`; the cleanup withdraw copies the ledger's table.
- [ ] `internal/component/sysrib/register_route_value_kinds.go` - `checkRoutingTable` accepts a name the routing-table registry resolves; a number is unknown. The kind declares no enumeration, so Tab offers no table.
- [ ] `internal/core/rib/ribrows/query.go` - the `table` key keeps the rows whose `table` text equals the value; there is no key for a number.
- [ ] `internal/core/routingtable/registry.go` - names to numbers for operator tables; `default` is built in and resolves to `0`.
- [ ] `internal/plugins/static/show_rib_provider.go` - a named-table row carries the name in `table` and the number in `attributes.table-id`; a main-table row carries `default` and no number.
- [ ] `internal/component/sysrib/events/events.go` - `BestChangeEntry.TableID` exists with `omitempty`; nothing sets it on an add or an update.
- [ ] `internal/plugins/fib/kernel/fibkernel.go` - every ownership map is keyed by the prefix text, and so is the subject of a `fib-sync-failure` report; `forwardingTable` turns `254` into `0`; `programRouteLocked` computes `movedTable` and `cleanupAfterInstallLocked` deletes the route in the previous table.
- [ ] `internal/plugins/fib/vpp/fibvpp.go` - `installed` is keyed by prefix and table, `mplsInstalled` by prefix text.
- [ ] `internal/plugins/fib/vpp/backend.go` - `addRichRoute` reads table `0` as the configured table and any other number as a VPP table of that number.
- [ ] `internal/plugins/fib/vpp/mpls.go` - a label route carries the IP table an egress pop looks its payload up in.
- [ ] `internal/plugins/fib/vpp/srv6.go` - `srv6ChangeKey` passes a non-zero table unchanged and reads zero as the configured table; on a withdrawal it first looks for the one table that owns the prefix, and refuses when there are several. `hasSRv6Route` reads zero as any table. `acquirePolicy` gives the policy the configured table for the outer lookup; `addSRv6Steer` steers in the table of the key. Neither asks VPP whether the steering table exists.
- [ ] `internal/plugins/fib/vpp/srv6_fallback.go` - an ordinary route kept beside steering; a labeled one is refused unless its table is the configured one.
- [ ] `internal/plugins/fib/vpp/srv6_state.go` - `restore` checks the stored policies and steering against what VPP holds, each policy against the lookup table its own record names. `restoreSRv6`, in `srv6.go`, calls it, then refuses a retained labeled fallback whose table is not the configured one. An error of either stops every later route mutation. A restored policy whose lookup table is not the configured one keeps its steering and is not reused for a new route.
- [ ] `internal/plugins/fib/kernel/nexthop_linux.go` - `buildSEG6Encap` writes the SID and no table, so the kernel's routing rules choose the table of the encapsulated packet. `buildMultiPath` gives each equal-cost member an encapsulation of its own.
- [ ] `internal/plugins/fib/kernel/backend_linux.go` - `ownedRouteKey` names a route by prefix, table and Ze's protocol, with no priority and no encapsulation; withdrawals, the sweep and the stop flush delete by it. `replaceOwnedRoute` lists one prefix in one table, installs the route, then deletes each Ze route there that has another priority, using the route it listed, encapsulation included. It reads ESRCH as absent.
- [ ] `internal/plugins/fib/kernel/backend.go` - `showInstalled` answers `show fib kernel` with a prefix and a next hop per row, and no table. `commandDecls`, in `register.go`, declares the same two columns.
- [ ] `internal/plugins/fib/kernel/drift.go` - `checkDrift` copies the installed routes by prefix, lists Ze's routes in the kernel, drops every one outside main, and compares next hops. A finding's subject is the prefix alone. It feeds `show system drift` and `doctor-dataplane-drift`.
- [ ] `internal/plugins/fib/kernel/fibkernel.go` (`sweepStale`, `flushRoutes`, `flushResidueLocked`, `reportFlushLocked`) and `route_recovery.go` (`recoverMissingRoutes`) - each report names the first route it failed on by prefix alone (`first-failure`, `first-prefix`), and `flushResidueLocked` decides whether a listed route is a leftover of this run by its prefix alone. The flush report also gives the prefix and the table of its first leftover, `0` for main.
- [ ] `internal/plugins/fib/kernel/pending_retry.go` - a refused change waits for its retry by prefix, one per prefix.
- [ ] `internal/component/mpls/forwarding_linux.go` (`dumpMPLSRoutes`) and `internal/plugins/fib/vpp/mplsforwarding.go` (`dumpPushForwarding`) - the two readers of `show mpls forwarding`. The first lists the labeled routes of the kernel's main table only, the second those of every VPP table. A row of either names a prefix and no table.
- [ ] `internal/component/sysrib/show_rib_children.go` (`showRIBNexthop`, `nextHopRowKeys`) - one row of five keys per next hop the one resolver tracks. `dependents` is a list of prefixes, and the declared columns and address fields are read from the row's type.
- [ ] `internal/test/plugins/fakefib/fakefib.go` (`runEmit`) and `yang/ze-fakefib-cmd.yang` - a test plugin that emits `(system-rib, best-change)` and does not subscribe to it. An `add` names a table only when the line has `tableid`, and the YANG says its absence means the main table. A `withdraw` refuses every attribute, so it never names a table.
- [ ] `internal/plugins/fib/kernel/monitor.go` - `handleExternalChange` finds the owned route by prefix, compares its one table and priority with the event's, and publishes `(fib, external-change)` with no table.
- [ ] `internal/plugins/fib/dummy/fibdummy.go` - keys a route by table and prefix, and reads a SID only to know that the route has a target.
- [ ] `internal/core/rib/ribrows/row.go` - the comment of `Core.Table` says null is "for a route that sits in no table".
- [ ] `internal/plugins/fib/vpp/routesource.go` - `dumpRoutes` lists every table under the source; `markStale` records them by table and prefix.
- [ ] `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` - `leaf table-id`, `uint32`, default `0`.
- [ ] `internal/plugins/kernel/kernel.go` - `handleRouteEvent` keys `announced` by prefix and never reads the event's table.
- [ ] `internal/core/routewatch/routewatch_linux.go` - `ListRoutes` filters on `RT_TABLE_MAIN`; live updates carry the table of any table.
- [ ] `internal/core/networkinstance/registry.go` - `DefaultTableID` is `254`.
- [ ] `internal/core/mplsfib/events.go` - the label channel's `Entry.TableID` means zero for in-label entries and a private push context otherwise.
- [ ] `internal/plugins/fib/kernel/mplsentry.go` - private push contexts are selected by a packet mark, in a namespace of their own.

**Behavior to preserve:**
- A router with no route outside the main table programs the same kernel and VPP state as today, in the same order. One exception is a fix: with `fib vpp table-id` other than 0, a VPP path that names a gateway and no device gains its lookup table. What such a router announces from the kernel, what its router advertisements say after a lost default route, and what it reports do change (AC-31 to AC-39).
- `locrib.Default()` and `routeinstall.New` keep their signatures and address the main table, so no in-process producer changes.
- The import gate, distances, `Reselect`, equal-cost groups, LDP decoration, `fib-withhold`, publication order, replay and the output ledger.
- Zero allocations per insert with no import chain (`TestLocRIBInsertNoChainZeroAlloc`, `TestLocRIBHiddenInsertZeroAlloc`).
- Static routes in an operator-named table, and the IKE source-guard tables.
- The SRv6 encapsulation `fib-kernel` writes on Linux, its three kernel capabilities, and the way it deletes a route.
- The `(mpls-fib, entry)` channel and its `TableID`, whose zero has another meaning (see Key Design Decisions).

**Behavior to change:**
- A route names its table at every stage; a route that names none is refused.
- A second table for a prefix is a second route in every FIB writer.
- `fib-vpp` maps `254` to the configured VPP table, for IP, labeled and SRv6 routes.
- `fib-vpp` no longer guesses the table of a withdrawal that names none, no longer refuses a labeled fallback outside the configured table, and refuses to steer into a VPP table that VPP does not hold.
- Whatever a FIB writer keeps, retries, compares, reports or answers about a route is by table and prefix ("State Keyed by Table"). `show fib kernel`, the `fib-sync-failure`, sweep, flush and recovery reports and the `(fib, external-change)` event say which table a route is in. So does every row of `show fib vpp`, a labeled one and one in VPP table 0 included. `show fib dummy` prints `254` for main, where it prints `0` today.
- `show system drift` and `doctor-dataplane-drift` compare the routes of `fib-kernel` in every table, not in main alone.
- `show mpls forwarding` lists the labeled routes of every route table and names the table of each.
- `show rib nexthop` lists the next hops of every table. A row names the table its next hop is looked up in, and each dependent names its own.
- The test plugin `fakefib` names a table on every change it emits.
- After a change of `fib vpp table-id`, a main-table route takes away the SRv6 steering and the kept fallback its prefix still has in the previous VPP table.
- A kept MPLS record of another VPP table than the configured one no longer blocks route changes (AC-24). `doctor-fib-vpp-table-id-pending` loses the text and the fix it has for that one case, and the rest of the finding stays as it is.
- The kernel importer ignores routes outside the main table.
- The kernel importer withdraws its routes when it stops, answers a replay request, ignores an IPv6 route limited to a source prefix, announces the preferred route of a prefix, and reads the main table for the routes that Linux drops with no event. It reports when it cannot (AC-31 to AC-37).
- `ze show doctor` warns about SRv6 steering that the main table left in a former VPP table (AC-38).
- The router advertisement sender takes the IPv6 default routes of a WAN from reads of the main table. A default route limited to a source prefix no longer counts, and a table that cannot be read is a warning (AC-39).
- A VPP path that names a gateway and no device carries the VPP table that gateway is looked up in. Today it carries none, for an IP route, a labeled route and a label swap or pop alike, so VPP looks the gateway up in VPP table 0 even when `fib vpp table-id` is `7`. Only an egress pop names its table today.
- `show rib` answers one table: main by default, another by number through the new `| limit table-id`. The `table` key keeps its meaning, the table's name.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared Loc-RIB | `internal/core/rib/locrib/manager.go` (`RIB`) | One store per process, families created on first insert | Extends: the same store, one per table, held by a table set |
| Process-wide accessor | `internal/core/rib/locrib/default.go` (`Default`) | Returns the one Loc-RIB, nil when forked | Extends: returns the main table's Loc-RIB of the process-wide set |
| Lazy family creation with subscriber template | `manager.go` (`familyShardsFor`, `OnChange`) | A family created later inherits every subscriber | Extends: a table created later inherits every set-level subscriber the same way |
| Forked sink | `internal/core/rib/routeinstall/sink.go` (`Sink`) | Buffers entries, flushes per SPF, closes on persistent failure | Extends: a sink is bound to one table and stamps it |
| Route RPC dispatch | `internal/component/plugin/server/dispatch_route.go` | Validates a batch whole, applies it, tracks keys per plugin | Extends: the key and the tracking gain the table |
| Table vocabulary | `internal/core/networkinstance/registry.go` (`DefaultTableID`), `internal/core/iprule/iprule.go` (`VRFTables`) | Names the main table and the instance range | Extends: the one validity test of a route table reads these two |
| System RIB key | `internal/component/sysrib/sysrib.go` (`prefixKey`) | Family and prefix | Extends: the key gains the table |
| Resolver over a reader | `internal/component/sysrib/nhresolver.go` (`newNHResolver`) | One resolver over one reader | Extends: one resolver per table, each over its table's reader |
| Route-view protocol | `pkg/plugin/rpc/route_view.go`, `docs/architecture/api/process-protocol.md` "System routing views" | Six operations between the daemon and a forked system RIB | Extends: entries, the candidate selector and published output carry the table |
| Forwarding event | `internal/component/sysrib/events/events.go` (`BestChangeEntry.TableID`) | Field exists, unset on adds | Extends: always set; gains the next-hop table |
| Kernel table handling | `internal/plugins/fib/kernel/fibkernel.go` (`movedTable`, `staleTables`, `supersededTables`) | Per prefix, with a list of tables beside it | Replaces: ownership keyed by table and prefix; the move and the lists of tables go. What stays, per table and prefix, is how many Ze routes are left there: two stale ones of different priorities, or a superseded one the kernel refused to delete |
| Removal of a superseded priority | `internal/plugins/fib/kernel/backend_linux.go` (`replaceOwnedRoute`) | When a route's distance changes, installs the new priority, then deletes each other Ze priority of that prefix in that table, by the route it listed | Unchanged: it already works in one table. The listed route of a single next hop carries its SRv6 encapsulation, which the kernel compares, and the library reads and writes all Ze put in it. AC-26 proves it per table |
| Kernel reports that name a route | `internal/plugins/fib/kernel/fibkernel.go` (`raiseSyncFailure`), `backend.go` (`showInstalled`), `monitor.go` (`externalChangeEvent`) | Name a prefix alone | Extends: each names the table too. Without it, a success in one table clears the warning of a failure for the same prefix in another (AC-27) |
| Kernel reports of the first route that failed | `fibkernel.go` (`sweepStale`, `flushResidueLocked`, `reportFlushLocked`), `route_recovery.go` (`recoverMissingRoutes`) | Count routes and name the first by prefix; the flush matches leftovers by prefix | Extends: counted, matched and named by table and prefix (AC-28) |
| Dataplane drift check | `internal/plugins/fib/kernel/drift.go` (`checkDrift`), over `internal/core/drift` | Compares the main table's routes with the kernel's, for `show system drift` and `doctor-dataplane-drift` | Extends: compares by table and prefix, and a finding names its table (AC-29). The registry, the command and the doctor check pass a finding on and stay as they are |
| Readers of `show mpls forwarding` | `internal/core/mplsfib/forwarding.go` (`ForwardingEntry`), `internal/component/mpls/forwarding_linux.go`, `internal/plugins/fib/vpp/mplsforwarding.go` | One row per label entry or labeled route, with no table | Extends: the row of a labeled route carries its table, and the kernel reader lists every route table (AC-30) |
| Next hops the resolver tracks | `internal/component/sysrib/show_rib_children.go` (`showRIBNexthop`) | One row per next hop of the one resolver, with its dependents as prefixes | Extends: the rows of every table's resolver, each naming its table, and each dependent as a record of its prefix and its table (AC-30) |
| VPP route key | `internal/plugins/fib/vpp/backend.go` (`ipRouteKey`) | Table and prefix for IP routes | Extends: labeled routes use the same key |
| SRv6 steering on VPP | `internal/plugins/fib/vpp/srv6.go` (`srv6ChangeKey`, `acquirePolicy`, `addSRv6Steer`) | Steers a prefix into a table by a policy that looks the outer packet up in the configured table | Extends: the key takes the mapped table. Replaces: the search for the table of a change that names none |
| SRv6 ownership records | `internal/plugins/fib/vpp/srv6_state.go`, `srv6_fallback.go` | Keep policies, steering and fallbacks across a restart, by prefix and VPP table | Extends: a steering and a fallback record gain the number of their route table, and a record without it belongs to main. A labeled fallback may be in any table a route may be in |
| SRv6 encapsulation on Linux | `internal/plugins/fib/kernel/nexthop_linux.go` (`buildSEG6Encap`, `buildMultiPath`) | Writes the SID and no table, through the netlink library's encapsulation type | Unchanged, for a route of any table. Why it does not name the main table: "Alternatives set aside" |
| Service SID check | `internal/component/sysrib/sysrib.go` (`srv6SIDResolvable`), `fibimport.go` (`trackNextHops`) | Resolves the SID with the one resolver, and tracks it | Extends: always the main table's resolver, and the dependency is tracked there |
| Stale sweep by owner mark | `rtm_protocol` 250 in `fib-kernel`, FIB source `ze-fib-vpp` in `fib-vpp` | Lists every table for Ze's mark | Does not change the listing: the mark already proves ownership in any table |
| Label channel | `internal/core/mplsfib/events.go` (`Entry.TableID`) | Private push contexts in a mark namespace | Does not apply: another namespace with another zero |
| Direct static write | `docs/architecture/static-routes.md`, "A NAMED table keeps the direct write" | Named operator tables bypass the Loc-RIB | Does not apply: one writer per such table, no instance |
| Table name key | `internal/component/sysrib/register_route_value_kinds.go` (`checkRoutingTable`), `internal/core/routingtable/registry.go` (`Resolve`) | `\| limit table` takes a name of the routing-table registry | Unchanged: `table` keeps one meaning, the name. Phase 3 adds instance names to what it resolves |
| Operator table numbers | `internal/core/routingtable/registry.go` (`Registry`) | Resolves a name to a number; it cannot be asked for a number or listed | Extends: it answers whether a number is a configured table and lists the numbers, for the `table-id` kind |
| `limit` keys of the BGP rows | `internal/component/bgp/plugins/rib/rib_pipeline.go` (`buildValueFilterStage`), `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` and `pre_policy_view.go` | Each reads the shared `table` key itself and refuses a key it does not know | Extends: each reads `table-id` beside `table`; their rows are in the main table, so `254` keeps them and any other number keeps none |
| Re-judging stored paths | `internal/core/rib/locrib/distance.go` (`Reselect`), `policy.go` (`PublishPolicy`), `internal/component/sysrib/route_view_distances.go` | A new distance or import policy re-judges every path of the one Loc-RIB | Extends: it re-judges every table's store |
| LDP label bindings | `internal/component/sysrib/ldp_binding.go` (`decorateLDPPath`, `applyLabelBindings`) | A binding, found by prefix and next hop, adds a label to a route | Extends: a binding belongs to the main table, so only a main-table route takes its label |
| Shared `show rib` keys and value kinds | `internal/core/rib/ribrows/query.go`, `internal/component/sysrib/show_rib_pipes.go` (`showRIBKeyValues`) | Each key declares one value kind | Extends: one key, `table-id`, with a kind of its own |
| Table number of a row | `internal/plugins/static/show_rib_provider.go` (`attributes.table-id`) | Printed for a named table | Extends: the system RIB prints the same key for every row outside main |
| Counters a producer adds to the envelope | `ribrows.AnswerCounting`, used by `internal/plugins/isis/show_rib_provider.go` | IS-IS adds counters beside `routes-total` | Extends: those counters count the rows an answer keeps, and `other-tables-total` counts tables no row of the answer is in. The envelope gains a counter whose value the producer supplies, and the system RIB supplies the daemon's number. `\| totals` and `\| histogram` replace the envelope and carry no such counter, as today |
| Kernel route importer | `internal/plugins/kernel/kernel.go` (`routeObserver`) | Before this phase: announces each route event of another program as a main-table route, whatever its table. It keeps prefixes alone, so the last event of a prefix decides, and it answers no replay | Extends: main-table routes only (AC-11). It holds every route of a prefix, announces the one the kernel prefers, reads the table again, answers a replay, and withdraws everything before it returns (AC-31 to AC-35) |
| Shared route watcher | `internal/core/routewatch/routewatch.go` (`Watcher`, `Global`), `docs/architecture/core-design.md` "Shared Route Watcher" | One netlink subscription for all its handlers. It is opened again each time the netlink library ends it, and a read of routes uses another socket | Stays for `fib-kernel`. The importer leaves it for `MainTable`, in the same package, which follows the main table on one socket of its own. Route events, link changes and the answers of its reads arrive there in one order, no event waits for a read to end, and the socket stays open after lost events ("Kernel Route Redistribution" on the same page). `RouteEvent` is shared, and gains what tells two routes of one prefix apart |
| Replay request of redistribution | `internal/core/redistevents/events.go` (`ReplayRequestEvent`), sent by `internal/plugins/redistribute/replay.go` (`fire`) | The orchestrator asks every producer to state its routes again, with a token that the answer carries in `ReplayID`. Static, IS-IS, OSPF and other producers answer it | Extends: the importer answers it too (AC-32). The request, the token and the orchestrator do not change |
| Runtime doctor checks of a plugin | `pkg/plugin/sdk/sdk_callbacks.go` (`OnDoctorCheck`), `docs/architecture/doctor-and-health-checks.md` "The runtime phase: checks only the daemon runs" | A plugin declares a check, and the daemon asks the running plugin for its findings. `fib-vpp-srv6` reports refused SRv6 state this way | Extends: `kernel-route-import` is a new check of the importer (AC-36), and `fib-vpp-srv6` gains the finding `doctor-fib-vpp-srv6-former-table` (AC-38). The mechanism does not change |
| Report queue of a plugin | `internal/component/plugin/issuequeue/queue.go` (`Queue`), over `internal/core/report` | Carries a plugin's errors and warnings to the daemon's report bus, from inside the daemon or forked, without making the caller wait. `show errors` lists the errors | Extends: the importer raises `doctor-kernel-route-events-lost` through it, at most once in ten minutes (AC-37). The queue and the bus do not change |
| Replay window of `fib-vpp` | `internal/plugins/fib/vpp/fibvpp.go` (`run`), `mplsstale.go` (`labelSweepDelay`) | A new writer asks for its routes again, waits 30 seconds, then removes the routes and labels that no source claimed | Extends: the end of the same wait lets `fib-vpp-srv6` report steering that is still in a former main table (AC-38). It sweeps no steering |
| Default routes behind the Router Lifetime | `internal/plugins/iface/ra/sender_linux.go` (`wanResolver`, and `watchDefaultRoutes`, which phase 9 removed), `advertiser.go` (`routerLifetime`, `urgent`), `docs/features/interfaces.md` "Send loop" | Before this phase: the sender listed the default routes once and then applied the events of the shared route watcher, so a route removed between the two stayed held | Replaces: `defaultsFollower` in `wan_defaults.go` follows the main table through `MainTable`, as the importer does, and takes the routes from reads alone (AC-39). `advertiser` still decides the Router Lifetime and when an advertisement is urgent |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/features/interfaces.md` | Send loop | `internal/plugins/iface/ra` | "read once more, so a route removed at that moment is not kept." | agrees | A read that an event disturbed is not applied, and another one decides (AC-39) |
| `docs/features/interfaces.md` | Send loop | `internal/plugins/iface/ra` | "A default route limited to a source prefix (`from S`) does not count." | agrees | `MainTable` does not deliver such a route, so neither the sender nor the importer sees it (AC-33, AC-39) |
| `docs/features/interfaces.md` | Send loop | `internal/plugins/iface/ra` | "Until then, two mistakes are possible: a default route lost with no event is kept, and a WAN that lost one of its two default routes can count as having none." | agrees | The last column of AC-39 permits both mistakes until a read is complete, and "Known Limitations" explains them |
| `docs/features/interfaces.md` | Send loop | `internal/plugins/iface/ra` | "Until a read succeeds, `ze doctor` shows the warning `doctor-iface-ra-default-routes` with the cause." | agrees | The third run of AC-39 |
| `standards/rfc/short/rfc7084.md` | Compliance Checklist | `internal/plugins/iface/ra` | "[RFC7084-4.1-4] [MUST NOT] G-4: By default, an IPv6 CE router that has no default router(s) on its WAN interface MUST NOT advertise itself as an IPv6 default router on its LAN interfaces. (§4.1)" | agrees | With no counted default route through the WAN, the Router Lifetime is 0. A default route limited to a source prefix does not count, because it does not carry every packet of the LAN (AC-39) |
| `standards/rfc/short/rfc7084.md` | Compliance Checklist | `internal/plugins/iface/ra` | "[RFC7084-4.1-5] [MUST] G-5: By default, if the IPv6 CE router is an advertising router and loses its IPv6 default router(s) and/or detects loss of connectivity on the WAN interface, it MUST explicitly invalidate itself as an IPv6 default router on each of its advertising interfaces by immediately transmitting one or more Router Advertisement messages with the "Router Lifetime" field set to zero [RFC4861]. (§4.1)" | agrees | The advertisement with Router Lifetime 0 leaves ahead of the periodic one, once Ze knows of the loss. AC-39 is about knowing: an event, lost events and a link change each make Ze read the table |
| `standards/rfc/short/rfc4861.md` | Compliance Checklist | `internal/plugins/iface/ra` | "[RFC4861-6.2.6-3] [MUST] (If a single advertisement is sent in response to multiple solicitations, the delay is relative to the first solicitation.) In addition, consecutive Router Advertisements sent to the all-nodes multicast address MUST be rate limited to no more than one advertisement every MIN_DELAY_BETWEEN_RAS seconds. (§6.2.6)" | agrees | The urgent advertisement still leaves at least 3 seconds after the last one (AC-39) |
| `standards/rfc/short/rfc4861.md` | Compliance Checklist | `internal/plugins/iface/ra` | "[RFC4861-6.2.6-4] [MUST NOT] In all cases, however, unsolicited multicast advertisements MUST NOT be sent more frequently than indicated by MinRtrAdvInterval. (§6.2.6)" | agrees | The periodic advertisements keep this interval. The urgent one after a lost default route can leave sooner, as before this phase, which changes no timing. RFC 7084 G-5 governs it: a CE router that loses its default routers MUST send the Router Lifetime of 0 "immediately", and waiting out the interval, which can be minutes, would break that. `docs/features/interfaces.md`, "Send loop", says the same: it leaves "at once rather than at the next periodic one (G-5)" and keeps the 3 seconds of the row above |
| `docs/architecture/cli/plugin-modes.md` | Design Principle | `pkg/plugin/sdk` | "Engine mode: full YANG RPC protocol over the plugin hub TLS connection." | agrees | `RouteRemove` stays a call of this protocol. In the SDK only its comment changes, and the table is in the entry it sends |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "An install of Ze that is not a package lives under /usr/local" | agrees | No packaging changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The launcher runs the latest installed version, unless an environment variable" | agrees | No packaging changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No service unit changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Old versions are kept: installing a version removes no other" | agrees | No packaging changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The version commands take the spelling the CLI grammar requires" | agrees | No version command changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "There is no install.sh. The Linux tarball holds its files" | agrees | No packaging changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Ze does not require root to run. It runs as the ze user" | agrees | No privilege changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "A first-release version directory holds ze alone" | agrees | No packaging changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "On vendor Linux kernels, the generated ze.service unit emits" | agrees | No service unit changes |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `pkg/plugin/sdk` | "An enabled image server names the interfaces it listens on, one or several" | agrees | No image server or listener changes. In the SDK only a comment changes |
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | every directory | "A change under `pkg/` is a change to a published contract." | agrees | The route wire records change on purpose, with `process-protocol.md` and the plugin development pages in the same work |
| `ai/doors/system.md` | A plugin can run in another process | every directory | "DirectBridge is an in-process optimization of the same protocol" | agrees | One evaluator reads the table for the JSON and the native adapters; the forked system RIB is proven by a twin test |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/core/rib/locrib` | "external plugin which may need what the RIB need are out of scope ATM" | agrees | Tables add no address family and owe a forked system RIB no decoding work beyond one integer |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | `internal/component/sysrib` | "Please change it so we support it both from internal and external correctly." | agrees | Every table behaviour has a base test and a forked twin |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/core/rib/locrib` | "**The Loc-RIB is a set of stores, one per route table.**" | agrees | This is the design: `locrib.TableSet` holds one Loc-RIB per table (AC-1) |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "The answer lists one route table: the main table, whose rows write `table` `default`" | agrees | `table` is the table's name, null for a table that has none; the number of a table other than main is in `attributes.table-id` (AC-18) |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "row per next hop tracked in any table: the `table-id` it is looked up in" | agrees | There is one resolver per table, and `show rib nexthop` gives the rows of each. No next hop and no dependent is left out (AC-30) |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/component/sysrib` | "Every row writes all six keys" | agrees | `table-id` is the sixth, because two tables can track one next hop. A dependent is a record of its prefix and its `table-id` |
| `docs/architecture/api/commands.md` | RIB Commands | `internal/component/sysrib` | "and dependents, the routes that use it, each {"prefix", "table-id"}, in prefix order" | agrees | The same row: it has `table-id`, and a dependent names its table (AC-30) |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/plugins/static` | "It has exactly one writer by construction, so there is nothing for a distance to decide, and it belongs to no network instance." | agrees | A named operator table keeps its direct write for these two reasons, although the Loc-RIB now holds a store per table (AC-14) |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/component/sysrib` | "It refuses any other number, and `routing { table }` refuses a number in that range." | agrees | The Loc-RIB holds the main table and `1000..1999`, and no operator table can have a number of that range |
| `docs/architecture/core-design.md` | System RIB | `internal/core/rib/locrib` | "The Loc-RIB is one store per route table, and each store selects its own routes, so one prefix in two tables is two routes." | agrees | The same store per table; the page sends the reason for the direct write of a named table to `static-routes.md` |
| `docs/architecture/core-design.md` | FIB Kernel | `internal/plugins/fib/kernel` | "`processEvent` refuses a change that names no table, an announcement or a withdrawal" | agrees | A producer names main as `254` only, and `0` is refused; `fib-kernel` compares the number as it is published (AC-17) |
| `docs/architecture/core-design.md` | Facts | `internal/plugins/fib/kernel` | "Linux looks the gateway of a new route up in the route's own table when that table is not main, and falls back to a full lookup when that fails. A route in table 1001 whose gateway only a device route of table 1001 covers is therefore accepted." | agrees | Relied on for A-6 and for a next hop in another table; the kernel functional tests run it |
| `docs/architecture/core-design.md` | Facts | `internal/plugins/kernel` | "Linux v7.3 removes the IPv4 routes that lost their last next hop when a link goes down or is deleted, when a link loses its last IPv4 address, when it joins or leaves a VRF, and when a nexthop object is deleted. It sends a route event for such a route only when the preferred source address of the route was removed." | agrees | The reason the importer reads the table after a link change, and the premise of AC-35 |
| `docs/architecture/core-design.md` | Facts | `internal/plugins/iface/ra` | "Linux v7.3 sends no route event for the IPv6 routes it removes because their link went down or was deleted, when `net.ipv6.route.skip_notify_on_dev_down` is 1. The setting is 0 by default, and each of these removals then has its event." | agrees | The premise of the third case of AC-39, a default route lost with its link. With the setting at 1, the sender and the importer read the IPv6 routes again after a link change |
| `docs/architecture/forked-route-install.md` | A sink per installer, not a remote Loc-RIB | `internal/core/rib/routeinstall` | "A persistent install or remove failure while the plugin's run context is live" | agrees | The design orders its phases around this: no in-tree sender is ever refused |
| `docs/architecture/forked-route-install.md` | Data-plane writer boundaries and direct-write exceptions | `internal/plugins/fib/kernel` | "static routes in a named routing table" | agrees | The exception stands; named operator tables keep the direct write |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The sweep | `internal/plugins/fib/vpp` | "the writer lists every route under its source in" | agrees | The listing stays by source over every table; survival is judged per table and prefix |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | A committed table-id waits for the next writer | `internal/plugins/fib/vpp` | "stores the value and opens no writer." | agrees | The decision stands: a commit of `fib vpp table-id` still opens no writer |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | A committed table-id waits for the next writer | `internal/plugins/fib/vpp` | "The VPP table of the main table is the same for the whole life of a writer." | agrees | The writer also programs the VPP table of each instance table a route names (AC-9, AC-22) |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | A committed table-id waits for the next writer | `internal/plugins/fib/vpp` | "The next main-table change of a prefix removes its steering from the old table" | agrees | The clean-up of a former main table (AC-25) |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | A committed table-id waits for the next writer | `internal/plugins/fib/vpp` | "the steering of a prefix no message names stays. Once the sweep delay has passed, `ze show doctor` reports that steering under `doctor-fib-vpp-srv6-former-table`." | agrees | AC-25 permits this survivor, and AC-38 asks for the finding |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | A committed table-id waits for the next writer | `internal/plugins/fib/vpp` | "with a restart of Ze as the fix" | agrees | The fix has one form. A kept labeled fallback of another table is restored in its own table and blocks no other route (AC-24), so it needs no fix of its own |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | `internal/plugins/fib/vpp` | "a committed `fib vpp table-id` the current VPP writer does not use yet, with both tables and a restart of Ze as fix (warning)" | agrees | The same consequence of AC-24, in the page's row for the check `fib-vpp-table-id` |
| `docs/guide/vpp.md` | Enabling FIB programming | `internal/plugins/fib/vpp` | "Ze removes the one of a prefix when the main route for that prefix is next announced or withdrawn." | agrees | The clean-up of a former main table (AC-25) |
| `docs/guide/vpp.md` | Enabling FIB programming | `internal/plugins/fib/vpp` | "only the entry of a prefix that no message names stays, and VPP still forwards that prefix in the old table" | agrees | The survivor of AC-25. The guide then names the warning and the command that removes the entry (AC-38) |
| `docs/architecture/fib/fib-depth-4-srv6.md` | VPP backend | `internal/plugins/fib/vpp` | "Ze uses the VPP table of the main route table, the one `fib vpp table-id` names, for every new policy." | agrees | The outer packet is looked up in the table the SID was resolved in. A policy is shared by every prefix that uses its SID, in any table (AC-22) |
| `docs/architecture/fib/fib-depth-4-srv6.md` | VPP backend | `internal/plugins/fib/vpp` | "The prefix is steered in the VPP table of its own route table: the same configured table for `254`, and the VPP table of the same number for a network instance" | agrees | Every route names its table, and that selects the steering table alone (AC-22) |
| `docs/architecture/fib/fib-depth-4-srv6.md` | VPP backend | `internal/plugins/fib/vpp` | "One that names no table is refused, as an announcement is, and the route stays: Ze never searches the tables for its prefix." | agrees | A withdrawal names its table, and one that names none is skipped and logged (AC-17) |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Ownership and restart | `internal/plugins/fib/vpp` | "its fallback is installed, restored and removed in the VPP table its record names, and a fallback of another table stops no other route" | agrees | AC-9 keys a labeled route by table and prefix, so its fallback works in its own table (AC-24) |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Ownership and restart | `internal/plugins/fib/vpp` | "Retained table zero is an actual table identity, even if the configured default later changes." | agrees | The records hold VPP table numbers, where 0 is a real table. The mapping happens once, when a change enters the writer, so no later code reads a zero as absent |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Ownership and restart | `internal/plugins/fib/vpp` | "absence from a partial replay is not permission to sweep them" | agrees | Nothing sweeps steering. AC-25 removes a former main table's steering only when a main-table change for the same prefix arrives |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Kernel backend | `internal/plugins/fib/kernel` | "`buildSEG6Encap` builds the encapsulation and `buildRichRoute` reaches it." | agrees | The same two build it, unchanged. The route goes in the kernel table the entry names. In a table of `1000..1999` that needs the condition of the next row |
| `docs/architecture/fib/fib-depth-4-srv6.md` | A route in the table of a network instance | `internal/plugins/fib/kernel` | "A route with a SID in a table of `iprule.VRFTables` (1000 to 1999) is installed only when the `srv6-forward-ttl` probe answers that the kernel has patch `0014-seg6-forward-ttl`." | agrees | AC-23 of `spec-vrf-3-linux-instances.md` added this condition after this phase landed (`6164d8af51`). Without that answer the route stays pending, and `doctor-srv6-instance-route` counts it. A route in table `254` does not ask |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Kernel backend | `internal/plugins/fib/kernel` | "the first-SID lookup uses `ip6_route_output` (output routing with no ingress interface) instead of `ip6_route_input`" | agrees | Unchanged, and relied on: with no ingress device, a route's own table has no part in the lookup of the SID, so on Ze's kernel a route of table `1001` reaches the SID as a main-table route does |
| `docs/architecture/core-design.md` | FIB Kernel | `internal/plugins/fib/kernel` | "therefore leaves withdrawn routes and superseded priorities retired." | agrees | A changed distance retires the old priority in the route's own table and in no other (AC-26). The monitor finds the owned route by table and prefix, so a deletion in one table is never answered with the route of another |
| `docs/architecture/core-design.md` | FIB Kernel | `internal/plugins/fib/kernel` | "the route is already gone, typically flushed by the kernel with the device it" | agrees | An ESRCH still reads as absent. The key of a withdrawal names the table of its route. The delete of a superseded priority uses the listed route, which names everything Ze wrote, so the kernel does not miss it |
| `docs/architecture/core-design.md` | FIB Kernel | `internal/plugins/fib/kernel` | "reassertion through `fib/external-change`." | agrees | The event gains the table of the route it is about (AC-27) |
| `docs/architecture/diagnostics/production-diagnostics.md` | Dataplane drift (`show system drift`) | `internal/plugins/fib/kernel` | "The `fib-kernel` check compares routes by route table and prefix, in every route table." | agrees | A finding names its table (AC-29). The check stays read-only, as the page asks of every drift checker, and keeps its bound of 64 findings, counted over every table |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/vpp` | "VPP v26.06 looks an encapsulated packet up in the IPv6 table its SRv6 policy names (`fib_table`), whatever table the steered prefix is in, and refuses with -13 a policy whose table it does not hold." | agrees | One policy whose table is the VPP table of main serves a prefix steered in any table (AC-22), and its packets leave through the table the SID was resolved in (AC-23) |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/vpp` | "VPP v26.06 installs a steered prefix in the table the steering request names and does not check that it holds that table: the lookup of a missing table returns all ones, and the result goes to the route insertion as an index." | agrees | The writer therefore asks VPP for its tables before it steers, and refuses the route when the table is missing (AC-22, R-9) |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "Linux v7.3 looks an encapsulated SRv6 packet up by the routing rules and the packet's mark when its encapsulation names no table: with no ingress device on the output path, and with the ingress device on the input path." | agrees | Ze's encapsulation names no table, so this is its lookup. On Ze's kernel only the output path is used, and the rules end in the main table, where Ze resolved the SID, unless one matches the encapsulated packet. The limit exists today and is stated ("Known Limitations") |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "Linux v7.3 keeps the route it found for an encapsulated SRv6 packet in the encapsulation, per CPU, and gives it to later packets without comparing their marks." | agrees | One marked packet can therefore choose the route of later ones. It is part of the same stated limit |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "Linux v7.3 looks an encapsulated SRv6 packet up in one table alone, with no routing rule, when its encapsulation names that table (`SEG6_IPTUNNEL_TABLE`). It drops the packet when the table does not exist, and refuses an encapsulation that names table 0 with EINVAL." | agrees | Ze names no table here. The attribute is what a later phase can use to lift the limit |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "Linux v6.6, v6.18, v7.0, v7.1 and v7.2 define no table attribute in an SRv6 encapsulation, and v7.2 accepts an encapsulation with an attribute it does not know and ignores that attribute." | agrees | A reason not to name the table here: such a kernel gives no error, so Ze would owe the operator a check of its own |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "The Go netlink library v1.3.1 writes no table attribute in an SRv6 encapsulation (`SEG6Encap`), and a route or an equal-cost member takes any value that implements its `Encap` interface." | agrees | The library writes all that Ze's encapsulation holds, the SID |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "The Go netlink library v1.3.1 reads only the segment header of an SRv6 encapsulation it lists, reports no error for any other attribute, and shows no SRv6 encapsulation of an equal-cost member." | agrees | Ze writes the segment header alone, so a route it lists and sends back is the route it wrote. No path of `fib-kernel` reads a member's encapsulation: the sweep and the recovery read the prefix, table, priority and the number of live next hops |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "Linux v7.3 answers ESRCH to the delete of an IPv4 route with one next hop when the request names a gateway or a device and an SRv6 encapsulation that differs from the route's, in its segment header or in the table it names. It does not compare the encapsulations of equal-cost members." | agrees | The delete of a superseded priority names the encapsulation Ze wrote, so it matches (AC-26). It would stop matching if Ze named a table the library does not read back |
| `docs/architecture/fib/fib-depth-4-srv6.md` | Facts | `internal/plugins/fib/kernel` | "Linux v7.3 never compares an encapsulation when it deletes an IPv6 route: it matches the prefix, the table, and the metric, protocol, device and gateway the request names." | agrees | The same delete works for an IPv6 route, whose request names its metric and Ze's protocol (AC-26) |
| `standards/rfc/full/rfc9252.txt` | 5.  BGP-Based L3 Service over SRv6 | `internal/component/sysrib` | "If the SRv6 SID is reachable via more than one forwarding table, local policy is used to determine which table to use." | agrees | Ze's local policy is the main table, for a route of any table. The BGP check, the system RIB and VPP's policy all use it. Linux reaches it through its routing rules, with the limit "Known Limitations" states |
| `standards/rfc/short/rfc9252.md` | Compliance Checklist | `internal/component/sysrib` | "[RFC9252-5-2] [MUST] Therefore, the ingress PE MUST perform a resolvability check for the SRv6 Service SID before considering the received prefix for the BGP best path computation. (S5)" | agrees | The BGP check asks the main table and is unchanged. The system RIB's second check asks the main table too, for a route of any table, so the two cannot disagree on the table |
| `docs/features/srv6.md` | Limitations | `internal/component/sysrib` | "the system RIB looks up every Service SID in the main table, for a route of any table" | agrees | The table is chosen here: a Service SID is resolved in the main table (AC-23). The page then states the limit of the Linux lookup, as "Known Limitations" does |
| `docs/guide/vpp.md` | SRv6 service routes | `internal/plugins/fib/vpp` | "`fib.vpp.table-id` selects the policy and outer IPv6 lookup table, for a route of any table." | agrees | The same rule as in `fib-depth-4-srv6.md` (AC-22) |
| `docs/architecture/core-design.md` | FIB VPP | `internal/plugins/fib/vpp` | "`processEvent` maps the route table of each change to a VPP table once, with `vppChangeOf`." | agrees | `254` goes to the configured VPP table, an instance table to the VPP table of the same number (AC-9) |
| `docs/architecture/testing/interop.md` | Real VPP SRv6 service-route proof | `internal/plugins/fib/vpp` | "for the same prefix in the main table (254) and in tenant tables 1001 and 1002." | agrees | `fib-vpp` refuses a table outside `254` and `1000..1999`, so the probe uses these three. It runs with `fib vpp table-id 7`, and every policy must look its outer packet up in table 7 (AC-22) |
| `docs/architecture/mpls/mpls-kernel.md` | Label entries on VPP | `internal/plugins/fib/vpp` | "Every label path is sent with `sw_if_index` ~0 (no interface)" | agrees | Such a path makes VPP look its gateway up in the table it names, so a swap or a pop toward a gateway now names the VPP table of main. The page gains that sentence |
| `docs/architecture/mpls/mpls-kernel.md` | Operator surface | `internal/component/mpls` | "The rows otherwise have the same shape on both data planes." | agrees | A `push` row has `table-id` on both, and the kernel reader lists every route table, as the VPP one does (AC-30) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/core/rib/locrib` | "publishes a snapshot and then calls `TableSet.Reselect` on the process-wide set, which re-judges the store of every route table." | agrees | A new import policy, like a new distance, reaches every table (AC-20) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` | "A route of another table gets no LDP label, and neither does a path whose next hop is looked up in another table" | agrees | LDP runs in the default instance only (AC-21) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/sysrib` | "Member Service SIDs participate in next-hop dependency tracking." | agrees | They are tracked in the main table's resolver, so a change there re-evaluates a route of any table (AC-23) |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `internal/core/rib/ribrows` | "A key the path holds no value for is JSON `null`." | agrees | A null `table` is a table with no name, or no table at all. `attributes.table-id` tells the two apart: it is present in the first case and absent in the second (AC-18) |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | Facts | `internal/plugins/fib/vpp` | "GoVPP's binding of VPP's FIB path carries a table id (`FibPath.TableID`, wire name `table_id`)." | agrees | The next-hop table of a path is written there |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | Facts | `internal/plugins/fib/vpp` | "VPP looks a path's next hop up in the IP table the path's `table_id` names only when the path names no interface (`sw_if_index` is all ones), and it refuses a table it does not hold. A path that names an interface leaves by that interface, and VPP does not consult its `table_id`." | agrees | A path that names a gateway and no device always carries the VPP table of that gateway; a path that names a device carries the device, which decides the forwarding alone |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/sysrib` | "[RFC4271-9.1.2.1-1] [MUST] Notice that even though BGP routes do not have to be installed in the Routing Table with the immediate next-hop(s), implementations MUST take care that, before any packets are forwarded along a BGP route, its associated NEXT_HOP address is resolved to the immediate (directly connected) next-hop address, and that this address (or multiple addresses) is finally used for actual packet forwarding. (§9.1.2)" | agrees | The system RIB still resolves every gateway to its directly connected next hop before it publishes, now inside the route's table or the table its next hop names; the tagged test `rfc4271_nexthop_resolution_test.go` keeps passing for the main table and is not changed |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel` | "Table-0 MPLS ingress pushes flow through" | agrees | The label channel and its `TableID` are untouched; ingress pushes keep flowing through the main table's Loc-RIB |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/vpp` | "Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added" | agrees | `fib kernel` beside `fib vpp` keeps working: both writers read the same table-addressed event |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/vpp` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/vpp` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No firewall behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/vpp` | "Every data-plane selector names the plane it programs" | agrees | No selector or plane name changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP export behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No BGP export behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "are BGP engine steps compiled into" | agrees | No BGP export behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "use standard last-write-wins folding while the auto-appended trailing" | agrees | No BGP export behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Explicit next-hop addresses in" | agrees | No BGP policy behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | No BGP export behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "is published through one queryable implied-filter seam" | agrees | No filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Ze always starts. The configuration of one service never makes" | agrees | No start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "is superseded for the start: ze starts, that feature stays off" | agrees | No start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "hold for the additional services only. The essential services" | agrees | The RIB and the FIB keep holding the boot; no service block is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Each plugin registers its own implied entry in" | agrees | No plugin failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "ze keeps only the management plane running" | agrees | No plugin failure handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Keep existing plugin failure handling. This supersedes both plugin proposals" | agrees | A refused route batch keeps today's handling: the sink closes its connection |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "reaches the peers without the reactor lock" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "choose their peers under the lock, release it, and then write" | agrees | The reactor is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP peer handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall schema changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Ze provides the built-in" | agrees | No authorization changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "A BGP prefix-list entry may name an address group" | agrees | No policy changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | No BGP session handling changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "left out because its configuration was refused, and refusing to start is not the answer either" | agrees | No start behaviour changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | No start behaviour changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc` | "Every engine operation names the message it carries or" | agrees | No operation is added; the existing declarations stand |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/sysrib` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Forwarding events are delivered as before; nothing is dropped or coalesced |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "a plugin that only an optional dependency edge loads" | agrees | No load or boot handling changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc` | "mints one internal, non-wire boolean grant" | agrees | No grant is added to the wire |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/server` | "starts each declared external program in query mode, never its run loop" | agrees | No declaration or offline validation changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start or apply order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Start eligible routing protocols in ascending order of configured" | agrees | No start or apply order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Start configured SSH without waiting for VPP firewall programming" | agrees | No start or apply order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Stagger eligible routing protocol starts by one second" | agrees | No start or apply order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | No start or apply order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Order BGP in the routing configuration apply sequence by" | agrees | No start or apply order changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | The takeover keeps working: a protected route is found by table and prefix, and the rewrite stays in its own table |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "Fast-reroute metrics are split by layer" | agrees | No fast-reroute metric changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/core/rib/locrib` | "The RIB owes no order between different prefixes it sends together" | agrees | BGP output is untouched |
| `docs/architecture/route-selection.md` | Design decisions | `internal/core/rib/locrib` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a" | agrees | BGP next-hop resolution stays in the main table until Phase 4 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze refuses to run VPP unmanaged" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "through a systemd unit, or by starting the binary directly" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "and Ze reconnects and can read the state it configured" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "One timer: the alive test" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "has exactly two forms. (1) Inside the single timer" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Two limits. The alive test and the loss declaration use the same time" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Form (1) adopts on the presence of data" | agrees | The replay and sweep that reconcile in the background keep working, per table and prefix |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "The VPP loss itself triggers no withdrawal" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit" | agrees | No VPP supervision changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "no installation of Ze is without it" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze starts only its own VPP, the one installed with Ze" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Every Ze patch is ported to VPP version 26" | agrees | No VPP patch is added |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Every appliance image carries Ze's VPP, test images included" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "nFPM stays the tool that assembles the package" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | This spec is post-release, and its VPP half holds no release work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "The pipe wins: a command path names the subject and stops" | agrees | The table is selected by a `limit` pipe key, never by a subcommand |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | `show rib` keeps its providers and data format |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "reserve storage for its restart marker before it is needed" | agrees | No restart handling changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "are retired into" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "interface/IP migration are declarative through configuration editing" | agrees | No interface command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "they change the machine's state directly, in place of the Unix commands" | agrees | No interface command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Each operational subject owns one rich, logically nested data tree" | agrees | `show rib` stays one subject; no per-table subcommand is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Generic row filtering and shaping follow a simpler Nushell-inspired set" | agrees | A table is narrowed with one more `limit` key, `table-id`, beside `table` |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "switches to transposed layout (items across the top, fields down the left)" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "Identity-keyed maps no longer exist in" | agrees | Rows stay lists; no keyed map is added |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP row changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Uniform route payload shape and pipe lookup" | agrees | The fourteen core keys stay, with their meanings; `table` is null for a table with no name, as any core key with no value. The number is an attribute, where static already puts it |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "declares one default selector: one of its" | agrees | `show rib` keeps its default selector |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "Ze runs that view: the dispatcher rewrites the line into the pipe form" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "A word left over after a command's declared grammar" | agrees | No command grammar changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "the type of the key's value, and has its default key" | agrees | `table` keeps its declared type, a table's name. `table-id` declares its own type, the number of a table that exists, which judges its value |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "the address-family registry lookup with no shorthand expansion" | agrees | No family key changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No former spelling is recognised |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "It is a warning and never a refusal: the configuration keeps the name" | agrees | No configured name handling changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "is an IP form and only an IP form, as on other routers" | agrees | The default selector of `show rib` is untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "is pre-processing: it narrows the command's own data, in the daemon or the plugin" | agrees | The `table-id` key narrows before the answer, in the system RIB or in the protocol that answers |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "The BGP peers are their own subject" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "answers the peer rows themselves, a list, not the overview record" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "an administratively disabled peer reads" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "A transition row of" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The new keys are `table-id`, `next-hop-table-id` and `other-tables-total`, lowercase and hyphenated |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "you index them by peer name not peer peer" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "we also want to be able to filter per the destination ip" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "selects peers in remote AS 65001" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "selects a configured name only. A remote address, list or address pattern belongs to" | agrees | No BGP command changes |
| `docs/architecture/api/commands.md` | Design decisions | `pkg/plugin/rpc` | "A named commit holds announcements through its own action" | agrees | No BGP announcement or commit command changes. A held announcement is a BGP UPDATE and names no route table |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/sysrib` | "completes its value from that declaration" | agrees | The `table-id` key completes from its declared type, whose enumeration reads the tables its check reads; the completer holds no list |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The token-position rule for operational commands stays unchanged" | agrees | No command path changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | No configuration path changes |
| `docs/architecture/address-group-owner.md` | Design decisions | `pkg/plugin/rpc` | "a list fed by DNS names becomes a member source of" | agrees | No address group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | `pkg/plugin/rpc` | "Move the bounded change log for sourced address groups" | agrees | No address group changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "it keeps the line intact and places an inline" | agrees | No implied display changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "replaces the destinations its messages have by registration; it never adds to them" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "limits who may address a participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "A send and a receive allow-list of message names" | agrees | No message name is added: the same events and operations carry the table |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "compile into one filter per participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "The bus does not arbitrate between participants" | agrees | No bus arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "One display shows every registered default beside what the operator wrote" | agrees | No implied display changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "Keep allowing plaintext gNMI on loopback" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No distribution switch is added |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "goes to a destination peer on the direct rail, outside the RIB's election" | agrees | No BGP rail changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "The dissemination role graph is compiled once per input generation" | agrees | No dissemination changes |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "commits its recorded changes (delta against its starting configuration)" | agrees | No config session changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "The short form at the edge of the tree is a screen display only" | agrees | No config printing changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printing changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A validation hint whose line is the line that opens a context" | agrees | No editor changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "refuses a config name the folder's store holds as a stored config" | agrees | No editor changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "The password of a configured peer is always bound to the peer's own address" | agrees | No BGP configuration changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A BGP configuration where the address of a single peer is inside the" | agrees | No BGP configuration changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/fib/vpp` | "we should use/store the hash of the yang we pre-compiled" | agrees | The changed YANG is regenerated through the existing cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/fib/vpp` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is tracked |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The settings a client gives feature X" | agrees | No client setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | No BFD schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Standardize all BFD clients on the BGP form" | agrees | No BFD schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The adoption offer is by identity (account and origin)" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Adopting requires the" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The config editor's session verbs are verb first" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "is Ze's one named list of addresses and prefixes" | agrees | No address list is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "may stand alone in any address list and means nobody" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A deny, drop or reject rule whose own address list is the literal" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "is superseded where it refuses a blocking rule naming a group that holds" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Every named definition a config references by" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "An address group names each source of its members by the form of its entries" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A list may name a defined empty group alongside other members" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Alternate names for these lists or their literal entries" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A nonempty group with no address of the table" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The longest matching prefix wins across service" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Equal-length matches on both service lists deny access" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | No commit handling changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Protect the entire" | agrees | No start pruning changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | No IPsec changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "An address group has at most one membership source among" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "accepts HTTP and HTTPS without a scheme warning" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Use the group-level" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Empty or unavailable source data must never yield a universal match" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The 2026-12-12 row above is narrowed under the Linux" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "so BGP prefix-lists and service ACLs never encounter pairs" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The two 2026-12-18 rows above are superseded where they add" | agrees | No policy group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/fib/vpp` | "When the same YANG structure or type is needed in two places" | agrees | The table leaves of the two RPC schemas share one imported typedef for a route table number. It carries no range: the Go check holds the one source of the valid tables |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "for the fixed MSS in firewall and policy routing rules" | agrees | No such leaf is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Every service that contacts a configured server states the source address of its packets" | agrees | No service that contacts a server is added or changed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The source address of the row above is set on each server, not once for the service" | agrees | No source address setting changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Ze has no built-in server. It contacts no outside service" | agrees | No outside service is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | No IPsec changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Completion lists the well-known public DNS servers (Google, Cloudflare and others)" | agrees | No DNS completion changes. The one completion this phase adds lists route table numbers |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "On a service that binds its own listeners" | agrees | No listener changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "root protection row above stands with the earlier-configuration start path" | agrees | No start pruning changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "answers a route refresh the way ExaBGP does" | agrees | No ExaBGP behaviour changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No ExaBGP behaviour changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP behaviour changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Those routes never reach the Loc-RIB, so they name no table |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "ExaBGP wrapper endpoints request" | agrees | No event format changes for the wrapper |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "Login form + session cookie (matching the web UI)" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | `show rib` keeps its authorization |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "is sent to the login page and returned to the page it asked for after login" | agrees | No web changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No authentication changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No looking-glass changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The web and looking glass use the shared" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "A certificate that cannot be presented never stops ze from starting" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No listener changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/server` | "installs it on the running listener at that reload" | agrees | No fleet changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/server` | "Allow first provisioning and later edits from the device" | agrees | No fleet changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/plugin/server` | "For a declared device that has never connected" | agrees | No fleet changes |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/plugin/server` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No BGP role changes |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/plugin/server` | "Ze itself never reads or uses" | agrees | No resolver changes |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/plugin/server` | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | No resolver changes |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/plugin/server` | "Local CLI DNS configuration lives in the standard" | agrees | No DNS configuration changes |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "claims every discovered device by default, including the ones another program owns" | agrees | No interface changes |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "takes only an explicit answer:" | agrees | No interface changes |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "interface/IP migration are declarative through configuration editing" | agrees | No interface command is added |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/plugin/server` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No BGP refusal accounting changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/plugin/server` | "A peer filtered by IRR does not start until its list is downloaded" | agrees | No BGP session start and no IRR filter changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/plugin/server` | "Lists refresh at the configured interval" | agrees | No IRR list and no refresh changes |
| `docs/architecture/mcp/overview.md` | Design decisions | `internal/component/plugin/server` | "MCP gives no access to a caller that did not log in" | agrees | No MCP listener and no login changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/plugin/server` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | No login method changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | No API listener and no login changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `pkg/plugin/rpc` | "Static policy groups hold values without per-entry expiry" | agrees | No firewall table changes; a firewall table is not a route table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `pkg/plugin/rpc` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No firewall table changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `pkg/plugin/rpc` | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No firewall table changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `pkg/plugin/rpc` | "The 2026-12-13 cross-table row above is narrowed" | agrees | No firewall table changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `pkg/plugin/rpc` | "Preserve learned" | agrees | No firewall table changes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/plugin/server` | "runs inside the daemon only, for now" | agrees | No IKE changes; the source-guard tables `3000..3999` stay outside the valid route tables |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/plugins/fib/vpp` | "is a dependent gate of" | agrees | No gate changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/plugins/fib/vpp` | "Every shipped optional feature is default-on and compile-out-able" | agrees | `fib-vpp` stays behind `ze_vpp`; always-on code reaches it only through the event |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | No Graceful Restart configuration changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Preserve LLGR_STALE on every further advertisement of a route" | agrees | No BGP advertisement changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib` | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | No BGP advertisement changes |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No UPDATE building changes |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugins/rib` | "is a same-session write that carries the stored sent receipt and no replay marker" | agrees | No BGP replay changes: the plugin gains one key of a `show` query |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An in-process producer writes a path into the Loc-RIB it holds. Every producer of today holds `locrib.Default()`, the main table's.
- A forked producer, or any third-party plugin, sends `route-install` and `route-remove` batches whose entries carry `table-id`.
- A test plugin is the only producer that names a table other than `254` in this phase.

### Transformation Path
1. **Admission.** The engine validates a whole batch before it writes anything: each entry names a table, the table is `254` or inside `1000..1999`, and a `next-hop-table-id`, when present, passes the same test. One refusal refuses the batch.
2. **Selection.** The entry is written to the Loc-RIB of its table. The import gate, the distance and best-path selection run there, among the paths of that table only. The change that follows names the table. A new `rib distance` or import policy re-judges the stored paths of every table, not of the main one alone.
3. **Forwarding evaluation.** The system RIB keys its state by table, family and prefix and holds one resolver per table, each over that table's reader. It resolves the winner's gateway with the resolver of the table the path's next-hop table names, or of the route's own table when it names none; a recursive chain stays inside the table it started in. Dependencies are tracked per table, so a cover that changes in one table re-evaluates only the routes that resolved through it. An SRv6 Service SID, the route's own or an equal-cost member's, is always resolved in the main table, for a route of any table, and a next-hop table does not change that: it names the table of the gateway. RFC 9252 Section 5 leaves the choice to local policy, and main is the table BGP's own check of the SID asks. VPP looks the encapsulated packet up there too, in the table `fib vpp table-id` names. On Linux the routing rules look it up: they end in table `254`, unless a rule matches the encapsulated packet ("Known Limitations"). An LDP label binding decorates main-table routes only: LDP runs in the default instance (the umbrella refuses it in any other), and the same prefix and next hop in another table are another route.
4. **Publication.** The system RIB orders a publication so that a cover precedes its dependents, judging a cover only against entries of the table the dependent resolves in. Each entry carries `table-id`, always, and `next-hop-table-id` when the next hop was resolved in another table. Withdrawals carry the table of the route they withdraw.
5. **Forked placement.** The daemon sends selected entries with their table over route-view, the forked system RIB keeps its projection per table and resolves in it, and its published output carries the table. The daemon validates the table of each published entry and keeps its ledger per table and prefix.
6. **Programming.** Each FIB writer looks its state up by table and prefix. `fib-kernel` writes the route into the kernel table of that number with the resolved gateway and device. A changed distance installs the new priority in that table and retires the old one there, as today, and a withdrawal deletes by prefix and table. An SRv6 route goes the same way, with the encapsulation Ze writes today. In a table of `1000..1999` this holds on a kernel that answers that it has patch 0014: on any other, the route stays pending (AC-23 of `spec-vrf-3-linux-instances.md`). `fib-vpp` writes the route into the VPP table the number maps to. VPP reads a path's table only when the path names no interface, so a path that names a device carries the device and no table, and a path that names a gateway and no device always carries the VPP table that gateway is looked up in: the mapped next-hop table when the entry names one, the route's own mapped table otherwise. The same rule holds for each equal-cost member and for a labeled route. A label swap or pop toward a gateway carries the main table's VPP table, because label entries belong to the default instance; an egress pop already does. A discard route has no gateway and its path carries no table. VPP refuses such a route when it does not hold the table, and the writer reports that as any refused install. The number is mapped once, when the change enters `fib-vpp`: `254` to the VPP table `fib vpp table-id` names, `1000..1999` to the same number, and any other number is refused. Everything the writer keeps afterwards holds VPP table numbers, where 0 is a real table. An SRv6 route takes the same mapped table for its steering. Its policy keeps the VPP table of main for the binding SID and for the outer lookup, so two tables that use one SID share one policy. VPP does not check that the table of a steering request exists, so the writer asks VPP for its tables first and reports a missing one as a refused install. An ordinary route kept beside steering, labeled or not, is installed, restored and removed in its own table. Each steering and fallback record also keeps the number of the route table it belongs to, so a record of main in a VPP table other than the current one is a former main table's, whatever its number. A record with no such number was written before this phase, when only main-table routes were steered (A-1), so it belongs to main. A policy is bound to the VPP table that was main when it was made. After a change of `fib vpp table-id`, a restored steering of an instance table therefore keeps its old policy, and its packets are looked up in the former main table, until its route is announced again. The announcement steers the prefix into a policy of the new main table without removing the steering first, and the old policy goes with its last reference. When an instance route takes the same prefix and VPP table, the record becomes that route's. `fib-dummy` records the route, and reads a SID only as a sign that the route has a target; `fib-p4` programs no SRv6. Neither has an SRv6 table to choose. `fib-p4` refuses a table other than main.
7. **Display.** `show rib` reads the table asked, main when the line names none. The system RIB asks the daemon for that table's candidates, in both placements, and the daemon answers with them how many tables other than that one hold a route. No other key changes that number. A protocol's own answer (`show rib static`, `show rib bgp`) carries no such counter: static already lists every table it writes, and the others hold main-table routes only.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin ↔ Engine | `route-install`, `route-remove` JSON and native adapters, one evaluator | No |
| Daemon ↔ forked system RIB | route-view read, candidates and publish, with the table in each record | No |
| System RIB ↔ FIB writers | `(system-rib, best-change)` with `table-id` on every entry | No |
| FIB writer ↔ data plane | netlink route table, VPP `ip_route_add_del_v2` table and path table | No |

### Changed-Wire Census

The census was taken before phase 3. Its "Source evidence" column, and the word "today", describe the senders and readers as they were then. The code of the phases its rows name has landed ("Progress").

**Search evidence:** searched `internal`, `pkg`, `cmd`, `test`, `deploy` and `docs` for `RouteInstallEntry{`, `RouteRemoveEntry{`, `RouteMetricsInput{`, `RouteInstallInput{`, `RouteRemoveInput{`, `route-install`, `route-remove`, `route-view`, `BestChangeBatch`, `EventBestChange` and `TableID`, over Go, YANG, `.ci`, shell, Python and Jinja files. Positive controls: the sink (`routeinstall/sink.go`) for the writer side and `parseRouteInstall` for the reader side were both found by the first term. No shell, Python or Jinja file builds or reads any of these records; the `.ci` files that match drive Go fixtures and assert on command output.

**Every sender of what becomes stricter:** a route entry, a published forwarding entry and a route-view entry must name a table, the kernel importer takes main-table events alone, and `fib vpp table-id` refuses the instance range. A second search looked for what sends each, product code or not, over the same directories, the examples, the SDK and every test. Its terms were `BestChangeEntry{`, `incomingChange{`, `BestChange.Emit`, `EmitEvent(`, `RouteViewEntry{`, `routewatch.RouteEvent{`, `fakefib emit` and `table-id`. The rows below hold every sender found and the phase that converts it. No lab, example or SDK helper sends one on its own, and the one interop sender is the helper listed. No configuration in the repository sets `fib vpp table-id` inside `1000..1999`: `test/parse/fib-vpp-config-valid.ci`, `docs/guide/vpp.md` and the tests of `fib-vpp` write `0` or `7`.

**Entries written as JSON text:** those terms find Go literals and calls, not an entry inside a string. A third search, over the same directories, looked for an object that holds `"prefix"` with `"action"` or `"afi"`, with quotes escaped or not, and for `"changes": [`. The positive control, `parseBatch` in `apply_test.go` of `fib/vpp`, was found. Four test files hold such an entry with no table: `apply_test.go` and `verify_test.go` of `fib/vpp`, and `route_view_output_size_test.go` and `route_view_runtime_reset_proof_test.go` of `internal/component/sysrib`. Their rows below name them. No product code, `.ci` file, example or deployment file holds one.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `route-install`, `route-remove` | writer | `internal/core/rib/routeinstall/sink.go` (`InsertForward`, `Remove`) | Only non-test Go site that builds the entries for the five installers | Change: stamps the sink's table on every entry |
| `route-install`, `route-remove` | writer | `internal/test/fixture/` (twenty-six files), `internal/le/interoplab/bgp/helper_aigp_source_cost.go`, and the dispatch tests (`internal/component/plugin/server/dispatch_route*_test.go`, four files) | `rpc.RouteInstallEntry{` and `rpc.RouteRemoveEntry{` literals, counted with `grep -rl` | Change: every literal names `254`, by a codemod, in the commit that adds the refusal (phase 6) |
| `route-install`, `route-remove` | writer | `pkg/plugin/sdk/sdk_engine.go` (`RouteInstall`, `RouteRemove`) | Passes the caller's entries through | Preserve: signatures unchanged, the entry type carries the field |
| `route-install`, `route-remove` | writer | third-party plugins outside the repository | `pkg/` is public | Change on purpose: an entry with no table is refused with the fix; documented in the plugin development pages |
| `route-install`, `route-remove` | reader | `internal/component/plugin/server/dispatch_route.go` (`parseRouteInstall`, `applyRouteRemove`) | The one evaluator both adapters call | Change: validates and applies the table |
| `route-install`, `route-remove` | reader | `internal/core/ipc/yang/ze-plugin-engine.yang` | The RPC schema | Change: gains the `table-id` and `next-hop-table-id` leaves |
| `route-metrics` prospective entries | writer | `internal/component/bgp/plugins/rib/rib_next_hop.go` (through the SDK), fixtures | Reuses the install entry type | Change: names `254`; reader refuses another table until Phase 4 (C-2) |
| `route-metrics` prospective entries | reader | `internal/component/plugin/server/dispatch_route_metrics.go` | Calls `parseRouteInstall` | Change: accepts the main table only |
| route-view entries and candidate selector | writer | `internal/component/sysrib/route_view_feed.go`, `route_view_path.go` (daemon side) | Build `RouteViewEntry` pages | Change: each entry carries its table, and the candidates answer carries the count of other tables that hold a route |
| route-view entries and candidate selector | reader | `internal/component/sysrib/route_view_worker.go`, `projection.go`; `pkg/plugin/rpc/route_view_codec.go`, `route_view_input_codec.go` | The forked consumer and the hand-written codecs | Change: the projection and both codecs carry the table |
| route-view publish | writer | `internal/component/sysrib/route_view_worker_output.go` (`publish`) | Both placements publish through it | Change: entries carry their table |
| route-view publish | reader | `internal/component/sysrib/route_view_output.go` (`routeViewValidateOutput`), `internal/component/sysrib/yang/ze-sysrib-api.yang` | Validation and schema | Change: accepts `254` and `1000..1999`, refuses any other, zero included |
| route-view entries and candidate selector | writer | Tests of `internal/component/sysrib`, `pkg/plugin/rpc` and `pkg/plugin/sdk` | Literals of the record, which has no table field today, and one entry as JSON text, in the `entries` case of `route_view_runtime_reset_proof_test.go` | Change, in phase 5: each names `254`, so that phase 8 refuses none but in the tests of the refusal. The JSON text too, so that its page is still refused because it holds an entry. `TestRouteViewReplyDecodeIsAtomic` in `pkg/plugin/rpc` keeps its entry, which is malformed on purpose |
| route-view publish | writer | Tests of `internal/component/sysrib` | Batches of `BestChangeEntry` literals, and two seeds of `FuzzRouteViewOutputBatchDecoder` as JSON text (`route_view_output_size_test.go`). The tests in `pkg` publish no entry | Change, in phase 5: the same, the seeds included, and a test of a refused table keeps its number |
| `(system-rib, best-change)` | writer | `internal/component/sysrib/fibimport.go` (`fibChange`), `route_view_output.go` (`publish`, `withdraw`) | The only emitters in product code | Change: `table-id` on every entry, `next-hop-table-id` when set |
| `(system-rib, best-change)` | reader | `internal/plugins/fib/kernel`, `fib/vpp`, `fib/dummy`, `fib/p4`; external FIB plugins | Subscribers of the event | Change: read the table; an entry with none is refused once the system RIB stamps every entry |
| `(system-rib, best-change)` | reader | `internal/test/fixture/sysrib_forwarding_capture_fixture.go` (`await`), for the ECMP, non-winner ECMP, recursive and slow-reader daemon fixtures | Compares a whole entry with the wanted one | Change, in phase 5: each wanted entry names `254`, or the stamping turns them red |
| `(system-rib, best-change)` | writer | `internal/test/plugins/fakefib` (`runEmit`), its YANG and `fakefib_test.go`; the lines sent by `sender_grammar_test.go` in `internal/test/plugins/all`, and by the fixtures `plugin_fixture_06_fib.go` and `plugin_fixture_07_fib.go` for `fib-blackhole.ci`, `fib-mpls-kernel.ci`, `fib-srv6-kernel.ci` and `fib-table.ci` | Emits what the line says: no table on a withdrawal, nor on an `add` without `tableid` | Change, in phase 3: both actions require `tableid`, the one attribute a withdrawal takes, and a line without it is refused. The lines name `254`, and `1001` where one names `100` |
| `(system-rib, best-change)` | writer | `internal/le/test/deployment/vpp_srv6_managed_probe_integration_linux_test.go`, and the oracle test beside it | A test plugin emits entries for one prefix in tables 10 and 20 | Change, in phase 4: tables `1001` and `1002`, and `254` for main; the assertions stay |
| `(system-rib, best-change)` | writer | Tests that hand entries straight to a writer: `internal/plugins/fib/kernel` (thirty-three files) | `BestChangeEntry{` and `incomingChange{` literals, most with no table | Change, in phase 3: each names `254`. One that names a number, such as `100`, may keep it: `fib-kernel` skips an entry with no table and judges no number, because the daemon did before it published |
| `(system-rib, best-change)` | writer | The same in `fib/vpp` (ten files), `fib/dummy` (three) and `fib/p4` (one) | The same literals, in nine files of `fib/vpp`. One of the nine, `apply_test.go`, and the tenth, `verify_test.go`, hand entries as JSON text, through `parseBatch` or directly. `TestHoldKeysByTable` of `fib-dummy` uses tables 0 and 100 | Change, in phase 4: each names `254`, JSON text included, or an instance table where it names 10, 20, 42 or 99, which `fib-vpp` then refuses. `TestProcessEventEmptyPrefix` in `verify_test.go` names `254` too, or its entry is skipped for the missing table and the test proves nothing about the empty prefix. `TestHoldKeysByTable` uses `254` and `1001` |
| kernel route events of `internal/core/routewatch` | writer | `routewatch_linux.go`; `internal/plugins/kernel/kernel_test.go` | The first names the kernel's table. The `RouteEvent{` literals of the second name none | Change, in phase 7: the test's literals name `254`, or the importer ignores them and a test that expects no event proves nothing |
| kernel route events of `internal/core/routewatch` | reader | `internal/plugins/kernel/kernel.go` (`handleRouteEvent`) | Never reads the table | Change, in phase 7: ignores an event outside `254`. The importer then leaves the shared watcher for `MainTable` of the same package, which delivers main-table routes alone (AC-31 to AC-37) |
| kernel route events of `internal/core/routewatch` | reader | `internal/plugins/fib/kernel/monitor.go` (`handleExternalChange`) | Compares the event's table with the owned route's, and reads that route's `0` as `254` | Change, in phase 3: finds the owned route by table and prefix (AC-27). Nothing breaks: the kernel's table is on every event, and the events of its tests name one |
| kernel route events of `internal/core/routewatch` | reader | `internal/plugins/iface/ra/wan_defaults.go` (`isDefaultIn`, `defaultsFollower`). At the census the reader was in `advertiser.go` and `sender_linux.go` | Kept an IPv6 default route of table `254` alone, from one listing and then the events of the shared watcher | Change, in phase 9: the reader is replaced. The sender follows the main table through `MainTable` and takes the routes from reads alone (AC-39). It still ignores every other table |
| `show rib nexthop` answer | writer | `internal/component/sysrib/show_rib_children.go` (`showRIBNexthop`) | The one producer, in both placements | Change, in phase 5: `table-id` on a row, and a dependent as a record |
| `show rib nexthop` answer | reader | `internal/le/interoplab/bgp/check_fib_depth.go` (`requireZeNextHopResolved`) and its test; `show_rib_children_test.go` | Decode `dependents` as a list of prefixes | Change, in phase 5: read the record's prefix |
| `show rib nexthop` answer | reader | `plugin_fixture_06_fib.go` (`fixture06NextHopEntry`), `show-rib-children.ci`, `show-rib-sysrib-forked.ci` | Read other keys, or find a prefix in the text | Preserve |
| `(kernel, route-change)` | writer | `internal/plugins/kernel/kernel.go` (`emit`) | Batch has no table field | Preserve the format. Change what is emitted: nothing for other tables, one announcement per prefix (AC-34), and an answer to a replay request, with its token in the existing `ReplayID` field (AC-32) |
| `(kernel, route-change)` | reader | redistribution consumers of `kernelevents.RouteChange` | Read the batch as today | Preserve: unchanged |
| `(mpls-fib, entry)` | writer | label sources through `internal/core/mplsfib` | `Entry.TableID` in a mark namespace | Preserve: untouched |
| `(mpls-fib, entry)` | reader | `fib-kernel`, `fib-vpp` label handlers | Read `Entry.TableID` as a private context | Preserve: untouched |
| `(fib, external-change)` | writer | `internal/plugins/fib/kernel/monitor.go` (`handleExternalChange`, `publishExternalChange`) | `gopls references` on `externalChangeEvent`: built and emitted in this file alone | Change: gains `table-id`, always present, `254` for main |
| `(fib, external-change)` | reader | None in the tree; a plugin outside it that subscribes by the event's name | `EventExternalChange` and `external-change` searched in `internal`, `pkg`, `cmd` and `test`: no Go or `.ci` file subscribes | Change on purpose: one more key, on the page a plugin author reads (`docs/guide/plugins.md`) |
| drift check answer | writer | `internal/plugins/fib/kernel/drift.go` (`checkDrift`) | Builds `rpc.DriftFinding` | Preserve: same fields; the text of `subject` names a table outside main |
| drift check answer | reader | `internal/component/plugin/server/drift.go`, `internal/core/drift`, `internal/component/cmd/show/drift.go` | Copy a finding, count the findings, print them | Preserve: none reads a prefix out of `subject` |

### State Keyed by Table

One rule covers this table. **Wherever a route is kept, compared, retried, counted or named, it is identified by its table and its prefix.** An answer row or an event always carries the number, in `table-id` (in `table` for `show fib dummy`, which has that key today). A text, such as a report's subject, a `first-failure` value, a drift finding's subject or a log line, names a main-table route by its prefix alone, as today, and any other route as `10.0.0.0/8 table 1001`. A report or a log line that has a table field of its own fills that field instead. `fib-vpp` gives VPP numbers in its rows and its logs, as today.

The "State" column describes the code before phase 2, and "Disposition" says what the work makes of it. "Progress" says which phases have landed.

The state was found by reading each package, and with `gopls references` on the shared store's accessor and subscription, the forwarding event's entry and batch, the wire entries, the system RIB's key, and the kernel writer's installed and forwarding routes. The other fields are private to one package and were followed inside it.

| Subsystem | State | Who reads and writes it | Disposition |
|-----------|-------|-------------------------|-------------|
| `fib-kernel` | Maps by prefix: installed and forwarding routes, epochs, retained, stale and superseded tables, labeled routes, backups, pending times, changes waiting for a retry, and the failures of one batch | `fibkernel.go`, `fibkernel_replay.go`, `pending_retry.go`, `route_recovery.go`, `backup_report.go`, `monitor.go`, `drift.go`, `backend.go` | Re-keyed. A change in one table neither replaces nor cancels a retry that waits in another (AC-2, AC-27) |
| `fib-kernel` | Reports and answers that name a route: `fib-sync-failure`, sweep, flush, recovery, drift, `show fib kernel`, external change | The report bus, `show system drift`, the command, the event | Named by table (AC-27, AC-28, AC-29) |
| `fib-kernel` | Reports that only count, such as the missing backups, and the metrics | The report bus, Prometheus | Same form, over every table. No metric has a prefix or a table label |
| `fib-kernel`, `fib-vpp` | Label entries and their owners, by label | The label channel | Unaffected: a label belongs to no route table |
| `fib-vpp` | Installed IP routes, SRv6 routes and refusals, by prefix and VPP table | `fibvpp.go`, `srv6.go`, `srv6_fallback.go`, `doctor_srv6.go` | Key kept; the number is mapped once, on entry (AC-9, AC-22) |
| `fib-vpp` | Labeled routes by prefix, and the label backend, which takes no table | `fibvpp.go`, `srv6.go`, `srv6_fallback.go`, `mpls.go` | Re-keyed, and the backend takes the table (AC-9, AC-24) |
| `fib-vpp` | Every place where table 0 means the configured table, or any table: `hasRichFields`, `addRichRoute`, `delRichRoute`, `routeAddDel`, the plain delete chosen for a table-0 key in `delVPPRoute` and `flushRoutes`, `hasSRv6Route`, `srv6ChangeKey`, `clearSRv6RefusalOnWithdrawLocked`, `routeKey` | `backend.go`, `fibvpp.go`, `srv6.go` | Goes with the one mapping: past it, 0 is VPP table 0 (R-12) |
| `fib-vpp` | Stale routes and their doctor findings | `routesource.go`, `doctor_route.go` | Unaffected: keyed and named by VPP table already |
| `fib-vpp`, `fib-dummy` | Metrics: the routes installed or held, and the installs, updates and removals | `fibvpp.go`, `fibdummy.go`; Prometheus | Same form, over every table: each gauge is the size of a map already keyed by table and prefix, and no metric has a prefix or a table label. The gauge of `fib-vpp` leaves labeled routes out, as today |
| `fib-vpp`, `internal/component/mpls` | Rows of `show fib vpp` and `show mpls forwarding` | The commands | Named by table (AC-9, AC-30) |
| `fib-dummy` | Held routes by table and prefix, and `show fib dummy` | `fibdummy.go`, `show.go` | Key kept; a main row reads `254` in place of `0` (AC-15) |
| `fib-p4` | Installed routes by prefix | `fibp4.go` | Unaffected: it refuses every other table, so a prefix is unique |
| System RIB | `prefixKey`: routes, best, equal-cost memory, installed, publication order, pending and captured keys, `show rib` rows, the output ledger | `sysrib.go`, `fibimport.go`, `forwarding_order.go`, `ldp_binding.go`, `show_rib.go`, `route_view_worker*.go`, `route_view_forwarding.go`, `route_view_output.go` | Re-keyed (AC-1, AC-8, AC-13) |
| System RIB | `overflowKey` of the feed and the selected snapshot; the candidates; the forked projection | `locrib_feed.go`, `route_view*.go`, `projection.go` | Re-keyed (AC-8) |
| System RIB | The resolver's dependents, by prefix | `nhresolver.go`, `sysrib.go`, `fibimport.go`, `show_rib_children.go` | One resolver per table, and a dependent carries its own table, because the main resolver has dependents in other tables (AC-4, AC-23). `show rib nexthop` lists them all and names the table of each (AC-30) |
| System RIB | The size computed for a published entry | `route_view_output_size.go` (`routeViewOutputEntryBytes`) | Counts `next-hop-table-id` too, or a page can pass its bound |
| System RIB | LDP bindings by prefix; metrics | `ldp_binding.go`; Prometheus | Bindings are main only (AC-21). The metrics keep their form, over every table |
| Loc-RIB | The store, its revision and its change stream | Every producer, and the readers in BGP, OSPF, the `policy` doctor check, the system RIB and the route RPCs | One store per table. The system RIB and the route RPCs use the set. The others keep the main store, where their protocol lives until `spec-vrf-4-protocols-and-services.md` |
| Loc-RIB | Shard metrics; import policy metrics | Prometheus | The first gain a `table` label, or two stores would overwrite one depth gauge. The second are process-wide sums by source, and stay |
| Route RPCs | The routes a plugin installed | `dispatch_route.go` | Re-keyed (AC-5) |
| Static | Routes and skipped routes, by its own table and prefix | `internal/plugins/static` | Unaffected: only its main-table routes reach the Loc-RIB |
| OSPF, IS-IS, connected, RSVP-TE | Installed routes by prefix | Each plugin's own code | Unaffected: main table only until `spec-vrf-4-protocols-and-services.md` |
| Policy routes | Routes in tables of their own | `internal/plugins/policyroute` | Unaffected: it uses neither the Loc-RIB nor the forwarding event |
| Redistribution | The routes the kernel importer holds, and the one it announced for each prefix | `internal/plugins/kernel/kernel.go`, `held.go`, `follow.go` | Main only (AC-11). It holds every route of a prefix and announces one, so a prefix names one announcement (AC-34). Other tables: `spec-vrf-6-redistribution.md` |
| Router advertisements | The devices that carry an IPv6 default route, for the Router Lifetime | `internal/plugins/iface/ra/wan_defaults.go` | Main only, by device (AC-39) |

### Integration Points
- `locrib.Default` - keeps its meaning for every producer; the set-level accessor is new beside it.
- `routeinstall.New` - keeps its signature and builds a main-table sink; a second constructor takes a table.
- `networkinstance.DefaultTableID`, `iprule.VRFTables` - the one source of the valid route tables. One Go check reads them for the RPC evaluator, the route-view output validation and the `fib vpp table-id` verify. It lives in `internal/core/networkinstance`, beside `DefaultTableID`, in a package that reads `iprule.VRFTables` today. YANG cannot read a Go value, so its table leaves are a plain `uint32` typedef and hold no copy. That typedef lives in `ze-types` (`internal/component/config/yang/coreyang`), which `ze-plugin-engine.yang` and `ze-sysrib-api.yang` already import. The `network-instance` schema of Phase 1 does hold one (`range "1000..1999"`), with no test beside it: `TestInstanceTableRangeMatchesVRFTables` compares the two.
- `routingtable.GetRegistry` and the Loc-RIB table set - what the `table-id` value kind reads, for its check and for its enumeration.
- `routeViewValidateOutputEntry` - the daemon-side refusal of a forked system RIB's output.
- `opererr` - every refusal a plugin author or operator reads.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | A route in any table takes producer, Loc-RIB, system RIB, event, writer; no writer learns a table from a device |
| No unintended coupling (components stay isolated) | Yes | The table is an integer on existing values; FIB writers still know only the event |
| No duplicated functionality (extends existing, does not recreate) | Yes | The per-table store is today's store; the validity test reads the two existing declarations |
| Zero-copy preserved where applicable (refs, not copies) | Yes | The insert path is unchanged; the change carries one more integer by value |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No command, view, family or operation is added. The one new `limit` key and its value kind register where `show rib`'s other keys do |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The only new names are the keys `table-id`, `next-hop-table-id` and `other-tables-total`; the valid tables derive from `DefaultTableID` and `VRFTables`, completion derives from the value kind, and no list of table numbers is written in Go or in YANG |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No shipped code path emits a best-change entry whose table differs from main today | `routeViewValidateOutputEntry` refuses it; `fibChange` sets none | A live behaviour of the kernel move path would be removed | grep of `TableID:` writers at implementation | confirmed |
| A-2 | The `(bgp-rib, best-change)` readers (BMP, flow export, redistribution) do not read the system RIB event | They import `internal/core/bgp/ribevents` | More readers owe the table | reading each subscriber's event handle | confirmed |
| A-3 | The dispatcher judges a `limit` value in the daemon in both placements, so the `table-id` kind can read the Loc-RIB table set. (The earlier form of this row, that the `table` key can take a number, is false: `checkRoutingTable` takes a configured name) | The comment of `checkRoutingTable`: a configured name is known "in the daemon, where the dispatcher judges the value" | The route-view protocol has to answer the table list too | `test/plugin/show-rib-table-id-forked.ci` | confirmed |
| A-4 | The `.ci` files that mention `route-install` send no raw JSON of their own | They name Go fixtures | Those files are senders and join the codemod | reading each matched file | confirmed |
| A-5 | A Loc-RIB per table costs nothing measurable while only the main table exists | The per-table store is today's store | The benchmark shows it | `./le perf` on the insert benchmark before and after | confirmed |
| A-6 | Linux accepts a route in table `1001` whose gateway is covered only by a device route of table `1001` | `docs/architecture/core-design.md`, "Facts": read in the Linux v7.0 source for IPv4 and IPv6, not run | The resolver's terminal hop sets on-link for such a route | the kernel functional test `fib-vrf-nexthop-table`, for IPv4. IPv6 was not run | confirmed |
| A-7 | An SRv6 route that `fib-kernel` lists and sends back in a delete matches the route it wrote, on Linux 7.3 | `docs/architecture/fib/fib-depth-4-srv6.md`, "Facts": read from source, not run | A changed distance leaves the old priority forwarding, with no error. The delete would then name the prefix, the table, Ze's protocol and the priority, and no next hop and no encapsulation | `TestKernelSRv6DistanceChangeRetiresOldPriority` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A sender is converted after the refusal lands, and its plugin loses every route | A fixture's connection closes after three retries | The refusal and the codemod over every sender are one commit; `TestEveryInTreeRouteSenderNamesATable` walks the tree |
| R-2 | The system RIB stamps `254` before `fib-vpp` maps it, and main routes land in VPP table 254 | `vpp-fib-route.ci` red | Phase order: writers first, stamping second |
| R-3 | A subscriber of the Loc-RIB registered on the main table misses another table's changes | A table-1001 route never reaches the FIB | The system RIB subscribes at the set, and a table created later inherits the subscription; unit test |
| R-4 | A cross-table dependency is not re-evaluated when the cover changes in the other table | A stale device after the main cover moves | Dependencies are recorded against the table the lookup ran in; unit test in both placements |
| R-5 | The kernel move path is relied on by a test that pins it | Red tests in `fib/kernel` | Those tests are replaced, and the replacement is judged by `ze-test-judge` |
| R-6 | A VPP table that does not exist: Phase 3 creates VPP tables | VPP refuses the route | The writer reports VPP's answer as any refused install; the functional test creates its table |
| R-7 | Concurrent creation of a table and a set-level subscription | A lost first change | The set serialises creation with subscription exactly as families do today |
| R-8 | The Prometheus label added to the shard metrics breaks a dashboard | A metric series changes its label set | The label is added, none is renamed; the metrics page says so |
| R-9 | Ze steers a prefix into a VPP table that does not exist, and VPP uses the missing table without a check (`docs/architecture/fib/fib-depth-4-srv6.md`, "Facts") | VPP crashes, or writes elsewhere | The writer lists VPP's tables before it steers into a table, and refuses the route when the table is missing (AC-22) |
| R-10 | A steering record of a former main table is taken for an instance's, or the reverse | Steering removed from a live table | Both can hold one VPP table number: before phase 4 the configuration accepted `fib vpp table-id 1500`, so an older run may have left main steering in VPP table 1500, which later belongs to instance table `1500`. Each record names its route table, so the number of the VPP table decides nothing (AC-25) |
| R-11 | Tests pinned the SRv6 behaviour that goes: the recovery of a table, the old `table-id` as a doctor fix, and tables such as 10 and 42 | Red tests in `fib/vpp` | Done in `fe0ba4c4f3`, `9300e787aa` and `657aafa62c`, whose messages give the judgments. `TestVPPTableDeleteStoredTableID` is deleted, and `TestVPPWithdrawalWithoutTableRemovesNothing` covers its input. `TestSRv6ConsumerUnknownActionAndAmbiguousTable` expects a withdrawal with no table to change nothing. `TestTableIDFindingWithRetainedMPLSFallback` expects the finding without its special case for a kept MPLS record (AC-24), and no message names a judgment for it |
| R-12 | VPP table 0 is taken for the configured table when a former main table is cleaned. Before phase 4 `delSRv6Steer` fell back to `routeKey`, which turned 0 into the configured table, when table 0 held no steering for the prefix. The plain delete behind a table-0 key wrote the configured table too | With `fib vpp table-id 7`, a clean-up of table 0 removes the live route or steering of table 7 | Past the one mapping no function gives 0 another meaning: an add or a delete goes to the table it is given, and the delete of an absent route or steering removes nothing (AC-25) |
| R-13 | A takeover is not recorded. Before phase 4 `addSRv6Steer` returned early when the SID and the policy were unchanged, before it saved the record, so a steering that an instance route took over would have kept main as its route table | The next main-table change removes the instance's steering | The early return also requires the record's route table to be that of the change. When only that differs, Ze saves the record and sends VPP nothing (AC-25) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Routes mis-programmed or withdrawn on the full-table BGP path and in every FIB writer; a plugin whose batch is refused loses all its routes |
| How is it reverted? | Each implementation phase is one revertible commit; the refusal commit reverts alone and leaves the table support in place |
| Who else touches this path? | `spec-fib-nexthop-objects-vpp-metric.md` changes the same FIB writers and must be serialised with phases 3 and 4; every later VRF phase |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `route-install` entry with `table-id` 1001 from a plugin | → | engine dispatch, the table's Loc-RIB, system RIB, `fib-kernel` | `test/plugin/fib-vrf-table.ci` |
| The same with the system RIB forked | → | route-view with the table, projection, publish | `test/plugin/fib-vrf-table-forked.ci` |
| `route-install` entry with no `table-id` | → | engine refusal | `test/plugin/forked-route-install-no-table.ci` |
| Kernel route added in table 1001 by another program | → | the importer's table filter | `TestKernelImporterAnnouncesMainTableOnly` |
| `show rib \| limit table-id 1001` | → | the value kind, the table's candidates, the row and its counter | `test/plugin/fib-vrf-table.ci` |
| `route-install` entry with `table-id` 1001 on VPP | → | `fib-vpp` table mapping | `test/vpp/vpp-fib-vrf-table.ci` |
| A published SRv6 entry for one prefix in tables 254, 1001 and 1002 on a real VPP | → | `fib-vpp` steering per table over one shared policy | The managed probe of `./le job run label vpp-srv6 command go test -tags integration -count=1 -timeout 30m ./internal/le/test/deployment -run '^TestVPPSRv6ServiceRoute$' -v` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A plugin installs `10.0.0.0/8` in table `254` through one device and in table `1001` through another, then withdraws the table `1001` route | `show rib` lists the main route as selected; `show rib \| limit table-id 1001` lists the other, each with its own device. After the withdrawal the table `1001` answer has no row and the main route is still selected and unchanged | The main-table route survives the withdrawal, because the two are different routes |
| AC-2 | The same sequence with `fib kernel` | The kernel holds the prefix in table `main` and in table `1001`, each with its own device, both as protocol 250. After the withdrawal table `1001` holds no such route and table `main` still holds its own | The main route, and any route of another owner in either table, which Ze never touches |
| AC-3 | Table `254` holds a cover of `198.51.100.0/24` through device A and table `1001` holds one through device B; a plugin installs `10.9.0.0/16` via `198.51.100.1` in table `1001` | The kernel route for `10.9.0.0/16` in table `1001` leaves through device B. The test is red when resolution reads the main table, because the route then leaves through device A | The two covers stay as installed; a route whose next hop no cover of its own table reaches is programmed or withheld as an unresolved route is today |
| AC-4 | A plugin installs `10.8.0.0/16` via `198.51.100.1` in table `1001` with `next-hop-table-id` `254` | The kernel route in table `1001` leaves through device A, the main table's cover, and the published entry names next-hop table `254` | Routes with no next-hop table resolve in their own table, the default |
| AC-5 | A forked plugin that installed routes in tables `254` and `1001` disconnects | Its routes are withdrawn from both tables; a second plugin's route for the same prefix in table `1001` stays selected and programmed | Routes of other plugins and other tables, which the disconnect does not own |
| AC-6 | A `route-install` or `route-remove` batch holds one entry with no `table-id` | The batch is refused whole with an operator error that names the entry's prefix, says that it names no route table, and gives the fix (`"table-id": 254` for the main table); nothing of the batch is applied | Batches whose every entry names a table are applied as before |
| AC-7 | An entry names table `253`, `255`, `999`, `2000` or `3000`, or a `next-hop-table-id` outside the valid set | The batch is refused with an operator error that names the table and the valid tables (`254`, `1000..1999`) | Entries naming `254` or a table inside `1000..1999` are applied |
| AC-8 | AC-1, AC-3, AC-4 and AC-5 with the system RIB forked (`ze plugin rib`) | The same answers and the same kernel state as with the system RIB in the daemon | None beyond those of the base cases: placement changes nothing an operator sees |
| AC-9 | `fib vpp` with `table-id` unset, then set to `7`; a plugin installs `10.0.0.0/8` in tables `254` and `1001` and withdraws the table `1001` route | VPP receives the main route for table `0`, then for table `7` with the leaf set, and the other for table `1001`; the withdrawal removes the table `1001` route alone. A labeled route for one prefix in two tables is held as two routes, and `show fib vpp` gives each its `table-id`, a VPP number, as it does today for an IP route outside VPP table 0; a row in table 0 prints `0`. A path that names a gateway and no device carries the VPP table of that gateway: `1001` for the second route, `7` for the main one with the leaf set, and `7` for a table `1001` route whose `next-hop-table-id` is `254`. A label swap or pop toward a gateway carries `7` too with the leaf set. A path that names a device carries the device and no table, and a discard path carries no table. `fib vpp table-id 1500` is refused at verify | The main-table route; routes of other VPP sources, which the delete by source never removes |
| AC-10 | Ze restarts while the kernel, or VPP, holds Ze-owned routes for `10.0.0.0/8` in table `254` and table `1001`; after the restart only the main route is announced again | After the sweep delay the table `1001` route is removed although nothing names table `1001`, and the main route stays | The re-announced route, and foreign routes in table `1001`, which carry another owner's mark |
| AC-11 | Another program adds `10.7.0.0/16` to kernel table `1001`, then removes it, while table `main` holds a foreign `10.7.0.0/16` that Ze already announced | The main route's announcement is still present after the removal, and the table `1001` route produced no redistribution event | The main-table announcement, because only main-table routes are the default instance's to import |
| AC-12 | An insert into the main table and into table `1001`, with no import chain configured | `TestLocRIBInsertNoChainZeroAlloc` and `TestLocRIBHiddenInsertZeroAlloc` report zero allocations per insert for both tables, and the insert benchmark is within noise of the run before the change | Allocations when a table or a family is created, once each, as families allocate today |
| AC-13 | A configuration with no route outside the main table and `fib vpp table-id` at its default | Every published forwarding entry names table `254`, and the kernel and VPP hold the routes they hold today; the assertions of `forked-route-install.ci` and `forked-route-install-kernel.ci` pass unchanged | Everything an existing router programs, because the default instance is unchanged |
| AC-14 | A static route in an operator-named table (`routing { table }`) | It lands in its kernel table as protocol 251, outside `show rib`, as `test/static/static-named-table-unchanged.ci` asserts today | The direct write, because such a table has one writer and no instance |
| AC-15 | `fib dummy` receives the routes of AC-1 | `show fib dummy` lists two rows for the prefix, with `table` `254` and `1001`, and one after the withdrawal | The main row |
| AC-16 | A `route-metrics` request whose prospective entry names table `1001` | The request is refused with an operator error saying that next-hop metrics answer for the main table; a request whose entries name `254` is answered as today | Requests for the main table, because the BGP RIB that asks has one instance until Phase 4 |
| AC-17 | A published forwarding entry with no table reaches a FIB writer, or a forked system RIB publishes one, after the last phase | The writer skips the entry and logs an error with a doctor code; the daemon refuses the publication as it refuses any malformed one | Entries that name a valid table |
| AC-18 | With the routes of AC-1: `show rib \| limit table-id 1001`, `\| limit table-id 254`, `\| limit table default`, `\| limit table-id 1002`, `\| limit table 1001`, and Tab after `\| limit table-id` | The first lists the table `1001` row with `table` null and `attributes.table-id` `1001`. The second and the third list the main rows. The fourth is refused as an unknown table number, naming the tables that exist, and the fifth as an unknown table name. Tab offers `254` and `1001`. The answers are the same with the system RIB forked. A row of `show rib bmp`, a route in none of Ze's tables, has `table` null and no `attributes.table-id`, and no `\| limit table-id` keeps it | `table` still takes a name only, so its key keeps one meaning when Phase 3 gives instance tables names |
| AC-19 | Bare `show rib` with the routes of AC-1, then after the table `1001` route is withdrawn | The answer lists main rows only and carries `other-tables-total` `1`, then `0`. With both routes present, `\| limit table-id 1001` also carries `1`, for the main table. Every other key leaves the counter as it is, and it is the same in both placements | Every other counter of the answer, which counts the rows listed as today |
| AC-20 | Tables `254` and `1001` each hold `10.6.0.0/16` from two protocols. The operator commits a `rib distance` that reverses their order, then a `rib` import policy that rejects the new winner | After the first commit `show rib` and `show rib \| limit table-id 1001` each list the other protocol's path as selected. After the second each lists that path as hidden and the first protocol's path as selected. The producers sent their routes once | Both paths stay stored in both tables, because a distance or a policy changes the ranking and never the offer |
| AC-21 | An LDP peer advertises a label for `10.5.0.0/16`, and tables `254` and `1001` each hold an OSPF route to it through that peer's address; the binding is then withdrawn and advertised again | The published main-table entry carries the label, loses it, and carries it again. The published table `1001` entry keeps its next hop and an empty label stack throughout | A label that a producer puts on its own table `1001` route, which is not LDP's |
| AC-22 | `fib vpp table-id 7`; `10.4.0.0/16` arrives in tables `254`, `1001` and `1002`, each with the Service SID `2001:db8:5::1`; the table `1001` route is then withdrawn. VPP holds tables 7, 1001 and 1002, and no table 1003, which a fourth route names | VPP steers the prefix in tables 7, 1001 and 1002, all three through one policy whose lookup table is 7. The withdrawal removes the steering of table 1001 alone. The route in table `1003` is refused before any steering request for that table reaches VPP, is logged, and `ze show doctor` reports it | The shared policy, while one steering entry uses it; it goes with the last one, as today |
| AC-23 | A route in table `1001` carries a Service SID that only table `1001` covers. A cover of the SID is then added to table `254`, and removed again. The same is done for the SID of an equal-cost member, and with `next-hop-table-id` `1001` on the route | The route is withheld, then published, then withdrawn, with no new message from its producer. The member joins and leaves its group the same way. The answers are the same with the system RIB forked | The route stays selected in `show rib \| limit table-id 1001` throughout, because the SID decides forwarding and not selection, as today |
| AC-24 | With `fib vpp table-id 7`, a labeled route for `10.4.0.0/16` in table `1001` becomes an SRv6 route, then a labeled route again. Ze restarts, and the route is withdrawn. The same is done after a restart with `fib vpp table-id 8` | Each step works in VPP table 1001, and the last leaves neither a labeled route nor steering there. A kept fallback of another table no longer stops other routes after the restart | The labeled route kept beside the steering, which stays until its own withdrawal or, after a restart, until the stale sweep removes it, as today |
| AC-25 | Ze steers the main route `10.4.0.0/16` in VPP table 0 and `10.3.0.0/16` in table 1001, then restarts with `fib vpp table-id 7`. The main route is announced again; in a second run it is withdrawn instead | The announcement steers the prefix in table 7 and then removes the steering, and any kept fallback, from table 0. The withdrawal removes them from table 0. In both runs the steering of `10.3.0.0/16` in table 1001 stays through its old policy, which looks up in VPP table 0. When its route is announced again, the same steering moves to a policy that looks up in VPP table 7, with no removal in between, and the old policy goes once nothing uses it. The answers are the same when the main route was left in VPP table 1500 by a Ze older than this phase, whose record names no route table. When a route of table `1500` for the prefix arrives first, it takes that steering over, also when its SID and policy are the same, and the main change then leaves it. When table 0 holds no steering for a prefix and table 7 does, the clean-up of table 0 leaves table 7 as it is | Steering of a prefix that no message names after the restart, in the former main table or through an old policy, which stays until one does, because a partial replay proves nothing |
| AC-26 | On a kernel with patch 0014, `10.4.0.0/16` and `2001:db8:4::/48`, each with the Service SID `2001:db8:5::1`, are in kernel tables `254` and `1001` at distance 20. In table `1001` the distance of each becomes 200. The same is done for a route with an equal-cost member, and with another program's route for the prefix in table `1001` at a third priority | Table `1001` then holds one Ze route per prefix, at the priority of distance 200, encapsulated toward the SID, with every member. The route at the priority of distance 20 is gone from it, and table `254` still holds its own at that priority | The other program's route, which carries another owner's mark, and the main route, which kept its distance |
| AC-27 | `10.0.0.0/8` is in tables `254` and `1001` with `fib kernel`. The kernel refuses the table `1001` route, then a main-table update of the prefix succeeds, then the table `1001` route installs. Another program then deletes it from table `1001` | The `fib-sync-failure` warning names table `1001`, stays after the main-table update, and clears when the table `1001` route installs. `show fib kernel` lists two rows for the prefix, each with its `table-id`. After the deletion Ze puts the route back in table `1001`, and the `(fib, external-change)` event names that table. In a second run the main route is withdrawn while the table `1001` route waits for its retry, and the retry still installs it | The main route, which nothing in table `1001` touches. A warning for a main-table route keeps today's subject, the prefix alone |
| AC-28 | `10.0.0.0/8` is in tables `254` and `1001` with `fib kernel`, and the kernel refuses to delete, or to restore, the table `1001` route alone: in the sweep after a restart that announces neither route, in the flush at stop, and in the recovery after a device returns | Each report counts one route, and its `first-failure` or `first-prefix` reads `10.0.0.0/8 table 1001`. The flush counts the route still listed in table `1001` as left behind, with `first-residue-table` `1001`. When the main route is the one refused, `first-failure` and `first-prefix` hold the prefix alone, as today, and `first-residue-table` reads `254` | A route of another protocol in table `1001`, which is neither deleted nor counted |
| AC-29 | The routes of AC-1 are installed with `fib kernel`. The kernel then lists the table `1001` route, in turn, not at all, with another next hop, and beside a route for `10.7.0.0/16` that carries Ze's protocol and that `fib-kernel` does not hold. (Ze puts back a route it sees deleted, AC-27, so the test sets the listing) | Before that, `show system drift \| limit subsystem fib-kernel` is `clean`, and its `checked` counts the routes of both tables. Then it reports `missing` and `mismatch` for `10.0.0.0/8 table 1001`, and `extra` for `10.7.0.0/16 table 1001`, and nothing about the main route. The doctor check raises `doctor-dataplane-drift` in these three cases and not in the first | Routes of other protocols in any table, and Ze's private label contexts, which the listing leaves out as today |
| AC-30 | A plugin installs `10.5.0.0/16` with a label stack in tables `254` and `1001`. A route of table `1001` also resolves its next hop in table `254` | `show mpls forwarding` lists two `push` rows for the prefix, each with its `table-id`: the kernel's number under `fib kernel`, VPP's number under `fib vpp`, 0 included. A `swap` or `pop` row has none. On Linux the command reads table `254` and tables `1000..1999`. `show rib nexthop` has one row per next hop and table it is looked up in, and the row's `table-id` is that table. Its `dependents` hold every route that uses it, each with its `prefix` and its own `table-id`: the row of the last route's next hop has `table-id` `254` and a dependent in `1001`. Rows are in address order and dependents in prefix order, and a tie goes to the lower table number. The forked system RIB gives the same answer | Ze's private label contexts on Linux, which the command leaves out as today |
| AC-31 | The importer announced `10.7.0.0/16` and `2001:db8:7::/48` from the main table. A reload then removes the `kernel` block. A later reload adds it again | Both prefixes are withdrawn before the plugin returns, and a route event that arrives during the stop announces nothing. After the second start the importer announces both again | The routes in the kernel, which another program owns |
| AC-32 | The importer announced two routes and withdrew a third. The redistribution orchestrator then sends a replay request with a token, for a consumer that came late, and one with token zero | The first request gets the two routes, each with the next hop and metric last announced, tagged with the token. The withdrawn route is not among them. The second request gets no answer | The two announcements, because a replay states them again and changes neither |
| AC-33 | Another program adds `2001:db8:7::/48` from source `2001:db8:1::/48` to the main table, then adds the same prefix with no source, then removes the route with the source | The first route is not announced. The second is, and it stays announced after the removal | The route with no source, because it carries every packet |
| AC-34 | `10.7.0.0/16` is in the main table at metrics 100 and 200, with two gateways, before Ze starts. The route at metric 100 is removed, then the one at 200 | At start the importer announces the route at metric 100. The first removal announces the gateway and metric of the other, with no withdrawal. The second removal withdraws the prefix | The route at metric 200 until its own removal, because the kernel forwards by it |
| AC-35 | A link that carries the only route of an announced IPv4 prefix goes down, and Linux drops the route with no route event | The importer reads the table again and withdraws the prefix once two reads in a row missed the route | Routes through other links, which the reads still find |
| AC-36 | The importer cannot open its watch of the main table, and later can. In a second run a read of the IPv6 routes fails, and a later read succeeds. In a third run the importer does not run | `ze show doctor` reports `doctor-kernel-routewatch-down` as an error in the first run and `doctor-kernel-routes-unreadable` as a warning in the second, each with the cause and a fix. Each finding goes once the importer has read what it was in doubt about. In the third run the check answers an error, never a healthy result | The announced routes, which stay while the importer cannot tell whether they are gone |
| AC-37 | Linux drops route events for the importer twice within ten minutes | One error event `doctor-kernel-route-events-lost` is raised, `ze show errors` lists it, and the importer reads both families again after each loss. The check `kernel-route-import` has no finding for it, and `ze show doctor` lists the event once, as history, under the check `recent-events` | The announced routes, until the reads show that one is gone |
| AC-38 | Ze steers the main route `10.4.0.0/16` in VPP table 0, then restarts with `fib vpp table-id 7` while VPP keeps running, and no message names the prefix after the restart. The prefix is then announced | Once the replay window is over, and not before, `ze show doctor` warns under `doctor-fib-vpp-srv6-former-table`. The finding names the prefix and table 0. Its fix is the `vppctl` command that removes the steering, then a restart of Ze, because Ze forgets its record of the steering only at a restart, and the finding stays until then. The announcement moves the steering to table 7 and the finding goes | The steering in table 0 until the announcement, as AC-25 permits |
| AC-39 | A LAN unit with `ipv6 delegated-prefix` has a prefix, and advertises itself as a default router because the main table holds an IPv6 default route through its WAN. The last such route is then removed, in turn: with a route event; with the event lost by the kernel; with its link, where the kernel is set to send a link change and no route event; and while Ze reads the table. In a second run the only default route through the WAN is limited to a source prefix. In a third run Ze cannot open the main table, and later can | In each case of the first run Ze reads the main table again, and no longer counts the route once a read does not find it. An advertisement with Router Lifetime 0 then leaves ahead of the periodic one, at least 3 seconds after the last one. In the second run the Router Lifetime is 0 from the first advertisement. In the third run `ze show doctor` warns under `doctor-iface-ra-default-routes`, with the cause, and Ze tries again by itself. Until a read succeeds, the Router Lifetime follows the routes last read, or is 0 when none was ever read. The warning goes once a read succeeds | The prefix and the Route Information option of the unit, while the delegation holds. The configured Router Lifetime, on a unit with no `delegated-prefix`, and while another default route through the WAN remains, with one exception. While other IPv6 routes keep being removed, a read can miss a route that is still there. Until a read is complete, a WAN that lost one of its two default routes can then count as having none, with Router Lifetime 0, and a default route lost with no event stays counted ("Known Limitations") |

AC-1 to AC-30 are the criteria of the first form of the design. AC-31 to AC-39 were written later, from behavior that had landed. Thomas approved the design that holds all of them on 2026-12-22, recorded in `9582dba34e`.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | A plugin author installs the same prefix in two tables and withdraws one | plugin, `route-install`, the two Loc-RIBs, system RIB, `fib-kernel`, two kernel tables | `test/plugin/fib-vrf-table.ci` |
| 2 | An operator runs the system RIB as its own process | the same, through route-view | `test/plugin/fib-vrf-table-forked.ci` |
| 3 | A plugin author forgets the table | plugin, `route-install`, refusal with its fix | `test/plugin/forked-route-install-no-table.ci` |
| 4 | An operator keeps a private kernel table beside Ze | kernel, routewatch, importer | `test/plugin/kernel-import-main-only.ci` |
| 5 | An operator on VPP with `fib vpp table-id 7` | system RIB, `fib-vpp`, VPP table 7 | `test/vpp/vpp-fib-vrf-table.ci` |
| 6 | An operator sees in `show rib` that another table holds routes, asks Tab which, and lists it | dispatcher, value kind, system RIB, the table's Loc-RIB | `test/plugin/fib-vrf-table.ci` |
| 7 | A home router loses its provider, and the hosts of its LAN stop using it as their default router | kernel main table, `MainTable`, the router advertisement sender, the LAN | The interop scenario `pppoe-dhcpv6-pd-ze-client` (AC-39) |

## 🧪 TDD Test Plan

### Unit Tests

"Passed" says that the package holding the test passed in the closing round of 2026-12-24, on the Mac, and natively on Linux 7.4 for the kernel packages. The tests that need root on Linux also passed there on 2026-12-22, on Linux 7.3 ("Progress").

| Test | Validates | Status |
|------|-----------|--------|
| `TestTableSetIsolatesOnePrefix` | Two tables hold one prefix; removing one leaves the other's best unchanged (AC-1) | Passed |
| `TestTableSetStampsChangeTable` | Every change names the table of the store that produced it | Passed |
| `TestTableSetSubscriberSeesLaterTable` | A set-level subscriber receives the first change of a table created after it subscribed (R-3) | Passed |
| `TestTableSetRefusesInvalidTable` | The set hands out no store for `0` or a table outside the valid set | Passed |
| `TestLocRIBInsertNoChainZeroAlloc` (extended) | Zero allocations per insert in the main table and in table `1001` (AC-12) | Passed |
| `TestSinkStampsItsTable` | Every entry a sink ships names the sink's table; the default sink names `254` | Passed |
| `TestRouteInstallAppliesToNamedTable` | An entry lands in the Loc-RIB of its table and in no other | Passed |
| `TestRouteInstallRefusesMissingTable` | A batch with one table-less entry is refused whole and applies nothing (AC-6) | Passed |
| `TestRouteInstallRefusesInvalidTable` | Each boundary value of AC-7 | Passed |
| `TestRouteRemoveOnlyInNamedTable` | A remove in table `1001` leaves the main path stored | Passed |
| `TestDisconnectWithdrawsPerTable` | AC-5 at the dispatch level | Passed |
| `TestRouteMetricsRefusesOtherTable` | AC-16 | Passed |
| `TestEveryInTreeRouteSenderNamesATable` | No Go literal of a route entry in the tree omits the table (R-1), from phase 6. `TestEveryInTreeForwardingEntryNamesATable` holds the same for forwarding entries outside `_test.go` files. Neither sees an entry written as raw JSON. | Passed |
| `TestSysRIBResolvesInRouteTable` | AC-3 at the system RIB: the entry's device is the route table's cover | Passed |
| `TestSysRIBResolvesInNextHopTable` | AC-4 at the system RIB | Passed |
| `TestSysRIBCascadePerTable` | A cover change in table `254` publishes the table `1001` route that resolved through it over the new device. The table `1002` route resolves the same address in its own table (R-4). The test asks the resolvers which routes a change of each cover reaches: the cover in `254` reaches the table `1001` route alone, and the cover in `1002` the table `1002` route alone. It also checks that the `1002` route was not published again by the time the `1001` route was | Passed |
| `TestSysRIBPublicationOrderPerTable` | A cover in another table adds no ordering constraint and a cover in the same table does | Passed |
| `TestSysRIBEveryEntryNamesItsTable` | Adds, updates, withdrawals, replay and the cleanup withdraw all carry the table (AC-13) | Passed |
| `TestRouteViewCarriesTable` | Entry, candidate selector and publish codecs round-trip the table, JSON and native | Passed |
| `TestRouteViewProjectionPerTable` | The forked projection answers a longest match in the table asked | Passed |
| `TestRouteViewOutputRefusesInvalidTable` | The daemon refuses a published table outside the valid set, zero included once the last phase lands | Passed |
| `TestShowRIBAnswersOneTable` | Bare `show rib` lists main rows only; `\| limit table-id 1001` lists that table's, with the row keys of AC-18 | Passed |
| `TestTableIDKind` | The kind accepts `254`, a table the Loc-RIB set holds and a configured operator table, refuses any other number, and enumerates exactly what it accepts (AC-18) | Passed |
| `TestTableIDKindForked` | The same with the system RIB forked (A-3). No Go test has this name: `test/plugin/show-rib-table-id-forked.ci` asks the question of a daemon | Not written; the `.ci` file passed |
| `TestShowRIBCountsOtherTables` | `other-tables-total` counts the tables other than the one listed that hold a route, under every other key, in both placements (AC-19) | Passed |
| `TestStaticRowsAnswerTableID` | `show rib static \| limit table-id` keeps the rows of that table, `254` the main rows | Passed |
| `TestProtocolRowsAnswerTableID` | `\| limit table-id 254` keeps every row of `show rib` for BGP, received routes, BMP, OSPF, IS-IS and connected that `\| limit table default` keeps, and another table's number keeps none | Passed |
| `TestReselectReachesEveryTable` | A new distance, and a new import policy, re-judge the stored paths of tables `254` and `1001` (AC-20) | Passed |
| `TestLDPBindingDecoratesMainTableOnly` | AC-21, on the live path and when a binding changes | Passed |
| `TestInstanceTableRangeMatchesVRFTables` | The range in the Phase 1 `network-instance` YANG equals `iprule.VRFTables` | Passed |
| `TestKernelPerTableRouteIdentity` | Two tables, one prefix, one withdrawn: the other stays owned and installed (AC-2) | Passed |
| `TestKernelSecondTableIsNotAMove` | An add for a prefix in a second table deletes nothing in the first | Passed |
| `TestKernelSweepPerTableAndPrefix` | AC-10 on the kernel writer | Passed |
| `TestVPPPerTableRouteIdentity` | AC-9 for IP and labeled routes, and their rows in `show fib vpp` | Passed |
| `TestVPPMainMapsToConfiguredTable` | `254` reaches the configured VPP table, `0` by default and `7` when set | Passed |
| `TestVPPPathTableFromNextHopTable` | A path with a gateway and no device carries the mapped next-hop table when the entry names one and the route's own mapped table otherwise; a path with a device, and a discard path, carry no table. IP, equal-cost and labeled paths (AC-9) | Passed |
| `TestVPPLabelSwapPathNamesMainTable` | A swap and a pop toward a gateway carry the configured main table (AC-9); red before the fix, which leaves VPP table 0 | Passed |
| `TestVPPSweepPerTableAndPrefix` | AC-10 on the VPP writer | Passed |
| `TestVPPSRv6SteeringPerTable` | AC-22: one prefix steered in three tables through one policy, one withdrawn; `254` steers in the configured table, red before phase 4 because it steered in 254 | Passed |
| `TestVPPSRv6RefusesMissingTable` | AC-22: no steering request for a table VPP does not hold, and the doctor finding | Passed |
| `TestVPPSRv6WithdrawalWithoutTableIsSkipped` | AC-17 for a prefix with steering: nothing is removed, even when one table alone owns the prefix | Passed |
| `TestVPPSRv6LabeledFallbackPerTable` | AC-24, both transitions, the restore, and the restore after a changed `table-id` | Passed |
| `TestVPPSRv6FormerMainTableIsCleaned` | AC-25, by an announcement and by a withdrawal, with the former table 0 and 1500, with a record that names no route table, with an instance route that takes the steering over under the same SID and policy (R-13), and with no steering in table 0 while table 7 holds one (R-12). The instance steering keeps its old policy until its route is announced again, then moves to one of the new main table | Passed |
| `TestSysRIBServiceSIDResolvesInMainTable` | AC-23, for the route's own SID and a member's, in both placements | Passed |
| `TestKernelSRv6RoutePerTable` | An SRv6 route in tables `254` and `1001` is two kernel routes with the same encapsulation (AC-2) | Passed |
| `TestKernelSRv6DistanceChangeRetiresOldPriority` | AC-26 on a real kernel in a namespace of its own, beside the other tests of `srv6_integration_linux_test.go`, through the writer's event handler: IPv4 and IPv6, one next hop and two. It reads the kernel's routes of both tables, and replaces the probe for patch 0014 with the answer "present". Red before the change: the table `1001` route is taken for a move and the main route goes | Passed |
| `TestKernelReportsNameTheTable` | AC-27: the warning's subject, its clearing, the rows and the declared columns of `show fib kernel`, and the event; red before the change | Passed |
| `TestKernelRetryPerTable` | AC-27: a change that waits for its retry in table `1001` survives a success and a withdrawal in main; red before the change | Passed |
| `TestKernelFirstFailureNamesTheTable` | AC-28: the sweep, the flush with its count of leftovers, and the recovery | Passed |
| `TestKernelDriftPerTable` | AC-29: clean, missing, mismatch and extra in table `1001`, and the doctor check; red before the change, which skips that table | Passed |
| `TestMPLSForwardingRowsNameTheTable` | AC-30, one test for the kernel reader and one for the VPP reader | Passed |
| `TestShowRIBNexthopNamesEveryTable` | AC-30, in both placements: one next hop looked up in two tables is two rows, a dependent of another table is listed with its number, and the declared columns and address fields follow the row | Passed |
| `TestRunEmitRefusesAMissingTable` | `fakefib` refuses an `add` and a `withdraw` with no `tableid`, and each emits the table its line names | Passed |
| `TestRouteViewOutputEntrySizeCountsTables` | The size computed for an entry with both table keys is not below its encoded size | Passed |
| `TestKernelLeftoverCountPerTable` | A second priority the kernel refused to delete, and two stale priorities, are each deleted in their own table by a withdrawal, the sweep and the stop flush | Passed |
| `TestTableNullTellsNoNameFromNoTable` | The row half of AC-18: a table with no name has `table-id`, a BMP row has none | Passed |
| `TestVPPRefusesInstanceRangeAsMainTable` | `fib vpp table-id` inside `1000..1999` is refused at verify with its fix | Passed |
| `TestDummyHoldsOneRoutePerTable` | AC-15 | Passed |
| `TestP4RefusesOtherTable` | `fib-p4` refuses a route outside main and says so | Passed |
| `TestKernelImporterAnnouncesMainTableOnly` | AC-11; red before the fix | Passed |
| `TestFIBWritersRefuseTablelessEntry` | AC-17 for each writer | Passed |
| `TestKernelPluginStopWithdrawsBeforeItReturns` | AC-31, the withdrawal, for an IPv4 route, through the plugin's entry point on both transports | Passed |
| `TestKernelStopDuringAnnouncementEndsWithdrawn`, `TestKernelStoppedImporterAnnouncesNothing` | AC-31: an announcement under way at the stop is withdrawn, and a later event announces nothing | Passed |
| `TestKernelImporterAnnouncesWhatTheTableHolds` | A new importer announces the routes the table already holds, by the preferred one of each prefix (AC-31 after the second start, AC-34 at start) | Passed |
| `TestKernelImporterReplaysCurrentRoutes`, `TestKernelReplayOmitsRemovedRoute`, `TestKernelReplayCarriesChangedNextHop`, `TestKernelReplayIgnoresZeroToken` | AC-32, one part each | Passed |
| `TestDeliverSkipsARouteLimitedToASource` in `internal/core/routewatch` | AC-33 at the message level: an IPv6 route with a source prefix is not delivered to the importer when it is added, replaced, removed or listed, and the same messages with no source are | Passed |
| `TestKernelImporterFollowsThePreferredRoute` | AC-34, both removals | Passed |
| `TestKernelImporterWithdrawsWhenTheOnlyLinkGoesDown` | AC-35, with a fake kernel that drops the route in silence | Passed |
| `TestIntegration_KernelImporterFollowsALinkGoingDown` | On a real kernel: two routes present at start, the link of the first goes down, the second takes over, and its removal withdraws the prefix (AC-34, AC-35) | Passed |
| `TestKernelDoctorReportsATableItCannotFollow`, `TestKernelDoctorReportsTheFamilyItCannotRead`, `TestKernelDoctorRefusesWhenTheImporterDoesNotRun` | AC-36, one run each | Passed |
| `TestKernelPluginAnswersItsDoctorCheck` | AC-36: the plugin's entry point answers the daemon's check, on both transports | Passed |
| `TestKernelReportsLostEventsOncePerInterval`, `TestKernelPluginReportsLostEventsToTheDaemon` | AC-37: one report for the losses of ten minutes, no finding, and the report reaches the daemon | Passed |
| `TestKernelImporterDoesNotCountTheReadAfterALoss` | AC-37: both families are read in full after a loss | Passed |
| `TestVPPSRv6FormerTableWarningWaitsForTheReplay` | AC-38: no warning before the replay window is over, then the warning | Passed |
| `TestVPPSRv6SteeringLeftInFormerTableIsReported` | AC-38: the text and the fix of the warning, and its end after an announcement, or after both steps of the fix: the steering removed from VPP, then a new start of the writer | Passed |
| `TestWANDefaultsReadAgain` in `internal/plugins/iface/ra` | AC-39: a default route removed with an event, with lost events, and with its link and no route event is no longer counted, and one that has a second route through the WAN still is | Passed |
| `TestWANDefaultRemovedDuringARead` | AC-39: a route removed while Ze reads the table is never counted | Passed |
| `TestRFC7084G5ImmediateZeroLifetime`, `TestRFC7084RouterLifetimeMatrix` | AC-39: the loss makes the next advertisement urgent, with Router Lifetime 0 and the prefix kept; a unit with no WAN keeps its configured value | Passed |
| `TestIntegration_WatchDefaultRoutesFollowsTheKernel` | AC-39 on a real kernel: a default route present at the start is counted, and is not after its removal. It looks at what Ze counts and at no advertisement | Passed |
| `TestDeliverSkipsARouteLimitedToASource` in `internal/core/routewatch` | AC-39, the second run, at the message level: the sender is never given the route. It looks at no advertisement | Passed |
| `TestWANDefaultsSurviveATableThatCannotBeOpened` | AC-39, the third run: the warning with its cause, the new attempts, and the end of the warning after a read | Passed |
| `TestWANDefaultsWhenReadsMayMiss` | The limit of AC-39: while reads can miss a route, a default route lost with no event stays counted, and one that an event named does not | Passed |

The tests above prove each half of AC-39 alone: what Ze counts, and what it advertises for a given count. Three tests of `internal/plugins/iface/ra` go from the kernel's route to the advertisement on the wire:

- `TestIntegration_LostWANDefaultRouteReachesTheHosts` (a route lost with an event) and `TestIntegration_WANDefaultRouteLostWithItsLinkReachesTheHosts` (a route lost with its link, with no event) were added after the Linux run of `27f18b197c`. Both passed on Linux 7.4 at `ab22bb3971`, 2026-12-24.
- `TestIntegration_WANDefaultRouteLimitedToASourceDoesNotCount` has no run. It skips on Ze's kernel, which is built without `CONFIG_IPV6_SUBTREES`.

`TestIntegration_KernelImporterLeavesOutARouteLimitedToASource` in `internal/plugins/kernel` asks AC-33 of a real kernel. It skips for the same reason and has no run. For a route lost with its PPPoE session the interop scenario below also reaches the advertisement, and it passed on 2026-12-24.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `table-id`, main | 254 | 254 | 253 | 255 |
| `table-id`, instance range | 1000-1999 | 1999 | 999 | 2000 |
| `table-id`, absent | - | N/A | 0 | N/A |
| `next-hop-table-id` | absent (a `0` reads as absent), 254, 1000-1999 | 1999 | 253, 999 | 255, 2000 |
| `fib vpp table-id` | 0-999, 2000 and above | 999 | N/A | 1000 (through 1999) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fib-vrf-table` | `test/plugin/fib-vrf-table.ci` | AC-1, AC-2, AC-18 without its completion, and AC-19 against a real kernel, modelled on `forked-route-install-kernel.ci` | Passed |
| `fib-vrf-table-forked` | `test/plugin/fib-vrf-table-forked.ci` | The same with the system RIB forked (AC-8) | Passed |
| `forked-route-disconnect-tables` | `test/plugin/forked-route-disconnect-tables.ci` | AC-5: a plugin with routes in tables `254` and `1001` disconnects, and a second plugin's route in table `1001` stays | Passed |
| `forked-route-disconnect-tables-forked-rib` | `test/plugin/forked-route-disconnect-tables-forked-rib.ci` | The same with the system RIB forked (AC-8) | Passed |
| `show-rib-table-id-completion` | `test/plugin/show-rib-table-id-completion.ci` | The completion of AC-18: Tab after `show rib \| limit table-id` offers the daemon's tables | Passed |
| `show-rib-table-id-forked` | `test/plugin/show-rib-table-id-forked.ci` | AC-18 in part, and A-3: with the system RIB forked, the daemon judges the number against its own tables | Passed |
| `fib-vrf-nexthop-table` | `test/plugin/fib-vrf-nexthop-table.ci` | AC-3 and AC-4: the device of the kernel route proves the table the next hop was resolved in | Passed |
| `fib-vrf-nexthop-table-forked` | `test/plugin/fib-vrf-nexthop-table-forked.ci` | The same, forked (AC-8) | Passed |
| `forked-route-install-no-table` | `test/plugin/forked-route-install-no-table.ci` | AC-6 and AC-7: the refusal text and that nothing was installed | Passed |
| `fib-vrf-table-sweep` | `test/plugin/fib-vrf-table-sweep.ci` | AC-10 on the kernel across a restart | Passed |
| `kernel-import-main-only` | `test/plugin/kernel-import-main-only.ci` | AC-11 with a real kernel table | Passed |
| `vpp-fib-vrf-table` | `test/vpp/vpp-fib-vrf-table.ci` | AC-9 against the VPP stub, modelled on `vpp-fib-route.ci` | Passed |
| `fib-dummy-vrf-table` | `test/plugin/fib-dummy-vrf-table.ci` | AC-15 | Passed |
| `fib-srv6-kernel` (stronger) | `test/plugin/fib-srv6-kernel.ci` | Changed in `78f9aa0ff6`. Before that it asked only that the log names `fib-kernel`, so it passed when every route was skipped. It now reads the kernel after each step, as `fib-mpls-kernel.ci` does: one Ze route encapsulated toward the SID, no route after the withdrawal, then the plain route with no encapsulation. Its setup puts the networks of both gateways on a dummy link, because the kernel refuses a gateway it cannot reach | Passed on Linux 7.4 at `45ad47105b`, 2026-12-24 |
| `fib-blackhole`, `fib-mpls-kernel` | `test/plugin/` | The same kernel assertions, with `254` on each emitted line. A skipped route turns them red | Passed |
| `fib-table` | `test/plugin/fib-table.ci` | The same assertion, with table `1001` in place of `100`. It asks that `fib-kernel` counts an install or a refused one, and a skipped route is neither. Table `100` would still pass, because `fakefib` publishes past the daemon's check of the number, but no route of this design can be there | Passed |
| `kernel-import-reload` | `test/plugin/kernel-import-reload.ci` | AC-31: a reload removes the `kernel` block, and a later reload adds it again | Passed |
| `kernel-import-events-lost` | `test/plugin/kernel-import-events-lost.ci` | AC-37: Linux drops route events twice | Passed on Linux 7.4 at `45ad47105b`, 2026-12-24. At `9883644f2b` it recovered both losses, then failed because it wanted no row in `ze show doctor`; `d06180d19b` corrects that |
| real VPP | `./le test deployment vpp scenario fib-vrf-table` | AC-9 and the next-hop table on a real VPP, which runs what the Facts row of `fib-vpp-route-ownership.md` only read | Passed on VPP v26.06 at `45ad47105b`, and again at `48f7ee30b9`, 2026-12-24. No break-and-restore run was made for it |
| real VPP, SRv6 | `./le job run label vpp-srv6 command go test -tags integration -count=1 -timeout 30m ./internal/le/test/deployment -run '^TestVPPSRv6ServiceRoute$' -v`, whose managed probe `docs/architecture/testing/interop.md` describes | AC-22 on a real VPP, with `fib vpp table-id 7`: steering in VPP tables 7, 1001 and 1002, the outer lookup in table 7, captured packets, a restart of VPP, independent withdrawal, and a route of table 1003 that steers nothing. It does not read the finding of `ze show doctor` | Passed on the Linux server at `fb3570a7ff`, 2026-12-24, in 194.9 seconds. Red with `FibTable: 0` in `acquirePolicy`: "policy underlay table = 0, want 7" |

### Interop Tests
No wire format changes. One criterion changes when an advertisement leaves, and one existing scenario covers it.

| Scenario | Criteria | What it checks | State |
|----------|----------|----------------|-------|
| `pppoe-dhcpv6-pd-ze-client`, described in `docs/architecture/testing/interop.md` | AC-39, a default route lost with its PPPoE session | A Ze home router dials accel-ppp, takes its default route and an IPv6 prefix from it, and advertises itself to a dhcpcd host. The checker ends the session. The first advertisement with Router Lifetime 0 must leave within five seconds, no later one may carry more, and dhcpcd must drop its default route through Ze | Passed on the Linux server at `45ad47105b`, 2026-12-24, in 55 seconds |
| `bgp-recursive-nh-frr`, `bgp-ecmp-frr`, `bgp-igp-cost-bird` | AC-13, routes of the main table | The next hop, equal-cost and IGP-cost choices of the system RIB, with FRR and BIRD as neighbours | Passed on 2026-12-24, on the Mac with Docker |

No scenario has a default route limited to a source prefix.

## Subsystems changed
- `internal/core/rib/locrib` - the table set: one Loc-RIB per route table, the table stamped on every change, the per-table metric label, the next-hop table on a path
- `internal/core/rib/routeinstall` - the forked sink is bound to one table and stamps it on every entry it ships
- `pkg/plugin/rpc` - `table-id` on the route-install, route-remove and route-view wire records, `next-hop-table-id` on route-install and route-view paths
- `internal/component/plugin/server` - route dispatch applies each entry to the table it names, tracks ownership per table, withdraws per table on disconnect, refuses an entry that names no table
- `internal/component/sysrib` - the forwarding state, the resolver, the projection, the publication order and the output ledger are kept per table; every published entry names its table; an SRv6 Service SID is resolved in the main table; `show rib` answers one table and counts the others; `show rib nexthop` lists the next hops of every table and names each table; the `table-id` value kind
- `internal/core/rib/ribrows` - the two meanings of a null `table` in the row's comment, the `table-id` limit key, the table number a row carries for it, and a routes-envelope counter whose value the producer supplies
- `internal/core/routingtable` - answers whether a number is a configured operator table, and lists those numbers
- `internal/component/bgp/plugins/rib` - its `show rib bgp` and `show rib bmp` rows answer the `table-id` key as they answer `table` today
- `internal/component/bgp/plugins/adj_rib_in` - its received-route rows answer the `table-id` key as they answer `table` today
- `internal/plugins/static` - its `show rib static` rows give their table number to that key
- `internal/plugins/fib/kernel` - ownership per table and prefix; a second table for a prefix is a second route, never a move; `show fib kernel`, every report about a route, the drift check and the external-change event name the table
- `internal/core/mplsfib` - a forwarding row carries the table of a labeled route
- `internal/component/mpls` - its kernel reader lists the labeled routes of every route table, and `show mpls forwarding` declares the `table-id` column
- `internal/plugins/fib/vpp` - ownership per table and prefix for IP and labeled routes; every row of `show fib vpp`, and each labeled route of `show mpls forwarding`, names its table; the main table maps to the configured VPP table; the path's lookup table; SRv6 steering and its kept fallback per table, over a policy that looks up in the main table
- `internal/plugins/fib/dummy` - holds one route per table and prefix
- `internal/plugins/fib/p4` - refuses a route outside the main table
- `internal/plugins/kernel` - the route importer announces main-table routes only, by the preferred route of each prefix; it answers a replay request, withdraws what it announced before it stops, reads the table again after a start, a link change or lost events, and reports in `ze show doctor` and `ze show errors` when its routes can be out of date
- `internal/core/routewatch` - follows the main table on one netlink socket for each user, the importer and the router advertisement sender: its route events, the link changes that can drop routes with no event, and the reads of the table
- `internal/plugins/iface/ra` - the router advertisement sender takes the IPv6 default routes of a WAN from reads of the main table, and an event only calls for another read; a table it cannot read is a warning in `ze show doctor` (AC-39)
- `internal/core/rtproto` - the comment of `IsZe` says that the importer, and not the route watcher, skips the routes of Ze's own producers; no protocol number changes
- `pkg/plugin/sdk` - the comment of `RouteRemove` names the table as a part of the identity of a route; no signature changes
- `internal/core/networkinstance` - the one check of the valid route tables, beside `DefaultTableID`; it reads `iprule.VRFTables`
- `internal/component/config/yang/coreyang` - the typedef of a route table number in `ze-types`, which both RPC schemas already import
- `internal/core/ipc/yang` - the schema of the route RPCs: `table-id` on every entry, `next-hop-table-id` on a `route-install` entry
- `internal/test/plugins/fakefib` - the test plugin's `emit` command requires a table on both of its actions

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang` and `internal/component/sysrib/yang/ze-sysrib-api.yang` gain the table leaves; no RPC is added |
| YANG validation constraints | No | YANG cannot read `iprule.VRFTables`, and a range written there would be a second copy of the instance range. The table leaves are a plain `uint32` typedef of `internal/component/config/yang/coreyang/ze-types.yang`, which says in its description which Go check judges them |
| YANG custom validators | No | The Go check, in `internal/core/networkinstance`, runs at the RPC evaluator, at the route-view output validation and at the config verify of `fib-vpp`, which refuses a `table-id` inside `1000..1999` with its fix |
| CLI commands/flags | Yes | No command is added; `show rib` and its per-protocol forms gain the `limit` key `table-id` |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | Yes | `show rib \| limit table-id` completes the numbers of the tables that exist, from the enumeration of its value kind |
| Functional test for new RPC/API | Yes | `test/plugin/fib-vrf-table.ci` and the others of the Functional Tests table |
| Pipe completeness | N-A | `show rib` already routes through the pipe machinery |
| Env var registration | N-A | No environment variable |
| Doctor check for runtime dependencies | Yes | `kernel-route-import`, a runtime check of the `kernel` plugin: it reports that the importer cannot open its watch of the main table or cannot read a family (AC-36). `fib-vpp-srv6` gains `doctor-fib-vpp-srv6-former-table` (AC-38). The router advertisement sender needs no check of its own: while it cannot read the main table it keeps the warning `doctor-iface-ra-default-routes` on the report bus, which `ze show doctor` shows (AC-39). A VPP table that is missing is reported by the existing `fib-vpp-srv6` runtime check (AC-22) |
| Doctor code per problem class | Yes | A table-less entry reaching a FIB writer is logged under a code of that writer, registered beside its existing codes, runtime phase; the engine's batch refusal is answered to the plugin and needs none. The importer registers `doctor-kernel-routewatch-down`, `doctor-kernel-routes-unreadable` and `doctor-kernel-route-events-lost` (AC-36, AC-37), `fib-vpp` registers `doctor-fib-vpp-srv6-former-table` (AC-38), and the router advertisement sender registers `doctor-iface-ra-default-routes` (AC-39) |
| Prometheus counters/metrics | Yes | The Loc-RIB shard metrics gain the label `table`; no metric is renamed |
| BGP family surface (new SAFI / capability / attribute) | N-A | No family, capability or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/route-installation.md`: routes are table-addressed; `features/fib-dummy.md`: a main route is held in table `254`, and an entry that names no table is skipped; `docs/features/srv6.md`: steering per table, and the "Limitations" entry on several tables gives way to the rule that a Service SID is resolved in the main table, and to the limit of the Linux lookup ("Known Limitations" here). `docs/features/interfaces.md`, "Send loop": how the router advertisement sender learns the default routes, its limit and its warning (AC-39) |
| 2 | Config syntax changed? | Yes | `docs/guide/vpp.md`: `fib vpp table-id` refuses the instance range and names the VPP table of the main table; "SRv6 service routes" says which table each half uses and that every route names its table. In "Enabling FIB programming", the sentences on the limit of a kept MPLS record, with its recovery, go (AC-24), and the passage on SRv6 steering left in the old table says when Ze removes it and which prefixes keep it (AC-25). The description of `table-id` in `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang`: it names the VPP table of the main table and refuses the instance range, and its sentences on a retained MPLS route in another table that blocks every route change go, because AC-24 makes them false. The description of `doctor-fib-vpp-table-id-pending`, which `ze show diagnostic` prints (`tableIDCodeMeta` in `internal/plugins/fib/vpp/doctor_table.go`): its sentences on the case of a kept MPLS record go for the same reason. The rest of what the guide and that description say on `table-id` stays ("Documents departed from") |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`: the `table-id` limit key and the `other-tables-total` counter of `show rib`, the `table-id` of a `show fib kernel` row ("Other FIB Backends") and of every `show fib vpp` row, the `254` of a main row of `show fib dummy` ("FIB Dummy Commands"), the `table-id` of a `push` row in its `show mpls` section, and the `table-id` and the records of `dependents` in the `show rib nexthop` row. `docs/guide/vpp.md`, "Observing what VPP is doing": its `show fib vpp` row gains `table-id`. `docs/guide/mpls.md`: the `table-id` of a `push` row of `show mpls forwarding`. The columns come from `commandDecls` in `internal/plugins/fib/kernel/register.go` and from `internal/component/mpls/register.go`, which both gain `table-id`; `fib-vpp` declares it already. The prose of `show fib kernel` comes from `ze-fib-kernel-cmd.yang`, which names the table too. `docs/guide/command-catalogue.md` repeats both and is generated again. `docs/architecture/api/commands.md`: the key's value kind, and in "RIB Commands" the `other-tables-total` counter of the `show rib` answer and the `show rib nexthop` row. `docs/guide/cli.md`, "System RIB Commands": the `show rib` answer it writes out (`routes`, `routes-total`, `prefixes-total`, `routes-selected`) gains `other-tables-total`, its `show rib` row says that the bare command lists the main table, and its `show rib nexthop` row names the table of each next hop and of each dependent |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`: route-install, route-remove, route-view records |
| 5 | Plugin added/changed? | No | No plugin is added |
| 6 | Has a user guide page? | Yes | `docs/guide/plugins.md` (the route records, and the table of the `fib/external-change` event), `docs/guide/route-injection.md`, `docs/guide/health-checks.md` (each FIB writer's doctor code for a table-less entry, and the table in the `fib-sync-failure` subject and in the sweep and flush reports), `docs/guide/production-diagnostics.md`, "Dataplane Drift" (`fib-kernel` compares every route table, and how a finding names one), `docs/guide/redistribution.md` (which kernel routes the importer announces, and when it withdraws them), `docs/guide/vpp.md` (the warning about steering left in a former table, AC-38) |
| 7 | Wire format changed? | No | No protocol wire format; the plugin wire is row 8 |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/architecture/forked-route-install.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc9252.md`: the Section 5 sentence on a SID reachable through several tables, which is no numbered requirement, gets Ze's local policy, the main table. AC-39 rests on G-4 and G-5 of RFC 7084 and on Section 6.2.6 of RFC 4861; their summaries keep their text |
| 10 | Test infrastructure changed? | Yes | The harness does not change. The grammar of `fakefib` does, and its YANG and usage text are its only description. `docs/architecture/testing/interop.md`: the managed SRv6 probe uses tables 254, 1001 and 1002, and runs with `fib vpp table-id 7` |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | VRF is listed when Phase 3 makes it reachable from configuration |
| 12 | Internal architecture changed? | Yes | `docs/architecture/rib/unified-locrib.md`: the table set; "Authoritative selected views" (the `table` and `table-id` keys, and the two meanings of a null `table`, which the comments of `Core.Table` in `ribrows/row.go` and of `rowTableDefault` in the BGP rows repeat; and the six keys of a `show rib nexthop` row); the passage on `Reselect` in the distance table and the one that begins "`locrib.PublishPolicy` publishes a snapshot", which both re-judge every table (AC-20); "LDP label-binding decoration in sysrib", whose conditions gain the main table (AC-21); "Member Service SIDs participate in next-hop dependency tracking", which names the main table (AC-23). `docs/architecture/fib/fib-depth-4-srv6.md`: "VPP backend" (the mapping, the steering table, the missing-table refusal, no recovery of a table), "Ownership and restart" (the labeled fallback in any table, the former main table) and "Kernel backend" (one sentence: the encapsulation names no table, so the routing rules look the SID up, and what that means beside a rule). `docs/architecture/linux-limitations.md`, "Considered and left out": the lookup of an SRv6 packet by the routing rules, which is no entry because the kernel Ze ships can look it up in a named table and Ze does not ask it to. `docs/architecture/mpls/mpls-kernel.md`, "Label entries on VPP" (a path toward a gateway names the VPP table of main), and "Operator surface" (the tables each reader of `show mpls forwarding` lists, and the table in a `push` row). `docs/architecture/diagnostics/production-diagnostics.md`, "Dataplane drift" (`fib-kernel` compares every route table). `docs/architecture/plugin/plugin-relationships.md` (the table of the external-change event). `ai/digests/fib-programming.md` (the Loc-RIB per table, and the same event), `ai/digests/mpls-signaling.md` (the tables `show mpls forwarding` reads, and the table of a `push` row), `ai/digests/vpp-dataplane.md` (the mapping of a table, and ownership per table and prefix in `fib-vpp`). `docs/architecture/core-design.md` ("Which protocols insert, and what winning means": the Loc-RIB holds a store per table; "FIB Kernel": main is `254` only; "FIB VPP": the table of a change is mapped; "Kernel Route Redistribution" and "Shared Route Watcher": how the importer and the router advertisement sender follow the main table; "Facts": the routes Linux drops with no event), `docs/architecture/static-routes.md` (the reason a named table keeps the direct write, and the pointer to the spec that owns the table dimension), `docs/architecture/fib/fib-vpp-route-ownership.md` (the mapping, the sweep per table and prefix, and "A committed table-id waits for the next writer": the reasons that remain, and the finding without its special case for a kept MPLS record), `docs/architecture/doctor-and-health-checks.md` (the `fib-vpp-table-id` row loses the same case; the `kernel-route-import` row and the lost-events code are new), `internal/core/rib/README.md`, `internal/component/sysrib/README.md`, `internal/plugins/kernel/README.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` or the Loc-RIB telemetry section that lists the shard metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | The event keeps its name and gains fields |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/post-release/features/spec-vrf-2-route-tables.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every `route-install` example in `docs/plugin-development/` and `docs/guide/` gains `table-id` |
| 18 | Does a page written only for the website cover this area? | No | Searched for at implementation; VPP pages state that VPP is not supported in the first release |

### Public Pages

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/route-installation.md`, `features/fib-dummy.md`, `features/kernel-routes.md` | One winner for each prefix of each route table; a main route is held in table `254`; the importer takes main-table routes, follows the table, and withdraws when it stops | 4, 7, 8 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/command-reference.md`, `docs/guide/cli.md`, `docs/guide/vpp.md`, `docs/guide/mpls.md`, `docs/guide/health-checks.md`, `docs/guide/redistribution.md`, `docs/guide/production-diagnostics.md`, `docs/guide/plugins.md`, `docs/features/srv6.md`, `docs/features/interfaces.md`, `docs/features/plugins.md` | The keys `table-id` and `other-tables-total`; the refused range of `fib vpp table-id`; which kernel routes are imported; the table in a report, a drift finding and the external-change event; the table a Service SID is resolved in; how the Router Lifetime follows the default routes | 3, 4, 5, 7, 8, 9 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `grep` for `import kernel`, `kernel route`, `route table`, `show fib`, `show rib nexthop`, `route-install`, `fib vpp`, `Router Lifetime` and `external-change` over `website/**/*.md` finds no page of these four directories | - | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `grep` for `vrf` and `routing table`. `nos.md` compares VRFs an operator can configure, and this phase makes none reachable | - | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `bgp-redistribute`, `command-reference`, `external-plugins`, `fib`, `fib-dummy`, `fib-kernel`, `mpls`, `plugins`, `show-commands`, `sysrib` and `vpp` are the likely ones among 22 that name one of these commands. They were found by search and not read | The same facts as the pages above | wiki sync |

## Design presentation

### What changes

A route gains one more part of its address: the number of the route table it belongs to. The main table is `254` everywhere, and a route that names no table is refused. With that, the same prefix can be installed in several tables at once and each copy is selected, resolved, programmed and withdrawn on its own, on Linux and on VPP, whether the system RIB runs inside the daemon or as its own process. A router that uses only the main table keeps the same routes in the Linux kernel and in VPP, but for the VPP gateway lookup that item 5 corrects. Nothing an operator configures creates a second table yet: until Phase 3 the only way to reach one is a plugin that names it.

Such a router does behave differently in three other ways, whether or not a second table exists. The routes of other programs that Ze announces to its neighbours follow the kernel more closely. A home router stops calling itself a default router in cases it missed before. `ze show doctor` and `ze show errors` report faults that Ze kept to its log or did not notice. These changes joined the design while it was built and tested. Items 12 to 20 show them.

### Before and after

1. **The same prefix in two tables.** A plugin sends `10.0.0.0/8` for the main table through `eth1` and for table `1001` through `eth2`.
   - Before: the wire has no table, both land in the main table, and they compete as one route: the kernel holds a single `10.0.0.0/8`.
   - After: `ip route show table main 10.0.0.0/8` answers `10.0.0.0/8 dev eth1 proto 250` and `ip route show table 1001 10.0.0.0/8` answers `10.0.0.0/8 dev eth2 proto 250`. Withdrawing the second leaves the first untouched.

2. **A plugin that names no table.**
   - Before: the route is installed in the main table without a word.
   - After: the batch is refused: `route-install: route 10.0.0.0/8 names no route table` / `a route belongs to exactly one table, and Ze does not guess it` / `fix: add "table-id": 254 to the entry for the main table, or the number of the table it belongs to`.

3. **Next hop resolution.** Table `1001` holds `10.9.0.0/16 via 198.51.100.1`, and both tables hold a route to `198.51.100.0/24`, through different devices.
   - Before: one resolver, one answer: the main table's device.
   - After: the route leaves through the device of table `1001`'s own cover. With `"next-hop-table-id": 254` on the entry it leaves through the main table's.

4. **`show rib`.** The routes of example 1 are installed.
   - Before: every row reads `table: default`, and `show rib | limit table 1001` is refused, because `1001` is no table's name.
   - After: `show rib` lists the main table only: `10.0.0.0/8`, interface `eth1`, `table: default`. Its counters read `routes-total: 1`, `other-tables-total: 1`: one other table holds routes.
   - Which table: `show rib | limit table-id <Tab>` offers `254` and `1001`. A number that is no table's, such as `1002`, is refused and the refusal names the same two, so a wrong number never reads as an empty table.
   - `show rib | limit table-id 1001` lists `10.0.0.0/8`, interface `eth2`, `table: null`, `attributes.table-id: 1001`. The table has no name yet, so its name is null.
   - `table` keeps one meaning, the table's name, and `| limit table default` answers as today. When Phase 3 names the instance `red`, the same row reads `table: red` and keeps `table-id: 1001`; `| limit table red` and `| limit table-id 1001` list the same rows, and no script that used the number changes.
   - `show rib static` lists the routes static writes in every table, as today, and takes the same key.

5. **`fib vpp table-id`.**
   - Before: `table-id 7` sends Ze's routes to VPP table 7, but VPP looks a gateway given with no device up in its table 0.
   - After: the routes go to the same table, and such a gateway is looked up in table 7 too. The leaf names the VPP table of the main table; table `1001` goes to VPP table `1001`. `table-id 1500` is refused at commit: `fib vpp table-id 1500 is inside 1000..1999, the range of network instance tables` / `fix: choose a table below 1000 or above 1999`.

6. **A foreign route in another kernel table.** Another program runs `ip route add 10.7.0.0/16 dev eth3 table 1001`.
   - Before: Ze announces `10.7.0.0/16` to its redistribution consumers as a main-table kernel route, and its later removal withdraws a real main-table `10.7.0.0/16` announcement.
   - After: nothing is announced or withdrawn for it.

7. **After a restart.** Ze left routes in table `1001`, and no plugin announces them again. On VPP this needs `vpp external true`, because by default VPP stops with Ze and its routes go with it.
   - Before and after: they are removed after the sweep delay, because they carry Ze's own mark. Only the bookkeeping changes: a route re-announced in the main table no longer protects the same prefix in table `1001`.

8. **An SRv6 route on VPP.** `fib vpp table-id` is `7`. `10.4.0.0/16` carries the Service SID `2001:db8:5::1` in the main table and in table `1001`.
   - Before: a route that names no table is steered in VPP table 7, and one that names `254` would be steered in VPP table 254. A withdrawal that names no table removes the prefix from the one table that holds it, and is refused when two do.
   - After: the main route is steered in VPP table 7 and the other in VPP table 1001. Both packets are looked up in VPP table 7 once encapsulated, because the SID is reached through the main table. Each withdrawal names its table and removes that steering alone.
   - A SID that only table `1001` can reach does not count as reachable: the route is held back, as an unreachable SID is today.

9. **`show fib kernel` and a failure report.** The routes of example 1 are installed, then the kernel refuses an update of the one in table `1001`.
   - Before: a row holds a prefix and a next hop, and a failure report names the prefix, because one prefix is one route.
   - After: two rows show `10.0.0.0/8`, with `table-id: 254` and `table-id: 1001`. The `fib-sync-failure` warning names the prefix and table `1001`, and a success of the main route does not clear it. For a main-table route the warning reads as today.
   - `show system drift` compares both routes with the kernel. When the one in table `1001` is gone, the finding is `missing`, for `10.0.0.0/8 table 1001`. Today the check looks at the main table alone.

10. **Reading a null `table`.** `show rib` rows gain a second reason to read null.
   - Before: null means the route is in none of Ze's tables, such as a route a BMP feed reports.
   - After: look at `attributes.table-id`. `table: null` with `table-id: 1001` is a route in table 1001, which has no name yet. `table: null` with no `table-id` is a route in none of Ze's tables, as before.

11. **`show rib nexthop`.** `10.5.0.0/16` in the main table and `10.8.0.0/16` in table `1001` both go through `198.51.100.1`, looked up in the main table. `10.9.0.0/16` in table `1001` goes through the same address, looked up in table `1001`.
   - Before: one row for `198.51.100.1`, with the three prefixes under `dependents`.
   - After: two rows for `198.51.100.1`. The one with `table-id: 254` has the dependents `10.5.0.0/16` with `table-id: 254` and `10.8.0.0/16` with `table-id: 1001`. The one with `table-id: 1001` has `10.9.0.0/16` with `table-id: 1001`. Nothing is left out, and a script that reads `dependents` now reads the `prefix` of each record.

**Items 12 to 20 joined the design while it was built and tested.** Each names its acceptance criterion. Thomas approved the design that holds them on 2026-12-22, recorded in `9582dba34e`.

Items 12 to 18 are about the kernel route importer, the part of Ze that takes routes another program put in the Linux main table and hands them to redistribution. In each of them the configuration holds `redistribute { destination bgp { import kernel; } }`, so BGP announces those routes to its neighbours.

12. **The importer is removed from the configuration, then added again (AC-31).** Another program put `10.7.0.0/16` in the main table, and BGP announces it. A reload removes the `kernel` block, and a later reload adds it again.
   - Before: the importer went on running after the first reload, so the neighbours kept a route the operator had asked Ze to stop importing.
   - After: the first reload withdraws `10.7.0.0/16` from the neighbours. The second announces it again, because a new importer reads the routes the kernel already holds.

13. **A BGP neighbour that comes up late (AC-32).** Ze imported `10.7.0.0/16`, and ten minutes later a new BGP neighbour comes up.
   - Before: the neighbour never learned the route, because the importer announced a route only when it changed.
   - After: the neighbour gets the route, with the next hop and metric Ze announced last. A route that has gone in the meantime is not sent.

14. **An IPv6 route that serves one source only (AC-33).** Another program runs `ip -6 route add 2001:db8:7::/48 from 2001:db8:1::/48 dev eth3`. Linux uses this route only for packets that come from `2001:db8:1::/48`.
   - Before: Ze announced `2001:db8:7::/48` as a route for every packet, and drew in traffic that Linux would not send that way.
   - After: Ze does not announce it. The same route without `from` is announced, and removing the route with `from` leaves it announced.

15. **Two routes to one prefix (AC-34).** The main table holds `10.7.0.0/16` twice: through `192.0.2.1` with metric 100, and through `198.51.100.1` with metric 200. Linux uses the one with the lower metric.
   - Before: Ze announced whichever changed last. When the route with metric 100 was removed, Ze withdrew the prefix, although Linux still forwarded it through the other.
   - After: Ze announces the route with metric 100. When it is removed, Ze announces the other in its place, and it withdraws the prefix when that one goes too.

16. **A link goes down and Linux says nothing about its routes (AC-35).** `10.7.0.0/16` goes through `eth3`, and `eth3` goes down. Linux drops the IPv4 route, and does not tell programs that the route is gone.
   - Before: the neighbours kept the route, and sent traffic that Ze could not deliver.
   - After: Ze sees that the link changed and reads the table again. When two reads in a row do not find the route, Ze withdraws it. With a small table this takes about two seconds.

17. **Ze cannot read the main table (AC-36).** Linux refuses to open the connection Ze needs, for example because too many files are open.
   - Before: a log line said so, `ze show doctor` said nothing, and after a few failed attempts Ze stopped trying.
   - After: `ze show doctor` reports the error `doctor-kernel-routewatch-down`: `Ze cannot follow the main routing table of the kernel, so the IPv4 and IPv6 routes it imports can be out of date since` the time it began, with the cause and a fix. When only the IPv6 routes cannot be read, it reports the warning `doctor-kernel-routes-unreadable` for IPv6. Ze keeps the routes it announced, tries again by itself, and the report goes once a read succeeds. When the importer does not run at all, the check says that, and never answers that all is well.

18. **Linux drops messages about route changes (AC-37).** Many routes change at once, and Linux discards some of the messages meant for Ze.
   - Before: Ze listed the routes again and so learned the new ones, but it never compared the list with what it had announced. A route that went while messages were lost stayed announced. Only the log mentioned the loss.
   - After: Ze reads the whole main table again by itself. `ze show errors` lists `doctor-kernel-route-events-lost`, at most once in ten minutes. `ze show doctor` lists that event once too, as history, under the check `recent-events`. The importer's own check, `kernel-route-import`, has no finding for it, because the operator has nothing to repair.
   - One limit stays: while IPv6 routes are removed during every read, no read is complete, so an IPv6 route that went without a message stays announced ("Known Limitations").

19. **SRv6 steering left in the old VPP table (AC-38).** SRv6 steering is the VPP entry that sends the packets of a prefix through an SRv6 path. Ze steers `10.4.0.0/16` in VPP table 0. The operator sets `fib vpp table-id 7` and restarts Ze while VPP keeps running, which needs `vpp external true`, and no routing protocol announces the prefix again.
   - Before: the entry stayed in table 0, VPP went on using it, and no report named the prefix.
   - After: the entry still stays, because Ze cannot tell whether the route will come back. From 30 seconds after Ze connects to VPP, `ze show doctor` warns under `doctor-fib-vpp-srv6-former-table`. The warning names `10.4.0.0/16` and table 0, and its fix has two steps: `vppctl sr steer del l3 10.4.0.0/16 fib-table 0`, then a restart of Ze (`sudo systemctl restart ze` when Ze runs as a system service). The command removes the entry from VPP, but Ze keeps its own record of the entry, so the warning stays until the restart, when Ze compares its records with VPP and forgets this one. If the route is announced after all, Ze moves the entry to table 7 and the warning goes.

20. **A home router whose provider goes away (AC-39).** A LAN takes its IPv6 prefix from the provider (`ipv6 delegated-prefix pppoe0`). Ze tells the hosts of that LAN, in messages called router advertisements, how long they may use it as their default router: the Router Lifetime, here 1800 seconds. RFC 7084 asks for a Router Lifetime of 0, which means "do not use me", as soon as the router has no default route through the provider.
   - Before: Ze listed its default routes once and then relied on messages from Linux. When the last default route went without a message reaching Ze, Ze went on advertising 1800 seconds, and the hosts kept sending it traffic that it could not deliver.
   - After: a message from Linux only makes Ze read the routes again, and so do lost messages, and a link change when Linux is set to say nothing about the IPv6 routes it drops. Once a read finds no default route through the provider, Ze advertises a Router Lifetime of 0 ahead of its schedule, though never less than 3 seconds after its last advertisement, as RFC 4861 asks.
   - A default route that serves one source only, as in item 14, no longer counts. With only such a route, Ze advertises 0 from the start.
   - While Ze cannot read the routes, `ze show doctor` warns under `doctor-iface-ra-default-routes`, with the cause, and Ze tries again by itself.
   - Two limits stay, both while many other IPv6 routes are being removed, because a read can then miss a route that is still there ("Known Limitations"). Each lasts until a read is complete. First, Ze can keep counting a default route that went without a message. Second, when a provider link had two default routes and lost one, Ze can count it as having none. It then advertises 0, and the hosts stop using a router that still works, until Ze counts the second route again.
   - The Go tests prove two halves apart: what Ze counts, and what it then advertises. One scenario with a real PPPoE server and a real host, `pppoe-dhcpv6-pd-ze-client`, joins them for a default route lost with its PPPoE session, as far as the message on the LAN. None joins them for a route that serves one source only.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| One Loc-RIB whose outer map is keyed by table and family, with a table argument on every operation (the umbrella's wording) | Every in-process producer and several hundred test call sites change to pass a constant, on the full-table BGP path, and an integer argument can still be zero. A store per table leaves the insert path untouched and makes a table-less write impossible in process. Offered as choice C-1 |
| A Service SID resolved in the route's own table, or in its next-hop table | The check would accept a SID the encapsulated packet cannot reach: VPP looks that packet up in the policy's table, and Linux by routing rules that end in main. A policy per table would be needed on VPP, and an encapsulation that names a table on Linux |
| Naming the main table in the Linux encapsulation, which Linux 7.3 can read | It would lift a limit that exists today and that tables do not add to: on Ze's kernel the encapsulated packet has no ingress device, so the table of its route has no part in the lookup. It costs much more than one attribute. The netlink library neither writes nor reads it, so `fib-kernel` would need an encapsulation of its own, and the kernel compares the table on an IPv4 delete, so the delete of a superseded priority would miss its route with no error. An older kernel ignores the table in silence, so Ze would owe a new kind of kernel capability, one with no `CONFIG_` symbol. The limit is stated instead |
| Judging a former main table by its number, outside `1000..1999` | A Ze older than this phase accepted `fib vpp table-id 1500`. Its steering would stay in VPP table 1500 and capture the prefix for instance table `1500` |
| Keeping the search for the table of an SRv6 withdrawal that names none | It is a guess, it already fails when two tables hold the prefix, and every sender names its table after this phase |
| Keeping the refusal of a labeled fallback outside the configured table | It would withhold a labeled route in table `1001` only when the prefix had been an SRv6 route before |
| The table inside the path key | The two routes would still share one path group and compete; the umbrella rules it out |
| `0` as the main table inside Ze, `254` on the wire | Two spellings need a conversion at every boundary, and the zero value of a forgotten field would read as the main table: the silent default this phase removes |
| The refusal of a missing table in the commit that adds the field | Twenty-six fixture files and the interop helper would be refused, and each refused sender loses every route when its sink closes the connection |
| `show rib \| limit table` taking a name or a number | One key with two meanings. An operator may name a table with digits, and the value a row prints in `table` would change from a number to a name at Phase 3, under every script that read it |
| Bare `show rib` listing every table | The same prefix would appear once per table in the answer an operator reads for the router's own routes, and the umbrella keeps a bare command on the default instance |
| A view that lists the tables and their totals | A larger change for the same answer: the counter says that other tables hold routes and completion names them |
| The table range written in YANG as well as in Go | A second copy of `iprule.VRFTables`, which YANG cannot read |
| Sweeping only the tables of configured instances | An instance removed while Ze was down would leave its routes forwarding for ever |
| Removing `fib vpp table-id` | A documented setting would stop working, for no gain |
| Passing other tables' kernel routes through the importer with a table tag | No consumer can use them before per-instance redistribution exists in Phase 6, and every consumer would have to filter them out today. The umbrella asks for this one: choice C-4 |

### Documents departed from

none

Each page below stated the old design when Thomas approved this one on 2026-12-22. Each states the new design now, so its rows in "Design documents" read `agrees`. The list stays as the record of what changed: "Before" quotes the page of that time.

- `docs/architecture/rib/unified-locrib.md`, "The decisions", "keyed by (family, prefix) and carries no table". Before: the page says the Loc-RIB store is keyed by family and prefix, so a static route enters only when it is in the main table. After: the page says the Loc-RIB is a set of stores, one per route table, that a route names its table, and that a static route in an operator-named table still keeps its direct write because such a table has one writer and belongs to no instance.
- `docs/architecture/rib/unified-locrib.md`, "Authoritative selected views", "`table` is always `default`". Before: every `show rib` row reads `default`. After: the page says that `table` is the table's name, `default` for the main table and null for a table with no name, that `attributes.table-id` holds the number of a table other than main, that bare `show rib` answers the main table and counts the others, and that `| limit table-id` selects one.
- `docs/architecture/static-routes.md`, "The Loc-RIB is keyed by (family, prefix) and carries no table". Before: the page gives this as the first reason a static route in a named table keeps its direct kernel write. After: the page says the Loc-RIB holds a store per table, and keeps the second reason alone: such a table has exactly one writer and belongs to no instance, so there is nothing to select. The page also gives "the table dimension" and the production of `BestChangeEntry.TableID` to `spec-fib-nexthop-objects-vpp-metric.md`; after this work it names the Loc-RIB per table instead, because the umbrella moved that ownership to this spec.
- `docs/architecture/core-design.md`, "System RIB", the paragraph "Which protocols insert, and what winning means", "because the Loc-RIB is keyed by (family, prefix) and carries no table". Before and after: as for `static-routes.md`, which this passage cites.
- `docs/architecture/core-design.md`, "FIB Kernel", "a producer may name it as 0 or 254 (sysrib accepts both)". Before: two spellings of the main table are accepted, and `fib-kernel` turns `254` into `0` to compare them. After: the page says a producer names the main table as `254`, that `0` is refused, and that `fib-kernel` compares the number as the kernel lists it.
- `docs/architecture/fib/fib-depth-4-srv6.md`, "VPP backend", "A route's nonzero table override selects only its destination steering table." Before: a route may name no table, which means the configured one, and any other number is used as it is, `254` included. After: the page says every route names its table, that `254` is steered in the VPP table `fib vpp table-id` names and an instance table in the VPP table of its number, that any other number is refused, that the policy keeps the VPP table of main for the outer lookup, and that Ze asks VPP whether the steering table exists.
- `docs/architecture/fib/fib-depth-4-srv6.md`, "VPP backend", "A zero-table withdrawal can recover a uniquely owned prefix's table." Before: a withdrawal that names no table removes the prefix from the one table that holds it, and is refused when several do. After: the page says a withdrawal names its table and one that names none is skipped and logged. It also says what the recovery did besides: after a change of `fib vpp table-id`, the next main-table change of a prefix removes the steering and the fallback that prefix has in the previous VPP table. Each record names its route table for that, and a record that names none belongs to main.
- `docs/architecture/fib/fib-depth-4-srv6.md`, "Ownership and restart", "The existing MPLS backend supports only its configured table; a transition or restored MPLS fallback requiring another configured table is refused." Before: a labeled route kept beside steering must be in the configured table, and a restored one that is not stops every route change. After: the page says a labeled fallback is installed, restored and removed in the table its record names, like a plain one.
- `docs/features/srv6.md`, "Limitations", "awaits VRF forwarding-table plumbing". Before: the page says Ze does not yet choose among several tables that reach a Service SID. After: the page says the main table is chosen, for a route of any table, and that on Linux a routing rule which matches the encapsulated packet can still send it elsewhere. What the entry said on `ignore true` is an entry of its own. The page's sentence on "a nonzero per-route table override" changes as in `fib-depth-4-srv6.md`.
- `docs/guide/vpp.md`, "SRv6 service routes", "A nonzero per-route table override selects destination steering, not the underlay table." Before and after: as for `fib-depth-4-srv6.md`, "VPP backend".
- `docs/architecture/core-design.md`, "FIB VPP", "uses per-change table ID". Before: the number of the change is the VPP table, and a change with none goes to the configured table. After: the page says the number is mapped, `254` to the configured VPP table and an instance table to the VPP table of its number.
- `docs/architecture/testing/interop.md`, "Real VPP SRv6 service-route proof", "for the same prefix in tenant tables 10 and 20". Before: the managed SRv6 probe publishes entries for tables 10 and 20, and names no table for main. After: the page says tables 1001 and 1002, and `254` for main. The probe runs with `fib vpp table-id 7`, where it ran with table 0, so it now also proves that VPP looks the outer packet up in the table Ze names.
- `docs/architecture/rib/unified-locrib.md`, "The decisions", "publishes a snapshot and calls `Reselect` on the process-wide RIB". Before: a new import policy, like a new distance, re-judges the paths of the one Loc-RIB. After: the page says it re-judges the paths of every table's Loc-RIB.
- `docs/architecture/rib/unified-locrib.md`, "The decisions", "the path has no existing `Labels` or `SRv6SID`, and the advertising peer's next hops contain the path's resolved `NextHop`". Before: those conditions decide whether a route takes an LDP label. After: the page adds that the route is in the main table, because LDP runs in the default instance only.
- `docs/architecture/rib/unified-locrib.md`, "Authoritative selected views", "Every row writes all five keys". Before: a row of `show rib nexthop` has five keys, and `dependents` is a list of prefixes. After: the page says a row has six, that `table-id` is the table the next hop is looked up in, and that each dependent is a record of its `prefix` and its own `table-id`. The rule on a null direct next hop and metric stays.
- `docs/architecture/api/commands.md`, "RIB Commands", "resolve, and dependents, the prefixes that use it, in prefix order". Before and after: as for the previous entry.
- `docs/architecture/fib/fib-vpp-route-ownership.md`, "A committed table-id waits for the next writer" (another session's uncommitted edit, read in the working tree on 2026-12-22): the four sentences the `departs` rows quote. The example: `10.4.0.0/16` is steered in VPP table 0, with the record of a labeled route it replaced, then `fib vpp table-id` goes from `0` to `7` and Ze restarts. The steering outlives that restart only when VPP keeps running, which needs `vpp external true`, and VPP must hold table 7. Before: the steering stays in table 0, Ze refuses the record, and VPP receives no route change at all. After: Ze restores the record in table 0, and it blocks no other route. When the main route `10.4.0.0/16` is announced, Ze steers it in table 7, then removes the steering and the labeled route from table 0. The finding and its description, which `ze show diagnostic doctor-fib-vpp-table-id-pending` prints, lose the case of a kept MPLS record, and the rest of both stays. The page keeps its rule that a commit opens no writer, on the reasons that remain: steering of a prefix no message names stays in the old table, and an apply has one second while a new writer can wait for VPP. It also says that a writer programs one VPP table for the main table, and one for each instance table a route names.
- `docs/architecture/doctor-and-health-checks.md`, "The runtime phase: checks only the daemon runs", the row of `fib-vpp-table-id` (another session's uncommitted edit, read in the working tree on 2026-12-22). Before: in the example above the check's fix is the command that sets `table-id` to `0` again. After: the row loses that clause, and the rest of it stays.
- `docs/guide/vpp.md`, "Enabling FIB programming" (another session's uncommitted edit, read in the working tree on 2026-12-22): "It does not remove the SRv6 steering entries Ze left there." and "Ze refuses to restore its SRv6 state, and it blocks every route change to VPP." Before: in the example above the guide says that Ze leaves the steering in table 0 and blocks every route change, and how to recover. After: it says that the next change of each main-table route removes that prefix's steering from the old table, and that steering of a prefix with no route any more stays. Its `vppctl show sr steering-policies` is then for such a prefix only. The limit of a kept MPLS record and its recovery go, with the two sentences that point to it. The rest of what the guide says on `table-id` stays.

### Choices for Thomas

**Each option (a) asks Thomas to change something the umbrella records as already agreed with him.** The umbrella heads its decision table "agreed with owner", and for each of these four that table says what option (b) says. Option (b) keeps the agreement, and this spec then changes to follow it. Option (a) replaces the agreement, and the umbrella's row is then rewritten. The recommendations are the design agent's, not Thomas's.

| # | Choice | What the umbrella's agreed table says | Options | Decision |
|---|--------|---------------------------------------|---------|----------|
| C-1 | The shape of the Loc-RIB | One store keyed by table and family, with the table passed to every operation | (a) recommended: one Loc-RIB per table, held in a table set. Producers and the insert path are not touched, and an in-process producer cannot forget the table; (b) the umbrella's: one store with the composite key, every producer and its tests edited | Thomas, 2026-12-22, approving this design in his own terminal "with the recommended option for all four choices": option (a) |
| C-2 | When `inject-wire-route` and `route-metrics` carry a table | In Phase 2, with the other route RPCs | (a) recommended: in Phase 4, with per-instance BGP. Only the BGP RIB uses them, and it has one instance until then. Meanwhile both answer for the main table, and `route-metrics` refuses another; (b) the umbrella's: in Phase 2, with no table but main to name | Thomas, 2026-12-22, in the same approval: option (a) |
| C-3 | Which VPP table the main table is | Always VPP table 0 | (a) recommended: the one `fib vpp table-id` names, 0 by default, so the documented setting keeps working. A value inside `1000..1999` is refused; (b) the umbrella's: always 0. The setting then has nothing left to say, so it is removed; the umbrella does not mention it | Thomas, 2026-12-22, in the same approval: option (a) |
| C-4 | Kernel routes that another program puts in a table other than main | Imported, carrying their table. The umbrella's AC-5 asks the same | (a) recommended: not imported until Phase 6. No consumer can use them before redistribution runs per instance, and announcing them today as main-table routes is the defect this phase fixes; (b) the umbrella's: imported in Phase 2 with their table, which adds a table to the `(kernel, route-change)` event and makes every consumer of today skip the other tables | Thomas, 2026-12-22, in the same approval: option (a) |

Not asked, because a source already answers:

| Question | Answer | Source |
|----------|--------|--------|
| Which tables the stale sweep lists | Every table that holds a route with Ze's own mark | `docs/architecture/fib/fib-vpp-route-ownership.md`, "The sweep": the writer "lists every route under its source in every IPv4 and IPv6 table"; `docs/architecture/core-design.md`, "FIB Kernel", for the kernel |
| Which phase owns the static `next-table` path | Phase 6 | The umbrella's static `next-table` row (owner choice, 2026-12-21) and its Phase 6 row |
| When VPP uses a path's `table_id` | Only when the path names no interface | `docs/architecture/fib/fib-vpp-route-ownership.md`, "Facts" |
| In which table a Service SID is resolved | The main table, for a route of any table | RFC 9252 Section 5: "local policy is used to determine which table to use". Ze's policy is already written: `docs/architecture/fib/fib-depth-4-srv6.md`, "VPP backend", "Ze uses the VPP table of the main route table, the one `fib vpp table-id` names, for every new policy", and the BGP check asks the main table |

## Implementation Steps

Each phase is one work package of about sixty tool calls, one commit, and leaves the tree with no refused producer.

1. **Phase: Wiring (MANDATORY FIRST)** -- write the failing tests of the Wiring Test table and `TestKernelImporterAnnouncesMainTableOnly`
   - Depends: none
   - Verify: each fails for the missing behaviour, and the importer test is red on today's code
2. **Phase: The table set** -- the per-table Loc-RIB, the set-level accessor and subscription, the table on a change, the next-hop table on a path, the metric label
   - Depends: 1
   - Tests: `TestTableSet*`, `TestReselectReachesEveryTable`, `TestLocRIBInsertNoChainZeroAlloc`, the insert benchmark before and after
   - Verify: no producer file changes; every existing Loc-RIB test passes untouched
3. **Phase: `fib-kernel` per table** -- ownership by table and prefix, the move and the table lists removed, `254` and the absent table both read as main until phase 8, the table named by `show fib kernel`, every report, the drift check and the external-change event; the table of a `show mpls forwarding` row, and its kernel reader. The case of `TestFIBKernelDriftClean` that pins a route outside main as ignored is replaced under `ze-test-judge`
   - Depends: 1. Serialised with `spec-fib-nexthop-objects-vpp-metric.md`
   - Tests: `TestKernel*` but the importer's; the tests that pin the move are replaced under `ze-test-judge`
   - Senders: `fakefib`, its YANG, its unit tests and its emitted lines name a table, and `fib-srv6-kernel.ci` reads the kernel (`TestRunEmitRefusesAMissingTable`); every entry in the tests of `fib/kernel` names one
4. **Phase: `fib-vpp`, `fib-dummy`, `fib-p4` per table** -- labeled routes by table and prefix, the main-table mapping, SRv6 steering and its kept fallback per table with the check that the table exists and the clean-up of a former main table, the lookup table of a path with no device, the verify that refuses `fib vpp table-id` inside the instance range, `254` and the absent table both read as main until phase 8
   - Depends: 1. Parallel with 3, but for the table of a `show mpls forwarding` row, which phase 3 adds to `internal/core/mplsfib`
   - Tests: `TestVPP*` but `TestVPPSRv6WithdrawalWithoutTableIsSkipped`, `TestDummy*`, `TestP4*`; the managed SRv6 probe moves to tables 1001 and 1002. The search for the table of a withdrawal that names none stayed until phase 8, because until then such a withdrawal could still arrive
   - Senders: every entry in the tests of `fib/vpp`, `fib/dummy` and `fib/p4` names a table, but in the tests that pinned that search, which phase 8 replaced
5. **Phase: The system RIB per table** -- keys, a resolver per table, the Service SID in the main table's, cascade, publication order, ledger, `show rib` with its `table-id` key and `other-tables-total` counter; every published entry names its table; route-view carries it in both codecs
   - Depends: 2, 3, 4 (a writer must understand `254` before it is published)
   - Tests: `TestSysRIB*`, `TestRouteView*`, `TestShowRIB*`, `TestTableIDKind*`, `TestStaticRowsAnswerTableID`, `TestProtocolRowsAnswerTableID`, `TestTableNullTellsNoNameFromNoTable`, `TestLDPBindingDecoratesMainTableOnly`, `TestInstanceTableRangeMatchesVRFTables`
   - Senders and readers: every published and route-view entry in the tests of `sysrib`, `pkg/plugin/rpc` and `pkg/plugin/sdk`, and every entry a system RIB fixture waits for, names a table; `requireZeNextHopResolved` reads the records of `dependents`
6. **Phase: Table-addressed route RPCs** -- the wire fields and their YANG, the sink, dispatch, ownership and disconnect per table, the codemod that makes every in-tree sender name `254`, and, in the same commit, the refusal of a table-less or invalid entry
   - Depends: 2, 5
   - Tests: `TestSink*`, `TestRouteInstall*`, `TestRouteRemove*`, `TestDisconnect*`, `TestRouteMetricsRefusesOtherTable`, `TestEveryInTreeRouteSenderNamesATable`
7. **Phase: The kernel importer** -- main-table routes only. Added while the phase was built: the withdrawal at stop, the answer to a replay, every route of a prefix, the reads of the table, and the reports (AC-31 to AC-37)
   - Depends: 1. Parallel with 2 to 6
   - Tests: `TestKernelImporterAnnouncesMainTableOnly`, `kernel-import-main-only.ci`; the events in `kernel_test.go` name `254`. For the addition, the tests that the Unit Tests table lists for AC-31 to AC-37
8. **Phase: Closing the zero, and the proofs** -- the FIB writers and the route-view output validation stop reading an absent table as main; `fib-vpp` stops searching for the table of a withdrawal that names none, and the tests that pin the search are replaced under `ze-test-judge`; the functional tests; every page of the Documentation checklist
   - Depends: 5, 6
   - Tests: `TestFIBWritersRefuseTablelessEntry`, `TestVPPSRv6WithdrawalWithoutTableIsSkipped`, `TestRouteViewOutputRefusesInvalidTable`, `TestEveryInTreeRouteSenderNamesATable` over the route install and remove entries, `TestEveryInTreeForwardingEntryNamesATable` over the forwarding entries outside `_test.go` files, every `.ci` of the plan, written through `/ze-test`
9. **Phase: The default routes of the router advertisement sender** (added while the phase was built) -- the sender takes the IPv6 default routes of a WAN from reads of the main table, leaves out one limited to a source prefix, and warns while it cannot read them (AC-39)
   - Depends: 7, for `MainTable` in `internal/core/routewatch`
   - Tests: `TestWANDefault*`, `TestRFC7084*`, `TestIntegration_WatchDefaultRoutesFollowsTheKernel`, and the interop scenario `pppoe-dhcpv6-pd-ze-client`

### Progress (2026-12-24)

"Landed" means committed on `main`, and does not say that a test passed. A row says which tests passed. The Linux runs are of 2026-12-22 unless a row says otherwise. They ran on Linux 7.3 in a guest, on commit `27f18b197c` unless a row names another. The record of the two disconnect tests names no commit.

A closing round followed on 2026-12-24. The packages this spec names passed on the Mac, and the kernel ones natively on Linux 7.4. Of 52 daemon tests of VRF and interfaces, 51 passed on Linux 7.4 at `9883644f2b`, and the other one, `kernel-import-events-lost` (AC-37), passed there at `45ad47105b` after its correction. On a real VPP v26.06, `fib-vrf-table` passed at `45ad47105b` and `48f7ee30b9`, and `mpls-label-pop`, `fib-ecmp` and `fib-stale-sweep` at `48f7ee30b9`. `TestVPPSRv6ServiceRoute` passed on a real VPP at `fb3570a7ff`, and `ipv4-fib` and `mpls-fib` passed three times out of three at `26f675b652`.

| Phase | State | What exists | What is missing |
|-------|-------|-------------|-----------------|
| 1. Wiring | Landed | `TestKernelImporterAnnouncesMainTableOnly` landed. Each `.ci` file of the Wiring Test table is in `test/` and passed. The managed SRv6 probe, the last row of that table, passed on a real VPP at `fb3570a7ff`, 2026-12-24 | - |
| 2. The table set | Landed, `957949c8d0` | `locrib.TableSet` holds one Loc-RIB per table. Each change and each shard metric names its table. The insert benchmark ran on 2026-12-24 on the Mac, 40 rounds in alternating order, before and after the change. `BenchmarkLocribInsert` went from a median of 462.4 ns to 426.7 ns, `BenchmarkLocribInsertForwardHandle` from 459.1 ns to 396.9 ns, both with 0 allocations before and after (AC-12, A-5) | - |
| 3. `fib-kernel` per table | Landed, `45a76a93b1` and `78f9aa0ff6` | Ownership, reports, drift check and external-change event by table and prefix. The table of a `show mpls forwarding` row. `fakefib` names a table. Unit tests passed on macOS. On Linux, as root, 276 tests of `internal/plugins/fib/kernel` and 10 of `internal/component/mpls` passed, and so did `forked-route-install-kernel`, `fib-table`, `fib-blackhole` and `fib-mpls-kernel`. The changed `fib-srv6-kernel` passed on Linux 7.4 at `45ad47105b`, 2026-12-24 | - |
| 4. `fib-vpp`, `fib-dummy`, `fib-p4` per table | Landed, `fe0ba4c4f3` | `vppChangeOf` maps each route table to a VPP table once. SRv6 steering and its fallback record their route table. `fib-dummy` holds routes by table and prefix. `fib-p4` refuses a route of another table. `ze show doctor` lists each route refused for its table. Unit tests passed on macOS. The scenario `fib-vrf-table` and the managed SRv6 probe passed on a real VPP, 2026-12-24 | - |
| 5. The system RIB per table | Landed, `7161846771` | A resolver per table, the Service SID in the main table, the table on every published entry and in route-view, `limit table-id` with its completion. Unit tests passed on macOS. The functional proofs below ran it in both placements. With FRR and BIRD, `bgp-recursive-nh-frr`, `bgp-ecmp-frr` and `bgp-igp-cost-bird` passed on 2026-12-24 | - |
| 6. Table-addressed route RPCs | Landed, `70583160a9` | `route-install` and `route-remove` name a table, and `route-install` can name a next-hop table. The engine refuses a batch that holds an entry with a missing or invalid table. A route belongs to the plugin that installed it last, and a disconnect withdraws a plugin's routes from every table. Every sender in the tree names a table. Unit tests passed on macOS. The functional proofs below ran it on Linux, the disconnect included | - |
| 7. The kernel importer | Landed, `ddb8dc3c33`, `f284a1996f` and the rework `e81ae1997b` | It imports the main table only, answers a replay and follows the table as "Design Insights" says. The runtime doctor check `kernel-route-import` reports when it cannot. Unit tests passed on macOS. On Linux, as root, 70 tests of `internal/plugins/kernel` passed and 1 failed, and 26 of `internal/core/routewatch` passed and 1 failed. Both failures were the tests': they wrote `net.ipv6.route.skip_notify_on_dev_down`, which Linux hides from a user namespace. `9a74c0e14f` fixes them, and on that commit all 71 and all 27 passed. `kernel-import-reload.ci` proves AC-31 in a running daemon, and `kernel-import-events-lost.ci` AC-37 | No `.ci` test covers AC-33: none adds an IPv6 route with a source prefix to a real kernel |
| 8. Closing the zero, and the proofs | Landed, `9300e787aa` and `657aafa62c` | The four FIB writers and the output validation refuse an entry with no table, a withdrawal included, and `fib-vpp` searches for no table. Unit tests passed on macOS. The `.ci` files listed next are in `test/`. The managed SRv6 probe passed on a real VPP, 2026-12-24 | - |
| 9. The default routes of the router advertisement sender | Landed, `660133df42` | `defaultsFollower` takes the routes from reads of the main table, and `ze show doctor` warns while it cannot read them. Unit tests passed on macOS. On Linux, as root, the 45 tests of the integration package of `internal/plugins/iface/ra` passed | The interop scenario `pppoe-dhcpv6-pd-ze-client` passed on 2026-12-24. `TestIntegration_WANDefaultRouteLimitedToASourceDoesNotCount`, from a default route limited to a source prefix to the advertisement on the wire, has no run: it skips on Ze's kernel, which has no `CONFIG_IPV6_SUBTREES` |

**Functional proofs (phase 8).** Each `.ci` file below is in `test/`, and none is left under `test/draft/`.

| Test | Criteria | Landed in | State |
|------|----------|-----------|-------|
| `plugin/forked-route-install-no-table.ci` | AC-6, AC-7 | `8f7a8a4cca` | Passed on macOS |
| `plugin/fib-dummy-vrf-table.ci` | AC-15 | `8f7a8a4cca` | Passed on macOS |
| `plugin/show-rib-table-id-forked.ci` | AC-18 in part, and assumption A-3 | `8f7a8a4cca` | Passed on macOS |
| `plugin/show-rib-table-id-completion.ci` | The completion of AC-18 | `8f7a8a4cca` | Passed on macOS |
| `plugin/forked-route-disconnect-tables.ci` | AC-5 | `6d2e77e490` | Passed on Linux, and in 80 runs under load. Red when the disconnect withdraws from table `254` only |
| `plugin/forked-route-disconnect-tables-forked-rib.ci` | AC-8 for AC-5 | `6d2e77e490` | The same results |
| `plugin/fib-vrf-table.ci` | AC-1, AC-2, AC-18 without its completion, AC-19 | `27f18b197c` | Passed on Linux, one run. Two checks were added later, the emptied table and the refusal of `\| limit table 1001`. With them it passed on Linux 7.4 at `ab22bb3971`, 2026-12-24 |
| `plugin/fib-vrf-table-forked.ci` | AC-8 for the same criteria | `27f18b197c` | Passed on Linux, one run. With the same two later checks it passed on Linux 7.4 at `ab22bb3971`, 2026-12-24 |
| `plugin/fib-vrf-nexthop-table.ci` | AC-3, and the kernel route of AC-4. It does not prove that the published entry names next-hop table `254` | `27f18b197c` | Passed on Linux, one run |
| `plugin/fib-vrf-nexthop-table-forked.ci` | AC-8 for the same criteria | `27f18b197c` | Passed on Linux, one run |
| `plugin/fib-vrf-table-sweep.ci` | AC-10 on the kernel | `27f18b197c` | Passed on Linux, one run |
| `plugin/kernel-import-main-only.ci` | AC-11 | `27f18b197c` | Passed on Linux, one run |
| `vpp/vpp-fib-vrf-table.ci` | AC-9 against the VPP stub | `27f18b197c` | Passed on Linux, one run |
| `plugin/kernel-import-reload.ci` | AC-31, but for an event that arrives during the stop, which two unit tests cover | `14696414ab` | Passed on Linux 7.4 at `9883644f2b`, 2026-12-24 |
| `plugin/kernel-import-events-lost.ci` | AC-37 | `14696414ab`, corrected in `d06180d19b` | Passed on Linux 7.4 at `45ad47105b`, 2026-12-24. At `9883644f2b` both losses were recovered, and the last step failed because the test wanted no row in `ze show doctor` |

The last runs, of 2026-12-24. The independent review of that day is in "Review Gate":

| Run | What it covers | Result |
|-----|----------------|--------|
| `./le job run label vpp-srv6 command go test -tags integration -count=1 -timeout 30m ./internal/le/test/deployment -run '^TestVPPSRv6ServiceRoute$' -v` | AC-22 on a real VPP, but for the finding of `ze show doctor`, which rests on `TestVPPSRv6RefusesMissingTable` | Passed at `fb3570a7ff` |
| `./le rfc check` | The RFC rows of this spec | Exits 1. No finding is in a row of this spec |
| `./le doc consistency check` | The pages of this spec | Exits 1. Its one finding from the VRF work, the source of the shared-YANG row in `yang-config-design.md`, was repaired in `7891ccae1a`. The other findings are of other areas |

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | No map or set anywhere between the producer and the data plane is keyed by prefix alone; check each row of "State Keyed by Table" against the code. No report subject, answer row or event names a route outside main by its prefix alone |
| Naming | `table-id` and `next-hop-table-id` on every wire; on a `show rib` row and as a `limit` key, `table` is only ever a name and `table-id` only ever a number |
| One source of the valid tables | No `1000` or `1999` is written by this spec outside a test, a message built from `VRFTables`, or a page |
| Data flow | No FIB writer derives a table from a device or an interface index; the only conversion of a table number is `fib-vpp`'s mapping |
| The zero | No message reads an absent table as the main table after phase 8; each remaining test of a table against zero is a refusal and is named as one. One exception, and it is no message: a stored SRv6 record with no route table is an older Ze's, and belongs to main |
| Both placements | Each system RIB test of this spec has its forked twin, and the twin is red when the table is dropped from the route-view codec |
| Hot path | No string is built and nothing is allocated per insert for the table; the metric label is computed when the store is created |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line and raise names the code the Integration Checklist's doctor row lists, and each doctor check carries `Fix` at the phase that holds its state (`ai/rules/user-facing-errors.md`) |
| Rule: `ai/rules/no-layering.md` | The kernel move path is deleted, not kept beside per-table ownership |

### Deliverables Checklist

| Deliverable | Verification method | Result |
|-------------|---------------------|--------|
| Two tables hold one prefix in the kernel | `./le test plugin fib-vrf-table` | Passed on Linux 7.3 at `27f18b197c`, 2026-12-22. With its two later checks (the emptied table, the refusal of `\| limit table 1001`) it passed on Linux 7.4 at `ab22bb3971`, 2026-12-24 |
| The forked system RIB does the same | `./le test plugin fib-vrf-table-forked` | Passed on Linux 7.3 at `27f18b197c`, 2026-12-22. With the same two later checks it passed on Linux 7.4 at `ab22bb3971`, 2026-12-24 |
| Next hops resolve in the right table | `./le test plugin fib-vrf-nexthop-table`, red when the resolver reads the main table | Passed on Linux 7.3 at `27f18b197c`, 2026-12-22. No run with the resolver changed is recorded |
| A table-less entry is refused with its fix | `./le test plugin forked-route-install-no-table` | Passed on macOS at `8f7a8a4cca`, 2026-12-22 |
| No in-tree sender omits the table | `TestEveryInTreeRouteSenderNamesATable` | Passed, 2026-12-24 |
| Zero allocations per insert | `TestLocRIBInsertNoChainZeroAlloc`, and the benchmark before and after | Passed, 2026-12-24. The figures are in "Progress", phase 2 |
| The importer ignores other tables | `TestKernelImporterAnnouncesMainTableOnly`, `./le test plugin kernel-import-main-only` | The first passed on 2026-12-24, the second on Linux 7.3 at `27f18b197c`, 2026-12-22 |
| VPP holds a route per table | `./le test vpp vpp-fib-vrf-table` | Passed against the VPP stub at `27f18b197c`, 2026-12-22. The scenario `fib-vrf-table` passed on a real VPP v26.06 at `45ad47105b`, 2026-12-24 |
| The importer follows the main table and says when it cannot (AC-31 to AC-37) | The tests that the Unit Tests table lists for them, `internal/plugins/kernel` and `internal/core/routewatch` as root on Linux | Passed as root on Linux 7.3 at `9a74c0e14f`, 2026-12-22: 71 and 27 tests. `kernel-import-reload.ci` passed at `9883644f2b`, and `kernel-import-events-lost.ci` at `45ad47105b`, 2026-12-24 |
| A lost default route ends in a Router Lifetime of 0 on the LAN (AC-39) | The interop scenario `pppoe-dhcpv6-pd-ze-client` | Passed at `45ad47105b`, 2026-12-24, for a route lost with its PPPoE session |

### Security Review Checklist

| Check | What to look for | Answer |
|-------|-----------------|--------|
| Input validation | A table number from a plugin is validated before any store is created, so a plugin cannot create tables without bound or write the local table `255`, an operator table, a policy-route table or an IKE source-guard table | Holds. `parseRouteInstall` judges the whole batch before `applyRouteInstall` asks for a store, and `TableSet.Table` asks `ValidateRouteTable` again before it creates one. `TestRouteInstallRefusesInvalidTable`, `TestTableSetRefusesInvalidTable`, `forked-route-install-no-table.ci` |
| Resource exhaustion | The set creates a store only for a valid table, at most 1001 of them | Holds. `ValidateRouteTable` accepts `254` and the 1000 numbers of `iprule.VRFTables`. A caller that only reads uses `Lookup`, which creates nothing |
| Ownership | A plugin can withdraw only what it installed, in the table it installed it in; a remove naming another table removes nothing of another plugin | Holds. `removePluginRoutes` removes only the keys recorded for the plugin that asks, and a key holds the table. `TestRouteRemoveOnlyInNamedTable`, `forked-route-disconnect-tables.ci` |
| Error leakage | Refusals name the prefix and the table the plugin sent, nothing of another plugin | Holds. `checkRouteTable` builds the text from the prefix, the operation and the number of the entry |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The cost of a design here is counted in producers, not in the store: the Loc-RIB change itself is small, and what decides the shape is whether twenty producers and their tests have to change with it.
- A field lands in the phase that has a producer able to give it a second value. `inject-wire-route` and `route-metrics` have none before Phase 4.
- The kernel importer gained behavior that the first form of this plan did not name. AC-31 to AC-37 describe it now, and AC-38 describes the warning about steering left in a former main table. AC-39 describes the default routes behind the Router Lifetime of the router advertisement sender. Thomas approved the design that holds AC-31 to AC-39 on 2026-12-22, recorded in `9582dba34e`.

| What the importer gained | Why |
|--------------------------|-----|
| It withdraws every route it announced before its plugin returns, so a reload that removes the `kernel` block leaves none behind | The event bus belongs to the daemon and outlives the plugin |
| It answers a replay request with the routes it announces now | A consumer that starts later otherwise misses them |
| It skips an IPv6 route that has a source prefix | The event cannot carry the source, so the route would read as one for every packet |
| It holds every importable route of a prefix, announces the one with the lowest metric, and withdraws the prefix with the last one | The removal of one route must not withdraw a prefix that another route still serves |
| It reads the table at start, after a link change and after lost events | Linux sends no route event for most of the IPv4 routes it drops with a link (`docs/architecture/core-design.md`, "Facts"), and an overflow of the event queue loses events |
| It reports in `ze show doctor` that it cannot follow the table or cannot read a family. Lost events raise an error event at most once in ten minutes | The announced routes can be out of date, and nothing else says so |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Decided by | Alternatives Considered | Rationale |
|----------|------------|------------------------|-----------|
| Shared components keyed by table, protocols per instance | Thomas (umbrella, owner choice, 2026-12-21) | A full copy per VRF | His choice; this phase is its route half |
| Instance tables are manual numbers in `1000..1999` | Thomas (umbrella, owner choice, 2026-12-21) | Automatic allocation | His choice; it gives this phase its valid set |
| The system RIB works inside the daemon and forked | Thomas (`unified-locrib.md`, 2026-11-12) | Internal only | His requirement; every behaviour here has a forked twin |
| VPP work is post-release | Thomas (`ai/META-DECISIONS.md`, `vpp-deployment-reference.md`) | - | The VPP half of this spec holds no release work |
| `254` is the main table everywhere, `0` names none | This design | `0` inside Ze, `254` on the wire | One spelling, and the zero value of a forgotten field is refused instead of read as main. `networkinstance.DefaultTableID` already says `254` |
| A Loc-RIB per table | This design (C-1) | Composite key with a table argument | Insert path and producers untouched; a table-less write is impossible in process |
| Valid tables are `254` and the whole `1000..1999` | This design, following the umbrella | Only registered instances | No instance can be registered before Phase 3 |
| The label channel's `TableID` is left alone | This design | Renaming or renumbering it | It numbers private push contexts in a packet-mark namespace, where zero means none; it is not a route table, and the two never share a field |
| The refusal lands with the last sender | This design | With the field | A refused sender loses all its routes |
| A second table for a prefix is a second route | This design | Keeping the move | The move is the defect that makes two tables impossible |
| The sweep lists by owner mark, survives per table and prefix | The listing: `fib-vpp-route-ownership.md`, "The sweep", and `core-design.md`. Survival per table: this design | Listing configured tables only | An instance removed while Ze was down must not strand routes |
| `table` is a name, `table-id` a number, and a table with no name reads null | This design | `table` taking either | One meaning per key, and nothing an operator scripted changes when Phase 3 names the tables |
| A VPP path with a gateway and no device always names its lookup table | This design, from the Facts row of `fib-vpp-route-ownership.md` | Naming it only for a next hop in another table | VPP reads an unset table as table 0, which is wrong for every route outside it |
| The valid tables are checked in Go only | This design | A YANG range | YANG cannot read `iprule.VRFTables` |
| A Service SID is resolved in the main table, for a route of any table | This design, from RFC 9252 Section 5 and `fib-depth-4-srv6.md`, "VPP backend" | The route's own table, or its next-hop table | It is the table the BGP check asks, the table VPP looks the encapsulated packet up in, and the table Linux's routing rules end in |
| The Linux encapsulation names no table, as today | This design | Naming the main table, which Linux 7.3 can read | The limit is not one tables create, and lifting it changes the encapsulation, the delete of a superseded route and the kernel capabilities |
| Every answer, report, finding and event of a FIB writer about a route names its table: a number in a row or an event, and `10.0.0.0/8 table 1001` in a text, where a main route keeps its prefix alone | This design | Leaving them at the prefix; the table in every text, main included | One prefix is several routes now, and a report cleared by another table's success hides a failure. A router with one table reads the texts it reads today |
| A steering or fallback record names its route table | This design | Judging a former main table by its number | One VPP table number can be main's under an older configuration and an instance's today |
| `fib-vpp` maps a table number once, when the change enters it | This design | A mapping in each of the IP, labeled and SRv6 paths | One place decides, and everything the writer keeps holds VPP numbers, where 0 is a real table |
| A former main table is cleaned by the next main-table change of the prefix | This design | A sweep of steering at start | A partial replay proves nothing about steering, as `fib-depth-4-srv6.md` says |
| `fib vpp table-id` names the VPP table of the main table | This design (C-3) | Removing the leaf | The documented setting keeps working |
| Static routes in operator-named tables keep the direct write | This design | Moving them into the Loc-RIB | One writer, no instance, nothing to arbitrate; and their tables are outside the valid set |
| The importer keeps main-table routes only | This design (C-4) | Tagging other tables' routes | No consumer exists before Phase 6 |
| `route-metrics` and `inject-wire-route` wait for Phase 4 | This design (C-2) | Phase 2 | Their only user is the BGP RIB |

## Known Limitations

- Nothing an operator configures reaches a second table before Phase 3 (`plan/post-release/features/spec-vrf.md`).
- `inject-wire-route` and `route-metrics` answer for the main table until `plan/post-release/features/spec-vrf-4-protocols-and-services.md` gives them a table (C-2, option (a)). That spec's Task names the two operations.
- The static `next-table` path is `plan/post-release/features/spec-vrf-6-redistribution.md`'s.
- Kernel routes of other tables are not imported until per-instance redistribution, `plan/post-release/features/spec-vrf-6-redistribution.md` (C-4).
- `show rib rpf` answers for the main table until `plan/post-release/features/spec-vrf.md` makes instances reachable.
- `fib-p4` programs the main table only; its client is not written.
- An IPv4 equal-cost member that repeats the first next hop, with both looked up in one table, stays in the published route as before, and Linux gives that next hop both shares. An IPv6 member that repeats the first one is dropped before the route is published, because Linux refuses the whole route otherwise. `show rib` still lists it.
- On VPP, a labeled route sends its device with its gateway, so VPP looks the gateway up in no table.
- SRv6 steering that the main table left in a former VPP table stays until a message names its prefix, or until the operator does both steps of the fix that the warning gives: the `vppctl` command removes the steering, and a restart of Ze makes Ze forget its record of it. `ze show doctor` warns of it under `doctor-fib-vpp-srv6-former-table` once the replay after the restart is over.
- While other IPv6 routes keep being removed, as when a BGP peer withdraws a full table, a read of the IPv6 routes can miss a route that is still there. The router advertisement sender then drops a default route only when an event named one through the same device, and reads again until a read is complete. Until then a default route lost with no event stays counted, so the Router Lifetime stays above 0, and a WAN that lost one of its two default routes can count as having none (AC-39).
- The kernel route importer has a limit of the same kind. While IPv6 routes are removed during every read, no read decides, so an IPv6 route that Linux dropped with no event, and that was the only one of its prefix, stays announced (`docs/architecture/core-design.md`, "Kernel Route Redistribution").
- `fib-vpp` creates no VPP table. A table made by hand with `vppctl` is lost when a managed VPP restarts, unless the file of `vpp startup-cli-file` creates it again.
- Completion offers nothing after `show rib | limit table`. After `| limit table-id` it offers the table numbers.
- A restart of Ze with a `fib vpp table-id` that VPP does not hold loses the main table's routes, today and after this phase, and mending that is not this phase's work.
- On Linux, routing rules choose the table of an encapsulated SRv6 packet, today and after this phase. They end in the main table, where Ze resolved the SID, unless a rule matches the packet's mark or its outer header. A rule on marks, such as one of Ze's policy routes, can therefore send the packet through a table other than main, and the route found for one packet also serves later ones with another mark. On a kernel without Ze's patch `0014-seg6-forward-ttl.patch` the ingress device counts too, so such a kernel would look the packet of an instance up in the instance's table, where the SID is not. AC-23 of `plan/post-release/features/spec-vrf-3-linux-instances.md` refuses that case: `fib-kernel` installs an SRv6 route in a table of `1000..1999` only when the kernel answers that it has the patch. Otherwise the route stays pending, and `doctor-srv6-instance-route` reports it. Linux 7.3 can be told the table, and a design that does so also has to change the delete in `replaceOwnedRoute`: the netlink library drops the table when it lists a route, and the kernel then answers ESRCH to the delete of an IPv4 route.
## Implementation Summary

### What Was Implemented
- A Loc-RIB per route table (`locrib.TableSet`), in `957949c8d0`. `networkinstance.ValidateRouteTable` is the one check of the tables a route may name.
- `fib-kernel` owns a route by prefix and table, in `45a76a93b1`. `show mpls forwarding` names the table of a labeled route, in `78f9aa0ff6`.
- `fib-vpp` maps each route table to a VPP table once, and `fib-dummy` and `fib-p4` read the table, in `fe0ba4c4f3`.
- The system RIB selects, resolves and publishes per table, in both placements, in `7161846771`.
- `route-install` and `route-remove` name a table, and a plugin withdraws only what it installed, in `70583160a9`.
- The kernel importer follows the main table, in `ddb8dc3c33`, `f284a1996f` and `e81ae1997b`.
- An entry that names no table is refused by every FIB writer and by the route-view output check, in `9300e787aa` and `657aafa62c`.
- The router advertisement sender takes its default routes from reads of the main table, in `660133df42`.

### Bugs Found/Fixed

| Bug | Covered by |
|-----|------------|
| A plugin could withdraw another plugin's route, and a disconnect took a route two plugins had installed | `TestDisconnectWithdrawsPerTable`, `forked-route-disconnect-tables.ci` |
| The importer went on announcing after a reload removed it | `TestKernelPluginStopWithdrawsBeforeItReturns`, `kernel-import-reload.ci` |
| The importer answered no replay, so a late consumer missed its routes | `TestKernelImporterReplaysCurrentRoutes` |
| An IPv6 route limited to a source prefix was announced for every source | `TestDeliverSkipsARouteLimitedToASource` |
| The last event of a prefix decided what was announced, whichever route the kernel preferred | `TestKernelImporterFollowsThePreferredRoute` |
| Linux drops IPv4 routes with a link and sends no route event, so a dead route stayed announced | `TestKernelImporterWithdrawsWhenTheOnlyLinkGoesDown`, `TestIntegration_KernelImporterFollowsALinkGoingDown` |
| A VPP path with a gateway and no device was looked up in VPP table 0 | `TestVPPPathTableFromNextHopTable`, `TestVPPLabelSwapPathNamesMainTable` |
| A default route that went without an event kept the Router Lifetime above 0 | `TestWANDefaultsReadAgain`, `TestWANDefaultRemovedDuringARead` |
| On VPP, a labelled route that lost its label or became a discard kept the old label. The review of 2026-12-24 found it; it is older than this spec. Fixed in `fib-vpp`, `ab22bb3971` | `TestVPPLabeledRouteLosesItsLabel`, `TestVPPLabeledRouteBecomesAGroupAndBack`, `TestVPPLabelLossThatFailsIsRetried`, `TestVPPDiscardReplacesSteering`, `TestVPPRouteCountFollowsTheLabel`. Not run on a real VPP |

### Documentation Updates
- "Documentation Verified" lists each page with its commit.
- Public pages: `### Public Pages` above. The news fragment is `website/changes/fragments/vrf-2-route-tables.md` (`14696414ab`).
- Wiki pages wait for the next wiki sync.
- `./le doc consistency check` ran on 2026-12-24 and exits 1. Its one finding from the VRF work was repaired in `7891ccae1a`. The others are of other areas.

### Deviations from Plan

| What differs | Why |
|--------------|-----|
| AC-31 to AC-39 and phase 9 joined the plan while it was built | Faults found then. Thomas approved the design that holds them on 2026-12-22 (`9582dba34e`) |
| The importer left the shared route watcher for `MainTable` | Events, link changes and reads arrive in one order on one socket |
| `TestTableIDKindForked` does not exist as a Go test | `show-rib-table-id-forked.ci` asks the question of a daemon |
| The scenario `fib-vrf-table` for a real VPP landed after phase 8, in `ee8a6f4945` | The closing review found that it did not exist |

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | AC-37 and its test said that `ze show doctor` has nothing about lost route events | The check `recent-events` lists every recent error event there, as history. Only `kernel-route-import` has no finding | `kernel-import-events-lost.ci` failed on Linux 7.4 at `9883644f2b` | Test corrected in `d06180d19b`; AC-37 and item 18 corrected here |
| approach | The tests of AC-31 and AC-37 stayed in `test/draft/`, which git ignores, and had never run | A criterion needs a test that is in the tree and has run | Closing review, 2026-12-24 | Promoted in `14696414ab` |
| approach | The plan named a real VPP scenario `fib-vrf-table` that nobody had written | Only the VPP stub had answered AC-9 | Closing review, 2026-12-24 | Written in `ee8a6f4945` |
| assumption | Two kernel tests wrote `net.ipv6.route.skip_notify_on_dev_down` in a user namespace | Linux hides that setting from a user namespace | One failure in each of two packages on Linux 7.3 | Fixed in `9a74c0e14f` |
| approach | A comment in `static/locrib.go` and a sentence of `docs/guide/cli.md` still described one store without tables | The Loc-RIB has a store per table since `957949c8d0` | Closing review, 2026-12-24 | Fixed in `6fa8a1a7b9` |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| One spelling of a table | Done | `internal/core/networkinstance/validate.go` (`ValidateRouteTable`) | - |
| A Loc-RIB per table | Done | `internal/core/rib/locrib/table_set.go` (`TableSet`) | - |
| Table-addressed route RPCs | Done | `internal/component/plugin/server/dispatch_route.go` (`checkRouteTable`, `applyRouteInstall`, `withdrawPluginRoutes`) | - |
| A system RIB per table, in both placements | Done | `internal/component/sysrib/route_tables.go` | - |
| FIB writers own a route per table and prefix | Done | `internal/plugins/fib/kernel/routekey.go`, `internal/plugins/fib/vpp/tables.go` (`vppChangeOf`), `internal/plugins/fib/dummy` | - |
| SRv6 routes on VPP follow the same rule | Done | `internal/plugins/fib/vpp/srv6.go` (`requireTable`, `takeOverSteering`), `internal/component/sysrib/sysrib.go` (`srv6SIDResolvable`) | Passed on a real VPP at `fb3570a7ff` |
| `show rib` answers one table | Done | `internal/component/sysrib/register_route_value_kinds.go` (`checkRoutingTableID`), `internal/core/rib/ribrows` | - |
| The importer stops misattributing | Done | `internal/plugins/kernel/kernel.go` (`handleRouteEvent`) | - |
| The refusal of a missing table lands last | Done | `9300e787aa`, `657aafa62c` | - |
| The importer announces what the main table holds | Done | `internal/plugins/kernel/kernel.go` (`publishPreferred`), `held.go`, `follow.go` | - |
| The importer says when its routes can be out of date | Done | `internal/plugins/kernel/doctor.go` | - |
| A warning about steering in the old VPP table | Done | `internal/plugins/fib/vpp/doctor_srv6.go` | - |
| A home router stops calling itself a default router | Done | `internal/plugins/iface/ra/wan_defaults.go` | - |

### Acceptance Criteria

"Done" says that the code exists and each test named here passed. "Partial" says that a proof is PENDING.

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `fib-vrf-table.ci`, `TestTableSetIsolatesOnePrefix` | - |
| AC-2 | Done | `fib-vrf-table.ci`, `TestKernelPerTableRouteIdentity`, `TestKernelSRv6RoutePerTable` | - |
| AC-3 | Done | `fib-vrf-nexthop-table.ci`, `TestSysRIBResolvesInRouteTable` | - |
| AC-4 | Done | `fib-vrf-nexthop-table.ci`, `TestSysRIBResolvesInNextHopTable` | The unit test proves the published entry, the `.ci` file the kernel route |
| AC-5 | Done | `forked-route-disconnect-tables.ci`, `TestDisconnectWithdrawsPerTable` | Red when the disconnect withdraws from table `254` only |
| AC-6 | Done | `forked-route-install-no-table.ci`, `TestRouteInstallRefusesMissingTable` | - |
| AC-7 | Done | `forked-route-install-no-table.ci`, `TestRouteInstallRefusesInvalidTable` | - |
| AC-8 | Done | `fib-vrf-table-forked.ci`, `fib-vrf-nexthop-table-forked.ci`, `forked-route-disconnect-tables-forked-rib.ci` | - |
| AC-9 | Done | The scenario `fib-vrf-table` on a real VPP, `vpp-fib-vrf-table.ci`, `TestVPPPerTableRouteIdentity`, `TestVPPMainMapsToConfiguredTable`, `TestVPPPathTableFromNextHopTable`, `TestVPPLabelSwapPathNamesMainTable`, `TestVPPRefusesInstanceRangeAsMainTable` | No break-and-restore run was made for the real VPP scenario |
| AC-10 | Done | `fib-vrf-table-sweep.ci`, `TestKernelSweepPerTableAndPrefix`, `TestVPPSweepPerTableAndPrefix` | On VPP the proof is the unit test |
| AC-11 | Done | `kernel-import-main-only.ci`, `TestKernelImporterAnnouncesMainTableOnly` | - |
| AC-12 | Done | `TestLocRIBInsertNoChainZeroAlloc`, `BenchmarkLocribInsert`, `BenchmarkLocribInsertForwardHandle` | Figures in "Progress" |
| AC-13 | Done | `TestSysRIBEveryEntryNamesItsTable`, `forked-route-install-kernel.ci`, `forked-route-install.ci` | The first `.ci` file passed on Linux 7.3 at `27f18b197c`, the second on macOS with `70583160a9` |
| AC-14 | Done | `test/static/static-named-table-unchanged.ci` | - |
| AC-15 | Done | `fib-dummy-vrf-table.ci`, `TestDummyHoldsOneRoutePerTable` | - |
| AC-16 | Done | `TestRouteMetricsRefusesOtherTable` | - |
| AC-17 | Done | `TestFIBWritersRefuseTablelessEntry`, `TestRouteViewOutputRefusesInvalidTable`, `TestVPPSRv6WithdrawalWithoutTableIsSkipped` | - |
| AC-18 | Done | `fib-vrf-table.ci`, `show-rib-table-id-completion.ci`, `show-rib-table-id-forked.ci`, `TestTableIDKind`, `TestTableNullTellsNoNameFromNoTable`, `TestReceivedRowsLimitTableID`, `TestAdjRIBInLimitOtherTableID` | - |
| AC-19 | Done | `fib-vrf-table.ci`, `TestShowRIBCountsOtherTables` | - |
| AC-20 | Done | `TestReselectReachesEveryTable`, `TestSysRIBImportPolicyReachesEveryTable` | The second is in `route_tables_rejudge_test.go` |
| AC-21 | Done | `TestLDPBindingDecoratesMainTableOnly` | - |
| AC-22 | Done | `TestVPPSRv6ServiceRoute` on a real VPP, `TestVPPSRv6SteeringPerTable`, `TestVPPSRv6RefusesMissingTable` | Done, because each part of the criterion has a test that passed. The real VPP proves the steering in tables 7, 1001 and 1002, the outer lookup in table 7, the withdrawal, and that the route of table 1003 steers nothing and is logged. The unit test `TestVPPSRv6RefusesMissingTable` alone proves two parts for table 1003: that no steering request reaches VPP, and that `ze show doctor` reports the route |
| AC-23 | Done | `TestSysRIBServiceSIDResolvesInMainTable`, `TestSysRIBServiceSIDCoverPublishesAWithheldRoute` | The second is in `route_tables_rejudge_test.go` |
| AC-24 | Done | `TestVPPSRv6LabeledFallbackPerTable` | - |
| AC-25 | Done | `TestVPPSRv6FormerMainTableIsCleaned` | - |
| AC-26 | Done | `TestKernelSRv6DistanceChangeRetiresOldPriority` | The routes are written to and read from a real kernel. The test replaces the probe for patch 0014 with the answer "present", so it does not prove that the kernel it ran on has the patch |
| AC-27 | Done | `TestKernelReportsNameTheTable`, `TestKernelRetryPerTable` | - |
| AC-28 | Done | `TestKernelFirstFailureNamesTheTable` | - |
| AC-29 | Done | `TestKernelDriftPerTable` | - |
| AC-30 | Done | `TestMPLSForwardingRowsNameTheTable`, `TestShowRIBNexthopNamesEveryTable` | - |
| AC-31 | Done | `kernel-import-reload.ci`, `TestKernelPluginStopWithdrawsBeforeItReturns`, `TestKernelStopDuringAnnouncementEndsWithdrawn`, `TestKernelStoppedImporterAnnouncesNothing` | - |
| AC-32 | Done | `TestKernelImporterReplaysCurrentRoutes`, `TestKernelReplayOmitsRemovedRoute`, `TestKernelReplayCarriesChangedNextHop`, `TestKernelReplayIgnoresZeroToken` | - |
| AC-33 | Done | `TestDeliverSkipsARouteLimitedToASource` | Proved at the message level. `TestIntegration_KernelImporterLeavesOutARouteLimitedToASource` asks it of a real kernel, but has no run: it skips on Ze's kernel, which has no `CONFIG_IPV6_SUBTREES`. No `.ci` file adds such a route |
| AC-34 | Done | `TestKernelImporterFollowsThePreferredRoute`, `TestIntegration_KernelImporterFollowsALinkGoingDown` | - |
| AC-35 | Done | `TestKernelImporterWithdrawsWhenTheOnlyLinkGoesDown`, `TestIntegration_KernelImporterFollowsALinkGoingDown` | - |
| AC-36 | Done | `TestKernelDoctorReportsATableItCannotFollow`, `TestKernelDoctorReportsTheFamilyItCannotRead`, `TestKernelDoctorRefusesWhenTheImporterDoesNotRun`, `TestKernelPluginAnswersItsDoctorCheck` | - |
| AC-37 | Done | `kernel-import-events-lost.ci`, `TestKernelReportsLostEventsOncePerInterval`, `TestKernelPluginReportsLostEventsToTheDaemon`, `TestKernelImporterDoesNotCountTheReadAfterALoss` | - |
| AC-38 | Done | `TestVPPSRv6FormerTableWarningWaitsForTheReplay`, `TestVPPSRv6SteeringLeftInFormerTableIsReported` | - |
| AC-39 | Done | `pppoe-dhcpv6-pd-ze-client`, `TestWANDefaultsReadAgain`, `TestWANDefaultRemovedDuringARead`, `TestRFC7084G5ImmediateZeroLifetime`, `TestIntegration_WatchDefaultRoutesFollowsTheKernel`, `TestWANDefaultsSurviveATableThatCannotBeOpened` | The scenario proves on the wire a route lost with its PPPoE session. The other cases rest on the Go tests |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Every Go test of "Unit Tests" but one | Done | Found by `grep` for `func <name>(` on 2026-12-24 | - |
| `TestTableIDKindForked` | Changed | `test/plugin/show-rib-table-id-forked.ci` | "Deviations from Plan" |
| Every `.ci` file of "Functional Tests" | Done | `test/plugin/`, `test/vpp/` | - |
| The real VPP rows | Done | `internal/le/test/deployment` | `fib-vrf-table` and `TestVPPSRv6ServiceRoute` passed |
| Interop `pppoe-dhcpv6-pd-ze-client` | Done | `docs/architecture/testing/interop.md` | - |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| `internal/core/rib/locrib`, `internal/core/networkinstance` | Done | `957949c8d0` |
| `internal/core/rib/routeinstall`, `pkg/plugin/sdk`, `internal/core/ipc/yang` | Done | `70583160a9` |
| `pkg/plugin/rpc` | Done | `7161846771`, `70583160a9` |
| `internal/component/plugin/server` | Done | `70583160a9`, `9300e787aa` |
| `internal/component/sysrib` | Done | `7161846771`, `9300e787aa` |
| `internal/core/rib/ribrows`, `internal/core/routingtable`, `internal/component/bgp/plugins/rib`, `internal/component/bgp/plugins/adj_rib_in`, `internal/plugins/static` | Done | `7161846771` |
| `internal/plugins/fib/kernel` | Done | `45a76a93b1`, `9300e787aa` |
| `internal/core/mplsfib`, `internal/component/mpls`, `internal/test/plugins/fakefib` | Done | `78f9aa0ff6` |
| `internal/plugins/fib/vpp`, `internal/plugins/fib/dummy`, `internal/plugins/fib/p4` | Done | `fe0ba4c4f3`, `9300e787aa`, `657aafa62c` |
| `internal/plugins/kernel` | Done | `ddb8dc3c33`, `f284a1996f`, `e81ae1997b` |
| `internal/core/routewatch`, `internal/core/rtproto` | Done | `e81ae1997b` |
| `internal/plugins/iface/ra` | Done | `660133df42` |
| `internal/component/config/yang/coreyang` | Done | The typedef `route-table-id` is in `ze-types.yang`. It came with `a8da014eb9`, a commit of other work |

### Audit Summary
- **Total items:** 13 requirements and 39 acceptance criteria
- **Done:** 13 requirements in code, 39 criteria
- **Partial:** none
- **Skipped:** none
- **Changed:** one test ("Deviations from Plan")

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| One prefix is installed, updated and withdrawn independently in each table, on Linux | Functional, real kernel | `fib-vrf-table.ci`, passed on Linux 7.3 at `27f18b197c`, 2026-12-22. It reads `ip route show table all`. With its two later checks (the emptied table, the refusal of `\| limit table 1001`) it passed on Linux 7.4 at `ab22bb3971`, 2026-12-24 |
| The same with the system RIB forked | Functional, real kernel | `fib-vrf-table-forked.ci`, the same run. It refuses to run unless the system RIB is external. With the same two later checks it passed on Linux 7.4 at `ab22bb3971`, 2026-12-24 |
| The same on VPP | Functional, VPP stub; real VPP | `vpp-fib-vrf-table.ci`, the same run. Scenario `fib-vrf-table`, VPP v26.06 at `45ad47105b` and `48f7ee30b9`, 2026-12-24. No break-and-restore run was made for it, so its red has not been seen |
| SRv6 steering per table on VPP | Unit; real VPP | `TestVPPSRv6SteeringPerTable`, 2026-12-24. `TestVPPSRv6ServiceRoute` on a real VPP at `fb3570a7ff`, 2026-12-24: one prefix steered in VPP tables 7, 1001 and 1002, packets from all three, the same after a restart of VPP. Red when Ze sends outer table 0. The finding of `ze show doctor` for a table VPP does not hold rests on `TestVPPSRv6RefusesMissingTable` |
| A next hop resolves in the table of its route, or in the one the entry names | Functional, real kernel | `fib-vrf-nexthop-table.ci` and its forked twin, Linux 7.3 at `27f18b197c`, 2026-12-22 |
| A route that names no table is refused | Functional | `forked-route-install-no-table.ci`, macOS at `8f7a8a4cca`, 2026-12-22 |
| A disconnect withdraws from every table, and nothing of another plugin | Functional, real kernel | `forked-route-disconnect-tables.ci` and its forked twin, Linux, 80 runs each under load. Both fail when the disconnect withdraws from table `254` only |
| The insert path costs no more | Benchmark | 40 alternating rounds on the Mac, 2026-12-24: 462.4 ns before and 426.7 ns after, 0 allocations in both |
| The importer announces what the main table holds | Functional, real kernel | `kernel-import-main-only.ci`, Linux 7.3 at `27f18b197c`, 2026-12-22. `kernel-import-reload.ci`, Linux 7.4 at `9883644f2b`, 2026-12-24 |
| The importer says when its routes can be out of date | Unit; functional, real kernel | The AC-36 tests, 2026-12-24. `kernel-import-events-lost.ci`, Linux 7.4 at `45ad47105b`, 2026-12-24 |
| A home router stops calling itself a default router | Unit; interop | The AC-39 tests, 2026-12-24. `pppoe-dhcpv6-pd-ze-client`, with accel-ppp and dhcpcd, passed at `45ad47105b`, 2026-12-24 |
| Main-table routing with other routers is unchanged | Interop | `bgp-recursive-nh-frr`, `bgp-ecmp-frr`, `bgp-igp-cost-bird`, passed on the Mac with Docker, 2026-12-24 |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| A table for `inject-wire-route` and `route-metrics` | Choice C-2, option (a): the BGP RIB has one instance until then | `plan/post-release/features/spec-vrf-4-protocols-and-services.md` |
| The import of kernel routes of other tables | Choice C-4, option (a): no consumer before per-instance redistribution | `plan/post-release/features/spec-vrf-6-redistribution.md` |

## Review Gate

Round 1 left two ISSUE findings and two NOTEs. Round 2 was clean for the files it read: see "Run 2". Round 3 read the other files: see "Run 3".

| Field | Value |
|-------|-------|
| Artifact | The record that `./le spec review record` writes, made just before the closing commit |
| `./le spec review check` | Run just before the closing commit, on the files it holds |
| Rounds | 3; the fixes of the third were checked by an independent reviewer |
| Reviewer lenses used | Table identity; ownership and withdrawal; refusal by default; restart, reload and replay; locking; bounds and panics; AC against test; design page against code; style pass |

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| ISSUE-1 | ISSUE | The scenario `fib-vrf-table` of `./le test deployment vpp` did not exist (AC-9) | `internal/le/test/deployment` | `ee8a6f4945`. It passed on a real VPP at `45ad47105b` |
| ISSUE-2 | ISSUE | The tests of AC-31 and AC-37 were git-ignored drafts that had never run | `test/draft/plugin/` | `14696414ab` and `d06180d19b`. Both passed on Linux 7.4 |

NOTE-1 (the comment in `internal/plugins/static/locrib.go`) and NOTE-2 (`docs/guide/cli.md`, "System RIB Commands") are fixed in `6fa8a1a7b9`.

### Run 2

An independent `ze-read` reviewer, who wrote none of this work, read the code at HEAD on 2026-12-24. Verdict: CLEAN, with 0 BLOCKER, 0 ISSUE and 2 NOTE.

| # | Result |
|---|--------|
| ISSUE-1 (AC-9) | Resolved. `runFIBVRFTable` is registered in `vppevidence.go`. It checks tables 7 and 1001, the next hops, that the routes are absent from table 0, and the withdrawal |
| ISSUE-2 (AC-31, AC-37) | Resolved. Both `.ci` files and their fixtures are tracked and registered |
| NOTE-1, NOTE-2 | Resolved, `6fa8a1a7b9` |
| NOTE-3 (new) | `docs/architecture/rib/unified-locrib.md` said that every producer installs in the main table, but `connected` also installs in the tables of network instances. Fixed in the closing commit |
| NOTE-4 (new) | `internal/plugins/iface/ra/wan_defaults.go` declared `254` a second time. It now uses `networkinstance.DefaultTableID`. Fixed in the closing commit. The unit tests of the package pass on the Mac, and it vets for Linux |

The closing commit also corrects `docs/architecture/forked-route-install.md`, which named `OnAllPluginsReady` where static uses `OnRoutingActivate`.

### Run 3

Four more independent `ze-read` reviewers read the other 286 files of the change on 2026-12-24, tests and fixtures included. Result: 1 BLOCKER, 2 ISSUE, and notes.

| Severity | Finding | State |
|----------|---------|-------|
| BLOCKER | On VPP a labelled route that loses its label kept the old label. The defect is older than this spec | Fixed in `ab22bb3971` |
| ISSUE (AC-18) | `limit table-id` had no proof through the query path of the BGP RIB | Fixed in `ab22bb3971` |
| ISSUE (AC-1) | No test asked for the emptied table after the withdrawal | Fixed in `ab22bb3971` |

## Pre-Commit Verification

### Files Exist (ls)

Listed with `ls` on 2026-12-24.

| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/rib/locrib/table_set.go`, `internal/component/sysrib/route_tables.go` | Yes | 4.5K, 7.6K |
| `internal/plugins/fib/kernel/routekey.go`, `internal/plugins/fib/vpp/tables.go` | Yes | 1.9K, 13K |
| `internal/plugins/kernel/doctor.go`, `follow.go`, `held.go` | Yes | 6.9K, 13K, 8.8K |
| `internal/core/routewatch/maintable.go`, `maintable_linux.go`, `maintable_other.go` | Yes | 2.2K, 21K, 930 bytes |
| `internal/plugins/iface/ra/wan_defaults.go` | Yes | 14K |
| `internal/le/test/deployment/vppevidencefibtable.go`, `internal/test/fixture/vpp_fixture_route_table_real.go` | Yes | 13K, 3.2K |
| `internal/test/fixture/route_table_fixture.go`, `route_table_nexthop_fixture.go`, `route_table_sweep_fixture.go`, `route_table_disconnect_fixture.go`, `route_table_plugin.go`, `vpp_fixture_route_table.go` | Yes | 19K, 6.9K, 8.1K to 8.5K for the next three, 6.6K |
| `internal/test/fixture/kernel_import_main_only_fixture.go`, `kernel_import_reload_fixture.go`, `kernel_import_events_lost_fixture.go` | Yes | 6.5K, 4.9K, 11K |
| `test/plugin/fib-vrf-table.ci`, `fib-vrf-table-forked.ci`, `fib-vrf-table-sweep.ci`, `fib-vrf-nexthop-table.ci`, `fib-vrf-nexthop-table-forked.ci` | Yes | 1.8K to 2.9K |
| `test/plugin/forked-route-disconnect-tables.ci`, `forked-route-disconnect-tables-forked-rib.ci`, `forked-route-install-no-table.ci`, `fib-dummy-vrf-table.ci` | Yes | 1.8K to 3.8K |
| `test/plugin/show-rib-table-id-completion.ci`, `show-rib-table-id-forked.ci`, `kernel-import-main-only.ci` | Yes | 2.0K, 4.0K, 3.1K |
| `test/plugin/kernel-import-reload.ci`, `kernel-import-events-lost.ci` | Yes | Read on 2026-12-24 |
| `test/vpp/vpp-fib-vrf-table.ci` | Yes | 2.4K |
| `website/changes/fragments/vrf-2-route-tables.md` | Yes | Read on 2026-12-24 |

### AC Verified (grep/test)

Each test named below was found by `grep` or `ls` on 2026-12-24. "Closing round" is the unit run of 2026-12-24.

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1, AC-2, AC-19 | Two tables hold one prefix, and one withdrawal leaves the other | `fib-vrf-table.ci`, Linux 7.3 at `27f18b197c`, 2026-12-22. With its later check of the emptied table it passed on Linux 7.4 at `ab22bb3971`, 2026-12-24 |
| AC-3, AC-4 | The next hop resolves in the right table | `fib-vrf-nexthop-table.ci`, the same run |
| AC-5 | A disconnect withdraws per table | `forked-route-disconnect-tables.ci`, Linux, 2026-12-22 |
| AC-6, AC-7 | A missing or invalid table is refused | `forked-route-install-no-table.ci`, macOS at `8f7a8a4cca`, 2026-12-22 |
| AC-8 | The forked system RIB answers the same | Three forked `.ci` files, Linux, 2026-12-22 |
| AC-9 | VPP holds a route per table | `vpp-fib-vrf-table.ci`, the VPP stub at `27f18b197c`. Scenario `fib-vrf-table`, VPP v26.06 at `45ad47105b`, 2026-12-24 |
| AC-10 | The sweep works per table and prefix | `fib-vrf-table-sweep.ci`, Linux 7.3 at `27f18b197c`; `TestVPPSweepPerTableAndPrefix`, closing round |
| AC-11 | The importer ignores other tables | `kernel-import-main-only.ci`, Linux 7.3 at `27f18b197c` |
| AC-12 | No allocation, no added cost | `TestLocRIBInsertNoChainZeroAlloc`, closing round; the benchmark of 2026-12-24 |
| AC-13 | Main-table routing is as before | `forked-route-install-kernel.ci`, Linux 7.3 at `27f18b197c` |
| AC-14 | A static route in a named table keeps its direct write | `static-named-table-unchanged.ci`, Linux 7.4 at `45ad47105b`, 2026-12-24 |
| AC-15 | `fib-dummy` lists two rows | `fib-dummy-vrf-table.ci`, macOS at `8f7a8a4cca` |
| AC-16, AC-17, AC-20, AC-21, AC-23 | Refusals, re-judging, LDP labels and Service SIDs per table | The unit tests of "Acceptance Criteria" above, closing round |
| AC-18 | `limit table-id` and its completion | `show-rib-table-id-completion.ci` and `show-rib-table-id-forked.ci`, macOS at `8f7a8a4cca`. `fib-vrf-table.ci`, Linux 7.3 at `27f18b197c`, 2026-12-22. With its later check, the refusal of `\| limit table 1001`, it passed on Linux 7.4 at `ab22bb3971`, 2026-12-24 |
| AC-22 | Steering per table | `TestVPPSRv6SteeringPerTable`, closing round. `TestVPPSRv6ServiceRoute` on a real VPP at `fb3570a7ff`, 2026-12-24, with the outer lookup in table 7. The finding of `ze show doctor` for table 1003: `TestVPPSRv6RefusesMissingTable` alone, not the real VPP |
| AC-24, AC-25, AC-38 | Fallbacks, former main table and its warning | The `TestVPPSRv6*` tests above, closing round |
| AC-26 | A distance change retires the old priority | `TestKernelSRv6DistanceChangeRetiresOldPriority`, in the 276 tests of `fib/kernel` that passed as root on Linux 7.3, 2026-12-22. The test replaces the probe for patch 0014 with the answer "present", so it does not prove that the kernel it ran on has the patch |
| AC-27, AC-28, AC-29, AC-30 | Reports, drift and answers name the table | The `TestKernel*`, `TestMPLSForwardingRowsNameTheTable` and `TestShowRIBNexthopNamesEveryTable` tests above, closing round |
| AC-31 | A reload withdraws, and another announces again | `kernel-import-reload.ci`, Linux 7.4 at `9883644f2b`, 2026-12-24 |
| AC-32, AC-33, AC-34, AC-35, AC-36 | Replay, source prefix, preferred route, link loss, doctor check | 71 tests of `plugins/kernel` and 27 of `core/routewatch`, root on Linux 7.3 at `9a74c0e14f`, 2026-12-22 |
| AC-37 | Lost events raise one error | Its unit tests, the same run. `kernel-import-events-lost.ci`, Linux 7.4 at `45ad47105b`, 2026-12-24 |
| AC-39 | A lost default route ends in a Router Lifetime of 0 | 45 tests of `iface/ra`, root on Linux 7.3 at `27f18b197c`, 2026-12-22. On the wire: `pppoe-dhcpv6-pd-ze-client` at `45ad47105b`, 2026-12-24 |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `route-install` with table 1001 | `test/plugin/fib-vrf-table.ci` | Read: a plugin installs, and the kernel's own listing answers |
| The same, system RIB forked | `test/plugin/fib-vrf-table-forked.ci` | Read: the fixture requires an external system RIB |
| `route-install` with no table | `test/plugin/forked-route-install-no-table.ci` | Read: the plugin writes the JSON itself, and a later valid route is waited for before absence is judged |
| A foreign route in table 1001 | `test/plugin/kernel-import-main-only.ci`, beside the unit test the table names | Read: a fence route proves that the event was judged |
| `show rib \| limit table-id 1001` | `test/plugin/fib-vrf-table.ci` | Read: it expects "show rib answers one table and counts the others" |
| `route-install` with table 1001 on VPP | `test/vpp/vpp-fib-vrf-table.ci` | Read: the stub's request log names the VPP table, with `table-id` unset and 7 |
| An SRv6 entry in tables 254, 1001 and 1002 on a real VPP | none: `./le job run label vpp-srv6 command go test -tags integration -count=1 -timeout 30m ./internal/le/test/deployment -run '^TestVPPSRv6ServiceRoute$' -v` | Passed at `fb3570a7ff`, 2026-12-24: packets of the prefix leave VPP from each of the three tables |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | At the parent of `957949c8d0`, `routeViewValidateOutputEntry` refused a table other than 0 or 254, and the only other writer `grep` found in `sysrib` copies the ledger |
| A-2 | confirmed | `bmp_locrib.go`, `enrichbgp.go` and `register.go` of flow export, and `redistribute/producer.go` do not name `sysribevents` |
| A-3 | confirmed | `show-rib-table-id-forked.ci`, macOS at `8f7a8a4cca`, 2026-12-22 |
| A-4 | confirmed | `grep` for the keys `entries`, `prefix` and `paths` in the 16 `.ci` files that mention `route-install` finds none |
| A-5 | confirmed | The benchmark of 2026-12-24: 462.4 ns to 426.7 ns, and 459.1 ns to 396.9 ns, 0 allocations |
| A-6 | confirmed | For IPv4: `fib-vrf-nexthop-table.ci`, Linux 7.3 at `27f18b197c`. For IPv6 the basis is still the Linux source, not a run |
| A-7 | confirmed | `TestKernelSRv6DistanceChangeRetiresOldPriority`, Linux 7.3 as root, 2026-12-22 |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1, features | `features/route-installation.md` (`bc8cf7495c`), `features/fib-dummy.md` (`fe0ba4c4f3`), `docs/features/srv6.md` (`9582dba34e`), `docs/features/interfaces.md` (`660133df42`) | Yes |
| 2, configuration | `docs/guide/vpp.md` (`fe0ba4c4f3`): `1000` to `1999` are refused | Yes |
| 3, commands | `docs/guide/command-reference.md` (`45a76a93b1`, `7161846771`), `docs/guide/mpls.md` (`78f9aa0ff6`), `docs/guide/cli.md` and `docs/architecture/api/commands.md` (`7161846771`) | Yes |
| 4 and 8, plugin protocol | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/architecture/forked-route-install.md` (`70583160a9`) | Yes |
| 5, 7, 11, 13, 15, 18, answered No | No plugin, wire format, metadata key or event type is added. The searches are in `### Public Pages` | Yes |
| 6, guides | `docs/guide/plugins.md` (`14696414ab`), `docs/guide/health-checks.md` (`9300e787aa`), `docs/guide/production-diagnostics.md` (`9582dba34e`), `docs/guide/redistribution.md` (`e81ae1997b`). `docs/guide/route-injection.md` names neither `route-install` nor a table, so it needs no change | Yes |
| 9, RFC summary | `standards/rfc/short/rfc9252.md` (`6f663cc2c2`): Ze's local policy for a SID reachable through several tables is the main table | Yes |
| 10, test infrastructure | `docs/architecture/testing/interop.md`: tables 254, 1001 and 1002 with `fib vpp table-id 7` (`fb3570a7ff`), and the scenario `fib-vrf-table` (`ee8a6f4945`) | Yes |
| 12, architecture | `unified-locrib.md` (`957949c8d0`, `7161846771`), `static-routes.md` (`957949c8d0`), `core-design.md`, `fib-depth-4-srv6.md`, `fib-vpp-route-ownership.md` (`fe0ba4c4f3`, `9300e787aa`), `mpls-kernel.md` (`78f9aa0ff6`), `diagnostics/production-diagnostics.md` (`9582dba34e`), `doctor-and-health-checks.md` (`e81ae1997b`) | Yes |
| 12, `docs/architecture/linux-limitations.md` | "Considered and left out" has a row (`6f663cc2c2`) on the lookup of an SRv6 packet by the routing rules | Yes |
| 12, `docs/architecture/plugin/plugin-relationships.md` | The `fib/external-change` row says that the event names the prefix and the route table (`6f663cc2c2`) | Yes |
| 14, metrics | `unified-locrib.md`: the shard metrics carry the labels `table`, `family` and `shard` | Yes |
| 16, source anchors | `./le spec citation anchors` ran on 2026-12-24. It lists pages by package and blocks on none, because this spec names directories and no file. Its pages outside the rows above were not read one by one | Advisory |
| 17, examples | The `route-install` example of `process-protocol.md` names `"table-id": 254` | Yes |

## Core Insight

The route table is a part of a route's address, so it has to be in every place that names a route: the key, the retry, the count, the report and the answer. A store per table made the first of these free, and the reports and answers were most of the work.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-39 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `pkg/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features: `pppoe-dhcpv6-pd-ze-client` for AC-39. No protocol wire format changes

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)
