# The Unified Loc-RIB

Ze had two RIBs: a BGP-shaped one (Adj-RIB-In per peer, plus best-among-BGP) and
a kernel-facing one in sysrib. Cross-protocol arbitration happened in the
kernel. One store now holds candidates from every source, runs cross-source best
path, and feeds the kernel FIB through the existing event plumbing.

<!-- source: internal/core/rib/locrib/candidate.go -- Path, AdminDistance, pathKey -->
<!-- source: internal/core/rib/locrib/entry.go -- PathGroup, selectBest -->
<!-- source: internal/core/rib/locrib/manager.go -- RIB, NewRIB, Insert, InsertForward -->
<!-- source: internal/core/rib/locrib/change.go -- the Change stream -->
<!-- source: internal/core/rib/locrib/default.go -- the process-wide set and its main table -->
<!-- source: internal/core/rib/locrib/table_set.go -- one Loc-RIB per route table -->
<!-- source: internal/core/rib/locrib/shard.go -- sharded Loc-RIB -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Thomas said (voice-transcribed): "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side and need no developement to ensure they work. external plugin which may need what the RIB need are out of scope ATM." | Owing work for a forked system RIB, or any other forked plugin, to decode an address family the daemon implements, since both are built from the same commit; treating an address family that only an external plugin introduces as in scope for the RIB at the moment | plan/release/features/spec-show-rib-3-sysrib.md | 2026-12-16 |

## Owner requirement: internal and external system RIB

On 2026-11-12, Thomas rejected the proposal to make the system RIB internal-only:

> Please change it so we support it both from internal and external correctly.

The registered runtime obtains an authoritative local reader or a selected feed
over the SDK. Both use the same forwarding evaluator; BGP observation events
are not an alternate system-RIB input. The daemon proof is paired: a base
`test/plugin/` case runs the system RIB internal and its `-forked` twin runs
it as a `ze plugin rib` subprocess, both against a real kernel in the per-test
namespace launcher (`netnsSelections`, `internal/le/test/qemu/netns_linux.go`).
`sysrib-slow-reader-reset.ci` and `sysrib-forked-producer-kernel.ci` exist in
the external form only, and the four `rib-import-tag-*` cases also cross the
static producer's placement.
<!-- source: internal/component/sysrib/register.go -- runRouteViewPlugin -->
<!-- source: internal/component/sysrib/route_view_worker.go -- consume -->

The consumer transport is the six `route-view-*` operations in
`docs/architecture/api/process-protocol.md`, "System routing views". It keeps
admission and cross-source selection in the daemon's Loc-RIB. Both execution modes must
preserve distances, next-hop resolution, ECMP, candidate inspection,
configuration changes, FIB output, and recovery. An external-run refusal or
an internal replacement for the configured subprocess does not meet the
requirement.

## The decisions

**The external selected projection is a reader, not a second Loc-RIB.**
`selectedProjection` stores the authority's selected paths in the generic prefix
store. It validates and owns a whole page before applying it. Snapshot pages,
including reconciliation tombstones, stay private until the completion marker;
then the completed view becomes readable. It holds the routes of every route
table, each under its table's number, and answers a longest match in the table
asked. An entry that names no table, or a table no route can hold, is refused.
Deltas apply as a whole before the
caller resolves dependent routes. A reset makes the reader unavailable, which
is distinct from a completed empty table. The projection does not admit paths,
rank distances, evaluate policy or retain hidden candidates.
<!-- source: internal/component/sysrib/projection.go -- selectedProjection, Apply, Synchronized, LPM -->

The projection preserves resolved administrative distance, metric and recursive
flags, AIGP and tag presence, primary and backup forwarding metadata, and the
complete equal-cost set. Per-member source ownership, labels and Service SIDs are retained beside
the local `NextHop` value, which carries gateway, device, on-link state and
weight. Both readers copy that metadata into the forwarding cache. Promotion
uses the promoted member's labels and SID for the primary FIB fields. Protocol
and family names are looked up in the sealed registrations.
Wire input never creates a registration.
<!-- source: internal/component/sysrib/projection_path.go -- projectionPath, prepare -->
<!-- source: internal/component/sysrib/projection.go -- newSelectedProjection -->
<!-- source: internal/component/sysrib/route_view_forwarding.go -- prepareRouteViewSelectedMetadata -->
<!-- source: internal/component/sysrib/route_view_worker_local.go -- prepareRouteViewLocal -->
<!-- source: internal/component/sysrib/ecmp.go -- siblingPath -->

The authority supplies the forwarding group through `PathGroup.ForwardingMembers`.
Another source may contribute the primary's address and device with its own
labels and permission. Only a member owned by the primary's source is excluded
for naming the primary target.
It combines the primary producer's explicit or intra-source group with admitted
paths from other protocols at the same distance and metric. Each other path
contributes its primary target and its complete explicit `Path.ECMP` group,
with that path's source, labels and Service SID on every target. A path whose
usable targets exist only in `Path.ECMP` contributes those targets without
inventing a primary; a path with neither contributes nothing. A path whose
`RouteType` discards is no member and takes none, even when it names a next hop:
a BGP aggregate names the NEXT_HOP it advertises. The system RIB programs a
discard whether or not that hop resolves. Primary selection
keeps its distance, metric and first-seen ordering. Each member retains its
numeric source until export. On the wire, an optional member `protocol` names a
different registered owner; omission means the primary's protocol owns that
member. Both readers resolve ownership before applying FIB permissions.
Identical targets from different sources remain distinct until that permission
filter runs, so withholding one source cannot hide another source's permitted
path. The system RIB then shapes the group it publishes, in this order: it
resolves each gateway, adds the LDP labels, drops Implicit NULL from each label
stack, drops the members that repeat the primary, merges the members that share a
gateway and device, and bounds the group.

A member repeats the primary when its gateway, device and final label stack are
the primary's. When the entry has a Service SID the labels are not compared,
because the SID replaces them for every member. It is dropped when the two were looked up in different tables, and
from every IPv6 route. A repeat in an IPv4 route whose lookups share a table is
kept. Linux 6.12 decides this: it refuses a whole IPv6 route that repeats a next
hop (`ip6_route_info_append` in `net/ipv6/route.c`), and takes a repeated IPv4
next hop and gives it both shares (`fib_get_nhs` in `net/ipv4/fib_semantics.c`).
So two IPv4 gateways behind one next hop load that next hop twice, while a path
leaked from another table adds no share.

`show rib` lists the group as selection holds it, so there one gateway looked up
in two tables is two next hops.

Withholding a member also releases its gateway and Service SID dependencies;
permitting it again restores them from the retained selected value. Untracking
always releases prior dependencies, including when their owner is now withheld.
`Change.ECMP` and `ECMPMembers` retain their intra-source contract for protocol
observers. The selected forwarding view carries the complete group.
<!-- source: internal/core/rib/locrib/forwarding_members.go -- ForwardingMembers, equalCostPath, equalCostMember -->
<!-- source: internal/component/sysrib/sysrib.go -- resolvedFibEntry -->
<!-- source: pkg/plugin/rpc/route_view.go -- RouteViewNextHop -->
<!-- source: internal/component/sysrib/ecmp.go -- siblingProtocol, ecmpGroup, sortECMP, finishECMP, programmedTarget, selectedTarget, withoutPrimary -->
<!-- test: internal/component/sysrib/route_tables_test.go -- TestSysRIBPublishesOneNextHopForTwoTables, TestSysRIBRepeatOfThePrimaryNextHop, TestSysRIBComparesTheLabelsLDPAdds, TestSysRIBFullGroupLosesNoNextHopToARepeat, TestShowRIBJoinsMemberByNextHopTable -->

The FIB event carries labels on each equal-cost member and one Service SID for
the entry. A promoted member supplies that entry-level SID. The selected-view
metadata does not add another SID field to the FIB event.
<!-- source: internal/component/sysrib/events/events.go -- BestChangeEntry, ECMPPath -->
<!-- source: internal/component/sysrib/fibimport.go -- fibChange -->

Member Service SIDs participate in next-hop dependency tracking. A resolved
equal-cost group excludes a member whose own SID does not resolve. Losing or
restoring its covering route re-evaluates the prefix without a producer update.
The winner's existing SID reachability check still applies before promotion.
A Service SID, the route's own or a member's, is always looked up in the main
table, whatever table holds the route and whatever table its next hop names.
<!-- source: internal/component/sysrib/fibimport.go -- trackNextHops, untrackNextHops -->
<!-- source: internal/component/sysrib/sysrib.go -- resolveECMPMemberWithLDP, fibEntry -->

**The Loc-RIB lives in `internal/core/rib/locrib/`, not inside a component.**
BGP is a candidate source and a reader. Sysrib is a candidate source and the FIB
consumer. Neither owns the store.

**The Loc-RIB is a set of stores, one per route table.** `TableSet` holds one
`RIB` for each table, named by its kernel number: `254` is the main table, whose
store always exists, and `1000` to `1999` are the tables of network instances.
`TableSet.Table` creates the store of any other table when a route first needs
it and refuses a number no route can name, `0` included
(`networkinstance.ValidateRouteTable`, the one check of the tables a route may
name). `TableSet.Lookup` creates nothing. One prefix in two tables is two
routes: each store selects its own best, and neither can withdraw the other's.
A `RIB` keeps its keys of family and prefix, and the insert path does nothing
per route for the table beyond copying a number.

`locrib.DefaultTables()` returns the process-wide set, and `locrib.Default()`
returns the main table of that set. Every producer in the tree installs in the
main table. Five of them — `connected`, `static`, `isis`, `ospf`, and `bgp-rib`
— also install the routes of a network instance in the table of that instance.
A plugin can name another table in `route-install`
(`docs/architecture/forked-route-install.md`). Both answer nil in a forked
plugin.
<!-- source: internal/plugins/ospf/spf_wiring.go -- engine.initSPF, engine.initSPFWithLocRIB -->
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- createInstanceManager, teardownInstance -->

