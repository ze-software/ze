# Spec: sdwan-0-umbrella

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | A new capability, so post-release under the release-scope rule of `ai/META-DECISIONS.md`. |
| RFC gaps | - |
| Depends | - |
| Phase | umbrella: five children, all skeletons |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas's words, 2026-12-27:

- "we need to create spec to make Ze a MEF70 / SD-WAN compliant router, can you
  look in private and tell me what is missing"
- "you can write the spec in the private spec folder and using the private
  folder"
- "are we not recreating policy under sdwan ? can you check to not duplicate
  concept in the configuration format please"
- "again you are defining ip addresses under sdwan when it should be under
  interface. can you find a better way ?"
- Design decisions (2026-12-27): C-1=(a), C-2=(a), C-3=(a), C-4=(b), C-5=(a);
  and for `policy route` syntax (C-6): "The failure is a condition on the
  when, not on the then." Plus explicit mandatory rule disposition
  (`accept`, `drop`, or `continue`) on every `policy route` rule.

Ze becomes an SD-WAN edge whose behavior meets MEF 70.2. An operator states on
each WAN interface what kind of link it is, names on each tunnel (or WireGuard
peer) the site it reaches and the underlay carrying it, and sorts LAN traffic
with the `policy route` rules Ze already has. A rule can name `sdwan <profile>`
beside explicit `accept`, or end with explicit `drop`. Ze sends every packet to a
site that reaches the destination over a live tunnel its policy allows, breaks
out Internet traffic when the profile enables it, and drops and counts the
packet via dedicated owned dummy sinks when no allowed path exists.

| Goal | Statement |
|------|-----------|
| G-1 | Each packet from an SD-WAN access port is sorted into one application flow by its non-overlapping source zone and an ordered list of definitions, where the first match wins and unmatched transit packets are discarded without disrupting local router control traffic (IPv6 ND, DHCP, SSH, IGP/BGP). |
| G-2 | Routing identifies all candidate sites reaching a destination (supporting active/standby dual-hub networks per C-4b) and policy picks the allowed live tunnel. A prefix that moves site needs no policy edit. |
| G-3 | A packet leaves only by a path that meets its policy. With no such path it is discarded silently through one of five fixed owned dummy sink devices and counted per profile and reason (`ze_sdwan`, C-5a). |
| G-4 | Encryption, public or private links, and Internet breakout (combinable in one profile per MEF 70.2 R52-R55) are policy choices with MEF 70.2 defaults, and withdrawn site prefixes never leak onto a breakout link. |
| G-5 | When a tunnel, IPsec SA, or underlay link fails, the flows it carried move in O(1) time (Linux nexthop objects) to another allowed live path. |
| G-6 | The operator can ask which policy, site, and path a given packet would get, and why. |
| G-7 | Every requirement of MEF 70.2 that binds the router has an owning child and a test, listed in `docs/research/sdwan-mef-70.2-ledger.md`. |

Supporting notes: `docs/research/sdwan-design.md` (configuration example,
diagram, worked packets), `docs/research/sdwan-mef-70.2-ledger.md` (each requirement and
its owner), `docs/research/sdwan-requirements.md` (the wider tender view).

### External Prerequisites

These prerequisites affect public Ze subsystems regardless of SD-WAN and are
tracked separately rather than folded into an SD-WAN child:

| Prerequisite | Why it is separate | Blocks |
|--------------|--------------------|--------|
| Mandatory explicit rule disposition (`accept`, `drop`, `continue`) in `internal/plugins/policyroute/` | Fixes the live bug in `internal/plugins/policyroute/translate.go` (`buildActions`) where `ActionTable` and `ActionNextHop` emit only `firewall.SetMark` with no `firewall.Accept{}` and silently fall through to later rules. | Child 2 & Child 3 `policy route` rule semantics |
| Redesign `plan/post-release/features/spec-sla-3-policy-routing.md` from `then path-group` to `when { sla <probe> <state>; }` | Per C-6 (Thomas, 2026-12-27), failure/health is a condition in `when`, not a nested block in `then`. Keeps simple multi-WAN SLA failover consistent with flat `then` actions. | Coordination with `policyroute` `p.FirewallTablesReplace` migration |
| Dual-family IPv6 `MatchDSCP` in `internal/component/firewall` and `internal/plugins/firewall/nft` | Today `MatchDSCP` is IPv4-only (`ze-firewall-conf.yang`, `validate.go`, `lower_linux.go`). Extending it to IPv4+IPv6 benefits both `firewall` and `policy route`. | Child 2 IPv6 DSCP matching (AC-1) |
| Moving `policy-routes` off `RunsInProcessOnly: true` onto `p.FirewallTablesReplace` | Shared prerequisite with `spec-sla-3-policy-routing.md`. Until it lands, `policy-routes` runs in-process only (`internal/plugins/policyroute/register.go`). | Child 3 forked-process parity |
| Removing `order` from `policy route` in favor of written order (`plan/post-release/features/spec-config-list-entry-insert.md`) | Repo-wide breaking change to every existing `policy route` config, test, and guide. SD-WAN rules work with `order` until that public change lands. | Optional ergonomics improvement (not a hard blocker for Child 2) |
| Linux nexthop objects (`docs/architecture/fib/README.md`, `internal/plugins/fib/kernel/nexthop_object_linux.go`) | Shared kernel netlink `RTM_NEWNEXTHOP` helper (`nexthopManager`) landed in `spec-fib-nexthop-objects-vpp-metric` so Child 3 does O(1) failover rather than rewriting `prefixes × profiles` routes. | Child 3 scale target (AC-11) |

### Children and why the work is cut this way

| Child | File | Delivers | Depends | Observable alone |
|-------|------|----------|---------|------------------|
| 1 | `spec-sdwan-1-underlays-and-sites.md` | The `sdwan` plugin (`grouping sdwan-instance-config`), its block on WAN interfaces (link type/billing/backup/breakout) and on tunnels/WireGuard peers (`site` and `underlay`), underlay pinning checks, transport liveness, R141 AD 200 verification, and narrow internal candidate-site route feed (C-4b) | - | `show sdwan site` lists each site, its paths with underlay, encryption, and live state, and the primary/alternate prefixes reachable at each site |
| 2 | `spec-sdwan-2-applications-and-zones.md` | `policy route` able to express MEF zones and applications: dual-family `dscp` match, non-overlapping zone validation, mandatory source-zone and trailing catch-all `then { drop; }` check (lowered via post-`local` discard table on SD-WAN routes so IPv6 ND/DHCP/SSH keep working) | 1 | A rule on DSCP 46 counts voice packets over IPv4 and IPv6, and unmatched transit traffic is discarded while router SSH, DHCP, and IPv6 ND still work |
| 3 | `spec-sdwan-3-policy-and-paths.md` | `sdwan profile` (encryption, transport, billing, backup, optional `overlay disabled`), flat `then { sdwan <profile>; accept; }` action in `policy route`, path filter, one route table per profile using Linux nexthop objects, 5 fixed owned `zedrop-*` dummy sinks + `ze_sdwan` counters (C-5a), and active/standby multi-site failover (C-4b) | 1, 2 | A flow needing a private link stays off public tunnels, fails over to a second site with a private tunnel if available, and is dropped and counted with reason when no private path exists |
| 4 | `spec-sdwan-4-internet-breakout.md` | Single-profile overlay + local/remote breakout (MEF 70.2 R52-R55), `private-prefixes` fail-closed withdrawal guard, `ze_sdwan` nftables table for drop counters (C-5a), R56 (inbound Internet block), R178 (closed non-breakout underlay), NAT check/enforcement, and stateful `connmark` pinning | 3 | Staff HTTPS reaches head office over the overlay and the Internet locally (without leaking withdrawn private prefixes), while guest traffic reaches only the Internet and non-breakout underlays carry only tunnels |
| 5 | `spec-sdwan-5-performance-and-bandwidth.md` | Performance ordering (reusing `spec-sla-1` `(sla, state-change)` + `ze-sla:show-probe`), bandwidth commitment/limit, business importance, and topology criteria | 3, `plan/post-release/features/spec-sla-1-engine-and-probers.md` | Voice moves to the better tunnel when delay rises on the current one |

