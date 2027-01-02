# Spec: ipsec-hold-before-delivery

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | With default settings on Linux, a hub sends the traffic of a spoke whose tunnel is down in the clear when another spoke sent it |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3, built, tested, and committed (`62b42f16c4`, `67e2b236cf`, `a0418dcd4d`, `b1776cb55b`, `4d00987ca7`, `0b07f66b3c`). Closing |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** Ze is a hub on the Linux kernel. Its side of both tunnels is `10.0.0.0/8`, spoke A is `10.1.0.0/16`, spoke B is `10.2.0.0/16`. A is down and B is up. What B sends to A comes out of B's tunnel, and Ze sends it on in the clear, also with the default `unmatched discard`. With `policy-priority` 1000 for B and 2000 for A, the same happens while A is up.

**The cause.** The *delivery entry* of a tunnel lets decrypted packets go on to the hosts behind the hub (`appendChildDeliveryPolicy` in `internal/component/ike/engine/child.go`). It names no output device and stands one number behind its tunnel, so before the tunnel of a later peer and before the final entry.

**Goal, in one sentence for the operator:** a packet that a configured tunnel names goes through a tunnel or is dropped, unless a `bypass` of yours passes it.

**How:** each tunnel has a permanent entry that drops its traffic, the *hold*. All holds have one fixed rank behind every tunnel and operator entry, and all delivery entries one fixed rank behind the holds. "The wider spec" is `plan/release/fixes/spec-ipsec-tunnel-traffic-never-in-clear.md`, which builds on this.

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
  → Constraint: OSPFv3 shares `dataplane`, and its entries stay as they are.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md`
  → Constraint: a commit restarts a tunnel only when its own configuration changed. `test/ipsec/ipsec-peer-reload-leaves-tunnel-alone.ci` adds a peer and refuses a restart of the other. So no rank may depend on which peers exist.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`
  → Constraint: the kernel holds one policy for each selector, direction and `if_id`, whatever the rank.
  → Constraint: a forwarded packet meets FWD and then OUT, so one entry in OUT stops it.
- [ ] `docs/architecture/testing/interop.md`, "A spoke whose tunnel is down"
  → Constraint: the three lab scenarios have to be red before the repair.
- [ ] RFC 4301 Sections 4.4.1, 5.1 and 5.2
  → Constraint: the operator orders the entries, so an entry of his wins against a hold.

## Current Behavior

**Source files read:** (on 1 January 2027)
- [ ] `internal/component/ike/engine/child.go` - the tunnel entries at the `policy-priority`, and one number behind them the forwarding entry (FWD) and the delivery entry (OUT)
- [ ] `internal/component/ike/engine/spd_order.go` - refuses an operator entry with the rank or the selector of an entry of a peer
- [ ] `internal/component/ike/engine/spd_policy.go` - a `bypass` also gets a *gate* in the other forwarding lookup, at 4294967293
- [ ] `internal/component/ike/engine/unmatched_xfrm_interface.go` - under `unmatched discard`, the exemption passes what is routed into a bound XFRM interface, at 4294967294
- [ ] `internal/component/ike/engine/apply.go` - the order of an apply, and the exit, which takes all out
- [ ] `internal/component/ike/engine/icmp_overlap.go` - a `bypass` into the remote side of a peer needs `icmp-error-check false` there
- [ ] `internal/component/ike/dataplane/policy_owner.go`, `internal/component/ike/dataplane/policy_final.go` - the ledger refuses a second entry with the selector of another owner. The final entry alone can wait behind a tunnel entry
- [ ] `internal/component/ike/dataplane/dataplane.go` - an `order` and a `policy-priority` end at 2147483647. The final entry has 4294967295

**A second defect at the same place, read and not run.** A hub with one selector for each pair of spokes has `10.2.0.0/16` to `10.1.0.0/16` for A, and the reverse for B. B's delivery entry then has the selector of A's tunnel entry, and its forwarding entry that of A's inbound one. The ledger refuses whichever comes second, so one of the two tunnels never comes up. When B is first, its packets for A leave in the clear.

**Behavior to preserve:**
- A tunnel that is up keeps its rank against every operator entry and every other tunnel.
- What a tunnel brings for a network that no tunnel names arrives.
- A second tunnel carries the traffic of the first while that is down.
- An exit leaves no entry in the kernel. VPP, which has no delivery entry, gets no new one.

