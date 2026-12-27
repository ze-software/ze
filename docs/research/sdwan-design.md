# SD-WAN design note

Supports `plan/post-release/features/spec-sdwan-0-umbrella.md`. The spec holds the
contract; this page holds the configuration example, the diagram, and the worked
packets, which a spec does not carry.

Status: proposal. Nothing here is built. Revised 2026-12-27 after Thomas's
design decisions C-1 through C-6, flat `policy route` syntax, and mandatory
explicit rule disposition (`accept`, `drop`, `continue`).

## What an operator writes

Branch router, one tunnel to the head office over each WAN link. Interfaces,
IPsec, BGP, and the firewall are configured as today and are not shown.

New under `policy route`: the dual-family `dscp` match (extending the firewall's
currently IPv4-only `MatchDSCP` to IPv4 and IPv6), mandatory explicit
disposition (`accept`, `drop`, or `continue`) on every rule, and the flat
`sdwan <profile>` action. New under an interface: the `sdwan` block. Interface
addresses are left out of the example.

```
policy {
    address-group staff { cidr [ 10.0.0.0/9 ]; }
    address-group guest { cidr [ 192.168.0.0/16 ]; }
    address-group corp  { cidr [ 10.0.0.0/8 ]; }

    route lan {
        interface lan0;

        rule voice {
            when { source-address @staff; destination-address @staff; dscp 46; }
            then { sdwan sensitive; accept; }
        }
        rule web {
            when { source-address @staff; protocol tcp; destination-port 80,443; }
            then { sdwan web; accept; }
        }
        rule business {
            when { source-address @staff; destination-address @staff; }
            then { sdwan business; accept; }
        }
        rule guest-web {
            when { source-address @guest; protocol tcp; destination-port 80,443; }
            then { sdwan guest-internet; accept; }
        }
        rule rest {
            then { drop; }
        }
    }
}

interface {
    ethernet wan0 { sdwan { underlay public; breakout enabled; } }
    ethernet wan1 { sdwan { underlay private; } }
    ethernet wwan0 { sdwan { underlay public; billing usage-based; backup enabled; } }

    xfrm xfrm10 { if-id 10; dev wan0;  sdwan { site head-office; underlay wan0; } }
    xfrm xfrm11 { if-id 11; dev wwan0; sdwan { site head-office; underlay wwan0; } }
    tunnel gre10 {
        encapsulation { gre { local { interface wan1; } remote { ip 172.16.0.1; } } }
        sdwan { site head-office; }
    }
}

sdwan {
    private-prefixes @corp;

    profile sensitive      { transport private-only; }
    profile business       { encryption required-public-only; backup enabled; }
    profile web            { encryption required-public-only; internet-breakout enabled; }
    profile guest-internet { internet-breakout enabled; overlay disabled; }
}
```

### Explicit rule disposition (`accept`, `drop`, `continue`) and catch-all `drop;`

Every `policy route` rule must state explicitly whether evaluation stops
(`accept;` or `drop;`) or keeps going (`continue;`). Today
`internal/plugins/policyroute/translate.go` (`buildActions`) emits only
`meta mark set` for `table` and `next-hop` rules with no `accept` verdict, so
they silently fall through to later rules. Requiring explicit `accept;`,
`drop;`, or `continue;` removes that silent-fallthrough bug:

- `then { sdwan web; accept; }` sets the mark for profile `web` and stops
  `ze_pr` evaluation immediately (first match wins).
- `then { tcp-mss 1436; continue; }` applies the modifier and advances to the
  next rule.
- `rule rest { then { drop; } }` terminates an SD-WAN `policy route` with an
  explicit catch-all drop (C-3a), with no second `sdwan { discard; }` verb.