Children 1 to 4 are the mandatory part of MEF 70.2. Child 5 is the recommended
part.

Reasons for the cut:

1. Each child has an outcome an operator can see without the later ones.
2. Child 1 changes no forwarding, so underlay binding, liveness, and candidate
   site reachability are settled before a packet depends on them.
3. Child 3 carries the forwarding risk (nexthop objects, profile tables, owned
   `zedrop-*` sinks) and nothing else.
4. Backup and billing are yes-or-no link filters like the mandatory ones. They
   sit in Child 3, because a second pass over the same filter costs more than
   two more attributes in the first.
5. Performance ordering is a different mechanism (a ranking that changes with
   measurements) and waits for the SLA engine.

### Out of this set

| Item | Why |
|------|-----|
| Automatic tunnel setup between sites | MEF 70.2 leaves how tunnels are built to the provider. The operator configures them, as today. Needs its own umbrella |
| Zero-touch provisioning and enrollment | Not in MEF 70.2. Needs its own umbrella |
| Recognizing applications from packet contents (DPI/L7) | MEF 70.2 requires that an application can be matched by name, and does not require packet inspection |
| MEF 88 security functions | The text has not been read. The security criteria default to none |
| Multicast forwarding across sites | Not yet studied. Child 3 states what an SD-WAN access port does with forwarded multicast (while link-local multicast control traffic is always preserved) |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the platform door
  → Constraint: a config-driven unit nothing else depends on is an edge plugin under `internal/plugins/`, registered from its own `init()` and declared once in `feature-gates.txt`.
  → Constraint: a plugin must work both internal and forked; route, link, IPsec SA, and probe state arrive over the event bus or typed RPCs, never plain Go calls into another component.
- [ ] `docs/architecture/policyroute/policy-routing.md` - marks, tables, rule priorities, `ze_pr` prerouting hook, and `RunsInProcessOnly`
  → Constraint: marks, table ranges, and rule priorities are declared once in `internal/core/iprule` and checked against each other. This work adds one table range there.
  → Constraint: `ze_pr` runs on `inet prerouting` (priority `-150`), before `ip rule 0` (`local`). Default-discard on an SD-WAN `policy route` MUST NOT be a raw prerouting `drop`, which kills IPv6 ND, DHCP, multicast routing protocols, and local SSH; the trailing catch-all `then { drop; }` lowers through the post-`local` discard routing table at `DefaultPolicyPriorities` (`10000..19999`), after `local`.
  → Decision: classification stays in `ze_pr`. `then { sdwan <profile>; accept; }` is a flat terminal action alongside `then { next-hop ...; accept; }` (`when { sla <probe> <state>; }` per C-6).
- [ ] `docs/architecture/config/yang-config-design.md` - rulings on configuration shape
  → Constraint: `policy address-group` is Ze's one named list of prefixes, so an MEF zone is an address group and never a block of its own.
  → Constraint: `grouping sdwan-instance-config` follows `grouping bgp-instance-config` so future VRF multi-SWVC augments `network { instance <name> { sdwan { ... } } }` with zero config break (C-1a).
  → Constraint: a setting a client gives a feature is defined by that feature's module and attached by `augment`, so the `sdwan` module adds its blocks to `interface` and `policy route` (with compound compile-tag isolation matching `docs/architecture/plugin/feature-gates.md`).
  → Constraint: a structure needed in two places is shared, so `dscp` is shared with the firewall once firewall `MatchDSCP` supports IPv6.
- [ ] `docs/architecture/firewall/README.md` - the table registry and reserved marks
  → Constraint: an owner that also writes rules and routes must read whether its tables were applied or only queued, and act on that answer.
  → Constraint: the policy-routing mark range is refused to operator firewall rules, so such a rule cannot steer a packet into a profile.
  → Decision: Child 3/4 contributes a reserved `ze_sdwan` table via `p.FirewallTablesReplace` for `(mark, oif)` drop counters on `zedrop-*` sinks (C-5a), R56, R178, and breakout NAT `connmark` pinning rather than trying to statically prove arbitrary operator nftables chains.
- [ ] `docs/architecture/rib/unified-locrib.md` - where selected routes and candidate paths live
  → Constraint: admission and protocol ranking stay in the daemon's Loc-RIB. Per C-4b, `sdwan` receives candidate site reachability over a narrow internal seam (not exposing raw RIB internals to external plugins).
- [ ] `docs/architecture/api/process-protocol.md`, "System routing views"
  → Constraint: only the configured system RIB may open a routing view, and one owner holds it, so this plugin cannot read routes via a routing view.
- [ ] `docs/architecture/address-group-owner.md` - address groups filled from DNS, URL, or country
  → Constraint: readers consume the stored dataset and never fetch.

### External contract
- [ ] MEF 70.2, sections 8, 9.5, 9.6, 10.2, 10.4, 10.5, and 12, read 2026-12-27
  → Constraint: R38, a packet with no path that meets its policy is discarded.
  → Constraint: R35, only encryption, public or private, and breakout are mandatory criteria; D3 recommends ten more.
  → Constraint: R52-R55, a single policy may enable breakout alongside overlay criteria; overlay criteria govern site-bound flows while breakout applies to Internet-bound flows.
  → Constraint: R62, a policy that names no destination zone allows only the source's own zone. The criterion is recommended, but its default is a MUST.
  → Constraint: R95 and R96, the first matching definition wins and an unmatched packet is discarded.
  → Constraint: R109 to R112, a port's own assignment beats a zone-wide one, a single definition beats a group, and a flow with no assignment is discarded.
  → Constraint: R141, routes to other SD-WAN sites carry administrative distance 200 relative to local UNI routes.
  → Decision: the standard's criteria names do not mandate configuration syntax, so Ze's own words are free.

**Key insights:**
- `policy route` answers which traffic, routing answers which sites reach the destination, and the profile answers which live tunnel (or breakout link) qualifies. They meet in one route table per profile using Linux nexthop objects (`nhid`).
- Every SD-WAN table ends in a discard sink (or breakout route with explicit discard sinks for all site prefixes and `private-prefixes`). Nothing falls through to `main`.
- Default-discard (`rule rest { then { drop; } }` on an SD-WAN `policy route`) runs in a routing table after `ip rule 0` (`local`), never as a raw `prerouting` `drop` in `ze_pr`.
- MEF 70.2 is a contract between a provider and a customer. Many of its MUSTs bind that agreement, not the router; the ledger separates them.

## Current Behavior (MANDATORY)

