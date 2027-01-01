# Spec: ipsec-hold-before-delivery

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | With default settings on Linux, a hub sends the traffic of a spoke whose tunnel is down in the clear when another spoke sent it |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** Ze is a hub. Its side of both tunnels is `10.0.0.0/8`, spoke A is `10.1.0.0/16` and spoke B is `10.2.0.0/16`. Spoke A is down and spoke B is up. A packet from 10.2.0.5 to 10.1.0.5 comes out of B's tunnel, and Ze sends it on in the clear. `unmatched discard`, the default, does not stop it.

**The cause.** A policy-based tunnel has an entry that lets decrypted packets go on to the hosts behind the hub, the *delivery entry* (`appendChildDeliveryPolicy` in `internal/component/ike/engine/child.go`). It passes everything from the far side of the tunnel to the hub's side, one number behind the tunnel. Here the hub's side contains spoke A, so the entry also passes what is for spoke A, and no entry of spoke A is there to stop it.

**The same entry leaks with both tunnels up** when B has the lower `policy-priority`: B 1000, A 2000. B's delivery entry is then 1001 and is tried before A's tunnel.

**Goal:** a packet that the configuration names for a tunnel never leaves through the delivery entry of another tunnel.

**How:** each such tunnel gets a permanent entry behind it that drops its traffic, the *hold*, and a delivery entry that could pass this traffic moves behind the hold. This is one piece of `plan/release/fixes/spec-ipsec-tunnel-traffic-never-in-clear.md`, which gives every configured tunnel a hold for its whole life. This piece has the hold while IPsec runs on the Linux kernel. The wider spec then keeps the same hold through an exit, a boot and a refused commit, and adds VPP.

## Required Reading

- [ ] `ai/doors/system.md` - boundaries
  → Constraint: the repair stays inside the IPsec engine and its dataplane package. Nothing outside names it.
- [ ] `internal/component/ike/README.md`, `docs/architecture/ike/README.md` - the packages
  → Constraint: `dataplane` is shared with OSPFv3, so an ownership rule there must not reach an OSPFv3 entry.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - the table of moments, the reload, the 10 second retry
  → Constraint: a peer restarts when any member of its resolved configuration differs, and every writer of the engine state holds `applyMu`.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, "SPD dispositions", "Transit traffic", "Policy ownership"
  → Constraint: the kernel holds one policy for each selector, direction and `if_id`, whatever the rank. The hold of a tunnel has the selector of that tunnel, so the ledger has to change one for the other in one request, as it does for the final entry (`policy_final.go`).
  → Constraint: a forwarded packet meets FWD and then OUT. So one entry in OUT stops it, wherever it came from.
  → Constraint: XFRM policies at `if_id` 0 are asked before a packet reaches an XFRM interface.
- [ ] `docs/architecture/core-design.md` - Design decisions
  → Decision: traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it.
  → Constraint: ze always starts. An entry that the kernel refuses at a start is reported and tried again.
- [ ] `docs/architecture/testing/interop.md` - "A spoke whose tunnel is down"
  → Constraint: the three lab scenarios exist, and they have to be red before the repair.
- [ ] RFC 4301 Sections 4.4.1, 5.1 and 5.2, `standards/rfc/short/rfc4301.md`
  → Constraint: Section 4.4.1: the operator orders the entries. An operator entry that ranks before a tunnel wins against its hold.
  → Constraint: Section 5.2 judges a decrypted packet against its SA. It says nothing that lets the packet out again unprotected when the SPD names a tunnel for it.

## Current Behavior

