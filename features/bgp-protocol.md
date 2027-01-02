# BGP Protocol

## Meta

| Field | Value |
|-------|-------|
| Name | BGP Protocol |
| Page | docs/features/bgp-protocol.md |
| Kind | protocol |
| Subsystem | bgp |
| Scope | partial |
| Scope gaps | RFC 4271 MinRouteAdvertisementIntervalTimer (gap rows RFC4271-9.2.1.1-2 and RFC4271-9.2.1.1-3), RFC 4271 gap rows RFC4271-8.2.2-47 and RFC4271-9.2.2.2-9, RFC 4271 rows RFC4271-5.1.6-1 RFC4271-6.2-3 RFC4271-9.2-2 and RFC4271-9.2-3 the ledger marks partial |
| Level | experimental |
| Components | internal/component/bgp, cmd/ze, internal/component/config/infra |
| Real-path tests | test/plugin/bgp-update-delay.ci, test/plugin/end-of-rib-follows-table.ci, test/plugin/bgp-update-delay-converges.ci, test/plugin/bgp-update-delay-validation.ci, test/ui/bgp-update-delay-command.ci, test/plugin/rfc8212-ebgp-no-import-policy.ci, test/plugin/rfc8212-ebgp-no-export-policy.ci, test/plugin/rfc8212-ibgp-no-policy-unchanged.ci, test/reload/rfc8212-explicit-policy-reload.ci, test/plugin/bgp-delay-open.ci, test/plugin/bgp-delay-open-bfd-strict.ci, test/plugin/role-incoming-open-isolation.ci, test/plugin/role-incoming-open-isolation-forked.ci, test/plugin/incoming-preopen-update-isolation.ci, test/plugin/incoming-open-learned-isolation.ci, test/plugin/incoming-open-learned-isolation-forked.ci, test/plugin/bgp-best-route-transit-default.ci, test/plugin/bgp-best-route-needs-export-policy.ci, test/plugin/bgp-best-route-refresh-selected.ci, test/plugin/gr-retained-count-on-tcp-loss.ci, test/plugin/gr-retained-count-on-tcp-loss-forked.ci, test/plugin/gr-notification-retains-no-route.ci, test/plugin/peer-state-connect-refused.ci, test/plugin/peer-state-prefix-limit-hold.ci, test/plugin/metrics-peer-fsm-state.ci, test/plugin/rfc2545-condition-flip-readvertise.ci, test/plugin/rfc2545-condition-flip-forked-adj-rib-in.ci, test/plugin/scoped-peer-prefix-refresh.ci, test/ui/show-rib-bgp-deleted-spellings.ci, test/plugin/show-rib-bgp-default-scope.ci, test/plugin/show-rib-bgp-hidden-reasons.ci, test/plugin/show-rib-bgp-multipath-members.ci, test/reload/show-rib-bgp-multipath-reload.ci, test/plugin/show-rib-bgp-selected-every-family.ci, test/plugin/show-rib-bgp-limit-rpki.ci, test/plugin/show-rib-bgp-limit-rpki-disabled.ci, test/plugin/show-rib-bgp-limit-rpki-store-silent.ci, test/plugin/show-rib-bgp-limit-rpki-store-stopped.ci, test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci |
| Interop | bgp/bgp-update-delay-frr, bgp/bgp-ebgp-ipv4-frr, bgp/bgp-ibgp-frr, bgp/bgp-ebgp-gobgp, bgp/bgp-routes-from-bird, bgp/bgp-rfc8212-default-reject-frr, bgp/bgp-delayopen-frr, bgp/bgp-best-route-transit-frr, bgp/bgp-best-route-transit-bird, bgp/bgp-med-ibgp-ordinary-post-selection-removal-gobgp, bgp/bgp-gr-retention-bird, bgp/bgp-gr-restart-marker-order-frr, bgp/bgp-gr-restart-marker-order-bird, bgp/bgp-gr-dynamic-member-as-change-frr, bgp/bgp-rfc2545-neighbor-condition-flip-frr |
| RFCs | rfc4271, rfc4760, rfc6793, rfc4724, rfc7606, rfc8654, rfc8212 |
| Docs | docs/features/bgp-protocol.md |
| Doc review | 2027-01-02: read the row on a route naming this speaker in `docs/features/bgp-protocol.md` against `announceLocalAddresses`, `routerAddresses`, `setRouterAddresses` and `isSelfNextHop`. It matches. Link-local addresses are left out, which the linked page says. 2026-12-31: judged the startup hold section of `docs/features/bgp-protocol.md` against `deferAtStart`, `updateDelayHold` and `evaluateReleasesLocked`. 2026-12-28: judged this declaration and the changes to `docs/features/bgp-protocol.md` since 2026-12-17 against code. Aggregation: aggregate.go, aggregate_peers.go, aggregate_standing.go, aggregate_retry.go. L3VPN PE: `exportCustomerRoute`, `sanitizeCEExtCommunities`, `distributeSamePE`, `EnsureVRFLabels`, `l3vpnPopWireEntry`, `applyNonBGPRouteBatch`. Long-lived graceful restart: `LLGREgressFilter`, `evaluateLLGREgress`, `refuseExternalAdvertiseStale`, `staleChainFor`. Also `SelectMultipath`, the OTC and non-transitive community rows, `verifyLocalAddressKept`, `awaitLocalAddress`, `tellsNeighbor`, `advanceAfterOpen`, `selectNegotiationEpoch`, `updateDelayHold`, `selectionDeferral`, `validateDisseminationProcess`, `infra` and feature-gates.txt. Corrected here: transit needs no `bus` block, the address check is per network instance, two refusals send no NOTIFICATION, some peers are not waited for by `update-delay`, a build without BGP has no MRT recording, and `infra` has five seams. Corrected in the page: three rows of the egress table (internal session, AS_SET exemptions, Origin Validation State). Read but not judged against code: the operators behind `show rib bgp` (only their names were confirmed), the selected-route refresh, the `le chaos run` and `le perf` sentence, and the BMP build sentence. Page text that did not change since 2026-12-17 was not judged again, except the egress rows named above |
| Defect review | 2026-11-23: RFC 4271 Section 9.1.2.2 iBGP MED post-selection preservation implemented and backed by ordinary-path unit and GoBGP interop proof; spec-rfc-verdict-fix-bgp open; journal helper-bypassed-by-an-open-coded-copy forward-rail rows taken as open |