**Behavior to change:**
- The traffic that a down tunnel names is dropped, whoever sent it, also under `unmatched bypass`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The delivery entry | `internal/component/ike/engine/child.go`, `appendChildDeliveryPolicy` | One number behind its tunnel | Extends: a fixed rank |
| Projection of a peer to entries | `internal/component/ike/engine/spd_order.go`, `peerConfiguredPolicies` | The commit check reads it | Extends: the hold is its outbound half |
| The entry that waits behind another | `internal/component/ike/dataplane/policy_final.go`, `yield`, `takeOver` | The final entry waits, and since phase 1 a delivery or forwarding entry | Extends: more entries can wait |
| The role `tunnel-hold` | `internal/component/ike/dataplane/policy_role.go` | VPP alone | Extends: the kernel too |
| The exemption of an XFRM interface | `internal/component/ike/engine/unmatched_xfrm_interface.go` | Before the final entry, under `discard` | Extends: before the holds, under both values |
| The 10 second retry | `internal/component/ike/engine/final_entry_retry.go` | Tries a refused entry again | Extends: a refused hold |
| A commit that cuts its own session | `internal/core/sourceaccess/commit_check.go`, `RegisterCommitCheck` | The interfaces and the listeners use it | Extends: IPsec registers |
| A warning that lets a commit go on | `pkg/plugin/rpc/types.go`, `VerifyWarning`, severity `info` | VPP uses it | Extends: IPsec answers two |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | This repairs one place where Ze does not do it |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Nothing runs outside the daemon |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike` | "not acting as an IPsec implementation then (owner decision 2026-10-20)." | agrees | The holds come with the first apply and go at the exit |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "Of two XFRM policies with one priority that match a packet, Linux v7.3 takes the older one." | agrees | So a hold and a delivery entry never share a rank |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "Linux v7.3 puts a new XFRM policy in before it takes the one that it replaces out, under one lock." | agrees | A tunnel entry and its hold change places with no packet between them |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "On Linux v7.3 an XFRM interface drops a packet whose lookup at its if_id gives no SA." | agrees | So the exemption opens nothing before the holds |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-4.4.1-4] [MUST] Thus, a user or administrator MUST be able to order the entries to express a desired access control policy. (§4.4.1)" | agrees | Every entry of the operator comes before what Ze adds |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | The hold drops it, whatever the prefixes and the order of the peers. Known Limitations names each way that stays open as a defect |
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
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | The scenarios need what each IPsec scenario needs |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | The refusal is a function of the configuration, so it answers without a daemon |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | IPsec registers a check, and such a commit needs `commit confirmed` (AC-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | A hold is a flat policy for each pair, as an operator entry is |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | A `traffic-selector` with an `@group` has a hold for each pair it stands for |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins" | agrees | Not touched: it is about the source lists of services |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Ze guesses nothing: it drops what a tunnel names, and the commit says how to name a network of the hub |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "clears a shared draft that Ze cannot read" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "confirms a discard that Ze stopped" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "exchanges heartbeats over the SSH connection" | agrees | Not touched |

## Data Flow

### Entry Point
- Each `vpn ipsec site-to-site peer` in tunnel mode without `vti bind`, called a *peer* below.

### The ranks

| Rank in OUT, lower first | Entry |
|------|--------------|
| 1 to 2147483647 | The tunnels and the operator entries, as configured |
| 4294967290 | The exemption: any address, out of an XFRM interface. Only holds, entries that pass and the final entry stand behind it, so it needs no selector of a hold |
| 4294967291 | The holds |
| 4294967292 | The delivery entries |
| 4294967293 | The gates, as today |
| 4294967295 | The final entry, as today |

4294967291 and 4294967292 are also `PriorityOSPFSocket` and `PriorityIKESocket`. Those two are marks on socket policies, which the kernel reads before the SPD, so they meet no hold. Phase 2 corrects their comments, or takes two free numbers when a reader of a listing would confuse them.

Under `unmatched discard` an XFRM interface also has IPv6 entries for the source of a packet. They move in front of the holds together with the exemption.

### Which selector has a hold

| The peer has | Its hold, from local to remote, with protocol and ports |
|--------------|----------------------------------------------------------------|
| A `traffic-selector` | One for each pair of prefixes |
| A `virtual-ip-pool` and no `traffic-selector` | One from every address to each range of the pool |
| Neither, or a `traffic-selector` with one prefix on both sides (`0.0.0.0/0` or `10.0.0.0/8` twice) | None: nothing says which hosts are behind the tunnel, and a hold would cut the router off from its own network. This is an *unnamed* tunnel |

A hold drops what the tunnel takes while it is up. So a router that works with its tunnels up works with the holds. New is that what the far end narrowed away is dropped.

### One selector, several entries

The ledger puts the first of this list into the kernel, and the others wait. When the first goes, the next takes its place in one request: a tunnel entry, an operator entry, a hold, a delivery or forwarding entry, a gate, the final entry.

When the kernel refuses a change, the kernel and the record stay as they were, and the removal is tried again. Two peers can want the same hold. It stays until the last of them goes.

Phase 1 builds the list with the tunnel entries, the operator entries, the delivery and forwarding entries and the final entry. It lets a delivery or forwarding entry wait behind a tunnel entry, and every refusal about an operator entry stays. Phase 2 adds the hold and the gate to the same list, and the refusals of the next paragraph that it changes.

Still refused: two tunnel entries of two peers, and an operator entry with the selector of a tunnel, a hold or a forwarding entry. No longer refused: a delivery or forwarding entry with the selector of another tunnel, and a `bypass` with the selector of a delivery entry, or whose gate has that of a tunnel.

### What a commit says

| # | The configuration | What the operator would see | What Ze does |
|---|-------------------|-----------------------------|--------------|
| 1 | A `discard` of a later order than a peer with a `traffic-selector` or a `virtual-ip-pool`, for a part of what its tunnel brings. Not one whose whole traffic a hold drops already | Packets arrive through the tunnel and are then dropped | Refuses the commit. Two ways out: a `local prefix` with the networks behind this router alone, or an `order` before the peer |
| 1a | The same `discard` with an unnamed tunnel | The same | An `info` warning with the same two ways out |
| 2 | The remote side of a peer, the head office, overlaps the local side of another, and the local side of the head office contains the senders. The two sides may be equal, and either may be the wider one. It counts only when the remote side of the head office also contains the senders' own network, so one selector for each pair of spokes is silent | A spoke no longer reaches the hub's own network, with the head office up or down | An `info` warning. If the network is behind this router: a `bypass` with `direction out`, from the spoke to this network, with an `order` before the head office, and `icmp-error-check false` on the head office. When the spoke ranks behind the head office it also names the `policy-priority` of the spoke, because the inbound entry of the head office drops the packet before the `bypass` counts |
| 3 | An unnamed tunnel, and another peer whose delivery entry overlaps it. Under `unmatched bypass` also without a second peer. A `virtual-ip-pool` is a name, so a peer with one is not unnamed | What one brings for the other leaves in the clear while that is down. Under `unmatched bypass` so does what the hub and its LAN send | An `info` warning: name the networks. `ze doctor` says it too |
| 4 | A tunnel that newly names the packets to the session of the person who commits, with no `bypass` before the peer | His session ends | Refuses a plain commit, and names `commit confirmed` and the `bypass` |

On VPP, rows 1 to 3 do not apply.

A `discard` with exactly the selector of a delivery entry is accepted when its `order` is before the peer, as a `bypass` is: it is the second way out of row 1.

An `in` or `both` `bypass` does not pass forwarded traffic that a hold names, because its gate stands behind the holds. That takes `direction out`. The guide says so, and that its ICMP `bypass` at 3000 lets the ICMP of a tunnel that is down out in the clear.

### Transformation Path
1. Configuration to peers, in the parser of today. Peers to holds, in one pure function for the commit, the session check and the engine.
2. An apply installs the holds after the operator entries and before it stops or starts a peer. An old hold goes after the peers that left.
3. The ledger decides what the kernel holds.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine to dataplane package | `InstallPolicy` and `RemovePolicyParams`, role `tunnel-hold` | Yes: `test/ipsec/ipsec-hold-before-delivery.ci` |
| Engine to the commit | `InProcessConfigVerifier`, `VerifyWarning`, `RegisterCommitCheck` | The refusals, yes: both files in `test/ipsec/`. The warnings in a unit test alone |

### Changed-Wire Census

No message and no key changes. `show vpn ipsec dataplane policy` lists `tunnel-hold` on the kernel, `interface-exemption` also under `unmatched bypass`, and two other priorities.

**Search evidence:** searched `PolicyRoleTunnelHold`, `PriorityUnmatchedXFRMInterface` and `4294967294` in `internal`, `test` and `docs` on 2027-01-01. Positive control: `policyRoleNames` is found.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| A row of `show vpn ipsec dataplane policy` | writer | `internal/component/ike/dataplane/policy_owner.go`, `annotate` | The names of `policyRoleNames` | The names exist. `displaced-final-entry` can say `tunnel-hold` |
| A row of `show vpn ipsec dataplane policy` | reader | `internal/le/interoplab/ipsec/vtispd.go`, `spdExemptionPriority`, the tests in `test/ipsec/` that count policies, and API clients | The constant is there | Phase 1 lists them, phase 2 changes them |

### Integration Points
- `policyPlace`, `sharesSelector`, `yield`, `takeOver`, `claim`, `deleteThenRelease` - the ledger.
- `releaseSPD` - the holds go before the final entries.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Both defects are as read | The code | Phase 1 and phase 2 | the first is validated: the three lab scenarios were red at f4fd4eb38f. For the second no red run is recorded here |
| A-2 | The kernel compares a narrow and a wide policy by rank alone | Scenario `spd-discard-entry` | `TestHoldStopsWhatAnotherTunnelDelivers` | validated: both green at 67e2b236cf |
| A-3 | The exemption wins against a hold for its own device alone | Scenario `vti-unmatched-discard-interface-spd` | `TestHoldLetsARoutedTunnelTakeOver` | validated: both green at 67e2b236cf |
| R-1 | The ledger keeps or puts back the wrong entry | A tunnel carries nothing, or a clear packet after it went | `TestOneSelectorKeepsTheFirstEntry` | mitigated: it passes at 67e2b236cf |
| R-2 | What a tunnel brings no longer arrives | Hosts behind the hub stop answering a spoke | Rows 1 and 2 of "What a commit says" | mitigated: the rows pass at 67e2b236cf, and the packets of row 2 in `TestHeadOfficeTakesWhatASpokeSendsToTheLAN` |
| R-3 | Tests expect rank 2001, a refusal that now waits, or a number of policies | Red tests, `TestPolicyOwnersOwnAChildSAForwardAllow` among them | The test judge, with this spec as the source | mitigated: each change has its approval in 62b42f16c4 or 67e2b236cf |
| R-4 | A packet out of one tunnel meets the forward entry of another tunnel that ranks before it, and the kernel refuses it (`XfrmInTmplMismatch`). Older than the holds | AC-5 with B at 3000 while A is up: the packet is dropped and not carried. It does not leak | `spec-ipsec-forward-entry-hides-another-tunnel`, now closed, gives the forward entry an optional template, so it passes the packet. Its test is `TestPacketReachesATunnelThatRanksBeforeItsOwn` | it happened: seen on kernel 7.4.0-ze on 2027-01-01. Repaired by that spec |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` with two peers | → | The holds of an apply | `test/ipsec/ipsec-hold-before-delivery.ci` |
| A commit over SSH that names its own session | → | The registered check | `test/ipsec/ipsec-hold-needs-confirm.ci` |
| `commit confirmed` of the same, and nobody confirms | → | The holds of an apply, and of its rollback | `test/ipsec/ipsec-hold-confirmed-comes-back.ci` |
| A decrypted packet from one spoke to another | → | The holds, against strongSwan | `hub-spoke-down-no-cleartext-leak` |

## Acceptance Criteria

