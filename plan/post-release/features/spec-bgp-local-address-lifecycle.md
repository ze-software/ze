# Spec: bgp-local-address-lifecycle

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P2 |
| Subsystem | bgp |
| Release reason | New behaviour that Thomas ruled on 2026-12-24. The VPP withdrawal and BGP in a network instance need it, and both come after the first release |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A BGP peer can name the address its session uses on this router (`connection local ip`). Today an operator can delete that address from its interface while the peer still names it, and Ze finds the problem too late. It stops the session and removes the address first. A peer that only connects (`accept false`) then tries again and again from an address the router does not have. A peer that also listens cannot open its listener, so the commit fails there, after the session was cut.

Thomas ruled two things on 2026-12-24 (`docs/architecture/bgp/interface-event-reactions.md`, "Design decisions"):

1. A commit that removes an address BGP uses is refused. When the address goes away in another way, Ze handles it, on every backend.
2. The loss of its local address does not stop an established session. When the session leaves Established while the address is gone, the peer is dormant and Ze does not try to establish it. When the address is there again, Ze brings the peer back with no operator.

This spec defines both for the default network instance: which configuration values use an address, what "the router has the address" means, which commits are refused and with what text, and how a dormant peer sleeps, wakes and is reported. A commit that moves an address goes on as today: it stops the sessions bound to the address and starts them after the move. Each rule is written for one network instance, so that child 4e-2 of `spec-vrf-4-protocols-and-services.md` can apply it to a named one.

Two specs wait for it: `spec-vpp-failure-lifecycle.md` (the withdrawal of addresses when VPP fails) and child 4e-2 (contract K-19 points 4 to 8, K-20, AC-32, AC-40, P-17).

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/bgp/interface-event-reactions.md` - the address watch, the listener that waits, and Thomas's two rulings
  → Decision: the two rows of 2026-12-24 are the requirement of this spec
  → Constraint: the kernel's answer to a bind decides that no device holds an address
- [ ] `docs/architecture/config/apply-ordering.md` - which operations a commit makes when an address is disturbed
  → Decision: Thomas's requirement of 2026-09-11: a session stops before its address moves and starts after it. This spec keeps it
  → Constraint: the core computes the disturbed addresses, and each binder decides what it does about them
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - the run loop, the states and the reasons of a peer
  → Decision: a peer that waits for its filter data sits in `idle-hold` with a reason; a dormant peer uses the same state
- [ ] `docs/architecture/bgp/filter-irr.md` - the hold before a start that this spec copies
  → Constraint: the end of the wait starts the session at once, with no backoff
- [ ] `docs/architecture/config/transaction-protocol.md` - why a reload runs
  → Constraint: a reload that brings an earlier configuration back carries its cause
- [ ] `docs/guide/config-reload.md` - what the operator is told today
  → Constraint: its text about a moved address is false today and is corrected here

### RFC Summaries
- [ ] `standards/rfc/short/rfc4271.md` - the finite state machine
  → Constraint: a dormant peer is in Idle. Section 8.2.2 says that in Idle the FSM "refuses all incoming BGP connections for this peer" and allocates no resources. It leaves Idle on ManualStart or AutomaticStart, and Section 8.1.2 makes AutomaticStart optional. Ze withholds AutomaticStart while the address is absent
- [ ] `standards/rfc/short/rfc4486.md` - the subcodes of a Cease
  → Constraint: `[RFC4486-4-5]`: a connection that Ze accepts and then refuses SHOULD get Cease, Connection Rejected
- [ ] `standards/rfc/short/rfc4724.md` - graceful restart
  → Constraint: `[RFC4724-4.2-7]`: stale routes go when the session is not back within the Restart Time. A dormant peer gets no longer time
- [ ] `standards/rfc/short/rfc2545.md` - the link-local next hop
  → Constraint: `session link-local` is a next hop and not a session endpoint, so its loss does not make a peer dormant

**Key insights:** (minimal context to resume after compaction)
- The commit check has its seam already: `RegisterCandidateVerifier` gives the running and the new configuration, on every path that commits.
- "Has the address" has two meanings. At commit it is what the configuration gives an interface. At run time it is what the kernel lets Ze bind.
- The gate for a dormant peer goes in `Peer.run`, beside `awaitFilterData`, before `runOnce`. A strict BFD client is made in `runOnce`, so it never starts for a dormant peer.
- A commit that moves or re-prefixes an address stops the sessions bound to it and starts them again. That is Thomas's requirement of 2026-09-11, and this spec keeps it. `docs/guide/config-reload.md` says today that it does not happen.
- An address that a commit moves is not an address that is lost. The ruling of 2026-12-24 is about the lost one.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/component/bgp/reactor/reactor_address_watch.go` - one worker re-reads the address table on each signal, compares it with what it applied, and calls the removal and arrival handlers. Linux only
- [ ] `internal/component/bgp/reactor/reactor_iface.go` - a removed address closes its listeners and stops no session; an address that arrives opens them again
- [ ] `internal/component/bgp/reactor/listen_wait.go` - a listener whose address is owed or in duplicate address detection waits; for any other absent address the refusal stands
- [ ] `internal/component/bgp/reactor/peer_run.go` - the loop: administrative hold, filter data, one session, then a delay of 5 s that grows to 60 s
- [ ] `internal/component/bgp/reactor/peer_readiness.go` - the hold before a start, its 10 s question, its warning after one minute, its gauge
- [ ] `internal/component/bgp/reactor/peer_reason.go` - the order in which one reason is chosen for a peer
- [ ] `internal/component/bgp/reactor/session.go` - an outgoing connection binds the configured local address, zone included
- [ ] `internal/component/bgp/reactor/reactor_connection.go` - gives an accepted connection to a peer. `peerForListener` finds the peer by the remote address, and refuses the connection when it arrived on another local address or port than the one the peer names
- [ ] `internal/component/bgp/reactor/inbound_refusal_diagnostic.go` - `refuseInbound` closes a refused connection and warns with `doctor-bgp-inbound-refused`. For another local address it sends no NOTIFICATION
- [ ] `internal/component/bgp/reactor/peer_admin.go` - a peer that is held down answers a connection with Cease, Connection Rejected (`refuseHeldInbound`)
- [ ] `internal/component/bgp/config/loader_create.go` - a configured daemon opens no listener for all addresses, so each connection arrives on the listener of a peer or a group
- [ ] `internal/component/bgp/config/register_interface_use.go` - the list of BGP values that name a local address
- [ ] `internal/component/bgp/plugin/operation.go` - `peerBindingDisturbed` stops and starts a peer when its address is disturbed, and a peer with no address or `auto` when any address is
- [ ] `internal/component/config/plugin_verify.go` - candidate verifiers receive the previous and the new configuration; the previous one is nil when a single file is judged
- [ ] `internal/component/plugin/server/reload.go` - runs the candidate verifiers with the running tree, and knows when a reload brings an earlier configuration back
- [ ] `internal/component/config/transaction/reload_origin.go` - the cause of a reload: it applies, reverts a trial, or undoes a rejected reload
- [ ] `internal/core/networkinstance/interface_use.go` - which interfaces of one configuration hold an address, for each instance. It reads the `address` leaves of the units only, so it does not see a VRRP `virtual-address`
- [ ] `internal/plugins/vrrp/register_interface_use.go` - VRRP registers the interface of each group from `init`, with the config path of the group. It says nothing about the addresses of the group
- [ ] `internal/component/bgp/reactor/reactor_peers.go` - a peer that listens and is added while Ze runs opens its listener at once. A refused listener takes the peer out again and fails the reload

**Behavior to preserve:** (unless the user explicitly said to change it)
- An address that leaves the kernel closes its listeners and ends no established session. Its return opens the listeners.
- The start and the reload refuse a listen address that nothing will bring (`listen_wait.go`). The commit check of this spec comes before it and has the better text.
- `ze config validate <file>` judges one file. It has no running configuration to compare with.
- A peer whose own settings change, its local address included, is stopped and started as today, in the order the operation graph gives.
- A commit that moves an address, or changes its prefix length, stops the sessions bound to it before the address leaves and starts them after it is there. A peer with `auto` or no local address is stopped and started when a commit moves or deletes any address (`peerBindingDisturbed`). Choices C-2 and C-4 ask Thomas whether this stays.
- `filter-data-wait`, its text, its interval and its gauge.
- A connection that a neighbor opens to another local address than the one its peer names is refused, with the warning `doctor-bgp-inbound-refused`. A peer that names no address, or `auto`, takes a connection on each address where Ze listens.

**Behavior to change:** (only what the user asked for)
- A commit that removes an address a BGP value of the new configuration still names is refused.
- A peer whose local address is absent does not dial. It is dormant, and it comes back when the address does.
- Three refusals of an accepted connection say why to the neighbor: Cease, Connection Rejected. They are a connection to another local address or port than the peer names, a connection on a port whose socket does not hold the peer's password, and a connection from an address that no peer and no group answers. Today Ze closes them with no message, and RFC 4486 Section 4 says that a speaker SHOULD send this one.

### What FRR and BIRD do

Source: the rows of 2026-12-24 in the `## Facts` section of `docs/architecture/bgp/interface-event-reactions.md`, which name the file and the function of each. They were read in the source of FRR 10.7.1 and BIRD 3.4.1, and nothing was run.

"Direct" and "multihop" are the two modes of a BIRD peer.

