# Replay Cursor: batching the Adj-RIB-Out replay

When a BGP peer reconnects, the RIB plugin replays its stored Adj-RIB-Out to the
engine. The old path issued one `UpdateRoute` RPC per route, each costing about
100 to 200 microseconds in JSON marshal, text tokenization and NLRI parsing. A
peer holding 100K routes blocked for about 10 seconds. The dominant cost was per
call, not attribute encoding, so the goal was to cut the call COUNT from
O(routes) to O(distinct attribute sets).

<!-- source: internal/component/bgp/plugins/cmd/update/cursor.go -- cursor handler, cursor state, clearCursorsOf -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- grouped collection, delta formatting, sorted replay -->

## The decisions

**A stateful text protocol with delta encoding, not a DirectBridge binary
protocol.** `update cursor` stays inside the existing dispatch path, works for
an external plugin, and can be logged and read.

**`update cursor` is a fourth encoding mode in the `handleUpdate` switch, not a
separate `replay` command tree.** It reuses the existing YANG registration and
dispatch through one switch case.

**Cursor state is a package-level `sync.Map`, not a field on `CommandContext` or
`Process`.** Handlers are stateless by existing convention, and this keeps the
cursor from coupling to plugin infrastructure.

**`del <attr>` came back in cursor mode only.** `update text` removed `set` and
`del` on purpose, and it keeps that simplicity.

**A cursor belongs to one process and one peer selector.** The process name is
kept as a separate field beside the peer selector and never joined with it into
one text. The end of a process named `name` therefore leaves the cursors of a
process named `name:x`, and those of the operator, untouched.
<!-- source: internal/component/bgp/plugins/cmd/update/cursor.go -- cursorID, clearCursorsOf -->
<!-- test: internal/component/bgp/plugins/cmd/update/cursor_instance_test.go TestCursorCleanupStopsAtItsOwnProcess -->

**Cleanup registers through `RegisterPluginCleanup`, not through a direct
import.** The server cannot import the update command package without a cycle.
The hook receives the name of the process that ended, and is available to any
command package that needs cleanup for one process.
<!-- source: internal/component/plugin/dispatch/rpc_register.go -- RegisterPluginCleanup -->

**The sort key is the wire hash without AS_PATH.** Consecutive groups that share
that hash need only an `as-path [...]` delta, which is the most common
transition between source peers. Sorting on message id alone loses that.

## What it buys

Replay drops from O(N) calls to O(M) calls, where M is the number of replay
groups. The cursor batches routes whose sent attributes, export input and
ownership facts agree. Identical attributes with a different export input (its
packed block, its AS_PATH width, its MP next-hop field or its policy metadata)
or different provenance form separate groups, because one request restates one
input: M is far below N for routes that share all of them, and a fully distinct
workload can approach one group per route. Measured before the input joined the
key: 1.8ms for 1K groups covering 100K
routes. The grouped variant decodes each `AttrHandle` once, so the per-route
reconstruction path is no longer called from replay. Manual resend uses the same
grouped collection. Groups retain family, attribute handle, path identifier,
ADD-PATH presence, stale level, source peer, the export input and any next hop
carried separately by JSON.
When immutable wire attributes are present, each batch uses the self-contained
`update hex` rail rather than reducing those attributes to cursor text fields.
Opaque families keep their native NLRI bytes; CIDR families encode their value
keys on this cold path. Hex batches do not alter text cursor state.

Config-static advertisements are retained in Adj-RIB-Out with their origin
flag. A ROUTE-REFRESH includes them, subject to the current outbound policy,
just like other routes of the requested family (RFC 2918 Section 4).
Peer-up replay excludes them because the reactor sends the current configured
routes itself. Positive replay maintenance remains observational: it does not
resurrect a purged route, overwrite locally updated attributes, or change a
slot's origin. Only two writer-owned replay transitions mutate the inventory
when corroborated against the RIB's transaction stage and expected predecessor:
a successful policy withdrawal (`policy-withdrawn`, carrying
`ReplayPriorReceipt`) retires its exact sent receipt `S`, and a new successful
advertisement (`policy-restored`) conditionally consumes its same-source denial
token `W` and installs a fresh receipt `S2` from the effective bytes staged at
the RIB. A later non-replay advertisement replaces the entry. Lifecycle
withdrawals remove the owned entry before dispatch; their feedback is likewise
not a second mutation.

