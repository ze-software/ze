# Spec: ipsec-tunnel-traffic-never-in-clear

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | Ze sends the traffic of a tunnel that is down in the clear when a later `bypass` names it, when the tunnel does not name its networks, and on VPP under `unmatched bypass` |
| RFC gaps | - |
| Depends | `spec-commit-return-is-never-refused` (phases 1 and 3, which refuse commits). The order is 1, 4, 3, so phase 4 depends on it through phase 1, and phase 3 through both |
| Split from | `spec-ipsec-tunnel-traffic-never-in-clear` |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas ruled on 1 January 2027 (voice-transcribed, `plan/records/ruling-ipsec-drops-rather-than-leaks.md`): "If you must go through the tunnel, you must go through the tunnel." `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "Tunnel traffic goes through the tunnel or is dropped", lists the moments where Ze does not do that. This spec was split on the same day, and its name stays with the part that is here. The boot of a Linux machine left it on 2 January 2027.

**Built already** (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`):

| What | Where on the page | Commit |
|------|-------------------|--------|
| On the Linux kernel each policy-based tunnel that names its networks has a permanent entry that drops its traffic, the *hold*, at rank 4294967291, behind every tunnel and every operator entry | "The holds" | `67e2b236cf` |
| The rules stay over a planned restart. The next engine takes them over, on both dataplanes. `ze ipsec hold remove` takes them out | "The rules that outlive ze" | `6a3ad575c5`, `52c6aa1bd7` |
| The forward entry of a tunnel takes what another tunnel brought. The commit judges a `discard` between two tunnels | "Decisions", "The holds" | `dff9290b98` |

**Goal:** close these moments:

| # | Moment | Today | After | Phase |
|---|--------|-------|-------|-------|
| 1 | The tunnel is down, and a later `bypass` names the packet | No, on both dataplanes | Closed: Linux, then VPP | 1, 4 |
| 2 | An unnamed tunnel is down: nothing says which networks are behind it. `unmatched bypass` or another tunnel lets its traffic out | No, on both | Closed: the commit is refused | 3 |
| 3 | An unnamed tunnel is down, and a `bypass` lets out what can be its traffic, such as one for a DNS server | No, on both, and nothing is said. Ze cannot know whether the packet belongs to the tunnel | Closed: the commit is refused | 3 |
| 4 | The tunnel is down, `unmatched bypass`, on VPP | No | Closed for a tunnel that names its networks. Moment 2 has the other ones | 4 |

Phase 2 is a spec of its own since 2 January 2027, `spec-ipsec-refused-commits-keep-the-rules`. The numbers of the other phases stay, because other specs use them. They are built in the order 1, 4, 3.

**With another owner:**

| Moment | Owner |
|--------|-------|
| A commit that deletes or changes a tunnel, or adds the first one, is refused | `spec-ipsec-refused-commits-keep-the-rules` |
| A return to a configuration that ran is refused, by `commit confirmed` or after a failure at the publication | `spec-commit-return-is-never-refused` |
| Ze starts with an unnamed tunnel that a commit would refuse, or returns to such a configuration | `spec-ipsec-holds-at-a-boot`. It is a defect by the ruling. Ze cannot tell the packets of that tunnel from others, so the choice there is to drop all that is forwarded, or to report it as now. Until then `ze doctor` names the peer and what lets the traffic out, and every other commit is refused until the peer is corrected |
| The machine starts, on Linux | `spec-ipsec-holds-at-a-boot`, split off on 2 January 2027 |
| The machine or VPP starts, on VPP | `spec-ipsec-links-wait-for-the-spd`. It lets the WAN link go up without rules after 120 seconds, or when VPP refuses the bind. The ruling forbids both, and that spec has to answer it |
| A stop on Linux, and a route-based tunnel whose route is withdrawn | `spec-ipsec-stop-and-route-based-tunnels`, which waits for Thomas |
| A tunnel in transport mode, on Linux. On VPP the commit refuses it (phase 3) | `spec-ipsec-transport-mode-hold` |
| A commit that changes the dataplane, or adds a tunnel with its way out | `spec-ipsec-holds-before-the-interfaces` |
| Somebody sends a clear packet that Ze puts into a tunnel | `spec-ipsec-forged-clear-packet-enters-a-tunnel` |
| Ze cannot list the kernel's rules at a start, for whatever cause | None. Ze puts nothing in, starts no tunnel, reports it, and tries again every 10 seconds. For a missing `CAP_NET_ADMIN` the log and `ze doctor` give the command that grants it |

**Words.** An *operator entry* comes from `vpn ipsec policy`, and the *final entry* from `vpn ipsec unmatched`. The *rank* is an `order` or a `policy-priority`: the lower number is tried first. A *gate* is the allow that a `bypass` with `direction in` or `both` gets in the OUT lookup of the kernel, from its remote to its local side. It stands at rank 4294967293, behind every tunnel and every hold, whatever the `order` (`spdTransitPolicies`).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - registration
  → Constraint: nothing outside IPsec may name IPsec.
- [ ] `docs/architecture/core-design.md` - Design decisions
  → Constraint: Ze always starts. A hold that cannot go in is reported, and ends nothing.
  → Constraint: Ze started with such a configuration, so an operator must be able to return to it. No refusal of this spec meets a return.
- [ ] `docs/architecture/ike/README.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the moments, the settlement, the release of the old interface
  → Constraint: every writer of the engine state holds `applyMu`.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, "The holds", "One selector and several entries"
  → Constraint: the kernel holds one policy for each selector, direction and `if_id`, whatever the rank. The ledger lets a gate wait behind a hold, and refuses an operator entry beside one.
  → Constraint: no rank may follow from which other peers exist, or a commit that adds a peer touches a running tunnel.
- [ ] `ai/META-DECISIONS.md` - "Code and dependencies"
  → Decision: "When an omission would expose the router or leave behaviour to chance, refuse the config and name what to set". So phase 3 refuses each `bypass` that can let out what belongs to an unnamed tunnel, also one for a part of its remote side.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md`, and RFC 4301 Section 4.4.1
  → Constraint: the operator orders the entries. An entry that he ranks before a tunnel wins with the tunnel up and down.

**Key insights:** (minimal context to resume after compaction)
- While a tunnel is up, its packets go into it. So a hold closes nothing that the tunnel left open.
- A start and a return accept what a commit refuses. So each refusal is a judgement of a commit alone, and `ze doctor` says the same about a configuration that runs.

## Current Behavior (MANDATORY)