**Source files read (code-verified 2026-12-27):**
- [ ] `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` - a rule matches addresses, ports, protocol, and TCP flags, and ends in `accept`, `drop`, `table`, or `next-hop` with explicit `accept`, `drop`, or `continue` disposition (rev 2026-12-27). There is no `dscp` match yet. `list rule` declares `ordered-by user` in YANG, while Go code sorts by `order` then `name`.
- [ ] `internal/plugins/policyroute/translate.go` - `ze_pr` is an `inet` filter chain on `prerouting` priority `-150`; `buildActions` emits `firewall.SetMark` plus `firewall.Accept{}` (when `accept`), falls through (when `continue`), or `firewall.Drop{}` (when `drop`).
- [ ] `internal/plugins/policyroute/register.go` and `rules_linux.go` - `policy-routes` currently sets `RunsInProcessOnly: true` (asserted by `TestPolicyRoutesRunsInProcessOnly`) and registers `ze_pr` via in-process `firewall.RegisterTables`; `applyAutoRoutes` writes IPv4 gateway-only routes (`NextHop.As4()`).
- [ ] `internal/component/firewall/yang/ze-firewall-conf.yang`, `internal/component/firewall/validate.go`, and `internal/plugins/firewall/nft/lower_linux.go` - firewall `MatchDSCP` is **IPv4-only today**: `validateMatch` rejects `dscp` in `ip6` tables and `matchNFProto` pins `MatchDSCP` to `unix.NFPROTO_IPV4` (offset 1).
- [ ] `internal/core/iprule/iprule.go`, `marks.go`, `priorities.go` - table ranges 1000-1999 (VRF), 2000-2999 (`policyroute` auto tables), and 3000-3999 (IPsec source guard) are taken; marks `0x50000..0x5FFFF` (`PolicyRouteMarks`) and `0x5a000000..0x5a00ffff` (`MPLSContextMarks`) are taken; `LocalPriority = 0` sits ahead of `DefaultPolicyPriorities = 10000..19999`.
- [ ] `internal/component/sysrib/events/events.go` and `internal/component/sysrib/sysrib.go` - `BestChangeEntry` carries `Interface` (populated from `resolved.Interface` in `resolveMember`) and `ECMPPaths`, but publishes only the single best-path group per prefix/table, omitting unequal-cost standby sites.
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - `tunnel` `local ip` and `local interface` are mutually exclusive; `vxlan` refuses `local interface`; `wireguard` has no underlay leaf and multiplexes peers on one interface; `xfrm` `dev` sets `IFLA_XFRM_LINK` lookup scope and does not alone prevent outer ESP packets from routing out another WAN link when `dev` loses its route.
- [ ] `internal/component/iface/device_owner.go` - owned-device registry allows Ze plugins to register internal kernel devices (used for the 5 `zedrop-*` dummy sinks).
- [ ] `internal/component/sysrib/yang/ze-rib-conf.yang` - `ibgp` defaults to distance 200, while `ebgp` is 20, `ospf` is 110, `isis` is 115, and `static` is 10; overlay routes over non-iBGP protocols do not automatically get distance 200 (MEF 70.2 R141).

**Behavior to preserve:**
- A router with no `sdwan` block forwards as today.
- Ordinary `policy route` rules (without `sdwan`) keep falling through to `main` when unmatched.
- Interfaces, tunnels, routing protocols, and operator firewall tables are configured where they are today.

**Behavior to change:**
- `firewall` and `policy route` gain dual-family IPv4+IPv6 `dscp` matching (prerequisite or Child 2).
- `policy route` gains the flat `sdwan <profile>` action (with fail-closed validation on any `policy route` that uses it), alongside explicit rule disposition (`accept`, `drop`, `continue`).
- `interface` tunnels (and WireGuard peers) and WAN interfaces gain optional `sdwan` blocks by YANG augment.
- The new `sdwan` plugin (`grouping sdwan-instance-config`) manages profile route tables, Linux nexthop objects, 5 owned `zedrop-*` dummy sink devices, and a reserved `ze_sdwan` nftables table.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Mark, table, and priority ranges | `internal/core/iprule` `ZeTableRanges`, `ZeMarkRanges`, `RuleLayout` | Declares every range Ze reserves | Extends: adds one table range for SD-WAN profile and discard tables |
| Policy routing | `internal/plugins/policyroute` | Ordered rules in `ze_pr` (`inet prerouting`, `-150`) steer via fwmarks (`RunsInProcessOnly: true`, explicit `accept`/`drop`/`continue`) | Extends: acts as classifier, adds dual-family `dscp` match and flat `sdwan <profile>` action. Depends on `p.FirewallTablesReplace` migration |
| SLA in policy routing | `plan/post-release/features/spec-sla-3-policy-routing.md` (`ready`) | Designed `when { sla <probe> <state>; }` and `p.FirewallTablesReplace` migration | **Aligned per C-6:** `spec-sla-3` keeps SLA failure conditions in `when { sla <probe> <state>; }` on ordinary rules; shares `p.FirewallTablesReplace` migration and `spec-sla-1` events |
| SLA engine | `plan/post-release/features/spec-sla-1-engine-and-probers.md` (`ready`) | Designed: probes, thresholds, hold-down, and `(sla, state-change)` event | Extends: Child 5 consumes its measurements |
| System RIB best-change event | `internal/component/sysrib` `BestChangeEntry` | Publishes only the winning best-path group per prefix | **Extended per C-4b:** adds a narrow internal candidate-site route feed across `bgp-rib`/`locrib`/`sysrib` so active/standby multi-hub failover works in v1 |
| Linux nexthop objects | `docs/architecture/fib/README.md` (`internal/plugins/fib/kernel/nexthop_object_linux.go`, landed in `spec-fib-nexthop-objects-vpp-metric`) | `rtprotZE` kernel `RTM_NEWNEXTHOP` member and group lifecycle (`nexthopManager`) | Extends/reuses: Child 3 uses one nexthop object per `(site, profile)` for O(1) failover |
| Owned kernel devices | `internal/component/iface/device_owner.go` | Registers plugin-owned kernel devices | Uses (C-5a): registers the 5 fixed `zedrop-*` dummy sink interfaces |
| Interface configuration | `internal/component/iface` | WAN interfaces, tunnels, XFRM, WireGuard, and link events | Extends via YANG augment: adds `sdwan` blocks to WAN interfaces, tunnels, and WireGuard peers (with explicit `underlay` so static `local ip`, VXLAN, WireGuard, and `xfrm` all work) |
| IPsec source-guard tables | `internal/core/iprule` `IPsecSourceGuardTables` | Pins bound XFRM IKE/ESP traffic to its underlay | Reuses pattern: Child 1 verifies and enforces tunnel underlay pinning so outer ESP/GRE/WG cannot leak onto another WAN link |
| Firewall table registry | `docs/architecture/firewall/README.md`, `p.FirewallTablesReplace` | Merges reserved `ze_*` nftables tables of every owner | Extends: `ze_pr` stays the classifier; Child 3/4 adds reserved `ze_sdwan` for `(mark, oif)` drop counters on `zedrop-*`, R56 inbound drop, R178 closed underlay, and breakout NAT `connmark` pinning |
| Firewall DSCP match | `internal/component/firewall/validate.go` `MatchDSCP`; `internal/plugins/firewall/nft/lower_linux.go` | IPv4-only DSCP match today | Extends (prerequisite): add IPv6 Traffic Class lowering so `dscp` works in both IPv4 and IPv6 |
| Address and port groups | `docs/guide/policy-routing.md`, "Configuration" | Named lists referenced as `@name` | Extends: used as MEF zones; Child 2 adds non-overlap validation across groups used as SD-WAN source zones |
| Firewall NAT | `docs/architecture/firewall/README.md`, `ze-firewall-conf.yang` | `masquerade` and `exclude` in NAT chains | Used/checked in Child 4 beside `ze_sdwan` `connmark` pinning |
| Firewall zones | `plan/post-release/features/spec-firewall-zones.md` | Skeleton: groups of interfaces with rules between them | Does not apply: an MEF zone is a set of source prefixes (`policy address-group`) |
| Network instances | `docs/guide/network-instances.md`, `yang-config-design.md` | A routing table and protocols per VRF (`grouping bgp-instance-config`) | Deferred for multi-SWVC (C-1a): `sdwan` uses `grouping sdwan-instance-config` so future VRF support plugs into `network instance` with zero config break |
| Traffic control | `internal/component/traffic` | Shaping per interface | Extends in Child 5 for bandwidth and business importance |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration: the `sdwan` root (`grouping sdwan-instance-config`) plus YANG-augmented `sdwan` blocks under `interface` and `policy route`, through the normal config transaction.
- Routes: candidate site routes from `bgp-rib` / `locrib` / `sysrib` (C-4b).
- Link, tunnel, IPsec SA, and probe state: interface events, IKE/XFRM SA state events, BFD events, and SLA state-change events (Child 5).
- Packets: IPv4/IPv6 packets arriving on an interface named by a `policy route` that uses `sdwan`.

