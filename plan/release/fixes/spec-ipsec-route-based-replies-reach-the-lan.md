# Spec: ipsec-route-based-replies-reach-the-lan

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P0 |
| Subsystem | ipsec |
| Release reason | On Linux, under `unmatched discard` (the default), no connection of a LAN host through a route-based tunnel works. The guide and the website show such a tunnel and do not say so |
| RFC gaps | RFC4301-5.2-2 |
| Depends | - |
| Split from | `spec-ipsec-tunnel-for-every-address-drops-the-lan` (its A-4, "or there is a second defect") |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** A tunnel with `vti bind` is up on the Linux kernel, under `unmatched discard`. A LAN host sends into it, and the packet is carried. The answer comes back through the tunnel, Ze decrypts it, and drops it on the way to the LAN. Ze's own traffic works both ways. Under `unmatched bypass` everything works.

**The cause.** Linux asks for a verdict on a forwarded packet twice, in FWD and then in OUT. The packet that the tunnel brought passes FWD in the SPD of its XFRM interface. Its OUT lookup is at `if_id` 0, because it leaves through the LAN interface. A policy-based tunnel has a delivery entry there. `appendChildDeliveryPolicies` leaves it out for a Child SA with an `if_id`, and no other entry takes its place. So the packet meets the final entry.

**Goal.** What a route-based tunnel brings for a host of the LAN reaches it, under both values of `unmatched`, in IPv4 and IPv6. Nothing else gets a way out: no clear packet from the WAN, no packet of Ze itself, and no packet for a tunnel that is down.

### What was measured

On Ze's kernel 7.4 on 2 January 2027, with `TestAllTrafficOfALANThroughATunnel` (`engine`), IPv4, `0.0.0.0/0` twice and a default route into the XFRM interface. The LAN is 10.2.0.0/16, and 10.1.0.5 is behind the tunnel.

| Packet | `discard` | `bypass` | `discard`, a `bypass` for LAN to LAN, and one `direction out` from every address to the LAN |
|--------|-----------|----------|---------|
| A LAN host into the tunnel | Carried | Carried | Carried |
| Brought by the tunnel, for a LAN host | **Dropped**, `XfrmOutPolBlock` +1 | On the LAN | On the LAN |
| Ze to and from a host behind the tunnel | Carried | Carried | Carried |
| From the WAN in the clear, source 10.1.0.5, to a LAN host | Dropped in FWD, `XfrmInNoPols` +1 | On the LAN | **On the LAN** |
| Ze to a LAN host in the clear | Dropped | On the LAN | On the LAN, because the operator asked for it |

With the `bypass` for LAN to LAN alone, the second row stays dropped. IPv6 is the same (`TestMarkedTunnelPacketsReachTheLAN`, step 1). Two tunnels and named networks are read and not run: no delivery entry is made for any selector.

### The repair, measured by hand

`TestMarkedTunnelPacketsReachTheLAN` puts the mark and the entry into the kernel itself, under `discard`, with the tunnel up. IPv4 and IPv6 gave the same answers on 2 January 2027. The mark was 0x20000 under the mask 0x20000.

| What is in the kernel | Brought by the tunnel, for a LAN host | Other packets |
|-----------------------|---------------------------------------|---------------|
| The mark on the inbound SA, and no entry | Dropped, `XfrmOutPolBlock` +1 | |
| The mark, and the entry with the mark, the LAN network and the LAN interface | **On the LAN**, with one hop less and no other change. It had the mark at prerouting, forward and postrouting | The forged packet: dropped in FWD, `XfrmInNoPols` +1. Ze to a LAN host: dropped, `XfrmOutPolBlock` +1. A LAN host into the tunnel, and the tunnel to Ze: carried |
| The same, and a routing rule that sends the marked packet out of the WAN | Dropped, `XfrmOutPolBlock` +1 | The tunnel to the Internet: dropped |
| The same rule, and the entry names no interface | **In the clear on the WAN** | The tunnel to the Internet: dropped |
| The entry, and no mark on the SA | Dropped | |
| A rekeyed SA, before and after it gets the mark | Dropped, and then on the LAN | |
| The marked SA after `XFRM_MSG_MIGRATE_STATE` | On the LAN. The kernel lists the mark | |

So the entry needs all three: the mark, the network and the interface.

### Is it a promise?

It is a broken promise, and not a need that the guide forgot to name.

| Place | What it says | Verdict |
|-------|--------------|---------|
| `docs/guide/ipsec.md`, "Route-based tunnels under `discard`" | Ze installs entries so that the final entry does not drop the traffic of the interface. Nothing about what comes out of it for the LAN, and no word that a `bypass` is needed | Broken: the entries exist so that such tunnels work under `discard` |
| The same guide, "The catch-all entry" | The negotiated tunnels "stay open". A `bypass` is for a flow "that must still cross in the clear" | The answer did not cross in the clear |
| `website/use-cases/site-to-site-vpn/index.md` | `vti bind`, 10.78.1.0/24 to 10.78.2.0/24, and no `unmatched` leaf | Broken: two offices that do not reach each other |
| `docs/guide/migrating-from-vyos.md` | `vti bind`, `0.0.0.0/0` and `::/0` twice. It does not name `unmatched` | Broken for an operator who writes `discard` |
| `test/interop-topology/cpe/ze-cpe.conf`, `demos/terminal/topics/ipsec/`, `demos/terminal/showcase-lab/` | `unmatched bypass` | They work, and so showed nothing |
| The strongSwan scenarios `vti-unmatched-discard-interface-spd`, `vti-ipv6-tunnel-source-no-cleartext-leak`, `ike-padded-probe-strongswan`, `mtu-tunnel-sizing-strongswan` | `unmatched discard` | They send packets of Ze itself, so none could show it |

