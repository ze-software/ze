# Spec: Transparent-Proxy Interception and Policy-Routing Primitives (Umbrella)

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin \| config \| cli |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | New post-release capability set coordinating four modular Linux firewall and policy-routing primitives for nftables TPROXY interception, packet-mark routing without mark rewriting, composite/external bypass sets, and `inet` FIB/MSS parity |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Transparent-proxy deployments intercept client TCP/UDP traffic arriving on VPN or LAN interfaces using a Linux nftables `family inet` prerouting filter/mangle chain paired with Linux policy routing (`ip rule` + a dedicated routing table with a `local` route).

The **three minimum requirements** (avoiding a forced "match mark -> rewrite mark -> route on rewritten mark" model) are:

1. Use TPROXY to deliver packets to a local transparent-proxy IP and port without NAT (`tproxy ip to 127.0.0.1:<port>`).
2. Mark packets (`meta mark set 0x1`, `meta mark set 0x10`).
3. Route marked packets directly based on existing marks (`ip rule add priority 200 fwmark 0x1 lookup 100` + `ip route add local 0.0.0.0/0 dev lo table 100`).

Beyond that minimum bar, full transparent-proxy deployments also benefit from concatenated `(source, destination)` interval bypass sets, externally-populated bypass sets preserved across reloads, `inet`-family negated FIB destination-type transit marking (`fib daddr type != { local, broadcast, multicast } meta mark set 0x10`), ECN-safe masked TCP flag matching (`syn/syn,rst`) with clamped-only MSS counters, and an optional VRF target for non-intercepted transit traffic.

This umbrella splits the capability into four clean, independently shippable child specs — separating the **Minimum Viable Interception Path (Children 1 + 2)** from **Extended Set and Parity Capabilities (Children 3 + 4 + existing VRF umbrella)**.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/firewall/model.go` - Supports `family inet`, prerouting filter chains, `input-interface`, protocol/port/address-group matching, `mark-set`, and `tcp-mss-set`; lacks `MatchSocketTransparent`, `ActionTProxy`, `MatchSetPair`, `External` sets, `inet` FIB type negation, and `MatchTCPMSSAbove`.
- [ ] `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - Wraps named tables under `container routing-table { list table ... }`.
- [ ] `internal/plugins/static/yang/ze-static-conf.yang` - Wraps top-level static routes in `list table { key "name"; }` and offers `forward`, `blackhole`, and `reject` (no `local` action).
- [ ] `internal/plugins/policyroute/translate.go` - Couples every `policy route` rule to an nftables mangle chain allocating internal marks `0x50000`–`0x5FFFF` and priorities `100+`; no standalone fwmark `ip rule`.
- [ ] `deploy/kernel/runtime/kernel.config` - Enables `CONFIG_NF_TABLES`, `CONFIG_NFT_FIB_IPV4`, and `CONFIG_NFT_FIB_IPV6`, but omits TPROXY, socket, PIPAPO, and `CONFIG_NFT_FIB_INET`.

**Behavior to preserve:**
- All existing firewall matches, actions, NAT/filter chains, dynamic address groups, `policy route` rules, and static route Loc-RIB/netlink behaviors remain intact.

**Behavior to change:**
- Add the four modular capabilities detailed in Children 1 through 4 below.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Firewall abstract model, nft lowering, and VPP verifier | `internal/component/firewall/`, `internal/plugins/firewall/nft/`, `internal/plugins/firewall/vpp/` | Models and lowers matches, actions, sets, and atomic in-place reloads on Linux; refuses unsupported features on VPP | Extends (Children 1, 3, 4): adds TPROXY, `socket-transparent`, pair/external sets, `inet` FIB negation, masked `tcp-flags`, and `tcp-mss-above` |
| Static routes, named routing tables, and `iprule` | `internal/plugins/static/`, `internal/plugins/routingtable/`, `internal/plugins/policyroute/`, `internal/core/iprule/` | Programs main-table static routes into Loc-RIB, named-table static routes via netlink, and IPv4 fwmark `ip rule` entries via `iprule` | Extends (Child 2): flattens `routing-table` + implicit main-table `static` via `grouping`/`augment`, adds `local` routes in named tables, and adds standalone IPv4/IPv6 fwmark `ip rule` |
| Policy address groups | `internal/component/policy/` (`address-group`), `plan/records/ruling-policy-address-group-everywhere.md` | Owns operator-named single-key address/prefix groups and dynamic packet-learned sets referenced from firewall | Extends (Child 3): adds composite `(source, destination)` pair groups and externally-managed set preservation |
| Appliance runtime kernel config and `kernelcap` | `deploy/kernel/runtime/kernel.config`, `internal/plugins/firewall/nft/kernelcap_linux.go` | Pins built-in Linux netfilter options for appliances and probes kernel capabilities for `ze doctor` | Extends (Children 1, 3, 4): enables the eight netfilter options and adds matching `kernelcap` probes and doctor codes |

