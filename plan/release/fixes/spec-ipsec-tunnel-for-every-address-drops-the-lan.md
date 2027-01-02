# Spec: ipsec-tunnel-for-every-address-drops-the-lan

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | On Linux a policy-based tunnel with the same prefix on both sides drops what the hosts behind Ze send, and nothing says so. It is what Ze proposes for a peer without a `traffic-selector` |
| RFC gaps | RFC4301-5.1-5 |
| Depends | `spec-commit-return-is-never-refused` for phase 3 alone. Phases 1 and 2 wait for nothing |
| Split from | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** A tunnel without `vti bind` is up on the Linux kernel, and its Child SA has the same prefix on both sides, in practice `0.0.0.0/0` twice. Ze drops each packet that a host behind it sends into that tunnel. Ze proposes this selector for a peer with no `traffic-selector`, so an operator gets it whenever the far end accepts everything. Nothing tells him.

**The proof.** Run on Ze's kernel 7.4 on 2 January 2027: `TestUnnamedTunnelThatIsUp` (`engine`), the row "the other one at 1000, every address", with the packet of the LAN host beside the packet that another tunnel brings. The packet of the host: `XfrmInTmplMismatch` rose by 1, the SA carried nothing, and nothing left in the clear. The packet of the other tunnel was carried.

**The cause.** Linux asks for a verdict on a forwarded packet twice, in FWD and then in OUT, and tells its direction by the addresses alone. With one prefix on both sides, the packet of the host looks like one that the tunnel brought. It meets the inbound entry of the tunnel in FWD, which wants an SA. `appendChildOutboundForwardPolicy` leaves the entry that would pass it out on purpose: the kernel keeps one policy for each selector, direction and `if_id`, so it would replace the inbound entry.

**Goal.** The operator learns of it before it costs him his network: the commit, `ze doctor` and the log name the peer and two configurations that carry all traffic. Both are proven with packets, in both directions, and shown in the guide. Once a return to an earlier configuration is never refused, the commit refuses a tunnel that does not name its networks.

### Which packets work

A tunnel for `0.0.0.0/0` twice, policy-based, on Linux, unless the row says otherwise. M: measured. R: read in the code and the Facts, and not run.

| # | The packet | What happens | How known |
|---|------------|--------------|-----------|
| 1 | A host behind Ze sends to a host behind the tunnel, or to the Internet | Dropped in FWD | M |
| 2 | Another tunnel brings a packet for this one | Carried | M |
| 3 | The tunnel brings a packet for a host behind Ze | FWD accepts it. In OUT it meets the OUT entry of the same tunnel, which covers every address, and goes back to the far end, which can send it here again until its TTL ends. The delivery entry cannot help: it has the selector of the OUT entry, so `appendChildDeliveryPolicy` leaves it out | M |
| 4 | Ze itself and the far end | Carried both ways | M, here and in the strongSwan scenarios with `0.0.0.0/0` twice, such as `psk-site-to-site` |
| 5 | Ze itself sends to its own LAN | Goes into the tunnel, and not to the LAN | M |
| 6 | A host of the LAN, or one on the WAN, sends to Ze in the clear: SSH, DNS, BGP | Dropped in IN, for lack of an SA (`XfrmInTmplMismatch`). IKE passes, by its socket | M, with UDP. The guide says that such a tunnel can take your session |
| 7 | IPv6, with the peer that names nothing | Not in the tunnel: Ze proposes the family of the outer addresses alone. It follows `unmatched` | R |
| 8 | `::/0` twice, which has to be written | As 1, 3, 5 and 6 for IPv6. Ze's own neighbour solicitation goes into the tunnel, and that of a LAN host is dropped | M |
| 9 | Ze proposes `0.0.0.0/0` twice, and the far end narrows to two different networks | Carried. What it narrowed away follows `unmatched` | M (`TestTunnelForEveryAddressThatTheFarEndNarrows`) |
| 10 | `10.0.0.0/8` twice | As 1, 3, 5 and 6 for packets with both addresses in `10.0.0.0/8`. Others follow `unmatched` | M |
| 11 | A selector with two different prefixes, which the far end narrows to `10.0.0.0/8` twice | As 10. Under `bypass` one thing differs: what a LAN host sends to the Internet is dropped and not sent in the clear, by the hold of the named networks | M |
| 12 | The same tunnel with `vti bind`, or on VPP | Not this defect. The interface decides what goes into the tunnel, and VPP judges on the WAN interface alone | M with `vti bind`, which has the defect of A-4. R on VPP |