### What an operator can write today

| Configuration | The answers | What it costs |
|---------------|-------------|---------------|
| `unmatched bypass` | Arrive. Measured | The router is open in the clear, and the forged packet arrives |
| `discard`, and the `bypass` `direction out` | Arrive. Measured | The forged packet arrives: `spdTransitPolicies` gives the `bypass` a gate in FWD, which admits it |
| The same, and a firewall rule on the forward hook that drops what enters by the WAN for the LAN | Arrive. Measured in IPv4 and IPv6 (`TestWorkaroundsForTheAnswersToTheLAN`). The rule was written with the nftables library, and not with the firewall of Ze | The forged packet is dropped. Three entries have to be right together, and a wrong one opens the LAN |

The guide, the website use case and the VyOS page name the first one since ed0888c283, with the defect. The third stays out of the guide, because the repair is the next thing to build.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
  → Constraint: a backend that cannot apply a configuration exactly refuses it, and never approximates.
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - "Tunnel traffic goes through the tunnel or is dropped"
  → Constraint: a packet that one tunnel brings for a route-based one that is down is dropped today under `discard`, by the final entry alone. An entry that passes every packet out of a tunnel would send it out of the WAN.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` - Facts, the delivery entry, "The holds", "Transit traffic"
  → Constraint: the delivery rank is behind each hold, each exemption and each operator entry. An entry in FWD beside the one in OUT is what lets the forged packet in, so this design adds none.
- [ ] `docs/architecture/iface/management.md` - Facts on packet marks
  → Constraint: Linux keeps the mark of the inner packet of IPsec inside one network namespace, and an SA can set one. The Facts of `ipsec-8` of 2027-01-02 have it run.
- [ ] `docs/architecture/policyroute/policy-routing.md` - "A mark ends when its packet comes back in", "Reserved ranges by construction", and `internal/core/iprule/marks.go`
  → Constraint: one list has each mark of Ze, and the firewall, the routing rules and WireGuard refuse them for others. A policy route sets the whole 32 bits at prerouting, which takes another mark away (Facts of `ipsec-8`, 2026-12-14). The chain `arrival` finds a mark of policy routing by its high 16 bits, so one more bit there hides it.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md`, and RFC 4301 Section 5.2
  → Constraint: after the selector check the packet "should be forwarded to the destination host". When forwarding sends it across the IPsec boundary again, "the packet MUST be matched against an SPD-O entry". So it reaches the LAN with no entry of the operator, and the WAN only with one.

**Key insights:**
- A clear packet is refused in FWD before the OUT lookup, as long as nothing is added in FWD. The OUT entry has to keep out two others: what Ze itself sends, which has no FWD check, and a packet for a tunnel that is down. A mark answers the first, and the destination with its interface the second.

## Current Behavior (MANDATORY)

**Source files read:** (on 2 January 2027)
- [ ] `internal/component/ike/engine/child.go` - `appendChildDeliveryPolicies` returns at once when the `if_id` is not 0
- [ ] `internal/component/ike/engine/unmatched_xfrm_interface.go` - `planXFRMInterfaceEntries` makes the entries of each bound interface from the configuration and the addresses. `followXFRMInterfaces` makes them again after an event
- [ ] `internal/component/ike/engine/dynamic_wan.go` - `startAddressWorker` takes the address events of every interface, and `EventCreated`. `followAddress` ends with `followXFRMInterfaces`
- [ ] `internal/component/ike/engine/source_guard.go` - keeps the tunnel's own IPv6 address inside its tunnel, at postrouting. It knows no LAN
- [ ] `internal/component/ike/engine/spd_policy.go` - `spdTransitPolicies` gives an operator `bypass` a gate in FWD
- [ ] `internal/component/ike/engine/spd_left.go` - `spdSelector` has the interface index and no mark
- [ ] `internal/component/ike/dataplane/dataplane.go`, `internal/component/ike/dataplane/xfrm_linux.go` - a policy can have an interface index. Neither an SA nor a policy of Ze has a mark. The vendored netlink library writes both
- [ ] `internal/plugins/policyroute/translate.go` - sets and compares a mark with the mask 0xFFFFFFFF

The netlink library needs no patch. It writes and reads both marks, and each is a `XfrmMark`, a value and a mask:

| Field of the library | What it is |
|----------------------|------------|
| `XfrmState.OutputMark` | The mark that the SA sets on what it decrypts. A mask of every bit is read back as 0. The one here is a single bit, so it is read back as written |
| `XfrmPolicy.Mark` | The mark that a policy compares. An add, an update and a delete each carry it, and it is part of the identity of the policy |

`xfrmStateMigrationRequest` names no mark, and the kernel keeps the one of the SA. So a move needs no change.

### Who uses packet marks today

The repair adds one bit to the mark of each packet out of a route-based tunnel. This is what that bit meets, read in the code.

