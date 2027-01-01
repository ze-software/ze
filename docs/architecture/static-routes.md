# Static Routes

The static plugin turns operator-declared routes into forwarding entries. A route
in the MAIN table, or in the table of a network instance, becomes a path in the
Loc-RIB of that table, where the system RIB ranks it against every other protocol
offering the same prefix and the FIB plugin programs the winner. A route in a NAMED table goes straight to the data plane, on
Linux through netlink and on VPP through GoVPP. Both support ECMP with weighted
next hops, BFD-tracked failover, blackhole and reject routes, interface-only next
hops, and redistribution into BGP; routes of the main table and of network
instances also support `next-table <instance>` lookup redirection across
instances, while named tables on the Linux kernel data plane also support `local`
routes (`RTN_LOCAL`, `rtproto.Static`).

<!-- source: internal/plugins/static/model.go -- route data model -->
<!-- source: internal/plugins/static/backend.go -- backend abstraction -->
<!-- source: internal/plugins/static/register.go -- registration and lifecycle -->

The config parser selects each internal route action before the route reaches
the backend or Loc-RIB. Reload, rollback and BFD preserve that action.
An unnamed internal action is a BUG, not a skipped-route error; interface,
metric and backend failures retain their operational error paths.
The VPP translator also selects a named backend action before insertion.
Deletion supplies no action and bypasses path construction, so its zero value
remains valid.

<!-- source: internal/plugins/static/config.go -- parseRoute -->
<!-- source: internal/plugins/static/inject.go -- programRouteLocked -->
<!-- source: internal/plugins/static/model.go -- actionType.String -->
<!-- source: internal/plugins/static/locrib.go -- staticPath -->
<!-- source: internal/plugins/static/backend_linux.go -- buildRoute -->
<!-- source: internal/plugins/static/backend_vpp_linux.go -- toVPPRoute -->
<!-- source: internal/plugins/static/vpp/backend.go -- ApplyRoute, RemoveRoute, routeAddDel, buildFibPaths -->

## A main-table route reaches the FIB through the Loc-RIB

`applyProgrammed` sends a main-table route to `insertPathLocked`, which builds one
`locrib.Path` and inserts it. The path carries no protocol-wide distance: the
Loc-RIB ranks it against BGP, OSPF and IS-IS at the distance
`rib { distance { static N } }` declares, looked up when it ranks, and re-ranks
it when a reload changes that number. A route's own `distance` leaf travels on
the path as `DistanceOverride` and wins for that route alone. The FIB plugin
programs the winner as `RTPROT_ZE` (250).
<!-- source: internal/plugins/static/locrib.go -- staticPath -->
<!-- source: internal/core/rib/locrib/distance.go -- resolvedDistance, Reselect -->

Direct FIB programming was the first design and it was reversed. Its two reasons
had both expired. The first was that the pipeline had no concept of an ECMP group
or a next-hop weight: `locrib.Path.ECMP` now carries a group, and each member is
a `nexthop.NextHop` holding an address, an outgoing device and a weight. The
second was that admin-distance arbitration added little, because static at 10
already beats eBGP at 20; that reads the leaf as a constant, and it is a
configurable leaf whose value decided nothing at all.

What the reversal removes is a SECOND WRITER. The Linux FIB keys an entry on
table, destination, tos and priority, and not on `rtm_protocol`, so a static route
written at `RTPROT_STATIC` and a Ze route written at `RTPROT_ZE` addressed the
same entry whenever their metrics agreed, which they do by default. Which one
forwarded was decided by write order. One writer per prefix is what makes the
declared distance mean anything.

The kernel side is read back by five functional tests in `test/static/`.
`static-kernel-distance-static-wins.ci` and `static-kernel-distance-bgp-wins.ci`
declare opposite distances for one contested prefix and each expect exactly one
kernel entry, `proto 250`, via the winner's next-hop.
`static-kernel-distance-reload.ci` starts at `static 5`, reloads to `static 250`
with no other change, and expects the kernel entry to move to the BGP next-hop
with one entry left, because the Loc-RIB re-ranks the installed route.
`static-kernel-distance-route-override.ci` gives one route its own `distance 3`
and a witness route none, under `static 5`, and reloads to `static 250`: the
witness moves to the BGP next-hop, and the route with its own distance keeps its
one kernel entry via the static next-hop, because the override wins over the
declared static distance before and after the reload.
`static-kernel-weighted-multipath.ci` expects the configured weights on the
kernel's multipath hops, and `static-kernel-interface-nexthop.ci` expects an
interface-only route to leave by that device with no gateway. A reload that
fails is undone by the journal `applyRouteSet` returns, which re-applies the
previous set to the Loc-RIB (`TestStaticRollbackRestoresThePreviousPathSet`).

`static-distance-beats-ebgp.ci` and `static-distance-loses-to-ebgp.ci` read the
same arbitration from `show rib | best`. Both first create the link that
resolves the BGP next hop: with that next hop unresolvable the BGP path is
excluded from selection (RFC 4271 Section 9.1.2), and static would win at any
distance.
<!-- source: test/static/static-distance-beats-ebgp.ci -- static at distance 5 wins the contested prefix -->
<!-- source: test/static/static-distance-loses-to-ebgp.ci -- static at distance 250 loses it to eBGP -->
<!-- source: internal/test/fixture/static_distance_fixture.go -- staticDistanceWinner02 -->

A NAMED table keeps the direct write. It has exactly one writer by construction,
so there is nothing for a distance to decide, and it belongs to no network
instance. The Loc-RIB keeps one store per route table
(`docs/architecture/rib/unified-locrib.md`), but only for the main table and the
tables of network instances, `1000` to `1999`. It refuses any other number, and
`routing { table }` refuses a number in that range.
<!-- source: internal/core/rib/locrib/table_set.go -- TableSet.Table -->
<!-- source: internal/core/routingtable/registry.go -- validateTableID -->
`test/static/static-named-table-unchanged.ci` holds the boundary: the route lands
in its table as protocol 251, and neither `show rib` nor the main table lists it.