The M rows were run on Ze's kernel 7.4 on 2 January 2027, under both values of `unmatched`, which changes none of rows 1 to 8 (`TestTunnelForEveryAddressCutsTheLANOff`). Each was as the author had read it.

So an unnamed tunnel takes the whole router off its network: its LAN, its own LAN side and its clear management.

### What an operator writes today for all traffic

| | Configuration | Known |
|---|---------------|-------|
| F-1 | `local prefix` is the LAN, and `remote prefix` is `0.0.0.0/0`. A `bypass` from the LAN to the LAN stands before the tunnel, because a packet between two addresses of the LAN is also one from the LAN to every address. The peer has `icmp-error-check false`, or the commit refuses that `bypass` (`refuseICMPErrorBypass`, seen with `ze config validate`) | **Works**, under both values, in IPv4 (`TestAllTrafficOfALANThroughATunnel`). A host reaches a host behind the tunnel and the Internet, the answers arrive, and the LAN and Ze reach each other. A forged clear packet from the WAN is dropped. Without the `bypass`, what Ze sends to its LAN goes into the tunnel, and what the LAN sends to Ze is dropped. IPv6 was not run |
| F-2 | A route-based tunnel: `vti bind`, both selectors `0.0.0.0/0`, a default route into the interface, and a route to the far end over the WAN | Works with `unmatched bypass`, and the router is then open in the clear. Under `discard` the answers for the LAN are dropped. That is the defect of `spec-ipsec-route-based-replies-reach-the-lan` |

The documentation (read on 2 January 2027):

| Place | What it has |
|-------|-------------|
| `docs/guide/ipsec.md`, the peer `swan` under "IKEv2 responder role" | No `traffic-selector` and no `vti`, on the kernel. A client that proposes every address gets the defect |
| The same guide, the peer `site-b` with `backend vpp` | No `traffic-selector`. VPP has not the defect |
| The same guide, "Traffic of a tunnel that is down" | Says to name the networks, for the time when the tunnel is down. It does not say what happens while it is up. No example sends all traffic of a LAN into a tunnel |
| The demo `demos/terminal/topics/ipsec/` and `website/use-cases/site-to-site-vpn/index.md` | `vti bind` with named networks. Right |
| `docs/guide/migrating-from-vyos.md` | `vti bind` with `0.0.0.0/0` and `::/0` twice. Right. It has no row for a VyOS peer with `tunnel <n> local prefix` and `remote prefix` |
| `test/`: about 65 strongSwan scenarios, and about 75 `.ci` and `.et` files | A peer that names no networks. They test IKE, or packets of Ze itself, so none could show the defect |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
  → Constraint: a backend that cannot apply a configuration exactly refuses it at the commit, and never approximates.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - "Tunnel traffic goes through the tunnel or is dropped"
  → Constraint: a tunnel that is up and drops keeps the rule. An entry that lets such a packet out in the clear breaks it.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, the forward entry, the delivery entry, "The holds", "Transit traffic"
  → Constraint: one policy for each selector, direction and `if_id`. An interface index is part of the selector: the exemption of an XFRM interface and the final entry stand side by side with the same addresses.