| User | What goes wrong with no care | What the repair does |
|------|------------------------------|----------------------|
| A policy route that steers what the tunnel brought (`steer`, `buildActions`) | It sets the whole mark and takes the bit away, and the answer is dropped. Seen on Linux 7.3 (Facts of `ipsec-8`, 2026-12-14) | The action leaves the bit as it is |
| The routing rule of that policy | It compares the whole mark, so the bit hides the mark of the policy, and the packet takes the main table with no word | The rule compares every bit but this one |
| The chain `arrival` of policy routing | It compares the high 16 bits, so the bit hides an old mark, and a packet that comes back in by a virtual device keeps its old route | The match passes over the bit. The chain clears the rest. The bit stays, because an SA brought the packet all the same |
| `mark-set` and the match `mark` of the operator's firewall | A `mark-set` of the whole mark takes the bit away. A match for a whole mark, such as `0x10`, finds no packet out of the tunnel any more | As for a policy route, and in the same two functions: `lowerSetMark` and `lowerMarkMatch` write the tables of both |
| `routing rule` of the operator, whose mask is the whole mark unless he writes one | It finds no packet out of the tunnel any more | As for a policy route: `Mark.Rule` writes both |
| The `mark` filter of a traffic class (`translateFilter`) | The same | The filter compares every bit but this one |
| The MPLS bypass, `0x5a000000` to `0x5a00ffff` | Nothing. RSVP-TE sets it on a socket of its own, and these marks do not have the bit | Nothing |
| The `fwmark` of WireGuard | A mark with the bit would let the outer packets of WireGuard pass the new entry | Refused, by the list of Ze's marks |
| `connection-mark-set`, `connection-mark` | Nothing: that is the mark of the connection, and no action of Ze copies it to the packet | Nothing |

The SA has the mark under both values of `unmatched`, because a commit can change that value while the tunnel runs. So an operator with marks would meet the first six rows under `bypass` too, where his tunnel works today. The care is therefore a part of the repair, and not a later one.

**The bit is 31, 0x80000000**, the highest one that no mark of Ze has. The measurement used bit 17, and the kernel treats all bits alike. The guides and the tests show bit 17 as the free bit to use, and that stays right.

**Behavior to preserve:**
- Each entry of today and its rank, and every other row of the measured table.
- Policy-based tunnels, transport mode and VPP.
- What Ze itself sends to the LAN in the clear under `discard` is dropped, unless the operator passes it.