## Feature-by-Feature Capability Map

| Capability | Already in Ze? | Gap / Owning Spec |
|------------|----------------|-------------------|
| `family inet` prerouting `type filter` chain at `priority -150` with `policy accept` | Yes | Supported natively in `firewall` |
| `input-interface` exact, wildcard (`*`), or omitted (`all`) | Yes | Supported natively in `firewall` |
| `meta mark set 0x1` / `0x10`, `meta mark` match | Yes | Supported via `mark-set` and `mark` match |
| `ipv4_addr` / `ipv6_addr` `flags interval` sets | Yes | Supported via `policy address-group` + interval set lowering |
| Single and range TCP/UDP destination ports (`80`, `443`, `8000-8080`) | Yes | Supported via `destination-port` single/range/list |
| Ordered rules with per-rule counters (`counter`) | Yes | Supported via `ordered-by user` terms with automatic anonymous counters (`show firewall ruleset`) |
| Disabling an intercept chain without deleting it | Yes | Supported via Ze config `deactivate` on the chain/table |
| Named routing tables (`table 100`) with nested `static` routes | **Partial** (registry exists; flattened `routing-table <name> { id 100; static { ... } }` + implicit top-level `static` via YANG `grouping` + `augment`) | **Child 2:** `plan/post-release/features/spec-tproxy-intercept-2-mark-routing-rules-and-local-routes.md` |
| `meta l4proto tcp socket transparent 1 ... accept` | **Missing** | **Child 1:** `plan/post-release/features/spec-tproxy-intercept-1-tproxy-and-socket-match.md` |
| `tproxy ip to 127.0.0.1:<port> meta mark set 0x1 accept` + kernel `CONFIG_NFT_TPROXY`/`CONFIG_NFT_SOCKET` | **Missing** | **Child 1:** `plan/post-release/features/spec-tproxy-intercept-1-tproxy-and-socket-match.md` |
| `ip rule add priority 200 fwmark 0x1 lookup 100` (standalone, no mark rewrite) | **Missing** | **Child 2:** `plan/post-release/features/spec-tproxy-intercept-2-mark-routing-rules-and-local-routes.md` |
| `ip route add local 0.0.0.0/0 dev lo table 100` | **Missing** | **Child 2:** `plan/post-release/features/spec-tproxy-intercept-2-mark-routing-rules-and-local-routes.md` |
| `ipv4_addr . ipv4_addr` / `ipv6_addr . ipv6_addr` `flags interval` sets + `CONFIG_NFT_SET_PIPAPO=y` | **Missing** | **Child 3:** `plan/post-release/features/spec-tproxy-intercept-3-composite-and-external-sets.md` |
| Externally-managed bypass sets (create empty if absent, preserve across reloads) | **Missing** | **Child 3:** `plan/post-release/features/spec-tproxy-intercept-3-composite-and-external-sets.md` (builds on closed `spec-firewall-dynamic-address-group` Decision 15 in-place reload) |
| `fib daddr type != { local, broadcast, multicast }` in `family inet` + `CONFIG_NFT_FIB_INET=y` | **Missing** | **Child 4:** `plan/post-release/features/spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity.md` (extends `spec-firewall-fib-type-match.md`) |
| `tcp flags syn / syn,rst` masked syntax + `tcp option maxseg size <N+1>-65535` clamped-only counter guard | **Partial** (`tcp-mss-set` already never raises smaller MSS; `MatchTCPFlags.Mask` exists in Go) | **Child 4:** `plan/post-release/features/spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity.md` |
| VRF target for non-intercepted transit traffic (mark `0x10`) | **Planned elsewhere** | Owned by `plan/post-release/features/spec-vrf-0-umbrella.md` (until VRF lands, mark `0x10` routes to a named `routing-table` via Child 2) |

## Data Flow (MANDATORY)

### Entry Point
- Operator configuration across `firewall`, `routing-table`, `static`, and `policy` roots.

### Transformation Path
1. Child 1 lowers `socket-transparent` and `tproxy` rules into a Linux nftables prerouting filter chain (`tproxy` before `mark-set` and `accept`).
2. Child 2 installs standalone fwmark `ip rule` entries selecting a named `routing-table` whose nested `static` block carries a `local 0.0.0.0/0` (or `::/0`) route on `lo`.
3. Child 3 adds composite `(source, destination)` PIPAPO interval sets and externally-managed bypass sets preserved across atomic in-place reloads.
4. Child 4 adds `family inet` negated FIB destination-type transit marking, masked `tcp-flags`, and `tcp-mss-above` clamped-only counters.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config YANG ↔ firewall, policy, routingtable, static, policyroute | Standard `sdk.ConfigTx` verify/apply/rollback transactions | No |
| Owning plugins ↔ Linux netfilter / rtnetlink | `google/nftables` atomic batches and `vishvananda/netlink` rules/routes | No |
| Owning plugins ↔ VPP verifier | Explicit commit-time refusal under VPP data plane | No |

