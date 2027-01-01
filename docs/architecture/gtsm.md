# GTSM: Generalized TTL Security Mechanism (RFC 5082)

Parent: [Architecture Documentation](README.md)

`internal/component/gtsm` installs the Linux kernel state required for RFC 5082 Generalized TTL Security Mechanism (GTSM) beyond what per-socket TTL options can enforce: per-peer host routes carrying `RTAX_HOPLIMIT` (per routing table across the default instance and named network instances) and the `ze_gtsm` nftables table. The protocol requirements live in `standards/rfc/short/rfc5082.md`, and the shared firewall table ownership rules live in `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| On `Linux claude 7.4.0-ze` with `nftables v1.0.9`, VRF `red` (table 1001) with enslaved veths `p1` and `p2` (both peer ends `fe80::1/64`) and a TCP/179 listener bound via `SO_BINDTODEVICE=red`: an `input` hook rule matching `iifname "p1"` let `peer1` hops=64 connect (`counter packets 0 bytes 0 drop`), proving `vrf_ip6_rcv` rewrites `iifname` to `"red"` before `input`. A mark-free `inet` `prerouting` filter hook (priority `0`) matching `meta l4proto tcp` and `iifname "p1"` (`CAND2_PREROUTING_FILTER_DROP`) blocked `peer1` hops=64 (`counter packets 1 bytes 80 drop`), allowed `peer1` hops=255, and allowed `peer2` on `p2` at both hops=64 (`0` dropped) and hops=255, isolating identical `fe80::1` link-local peers on two enslaved ports of one VRF with zero packet-mark contention. | `internal/component/gtsm/instance.go` `FilterTablesForInstances` | verified: ran isolated Linux netns experiment on `Linux claude 7.4.0-ze` with `nftables v1.0.9` | 2026-12-26 |

## Why socket options alone are not enough

For main protocol packets, `internal/core/network/ttl_linux.go` configures `IP_TTL`/`IPV6_UNICAST_HOPS` and `IP_MINTTL`/`IPV6_MINHOPCOUNT` on peer and listen sockets. Three paths required by RFC 5082 Sections 3 and 6.1 sit outside those socket options:

1. **Related ICMP error transmit (IPv4 and IPv6):** Linux builds locally generated ICMP errors on its per-namespace ICMP socket, whose unicast TTL is unset. `ip_select_ttl` / `ip6_dst_hoplimit` therefore reads the route's `RTAX_HOPLIMIT` metric before falling back to the system default TTL.
2. **Related ICMP error receive (IPv4):** Linux `tcp_v4_err` compares `IP_MINTTL` against the TTL *quoted inside the ICMP payload* rather than the outer IPv4 header's TTL. Dropping a spoofed IPv4 ICMP error with a low outer TTL therefore requires an nftables input rule. (Linux `tcp_v6_err` compares the outer ICMPv6 hop limit against `IPV6_MINHOPCOUNT`, so IPv6 needs no ICMP nftables terms.)
3. **Pre-accept TCP SYN receive (IPv4 and IPv6):** Per-connection `IP_MINTTL`/`IPV6_MINHOPCOUNT` exists only after the TCP handshake produces an accepted socket, whereas a listener-wide floor would drop non-GTSM ("Unknown") peers, which RFC 5082 Section 3 forbids. Per-peer and per-range input rules at the nftables input hook drop below-floor TCP packets to the listen port before they consume a request socket or SYN-ACK.
<!-- source: internal/component/gtsm/gtsm.go -- package doc, Peer, Range -->
<!-- source: internal/component/gtsm/route_linux.go -- package doc -->

## Entry point and data-plane registration

The BGP reactor (`internal/component/bgp/reactor/gtsm.go`) calls `gtsm.SetPeers(peers, ranges)` synchronously, passing the complete active set on every call (`publishGTSMKernelState`). It does so:

- before BGP opens its listeners, for the filter alone (`gtsm.SetFilter`), and with the host routes when the peers start
- at the end of a peer reconcile, and after its rollback
- at the commit of the peer operations of a transaction, and on the receipt of a rejected transaction, after its rollback
- when a connection creates a member of a dynamic group, before that connection goes to the session
- when a member's idle time removes it
- before and after a command creates a peer, or the undo of a rejected reload creates such a peer again
- when a command removes a peer
- when BGP stops while the daemon runs on: `Reactor.WithdrawGTSMKernelState` publishes an empty set after the reactor stopped

The last one covers every stop but a stop of the daemon: a reload that removes `bgp`, a reload that fails before BGP runs, and a restart of the BGP plugin. The engine asks the plugin server whether the daemon stops (`registry.DaemonStopping`), because no message tells it of a stop before it runs. The answer is there in time: `Server.Stop` marks the server as stopped before it stops a plugin or cancels a context. A start that fails because a subsystem refuses to start is a stop of the daemon too. The engine then stops the plugins itself, so the hub gives it a plugin manager that stops the server first (`serverStopsPlugins`). The empty set is the last publication of that run (`gtsmWithdrawn`): a command that outlived the stop publishes nothing.

One reactor at a time publishes, because the kernel state belongs to the process. A restart of the BGP plugin starts the next engine even when the earlier one has not stopped in time, and that one still has its withdrawal to come. A reactor that starts therefore closes the publications of the one before it (`takeOverGTSMPublications`), which then neither publishes nor withdraws. A stop of the daemon closes them too, without a withdrawal (`CloseGTSMPublications`). Only the publisher withdraws, so a reactor whose start was refused before its first publication takes nothing away.

The start waits for a publication of the earlier reactor that is in progress, without a time limit. An earlier engine that is stuck in one, on its reactor lock or on the kernel, therefore holds the start of the next one. A start that did not wait could see its new set replaced by the old one.

Nothing is published once the daemon began to stop (`publishesGTSMLocked`): a peer that joins then gets no route and no rule. A reactor with a simulated network publishes nothing at all (`KeepGTSMFromKernel`). `le chaos run --in-process` runs such a reactor, and its peers are not peers of the host.

The reactor waits 2 seconds for its peers to stop. The last packets of a peer that is slower than that can leave without the route, so an ICMP error to it can carry the default TTL.

At a start, `Reactor.StartWithContext` publishes the filter before it opens a listener, so the filter judges the first SYN. It leaves the host routes owed, and every publication until the peers start does the same. A host route is a copy of the next hop that the kernel resolves when Ze writes it, and Ze's static routes come after the listeners. A host route written before them would copy a less specific path, such as the default route of a management network. The publication at the start of the peers writes the routes. It publishes the filter again only when the set changed or the first try failed.

BGP starts after a selected firewall plugin (`StartAfter`), because the publication uses the firewall backend and that plugin chooses it. A publication that fails is logged and does not stop the start.

A command that creates a peer starts it in the same step. `publishGTSMWithJoining` therefore publishes the current set with the new peer in it, before the peer exists. Every publication names that peer until the step ends, so a member that connects meanwhile does not take its state away. The peers, the ranges and the joining peers are read in one hold of the reactor lock (`gtsmSessions`), so a peer that joins during a publication is in it as one or as the other. The publication after the step reads the set that is left, so a peer that was refused leaves no rule and no route. Between the two publications the rules of a refused peer are in force: when a dynamic group without GTSM covers that address, a SYN below the floor from it is dropped until the second publication.

A commit that Ze applies as single peer operations (`operation.go`) publishes once, however many peers it adds, removes or modifies. Those operations and their undo steps publish nothing. The BGP plugin receives one operation commit, after the last operation of every owner, and `Reactor.CommitConfigOperations` publishes there. A commit that BGP refuses is not published. When a transaction is rejected, before or after that commit, `Reactor.CompleteSourcePolicyTx` receives the rejection after the whole rollback and publishes the set that ran before.

The kernel state can therefore differ from the final configuration while a transaction runs:

- A peer that an operation adds can connect before its kernel state is there. The gap lasts until the commit, which waits for the operations of the other owners.
- Until the commit, a peer whose GTSM was removed or relaxed is still judged by the old rules. A neighbor that already sends with a lower TTL is dropped until then.
- An owner whose commit comes after BGP's can still refuse the transaction. BGP has published the new set by then, and it stays until the rollback ends.
- When a member of a dynamic group joins or leaves, or a command creates or removes a peer, in the middle of a transaction, that publication carries the peers as they are at that moment. The commit or the rollback publishes the final set.

When a transaction also has a `reconcile-peers` operation, for the changes no single peer operation carries, that operation is a peer reconcile and publishes at its end, before the commit. If the commit is then refused, the rollback publishes the previous set again.

A member of a dynamic group without GTSM changes no published set, so its connection never waits for the kernel (`publishGTSMForPeer`). Every other peer that a command creates or removes publishes, because a static peer without GTSM is a range with no floor. A member's publication runs on the goroutine of its own connection, never on the accept loop and never with the reactor lock held. A mutex (`Reactor.gtsmPublishMu`) covers both the read of the set and the kernel step. When two members connect together, the later publication therefore holds both. `SetPeers` serializes on a package mutex, normalizes and sorts both slices (`sortedPeers`, `owedRanges(sortedRanges(ranges))`), and compares the result with the set last asked for. That set is recorded whatever the kernel answers, so a set that follows a refused one is compared with the refused one, and is published even when it equals the set before it. An unchanged set does kernel work only for what is unsettled:

| Unsettled | Variable | What the next call does |
|-----------|----------|-------------------------|
| The kernel refused the filter | `filterFailure` | publishes the filter again |
| A filter restore is in progress or VPP is not connected, so the firewall has the rules and the dataplane does not yet | `filterFailure`, with `errFilterQueued` | publishes the filter again. The firewall also applies it when the restore ends or VPP connects, and `unsettledState` sees that |
| A peer's route was not installed, or `SetFilter` left it owed | `routesMissing` | installs the route of each peer it names, and leaves the others alone |
| The kernel did not give up a route no peer wants | `routesLeft` | withdraws it again |
| The routes of an earlier process could not be read | `earlierRoutesFailure` | reads them again |
| The table of an earlier process could not be looked for or removed | `earlierFilterFailure` | tries again, when the set owes no table |
| A filter restore is in progress or VPP is not connected while Ze removes that table | `earlierFilterFailure`, with `errFilterQueued` | tries again. The firewall also empties the table when the restore ends or VPP connects, and `earlierRunFailures` sees that |

`register.go` enrolls `"gtsm"` as a kernel-only data-plane feature via `registry.RegisterDataPlaneFeature`. Its predicate (`gtsmDataPlaneInUse`) inspects `bgp` and `network/instance/*/bgp` peers and peer groups for a GTSM `connection ttl` leaf (nonzero `max` or `min`, or `set` equal to `255`, matching `gtsmPeerOf`), so configurations mixing GTSM with a VPP dataplane are refused consistently at validate, commit, and start while ordinary eBGP `ttl set` values below 255 stay allowed on VPP.

For multi-VRF BGP, the single GTSM publisher holds per-instance slices (`SetPeersForInstance`, `SetFilterForInstance`, `RemoveInstance`) keyed by network instance (`""` for default in table `254`, named instances in VRF tables `1000..1999`), keeping `SetPeers` and `SetFilter` delegating to the default instance.
<!-- source: internal/component/gtsm/instance.go -- InstanceSlice, SetPeersForInstance, SetFilterForInstance, RemoveInstance, FilterTablesForInstances -->
<!-- source: internal/component/bgp/reactor/gtsm.go -- publishGTSMKernelState, publishGTSMFilter, publishGTSMAtPeerStart, publishGTSMWithJoining, publishGTSMForPeer, publishGTSMAfterUndo, gtsmSessionsInInstanceLocked, WithdrawGTSMKernelState -->
<!-- source: internal/component/bgp/reactor/gtsm_publisher.go -- takeOverGTSMPublications, CloseGTSMPublications -->
<!-- test: internal/component/bgp/reactor/gtsm_withdrawn_test.go TestReplacedReactorLeavesTheKernelStateToTheNextOne, TestGTSMPublishesNothingAfterTheClose -->
<!-- test: internal/component/bgp/plugin/removed_kernel_state_test.go TestEngineWithdrawsTheKernelStateOfItsReactor -->
<!-- source: internal/component/bgp/reactor/reactor.go -- StartWithContext, preparePeerStartupByKey -->
<!-- source: internal/component/bgp/plugin/register.go -- StartAfter, withdrawStoppedKernelState -->
<!-- source: internal/component/plugin/registry/registry.go -- DaemonStopping -->
<!-- source: internal/component/plugin/server/server.go -- Server.Stop -->
<!-- source: cmd/ze/hub/plugin_stop_order.go -- serverStopsPlugins -->
<!-- test: internal/component/bgp/plugin/removed_kernel_state_test.go TestOnlyADaemonStopKeepsTheKernelState -->
<!-- test: cmd/ze/hub/plugin_stop_order_test.go TestRefusedSubsystemStartIsADaemonStopToThePlugins -->
<!-- source: internal/component/bgp/reactor/operation.go -- CommitConfigOperations -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- CompleteSourcePolicyTx -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- reconcilePeersJournaled, RestoreCreatedPeers -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- AddDynamicPeerWithGrant, RemovePeer -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- tryCreateDynamicPeerEligible, reconcileDynamicGroupsJournaled -->
<!-- source: internal/component/bgp/reactor/dynamic_peer_idle.go -- removeIdleDynamicPeer -->
<!-- source: internal/component/gtsm/gtsm.go -- SetPeers, SetFilter, sortedPeers, sortedRanges, owedRanges, unsettledState -->
<!-- source: internal/component/gtsm/register.go -- init, gtsmDataPlaneInUse, gtsmTTLLeaf -->

## Firewall table `ze_gtsm` and rule ordering

`register_tables.go` reserves `ze_gtsm` under owner `"gtsm"` via `firewall.MustReserveTableNames`, preventing operator tables or other producers from merging into it (`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rule 2b). `SetPeers` publishes the result of `FilterTables(wanted, wantedRanges)` through `firewall.ApplyTables("gtsm", tables)`, whose answer tells applied rules from queued ones. Tables that the firewall refuses are not kept, so they do not block the other owners. When no peer and no range owes terms, `FilterTables` returns `nil`, and removing the last GTSM peer withdraws `ze_gtsm`. A deployment without GTSM loads the firewall backend only when an earlier process left a `ze_gtsm` table ([What a stop leaves](#what-a-stop-leaves)).

`FilterTables` builds one `FamilyInet` table (`ze_gtsm`) with one base chain (`input`, `ChainFilter`, `HookInput`, priority `0`, `PolicyAccept`) containing three kinds of terms:

| Term producer | Scope | Matches and verdict | Purpose |
|---------------|-------|---------------------|---------|
| `listenPortTerm` | Every GTSM `Peer` and GTSM `Range` (`Port > 0`, `Floor > 0`) | `MatchProtocol("tcp")`, `MatchSourceAddress`, `MatchDestinationPort`, `MatchIPv4TTLBelow` or `MatchIPv6HopLimitBelow` -> `Drop`. A range with a local address adds `MatchDestinationAddress` ([below](#rules-of-a-group-with-a-local-address)) | Drops below-floor TCP segments (including SYNs) to the listen port before TCP accepts them |
| `claimTerm` | Any `Peer` or `Range` (including `Floor == 0`) strictly inside a wider GTSM `Range` on the same port | `MatchSourceAddress`, `MatchProtocol("tcp")`, `MatchDestinationPort` -> `Accept`, with the same `MatchDestinationAddress` | Stops a wider GTSM range's drop term from judging a narrower static peer or non-GTSM dynamic group (RFC 5082 Section 3: never drop Trusted or Unknown) |
| `peerTerms` ICMP terms | Every IPv4 GTSM `Peer` (`Floor > 0`) | `MatchICMPType` (types 3, 4, 5, 11, 12), `MatchICMPErrorQuotedDestination`, `MatchICMPErrorQuotedTCPPort` (both `QuotedPortSource` and `QuotedPortDestination`), `MatchIPv4TTLBelow` -> `Drop` | Drops spoofed IPv4 related ICMP errors whose outer TTL is below the session floor (10 terms per IPv4 peer; 11 total including `listenPortTerm`; 1 total per IPv6 peer) |

Ordering invariants:

- **Named instances first, then VRF-accept, then default:** When only the default instance is active (zero named instances), `FilterTablesForInstances` returns the exact byte-identical `ze_gtsm` table that `FilterTables` produces (no `vrf-accept` term, no `prerouting` chain). When named instances are active, the `input` base chain places (1) named-instance non-link-local terms in sorted instance order, each matching `MatchInputInterface(vrfDevice)` right after index 0, (2) one `vrf-accept` term matching `MatchInputInterfaceKind{Kind: "vrf"}` with `Accept` so default-instance rules below never judge named-instance packets, and (3) unchanged default-instance terms. Within each instance's section, static peer terms (and any `claimTerm` for a static peer inside a wider GTSM range) come first, followed by ranges ordered by `narrowestFirst` (IPv4 before IPv6, longest prefix first, then a range on one interface, then a range to one local address), emitting each range's `listenPortTerm` ahead of its `claimTerm`. An `Accept` in `ze_gtsm` ends only this chain and does not bypass other tables' base chains at the input hook.
- **A static peer inside a range is a passing state:** a configuration that holds one is refused (`config.BGPPeersInRanges`). A commit that moves an address from a peer to a group installs the groups before it removes the peer, so for that time the peer's claim still keeps the range's drop off its session.
<!-- source: internal/component/config/bgp_peer_in_range.go -- BGPPeersInRanges -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- reconcileDynamicGroupsJournaled -->
- **Protocol match first in `listenPortTerm` and ICMP terms:** `MatchProtocol{Protocol: "tcp"}` (and `MatchICMPType` on IPv4 ICMP terms) is placed at index 0 ahead of every other match — the VRF device, enslaved port, and local address included — so the IKE engine's ESP-form fast-path analyzer sees `meta l4proto tcp` (or `icmp`) as the first expression and confirms the rule cannot drop ESP packets.
<!-- source: internal/component/gtsm/register_tables.go -- init -->
<!-- source: internal/component/gtsm/gtsm.go -- FilterTables, defaultInputTerms, peerTerms, listenPortTerm, claimTerm, coveredByWiderGTSMRange, byNarrowness, narrowestFirst, relatedICMPTypes, quotedPortSides -->
<!-- source: internal/component/gtsm/instance.go -- FilterTablesForInstances, namedInstanceTerms, scopeTermToVRF, vrfTermName -->
<!-- test: internal/component/gtsm/vrf_gtsm_test.go TestGTSMRulesJudgeOneInstance, TestDefaultInstanceKeepsItsBytes -->

### Rules of a group with a local address

Two dynamic groups can have one range and one port on two local addresses, and only one of them has GTSM. The listener gives a connection to a group only at the local address of that group, so the floor of one says nothing about a SYN to the other. The reactor publishes the local address of each group (`gtsmGroupLocal`, `Range.Local`), and `toLocal` adds `MatchDestinationAddress` to the rules of the range.

| Local address of the group | Published as |
|----------------------------|--------------|
| An address | That address. An IPv4-mapped one is its IPv4 address |
| `auto`, `0.0.0.0`, `::` or `::ffff:0.0.0.0` | Every local address: the rules match no destination |
| A link-local address with an interface | The address without the interface, and the interface (`Range.Link`), whatever the range |
| A link-local address with no interface, or an address of the other family than the range | Nothing. No connection from the range can reach the group |

- **One range, several groups:** The first group with a prefix, an interface, a local address and a listen port holds them. A group whose local address is every one also holds the prefix against each later group on its port. A group that comes before it keeps its own rules, which go first. Two groups can write one interface by its name and by its index, as in `fe80::a%lab` and `fe80::a%2`. The `gtsm` package finds that once it has the names, and keeps the range of the first group, which gets the connections.
- **Two listen ports:** A group accepts on its own listen port only, so two groups with one range on two ports each have their rules.
- **Static peers and members have no local address in their rules:** The listener looks for a peer by the address of the neighbor alone, and refuses the connection when it came to another local address. No group gets that connection. The exception is a passive peer that is the only one to use a listen port other than 179: it gets every connection of that port, whatever the address of the neighbor. With a TCP MD5 password it gets only those from its own address. A static peer therefore holds its address against each group on its interface, whatever the local address and the listen port of the group.
- **Names:** A port other than 179 comes first, after a hyphen: `dangerous-10-3-0-0-24-listen-1790`. The rules of a peer, the ICMP ones included, have it too. The address ends the name after `__to-`, ahead of the interface: `dangerous-10-3-0-0-24-listen__to-192-0-2-1`, `dangerous-2001-db8---32-listen__to-fe80--a_lab`. An interface puts two underscores in a row only ahead of two hexadecimal digits, so no interface gives such a name. Rules belonging to a named network instance carry the prefix `vrf-<instance>__` (`vrfTermName`, escaping `_` as `_5f` so distinct instances never collide), while default-instance rule names stay unchanged.
<!-- source: internal/component/bgp/reactor/gtsm.go -- gtsmGroupLocal, gtsmRangesLocked, gtsmSessionsInInstanceLocked -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- findDynamicGroupEligible -->
<!-- source: internal/component/gtsm/gtsm.go -- Range, toLocal, nameOnPort, byNarrowness, sortedRanges -->
<!-- test: internal/component/bgp/reactor/gtsm_link_test.go TestGTSMJudgesAGroupAtItsLocalAddress, TestGTSMStaticPeerHoldsItsAddressAtEveryLocalAddress, TestGTSMPublishesARangeOnEachListenPort -->
<!-- test: internal/component/gtsm/filter_link_test.go TestRangesToTwoLocalAddresses, TestRangeToALocalAddressOnALink, TestRuleNamesOfLocalAddressesAreUnique, TestRulesOnTwoListenPorts -->
<!-- test: internal/component/gtsm/filter_link_linux_test.go TestFirstRangeHoldsALinkWrittenTwoWays -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- serveListenerConnection, passwordCoversSource -->
<!-- test: internal/component/gtsm/filter_link_linux_test.go TestKernelJudgesAGroupAtItsLocalAddress -->

### Rules of a link-local peer

A link-local address is another neighbor on each interface. `fe80::1%office` can have GTSM while `fe80::1%lab` has none (`office` and `lab` are bridges, so the kernel has them under those names), and RFC 5082 Section 3 says that a router "MUST NOT drop (as part of GTSM processing) packets classified as Trusted or Unknown." `fromLink` therefore adds `MatchInputInterface`, right after the first match, to each rule whose source is on one link:

| Rule | Interface it matches |
|------|----------------------|
| The listen rule of a link-local peer, and its claim | The interface of the peer: the zone of its address, or that of its local address (`scopedPeerAddress`) |
| The claim of a link-local static peer without GTSM | The same (`Range.Link`) |
| The rules of every range of a dynamic group that listens on a link-local address, also a range outside `fe80::/10` | The interface of that local address (`gtsmGroupLocal`), because the group answers on no other |
| The rules of any other range, and of a peer whose address is not an IPv6 link-local one | None |
| The ICMP rules | None. They exist for IPv4 peers only, whose address is on no link in particular |

- **Names:** The interface ends the name of the rule after an underscore: `dangerous-fe80--1-listen_lab`. A character that is not a letter, a digit, `-` or `.` becomes an underscore and two hexadecimal digits, so two interfaces never share a name. The doctor compares names, so it tells the two peers apart.
- **Ranges:** A range on every interface counts as wider than the same prefix on one interface. The reactor publishes a prefix once for each interface, so a peer at `fe80::1%office` leaves `fe80::1` on `lab` to the group that has it.
- **Interface that is not there:** The rule compares the name of the interface at each packet (nftables `iifname`). The kernel takes a rule that names an absent interface. The rule matches nothing until an interface of that name appears, and it applies again when the interface comes back. No packet can arrive on the interface before that.
- **Interface given by its index:** `fe80::1%3` is valid, but no interface name equals `3`. Each publication puts the name in place of the index (`peerOnLink`). While no interface has that index, the peer or the range has no working rule, and the log and the doctor name it (`unnamedLink`). The next publication after the interface appears writes the rule.
- **Interface that gets another name:** The rule keeps the old name, so it matches no packet of the peer until the configuration has the new name. An interface given by its index has the same gap until the next publication.
- **A peer without an interface, and a local address with one:** `fe80::1` with the local address `fe80::2%lab` is on `lab`, in the published set and in the listener. Both read the interface with one function (`scopedPeerAddress`), so the listener gives that peer a connection from `fe80::1%lab` and none from `fe80::1` on another interface (`findPeerByAddr`). `show bgp peer` and the logs name the peer `fe80::1`, as the configuration writes it. A second peer `fe80::1%lab` with the same remote port is the same neighbor, and Ze refuses it (`validatePeerTransportsLocked`).
- **No interface at all:** A link-local peer with no zone in either address cannot have a session. It gets no rule, because that rule would judge the packets of every link. The log and the doctor say so.
- **VRF:** The kernel gives the packet to the VRF device before the input hook, so `iifname` is the name of the VRF device there and not that of the enslaved port (verified on `Linux claude 7.4.0-ze`, [Facts](#facts)). Non-link-local GTSM peers inside a named VRF therefore match `iifname <vrf>` in `input`, while link-local peers and link-local ranges inside a named VRF are placed in a mark-free `inet` `prerouting` base filter chain (priority `0`, `PolicyAccept`) matching `MatchProtocol("tcp")` at index 0 and `MatchInputInterface(portName)` at index 1 (`CAND2_PREROUTING_FILTER_DROP`). This isolates identical `fe80::1` link-local peers on two enslaved ports of one VRF before `vrf_ip6_rcv` rewrites `iifname`, with zero packet-mark contention (`TestGTSMLinkLocalPeersOfInstance`).
- **VPP:** The VPP backend refuses `MatchInputInterface`, and it refuses the TTL match of these rules as well. A configuration with GTSM on a VPP data plane is refused before that ([above](#entry-point-and-data-plane-registration)).

A rule read as text does not prove that a packet is dropped. `TestKernelJudgesALinkLocalPeerOnItsOwnLink` sends SYNs from one address on two links of a real kernel.
<!-- source: internal/component/gtsm/gtsm.go -- fromLink, rangeTerm, linkOf, withoutLink, unnamedLink, unnamedLinks, nextSet -->
<!-- source: internal/component/gtsm/link_local_linux.go -- peerOnLink -->
<!-- source: internal/component/bgp/reactor/gtsm.go -- gtsmSourceOf, gtsmGroupLocal, gtsmRangesLocked -->
<!-- source: internal/component/bgp/reactor/transport_scope.go -- scopedPeerAddress, peerIsAt -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- findPeerByAddr -->
<!-- source: internal/component/bgp/config/register_interface_use.go -- init -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- verifyMatch -->
<!-- test: internal/component/gtsm/filter_link_test.go TestLinkLocalPeersHaveTheirOwnRule, TestRangeSparesALinkLocalPeerOnItsLink, TestRangesOnTwoLinks, TestRuleNamesOfLinksAreUnique, TestOtherPeersKeepTheirRules -->
<!-- test: internal/component/gtsm/filter_link_linux_test.go TestKernelJudgesALinkLocalPeerOnItsOwnLink, TestKernelAppliesARuleToALaterLink, TestIndexOfALinkBecomesItsName, TestIndexOfALinkBecomesItsNameForAnyRange, TestGTSMDoctorTellsTheLinkOfARule, TestGTSMDoctorReportsARangeWithoutARule -->
<!-- test: internal/component/bgp/reactor/gtsm_link_test.go TestGTSMPublishesTheLinkOfAPlainPeer, TestGTSMPublishesTheLinkOfAGroup -->
<!-- test: internal/component/bgp/reactor/transport_scope_local_link_test.go TestInboundFindsALinkLocalPeerOnTheLinkOfItsLocalAddress, TestInboundLinkLocalPeerComesBeforeAGroup, TestReplacementHoldsALinkLocalPeerOnTheLinkOfItsLocalAddress, TestTwoSpellingsOfOneLinkLocalPeerAreRefused -->

## Per-peer `RTAX_HOPLIMIT` host routes

On Linux (`route_linux.go`), `applyHopLimitRoutes` (and `applyHopLimitRoutesInTable` for named instances) reconciles `/32` (IPv4) or `/128` (IPv6) host routes in each instance's routing table (`RT_TABLE_MAIN` for default, tables `1000..1999` for named instances) tagged with `rtproto.GTSM`:

- **One finder (`ownRoutes`):** Install, withdrawal and doctor find the GTSM routes of a peer the same way: by destination, in that instance's routing table (`tableID`), with the protocol `rtproto.GTSM`. Ze reads the table of each address family once per step, and reads it again when the kernel changed it during the read. It does not ask the kernel how it reaches the peer, because a policy rule can send that question to another table.
- **Which peers:** `applyHopLimitRoutesInTable` installs the route of a peer that is new, that changed, or that has no route. An unchanged peer keeps its route, whatever happens to the other peers. Ze replaces it only when the kernel answers that it no longer holds exactly one GTSM route with the wanted hop limit in that table, or when the peer is in the subnet of an interface and its route does not go straight there ([below](#when-ze-resolves-the-next-hop-again)). Two peers with one address, on two ports, share one route, so Ze settles that address once. A route that was kept because its delete failed is not taken for the route of a peer that comes back at that address: Ze resolves the peer.
- **Install (`install`, `installHopLimitRouteInTable`):** Withdraws every GTSM route to the peer in `tableID`, asks the kernel for the path to it (`resolveNextHopInInstance`, passing `OifIndex` of the VRF device for non-link-local peers in a named VRF or the enslaved port for link-local peers), copies the outgoing interface and the gateway of the answer, sets `Scope` to `SCOPE_LINK` when there is no gateway and `SCOPE_UNIVERSE` otherwise, attaches `Hoplimit = int(p.HopLimit)`, and writes the route into `tableID` with `addRoute`.
- **Why the present route goes first:** The kernel would answer the lookup with that route, and its old next hop would be written again. Until the new route is there, packets to the peer take the route below, and an ICMP error to the peer leaves with the default TTL. A list of the other routes would leave no such instant, but it does not answer what the kernel does: it knows no policy rule and no hash of a multipath route.
- **A failed install puts the earlier route back (`putRouteBack`):** When the lookup or the write fails, Ze writes the withdrawn route again, with its old next hop. The error still names the peer, so the next publication tries again. When that write fails too, the error holds both causes, and the peer has no GTSM route until then.
- **IPv4 route of another owner:** Ze never replaces it, because the next hop can come from it, as on a point-to-point link. The GTSM route goes ahead of the routes with the same prefix and metric 0 (`ip route prepend`).
- **IPv6 route of another owner:** The GTSM route has the metric 1, so the kernel prefers it to a route without a metric, which gets 1024. With `NLM_F_EXCL`, the kernel holds one IPv6 route for a prefix and a metric. When another owner already has a `/128` to the peer with the metric 1, the GTSM route is refused, and `occupiedRouteError` names that owner and the fix. When the GTSM route is there first, `fib-kernel` refuses its own route, because the slot belongs to another protocol. Ze uses the administrative distance as the metric, so a `/128` to a GTSM peer needs a distance above 1. The defaults are all higher.
- **Link-local peer (`link_local_linux.go`):** `fe80::1%office` and `fe80::1%lab` are two neighbors, and each gets a `/128` on its own interface, with the same metric. Ze asks the kernel for the path on that interface, and the install, the withdrawal and the doctor find the route by address and interface. The kernel holds the two side by side when the request has no `NLM_F_EXCL`, so `addRoute` leaves that flag out for a link-local route without a gateway. A packet to a link-local address takes only a route of its own link. The interface is the zone of the peer's address, or that of its local address when the peer's has none (`scopedPeerAddress`), because the socket is bound there. The zone is the kernel's name of the interface, or its index. A peer with no zone in either address, or whose interface does not exist, gets no route, and the log and the doctor say which of the two it is.
- **Withdraw (`withdraw`):** Deletes the exact route objects that the kernel listed, so link-scoped IPv4 routes match and the route of another owner is never touched. A peer loses its route when it leaves the set, and also when it stays with no hop limit. A route the kernel does not give up is named in the error (`routesLeftError`) and kept in `routesLeft`, so the next call tries again.
- **Interface that got another name (`leaving`):** The kernel keeps the route, and the name in the peer's address no longer finds it. When a link-local peer leaves, Ze therefore also withdraws each GTSM route to that address on an interface that no peer of the set has. It leaves such a route while a peer of the set at that address names an interface that does not exist, because the route can be the one of that peer. The route then goes when that peer leaves, or when it gets the new name.
- **Routes of an earlier run:** A stop of Ze withdraws no host route. The first `SetPeers` / `SetPeersForInstance` call for each instance reads every route tagged `rtproto.GTSM` in that instance's table (`listHopLimitRoutesInTable`) and withdraws those that no peer of its set wants. A read that fails is tried again at the next call.
- **Partial-failure ordering:** `SetPeers` runs `applyRoutes` before `publishFilter`. If the interface of a peer is not up yet, `applyHopLimitRoutes` still installs the routes of the other peers and names the failed peers in its error (`routesMissingError`). `SetPeers` keeps them in `routesMissing`, so the next publication tries those peers again, also when the set is unchanged. It still publishes `ze_gtsm`, so receive protection stays active.
- **Non-Linux (`route_other.go`):** Logs one warning per peer with nonzero `HopLimit` and returns `nil` (avoiding useless retries on development hosts); `listHopLimitRoutes` answers no route, `hopLimitRouteInstalledInTable` returns `false` and `peerRouteResolvableInInstance` returns `errNeedsLinux`.
<!-- source: internal/component/gtsm/gtsm.go -- SetPeers, reconcileRoutes, previousRoutes, routesLeftError, routesMissingError -->
<!-- source: internal/component/gtsm/route_linux.go -- ownRoutes, applyHopLimitRoutes, installHopLimitRoute, putRouteBack, addRoute, occupiedRouteError, ipv6RoutePriority, listHopLimitRoutes, hostRoute, hopLimitRouteInstalledInTable, peerRouteResolvableInInstance -->
<!-- source: internal/component/gtsm/link_local_linux.go -- peerKey, peerLink, onLink, leaving, resolvePeer, besideOtherLinks -->
<!-- source: internal/component/bgp/reactor/transport_scope.go -- scopedPeerAddress -->
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- replaceOwnedRoute -->
<!-- test: internal/component/gtsm/link_local_linux_test.go TestEachLinkLocalPeerHasTheRouteOfItsOwnLink, TestGTSMDoctorTellsTheLinkOfALinkLocalRoute, TestLinkLocalPeerWithoutItsInterface, TestRouteOfARenamedInterfaceGoesWithItsPeer, TestRouteOfARenamedInterfaceIsNamedWhenItStays, TestKernelHoldsALinkLocalRouteOnEachLink -->
<!-- test: internal/component/bgp/reactor/gtsm_joining_test.go TestGTSMTakesTheLinkOfTheLocalAddress -->
<!-- test: internal/component/gtsm/route_step_linux_test.go TestFailedInstallPutsTheEarlierRouteBack, TestIPv6RouteOfAnotherOwnerStays, TestRouteStepUnderAPolicyRule -->
<!-- source: internal/component/gtsm/route_other.go -- applyHopLimitRoutes, listHopLimitRoutes, hopLimitRouteInstalledInTable, peerRouteResolvableInInstance, errNeedsLinux -->

### When Ze resolves the next hop again

A GTSM host route is more specific than the route it was copied from, so a later change of that route does not reach the peer by itself. Ze resolves the next hop of a peer:

- when the peer joins the set, or its address, hop limit, floor or port changes
- at the next publication after its route could not be installed
- at a publication with a changed set, or with a failed route step before it, when the kernel no longer holds its route, for example because its interface went away
- at such a publication, when an interface has an address in the peer's subnet and the route does not go straight to such an interface (`followsItsSubnet`): it goes to another interface, or it has a gateway. An IPv4 link-local peer (`169.254.0.0/16`) is one of these. An IPv6 link-local peer is not, because every interface has its subnet
- when BGP starts

Another peer that joins, changes or leaves does not move an unchanged peer, except in the last two cases before the start. A change in the routing table alone, from a static route, an IGP or a link, does not make Ze resolve again either, and an unchanged set with nothing unsettled runs no route step at all.

Three kinds of peer can therefore keep an old path:

- a multi-hop peer whose path changed keeps the old next hop
- a directly connected peer whose subnet moved to another interface, while the old one stays up, keeps the route to the old interface. RFC 5082 Section 6 covers such peers, and their path is the interface itself
- a directly connected peer that Ze resolved while its interface was down gets the gateway of a less specific route, such as the default route. Its packets then arrive with a TTL below 255, and a neighbor that demands 255 drops them, so the session does not establish

The next publication with a changed set corrects the last two, once the interface that has the subnet is up. While it is down the kernel answers with the less specific route again. Until such a publication nothing corrects them, and the doctor does not report them.

To move any of them, remove the peer in one commit and add it again in the next, or restart Ze.

A multipath route gives the peer one of its paths, the one the kernel chooses for the peer's address, until the next route step.
<!-- source: internal/component/gtsm/gtsm.go -- reconcileRoutes -->
<!-- test: internal/component/gtsm/earlier_run_integration_linux_test.go TestHostRouteFollowsThePathOfThePeer, TestHostRouteLeavesTheDefaultRouteWhenItsInterfaceIsUp -->
<!-- source: internal/component/gtsm/route_linux.go -- settle, followsItsSubnet -->
<!-- test: internal/component/gtsm/route_step_linux_test.go TestRouteStepLeavesAnUnchangedPeerAlone, TestPublicationResolvesOnlyThePeerThatFailed -->
<!-- test: internal/component/gtsm/route_settle_linux_test.go TestRouteFollowsTheSubnetOfAnUnchangedPeer, TestTwoPeersAtOneAddressShareTheirRoute -->
<!-- test: internal/component/gtsm/restart_no_help_test.go TestPublicationReplacesTheLeftRouteOfAPeerThatReturns -->

A test in another package that starts a BGP reactor, or changes the peers of one, calls `gtsm.KeepFromKernelForTest` first. Both publish, and the first publication of a process also withdraws the GTSM routes and the `ze_gtsm` table of a Ze that runs on the same machine. A package with such tests calls it in its `TestMain`. The tests of `internal/chaos` need no call, because `inprocess.Run` keeps its reactor off the kernel. A test that needs the kernel state runs in a network namespace of its own.
<!-- source: internal/component/gtsm/fortest.go -- KeepFromKernelForTest, PublishedForTest -->
<!-- source: internal/component/bgp/reactor/gtsm_publisher.go -- KeepGTSMFromKernel, publishesGTSMLocked, takeOverGTSMPublications -->
<!-- source: internal/chaos/inprocess/runner.go -- Run -->
<!-- test: internal/component/bgp/reactor/gtsm_no_publication_test.go TestReactorThatNeverStartedWithdrawsNothing, TestGTSMStaysOffTheKernelOfASimulation, TestGTSMPublishesNothingWhileTheDaemonStops -->
<!-- test: internal/chaos/inprocess/gtsm_kernel_test.go TestInProcessRunPublishesNoGTSMState -->

## What a stop leaves

The host routes stay in the kernel after Ze stops. The firewall plugin removes every table of Ze when it stops (`FlushAllTables`), `ze_gtsm` included. BGP stops before it, because it starts after it. BGP also publishes nothing from the moment the daemon begins to stop, so a peer that joins then, or a command that outlived the stop, does not write the table again. One case is left: a publication that was in progress at that moment, and ends only after the firewall plugin removed the tables, loads the default firewall backend and writes the table again. `ze_gtsm` stays when:

- such a publication ended that late
- the configuration selects no firewall plugin
- `firewall flush-on-shutdown` is `false`
- the process was killed or crashed

Its rules then keep dropping packets below the floor until Ze runs BGP again. The first publication replaces the table when the set owes one. When the set owes none, `clearEarlierFilter` removes it: it claims the name with an empty table and then withdraws it, as ddos-local does (`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, Rule 4). A claim needs a firewall backend, and a router without TTL security must not load one for nothing. Ze therefore looks first, with a read of nftables that changes nothing (`kernelFilterHeld`). It cannot ask a backend, because a backend answers only once it is loaded. Without `CAP_NET_ADMIN` Ze cannot look, and logs that once with the command to run. After the withdrawal Ze looks again. A table that is still there is an error that names the backend and the command that removes it: `nft delete table inet ze_gtsm`. This happens with the VPP backend, which accepts the claim and touches no nftables table.

A start whose configuration has no `bgp` block (neither top-level nor under `network instance`) runs no BGP, so it removes neither the routes nor the table. A reload that removes one instance's `bgp` block calls `RemoveInstance` and withdraws only that instance's GTSM rules and host routes from its routing table; `ze_gtsm` is withdrawn from the kernel only when every remaining instance owes no rules. So does every other stop of BGP while the daemon runs on.

Run one Ze in a network namespace. The routes and the table do not say which process made them, so the first publications of a second Ze in the same namespace withdraw the GTSM routes and the table of the first.
<!-- source: internal/component/firewall/engine.go -- runEngine, flushOnStop -->
<!-- source: internal/component/bgp/plugin/register.go -- StartAfter, withdrawStoppedKernelState -->
<!-- source: internal/component/gtsm/filter_linux.go -- kernelFilterHeld -->
<!-- source: internal/component/gtsm/gtsm.go -- clearEarlierFilter, reconcileFilter -->
<!-- test: internal/component/gtsm/earlier_run_integration_linux_test.go TestFirstEmptySetRemovesTheKernelTable -->
<!-- test: internal/component/gtsm/earlier_run_test.go TestEarlierTableTheBackendLeavesIsReported -->

## Doctor checks and diagnostic codes

`register.go` and `register_doctor_codes.go` register the `gtsm-kernel-state` post-config doctor check (order `2220`, code `doctor-gtsm-kernel-state`). Because `ze doctor` runs offline before a daemon starts while `show doctor` runs inside the live daemon, `checkKernelState` answers two distinct questions based on `publishedPeers()`:

- **In-daemon (`published == true`):** Compares expected term names from `FilterTablesForInstances(slices)` against `ze_gtsm` terms read back via `firewall.GetBackend().ListTables()` (covering both `input` and `prerouting` chains), and checks each peer's `rtproto.GTSM` host route in its instance's table via `hopLimitRouteInstalledInTable`. Missing kernel state reports `doctor-gtsm-kernel-state` with the restart remedy from `privilege.RestartRemedy()` (a reload leaves an unchanged peer set untouched). When the last route step recorded why a peer has no route (`routeErrors`) and a restart would meet that cause again, the finding names the instance (when named), the cause, and the command that shows it, not a restart: `ip -6 route show exact <address>/128` (plus `table <id>` for a named instance) when another route has the metric, `ip route get <address>` (plus `oif <vrf>` for a named instance) otherwise, and `ip -6 route get <address> oif <interface>` for a link-local peer, because `ip` takes no zone in an address. The text says that Ze tries again at the next commit that changes a BGP peer. A peer that has its route is reported too when the last write of it failed (`failedMoveDiagnosticInInstance`): Ze put the earlier route back, so its next hop can be old. The next publication that settles the route ends that finding. For a missing piece the text names only what that piece does: without the route, ICMP errors to the peer leave with the default hop limit, and without a rule, a packet below the floor reaches BGP. A peer that had no path then and has one now gets the restart, although the next commit that changes a BGP peer installs its route too. A table that the firewall backend does not remove has the fix `nft delete table inet ze_gtsm`, with or without `bgp`, and the finding ends once the table is gone. The set compared is the one last asked for, even when the kernel refused it. `unsettledDiagnostics` adds what that comparison cannot show, under the same code: the last update of the rules failed, so rules of an older set can still be in the kernel; the kernel still holds a host route in table `main` or a named instance's `table <id>` that no peer needs; or the state an earlier process left could not be read or removed. A change that is queued (because a filter restore is in progress or VPP is not connected) names that reason and has the fix `ze show doctor`, to look again afterwards, and not a restart.
- **In-daemon, a link-local peer or a range that no rule applies to:** `unnamedLinkDiagnosticInInstance` names a peer with a floor and no interface name to match ([Rules of a link-local peer](#rules-of-a-link-local-peer)), with the cause and the fix `ip link show`. `unnamedRangeLinkDiagnosticInInstance` does the same for a range whose interface is an unknown index. A range without GTSM is reported too: its claim matches nothing, so the rule of a wider range can block its neighbors. No published rule is missing then, so the comparison of names cannot show it.
- **In-daemon without `bgp`:** Only `unsettledDiagnostics` runs. A restart publishes nothing then, so each fix is a command that removes the state by hand: `ip -4 route flush table main proto 249; ip -6 route flush table main proto 249` (or `table <id>` for a named instance's table) for the routes of an earlier process, `ip -4 route del <address>/32 table main proto 249` (or `ip -6` with `/128`, `table <id>` for a named instance, and with `dev <interface>` for a link-local address, which can have a route on another link) for one route, and `nft delete table inet ze_gtsm` for the rules. A daemon that runs no BGP from its start publishes nothing, so it has nothing to report about an earlier process.
- **Offline (`published == false`):** Clones and prunes the candidate config tree, resolves the top-level `bgp` section and every `network instance <name> bgp` section, and calls the BGP reactor's `ConfigPeersFunc` seam registered through `SetConfigPeers` (keeping `gtsm` decoupled from `internal/component/bgp/reactor`). For each peer with nonzero `HopLimit`, it checks `peerRouteResolvableInInstance` and warns when the kernel cannot resolve a route yet.
<!-- source: internal/component/gtsm/doctor.go -- CodeDoctorKernelState, SetConfigPeers, kernelStateDoctorCheck, checkKernelState, peersFromConfigTree, installedStateDiagnosticsForInstances, unnamedLinkDiagnosticInInstance, unnamedRangeLinkDiagnosticInInstance, unsettledDiagnostics, earlierRunDiagnostics, leftStateDiagnostic, queuedDiagnostic, resolvableRouteDiagnostics -->
<!-- source: internal/component/gtsm/doctor_route.go -- routeGetCommandInInstance, routeShowCommandInTable, routeRefusalInInstance, refusedRouteDiagnosticInInstance, failedMoveDiagnosticInInstance -->
<!-- test: internal/component/gtsm/doctor_route_linux_test.go TestGTSMDoctorReportsARouteThatWasNotRenewed, TestGTSMDoctorCommandsForALinkLocalPeer, TestGTSMDoctorNamesTheEffectOfEachMissingHalf -->
<!-- test: internal/component/gtsm/route_settle_linux_test.go TestGTSMDoctorNamesWhyThePeerHasNoRoute -->
<!-- test: internal/component/gtsm/restart_no_help_test.go TestGTSMDoctorAdvisesNoRestartForATableTheBackendLeaves -->
<!-- test: internal/component/gtsm/earlier_run_test.go TestGTSMDoctorReportsWhatARemovedBGPLeft -->
<!-- test: internal/component/gtsm/queued_reason_test.go TestQueuedTextsNameTheReason -->
<!-- source: internal/component/gtsm/register_doctor_codes.go -- doctorDiagnosticCodes, init -->