**Why the catch-all `drop;` on an SD-WAN `policy route` uses a post-`local`
discard table:** `ze_pr` runs on `inet prerouting` (priority `-150`), *before*
routing and *before* `ip rule 0` (`local`). Emitting a raw nftables `drop` in
`prerouting` for `rule rest` would drop IPv6 Neighbor Discovery (`ff02::/16`,
`fe80::/10`), DHCPv4 broadcast (`0.0.0.0 -> 255.255.255.255`), OSPF/VRRP/BFD
multicast, and SSH to the router itself. On a `policy route` that uses `sdwan`,
the trailing catch-all `rule rest { then { drop; } }` therefore marks unmatched
packets for the dedicated SD-WAN discard routing table evaluated at
`DefaultPolicyPriorities` (`10000..19999`), *after* `ip rule 0` (`local`). Local
control traffic and router SSH are delivered normally before the discard table
runs, while all unmatched transit traffic is dropped at `zedrop-unmatched` and
never falls through to `main`.

### Rule order and future multi-SWVC structure

- **Multi-SWVC (C-1a):** `sdwan { ... }` uses a reusable YANG
  `grouping sdwan-instance-config` at the top level for the default network
  instance. When firewall rules support named network instances, `network {
  instance <name> { sdwan { ... } } }` augments the exact same grouping with zero
  config break (matching `bgp-instance-config`).
- **Rule order:** Today `policy route` sorts rules by the `order` leaf and
  ignores written order. Removing `order` in favor of written order (with
  `insert policy route ... before ...` from
  `plan/post-release/features/spec-config-list-entry-insert.md`) is a standalone
  public `policy route` change, not owned by this spec set. Until that
  prerequisite lands, SD-WAN rules work with `order` as `policy route` already
  does.

## How Ze knows the rest

| Fact | Where it comes from |
|------|---------------------|
| The tunnels of a site | Every tunnel interface (or WireGuard peer) with the same `site` name |
| The WAN link under a tunnel | `sdwan { underlay <wan-if>; }` on the tunnel; defaults to `local interface` on `tunnel` when set. Explicit `underlay` is required when the tunnel uses static `local ip`, VXLAN, WireGuard, or `xfrm` (because Linux `xfrm dev` sets lookup scope and does not guarantee outer ESP egress on its own) |
| Underlay pinning | Verified at commit and enforced at runtime (source-routing guard + `ze_sdwan` egress check) so outer tunnel packets cannot leak onto another WAN link when their underlay fails |
| Whether a tunnel encrypts | IPsec (`xfrm`), WireGuard, or a tunnel protected by an active IPsec SA (GRE-over-IPsec); plain GRE, VXLAN, and IP-in-IP without IPsec are unencrypted |
| Whether a path is usable | Interface UP *and* transport liveness (active IPsec SA for `xfrm`, BFD/keepalive/SLA probe when configured), never link-UP alone |
| Which sites reach a prefix | Narrow internal candidate-site route feed across `bgp-rib` / `locrib` / `sysrib` (C-4b), so unequal-cost active/standby dual-hub networks fail over to a second site advertising the same prefix when the primary site loses every path that meets a profile |
| Which prefixes stay off the Internet | Both currently known site prefixes and configured `private-prefixes` (so a withdrawn site prefix never leaks onto a breakout link during a routing flap) |

## What was removed (and what was kept)