**Source files read:** (on 2 January 2027, at `ccd09ffe05`)
- [ ] `internal/component/ike/engine/tunnel_hold.go` - `trafficOf`, `peerHolds`, `tunnelHolds`. VPP has none
- [ ] `internal/component/ike/engine/tunnel_hold_commit.go`, `internal/component/ike/engine/tunnel_hold_session.go` - the warning about an unnamed tunnel, its doctor check, and the check for a commit that cuts its own session
- [ ] `internal/component/ike/engine/discard_between_tunnels.go` - `discardJudge.reorder` names an order that no entry and no other message of the commit has
- [ ] `internal/component/ike/engine/spd_policy.go` - `spdTransitPolicies` gives a `bypass` its gate, and leaves it out when the OUT half of the same entry has its selector
- [ ] `internal/component/ike/engine/spd_order.go` - `spdOrderRefusals` refuses an entry with the whole selector of a hold, and one that ties with the forward entry of a tunnel
- [ ] `internal/component/ike/dataplane/policy_final.go` - `sharesSelector`, `takeOver`
- [ ] `internal/component/ike/engine/apply.go` - `applyConfigLocked` takes the hold of a deleted peer out at once (`pruneHolds`)
- [ ] `internal/component/ike/dataplane/takeover_linux.go` - `installWaitsLocked` holds a hold back that would replace an old tunnel entry, while an old entry that lets packets pass is left
- [ ] `internal/component/ike/dataplane/vpp_holds.go` - a hold made from an old entry, which ends with the tunnel. Ze guesses whose entry it was
- [ ] `internal/component/ike/dataplane/vpp_policy.go` - `vppPriority` negates a rank, and maps each one above 2147483647 to one number
- [ ] `internal/component/ike/dataplane/vpp.go` - `vppUnsupportedSA` refuses transport mode and an `if_id`. No commit does

**Behavior to preserve:**
- A tunnel that is up carries what it carries today, at the same rank against every operator entry.
- An operator entry that ranks before a tunnel wins, with the tunnel up or down.
- A second tunnel, or a route-based one, carries the traffic of the first while that is down.
- Traffic that no tunnel names follows the operator entries and `unmatched`.