### Transformation Path
1. The plugin joins routing with sites: each prefix maps to the ordered list of candidate sites that can reach it (C-4b), and each site maps to its configured tunnels (including WireGuard peers) and their live, underlay-pinned states.
2. For each profile, the plugin filters each site's live tunnels by encryption, transport, billing, and backup role, picks the winning path (or `zedrop-nopath` when none qualifies), and updates one Linux nexthop object (`nhid`) per `(site, profile)`.
3. Each profile has one kernel route table:
   - Without `overlay disabled`: every reachable site prefix points to the highest-ranked site's `(site, profile)` nexthop object that has an allowed live path (failing over to an alternate site in active/standby dual-hub topologies per C-4b), or `zedrop-nopath` when no site has one.
   - With `overlay disabled`: every site prefix points to `zedrop-overlay`.
   - With `internet-breakout enabled`: every configured `private-prefixes` entry not currently routed to a site points to `zedrop-privdrop`, and the default route points to the allowed breakout underlay (or remote breakout site).
   - With `internet-breakout disabled`: the default route points to `zedrop-nobreakout`.
4. A single SD-WAN discard table holds only a default route to `zedrop-unmatched`.
5. `policy route` matches the packet in `ze_pr` (`then { sdwan <profile>; accept; }` or trailing `rule rest { then { drop; } }`), setting the profile or discard fwmark and ending `ze_pr` evaluation cleanly.
6. The kernel evaluates `ip rule 0` (`local`) first—delivering router SSH, DHCP, IPv6 ND, and link-local routing protocols normally—then evaluates `DefaultPolicyPriorities` (`10000..19999`), looks up the profile or discard table, and forwards or drops via the `zedrop-*` sink.
7. `ze_sdwan` counts drops by `(mark, oif)` on the 5 `zedrop-*` sinks (C-5a), enforces R56 (inbound Internet drop toward non-breakout ports), enforces R178 (only tunnel + control traffic on non-breakout underlays), and maintains stateful `connmark` pinning on multi-WAN breakout links.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| RIB (`bgp-rib` / `locrib` / `sysrib`) to `sdwan` plugin | Narrow internal candidate-site route feed (C-4b), internal or forked | No |
| IKE / BFD / Interface to `sdwan` plugin | EventBus (link, SA, BFD state) + `p.ResolveInterface`, internal or forked | No |
| `sdwan` plugin to `policy-routes` | Profile-to-table/mark resolution over typed RPC/config (after `policy-routes` leaves `RunsInProcessOnly`) | No |
| `sdwan` plugin to firewall | `p.FirewallTablesReplace` for reserved `ze_sdwan` table (Child 3/4) | No |
| `sdwan` plugin to kernel | Netlink nexthop objects, routes, `ip rule`s (via `internal/core/iprule`), and 5 owned `zedrop-*` dummy sinks (C-5a) | No |
| SLA engine to `sdwan` plugin | `(sla, state-change)` EventBus + `ze-sla:show-probe` snapshot RPC (Child 5) | No |

### Changed-Wire Census

**Search evidence:** searched `internal/component/sysrib/` and `internal/plugins/fib/` for `(system-rib, best-change)` producers and consumers (`sysrib.go`, `fibkernel.go`, `fibvpp.go`, `fibdummy.go`, `fibp4.go`) and searched `internal/`, `pkg/`, and `cmd/` for `sdwan` symbols on 2026-12-27. `(system-rib, best-change)` is written by `internal/component/sysrib` and read by FIB writers (`fib-kernel`, `fib-vpp`, `fib-dummy`, `fib-p4`). Under C-4b, Child 1 designs and censuses the new narrow candidate-site route feed without altering `best-change`. No `sdwan` symbol exists under `internal/`, `cmd/`, or `pkg/`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `(system-rib, best-change)` | writer | `internal/component/sysrib` `BestChangeEntry` | Struct read | Unchanged; C-4b adds a separate candidate-site route feed |
| `(system-rib, best-change)` | reader | `internal/plugins/fib/kernel/fibkernel.go` `processEvent`, `internal/plugins/fib/vpp/fibvpp.go` `processEvent`, `internal/plugins/fib/dummy/fibdummy.go` `handleBestChangeJSON`, `internal/plugins/fib/p4/fibp4.go` `processEvent` | Search match | Unchanged; existing FIB writers continue consuming `best-change` untouched |
| `sdwan` config root and augments under `interface` and `policy route` | writer / reader | Operator config -> new `internal/plugins/sdwan` plugin | No existing `sdwan` symbols | New, nothing to migrate |
| `ze_sdwan` firewall table | writer / reader | `internal/plugins/sdwan` -> `p.FirewallTablesReplace` | Existing RPC | New reserved table name (Child 3/4) |

