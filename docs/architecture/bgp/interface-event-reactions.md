# BGP Reactions to Interface Address Changes

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support. This supersedes the dampening clause of the 2026-11-22 decision below. | Route suppression based on flap history and vendor parity commands that depend on that suppression | cdabe863df | 2026-12-02 |
| Interface and neighbor change re-advertisement runs the first flip immediately, then coalesces bursts behind a per-peer cooldown with at most one queued trailing re-pass; BGP route flap dampening (RFC 2439) is a separate concept and, if ever implemented, must be an option off by default ("flap dampening should be an option and off by default as since the RFC it was found to not help. 1A is fine.") | Adding an unconditional settle delay before the first re-advertisement pass, omitting per-peer burst coalescing on active-pass flaps, or enabling RFC 2439 route flap dampening by default | bf104f2713 | 2026-11-22 |
| The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed: every route of that family is sent again, a native IPv4 or otherwise unchanged route included, with its unchanged content, and peers and families that are not candidates send nothing. It follows the standing decision to match BIRD and FRR, FRR deciding where they differ, and FRR re-announces a whole family at a time. Thomas approved the rewording of the acceptance criterion that said an unchanged native IPv4 route sends nothing (answered "a", voice-transcribed) | A per-route re-advertisement rail inside a candidate family, a bracket that holds only part of a family's output, or re-sending a family that is not a candidate | 1aa3014b9a | 2026-11-30 |
| A peer's link scope is published by the watch fan-out, the configuration reload and the establishment, each from the address and neighbor tables read through one ordered reader (`readLinkTables`) and inside the peer's publication section (`scopePublishMu`), which keeps the newer read; the fan-out also stores the scope of a peer with no session while its forwarding facts stay nil. Thomas chose this over taking `refreshPeerLinkScopesMu` in the reload and the establishment (answered "a", voice-transcribed) | Storing a scope read before a change after the scope read after it, ordering the reload or the establishment by the fan-out's mutex, or leaving a peer with no session without its scope | 1aa3014b9a | 2026-11-30 |
| A commit that removes an address BGP uses is refused. When the address goes away in another way, Ze handles it, on every backend. In Thomas's words (voice-transcribed): "we should not allow a configuration settings where there is BGP set up and the underlying IP is being removed. But yes, if it happen we should manage it" | Accepting a commit that takes the local address from under a configured BGP session, or a session that ignores the loss of its local address at run time | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |
| The loss of its local address does not stop an established session. When the session leaves Established while the address is gone, the peer is dormant and Ze does not try to establish it. Each time an interface is added or moved, Ze checks the dormant peers and brings back each one whose address is there again. In Thomas's words (voice-transcribed): "we should not re-establish BGP if he lose its established state, if the IP is removed", "we should check the BGP peers to see if some of them should be moved back from dormant state to a normal state". This says what "Ze handles it" means in the row above | Stopping an established session only because its local address went away, trying again and again to establish a session from an address the router does not hold, or a dormant peer that needs an operator to come back | plan/records/ruling-vpp-control-and-recovery.md | 2026-12-24 |

BGP assumed a configured IP always existed. Listeners were created at startup
and never adjusted. The reactor now watches the kernel interface address table
and reacts: it starts a listener when a passive peer's local address appears,
stops every listener on an address that goes away, and re-settles RFC 2545 Section 3's common-subnet
condition for every live peer. It also watches the kernel neighbor table, which
names the link-local address of another router on a shared subnet.

<!-- source: internal/component/bgp/reactor/reactor_address_watch.go -- startAddressWatch, addressWatchWorker, addressSync.apply -->
<!-- source: internal/component/bgp/reactor/reactor_iface.go -- handleAddressAdded, handleAddressRemoved, refreshPeerLinkScopes -->

## BGP route-flap dampening