Same-session refresh and automatic lifecycle cleanup carry the captured sent
message-ID receipt through lossless `sent-owner-message` metadata. The final
writer matches that receipt against its current native slot before accepting
the command. Positive maintenance of a route still permitted by policy
preserves the slot's original source/path owner and its revision. When policy
denies a held route, the RIB stages the transition in its per-destination
transaction stage (`replayInFlightStage`), commits under an opaque monotonic
transaction ID `T`, reconciles any lost reply through `status(T)` against the
native scalar settlement register (which stores no route bytes and cannot
supply bytes), sends `ack(T)`, and — if the source remains independently live
and eligible — records a bounded pending-desire entry (`replayPendingStore`)
holding only the source's original input and an expirable session-bound denial
token `W` and output cut. Actual SENT output stays separate from the pending
desire index (`show`, counts, and held maintenance exclude pending entries). An
unchanged authenticated output cut permits a conditional restore (`W -> S2`); a
cut gap refuses the old proof and requires a fresh current-owner offer
(`renew`, bounded at eight fresh admission attempts per captured operation). A
real withdrawal, source replacement, GR expiry, purge, or destination session
retirement cancels any in-flight `T` (`cancel(T)`), joins any concurrent commit
(retiring a winning `S2` by exact owner), and drops the pending token.
Continued churn or an unknown outcome cannot complete End. Any replay control
refused with `failure-cause` 1 (`rpc.ErrTargetSessionRetired`) settles the
session as a definite non-delivery with zero `status(T)` probes and releases
all staged and pending state back to pool baseline. A stale command cannot
overwrite a later advertisement. `failure-cause` 2 (`rpc.ErrEndOfRIBNotSent`)
settles nothing: it refuses a BoRR before the End-of-RIB on a live session, and
the refresh is kept for later. `failure-cause` 3 (`rpc.ErrExportFilterUnanswered`)
settles nothing either: no filter judged the route, so it was neither sent nor
withdrawn, and the refresh of its family ends without an EoRR. A route that policy
withdrew earlier is the exception: the peer does not hold it, so the refresh goes on.

A manual resend reads two more things from each answer. `failure-cause` 4
(`rpc.ErrRouteUnsettled`) or 5 (`rpc.ErrRouteSourceEnded`) says that the engine left
a key of the command out. `bgp-rib` then sends the later commands of the group,
offers the keys of that group again every second, and the EoRR waits for them.
`filter-timed-out`, or an answer lost after 10 seconds, puts `skip-plugin-filters` on
every later command of that family. After each lost answer the cursor is reset and
the group is offered once more with full attributes, because the lost command can
have moved the cursor.