**Behavior to change:**
- The second row of the measured table under `discard`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The entries of a bound XFRM interface | `planXFRMInterfaceEntries` in `internal/component/ike/engine/unmatched_xfrm_interface.go` | Plans, installs, follows and removes entries with an interface index | Extends: one more role in the same plan, order, ledger, retry and doctor check |
| The address worker | `startAddressWorker`, `followAddress` in `internal/component/ike/engine/dynamic_wan.go` | Runs that plan again at each address event | Used as it is |
| The marks of Ze | `ZeMarkRanges`, `ReservedMark`, `FreeMarkBits` in `internal/core/iprule/marks.go` | The one list of reserved marks, and who may use the others | Extends: one bit. A range says which whole marks are taken, and a bit is taken in every mark, so the list gains the bit beside the ranges. `ReservedMark` then refuses each value that has it, whatever the other bits are |
| The writers of a mark action, a mark match and a mark rule | `lowerSetMark`, `lowerMarkMatch` in `internal/plugins/firewall/nft/lower_linux.go`, `Mark.Rule` in `internal/core/iprule/iprule_linux.go`, `translateFilter` in `internal/plugins/traffic/netlink/translate_linux.go` | Write the mask that they are given | Extends: one function of `internal/core/iprule` takes the bit out of a mask, and each of them asks it. No caller has to know the bit |
| The rules of an earlier policy route | `policyIPRule` in `internal/plugins/policyroute/rules_linux.go` | Finds its rules by what `Mark.Rule` would write, and compares them with the wanted ones | Extends: both sides have the mask that the kernel has. Else each commit writes each rule again |
| The delivery entry | `appendChildDeliveryPolicy` in `internal/component/ike/engine/child.go` | Lets out what a policy-based tunnel brought, by the inbound selectors | Does not apply as it is: with `0.0.0.0/0` twice it would pass everything. Its rank is used |
| The holds | `tunnelHolds` in `internal/component/ike/engine/tunnel_hold.go` | Drop the traffic of a policy-based tunnel that is down | Used as they are: they stand before the new entry |
| An operator `bypass` | `spdTransitPolicies` in `internal/component/ike/engine/spd_policy.go` | Passes a flow in FWD and OUT | Does not apply: the gate in FWD admits the forged packet |
| The source guard | `internal/component/ike/engine/source_guard.go` | Drops at postrouting | Does not apply: the answer is dropped before that |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/iface/management.md` | Facts | beyond the derivation | "Linux v6.12 and v7.3 keep the mark of a packet that a virtual device passes back into the receive path of the same network namespace: over a veth pair, from a bridge, a macvlan, a VRF device or the loopback device, and for the inner packet of a GRE, IPIP, IPv6 or VXLAN tunnel or of IPsec. The mark goes when the packet crosses to another network namespace, and always when it leaves a WireGuard interface." | agrees | The mark of the SA is there at the OUT lookup, as the next row shows |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | beyond the derivation | "On Linux 7.4 an inbound ESP SA with an if_id can set a mark (`XFRMA_SET_MARK`) on each packet that it decrypts. The packet keeps it through the XFRM interface, at prerouting, at forward and at postrouting, and its OUT lookup at if_id 0 compares it with the mark of a policy (`XFRMA_MARK`). So a policy with that mark passes what the tunnel brought, and passes no packet without the mark." | agrees | This is the repair (A-1) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | beyond the derivation | "In the OUT lookup of a forwarded packet, Linux 7.4 compares the interface index of a policy with the interface on which the packet leaves, in IPv4 and in IPv6. A policy to the network of a LAN that names no interface also passes a packet for that network that a routing rule sends out of the WAN. With the index of the LAN interface it does not." | agrees | So each entry names its interface (A-2) |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | beyond the derivation | "On Linux 7.4 `XFRM_MSG_MIGRATE_STATE` keeps the mark that an ESP SA sets, although the request names no mark. An SA that takes the place of another one in a rekey sets no mark unless its own install names one." | agrees | The move needs no change, and each install of an inbound SA names the mark (A-3) |
| `docs/architecture/policyroute/policy-routing.md` | A mark ends when its packet comes back in | `internal/plugins/policyroute` | "That chain sets the mark to 0, and the policies of the arriving interface judge the packet afresh." | departs | The chain sets every bit but that of IPsec to 0. The policies judge the packet afresh as before, because none of them reads the bit |
| `docs/architecture/policyroute/policy-routing.md` | Reserved ranges by construction | `internal/core/iprule` | "also declares two ranges of packet marks" | departs | It declares one bit beside them |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | The holds | `internal/component/ike/engine` | "Every hold has one fixed rank, and so has every delivery entry." | agrees | The new entry has the rank of a delivery entry |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | The entry passes what came out of a tunnel, onto the network of a LAN interface. A packet for a tunnel that is down has another destination |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | derived | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Not touched |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC4301-5.2-2] [MUST] Then match the packet against the inbound selectors identified by the SAD entry to verify that the received packet is appropriate for the SA via which it was received. (§5.2)" | agrees | FWD does this before, and is not changed. The mark says through which door the packet came |
| `docs/architecture/core-design.md` | Design decisions | derived | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it." | agrees | As the row of the engine page |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts." | agrees | A refused entry is reported, and the start goes on |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Not touched |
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
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze never starts with a policy route" | agrees | A policy route takes the same table as before |
| `docs/architecture/core-design.md` | Design decisions | derived | "rows above stand with the earlier-configuration start path" | agrees | Not touched |
| `docs/architecture/core-design.md` | Design decisions | derived | "By default a long-lived stale route" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | The scenario names the capabilities of its siblings |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race" | agrees | Not touched |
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
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | derived | "rule must declare an explicit disposition" | agrees | A rule says what it says today |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | derived | "then remove order from policy route once insert is done" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "with an address group: a list fed by DNS names" | agrees | Not touched |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Move the bounded change log for sourced address groups" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | The mark comes from the SA and not from an nftables set, and replaces no policy. What that investigation found about a policy route is answered by AC-7 |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When Ze cannot tell what the operator meant" | agrees | Ze does not guess which network is behind a second router (C-1) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is Ze's one named list of addresses and prefixes" | agrees | The leaf of C-1 (a) takes an `@group` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes |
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
| `docs/architecture/api/commands.md` | Design decisions | derived | "The pipe wins: a command path names the subject and stops" | agrees | No command changes its grammar |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the command before it." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a record holding scalar keys beside a nested list renders" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "and `show bgp family` are retired into" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Interface admin state" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree." | agrees | The mark is a field of the entry that is listed today |
| `docs/architecture/api/commands.md` | Design decisions | derived | "are standard pipe commands across subjects." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "fits the terminal horizontally." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "field names across all five" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "keys declares one default selector" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the type of the key's value, and has its default key" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "key has the BGP address family as its type" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is an IP form and only an IP form" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "is pre-processing: it narrows the command's own data" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the peer rows themselves, a list" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "answers the BGP summary as the summary command" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "takes the Junos" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A transition row of" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every operational JSON key and every displayed CLI table heading" | agrees | The new field is `mark` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "On `show bgp peer`, the default key is `name`." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "we also want to be able to filter per the destination ip" | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "selects peers in remote AS 65001." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "selects a configured name only." | agrees | Not touched |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A named commit holds announcements through its own action" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The configuration of a peer with `vti bind`, and an address event of any interface.
- An ESP packet of a Child SA with an `if_id`.

### Transformation Path
1. `installChildDataplane` gives the inbound SA of a Child SA with an `if_id` the mark "brought by a tunnel". The kernel puts it on each packet that this SA decrypts.
2. `planXFRMInterfaceEntries` reads the networks of each LAN interface, when a peer has `vti bind` and the final entry discards. For each network it plans one OUT entry at `if_id` 0: from every address, to that network, out of that interface, with the mark.
3. The decrypted packet passes FWD at the `if_id` of its interface, as today. Its OUT lookup passes the tunnels, the operator entries, the exemptions and the holds, and then meets the new entry.
4. `followAddress` plans again when an address comes or goes, or an interface is created.

**A LAN interface** is one that has an address, apart from: an interface of `vti bind`, the loopback device, and each interface that a tunnel runs over (the one of `vpn ipsec interface`, and the one that has the `local-address` in use). Link-local networks are left out.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ dataplane | A mark in `SAParams` and in `SPParams` | No |
| Engine ↔ interfaces, policy routing and firewall | The listing of every interface in `internal/component/iface`, and the list of Ze's marks | No |

### Changed-Wire Census

**Search evidence:** searched `OutputMark`, `SetMark`, `XFRMA_SET_MARK` and `XFRMA_MARK` in `internal/component/ike` and `vendor/github.com/vishvananda/netlink` on 2027-01-02, and `ReservedMark` and `ZeMarkRanges` in `internal`. Positive control: `xfrmStateFromParams` writes the `if_id`, and `xfrm_migrate_linux.go` reads it back. No IKE or ESP byte changes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Netlink SA, the mark that it sets | writer | `internal/component/ike/dataplane/xfrm_linux.go`, `xfrmStateFromParams` | It sets none today | Changes: inbound SAs with an `if_id` alone |
| Netlink SA, the mark that it sets | reader | `internal/component/ike/dataplane/xfrm_migrate_linux.go` | It refuses a state with `XFRMA_MARK`, the lookup mark, and ignores the one that an SA sets | Preserved. The kernel keeps the mark over a move (A-3) |
| The mask of a packet mark in a routing rule, an nftables expression and an `fw` filter | writer | `Mark.Rule` in `internal/core/iprule/iprule_linux.go`, `lowerSetMark` and `lowerMarkMatch` in `internal/plugins/firewall/nft/lower_linux.go`, `translateFilter` in `internal/plugins/traffic/netlink/translate_linux.go` | They write the mask that they are given | Changes: bit 31 is out of each mask |
| The mask of a packet mark in a routing rule, an nftables expression and an `fw` filter | reader | `policyIPRule` in `internal/plugins/policyroute/rules_linux.go` | It takes a rule as its own when `Mark.Rule` would write the same, and the install compares it with the wanted ones | Changes: both sides have the mask that the kernel has |
| Netlink policy, the mark that it matches | writer | `internal/component/ike/dataplane/xfrm_linux.go`, `xfrmPolicyFromParams` | It sets none today | Changes: the new entry alone |
| Netlink policy, the mark that it matches | reader | `internal/component/ike/dataplane/xfrm_linux.go`, `policyInfoFromKernel`, and the takeover of old rules | They compare the selector, the direction and the `if_id` | Changes: the mark joins the identity, in the listing, the ledger and the takeover |

### Integration Points
- `xfrmInterfaceRoleOrder`: the new role goes in last and comes out first.
- `releaseSPD` and `leaveSPD` take the entries of the XFRM interfaces out at each exit, and so these. The SAs go too, so nothing has the mark then.
- No new worker, timer or table. Policy routing and IPsec share the list of marks in `internal/core/iprule` and nothing else, and the firewall, the routing rules and WireGuard read that list (`ReservedMark`).

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The kernel takes an inbound SA with an `if_id` and a mark to set. The decrypted packet keeps the mark through the XFRM interface, and the OUT lookup of the forwarded packet compares it | Facts of `ipsec-8`, 2027-01-02 | - | `TestMarkedTunnelPacketsReachTheLAN`, steps 1 to 3 and 6, IPv4 and IPv6 | confirmed |
| A-2 | A forwarded IPv6 packet has its outgoing interface in the OUT lookup, as IPv4 has | The same | - | The same test, steps 4 and 5 | confirmed |
| A-3 | The mark outlives a move of the SA by MOBIKE. A rekeyed SA has it when its own install sets it | The same | - | The same test, steps 7 to 9. The move is a request of `xfrmStateMigrationRequest`, and no IKE exchange. AC-10 asks it with one | confirmed |
| A-4 | The mark changes no other policy of Ze, because none compares one. The packet passed IN for Ze itself, and FWD and OUT for the LAN, with the mark on it. What goes on into a second tunnel was not run, and maybe its outer packet keeps the bit. No routing rule of Ze reads the bit, and Linux looks up no outer packet in the SPD | The masks of "Who uses packet marks today" | Packets between two tunnels are lost | `TestTwoRouteBasedTunnels` (AC-6), the first test of phase 2 to be run | unvalidated |
| A-5 | The `fw` filter of traffic control takes a mask without bit 31, and then finds a packet that has the bit | Read in the library alone (`FwFilter.Mask`) | The commit refuses a `mark` filter beside a peer with `vti bind` | `TestMarksOfTheOperatorAndATunnel` (AC-11) | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Another program sets the whole mark of a packet out of the tunnel, and the answer is dropped | `XfrmOutPolBlock` rises | It drops and does not leak. The guide names the bit. No part of Ze does it (AC-7, AC-11) |
| R-2 | Another program sets the bit on a clear packet | None | FWD refuses a forwarded one. What Ze itself sends could then reach the LAN, and no other network |
| R-5 | A later producer in Ze writes a mark by a way of its own, and takes the bit away | AC-1 is red beside it | The function that takes the bit out of a mask stands beside the list of marks, and the page "Reserved ranges by construction" says that each writer asks it |
| R-3 | An address comes, and the worker has not run yet | An answer is dropped for a moment | It drops. The entry of an address that went matches no packet that leaves there |
| R-4 | The kernel refuses the entry | `ze doctor` | As for an exemption: an error in the log, `doctor-ipsec-spd-exemption-missing`, and a new try at the next event |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An SA that the kernel refuses keeps a route-based tunnel down. A mark that is lost leaves the defect as it is |
| How is it reverted? | One commit |
| Who else touches this path? | `spec-ipsec-tunnel-for-every-address-drops-the-lan`: its F-2 is this tunnel, its A-4 is broken, and its AC-2 waits for phase 2 here. The second of the two specs to land adds the route-based way to the message and the guide of the other. `spec-ipsec-stop-and-route-based-tunnels`: its `down-action` and `remote-network` decide what happens when a route is withdrawn. This spec waits for neither, and sends nothing out of the WAN meanwhile |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A daemon with `vti bind`, `unmatched discard` and an address on a LAN interface, and `show vpn ipsec dataplane policy` | → | `planXFRMInterfaceEntries` | `test/ipsec/ipsec-route-based-delivery.ci` |
| A packet that a route-based tunnel brings for a LAN host | → | `installChildDataplane` and the entry | `TestAllTrafficOfALANThroughATunnel` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A route-based tunnel with `0.0.0.0/0` twice is up, `unmatched discard`, IPv4. A LAN host opens a connection to a host behind it | Both directions arrive, without a `bypass` | Ze's own packets to the LAN stay dropped until the operator passes them, as the guide says |
| AC-2 | The same with `::/0` twice, and the `bypass` for ICMPv6 of the guide, which Ze needs to find its IPv6 neighbours | Both directions arrive | What that `bypass` names, because the operator wrote it |
| AC-3 | AC-1 and AC-2 under `unmatched bypass`, and with named networks under both values | Both directions arrive | Under `bypass` a clear packet passes too: the operator chose it |
| AC-4 | The tunnel is up, `discard`. From the WAN comes a clear packet with a source behind the tunnel, for a LAN host. Then the same packet comes through the tunnel | The first is dropped and `XfrmInNoPols` rises by 1. The second is on the LAN | None in the clear: nobody asked for one |
| AC-5 | The tunnel goes down and comes back, `discard` | Before and after, AC-1. Between, the packet of the LAN host and the clear one of AC-4 are dropped, and neither is on the WAN | IKE, which brings the tunnel back |
| AC-6 | Two route-based tunnels, `discard`. The first brings a packet for a LAN host, and one for a network behind the second. The second is up, and then down with its route withdrawn and a default route over the WAN | The LAN host gets its packet throughout. The other packet goes into the second tunnel while it is up, and is dropped while it is down | With a policy-based second tunnel its hold drops it in the same way |
| AC-7 | A policy route steers what enters by the XFRM interface, and the packet is for a LAN host | It takes the table of the policy and arrives. A second commit that changes no policy writes no routing rule | None |
| AC-8 | The LAN address moves from 10.2.0.254/16 to 10.3.0.254/16 while the tunnel is up, and later an interface `guests` is created with 10.4.0.1/24 | Answers for hosts of 10.3.0.0/16 and then of 10.4.0.0/24 arrive, without a commit. The entry for 10.2.0.0/16 is gone | Answers are dropped until the worker ran |
| AC-9 | The tunnel brings a packet for an address of the Internet, and the default route is over the WAN | Dropped under `discard`, and carried with a `bypass` of the operator for it | RFC 4301 Section 5.2 asks for an entry when a packet crosses the boundary again |
| AC-10 | A rekey, a MOBIKE move, a planned restart and a stop | After each of the first three, AC-1. After the stop, `ip xfrm policy` and `ip xfrm state` list none of this | The other rules that an exit leaves, as their specs decide |
| AC-11 | The operator has a term `mark-set 0x10`, a term that matches `mark 0x10`, a `routing rule` with `mark 0x10` and no `mark-mask`, and a traffic class with the filter `mark 0x10`. The tunnel brings a packet for a LAN host that the first term names | Each of them finds the packet, as it finds one that no tunnel brought, and the packet arrives. `show` prints each mark as it is written, with no mask | None |
| AC-12 | A commit and `ze config validate` with the mark `0x80000010` in a `mark-set`, in a `routing rule`, and in the `fwmark` of WireGuard | Each is refused. The message says that the bit belongs to IPsec, and names a mark to use. `0x20010/0x200ff` is accepted as today | A VPP firewall, which has no such mark |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestAllTrafficOfALANThroughATunnel` (`engine`, integration): the row "brought by the tunnel, for a LAN host" of "route-based" and of "route-based, with the bypass for the LAN", under `unmatched discard` | AC-1, AC-4 | exist, and both are red |
| The same test, IPv6 and named networks | AC-2, AC-3 | |
| `TestRouteBasedDeliveryEntries` (`engine`) | Which interfaces and networks get an entry: LAN, WAN, loopback, XFRM, link-local, two addresses, none under `bypass` | |
| `TestRouteBasedDeliveryFollowsTheLAN` (`engine`) | AC-8 | |
| `TestTwoRouteBasedTunnels` (`engine`, integration) | AC-5, AC-6, AC-9, A-4 | |
| `TestMarkedTunnelPacketsReachTheLAN`, `TestWorkaroundsForTheAnswersToTheLAN` (`engine`, integration) | What the kernel does, without the repair: A-1 to A-3. When the repair is in, its step 1 no longer holds, so its lab takes the mark and the entry of Ze out first | exist, green |
| `TestMOBIKEKeepsTheTunnelMark` (`dataplane`, integration) | AC-10 | |
| `TestPolicyRouteKeepsTheTunnelMark`, `TestMarksOfTheOperatorAndATunnel` (`engine`, integration) | AC-7, AC-11, A-5 | |
| `TestReservedMark`, `TestFreeMarkBits` (`iprule`), `TestMarkSetRefusedInZeRanges` (`firewall`), and one row each in the tests of the routing rules and of WireGuard | AC-12 | exist, new rows |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-route-based-delivery` | `test/ipsec/ipsec-route-based-delivery.ci` | The entry is listed with its interface and network, follows an address, and goes with the last peer that has `vti bind` | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `vti-lan-behind-ze` | `test/interop-ipsec/scenarios/` | strongSwan | AC-1 and AC-2 with TCP, and a rekey. Red with the mark taken off the SA. It is the scenario `all-traffic-of-a-lan-vti` of the sibling spec, which then needs none of its own | |

## Subsystems changed
- `internal/component/ike/engine` - the new role in the plan of the XFRM interfaces, and the mark of the inbound SA
- `internal/component/ike/dataplane` - a mark in an SA and in a policy, in its identity, the listing and the takeover
- `internal/core/iprule` - the bit of IPsec in the list of Ze's marks, and the function that takes it out of a mask
- `internal/plugins/policyroute` - compares its rules with that mask
- `internal/plugins/firewall/nft` - takes the bit out of the mask of each mark action and match
- `internal/plugins/traffic/netlink` - takes the bit out of the mask of a `mark` filter

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema, constraints, validators, editor autocomplete, env var | No | No setting. C-1 (a) would add one |
| CLI commands, grammar, pipes, RPC, BGP family | No | `show vpn ipsec dataplane policy` lists the entry as it lists the others, with its mark |
| Doctor check for runtime dependencies, Prometheus metrics | No | No new dependency: XFRM is checked today. The kernel counts the drop |
| Doctor code per problem class | Yes | A refused entry is `doctor-ipsec-spd-exemption-missing`, at run time, with a text for this direction |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 to 5, 7, 8, 11, 13 to 15 | Feature level, syntax, command, API, plugin, wire, SDK, comparison, route metadata, counters, inventory? | No | None changes: it restores what is claimed |
| 6, 17 | Has a user guide page, with examples? | Yes | `docs/guide/ipsec.md`, `docs/guide/policy-routing.md` (the marks and the free bits) |
| 9, 10 | RFC behavior newly proven, test infrastructure changed? | Yes | `standards/rfc/short/rfc4301.md`, RFC4301-5.2-2. `docs/architecture/testing/interop.md`, the scenario |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (delivery, ranks), `docs/architecture/ike/ipsec-7-ikev2-engine.md` (a row for a route-based tunnel that is down), `docs/architecture/policyroute/policy-routing.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors` at each phase |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/xfrm-interfaces.md`, found with `grep -il "route-based\|xfrm" features/*.md` | Nothing wrong: it says to route the traffic through the interface. The interop row gains `vti-lan-behind-ze` | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md` | The "Known defect" and its `unmatched bypass` (ed0888c283) go. The table gains the third entry, and the section what goes to the WAN | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/migrating-from-vyos.md` | The row of `vti bind` loses the defect. It keeps `unmatched bypass` as what VyOS does | 2 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/firewall.md`, `docs/guide/policy-routing.md` | Bit 31 joins the marks that Ze keeps for itself, and leaves the lists of free bits | 2 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/site-to-site-vpn/index.md` | The sentence on the lost answers goes (ed0888c283). It gains what `unmatched discard` does to the router's own traffic | 2 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: `grep -i "route-based\|vti"` of `website/compare/nos/security.md` finds nothing | Nothing | - |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md` | Follows the guide | wiki sync |

