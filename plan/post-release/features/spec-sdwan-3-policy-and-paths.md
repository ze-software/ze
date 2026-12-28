# Spec: sdwan-3-policy-and-paths

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Child of `spec-sdwan-0-umbrella.md`; same release reason. |
| RFC gaps | - |
| Depends | `spec-sdwan-1-underlays-and-sites.md`, `spec-sdwan-2-applications-and-zones.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

## Task

Add `sdwan profile` (which defines what a path must satisfy) and wire the flat
`then { sdwan <profile>; accept; }` action in `policy route`. For each
destination prefix, select the highest-ranked candidate site that has an allowed
live tunnel (C-4b), program one route table per profile using Linux nexthop
objects (`nhid`) for O(1) failover, and discard packets via five fixed owned
dummy sink devices (`zedrop-*`) counted per `(profile, reason)` in `ze_sdwan`
(C-5a). This is the first child that changes where a packet goes.

Ledger rows owned: R8 to R11, D1, R32 to R35 (without breakout), R38 to R46,
R58 to R65 (enforcement half), R84 to R87, R114, and R115 of
`docs/research/sdwan-mef-70.2-ledger.md`.

### External Prerequisites & Coordination

- **`policy-routes` forked-process parity and C-6:**
  `internal/plugins/policyroute/register.go` currently sets
  `RunsInProcessOnly: true`. Moving it onto `p.FirewallTablesReplace` is
  already designed in `plan/post-release/features/spec-sla-3-policy-routing.md`.
  Per C-6, `spec-sla-3` is redesigned to replace `then path-group` with
  `when { sla <probe> <state>; }` on ordinary `policy route` rules, while
  `policy-routes` and `sdwan` share the `p.FirewallTablesReplace` migration.
- **Linux nexthop objects:** Aligns with
  `docs/architecture/fib/README.md` (`internal/plugins/fib/kernel/nexthop_object_linux.go`,
  landed in `spec-fib-nexthop-objects-vpp-metric`) so each
  `(site, profile)` maps to one kernel nexthop ID (`RTM_NEWNEXTHOP`), avoiding
  O(prefixes × profiles) route-rewrite storms on failover.

## Scope

| Criterion | Values | When omitted |
|-----------|--------|--------------|
| `encryption` | `required-always`, `required-public-only`, `optional` | `optional` (R41); see open question 5 on safe-by-default refusal when a clear public path exists |
| `transport` | `private-only`, `any` | `any` (R43) |
| `billing` | `flat-rate-only`, `usage-based-only`, `any` | `any` |
| `backup` | `enabled`, `disabled` | `disabled` (R65) |
| `overlay` | `enabled`, `disabled` | `enabled` (Child 4 uses `overlay disabled` for breakout-only profiles such as guest Internet) |

Two MEF criteria remain outside the profile because Ze expresses them directly:

| MEF criterion | Written as |
|---------------|------------|
| Allowed destination zones | `destination-address @group` in the `policy route` rule (validated in Child 2) |
| Egress block (R85-R86, R114-R115) | Enforced toward the destination LAN interface (see open question 6) |

### Forwarding Table & Drop-Accounting Model

- **One route table per profile** (from the new SD-WAN reserved range in
  `internal/core/iprule`), plus **one shared SD-WAN discard table** for the
  trailing catch-all `rule <name> { then { drop; } }` on SD-WAN routes.
- **One Linux nexthop object (`nhid`) per `(site, profile)`** (pointing at the
  picked live tunnel, or at `zedrop-nopath` when no tunnel to that site
  qualifies). Every prefix routed to that site references that `nhid`, so
  tunnel/SA failover updates one nexthop object in O(1) time.
- **Active/standby multi-site failover (C-4b):** When a prefix is advertised by
  multiple sites (for example `hub-east` primary and `hub-west` standby) and
  the primary site has no path allowed by the profile, the prefix's route in
  that profile's table points at the highest-ranked alternate site's
  `(site, profile)` nexthop object that *does* have an allowed live path.
- **Per-reason drop counting (C-5a):** Five fixed Linux dummy sink devices
  (`zedrop-nopath`, `zedrop-nobreakout`, `zedrop-unmatched`, `zedrop-privdrop`,
  `zedrop-overlay`) are registered through Ze's owned-device registry
  (`internal/component/iface/device_owner.go`). Discarded routes point at the
  matching `zedrop-*` sink, and `ze_sdwan` (contributed via
  `p.FirewallTablesReplace`) counts packets and bytes by `(mark, oif)` for
  exact per-`(profile, reason)` counters with silent discard (no ICMP errors).

## Acceptance Criteria (draft)

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A profile with `transport private-only`, and a site with one private and one public tunnel | Packets are seen only on the private tunnel |
| AC-2 | That private tunnel (or its IPsec SA) goes down | Packets route silently to `zedrop-nopath`, never appear on the public tunnel (during transition included), and `show sdwan` reports reason `no-allowed-path` with exact packet/byte counts (C-5a) |
| AC-3 | `encryption required-public-only`, with an IPsec path on a public link and a GRE path on a private link | Both are allowed; a plain GRE path on a public link is rejected |
| AC-4 | `encryption required-always` with only plain GRE up | Dropped at `zedrop-nopath` and counted |
| AC-5 | A backup tunnel and an ordinary tunnel, with `backup enabled` | Backup carries packets only while the ordinary path is unusable, and yields when it recovers |
| AC-6 | Same topology with `backup disabled` (default) | Dropped at `zedrop-nopath` while the ordinary path is unusable |
| AC-7 | Two sites (`hub-east` primary, `hub-west` standby, unequal cost) both advertise `10.1.0.0/16`; `hub-east` loses its private tunnel while `hub-west` keeps a private tunnel (C-4b) | `private-only` traffic moves automatically to `hub-west`'s private tunnel without blackholing |
| AC-8 | Two address groups at one site, with rules allowing only intra-group traffic, even when one route covers both | Cross-group traffic hits the trailing catch-all `drop;` rule and is dropped at `zedrop-unmatched` |
| AC-9 | Operator queries which path a packet tuple (src, dst, proto, port, DSCP) gets | Answer names the rule, profile, site, and path, and for every rejected path the criterion that rejected it |
| AC-10 | Daemon restarts while LAN traffic flows | No packet leaves against its policy between stop and complete tables |
| AC-11 | A path fails for a site carrying 10,000 prefixes across 5 profiles | Failover executes in O(1) nexthop updates; measured failover time meets the design bound |
| AC-12 | More profiles than the reserved table range holds | Commit is refused naming the count and limit |
| AC-13 | Ze starts with a refused `sdwan` block, or the plugin fails at boot | No LAN packet forwards outside policy; Ze runs the earlier accepted config per the 2026-12-23 `policy route` ruling (`docs/architecture/core-design.md`) |

## Open questions for the design phase

1. Tie-breaking among several equally allowed live paths before Child 5 adds
   SLA ranking (configured order vs explicit preference leaf).
2. Whether one active path per `(site, profile)` suffices in v1 (umbrella A-2),
   or nexthop groups with ECMP across equal-preference allowed tunnels are
   supported immediately.
3. Handling directly connected LAN-to-LAN subnets and forwarded multicast on an
   SD-WAN access port (shared with Child 2 Q1).
4. Header-field preservation (MEF 70.2 R9-R11, D1) verified across each tunnel
   encapsulation kind (`xfrm`, `gre`, `wireguard`, `ipip`, `ip6tnl`).
5. Safe-by-default tension on `encryption`: MEF 70.2 R41 defaults omitted
   `encryption` to `optional` (which can send private traffic in clear over a
   public link), whereas Ze's rule (`ai/META-DECISIONS.md`) refuses surprising
   exposure. Decide whether to refuse an omitted `encryption` leaf whenever an
   unencrypted public tunnel exists.
6. Egress block (R85-R86, R114-R115): decide whether `ze_sdwan` enforces egress
   drop directly or validates a narrow, exact operator firewall rule.
7. Exact cross-process IPC between `sdwan` and `policy-routes` for
   profile-to-table/mark resolution once `policy-routes` leaves
   `RunsInProcessOnly`.

## Mechanisms to start from

- `internal/core/iprule` for reserved table ranges, mark ranges, and `RuleLayout`
- `internal/component/iface/device_owner.go` for registering the 5 owned `zedrop-*` dummy sinks
- `docs/architecture/policyroute/policy-routing.md` for make-before-break
  installs, undos, and queued firewall reconciles
- `docs/architecture/fib/README.md` (`internal/plugins/fib/kernel/nexthop_object_linux.go`,
  landed in `spec-fib-nexthop-objects-vpp-metric`) for Linux nexthop object netlink helpers
- `plan/post-release/features/spec-sla-3-policy-routing.md` for `p.FirewallTablesReplace`
  and `policy-routes` forked-process parity