`TableSet.OnChange` subscribes a handler to every table, those created later
included: a new store is subscribed before any caller can reach it, so no
handler misses its first route. `Change.TableID` names the table of the store
that dispatched the change, and `RIB.notify` writes it, the one place a change
leaves a store. Tables share no lock, so a set-level handler can run for two
tables at once. `RIB.OnChange` still subscribes to one table.

`Path.NextHopTableID` names the table the path's next hops are looked up in.
Zero means the route's own table, and an insert stores the route's own number as
zero, so one target has one spelling. Each equal-cost member carries the value
of its own path, and one gateway in two tables is two targets. The field follows
the `Labels` contract: out of `key()`, in `Equal`. A plugin sets it with
`next-hop-table-id` in `route-install`. No producer in the tree sets it yet.

**The system RIB resolves, orders and publishes per table.** It keys every
selected route, installed entry and ledger row by table, family and prefix. It
holds one next-hop resolver per table (`nhResolvers`), created when a route
first needs it, so a router with only the main table has one. A next hop is
looked up in the table its path names, or in the route's own table when it
names none, and a recursive chain stays in the table it started in. A changed
cover re-evaluates the routes, of any table, whose next hop was looked up in the
cover's table, and no other.

A publication puts a cover ahead of the routes that resolve through it, and only
an entry of the table a route resolves in counts as its cover. Every published
entry, a withdrawal included, names its table in `table-id`, `254` for the main
table, and names `next-hop-table-id` when the next hop was looked up in another
table. A route that leaves a table is a removal there, so the system RIB
withdraws it from that table by number. It never relies on a FIB writer to find
the old copy from a later add in another table.
<!-- source: internal/component/sysrib/route_tables.go -- nhResolvers, gatewayTable, nhDependent -->
<!-- source: internal/component/sysrib/forwarding_order.go -- orderForwarding -->
<!-- source: internal/component/sysrib/sysrib.go -- withdrawal, cascadeChanges -->
<!-- test: internal/component/sysrib/route_tables_test.go -- TestSysRIBResolvesInRouteTable, TestSysRIBWithdrawsFromTheTableARouteLeaves -->

The shard metrics `ze_locrib_shard_inserts_total`,
`ze_locrib_shard_removes_total`, `ze_locrib_shard_lookups_total` and
`ze_locrib_shard_depth` carry the labels `table`, `family` and `shard`. The
`table` text is built once, when the store is created.
<!-- source: internal/core/rib/locrib/table_set.go -- TableSet, Table, Lookup, Tables, OnChange, Reselect -->
<!-- source: internal/core/rib/locrib/default.go -- DefaultTables, Default -->
<!-- source: internal/plugins/connected/instance.go -- openStore -->
<!-- source: internal/plugins/static/instance.go -- openStoreLocked -->
<!-- source: internal/core/rib/locrib/manager.go -- newRIB, TableID, notify, insert -->
<!-- source: internal/core/rib/locrib/candidate.go -- Path.NextHopTableID, ECMPMember -->
<!-- source: internal/core/rib/locrib/metrics.go -- shardLabels -->
<!-- source: internal/core/networkinstance/validate.go -- ValidateRouteTable -->
<!-- test: internal/core/rib/locrib/table_set_test.go -- TestTableSetIsolatesOnePrefix, TestTableSetSubscriberSeesLaterTable -->

**The generic store is `internal/core/rib/store/` and imports nothing from
BGP.** `Store[T]` is BART-backed. `nlrikey.go` holds `NLRIToPrefix` and
`PrefixToNLRI`, keyed on `family.Family`. The map fallback stays behind
`-tags maprib` for benchmarking parity.

**ADD-PATH collapsed into the value layer.** The store no longer bifurcates
between a trie and a `map[NLRIKey]T`. BART is the only prefix index.
Per-path-id semantics live in BGP storage's `pathSet`, and locrib's
`PathGroup.Paths` is keyed by `(Source, Instance)`. BGP elects one best path
per prefix across every peer and ADD-PATH path before it mirrors anything, so
it writes one path per prefix at Instance 0 (`bgpLocRIBInstance`). BGP
labeled-unicast (SAFI 4, RFC 8277) mirrors into the matching unicast family
(SAFI 1) at `bgpLocRIBInstanceLabeled` (Instance 2), so BGP-LU arbitrates
against OSPF, IS-IS, static, connected, RSVP-TE and BGP unicast in one
`PathGroup` without colliding with plain BGP unicast (`Instance 0`) or
aggregates (`Instance 1`). ADD-PATH sessions gain
longest-prefix match and iteration. A caller that needs per-path-id lookup puts
a path-id map in the value layer.
<!-- source: internal/component/bgp/plugins/rib/storage/pathset.go -- value-layer ADD-PATH wrapper -->
<!-- source: internal/component/bgp/plugins/rib/rib_remote.go -- bgpLocRIBTarget, bgpLocRIBInstanceLabeled -->

**Cross-source best path runs off a distance table.** `Path.AdminDistance
uint8` orders before metric inside `selectBest`. The defaults follow Cisco and
Juniper, and `rib { distance { } }` overrides each of them. The Loc-RIB owns the
number: producers hand a path over without one, and every insert writes
`AdminDistance` from `resolvedDistance`, which reads the declaration for the
path's protocol from `internal/core/rib/distance` (BGP picks `ebgp` or `ibgp`
by `IsEBGP`). A path's `DistanceOverride`, set by a static route's own
`distance` or an accepting import chain, wins over the declared value for
that path alone. A protocol
neither declared nor in the bootstrap table ranks at `UndeclaredDistance` (255),
never at zero. When sysrib publishes a changed declaration it calls
`(*RIB).Reselect`, which re-resolves every stored path, re-runs selection, and
dispatches a `ChangeUpdate` for each prefix whose best or equal-cost set moved,
so a reload re-ranks the routes already installed and the FIB follows. The
system RIB calls `TableSet.Reselect`, which does it over every table.
<!-- source: internal/core/rib/locrib/distance.go -- resolvedDistance, DistanceProtocol, Reselect -->
<!-- source: internal/component/sysrib/route_view_distances.go -- applyDistances -->
<!-- source: internal/core/rib/locrib/policy.go -- admit -->

**A local aggregate leaves its own source no other route for its prefix.**
`bgp-rib` marks the discard path of a `bgp aggregate` with
`Path.LocalAggregate`. While that path stands, `selectBest` ranks no other path
of the same source for that prefix, so a route BGP learned for exactly the
aggregate's prefix is not selected, whatever its distance or metric. Paths of
other sources still rank against the aggregate by distance, then metric. An
aggregate that an import chain hides takes nothing out of selection. The learned
path stays stored, and is selected again when the aggregate goes.
`PreviewSelected` applies the same rule to a path that is not installed yet.
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->
<!-- source: internal/core/rib/locrib/prospective.go -- PreviewSelected -->
<!-- source: internal/core/rib/locrib/candidate.go -- Path.LocalAggregate -->
<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- aggregateDiscardPath -->
<!-- test: internal/core/rib/locrib/local_aggregate_test.go TestLocalAggregateIsSelectedOverItsSourcesRoutes, TestSupersededRouteIsNoForwardingMember -->

**An import gate judges every path before it is stored, and a rejected path
is kept hidden.** Every write ends in `(*RIB).insert`, so the gate sits there
and no source can skip it. `internal/core/rib/policy` carries one immutable
`Snapshot` through an atomic pointer: a compiled chain per source and one
central chain (`rib filter import`). `Snapshot.Evaluate` runs the source's chain,
then the central chain, which sees the tag the first one set; an answer that
is not an accept rejects, so a chain that cannot answer fails closed. Insert
reads the snapshot before it takes the shard lock and judges the path in
`admit`. When no chain is configured the snapshot is nil, so the gate is the
pointer load and the nil check, with no allocation, on the BGP full-table path.
Under the lock insert reloads the pointer and judges the path again if a newer
snapshot was published in between, because that snapshot's re-selection pass
may already have run over the shard.

A rejected path is upserted with `Path.Hidden` set. The RIB owns that flag, as
it owns `AdminDistance`, so a producer's value is discarded. `selectBest` and
`siblingNextHops` skip hidden paths, so `Best`, `LPM` and every `Change` leave
them out. A group whose paths are all hidden has no best, the same as an empty
group, so its subscribers see `ChangeRemove` and sysrib withdraws the FIB entry.
A hidden path stays stored, so `Lookup`, `Inspect` and `Iterate` still list it.

`LPM` skips groups whose paths are all hidden and returns the most specific
cover with a selectable path, including a default route. Each shard first
looks up its longest covering prefix; only a hidden-only match triggers exact
ancestor lookups, bounded by 32 for IPv4 or 128 for IPv6. The most specific
selectable result across the shards wins.
<!-- source: internal/core/rib/locrib/manager.go -- LPM -->

`Path.HiddenBy` names the chain that hid it (`ChainRoleSource` or
`ChainRoleCentral`), copied from the `RejectedBy` field of the verdict
`Snapshot.Evaluate` returned. It is one byte, in `Equal` and out of `key()`, so
`show rib` reports the verdict the RIB acted on rather than a fresh
evaluation. A path no chain rejected carries `ChainRoleUnspecified`.

The policy metrics are kept in the same shard lock as the upsert, with no
allocation: `ze_rib_policy_hidden_paths{source}` moves when a stored path
changes between hidden and selectable or a hidden path is removed, and
`ze_rib_policy_rejected_total{source,chain}` counts every producer offer a
chain rejects. A `Reselect` re-judgement counts a rejection only when the
verdict changes, so recommitting an unchanged chain adds nothing. The series
are pre-bound per source and chain when the policy plugin hands the registry
to `locrib.SetPolicyMetricsRegistry`; the hidden counts are kept whether or not
a registry is bound.
<!-- source: internal/core/rib/locrib/policy_metrics.go -- accountStored, accountRemoved, SetPolicyMetricsRegistry -->
<!-- source: internal/core/rib/policy/policy.go -- ChainRole, Verdict.RejectedBy -->
An accepting chain may set `distance`, which writes the `DistanceOverride`
pair, and `tag`. Those set actions are applied to a copy of the producer's
own values. The path keeps those values unexported beside the values in
effect, so each evaluation starts from what the producer offered and a reload
never applies a set twice.