- [ ] `docs/architecture/config/yang-config-design.md` - Design decisions, and `ai/META-DECISIONS.md` - "Code and dependencies"
  → Decision: "When an omission would expose the router or leave behaviour to chance, refuse the config and name what to set". Without a `traffic-selector` the far end decides whether the LAN works.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md`, and RFC 4301 Sections 5.1 and 5.2
  → Constraint: Section 5.1 protects a packet from the protected side that matches a PROTECT entry. Section 5.2, step 3b, discards a clear packet from the unprotected side that no BYPASS entry names. The RFC can tell the two apart by the interface (Section 5.2, step 1), which a Linux policy for both sides does not.

**Key insights:**
- The packet that the forward lookup drops is half of the defect. The other half is the OUT entry, which takes the answer back (row 3), and the IN entry, which shuts Ze off (row 6). An entry for the first half alone repairs nothing that an operator can use.
- No configuration can only give an equal pair: the far end may always narrow.

## Current Behavior (MANDATORY)

**Source files read:** (on 2 January 2027)
- [ ] `internal/component/ike/engine/child.go` - `appendChildOutboundForwardPolicy` and `appendChildDeliveryPolicy` leave their entry out for an equal pair. `installChildSA` says nothing about it
- [ ] `internal/component/ike/dataplane/forward_template_linux.go` - the optional template follows from role, direction and action, so an entry for an equal pair would have it
- [ ] `internal/component/ike/engine/tunnel_hold.go` - `trafficOf` marks a selector with one prefix on both sides as not `named`. Such a peer has no hold
- [ ] `internal/component/ike/engine/tunnel_hold_commit.go` - `unnamedTunnelWarnings` warns only when something lets the traffic out while the tunnel is down. A single unnamed tunnel under `unmatched discard`, the default, is silent
- [ ] `internal/component/ike/engine/doctor_spd_install.go` - `childPolicyFindings` answers from the running Child SAs, so nothing has to be recorded or cleared
- [ ] `internal/component/ike/engine/ts_narrow.go` - `recordInitiatorSelectorsIn` adopts an answer inside the proposal, and so an equal pair
- [ ] `internal/component/ike/engine/tunnel_hold_outside_integration_linux_test.go` - the lab and the proof

**Behavior to preserve:**
- Every entry that a Child SA installs, and its rank. What works in the table of packets goes on working.
- A start never refuses such a peer, and its tunnel comes up.
- VPP, `vti bind`, transport mode and a `virtual-ip-pool` are judged as today.

**Behavior to change:**
- The silence, in phase 2. The acceptance at a commit, in phase 3.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The warning about an unnamed tunnel, and its doctor check | `unnamedTunnelWarnings`, `checkIPsecTunnelUnnamed` in `internal/component/ike/engine/tunnel_hold_commit.go` | Speaks of the time when the tunnel is down, and only with a way out | Extends: speaks for each unnamed tunnel on Linux, and says first what happens while it is up. One warning for each peer, and the same code |
| The findings about a running Child SA | `childPolicyFindings` in `internal/component/ike/engine/doctor_spd_install.go` | Walks the peers and reads each Child SA | Extends: one finding for each Child SA with an equal pair |
| The refusal of an unnamed tunnel with a way out | `plan/release/fixes/spec-ipsec-tunnel-traffic-never-in-clear.md`, phase 3 | Not built. Its list of ways out is for Linux and VPP | Replaces its Linux half: there the lack of the networks is enough, and no way out has to be found. Its VPP half stays. Both are built together |
| A `bypass` of the operator | `spdEntryPolicies` in `internal/component/ike/engine/spd_policy.go` | Passes a flow before the tunnel | Used as it is, for the LAN in F-1 |
| A tunnel chosen by a route | `vti bind`, `xfrmInterfaceExemptions` in `internal/component/ike/engine/unmatched_xfrm_interface.go` | The interface says which packets are for the tunnel | Used as it is, in F-2. It is the SPD for each interface that the RFC describes |
| The forward entry and the delivery entry | `internal/component/ike/engine/child.go` | Left out for an equal pair | Does not change. See "Alternatives set aside" |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/guide/ipsec.md` | Traffic selectors and narrowing | `internal/component/ike/engine` | "When the list is absent the peer accepts whatever the remote endpoint proposes." | departs | From phase 3 a commit on Linux asks for the list, except with `vti bind`, transport mode or a pool. A start runs as the sentence says |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The holds | `internal/component/ike/engine` | "An unnamed tunnel, beside another one that can bring its packets, or under `unmatched bypass`" | departs | Phase 2 warns without either condition, and phase 3 refuses |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Decisions | `internal/component/ike/engine` | "A pair whose two sides are equal (0.0.0.0/0 to 0.0.0.0/0)" | agrees | The entry stays out. The page gains what that costs, and where Ze says it |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | beyond the derivation | "When the IN, FWD and OUT policies of one tunnel-mode ESP tunnel at if_id 0 have the same prefix on both sides, Linux 7.4 applies each of them to packets of both ways. With both addresses in that prefix, a packet in the clear is dropped in FWD and in IN (XfrmInTmplMismatch), also one from the LAN to the host. What the tunnel brings for the LAN goes back into the tunnel, and so does what the host sends to its own LAN, its IPv6 neighbor solicitations included. What the tunnel brings for the host arrives." | agrees | This is what the message says (A-1, A-2) |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | Nothing leaves in the clear. The repairs that would let something out are set aside |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Not touched |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC4301-5.1-5] [MUST] If there is a match, then process the packet as specified by the matching cache entry, i.e., BYPASS, DISCARD, or PROTECT using AH or ESP. (§5.1)" | agrees | An equal pair does not do this on Linux. Phase 2 writes the gap down, and after phase 3 no commit accepts a configuration that has it |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | The same |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | A start and a return take such a peer, and the doctor names it |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | derived | "When a plugin whose `mandatory` value is `yes` fails at boot" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling." | agrees | Unchanged |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | The judgement follows `vpn ipsec backend` |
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
| `docs/architecture/core-design.md` | Design decisions | derived | "rows above stand with the earlier-configuration start path" | agrees | The refusal is a judgement of a commit, and never of a start |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | The two scenarios name the capabilities of their siblings |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config" | agrees | `ze config validate` gives the same answer as a commit |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Ze does not guess the LAN: it says what to write |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | The check of today judges the corrected peer, and names `commit confirmed` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | The same kind of answer: what is left to chance is refused, and the setting is named |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | A selector with an `@group` names its networks |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | No entry is added |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "for the fixed MSS in firewall" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every service that contacts a configured server" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is set on each server, not once for the service" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Ze has no built-in server." | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Completion lists the well-known public DNS servers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "On a service that binds its own listeners" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "root protection row above stands with" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The shared draft of the session editor" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Pending changes carry no numbers" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An entry renamed, saved, and renamed again" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When you delete an entry in which a colleague" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "clears a shared draft that Ze cannot read" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "confirms a discard that Ze stopped" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Resuming a session that clashes" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "exchanges heartbeats over the SSH connection" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration of a peer, at a commit, in `ze config validate` and in `ze doctor`.
- The selectors that a negotiation ends with.

