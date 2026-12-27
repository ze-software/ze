# Spec: sdwan-2-applications-and-zones

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Child of `spec-sdwan-0-umbrella.md`; same release reason. |
| RFC gaps | - |
| Depends | `spec-sdwan-1-underlays-and-sites.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-27 |

## Task

Make `policy route` able to express every zone and application of MEF 70.2
without duplicating policy concepts, leaving silent fallthroughs, or breaking
local control protocols. No new configuration block is introduced: a zone is a
`policy address-group`, an application is a `policy route` rule, and an
assignment is the rule's flat `sdwan <profile>` action paired with explicit
`accept`.

Thomas, 2026-12-27: "are we not recreating policy under sdwan ? can you check to
not duplicate concept in the configuration format please".

Ledger rows owned: R19 to R24, R26, R58 to R62 (zone-validation half), R88 to
R99, R103 to R107, R109 to R113, and D7 of `docs/research/sdwan-mef-70.2-ledger.md`.

### External Prerequisites

- **Mandatory explicit rule disposition (`accept`, `drop`, `continue`) in
  `internal/plugins/policyroute/`:** Today `translate.go` (`buildActions`)
  emits `firewall.SetMark` without `firewall.Accept{}` on `table` and `next-hop`
  rules, silently falling through to later rules. Every `policy route` rule must
  declare explicit `accept`, `drop`, or `continue` before Child 2 wires SD-WAN
  rules.
- **Dual-family IPv4+IPv6 `MatchDSCP`:** Today `MatchDSCP` in
  `internal/component/firewall` and `internal/plugins/firewall/nft` is
  IPv4-only (`ze-firewall-conf.yang`, `validate.go`, `lower_linux.go`). Dual-family
  IPv6 Traffic Class lowering must land in `firewall`/`nft` as a public
  prerequisite before AC-1 can pass for IPv6.
- **Removing `order` on `policy route`:** Today `policy route` sorts rules by
  the `order` leaf rather than written order. Removing `order` across the whole
  repository (paired with `plan/post-release/features/spec-config-list-entry-insert.md`)
  is a standalone public `policy route` change and NOT a blocker for this child;
  SD-WAN rules work deterministically with `order` until that public change lands.

## How MEF 70.2 is written in Ze

| MEF 70.2 | Ze | Change needed |
|----------|----|---------------|
| Zone (non-overlapping, at most one default) | `policy address-group` referenced as `source-address @group` | Validate at commit that source-zone address groups used across SD-WAN rules do not overlap (R19-R24), and require every SD-WAN rule to name a `source-address` |
| Application flow definition | A `policy route` rule | Add dual-family `dscp` match to `when` (sharing firewall's `dscp` once IPv6 lowering lands) |
| Named application | The rule's name | None |
| Definition order, first match wins | `policy route` rule order with explicit disposition | Uses existing `policy route` evaluation order (`order` leaf today; written order once the separate public `order`-removal spec lands), with explicit `accept` / `drop` / `continue` |
| Application flow group | Address and port groups, or rules sharing a profile | None |
| Assignment for one access port | `interface` of the `policy route` | None |
| Assignment of a policy | `then { sdwan <profile>; accept; }` | Flat `sdwan` leaf in `then` (wired with Child 3) |
| Reserved policy `Block` | `then { drop; }` | None |
| Unmatched transit traffic is dropped (without killing local control traffic) | Trailing catch-all `rule <name> { then { drop; } }` | Commit refused without it when the route uses `sdwan` (C-3a). On an SD-WAN route, that catch-all `drop;` lowers through the post-`local` discard table at `DefaultPolicyPriorities` (`10000..19999`), after `ip rule 0` (`local`), so IPv6 ND, DHCPv4/v6, multicast routing protocols, and router SSH are never broken |
| Default allowed destination zone is own zone (R62) | `destination-address @group` on non-breakout rules | Commit refuses a non-breakout SD-WAN rule that omits `destination-address` or widens it to `0.0.0.0/0` / `::/0` unintentionally |

## Acceptance Criteria (draft)

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A rule with `dscp 46`, over IPv4 and over IPv6 | Matches in both IPv4 and IPv6 (after dual-family `MatchDSCP` prerequisite) |
| AC-2 | The `dscp` leaf in `firewall` and in `policy route` | One shared YANG definition and lowering; both accept the same numeric and symbolic values |
| AC-3 | A `policy route` using `sdwan` with no trailing catch-all `then { drop; }` rule, or a rule missing explicit `accept`/`drop`/`continue` | Commit is refused and names the exact rule/leaf to add (under C-3a and C-6) |
| AC-4 | A `policy route` with no `sdwan` action | Behaves identically to today (with explicit disposition), including falling through to `main` when unmatched |
| AC-5 | Two `policy address-group`s used as source zones in SD-WAN rules overlap (for example `10.0.0.0/8` and `10.1.0.0/16`) | Commit is refused naming both groups and the overlapping prefix (MEF 70.2 R20) |
| AC-6 | An SD-WAN rule omits `source-address` (except the trailing catch-all `drop;` rule), or a non-breakout rule omits `destination-address` | Commit is refused naming the rule and required leaf (MEF 70.2 R22, R62) |
| AC-7 | With a trailing `rule rest { then { drop; } }` on an SD-WAN `policy route` on `lan0`, a LAN host performs IPv6 Neighbor Discovery (`ff02::1:ff00:0/104`, `fe80::/10`), DHCPv4/v6, and SSH to the router | All succeed via `ip rule 0` (`local`) before the SD-WAN discard table; unmatched transit packets (and packets from unknown source IPs outside every zone) are dropped at `zedrop-unmatched` |
| AC-8 | Each row of the MEF mapping table above | A test proves the MEF 70.2 behavior from the Ze configuration |

## Open questions for the design phase

1. Traffic between two directly connected local LAN interfaces (for example
   `lan0` to `lan1` or `dmz0`): `ip rule 0` (`local`) covers only the router's
   own addresses, not connected subnets on other LAN ports. Decide whether local
   intra-zone connected subnets are installed in profile tables or explicitly
   accepted by operator rules.
2. An IP fragment carries no L4 port, so trailing fragments may not match a
   port-bearing rule. Decide whether conntrack/defragmentation or an explicit
   fragment rule applies.
3. MEF 70.2 R97 matches arbitrary IP protocol numbers (0-255); `policy route`
   currently accepts named protocols. Check whether numeric protocol support is
   needed in shared `fw:transport-match`.
4. Whether replies to a connection initiated from another site follow their own
   ingress rule or stick to the connection's path (shared with Child 3/4).
5. How named applications spanning several rules aggregate per-application
   counters for operational reporting.

## Mechanisms to start from

- `docs/guide/policy-routing.md` and
  `docs/architecture/policyroute/policy-routing.md`
- `internal/plugins/policyroute/translate.go` (`buildActions`)
- `internal/core/iprule/priorities.go` (`LocalPriority = 0` ahead of
  `DefaultPolicyPriorities = 10000..19999`)
- `internal/component/firewall/yang/ze-firewall-conf.yang`, `validate.go`, and
  `internal/plugins/firewall/nft/lower_linux.go` (`transport-match` and `MatchDSCP`)
- `docs/architecture/config/yang-config-design.md`, "Design decisions", for
  `policy address-group` and shared-definition rulings
