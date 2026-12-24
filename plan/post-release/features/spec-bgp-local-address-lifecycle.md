# Spec: bgp-local-address-lifecycle

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P2 |
| Subsystem | bgp |
| Release reason | New behaviour that Thomas ruled on 2026-12-24. The VPP withdrawal and BGP in a network instance need it, and both come after the first release |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A BGP peer can name the address its session uses on this router (`connection local ip`). Today an operator can delete that address from its interface while the peer still names it. The commit is accepted, the session is stopped, and Ze then tries again and again to connect from an address the router does not have.

Thomas ruled two things on 2026-12-24 (`docs/architecture/bgp/interface-event-reactions.md`, "Design decisions"):

1. A commit that removes an address BGP uses is refused. When the address goes away in another way, Ze handles it, on every backend.
2. The loss of its local address does not stop an established session. When the session leaves Established while the address is gone, the peer is dormant and Ze does not try to establish it. When the address is there again, Ze brings the peer back with no operator.

This spec defines both for the default network instance: which configuration values use an address, what "the router has the address" means, which commits are refused and with what text, what a move of an address does, and how a dormant peer sleeps, wakes and is reported. Each rule is written for one network instance, so that child 4e-2 of `spec-vrf-4-protocols-and-services.md` can apply it to a named one.

Two specs wait for it: `spec-vpp-failure-lifecycle.md` (the withdrawal of addresses when VPP fails) and child 4e-2 (contract K-19 points 4 to 8, K-20, AC-32, AC-40, P-17).

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/bgp/interface-event-reactions.md` - the address watch, the listener that waits, and Thomas's two rulings
  → Decision: the two rows of 2026-12-24 are the requirement of this spec
  → Constraint: the kernel's answer to a bind decides that no device holds an address
- [ ] `docs/architecture/config/apply-ordering.md` - which operations a commit makes when an address is disturbed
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
- [ ] `standards/rfc/short/rfc4724.md` - graceful restart
  → Constraint: `[RFC4724-4.2-7]`: stale routes go when the session is not back within the Restart Time. A dormant peer gets no longer time
- [ ] `standards/rfc/short/rfc2545.md` - the link-local next hop
  → Constraint: `session link-local` is a next hop and not a session endpoint, so its loss does not make a peer dormant

**Key insights:** (minimal context to resume after compaction)
- The commit check has its seam already: `RegisterCandidateVerifier` gives the running and the new configuration, on every path that commits.
- "Has the address" has two meanings. At commit it is what the configuration gives an interface. At run time it is what the kernel lets Ze bind.
- The gate for a dormant peer goes in `Peer.run`, beside `awaitFilterData`, before `runOnce`. A strict BFD client is made in `runOnce`, so it never starts for a dormant peer.
- Today a commit that moves, re-prefixes or removes an address stops the sessions bound to it. `docs/guide/config-reload.md` says it does not.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/component/bgp/reactor/reactor_address_watch.go` - one worker re-reads the address table on each signal, compares it with what it applied, and calls the removal and arrival handlers. Linux only
- [ ] `internal/component/bgp/reactor/reactor_iface.go` - a removed address closes its listeners and stops no session; an address that arrives opens them again
- [ ] `internal/component/bgp/reactor/listen_wait.go` - a listener whose address is owed or in duplicate address detection waits; for any other absent address the refusal stands
- [ ] `internal/component/bgp/reactor/peer_run.go` - the loop: administrative hold, filter data, one session, then a delay of 5 s that grows to 60 s
- [ ] `internal/component/bgp/reactor/peer_readiness.go` - the hold before a start, its 10 s question, its warning after one minute, its gauge
- [ ] `internal/component/bgp/reactor/peer_reason.go` - the order in which one reason is chosen for a peer
- [ ] `internal/component/bgp/reactor/session.go` - an outgoing connection binds the configured local address, zone included
- [ ] `internal/component/bgp/config/register_interface_use.go` - the list of BGP values that name a local address
- [ ] `internal/component/bgp/plugin/operation.go` - `peerBindingDisturbed` stops and starts a peer when its address is disturbed, and a peer with no address or `auto` when any address is
- [ ] `internal/component/config/plugin_verify.go` - candidate verifiers receive the previous and the new configuration; the previous one is nil when a single file is judged
- [ ] `internal/component/plugin/server/reload.go` - runs the candidate verifiers with the running tree, and knows when a reload brings an earlier configuration back
- [ ] `internal/component/config/transaction/reload_origin.go` - the cause of a reload: it applies, reverts a trial, or undoes a rejected reload
- [ ] `internal/core/networkinstance/interface_use.go` - which interfaces of one configuration hold an address, for each instance