**Behavior to change:** the column "After" of the Task.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The holds on Linux, and the ledger of one selector | `tunnelHolds` in `internal/component/ike/engine/tunnel_hold.go`, `policyPlace` in `internal/component/ike/dataplane/policy_final.go` | See "Built already". `sharesSelector` refuses a hold beside an operator entry | Extends: the parts, and VPP. The ranks stay. The ledger changes in one thing: a part may wait behind an operator entry with its selector, so that one takes the place of the other in one request |
| The holds on VPP | `internal/component/ike/dataplane/vpp_holds.go` | Guessed from an old entry, and ends with the tunnel | Replaces for a peer that names its networks: the hold of the configuration. Keeps for an unnamed peer: the hold made from the old entry, and `TunnelInForce` for it alone |
| The judgement of a return | `spec-commit-return-is-never-refused` | Being written | Depends on it: nothing here is built for a return |
| The warning about an unnamed tunnel | `unnamedTunnelWarnings` | Warns about another tunnel and about `unmatched bypass`, on Linux alone. The doctor reports the same | Replaces the warning by a refusal, counts each `bypass` that is a way out too, and covers VPP. The doctor check gets the same condition and stays, for a start and a return |
| The judgement of a `discard` beside the tunnels | `discardJudge` | Names a free order before all tunnels | Extends: a refusal about a `bypass` names its order from the same record, so no two messages name one |
| Static capabilities of a backend | `BackendCapabilities`, `verifyStaticBackendCapabilities` | Refuses at commit what VPP cannot do | Extends: no route-based tunnel and no transport mode |
| The 10 second retry | `retryRefusedFinalEntries` | Tries a refused hold again | Extends: a refused part too |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The hold of a tunnel that is away | `internal/component/ike` | "**A hold ends when the tunnel of its own peer is in force**" | departs | For a peer that names its networks a hold stays behind the tunnel on VPP too, and ends with its configuration. For one that names none the sentence stays true |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The holds | `internal/component/ike` | "A peer with `vti bind`, one in transport mode and VPP have no hold." | departs | VPP gets them. The other two are in specs of their own |
| `docs/guide/ipsec.md` | Traffic of a tunnel that is down | `internal/component/ike` | "unless a `bypass` of yours passes it" | departs | A `bypass` counts only when it ranks before the tunnel |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The holds | `internal/component/ike` | "Every hold has one fixed rank, and so has every delivery entry." | agrees | A part follows from the rank of a `bypass`, and never from another peer |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "In VPP v26.06, `ipsec_add_del_policy` puts a new SPD entry ahead of the entries of its type with the same priority, so of two outbound entries of one priority the one added last is tried first. Inbound, with Ze patches `0106` and `0109`, DISCARD wins at equal priority." | agrees | So each kind of entry gets a number of its own on VPP |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "Of two XFRM policies with one priority that match a packet, Linux v7.3 takes the older one." | agrees | So a part never shares a rank with an entry that it overlaps |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "On Linux v7.3 an XFRM interface drops a packet whose lookup at its if_id gives no SA." | agrees | So an exemption for such an interface opens nothing |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-4.4.1-4] [MUST] Thus, a user or administrator MUST be able to order the entries to express a desired access control policy. (§4.4.1)" | agrees | A `bypass` before the tunnel passes, one behind it does not take what the tunnel names, and a tie is refused |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | This spec carries the row out, and names who owns what stays open |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | Dropping is what happens when nothing else was decided. Where Ze cannot know what to drop, the commit is refused. What is left at a start is named as a defect, with its owner |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | A start refuses nothing of this, and a return is judged as a start |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | Unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | The holds follow `vpn ipsec backend` |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | `vti bind` and `mode transport` with `backend vpp` are such features |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | A start with `vti bind` and `backend vpp` runs, and the doctor reports it |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two reactor commands that write to a peer's session" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "are leaf-lists, so the config editor adds" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only`" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze accepts by default a second BGP session" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze never starts with a policy route" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "rows above stand with the earlier-configuration start path" | agrees | The holds come from the configuration that runs |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | The new scenarios name the capabilities of their siblings |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | `ze config validate` gives the new refusals in the same way |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "runs as one VRF-aware process serving all network instances" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge loads" | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry." | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries" | agrees | Not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged." | agrees | No command is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | The check of today stays. A part drops nothing that the tunnel would not take. A `traffic-selector` that newly names the packets of the session needs `commit confirmed`. No refusal of this spec stops its return |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | A part is a flat policy for each pair, as an operator entry is |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "follow shell key conventions" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "offers adoption when it opens" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | A selector with an `@group` has a part for each pair it stands for |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "may stand alone in any address list and means nobody" | agrees | A selector that stands for nobody has no hold and no part |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse inversion on an empty placeholder" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "stay separate from unary `address-group`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The two 2026-12-18 rows above are superseded" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "for the fixed MSS in firewall" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every service that contacts a configured server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is set on each server, not once for the service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Ze has no built-in server." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "root protection row above stands with" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The shared draft of the session editor" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Pending changes carry no numbers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Ze does not guess the networks of an unnamed tunnel: it refuses, and says what to write |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "clears a shared draft that Ze cannot read" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "confirms a discard that Ze stopped" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "exchanges heartbeats over the SSH connection" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration: each policy-based `vpn ipsec site-to-site peer` in tunnel mode, and the operator entries.

### A `bypass` behind a tunnel (phase 1)

Each hold gets a *part* before every operator `bypass` that overlaps it outbound and ranks behind its peer. The part drops what the two have in common, one number before the `bypass`. The rest of the `bypass` passes. One number before the part stand the entries that pass what the part must not take:

| Passes before a part | When |
|----------------------|------|
| The same selector out of an XFRM interface, as before the holds | A peer binds one |
| ICMPv6 types 135 and 136 of the same addresses | The part covers ICMPv6. Without them no neighbor on the link is found, when a network of the tunnel holds an address of that link |

Both pass only what the `bypass` passes today, so no operator entry loses its place. A part goes in before its `bypass`, and out after it. Its role is `tunnel-hold`.

**Ze makes no part with the selector of an operator entry that is tried before the later `bypass`, when that entry is a `discard`, or a `bypass` that ranks before the tunnel: it decides every packet of that part.** When a commit takes such an entry out, the part replaces it in one request of the kernel, so no packet finds neither. An entry without an OUT half, one with `direction in`, decides nothing there, so its part stays.

| Peers for 10.2.0.0/16, all down unless said | What happens |
|---------------------------------------------|--------------|
| A has 2000, a `bypass` for all ICMP has 3000 | A ping to 10.2.0.7 is dropped at 2999. A ping to the Internet passes |
| A has 1000, the ICMP `bypass` 1500, B 2000 and is up | B carries the TCP traffic. The ping is dropped at 1499, because behind that number the `bypass` would let it out |
| The same with B as a route-based tunnel | B carries both |

| The commit refuses | Why | The fix in the message |
|--------------------|-----|------------------------|
| A `bypass` whose part, or what stands before it, has no free number: an entry or a tunnel that overlaps it is there | Two entries of one rank have no order | The next `order` that keeps its place among the entries that it overlaps. When the numbers behind it are taken too, the name of the entry to move, and its new `order` |
| A `bypass` behind a tunnel that lies inside it: both of its sides are in the named networks | The kernel holds one policy for its selector, and that has to be the part. The entry could pass nothing but the traffic of a tunnel that is down | Remove it, or give it an `order` before the tunnel, which sends this traffic in the clear all the time |

A start refuses nothing. It installs the part, leaves the operator entry out, and reports it. **A return to an earlier configuration is judged as a start:** nothing of this spec refuses it, and `ze doctor` names the entry. `spec-commit-return-is-never-refused` builds that, for every verifier. The refusals of this spec are not built before it. None of them goes into `validateIPsecConfigTree`: a start asks that one which blocks it has to leave out, so it could leave out the whole of `vpn ipsec`.

Two things are said in one line of severity `info`, and the commit goes in:

| The commit has | The line |
|----------------|----------|
| A `bypass` with a part, unless it passes ICMP alone: the ICMP entries of the guide are meant to stand there | `ipsec-bypass-behind-tunnel`. It names the entries, at most three and the count, and says that packets of a tunnel do not take them any more while it is down. Its fix is an `order` before the tunnel, for an operator who wants that traffic in the clear |
| A `discard` behind such a `bypass`, with the selector of its part | `ipsec-discard-behind-bypass`. The entry never decides an outgoing packet. The kernel gets the part, and the inbound half of the entry |

**Phase 1 is for Linux alone.** Until phase 4, VPP gets no part, no refusal and no `info` line of this section. It keeps the holds that it makes from old entries, and a later `bypass` passes there what it passes today. From phase 4 on both refusals apply there too. VPP keeps several entries of one selector, so the second one says there only that the entry could pass nothing else.

Three things follow from what is built since:

| Built | What a part does |
|-------|------------------|
| The list of one selector | A `bypass` that covers the whole tunnel gives a part with the selector of the hold. The kernel has one policy for both, so the part is in force, and the hold waits behind it |
| The takeover | A part with the selector of an old tunnel entry waits as a hold does, until the last old entry that lets packets pass is gone. The old entry drops the traffic meanwhile |
| The judgement of a `discard` | The order that a refusal names is free, and no other message of the same commit names it. The warning `ipsec-discard-behind-tunnels` says today that a later `bypass` can pass a packet of a hold. It stops saying so |

### An unnamed tunnel (phase 3)

The warning of today becomes a refusal. The commit is refused when something lets the traffic out while the tunnel is down:

| Way out | Linux | VPP |
|---------|-------|-----|
| `unmatched bypass` | Yes | Yes |
| Another policy-based tunnel that can bring its packets | Yes | No: VPP has no delivery entry |
| A `bypass` behind the peer, tried outbound, for all that can be on its remote side, as the ICMP entries of the guide are, or for a part of it, such as one DNS server | Yes | Yes |
| The gate of a `bypass` with `direction in` or `both`, the default, when it can match a packet of the unnamed selector | Yes, whatever its `order` | No: VPP has no gate |

Without a `traffic-selector` every address can be on the remote side. With one prefix on both sides it is that prefix.

**On Linux a `bypass` with `direction in` or `both` is a way out whatever its `order`, because its gate in OUT stands behind every tunnel.** What comes from its remote side for a host behind `branch` goes into the tunnel while that is up, and takes the gate while it is down, also under `unmatched discard`. A tunnel that names its networks has its hold before the gate, and an unnamed one has no hold. Three kinds are no way out by the gate:

| The entry | Why |
|-----------|-----|
| One with `direction out` | It has no gate in OUT |
| One with `direction both`, and the same prefix and the same port on both sides, such as the ICMP entries of the guide | The gate has the selector of its own OUT half, and Ze leaves it out. The check asks `spdTransitPolicies` for the gates, and does not compare the prefixes itself |
| One whose local side is one address, and a peer has that address as its `local-address` | It is an address of this router, so no packet for it is sent on, and the gate passes nothing. Its OUT half still counts when it stands behind the peer. `ikeLocalAddresses` reads the address from `vpn ipsec` as it is written, so the commit, `ze config validate` and `ze doctor` give one answer |

A `bypass` for another address of this router is refused, although its gate passes nothing either: with `local-address auto`, or for an address of the LAN side, `vpn ipsec` does not say that the address is the router's. The message for a gate alone says what is always true: the entry also passes packets that are forwarded from its remote to its local side, and only after every tunnel was tried.

**The fix is a `traffic-selector` that names both sides.** The message names selector 1, or the one that has the same prefix on both sides. It offers another fix beside it only when that closes every way out:

| The ways out | Beside the `traffic-selector` |
|--------------|-------------------------------|
| `unmatched bypass` | `set vpn ipsec unmatched discard` |
| A `bypass` behind the peer, on VPP, or on Linux when its gate is no way out | An `order` before the tunnel, for an operator who wants that traffic in the clear all the time, with the tunnel up too |
| Both of them | Both commands |
| A gate that is a way out, or another tunnel, alone or with others | Nothing |

A `bypass` behind the peer can lie inside the networks that the operator then names, and phase 1 refuses it there. Both of its sides have to be in them. So when neither side is every address, the message adds the command that removes the entry, for that case. An entry for every address gets a part and the `info` line.

`vti bind` and `mode transport` with `backend vpp` are refused too, because VPP has neither, and such a tunnel never comes up.

A start refuses nothing of this, and `ze doctor` names the peer. **A return to an earlier configuration is judged as a start,** as in phase 1, and the refusals of this phase also wait for `spec-commit-return-is-never-refused`. But every other commit checks the whole configuration. So on a router that has such a peer already, each commit is refused until the peer is corrected, also one that changes something else.

### Holds on VPP (phase 4)

`vppPriority` gives every number above 2147483647 one value, and VPP tries the newer of two equal ones first. So the mapping changes: a rank up to 2147483647 becomes 2147483646 minus it, and the ranks at the end keep their distance to the final entry, which stays last. The IKE entries stay first. `show vpn ipsec dataplane policy` turns the numbers back, so an operator reads the same ranks on both dataplanes.

The holds and parts of the configuration then go into VPP before the operator entries, outbound and, as today, inbound. They replace the holds that Ze makes from old entries, for each peer that names its networks.

**For a peer that names no networks, the hold from an old entry stays as it is, until the tunnel of that peer is in force. `TunnelInForce` stays for it alone.** The old entry has the selector that was negotiated, and the configuration cannot give it. Ze can start with such a peer, and without that hold its traffic could leave after a restart or a kill, under `unmatched bypass` or through a later `bypass`.

This phase comes after phase 1. The hold of the configuration stands behind a later `bypass`, and the hold from an old entry stands before it. So without the parts, a ping that VPP drops today after a kill would leave in the clear. With the parts, the two refusals of phase 1 apply on VPP too.

Until `spec-ipsec-refused-commits-keep-the-rules` is built, the hold of a deleted peer leaves VPP when every plugin has applied the commit, as the earlier holds do today. So when such a commit is refused at its publication, that traffic can leave until the earlier configuration is back.

### Transformation Path
1. Configuration to peers, in the parser of today.
2. Peers and operator entries to holds and parts, in pure functions. The commit check and the engine call the same ones.
3. Entries to the dataplane, through `InstallPolicy`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Configuration to dataplane | `InstallPolicy` | No |

### Changed-Wire Census

No protocol message and no JSON key changes. Two values change: the priority of an entry in VPP, and which entries have the role `tunnel-hold`.

**Search evidence:** searched `PolicyRoleTunnelHold`, `vppPriority` and `MinInt32` in `internal/component/ike` on 2027-01-01. Positive control: `policyRoleNames` is found.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Priority of a VPP entry | writer | `internal/component/ike/dataplane/vpp_policy.go`, `vppPriority` | The one place | The new mapping |
| Priority of a VPP entry | reader | `policyInfoFromVPP` in `internal/component/ike/dataplane/vpp_readback.go`, `isVPPFinalEntry`, the stand-in of the tests, `internal/le/test/deployment/` | Each compares with the old numbers | They change with it. What an older Ze left differs and goes in the settlement |
| `role` of `show vpn ipsec dataplane policy` | writer | `policyRoleNames` in `internal/component/ike/dataplane/policy_role.go` | The one list | No new name |
| `role` of `show vpn ipsec dataplane policy` | reader | The tests and lab checks that count policies, operators and API clients | `test/ipsec/`, `internal/le/interoplab/ipsec/` | Each phase lists and changes those that it reaches |

### Integration Points
- `pruneHolds` - takes the parts out with the holds.
- `unnamedTunnelWarnings` - its condition, with the `bypass` entries that are a way out, is that of the refusal.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The engine uses the dataplane contract |
| No unintended coupling (components stay isolated) | Yes | Only IPsec changes |
| No duplicated functionality (extends existing, does not recreate) | Yes | One projection, one ledger and one takeover. The guess of `vpp_holds.go` stays for unnamed peers alone |
| Zero-copy preserved where applicable (refs, not copies) | N-A | No packet path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No command, view or handler is added |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | `policyRoleNames` has the role already |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The leaks are as read | The code. None of these moments was run | There is nothing to close at that moment | Each phase first runs its lab check red | unvalidated |
| A-2 | The kernel asks the policies for a neighbor message that it sends itself, so a part or a hold can drop it | The judge's reading. Not run | The two ICMPv6 entries are not needed | `TestPartLeavesNeighborDiscovery`, which also asks the built holds for a network with an address of the link. When a hold drops them, the same two entries go before the holds | unvalidated |
| A-5 | VPP orders entries by the new numbers as by the old ones, and finds its neighbors without a rule for them | It sorts a signed 32-bit number, and negative ones work today. The second was not read | The mapping changes again, in phase 4 alone. VPP has no ICMP type in a rule, so a part there leaves ICMPv6 alone. The source of its IPv4 lookup and a run disagree on entries with the same addresses and other protocols (Facts of `ipsec-8`, 2027-01-01) | `TestVPPRanksStayApart` on a real VPP | unvalidated |
| A-6 | The gate leaks as read: a forwarded packet passes FWD by the `bypass`, and takes the gate in OUT when the tunnel is down | `spdTransitPolicies`, and the ranks. Not run | A `bypass` before an unnamed tunnel is no way out, and its refusal goes | `TestGateIsAWayOutOfAnUnnamedTunnel`, red before phase 3 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A part or a hold stops a tunnel that is up, or its backup | A tunnel carries nothing | The part is behind its tunnel, and the exemption before it (AC-1, AC-2) |
| R-3 | Commits are refused that are accepted today, and many test configurations name no networks | Red tests in phase 3 | The message has the fix, a start is never refused. Every configuration of the repository that the rule reaches changes in that phase |
| R-4 | Tests expect a guessed hold, or the old numbers of VPP | Red tests | Each such change goes to the test judge, with this spec as its source |
| R-5 | Many selectors and many `bypass` entries multiply the parts | A slow commit | Measured: milliseconds for hundreds of policies (Facts of `ipsec-8`, 2026-12-14) |
| R-6 | A refusal keeps an operator out of the configuration that Ze started with | A `commit confirmed` that does not come back, and a commit that fails until Ze restarts | `spec-commit-return-is-never-refused` comes first, and AC-3 and AC-5 run both ways back. That spec waits for an answer of Thomas (its C-1). When he answers no, phases 1 and 3 go back to design, and phase 4 waits with phase 1 |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The traffic of a tunnel stops while it is up, or the traffic of a tunnel that was deleted is still dropped |
| How is it reverted? | `sudo ze ipsec hold remove` with Ze stopped, then a revert of the phase. Each phase is one revert |
| Who else touches this path? | The specs of "With another owner", OSPFv3 in the dataplane package, and `plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md`, which changes the undo inside one apply |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A commit with a `bypass` behind a tunnel | → | The parts | `test/ipsec/ipsec-bypass-behind-a-tunnel.ci` |
| `ze config validate` with an unnamed tunnel | → | The refusal | `test/parse/ipsec-unnamed-tunnel-refused.ci` |

## Acceptance Criteria

"Dropped" means: the capture of the WAN shows no packet with an address of the protected networks outside ESP, and the sender gets no answer.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A tunnel is up, on Linux and on VPP, with a `bypass` behind it, and narrowed by the far end. And IPv6 networks of a tunnel that hold an address of the link | It carries packets both ways, and a rekey loses none. What the far end narrowed away is dropped. Hosts on the link answer with the tunnel down | Neighbor messages, because they stay on the link |
| AC-2 | The three examples of "A `bypass` behind a tunnel", on Linux and on VPP (without the route-based one) | As the table says. With every tunnel down all of it is dropped. The commit has one `info` line for the `bypass` entries that are not ICMP alone | The traffic of the `bypass` that no tunnel names, and a `bypass` that ranks before the tunnel |
| AC-11 | The ICMP `bypass` of the guide, and a `discard` for the pings between the two offices, with the selector of the part: before the tunnel, between the tunnel and the `bypass`, and behind the `bypass`. Then a commit takes the `discard` out | Each commit goes in, the third one with one `info` line. While the tunnel is down no ping leaves, also during the last commit. On VPP the part goes in before the `discard` goes out. Before the tunnel, the `discard` drops the pings with the tunnel up too | None |
| AC-3 | Each row of "The commit refuses" in that section, and one where the numbers before and behind the `bypass` are taken | The commit and `ze config validate` are refused. What the message names is then accepted, and a ping of a tunnel that is down is dropped. A start with that file runs, and `ze doctor` names the entry. Ze started with such a configuration, and the fix is committed with `commit confirmed` and not confirmed. In another run the fix fails at the publication. Each time the earlier configuration is back, `ze doctor` names the entry, and the next commit that has the fix works | Entries with neighboring orders that no packet can both match are accepted |
| AC-5 | An unnamed tunnel with each way out of "An unnamed tunnel", on Linux and on VPP. Among them a `bypass` for one DNS server behind the peer, and on Linux one before it with `direction both` and one with `direction in`. And two ways out at once | The commit and `ze config validate` are refused, and name the peer, each way out and each fix. With a gate that is a way out, the `traffic-selector` is the only fix named. Each fix is then accepted, with the exceptions in the table below. A start runs, and `ze doctor` names the peer. The two ways back of AC-3: each time the earlier configuration is back, `ze doctor` names the peer, and the next commit that has the fix works | Accepted as it is: the peer under `unmatched discard`, with no `bypass` behind it, and on Linux with no gate that is a way out, and without another policy-based tunnel that can bring its packets. A `bypass` before the peer that is no way out passes what it names, with the tunnel up and down: on VPP each one, and on Linux one with `direction out`, with the same prefix and port on both sides, or with the `local-address` of a peer as its local side |
| AC-6 | `vti bind`, and `mode transport`, with `vpn ipsec backend vpp` | The commit is refused, and says that VPP has no such tunnel, and to use a `traffic-selector` in tunnel mode | None: such a tunnel never comes up today |
| AC-7 | VPP with `unmatched bypass`, a tunnel that is down, never was up, or was up before a kill, and VPP restarts under Ze. With a `bypass` behind the tunnel, after a kill | The traffic is dropped until the tunnel carries it. `show vpn ipsec dataplane policy` lists the hold at 4294967291, before the final entry | Traffic that no tunnel names passes |
| AC-9 | The kernel or VPP refuses a part or a hold | A commit is refused, and the running rules stay. A start runs on, reports `doctor-ipsec-spd-install-refused`, and tries again every 10 seconds | The traffic of that peer can leave until the retry succeeds |
| AC-10 | VPP, and an unnamed tunnel with `unmatched bypass` or a `bypass` behind it, in the configuration that Ze starts with. Ze restarts, or is killed | What the old tunnel carried is dropped until the tunnel of that peer is in force, and then carried | When the tunnel goes down later, the traffic can leave until the peer is corrected: the row on such a start in "With another owner" |

When a fix of AC-5 is not accepted at once:

| The configuration | What the next commit says |
|-------------------|---------------------------|
| The named networks hold both sides of a `bypass` behind the peer | The refusal of AC-3 for that entry, whose fix is then accepted |
| A second unnamed peer | The same refusal, for that peer |
| The `traffic-selector` newly names the packets of the committing session | `commit confirmed` is needed, as today |

AC-4 and AC-8 are in `spec-ipsec-refused-commits-keep-the-rules`, with numbers of its own.

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Keeps the ICMP entries of the guide, and a far end goes down | Parts, kernel | `tunnel-traffic-never-clear` |
| 2 | Has a `bypass` for a DNS server behind a tunnel that names no networks | The refusal, and each fix | `ipsec-unnamed-tunnel-refused` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPartsOfAHold` (`engine`) | AC-2: the examples, two peers with one selector, a `bypass` that covers the whole tunnel, what passes before a part, no part for a `bypass` before the peer or for a gate, and each place of a `discard` in AC-11 | |
| `TestPartTakesThePlaceOfAnOperatorEntry` (`dataplane`, integration) | AC-11: one request when the entry goes, and one when it comes | |
| `TestPartStopsTheBypassOfADownTunnel` (`engine`, integration) | AC-2 with packets, IPv4 and IPv6 | |
| `TestPartLeavesNeighborDiscovery` (`engine`, integration) | AC-1, A-2, for a part and for a hold | |
| `TestPartWaitsForTheTakeover` (`engine`) | AC-2 at a start beside old rules: when a part goes in | |
| `TestPartRefusals` (`engine`) | AC-3, and that each named fix is accepted | |
| `TestBypassBehindATunnelIsSaidOnce` (`engine`) | AC-2, AC-11: each `info` line, and silence for ICMP alone | |
| `TestReturnToARefusedConfiguration` (`engine`, with the real plugin server) | AC-3, AC-5, R-6: both ways back. Phases 1, 4 and 3 each add their cases | |
| `TestUnnamedTunnelIsRefusedWhenItCanLeak` (`engine`) | AC-5, one case for each way out and backend, one for two at once, and one for a `traffic-selector` other than 1. A `bypass` before the peer: refused on Linux with `direction in` and `both`, and accepted with `direction out`, with the same prefix and port on both sides, when it can match no packet of the unnamed selector, and on VPP. Equal prefixes with a local port alone: refused. A `bypass` whose local side is the `local-address` of a peer: accepted before the unnamed peer, refused behind it, and refused with `local-address auto` | |
| `TestGateIsAWayOutOfAnUnnamedTunnel` (`engine`, integration) | AC-5, A-6 with packets: a `bypass` before the peer, the tunnel down, `unmatched discard` | |
| `TestVPPRefusesTunnelsItDoesNotHave` (`engine`) | AC-6 | |
| `TestVPPRanksStayApart` (`dataplane`, and on a real VPP) | A-5, AC-7: the order of each kind, and the way back to Ze's numbers. An ICMP part, a `bypass` and the hold with the same addresses, and a TCP packet: the hold drops it | |
| `TestVPPHoldsOfTheConfiguration` (`dataplane`) | AC-7: a start, a commit and a replay, with the hold before the bind | |
| `TestVPPUnnamedPeerKeepsItsOldHold` (`dataplane`) | AC-10 | |
| `TestVPPPartRefusals` (`engine`) | AC-3 with `backend vpp`: both refusals, and that each named fix is accepted | |
| `TestVPPPartGoesInBeforeTheDiscardGoesOut` (`engine`) | AC-11 on VPP: each place of the `discard`, and the order of the requests when a commit takes it out | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `order` of a `bypass` behind a peer of 2000, when nothing passes before its part | 2002 and up | 2147483647 | 2001 | N/A, the YANG range ends there |
| The same with an XFRM interface bound, or for ICMPv6 | 2003 and up | 2147483647 | 2002 | N/A, as above |
| A rank on VPP | 0 to 2147483647, and 4294967290 to 4294967295 | 4294967295 | -1 | N/A, the largest number that Ze uses |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-bypass-behind-a-tunnel` | `test/ipsec/ipsec-bypass-behind-a-tunnel.ci` | The part is listed. A `bypass` without a free number is refused, and the named fix accepted | |
| `ipsec-unnamed-tunnel-refused` | `test/parse/ipsec-unnamed-tunnel-refused.ci` | The refusal for `unmatched bypass` and for the DNS server, and each fix | |

### Interop Tests (Scope: protocol)

No message on the wire changes. The proof is packets on a cable: a sender, a capture on the WAN, and a count of clear packets. Each new scenario is red before its phase.

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `tunnel-traffic-never-clear` | `test/interop-ipsec/scenarios/` | strongSwan | Linux: AC-2, AC-11 | |
| The three `hub-spoke` scenarios, and `planned-restart-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | What is built stays. Green before and after phase 1 | |
| `ipsec-wireguard-vpp-memory`, new check `ipsec-bypass-behind-a-tunnel` | `internal/le/test/deployment/` | Ze with the kernel backend | VPP v26.06: AC-2, AC-7, AC-10, AC-11. Its checks after a kill and a restart stay green, with no expectation weakened | |