After a single withdrawal, BGP speakers may try several alternative paths to
the same prefix. A router several AS hops away can see those updates as
multiple flaps and suppress the recovered route. Mao et al. showed that the
RIPE parameters used at the time could suppress a route withdrawn and
reannounced once for up to an hour. The RIPE Routing Working Group subsequently
recommended against deployment in ISP networks with the implementations of
the time. Operators discussed the effect at RIPE 43, APNIC 20 and AfNOG 2003.
[SIGCOMM 2002 paper](https://conferences.sigcomm.org/sigcomm/2002/papers/routedampening.html),
[RIPE-378 §§2.1 and 4](https://ftp.ripe.net/ripe/docs/ripe-378.pdf),
[RIPE 43 slides](https://ripe43.ripe.net/presentations/ripe43-routing-flap.pdf),
[APNIC 20 slides](https://conference.apnic.net/20/docs/sigs/routing/routing-pres-smith-flap-damping.pdf),
[AfNOG 2003 workshop](https://bgp4all.com/pfs/_media/conferences/afnog2003-bgp-troubleshooting.pdf#page=122).

Later RIPE and IETF guidance recommends higher suppression thresholds to
reduce the risk to normally converging routes. RFC 7454 §7 recommends using
the adjusted thresholds, while the UK NCSC BGP technical paper still recommends
against enabling route-flap dampening. Ze's product decision is to leave
route-flap dampening unsupported. Local Markdown copies of both references sit
in `standards/reference/ripe/ripe-378.md` and
`standards/reference/ncsc/border-gateway-protocol-technical-paper.md`.
[RIPE-580](https://ftp.ripe.net/ripe/docs/ripe-580.pdf),
[RFC 7196 §§1 and 6](https://www.rfc-editor.org/rfc/rfc7196.html#section-6),
[RFC 7454 §7](https://www.rfc-editor.org/rfc/rfc7454.html#section-7).

## The decisions

**Watch the kernel address table, not the interface bus topics.** The
`interface/addr-added` and `interface/addr-removed` topics come from the
interface monitor, which runs only when the interface component is loaded: by
an `interface` block, or as a dependency of another plugin. On Linux the BGP
RIB pulls the connected routes plugin, which pulls the interface component, so
a config that loads the BGP RIB has a monitor there. A BGP config that loads
neither has none, on any system, so BGP once heard no address change at
all. The kernel interface backend package registers an address watcher in
`internal/core/network` (`network.RegisterAddressWatcher`) whichever backend
is active, because the kernel table is what BGP binds to and what
`network.InterfacePrefixes` reads. The reactor opens the watch when it starts,
before its listeners, and reads the table once to record it. On a platform
with no kernel backend the watch cannot start: the reactor logs a warning
naming the cause and tries again after a delay that doubles from one second to
one minute, as it does when a running watch ends.

<!-- source: internal/core/network/addresses.go -- RegisterAddressWatcher, WatchAddresses -->
<!-- source: internal/plugins/iface/netlink/address_watch_linux.go -- watchKernelAddresses -->
<!-- source: internal/component/bgp/reactor/reactor_table_watch.go -- superviseTableWatch -->

**`bgp-rib` is told every address, because the check at the session does not read
MP_REACH_NLRI.** The reactor sends `bgp:local-addresses` (`announceLocalAddresses`)
with all interface addresses of each network instance that runs BGP. `bgp-rib` has no
watch of its own, and hears the event inside the daemon and in a process of its own
alike. It elects no route whose next hop is one of these addresses (RFC 4271
Section 5.1.3), in any address family.

| The event is sent | So that |
|-------------------|---------|
| At each start of BGP, before the first peer starts | No route is judged before the addresses are known |
| When an address arrives or leaves, but not for a second interface with an address that Ze already has, as each subscriber session brings | An address that arrives excludes the stored routes that name it, and one that leaves gives them back |
| At the end of each accepted reload | A network instance that the reload added has its addresses |
| When a plugin process was replaced, before it is told of the sessions | A new `bgp-rib` knows what the old one knew |

Each row holds every address of its instance. A table that cannot be read repeats what
was last said, and the operator is told. An instance with no row keeps its last
addresses in `bgp-rib`: the address watch can fire while a reload has a VRF removed,
and a refused reload puts that VRF back and sends no event.

When an address arrives, the reactor opens its listeners first and sends the event last,
so a slow `bgp-rib` delays no listener. `bgp-rib` then elects the stored routes again on
the worker that a routing change wakes. A forked `bgp-rib` does so at its next poll of
the engine, within about a second. A route that comes after the event is judged with the
new addresses at once. Until the first event, `bgp-rib` knows the local addresses of its
sessions alone.

Some addresses are not in the event, or count where an operator may not expect it:

| Address | What `bgp-rib` does |
|---------|---------------------|
| Link-local | Counts only as the local address of a session, because another router can hold the same one on another link |
| On an interface that is down | Counts as long as the kernel lists it |
| Shared with another router: an anycast loopback, or a VRRP address on the router that is active | Counts, so these routers do not use routes of each other that name it |

The event does not hold the address of a VPP interface that has no Linux side, so a
route that names such an address is refused only when a session uses it.

A route that came from another network instance, by a route target or an import rule,
was elected there with the addresses of that instance. The instance that receives it
does not compare the next hop with its own addresses, those of its sessions included: a
customer can use the address of a remote PE inside a VRF.
<!-- source: internal/component/bgp/reactor/local_addresses.go -- announceLocalAddresses, announceChangedAddresses, routerAddresses -->
<!-- source: internal/component/bgp/plugins/rib/rib_self_nexthop.go -- handleLocalAddresses, setRouterAddresses, isSelfNextHop -->
<!-- source: internal/component/bgp/plugins/rib/rib_leak.go -- gatherLeakedCandidatesLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_import.go -- gatherVPNImportedCandidatesLocked -->
<!-- test: internal/component/bgp/plugins/rib/router_address_nexthop_test.go TestRFC4271RouterAddressNextHopIsNotElected, TestRFC4271RouterAddressChangeElectsAgain, TestRouterAddressesOutliveAnEventWithoutTheirInstance, TestRouteOfAnotherInstanceMayNameASessionAddress -->
<!-- test: internal/component/bgp/reactor/local_addresses_test.go TestReactorAnnouncesLocalAddresses, TestReactorSendsTheSameAddressesOnce, TestAddressListenerOpensBeforeTheAnnouncement -->

**A signal names no address, so each one re-reads the table and compares it
with the one last applied.** An address in the new read and not the old is an
addition, one in the old and not the new a removal. A change of prefix length
alone re-settles the common-subnet condition without touching a listener.

**One shared watch serves every configured network instance.** The single
multi-VRF `Reactor` runs one kernel address watch and one IPv6 neighbor watch
across the default instance and every configured named network instance.
`network.InterfacePrefixes` reads the default instance (leaving out interfaces
enslaved to a Ze-owned VRF device carrying `vrfnet.OwnedAliasPrefix` and the
VRF devices themselves), while `network.InterfacePrefixesInInstance` reads the
prefixes of a named instance. On each signal, `addressSync.apply` re-reads the
active instances, applies per-instance additions and removals independently,
refreshes every peer's link scope from its own instance's prefixes
(`readLinkTablesForInstance`), and wakes dormant peers across all instances. It
asks for the links only when the router has or had an instance, or when nobody
watches the links and the kernel holds the l3mdev rule, which comes with the
first VRF device
([how it knows](../iface/management.md#a-host-address-is-an-address-of-the-default-network-instance)):
with no instance, a table of links that changes under every read cannot fail
this one. An interface that joins or leaves an instance with its IPv4 address
sends no address message, so the watch also reads the link messages: it signals
when a device has another master, and when a VRF device gains or loses Ze's
mark. The first message of each link signals too, because the watch does not
know what the link was before. On a router with no instance no link message
signals, so a subscriber session that comes or goes costs no read. The watch
looks for an instance when it starts, and a message about a VRF device with
Ze's mark tells it of a later one. If that first look fails, the watch signals
on link messages as if there were an instance.
<!-- source: internal/plugins/iface/netlink/address_watch_linux.go -- moved, lookForInstances -->
<!-- source: internal/core/vrfnet/inuse.go -- MarkInUse, InUse -->
<!-- test: internal/plugins/iface/netlink/address_watch_master_linux_test.go TestAddressWatchSignalsNewMaster -->
<!-- source: internal/core/network/connected_linux.go -- InterfaceAddrs -->
<!-- source: internal/core/network/connected.go -- InterfacePrefixesInInstance -->
<!-- source: internal/component/bgp/reactor/reactor_address_watch.go -- readAddressTableInInstance, addressSync.apply -->
<!-- source: internal/component/bgp/reactor/reactor_iface.go -- readLinkTablesForInstance, refreshPeerLinkScopes -->
<!-- test: internal/component/bgp/reactor/vrf_reactor_test.go TestReactorReadsAddressesOfItsInstance -->
<!-- source: internal/core/vrfnet/links_linux.go -- InstanceLinks -->
<!-- test: internal/core/network/instance_linux_test.go TestConnectedPrefixesLeaveOutMembers -->

**An address the kernel cannot bind yet is tried again.** An IPv6 address in
duplicate address detection is already in the table, and binding it fails with
`EADDRNOTAVAIL` until DAD clears its tentative flag. The kernel reports that
clearing as an address update, so the reactor leaves the address unrecorded
and binds it on the next read. Any other refusal is not tried again: the
reactor logs it at Error under `doctor-bgp-listen`, naming the address, port
and owner with the kernel's cause and its fix (`CAP_NET_BIND_SERVICE` and its
remedy for a port below the unprivileged port start), as every listen route
reports it (`docs/architecture/behavior/peer-lifecycle.md`, "What a refused
listener tells the operator").

<!-- source: internal/component/bgp/reactor/reactor_iface.go -- handleAddressAdded -->
<!-- source: internal/component/bgp/reactor/listen_refusal.go -- logListenRefusal -->

**A listener waits for an address that is on its way, and for no other.** The
start and a reload refuse a listener that the kernel does not bind. They make one
exception, when the kernel answers `EADDRNOTAVAIL`, which says that no device
holds the address. `startListenerForAddressPort` decides it, for every route:

| The address | The listener |
|-------------|--------------|
| The interfaces still owe it | Waits |
| An interface holds it, and IPv6 duplicate address detection still runs on it | Waits |
| Neither, when a second bind fails too | Refused: the configuration has a mistake |

The second bind is there because the address can arrive between the first bind and
the two questions. A detection that failed is over, so it is a refusal.

The interface component answers the first question through
`network.RegisterAddressOwed`, so the reactor imports no interface code. An address
is owed from the start of its commit until the interface apply has ended well,
scoped to the network instance of that interface (`network.AddressOwedInInstance`),
and IPv6 duplicate address detection is checked in the listener's own instance as
well (`network.AddressInDetectionInInstance`). An apply that waits for VPP, that
failed after VPP connected, or that a VPP restart made necessary owes its
addresses until it succeeds. The kernel backend owes nothing. An interface of a
named network instance owes its addresses strictly to listeners of that instance
(and never to the default instance or another VRF). A build with no interface
component owes nothing, so its listeners are refused. The answer waits for no
apply, because the reactor asks under its own lock.

BGP starts after the interface component handled its configuration
(`StartAfter` in the BGP registration), so what the interfaces owe is known when
the first listener opens. With VPP still starting, that apply is owed.

A listener that waits is in `Reactor.bindFailures`, as a refused one is, and
`doctor-bgp-listener-down` reports it until it opens. The address watch opens it.
An address in duplicate address detection was in the table from the first read, so
the watch counts it as one it has acted on. Only the watch worker edits that set
(`addressSync.applied`), and it has no lock. The start and a reload therefore wake
the worker (`Reactor.addressAwaited`). It reads which listeners wait, reads the
table, takes their addresses out of the set and tries them again. In that order, a
detection that ends in between is not missed, although the kernel signals nothing
later. A listener whose detection failed stays closed and stays reported.

The interface component withdraws the addresses of an interface that will not bring
them to Ze's Linux (`owedAddresses.withdraw`): it got no Linux side, or one outside
Ze's own namespace. A commit that adds a neighbor on such an address is refused. The
start is not: the interface component goes on owing the address until every plugin is
ready (`owedAddresses.startEnded`), so BGP runs with its other neighbors, and doctor
reports the listener beside the reason the interface has no Linux side. See "The Linux side of a data-plane interface" in
`docs/architecture/iface/management.md`.

<!-- source: internal/component/bgp/reactor/listen_wait.go -- listenerWaitForInInstance, awaitAddressInInstanceLocked, waitGoesOnInInstanceLocked, awaitedAddresses -->
<!-- source: internal/component/bgp/reactor/reactor.go -- startListenerForAddressPort -->
<!-- source: internal/component/bgp/reactor/reactor_address_watch.go -- addressSync.apply, addressSync.record -->
<!-- source: internal/component/bgp/reactor/reactor_table_watch.go -- follow -->
<!-- source: internal/component/bgp/plugin/register.go -- StartAfter -->
<!-- source: internal/core/network/address_owed.go -- RegisterAddressOwed, AddressOwed -->
<!-- source: internal/core/network/address_detection_linux.go -- AddressInDetection -->
<!-- source: internal/component/iface/address_owed.go -- owedAddresses, owedBy -->
<!-- test: internal/component/bgp/reactor/reactor_listener_owed_test.go TestListenerWaitsForOwedAddress, TestListenerRefusesUnownedAddress, TestListenerOpensAfterDuplicateAddressDetection, TestWaitingListenerNeedsNoLaterSignal, TestFailedDetectionStaysReported, TestWaitingListenerIsNotReady -->
<!-- test: internal/component/iface/address_owed_test.go TestOwedAddressesFollowTheApply, TestAddressIsOwedWhileItsApplyRuns, TestAddressIsOwedFromTheStartOfItsCommit, TestOwedAddressesOfAConfig, TestStartWithholdsWhatACommitWithdraws -->
<!-- test: internal/core/network/addresses_test.go TestOwedAddressRegistry -->

**Each read wakes the peers that have no Established session.** It does so last
(`wakeAddressWaits`), when the listeners of the new addresses are open. A peer that
waits for its local address then asks the kernel and starts, and an idle peer whose
address went away stops dialing or listening and waits
([the wait](../behavior/peer-lifecycle.md#the-wait-for-the-local-address)). An
Established session is not woken: losing the address does not stop it. A read that
fails wakes nobody, and a waiting peer still asks every 10 seconds.

<!-- source: internal/component/bgp/reactor/reactor_address_watch.go -- wakeAddressWaits, addressSync.apply -->
<!-- test: internal/component/bgp/reactor/peer_address_lost_test.go TestAddressWatchWakesIdlePeers -->

**Listener map keys come from `net.JoinHostPort(addr, port)`, never from string
concatenation.** Concatenation produces `::1:179` for IPv6 instead of
`[::1]:179`, and every lookup then misses. An earlier hand-written helper had
exactly that defect.

The stored key keeps the spelling used to bind the socket. A later address event
or configuration may use the same interface's name or numeric index instead.
`sameTransportAddress` compares those aliases using Go's name-first physical
interface namespace. `listenerForAddressPort` returns the existing listener and
its original key, so adding an alias reuses the socket and removing its last
claimant closes that entry. A different interface or listen port stays distinct.
An unresolved alias never removes a listener on an assumed interface.
The declaration list retains distinct zone spellings, including future numeric
device names. Only the runtime lookup against an actual bound listener merges
physical aliases; building the declarations never drops a prospective socket.
<!-- source: internal/component/bgp/reactor/transport_scope.go -- sameTransportAddress, listenerForAddressPort -->
<!-- source: internal/component/bgp/reactor/reactor.go -- listenerSpecs, startListenerForAddressPort -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- addPeerLocked, doRemovePeer -->

The original declaration and the observed TCP endpoint identify one stored
socket. Generic TCP can bind an IPv4 wildcard as an IPv6 wildcard; a later
declaration matching that observed endpoint reuses the same listener. Each
configured peer or group counts once across those verified identities. Shared
listeners attribute by remote address, and static context accepts another
declaration only when it identifies that same stored socket on the receiving
port. Wildcards are not treated as interchangeable without that binding.
The stored declaration is compared with canonical IPv4 identity, so a group
reload can change its mapped spelling without losing ownership of a retained
socket. Its original map key and configured group spelling remain unchanged.
The original declaration participates when choosing a socket for a live peer
addition and when selecting an entry for final removal, before claims are
counted. A canonical replacement therefore reuses and releases the original
mapped-key entry even when its observed wildcard has another address family.

If neither the stored declaration nor the observed endpoint establishes a
match without an interface lookup, an unreadable interface table leaves
ownership unknown. Removal retains that socket and incoming connections use remote-address
attribution. Removal checks the exact configured key and other bindings whose
stored or observed zone-free address matches the removed peer on its listen
port. Only a known empty claimant
set closes the original entry, even when the last peer's spelling cannot resolve
to its key. Other ports and the global listener remain unchanged. A simulation
without a TCP endpoint uses its exact configured key alone.
<!-- source: internal/component/bgp/reactor/transport_scope.go -- newListenerBinding, listenerBindingForAddressPortInInstance, withStoredDeclaration -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- listenerClaimants, listenerPeerKey -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- handleConnectionWithContext, listenerClaimantsForBindingInInstance -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- doRemovePeer -->

**Addresses are normalized with `addr.Unmap()` before comparison.** An IPv4
address can be read as `::ffff:10.0.0.1`. Without `Unmap`, the match against a
peer `LocalAddress` of `10.0.0.1` fails in silence.
<!-- source: internal/component/bgp/reactor/transport_scope.go -- sameTransportAddressUsing -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- doRemovePeer -->

**Subnet membership compares addresses without transport zones.**
`network.SharesSubnet` and the peer address captured by `newLinkScopeWith`
use `addr.Unmap().WithZone("")` for prefix comparisons. A scoped peer such as
`fe80::2%if0` therefore belongs to a connected `fe80::/64`; its zone does not
make `netip.Prefix.Contains` reject the address. The peer's settings, session
settings and TCP endpoint retain their zone. Address removal and restoration
replace only the comparison snapshot, so a missing prefix still denies
membership and separate connected prefixes do not prove a joint subnet.

<!-- source: internal/core/network/connected.go -- SharesSubnet -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- newLinkScopeWith, sharesNextHopSubnet -->
<!-- test: internal/core/network/connected_scoped_test.go TestSharesSubnetScopedAddress -->
<!-- test: internal/component/bgp/reactor/link_scope_scoped_test.go TestLinkScopeScopedPeerMembership, TestLinkScopeScopedPeerRefresh -->

`scoped-peer-prefix-refresh.ci` removes and restores `fe80::100/64` while the
receiver keeps its original TCP connection and `bgp-rs` retains accepted source
inputs through its optional `bgp-adj-rib-in` dependency. Removing the prefix
withdraws previously exported `2001:db8:5731::/48` via IPv6 `MP_UNREACH_NLRI`
and re-announces candidate-family `2001:db8:5741::/48` unchanged without
`source1` resending, while `2001:db8:5732::/48` from `source2` stays withheld
(neither announced nor withdrawn) during prefix loss. Restoring `fe80::100/64`
re-announces retained `2001:db8:5731::/48` and previously withheld
`2001:db8:5732::/48` with `fe80::9` and their original AS paths alongside
candidate-family `2001:db8:5741::/48` and `2001:db8:5742::/48`, without either
source resending. Phase 3 then proves fresh `2001:db8:5733::/48` and
`2001:db8:5743::/48` on the same TCP connection.
<!-- source: internal/test/fixture/plugin_fixture_scoped_peer_prefix_process_linux.go -- scopedPrefixRun -->
<!-- test: test/plugin/scoped-peer-prefix-refresh.ci -->

**An added address opens what the start opens, by the same rule.**
`listenerSpecs` names the (address, port) pairs the configuration accepts
connections on: the local address of each passive peer and dynamic group, at
the port `peerListenPort` answers for it. The start and an added address both
read it. A peer with its own `connection > local > port` gets its listener on
that port, and a peer that only dials out (`connection active`) gets no
listener at all. Before this rule was shared, the handler used the daemon's
port and ignored the connection mode, so an own-port peer's listener opened on
the wrong port.

**A removed address stops every listener on it, at any port.** Nothing can
accept on an address the host no longer holds, so the stop does not ask the
configuration which ports it wants. That also closes a listener a reload left
with no claimant: `installDynamicGroupsLocked` leaves a removed group's socket
open, because it may be shared with a peer and closing it is the peer-removal
path's decision. A session already running on that address is
not torn down by this path.

<!-- source: internal/component/bgp/reactor/reactor.go -- listenerSpecs, startMultiListeners -->
<!-- source: internal/component/bgp/reactor/reactor_iface.go -- listenPortsAt, addressBound, handleAddressAdded, handleAddressRemoved -->

**Address changes refresh the received NEXT_HOP view as well as export link
scope.** One interface read supplies unmasked local addresses for RFC 4271
Section 6.3 own-address checks and masked prefixes for the existing RFC 2545
common-subnet checks. A peer's link scope has three publishers — the watch
fan-out (`refreshPeerLinkScopes`), configuration reload
(`refreshForwardFactsIfLive`), and session establishment
(`refreshForwardFacts`). All three read the two kernel tables through one
ordered reader (`readLinkTables`), under a leaf mutex that numbers each read
monotonically, and publish inside the peer's publication section
(`Peer.scopePublishMu`), which keeps the newer read so an older read never
replaces a newer one (a reload with older tables still rebuilds forwarding
facts from its new settings on top of the newer tables). Each live session
receives an immutable replacement snapshot; the watch fan-out also stores the
scope of a peer that has no session while its forwarding facts stay nil, so an
establishment whose read preceded a change finds the newer scope under
`scopePublishMu`. If the interface read fails, legacy IPv4 announcements are
withheld until a later successful refresh, rather than validated against stale
addresses.

<!-- source: internal/core/network/connected.go -- InterfacePrefixes -->
<!-- source: internal/component/bgp/reactor/reactor_iface.go -- readLinkTables, refreshPeerLinkScopes -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- refreshForwardFacts, refreshForwardFactsIfLive, refreshForwardFactsIfLiveSeq -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- linkScope, storeLinkScopeLocked -->
<!-- source: internal/component/bgp/reactor/session_next_hop.go -- receiveNextHopScope -->

**A session also records whether its peer is behind a gateway.** A connected
subnet that holds the peer shows it to be one hop away. For a peer in no subnet,
the session asks the kernel for the route to it (`network.ReadAttachment`), which
the kernel interface backend registers beside the address watcher and which needs
no `interface` block. The peer of a point-to-point link with /32 addresses has a
route with no gateway. A route through a Link-Local gateway is answered with that
address and its device, because the gateway can be the peer itself. The session
keeps the answer beside the neighbor table, and the two decide whether a route with
a Link-Local next hop alone is usable (`docs/architecture/route-selection.md`,
"Received Link-Local next hop"). A lookup that fails leaves the last answer in
place, and so does an unreadable interface or neighbor table.

The watch fan-out makes no route lookup, because it serves every peer under one
mutex. It wakes the peer's readvertise worker in two cases: the address table
changed and does not settle the distance, or routes of the peer are refused. The
second case covers a neighbor event too. Each refusal also wakes the worker, and so
does a failed lookup, the one a connecting session makes included. The worker looks
the route up, then asks the peer with ROUTE-REFRESH for the families whose refused
next hops are usable now. When the new route refuses more than the last one, it also
asks for the families in which the session kept a route with a Link-Local next hop
alone, or, when nothing judged the sender before, for every family that can carry an
IPv6 next hop. It does this at most once per cooldown (1 s). That cooldown is
separate from the one of the re-advertisement passes, so neither kind of work waits
for the other's cooldown. One goroutine does both, so each waits for the other's
run: a pass can take 30 s. The same goroutine gives back the routes that a refused
one had displaced (`docs/architecture/bgp/structural-forwarding.md`), with no
cooldown, and that work waits for a running pass too.

A session reads the interface and neighbor tables once while it connects, after it
published its connection. An address event before that finds no connection to
refresh. The winner of a connection collision reads the tables once more when the
peer adopts it, because until then address events refreshed the session it
replaces. These reads carry the number `readLinkTables` gives each read, and the
session keeps the view of the later one (`Session.takeLinkTablesLocked`), so a
fan-out that read earlier cannot replace it. When the read of a connecting or
adopted session fails, Ze closes the connection and the peer retries. The
connecting session would have no view and would withdraw every IPv4 route, and the
adopted one could keep a view of before an address change, in both cases until an
address changes.

<!-- source: internal/core/network/attachment.go -- ReadAttachment, RegisterAttachmentReader -->
<!-- source: internal/plugins/iface/netlink/attachment_linux.go -- readKernelAttachment, askAttachment, routeAttachment -->
<!-- source: internal/component/bgp/reactor/session_next_hop.go -- readSenderDistance, linkLocalUsable, takeLinkTablesLocked, refreshNextHopScope, rereadNextHopScope -->
<!-- source: internal/core/network/neighbors.go -- NeighborLinkLocals.Binds -->
<!-- source: internal/component/bgp/reactor/reactor_readvertise.go -- senderRecheck, recheckSender, sendOwedRouteRefresh -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- adoptIncoming -->
<!-- test: internal/component/bgp/reactor/draft_ietf_idr_linklocal_capability_receive_offlink_test.go TestRefusedOffLinkRoutesAreAskedForAgain, TestWatchEventsLookUpTheRouteOnlyWhenOwed, TestSessionRereadsTheInterfaceTableOnceConnected, TestUnreadableInterfaceTableEndsTheConnection, TestAdoptedCandidateRereadsTheInterfaceTable, TestOlderTableReadDoesNotReplaceANewerOne, TestFailedLookupIsRepeatedWithNoEvent, TestStricterRouteJudgesAcceptedRoutesAgain, TestChangedGatewayAsksForKeptLinkLocalRoutesAlone -->
<!-- test: internal/plugins/iface/netlink/attachment_linux_test.go TestRouteAttachment, TestAttachmentOfAnUndescribedPath, TestAttachmentOptions -->

**The reactor watches the kernel neighbor table too, for the same reason and
by the same route.** RFC 2545 Section 3 asks for the link-local address of the
next hop after its global, and for a next hop that is another router on the
subnet shared with the peer only the neighbor table names that address. A
neighbor change is no bus topic, because the interface monitor that would
publish one runs only with an `interface` block. The interface component
registers the table in `internal/core/network` as a reader and a watcher
(`network.RegisterNeighborTable`), so the reactor imports no interface code.
`startNeighborWatch` starts one worker when the reactor starts, after the
address watch, and `superviseTableWatch` keeps the watch open with the retry
delays the address watch has.

<!-- source: internal/component/bgp/reactor/reactor_iface.go -- startNeighborWatch, neighborWatchWorker -->
<!-- source: internal/core/network/neighbors.go -- RegisterNeighborTable, WatchNeighbors -->
<!-- source: internal/component/bgp/reactor/reactor_table_watch.go -- superviseTableWatch -->

**A neighbor signal re-reads the whole table, once for every peer.** A
router's link-local is derived from two entries, its global and the
link-local with the same link-layer address on the same device, so a signal
names no entry the reactor could apply alone. `refreshPeerLinkScopes` reads
both tables once for the fan-out through `readLinkTables` and gives each peer
its scope — peers without a session included, while their forwarding facts stay
nil — and gives each live session an immutable replacement snapshot. A peer
whose connected prefixes and neighbor view are unchanged keeps the snapshot it
has while recording the newer read sequence under `Peer.scopePublishMu`
(`advanceScopeTableSeq`). The address watch calls the same function, and
`refreshPeerLinkScopesMu` still serializes the two watches, while
`Peer.scopePublishMu` orders every publication of one peer across the watch
fan-out, configuration reload, and session establishment alike. The table is
never read per UPDATE.

Before a dynamic peer starts, a group correction can replace its entire
settings record while the watch publishes its scope. Inside
`Peer.scopePublishMu`, `storeLinkScopeLocked` takes the peer's read lock
only to copy the address. It releases that lock before scanning prefixes.
Callers must release the settings lock before entering the publication
section so that both paths take the locks in the same order.

<!-- source: internal/component/bgp/reactor/reactor_iface.go -- readLinkTables, refreshPeerLinkScopes, refreshPeerLinkScopesMu -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- refreshForwardFactsIfLiveSeq, advanceScopeTableSeq -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- linkScope, chooseNewerLinkTablesLocked, storeLinkScopeLocked -->
<!-- source: internal/component/bgp/reactor/link_scope_neighbors.go -- readNeighborView, neighborView.equal -->

**Every neighbor snapshot carries the state of the watch it was read under.**
The worker publishes each state it reaches: running, or stopped with the
error. A change of state is logged, as a warning with the fix when the watch
stopped, and refreshes every live peer so that no snapshot goes on claiming a
watch that ended. A next hop sent without its router's link-local then says
which case it is: the watched table names no usable entry for that router, or
the table is not watched and the answer may be out of date. An unreadable
table warns once per peer.

<!-- source: internal/component/bgp/reactor/reactor_iface.go -- noteNeighborWatch, neighborWatchState -->
<!-- source: internal/component/bgp/reactor/link_scope_neighbors.go -- warnThirdPartyLinkLocalUnknown, warnThirdPartyLinkLocalUnwatched, warnNeighborTableUnread -->

**An effective address or neighbor change re-advertises affected families in
place, coalesced per peer.** Inside `refreshForwardFactsIfLiveSeq` (reached by
both the watch fan-out and configuration reload), after storing the new
`linkScope` and `peerForwardFacts`, the reactor compares the previous and new
effective RFC 2545 / RFC 4659 / third-party Link-Local answer
(`effectiveLinkScopeChanged`): `peerOnLink`, own next-hop-self Link-Local form
(`selfMode`, `nhMode`, `nhGlobalLL`, `nhVPNLinkLocal`, `nhVPNPair`), and the
subnet/Link-Local answer for every tracked third-party global next hop used on
that session. Table reorders, unrelated neighbor entries, and watch-status-only
changes trigger nothing. When the effective answer changed, the publication
step increments `Peer.scopeGeneration` and signals the peer's coalescing
readvertise worker (`scheduleReadvertise`), which runs the first flip for an
idle peer immediately (0 ms settle delay) and coalesces bursts behind a 1 s
per-peer cooldown with at most one queued trailing re-pass (1A coalescing,
never RFC 2439 dampening), without resetting the session. To catch a reachable
body built before a publication and written after it, every builder loads
`Peer.scopeGeneration` before reading the scope or next-hop facts and stamps
its write (`fwdItem.scopeGeneration`, `Session.sentScopeGeneration`,
`Session.gateScopeGeneration`); under `Session.writeMu`,
`Session.noteLinkScopeWrite` signals one more pass across all IPv6-capable
candidate families whenever a reachable body carries a nonzero stamp older than
the peer's current `scopeGeneration` (withdrawals, unstamped zero writes, and
current stamps signal nothing).

<!-- source: internal/component/bgp/reactor/reactor_iface.go -- neighborWatchWorker, refreshPeerLinkScopes -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- refreshForwardFactsIfLiveSeq, effectiveLinkScopeChanged, scheduleReadvertise -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- Session.noteLinkScopeWrite -->

**A client of `bgp-rs` or `bgp-rr` also gets the new next hop on retained
routes.** For such a client the pass reads the receive store page by page and
sends every route of the family again, also one the client already holds. The
store can offer routes of a source whose session ended, so each page is relayed
by the state of each route's source:

| Source of the route | What the pass does |
|---------------------|--------------------|
| Session up | Sends the route |
| Session ended, retained by the replaying process (graceful restart, long-lived graceful restart) | Sends the route under that process's lease, or leaves it to an election, by the rule of a policy reload ([Routes of an ended source](../core-design.md#18a-bgp-peer-reload-swap-or-restart)) |
| Session ended, no retained lease of that process | Leaves the route out and goes on to the next one and to later pages. When a second process replays to the client, the route is offered to it too, because it may retain the source |
| Session ended while the pass waited for its last received routes | Leaves the routes out of this pass |

A retained route passes the client's export chain as a route rebuilt from
storage, under the identity of the ended session. So `llgr-egress` still
withholds a long-lived stale route from a client without LLGR. If a source ends
while its routes are relayed, the pass asks for the state again and goes on, and
the client can then get a live route twice with the same content.

The export policy reload relays its pages through the same walk
([core design](../core-design.md)). It leaves out what the client already holds,
which this pass never does.

<!-- source: internal/component/bgp/reactor/reactor_readvertise.go -- runExplicitReadvertisePass, waitReadvertiseReceiveBarrier -->
<!-- source: internal/component/bgp/reactor/policy_reload_relay.go -- policyReloadWalk, relayRetainedRun -->
<!-- source: internal/component/bgp/reactor/session_ownership_received.go -- fwdRelayReadvertise -->
<!-- test: internal/component/bgp/reactor/reactor_readvertise_ended_source_test.go TestReadvertiseRelaysEndedSourceUnderLease, TestReadvertiseWithholdsRetainedStaleRoute, TestReadvertiseRestoresRetainedRouteWithoutElection -->
<!-- test: internal/component/bgp/reactor/policy_reload_election_test.go TestReadvertiseSendsRetainedRouteThroughElection -->

Two Linux daemon tests prove live netlink condition-flip re-advertisement on a
single surviving TCP connection without source resend.
`rfc2545-condition-flip-readvertise.ci` removes and restores the shared
`2001:db8:5750::100/64` prefix on an ordinary `bgp-rib` eBGP session and verifies
that `2001:db8:5750::/48` flips in place from a 32-octet global+link-local next
hop to a 16-octet global-only next hop and back.
`rfc2545-condition-flip-forked-adj-rib-in.ci` runs `bgp-adj-rib-in` as a
separate process (`process separate`) behind an explicit-role `bgp-rs` across
the same netlink flip, proving family-scoped `ipv6/unicast` tuple replay with
non-candidate IPv4 unicast (`198.51.100.0/24`) excluded, preserved nonzero
receive `msg-id` with absent aggregate `ingested-msg-id`, and a post-flip live
withdrawal that clears the forked store without resurrection.

<!-- source: internal/test/fixture/plugin_fixture_rfc2545_condition_flip_linux.go -- rfc2545FlipRun, rfc2545ConditionFlipStatusDriver -->
<!-- test: test/plugin/rfc2545-condition-flip-readvertise.ci -->
<!-- test: test/plugin/rfc2545-condition-flip-forked-adj-rib-in.ci -->

## A commit that removes an address BGP uses

Everything above reacts to the kernel. A commit is judged before it reaches the kernel.
`verifyLocalAddressKept` is a candidate verifier (`config.RegisterCandidateVerifier`), so
the editor, the web interface, the API and the reload of the daemon all run it. It walks
every BGP block (the default instance and each named network instance) and refuses a
commit when three things hold together for an instance: a BGP value of the new
configuration in that instance names an address, an interface of that instance had that
address before (`networkinstance.AddressesOf(instance)`), and none in that instance has
it after. Moving an address out of an instance counts as removal from that instance. It
lists every such value with its full instance path.
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept, localAddressJudge.refusal -->
<!-- source: internal/component/bgp/config/register_local_address.go -- init -->
<!-- test: internal/component/bgp/config/local_address_removed_test.go TestLocalAddressRemovedRefused, TestLocalAddressRemovedByDisableRefused, TestLocalAddressRemovedAccepted -->

The values are `connection local ip` and `session link-local` of a peer, a group and a peer
of a group, and the `next-hop` of an aggregate. A peer that is administratively disabled
counts, because enabling it needs the address. A deactivated (`inactive:`) one does not.
`auto`, no value, `0.0.0.0` and `::` name no address.
<!-- source: internal/component/bgp/config/register_interface_use.go -- localAddressUses -->
<!-- test: internal/component/bgp/config/local_address_removed_test.go TestLocalAddressUnspecifiedIsNoHolder -->

`networkinstance.AddressesOf` answers which addresses a configuration gives. A feature
states its own by registration, so this check does not know VRRP. `Fate` answers what the
new configuration did with the unit, and the refusal says it.
<!-- source: internal/core/networkinstance/instance_addresses.go -- AddressesOf, InstanceAddresses.Fate -->
<!-- test: internal/component/bgp/config/local_address_removed_test.go TestLocalAddressRemovedWithVRRPGroupRefused -->

The check needs an earlier configuration. One file and the start of the daemon have none,
and a return to an earlier configuration after a confirm window, an abort or a rejected
commit is given none, so that a return is never refused here. `rollback <N>` is a commit
that the operator chose, and is judged as one. When the text of the earlier configuration
cannot be read, `ParsePreviousForValidation` answers the warning that says so. The editor
shows it, and `VerifyPluginConfigContentTransition` logs it.
<!-- source: internal/component/config/plugin_verify.go -- CandidateVerifier, VerifyPluginConfigContentTransition -->
<!-- source: internal/component/config/previous_config.go -- ParsePreviousForValidation -->
<!-- test: internal/component/bgp/config/local_address_removed_test.go TestLocalAddressNoPreviousConfig -->

Known limitation: VRRP registers no operation decomposer. A commit that moves a
`virtual-address` from one group to another passes this check and stops no session, where
the move of an interface address stops and starts it
([config apply ordering](../config/apply-ordering.md#phases-2-and-5-for-bgp)).
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations -->

## Constraints

**The address handlers run on the watch worker and take `r.mu` themselves.**
They are never called with it held. A stopping reactor refuses the listener
(`errReactorStopping`), so a change applied during a stop opens nothing.

**Peers that share a `LocalAddress` and a listen port share one listener.** It
is created once, on the first read that finds the address. A peer on another
port of the same address has a listener of its own.

A commit that moves an address stops the sessions bound to it before the address
leaves its interface, and starts them after it is on the other one, so the
sessions do not survive the move
([phases 2 and 5](../config/apply-ordering.md#phases-2-and-5-for-bgp)).
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations, peerBindingDisturbed -->

BGP sends `bgp/listener-ready` for an address once every listener the address
owes in that instance is up. The payload carries an optional `network-instance`
field (`omitempty`, absent for the default instance) so operation settlement
waiters wake only the matching instance's wait. An address that only peers
dialling out are bound to owes none, so the event goes out as soon as it
appears. An address no peer or group in that instance names gets no event.
<!-- source: internal/component/bgp/reactor/reactor_iface.go -- bgpListenerReadyPayload, handleAddressAddedInInstance -->

## Facts

What FRR does with the route refresh markers of RFC 7313 (BoRR, EoRR), read
at the version the BGP interop lab pins (`FRRImage`,
`internal/le/interoplab/discover.go`). A re-advertisement Ze starts toward an
ordinary destination is bracketed by these markers where Enhanced Route
Refresh was negotiated, so they decide what such a peer keeps. Three rows
among them say how FRR and BIRD answer a ROUTE-REFRESH Ze sends: which routes
they send again, which they withdraw, and when a changed outbound policy of
theirs takes effect.

The rows after those say what the two reference daemons do when an interface
address changes under a live session, and how FRR reads the two forms of an
IPv6 next hop, each read at the version the lab runs: FRR at `FRRImage`, BIRD
at the `BIRD_VERSION` of `test/interop/Dockerfile.bird`. Ze's re-advertisement
on a condition flip is measured against them.

The last rows say what the two daemons do when the local address of a peer is
absent, goes away, moves or comes back. "Direct" and "multihop" are the two
modes of a BIRD peer.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| FRR 10.7.1 processes a BoRR that follows no ROUTE-REFRESH request of its own. The checks before it are that FRR advertised the route refresh capability, that the session is Established, and that the AFI/SAFI was negotiated. A marker for a family that was not negotiated is ignored. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_receive | verified: read the capability, state and family checks and the BoRR branch at tag frr-10.7.1 (f8c0b08dcb) | 2026-11-29 |
| FRR 10.7.1 ignores a BoRR in two cases: the neighbor sent the Graceful Restart capability and FRR has not yet received that neighbor's End-of-RIB for the family, or the peer's refresh stale-path timer is already running. That timer is one per peer, not one per family, so a BoRR for a second family is ignored while the bracket of a first family is open. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_receive | verified: read the two early returns of the BoRR branch; the timer is the `t_refresh_stalepath` member of the peer | 2026-11-29 |
| On an accepted BoRR, FRR 10.7.1 marks every usable path of that peer and family stale and starts the stale-path timer with the instance's stale-path time, 360 seconds by default. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_receive, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_set_stale_route, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h BGP_DEFAULT_STALEPATH_TIME | verified: read the BoRR branch, the marking loop and the default at tag frr-10.7.1 | 2026-11-29 |
| A received UPDATE clears the stale mark of the path it names in FRR 10.7.1, whether its attributes changed or are identical to the ones held. A route sent again with the same content inside the bracket is therefore kept. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_update | verified: read the duplicate branch and the changed-attribute branch, each of which clears the stale flag | 2026-11-29 |
| On an EoRR, FRR 10.7.1 stops the timer and removes the paths of the family that are still stale only when its per-family `nsf` flag is set for that family on the session. FRR sets the flag at establishment when three things hold together: the family was negotiated (`afc_nego`), the neighbor announced the Graceful Restart capability for that family (`PEER_CAP_RESTART_AF_RCV`), and FRR itself sent the Graceful Restart capability in its OPEN (`PEER_CAP_RESTART_ADV`). A neighbor that announces the capability to an FRR that did not send it leaves the flag clear. Without the flag nothing is removed at the EoRR, and nothing is removed when the timer expires either. An EoRR with no timer running is logged as an error and ignored. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_receive, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_refresh_stalepath_timer_expire, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_clear_stale_route, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_open.c bgp_peer_send_gr_capability | verified: read at tag frr-10.7.1 the EoRR branch and the timer callback, both guarded by `peer->nsf[afi][safi]`; the removal loop; the one condition in bgp_fsm.c that sets the flag at establishment, which tests `afc_nego`, `PEER_CAP_RESTART_ADV` and `PEER_CAP_RESTART_AF_RCV` together; and `bgp_peer_send_gr_capability`, the one place that sets `PEER_CAP_RESTART_ADV`, when FRR writes the capability | 2026-11-29 |
| After each BoRR and each EoRR it accepts, FRR 10.7.1 also starts an announcement of its own routes of that family toward the sender, as it does after a plain ROUTE-REFRESH request, with duplicate suppression turned off when the peer is in an update group. The announcement is not immediate: the call records that updates are forced and returns at once while the family's announce timer for that peer is already pending. The timer is 100 ms when the peer is alone in its update subgroup and 500 ms otherwise, so a BoRR and an EoRR that arrive inside one such window produce one re-announcement, not two. FRR answers a BoRR or an EoRR with no marker of its own: it sends a BoRR, and later the EoRR that closes it, only after a plain ROUTE-REFRESH request. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_receive, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_announce_route, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h BGP_ANNOUNCE_ROUTE_SHORT_DELAY_MS, BGP_ANNOUNCE_ROUTE_DELAY_MS | verified: read at tag frr-10.7.1 that the three subtype branches end in one call to `bgp_announce_route`; that the function sets `SUBGRP_STATUS_FORCE_UPDATES` and returns while `paf->t_announce_route` is scheduled, and otherwise starts that timer with the short delay for a subgroup of one peer and the long delay for any other; the two delays, 100 and 500; and that `PEER_STATUS_BORR_SEND` is set only in the request branch | 2026-11-29 |
| FRR 10.7.1 answers a plain ROUTE-REFRESH request from a neighbor that sent the Enhanced Route Refresh capability with a BoRR once it has sent its End-of-RIB for the family (a request received before that is held and answered the same way after it), then re-announces the family with duplicate suppression off. The re-announcement walks the whole table and judges each selected path by the outbound policy as it stands then: a path the policy permits is sent again, and a path it now denies that FRR had advertised to that neighbor (an adj-out entry holding attributes) is queued as an explicit withdrawal. So a route FRR had advertised is never left out of the re-announcement without a withdrawal; the one exception is the default route toward a neighbor configured with `default-originate`, which the walk skips and FRR does not withdraw. The packet loop sends queued withdrawals before updates, and sends the EoRR only once nothing is left to send for the family and no announcement is pending. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_route_refresh_receive, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_process_pending_refresh, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_packet.c bgp_generate_updgrp_packets, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp_adv.c subgroup_announce_table, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c subgroup_process_announce_selected, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp_adv.c bgp_adj_out_unset_subgroup, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp_adv.c bgp_adj_out_set_subgroup | verified: read at tag frr-10.7.1 (f8c0b08dcb) the request branch, which sends `BGP_ROUTE_REFRESH_BORR` and sets `PEER_STATUS_BORR_SEND` under `PEER_CAP_ENHANCED_RR_RCV` once `PEER_STATUS_EOR_SEND` is set and otherwise sets `PEER_STATUS_REFRESH_PENDING`, which `bgp_process_pending_refresh` answers after End-of-RIB; `force_update` set whenever the peer has a subgroup, so `bgp_announce_route` sets `SUBGRP_STATUS_FORCE_UPDATES`; the table walk calling `subgroup_process_announce_selected` for each selected path, and its break on the default prefix under `PEER_FLAG_DEFAULT_ORIGINATE`; the branch where `subgroup_announce_check` refuses the path, which calls `bgp_adj_out_unset_subgroup`, which queues an advertisement on `subgrp->sync->withdraw` when the adj-out entry holds attributes; `bgp_adj_out_set_subgroup`, which suppresses a duplicate only while `SUBGRP_STATUS_FORCE_UPDATES` is clear; and the packet loop, which tries `subgroup_withdraw_packet` before `subgroup_update_packet` and sends `BGP_ROUTE_REFRESH_EORR` when no packet is left, `t_announce_route` is not scheduled and `PEER_STATUS_BORR_SEND` is set | 2026-12-14 |
| `bgp route-map delay-timer` (0 to 600 seconds, 5 by default) sets how long FRR 10.7.1 waits, after a route-map is created, changed or deleted, before it re-announces toward the neighbors whose policy uses it; a further change restarts the wait. While the timer runs, the subgroups whose policy uses the route-map are marked as needing a refresh; when it fires, each subgroup whose policy changed re-announces its table with duplicate suppression off, withdrawing what the policy now denies (the row above). At 0 a change updates only the configuration and starts no re-announcement (the command's help: "0 disables the timer, no route updates happen when route-maps change"), so a changed outbound route-map first reaches a neighbor at the next announcement of the family, such as the one a ROUTE-REFRESH request from that neighbor starts. A change to a route-map's entries reaches BGP through the route-map library's add, delete and event hooks, each of which ends in the same function. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_vty.c bgp_set_route_map_delay_timer, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h RMAP_DEFAULT_UPDATE_TIMER, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_routemap.c bgp_route_map_mark_update, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_routemap.c bgp_route_map_process_update, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_routemap.c bgp_route_map_event, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp.c updgrp_policy_update_walkcb | verified: read at tag frr-10.7.1 (f8c0b08dcb) the command, which stores the value in `bm->rmap_update_timer`, and the default of 5; `bgp_route_map_mark_update`, which cancels `t_rmap_update` and, when the timer is not 0, starts it and calls `update_group_policy_update` with the event-start flag, and when it is 0 calls `bgp_route_map_process_update` with `route_update` false; that function passing the flag to `update_group_policy_update`; `updgrp_policy_update_walkcb`, which returns after updating the configuration when the flag is false, marks the subgroups needing a refresh at the event start, and otherwise sets `SUBGRP_STATUS_FORCE_UPDATES` and calls `subgroup_announce_route`; and `bgp_route_map_add`, `bgp_route_map_delete` and `bgp_route_map_event`, registered as the three hooks, each calling `bgp_route_map_mark_update` | 2026-12-14 |
| An export refeed of a channel in BIRD 3.4.1 (a received ROUTE-REFRESH is one of its causes, the BIRD 3.4.1 row below) withdraws a route the channel had exported that its export filter now rejects: a refed route found in the channel's export maps is taken as the old route, and when the filter rejects the new one, the channel is notified of the old route's removal. So BIRD, like FRR, never leaves a route it stops exporting during a refresh without a withdrawal. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-table.c rt_notify_basic, https://gitlab.nic.cz/labs/bird v3.4.1 nest/rt-table.c do_rt_notify | verified: read at tag v3.4.1 (55eefb619e), the tag the lab builds, the refeed branch of `rt_notify_basic` (with no old route, a new route whose id is in `export_accepted_map` or `export_rejected_map` becomes the old one, and stays the old one only when it had been accepted), the export filter step that leaves the new route empty on a rejection, and `do_rt_notify` called with no new route and the old one, which is the same text as at v3.2.1, where this row was first read | 2026-12-22 |
| Ze's selected refresh rail runs one family at a time toward a destination, so it never opens a second bracket while the first is open. | internal/component/bgp/plugins/rib/rib_selected_refresh.go | verified: read startRefreshLocked and refreshStep; a destination holds one active refresh, and the next family starts after the End phase cleared it | 2026-11-29 |
| FRR 10.7.1 re-announces in place when an interface address changes, without resetting the session, in two cases only. When a global IPv6 address is added to the interface a peer is configured on, and the global next hop FRR holds for that peer is an IPv4-mapped or a link-local address, FRR stores the new address as that peer's global next hop and starts a forced announcement toward the peer for every address family. When the global IPv6 address FRR holds as a peer's global next hop is deleted from that peer's interface, FRR replaces it with the peer's link-local address and starts the same forced announcement. Both cases skip an IPv4 address and a link-local IPv6 address. The announcement is started one AFI/SAFI at a time and covers the whole family: the call takes no route. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_zebra.c bgp_interface_address_add, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_zebra.c bgp_interface_address_delete, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c bgp_announce_route | verified: read both handlers at tag frr-10.7.1 (f8c0b08dcb): the `!IN6_IS_ADDR_LINKLOCAL` test on the changed address in each, the `FOREACH_AFI_SAFI` loop that calls `bgp_announce_route` with force set, and the delete handler's comment that the peering is not to bounce; and `bgp_announce_route`, whose arguments are the peer, one AFI, one SAFI and the force flag | 2026-11-29 |
| FRR 10.7.1 decides whether a peer is on a network it shares once, when the TCP connection of the session comes up, and no interface address event decides it again: the two address handlers of the row above never change that answer. For a peer without the `nexthop-local unchanged` option, FRR announces the 32-octet next hop that carries its own link-local address only while the answer is true, and two peers whose answers differ are never placed in one IPv6 update group. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_zebra.c bgp_zebra_nexthop_set, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_getsockname, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c subgroup_announce_check, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_updgrp.c updgrp_hash_cmp | verified: searched bgpd at tag frr-10.7.1 for every write of `shared_network`: the only ones are in `bgp_zebra_nexthop_set`, whose only caller is `bgp_getsockname`, called from bgp_fsm.c when a connection succeeds or is transferred; read the test of `peer->shared_network` before the 32-octet next hop length is chosen in `subgroup_announce_check`, and the IPv6 comparison of the two peers' values in `updgrp_hash_cmp` | 2026-11-29 |
| FRR 10.7.1 accepts an IPv6 next hop of 16 octets and of 32 octets in MP_REACH_NLRI. It keeps the second address of a 32-octet next hop only when that address is link-local, and otherwise treats the next hop as the 16-octet global alone. Two attribute sets that differ in the next hop length or in the link-local address are different attributes, so a route sent again with a link-local address added is a changed route and not a duplicate, even when its global address is the same. The detailed display of a route carries a link-local next hop entry exactly when the next hop length FRR holds for it is the 32-octet one. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_attr.c bgp_mp_reach_parse, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_attr.c attrhash_cmp, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_route.c route_vty_out_detail | verified: read at tag frr-10.7.1 the 32-octet branch of `bgp_mp_reach_parse`, which resets the length to 16 when the second address is not link-local; the comparisons of `mp_nexthop_len` and `mp_nexthop_local` in `attrhash_cmp`; and the block of `route_vty_out_detail` guarded by the 32-octet length that writes the link-local entry in text and in JSON | 2026-11-29 |
| BIRD 3.4.1 sends no route again when an interface address or a neighbor entry changes. Its BGP interface hooks, registered only for a protocol configured with an interface pattern, add or remove a listening socket and nothing else, and its neighbor hook starts or stops the session. A BGP channel takes its next hop address and its link-local address once, when the channel starts, the link-local only for a peer that is a direct neighbor. An UPDATE that carries the channel's own address as next hop carries both addresses, 32 octets, whenever the channel holds a link-local, and the global alone otherwise: nothing is tested per route or after the start. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_iface_update, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_neigh_notify, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_channel_start, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_update_next_hop_ip | verified: at tag v3.4.1 (55eefb619e), where every function named here is the same text as at v3.4.0, first read at tag v3.4.0 (c3669497e3) `bgp_if_notify` and `bgp_ifa_notify`, which only call `bgp_iface_update`, and that function, which registers or frees a listen request; `bgp_neigh_notify`, which calls `bgp_stop` or `bgp_start_neighbor`; the assignments of `next_hop_addr` and `link_addr` in `bgp_channel_start`; and the branch of `bgp_update_next_hop_ip` that writes the two channel addresses with a length of 32 when the second is set and 16 otherwise | 2026-12-22 |
| In BIRD 3.4.1 the routes a BGP channel exports are fed to it again by a ROUTE-REFRESH received from the peer, by a reconfiguration that changes the channel's export, by an operator's reload command, by an export limit that is no longer exceeded, and by a change in a ROA or ASPA table the channel subscribed to. No interface or neighbor event is among these causes. The table change is the one cause that comes from data outside the session and the configuration, and for a ROA change the feed is limited to the prefixes the change covers. No function named `channel_request_feeding` or `channel_roa_out_changed` exists at this version. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/packets.c bgp_rx_route_refresh, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_begin_route_refresh, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c channel_reconfigure, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c proto_cmd_reload, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c channel_export_fed, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c channel_roa_changed, https://gitlab.nic.cz/labs/bird v3.4.1 nest/proto.c channel_aspa_changed | verified: at tag v3.4.1 (55eefb619e), where every function named here is the same text as at v3.4.0, first searched every C source and header of tag v3.4.0 (c3669497e3) for the calls of `rt_export_refeed`, `channel_refeed`, `channel_request_full_refeed` and `bgp_begin_route_refresh`, and read each caller that reaches a BGP channel: `bgp_rx_route_refresh` and `bgp_reload_out` through `bgp_begin_route_refresh`, `channel_reconfigure`, `proto_cmd_reload`, `channel_export_fed`, and the refeed hook of a ROA subscription, which is `channel_refeed` for the export direction, called by `channel_roa_changed` with a prefix trie taken from the change and by the settle hook that `channel_aspa_changed` starts with no filter; the other callers belong to the kernel, RAdv, L3VPN and EVPN protocols; the same search for the two names found nothing | 2026-12-22 |
| When the configured local address of a peer is absent, FRR 10.7.1 tries to connect again and again. The bind of the local address fails before any packet leaves, the state is Active, and the wait between two tries doubles from 30 s to 120 s. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_update_source, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_connect, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_start, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_connect_timer | verified: read the four functions at tag frr-10.7.1, nothing was run | 2026-12-24 |
| When the configured local address of a peer is absent, BIRD 3.4.1 in multihop mode tries again about every 5 s and is in Active. A direct peer stays in Idle while no connected subnet holds the neighbor. | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_connect, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_sock_err, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_active | verified: read the three functions at tag v3.4.1, nothing was run | 2026-12-24 |
| When the local address of an established session is removed, FRR 10.7.1 keeps the session until TCP or the hold timer ends it, for a single-hop eBGP peer too. It ends the session at once only with `ttl-security hops 1` or fast convergence, when the route to the neighbor goes too. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_zebra.c bgp_interface_address_delete, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_fsm_nht_update | verified: read the two functions at tag frr-10.7.1, nothing was run | 2026-12-24 |
| When an address is removed and the neighbor of a direct peer is in no connected subnet any more, BIRD 3.4.1 stops the session at once with a Cease. It keeps the session of a multihop peer and of an iBGP peer. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/neighbor.c neigh_ifa_down, https://gitlab.nic.cz/labs/bird v3.4.1 nest/neighbor.c neigh_update, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_neigh_notify, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_stop | verified: read the four functions at tag v3.4.1, nothing was run | 2026-12-24 |
| When the local address of a session moves to another interface, or gets another prefix length, FRR 10.7.1 does not restart the session by default. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_zebra.c bgp_interface_address_delete, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_fsm_nht_update | verified: read the two functions at tag frr-10.7.1, nothing was run | 2026-12-24 |
| When the local address of a session moves to another interface, or gets another prefix length, BIRD 3.4.1 does not restart a multihop session, and normally restarts a direct one. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/neighbor.c neigh_update, https://gitlab.nic.cz/labs/bird v3.4.1 nest/neighbor.c neigh_down, https://gitlab.nic.cz/labs/bird v3.4.1 nest/neighbor.c neigh_up | verified: read the three functions at tag v3.4.1, nothing was run | 2026-12-24 |
| What makes FRR 10.7.1 try a peer again whose local address was absent is a change of the route to the neighbor, or else the connect timer alone. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_nht.c bgp_process_nexthop_update, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_nht.c evaluate_paths | verified: read the two functions at tag frr-10.7.1, nothing was run | 2026-12-24 |
| What makes BIRD 3.4.1 try a peer again whose local address was absent is the event of the address or of the interface for a direct peer, and the timer alone for a multihop peer. | https://gitlab.nic.cz/labs/bird v3.4.1 nest/neighbor.c neigh_ifa_up, https://gitlab.nic.cz/labs/bird v3.4.1 nest/neighbor.c neigh_if_up, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_active | verified: read the three functions at tag v3.4.1, nothing was run | 2026-12-24 |
| FRR 10.7.1 refuses no configuration change because it removes an address that a BGP peer uses. | https://github.com/FRRouting/frr frr-10.7.1 zebra/zebra_nb_config.c lib_interface_zebra_ipv4_addrs_destroy | verified: read the function at tag frr-10.7.1, nothing was run | 2026-12-24 |
| For a peer with no configured local address, neither FRR 10.7.1 nor BIRD 3.4.1 follows the address that the kernel chose for the session: no code reacts to the loss of that address as such. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_zebra.c bgp_interface_address_delete, https://gitlab.nic.cz/labs/bird v3.4.1 nest/neighbor.c neigh_ifa_down, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_neigh_notify | verified: read how both daemons handle a removed address at tags frr-10.7.1 and v3.4.1, nothing was run | 2026-12-24 |
