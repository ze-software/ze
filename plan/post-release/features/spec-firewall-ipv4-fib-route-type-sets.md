# Spec: firewall-ipv4-fib-route-type-sets

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | feature |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Post-release feature work (Option C, requested 2026-12-18); enables exact IPv4 `blackhole`, `unreachable`, and `prohibit` FIB route-type matching on the `kernel` firewall backend via live RIB/rtnetlink-fed `nf_tables` interval sets, lifting the Linux `nft_fib4_eval_type` limitation refused by `spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity`. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-19 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Provide exact IPv4 `blackhole`, `unreachable`, and `prohibit` matching in `when { fib { lookup source-address|destination-address; type [ ... ]; invert true; } }` on the `kernel` firewall backend for both `family ip` and `family inet` tables.

### Problem / Background

Linux `net/ipv4/netfilter/nft_fib_ipv4.c` (`nft_fib4_eval_type`) resolves IPv4 route types through `inet_dev_addr_type()` and `inet_addr_type_dev_table()` (`net/ipv4/fib_frontend.c`). For a packet of an interface in no VRF, that helper queries only `RT_TABLE_LOCAL`; for a member of a VRF it does so before v6.16, and queries the table of the VRF from v6.16. It defaults to `RTN_UNICAST`, and discards non-zero `fib_table_lookup` error codes (`-EINVAL` for `RTN_BLACKHOLE`, `-ENETUNREACH` for `RTN_UNREACHABLE`, `-EACCES` for `RTN_PROHIBIT`). Native Linux `nf_tables` `fib ... type` expressions can therefore never match IPv4 `blackhole`, `unreachable`, or `prohibit` routes.

Under exact-or-reject, closed `spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity` (commit `d9fb965a5a`) refuses `blackhole`, `unreachable`, and `prohibit` on IPv4-capable terms (`family ip` and `family inet`), permitting them only on IPv6 (`family ip6`) where `nft_fib6_eval_type` reports all three route types natively.

### Proposed Direction (Skeleton -- Full Design Deferred Until Claimed)

1. **Synthesized live IPv4 interval sets:** Follow the multi-owner firewall set producer pattern (`firewall-irr`, `internal/component/firewall/provided_sets.go`, and `mergeSameNameTables` in `internal/component/firewall/registry.go`) to synthesize per-type IPv4 `nf_tables` interval sets (`blackhole`, `unreachable`, `prohibit`) driven from `sysrib` and/or `routewatch` (`RTM_NEWROUTE`/`RTM_DELROUTE` over `rtnetlink` for `AF_INET`).
2. **Core correctness constraint -- LPM exception subtraction:** A flat interval set containing only `blackhole` (or `unreachable` or `prohibit`) prefixes is wrong whenever a more-specific route of another type overrides part of a covering discard prefix. For example, if the IPv4 routing table holds `198.51.100.0/24 blackhole` AND `198.51.100.128/25 via 192.0.2.1` (unicast or local), a flat blackhole interval set would falsely match `198.51.100.129`. Full design MUST solve:
   - Exact LPM-resolved prefix complement computation, subtracting every more-specific overriding route of any other route type (including `local`, `unicast`, `broadcast`, `multicast`, `anycast`, and competing discard types) before programming each per-type IPv4 interval set.
   - Policy-routing and VRF table semantics (`table 0`/`main` versus non-default routing tables and `ip rule` / VRF lookup scope), refusing or explicitly scoping tables whose effective lookup cannot be represented exactly.
   - `0.0.0.0/0` default routes of type `blackhole`, `unreachable`, or `prohibit` (and overrides carved out of `0.0.0.0/0`), including full-range interval encoding and `routewatch` default-route decoding (`r.Dst == nil`).
3. **Lowering for `invert true`, multi-type unions, and `family inet` single-counter accounting:** Full design MUST specify how:
   - `invert true` lowers cleanly when a synthesized per-type set is empty (respecting Linux `nf_tables` `NFT_LOOKUP_F_INV` empty-set behavior) or combined with native `expr.Fib` matches.
   - Multi-type unions such as `type [ blackhole unreachable ]` or mixed unions combining synthesized IPv4 discard types with native types (for example `type [ local blackhole ]`) lower on `family ip` and `family inet` (where IPv6 continues to use native `expr.Fib`) without duplicating packets, executing terminal actions twice, or losing single-counter accounting (reusing synthetic helper chain and `Term.SuppressCounter` patterns where needed).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform boundaries, process-split contracts, registration, exact-or-reject
  → Decision: [to fill during design]
  → Constraint: Every plugin runs internal or external; shared state crosses EventBus, DirectBridge, or RPC, never direct Go calls across components.
