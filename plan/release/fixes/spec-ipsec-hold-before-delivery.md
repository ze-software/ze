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
| Phase | 3/3, built and committed (62b42f16c4, 67e2b236cf, a0418dcd4d). The last packet tests pass. The run of `ipsec-hold-confirmed-comes-back` is open |
| Handoff | - |
| Updated | 2027-01-01 |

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
| `commit confirmed` of the same, and nobody confirms | → | The holds of an apply, and of its rollback | `test/ipsec/ipsec-hold-confirmed-comes-back.ci`, a draft in `test/draft/ipsec/` |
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
| `TestTunnelThatTheFarEndNarrowed` (`engine`, integration) | AC-2 for a tunnel that the far end narrowed, for what another tunnel brings and for a host behind Ze, under both values of `unmatched` | written, not compiled and not run |
| `TestRekeyLetsNoPacketOutInTheClear` (`engine`, integration) | AC-2 during a rekey that Ze starts, whole and narrowed. A rekey that the far end starts is not tested | written, not compiled and not run |
| `TestRoutedTunnelTakesTheTrafficOfATunnelThatIsDown` (`engine`, integration) | AC-9 for a forwarded IPv6 packet and an IPv4 packet of the hub, through a real XFRM interface, under both values of `unmatched` | written, not compiled and not run |
| `TestUnnamedTunnelThatIsUp` (`engine`, integration) | AC-13 for the packets while A is up, with B at 2000 and at 1000 | written, not compiled and not run |
| `TestPacketReachesATunnelThatRanksBeforeItsOwn` | AC-5 while A is up | with A behind B it passed, with A before B it failed (R-4). It moved to `spec-ipsec-forward-entry-hides-another-tunnel` |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-hold-before-delivery` | `test/ipsec/ipsec-hold-before-delivery.ci` | A hub starts and lists its holds. A later `discard` is refused, and the named fix is accepted | a0418dcd4d: green, and red with the code taken out |
| `ipsec-hold-needs-confirm` | `test/ipsec/ipsec-hold-needs-confirm.ci` | AC-12, without the confirmed commit and its way back | a0418dcd4d: green, and red with the code taken out |
| `ipsec-hold-confirmed-comes-back` | `test/ipsec/ipsec-hold-confirmed-comes-back.ci` | AC-12, the rest: an operator on another host gives his session to a tunnel with `commit confirmed`. It is cut, nobody confirms, and he logs in again | draft in `test/draft/ipsec/`, not run |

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

- [ ] Tests written. Open: the first run of the four packet tests that the test plan lists as not run (AC-2, AC-9, AC-13), and a red run of each with the code broken
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/ike/engine/`, `./le test unit pkg path internal/component/ike/dataplane/` and `./le go lint run scope "./internal/component/ike/..."`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove plan/release/fixes/spec-ipsec-hold-before-delivery.md`)

## Review Gate

### Run 1
| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