Redistribution is unchanged and does not pass through the Loc-RIB.
`redistribute { import static }` receives the routes over the redistribute event
bus, from `emitRouteChange`, which emits every main-table route: forward,
blackhole and reject. FRR (`zebra_redistribute_check` tests no next-hop type)
and BIRD (`static_announce_rte` announces every destination type) redistribute
a discard route the same way, which is how an operator originates an aggregate.

**A main-table route needs a FIB plugin, and the operator does not have to ask
for one.** The system RIB selects the winner and a FIB plugin writes it. Static
declares `Registration.NeedsDataPlane`, so when a config has static routes and
no `ProgramsFIB` plugin is chosen (no `fib { ... }` block, compiled-in FIB bus
endpoint, or `--plugin` FIB choice) the engine loads the plugin whose
`Registration.DataPlane` matches the backend `interface { backend }` selects:
`fib-kernel` for `kernel`, `fib-vpp` for `vpp`. An explicit `fib { ... }` block
always wins, because its plugin is already chosen — including `fib { dummy { } }`,
which is the operator's deliberate choice to hold routes in memory and reach no
data plane (`NoDataPlaneChoice`).

No package holds a list of FIB plugins. The writer declares the data plane it
programs and the registry answers through one shared judgement,
`registry.JudgeDataPlaneWriter`, called by boot, config reload, and doctor, so
adding a writer needs no edit to static and none to the engine. `fib-dummy` and
`fib-p4` declare `ProgramsFIB` with an empty `DataPlane`, so each is still the
operator's choice when configured and neither is ever auto-loaded as the answer
to a producer that needs a data plane.

Config reload runs the same judgement over the whole candidate: adding
`fib { dummy { } }` stops the engine-added writer, removing `fib { dummy { } }`
while `static` remains starts the configured plane's writer again, and removing
`static` when no other `NeedsDataPlane` producer remains withdraws the routes
before stopping the engine-added writer.

If no plugin programs the selected data plane, `JudgeDataPlaneWriter` refuses
the whole selection before starting a route producer. Boot and reload both
propagate the refusal. A configuration that needs no data-plane writer remains
valid, and an explicit FIB plugin remains the operator's choice. `ze doctor`
reports the same refusal before ze starts: the `plugin-dataplane-writer` check
(`doctor-plugin-no-dataplane-writer`) calls `registry.JudgeDataPlaneWriter`,
the same judgement boot and reload make, for every `NeedsDataPlane` producer
the config selects, static and `bgp-epe` alike. It keys on the registration, so
static holds no check of its own for it.

The static plugin declares `rib` as a dependency, so the system RIB itself always
runs.

<!-- source: internal/plugins/static/locrib.go -- staticPath, insertPathLocked, the main-table boundary -->
<!-- source: internal/plugins/static/inject.go -- route apply, BFD integration, redistribute emit -->
<!-- source: internal/plugins/static/events/events.go -- RouteChange event registration -->
<!-- source: internal/plugins/static/doctor.go -- the route-skipped check -->
<!-- source: internal/component/plugin/server/startup_autoload.go -- appendDataPlaneWriterWithReason, the writer resolution -->
<!-- source: internal/component/plugin/server/reload_dataplane_writer.go -- judgeReloadWriters, reload writer judgement -->
<!-- source: internal/component/plugin/registry/dataplane_writer.go -- JudgeDataPlaneWriter, DataPlaneWriter, the refusal boot, reload and doctor share -->
<!-- source: internal/component/plugin/doctor/check_dataplane_writer.go -- checkDataPlaneWriter, dataPlaneWriterRows -->

## A route of a network instance goes the same way, in its own table

`network { instance <name> { static { route ... } } }` holds the same route list as
`static { table default }`. The engine delivers one section for each instance, with
the name and the table of the instance in it, and `parseInstanceStaticRoutes` reads
them from there. Such a route has the table of the instance and its name
(`staticRoute.NetworkInstance`).

Two questions decide what happens to a route, and each has one function:

| Question | Main table | Network instance | Named routing table |
|---|---|---|---|
| Is it a route of the main table (`ofMainTable`)? | yes | no | no |
| Is it a path in a Loc-RIB (`throughLocRIB`)? | yes | yes | no |

`throughLocRIB` decides who writes the route: the FIB plugin, or static itself. It
also decides whether the route is offered to redistribution. So what this page says
about a main-table route holds for a route of an instance: the distance, the import
filters, the need for a FIB plugin, the refusals of `staticPath` and the `local`
action it does not have. A batch names the table by its number, `254` or that of the
instance (`kernelTable`), because redistribution drops an entry with table `0`.

`openStoreLocked` opens the Loc-RIB of an instance at its first route:
`locrib.DefaultTables()` in the daemon, or one `routeinstall.NewForTable` sink for
each table in a forked static. The kernel removes the routes of an instance with its
VRF device. The FIB plugin writes them again when the device is back, so static does
nothing then.

A next hop that names an interface outside the instance is refused by the check of
the `network` block (`InterfaceUse.InInstance`). So is one that names an instance,
its own included, because a packet sent to a VRF device goes on by the routes of
that instance. A next hop with an enabled `bfd` container opens its single-hop BFD
session in the route's own network instance (`setupBFDLocked` sets
`SessionRequest.VRF` to `staticRoute.NetworkInstance`), and `checkBFDProfiles`
prefixes commit-time profile and opt-in refusals with
`network instance <name> static route <prefix> next hop <addr>`. When
`EnsureSession` refuses a next hop's BFD session at apply time (for example, an
IPv6 next hop while `bfd { bind-v6 false }` is set), the next hop stays active
without BFD and static raises `doctor-static-bfd-untracked` on the report bus,
keyed by `(table, prefix, next-hop)` and cleared when the route is removed or the
session succeeds.
For dynamic network-instance removal or `table-id` rebinds, static declares
`rpc.OperationSectionRetire` (`Decompose: false`) on
`network/instance/*/static`. Ahead of Zone 2 VRF teardown,
`OnConfigOperationApply` runs `retireInstancesForTx`, which withdraws every
Loc-RIB route belonging to the target `(NetworkInstance, Table)` pair, releases
any BFD sessions and link-watch entries those routes held, and drops
`rm.opened[table]`. `OnConfigOperationRollback` restores the withdrawn routes
and re-opens their table stores and BFD sessions via `rollbackRetired` if the
transaction aborts; `OnConfigCommitted` discards the snapshot via
`clearRetired`.

