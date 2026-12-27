# Spec: sdwan-1-underlays-and-sites

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Child of `spec-sdwan-0-umbrella.md`; same release reason. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

## Task

Give Ze a complete, verified model of the WAN and remote sites: register the
`sdwan` plugin with reusable `grouping sdwan-instance-config` (C-1a, C-2a),
track which underlay links exist and their attributes, bind tunnels and
WireGuard peers to sites and underlays, verify transport liveness and underlay
pinning, enforce/verify R141 AD 200, and map prefixes to all candidate reaching
sites via a narrow internal candidate-site route feed (C-4b). Nothing is
forwarded differently yet.

An operator can run `show sdwan site` and see, for each site, its paths with
their underlay, encryption status, live transport state, and the primary and
alternate prefixes routing places there.

Ledger rows owned: R1 to R6, R12, R141, R142, and the whole "Access port
behavior" table of `docs/research/sdwan-mef-70.2-ledger.md`.

## Scope

| Item | Meaning |
|------|---------|
| Config shape (C-1a, C-2a) | Top-level `sdwan { ... }` backed by reusable `grouping sdwan-instance-config` so future VRF multi-SWVC augments `network { instance <name> { sdwan { ... } } }` with zero config break. |
| Underlay | An `sdwan` block on the WAN interface: `underlay` (`public` or `private`, defaulting to `public`), `billing` (`flat-rate` or `usage-based`), `backup` (`enabled` or `disabled`), and `breakout` (`enabled` or `disabled`). |
| Site and underlay binding | An `sdwan { site <name>; underlay <wan-if>; }` block on tunnel interfaces (`xfrm`, `tunnel` GRE/IPIP/SIT/IP6TNL/VXLAN) and on `wireguard` peers. For `tunnel` with `local interface`, `underlay` defaults to that interface; for static `local ip`, VXLAN, WireGuard, and `xfrm`, `underlay` MUST be explicit because `local ip` and `local interface` are mutually exclusive, VXLAN refuses `local interface`, WireGuard has no underlay leaf, and Linux `xfrm dev` sets lookup scope rather than locking outer ESP egress. |
| Underlay pinning | Verify at commit and enforce at runtime (reusing the `IPsecSourceGuardTables` source-routing pattern + `ze doctor` drift check) that outer tunnel traffic leaves only over its declared `underlay`, never silently failing over onto a different WAN link. |
| Encryption status | IPsec (`xfrm`), WireGuard, and tunnels protected by an active IPsec SA (such as GRE-over-IPsec) count as encrypted; plain GRE, VXLAN, and IP-in-IP without IPsec count as unencrypted. |
| Path liveness | A path is usable only when its interface is UP *and* its transport is live (active IPsec SA for `xfrm`, active BFD/keepalive when configured), never on an admin-UP `xfrm` netdev with no live SA. |
| Multi-site candidate reachability (C-4b) | Narrow internal candidate-site route feed across `bgp-rib`, `locrib`, and `sysrib` mapping each prefix to the ordered list of all sites that can reach it (so unequal-cost active/standby dual-hub networks expose both primary and alternate sites), plus tunnel-side next-hop metadata where required. |
| R141 Administrative Distance 200 | Verify and enforce (or report via `ze doctor` / commit check) that overlay routes learned over SD-WAN tunnels carry administrative distance 200 relative to local customer UNI routes—not only when using `ibgp` (which defaults to 200), but also when using eBGP (20), OSPF (110), IS-IS (115), or static routes (10). |

Thomas, 2026-12-27: "again you are defining ip addresses under sdwan when it
should be under interface. can you find a better way ?" The `sdwan` module adds
these blocks to the interface tree by YANG augment (isolated in compound-gated
packages per `docs/architecture/plugin/feature-gates.md`).

## Acceptance Criteria (draft)

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Two tunnels name the same site, and routing announces `10.1.0.0/16` over one of them | `show sdwan site` lists `10.1.0.0/16` under that site and shows both tunnels with their underlay, encryption, and live state |
| AC-2 | `10.1.0.0/16` is advertised by both `hub-east` (preferred) and `hub-west` (standby, unequal cost) | `show sdwan site` lists `10.1.0.0/16` on both `hub-east` (primary) and `hub-west` (alternate) without a commit (C-4b) |
| AC-3 | BGP gives a recursive next hop resolved through a route leaving by a tunnel of the site | `10.1.0.0/16` is attributed to that site |
| AC-4 | A tunnel (static `local ip` GRE, VXLAN, `xfrm`, or WireGuard peer) names a `site` without a resolvable `underlay`, or names an `underlay` interface that has no `sdwan` block | The commit is refused, naming the exact leaf and fix |
| AC-5 | A tunnel declares `underlay wan0`, and the route to its remote endpoint would leave via `wan1` | Underlay pinning prevents outer leakage onto `wan1` and `ze doctor` reports the tunnel, declared underlay, and actual route |
| AC-6 | An `xfrm` interface is administratively UP while its IKEv2/IPsec SA is down, or a tunnel interface goes down | The path is reported as `down` with the exact reason (`ipsec-sa-down` or `link-down`) |
| AC-7 | A GRE tunnel protected by transport-mode IPsec SA | Recognized as encrypted while the SA is active, and reported unencrypted/down if the SA drops |
| AC-8 | An overlay route is learned over an SD-WAN tunnel via eBGP, OSPF, or static with distance lower than 200 | Reported or adjusted per the R141 design rule so local UNI routes keep precedence over remote site routes |
| AC-9 | The system RIB runs as a separate forked process | AC-1 to AC-3 hold unchanged |
| AC-10 | A configuration with no `sdwan` block anywhere | No `sdwan` plugin starts and no route, rule, or table changes |
| AC-11 | Each row of "Access port behavior" in the ledger | The row names the existing test that proves it, or the spec that owes it |

## Open questions for the design phase

1. Exact internal wire/RPC design for the C-4b candidate-site route feed across
   `bgp-rib`, `locrib`, and `sysrib` (preserving the single-owner routing-view
   rule and keeping raw RIB internals unexposed to third-party plugins).
2. How transport liveness subscribes cleanly to IKEv2/IPsec SA state
   (`internal/core/ipsecinventory` or EventBus) and BFD state in both internal
   and forked placements.
3. Whether L2/multipoint tunnels (`gretap`, `vxlan`) are accepted as SD-WAN
   paths only when a tunnel-side gateway IP is configured/learned, or refused in
   v1 in favor of L3 point-to-point tunnels.
4. During the moment routing moves a prefix between two tunnels of one site,
   preventing transient withdrawal from marking the prefix unreachable.
5. Whether R141 (distance 200 for overlay routes) is enforced automatically on
   routes learned over SD-WAN tunnels, or validated with a commit refusal /
   doctor finding when a non-iBGP overlay protocol uses distance < 200.

## Mechanisms to start from

- `docs/architecture/rib/unified-locrib.md` for Loc-RIB candidate paths,
  administrative distance (`internal/component/sysrib/yang/ze-rib-conf.yang`),
  and `docs/architecture/api/process-protocol.md`, "System routing views"
- `internal/component/iface/yang/ze-iface-conf.yang` for `tunnel`, `wireguard`,
  and `xfrm` interface kinds, plus `p.ResolveInterface` and
  `internal/core/iface/events`
- `internal/core/iprule` (`IPsecSourceGuardTables`) for underlay pinning
- `internal/core/ipsecinventory` for IPsec tunnel/SA state
- `docs/architecture/doctor-and-health-checks.md` for runtime doctor checks
