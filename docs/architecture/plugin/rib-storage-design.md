# Plugin RIB Storage Design

**Status:** Design Reference for API Programs
**Location:** Derived from retired summary 059. That design was abandoned for the
edge speaker and is recorded under Abandoned approaches in
`plan/learned/DESIGN-HISTORY.md`, "BGP engine: wire encoding and RIB".

This document describes the pool-based RIB storage design for API programs (plugins).
The Ze engine does NOT implement this - it belongs in API programs like `ze plugin bgp-rs`.

**See also:**
- `docs/architecture/rib-transition.md` - Architecture overview
- `docs/architecture/rib/unified-locrib.md` - Unified cross-protocol Loc-RIB design
- `docs/architecture/pool-architecture.md` - Pool system design

---

## Overview

This is the **implementation reference** for Pool + Wire design in API programs:
<!-- source: internal/component/bgp/attrpool/pool.go -- Pool struct -->
<!-- source: internal/component/bgp/attrpool/handle.go -- Handle type -->
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate struct -->

| This Spec Implements | Design Goal |
|---------------------|-------------|
| `Update` interface | Unified access to UPDATE parts |
| `WireUpdate` / `PooledUpdate` | Mode-specific storage |
| Pool with `Intern()` / `Get()` | Memory deduplication (RIB mode) |
| RIB keyed by attribute handle | Efficient route grouping |

### Network-instance scoping on `ribevents` and RIB config

All inter-plugin RIB event and replay payloads in `internal/core/bgp/ribevents`
carry an optional `NetworkInstance` field (`json:"network-instance,omitempty"`,
absent = `default`): `BestChangeBatch`, `ReplayPage`, `ReplaySource`,
`ValidationRoute` (updating `validationRouteJSON`, `JSONSizeBound` for a
15-byte max label, and refusing >15-byte labels on marshal/unmarshal),
`RecoveryRequest` (`AppendRecoveryArgs`/`ParseRecoveryArgs`), `FlowSpecChange`,
`SelectionDeferredEvent`, `SelectionCompleteEvent`, and
`FamilySelectionCompleteEvent`. The payloads that are events
also state it through `events.InstancePayload`, which keeps an event from an endpoint
pinned to another instance, for a `bgp-rib` inside the daemon and a forked one alike
(`docs/architecture/api/process-protocol.md`, "VRF-pinned external endpoints").
Selection deferral
tracking is keyed per network instance (`NoteSelectionDeferredInInstance`,
`ClearSelectionDeferredInInstance`, `ActiveSelectionDeferralInInstance`).

The Loc-RIB path instances of BGP (best path, aggregate, labeled unicast, VPN
import) are declared once, in `ribevents`, because the daemon reads them too: its
start hook puts retained routes back under them. `LocRIBReleaseTargets` answers
which of them the end of one BGP family settles.
`bgp-rib/family-selection-complete` carries that end.
<!-- source: internal/core/bgp/ribevents/loc_rib_target.go -- LocRIBTarget, LocRIBReleaseTargets -->
<!-- test: internal/core/bgp/ribevents/loc_rib_target_test.go TestLocRIBReleaseTargets -->

#### No election in a deferred family

RFC 4724 Section 4.1 makes a restarting router wait before it selects routes.
Each `RIBManager` holds its own families (`selectionDeferral`), and `electRoute`,
the one function every election goes through, refuses to elect in a held family.
So no caller can forget the question. An UPDATE, a route imported from another
instance, a change of the default table and a change of a next-hop cost all elect
nothing there. The refusal marks the family. Its release then elects every prefix
of the peers, and every prefix imported by an import rule or by a route target
(`reselectDeferredFamily`). FlowSpec rules are selected by `reconcileFlowSpecs`, which
every unicast election and every ended session calls too, so it asks the same question
for each FlowSpec family. A rule of a held family has no verdict until the release.

The release opens the family before it elects the stored prefixes, so an UPDATE that
arrives meanwhile elects and publishes at once. The release therefore publishes each
change as soon as its election answers, and not all of them at the end. Otherwise the
Withdraw of such an UPDATE could reach redistribution, BMP and flow export before the
older Add of the same prefix, and they would keep a route that BGP lost. Nothing orders
the two between an election and its own publish, so that window is one route long and is
not zero. A forked `bgp-rib` joins the changes in election order, at most 1024 of them.
The family is announced after its last change.
<!-- test: internal/component/bgp/plugins/rib/rib_pass_publish_order_test.go TestReleasedFamilyPublishesEachRouteAsItIsElected -->

A new wait starts with one event, `bgp:deferral-bound`, and with nothing else
(`deferSelection`). The reactor sends it once for each start of BGP, before its
first peer starts, with the bound of every network instance. `bgp-rib` does not read
`max-delay`, so a reload that adds or changes it arms nothing. Without the event
`bgp-rib` defers nothing.

From its own configuration `bgp-rib` takes the static peers to wait for. It leaves
out a peer that the configuration keeps down: one with `shutdown` on itself or on
its group, and one that a plugin holds down (`configjson.PeerHolds`). The reactor
runs no session with either.

A member of a dynamic group has no name in the configuration, so `bgp-rib` cannot wait
for one that did not come. It waits for a member that is up, with graceful restart and
the Restart State bit clear, until its End-of-RIB or the end of its session. The end of
its session can release a family, so `bgp-rib` tells the hold last, after it removed or
retained the routes of that session (`handleStructuredState`, `handleState`). A router
with dynamic groups alone still waits for the whole bound. The reactor counts the
configured peers only, and its own hold also waits for `selection-complete`.

A reload changes a running hold in two ways:

| The reload | The hold |
|------------|----------|
| Removes a peer, or shuts it down | Stops waiting for it, once the daemon accepts the reload (`config-complete`). When no peer of the start is left, and no other peer that is up owes an End-of-RIB, the hold ends. A peer that the reload replaces is still awaited. A peer that it adds is awaited once it is up, as a member of a dynamic group is |
| Removes a named instance, changes its table, or binds it again | The RIB stops, and `bgp-rib` keeps the end time of the hold and the peers of the start under the instance name (`interruptHold`). When the instance is back, or the reload is undone, the new RIB goes on with the rest of that hold (`resumeHold`). Each peer owes a new End-of-RIB, because its session ended |

An event that ends a wait elects nothing in its handler: an End-of-RIB, a negotiated
event or a `down` (`onPeerEOR`, `onPeerNegotiated`, `onPeerDown`). The daemon gives each
delivery to a forked `bgp-rib` a limited time (`ze.plugin.delivery.timeout`, 5 seconds by
default), and the election of a large table can take longer. After a failed state event Ze
stops `bgp-rib`. After a failed End-of-RIB no drain of its events succeeds until it
restarts. So the handler only decides the release. The goroutine that settles the release
of a reload (below) settles this one too, one release after the other in the order they
were decided, so the families are announced in that order.
<!-- test: internal/component/bgp/plugins/rib/selection_handler_test.go TestEndOfRIBDoesNotElectInItsHandler -->

The reload that ends a wait elects nothing in its `config-complete` callback either. The
daemon waits for that callback, and every participant of the reload shares one time
limit, so a large table would make the commit fail. The callback decides the release
(`keepExpected`). A goroutine then reselects the families and announces them
(`settleOwed`), as the timer does at the bound. A release that was decided is not
taken back. When a second reload brings the peer back before the goroutine ran, a
released family stays released, and the peer is awaited for the other families only.
That peer can negotiate, and send its End-of-RIB, before the second reload is accepted.
Both count.
When BGP starts again in between, the old release still reselects its families,
under the hold of the new start, and announces nothing. A RIB that stops drops a
release that did not start, and waits for one that runs (`selectionDeferral.stop`).

A peer that a reload replaces always ends its old session here first. The reactor
waits until `bgp-rib` took the `down` of the removed peer before it adds the new one
(`completeRemovals`), so the End-of-RIB of the old session counts no more when
`config-complete` arrives.

The old session can still deliver its last UPDATEs, and a second `down`, after the
new peer negotiated (`Peer.sessionDown`). The hold therefore keeps the `peer-owner`
of the session that negotiated last, and ignores an End-of-RIB, a `down` or a
negotiated event of a replaced peer. The structured and the text events both carry
it. An End-of-RIB that names no owner does not count for a session that named one,
so the wait then ends at the bound. The owner names the peer and not the connection.
That is enough: a peer runs one session after the other, and announces the end of
each before the next one starts.

The wait never becomes longer than the bound of the start. An instance that this
start of BGP did not know selects at once. So does one whose hold had ended before
it was removed, one whose bound passed while it was gone, and one that comes back
with none of the peers of the start. `bgp-rib` announces these three as complete once
the reload is accepted or undone, because the reactor can wait for that in the
instance. It does not announce them earlier: a reload that is undone can go on with
the hold. The next start of BGP forgets every interrupted hold. Removing the `bgp` block of the
default instance ends its hold.
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- electRoute -->
<!-- source: internal/component/bgp/plugins/rib/selection_deferral.go -- selectionDeferral, handleDeferralBound, deferSelection, reselectDeferredFamily, armSelectionDeferral, resetSelectionDeferral, keepExpected, settleOwed, interruptHold, resumeHold, settleHolds, configuredPeers -->
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- retireManager, handleConfigComplete -->
<!-- source: internal/component/bgp/plugins/rib/config_tx.go -- peersHeldByPlugins -->
<!-- source: internal/component/bgp/reactor/peer_removal.go -- completeRemovals -->
<!-- source: internal/component/bgp/reactor/peer_session_end.go -- Peer.sessionDown -->
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- reconcileFlowSpecs -->
<!-- test: internal/component/bgp/plugins/rib/rfc4724_flowspec_deferral_test.go TestFlowSpecRuleIsNotPublishedWhileItsFamilyIsDeferred, TestFlowSpecRuleStaysDeferredWhateverElseChanges -->
<!-- test: internal/component/bgp/plugins/rib/rfc4724_deferral_member_test.go TestDynamicMemberUpDuringTheWaitIsWaitedFor, TestDynamicGroupsAloneWaitForTheBound, TestReloadKeepsTheWaitForADynamicMember -->
<!-- test: internal/component/bgp/plugins/rib/selection_down_test.go TestRoutesOfTheNeighborThatWentDownAreNotSelected -->
<!-- test: internal/component/bgp/plugins/rib/selection_owner_test.go TestHoldIgnoresEventsOfReplacedPeer -->
<!-- test: internal/component/bgp/plugins/rib/selection_reload_test.go TestReloadDropsRemovedPeerFromDeferral, TestPeerBackBeforeItsReloadIsAccepted, TestSecondReloadBeforeReleaseRuns, TestReleaseOfAnEarlierStartStillReselects, TestStopEndsTheReleaseOfAReload, TestInstanceAddedAgainDefersForWhatIsLeft, TestNewInstanceDefersNothing, TestNeighborKeptDownIsNotAwaited -->
<!-- test: internal/component/bgp/plugins/rib/selection_completion_test.go TestNoElectionWhileFamilyIsDeferred, TestSelectionDeferralArmsAgainWhenBGPReturns -->
<!-- test: internal/component/bgp/plugins/rib/selection_bound_test.go TestSelectionDeferralArmsOnDefaultBound, TestReloadArmsNoSelectionDeferral, TestSelectionDeferredCarriesReleaseMargin, TestZeroBoundInstanceCompletesItself -->

#### When a family and an instance are complete

`bgp-rib` announces `family-selection-complete` for each family, one with no route
included, and then `selection-complete` for the network instance. Each follows
the reselection and its publication into the Loc-RIB, so a subscriber can remove
what is still marked stale. At `selection-complete`, the worker of each neighbor
that is up also owes or has sent every route that the instance selected.
<!-- test: internal/component/bgp/plugins/rib/selection_workers_test.go TestSelectionCompleteFollowsEveryKeyToTheWorkers -->

An instance is *fed* by another when its import rules or its import route targets
take routes from it. One rule holds for all of them (`selectionCompletion`):

| Event | Sent when |
|-------|-----------|
| `selection-deferred` | An instance waits, for itself or for one that feeds it. It carries the longest bound of all instances, because a fed instance can wait as long as its feeder, plus 30 seconds (`ribevents.SelectionReleaseMargin`). `bgp-rib` releases at the bound, so its own report comes before a reader gives up |
| `family-selection-complete` | The instance, and each one that feeds the family, released it |
| `selection-complete` | Neither the instance nor one that feeds it defers any family |

An instance that defers nothing counts as having released every family. When
nothing that defers feeds it, it is complete at once, with no `selection-deferred`
before. An instance with no `bgp` block is one of these. When no instance defers,
only an instance to which this start of BGP gave a bound above zero is announced: at
the start when it has no RIB here, and when a reload brings it back without a hold.
When every bound is zero, nothing is announced.

So `selection-complete` can come more than once for one instance, once for each time
it becomes complete. The start hook of BGP acts on the first and forgets the instance
(`wait.instanceComplete`). A FIB writer (`fib-kernel`, `fib-vpp`) ignores another one while it waits for the answer
to its replay request, and once it has swept the instance. Between the two it asks for
one more replay (`stalesweep.Schedule.selectionComplete`).
<!-- source: internal/component/bgp/plugins/rib/selection_completion.go -- defersNothing, returned, settle -->
<!-- test: internal/component/bgp/plugins/rib/selection_reload_test.go TestInstanceBackWithoutItsHoldIsComplete -->

Without the wait for the feeders, the daemon would remove the retained routes an
instance imported, and the feeder would bring them back later. The rule reads the
release of a feeder and not its announcement, so two instances that feed each
other both complete. Import route targets feed `ipv4/unicast` and `ipv6/unicast`
from the VPN family of the default instance, and from an instance of this router
that exports one of the targets. An import rule passes on the routes that its source
took by route target, so the feeders of those routes feed the importing instance
too. No other import reaches a third instance.
<!-- source: internal/component/bgp/plugins/rib/selection_completion.go -- selectionCompletion, plan, announceLocked, selectionFeeds -->
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- installConfig -->
<!-- test: internal/component/bgp/plugins/rib/selection_completion_test.go TestSelectionDeferralEmitsFamilyCompleteBeforeAllComplete, TestSelectionCompleteWaitsForEveryRunningReselection, TestFedInstanceCompletesAfterItsFeeders, TestInstanceThatWaitsForNothingCompletesAtOnce -->

In `ze-rib.yang`, the existing `grouping rib-settings` is reused to augment
`/network/instance/*/bgp` (and its `group`, `peer`, and `group/peer` scopes)
alongside top-level `/bgp:bgp`, while the read-only `config false` `container
rib` placeholder remains under top-level `/bgp:bgp` only.

Inside `bgp-rib`, a single process hosts all configured network instances
(Option B2). `ribPlugin` holds `ribs map[string]*RIBManager` keyed by canonical
instance (`""` for `default` on table `254`, `<vrf>` for named instances on
tables `1000..1999`) alongside `tableToInstance map[uint32]string`. All
instances share **one** `attrpool` shard set, **one** `runCompaction` scheduler
(walking every active `RIBManager` on each compaction tick), and **one**
metrics loop. Each `RIBManager` wires directly to
`locrib.DefaultTables().Table(tableID)` in-process or
`routeinstall.NewForTable(tableID)` when forked, passes its `tableID` on every
`route-metrics` call, stamps its `NetworkInstance` on all outgoing SDK/event
calls, and publishes per-instance Prometheus metrics with label
`network_instance` (`"default"` or `<vrf>`). Per-table `inject-wire-route`
dispatches through `tableToInstance[tableID]` and refuses unconfigured tables
with an operator error naming `table-id`. Removing a named instance's `bgp`
section tears down only that instance's `RIBManager` (withdrawing its installed
Loc-RIB/forked routes and deleting its gauges) while leaving `default` and all
other VRFs untouched.
<!-- source: internal/core/bgp/ribevents/ribevents.go -- BestChangeBatch, NoteSelectionDeferredInInstance, ClearSelectionDeferredInInstance, ActiveSelectionDeferralInInstance -->
<!-- source: internal/core/bgp/ribevents/payload_instance.go -- EventNetworkInstance -->
<!-- source: internal/core/bgp/ribevents/replay.go -- ReplayPage -->
<!-- source: internal/core/bgp/ribevents/replay_sources.go -- ReplaySource -->
<!-- source: internal/core/bgp/ribevents/validation.go -- ValidationRoute, validationRouteJSON, JSONSizeBound -->
<!-- source: internal/core/bgp/ribevents/recovery.go -- RecoveryRequest, AppendRecoveryArgs, ParseRecoveryArgs -->
<!-- source: internal/core/bgp/ribevents/flowspec.go -- FlowSpecChange -->
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- grouping rib-settings -->
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- ribPlugin, installConfig, startWorkers, handleInjectWireRouteForTable, teardownInstance -->
<!-- source: internal/component/bgp/plugins/rib/config_tx.go -- ribPluginConfig, parseRIBPluginConfigSections, parseInstanceRIBSection, parsePluginInstanceImports, compileInstanceImportFamilyChain -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- instanceImportAttachment -->
<!-- source: internal/component/bgp/plugins/rib/rib_leak.go -- vrfLeakStore, captureLeakSnapshot, overrideEntryMED, projectLeakChange, reconcileImportRules, withdrawAllLeaksFrom, resolveTableDistance -->
<!-- source: internal/component/bgp/plugins/rib/rib_inject.go -- handleInjectWireRouteForTable -->
<!-- test: internal/component/bgp/plugins/rib/vrf_rib_test.go -- TestSingleProcessBGPRIBIsolatesVRFs -->
<!-- test: internal/component/bgp/plugins/rib/vrf_leak_test.go -- TestVRFLeakConfigValidationRefusals, TestVRFLeakZeroCopyAndLocRIBNextHopTableID, TestVRFLeakPerFamilyFiltersAndSets, TestVRFLeakTransitiveBlocked, TestVRFLeakLiveReloadAndTeardown -->

#### In-process BGP-to-BGP VRF leaking (Option B2)

`bgp-rib` reads the shared `network` root (`network/import` and
`network/instance/*/import`) via `ConfigReads` / `WantsConfig` without claiming
root ownership, compiling per-family `ipv4`/`ipv6` import chains against `policy`
via `policy.CompileRouteChain` under attachment `"bgp-rib instance import"` and
refusing invalid imports (self-import, unknown instance, `filters` without
`final`) identically to `redistribute`.

When both source and target network instances have active `RIBManager`s inside
the single `bgp-rib` process, `electRoute` captures native best-path updates
for `ipv4/unicast` and `ipv6/unicast` under the source shard lock using
`RouteEntry.Clone()` (`captureLeakSnapshot`) and projects them to importing
targets after releasing all source locks (`projectLeakChange`), strictly ordered
per prefix by a shard-serialized monotonic sequence number. One counter numbers the
leaks of all sources (`nextLeakSeq`), so a source that is removed and configured again
is never behind what its targets were told before. Routes that were
themselves leaked (`leakedFromTable != 0`) are never re-projected, blocking
transitive leaking (`default -> red -> blue`) whenever a source lacks or loses
its native winner. Unchanged-MED leaks share the source `Bundle` and `ASPath`
handles zero-copy; a policy `set metric` re-interns only `Bundle.MED` while
keeping `ASPath` and all other handles shared. Target candidate gathering
resolves leaked next hops and SRv6 Service SIDs in the source routing table
(`resolveTableDistance`), and winning leaked routes mirror to target `locrib.Path`
with `NextHopTableID` set to the source table (`254` for `default`,
`1000..1999` for named VRFs) plus imported `Metric`, `DistanceOverride`, and
`Tag` sets while preserving full BGP path attributes for inspection and
Adj-RIB-Out advertisement.

### JSON received-route reconciliation

Received JSON UPDATEs apply Adj-RIB-In withdrawals before announcements, then
reconcile the final stored candidates after releasing the peer lock. Reconciliation
retains the action: withdrawals use the registered withdrawal splitter and semantic
key, while announcements use the registered announcement framing. RFC 8277
Compatibility bytes never identify a route or select a label-stack boundary.

The JSON receive path stores labeled announcements through the same label/CIDR
insertion operation as structured events. It also restores the family next hop
that JSON carries separately from `raw.attributes`, using the existing MP_REACH
writer before interning attributes. Thus a surviving route retains its own label
binding and usable next hop when another peer withdraws.

Registered CIDR keys normalize labeled NLRIs before prefix elections. VPN keys
retain the Route Distinguisher and prefix; ADD-PATH identifies only the received
path removed from its source peer, not a separate election. Removing the best
path publishes the surviving candidate's decision, or one withdrawal when no
candidate remains. Repeating the withdrawal publishes no duplicate change.

Labeled best-path records retain an owned snapshot of the last published label
values, separate from reusable attribute-pool handles and subscriber payloads.
Unchanged labels participate in normal same-best suppression; a real relabel
still publishes a replacement. The snapshot exists only for a live labeled best
record and is removed on withdrawal or peer purge. Ordinary CIDR records remain
pointer-free and carry no label snapshot.

<!-- source: internal/component/bgp/plugins/rib/rib_validation.go -- receivedFamilyAttrs, reconcileReceived, reconcileReceivedNLRIs -->
A negotiated family with no registered `nlrisplit` splitter (a family an
external plugin registered at runtime) cannot be stored. Its routes are not
stored, selected or re-sent, and the RIB says so at Warn once per session, peer
and family, naming the fix, on both receive paths (`reportUnstorableFamily`).
The `doctor-bgp-family-unstorable` finding goes when the session ends
(`forgetUnstorableFamilies`).

<!-- source: internal/component/bgp/plugins/rib/rib.go -- handleReceivedPool, insertPoolNLRIs, settlePeerTransition -->
<!-- source: internal/component/bgp/plugins/rib/rib_unstorable.go -- reportUnstorableFamily, forgetUnstorableFamilies -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- bestPrevStore, checkRouteBestChange, purgeBestPrevForPeer -->

### Received attribute flags

The dedicated AGGREGATOR, COMMUNITIES, EXTENDED_COMMUNITIES and
LARGE_COMMUNITIES pools share values, independently of their received flags.
Each `RouteEntry` retains four Partial facts in a private byte beside its stale
state. Equal values can share the same 48-byte bundle while one received path
is partial and another is complete. `Clone` and retained value copies preserve
these facts; attribute equality includes them, so a flag-only replacement does
not keep the previous path's flag.

`ParseAttributes` establishes the facts from each incoming attribute block.
`ToWireBytes` restores the corresponding received Partial bit only for a present
dedicated optional-transitive attribute. `OtherAttrs` retains its existing full
header handling; well-known and non-transitive attributes keep their required
Partial clearing. Selected and recovery snapshots therefore retain the flag
without consulting the original message cache.

Canonical reconstruction and the MRT snapshot bridge read these four facts
through `AggregatorFlags`, `CommunityFlags`, `ExtCommunityFlags` and
`LargeCommunityFlags`. The accessors share one private flag encoder and expose
no mask layout. They report standard Optional/Transitive bits and the received
Partial fact only: they do not report attribute presence, retain a pool
reference, grant source authority or select Extended Length. Each writer keeps
its existing presence and framing rules, including MRT's preservation of legal
short Extended Length headers in `OtherAttrs`.

RFC 4271 Section 5 forbids clearing a previous AS's Partial bit on a recognized
optional-transitive attribute that is accepted and passed along. Appending a
community to an existing stored attribute preserves that received fact; a fresh
received replacement establishes its own flags. Zero metadata means no retained
received Partial bit. It does not define the flags for attaching a new attribute:
Section 5's attachment rule and the existing policy encoders still govern that
operation. Source authorization and explicit attribute replacement or removal
remain separate from this storage metadata.

<!-- source: internal/component/bgp/plugins/rib/storage/attrparse.go -- ParseAttributes -->
<!-- source: internal/component/bgp/plugins/rib/storage/routeentry.go -- RouteEntry, Clone -->
<!-- source: internal/component/bgp/plugins/rib/storage/routeentry.go -- AggregatorFlags, CommunityFlags, ExtCommunityFlags, LargeCommunityFlags -->
<!-- source: internal/component/bgp/plugins/rib/storage/familyrib.go -- entriesEqual, RouteEntry.ToWireBytes -->
<!-- test: internal/component/bgp/plugins/rib/storage/partial_storage_test.go TestKnownTransitivePartialSurvivesStorage -->
<!-- test: internal/component/bgp/plugins/rib/storage/partial_storage_test.go TestPartialOnlyReplacementUpdatesStoredAttributes -->
<!-- test: internal/component/bgp/plugins/rib/partial_selected_test.go TestReceivedPartialSurvivesSelectedCapture -->
<!-- test: internal/component/bgp/reactor/rfc4271_partial_session_wire_test.go TestReceivedPartialSurvivesOrdinarySessionWire -->

### Received source-policy provenance

Received routes retain `SourcePolicyEpoch`, the policy epoch captured when the
UPDATE was admitted, and `SourceReceipt`, the issuing source Session's identity.
They are independent of the received message ID, dispatch session generation,
validation eligibility and GR staleness. Equal-attribute refreshes replace both
with the incoming event's originals. Labeled and native NLRI storage, ADD-PATH
paths (including identifier zero), retained clones and external event delivery
preserve them. A byte-only insertion has no source receipt and clears an old
receipt even when the attributes are unchanged.

Replay carries a route's attributes, next hop and NLRI as bytes in
`rpc.StoredRoute` (`attr`, `next-hop`, `nlri`). `bgp-adj-rib-in` stores hex text
and decodes it into bytes the replayed route owns, because the route is read
after the store's lock is released. Stored text that does not decode is reported
as an internal defect, and the relay refuses that route.
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- storedRouteWire -->

Replay carries the stored epoch in the typed `rpc.StoredRoute` field
`source-policy-epoch`; selecting-RIB FlowSpec and recovery snapshots carry the
same provenance, including the original source receipt. A replay may use the
source's current dispatch session while retaining its original admission facts.
Zero means unrecorded provenance, never a request to stamp old bytes with the
current epoch or a replacement session's receipt. The immutable selected capture
revises when that receipt changes, even if the selected path's attributes and
monitoring identity remain equal. Capturing a receipt transports identity; it
does not itself acquire engine authorization to send the route.

A recovery snapshot also carries the route's stale level. `request bgp rib
mark-stale` can mark the routes of a connected source, so an election can choose
one, and the export policy must judge it as stale (RFC 9494 Section 4.3).
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoveryCandidateWithLabels -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- queueRecovery -->

The ordinary RIB acquires a source lease before admitting an authorized received
candidate. Every current candidate, including an unelected alternate, and every
owned `RouteEntry` clone holds a local reference to that lease. Equal-attribute
refreshes replace the reference along with the original receipt; byte-only
insertions clear it. Releasing the last reference only wakes the RIB's one lease
worker. The worker performs the engine release and joins final writes outside
peer, storage and attribute-pool locks. The lease registry retains current leases
and pending releases only, with no withdrawn-route or source-session history.
The same shared reference captures the original stable Peer owner and the
original received event's nonzero physical connection ID after that successful
acquire. Owned clones read them through `SourcePeerOwner` and
`SourceConnectionID`; neither is copied into every route or recovered from
current address metadata. A later connection's UPDATE gets another reference;
its UP cannot rewrite the connection on retained routes from the old session.
A connection-constrained lifecycle command judges those original references,
so it can clean up old retained routes while preserving new routes of the same
Peer. Missing or mismatched connection provenance completes no such command. A nil
reference yields explicitly unrecorded zero. This scalar is provenance, while
the engine's receipt and grant checks remain the authorization to send.
The containing received store is keyed by the nonzero configured Peer owner.
Its metadata holds the observed address and current Session token. Selection
uses that containing owner to read protocol metadata while the candidate keeps
the entry's original owner and receipt for dissemination. A passive byte-only
entry can therefore remain useful to forwarding without acquiring authority.

The internal GR source commands carry both immutable identifiers explicitly.
Received mutations match `SourcePeerOwner` and `SourceConnectionID` under the
storage lock; sent mutations match the corresponding original source fields
beside each advertisement's own receipt. The existing active `peerGRState`
captures that physical pair once, and its safety callback checks the same state
pointer before capturing output and again before mutation. An old callback or
an old release therefore cannot act on a successor's GR cycle. Explicit
peer-wide operator commands keep an unscoped active state.

The pending source-lease population supplies original receipts; no address
lookup, completed-source ledger or replacement metadata supplies those rights.
Cleanup holds the original selected destinations before removing input,
reconciles the affected native keys, joins captured and resulting output, then
settles only that physical source's receipts. A failed join is returned with
output still owed on the existing leases. Empty LLGR intermediate steps keep
the same active GR cycle until release or safety expiry, so deleting the last
NO_LLGR route does not make the following decoration and stale mark unknown.
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- registerSourceCommands, sourceCommandDecls -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_mutation.go -- removePhysicalEntriesLocked, removePhysicalSource, receiptsForPhysical -->
<!-- test: internal/component/bgp/plugins/rib/rib_source_commands_test.go TestGRSourceCommandsPreserveOtherPhysicalRoutes -->
<!-- test: internal/component/bgp/plugins/rib/rib_source_commands_test.go TestGRSourceEmptyLLGRContinuation -->

Manual injection uses the existing BGP synthetic-source slot in `ribInPool`.
It participates in forwarding and system-RIB election, alongside received
candidates, but has no source lease. Ordinary output separately elects from
admitted received candidates before applying destination export policy. A
manual forwarding winner cannot suppress a change in that learned selection.
Both selections share one retained candidate snapshot; no historical route
store is added.

In a VRF, a static or connected route that an import rule or a route target
brought in can win the forwarding in the same way. The best record of the prefix
then names no neighbor. An operation that takes a neighbor's routes away
therefore elects each of its prefixes again while the instance holds an injected
or imported route (`forwardingCanHideLearnedLocked`). Without this, the other
neighbors would keep the route.
<!-- source: internal/component/bgp/plugins/rib/rib_source_keys.go -- captureScopedSourceKeysLocked, forwardingCanHideLearnedLocked, reconcileSourceKeys -->
<!-- test: internal/component/bgp/plugins/rib/rib_operator_removal_settlement_test.go TestImportedWinnerDoesNotHideLearnedRemoval, TestSourceKeyReconciliationNamesItsInstance -->

GR and LLGR retention explicitly retain the matching leases before permitting
the candidates to survive physical DOWN. Passive storage can keep an untrusted
receipt without a lease; that receipt alone never authorizes dissemination.

The sent inventory retains the epoch beside its received-owner receipt.
Attribute grouping keeps different epochs separate, and different export
inputs: two held routes with one sent block and distinct inputs are two replay
groups (`docs/architecture/bgp/replay-cursor.md`). Initial and refresh replay
commands carry the epoch in the typed update-route request, not in user route
metadata.
RS and RR retain the admitted epoch in their existing accepted-route inventories,
including work queued before forwarding; no separate permanent store is added.
Their existing route inventories also retain the original received Peer owner
and source receipt. Route keys include that numeric owner, so identical routes
from same-address peers coexist. A DOWN takes only entries with its captured
owner; a repeated old DOWN cannot take another owner's route or transaction.
Withdrawal grouping preserves the retained owner rather than borrowing the
DOWN's identity. Source-policy pins and purge operations use that same original
owner; address buckets remain observations and settlement serialization only.
These fields transport provenance. The source-policy lifecycle owners below
read them to invalidate and restore a source in place.

<!-- source: internal/component/bgp/plugins/rib/storage/routeentry.go -- RouteEntry, Clone -->
<!-- source: internal/component/bgp/plugins/rib/rib_advertise_capture.go -- advertiseRoute.matches -->
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoveryCandidateWithLabels -->
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- flowSpecPath -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- RawRoute, replayStoredRoute -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- groupKey, replayGroupsContext, resendGroupsWithCursor -->

### Bounded selected output

The ordinary selected dispatcher separates its scope revision from the received
message ID, source-policy epoch and retained capture revision. It publishes
current desired native keys under one mutex. The independent current-selection
callback reads only that publication, without engine calls or peer/election
locks. Removing a never-admitted key removes it completely: the scope cut
answers absence without a global per-key tombstone.

Each explicitly admitted destination Session has one long-lived worker and at
most one final-writer batch in flight. Its pending key set is limited to current
desired keys, possible acknowledged output and that one batch. A completion
projection holds native identity, revision and source receipt, never another
copy of route attributes. An unchanged receipt acknowledges the new revision
of an ordinary local origin and keeps its output eligible for refresh and
withdrawal. Suppression confirms retirement; once its current key
also disappears, no absence remains owed. A withdrawal following an in-flight
announcement remains owed until the final announcement receipt determines
whether a removal is needed. An uncertain failed call never counts as completed
output removal.

Route bytes are projected into the selected RPC value once per changed winner
and shared by destination batches. Batches are split using the larger actual
encoded request and widest complete response, including envelope and deadline,
against the IPC frame limit. The destination measures its ordinary and
refresh-marked request envelopes at admission. Each packer uses cached item
budgets while admitting the bounded batch, after the route's shared projection
has been sized once. A single oversized route stays owed with its own
failure; other keys and other destinations continue. DOWN cancels and joins
the captured destination worker before releasing its output projection. Plugin
stop joins all workers before releasing shared capture/source state.

A batch lists the destination's pending keys in the iteration order of the
pending set, which is no defined order: two different prefixes owed to one
destination may reach the wire in either order, and selected output owes none
between them ("Design decisions" below). The order of one prefix is kept. The
pending set holds a key once (family, prefix and native NLRI) and the packer
reads that key's state current at batch time, and a destination has one batch
in flight, so the worker never offers a later state of a prefix before an
earlier one. An intermediate state may be coalesced away.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- itemsForKeysLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- selectedDestination, run, pendingItemsLocked -->

Initial readiness follows the final writer receipts of the keys that were current
when the Session came up, also when there were none. The worker writes these first
keys before any later one, and reports when the engine answered each of them once.
A key that is published later never delays the report.

| What ends a first key | Why |
|-----------------------|-----|
| It was written, or the neighbor already held the route | Answered |
| Export policy refused it, or the Session did not negotiate its family (`suppressed`) | Decided against |
| The writer cannot send it (`refused`) | Decided against |
| A direct route holds the slot (`held-back`) | The reactor sent the neighbor that route |
| It was withdrawn, or held back behind an aggregate, before its write | Nothing is owed for it |
| It was withdrawn after a write without an answer | The withdrawal was written |

A stale revision and a failed write end nothing: the key is written again. A first key
that changed waits as before, in its newest version. After a failed batch of first keys
the worker sends one batch of the others (`sendBesideFailing`), so an export filter
that does not answer holds back no later change. After a refused report it sends one
batch before it reports again.

`InitialUpdate` marks the first keys and the aggregates of the Session start, and no
other route. The replay fence counts the answers to marked routes as progress, and new
keys have no end. An unmarked route does not wait for that fence: a selected batch is
written by its own request and never enters the forward queue.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_first.go -- earlyKeys, owedAtStart, reportDueLocked, sendBesideFailing -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_first_test.go TestReadyIgnoresKeysAfterTheSessionStart, TestEverySettledFirstKeyLeavesTheReport, TestFailingFirstKeyHoldsNoLaterRoute, TestRefusedReportHoldsNoRoute -->
<!-- test: internal/component/bgp/reactor/selected_later_key_fence_test.go TestSelectedOutputPassesTheReplayFence -->

*The aggregates of a Session start* go before its report. One goroutine for each
session sends the Adj-RIB-Out replay, then the aggregates (`runPeerUpReplay`). A peer
without a selected worker is reported there, after both. With a selected worker, the
worker holds its report until that goroutine is done, and goes on writing routes. It
MUST NOT send an aggregate itself: the command comes back as an admitted origin, whose
join waits for this same worker (`originBarrier`). That command ends after 10 seconds,
so its key goes in front of the first keys. An aggregate that could not be sent does
not hold the report, and `runAggregateRetries` sends it later. The commands run under
the context of the session. Its DOWN cancels them and leaves no retry behind.
<!-- source: internal/component/bgp/plugins/rib/rib_source_shutdown.go -- peerUpReplay, runPeerUpReplay, launchPeerUpReplay -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_first.go -- aggregatesSettled, queueAggregateAheadLocked -->
<!-- test: internal/component/bgp/plugins/rib/rib_peer_up_aggregates_test.go TestReadyFollowsAggregates, TestAggregatesEndWithTheirSession -->

Transaction callers use the same scheduler settlement barrier, restricted
to affected destinations. A source barrier includes old acknowledged and
in-flight source identities after desired selection has changed. Abort restores
fresh source authority and renews its scope revisions even when route bytes and
the original source receipt are unchanged. Old queued work therefore cannot
regain admission through a restored lease.

Capture failures remain latched. Destination and source-lease operational
failures are scoped to the current affected owner, reported through the SDK and
cleared after successful reconciliation. One runtime doctor callback combines
these findings; an unrelated healthy source or recipient remains usable.

The dispatcher and its current-selection callback are initialized by `bgp-rib`.
Its declared event-settlement callback joins queued and in-flight selected work,
then pending final source releases, before global quiesce can succeed. Neither
wait holds an election, peer or publication lock.

State admission reads the engine's per-recipient `selected-destination` and
captured `destination-session` facts. Eligible UP, including an attached-UP
delivered while that address is already marked up, starts the exact destination
worker and seeds its current selection. It bypasses legacy SENT-history replay.
An empty selection still reports readiness through that worker. A source-only
observer or explicit-role recipient keeps the legacy state behavior and starts
no ordinary worker. DOWN cancels and joins only the worker named by its captured
connection token, even when delivery no longer marks that process eligible.
If the join deadline expires, the destination remains owed until its worker
finishes. The worker releases its own session and any obsolete scoped selection
once the last writer for that scope has joined.
The worker never discovers authority by trying a selected RPC; the engine's
final writer independently checks permission on every operation.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- destinationDown, destinationFinished -->
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- pruneDisconnectedOriginsLocked -->

A targeted `state` up with reason `export-policy` asks only the existing ordinary
owner to re-evaluate current learned selections on the same captured Session.
The `export-policy-all` reason also rechecks local selections for that destination.
Both handlers consume these events before connection bookkeeping. The worker
waits for the previous answer and then queues the applicable current keys.
Local origins stay admitted through both events. Learned-only reoffer leaves
their output in place. The events arm no readiness fence and send no refresh
markers. The settlement barrier waits for the queued work and its final receipts.
A late old-Session event cannot create a replacement destination.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_policy.go -- reofferExportPolicy, consumeExportPolicy -->
<!-- source: internal/component/bgp/server/export_policy_event.go -- OnPeerExportPolicy -->

The engine also sends `ordinary-replay-owned`, `rib-from-disable`, and
`rib-to-disable` to state observers of that captured UP (and carries
`rib-from-disable` on received ROUTE-REFRESH events). Adj-RIB-In records the
peer state and reports readiness, but skips both received-route and FlowSpec
automatic replay while `ordinary-replay-owned` or `rib-from-disable` is set
(with `rib-from-disable`, `request bgp adj-rib-in replay peer <peer>` is also refused,
naming the peer and the `rib from` line to remove). This prevents retained
input from bypassing current selection on reconnect or reaching a peer excluded
from the RIB. With neither flag set, existing RS/RR claims and per-peer
unheld-role fallback still decide auxiliary replay.

`bgp-rib` likewise skips peer-up SENT-history replay, aggregate replay,
ROUTE-REFRESH handling, and `clear bgp rib out` resend for a peer whose current
session carries `rib-from-disable` (the reactor answers that peer's refresh from
its configured and direct tables), while still signaling session ready when a
replay fence is armed. On every peer, `collectPeerUpReplay` leaves direct
non-selected local-origin rows (`LocalOrigin && !Selected`) to the reactor at
session up while retaining them in legacy refresh (`peerUp == false`).

When a direct route currently holds a prefix slot on an ordinary destination,
the engine answers `SelectRoutes` with `SelectedHeldBack`: `bgp-rib` keeps
`acknowledged[key].possible` true (so the key stays eligible for hand-back and
withdrawal) while marking `heldBack` true so the worker settles without retry
and local-origin intake reports zero on-wire announcements. When the direct
route is later withdrawn, the reactor hands the displaced prefix back through
the prefix-restricted form of `request bgp rib refresh-selected`
(`... family <afi/safi> prefix <key> ...`), which queues only those keys on the
destination worker as fresh selected writes with no BoRR or EoRR markers and
leaves keys with no current RIB winner unwritten.
<!-- source: internal/component/bgp/server/selected_state.go -- selectedStatePeer, selectedRefreshPeer -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- handleStructuredState, handleState -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_commands.go -- replayCommand -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- collectGroupedRibOutRoutesFiltered -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- completeLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- requestPrefixRefreshTarget -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- parseRefreshSelectedCommand, refreshSelected -->

Ordinary Route Refresh carries its receiving Peer owner and exact Session
through both public event rails. The existing destination worker coalesces at
most one pending request per registered family beside one active replay. It
awaits Begin, captures that family's current desired keys and possible output,
then requests an explicit replay for those keys, including when enhanced markers
were not negotiated. If a key changes during its successful replay, the worker
settles its replacement as ordinary output before End. It also joins replay
of current configured announcements (and still-desired formerly configured
entries held in the pending desired store) from the requested family and the
original destination's SENT inventory. A replay of a held configured key uses
its original write receipt S, its local origin receipt, and its captured recipe;
reoffering a previously policy-withdrawn key requires the same live recipe, an
exact empty slot, and the authenticated W denial proof and output cut. A cut
mismatch refuses that attempt, and only a new offer from the current recipe at
a fresh cut may proceed (via `renew`, capped at eight fresh admission attempts
per captured operation). A joined S2 starts a fresh held revision. Configured
replays still carry zero source policy epoch, so the writer refuses a learned
receipt even if it receives one, and still check the final one-key
`Announced=1, Withdrawn=0` clean acknowledgment before End (including when
policy sends a withdrawal); a `prepared` or uncertain result cannot complete
the bracket. The worker releases source and recipient locks before calling the
engine, so other recipients continue independently.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go -- replayConfiguredSent, sendConfiguredRefreshRoute -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_tx.go -- executeReplayTransition, commitStagedTransition, reconcileInFlightStage -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_configured_refresh_test.go TestSelectedRefreshJoinsOnlyCurrentConfiguredOutput -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_prepolicy_test.go TestRefreshPolicyDenialAndRestorationFeedback -->
<!-- test: test/plugin/refresh-config-static.ci -->

A bound replay the engine refuses with `failure-cause` 1 — across any of the
seven replay controls (`renew`, `offer`, `commit`, `status`, `cancel`, `ack`,
and the positive held reoffer) — settles as a definite non-delivery to an ended
Session. The worker recognizes it only from a result that validated, carries
that cause and answers `errors.Is(err, rpc.ErrTargetSessionRetired)`, on the
typed and the framed transport alike; it never reads the failure's text. It
then sends that Session nothing more — neither a retry, nor `status(T)`, nor
End: it drops the active refresh run with its captured cut and pending
configured keys, every queued refresh, and any in-flight transaction `T`,
staged effective bytes, pending desired entries, W certificates, and
unconfirmed `commit(T)` retirement obligation for that Session, releasing pool
references back to baseline. No S2 or receipt is installed and no withdrawal is
sent. A join reports the destination refused at once instead of waiting, a
later refresh request for that Session is refused, and a successor Session
starts from its own initial sync with nothing carried over. The Session's held
output still leaves through DOWN, which the settlement neither replaces nor
waits for, because the engine can retire a Session before the plugin sees its
DOWN. Cause zero or absent, a transport failure and a result that fails
validation stay an unknown outcome: the worker keeps the run and in-flight `T`
and reconciles via `status(T)` or retries. Every replay request's peer selector
and its destination owner and Session come from the one stored capture of that
destination, because the engine answers the same cause for a selector that does
not match the captured owner's peer, even while that Session is still
established.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_retired.go -- classifyRetiredSession, settleRetiredLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_tx.go -- settleReplaySessionRetired, buildReplayBaseInput -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_retired_test.go TestReplayRetiredSessionCauseSettlesAsNonDelivery -->

An ordinary batch and a refresh marker settle the same way when the engine
answers the ended-session `failure-cause` of `select-routes` or
`select-refresh`. The engine's other refusals of a selected call stay an unknown
outcome and are retried each second, because the Session can still be
established.

A family that the Session did not negotiate is no refusal but a final outcome of
Begin. `bgp-rib` does not know the negotiated families: it takes the families of
a refresh from the command, or from the routes it holds for any neighbor. The
worker drops that refresh, sends none of its routes and no End, and goes on with
the neighbor's other refreshes and routes.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- refreshStep, dropUnnegotiatedRefresh -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_unnegotiated_family_test.go TestLocalRefreshGoesOnPastFamilyNeighborDidNotNegotiate -->

A refresh goes in front of the readiness report, its End included, with two
exceptions. The engine refuses a BoRR before the End-of-RIB of its family
(`rpc.ErrEndOfRIBNotSent`), and that End-of-RIB waits for the report. So the worker
puts such a refresh back in its queue, goes on, and starts it again after the report
(`postponeRefreshLocked`). The other exception is the next paragraph.

*A refresh waits for the sent event of the End-of-RIB.* The reactor writes the
configured and direct routes, and `bgp-rib` learns of each from its sent event. The
events are applied in the order of the writes, beside the worker. So the engine can
accept a BoRR while `bgp-rib` still misses a route that left ahead of it, and the
neighbor would remove that route at the EoRR. After an accepted BoRR the worker therefore
puts the refresh back in its queue until the sent event of the End-of-RIB is applied
(`sentEventOwed`). It looks each second, and sends no second BoRR.

| Case | The refresh |
|------|-------------|
| Before the report, or within 10 seconds after it | Waits |
| The engine refused the BoRR before, because the End-of-RIB came late | Waits |
| No event came 10 seconds after the BoRR: the End-of-RIB was a raw packet, or `manual-eor` withholds it on a session without graceful restart | Goes on. By then the events of the routes ahead of the BoRR have had their time |
| More than 10 seconds after the report, with no refusal | Does not wait for this event, but for the one below |
| The neighbor has no Enhanced Route Refresh | Goes on at once. Without an EoRR the neighbor removes nothing |
| `bgp-rib` joined the session while it ran (`attached`), so the event can have passed before | Does not wait for this event, but for the one below |

*A refresh waits for the sent event of the last UPDATE before its BoRR*, at any time in a
session. A reload can write a configured route just before the refresh, and its sent event
can still be on its way when the BoRR is accepted. The answer to Begin names that UPDATE
(`last-update-id`). It leaves out the UPDATEs that carried the selection. The worker wrote
each of those routes, has the receipt, and starts a refresh only between two batches. So a
refresh behind a large selected push does not wait for the events of that push.

The worker waits as above until the event is applied (`configuredRecorded`). When it is not
applied 10 seconds after the BoRR, the replay of the selection and the recorded configured
routes leave, and no EoRR does (`endUnrecordedRefresh`): Ze knows that a route is missing,
and the neighbor keeps what it was not sent again. Ze logs the failed family with its
repair. `clear bgp rib out-excluding-owner` and `request bgp rib refresh-selected` fail with
that reason. The worker then waits for nothing more, but the family stays owed: the late
event queues one whole new refresh on this worker (`oweSelectedRefresh`, and "The family
stays owed" below).
<!-- source: internal/component/bgp/plugins/rib/rib_selected_first.go -- configuredRecorded, endUnrecordedRefresh, unrecordedRefresh -->
<!-- source: internal/component/bgp/reactor/selected_refresh.go -- SelectRefresh -->
<!-- source: internal/component/bgp/reactor/session_wire.go -- noteUpdatePublishedHeld, lastUnselectedHeld -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_sent_order_test.go TestOrdinaryRefreshWaitsForConfiguredRouteOfReload, TestOrdinaryRefreshWithoutSentEventSendsNoEoRR, TestOrdinaryRefreshIsSentAgainAfterLateEvent, TestOrdinaryRefreshNeedsNoEventOfSelectedRoutes -->

After its process is started again, `bgp-rib` joins the running sessions and does not learn
the configured and direct routes that were sent before. While no later UPDATE was sent on
the session, a refresh ends without an EoRR, as above. After one, its answer lacks those
routes, and a neighbor with Enhanced Route Refresh removes them at the EoRR. This is an open
defect.

The wait is no fault. `show rib bgp | status` names it. The warning about selected
output, the doctor and the metric `ze_rib_selected_failed_destinations` leave it out
(`faultLocked`). A real failure beside the wait is not hidden by it: it stays until the
next ordinary batch leaves, or until none is owed. When the wait ends first, the
failure stays until a batch or the End of the refresh leaves. A BoRR that was accepted
does not end it, because it says nothing of the routes. A command that asked for the
refresh waits for it. The prefix form of `request bgp rib refresh-selected` does not
(`barrierKeys`), because the reactor holds direct withdrawals until that form answers.

<!-- source: internal/component/bgp/plugins/rib/rib_selected_first.go -- noteBegin, startingLocked, sentEventOwed, noteAttached, barrierKeys -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_diagnostic.go -- faultLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_metrics.go -- updateSelectedMetrics -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- run -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go -- bindSelectedRefresh -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_refresh_sent_event_test.go TestRefreshWaitsForSentConfiguredRoute, TestRefreshIsAnsweredWithoutSentEndOfRIB, TestRefreshAfterLateEndOfRIB, TestRefreshThatWaitsForNoSentEvent, TestRefreshAskedAgainWhileItWaits, TestPrefixRequestPassesWaitingRefresh, TestWaitForSentEventIsNoFault, TestWaitingRefreshKeepsRealFailure, TestFailureBesideWaitingRefreshEnds, TestWaitingRefreshIsNoFailedDestination -->

The engine can refuse the BoRR after the report too: with `manual-eor` until somebody
asks for the End-of-RIB, and without it while another fence owner still replays. Such a
refresh also goes back in the queue. A refresh in the queue has sent no route and captured
no key, whether its BoRR left or not, so it holds
back no route: the ordinary batches go on, new routes and withdrawals alike. The worker
tries again after a second, and the reason for the wait stays the failure of the neighbor
in `show rib bgp | status` meanwhile (`refreshRefusal`), unless a real failure stands
there (`failsOutput`). The doctor names it too when the
End-of-RIB has not left. When the wait
is over, the refresh captures its keys and holds back the ordinary batches until
its End.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_first.go -- nextRefresh, postponeRefreshLocked, failsOutput -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_first_test.go TestRefreshBeforeMarkerDoesNotHoldReady, TestRefusedRefreshHoldsNoRoute -->

No settlement waits for such a refresh, because with `manual-eor` it can wait for ever. A
source cleanup and the release of a source lease pass over every refresh that captured no
key yet (`outputSettledLocked`): it reads the selection only when it goes on, so it holds no
route of a source that was removed before. An event settlement passes over a refresh that
waits for the End-of-RIB or for its sent event (`eventsSettledLocked`). A change of the export policy of any
neighbor asks for that settlement. A caller that asked for the refresh itself still waits
for it (`settledLocked`).

While routes are on their way to a neighbor whose refresh waits, a source lease that has
to stay held is no fault: `sourceReleaseReady` answers that the output converges. It is a
fault when a route cannot leave.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_barrier.go -- settledLocked, eventsSettledLocked, outputSettledLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_event_settlement.go -- settleEvents -->
<!-- test: internal/component/bgp/plugins/rib/rib_postponed_refresh_settlement_test.go TestPostponedRefreshHoldsNoSettlement -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_refresh_sent_event_test.go TestSourceReleaseConvergesBesideWaitingRefresh -->

A refresh whose step fails in another way is tried again each second, and it holds back
the ordinary batches of its neighbor. One example is an export filter that does not
answer. The withdrawals do
not wait: after each failed step the worker sends one ordinary batch of the
pending keys that have no route any more (`withdrawBesideRefresh`). RFC 7313
Section 4 lets a changed route entry leave during a refresh. The refresh reads the
current selection for each of its batches, so it does not announce such a key
again. A replacement route still waits for the refresh. A source cleanup waits for
the whole of a refresh that captured its keys, because that refresh can hold routes
of the source.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- withdrawBesideRefresh -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_refresh_withdrawal_test.go TestWithdrawalLeavesBesideFailingRefresh -->

Two kinds of caller join a destination, and they read a retired one differently.
A refresh asked that destination for output, so `barrierDestinations` reports it
refused, also when the Session's DOWN removed the worker before the caller woke.
A source cleanup, an event settlement, an origin join and the lease release guard
ask only what is still owed, and a Session whose Adj-RIB-Out ended is owed
nothing, so `settleSourceDestinations`, `settleEvents`, `originBarrier` and
`sourceReleaseReady` pass over it. A source cleanup also does not wait for a
destination's readiness report, which carries no route of the source.

Only the ended-session cause lets them pass over a destination
(`selectedDestination.sessionEnded`), and the engine gives it from the FSM of the
Session that carries the token, or from that Session's writer when a failed write
closed the connection before the FSM left Established. The `update-route` cause of a bound replay is
wider and does not prove that the Session ended. A worker it retired sends
nothing more but keeps its obligations until DOWN. A source cleanup and an event
settlement read its refusal at once, without a wait, the source lease stays
held, and the doctor reports the destination. An origin join waits for the DOWN
within its caller's deadline, so an announcement, a withdrawal or an
origin-distance change is not refused because one session is ending.

The cleanup needs this because it runs inside another plugin's DOWN handler. The
engine delivers a DOWN to one plugin at a time, `bgp-gr` before `bgp-rib`, and
`bgp-gr` sends its source commands from that handler. The source peer is usually
a destination too, and a second peer can drop with it. If the cleanup waited for
such a destination, only the RIB's own DOWN could end the wait, and that DOWN is
delivered after the handler returns: the RIB command loop would stay blocked,
every `show` command that asks the RIB with it, until the thirty-second command
budget ended.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_retired.go -- classifyEndedSession, sessionEnded -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_barrier.go -- barrierDestinations, settleSourceDestinations, settleOwed, awaitDestinations, sourceReleaseReady -->
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- originBarrier -->
<!-- source: internal/component/bgp/reactor/reactor_api_selected.go -- selectedDestination -->
<!-- source: internal/component/bgp/server/events.go -- deliverPeerState -->
<!-- test: internal/component/bgp/plugins/rib/rib_source_output_ended_test.go TestGRSourceCleanupSkipsEndedDestination -->
<!-- test: internal/component/bgp/plugins/rib/rib_source_output_ended_test.go TestGRSourceCleanupKeepsDestinationRetiredByWiderCause -->
<!-- test: internal/component/bgp/plugins/gr/llgr_ended_destination_test.go TestLLGREntryCompletesWhileItsSourceIsAnEndedDestination -->

The initial cut bounds keys and source receipt identities. Replacement writes
outside that cut retain one conservative uncertainty bit until End rather than
growing source history. Initial readiness and event settlement include the final End
receipt, except for a refresh postponed for the End-of-RIB or its sent event. A source
settlement includes it once the refresh captured its keys. Status exposes pending and active refresh obligations.
Non-selected recipients retain their legacy SENT replay and marker order under
the engine's existing grants. When the RIB holds a captured destination Session
for that recipient, both legacy ROUTE-REFRESH (`replayLegacyRefresh`) and
`clear bgp rib out` (`resendFamiliesBracketed`) bind their BoRR/EoRR markers
alongside their route commands through `update-route` `PeerMarker` requests
carrying the captured destination owner, Session and deadline, and stop before
routes or EoRR if that Session retires; only the uncaptured zero-session form
falls back to unbound `dispatchPeerAction`. Before that fallback, the RIB compares a captured
refresh with the latest live owner and Session stored in its existing peer
metadata. A stale observation cannot replay SENT to a replacement. A current
ordinary observation without eligibility also cannot borrow legacy replay.

Source-policy phases, explicit stale purge, safety-net expiry and non-GR peer
DOWN capture affected worker incarnations before removing input. Source-policy,
purge and expiry publish replacements and join both that captured set and
remaining source obligations before releasing source leases; peer DOWN holds
those captured and post-reconciliation destinations on the lease without
blocking event delivery, and the destination worker wakes the lease worker as
each batch settles so normal convergence releases promptly without raising a
spurious doctor failure. This includes an old winner that disappeared before
any wire receipt.
Command/timer settlement is bounded by the process lifetime and the existing
cancellable-operation budget. Before mutation, a transient operation hold blocks
the existing last-reference release worker. While that hold remains active,
post-mutation capture adds workers admitted after the first capture to the same
coalesced lease obligations, even when the foreground join has been refused or
canceled. After publication and an attempted join, the release worker checks
those obligations without waiting, so a refused foreground join cannot release
the source. Each live lease coalesces
one pointer per unjoined worker; a retry prunes only workers whose done channel
has closed, never a worker merely replaced by a new Session. These obligations
end with the source lease and add no source or destination history. Unrelated
source releases continue independently. Lease and dispatcher mutexes never nest.

The operator commands `release-routes`, `delete-with-community` and
`retain-routes` with a family list do the same as `purge-stale`. They answer done
once the neighbors with a selected worker were sent the withdrawals or the
replacements. If that cannot be confirmed within 30 seconds, the answer is an
error that says a neighbor can still hold a route. The routes stay removed.
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- retainRoutes, releaseRetainedRoutes -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands_community.go -- deleteWithCommunityCommand -->
<!-- test: internal/component/bgp/plugins/rib/rib_operator_removal_settlement_test.go TestOperatorRemovalAnswersAfterItsWithdrawal -->

<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- requestRefresh, refreshStep, replayLegacyRefresh, currentRefreshSession, rememberRefreshSession -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_barrier.go -- sourceDestinations, sourceReleaseReady -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_lease.go -- holdSourceOutput, settleReceipts -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_output.go -- settleSourceOutput, settlePurgedSource, beginDownSourceHold, finishDownSourceHold -->
<!-- source: internal/component/bgp/plugins/rib/rib_event_settlement.go -- settleEvents -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- runRIBPlugin, handleStructuredState, handleState -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- setOnSettled -->
<!-- source: internal/component/bgp/plugins/rib/rib_ordinary_destination.go -- updateSelectedDestination -->

A failed barrier names unresolved destination addresses and Session tokens.
Its operator error fits the existing 4096-byte event-settlement failure field;
the IPC limit is unchanged. When complete causes exceed that field, the reply
keeps whole identities in address/Session order, explicitly counts omitted
identities and cause details, and ends with `ze show rib bgp | status` as its fix.
The local error chain still retains the original deadline and every destination
cause. `selected-output` in that existing status document lists every current
unsettled destination, its pending and in-flight counts, readiness and any full
failure cause. It is a fresh, neutral snapshot, not another completion ledger
or a doctor failure during normal convergence. Settled or ended destinations
leave that list; retrying quiesce must still join the actual writers.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_failure.go -- selectedBarrierError -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_status.go -- unsettledStatus -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- status -->

<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- selectedDispatch, currentSelection -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_batch.go -- selectedItemSize, newSelectedBatchEnvelope, selectedDispatchBatch, pack -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_barrier.go -- barrierDestinations, settleSourceDestinations, settleOwed -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_diagnostic.go -- doctorFailures -->

### Route-server physical actors

RS keys its peer state, capabilities, UPDATE workers, validation workers and
pause bookkeeping by the original nonzero Peer owner and physical connection.
The address stays display and selector data. Two named peers sharing an address
have independent actors; a delayed old DOWN cannot close a successor actor or
consume its retention verdict. The source-policy barrier joins every already
admitted physical lane of its original owner rather than creating a lane from
the source address.
<!-- source: internal/component/bgp/plugins/rs/server.go -- dispatchText, dispatchStructured, wireFlowControl -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- handleState, handleStateDown -->
<!-- source: internal/component/bgp/plugins/rs/source_policy.go -- settleSource -->

### Source-policy lifecycle owners

`bgp-rib`, `bgp-adj-rib-in` and `bgp-rs` register an `OnSourcePolicy` handler, so each
declares itself a source-policy owner at Stage 1 and answers the four phases of
an RFC 8212 Section 3 import invalidation (`docs/architecture/api/process-protocol.md`).
`bgp-rib` selects its received store and transaction by the captured
`source.peer-owner`. Its `source.peer` address is observed display data.
`bgp-adj-rib-in` keys source-policy ledgers and denial bounds by the captured
original `source.peer-owner`, independently of the diagnostic address. Prepare
requires that owner's captured established physical connection; a same-address
sibling supplies no authority. Typed and full-JSON DOWN retire only the captured
owner and current physical connection, leaving a sibling and a newer connection
untouched. Address-only DOWN clears only unowned observations; it authorizes
no physical lifecycle or source-policy phase. The auxiliary installed, pending and early-decision stores qualify their outer
source key by the original owner and address. The native route key remains
48 bytes. An unowned byte observation has a distinct observational outer key;
it never matches an owned eligibility query or source-policy transaction.
One current value per owner/native path retains its original physical connection,
ingress message and unchanged source receipt. The receipt remains passive data;
this optional store acquires no lease or dissemination grant merely by storing it. Older physical callbacks, withdrawals and late UPDATEs
cannot replace or retire the successor; a same-address owner holds an independent
store. OPEN metadata is keyed by that same original owner and physical connection
and is retained only while current installed or pending paths refer to it.

Broad replay, explicit replay and operator address selectors retain their
existing aggregate behavior, traversing all matching outer stores. Exact
validation replay instead carries the changed path's original owner and physical
connection, so a missing original returns a withdrawal even if a sibling holds
the same prefix. The output caller still owes its existing source and destination
authorization; these storage keys acquire no engine authority. No observational
limit, eviction policy, current-address source fallback or completed-lifetime
history is added. Each phase
changes state under the store lock, releases it, and returns only after its
downstream work is done.

| Phase | `bgp-rib` | `bgp-adj-rib-in` |
|-------|-----------|------------------|
| Prepare | Refuses a source whose session is down, a token older than a path it already holds (a stored epoch above `policy-epoch`), and a source another open transaction holds. Pins the identity of every stored path: family, NLRI, received message ID and attribute fingerprint | Same refusals. Pins the `RawRoute` pointers of the source's installed and validation-pending routes |
| Apply | Records the denial bound on the source's `PeerRIB`, keeping the bound it held before: every path stored at or below the captured epoch leaves candidacy (`candidateAdmitted`) and FlowSpec authorization, in place. Withdraws the forwarded copies those paths own at every destination and holds their sent entries, a copy of an older version included, because the change that replaced it can still wait in the client's forward queue, then re-elects each pinned route and emits each best change as soon as its election answers, all before the receipt | Records the bound, keeping the previous one; `routeEligible`, replay and `replay path` exclude the paths, VPN and the other families keyed by NLRI included |
| Abort | With target zero (prepared, never applied) only releases the pins: no restamp, no re-election, no write; a zero target after apply is refused. Otherwise restamps each pinned path still stored with the same identity to `next-policy-epoch`. After an apply it also drops every other denied path, puts back the bound from before the apply, returns the held copies of restored paths to the sent inventory under the new epoch and announces them again, but for a copy of an older version, whose replacement the forward queue still holds. A held copy whose key another owner now holds at that destination (the survivor a recovery round wrote) is announced again too and stays out of the inventory: the destination owes it to its recovery election, which chooses between the restored path and the survivor and writes the winner. It then re-elects and emits. No Route Refresh and no import evaluation | Restamps the pinned pointers still stored; after an apply, drops the rest and puts back the previous bound |
| Finalize | Admitted only after apply: abort closes a transaction that was not applied. Removes the denied paths, so no denied state is retained for a later recovery, and releases the held sent entries. The bound stays | Same, without sent entries |

The ledger both owners keep (stage, captured identity, recorded outcome of
each phase, and the admission of a phase) is one package,
`internal/core/bgp/sourcepolicy`; what a phase does to a store stays in each
owner. For a live original reflector actor, a target-zero abort of a transaction
that never prepared is a successful no-op, including when another transaction
holds the ledger. It changes no pins, epochs or output. An abort carrying a
target still requires its prepared transaction. The reflector asks the shared
ledger before inspecting the held transaction's pins.
<!-- source: internal/component/bgp/plugins/rr/source_policy.go -- abortSourcePolicy -->
<!-- test: internal/component/bgp/plugins/rr/source_policy_abort_unprepared_test.go TestRRUnpreparedAbortPreservesLiveSource -->

`bgp-adj-rib-in` holds no FlowSpec rule, so for FlowSpec it defers to
the FlowSpec provider `ribevents.RouteEligible` asks first, `bgp-rib`, which
applies the denial to FlowSpec authorization. For every other family a query
for a route the store does not hold is answered ineligible.

Best-change publication is the bus emit. A subscriber in the daemon has run
when the emit returns, redistribution included, but a subscriber in a process
of its own has the change queued and not yet applied. The event bus offers no emit-and-wait, so the
owner's receipt does not prove those consumers settled; the coordinator owns
that barrier after the owner call, beside the destination writers it already
joins. It drains the plugin-process subscribers of `bgp-rib/validation-change`
as well: `bgp-adj-rib-in` publishes one on apply and abort when its validation
gate is on, and `bgp-rib` answers it with best changes a forwarder relays. That
drain also runs after each owner's call, before the next owner is called.

The coordinator calls the captured owners in their registered dependency order
(`Dependencies`, `OptionalDependencies` and `StartAfter`, as startup orders
them), breaking
ties by name, for every phase. `bgp-rs` depends on `bgp-rib` and
`bgp-adj-rib-in`, so it is called after both, and a relay their phase caused is
already queued on its source worker when its own settle runs.

`bgp-rib` is the only downstream writer of a forwarded copy. Its sent inventory
holds every copy a forwarder (`bgp-rs`, `bgp-rr`) sent, so its apply withdraws
them with sent-owner authority and the destination's recovery re-elects at a
destination without ADD-PATH. The forwarders only settle their own pending
work. Prepare therefore refuses, before anything is published, a source whose
UPDATEs reach a forwarder (an owner declaring `FencesLiveForwards`) while the
process answering the RIB recovery command is not a captured owner: the message
names the peer and the forwarder, and tells the operator to attach the RIB to
the peer with `receive [ update-received ]` or to take the peer down around the
change.

Pins are temporary and belong to one transaction: no second route store and no
copied UPDATE. A path the source withdrew, GR purged or a later UPDATE replaced
no longer matches its pin and is never restored. A duplicate of a completed
phase returns its recorded outcome without writing again. A foreign or stale
token, a phase out of order and an abort after finalize are refused before any
change. When the source's session goes down, its transaction and held
references go with its routes, so a later phase is refused rather than applied
to a successor session. A `PeerRIB` that GR retains keeps its bound, so its
denied paths stay ineligible until GR purges them.

Losing the session inside the window fails closed. The transaction drops with
the session and the bound stays; neither owner restores anything locally. The
coordinator's later abort is refused, and the coordinator reports the
compensation as incomplete, naming the peer and the owner that refused.

`bgp-rs` is an owner with a handler too, but it holds no route and runs no
election: it forwards each UPDATE and keeps, per source, its queued forwarding
work and the withdrawal inventory a departure is built from, each key stamped
with the policy epoch it was admitted under. Its phases act on those two, and
the withdrawal or replacement of every copy it forwarded is `bgp-rib`'s apply
above, because `bgp-rs` depends on `bgp-rib`, whose sent inventory holds those
copies, and the destination's recovery worker elects the replacement from it.

| Phase | `bgp-rs` |
|-------|----------|
| Prepare | Refuses a source whose session is down, a token older than a key it already forwarded, and a source another open transaction holds. Waits for a departure still queued for the source to be sent and for every item on the source's worker, its forward batch included, to reach the engine. Pins the source's withdrawal-inventory keys |
| Apply | Settles the source's worker again, so every forward queued for the source, and each relay of the receive store's (`bgp-adj-rib-in`) eligibility change, has reached the engine before the receipt. The relay is covered because the coordinator calls `bgp-rs` after `bgp-adj-rib-in` and `bgp-rib` and drains the validation-change subscribers in between, not by anything `bgp-rs` does. The keys stay for abort |
| Abort | With target zero only releases the pins. Otherwise restamps each pinned key still held at or below the captured epoch to `next-policy-epoch`, then settles the worker, so the receive store's re-announcement relays, queued before this phase by the same order and drain, have reached the engine before the receipt |
| Finalize | Removes every key held at or below the captured epoch, so a later departure owes none of the denied routes |

A settle is bounded by the request's deadline, and a settle that does not
finish is the phase's error. The session's down drops its transaction with its
inventory. `bgp-rs` answers it on either transport: DirectBridge in process,
the RPC when it runs forked.

`bgp-rr` is an owner that settles its own pending work for the source in each
phase and drops the denied entries it keeps for the source on finalize. Like
`bgp-rs`, it neither withdraws nor replaces a copy it forwarded: that is
`bgp-rib`'s apply. It waits for no running replay. The engine advances the
source's policy epoch before it asks for apply, and refuses a stored announcement
that names an older one, so a page read under the old policy is not sent.

A peer-up replay of `bgp-rs` or `bgp-rr` that reads the store during the change does not
send a table without the source. The page names the source
([`undecided`](../bgp/replay-cursor.md#family-scoped-adj-rib-in-replay-paging)), and the
replay reads it again until the change is accepted or aborted. When the time budget of the
replay runs out first, the replay is owed and is repeated.
<!-- source: internal/core/bgp/ribevents/replay.go -- readDecidedPage -->
<!-- test: internal/component/bgp/plugins/rr/replay_quiet_test.go TestReplayDuringAPolicyChange -->
<!-- source: internal/component/bgp/plugins/rr/source_policy.go -- settleSource -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- sourceInvalidation.apply -->
<!-- source: internal/component/bgp/reactor/source_policy_window.go -- openSourcePolicyWindow -->
<!-- source: internal/component/bgp/reactor/relay_original_source.go -- originalRelayFactsInInstance -->

<!-- source: internal/component/bgp/plugins/rib/source_policy.go -- handleSourcePolicy, applySourcePolicy, abortSourcePolicy -->
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- DenySourcePolicyThrough, RestoreSourcePolicyDenial, SourcePolicyEligible -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/source_policy.go -- handleSourcePolicy -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- routeEligible, validationRouteKey -->
<!-- source: internal/core/bgp/sourcepolicy/ledger.go -- Owner.Admit, Owner.Reprepare, Ledger.Record -->
<!-- source: internal/component/bgp/plugins/rib/source_policy.go -- restoreSentLocked, reelectSourcePolicy, dropSourcePolicyLocked -->
<!-- test: internal/component/bgp/plugins/rib/rib_pass_publish_order_test.go TestSourcePolicyPublishesEachRouteAsItIsElected -->
<!-- source: internal/component/bgp/plugins/rs/server.go -- routeServerRegistration -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- requireSentOwner, drainValidation, settleDownstream -->
<!-- source: internal/component/plugin/server/source_policy.go -- orderSourcePolicyOwners -->
<!-- source: internal/component/bgp/plugins/rs/source_policy.go -- handleSourcePolicy, settleSource -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- routeReflectorRegistration -->

### Adj-RIB-Out native inventory

The RIB plugin keeps one sent inventory for every registered NLRI splitter.
`ribOutKey` uses an allocation-free `netip.Prefix` for plain CIDR families;
other families use the registered semantic key and retain the exact advertised
NLRI separately in `ribOutEntry.NativeNLRI`. ADD-PATH presence is retained even
when its identifier is zero. Withdrawals use the same family identity operation,
including withdrawal-specific framing. Each destination entry owns its
`SourcePeer`; there is no second source inventory. Removing one destination
cannot erase another's origin. `SourceMessageID` records the received revision;
the sent ADD-PATH identifier is not an ingress identifier. The existing sent
receipt also retains explicit local origin or the stable source-Peer incarnation
and received ADD-PATH presence/identifier. Address equality or an absent source
field is not proof of origin. The final writer keeps no forwarded attributes
after a physical call, only a digest of them that tells it a later write of the
same received UPDATE repeats what the peer holds. Such a repeat sends no event,
and the row here stays right because neither its body nor its source changed. Ordinary positive replay and lifecycle feedback remain
observational: they do not write ownership or attributes, and a new
advertisement replaces them. Two writer-owned replay transition notices
(`policy-withdrawn` and `policy-restored`, carrying `ReplayPriorReceipt`)
mutate the inventory when corroborated against the RIB's transaction stage and
expected predecessor: a joined `S -> W` removes precisely the matching SENT
receipt `S`, and a joined `W -> S2` installs the owner and effective bytes
already staged at the RIB, matching path, revision, destination/session, and
transaction `T`. The native session settlement register answers a lost reply
via `status(T)` without storing or replaying route bytes; buffered SENT is not
a successful flush, and a failed flush invalidates that Session.

For a policy-withdrawn route whose source remains independently live and
eligible (not a consumed one-shot operation), the RIB transfers its proven
source revision, original pre-policy export input, authenticated W denial
certificate, and signed output cut into a bounded pending desired store
(`replayPendingStore`), indexed by destination session and by source. A pending
W entry holds no SENT blob and is excluded from actual SENT projections, `show`
output, route counts, held maintenance, and abort snapshots. It lives only
until restoration (`W -> S2`), source withdrawal or replacement (including a
remove/re-add with identical bytes), GR expiry, purge, or destination session
retirement; any of those cancels an in-flight `T`, joins any concurrent commit
(retiring a winning `S2` by exact owner), drops matching pending entries, and
releases all pool references back to baseline. An entry holds no certificate when
the withdrawal was written by a replay without a transaction, such as the plain
commands of `clear bgp rib out`. Only a fresh offer (`renew`) can restore it.
Physical GR cleanup retains its captured owner, destination session, and original
sent receipt for its held withdrawals.
<!-- source: internal/component/bgp/plugins/rib/rib_replay_pending.go -- pendingDesiredEntry, replayPendingStore, storePendingDesiredLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_tx.go -- replayInFlightStage, handleReplayTransitionSentLocked, cancelAndJoinRetiredStages -->

The sent callback borrows the writer's typed `wireu.SentOrigin` view. The event
producer copies its scalar source/local fields into the existing `RawMessage`
and retains the event-owned path sidecar; it never keeps the borrowed view.
External serializers project those fields only when needed. Ordinary internal
forwarding creates no ownership metadata map and formats no incarnation string.

This sent inventory is an asynchronous projection, not the ordinary writer's
admission authority. The final writer extends the existing per-peer `adjOut`
with source/path ownership and binds it to one destination Session. It sees
buffered writes in order without a RIB RPC. Source-bound withdrawals must match
that live owner; automatic cleanup carries the captured owner and advertisement
revision before deleting a projection entry. Sent-route refresh preserves
ownership instead of becoming unrestricted local origination. Cold source-DOWN
recovery uses the applied-delivery receipts and the per-key owed records below.
Sent events record successful buffered acceptance, not successful flush or TCP
delivery. The writer's pending frontier and AIGP receipts commit on flush, and a
failure invalidates that Session. Neither this projection nor its old callback
alone grants admission on a new session.
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjRIBOut, adjOutPath -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeRawUpdateBody -->

Peer-up history uses the new Session's captured initial-sync receipt rather than
bypassing ordinary ownership on an empty table. It can populate only empty slots
in that phase and cannot displace newer live output. Forwarded history requires
the same source incarnation and exact retained received path/message revision.
Each forwarded replay group also carries `initial-source-message`: the received
message ID of the source route it restates (the ribOut entry's
`SourceMessageID`). The update parser refuses a forwarded initial replay without
it, or with a zero or non-decimal value, and refuses it on a local one; the
reactor refuses a forwarded initial replay whose batch names message zero. The
Adj-RIB-Out entry the replay installs records that revision, so a later
recovery election of the same received route recognizes the route the
destination already holds and writes nothing.
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- replayGroupsContext -->
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- initialReplayFromMeta -->
Changed or removed source history is ineligible; replay does not elect or
reconstruct a newer route. The RIB joins the existing initial-update fence so
restoration precedes queued live changes and lifecycle cleanup. Both local and
forwarded history retain their logical old sent revision, while the new wire
message has its own unique ID. This does not depend on the optional Adj-RIB-In
plugin. See [replay cursor](../bgp/replay-cursor.md).
An up with reason `attached` tells a process of a session already up: a reload
attached the process, or the process was started again. It carries no initial
token, because the session's initial routing update already went out. Every plugin that acts toward the peer on up records
the peer up and skips that action on it: `bgp-adj-rib-in`, `bgp-rr`, `bgp-rs`
and `bgp-rib` start no replay and report no ready, `bgp-watchdog` resends no
announced route, and `redistribute-orchestrator` fires no redistribute replay.
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- handleUpWithoutReplay -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- handleStructuredState -->
<!-- source: internal/component/bgp/plugins/watchdog/server.go -- handlePeerUp -->
<!-- source: internal/plugins/redistribute/replay.go -- onStateUp -->
The initial token remains valid while the peer-up replay fence is held, even
after Ze's own EOR. Completion carries the same captured token to the actual
readiness owner, including when no replay group was emitted; old work cannot
release a replacement Session's queued live changes.

Every sent attribute and native NLRI stays in the held sent view: the immutable
`pool.RibOut` blob of `AttrHandle`, read through `Route.RawAttrs` and the
existing `update hex` command for display, lifecycle maintenance and the
opted-only stale pass. Native NLRIs are replayed from their stored bytes, not
converted into CIDR prefixes. The sent-route view exposes opaque bytes as
`raw-nlri` with `add-path` when present; its prefix column is the hex
representation rather than an invalid IP prefix.

Each entry also carries the original export input as a second projection: what
export policy read before it ran, so a full policy judgment runs once over it
rather than over the sent bytes. The sent event delivers it on both transports
(`RawMessage.PrePolicy`, and the `raw.pre-policy-*` members of `format=full`,
[JSON format](../api/json-format.md)), and `newSentInput` stores it once per
event, before `peerMu`, for every entry the event stores:

| Field | Holds |
|-------|-------|
| `InputKind` | Where the input attributes, MP excluded, live. `SharesSent`: they equal the sent ones, and `AttrHandle` serves both views with no second reference. `Distinct`: `InputHandle` holds them, one `pool.RibOut` reference per entry. `Empty`: the input block was empty, no handle. `Unrecorded` (zero): no input was recorded, and a refresh MUST refuse the route rather than judge its sent bytes again |
| `InputRail`, `InputASN4` | The producing rail (`announce` or `forward`) and the ASN width the input is encoded in |
| `InputMPNextHop` | The input MP_REACH_NLRI's AFI, SAFI, length and next-hop octets, kept only on entries of that family; empty for a legacy section |
| `InputMeta` | The registered `policyview` metadata of the route, nil when it has none, so an ordinary forward allocates no map. One snapshot is shared by the event's entries and never written |

A JSON sent event whose `raw.attributes` is absent marks a shared input
`Empty`, because the attributes rebuilt for display are not the sent block.
`ribOutEntry.release` drops both handles, so replacement, withdrawal and purge
return the input reference with the sent one. A community the RIB attaches to
a retained route (LLGR_STALE at LLGR entry, `attachSentCommunity`) is a fact of
the route, so it goes on both views: the sent view takes a new blob
(`replaceSentHandle`), a `SharesSent` input follows it there, a `Distinct`
input takes its own new blob (`replaceInputHandle`), and an `Empty` input
becomes a `Distinct` one holding the COMMUNITIES attribute alone. Both blobs
are interned before either view moves, so a refused attachment leaves the
entry as it was. Only LLGR_STALE raises the stale level of the route and its
sent copy ("Stale Route Tracking (Graceful Restart)" below); any other
community goes on both and leaves the level alone.
Both attach-community commands still decorate every other
copy, then answer an operator error that counts the received routes and sent
copies left without the community, for the source and family. Its fix is the
purge of that source and family, because a second attachment refuses the same
copy again and the purge withdraws a copy from its stored key alone. An
`Unrecorded` input stays unrecorded. A replay that judges
export policy over the input again (a resend toward a destination whose export
list has no `readvertise` member, or a whole-chain pass) therefore restates
the route with the community, as the opted-only stale pass does from the sent
view (RFC 9494 Section 4.3: "The LLGR_STALE community MUST NOT be removed when
the route is further advertised.").
`ribOutEntry.prePolicyAttributes` answers the input attributes and refuses an
unrecorded input.
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- attachSentCommunity, blockWithCommunity -->
<!-- source: internal/component/bgp/plugins/rib/rib_sent_input.go -- ribOutEntry.replaceSentHandle, ribOutEntry.replaceInputHandle, ribOutEntry.inputWithCommunity -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands_community.go -- attachCommunityCommand, communityAttachIncomplete -->
<!-- test: internal/component/bgp/plugins/rib/llgr_sent_input_test.go TestAttachSentCommunityDecoratesExportInput, TestAttachSentCommunityInventsNoExportInput -->
<!-- test: internal/component/bgp/plugins/rib/llgr_attach_community_refused_test.go TestAttachCommunityReportsUndecoratedSentCopy, TestSourceAttachCommunityReportsUndecoratedSentCopy -->
<!-- test: internal/component/bgp/reactor/llgr_down_writer_test.go TestLLGRActualDownKeepsWriterOwner -->

An input the RIB cannot store is recorded as `Unrecorded` and logged at WARN
under `doctor-bgp-selected-output`, with the peer reset as its fix: the sent
event's pre-policy members do not decode (`Event.PrePolicyErr`, logged by
`handleSent`), or the attribute pool cannot intern the block. A policy
metadata value whose kind is not the one its key registers is dropped from the
input and logged the same way. An `Unrecorded` input, or a recorded input the
pool can no longer read back, leaves its route out of the replay, under the
same code. An input the engine cannot record (the sent UPDATE or the forwarded
received UPDATE does not parse), and a recorded two-octet input a replay cannot
widen, are logged and raised on the report bus by the reactor under
`doctor-bgp-export-input-unusable`.
<!-- source: internal/component/bgp/plugins/rib/rib_sent_input.go -- newSentInput, policyMetadataSnapshot -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- RIBManager.handleSent -->
<!-- source: internal/component/bgp/reactor/register_doctor_codes_prepolicy.go -- codeDoctorBGPExportInputUnusable, raiseExportInputUnusable -->
<!-- source: internal/component/bgp/reactor/sent_prepolicy.go -- reportSentInputUnrecorded -->
<!-- source: internal/component/bgp/reactor/announce_as_width.go -- twoOctetBaseTruth -->

An input the `forward` rail recorded belongs to a received route, and its
replay is relayed by the engine under the source session of that route. The
replay request therefore names the received revision the entry already holds
(`SourcePeer`, `SourceOwner`, `SourceConnectionID`, `SourceMessageID`, and
`SourcePath` when `SourceAddPath` is set). An entry with a `forward` input that
lacks the peer, the owner, the connection or the message is left out of every
replay and logged under `doctor-bgp-selected-output`, because the engine could
verify no source for it. The entry stores no source receipt: the engine finds
the source session from the owner and the connection
([process protocol](../api/process-protocol.md), "Update-route command and
admission results").
<!-- source: internal/component/bgp/plugins/rib/rib_replay_input.go -- ribOutEntry.stampReplayInput, ribOutEntry.replaySource, replayRequestMeta -->
<!-- test: internal/component/bgp/plugins/rib/rib_replay_source_test.go TestForwardReplayNamesReceivedSource, TestForwardReplayWithoutSourceIsWithheld -->
<!-- source: internal/component/bgp/plugins/rib/rib_sent_input.go -- newSentInput, ribOutEntry.prePolicyAttributes, ribOutEntry.replaceSentHandle -->
<!-- source: internal/component/bgp/plugins/rib/ribout_entry.go -- ribOutEntry -->
<!-- source: internal/component/bgp/wireu/sent_input.go -- NewPrePolicyInput -->


GR/LLGR EOR purge, expiry and NO_LLGR deletion select and remove received paths
under the same `PeerRIB` storage lock used by received inserts. `peerMu` alone
does not exclude those inserts. A callback records only successfully removed
owners while that storage lock is held; it does not dispatch or reacquire the
storage lock. Sent cleanup matches only those owners: semantic identity, and
received ADD-PATH presence and identifier. The identifier cannot be discarded: one
UPDATE can announce several paths for the same prefix, and one can refresh before
another is purged. Which revision of such a path a sent copy holds decides the rest
(`removedReceivedPaths.ended`):

| The sent copy holds | Cleanup |
|---------------------|---------|
| The removed revision | Withdraws it |
| An older revision, from the same connection or an earlier one of that peer | Withdraws it. The source replaced that revision, and its session ended before the destination was sent the change |
| A newer revision | Leaves it, whichever connection received it |
| No recorded message | Withdraws it when the removed route has none either, and leaves it otherwise |
| No recorded connection, for the `source` commands | Leaves it |

Message IDs grow in receipt order over all sessions, so they order the revisions of
two connections. The withdrawal carries the receipt of the copy as it was sent. The
final writer refuses it when the destination was sent something else since. Pending
desired entries and replay transactions need no such order: the arrival of the newer
revision already ended them.
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- removedReceivedPaths.ended -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_mutation.go -- matchesSentThrough, withdrawPhysicalRemovedSentLocked -->
<!-- test: internal/component/bgp/plugins/rib/rib_source_auxiliary_test.go TestRemovedPathTakesOlderSentCopy -->

The temporary index dies with the operation; it is not a second lifecycle store.
Labeled received CIDR keys and sent native keys are normalized for comparison.

A fresh received route can precede both RS forwarding and the asynchronous sent
projection. An old sent generation missing from the current received table is
therefore not itself a withdrawal instruction. Cleanup leaves that projection
alone unless the operation actually removed its received owner. Community
attachment changes only exact matching stale paths and emits no withdrawals.
Family pruning leaves kept families alone, while explicit release removes the
source's whole sent inventory. Community changes intern an immutable replacement
before releasing the old reference. Removal encodes withdrawals and captures the
actual sent receipt before releasing entries, then dispatches after unlocking.
The unchanged final writer receipt check refuses obsolete cleanup after a newer
advertisement. Lifecycle feedback cannot delete that newer ownership.

GR supplies the explicit `on-down` argument with its initial retention allowlist.
That handoff leaves nonretained sent entries in place until the forwarding owner
(RS) reconciles them: ownership is needed to fence withdrawal or replacement.
Without `on-down`, the public command reconciles and withdraws removed families
itself, because an established source has no pending forwarding DOWN owner.
Retained families remain in this inventory; later NO_LLGR removal, EOR purge,
expiry and release encode their source-specific withdrawals here.

<!-- source: internal/component/bgp/plugins/rib/ribout_entry.go -- ribOutRouteKey, reconstructRoute -->
<!-- source: internal/component/bgp/plugins/rib/rib_structured.go -- storeSentEntries, removeSentNLRIs -->
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- withdrawRemovedSentLocked, pruneSentSourceLocked, attachSentSourceCommunityLocked, dispatchSentLifecycle -->
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- RemoveFamilyMatching -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- formatCursorCommands -->

### Stop-drain replay and undrained attributes

During graceful stop-drain (RFC 8326), the BGP egress rewrite `f(U, scope)` may
add `GRACEFUL_SHUTDOWN` (`65535:0`) and/or set `LOCAL_PREF` to `0` on the wire
UPDATE while keeping the route's undrained egress attribute block `U` intact for
later undrain or re-evaluation. When the wire attributes differ from `U`, the
sent event carries `U` alongside the drained wire UPDATE:
`RawMessage.UndrainedAttrs` on the in-process structured path and
`raw.undrained-attributes` (hex-encoded with `MP_REACH_NLRI`/`MP_UNREACH_NLRI`
excluded, matching `raw.attributes`) on the JSON path. `handleSentStructured`
and `handleSent` intern `UndrainedAttrs` into `ribOut` (`AttrHandle`) whenever
present, falling back to the wire attributes when absent. The wire UPDATE body
stays untouched so BMP and MRT record the drained bytes actually transmitted.

To sweep held `ribOut` routes across all up peers on a drain scope transition,
`bgp-rib` registers the hidden internal command
`request bgp rib drain-replay generation <G> epoch <N> [cut <M>]` (hidden by
`ze:hidden` on its node in the `bgp-rib` command module, `ze-rib-cmd.yang`, no
YANG RPC):

- Acquires `peerMu.Lock()` (write lock) to check and update the monotonic
  snapshot epoch `(generation, counter)` on `RIBManager` and snapshot every up
  peer's `ribOut` groups atomically.
- Refuses any request whose `(generation, counter)` is strictly older than the
  last accepted snapshot epoch (returning an error naming the command, the
  request epoch, and the stored epoch); accepts equal or newer epochs.
- When `cut > 0`, skips `ribOut` entries whose `MsgID > cut` so routes written
  under the new epoch are not replayed twice.
- Includes every held `ribOut` entry regardless of RPKI validation eligibility
  or `ConfigStatic` origin, because the sweep drains routes already advertised
  on the wire rather than re-electing candidates.
- Dispatches each peer's grouped batches over the cursor transport with
  `meta["replay"] = "drain"` beside `sent-owner-message` (and `stale` when
  non-zero), carrying no BoRR/EoRR markers, no `pre-policy-*` metadata, and no
  extra provenance fields (the reactor reads provenance from the live `adjOut`
  owner matched by `sent-owner-message`), and returns the `{resent, refused,
  peers}` summary map.
- A group longer than 4000 bytes is several commands. When the engine holds a
  route of one command back (`failure-cause` 4 or 5), the later commands of the
  group still go, and no doctor issue is raised. The drain does not offer that
  route again: the election that owes it, the newer write that overtook it, or
  the replacement of a route whose source ended passes the same session writer,
  which adds what the drain scope asks for. A group with such a route counts in
  neither `resent` nor `refused`, although its other routes may have left.
<!-- source: internal/component/bgp/drainverdict/verdict.go -- Epoch, Scope, Judge -->
<!-- source: internal/component/bgp/drainverdict/rewrite.go -- Growth, Rewrite, RewriteAttrs, WithholdReplay -->
<!-- source: internal/component/bgp/plugins/rib/rib_drain.go -- drainReplayCommand, drainReplayWalk, collectGroupedRibOutRoutesForDrainLocked, drainReplayRequestMeta, offerGroupCommands, updateHeldRoute -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- RIBManager.handleSent, commandDecls -->
<!-- source: internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang -- drain-replay -->
<!-- source: internal/component/bgp/plugins/rib/rib_structured.go -- RIBManager.handleSentStructured -->
<!-- test: internal/component/bgp/plugins/rib/rib_drain_test.go -- TestRIBDrainReplayCommand, TestRIBDrainWalkIncludesIneligible, TestRIBOutInternsUndrainedAttrs, TestRIBDrainGoesOnPastHeldBackRoute, TestRIBDrainRefusalAfterHeldBackRoute -->

### Committed export-policy local Adj-RIB-Out reconciliation

To reconcile non-selected, non-config-static locally originated Adj-RIB-Out
entries after a committed export-policy reload without duplicating ordinary
selected output or configured static routes, `bgp-rib` registers the hidden
internal command `request bgp rib reconcile-export-local <destination>
<peer-owner> <session-id>` (`ribevents.ReconcileExportLocalCommand`, hidden by
`ze:hidden` on its node in `ze-rib-cmd.yang`, declared with `Shape: shapeMap`
in `commandDecls()`, no YANG RPC):

- Snapshots `selectedDispatch` ownership outside `peerMu` (preserving the
  `d.mu` / `peerMu` non-nesting order) and checks peer liveness and session
  match under `peerMu.RLock()`.
- Collects only `ribOut` entries for `<peer-owner>` where `LocalOrigin` is
  true, `ConfigStatic` is false, `DestinationSession == <session-id>` (when
  `<session-id>` is nonzero), and the entry's `advertiseKey` is not owned by
  `selectedDispatch`.
- Fails closed on entries with `ribOutInputUnrecorded` (or unreadable pooled
  export input) via `stampReplayInput` under `doctor-bgp-selected-output`,
  never falling back to post-policy sent `AttrHandle` bytes.
- Dispatches each recorded group over the cross-boundary `update-route` path
  bound to `(owner, session-id)` carrying `replayRequestMeta`
  (`SentOwnerMessageMeta`, `replay: true`, `pre-policy-*`) plus
  `bgptypes.ReconcileMeta` (`reconcile: true`), and returns
  `{"replayed": N, "refused": R, "skipped_unrecorded": M}`.
- Goes on with the next command of a group when the engine holds a route of one
  command back, as the drain does. The election or the newer write that settles
  the route applies the export policy itself. A group with such a route counts in
  neither `replayed` nor `refused`, and raises no doctor issue.
<!-- source: internal/core/bgp/ribevents/replay.go -- ReconcileExportLocalCommand -->
<!-- source: internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang -- reconcile-export-local -->
<!-- source: internal/component/bgp/types/types.go -- ReconcileMeta, NLRIBatch -->
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- DispatchNLRIGroups, reconcileFromMeta -->
<!-- source: internal/component/bgp/plugins/rib/rib_reconcile_local.go -- reconcileExportLocalCommand, collectReconcileExportLocalLocked, resendReconcileLocalGroups -->
<!-- test: internal/component/bgp/plugins/rib/rib_reconcile_local_test.go -- TestReconcileExportLocalReplaysOnlyNonSelectedLocal, TestReconcileExportLocalGoesOnPastHeldBackRoute -->
<!-- test: internal/component/bgp/plugins/cmd/update/update_text_test.go -- TestUpdateTextReconcileMeta -->

### Condition-flip direct-row refeed and settled selected family refresh

`ribOutEntry` stores two plain boolean scalars beside `ConfigStatic` and
`LocalOrigin` (separate from display `NextHop`, so `show rib bgp | advertised` stays
unchanged): `NextHopSelf` (send-scoped next-hop-self origination intent) and
`Selected` (true when the final writer's installed path record carries selected
output authority). On DirectBridge, `handleSentStructured` reads `ConfigStatic`,
`NextHopSelf`, and `Selected` directly from `*types.RawMessage` and never from
`se.Meta` so policy metadata cannot spoof them; on the JSON transport,
`handleSent` reads the additive `route-meta` keys `config-static`,
`next-hop-self`, and `selected`.

- **Direct-row predicate in the Configured phase:** `ribOutEntry.configuredForSession`
  matches `(ConfigStatic || !Selected) && LocalOrigin && DestinationSession == session`,
  so a selected refresh's Configured phase (`replayConfiguredSent`) replays
  direct rows alongside config-static rows (including an ADD-PATH direct path
  beside a selected path of the same prefix). `pendingDesiredEntry` and
  `replayInFlightStage` carry `selected` and `nextHopSelf`, and
  `collectConfiguredPendingLocked`, `configuredPendingFamiliesLocked`, and
  `replayConfiguredSent` use `configuredRefreshEligible()` (`(configStatic || !selected) && localOrigin`)
  while keeping `replayTransitionRequest.configuredKey` strictly
  `ConfigStatic && LocalOrigin` so direct rows never invoke static/default
  recipe renewal.
- **Transactional overtaken-receipt retry:** when `executeReplayTransition`
  receives `ReplayPhaseCancelled` for a held row (`req.held != nil`), it still
  calls `sendReplayAck` (propagating any ACK error first) and returns
  `errReplayReceiptOvertaken` instead of `nil`. `replayConfiguredSent` keeps
  the key at the head of `state.pending` so the destination worker retries
  after `selectedDispatchRetry` and re-reads the current SENT or pending row.
- **Hidden `request bgp rib refeed-local`:** hidden by `ze:hidden` on its node
  in `ze-rib-cmd.yang`, declared with `Shape: shapeMap`
  (`ribevents.RefeedLocalCommand`), taking
  `<peer> owner <peer-owner> session <destination-session> family <afi/safi>`.
  It validates the live tuple through `currentRefreshSession(..., true)` (for
  both ordinary and non-ordinary destinations), selects direct rows
  (`LocalOrigin && !ConfigStatic && !Selected`) for the captured session and
  family, maps `NextHopSelf` to `route.NextHop = "self"` (so
  `bgp.FormatAnnounceCommand` emits `nhop set self` on `update hex`; explicit
  global otherwise), and rebuilds each row via one bound Expected write that
  carries `sent-owner-message` and no `replay` marker, with no BoRR, EoRR, or
  EoR markers. When the engine leaves a row alone (`failure-cause` 4 or 5), the
  command goes on with the next row, and `rebuilt` does not count that one: the
  election that owes the key, or the newer write that overtook the row, sends the
  current next hop. A write from before the change would carry the old one. So the
  reactor waits, before it sends the command, until `bgp-rib` applied the sent
  event of every earlier write. Any other failure answers an operator error.
  When `bgp-rib` failed an event since it started, the reactor sends the command
  all the same. Toward a client of `bgp-rs` or `bgp-rr` the pass then goes on with
  the learned routes, and ends with a warning that asks for a restart of `bgp-rib`,
  because a direct row whose sent event was lost can keep the old next hop. Toward
  an ordinary destination the pass stops there, with the warning.
- **Hidden `request bgp rib refresh-selected`:** hidden by `ze:hidden` on its
  node in `ze-rib-cmd.yang`, declared with `Shape: shapeMap`
  (`ribevents.RefreshSelectedCommand`), taking the same
  `<peer> owner <peer-owner> session <destination-session> family <afi/safi>`
  grammar. It checks `r.selectedDispatch != nil` and `currentRefreshSession(..., true)`,
  calls `selectedDispatch.requestRefresh`, and answers only after
  `barrierDestinations` settles that destination (surfacing a fatal dispatcher
  error with `ze request plugin restart <configured-name>`).
  With prefixes it answers without waiting for a postponed refresh (`barrierKeys`).
<!-- source: internal/core/bgp/ribevents/replay.go -- RefeedLocalCommand, RefreshSelectedCommand -->
<!-- source: internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang -- refeed-local, refresh-selected -->
<!-- source: internal/component/bgp/plugins/rib/ribout_entry.go -- ribOutEntry -->
<!-- source: internal/component/bgp/plugins/rib/rib_structured.go -- handleSentStructured -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- handleSent, commandDecls -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- parseBoundFamilyCommand, refeedLocalCommand, refreshSelectedCommand, refreshSelected -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- collectDirectRefeedRowsLocked, refeedLocal, refeedLocalRow -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_tx.go -- errReplayReceiptOvertaken, executeReplayTransition, replayInFlightStage -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_pending.go -- pendingDesiredEntry, configuredRefreshEligible, collectConfiguredPendingLocked, collectWithdrawnRoutesLocked, configuredPendingFamiliesLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go -- configuredForSession, replayConfiguredSent -->
<!-- source: internal/component/bgp/format.go -- FormatAnnounceCommand -->
<!-- source: internal/component/bgp/reactor/reactor_readvertise.go -- runRefeedLocalIfAvailable -->
<!-- test: internal/component/bgp/plugins/rib/rib_refeed_local_test.go -- TestRIBRefeedLocalNextHopSelfAndExplicit -->
<!-- test: internal/component/bgp/plugins/rib/rib_refeed_held_back_test.go -- TestRefeedLocalGoesOnPastHeldBackRow -->
<!-- test: internal/component/bgp/reactor/reactor_readvertise_refeed_test.go -- TestRefeedLocalKnowsEveryEarlierWrite, TestReadvertiseGoesOnAfterFailedEventOfRIB -->
<!-- test: internal/component/bgp/plugins/rib/rib_route_left_alone_test.go TestRefeedLocalPassesOverRouteLeftAlone -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_selected_test.go -- TestRIBRefreshSelectedCommand -->

### Source-DOWN replacement and sent ordering

RS drains the departed source's workers and submits its existing native/text
withdrawal batches with the source address alone. RR submits its peer-down
withdrawal batches the same way. Each plugin sends its departures on a fixed
set of long-lived departure workers (`departureWorkers`, 8), taking sources in
the order they went down. The engine answers a departure command when every owed
key is decided, or with a warning when a client cannot take its withdrawals yet:
at once for a client behind its replay fence, and after 5 seconds, or half of the
time that the request has left, for one that reads slowly
([a departure and a client that cannot take it yet](#reflector-optional-replay-reads-and-current-replay-obligations)).
So one source's full table, or many slow clients, hold a worker for a while; the other
workers keep that from holding every other source's departure behind it. One
source's departures never run concurrently: a source that goes down again
waits for its running departure. The event handler only queues a departure,
merging it into one of the same source still waiting, so it never blocks event
delivery. RR forwards an UPDATE on the event delivery goroutine or in the lane
of its source, and its departure worker waits for the earlier forwards of that source.
Both apply the same retention filter first: a
family `bgp-gr` still retains for the source (GR or LLGR) is left out of the
batches, because the RIB owns those routes and their eventual purge. No received-message cut
travels with them. Each departure names instead the session whose end it
answers: the `session-generation` of the down (`docs/architecture/api/json-format.md`,
"State Events") travels as `recovery-generation` meta beside `recovery-source`,
a decimal string, and `bgptypes.NLRIBatch.RecoveryGeneration` carries it into
the reactor. The engine refuses a departure with `recovery-source` and no
`recovery-generation`, or with an unparsable or zero one, rather than reading
it as any session. A departure still waiting when the same source goes down
again merges with the newer one, and each route keeps the generation of the
down that queued it last, so the merged command groups routes by generation
and sends each group under its own bound. The reactor's writer owes a key only
where the departed source owns it through a session that is no longer current
and that is the named session or an older one (the departure bound), so
neither a reconnected session's newer route nor one a newer session wrote and
then lost under graceful restart is taken for the old one: RFC 4724 Section 4.2
says the speaker MUST retain the routes of a peer that restarts. The bounds
compare generations by source address, across `Peer` objects, so every
generation comes from one process-wide clock (`forwardGenerationClock`,
`Peer.advanceForwardGeneration`): a `Peer` rebuilt for the same address, after
a config remove and re-add or when a dynamic peer is created again, starts
above every session its predecessor ended, and a departure the old `Peer`
queued neither owes nor keeps excluded a route the new one wrote. The
reactor asks the RIB about one destination at a time, and each requested key
carries its own excluded-source set: a departure puts the departed source in
it, and an empty set excludes nobody, so the withdrawing source's other
received paths stay electable. An exclusion is bounded too
(`adjOutExclusion`): a source that announced the key again after the
departure owed it is lifted from the set when that announcing session is
still current, or newer than the bound, so a source that re-announced the key
and then restarted under graceful restart stays electable and its retained
route is not skipped (`adjOutOwed.electableExcluded`). There is no mode field; the two triggers differ
only in data. The RIB skips every candidate of an excluded source, the
destination's own candidates and those of a down peer whose routes are not
retained, without deleting any received state from a possibly reconnected
session. Election needs no sent entry for the key.

A down peer whose routes graceful restart retains takes part
(`recoveryEligibleLocked`, `retainedPeers`). `compareBeforeMED` ranks its routes
with the others. In the Restart Time they rank by their attributes alone,
because RFC 4724 Section 4.2 forbids telling stale routes apart. Once they are
long-lived stale (stale level 2 and above) they rank after every other route
(RFC 9494 Section 4.4).
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoveryEligibleLocked -->
<!-- test: internal/component/bgp/plugins/rib/rfc4724_election_retained_test.go -- TestRFC4724ElectionRanksRetainedRoute -->

This is a forwarded-wire replacement query over received state, not an offer
to install a route in Ze's forwarding Loc-RIB. Its private gather admission
therefore does not require the next hop to resolve through that local table.
Import policy, receive validation, self-next-hop rejection and the destination,
excluded-source and down-peer checks still apply. The ordinary forwarding
gathers retain prospective next-hop feasibility. The published callback and
hidden command parser enter the same recovery handler and select this same
private purpose; no public role or mode field changes that contract.
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- candidateAdmission, gatherPrefixCandidatesForLocked, gatherKeyCandidatesForLocked -->
<!-- test: internal/component/bgp/plugins/rib/rib_recovery_admission_test.go -- TestRecoveryAdmissionKeepsWireCandidates, TestRecoveryAdmissionPreservesCandidateGuards -->

For non-CIDR recovery, candidate lookup derives the receive-storage key from the
validated requested NLRI after removing ADD-PATH framing. It does not reuse the
sent-table identity: FlowSpec receive keys retain a canonical native length field,
while the sent identity omits it. Both short and extended encodings therefore
find the same retained candidates and use the existing election.

The answer holds exactly one outcome per requested key, in request order, and
the reactor refuses an answer that misses a key (`ribevents.CheckRecoveryAnswer`)
rather than reading the gap as "no survivor". The outcome is WITHDRAW when no
candidate remains, otherwise SURVIVORS: every remaining candidate in election
order, meaning `SelectBest` over the remainder, then over the rest, because the
decision comparator is not transitive under MED and cannot sort. Each survivor
carries its own NLRI, attributes, next hop, received message ID, received path
identifier and received ADD-PATH flag. A non-ADD-PATH key's outcome leaves
`Sent` empty: the writer's owed record already names the one advertisement the
decision replaces or withdraws, and the reactor writes the first survivor in
its place, or withdraws it on WITHDRAW.
ADD-PATH destinations run no election: the outcome is WITHDRAW and `Sent` lists
every identifier the failed source owns at the destination for the prefix,
including zero, and including one its reconnected session advertised, because
the RIB holds no session generation. The writer withdraws only an identifier
whose owner is no longer current: the session that wrote it has ended, or a
reload has since unbound processes from that still-running session
(`Peer.forwardRevocation`). The reconnected session's path stays, and so does
an identifier written by a session newer than the record's departure bound
that has since ended too: graceful restart retains it, and only that
session's own departure withdraws it (`adjOutWrite.recoverySpares`).

The request's `Limit` changes that answer. It is the destination's PATHS-LIMIT
bound for the family, and zero means unbounded. A nonzero `Limit` on an
ADD-PATH destination asks for the limited election that best-path admission
under a peer's PATHS-LIMIT needs: the RIB runs the same election over every
eligible candidate of the key, the several paths of one ADD-PATH source
included, and answers at most `Limit` survivors in election order, or WITHDRAW
when no candidate remains. `Sent` stays empty, because the caller's own
admission state names what the destination holds. The election stops after
`Limit` winners rather than ranking the whole set, and
`ribevents.CheckRecoveryAnswer` refuses an answer with more survivors than the
bound. On a destination without ADD-PATH a nonzero `Limit` only bounds the
survivor list.

The external command is
`request bgp rib recovery <destination> <destination-owner> <family> <add-path> <sent-add-path> [limit <paths>] <key>...`,
one argument per key in `ribevents.FormatRecoveryKey`'s form,
`<nlri-hex>=<excluded>,<excluded>`. The `limit` pair is written only for a
nonzero `Limit`, and a stated limit is 1 to 65535: `limit 0` is refused, never
read as unbounded. `ribevents.AppendRecoveryArgs` writes the form for the
reactor and `ribevents.ParseRecoveryArgs` reads it for the RIB, so both sides
share one declaration. This remains the cold lookup's retained
sent projection; final writer admission still requires its live owner receipt.
bgp-rr reaches this path with one departure command per family and command
form, carrying `recovery-source` and `recovery-generation` meta and naming each route with its own `del`
keyword, at most `withdrawalBatchSize` (1000) routes a command.
<!-- source: internal/core/bgp/ribevents/recovery.go -- RecoveryRequest, RecoveryOutcome, CheckRecoveryAnswer, FormatRecoveryKey, AppendRecoveryArgs, ParseRecoveryArgs -->
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoverySurvivorsLocked, recoverySentAddPathLocked -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- queueRecoveryOutcome, departedOwner, adjOutOwnerSessionCurrent -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- handleStateDown, enqueueDeparture, sendPeerDown, recoverRouteSel, nlriDelCmd, withdrawalBatchSize -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- handleStateDown, enqueueDeparture -->
<!-- source: internal/core/syncutil/coalescer.go -- Coalescer -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- adjOutWrite.allow, recoverySpares -->
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjOutExclusion, electableExcluded, announcerLifts, spares -->
<!-- source: internal/component/bgp/reactor/peer.go -- forwardGenerationClock, forwardGenerationCut, advanceForwardGeneration -->
<!-- source: internal/component/bgp/plugins/cmd/update/recovery.go -- recoveryFromMeta -->

A lifecycle purge can remove the chosen survivor between the lookup and the
write: B's retained stale path is elected for C, then B's End-of-RIB purges it.
The purge emits a removal only where B already owns the sent entry, and at C it
does not yet, so nothing would ever remove B's purged route from C. The sent
event of a recovery write therefore carries the `recovery-write` meta key
(`bgptypes.RecoveryWriteMeta`), and each of the three sent-store sites
(`handleSentStructured`, `handleSent`'s raw NLRI loop and its `FamilyOps` add)
checks the projected entry of such an event against the source's received
inventory. When the source holds neither the candidate's received path nor a
newer revision of it, the projection deletes the entry in the same `peerMu`
section and queues the removal the purge would have emitted. A recovery
write is checked unconditionally: its candidate came out of bgp-rib's own
lookup, so its path was applied before the write and its absence can only
mean removal. An entry without its candidate's provenance (source, owner,
received message) is stored as before and logged.

The long-lived period of the survivor's source can start in the same window. The
copy was then judged as a route that any neighbor may hold unmarked, and
`mark-stale` changed only the copies it found. The sent event also carries the
stale level the election offered the route at, and the projection records it on
the copy. A copy below level 2 whose received path, in the same revision, is at
level 2 or above gets the removal that a purged route gets. That removal starts
an election, which offers the route again at its level.
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- recoveryCandidateCrossed, recoveryWriteLevel -->
<!-- test: internal/component/bgp/plugins/rib/rib_recovery_crossing_test.go TestElectionCrossingLongLivedStart -->

A forwarded write meets the same window from the other side. Commands and
events reach bgp-rib on different goroutines, so a lifecycle removal of A's
retained path (purge-stale, release-routes, restart-time expiry, a community
purge, a standalone retain-routes pruning a family; the DOWN handoff prunes
nothing and leaves sent ownership to the route server or reflector that sends
the source-DOWN recovery) can run while the sent event of A's
earlier forward to C is still queued. The removal finds no entry of A's at C
and emits nothing, and the late projection would leave C holding a route A no
longer has. Its absence alone proves nothing for a forwarded write, though:
the reactor's fast path forwards from the session read goroutine before the
received event is queued, so a sent projection can precede its own received
message, and a received withdrawal also removes the path while its own forward
reaches C behind the announcement. bgp-rib therefore keeps, per source, the
highest received message it applied and that value at the last lifecycle
removal of the source's sent copies (`sourceApplied`). A forwarded write is
checked only when its received message is at or below that fence, so only a
path applied before a lifecycle removal and absent after it is removed and its
removal queued; a path a received withdrawal took after the fence is judged
gone too, and the late removal is refused by the writer's revision check or
withdraws what the withdrawal would have. A forwarded write no removal
followed pays one address parse and one map lookup per stored NLRI section
of a sent event and no
inventory walk. The queued removals leave through
one long-lived dispatcher, never through an RPC on the event path, which would
stop bgp-rib applying events while the RPC is in flight. The plugin's run
function starts it before events flow and stops it after `Run` drains
delivery: stop cancels the dispatcher's context, which cancels the send in
flight, joins the worker, and drops what is still pending, because no recovery
owner exists while bgp-rib is stopped. A late removal is safe: the writer
admits it only when the entry still holds the same revision. The reactor sets
the key when it stages a recovery section, in a fresh copy of the item's meta,
because the item's meta is the update's shared map and every write hands it to
its sent event; a forwarded write never carries it.
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection (recovery branch) -->
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- projectRecoveryWriteLocked, projectForwardedWriteLocked, lifecycleFollowedLocked, fenceSentLifecycleLocked, recoveryRemovals, startRecoveryRemovals, stopRecoveryRemovals -->
<!-- source: internal/component/bgp/plugins/rib/sent_owner.go -- recoveryCandidateGone, forwardedSourceGone, sourcePathGone -->

Sent event callbacks enqueue delivery; they do not synchronously update the RIB.
The destination's recovery worker first snapshots its owed keys under the
adj-out table mutex, then captures each source's accepted receive-message cut. Before the selecting RIB's barrier, it waits for those
exact cuts to be published into plugin queues. Acceptance precedes reactor-native
fast forwarding; completion follows `OnMessageBatchReceived` (or the synchronous
receive callback). Thus a fast-path write cannot outrun its source event and
leave a falsely current RIB snapshot.

The publication frontier contains only scalar IDs and the exact delivery-worker
lifetime. Cold waiters share a broadcast, support cancellation and fail if that
worker stops before publishing their cut. A dropped or panicked batch poisons
that worker's receipt; later success does not hide it. With no cold waiter,
completion takes no publication mutex; only a blocking cold waiter allocates a
notification channel. There is no per-UPDATE channel, polling loop, unjoined
waiter goroutine, or hot RIB lookup. Completion is publication, not application.

Recovery then drains the RIB command owner's existing FIFO event-delivery queue
with `DrainEventsApplied`. This pure application receipt does not invoke the
deferred-work settlement used by global quiesce: recovery itself helps finish
that work, so joining it here would wait on its own completion.
The application receipt checks owner liveness for both
DirectBridge and plugin IPC, including internal runners whose allocated bridge
was never activated. A stopped or failed activated bridge cannot fall back to
its startup IPC connection to authorize recovery. Earlier delivery failures remain sticky
for that Process incarnation; a later successful delivery cannot clear them.
Only then does recovery query the RIB, in-process or through the same hidden
`request bgp rib recovery` producer.

The cold source receipt also captures configured peer identities and source
generations. Reconstruction and final admission must still match its worker,
accepted receive cut, and generation. Reconnect or a later source UPDATE cannot
relabel old selected bytes with a new session's context.

Every selected path and every post-policy output section of one lookup is
staged in one destination admission, each section tagged with the owed key it
decides. The destination worker decides each key under `writeMu` against the
record, session and epoch its round read, the movers noted since the snapshot,
and the source generations and received-publication cuts. A stale record or
epoch, or a chosen candidate that withdrew the key, leaves the key owed without
writing that decision. A forwarded or initial-replay re-announcement is withheld
for election instead: the drained round may decide, but the announcement keeps
the record owed with an advanced epoch for the next round to elect over the
newer revision. A survivor whose live source accepted more UPDATEs
since the round's cut is still written: an UPDATE of the key itself reaches the
destination's writer as a mover or as a later write, so a busy source never
postpones the decision. A survivor whose source session changed owes only its own key again,
with that source excluded.

A survivor whose source session has ended is judged by that session's receipt
(`sourceReceiptStore.electionSource`):

| The session's end | What the round does |
|-------------------|---------------------|
| Every process handled it, and the electing process holds a retained lease | The route is written with the facts of the session that received it, under one write token for that session. The forward rail and the export policy take it as they take a live route (`forwardOriginalCurrent`), which gives no right to write it. `recoveryAdmission.admit` takes the token under the destination's `writeMu`, and `fwdPool.releaseRecoveryItems` gives it back when the round ends. A round that waits in the queue holds none, so a purge waits only for a write that has started |
| It was delivered, and the route cannot be sent: nothing is retained, the retention ended, the peer was removed, its import policy was replaced, or a process refused, failed or timed out on the event | The round passes over the route and tries the next one of the same answer. Nobody is excluded. At a client with a PATHS-LIMIT the answer can lack the next route, so the round excludes that session once and asks again (`excludeEnded`) |
| It is still being delivered, so nobody knows whether the routes are retained | The election does not wait. It decides without that source and notes the client and the prefix on the receipt (`sourceReceiptStore.note`) |

The lease alone is not enough for the first row. `bgp-gr` retains the routes
first and marks them after, so an election in between could send a long-lived
stale route without its mark. The receipt closes after both. The record that
every process handled the end travels in the engine, in the `down` event's
`plugin.PeerInfo.PeerDownReceipt`. `deliverPeerState` calls it, and no plugin
sees it.

The close of the receipt owes each noted prefix again, once, and lifts the
exclusion that the election made for that session. An exclusion that a departure
made stays. The notes are dropped when no process answers elections and when the
daemon stops. The test of the receipt, the note and the exclusion are one step
under the lock that the close takes (`recoveryAdmission.settle`), so a round that
finds the receipt closed leaves the prefix owed for the next one.

While the end is still being delivered, a destination that already holds that
source's path, whatever its revision, keeps it: nothing is written, nobody is
excluded, and the prefix is noted. An ADD-PATH key, owed per prefix, never holds
this way. Otherwise the key is
owed again with the source excluded over every session the round's source
snapshot knew: the survivor was judged sessionless against that snapshot, so
the exclusion's bound is the newest generation issued when the snapshot was
taken (`reactorAPIAdapter.recoverySources`), never the clock when the round
decided. The snapshot reads the clock and every `Peer`'s generation in one cut
that each advance takes too (`forwardGenerationCut`), so no session straddles
it: every session a receipt names is at or below the bound, and a session it
does not name that started after the snapshot is above it. A session the source starts after the snapshot, even during the RIB
lookup, and even one that announces the key and then ends under graceful
restart before the next round, lifts it (`recoveryAdmission.unsendableSurvivor`). Siblings do not invalidate one another, and
unrelated output to the destination never cancels a decision.
<!-- source: internal/component/bgp/reactor/source_receipt_election.go -- electionSource, beginElection, note, oweNoted -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- takeToken, covers, excludes, notePassed, excludeEnded -->
<!-- source: internal/component/bgp/reactor/relay_bound.go -- forwardOriginalCurrent -->
<!-- source: internal/component/bgp/server/events.go -- deliverPeerState -->
<!-- test: internal/component/bgp/reactor/election_retained_test.go -- TestElectionSendsRetainedWinnerUnderLease, TestElectionDoesNotWaitForRetentionDecision, TestFailedDownDeliveryKeepsSourceOutOfElections -->

Item release
answers one completion after releasing all child resources, including
cancellation and pool shutdown, and a canceled or unrun admission leaves its
keys owed. A read-buffer shortage while staging defers the unstaged keys to a
later round and backs off when nothing could be staged, retiring the
destination only after 32 such rounds in a row (`docs/architecture/update-building.md`).
A hard deadline, write or flush error retires the destination
session, whose table reset completes every owed key, even when a sibling key
was already owed again. Sent callbacks remain asynchronous.
<!-- source: internal/component/bgp/reactor/receive_publication.go -- receivePublicationCut.wait, state -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- runOnce delivery publication -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- acceptedReceive, synchronous publication -->

The publication regression runs actual `Peer.runOnce` sessions over `net.Pipe`.
It blocks the real batch-receiver callback after native forwarding and waits
for a later same-source marker on the recipient wire, fencing the filtered
withdrawal's writer decision. Recovery then captures a cut including that
marker after the departed source closed its transport, and waits for publication before allowing
the registered dispatcher to deliver the withdrawal. The lookup wrapper checks
the selecting RIB's actual candidate removal before calling its real provider;
recipient history must then contain a withdrawal, not a stale replacement.
A panicking delivery callback instead tears its source down with Cease /
Unspecific (a Ze defect has no defined subcode, RFC 4271 Section 4.5); the destination is not retired, the lookup runs with that source
excluded, and the recipient receives the withdrawal, never the source's
withdrawn route. This carrier exercises the applied-event
drain but does not independently discriminate that drain or external IPC.
<!-- test: internal/component/bgp/reactor/forward_publication_ownership_test.go TestRecoveryWaitsForFilteredReceivedPublication -->

There is no timer retry and no second route inventory. RS and RR run each
DOWN operation on their departure workers under the plugin lifecycle context,
and stop and join those workers at shutdown, without an unrelated
60-second command expiry. Unrelated output never cancels a
required repair, and a newer target owner is protected at owe time: a
departure owes nothing where another source, the source's current session,
or a session of the source newer than the one the departure names owns the
key, unless a reload unbound processes from that session after it
wrote the key. A hard projection, lookup or writer failure retires the
affected destination session through the existing AutomaticStop/Cease path
rather than leaving known-invalid advertisements installed. An admission that
reaches a destination with no Established session, or no connection, writes
nothing and retires nothing: that session is already closing, and its close
drops the owed records. Fail-close ownership
follows the destination session the owed records name: the worker retires only
its own session, and a reconnect never inherits a record, so an unrelated
subsequent reconnect is not retired by the old session's failure.
Replacement UPDATEs pass ordinary egress policy and reflection rules; a
policy-denied replacement withdraws the obsolete advertised identity.

<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoveryRoutes, recoveryCandidate, recoverySentNLRI -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- recoverNLRIBatch, oweDeparture, departedOwner, unsendableSurvivor, heldSurvivor, recoverySources, drainRecoverySources, recoveryAdmission.admit, settle -->
<!-- source: internal/component/plugin/process/delivery.go -- DrainEventsApplied -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler, refuseClosedForwardDestination, releaseItem -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryWorker.run -->
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- recoverBound -->
<!-- source: internal/component/bgp/plugins/rs/server.go -- RunRouteServer -->

### Declared grammar of the RIB and Adj-RIB-In requests

Every `request bgp rib` and `request bgp adj-rib-in` command whose handler
reads words (`inject`, `withdraw`, `mark-stale`, `purge-stale`, `retain-routes`,
`release-routes`, `attach-community`, `delete-with-community`, the six
`source` commands, `recovery`, `drain-replay`, `reconcile-export-local`,
`refeed-local`, `refresh-selected`, `flowspec-gate`, `query-selected`,
`query-retained`, `purge-retained`; `replay`, `accept-routes`,
`reject-routes`, `revalidate`, `enable-validation`, `eligibility`,
`batch-validate`) declares those words as leaves of its node in
`ze-rib-cmd.yang`, in the order the handler reads them. A value the handler
reads in its place is a plain leaf, a value it reads after a keyword is
`ze:keyword-only`, a word list (`retain-routes` families, `recovery` keys,
`refresh-selected` prefixes, `batch-validate` decisions) is a
`ze:rest-of-line` leaf, and a JSON payload or a key list (`eligibility` and
`query-selected` `leaf query`) declares a 16 MiB
length, since an undeclared string is capped at 1024 bytes. An identifier
(`path-id`, `msg-id`, `connection-id`, `session-id`) is a string of digits,
as the CLI grammar's R8 requires; the handler still parses the number.

A builtin proxy in `internal/component/bgp/plugins/cmd/rib` (`positionalCommands`)
serves each node: the dispatcher validates the line against the leaves and
refuses a bare word no leaf took (its leftover-word refusal, on every route),
and the proxy hands the plugin the bound values back in the handler's order
(`positionalArgs`). A bare word that still reaches the proxy is answered as a
Ze defect, a route that skipped the dispatcher's judgment, never dropped.
Each plugin command is named by the path of its node, one spelling for the
operator, the proxy, the plugin and its senders. A command whose left word is
a sibling command takes a two-word path (R9): `withdraw protocol`, `withdraw
router`, `replay routes` and `replay path`. A command whose siblings put an
action keyword where it puts its first value types that value with the
keyword `peer` (R6, R11): `withdraw peer <peer> <family> <prefix>` and
`replay peer <peer> [<from-index> [<max-msg-id>]]`. The plugins that send
these commands (`bgp-gr`, `bgp-bmp`, `bgp-rpki`, `bgp-rs`, `bgp-rr`,
`bgp-adj-rib-in`) send
them with pre-split arguments (`DispatchCommandArgs`), which the dispatcher
forwards to the plugin without the builtin table, judging the words against
the node of the name sent, so a plugin name that is no node path would have
every word refused (`TestPluginCommandIsTheNodePath` holds the two
spellings equal). `bgp-adj-rib-in` sends `request bgp rib query-selected` in
bounded JSON batches (`ribinspect.SelectionBatchMax`, each bounded by
`ribevents.GateLookupTimeout`) under its `cli:request bgp rib query-selected`
send grant after releasing its store locks, refusing the whole `| adj-rib-in`
answer if `bgp-rib` cannot answer. `claim-replay` and `disable-validation` read
no word and declare no node here, and the hidden query commands are reached only
from the `bgp` provider's `request bgp rib provider-query` (`forwardRibRoutes`),
which hands them no positional word.

<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- positionalCommands, positionalArgs, forwardPositional, forwardRibRoutes -->
<!-- source: internal/component/bgp/ribinspect/selection.go -- CommandQuerySelected, SelectionBatchMax, QuerySelectedBatch, AnswerSelection -->
<!-- source: internal/component/bgp/plugins/rib/rib_query_selected.go -- querySelectedCommand, queryPathSelected -->
<!-- source: internal/component/command/tail_judgment.go -- leftoverRefusal -->
<!-- source: internal/component/plugin/server/dispatch.go -- dispatchCommandArgsResponseInInstance -->

### Supersedes

| Spec | Status |
|------|--------|
| `buildRIBRouteUpdate` conversion | **SKIP** - pool forwarding replaces it |

### Enables

| Spec | When |
|------|------|
| `spec-unified-handle-nlri.md` | After Phase 2 |
| Zero-copy forwarding | After Phase 3 |

---

## Memory Management Design

### Mode-Specific Read Strategies

Different buffer strategies optimize each mode:

```
┌─────────────────────────────────────────────────────────────────────────┐
│  RIB MODE - Reusable buffer + Intern                                    │
│                                                                         │
│  conn.Read(reusableBuf) ──► pool.Intern(buf[:n]) ──► reuse buffer      │
│                                    │                                    │
│                              Intern COPIES into pool                    │
│                              1 copy total                               │
└─────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────┐
│  API MODE - Allocate per read, no copy                                  │
│                                                                         │
│  buf := make([]byte, msgLen) ──► conn.Read(buf) ──► WireUpdate owns buf│
│                                                           │             │
│                                                     0 copies            │
│                                                     GC frees when done  │
└─────────────────────────────────────────────────────────────────────────┘
```

### RIB Mode Implementation

```go
type Connection struct {
    conn net.Conn
    buf  []byte  // Reusable buffer (65535 bytes)
}

func (c *Connection) readUpdateRIB() (*PooledUpdate, error) {
    n, err := c.conn.Read(c.buf)
    if err != nil {
        return nil, err
    }
    // Intern copies into pool, buf can be reused immediately
    return NewPooledUpdate(c.buf[:n], c.ctxID), nil
}
```

### API Mode Implementation

```go
func (c *Connection) readUpdateAPI() (*WireUpdate, error) {
    // Allocate fresh buffer for each message
    buf := make([]byte, msgLen)
    _, err := io.ReadFull(c.conn, buf)
    if err != nil {
        return nil, err
    }
    // WireUpdate takes ownership, no copy needed
    return &WireUpdate{payload: buf, sourceCtxID: c.ctxID}, nil
}
```

### Key Principles

1. **RIB mode:** Reusable connection buffer
   - `pool.Intern()` copies into pool buffer
   - Connection buffer reused immediately
   - 1 copy per message

2. **API mode:** Allocate per read
   - Fresh buffer each message
   - WireUpdate takes ownership directly
   - 0 copies per message (just allocation)
   - GC frees when WireUpdate unreferenced

3. **Pool owns its data** - `Intern()` copies bytes into pool's internal buffer
   - Handle points to pool's copy, NOT original
   - No dangling references

### Summary

| Mode | Allocation | Copies | Buffer Strategy |
|------|------------|--------|-----------------|
| RIB (PooledUpdate) | 0 per msg | 1 (into pool) | Reusable buffer |
| API (WireUpdate) | 1 per msg | 0 | Allocate per read |

Both modes efficient. RIB optimizes for memory dedup. API optimizes for simplicity.
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate (API mode) -->

---

## Overview

Migrate from direct `[]byte` storage to single `pool.Handle` reference.
Route stores ONE handle to the UPDATE payload; all parts (withdrawn, attrs,
NLRI) are derived on access. CPU derives offsets; storage is minimal.

## RFC 4271 UPDATE Format

```
UPDATE Message (Section 4.3):
┌────────────────────────────────────────────────────────┐
│  Withdrawn Routes Length      (2 octets)               │
├────────────────────────────────────────────────────────┤
│  Withdrawn Routes             (variable)               │
├────────────────────────────────────────────────────────┤
│  Total Path Attribute Length  (2 octets)               │
├────────────────────────────────────────────────────────┤
│  Path Attributes              (variable)               │
├────────────────────────────────────────────────────────┤
│  Network Layer Reachability Information (variable)     │
└────────────────────────────────────────────────────────┘
```

All positions derivable from the two length fields.
<!-- source: internal/component/bgp/wireu/wire_update.go -- ensureParsed, derived accessors -->

## Current State

### Design Doc
- `POOL_ARCHITECTURE.md` describes the pool system design
- Double-buffer with MSB handles, incremental compaction

### Current Code
```go
// Route stores wire bytes directly (to be changed)
type Route struct {
    wireBytes     []byte           // Direct ownership
    nlriWireBytes []byte           // Direct ownership
    sourceCtxID   ContextID
}

// AttributesWire references external buffer - UNCHANGED
// (per spec-attributes-wire.md, zero-copy reference)
type AttributesWire struct {
    packed      []byte             // NOT owned, refs message buffer
    sourceCtxID ContextID
    // ...
}
```

## Target State

### Two Modes

| Mode | When | Storage | Intern |
|------|------|---------|--------|
| **API-controlled** | Adj-RIB disabled | Raw wire bytes | Never |
| **RIB-enabled** | Adj-RIB on any peer | Pool handle | On RIB insert |

Both expose the same `Update` interface. API mode uses wire bytes directly;
RIB mode uses pooled handle. On session restart in API mode, API resends routes.

### Single Global Pool (RIB Mode)

```go
// Global pool shared across all peers (only used when RIB enabled)
// Stores: attribute bytes, NLRI bytes (for large NLRIs)
// Deduplication: same bytes = same handle across all peers
var Pool = pool.NewPool(PoolConfig{
    InitialBufferSize: 1 << 20,  // 1MB
    ExpectedEntries:   100000,
})

// Convenience accessors (all use the same pool)
var Attrs = Pool   // Attribute bytes
var NLRIs = Pool   // NLRI bytes (IPv6+, VPN, etc.)
```

One pool. Shared across peers. Deduplication works globally.

### Attributes Interface

```go
// Attributes provides access to path attributes.
// Implemented by AttributesWire.
type Attributes interface {
    GetRaw(code AttributeCode) ([]byte, bool)
    Get(code AttributeCode) (Attribute, error)
    Has(code AttributeCode) bool
    Packed() []byte
    Codes() []AttributeCode
}
```

### MP Interfaces (RFC 4760)

```go
// MPReach wraps MP_REACH_NLRI attribute (code 14)
// Format: [AFI:2][SAFI:1][NH_Len:1][NextHop:var][Reserved:1][NLRI:var]
type MPReach interface {
    AFI() uint16
    SAFI() uint8
    NextHop() []byte
    NLRI() []byte
    Raw() []byte  // Full attribute bytes
}

// MPUnreach wraps MP_UNREACH_NLRI attribute (code 15)
// Format: [AFI:2][SAFI:1][Withdrawn:var]
type MPUnreach interface {
    AFI() uint16
    SAFI() uint8
    Withdrawn() []byte
    Raw() []byte  // Full attribute bytes
}
```

### Update Interface

```go
// Update provides access to UPDATE message parts.
// Same interface for both wire and pooled backing.
type Update interface {
    Attrs() Attributes      // Path attributes (interface, not concrete type)
    NLRI() []byte           // IPv4 unicast NLRI (message body)
    Withdrawn() []byte      // IPv4 unicast withdrawn (message body)
    MPReach() MPReach       // MP_REACH_NLRI attr (nil if not present)
    MPUnreach() MPUnreach   // MP_UNREACH_NLRI attr (nil if not present)
    SourceCtxID() ContextID
    Release()
}
```

### WireUpdate (API Mode)

```go
// WireUpdate holds raw UPDATE bytes. No pool interaction.
// Used when Adj-RIB disabled, API controls route lifecycle.
type WireUpdate struct {
    payload     []byte      // Owned buffer (allocated per read, no copy)
    sourceCtxID ContextID
}

func (u *WireUpdate) Release() {} // No-op, GC handles it
```

### PooledUpdate (RIB Mode)

```go
// PooledUpdate references decomposed UPDATE components.
// Used when Adj-RIB enabled for deduplication.
// Reconstructed from RIB data, not stored directly.
type PooledUpdate struct {
    attrHandle  pool.Handle   // Interned attrs in global pool
    nlriSet     NLRISet       // Contains family internally
    sourceCtxID ContextID
}

func (u *PooledUpdate) Release() {
    // Note: RIB owns the attrHandle ref, not PooledUpdate
    // This is called when done iterating, not for refcount
}
```

**Storage per attr set in RIB:** 4 bytes (handle) + NLRISet overhead

### Derived Accessors (shared implementation)

Both `WireUpdate` and `PooledUpdate` use these helpers on their payload.

**Note:** Use `uint32` for offset calculations to avoid overflow with extended messages (RFC 8654).

```go
// deriveWithdrawn extracts Withdrawn Routes from UPDATE payload
func deriveWithdrawn(buf []byte) []byte {
    if len(buf) < 2 {
        return nil  // Malformed: too short for withdrawn length
    }
    wdLen := uint32(binary.BigEndian.Uint16(buf[0:2]))
    if wdLen == 0 {
        return nil
    }
    if uint32(len(buf)) < 2+wdLen {
        return nil  // Malformed: withdrawn length exceeds buffer
    }
    return buf[2 : 2+wdLen]
}

// deriveAttrs extracts Path Attributes as Attributes interface
func deriveAttrs(buf []byte, ctxID ContextID) Attributes {
    if len(buf) < 2 {
        return nil  // Malformed: too short for withdrawn length
    }
    wdLen := uint32(binary.BigEndian.Uint16(buf[0:2]))
    attrLenOffset := 2 + wdLen
    if uint32(len(buf)) < attrLenOffset+2 {
        return nil  // Malformed: too short for attr length
    }
    attrLen := uint32(binary.BigEndian.Uint16(buf[attrLenOffset:]))
    if attrLen == 0 {
        return nil
    }
    attrStart := attrLenOffset + 2
    if uint32(len(buf)) < attrStart+attrLen {
        return nil  // Malformed: attr length exceeds buffer
    }
    return NewAttributesWire(buf[attrStart:attrStart+attrLen], ctxID)
}

// deriveNLRI extracts NLRI from UPDATE payload
func deriveNLRI(buf []byte) []byte {
    if len(buf) < 2 {
        return nil  // Malformed: too short for withdrawn length
    }
    wdLen := uint32(binary.BigEndian.Uint16(buf[0:2]))
    attrLenOffset := 2 + wdLen
    if uint32(len(buf)) < attrLenOffset+2 {
        return nil  // Malformed: too short for attr length
    }
    attrLen := uint32(binary.BigEndian.Uint16(buf[attrLenOffset:]))
    nlriStart := attrLenOffset + 2 + attrLen
    if nlriStart >= uint32(len(buf)) {
        return nil  // No NLRI present
    }
    return buf[nlriStart:]
}

// MP-BGP types (RFC 4760)

type mpReachWire struct {
    raw []byte
}

func (m *mpReachWire) AFI() uint16      { return binary.BigEndian.Uint16(m.raw[0:2]) }
func (m *mpReachWire) SAFI() uint8      { return m.raw[2] }
func (m *mpReachWire) NextHop() []byte  {
    nhLen := m.raw[3]
    return m.raw[4 : 4+nhLen]
}
func (m *mpReachWire) NLRI() []byte {
    nhLen := m.raw[3]
    // Skip: AFI(2) + SAFI(1) + NH_Len(1) + NextHop(nhLen) + Reserved(1)
    return m.raw[4+nhLen+1:]
}
func (m *mpReachWire) Raw() []byte { return m.raw }

type mpUnreachWire struct {
    raw []byte
}

func (m *mpUnreachWire) AFI() uint16       { return binary.BigEndian.Uint16(m.raw[0:2]) }
func (m *mpUnreachWire) SAFI() uint8       { return m.raw[2] }
func (m *mpUnreachWire) Withdrawn() []byte { return m.raw[3:] }
func (m *mpUnreachWire) Raw() []byte       { return m.raw }

func deriveMPReach(buf []byte, ctxID ContextID) MPReach {
    attrs := deriveAttrs(buf, ctxID)
    if attrs == nil {
        return nil
    }
    raw, ok := attrs.GetRaw(14)  // MP_REACH_NLRI
    if !ok || len(raw) < 5 {
        return nil
    }
    return &mpReachWire{raw: raw}
}

func deriveMPUnreach(buf []byte, ctxID ContextID) MPUnreach {
    attrs := deriveAttrs(buf, ctxID)
    if attrs == nil {
        return nil
    }
    raw, ok := attrs.GetRaw(15)  // MP_UNREACH_NLRI
    if !ok || len(raw) < 3 {
        return nil
    }
    return &mpUnreachWire{raw: raw}
}
```

### WireUpdate Methods

```go
func (u *WireUpdate) Withdrawn() []byte      { return deriveWithdrawn(u.payload) }
func (u *WireUpdate) Attrs() Attributes      { return deriveAttrs(u.payload, u.sourceCtxID) }
func (u *WireUpdate) NLRI() []byte           { return deriveNLRI(u.payload) }
func (u *WireUpdate) MPReach() MPReach       { return deriveMPReach(u.payload, u.sourceCtxID) }
func (u *WireUpdate) MPUnreach() MPUnreach   { return deriveMPUnreach(u.payload, u.sourceCtxID) }
func (u *WireUpdate) SourceCtxID() ContextID { return u.sourceCtxID }
func (u *WireUpdate) Release()               {} // No-op
```

### PooledUpdate Methods

```go
// PooledUpdate is reconstructed from RIB data, not derived from wire bytes.
// It provides access to decomposed components stored in RIB.

func (u *PooledUpdate) Attrs() Attributes {
    attrBytes := pool.Attrs.Get(u.attrHandle)
    return NewAttributesWire(attrBytes, u.sourceCtxID)
}

func (u *PooledUpdate) NLRI() []byte {
    // For IPv4 unicast, return concatenated NLRIs from DirectNLRISet
    if direct, ok := u.nlriSet.(*DirectNLRISet); ok {
        return direct.data
    }
    return nil  // Non-IPv4 uses MPReach, or caller iterates nlriSet
}

func (u *PooledUpdate) Withdrawn() []byte {
    return nil  // RIB doesn't store withdrawals - they're processed immediately
}

func (u *PooledUpdate) MPReach() MPReach {
    // MP_REACH_NLRI is stored in attrs, extract it
    attrs := u.Attrs()
    if attrs == nil {
        return nil
    }
    raw, ok := attrs.GetRaw(14)
    if !ok || len(raw) < 5 {
        return nil
    }
    return &mpReachWire{raw: raw}
}

func (u *PooledUpdate) MPUnreach() MPUnreach {
    return nil  // Unreachable routes not stored in RIB
}

func (u *PooledUpdate) SourceCtxID() ContextID { return u.sourceCtxID }

func (u *PooledUpdate) Release() {
    // No-op: RIB owns the attrHandle reference
}
```

### AttributesWire UNCHANGED

```go
// Wraps path attribute bytes - NO POOL interaction
// Implements Attributes interface
// References either:
//   - GC-managed copy (during processing)
//   - Pooled buffer slice (from PooledUpdate.Attrs())
type AttributesWire struct {
    packed      []byte             // Refs external buffer
    sourceCtxID ContextID
    index       []attrIndex
    parsed      map[AttributeCode]Attribute
    mu          sync.RWMutex
}
```

---

## RIB Storage Model

An UPDATE contains multiple NLRIs sharing the same attributes. RIB stores routes keyed by attributes, with NLRI lists as values.

### Address Families

BGP supports many AFI/SAFI combinations:

| AFI | SAFI | Family | NLRI Size |
|-----|------|--------|-----------|
| 1 | 1 | IPv4 Unicast | 1-5 bytes |
| 1 | 2 | IPv4 Multicast | 1-5 bytes |
| 1 | 128 | VPNv4 | 12+ bytes |
| 2 | 1 | IPv6 Unicast | 2-18 bytes |
| 2 | 2 | IPv6 Multicast | 2-18 bytes |
| 2 | 128 | VPNv6 | 24+ bytes |
| 1 | 133 | FlowSpec IPv4 | Variable |
| 2 | 133 | FlowSpec IPv6 | Variable |
| 25 | 65 | L2VPN/EVPN | Variable |

### Storage Strategy

| NLRI Size | Storage | Reason |
|-----------|---------|--------|
| ≤ 4 bytes | Wire format `[]byte` | Smaller than handle overhead |
| > 4 bytes | `pool.Handle` | Handle (4 bytes) saves space |

```go
// Family-specific threshold
func shouldPoolNLRI(afi uint16, safi uint8) bool {
    switch {
    case afi == 1 && safi == 1:   // IPv4 Unicast
        return false              // 1-5 bytes, inline is fine
    case afi == 1 && safi == 2:   // IPv4 Multicast
        return false              // 1-5 bytes
    default:
        return true               // All others: pool
    }
}
```

### RIB Structure

```go
// FamilyKey identifies an address family
type FamilyKey struct {
    AFI  uint16
    SAFI uint8
}

// RIBManager.ribInPool is a two-level map:
//   map[redistevents.ProtocolID]map[string]*PeerRIB
// The outer key is the source protocol (BGP, BMP, etc.); the inner key
// is the protocol's source label. The BGP slot holds manual injection.
// Authenticated received stores are separate: bgpPeers is keyed by
// nonzero uint64 Peer owner. Forwarding gathers both populations;
// ordinary learned output gathers only admitted received candidates.
// Show commands and metrics iterate both plus every other protocol slot.

// PeerRIB is the Adj-RIB-In for one peer
// Each peer has its own RIB, but all share the global pool
type PeerRIB struct {
    peerID   PeerID
    mu       sync.RWMutex
    families map[FamilyKey]*FamilyRIB
}

// FamilyRIB stores routes for one AFI/SAFI
// NOTE: Current implementation uses per-attribute dedup (not whole-blob).
// FamilyRIB wraps a generic *Store[RouteEntry] which dispatches between a
// BART trie (non-ADD-PATH) and a map keyed by NLRIKey (ADD-PATH).
// FamilyRIB adds pool-handle lifecycle methods (Release, MarkStale,
// PurgeStale, StaleCount) on top of the pure storage primitives.
// See internal/component/bgp/plugins/rib/storage/familyrib_bart.go.
type FamilyRIB struct {
    store *Store[RouteEntry]  // generic storage with BART+map dispatch
}
```

The generic `storage.NewPeerRIB(name)` keeps the supplied source label opaque,
even when it looks like an IP address. `storage.NewAddressPeerRIB(address)`
accepts a validated typed address, caches its canonical spelling once and
returns an error without allocating a store for an invalid address.
`PeerAddress()` exposes that optional immutable display value. Received owner
maps and engine leases supply identity and authorization independently of it.

### Route-server pre-policy Adj-RIB-In retention (RFC 7947 Section 2.1)

When an ingress filter or import policy denies an UPDATE received from a peer
with `rs-client true` (including announcements stripped from a mixed UPDATE,
excluding session teardown verdicts), the reactor first queues withdrawals for
any affected prefixes on the ordinary `update` rail so Loc-RIB and downstream
clients drop any previously accepted version, then queues the original
pre-policy UPDATE bytes on the distinct `update-filtered` rail carrying the
denying step name (`FilterStep`). `bgp-adj-rib-in` is the sole subscriber to
`update-filtered direction received`: it installs each entry directly into
`ribIn` with `ImportFiltered: true` and `FilterStep`, independent of RPKI
`Ineligible`. `walkReplayRoutes`, `replayPathCommand`, and `routeEligible`
withhold `ImportFiltered` entries unconditionally, and subsequent validation
decisions cannot promote or delete them. Explicit withdrawals and peer DOWN
remove them normally. For `rs-client true` peers with a configured prefix
maximum in offered mode, `session_prefix.go` maintains a parallel unique
retained key set so unmatched withdrawals cannot grow retained entries beyond
the configured maximum.
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- enqueueFilteredIngress, notifyOneMessage -->
<!-- source: internal/component/bgp/reactor/session_prefix.go -- prefixCounts.retained, newPrefixCounts -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- RawRoute.ImportFiltered, walkReplayRoutes -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- routeEligible -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go -- replayPathCommand -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_validation.go -- applyToInstalled -->

### Opt-in original received routes

`bgp pre-policy-rib peer <name> family <afi/safi>` enables an independent
diagnostic copy for that exact peer name or address and family. Inspect it with
`show rib bgp | pre-policy`, placing every `| limit` before the view (for
example `show rib bgp | limit peer <peer> | limit family <afi/safi> | pre-policy`).
Both `| adj-rib-in` and `| pre-policy` answer every shared `show rib` `| limit`
key (`family`, `longest-match`, `covering`, `longer`, `exact`, `prefix`,
`next-hop`, `table` and `table-id`, where `table default` and `table-id 254` keep
every row and any other table answers empty rows and zero counts) and BGP's own keys (`peer`,
`asn`, `path`, `regexp`, `community`, `origin`, `community-list`,
`as-path-list`) through the shared predicates (`aspathmatch`, `attrmatch`) and
configured-list evaluator (`ribinspect`, fed by the `policy` root `bgp-adj-rib-in`
declares in `ConfigReads`). `| adj-rib-in` also answers `| limit rpki <state>`
against stored `ValidationState`. Keys whose fact the store does not hold —
`| limit stale` on both views and `| limit rpki` on `| pre-policy` — are refused
with the missing fact and the living `ze show rib bgp ... | received` fix. The view
selects its peers through the Adj-RIB-In's own peer match (`admitsPeer`,
`readPeerLimit`), so `| limit peer` takes every selector form (a name, an
address, a list, a glob, `as<N>`, a `!` exclusion), a name compared exactly
as the RIB and the reactor compare it (`selector.MatchesPeerName`), and
`| limit asn <N>`
selects the sessions whose remote AS is N, the AS the session negotiated,
which the reactor's import observation carries (`importobserve.Session.AS`).
A watched peer with no observed session has no known AS, so `as<N>` never
selects it and `!as<N>` always does. A line selects its peers once. A line
whose filters admit no watched peer and family, such as a name no watched
peer carries, is refused, naming `bgp pre-policy-rib` and the filters to
check, rather than answered as an empty selection.
Both views emit the uniform `show rib` flat row contract: the fourteen core
keys (`prefix`, `family`, `protocol`, `selected`, `next-hop`, `interface`,
`distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`,
`ecmp-paths`) at the top of each row, the store's own fields beside decoded
path attributes under `attributes`, and the `routes-total`, `prefixes-total`,
and `routes-selected` envelope counters. On `| pre-policy`, `selected`,
`hidden`, `hidden-reason`, and `routes-selected` are JSON `null` because the
rows precede import policy and BGP selection; `| adj-rib-in` populates
`selected` from `bgp-rib` via `request bgp rib query-selected` and sets
`hidden: true` with `hidden-reason` `validation-ineligible` or
`import-policy-denied`.
`coverage.complete`
reports whether every selected exchange is complete. `coverage.families` explains
the state of each selected peer and family. The `routes` rows show the
currently held paths, including paths that import policy denied.
`selection-totals` stays an object beside `routes`, carrying the pre-policy
counts (`prefix-count`, `path-count`). General row pipes can further narrow the
displayed rows.
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- readPrePolicySelection, admitsSession, admitsWatched -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/query_filters.go -- parseAttrLimit, missingFactLimitRefusal, selectionUnavailableRefusal -->
<!-- source: internal/component/bgp/reactor/import_observation.go -- importSessionOf -->

The in-process reactor lends each UPDATE admitted by session validation and
receive limits before import edits or rejects it, including withdrawals.
Default operation builds no route snapshot and copies no bytes. The configured
observer owns a separate store keyed by the peer incarnation, physical
connection, family, native destination and ADD-PATH identifier. The store
cannot feed replay, installation or selection. On connection closure it
releases only that connection's routes. Incoming withdrawals run before
announcements in a mixed UPDATE.

The shared path and wire-byte limits count retained records and their copied
identity, NLRI, next-hop and attribute bytes. If a limit prevents a record
from entering, that peer and family report `incomplete`. A session observed
from its opening reports `awaiting-initial-routes` until End-of-RIB. A capture
started mid-session reports `awaiting-full-refresh` until a bracketed enhanced
refresh. The view reports `refreshing` during that exchange and `complete`
after it finishes, within the configured limits. `no-observed-session` means
the configured selection has yet to see an active session.
Changing the monitored configuration restarts observation and clears its
old diagnostic contents. The prefixes previously received by that session
remain in its accepted RIB.
<!-- source: internal/component/bgp/reactor/import_observation.go -- observeBeforeImport, openImportObservation, closeImportObservation -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_store.go -- observe, observeUpdate, applySection, addPath -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- snapshot, show -->

### Adj-RIB-In route keys

On the bridge ingest path (`handleReceivedStructured`, the in-process plugin),
`bgp-adj-rib-in` stores one entry per received route, keyed by family, path
identifier and the route the NLRI names — except for a peer whose current
session carries `rib-to-disable`. When a peer's UP event carries
`rib-to-disable`, any pre-UP routes for that source are purged, subsequent
structured and JSON UPDATEs from that session store nothing in `ribIn` or
`pending` (so nothing is replayed or served to `replay routes` / `replay path`),
validation decisions for it are ignored without early-decision buffering or
drop-counter increments, and `routeEligible` returns `true` so live forwarding
on `bgp-rr` or `bgp-rs` is not blocked while RPKI validation is active. The plain unicast and multicast
families key on their prefix. Every other family is split by its registered
`nlrisplit` splitter and keyed by the family's own decoder, never by reading its
octets as an address: labeled unicast keys on the prefix behind its label stack,
and VPN keys on the Route Distinguisher and prefix together, so one prefix under
two Route Distinguishers is two routes. A withdrawal is framed by the family's
withdrawal splitter and ignores the RFC 8277 Compatibility field, so it removes
the one route it names. Each stored route keeps its own NLRI bytes, label stack
and Route Distinguisher included, with any ADD-PATH identifier moved to its
`PathID`.

The key is 48 bytes for every family. A family keyed by its decoder holds the
decoded identity as an interned `unique.Handle[string]` rather than a string, so
the key of the plain prefix families does not grow, and a refreshed or withdrawn
route whose identity is already held costs no allocation.

The full-JSON ingest path (`handleReceived`, taken by a forked plugin) reads
the event's raw NLRI and withdrawal bytes through those same registered splitters.
VPN routes retain their RD, per-route native bytes and ADD-PATH identifier zero;
withdrawals use the family's actual withdrawal identity. It therefore stores
each decoded native path independently on both event transports. A forked `bgp-rib`
sends the routes and best changes of one event together
([one BGP event](../forked-route-install.md#one-bgp-event-sends-its-routes-together)).

The peer-up replay (`walkReplayRoutes`) covers every stored route of every
source peer other than the target, within the requested from-index and
max-msg-id cut, except FlowSpec routes, whose snapshots come
only from the selecting RIB, routes a validation decision marked
`Ineligible`, routes marked `ImportFiltered`, and routes that a change of their
source's import policy denies. While that change is not decided, the walk names the
source. A replay owner (`bgp-rs`, `bgp-rr`) reads it page by page through
the hidden `request bgp adj-rib-in replay routes` (`buildReplayPage`) and relays
each page under its own send grant; the store relays the whole walk itself
(`selfReplayRoutes`) only for its own self-replay and the operator's
`request bgp adj-rib-in replay peer`. When the walk names an undecided source, the
self-replay sends the routes of the other sources and reports
`doctor-bgp-peer-up-replay-incomplete`. It is not repeated: the fix that it reports is a
reset of the client. The operator's command is refused and sends nothing. A page is the lowest store sequences across all
sources, cut at a byte budget. One bound holds across every source: the page
keeps the lowest sequences seen so far that fit the budget together, drops its
highest whenever a route pushes it over, and, once it has dropped one, ends a
source's walk at the first route above its highest sequence. A page therefore
holds and sorts at most one budget of routes, however many sources share the
table. Its walk still visits each source's first route past the cursor, and the
routes of a source that sit below the page boundary before that boundary is
known, so its cost depends on the source order as well as on the page; it does
not grow with the routes that sit above the boundary. A page's `more` is true
when it left a route out, and can be true with nothing left when the routes it
left out are deleted before the next read, which costs the owner one empty page.

<!-- source: internal/component/bgp/plugins/adj_rib_in/compact_key.go -- compactRouteKey, routeKeyFromNLRI -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_complex.go -- installComplexNLRIs, removeComplexNLRIs -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- handleReceived, selfReplayRoutes, walkReplayRoutes, runPeerUpReplay, reportPeerUpReplayFailure -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/replay_undecided_test.go TestReplayPageNamesTheUndecidedSource, TestReplayPeerRefusesAnUndecidedSource -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/source_state.go -- recordSourceStateWithFactsLocked, sourceDecisionAdmittedLocked -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- routeEligible -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/replay_page.go -- buildReplayPage -->

### Selecting a session by its name

`bgp-rib` keys received stores, protocol metadata, liveness, configured names,
source-policy transactions and GR state by the configured Peer owner. A state
event records its observed address and current Session. A physical DOWN must
match that Session before it can remove received state, so a late predecessor
DOWN cannot purge a replacement or another configured Peer at the same address.

Operator address selectors deliberately match every owner with that observed
address. Name selectors match the configured name recorded by the state event,
exactly and case included, through the comparison the Adj-RIB-In views share
(`selector.MatchesPeerName`): the config holds `edge-A` and `edge-a` as two
peers, so one `| limit peer edge-A` selects the same peers in `show rib bgp`,
`| adj-rib-in` and `| pre-policy`, and a session with no recorded name is
selected by no name and by every `!<name>`.
An internal lifecycle operation carries its captured owner directly. Route
counts remain an address-based display and sum owners sharing an address.
`gr-state` uses decimal owner keys and includes `peer-address` in each value.
The SENT destination index also uses the original destination Peer owner.
Recovery requests carry that owner separately from the display address;
excluded sources carry their original numeric owners, and survivors preserve
both their original source owner and issuing Session receipt. Same-address
announcers cannot lift one another's exclusions. Replay and lifecycle commands
can restrict route writes to the captured destination owner through typed batch
metadata; that field narrows the existing send grants and grants nothing itself.
A physical destination DOWN retains its SENT inventory for that configured
owner's reconnect. Permanent Peer removal instead releases that exact
destination's inventory and its undo copies held by any open source-policy
transaction before forgetting metadata. Abort restores only surviving
destinations, so an old transaction cannot recreate removed-owner history or
send to an invalid address. Same-address siblings keep their own inventory.
<!-- source: internal/component/bgp/plugins/rib/rib_sent_destination.go -- retireSentDestinationLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_peer_name.go -- recordPeerName, selectsPeer -->

### Validation eligibility

`bgp-adj-rib-in` retains the received wire attributes, next hop and NLRI when a
validation decision marks a path `Ineligible`. This is separate from origin
validation's ordinary rejection, which removes the stored route. A retained path
does not enter the timeout queue and cannot become eligible through fail-open.
It becomes usable when a later decision accepts the same received generation.

The engine routes an RPKI validation batch to the actual process
registered for `request bgp adj-rib-in batch-validate`, on socket and direct SDK
rails, with one command for each network instance the batch names, because each
instance has its own store. It preserves all nine fields per decision. It fails
the request if that registered owner is missing, or if a store refuses its
command, and then names the instances that are not confirmed
(`process-protocol.md`). A process-local manager cannot substitute for a forked
receive store.
<!-- source: internal/component/plugin/server/dispatch_batch_validate.go -- dispatchBatchValidation -->

An empty validation batch still enters the receive store's normal mutation
admission. It refuses a removed, stopped or terminally failed owner, and must
settle older owed validation publication before it can acknowledge zero new
decisions. Empty input does not bypass that lifecycle boundary.
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_commands.go -- batchValidateCommand -->


RPKI's origin and ASPA trackers retain the original numeric Peer owner and
physical connection with every route key. Both UPDATE delivery rails, queued
decisions, VRP/ASPA callbacks and configuration snapshots preserve that pair.
`rpc.ValidationDecision` carries it as lossless string-valued `peer-owner` and
`connection-id` JSON fields; the fields are explicit zero for an unowned
observation, never a wildcard for an owned route. The captured configured name
also survives the queue so named peers sharing an address keep their own
policy. Tracker DOWN cleanup matches one original physical connection;
terminal Peer removal names one original owner without inventing a Session.

For an actual GR-retained family, the received store and both RPKI trackers
preserve their existing original rows through physical DOWN. A private retained
bit lives on those rows; it is not a completed-connection ledger. The existing
configuration snapshot carries `gr-retained` with its original owner,
connection, message ID and raw attributes so validator disable, re-enable and
rollback preserve that lifetime. New received bytes replace the mark with their
own actual lifetime. GR supplies no validation verdict.

The `bgp-gr/validation-cleanup` event narrows removal by original owner,
physical connection and native family, with NO_LLGR as an optional additional
predicate. Its codec validates the entire scope before mutation. Current
received events carry the accepted effective attributes after import policy:
`notifyOneMessage` replaces RawMessage's bytes, WireUpdate and AttrsWire before
publishing to every received consumer. Thus an imported NO_LLGR community is
visible to the selecting RIB, Adj store and RPKI trackers alike; this is not a
claim of pre-policy retention.

Cleanup closes Adj replay admission and joins a direct replay's snapshot through
its actual relay without holding the received-store mutation lock across I/O.
Applied emission joins the captured consumers' event application and declared
deferred work before the existing final RIB source purge/output barrier. Replay
pages already admitted as output belong to their role's deferred-work join. A session-wide receipt
still held by a sibling is not evidence that a removed path remains admitted.

A consumer can refuse, and the final purge is then not sent. `bgp-gr` keeps the
removal as owed, once for each connection, family and kind, and one worker asks for
the cleanup again until it succeeds. Each round tries every owed removal once and goes on
after a refusal, because no removal needs another one to succeed first. Each consumer accepts the same cleanup any number
of times: it selects rows by the original owner and connection, and rows that are gone
are no error. An owed removal cannot reach a newer session for the same reason. It ends
when the peer is removed or when the engine ends the retention.
<!-- source: internal/component/bgp/plugins/gr/owed_removals.go -- oweRemoval, repeatOwedRemovals, endOwedRemovals -->
<!-- test: internal/component/bgp/plugins/gr/owed_removals_test.go TestOwedRemovalEndsWithThePeer -->
<!-- test: internal/component/bgp/plugins/gr/owed_removals_rib_test.go TestLastingRefusalHoldsBackNoOtherRemoval -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/retained_validation.go -- retireValidationConnectionLocked, cleanupValidationConnectionLocked -->
<!-- source: internal/component/bgp/plugins/rpki/retained_validation.go -- removeUnretainedValidationInInstance, handleRetainedValidationEvent -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyOneMessage -->
<!-- source: internal/component/bgp/plugins/rpki/rpki.go -- validationRequest, handlePeerDown, buildDecisions -->
<!-- source: internal/component/bgp/plugins/rpki/aspa_tracker.go -- rpkiSource, routeKey -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_reload.go -- configRouteSnapshot, revalidateConfigSnapshot -->

`rpc.ValidationDecision.MsgID` identifies that generation. A stale decision is
ignored; a versioned decision (non-zero `MsgID`) for a newer UPDATE waits for
its route and removes the previous path from selection immediately. Zero means
an unversioned decision that applies only to a pending or installed route
currently stored; when no route is stored, it is not buffered, is dropped, and
is counted in `dropped` (and in `show rib bgp | adj-rib-in | status` under
`validation-decisions-dropped`). On `show rib bgp | adj-rib-in`, a retained
`Ineligible` path carries core `hidden: true` with `hidden-reason`
`validation-ineligible` (and an RFC 7947 import-filtered path carries
`hidden: true` with `hidden-reason` `import-policy-denied`), while
`| limit rpki <state>` filters against stored `ValidationState`. The text batch command uses nine fields per
decision: `action peer family prefix pathID state msgID peerOwner connectionID`.
Its actions are `a` (accept), `r` (remove), and `i` (retain ineligible);
accepted and retained routes carry the origin state, 1 (Valid), 2 (NotFound), or
3 (Invalid). The individual commands `accept-routes` and `reject-routes` take
optional trailing `[<msgID> [<peerOwner> <connectionID>]]` using the same uint64
and provenance-pairing parser: omitting `msgID` (or passing `0`) acts on present
routes only and answers `dropped: true` when none is stored; passing a non-zero
`<msgID> <peerOwner> <connectionID>` buffers ahead of an owned UPDATE; passing
`<msgID>` alone stays observational and never matches an owned peer session.

`enable-validation [refresh] [timeout seconds]` applies the configured timeout
before taking a revalidation snapshot. The timeout accepts 1 through 65535 seconds
and defaults to 30. A timeout change applies to the original receive deadline of
a still-pending path; retained rejected paths remain outside fail-open.

The selecting RIB consults `ribevents.RouteEligible` against this receive store.
After changing it, Adj-RIB-In releases its lock and emits `ValidationChange`;
`RIBManager.validationChanged` reruns best-path selection and updates the shared
Loc-RIB, including withdrawal or selection of another peer's path. Recovery
therefore needs no new UPDATE. Each notified `ValidationRoute` includes the
original stable Peer owner as well as its display address, family and path ID.
The receive store retains that owner in `RawRoute`, including pending routes;
eligibility and presence queries refuse an unrecorded or different owner.
The selecting RIB reads the original owner from its retained source reference,
and the forwarding path carries the received UPDATE's captured source owner.
These values do not come from a replacement peer's current metadata.
Each key names its path the way the selection query looks it up: by prefix for the families keyed on
it, and by the route's native NLRI, without ADD-PATH, for VPN and every other
family keyed by its decoder (see "Adj-RIB-In route keys"). The store takes
those bytes from the stored or pending route, so a removal notes its change
before it deletes, and a change for a route the store does not hold is not
emitted, because its eligibility was false before and after. No
`ValidationChange` is emitted before
`enable-validation` enables the eligibility gate. Without it every
path is eligible, so a store change alters no verdict. An event would make the
route server and the reflector replay a route the live forward already sent.
The lookup stays registered after `disable-validation`, and so do the events. Stored replay excludes ineligible paths, and
recovery advances their replay sequence so an existing cursor can discover them.
Ordinary withdrawals and session removal delete retained routes.

One whole-table change may need several events. The receive store checks the
encoded `emit-event` and enveloped subscriber frame sizes before sending each
ordered chunk; a route count alone is not a size bound. Emission runs outside
the store lock and is serialized across chunks. A failed management command
retains only the unacknowledged suffix, coalesced by route key with newer changes.
A validation command, including `disable-validation`
when already disabled, explicitly flushes those obligations before its next
mutation and before reporting success. Source-policy apply, abort and finalize receipts do the same, including
duplicate calls at the recorded epoch. No autonomous retry worker exists.
Consumers read current state; an explicit retry after a timeout can repeat a key
whose acknowledgement was lost, but never retries an acknowledged prefix
automatically.

An ordinary receive or timeout delivery encountering paused publication debt
stops the receive-store owner before changing any route. A new publication
failure also stops the owner. Mutation admission and removal settlement
share one lock; queries remain available during publication. The owner keeps the
failure cause, closes its callback transport, and leaves a static refusing lookup
through teardown. The plugin declares `fatal`, so any unexpected current owner
exit stops the daemon and its BGP peers, not only a publication failure. An exit
leaves the refusing lookup only when the owner held a gate: validation was enabled
at some point, or a publication failed. An owner that never enabled validation
registered no lookup and leaves none. Successful
live removal first settles all owed publications and then refuses further mutations.
On runtime exit, the owner stops and joins its timeout scanner before sampling
the final publication error or releasing the lookup. A scanner publication still
in flight therefore contributes its failure to the owner's result.
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_publication_owner.go -- admitMutation, failValidationOwner, removeValidationOwner, releaseValidationOwner -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- runAdjRIBInPlugin -->

Validation keys include the stored original physical connection beside the
stable Peer owner. The receive store captures both from the same original
UPDATE event, and changes and queries retain them through the typed and JSON
paths. The selecting RIB reads the connection from its held source reference;
sent replay reads its immutable original-source connection. FlowSpec path
snapshots and comparable eligibility keys require that same connection.
A replacement connection cannot supply the missing identity of older bytes.
<!-- source: internal/core/bgp/ribevents/validation.go -- ValidationRoute -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- routeEligible, routePresent, noteValidationChange -->
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- flowSpecKey, flowSpecPath, reconcileFlowSpecs -->

A first pending arrival also emits `ValidationChange` after storing the path,
with its original owner and physical connection. Subscribers can then observe
present but ineligible membership without waiting for a validation decision
or another UPDATE. Before a gate has ever enabled, normal installed arrivals
still emit no validation change.
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- installStructuredNLRIs, handleReceived -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/rib_pending_admission_test.go -- TestPendingAdmissionPublishesOriginalMembershipBothRails -->

`ribevents.RoutePresent` separately reports pending or installed ownership,
including ineligible paths. Cache eviction uses it to preserve the regenerated
ADD-PATH identifier across a temporary validation withdrawal; an actual route
removal releases that ownership. Eligibility and presence callbacks are registered
together. In-process providers read the receive-store lock without invoking the
cache; remote providers dispatch the registered gate command and can wait. The
forward identifier allocator therefore snapshots a compare-release claim, drops
its lock before RoutePresent, and compares the claim under its lock afterward.
The query names the original connection retained on the current mapping. Any
intervening allocation/reuse invalidates the claim, including same-generation
replay, so a remote answer cannot release a reused or reminted mapping.
<!-- source: internal/component/bgp/reactor/forward_path_id.go -- releasePath -->
<!-- source: internal/core/bgp/ribevents/gate_remote.go -- remoteValidation -->
<!-- source: internal/core/bgp/ribevents/flowspec_remote.go -- remoteFlowSpec -->

The internal `replay path` command takes destination, source address, family,
prefix, path identifier, original peer owner and original physical connection. It answers the current path, including pending or ineligible
state, as a one-route replay page, and relays nothing: the caller (`bgp-rs`,
`bgp-rr`) relays it under its own send grant to the reactor's validation gate for
reconciliation, because the operator gives the store no `send [ update ]`
(`ribevents.RelayReplayPath`). An absent path uses `StoredRoute.Withdraw` and names
no receipt and no `MsgID`, which the caller adds
([receive validation](../bgp/structural-forwarding.md#receive-validation-and-cache-changes)).
So does a path that an import policy refuses. Every other retained path carries its
original `MsgID`.
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_validation.go -- applyDecision, applyToInstalled, promoteToInstalled -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- routeEligible, unlockValidation, noteValidationChange, validationNLRILocked -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go -- replayPathCommand -->
<!-- source: internal/core/bgp/ribevents/replay.go -- ReplayPathCommand, RelayReplayPath -->
<!-- source: internal/component/bgp/plugins/rib/rib_validation.go -- validationChanged, validationEligible -->
<!-- source: internal/core/bgp/ribevents/validation.go -- RouteEligible, ValidationChange -->

The eligibility lookup is a Go function, registered only in the process the
receive store runs in, and only when that is the daemon. Every
`enable-validation` and `disable-validation` therefore also announces the
gate's state as `bgp-rib/validation-gate`
(`{"enabled": true, "command": "request bgp adj-rib-in eligibility"}`), through
`emit-event` on both transports. A process has one gate for all network
instances, so `enabled` is true while the store of any instance validates. The
announcements of all instances have one order, and a later one never carries an
older state (`adjRIBHost.gateMu`). An announcement goes out in the instance of the
command, except that the end of validation is announced in every instance: an
endpoint pinned to an instance that stopped validating earlier was told then that
the gate stays enabled.

A commit that removes the `bgp` block of a network instance also removes the
store of that instance, once the commit is final (`dropRemovedInstances`). When no
other store validates, the end of validation is announced then. An instance that is
added again gets a new, empty store. The plugin reads the root
`network/instance/*/bgp` for this alone, and does not own it.
<!-- source: internal/component/bgp/plugins/adj_rib_in/host.go -- dropRemovedInstances, tellOthersGateOff -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_config.go -- instanceRunsBGP -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/instance_removal_test.go TestRemovedInstanceDoesNotKeepTheGate, TestInstanceAddedAgainStartsClean, TestRolledBackRemovalKeepsTheStore -->

The announcement names the command the store
serves for eligibility queries, so no reader names the plugin that owns the
gate. A process that receives it and holds no lookup of its own (the daemon
while `bgp-adj-rib-in` runs forked, or a forked `bgp-rib`) asks the store
through that command: one argument, the JSON `ribevents.EligibilityRequest`
(`{"queries": [{"route": <route>, "msg-id": <id>, "present": <bool>}]}`),
answered by `{"answers": [<bool>, ...]}` in query order, at most
`ribevents.EligibilityBatchMax` (1024) queries per command and
`ribevents.GateLookupTimeout` (5 s) per answer. Each `<route>` may carry
`network-instance`, and the store of that instance answers it, by the same
lookups the daemon registers when the store runs in it. One command may mix
instances. The engine runs the command in no instance, so a route in a VRF has
to name its own. A route that names none is answered by the instance the
command runs in, which is how `bgp-rr` and `bgp-rs` ask inside a VRF. A command
whose caller names an instance is refused whole when one of its queries names
another (`refuseForeignInstance`), so a pinned endpoint cannot read the verdicts of
another instance. `default` is such a name, for the caller and in a query: only a
request that runs in no instance, as the engine's, may mix them. A route
in an instance the store does not hold is ineligible and not present. The
reactor's forward path
batches its questions per NLRI section, at most 256 prefixes a command
(`eligibilityBatch`), rather than asking per prefix. `bgp-rib` asks the same
way: one command for each selection's candidate paths
(`gatherPrefixCandidatesLocked` through `candidateGate`), one per family for a
best-path replay (`collectBestPaths`) and for an Adj-RIB-Out refresh or replay
(`replaySourceRefused`), and one for the unicast paths a FlowSpec
reconciliation reads (`dropIneligible`), never one per path. Each process reaches the
command through the dispatch it registers (`ribevents.RegisterGateDispatch`):
the reactor through the daemon's command dispatcher, `bgp-rib` through
`dispatch-command-args`. A query the store cannot answer (no dispatch, an
error, a timeout, a short answer) is refused, fail closed, with one error
logged per minute. An announcement that names no command makes every route
refused. The daemon applies the announcement from the reactor's subscription,
taken before the plugins that depend on BGP start, and a forked `bgp-rib` from
its SDK subscription. A registered lookup is never replaced or removed by an
announcement. A failed announcement fails the command, so `bgp-rpki` reports
that validation is not in force. A forked store stores each route's message ID
from the JSON event, so the msgID match holds there too, and it emits
`ValidationChange` once validation is enabled, as the daemon's store does.

The same gate command carries RFC 6811 validation-state queries for
`show rib bgp | limit rpki` without adding a second channel to the receive
store. A state request sets `EligibilityRequest.State` (`"state": true`) and
sets `EligibilityQuery.State` on each entry; mixing state queries with
eligibility queries or setting `Present` on a state query is refused. The gate
owner answers in `EligibilityAnswer.States` (`{"states": [...]}`) in query
order, using the six-word wire vocabulary: `valid`, `invalid`, `not-found`,
`not-validated`, `pending`, and `unavailable` (no matching pending or installed
route of that generation, or a pending update superseding an older installed
generation). Eligibility answers carry no `states`, state answers carry no
`answers`, and `pending` answers carry neither. `ribevents.RouteValidationStateBatch`
queries the gate in process or across the process boundary in
`EligibilityBatchMax` chunks under `GateLookupTimeout`, writing no default on
failure: disabled validation, an unserved remote gate, a missing dispatch, a
stopped store, a command error or timeout, a non-`done` status, a `pending`
answer, a count mismatch, unexpected `answers`, an unknown state word, or any
`unavailable` entry returns a nil slice and a `*ribevents.ValidationStateError`
on the first chunk that fails. Empty state batches fail closed identically on
both sides of the process boundary: in-process providers run `StateCheck`
(`validationStateReady`, which a stopped store of any network instance fails,
and disabled validation only when no instance validates) before returning, and remote callers still dispatch
`EligibilityRequest{State: true}` under `GateLookupTimeout`, where
`AnswerEligibility` runs the owner's `EligibilityStateProvider.Check` before
any query loop so a disabled, stopped, failing, or silent receive store refuses
rather than succeeding with no rows.
<!-- source: internal/core/bgp/ribevents/validation_state.go -- RouteValidationState, ValidationStateError, RouteValidationStateBatch, askGateStateOwner -->
<!-- source: internal/core/bgp/ribevents/gate_remote.go -- EligibilityRequest, EligibilityQuery, EligibilityAnswer, EligibilityStateProvider, AnswerEligibility, LookupEligibilityRequest -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- validationStateReady, routeValidationState, routeValidationStateLocked, eligibilityAnswerCommand -->

RTR responses retain their Cache Response's protocol version and Session ID
until End of Data. The transport rejects valid payloads and End of Data
received before Cache Response with Corrupt Data. An empty ASPA announcement
retains its specific Provider List Error diagnostic without staging data. A
Serial Query must also retain the identity of its cached base; a Reset Query
can establish a new Session ID. An unknown initial version receives Unsupported
Protocol Version, while a version change within a response receives Unexpected
Protocol Version. A received Error Report never receives another Error Report.
For v2, Corrupt Data, Unexpected Protocol Version and Provider List Error revoke
that cache's current VRPs and ASPAs even if the report write fails. No Data
Available, Unsupported Protocol Version and Cache Restart retain the unexpired
base. V1 retains its base after other
protocol errors, except that a Session ID mismatch flushes it in both versions.
A completed replacement from another cache survives stale-session cleanup.
Store invalidation precedes the bounded report write, and the transport closes
before the joined revalidation callbacks run. Expiry uses the same store-clear
and callback path.
<!-- source: internal/component/bgp/plugins/rpki/rtr_response_identity.go -- RTRSession.checkStreamSequence, RTRSession.checkResponseIdentity, RTRSession.revokeResponseData, rtrResponseErrorCode -->
<!-- source: internal/component/bgp/plugins/rpki/rtr_expire.go -- rtrDataLease.invalidate, rtrDataLease.expire -->

FlowSpec authorization crosses the boundary the same way. `bgp-rib` registers
its FlowSpec lookups (`ribevents.RegisterFlowSpecLookup`,
`RegisterFlowSpecRedirectLookup`) in its own process and announces
`bgp-rib/flowspec-gate` (`{"command": "request bgp rib flowspec-gate"}`) once
its subscriptions are live. A process holding no lookup of its own (the
daemon while `bgp-rib` runs forked, or a forked `bgp-rr`, `bgp-rs` or
`bgp-adj-rib-in`) installs a provider that asks through that command
(`ribevents.NoteFlowSpecGate`): one argument, the JSON
`ribevents.FlowSpecRequest`
(`{"queries": [{"operation": "eligible"|"present"|"path"|"redirect", "route": <route>, "msg-id": <id>}], "routes": <bool>}`),
answered by `{"results": [{"verdict": <bool>, "path": <path>}], "routes": [<route>, ...]}`
under the same batch bound, timeout and dispatch as the receive gate, with at
most `ribevents.FlowSpecRoutesMax` (16384) routes per answer. The forward
path's batch (`RouteEligibleBatch`) asks every FlowSpec rule of a batch in one
command, and a stored FlowSpec relay asks a section's rules in two, at most
256 rules each: one for their eligibility and one for the redirect verdict of
the rules it keeps (`flowSpecRuleBatch`, `ribevents.FlowSpecRedirectRefusedBatch`). An answer that cannot be obtained refuses: not eligible, no path (so
replay withdraws), redirect refused, no routes replayed. Every reader
registers a dispatch: `bgp-rr`, `bgp-rs` and `bgp-adj-rib-in` through
`dispatch-command-args`, the daemon through its command dispatcher.

Ze runs FlowSpec only in the default instance, so the command refuses a caller
that runs in a VRF, and the whole request when a query names a VRF
(`refuseFlowSpecInstance`).
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_gate.go -- refuseFlowSpecInstance -->
<!-- test: internal/component/bgp/plugins/rib/rib_flowspec_gate_instance_test.go TestFlowSpecGateRefusesQueryNamingVRF -->

A subscription delivers future events only, so a reader whose subscription
went live after an owner announced would never learn the gate. A reader
therefore emits `bgp-rib/gate-query` once its subscriptions are live (`bgp-rib`
and `bgp-adj-rib-in` at start, `bgp-rr` and `bgp-rs` once every plugin is
ready), and each owner announces again on it: `bgp-adj-rib-in` its
validation gate, `bgp-rib` its FlowSpec gate. An owner announces only after
its own gate-query subscription is live, so one of the two always reaches
the other.

What `bgp-rib` publishes leaves it the same way in either process. In the
daemon it emits `bgp-rib/best-change`, `bgp-rib/replay-complete`,
`bgp-rib/flowspec-change`, `bgp-rib/validation-change` and the redistribution
batches on the daemon's
bus; forked, where `ConfigureEventBus` never runs, `runRIBPlugin` installs an
`sdkEventBus` whose `Emit` hands the JSON to the engine as `emit-event`, and
the engine decodes it into the event's registered type for its own
subscribers. A replay request on either hop (`bgp-rib/replay-request`,
`redistribute/replay-request`) reaches `bgp-rib` through its startup
subscriptions on both transports (`dispatchReplayRequest`), never through a
bus subscription.
The adapter splits oversized best-change, redistribution and validation batches
by the same encoded-frame bound and at most `ribevents.FrameEntriesMax`
entries per frame, preserving the original batch metadata and
entry order. One emission's chunks remain together, including during replay,
and each chunk has its own timeout, so only a dead engine connection reaches
it and a whole family is never cut off by its size. Ordinary small payloads
keep their single
marshal. Larger validation arrays encode each route once into bounded owning
strings. The SDK adapter encodes its whole typed batch once, then cuts only
between complete entries in the existing canonical array, retaining its
original metadata. Sizing never re-encodes or re-quotes whole payloads.
<!-- source: internal/component/bgp/plugins/rib/rib_event_sdk.go -- sdkEventBus, dispatchReplayRequest -->
<!-- source: internal/core/bgp/ribevents/validation.go -- NoteValidationGate, DecodeValidationGate, ValidationGate, RouteEligibleBatch -->
<!-- source: internal/core/bgp/ribevents/gate_remote.go -- EligibilityRequest, AnswerEligibility, RegisterGateDispatch, askGateOwner -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- eligibilityBatch, flowSpecRuleBatch -->
<!-- source: internal/component/bgp/plugins/rib/rib_validation.go -- candidateGate, replaySourceRefused, dropIneligible -->
<!-- source: internal/core/bgp/ribevents/flowspec.go -- FlowSpecRedirectRefusedBatch -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- announcedGateCommand, emitValidationGateEvent -->
<!-- source: internal/component/bgp/reactor/reactor_validation_gate.go -- subscribeValidationGate, dispatchGateCommand -->

`replayBestPaths` answers `bgp-rib/replay-request` under `bestChangeEmitMu`
held exclusive from `collectBestPaths` through the final emit. Concurrent
`publishBestChanges` calls take `bestChangeEmitMu` shared around
`ribevents.BestChange.Emit`, so a concurrent withdrawal cannot overtake a
replay add. After `replayBestPaths` emits every non-empty family batch with the
request's `ReplayID`, it emits `bgp-rib/replay-complete` with that same token,
even when the table is empty. If any `bgp-rib/best-change` emit fails during
that replay, `replayBestPaths` logs a warning with the token and withholds
`bgp-rib/replay-complete`.
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- RIBManager.replayBestPaths, publishBestChanges, bestChangeEmitMu -->
<!-- source: internal/core/bgp/ribevents/ribevents.go -- EventReplayComplete, ReplayComplete -->

### Mandatory FlowSpec authorization

FlowSpec feasibility is independent of optional RPKI validation. With nothing
written, `bgp-rib` receives `bgp:update` and `bgp:state` from every peer by its
registered participant defaults, including the unicast routes needed to
authorize rules. Enabling SAFI 133 or 134 activates the declared FlowSpec bus
requirement (`checkFlowSpecRequirements`): an operator's `bus` override that
cuts `bgp-rib` from receiving `bgp:update` or `bgp:state` on a peer is refused
at commit naming the completing bus line. The requirement neither adds
sent-UPDATE/refresh delivery nor takes ownership of a family's exporter replay.
A missing FlowSpec provider fails closed; disabling an RPKI validator does not
bypass this check.
<!-- source: internal/component/bgp/config/bus_requirements.go -- checkFlowSpecRequirements -->

The received rule remains in its peer's RIB while infeasible. Its destination
component must have a best covering unicast route in the same AFI. VPN FlowSpec
uses VPN unicast with the same Route Distinguisher, not global unicast or another
VPN. Authorization implements RFC 8955 Section 6 as replaced by RFC 9117
Section 4:

- The originators must match, using ORIGINATOR_ID when present and the peer
  transport address otherwise. A peer's BGP Identifier is not the fallback.
- An empty or confederation-only AS_PATH identifies a locally originated
  controller rule and permits the same-domain originator alternative by default.
  RFC 9117 Section 1 includes AS_CONFED_SET as well as AS_CONFED_SEQUENCE.
- For an external rule, the leftmost AS_SEQUENCE ASN must match the best covering
  unicast route's leftmost ASN. It need not match the route-server peer's ASN.
- A more-specific unicast route from another neighboring AS makes the rule
  infeasible.

A received rule that no packet can match (an ICMP type or code with a port, RFC
8955 Section 4.2, `flowspec.CheckMatchable`) is never feasible either. It stays
in its peer's RIB, as an unauthorized rule does, so it is neither installed nor
forwarded nor replayed, which is the "SHOULD NOT be propagated" of that section.
<!-- test: internal/component/bgp/plugins/rib/rib_flowspec_validation_test.go TestFlowSpecUnmatchableReceivedRuleIsNotPropagated -->

A feasible rule received from an EBGP peer whose redirect-to-IP community
(0x0800) names next hop X also gets the draft-simpson-idr-flowspec-redirect-02
Section 3 check. A session whose local AS is unknown counts as EBGP here, as it
does for authorization, so the check fails closed. Ze takes the longest unicast match for X in the rule's own
domain and X's address family. When the last AS of its AS_PATH, the origin AS,
is not the peer's AS, the redirect action is refused. No match, an AS_SET origin
and an empty path refuse too. "Last AS" is read as the origin because the
draft's authors restate the check in draft-ietf-idr-flowspec-redirect-ip-02 as
"the best matching route to X is not a BGP route with origin AS matching the
peer AS". FRR and BIRD do not implement this check. A refused rule stays
feasible. The verdict is per rule, because two rules of one flow-vpn UPDATE can
carry two Route Distinguishers and so two domains. The selected install loses
its 0x0800 values, and the snapshot records the refusal on the rule's own
verdict (`ribevents.FlowSpecRedirectRefused`, keyed by the rule and its received
generation). The forward rail's validation split (`forwardValidationWire`) asks
it for every announced rule and moves the refused rules into a copy of the
UPDATE with the received attributes. Every destination receives that copy
without any 0x0800 community and with the zero next-hop length
(`discardRedirectAction`), so the wire and the install agree rule by rule. The
split asks by the received generation, never by the forward cache id, so a
validation replay of the stored route carries the verdict too. FlowSpec never
takes the route-server fast rail (`sourceUsesCachedForward`). A change of the
verdict alone is a validation change, so the path is sent again. `flowspec-redirect-check { enabled false; }` at the
bgp, group or peer level turns the check off for a session. The peer's value
beats the group's, and the group's beats the bgp level's. When no level states
the leaf, the check runs.
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_redirect.go -- flowSpecRedirectRefused, parseFlowSpecRedirectConfig -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- forwardValidationWire, flowSpecSection -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- discardRedirectAction -->
<!-- test: internal/component/bgp/plugins/rib/rib_flowspec_validation_test.go TestFlowSpecRedirectToIPEBGPCheck -->
<!-- test: internal/component/bgp/plugins/rib/rib_flowspec_validation_test.go TestFlowSpecRedirectVPNVerdictPerRule -->
<!-- test: internal/component/bgp/plugins/rib/rib_flowspec_validation_test.go TestFlowSpecRedirectUnknownLocalASIsChecked -->
<!-- test: internal/component/bgp/reactor/forward_validation_test.go TestForwardValidationSplitsRedirectRefusedRules -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_refused_wire_test.go TestFlowSpecRedirectRefusedRouteServer -->
<!-- test: internal/component/bgp/reactor/flowspec_redirect_refused_wire_test.go TestFlowSpecRedirectRefusedReplay -->
<!-- test: test/plugin/flowspec-redirect-check-refused.ci -->
<!-- test: test/plugin/flowspec-redirect-check-disabled.ci -->

### SRv6 Service SID resolvability policy and metrics

`srv6-sid-resolvability { ignore true|false; family <name> { ignore true|false; } }`
is augmented onto `/bgp:bgp`, `/bgp:bgp/bgp:group`, `/bgp:bgp/bgp:peer`, and
`/bgp:bgp/bgp:group/bgp:peer` in `ze-rib.yang` with no YANG default on `ignore`
so inheritance works across scopes and omitting it everywhere enforces strict
RFC 9252 Sections 5 and 6 resolvability. `parseSRv6ResolvabilityConfig`
validates every scope (including empty groups, boolean coercion, and registered
address-family names via `parseFamily`) during `ConfigTx` verify without
mutating live RIB state, and resolves dynamic peer-group rules through
`configjson.LookupPeerConfig`. Effective precedence is strictly most-specific
wins: peer family > peer > group family > group > global `bgp` family > global
`bgp` > strict default (`false`).

`installConfig` publishes the parsed `srv6ResolvabilityConfig` through an
`atomic.Pointer` (`RIBManager.srv6ResolvabilityCfg`) so candidate gathering
(`candidateSRv6SIDResolved`) and `show rib bgp` (`entrySRv6SIDResolvedForShow`)
read rules lock-free. Whenever a commit or rollback changes the effective rules,
`installConfig` invokes `reselectAIGPRoutes` so retained Adj-RIB-In SRv6 routes
re-enter or leave best-path selection immediately without waiting for another
BGP UPDATE.

`SetMetricsRegistry` registers `ze_rib_srv6_sid_unresolvable_exclusions_total`
(CounterVec labeled by `family`), incremented via `incSRv6UnresolvableExclusions`
whenever `candidateSRv6SIDResolved` excludes a forwarding candidate for an
unresolvable SRv6 Service SID.
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- srv6-sid-resolvability-fields -->
<!-- source: internal/component/bgp/plugins/rib/rib_srv6_resolvability_config.go -- srv6ResolvabilityConfig, parseSRv6ResolvabilityConfig, srv6SIDResolvabilityIgnoredLocked, srv6SIDResolvabilityIgnoredWithGroup -->
<!-- source: internal/component/bgp/plugins/rib/config_tx.go -- parseRIBConfigSections, installConfig -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- SetMetricsRegistry -->
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- candidateSRv6SIDResolved, incSRv6UnresolvableExclusions -->

`reconcileFlowSpecs` recomputes authorization after received-route changes,
unicast best-path changes, validation changes, withdrawals and session removal.
It selects one eligible path per native FlowSpec NLRI with the ordinary BGP
comparison. ADD-PATH identifies received candidates but is not part of the rule
identity. Equivalent one- and two-octet length fields share a canonical native
key with the shortest length encoding. An immutable snapshot records each path's generation and feasibility,
and the selected path's action communities. Pool handles are released before
publication.
The advertised MP_REACH next-hop bytes are ignored for FlowSpec, including
self-address and non-address values; they do not drive next-hop eligibility or
interior-distance selection.

The selected state emits both the ordinary best-change notification and the
typed `ribevents.FlowSpecChanged` event. The latter owns the full encoded native
NLRI, without an ADD-PATH identifier, and the winning path's concatenated
eight-octet extended communities and twenty-octet IPv6 extended communities in
separate fields. A replacement changing either action attribute emits a new
install; loss of the winner emits a withdrawal unless another feasible path
wins. `ReplayRequest` also emits the selected actions. Changes and replay are
serialized without holding RIB locks during event delivery.

`RouteEligible` combines this mandatory gate with any optional validation gate.
`RoutePresent` preserves ADD-PATH ownership while an infeasible path is retained.
Route-server and reflector recovery fetch current attributes from
`LookupFlowSpecPath` and send them through the ordinary generation-sensitive
reactor gate. On every peer-up, route servers and reflectors enumerate these
authorized paths before End-of-RIB, whether optional Adj-RIB-In replay succeeds
or fails. Adj-RIB-In excludes FlowSpec copies from its ordinary store replay so
there is only one snapshot source. When Adj-RIB-In itself owns replay for a
peer, it fetches the mandatory RIB's authorized paths before reporting ready;
it stands down for a delegated owner, including the per-peer unheld-role
exception. Its bounded relay preserves source identity and generation and uses
the reactor's destination session, family and export checks. Route-server
snapshots carry every current path, including a generation received after the
destination's peer-up cut: the live forward carries no FlowSpec rule, and the
RIB's ValidationChange for that generation is not ordered against the route
server's peer-up, so it can be processed before the destination is a target.
A rule judged in that window can reach the destination twice as the same
announcement, never not at all. RS and RR also reject stale destination
replay generations.
<!-- test: internal/component/bgp/plugins/rs/server_validation_test.go TestPeerUpReplaysFlowSpecJudgedBeforeTheTargetWasUp -->
Retained attribute reconstruction includes the separately pooled Extended
Communities field. Authorization recovery therefore keeps a rule's traffic-rate
action rather than advertising the same NLRI as a no-action rule when the first
live forward preceded authorization.
<!-- source: internal/component/bgp/plugins/rib/storage/familyrib.go -- RouteEntry.ToWireBytes -->
<!-- test: internal/component/bgp/reactor/flowspec_rs_wire_test.go TestFlowSpecRouteServerOmitsNextHop -->
<!-- test: internal/component/bgp/reactor/flowspec_rs_replay_wire_test.go TestFlowSpecRouteServerReplayKeepsActions -->
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- reconcileFlowSpecs, flowSpecAuthorized, drainFlowSpecEvents -->
<!-- source: internal/core/bgp/ribevents/flowspec.go -- FlowSpecChanged, LookupFlowSpecPath, FlowSpecRoutes -->
<!-- source: internal/component/bgp/plugins/rs/server_validation.go -- processValidation, replayFlowSpecs -->
<!-- source: internal/component/bgp/plugins/rr/validation.go -- startValidation, relayValidationRule, replayFlowSpecs -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- handleStructuredState, handleState -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go -- replayFlowSpecsTo -->

### Who Reads a Best-Path Change

`publishBestChanges` (`rib_bestchange.go`) turns a best-path change into an
event, and sends it two ways. It emits the batch on `(bgp-rib, best-change)`,
which BMP Loc-RIB monitoring and flow export read. It also calls
`redistribute.EmitBestChange`, which converts the same batch into a
`redistevents.RouteChangeBatch` under the `bgp` protocol id. `system-rib` reads
neither: it takes the routes for the FIB from the changes of the Loc-RIB.

It is a method of `RIBManager`, and the batch names the network instance and the
table of that manager. Every election publishes through the manager that ran it, so
a reader can tell a change in a VRF from a change in the default instance.
<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- handleBestChange -->
<!-- source: internal/plugins/flowexport/enrichbgp.go -- applyBatch -->
<!-- source: internal/component/sysrib/route_view_worker_local.go -- newRouteViewLocalCapture -->
<!-- test: internal/component/bgp/plugins/rib/rib_publish_instance_test.go TestSourcePolicyChangeNamesItsInstance, TestRefreshSweepNamesItsInstance, TestAggregateNamesItsInstance, TestStaleCommandsNameTheirInstance -->

`publishBestChanges` is not the only caller of `EmitBestChange`. `replayRedistribute`
(`rib_bestchange.go`) answers a consumer that registered late: it walks the
whole best-path table with `collectBestPaths` and emits directly, carrying the
request's `ReplayID` so the orchestrator routes the answer to that one consumer.
A reader tracing where a redistributed route comes from has two entry points to
account for, not one.

That second call is the whole of BGP's redistribution source.
`redistribute { destination ospf { import bgp } }` moves a route because this
function ran.

So a Loc-RIB holding nothing is redistribution producing nothing. The Loc-RIB
holds a route only where a peer's config feeds it the UPDATE. That delivery is
derived from the rule rather than written by the operator. See
[API architecture](../api/architecture.md), "The Two Bindings Ze Derives".
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- publishBestChanges -->
<!-- source: internal/component/bgp/redistribute/producer.go -- EmitBestChange -->

### Aggregates

A configured `bgp aggregate` is recomputed after every election of a route more
specific than its prefix. The result is a route `bgp-rib` makes itself, so it is
in no Adj-RIB-In and has no best-path record.

A purge, such as the one a lost session starts, takes all of a source's routes
away and then elects the affected prefixes one at a time. Until it ends, the set
of contributors is incomplete. The aggregates it reaches are therefore marked and
each is recomputed once, at the end (`aggregateMarks`), so a prefix that another
peer still announces keeps its aggregate with no withdrawal between. A pass of
elections, after a routing change or for the prefixes of one received UPDATE,
recomputes each aggregate once too, at its end. It makes nobody else wait: UPDATEs
overlap all the time, and as purges they could postpone every aggregate for as
long as routes arrive. An election of another peer in the middle of such an
UPDATE can therefore still see a contributor missing, until the pass ends.

A recomputation reads the configured rule after it has the right to
publish, so one that waited behind a reload uses the new configuration.

One prefix has one aggregate. The host bits of an entry's prefix are dropped, so
two entries can name the same one, and that configuration is refused.
<!-- source: internal/component/bgp/plugins/rib/aggregate_marks.go -- beginAggregatePurge, beginAggregateReselection -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_change_test.go TestAggregateSurvivesWhileAnotherPeerStillContributes, TestAggregateRecomputationReadsTheConfigurationInForce, TestAggregateConfigWithOnePrefixTwiceIsRefused -->

The aggregate has three outputs.

| Output | What it holds |
|--------|---------------|
| Loc-RIB path | `RouteType` blackhole, the aggregate's NEXT_HOP, and an instance of its own beside the best path of the same prefix |
| Best-change event | The same route type and NEXT_HOP, live and in a replay |
| `update text` command per peer | The NEXT_HOP and attributes, and no trace of the discard |

RFC 9774 Section 6.3 has an aggregating router drop what the aggregate covers and
no more specific route does. The NEXT_HOP stays beside the discard because it is
what peers are told. A consumer that forwards MUST read the route type first:
`locrib` gives a discard no equal-cost member, and `system-rib` programs it
whether or not its next hop resolves.

An aggregate always has one origin AS, chosen without reading its contributors
(`aggregateOriginAS`): the AS that `brief-origin-as` names, or the local AS. RFC
9774 Section 6.1 requires a consistent origin of every operator who aggregates,
so the absent leaf gives one. With the local AS, the AS_PATH is empty in the RIB,
and the reactor adds the local AS toward an external peer as it does for any
route this router originates. A peer whose session replaces the local AS
(`replace-as`) sees the replacement as the origin. The empty AS_PATH does not
weaken the withholding below, which reads the contributors' paths and not the
aggregate's.

A configuration that can never form its aggregate is refused when it is parsed
(`refuseUnformableAggregate`): one with neither a local AS nor a
`brief-origin-as`, and one whose `aggregator` is true, the default, without both
a local AS and a router-id. A reason that depends on the routes, such as two
different MULTI_EXIT_DISC values, suppresses the aggregate while it lasts and is
logged once, when it starts or changes (`noteAggregateReason`).

The discard drops traffic only while the aggregate is the selected path of its
prefix. The path carries `LocalAggregate`, so the Loc-RIB selects no route BGP
learned for exactly that prefix, whatever its distance or MED (RFC 4632 Section
5.1 rule 2). A static, connected or IGP route for that prefix is ranked by its
configured distance, and with the default distances it wins and forwards. A
forked `bgp-rib` sends the same mark to the engine (`local-aggregate` in the
`route-install` entry), so both process layouts select alike.

Peers are told the same. An `update text` command returns to `bgp-rib` as an
admitted origin, which competes with the learned route for each peer
([Admitted scoped origins](#admitted-scoped-origins)). While the aggregate is
offered to a peer, the learned route of exactly its prefix is out of that
election, whatever `rib distance static` says. The learned route returns when
the aggregate goes, or when the writer refuses it for that peer.

A peer the aggregate is withheld from is not offered the learned route of that
prefix either, while the discard stands (`learnedHeldBackLocked`). It would be
the same announcement: a contributing AS would send this router traffic that
this router drops. A learned route sent earlier is withdrawn. A route the
operator originates for the prefix is still sent.

A peer that is owed the aggregate and was not sent it keeps the learned route,
because it is told nothing else (`aggregateUnsent`). The aggregate is offered to
it again, and the learned route stays until the aggregate is written:

| Why the peer was not sent it | When it is offered again |
|------------------------------|--------------------------|
| The announcement failed, for example because the peer did not answer in time | 30 seconds later, and again until it succeeds |
| The writer cannot send this route to this peer | When the peer's export policy changes, or the aggregate does |

A new session is sent every aggregate, whatever happened in the last one. The
retries have a worker of their own (`runAggregateRetries`), because an attempt
waits for the peer.
<!-- source: internal/component/bgp/plugins/rib/aggregate_retry.go -- announceAggregateToPeer, offerRefusedAggregates, runAggregateRetries -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_retry_test.go TestAggregateThatFailedToReachAPeerIsSentAgain, TestRefusedAggregateIsOfferedAgainAfterAPolicyChange, TestPeerKeepsTheLearnedRouteWhileItsAggregateIsOwed, TestPolicyChangeLeavesTheLearnedRouteOfARefusedAggregate -->
<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- originIsOwnAggregate -->
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- scopeOffersAggregateLocked, electOriginLocked -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_standing.go -- learnedHeldBackLocked, setAggregateStanding -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_change_test.go TestStandingAggregateHoldsBackTheLearnedRoute, TestPeerThatCannotTakeTheAggregateKeepsTheLearnedRoute -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_election_test.go TestAggregateIsSentOverTheLearnedRouteAtAnyStaticDistance, TestRefusedAggregateLeavesTheLearnedRouteInTheElection -->

A more specific route contributes only when its next hop still resolves with the
discard in place (`contributorsBesideDiscard`). Without that rule, a contributor
whose next hop resolves only through the default route would lose it to the
discard and leave the selection, the aggregate would go with it, and both would
come back, for ever. The question is the prospective next-hop read of
`igpcost`, asked of the engine when `bgp-rib` is forked, and it follows the whole
chain: when route B resolves through route C, and C through the default, neither
contributes. A routing change re-elects every stored route, and each election
recomputes the aggregate, so a contributor that resolves again counts again.
The question reads the next hop only. It does not read the SRv6 Service SID of a
contributor, so a SID that resolves only through a less specific route can still
make the aggregate come and go.

A route left out this way is lost while another contributor keeps the aggregate
up. Take the aggregate 10.0.0.0/8, a default route, and a route for 10.1.0.0/16
with the next hop 10.9.9.9 that only the default covers. Alone, 10.1.0.0/16
stays and there is no aggregate. Once 10.2.0.0/16 contributes with a next hop
outside 10.0.0.0/8, the discard is installed, 10.9.9.9 no longer resolves, and
10.1.0.0/16 is not selected. A route for the next hop itself, such as 10.9.9.0/24,
keeps both.
<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- contributorsBesideDiscard, aggregateDiscardPath -->
<!-- source: internal/component/bgp/plugins/rib/rib_remote.go -- insertLocRIBInstance, removeLocRIBInstance -->
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_next_hop_test.go TestAggregateLeavesOutAContributorItsDiscardWouldStrand, TestAggregateLeavesOutAChainThatEndsInItsDiscard, TestAggregateStandsOnAnIndependentContributor, TestForkedAggregateInstallsItsDiscardInTheEngine -->
<!-- test: internal/core/rib/locrib/local_aggregate_test.go TestLocalAggregateIsSelectedOverItsSourcesRoutes -->

RFC 9774 Section 6.2 withholds the aggregate from the contributing ASes. Ze
counts every AS of every contributor's AS_PATH, in an AS_SEQUENCE or an AS_SET,
and the AS of the external peer the contributor came from. That is what the
AS_SET of the aggregate held before RFC 9774 removed it, and Appendix C gives
the AS_PATH loop that AS_SET caused as the protection to replace. The neighbor is
counted apart because a route server may leave its own AS out. Internal peers are
never withheld from. A peer's AS comes from its state event, since a peer that
sent no route can still be in a contributing AS.

`aggregateHolders` names the peers that were sent each aggregate and not yet
withdrawn from. A withdrawal goes to exactly those, whether or not their session
is up: the engine keeps an announcement for its peer and sends it again when the
peer returns, so a withdrawal that skipped a down peer would leave the old route
there. The set of contributing ASes can change while the route does not. Then
the Loc-RIB and the event hear nothing, and only the peers whose answer changed
are sent a command.

Only internal peers are told the MED of an aggregate. It is the one the
contributors carry, set by a neighboring AS, and RFC 4271 Section 5.1.4 keeps
such a MED from other neighboring ASes.

When an aggregate goes, the peers are told first and the discard is removed
after. In the other order, traffic a peer still sends would follow a less
specific route. Once 10 seconds have passed, the discard goes before the next
peer is told. One peer can take 10 seconds itself, so the discard stays at most
about 20. The learned route of the prefix is offered again when the discard goes,
so a peer that has one is without a route for the prefix in between. When `bgp-rib` stops, the discard stays
in the Loc-RIB with the routes it learned, and the next `bgp-rib` of the process
removes it as it attaches and forms its own (`removeLeftAggregates`). It
leaves a stale discard alone: that one is of the last run of Ze, a planned restart
put it back, and it goes when BGP has selected its routes again.
<!-- source: internal/component/bgp/plugins/rib/aggregate_peers.go -- aggregateAnnounceCommandFor -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_change_test.go TestAggregateMEDIsSentToInternalPeersAlone, TestAggregateIsWithdrawnFromPeersBeforeItsDiscardGoes, TestSlowPeersCannotKeepTheDiscard, TestDiscardLeftByAnEarlierRIBIsRemovedAtStart, TestRetainedDiscardOutlivesTheStartOfTheRIB -->

Two kinds of peer are never owed an aggregate, neither when it changes nor when
the peer comes up (`takesAggregates`): one with `rib from disable`, and one whose
session was up when `bgp-rib` attached to it as an observer only, because
`bgp-rib` has no authority to send there. One that still holds an aggregate from
an earlier session is withdrawn from at the next change. `clear bgp rib in` keeps
both facts, because the session that stated them stays up. Any other peer that was
already up when `bgp-rib` attached to it is sent the aggregates then. A peer removed from the configuration is dropped from every prefix's
holders with no withdrawal, because the engine drops its routes with it.
<!-- test: internal/component/bgp/plugins/rib/aggregate_lifecycle_test.go TestAggregateIsSentToAPeerThatWasUpBeforeTheRIBAttached, TestAggregateForgetsARemovedPeer, TestAggregateConfigThatCanNeverFormIsRefused, TestAggregateLogsAReasonOnce, TestForkedAggregateIsSelectedOverTheLearnedRoute -->
<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- aggregateOriginAS, aggregateBriefASPath, recomputeAggregateRule, publishAggregateRoute, aggregateBestChange, withdrawAggregateRoute -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- announceASPathASNs -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- secondaryPrependAS -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_origin_test.go TestAggregateOriginIsTheLocalASWhoeverContributes, TestAggregateWithNoKnownOriginASIsNotCreated -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_peers.go -- aggregateContributingASes, externalNeighborAS, takesAggregates, aggregateSends, replayAggregateToPeer -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_receivers_test.go TestAggregateChangeIsSentOnlyToPeersThatTakeRoutes, TestAggregateChangeWithdrawsFromAPeerThatNoLongerTakesRoutes -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_discard_test.go TestAggregateIsADiscardRouteOnThisRouter -->
<!-- test: internal/component/bgp/plugins/rib/aggregate_peers_test.go TestAggregateIsWithheldFromEveryContributingAS, TestAggregateIsWithdrawnFromAPeerThatIsDown -->

### Retained selection for ordinary advertisement

The RIB also captures its current learned winners as immutable native route
values. `checkRouteBestChange` prepares each value while its winning candidate
still retains the received entry and labels. It commits the value under the
same selection shard that records the winner. The FlowSpec authorization pass
captures its own winner before releasing its retained entry. Neither path runs
another election or reads the route again after releasing that entry.

The snapshot owns its attributes, next hop and NLRI independently of received
pool storage. Its native advertisement NLRI without the source ADD-PATH prefix
is kept separately from the received path framing. Path identifier zero remains
an ADD-PATH identifier when the framing says so. CIDR routes use their prefix as
the internal key; other families use their registered native identity, so VPN
and EVPN routes sharing an IP portion remain distinct.

Each changed selection gets a positive revision from one manager-wide clock.
An identical receipt or a losing candidate does not advance it. A change to the
stored source-policy epoch or stale treatment does: those facts belong to the
captured revision even when the monitoring best-path record stays equal. The
mark-stale command re-runs the existing election after releasing the peer lock,
so an LLGR transition updates the selected value without another UPDATE from the
source. A stale level changes the treatment only when the old or the new level
is `storage.DepreferenceThreshold` or above. An ordinary graceful restart mark
(level 1) changes nothing a neighbor receives, so it advances no revision: RFC
4271 Section 9.2 says a speaker SHOULD NOT advertise again a route it already
advertised unchanged.
An old snapshot is never restamped or mutated.

Label comparison uses owned label values rather than a released pool handle:
the production pool can reuse a numeric slot for a different label stack.
Capture borrows the winner's already resolved values for comparison and owns
a copy only when the selection changes. The same resolved values reach
`recoveryCandidateWithLabels`, so wire reconstruction does not decode the
label pool again. Legacy recovery callers retain `recoveryCandidate`, which
resolves their labels and delegates to that shared reconstruction.

The capture retains current selections only. Removing an unsent route releases
its current record; reappearance uses a newer revision without a historical
per-key counter or tombstone. A failed extraction or exhausted revision clock
refuses the snapshot explicitly instead of presenting an old table as current.
The selection shard or FlowSpec lock precedes the capture mutex; code holding
that mutex takes no selection or peer lock and calls no engine operation.

An extraction failure or exhausted revision clock latches the original cause.
The RIB declares `bgp-rib-selected-output` at Stage 1 and answers that runtime
doctor check in its own process, so a forked RIB reads the same state as an
internal one. The finding and report-bus event use
`doctor-bgp-selected-output`, which the RIB registers as an event code from
its `init()` so the daemon accepts its `report-issue` raises and clears. The
Stage 1 doctor declaration does not replace that event registration. The
capture failure gives the restart command for the configured instance.
Before an instance name is acknowledged, the repair is
`ze request restart`. Capture cannot resume from an incomplete snapshot, so
the failure remains visible until the deciding process restarts.

Source-lease failures are scoped to the affected source. They appear beside
capture failures in the same runtime doctor check and under the same declared
code, with a separate report-bus subject for each source. They do not invalidate
healthy captured selections or other sources. Failed releases remain pending;
the RIB's one lease worker retries them and clears the source warning only after
settlement. A later successful acquisition or retention clears its admission
failure. Permanent source removal discards its admission failure after purge;
an unsettled release still remains owed. Only acknowledged warnings awaiting
their clear survive after the underlying source state has gone.

A synchronous source-policy phase and stale purge settle only their source's
explicit receipt list, including its pending final releases. They do not retry
or join another source's failed release. The background lease worker retains
the global retry scan. These source selectors, failures and reports are keyed
by the captured Peer owner, so one configured source does not settle another
source's receipts at the same address. Release authority remains the
authenticated process incarnation and exact receipt ID.

A withdrawal election keeps the departed peer slot until its synchronous
Loc-RIB removal finishes. A concurrent DOWN can therefore join that original
writer after its final best record has left the table.
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- checkRouteBestChange, purgeBestPrevForOwner -->

The deciding process owns its received stores and their pooled references even
when it runs inside the daemon. SDK event delivery drains before shutdown;
shutdown then closes new timer and intake admission, cancels and joins its
AIGP, metric and compaction workers and every scheduled GR callback, and joins
selected and recovery writers. It releases received stores, sent inventory and
source-policy undo references only after those readers finish. A replaced GR
timer remains counted until its callback finishes, even though the current GR
map no longer names it. The source-lease worker stops before local references
are released: a closed plugin connection cannot issue a new release RPC.
Engine generation cleanup revokes that ended owner's authority and clears its
report-bus warnings; local shutdown releases only the plugin's own references.
Refused late intake and mark-stale commands return before registering any
reconciliation, so they cannot repopulate the selected capture. Source warning
admission also closes before teardown, and shutdown joins reports already
admitted before releasing local state. Another RIB manager's pooled route and
source references survive this owner's shutdown.
<!-- source: internal/component/bgp/plugins/rib/rib_source_shutdown.go -- shutdownReceivedSources, startRIBWorkers, stopGRExpiryLocked -->
<!-- source: internal/component/plugin/server/dispatch.go -- cleanupProcess -->

The selection, purge and FlowSpec return paths report only after releasing
their locks. A healthy election reads one atomic reporting flag. A failed
capture has at most one report request in flight, bounded to five seconds;
an unacknowledged request stays owed and retries at most once per report-bus
window. An acknowledged raise is sent once. Doctor reads the failure without
mutating or re-reporting it.

The private ordinary-output dispatcher holds the current desired selections
and each admitted destination Session's acknowledged output and single bounded
batch. A chosen batch owns arrays sized to that batch, rather than views into
the remaining pending population. Request and widest-response sizes come from
the RPC envelope definitions; immutable capture values cache the steady,
initial and absence item budgets before publication. Choosing a batch does not
marshal the remaining table while holding the publication mutex.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_batch.go -- newSelectedScopedRoute, pack -->
<!-- source: pkg/plugin/rpc/selected.go -- SelectRoutesExchangeSizes, SelectRoutesItemSizes -->

Capture failure is published into the dispatcher's current-selection answer
and completion barriers in the same transition. A previously acknowledged
route cannot remain an authorized answer after its newer capture failed.
An empty source-receipt set has no affected destination, but does not hide a
failed selection publication.

Destination output and diagnostics have separate lifetimes. Ending a Session
joins its worker and releases its route projections even when a warning clear
fails. One dispatcher-owned reporter reconciles one aggregate warning under a
fixed subject; the runtime doctor check reads current failed destinations and
their causes. Normal queued or in-flight output is visible through the neutral
`selected-output` status projection rather than a fabricated doctor failure.
The reporter retains only the current aggregate, its acknowledged value and
one uncertain outcome, never an ended-Session ledger. A failed report may have
applied without an answer, so a later healthy aggregate still clears that
possible warning. Process generation cleanup owns the final report clear.
Every attempted raise starts a `rpc.ReportRaiseWindow` interval, including a
successful refresh of the aggregate warning. Changes during that interval
coalesce to the latest current cause; an unchanged acknowledged cause needs no
refresh. Clearing a recovered warning is immediate and does not renew the raise
allowance. A failed clear retries after one second. Thus this one finding cannot
consume the plugin's shared raise quota as destinations change, while doctor
continues to show their current causes.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_diagnostic.go -- run -->

The dispatcher admits ordinary destinations from authenticated public state;
its event-settlement callback joins their queued and in-flight output. The
ordinary routing workflow still requires the release spec's remaining refresh
and origin/source lifecycle integration. Current peer metadata cannot authorize
an older retained path. Existing route-server and reflector recovery continues
to use its own candidate population.

<!-- source: internal/component/bgp/plugins/rib/rib_advertise_capture.go -- advertiseState, advertiseSnapshot, prepareAdvertise, commitAdvertise, removeAdvertise, reelectAdvertiseStale -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- checkRouteBestChange, withdrawIfUnheld -->
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- reconcileFlowSpecs -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- markStaleCommand -->
<!-- source: internal/component/bgp/plugins/rib/rib_advertise_diagnostic.go -- advertiseDoctorDeclaration, advertiseDoctorCheck, reportAdvertiseAfterElection, reportAdvertiseIssue -->
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoveryCandidate, recoveryCandidateWithLabels -->

### Generic `Store[T]` and bestPrev Consolidation

The BART-vs-map dispatch is factored into `storage.Store[T]` (a generic
NLRI-keyed store). `FamilyRIB` is one user; the best-path change tracker
(`rib_bestchange.go`) is the other. `FamilyRIB` is single-mode (mode fixed at
peer-OPEN time from negotiated ADD-PATH capability). Best-path tracking is
cross-peer and per PREFIX: a CIDR family's `bestPrevStore` holds one
BART-backed `*Store[bestPrevRecord]` with one record per prefix, whatever the
ADD-PATH mode of the sessions that carry it. The record packs the winner and
names the path that won by its received path id and ADD-PATH flag, which is
what the published best-change carries.

Candidates for a CIDR prefix are gathered by prefix:
`PeerRIB.AppendPrefixPathsRetained` appends every stored path, one per path id
under ADD-PATH, into a caller-owned slice backed by a stack array. It retains
the entry and label handles under the storage lock. Gathering transfers those
references into candidates; rejected paths call `PrefixPath.Release`.
A peer is never asked with another session's wire key, because a key framed for
ADD-PATH reads as a different prefix in a peer stored without it. Winner metadata
comes from the retained candidate revision, not a second lookup. RFC 8277
Section 3.1 makes two paths of one ADD-PATH session comparable, so the path id
names a path and never
partitions the election. Two paths that tie on every RFC 4271 step are ordered
by the lowest path id, a Ze tie-break rather than RFC text.
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- AppendPrefixPathsRetained, AppendKeyPathsRetained -->
<!-- source: internal/component/bgp/plugins/rib/storage/familyrib.go -- PrefixPath.Release -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- gatherPrefixCandidatesLocked, releaseCandidates -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- checkRouteBestChange -->

A changed winner reserves a peer-address interner reference before releasing
`peerMu`. Successful insertion transfers it to the stored `bestPrev` record;
failed next-hop or metric admission releases it. This makes DOWN fence an
admitted first publication even when the peer has no prior winning record.
Replacement or removal releases the old record's reference; a same-best
decision acquires none. Peer purge pins the slot across its shard scan and
releases each removed record separately. A same-address replacement in an
already-scanned shard therefore retains its identity; only the final record,
publication, or scan release returns the slot to the free list.
A replacement in a shard still to be scanned is
re-elected before Loc-RIB removal, without an intermediate withdrawal.
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- checkRouteBestChange, internPeer, retainPeer, releasePeer, purgeBestPrevForPeer, emitPurgedWithdraws -->

The Loc-RIB mirror writes one BGP path per prefix under Instance 0
(`bgpLocRIBInstance`): the RFC 4271 decision is already made here, and a second
BGP path in the Loc-RIB would be ranked by distance and metric alone. When
multipath elects two or more equal-cost paths (`maximum-paths >= 2`),
`bestPrevStore` records the sibling set beside the winner under the same shard
lock (`siblings` for CIDR prefixes, `opaqueSiblings` for non-CIDR routes; both
maps stay `nil` at `maximum-paths 1` and unchanged elections write and allocate
nothing). Each sibling entry carries its peer's interner slot (acquired before
`peerMu` is released, just like the winner), path ID and ADD-PATH flag, and for
non-CIDR routes its received wire route. When an election cannot be recorded
because an interner table is full (`doctor-bgp-best-change-untracked`), the
shard marks the route unrecorded (`unrecorded` / `opaqueUnrecorded`) until the
next recorded election or until no candidate remains.

A peer going down drops the records its paths won and removes the departed peer
from any route where it was a multipath sibling (`purgeBestPrevForPeer` /
`purgeBestPrevSlot`), releasing every sibling peer-slot reference and queueing
each affected route for re-election. `emitPurgedWithdraws` then re-elects each
of those routes from the paths that remain before it publishes anything: a
route with a survivor goes to it in one Update and never leaves the Loc-RIB (a
departed sibling's stale next hop leaves the Loc-RIB immediately while the
surviving winner stays), and only a route left with no candidate is withdrawn.
Each route is published as soon as its election answers, one batch per route.
The check that no best is recorded for a withdrawn route and its removal from
the Loc-RIB run under one hold of the bestPrev shard lock (`withdrawIfUnheld`),
the lock an UPDATE's election records and mirrors under, so a best a concurrent
UPDATE elects for the route is never removed behind it.

The purge deletes the best record, so the election that follows sees no previous
best. It proves nothing about what was sent before. The withdrawal of what the
departed route gave to others therefore starts without that record: from the L3VPN
controller for a VPN route it exported or imported (`withdrawIfUnheldLocked`,
`captureL3VPNSnapshotLocked`), and from the instances that import it
(`captureLeakSnapshot`). This holds for a route left with no candidate, and for one
that falls back to a route its instance imports itself. A withdrawal of something that
was never sent does nothing.
<!-- test: internal/component/bgp/plugins/rib/rib_l3vpn_down_test.go TestL3VPNCustomerDownWithdrawsItsVPNRoute, TestL3VPNProviderDownRemovesItsImports, TestL3VPNDownAnnouncesTheRemainingPath, TestL3VPNCustomerDownFallsBackToAnotherInstance -->
<!-- test: internal/component/bgp/plugins/rib/vrf_leak_test.go TestVRFLeakSessionEndFallsBackToALeak, TestVRFLeakReachesTheTargetsOfAnInstanceThatCameBack -->

Other non-CIDR families take the same opaque-map backend `FamilyRIB` does, for the
same reason: its NLRI leads with a label stack and a Route Distinguisher, or
with a route type, so `store.NLRIToPrefix` names no `netip.Prefix` for it. The
key is the route key: the wire bytes without the ADD-PATH path identifier, less
every field the family's registered key operation (`nlrisplit.GetPrefixKey`)
says does not identify the route (`storage.RouteKey`). A VPN route loses its
label stack, an EVPN route its labels, ESI and gateway, so two PEs announcing
one RD and prefix under two labels are two paths of one route (RFC 8277
Section 3.1), a relabel replaces the route (Section 2.5), and a withdrawal whose
label field is the Compatibility value is read with the withdrawal framing
(`FamilyRIB.Withdraw`, Section 2.4). The election that follows reads it the
same way: `checkRouteBestChange` computes the route key once, with the framing
the NLRI arrived in, and that one key gathers the candidates
(`gatherKeyCandidates`) and finds the stored best, so a withdrawal from one PE
promotes the other PE's path whatever its Compatibility field holds. The wire route each path was received with,
labels included, is kept beside the key (`FamilyRIB.wire`, only for a route
whose key differs from it), and every walk, `PrefixPath.Route`,
`Candidate.Route` and the stored best (`opaqueBestPrev`) read the labels from
there. Under
ADD-PATH `FamilyRIB` keeps a `pathSet` per route key (`opaqueMulti`), as it does
per CIDR prefix, so the path identifier names a path of the route and never a
second route (RFC 7911 Section 2). `PeerRIB.AppendKeyPathsRetained` hands every
retained path of the key to `gatherKeyCandidatesLocked`, which asks every peer
by the route key, so the paths of one ADD-PATH session and the same route from
a session without ADD-PATH meet in one election. Callers MUST release each
retained path after its last read or transfer its handles to another owner.
A walk hands each path back framed as its session sent it. In `FamilyRIB`, a FlowSpec key uses the shortest length field,
so both framings of one rule share one stored route (`storage.RouteKey`), and
`storage.IsCIDRFamily` is the one predicate both stores partition by. Such a
route is published on `(bgp-rib, best-change)` through
`ribevents.BestChangeEntry.NLRI`, the winner's own wire NLRI with `AddPath` and
`PathID` saying how it is framed, with a zero `Prefix`, and it is NOT mirrored
into the unified Loc-RIB: that store is `netip.Prefix`-keyed down to sysrib's
FIB arbitration, two Route Distinguishers share one IP prefix, and ze has no
VRF to install them into.

The `maprib` build tag degrades `Store[T]` to map-only storage for both
backends; `FamilyRIB` retains its two build-tagged files
(`familyrib_bart.go`, `familyrib_map.go`) wrapping the corresponding
`Store[T]` variant.
<!-- source: internal/core/rib/store/store_bart.go -- Store[T] default BART+map dispatch -->
<!-- source: internal/core/rib/store/store_map.go -- Store[T] map-only under maprib -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- bestPrevStore picks BART or opaque map per family -->
<!-- source: internal/component/bgp/plugins/rib/storage/familyrib_opaque.go -- opaqueRouteKey, RouteKey, routeNLRI, appendKeyPathsRetained -->
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- AppendKeyPathsRetained -->
<!-- source: internal/core/bgp/nlri/nlrisplit/prefix_key.go -- GetPrefixKey -->

`bestPathRecord` is a named `uint64` -- four 16-bit fields (MetricIdx,
PeerIdx, NextHopIdx, Flags bit 0 = isEBGP) packed into one scalar. The
three index fields resolve through a shared `bestPrevInterner` on the
RIBManager (one interner across every family's `bestPrevStore`), which
dedupes captured `(peer owner, peer address)` pairs, next-hops, and received MED/AIGP tuples to dense uint16
indices. The hot-path same-best check compares that `uint64`, the path
identifier, and the winner's attribute fingerprint
(`storage.RouteEntry.AttrFingerprint`, an FNV-1a hash of the received
attribute bytes) that `bestPrevRecord` keeps beside it. Without the
fingerprint, a re-announcement that changed only an attribute (a COMMUNITY,
a LOCAL_PREF) under the same winner published no best change, and BMP's
Loc-RIB kept the old set. A pool handle cannot stand in for the fingerprint:
handles are reused once released, and the record holds no reference. A zero
fingerprint means "not known" and never compares equal, so the change is
published. A community attached to a stored route in place extends its fingerprint
(`RouteEntry.NoteAttachedCommunity`): a fresh UPDATE with the original bytes still
replaces the route, and the mark or the election that finds the changed set again
publishes nothing (RFC 4271 Section 9.2). The record is 24 bytes per
prefix. Emission resolves indices back to their original values via reverse
tables. BART fringe nodes are opaque to GC because the stored value
carries no pointers -- the motivation for the pack is cutting GC scan
time at 1M-prefix scale.

Two configured peers may share an address. Their winning records retain distinct
owner slots, and the same-best check compares the captured owner as well as the
address and route attributes. After all protocol criteria and the path identifier
tie, the lower stable owner resolves the remaining tie. This final step is Ze's
deterministic choice. An exact-owner purge removes only that owner's records;
the deliberate address-wide purge used by a peer selector visits every matching
owner. Each scan pins its slots until its last shard, so a removed winner's slot
cannot be reused beneath another scan or a surviving sibling record.
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- bestPathRecord uint64 + bestPrevInterner, bestPrevRecord, sameAttributeSet -->


### ADD-PATH Support (RFC 7911)

When ADD-PATH is negotiated, path ID is part of prefix identity:

```
Without ADD-PATH:
  [prefix-len:1][prefix-bytes:0-4]

With ADD-PATH:
  [path-id:4][prefix-len:1][prefix-bytes:0-4]

The path-id + prefix together form the unique key of a stored path.
Same IP prefix with different path-ids = different paths of one prefix,
compared in one best-path election (RFC 8277 Section 3.1).
```

Each path of a labeled unicast (SAFI 4) prefix holds its own MPLS label handle,
in its `pathEntry` beside the `RouteEntry`. RFC 8277 Section 2.5 binds a label
per path: an UPDATE for the same path id replaces that path's binding.
`pathSet.upsert` keeps the old handle until `setLabels` replaces and releases
it, so a concurrent election cannot see an unbound path between insert and
rebind. An UPDATE or withdrawal for another path id leaves it in place.
Without ADD-PATH the family keeps one handle per prefix in
a parallel trie. Removing the route releases its binding with it, so no caller
removes a label alone.

A withdrawal frames its NLRI as `[Length][Compatibility(3)][Prefix]` (RFC 8277
Section 2.4), never as a label stack: the 0x800000 the RFC recommends has its S
bit clear, and the announcement's walk to the bottom of the stack would read past
the NLRI. Every RIB withdrawal path splits with `nlrisplit.SplitWithdrawn`, and
`LabeledWithdrawnPrefix` skips the three octets whatever they hold, so the
withdrawal reaches the prefix the route was stored under.
<!-- source: internal/component/bgp/plugins/rib/storage/pathset.go -- pathEntry, upsert, setLabels, remove -->
<!-- source: internal/component/bgp/plugins/rib/storage/familyrib.go -- SetLabels, LookupLabels, Withdraw, LabeledWithdrawnPrefix -->
<!-- source: internal/core/bgp/nlri/nlrisplit/nlrisplit.go -- SplitWithdrawn -->

See `DirectNLRISet.nlriLen()` for parsing implementation.

### Reverse Index

For efficient prefix lookup and withdrawal:

```go
// Insert adds NLRI to RIB, managing pool refcount internally.
// Caller passes raw attr bytes, RIB manages all pool references.
// Key invariant: each unique attrHandle in r.entries has exactly ONE pool ref.
func (r *FamilyRIB) Insert(attrBytes []byte, nlri []byte) {
    h := pool.Attrs.Intern(attrBytes)  // refcount++ (1 for new, +1 for existing)

    // Check reverse index for implicit withdraw
    nlriKey := string(nlri)  // NLRI bytes as key (includes path-id if ADD-PATH)
    if oldHandle, exists := r.prefixIndex[nlriKey]; exists {
        if oldHandle != h {
            // Implicit withdraw: remove from old attr set
            r.removeFromSet(oldHandle, nlri)
        } else {
            // Same prefix, same attrs → no-op (route refresh)
            pool.Attrs.Release(h)  // Undo Intern's ref
            return
        }
    }

    // Add to forward index
    set, exists := r.entries[h]
    if exists {
        pool.Attrs.Release(h)  // Already own a ref for this attr set
    } else {
        // New attr set in RIB - keep the ref from Intern()
        set = NewNLRISet(r.family, r.addPath)
        r.entries[h] = set
    }
    set.Add(nlri)

    // Update reverse index
    r.prefixIndex[nlriKey] = h
}

// Lookup by prefix
func (r *FamilyRIB) Lookup(nlri []byte) (pool.Handle, bool) {
    handle, exists := r.prefixIndex[string(nlri)]
    return handle, exists
}

// Remove removes NLRI from RIB, releasing pool ref when attr set empty.
func (r *FamilyRIB) Remove(nlri []byte) bool {
    nlriKey := string(nlri)
    h, exists := r.prefixIndex[nlriKey]
    if !exists {
        return false
    }

    set := r.entries[h]
    set.Remove(nlri)
    delete(r.prefixIndex, nlriKey)

    // Last NLRI removed → release RIB's ref to attrs
    if set.Len() == 0 {
        set.Release()              // Release NLRI handles if pooled
        delete(r.entries, h)
        pool.Attrs.Release(h)      // Release RIB's single ref
    }
    return true
}
```

### NLRISet Interface

```go
// NLRISet stores NLRIs for one attribute set
type NLRISet interface {
    // Add appends NLRI to the set
    Add(nlri []byte)

    // Remove removes NLRI from the set, returns true if found
    Remove(nlri []byte) bool

    // Contains checks if NLRI exists
    Contains(nlri []byte) bool

    // Iterate calls fn for each NLRI (wire bytes)
    Iterate(fn func(nlri []byte) bool)

    // Len returns number of NLRIs
    Len() int

    // Release frees any pool handles (no-op for direct)
    Release()
}
```

### DirectNLRISet (IPv4 Unicast/Multicast)

```go
// DirectNLRISet stores small NLRIs as concatenated wire bytes
// Used for IPv4 where NLRI (1-5 bytes) < handle overhead
type DirectNLRISet struct {
    data    []byte     // Concatenated wire-format NLRIs
    count   int        // Number of NLRIs (avoid re-parsing for Len())
    family  FamilyKey  // AFI + SAFI
    addPath bool       // If true, NLRIs have 4-byte path-id prefix
}

// nlriLen returns the wire length of an NLRI at offset
func (s *DirectNLRISet) nlriLen(offset int) int {
    if offset >= len(s.data) {
        return 0
    }
    if s.addPath {
        // ADD-PATH: [path-id:4][prefix-len:1][prefix-bytes]
        if offset+4 >= len(s.data) {
            return 0
        }
        prefixLen := s.data[offset+4]
        return 4 + 1 + (int(prefixLen)+7)/8
    }
    // Standard: [prefix-len:1][prefix-bytes]
    prefixLen := s.data[offset]
    return 1 + (int(prefixLen)+7)/8
}

func (s *DirectNLRISet) Add(nlri []byte) {
    s.data = append(s.data, nlri...)
    s.count++
}

func (s *DirectNLRISet) Remove(nlri []byte) bool {
    offset := 0
    for offset < len(s.data) {
        length := s.nlriLen(offset)
        if length == 0 {
            break
        }
        if bytes.Equal(s.data[offset:offset+length], nlri) {
            // Found - remove by shifting remaining data
            copy(s.data[offset:], s.data[offset+length:])
            s.data = s.data[:len(s.data)-length]
            s.count--
            return true
        }
        offset += length
    }
    return false
}

func (s *DirectNLRISet) Contains(nlri []byte) bool {
    offset := 0
    for offset < len(s.data) {
        length := s.nlriLen(offset)
        if length == 0 {
            break
        }
        if bytes.Equal(s.data[offset:offset+length], nlri) {
            return true
        }
        offset += length
    }
    return false
}

func (s *DirectNLRISet) Iterate(fn func(nlri []byte) bool) {
    offset := 0
    for offset < len(s.data) {
        length := s.nlriLen(offset)
        if length == 0 {
            break
        }
        if !fn(s.data[offset : offset+length]) {
            return
        }
        offset += length
    }
}

func (s *DirectNLRISet) Len() int {
    return s.count
}

func (s *DirectNLRISet) Release() {} // No-op, GC handles data
```

### PooledNLRISet (IPv6, VPN, EVPN, FlowSpec)

```go
// PooledNLRISet stores large NLRIs as pool handles
// Used for IPv6+ where NLRI > handle size (4 bytes)
type PooledNLRISet struct {
    handles []pool.Handle
    family  FamilyKey  // AFI + SAFI
    addPath bool       // If true, NLRIs have 4-byte path-id prefix
}

func (s *PooledNLRISet) Add(nlri []byte) {
    h := pool.NLRIs.Intern(nlri)
    s.handles = append(s.handles, h)
}

func (s *PooledNLRISet) Remove(nlri []byte) bool {
    // Lookup without modifying refcount
    targetHandle, exists := pool.NLRIs.Lookup(nlri)
    if !exists {
        return false
    }

    for i, h := range s.handles {
        if h == targetHandle {
            // Found - remove by swap with last
            pool.NLRIs.Release(h)  // Release our ref
            s.handles[i] = s.handles[len(s.handles)-1]
            s.handles = s.handles[:len(s.handles)-1]
            return true
        }
    }
    return false
}

func (s *PooledNLRISet) Contains(nlri []byte) bool {
    // Lookup without modifying refcount
    targetHandle, exists := pool.NLRIs.Lookup(nlri)
    if !exists {
        return false
    }

    for _, h := range s.handles {
        if h == targetHandle {
            return true
        }
    }
    return false
}

func (s *PooledNLRISet) Iterate(fn func(nlri []byte) bool) {
    for _, h := range s.handles {
        if !fn(pool.NLRIs.Get(h)) {
            return
        }
    }
}

func (s *PooledNLRISet) Len() int {
    return len(s.handles)
}

func (s *PooledNLRISet) Release() {
    for _, h := range s.handles {
        pool.NLRIs.Release(h)
    }
    s.handles = nil
}
```

### Factory

```go
// NewNLRISet creates appropriate implementation for family
func NewNLRISet(family FamilyKey, addPath bool) NLRISet {
    if shouldPoolNLRI(family.AFI, family.SAFI) {
        return &PooledNLRISet{fam: family, addPath: addPath}
    }
    return &DirectNLRISet{fam: family, addPath: addPath}
}
```

### Why Key by Attributes?

1. **Deduplication:** Many routes share same AS_PATH, communities, etc.
2. **Efficient lookup:** Find all routes with same attributes
3. **UPDATE building:** Group routes by attrs for efficient encoding

### Route Change Time

Each stored route holds the time its stored attributes last changed, so a
reader can ask how long a route has been stable. `show rib bgp` answers it as
the `age` member of a received row, and the looking glass shows that age.

**Design:** `ChangedAt storage.RouteTime` on `RouteEntry`: per-route metadata
like `StaleLevel`, never pooled. A `RouteTime` is one reading of the RIB's route
clock: the whole seconds elapsed since the epoch the RIB took when it started,
plus one, in four bytes.

| Choice | Reason |
|--------|--------|
| Seconds since the RIB's own start, not since the Unix epoch | An age is a difference of two readings. Readings of one process's monotonic clock do not move when the wall clock is stepped, so an NTP correction never makes a route older or younger |
| Plus one | Zero stays free. The zero value is `RouteTimeUnrecorded`: the route was stored without a reading. `RouteTime.AgeAt` answers no age for it, and the row then writes `age` as `null`, where a zero would read as "changed this second" |
| One-second resolution, four bytes | A looking glass shows ages in seconds, and four bytes hold 136 years of uptime. A reading the type cannot hold is `RouteTimeUnrecorded`, never a wrapped small number |
| Nothing is persisted | A reading means nothing outside the process that took it. After a restart every route is relearned and is new |

**When it is written.** Only when a route's stored attributes change: on its
first insert and on an announcement whose attributes differ. A re-announcement
with equal attributes keeps the stored reading, on every insert path, because
the equal branches write the stored entry back and copy only the received
identity onto it. The test is the one that already decides a no-op: the
attribute fingerprint and length, then `entriesEqual` on the parsed handles. A
route refresh therefore leaves every stable route's age growing. A new label
stack under equal attributes does not move the time either, and neither does an
in-place change through `ModifyFamilyEntry` (a stale mark, the received
identity).

| Insert path | Where the reading comes from |
|-------------|------------------------------|
| Received UPDATE, attributes parsed once (`handleReceivedStructured`) | One reading for the UPDATE, set on the parsed entry and stored by `InsertEntry` for each NLRI, ADD-PATH and non-CIDR families included, and by `insertLabeledEntry` for labeled unicast |
| Received UPDATE, attributes not parsed once | The same reading, handed to `PeerRIB.InsertAt`. `insertLabeled`, the labeled form of this fallback, reads the clock itself for each route: it already parses the attributes for each route |
| JSON event path (`insertPoolNLRIs`) | One reading for each NLRI section of the event |
| `request bgp rib inject` (`injectRoute`) | One reading for the command, handed to `PeerRIB.InsertAt` |
| An injected wire UPDATE (`handleInjectWireRoute`) | One reading for the UPDATE |
| `PeerRIB.Insert` and `FamilyRIB.Insert` | None: the route is stored with `RouteTimeUnrecorded`. No shipped caller uses them |

**The clock.** `RIBManager.routeClock` wraps an `internal/core/clock` clock and
the epoch it read when `newRIBManager` built it, so a test hands the RIB a clock
it moves. The handlers read it once per received message, never per route,
apart from the fallback the table names. A `RIBManager` built without
`newRIBManager` holds no clock: every reading is `RouteTimeUnrecorded` and its
routes have no age.

**Best-path selection never reads it.** `extractCandidate` does not copy the
time into a `Candidate`: an age is information about a route, never a reason to
prefer it.

**Cost.** The four bytes fill padding the record already had, between its three
one-byte fields and the message ID. The record is expected to stay 64 bytes, to
be confirmed by `TestRouteEntrySize`, which also pins the field's offset.
`RouteEntry.Clone` copies the time, so a retained or cloned route keeps its age.

<!-- source: internal/component/bgp/plugins/rib/storage/routetime.go -- RouteTime, RouteTimeUnrecorded, RouteTimeSince, RouteTime.AgeAt -->
<!-- source: internal/component/bgp/plugins/rib/storage/routeentry.go -- RouteEntry, RouteEntry.Clone -->
<!-- source: internal/component/bgp/plugins/rib/storage/familyrib.go -- FamilyRIB.InsertAt, FamilyRIB.InsertEntry, entriesEqual -->
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- PeerRIB.InsertAt, PeerRIB.InsertEntry -->
<!-- source: internal/component/bgp/plugins/rib/rib_route_age.go -- routeClock, newRouteClock -->
<!-- source: internal/component/bgp/plugins/rib/rib_structured.go -- handleReceivedStructured, insertLabeled -->

### Stale Route Tracking (Graceful Restart)

RFC 4724 requires the Receiving Speaker to mark routes as stale when a GR-capable peer
drops, retain them during the restart window, and selectively purge only stale routes
when EOR arrives — preserving fresh routes received during the GR window.

**Design:** `StaleLevel uint8` on `RouteEntry` — per-route metadata, NOT a pooled attribute.
Stale state is not shared via dedup because each route instance has independent stale status.
Level 0 means fresh (not stale). Plugins define non-zero levels and pass them via RIB commands.
`DepreferenceThreshold` (default 2) is the level at which best-path deprioritizes routes.
`ReceivedLLGRStale bool` sits beside it: the GR plugin's ingress step writes
`meta["stale"] = 2` for a route received carrying LLGR_STALE from a neighbor Ze sent
the LLGR Capability to (RFC 9494 Section 4.3), the reactor puts that metadata on the
received event, and `handleReceivedStructured` writes the flag on every insert of the
route, the no-op branches included, so it follows the latest UPDATE. No stale
operation below reads or writes it. `storage.AdvertisedStaleLevel` combines the two
into the higher one, and both readers call it: `extractCandidate` for best path, and
the Adj-RIB-Out rails (peer-up replay, resend, route refresh) for the `meta["stale"]`
they send. An Adj-RIB-Out copy holds no received flag of its own. `sentSourceState`
reads the flag from the source's current path by add-path mode and path identifier,
whatever its MsgID, in the same lookup that tells the peer-up replay whether the
copy is still current.

<!-- source: internal/component/bgp/plugins/rib/storage/routeentry.go — StaleLevelFresh, DepreferenceThreshold, AdvertisedStaleLevel -->
<!-- source: internal/component/bgp/plugins/rib/sent_owner.go — sentSourceState, replayStaleLevel -->

| Operation | Method | Scope |
|-----------|--------|-------|
| Mark stale | `FamilyRIB.MarkStale(level)` | All routes in one family at given level |
| Purge stale | `FamilyRIB.PurgeStale()` | Only stale routes (level > 0) in one family |
| Stale count | `FamilyRIB.StaleCount()` | Count stale routes (level > 0) |
| Implicit unstale | `FamilyRIB.Insert()` | New entry always has `StaleLevel = 0` |

<!-- source: internal/component/bgp/plugins/rib/storage/familyrib.go — FamilyRIB stale methods -->

`PeerRIB` provides aggregate methods: `MarkAllStale`, `PurgeFamilyStale`, `PurgeAllStale`, `StaleCount`.

**RIB commands:** `request bgp rib mark-stale <peer> <restart-time> [<level> [<family>]]` and
`request bgp rib purge-stale <peer> [<family> [<level>]]`. The level is the lowest
one the purge removes, 1 when absent. The engine names 2 when only the Long-Lived
Graceful Restart period of the family is over, so routes in the Restart Time stay.
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- purgeStaleCommand -->
The operator commands above address every owner at the address. The GR plugin
uses `request bgp rib source mark-stale` to name one connection. Level 1 marks a
route stale. Level 2 lowers its preference during Long-Lived Graceful Restart.
At level 2 the plugin supplies the family and its `long-lived-remaining`
duration in nanoseconds. The RIB anchors that remaining duration to its own
monotonic clock and expires each family at that deadline across every retained
connection, even if the GR plugin has stopped. It never purges a fresh replacement.
On a consecutive restart the RIB transfers surviving families' deadlines
when it accepts the retention, before the new connection's marks. At each
deadline it removes the expired input of every retained connection and
arms the next timer before waiting for withdrawals to complete. A per-family
`purge-stale` also removes that family from `familyExpiry`, recomputes
`ExpiresAt`, and re-arms the cycle timer. A family still in conventional GR
keeps its own Restart Time plus five seconds until the session is back. At the
return the GR plugin sends `mark-stale` again for each such family, with
`end-of-rib-wait` as the time. From then on the family keeps its stale routes for
that time plus five seconds, counted from the return. The mark reaches only routes
of the original connection, so a route the peer sent again stays fresh, and
`stale-at` keeps the time of the loss.

`request bgp rib attach-community` and `request bgp rib source attach-community`
attach a community to stale routes and to their sent copies, and skip fresh
ones. LLGR_STALE (`ffff0006`) also raises both to `DepreferenceThreshold`,
because RFC 9494 Section 4.3 makes a route least preferred "upon attaching the
LLGR_STALE community itself". Any other community leaves the stale level as it
was, so a level 1 route tagged with `65000:100` still competes normally in best
path.
<!-- source: internal/component/bgp/plugins/rib/rib_commands_community.go -- attachCommunityCommand, isLLGRStaleCommunity -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- attachPhysicalSourceCommunityCommand -->
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- attachSentSourceCommunityLocked -->
<!-- test: internal/component/bgp/plugins/rib/rfc9494_attach_community_level_test.go TestAttachCommunityDepreferencesOnlyLLGRStale -->

Both forms of `mark-stale` and `attach-community` also reach the pending
desired store: a route export policy withdrew from a neighbor takes the level
and the community its sent copies take, on the export input its restore sends.
The source forms match the exact owner and connection. The operator forms match
every connection of each owner at the address. Attaching skips a fresh
entry. An entry that cannot take the community keeps its input and level and is
counted with the sent copies in the refusal. A restore that needs `renew` takes
the route from the exporting process, whose copy lacks the community, so the
reactor gives the export chain the requested stale level and `llgr-egress` adds
LLGR_STALE.
<!-- source: internal/component/bgp/plugins/rib/rib_replay_pending.go -- eachPendingOwnerLocked, eachPendingSourceLocked, markPendingSourceStaleLocked, attachPendingSourceCommunityLocked, markPendingOwnerStaleLocked, attachPendingOwnerCommunityLocked -->
<!-- test: internal/component/bgp/plugins/rib/rfc9494_pending_desired_operator_test.go TestOperatorMarkReachesPolicyWithheldRoute -->
<!-- source: internal/component/bgp/reactor/replay_transition.go -- handleReplayRenew -->
<!-- test: internal/component/bgp/plugins/rib/rfc9494_pending_desired_llgr_test.go TestPendingDesiredRestoreDuringLLGRCarriesLLGRStale -->
<!-- test: internal/component/bgp/reactor/replay_renew_stale_level_test.go TestReplayRenewCarriesStaleLevel -->

When the GR plugin stops during the handoff, DOWN removes fresh routes of
the lost connection that the plugin never marked. A level 1 mark with zero
Restart Time has a five-second safety margin if its LLGR mark never arrives,
including when the peer held zero routes at DOWN.
The safety timer also clears the cycle five seconds after its last deadline if
no release arrived. The RIB discards the cycle when the peer goes down without
retention.

The commands do not go through the RIB's event queue. `retain-routes`, `purge-stale`,
`release-routes`, `delete-with-community` and `readvertise` of `request bgp rib source` declare
`after-queued-events`, so the engine sends them once the RIB has handled the UPDATEs
queued before them. `mark-stale` and `attach-community` remove nothing and do not wait.
The RIB's own timers, the reactor's `purge-retained` and the operator commands do not
wait either, so they can still overtake a queued UPDATE.

#### Resending a long-lived stale route once

After the marks of a long-lived period, `bgp-gr` sends `request bgp rib source
readvertise owner <id> connection <id> family <afi/safi>` for each marked connection.
RFC 9494 Section 4.2 asks for the resend. RFC 4271 Section 9.2 says that an unchanged
route should not be sent again, so the command sends the marked copies and nothing else.

| Neighbor | What it gets |
|----------|--------------|
| Ordinary (`bgp-rib` chooses its routes) | Nothing from this command: the mark itself elected again (`reelectAdvertiseStale`) |
| Every other neighbor that is up, but the source | Each copy that the marks of that connection reach, once, in a transaction of its own, with no BoRR and no EoRR |

The offer states the highest of the level of the copy, the level of the stored route, and
level 2 for a route received with LLGR_STALE, because a copy recorded just after the mark
still reads level 0. It also carries `replay-leave-to-election`, so the engine can leave
the route to an election ([update-building](../update-building.md#shared-ownership-admission)).

A route is settled when it was written or withdrawn, was left to an election, or has no
copy any more. One that a newer change overtook is offered again each second, after every
other route had its turn. Any other refusal fails that route alone. The command has 30
seconds, and one route 10: a neighbor that does not take a route in that time is left. The
error counts the routes and names each neighbor, with `clear bgp rib out` or `clear bgp
rib out-excluding-owner` as the repair. A session that ended is no failure.
<!-- source: internal/component/bgp/plugins/rib/rib_source_readvertise.go -- readvertisePhysicalSourceCommand, readvertiseTo, readvertiseRoute -->
<!-- source: internal/component/bgp/plugins/gr/gr_consecutive.go -- readvertiseLLGR -->
<!-- test: internal/component/bgp/plugins/rib/rfc7313_rib_source_readvertise_test.go TestResendGoesOnAfterRouteLeftToElection, TestSourceReadvertiseStatesHighestLevel -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_commands.go -- sourceCommandDecls -->
<!-- source: internal/component/plugin/dispatch/command.go -- routeToProcessWithEvents -->

`peerGRState.source` says who opened a cycle, and so which purge ends it:

| Purge | A cycle `bgp-gr` opened (`source` set) | A cycle an operator's `mark-stale` opened (`source` nil) |
|-------|----------------------------------------|---------------------------------|
| `purge-stale` (operator) | Kept, even empty. `bgp-gr` ends it at End-of-RIB or at its timer, and its commands are refused for a cycle that is gone | Ends with the last stale path, even with no Adj-RIB-In |
| `purge-retained <peer>` (engine) | Ends | Ends |
| `purge-retained <peer> <family> [<level>]` (engine) | Kept in the Restart Time. In the long-lived period the family loses its deadline, and the cycle ends when no family has one and no path is stale | Ends with the last stale path |

The hidden command `request bgp rib purge-retained`
(`ribevents.PurgeRetainedCommand`) is what the reactor sends for a retention it
ended, after `bgp-gr` dropped its part. It deletes what `purge-stale` deletes
(`purgeStaleRoutes`). An operator who types it is refused, with
`request bgp rib purge-stale` as the fix.
<!-- source: internal/component/bgp/plugins/rib/rib_purge_retained.go -- purgeRetainedCommand, endOperatorCycleLocked, endRetainedCycleLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- purgeStaleRoutes -->
<!-- test: internal/component/bgp/plugins/rib/rib_purge_retained_test.go TestOperatorPurgeKeepsTheCycleOfTheGRPlugin, TestOperatorPurgeEndsAnOperatorCycle, TestRetainedPurgeEndsTheCycle, TestRetainedPurgeOfOneFamily, TestPurgeRetainedIsInternal -->

The hidden command `request bgp rib query-retained <peer>`
(`ribevents.QueryRetainedCommand`) reads that state and changes nothing. The reactor
sends it before it removes an idle dynamic member
(`docs/architecture/behavior/peer-lifecycle.md`, "How long an idle dynamic member
stays"). It answers `{"stale-routes": N}` over every owner at the address,
the sum of their `PeerRIB.StaleCount`. The count is present even for an
unknown address (zero). A RIB that is stopping refuses the question.
`StaleCount` visits each route of those owners under `peerMu`, held for reading, and
builds no row. An operator who types the command is refused, with `show rib bgp |
received | status` as the fix.
<!-- source: internal/core/bgp/ribevents/replay.go -- QueryRetainedCommand, RetainedAnswer -->
<!-- source: internal/component/bgp/plugins/rib/rib_query_retained.go -- queryRetainedCommand, retainedAtAddress -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- init (RegisterInternalOnlyCommand) -->
<!-- test: internal/component/bgp/plugins/rib/rib_query_retained_test.go TestQueryRetainedAnswersWhatAnAddressRetains, TestQueryRetainedRefusesWhatItCannotAnswer, TestQueryRetainedIsInternal -->

The words these handlers read by position are declared as the leaves of each
command's node in `ze-rib-cmd.yang`, in the order the handler reads them:
`inject`, `withdraw peer`, `mark-stale`, `purge-stale`, `release-routes`,
`attach-community <peer> <family> <community-hex>`, `delete-with-community`
(the same three), `withdraw protocol <protocol> <peer-key>` and
`withdraw router <protocol> <router>` under `request bgp rib`, and `replay
peer <peer> [<from-index> [<max-msg-id>]]`, `accept-routes`, `reject-routes`,
`revalidate <family> <prefix>` and `enable-validation [refresh] [timeout
<seconds>]` under `request bgp adj-rib-in`. The dispatcher judges every word
against them and refuses one left over before the plugin is asked. A proxy in
`bgp/plugins/cmd/rib` forwards each, handing the plugin the bound values in the
handler's order, so a value typed after its leaf's keyword (`mark-stale peer
192.0.2.1 restart-time 60`) reaches the handler in its place.

<!-- source: internal/component/bgp/plugins/rib/rib_commands.go — markStaleCommand, registerCommunityCommands -->
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go — positionalCommands, positionalArgs, forwardPositional -->

**Show output:** `show rib bgp | received` includes `"stale": true` and
`"stale-level": N` on stale routes (omitted when level is 0), and
`show rib bgp | best` the same two on the row of a stale best path. Both are
BGP's own route facts, so they sit under the row's `attributes`, beside the
peer, the direction and the path attributes: the top level of a `show rib` row
holds the fourteen core keys every protocol writes and nothing else.
<!-- source: internal/component/bgp/plugins/rib/rib_attr_format.go — writeStaleFact -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_row.go — routeRowAttributes -->

`show rib bgp | status` includes the aggregate `stale-routes` count and
`gr-state` row array with `owner`, `address`, `stale-at`, and `expires-at`
absolute times. A peer has a row from `mark-stale` on: between `retain-routes`
and `mark-stale` its routes are held and no restart time is known yet.
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go — grStateRowsLocked -->

---

## Update → RIB Flow

The RIB decomposes incoming Updates, interns components, and can reconstruct pooled Updates.

### Decomposition and Interning

```
┌─────────────────────────────────────────────────────────────────────────┐
│  RECEIVE                                                                 │
│                                                                         │
│  conn.Read(buf) ──► Parse UPDATE ──► Temporary access to parts         │
│                          │                                              │
│                    [withdrawn][attrs][nlri][mp_reach][mp_unreach]       │
└─────────────────────────────────────────────────────────────────────────┘
                           │
                           ▼
┌─────────────────────────────────────────────────────────────────────────┐
│  INTERN INTO GLOBAL POOL                                                 │
│                                                                         │
│  attrs bytes ──► pool.Attrs.Intern() ──► attrHandle                    │
│                                              │                          │
│  (Same attrs from any peer = same handle)    │                          │
│                                              ▼                          │
│  nlri bytes ──► RIB.Insert(attrHandle, nlri)                           │
│                       │                                                 │
│                 ┌─────┴─────┐                                          │
│                 │           │                                          │
│           IPv4: direct   IPv6+: pool.NLRIs.Intern()                    │
└─────────────────────────────────────────────────────────────────────────┘
                           │
                           ▼
┌─────────────────────────────────────────────────────────────────────────┐
│  STORE IN PER-PEER RIB                                                  │
│                                                                         │
│  PeerRIB[family].entries[attrHandle] ──► NLRISet                       │
│  PeerRIB[family].prefixIndex[nlri] ──► attrHandle                      │
│                                                                         │
│  (Each peer has own RIB, but handles point to shared pool)              │
└─────────────────────────────────────────────────────────────────────────┘
```

### Reconstructing Update from Pool

When we need an Update interface from stored data, PooledUpdate is constructed
from RIB entries. See "PooledUpdate (RIB Mode)" section for struct definition
and "PooledUpdate Methods" section for accessor implementations.

**Note:** Family information is stored in NLRISet, not in PooledUpdate directly.

### Processing Flow Summary

```go
func (peer *Peer) processUpdate(buf []byte) error {
    // 1. Parse into temporary accessors
    wdLen := binary.BigEndian.Uint16(buf[0:2])
    // ... derive all parts
    attrBytes := buf[attrStart:attrEnd]

    // 2. Process withdrawals (no pool interaction)
    for each withdrawn nlri {
        peer.rib.Remove(family, nlri)
    }

    // 3. Store announcements - RIB manages pool refs internally
    for each announced nlri {
        peer.rib.Insert(family, attrBytes, nlri)  // RIB calls Intern()
    }

    // 4. Original buffer can be reused immediately
    return nil
}
```

**Key:** Caller never touches pool directly for RIB operations. RIB.Insert() takes raw bytes, handles all refcounting.

### Lifecycle Management

RIB manages pool handle lifecycle. See "Reverse Index" section above for full Insert/Remove implementations.

**Key invariant:** Each unique `attrHandle` in `r.entries` has exactly ONE pool reference, regardless of how many NLRIs share those attributes.

### Reference Counting Flow

```
┌─────────────────────────────────────────────────────────────────────────┐
│  INSERT (first NLRI for new attr set)                                    │
│                                                                         │
│  RIB.Insert(attrBytes, nlri)                                            │
│        │                                                                │
│        ├──► pool.Intern(attrBytes) ──► handle (refcount = 1)           │
│        │                                                                │
│        ├──► entries[handle] not found                                   │
│        │        └──► keep the ref, create new NLRISet                  │
│        │                                                                │
│        └──► set.Add(nlri), prefixIndex[nlri] = handle                  │
└─────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────┐
│  INSERT (additional NLRI for existing attr set)                          │
│                                                                         │
│  RIB.Insert(attrBytes, nlri)                                            │
│        │                                                                │
│        ├──► pool.Intern(attrBytes) ──► same handle (refcount = 2)      │
│        │                                                                │
│        ├──► entries[handle] found                                       │
│        │        └──► pool.Release(handle) ──► refcount = 1             │
│        │                                                                │
│        └──► set.Add(nlri), prefixIndex[nlri] = handle                  │
└─────────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────────┐
│  REMOVE (last NLRI for attr set)                                         │
│                                                                         │
│  RIB.Remove(nlri)                                                       │
│        │                                                                │
│        ├──► handle = prefixIndex[nlri]                                  │
│        ├──► set.Remove(nlri)                                            │
│        │                                                                │
│        └──► set.Len() == 0                                              │
│                  ├──► set.Release() (NLRI handles if pooled)            │
│                  ├──► delete(entries, handle)                           │
│                  └──► pool.Release(handle) ──► refcount = 0 ──► freed  │
└─────────────────────────────────────────────────────────────────────────┘
```

**RIB owns the lifecycle.** Callers pass bytes, never handles. Pool refcount matches RIB entries exactly.
<!-- source: internal/component/bgp/attrpool/pool.go -- Intern, Release refcounting -->

### Reading the RIB for an Answer

A show command walks the RIB and writes what it finds to a socket. Two locks are
in play and neither one covers what a reader needs for the whole walk.

| Lock | What it protects |
|------|------------------|
| `RIBManager.peerMu` | the peer-keyed maps, and nothing inside a `PeerRIB` |
| `PeerRIB.mu` | that peer's routes, including the pool handles each entry holds |

`PeerRIB.Lookup` returns a COPY of the entry and gives its lock back, so the
handles in that copy are safe to HOLD and unsafe to READ once the lock is gone:
`FamilyRIB.Remove` releases them under `PeerRIB.mu` alone, a released slot goes
on its shard free list, and a release build re-interns that slot with other
bytes. A reader that dereferences one afterwards reads another route's
attributes rather than an error.

**`PeerRIB.LookupRetained` is the read for a walk that must not hold a lock.** It
takes a reference to the entry's handles inside the read lock, so the caller
dereferences them with no lock held, and the caller MUST call `Release` on the
entry exactly once.

The best-path walk is built on it. `newBestSource` reads BGP's recorded
selections without re-running elections during the walk: Phase 1 collects
unique BGP routes under `peerMu.RLock` and releases it, Phase 2 reads each
route's recorded winner and multipath siblings from its `bestPrev` shard with
no `peerMu` or `PeerRIB` lock held (or from the lock-free `flowSpecState.best`
snapshot for FlowSpec), and Phase 3 resolves each member's `PeerRIB` under
`peerMu.RLock` (preserving `pathID` and `addPath` on the item and gathering
candidates only for `| reason`). Both `bestPipeline` and `bestPathRows` never
hold `peerMu` across a `bestPrev` shard read or across a socket write. If a
route is marked unrecorded because an interner table was full, `| best` emits a
rejected row naming the route under `doctor-bgp-best-change-untracked` rather
than silently omitting it. Under RFC 4724 selection deferral, `bestPrev` holds
no winners yet, so both `| received` and `| best` answer nothing selected until
deferral releases. `bestSource.Next` retains each item's entry when the item is
pulled and gives the reference back on the next pull, so no socket write
happens while any lock is held.

**The reference covers the item last handed over and nothing else.** A pipeline
stage that HOLDS items past the pull that produced them is outside that cover
and takes a reference of its own. `last N` is that stage: it drains the whole
walk into a ring of N and emits from the ring afterwards, so without one, every
row `show rib bgp | best | last N` produced but the final one would be encoded from
a released slot. `applyBestStages` is where the ring is given its reference and
where the release it owes is returned to the caller.

`show rib bgp` holds `peerMu.RLock` only to build its sources
(`newShowSource`). Each source then materializes one peer at a time: the
adj-rib-in half retains every entry it buffers inside the PeerRIB walk, and the
adj-rib-out half takes `peerMu` again for each peer. No lock is held while a row
is serialized or yielded.

**A received row says whether its path is selected and whether it won.** While
buffering a peer's routes, `inboundSource` computes each non-CIDR route's
canonical route key (`routeIdentity`, dropping path IDs and labels). After the
walk has given the `PeerRIB` lock back, `markBestFacts` looks every buffered
row up: CIDR and non-CIDR routes in `bestPrev` under one hold of the owning
shard's read lock (`selectionFactOf`), and FlowSpec rules in the immutable
`flowSpecState.best` snapshot with no lock (`flowSpecSelectionFact`). The
lookup MUST run with no other lock held, because an election takes the shard
lock before `peerMu` and the `PeerRIB` lock; a lookup made inside the walk, or
under `peerMu`, would wait behind a queued writer that is itself waiting on the
election.

For every family:
- The recorded winner carries `selected: true`, `attributes.best: true`, and
  `ecmp-paths` equal to the recorded set size when `>= 2` (else `null`).
- Each recorded multipath sibling carries `selected: true`,
  `attributes.best: false`, and `ecmp-paths` equal to the recorded set size.
- Every other received or candidate path carries `selected: false`,
  `attributes.best: false`, and `ecmp-paths: null`.
- A route whose election could not be recorded (interner full) or whose wire
  NLRI yields no route key carries `selected: null`, `ecmp-paths: null`, and
  omits `attributes.best`, never claiming `false`.
- A protocol RIB's injected rows (such as `bmp`) carry `table: null`,
  `selected: false`, `attributes.best: false`, `hidden: false`,
  `hidden-reason: null`, and `ecmp-paths: null`, because their routes never
  enter BGP's decision process.
- Sent (`| advertised`) rows read `selected` directly from
  `ribOutEntry.Selected` (`true` on selected paths, `false` on direct/local
  rows sent outside the election) and carry no `attributes.best`.

**A received row says how long ago its route changed.** After the same walk,
`markReadAt` stamps the buffered rows with one reading of the route clock, and
`writeRouteAge` writes `age`: a JSON number, the whole seconds from the route's
`ChangedAt` to that reading. The reading is taken after the walk, so it is
never earlier than a time one of the walked entries holds. A row whose
route holds no reading writes `age` as `null`, and so do sent rows: an
Adj-RIB-Out copy keeps no time.

**A best row writes `age` as `null`**, in the walk `show rib bgp | best`
answers with and in the document a short walk collapses to alike. The RIB
records when the winning route's attributes last changed. It does not record
when that route became the best one: a route unchanged for a week becomes best
the second a better one is withdrawn. One `age` on a best row would be read as
the time the path has been best, which the RIB cannot state, so
`bestSource.Next` takes no reading of the route clock and the row keeps the
`null` every core key it holds no value for is written as. The age of the
winning route is on its received row.

**Every BGP row is one row.** Received, advertised, sent-received, candidates,
`| best` and an injected protocol's rows are all written by `showRow`: the
fourteen core keys of a `show rib` row, a key BGP holds no value for written
`null` (`interface`, `distance` and `route-type` always), and BGP's own facts
under `attributes` (including `path-id` and `add-path` on ADD-PATH rows, while
core `prefix` carries the bare route without `[pathID=N]` so two paths of one
prefix count as one in `prefixes-total`). `| best` answers one row per member
path of BGP's recorded selection, the winner and each multipath sibling in
decision-process order, all `selected`, each carrying the set's size in
`ecmp-paths`, and `best` under `attributes` true on the winner alone. A
received row excluded from selection carries `hidden: true` and the exact
exclusion in `hidden-reason` (`markHiddenFacts`: `validation-ineligible`,
`import-policy-denied`, `srv6-sid-invalid`, `next-hop-self`,
`next-hop-unresolvable`, or `srv6-sid-unresolvable`). The streamed walk and the
match stage both encode through `showRow`, so `| match` searches what the
answer shows, and a walk that ends inside the buffering window collapses to the
same rows. bgp-rib writes no envelope counter: `show rib`'s provider-answer
finisher derives them from the rows.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_row.go -- showRow, routeRowAttributes, routeRowWriter, streamRows -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_best.go -- newBestSource, bestRecordedEntry, bestFault -->
<!-- source: internal/component/bgp/plugins/rib/rib_route_age.go -- markReadAt, writeRouteAge, rowKeyAge -->
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- LookupRetained -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_best.go -- bestPipeline, bestPathRows, bestSource, applyBestStages -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline.go -- showPipeline, newShowSource, inboundSource, lastFilter -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_bestfact.go -- markBestFacts, markHiddenFacts, selectionFactOf, lookupRecordedSelection, writeBestFact -->

The route reads on `show rib bgp` (including `| best` and `show rib <protocol>`)
build their stages from the declared pipe operations. The engine sends those
operations in `ExecuteCommandInput.Pipe` on DirectBridge and the forked
transport, and handlers read no selection from arguments. A scope is taken at
any position before the terminal. A second scope is refused naming both, and
`| limit protocol` refuses a scope.

A selection word typed as an argument is refused by the argument validator
before the plugin runs. Any other leftover word is refused by the plugin with
the pipe form as the fix. The `json` word the RIB once took as a terminal is
gone: `| json` is the engine format over the bare answer. Invalid operations
produce an error verdict before the route walk starts.

The `| limit regexp <pattern>` operation uses a bounded RE2 expression over
decimal ASNs. `| cidr-only` selects IPv4 unicast prefixes with non-classful
lengths. `| candidates` reads retained post-import paths and locally originated
contributions. A local contribution names its destination and original receipt,
because the same prefix can originate under different destination policies. The
pipeline can apply its exact or covering lookup to both sources.

`| limit community-list` and `| limit as-path-list` run the policy lists'
match conditions against the retained attributes. They use the installed policy
configuration, default to the candidate scope, and also accept `received`. An
unknown or wrong-type list name fails before the walk. The conditions read
attributes without applying policy actions or incrementing policy counters.

Combining `| limit exact <prefix>` or `| limit covering <address>` with
`| recursive` (or `| depth 2`) attaches route provenance through the same trie
walk. For an address it shows the longest matching prefix in each selected
family, with all its paths. It reports the learned-path comparison, the
advertisement destinations at prefix level, and the original source identity
when known.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_candidates.go -- newCandidateTableSource -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_detail.go -- enrichRouteProvenance, detailPath -->

RIB status (`show rib bgp | status`) reports accepted and sent path counts as
`in` and `out` in row arrays. The BGP summary asks for distinct
`accepted-prefixes` and `sent-prefixes` as well. These count one destination
per family even when it has multiple ADD-PATH paths. Ordinary status polling
skips the outbound destination walk. The `route-counts-by-owner` array
distinguishes configured sessions sharing an address (`owner`, `address`,
`peer`). The `route-counts` array sums counts per `address`.

`| status` and `| summary` report both directions, so a line that names no
scope counts the received and the advertised routes, whether the figures come
from the table sizes or, on a line narrowed by more than the family, from a
walk. The `received` default of the row and `| count` reads does not apply to
them: it would write `routes-out` as 0 for routes that were sent. The figures
`show bgp peer | limit name <name>` shows come from such a line. A scope
the line names is kept, and so is the received walk of `| limit exact`,
`covering` and `longest-match`, which reads no advertised route.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_status.go -- countSelectedRoutes, statusScope -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- statusWithPrefixCounts -->
<!-- source: internal/component/bgp/plugins/rib/rib_status_counts.go -- ribStatusCounts, encodeAddressRows, encodeOwnerRows, outDestinationCount -->
The refusal preserves the parser's reason and names a valid count command, in the
pipe form, to start from. A JSON object containing an
`error` member is not a successful route answer. Terminal failures, such as an
oversized graph, use the same refusal path.
<!-- source: internal/component/bgp/plugins/rib/rib_topology.go -- refusePipeline, commandAnswer -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- registerPipelineCommand, refuseRouteReadArguments, refuseUndeclaredOperation -->
<!-- source: internal/component/bgp/plugins/rib/rib_inject.go -- showProtocolPipeline, refuseProtocolScope -->

### The covering read

`show rib bgp | limit covering <address> | received` answers every received route whose
prefix contains one IPv4 or IPv6 address: within each peer the most specific
prefix first, across the peer's families (two families holding a prefix of one
length answer it in family order), with every ADD-PATH path of each prefix. It is
the read a looking glass needs when a user types a host address, and it must
not cost a full-table scan, because that endpoint is public.

The read follows the trie, never the table. `store.Store.Covering` walks the
BART nodes on the path from the root to the address (`bart.Table.Supernets`),
so its cost follows the address length, at most one entry per prefix length,
whatever the table holds. `FamilyRIB.iterateCovering` runs it over `direct`, or
over `multi` with every path of each `pathSet`. `PeerRIB.IterateCovering`
runs it, under the PeerRIB read lock, when the peer holds one CIDR family of
the address's IP version. When it holds several (unicast with multicast or
labeled unicast), each family's walk would order only its own prefixes, so
`PeerRIB.IterateCovering` asks each prefix length from the longest down of
every family in family order (`FamilyRIB.iterateExact`): a length names the
one prefix of it that contains the address, so the read stays bounded by the
address length. A non-CIDR family holds no prefix to
contain an address and contributes nothing. The `maprib` build has no trie, so
its `Store.Covering` scans the map and sorts the matches; the cost bound belongs
to the default backend.

`covering` is a source selector, like `peer`, and not a filter stage:
`parsePipelineOperations` reads the address once into a `receivedWalk`, and the
received sources (`inboundSource`, and `protocolInboundSource` for
`show rib <protocol>`) read each peer through that walk. A stage would see every row the
source yields, which is the scan the read exists to avoid. The walk changes
which entries a source reads and nothing else, so the locking and the pool
references of the section above apply unchanged, and the filters and
terminals after it compose as they do on the whole table.

The value is a bare address. A value with a mask, a zone, or anything that is
not an address is refused by the dispatcher before the line reaches the RIB,
by the key's `ip-address-no-zone` value kind, with a form that works;
`prefix` keeps its text meaning, partial form included. The scopes that hold
sent routes refuse `covering`, naming the received form, because the
Adj-RIB-Out is held in maps with no trie to walk. `show rib bgp | best` refuses it
too: its source collects prefixes with a whole-table walk of every peer.
<!-- source: internal/core/rib/store/store_bart.go -- Store.Covering -->
<!-- source: internal/core/rib/store/store_map.go -- Store.Covering -->
<!-- source: internal/component/bgp/plugins/rib/storage/familyrib.go -- iterateCovering, familyHoldsAddress -->
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- IterateCovering, iterateExact over several families -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- receivedWalk, coveringRead, convertCoveringAddress, refuseCoveringScope, coveringOnBestRefusal -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline.go -- parsePipelineOperations, showPipeline, inboundSource -->

### The longest-match read

`show rib bgp | limit longest-match <address>`, which `show rib bgp <address>`
runs as, answers the longest match: the received paths of the most specific
prefix containing the address, one prefix per family, with every ADD-PATH path
of it and each row's `selected` mark. The longest prefix is taken over every
selected peer, never per peer, so a peer holding only a shorter covering prefix
contributes no row. Since that prefix is known only once every selected peer has
been asked, each source constructor resolves the walk before it reads a row:
it reads each selected peer's covering path (`PeerRIB.IterateCovering`, bounded
by the address length) to find the longest prefix of each family, then reads
those prefixes alone (`PeerRIB.IterateExact`). The candidates scope also counts
the locally originated routes containing the address. An address no route
contains answers no row. The value kind, the refusal on the advertised scopes and on
`| best`, and the refusal of a second lookup key on the line are those of
`covering`. `bgp-adj-rib-in` answers the same key under both `| adj-rib-in` and
`| pre-policy`, taking the longest prefix per family over the routes its other
limits admit.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- longestMatchRead, resolveLongestMatch, longestMatchConflict, refuseLongestMatchScope, longestMatchOnBestRefusal -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline.go -- newInboundSource, newProtocolInboundSource -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_candidates.go -- narrowToLongestMatch -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_commands.go -- resolveLongestMatchLocked, admitsLongestMatch -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- filterPrePolicyLongestMatch -->

### The exact read

`show rib bgp | limit exact <prefix> | received` answers the received routes whose prefix
is that prefix: within each peer, family by family, every ADD-PATH path of it.
It is the read a looking glass needs when a user types a prefix with its mask.
The `prefix` filter cannot answer that question. It is a text filter
(`prefixFilter`), so it keeps every row whose prefix text starts with its value:
`prefix 192.0.0.0/2` also lists `192.0.0.0/24`, `prefix 2000::/3` also lists
`2000::/32`, and it reads the whole table to find them. `prefix` keeps that
meaning, because operators use its partial form (`prefix 10.0`): its value kind,
`route-prefix-text`, accepts any one word as typed.

The read is one trie lookup per family, never a scan. `FamilyRIB.iterateExact`
reads the entry keyed by the prefix (`store.Store.Lookup`) from `direct`, or
from `multi` with every path of its `pathSet`, and `PeerRIB.IterateExact` runs
it over the peer's CIDR families of the prefix's IP version, in family order,
under the PeerRIB read lock; `PeerRIB.appendAddressFamilies` picks and orders
those families for both the covering and the exact read. A non-CIDR family, and
a family of the other IP version, contribute nothing.

`receivedWalk` is a sealed interface of three variants, each holding only its
own payload, so no walk can name both an address and a prefix:
`wholeTableRead` reads the whole table, `coveringRead` the routes containing an
address, `exactRead` the routes of one prefix. `parsePipelineOperations` answers
`wholeTableRead` when neither keyword is given, and no walk at all beside a
refusal. The dispatcher judges the value first, by the key's `exact-prefix`
value kind (`checkExactPrefix`), and the RIB converts the accepted value once
(`convertExactPrefix`). The kind refuses a bare address (its why naming the
`covering` form), a value that is not a prefix, a zone, and a prefix with host
bits set, never masking `10.0.0.1/8` into `10.0.0.0/8`, because the store keys its entries by the masked prefix and
masking silently would answer a prefix the operator did not write. One command
takes `covering` or `exact`, never both (`walkConflictRefusal`). The scopes
follow `covering`: `received` and `show rib <protocol>` answer, while the
scopes holding sent routes and `show rib bgp | best` refuse with the received
form, since neither the sent sources nor the best-path source take a walk.
<!-- source: internal/component/bgp/plugins/rib/storage/familyrib.go -- iterateExact -->
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- IterateExact, appendAddressFamilies -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_covering.go -- receivedWalk, wholeTableRead, coveringRead, exactRead, convertExactPrefix, walkConflictRefusal, refuseExactScope, exactOnBestRefusal -->
<!-- source: internal/component/sysrib/register_route_value_kinds.go -- checkExactPrefix, checkRoutePrefixText -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline.go -- prefixFilter, parsePipelineOperations, showPipeline -->

### Example: IPv4 Unicast

```
Received UPDATE:
  Attrs: AS_PATH=[65001], NEXT_HOP=10.0.0.1
  NLRI: [192.168.1.0/24, 192.168.2.0/24, 192.168.3.0/24]

RIB stores (IPv4 unicast, inline wire bytes):
  families[{1,1}].entries[attrHandle] = &DirectNLRISet{
      data:  [0x18 0xC0 0xA8 0x01][0x18 0xC0 0xA8 0x02][0x18 0xC0 0xA8 0x03]
      count: 3
  }
```

### Example: VPNv4

```
Received UPDATE:
  Attrs: AS_PATH=[65001], NEXT_HOP=10.0.0.1, RT=65001:100
  MP_REACH_NLRI: VPNv4 [RD:label:prefix, RD:label:prefix]

RIB stores (VPNv4, pooled handles):
  families[{1,128}].entries[attrHandle] = &PooledNLRISet{
      handles: [handle1, handle2]
  }
```

---

## Mode Selection

### Global Mode Decision

```go
// Mode is determined globally at startup and when peers change
type UpdateMode int

const (
    ModeWire   UpdateMode = iota  // WireUpdate - no pooling
    ModePooled                     // PooledUpdate - with pooling
)

func DetermineMode(peers []PeerConfig) UpdateMode {
    for _, p := range peers {
        if p.AdjRIBEnabled() {
            slog.Info("RIB enabled on peer, using pooled mode", "peer", p.Name)
            return ModePooled
        }
    }
    slog.Info("No peer has RIB enabled, using wire mode (API-controlled)")
    return ModeWire
}
```

### Behavior

| Condition | Mode | Log Message |
|-----------|------|-------------|
| No peer has Adj-RIB | `ModeWire` | "No peer has RIB enabled, using wire mode (API-controlled)" |
| Any peer has Adj-RIB | `ModePooled` | "RIB enabled on peer, using pooled mode" |

### Runtime Considerations

- Mode is set at startup
- If peer config changes (add peer with RIB), mode switches to `ModePooled`
- Once in `ModePooled`, stays there (no downgrade to `ModeWire`)

## Migration Phases

### Phase 1: Pool Core ✅

**File:** `internal/component/bgp/attrpool/pool.go`
<!-- source: internal/component/bgp/attrpool/pool.go -- Pool, Intern, Get, Release -->
<!-- source: internal/component/bgp/attrpool/handle.go -- Handle layout -->

> **Note:** The implementation uses a hybrid handle layout. See `docs/architecture/pool-architecture.md` for current design.

```go
package pool

type Handle uint32

// Handle layout: bufferBit(1) | poolIdx(5) | flags(2) | slot(24)
const InvalidHandle Handle = 0xFFFFFFFF  // poolIdx=31 (reserved)

// Core operations (all return errors for validation)
func (p *Pool) Intern(data []byte) Handle
func (p *Pool) InternWithError(data []byte) (Handle, error)
func (p *Pool) Get(h Handle) ([]byte, error)
func (p *Pool) AddRef(h Handle) error
func (p *Pool) Release(h Handle) error
func (p *Pool) Length(h Handle) (int, error)

// Normalized access (by slot index)
func (p *Pool) GetBySlot(slotIdx uint32) ([]byte, error)
func (p *Pool) ReleaseBySlot(slotIdx uint32) error
```

**Tests:**
- Intern returns same handle for identical data
- Get returns correct bytes
- AddRef/Release reference counting
- Compaction preserves data integrity
- Fuzz tests for handle encoding

### Phase 2: Per-Attribute Pools

**File:** `internal/component/bgp/plugins/rib/pool/attributes.go` (implemented per-attribute pools; the original single global pool sketch below was superseded by Level 3 per-attribute deduplication)

```go
// Global pool shared across all peers
// Stores attribute bytes and large NLRIs
// Deduplication: same bytes = same handle
var Pool = NewPool(PoolConfig{
    InitialBufferSize: 1 << 20,  // 1MB
    ExpectedEntries:   100000,
})

// Convenience aliases (same pool, for code clarity)
var Attrs = Pool
var NLRIs = Pool
```

Single pool. Shared globally. Deduplicates identical bytes across all peers.

### Phase 3: Update Types

**File:** `internal/component/bgp/message/update.go`

```go
// Update interface - same API for both modes
type Update interface {
    Attrs() Attributes
    NLRI() []byte
    Withdrawn() []byte
    MPReach() MPReach
    MPUnreach() MPUnreach
    SourceCtxID() ContextID
    Release()
}

// WireUpdate - API mode (no RIB)
// Takes ownership of payload buffer (allocated per read)
type WireUpdate struct {
    payload     []byte
    sourceCtxID ContextID
}

func NewWireUpdate(payload []byte, ctxID ContextID) *WireUpdate {
    // Takes ownership - caller allocated buffer, we own it now
    // No copy needed - buffer was allocated for this message
    return &WireUpdate{payload: payload, sourceCtxID: ctxID}
}

// PooledUpdate - RIB mode (reconstructed from RIB entries)
// Family info stored in nlriSet, not here
type PooledUpdate struct {
    attrHandle  pool.Handle   // Interned attrs
    nlriSet     NLRISet       // Contains family internally
    sourceCtxID ContextID
}

// Note: No NewPooledUpdate constructor - RIB constructs these
// from stored entries when iterating routes
```

### Phase 4: RIB Storage Model

**File:** `internal/component/bgp/plugins/rib/storage/familyrib.go` (historical sketch below; implemented in `internal/component/bgp/plugins/rib/` and `internal/component/bgp/plugins/rib/storage/`)

```go
// NLRISet interface with two implementations
type NLRISet interface {
    Add(nlri []byte)
    Remove(nlri []byte) bool
    Contains(nlri []byte) bool
    Iterate(fn func(nlri []byte) bool)
    Len() int
    Release()
}

// DirectNLRISet - IPv4 (wire bytes, no pool)
type DirectNLRISet struct {
    data    []byte
    count   int
    family  FamilyKey  // AFI + SAFI
    addPath bool
}

// PooledNLRISet - IPv6+, VPN, EVPN (pool handles)
type PooledNLRISet struct {
    handles []pool.Handle
    family  FamilyKey  // AFI + SAFI
    addPath bool
}

// FamilyRIB stores routes for one AFI/SAFI
type FamilyRIB struct {
    afi      uint16
    safi     uint8
    entries  map[pool.Handle]NLRISet  // attrHandle → NLRIs
}
```

### Phase 5: Compaction (Future/Optional)

**Status:** Not needed for MVP. Pool grows without reclaiming. Add when memory pressure matters.

**File:** `internal/component/bgp/attrpool/scheduler.go`
<!-- source: internal/component/bgp/attrpool/scheduler.go -- Scheduler, Run -->

#### The Problem: Fragmentation

```
Pool buffer over time with Release() calls:

Initial:  [entry1][entry2][entry3][entry4][entry5][...........]
                                                    ↑ free space

After releases:
          [entry1][freed][entry3][freed][entry5][...........]
                    ↑            ↑
                  holes - wasted space, cannot be reused
                  (entries are variable size)
```

Without compaction, pool grows indefinitely even if most entries are released.

#### The Solution: Double-Buffer Compaction

```
Buffer A (current):  [e1][--][e3][--][e5][--][e7]  ← fragmented
Buffer B (target):   [e1][e3][e5][e7][............]  ← compact

1. Copy live entries from A → B (incrementally)
2. Update slot offsets to point to B
3. Flip: B becomes current, A becomes target
4. A is now empty, ready for next compaction cycle
```

#### Handle Design Supports This

> **Note:** Current implementation uses hybrid layout. See `docs/architecture/pool-architecture.md`.

```
Handle layout: bufferBit(1) | poolIdx(5) | flags(2) | slot(24)

Handle 0x80000005 → bufferBit=1, poolIdx=0, flags=0, slot=5
Handle 0x00000005 → bufferBit=0, poolIdx=0, flags=0, slot=5
```

- Handle encodes buffer bit + pool index + flags + slot
- Slot stores offset in BOTH buffers
- During compaction, slot is valid in both buffers
- After compaction, flip the buffer bit for new allocations

#### Incremental Compaction

```go
type CompactionScheduler struct {
    pool          *Pool
    state         CompactionState
    cursor        uint32          // Current slot being migrated
    batchSize     int             // Slots per iteration
    idleThreshold time.Duration   // Wait for idle before compacting
}

type CompactionState int

const (
    Idle       CompactionState = iota
    Compacting
    Flipping
)

func (s *CompactionScheduler) Run(ctx context.Context) {
    for {
        select {
        case <-ctx.Done():
            return
        case <-time.After(s.idleThreshold):
            if s.pool.ShouldCompact() {
                s.compactBatch()
            }
        }
    }
}

func (s *CompactionScheduler) compactBatch() {
    // Move batchSize slots from old buffer to new
    // Pause if BGP activity detected
    // Resume on next idle period
}
```

#### When to Compact

| Trigger | Threshold |
|---------|-----------|
| Fragmentation ratio | > 30% of buffer is freed slots |
| Memory pressure | Pool size > configured limit |
| Idle time | No BGP activity for N seconds |

#### Activity-Based Pausing

```go
func (s *CompactionScheduler) compactBatch() {
    for i := 0; i < s.batchSize; i++ {
        if s.pool.HasRecentActivity() {
            // BGP traffic - pause compaction
            return
        }
        s.migrateSlot(s.cursor)
        s.cursor++
    }
}
```

Compaction yields to BGP processing - never blocks message handling.

#### MVP: Skip Compaction

For initial implementation:
- Pool grows without bound
- No compaction scheduler
- Acceptable for short-lived sessions or small route tables
- Add compaction when memory profiling shows need

```go
type CompactionScheduler struct {
    pool *Pool
    // ... per POOL_ARCHITECTURE.md
}

func (s *CompactionScheduler) Run(ctx context.Context)
```

**Integration:** Start scheduler in reactor initialization (when implemented).

## API Changes

### New: Update Interface

| Type | Mode | Storage |
|------|------|---------|
| `WireUpdate` | API-controlled (no RIB) | Owned `[]byte` copy |
| `PooledUpdate` | RIB-enabled | `pool.Handle` |

Both implement `Update` interface with same methods.

### Breaking Changes

| Before | After |
|--------|-------|
| Direct `[]byte` storage | `Update` interface |
| N/A | `Update.Release()` MUST be called (no-op for WireUpdate) |

### Unchanged (Zero-Copy Preserved)

| Component | Why Unchanged |
|-----------|---------------|
| `AttributesWire` | Keeps zero-copy reference (to wire or pooled buffer) |
| `NewAttributesWire()` | No pool interaction |
| `AttributesWire.Packed()` | Returns reference, not pool data |

### New Requirements

1. **Mode selection:** Use `WireUpdate` when Adj-RIB disabled, `PooledUpdate` when enabled
2. **Lifecycle management:** Always call `Release()` (safe no-op for WireUpdate)
3. **No modification:** Bytes from `Update.NLRI()` etc. MUST NOT be modified
4. **Thread safety:** Pool operations are thread-safe

## Memory Analysis

### Without Pool (Current)

| Routes | Memory per Route | Total |
|--------|------------------|-------|
| 1M | ~200 bytes (attrs+nlri copy) | ~200MB |

### With Pool (Target)

| Routes | Memory per Route | Total |
|--------|------------------|-------|
| 1M | 8 bytes (handle+ctxID) | 8MB + pooled data |

**Deduplication:** Identical UPDATE payloads share storage.
For route reflectors forwarding same UPDATE to many peers → significant savings.

## Checklist

### Phase 1: Pool Core ✅
- [x] Implement `internal/component/bgp/attrpool/pool.go`
- [x] Implement `internal/component/bgp/attrpool/handle.go`
- [x] Implement `pool.Lookup()` for read-only handle lookup
- [x] Tests for Intern/Get/Lookup/AddRef/Release
- [x] Tests for deduplication
- [x] Tests for concurrent access

### Phase 2: Per-Attribute Pools ✅
- [x] Implemented per-attribute pools in `internal/component/bgp/plugins/rib/pool/attributes.go` (superseded single global pool sketch)

### Phase 3: Update Types
- [ ] Define `Attributes` interface
- [ ] Make `AttributesWire` implement `Attributes`
- [ ] Define `MPReach` and `MPUnreach` interfaces
- [ ] Implement `mpReachWire` and `mpUnreachWire` structs
- [ ] Define `Update` interface
- [ ] Implement `WireUpdate` (API mode)
- [ ] Implement `PooledUpdate` (RIB mode)
- [ ] Implement derived accessors: `Withdrawn()`, `Attrs()`, `NLRI()`
- [ ] Implement MP-BGP accessors: `MPReach()`, `MPUnreach()`
- [ ] Implement mode selection (`DetermineMode()`)
- [ ] Add logging for mode selection
- [ ] Tests for all types
- [ ] Update message processing to use Update interface

### Phase 4: RIB Storage Model
- [ ] Define `NLRISet` interface (with `family` field)
- [ ] Implement `DirectNLRISet` (IPv4: wire bytes)
- [ ] Implement `PooledNLRISet` (IPv6+: pool handles, uses `Lookup()`)
- [ ] Implement `NewNLRISet()` factory with ADD-PATH support
- [ ] Implement `FamilyKey`, `PeerRIB`, `FamilyRIB` types
- [ ] Implement reverse index (prefix → attrHandle)
- [ ] Implement RIB-bound refcounting (RIB.Insert takes bytes, not handles)
- [ ] Implement `shouldPoolNLRI()` for family-specific storage
- [ ] Implement implicit withdraw (same prefix, new attrs)
- [ ] Implement ADD-PATH aware NLRI parsing
- [ ] Implement Update → RIB decomposition flow
- [ ] Implement PooledUpdate reconstruction from RIB data
- [ ] Tests for all address families
- [ ] Tests for ADD-PATH scenarios
- [ ] Tests for refcount invariant (1 ref per entries key)

### Phase 5: Compaction (Future)
- [ ] Implement CompactionScheduler
- [ ] Integrate with reactor
- [ ] Test incremental compaction
- [ ] Test activity-based pausing

**Note:** AttributesWire is NOT modified - it remains a zero-copy view.

## Dependencies

- `docs/architecture/pool-architecture.md` - Pool system design specification

## Risks

| Risk | Mitigation |
|------|------------|
| Forgetting Release() | Static analysis, runtime leak detection |
| Pool contention | Sharding if needed |
| Compaction latency | Incremental, pause on activity |
| Lower dedup ratio | Full UPDATE less likely to match than attrs alone |

## Deduplication Granularity

### Three Levels of Deduplication

| Level | What's Deduplicated | Storage/Route | Dedup Ratio | Status |
|-------|---------------------|---------------|-------------|--------|
| **1. UPDATE blob** | Entire UPDATE message | 8 bytes | Low (exact match only) | ❌ Not used |
| **2. Attribute blob** | All attrs as one blob | handle + NLRI | Medium (same attr set shared) | Superseded |
| **3. Per-attribute** | Each attr type separately | `BundlePool` + `ASPath` handle | High (partial sharing) | ✅ **Current** |

### Superseded Implementation (Level 2)

```
Route A: ORIGIN=IGP, AS_PATH=[65001], LP=100, MED=0
Route B: ORIGIN=IGP, AS_PATH=[65001], LP=100, MED=50
         ↓
pool.Attributes.Intern(attrBytes)  → TWO different blobs (MED differs)
```

**Limitation:** Routes sharing ORIGIN, AS_PATH, LOCAL_PREF but differing in MED get NO sharing.

### Current Implementation (Level 3)

```
Route A: ORIGIN=IGP, AS_PATH=[65001], LP=100, MED=0
Route B: ORIGIN=IGP, AS_PATH=[65001], LP=100, MED=50
         ↓
RouteEntry {
    StaleLevel: 0
    Bundle:     BundlePool.Intern(Bundle{Origin, NextHop, LP, MED, ...}) → SHARED if identical
    ASPath:     pool.ASPath.Intern([65001])                              → separate handle
}
```

`RouteEntry` is 64 bytes on the current 64-bit layout: it holds stale state,
received Partial facts, the route's change time, message and source-policy
provenance, an attribute fingerprint and length, the bundle and AS_PATH handles,
and a local source-lease reference. The Partial byte and the four-byte change
time occupy existing padding before the message ID. With the change time the
64-byte figure is expected, to be confirmed by `TestRouteEntrySize`.
The 12 non-AS_PATH attribute handles live in a `Bundle` struct (48 bytes) stored
in `BundlePool`. Routes with identical attribute values share that bundle even
when their received Partial facts differ.

`Bundle` is a comparable Go struct (12 Handle fields), used directly as a
`map[Bundle]uint32` key for zero-serialization dedup. BundlePool manages
refcounting; when a bundle's refcount reaches zero, all 12 inner attribute
handles are cascade-released.

<!-- source: internal/component/bgp/plugins/rib/storage/bundle.go -- Bundle, BundlePool -->

**Benefit:** 1M routes with same ORIGIN/LP but different MED → ~3 ORIGIN refs + ~100 LP refs vs 1M blobs.

### Memory Impact

| Scenario | Level 2 (blob) | Level 3 (per-attr) |
|----------|----------------|-------------------|
| 1M routes, same ORIGIN/LP/AS_PATH | Good (if identical) | Same |
| 1M routes, same except MED | 1M × ~50B = 50MB | ~1MB (shared + MED pool) |
| Route reflector (identical attrs) | Excellent | Same |

### Phase 6 Implementation

Per-attribute deduplication is implemented across:
- `internal/component/bgp/plugins/rib/pool/attributes.go` - Per-attribute pools (`Origin`, `ASPath`, `LocalPref`, `MED`, `NextHop`, communities, `OtherAttrs`, etc.)
- `internal/component/bgp/plugins/rib/storage/routeentry.go` and `internal/component/bgp/plugins/rib/storage/bundle.go` - `RouteEntry` and `BundlePool`
- `internal/component/bgp/plugins/rib/storage/attrparse.go` - Attribute parser using `AttrIterator`
- `internal/component/bgp/plugins/rib/storage/familyrib.go` - Wire reconstruction (`RouteEntry.ToWireBytes`)

**Dependencies:**
- `internal/core/bgp/attribute/iterator.go` - `AttrIterator`
- `internal/component/bgp/attrpool/pool.go` - Pool infrastructure
<!-- source: internal/component/bgp/plugins/rib/pool/attributes.go -- AllNamedPools, AllPools -->
<!-- source: internal/core/bgp/attribute/iterator.go -- AttrIterator -->
<!-- source: internal/component/bgp/attrpool/pool.go -- Pool with Intern/Get/Release -->

---

## Current Decision

**Level 3 (per-attribute dedup)** is implemented via `internal/component/bgp/plugins/rib/pool/` and `storage.BundlePool`, superseding Level 2 blob dedup. Routes sharing most attributes while differing in one (for example MED) share the unchanged attribute pool entries.

---

**Created:** 2026-01-01
**Updated:** 2026-01-03 - Fixed design: decomposed attrs+NLRIs, RIB-bound refcounting, pool.Lookup()

### Admitted scoped origins

The real RIB registers the generic `OnOriginIntake` callback on both SDK
transports. Its shared contribution table retains engine-authorized source,
instance, native key, original path-identifier presence, configured Peer owner
and origin receipt. Origin build attributes and engine encoding context remain
opaque. A contribution competes only at its admitted Peer scope, alongside the
same common learned BGP winner. No recipient can nominate a second learned path.

Cross-source comparison uses the Loc-RIB's shared distance/metric preference
function and stable admission order. Explicit BGP origins use the configured
static class; admitted redistribution keeps its original registered protocol and
accepted override. A zero override is present and meaningful. The existing
`rib` read root supplies the declaration to internal and forked RIB config
transactions. Apply and rollback publish new scoped revisions and join output.
One origin does not compete with the learned winner by distance: the aggregate
`bgp-rib` makes, which takes that winner out of the election while its peer can
be sent it. Intake recognizes the aggregate by the process that sent the command,
which must be this `bgp-rib` instance, and by an active aggregate for the same
family and prefix. Other origins still compete with it by distance.
System-RIB visibility alone never admits an origin or applies FIB import policy.

Dispatch, refresh, completion and CurrentSelection use the same immutable scoped
winner. Recipient export acts after election: exclusion retires prior output
without trying a loser. Removing a losing origin leaves another winner intact;
a retained loser becomes useful only after genuine reselection. Receipts
explicitly distinguish retained selection/export suppression with Announced
zero. Real failures retain their cause. Cancellation removes only its own issued
generation and cancels its accepted sender calls. Completion requires their join
and current output confirmation; a bounded failure reports unresolved obligations
while retaining the uncertain frontier. Unrelated destinations are not canceled. Storage keeps current memberships and
selected state plus actual acknowledged/in-flight obligations, without withdrawn
history. Physical reconnect replays the configured owner's current selection.

`Announced` states what the writer did for the admission, not what a session
holds when the answer is built. A session that ends takes its acknowledgments
with it, and a peer can close it right after it received the route, so the
contribution itself keeps the writer's last answer (`originDelivery`). A
confirmed write counts although its session has ended. A write that ended with
no usable answer counts nothing, and the answer carries a warning that the peer
may or may not have received the route. An announcement to a peer with no session
counts nothing and carries no warning, because no write was attempted.
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- originDelivery, noteOriginDeliveriesLocked, originResult -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- sendBatch -->
<!-- test: internal/component/bgp/plugins/rib/rib_origin_session_end_test.go TestRIBOriginCountsAWriteWhoseSessionEndedBeforeTheAnswer, TestRIBOriginCountFollowsTheAnswerOfACanceledWrite, TestRIBOriginWithNoSessionCountsNothing -->

The writer can answer that a peer cannot be sent the selected route
(`rpc.SelectedRefused`), after it withdrew the version the peer held. The RIB
settles that key as it settles a suppressed one and does not send the route
again. The refused origin leaves the election at once, so the peer is sent the
next best route. When a caller waits for the admission, the RIB also removes the
origin and gives the caller the cause. When no caller waits, as at a session start
or a refresh, the RIB keeps the origin outside the election, and elects it again
on the next session of that peer and when the export policy of its own routes
changes.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- completeLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- noteOriginDeliveriesLocked, reofferRefusedOriginsLocked, originRefusal, originIntake -->
<!-- test: internal/component/bgp/plugins/rib/rib_origin_refused_test.go TestRIBOriginRefusedWithNoCallerIsNotElected, TestRIBOriginRefusedAnswersTheCaller, TestSelectedDispatchRefusedRouteIsSettled -->

A contribution is one origin per scope, family and prefix, so intake never
receives an NLRI that carries an explicit Path Identifier (0 included) toward a
peer that advertises ADD-PATH send for its family: the reactor writes that NLRI
on the direct rail (`originPathRail`), where it stands as an ADD-PATH direct
path beside the selected path of the same prefix, and the rest of the command
still reaches intake (`docs/architecture/api/architecture.md`, Design
decisions, 2026-12-08).
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- originIntake, reelectOriginLocked -->
<!-- source: internal/component/bgp/reactor/origin_intake.go -- originPathRail, offerOriginBatch -->
<!-- source: internal/component/bgp/plugins/rib/rib_origin_preferences.go -- installOriginPreferences -->
<!-- source: internal/core/rib/locrib/preference.go -- PreferenceFor, Preference.Before -->

Origin settlement separates a captured accepted sender call from current desired
replacement. The existing worker closes that call's completion only after its
send/receipt operation returns. Failed current revisions retain their exact
failure and uncertain frontier, so intake reports an unresolved cause instead
of waiting indefinitely for retry. Candidate withdrawal preserves the passed
cleanup deadline and does not acknowledge completion while output remains owed.
Failed announce compensation has at most the existing cancellation-join budget;
preference restoration uses the original apply context and reports broken config
when the desired old declaration cannot be confirmed on output. SDK shutdown
therefore does not depend on a replacement retry completing before Run returns.
The engine issuer still owns final physical write revocation and joining.
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- joinOriginWrites, originBarrier -->

<!-- source: internal/component/bgp/plugins/adj_rib_in/received_peer.go -- receivedPeer, receivedPeerOf, receivedBefore -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_validation_config.go -- rememberValidationPeer, validationPeerPresentLocked -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/received_operator.go -- applyOperatorDecisionLocked -->


### Reflector original sessions and retained membership

The reflector keeps peer actors under the original nonzero Peer owner and
physical connection. The address is an observation and an operator field.
Capabilities, the replay lifecycle and the destination owner/session snapshot
belong to that actor; an old DOWN or OPEN cannot mutate its successor.
The existing withdrawal inventory keeps the original connection, ingress,
receipt and effective NO_LLGR flag with each route. A retained Session receipt
does not make every route from that Session replayable: the exact route must
still belong to this inventory and its retained family.

The reflector acquires its own source lease while handling live received
input, before ordered DOWN. Retention keeps that same lease. It never borrows
the receive store's lease or acquires a new lease for a source already down.
Stored-page relays, validation relays and cached forwarding use captured
destination owner/session values on the existing SDK requests.

The cleanup path validates the complete original removal predicate and
seals matching inventory rows without waiting for I/O. It removes them only
after already admitted cached, native and deferred output has joined. The registered
event-settlement callback joins live forwards, admitted stored pages, admitted
validation relays and departures under its finite application deadline, then releases
leases whose last retained route was removed. Failed settlement keeps its
obligations pending. Final source and SENT purge follows successful applied
cleanup.

The callback joins no replay, because one slow store read would keep the stale
routes at every client. It needs no such join. The reflector judges all routes of a
page, then checks each one again and counts the page as output, in one step under the
lock that seals a row (`enrollStoredRoutes`). So a page that was read before the seal
goes out without the sealed routes, and a page that was counted before it is joined
before the purge. The join covers what entered before it, not what enters later
(`forwardGate`), so replays that overlap cannot hold it up.

The settlement joins the output of every source. A departure and a source-policy phase
join only the output that can carry a route of their own source (`waitSource`): its live
forwards, the pages and validation relays that hold one of its routes, and each current
export offer, which can name any source.

Native TEXT OPEN and state use the original physical metadata, and malformed
or duplicate reserved fields refuse the whole event. Departures keep the
destination owner/session captured at original DOWN, including same-address
siblings. Live Adj-RIB-In page adoption first checks current receive eligibility
and acquires this role process's own live lease under the actor lock. A DOWN
actor cannot adopt an escaped row, even while another retained route keeps
its Session-wide receipt valid. Async output failure remains an owed error
through settlement; an exited local waiter never proves remote cancellation.
The normal-DOWN worker releases an ended source's last lease and prunes its
actor after actual departure completion, without waiting for another barrier.

For an Adj-RIB-In row, a cold read also names the original source
UPDATE frontier this actor has applied. The receive store answers pending,
not rejected, while that exact physical projection is behind. Before admitting
output, the reflector rechecks its local inventory revision under the same
lock used by received withdrawals. A racing withdrawal repeats only the current
eligibility read within the replay deadline; it never replays an admitted write.
Unseen current routes remain admissible after catch-up, while a withdrawn route
cannot borrow another route's Session receipt.
FlowSpec asks its selecting RIB through the same context-bound lookup and
requires the copied path's original message, receipt and policy epoch to match.
A pending selecting projection does not mean that the rule is absent.
<!-- source: internal/component/bgp/plugins/rr/stored_admission.go -- admitStoredRoute, waitStoredEligibility -->
<!-- source: internal/component/bgp/plugins/rr/stored_flow_query.go -- currentStoredFlowSpec -->
<!-- source: internal/component/bgp/plugins/rr/stored_admission.go -- enrollStoredRoutes -->
<!-- source: internal/component/bgp/plugins/rr/forward_gate.go -- forwardGate -->
<!-- source: internal/component/bgp/plugins/rr/actor.go -- peerIdentity, relayToPeer -->
<!-- source: internal/component/bgp/plugins/rr/source_cleanup.go -- cleanupSource, settleEvents -->
<!-- test: internal/component/bgp/plugins/rr/replay_owed_test.go TestPurgeDoesNotWaitForARunningReplay, TestForwardGateWaitsOnlyForWhatEnteredBefore, TestDepartureWaitsForTheOutputOfItsSource -->

### Reflector optional replay reads and current replay obligations

The reflector distinguishes a failed read of the Adj-RIB-In from a failure to
write a page. Successfully relayed earlier pages have already joined their
output. A store that is absent at the first call of the replay is no failure: the
reflector warns, and the FlowSpec rules, End-of-RIB and readiness follow. After
any other failed read, the FlowSpec rules still go out, with no End-of-RIB request
and no report, because the client misses stored routes
([the budget and the failed reads](../bgp/structural-forwarding.md#receive-validation-and-cache-changes)).

| What failed | The replay is repeated |
|-------------|------------------------|
| The question about the sources, the eligibility of a route, a write | Yes. It remains on the original destination actor, and the end of a later applied settlement, a received UPDATE or a timer starts the repeat |
| A page that left out a source, because the import policy of that source was being changed for the whole time budget of the run | Yes, in the same way. That change ends on its own |
| A page, the eligibility command that was never announced, a store that does not reach the cut in five seconds | No. The error asks for a new session of the client, which starts a whole replay |

When the eligibility command was never announced, the routes that need no such
question and the later pages still go out.

*The timer* is there for a quiet network, which brings neither an UPDATE nor a settlement
(`ReplayRepeat`). It starts the owed replays after one second. The pause doubles up to 30
seconds while a client still owes one, and starts at one second again once none does. One timer
serves all clients of the reflector, and it ends with the plugin.
<!-- source: internal/core/bgp/ribevents/replay_repeat.go -- ReplayRepeat.Owe -->
<!-- source: internal/component/bgp/plugins/rr/replay_run.go -- replayRun.failed -->
<!-- source: internal/component/bgp/plugins/rr/replay_retry.go -- repeatOwed -->
<!-- test: internal/core/bgp/ribevents/replay_decided_test.go TestOwedReplayIsStartedAgain -->
<!-- test: internal/component/bgp/plugins/rr/replay_quiet_test.go TestOwedReplayRepeatsItselfInAQuietNetwork, TestReplayDuringAPolicyChange -->

*The cut.* The first page says which position the store has reached. The cut is the
higher of that position and the last UPDATE of any source that the reflector had
processed when the client came up. It bounds every later page, and the reflector
reads on until the store reached it, for five seconds at most. Later changes reach
the client on the live path. The position alone is too low when a source ended
and the store lacks its last UPDATE. The store has also reached the cut when it
confirmed a source whose last UPDATE is the cut or a later one (`reachedCut`). A store
in another process reports no position, and its replay has no cut.
<!-- test: internal/component/bgp/plugins/rr/replay_cut_paths_test.go TestEveryUpdateReachesTheClientOnOneSideOfTheCut -->

*A repeat* goes on after the last page that was written and leaves out the FlowSpec
rules that were sent in the same version (`replayWalk`). A route that the client
already has is no progress, and must not keep its replay fence up. A store that is
gone after a stored page was written ends the repeats: one more would find no store,
take the replay for complete and report a part of the table as the whole.

A repeat runs in a goroutine of its client, one at a time for each client, like the
replay at the peer-up. The deadline of the settlement that started it does not end it:
it goes on until it is done, its own time budget runs out, the client goes down or the
plugin stops. It fails no settlement, and validation changes go out to every client
beside it. A validation change follows a page toward the same client because the engine
orders the two: it reads the verdict again for each stored route, and holds the change
while the replay fence is up.

The first failure of a replay raises an error and a warning in the log. A repeat that
fails again raises nothing more, because every received UPDATE can start one. The row of
`bgp-rr-replay` in `ze show doctor` has the cause of the last failure for as long as the
replay is owed.

*Live changes beside a replay.* The reflector hands each received UPDATE to the engine
and waits for the answer, so a client that reads slowly slows the sources down. For a
client behind its replay fence the engine queues the change and answers at once
([A live change outlives its call](../forward-congestion-pool.md#a-live-change-outlives-its-call)).
The exception is an announcement of a source whose session has just ended: that call can
wait for the fence, up to 30 seconds. So while the first run of a client's replay goes
on, each source has a lane of its own (`rrForwardDispatcher`), and the events of the
other sources do not wait.

A lane takes every UPDATE of its source at once until it is empty, also after the first
run ended. It has no limit of its own. The event goroutine that fills it must not wait: it
cannot see why a lane is slow, because the DOWN of the source comes after the UPDATE in its
hand. What fills a lane bounds it:

| Source | What a call waits for | What bounds the lane |
|--------|-----------------------|----------------------|
| Its session ended | The replay fence of a client | What was received before the end. The fence falls by its own limit |
| Its session is up | A client that reads slowly | Each entry keeps its read buffer, and the shared budget of the read buffers pauses the sources |

Each UPDATE of a lane is a call of its own. One call for several would share one deadline.
When the fence outlives it, the engine refuses each announcement that is left in the call,
also toward the clients that have no fence, and nobody sends those again. So a lane of an
ended source can need the time until the fence falls, and then empties at once. A purge
that comes earlier waits for the lanes within its own time and is refused then, and
`bgp-gr` asks for it again.

The departure of a source waits for the lane of that source, not for the lane of another
one. Its own lane can hold a withdrawal that the inventory has applied already, and the
departure does not name that route. So the clients keep the routes of a source that left
UPDATEs in its lane until the lane is empty.

*A departure and a client that cannot take it yet.* `bgp-rr` and `bgp-rs` ask the engine
for one client after the other, and give a client the whole departure before they go on.
When a source went down again before its departure was sent, `bgp-rr` sends the merged
departure batch by batch: each client gets the older batch before any gets the newer one.
The engine first notes each route as owed on the session of the client. The recovery worker
of that session then writes the replacement or the withdrawal, whatever becomes of the
request. The answer depends on the client:

| Client | When the engine answers | Answer |
|--------|-------------------------|--------|
| It takes the withdrawals | They are written | Done |
| Behind its replay fence, or in its initial sync | At once | Done, with the warning `route.ErrWithdrawStillOwed` |
| It reads slowly | After 5 seconds, or half of the time that the request has left. At once for the next requests, until nothing is owed to the client (`adjRIBOut.departureLate`) | Done, with the same warning |

The warning is no debt. The plugin has nothing to send again: it sends the client the other
requests of the departure, each with up to 1000 routes, and later departures, purges and
source-policy phases go on. So a settlement can succeed while a fenced client still has the
routes. From then on the engine alone owes that client its withdrawals, on the session of
the client, and `request quiesce` still waits for them.

The 5 seconds start only after the engine could take the table of the client. A write that
blocks in the socket of the client can hold that table, at most for the write deadline of
the session, which then ends (`ze.fwd.write.deadline`, 30 seconds by default).

A purge of the source's rows can therefore run before a client's withdrawals are decided.
Without ADD-PATH the owed record names the route itself. With ADD-PATH the worker reads the
identifiers from the rows that `bgp-rib` recorded as sent, and a purge that removes such a
row withdraws the path itself, by its sent receipt, which passes the fence. A withdrawal
that the worker had prepared before then finds no path and writes nothing.

A failure is still a debt when nobody knows what the engine did: a lost connection, a
refusal without a type, or a deadline before the routes were noted. Then `bgp-rr` sends that
client nothing more of the departure. Until the session of that client ends, the debt holds
back the later departures toward every client, and the settlements
(`noteTargetOutputFailure`, `unsettledWork`). A client that was never asked, because the time
of the settlement was over, has no such debt: the departure stays owed as a whole
(`departureOwed`), and the next settlement that can run sends it. `bgp-rs` keeps the client owed and still sends the
departure to the others (`settleDepartureLocked`). It keeps the source until no client is owed.
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- recoverNLRIBatch, joinDeparture, departureJoinTime -->
<!-- source: internal/component/bgp/plugins/rr/departure_wait.go -- sendDeparture -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- sendPeerDown, sendDepartureBatch, sendDepartureTo -->
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- settleDepartureLocked -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- overflowItemHeld, fwdWriteDeadlineDefault -->
<!-- test: internal/component/bgp/reactor/departure_slow_client_test.go TestDepartureDoesNotWaitForTheFence, TestDepartureDoesNotWaitForASlowClient, TestDepartureJoinTime, TestPurgeBeforeAFencedAddPathDeparture -->
<!-- test: internal/component/bgp/plugins/rr/forward_ended_source_test.go TestEndedSourceHoldsUpNoOtherEvent, TestFencedClientHoldsBackNoOtherClient, TestFencedClientLeavesNoDebt -->
<!-- source: internal/component/bgp/plugins/rr/output_obligation.go -- noteTargetOutputFailure, reconcileOriginalDepartures -->
<!-- test: internal/component/bgp/plugins/rr/target_debt_test.go TestSettlementOutOfTimeChargesOnlyTheClientItAsked -->
<!-- test: internal/component/bgp/plugins/rs/departure_alloc_test.go TestSettleDepartureMultiTargetDeterministicAndRetry -->

The first run opens no more lanes once it ended, however it ended (`oweReplay`). A replay
that is not repeated is never reported, and one that is owed can stay so for as
long as the store refuses. The fence falls long before that, so the report is no measure
of it. Between the end of a failed first run and the fall of the fence, the exception
above holds up the events of the other sources too, for a source without a lane.
<!-- source: internal/component/bgp/plugins/rr/forward_queue.go -- rrForwardDispatcher.enqueueIf -->
<!-- source: internal/component/bgp/plugins/rr/replay_retry.go -- oweReplay, rememberReplay, logFailedRepeat -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward_batch.go -- forwardUpdatesInInstance -->
<!-- test: internal/component/bgp/plugins/rr/forward_lane_test.go TestForwardLaneNeverHoldsItsCaller, TestStoppedLaneTakesNoForward, TestFailedReplayLeavesNoLane, TestRepeatedFailureIsReportedOnce -->
<!-- test: internal/component/bgp/plugins/rr/forward_ended_source_test.go TestEndedSourceHoldsUpNoOtherEvent, TestStopEndsTheForwardOfAnEvent -->

A stop of the plugin ends the calls that run, also the one of an event handler in process
(`beginStop`). A forward has 30 seconds, and the stop does not wait for them.
<!-- source: internal/component/bgp/plugins/rr/host.go -- beginStop, stopAll -->

`handleCurrentExportOffer` answers "unresolved" while a replay toward that client is
due or runs. After a failed replay it answers for its current routes again.
<!-- source: internal/component/bgp/plugins/rr/replay_run.go -- replayRun, replayWalk, endFailedRead -->
<!-- source: internal/component/bgp/plugins/rr/replay_retry.go -- startOwedReplays -->
<!-- source: internal/core/bgp/ribevents/replay.go -- RelayReplayFloor, ReplayCut -->
<!-- source: internal/component/bgp/plugins/rr/stored_admission.go -- rrOfferDestLocked -->
<!-- test: internal/component/bgp/plugins/rr/replay_budget_test.go TestFailedReadDoesNotReport, TestReflectorReplayEndsAtItsCut, TestRepeatedReplaySendsNoRouteTwice, TestFailedReplayStillAnswersOffers -->
<!-- test: internal/component/bgp/plugins/rr/replay_repeat_test.go TestRepeatAfterTheStoreWentAway, TestSourceAnswerReachesTheCut -->
<!-- test: internal/component/bgp/plugins/rr/replay_owed_test.go TestSlowRepeatDoesNotHoldValidationRelays, TestClientHasOneRepeatAtATime, TestRepeatEndsWithItsClient, TestStopEndsARepeatWithoutAnError -->

A route relay whose outcome is unknown keeps the existing unresolved output
obligation. Settlement refuses while that writer outcome is unknown, and no
repeat starts; a repeat never certifies writer completion. The reflector writes a
warning when such an obligation begins.

*The final steps* are the End-of-RIB request and the report. Neither carries a route, so
a failure of one is no such obligation and holds up no settlement. The replay stays owed
while the session is up, and its repeat does both steps again. That is harmless: the
engine sends the replay marker of a family once in a session, and counts one report of
the reflector. A session that ended owes neither.
<!-- source: internal/component/bgp/plugins/rr/replay_retry.go -- startOwedReplays -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- replayForPeer -->
<!-- source: internal/component/bgp/plugins/rr/output_obligation.go -- logOutputDebt -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- AnnounceReplayEOR -->
<!-- source: internal/component/bgp/reactor/peer.go -- creditAPIReadyContext -->
<!-- test: internal/component/bgp/plugins/rr/target_debt_test.go TestFailedFinalStepIsRepeated, TestFlapAtTheEndOfAReplayLeavesNoDebt -->

Unknown cached and stored output is kept on its original physical source actor.
After physical delivery has ended, all original membership is closing, and the
local enrollment gate has joined, an exact successful source-lease Release
can discharge that actor's debt: Release invalidates its lease and waits its
admitted carriers. A live source or a useful retained row cannot use that
operation as a reconciliation shortcut. A different owner/receipt never
clears it. So while the source is up, only the end of its session can end its debt.

A slow write is no such output. When the time of a forward or a relay runs out, the
engine still ends its writers and answers with the receipt that they ended. The
reflector gets that receipt in process and in another process
([cached-write errors](../api/process-protocol.md#cached-write-errors-and-joined-output)),
so the failure is reported and owes nothing. A request that reaches the engine after its
time ran out gets the receipt too. What stays unknown is a call without a valid receipt:
the engine refused the request for another reason or answered it wrongly, or the connection
failed. The connection is also closed when the engine needs more than five seconds to
end the writers after the time ran out.
<!-- test: internal/component/bgp/plugins/rr/forked_deadline_test.go TestForkedReflectorOwesNothingAfterASlowRelay -->

A departure whose outcome toward one client is unknown is owed on that client's
session. It ends with the session, because no writer can deliver to a session that is
over. The departure still goes to every other client, so nothing has to be sent again
when the debt ends.
<!-- source: internal/component/bgp/plugins/rr/output_obligation.go -- reconcileEndedOutput, noteTargetOutputFailure -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- sendDepartureBatch, handleStateDown -->
<!-- test: internal/component/bgp/plugins/rr/target_debt_test.go TestTargetDebtEndsWithItsSession, TestEndedSessionTakesNoDebt, TestFailedDepartureReachesTheOtherClients -->

*Validation changes* go to each client in a lane of its own: one worker for each client
session, which relays one change after the other. The changes are held once, in the
order in which they came, and each lane has only its place among them
(`validationQueue`). A relay reads the current state of the route, so a route that
changed twice before a lane reached it is relayed once. A lane starts with the first
change after the session came up, and ends with the session.

The relay of a change goes to the engine whatever the verdict is, when the route is in
the reflector's inventory. The withdrawal of a path that the store removed needs no row
there (`removesPath`). The engine reads the verdict itself and makes a withdrawal
of a route that is no longer eligible. A replay page leaves such a route out
(`storedRouteEligibility`).

A relay has 10 seconds. A client behind its replay fence costs none of them: the engine
queues the change and answers
([A live change outlives its call](../forward-congestion-pool.md#a-live-change-outlives-its-call)).
The exception is an announcement of a source whose session has ended. The engine holds
that one while the fence is up, so it can use all 10 seconds. Only its own lane waits.
A change that the engine queued is answered, and no lane tries it again.

| What failed | What the lane does | What tries again |
|-------------|--------------------|------------------|
| A read or a write that was refused | Keeps the change as owed and goes on with the next | The lane itself after a pause, the next change, the end of the next settlement, a source-policy phase, the end of the client's replay |
| A relay that ran out of time | Ends the pass: each of the other changes would wait as long | The same, without the source-policy phase |

A lane that still owes a change wakes itself, so a quiet network leaves no client with a
route that was rejected. The pause before the next pass is one second, and doubles from
pass to pass up to 30 seconds. A pass without a failure clears the error, and the next
failure starts at one second again. A pass that the lane started itself only logs its
failure, because the first one was raised. While the outcome of a write is unknown, no
lane relays anything, and each lane that owes a change looks again after its pause. The
pause ends with the session.
<!-- test: internal/component/bgp/plugins/rr/validation_lane_test.go TestLaneTriesAgainByItself, TestSlowClientGetsItsChangesWithNoEvent, TestLaneWaitsForAnUnknownWrite, TestPausedLaneEndsAtOnce -->

A settlement of events waits five seconds at most for the lanes, and no failed change
refuses it. The purge that follows needs no more. A queued change is no output, and its
route is not sent once it is sealed. A relay that is with the engine is in the forward
gate, which the settlement joins, and leaves it after its 10 seconds. So the relays to slow clients
cost a settlement 15 seconds at most of its 29. A source-policy phase waits until the
lanes have relayed what was queued. It passes over a client whose relay ran out of time,
and any other failure refuses it.
<!-- source: internal/component/bgp/plugins/rr/validation_lane.go -- validationQueue, runValidationLane, passLane -->
<!-- source: internal/component/bgp/plugins/rr/validation.go -- validationChanged, joinValidation, settleValidation, relayValidationChange -->
<!-- source: internal/component/bgp/plugins/rr/stored_admission.go -- storedRouteEligibility -->
<!-- test: internal/component/bgp/plugins/rr/validation_lane_test.go TestRejectedRouteIsRelayedForItsWithdrawal, TestSlowClientHoldsNoOtherAndNoPurge, TestValidationLaneEndsWithItsSession -->

An admitted reflector replay also pins its original destination actor through
its final marker/readiness return. Ordinary source-side DOWN cleanup cannot
erase that actor while a final request is still held. When the request returns,
the existing departure worker prunes the ended actor, whatever the result was.
<!-- source: internal/component/bgp/plugins/rr/replay_retry.go -- pinPeerReplay, finishPeerReplay -->


### Route-server current retained membership

RS acquires its own source lease before it queues an UPDATE. Physical DOWN
seals new source admission and queues its existing departure worker. That
worker joins the captured UPDATE lane, including overflow and its final cached
flush, before it changes the current inventory. Only the actual GR family
verdict and a successful retain action keep that source's rows. The rows keep
the original owner, physical connection, message, policy epoch and NO_LLGR bit.
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- dispatchSourceUpdate, finishSourceDown -->

Each native or text UPDATE records its message ID and NO_LLGR bit as it
installs or replaces each announced path. Untouched rows keep their original
facts. Inventory work follows the NLRI in the UPDATE, independent of how many
other paths that source already announced.
<!-- source: internal/component/bgp/plugins/rs/server_inventory.go -- applyNLRIRecords -->
<!-- source: internal/component/bgp/plugins/rs/server_withdrawal.go -- processForward, updateWithdrawalMapText -->

A source receipt identifies a session; it does not establish current route
membership. Every stored-route relay checks the exact current path and original
provenance at output admission. Cold replay can adopt an authenticated received
row only while its original actor is live and its own lease was acquired.
Cleanup closes that actor's cold admission. Removing one path cannot be undone
by a captured old page while another retained path keeps the same receipt.
<!-- source: internal/component/bgp/plugins/rs/retained_membership.go -- currentStoredRouteLocked, adoptStoredRouteLocked -->

Native departure work keeps its original destination owner and output session.
A failed required departure stays current and is retried with those same
identities. Pending departure keys outlive the final empty actor until the
actual queue handler returns; completion removes them. The last current path
releases only its original existing source lease, after admitted output joins.
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- sourceDeparture, settleDeparture, releaseEmptySource, sendDepartureWork -->


### Route-server cold replay admission

A copied receive-store page is not current route authority. An RS actor records
its applied UPDATE frontier and inventory revision in its existing current
state, after applying the whole UPDATE, withdrawals included. Before adopting
an unseen live row, RS asks the family's current owner for that exact original
owner, physical connection and route generation. The receive store's announced
eligibility command answers other families; the mandatory selecting RIB's
announced FlowSpec command answers rules even when the optional store is absent.
The request carries the actor's applied frontier. A store still behind it
answers Pending without a route verdict; another source's progress cannot
satisfy it. A FlowSpec path also matches the original message, receipt and
policy epoch. RS rechecks the same
inventory revision under the membership lock before adoption and output
enrollment. A changed revision retries the current query within the existing
finite replay deadline, before any output is admitted.
An old removed row is excluded while an unseen current sibling remains useful.
<!-- source: internal/component/bgp/plugins/rs/retained_membership.go -- checkColdRoutes, admitStoredRoutesLocked -->
<!-- source: internal/component/bgp/plugins/rs/server_withdrawal.go -- processForward -->

RS marks its process-owned source lease revoked before sending Release. A
failed or unacknowledged Release leaves one current join obligation on the
original actor, never an active lease. Live admission first retries that exact
release, then acquires the original live source again. DOWN cannot acquire.
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- acquireSourceLocked, releaseEmptySource -->


### Route-server optional replay read failure

A failed receive-store read does not suppress the selecting RIB's mandatory
FlowSpec phase. It does suppress the End-of-RIB request and the readiness report of
the original destination, because that client misses stored routes. Only a store that
is absent at the first call of the replay leaves both. Already successful page outputs
have joined. RS keeps the failed read as one obligation on that current original UP;
successful current reconciliation clears it, and goes on after the last page that was
written. A relay or final-writer failure remains required
output work and withholds readiness. Unknown remote completion prevents a
write retry until its actual original output joins. Neither condition is a
process-lifetime history or permission to write a destination successor.

Each failed read of `bgp-rs` is repeated, a page included. So is a replay that met a source
whose import policy was being changed for the whole time budget of the run. The end of a
settlement starts the repeat, and so does the same timer as in the reflector: after one
second, then with a pause that doubles up to 30 seconds while a client still owes a
replay. A repeat that fails again raises no second error. The row of the client in
`ze show doctor` has the cause of the last failure. The repeats end when the store is gone
at the start of one, after an earlier run sent the client a part of its table (`dropReplay`).
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- failReplay, recordReplayFailure, repeatOwed, retryCurrentReplays -->
<!-- source: internal/component/bgp/plugins/rs/replay_read.go -- endFailedReplay, reportFailedRead, dropReplay -->
<!-- source: internal/core/bgp/ribevents/replay_repeat.go -- ReplayRepeat.Owe -->
<!-- test: internal/component/bgp/plugins/rs/replay_policy_change_test.go TestOwedReplayRepeatsItselfInAQuietNetwork -->
<!-- source: internal/component/bgp/plugins/rs/replay_read.go -- relayReplayRead, endFailedReplay, replayWalk -->

The registered `plugin/bgp-best-route-rs-lifetime` functional driver uses real
BGP sockets with both internal and forked RS. A and B first reach the original
destination; B's ordinary withdrawal reaches it before it closes. The successor
receives A, then End-of-RIB, and useful live C. The original source's real DOWN
must withdraw A and C on that same successor socket before local API output
passes a final useful-output fence. It checks exact AS_PATH and native NLRIs,
not mock evaluator acknowledgements. Packet grouping is immaterial; duplicate
or unrelated withdrawals and any obsolete announcement are refused.
<!-- source: internal/test/fixture/bgp_best_route_rs_lifetime.go -- bgpBestRouteRSLifetime, bgpBestRouteRSWithdrawals -->


RS subscribes to the retained-cleanup namespace and registers one combined
applied-event settlement callback. The ordinary event loop only decodes and
seals exact current admission; the off-loop callback joins workers, native
departures and enrolled outputs before purging membership or releasing a lease.
It joins no running replay, and starts the owed repeats only after the purge
([RS cleanup admission and settlement](plugin-system.md#rs-cleanup-admission-and-settlement)).
An unresolved original remote completion refuses the barrier
with the captured destination owner/session and the current source cleanup obligation.
A live source cannot use a failed release/reacquire to make that uncertainty
disappear. This is a failed completion result, not permission to retry the old
write or a successful acknowledgement. A healthy original scope still joins,
releases and permits useful fresh live work.
<!-- source: internal/component/bgp/plugins/rs/server.go -- RunRouteServer, dispatchText -->
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- releaseEmptySource, acquireSourceLocked -->
<!-- source: internal/component/bgp/plugins/rs/retained_settlement.go -- settleRetainedEvents -->


### Original source catch-up before cold membership

Before its first peer-up replay page, the route reflector asks the receive
store to cover each eligible live source's last applied UPDATE at the new
destination's UP. The projection names the address, peer owner and physical
connection. It carries no routes. A pending or refused projection cannot
complete the destination's initial replay, and its retry has sent no pages.
An unregistered receive store leaves the independent FlowSpec replay available.
Historical GR routes keep their original retained membership checks.

The route server waits the same way, for the last UPDATE it took from each
eligible live source. Its source workers apply an UPDATE after the event loop
took it, so for a source that ended it waits for that worker instead. In both
plugins, a refused projection, and one that stays pending until the budget of the
replay runs out, end the replay with no page, no End-of-RIB request and an error
([the route server's wait](../bgp/structural-forwarding.md#receive-validation-and-cache-changes)).

Both run one loop, `ribevents.ReplaySourceWait`. The store's answer names the
sources it is behind for (`behind`, their positions in the question), so the next
question holds those alone, and a replay that runs out of time reports them.
<!-- source: internal/core/bgp/ribevents/replay_wait.go -- ReplaySourceWait.Run -->
<!-- source: internal/component/bgp/plugins/rs/replay_sources.go -- replaySourcesLocked, waitReplaySources -->
<!-- source: internal/component/bgp/plugins/rs/replay_read.go -- endFailedReplay -->
<!-- source: internal/component/bgp/plugins/rr/replay_sources.go -- captureReplaySources, waitReplaySources -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/replay_sources.go -- replaySourceProgressCommand -->

The existing eligibility request may carry `after-msg-id` on a query naming
the original peer owner and physical connection. The receive store checks its
current `sourceLive.processedMsgID`, advanced only after the whole typed or
JSON UPDATE has committed its effects. Withdraw-only and empty UPDATEs advance
that position too. An unrelated source's larger message ID cannot satisfy it.
Duplicate UP on the same physical connection preserves the position; a new
physical connection starts at zero, with two exceptions. There is no retained
route-removal history.

- An UPDATE can reach the store before the state-up event of its connection: an
  `update-delay` release delivers the up beside the read loop. The store keeps
  the highest such number for each peer owner, answers from it, and the up takes
  it over. A removed peer drops it.
- A reload can attach the store to a running session, and a restarted store
  finds its sources up. The attached up carries `attached-after`, the last UPDATE
  the session had carried, and the count starts there: none at or below it
  follows. The store's position over the whole stream moves to that number too,
  because a quiet source sends nothing that would move it. The up of a restarted
  store carries no number when the source cannot send its routes again. The store
  lacks them, and stays behind for that source until it sends an UPDATE or starts
  a new session.

  Two gaps stay open. The store counts as covering that number before the source
  has answered the ROUTE-REFRESH, because a plain ROUTE-REFRESH has no end marker
  (RFC 2918). A route-server client that comes up in between reads a store with
  no routes and gets its End-of-RIB first, then the routes as the source sends
  them. RFC 4724 Section 4.2 makes a client that retains stale routes drop them
  at that marker. And a withdrawal that a source sends while no `bgp-rs` runs
  reaches no client: a ROUTE-REFRESH brings back announcements, never a
  withdrawal.
<!-- source: internal/component/bgp/plugins/adj_rib_in/source_state.go -- sourceLive, earlyProgress, recordSourceStateWithFactsLocked, noteSourceProcessed -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- recordPeerStateWithFacts -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/source_progress_start_test.go TestAttachedStoreCountsFromWhereItsFeedStarts, TestUpdateAheadOfItsStateUpCounts -->
<!-- test: internal/component/bgp/plugins/rs/replay_attached_store_test.go TestPeerUpReplayCompletesFromAnAttachedStore -->

If an original source is live but its processing has not reached the requested
minimum, the whole existing eligibility answer is `pending: true` with no
answers. This is neither eligible nor absent. A caller retries only its current
query within its existing request context before adopting a cold stored route.
Missing or mismatched original source identity is an error. A provider without
an authoritative progress reader refuses a nonzero minimum.
An ended source is no live source, so a query for its route names no minimum:
`bgp-rr` and `bgp-rs` send zero once the session is down. The route a graceful
restart retained is then judged by its own message ID and by the exact
membership the caller holds.
<!-- source: internal/component/bgp/plugins/rr/rr.go -- progressFloorLocked -->
<!-- source: internal/component/bgp/plugins/rs/peer.go -- progressFloorLocked -->
<!-- test: internal/component/bgp/plugins/rr/ended_source_floor_test.go TestEndedSourceOwesNoReceiveProgress -->
<!-- test: internal/component/bgp/plugins/rs/ended_source_floor_test.go TestEndedSourceOwesNoReceiveProgress -->
The mandatory selecting FlowSpec provider has the same whole-request contract:
`FlowSpecQuery.AfterMsgID` and `FlowSpecAnswer.Pending`. It reads one scalar
`processedMsgID` on the existing RIB `peerMeta` physical actor, after the whole
original typed or full JSON UPDATE's mutation and selection effects. The command
answers from its actual manager instance. Every query tuple is checked before
Pending, which carries neither results nor route snapshots. Both local lookup
and framed command paths retain Pending rather than infer absence.
<!-- source: internal/component/bgp/plugins/rib/rib_source_progress.go -- sourceProgress, noteSourceProcessed -->
<!-- source: internal/core/bgp/ribevents/flowspec_remote.go -- AnswerFlowSpecFor, LookupFlowSpecRequest -->

Bound cold stored relay captures only its original live physical source's
receive publication cut, waits before dispatch or writer locks, then checks
the actual provider's applied floor under the original finite context. Live
cached forwarding and ordinary selection never wait on their own callbacks.
An ended original needs its existing process-owned retained lease; it never
waits on or reads processing authority from the same Peer's successor.
<!-- source: internal/component/bgp/reactor/relay_cold_source.go -- coldBoundRelaySource, retainedColdRelaySource -->

Only a bound request reaches that lease, so every SENT replay `bgp-rib` issues
to a destination that is not an ordinary one is bound: the legacy
ROUTE-REFRESH replay, `clear bgp rib out` and the auxiliary rail of `clear bgp
rib out-excluding-owner`. Each takes its selector, `destination-owner` and
`destination-session` from one capture of the destination (`replayDestination`),
made under `peerMu` with the Adj-RIB-Out read, and rechecks that capture before
every request, so a replay stops at a destination Session that ended and never
writes a same-address successor through the old tuple. A forwarded route of a
retained source that is down is then re-advertised under the lease; unbound,
the engine would refuse it for want of a live source. A peer with no captured
Session keeps the unbound form.
<!-- source: internal/component/bgp/plugins/rib/rib_replay_destination.go -- replayDestination, replayDestinationLocked, sendReplay -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- replayLegacyRefresh -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- resendGroupsWithCursor -->

The engine refuses a BoRR that comes before the End-of-RIB of its family
(`rpc.ErrEndOfRIBNotSent`). On that refusal the legacy ROUTE-REFRESH replay,
`clear bgp rib out` and the bound peer-group replay send no route and no EoRR.
`bgp-rib` keeps the family for that session, one entry however often it is asked
for, and the worker of `runAggregateRetries` answers it. The worker runs beside
the event loop, so it waits for the sent event of the End-of-RIB: until that is
applied, a route sent before the End-of-RIB can be missing from the Adj-RIB-Out,
and an EoRR would make the peer remove that route. The event names the session
it was written on, and one of another session counts for nothing. When it is
applied the worker wakes at once and sends one BoRR, the routes of the
Adj-RIB-Out as it is then, and one EoRR.

The engine can also accept a BoRR while those events are still queued behind the
ROUTE-REFRESH itself. So the replay keeps the family in the same way, without
asking for a BoRR, as long as the event is not applied (`postponeForSentEvent`).
`clear bgp rib out` and the bound peer-group replay wait for the event in the same way.
They apply the queued events once, before they run (`ForwardToPluginAfterEvents`), and
then serve the neighbors one after another. A neighbor that is served late can have been
sent routes after that. The answer names the family as postponed, with the reason
`RefreshPostponedForSentRoutes`. When the engine then refuses the BoRR because the
End-of-RIB has not left, the reason of the kept family becomes
`RefreshPostponedForEndOfRIB`. `clear bgp rib out-excluding-owner` keeps nothing, so it
fails such a family at once and sends nothing of it (`errBoRRHeldForSentRoutes`). Its
error names `clear bgp rib out` for that neighbor and family, which ends the wait.

`bgp-rib` answers at
once where the wait has no use: the neighbor negotiated no Enhanced Route Refresh, or
`bgp-rib` joined the session while it ran (`awaitsSentEvent`). It reads what the
neighbor negotiated from `bgp:negotiated` (`noteRouteRefresh`). When a bus filter
keeps that event from it, it does not wait, and a refresh at the start of a session
can then leave out a configured route.
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_postponed.go -- awaitsSentEvent, postponeForSentEvent, noteRouteRefresh, endSentEventWait -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- resendFamiliesBracketed -->
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_offers.go -- openExcludedRefresh -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_refresh_sent_event_test.go TestRefreshWithoutSelectingOwnerWaitsForSentEvent, TestClearRIBOutWaitsForSentEvent, TestRefreshWithoutSelectingOwnerWaitsOnce, TestRefreshWithoutSelectingOwnerThatDoesNotWait -->
<!-- test: internal/component/bgp/plugins/rib/rfc7313_refresh_marker_refused_test.go TestOwnerExcludedResendFailsBeforeSentEvent -->
<!-- source: internal/component/plugin/dispatch/command.go -- ForwardToPluginAfterEvents -->

A ROUTE-REFRESH can also come before the UP event of its session, because the
startup convergence hold keeps that event back while the engine passes a
ROUTE-REFRESH on at once. `bgp-rib` then has no destination to answer it on. It keeps
the family for that session, once however often it is asked for
(`keepEarlyRefresh`), and logs it as postponed. The UP event says who answers
(`answerEarlyRefreshes`): the selected worker for an ordinary destination, which sends
the first routes before the refresh and then waits for the sent event of the End-of-RIB
(`sentEventOwed`), or the kept family above for any other one. With
`rib from disable` the reactor had the request itself, so `bgp-rib` drops it. A
neighbor without Enhanced Route Refresh gets the routes a second time, without
markers. The DOWN of the session drops what was kept, also when no UP event came. A bus
filter can keep both events from `bgp-rib`, so a request also drops what an earlier
session of the same owner asked for.
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_postponed.go -- keepEarlyRefresh, takeEarlyRefreshes, answerEarlyRefreshes -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- queueSelectedRefresh, rememberRefreshSession -->
<!-- test: internal/component/bgp/plugins/rib/rfc7313_refresh_before_peer_up_test.go TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB, TestRFC7313RefreshBeforePeerUpWithoutSelectingOwner, TestRefreshBeforePeerUpEndsWithItsSession, TestRefreshWithoutPeerStateKeepsOneSession -->

An End-of-RIB that a raw packet carried publishes no sent event. So after every
10 seconds without the event the worker asks the engine for the BoRR. A refusal
means that no End-of-RIB is sent, and it goes on waiting. When the engine accepts
that BoRR, no route follows it. One second later the worker starts again with a
new BoRR and sends the whole answer, with or without the event. No later refresh
of that family waits for the event again (`endSentEventWait`). A peer may
receive a BoRR at any time (RFC 7313 Section 4). Every entry goes with its
session. `clear bgp rib out-excluding-owner` fails such a family at once and
keeps nothing.

The peer removes at the EoRR every route it was not sent again, so these three
refreshes send it only when each route was sent, withdrawn or settled
(`finishRefresh`). What an offer that failed does to its family:

| Why the route did not leave | The other routes | The family |
|-----------------------------|------------------|------------|
| An election owes it, a newer write overtook it, or its source can no longer send it | Sent | Kept |
| Its source sent it again during the offer, so the RIB cancelled that offer | Sent | Kept. The new route is offered |
| Its export filter gave no answer, and has `on-error reject` | Sent | Failed, with no EoRR and nothing kept, also when another route is owed |
| Its recorded export input or its key cannot be read | Sent | Failed. The peer holds the route, so an EoRR would remove it |
| Any other refusal of the engine | A ROUTE-REFRESH stops where the engine has replay transactions. The two commands go on | Failed, with the engine's reason |
| Policy withdrew it earlier, and it is refused now for any reason but the next two rows | Sent | Goes on. The route is settled |
| The answer to its offer was lost each time | As for any other refusal. No further route that policy withdrew is offered | Failed |
| The session ended | Not sent | Ended |

*A marker that does not leave.* When the BoRR is refused for another reason than the
End-of-RIB, an ended session or a running owner-excluded command, no route and no
EoRR follows, and the family fails. A refused EoRR fails the family too. The same
holds for `clear bgp rib out-excluding-owner`. Its error says what the peer was left
with: after a refused BoRR the peer was sent nothing and keeps its routes
(`errBoRRNotSent`). A neighbor without Enhanced Route Refresh is owed no marker, so
the engine does not ask whether that neighbor's bus filter takes `bgp:refresh`, and
its refresh goes on (`SendBoundRefreshInInstance`). When the answer to the BoRR was
lost, the BoRR can have left
(`errBoRRUnanswered`). It then marked the routes that another refresh of the family
sent before it. So that other refresh sends no EoRR and starts again as a whole,
whichever of the four refreshes lost the answer. The one that lost it fails.

*The routes are read after the BoRR was accepted* (`resendFamilyBracketed`,
`answerRefresh`, `resendExcludedFamily`). The BoRR marked every route sent before
it. A route missing from an earlier read would be removed at the EoRR.

*The routes are read after their sent events were applied* (`refreshReadable`). `bgp-rib`
learns of most sent routes from sent events, and a ROUTE-REFRESH is handled on the
goroutine that applies them. A new prefix can leave after the ROUTE-REFRESH was queued and
before the BoRR. Its sent event is then behind the ROUTE-REFRESH, and the Adj-RIB-Out does
not have the prefix when the BoRR is accepted. So the answer to the BoRR names the last
UPDATE that left on that session before it (`last-update-id`). `bgp-rib` keeps the message
ID of the last sent event that it applied for each session (`noteSentApplied`). The events
of a session come in the order of the writes, so an event with that ID or a later one says
that `bgp-rib` has handled the event of every UPDATE ahead of the BoRR. It does not say that
each of them was stored. An event that `handleSent` refuses counts as handled, and an event
that was lost on its way to a forked `bgp-rib` is passed over by the next one. The routes of
such an event are missing from the answer, and the neighbor removes them at the EoRR. Ze
reports a refused event as an internal defect.

| When the BoRR is accepted | What happens |
|---------------------------|--------------|
| The event of that UPDATE is applied, or no UPDATE was named | The routes and the EoRR follow at once |
| It is not applied, in a ROUTE-REFRESH, `clear bgp rib out`, the peer-group replay or a kept refresh | The family is kept with its BoRR sent (`refreshUnread`), and the caller returns. The event wakes the worker, which sends the routes and the EoRR between the same markers (`answerOpened`). A command says `RefreshPostponedForSentRoutes`. A new request for the family meanwhile is answered by the same routes, because they are not read yet |
| It is not applied, in `clear bgp rib out-excluding-owner` | The command looks again each second, with its other families meanwhile, until its 30 seconds end. Then the family fails with no EoRR |
| It is still not applied 10 seconds after the BoRR of a kept family | The recorded routes leave and no EoRR does (`errSentRoutesUnrecorded`), because Ze knows that a route is missing. The neighbor keeps what it was not sent again. Ze logs the failed family under `doctor-bgp-selected-output`. The family stays owed, as below |

*The family stays owed* (`owedRefresh`). The event can be late and not lost, when `bgp-rib`
has a long queue. A neighbor can remove stale routes at its own upper bound (RFC 7313
Section 4), and it then loses the route that Ze did not send again. So when that event, or a
later one of the session, is applied, `bgp-rib` sends one whole new refresh: BoRR, all
routes, EoRR (`startOwedRefreshesLocked`). The retry worker sends it, or gives it to the
worker of an ordinary destination. That refresh follows the same rules, so it can end
without an EoRR too, when its own last UPDATE is late. Each repeat needs an event that was
applied, and at least 10 seconds lie between two of them. A new request meanwhile is
answered at once, with a BoRR of its own. The end of the session drops what is owed.

When two refreshes of a family run side by side, the kept one starts again a second later
with a new BoRR (`restartSoon`).

A neighbor without Enhanced Route Refresh gets no BoRR and removes nothing, so no UPDATE is
named and nothing waits. An opaque raw packet publishes no sent event, and it is never
named. When `bgp-rib` joined a session that ran, the last UPDATE can have left before. Its
event then never comes, and the refresh ends without an EoRR, because `bgp-rib` does not
have the routes that were sent before it joined. For that reason nothing is owed on such a
session: a later event would start a refresh that nobody asked for, and the neighbor would
remove those routes at its EoRR. The worker of an ordinary destination
follows the same rule ("A refresh waits for the sent event of the last UPDATE before its
BoRR").
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_sent_order.go -- noteSentApplied, refreshReadable, refreshUnread, errSentRoutesUnrecorded, owedRefresh, oweRefreshLocked, startOwedRefreshesLocked, oweSelectedRefresh -->
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_postponed.go -- restartSoon, settlePostponedRefreshLocked, attemptPostponedRefresh -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_sent_order_test.go TestRefreshIsSentAgainAfterLateEvent, TestSecondRefreshBesideOneThatWaitsIsAnsweredSoon -->
<!-- source: internal/component/bgp/reactor/destination_marker.go -- sendBoundMarker -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_sent_order_test.go TestRefreshWaitsForRoutesSentBeforeTheBoRR, TestKeptRefreshWaitsForRoutesSentBeforeItsBoRR, TestRefreshWhoseSentEventNeverComesEndsWithoutEoRR, TestOwnerExcludedResendWaitsForRoutesSentBeforeTheBoRR, TestOwnerExcludedResendRestartsRefreshThatWaits, TestRefreshOfSessionJoinedLateSendsNoEoRR -->

*A route that policy withdrew earlier* is offered after the others, by a
ROUTE-REFRESH, both commands and `clear bgp rib out-excluding-owner`, because policy
can permit it again (`offerPending`). A peer or a family that holds only such routes
gets its markers too. The peer was sent the withdrawal, so no BoRR marked the route
and no EoRR can remove it. That is why a refusal settles it, a filter without an
answer included. Ze logs the first reason of each refresh and the number of routes
under `doctor-bgp-selected-output`. A route that only waits for an election is not
logged. The entry stays, and the next refresh offers it again. `resent` counts a
route that the peer holds again. One that stays withdrawn is in neither count.

*The typed causes* `failure-cause` 4 (`rpc.ErrRouteUnsettled`) and 5
(`rpc.ErrRouteSourceEnded`) say that the engine left an offered route alone. In a
refresh they end the transaction of that key at once, because the kept family offers
it again. A replay outside a refresh keeps its eight tries for cause 4.

*A kept family* is the same entry as above, now with the prefixes it owes
(`refreshOffers`). The worker offers them again every second between the same
markers, each with the row of that moment. A prefix with no row is settled,
because the peer was sent its withdrawal. One EoRR leaves when none is left. No
event handler and no command waits: an election round waits until `bgp-rib`
applied its queued events. A new request for the family starts the whole answer
again with a new BoRR, once routes of it were offered. Ze logs a kept family at Info, and again when the reason for
the wait changes.

*A failed family* is an error of `clear bgp rib out`, once every destination was
served, and the result `failed` of the peer-group replay. A ROUTE-REFRESH and a
kept family have nobody to tell, so Ze logs it under
`doctor-bgp-selected-output`. The route is not offered again until the next
refresh. Only a family that failed because a sent event was late gets that refresh by itself
("The family stays owed" above).

*A filter that hangs is waited for once* in the refresh of one family. After an
answer with `filter-timed-out`, or an answer lost after the 10 seconds of its
request, every later offer of that family carries the metadata
`skip-plugin-filters`. A kept family takes that along. Another family and the next
refresh start without it. A lost answer makes `bgp-rib` offer the route again: once
more after each lost answer on plain commands, and up to eight times in all with
replay transactions.

*One pair of markers at a time.* Each BoRR that was accepted, or whose answer was
lost, counts a generation of its family and session (`refreshBracket`), and only the
refresh that sent the last BoRR sends an EoRR. While `clear bgp rib out-excluding-owner` runs, a family whose
BoRR it sent is held: a refresh that arrives is kept, and a kept one starts again
as a whole after the command.
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_offers.go -- refreshOffers, finishRefresh, resumeRefresh, refreshBracket, openRefresh, openExcludedRefresh, offerPending, offerWithdrawnRoutes -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- outboundResend, resendFamilyBracketed -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_offers_test.go TestRefreshKeepsRouteTheEngineHoldsBack, TestRefreshReadsItsRoutesAfterTheBoRR, TestRefreshFailsForRowItCannotRead -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_withdrawn_test.go TestRefreshOffersRouteThatPolicyWithdrew, TestRefreshSettlesRouteThatPolicyWithdrew, TestRefreshWaitsForRouteReplacedDuringItsOffer -->
<!-- test: internal/component/bgp/plugins/rib/rfc7313_refresh_marker_refused_test.go TestRefreshFailsWhenMarkerDoesNotLeave, TestOwnerExcludedResendSaysWhatFailedMarkerLeft, TestRefreshStartsAgainAfterBoRRWithoutAnswer, TestRefreshStartsAgainAfterOverlappingBoRRWithoutAnswer -->
<!-- test: internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go TestRefreshEndWaitsForOwedPrefix, TestRefreshWithoutFilterAnswerSendsNoEoRR -->
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_postponed.go -- postponedRefresh, postponeUnfinished, markEndOfRIBApplied, attemptPostponedRefresh, settlePostponedRefresh -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- beginRefresh, answerRefresh -->
<!-- source: internal/core/bgp/ribevents/postponed_refresh.go -- PostponedRefresh, RefreshPostponement -->
<!-- test: internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go TestPostponedRefreshWithoutTheSentEvent -->

An unappliable original UPDATE records a failed processing gap on that same
physical RIB actor. The scalar position does not advance across it, and a later
higher valid message cannot certify current absence through the missing input.
Duplicate UP preserves the failure; only a new physical actor resets it. This
is explicit unknown application state, separate from retryable Pending lag.
 Once caught up,
the ordinary exact route/message verdicts retain their existing meaning.
<!-- source: internal/core/bgp/ribevents/gate_remote.go -- EligibilityQuery, EligibilityAnswer, AnswerEligibility -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- eligibilityProgress, eligibilityAnswerCommand -->


### Original source terminal removal and late validation

`removed` (`rpc.ReasonPeerRemoved`) is an owner-terminal state event: its original nonzero
`peer-owner` ends every current and retained connection of that logical peer,
even when no physical session is active. Adj-RIB-In joins its direct replay
before removing that owner's installed routes, pending routes, early decisions,
source-policy transaction and denial bound, current state and validation
metadata. Another owner at the same address and manual observations remain.
Connection zero never selects all physical connections on an ordinary DOWN.
<!-- source: pkg/plugin/rpc/enums.go -- ReasonPeerRemoved -->

A validation decision can precede an UPDATE while its original connection is
UP. After source cleanup, a decision is admitted only for the exact original
generation of bytes still held in the receive store, including retained GR
input. An absent source cannot recreate early decisions or policy metadata.
The store keeps no completed-owner history to make this refusal.
<!-- source: internal/component/bgp/plugins/adj_rib_in/source_state.go -- endSourceOwner, sourceDecisionAdmittedLocked -->

An address-wide stale purge captures original retained lease addresses before
taking the mutation lock, including independently owned sources at one address.
The current stable-owner population determines which candidates it removes;
the address lookup grants no send or source authority. Post-mutation capture
and final writer joins retain their existing source-operation holds. Lease
and dispatch calls run outside the peer lock.
<!-- source: internal/component/bgp/plugins/rib/rib_source_lease.go -- receiptsAtAddress, receiptsForPeer -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- purgeStaleCommand -->

Learned-only export-policy reoffers read each destination's elected scoped
winner. A common learned key displaced by a local origin in that scope does
not cause the local origin to be sent again. Other learned keys remain
eligible for the existing reoffer, and unrelated scopes keep their output.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- selectedDispatch.run -->


An original physical GR cleanup also keeps auxiliary SENT withdrawal debt on
its existing live source leases. Before input removal, every such row must
carry its original destination session; current peer metadata cannot fill a
missing session. One shared batch owns its encoded native commands, original
destination owner/session and sent-owner-message. The command and existing
lease worker join that same batch outside RIB/storage locks. Lease release is
refused until every original auxiliary withdrawal and selected worker has
joined. A positively completed batch immediately clears its owned commands and detaches
from every attached live lease, including untouched references that settlement
skips. Ready, held and UNKNOWN batches remain. There is no completed-source
ledger or separate retry worker; pruning takes only the existing lease mutex,
after releasing the batch mutex, and performs no engine I/O.

A SENT row that the selected worker of its destination wrote is no auxiliary
output while that worker serves the Session (`selectedWorkerOwnsSentLocked`). No
lifecycle removal withdraws such a row. The removal publishes the new selection,
and the worker replaces or withdraws the route. The row goes with the sent event
of that write. A second withdrawal would start an election at a neighbor that
needs none, and after one failed event of `bgp-rib` no election can run, so Ze
would reset that neighbor's session at an End-of-RIB.
<!-- source: internal/component/bgp/plugins/rib/rib_sent_lifecycle.go -- selectedWorkerOwnsSentLocked -->
<!-- test: internal/component/bgp/plugins/rib/rib_source_selected_row_test.go TestSourceRemovalLeavesSelectedRowToItsWorker -->

A positive original constrained SDK answer follows the engine's synchronous
bound-maintenance path. The withdrawal names the sent receipt, so it reaches a client
whose replay fence is up and does not wait for the changes that the fence keeps
([what a bound write waits for](../api/process-protocol.md#what-a-bound-write-waits-for)).
Zero withdrawals or a missing answer is not proof.
A known local NotDispatched or validated joined failure can retry the original
target. UNKNOWN retains the original request and deadline, refuses cleanup and
blocks blind retry: another target's DOWN, current absence, cancellation ACK or
a later call's NotDispatched cannot settle an earlier original writer.

A neighbor that was sent the route can be down when the cleanup runs, because its
DOWN keeps its SENT rows, or it can leave meanwhile. The engine then refuses the
withdrawal with `failure-cause` 1, and that settles it: the withdrawal is bound to
the Session that was sent the route, and the neighbor loses the route with that
Session. The cleanup goes on and releases the source lease. It cannot wait for the
DOWN of a neighbor that leaves, because `bgp-gr` gets each DOWN before `bgp-rib` and
can be waiting for this same cleanup. The same refusal without the cause stays
UNKNOWN. This is wider than what a selected destination accepts
(`selectedDestination.sessionEnded`), whose worker has other requests that the
engine can refuse with the same cause on a live Session.

<!-- source: internal/component/bgp/plugins/rib/rib_source_sent_output.go -- ribSourceSentOutput, joinPhysicalSentAttempt -->
<!-- test: internal/component/bgp/plugins/rib/rib_source_auxiliary_test.go TestGRSourceAuxiliaryOutputOwnsOriginalLease -->
<!-- test: internal/component/bgp/plugins/rib/rib_source_auxiliary_pruning_test.go TestGRSourceAuxiliaryDebtPrunesOnlyCompletedBatches -->

### Owner-excluded operational replay

`clear bgp rib out-excluding-owner owner <id> [family <afi/safi>]` omits one
configured destination owner, including when another owner shares its address.
It captures each remaining live owner's current UP receipt before output.
Ordinary destinations use their existing selected refresh worker, including
its configured-announcement replay and final End receipt. Omitting the family
also includes families carrying only configured announcements or eligible
pending desired configured entries. Auxiliary destinations keep every group
bound to its captured owner and session through bound Begin, route, and End
requests; a replaced destination cannot lend its successor to the rest of that
bracket. A full current-policy run consumes the original export input, while an
opted-only stale run consumes the sent attributes; a policy denial is scoped to
the held sent receipt. The command captures only the destinations and their
families first. It reads the routes of a family once that family's BoRR left and the
sent events of the UPDATEs before that BoRR are applied. While a
destination still waits for the sent event of the End-of-RIB (`awaitsSentEvent`), the
family fails at once. No BoRR is asked for, nothing is kept, and the error names
`clear bgp rib out` for that peer and family as the repair. A
previously policy-withdrawn auxiliary route has no SENT bytes and is included only
while its source still offers it (still excluding the named source owner). Full policy can restore it on that same session; continued
denial sends no further withdrawal, and source or destination retirement
removes it. An unchanged authenticated output cut permits a conditional
restore; a cut gap refuses the old proof and requires a fresh current-owner
offer (`renew`).

The destination holds every SENT row, so a row that was not sent again withholds
End (RFC 7313 Section 4: no EoRR). The command goes on with the other rows, families and
destinations. With replay transactions, a row that waits is offered again after all of them
had their turn. On plain commands it is offered again after the other rows of its group,
and the later groups wait. What the command does with such a row first:

| Why the row did not leave | With replay transactions (`offerExcludedRows`) | On plain commands (`resendExcludedGroupLegacy`) |
|---------------------------|------------------------------|-------------------|
| Its source sent the route again during the offer (`errReplayReceiptOvertaken`) | Offered again after 1 s | Answered as `failure-cause` 4 |
| `failure-cause` 4, or with transactions an export policy or output cut that changed | Offered again at once, eight tries in all, then again after 1 s | Offered again after 1 s |
| `failure-cause` 5 | Offered again after 1 s | Offered again after 1 s |
| Any other refusal | The family fails, and its other rows are still sent | The same |
| A lost answer | Eight tries, then the family fails and its other rows are not offered | The family fails |
| Its sent attributes or its export input cannot be read | The family fails | The family fails |

Before each offer that follows the 1 s wait (`ownerExcludedRetryDelay`), the
command checks `currentRefreshSession` and reads the SENT row again under `peerMu`,
between the same markers. A row withdrawn meanwhile is settled. A row that is still
not sent when the command's 30 s budget ends fails the family. An election that owes the
prefix is one such reason. This command never leaves a route to an election and never
answers *postponed*. After an answer with `filter-timed-out`, the later offers of that
family carry `skip-plugin-filters`.

A route that policy withdrew earlier is offered after the SENT rows. It withholds End
only when the answer to its offer was lost, the session ended, or the 30 s ended. Any
other refusal settles it, because the destination does not hold the route and no EoRR
can remove it (`offerPending`). Ze logs the number of those routes and the first
reason once for each family under `doctor-bgp-selected-output`.

No same-session replay emits an initial readiness report. On success the command
reports refreshed and refused destination counts. A destination that negotiated
none of the families is in neither count, and the command does not wait for it
beyond the engine's answer. When any destination fails
(ordinary or auxiliary), it returns one `*opererr.Error` counting the failed
destinations on the problem line, listing one why line per failed family of a destination
naming its peer, family, and cause, and selecting one fix command by strict
precedence:

| What failed | Fix |
|-------------|-----|
| `selectedDispatch`, fatally | The restart of the plugin |
| One family of one live destination | `ze clear bgp rib out <peer> family <afi/safi>` |
| Several families of one live destination | `ze clear bgp rib out <peer>` |
| Two or more live destinations | The command as typed |
| Only destinations whose session ended | `ze show bgp peer \| limit ip <address>` |

The end of a session counts for each failure of that destination, also for one that
came before the end (`markEndedDestinations`): the next session gets the routes again.
A family can hold a full table, so its line names the first row that did not settle and
counts the others. With replay transactions, rows that the command never came to are
counted apart.

Another destination's success does not clear the error. A destination whose
replay settles an engine refusal with `failure-cause` 1 counts as refused at
once, never as refreshed.
<!-- source: internal/component/bgp/plugins/rib/rib_resend_excluding_owner.go -- parseOwnerExcludedResend, capture, selected, resend, resendExcludedSent, resendExcludedFamily, offerExcludedRows, resendExcludedKeyTransactional, resendExcludedGroupLegacy, endExcludedFamily, markEndedDestinations, buildFailureError -->
<!-- test: internal/component/bgp/plugins/rib/rfc7313_rib_source_readvertise_test.go TestExcludingOwnerResendRetriesOwedPrefix, TestExcludingOwnerResendGoesOnAfterFailure, TestExcludingOwnerErrorNamesOneRoute, TestExcludingOwnerErrorRepairsOneNeighbor, TestExcludingOwnerSessionEndsAfterFailure -->
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_offers.go -- offerPending, offerWithdrawnRoutes, logStillWithdrawn -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_withdrawn_test.go TestOwnerExcludedResendReadsItsRoutesAfterTheBoRR, TestRefreshOffersRouteThatPolicyWithdrew, TestRefreshSettlesRouteThatPolicyWithdrew, TestRefreshFailsWhenOfferOfWithdrawnRouteIsLost -->
<!-- test: internal/component/bgp/plugins/rib/rib_route_left_alone_test.go TestOwnerExcludedResendRetriesRouteLeftAlone, TestOwnerExcludedTransactionWaitsForRouteLeftAlone -->

### L3VPN PE Control Plane

Inside the single multi-VRF `bgp-rib` process, `l3vpnPEController` implements RFC
4364 / RFC 4659 PE VPNv4 (`1/128`) and VPNv6 (`2/128`) control-plane import
and export across both BGP-enabled and non-BGP customer VRFs.

**RT Import (`vpnImportStore`):** Best-path VPN winners in `default` are
captured under `peerMu` and dispatched outside all locks (`applyDefaultVPNBestSnapshot`).
Each VRF stores imported candidates in `vpnImportStore` keyed by `(rd, fam, pfx)`
so identical customer prefixes under distinct PEs/RDs participate in BGP
best-path selection without overwriting one another. Non-matching Route Targets
are discarded from every VRF (and from `defaultVPN` unless the default instance
is an explicit RFC 4456 Route Reflector). Matching routes install into the VRF's
Loc-RIB under `vpnLocRIBInstance` (`bgpLocRIBInstance + 3`) with `Labels: [vpnLabel]`,
`NextHopTableID: 254`, and unmapped RFC 4659 Section 3.2.1.2 next-hops
(`parseNextHopAddr` / `mpNextHopAddr` calling `addr.Unmap()`), and originate into
CE BGP peers via `update hex attr set <raw> nhop set self`.

**Export & RFC 4364 Security:** Customer routes from CE BGP peers and non-BGP
VRFs share zero-copy `attrpool.Handle` attribute bundles (`overrideEntryExtCommunities`
keeps `ASPath`, `Origin`, `Communities`, `LargeCommunities`, and unknown
transitive `OtherAttrs` untouched while replacing `ExtCommunities`). Default
export strips CE-supplied Route Targets, preserves non-RT extended communities
such as Site-of-Origin (Section 7), enforces `allow-ce` when non-empty by
dropping unauthorized CE routes, and gates VPNv4/VPNv6 origination on
synchronous `l3vpnLabelAllocator.EnsureVRFLabels` installation. Co-located VRF
matches distribute directly on the PE with `NextHopTableID: srcTableID` and no
MPLS label (Section 4.3.6), while skipping imported VPN paths and `vrf-leak`
entries (`NextHopTableID != 0`) to prevent forwarding loops.

**Non-BGP VRF Parity:** Instances with `route-distinguisher` or `route-target`
and no `bgp { }` block autoload `bgp-rib` via `AddConfigNeed` on `network-instance`
and run a coalescing worker over `locrib.Table(tableID)` in-process or
`<proto>:route-change` batches (`redistevents.RouteChangeBatch`) +
`routeinstall.NewForTable(tableID)` when forked.

<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_config.go -- parseL3VPNPluginConfig, parseDefaultRouteReflector -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_pe.go -- l3vpnPEController, reconcileL3VPN, handleL3VPNBusEvent -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_import.go -- vpnImportStore, parseVPNWireNLRI, syncCEOrigination -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_export.go -- overrideEntryExtCommunities, sanitizeCEExtCommunities, distributeSamePE -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_nonbgp.go -- ensureNonBGPVRF, applyNonBGPRouteBatch, reconcileNonBGPImportedPrefix -->
<!-- test: internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go TestL3VPNPEImportExportEndToEnd -->
<!-- test: internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go TestL3VPNPEZeroCopyAttributesAndCEBGP -->
<!-- test: internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go TestL3VPNNonBGPVRFInProcessAndForked -->
<!-- test: internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go TestL3VPNConfigValidationRefusals -->
<!-- test: internal/component/bgp/plugins/rib/rib_l3vpn_pe_test.go TestL3VPNBestChangeUnmapsIPv4MappedNextHop -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The RIB owes no order between different prefixes it sends together: selected output to one destination owes no order between UPDATEs for different prefixes, and the tests that depend on that order are relaxed to accept either order. The order of one prefix (an announcement then its withdrawal, a route then its replacement) is still owed. | A functional test that asserts a wire order between two different prefixes for one destination that the RIB can hold pending together, with no barrier between the steps that produce them (consecutive `seq` groups or `ordered=` needles). A test relaxed for this decision that drops any content assertion. Sending a later state of one prefix to a destination before an earlier one. | plan/records/ruling-rib-selected-output-prefix-order.md | 2026-12-04 |