| Situation | FRR 10.7.1 | BIRD 3.4.1 | Ze, by this spec |
|-----------|------------|------------|------------------|
| A peer starts and its local address is absent | tries again and again. The bind fails before any packet. The state is Active, and the delay grows from 30 s to 120 s | multihop: tries again about every 5 s, in Active. Direct: waits in Idle while no connected subnet holds the neighbor | waits in Idle with the reason `address-wait`, and tries nothing |
| The address goes under an established session | the session stays until TCP or the hold timer ends it. It ends at once only with `ttl-security hops 1` or fast convergence, when the route to the neighbor goes too | direct: ends at once with a Cease when the neighbor is in no connected subnet any more. Multihop and iBGP: stays | the session stays until TCP or the hold timer ends it |
| The address moves to another interface, or gets another prefix length | no restart by default | multihop: no restart. Direct: normally a restart | a restart, as today (open question C-2) |
| What brings the peer back | the route to the neighbor, or else only the timer, up to 120 s | direct: the event of the interface or the address. Multihop: only the timer | the address watch, or else a question every 10 s |
| A commit removes the address | not refused | BIRD configures no addresses, so the question does not arise | refused |
| The peer names no local address | no code follows the address the kernel chose | no code follows the address the kernel chose | a commit that moves or deletes any address restarts the session, as today (open question C-4). A loss with no commit stops nothing |

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Check of a change from one configuration to the next | `internal/component/config/plugin_verify.go` `RegisterCandidateVerifier`, `RunCandidateVerifiers` | Runs each registered check on the running and the new configuration, in the editor, the API commit, the daemon reload and the verify-only reload | extends: BGP registers one check |
| List of BGP values that name a local address | `internal/component/bgp/config/register_interface_use.go` `localAddressValues` | Names the local address of peers, groups and grouped peers, their `link-local`, and the `next-hop` of an aggregate | extends: the check reads this list, less the unspecified addresses |
| Interfaces that hold an address in a configuration | `internal/core/networkinstance/interface_use.go` `ValidateInterfaceUses`, `addressHolders`, `unitAddresses` | Judges one configuration, for each network instance. A disabled interface or unit holds nothing in the default instance, and still counts in a named one | extends: a new function answers the addresses of one instance, from the same code. A disabled interface gives none in any instance. It also reads the addresses that a feature registered (next row) |
| Registration of what a feature's configuration says about interfaces | `internal/core/networkinstance/interface_use.go` `RegisterInterfaceUse`; `internal/plugins/vrrp/register_interface_use.go` `interfaceUseValues` | A feature registers from `init` a function that reads a whole configuration and answers the interfaces or addresses it USES, each with its config path. VRRP registers the interface of each group | extends: this is the mechanism for VRRP. The registry takes a second kind of statement, the addresses that a feature's configuration GIVES the router, each with its interface and its config path. VRRP states its `virtual-address` values there, in the file that registers its groups today. BGP and the config engine name no feature, and a build without VRRP registers nothing |
| Addresses that a feature puts on an interface at run time | `internal/component/iface/address_owner.go` `RegisterOwnedAddresses` | Holds what a plugin asked the interface component to install now. VRRP fills it when the router becomes master | does not apply: its answer changes with the VRRP state and cannot be asked of two configurations |
| Address on its way, which the listener check asks | `internal/core/network/address_owed.go` `RegisterAddressOwed` | Answers at run time whether the interface component still owes an address | does not apply: it knows no VRRP address and takes no configuration |
| Cause of a reload | `internal/component/config/transaction/reload_origin.go` `ReloadOrigin` | Tells a commit from a return that Ze makes itself | extends: a return is not compared with the configuration it replaces |
| Listener that waits for its address | `internal/component/bgp/reactor/listen_wait.go` `listenerWaitFor`; `internal/core/network/address_owed.go` `AddressOwed` | Waits for an owed address or the end of detection, by the kernel's answer `EADDRNOTAVAIL` | does not apply to the peer: it answers for a listener. The peer uses the same kernel answer |
| Address watch | `internal/component/bgp/reactor/reactor_address_watch.go` `addressSync` | Opens and closes listeners, publishes link scopes | extends: at the end of each pass it wakes each peer that is not Established |
| Hold before a start | `internal/component/bgp/reactor/peer_readiness.go` `awaitFilterData`; `peer_run.go` `run` | Keeps a peer in `idle-hold` until its filter has data | extends: a second question in the same place, with the same wait and its own reason |
| Reason of a state | `internal/component/bgp/reactor/peer_reason.go` `stateReasonLocked`; `internal/component/plugin/types_bgp.go` `PeerStateReason` | One reason for each peer, in a fixed order | extends: the value `address-wait` |
| Administrative stop and start | `internal/component/bgp/reactor/peer_admin.go` `Disable`, `Enable` | Holds a peer and wakes its loop | extends: `Enable` makes a dormant peer ask again |
| Check of the local address of an accepted connection | `internal/component/bgp/reactor/reactor_connection.go` `peerForListener`; `inbound_refusal_diagnostic.go` `refuseInbound`, `inboundRefusedLocalAddress` | Refuses a connection that arrived on another local address or port than the peer names, warns, and closes it with no NOTIFICATION | extends: the decision and the warning stay, for a dormant peer too. The neighbor also gets Cease, Connection Rejected |
| Check of the port a password was set on | `internal/component/bgp/reactor/peer_replacement_password.go` `passwordOnAnotherPort` | Refuses a connection accepted on a port whose socket does not hold the peer's TCP-MD5 password. It answers the same outcome, `inboundRefusedLocalAddress` | extends: it shares the outcome, so its neighbor gets the same Cease |
| Connection from an unknown address | `internal/component/bgp/reactor/inbound_refusal_diagnostic.go` `refuseInbound`, `reportUnknownInbound`, `inboundRefusedNoPeer` | Closes it with no NOTIFICATION, and warns at most once a minute for all of them | extends: the warning and its limit stay. The sender gets the same Cease |
| Writer of that Cease | `internal/component/bgp/reactor/peer_admin.go` `rejectInboundConnection` | Writes Cease, Connection Rejected with a time limit, and closes | extends: the refusals above call it. Each has its own goroutine and an empty send buffer, so the write holds up nothing |
| Connection kept for the next session | `internal/component/bgp/reactor/peer_connection.go` `setInboundConnection` | Keeps a connection that arrives while the peer has no session, and wakes the run loop | extends: a connection on the peer's own address makes a dormant peer ask the kernel at once |
| Disturbed addresses of a commit | `internal/component/config/transaction/operation.go` `DisturbedAddresses`; `internal/component/bgp/plugin/operation.go` `peerBindingDisturbed` | Stops and starts each peer bound to a disturbed address | does not change: this is Thomas's requirement of 2026-09-11 at work. Choices C-2 and C-4 ask whether it stays |
| Lockout check of a commit | `internal/core/sourceaccess/commit_check.go` `RegisterCommitCheck` | Stops a commit that would lock its own session out | does not apply: it is skipped for a confirmed commit and for the local console, and it judges management access |
| Risk warnings of a BGP commit | `internal/component/bgp/plugin/verify_risk.go` | Warns when a commit touches the session that carries the management connection | does not apply: it warns and does not refuse, and it judges another question |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | The commit check is this row. The dormant peer handles every other loss, on every backend |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established" | agrees | No path of this design stops an established session for an address that is lost. An ordered move is another case (choice C-2). The gate and the wake are the rest of the row |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | A dormant peer waits for an address, and no route is dampened |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Re-advertisement is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the" | agrees | Re-advertisement is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | The wake comes after that publication, in the same pass |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | derived standard | "[RFC4271-8.2.1-1] [MUST] BGP MUST maintain a separate FSM for each configured peer (§8.2.1)" | agrees | A dormant peer keeps its own FSM, in Idle, and holds back no other peer |
| `standards/rfc/short/draft-ietf-idr-bgp-bfd-strict-mode.md` | Compliance Checklist | derived standard | "[DRAFT-IETF-IDR-BGP-BFD-STRICT-MODE-10-2] [MUST NOT] That is, BFD hold-down procedures MUST NOT prevent BGP from establishing a connection with the remote BGP speaker. (§10)" | agrees | The gate holds a peer for its missing address. BFD hold-down has no part in it, and it runs as today once the peer starts |
| `standards/rfc/short/rfc4486.md` | Compliance Checklist | derived standard | "[RFC4486-4-5] [SHOULD] If a BGP speaker decides to disallow a BGP connection (e.g., the peer is not configured locally) after the speaker accepts a transport protocol connection, then the BGP speaker SHOULD send a NOTIFICATION message with the Error Code Cease and the Error Subcode "Connection Rejected" (§4)" | agrees | The refusals for the local address, for the port of a password and for an unknown sender all send this message. There is no split between a configured peer and an unknown one: the example of the RFC is a peer that is not configured locally, and no reason was found to treat it in another way |
| `docs/architecture/core-design.md` | Facts | what the kernel answers | "Linux v7.3 refuses with `EADDRNOTAVAIL` to bind a TCP or UDP socket to a unicast address, IPv4 or IPv6, that the host does not hold. Three settings lift the refusal: the sysctl `ip_nonlocal_bind` of the address family, and the socket options for a free bind and for a transparent socket." | agrees | The probe reads this answer. Ze sets neither socket option for BGP. With the sysctl the peer dials, as today (R-2) |
| `docs/architecture/iface/management.md` | Facts | what the kernel does | "When an interface joins a VRF, Linux v7.3 moves the local and connected routes of its addresses to the VRF table and drops every other route over the interface. Its global IPv6 addresses are lost when it goes down, unless `keep_addr_on_down` is set." | agrees | The source of "IPv6 leaves an interface that is down" in "What the router has the address means". For IPv4 no page has a source, so it is assumption A-7 |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | FRR, start without the address | "When the configured local address of a peer is absent, FRR 10.7.1 tries to connect again and again. The bind of the local address fails before any packet leaves, the state is Active, and the wait between two tries doubles from 30 s to 120 s." | agrees | Ze differs by the ruling: a dormant peer tries nothing. The guide tells the operator |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | BIRD, start without the address | "When the configured local address of a peer is absent, BIRD 3.4.1 in multihop mode tries again about every 5 s and is in Active. A direct peer stays in Idle while no connected subnet holds the neighbor." | agrees | The dormant peer is nearest to the direct one |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | FRR, address removed | "When the local address of an established session is removed, FRR 10.7.1 keeps the session until TCP or the hold timer ends it, for a single-hop eBGP peer too. It ends the session at once only with `ttl-security hops 1` or fast convergence, when the route to the neighbor goes too." | agrees | Ze does the same, by the ruling |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | BIRD, address removed | "When an address is removed and the neighbor of a direct peer is in no connected subnet any more, BIRD 3.4.1 stops the session at once with a Cease. It keeps the session of a multihop peer and of an iBGP peer." | agrees | Ze keeps every session, by the ruling. The guide tells the operator |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | FRR, moved address | "When the local address of a session moves to another interface, or gets another prefix length, FRR 10.7.1 does not restart the session by default." | agrees | Ze restarts it, by Thomas's requirement of 2026-09-11. Choice C-2 shows him this fact |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | BIRD, moved address | "When the local address of a session moves to another interface, or gets another prefix length, BIRD 3.4.1 does not restart a multihop session, and normally restarts a direct one." | agrees | As the row above |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | FRR, what wakes a peer | "What makes FRR 10.7.1 try a peer again whose local address was absent is a change of the route to the neighbor, or else the connect timer alone." | agrees | Ze wakes on the address itself |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | BIRD, what wakes a peer | "What makes BIRD 3.4.1 try a peer again whose local address was absent is the event of the address or of the interface for a direct peer, and the timer alone for a multihop peer." | agrees | The wake is that of a direct peer, for every peer |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | FRR, a commit that removes the address | "FRR 10.7.1 refuses no configuration change because it removes an address that a BGP peer uses." | agrees | Ze refuses it, by the ruling. The guide tells the operator |
| `docs/architecture/bgp/interface-event-reactions.md` | Facts | no local address configured | "For a peer with no configured local address, neither FRR 10.7.1 nor BIRD 3.4.1 follows the address that the kernel chose for the session: no code reacts to the loss of that address as such." | agrees | Choice C-4 shows Thomas this fact |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | the `// Design:` page of `operation.go` | "A commit that disturbs an address stops the BGP sessions bound to it before the address leaves the host and starts them after it arrives." | agrees | Unchanged. For an address that a commit deletes, the check refuses the commit first when a BGP value names it |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | the `// Design:` page of `operation.go` | "A peer whose source address the kernel picks is stopped too." | agrees | Unchanged |
| `docs/architecture/config/apply-ordering.md` | When a binder is disturbed | the `// Design:` page of `operation.go` | "Apply. Stop the binder, then start it" | agrees | Unchanged |
| `docs/architecture/config/apply-ordering.md` | The requirement | Thomas's requirement of 2026-09-11 | "if an IP is deleted to move, the move require BGP for the peer to be stopped, then the move then readded." | agrees | Kept. His ruling of 2026-12-24 is about an address that is lost, not about an ordered move. Choice C-2 asks him whether it changes this |
| `docs/architecture/config/apply-ordering.md` | The requirement | Thomas's requirement of 2026-09-11 | "If it is not easy to establish what action will lead to what, be safe and deconf/reconf" | agrees | Kept for a peer with `auto` or no local address. Choice C-4 asks him whether it stays |
| `docs/architecture/config/apply-ordering.md` | The five phases | the design of that requirement | "Stop the binders whose bound address is DISTURBED." | agrees | The five phases are unchanged. A dormant peer only waits inside phase 5 |
| `docs/architecture/config/apply-ordering.md` | The fail-safe default | the design of that requirement | "Where the core cannot establish whether a binding context still means what it meant, it treats the binder as disturbed." | agrees | Unchanged |
| `docs/architecture/core-design.md` | 14. Interface Management | a page this spec corrects | "draining sessions when addresses disappear" | departs | When an address is lost with no commit, the code drains nothing, and the ruling of 2026-12-24 forbids it. Only a commit stops a session for its address |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits. Apply interfaces, then SSH, then eligible routing changes by configured RIB distance. Measure one second between the beginnings of successive protocol applies." | agrees | Unchanged, with its "It forbids" cell: no stop needed before an address move is skipped. `plan/records/ruling-essential-services-hold-boot.md` says the same: "Preserve the stop and removal steps for address moves." |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The order of a boot is unchanged. A peer that starts before its address waits |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order of configured `rib distance`" | agrees | Unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming" | agrees | Unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | Unchanged. The gate acts inside one peer |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence by" | agrees | Unchanged |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until its list" | agrees | That hold stays, and a dormant peer asks the address question first |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval." | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts." | agrees | A start has no previous configuration, so the new check never runs there. An absent address holds one peer |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a" | agrees | The new check adds no refusal at start |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration" | agrees | A start from an earlier configuration is not compared with another one, so this check does not refuse it |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a" | agrees | One dormant peer is reported for itself and holds no other peer |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition" | agrees | A changed definition restarts as today. A moved address restarts the peers bound to it, and no other peer |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the" | agrees | The wake uses the same published peer list and takes no reactor lock |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under" | agrees | The gate acts when no session exists and writes to none |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only" | agrees | The check judges addresses in the configuration, the same on each data plane |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon" | agrees | Concerns data-plane mismatches |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Firewall, untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | Next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | A next hop in a policy may be the address of another router, so the check does not read it |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No chain member is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall, untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No command and no permission is added |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents" | agrees | Untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route (`policy route`) left out" | agrees | Untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts" | agrees | The offline parse is untouched, and the new check stays silent there |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled and" | agrees | The reason text of the YANG module changes, and the generated file follows by its generator |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first" | agrees | The generated cache is not committed by hand |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | The BFD settings stay as they are |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | The BFD grammar stays as it is |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked" | agrees | Source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and" | agrees | Source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of" | agrees | `connection local ip` is one address and takes no group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any address list and" | agrees | Address lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "A deny, drop or reject rule whose own address list is" | agrees | Address lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a" | agrees | Address lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the" | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | Address groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the" | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | Source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | That check stays separate. A confirmed commit is judged by the new check too |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks before setting any expansion" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among `cidr`" | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group `url` accepts HTTP and HTTPS without a scheme" | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "through `policy-address-pair-group`" | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded where they add" | agrees | Groups are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two" | agrees | The reason text lives in the one shared grouping |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS in firewall and policy routing" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | The source address of an RPKI or BMP server is no holder in this check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server." | agrees | No server is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address" | agrees | IPsec is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | Untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration" | agrees | Untouched |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No UPDATE changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`)" | agrees | No UPDATE changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer" | agrees | Route refusals are untouched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The RIB is untouched |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without" | agrees | Next-hop resolution is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | That commit runs the same candidate checks and is refused with the same text |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "modifies an existing config line" | agrees | Display is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration" | agrees | The bus is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant replaces the" | agrees | The bus is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address a participant." | agrees | The bus is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | The bus is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in" | agrees | The bus is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | The bus is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | Display is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that" | agrees | Untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on" | agrees | Untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | Untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | Untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | Untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject, `show bgp peer`, singular" | agrees | The new reason is a value of a field this command already answers |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "`show bgp peer` answers the peer rows themselves, a list, not" | agrees | The shape is unchanged |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary" | agrees | The shape is unchanged |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each" | agrees | The cell reads `idle (address-wait)`, the form the row sets |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "as the peer rows do under the second 2026-12-14 row above" | agrees | A dormant peer adds a transition to `idle`, in the form the history has |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "MTU, MAC address, and interface/IP migration are" | agrees | An address moves by a commit, and the check judges that commit |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | A shell command is no commit. What it takes away is handled by the dormant peer |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart" | agrees | Untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar" | agrees | Rendering is untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into" | agrees | No command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree." | agrees | No subject is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects." | agrees | No pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally." | agrees | The new reason is shorter than `filter-data-wait` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in" | agrees | No map is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "field names across all five `show bgp` peer-row" | agrees | No field is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | No route payload changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "keys declares one default selector" | agrees | No selector is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar, and after" | agrees | No grammar is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each of its" | agrees | No key is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "On `show bgp` and `show bgp rib`, whose" | agrees | No key is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility to its" | agrees | A value is added and none is renamed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | No view is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child" | agrees | Untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after `show bgp rib` is an IP" | agrees | Untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data, in" | agrees | Untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading is" | agrees | No key and no heading is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`." | agrees | Selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter" | agrees | Selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "select the peer named `as65001`" | agrees | Selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, `name` selects a configured name only." | agrees | Selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | That commit concerns routes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "A BGP configuration where the address of a single peer is" | agrees | Remote addresses are untouched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and a dynamic" | agrees | Untouched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a" | agrees | No syntax is added |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its" | agrees | No syntax is added |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a" | agrees | No hint rule changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry" | agrees | Keys are untouched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "`ze config edit -f` refuses a config name the folder's store" | agrees | Untouched |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN OTC at" | agrees | Roles are untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the" | agrees | Untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | The bridge reads the reason as text and shows the new value |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the" | agrees | Untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB, and" | agrees | Untouched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | Untouched |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering is handled as" | agrees | Untouched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | A dormant peer changes no timer: retained routes go when their time ends |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement of a route whose received" | agrees | Untouched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities" | agrees | Untouched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable, precedence is strictly" | agrees | No environment variable is added |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks rather than being" | agrees | No setting is added |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "The precedence order in the first 2026-12-24 row above is superseded" | agrees | No setting is added |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | No variable is added |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Untouched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under" | agrees | Untouched |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "`system { log { syslog { ... } } }` supports" | agrees | Untouched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities" | agrees | The new scenario needs addresses on a link and no more |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has" | agrees | Untouched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | Untouched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based" | agrees | The RIB is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing" | agrees | A restore that Ze makes is never refused by the new check |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its" | agrees | Untouched |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | Untouched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | No command is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | Untouched |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "key that declares a value check completes" | agrees | No key is added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh." | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | The probe binds port 0 and needs no privilege |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Installation is untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service unit emits" | agrees | Installation is untouched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Untouched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Untouched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML" | agrees | Untouched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | Untouched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI" | agrees | Untouched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Untouched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS" | agrees | Its access rules are untouched, and it gets no new field |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest" | agrees | Untouched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener" | agrees | Untouched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device" | agrees | A commit for an offline device has no running configuration to compare with. The device judges it when it applies it |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "Replace `firewall domain-group` with an address group" | agrees | Untouched |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups from" | agrees | Untouched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default" | agrees | Untouched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | Untouched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "MTU, MAC address, and interface/IP migration are declarative" | agrees | An address moves by one commit, and that commit is accepted |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | Untouched |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that has never connected" | agrees | Untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes" | agrees | Untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | Untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | Untouched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | Untouched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze" | agrees | Untouched |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry." | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share its learned" | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address on each successful" | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables`" | agrees | Untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall" | agrees | Untouched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Untouched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | The check lives under `ze_bgp` like its package |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | A build without BGP has no holder and no check |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A commit: the running configuration tree and the new one, as the candidate verifiers receive them.
- A change of the host's addresses: a kernel notice that the address watch turns into one new reading of the address table.
- The start of a session: a peer's run loop before each attempt.