## Subsystems changed
- `internal/component/ike` - the parts, the refusals, the ranks and holds on VPP

How `ike` learns that a configuration is a return belongs to `spec-commit-return-is-never-refused`, with the directory that changes for it.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting is added |
| YANG validation constraints | No | As above |
| YANG custom validators | No | The commit check of today gains the refusals |
| CLI commands/flags | No | None is added |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No setting |
| Functional test for new RPC/API | N-A | No RPC. The `.ci` files prove the commits |
| Pipe completeness | N-A | No command |
| Env var registration | No | None |
| Doctor check for runtime dependencies | No | No new dependency |
| Doctor code per problem class | Yes | No new code. `doctor-ipsec-spd-install-refused`, `doctor-ipsec-tunnel-unnamed`, `config-plugin-verify` for a start with a refused configuration |
| Prometheus counters/metrics | No | The state of each tunnel has its metric |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md` |
| 2 | Config syntax changed? | No | No setting changes |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | - |
| 5 | Plugin added/changed? | No | No plugin is added |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md`, `docs/guide/vpp.md` |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | - |
| 9 | RFC behavior implemented, changed, or newly proven? | No | The gaps of RFC 4301 are about unmatched packets, and stay |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the new scenario |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See "Public Pages" |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-7-ikev2-engine.md` (each phase changes its rows of the table of moments. Phase 3 adds a row for a `bypass` behind an unnamed tunnel, and one for a start with such a configuration), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (a part has the role `tunnel-hold` and no fixed rank, so phase 1 corrects "Every hold has one fixed rank" to "Every hold has one fixed rank, and a part has the rank before its `bypass`") |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages of row 12, and `docs/architecture/ike/ipsec-dataplane-inspection.md`. Run `./le spec citation anchors` at each phase |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The ICMP entries and the examples without a `traffic-selector` in `docs/guide/ipsec.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | When tunnel traffic is dropped | Each |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, `docs/guide/vpp.md` | "Traffic of a tunnel that is down", and the ICMP entries. In phase 1 also the paragraph that begins "A `bypass` with an order after a peer passes the traffic of that peer in the clear while its tunnel is down": such a `bypass` then passes what no tunnel names, and only one that ranks before the peer passes its traffic. And "To stop the packets only while the tunnel is down", which Ze then does beside a later `bypass` too. In phase 3: what is refused beside an unnamed tunnel | Each, with its code |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/site-to-site-vpn/index.md` | To be read for a peer without a `traffic-selector` | 3 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `grep -in ipsec` of the three pages finds no row on a tunnel that is down | Nothing | - |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md`, `../wiki/vpp.md` | They follow the guides | wiki sync |