### Integration Points
- `internal/core/iprule` - one new reserved table range for SD-WAN profile and discard tables
- `internal/component/firewall` and `internal/plugins/firewall/nft` - dual-family IPv4+IPv6 `MatchDSCP` (prerequisite) and `ze_sdwan` reserved table handling
- `internal/plugins/policyroute` - mandatory explicit `accept`/`drop`/`continue` (prerequisite), dual-family `dscp` match, flat `sdwan <profile>` action, zone/tail-rule validation, and forked-mode parity
- `internal/component/iface` - YANG augment for WAN underlay attributes and tunnel/WireGuard-peer `site` + `underlay` binding; `device_owner.go` for `zedrop-*` sinks
- `internal/component/sysrib` (and `locrib` / `bgp-rib`) - candidate-site reachability feed (C-4b) and R141 AD 200 check

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Judged at implementation |
| No unintended coupling (components stay isolated) | No | Judged at implementation |
| No duplicated functionality (extends existing, does not recreate) | No | C-6 unifies SLA condition syntax in `when` across `spec-sla-3` and `sdwan` |
| Zero-copy preserved where applicable (refs, not copies) | No | No packet path in Ze userspace is touched |
| Registration over hardcoding, outbound | No | Judged at implementation |
| Registration over hardcoding, inbound | No | Judged at implementation |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Candidate site routes carry the outgoing tunnel interface for every supported protocol (static, BGP, OSPF, IS-IS), internal and forked | `sysrib.resolveMember` populates `Interface` for resolved gateways; direct device routes set it directly | Multi-site join misses routes; traffic is dropped | Child 1 verifies every protocol producer and forked `sysrib` | unvalidated |
| A-2 | One active path per `(site, profile)` is enough at first; ECMP sharing across multiple tunnels can wait | MEF 70.2 speaks of the path chosen for a flow | Nexthop objects become nexthop groups (which `RTM_NEWNEXTHOP` already supports) | Child 3 design gate | unvalidated |
| A-3 | Encryption status comes from tunnel kind (`xfrm`, `wireguard`) plus active IPsec SA coverage for GRE-over-IPsec | Ze's interface and IKE subsystems | GRE-over-IPsec would be falsely rejected as unencrypted | Child 1 verifies IPsec SA correlation | unvalidated |
| A-4 | Profile count stays small (tens, not thousands), and Linux nexthop objects keep failover O(1) | Branch/hub configs have 3-16 profiles | Without nexthop objects, `prefixes × profiles` rewrites stall failover | Child 3 measures 10,000 prefixes × 5 profiles | unvalidated |
| A-5 | First version supports one SD-WAN service in the default instance (C-1a) | `grouping sdwan-instance-config` follows `bgp-instance-config` | Future VRF multi-SWVC augments `network instance` with zero config break | C-1 (decided: a) | confirmed |
| A-6 | Point-to-point L3 tunnels (`xfrm`, `gre`, `ipip`, `sit`, `ip6tnl`, single-peer or per-peer `wireguard`) can forward via device routes; L2/multipoint tunnels (`gretap`, `vxlan`) require a known tunnel-side gateway IP | Linux routing behavior | Writing a device-only route on `vxlan` or `gretap` fails ARP/NDP resolution | Child 1 enforces gateway presence or restricts SD-WAN paths to L3 point-to-point tunnels | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A packet escapes its policy through a later rule or the `main` table | Test removing every allowed path still sees packets leave | Mandatory explicit `accept` on `sdwan` rules; every profile table and the discard table route unmatched destinations to `zedrop-*` sinks; G-3 tests removing paths one by one |
| R-2 | A withdrawn site prefix falls through to the local breakout default route, leaking private traffic onto the Internet | Packet for a withdrawn corporate prefix seen on `wan0` | Explicit `private-prefixes` routes to `zedrop-privdrop` installed in every breakout-enabled profile table (Child 4 AC-4) |
| R-3 | Outer tunnel traffic (`xfrm`, `gre`, `wg`) routes out a different WAN link than its declared `underlay` (e.g., when `wan0` drops and `wwan0` has a default route) | ESP/GRE/WG outer packets appear on `wwan0` despite `underlay wan0` | Underlay source-routing guard (reusing `IPsecSourceGuardTables` pattern) + `ze_sdwan` egress check + `ze doctor` check |
| R-4 | Catch-all `rule rest { then { drop; } }` drops router SSH, DHCPv4/v6, IPv6 ND, OSPF/VRRP, or LAN-to-LAN traffic | IPv6 host loses neighbor reachability or operator loses SSH | On SD-WAN `policy route`s, trailing catch-all `drop;` routes through the post-`local` discard table after `ip rule 0` (`local`), never raw `prerouting` `drop`; Child 2 tests SSH, DHCP, and IPv6 ND explicitly |
| R-5 | Per-prefix netlink route rewrites stall failover at 10,000+ prefixes | Failover exceeds target bound in Child 3 AC-11 | Linux nexthop objects (`nhid`) per `(site, profile)` make failover O(1) |
| R-6 | Moving a NATed Internet flow to another WAN link breaks existing TCP sessions | Active download resets when primary WAN recovers or SLA switches | `ze_sdwan` stateful `connmark` pinning keeps established flows on their egress WAN until that WAN fails (Child 4) |
| R-7 | `policy-routes` and `sdwan` startup/reload failure leaves LAN traffic forwarding unmanaged on `main` | LAN traffic leaves on `main` when `sdwan` config is refused | Follow 2026-12-23 `policy route` ruling (`docs/architecture/core-design.md`): refused config runs the earlier accepted config; never drop `sdwan` silently at boot |
| R-8 | Dual-hub prefix blackholes when globally winning site loses its private path while second site still has one | Private traffic drops during active/standby DC MPLS outage | Candidate-site reachability feed (C-4b) lets each profile pick the best site that has an allowed live tunnel |
| R-9 | Non-iBGP overlay routes (eBGP, OSPF, IS-IS, static) beat local UNI routes, violating MEF 70.2 R141 | Local customer prefix overwritten by remote site route | Child 1 verifies and enforces/warns on distance 200 for overlay routes over SD-WAN tunnels |
| R-10 | `policy route` grows two competing dynamic steering syntaxes (`path-group` vs `sdwan`) | Divergent syntax mixing conditions into `then` | Resolved up front in C-6: `spec-sla-3` redesigned to `when { sla <probe> <state>; }` + flat `then` actions |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | With an `sdwan` block: LAN traffic is dropped, leaks across wrong underlay/Internet, or loses local control protocols (IPv6 ND/DHCP). Without one: nothing (apart from shared prerequisites, which are tested independently). |
| How is it reverted? | Delete the rules that name `sdwan` and the `sdwan` blocks in one commit. |
| Who else touches this path? | `policy-routes`, `firewall`, `networkinstance`, `ike` source guard, and `spec-sla-3` share the mark, table, priority, and `ze_pr` surfaces. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| One site, two paths, one profile, and a `policy route` rule naming it | → | nexthop/table writer and policy routing | `test/policy/sdwan-private-only.ci`, owned by Child 3 |
| `show sdwan site` | → | site join | `test/plugin/sdwan-show-site.ci`, owned by Child 1 |

## Acceptance Criteria

Each child carries its own criteria. These hold over the whole set.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The branch configuration of `docs/research/sdwan-design.md`, with `head-office` announcing `10.1.0.0/16` | Each row of the "Worked packets" table (including SSH, DHCP, IPv6 ND, unknown-source drop, single-profile overlay+breakout, and withdrawn-prefix fail-closed) has the exact result stated, seen on the wire | Traffic between the router and its own neighbors outside SD-WAN access ports is unaffected |
| AC-2 | `10.1.0.0/16` moves from `hub-1` to `hub-2`, or both advertise it with unequal cost and `hub-1` loses its private path (C-4b) | Packets to `10.1.0.0/16` are captured leaving over `hub-2`'s allowed live tunnel and reaching the destination, requiring zero configuration edits | In-flight packets at the moment of switchover may be lost |
| AC-3 | The only path a policy allows goes down (link down or IPsec SA down) | The flow is dropped silently at `zedrop-nopath`, never leaks onto another underlay, and `show sdwan` reports the reason and exact packet/byte count (C-5a) | Flows of other profiles continue on the site's other allowed paths |
| AC-4 | The operator asks which path a source, destination, protocol, port, and DSCP would get | The answer names the rule, profile, site, and path, and for each rejected path the criterion that rejected it | None: the query changes no state |
| AC-5 | The `sdwan` block is deleted while a rule still names a profile; then the rules are deleted too | The first commit is refused, naming the rules. After the second, LAN traffic follows `main` again, and `show` and the kernel hold no leftover `sdwan` tables, nexthops, `zedrop-*` sinks, or `ze_sdwan` rules | Operator routes and ordinary `policy route` rules stay |
| AC-6 | The ledger, once Children 1 to 4 close | Each router-behavior row owned by Children 1 to 4 names a passing test | Rows of Child 5 and contract rows remain without one, and the ledger says so |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Sends voice only over private links | classifier, profile table, nexthop object, private tunnel | `test/policy/sdwan-private-only.ci` |
| 2 | Lets staff HTTPS reach both sites and Internet, while guests reach only Internet and withdrawn private prefixes never leak | classifier, single-profile overlay+breakout, `private-prefixes` guard, `ze_sdwan` NAT/connmark | `test/policy/sdwan-breakout-and-isolation.ci` |
| 3 | Unplugs primary fiber or drops IPsec SA | link/SA event, path filter, O(1) nexthop update | `test/policy/sdwan-path-failover.ci` |
| 4 | Asks why a host cannot reach a server | path-explanation command (AC-4) | `test/plugin/sdwan-explain-path.ci` |

## TDD Test Plan

### Unit Tests
Owned by the children.

| Test | Validates | Status |
|------|-----------|--------|
| `TestTableRangesAreDisjoint` (existing) | The new SD-WAN table range overlaps no other | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| DSCP in an application match (IPv4 and IPv6) | 0-63 | 63 | N/A | 64 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `sdwan-private-only` | `test/policy/` | Voice stays on private link and stops (counted at `zedrop-nopath`) when it fails | |
| `sdwan-breakout-and-isolation` | `test/policy/` | Staff HTTPS reaches site + Internet; withdrawn corporate prefix hits `zedrop-privdrop`; guest reaches Internet only; IPv6 ND/DHCP/SSH keep working | |
| `sdwan-path-failover` | `test/policy/` | Business traffic moves to backup link or standby hub without dropping unrelated flows | |
| `sdwan-explain-path` | `test/plugin/` | Operator sees why a path was chosen or rejected | |