**Behavior to preserve:** (unless the user explicitly said to change it)
- An address that leaves the kernel closes its listeners and ends no established session. Its return opens the listeners.
- The start and the reload refuse a listen address that nothing will bring (`listen_wait.go`). The commit check of this spec comes before it and has the better text.
- `ze config validate <file>` judges one file. It has no running configuration to compare with.
- A peer whose own settings change, its local address included, is stopped and started as today, in the order the operation graph gives.
- `filter-data-wait`, its text, its interval and its gauge.

**Behavior to change:** (only what the user asked for)
- A commit that removes an address a BGP value of the new configuration still names is refused.
- A peer whose local address is absent does not dial. It is dormant, and it comes back when the address does.
- A commit that moves an address, or changes its prefix length, no longer stops the sessions bound to it (choice C-2).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Check of a change from one configuration to the next | `internal/component/config/plugin_verify.go` `RegisterCandidateVerifier`, `RunCandidateVerifiers` | Runs each registered check on the running and the new configuration, in the editor, the API commit, the daemon reload and the verify-only reload | extends: BGP registers one check |
| List of BGP values that name a local address | `internal/component/bgp/config/register_interface_use.go` `localAddressValues` | Names the local address of peers, groups and grouped peers, their `link-local`, and the `next-hop` of an aggregate | extends: the check reads this list, less the unspecified addresses |
| Interfaces that hold an address in a configuration | `internal/core/networkinstance/interface_use.go` `ValidateInterfaceUses`, `addressHolders`, `unitAddresses` | Judges one configuration, for each network instance. A disabled interface or unit holds nothing in the default instance, and still counts in a named one | extends: a new function answers the addresses of one instance, from the same code. A disabled interface gives none in any instance |
| Cause of a reload | `internal/component/config/transaction/reload_origin.go` `ReloadOrigin` | Tells a commit from a return that Ze makes itself | extends: a return is not compared with the configuration it replaces |
| Listener that waits for its address | `internal/component/bgp/reactor/listen_wait.go` `listenerWaitFor`; `internal/core/network/address_owed.go` `AddressOwed` | Waits for an owed address or the end of detection, by the kernel's answer `EADDRNOTAVAIL` | does not apply to the peer: it answers for a listener. The peer uses the same kernel answer |
| Address watch | `internal/component/bgp/reactor/reactor_address_watch.go` `addressSync` | Opens and closes listeners, publishes link scopes | extends: at the end of each pass it wakes the peers that have no session |
| Hold before a start | `internal/component/bgp/reactor/peer_readiness.go` `awaitFilterData`; `peer_run.go` `run` | Keeps a peer in `idle-hold` until its filter has data | extends: a second question in the same place, with the same wait and its own reason |
| Reason of a state | `internal/component/bgp/reactor/peer_reason.go` `stateReasonLocked`; `internal/component/plugin/types_bgp.go` `PeerStateReason` | One reason for each peer, in a fixed order | extends: the value `address-wait` |
| Administrative stop and start | `internal/component/bgp/reactor/peer_admin.go` `Disable`, `Enable` | Holds a peer and wakes its loop | extends: `Enable` makes a dormant peer ask again |
| Disturbed addresses of a commit | `internal/component/config/transaction/operation.go` `DisturbedAddresses`; `internal/component/bgp/plugin/operation.go` `peerBindingDisturbed` | Stops and starts each peer bound to a disturbed address | replaces, for BGP only: `peerBindingDisturbed` goes. The core list and its other readers stay |
| Lockout check of a commit | `internal/core/sourceaccess/commit_check.go` `RegisterCommitCheck` | Stops a commit that would lock its own session out | does not apply: it is skipped for a confirmed commit and for the local console, and it judges management access |
| Risk warnings of a BGP commit | `internal/component/bgp/plugin/verify_risk.go` | Warns when a commit touches the session that carries the management connection | does not apply: it warns and does not refuse, and it judges another question |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | The commit check is this row. The dormant peer handles every other loss, on every backend |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established" | agrees | No path of this design stops an established session for an address. The gate and the wake are the rest of the row |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | A dormant peer waits for an address, and no route is dampened |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Re-advertisement is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the" | agrees | Re-advertisement is untouched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | The wake comes after that publication, in the same pass |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | derived standard | "[RFC4271-8.2.1-1] [MUST] BGP MUST maintain a separate FSM for each configured peer (§8.2.1)" | agrees | A dormant peer keeps its own FSM, in Idle, and holds back no other peer |
| `standards/rfc/short/draft-ietf-idr-bgp-bfd-strict-mode.md` | Compliance Checklist | derived standard | "[DRAFT-IETF-IDR-BGP-BFD-STRICT-MODE-10-2] [MUST NOT] That is, BFD hold-down procedures MUST NOT prevent BGP from establishing a connection with the remote BGP speaker. (§10)" | agrees | The gate holds a peer for its missing address. BFD hold-down has no part in it, and it runs as today once the peer starts |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | the `// Design:` page of `operation.go` | "A commit that disturbs an address stops the BGP sessions bound to it before the address leaves the host and starts them after it arrives." | departs | Under choice C-2 no session is stopped for a disturbed address. A peer whose own settings change keeps the order |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | the `// Design:` page of `operation.go` | "A peer whose source address the kernel picks is stopped too." | departs | Under choices C-2 and C-4 it is not stopped |
| `docs/architecture/config/apply-ordering.md` | When a binder is disturbed | the `// Design:` page of `operation.go` | "Apply. Stop the binder, then start it" | departs | Holds for other binders. For BGP, the listener follows the address watch and the session keeps its socket |
| `docs/architecture/core-design.md` | 14. Interface Management | a page this spec corrects | "draining sessions when addresses disappear" | departs | The code drains nothing, and the ruling of 2026-12-24 forbids it |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits. Apply interfaces, then SSH, then eligible routing changes by configured RIB distance. Measure one second between the beginnings of successive protocol applies." | departs | The Decision cell holds unchanged. Its "It forbids" cell names "skipping the stops needed before an address move", and choice C-2 drops that stop for BGP. The later ruling, that the loss of the address does not stop an established session, is the reason |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition" | agrees | A moved address changes no peer definition, so keeping the session follows the row. A changed definition restarts as today |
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
3. The core package `networkinstance` answers, for one instance and one tree, which address is on which interface. It is asked for both trees.
4. A value is a problem when the running tree gave its address to the instance and the new one does not.
5. All problems of one commit are returned together. The commit is refused and nothing is applied.
6. When the running tree is absent, or when the reload brings an earlier configuration back, there is nothing to compare and the check answers nothing.