<!-- source: internal/plugins/static/instance.go -- parseInstanceStaticRoutes, openStoreLocked, localInstanceStores, forkedInstanceStores -->
<!-- source: internal/plugins/static/inject.go -- setupBFDLocked, reportBFDRefusalLocked, clearBFDRefusalLocked, retireInstancesForTx, rollbackRetired, clearRetired -->
<!-- source: internal/plugins/static/register.go -- checkBFDProfiles, bfdNextHopPath, retiredStaticInstanceTargets -->
<!-- source: internal/plugins/static/model.go -- ofMainTable, throughLocRIB, kernelTable -->
<!-- source: internal/plugins/static/register_interface_use.go -- inEachInstance -->
<!-- test: internal/plugins/static/instance_test.go TestStaticInstanceRouteUsesItsLocRIB, TestStaticInstanceInterfaceOutsideRefused -->
<!-- test: internal/plugins/static/instance_bfd_test.go TestClientSessionFollowsInstance, TestInstanceRenameMovesBFDSession, TestInstanceProfileRefusalNamesInstance, TestRefusedBFDSessionIsReported -->
<!-- test: internal/plugins/static/dynamic_instance_test.go TestStaticRouteManagerRetireAndRollback, TestStaticSectionRetireRollbackAndRecreate -->

### Cross-instance `next-table` routes

Static routes in `static { table default { ... } }` and
`network { instance <name> { static { ... } } }` accept `next-table <instance>`
(`actionNextTable`), redirecting matching packets to continue lookup in another
network instance's table (`default` -> `254`, named instances -> `1000..1999`).
Named routing tables (`/routing/table/*/static`) sit outside network instances
and bypass the shared Loc-RIB, so `parseRoute` refuses `next-table` there with
`nextTableInRoutingTableError`.