### Changed-Wire Census

**Search evidence:** No wire format changes at the umbrella level; this umbrella owns no Go, YANG, or netlink edits directly. Each child spec carries its own Changed-Wire Census over its specific Linux netfilter/rtnetlink and YANG config surfaces (`internal/component/firewall`, `internal/plugins/firewall/nft`, `internal/core/iprule`, `internal/plugins/static`, `internal/plugins/routingtable`, `internal/plugins/policyroute`, `internal/component/policy`).

## Child Specs and Execution Order

| Tier | Child | Spec | Depends On | Scope |
|------|-------|------|------------|-------|
| **Minimum Viable** | Child 1 | `plan/post-release/features/spec-tproxy-intercept-1-tproxy-and-socket-match.md` | None | Firewall `tproxy` action, `socket-transparent` match, action ordering (`tproxy` before `mark-set`), VPP refusal, 6 kernel options, `kernelcap` probes + doctor codes |
| **Minimum Viable** | Child 2 | `plan/post-release/features/spec-tproxy-intercept-2-mark-routing-rules-and-local-routes.md` | None (parallel with Child 1) | Implicit default-table top-level `static`, flattened `routing-table <name> { id <n>; static { ... } }` sharing one YANG `grouping static-routes` + `augment` with `local` routes (`RTN_LOCAL`, named tables only), and standalone fwmark `ip rule` (`internal/core/iprule` IPv4+IPv6, shared `0x50000..0x5FFFF` reservation, make-before-break diff, `show` command) |
| **Extended Parity** | Child 3 | `plan/post-release/features/spec-tproxy-intercept-3-composite-and-external-sets.md` | None (`spec-address-group-consumers-1-forwarding` and `spec-firewall-dynamic-address-group` already closed) | `policy address-pair-group` (`ipv4_addr . ipv4_addr` / IPv6 PIPAPO interval sets, `CONFIG_NFT_SET_PIPAPO=y`) + externally-managed bypass sets preserving elements across atomic in-place reloads |
| **Extended Parity** | Child 4 | `plan/post-release/features/spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity.md` | `plan/post-release/features/spec-firewall-fib-type-match.md` | `CONFIG_NFT_FIB_INET=y`, lifting `FamilyInet` FIB refusal, multi-type negated FIB destination match, `flags/mask` syntax in `ParseTCPFlags`, optional `tcp-mss-above <N>` guard |

**Recommended rollout:**
1. **Wave 1 (parallel):** Design-approve and implement **Child 1** and **Child 2** together. They have zero dependency on each other or on open specs, and once both land, a full end-to-end TPROXY + custom-mark + policy-routing + `local 0.0.0.0/0 dev lo` datapath test runs natively in Ze on both host Linux and appliance images.
2. **Wave 2:** Implement **Child 3** (all prior prerequisites closed) and **Child 4** (alongside or folded into `plan/post-release/features/spec-firewall-fib-type-match.md`).
3. **Wave 3 (optional VRF):** When `plan/post-release/features/spec-vrf-0-umbrella.md` lands, point the `0x10` transit routing rule at a configured VRF device instead of a standalone named routing table.

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Children 1 and 2 closed and `TestTProxyWithStandaloneRuleAndLocalRouteNetns` executed in a Linux netns | Client TCP traffic to `203.0.113.10:443` is delivered unmodified to the local `IP_TRANSPARENT` listener on `127.0.0.1:8443` via `tproxy` + `mark-set 0x1` + standalone `ip rule` + `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }`; established packets match `socket-transparent true`; unmatched ports remain unmarked and forward normally. | Flows to ports without a listening transparent socket, which break out of `tproxy` and forward unmodified. |
| AC-2 | Child 3 closed | Composite `(source, destination)` interval pair groups lower to Linux PIPAPO sets and externally-managed bypass sets survive unrelated atomic in-place firewall reloads. | None — pair hits/misses and external element survival are asserted directly in netns. |
| AC-3 | Child 4 closed | `family inet` negated FIB destination-type transit marking (`!= { local, broadcast, multicast }`), masked `tcp-flags` (`syn/syn,rst`), and `tcp-mss-above` clamped-only counters commit and pass netns proofs. | Local, broadcast, and multicast destinations, which remain unmarked by design. |
| AC-4 | All eight kernel options present in `deploy/kernel/runtime/kernel.config` | Appliance kernel config carries all six TPROXY/socket options (Child 1), `CONFIG_NFT_SET_PIPAPO=y` (Child 3), and `CONFIG_NFT_FIB_INET=y` (Child 4), with matching `kernelcap` probes and doctor codes. | None. |