- [ ] `docs/architecture/firewall/README.md` - component vs backend-plugin boundary, multi-owner table registry, `provided_sets.go`, and `kernel` backend lowering
  → Decision: [to fill during design]
  → Constraint: Neither `internal/component/firewall` nor any table producer imports `internal/plugins/firewall/nft` directly.
- [ ] `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` - `ze_` ownership, table reservations, in-place atomic reload, `_ze_dyn_` helper chains, `SuppressCounter`, and `NFT_LOOKUP_F_INV` empty-set fact
  → Decision: [to fill during design]
  → Constraint: Negated set lookup (`NFT_LOOKUP_F_INV`) matches every packet when the set is empty; synthetic helper rules suppress duplicate counters so each matched packet counts once.
- [ ] `docs/architecture/firewall/firewall-irr.md` - multi-owner provided-set merging (`mergeSameNameTables`), `dropTablesMissingAProvidedSet`, and interval-set limits
  → Decision: [to fill during design]
  → Constraint: `nf_tables` sets are table-local; a supplying owner merges sets into referencing operator tables via `RegisterTables` + `ApplyAll`.
- [ ] `docs/architecture/rib/unified-locrib.md` - Loc-RIB and `sysrib` selected views, main-table scope, internal and external `sysrib` placement
  → Decision: [to fill during design]
  → Constraint: Loc-RIB holds main-table routes only (`table` is `default`); external `sysrib` consumes selected views over `route-view-*` RPCs, while kernel-only or non-Ze routes appear over `rtnetlink`.

**Key insights:**
- Linux `nft_fib4_eval_type` cannot match IPv4 `blackhole`, `unreachable`, or `prohibit` routes; `nft_fib6_eval_type` handles them natively for IPv6.
- Synthesized IPv4 interval sets must represent exact LPM-resolved prefix complements, not raw route prefixes, or more-specific overrides will falsely match.
- `internal/core/routewatch` currently omits kernel route type (`netlink.Route.Type`) on `RouteEvent` and skips `update.Dst == nil` in `subscribeOnce`, both of which need design attention if `rtnetlink` is the source.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] closed `spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity` (commit `d9fb965a5a`) - defines `when { fib { ... } }` and refuses IPv4 `blackhole`, `unreachable`, and `prohibit` under exact-or-reject because Linux `nft_fib4_eval_type` cannot report them.
- [ ] `internal/component/firewall/provided_sets.go` - declares `providedSetOwners` and `ProvidedSetOwner` for runtime sets supplied by another owner (`firewall-irr`).
- [ ] `internal/component/firewall/registry.go` - implements `RegisterTables`, `ApplyAll`, `mergeSameNameTables`, and `dropTablesMissingAProvidedSet`.
- [ ] `internal/component/firewall/validate.go` - validates firewall match terms including `MatchDestinationLocal` family restrictions.
- [ ] `internal/plugins/firewall/nft/lower_linux.go` - lowers `MatchDestinationLocal` via `lowerDestinationLocalMatch` (`expr.Fib{ResultADDRTYPE: true}` compared against 4-byte host-order `uint32` `unix.RTN_LOCAL`).
- [ ] `internal/core/routewatch/routewatch.go` - defines `RouteEvent` and `Watcher` (currently no route-type field).
- [ ] `internal/core/routewatch/routewatch_linux.go` - subscribes to `RTM_NEWROUTE`/`RTM_DELROUTE` over `rtnetlink` (`subscribeOnce` currently skips `update.Dst == nil`; `ListRoutes` filters to `RT_TABLE_MAIN` for one prefix).
- [ ] `internal/core/rib/locrib/candidate.go` - carries `Path.RouteType` (`internal/core/rib/routetype.Type`: `Unicast`, `Blackhole`, `Unreachable`, `Prohibit`) for main-table Loc-RIB paths.
- [ ] `internal/core/rib/routetype/routetype.go` - defines Ze's `routetype.Type` forwarding actions (`Unicast`, `Blackhole`, `Unreachable`, `Prohibit`).