## Subsystems changed
- `internal/core/iprule` - one new reserved table range for SD-WAN profile and discard tables
- `internal/plugins/policyroute` - mandatory explicit `accept`/`drop`/`continue` (prerequisite), dual-family `dscp` match, flat `sdwan <profile>` action, zone/tail-rule validation, and forked-mode parity
- `internal/component/sysrib` (and `locrib` / `bgp-rib`) - candidate-site reachability feed (C-4b) and R141 AD 200 check

The plugin itself is a new directory `internal/plugins/sdwan/`, created by Child 1 (alongside narrow YANG augments/owned-device registration on `internal/component/iface` and prerequisite dual-family IPv6 `MatchDSCP` + `ze_sdwan` contribution in `internal/component/firewall` and `internal/plugins/firewall/nft`, each handled by the owning child/prerequisite spec).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/sdwan/yang/` (`grouping sdwan-instance-config`) plus compound-gated augment packages per `feature-gates.md` |
| YANG validation constraints | Yes | Enumerations for underlay, billing, encryption, transport; DSCP range; non-overlapping zones |
| YANG custom validators | Yes | Profile reference; tunnel `underlay` binding; `private-prefixes` guard on breakout; tail `rule <name> { then { drop; } }`; explicit disposition |
| CLI commands/flags | Yes | `show sdwan` and its children, Child 1 onward |
| CLI grammar (keyword before value) | Yes | Settled in Child 1 against `ai/rules/cli.md` |
| Editor autocomplete | Yes | Profile names, site names, underlay interfaces |
| Functional test for new RPC/API | Yes | The Functional Tests table |
| Pipe completeness | Yes | `show sdwan` uses the standard pipes |
| Env var registration | No | No `environment/` leaf planned |
| Doctor check for runtime dependencies | Yes | Kernel support for nexthop objects, marks, rules, tables, and `zedrop-*` dummy devices |
| Doctor code per problem class | Yes | Tunnel routing off declared underlay; IPsec SA down on UP `xfrm`; profile with no usable path; non-200 overlay AD (R141); missing breakout NAT |
| Prometheus counters/metrics | Yes | Drops per profile and reason (C-5a); picked path per site and profile; nexthop/failover counts |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP wire change |

### Documentation Update Checklist (BLOCKING)
The rows say what is owed when each child lands; each child edits its own pages in the phase that makes them true.

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence, or level changed? | Yes | new `features/` declaration for SD-WAN |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | new SD-WAN guide under `docs/guide/` |
| 7 | Wire format changed? | No | No protocol message changes |
| 8 | Plugin SDK/protocol changed? | Yes | Narrow internal candidate-site route event (C-4b) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | MEF 70.2 is not an RFC and is not enrolled |
| 10 | Test infrastructure changed? | No | Existing runner suffices |
| 11 | Adds, completes, or removes something a comparison with other router software lists? | Yes | `website/compare/nos.md` |
| 12 | Internal architecture changed? | Yes | new design page under `docs/architecture/` |
| 13 | Route metadata keys added/changed? | No | None planned |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/firewall/README.md`, `docs/architecture/rib/unified-locrib.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | New area |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/policyroute/policy-routing.md` | Reserved ranges by construction | `internal/core/iprule` | "Each is declared once in" | agrees | The new table range is declared beside the existing ones and passes `TestTableRangesAreDisjoint` |
| `docs/architecture/policyroute/policy-routing.md` | One table of rule priorities | `internal/core/iprule` | "The layout is the same on every router, with a named instance and without, and every" | agrees | Uses existing `DefaultPolicyPriorities` (`10000..19999`), keeping `LocalPriority = 0` ahead of SD-WAN tables |
| `docs/architecture/policyroute/policy-routing.md` | Explicit disposition and routing target per rule | `internal/plugins/policyroute` | "Every rule MUST state one explicit disposition (`accept`, `drop`, or `continue`):" | departs | **Before:** routing targets are limited to `table` or `next-hop`, and `drop` emits `firewall.Drop{}` in `ze_pr`. **After:** `sdwan <profile>` joins `table` and `next-hop` paired with explicit `accept`, and on an SD-WAN `policy route` the trailing catch-all `drop;` lowers through the post-`local` discard routing table instead of raw `prerouting` `firewall.Drop{}` |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `internal/plugins/policyroute` | "Every `policy route` rule must declare an explicit disposition (`accept`, `drop`, or `continue`), separating rule termination (`accept`, `continue`) from optional routing targets (`table`, `next-hop`) and fixing `buildActions` so `accept` emits `firewall.Accept{}` after marking." | agrees | Every SD-WAN `policy route` rule declares explicit `accept`, `drop`, or `continue`, pairing `sdwan <profile>` with `accept;` and trailing catch-all with `drop;` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | An MEF zone is an address group; there is no `zone` block |
| `docs/architecture/firewall/README.md` | Marks reserved for Ze's routing | `internal/core/iprule` | "A routing rule reads the mark whichever chain wrote it, so the check covers every chain" | agrees | Uses `PolicyRouteMarks`, so existing firewall mark checks cover it |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/sysrib` | "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side" | agrees | `sdwan` introduces no BGP RIB wire family mismatch; Loc-RIB and reactor family parity stays unchanged |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/sysrib` | "[RFC4271-4.1-1] [MUST] This 16-octet field is included for compatibility; it MUST be set to all ones." | agrees | BGP-4 wire behavior, path selection, and attribute handling remain unchanged; C-4b reads candidate sites without changing RFC 4271 message formats or decision rules |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "The pipe wins: a command path names the subject and stops" | agrees | `show sdwan` and its singular children stop at the subject and support standard pipe operations |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "Every pipe operation has a generic implementation that works on any answer." | agrees | SD-WAN show commands never override generic formatting, paging, save, or log pipes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | BGP graceful restart markers are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "a list holding a single object renders vertically as key-value rows" | agrees | SD-WAN show commands return standard record/list shapes for shared renderers |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | BGP commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "no `request interface` command" | agrees | No interface mutation commands are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Shell `ze interface` commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "Each operational subject owns one rich, logically nested data tree." | agrees | `show sdwan` and child subjects expose nested operational trees |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | No path-baked status or summary subcommands are added under `show sdwan` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Structured JSON/YAML/NDJSON/raw shapes do not depend on terminal width |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Every `show sdwan` list returns row objects carrying identity fields such as `name`, never identity-keyed maps |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | BGP peer-row commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | BGP route rows are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "Every command that has `\| limit` keys declares one default selector" | agrees | Any `\| limit` keys on `show sdwan` children declare one typed default selector |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "When the one word typed after a command names a view that command registers" | agrees | Dispatcher child/view/selector precedence is preserved unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "A word left over after a command's declared grammar" | agrees | Extra trailing tokens are refused by the dispatcher |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Every `\| limit` key declares its value type |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key" | agrees | BGP family limit keys are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No legacy spelling aliases are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | `show sdwan` child subjects and views never share names |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "A configured object whose name is the word of a child command" | agrees | Configured SD-WAN profile/site names reuse the shared child-command warning rules |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "The one word typed after `show bgp rib` is an IP form" | agrees | `show bgp rib` and `show rib` are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | Pre/post pipe ordering stays unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | `show sdwan site` and sibling subcommands are singular |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | `show sdwan site` answers row lists directly so pipes operate on rows |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "`show bgp \| summary` answers the BGP summary" | agrees | BGP summary is untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | BGP summary state cells are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | Operational rows identify configured entries via `name` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute`, `internal/component/sysrib` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | Every `show sdwan` key and heading uses lowercase kebab-case with no display-only heading override |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means" | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "we also want to be able to filter per the destination ip (ip)" | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "On `show bgp peer`, `name` selects a configured name only." | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/sysrib` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | BGP commit announcements are untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Static policy groups hold values without per-entry expiry." | agrees | Static `policy address-group` zones keep permanent membership |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Dynamic policy group semantics are untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Dynamic address-group expiry is untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "restrict each `dynamic` address group to at most one firewall table" | agrees | `ze_pr` and `ze_sdwan` introduce no cross-table dynamic group |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | Contributing `ze_sdwan` or updating `ze_pr` leaves dynamic groups on other tables untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/policyroute` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `sdwan` and `policyroute` validate config statically in query mode without starting run loops |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/policyroute` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | `sdwan` leaves routing plugin Option B2 intact and uses `grouping sdwan-instance-config` (C-1a) for future VRF support |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute` | "Replace `firewall domain-group` with an address group" | agrees | MEF zones reuse `policy address-group` directly |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute` | "Move the bounded change log for sourced address groups" | agrees | Sourced address-group history in `statestore` is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/sysrib` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Any candidate-site feed and RPC/engine ops declare explicit `Sends`/`Receives` or `BusExemptReason` |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/sysrib` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Link, SA, and candidate-site events rely on lossless EventBus delivery |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/sysrib` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Boot optional-dependency failure handling is unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/sysrib` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | ExaBGP `AS_SET` grants are untouched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "The short form at the edge of the tree is a screen display only." | agrees | `sdwan` blocks use standard YANG formatting rules |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Grouped list screen collapsing stays unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A validation hint whose line is the line that opens a context" | agrees | Context header validation hint placement stays unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | `inactive:` key uniqueness stays unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | `ze config edit -f` behavior stays unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | BGP TCP-MD5 configuration stays unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | BGP dynamic group range overlap check stays unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/sysrib` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | BGP watchdog route handling stays unchanged |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/sysrib` | "A keyed `\| limit` key that declares a value check completes its value from that declaration" | agrees | Tab completion on `\| limit` keys uses typed declarations |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/sysrib` | "The RIB owes no order between different prefixes it sends together" | agrees | Cross-prefix RIB output ordering assumptions are preserved |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order." | agrees | Startup sequencing stays unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | Distance-ordered startup stays unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Start configured SSH without waiting for VPP firewall programming. Enforce service access rules from the first connection." | agrees | SSH startup and access enforcement stay unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | Protocol start staggering stays unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits." | agrees | Configuration apply ordering stays unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib` | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | BGP apply distance ordering stays unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | An `sdwan` block follows the same rule: a refused block runs the earlier accepted config instead |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | SD-WAN programs only the Linux kernel, so commits are refused while interfaces run on VPP |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Data-plane mismatch verdicts stay uniform across startup, commit, reload, and validate |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | VPP firewall verifier rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | `sdwan` and `policyroute` declare `kernel` as their data plane |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | BGP export next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | BGP policy statements are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | BGP engine filter steps are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address)" | agrees | BGP export next-hop provenance is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | BGP next-hop attributes are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | BGP originated-route next-hop rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Every automatic filter-chain member Ze inserts" | agrees | Implied filter-chain display is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Additional services keep non-fatal startup behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Startup data-plane mismatch behavior is preserved unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Essential services keep holding the boot |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Plugin mandatory defaults remain unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Mandatory-plugin failure handling stays unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above. Configuration apply order is independent of process startup." | agrees | `sdwan` and `policyroute` follow existing plugin failure handling |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor locking is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`)" | agrees | BGP reactor commands are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | BGP peer validation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP peer retry logic is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | `policy route` keeps leaf-list address fields |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration on `(mpls-fib, entry)`" | agrees | MPLS ingress arbitration is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | Built-in authorization profiles are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | BGP prefix-lists are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | BGP duplicate-router-id handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "When startup refuses the configuration text itself (including a refused value inside an additional or essential service, or a missing group in a policy route), Ze executes itself once and runs the last configuration that ran on this router whole" | agrees | Config rescue preserves SD-WAN and `policy route` traffic rules safely across invalid startup edits |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/sysrib` | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included." | agrees | BGP LLGR stale route distribution is untouched |