## Design presentation

### What changes

The traffic of a tunnel that is down is dropped also when a wider `bypass` of yours stands behind the tunnel. VPP does the same as the Linux kernel. Only a `bypass` that you rank before the tunnel sends its traffic in the clear.

**Ze then refuses configurations that it accepts today.** Until such a configuration is corrected, every commit on that router is refused, also one that changes something else. A router that starts with one runs as today, and `ze doctor` names what to correct. No refusal of this spec stops a return. What can still stop one is in `spec-commit-return-is-never-refused`.

**In practice, each tunnel has to name its networks.** One that does not stays accepted only when nothing can let its traffic out. On Linux a `bypass` with the default `direction both` can let it out, because it also passes forwarded packets from its remote to its local side. One for your SSH or BGP session is accepted when it ranks before the tunnel, and its local side is the `local-address` of a peer. For another address of the router Ze cannot tell, and refuses it beside such a tunnel.

Each message names the peer or the entry. Here the peer is `branch` with `policy-priority` 2000. R4 and R5 are for Linux first, and for VPP once it drops the same packets:

| # | Ze refuses | Today | What you read |
|---|------------|-------|---------------|
| R1 | A tunnel that does not say which networks are behind it, with `unmatched bypass` (example 4) | Accepted. Linux warns, VPP says nothing | See example 4 |
| R2 | On Linux, such a tunnel beside another one that can bring its packets (example 5) | Accepted with a warning | See example 5 |
| R3 | Such a tunnel with a `bypass` behind it, for every address or for a part, such as one DNS server (example 6). On Linux also with a `bypass` before it that has `direction in` or `both`, unless its local side is the `local-address` of a peer. The ICMP entries of the guide are accepted before it, and then pass pings in the clear all the time | Accepted, and nothing is said about the `bypass` | See example 6 |
| R4 | A `bypass` behind a tunnel that leaves no free `order` for the rule that drops the tunnel's packets | Accepted, and nothing is said. An entry that also meets the forward entry of the tunnel, as the ICMP entries of the guide with `order 2001` do, is refused already, with `order 2002` | "`vpn ipsec policy ping` (bypass, order 2001) leaves no order before it for the rule that drops the packets of the tunnel of peer `branch` while it is down, so they would leave in the clear. Use `set vpn ipsec policy ping order 2002`". When the next orders are taken too, it also names the entry that has to move: "and `set vpn ipsec policy web order 2003`" |
| R5 | A `bypass` behind a tunnel that lies inside it | Accepted, and nothing is said | "`vpn ipsec policy backup` (bypass, order 3000) names only packets of the tunnel of peer `branch`, so it could pass nothing but these, in the clear, while the tunnel is down. Remove it with `delete vpn ipsec policy backup`. To send these packets in the clear all the time, with the tunnel up too, use `set vpn ipsec policy backup order 1999`" |
| R6 | `vti bind` with `vpn ipsec backend vpp` | Accepted, and the tunnel never comes up. Its `interface xfrm`, when there is one, is refused already | "VPP has no route-based tunnel, so the tunnel of peer `branch` (`vti bind`) never comes up. Use `delete vpn ipsec site-to-site peer branch vti bind` and name the networks with `set vpn ipsec site-to-site peer branch traffic-selector 1 local prefix <the networks behind this router>` and `... remote prefix <the networks behind branch>`" |
| R7 | `mode transport` with `vpn ipsec backend vpp` | Accepted, and the tunnel never comes up | "VPP has no transport mode, so the tunnel of peer `branch` never comes up. Use `set vpn ipsec site-to-site peer branch mode tunnel` and a `traffic-selector` as above". The message writes the two commands of the `traffic-selector` out |