### Transformation Path

**The commit check**

1. The editor, an API commit or a reload calls `RunCandidateVerifiers` with the running and the new tree.
2. The BGP check collects from the NEW tree each value that uses an address (`localAddressValues`), with the text that names its owner.
3. The core package `networkinstance` answers, for one instance and one tree, which address is on which interface. It is asked for both trees. Its answer has the addresses of the interface units, and the addresses that a feature's configuration gives, which the feature registered. VRRP registers its `virtual-address` values.
4. A value is a problem when the running tree gave its address to the instance and the new one does not.
5. All problems of one commit are returned together. The commit is refused and nothing is applied.
6. When the running tree is absent, or when the reload brings an earlier configuration back, there is nothing to compare and the check answers nothing.

A return that Ze makes itself is never refused by this check. These are all of them:

| Return | Why the check does not refuse it |
|--------|----------------------------------|
| The window of a confirmed commit ends and nobody confirmed | the reload carries the cause `revert`, and the verifiers then get no previous tree |
| The operator aborts a confirmed commit | the same reload, with the same cause |
| Ze undoes a reload that was applied and then failed, at once or when it tries the undo again later | the cause is `rejected`, and the undo runs no candidate verifier |
| The daemon stopped inside the window of a confirmed commit, and its next start brings the earlier configuration back | a start has no running configuration to compare with |
| A start refuses the stored configuration and runs the last one that ran | the same |

A `rollback <n>` is not in this list: the operator chooses the revision, and the `commit` after it is judged like each other commit (choice C-3).

**What the listener rule does with a return**

Another rule can still refuse a return. A return that deletes an address stops each peer that names it and starts it again, as today. When such a peer listens, it opens its listener as it starts, and `listen_wait.go` refuses an address that no interface has and that nothing will bring.

| Question | Answer |
|----------|--------|
| When it happens | the earlier configuration names an address that no interface has in it. It ran because the address came from elsewhere, for example from a DHCP lease. The trial then put the address on an interface, and the lease is gone when the return runs |
| What the operator sees | the refusal of the listener, with the address, the port, the peer, the cause and the fix, as for each listener today |
| After a confirmed commit | the return failed, so its window stays open. Ze tries again up to eight times in about two minutes, and logs each failure. After that the operator accepts, aborts again, or restarts the daemon |
| After a rejected reload | the undo stays pending, and Ze tries it again before the next reload |
| A peer that does not listen (`accept false`) | the return succeeds, and the peer is dormant |
| A peer whose address the return does not touch | nothing: it is not started again |

This spec does not change that rule. Choice C-5 names the work that would.

**The dormant peer**

1. The run loop asks, after the administrative hold and before the filter data: can the kernel bind this peer's local address?
2. The question is a bind of a TCP socket to the address, zone included, and port 0. The socket is closed at once. It never listens.
3. The kernel's answer `EADDRNOTAVAIL`, or a zone that names no device, means that the router does not have the address. Every other answer lets the peer start, so an unrelated fault keeps its own report.
4. With no address the peer goes to `idle-hold` with the reason `address-wait`. The FSM is in Idle.
5. At the end of each pass of the address watch, after the listeners are open and the link scopes are published, each peer that is not Established is told to ask again. A dormant peer also asks by itself every 10 s.
6. The first positive answer starts the session at once, and the retry delay is back at its shortest.

**A connection that the neighbor opens to a dormant peer**

| The connection arrives on | What Ze does |
|---------------------------|--------------|
| another local address, where Ze listens for another peer or group | `peerForListener` refuses it, as today for each peer that names a local address, dormant or not. Ze sends Cease, Connection Rejected, closes the connection and warns with `doctor-bgp-inbound-refused`. The peer stays dormant. RFC 4271 Section 8.2.2 agrees: in Idle the FSM refuses all incoming connections for the peer |
| another local address, where Ze does not listen | the kernel refuses it, and Ze sees nothing |
| the peer's own local address | the address is back, and the wake of the watch did not come yet. The peer asks the kernel at once, starts, and takes this connection. If the address is gone again, Ze closes the connection and the peer stays dormant |

Two refusals that need no dormant peer get the same Cease, because they are the same case for the neighbor: a connection that Ze accepted and then disallows.

| The connection | What Ze does |
|----------------|--------------|
| arrives on a port whose socket does not hold the password of the peer (`passwordOnAnotherPort`) | the outcome is the one of another local address, so Cease, Connection Rejected and the warning are the same |
| comes from an address that no peer and no group answers | Cease, Connection Rejected. The warning and its limit of one a minute stay as today |

A peer that names no address, or `auto`, takes a connection on each address where Ze listens, as today. Such a peer is never dormant. A listener with its own port and one single peer gives each connection to that peer, as today (`listenerPeerKey`).

### What uses an address

| Value | Uses an address | Its loss makes a peer dormant |
|-------|-----------------|-------------------------------|
| `connection local ip` of a peer, on the peer or from its group | yes | yes |
| `connection local ip` of a group no peer takes it from | yes: the next peer of the group would take it | no peer has it |
| `connection local ip` of a dynamic group | yes | no: no peer exists before a neighbor connects. Its listener closes, and the address watch opens it again |
| `session link-local` of a peer or a group | yes (choice C-1) | no: it is a next hop, and the session does not use it |
| `next-hop` of an aggregate | yes (choice C-1) | no: no session uses it |
| `auto`, no value, `0.0.0.0` or `::` | no | no: the kernel chooses the address |
| `source-address` of an RPKI or BMP server | no: that service names its own source, and it is no BGP peer | no |

A peer that is administratively disabled still uses its address: an `enable` with no commit would need it.

### What "the router has the address" means

| Case | In the commit check: the configuration gives the address to an enabled interface unit, or to the loopback, of the instance, or a feature registered it for such a unit | At run time: the kernel lets Ze bind it |
|------|---|---|
| Address written on an interface | yes | yes, once it is applied |
| `virtual-address` of a VRRP group | yes: VRRP registers it. A commit that deletes it, its group or its interface is refused | only while this router is the VRRP master. On a backup router the peer is dormant, and it starts when the router becomes master |
| Interface or unit disabled, or deleted | no, so the commit is refused | the kernel answers. An IPv4 address stays bindable on an interface that is down (assumption A-7). A global IPv6 address leaves it, unless `keep_addr_on_down` is set (`docs/architecture/iface/management.md`, "Facts") |
| Address from DHCP, PPP, PPPoE or IPv6 autoconfiguration | no configuration holds it, so its loss is never refused | yes while the lease or the session lasts |
| Link-local address the kernel makes | no configuration holds it, so its loss is never refused | yes while the device has it, with its zone |
| IPv6 address in duplicate address detection, or that failed it | the configuration gives it | no, until detection ends well. The watch wakes the peer then |
| Address that a plugin puts on an interface and that no feature registered, such as a fixed address of the plugin itself | no configuration holds it, so its loss is never refused | yes while it is there |
| `127.0.0.2` on the loopback, a routed local prefix, `ip_nonlocal_bind` | only what is written | yes: the kernel decides |
| Address moved to another network instance | lost for this instance, so the commit is refused | no, for a socket of this instance |