## Design presentation

### What changes

A LAN behind a route-based tunnel works with the default of `unmatched`, and the operator writes nothing. The SA of the tunnel marks what it decrypts. For each network of the LAN Ze has one entry, which passes only a packet with that mark, for that network, out of that interface.

```text
ESP -> SA sets the mark -> XFRM interface -> FWD at its if_id (selectors checked, as today)
    -> OUT at if_id 0: tunnels, operator, exemptions, holds
         -> new: mark + LAN interface + its network -> LAN
         -> final entry: drop
```

### Before and after

1. This configuration, with the LAN interface at 10.2.0.254/16. Before: 10.2.0.2 opens a page of 10.1.0.5, and gets no answer. After: it works.

```text
interface { xfrm office-tunnel { if-id 7; } }
static { table default { route 10.1.0.0/16 { next { interface office-tunnel { } } } } }
vpn { ipsec {
    unmatched discard;
    site-to-site { peer head-office {
        vti { bind office-tunnel; }
        traffic-selector 1 { local { prefix 0.0.0.0/0; } remote { prefix 0.0.0.0/0; } }
    } }
} }
```

2. `show vpn ipsec dataplane policy` gains, for each network of the LAN, an `out` entry with the action `bypass`, the interface and the mark.

### Alternatives set aside