**Behavior to preserve:**
- Native `expr.Fib` lowering for all IPv6 route types (`local`, `unicast`, `broadcast`, `multicast`, `anycast`, `blackhole`, `unreachable`, `prohibit`) and for IPv4 native types (`local`, `unicast`, `broadcast`, `multicast`, `anycast`).
- Existing `destination-local;` behavior across `ip`, `ip6`, and `inet`.
- Existing `vpp` backend refusal of kernel-only `fib` matches under exact-or-reject.
- Single-counter accounting per operator term, drift-audit alignment, and atomic `nf_tables` batch commits.

**Behavior to change:**
- Lift the IPv4 `blackhole`, `unreachable`, and `prohibit` verify-time refusal introduced by `spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity` on the `kernel` firewall backend once live LPM-resolved IPv4 interval sets supply exact dataplane matching.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Multi-owner table and set merging | `internal/component/firewall/registry.go` (`RegisterTables`, `ApplyAll`, `mergeSameNameTables`, `dropTablesMissingAProvidedSet`) | Merges table-local sets from plugin owners into referencing operator tables in one atomic reconcile | Extends: a live IPv4 FIB-type set producer merges per-type IPv4 interval sets into operator tables referencing `blackhole`/`unreachable`/`prohibit` |
| Provided-set owner registry | `internal/component/firewall/provided_sets.go` (`providedSetOwners`, `ProvidedSetOwner`) | Identifies runtime set prefixes supplied by another owner (`firewall-irr`) | Extends: registers the synthesized IPv4 FIB route-type set prefixes alongside `firewall-irr` (or via dynamic registration if generalized) |
| Synthetic helper chains and single-counter accounting | `internal/component/firewall/dynamic_group.go` (`buildTermWithDynamicHelpers`), `internal/component/firewall/model.go` (`Term.SuppressCounter`) | Dispatches multi-alternative or multi-step terms without duplicating packets or double-counting | Extends: reuses or mirrors helper-chain dispatch and `SuppressCounter` for multi-type unions and `family inet` IPv4-set + IPv6-`expr.Fib` split lowering |
| Shared `rtnetlink` route watcher | `internal/core/routewatch/routewatch.go` (`Watcher`, `RouteEvent`), `internal/core/routewatch/routewatch_linux.go` (`subscribeOnce`, `ListRoutes`) | Delivers `RTM_NEWROUTE`/`RTM_DELROUTE` events over `rtnetlink` inside the pinned network namespace | Extends (candidate data source): would carry kernel `RTN_*` route type, decode `0.0.0.0/0` (`Dst == nil`) in `subscribeOnce`, and list all IPv4 routes for initial snapshot/resync |
| Unified Loc-RIB and `sysrib` selected routes | `internal/core/rib/locrib/candidate.go` (`Path.RouteType`), `docs/architecture/rib/unified-locrib.md` | Tracks main-table Ze routes including `Blackhole`, `Unreachable`, and `Prohibit` | Evaluates during design: choose between `rtnetlink` (`routewatch`, sees all kernel routes including non-Ze/connected/local/VRF) vs `sysrib` (sees Ze main-table routes only) or both |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| [to derive via `./le spec design documents` once claimed] | [section heading] | [what derived it] | "[verbatim span]" | [agrees / departs] | [why] |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Operator firewall term `when { fib { lookup source-address|destination-address; type [ ... ]; invert true; } }` in `family ip` or `family inet` naming one or more of `blackhole`, `unreachable`, or `prohibit`.
- Live IPv4 route table state and incremental route changes (`AF_INET` routes from `rtnetlink` via `routewatch` and/or `sysrib`).