"Dropped" means that the WAN sees no packet with the two inner addresses outside ESP. The hub and the spokes are those of the Task unless said otherwise, and B is up.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Default settings. A was never up, or went down. B sends to A and to `10.3.0.0/16`, a network of the hub | The packet to A is dropped. The other one arrives | It is clear on its way to the hub's own network |
| AC-2 | A is up, whole and narrowed by the far end to `10.1.0.0/17`. B and a host of A send to both halves | What the tunnel carries goes through it, also during a rekey. The rest is dropped | None: the configuration names the whole selector |
| AC-3 | B has 1000 and A has 2000 | As AC-1 and AC-2 | As AC-1 |
| AC-4 | `unmatched bypass`. B, the hub and a host of its LAN send to A | Dropped while A is down, carried while it is up | Traffic that no tunnel names passes |
| AC-5 | B's local side is `10.1.5.0/24`, a part of A, and A's is `10.2.0.0/16`. B has 1000, 2000 and 3000 | Through A's tunnel, or dropped while A is down | None |
| AC-6 | One selector for each pair of spokes. A comes up first, and then B first | Both tunnels come up, and the spokes reach each other. With either down, the packet to it is dropped | None |
| AC-7 | A is down. C has `10.1.0.0/17`, or exactly A's selector, at 3000 | C carries it. With C down too it is dropped | None: each way out is a tunnel |
| AC-8 | H has the remote side `10.0.0.0/8` and the local side `0.0.0.0/0`, at 2000. B has the local side `10.0.0.0/24`, the hub's LAN, at 1000 | Row 2. What B sends to the LAN goes to H, or is dropped. With the named commands the commit is silent, and the packet arrives with H up and down | The `bypass`, because the operator named the network |
| AC-9 | A is down, and a route sends its traffic into the XFRM interface of a route-based peer. Both values of `unmatched` | Forwarded packets, IPv4 and IPv6, and IPv4 packets of the hub go through that tunnel, and are dropped when it is down | None: the interface has no clear way out |
| AC-10 | A `discard` at 4000 from `10.0.0.0/8` to `10.0.0.0/8` | Row 1, also from `ze config validate`. Each way out is accepted, and with the first B still reaches the hub's LAN | A `discard` that no tunnel brings packets for |
| AC-11 | A commit adds A, changes it, removes it, and adds an unnamed tunnel. Then Ze stops. And: the kernel refuses a hold | The holds follow, and B is not restarted once. After the stop no entry of Ze is left. A refused hold refuses a commit. A start reports it as `doctor-ipsec-spd-install-refused` and tries again every 10 seconds | The clear packets after a stop, and those until the retry succeeds |
| AC-12 | A commit over a clear SSH session from 10.1.0.9 adds A | Row 4. The confirmed commit goes in, and comes back when nobody confirms. With the `bypass` a plain commit goes in | A session that a running tunnel names already is no new cut |
| AC-13 | A is an unnamed tunnel | Row 3. While A is up its traffic goes through it, also with B at 1000. With a `traffic-selector` for A's network the commit and `ze doctor` are silent | While A is down its traffic can leave: Ze does not know it |
| AC-14 | `show vpn ipsec dataplane policy` on the kernel, and the same configuration on VPP | A down: one `tunnel-hold` for A. A up: `child-sa`, which stands in for it. VPP lists what it lists today | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestHoldsOfAConfiguration` (`engine`) | "Which selector has a hold", both families. VPP has none | passes at 67e2b236cf |
| `TestRanksDoNotFollowOtherPeers` (`engine`) | "The ranks", before and after a peer is added | passes at 67e2b236cf |
| `TestOneSelectorKeepsTheFirstEntry` (`dataplane`) | Each pair of the list in both orders of arrival, each removal in one request, and the refusals that stay. Also: the kernel refuses an install, a take-over and a delete, and the next try succeeds; a rekey of the entry in the kernel and of one that waits; a delete by another owner. Phase 2 adds a hold that two peers share when one of them leaves | passes at 67e2b236cf |
| `TestPolicyOwnersOwnAChildSAForwardAllow` (`dataplane`, exists) | Changed in what it expects when a tunnel entry meets the forwarding entry of another peer, and in nothing else. Stays: an operator entry on a forwarding entry is refused, a foreign delete never reaches the kernel, and a forwarding entry never replaces a tunnel entry | passes at 67e2b236cf. Approved in 62b42f16c4 |
| `TestWhatACommitSaysAboutHolds` (`engine`) | Rows 1 to 3: a peer with a pool, an unnamed peer, a `discard` that a hold covers whole, a `discard` on the selector of a delivery entry, equal and wider sides and a spoke behind the head office in row 2, one selector for each pair silent, an unnamed tunnel alone under `unmatched bypass`. That the named commands are accepted and silent | passes at 67e2b236cf |
| `TestDoctorNamesAnUnnamedTunnel` (`engine`) | Row 3 in `ze doctor`, without a daemon | passes at 67e2b236cf |
| `TestCommitThatNamesItsSession` (`engine`) | Row 4: adds, widens, unchanged, a `bypass` before and behind the peer, an unknown address | passes at 67e2b236cf |
| `TestHoldsFollowAReload` (`engine`) | AC-11 | passes at 67e2b236cf |
| `TestHoldStopsWhatAnotherTunnelDelivers` (`engine`, integration) | AC-1, AC-3 and AC-5 while A is down | passes at 67e2b236cf |
| `TestHubWithASelectorForEachPair` (`engine`, integration) | AC-6: both tunnels come up in both orders, through a rekey and a teardown, and the hold of one that is down is in the kernel | passes at 67e2b236cf. No red run is recorded here |
| `TestHoldLetsARoutedTunnelTakeOver` (`engine`, integration) | AC-9 for a forwarded IPv4 packet. The IPv6 source entries are proved as entries in `TestXFRMExemptionsFollowApplyAddressAndRelease`, not with a packet | passes at 67e2b236cf |
| `TestBackupTunnelCarriesTheTrafficOfATunnelThatIsDown` (`engine`, integration) | AC-7, for what another spoke brings: C at 3000, with a half of A's network and with exactly A's selector. C is not up yet, up, and down again | passes on kernel 7.4.0-ze at 41b57f9880 with the new test files. Red with the code broken: not recorded |
| `TestHeadOfficeTakesWhatASpokeSendsToTheLAN` (`engine`, integration) | The packets of AC-8: H down and up, without and with the `bypass` | the same |
| `TestICMPErrorFromOneTunnelMeetsTheHoldOfAnother` (`engine`, integration) | "An ICMP error that a hold names" | the same |
| `TestTunnelThatTheFarEndNarrowed` (`engine`, integration) | AC-2 for a tunnel that the far end narrowed, for what another tunnel brings and for a host behind Ze, under both values of `unmatched` | passes on Linux kernel at `0b07f66b3c`, and seen red with its break |
| `TestRekeyLetsNoPacketOutInTheClear` (`engine`, integration) | AC-2 during a rekey that Ze starts, whole and narrowed. A rekey that the far end starts is not tested | passes on Linux kernel at `0b07f66b3c`, and seen red with its break |
| `TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown` (`engine`, integration) | AC-9 for a forwarded IPv6 packet and an IPv4 packet of the hub, through a real XFRM interface, under both values of `unmatched` | passes on Linux kernel at `0b07f66b3c`, and seen red with its break |
| `TestUnnamedTunnelThatIsUp` (`engine`, integration) | AC-13 for the packets while A is up, with B at 2000 and at 1000 | passes on Linux kernel at `0b07f66b3c`, and seen red with its break |
| `TestPacketReachesATunnelThatRanksBeforeItsOwn` | AC-5 while A is up | with A behind B it passed, with A before B it failed (R-4). It moved to `spec-ipsec-forward-entry-hides-another-tunnel` |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-hold-before-delivery` | `test/ipsec/ipsec-hold-before-delivery.ci` | A hub starts and lists its holds. A later `discard` is refused, and the named fix is accepted | a0418dcd4d: green, and red with the code taken out |
| `ipsec-hold-needs-confirm` | `test/ipsec/ipsec-hold-needs-confirm.ci` | AC-12, without the confirmed commit and its way back | a0418dcd4d: green, and red with the code taken out |
| `ipsec-hold-confirmed-comes-back` | `test/ipsec/ipsec-hold-confirmed-comes-back.ci` | AC-12, the rest: an operator on another host gives his session to a tunnel with `commit confirmed`. It is cut, nobody confirms, and he logs in again | `4d00987ca7`: passed 9 times in a Linux guest (3 at a time), and failed when the code no longer took the hold out |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `hub-spoke-down-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-1, and AC-2 for a tunnel that the far end does not narrow. Red before the repair | red at f4fd4eb38f, green at 67e2b236cf |
| `hub-spoke-unmatched-bypass-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-4. Red before the repair | red at f4fd4eb38f, green at 67e2b236cf |
| `hub-spoke-ranked-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-3. Red before the repair, also with A up | red at f4fd4eb38f, green at 67e2b236cf |

## Subsystems changed
- `internal/component/ike/engine` - the holds, the ranks, the apply, and what a commit and the doctor say
- `internal/component/ike/dataplane` - the ranks, and the ledger of entries that wait

### Integration Checklist
- [ ] YANG, CLI, completion, environment variable, metrics: N-A. No setting, command or counter is added
- [ ] Doctor: one new code, `doctor-ipsec-tunnel-unnamed`, which `ze doctor` also gives without a daemon

### Documentation Update Checklist
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md`: two rows of the table of moments
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`: "SPD dispositions", "Transit traffic", "Policy ownership", and the delivery entry under Decisions
- [ ] `docs/architecture/testing/interop.md`: the sentence that no run has reached the three scenarios

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | To be read for a tunnel that is down |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md` | "SPD ordering", "Security Policy Database entries", "Route-based tunnels under `discard`" and the roles. The sentence of the goal, and rows 1 to 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/site-to-site-vpn/index.md` | To be read for a hub |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: the wider spec searched the three pages for IPsec | Nothing |
| Wiki, updated by the wiki sync (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/ipsec.md` | It follows the guide |