`locrib.PublishPolicy` publishes a snapshot and then calls
`TableSet.Reselect` on the process-wide set, which re-judges the store of every
route table. A table created during that pass judges its first route by the new
snapshot, because the snapshot is published first. `Reselect` judges every stored path again from the producer's
values, hidden paths included. It then re-ranks and dispatches `ChangeAdd` for a
prefix it re-admits, `ChangeRemove` for one it hides, and `ChangeUpdate` where
the best or the equal-cost set moved. Relaxing a filter therefore installs the
path with no producer event, and tightening one withdraws it.
<!-- source: internal/core/rib/policy/policy.go -- Snapshot, NewSnapshot, Evaluate, Set, Current -->
<!-- source: internal/core/rib/locrib/policy.go -- admit, producerPath, PublishPolicy -->
<!-- source: internal/core/rib/locrib/manager.go -- insert, siblingNextHops -->
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->
<!-- source: internal/core/rib/locrib/distance.go -- reselectShard, dispatchReselected -->

**A route of the previous run is a stale path, and it competes as any other.**
RFC 4724 Section 4.1 has a Restarting Speaker retain the forwarding state of its
BGP routes and mark them stale until it has selected routes again. A source with
no path in the Loc-RIB loses every prefix to the next protocol, so a retained
route has to be a candidate here. `RIB.InsertStale` stores one with `Path.Stale`
set. The import gate, the distance and the metric apply to it, and neither
`selectBest` nor the forwarding members read the mark. A worse route is then
stored behind it with no change dispatched, and a better one is selected at once.
The Loc-RIB learns a mark and a source number here, and nothing of BGP.

The RIB owns the mark, as it owns `Hidden`: `InsertStale` sets it, `Insert` and
`InsertForward` clear it whatever the producer wrote, and `Reselect` keeps it. It
is out of `key()` and in `Equal`. A fresh path therefore takes the place of the
stale one of its `(Source, Instance)`, and dispatches a `ChangeUpdate` even when
no other field moved, because the kernel route a consumer left alone then needs
its refresh. The other direction is refused: `InsertStale` never replaces a path
that is not stale.

Three sweeps end the wait, and each promotes the next candidate as `Remove` does:

| Call | Removes the stale paths of one source in |
|------|------------------------------------------|
| `RIB.RemoveStaleFamily` | one family of one table, under one path instance |
| `RIB.RemoveStale` | every family of one table, which is one network instance |
| `TableSet.RemoveStale` | every table |

The family sweep names the family and the instance the Loc-RIB stores under. BGP
stores labeled unicast under the unicast family with an instance of its own, so
the end of the unicast wait leaves the stale labeled paths, and the reverse.

`internal/component/bgp/retainedroutes` is the caller. At a restarting start it
stores each recorded route that the forwarding plane still holds with
`InsertStale` (`Start.putBack`). It runs the family sweep when BGP has selected
the routes of one family (`wait.familyComplete`), and the table sweep when the
wait of a network instance ends (`wait.release`). No component calls the sweep
over every table.
<!-- source: internal/core/rib/locrib/stale.go -- InsertStale, RemoveStale, RemoveStaleFamily -->
<!-- source: internal/component/bgp/retainedroutes/start.go -- putBack -->
<!-- source: internal/component/bgp/retainedroutes/wait.go -- familyComplete, release -->
<!-- source: internal/core/rib/locrib/candidate.go -- Path.Stale -->
<!-- test: internal/core/rib/locrib/stale_test.go TestLocRIBStaleCandidateCompetesAndIsSwept, TestLocRIBFreshInsertReplacesStale, TestLocRIBSweepStaleByFamilyAndSource -->

The system RIB programs nothing for a stale winner, because the kernel already
forwards on it. It records the route as the best one, takes no next-hop tracking,
and declines it in the cascade and in the permission sweep too. Prefixes with no
stale winner are programmed at once. A fresh path in the place of the stale one is
published with every field equal, so the kernel route is refreshed. The mark
reaches a forked system RIB as `stale` on the selected path.

This holds only while the kernel can still have that route. When Ze programmed a
better route for the prefix in this run, or removed one, the retained route is
gone. The stale path is then programmed as any other when it wins the prefix
back, or no route would forward the prefix until BGP selects routes again.
<!-- source: internal/component/sysrib/stale_winner.go -- retainedByKernel, recordInstall, forgetInstall -->
<!-- source: internal/component/sysrib/sysrib.go -- recomputeForwarding, cascadeRecompute -->
<!-- source: internal/component/sysrib/fibimport.go -- trackNextHopGroup, applyFIBImport, fibStateChange -->
<!-- test: internal/component/sysrib/stale_winner_test.go TestSysRIBDeferralRetainsBGPWinnerOverIGP_LocalAndForked, TestStaleWinnerIsProgrammedOnceTheKernelLostItsRoute, TestRemovedRouteRecordLeavesWithThePrefix -->

**A planned restart can make the Loc-RIB refuse one source.**
`TableSet.RefuseSource` makes every table, those created later included, ignore
each later insert, removal and stale sweep of that source, with no change
dispatched. The sessions a stopping BGP closes then withdraw nothing from the
kernel, whether `bgp-rib` is internal or forked, because both write here. The
stored paths stay and still compete, and the other sources go on. Writers check
the refusal under the shard lock, and `RefuseSource` takes each shard lock once
before it returns, so no change of the source follows its return. Nothing lifts a
refusal, because the process ends next. While no source is refused, the check
costs an insert one atomic load and a nil check. The BGP reactor calls it when it
stops for a planned restart, before it closes a session
(`Reactor.StopForRestart`).
<!-- source: internal/component/bgp/reactor/reactor.go -- StopForRestart -->
<!-- source: internal/component/bgp/reactor/restart_start.go -- keepRoutesForRestart -->
<!-- source: internal/core/rib/locrib/refused_source.go -- RefuseSource, refusedSources, joinWriters -->
<!-- source: internal/core/rib/locrib/manager.go -- insert, Remove, removeShardChunk -->
<!-- test: internal/core/rib/locrib/refused_source_test.go TestLocRIBRefusesClosedSource, TestRefuseSourceWaitsForChangeInFlight -->

**The policy plugin is the only publisher of the snapshot.** A plugin whose
config holds an attachment declares it from its own `init()` with
`policy.MustRegisterRIBImport`. `isis`, `ospf`, `static` and `connected` fill
a source chain. `sysrib` fills the central chain from `rib`. The registration
adds the attachment's root to the config reads of the policy plugin, which
runs in the engine.

Its config transaction parses every chain at verify (`parseRIBImports`), so a
wrong chain fails the commit before anything changes. At apply,
`installRIBImports` compiles the chains into one snapshot and calls
`locrib.PublishPolicy`. A config with no chain publishes nil. An apply that
finds nil already published publishes nothing.
<!-- source: internal/component/policy/rib.go -- MustRegisterRIBImport, RIBImport -->
<!-- source: internal/component/policy/rib_compile.go -- parseRIBImports, installRIBImports, compileRIBSnapshot -->
<!-- source: internal/component/policy/register.go -- addPolicyConfigRead -->

**A filter type runs at the gate through an in-process route evaluator.** The
gate runs on every insert, from several shards at once, so it never calls a
plugin process. A filter type that a Loc-RIB attachment can use registers a
compiler with `policy.MustRegisterRouteEvaluator` from its own package. The
compiler turns the config of one instance into a zero-allocation function that
judges a route by value and returns a three-way `RouteVerdict` (`Accept`,
`Deny`, or `Continue`) plus `ribpolicy.Sets`. `statement` and `family-filter`
register one (`prefix-list` is a pure-data list referenced inside a statement's
`when` block rather than a direct chain evaluator).

Verify refuses a chain that names a type with no evaluator, a pure-data list,
or a `<plugin>:<filter>` reference. A compiled `RouteChain` runs each evaluator
in order: `RouteVerdictDeny` rejects immediately, `RouteVerdictAccept` folds
sets and accepts immediately (bypassing later evaluators and `final`), and
`RouteVerdictContinue` folds sets, updates the route view (`Tag`, `Metric`) for
the next evaluator, and advances. After the last evaluator continues, `final`
decides. Inside a `statement`, `action next` folds sets into the route view and
advances to the next rule (or `default` after the last rule), while
`action continue` exits the statement past `default` with `RouteVerdictContinue`.
<!-- source: internal/component/policy/rib.go -- RouteVerdict, RouteEvaluator, RouteEvaluatorCompiler, MustRegisterRouteEvaluator -->
<!-- source: internal/component/policy/statement.go -- compileStatementRouteEvaluator, evaluateStatementRoute -->
<!-- source: internal/component/policy/rib_compile.go -- readRIBChain, compileRIBChain, RouteChain.Evaluate -->
<!-- source: internal/component/bgp/plugins/filter_family/rib_evaluator.go -- compileRouteEvaluator -->

**A Path carries its whole next-hop set, not one address.** `NextHop` is the
route's gateway, `Interface` names its outgoing device, and `Weight` gives
that next-hop's share of the group. `OnLink` identifies a protocol-established
link-layer adjacency, including one outside the interface's IP subnet.
Sysrib preserves that adjacency instead of recursively replacing its gateway.
Recursive resolution carries the terminal device and adjacency marker into the
FIB. `ECMP` members carry the same forwarding metadata; a device-only member is
a usable path without a gateway. Dependencies include recursive members, so a
covering-route change can replace or remove one member while keeping the others.
Live changes and replay use the same resolved group.

