# Operational Command Catalogue

Cross-vendor reference for operational CLI commands. The goal is to
track, per command, which vendors offer it, whether ze has it today,
and which backend work is needed to offer it. As backends mature
(nftables, VPP classifier, VPP FIB dump, neighbor dump, etc.),
commands move from `planned` to `shipped` without a fresh design pass.

This is a historical roadmap seed, not a user reference and not the current
cross-vendor migration surface. For what ze ships today, see
`docs/guide/command-reference.md`. For generated Ze-to-vendor lookup, use the
[website Command Equivalents page](https://ze-software.net/reference/command-equivalents/).
Code-tree readers can inspect the curated mapping in
[`website/data/command-equivalents.json`](https://github.com/ze-software/ze/blob/main/website/data/command-equivalents.json).
The native renderer joins it with the live command registry.
<!-- source: internal/le/site/equivalents.go -- renderCommandEquivalents -->
<!-- source: website/data/command-equivalents.json -- vendor mapping -->

## How to read this

### Legend -- ze status

| Marker | Meaning |
|--------|---------|
| shipped | Implemented on every backend required |
| partial | Implemented on some backends; others reject or miss variants |
| wired   | Handler and YANG exist; at least one backend rejects (exact-or-reject) |
| planned | Not yet started; on roadmap when listed backend lands |
| scope   | Out of scope for ze today (e.g., OSPF, cluster, PPPoE client) |

### Legend -- vendors

Column headers refer to: VyOS 1.5+ (the op-mode XML tree),
Junos (operational mode, any recent release), Nokia SR OS (classic CLI),
Arista EOS, FRR (for BGP comparison). An entry of `-` means the vendor
does not expose an equivalent command; `~` means it exists but in a
shape different enough that parity is not automatic.

### Legend -- backend requirements

| Tag | What ze needs |
|-----|---------------|
| nl | netlink read / write |
| nftables | nftables backend (already shipped) |
| vpp-if | GoVPP `sw_interface_*` (already shipped) |
| vpp-fib | GoVPP `ip_route_v2_dump` / `ip_route_add_del` |
| vpp-nbr | GoVPP `ip_neighbor_dump` |
| vpp-acl | GoVPP ACL/classifier plugin |
| vpp-stats | VPP stat segment |
| bgp | BGP reactor only; no OS dependency |
| config | Parsed YANG config only |
| process | Daemon process metadata |
| shell | `exec.Command` wrapping OS tool (ping, traceroute, tcpdump) |
| go | Computed in the ze process; no OS tool or kernel dependency |

### How to update

When a command lands on a new backend, update its row. When a new
command is requested, add a row in the appropriate section. Keep the
table alphabetised inside each section. New vendor columns MAY be
added if a reader needs them (Cisco IOS-XR, SONiC, OpenBSD relayd);
do it per-section, not globally.

## Naming convention

Ze commands are **domain-first, verb-second**. The domain (subsystem,
protocol, object) names itself; the verb says what to do with it. This
matches how operators think: "what am I working on, then what am I
doing to it."

| Form | Example | When to use |
|------|---------|-------------|
| `<domain> <verb>` | `request bgp rib inject`, `request commit start`, `request log level`, `show bgp rpki status` | State that belongs to a specific subsystem |
| `<domain> <selector> <verb>` | `peer <sel> teardown`, `peer <sel> pause` | Operations targeting one or more instances within a subsystem |
| `<domain> <verb> <object>` | `config rollback <n>` | Domain operations that produce or consume a named object |
| `show <what>` | `show bgp`, `show bgp peer list`, `show warnings`, `show errors`, `show interface`, `show version`, `show system memory` | Cross-domain read-only introspection |
| `request <what>` | `request wireguard keypair`, `request support archive` | Produce a new artifact from local state (keys, certs, bundles) |
| `<bare verb>` | `ping`, `traceroute`, `help` | Universal diagnostics / reserved verbs |

**Why this shape.** Domain-first keeps the completion tree shallow:
once you type `bgp`, the valid next tokens are exactly the verbs BGP
offers. Two verbs stay reserved at the root because every vendor uses
them and operators reach for them by muscle memory:

- `show` — universal read-only introspection. Groups by topic at the
  second position (`show system`, `show interface`, `show bgp`), which
  gives back the domain-first grouping one level down.
- `request` — universal "produce a new artifact" verb. Covers
  keypairs, certificate signing requests, tech-support archives,
  anything where the output is a new file or blob. Same as `show`,
  the second position is a topic (`request wireguard keypair`,
  `request support archive`).

Every other verb (`clear`, `reset`, `restart`, `flush`, `inject`,
`withdraw`, `archive`, `rollback`, `teardown`, `pause`, `resume`,
`commit`, `validate`, `fmt`) is second-position, after the domain.

**Rules:**

- The domain name is a subsystem (`bgp`, `peer`, `rib`, `commit`,
  `rpki`, `bmp`, `log`, `cache`, `healthcheck`, `metrics`,
  `wireguard`, `firewall`, `config`, ...). It is NOT a generic verb,
  EXCEPT for the two reserved root verbs (`show`, `request`).
- Verbs are lowercase, single-word when possible (`list`, `show`,
  `start`, `stop`, `inject`, `withdraw`, `teardown`, `pause`,
  `resume`, `flush`, `reset`, `archive`, `rollback`,
  `fmt`, `validate`).
- Selectors come between domain and verb when they target a single
  instance (`peer <addr> teardown`), not after the verb. This reads as
  "this peer, teardown."
- Reserved-verb forms (`show X`, `generate X`) are the only verb-first
  shapes. Everything else goes domain-first.
- Universal diagnostics (`ping`, `traceroute`, `help`, `command-list`)
  stay bare. They are not subsystem operations.

**Examples of conversion from vendor forms:**

| VyOS / Junos / Nokia | Ze form |
|----------------------|---------|
| `generate wireguard keypair` | `request wireguard keypair` |
| `reset ip bgp <addr>` | `peer <addr> teardown` |
| `clear ip bgp <addr> soft in` | `route-refresh <family>` (today) |
| `clear interfaces counters eth0` | `clear interface eth0 counters` (shipped; `clear` verb added 2026-04-18) |
| `show configuration` | `config dump` |
| `request security pki ...` | `pki <verb> ...` (planned) |

When adding a row to the catalogue, the Ze-command cell must follow
this shape. If a vendor command does not fit (rare), state the reason
in the Notes column.

---

## 1. BGP and Routing Policy

For the VyOS commands below, `<afi>` is `ipv4` or `ipv6`. In Ze, use
`ipv4/unicast` or `ipv6/unicast` for `<afi/safi>`. The family summary takes
`ipv4 unicast` or `ipv6 unicast` as two words. The notes describe the
information each Ze command returns. [VyOS BGP operations](https://docs.vyos.io/en/rolling/configuration/protocols/bgp.html#operation)

For `show bgp rib` route queries, append `| totals` after the route filters
to return a distinct destination count (`prefix-count`) and a matching path
count (`path-count`). Run the same query without `| totals` for the route
rows. For example, `show bgp rib | received | peer upstream | family ipv4/unicast | totals`
counts accepted routes for that peer and family.
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_totals.go -- countRouteDestinations -->

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| BGP summary (all families) | See the family summary below | `show bgp summary` | `show router bgp summary` | `show ip bgp summary` | `show ip bgp summary` | `show bgp \| summary` | partial | bgp | Router ID, local AS and a compact table of all configured peers. Peers show FSM state, Up/Down, the current Established timestamp when up, wire message totals and available distinct accepted/sent prefixes. The queue columns count waiting inbound updates after coalescing and waiting outbound work items, including synchronization entries. |
| BGP summary per family | `show bgp <afi> summary` | `show bgp summary family inet` | `show router bgp summary family ...` | `show bgp ipv4/ipv6 summary` | `show bgp ipv4/ipv6 summary` | `show bgp family <afi> <safi> \| summary` | partial | bgp | Includes down peers and configured peers that have yet to negotiate the family. Prefix totals use the selected family. Queue depths are peer-wide. RIB entries and table version describe the selected learned best-path store. A per-peer table version is unavailable. |
| Peer list brief | `show ip bgp neighbors` | `show bgp neighbor brief` | `show router bgp neighbor` | `show ip bgp neighbors` | `show bgp neighbors` | `show bgp peer list`, `monitor bgp` | shipped | bgp | The monitor refreshes the peer dashboard. |
| Peer detail | `show ip bgp neighbors <addr>` | `show bgp neighbor <addr> extensive` | `show router bgp neighbor <addr> detail` | `show ip bgp neighbors <addr>` | `show bgp neighbors <addr>` | `show bgp peer <sel> detail` | shipped | bgp | |
| Peer negotiated capabilities | ~ | included in detail | included in detail | `show ip bgp neighbors <addr> capabilities` | `show bgp neighbors <addr>` | `show bgp peer <sel> capabilities` | shipped | bgp | |
| Pre-policy routes per peer | `show bgp <afi> neighbors <addr> received-routes` | `show route receive-protocol bgp <addr>` | `show router bgp neighbor <addr> received-routes` | `show ip bgp neighbors <addr> received-routes` | `show bgp <afi> unicast neighbors <addr> received-routes` | `show bgp adj-rib-in pre-policy \| peer <peer> \| family <afi/safi>` | partial | bgp | Configure `bgp pre-policy-rib` for the peer and family. Shows original attributes, snapshot coverage and `selection-totals` (prefix and path counts after peer, family and exact-prefix filters). Presentation pipes may trim the displayed rows while retaining those totals. |
| Accepted routes per peer | `show bgp <afi> neighbors <addr> routes` | ~ | ~ | ~ | `show bgp <afi> unicast neighbors <addr> routes` | `show bgp rib \| received \| peer <peer> \| family <afi/safi>` | partial | bgp | Shows stored post-import paths, including paths ineligible for best-path selection. Append `\| totals` for distinct prefixes and paths. |
| Adj-RIB-Out per peer | `show bgp <afi> neighbors <addr> advertised-routes` | `show route advertising-protocol bgp <addr>` | `show router bgp neighbor <addr> advertised-routes` | `show ip bgp neighbors <addr> advertised-routes` | `show bgp <afi> unicast neighbors <addr> advertised-routes` | `show bgp rib \| advertised \| peer <peer> \| family <afi/safi>` | partial | bgp | Shows stored post-export paths. Append `\| totals` for distinct prefixes and paths. |
| BGP family routing table | `show bgp <afi>` | `show route protocol bgp` | `show router bgp routes` | `show ip bgp` | `show ip bgp` | `show bgp rib \| candidates \| family <afi/safi>` | partial | bgp | Includes accepted and locally originated paths. `show bgp rib best \| family <afi/safi>` shows selected learned paths. Append `\| totals` for distinct prefixes and paths. The candidate table still lacks router context, weight and several per-path status fields. |
| BGP route detail | `show bgp <afi> <address-or-prefix>` | `show route <prefix> protocol bgp` | `show router route-table <prefix>` | `show ip bgp <prefix>` | `show ip bgp <prefix>` | `show bgp rib \| family <afi/safi> \| detail <address-or-prefix>` | partial | bgp | Exact prefix or longest match for an address. Shows paths, learned selection reason, prefix-level advertised peers and positively attributed per-path advertisements. An attribute-change timestamp can differ from the last wire announcement. |
| BGP non-classful prefixes | `show bgp cidr-only` | ~ | ~ | ~ | `show bgp ipv4 unicast cidr-only` | `show bgp rib \| candidates \| family ipv4/unicast \| cidr-only` | partial | bgp | Selects IPv4 unicast prefixes with non-classful masks. Shares the candidate table's output coverage. |
| BGP named community list | `show bgp <afi> community-list <name>` | ~ | ~ | ~ | `show bgp <afi> unicast community-list <name>` | `show bgp rib \| candidates \| family <afi/safi> \| community-list <name>` | partial | bgp | Applies permit and deny rules from the configured named list to candidate paths. |
| BGP dampened paths | `show bgp <afi> dampening dampened-paths` | ~ | ~ | ~ | `show bgp <afi> unicast dampening dampened-paths` | - | scope | bgp | Ze excludes [BGP route-flap dampening](../architecture/bgp/interface-event-reactions.md#bgp-route-flap-dampening). |
| BGP flap statistics | `show bgp <afi> dampening flap-statistics` | ~ | ~ | ~ | `show bgp <afi> unicast dampening flap-statistics` | - | scope | bgp | Requires route-flap dampening. |
| BGP dampened routes per peer | `show bgp <afi> neighbors <addr> dampened-routes` | ~ | ~ | ~ | `show bgp <afi> unicast neighbors <addr> dampened-routes` | - | scope | bgp | Requires route-flap dampening. |
| BGP named AS-path list | `show bgp <afi> filter-list <name>` | ~ | ~ | ~ | `show bgp <afi> unicast filter-list <name>` | `show bgp rib \| candidates \| family <afi/safi> \| as-path-list <name>` | partial | bgp | Applies permit and deny rules from the configured named list to candidate paths. |
| BGP route-map / policy view | `show policy route-map` | `show policy <name>` | `show router policy <name>` | `show route-map <name>` | `show route-map <name>` | `show policy list`, `show policy chain peer <peer>` | partial | config+bgp | Lists filters and shows the chain applied to a peer. |
| BGP communities | `show bgp <afi> community <community>` | `show route community <community>` | `show router bgp community <community>` | `show ip bgp community <community>` | `show ip bgp community <community>` | `show bgp rib \| candidates \| family <afi/safi> \| community <community>` | partial | bgp | Matches one standard community on candidate paths. |
| BGP AS-path regular expression | `show bgp <afi> regexp <regex>` | `show route aspath-regex <regex>` | `show router bgp as-path-list` | `show ip bgp regexp <regex>` | `show ip bgp regexp <regex>` | `show bgp rib \| candidates \| family <afi/safi> \| regexp <regex>` | partial | bgp | Uses RE2 and accepts the BGP underscore ASN-boundary convention. The path used for matching is flattened. |
| BGP large-communities | - | `show route large-community` | ~ | `show ip bgp large-community` | `show ip bgp large-community` | | planned | bgp | |
| BGP memory / attr pool stats | - | `show bgp summary` (partial) | `show router bgp statistics` | ~ | `show bgp memory` | `show metrics pool`, `show bgp \| summary` | partial | bgp | Pool figures cover live and dead attribute slots and bytes and deduplication in the serving process. The summary separately reports bytes in peer and selected RIB records and allocated outgoing buffer backing storage. These measurements cover specific allocations. |
| BGP update groups | - | `show bgp group` | `show router bgp group` | `show ip bgp peer-group` | `show bgp peer-group` | | planned | bgp | |
| BGP graceful restart state | ~ | `show bgp neighbor` detail | `show router bgp graceful-restart` | `show ip bgp neighbors <addr>` detail | `show bgp neighbors <addr>` | inside `show bgp peer <sel> detail`, gr plugin | shipped | bgp | |
| BGP LLGR state | - | ~ | - | - | `show bgp ipv4 unicast` (long-lived) | bgp-gr plugin | shipped | bgp | |
| BGP soft reset per peer | `reset bgp <afi> <addr> soft [in-or-out]` | `clear bgp neighbor <addr> soft-inbound` | `clear router bgp neighbor <addr> soft-inbound` | `clear ip bgp <addr> soft in` | `clear bgp <afi> unicast <addr> soft` | Inbound `request peer <peer> refresh F`. Outbound `clear bgp rib out <peer> family <afi/safi>`. Run both for both directions. | partial | bgp | Requests Route Refresh or replays outbound routes. Retained inbound-policy reevaluation is unavailable. |
| BGP hard reset | `reset bgp <afi> <addr>` | `clear bgp neighbor <addr>` | `clear router bgp neighbor <addr>` | `clear ip bgp <addr>` | `clear ip bgp <addr>` | `request peer <peer> teardown 4` | shipped | bgp | Resets one whole BGP session with Administrative Reset. |
| BGP hard reset all | `reset bgp all` | ~ | ~ | ~ | `clear bgp *` | `request bgp reset all` | shipped | bgp | Explicitly targets all configured peers and reports an outcome per peer. |
| BGP hard reset external peers | `reset bgp <afi> external` | ~ | ~ | ~ | `clear bgp <afi> unicast external` | `request bgp reset external <afi> <safi>` | shipped | bgp | Selects configured external peers by family and resets their sessions. |
| BGP reset peer group | `reset bgp <afi> peer-group <group> [soft [in-or-out]]` | ~ | ~ | ~ | `clear bgp <afi> unicast peer-group <group> [soft [in-or-out]]` | `request bgp reset peer-group hard <group> <afi> <safi>`. For soft reset, use `request bgp reset peer-group soft in <group> <afi> <safi>`, with `out` or `both` as the other directions. | partial | bgp | Hard reset targets sessions. Soft reset requests refresh, replays outbound routes, or does both. Results identify outcomes per member. |
| BGP pause/resume peer | - | - | `tools perform router bgp neighbor ... enable/disable` | ~ | - | `request peer <sel> pause`, `request peer <sel> resume` | shipped | bgp | Ze-unique (flow control) |
| BGP inject route | ~ (conf-set only) | - | - | - | static + redist | `request bgp rib inject`, `send bgp ... update text` | shipped | bgp | Ze-unique (test tool) |
| BGP message inspection | - | `monitor traffic protocol bgp` | `debug router bgp peer ... events` | - | `debug bgp updates` | `show capture protocol bgp` | partial | bgp | Reads captured BGP messages. |
| BGP monitoring protocol (BMP) | ~ | ~ | `show router bmp` | `show bgp bmp` | `show bmp` | `show bmp sessions`, `show bmp peers`, `show bmp collectors`, `show bmp rib` | shipped | bgp | |
| BGP FlowSpec rules | - | `show firewall filter detail` | `show filter ip-filter` | - | `show bgp ipv4 flowspec detailed` | installed via fibkernel; no dedicated view | partial | bgp+nl | Add `show bgp flowspec` |
| BGP ASPA verification | - | - | - | - | ~ | `show bgp rpki aspa`, `show bgp rpki summary` | shipped | bgp | Inspect the ASPA cache or provider lookup and validation counters. |
| BGP AIGP | - | - | - | - | ~ | | partial | bgp | AIGP support is present. A dedicated operational view is unavailable. |
| BGP RPKI cache state | `show rpki cache` | `show validation session` | `show router rpki session` | `show rpki cache-connection` | `show rpki cache` | `show bgp rpki status`, `show bgp rpki cache`, `show bgp rpki roa` | shipped | bgp | |
| BGP transit-leak filter lists | - | `show policy-options as-path-group` | `show router policy` | `show ip as-path access-list` | `show bgp as-path-access-list` | `show bgp reject-asn`, `show bgp reject-asn name <NAME>`, `show bgp reject-asn known transit-free` | shipped | bgp | Prints the effective position set per ASN with a curated annotation; `known transit-free` prints a pasteable config block |

BGP Egress Peer Engineering and BGP Link-State export configuration live
under `bgp epe` and `bgp ls-export`.
<!-- source: internal/component/bgp/plugins/epe/yang/ze-bgp-epe-conf.yang -- epe -->
<!-- source: internal/component/bgp/plugins/ls_export/yang/ze-bgp-ls-export-conf.yang -- ls-export -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpSummary -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- outboundSnapshot -->
<!-- source: internal/component/bgp/plugins/rib/bestprev_shard.go -- selectedTableStatus -->
<!-- source: internal/component/bgp/plugins/rib/poolcmd/pool_stats.go -- handlePoolStats -->
<!-- source: internal/component/bgp/plugins/cmd/peer/reset.go -- resetOnePeer -->
<!-- source: internal/component/bgp/plugins/cmd/rib/rib.go -- ribScopeFilters -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_detail.go -- routeDetail -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- snapshot -->

## 2. Routing Table / FIB

Global and per-VRF routing table visibility. Ze's current RIB view is
internal; kernel / VPP FIB view is not yet exposed.

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| IPv4 routing table | `show ip route` | `show route` | `show router route-table` | `show ip route` | `show ip route` | `show route` | shipped | nl+vpp-if | Kernel FIB view via netlink RouteList; VPP rejects (kernel FIB not authoritative under VPP). Covers IPv4+IPv6 in one call. `limit N` caps response (default 100 000 rows). |
| IPv6 routing table | `show ipv6 route` | `show route table inet6.0` | `show router route-table ipv6` | `show ipv6 route` | `show ipv6 route` | | planned | nl+vpp-fib | |
| Route for prefix | `show ip route <prefix>` | `show route <prefix>` | `show router route-table <prefix>` | `show ip route <prefix>` | `show ip route <prefix>` | `show route <prefix>` | shipped | nl+vpp-if | Exact-match filter; `default` matches 0.0.0.0/0 and ::/0; invalid CIDRs reject |
| Route by protocol | `show ip route bgp` / `static` / `connected` | `show route protocol <proto>` | `show router route-table protocol bgp` | `show ip route bgp` | `show ip route bgp` | | planned | nl+vpp-fib | RTPROT filter |
| Route summary counts | `show ip route summary` | `show route summary` | `show router route-table summary` | `show ip route summary` | `show ip route summary` | | planned | nl+vpp-fib | |
| FIB (forwarding) table | ~ | `show route forwarding-table` | `show router fib` | `show ip route vrf` (close) | `show fib` | | planned | nl+vpp-fib | Separates RIB from FIB |
| Static routes installed | `show ip route static` | `show route protocol static` | `show router static-route` | `show ip route static` | `show ip route static` | `show route static` | planned | nl+vpp-fib | Requires RTPROT filter on `show route`. Static route plugin programs routes with RTPROT_ZE=250. |
| Static route config | `show protocols static` | `show configuration protocols static` | `show router static-route` | `show running-config section static` | `show running-config static` | `show static` | shipped | static | JSON output: configured routes with prefix, next-hops, weights, BFD active status. |
| VRF route table | `show ip route vrf <name>` | `show route table <vrf>.inet.0` | `show router <vrf> route-table` | `show ip route vrf <name>` | `show ip route vrf <name>` | | scope | - | VRF not yet shipped |
| Kernel-programmed (by ze) | ~ | - | - | - | `show ip route bgp` | fib-kernel `showInstalled` | shipped | nl | |

## 3. Interfaces

Interface state, counters, addressing, type-specific details.

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| List all interfaces | `show interfaces` | `show interfaces terse` | `show router interface` | `show interfaces` | `show interface brief` | `show interface brief` | shipped | nl+vpp-if | |
| Interface detail | `show interfaces <name>` | `show interfaces <name> extensive` | `show router interface <name> detail` | `show interfaces <name>` | `show interface <name>` | `show interface <name>` | shipped | nl+vpp-if | |
| Filter by type | `show interfaces ethernet` / `bridge` / `vxlan` / ... | `show interfaces terse \| match <type>` | ~ | `show interfaces type ...` | - | `show interface type <type>` | shipped | nl+vpp-if | |
| Filter by error counters | `show interfaces counters error` (dup below) | `show interfaces extensive \| match errors` | - | - | - | `show interface errors` | shipped | nl+vpp-if | |
| Interface counters | `show interfaces counters` | inside extensive | `show port statistics` | `show interfaces counters` | `show interface counters` | part of `show interface` | shipped | nl+vpp-if | |
| Counter reset | `clear interfaces counters [name]` | `clear interfaces statistics [name]` | `clear router statistics` | `clear counters [name]` | `clear counters [name]` | `clear interface [<name>] counters` | shipped | nl+vpp-if | Linux netlink API has no generic reset -- baseline-delta fallback stored in iface component; VPP real reset pending sw_interface_clear_stats |
| Interface IP addresses | `show interfaces ethernet <name> address` | shown in terse | `show router interface <name> address` | `show ip interface` | `show ip interface` | `show interface <name>` | shipped | nl+vpp-if | |
| Interface MAC table (bridge) | `show bridge <br>` | `show ethernet-switching table` | `show service fdb` | `show mac address-table` | `show bridge` | | planned | nl+vpp-if | Requires bridge FDB dump |
| Interface errors only | `show interfaces counters error` | `show interfaces extensive \| match errors` | `show port statistics error` | `show interfaces counters errors` | `show interface errors` | | planned | nl+vpp-if | Filter existing counters |
| LLDP neighbors | `show lldp neighbors` | `show lldp neighbors` | `show system lldp neighbor` | `show lldp neighbors` | - | | scope | - | No LLDP subsystem |
| Interface transceivers / optics | `show interfaces ethernet <n> physical` | `show interfaces diagnostics optics <n>` | `show port <n> detail` | `show interfaces transceiver` | - | | scope | - | Hardware-specific |
| Interface flap history | ~ | `show interfaces <n> \| find flapped` | `show port history` | `show interfaces status` | - | | planned | nl | Event bus already tracks |
| Bond / LAG state | `show interfaces bonding <b>` | `show interfaces ae<n>` | `show lag <n>` | `show port-channel <n>` | `show interface bond<n>` | | partial | nl+vpp-if | |
| Bridge state | `show interfaces bridge <br>` | `show bridge` | `show service fdb` | `show bridge` | `show bridge` | | partial | nl+vpp-if | |
| VLAN interfaces | `show interfaces vif <v>` | `show interfaces irb` | `show router interface tag` | `show vlan` | `show vlan` | | partial | nl+vpp-if | |
| VXLAN interfaces | `show interfaces vxlan <v>` | `show interfaces vtep` | `show service vxlan` | `show vxlan interface` | `show vxlan` | | planned | nl+vpp-if | |
| WireGuard interfaces | `show interfaces wireguard <w>` | - | - | - | - | | partial | nl | Config-driven today |
| GRE / IP-in-IP tunnels | `show interfaces tunnel <t>` | `show interfaces gr-0/0/0` | `show router interface tunnel` | `show interfaces tunnel` | - | | planned | nl+vpp-if | spec-iface-tunnel |
| PPPoE client | `show interfaces pppoe` | `show interfaces pp<n>` | `show subscriber-mgmt ppp` | - | - | | scope | - | L2TP spec covers LNS; no PPPoE client |
| L2TPv3 tunnel | `show interfaces l2tpv3` | `show services l2tp` | `show l2tp tunnel` | - | - | | partial | config+nl | spec-l2tp-* |
| SSTPC | `show interfaces sstpc` | - | - | - | - | | scope | - | |
| Wireless | `show interfaces wireless` | - | - | - | - | | scope | - | |
| Macsec | `show interfaces macsec` | - | - | - | - | | scope | - | |

## 4. Neighbor / ARP / ND

ARP (v4) and NDP (v6) neighbor cache inspection and manipulation.

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| IPv4 ARP table | `show ip arp` | `show arp` | `show router arp` | `show arp` | `show arp` | `show arp` | shipped | nl+vpp-if | `show arp` is the IPv4 view (alias for `show neighbor ipv4`); `show neighbor` returns IPv4 ARP + IPv6 ND, narrow with `show neighbor ipv4\|ipv6`; unknown positional args reject. VPP rejects pending ip_neighbor_dump wiring. |
| IPv6 neighbor table | `show ipv6 neighbors` | `show ipv6 neighbors` | `show router neighbor` | `show ipv6 neighbors` | `show ipv6 neighbors` | `show neighbor ipv6` | shipped | nl+vpp-if | IPv6 ND entries; `show neighbor` covers both families. VPP rejects pending ip_neighbor_dump wiring. |
| ARP flush per entry | `force arp interface <i> address <ip>` | `clear arp hostname <ip>` | `clear router arp <ip>` | `clear arp <ip>` | `clear arp <ip>` | | planned | nl+vpp-nbr | |
| ARP flush all | `clear arp` | `clear arp` | `clear router arp` | `clear arp` | `clear arp` | | planned | nl+vpp-nbr | |
| IPv6 ND flush | `force ipv6-nd interface <i>` | `clear ipv6 neighbor` | `clear router neighbor` | `clear ipv6 neighbor` | `clear ipv6 neighbor` | | planned | nl+vpp-nbr | |
| Static ARP install | `set protocols static arp` (config) | `set security arp static` (config) | `set router arp static-arp` (config) | `set arp static` | config | config | config-only; no op command |

## 5. Firewall / Filters / ACLs

Stateful filter and ACL visibility.

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| Show firewall ruleset | `show firewall name <n>` | `show firewall filter <n>` | `show filter ip-filter <n>` | `show ip access-lists <n>` | - | `show firewall ruleset <n>` | shipped | nftables (shipped) / vpp-acl (planned) | Joins applied desired state with per-rule counters from kernel; every rule auto-carries an anonymous counter + term name via `Rule.UserData`. VPP-active rejects under exact-or-reject. |
| Show firewall counters | `show firewall statistics` | `show firewall counter <c>` | `show filter ip-filter <n> counters` | `show ip access-lists <n>` | - | part of `show firewall ruleset <n>` | shipped | nftables | Counters returned inline per-term in the ruleset response |
| Show firewall groups (address / network / port) | `show firewall group <g>` | `show security address-book <g>` | `show service l3-vprn <svc> interface prefix-list` | - | - | `show firewall group [<g>]` | shipped | config | Reads from applied `firewall.Set` snapshot; bare form lists known group names, named form returns members. Group typing still derives from `SetType` (ipv4, ipv6, inet-service, ifname, ...); purpose-specific address-/network-/port-group YANG is a future refinement. |
| Active conntrack / flow table | `show conntrack` / `show conntrack table` | `show security flow session` | `show filter ip-filter <n> session` | `show flow-tracker hardware` | - | | planned | nl(conntrack) / vpp-stats | |
| NAT rules view | `show nat source rules` / `destination rules` | `show security nat source rule all` | `show service nat` | `show ip nat translations` | - | | planned | nftables / vpp-acl | |
| NAT translations / pool | `show nat source translations` | `show security nat source pool all` | `show service nat pool` | `show ip nat translations` | - | | planned | nftables / vpp-acl | |
| Drop a conntrack entry | `reset conntrack-sync entry` | `clear security flow session` | - | `clear flow` | - | | planned | nl(conntrack) | |
| Firewall ruleset resequence | `generate firewall rule-resequence <n>` | ~ | ~ | ~ | - | | scope | - | Config management convenience |
| Policy-based routing view | `show policy route-map <name>` | `show policy <name>` | `show router policy-options` | `show route-map <name>` | `show route-map <name>` | `show policy routes` | shipped | config+nftables | Returns JSON with policy routes, interfaces, rules, actions |
| QoS / traffic-control view | `show queueing interface <i>` | `show class-of-service interface <i>` | `show qos egress-queue-scheduler <i>` | `show qos interfaces <i>` | - | | planned | nl(qdisc) / vpp-stats | `kernel`/VPP policer |

## 6. VPN / Tunnel / Services

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| IPsec tunnel state | `show vpn ipsec sa` | `show security ipsec security-associations` | `show ipsec security-association` | `show ip security ipsec` | - | | scope | - | |
| OpenVPN status | `show openvpn server-status` | - | - | - | - | | scope | - | |
| WireGuard peer status | `show interfaces wireguard` | - | - | - | - | | planned | nl | Once WG monitor lands |
| L2TP tunnel / session | `show interfaces l2tpv3` | `show services l2tp tunnel` | `show l2tp tunnel` | - | - | | shipped | config+nl | `show l2tp tunnels/sessions`, `clear l2tp tunnel/session {id <id> \| all}` |
| L2TP redistribute status | - | - | - | - | - | ze-specific; L2TP session to BGP | shipped | bgp+config | `redistribute { import l2tp }` |
| L2TP web UI / CQM | - | - | - | - | - | ze-specific; Firebrick-style CQM | shipped | web | `/l2tp` session list, detail, uPlot CQM graph, SSE live updates |
| L2TP RADIUS auth/acct | - | - | - | - | - | ze-specific; RFC 2865/2866/5176 | shipped | plugin | `l2tp-auth-radius` plugin with CoA/DM |
| PPPoE subscriber list | `show pppoe-server sessions` | `show subscribers` | `show subscriber-mgmt subscriber` | - | - | | scope | - | |
| SSL VPN | - | `show security ike security-associations` | - | - | - | | scope | - | |

## 7. Protocol Stacks Beyond BGP

Everything except BGP. All out of scope until the corresponding
subsystem lands.

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| OSPFv2 | `show ip ospf` | `show ospf *` | `show router ospf *` | `show ip ospf` | `show ip ospf` | `show ospf *` | shipped | ospf | Native OSPFv2/v3 engine; object-rooted `show ospf ...` / `clear ospf ...`. See guide/ospf.md. |
| OSPFv3 | `show ipv6 ospfv3` | `show ospf3 *` | `show router ospf3 *` | `show ipv6 ospf` | `show ipv6 ospf` | `show ospf ipv6 *` | scope | ospf | Family filter on the unified `ospf` object (object-rooting), not a separate `ospf3` object: bare `show ospf` is IPv4, `show ospf ipv6 ...` is OSPFv3. |
| IS-IS | `show ip isis` | `show isis *` | `show router isis *` | `show isis` | `show isis` | | scope | - | |
| RIP | `show ip rip` | `show rip *` | - | `show ip rip` | `show ip rip` | | scope | - | |
| Babel | - | - | - | - | `show ip babel` | | scope | - | |
| MPLS LDP | - | `show ldp *` | `show router ldp *` | `show mpls ldp` | `show mpls ldp` | | scope | - | |
| MPLS RSVP-TE | - | `show rsvp *` | `show router rsvp *` | - | - | | scope | - | |
| EVPN | `show evpn` | `show evpn *` | `show service id <i> evpn` | `show evpn` | `show evpn` | NLRI decode | partial | bgp | Via bgp-nlri-evpn |
| PIM / IGMP / MLD | `show ip pim` / `igmp` | `show pim *` / `igmp *` | `show router pim` / `igmp` | `show ip pim` / `igmp` | `show ip pim` / `igmp` | | scope | - | |
| BFD | `show protocols bfd` | `show bfd session` | `show router bfd session` | `show bfd peers` | `show bfd peers` | peer-level | partial | bgp | spec bfd |
| Segment Routing | - | `show spring-traffic-engineering *` | `show router segment-routing *` | `show mpls lsp` | `show segment-routing` | | scope | - | |
| VRRP | `show vrrp` | `show vrrp brief` | `show vrrp instance` | `show vrrp` | - | | scope | - | |

## 8. System / Daemon / Process

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| Daemon uptime | `show system uptime` | `show system uptime` | `show system uptime` | `show uptime` | - | `show uptime` | shipped | process | |
| Daemon memory | `show system memory` | `show task memory` | `show system memory-pools` | `show processes memory` | `show memory` | `show system memory` | shipped | process | Complements `show bgp rib status`. Nests a `hardware` subobject from `host.DetectMemory()`; same data available standalone via `show host memory` |
| Daemon CPU | `show system cpu` | `show task cpu` | `show system cpu` | `show processes cpu` | - | `show system cpu` | shipped | process | Nests a `hardware` subobject from `host.DetectCPU()`; same data available standalone via `show host cpu` |
| Daemon date/time | `show date` | `show system time` | `show system time` | `show clock` | - | `show system date` | shipped | process | Refuses an unavailable NTP state provider; an inactive registered client still permits the date answer |
| Platform detection | - | - | - | - | - | `show system platform` | shipped | process | Runtime platform type (gokrazy, systemd, container, plain-linux, darwin) and capability flags (read-only root, /perm, reboot, persistent storage). Also in `ze doctor` and `ze request support archive` |
| Firmware update | - | - | - | - | - | `show system update` | shipped | process | Periodic check against remote version manifest (`{"version":"26.05.17"}`); reports availability via report bus |
| Update server | - | - | - | - | - | `ze update serve` | shipped | offline | Minimal HTTP server: `GET /version.json` + `GET /<os>/<arch>` binary download; run on build infra, not on routers |
| Daemon version | `show version` | `show version` | `show version` | `show version` | - | `ze show version` | shipped | process | |
| Host date / time | `show date` | `show system time` | `show system time` | `show clock` | - | | planned | process | |
| Host hostname | `show system hostname` | `show version` | `show system information` | `show hostname` | - | | scope | - | Read from config |
| Process list / daemons | `show system processes` | `show system processes` | `show system processes` | `show processes` | - | | scope | - | Single-process daemon |
| Kernel log / dmesg | `show log kernel` | - | - | `show logging` | - | | scope | - | OS-level |
| License info | `show license` | `show system license` | `show system license` | `show version detail` | - | | scope | - | |
| Hardware / chassis | `show hardware cpu` etc. | `show chassis hardware` | `show chassis` | `show environment all` | - | | scope | - | |

<!-- source: internal/component/cmd/show/system.go -- handleShowSystemDate -->
<!-- source: internal/component/plugin/registry/registry.go -- GetNTPSyncInfo -->

## 9. Logging & Telemetry

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| Recent log tail | `show log` | `show log messages` | `show log log-id <id>` | `show logging` | - | `log show` | partial | process | |
| Log levels runtime | `show log level` | set command | `admin debug` | `show logging level` | - | `log set` | shipped | process | |
| Warnings report | - | - | `show log log-id warning` | `show logging \| include warn` | - | `show warnings` | shipped | process | |
| Errors report | - | - | `show log log-id error` | `show logging \| include error` | - | `show errors` | shipped | process | |
| Prometheus metrics | - | - | - | - | - | `metrics show` | shipped | process | |
| Structured event stream (SSE) | - | `monitor *` | - | - | - | `bgp monitor` | shipped | bgp | SSE |
| Operational reports (healthcheck) | - | - | - | - | - | `show bgp healthcheck` | shipped | process | ze-unique |
| Tech-support archive | `request support archive` | `request support information` | `admin tech-support` | `show tech-support` | - | | shipped | process | Zip of logs + running config |

## 10. Diagnostics

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| Ping | `ping <t>` | `ping <t>` | `ping <t>` | `ping <t>` | - | `ping <t>` | shipped | shell | Bare verb (universal diagnostic) |
| Traceroute | `traceroute <t>` | `traceroute <t>` | `traceroute <t>` | `traceroute <t>` | - | `traceroute <t>` | shipped | shell | Bare verb (universal diagnostic) |
| MTR | `mtr <t>` | - | - | - | - | | planned | shell | Lowest priority |
| Packet capture (live) | `monitor traffic interface <i>` | `monitor traffic interface <i>` | `tools dump eth <i>` | `tcpdump interface <i>` | - | | scope | - | Use host tcpdump |
| Bandwidth monitor | `monitor bandwidth <i>` | `monitor interface <i>` | - | - | - | | planned | nl+vpp-stats | Counter delta loop |
| Port scan | `execute port-scan` | - | - | - | - | | scope | - | Not operator tooling ze intends to ship |
| MTU discover / path MTU | `force mtu-host` | - | - | `traceroute mtu` | - | `show mtu`, `show mtu host <address>`, `exhaustive`, `detail` | shipped | process | In-daemon Don't Fragment ICMP and padded IKE probes size IPsec, GRE, VXLAN, WireGuard, and IP-in-IP tunnels from live encapsulation state |
| Wake-on-LAN | `wake-on-lan <mac>` | - | - | - | - | | scope | - | |
| DNS lookup | `force dns update` | `request dns resolve` | - | - | - | | scope | - | |

## 11. Configuration Operations

Runtime-level config manipulation that is not `set` / `del`.

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| Show running config | `show configuration` | `show configuration` | `admin display-config` | `show running-config` | `show running-config` | `show config running` | shipped | config | `ze config dump` parses a file, not what the daemon applied |
| Show candidate config | - | `show \| compare` | `candidate view` | - | `show running-config differences` | editor dashboard | shipped | config | |
| Validate config | - | `commit check` | `candidate check` | `show running-config \| section ...` | `configure terminal`+checks | `ze config validate` | shipped | config | |
| Commit config | - | `commit` | `commit` | `commit` | `end` | editor `commit now` | shipped | config | |
| Rollback revision | `configure > rollback` | `rollback <n>` | `rollback <n>` | `configure replace` | - | `ze config rollback <N>` | shipped | config | spec-config-2-archive |
| List revisions | - | `show system rollback` | `admin rollback list` | `show configuration sessions` | - | `ze config history` | shipped | config | |
| Archive to URL | `copy file ... scp://...` | `file copy` | `file copy` | `copy running-config scp://` | `copy running-config` | `ze config archive` | shipped | config | |
| Diff two configs | - | `show \| compare <file>` | `compare` | `diff` | - | `ze config diff` | shipped | config | |
| Import / merge config | - | `load merge` | `load <file>` | `copy running-config` | `copy running-config` | `ze config import` | shipped | config | |
| Format / canonicalise | - | - | - | - | - | `ze config fmt` | shipped | config | Ze-unique |
| Force commit archive | `force commit-archive` | - | `admin save` | - | - | | planned | config | |
| Generate SSH host key | `generate ssh server-key` | `request security pki ...` | - | `security ssh generate` | - | | scope | - | OS admin task |
| Generate WireGuard keypair | `request wireguard keypair` | - | - | - | - | `request wireguard keypair` | shipped | go | Verb-first form (`request`). Keys made in process, no `wg` binary needed |

## 12. PKI / Crypto / Security

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| Show TLS cert | `show pki certificate name <n>` | `show security pki local-certificate` | `show certificate detail` | `show management api` | - | | planned | config | When web/MCP certs become configurable |
| Show SSH keys | `show system ssh` | `show security pki` | `show system security ssh` | `show ssh` | - | | scope | - | |
| Show TACACS+ state | `show system tacacs` | `show system accounting tacplus` | `show system security tacplus` | `show tacacs` | - | tacacs plugin | partial | config | spec-tacacs |
| Show authz roles | - | - | - | `show user-account` | - | authz plugin | shipped | config | |
| Reset SSH session | - | - | `admin disconnect` | `clear ip ssh-server` | - | | planned | process | |

## 13. Appliance & Lifecycle

Ze targets the gokrazy appliance model; these are limited by that scope.

| Command (generic) | VyOS | Junos | Nokia | Arista | FRR | Ze command | Ze status | Backend | Notes |
|-------------------|------|-------|-------|--------|-----|---------|-----------|---------|-------|
| Graceful restart of daemon | `restart frr` | `restart routing` | `admin restart` | `reload` | - | `ze signal restart` | shipped | process | |
| Stop daemon | `service restart <svc>` | `restart routing gracefully` | `admin shutdown` | `reload` | - | `ze signal stop` | shipped | process | |
| Reload config | `run show configuration commands` | `commit` | `admin save` then restart | `copy running-config startup-config` | `reload` | `ze signal reload` | shipped | process | |
| Factory reset | `reset system config` | `load factory-default` | `admin factory-reset` | `write erase` | - | | scope | - | |
| Firmware upgrade | `add system image <url>` | `request system software add` | `admin software upgrade` | `install source <url>` | - | | scope | - | gokrazy handles |
| Reboot host | `reboot` | `request system reboot` | `admin reboot` | `reload now` | - | | scope | - | gokrazy handles |
| Shutdown host | `poweroff` | `request system halt` | `admin halt` | `reload halt` | - | | scope | - | gokrazy handles |

---

## How this drives specs

When a batch of commands shares a backend dependency, group them into a
focused spec and reference this catalogue's rows by name.

| Trigger | Unlocks rows in |
|---------|-----------------|
| VPP firewall backend (ACL/classifier plugin) lands | §5 (all `partial` → `shipped` on VPP) |
| VPP FIB dump (`ip_route_v2_dump`) lands | §2 (IPv4/IPv6/VRF routing table) |
| VPP neighbor dump (`ip_neighbor_dump`) lands | §4 (ARP/ND) |
| conntrack netlink message reader | §5 conntrack rows |
| Linux traffic-control stats reader | §5 QoS row |
| VPP stat segment reader | §5 QoS, §10 bandwidth monitor |
| OSPF subsystem (future) | §7 OSPF rows |
| IS-IS subsystem (future) | §7 IS-IS rows |
| Process memory / CPU sampler | §8 rows 2, 3 |

## Not tracked here

- Configuration (`set` / `del`) syntax - lives in `docs/guide/configuration.md`.
- ExaBGP equivalence - lives in `docs/exabgp/`.
- Plugin-author commands - lives in `docs/plugin-development/commands.md`.
- Wire-format decoders (`ze bgp decode`) - these are tools, not
  operational commands; see `docs/features/cli-commands.md`.

## Source pointers

- VyOS op-mode: `~/Code/github.com/vyos/vyos-1x/op-mode-definitions/`
  (193 XML files; see the 2026-04-18 analysis in session history).
- Junos: general knowledge of Junos CLI idioms; no in-repo reference.
- Nokia SR OS: classic CLI; no in-repo reference.
- Arista EOS: Cisco-like CLI; no in-repo reference.
- FRR: relevant for BGP comparison; references in `docs/comparison.md`.

When adding new rows, verify vendor spellings against the vendor's own
documentation, not from memory. Mark uncertain vendor cells with `~`
rather than inventing a command.