**The dormant peer**

1. The run loop asks, after the administrative hold and before the filter data: can the kernel bind this peer's local address?
2. The question is a bind of a TCP socket to the address, zone included, and port 0. The socket is closed at once. It never listens.
3. The kernel's answer `EADDRNOTAVAIL`, or a zone that names no device, means that the router does not have the address. Every other answer lets the peer start, so an unrelated fault keeps its own report.
4. With no address the peer goes to `idle-hold` with the reason `address-wait`. The FSM is in Idle.
5. At the end of each pass of the address watch, after the listeners are open and the link scopes are published, each peer without a session is told to ask again. A dormant peer also asks by itself every 10 s.
6. The first positive answer starts the session at once, and the retry delay is back at its shortest.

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

| Case | In the commit check: the configuration gives the address to an enabled interface unit, or to the loopback, of the instance | At run time: the kernel lets Ze bind it |
|------|---|---|
| Address written on an interface | yes | yes, once it is applied |
| Interface or unit disabled, or deleted | no, so the commit is refused | the kernel answers. IPv4 stays bindable on an interface that is down. IPv6 leaves it |
| Address from DHCP, PPP, PPPoE or IPv6 autoconfiguration | no configuration holds it, so its loss is never refused | yes while the lease or the session lasts |
| Link-local address the kernel makes | no configuration holds it, so its loss is never refused | yes while the device has it, with its zone |
| IPv6 address in duplicate address detection, or that failed it | the configuration gives it | no, until detection ends well. The watch wakes the peer then |
| Address a plugin or VRRP puts on an interface | no configuration holds it, so its loss is never refused | yes while it is there |
| `127.0.0.2` on the loopback, a routed local prefix, `ip_nonlocal_bind` | only what is written | yes: the kernel decides |
| Address moved to another network instance | lost for this instance, so the commit is refused | no, for a socket of this instance |

For a named instance both columns take the instance as a parameter. The run-time question is then asked on a socket bound to the VRF device. A named instance changes nothing else in this spec.

### When an address and a peer change