**Source files read:** (on 1 January 2027)
- [ ] `internal/component/ike/engine/child.go` - `appendChildDeliveryPolicies` builds the delivery entries for a tunnel-mode Child SA at `if_id` 0, when the backend needs a forward policy. `childSendPolicies` is the set for install and removal
- [ ] `internal/component/ike/engine/spd_order.go` - `peerConfiguredPolicies` projects a peer to its entries, `spdOrderRefusals` refuses a tie with an operator entry. A peer without `traffic-selector` is every address on both sides
- [ ] `internal/component/ike/engine/unmatched.go` - the final entries have the last rank
- [ ] `internal/component/ike/engine/apply.go` - the order of an apply. `releaseSPD` removes every entry at an exit
- [ ] `internal/component/ike/dataplane/policy_final.go` - the ledger keeps the final entry that a tunnel entry displaced and puts it back in one request
- [ ] `internal/component/ike/dataplane/vpp.go` - `RequiresForwardPolicy` is false, so VPP has no delivery entry
- [ ] `internal/component/ike/engine/inner_selectors.go` - two peers may have overlapping remote sides only at different `policy-priority` values (`operatorOrdered`)

**How the packet goes today**, 10.2.0.5 to 10.1.0.5, default settings, A down:

| Check | Entries that match | Result |
|-------|--------------------|--------|
| The packet arrives from B as ESP | B's inbound SA | Decrypted |
| FWD | B's tunnel entry, `10.2.0.0/16` to `10.0.0.0/8`, rank 2000 | Passed, because it came through B's SA |
| Route | The default route | The WAN |
| OUT | B's delivery entry, `10.2.0.0/16` to `10.0.0.0/8`, rank 2001. Then the final `discard`, rank 4294967295 | Passed without a transform: in the clear |

| Who sends to A while A is down | `unmatched discard` | `unmatched bypass` |
|--------------------------------|---------------------|--------------------|
| A host of spoke B | In the clear | In the clear |
| The hub itself | Dropped by the final entry: its source is not in B's side | In the clear: no tunnel names it, and the final entry passes it |
| A host of the hub's LAN | Dropped in FWD | In the clear, as above |

On VPP there is no delivery entry. The Facts say that VPP judges what leaves the WAN interface against the SPD. So the final entry drops the packet under `discard`, and passes it under `bypass`.

**Behavior to preserve:**
- What a tunnel delivers to a network of the hub that no other tunnel names still arrives.
- A tunnel that is up carries what it carries today, at the same rank against every operator entry.
- An operator entry that ranks before a tunnel wins, with the tunnel up or down.
- A second tunnel carries the traffic of the first while that is down.
- An exit of ze leaves no entry in the kernel. The wider spec changes that.
- VPP gets no new entry.