What each way lets out besides the answers, all under `discard`. "Down" is a packet that one tunnel brought for another one whose route was withdrawn, so that it follows the default route.

| Alternative | Why set aside |
|-------------|---------------|
| (a) The delivery entry of policy-based tunnels at `if_id` 0, with the selectors | `0.0.0.0/0` twice passes every packet of Ze itself to the Internet in the clear, and "down" |
| (b) The LAN interface alone, as the exemption has the XFRM interface. FWD has refused the forged packet | Ze's own IPv4 to the LAN passes. So does what it sends to a peer in transport mode on the LAN, which has no hold, while that SA is down. Ze's own IPv6 has no interface at its lookup and stays dropped, so the families differ |
| (c) The connected networks as destinations, with no mark and no interface | The same for Ze itself, in both families. When the LAN link is down, a packet for it takes the default route and leaves by the WAN |
| (d) The mark alone | No packet of Ze, and no forged one. But "down" passes, and a packet for a LAN whose link is down. Both leave by the WAN, where the RFC asks for an entry |
| (e) The routes that Ze knows, as destinations | It reaches networks behind a second router. But a route does not say on which side of the boundary it leaves, so a network learned over a second uplink passes. Each route change writes the SPD, and a full table is a million entries |
| (f) The networks that are routed into the XFRM interface, as sources | They say where the packet came from, which the mark says with proof. They do not narrow where it goes, and with a default route they are every address |
| (g) An nftables rule sets the mark at prerouting, and not the SA | The same effect, with one more table, its owner, an order beside policy routing, and a doctor check. It is the fallback of A-1 |
| (h) The guide tells the operator to write a `bypass` | It lets the forged packet in, and the default stays broken against RFC 4301 Section 5.2 |