| What happens | Established session | Peer that is not Established |
|--------------|--------------------|------------------------------|
| The address leaves the kernel | keeps running. The hold timer or TCP ends it when packets no longer pass | a peer that listens or waits for a retry goes to `address-wait`. No NOTIFICATION is sent, because there is no connection. A peer whose connection is already open finishes that attempt first |
| The address comes back | nothing changes | starts at once |
| The session ends while the address is gone | the peer becomes dormant | - |
| `disable` | ends as today | `operator-shutdown` replaces `address-wait` |
| `enable`, or `clear bgp peer` on a dormant peer | - | the peer asks again at once. With the address still gone it stays dormant and shows the reason. RFC 4271's ManualStart is accepted, and its connection could only fail |
| Graceful restart | the retained routes go when the Restart Time ends | dormancy adds no time |
| BFD, strict or not | a running BFD session goes down by its own timer, as today | no strict BFD client starts for a dormant peer |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP configuration ↔ core `networkinstance` | a function call with a tree and an instance name; the core imports no BGP code | No |
| Editor, API and reload ↔ BGP check | the registry of candidate verifiers | No |
| Reload ↔ candidate verifiers | the cause of the reload in its context | No |
| Address watch ↔ peer loop | a wake with no data; the peer asks the kernel itself | No |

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
- `decomposeBGPOperations` - loses the replacement for a disturbed address.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | the check uses the verifier registry; the wake goes through the address watch |
| No unintended coupling (components stay isolated) | Yes | core `networkinstance` learns no BGP name; BGP imports it already |
| No duplicated functionality (extends existing, does not recreate) | Yes | one list of values, one reader of configured addresses, one kind of hold |
| Zero-copy preserved where applicable (refs, not copies) | Yes | no message path is touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | the check registers itself. The reason joins the BGP enumeration that holds the others |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | the readers in the census carry the text and name no code. The only lists are the enumeration, its YANG text and the page |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Linux keeps an established TCP connection when its local address is removed, and the connection goes on when the address is back before the hold time ends, on the same interface or another | knowledge of the kernel; no page states it | choice C-2 falls back to the restart of today | `TestEstablishedTCPSurvivesAddressMove` (Linux, network namespace) and `bgp-address-move-keeps-session` | unvalidated |
| A-2 | A bind to an absent address answers `EADDRNOTAVAIL`, for IPv4, IPv6 and an IPv6 address in detection | `listen_wait.go` uses this answer for a listener today | the probe needs a second question | `TestLocalAddressPresentAnswers` (Linux, network namespace) | unvalidated |
| A-3 | A socket bound to a VRF device answers for that VRF, and an unbound socket refuses an address that only a VRF member has | knowledge of the kernel | 4e-2 has to define another question for a named instance | `TestLocalAddressPresentPerInstance` (Linux, network namespace, v4 and v6) | unvalidated |
| A-4 | Every commit path passes the running tree to the candidate verifiers | read: `validator.go` `ValidateTransition`, `api.go`, `reload.go`, `verify_only.go` | that path would accept the commit, and the reload would refuse it after | functional tests for the editor, the API and the reload | unvalidated |
| A-5 | The other user of the verifiers, the VPP reference check, is right to skip its comparison for a return | read: `verifyVPPInterfaceRefs` compares deletions only when a previous tree exists, and judges the new tree always | the exemption moves into the BGP check, by the cause of the reload | `TestCandidateVerifiersOnReturnGetNoPrevious` and the existing VPP tests | unvalidated |
| A-6 | An interface that changes its network instance may give no address notice for IPv4 | knowledge of the kernel | none: the question every 10 s covers it | `TestDormantPeerAsksWithoutWatch` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A peer stays dormant while the address is there | `doctor-bgp-peer-awaits-address` with an address that `show interface` lists | the peer asks the kernel itself every 10 s; a wake that is lost delays it by at most that time |
| R-2 | The probe answers wrongly for a kernel that allows any bind | `ip_nonlocal_bind` is set | the peer dials, as it does today |
| R-3 | A commit is refused that the operator needs in an emergency | a report of a refused commit | the text names a change that is accepted in the same commit; the interface can also be taken down with the shell command |
| R-4 | An address that moves is away longer than the hold time, for example during IPv6 detection with a hold time of 3 s | the session drops on a move | the peer waits in `address-wait` and comes back at once |
| R-5 | Many dormant peers ask at once when an interface with their address returns | a burst of starts | the starts are those of a daemon start; the wake sends no packet itself |
| R-6 | The peer flaps when the address flaps | repeated transitions in the peer's history | each return starts one attempt, and the established session is not stopped by a loss |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A peer that should run stays down, a valid commit is refused, or a session drops on an address move |
| How is it reverted? | One commit revert for each phase. No configuration changes its form |
| Who else touches this path? | `spec-vpp-failure-lifecycle.md`, `spec-vrf-4-protocols-and-services.md` (child 4e-2), and `spec-apply-refuses-to-destroy-live-session-state.md`, which asks the general question for every protocol |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| editor `commit` that deletes an address a peer names | → | the BGP candidate verifier | `test/reload/bgp-local-address-commit-refused.ci` |
| SIGHUP after the file lost the address | → | the same verifier in `reloadConfig` | `test/reload/bgp-local-address-sighup-refused.ci` |
| abort of a confirmed commit that added the address | → | the return with no previous tree | `test/reload/bgp-local-address-abort-accepted.ci` |
| `ip address del` and `ip address add` on the host | → | the address watch, the wake, the gate in `Peer.run` | `test/plugin/bgp-peer-address-wait.ci` |
| commit that moves the address to another interface | → | `decomposeBGPOperations` | `test/reload/bgp-address-move-keeps-session.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A commit removes an address from an interface, and a peer of the new configuration names it as `connection local ip` | The commit is refused with the text of "Before and after" 1: the peer, the address, the interface that had it, and a fix in commands. The running configuration and the session stay as they were | An address no BGP value names is removed as today |
| AC-2 | The same with the value on a group, a grouped peer, a dynamic group, a `session link-local`, and an aggregate `next-hop` | Each is refused, and the text names that value and its owner. Several problems of one commit are listed together | `auto`, no value, `0.0.0.0`, `::` and the source of an RPKI or BMP server never refuse: none of them ties a BGP value to one address |
| AC-3 | A commit disables or deletes the interface or the unit that has the address | It is refused with the same text, and the text says the interface is disabled or deleted | Another enabled interface of the instance that has the address lets the commit pass |
| AC-4 | The same commit also deletes the peer, gives it an address that stays, or sets `auto` | The commit is accepted, and the peer stops or restarts on its new address | Nothing is refused, because no value of the new configuration names the removed address |
| AC-5 | A commit moves the address to another interface of the instance, or changes its prefix length | The commit is accepted. An established session keeps its TCP connection, and its uptime goes on. The listener is open again after the move | A session drops when the address is away longer than its hold time. It is then dormant until the address is there |
| AC-6 | `commit confirmed`, an API commit, a web commit, and a SIGHUP reload with a removed address in use | Each is refused with the text of AC-1, and the daemon runs on with its configuration | `ze config validate <file>` accepts the file: it has no running configuration to compare with. The start of the daemon is not judged by this check for the same reason |
| AC-7 | A confirmed commit added an address, the peer on it existed before, and the operator aborts, or the window ends | The earlier configuration is back in full. The peer goes on while its session lives and is dormant after | No return that Ze makes itself is refused by this check, because a refusal would keep a configuration nobody accepted |
| AC-8 | The address of an established session leaves the kernel, with no commit | The session stays Established for as long as TCP and the hold timer allow | The neighbor or the hold timer may end it. Ze does not |
| AC-9 | A session ends, or a peer starts, while the kernel does not have its address | `show bgp peer` answers `state: idle`, `peer-state: idle-hold`, `state-reason: address-wait` and a detail that names the address. No connection is attempted, and no strict BFD client is made | Other peers run as before. A peer with no named address or `auto` dials as before |
| AC-10 | The address of a dormant peer is back, on any interface of the instance, and for IPv6 after detection | The peer starts at once with no operator, and the session comes up | With a stopped or absent address watch the start comes within 10 s |
| AC-11 | A peer that listens for its neighbor, or waits for its next retry, loses its address | It shows `address-wait` within one pass of the watch, and returns when the address does | A connection that is already open finishes its attempt |
| AC-12 | `disable`, `enable` and `clear bgp peer` on a dormant peer | `disable` shows `operator-shutdown`. `enable` and `clear` make the peer ask at once: it starts if the address is there, and shows `address-wait` if not | None: each command has one of these results, so that the operator always sees why the peer is down |
| AC-13 | A peer is dormant for more than one minute | `ze show doctor` lists `doctor-bgp-peer-awaits-address` with the peer, the address and a fix, and the gauge `ze_peer_address_wait` is 1. Both clear when the peer starts | A shorter wait is not reported by doctor: detection takes a few seconds |
| AC-14 | A dynamic group loses its local address and gets it back | Its listener closes and opens again, and new neighbors connect | Sessions that are established stay, as in AC-8 |
| AC-15 | Graceful restart: the session ends while the address is gone, for longer than the Restart Time | The retained routes of the peer are deleted when the Restart Time ends | Routes stay retained until then, as RFC 4724 Section 4.2 says |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Deletes an address a peer uses and types `commit` | editor -> candidate verifiers -> BGP check -> refusal | `test/reload/bgp-local-address-commit-refused.ci` |
| 2 | Deletes the peer and the address in one commit | editor -> check accepts -> operation graph stops the peer, then removes the address | `test/reload/bgp-local-address-removed-with-peer.ci` |
| 3 | Moves the address to a bond | editor -> check accepts -> interface apply -> address watch -> listener open, session still up | `test/reload/bgp-address-move-keeps-session.ci` |
| 4 | Loses a DHCP lease, then gets it again | kernel -> address watch -> gate -> `address-wait` -> watch -> start | `test/plugin/bgp-peer-address-wait.ci` |
| 5 | Asks why a peer is down | `show bgp peer`, `ze show doctor` | `test/plugin/bgp-peer-address-wait.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestLocalAddressRemovedRefused` | AC-1, AC-2: each holder, the text, several problems at once | |
| `TestLocalAddressRemovedByDisableRefused` | AC-3 | |
| `TestLocalAddressRemovedAccepted` | AC-4 and AC-5: holder removed, changed, set to `auto`; address moved, prefix length changed | |
| `TestLocalAddressUnspecifiedIsNoHolder` | `auto`, no value, `0.0.0.0`, `::` | |
| `TestLocalAddressNoPreviousConfig` | AC-6: one file is not judged | |
| `TestInstanceAddresses` | the addresses of one instance: loopback, VLAN unit, disabled unit, another instance | |
| `TestCandidateVerifiersOnReturnGetNoPrevious` | AC-7: both causes of a return, and a commit that keeps its previous tree | |
| `TestDisturbedAddressKeepsPeer` | AC-5: no operation for an unchanged peer, named address and `auto` | |
| `TestChangedLocalAddressStillOrdered` | a peer that takes a new address stops before the old one leaves and starts after the new one is there | |
| `TestPeerAddressWaitBeforeStart` | AC-9: state, reason, detail, no dial, no BFD client | |
| `TestPeerAddressWaitWakes` | AC-10: the wake starts the peer with the shortest delay | |
| `TestDormantPeerAsksWithoutWatch` | AC-10: the question every 10 s, with a fake clock | |
| `TestIdlePeerLosesAddress` | AC-11: listening and retry delay | |
| `TestDormantPeerAdmin` | AC-12 | |
| `TestDormantPeerReported` | AC-13 | |
| `TestDynamicGroupHasNoDormantPeer` | AC-14 | |
| `TestDormantPeerKeepsRestartTime` | AC-15 | |
| `TestStateReasonOrderAddressWait` | operator shutdown and prefix limit come before it, filter data after | |
| `TestLocalAddressPresentAnswers` | A-2, Linux network namespace | |
| `TestLocalAddressPresentPerInstance` | A-3, Linux network namespace | |
| `TestEstablishedTCPSurvivesAddressMove` | A-1, Linux network namespace | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| time before the report | a wait longer than 1 minute is reported | 60 s, not reported | N/A | 61 s, reported |

No numeric configuration value is added.

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bgp-local-address-commit-refused` | `test/reload/*.ci` | The commit is refused with its fix, the session stays, and the fix is then accepted | |
| `bgp-local-address-removed-with-peer` | `test/reload/*.ci` | Peer and address go in one commit | |
| `bgp-local-address-sighup-refused` | `test/reload/*.ci` | A reload of an edited file is refused and the daemon runs on | |
| `bgp-local-address-abort-accepted` | `test/reload/*.ci` | An abort brings the earlier configuration back | |
| `bgp-address-move-keeps-session` | `test/reload/*.ci` | The address moves and the session keeps its connection | |
| `bgp-peer-address-wait` | `test/plugin/*.ci` | The address goes and comes back, and the peer reports and returns | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-local-address-dormant-frr` | `test/interop/scenarios/` | FRR | The session ends by the hold timer after the address went, Ze shows `address-wait`, and after the return of the address the session is up with no command. With the gate reverted, the reason is a connect failure and the scenario fails | |

## Subsystems changed

- `internal/component/bgp/reactor` - the question before each start, the wake from the address watch, the reason, the report, the gauge
- `internal/component/bgp/plugin` - a disturbed address stops no peer
- `internal/component/bgp/config` - the check of a commit that removes an address BGP uses, and its doctor code
- `internal/core/networkinstance` - which addresses the interfaces of one instance have in a configuration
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
| 9 | RFC behavior implemented, changed, or newly proven? | No | the peer is in Idle and the withheld event is optional; no requirement row changes |
| 10 | Test infrastructure changed? | No | none |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | no comparison page lists it (search in Public Pages) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` section 14; `docs/architecture/config/apply-ordering.md`; `docs/architecture/hub-architecture.md`; `docs/architecture/bgp/interface-event-reactions.md`; `docs/architecture/behavior/peer-lifecycle.md` |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | none |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | the pages of row 12, and `docs/architecture/doctor-and-health-checks.md` for the new codes; `ai/digests/bgp-reactor.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | the text on a moved address in `docs/guide/config-reload.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/bgp-protocol.md`, `features/configuration-reload.md` | the refusal and the dormant peer are missing | 3 and 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-reload.md` | the table says a removal stops the sessions. The section on a moved address says the session is not stopped, which is false today, and advises two commits | 3 and 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/bgp-peering.md`, `docs/guide/monitoring.md` | the code `address-wait` and the gauge are missing | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/fttp-cpe/index.md`, `website/use-cases/bgp-performance/index.md`: found by a search for "local address", "address moves" and "idle-hold". Not read for this design | the phase reads the two hits and edits one only if it says what a lost address does | 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/nos.md`: the one hit of the same search. Not read for this design | as above | 5 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/peers.md`, `../wiki/configuration-bgp.md` | the list of reasons | wiki sync |