### Transformation Path
1. **Route observation (design TBD):** Observe full IPv4 route state (including `local`, `unicast`, `broadcast`, `multicast`, `anycast`, `blackhole`, `unreachable`, `prohibit`, and `0.0.0.0/0` default routes) with atomic resync on Linux netlink buffer overflow/resubscribe.
2. **LPM exception subtraction (design TBD):** Build an IPv4 prefix trie per relevant routing table and compute exact disjoint interval sets for each requested discard type (`blackhole`, `unreachable`, `prohibit`) by subtracting every more-specific prefix of any other route type.
3. **Firewall set publication:** Publish updated table-local IPv4 interval sets into referencing `ze_*` tables via the multi-owner firewall table registry (or incremental set element updates over netlink, decided during design) with bounded churn coalescing.
4. **Term lowering (`family ip` and `family inet`):** Lower IPv4 `blackhole`/`unreachable`/`prohibit` predicates to set lookups on the synthesized interval sets while keeping IPv6 on native `expr.Fib`, preserving `invert true`, multi-type unions, and single-counter accounting.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Kernel `rtnetlink` / `sysrib` -> IPv4 FIB set producer | `routewatch` events / `sysrib` view (TBD in design) | No |
| IPv4 FIB set producer -> `firewall` registry | `RegisterTables` + `ApplyAll` (or incremental set-update seam, TBD) | No |
| `firewall` component -> `kernel` backend (`internal/plugins/firewall/nft`) | `firewall.Backend.Apply` over netlink atomic batch | No |

### Changed-Wire Census

**Search evidence:** Skeleton stage; full wire census deferred until design.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| [format] | [role] | [source site] | [search finding and actual encode/write or decode/read path] | [change or preserve, with reason and proof] |

