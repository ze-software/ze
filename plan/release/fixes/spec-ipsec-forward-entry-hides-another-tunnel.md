# Spec: ipsec-forward-entry-hides-another-tunnel

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | On a Linux hub, two spokes with different `policy-priority` values cannot reach each other while both tunnels are up |
| RFC gaps | - |
| Depends | - |
| Phase | 2/2 |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** Ze is a hub on the Linux kernel. Its side of both tunnels is `10.0.0.0/8`. Spoke A is `10.1.0.0/16` at `policy-priority` 2000, and spoke B is `10.2.0.0/16` at 1000. Both tunnels are up. What A sends to B is dropped at the hub, so not even a ping between the two gets an answer. Nothing leaks. The drop was seen on Ze's kernel 7.4.0-ze on 1 January 2027. What is marked "read" was not run.

**The cause.** Linux looks a forwarded packet up in FWD before OUT. A packet from A to B matches two entries there:

| Entry in FWD | Its rank | What it asks for |
|--------------|----------|------------------|
| The *forward entry* of B, which has to carry the packet (`childOutboundForwardPolicy`) | 1001 | Nothing |
| The inbound entry of A, which brought it | 2000 | The SA that it came through |

The forward entry is there for a packet in the clear, from the LAN of the hub to B. Linux refuses at such an entry each packet that came out of a tunnel, and does not look at the next entry (`XfrmInTmplMismatch`).

**Goal:** what one tunnel brings for the network of another tunnel that is up goes into that other tunnel, whatever the two numbers.

**The repair.** The forward entry also lets a packet pass that came out of any tunnel of this router. Its rank stays.