### Transformation Path
1. `trafficOf` marks each selector of a policy-based peer as named or not. `unnamedTunnelWarnings` makes one warning for each peer that has one that is not. Phase 3 makes the refusal from the same answer.
2. `installChildSA` has installed the Child SA. One function says whether the forward entry of a pair was left out, by the comparison that leaves it out. When it was, and the Child SA that this one replaces had no such pair, the engine logs one warning.
3. The doctor asks the same function for each running Child SA, so the finding goes with the tunnel.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ operator | The warning of a commit, a log line and a doctor finding | No |

### Changed-Wire Census

No wire changes: no IKE message, no kernel policy and no JSON key. The selectors that Ze proposes and accepts stay as they are.

**Search evidence:** searched `unnamedTunnelWarnings`, `childPolicyFindings` and `doctor-ipsec-tunnel-unnamed` in `internal`, `docs`, `features`, `website`, `test` and `plan` on 2027-01-02. They give texts in the shapes `rpc.VerifyWarning` and `rpc.DoctorCheckDiagnostic`, whose fields stay. Positive control: the code is found in `internal/component/ike/engine/register_doctor_codes.go` and in `docs/guide/ipsec.md`.

### Integration Points
- `tunnelWarnings`, the list of warnings of an accepted commit, and `answerSPDInstall`, the runtime doctor check that calls `childPolicyFindings`.
- Only `engine` changes, and no packet path. The warning goes the way of today's warnings, and the new code registers with the other codes of the engine: no list outside it names a doctor code of IPsec. One comparison decides the entry, the log line and the finding.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | What the tunnel brings for the LAN goes back into it (row 3) | `childPairPolicy`, `appendChildDeliveryPolicy`, and "a forwarded packet meets FWD and then OUT" | One forward entry would repair the tunnel for hosts | `TestTunnelForEveryAddressCutsTheLANOff` | confirmed. So option (b) stays set aside |
| A-2 | Ze is cut off from its LAN and from clear management (rows 5 and 6) | The IN and OUT entries cover every address | The message says less | The same test | confirmed |
| A-3 | F-1 carries both directions, and with the `bypass` the LAN still reaches Ze | The entries of the two prefixes differ, so none is left out | The guide needs another configuration, and the message does not name F-1 | `TestAllTrafficOfALANThroughATunnel`, the four policy-based cases, IPv4 | confirmed |
| A-4 | F-2 carries both directions for a host behind Ze under `unmatched discard` | It was not known at which `if_id` OUT looks up a packet that the interface brought | There is a second defect | The same test. Its two route-based cases under `discard` are red: the answer meets the final entry at `if_id` 0 (`XfrmOutPolBlock` +1) | broken. The repair is `spec-ipsec-route-based-replies-reach-the-lan`, and a `bypass` for the LAN alone does not help |
| A-5 | VPP has not the defect | Its policy database is bound to the WAN interface. Not run with an equal pair | The warning and the refusal have to cover VPP | One run of the VPP tunnel check with `0.0.0.0/0` twice | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The warning comes for a tunnel that works, because its far end narrows | An operator asks why | The text says "when the far end accepts every address", and naming the networks is right for him too |
| R-2 | Phase 3 refuses about 140 configurations of the repository | Red tests in phase 3 | They get a `traffic-selector` in that phase. One with two host addresses keeps the packets of Ze that the scenarios send. A test of the missing selector itself keeps it, through a start |
| R-3 | A commit that corrects the peer takes the session that sends it | The session ends | The check of today refuses it, and names `commit confirmed` and the `bypass` (`refuseTunnelOverSession`) |
| R-4 | An operator who started with such a peer cannot commit anything else after phase 3 | A refused commit | Phase 3 waits for the spec on returns. The message has the fix |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Phase 2: a wrong warning. Phase 3: a commit refused without need. No packet takes another way |
| How is it reverted? | One commit for each phase |
| Who else touches this path? | `spec-ipsec-tunnel-traffic-never-in-clear` (the same warning, its phase 3), `spec-ipsec-stop-and-route-based-tunnels` (`down-action` for a tunnel with `vti bind` and every address, the one of F-2) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` and a commit with a peer that names no networks | → | `unnamedTunnelWarnings` | `test/parse/ipsec-tunnel-for-every-address.ci` |
| A Child SA with `0.0.0.0/0` twice comes up, and `ze show doctor` | → | `installChildSA`, `childPolicyFindings` | `test/ipsec/ipsec-tunnel-for-every-address-doctor.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | F-1 on Linux, under both values of `unmatched`. A host of the LAN sends to an address behind the tunnel, the far end answers, and the host opens a connection to Ze | The SA carries the packet and the answer reaches the host. The connection to Ze works | Packets between addresses of the LAN stay in the clear, because the `bypass` names them |
| AC-2 | F-2, in the same way, with the default route into the interface | The same under `unmatched discard`, once `spec-ipsec-route-based-replies-reach-the-lan` has its phase 2. It is AC-1 of that spec, and phase 2 here does not wait for it | IKE and ESP go over the WAN by the route to the far end |
| AC-3 | `ze config validate` and a commit on Linux, with a peer without `traffic-selector` and `virtual-ip-pool`, and with one that has `10.0.0.0/8` twice. Under `unmatched discard`, with no other tunnel | One warning `doctor-ipsec-tunnel-unnamed` for each peer. It names the peer, what is dropped while the tunnel is up, and F-1 as commands, which `ze config validate` accepts as they are. It names F-2 as soon as F-2 works under `discard`: the second of the two specs to land adds it. `ze doctor` says the same. Before phase 3 the commit goes in | No warning with two different prefixes, `vti bind`, transport mode, a pool, or VPP: none of them has the defect |
| AC-4 | The Child SA of a policy-based peer comes up on Linux with an equal pair: from no `traffic-selector`, and from `10.0.0.0/8` to `0.0.0.0/0` that the far end narrowed to `10.0.0.0/8` twice | One log line at Warn with the code `doctor-ipsec-tunnel-same-prefix`, and the same finding of `ze show doctor` for as long as that tunnel is up. Both name the peer, the prefix and the fixes. A rekey adds no line. Without the tunnel the finding is gone | The tunnel stays up: Ze's own packets use it, and another tunnel's |
| AC-5 | The far end narrows a peer without `traffic-selector` to two different networks | The tunnel carries both directions, and AC-4 is silent | The warning of AC-3, which the configuration alone decides |
| AC-6 | Phase 3. The configurations of AC-3, at a commit and in `ze config validate` | Refused, with the text of AC-3. With F-1, and with F-2, it is accepted. A start and a return with such a peer run, its tunnel comes up, and `ze doctor` names it | VPP, as `spec-ipsec-tunnel-traffic-never-in-clear` decides it |
| AC-7 | The guide | It has F-1 whole, and F-2 as AC-3 says. The peer `swan` names its networks. `ze config validate` accepts each without a warning of AC-3 | The VPP example keeps its peer without a selector: it works there |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestUnnamedTunnelThatIsUp` (`engine`, integration), the row with every address | The defect, with packets. Its LAN packet is red today, because the row wants it carried. It moves to the next test with what really happens | exists |
| `TestTunnelForEveryAddressCutsTheLANOff`, `TestTunnelForEveryAddressThatTheFarEndNarrows` (`engine`, integration) | Rows 1 to 6 and 8 to 11 of the table of packets, each beside a packet that passes. These two are meant wherever this spec says `TestTunnelForEveryAddress` | exist, green |
| `TestAllTrafficOfALANThroughATunnel` (`engine`, integration) | AC-1 and AC-2 with packets | exists. AC-1 is green. The two route-based cases under `discard` are red, until the repair of A-4 |
| `TestWhatACommitSaysAboutHolds`, `TestDoctorNamesAnUnnamedTunnel` (`engine`) | AC-3, new rows | exist |
| `TestTunnelWithOnePrefixOnBothSidesIsReported` (`engine`) | AC-4 and AC-5: the line, the finding, a rekey and the end | |
| `TestCommitRefusesATunnelWithoutNetworks` (`engine`) | AC-6 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-tunnel-for-every-address` | `test/parse/ipsec-tunnel-for-every-address.ci` | AC-3, then AC-6, with F-1 and F-2 accepted | |
| `ipsec-tunnel-for-every-address-doctor` | `test/ipsec/ipsec-tunnel-for-every-address-doctor.ci` | AC-4 through `ze show doctor` | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `all-traffic-of-a-lan` | `test/interop-ipsec/scenarios/` | strongSwan | AC-1 with a host behind Ze. Red with the `traffic-selector` taken out | |
| `all-traffic-of-a-lan-vti` | `test/interop-ipsec/scenarios/` | strongSwan | AC-2. Red with the `vti bind` taken out | |