## Design presentation

### What changes

You can no longer delete an address by mistake while BGP uses it: the commit is refused, and the message names the peer and the commands that fix it. When you delete the peer in the same commit, or give it another address, the commit is accepted. When an address goes away in another way, such as a lost DHCP lease, an established session goes on for as long as it can. When it ends, the peer goes to sleep, says that it waits for its address, and comes back by itself when the address is there. A commit that moves an address to another interface no longer restarts the session.

### Before and after

1. **An address in use is deleted.** The operator has peer `customer-a` on `192.0.2.1`, which is on `eth0`. He deletes the address from `eth0` and types `commit`.
   - Before: the commit is accepted. The session stops. The peer tries to connect again and again and shows a connect failure.
   - After: the commit is refused, and nothing changes:

     ```
     bgp peer customer-a connection local ip: this commit removes 192.0.2.1 from interface eth0, and no other interface has it
       why: the BGP session of customer-a uses this address and could not come back without it
       fix: keep the address on an interface, or change the peer in the same commit: "set bgp peer customer-a connection local ip <address>" or "delete bgp peer customer-a"
     ```

2. **An address moves in one commit** from `eth0` to `bond0`.
   - Before: Ze stops the session, moves the address and starts the session. All routes of the neighbor go and come back.
   - After: the session stays up. `show bgp peer` shows an uptime that goes on.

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