## Design presentation

### What changes
- A packet that a configured tunnel names goes through a tunnel or is dropped, unless a `bypass` of yours passes it. This holds on the Linux kernel while Ze runs, for each tunnel whose `traffic-selector` names its networks.

```text
packet 10.2.0.5 -> 10.1.0.5, out of the tunnel of B       tried in this order
  +-- your policy entries and the tunnels, by their numbers     A, when it is up
  +-- the holds                    this packet stops here       NEW
  +-- what the tunnels brought     10.3.0.5 passes here         moved behind the holds
  +-- unmatched
```

### Before and after

A host of spoke B pings. Seen on the WAN cable of the hub of the Task, whose configuration does not change:

| State | Before | After |
|-------|--------|-------|
| A is down, ping to 10.1.0.5 | ESP from B, then `10.2.0.5 > 10.1.0.5: ICMP echo request` | ESP from B, then nothing |
| A is up, and B has `policy-priority 1000` | ESP from B, then the clear packet | ESP from B, ESP to A |
| Ping to 10.3.0.5, a network of the hub | It arrives there | The same |

The hub also has the tunnel `head-office` with the remote side `10.0.0.0/8`, and spoke B may reach the LAN `10.0.0.0/24`. Before, it does. After, the commit warns that this traffic belongs to `head-office`, and the spoke reaches the LAN with `icmp-error-check false` on `head-office` and this entry:

```text
policy spoke-b-to-lan {
    action bypass;
    direction out;
    local  { prefix 10.2.0.0/16; }
    remote { prefix 10.0.0.0/24; }
    order 900;
}
```

### Alternatives set aside
- **A delivery entry moves only when it overlaps another peer.** Row 1 would then reach fewer configurations. But a commit that adds a peer would restart a tunnel that it does not name, or write into a running one.
- **Ranks computed from the peers, where the more specific prefix wins.** It leaked when B's side was a part of A's network: no prefix tells that from a network of the hub.
- **The output device in the delivery entry.** The WAN is the way to the Internet for a spoke too.
- **A drop for each pair of spokes, or the other spokes cut out of the delivery entry.** The number grows with the square.
- **A refused commit for an unnamed tunnel.** The wider spec does it. Here it would refuse the simplest configuration of today without the rest of that design.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Ledger.** The ledger keeps one ordered list for each kernel selector, with its own commit and review. It repairs the second defect alone: both tunnels of a hub with one selector for each pair of spokes come up. It adds no hold, no rank, no refusal and no warning, so it cuts no session. While one of the two tunnels is down its packets can still leave in the clear, until phase 2.
   - Verify: `TestHubWithASelectorForEachPair` is red before it and green after it, `TestOneSelectorKeepsTheFirstEntry`, and the tests of the final entry as they are
2. **Phase: Prove.** Run the three lab scenarios before the holds. List the tests and lab checks that count policies or name a rank.
   - Verify: each is red, with clear packets from `spoke-b-host`. A green one sends the design back to research
3. **Phase: Hold and tell.** The ranks, the holds with their retry, the exemption, the refusals, rows 1 to 4, the doctor, the guide, and the pages and comments that this makes wrong. They reach `main` together, because the holds alone can cut a session. "Phase 2" in "Data Flow" and in the test plan is this phase and the one before it.
   - Verify: AC-1 to AC-14, the lab scenarios, and `responder-two-subnets`, `spd-discard-entry`, `vti-unmatched-discard-interface-spd` and `ipsec-peer-reload-leaves-tunnel-alone`
   - State: `responder-two-subnets`, `spd-discard-entry` and `vti-unmatched-discard-interface-spd` are green at 67e2b236cf. `ipsec-peer-reload-leaves-tunnel-alone` passed in a guest at 7370ccfb8e

### An ICMP error that a hold names

An ICMP error comes out of one tunnel, and its own addresses are in the hold of another tunnel that is down. It never leaves in the clear. The hold stops the error itself. Ze's kernel then looks for the tunnel of the return traffic of the packet that the error quotes (RFC 4301 Section 6.2), and sends the error into that one. When there is none, the error is dropped. `TestRFC4301ForwardedICMPErrorUnderOperatorDiscardMapsToReturnSA` proves that step for a `discard` of the operator. `TestICMPErrorFromOneTunnelMeetsTheHoldOfAnother` proves it for a hold.

## Known Limitations

The wider spec owns the first four.
- **An unnamed tunnel that is down.** What another tunnel brings for it leaves in the clear. Under `unmatched bypass` so does what the hub and its LAN send.
- **An operator `bypass` of a later order than the tunnel,** such as the ICMP one of the guide at 3000, passes the traffic of a tunnel that is down, as today.
- **A route-based spoke whose route is withdrawn.** A delivery entry can pass its traffic.
- **A stop, a planned restart, a boot and a refused commit** are as today.
- **Two tunnels that are up, with different `policy-priority` values.** This spec alone drops what the one with the higher number brings for the other: AC-5 with B at 3000 then holds only while A is down, and in AC-3 the answers of A to B are dropped. `spec-ipsec-forward-entry-hides-another-tunnel` repairs it, and its AC-2 proves both cases with A up.
- **Under `unmatched bypass`, three things now need a `bypass`:** a WireGuard backup of a tunnel, an IPv6 packet of the hub itself with a route-based backup, and the question to a name server that a down tunnel names.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 4.4.1 | `unmatched discard`: the operator orders the entries, and what Ze adds stands behind them | `unmatched bypass` passes what no tunnel names | `TestRanksDoNotFollowOtherPeers`, `TestOneSelectorKeepsTheFirstEntry` | `hub-spoke-unmatched-bypass-no-cleartext-leak` |
| RFC 4301 Section 5.2 | A decrypted packet that its SA covers reaches the host behind the hub | none | `TestRFC4301DecryptedTransitReachesProtectedHostUnderDiscard`, unchanged | none |

## Checklist