`Interface`, `OnLink`, `Weight`, `PathMTU`, `NextHopTableID` and `SRv6SID` follow the `Labels` contract. They
are excluded from `key()`: changing a source's forwarding target or path MTU updates the
same path. `Equal` compares them so the change reaches the FIB (including a
`PathMTU`-only change on an RSVP-TE ingress LSP, which `recomputeForwarding`
and `installedPath.matches` both compare). `ECMP` stays out
of both. The authoritative forwarding comparison includes source ownership,
targets, next-hop tables, labels and Service SIDs. A sibling ownership or metadata change advances the revision and emits an
update even when the winner and target set remain unchanged. Hidden and
unequal-cost paths do not enter that comparison. `PathMTU` and the Service SID survive
local changes, forked route-install RPC, external selected views (`RouteViewPath` and `BestChangeEntry`) and replay.

Insertion resolves the offered path's distance once before comparison and
storage. An unchanged effective path, including its explicit ECMP set, needs
no temporary member copies. The upsert still stores the latest producer values
and accounts for every rejected offer. A notification borrows an explicit
intra-source next-hop slice directly from the path.
<!-- source: internal/core/rib/locrib/candidate.go -- Path.Equal -->
<!-- source: internal/core/rib/locrib/manager.go -- siblingMembers, siblingNextHops, insert, Remove -->
<!-- source: internal/core/rib/locrib/entry.go -- upsert -->
<!-- source: internal/core/rib/locrib/forwarding_members.go -- equalForwardingMemberSets -->
<!-- source: internal/core/rib/locrib/distance.go -- dispatchReselected -->

The fields an import chain reads follow the same contract. `Tag` is meaningful
only with `HasTag`, because 0 is a real tag. `Level` is the IS-IS level of the
route SPF already chose. `OSPFRouteType` is the OSPF path type, which is not
`RouteType`, the forwarding action. `Hidden` follows them too. All four are
out of `key()` and in `Equal`, so a re-advertisement with a new tag updates the
same path and reaches consumers.
<!-- source: internal/core/rib/nexthop/nexthop.go -- the NextHop value type -->
<!-- source: internal/core/rib/distance/distance.go -- the declaration seam the Loc-RIB reads -->

**The sources.** BGP, OSPF, IS-IS, RSVP-TE (default distance `100` under `rib { distance { rsvp-te } }`), the static plugin and the connected plugin
insert paths, and sysrib reads them. A connected path names NO next-hop, which is
what the recursive resolver treats as the end of a chain, so a protocol next-hop
covered only by an interface prefix resolves rather than reporting unreachable. A static route enters when it is in the MAIN table or in a
network instance, and then into the store of that table. A route in
a table the operator names under `routing { table }` is written to that kernel
table directly, because the table has one writer and belongs to no network
instance (`docs/architecture/static-routes.md`).

**LDP label-binding decoration in sysrib (internal and forked).** Remote LDP
FEC-to-label bindings reach `sysrib` through declared bus events
(`(mpls-fib, label-binding)` in `Receives`, `(mpls-fib, binding-replay-request)`
in `Sends`) delivered through `routeViewClient.HandleEvent`, enqueued
losslessly, and drained on the consumer worker in both `local-authority` and
`selected-feed` placements. After initial synchronization and after every
`reopenOnce` (which clears retained bindings first), the worker emits a
broadcast `(mpls-fib, binding-replay-request)` so late or restarted consumers
recover active remote bindings identically in internal and forked runs. In
`fibChange`, each ordinary unicast primary path of a main-table route and resolved ECMP member is
evaluated independently: `sysrib` attaches a peer's non-Implicit-NULL label
(RFC 3032 Section 2.1) only when that path's protocol declared
`redistevents.RegisterLDPDecoratable`, the path has no existing `Labels` or
`SRv6SID`, and the advertising peer's next hops contain the path's resolved
`NextHop` (RFC 5036 Section 3.5.7; multiple matching peers tie-break by lowest
`PeerID`). An unlabeled route of another table gets no direct LDP label, because
the LDP session and its peers' addresses belong to the main table. For a
cross-table VRF L3VPN route (`table != 254`, `len(path.Labels) > 0`, and
`gatewayTable(table, path.NextHopTableID) == 254`), however, `sysrib` resolves the
recursive next hop in table `254` via `nhResolver.ResolveWithTransport`
(`resolveMemberChecked`), collecting underlay transport labels along the
table-254 chain (labeled table-254 routes stripped of Implicit NULL `3`, or
matching table-254 LDP FEC bindings via `ldpLabelForNextHop` for
`redistevents.RegisterLDPDecoratable` ordinary unicast hops), stacking
`[transport..., vpn...]` outermost-first, refusing stacks exceeding
`mplsfib.MaxLabelStack` with a warning rather than truncating, and cascading
table-254 `(mpls-fib, label-binding)` add/change/withdraw events to dependent
VRF routes through `covered` and `dependents` in `applyLabelBindings`.
During resolution, dependency tracking, cascade matching, and FIB output
rendering across both `local-authority` and `selected-feed` placements,
`sysrib` unmaps RFC 4659 Section 3.2.1.2 IPv4-mapped IPv6 next hops
(`::ffff:a.b.c.d` via `unmapNextHop` when `addr.Is4In6()`) to IPv4 so VPNv6
routes over an IPv4 core resolve IPv4 table-254 transport routes and LDP
bindings and emit IPv4 egress gateways, while leaving native IPv6 transport
next hops (such as `2001:db8::2`) unaltered.

A path keeps the labels its protocol received, Implicit NULL (3) included, in the
Loc-RIB and in `show rib`. `fibChange` drops label 3 from the entry it sends the
FIB, after the LDP step, so a path whose own protocol received Implicit NULL gets
no LDP label either (`docs/architecture/mpls/mpls-kernel.md`).
<!-- test: internal/component/sysrib/implicit_null_test.go -- TestSysRIBImposesNoImplicitNull, TestSysRIBImplicitNullTakesNoLDPLabel -->
<!-- test: internal/component/sysrib/l3vpn_stack_test.go -- TestL3VPNStackingLabeledTransportAndImplicitNull, TestL3VPNStackingLDPTransportDecoration, TestL3VPNStackingMultiHopOrder, TestL3VPNStackingOverflowRefusedWithoutTruncating, TestL3VPNStackingDynamicLDPCascade -->
<!-- test: internal/component/sysrib/l3vpn_unmap_test.go TestL3VPNIPv6OverIPv4MappedNextHopResolution -->
<!-- source: internal/component/sysrib/nhresolver.go -- unmapNextHop, ResolveWithTransport, hopTransportLabels, flattenOutermostFirst -->
<!-- source: internal/component/sysrib/sysrib.go -- crossTableL3VPNTransport, resolveMemberChecked -->
<!-- source: internal/component/sysrib/ldp_binding.go -- imposedLabels, decorateLDPPath, ldpLabelForNextHop, applyLabelBindings, handleMPLSFIBEvent, emitBindingReplayRequest -->
<!-- source: internal/component/sysrib/fibimport.go -- fibChange -->
<!-- source: internal/component/sysrib/register.go -- sysRIBSends, sysRIBReceives -->

**Metric recursion is separate from forwarding recursion.** A terminal IGP path
contributes its SPF metric once. Recursive static paths follow the next hop;
recursive BGP paths contribute received AIGP, never MED. Missing AIGP and
unreachable next hops are distinct results, and an unreachable next hop says
whether it resolves through itself, and whether the lookup followed another next
hop (`Recursive`) or found no route to the address at all. Accumulated cost saturates at the
64-bit limit. Selected-path and ECMP changes advance the Loc-RIB revision, which
lets a forked BGP RIB invalidate its metric cache without another BGP UPDATE.
<!-- source: internal/core/rib/igpcost/igpcost.go -- Distance, Lookup, Add, Resolve -->

**A refused kernel install grants no ownership.** An Update after a refused Add
still uses an exclusive add. Before replacing an existing IP route, the Linux
backend checks the destination, table and priority against the current kernel
protocol. A foreign route is retained. Changing a Ze route's priority installs
the new entry before removing the superseded Ze entry.
At startup, retained Ze routes are tracked separately from refreshed routes.
Replay may replace a retained entry after checking its current kernel owner;
only entries that receive no successful refresh are swept.
The route monitor retains an owned copy of the last successful forwarding
description. The shared watcher delivers Ze-owned deletions, and the monitor
matches their prefix, table and priority against that description before recovery.
An external deletion restores the complete entry, including device, adjacency,
weights, labels, SID and ECMP members. Route writes and cache updates share the
monitor's lock, so delayed notifications cannot restore withdrawn routes or
superseded priorities. Ze add notifications are ignored to prevent recovery loops.
A conflicting foreign replacement is reported and retained. The external-route
importer filters all Ze protocols so FIB output cannot return as external candidates.

**Two Insert methods, not variadic options.** `Insert` stays for non-BGP
callers. `InsertForward` threads the optional `ForwardHandle`. See
`docs/architecture/rib/forward-handle.md`.

**`FamilyIndex` was not introduced.** Every supported family is prefix-shaped
today, so BART keyed on `netip.Prefix` covers all of them. The abstraction waits
for the first non-prefix family that actually lands.

**Sharding is a behavior change to the manager, not a file move.** It landed
after the reorganization compiled and passed.

## The two triggers do not collapse

**This is the model. A proposal to consolidate the triggers has been made and
refuted once, at the cost of hours.**

| Trigger | Fires | Serves |
|---------|-------|--------|
| receive path (`StructuredEvent`) | per received UPDATE, duplicates included | forwarders: route server, route reflector |
| `locrib.OnChange` | per best-path change | state trackers: sysrib byte-mirror, route archive, RR cluster-list extractor |

Three facts refute driving forwarding from locrib:

1. The route server in ze forwards each received UPDATE; it is not a per-peer
   best-path computer. Where sources contest a prefix at a client without
   ADD-PATH, the reactor's writer owes that key and asks `bgp-rib`'s election
   for that one destination on demand (a recovery lookup). There is no
   per-peer Change to subscribe to.
2. Per-peer egress work (egress filters, RFC 4456 route-reflector injection,
   next hop, AS override, eBGP prepend) is keyed off the per-received-UPDATE
   trigger, not off a best change.
3. The receive-path trigger is also where the inbound filter pipeline runs, both
   the engine's loop-detection step and the per-peer import policy chain, whose
   members modify with copy-on-modify. Retiring it would re-home the filter pipeline for no
   gain.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- oweAnnouncement -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- recoveryAdmission.admit -->

They could collapse only if locrib stored every received path per peer, which is
not a Loc-RIB.

**Phrases that signal the wrong model is returning:** "retire the receive-path
trigger", "single trigger", "per-peer best-path Change events", "drive
forwarding from locrib".

## Authoritative selected views

The daemon owns the selected-view service for the system RIB. Its Open, Read
and Close operations register from sysrib alongside an exact-generation
cleanup hook; shared plugin dispatch discovers them. Open is permitted during
configure, while Read and Close wait for runtime dispatch. The caller must be
the process configured to run `rib`, including a renamed block using `rib`.
JSON input cannot supply that identity. A session token belongs to that exact
process generation, and replacement waits for its predecessor's scoped cleanup.
<!-- source: internal/component/sysrib/register_route_view.go -- init, routeViewOpenHandler, routeViewReadHandler, routeViewCloseHandler -->
<!-- source: internal/component/sysrib/route_view.go -- open, withSession, cleanupLocked -->

The default `selected-feed` reader subscribes before scanning. Its callback puts only a prefix key in
a bounded channel and never waits for transport, retains a forward handle or
encodes a value. Snapshot and catchup requests copy selected primary, multipath
and repair metadata under the Loc-RIB read lock, including tag and AIGP presence.
No borrowed labels, next-hop slices or PathGroup storage survive that read.
The complete JSON reply is bounded off-lock, including its framing overhead.
<!-- source: internal/component/sysrib/route_view_feed.go -- offer, scanSnapshot, routeViewPageEntries -->
<!-- source: internal/component/sysrib/route_view_path.go -- routeViewCopyEntry -->

Snapshot pages remain provisional until Complete. Changes captured during the
scan or paging are reread from the authority; corrections remain snapshot
upserts or tombstones before completion. An older buffered add therefore cannot
restore a withdrawn prefix. Each record advances the independent cursor once,
and snapshot completion advances it once more, including an empty snapshot.
Records keep the order their changes were captured in, and a prefix captured
twice keeps its first position, so a delta page's order never comes from a map.
Idle delta reads retain their cursor. A distance application takes its barrier
after authoritative reselection; the metric revision is never a feed cursor.
<!-- source: internal/component/sysrib/route_view_feed.go -- snapshotPage, takeDirty, synchronize, deltaPage -->
<!-- test: internal/component/sysrib/route_view_feed_order_test.go -- TestRouteViewDeltaKeepsCaptureOrder -->

Only one current selected-table snapshot is pinned, proportional to the
authority's selected prefixes and metadata, with a two-minute lifetime and no
history of prior snapshots. Consumed entries release their owned slices. The
capture channel holds at most 4096 keys; the pending delta journal holds at most
4096 records and charges at most 16 MiB of owned values, with thirty-second
retention. Overflow, expiry or an interrupted catchup invalidates the view and
fences its output before returning Reset. A failed withdrawal remains an error;
it cannot become a successful reset on a later read. A replacement retries a
stopped predecessor's failed cleanup before becoming the new owner.
<!-- source: internal/component/sysrib/route_view_feed.go -- readPage, invalidate, readFailure -->
<!-- source: internal/component/sysrib/route_view.go -- open, cleanupLocked -->

The session lifetime is independent of the borrowed configure request. One
joined generation watcher observes process exit and transport failure, polling
transport state every 250 ms outside shard and request locks. The same worker
also checks snapshot, journal and candidate retention while the consumer is
idle. Maintenance attempts the request lock without waiting, so a scan cannot
block transport-failure detection. Reads wait at most 1000 ms and also select
cancellation. Cleanup cancels before joining requests and the watcher, then
releases selected and candidate snapshots. A caller must rebuild after Reset
and consume a completed view before publishing forwarding output from its
cursor. A successful distance application that requires reset receives a new
reset marker; even a consumer at the previous frontier must read the explicit
Reset before considering the acknowledgment synchronized.
<!-- source: internal/component/sysrib/route_view.go -- watchGeneration, cleanupLocked -->
<!-- source: internal/component/sysrib/route_view_feed.go -- wait, validateConsumed -->

An internal system RIB can request the `local-authority` reader when opening its
session. The authenticated process must run internally and have a readable
daemon Loc-RIB. This lease uses direct reads and the existing local feed.
It retains no selected snapshot, capture channel or journal, and remains ready
at logical cursor zero. Distance acknowledgment follows authoritative reselection
and returns zero because the direct reader already sees that authority.
Selected Read requires reopening with `selected-feed`.
<!-- source: internal/component/sysrib/route_view.go -- open, read, maintain -->
<!-- source: internal/component/sysrib/route_view_feed.go -- synchronize, validateConsumed -->

Generation checks, candidate maintenance and output cleanup remain active for
the local lease. Ordinary external operation uses the default reader.
<!-- source: internal/component/sysrib/route_view.go -- open, maintain, cleanupLocked -->

The consumer starts one joined runtime worker after configuration. External
pages update a read-locked projection before any forwarding evaluation or
recursive cascade. An incomplete snapshot emits no forwarding or replay.
System replay requests admit both `replay.Broadcast` and non-zero targeted
writer tokens (bounded at 64 queued requests, `routeViewReplayQueueMax`), while
zero (`0`) is still refused before queue mutation or wakeup, in either
placement. Requests received during synchronization coalesce until the complete
view can answer them. When a replay pass completes, sysrib emits `system-rib/replay-complete` over
`route-view-publish` (`RouteViewPublishInput`, `routeViewWorker.publishReplayComplete`,
`routeViewAuthority.publish`, `routeViewPublication`) carrying each satisfied request
token so recovering writers such as `fib-vpp` know their targeted replay has drained.

The answer promises more than the end of the pass: every change that the daemon's
Loc-RIB took before the request arrived was passed on. `fib-kernel` and `fib-vpp`
sweep the stale routes of a planned restart on that promise. The internal reader first
applies the keys it captured. The forked reader first reads the selected feed
until a page is empty, or until it read 4096 records, the most the feed can hold
(`drainSelected`). One page alone does not empty the feed, and a page that was
read before the request can miss a change. A writer takes its tokens from
`NewReplayToken`, because every writer hears every answer. It takes a new token
when an answer to an earlier request must not count.
<!-- source: internal/component/sysrib/route_view_worker.go -- Start, readSelected, drainSelected, HandleEvent, replay -->
<!-- source: internal/component/sysrib/route_view_worker_output.go -- routeViewWorker.publishReplayComplete, routeViewWorker.sendPublication -->
<!-- source: internal/component/sysrib/route_view_output.go -- routeViewPublication, routeViewAuthority.publish -->
<!-- source: internal/component/sysrib/events/events.go -- EventReplayComplete, ReplayComplete, NewReplayToken -->
<!-- test: internal/component/sysrib/route_view_replay_admission_test.go -- TestSysRIBReplayCompleteCarriesRequestToken -->
<!-- test: internal/component/sysrib/rfc4724_replay_answer_test.go -- TestReplayAnswerFollowsEveryEarlierChange -->
<!-- test: internal/component/sysrib/route_view_replay_frontier_test.go -- TestReplayDrainEndsWhileRoutesKeepChanging -->

The runtime `rib-routing-view` doctor check reads a monitor owned by that
consumer. Initialization, reset, reconstruction, failure and shutdown clear
readiness. A completed authoritative view becomes healthy after its output is
acknowledged, in either placement. The monitor declares scalar readiness,
pending-prefix and reconstruction metrics through the existing SDK publisher
before startup. It starts no additional worker. Routing-view failure logs name
the check's declared `doctor-rib-routing-view-unavailable` code, the configured
plugin instance and its recovery command.
<!-- source: internal/component/sysrib/doctor_route_view.go -- findings, newRouteViewHealth -->
<!-- source: internal/component/sysrib/register_route_view.go -- reportRouteViewFailure -->

The end of the consumer's engine session is a normal stop, never a failure,
and the doctor check then reports the stopped state. Forked, a daemon stop
closes the connection without `bye`, so the worker's read or publication can
meet the closed connection before its owner context ends. The daemon's stop
also ends the daemon-side wait of a pending long-poll read before the
connection closes, and so does a stop of only the system RIB's process
generation. The engine leaves a request that its stop cancelled unanswered,
so the read ends with the closed connection and never with a refusal.
Internally, the stop fences native dispatch, and a native publication or read
the stop cancelled after admission returns the same closed-bridge answer, so
it is a normal stop too. Every other error under a
live owner context is a failure, including an owner's refusal whose text
names EOF, a closed connection or a stopped request: a refusal arrives as an
RPC error and never as a transport end.
<!-- source: internal/component/sysrib/route_view_worker.go -- run -->
<!-- source: internal/component/sysrib/route_view_client.go -- routeViewTransportStopped -->
<!-- source: internal/component/sysrib/route_view_feed.go -- wait -->
<!-- source: internal/component/plugin/server/dispatch_registry.go -- serveEngineOpJSON, engineSessionEnded -->
<!-- source: internal/component/plugin/server/dispatch_native.go -- directCallError -->