5. **An abort of a confirmed commit.** The confirmed commit added `192.0.2.1`, and a peer that existed before names it. The operator aborts.
   - Before: the address goes, and the peer tries to connect from it again and again.
   - After: the abort is never refused. The address goes, and the peer waits as in 3.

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
| `docs/architecture/config/apply-ordering.md`, "Phases 2 and 5, for BGP" | "A commit that disturbs an address stops the BGP sessions bound to it before the address leaves the host and starts them after it arrives." | A disturbed address stops no BGP session. A peer whose own settings change is still ordered around its address. An address the commit deletes is not in use, because the check refused it otherwise |
| `docs/architecture/config/apply-ordering.md`, "Phases 2 and 5, for BGP" | "A peer whose source address the kernel picks is stopped too." | Such a peer goes on. If its address is gone, the session ends by itself and the next one uses another address (choice C-4) |
| `docs/architecture/config/apply-ordering.md`, "When a binder is disturbed" | "Apply. Stop the binder, then start it" | The table keeps the rule for other binders and has a line for BGP |
| `docs/architecture/core-design.md`, section 14 | "draining sessions when addresses disappear" | BGP follows the kernel's address table: it closes and opens listeners, keeps established sessions, and holds a peer whose address is absent |
| `docs/architecture/hub-architecture.md`, "Design decisions", 2026-12-14 | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits. Apply interfaces, then SSH, then eligible routing changes by configured RIB distance. Measure one second between the beginnings of successive protocol applies." | The row stays. A new row of the later date says that BGP needs no stop before an address move |