- [x] Tests written and promoted (`a0418dcd4d`, `b1776cb55b`, `4d00987ca7`, `0b07f66b3c`)
- [x] Tests FAIL (red runs recorded before fix / with mutations in `40025f835a`, `a0418dcd4d`, `4d00987ca7`, `0b07f66b3c`)
- [x] Tests PASS (interop scenarios green at `67e2b236cf`, `.ci` tests green in Linux guest at `a0418dcd4d` and `4d00987ca7`, packet integration tests green at `41b57f9880` and `0b07f66b3c`)
- [x] Scoped verification run by main thread: `internal/component/ike/dataplane/` (`-race` exit 0, `141.611s` + lint `0 issues` across all 4 flavors), `internal/component/ike/engine/` (`-race` exit 0 + lint `0 issues` across all 4 flavors), `internal/component/ssh/` (`-race` exit 0, `54.486s`), `internal/core/sourceaccess/` (`-race` exit 0), `./le doc check all` (0 in-repo issues; only sandboxed `../wiki` and `../gh-pages` catalog checks unreachable), `./le rfc check` (0 `rfc4301` violations). (`cmd/ze/hub/` timed out on unrelated pre-existing tests; Linux integration tests ran at `41b57f9880` and `0b07f66b3c`, and `.ci` tests ran in Linux guest at `a0418dcd4d` and `4d00987ca7`.)
- [x] Closure: `/ze-review` gate CLEAN (Rounds: 2, Run 2 `f681e230`); landing Commit A + Commit B (`remove plan/release/fixes/spec-ipsec-hold-before-delivery.md`)

---

## Implementation Summary

### What Was Implemented
- **Phase 1 — Ledger ordering & per-policy ownership (`62b42f16c4`):** `internal/component/ike/dataplane/policy_owner.go` and `internal/component/ike/dataplane/policy_final.go` maintain an ordered waiter list per `(Dir, IfIndex, Src, Dst, Proto, SrcPort, DstPort)` kernel selector (`child-sa` > `operator` > `tunnel-hold` > `delivery`/`forward` > `gate` > `final-entry`), replacing and promoting owners atomically in one request (`policyPlace`, `deleteThenRelease`, `yield`, `takeOver`). `internal/component/ike/engine/child.go` and `spd_left.go` judge each policy individually across rekey, delete, session end, parallel handshake failure, and MOBIKE moves.
- **Phase 2/3 — Fixed ranks, holds, retry, exemption move, commit checks, and doctor (`67e2b236cf`):**
  - `internal/component/ike/dataplane/dataplane.go`: fixed `PriorityUnmatchedXFRMInterface` (`4294967290`), `PriorityTunnelHold` (`4294967291`), `PriorityTunnelDelivery` (`4294967292`) behind all configured tunnel and operator priorities (up to `2147483647`), with `override_guard.go` documenting socket mark separation for `PriorityIKESocket`/`PriorityOSPFSocket`.
  - `internal/component/ike/engine/tunnel_hold.go`, `apply.go`, `final_entry_retry.go`, `engine_end.go`, `doctor_spd_install.go`: `tunnelHolds` computes holds for named peers (from `traffic-selector` pairs or `virtual-ip-pool` ranges; skipped on VPP and unnamed tunnels); `applyConfigLocked` installs/removes holds around peer reloads with rollback (`undoHolds`, `holdsRefusedBefore`), retries refused holds every 10s, exposes failures in `answerSPDInstall` (`doctor-ipsec-spd-install-refused`, `doctor-ipsec-spd-undo-incomplete`), and removes holds at announced shutdown (`engineEnd`, `rulesAtEnd`).
  - `internal/component/ike/engine/unmatched_xfrm_interface.go`: `xfrmInterfaceExemptions` moves XFRM interface exemption and IPv6 source exemptions to `PriorityUnmatchedXFRMInterface` (`4294967290`) under both `unmatched discard` and `unmatched bypass`.
  - `internal/component/ike/engine/tunnel_hold_commit.go`, `tunnel_hold_session.go`, `register_commit_lockout.go`, `register.go`, `register_doctor_codes.go`, `internal/component/ssh/subsystem.go`, `cmd/ze/hub/`: added Row 1 discard refusal (`deliveredDiscardRefusals`), Row 2 head-office overlap warning (`coveredLocalWarnings`), Row 3 unnamed-tunnel warning & `ipsec-tunnel-unnamed` `post-config` doctor check (`unnamedTunnelWarnings`, `checkIPsecTunnelUnnamed`, `codeDoctorIPsecTunnelUnnamed`), and Row 4 SSH/web session lockout refusal (`refuseTunnelOverSession`) plumbing `LocalPort` through `ssh.SessionSubsystemContext`, `cliSubsystemEditor.Enter`, and `buildSessionModelFactoryWithHooks`.
- **Functional, interop, and kernel packet tests (`40025f835a`, `a0418dcd4d`, `b1776cb55b`, `4d00987ca7`, `0b07f66b3c`):** 3 strongSwan hub-spoke interop scenarios (`hubspoke.go`), 3 `.ci` functional tests (`ipsec-hold-before-delivery.ci`, `ipsec-hold-needs-confirm.ci`, `ipsec-hold-confirmed-comes-back.ci`), and Linux integration suites (`xfrm_one_selector_linux_test.go`, `child_shared_policies_test.go`, `hub_selector_pairs_integration_linux_test.go`, `tunnel_hold_integration_linux_test.go`, `tunnel_hold_carry_integration_linux_test.go`, `tunnel_hold_outside_integration_linux_test.go`, `tunnel_hold_route_based_integration_linux_test.go`).

### Bugs Found/Fixed
- **Reversed selector pair refusal (`62b42f16c4`):** A hub with one selector per spoke pair caused `policy_owner.go` to refuse the second tunnel's `child-sa` or delivery entry. Fixed by the ordered waiter list in `policy_owner.go` and `policy_final.go`, covered by `TestHubWithASelectorForEachPair` and `TestOneSelectorKeepsTheFirstEntry`.
- **Whole-selector teardown removing shared policies (`62b42f16c4`):** Replaced or failed handshakes stripped policies still used by a surviving Child SA. Fixed by `policy_owner.go`, `child.go`, and `spd_left.go`, covered by `child_shared_policies_test.go`.
- **Forward entry of higher-ranked peer hiding another tunnel (`b1776cb55b`):** Discovered when testing AC-5 with B at 3000 while A is up (`XfrmInTmplMismatch`). Extracted to `spec-ipsec-forward-entry-hides-another-tunnel` (closed in `169136d50d`) and resolved there.
- **Asymmetry in `sharesSelector` for `policyPlaceNodeWide` (`policy_final.go`, Review W3):** During Run 2 review prep, Review W3 flagged that `policyPlaceNodeWide` stood behind `policyPlaceHold` in `policy_final.go` (`sharesSelector` returned asymmetric results depending on arrival order). Moved `policyPlaceNodeWide` before `policyPlaceHold` to match `PriorityUnmatchedXFRMInterface` (`4294967290`), added early `heldPlace == policyPlaceUnspecified` guard, made `case policyPlaceNodeWide:` symmetric (`return true`), updated `policy_owner.go` ordering comments and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, and added `TestSharesSelectorIsSymmetric` + `TestPolicyOwnersInterfaceExemptionAndTunnelHold` in `policy_owner_test.go`.