A `discard` of yours is never refused for this. One that stands before the later `bypass` goes on deciding. One behind it that names exactly the packets which the rule before the `bypass` drops gets an `info` line: "`vpn ipsec policy no-ping` (discard, order 3500) never decides an outgoing packet, because `vpn ipsec policy ping` (bypass, order 3000) is tried first. To drop these packets, use `set vpn ipsec policy no-ping order 2999`".

```text
packet 10.1.0.5 -> 10.2.0.7          tried in this order
  |
  +-- your entries with a lower order      a bypass here passes, tunnel up or down
  +-- the tunnel                           there while it is up
  +-- the part before a later bypass       drops what belongs to the tunnel       NEW
  +-- your later bypass                    passes the rest
  +-- the hold                             drops                                  NEW on VPP
  +-- what tunnels brought, and unmatched
```

### Before and after

The peer `branch` has the local side 10.1.0.0/16, the remote side 10.2.0.0/16 and `policy-priority` 2000. Seen on the WAN cable:

| # | You do | Before | After |
|---|--------|--------|-------|
| 1 | The far end is down, and you have the ICMP entries of the guide, with `order 3000` | The clear ping `10.1.0.5 > 10.2.0.7` | Nothing. A ping to the Internet still passes |
| 2 | You commit a later `bypass` for 10.0.0.0/8, which is not for ICMP alone | The commit says nothing, and the traffic of the tunnel leaves in the clear while it is down | One `info` line: packets of the tunnel `branch` do not take this `bypass` while the tunnel is down. On the cable there are none |
| 3 | VPP, `unmatched bypass`, and the far end is down | The clear ping | Nothing |