`docs/guide/config-reload.md` is corrected too. Its text on a moved address is false today, and under choice C-2 its first sentence becomes true.

### Choices for Thomas

He is away. The work goes on with the recommended option of each row. That is not his ruling, and his answer replaces it.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Which BGP values block the removal of an address. Example: no session uses `192.0.2.9`, but an aggregate for `198.51.100.0/24` has `next-hop 192.0.2.9`, and the operator deletes that address from its interface | (a) recommended: also `session link-local` and the `next-hop` of an aggregate. The commit is refused, because the neighbors would send traffic to an address nobody has. (b) only the local address of a peer or a group. The commit is accepted, and that traffic is lost with no message | open; work goes on with (a) |
| C-2 | Whether a session restarts when one commit moves its address, or changes its prefix length. Example: `192.0.2.1/24` moves from `eth0` to `bond0` | (a) recommended: no. The session stays up, as you said for a bond. (b) yes, as today. The neighbor sees a Cease, and all its routes go and come back. The phase that changes the operations is then dropped, and only the page is corrected | open; work goes on with (a) |
| C-3 | Whether `rollback 3` and `commit` may remove an address in use. Example: revision 3 has the peer and no interface with its address | (a) recommended: it is judged like each commit and refused, because the operator chose it and can correct it first. Only the returns Ze makes itself are always accepted: the end or abort of a confirmed commit, and the undo of a failed reload. (b) a rollback is always accepted, and the peer then waits for its address. Ze must then record that a candidate came from a rollback | open; work goes on with (a) |
| C-4 | A peer with `auto` or no local address, when a commit deletes an address. Ze does not know from the configuration whether the session uses it. Example: the kernel chose `192.0.2.1`, and the commit deletes it | (a) recommended: the session is not stopped. If it used that address it ends when its hold time ends (90 s with the usual values), and the next one takes another address. This follows your ruling that a lost address stops no established session. (b) as today: each deleted address restarts each such peer. Recovery takes seconds, and peers that did not use the address restart too | open; work goes on with (a) |
| C-5 | A daemon that starts before DHCP has brought the address of a BGP peer. Today the listener rule calls this address a mistake, because no configured interface has it. Example: the router reboots, and the lease comes 5 seconds after BGP starts | (a) recommended: a spec of its own teaches the listener rule that a DHCP or PPP interface can still bring an address. The reason to separate it: it changes what a start refuses, which neither ruling names. (b) this spec does it, with one more phase in the interface component | open; work goes on with (a) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register a check that answers nothing, add the gate with an answer that is always yes, write the five wiring tests
   - Tests: the tests of the Wiring Test table
   - Verify: each test reaches its entry point and fails for the missing behavior