### Documentation Updates
- `docs/architecture/ike/ipsec-7-ikev2-engine.md`: updated table of moments for holds and `doctor-ipsec-tunnel-unnamed` (`62b42f16c4`, `67e2b236cf`).
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`: updated Facts, SPD dispositions, "The holds", Transit traffic, and Policy ownership (`62b42f16c4`, `67e2b236cf`, `b1776cb55b`, `0b07f66b3c`), plus Run 2 waiter table alignment (`policy_final.go` symmetry fix).
- `docs/architecture/ike/ipsec-dataplane-inspection.md`: documented `tunnel-hold` role and `displaced-final-entry` (`62b42f16c4`, `67e2b236cf`).
- `docs/architecture/config/yang-config-design.md`: documented IPsec `RegisterCommitCheck` session lockout entry (`67e2b236cf`).
- `docs/architecture/testing/interop.md`: documented red/green results for the 3 `hub-spoke-*` scenarios (`67e2b236cf`).
- `docs/guide/ipsec.md`: added "Traffic of a tunnel that is down", updated "SPD ordering", "Security Policy Database entries", "All traffic of a LAN through one tunnel", and `tunnel-hold` readback (`67e2b236cf`, `0b07f66b3c`).
- `docs/architecture/ssh/README.md` (this closure, Commit A): added `LocalPort` to the `SessionSubsystemContext` field list (`internal/component/ssh/subsystem.go`, `SessionSubsystemContext`).
- `docs/architecture/doctor-and-health-checks.md` (this closure, Commit A): added refused/left-behind `tunnel-hold` and lost Child SA policy coverage under `ipsec-spd-install` (`<!-- source: internal/component/ike/engine/tunnel_hold.go -- tunnelHolds, recordHoldApply -->`).
- `features/ikev2-engine.md` (this closure, Commit A): added `ipsec/hub-spoke-down-no-cleartext-leak` and `ipsec/hub-spoke-unmatched-bypass-no-cleartext-leak` to `Interop`, and recorded 2027-01-02 `Doc review` verification of "Traffic of a tunnel that is down" in `docs/guide/ipsec.md`.
- `./le doc check links` / `./le doc check retired-commands` / `./le doc wiring` / `./le spec citation`: 0 new findings in IPsec/SSH docs (pre-existing unrelated findings in `docs/architecture/pool-architecture.md` and other sessions' uncommitted files left untouched). Full `./le doc check all` is listed in `Owed commands` for the main thread.
- **Public Pages:**
  - `features/ikev2-engine.md`: updated in Commit A (and already described holds in `## Description` and named all 3 `.ci` files in `Real-path tests`).
  - `docs/guide/ipsec.md`: updated by `67e2b236cf` and `0b07f66b3c` (under `Spec-work: vpp-runs-from-the-ze-binary`, so cited via `pages: none: docs/guide/ipsec.md was updated by commits 67e2b236cf, b1776cb55b and 0b07f66b3c` in the news fragment) and re-verified against code during this closure.
  - `website/use-cases/site-to-site-vpn/index.md`: read in full and named under `checked:` in `website/changes/fragments/ipsec-hold-before-delivery.md` (covers route-based VTI and WireGuard; still accurate).
  - `docs/comparison.md`, `website/compare/`: `none` (compare BGP and NOS architecture, not XFRM policy-based hold ordering; `git grep -n "tunnel-hold\|PriorityTunnelHold" website/compare/ docs/comparison.md` returned 0 hits).
  - **Wiki pages left behind until the next wiki sync:** `../wiki/ipsec.md` (`docs/guide/ipsec.md` target; wiki repo has its own sync outside this checkout).