## Consolidated End-to-End Integration Proof

Once Children 1 and 2 land, one combined Linux netns integration test (`TestTProxyWithStandaloneRuleAndLocalRouteNetns`) proves the entire minimum datapath end to end:

1. Client namespace sends TCP traffic to an external non-local IP (`203.0.113.10:443`) via an ingress interface (`eth0` / veth stand-in) through Ze.
2. Ze's `family inet` prerouting filter chain runs `socket-transparent` (miss on SYN), bypass sets (miss), and `tproxy { to-address 127.0.0.1; to-port 8443; } mark-set 0x1 accept`.
3. Standalone routing rule (`priority 200 fwmark 0x1 lookup 100`) selects `routing-table tproxy` (`id 100`).
4. Nested static route inside `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }` delivers the packet to the local `IP_TRANSPARENT` TCP socket bound to `127.0.0.1:8443` with the original external destination (`203.0.113.10:443`) preserved.
5. Subsequent established packets match `socket-transparent true` at the top of the chain, receive `mark-set 0x1`, and bypass intercept rules cleanly.
6. A packet on an intercepted port with NO listening `IP_TRANSPARENT` socket breaks out of `tproxy` without being marked `0x1` and falls through to normal forwarding.

## Appliance Kernel Options Summary

All eight new kernel options across Children 1, 3, and 4 belong in `deploy/kernel/runtime/kernel.config` as built-in (`=y`):

| Kernel Option | Child | Purpose |
|---------------|-------|---------|
| `CONFIG_NF_TPROXY_IPV4=y` | Child 1 | IPv4 TPROXY core |
| `CONFIG_NF_TPROXY_IPV6=y` | Child 1 | IPv6 TPROXY core |
| `CONFIG_NFT_TPROXY=y` | Child 1 | nftables `tproxy` expression |
| `CONFIG_NF_SOCKET_IPV4=y` | Child 1 | IPv4 transparent-socket lookup |
| `CONFIG_NF_SOCKET_IPV6=y` | Child 1 | IPv6 transparent-socket lookup |
| `CONFIG_NFT_SOCKET=y` | Child 1 | nftables `socket` expression |
| `CONFIG_NFT_SET_PIPAPO=y` | Child 3 | Concatenated interval sets (`ipv4_addr . ipv4_addr`) |
| `CONFIG_NFT_FIB_INET=y` | Child 4 | `fib` lookup in `family inet` tables |

## Key Choices for Thomas Across All Four Specs

| ID | Spec | Choice | Recommended Option |
|----|------|--------|--------------------|
| U-1 | Umbrella | Approve and implement Children 1 & 2 first while holding Child 4 behind `spec-firewall-fib-type-match.md`? | Yes — Children 1 & 2 have zero blockers and deliver all 3 stated minimum requirements immediately |
| C1-1 | Child 1 | `tproxy` target YANG syntax | `tproxy { to-address 127.0.0.1; to-port 8443; }` matching existing `dnat`/`snat` |
| C1-2 | Child 1 | Port-only / address-only `tproxy` | Support `to-address`+`to-port` and `to-port`-only (`family` leaf for `inet`); test vendored `google/nftables` `RegPort == 0` for address-only |
| C2-1 | Child 2 | YANG home for standalone fwmark routing rules | `policy routing-rule <name>` (all priorities visible in one list) vs nested inside `routing-table <name> { rule ... }` |
| C2-2 | Child 2 | Explicit name for Linux's normal `main` table (`254`) when referenced by a routing rule or `show` filter | `default` (matches existing Ze convention) vs `main` (matches Linux `ip route`/`ip rule`) |
| C2-3 | Child 2 | Mark overlap with `policy route` (`0x50000..0x5FFFF`) | Always refuse `0x50000..0x5FFFF` on standalone rules so enabling `policy route` later never collides |
| C3-1 | Child 3 | Third-party external bypass set integration model | Decide between (a) externally-owned nftables sets preserved across in-place reloads, (b) Ze-owned dynamic sets mutated via Ze REST/gRPC/CLI API, or (c) both |
| C4-1 | Child 4 | Relationship to `spec-firewall-fib-type-match.md` | Fold `CONFIG_NFT_FIB_INET=y`, lifting `inet` refusal, and multi-type negation into `spec-firewall-fib-type-match.md` |