At verify and configure time, static declares `network` in `ConfigReads` so
`verifyStaticSections` receives the candidate `network` section alongside all
`static` and `network/instance/*/static` blocks. `resolveAndValidateNextTables`
resolves every target instance name to `NextTableID` (causing `routesEqual` to
invalidate when an instance's table ID moves), refuses unknown instances and
direct self-loops (`default -> default`, `red -> red`), and runs a three-color
DFS per canonical prefix to refuse exact-same-prefix cycles across instances
(`A -> B -> ... -> A`) while permitting overlapping two-way `next-table` routes
(such as `surfprotect` `0.0.0.0/0 -> default` paired with `default`
`10.1.0.0/24 -> surfprotect`).

`staticPath` lowers `actionNextTable` into `locrib.Path{RouteType: routetype.Unicast, NextHopTableID: r.NextTableID}`
with empty `NextHop` and `Interface`. `sysrib` (`routeViewUnicastMissingTarget`,
`namesATarget`, `resolveMember`, and `resolvedFibEntry`) treats `NextHopTableID != 0`
as a complete forwarding target without gateway resolution and propagates
`NextHopTableID` in `BestChangeEntry` while still refusing targetless unicast
routes with `NextHopTableID == 0`. `fib-vpp` (`hasRichFields`, `addRichRoute`,
`resolveNextHopTable`, and `toFibPath`) maps `254` to `fib vpp table-id` (`0` by
default) and named instance tables directly via `vppTableOf`, emitting
`fib_types.FibPath{SwIfIndex: ~0, TableID: targetVPPTable, Type: FIB_API_PATH_TYPE_NORMAL}`.
Kernel dataplane programming (`fib-kernel` + `LWTUNNEL_ENCAP_NEXT_TABLE`) is
handled separately from VPP.
<!-- source: internal/plugins/static/validate.go -- resolveAndValidateNextTables, detectNextTableCycle -->
<!-- source: internal/plugins/static/locrib.go -- staticPath -->
<!-- source: internal/component/sysrib/route_view_output.go -- routeViewUnicastMissingTarget -->
<!-- source: internal/component/sysrib/sysrib.go -- resolveMemberChecked, resolvedFibEntry -->
<!-- source: internal/plugins/fib/vpp/backend.go -- addRichRoute, resolveNextHopTable, toFibPath -->
<!-- test: internal/plugins/static/validate_test.go TestNextTableCycleValidation -->
<!-- test: internal/plugins/static/locrib_test.go TestStaticNextTableLocRIBLowering -->
<!-- test: internal/component/sysrib/route_view_output_test.go TestSysribUnicastNextHopTableAllowed -->
<!-- test: internal/plugins/fib/vpp/backend_test.go TestFIBVPPNextTableFibPath -->

## ECMP and BFD

ECMP is one multipath route, never one route per next hop. Linux uses
`Route.MultiPath` with `[]*NexthopInfo` and VPP uses several `FibPath` entries.
The weight mapping differs: the kernel takes `Hops = Weight - 1`, VPP takes the
weight directly.

BFD changes the membership of the ECMP group, not the presence of the route. On
BFD down the next hop is removed and the route is reprogrammed with the survivors:
a main-table route is re-inserted into the Loc-RIB with the surviving set, and a
named-table route is rewritten through the backend. The route is withdrawn only
when every next hop is down.

A next hop's activity has two inputs, and neither owns it. BFD is the first: it
allows the next hop while its session is up, or while it is not BFD-tracked.
Device presence is the second: a next hop naming a declared on-demand interface
("Table selection and interface-only next hops") is allowed only while its
device is up. A next hop is active only while both allow it
(`nhState.refresh`), so a BFD session coming up never brings a member whose
device is absent into the group, and a device coming up never brings in a member
whose BFD session is down. A change to either input reprograms the route through
the same path: re-inserted into the Loc-RIB with the active set, or rewritten
through the backend, and withdrawn when no member is active. A withdrawal
removes what was last written (`routeState.programmed`), never the configured
route, so a route whose members were never active withdraws nothing, and a
removal never has to resolve a device that was not installed.

Static asks for the BFD service once, when it starts, and its registration
starts it after the bfd plugin (`StartAfter: ["bfd"]`) so the service exists by
then. When the BFD engine stops, every session's subscription closes: the next
hop forgets its session and is active again, untracked, as it is when static
runs without BFD (`routeManager.endVanishedBFDSession`).

A main-table route's weights reach the data plane through `nexthop.NextHop.Weight`
on the Loc-RIB path and `ECMPPath.Weight` on the best-change event. Both are one
octet, which is what the kernel's `rtnh_hops` and VPP's `fib_path` weight each
carry, so `staticPath` caps a configured weight above 255 rather than letting the
netlink route encoder wrap it.

A main-table route carries `RTPROT_ZE` (250), because fib-kernel writes it. A
named-table route carries `RTPROT_STATIC` (251), because the static plugin writes
it. The two never name the same entry, because they never name the same table.

The page said until 2026-09-07 that the two protocol numbers were shared and that
there was no collision, because fib-kernel owned sysrib-derived prefixes and
static owned config-driven ones. Both halves were wrong. Static stamped 251 rather
than 250, and nothing enforced the partition: the Linux FIB does not key on
`rtm_protocol`, so two writers at the default metric addressed one entry. The
partition is now true by construction rather than by convention.

## Table selection and interface-only next hops

Main-table routes live under `static { table default { route ... } }` (table 0),
while named-table static routes live inside top-level
`routing { table <name> { id <n>; static { route ... } } }` (augmented onto
`ze-routing-table-conf` by `ze-static-conf.yang`). Any non-`default` table name
placed under top-level `static { table <name> }` is refused with an operator
error pointing to `routing { table <name> { static { ... } } }`. The table name to
table ID mapping lives in the `routingtable` plugin, not inside static, because
policy routing and routing rules share the same registry. The tables of network
instances are not in it: each has the number that `network instance` gives it.

<!-- source: internal/plugins/routingtable/registry.go -- table name to ID registry -->
<!-- source: internal/plugins/routingtable/reference.go -- ze:reference "routing-table" source -->
<!-- source: internal/core/routingtable/config.go -- top-level routing-table config parsing -->
<!-- source: internal/plugins/routingtable/register.go -- plugin registration -->
<!-- source: internal/plugins/static/register.go -- candidateTables, verifyStaticSections -->
<!-- source: internal/plugins/static/config.go -- parseStaticConfig, parseRoutingTableStaticRoutes -->
<!-- source: internal/plugins/static/register.go -- candidateDeclaredNames, classifyDeclared -->
<!-- source: internal/component/iface/declared_dynamic.go -- DeclaredDynamicNames, dynamicKinds -->
<!-- source: internal/plugins/static/inject.go -- newNHState, nhState.refresh, programRouteLocked -->
<!-- source: test/static/static-named-table-unchanged.ci -- named-table direct kernel write -->
<!-- source: test/static/static-named-table-follows-data-plane.ci -- named-table backend follows configured data plane -->
<!-- source: test/static/static-table-interface.ci -- named-table interface-only next-hop -->
<!-- source: test/reload/static-route-in-new-table-reload.ci -- single-commit table and nested static reload -->
<!-- source: test/reload/routing-table-reload.ci -- live routing-table reload -->
<!-- source: test/plugin/show-rib-static-connected.ci -- show rib static across default and named tables -->
<!-- source: test/static/routing-table-local-and-rule.ci -- nested local routes, auto-load, live reload, and show routing rule -->

The registry is a package-level `atomic.Pointer[Registry]`. A plugin registers
itself in `init()`, which rules out constructor injection, and `bfdapi.GetService()`
had already set this pattern. The routing-table plugin publishes it at boot and
again at the apply of each reload that changes the tables, and a rollback
publishes back the tables the apply replaced.

Static does not resolve a route's table against that registry. It reads the
`routing` root (`ConfigReads`), so every commit that reaches static
delivers the candidate `routing` section beside the static one, and static
resolves against that section (`candidateTables`). Every participant verifies
before any applies, so a table added in the same commit as a route in it is not
in the registry yet when static verifies the route; resolving against the
candidate lets the two land together, and refuses a route whose table the
commit deletes.

An interface-only next hop reuses the `nextHop` struct with a zero `Address`
rather than a separate type. The kernel model treats `Gw` and `LinkIndex` as
independent fields, so a separate Go type would split what the kernel treats as
one thing. In YANG, `container next` inside the `forward` case holds
`list hop` and `list interface` as siblings, so a mixed ECMP group is valid at
the schema level.

Routes in a named routing table are not redistributed: the emit path returns early
when `throughLocRIB` says no. The same function decides where the route is
installed, so a named table is out of both the Loc-RIB and the redistribute bus.

Named routing tables also admit the `local { interface <name>; }` route action
(`actionLocal`), grafted onto `choice action` solely inside
`augment "/rt:routing/rt:table"` in `ze-static-conf.yang` (so YANG rejects `local`
under top-level `static { table default }` and in a network instance, and
`parseRoute` plus `staticPath` refuse it there as defense in depth). On Linux, `buildRoute` installs a
`local` route as `RTN_LOCAL` with `Protocol: rtproto.Static` (251), `LinkIndex`
resolved via `iface.ResolveLinuxIndex`, and `Scope: SCOPE_HOST` for IPv4
(`SCOPE_UNIVERSE` for IPv6); `removeLocalRoute` deletes it directly while the
interface resolves, or scans `RouteListFiltered` in `Table` for matching
`RTN_LOCAL` / `rtproto.Static` entries when the interface is already deleted.
The `local` container carries `ze:backend "kernel"`, so VPP refuses it through
the unified data-plane verdict and `toVPPRoute` returns an explicit error rather
than panicking. `routesEqual` compares `LocalInterface` so changing the target
interface reconciles the route on reload.
<!-- source: internal/plugins/static/yang/ze-static-conf.yang -- augment /rt:routing/rt:table, case local -->
<!-- source: internal/plugins/static/model.go -- actionLocal, staticRoute.LocalInterface -->
<!-- source: internal/plugins/static/config.go -- parseRoute, localOutsideRoutingTableError -->
<!-- source: internal/plugins/static/diff.go -- routesEqual -->
<!-- source: internal/plugins/static/backend_linux.go -- buildRoute, buildLocalNetlinkRoute, removeLocalRoute -->
<!-- source: internal/plugins/static/backend_vpp_linux.go -- toVPPRoute -->
<!-- source: internal/plugins/static/locrib.go -- staticPath -->
<!-- source: internal/plugins/static/inject.go -- emitRouteChangeID -->
<!-- test: internal/plugins/static/local_route_integration_linux_test.go TestStaticLocalRouteNetNS -->

An interface next hop is resolved TWICE for a main-table route, and the two
resolutions answer different questions. The static plugin checks resolvability
at APPLY, in `staticPath` (`checkNextHopResolvable`, calling
`iface.CheckResolvable`), not at verify, so a name that cannot be resolved does
not fail the transaction: the route is skipped with its reason, the rest of the
section commits, and the route is retried on the next apply ("One bad route does
not drop the section"). The FIB plugin resolves the typed index when it programs
the route (`iface.ResolveLinuxIndex` on kernel or `iface.ResolveVPPIndex` on
VPP), because the Loc-RIB carries the device NAME and an index is not stable
across a device replacement.
<!-- source: internal/plugins/static/locrib.go -- staticPath, checkNextHopResolvable -->

Some interfaces have no device for part of their configured life: iface creates
a pppoe-client's device only while its session is up. Static learns which names
are of that kind from the CANDIDATE `interface` section, read beside
`candidateTables` and for the same reason. `WantsConfig` delivers that section
with the static one, and verify asks iface's pure function
`iface.DeclaredDynamicNames` which of its names are dynamic, so static never
names an interface kind and a kind iface later creates the same way needs no
static edit. A delivery with no `interface` section declares no name. Verify adds
no refusal.

Verify records the answer on each next hop (`nextHop.Dynamic`), so the routes the
pending delivery holds, the apply and the journal's undo each carry the declared
set they were verified with. Apply classifies from that flag and never from what
iface has published, so a pppoe-client and a route through it committed together
do not depend on which participant applies first, and a rollback restores the
previous declared set with the previous routes. A route whose classification
changes is a changed route for the diff (`routesEqual`), so a commit that removes
the client and keeps the route reapplies it.

A next hop naming a declared name is a WAITING member: it is never resolved and
never skipped, and it stays out of the ECMP group (`nhState.waiting`,
`nhState.refresh`). Its route is held in the route map like any other: a mixed
group is programmed through its other active members, and a route with no active
member is withdrawn, or never written, and `show rib static` lists it with its
members inactive and not skipped. A next hop naming an undeclared name keeps the
resolve-or-skip path above.

The route manager watches each declared name a held route uses, once per name
however many routes and members use it (`linkWatch`, `link.go`). It subscribes
through `iface.Subscribe`, then reads the device's first state through
`iface.Resolve`, tracking the device's opaque `iface.LinkIdentity`
(`b.LinkIdentity()` and `ev.LinkIdentity()`) rather than a raw integer index,
so a change between the two still arrives as an event.
`LinkUp` makes the members naming the device active, and `LinkDown`, which the
iface monitor also sends when the device is deleted, makes them wait again. Each
change reprograms the routes whose membership moved, under the lock BFD's
watchers take. A main-table route is re-inserted into the Loc-RIB, and the FIB
plugin resolves the device again when it writes, so a session that comes back
under a new link identity is followed with no reload. A named-table route is
rewritten by static's backend, which resolves the device at that write. A device
that is up again under a new link identity, with the down event lost to a full
subscriber channel, still reprograms its routes.
<!-- source: internal/plugins/static/link.go -- linkWatch, ifaceLinks.state, routeManager.setLinkLocked -->

When the device is deleted, the kernel flushes every route through it, so the
withdrawal that follows finds nothing. Both removal owners answer that ESRCH as
done (`core-design.md`, section 16). Static's named-table removal names the
route by table, prefix, metric and protocol and no next hop, so it never has to
resolve a device that is gone.

Watches follow the committed set. Every apply, and the rollback that re-applies
the previous set, ends the watch of a name no held route uses any more, and
`shutdown` ends every watch and waits for its goroutine. Like the BFD service,
the link events are process-local, so a forked static never hears a device come
up and a route through it never installs (`warnIfExternal`).

## Two data planes, one resolver

The VPP backend is a separate sub-package so that a build without VPP does not
import govpp. It defines its own `Path` type with a `uint8` weight, which is the
VPP limit, so a caller translating from the parent's `uint16` weight caps it.

<!-- source: internal/plugins/static/backend_linux.go -- newStaticBackendForDataPlane, kernel multipath programming -->
<!-- source: internal/plugins/static/backend_vpp_linux.go -- newVPPStaticBackend, VPP backend selection -->
<!-- source: internal/plugins/static/register.go -- candidateDataPlane -->
<!-- source: internal/plugins/static/register_doctor_codes.go -- doctorCodeVPPChannel -->
<!-- source: internal/plugins/static/vpp/backend.go -- VPP route programming, toFibPath -->
<!-- source: internal/plugins/static/backend_other.go -- rejecting backend for non-Linux -->

Both backends resolve an interface next hop through the single `iface` resolver
using backend-typed accessors: the kernel backend calls
`iface.ResolveLinuxIndex` for the Linux kernel ifindex and the VPP backend calls
`iface.ResolveVPPIndex` for the VPP `sw_if_index`.

A VPP path via a next-hop address alone names no interface, and carries
`staticvpp.NoInterface` (~0), never 0. VPP reads `sw_if_index` 0 as `local0`:
`fib_path_create` makes any path whose `sw_if_index` is not ~0 an attached
next hop on that interface, so a 0 would never resolve the next hop.

**Both the named-table route backend and the iface backend follow the
configured data plane.** `candidateDataPlane` resolves the primary data-plane
selector (`config.ResolvePrimaryDataPlane`) from the candidate `interface`
section and schema default, never from whether `vpp.GetActiveConnector()` is
published. Under `kernel`, named-table routes always use the Linux kernel route backend
even if a VPP connector exists. Under `vpp`, named-table routes
open a GoVPP channel on demand (`newVPPStaticBackend`) and never fall back to
the Linux kernel: if no VPP connector is active or opening the channel fails,
static returns an operator error naming `doctor-static-vpp-channel`, logs and
raises that code on the report bus, and isolates the named-table route in
`skipped` so it retries on the next apply while main-table routes keep their
Loc-RIB path unaffected. As defense in depth, `iface.ResolveVPPIndex` atomically enforces the `"vpp"`
backend and rejects `0` (`local0`) or `^uint32(0)` through `Binding.VPPIndex()`.

A VPP that restarts while Ze runs holds no route, and a named-table route
committed before VPP connected for the first time is skipped until VPP is up.
Once the interface component finishes its pass on the first VPP connection,
a reconnect (`vpp/reconnected`), or form-1 adoption (`vpp/adopted`),
`iface.FollowDataplaneRestored` wakes static (`runStaticPluginWithStores`),
which closes the channel of the ended connection, opens a new one, and programs
every named-table route again (`reinstallAfterVPPRestart`); opening a fresh
channel and applying desired named-table routes settles any unknown outcomes
from while fenced without withdrawing active routes. A route VPP refuses is recorded as
skipped, as at a commit, and a route skipped before is tried again; when the
first connection takes it, `doctor-static-route-skipped` clears with no commit.
Main-table routes need nothing here, because `fib-vpp` programs them from the
Loc-RIB. Under `kernel` a VPP connect, reconnect, or adoption changes nothing.
<!-- source: internal/plugins/static/restored.go -- reinstallAfterVPPRestart -->
<!-- source: internal/plugins/static/register.go -- runStaticPluginWithStores -->
<!-- source: internal/component/iface/restored.go -- FollowDataplaneRestored, notifyDataplaneRestored -->
<!-- test: internal/plugins/static/restored_test.go TestStaticVPPRestartProgramsNamedTableRoutesAgain, TestStaticVPPRestartRecordsARouteItCouldNotProgram, TestStaticVPPRestartLeavesTheKernelPlaneAlone, TestStaticSkippedRouteGoesInAtTheFirstConnection, TestStaticVPPAdoptedReappliesNamedTableRoutes, TestStaticVPPAdoptedSettlesUnansweredAndLeavesKernelAlone -->

### A VPP that does not answer

Every request to VPP waits at most `ze.vpp.reply-timeout`, 10 seconds by default.
`vppStaticBackend` marks a missing answer with `errBackendReplyTimeout`, beside
the GoVPP error it wraps, so the always-on code can tell it from a refusal and
import no GoVPP package. A request that fails because the connection is gone gets
`errBackendLost`. It is no answer either, because a VPP process that is later
adopted can run on with the routes it has. A refusal and a non-zero `Retval` never match one of the two.

**Static sends nothing more in a pass once one request got no answer.** A
pass is one hold of `routeManager.mu`: a commit, a VPP reconnect, a BFD or device
event, or the plugin stop. The other named-table routes of the pass fail at once
with `errBackendNotAsked`. 100 routes would otherwise hold the lock for 1000
seconds, and `show rib static`, every BFD event and every commit would wait for
it. The apply budget static declares is 2 seconds plus one reply timeout
(`applyBudgetSeconds`), so a commit outlives that one wait. A pass with an
answering VPP is not affected, and main-table routes never are.

**A missing answer leaves the state of the route unknown**, because VPP can act
on the request later. `unansweredRoutes.routes` holds each such route until VPP
confirms it. The next pass that applies the configuration, or follows a
reconnect, sends the route again even when its configuration did not change, and
withdraws one that left the configuration or is skipped. A withdrawal for which
static cannot open a channel to VPP stays open too. A commit reaches static
when it changes a static route, a routing table, BFD or an interface
(`ConfigRoots`, `ConfigReads`). A BFD or device event sends only the routes it
changes. A change of the interface backend away from VPP forgets the open
routes, with a log line that names them. The warning then clears, and the log
does not say that VPP confirmed them.

**A route static already held keeps its state while it is open.**
`reprogramLocked` lists it in `skipped` with the reason and leaves its
`routeState` in `routes`, so its BFD sessions and link watches go on. A resend
goes through that state (`sendAgainLocked`), so a next hop that BFD holds down
stays out of the route. Only a refusal leads to a full apply, which builds new
state. When VPP leaves a reconnect unanswered, the route static asked for says
that VPP did not answer, and the others say that Ze did not send them. When the
last next hop of an open route goes down, static withdraws the route from VPP,
also when no install was confirmed.

While a route is open, `doctor-static-vpp-timeout` is an active warning on the
report bus, and it clears when no route is open any more.
`ze_static_vpp_reply_timeouts_total` counts the requests VPP left unanswered, not
the routes static then did not send. No timer sends the routes again.

A forked static never meets a missing answer. Its process holds no VPP
connection, so it opens no channel, skips every named-table route and raises
`doctor-static-vpp-channel`.
<!-- source: internal/plugins/static/unanswered.go -- sendLocked, reprogramLocked, sendAgainLocked, withdrawLeftoverLocked, withdrawUnansweredLocked, abandonUnansweredLocked, reportUnansweredLocked -->
<!-- source: internal/plugins/static/backend_vpp_linux.go -- asMissingAnswer -->
<!-- source: internal/plugins/static/register.go -- applyBudgetSeconds -->
<!-- test: internal/plugins/static/unanswered_test.go TestStaticStopsAskingASilentVPP, TestStaticRemovesARouteVPPDidNotConfirm, TestStaticSendsAgainAfterAnUnansweredBFDChange, TestStaticResendKeepsHeldNextHopOut, TestStaticBFDDownWithdrawsARouteVPPDidNotConfirm, TestStaticReconnectKeepsTheReasonOfTheRouteAsked, TestStaticLogsAConfirmationOnlyWhenVPPConfirmed -->
<!-- test: internal/plugins/static/backend_vpp_linux_test.go TestStaticReportsWedgedDataplaneAndKeepsIsolation, TestRejectionIsNotAWedgedDataplane, TestStaticApplyBudgetFollowsReplyLimit -->

### A path with no next-hop address

**A zero `netip.Addr` reports `Is4() == false`.** An address-less path was
therefore encoded as `PROTO_IP6` with an all-zero IPv6 next hop, even for an
IPv4 route. `toFibPath` takes the route prefix and derives the family from the
ROUTE when the next hop is unset. Any new address-less path type passes the
route family and never infers the family from the next hop.

## One bad route does not drop the section

A per-route failure was once joined into one error that failed the whole static
section. Now `applyRouteLocked` logs the failure, tears down the half-built
state, drops the route from the route map and records it in a skipped map.
`applyRoutes` returns nil, so the apply succeeds and the good routes stay
programmed.

Which failures a route can still be skipped for depends on where it is installed.
A named-table route is skipped for anything its backend refuses, netlink errors
included, and when VPP does not answer
([A VPP that does not answer](#a-vpp-that-does-not-answer)). A main-table route is skipped for anything `staticPath` refuses -- an
unresolvable next-hop device, a next-hop naming neither an address nor a device, a
metric this build cannot program -- because the Loc-RIB accepts every path it is
given. A next hop the candidate declares dynamic is never one of those: it waits
and is not resolved. A netlink error on a main-table route is reported by the FIB plugin as
`fib-sync-failure` instead, after the config transaction has already succeeded.

<!-- source: internal/plugins/static/diff.go -- diff engine and routesEqual short circuit -->
<!-- source: internal/plugins/static/doctor.go -- interface next-hop readiness check -->

A skipped route is kept out of the diff baseline, so the next apply retries it
and it clears once its device or backend appears. The skip is visible, never
silent: `show rib static | skipped` lists each such route with its `skip-reason`, and the
`doctor-static-route-skipped` check reports it too when static runs in the
daemon's process. A route VPP did not answer for is the exception: static can
still hold its state ([A VPP that does not answer](#a-vpp-that-does-not-answer)).

Replacing a live route with a now-unresolvable next hop skips the new route and
withdraws the old one, so that prefix is consistently unrouted across the FIB,
the announcement and `show rib static`. It is not a blackhole and it is retried on
the next apply.

## `show rib static` is answered by the static plugin

Skipped routes and named-table routes are the routes the Loc-RIB never holds,
so bare `show rib` cannot list them. The static plugin answers
`show rib static` (`show rib | limit protocol static`) as the `static` protocol
provider of `show rib`, from its own route manager, in either placement: every
programmed main-table route, every named-table route and every skipped route,
as rows of the `show rib` routes envelope (`docs/architecture/rib/unified-locrib.md`).
The plugin registers no other show command.

A route answers one row per next hop, and a blackhole, reject, or local route
one row with a null `next-hop` (for a `local` route, top-level `interface` holds
`LocalInterface` and `attributes.forwarding-action` is `"local"`). A row is
`selected` when static installed it: a member of the set last programmed
(`routeState.programmed`), or a programmed blackhole, reject, or local route. A
member that BFD or its absent device keeps out of the group,
every row of a route with nothing installed and every row of a skipped route
are not selected; which protocol the system RIB chose is bare `show rib`'s
answer. An installed member of a group of two or more carries the group's size
in `ecmp-paths`. `distance` is the route's own `distance` leaf, the override
the path carries, and null without it, because the Loc-RIB ranks the route at
the distance `rib { distance { static } }` declares. `table` is `default` for a
main-table route, the configured routing-table name for a named-table route, and
the name of the instance for a route of a network instance. The kernel table ID of
the last two is `table-id` under `attributes`; a routing table or an instance
renamed with its ID kept refreshes the name and reprograms nothing for routes
without BFD, while a route with BFD returns false from `routesEqual` and
reapplies so its BFD session moves to the new instance name. Under `attributes`
also sit the route's `forwarding-action`, `tag` and `description`, the row's
member `weight`, `bfd-profile` and `active` flag, and a skipped route's
`skip-reason`.

The provider adds one view, `| skipped`, which keeps the skipped routes. It is
static's own, so the dispatcher refuses it on a line that selects another
protocol, and the provider takes it out of the line before the shared query
reads the rest (`ribrows.AnswerKeeping`). Its hidden command, `show static rib`,
is reached through the dispatcher's provider forwarding alone.

The bare command lists every table. `show network instance red rib static` lists the
table of `red` alone, in either placement, and an instance with no static route answers
an empty list. The number of the table names the rows: `routing { table }` refuses the
numbers of the instances, so no routing table can be taken for one. For `default` the
answer is the main table, without the routing tables. `| limit table` compares the name
instead. A routing table and an instance can have the same name, and then
`show rib static | limit table red` lists the rows of both, told apart by
`attributes.table-id`. The hidden command declares the
instance form twice, from the one `commandDecls`: in Stage 1, and in-core for the
daemon's own proxy of it.
<!-- source: internal/plugins/static/instance.go -- answersFor -->
<!-- source: internal/plugins/static/register_shapes.go -- init, the in-core declarations -->
<!-- source: internal/core/routingtable/registry.go -- ValidateTableID -->
<!-- test: internal/plugins/static/show_rib_instance_test.go TestStaticAnswersOneInstance, TestShowRIBStaticLimitTable -->
<!-- source: internal/plugins/static/show_rib_provider.go -- ribProvider, routeManager.answerShowRIB, routeManager.ribRows, ribRoute.appendRows -->
<!-- source: internal/plugins/static/cmd_show.go -- forwardShowRIBProvider -->
<!-- source: internal/plugins/static/yang/ze-static-cmd.yang -- the hidden show static rib command -->
<!-- source: internal/plugins/static/yang/self_containment_test.go -- TestStaticCmdSchemaOwnsShowRIBProvider, the command YANG owns the hidden command -->

## Startup ordering and emit rules

The plugin loads when the config carries a top-level `static { }` root, OR
automatically when any `routing { table <name> { static { ... } } }` block is
present without a top-level `static { }` root. That auto-load is declared on
`routing-table`'s own `Registration` via `OptionalDependencies: ["static"]` and
`ConfigNeeds` targeting `["routing", "table", "*", "static"]` (`registry.AnyEntry`,
`registry.AnyValue`), which also surfaces `static` in `show config running | implied`.
`static` does NOT list `"routing-table"` in `Dependencies` (keeping the edge
cycle-free); it reads the candidate `routing` section through
`ConfigReads: ["routing"]` and parses both `static` and `routing`
sections in `verifyStaticSections`. `static` declares `HoldsBoot: true` and
`BootHoldRoots: ["routing"]` so a data-plane mismatch under either
`static` or `routing { table <name> { static { ... } } }` (such as a kernel-only
`local` route on VPP) refuses boot cleanly rather than pruning a mandatory
action. It also declares `OptionalDependencies: ["interface"]`, so static is
ordered into a later startup tier than the iface component and its next hops
resolve against a loaded backend. That edge declares no config need, so the
resolver pulls the interface plugin whenever static loads, with or without an
`interface` stanza; it is optional only in that a build without the interface
plugin still runs static.

A `static` block in a network instance loads the plugin too. The block is a second
declared root, `network/instance/*/static`, and a root through a list loads nothing
by itself. So static adds a config need for it to the `network-instance` plugin,
which owns the list (`registry.AddConfigNeed`).
<!-- source: internal/plugins/routingtable/register.go -- init, OptionalDependencies, ConfigNeeds -->
<!-- source: internal/plugins/static/register.go -- init, HoldsBoot, BootHoldRoots, ConfigReads, verifyStaticSections -->
<!-- test: internal/plugins/static/config_table_test.go TestStaticNestedTableAutoLoadAndLocal -->
<!-- source: test/static/routing-table-local-and-rule.ci -- auto-loading static from routing table nested static without a top-level static block -->

Startup configuration validates and retains the initial route set without
installing it. `OnStarted` binds the available BFD service; `OnRoutingActivate`
then applies that set, including named-table routes. Main-table route-install
RPCs are runtime operations, and redistribution subscribers in later startup
phases must exist before static emits its initial routes. This ordering applies
to both internal and external static, independently of system RIB placement.
After that, configure redelivery applies immediately. Transaction verify,
apply and rollback retain their separate pending and undo sets, and shutdown
withdraws the routes actually applied.

The interface component applies before static, at the start and in a commit, so the
VRF device of an instance is there when static installs the routes of the instance.
A commit that finds the device missing makes it again first.
<!-- test: internal/component/plugin/server/reload_instance_device_test.go TestInstanceEngineAppliesAfterInterfaces -->
<!-- source: internal/plugins/static/register.go -- registerStaticCallbacks -->
<!-- test: internal/plugins/static/startup_routes_test.go TestStaticStartupRoutesWaitForAllPluginsReady -->

Emit tracking uses a per-route `emitted` flag. A replacement, forward or
blackhole or reject on either side, emits no remove, which avoids a
redistribute flap; the new route emits an add, which is idempotent for the
consumer. A forward route whose next hops are all down is withdrawn.

## Config format traps

- `Tree.ToMap()` serializes a YANG list as `map[key]value`, not as an array of
  objects with the key as a field. A parser written against the array form
  never matches the daemon's runtime format, and unit tests fed array-shaped
  JSON will still pass. Every plugin config parser uses the map form.
- `netlink.Route.Table` 0 (`RT_TABLE_UNSPEC`) and 254 (`RT_TABLE_MAIN`) both
  mean the main table. Routes written with 0 are read back as 254, so the list
  path normalizes 254 to 0.
- `show rib static` lists the IPv4 routes before the IPv6 ones, each family in
  address order then prefix length, and a prefix's main-table route before those of
  the other tables, so a prefix's rows are contiguous, as the `show rib`
  counters need.

<!-- source: internal/plugins/static/config.go -- map-keyed tree traversal, table resolution -->
<!-- source: internal/plugins/static/eventbus.go -- event bus integration -->
<!-- source: internal/plugins/static/logger.go -- plugin logger -->
<!-- source: internal/plugins/routingtable/logger.go -- routing-table plugin logger -->