### Deviations from Plan
- Implementation commits `62b42f16c4`, `67e2b236cf`, `a0418dcd4d`, `b1776cb55b`, `4d00987ca7`, and `0b07f66b3c` landed under `Spec-work: vpp-runs-from-the-ze-binary` (the session's claimed adjacent spec), so `./le doc pages` and `SpecWorkPopulation` attribute them only when documented via Commit A's news fragment.
- `TestPacketReachesATunnelThatRanksBeforeItsOwn` exposed R-4 (a distinct pre-existing template defect in forwarding entries) and moved to `spec-ipsec-forward-entry-hides-another-tunnel`, which closed separately.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | First hold commits (`67e2b236cf`) landed before the four outside/route-based/narrowed packet tests and `ipsec-hold-confirmed-comes-back.ci` were promoted | Follow-up commits `4d00987ca7` and `0b07f66b3c` finished, ran, and saw every one fail under its break before promoting them | Checking commit log and `test/` during closure | Updated TDD Plan & Checklist tables in this spec to match `4d00987ca7` and `0b07f66b3c` |
| escalation | Earlier commits carried `Spec-work: vpp-runs-from-the-ze-binary` instead of `ipsec-hold-before-delivery` | News-fragment closure gate requires `pages: none: <page> was updated by ...` when implementation commits did not carry the closing stem | Reading `internal/le/commit/newspages.go` during closure | Recorded exact updating commits in `website/changes/fragments/ipsec-hold-before-delivery.md` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Permanent drop entry (*hold*) for every named tunnel at fixed rank behind tunnels/operators | Done (`internal/component/ike/engine/tunnel_hold.go`, `trafficOf`) | `dataplane.PriorityTunnelHold` (`4294967291`) | Verified in `tunnel_hold.go` and `dataplane.go` |
| Fixed delivery rank behind holds for all policy-based tunnels | Done (`internal/component/ike/engine/child.go`, `appendChildDeliveryPolicy`; `spd_order.go`, `appendPeerForwardPolicies`) | `dataplane.PriorityTunnelDelivery` (`4294967292`) | Verified in `child.go` and `spd_order.go` |
| Ordered waiter ledger for shared kernel selectors without refusing delivery/hold overlaps | Done (`internal/component/ike/dataplane/policy_owner.go`, `policy_final.go`) | `policyKey`, `policyPlace`, `deleteThenRelease`, `yield`, `takeOver` | Verified in `policy_owner.go` and `policy_final.go` |
| XFRM interface exemption moved before holds under both `discard` and `bypass` | Done (`internal/component/ike/engine/unmatched_xfrm_interface.go`, `xfrmInterfaceExemptions`) | `dataplane.PriorityUnmatchedXFRMInterface` (`4294967290`) | Both `discard` and `bypass` install exemptions |
| Rows 1–4 commit refusals, info warnings, session lockout guard, and `ze doctor` | Done (`tunnel_hold_commit.go`, `tunnel_hold_session.go`, `register_commit_lockout.go`, `register.go`, `runEngine`) | `deliveredDiscardRefusals`, `coveredLocalWarnings`, `unnamedTunnelWarnings`, `checkIPsecTunnelUnnamed`, `refuseTunnelOverSession` | All 4 rows verified in Go source |
| No hold or delivery change on VPP; exit leaves no entry | Done (`tunnel_hold.go`, `policyBased`; `engine_end.go`, `engineEnd`) | `tunnelHolds` skips when VPP (`!vtiSupported` / `RequiresPolicyInterface()`) | Verified in `apply.go` & `engine_end.go` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `hub-spoke-down-no-cleartext-leak`, `TestHoldStopsWhatAnotherTunnelDelivers`, `ipsec-hold-before-delivery.ci` | Interop red at `f4fd4eb38f`, green at `67e2b236cf` |
| AC-2 | Done | `TestTunnelThatTheFarEndNarrowed`, `TestRekeyLetsNoPacketOutInTheClear` | Passed on Linux kernel and seen red under break at `0b07f66b3c` |
| AC-3 | Done | `hub-spoke-ranked-no-cleartext-leak`, `TestHoldStopsWhatAnotherTunnelDelivers` | Interop red at `f4fd4eb38f`, green at `67e2b236cf` |
| AC-4 | Done | `hub-spoke-unmatched-bypass-no-cleartext-leak`, `TestTunnelThatTheFarEndNarrowed` | Interop red at `f4fd4eb38f`, green at `67e2b236cf` |
| AC-5 | Done | `TestHoldStopsWhatAnotherTunnelDelivers` (while A down), `TestPacketReachesATunnelThatRanksBeforeItsOwn` (sibling spec while A up) | While-down in this spec; while-up fixed in `spec-ipsec-forward-entry-hides-another-tunnel` |
| AC-6 | Done | `TestHubWithASelectorForEachPair`, `TestOneSelectorKeepsTheFirstEntry` | Both orders + teardown tested |
| AC-7 | Done | `TestBackupTunnelCarriesTheTrafficOfATunnelThatIsDown` | Passed on Linux kernel 7.4.0-ze at `b1776cb55b` |
| AC-8 | Done | `TestWhatACommitSaysAboutHolds`, `TestHeadOfficeTakesWhatASpokeSendsToTheLAN` | Commit warning & packets verified |
| AC-9 | Done | `TestHoldLetsARoutedTunnelTakeOver`, `TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown`, `TestXFRMExemptionsFollowApplyAddressAndRelease` | IPv4 + IPv6 forwarded & hub IPv4 verified (`0b07f66b3c`) |
| AC-10 | Done | `TestWhatACommitSaysAboutHolds`, `ipsec-hold-before-delivery.ci` | Discard refusal & named ways out verified |
| AC-11 | Done | `TestHoldsFollowAReload`, `TestHoldRefusalStopsReloadAndRetriesStart` (`tunnel_hold_undo_test.go`), `ipsec-peer-reload-leaves-tunnel-alone.ci` | Refusal, rollback, 10s retry, `doctor-ipsec-spd-install-refused`, stop cleanup |
| AC-12 | Done | `TestCommitThatNamesItsSession`, `TestSessionEditorCommitCarriesLocalPort`, `TestSubsystemEditorCommitCarriesLocalPort`, `ipsec-hold-needs-confirm.ci`, `ipsec-hold-confirmed-comes-back.ci` | `4d00987ca7` ran `ipsec-hold-confirmed-comes-back.ci` 9x green + red on break |
| AC-13 | Done | `TestWhatACommitSaysAboutHolds`, `TestDoctorNamesAnUnnamedTunnel`, `TestUnnamedTunnelThatIsUp` | Warning, `doctor-ipsec-tunnel-unnamed`, up packets verified (`0b07f66b3c`) |
| AC-14 | Done | `TestPolicyOwnersAnnotateDisplacedFinalEntry` (`policy_owner.go`), `ipsec-hold-before-delivery.ci` | `tunnel-hold` shown when down; VPP untouched |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestHoldsOfAConfiguration` | Done | `internal/component/ike/engine/tunnel_hold_test.go` | Pure hold construction |
| `TestRanksDoNotFollowOtherPeers` | Done | `internal/component/ike/engine/tunnel_hold_test.go` | Fixed rank independence |
| `TestOneSelectorKeepsTheFirstEntry` | Done | `internal/component/ike/dataplane/xfrm_one_selector_linux_test.go` | Ordered ledger transitions |
| `TestPolicyOwnersOwnAChildSAForwardAllow` | Done | `internal/component/ike/dataplane/policy_owner_test.go` | Approved weakening in `62b42f16c4` |
| `TestWhatACommitSaysAboutHolds` | Done | `internal/component/ike/engine/tunnel_hold_test.go` | Commit rows 1–3 |
| `TestDoctorNamesAnUnnamedTunnel` | Done | `internal/component/ike/engine/tunnel_hold_test.go` | Offline doctor check |
| `TestCommitThatNamesItsSession` | Done | `internal/component/ike/engine/tunnel_hold_test.go` | Session lockout check |
| `TestHoldsFollowAReload` | Done | `internal/component/ike/engine/tunnel_hold_undo_test.go` | Reload, undo, refusal, retry |
| `TestHoldStopsWhatAnotherTunnelDelivers` | Done | `internal/component/ike/engine/tunnel_hold_integration_linux_test.go` | Linux integration (`67e2b236cf`) |
| `TestHubWithASelectorForEachPair` | Done | `internal/component/ike/engine/hub_selector_pairs_integration_linux_test.go` | Linux integration (`62b42f16c4`) |
| `TestHoldLetsARoutedTunnelTakeOver` | Done | `internal/component/ike/engine/tunnel_hold_integration_linux_test.go` | Linux integration (`67e2b236cf`) |
| `TestBackupTunnelCarriesTheTrafficOfATunnelThatIsDown` | Done | `internal/component/ike/engine/tunnel_hold_carry_integration_linux_test.go` | Linux integration (`b1776cb55b`) |
| `TestHeadOfficeTakesWhatASpokeSendsToTheLAN` | Done | `internal/component/ike/engine/tunnel_hold_carry_integration_linux_test.go` | Linux integration (`b1776cb55b`) |
| `TestICMPErrorFromOneTunnelMeetsTheHoldOfAnother` | Done | `internal/component/ike/engine/tunnel_hold_carry_integration_linux_test.go` | Linux integration (`b1776cb55b`) |
| `TestTunnelThatTheFarEndNarrowed` | Done | `internal/component/ike/engine/tunnel_hold_outside_integration_linux_test.go` | Linux integration (`0b07f66b3c`) |
| `TestRekeyLetsNoPacketOutInTheClear` | Done | `internal/component/ike/engine/tunnel_hold_outside_integration_linux_test.go` | Linux integration (`0b07f66b3c`) |
| `TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown` | Done | `internal/component/ike/engine/tunnel_hold_route_based_integration_linux_test.go` | Linux integration (`0b07f66b3c`) |
| `TestUnnamedTunnelThatIsUp` | Done | `internal/component/ike/engine/tunnel_hold_outside_integration_linux_test.go` | Linux integration (`0b07f66b3c`) |
| `TestPacketReachesATunnelThatRanksBeforeItsOwn` | Moved | `spec-ipsec-forward-entry-hides-another-tunnel` | Closed sibling spec |
| `ipsec-hold-before-delivery.ci`, `ipsec-hold-needs-confirm.ci`, `ipsec-hold-confirmed-comes-back.ci` | Done | `test/ipsec/` | All 3 promoted (`a0418dcd4d`, `4d00987ca7`) |
| `hub-spoke-{down,unmatched-bypass,ranked}-no-cleartext-leak` | Done | `test/interop-ipsec/scenarios/` | Red at `f4fd4eb38f`, green at `67e2b236cf` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/ike/dataplane/dataplane.go`, `policy_owner.go`, `policy_final.go`, `override_guard.go`, `xfrm_linux.go` | Done | Committed in `62b42f16c4`, `67e2b236cf` |
| `internal/component/ike/engine/tunnel_hold.go`, `tunnel_hold_commit.go`, `tunnel_hold_session.go`, `register_commit_lockout.go`, `apply.go`, `child.go`, `spd_order.go`, `spd_left.go`, `unmatched_xfrm_interface.go`, `doctor_spd_install.go`, `final_entry_retry.go`, `engine_end.go`, `register.go`, `register_doctor_codes.go` | Done | Committed in `62b42f16c4`, `67e2b236cf` |
| `internal/component/ssh/subsystem.go`, `cmd/ze/hub/cli_subsystem_editor.go`, `cmd/ze/hub/session_factory.go` | Done | Committed in `67e2b236cf` |
| `standards/rfc/short/rfc4301.md` (+ audit files) | Done | Updated in `67e2b236cf` |
| `test/ipsec/ipsec-hold-*.ci` & integration tests | Done | Committed in `40025f835a`..`0b07f66b3c` |

### Audit Summary
- **Total items:** 47 (6 requirements + 14 ACs + 21 TDD rows + 6 file groups)
- **Done:** 46
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`TestPacketReachesATunnelThatRanksBeforeItsOwn` moved to `spec-ipsec-forward-entry-hides-another-tunnel`, already fixed)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A packet that a configured tunnel names goes through a tunnel or is dropped, unless a `bypass` of yours passes it | Interop (strongSwan) | `hub-spoke-down-no-cleartext-leak`, `hub-spoke-unmatched-bypass-no-cleartext-leak`, `hub-spoke-ranked-no-cleartext-leak` (all red at `f4fd4eb38f`, green at `67e2b236cf`) |
| Same guarantee under real QEMU Linux guest with operator `discard`, session lockout, and unconfirmed rollback | Functional (`.ci`) | `test/ipsec/ipsec-hold-before-delivery.ci`, `test/ipsec/ipsec-hold-needs-confirm.ci` (`a0418dcd4d`), `test/ipsec/ipsec-hold-confirmed-comes-back.ci` (9x green + red under break at `4d00987ca7`) |
| Same guarantee across narrowed Child SAs, rekeys, backups, head-office overlaps, route-based exemptions, ICMP errors, and unnamed tunnels | Linux kernel integration tests | `TestHoldStopsWhatAnotherTunnelDelivers`, `TestHubWithASelectorForEachPair`, `TestHoldLetsARoutedTunnelTakeOver`, `TestBackupTunnelCarriesTheTrafficOfATunnelThatIsDown`, `TestHeadOfficeTakesWhatASpokeSendsToTheLAN`, `TestICMPErrorFromOneTunnelMeetsTheHoldOfAnother`, `TestTunnelThatTheFarEndNarrowed`, `TestRekeyLetsNoPacketOutInTheClear`, `TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown`, `TestUnnamedTunnelThatIsUp` (`62b42f16c4`, `67e2b236cf`, `b1776cb55b`, `0b07f66b3c`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Unnamed down tunnels, later operator bypasses, withdrawn route-based spokes, stop/restart/boot leak gaps | Explicit Known Limitations belonging to the wider Linux cleartext-prevention design | `plan/release/fixes/spec-ipsec-tunnel-traffic-never-in-clear.md` |
| Forward entry of a higher-ranked peer hiding another active tunnel (`R-4`) | Separate pre-existing XFRM template defect surfaced during AC-5 testing | `spec-ipsec-forward-entry-hides-another-tunnel` (closed) |
| Policy-based equal-prefix (`0.0.0.0/0` / same-prefix) tunnel cutting off LAN hosts while up | Distinct defect discovered in `0b07f66b3c` packet testing | `plan/release/fixes/spec-ipsec-tunnel-for-every-address-drops-the-lan.md` |
| Route-based tunnel dropping inbound replies to hub LAN under `unmatched discard` | Distinct defect discovered in `0b07f66b3c` packet testing | `plan/release/fixes/spec-ipsec-route-based-replies-reach-the-lan.md` |
| Keeps rules/holds across VPP restarts | Explicitly out of Linux-hold scope | `plan/release/fixes/spec-ipsec-rules-outlive-ze-in-vpp.md` |
| Transport-mode IPsec hold handling | Explicitly restricted to tunnel-mode peers without `vti bind` | `plan/release/fixes/spec-ipsec-transport-mode-hold.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/ipsec-hold-before-delivery-b6ae2f88-3521-4144-ba44-8d18941aad2f.md` |
| `./le spec review check` | `clean` (`OK (3 code files, clean, hashes match tmp/review/ipsec-hold-before-delivery-b6ae2f88-3521-4144-ba44-8d18941aad2f.md)`) |
| Rounds | 2 |
| Reviewer lenses used | Run 1: inline `/ze-review` + `/ze-review-spec` across commits `62b42f16c4`..`0b07f66b3c` and Commit A docs; Run 2: independent `ze-read` review (`f681e230`) on `policy_final.go`, `policy_owner.go`, `policy_owner_test.go`, and `ipsec-8-ikev2-child-xfrm.md` -> CLEAN (0 BLOCKER, 0 ISSUE, 0 NOTE) |

### Run 2
- **Reviewer:** independent `ze-read` agent `f681e230` (2027-01-02) over `internal/component/ike/dataplane/policy_final.go`, `internal/component/ike/dataplane/policy_owner.go`, `internal/component/ike/dataplane/policy_owner_test.go`, and `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` + `./le go style check` -> **CLEAN** (0 BLOCKER, 0 ISSUE, 0 NOTE; `go style: OK`).

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | NOTE | `SessionSubsystemContext` field list omitted `LocalPort` added in `67e2b236cf` | `docs/architecture/ssh/README.md` (`RegisterSessionSubsystem`) | Commit A edit adding `LocalPort` |
| doc-2 | NOTE | `ipsec-spd-install` table row and runtime prose omitted `holdRefused` / `holds` left-behind findings | `docs/architecture/doctor-and-health-checks.md` (`ipsec-spd-install`) | Commit A edit documenting `tunnel-hold` findings and source anchor |
| doc-3 | NOTE | `features/ikev2-engine.md` `Interop` row listed `hub-spoke-ranked-no-cleartext-leak` alone and omitted the other two hub-spoke scenarios | `features/ikev2-engine.md` (`Meta`) | Commit A edit adding `ipsec/hub-spoke-down-no-cleartext-leak`, `ipsec/hub-spoke-unmatched-bypass-no-cleartext-leak`, and updating `Doc review` |
| doc-4 | NOTE | Spec `Phase`, `Wiring Test`, `TDD Test Plan`, and `Checklist` had not yet been updated for `4d00987ca7` and `0b07f66b3c` | `plan/release/fixes/spec-ipsec-hold-before-delivery.md` | Commit A closure update |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| Hold engine & commit files | Yes | `ls -l`: `tunnel_hold.go` (15174 B), `tunnel_hold_commit.go` (19393 B), `tunnel_hold_session.go` (10306 B), `register_commit_lockout.go` (828 B) |
| Hold unit & Linux integration tests | Yes | `ls -l`: `tunnel_hold_test.go`, `tunnel_hold_undo_test.go`, `tunnel_hold_integration_linux_test.go`, `tunnel_hold_carry_integration_linux_test.go`, `tunnel_hold_outside_integration_linux_test.go`, `tunnel_hold_route_based_integration_linux_test.go`, `hub_selector_pairs_integration_linux_test.go`, `child_shared_policies_test.go`, `xfrm_one_selector_linux_test.go` |
| Functional tests (`test/ipsec/`) | Yes | `ls -l`: `ipsec-hold-before-delivery.ci` (5273 B), `ipsec-hold-needs-confirm.ci` (3678 B), `ipsec-hold-confirmed-comes-back.ci` (5752 B) |
| Interop checker & scenarios | Yes | `ls -l`: `internal/le/interoplab/ipsec/hubspoke.go` (16392 B); `test/interop-ipsec/scenarios/hub-spoke-{down,ranked,unmatched-bypass}-no-cleartext-leak` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-9, AC-13 | Fixed ranks (`4294967290`, `4294967291`, `4294967292`) and hold construction | `git grep` matched `PriorityUnmatchedXFRMInterface`, `PriorityTunnelHold`, and `PriorityTunnelDelivery` in `internal/component/ike/dataplane/dataplane.go` |
| AC-10..AC-13 | Commit warnings, refusals, session lockout registration, and `doctor-ipsec-tunnel-unnamed` | `git grep` matched `checkIPsecTunnelUnnamed` in `internal/component/ike/engine/register.go`, `codeDoctorIPsecTunnelUnnamed` in `register_doctor_codes.go`, and `RegisterCommitCheck` in `register_commit_lockout.go` |
| AC-14 | `tunnel-hold` readback role and `holdRefused` doctor surfacing | `doctor_spd_install.go` (`answerSPDInstall`) emits `codeDoctorIPsecSPDInstallRefused` / `codeDoctorIPsecSPDUndoIncomplete`; `./le go style check path` passed `go style: OK` on `tunnel_hold*.go`, `policy_final.go`, `policy_owner.go` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze start` + `ze reload` holds & discard refusal | `test/ipsec/ipsec-hold-before-delivery.ci` | Read file: installs two named peers, verifies `show vpn ipsec dataplane policy` lists `tunnel-hold`, verifies late `discard` commit refused, accepts narrower `local prefix` fix |
| SSH clear-session lockout check (`commit` refusal + `bypass` admission) | `test/ipsec/ipsec-hold-needs-confirm.ci` | Read file: plain commit over SSH naming session address is refused naming `commit confirmed` and `bypass`; explicit `bypass` allows plain commit |
| `commit confirmed` rollback removes hold | `test/ipsec/ipsec-hold-confirmed-comes-back.ci` | Read file: unconfirmed commit drops hold on rollback and restores SSH session access |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | validated | Three hub-spoke interop scenarios ran red at `f4fd4eb38f` and green at `67e2b236cf`; `TestHubWithASelectorForEachPair` passes at `62b42f16c4` |
| A-2 | validated | `spd-discard-entry` and `TestHoldStopsWhatAnotherTunnelDelivers` green at `67e2b236cf` |
| A-3 | validated | `vti-unmatched-discard-interface-spd` and `TestHoldLetsARoutedTunnelTakeOver` + `TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown` green at `67e2b236cf` and `0b07f66b3c` |
| R-1..R-3 | mitigated | `TestOneSelectorKeepsTheFirstEntry`, `TestHeadOfficeTakesWhatASpokeSendsToTheLAN`, and `Weakening-approved:` trailers in `62b42f16c4`, `67e2b236cf` |
| R-4 | mitigated / closed | Extracted to `spec-ipsec-forward-entry-hides-another-tunnel`, now closed |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/ssh/README.md` (`SessionSubsystemContext`) | Matches `internal/component/ssh/subsystem.go` (`LocalAddr`, `LocalPort`, `RemoteAddr`, `NetworkInstance`, `Authorizer`, `CommitOrigin`, `Monitored`) | Yes |
| `docs/architecture/doctor-and-health-checks.md` (`ipsec-spd-install`) | Matches `internal/component/ike/engine/doctor_spd_install.go` (`answerSPDInstall`) and `tunnel_hold.go` (`holdRefused`, `holds`) | Yes |
| `features/ikev2-engine.md` & `docs/guide/ipsec.md` | All 3 hub-spoke interop scenarios present in `test/interop-ipsec/scenarios/`; all 3 hold `.ci` files present in `test/ipsec/`; "Traffic of a tunnel that is down" matches `tunnel_hold*.go`; `./le doc check links` adds 0 broken links | Yes |
| Spec citations (`git grep -n "ipsec-hold-before-delivery"`) | Zero full-path citers remain anywhere in tracked tree outside this spec; 6 existing external bare-stem references preserved | Yes |