Candidate commands and configuration changes enter the same worker through a
sixteen-request queue. Each request's two-minute forward budget starts before
enqueueing, so queue residence cannot renew its deadline. Candidate scans pin
the daemon epoch, consumer session,
snapshot and exact row cursor; they return owned raw JSON, preserving integers
without a floating-point conversion. Configuration reserves an ordered distance
identity before sending, consumes the acknowledged selected frontier, and
collects forwarding changes until the final permission sweep can replace each
prefix's pending result. Only those final values are published and acknowledged.
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- Candidates, configure, candidates -->

Bare `show rib` answers from that candidate scan, in either placement. Each
scanned path becomes one flat row of the `routes` envelope, and a path with
equal-cost next hops becomes one row per next hop. The counters
`routes-total`, `prefixes-total` and `routes-selected` are taken after every
`| limit` and view. Each prefix's rows are joined with the consumer's selected
state under one read of it. The Loc-RIB's selected path carries `selected`,
the group's member count in `ecmp-paths`, and the forwarding action and
installed priority under `attributes`. Every member of the forwarding group
`ecmpRIBGroup` joins to the winner is marked `selected` with the same count. A
member from another protocol is shown by its own candidate row, so no path or
next hop is listed twice. When the scan and the selected state name different
winners, as they can while a change is in flight, no group is joined.
Every row carries the fourteen core keys:

- `prefix`, `family`, `protocol`, `selected`, `next-hop`, `interface`
- `distance`, `metric`, `age`, `table`, `route-type`
- `hidden`, `hidden-reason`, `ecmp-paths`

A key the path holds no value for is JSON `null`. `age` is always `null`,
because the Loc-RIB keeps no per-path age. The answer lists one route table: the
main table, whose rows write `table` `default`, unless `| limit table-id` names
another by number, `| limit table` names another by name, or the line names a
network instance. `show network instance red
rib` lists the table of `red`, and refuses another table, by number or by name. A
network instance's table has a number and no name, so its
rows write `table` null and the number in `attributes.table-id`. A row of a
protocol provider that sits in no table, such as a BMP station's, writes `table`
null and no `table-id`. The envelope's `other-tables-total` counts the other
tables that hold a route. The daemon counts them with the scan, and no key but
`table-id` and `table` changes the count. `route-type` is the OSPF path type,
the field a `rib import` filter matches. `| limit` keys narrow the rows before
any view runs. `| best`, `| hidden` and `| ecmp` keep the selected, hidden and
equal-cost selected rows. `| totals` and `| histogram` replace the answer with
the counters per protocol and family and the prefix count per prefix length.
<!-- source: internal/component/sysrib/show_rib.go -- ShowRIB, otherTableRefusal, showRIBAnswer, showRIBRowBuilder.prefixRows, placeRow, parseShowRIBQuery -->

`| limit table` takes `default`, the name of a network instance, or the name of a
routing table. The rows of an instance have no name to compare, and a forked system
RIB holds no names. So the daemon turns the name into the number before it forwards
the line, and `| limit table red` is the line `| limit table-id 1001`, in both
placements. The proxies of `show rib` and `show rib connected` do this. `show rib
static` compares the name, because static writes it on each row, also when it is
forked. If a routing table and an instance have the same name, the number is the one
of the instance, because the Loc-RIB holds no route of a routing table. The name of a
routing table therefore lists no route in `show rib`: `show rib static` lists them. A
name nothing has is refused, and the refusal does not list the names that exist, because
a user without the right to list the instances can read it.
<!-- source: internal/core/rib/ribrows/table_name.go -- TableNumber, NumberedTable -->
<!-- source: internal/component/sysrib/cmd_show.go -- forwardShowRIB -->
<!-- source: internal/component/sysrib/register_route_value_kinds.go -- checkRoutingTable -->
<!-- test: internal/component/sysrib/limit_table_name_test.go TestShowRIBLimitTableNamesAnInstance, TestLimitTableRefusalNamesNoTable -->

The row, its null encoding, the `| limit` keys and the views are declared once,
in `internal/core/rib/ribrows`, a core package that names no protocol. The
system RIB builds its Loc-RIB rows and hands them to it, and every protocol
provider of `show rib` does the same with its own rows, carrying its own
fields under `attributes`. So every producer reads a key and applies a view
the same way. A producer whose read is indexed asks the query for the prefix
of `| limit exact`. A producer whose envelope carries counters of its own, as
IS-IS counts its routes per family and per level, declares each as a prefix
counter: a key and the test a prefix's first row must pass. `AnswerCounting`
counts them over the rows the views kept and writes them as top-level keys
after the envelope's own, where the generic `| status` and `| summary` read
them. `| totals` and `| histogram` carry no producer counter.

The envelope's own counters have one rule, `ribrows.Counter`, fed one row at a
time: the rows, the distinct `(family, prefix)` pairs, and the rows whose
`selected` is true. `RoutesOf` feeds it a whole answer; `TotalsCounter` and
`HistogramCounter` build `| totals` and `| histogram` on the same `Counter` one
row at a time (counting each distinct prefix once even when a prefix's rows are
not adjacent, and encoding `prefix-length` as JSON `null` via `PrefixLength`
for families whose routes carry none), and `TotalsOf` and `HistogramOf` feed
those same accumulators. A provider whose walk
streams, as BGP's does, writes its rows alone, and `show rib`'s finisher
completes them: `sysrib` registers it from `init()`
(`command.RegisterProviderAnswerFinisher`), and the dispatcher applies it to
every provider's answer. It counts each row as it passes, holds none, and
states the counters when the rows end. Two peers' rows of one prefix are far
apart in such a walk, which is why the pairs are counted as a set. A counter
the rows cannot answer is null: `routes-selected` where a row's `selected` is
null, because the view precedes the protocol's selection, and `prefixes-total`
where a row names no prefix. The finisher keeps every counter a provider wrote,
so a whole answer passes as it came, and a provider whose view precedes the
selection states `routes-selected` null itself on an answer with no row, which
no row can tell the finisher. An answer that is not the `routes` envelope and a
failed answer pass untouched, and a walk that did not run to its end states no
counter, because the rows that arrived are not the whole answer.
<!-- source: internal/core/rib/ribrows/counter.go -- Counter, Selection -->
<!-- source: internal/component/sysrib/show_rib_finisher.go -- showRIBFinisher, showRIBRows -->
<!-- source: internal/component/plugin/dispatch/provider_finish.go -- finishProviderAnswer, finishedRecords -->

A provider whose own view narrows its rows, as static's `| skipped` keeps the
routes the plugin could not program, takes that view out of the line before it
hands the rest to the query, and answers through `AnswerKeeping`, which runs
the provider's test after the line's `| limit` keys, its longest match and its
shared views, and before the envelope or `| totals` counts the rows. So the
longest match is still taken over every row the keys kept, and the view
narrows what it kept. A provider whose own view extends its rows, as OSPF's
`| fast-reroute` writes each primary next hop's backup under `attributes`,
takes the view out of the line the same way and answers through `Answer`,
because the view keeps every row.
<!-- source: internal/core/rib/ribrows/answer.go -- AnswerKeeping, answerNarrowed -->
<!-- source: internal/plugins/ospf/show_rib_provider.go -- parseRIBProviderQuery, addRIBBackup -->

The connected plugin answers `show rib connected` (`show rib | limit protocol
connected`) as the `connected` provider, from the prefixes its observer holds
in either placement, so the forked plugin answers what the in-process one
does. A prefix answers one row per interface address that covers it, the
address and its interface unit under `attributes`: every row is selected,
since the prefix's one path is connected's choice, `next-hop` and `distance`
are null, since a connected path names no next hop and the Loc-RIB ranks it
at the distance configured for connected, and `table` is `default`. A prefix of
a named network instance is inserted in the Loc-RIB of the instance's table and
withdrawn from that table, so one prefix in two instances is two routes. Its row
carries the instance's name in `table` and the number in `attributes.table-id`.
An address event of an instance that names no table of one, or whose table cannot
be opened, is refused with a warning and changes nothing. The plugin also reports it to
the daemon as a `doctor-plugin-panic` error, at most once a minute. The events behind it in
the same batch are applied.
`table` is null while the process holds no name for that number, as in a forked
plugin. `| limit table red` lists the rows of `red` there too, because the daemon
forwards it as the number. The rows of the default instance come first, and `| limit longest-match`
takes the longest match of each table. Each prefix is offered to redistribution
with its table, once for the first address that covers it, and withdrawn there with
the last one. A rule takes only the routes of its own table. A prefix
covered on two or more devices carries their number in `ecmp-paths` on each
of its rows, because its path carries one member per covering device. The
provider adds no key and no view. Its hidden command, `show connected rib`,
is reached through the dispatcher's provider forwarding alone.
<!-- source: internal/plugins/connected/show_rib_provider.go -- ribProvider, routeObserver.ribRows, routeObserver.executeCommand -->
<!-- source: internal/plugins/connected/instance.go -- handleInstanceAddr, applyInstanceAddr, instanceStores -->
<!-- source: internal/plugins/connected/table_route.go -- tableRoute, currentRoutes -->
<!-- test: internal/plugins/connected/instance_redistribute_test.go TestConnectedEmitsInstanceTables -->
<!-- test: internal/plugins/connected/instance_test.go TestConnectedKeyedByTable -->
<!-- test: internal/plugins/connected/limit_table_name_test.go TestShowRIBConnectedLimitTable -->
<!-- test: internal/plugins/connected/instance_bootstrap_test.go TestConnectedRefusedInstanceEventKeepsItsBatch -->
<!-- source: internal/plugins/connected/register_rpc.go -- forwardShowRIBProvider -->
<!-- source: internal/plugins/connected/yang/ze-connected-cmd.yang -- the hidden show connected rib command -->