**Why one late rank for every forward entry fails.** Spoke A is at 1000, and a head office at 2000 with the remote side `0.0.0.0/0` and the local side `10.0.0.0/8`. The LAN host 10.0.0.5 sends to 10.1.0.5. Today the forward entry of A, at 1001, passes it. With a late rank it meets the inbound entry of the head office first. That one asks for the SA of the head office, so the packet is dropped (read).

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
  → Constraint: OSPFv3 shares `dataplane`, and its entries stay as they are.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md`
  → Constraint: no rank and no entry may depend on which peers exist, because a commit restarts only the tunnel that it changes.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, "One selector and several entries", "The holds", "Transit traffic"
  → Constraint: Ze's kernel checks a decrypted packet against the selectors of its own SA before it looks at any policy. Ze installs no Child SA on a kernel without that check (`checkXFRMStateScopeCapabilities`).
  → Decision: on VPP a decrypted packet is marked, and passes the inbound lookup on that mark alone (2026-11-20). The forward entry gets the same meaning on Linux, after Linux has checked the packet against the selectors of its SA.
- [ ] RFC 4301 Sections 4.4.1 and 5.2
  → Constraint: a decrypted packet is matched with the selectors of its own SA (5.2), and the SPD is searched in order (4.4.1).

## Current Behavior

**Source files read:** (at b1776cb55b)
- [ ] `internal/component/ike/engine/child.go` - `childOutboundForwardPolicy` builds the forward entry, one rank behind its tunnel. `appendChildOutboundForwardPolicy` builds none when both sides of the pair are equal
- [ ] `internal/component/ike/dataplane/xfrm_linux.go` - `xfrmPolicyFromParams` gives a `bypass` no template. `policyInfoFromKernel` reads each policy with a template as one that protects
- [ ] `internal/component/ike/dataplane/policy_final.go` - `placeOf` tells the forward entry by its action, role and direction

**Behavior to preserve:** the rows of "Each packet" whose two last columns are equal.

**Behavior to change:** the rows whose two last columns differ.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The forward entry | `internal/component/ike/engine/child.go`, `childOutboundForwardPolicy` | Passes what the LAN sends to a spoke | Extends: it also passes what another tunnel brought |
| The selector check of the SA | `deploy/kernel/runtime/patches/0003-xfrm-state-scope.patch`, `xfrm_state_scope_match` | Drops a decrypted packet that its own SA does not name (`XfrmInStateMismatch`) | Extends: the new pass rests on it. The kernel does not change |
| A kernel flag that follows from the role of an entry | `internal/component/ike/dataplane/policy_role.go`, `catchAllYieldsToICMPErrorCheck` | The XFRM backend sets it | Extends: the template follows from role, direction and action in the same way, so `SPParams` gets no new field |
| The mark on a decrypted packet in VPP | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, Decisions | The inbound lookup passes it | Does not apply: VPP has no forward entry, and not this defect (read) |
| The ICMP error that goes past a gate (K1 bit 7) | The same patch, `__xfrm_policy_check` | Acts on an entry with no template and with the flag `XFRM_POLICY_ICMP` | Does not apply: the forward entry never has that flag |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | FWD only admits. OUT then finds the tunnel, or the hold drops the packet |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Nothing runs outside the daemon |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "On Linux v7.4 an XFRM policy in FWD whose one template is optional, in tunnel mode, for ESP, with no reqid, no SPI and no source address accepts a packet that came in the clear, and a packet that came out of one tunnel-mode ESP SA, whichever SA that is. The kernel does not compare the destination of such a template. Ze's patches leave this comparison as it is." | agrees | This is the template of the repair |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "Linux v7.4 refuses an optional tunnel-mode template in OUT, and takes it in IN and FWD." | agrees | The forward entry is in FWD |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike` | "In the FWD check of Linux v7.4, the interface index of a policy selector is compared with the interface that the packet will leave on. Nothing compares the one that it came in on. So the index cannot tell a packet out of an SA from one of the LAN that leaves on the same interface." | agrees | So the entry names no interface |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-5.2-2] [MUST] Then match the packet against the inbound selectors identified by the SAD entry to verify that the received packet is appropriate for the SA via which it was received. (§5.2)" | agrees | Ze's kernel does this before any policy. A packet that its SA does not name is dropped there |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-4.4.1-10] [MUST] If the SPD is not decorrelated, caching is not allowed and an ordered search of SPD MUST be performed to verify that inbound traffic arriving on an SA is consistent with the access control policy expressed in the SPD. (§4.4.1)" | departs | The forward entry of B says nothing about what A may send, and it can answer before the inbound entry that does (row 12). See "Documents departed from" |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike` | "[RFC4301-4.4.1-4] [MUST] Thus, a user or administrator MUST be able to order the entries to express a desired access control policy. (§4.4.1)" | agrees | No rank changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | As the first row |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | A refused entry is reported as any refused entry of a Child SA |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | Not touched |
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
| `docs/architecture/core-design.md` | Design decisions | derived | "rows above stand with the earlier-configuration start path" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | The scenario needs what it needs today |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "Publish development documentation under" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "Use the feature catalogue for discovery" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "Validate rendered examples using the checkout's daemon" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "For Codex CLI, use the in-process adapter" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "`le` and `ze` are separate programs" | agrees | The probe talks to a running Ze and links none of it |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "`le` hands the building of an appliance image to `ze-host`" | agrees | Not touched |
| `docs/architecture/le-tooling.md` | Design decisions | derived | "When a child spec closes, a page corrected in a commit of its own umbrella" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | Not touched |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | The repair takes no session |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | One flat policy for each pair, as today, and no mark |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "may stand alone in any address list and means nobody" | agrees | Not touched |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Ze guesses nothing: the packet takes the tunnel that names it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "clears a shared draft that Ze cannot read" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "confirms a discard that Ze stopped" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "exchanges heartbeats over the SSH connection" | agrees | Not touched |

## Data Flow

### Entry Point
- A packet that the hub forwards, out of a tunnel or in the clear.

### Transformation Path
1. A Child SA comes up. The engine builds the same entries with the same ranks as today.
2. The XFRM backend writes one of them in another way. An entry of a Child SA that is a `bypass` in FWD gets one template: optional, in tunnel mode, for ESP, with no reqid and no address. A rekey, and an entry that waited in the ledger, go through the same function.
3. For a packet out of a tunnel, the kernel checks the selectors of its SA, then the first FWD entry that names it, then OUT.

### Each packet
The hub of the Task, and a head office H at 3000 from `10.0.0.0/8` to `0.0.0.0/0`. All are up. "Today" is read, apart from rows 1 and 2, whose two cases a test ran.

| # | The packet | First FWD entry that names it | Today | After |
|---|------------|-------------------------------|-------|-------|
| 1 | B brings it for A | Inbound entry of B, 1000 | Into A | Into A |
| 2 | A brings it for B | Forward entry of B, 1001 | Dropped | Into B |
| 3 | The LAN sends it to a spoke | Forward entry of the spoke | Into the spoke | Into the spoke |
| 4 | A spoke brings it for the LAN | Inbound entry of the spoke | Into H, or to the LAN with a `bypass` before H or with no H | The same |
| 5 | H brings it for a spoke, from `10.9.0.5` | Forward entry of the spoke | Dropped | Into the spoke |
| 6 | H brings it for a spoke, from outside `10.0.0.0/8` | Inbound entry of H | The selectors of the spoke do not name it, so it follows the routes | The same |
| 7 | Forged in the clear on the WAN, from A's network to the LAN | Inbound entry of A | Dropped | Dropped |
| 8 | Forged in the clear on the WAN, from A's network to B | Forward entry of B | Encrypted into B, as if the LAN sent it | The same. `rpf-check strict` does not drop it when the route to A's network goes out of the WAN. With equal numbers the inbound entry of A is first and drops it |
| 9 | B brings it with a source in A's network | None: the SA of B does not name it | Dropped | Dropped |
| 10 | Transit in the clear that a `bypass` of the operator names | The entry of the operator, or its gate | Passes | Passes |
| 11 | B brings an ICMP error for A from a router at `10.9.9.9`, which the SA of B does not name. The packet that it quotes fits that SA, and `icmp-error-check` is on | Forward entry of A, 2001 | Dropped | Into A. When the quoted packet does not fit, or the check is off, it is dropped as today (`XfrmInStateMismatch`) |
| 12 | A head office with the remote side `10.0.0.0/8` and the local side `0.0.0.0/0`, at 3000, brings a packet for B with a source in A's network | Forward entry of B, 1001 | Dropped | Into B. With equal numbers for A and B the inbound entry of A is first and drops it, as today |

### A `discard` behind the tunnel that carries the packets
Peer X brings packets that peer Y carries on. A `discard` has an order that is not before both, and one packet can match all three. It stands between the two tunnels, or behind both.

| Half of the entry | It stops what X brings for Y when its order is |
|---|---|
| `out` (tried in OUT) | before Y |
| `in` (tried in FWD) | before X **and** before Y |

FWD holds the inbound entry of X and the forward entry of Y, and each of them lets the packet pass.

**Between the two:** the order is before one of the two, and the entry still stops nothing. There are two cases, and the reason line names the tunnel that is first:

| The order is | It stops nothing in | The reason line, with the first tunnel at 1000 |
|---|---|---|
| before X and behind Y. Today the defect drops that packet, and after the repair nothing does. An entry with no `order` has 1000, so Y at 900 and X at the default 2000 are enough | either half | The policy-priority of spoke-b is 1000, so its tunnel takes these packets before the discard is tried |
| before Y and behind X | an `in` half. An `out` half works there | The policy-priority of spoke-a is 1000, so its tunnel lets these packets in before the discard is tried, and a discard with direction in is not tried again on their way out |

**Behind both:** the order is before neither X nor Y, for example 4000 with the two at 1000 and 2000, or both at the default 2000. While both tunnels are up the entry stops nothing of what X brings for Y: in FWD an entry of X or Y comes first, and in OUT the tunnel of Y. While the tunnel of Y is down an `out` half drops those packets. Without the entry the hold of Y drops them, unless a `bypass` of the operator names them. So the entry does nothing while both tunnels are up, and little otherwise. Today the commit is silent about an `out` half, because a hold covers the entry. It is silent about an `in` entry, because today's check does not look at it.

| Where | What Ze does |
|-------|--------------|
| Between the two. A commit, a reload, `ze config validate`: the entry names nothing but what X brings and Y carries, and both peers name their networks | Refuses it. The entry has no other purpose, and it cannot work. The message names the entry, X and Y, and the command that gives the entry an order before both |
| Between the two, the same doors: the entry is wider, or X or Y has a selector that names no network | One warning of severity `info`, the second message below, and the command for an order before all tunnels that the entry meets. The entry can also do other work, which the operator can want as it is |
| Behind both, the same doors: the entry names nothing but what X brings and Y carries, and both peers name their networks | One warning of severity `info`, the first message below, and the command for an order before both tunnels. No refusal: the entry does no harm |
| Behind both: the entry is wider, or X or Y has a selector that names no network | Nothing new. A wider entry behind every tunnel says what to do with the packets that no tunnel takes. A selector that names no network has no hold, so the entry does work while its tunnel is down. `deliveredDiscardRefusals` and its warning stay, with the order of the last paragraph but one of this section |
| An earlier `discard` already stops every packet that the entry names | Nothing, in both places |
| A start | Starts, and logs the refusal as an error with the code `config-plugin-verify`. `ze doctor` reports it under the same code. A warning belongs to the commit alone, as today |
| VPP | Nothing. It has no forward entry |

The refusal is one more of `spdOrderRefusals`, which the commit, the start and the doctor already ask. The selectors are the configured ones. "Nothing but" counts the prefixes, the protocol and the ports, and a peer that names a network as its two halves names it whole. The two warnings are two more of `tunnelWarnings`. A commit gives one entry one warning, also when the entry drops what an unnamed tunnel brings (`ipsec-discard-drops-delivered`): that warning comes first and names the same order.

**With more than two tunnels** "before" and "behind" are about all tunnels that matter to the entry. An entry that names nothing but what X brings and Y carries is between tunnels when one that names all of these packets is before it and one is behind it. A wider one is between tunnels when one that it meets is before it and one is behind it. The order that Ze proposes is before every tunnel that the entry meets. No other entry has it, and no other message of the same commit names it, as long as such an order is free.

**A useful entry that is refused.** A `discard` with `direction out` at 1500, with Y at 1000 and X at 2000, stops something when the tunnel of Y is down and a later `bypass` of the operator names the packet. The commit refuses it all the same, because it does not keep X and Y apart. An order behind both tunnels and before that `bypass`, such as 2500 with the `bypass` at 3000, keeps that effect, and the commit accepts it with the first message below. When the `bypass` itself stands before the later tunnel, no such order exists, and the `bypass` needs a higher order first. The refusal does not say so, because it is true of an `out` half alone and its last line is one command. The guide says it.

**The cost.** Ze compares an entry with each tunnel and never with each pair of tunnels: for one half of an entry, the first rank that takes a packet of it decides. So 1000 entries beside 1000 peers are some million comparisons, and not 10^9.

The example of a wider entry is `no-redirect` of the guide: `direction in`, ICMP type 5, from anywhere to anywhere, with no `order`, so 1000. With `spoke-b` at 900 and `spoke-a` at 2000, a redirect that `spoke-b` brings passes, for `spoke-a`, for the LAN and for the router. So does one that goes into the tunnel of `spoke-b`. A commit that refused this entry would take a useful one away, so it warns:

```text
vpn ipsec policy no-redirect (discard, order 1000) does not stop the packets that it names when the tunnel of site-to-site peer spoke-b brings them or takes them. The policy-priority of spoke-b is 900, so its tunnel comes before the discard.
```

With more such tunnels it adds how many: "The same is true of 2 more." For an entry with `direction out` it says "takes them" alone. With the named order, 899, the entry is tried before the tunnel of each policy-based peer that it meets, and stops what it names there, unless an entry of the operator with a lower order passes it. The warning says that too. A peer with `vti bind` is not covered. An operator who wants less writes an entry of his own for the two branches, and the guide has one example. The warning then stays, because the other redirects still pass.

The message about an entry behind both is the same for `in`, `out` and `both`. "nor the other way round" is there only when the entry meets both directions:

```text
vpn ipsec policy spokes-apart (discard, order 4000) does not stop what the tunnel of site-to-site peer spoke-a brings for site-to-site peer spoke-b, nor the other way round. The policy-priority of spoke-b is 1000 and that of spoke-a is 2000, so their tunnels take these packets before the discard is tried. The discard drops a packet at most while the tunnel that it has to go into is down.
```

It does not say that the entry can go. With a `bypass` ordered behind the `discard`, and the tunnel of B down, an operator who deletes the entry opens a leak. The way out is one command, an order before both tunnels. It is before X too, because an `in` half is tried in FWD, where the inbound entry of X takes the packets that X brings. When X or Y has rank 1, each of the two that stands at 1 or 2 makes room.

**The message that is wrong today.** A `discard` behind a peer is refused with two ways out. The second is an order just before the peer that brings the packets (`deliveredDiscard.fix`), for example 1999 for X at 2000. With Y at 1000 that order is between the two, so it would not stop what X brings for Y. The order that Ze proposes is before every tunnel that the entry meets, as in the other messages, and one function answers it for all of them. When no such order is free, each of these tunnels that stands at 1 or 2 makes room.

**Configurations in the repository with the shape: none.** Searched on 2027-01-01: every file with `action discard` under `test`, `docs`, `website`, `internal`, `features`, `cmd` and `deploy`, for two peers with different `policy-priority` around the order. `ipsec-hold-before-delivery.ci` and `spd-discard-entry` hold both words, and each has its `discard` beside one peer. The hub of the unit tests (`holdHub`) has both peers at 2000. The same files were searched on 2027-01-02 for an entry behind two peers that names only their networks. The one hit is a unit test, the row "a discard that a hold covers" of `TestWhatACommitSaysAboutHolds`. So nothing is migrated.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine to the commit, the start and the doctor | `spdOrderRefusals`, `tunnelWarnings` | Yes: the two `ipsec-discard-between-tunnels` tests |
| Dataplane package to the kernel | One `XFRMA_TMPL` in the message that writes the forward entry. `SPParams` does not change | Yes: the packet tests, and the lab against strongSwan |
| Kernel to `show vpn ipsec dataplane policy` | `policyInfoFromKernel`: a policy that lets pass and has no required template is a `bypass`, and shows no mode, endpoint or reqid of an optional one | Yes: `test/ipsec/ipsec-forward-entry-readback.ci` |

### Changed-Wire Census
No message, key or value of Ze changes: the row of the forward entry reads `bypass`, as today. The message to Linux gets an attribute that Linux defines, and the netlink library already writes and reads it.

**Search evidence:** searched `Tmpls`, `isTemplateFree` and `tmpl` in `internal/component/ike`, `internal/le`, `test/ipsec` and `vendor/github.com/vishvananda/netlink` at b1776cb55b. Positive control: `policyInfoFromKernel` and `xfrmPolicyFromParams` are found. The two readers of `ip xfrm policy` text in `internal/le/interoplab/ipsec` look for a template with the outer addresses of a tunnel, which this one does not have.

### Integration Points
- `xfrmPolicyFromParams`, `policyInfoFromKernel` - the template, and how it is read back.
- `findKernelRules` in `internal/component/ike/dataplane/kernel_rules_linux.go`, which `spec-ipsec-rules-outlive-a-planned-restart` builds. It sorts a policy with no template under "passes", and every other under "tunnels". What passes has to go out first, before the SAs. So the forward entry belongs under "passes": an optional template counts as none. That function and `policyInfoFromKernel` ask one shared question, whether a policy has a required template. Whichever of the two specs lands second makes the change.
- `spdOrderRefusals`, `deliveredDiscard.fix`, `tunnelWarnings` - the `discard` between two tunnels, and the one behind both.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Linux takes the template and decides as read | The Facts of 2027-01-01 | The probes below | validated: on 2027-01-02, on Ze's kernel 7.4, each row of the probes gave the expected answer, in IPv4 and in IPv6 inside IPv4 |
| A-2 | Each Child SA has the selector check of its SA | `installChildDataplane` gives each state its scope, and the install refuses a kernel without it | Probe 4, and AC-5 | validated by probe 4 on 2027-01-02: `XfrmInStateMismatch` rose by 1, with the template and without it. AC-5 repeats it with the entry as Ze installs it |
| A-3 | VPP does not have the defect | Patch `0106` marks a decrypted packet, and the inbound lookup passes it. The outbound one then finds the tunnel | Nothing here depends on it | confirmed by reading. Run on a real VPP: a decrypted packet passes the inbound lookup (`TestVPPRealCleartextProbe`). Not run: two tunnels with different numbers |
| R-1 | An SA with no selectors, which another IKE program installed on this router, can bring any packet that a forward entry names | Two IKE programs on one router | The OUT lookup still sends the packet into a tunnel or drops it | accepted |
| R-2 | A `discard` with an order behind the tunnel that carries the packets does not stop what another tunnel brings for it. When the two ranks differ, today the defect drops it in one direction. The second case is an `in` half behind the tunnel that brings the packets, also with an order before the one that carries them: it stops nothing either. That case is older than this repair | Spokes that an operator wanted apart reach each other | Between the two tunnels the commit refuses an entry with no other purpose, and a start reports it. For a wider one the commit warns, and for one behind both with no other purpose too ("A `discard` behind the tunnel that carries the packets", AC-8 to AC-10, AC-14, AC-15) | mitigated |
| R-4 | The removal of old rules takes the forward entry for a tunnel entry, so it goes out after the SAs | The removal of `spec-ipsec-rules-outlive-a-planned-restart` with a tunnel up | AC-13 | mitigated |
| R-3 | The listing calls the forward entry `protect` | `show vpn ipsec dataplane policy`, and the tests that count policies | AC-6 | mitigated |

### Probes before any code

Run as root on Ze's kernel 7.4, in the lab of `newHoldLab`, with the other tunnel at 1000. The one change is the forward entry of the other tunnel, written again with `ip xfrm policy update` and a template `proto esp mode tunnel level use`. When one answer is different, the design goes back to research.

| # | Probe | Expected |
|---|-------|----------|
| 1 | The tunnel at 2000 brings a packet for the other one | The other outbound SA counts 1, and `XfrmInTmplMismatch` rests. With the entry as today it is 0 and 1 |
| 2 | A LAN host sends in the clear to the network of the other tunnel | The other outbound SA counts 1 |
| 3 | A clear packet with a source in the network of the tunnel at 2000, to a destination that the forward entry does not name | `XfrmInTmplMismatch` rises by 1 |
| 4 | The tunnel at 2000 brings a packet that its own selectors do not name and the forward entry does | `XfrmInStateMismatch` rises by 1 |
| 5 | Probes 1 and 2 with IPv6 inside an IPv4 tunnel. Then list and delete the entry | As 1 and 2. The list shows `level use`, and a delete by selector succeeds |

**Result, 2027-01-02, Ze's kernel 7.4:** as expected. `TestForwardEntryWithAnOptionalTemplatePassesWhatAnotherTunnelBrought` has the four IPv4 rows, and `TestForwardEntryWithAnOptionalTemplatePassesIPv6InsideAnIPv4Tunnel` the two IPv6 rows. Both were green. In both the entry was listed with its optional template, and a delete by selector took it out. The first half of each test is a control, in which the test writes the entry without a template itself.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Two spokes of a configured hub | → | The template of the forward entry, against strongSwan | `hub-spoke-ranked-no-cleartext-leak` |
| `show vpn ipsec dataplane policy` | → | How the forward entry is read back | `test/ipsec/ipsec-forward-entry-readback.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | B at 1000, A at 2000, both up. A host of each sends to the other. IPv4, and IPv6 inside IPv4 | Each packet goes through the tunnel of the other spoke (rows 1 and 2) | None in the clear: a tunnel names both networks |
| AC-2 | AC-5 of `spec-ipsec-hold-before-delivery` with B at 3000 and A up, and its AC-3 in both directions | The packet goes through the other tunnel | None, as AC-1 |
| AC-3 | H up, behind the spokes. The LAN sends to a spoke, and H brings a packet from `10.9.0.5` for a spoke | Both go through the tunnel of the spoke (rows 3 and 5) | None, as AC-1 |
| AC-4 | A clear packet on the WAN, from a spoke's network to the LAN (row 7) | Dropped, `XfrmInTmplMismatch` | Row 8 is as today: nothing tells it from a packet of the LAN |
| AC-5 | B brings a packet with a source in A's network, for a network that a forward entry names (row 9) | Dropped, `XfrmInStateMismatch` | An ICMP error whose quoted packet fits the SA, with `icmp-error-check` on (AC-11). RFC 4301 Section 6.2 has the quoted packet decide then |
| AC-6 | `show vpn ipsec dataplane policy` with a tunnel up | The forward entry reads `bypass`, role `child-sa`, with its rank and no endpoint. The tunnel entries read as today | None |
| AC-7 | A `discard` with an order before both tunnels, from B's network to A's | The packet is dropped with both tunnels up | The same packet with no such entry passes into A |
| AC-8 | A commit, and `ze config validate`, with B at 1000, A at 2000, and a `discard` at 1500 for what goes from A's network to B's: with `direction in`, with `out`, and with `both` written from either side. The same with B at 900 and no `order` written | Refused. The message names the entry, both peers and `order 999` (899 for B at 900). With that order it is accepted, and AC-7 holds. Also refused: `direction in` at 1500 for what A brings for B, with A at 1000 and B at 2000. The message gives `order 999`. The same entry with `direction out` is accepted, because it is tried before the tunnel of B. For an entry that is to stop these packets only while the tunnel of B is down, the guide names an order behind both tunnels and before the `bypass` that would pass them, such as 2500 with the `bypass` at 3000 | Accepted: the entry before both, one for a network that A does not bring or B does not carry, both peers at one number, and VPP. A wider entry, and a peer with a selector that names no network, give a warning (AC-14) |
| AC-9 | A start with the configuration of AC-8, and `ze doctor` on it | Ze starts, logs the refusal as an error with `config-plugin-verify`, and the doctor reports it under that code | The packet passes into B until the order is changed: a start refuses nothing |
| AC-10 | A `discard` with `direction both` at 4000 from `10.0.0.0/8` to `10.0.0.0/8`, with B at 1000 and A at 2000 | The message for each of the two peers proposes `order 999`. With both at 2000 it proposes 1999, as today. With B at 1 and A at 2 it gives both the `policy-priority` 3 and the entry `order 2`, and the commit accepts that | None |
| AC-11 | Row 11, then the same error with a quoted packet that does not fit, then with `icmp-error-check false` | The first goes through the tunnel of A. The two others are dropped, `XfrmInStateMismatch` | None in the clear |
| AC-12 | Row 12, with A at 2000 and B at 1000, and then with both at 2000 | Into B, and then dropped, `XfrmInTmplMismatch` | The first: see "Documents departed from" |
| AC-13 | The removal of old rules with a tunnel up | The forward entry goes out with what passes, before the SAs and the tunnel entries | None |
| AC-14 | A commit with the `no-redirect` entry of the guide, B at 900 and A at 2000. The same with a third branch at 900. Then the order that the warning names, and instead of it the own entry of the guide for what A sends to B | The commit goes in with one `info` warning for it. It names the entry and B with its `policy-priority`, says that the packets pass when the tunnel of B brings them or takes them, and with the third branch "The same is true of 1 more." It gives `order 899`, and says that the entry is then tried before the tunnel of each policy-based peer that it meets, and stops what it names there, unless an entry of the operator with a lower order passes it. With that order the warning is gone, and a redirect that A brings for B or B for A is dropped. With the own entry the commit goes in, a redirect from A to B is dropped, and the warning stays. A second entry of the same commit gets another order | Until then the redirects that the tunnel of B brings or takes pass. What else the entry drops today stays dropped. Silent: a wider entry behind every tunnel that it meets |
| AC-15 | A commit, and `ze config validate`, with a `discard` at 4000 for what goes from A's network to B's, and B at 1000 and A at 2000: with `direction in`, with `out`, and with `both`. The same with both peers at 2000, and with A at 1000 and B at 2000 | Accepted, with one `info` warning for the entry. It names the entry, A and B with their `policy-priority`, and with `direction both` it says that the entry does not stop the other direction either. It says that the entry drops a packet at most while the tunnel that the packet has to go into is down, and gives `order 999` (1999 for both at 2000). It does not say that the entry can go. With that order the warning is gone, and AC-7 holds | The packet passes into the other tunnel until the order is changed. Silent: an entry wider on either side, a peer with a selector that names no network, an earlier `discard` that stops the packets, and VPP |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestForwardEntryAcceptsATunnelOrNone` (`dataplane`) | The kernel policy of the forward entry, and that a gate, a delivery entry and a hold get no template | |
| `TestPacketReachesATunnelThatRanksBeforeItsOwn` (`engine`, integration) | AC-1, AC-2. The lab of `newHoldLab` from packet number 0x7ec0, and a `hubSpoke` from `10.1.0.0/16` to `10.2.0.0/16` at 3000 and then at 1000, judged by `want` with `holdWayOtherTunnel` | on 2027-01-01 the row at 3000 passed, and the row at 1000 was red: `XfrmInTmplMismatch` +1, 0 packets in the other tunnel |
| `TestSpokeIsReachedBesideAHeadOffice` (`engine`, integration) | AC-3. Its LAN row passes today too: it guards against one late rank | |
| `TestForwardEntryLetsNoForgedPacketIn` (`engine`, integration) | AC-4, AC-5 and AC-7, each beside a packet that passes | |
| `TestForwardEntryPassesAnICMPErrorThatFits` (`engine`, integration) | AC-11. `icmpForwardPacket` makes the error from 10.9.9.9 and takes the quoted destination, and `icmpForwardChild` takes the check. The other tunnel has the local side `10.0.0.0/8` | |
| `TestHeadOfficeSendsWithTheSourceOfASpoke` (`engine`, integration) | AC-12: what the departure lets in, and the numbers that stop it | |
| `TestDiscardBetweenTwoTunnels` (`engine`) | AC-8 with each row that is accepted, AC-10, the log line of AC-9, and the commit of AC-14: an entry equal to the two networks is refused, and one a single bit wider on either side warns | |
| `TestDiscardBehindTheTunnelThatBrings` (`engine`) | AC-8 with `direction in`, A at 1000 and B at 2000: refused, and accepted with `order 999`. With `direction out`: accepted. A wider `in` entry warns | |
| `TestWideDiscardNamesTheFirstTunnel`, `TestWideDiscardInBothDirections` (`engine`) | AC-14 with three branches: the whole warning for `in` and `out`, the ranks 1 and 2, an order that another entry has, and the own entry of the guide. Each named command is set and committed | |
| `TestDiscardBetweenBranchesWithTwoTunnels`, `TestDiscardForANetworkNamedAsTwoHalves` (`engine`) | AC-8 and AC-15 with two tunnels to one branch, and with a peer that names its network as two halves | |
| `TestOneWarningForOneDiscard`, `TestDiscardsOfALargeHubAreJudgedInTime` (`engine`) | One warning for one entry, and the cost of these judgements with 1000 peers and 1000 entries | |
| `TestTwoDiscardsAreToldTwoOrders`, `TestSelectorsMeetAsTheDataplaneSays` (`engine`) | Two entries of one commit get two orders, and the commit judges an overlap as the dataplane does | |
| `TestLateDiscardIsSentBeforeEachTunnel` (`engine`) | AC-10, with the commit of each named command | |
| `TestDiscardBehindBothTunnels`, `TestDiscardBehindBothTunnelsThatIsSilent` (`engine`) | AC-15: each warned row, as it is and with the order that the warning names, and each silent row. With `both`, and in each other row, the message names both priorities, and does not say that Ze drops the packets without the entry | |
| `TestWhatACommitSaysAboutHolds` (`engine`) | AC-15. Its row "a discard that a hold covers" has an entry between the networks of two spokes at 4000, and expects silence today. It now expects the warning, after the test judge approved that | |
| `TestOldForwardEntryGoesWithWhatPasses` (`dataplane`) | AC-13 | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-forward-entry-readback` | `test/ipsec/ipsec-forward-entry-readback.ci` | AC-6: an operator lists the policies of a tunnel that is up. Two daemons, as in `ipsec-peer-reload-leaves-tunnel-alone` | |
| `ipsec-discard-between-tunnels` | `test/parse/ipsec-discard-between-tunnels.ci` | AC-8: `ze config validate` refuses the entry, and accepts it with the order that the message names | |
| `ipsec-discard-between-tunnels-at-start` | `test/ipsec/ipsec-discard-between-tunnels-at-start.ci` | AC-9: the start goes on, and the log and the doctor say it | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `hub-spoke-ranked-no-cleartext-leak` | `test/interop-ipsec/scenarios/` | strongSwan | AC-1. Its checker gets one more probe while both are up: a host of spoke A sends to spoke B, and Ze's SA toward B has to advance. Red before the repair in this scenario alone: the two others with this checker pass it | |