For a named instance both columns take the instance as a parameter. The run-time question is then asked on a socket bound to the VRF device. A named instance changes nothing else in this spec.

### When an address and a peer change

| What happens | Established session | Peer that is not Established |
|--------------|--------------------|------------------------------|
| A commit moves the address or changes its prefix length | is stopped before the address leaves and started after it is there, as today | is stopped and started too. While an IPv6 address is in detection the peer waits in `address-wait` |
| The address leaves the kernel with no commit | keeps running. The hold timer or TCP ends it when packets no longer pass | a peer that listens or waits for a retry goes to `address-wait`. No NOTIFICATION is sent, because there is no connection. A peer whose connection is already open finishes that attempt first |
| The address comes back | nothing changes | starts at once |
| The session ends while the address is gone | the peer becomes dormant | - |
| `disable` | ends as today | `operator-shutdown` replaces `address-wait` |
| `enable`, or `clear bgp peer` on a dormant peer | - | the peer asks again at once. With the address still gone it stays dormant and shows the reason. RFC 4271's ManualStart is accepted, and its connection could only fail |
| Graceful restart | the retained routes go when the Restart Time ends | dormancy adds no time |
| BFD, strict or not | a running BFD session goes down by its own timer, as today | no strict BFD client starts for a dormant peer |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP configuration ↔ core `networkinstance` | a function call with a tree and an instance name; the core imports no BGP code | Yes |
| VRRP configuration ↔ core `networkinstance` | a registration from `init`: a function that reads a tree and answers addresses with their interface and config path. The core imports no VRRP code | Yes |
| Editor, API and reload ↔ BGP check | the registry of candidate verifiers | Yes |
| Reload ↔ candidate verifiers | the cause of the reload in its context | Yes |
| Address watch ↔ peer loop | a wake with no data; the peer asks the kernel itself | Yes |

### Changed-Wire Census

**Search evidence:** searched `internal`, `cmd`, `pkg`, `test`, `docs`, `website` and `../wiki` for `StateReason`, `state-reason` and `filter-data-wait`. The positive control is the last value added, `filter-data-wait`: it is found in its writer (`types_bgp.go`), in the YANG text and in the pages that list the codes, and the display readers below carry it as text. The search for `DisturbedAddresses` finds the plugin decompose request; its format is unchanged.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `state-reason` | writer | `internal/component/bgp/reactor/peer_reason.go` `stateReasonLocked`, spelled by `internal/component/plugin/types_bgp.go` `PeerStateReason` | the text of each code is written in `types_bgp.go` | change: the value `address-wait` is added, no value changes |
| `state-reason` | writer | `internal/component/bgp/plugins/cmd/peer/session_facts.go` and `fields.go` | they copy the text of the reason into the answer | preserve: they name no code |
| `state-reason` | writer | `internal/component/config/yang/coreyang/ze-types.yang` leaf `state-reason` | a string with the codes in its description, so no enumeration refuses the new value | change: the description names the code, and the generated files follow |
| `state-reason` | reader | `internal/component/bgp/plugins/cmd/peer/state_cell.go` | builds `idle (<reason>)` from the text | preserve, with a test for the new value |
| `state-reason` | reader | `internal/component/cli/model_dashboard_render.go` | shows the text in the live dashboard | preserve, with a test for the new value |
| `state-reason` | reader | `internal/component/lg/handler_api.go` | passes the text to the looking glass | preserve |
| `state-reason` | reader | `internal/exabgp/bridge/bridge_show_neighbor.go` | passes the text to an ExaBGP script | preserve |
| `state-reason` | reader | a monitoring script outside the repository | the codes are listed on `docs/architecture/behavior/peer-lifecycle.md` | change: the page lists the new code |