**Chosen:** the mark of (d), with the networks of (c) and the interface of (b). It passes a packet out of an SA onto the network of its own destination, and nothing else. An address that comes, an interface that goes and a tunnel that is down all end in a drop. The entry belongs to no tunnel, so a second one adds none. The cost: a mark in two netlink messages and in the identity of a policy, one bit of Ze's marks, a change in policy routing, and one entry for each network of the LAN. A network behind a second router is not reached until C-1.

### Documents departed from

- `docs/architecture/policyroute/policy-routing.md`, "A mark ends when its packet comes back in". **Before:** "That chain sets the mark to 0, and the policies of the arriving interface judge the packet afresh." **After phase 2:** the chain sets every bit but that of IPsec to 0, and the policies judge the packet afresh, because none of them reads that bit.
- `docs/architecture/policyroute/policy-routing.md`, "Reserved ranges by construction". **Before:** `internal/core/iprule` "also declares two ranges of packet marks". **After phase 2:** it also declares one bit, 0x80000000, which Ze takes out of the mask of each mark that it writes or compares.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Your LAN has a second router, and 10.20.0.0/16 is behind it. The tunnel has `0.0.0.0/0` twice. Ze cannot tell that network from one of another tunnel that is down. How does the operator say it? It decides phase 3 alone | (a) recommended: a leaf beside `bind`, `local-network [ 10.20.0.0/16 ]`, the other half of the `remote-network` in C-3 of `spec-ipsec-stop-and-route-based-tunnels`. A commit refuses one that overlaps the networks of another tunnel; (b) no leaf: the `local prefix` of the `traffic-selector` counts when it is not every address. It needs a far end that accepts that, and a wide one such as 10.0.0.0/8 covers the networks of other tunnels | |