## Design presentation

### What changes

An operator continues sorting traffic with `policy route`, using explicit
disposition (`accept`, `drop`, `continue`) and flat `then { sdwan <profile>; accept; }`
(with `when { sla <probe> <state>; }` in `spec-sla-3` for simple multi-WAN
failover). WAN interfaces declare underlay attributes; tunnels and WireGuard
peers declare `site` and `underlay`. Top-level `sdwan` (`grouping sdwan-instance-config`,
matching `bgp-instance-config` for future VRF expansion) holds `private-prefixes`
and path profiles. Routing supplies candidate sites per prefix (supporting
active/standby dual-hub failover), profiles filter live tunnels into O(1) Linux
nexthop objects, 5 owned `zedrop-*` dummy sinks count drops cleanly, and a
reserved `ze_sdwan` firewall table counts drops by `(mark, oif)` and enforces
R56, R178, and stateful breakout `connmark` pinning. Full configuration, diagram,
and worked packets live in `docs/research/sdwan-design.md`.

### Before and after

1. **Before:** Ze has individual routing protocols, IPsec/WireGuard/GRE tunnels, firewall, and static `policy route` rules, with no concept of SD-WAN sites, MEF 70.2 policies, underlay-pinned link selection, or active/standby dual-hub failover.
2. **After:** Ze operators declare WAN underlay properties on interfaces, site + underlay bindings on tunnels/peers, and SD-WAN profiles + `private-prefixes` under top-level `sdwan`, steering LAN traffic via standard `policy route` rules with explicit `accept`/`drop` and full MEF 70.2 fail-closed isolation.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Complete `sdwan` block with its own zones, applications, and assignments (first proposal) | Duplicated `policy address-group` and `policy route` |
| `then { path-group { ... } }` inside `policy route` (C-6) | Mixed SLA conditions into `then` instead of `when`; replaced by `when { sla <probe> <state>; }` |
| Nested `then { sdwan { profile ...; } }` or `sdwan { discard; }` | `then` actions in Ze are flat; flat `then { sdwan <profile>; accept; }` and explicit `rule rest { then { drop; } }` keep one uniform syntax |
| Raw `prerouting` `drop` in `ze_pr` for `rule rest` | Runs before `ip rule 0` (`local`), breaking IPv6 ND, DHCP, multicast control protocols, and router SSH |
| Reading only single-winner `BestChangeEntry` for multi-hub networks (C-4a) | Blackholes unequal-cost active/standby dual-hub prefixes whenever the primary site loses its policy-compliant tunnel while the standby site still has one |
| Separate overlay-only and breakout-only profiles | Violates MEF 70.2 R52-R55 and forces two rules per application |
| Per-prefix netlink route rewrites on failover | O(prefixes × profiles) rewrite storm; Linux nexthop objects give O(1) failover |
| Bare `RTN_BLACKHOLE` routes for per-reason drop counters (C-5b) | Kernel blackhole routes have no per-route or per-reason counters |
| Relying on static analysis of operator nftables chains for R56 and R178 | Fragile and prone to false assurance; `ze_sdwan` enforces them deterministically |
| Forwarding in eBPF | Second forwarding engine beside the kernel's |

### Documents departed from

`docs/architecture/policyroute/policy-routing.md`, "Explicit disposition and routing target per rule":