2. **Phase: kernel facts** -- the probe, and the three network-namespace tests
   - Tests: `TestLocalAddressPresentAnswers`, `TestLocalAddressPresentPerInstance`, `TestEstablishedTCPSurvivesAddressMove`
   - Verify: A-1, A-2 and A-3 are confirmed or broken before a later phase relies on them. A broken A-1 goes back to choice C-2
3. **Phase: the commit check** -- the addresses of an instance, the check, its text and code, the return with no previous tree; the refusal in `config-reload.md`, `interface-event-reactions.md` and the feature declaration
   - Tests: `TestInstanceAddresses`, the `TestLocalAddress...` unit tests, `TestCandidateVerifiersOnReturnGetNoPrevious`, the four functional tests on refusal and acceptance
   - Verify: AC-1 to AC-4, AC-6 and AC-7
4. **Phase: the dormant peer** -- the gate, the wake, the 10 s question, the reason, the detail, the doctor row, the gauge, the log lines; `core-design.md`, `peer-lifecycle.md`, `bgp-peering.md`, `monitoring.md`, the doctor page
   - Tests: the peer tests, `bgp-peer-address-wait`, `bgp-local-address-dormant-frr`
   - Verify: AC-8 to AC-15
5. **Phase: a moved address** -- remove the replacement for a disturbed address; correct `apply-ordering.md`, `hub-architecture.md`, `config-reload.md`. It comes after the dormant peer, which catches a session that a move ends
   - Tests: `TestDisturbedAddressKeepsPeer`, `TestChangedLocalAddressStillOrdered`, `bgp-address-move-keeps-session`. The present tests that expect a stop and a start are rewritten to the new rule, each with its reason, and judged by the test judge
   - Verify: AC-5

The phase of the dormant peer does not depend on the commit check. `spec-vpp-failure-lifecycle.md` needs phases 2 and 4, and child 4e-2 needs all.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | the check reads holders from the NEW tree and lost addresses from the difference; the gate comes before the strict BFD client; no path stops an established session for an address |
| Naming | `address-wait`, `ze_peer_address_wait`, `doctor-bgp-peer-awaits-address` read alike in code, YANG text and pages |
| Data flow | the core package names no protocol; the peer asks the kernel and does not trust the wake |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line, every `Warn`/`Error` line and raise names the code the Integration Checklist's doctor row lists, and each doctor check carries `Fix` at the phase that holds its state (`ai/rules/user-facing-errors.md`) |
| Rule: one instance as a parameter | no function of this spec assumes the default instance inside its body |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The registered check | the unit tests of `internal/component/bgp/config`, and the refused commit in `bgp-local-address-commit-refused` |
| The dormant peer | `bgp-peer-address-wait` and the interop scenario |
| No stop for a disturbed address | a search for `peerBindingDisturbed` finds nothing |
| Corrected pages | a search of `docs/` for "draining sessions when addresses disappear" and "use two commits" finds nothing |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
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
- The stop before an address move protected against a session that holds an address the host lost. With the check, such an address can only come back or move. With the gate, a peer that starts too early waits.

### What the waiting specs get, and where this spec differs

| Spec | Point | Answer here |
|------|-------|-------------|
| `spec-vpp-failure-lifecycle.md` | dormant peer: Idle, a second reason on `idle-hold`, wake by the watch, after detection for IPv6 | as it expects |
| `spec-vpp-failure-lifecycle.md` | whether a move restarts the session | it does not (choice C-2) |
| child 4e-2, K-19 | holders, the accepted commits, an address moved to another instance is lost | as it expects; the narrower list is choice C-1 |
| child 4e-2, K-19 | "A peer with no stated local address, or with `auto`, stops for each disturbed address" | **differs**: it is not stopped (choice C-4). The sentence of K-19 follows this spec |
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
| Every peer without a session asks for itself on a wake | the watch passes the address that arrived | the question is cheap, and a peer cannot miss a notice that was spelled in another way |
| `enable` and `clear` do not force a dial | dial once on a manual start | the kernel refuses the connection for certain, and the reason would change to a connect failure |

## Known Limitations
- A daemon that starts before DHCP or PPP has brought the address of a peer follows today's listener rule (`listen_wait.go`), which does not know that such an address will come. Choice C-5 decides where this is done. With its option (a), the work needs a spec of its own, which does not exist yet.
- `ze config validate <file>` cannot see that an address was removed.
- Each other protocol keeps its present behavior for a lost address (`spec-apply-refuses-to-destroy-live-session-state.md`).

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 8.2.2, Idle, and Section 8.1.2, AutomaticStart | Peer with a local address the router does not have: the FSM is in Idle, refuses connections and holds no resources. The optional AutomaticStart comes when the address is there | `disable` and `enable` stay the manual events | `TestPeerAddressWaitBeforeStart`, `TestPeerAddressWaitWakes` | `TestDormantPeerAdmin` |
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
- [ ] AC-1..AC-15 all demonstrated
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