## Subsystems changed
- `internal/component/ike/engine` - the warning, the log line, the finding, and in phase 3 the refusal

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema, constraints, validators, editor autocomplete, env var | No | No setting is added. The commit check of today judges |
| CLI commands, grammar, pipes, RPC, BGP family | N-A | No command, no RPC, not BGP. The `.ci` files prove the messages |
| Doctor check for runtime dependencies, Prometheus metrics | No | No new dependency. The kernel counts the packets, in `XfrmInTmplMismatch` |
| Doctor code per problem class | Yes | `doctor-ipsec-tunnel-unnamed` (configuration) says more. `doctor-ipsec-tunnel-same-prefix` (runtime) is new, in `register_doctor_codes.go`, for the log line and the finding |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ipsec-cli-and-diagnostics.md`, when it lists the findings |
| 2 to 5, 7, 8, 13 to 15 | Syntax, command, API, plugin, wire format, SDK, route metadata, counters, inventory? | No | None changes |
| 6, 17 | Has a user guide page, with examples? | Yes | `docs/guide/ipsec.md`, and there the peer `swan` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4301.md`: RFC4301-5.1-5 says nothing about the equal pair on Linux. Phase 2 names the gap, and phase 3 what closes it |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md`: the two scenarios |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | See "Public Pages" |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (the two entries, "The holds"), `docs/architecture/ike/ipsec-7-ikev2-engine.md` (the row "The tunnel is up" says Yes, and gains what an equal pair drops) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | The pages of row 12, and `docs/architecture/ike/ipsec-10-cli-diag.md` for the new code. Run `./le spec citation anchors` at each phase |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ipsec-cli-and-diagnostics.md` | The new finding | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md` | The section "All traffic of a LAN through one tunnel" has F-1 since 2 January 2027, and says what one prefix on both sides costs. Phase 2 adds the warning, the log line and the finding, and corrects the peer `swan`. F-2 is added as AC-3 says. In phase 3 the sentence on an absent list | 2, 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/migrating-from-vyos.md` | A row for a VyOS peer with `tunnel <n> local prefix` and `remote prefix`, which become a `traffic-selector` | 2 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `grep -n "traffic-selector"` of `website/use-cases/site-to-site-vpn/index.md` shows named networks | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | To be read in phase 2: `grep -rl ipsec website/compare` names `nos/security.md`, `nos/architecture.md` and `nos/observability.md` | Not known yet | 2 |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md` | Follows the guide | wiki sync |

## Design presentation

### What changes

A tunnel has to say which networks it is for. When it does not, and the far end accepts everything, Linux cannot tell what your hosts send from what the tunnel brings, and your LAN goes off. Ze says so at the commit, in the log and in `ze doctor`, and gives you two configurations that send all traffic of your LAN through one tunnel. Later the commit refuses such a tunnel. Nothing changes for a packet. How the pieces fit:

```text
configuration -> which selectors name their networks -> warning of the commit, ze doctor
                                                     -> phase 3: refusal