### Integration Points
- `RegisterCandidateVerifier` - BGP registers its check in `init`, with the interface-use registration.
- `localAddressValues` - the one list of values. The check reads it, so a new BGP value that names an address enters both checks.
- `ReloadOriginFrom` - the reload passes no previous tree to the verifiers when the cause is a return.
- `addressSync.apply` - ends with the wake.
- `Peer.run` - one more question before a start.
- `RegisterInterfaceUse` and its registry - gets the second statement, the addresses a feature's configuration gives. VRRP makes it.
- `refuseInbound` - sends Cease, Connection Rejected for two more outcomes and for an unknown sender.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | the check uses the verifier registry; the wake goes through the address watch |
| No unintended coupling (components stay isolated) | Yes | core `networkinstance` learns no BGP name and no VRRP name; both import it already |
| No duplicated functionality (extends existing, does not recreate) | Yes | one list of values, one reader of configured addresses, one kind of hold |
| Zero-copy preserved where applicable (refs, not copies) | Yes | no message path is touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | the check registers itself. The reason joins the BGP enumeration that holds the others |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | the readers in the census carry the text and name no code. The only lists are the enumeration, its YANG text and the page |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Linux keeps an established TCP connection when its local address is removed, and the connection goes on when the address is back before the hold time ends. Only the ruling of 2026-12-24 needs it, for an address that is lost with no commit. A commit that moves an address stops the session itself | knowledge of the kernel. The `## Facts` rows on FRR and BIRD say that they keep such a session until TCP or the hold timer ends it, and nothing was run | the kernel ends the connection when the address goes. The session then leaves Established without Ze, and the peer is dormant and comes back with the address. Ze still stops nothing, so the ruling holds and no phase changes. The guide then says that the session ends when the address goes, and the main session tells Thomas | phase 2: `TestEstablishedTCPSurvivesAddressLoss` (Linux 7.4 netns on `claude`: PASS, 4.772s) | confirmed |
| A-2 | A bind to an absent address answers `EADDRNOTAVAIL`, for IPv4, IPv6 and an IPv6 address in detection | `docs/architecture/core-design.md`, "Facts", for an address no device has; `listen_wait.go` uses this answer for a listener today, detection included | the probe needs a second question | `TestLocalAddressPresentAnswers` (Linux 7.4 netns on `claude`: PASS) | confirmed |
| A-3 | A socket bound to a VRF device answers for that VRF, and an unbound socket refuses an address that only a VRF member has | knowledge of the kernel | 4e-2 has to define another question for a named instance | `TestLocalAddressPresentPerInstance` (Linux 7.4 netns on `claude`, v4 and v6: PASS) | confirmed |
| A-4 | Every commit path passes the running tree to the candidate verifiers | read: `validator.go` `ValidateTransition`, `api.go`, `reload.go`, `verify_only.go` | that path would accept the commit, and the reload would refuse it after | `test/reload/bgp-local-address-commit-refused.ci` (PASS, 9.2s) and `test/reload/bgp-local-address-sighup-refused.ci` (PASS) on real Linux QEMU guest | confirmed |
| A-5 | The other user of the verifiers, the VPP reference check, is right to skip its comparison for a return | read: `verifyVPPInterfaceRefs` compares deletions only when a previous tree exists, and judges the new tree always | the exemption moves into the BGP check, by the cause of the reload | `TestCandidateVerifiersOnReturnGetNoPrevious` (PASS) and `test/reload/bgp-local-address-abort-accepted.ci` (PASS) | confirmed |
| A-6 | An interface that changes its network instance may give no address notice for IPv4 | knowledge of the kernel | none: the question every 10 s covers it | `TestDormantPeerAsksWithoutWatch` (PASS) — 10 s polling timer wakes dormant peer without watch notice | confirmed |
| A-7 | An IPv4 address stays bindable on an interface that is down | knowledge of the kernel; no page states it. The IPv6 half has a source: `docs/architecture/iface/management.md`, "Facts" | a peer with an IPv4 address is dormant while its interface is down, like one with an IPv6 address. The peer asks the kernel in each case, so only the table of "What the router has the address means" changes | phase 2: `TestLocalAddressPresentOnDownInterface` (Linux 7.4 netns on `claude`, v4 and v6: PASS) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A peer stays dormant while the address is there | `doctor-bgp-peer-awaits-address` with an address that `show interface` lists | the peer asks the kernel itself every 10 s; a wake that is lost delays it by at most that time |
| R-2 | The probe answers wrongly for a kernel that allows any bind | `ip_nonlocal_bind` is set | the peer dials, as it does today |
| R-3 | A commit is refused that the operator needs in an emergency | a report of a refused commit | the text names a change that is accepted in the same commit; the interface can also be taken down with the shell command |
| R-4 | A commit moves an IPv6 address, and the peer is started while the address is still in detection | `address-wait` for some seconds after a move | the peer starts when detection ends. Today it dials, fails and waits for its retry |
| R-5 | Many dormant peers ask at once when an interface with their address returns | a burst of starts | the starts are those of a daemon start; the wake sends no packet itself |
| R-6 | The peer flaps when the address flaps | repeated transitions in the peer's history | each return starts one attempt, and the established session is not stopped by a loss |
| R-7 | A return fails on the listener rule ("What the listener rule does with a return"), and a configuration nobody accepted runs on | the failed return in the log and in the editor | the text of the refusal names the address and the peer. `TestReturnThatAddsPeerOnAbsentAddress` keeps this visible. Choice C-5 names the work that removes it |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A peer that should run stays down, or a valid commit is refused |
| How is it reverted? | One commit revert for each phase. No configuration changes its form |
| Who else touches this path? | `spec-vpp-failure-lifecycle.md`, `spec-vrf-4-protocols-and-services.md` (child 4e-2), and `spec-apply-refuses-to-destroy-live-session-state.md`, which asks the general question for every protocol |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| editor `commit` that deletes an address a peer names | → | the BGP candidate verifier | `test/reload/bgp-local-address-commit-refused.ci` |
| SIGHUP after the file lost the address | → | the same verifier in `reloadConfig` | `test/reload/bgp-local-address-sighup-refused.ci` |
| abort of a confirmed commit that added the address | → | the return with no previous tree | `test/reload/bgp-local-address-abort-accepted.ci` |
| `ip address del` and `ip address add` on the host | → | the address watch, the wake, the gate in `Peer.run` | `test/plugin/bgp-peer-address-wait.ci` |
| commit that deletes a VRRP `virtual-address` a peer names | → | the registration of VRRP, read by the BGP verifier | `test/reload/bgp-local-address-vrrp-refused.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A commit removes an address from an interface, and a peer of the new configuration names it as `connection local ip` | The commit is refused with the text of "Before and after" 1: the peer, the address, the interface that had it, and a fix in commands. The running configuration and the session stay as they were | An address no BGP value names is removed as today |
| AC-2 | The same with the value on a group, a grouped peer, a dynamic group, a `session link-local`, and an aggregate `next-hop` | Each is refused, and the text names that value and its owner. Several problems of one commit are listed together | `auto`, no value, `0.0.0.0`, `::` and the source of an RPKI or BMP server never refuse: none of them ties a BGP value to one address |
| AC-3 | A commit disables or deletes the interface or the unit that has the address | It is refused with the same text, and the text says the interface is disabled or deleted. A commit that deletes a VRRP `virtual-address`, its group or its interface is refused in the same way, and the text names the group | Another enabled interface or VRRP group of the instance that has the address lets the commit pass. An address that no configuration holds, such as a lease, is outside this check |
| AC-4 | The same commit also deletes the peer, gives it an address that stays, or sets `auto` | The commit is accepted, and the peer stops or restarts on its new address | Nothing is refused, because no value of the new configuration names the removed address |
| AC-5 | A commit moves the address to another interface of the instance, or changes its prefix length | The check accepts the commit. As today, each session bound to the address is stopped before the address leaves and started after it is there, and its listener is open again. A peer with `auto` or no local address is stopped and started too, also when a commit deletes an address | A session bound to another address runs on: this commit does not touch its address |
| AC-6 | `commit confirmed`, an API commit, a web commit, and a SIGHUP reload with a removed address in use | Each is refused with the text of AC-1, and the daemon runs on with its configuration | `ze config validate <file>` accepts the file: it has no running configuration to compare with. The start of the daemon is not judged by this check for the same reason |
| AC-7 | A confirmed commit added an address, a peer with `accept false` named it before, and the operator aborts, or the window ends | This check does not refuse the return, and the earlier configuration is back in full. The peer is stopped before the address goes, and is dormant after | The listener rule can refuse the return when the peer also listens and nothing brings its address. The error is then the one of the listener, the window stays open, and Ze tries again ("What the listener rule does with a return"). That rule is older than this spec and is not changed here (choice C-5) |
| AC-8 | The address of an established session leaves the kernel, with no commit | The session stays Established for as long as TCP and the hold timer allow | The neighbor or the hold timer may end it. Ze does not |
| AC-9 | A session ends, or a peer starts, while the kernel does not have its address | `show bgp peer` answers `state: idle`, `peer-state: idle-hold`, `state-reason: address-wait` and a detail that names the address. No connection is attempted, and no strict BFD client is made | Other peers run as before. A peer with no named address or `auto` dials as before |
| AC-10 | The address of a dormant peer is back, on any interface of the instance, and for IPv6 after detection | The peer starts at once with no operator, and the session comes up | With a stopped or absent address watch the start comes within 10 s |
| AC-11 | A peer that listens for its neighbor, or waits for its next retry, loses its address | It shows `address-wait` within one pass of the watch, and returns when the address does | A connection that is already open finishes its attempt |
| AC-12 | `disable`, `enable` and `clear bgp peer` on a dormant peer | `disable` shows `operator-shutdown`. `enable` and `clear` make the peer ask at once: it starts if the address is there, and shows `address-wait` if not | None: each command has one of these results, so that the operator always sees why the peer is down |
| AC-13 | A peer is dormant for more than one minute | `ze show doctor` lists `doctor-bgp-peer-awaits-address` with the peer, the address and a fix, and the gauge `ze_peer_address_wait` is 1. Both clear when the peer starts | A shorter wait is not reported by doctor: detection takes a few seconds |
| AC-14 | A dynamic group loses its local address and gets it back | Its listener closes and opens again, and new neighbors connect | Sessions that are established stay, as in AC-8 |
| AC-15 | Graceful restart: the session ends while the address is gone, for longer than the Restart Time | The retained routes of the peer are deleted when the Restart Time ends | Routes stay retained until then, as RFC 4724 Section 4.2 says |
| AC-16 | The neighbor of a dormant peer opens a connection to another local address of the router, where Ze listens for another peer | Ze sends Cease, Connection Rejected, and closes the connection. The warning `doctor-bgp-inbound-refused` says that the connection arrived on another local address or port than the one configured for this peer. The peer still shows `address-wait`. The same refusal holds for a peer that names an address and is not dormant | A peer with no named address or `auto` takes the connection, because it is tied to no address. A dormant peer takes a connection on its own address, because the address is then back |
| AC-17 | A connection arrives on a port whose socket does not hold the password of its peer, or from an address that no peer and no group answers | Ze sends Cease, Connection Rejected, and closes the connection. The warnings and their limits stay as they are | None: each connection that Ze accepts and then refuses for one of these reasons gets the message |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Deletes an address a peer uses and types `commit` | editor -> candidate verifiers -> BGP check -> refusal | `test/reload/bgp-local-address-commit-refused.ci` |
| 2 | Deletes the peer and the address in one commit | editor -> check accepts -> operation graph stops the peer, then removes the address | `test/reload/bgp-local-address-removed-with-peer.ci` |
| 3 | Moves an address to another interface | editor -> check accepts -> operation graph stops the peer, moves the address, starts the peer | `test/reload/config-apply-ordering-address-swap.ci`, which exists |
| 4 | Loses a DHCP lease, then gets it again | kernel -> address watch -> gate -> `address-wait` -> watch -> start | `test/plugin/bgp-peer-address-wait.ci` |
| 5 | Asks why a peer is down | `show bgp peer`, `ze show doctor` | `test/plugin/bgp-peer-address-wait.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLocalAddressRemovedRefused` | AC-1, AC-2: each holder, the text, several problems at once | PASS |
| `TestLocalAddressRemovedByDisableRefused` | AC-3 | PASS |
| `TestLocalAddressRemovedAccepted` | AC-4 and AC-5: holder removed, changed, set to `auto`; address moved, prefix length changed | PASS |
| `TestLocalAddressUnspecifiedIsNoHolder` | `auto`, no value, `0.0.0.0`, `::` | PASS |
| `TestLocalAddressNoPreviousConfig` | AC-6: one file is not judged | PASS |
| `TestInstanceAddresses` | the addresses of one instance: loopback, VLAN unit, disabled unit, another instance | PASS |
| `TestCandidateVerifiersOnReturnGetNoPrevious` | AC-7: both causes of a return, and a commit that keeps its previous tree | PASS |
| `TestReturnThatAddsPeerOnAbsentAddress` | AC-7: a return starts a listening peer whose address nothing brings. The error is the one of the listener, with its address, port and owner, and not the one of this check. The same return with `accept false` succeeds | PASS |
| `TestFeatureAddressesOfInstance` | AC-3: a registered address counts for the instance of its interface, and a disabled unit gives none. The test registers a feature of its own | PASS |
| `TestVRRPStatesItsVirtualAddresses` | AC-3: each `virtual-address` with its interface, VLAN unit included, and the config path of its group | PASS |
| `TestLocalAddressRemovedWithVRRPGroupRefused` | AC-3: virtual address, group and interface deleted; the address kept by another group is accepted | PASS |
| `TestBGPStopsThePeerBoundToAnAddressThatChangesInterface`, `TestBGPStopsThePeerWhoseSourceAddressTheKernelPicks`, `TestBGPStartsTheAutoSourcePeerAfterTheRemovals` | AC-5: these tests exist and stay as they are | PASS |
| `TestPeerAddressWaitBeforeStart` | AC-9: state, reason, detail, no dial, no BFD client | PASS |
| `TestPeerAddressWaitWakes` | AC-10: the wake starts the peer with the shortest delay | PASS |
| `TestDormantPeerAsksWithoutWatch` | AC-10: the question every 10 s, with a fake clock | PASS |
| `TestIdlePeerLosesAddress` | AC-11: listening and retry delay | PASS |
| `TestDormantPeerAdmin` | AC-12 | PASS |
| `TestDormantPeerReported` | AC-13 | PASS |
| `TestDynamicGroupHasNoDormantPeer` | AC-14 | PASS |
| `TestDormantPeerKeepsRestartTime` | AC-15 | PASS |
| `TestOtherLocalAddressIsRejected` | AC-16: the Cease and the warning, for a dormant peer and one that is not; a peer with no named address takes the connection | PASS |
| `TestDormantPeerTakesConnectionOnItsAddress` | AC-16: a connection on the peer's own address starts it | PASS |
| `TestPasswordOnAnotherPortIsRejected` | AC-17: the Cease on a port whose socket does not hold the password | PASS |
| `TestUnknownSenderIsRejected` | AC-17: the Cease for an address no peer and no group answers, and one warning a minute | PASS |
| `TestStateReasonOrderAddressWait` | operator shutdown and prefix limit come before it, filter data after | PASS |
| `TestLocalAddressPresentAnswers` | A-2, Linux network namespace | PASS (`claude`, Linux 7.4) |
| `TestLocalAddressPresentPerInstance` | A-3, Linux network namespace | PASS (`claude`, Linux 7.4) |
| `TestLocalAddressPresentOnDownInterface` | A-7, Linux network namespace | PASS (`claude`, Linux 7.4) |
| `TestEstablishedTCPSurvivesAddressLoss` | A-1, Linux network namespace: the address goes and comes back with no commit | PASS (`claude`, Linux 7.4) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| time before the report | a wait longer than 1 minute is reported | 60 s, not reported | N/A | 61 s, reported |

No numeric configuration value is added.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bgp-local-address-commit-refused` | `test/reload/*.ci` | The commit is refused with its fix, the session stays, and the fix is then accepted | PASS (9.2s, `claude` QEMU) |
| `bgp-local-address-removed-with-peer` | `test/reload/*.ci` | Peer and address go in one commit | PASS (11.3s, `claude` QEMU) |
| `bgp-local-address-sighup-refused` | `test/reload/*.ci` | A reload of an edited file is refused and the daemon runs on | PASS (`claude` QEMU) |
| `bgp-local-address-abort-accepted` | `test/reload/*.ci` | An abort brings the earlier configuration back | PASS (`claude` QEMU) |
| `bgp-local-address-vrrp-refused` | `test/reload/*.ci` | A commit that deletes the `virtual-address` a peer names is refused, and the text names the VRRP group | PASS (8.8s, `claude` QEMU) |
| `config-apply-ordering-address-swap` | `test/reload/*.ci`, exists | The address moves, and the session stops and comes back (AC-5) | PASS (7.7s, `claude` QEMU) |
| `bgp-peer-address-wait` | `test/plugin/*.ci` | The address goes and comes back, and the peer reports and returns. While it is dormant, its neighbor connects to another local address and is rejected (AC-16) | PASS (10.7s, `claude` QEMU) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-local-address-dormant-frr` | `test/interop/scenarios/` | FRR | The session ends by the hold timer after the address went, Ze shows `address-wait`, and after the return of the address the session is up with no command. With the gate reverted, the reason is a connect failure and the scenario fails | PASS (`1 passed, 0 failed`, 2m26s, FRR 10.7.1 on `claude`) |

## Subsystems changed

- `internal/component/bgp/reactor` - the question before each start, the wake from the address watch, the reason, the report, the gauge
- `internal/component/bgp/config` - the check of a commit that removes an address BGP uses, and its doctor code
- `internal/core/networkinstance` - which addresses the interfaces of one instance have in a configuration, and the registration of the addresses a feature's configuration gives
- `internal/plugins/vrrp` - states the virtual addresses of its configuration
- `internal/component/plugin` - the peer reason beside the others, and in `server` a return to an earlier configuration that is not compared with the one it replaces
- `internal/component/config/yang/coreyang` - the new code in the text of the peer reason

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | the text of `state-reason` in `ze-types.yang`; no new leaf |
| YANG validation constraints | N-A | no leaf is added |
| YANG custom validators | N-A | the check compares two configurations, which a leaf validator cannot |
| CLI commands/flags | No | no command is added |
| CLI grammar (keyword before value) | N-A | no command is added |
| Editor autocomplete | N-A | no leaf is added |
| Functional test for new RPC/API | Yes | the `.ci` tests above |
| Pipe completeness | N-A | no output shape changes |
| Env var registration | N-A | no environment leaf is added |
| Doctor check for runtime dependencies | No | the probe uses the TCP socket the peer needs already |
| Doctor code per problem class | Yes | `config-bgp-local-address-removed` for the refusal (configuration phase); `doctor-bgp-peer-awaits-address` for the dormant peer (live phase, warning) |
| Prometheus counters/metrics | Yes | `ze_peer_address_wait`, label `peer`, 1 while the peer is dormant |
| BGP family surface (new SAFI / capability / attribute) | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/bgp-protocol.md`, `features/configuration-reload.md` |
| 2 | Config syntax changed? | No | no leaf is added |
| 3 | CLI command added/changed? | No | none |
| 4 | API/RPC added/changed? | No | `docs/architecture/api/commands.md` points at the list of codes and stays right |
| 5 | Plugin added/changed? | No | none |
| 6 | Has a user guide page? | Yes | `docs/guide/bgp-peering.md`, `docs/guide/config-reload.md` |
| 7 | Wire format changed? | No | no BGP message changes |
| 8 | Plugin SDK/protocol changed? | No | the decompose request keeps its fields |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4486.md`, `RFC4486-4-5`: the refusals of AC-16 and AC-17 send Cease, Connection Rejected. Their test carries the tag, with a discrimination record. For RFC 4271 no requirement row changes: the peer is in Idle and the withheld event is optional |
| 10 | Test infrastructure changed? | No | none |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | no comparison page lists it (search in Public Pages) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` section 14; `docs/architecture/config/apply-ordering.md`, one paragraph: a commit that deletes an address a BGP value names is refused, so its text on a deleted address holds for a peer with `auto` and for a return; `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`: VRRP states its virtual addresses by registration; `docs/architecture/bgp/interface-event-reactions.md`; `docs/architecture/behavior/peer-lifecycle.md` |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | none |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | the pages of row 12, and `docs/architecture/doctor-and-health-checks.md` for the new codes; `ai/digests/bgp-reactor.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | the text on a moved address in `docs/guide/config-reload.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/bgp-protocol.md`, `features/configuration-reload.md` | the refusal and the dormant peer are missing | 3 and 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-reload.md` | the table says a removal stops the sessions. The section "Limitation: an Address That Moves Between Interfaces" is false today: it says that a move does not stop the session, that Ze owes a stop and a start, and that the operator should use two commits. Ze stops the session and starts it again in one commit. This is a correction of the page, and no code changes for it | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/features/interfaces.md` | false today: it says that a move adds the new address, waits for BGP and then removes the old one, and so prevents the loss of a session. The order is stop, remove, add, start. A correction of the page | 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vrrp.md` | it does not say that a commit cannot delete a virtual address a BGP peer uses, or that such a peer is up on the master only | 3 and 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/bgp-peering.md`, `docs/guide/monitoring.md` | the code `address-wait` and the gauge are missing | 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/bgp-peering.md`, a new section on the local address of a peer | an operator who knows FRR or BIRD is told nothing about the differences. The section has the text of "Before and after" 7 | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none`: the search for "local address", "address moves" and "idle-hold" finds `website/use-cases/fttp-cpe/index.md` and `website/use-cases/bgp-performance/index.md`. Their lines are about the address a DHCP server advertises and about test setup | nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none`: the one hit of the same search is in `website/compare/nos.md`, on IPv6 unique local addresses and RFC 7084 | nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/peers.md`, `../wiki/configuration-bgp.md` | the list of reasons | wiki sync |

## Design presentation

### What changes

You can no longer delete an address by mistake while BGP uses it: the commit is refused, and the message names the peer and the commands that fix it. When you delete the peer in the same commit, or give it another address, the commit is accepted. When an address goes away in another way, such as a lost DHCP lease, an established session goes on for as long as it can. When it ends, the peer goes to sleep, says that it waits for its address, and comes back by itself when the address is there. A commit that moves an address to another interface restarts the session, as today: two questions below ask you whether that should change.

### Before and after

1. **An address in use is deleted.** The operator has peer `customer-a` on `192.0.2.1`, which is on `eth0`. He deletes the address from `eth0` and types `commit`.
   - Before: Ze stops the session and removes the address, and only then finds the problem. With `accept false` the commit is accepted, and the peer tries to connect again and again. Without it the commit fails when the listener cannot open, after the session was cut.
   - After: the commit is refused, and nothing changes:

     ```
     bgp peer customer-a connection local ip: this commit removes 192.0.2.1 from interface eth0, and no other interface has it
       why: the BGP session of customer-a uses this address and could not come back without it
       fix: keep the address on an interface, or change the peer in the same commit: "set bgp peer customer-a connection local ip <address>" or "delete bgp peer customer-a"
     ```

2. **A VRRP address in use is deleted.** Peer `customer-b` uses `192.0.2.254`, the `virtual-address` of the VRRP group `g1` on `eth0`. The operator deletes the group and types `commit`.
   - Before: the commit is accepted. When the session ends, the peer cannot come back.
   - After: the commit is refused, and the text names the group:

     ```
     bgp peer customer-b connection local ip: this commit removes 192.0.2.254 from interface ethernet eth0 unit 0 ipv4 vrrp group g1, and no other interface has it
     ```

3. **An address goes away with no commit**, for example a DHCP lease that ends.
   - Before: when the session ends, Ze tries to connect every 5 to 60 seconds.
   - After: `show bgp peer customer-a` shows this until the address is back, and then the session starts at once:

     ```
     state          idle
     peer-state     idle-hold
     state-reason   address-wait
     reason-detail  no interface has the local address 192.0.2.1; the peer starts when it is there
     ```

4. **`ze show doctor`** after one minute of the same.
   - Before: a connect failure of the peer.
   - After: the warning `doctor-bgp-peer-awaits-address`, with the peer, the address and the fix: put the address on an interface, or change `connection local ip`.

5. **An abort of a confirmed commit.** The confirmed commit added `192.0.2.1`, and a peer with `accept false` that existed before names it. The operator aborts.
   - Before: the address goes, and the peer tries to connect from it again and again.
   - After: the new check does not refuse the abort. The address goes, and the peer waits as in 3. A peer that also listens can still make the abort fail, by the listener rule of today (choice C-5).

6. **The neighbor connects to another address of the router.** `customer-a` waits for `192.0.2.1`. Its neighbor connects to `198.51.100.1`, where Ze listens for another peer.
   - Before: Ze closes the connection and logs a warning. The neighbor is not told why.
   - After: Ze refuses it as before, with the same warning, and tells the neighbor "Connection Rejected". The peer goes on waiting.

7. **The guide speaks to an operator who knows FRR or BIRD.**
   - Before: `docs/guide/bgp-peering.md` says nothing about the differences.
   - After: it has this text:

     ```
     If you know FRR or BIRD, four things are different in Ze:

     - Ze refuses a commit that removes an address a peer uses. FRR accepts it, and BIRD
       does not configure addresses.
     - A peer whose local address is absent shows "idle" with the reason "address-wait".
       FRR, and BIRD in multihop mode, show Active and try again and again. Ze tries
       nothing until the address is there.
     - An established session does not end when its local address is lost. It ends when
       TCP fails or the hold time ends. BIRD in direct mode ends it at once when the
       neighbor is in no connected subnet any more.
     - A commit that moves an address to another interface, or changes its prefix length,
       restarts the sessions that use it. FRR, and BIRD in multihop mode, do not.
     ```

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Warn and accept the commit | the ruling says that the commit is refused |
| Judge the new configuration alone: refuse each peer whose address no interface has | it would refuse a peer on a DHCP address, an address another program sets, and configurations that run today |
| Ask the kernel in the commit check too | the answer would change with a lease or a cable. The editor may also run with no daemon |
| Decide "has the address" at run time from the table of interface addresses | it misses what the kernel allows and the table does not show, such as `127.0.0.2` or a routed local prefix. The listener uses the kernel's answer today, and the two must agree |
| A new peer state `dormant` | `idle-hold` with a reason holds a peer for its filter data today. A new state would change the metric, the dashboard and each script that reads it |
| Wake only by the address watch | the watch exists only on Linux and can stop. A peer would then sleep for ever, which the ruling forbids |
| Move the check into the interface component | the component would have to know what BGP is |

### Documents departed from

| Page | Statement | What the page says after this work |
|------|-----------|------------------------------------|
| `docs/architecture/core-design.md`, section 14 | "draining sessions when addresses disappear" | BGP follows the kernel's address table: it closes and opens listeners, keeps established sessions, and holds a peer whose address is absent. A commit that moves an address stops the session and starts it after the move |

No decision of Thomas is departed from. `docs/guide/config-reload.md` and `docs/features/interfaces.md` are corrected too, because their text on a moved address is false today (Public Pages).

### Choices for Thomas

He is away. The work goes on with the option that the last column names: the recommended one, and for C-2 and C-4 his own requirement of 11 September 2026. His answer replaces it.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Which BGP values block the removal of an address. Example: no session uses `192.0.2.9`, but an aggregate for `198.51.100.0/24` has `next-hop 192.0.2.9`, and the operator deletes that address from its interface | (a) recommended: also `session link-local` and the `next-hop` of an aggregate. The commit is refused, because the neighbors would send traffic to an address nobody has. (b) only the local address of a peer or a group. The commit is accepted, and that traffic is lost with no message | open; work goes on with (a) |
| C-2 | Whether a session restarts when one commit moves its address, or changes its prefix length. Example: `192.0.2.1/24` moves from `eth0` to `bond0` | Two of your texts point in different directions. On 11 September 2026 (`docs/architecture/config/apply-ordering.md`, "The requirement"): "if an IP is deleted to move, the move require BGP for the peer to be stopped, then the move then readded". On 24 December 2026 (`plan/records/ruling-vpp-control-and-recovery.md`): "Yes, if you bond an interface, I think you may be able to keep BGP alive." FRR does not restart the session by default. BIRD does not in multihop mode, and normally does in direct mode. (a) no: the session stays up over the move, and the neighbor keeps its routes. This would take away the stop and the start for a moved address, and it needs proof that Linux keeps the connection. It is a work of its own, not part of this spec. (b) yes, as today: the neighbor sees a Cease, and its routes go and come back | open; until you answer, your requirement of 11 September stands, and this spec builds (b) |
| C-3 | Whether `rollback 3` and `commit` may remove an address in use. Example: revision 3 has the peer and no interface with its address | (a) recommended: it is judged like each commit and refused, because the operator chose it and can correct it first. (b) a rollback is always accepted, and the peer then waits for its address. Ze must then record that a candidate came from a rollback. This check never refuses a return that Ze makes itself, under (a) and under (b). These returns are: the end of a confirmed commit that nobody confirmed, the abort of a confirmed commit, the undo of a reload that failed, a start that brings back the configuration from before an open confirmed commit, and a start that runs the last good configuration because the stored one is refused | open; work goes on with (a) |
| C-4 | A peer with `auto` or no local address, when a commit deletes an address. Ze does not know from the configuration whether the session uses it. Example: the kernel chose `192.0.2.1`, and the commit deletes it | The same two texts apply. On 11 September 2026: "If it is not easy to establish what action will lead to what, be safe and deconf/reconf". On 24 December 2026: "I think you may be able to keep BGP alive", said of a bond. FRR and BIRD have no code that follows the address the kernel chose. (a) the session is not stopped. If it used that address, it ends when its hold time ends, and the next one takes another address. This would take away the stop for such a peer. It is a work of its own, not part of this spec. (b) as today: each moved or deleted address restarts each such peer. Recovery takes seconds, and peers that did not use the address restart too | open; until you answer, your requirement of 11 September stands, and this spec builds (b) |
| C-5 | A daemon that starts before DHCP has brought the address of a BGP peer. Today the listener rule calls this address a mistake, because no configured interface has it. Example: the router reboots, and the lease comes 5 seconds after BGP starts. The same rule can refuse the abort of a confirmed commit ("What the listener rule does with a return"), and it refuses a listening peer on a VRRP address while the router is a backup | (a) recommended: a spec of its own teaches the listener rule that a DHCP or PPP interface, or VRRP, can still bring an address, and that a return is not refused for it. The reason to separate it: it changes what a start refuses, which neither ruling names. (b) this spec does it, with one more phase in the interface component | open; work goes on with (a) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register a check that answers nothing, add the gate with an answer that is always yes, write the wiring tests
   - Tests: the tests of the Wiring Test table
   - Verify: each test reaches its entry point and fails for the missing behavior
2. **Phase: kernel facts** -- the probe, and the four network-namespace tests
   - Tests: `TestLocalAddressPresentAnswers`, `TestLocalAddressPresentPerInstance`, `TestLocalAddressPresentOnDownInterface`, `TestEstablishedTCPSurvivesAddressLoss`
   - Verify: A-1, A-2, A-3 and A-7 are confirmed or broken before a later phase relies on them. Each row says what is true when it proves wrong
3. **Phase: the commit check** -- the addresses of an instance, the registration of the addresses a feature gives and the one VRRP makes, the check, its text and code, the return with no previous tree; the refusal in `config-reload.md`, `interface-event-reactions.md`, `vrrp.md`, the VRRP page and the feature declaration. This phase also corrects what the pages say about a moved address: `config-reload.md`, `docs/features/interfaces.md`, and the paragraph of `apply-ordering.md` on a deleted address
   - Tests: `TestInstanceAddresses`, `TestFeatureAddressesOfInstance`, `TestVRRPStatesItsVirtualAddresses`, the `TestLocalAddress...` unit tests, `TestCandidateVerifiersOnReturnGetNoPrevious`, the five functional tests on refusal and acceptance, and the present tests of a moved address, which stay green unchanged
   - Verify: AC-1 to AC-6
4. **Phase: the dormant peer** -- the gate, the wake, the 10 s question, the reason, the detail, the doctor row, the gauge, the log lines, the Cease for a refused connection; `core-design.md`, `peer-lifecycle.md`, `bgp-peering.md` with its text for FRR and BIRD operators, `vrrp.md`, `monitoring.md`, the doctor page
   - Tests: the peer tests, `TestReturnThatAddsPeerOnAbsentAddress`, `bgp-peer-address-wait`, `bgp-local-address-dormant-frr`
   - Verify: AC-7 to AC-17

The phase of the dormant peer does not depend on the commit check. `spec-vpp-failure-lifecycle.md` needs phases 2 and 4, and child 4e-2 needs all.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | the check reads holders from the NEW tree and lost addresses from the difference; the gate comes before the strict BFD client; no path stops an established session for an address that is lost with no commit |
| Naming | `address-wait`, `ze_peer_address_wait`, `doctor-bgp-peer-awaits-address` read alike in code, YANG text and pages |
| Data flow | the core package names no protocol; the peer asks the kernel and does not trust the wake |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line and raise names the code the Integration Checklist's doctor row lists, and each doctor check carries `Fix` at the phase that holds its state (`ai/rules/user-facing-errors.md`) |
| Rule: one instance as a parameter | no function of this spec assumes the default instance inside its body |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The registered check | the unit tests of `internal/component/bgp/config`, and the refused commit in `bgp-local-address-commit-refused` |
| The dormant peer | `bgp-peer-address-wait` and the interop scenario |
| VRRP states its addresses, and nothing names VRRP | `bgp-local-address-vrrp-refused`, and a search of `internal/component/bgp`, `internal/component/config` and `internal/core/networkinstance` for "vrrp" finds no new line |
| Corrected pages | a search of `docs/` for "draining sessions when addresses disappear", "use two commits" and "Prevents session loss during address moves" finds nothing |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Answer to an unknown sender | one message of 21 octets for each finished TCP handshake, with a write limit, and then the close. The sender address is proven by the handshake, so nothing is amplified. The log keeps its limit |
| Input validation | addresses come from validated leaves; a zone that names no device is an absent address and no failure |
| Resource use | the probe opens one socket and closes it on each path; a dormant peer asks once in 10 s |
| Fail open | an unexpected answer of the kernel lets the peer dial, as today. A tree the check cannot read refuses the commit with its reason |
| Information | the looking glass gets no field it does not have today |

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

- The three places that must agree on "the address is absent" are the listener, the peer and the operator's report. All three use the kernel's answer to a bind.
- A moved address and a lost address have two different rules. The operator orders the move, so Ze stops the session first and starts it after. Nobody orders the loss, so Ze stops nothing and waits for the address.

### What the waiting specs get, and where this spec differs

| Spec | Point | Answer here |
|------|-------|-------------|
| `spec-vpp-failure-lifecycle.md` | dormant peer: Idle, a second reason on `idle-hold`, wake by the watch, after detection for IPv6 | as it expects |
| `spec-vpp-failure-lifecycle.md` | whether a move restarts the session | it does, as today (open question C-2) |
| `spec-vpp-failure-lifecycle.md` | an address that VPP loses with no commit | the session is not stopped, by the ruling of 2026-12-24 |
| child 4e-2, K-19 | holders, the accepted commits, an address moved to another instance is lost | as it expects; the narrower list is choice C-1 |
| child 4e-2, K-19 (4) | "A peer with no stated local address, or with `auto`, stops for each disturbed address of its instance." | the two specs agree: this spec keeps it for the default instance (open question C-4), and a named instance follows |
| child 4e-2 | a disabled interface that is a member of a named instance | it holds no address for this check. `ValidateInterfaceUses` counts it, for its own question, and stays as it is |
| child 4e-2, K-20 and AC-40 | the listener waits for detection, for each instance | the rule stays; the kernel is asked on a socket of the instance (A-3) |
| child 4e-2, K-19 | "has the address" for a link-local address the kernel makes | no configuration holds it, so its loss refuses no commit |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Two meanings of "has the address": the configuration at commit, the kernel at run time | one meaning for both | a commit judges what the operator writes, and only the kernel knows what a socket can use |
| Compare two configurations | judge one | only the comparison shows that THIS commit removes the address |
| The gate stands before the filter question | after it | a peer with no address needs no list, and one reason is enough |
| Every peer that is not Established asks for itself on a wake | the watch passes the address that arrived | the question is cheap, and a peer cannot miss a notice that was spelled in another way |
| A connection to another local address stays refused | accept it | the operator tied the peer to one address, and in Idle the FSM refuses each connection for the peer |
| Every sender refused for one of the three reasons gets the Cease, a configured peer or not | send it to a configured peer only | the example in RFC 4486 Section 4 is a peer that is not configured locally |
| A feature states the addresses its configuration gives, by registration | the check reads the VRRP configuration itself; or it asks the run-time list of installed addresses | the first makes BGP or the core name a feature. The second changes with the VRRP state and cannot judge a configuration that is not applied |
| `enable` and `clear` do not force a dial | dial once on a manual start | the kernel refuses the connection for certain, and the reason would change to a connect failure |

## Known Limitations
- The refusals that this spec does not name, such as a connection to a peer with `accept false`, still close with no message. `[RFC4486-4-5]` covers them too, and no spec owns them yet.
- A daemon that starts before DHCP or PPP has brought the address of a peer follows today's listener rule (`listen_wait.go`), which does not know that such an address will come. Choice C-5 decides where this is done; option (a) is homed in `plan/post-release/features/spec-bgp-listener-wait-dynamic-addresses.md`.
- `ze config validate <file>` cannot see that an address was removed.
- A BGP peer cannot use an address the router does not have, and Ze has no option for it.
- Each other protocol keeps its present behavior for a lost address (`spec-apply-refuses-to-destroy-live-session-state.md`).

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 8.2.2, Idle, and Section 8.1.2, AutomaticStart | Peer with a local address the router does not have: the FSM is in Idle, refuses connections and holds no resources. The optional AutomaticStart comes when the address is there | `disable` and `enable` stay the manual events | `TestPeerAddressWaitBeforeStart`, `TestPeerAddressWaitWakes` | `TestDormantPeerAdmin` |
| RFC 4486 Section 4, `[RFC4486-4-5]` | A connection to another local address than the one the peer names, on a port whose socket does not hold the peer's password, or from an address that no peer and no group answers gets Cease, Connection Rejected, and is closed | a peer with no named address, or `auto`, takes the connection | `TestOtherLocalAddressIsRejected`, `TestPasswordOnAnotherPortIsRejected`, `TestUnknownSenderIsRejected` | the case of a peer with no named address in the same test |
| RFC 4724 Section 4.2, `[RFC4724-4.2-7]` | Graceful restart: stale routes go when the Restart Time ends, dormant or not | the long-lived times stay as configured | `TestDormantPeerKeepsRestartTime` | the present tests of long-lived graceful restart |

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
- [ ] AC-1..AC-17 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] The main thread runs the unit tests of each directory of Subsystems changed with `./le test unit <group>`, and the suites that hold the new tests with `./le test functional reload` and `./le test functional plugin`
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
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
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Implementation Summary

| Metric | Value |
|--------|-------|
| Commits on `main` | `89739841e7`, `f2345f8fe3`, `30054e07d9`, `4cbd584a8a`, `f121ed709a`, `9c31e0df4b`, `a5b43bc21b`, `eb3b300c34`, plus Commit A (closure docs, news fragment, interop evidence, digest, citation clearing, C-5(a) follow-up spec) |
| Unit tests verified | 31 unit test functions across `internal/core/network`, `internal/core/networkinstance`, `internal/plugins/vrrp`, `internal/component/bgp/config`, `internal/component/plugin/server`, `internal/component/bgp/reactor`, `internal/component/bgp/plugins/cmd/peer`, `internal/component/cli`, and `internal/le/interoplab/bgp` |
| Functional `.ci` tests verified | 7 Linux QEMU netns tests (`test/reload/bgp-local-address-commit-refused.ci`, `bgp-local-address-removed-with-peer.ci`, `bgp-local-address-sighup-refused.ci`, `bgp-local-address-abort-accepted.ci`, `bgp-local-address-vrrp-refused.ci`, `config-apply-ordering-address-swap.ci`, and `test/plugin/bgp-peer-address-wait.ci`) |
| Interop tests verified | `bgp-local-address-dormant-frr` against FRR 10.7.1 on `claude` (`1 passed, 0 failed`, 2m26s) |
| RFC conformance | `[RFC4486-4-5]` discrimination record and independent re-audit (`enforced`) in `standards/rfc/short/rfc4486.md`; `[RFC4659-3.2.1.1-1]`, `[RFC4724-4.2-7]`, `[RFC8050-x-4]` green under `./le rfc check` |

### Deviations from Plan
- None in implementation scope. Phases 1–3 landed with `Spec-work: vrf-4e-1-plugin-by-instance` and Phase 4+ landed with `Spec-work: bgp-local-address-lifecycle`; the news fragment `website/changes/fragments/bgp-local-address-lifecycle.md` lists the published pages changed under `Spec-work: bgp-local-address-lifecycle` in `pages:` and records the Phase 3 published pages and verified unchanged pages in `checked:`.
- `Peer.run` (`internal/component/bgp/reactor/peer_run.go`) was tightened in `9c31e0df4b` so a session ending while its local address is absent parks in `awaitLocalAddress` before `nextRetryDelay()` instead of waiting through connect-retry backoff first.
- RFC 4659 namespace tests received `HaveEveryLocalAddress` in `4cbd584a8a` / `f121ed709a` because their loopback test harness constructs peers without binding kernel addresses.

## Mistake Log

| # | Mistake | Root Cause | Prevention |
|---|---------|------------|------------|
| 1 | Initial Phase 4 `Peer.run` waited through retry backoff after session drop before re-entering `awaitLocalAddress` | Backoff delay ran at loop tail before the top-of-loop local-address gate | Fixed in `9c31e0df4b`: check `localAddressMissing` immediately after session end before computing retry delay; covered by `TestDormantPeerKeepsRestartTime` and `bgp-local-address-dormant-frr` |
| 2 | RFC 4659 unit tests stalled in `address-wait` after the live kernel probe became default | Test harness did not configure the synthetic local address on a real kernel interface | Fixed in `4cbd584a8a` with `HaveEveryLocalAddress` test option and re-audited on Linux in `f121ed709a` |
| 3 | `ai/digests/bgp-reactor.md` and `docs/architecture/testing/interop.md` row 91 needed closure sync after live interop passed | Digest still omitted `awaitLocalAddress` / `peer_local_address.go` and had stale `Session.tearingDown` text; interop table still said "Not yet run." | Updated both in Commit A and verified `./le doc check all` resolves 3238/3238 digest anchors |

## Implementation Audit

| Requirement / AC | Planned | Implemented | Location |
|------------------|---------|-------------|----------|
| Kernel local-address probe (Phase 2) | `network.ProbeLocalAddress` on Linux/non-Linux + VRF bind | Implemented with `SO_BINDTODEVICE`, `EADDRNOTAVAIL` handling, and 4 Linux netns tests | `internal/core/network/local_address.go`, `local_address_linux.go`, `local_address_other.go`, `local_address_linux_test.go` |
| Instance configured addresses + feature registration (AC-3) | `networkinstance.InstanceAddresses`, `RegisterAddressSource` | Implemented; VRRP registers `virtual-address` provider in `init()` with zero `vrrp` imports in core/BGP/config | `internal/core/networkinstance/address_source.go`, `instance_addresses.go`, `internal/plugins/vrrp/address_source.go` |
| Commit refusal for removed BGP local addresses (AC-1..AC-6) | Registered candidate verifier `verifyLocalAddressKept` covering peers, groups, dynamic groups, `session link-local`, aggregate `next-hop`, disable/delete, VRRP | Implemented under doctor code `config-bgp-local-address-removed` with `opererr` Problem/Why/Fix; `reloadConfig` skips `prevTree` on return causes | `internal/component/bgp/config/verify_local_address.go`, `doctor_codes.go`, `internal/component/plugin/server/reload.go` |
| Confirmed-commit abort / return (AC-7) | Verifier skips comparison when `prevTree == nil`; listener rule preserved (C-5(a)) | Implemented and verified by `TestCandidateVerifiersOnReturnGetNoPrevious`, `TestReturnThatAddsPeerOnAbsentAddress`, and `test/reload/bgp-local-address-abort-accepted.ci` | `internal/component/plugin/server/reload.go`, `internal/component/bgp/config/verify_local_address_test.go` |
| Established session survives non-commit address loss (AC-8) | No teardown by Ze when kernel drops address | Verified by `TestEstablishedTCPSurvivesAddressLoss`, `test/plugin/bgp-peer-address-wait.ci`, and `bgp-local-address-dormant-frr` | `internal/component/bgp/reactor/peer_run.go`, `address_sync.go` |
| Dormant peer gate, wake, 10 s poll, reason, doctor, metric (AC-9..AC-15) | `awaitLocalAddress`, `PeerStateReasonAddressWait`, `doctor-bgp-peer-awaits-address` (>60 s), `ze_peer_address_wait`, GR Restart Time preserved | Implemented; watch wakes dormant peers via `notifyLocalAddressChange`; `clear`/`enable`/`disable` obey AC-12; dynamic groups unaffected | `internal/component/bgp/reactor/peer_local_address.go`, `peer_run.go`, `peer_reason.go`, `address_sync.go`, `doctor_codes.go`, `internal/component/plugin/types_bgp.go`, `internal/component/config/yang/coreyang/ze-types.yang` |
| Cease 6/5 Connection Rejected refusals (AC-16, AC-17) | Send Cease/5 on wrong local address, wrong password port, and unknown sender | Implemented in `refuseInbound` with `[RFC4486-4-5]` tests and native Linux discrimination record | `internal/component/bgp/reactor/accept.go`, `peer_local_address_test.go`, `standards/rfc/short/rfc4486.md` |

## Goal Validation (BLOCKING)

- **AC-1..AC-17:** All 17 acceptance criteria verified by dedicated unit tests, 7 real Linux QEMU `.ci` functional tests, and live FRR 10.7.1 Docker interop.
- **User Stories 1–5:** Every story has an end-to-end passing `.ci` test (`bgp-local-address-commit-refused`, `bgp-local-address-removed-with-peer`, `config-apply-ordering-address-swap`, `bgp-peer-address-wait`).
- **Deliverables grep checks:** `git grep -in "vrrp" internal/component/bgp internal/component/config internal/core/networkinstance | grep -v _test.go` returns zero code references (only a single doc comment example on `AddressSource.Feature`); `git grep -nE "draining sessions when addresses disappear|use two commits|Prevents session loss during address moves" docs/` returns zero matches.
- **Assumptions A-1..A-7:** All 7 confirmed with Linux 7.4 netns, QEMU functional, and unit test evidence.
- **Work Not Done:** Choice C-5(a) is homed in its own spec `plan/post-release/features/spec-bgp-listener-wait-dynamic-addresses.md`; Choices C-1..C-4 remain open for Thomas on top of the implemented defaults (C-1(a), C-2(b), C-3(a), C-4(b)).

## Work Not Done

| Item | Reason | Follow-up Spec |
|------|--------|----------------|
| Teach `listen_wait.go` that DHCP, PPP, or VRRP interfaces may supply a peer's local address after boot and exempt configuration returns from the listener refusal (Choice C-5(a)) | Out of scope for this spec because it changes daemon startup refusal semantics outside the 2026-12-24 rulings | `plan/post-release/features/spec-bgp-listener-wait-dynamic-addresses.md` |
| Keeping established BGP sessions alive across a commit that moves an address between interfaces or removes an unrelated address on an `auto` peer (Choices C-2(a) and C-4(a)) | Deferred pending Thomas's choice between his 2026-09-11 apply-ordering requirement (implemented here) and his 2026-12-24 bond remark | Open choice for Thomas; spec to be created only if he selects C-2(a) or C-4(a) |
| Non-BGP protocols' behavior on lost local addresses | Separate cross-protocol design question | `plan/post-release/features/spec-apply-refuses-to-destroy-live-session-state.md` |
| Named network-instance (VRF) application of these BGP rules | Owned by VRF child 4e-2 | `plan/post-release/features/spec-vrf-4-protocols-and-services.md` |
| Other `[RFC4486-4-5]` inbound refusal paths outside AC-16/AC-17 (e.g., `accept false`) | Explicitly listed in Known Limitations; not owned by this spec | Unassigned (tracked in `standards/rfc/short/rfc4486.md`) |

## Review Gate

- **Run 1 (`/ze-review` + `/ze-review-spec`, inline during `/ze-close`):** CLEAN — 0 BLOCKER, 0 ISSUE across all 47 code files in `Spec-work: bgp-local-address-lifecycle` plus Phases 1–3 commits (`89739841e7`, `f2345f8fe3`). Three documentation/fragment NOTEs found and fixed in Commit A (`docs/architecture/testing/interop.md` row 91 updated with verified PASS, `ai/digests/bgp-reactor.md` synced to `awaitLocalAddress` and `Session.tearingDown`, `website/changes/fragments/bgp-local-address-lifecycle.md` aligned to `Spec-work` published pages + `checked:` list).
- **Machine review artifact:** `tmp/review/bgp-local-address-lifecycle-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` (`verdict=clean`, `rounds=1`, 47 files pinned at `HEAD` blobs).
- **Automated light gates checked:** `./le repo check` (0 matches on spec files), `./le test weakened check base origin/main` (0 findings on spec files), `./le doc check all` (0 findings on spec docs/anchors; 3238/3238 digest anchors resolve), `git grep -n "spec-bgp-local-address-lifecycle\.md"` (0 remaining citers).

## Pre-Commit Verification

### Files Exist
| File | Role | Status |
|------|------|--------|
| `internal/core/network/local_address.go`, `local_address_linux.go`, `local_address_other.go`, `local_address_linux_test.go` | Kernel local-address probe and Linux netns proof | Exists (`89739841e7`) |
| `internal/core/networkinstance/address_source.go`, `instance_addresses.go`, `instance_addresses_test.go` | Configured per-instance addresses and feature address-source registry | Exists (`f2345f8fe3`) |
| `internal/plugins/vrrp/address_source.go`, `address_source_test.go` | VRRP `virtual-address` registration | Exists (`f2345f8fe3`) |
| `internal/component/bgp/config/verify_local_address.go`, `verify_local_address_test.go`, `doctor_codes.go` | Registered BGP candidate verifier and `config-bgp-local-address-removed` | Exists (`f2345f8fe3`, `9c31e0df4b`) |
| `internal/component/plugin/server/reload.go`, `reload_origin_test.go` | Return reload passes nil `prevTree` to candidate verifiers | Exists (`f2345f8fe3`) |
| `internal/component/bgp/reactor/peer_local_address.go`, `peer_local_address_test.go`, `peer_run.go`, `peer_reason.go`, `address_sync.go`, `accept.go`, `doctor_codes.go` | Dormant peer gate, wake, 10 s poll, doctor check, metric, Cease 6/5 refusals | Exists (`30054e07d9`, `4cbd584a8a`, `9c31e0df4b`) |
| `internal/component/plugin/types_bgp.go`, `internal/component/config/yang/coreyang/ze-types.yang` | `PeerStateReasonAddressWait` and YANG `state-reason` description | Exists (`30054e07d9`) |
| `test/reload/bgp-local-address-*.ci`, `test/plugin/bgp-peer-address-wait.ci`, `test/interop/scenarios/bgp-local-address-dormant-frr/` | 6 new `.ci` functional tests + live FRR 10.7.1 interop scenario & checker | Exists (`f2345f8fe3`, `9c31e0df4b`, `a5b43bc21b`, `eb3b300c34`) |
| `website/changes/fragments/bgp-local-address-lifecycle.md` | Release news fragment | Exists (Commit A) |
| `plan/post-release/features/spec-bgp-listener-wait-dynamic-addresses.md` | Follow-up spec homing Choice C-5(a) | Exists (Commit A) |

### AC Verified
| AC | Verified By | Result |
|----|-------------|--------|
| AC-1 | `TestLocalAddressRemovedRefused`, `test/reload/bgp-local-address-commit-refused.ci` | PASS |
| AC-2 | `TestLocalAddressRemovedRefused`, `TestLocalAddressUnspecifiedIsNoHolder` | PASS |
| AC-3 | `TestLocalAddressRemovedByDisableRefused`, `TestFeatureAddressesOfInstance`, `TestVRRPStatesItsVirtualAddresses`, `TestLocalAddressRemovedWithVRRPGroupRefused`, `test/reload/bgp-local-address-vrrp-refused.ci` | PASS |
| AC-4 | `TestLocalAddressRemovedAccepted`, `test/reload/bgp-local-address-removed-with-peer.ci` | PASS |
| AC-5 | `TestLocalAddressRemovedAccepted`, `TestBGPStopsThePeerBoundToAnAddressThatChangesInterface`, `test/reload/config-apply-ordering-address-swap.ci` | PASS |
| AC-6 | `TestLocalAddressNoPreviousConfig`, `test/reload/bgp-local-address-commit-refused.ci`, `test/reload/bgp-local-address-sighup-refused.ci` | PASS |
| AC-7 | `TestCandidateVerifiersOnReturnGetNoPrevious`, `TestReturnThatAddsPeerOnAbsentAddress`, `test/reload/bgp-local-address-abort-accepted.ci` | PASS |
| AC-8 | `TestEstablishedTCPSurvivesAddressLoss`, `test/plugin/bgp-peer-address-wait.ci`, `bgp-local-address-dormant-frr` | PASS |
| AC-9 | `TestPeerAddressWaitBeforeStart`, `test/plugin/bgp-peer-address-wait.ci` | PASS |
| AC-10 | `TestPeerAddressWaitWakes`, `TestDormantPeerAsksWithoutWatch`, `test/plugin/bgp-peer-address-wait.ci`, `bgp-local-address-dormant-frr` | PASS |
| AC-11 | `TestIdlePeerLosesAddress` | PASS |
| AC-12 | `TestDormantPeerAdmin` | PASS |
| AC-13 | `TestDormantPeerReported`, `test/plugin/bgp-peer-address-wait.ci` | PASS |
| AC-14 | `TestDynamicGroupHasNoDormantPeer` | PASS |
| AC-15 | `TestDormantPeerKeepsRestartTime` | PASS |
| AC-16 | `TestOtherLocalAddressIsRejected`, `TestDormantPeerTakesConnectionOnItsAddress`, `test/plugin/bgp-peer-address-wait.ci` | PASS |
| AC-17 | `TestPasswordOnAnotherPortIsRejected`, `TestUnknownSenderIsRejected` | PASS |

### Wiring Verified
| Entry Point | Target | Verification |
|-------------|--------|--------------|
| Editor `commit` removing peer address | `verifyLocalAddressKept` via `RegisterCandidateVerifier` | `test/reload/bgp-local-address-commit-refused.ci` PASS |
| SIGHUP reload removing peer address | `verifyLocalAddressKept` via `reloadConfig` | `test/reload/bgp-local-address-sighup-refused.ci` PASS |
| Confirmed-commit abort | `reloadConfig` nil `prevTree` on return | `test/reload/bgp-local-address-abort-accepted.ci` PASS |
| Host `ip address del`/`add` | `addressSync` wake -> `Peer.run` `awaitLocalAddress` | `test/plugin/bgp-peer-address-wait.ci` PASS |
| Commit deleting VRRP `virtual-address` | VRRP `RegisterAddressSource` -> `verifyLocalAddressKept` | `test/reload/bgp-local-address-vrrp-refused.ci` PASS |

### Assumptions Resolved
| ID | Outcome | Evidence |
|----|---------|----------|
| A-1 | confirmed | `TestEstablishedTCPSurvivesAddressLoss` PASS on native Linux 7.4 netns (`claude`) |
| A-2 | confirmed | `TestLocalAddressPresentAnswers` PASS on native Linux 7.4 netns (`claude`) |
| A-3 | confirmed | `TestLocalAddressPresentPerInstance` PASS on native Linux 7.4 netns (`claude`, IPv4 & IPv6) |
| A-4 | confirmed | `test/reload/bgp-local-address-commit-refused.ci` & `bgp-local-address-sighup-refused.ci` PASS on Linux QEMU guest |
| A-5 | confirmed | `TestCandidateVerifiersOnReturnGetNoPrevious` & `test/reload/bgp-local-address-abort-accepted.ci` PASS |
| A-6 | confirmed | `TestDormantPeerAsksWithoutWatch` PASS (10 s fallback poll without watch notice) |
| A-7 | confirmed | `TestLocalAddressPresentOnDownInterface` PASS on native Linux 7.4 netns (`claude`, IPv4 & IPv6) |

### Documentation Verified
| Page | Check |
|------|-------|
| `features/bgp-protocol.md`, `features/configuration-reload.md` | Updated in Phases 3–4; checked accurate |
| `docs/guide/bgp-peering.md`, `docs/guide/config-reload.md`, `docs/guide/vrrp.md`, `docs/guide/monitoring.md`, `docs/features/interfaces.md` | Updated in Phases 3–4; stale address-move claims removed and verified with grep |
| `docs/architecture/core-design.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/vrrp/vrrp-first-hop-redundancy.md`, `docs/architecture/bgp/interface-event-reactions.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/doctor-and-health-checks.md` | Updated in Phases 3–4; `core-design.md` section 14 departure row satisfied |
| `docs/architecture/testing/interop.md` | Row 91 (`bgp-local-address-dormant-frr`) updated in Commit A with verified PASS evidence |
| `ai/digests/bgp-reactor.md` | Updated in Commit A with `awaitLocalAddress`, `peer_local_address.go`, and `Session.tearingDown` |
| `standards/rfc/short/rfc4486.md` | `[RFC4486-4-5]` test links, discrimination record, and independent re-audit verified |
| `website/changes/fragments/bgp-local-address-lifecycle.md` | Updated in Commit A with verified `pages:` and `checked:` frontmatter |
| `../wiki/peers.md`, `../wiki/configuration-bgp.md` | Behind — flagged in closure report for wiki sync (sandbox blocks `../wiki/.git`) |