| Earlier proposal | Already in Ze | Now |
|------------------|---------------|-----|
| `zone` with prefixes | `policy address-group`, ruled to be the one named list of prefixes | Removed; Ze validates that address groups used as source zones in SD-WAN rules do not overlap (MEF 70.2 R19-R24) |
| `application` with ordered matches | `policy route` rule: `when`, first match wins | Removed; dual-family `dscp` is added to `when` (extending firewall's currently IPv4-only `MatchDSCP`) |
| `assign` zone and application to policy | `then` of the same rule | Removed; flat `then { sdwan <profile>; accept; }` |
| `sdwan { discard; }` verb | `drop;` in `policy route` | Removed; trailing `rule rest { then { drop; } }` lowers through the post-`local` discard table on SD-WAN routes |
| `then { path-group { ... } }` (SLA failure in `then`) | `when` conditions in `policy route` | Replaced in `spec-sla-3` with `when { sla <probe> <state>; }` + flat `then { next-hop ...; accept; }` (C-6) |
| `access` port | `interface` of the policy route | Removed |
| `policy` block | The word is the root of all policy in Ze | Top-level `sdwan` holds `private-prefixes` and `profile`s (C-2a, matching `bfd {}` and `sla {}`) |
| `destination-zone` | `destination-address @group` in the rule | Removed; validated against zone groups so implicit cross-zone leakage is refused |
| `site` with an `address` | Tunnel interfaces / WireGuard peers | Removed; the site is a name on its tunnels |
| `path` list | The tunnel interfaces themselves | Removed |
| `link` list with an interface name | The WAN interface itself | Removed; its attributes are on the interface |
| `service` name | `network instance` pattern (C-1a) | Removed; top-level `sdwan` uses `grouping sdwan-instance-config` |

What stays under `sdwan` has no equivalent in Ze: link kind (`underlay` on WAN
interfaces), tunnel-to-site and underlay binding, `private-prefixes` fail-closed
guards, and path profiles.

## Single-profile overlay + breakout (MEF 70.2 R52-R55)

In MEF 70.2, a single policy can have both overlay criteria (`encryption`,
`transport`, `backup`, `billing`) and `internet-breakout enabled`. In the
example above, `profile web` allows `staff` HTTPS to reach remote sites over
encrypted/private overlay tunnels *and* reach the Internet via `wan0` local
breakout—with one rule (`rule web`), not two:

- For a destination at a remote site: `profile web`'s table routes it over the
  site's best tunnel allowed by `encryption required-public-only` (or discards
  at `zedrop-nopath` if none qualifies).
- For a destination inside `private-prefixes` that is currently withdrawn from
  every site: `profile web`'s table discards it at `zedrop-privdrop`, so private
  traffic never leaks to the Internet during a tunnel flap.
- For any other destination (the Internet): `profile web`'s table routes it out
  the allowed breakout underlay (`wan0`), ignoring overlay-only criteria while
  still honoring `billing` and `bandwidth`.
- For a breakout-only policy such as `guest-internet`, `overlay disabled`
  discards every site prefix and `private-prefixes` at `zedrop-overlay`, allowing
  only Internet destinations.

## Four rules that keep it closed

`policy route` lets an unmatched packet follow `main`. MEF 70.2 drops it. Ze
does not change what ordinary `policy route` means; when a policy route uses
any `sdwan` action, verify refuses the commit unless:

1. Every SD-WAN rule names a `source-address` from a configured zone address
   group (or an explicit default zone), and those zone groups do not overlap
   (MEF 70.2 R19-R24).
2. A rule whose profile has `internet-breakout disabled` names a
   `destination-address` (preventing accidental cross-zone or Internet reach).
3. The policy route ends with an explicit catch-all `rule <name> { then { drop; } }`
   (C-3a), sending all unmatched transit traffic to the SD-WAN discard table
   while keeping `ip rule 0` local delivery working for SSH, DHCP, and IPv6 ND.
4. Any profile with `internet-breakout enabled` has `private-prefixes`
   configured (or explicitly confirmed `none`), preventing withdrawn site
   prefixes from failing open to the Internet.

## How the pieces plug together

```
    candidate routes (bgp-rib/locrib/sysrib, C-4b)     SLA probes (child 5)
                   |                                           |
                   v                                           v
            +--------------+     site -> prefixes       +------------+
            |  system RIB  |--------------------------->|   sdwan    |<--- interfaces, profiles
            +--------------+                            |   plugin   |
                                                        +------------+
                                                          |        |
          +-----------------------------------------------+        +---------------------+
          | Linux nexthop objects (nhid)                                                 | ze_sdwan nftables table
          | + one route table per profile (+ discard table)                              | (R56 inbound, R178 closed
          | + 5 fixed owned dummy sinks (zedrop-*) (C-5a)                                |  underlay, NAT connmark,
          v                                                                              |  drop counters by (mark, oif))
LAN pkt -> [ ze_pr ] -> [ ip rule 0: local ] -> [ ip rule: mark -> table ] -> [ firewall / NAT / ze_sdwan ]
                                                           |
                                      +--------------------+--------------------+
                                      v                    v                    v
                               tunnel to chosen     Internet breakout     zedrop-* dummy sink
                               site (via nhid)      (if allowed + NAT)    (counted by profile & reason)
```