far end's answer -> Child SA -> was the forward entry left out? -> log line, ze show doctor
```

### Before and after

1. The commit of a peer without a `traffic-selector`. Before: no word. After (the wording follows what phase 1 measures):

```text
site-to-site peer head-office does not say which networks its tunnel is for
When the far end accepts every address, this router drops what the hosts behind it send, and they cannot reach the router, while the tunnel is up
To send all traffic of your LAN through it, name the LAN:
  set vpn ipsec site-to-site peer head-office traffic-selector 1 local prefix <your LAN>
  set vpn ipsec site-to-site peer head-office traffic-selector 1 remote prefix 0.0.0.0/0
and keep this router in reach of the LAN, with an order before the policy-priority of head-office:
  set vpn ipsec policy lan-stays-here action bypass
  set vpn ipsec policy lan-stays-here order 900
  set vpn ipsec policy lan-stays-here local prefix <your LAN>
  set vpn ipsec policy lan-stays-here remote prefix <your LAN>
  set vpn ipsec site-to-site peer head-office icmp-error-check false
```

The last command is needed: without it the commit refuses the `bypass`.

2. The guide has F-1 as these seven commands since 2 January 2027, in "All traffic of a LAN through one tunnel", with the LAN `10.0.0.0/24`. It gets F-2 as follows when that works under `discard`, with the far end at `198.51.100.9` and the provider's router at `203.0.113.1`. The message then gains `set vpn ipsec site-to-site peer head-office vti bind <interface>`:

```text
interface { xfrm office-tunnel { if-id 7; } }
static { table default {
    route 198.51.100.9/32 { next { hop 203.0.113.1 { } } }
    route 0.0.0.0/0 { next { interface office-tunnel { } } }
} }
vpn { ipsec { site-to-site { peer head-office {
    vti { bind office-tunnel; }
    traffic-selector 1 { local { prefix 0.0.0.0/0; } remote { prefix 0.0.0.0/0; } }
} } } }
```

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| (a) alone: say it, and never refuse | It is phase 2, and the smallest. Alone it leaves the missing line in the hands of the far end, and the LAN with it. The rule about omissions says to refuse, and Section 5.1 of the RFC asks that an accepted entry protects what it matches |
| (b) Repair: a forward entry for the equal pair, with the optional template | It takes the place of the inbound entry. The packet of the host then passes, and OUT puts it into the tunnel, as Section 5.1 asks. But the answer still goes back into the tunnel (row 3), and Ze stays cut off (rows 5 and 6). And a clear packet from the WAN passes FWD, where Section 5.2, step 3b, discards it. OUT then encrypts it for the far end, which takes it for a packet of this site. It does not reach the LAN in the clear. That is the defect of `spec-ipsec-forged-clear-packet-enters-a-tunnel`, for every source |
| (c) as asked: refuse a configuration that can only give an equal pair | There is none: the far end may narrow every selector. So phase 3 refuses a peer that leaves it to the far end |
| (d) Repair: the OUT entry and a forward entry with the index of the WAN interface | It could carry both directions of a host. But the index has to follow the route to the far end. What Ze itself sends over a second uplink would leave in the clear, and its own IPv6 too, because that lookup has no interface yet: both break the decision of 2027-01-01. Ze stays cut off in IN. `vti bind` does this already, without those holes |
| (e) Refuse the Child SA with an equal pair | Ze's own packets use it today. And an unnamed tunnel that is down has no hold, so under `unmatched bypass` its traffic would leave in the clear instead of being dropped |
| (f) Take the LAN from the interfaces, and propose it | A guess, and a proposal that no operator wrote |

What the recommendation costs: phase 2 is two messages and a section of the guide. Phase 3 changes about 140 test configurations, and an operator with a far end that narrows has to write two lines that he does not need today.

### Documents departed from

- `docs/guide/ipsec.md`, "Traffic selectors and narrowing". **Before:** "When the list is absent the peer accepts whatever the remote endpoint proposes." **After phase 3:** on Linux a commit asks for the list, unless the peer has `vti bind`, transport mode or a `virtual-ip-pool`. A peer that Ze starts with and that has no list still accepts what the far end proposes.
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "The holds". **Before:** the commit warns about "An unnamed tunnel, beside another one that can bring its packets, or under `unmatched bypass`". **After phase 2:** about each unnamed tunnel. **After phase 3:** the commit is refused.

### Choices for Thomas

None is open for phase 2. Phase 3 is shown to Thomas before anybody builds it: a commit then refuses a tunnel that it accepts today, also one whose far end narrows and that works. The rule about omissions in `ai/META-DECISIONS.md`, the decision on tunnel traffic of 2027-01-01 and RFC 4301 Section 5.1 speak for the refusal. This is an agent's reading of them, and he has not been shown this case.

## Implementation Steps

1. **Phase: Measure.** Done on 2 January 2027 on Linux. Every row of the table of packets but 7 is measured, F-1 works, and A-4 is broken and has its own spec. The tests are `TestTunnelForEveryAddressCutsTheLANOff`, `TestTunnelForEveryAddressThatTheFarEndNarrows` and `TestAllTrafficOfALANThroughATunnel`. The VPP run of A-5 is the first step of phase 2. No product code
2. **Phase: Say it.** The next thing to build. It waits for nothing, and is useful by itself: no operator loses his LAN without a word. Size: small, about four files of code in `engine` (the warning with its doctor check, the log line, the finding, the code), two `.ci` files, one scenario and the pages
   - First the VPP run of A-5, because the warning leaves VPP out. Then the red tests: the two `.ci` files, the unit tests and the scenario `all-traffic-of-a-lan`. The scenario of F-2 is `vti-lan-behind-ze` of the other spec
   - Verify: AC-1, AC-3 to AC-5 and AC-7. AC-2 is verified by the other spec
3. **Phase: Refuse it.** After Thomas has seen it, and after `spec-commit-return-is-never-refused`. Together with phase 3 of `spec-ipsec-tunnel-traffic-never-in-clear`. Size: small in code, and about 140 configurations of the repository. That spec first gets the Linux condition from here
   - Verify: AC-6, and every configuration of the repository that the rule reaches

### Critical Review Checklist
- The commands of each message, pasted in, give a configuration that carries packets.
- The table of packets has no R but row 7, and the log line has the code of the finding.
- The LAN packet that leaves `TestUnnamedTunnelThatIsUp` is asked in the new test, and the test judge has seen the move.
- The far end chooses the prefix in the log line and in the finding. Ze prints the parsed prefix, and never its bytes. New Child SAs without end give one line for each tunnel that comes up, and no more.

## Known Limitations
- A tunnel whose named networks the far end narrows to one prefix on both sides drops its LAN traffic also after phase 3. Ze reports it (AC-4). An operator cures it with narrower networks.

## RFC Documentation (Scope: protocol)
- RFC 4301 Section 5.1, step 3a: a tunnel that names its networks, or has `vti bind`, protects what the LAN sends into it (`all-traffic-of-a-lan`, `all-traffic-of-a-lan-vti`).
- Section 5.2, steps 3b and 4: a clear packet that looks like one of the tunnel is dropped, and one that the tunnel brought reaches the LAN (`TestTunnelForEveryAddress`, `TestAllTrafficOfALANThroughATunnel`).

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] No open journal row belongs to this spec. Every A-N confirmed or broken
- [ ] The targeted tests pass: `./le test unit pkg path ./internal/component/ike/engine/`, the packet tests as root on Ze's kernel, `./le test functional ipsec`, and the two scenarios
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, and land the two commits