4. A commit that Ze now refuses. `branch` does not say what is behind it, and `unmatched bypass` lets everything out that no rule names. The other lines of the peer are left out here:

```text
vpn {
    ipsec {
        unmatched bypass;
        site-to-site {
            peer branch {
                remote-address 198.51.100.7;
            }
        }
    }
}
```

| Before | After |
|--------|-------|
| Accepted with a warning, and the traffic can leak | Refused: "the configuration does not say which networks are behind the tunnel of peer `branch`, and `vpn ipsec unmatched bypass` lets its traffic out while the tunnel is down. Name them with `set vpn ipsec site-to-site peer branch traffic-selector 1 local prefix <the networks behind this router>` and `... remote prefix <the networks behind branch>`, or use `set vpn ipsec unmatched discard`" |

5. The same with the default, `unmatched discard`, and a second tunnel. What `depot` sends for `branch` leaves in the clear while `branch` is down:

```text
site-to-site {
    peer branch {
        remote-address 198.51.100.7;
    }
    peer depot {
        remote-address 203.0.113.9;
        traffic-selector 1 {
            local { prefix 10.0.0.0/8; }
            remote { prefix 10.3.0.0/16; }
        }
    }
}
```

| Before | After |
|--------|-------|
| Accepted with a warning | Refused: "the configuration does not say which networks are behind the tunnel of peer `branch`, and what the tunnel of peer `depot` brings for it can leave in the clear while the tunnel is down. Name them with `set vpn ipsec site-to-site peer branch traffic-selector 1 local prefix <the networks behind this router>` and `... remote prefix <the networks behind branch>`". `branch` alone, with no second tunnel and no `bypass` that can let its traffic out, is accepted as today |