## Subsystems changed
- `internal/component/ike/dataplane` - the template of the forward entry, and how it is read back
- `internal/component/ike/engine` - the comments that say the forward entry has no template, the refusal of a `discard` between two tunnels, the two warnings, the order that the existing message proposes, and the packet tests
- `internal/le/interoplab/ipsec` - one more probe

### Integration Checklist
- [ ] YANG, CLI, completion, environment variable, metrics: N-A. Nothing is added
- [ ] Doctor: no new code. The `discard` between two tunnels is reported under `config-plugin-verify`. An entry that the kernel refuses is a Child SA install failure, as today

### Documentation Update Checklist
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`: "Known defect" goes. The Decisions on the forward entry get its template. "Transit traffic" says that a template needs an exact tunnel destination, and Linux v7.4 compares the source address alone. The gates still get none
- [ ] The same page, "What a commit says": a row for the `discard` between two tunnels, one for the `discard` behind both and one for a wider one, and how Ze judges them without pairs of tunnels. The row that says a `discard` that a hold covers whole is accepted gets the warning
- [ ] `standards/rfc/short/rfc4301.md`, RFC4301-4.4.1-10: the departure of row 12
- [ ] `docs/architecture/testing/interop.md`: the new probe
- [ ] `plan/release/fixes/spec-ipsec-hold-before-delivery.md`: R-4 and its Known Limitation

### Public Pages
| Surface | Page, or `none: <search run>` | What the fix makes wrong or missing |
|---------|-------------------------------|-------------------------------------|
| Feature declaration (`features/`) | none: searched `features/ikev2-engine.md` for hub and spoke | Nothing |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md`, "SPD ordering" | An entry that keeps spokes apart needs an order before every tunnel, with the entry of "Before and after" and the refusal. The same in the paragraph on a `discard` after a peer, whose last sentence, on a `discard` for traffic that Ze drops anyway, gets the warning of AC-15. That an order behind both is for an entry that works only while the tunnel is down. Beside `no-redirect`: with an order behind a peer, an `in` entry does not stop what that peer's tunnel brings, also not for the LAN, with one example of an own entry for two branches. And the departure of row 12 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: searched the site-to-site page for hub and spoke | Nothing |
| Comparison (`docs/comparison.md`, `website/compare/`) | none: searched `docs/comparison.md` for IPsec and XFRM | Nothing |
| Wiki, updated by the wiki sync (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/ipsec.md` | It follows the guide |

## Design presentation

### What changes
- Two spokes of a Linux hub reach each other, whatever their `policy-priority` values. No setting changes.
- A commit refuses a `discard` whose order is between two tunnels, when it names only what one brings for the other: with that order it stops none of it. When the entry is wider, the commit goes in with a warning. It says which tunnel comes before the entry, and names the order before all of them.
- A commit also warns about a `discard` whose order is behind both tunnels, when it names only what one (X) brings for the other (Y). While the tunnel of Y is down an `out` half drops those packets. Without the entry the hold of Y drops them, unless a `bypass` of the operator names them. So the entry does nothing while both tunnels are up, and little otherwise.
- The order that Ze proposes for a `discard` behind a tunnel is now before each tunnel that matters.

```text
packet 10.1.0.5 -> 10.2.0.5, out of the tunnel of A
  the SA of A names it?            yes     as today
  FWD 1001  forward entry of B     passes  was: dropped here
  OUT 1000  tunnel of B            encrypted to B
```

### Before and after

A host of spoke A pings a host of spoke B, `ping 10.2.0.5` from 10.1.0.5. The hub is that of the Task.
- **Before:** no answer. `XfrmInTmplMismatch` rises at the hub.
- **After:** it answers. ESP comes from A and goes to B, and back.

An operator who wants the spokes apart writes it, with an order before both tunnels:

```text
policy spokes-apart {
    action discard;
    direction both;
    local  { prefix 10.1.0.0/16; }
    remote { prefix 10.2.0.0/16; }
    order 900;
}
```

The same entry with `order 1500`, between B at 1000 and A at 2000:
- **Before:** the commit goes in. What A sends to B is dropped, by the defect and not by the entry.
- **After:** the commit is refused:

```text
vpn ipsec policy spokes-apart (discard, order 1500) does not stop what the tunnel of site-to-site peer spoke-a brings for site-to-site peer spoke-b, nor the other way round
The policy-priority of spoke-b is 1000, so its tunnel takes these packets before the discard is tried
set vpn ipsec policy spokes-apart order 999
```

### Alternatives set aside
- **One late rank.** It drops what the LAN sends to a spoke beside a head office.
- **A rank for the overlap of two tunnels alone.** It needs entries for each pair of peers, and a commit that adds a peer would write into running tunnels.
- **The interface index of the selector.** In FWD Linux compares it with the interface that the packet leaves on. That is the WAN for a packet of the LAN and for one out of a tunnel.
- **A mark that the inbound SA puts on its packets.** Linux can do it without a patch. But a `policy route` writes the whole mark before the lookup, and the drop is back.
- **A kernel patch that makes a decrypted packet skip the forward entry.** It would keep a `discard` between two tunnels in force, and it would drop row 12. But it misses the goal: with a head office between B and A, what A brings for B meets the inbound entry of the head office, and is dropped as today. It also adds a change that Ze has to carry in each Linux version, for a choice that Linux has already.
- **No tunnel entry asks for its own SA.** It would also help a spoke that ranks behind a head office. But a head office could then send with the source of any spoke, to the LAN and to the hub itself too, and no number would stop it. Row 12 is the same effect for one destination, and there the numbers stop it.

### Documents departed from
`standards/rfc/short/rfc4301.md`, RFC4301-4.4.1-10: the ordered search has to verify that what arrives on an SA fits the policy. Row 12: a head office with the remote side `10.0.0.0/8` sends to B with a source in A's network. In the order of the operator, A's entry names that source before the entry of the head office does. The same holds in the other direction, and there it is the goal: with a head office between B and A, what A brings for B goes into B, although the inbound entry of the head office names it before the one of A.
- **Before:** the packet is dropped, and so is what A itself sends to B.
- **After:** the packet goes into B, when B ranks before A. When A and B have one number, the default, it is dropped as before.

Why this is acceptable:
- The head office has proved who it is, and the operator gave it a remote side that holds A's network. So its SA names the packet, which is what RFC 4301 Section 5.2 step 4 asks for. Ze still drops a source that no SA of the sender names (row 9).
- Row 8 has the same effect today, for a sender on the WAN with no key at all. It differs in reach: that sender has to get a packet with an inner address to the hub, and a head office can be anywhere.
- Linux cannot tell the two apart here without the kernel patch above, and that one misses the goal.

VPP is no argument for this. There each decrypted packet passes the inbound lookup on its mark, and nobody has shown that VPP compares it with the selectors of its SA (read on 2 January 2027, not run; a spec of its own follows). Thomas's answer "B" of 2026-11-20 was about clear packets that arrive on VPP. He was not asked about Linux or about row 12.

An operator who does not trust the head office that far gives the spokes one number, or gives the head office a remote side without their networks.

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Probe.** The five probes, with the red test as the lab.
   - Verify: each answer is the expected one
2. **Phase: Repair.** The packet tests first, then the template, the reading back, the refusal and the corrected message, the comments and the pages. They reach `main` together: the template alone would take a `discard` between two tunnels out of force with nobody told.
   - Verify: the row at 1000 of `TestPacketReachesATunnelThatRanksBeforeItsOwn`, the packet of H in `TestSpokeIsReachedBesideAHeadOffice` and the lab scenario are red before and green after. `TestChildOutboundForwardPolicyAdmitsProtectedHostTransit` stays green, unchanged

## Known Limitations
- A tunnel that ranks behind a head office whose two sides contain its packets: the inbound entry of the head office drops what it brings, as today. The commit warns and names the `policy-priority` (`coveredLocalWarnings`).
- A tunnel with one prefix on both sides has no forward entry, as today.
- Row 12: a head office can send to one spoke with the source of another, when its remote side holds both and the first ranks before the second.
- Row 8: a clear packet on the WAN with the source of one spoke goes into the tunnel of another that ranks before it, as today. `spec-ipsec-forged-clear-packet-enters-a-tunnel` owns it.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Section 5.2 | `unmatched discard`: a decrypted packet is matched with the selectors of its own SA | none | `TestPacketReachesATunnelThatRanksBeforeItsOwn`, `TestForwardEntryLetsNoForgedPacketIn` | none |
| RFC 4301 Section 4.4.1 | The operator orders the entries. With different numbers Ze departs for row 12 | A `discard` before the tunnels | `TestHeadOfficeSendsWithTheSourceOfASpoke` with equal numbers, `TestDiscardBetweenTwoTunnels` | `TestForwardEntryLetsNoForgedPacketIn` |
| RFC 4301 Section 6.2 | `icmp-error-check` on: the quoted packet decides about an error that the SA does not name | `icmp-error-check false` drops it | `TestForwardEntryPassesAnICMPErrorThatFits` | the same |

## Checklist

- [x] Tests written
- [x] Tests FAIL: see "Goal Validation"
- [x] Tests PASS: see "AC Verified"
- [x] Runs of the main session: the packet tests as root on Ze's kernel 7.4, the three `.ci` tests, and the lab
- [x] The commands for a later change here: `./le test unit pkg path internal/component/ike/dataplane/`, `./le test unit pkg path internal/component/ike/engine/`, `./le go lint run scope "./internal/component/ike/..."`
- [x] Closure sections below

## Implementation Summary

Every run named below was made by the main session on 2 January 2027, which read the outputs. The closing agent read the code and the tests, and ran none of them.

### What Was Implemented
- The forward entry of a Child SA has one optional template on Linux: `forwardEntryTemplates`, called by `xfrmPolicyFromParams`. Its rank did not change.
- `asksForSA` is the one question whether a policy has a template that a packet must meet. `policyInfoFromKernel` lists the forward entry as a `bypass`, and `findKernelRules` sorts it under what passes.
- A commit, `ze config validate`, the start and the doctor judge a `discard` that a tunnel comes before: `discardJudge`, `discardBetweenTunnelsRefusals`, `outrankedDiscardWarnings`. `discardJudge.reorder` names the order in every one of these messages, the older one of `deliveredDiscard.fix` too.
- The lab sends from a host of spoke A to spoke B while both are up (`hubSpokeAProbe`).

### Bugs Found/Fixed
- The drop of the Task. Covered by `TestPacketReachesATunnelThatRanksBeforeItsOwn` and the lab scenario.
- `deliveredDiscard.fix` named an order between two tunnels, and with the ranks 1 and 2 one that the commit refused. Covered by `TestLateDiscardIsSentBeforeEachTunnel`.

### Documentation Updates
- In dff9290b98: `docs/guide/ipsec.md` ("SPD ordering", "Security Policy Database entries", beside `no-redirect`), `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (Facts, Decisions, "What a commit says", "Transit traffic"), `docs/architecture/testing/interop.md`, and RFC4301-4.4.1-10 in `standards/rfc/short/rfc4301.md`.
- In the closure: two sentences of `standards/rfc/short/rfc4301.md` that gave every BYPASS no template, and `features/ikev2-engine.md` (three tests, one scenario, the review of the guide).
- Public pages: the guide, in dff9290b98. `website/use-cases/site-to-site-vpn/index.md` was read: it has one route-based tunnel, so nothing in it changed. No comparison page names a hub, a spoke or this order.
- Wiki, until the next sync: `../wiki/ipsec.md`.

### Deviations from Plan
- dff9290b98, 5601e94957 and d3976cdfe5 carry the `Spec-work:` name of another spec, which the session had claimed. So the commit gate sees only the files of the closure. The review below covers the files of the three commits as well.
- The second way out of the warning for a wider entry, one own entry for each direction with its commands, was built and taken out again after the first review. The guide has one example instead.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The first commit check compared each pair of tunnels for each entry, and built commands for the operator that a commit could refuse | For one half of an entry the first rank that takes a packet decides | The first review | `discardJudge`, and the test with 1000 peers and 1000 entries |
| approach | Two sentences of `standards/rfc/short/rfc4301.md` still gave every BYPASS no template | The forward entry has an optional one | The documentation step of the closure | Corrected in the closure |
| assumption | The implementation commits were made under the claim of another spec | The commit gate finds the work of a spec by that name alone | The closure | The list of files that the review covers names them all |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| What one tunnel brings for the network of another one that is up goes into it, whatever the numbers | Done | `internal/component/ike/dataplane/forward_template_linux.go`, `forwardEntryTemplates` | Linux. VPP has no forward entry |
| The rank of the forward entry stays | Done | `internal/component/ike/engine/child.go`, `childOutboundForwardPolicy` | `TestSpokeIsReachedBesideAHeadOffice` guards it |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `hub-spoke-ranked-no-cleartext-leak`, `TestPacketReachesATunnelThatRanksBeforeItsOwn` | IPv6 is sent in the direction that the defect dropped, and not in the other one, which meets the inbound entry as before |
| AC-2 | Done | The rows at 3000 and 1000 of the same test, and the lab in both directions | |
| AC-3 | Done | `TestSpokeIsReachedBesideAHeadOffice` | |
| AC-4, AC-5, AC-7 | Done | `TestForwardEntryLetsNoForgedPacketIn` | |
| AC-6 | Done | `test/ipsec/ipsec-forward-entry-readback.ci` | It proves the listing and not the template |
| AC-8 | Done | `test/parse/ipsec-discard-between-tunnels.ci`, `TestDiscardBetweenTwoTunnels`, `TestDiscardBehindTheTunnelThatBrings`, `TestDiscardBetweenTwoTunnelsThatIsAccepted` | |
| AC-9 | Done | `test/ipsec/ipsec-discard-between-tunnels-at-start.ci` | |
| AC-10 | Done | `TestLateDiscardIsSentBeforeEachTunnel` | |
| AC-11 | Done | `TestForwardEntryPassesAnICMPErrorThatFits` | |
| AC-12 | Done | `TestHeadOfficeSendsWithTheSourceOfASpoke` | |
| AC-13 | Done | `TestOldForwardEntryGoesWithWhatPasses` | Against a stand-in for the kernel |
| AC-14 | Done | `TestWideDiscardNamesTheFirstTunnel`, `TestTwoDiscardsAreToldTwoOrders` | No test sends a redirect. That a `discard` before both tunnels drops what one brings for the other is shown with UDP, in both directions (AC-7) |
| AC-15 | Done | `TestDiscardBehindBothTunnels`, `TestDiscardBehindBothTunnelsThatIsSilent` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Packet tests | Done | `internal/component/ike/engine/forward_entry_integration_linux_test.go`, `forward_template_probe_integration_linux_test.go` | As root on Ze's kernel |
| Commit tests | Done | `internal/component/ike/engine/discard_between_tunnels_test.go`, `tunnel_hold_test.go` | |
| Kernel policy and removal | Done | `internal/component/ike/dataplane/forward_template_linux_test.go` | |
| Functional tests | Done | The three `.ci` files | |
| Lab | Done | `internal/le/interoplab/ipsec/hubspoke.go` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/ike/dataplane` | Done | |
| `internal/component/ike/engine` | Done | |
| `internal/le/interoplab/ipsec` | Done | |

### Audit Summary
- **Total items:** 15 acceptance criteria, 2 requirements
- **Done:** all
- **Partial:** none
- **Skipped:** none
- **Changed:** none

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A spoke at 2000 reaches a spoke at 1000 | interop | `hub-spoke-ranked-no-cleartext-leak` against strongSwan exits 0 on dff9290b98 and on 52c6aa1bd7. Without the template it is red: the echoes from the host of spoke A were not carried |
| The default still works, and nothing leaks | interop | `hub-spoke-down-no-cleartext-leak` exits 0 on both commits, and its `-unmatched-bypass` variant on dff9290b98 |
| Whatever the two numbers, in both families | kernel packets | `TestPacketReachesATunnelThatRanksBeforeItsOwn` on kernel 7.4. Before the repair the row at 1000 gave `XfrmInTmplMismatch` +1 and no packet in the other tunnel |
| Nothing else gets in | negative security test | `TestForwardEntryLetsNoForgedPacketIn`: a forged clear packet gives `XfrmInTmplMismatch`, and a source that the SA does not name `XfrmInStateMismatch` |
| An operator is told when his entry does not keep spokes apart | functional | The two `ipsec-discard-between-tunnels` tests. Both are red without `discardBetweenTunnelsRefusals` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| A clear packet on the WAN with the source of one spoke goes into the tunnel of another (row 8) | Older than this work, and Linux cannot tell it from a packet of the LAN in FWD | `plan/release/fixes/spec-ipsec-forged-clear-packet-enters-a-tunnel.md` |
| VPP does not compare what a tunnel brings with the selectors of its SA, as read | It came up here, and VPP has no forward entry | `plan/release/fixes/spec-ipsec-vpp-decrypted-packet-outside-selectors.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | The path that `./le spec review record` printed, in the closure report |
| `./le spec review check` | In the closure report |
| Rounds | 2. The first by an independent reviewer on 2 January 2027, the second by the closing agent over the three commits |
| Reviewer lenses used | Logic and wiring, security and what gets in, operator messages and pages |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-1 | ISSUE | The commit check compared each pair of tunnels for each entry, some 10^9 steps with 1000 of each | `discard_between_tunnels.go` | One comparison of each entry with each tunnel. `TestDiscardsOfALargeHubAreJudgedInTime` |
| code-2 | ISSUE | The warning said that the entry still stops the other packets that it names, which was not so | The same file, and the guide | The message names the first tunnel, what it does and how many more. `TestWideDiscardNamesTheFirstTunnel` |
| code-3 | ISSUE | Commands that the next commit refuses | `ownEntries`, `deliveredDiscard.fix` | The first is gone, the second asks `reorder`. The tests carry out each command that they read |
| code-4 | ISSUE | The audit record of RFC4301-4.4.1-10 still said `enforced` | `standards/rfc/audit/rfc4301/RFC4301-4.4.1-10.json` | Judged again by an independent auditor: `partial` |
| code-6 | ISSUE | Tests narrower than what they claim | `forward_template_linux_test.go`, no test with three peers | The rows for the catch-all, OSPFv3 and a discard of the same role, and three branches |
| code-7 | NOTE | Five small points | Several | Each is corrected |
| spec-1 | ISSUE | Two sentences say that a BYPASS has no template on Linux | `standards/rfc/short/rfc4301.md` | The closing agent, in prose. Nobody else has read the two new sentences |

### Run 2
The closing agent, which wrote none of the code, read each finding of the first round against the code of today. All are resolved. It found no BLOCKER and no ISSUE in the code, and these NOTEs:

| # | Severity | Finding |
|---|----------|---------|
| code-8 | NOTE | `spdOrderRefusals` compares each operator entry with each other one and builds their policies again each time. That is slow with many hundreds of entries. One wide entry, or an address group, does the work of hundreds, so nobody would plausibly write that many. No journal row |
| code-9 | NOTE | `policyInfoFromKernel` shows the endpoints of the first template. A policy of another IKE program can have an optional one first. As before this work |
| code-10 | NOTE | No test sends an ICMP redirect through two tunnels (AC-14) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/ike/dataplane/forward_template_linux.go` | Yes | 2.3K |
| `internal/component/ike/dataplane/forward_template_linux_test.go` | Yes | 8.7K |
| `internal/component/ike/engine/discard_between_tunnels.go` | Yes | 16K |
| `internal/component/ike/engine/discard_between_tunnels_test.go` | Yes | 43K |
| `internal/component/ike/engine/forward_entry_integration_linux_test.go` | Yes | 12K |
| `test/ipsec/ipsec-forward-entry-readback.ci` | Yes | 4.1K |
| `test/ipsec/ipsec-discard-between-tunnels-at-start.ci` | Yes | 3.4K |
| `test/parse/ipsec-discard-between-tunnels.ci` | Yes | 3.9K |
| `website/changes/fragments/ipsec-forward-entry-hides-another-tunnel.md` | Yes | Written by the closure |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1, AC-2 | Carried in both directions | The lab exits 0 and is red without the template. The rows want `carried: 1` and `holdWayOtherTunnel`, and passed on kernel 7.4 |
| AC-3 | The LAN and the head office reach a spoke | Both rows want `carried: 1`, and passed |
| AC-4, AC-5 | Dropped, each at its own counter | The rows want `template: 1` and `state: 1`, and passed |
| AC-6 | `bypass`, `child-sa`, 2001, no endpoint | The `.ci` test is green, and red when the listing counts every template |
| AC-7 | A `discard` at 900 drops it | Its own counter rises, in OUT and in FWD, and the packet passes when the entry is gone |
| AC-8 | Refused with `order 999`, accepted with it | The `.ci` test is green, and red without `discardBetweenTunnelsRefusals` |
| AC-9 | The start goes on, the log and the doctor say it | The `.ci` test is green, and red without the same call |
| AC-10, AC-14, AC-15 | One message, and its order works | Read: the tests compare the message, carry out the named command, and want silence after it |
| AC-11 | The error that fits goes in, the two others do not | Rows with `carried: 1` and `state: 1`, passed |
| AC-12 | Into B, then dropped with equal numbers | `carried: 1`, then `template: 1`, passed |
| AC-13 | The forward entry goes first | Read: the test wants the order forward entry, SA, tunnel entry, drop |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Two spokes of a configured hub | The lab `hub-spoke-ranked-no-cleartext-leak` | `checkHubSpokeNoCleartextLeak` sends `hubSpokeAProbe` and wants the SA toward spoke B to advance |
| `show vpn ipsec dataplane policy` | `test/ipsec/ipsec-forward-entry-readback.ci` | Read: two daemons, a real tunnel, and the row of the forward entry |
| `ze config validate` | `test/parse/ipsec-discard-between-tunnels.ci` | Read: exit 1 with three lines, then exit 0 at the named order |
| A start, and `show doctor` | `test/ipsec/ipsec-discard-between-tunnels-at-start.ci` | Read: the entry is in the kernel, and the log and the doctor name it |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | The two probe tests on kernel 7.4 |
| A-2 | confirmed | `TestForwardEntryLetsNoForgedPacketIn`, third packet |
| A-3 | confirmed by reading | A decrypted packet passes the inbound lookup on a real VPP. That the outbound one then finds the other tunnel was read and not run. Nothing here rests on it |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| The messages in the guide | `outrankedDiscard.problem`, `outrankedDiscard.why` | The same words |
| The orders in the guide (900, 1500, 4000, 2500) | `discardJudge.outranked`, `discardJudge.reorder` | Yes |
| "SPD ordering": a head office that can name a branch | `TestHeadOfficeSendsWithTheSourceOfASpoke` | Yes |
| ipsec-8: what has a template, and who judges the packet | `forwardEntryTemplates`, `checkXFRMStateScopeCapabilities` | Yes |
| RFC4301-4.4.1-10 is `partial` | `standards/rfc/audit/rfc4301/RFC4301-4.4.1-10.json` | The same verdict |
| YANG, commands, metrics, environment: nothing | The files of the three commits | None of them is one |