### Integration Points
- `internal/component/firewall/provided_sets.go` (`ProvidedSetOwner`) - runtime provided-set ownership discovery.
- `internal/component/firewall/registry.go` (`RegisterTables`, `ApplyAll`, `mergeSameNameTables`) - merging synthesized IPv4 interval sets into operator tables.
- `internal/component/firewall/validate.go` and `internal/plugins/firewall/nft/lower_linux.go` - allowing IPv4 discard types on the `kernel` backend and lowering combined native + set-backed FIB predicates.
- `internal/core/routewatch` and/or `internal/component/sysrib` - authoritative IPv4 route feed for LPM subtraction.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | [TBD in design] |
| No unintended coupling (components stay isolated) | No | [TBD in design] |
| No duplicated functionality (extends existing, does not recreate) | No | [TBD in design] |
| Zero-copy preserved where applicable (refs, not copies) | No | [TBD in design] |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | [TBD in design] |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | [TBD in design] |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Linux `nft_fib4_eval_type` never returns `RTN_BLACKHOLE`, `RTN_UNREACHABLE`, or `RTN_PROHIBIT` because `inet_addr_type_dev_table` queries only `RT_TABLE_LOCAL` (from v6.16 the table of the VRF, for a member of one) and discards non-zero lookup errors | closed `spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity` (commit `d9fb965a5a`) and Linux `net/ipv4/netfilter/nft_fib_ipv4.c` / `net/ipv4/fib_frontend.c` | Native `expr.Fib` could be used directly without synthesized sets | Linux netns probe on Ze runtime kernel | unvalidated |
| A-2 | `rtnetlink` (`RTM_NEWROUTE`/`RTM_DELROUTE` + initial dump) exposes every kernel IPv4 route type needed to compute exact LPM overrides (including `RT_TABLE_LOCAL` addresses and non-Ze routes) | `internal/core/routewatch/routewatch_linux.go` | Missing overriding routes (for example local interface addresses) would cause false matches inside broad discard prefixes | Linux netns integration test with local, unicast, and discard routes | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | False positive match on a more-specific overriding route inside a broad `blackhole`/`unreachable`/`prohibit` prefix | Traffic to `198.51.100.129` (covered by `198.51.100.128/25` unicast) matches a `blackhole` rule due to `198.51.100.0/24 blackhole` | Exact LPM exception subtraction over all route types in the table before emitting intervals; dedicated unit and netns tests for nested overrides and `0.0.0.0/0` defaults |
| R-2 | Policy routing (`ip rule`) or VRF routing tables diverge from `RT_TABLE_MAIN` | Packets routed via a VRF or non-default table see different LPM results than `main` | Define explicit table/VRF scope during design and refuse unsupported multi-table configurations under exact-or-reject |
| R-3 | High BGP/route churn triggers excessive full `nf_tables` ruleset applies | Reconcile latency spikes (`ze_firewall_apply_duration_seconds`) under route churn | Coalesce route updates and evaluate incremental set-element updates vs full table reconcile during design |
| R-4 | `invert true` or multi-type unions double-count packets or fail open on an empty set | Counter mismatch or empty-set `NFT_LOOKUP_F_INV` matching all traffic | Design explicit lowering for empty sets, `invert true`, mixed native + synthesized unions, and single-counter helper chains |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | IPv4 packets falsely dropped/accepted by `fib { type [ blackhole | unreachable | prohibit ]; }` rules, stale firewall sets after route churn, or degraded reconcile latency on the `kernel` firewall backend. |
| How is it reverted? | Single commit revert restores verify-time refusal of IPv4 discard FIB types from `spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity`. |
| Who else touches this path? | `internal/component/firewall`, `internal/plugins/firewall/nft`, `internal/core/routewatch`, and `internal/component/sysrib`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [config/route change -> firewall term with IPv4 `fib { type [ blackhole unreachable prohibit ]; }`] | → | [LPM exception subtractor -> synthesized IPv4 interval set -> `kernel` lowering] | [TBD during design: unit + Linux netns + `.ci` test] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | IPv4 `blackhole`, `unreachable`, and `prohibit` routes installed in kernel, matched by `when { fib { lookup source-address\|destination-address; type [ ... ]; } }` in `family ip` and `family inet` | Matching IPv4 packets hit the term accurately per type, non-matching packets do not, and live route additions/withdrawals update the dataplane sets automatically | None |
| AC-2 | Broad IPv4 discard prefix (for example `198.51.100.0/24 blackhole`) overridden by a more-specific `unicast` or `local` route (for example `198.51.100.128/25`) or a `0.0.0.0/0` discard default with specific exceptions | Exact LPM exception subtraction excludes overridden sub-prefixes so packets matching the more-specific non-discard route do NOT match the discard set | None |
| AC-3 | Multi-type unions (for example `type [ blackhole unreachable ]` and mixed `type [ local blackhole ]`) and `invert true` on both `family ip` and `family inet` | Lower cleanly without packet duplication, empty-set `invert` false matches, or double-counting; IPv6 continues to match natively via `expr.Fib` | None |
| AC-4 | Policy-routing / VRF tables and `vpp` backend | Explicit table/VRF scope enforced accurately (or refused under exact-or-reject when unrepresentable); `vpp` continues to refuse `fib` terms cleanly | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `when { fib { lookup source-address; type [ blackhole unreachable prohibit ]; } } then { drop; }` in a `family inet` table while BGP/static installs IPv4 discard routes with more-specific unicast exceptions | YANG -> `firewall` -> IPv4 FIB set producer (LPM subtraction) -> `kernel` `nf_tables` backend -> live IPv4 + IPv6 packet enforcement | [TBD during design] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestIPv4FIBLPMSubtraction` | Exact LPM complement computation across nested overrides, sibling discard types, `0.0.0.0/0` default routes, and empty tables | |
| `TestIPv4FIBSetLowering` | Lowering for single type, multi-type unions, mixed native + synthesized types, `invert true`, `family ip`, `family inet`, and single-counter accounting | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Prefix length (IPv4) | `0-32` | `32` (and `0` for `0.0.0.0/0`) | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `firewall-ipv4-fib-route-type-sets` | `test/firewall/firewall-ipv4-fib-route-type-sets.ci` | End-to-end daemon test installing/withdrawing IPv4 `blackhole`, `unreachable`, and `prohibit` routes with more-specific overrides and verifying live traffic and counters | |

## Subsystems changed

- `internal/component/firewall` - provided-set integration, validation lift for IPv4 discard FIB types on `kernel`, and single-counter/helper-chain lowering coordination
- `internal/plugins/firewall/nft` - lowering IPv4 discard FIB types to synthesized interval sets (including `invert`, unions, and `family inet` split with native IPv6 `expr.Fib`)
- `internal/core/routewatch` - (if `rtnetlink`-backed) carry kernel `RTN_*` route type, default-route decoding, and snapshot listing
- `internal/component/sysrib` - (if `sysrib`-backed) selected-route discard feed integration (decided during design)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | | [TBD during design] |
| YANG validation constraints | | [TBD during design] |
| YANG custom validators | | [TBD during design] |
| CLI commands/flags | | [TBD during design] |
| CLI grammar (keyword before value) | | [TBD during design] |
| Editor autocomplete | | [TBD during design] |
| Functional test for new RPC/API | | [TBD during design] |
| Pipe completeness | | [TBD during design] |
| Env var registration | | [TBD during design] |
| Doctor check for runtime dependencies | | [TBD during design] |
| Doctor code per problem class | | [TBD during design] |
| Prometheus counters/metrics | | [TBD during design] |
| BGP family surface (new SAFI / capability / attribute) | N-A | Firewall dataplane matching only; no BGP SAFI/capability changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | | [TBD during design] |
| 2 | Config syntax changed? | | [TBD during design] |
| 3 | CLI command added/changed? | | [TBD during design] |
| 4 | API/RPC added/changed? | | [TBD during design] |
| 5 | Plugin added/changed? | | [TBD during design] |
| 6 | Has a user guide page? | | `docs/guide/firewall.md` (TBD during design) |
| 7 | Wire format changed? | | [TBD during design] |
| 8 | Plugin SDK/protocol changed? | | [TBD during design] |
| 9 | RFC behavior implemented, changed, or newly proven? | | [TBD during design] |
| 10 | Test infrastructure changed? | | [TBD during design] |
| 11 | Affects daemon comparison? | | [TBD during design] |
| 12 | Internal architecture changed? | | `docs/architecture/firewall/README.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` (TBD during design) |
| 13 | Route metadata keys added/changed? | | [TBD during design] |
| 14 | Prometheus counters added/changed? | | [TBD during design] |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | | [TBD during design] |
| 16 | Any changed source file referenced by existing doc source anchors? | | [TBD via `./le spec citation anchors` during design] |
| 17 | Existing docs show config/CLI/API examples for this area? | | [TBD during design] |

## Design presentation

### What changes

[TBD during design: synthesized live LPM-subtracted IPv4 `nf_tables` interval sets enabling `blackhole`, `unreachable`, and `prohibit` FIB matching on `family ip` and `family inet` under the `kernel` firewall backend.]

### Before and after

[TBD during design]

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Native `expr.Fib` for IPv4 `blackhole`, `unreachable`, `prohibit` | Linux `nft_fib4_eval_type` calls `inet_addr_type_dev_table`, which queries only `RT_TABLE_LOCAL` (from v6.16 the table of the VRF, for a member of one) and discards `-EINVAL`/`-ENETUNREACH`/`-EACCES`, so native `expr.Fib` never matches those three types on IPv4. |
| Flat interval sets without LPM exception subtraction | Fails correctness whenever a more-specific non-discard route overrides a covering `blackhole`, `unreachable`, or `prohibit` prefix. |

### Documents departed from

[TBD during design]

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Route feed authority (`rtnetlink` vs `sysrib`) and non-default table / VRF handling | [TBD during design] | pending |
| C-2 | Set update mechanism (full table reconcile via `RegisterTables`/`ApplyAll` vs incremental `nf_tables` set-element delta updates under BGP churn) | [TBD during design] | pending |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register producer, lift IPv4 discard validation on `kernel`, write failing wiring tests
   - Tests: [TBD during design]
   - Verify: entry point reachable; wiring test fails until LPM subtraction and lowering are implemented
2. **Phase: LPM Exception Subtraction & Route Feed** -- implement exact IPv4 LPM prefix complement computation and live route feed synchronization
   - Tests: `TestIPv4FIBLPMSubtraction`
   - Verify: tests fail → implement → tests pass
3. **Phase: `kernel` Lowering, Unions, `invert`, and Netns/Functional Proof** -- lower IPv4 discard types, unions, and `invert true` on `family ip` and `family inet` with single-counter accounting
   - Tests: `TestIPv4FIBSetLowering`, Linux netns integration test, `test/firewall/firewall-ipv4-fib-route-type-sets.ci`
   - Verify: tests fail → implement → tests pass

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
- Full design is deferred until this skeleton is claimed after `spec-tproxy-intercept-4-fib-inet-and-mss-clamp-parity` lands.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-4 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass in the main checkout: `./le test unit firewall` and `./le test functional firewall` (exact scoped set finalized in design)
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-firewall-ipv4-fib-route-type-sets.md` only, in the same `./le commit create` script