6. The same with the default, `unmatched discard`, no second tunnel, and a `bypass` for a DNS server. Its `order` is behind the tunnel:

```text
site-to-site {
    peer branch {
        remote-address 198.51.100.7;
    }
}
policy dns {
    action bypass;
    order 3000;
    protocol 17;
    local { prefix 10.1.0.0/16; }
    remote { prefix 192.0.2.53/32; }
}
```

Ze cannot know whether this server is behind `branch`. When it is, its packets go into the tunnel while that is up, and leave in the clear while it is down.

| Before | After, on Linux |
|--------|-------|
| Accepted, and nothing is said | Refused: "the configuration does not say which networks are behind the tunnel of peer `branch`, and `vpn ipsec policy dns` (bypass, order 3000) can let its packets between 10.1.0.0/16 and 192.0.2.53/32 out in the clear while the tunnel is down. Name the networks with `set vpn ipsec site-to-site peer branch traffic-selector 1 local prefix <the networks behind this router>` and `... remote prefix <the networks behind branch>`. If these networks hold both 10.1.0.0/16 and 192.0.2.53/32, also use `delete vpn ipsec policy dns`, because it could then pass nothing but packets of the tunnel" |

On VPP, and on Linux when `dns` has `direction out`, the message also says: "Or, to send these packets in the clear all the time, with the tunnel up too, use `set vpn ipsec policy dns order 1999`". With `direction both` that closes nothing on Linux: the entry also passes forwarded packets from its remote to its local side, and only after every tunnel was tried. When `dns` stands before the tunnel, the message gives that as the reason.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Move a later `bypass` behind the holds | An operator `discard` between the two would then win against it |
| Refuse every `bypass` behind a tunnel that names its networks too | The ICMP entries of the guide are such entries, and rightly so |
| Accept an unnamed tunnel with a warning, as today | It leaves example 4 open. The fix is one line for each side |
| Accept a `bypass` for a part of what can be the remote side of an unnamed tunnel, with a warning | It leaves example 6 open. The design rule forbids a path on which Ze could drop that traffic and sends it in the clear |

### Documents departed from

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "The hold of a tunnel that is away": "**A hold ends when the tunnel of its own peer is in force**". After phase 4, for a peer that names its networks, it ends with its configuration, on VPP too.
- The same page, "The holds": "A peer with `vti bind`, one in transport mode and VPP have no hold." After phase 4 VPP has them.
- `docs/guide/ipsec.md`, "Traffic of a tunnel that is down": "unless a `bypass` of yours passes it". After phase 1: unless a `bypass` that ranks before the tunnel passes it.

### Choices for Thomas
none

## Implementation Steps

Each phase lands alone, with its pages. The order is 1, 4, 3.

1. **Phase: A later `bypass` (Linux).** After `spec-commit-return-is-never-refused`. VPP keeps what it does today. Tests: the six of parts, `TestBypassBehindATunnelIsSaidOnce`, `TestReturnToARefusedConfiguration`, `ipsec-bypass-behind-a-tunnel`, `tunnel-traffic-never-clear`. Closes moment 1 on Linux. AC-1, AC-2, AC-3, AC-9, AC-11
2. **Phase: Refused commits.** `spec-ipsec-refused-commits-keep-the-rules`. Not here.
3. **Phase: Tunnels that name nothing, and tunnels that VPP does not have.** After phases 1 and 4. Its fix, a `traffic-selector`, closes a way out only where a tunnel that names its networks has its hold and its parts. With every configuration of the repository that the refusals reach. Tests: `TestGateIsAWayOutOfAnUnnamedTunnel`, `TestUnnamedTunnelIsRefusedWhenItCanLeak`, `TestReturnToARefusedConfiguration`, `TestVPPRefusesTunnelsItDoesNotHave`, `ipsec-unnamed-tunnel-refused`. Closes moments 2 and 3. AC-5, AC-6
4. **Phase: Holds and parts on VPP.** After phase 1. `vpp_holds.go` works on a real VPP today, so its code for peers that name their networks goes only in the change that has passed the checks after a kill and a restart, and `vpp-ipsec-takeover`. Tests: `TestVPPRanksStayApart`, `TestVPPHoldsOfTheConfiguration`, `TestVPPUnnamedPeerKeepsItsOldHold`, `TestVPPPartRefusals`, `TestVPPPartGoesInBeforeTheDiscardGoesOut`, the VPP cases of `TestReturnToARefusedConfiguration`, and the VPP check `ipsec-bypass-behind-a-tunnel`. Closes moment 4, and moment 1 on VPP. AC-7, AC-10, and the VPP half of AC-1, AC-2, AC-3, AC-9 and AC-11

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Correctness | No hold or part goes before its `bypass` or its peer. Look for each caller of the removal |
| A return | No refusal of this spec is asked about a start or a return |
| Order in time | A part goes in before its `bypass`, and out after it |
| Stale comments | `applyConfigLocked` and `vppPriority` say today what this changes |
| Fail open | Each early return between "the tunnel goes" and "the hold is in" |
| A peer that decides what is dropped | No hold comes from what a peer negotiated |

A lab check that counts no clear packet before its phase sends that moment back to research.

## Known Limitations
- **Packets that arrive in the clear for a tunnel that is down** are accepted on Linux under `unmatched bypass`, as today. Nothing of Ze leaves by that, because the answer meets the hold.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 4.4.1 | `unmatched discard`: the operator orders the entries, and a part follows that order | `unmatched bypass` passes what no tunnel names | `TestPartsOfAHold`, `TestPartRefusals` | `tunnel-traffic-never-clear` with `unmatched bypass` |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1, AC-2, AC-3, AC-5, AC-6, AC-7, AC-9, AC-10 and AC-11 demonstrated, and every user story has a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run by the main thread: `./le test unit pkg path ./internal/component/ike/...`, `./le test integration` with `interop-ipsec`, and `./le test deployment vpp scenario ipsec-wireguard-vpp-memory`
- [ ] Integration and Documentation checklists answered with evidence, and `ai/rules/quality.md` satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it, with a clean `/ze-review` gate
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-ipsec-tunnel-traffic-never-in-clear.md` only, in the same `./le commit create` script

## Review Gate

### Run 1
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