After the groups, a manual resend offers the routes that policy withdrew earlier,
one replay transaction for each, because policy can permit them again
(`docs/architecture/plugin/rib-storage-design.md`, "Reflector original sessions
and retained membership" onward, the paragraphs on a refused BoRR).
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_offers.go -- offerReplay, refreshOffers, offerWithdrawnRoutes -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_pending.go -- pendingDesiredEntry, replayPendingStore -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_tx.go -- executeReplayTransition, reconcileInFlightStage, settleReplaySessionRetired -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_prepolicy_test.go TestRefreshPolicyDenialAndRestorationFeedback -->
<!-- test: internal/component/bgp/plugins/rib/rib_selected_retired_test.go TestReplayRetiredSessionCauseSettlesAsNonDelivery -->

A condition-flip rebuild of a direct row (`request bgp rib refeed-local`) is a
different member of the same-session writes that carry the stored sent receipt.
Unlike positive replay maintenance (which carries the replay marker and keeps
the slot's revision unchanged while policy permits the route), the rebuild
carries the stored sent receipt and no replay marker. The final writer still
admits it only while the path record holds that receipt, keeps the slot's
original source/path owner, and sets the slot's revision to the rebuild's own
receipt. Because its sent feedback carries no replay marker, the RIB applies it
like any advertisement's, moving the row's body, next hop, and receipt to the
rebuild's values; a stale command captured before the rebuild is then left off
the wire just like one captured before a newer advertisement.

Peer-up replay is a different authority, not an absent-owner exception to that
maintenance check. The peer-UP event carries the new Session's lossless
`initial-replay` token. The writer requires that token while the initial EOR is
owed or the peer-up replay fence remains open; EOR completion alone does not
expire a still-running replay. Neither a `replay` flag nor a delayed current-peer
lookup grants this authority. A stored locally originated path explicitly carries
`initial-local`; it can populate an empty slot but cannot displace an
advertisement already accepted on that session. Its stored sent receipt remains
the revision used by later refresh/cleanup.

Standing direct-origin routes held by the reactor's `directOriginTable` are
replayed by the reactor itself during `sendInitialRoutes`
(`replayDirectOriginsForSession`), after main `opQueue` drain and plugin routes
and before `drainAndCloseQueueGate` and End-of-RIB. Unlike plugin peer-up
replay, direct-origin replay writes directly through the session writer with
`adjOutUnspecified` and `ReplayNone` (no `initial-replay` token): it takes any
populated slot, marks `directHeld`, and emits an ordinary sent event so `bgp-rib`
records the row on the new session.

For a peer whose compiled bus filter sets `rib from disable`, `bgp-rib` does not
feed the peer, so the reactor also drives its refresh and condition-flip paths:
- On ROUTE-REFRESH or `clear bgp rib out`, `ResendDirectAndConfiguredForPeer`
  sends configured static routes, `default-originate` (skipping prefixes held
  by standing direct routes), and standing direct routes carrying each held
  slot's stored sent receipt with `ReplayRefresh` (or writing fresh when the
  slot is empty), bracketed with BoRR/EoRR via `sendEngineRefreshMarker` when
  Enhanced Route Refresh is negotiated. A configured route that stands in for a
  direct one Ze could not send, or that export policy denied, is sent after them
  (`refreshGivenBack`). EoRR is not sent when the export filter of a held route did
  not answer: the peer keeps that route, and the next refresh closes the bracket.
  Before Ze's End-of-RIB for the family no BoRR may leave, so the refresh is kept
  on the connection and the peer's readvertise worker sends it whole after the
  End-of-RIB (`answerPostponedRefreshes`).
- On a policy or condition flip (`runExplicitReadvertisePass`), the reactor
  rebuilds standing direct rows through `rebuildDirectOriginsForFamily`,
  carrying each slot's stored sent receipt with `ReplayNone` so the final writer
  preserves `directHeld` while advancing the slot's revision to the rebuilt
  message's receipt (without calling `bgp-rib refeed-local`).
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- replayDirectOriginsForSession, refreshDefaultOriginateRoutesForFamily -->
<!-- source: internal/component/bgp/reactor/origin_direct.go -- directOriginTable.snapshotPeer, sendDirectOriginEntries -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- refreshStaticRoutesForFamily -->
<!-- source: internal/component/bgp/reactor/reactor_rib_refresh.go -- ResendDirectAndConfiguredForPeer, ResendRIBFromDisabledPeers -->
<!-- source: internal/component/bgp/reactor/reactor_readvertise.go -- runExplicitReadvertisePass, rebuildDirectOriginsForFamily -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestDirectRecordReplayedAtSessionUpAndRefresh -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestReactorAnswersRefreshForPeerRIBDoesNotFeed -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestReadvertisePassRebuildsDirectRowsForRIBFromDisabledPeer -->

Forwarded sent history retains a stable source-Peer incarnation receipt and the
received path identifier and presence, independently of the destination's
ADD-PATH encoding. The existing sent event carries typed body-common source
identity and a local-origin bit, plus family/announcement ordinals only for
received ADD-PATH paths. No generic metadata map is created or cloned for an
ordinary forward; actual SENT output stays separate from the bounded
pending-desire index used only for formerly sent policy-withdrawn routes.

A held advertisement also keeps the export input its policy judged, so a
refresh can run the current policy once over the original rather than over its
own output (RFC 2918 Section 4). The sent event names the producer that ran
(`announce` for the originate gate, `forward` for both forward rails), the
input's AS_PATH width, and the complete original MP next-hop field. A forward
pins the received section it judged, which is immutable and held by the item's
cache retain, and copies it only when the item enters overflow, where the
cache's safety valve could recycle that buffer: one copy, shared by every item
of the update. The RIB stores equal non-MP input as the sent reference itself,
takes one more pool reference per entry for a distinct nonempty input, with its
bytes copied into pool storage on an intern miss, and records an empty input
with no handle. It keeps the original MP field on the entries of the MP family
and only the registered policy metadata, shared by the entries of one event; an
input with no such value, or only control keys, allocates no map.
<!-- source: internal/component/bgp/reactor/forward_prepolicy.go -- newForwardPrePolicy, forwardPrePolicy.own -->
<!-- source: internal/component/bgp/plugins/rib/rib_sent_input.go -- newSentInput, sentInput.stamp -->

Every replay request hands that input back to the engine. One function builds
the metadata of each of them, for the grouped resend, the legacy refresh, the
configured refresh, the owner-excluded resend and the peer-up replay: beside
`replay` and `sent-owner-message` it carries `pre-policy-rail`,
`pre-policy-asn4`, the input block as `pre-policy-attributes`,
`pre-policy-mp-next-hop` for an MP section and `pre-policy-meta` when the route
carried registered policy metadata. The block is always present: the distinct
bytes, the sent block's non-MP attributes for an equal input, the empty string
for an empty one. The command itself still restates the sent view, which the
stale rail's opted-member-only run reads. A route whose sent event recorded no
input (`Unrecorded`), or whose recorded input cannot be read back from the
table of sent blocks, is left out of the replay and logged under
`doctor-bgp-selected-output`, and it keeps a configured refresh open: replaying
the sent view would apply export policy a second time. Every other refresh of its
family sends the other routes and fails without an EoRR, because the peer still
holds the route.

A route whose input the `forward` rail recorded is a received route, so its
request also names the received revision the entry holds: `source-peer`,
`source-owner`, `source-connection-id`, `source-message-id`, and
`source-path-id` when the source used ADD-PATH. They are copied from the
Adj-RIB-Out entry, which the sent event filled. An entry that lacks the peer,
the owner, the connection or the message is left out of the replay and logged:
the engine relays a received route only under a source session it can verify.

The engine refuses a partial or malformed set, and a set on a request that is
not a replay under a sent receipt
(`docs/architecture/api/process-protocol.md`, "Update-route command and
admission results"). The announce rail then builds a replay whose input names
the `announce` rail, and that has no stale level, over the input instead of the
sent view. A replay whose input names the `forward` rail leaves for the
forwarding transformation of its source, fenced on the held sent receipt
(`docs/architecture/core-design.md`, "Policy Filter Chain").
<!-- source: internal/component/bgp/plugins/rib/rib_replay_input.go -- replayRequestMeta, ribOutEntry.replayInput, ribOutEntry.replayInputKey, ribOutEntry.replaySource, ribOutEntry.stampReplayInput -->
<!-- source: internal/component/bgp/plugins/cmd/update/replay_input.go -- prePolicyFromMeta, replaySourceFromMeta -->
<!-- test: internal/component/bgp/plugins/rib/rib_replay_input_test.go TestReplayRequestCarriesExportInput, TestReplayGroupsSplitOnExportInput, TestReplayRefusesUnrecordedInput -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_mp_nexthop_test.go TestRefreshOriginalMPNextHop, TestRefreshOriginalMPNextHopReplay -->
<!-- test: internal/component/bgp/plugins/rib/rib_replay_source_test.go TestForwardReplayNamesReceivedSource, TestForwardReplayWithoutSourceIsWithheld -->

Replay resolves
that exact source incarnation and requires the original received path and message
revision to remain in the mandatory RIB. Changed source history is ineligible,
not a reason to restore stale attributes or elect a new route. The dispatch
captures the source's generation and state for the final writer, including a
still-retained GR/LLGR source. The source registry's address-based ID alone is
not incarnation proof. This preserves valid forwarded peer-up history even
without the optional Adj-RIB-In plugin and never reclassifies missing provenance
as local.

The RIB joins the existing initial-update fence: restoration runs before queued
live changes and automatic cleanup, without a new per-route inventory or a
synchronous callback waiting on its own delivery barrier. Restored routes retain
the old logical sent revision so deferred expiry can still withdraw them; every
actual new wire message has a fresh message ID. Old-session or closed initial
tokens return an error through the synchronous initial writer and cannot grant
authority on a replacement session. Ordinary Expected refresh/cleanup joins the
forward queue while the initial gate or older forwards are outstanding.

Replay completion uses `request peer <addr> plugin session ready session
<captured-token>`, including a replay with no group and one in which the engine
refused a group. A replay in which a request got no answer does not report (below). The readiness
owner validates that same captured token under the peer's session lock before
crediting the named process. A stale or missing token cannot release the
replacement's live work merely because no UPDATE passed through the writer.
Readiness acknowledges that this producer's attempts finished, not successful
delivery of every historical route. If source history becomes ineligible after
collection, the writer still rejects it. The RIB clears the failed cursor and
its attribute-delta predecessor, attempts the remaining independent groups with
full attributes, then reports completion with the original token. The error
remains logged; neither retrying another group nor completion grants authority
to the rejected history or to a replacement Session.

A refused group is decided against. A group for which the engine gave no answer
within the 10 seconds of its request is not: the peer can lack its routes. The other
groups still go out. Then `bgp-rib` raises an error with the number of routes and the
code `doctor-bgp-forward-refused`, and does not report the session. The peer's
End-of-RIB and the later changes behind the replay fence leave when the fence falls.
The type of the error decides which of the two it is, never its text. A session that
ended during the replay gets neither an error nor a report.
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- replayGroupsContext, offerInitialReplay, reportReplayUnanswered -->
<!-- test: internal/component/bgp/plugins/rib/rib_replay_unanswered_test.go TestUnansweredReplayGroupDoesNotReport -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- beginAdjOut, allow, recordSection -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendBatchUpdate -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- collectPeerUpReplay, formatCursorCommands -->

`formatCursorCommands` writes `path-information <id>` only for a route stored
with ADD-PATH; a path-id of 0 on an ADD-PATH route is still written, and a
non-zero value alone no longer adds it.

<!-- source: internal/component/bgp/plugins/rib/rib_structured.go -- handleSentStructured, storeSentEntries -->
<!-- source: internal/component/bgp/plugins/rib/ribout_entry.go -- ribOutEntry -->

An external plugin can use the same protocol for its own batched updates.

## Stale replay and evidence boundary

Stale groups carry their level through `CommandContext.Meta` into the typed
batch. The replay writer passes it to the existing readvertise egress chain:
the result can preserve or modify the advertisement, suppress it, or withdraw
it from a peer that cannot retain it. Those final bytes still pass through the
same sent-owner admission as other maintenance commands. An initial replay
that becomes a withdrawal cannot remove a newer owner or invent an old
advertisement on an empty new session.

This describes the producer, command, policy, and writer contracts, not a claim
that an external SDK process, every GR/LLGR lifecycle, or a runtime race gate has
been exercised.
<!-- source: internal/component/bgp/plugins/cmd/update/update_text.go -- staleLevelFromMeta -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendStaleReadvertiseUnit, decideStaleReadvertise -->

## Family-scoped Adj-RIB-In replay paging

`request bgp adj-rib-in replay routes` keeps its two legacy sequence-paged forms
(`<peer> <from-index>` and `<peer> <from-index> <max-msg-id>`, resuming from
`ReplayPage.LastIndex` in ascending store sequence via `ribevents.RelayReplay`)
and its independent four-argument source-progress projection
(`<peer> 0 source-progress <json>`, dispatched before optional family parsing
and refusing any combined `family` argument).

When a caller appends `family <afi/safi>` to a route-page form —
`<peer> 0 [<max-msg-id>] family <afi/safi>` for the first page and
`<peer> <msg-id>:<store-sequence> [<max-msg-id>] family <afi/safi>` to resume —
the store validates `<afi/safi>` through `family.LookupFamily`, filters to that
family before budgeting, and walks every live entry across all other sources
without `Since(previousSequence)` or the sequence walk's per-source early stop
(a route stored at a lower sequence can carry a higher receive message ID and
still be owed on a later page). A bounded max-heap (`replayPageHeap`) keeps the
lowest `(receive message ID, store sequence)` tuples strictly greater than the
cursor that fit `ReplayPageBudget`, allowing a single oversized route to
advance. If any eligible route of the requested family lacks a receive message
ID (its UPDATE record has the flag `updateUnversioned`), the scoped walk fails closed
and names the source peer.
<!-- source: internal/component/bgp/plugins/adj_rib_in/compact_updates.go -- updateUnversioned -->

Every family-scoped `ReplayPage` echoes its canonical `Family` (including on an
empty final page), carries the last emitted `<msg-id>:<store-sequence>` tuple
in `LastCursor` on non-empty pages, and leaves legacy `LastIndex` zero.
`ribevents.RelayReplayFamily` checks the echoed `Family` and every route's
family on each page before relaying and requires a strictly advancing
`(MsgID, sequence)` tuple on every non-empty page, so an older store that
ignores the trailing suffix cannot silently supply unfiltered routes. Both
DirectBridge (structured ingest) and forked MuxConn (JSON `format=full` ingest)
preserve real per-route `MsgID` values, record per-source progress, and serve
the same family-scoped pages; only the optional aggregate `IngestedMsgID`
watermark is omitted on the forked transport.

A page of either form can name a source in `undecided`. The import policy of that source
is being changed, and the page leaves out routes of it that an abort of the change would
bring back. `RelayReplay`, `RelayReplayFloor` and `RelayReplayFamily` do not relay such a
page. They read it again until the change is accepted or aborted. When the time of the
caller runs out first, they end with a `ReplayUndecidedError` that names the source.
`RelayReplayInTransaction` relays the page as it is, because its caller runs inside the
transaction that decides the change. It names the source in its answer, and the caller
owes the client another read after the transaction.
<!-- source: internal/core/bgp/ribevents/replay.go -- ReplayPage.Undecided, readDecidedPage, ReplayUndecidedError, RelayReplayInTransaction -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- walkReplayRoutesLocked -->
<!-- test: internal/core/bgp/ribevents/replay_decided_test.go TestReplayWaitsForTheDecisionAboutASource, TestReplayInTransactionDoesNotWait -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/replay_undecided_test.go TestReplayPageNamesTheUndecidedSource -->

<!-- source: internal/core/bgp/ribevents/replay.go -- ReplayFamilyArgument, ReplayPage, ReplayTupleCursor, ParseReplayTupleCursor, ParseReplayResumeCursor, RelayReplayFamily -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/replay_page.go -- replayRoutesCommand, buildFamilyReplayPage, replayPageHeap -->
<!-- test: internal/core/bgp/ribevents/replay_test.go TestAdjRIBInReplayRoutesFamilySelector -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/replay_page_test.go TestAdjRIBInReplayRoutesFamilySelector -->