Routing decides which sites can reach a destination. The profile filters those
sites' live tunnels by policy and updates one Linux nexthop object (`nhid`) per
`(site, profile)`, so failover is an O(1) write regardless of prefix count.

## Worked packets

With the configuration above, and `10.1.0.0/16` announced by `head-office`:

| Packet from `lan0` | Rule | Result |
|--------------------|------|--------|
| `staff`, DSCP 46, to `10.1.2.3` | `voice` | `gre10`. If `wan1` is down, sent to `zedrop-nopath` and counted (`no-allowed-path`) |
| `staff`, HTTPS, to `10.1.2.3` | `web` | `xfrm10` or `gre10` (overlay criteria apply to site traffic) |
| `staff`, HTTPS, to `93.184.216.34` | `web` | leaves on `wan0` (breakout applies to Internet traffic), NATed and `connmark`-pinned |
| `staff`, HTTPS, to `10.1.2.3` while `10.1.0.0/16` is withdrawn | `web` | sent to `zedrop-privdrop` (`private-prefix-unreachable`), never leaks to `wan0` |
| `staff`, SSH, to `10.1.2.3` | `business` | `xfrm10` or `gre10`; `xfrm11` only when both are down |
| `staff`, SSH, to `93.184.216.34` | `rest` | sent via discard table to `zedrop-unmatched` (`unmatched-flow`) |
| `guest`, HTTPS, to `93.184.216.34` | `guest-web` | leaves on `wan0` |
| `guest`, HTTPS, to `10.1.2.3` | `guest-web` | sent to `zedrop-overlay` (`overlay-disabled`) |
| `guest`, SSH, to anywhere | `rest` | sent via discard table to `zedrop-unmatched` (`unmatched-flow`) |
| unknown source `172.31.0.5`, HTTPS, to `93.184.216.34` | `rest` | sent via discard table to `zedrop-unmatched` (source is in no zone, MEF 70.2 R22) |
| `staff`, SSH or DHCP or IPv6 ND, to the router | `rest` (or any) | delivered locally by `ip rule 0` (`local`) before SD-WAN tables |

## Why not the alternatives

| Alternative | Why not |
|-------------|---------|
| A complete `sdwan` block with its own zones, applications, and assignments (first proposal) | Duplicates address groups and `policy route` rules under new names |
| `then { path-group { ... } }` inside `policy route` | Mixes SLA failure conditions into `then` instead of `when`; replaced by `when { sla <probe> <state>; }` (C-6) |
| Nested `then { sdwan { profile ...; } }` or `sdwan { discard; }` | `then` actions in Ze are flat; flat `then { sdwan <profile>; accept; }` and explicit `rule rest { then { drop; } }` match `policy route` |
| Raw `prerouting` `drop` in `ze_pr` for `rule rest` | Runs before `ip rule 0` (`local`), breaking IPv6 Neighbor Discovery, DHCPv4/v6, multicast control traffic, and router SSH |
| Reading only the single `main`-table winner from `best-change` (C-4a) | Blackholes unequal-cost active/standby dual-hub prefixes whenever the primary hub loses its policy-compliant tunnel while the standby hub still has one |
| Separate overlay-only and breakout-only profiles | Violates MEF 70.2 R52-R55 (one policy covering both) and forces two rules per application |
| Per-prefix netlink route rewrites on failover | O(prefixes × profiles) rewrite storm during a WAN flap; Linux nexthop objects make failover O(1) |
| Bare `RTN_BLACKHOLE` routes for drop-reason counters (C-5b) | Linux kernel blackhole routes have no per-route or per-reason counters |
| Own forwarding in eBPF | Second forwarding engine beside the kernel's, with its own route copy and its own debugging tools |