The dispatcher judges each `| limit` value by its key's value kind before a
producer reads it and hands the producer the kind's canonical spelling, so
the query reads the value and does not judge it again (the 2026-12-13 row of
`docs/architecture/api/commands.md`). `| limit family` writes each row's
family in its canonical spelling and compares it with the judged name, with
no registry lookup of its own: the dispatcher judged the name against the
daemon's family registry, which also holds the families plugins declare at
Stage 1, while a forked producer holds only the families its own `init()`
registered, so a family the producer does not hold narrows to no rows and is
never refused. The daemon and a forked system RIB are built from the same
commit, so they implement the same address families, and a forked system RIB
decodes every family Ze compiles with no work of its own. A family that only
an external plugin introduces is out of scope for the RIB at the moment (the
2026-12-16 row of `## Design decisions`).

The query's own refusals of what the dispatcher refuses first (a stage with
no key or no value, a key show rib does not declare, an address or prefix
that does not parse, a family not named `<afi>/<safi>`, an operation show rib
does not declare, and `| totals` with `| histogram`, two views that each
replace the answer, of which the dispatcher's partition hands a command one)
are guards: each says that the line reached show rib unjudged, a defect in
Ze. The one real refusal the query keeps is a `| limit` key given twice on
one line, which the dispatcher does not refuse. Each `| limit` guard fixes the
line with the key the operator typed and an example value of that key:
`| limit exact` with no value is fixed by
`ze show rib | limit exact 192.0.2.0/24`, and a key show rib does not have by
the `protocol` key. The example is the one the key's value kind declares in
the command registry, which this core package cannot import, so the system
RIB, which declares the keys' kinds, registers the lookup from `init()`
(`RegisterKeyExamples`) and the examples have that one source.
<!-- source: internal/core/rib/ribrows/row.go -- Core, Row, Distance -->
<!-- source: internal/core/rib/ribrows/query.go -- Query.Add, Query.Exact, Query.Keeps, RegisterKeyExamples, limitFix, unjudgedValue -->
<!-- source: internal/component/sysrib/candidates.go -- candidateEntry -->
<!-- source: internal/component/sysrib/show_rib_pipes.go -- showRIBKeyValues, showRIBKeyExample -->
<!-- source: internal/core/rib/ribrows/answer.go -- Answer, AnswerCounting, PrefixCounter, CountedRoutes, Narrow, RoutesOf, TotalsCounter, TotalsOf, PrefixLength, HistogramCounter, HistogramOf -->

Unknown system-RIB commands return a complete operator refusal listing
`show rib`, `show rib rpf` and `show rib nexthop`,
with `ze show rib` as the recovery command.
<!-- source: internal/component/sysrib/register.go -- routeViewCommandHandler -->

`show rib rpf` and `show rib nexthop`, the two children of `show rib`, read
the reader the consumer's next-hop resolver holds, its own view of the
Loc-RIB in the placement it runs in, so neither crosses into another
component. Internally that reader is the daemon Loc-RIB itself. Forked it is
the selected projection the consumer builds from the `selected-feed` pages,
read under the same lock its page publication takes. `show rib rpf family
<family> address <address>` answers that reader's longest-prefix match of the
address, the selected path of the most specific prefix with a selectable path
covering it, which a reverse-path forwarding check uses: seven keys, `source`,
`family`, `found`, `matched-prefix`, `next-hop`, `distance` and `metric`. A miss is an answer, `found` false and the four
lookup keys null, and a path with no gateway writes a null `next-hop`. A
family whose routes are not IP prefixes, and an address of the other IP
version than the family's, are refused with the line that looks the address
up in its own unicast family. `show rib nexthop` answers under `next-hops` one
row per next hop tracked in any table: the `table-id` it is looked up in,
whether it resolves, the directly connected next hop and the IGP metric of the
way there, and the routes that depend on it, each a `prefix` and the `table-id`
that holds it. One address in two tables is two rows. Rows are in address order
and dependents in prefix order, a tie going to the lower table number, so both
placements answer alike. `show rib rpf` reads the main table, and `show network
instance red rib rpf` the table of `red`. A table the consumer has no reader for holds
no route, so the lookup is a miss and never falls back to the main table. `show rib
nexthop` lists every table and has no instance form. Every row writes
all six keys: a resolved
next hop writes its `direct-next-hop` and its `igp-metric`, a metric of zero
included, and an unresolved one writes both as JSON `null`. Neither child takes the `| limit` keys or
views of `show rib`, which registers a child boundary.

A consumer that cannot answer refuses both children and never answers an
empty table: one whose worker has not started, one that stopped or failed,
and, forked, one still reading a snapshot of the selected table. The forked
worker publishes its next-hop resolver only once its projection completes a
snapshot, and a reset withdraws it when it reopens the view, so until the
replacement snapshot completes both children answer the rebuilding refusal
(the building refusal during the first snapshot). The not-started, building
and rebuilding refusals each have as their fix the line the operator typed,
which answers once the consumer can read its table. A forked reader goes only from synchronized to
unsynchronized, because a reset replaces it with a new reader, so a child
checks the reader again after its lookups and refuses an answer a reset
reached while it looked up the table. The local Loc-RIB has no such state, so
the internal placement answers as it is. `show rib rpf` judges its family and
address before it asks the consumer, so a line no lookup can answer is
refused in every consumer state.
<!-- source: internal/component/sysrib/show_rib_children.go -- readConsumer, consumerResolvers, resolversReadable, routeViewClient.withoutResolver, rpfLookupOf, showRIBRPF, rpfLooksUp, rpfAnswer, nhResolver.showRIBNexthop, nextHopRowOf -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- routeViewWorker.reopenOnce, routeViewNotStartedRetry -->
<!-- source: internal/component/sysrib/route_view_worker.go -- routeViewProjectionReader.LPM, routeViewProjectionReader.Synchronized -->
<!-- source: internal/component/sysrib/register.go -- init, routeViewCommandHandler -->

The local worker subscribes before its initial scan and queues at most 4096
prefix keys. It copies selected paths under the Loc-RIB lock, then resolves and
publishes after releasing that lock. Overflow requests a full scan, including
removal of cached prefixes absent from authority, rather than retaining borrowed
change values or an unbounded overflow set.
<!-- source: internal/component/sysrib/route_view_worker_local.go -- newRouteViewLocalCapture, offer, scan, consumeLocal -->

After recording overflow, the callback retries the same dropped key without
waiting. That key or another
queued key wakes recovery even when the worker already drained the queue.
One two-minute lifetime bounds all attempts of a full scan, including continuous
overflow, and worker shutdown cancels the scan.
<!-- source: internal/component/sysrib/route_view_worker_local.go -- recordOverflow, scan, consumeLocal -->

Both readers use the same selected forwarding and cascade functions. Publication
awaits the daemon acknowledgment for each ordered batch. Internal placement
requires the native value operation; external placement encodes the existing
batch once. Batches have at most 4096 records and oversized frames split in
bounded halves, preserving all metadata or refusing an oversized single route.
<!-- source: internal/component/sysrib/route_view_worker_output.go -- publish, publishBatch, publishChunk -->

**A publication reaches the FIB writer in an order it can apply.** The writer
installs each entry as it reads it, and Linux refuses a route whose gateway no
installed route reaches with ENETUNREACH. One consumer step is one
publication: the selected changes with their cascade, a configuration flush,
or a replay. Before it splits into family batches, `publish` places every Add
or Update after each Add or Update in the same publication that reaches one of
its gateways: a route with no gateway on any member, whose prefix contains the
gateway. Sysrib programs the resolved gateway, so a recursive chain follows its
device route. An on-link gateway and a provider outside the publication add no
constraint. A withdrawal never moves, because the kernel deletes a cover and
its dependent in either order. Entries for one prefix keep their order.
Families go out in AFI then SAFI order, and a dependency across families
splits the run. A publication with nothing to move keeps its storage. One that
no order can apply is refused, which fails the worker and reports
`doctor-rib-routing-view-unavailable`.
<!-- source: internal/component/sysrib/forwarding_order.go -- orderForwarding, forwardingProvides, forwardingTopological -->
<!-- test: internal/component/sysrib/route_view_publication_order_test.go -- TestRouteViewSelectedPublishesCoverFirst -->
<!-- test: internal/component/sysrib/route_view_publication_order_test.go -- TestRouteViewLocalPublishesCoverFirst -->
<!-- test: internal/plugins/fib/kernel/gateway_order_integration_linux_test.go -- TestFIBKernelRefusesDependentBeforeCover -->
<!-- test: internal/plugins/fib/kernel/gateway_order_integration_linux_test.go -- TestFIBKernelDeletesCoverBeforeDependent -->

A selected page can be admitted before the daemon fences its lease, then reach
the consumer before an obsolete publication is refused. The publisher probes
that exact lease and cursor without waiting. Recovery requires explicit Reset
with `rejected-publication` naming the exact refused operation, followed by
normal projection validation. The existing worker then closes the fenced
lease and reconstructs current authority. The daemon records this proof only
after complete output, operation and cursor validation, before emission, for
a typed retention or cursor reset. A terminal invalidation remains terminal
even if another reset follows. One owned refused batch bounds retained proof;
its exact retry is the only retry that can expose it again. Previous completed
operation identities remain consumed after the output acknowledgment is freed.
<!-- source: internal/component/sysrib/route_view_output.go -- publish, provePublicationReset -->
<!-- source: internal/component/sysrib/route_view_feed.go -- invalidate, restartRefusal, resetPage -->
<!-- source: internal/component/sysrib/route_view_worker_output.go -- publicationReset -->

Each admitted identity (`replay.Broadcast` or a targeted writer token) stays
in the consumer's request map until all its output and matching
`system-rib/replay-complete` notification are acknowledged. Each arrival
advances that identity's revision. The worker runs one authoritative pass and
retires only the revisions it actually served, preserving a request that arrives
after delivery but before the prior acknowledgment. Duplicate arrivals retain
one identity slot; an exhausted queue or revision refuses without mutation.
Before rendering a local replay, the worker consumes captured authority keys
through the same bounded inspection and overflow recovery as live changes. A
replay wakeup cannot retire a newer request using state older than those keys.
A proven publication reset during replay reconstructs the same worker and
answers the retained requests from current authority. It cannot replay the
fenced projection's obsolete routes.
<!-- source: internal/component/sysrib/route_view_worker.go -- consume, replay -->
<!-- source: internal/component/sysrib/route_view_worker_local.go -- applyLocal, consumeLocal -->

