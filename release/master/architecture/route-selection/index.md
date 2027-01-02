# Route Selection

## Overview

Every route received by ze goes through two phases before it can become the best path
for a prefix. Phase 1 determines whether the route is valid and eligible. Phase 2
determines which eligible route wins. A route that fails at any step gets a reason
explaining why it was not selected.

## Design: Unified Rejection Reason

The unified-reason target is a single `uint8` value per non-best route recording why
it was not selected (set once during validation or best-path comparison, with `none`
(0) for the winning route).

In the current `bgp-rib` implementation, these two surfaces are exposed separately
rather than unified into one `uint8` field on `storage.RouteEntry`:

- **Phase 2 ranking losses** are reported by `show rib bgp | best | reason` through
  `BestStep` (`SelectBestExplain`).
- **Pre-ranking candidacy exclusions** are annotated on received and candidate
  rows (`"hidden": true` with `"hidden-reason"` set to the exact exclusion:
  `"validation-ineligible"` for receive-gate validation,
  `"import-policy-denied"` for RFC 8212 Section 3, `"srv6-sid-invalid"` for
  RFC 9252 Section 7, `"next-hop-self"` for RFC 4271 Section 5.1.3,
  `"next-hop-unresolvable"` for RFC 4271 Section 9.1.2, and
  `"srv6-sid-unresolvable"` for RFC 9252 Sections 5 and 6). Unresolved
  forwarding exclusions are also tracked in memory by
  `unresolvedNextHopTracker` instances for runtime doctor reporting.
<!-- source: internal/component/bgp/plugins/rib/bestpath.go -- BestStep, SelectBestExplain -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- candidateAdmissionExclusion, candidateAdmittedWithSelf -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_bestfact.go -- markHiddenFacts, hiddenReason -->
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop_doctor.go -- unresolvedNextHopTracker -->

## Phase 1: Validation

Routes that fail validation never enter best-path selection.

| # | Reason | Check | RFC | Location |
|---|--------|-------|-----|----------|
| 1 | `nlri-syntax-invalid` | NLRI prefix length is above the family maximum, or the prefix exceeds the remaining bytes | 7606 | `message/rfc7606.go` |
| 2 | `attr-structure-malformed` | Path attribute header/length out of bounds | 7606 | `message/rfc7606.go` |
| 3 | `duplicate-mp-reach` | Multiple MP_REACH_NLRI or MP_UNREACH_NLRI | 7606 | `message/rfc7606.go` |
| 4 | `attr-flags-invalid` | The Optional or Transitive bit of an attribute conflicts with the values its specification gives | 7606 | `message/rfc7606.go` |
| 5 | `attr-value-invalid` | Per-attribute validation (ORIGIN range, AS_PATH structure, NEXT_HOP length, and its address when legacy NLRI is present, length checks for MED/LOCAL_PREF/AGGREGATOR/COMMUNITY/ORIGINATOR_ID/CLUSTER_LIST/EXT_COMMUNITY/LARGE_COMMUNITY, MP_REACH/MP_UNREACH structure) | 7606 | `message/rfc7606.go` |
| 6 | `mandatory-attr-missing` | ORIGIN, AS_PATH, or NEXT_HOP absent (legacy NLRI requires NEXT_HOP even when MP_REACH is present) | 4271 / 7606 | `message/rfc7606.go` |
| 7 | `family-not-negotiated` | MP_REACH/MP_UNREACH AFI/SAFI not in OPEN capabilities | 4760 S7, S8 | `reactor/session_validation.go` |
| — | AS loop | Local ASN found in AS_PATH (AS_SEQUENCE or AS_SET) | 4271 S9 | `reactor/loopdetect/loop.go` |
| — | originator loop | ORIGINATOR_ID matches local Router ID (iBGP only) | 4456 S8 | `reactor/loopdetect/loop.go` |
| — | cluster loop | The configured cluster ID, or the local Router ID when none is set, found in CLUSTER_LIST (iBGP only) | 4456 S8 | `reactor/loopdetect/loop.go` |
| 8 | `rpki-invalid` | Origin AS does not match any covering VRP | 6811 | `plugins/adj_rib_in/rib_validation.go` |

The import chain makes the three loop checks, so they have no reason code. A
route that fails one is rejected before it reaches the RIB.
<!-- source: internal/component/bgp/reactor/loopdetect/loop.go -- LoopIngress -->
<!-- source: internal/component/bgp/message/rfc7606.go -- RFC 7606 validation checks -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- family negotiation check (validateUpdateFamilies) -->

### RFC 7606 Error Escalation

Validation collects all errors and applies the strongest action:

| Action | Strength | Effect |
|--------|----------|--------|
| `none` | 0 | Route accepted |
| `attribute-discard` | 1 | Malformed attribute removed, route continues |
| `treat-as-withdraw` | 2 | Entire UPDATE treated as withdrawal |
| `session-reset` | 3 | NOTIFICATION sent, session closed |

Multiple errors in one UPDATE do not produce multiple reasons. The strongest action
determines the outcome. Attribute-discard marks the specific attribute in-place
(draft-mangin-idr-attr-tombstone-00) but the route itself continues.

RFC 7606 Section 5.2 raises one case. When an UPDATE has a path attribute other
than MP_UNREACH_NLRI and no reachable NLRI, a result of `treat-as-withdraw`
becomes `session-reset`, because Ze cannot be sure that it read all the NLRI. An
MP_REACH_NLRI with an empty NLRI field has no reachable NLRI.
<!-- source: internal/component/bgp/message/rfc7606.go -- ValidateUpdateRFC7606Peer -->

### Received NEXT_HOP

A NEXT_HOP whose length is not 4 uses RFC 7606 treat-as-withdraw in every
UPDATE. When the legacy NLRI field holds routes, its address must also be a
unicast host address, or the UPDATE is treated as withdrawn. When that field is
empty the address is ignored (RFC 4760 Section 3).
<!-- source: internal/component/bgp/message/rfc7606.go -- validateNextHopAttr, validateNextHopValue -->

RFC 4271 Section 6.3 also rejects any address assigned to the receiving speaker.
On directly connected eBGP, a third-party next hop must share a subnet with
the receiver; the sender's TCP address is accepted. The receive path uses an
immutable interface snapshot captured at connection setup and replaced on
interface address events. It performs no kernel lookup per UPDATE.

A semantic failure withdraws the legacy announcements while preserving explicit
withdrawals and MP routes in the same UPDATE. It sends no NOTIFICATION and does
not reset the session. A failure writes a WARN record from the session
logger, `route ignored: semantically incorrect NEXT_HOP`, naming the peer and the
NEXT_HOP, so the default log level (WARN) shows it. A peer that keeps sending such
routes produces one record per minute, and each record counts the UPDATEs the
minute before it swallowed. The RFC 7606
diagnostics line with the update's hex dump (`event=invalid-next-hop`) is written
only at Debug. iBGP and multihop eBGP still reject the speaker's own addresses,
but do not apply the one-hop common-subnet condition. A sender at a loopback
address, or at an address this host holds, runs on the receiving host. It is zero
IP hops away, so the common-subnet condition does not apply to it either.