- **Before:** Only `table` and `next-hop` are routing targets, and `drop` emits `firewall.Drop{}` in `ze_pr` (`inet prerouting`, priority `-150`).
- **After:** Flat `sdwan <profile>` joins the routing targets paired with explicit `accept`, and on an SD-WAN `policy route` the trailing catch-all `drop;` marks for the post-`local` discard routing table (`zedrop-unmatched`) rather than raw `prerouting` `firewall.Drop{}` so IPv6 ND, DHCP, multicast control protocols, and router SSH keep working.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | How many separate SD-WAN services one router carries | (a) Top-level `sdwan { ... }` backed by reusable `grouping sdwan-instance-config` for the default instance, augmenting `network { instance <name> { sdwan { ... } } }` later when firewall supports VRFs (zero config break, matches `bgp-instance-config`); (b) a named `service <name>` list from day one | **(a)** (Thomas, 2026-12-27) |
| C-2 | Where configuration lives | (a) Traffic in `policy route`; underlay and site on `interface`; profiles and `private-prefixes` under top-level `sdwan` (matches `bfd {}` and `sla {}`); (b) profiles under `policy` with no `sdwan` root | **(a)** (Thomas, 2026-12-27) |
| C-3 | Default-discard on a policy route using `sdwan` | (a) Refuse commits unless the route ends with explicit `rule <name> { then { drop; } }` (lowered through the post-`local` discard table after `ip rule 0` `local`, preserving SSH, DHCP, and IPv6 ND); (b) implicit discard; (c) fall through to `main` (breaks MEF 70.2) | **(a)** (Thomas, 2026-12-27) |
| C-4 | Multi-site / redundant-hub prefix reachability | (a) `best-change` + `ECMPPaths` only; (b) build a narrow internal candidate-site route feed across `bgp-rib` / `locrib` / `sysrib` so unequal-cost active/standby dual-hub policy failover works in v1 | **(b)** (Thomas, 2026-12-27) |
| C-5 | Per-reason drop counting (G-3 / AC-3) | (a) 5 fixed owned Linux dummy sink devices (`zedrop-nopath`, `zedrop-nobreakout`, `zedrop-unmatched`, `zedrop-privdrop`, `zedrop-overlay`) registered via `internal/component/iface/device_owner.go`, paired with `ze_sdwan` forward counters by `(mark, oif)` (`rtnl_link_stats64` O(1) counters, silent discard); (b) bare `RTN_BLACKHOLE` routes without per-reason packet counters | **(a)** (Thomas, 2026-12-27) |
| C-6 | `policy route` syntax, rule termination, and coexistence with `spec-sla-3-policy-routing.md` (`then path-group`) | Redesign `spec-sla-3` so SLA failure/health lives in `when { sla <probe> <state>; }` (not `then path-group`); flatten SD-WAN rule action to `then { sdwan <profile>; accept; }` (no nested `{ profile ...; }`, no `sdwan { discard; }`); make explicit `accept` / `drop` / `continue` mandatory on every `policy route` rule (fixing `translate.go` silent fallthrough) | **Settled** (Thomas, 2026-12-27) |

## Implementation Steps

1. **Prerequisites (public):** Mandatory explicit `accept`/`drop`/`continue` in `policyroute` (fixing `translate.go`); redesign `spec-sla-3` to `when { sla <probe> <state>; }`; dual-family IPv6 `MatchDSCP` in `firewall`/`nft`; `policy-routes` migration off `RunsInProcessOnly` onto `p.FirewallTablesReplace`; Linux nexthop-object netlink helper.
2. **Phase: Wiring (MANDATORY FIRST)** -- Child 1 registers `internal/plugins/sdwan`, config augments (`grouping sdwan-instance-config`), underlay pinning, liveness, candidate-site feed (C-4b), and `show sdwan site`
   - Tests: `sdwan-show-site`
   - Verify: command answers from the running daemon
3. **Phase: Classification & Zones** -- Child 2
4. **Phase: Policy, Nexthops, Sinks & Paths** -- Child 3, the first that moves a packet
5. **Phase: Breakout & `ze_sdwan` Guards** -- Child 4
6. **Phase: Measurement-Driven Criteria** -- Child 5, after `spec-sla-1` lands

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Each router-behavior row of the ledger has an owner closed with a passing test |
| Feature completeness | All four user stories pass on one configuration, not four |
| Correctness | No packet leaves by a policy-rejected path, no withdrawn corporate prefix leaks to breakout, and IPv6 ND/DHCP/SSH keep working |
| Naming | No addresses or tunnel lists duplicated under `sdwan`; explicit `underlay` binds tunnels cleanly across `xfrm`, `gre`, `vxlan`, and `wireguard`; flat `then { sdwan <profile>; accept; }` |
| Data flow | Protocol ranking stays in Loc-RIB; failover uses O(1) nexthop updates |
| Operator errors and doctor codes | Each refusal names the leaf and the exact command that fixes it |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Five closed children | Each child's own closure |
| Ledger with a test per router row | Only Child 5 and contract rows left without one |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Fail open | Boot, reload, plugin stop, withdrawn corporate prefix, or tunnel/SA failure forwarding LAN traffic outside policy |
| False assurance | `xfrm dev` or GRE routing outer packets over a different underlay; GRE-over-IPsec misclassified; unverified operator firewall rules |
| Control-plane lockout | Tail `drop;` blocking SSH, DHCP, IPv6 ND, or IGP/BGP |
| Resource exhaustion | Profile/table/nexthop limits bounded and enforced at verify |

### Failure Routing
| Failure | Route To |
|---------|----------|
| A-4 wrong | Child 3 returns to design |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- MEF 70.2 recommends performance-based path choice; it does not require it. Tenders do.
- MEF 70.2 gives recommended criteria mandatory defaults, so leaving the zone criterion out still changes which traffic is allowed.
- Putting the SD-WAN `policy route` catch-all `drop;` through a post-`local` discard routing table after `ip rule 0` (`local`) preserves IPv6 ND, DHCP, multicast control traffic, and router SSH with standard `drop;` syntax.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `grouping sdwan-instance-config` at top-level `sdwan` (C-1a, C-2a) | Named `service` list; profiles under `policy` | Matches `bgp-instance-config`, `bfd {}`, `sla {}`; future VRF support augments `network instance` with zero config break |
| Explicit `accept`/`drop`/`continue` + flat `then { sdwan <profile>; accept; }` (C-3a, C-6) | `then path-group`; nested `sdwan { profile ...; }`; `sdwan { discard; }`; implicit fallthrough | Conditions belong in `when`, `then` stays flat, fixes `translate.go` silent-fallthrough bug, and trailing `drop;` stays standard |
| Post-`local` discard table for SD-WAN catch-all `drop;` | Raw `prerouting` `drop` in `ze_pr` | Runs after `ip rule 0` (`local`), so IPv6 ND, DHCP, multicast routing, and SSH keep working |
| Narrow internal candidate-site route feed across `bgp-rib`/`locrib`/`sysrib` (C-4b) | Single-winner `best-change` only | Enables active/standby unequal-cost dual-hub policy failover in v1 |
| One route table per profile + Linux nexthop objects (`nhid`) + 5 owned `zedrop-*` sinks (C-5a) | Bare `RTN_BLACKHOLE` routes; per-prefix route rewrites | O(1) failover at 10k+ prefixes and exact per-`(profile, reason)` counters with silent discard |
| Single profile supports both overlay and breakout + `private-prefixes` guard | Separate overlay-only and breakout-only profiles | Matches MEF 70.2 R52-R55 and prevents withdrawn site prefixes from leaking to Internet |
| Explicit `underlay` leaf on tunnels + pinning enforcement | Relying solely on `local interface` / `xfrm dev` | Works for static `local ip`, VXLAN, WireGuard peers, and prevents outer ESP/GRE leaks when a WAN drops |
| Reserved `ze_sdwan` nftables table for drop counters, R56, R178, and NAT `connmark` | Static analysis of arbitrary operator firewall chains | Deterministic enforcement with no false assurance |

## Known Limitations
- One active path per `(site, profile)` at a time in v1 (A-2).
- IKE runs over IPv4 only today (`plan/post-release/features/spec-ike-ipv6-transport.md`), so an IPsec path needs an IPv4 underlay. IPv6 traffic inside the tunnel is in scope.
- One SD-WAN service in the default instance in v1 until firewall rules support named network instances (C-1a).

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-6 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