Both publication adapters revoke the authenticated owner's visible proof before
decoding a new attempt. A malformed JSON envelope, malformed batch or invalid
native value therefore cannot borrow an earlier valid refusal's proof. Another
process generation cannot revoke the current owner's proof or output.
<!-- source: internal/component/sysrib/register_route_view_output.go -- routeViewPublishHandler, routeViewPublishNative -->
<!-- source: internal/component/sysrib/route_view_output.go -- revokePublicationReset -->

Forwarding publication uses one registered operation with JSON and native value
adapters. Both validate the entire batch before changing its output ledger.
The JSON adapter stops before row 4097 without decoding the remaining rows.
Both adapters refuse invalid UTF-8 in device and gateway-zone names.
The daemon emits the existing typed `BestChangeBatch`, including replay and
primary, ECMP, label, SID and repair metadata. Native publication counts its
complete request frame without serializing route values to JSON.
<!-- source: internal/component/sysrib/register_route_view_output.go -- routeViewPublishHandler, routeViewPublishNative -->
<!-- source: internal/component/sysrib/route_view_output.go -- publish, routeViewValidateOutput -->
<!-- source: internal/component/sysrib/route_view_output_size.go -- routeViewPublicationBytes -->

A selected unicast route can remain available for BGP origination without a
gateway, device, Service SID or ECMP target. Sysrib retains that selection but
does not publish a forwarding entry for it. Losing the last target withdraws
any previous install once; gaining a target installs the current entry again.
Replay excludes the targetless selection. The producer recognizes this case
only after validating all other metadata and primary and backup members;
malformed output still fails publication. A direct publication with no target
is still refused, and discard routes and withdrawals need no target.
<!-- source: internal/component/sysrib/sysrib.go -- fibEntry, recomputeForwarding, fibInstall, replayChanges -->
<!-- source: internal/component/sysrib/route_view_output.go -- routeViewUnicastMissingTarget, routeViewValidateOutputEntry -->

The active generation and completed reader cursor authorize publication.
Positive operation identities order batches. An identical retry returns its
original acknowledgment without another emission, even after a newer completed
read. New operations require the most recently consumed cursor.
<!-- source: internal/component/sysrib/route_view_output.go -- publish -->

The ledger records each possibly delivered route, by table and prefix, before
emission, so cleanup withdraws each one from the table that holds it.
Failed emission fences the view and
withdraws its outstanding output. Failed withdrawal remains in the ledger and
blocks replacement until retry succeeds.
<!-- source: internal/component/sysrib/route_view_output.go -- publish, withdraw -->

Cleanup emits withdrawals only for the session's ledger. Operating-system
protocols cannot acquire output ownership, and the caller's existing FIB
permission decision keeps withheld routes out of publication. Unknown withdrawals
acquire no ownership and emit no removal. Acknowledgment means accepted event
delivery, and does not claim that a kernel or another backend programmed it.
<!-- source: internal/component/sysrib/route_view_output.go -- routeViewValidateOutputEntry, publish, withdraw -->
<!-- source: internal/component/sysrib/fibimport.go -- fibPermitted -->

Cleanup scans the ledger once and emits family batches of at most 4096 entries.
Each emitted batch owns its storage, which later cleanup cannot reuse.
Fencing releases the retained acknowledgment. Failed batches retain their ledger
entries for retry, and successful cleanup releases the empty ledger.
<!-- source: internal/component/sysrib/route_view_output.go -- withdraw -->

## Kernel integration fixtures

The FIB package's recursive, withholding and on-link integration tests start
the real plugin server and manager with the system RIB's registered dependency
closure. The original delivered section becomes the coordinator's config tree;
the server handles nested configure requests, binds the actual process identity
and activates the current routing-view transport. Its accepted best-change
events reach the tests' existing namespace-bound FIB writers. These tests prove
the selected forwarding decisions against the kernel; the paired daemon tests
separately prove operator configuration and external process placement.
<!-- source: internal/plugins/fib/kernel/fibwithhold_integration_linux_test.go -- startSysRIB -->
<!-- test: internal/plugins/fib/kernel/crossfamily_integration_linux_test.go -- TestFIBRecursiveIPv4ViaIPv6 -->
<!-- test: internal/plugins/fib/kernel/fibwithhold_integration_linux_test.go -- TestFIBWithholdLeavesNoKernelRoute -->
<!-- test: internal/plugins/fib/kernel/rfc1195_onlink_integration_linux_test.go -- TestFIBOnLinkAdjacencyAndUnsupportedPrefix -->

## Non-default table resolver and connected-store eviction

To avoid retaining stale per-VRF resolver state or empty radix tries across
dynamic network-instance deletions, `sysRIB` maintains O(1) `tableRouteCount`
counts per table, evicts empty non-default `*nhResolver` entries from
`nhResolvers.others` once `hasTracking()` is false (including after
`cascadeChanges` and `OperationSectionRetire`), and `selectedProjection.Apply`
deletes empty `*store.Store` maps on withdrawal while keeping `DefaultTableID`
intact. In `connected`, live interface address flap still retains
`o.opened[table]` across `uncover`, whereas Phase 2 `OperationSectionRetire`
(`retireTablesForTx`) withdraws the instance's connected routes from Loc-RIB and
redistribution, snapshots them per transaction for `rollbackRetired`, and evicts
both `o.members[table]` and `o.opened[table]`.
<!-- source: internal/component/sysrib/route_tables.go -- nhResolvers.evictIfUnused -->
<!-- source: internal/component/sysrib/nhresolver.go -- nhResolver.hasTracking -->
<!-- source: internal/component/sysrib/projection.go -- selectedProjection.Apply -->
<!-- source: internal/component/sysrib/sysrib.go -- sysRIB.evictEmptyTableResolversLocked, sysRIB.retireTables -->
<!-- source: internal/component/sysrib/route_view_forwarding.go -- sysRIB.applySelectedBatch -->
<!-- source: internal/component/sysrib/route_view_worker.go -- routeViewWorker.apply -->
<!-- source: internal/component/sysrib/register.go -- runRouteViewPlugin -->
<!-- source: internal/plugins/connected/instance.go -- routeObserver.retireTablesForTx, routeObserver.rollbackRetired -->
<!-- source: internal/plugins/connected/connected.go -- runConnectedPluginWithStores -->
<!-- test: internal/component/sysrib/vrf_evict_test.go TestSysRIBEvictsDeletedTableResolver -->
<!-- test: internal/plugins/connected/vrf_retire_test.go TestConnectedSectionRetireEvictsAndRollsBack -->

## Constraints

**`OnChange` subscribers run synchronously under the locrib write lock, so they
must be cheap.** `AddRef` and the handle's byte copy are lock-safe, using
`sync.Once` plus an atomic. Anything heavier belongs on the subscriber's own
goroutine. Sharding must keep this contract.

`Inspect` keeps the shard read lock while its callback reads a live
`PathGroup`; the callback must not retain the group or its `Paths` slice.
`Best` selects and copies the best `Path` inside that same read scope, so an
in-place upsert cannot race selection. `Lookup` returns a shallow group copy:
its slice is not a snapshot and must not be read alongside writers.

**Code that walked the old `multi` map now walks `pathSet` inside the trie
value.** Single-path families are unaffected.

## What consumes it

BGP publishes a BGP-sourced `Path` into locrib instead of emitting the
final cross-protocol best. Sysrib registers as a candidate source for
kernel-learned routes and subscribes to best-path changes for FIB programming. A
future protocol source registers the same way: a `Path` with an
`AdminDistance` and nothing else. The type is `Path` and not `Candidate`,
because one entry is one path from one source.

Per-family NLRI splitting consumes the moved keys. A registered `nlrisplit.Splitter`
walks native wire boundaries with a `func([]byte) bool` visitor. Returning `true`
continues; returning `false` stops after the current NLRI, includes it in the
returned count, and returns no error without inspecting the remaining bytes.
A nil visitor validates and counts the entire section without allocating.
Malformed entries reached by the walk return an error and the count of preceding
entries. Visitor slices alias the input and retain the ADD-PATH identifier where
the family uses it; callers MUST copy bytes they retain beyond the callback.
`Split` and `SplitWithdrawn` materialize all entries using the same framing.
<!-- source: internal/core/bgp/nlri/nlrisplit/nlrisplit.go -- per-family NLRI split -->

Scoped BGP origin selection reuses `PreferenceFor` and `Preference.Before` for
the same override, declared distance and metric ordering. Its own admission
order breaks exact ties. It compares admitted origins with the single learned
BGP winner in each authorized Peer scope; it does not insert those origins into
the system table or apply the system import/FIB gate to ordinary output. One
origin is not ranked against the learned winner by distance: while a scope holds
the aggregate `bgp-rib` makes for that prefix, the learned winner leaves the
election of that scope, as it leaves the Loc-RIB selection. A peer that is not
sent the aggregate is not offered the learned winner of that prefix either, while
the aggregate's discard stands. An aggregate the writer refused has neither
effect.
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- scopeOffersAggregateLocked -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_standing.go -- learnedHeldBackLocked -->
<!-- source: internal/core/rib/locrib/preference.go -- PreferenceFor, Preference.Before -->
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- electOriginLocked -->
<!-- source: test/ospf/show-rib-ospf-provider.ci -- show rib ospf provider and | limit table -->
<!-- source: test/plugin/show-rib-bgp-adj-rib-in-fixes.ci -- show rib bgp adj-rib-in provider and | limit table -->
<!-- source: test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci -- forked show rib bgp adj-rib-in provider and | limit table -->