This check reads the NEXT_HOP of the legacy IPv4 announcements alone. `bgp-rib` makes
the same comparison for every address family, with every interface address of the
network instance, when it elects
([how it learns them](https://github.com/ze-software/ze/blob/main/docs/architecture/bgp/interface-event-reactions.md#the-decisions)).
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- candidateAdmissionExclusion -->

<!-- source: internal/component/bgp/reactor/session_next_hop.go -- invalidReceiveNextHop, logIgnoredNextHopRoute, withdrawLegacyAnnouncements -->
<!-- source: internal/component/bgp/reactor/reactor_iface.go -- refreshPeerLinkScopes -->

### Received multicast prefix

RFC 4271 Section 6.3: "If a prefix in the NLRI field is semantically incorrect
(e.g., an unexpected multicast IP address), an error SHOULD be logged locally,
and the prefix SHOULD be ignored."

Ze removes such a prefix from the UPDATE and keeps the rest. The session stays
up, and no NOTIFICATION is sent. The prefix leaves before the PATHS-LIMIT receive
ceiling, the prefix limits, the RIB, the plugins and every forwarding path, so
none of them counts, stores or relays it.

This check is UPDATE error handling, not routing policy, so it comes before the
Adj-RIB-In. That also holds for a route-server client. RFC 7947 Section 2.1: "A
route server MUST accept all UPDATE messages received from each of its clients
for inclusion in its Adj-RIB-In." Ze accepts the UPDATE and its other routes.
Section 6.3 of RFC 4271 has the prefix itself ignored, so it is not in the
Adj-RIB-In of any peer.

| Family | Ignored | Accepted |
|--------|---------|----------|
| `ipv4/unicast`, in the NLRI field or in MP_REACH_NLRI | A prefix inside 224.0.0.0/4 | The default route, and a shorter prefix that also covers unicast addresses (224.0.0.0/3) |
| `ipv6/unicast`, in MP_REACH_NLRI | A prefix inside ff00::/8 | `::/0`, and a shorter prefix that also covers unicast addresses (fe00::/7) |
| Every other family | Nothing | Every prefix: a multicast address is expected in `ipv4/multicast` and `ipv6/multicast` |

RFC 4271 states the rule for the NLRI field only. Ze applies it to the two
unicast families in MP_REACH_NLRI as well, so the field that carries a route does
not decide whether Ze accepts it. No other special-purpose range is judged.

224.0.0.0/3 stays valid, although its first address is a multicast address. It
also covers 240.0.0.0/4, which is not multicast, so the prefix is not a multicast
prefix. Ze judges the address and the length together. FRR judges only the
address, so it ignores 224.0.0.0/3.

- Withdrawals are not judged. Ze never held the prefix, so it sends no
  withdrawal in its place.
- An UPDATE that names no prefix after the removal is consumed. Delivered, an
  empty MP_UNREACH_NLRI beside the removed routes would read as End-of-RIB. The
  UPDATE still restarts the HoldTimer.
- The session logger writes one WARN record, `prefix ignored: multicast address
  announced as a unicast route`, with the peer, the family, the first ignored
  prefix and the number ignored in that family. When one UPDATE holds multicast
  prefixes of both unicast families, the record names `ipv4/unicast`. One peer
  produces at most one record per minute, and `suppressed` counts the UPDATEs that
  wrote none since the record before.
- The peer's refusal record counts every ignored prefix of both families under
  `doctor-bgp-received-route-refused`. The UPDATE is well formed, so it is not
  counted as malformed.
- An UPDATE with no such prefix is neither copied nor rewritten.

<!-- source: internal/component/bgp/reactor/session_multicast_prefix.go -- ignoreMulticastPrefixes, isMulticastPrefix, logIgnoredPrefix -->
<!-- source: internal/component/bgp/reactor/doctor_refusals.go -- receivedMulticastPrefix -->

### Received Link-Local next hop

A Link-Local address names a host on one link. When the sender is more than one
IP hop away, Ze shares no link with it, so a route whose only next hop is
Link-Local cannot be resolved. draft-ietf-idr-linklocal-capability Section 4
says such a route "SHOULD be considered unusable for forwarding", and RFC 4271
Section 9.1.2 excludes a route with an unresolvable next hop from selection.

Ze judges the route after the peer's import policy ran, because an import filter
can set a next hop Ze resolves, and before the UPDATE is cached or delivered. A
refused route takes the path of an import denial: it is withdrawn from the RIBs,
the route server and every recipient, and a route-server client's refused route
is also kept in the Adj-RIB-In marked as filtered (RFC 7947 Section 2.1), under
the step name `link-local-next-hop`.

- Ze reads the kernel's route to the sender when no connected subnet holds its
  address and the session's TTL settings allow more than one hop (neither `ttl set
  1` nor GTSM at 255). The peer of a point-to-point link with /32 addresses, and a
  peer behind an on-link route to an unnumbered interface, are in no subnet and
  one hop away. The lookup names the session's own source address, because a
  policy rule can send that source through another table. It reads every path of
  the route, and one path with no other router makes the sender attached. A kernel
  can leave the interface of a path out (a route with a nexthop object while
  `net.ipv4.nexthop_compat_mode` is 0). Ze then asks for the one path the kernel
  picks and judges the sender on that path.

  | Route to the sender | Link-Local next hop of its route |
  |---------------------|----------------------------------|
  | On a link, or through the sender itself | Kept |
  | Through another router | Refused |
  | Through a Link-Local gateway (`2001:db8::2 via fe80::2`) | Kept when it is that gateway, or when the neighbor table binds it on the gateway's device. Refused otherwise |
  | Through a gateway of the other address family that is not Link-Local | Kept: that gateway can be the sender, and nothing tells |
  | No route lookup on this platform | Kept |

- The third row compares two snapshots and asks the kernel nothing for an UPDATE.
  An attached peer is its own gateway, so its own address matches. A third router
  on the same link is refused until the neighbor table resolves its address
  (draft Section 6). Ze sends nothing to resolve it. A sender further away that sends the gateway's own address,
  or the address of a neighbor on that link, is believed.
- A lookup that fails changes nothing. The route to a multihop sender can be
  missing for a moment while its session stays up, so Ze keeps its last answer
  and repeats the lookup once per second until it answers. Until a first lookup of
  the session answers, the route is kept. An interface table or a neighbor table
  Ze cannot read leaves the last answer in place as well. A failed lookup is logged
  once for the peer until a lookup succeeds.
- The rule covers external and internal peers, with or without the Link-Local
  Next Hop capability.
- A 32-octet field that holds `::` or a second Link-Local in place of the Global
  counts as Link-Local only. A field that holds a Global passes, and the RIB
  resolves that Global.
- Only the routes of that MP_REACH_NLRI are refused. IPv4 routes and explicit
  withdrawals in the same UPDATE are delivered as received. An MP_UNREACH_NLRI
  that names a family and no prefix is dropped with the refused routes: alone in
  an UPDATE it would read as an End-of-RIB marker the peer did not send.
- A refusal writes a WARN record, `route ignored: its only next hop is link-local,
  on no link Ze shares with this peer`, at most once per minute for a peer, with the
  number of UPDATEs refused since the last one. The routes are counted on the peer,
  and `show doctor` reports the count, the reason and the last time under
  `doctor-bgp-received-route-refused`. They are not counted as a malformed UPDATE.
- FRR differs: it refuses such a route only when it knows no interface for the
  peer, and it takes that interface from the session's local address
  (`bgp_mp_reach_parse`, `bgp_zebra_nexthop_set`), so it keeps the route of an
  ordinary multihop session. The text of the draft and of RFC 4271 decides here.

Ze sends a ROUTE-REFRESH when what it knows about the link changes the answer:

- A refused next hop is usable now. Ze keeps no usable copy of a refused route, so
  it asks for each family that route was of. It remembers at most 64 distinct
  refused next hops for a family.
- The route to the sender became stricter. Ze judges the routes it had accepted as
  the peer sends them again, because RFC 4271 Section 9.1.2 excludes a next hop
  that became unresolvable too. When the gateway changed, Ze asks for the families
  in which it kept a route with a Link-Local next hop alone, so a peer whose routes
  all have a Global is asked for nothing. When nothing judged the sender before
  (it left the connected subnet, or the first answer arrived late), Ze looked at no
  next hop and asks for every family that can carry an IPv6 one.

A peer without the Route Refresh capability cannot be asked: a WARN record names
the families and the command that restarts the session. A request that cannot be
written ends the session, and the peer sends its whole table on the next one.

Ze looks up the route to the sender again after an interface address change, after
a neighbor table change while routes of the peer are refused, after each refusal,
and after a failed lookup. The lookup runs on the peer's worker, at most once per
second, and never on the UPDATE path. A route that changes with none of these events
is not seen until the next one or the next session. A route Ze accepted is not
judged again when its neighbor entry goes away, because the kernel drops idle
entries.

<!-- source: internal/component/bgp/reactor/session_next_hop.go -- newReceiveNextHopScope, readSenderDistance, lookupAttachment, refusesMore, linkLocalUsable, keepLinkLocalRoute, oweKeptLinkLocalFamilies, takeOffLinkRefresh, offLinkLinkLocalNextHop, refuseOffLinkRoutes, splitOffLinkRoutes, logOffLinkNextHopRoute -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyOneMessage, enqueueFilteredIngress -->
<!-- source: internal/component/bgp/reactor/reactor_readvertise.go -- senderRecheck, wakeSenderRecheck, recheckSender, sendOwedRouteRefresh -->
<!-- source: internal/component/bgp/reactor/doctor_refusals.go -- recordOffLinkRefusal -->
<!-- source: internal/core/network/attachment.go -- ReadAttachment -->
<!-- test: internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_receive_offlink_test.go TestLinkLocalOnlyNextHopFromMultihopPeerIsUnusable, TestLinkLocalOnlyNextHopFromADirectlyAttachedPeerIsKept, TestLinkLocalOnlyNextHopIsJudgedAfterImportPolicy, TestLinkLocalOnlyNextHopKeepsTheOtherRoutesOfTheUpdate, TestRefusedOffLinkRoutesAreCountedOnThePeer, TestUnreadableRouteKeepsTheSenderDistance, TestRefusalRepeatsTheRouteLookup, TestRefusedOffLinkRoutesAreAskedForAgain, TestEndedSessionOwesNoRouteRefresh, TestUnsentRouteRefreshIsReportedOnALiveSessionAlone, TestLinkLocalGatewayIsComparedWithTheNextHop, TestResolvedNeighborBringsRefusedRoutesBack, TestStricterRouteJudgesAcceptedRoutesAgain, TestChangedGatewayAsksForKeptLinkLocalRoutesAlone, TestKeptRouteIsJudgedAgainOnceRecorded, TestFailedLookupIsRepeatedWithNoEvent, TestNextHopRecordsAreBoundedPerPeer -->

### RPKI Validation

RPKI validation is asynchronous. `validation-timeout` defaults to 30 seconds and
accepts 1 through 65535 seconds. Undecided routes wait separately from eligible
paths; expiry promotes them with state `not-validated`. A retained rejected path
cannot become eligible through timeout, and a known newer UPDATE keeps its
predecessor fenced until that generation arrives or the path is removed.

| State | Value | Meaning |
|-------|-------|---------|
| `not-validated` | 0 | Default or timeout (fail-open) |
| `valid` | 1 | Origin AS matches a covering VRP |
| `not-found` | 2 | No covering VRP exists |
| `invalid` | 3 | Covering VRP exists but no AS match |
| `pending` | 4 | Awaiting validation (internal only) |

The lookup state and policy decision are separate. RPKI policy can accept any
lookup result, while an ASPA rejection can retain the received path as ineligible
for selection and replay. A later accepting decision restores that generation
without another UPDATE.

## Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2)

Before ranking, the RIB excludes an address next hop that cannot resolve. For
CIDR routes it also resolves against the routing table that would result from
installing that candidate. The preview uses the Loc-RIB's import policy,
administrative distance and selection rules without storing a path or publishing
an event. A more-specific interior route and a preferred same-prefix connected
or static route remain available; a candidate that would capture its own
resolution chain is excluded.

A next hop resolves through the routes that interior sources publish into the
shared Loc-RIB: connected, static, IS-IS, OSPF and the route-install RPC. The
BGP RIB names the connected routes plugin in its own registration, as an
optional dependency with no config need. A config that holds BGP therefore
loads connected without a `connected { }` block, and a next hop on a directly
connected subnet resolves (RFC 4271 Section 3.2 and Section 9.1.2.1). A written
`connected { }` block selects the same single instance.

`| implied` lists `connected` as implied by `bgp-rib`, whether the `bgp` root
loads the BGP RIB or the config names it as a `bus` endpoint. A dependency that
a written endpoint pulls is loaded with the written endpoints
(`config.ExpandDependencies`), marked as one the operator did not write, and
listed like any other implied plugin, by the daemon and offline.

The dependency is declared on Linux only. Connected learns addresses from the
interface component, which has an OS backend on Linux alone. On another system
the BGP RIB pulls nothing, and a next hop resolves only through a route
installed another way.

A reload that removes a written `connected { }` block keeps the connected
plugin running while the BGP RIB runs, and its routes stay in the Loc-RIB. A
reload stops the owner of a removed root only when no plugin that keeps running
pulls it as a dependency; a kept owner is listed from then on as implied by the
plugin that requires it, and a later reload that removes the last running
plugin requiring it stops it. Writing the block again, in the same reload that
removes BGP or a later one, keeps connected running for its own section.
<!-- source: internal/component/bgp/plugins/rib/register_connected_linux.go -- ribOptionalDependencies -->
<!-- source: internal/component/plugin/registry/registry.go -- ResolveDependencies -->
<!-- source: internal/component/config/loader.go -- ExpandDependencies -->
<!-- source: internal/component/plugin/server/autoload_reasons.go -- attributeResolvedReasons, EvaluateImpliedEndpoints, AutoLoadedEndpoints -->
<!-- source: internal/component/plugin/server/autoload_required.go -- recordImpliedEndpointReasons, keepRequiredProcesses, reattributeAutoLoadReasons -->
<!-- source: internal/component/plugin/server/reload_dataplane_writer.go -- collectNonFIBRemovedProcesses, collectReloadStopProcesses -->
<!-- test: test/plugin/bgp-rib-written-endpoint-implies-connected.ci -->
<!-- test: test/reload/connected-block-removal-keeps-connected.ci -->

Beside next-hop admission, `candidateSRv6SIDResolved` enforces RFC 9252 Section
5 (and Section 6 for EVPN) SRv6 Service SID resolvability on every forwarding
candidate carrying a valid SRv6 Service SID across IPv4/IPv6 unicast,
IPv4/IPv6 VPN, and EVPN. It reconstructs the merged 128-bit Service SID via
`entrySRv6SID` (applying VPN transposition bits before lookup so overlapping
locator bits resolve the actual Service SID) and evaluates reachability through
the same `nextHopResolved` path (`igpcost.ResolveProspective` for CIDR routes,
`igpcost.Lookup` for non-CIDR routes, and the engine `route-metrics` RPC in
forked placement). Paths carrying no Prefix-SID attribute skip the check on the
`!HasOtherAttrs()` fast path. Operators may bypass SRv6 Service SID reachability
checking per peer or per family via `srv6-sid-resolvability { ignore true|false;
family <name> { ignore true|false; } }` at `bgp`, `group`, `peer`, or
`group/peer` scope (most-specific wins; absent everywhere enforces strict
resolvability). The bypass never skips RFC 9252 Section 7 semantic SID validity
(`isSRv6Ineligible`) or RFC 4271 Section 9.1.2 `NEXT_HOP` resolvability. Each
pre-ranking SRv6 Service SID exclusion increments
`ze_rib_srv6_sid_unresolvable_exclusions_total`.
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- candidateNextHopResolved, candidateSRv6SIDResolved, nextHopResolved, incSRv6UnresolvableExclusions -->
<!-- source: internal/component/bgp/plugins/rib/rib_srv6_resolvability_config.go -- parseSRv6ResolvabilityConfig, srv6SIDResolvabilityIgnoredLocked -->
<!-- source: internal/core/rib/locrib/prospective.go -- PreviewSelected -->
<!-- source: internal/core/rib/igpcost/prospective.go -- ResolveProspective, prospectiveReader.LPM -->

This admission belongs to the forwarding election. The existing source-owned
Adj-RIB-Out recovery query instead ranks retained received paths for another
peer's wire; it does not propose a local forwarding-table installation. Its
private gather purpose omits the local resolution check while retaining import
policy, self-next-hop, validation and recovery-source exclusions. Ordinary
candidate gathering always selects forwarding admission. Neither `RSClient`
nor the native relay execution choice selects an exemption.
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- candidateAdmission, gatherPrefixCandidatesForLocked, gatherKeyCandidatesForLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoverySurvivorsLocked -->

Unresolved paths remain in Adj-RIB-In. The existing routing-change worker
re-runs selection after next-hop reachability changes, replacing the winner
with a reachable alternative or removing it from the Loc-RIB. Restored
reachability can select the retained path without another BGP UPDATE. Each
network instance's `RIBManager` resolves next hops strictly inside its own
routing table (`locrib.DefaultTables().Table(tableID)` in-process: table `254`
for `default`, tables `1000..1999` for named VRFs), never falling back across
tables. A forked RIB asks the engine through `route-metrics` with a mandatory
`table-id` matching its instance table; its bounded cache includes the
candidate destination and path fields and is cleared when the routing revision
changes. Prefixes share one answer when a single route decided it and none of them
covers the next hop
([one BGP event](https://github.com/ze-software/ze/blob/main/docs/architecture/forked-route-install.md#one-bgp-event-sends-its-routes-together)).
<!-- source: internal/component/bgp/plugins/rib/rib_aigp.go -- runAIGPSelection, reselectAIGPRoutes -->
<!-- source: internal/component/bgp/plugins/rib/rib_remote.go -- igpDistance, runRemoteMetrics -->
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- prospectiveDistance, prospectiveMetricKey -->

Each engine metric request has a five-second response bound. A failed lookup
leaves its candidate ineligible (`Resolved: false`) and is not cached. Both
`remoteRIB.prospectiveDistance` and `RIBManager.igpDistance` coalesce
`logger().Error` onto `noteMetricFailure` state transitions (`false -> true`)
so an engine outage does not flood logs while keeping fail-closed lookups
uncached. The remote-metric worker also coalesces lookup failures into one
`doctor-bgp-next-hop-metrics` warning through the SDK report bus and clears it
after a successful retry; report calls run outside peer admission and the
remote cache lock. When a reload removes a network instance, the plugin clears a
warning that it raised for that instance, because the next RIB of the instance does not
know of it.

The one-second revision poll, the feed, has the same bound. How it fails decides what
follows:

| The poll | What follows |
|----------|--------------|
| was sent whole, and no answer came in time, or was never sent, because other messages held the connection until its time was over | The plugin keeps running and polls again. It raises the same warning, and logs it when the warning begins: a lookup that is answered meanwhile ends the warning, and the next late poll begins it again |
| is the latest of the polls of an instance, and the engine answered none in time for 60 seconds (`metricSilenceMax`) | The feed fails as a refused one does, and the cause says how long the engine was silent |
| was refused, or its write timed out or stopped part-way | The feed is fatal. The plugin raises an error report, closes its connection, and ends with status 1. Its log names the feed, the network instance and the cause. When the feeds of several instances fail, the first cause stands. After a failed write the report cannot arrive, because that write closed the connection |
| met a connection that had ended | The feed ends and the plugin with it. This alone does not make the status 1, because a daemon stop closes the connection in the same way. The log has one line at level info, and nothing asks for a restart |

A poll whose write timed out or stopped part-way is fatal, because the engine cannot read
what follows a part of a message, and the sender then closes the connection. A poll that
was never sent leaves the connection as it was
([one caller's expiry](https://github.com/ze-software/ze/blob/main/docs/architecture/api/ipc_protocol.md#rpc-response-either-direction)).
<!-- source: pkg/plugin/rpc/write_cancel.go -- NotSentError, finishWrite -->

An answered poll clears the warning. It clears the cached distances only when the
routing revision changed. It selects the retained paths again when the revision changed,
or when a next-hop lookup failed since the last answered poll. That lookup is then asked
again, and the distances in the cache are not.

During an outage the distances already in the cache stay in use, because dropping them
would withdraw routes that still forward. The price is that a cached distance can be out
of date until a poll is answered. An engine that answers late still applies what the
plugin installs, so a route can meanwhile stay on a next hop that is gone. A next hop
that is not in the cache stays unresolved until the engine answers.

An UPDATE whose next hop is not in the cache waits up to five seconds for each lookup,
inside the handler of its delivery. A route request that gets no answer holds that handler
for 60 seconds, and one that waits behind other messages can hold it longer
([a sink per installer](https://github.com/ze-software/ze/blob/main/docs/architecture/forked-route-install.md#a-sink-per-installer-not-a-remote-loc-rib)).
The engine waits five seconds for a delivery, and one that failed stays
failed until the plugin restarts
([one BGP event](https://github.com/ze-software/ze/blob/main/docs/architecture/forked-route-install.md#one-bgp-event-sends-its-routes-together)). So
after a long outage `ze show doctor` can report that `bgp-rib` failed to apply an event
(`doctor-plugin-panic`) although it runs, and the engine refuses work that needs every
event applied, such as a source policy change, until `bgp-rib` restarts.

A long outage with many instances can end the plugin sooner. When the engine answers at
last, more than 100 late answers in a row, with no other line between them, close the
connection. The plugin can then end with status 0, because it reads the closed connection
as a stop.
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- prospectiveDistance, askProspectiveLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_remote.go -- igpDistance, noteMetricFailure, metricFailureActive, runRemoteMetrics, metricSilenceMax, metricAnswerLate, requestNotSent, failMetricFeed, metricConnectionClosed, reportRemoteMetricIssue, clearRemovedMetricWarning, reportRemoteMetricFailure -->
<!-- source: internal/component/plugin/process/delivery.go -- deliverBatch, deliveryTimeoutFromEnv, DrainEventsApplied -->
<!-- source: internal/component/plugin/doctor/checks_delivery.go -- panicRows -->
<!-- source: internal/component/plugin/server/source_policy.go -- SourcePolicyOwner.Call -->
<!-- source: pkg/plugin/rpc/mux.go -- discardOrphanResponse, badLine, maxConsecutiveBadLines -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- runRIBPlugin -->
<!-- test: internal/component/bgp/plugins/rib/rib_remote_issue_test.go TestRemoteMetricLateAnswerKeepsTheFeed, TestRemoteMetricPollThatWasNotSentKeepsTheFeed, TestRemoteMetricFailedLookupIsRetried, TestRemoteMetricOutageEndsWithAChangedRevision, TestRemoteMetricSilentEngineEndsTheFeed, TestRemoteMetricHalfWrittenPollIsFatal, TestMetricFeedKeepsNoCauseForAnEndedConnection, TestRIBPluginExitNamesTheFailedMetricFeed, TestFirstFailedMetricFeedNamesTheCause, TestRemovedInstanceClearsItsMetricWarning, TestEndedConnectionAsksForNoRestart -->
<!-- test: internal/component/plugin/doctor/checks_delivery_test.go TestDoctorClassChecks -->

Excluded routes remain visible to operators rather than disappearing silently:

- **Received and candidate rows:** When serializing stored received routes
  without holding write locks, `markHiddenFacts` evaluates every candidacy
  exclusion in election order — receive-gate validation
  (`validation-ineligible`), store-level candidacy exclusions shared with the
  election via `candidateAdmissionExclusion` (`import-policy-denied`,
  `srv6-sid-invalid`, `next-hop-self`), and forwarding admission via
  `entryNextHopResolvedForShow` (`next-hop-unresolvable`) and
  `entrySRv6SIDResolvedForShow` (`srv6-sid-unresolvable`) — setting core
  `"hidden": true` and `"hidden-reason"` on excluded rows, and `"hidden": false`
  with `"hidden-reason": null` on admitted and selected rows. During an active
  forked `route-metrics` outage (`metricFailureActive`), both show helpers read
  cached results fail-closed (`prospectiveDistanceCached`, `igpDistanceCached`)
  without issuing blocking per-row RPCs. Operators filter excluded routes via
  `show rib bgp | hidden` or `show rib bgp | where hidden-reason == ...`.
- **`request bgp rib inject`:** An inject naming an unresolvable next hop
  retains the route in Adj-RIB-In so later interior reachability selects it
  automatically, returns `"hidden": true` and `"hidden-reason": "next-hop-unresolvable"`
  alongside `"warning"` naming the next hop and remedy, and writes one `WARN` log
  carrying `doctor-bgp-next-hop-unresolvable`. A next hop that resolves through
  itself is the exception: it is logged once, not once per inject (next-hop
  recursion, below), and each answer still carries the `"warning"`. An inject that
  the attribute tables have no room for answers an error and stores nothing. The older
  route that it replaces is removed, and the prefix is elected again.
- **Runtime doctor checks:** `bgp-rib` tracks unresolved forwarding exclusions
  in bounded per-RIB `unresolvedNextHopTracker` instances
  (`maxTrackedUnresolvedNextHops = 4096`, cleared on resolution, withdrawal, or
  peer teardown) and declares three `runtime`-phase checks in Stage 1
  `sdk.Registration.DoctorChecks` answered by `OnDoctorCheck` in both internal
  and forked placements: `bgp-rib-unresolved-next-hop`
  (`doctor-bgp-next-hop-unresolvable`, warning),
  `bgp-rib-unresolved-srv6-sid` (`doctor-bgp-srv6-sid-unresolvable`, warning),
  and `bgp-rib-next-hop-metrics` (`doctor-bgp-next-hop-metrics`, warning over
  live `metricFailureActive`).
- **Next-hop recursion:** RFC 4271 Section 9.1.2.1 asks for a log message when
  a route fails resolvability because of mutual recursion. `igpcost.resolve`
  keeps the next hops it followed and sets `RecursionLoop` when the next one is
  among them. A missing route, a discard route and a chain of more than 8 hops
  leave it false. The set of excluded routes is the same in every case. `bgp-rib`
  writes one `WARN` when a path becomes excluded for this reason, under
  `doctor-bgp-next-hop-unresolvable`, or `doctor-bgp-srv6-sid-unresolvable` when
  the address is an SRv6 Service SID. It writes no second line while the path
  stays excluded with the same next hop, and the doctor finding says that the
  next hop resolves through itself. The exclusion tracker is what remembers a
  logged path, so a path beyond its cap of 4096 is not logged. A path that
  resolves, or leaves with its peer, and then loops again is logged again. A
  route injected with `request bgp rib inject` follows the same rule, and the
  command then writes no `WARN` of its own. Beyond the cap the tracker does not
  hold the injected route, so the command writes its own `WARN` at each inject,
  also when the peer itself sent the same prefix and next hop. A forked `bgp-rib` reads the same fact from `recursion-loop` in `route-metrics`.
  - **Limit:** two BGP routes that need each other are both excluded, so neither
    enters the Loc-RIB. Each lookup then finds no covering route, and each path
    reads as "no route" and not as a recursion.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline.go -- inboundSource.Next -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_row.go -- showRow -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_bestfact.go -- markHiddenFacts, entryNextHopResolvedForShow, entrySRv6SIDResolvedForShow -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- candidateAdmissionExclusion, injectRoute -->
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- prospectiveDistanceCached, entryNextHopResolvedCached, entrySRv6SIDResolvedCached, logNextHopLoops, logSRv6SIDLoops -->
<!-- source: internal/core/rib/igpcost/igpcost.go -- Distance, resolve -->
<!-- source: internal/component/bgp/plugins/rib/rib_remote.go -- igpDistanceCached -->
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop_doctor.go -- maxTrackedUnresolvedNextHops, unresolvedNextHopTracker, unresolvedNextHopDoctorDeclaration, unresolvedSRv6SIDDoctorDeclaration, nextHopMetricsDoctorDeclaration, doctorCheck, unresolvedNextHopDoctorCheck, unresolvedSRv6SIDDoctorCheck, nextHopMetricsDoctorCheck -->
<!-- source: internal/component/bgp/plugins/rib/doctor_codes.go -- codeDoctorBGPSRv6SIDUnresolvable, doctorDiagnosticCodes -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- runRIBPlugin -->

The promoted internal and forked Linux tests (`rfc4271-next-hop-kernel*.ci` and
`rfc4271-prospective-next-hop-kernel*.ci`) verify ordinary reachability,
prospective self-dependency exclusion, kernel installation, reselection and
removal after reachability loss, recovery without another UPDATE, and
preservation of a directly reachable control. Native producer faults exercise
the kernel-removal assertions after BGP and Loc-RIB clear.
<!-- source: internal/test/fixture/rfc4271_next_hop_daemon_fixture.go -- rfc4271NextHopWinner, rfc4271NextHopAbsent, rfc4271NextHopSurvivor -->
<!-- source: standards/rfc/discrimination/rfc4271/RFC4271-9.1.2.1-2.json -- native kernel removal records -->

Eligible routes are removed from consideration in criterion order. Before later
tie-breaks, MED removes each route whose MED exceeds another surviving route's
MED from the same neighboring AS. A route removed by an earlier criterion cannot
remove another route at MED. This whole-set step avoids insertion-order results
from pairwise conditional-MED comparisons.
<!-- source: internal/component/bgp/plugins/rib/bestpath_selection.go -- selectBestCandidates, retainLowestMED -->

`SelectBest` and `SelectMultipath` (`selectMultipathInto`) use the caller-owned
candidate slice as scratch: they can reorder its pointers via pure swaps while
retaining every candidate. Only MED survivors can become multipath siblings.
When more equal-cost candidates tie than `maximum-paths`, `selectMultipathInto`
partitions every equal-cost candidate and sorts them in deterministic
decision-process order (`compareCandidateAfterMED`: eBGP over iBGP, IGP cost,
router ID, cluster-list length, peer address, path ID, peer owner) before
taking the first `maximum-paths - 1` siblings, so the ECMP set never depends on
Go map iteration order. Single-best selection adds no allocation or map.
`SelectBestExplain` uses separate scratch to preserve the input order and original
indices. Each removed route names its elimination witness, even when that witness
later loses too.
<!-- source: internal/component/bgp/plugins/rib/bestpath.go -- SelectBest, SelectMultipath, selectMultipathInto, compareCandidateAfterMED, SelectBestExplain -->

| # | Reason | Rule | RFC | Notes |
|---|--------|------|-----|-------|
| 9 | `stale-deprioritized` | Route at or above depreference threshold loses to fresh route | 9494 | GR/LLGR stale-level; threshold = 2. A route received carrying LLGR_STALE from a neighbor Ze sent the LLGR Capability to enters at the threshold (`extractCandidate`) |
| 10 | `lost-local-pref` | Highest LOCAL_PREF wins | 4271 | Default 100 if absent |
| — | ACCEPT_OWN | The ACCEPT_OWN preference applies | 7611 | VPN-IP routes only; after LOCAL_PREF, before AIGP (`compareAcceptOwn`) |
| — | `aigp` | A path carrying AIGP beats one without it; then the lowest received AIGP plus interior distance wins | 7311 | After LOCAL_PREF, before AS_PATH; unsigned sums saturate |
| 11 | `lost-as-path-length` | Shortest AS_PATH wins | 4271 | AS_SET counts as 1 |
| 12 | `lost-origin` | Lowest ORIGIN wins (IGP=0 < EGP=1 < INCOMPLETE=2) | 4271 | |
| 13 | `lost-med` | Lowest MED wins (same neighbor AS only) | 4271 | Compared only when the neighbor AS matches. The neighbor AS is the leftmost AS of the AS_PATH; an IBGP-learned route with an empty AS_PATH was originated inside the local AS, so its neighbor AS is the local AS and two such routes compare MED. A path that begins with an AS_SET has no leftmost AS (the set is unordered, `firstASInPath`), so an IBGP aggregate led by one also takes the local AS, as Section 9.1.2.2 (c) says. An EBGP route with no leftmost AS (empty or AS_SET-led), or a route whose session class is unknown, compares no MED (`neighborAS`, `bestpath.go`). Section 9.1.2.2 (c) gives a route that carries no MULTI_EXIT_DISC the lowest possible value, 0, so an absent attribute wins this step |
| 14 | `lost-ebgp-over-ibgp` | eBGP preferred over iBGP | 4271 | eBGP = PeerASN != LocalASN; an unknown local AS (`LocalASN == 0`) ranks after both eBGP and iBGP rather than skipping the step |
| 15 | `lost-igp-cost` | Lowest resolved interior distance to next-hop | 4271/7311 | Recursive BGP hops contribute received AIGP, not MED; an unresolved next hop ranks last and is distinct from zero. The RFC 4271 skip for a reachable next hop with no cost never arises, because every Loc-RIB path carries a metric |
| 16 | `lost-router-id` | Lowest Router ID / ORIGINATOR_ID wins | 4271/4456 | Numeric IP comparison; a missing Router ID / ORIGINATOR_ID ranks after every known value rather than skipping the step |
| 17 | `lost-cluster-list-length` | Shortest CLUSTER_LIST wins | 4456 | Section 9 inserts this between RFC 4271 steps f) and g). Counted in CLUSTER_IDs; an absent attribute counts zero. Unconditional |
| 18 | `lost-peer-address` | Lowest peer IP address wins | 4271 | Numeric IP comparison |
| 19 | `lost-path-id` | Lowest received ADD-PATH path identifier wins (final tiebreak) | Ze | Not RFC text: RFC 7911 gives the identifier no rank. It orders two paths of one session that tie on every step above, so the elected path does not depend on storage order |
<!-- source: internal/component/bgp/plugins/rib/ -- best-path selection implementation -->

Under ADD-PATH (RFC 7911) every path a session holds for a CIDR prefix is a
candidate of the one selection for that prefix: RFC 8277 Section 3.1 makes two
paths of one session, under different path identifiers, comparable. The RIB
elects one best per prefix across every peer and every path, and the
best-change names the winning path by its path id
(`gatherPrefixCandidatesLocked`, `rib_commands.go`).
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- gatherPrefixCandidatesLocked -->

### A Local Aggregate Beside a Learned Route

The BGP decision process ranks learned routes only. When `bgp aggregate` forms
an aggregate for a prefix that BGP also learned, BGP still elects the learned
route, and the Loc-RIB then selects the aggregate over it. The Loc-RIB ranks
routes of other sources against the aggregate by distance. The learned route is
selected again when the aggregate goes.
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->
<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- aggregateDiscardPath, publishAggregateRoute -->

### Candidate Extraction

Before comparison, each route's stored attributes are read under one mark, and the
distance to its next hop is asked for when that mark has ended. Both go into a flat
`Candidate` struct: LocalPref, AIGP, HasAIGP, IGPCost, ASPathLen, FirstAS,
Origin, MED, PeerASN, LocalASN, OriginatorIP, ClusterListEntries, PeerIP, PeerAddr,
StaleLevel. Router ID
and peer address comparisons use typed `netip.Addr` fields for zero-allocation
numeric ordering. `ClusterListEntries` counts CLUSTER_IDs rather than octets and
is `uint16`, because a CLUSTER_LIST can carry 16383 of them.

An election holds its `bestPrev` shard before reading the peer map. Prior
interner values are resolved before `peerMu.RLock`; candidate selection,
sibling interning, and winner metadata reads run under that peer admission.
DOWN removes the peer under `peerMu`, releases it, then purges best-path shards
for both winners and multipath siblings (`purgeBestPrevSlot`) and re-elects
every affected route (`emitPurgedWithdraws`) so a departed sibling's stale next
hop leaves the Loc-RIB immediately. No peer writer waits for a shard while
holding `peerMu`, and Loc-RIB publication happens after peer admission is
released so synchronous subscribers can read peer state.
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- checkRouteBestChange, purgeBestPrevForPeer -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- handleStructuredState, handleState -->

Both state handlers also record the session's configured name
(`recordPeerName`), and it outlives the session the way `peerUp` does, so a
name selector still reaches a down session's retained and sent routes.
<!-- source: internal/component/bgp/plugins/rib/rib_peer_name.go -- recordPeerName, selectsPeer -->

The peer-map lock does not protect route handles against UPDATE mutation.
`AppendPrefixPathsRetained` and `AppendKeyPathsRetained` retain each storage
revision under `PeerRIB.mu`; gathering transfers entry and label ownership to
the candidate. Winner and ECMP metadata, including AS_PATH, next hop, labels,
SRv6 SID, and BLACKHOLE action, use those retained revisions, not a second route
lookup. A changed winner reserves its peer interner slot before releasing
`peerMu`, so DOWN must fence even an admitted first publication with no prior
record. Candidate references and peer admission are released before next-hop
or metric interning and Loc-RIB callbacks. Failed next-hop or metric admission
releases the reserved slot; successful insertion transfers it to the record.
A same-best decision acquires no new peer reference.
<!-- source: internal/component/bgp/plugins/rib/storage/peerrib.go -- AppendPrefixPathsRetained, AppendKeyPathsRetained -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- gatherPrefixCandidatesLocked, gatherKeyCandidatesLocked, releaseCandidates -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- checkRouteBestChange -->

Same-best also requires the same attribute set. The record keeps the winner's
`AttrFingerprint`, so a re-announcement that changes only an attribute (a
COMMUNITY, a LOCAL_PREF) publishes a best change, and BMP's Loc-RIB follows it.
A zero fingerprint is unknown and never compares equal. Attaching a community to
a stored route changes its fingerprint once, so it publishes one change. A published change
carries the winner's attribute set as an owned copy (`storedAttributes`), read
before the candidates are released; stored attributes that cannot be read publish
the change without it and logs a warning, and a consumer that needs the set
refuses that entry. The replay walks read the same pair through `replayPath`.
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- sameAttributeSet, storedAttributes, setEntryPath, replayPath -->

### Enforced Before Selection (Not Best-Path Reasons)

These checks are implemented, but as ingress filters that reject the UPDATE
before it reaches best-path selection, so they never appear as a reason in the
enum above:

- **AS loop detection** (own ASN in AS_PATH): rejected on ingress by the reactor
  loop filter on all sessions (RFC 4271 Section 9).
- **Cluster-list loop detection** (RFC 4456, own Router ID in CLUSTER_LIST):
  rejected on ingress by the same loop filter (iBGP sessions). A route that
  survives this filter still has its CLUSTER_LIST length compared at step 17.
- **Originator-ID loop detection** (RFC 4456, own Router ID as ORIGINATOR_ID):
  rejected on ingress by the same loop filter (iBGP sessions).
- **OTC mismatch** (RFC 9234, Only-To-Customer attribute validation): enforced
  by the bgp-role plugin.

<!-- source: internal/component/bgp/reactor/loopdetect/loop.go -- ingress AS/cluster-list/originator-id loop filter -->
<!-- source: internal/component/bgp/plugins/role/otc.go -- RFC 9234 OTC validation -->

## AIGP session policy

`session aigp enabled` controls receipt and transmission per peer or group.
Without an explicit value, iBGP enables AIGP and eBGP disables it.
Malformed AIGP TLVs and attributes received on a disabled session are discarded
before the received UPDATE reaches the RIB or a forwarding consumer. An
attribute whose first AIGP TLV holds the maximum metric, 0xffffffffffffffff, is
discarded the same way (RFC 7311 Section 3.2). The route stays, without AIGP.
<!-- source: internal/component/bgp/message/rfc7606.go -- validateAIGPAttr -->

`session aigp originate` defaults to false. `link-metric` supplies a non-zero
distance for a peer link without an IGP, in units comparable to the domain's IGP.
`domain-as` lists the external ASes inside that administrative domain.
Origination is checked after export policy and requires this speaker as next hop.
Raw UPDATE injection uses the same enabled, originate, local-next-hop and
domain-AS checks; received-route forwarding follows the separate policy below.
The local-next-hop check applies to each announced section: legacy NLRI uses
NEXT_HOP, and MP_REACH uses all its decoded next-hop addresses. An unrelated
legacy attribute cannot authorize a remote MP next hop.

A disabled session strips AIGP at the final writer, including raw forwarding and
replay. Forwarding with an unchanged next hop preserves the received attribute;
next-hop-self adds the resolved interior distance or the configured source-link
metric, changing only the first metric TLV. Mixed legacy and MP announcements
are split before this edit, so each uses its governing received next hop.
Explicit withdrawals and unrelated attributes survive the split. When a direct
next-hop-self increment has no non-zero distance, Ze withholds the announcement
and withdraws it instead of silently removing AIGP. The withdrawal reaches the
wire only where the recipient was advertised the route (RFC 4271 Section 3.1),
but every recipient it was withheld from is retained with the received
generation, and is announced the route once a distance becomes available. A
failed write discards that record, as it does for an announcement, and a
withdrawal that decides nothing about AIGP, such as a relay recovery's
withdrawal of an obsolete owner, leaves it in place. Without ADD-PATH every
source shares the recipient's key, so a withdrawal from one source, withheld or
written, never replaces another source's live record: the recipient may hold
that source's route, and its own distance changes must still re-advertise it.
A resolved recursive sum may be zero; it remains an announcement with the
computed AIGP. A source withdrawal, replacement or disconnect still invalidates
the generation. A recursive BGP next hop with no AIGP is different: RFC 7311
Section 3.4.3 explicitly requires removal of the attribute in that case.
<!-- source: internal/component/bgp/reactor/forward_aigp.go -- applyFactsAIGP -->
<!-- source: internal/component/bgp/reactor/aigp_readvertise.go -- noteAIGPWrite, commitAIGPWrites, replayAIGP -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody -->

The received metric is retained separately from MED in best-path events and the
shared Loc-RIB. Selection resolves both legacy NEXT_HOP and MP_REACH next hops;
it reads AIGP from the RIB's pooled attribute framing. Recursive static routes
follow their next hop without adding the
static route's preference metric; terminal IGP or directly attached static routes
contribute their interior metric once. Route-install RPC carries this distinction
for forked producers. An unknown interior distance is never treated as a zero-cost
connected route.

The reactor retains received AIGP generations independently of the transient
UPDATE cache. It records a recipient only after that recipient's final UPDATE
passes egress processing and its buffered socket write succeeds. Routing changes
recompute advertisements only for those recipients. Replay uses the original
received metric and current egress policy under the original sender's authority.
Retained input and pending withdrawal records distinguish the original peer
owner and physical connection, including two configured peers at one address.
Replay reads its original receipt's immutable source facts and its original
Peer's configured link metric; a current peer found by address supplies neither.
Missing or mismatched originals refuse replay with
`doctor-bgp-aigp-original-source`; `ze show diagnostic
doctor-bgp-aigp-original-source` explains the refusal and `ze request restart`
rebuilds source-session facts.
An old connection's cleanup removes only that connection's retained records.
These facts grant no output permission: existing sender, source-generation,
policy and final-writer checks still govern every metric replay.
Its distance comes from the next hop retained for that route, including IPv4
unicast received in MP_REACH. Four-octet IPv4 next hops can be reconstructed in
legacy framing, replacing any sibling NEXT_HOP from the stored attribute block
with the route's own next hop. A negotiated 16- or 32-octet IPv6 next hop remains
in MP_REACH during reconstruction, including recovery after a cost withdrawal.
Withdrawals, replacements and disconnects invalidate retained generations; queued
replays check the generation and destination session again before writing.
An invalidation does not wait for a replay whose export filter is slow
([a slow export filter](https://github.com/ze-software/ze/blob/main/docs/architecture/bgp/structural-forwarding.md#a-slow-export-filter)).
A replay already queued for a record with the same outcome is not queued again,
so one batch never writes the same UPDATE twice. The forward worker releases
that claim when its batch ends, whether the write emitted the UPDATE or nothing
(PATHS-LIMIT, the adj-out filter, a rejected final policy), so a later pass with
the same outcome queues it again.
<!-- source: internal/component/bgp/reactor/aigp_readvertise.go -- replayAIGP, releaseAIGPReplays -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler -->

Live AIGP announcements and their later attribute-free withdrawals use the same
source FIFO. A source that has entered this path stays on it across settings
reloads. Live items also carry a session generation, checked before destination
writes, so reconnect or peer replacement cannot publish an old queued item.
A collector without a forwarding role acquires no recipients.

In process, the RIB subscribes to Loc-RIB changes and reruns selection over
every retained route after each change, coalescing bursts into one pending
scan. A change of interior cost alone, with no BGP UPDATE, therefore moves the
best path, whether or not the candidates carry AIGP.

The same walk runs when a config reload changes a selection rule
(`maximum-paths`, `relax-as-path`, `srv6-sid-resolvability`, or the blackhole
honoring rules). The RIB
installs the new rules in the commit's apply phase and reselects there, so a
prefix that receives no further UPDATE still answers under the new rule. A
rollback installs the previous rules the same way and reselects again. The walk
runs one election per route, keyed by the prefix for a CIDR family and by the
route key otherwise, never by the path identifier: one election already
gathers the path of every peer holding the prefix.
<!-- source: internal/component/bgp/plugins/rib/rib_aigp.go -- runAIGPSelection, reselectAIGPRoutes -->

The RIB reads interior distances from the engine's registered `route-metrics`
RPC when it runs in a subprocess. When the routing revision changed, a
one-second revision poll invalidates its next-hop cache and reruns selection, including
recursive BGP metric changes. After a failed lookup it reruns selection alone.
The metric response preserves whether resolution was recursive, so the forked
cache also distinguishes a computed recursive zero from a direct zero.
Selected paths and withdrawals return through `route-install` and `route-remove`.
The subprocess remembers the last path it sent for each route. It skips a path
the engine Loc-RIB would treat as unchanged, so an UPDATE that keeps the same
best path sends no RPC.
The metric feed is mandatory: a refused or half-written poll, or an engine that answered
none in time for 60 seconds, ends the subprocess with status 1. One late answer does not
(Phase 2 above).
Derived bindings are deleted. With nothing written, `bgp-rib` receives
`bgp:update` and `bgp:state` from every peer by its registered participant
defaults. Only an explicitly written `aigp` configuration activates the
declared bus requirement (`bgp-rib` receiving `bgp:update` and `bgp:state`); an
operator's `bus` override that removes those inputs when `aigp` is explicitly
configured is refused at commit naming the completing bus line. Default iBGP
AIGP (where `aigp` is not written) activates no bus requirement and does not
refuse cutting `bgp-rib` on a peer, while default best-path selection still
compares AIGP. A reload that adds or removes `bgp-rib` receive delivery does
not restart the running sessions: the RIB catches up with a ROUTE-REFRESH, or a
session restarts when its peer cannot re-send
(`docs/architecture/core-design.md`, "BGP Peer Reload: Swap or Restart").

Origination uses configured metrics only. Ze does not automatically derive
origination policy from redistribution. ACCEPT_OWN re-import is disabled;
non-RD families still discard the community and all normal loop checks apply.

<!-- source: internal/component/bgp/reactor/aigp_readvertise.go -- retained sources and committed recipients -->
<!-- source: internal/component/bgp/plugins/rib/rib_remote.go -- forked metrics and selected-path publication -->
<!-- source: internal/component/plugin/server/dispatch_route_metrics.go -- registered metric RPC -->
<!-- source: internal/component/bgp/config/redistribute_binding.go -- mandatory selection inputs -->
<!-- source: internal/component/bgp/reactor/forward_aigp.go -- forwardUpdateSelected, aigpNextHop -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRS -->

The `bgp-nexthop-self-local-auto-frr` interop scenario uses separate containers
for its non-loopback source, FRR, GoBGP and byte-recording recipient. A received
127/8 NEXT_HOP fails syntactic validation; a next hop owned by Ze's host fails
semantic validation. Neither topology can prove configured source-link cost.
After all sessions' initial EORs, the checker releases the source with a
readiness route. The wire recipient requires metric 107, an exact unknown-cost
withdrawal, and metric 111 after a route-install RPC, without another source
UPDATE. Further metric 7, zero and 7 transitions retain the original recovery
controls; GoBGP must keep received metric 100 with unchanged next hops.
<!-- source: internal/component/bgp/message/rfc7606.go -- validateNextHopAttr -->
<!-- source: internal/component/bgp/reactor/session_next_hop.go -- invalidReceiveNextHop -->
<!-- source: internal/le/interoplab/bgp/check_aigp_wire.go -- requireAIGPWire -->
<!-- source: internal/le/interoplab/bgp/check_aigp_source_cost.go -- checkAIGPSourceCostFRR -->

<!-- source: internal/component/bgp/reactor/config_aigp.go -- per-session AIGP policy -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- AIGP receive boundary -->

## Complete Reason Table

All reasons in evaluation order. A route gets exactly one reason: the first check
it fails.

| Value | Reason | Phase | RFC |
|-------|--------|-------|-----|
| 0 | `none` | - | - |
| 1 | `nlri-syntax-invalid` | Validation | 7606 |
| 2 | `attr-structure-malformed` | Validation | 7606 |
| 3 | `duplicate-mp-reach` | Validation | 7606 |
| 4 | `attr-flags-invalid` | Validation | 7606 |
| 5 | `attr-value-invalid` | Validation | 7606 |
| 6 | `mandatory-attr-missing` | Validation | 4271 |
| 7 | `family-not-negotiated` | Validation | 4760 |
| 8 | `rpki-invalid` | Validation | 6811 |
| 9 | `stale-deprioritized` | Selection | 9494 |
| 10 | `lost-local-pref` | Selection | 4271 |
| 11 | `lost-as-path-length` | Selection | 4271 |
| 12 | `lost-origin` | Selection | 4271 |
| 13 | `lost-med` | Selection | 4271 |
| 14 | `lost-ebgp-over-ibgp` | Selection | 4271 |
| 15 | `lost-igp-cost` | Selection | 4271 |
| 16 | `lost-router-id` | Selection | 4271/4456 |
| 17 | `lost-cluster-list-length` | Selection | 4456 |
| 18 | `lost-peer-address` | Selection | 4271 |
| 19 | `lost-path-id` | Selection | Ze |

## Implementation Notes

- **Type:** `uint8` -- 20 values (0-19), extensible up to 255.
- **One field, not two:** Biorouting splits this into `HiddenReason` (validation) and
  implicit sort order (selection). Ze uses one field because both give the same
  reason: why the route is not the best.
- **String conversion:** Only on JSON output. Internal representation is always `uint8`.
- **Cost:** One byte per route entry. Set once during validation or selection, never
  updated after.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block. It loads the connected routes source itself, as a dependency its own registration declares, and the load is shown as implied. A written `connected { }` block keeps working and never starts a second instance. | Requiring a `connected { }` block before a next hop on a directly connected subnet resolves. Answering that gap with a warning alone. Naming the connected plugin or the BGP RIB in engine or config code to make the load happen. Running a second connected instance beside a configured one. | plan/records/ruling-bgp-rib-loads-connected.md | 2026-11-28 |

## Related Documentation

- `docs/architecture/route-types.md` -- route struct inventory and data flow
- `docs/architecture/core-design.md` -- reactor, FSM, wire layer
- `docs/architecture/wire/messages.md` -- BGP message parsing
- `docs/architecture/plugin/rib-storage-design.md` -- RIB storage internals
- `standards/rfc/short/rfc4271.md` -- BGP-4 specification
- `standards/rfc/short/rfc7606.md` -- revised error handling for UPDATE messages
- `standards/rfc/short/rfc6811.md` -- RPKI-based origin validation