**Behavior to change:**
- While a tunnel is down, the traffic for the networks that its `traffic-selector` names is dropped, whoever sent it.
- A delivery entry that could pass such traffic is tried after every tunnel and every hold that names it.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The delivery entry | `internal/component/ike/engine/child.go`, `appendChildDeliveryPolicy` | Passes decrypted packets to the hub's side, one rank behind the tunnel | Extends: its rank follows from the holds |
| Projection of a peer to entries | `internal/component/ike/engine/spd_order.go`, `peerConfiguredPolicies` | The commit check reads it | Extends: the hold is its outbound half |
| The entry that stands behind another | `internal/component/ike/dataplane/policy_final.go`, `yieldFinal`, `reinstateFinal` | Gives way to a tunnel entry with its selector and comes back in one request | Extends: a hold does the same |
| The role `tunnel-hold` | `internal/component/ike/dataplane/policy_role.go`, `PolicyRoleTunnelHold` | VPP alone, for what an earlier ze left | Extends: the kernel lists its holds under the same role |
| The exemption of an XFRM interface | `internal/component/ike/engine/unmatched_xfrm_interface.go`, `xfrmInterfaceExemptions` | Under `unmatched discard`, passes what is routed into a bound interface before the final entry | Extends: the same before each hold, under both values of `unmatched` |
| Refusal of a tie of rank | `internal/component/ike/engine/spd_order.go`, `spdOrderRefusals` | Operator entries against tunnels | Extends: against the holds and the moved delivery entries |
| The restart of a changed peer | `internal/component/ike/engine/reconcile.go`, `peerConfigChanged` | Any member that differs restarts the peer | Applies as it is: the rank of the delivery entry becomes such a member |
| The 10 second retry, and its finding | `internal/component/ike/engine/final_entry_retry.go`, `doctor-ipsec-spd-install-refused` | Tries a refused entry again | Extends: a refused hold too |
| The final entry, `vpn ipsec unmatched` | `internal/component/ike/engine/unmatched.go` | Decides what no entry names | Does not apply: the delivery entry is tried before it, and has to be |
| The permanent hold | `plan/release/fixes/spec-ipsec-tunnel-traffic-never-in-clear.md` | Design only | This is its first piece. See "What the wider spec takes over" |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | This is the repair of one place where Ze does not do it |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Nothing runs outside the daemon |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike` | "not acting as an IPsec implementation then (owner decision 2026-10-20)." | agrees | The holds come with the first apply and go at the exit. The wider spec departs from this, and this piece does not |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "Of two XFRM policies with one priority that match a packet, Linux v7.3 takes the older one." | agrees | So a hold shares its rank with no delivery entry and no operator entry that overlaps it |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "Linux v7.3 puts a new XFRM policy in before it takes the one that it replaces out, under one lock." | agrees | A tunnel entry and its hold change places with no packet between them |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "On Linux v7.3 an XFRM interface drops a packet whose lookup at its if_id gives no SA." | agrees | So the exemption for such an interface opens nothing |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-4.4.1-4] [MUST] Thus, a user or administrator MUST be able to order the entries to express a desired access control policy. (§4.4.1)" | agrees | The rank of a hold follows from the number of its tunnel, and a tie is refused |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | The hold drops it. Each way that stays open is named under Known Limitations |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | A hold that the kernel refuses is reported and tried again |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | The holds follow `vpn ipsec backend` |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Explicit next-hop addresses in" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "applies only to forwarded routes and preserves" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature" | agrees | Not touched |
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
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | The three scenarios need what each IPsec scenario needs |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | The commit check is a function of the configuration, so it answers without a daemon |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | No hold names the router's own traffic for a tunnel for every address. A hold for a named network can cover the session of a person who sits in that network, and that session has to go through the tunnel once it is up. `unmatched discard` cuts such a session today without a check. The wider spec adds the check for both (its AC-13) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | A hold is a flat policy for each pair, as an operator entry is |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | A `traffic-selector` that names an `@group` has a hold for each pair it stands for |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "may stand alone in any address list and means nobody" | agrees | A selector that stands for nobody has no hold |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins" | agrees | Not touched. The same thought decides between a delivery entry and a hold |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "clears a shared draft that Ze cannot read" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "confirms a discard that Ze stopped" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "exchanges heartbeats over the SSH connection" | agrees | Not touched |

## Data Flow

### Entry Point
- The configuration: each `vpn ipsec site-to-site peer` with its `traffic-selector` list, its `policy-priority` and its `virtual-ip-pool`.

### Which traffic has a hold

A hold is one entry in OUT with the action `block`, at `if_id` 0. It needs the configuration alone.

| The peer, in tunnel mode without `vti bind` | Its hold |
|---------------------------------------------|----------|
| A `traffic-selector` with a `remote prefix` that is not every address | The whole selector, local side to remote side, with its protocol and ports |
| A `virtual-ip-pool` | The same, with the range of the pool as the remote side |
| A `remote prefix` that is every address | One for the remote side of each other peer that overlaps the local side, to every address. A hold for the whole selector would also drop what the router itself sends, SSH and the name lookup of the peer among it |
| No `traffic-selector` and no pool | None. Nothing says which traffic it is for. See Known Limitations |

A hold that would be every address to every address is left out. Holds with one selector are one entry.

### The ranks

Lower is tried first. P is the `policy-priority` of a peer, 2000 by default.

| Entry | Rank | With every peer at 2000 |
|-------|------|-------------------------|
| The tunnel | P | 2000 |
| The forwarding entry of the tunnel, and a delivery entry that can pass no traffic of a hold | P + 1, as today | 2001 |
| The exemption for an XFRM interface | One before the hold | 2001 |
| The hold | The highest P of all peers that could carry one of its packets, plus 2 | 2002 |
| A delivery entry that could pass traffic of a hold | One behind the last such hold | 2003 |

A delivery entry *could pass traffic of a hold* when one packet can match both, and the destination of the hold lies inside the destination of the delivery entry. Two prefixes are either nested or apart, so the more specific one decides:

| The delivery entry of B goes to | The hold of A goes to | Which is tried first |
|--------------------------------|-----------------------|----------------------|
| `10.0.0.0/8`, the hub's side as a summary | `10.1.0.0/16`, a spoke inside it | The hold. This is the leak |
| `10.0.0.0/24`, the hub's own LAN | `10.0.0.0/8`, a head office as a summary | The delivery entry, as today. The LAN is the hub's, and stays reachable from B |
| The same prefix | The same prefix | The hold |

When a delivery entry and a hold have one selector, the kernel can hold one of them. The hold stays, and the delivery entry is left out.

### What follows for the cases that can meet it

| Case | What happens |
|------|--------------|
| B, or a third peer C, is the backup of A: its remote side covers A's, at a later `policy-priority` | The hold of A is behind C's tunnel. While A is down, C carries the traffic of all senders. Today C carries nothing that comes from B, because B's delivery entry is tried before C |
| The backup is an XFRM interface (`vti bind`), and a route sends the packet into it | The exemption lets it pass to the interface, which encrypts or drops it |
| The backup is WireGuard, or a clear line | The hold drops the packet. A `bypass` before A lets it through, for a clear line on purpose |
| An operator `bypass` ranks before A | It wins, with A up and down, as today |
| An operator `bypass` ranks behind A's hold, such as an ICMP one at 3000 | It no longer passes A's traffic while A is down. It passes other traffic as today |
| An operator `bypass` ranks behind A and before A's hold, which needs a third peer with a higher number | It passes A's traffic while A is down, as today. The wider spec closes it |
| An operator `discard` ranks behind every peer | The delivery entry is still tried before it, so what a tunnel delivers still arrives |
| An operator `discard` ranks between the number of B and that of a later peer inside the hub's side | It now also drops what it names among the packets that B delivers. The delivery entry has to be behind the later peer, so no rank serves both |
| A network of the hub lies inside spoke A, such as 10.1.5.0/24 | A packet from B to it goes into A's tunnel today while A is up, and is now dropped while A is down. A `bypass` with `direction out`, `local prefix` B's network and `remote prefix` the hub's network, ranked before A, delivers it in both states |

### Transformation Path
1. Configuration to peers, in the parser of today.
2. Peers to holds, exemptions and the rank of each delivery entry, in one pure function. The commit check and the engine call it.
3. An apply installs the holds after the operator entries and before the first peer starts or restarts. A hold that the new configuration does not ask for goes after its peer has stopped.
4. The Child SA takes the rank of its delivery entries from its session, and installs and removes them with it.
5. The ledger of the kernel backend lets a tunnel entry take the place of its hold, and puts the hold back when the tunnel goes, each in one request.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine to dataplane package | `InstallPolicy` and `RemovePolicyParams` with the role `tunnel-hold` | No |
| Dataplane package to kernel | One policy for each hold, `XFRM_MSG_UPDPOLICY` | No |

### Changed-Wire Census

No protocol message and no key of an answer changes. One value becomes more common: the role `tunnel-hold` in `show vpn ipsec dataplane policy`, which VPP alone lists today.

**Search evidence:** searched `PolicyRoleTunnelHold` and `tunnel-hold` in `internal` on 2027-01-01, without tests. Positive control: the name table `policyRoleNames` in `internal/component/ike/dataplane/policy_role.go` is found.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `role` of `show vpn ipsec dataplane policy` | writer | `internal/component/ike/dataplane/policy_role.go`, `policyRoleNames` | The one list of names | The name exists. The kernel backend writes it too |
| `role` of `show vpn ipsec dataplane policy` | reader | Operators, API clients, and the tests and lab checks that count policies, in `test/ipsec/` and `internal/le/interoplab/ipsec/` | The command answers rows, and a check that counts all of them counts more | Phase 1 lists the checks that count |

### Integration Points
- `finalEntry` in `policy_final.go` - a hold yields and comes back as a final entry does.
- `childSendPolicies` - the delivery entry with its rank, for install and removal.
- `releaseSPD` - the holds go before the final entries.
- `catchAllYieldsToICMPErrorCheck` - unchanged: it is about inbound entries, and a hold is outbound.

### What the wider spec takes over

| This piece | The wider spec |
|------------|----------------|
| The hold in OUT, its selector, its role and its place in the ledger | Keeps them |
| The rank "behind the last tunnel that could carry it" | Has "as late as possible, before the first `bypass` behind the tunnel". Both satisfy the same two conditions: behind each tunnel that carries the packet, and before the first `bypass` that the tunnel beats. The rank here also leaves room for the delivery entry before a `discard` of the operator, which the late rank does not. So the wider spec should take this rank, and add that an earlier `bypass` pulls the hold before it |
| The rank of the delivery entry | Has no rule for it. The first objection of its judge is this leak |
| - | Adds the inbound direction, VPP, the exit, the boot, the commit, the unnamed and the route-based tunnels |

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The leak is as read | The code above and the Facts of `ipsec-8`. Not run | The three lab scenarios, before any change | unvalidated |
| A-2 | The OUT lookup compares a narrow and a wide policy by rank alone | The order of ranks holds today between a tunnel and an operator entry of another width (scenario `spd-discard-entry`) | `TestHoldStopsWhatAnotherTunnelDelivers`, against the kernel | unvalidated |
| A-3 | The packet of an XFRM interface passes the exemption and not the hold | The same exemption works before the final entry (scenario `vti-unmatched-discard-interface-spd`) | `TestHoldLetsARoutedTunnelTakeOver`, against the kernel | unvalidated |
| R-1 | A hold stops its own tunnel | The tunnel is up and carries nothing | The ledger replaces the one by the other, and a narrower tunnel ranks before it (AC-2) | open |
| R-2 | The router cuts itself off while a tunnel for every address is down | SSH or the name lookup of the peer fails | Such a hold names other peers' networks as its source, never the router's (AC-9) | open |
| R-3 | What a tunnel delivers no longer arrives | Hosts behind the hub stop answering a spoke | The rule of the more specific prefix (AC-1, AC-6), and the control of the lab | open |
| R-4 | A commit that adds a peer restarts another one, because its delivery rank changed | A tunnel comes up again at a commit that did not name it | Only when the rank changes. With equal priorities, a hub whose side is a summary has the same rank from its first spoke on | open |
| R-5 | Many spokes make many policies | A slow commit on a hub with hundreds of spokes | One policy for each selector, and not one for each pair of spokes | open |
| R-6 | The kernel refuses a hold at a start, and the delivery entry lets the packet out | The finding `doctor-ipsec-spd-install-refused` | The retry every 10 seconds, and a refused commit otherwise (AC-11) | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with two site-to-site peers | → | The holds of an apply, and the rank of the delivery entry | `test/ipsec/ipsec-hold-before-delivery.ci` |
| A decrypted packet from one spoke to another | → | The same, against strongSwan | `hub-spoke-down-no-cleartext-leak` |

## Acceptance Criteria

"Dropped" means that the WAN sees no packet with the two inner addresses outside ESP. In each case the hub's side is `10.0.0.0/8` unless said otherwise.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `unmatched discard`, both peers at 2000. A was never up, or went down. B sends to a host of A and to a host of `10.3.0.0/16`, which is the hub's own | The packet to A is dropped. The packet to `10.3.0.0/16` is delivered | The delivered packet is clear on its way to the hub's own network, which is what the delivery entry is for |
| AC-2 | The same with A up, and A narrowed by the far end to a smaller network | The packet to A goes through A's tunnel, and one for A's network outside the narrowed tunnel is dropped. A rekey of A loses no packet | None: the configuration names the whole selector |
| AC-3 | B at 1000 and A at 2000 | The same as AC-1 and AC-2 | As AC-1 |
| AC-4 | AC-1 with `unmatched bypass`. The hub itself and a host of its LAN also send to A | All three are dropped while A is down, and carried while it is up | Traffic that no tunnel names passes, as `bypass` says |
| AC-5 | A `10.1.0.0/16` at 2000, C `10.1.0.0/17` at 3000, B at 2000. A is down | C carries what B, the hub and its LAN send to `10.1.0.0/17`. The rest of A is dropped. With C down too, all of it is dropped | None: each way out is a tunnel |
| AC-6 | A head office with the remote side `10.0.0.0/8` and the local sides `10.0.0.0/24` and `10.2.0.0/16`, at 2000 and down. B with the local side `10.0.0.0/24`, at 1000 | What B sends to `10.0.0.0/24`, the hub's LAN, is delivered | It is clear on the hub's own LAN |
| AC-7 | An operator `bypass` for ICMP at 1000, and then at 3000, with A down | At 1000 a ping to A leaves in the clear. At 3000 it is dropped, and a ping to an address of no tunnel passes | The ping at 1000, because the operator ranked it before the tunnel |
| AC-8 | A route-based peer whose XFRM interface has a route for A's network, and A is down. Under both values of `unmatched` | The packet goes through the route-based tunnel, and is dropped when that is down | None: the interface has no clear way out |
| AC-9 | A has every address on both sides and is down. B is `10.2.0.0/16` with the local side every address. A `bypass` for SSH at 3000 | What B sends to any address is dropped. SSH to the router, and the name lookup of a peer that a `bypass` passes, work as before | What the `bypass` and `unmatched` pass for the router itself and its LAN, as today |
| AC-10 | An operator entry that overlaps a hold, or a delivery entry behind it, at its rank | The commit is refused, and the `order` that the message names is then accepted. An operator `discard` at 4000 does not drop what B delivers | Entries that do not overlap may share a rank |
| AC-11 | The kernel refuses a hold | A commit is refused, and the running entries stay. A start runs on, reports the peer and its networks, and tries again every 10 seconds | The traffic can leave until the retry succeeds: Ze cannot drop what the kernel does not let it drop |
| AC-12 | A commit adds A, changes its selector, removes it. Ze then stops | The hold follows the configuration. After the removal the packet to A follows the other entries. After the stop the kernel holds no entry of Ze | The clear packets after a stop, which the wider spec closes |
| AC-13 | `show vpn ipsec dataplane policy`, with A down and then up, on the kernel. And the same configuration on VPP | A down: one `tunnel-hold` for A. A up: `child-sa` with that selector, marked as standing in for the hold. VPP lists what it lists today | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestHoldsOfPolicyBasedPeers` (`engine`) | The table "Which traffic has a hold", one case for each row | |
| `TestHoldRankIsBehindEveryCarrier` (`engine`) | AC-3, AC-5: one peer, different numbers, a partial overlap, protocols and ports that are apart | |
| `TestDeliveryRankFollowsTheHolds` (`engine`) | The table of prefixes: inside, wider, equal, apart. AC-1, AC-3, AC-6 | |
| `TestDeliveryRankChangeRestartsThePeer` (`engine`) | R-4: a changed rank restarts, an unchanged one does not | |
| `TestOrderTieWithAHoldIsRefused` (`engine`) | AC-10, and that the named `order` is accepted | |
| `TestHoldYieldsToItsTunnelAndComesBack` (`dataplane`) | AC-2, AC-13: each change is one request, and an operator or another peer cannot take the selector | |
| `TestHoldRefusalFollowsTheStartRules` (`engine`) | AC-11 | |
| `TestHoldsFollowAReload` (`engine`) | AC-12: the order in time, and the exit | |
| `TestHoldStopsWhatAnotherTunnelDelivers` (`engine`, integration) | AC-1, AC-3, AC-7, A-2, against the kernel | |
| `TestHoldLetsARoutedTunnelTakeOver` (`engine`, integration) | AC-8, A-3, IPv4 and IPv6 | |
| `TestVPPGetsNoHoldFromThisConfiguration` (`engine`) | AC-13, the VPP half | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-hold-before-delivery` | `test/ipsec/ipsec-hold-before-delivery.ci` | A hub with two spokes starts, and its policy listing has the two holds. A commit with an `order` in the way is refused, and the named one is accepted | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `hub-spoke-down-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-1 and AC-2. Red before the repair: the echoes of spoke B are clear in both phases with spoke A down | written, not run |
| `hub-spoke-unmatched-bypass-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-4. Red before the repair for all three senders | written, not run |
| `hub-spoke-ranked-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-3. Red before the repair in all three phases, also with spoke A up | written, not run |