## Description

`bgp-rib` carries ordinary BGP transit between peers, and needs no `bus` block for
it. A peer whose `bus` block narrows the messages must keep those that `bgp-rib`
needs. Ze advertises the selected learned route to each destination
whose export policy accepts it. On a new session or a route refresh, Ze sends
the current exportable selection. [Ordinary transit configuration](../docs/guide/route-reflection.md#without-route-reflection)
<!-- source: internal/component/plugin/busgraph/dissemination_validate.go -- ValidateDisseminationBindings -->
<!-- source: internal/component/bgp/plugins/rib/rib_ordinary_destination.go -- updateSelectedDestination -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_refresh.go -- requestRefresh -->
<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->

`bgp peer <address> timer delay-open <seconds>` holds the local OPEN until the
remote OPEN arrives or the configured 1–240 second timer expires. Zero disables
the wait. Strict BFD keeps the handshake bounded while waiting for BFD Up.
Ze also holds its OPEN while an import filter still lacks the data to judge the
peer's routes, such as an IRR prefix list, whatever `delay-open` says.
An incoming connection validates its role without changing an incumbent's
learned relationship; selection publishes its retained OPEN pair before peer-up.
<!-- source: internal/component/bgp/reactor/session_connection.go -- connectionEstablished -->
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- advanceAfterOpen -->
<!-- source: internal/component/bgp/reactor/session_open_admission.go -- selectNegotiationEpoch -->

Ze refuses a commit that removes from every interface of its network instance an
address that a peer or a group names as its local or link-local address, or an aggregate as its next hop. The
refusal names the peer, the address, the interface or the VRRP group that had it, and
the fix.
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept -->

A peer whose configured local address is on no interface waits and makes no connection.
`show bgp peer` gives the reason `address-wait`, and the peer starts by itself when the
address is there. An Established session that loses its address without a commit
continues until TCP fails or the hold time ends. Peers with `connection local ip auto`
and members of a dynamic group do not wait.
[A peer whose local address is absent](../docs/guide/bgp-peering.md#a-peer-whose-local-address-is-absent)
<!-- source: internal/component/bgp/reactor/peer_local_address.go -- awaitLocalAddress, localAddressAllowsStart -->

Ze answers a connection that it refuses with the NOTIFICATION Cease / Connection
Rejected before the close. It sends none while it stops, or when a session took the
connection and could not use it.
[What a refused neighbor reads](../docs/guide/bgp-peering.md#what-a-refused-neighbor-reads)
<!-- source: internal/component/bgp/reactor/inbound_refusal_diagnostic.go -- refuseInbound -->

`bgp aggregate <prefix>` makes `bgp-rib` synthesize one IPv4 or IPv6
aggregate route while selected routes more specific than the prefix exist,
following RFC 4271 Section 9.2.2.2, install it in the Loc-RIB as a discard route, and announce
it to the peers outside the contributing ASes.
Routes whose MULTI_EXIT_DISC differs are not aggregated: the aggregate is
suppressed and a warning names the prefix. ORIGIN is the worst of the
contributors (INCOMPLETE, then EGP, then IGP). When the contributors'
NEXT_HOPs differ, `next-hop` names the local address to use, and the
aggregate is suppressed when that address is not local; without it Ze picks a local session or interface address of
the family.

The aggregate is originated from the local AS (`bgp session asn local`)
whatever contributes to it, the consistent brief aggregation of RFC 9774
Section 5.2. Its AS_PATH is empty before Ze adds the local AS for an external
peer, so one ROA for the prefix and that AS covers it. `brief-origin-as <asn>`
names another origin: the AS_PATH is then the leading AS_SEQUENCE the
contributors share, cut after the right-most instance of that AS, and the
aggregate is suppressed with a warning when that sequence does not hold it. A
configuration with no local AS and no `brief-origin-as` is refused, and so is one
that leaves `aggregator` true, its default, without a local AS and a `router-id`.
The AS_PATH never holds an AS_SET, and ATOMIC_AGGREGATE is set
when a contributor carries it or when AS numbers were left out. The
contributors' AGGREGATOR attributes are discarded, and Ze attaches its own
(local AS and router ID) unless `aggregator false`. The aggregate carries none
of the contributors' standard, extended or large communities. Unit tests cover the
synthesis, the origin AS, the discard route and the peers it is sent to. The
interop scenario `bgp-aggregate-withheld-from-contributor-frr` configures an
aggregate between two FRR routers; it is written and has not been run yet. No
functional test configures aggregation.

On this router the aggregate is a discard route (RFC 9774 Section 6.3). A packet
that a more specific route covers is forwarded by that route, and any other
packet inside the prefix is dropped while the aggregate is the selected route.
It is selected over every route BGP learned for exactly that prefix. A static,
connected or IGP route for exactly that prefix wins at the default distances, and
then forwards. `show rib` marks the discard with `forwarding-action` `blackhole`.
The NEXT_HOP peers are told is the one above, and the discard is never announced.

A more specific route does not contribute when its next hop is reachable only
through a route the discard would hide, such as the default route.

Ze does not announce the aggregate to an AS that contributed to it (RFC 9774
Section 6.2). Those are every AS in the AS_PATH of a contributing route, and the
AS of the external peer the route came from. A peer whose AS starts contributing
later has the aggregate withdrawn, and one whose AS stops contributing is sent
it. An internal peer never counts as a contributing AS. A peer with
`rib from disable` is not sent the aggregate.
A peer the aggregate is kept from is not sent a route Ze learned for exactly that
prefix either, while the aggregate exists. A peer that could not be sent the
aggregate keeps such a learned route. The aggregate is sent to it again after 30
seconds when the sending failed, and after a change of its export policy when that
peer could not take the route. The MED goes to internal peers only.
Two entries that name one prefix, such as `10.0.0.0/8` and `10.1.0.0/8`, are
refused. The more specific routes are not
suppressed for anyone.
<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- parseAggregateRule, refuseUnformableAggregate, synthesizeAggregate, aggregateCheckMED, aggregateOrigin, aggregateNextHop, aggregateOriginAS, aggregateBriefASPath, aggregateAtomic, aggregateOwnAggregator, encodeAggregateAttributes, formatAggregateAnnounceCommand, contributorsBesideDiscard, recomputeAggregateRule, publishAggregateRoute -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_peers.go -- aggregateContributingASes, aggregateWithheldFrom, takesAggregates, aggregateAnnounceCommandFor, settleAggregatePeers, replayAggregatesToPeer -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_standing.go -- learnedHeldBackLocked -->
<!-- source: internal/component/bgp/plugins/rib/aggregate_retry.go -- retryAggregates, offerRefusedAggregates -->
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- list aggregate -->
<!-- source: internal/le/interoplab/bgp/check_aggregate_frr.go -- checkAggregateFRR -->

23 address families, 15 capabilities, 15 path attributes. `bgp update-delay max-delay <seconds>` holds the first advertisement of a speaker that has just started until every configured peer has sent its End-of-RIB marker (a peer without Graceful Restart, or with the Restart State bit set, is not waited for), until an optional `establish-wait` expires, or until `max-delay` expires, so a neighbor receives one settled route set instead of an initial set followed by corrections. `show bgp update-delay` reports whether the speaker is holding and what it waits for. <!-- source: internal/component/bgp/reactor/update_delay.go -- updateDelayHold --> When `max-delay` is not written, a first start does not hold, and a start after BGP ran with Graceful Restart before holds for at most 120 seconds. `max-delay 0` never holds. After such a restart `establish-wait` does not end the hold. Each network instance has its own `update-delay` and its own hold, and one that a reload removes and adds again goes on with the rest of it. Ze does not wait for a neighbor that `shutdown` keeps down, or for one that a reload removes. <!-- source: internal/component/bgp/reactor/deferral_bound.go -- DeferralBound, deferAtStart, awaitedPeers, settleStartupHolds --> For as long as an instance holds, `bgp-rib` also defers best-path selection there per address family, as RFC 4724 Section 4.1 requires of a restarting speaker: a family is selected once every configured peer has negotiated and each one that advertised Graceful Restart without the Restart State bit has sent its End-of-RIB for that family, or once the hold reaches its limit. A peer without the capability, or with the Restart State bit set, is not waited for. <!-- source: internal/component/bgp/plugins/rib/selection_deferral.go -- selectionDeferral, onPeerNegotiated, evaluateReleasesLocked, deferSelection --> The whole BGP subsystem is compile-out-able with the `ze_bgp` build tag. The default feature list includes it, while bare `ze_core` builds drop `internal/component/bgp` entirely -- engine, wire codec, RIB, and every BGP plugin -- plus `flowspec-firewall`, which translates BGP-delivered flowspec routes and is meaningless without it. Both composition roots are gated (the generated `all_ze_bgp.go`, and the `package main` root, which splits into `cmd/ze/dispatch_bgp.go` for the CLI registration under `ze_core && ze_bgp` and `cmd/ze/infra_bgp.go` for the always-on seams, which needs no `ze_core`), and a `bgp {}` config block is rejected as an unknown field rather than silently ignored. A BGP-less daemon still runs OSPF, IS-IS, static routes, the FIB, and flow export. It has no MRT recording, because the MRT plugin is under the same tag. The route-action vocabulary, the BGP message-type codes, and the best-path-change event contract those consumers share live in always-on `internal/core/bgp/*` leaves, and the places always-on code used to call into the engine are inversion-of-control seams the engine fills from its own `init()`. `internal/component/config/infra` carries five of them: `ze config dump/diff/validate` resolution, BGP peer validation, missing-policy reporting, the peer summary, and the graceful-restart marker. `le chaos run` and `le perf` drive an in-process reactor and force `ze_bgp` on. Within a `ze_bgp` build the BMP monitoring plugin (RFC 7854/8671/9069) is independently compile-out-able with the `ze_bmp` build tag: it is a dependent gate. BMP imports the engine, so `all_ze_bmp.go` is generated with `//go:build ze_bgp && ze_bmp`, and a `ze_bmp`-without-`ze_bgp` build links neither BMP nor the engine. <!-- source: feature-gates.txt -- ze_bgp --> <!-- source: internal/le/repo/featuretags/daemontags.go -- DaemonTags --> <!-- source: internal/component/plugin/all/all_ze_bgp.go -- gated BGP imports --> <!-- source: cmd/ze/dispatch_bgp.go -- gated BGP CLI dispatch root --> <!-- source: cmd/ze/infra_bgp.go -- gated BGP infra-seam link --> <!-- source: internal/component/config/infra/bgp.go -- always-on BGP seams --> <!-- source: feature-gates.txt -- ze_bmp --> <!-- source: internal/component/plugin/all/all_ze_bmp.go -- gated BMP imports -->