## Implementation Steps

1. **Phase: Measure.** Done on 2 January 2027. A-1, A-2 and A-3 hold in both families, and both workarounds do what the spec expected. No product code
2. **Phase: The repair.** The next thing to build. It waits for nothing. After it a LAN behind a route-based tunnel works under the default, with the networks that are on an interface of Ze. Size: large, in two commits that each stand alone
   - First the red tests: `ipsec-route-based-delivery.ci`, the two red rows of `TestAllTrafficOfALANThroughATunnel`, `TestTwoRouteBasedTunnels`, and the scenario
   - Commit A, the bit: the list of marks, the four writers, the refusals, and the two guides that list the marks. About eight files of code in six packages. An operator sees one thing: a mark with bit 31 is refused. AC-12, and the half of AC-7 about a second commit
   - Commit B, the mark and the entries: the dataplane, the plan of the XFRM interfaces, and the pages that name the defect. About eight files of code in `dataplane`, `engine` and the command that lists the policies. AC-1 to AC-11
   - Verify: AC-1 to AC-12, and the scenario. Without the mark on the SA AC-1 is red, without the network in the entry AC-9, without the interface the measured row of the routing rule, with an entry in FWD beside it AC-4, and with a whole mask in one writer AC-7 or AC-11
3. **Phase: Networks behind a second router.** Waits for C-1, and blocks nothing else. Its criteria are written then. Size: small for (a), one leaf that adds entries to the same plan. (b) is smaller still

### Critical Review Checklist
- Nothing is added in FWD at `if_id` 0, and no inbound SA at `if_id` 0 and no outbound SA has the mark. AC-4 is run in both families, with the tunnel up and down.
- The interface that a tunnel runs over is left out also after its address moved (`local-address auto`).
- Each comparison of two kernel entries compares the mark: the settlement after a restart, the ledger and `sudo ze ipsec hold remove`. The comment of `SPParams.Owner` says that nothing in Ze marks a packet, and is corrected.

## Known Limitations
- A LAN network behind a second router, and a LAN on the same interface as the WAN, until phase 3. Their answers are dropped, as today.
- A second uplink that no tunnel runs over counts as a LAN interface. Only a packet for a host of its own network passes there.

## RFC Documentation (Scope: protocol)
- RFC 4301 Section 5.2, last paragraph: "Ultimately, the packet should be forwarded to the destination host or process for disposition." It stands above the new entry, with the sentence on SPD-O for what goes to the WAN.

## Checklist

- [ ] C-1 answered before phase 3. Every A-N confirmed or broken
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] The targeted tests pass: `./le test unit pkg path ./internal/component/ike/...`, those of `iprule` and `policyroute`, the packet tests as root on Ze's kernel, `./le test functional ipsec`, and the scenario
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, and land the two commits