## Subsystems changed
- `internal/component/ike/engine` - the holds and the delivery rank from the configuration, the commit check, the apply and its retry
- `internal/component/ike/dataplane` - the hold in the ledger of the kernel backend

### Integration Checklist
- [ ] YANG, CLI grammar, completion, environment variable, metrics: N-A. No setting, command or counter is added
- [ ] Doctor: no new code. `doctor-ipsec-spd-install-refused` names a refused hold, and `config-plugin-verify` a tie that a start found

### Documentation Update Checklist
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md`: the row on a packet that another tunnel brought, and what stays open for a peer without selectors
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`: "SPD dispositions" (the producer of the hold), "Transit traffic" (the rank of the delivery entry), "Policy ownership"
- [ ] `docs/architecture/testing/interop.md`: the sentence that no run has reached the three scenarios
- [ ] The comments of `appendChildDeliveryPolicies`, `PolicyRoleTunnelHold` and `finalEntry` say today what this changes

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | To be read for a sentence on a tunnel that is down |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md` ("SPD ordering", the operator entries, the list of roles) | The traffic of a tunnel that is down is dropped, the ranks behind a peer, the `bypass` for a network of the hub inside a spoke, and the advice to name the traffic of each spoke |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/site-to-site-vpn/index.md` | To be read for a hub with several spokes |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: the wider spec searched the three pages for IPsec and found no row on a tunnel that is down | Nothing |
| Wiki, updated by the wiki sync (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/ipsec.md` | It follows the guide |

## Design presentation

### What changes
- While the tunnel of a spoke is down, Ze drops the traffic for it. What another spoke sends to it no longer leaves the hub in the clear. This holds on the Linux kernel, for every spoke whose `traffic-selector` names its network.

```text
packet 10.2.0.5 -> 10.1.0.5, out of the tunnel of B       tried in this order
  |
  +-- your policy entries before the tunnels
  +-- the tunnel of A          there while A is up: encrypted
  +-- the hold of A            there while A is down: dropped    NEW
  +-- the delivery entry of B  10.3.0.5 passes here              moved behind the hold
  +-- your policy entries behind the tunnels
  +-- unmatched
```

### Before and after

The configuration does not change:

```text
vpn {
    ipsec {
        site-to-site {
            peer spoke-a {
                traffic-selector 1 {
                    local  { prefix 10.0.0.0/8; }
                    remote { prefix 10.1.0.0/16; }
                }
            }
            peer spoke-b {
                traffic-selector 1 {
                    local  { prefix 10.0.0.0/8; }
                    remote { prefix 10.2.0.0/16; }
                }
            }
        }
    }
}
```

A host of spoke B pings 10.1.0.5. Seen on the WAN cable of the hub:

| State | Before | After |
|-------|--------|-------|
| Spoke A is up | ESP from B, ESP to A | The same |
| Spoke A is down | ESP from B, then `10.2.0.5 > 10.1.0.5: ICMP echo request` | ESP from B, then nothing |
| Spoke A is up, and B has `policy-priority 1000` | ESP from B, then the clear packet | ESP from B, ESP to A |
| The ping goes to 10.3.0.5, a network of the hub | It arrives there | The same |

`ze show vpn ipsec dataplane policy` lists one more entry with the role `tunnel-hold` for each spoke that is down.

### Alternatives set aside
- **Move the delivery entry behind all operator entries, and the hold just before it.** One fixed rank, and no rule of prefixes. An operator `discard` for everything at 4000 would then drop all that a tunnel delivers, and the LAN inside a head office's summary would be lost.
- **Leave the networks of other spokes out of the delivery entry.** Ze would have to cut `10.0.0.0/8` into the prefixes around each spoke. Each new spoke changes the entries of all others, and the number grows with the square.
- **A drop for each pair of spokes, from B to A.** It touches nothing else. 100 spokes need 9900 entries, and the wider spec would replace them.
- **Name the output device in the delivery entry.** It is the device of the WAN in a hub with one card, and a spoke that reaches the Internet through the hub leaves there too. So it cannot tell the two packets apart.
- **Refuse a hub's side that contains another spoke.** It is how operators write a hub, and the tunnel between two spokes needs it.
- **Wait for the wider spec.** It is not approved yet, and this leak is in the default configuration today.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Prove.** Run the three lab scenarios before any change, and record each red. Write the unit tests and `ipsec-hold-before-delivery` red. List the tests and lab checks that count policies or expect rank 2001.
   - Verify: the red names clear packets from `spoke-b-host`. If a scenario is green, the trace is wrong, and the design goes back to research
2. **Phase: Fix.** The pure function for holds and ranks, the ledger, the apply with its retry, the commit check, and every page and comment named above.
   - Verify: the lab scenarios are green, and so are `responder-two-subnets`, `spd-discard-entry` and `vti-unmatched-discard-interface-spd`, which deliver or drop beside a tunnel today
   - Expectations on a rank of 2001 for a delivery entry, or on the number of policies, go to the test judge with this spec as the source

## Known Limitations
- **A peer without `traffic-selector` and without a pool has no hold.** Ze does not know which traffic it is for while it is down. What another spoke sends to it still leaves in the clear when the hub's side of that other spoke contains it, also under `unmatched discard`. The guide says to name the network of each spoke. The wider spec accepts such a peer under `unmatched discard` because "The final entry drops the traffic while IPsec runs". This leak shows that the delivery entry passes it first, so that row has to change there.
- **A tunnel for every address.** Its hold covers what other spokes send. What the hub itself and its LAN send follows the operator entries and `unmatched`, as today, so it leaves under `unmatched bypass`. The wider spec owns this.
- **A route-based spoke (`vti bind`) whose route is withdrawn.** The packet then takes the next route, and B's delivery entry passes it. The wider spec owns this (`vti remote-network`).
- **An operator `bypass` between the numbers of two peers** that could both carry the packet, as in the table of cases.
- **A stop, a planned restart, a boot and a refused commit** are as today.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## RFC Documentation (Scope: protocol)

No message on the wire changes.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 4.4.1 | `unmatched discard`: the operator orders the entries, and a hold follows the order of its tunnel | `unmatched bypass` passes what no tunnel names | `TestHoldRankIsBehindEveryCarrier`, `TestOrderTieWithAHoldIsRefused` | `hub-spoke-unmatched-bypass-no-cleartext-leak` |
| RFC 4301 Section 5.2 | A decrypted packet that its SA covers reaches the host behind the hub | none | `TestRFC4301DecryptedTransitReachesProtectedHostUnderDiscard`, unchanged | none |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/ike/engine/`, `./le test unit pkg path internal/component/ike/dataplane/` and `./le go lint run scope "./internal/component/ike/..."`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove plan/release/fixes/spec-ipsec-hold-before-delivery.md`)

## Review Gate

### Run 1
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
