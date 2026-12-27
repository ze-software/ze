# Spec: sla-3 -- Dynamic SLA-Gated Policy Routing (`when sla`, `then interface`, and IPv6 `next-hop`)

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Adds SLA-driven conditional rule gating and `interface` / IPv6 `next-hop` targets to `policy route` absent from the first release; no shipped behavior depends on it. |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-sla-1-engine-and-probers.md` |
| Phase | 3 of 3 (`plan/post-release/features/spec-sla-0-umbrella.md`) |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Extend `internal/plugins/policyroute/` so any `policy route` rule can gate on live SLA probe state from `internal/plugins/sla/` (Child 1) inside `when` (`when { sla <probe> <state>; }`), pair that with explicit rule disposition (`accept`, `drop`, or `continue`) and either existing `table` / IPv4 `next-hop` targets or new `then interface` / IPv6 `next-hop` targets, and re-emit active `ze_pr` terms on SLA transitions while keeping configured fwmarks, `ip rule`s, and deduplicated auto-tables invariant.

This is Phase 3 of `plan/post-release/features/spec-sla-0-umbrella.md` (updated per C-6, Thomas, 2026-12-27: health and failure criteria belong in `when`, not inside `then`). It also generalizes `policyroute` auto-routes beyond IPv4 gateway-only routes (`r.NextHop.As4()` in `rules_linux.go`) to support IPv6 next-hops and interface-only egress (`LinkIndex`) for point-to-point tunnel interfaces (`xfrm0`, `wg0`, `ppp0`), and brings `policyroute` to full internal/forked process-boundary parity by extending `rpc.FirewallTablesReplaceInput` (and `internal/component/firewall/yang/ze-firewall-api.yang`) with optional `Policy` group definitions and optional per-term `TermFamilies` (`ipv4`/`ipv6`, preserving `next-hop` family narrowing and `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering) and calling `p.FirewallTablesReplace` + Child 1's ConfigureSafe `p.ResolveInterface` (`rpc.MethodIfaceResolve`) uniformly across both internal and forked placements.

### Cross-Tag Schema Placement (`ze_sla && ze_policyroute`) and Cross-Gate Coupling

To satisfy `RefuseUnheldCompiledRegistrations` (`internal/component/config/yang/registration_held.go`), `docs/architecture/config/yang-config-design.md` ("The settings a client gives feature X ... MUST be defined by X's module, attached to the client's tree by `augment`"), `./le yang glue update` (one untagged `compiled.go`/`register.go` per `yang/` directory), and `docs/architecture/plugin/feature-gates.md` ("Dependent gates and dependent files"):
- Place `ze-sla-policyroute-conf.yang` (importing `ze-policyroute-conf` and augmenting `/policy:policy/policyroute:route/policyroute:rule/policyroute:when` with `sla <probe> <state>;`, where `<probe>` uses `ze:reference "sla-probe"`) in its own dedicated nested schema package `internal/plugins/sla/policyroute/yang/`, and add `ze_policyroute  internal/plugins/sla/policyroute` to `feature-gates.txt`.
- Because `internal/plugins/sla/policyroute` nests inside `internal/plugins/sla` (`ze_sla`), `./le plugin imports update` (`parentTagOfImport`) automatically emits a compound-gated composition file (`//go:build ze_sla && ze_policyroute`), while `./le yang glue update` generates clean untagged glue for `internal/plugins/sla/policyroute/yang/` isolated from `internal/plugins/sla/yang/`.
- With `ze_sla && ze_policyroute`: `when { sla ... }` and `ze:reference "sla-probe"` load together and validate probe names at commit.
- With `ze_policyroute && !ze_sla`: `internal/plugins/sla/policyroute/yang` is absent, no unheld `ze:reference "sla-probe"` exists, `ze start` passes `RefuseUnheldCompiledRegistrations`, and `when sla` is rejected as unknown.
- With `ze_sla && !ze_policyroute`: `internal/plugins/sla/policyroute/yang` is absent, so `internal/plugins/sla/yang` never imports `internal/plugins/policyroute/yang` and never crosses the `ze_policyroute` compile-tag boundary.
- In `internal/plugins/policyroute/register.go`, declare the cross-gate coupling edge required by `docs/architecture/plugin/feature-gates.md` ("Declaring a cross-gate coupling"): `OptionalDependencies: []string{"sla"}` + `ConfigNeeds` entry for `policy route * rule * when sla` (auto-pulling and ordering `sla` before `policy-routes` when any rule configures an SLA condition, and satisfying `./le plugin coupling check`), Stage 1 `Receives` for `sla:state-change`, `interface:created`, `interface:up`, `interface:down`, and Stage 1 `Sends` for `cli:show sla probe` (without adding `StartAfter: ["interface"]`, preserving non-blocking boot alongside `interface` events and `OnAllPluginsReady` resolution).

### Configuration Surface (`when sla`, `then interface`, and IPv6 `next-hop`)

| Path | Fields and constraints | Purpose |
|------|------------------------|---------|
| `rule <r> when sla` | Single probe selector pair inside `when`: `<probe>` (`string`, `ze:reference "sla-probe"`) and required `<state>` enum: `healthy`, `degraded`, `down`, `not-down`, `not-healthy` | Gates whether rule `<r>` is currently active in `ze_pr` based on live SLA evaluation; `init` counts as `healthy` |
| `rule <r> then interface` | Logical interface name (`string`, mutually exclusive with `table` and `next-hop`, paired with mandatory explicit disposition `accept` or `continue`) | Steers matching packets out a point-to-point or unnumbered tunnel interface (`xfrm0`, `wg0`, `ppp0`) via a `LinkIndex` default route in a deduplicated auto-table (`2000..2999`) |
| `rule <r> then next-hop` | Extended from IPv4-only to IPv4 or IPv6 address (mutually exclusive with `table` and `interface`, paired with mandatory explicit disposition `accept` or `continue`) | Steers matching packets to an IPv4 or IPv6 gateway via a deduplicated auto-table (`2000..2999`) |
| Ordered rule failover & fallback | Multiple `policy route` rules evaluated in configured order, each requiring explicit `accept`, `drop`, or `continue` | Operator writes primary rule (`when { sla primary healthy; } then { ...; accept; }`), backup/degraded rule (`when { sla secondary not-down; } then { ...; accept; }`), and trailing explicit fallback (`accept`, `drop`, or `continue`) with zero implicit fallback ambiguity |

### Active-Rule Gating Mechanism (Invariant Marks and Auto-Tables)

1. **Full-config allocation at commit:** `allocator.translate` allocates fwmarks (`0x50000`–`0x5FFFF`), `ip rule`s (`ipRuleSpec`), and deduplicated auto-tables (`2000`–`2999`) across **all** configured rules, whether or not their `when sla` condition is currently satisfied.
2. **Event-driven rule gating in `ze_pr`:** For each `when sla` rule, the SLA coordinator checks the probe's current state against `<state>` (`init` is treated as `healthy` during startup grace so primary paths come up cleanly before initial failures; `not-down` matches `init`, `healthy`, or `degraded`; `not-healthy` matches `degraded` or `down`). Inactive rules omit their `ze_pr` nftables terms while keeping their fwmarks, `ip rule`s, and auto-tables allocated and installed via `replaceRules`.
3. **Hold-down on recovery:** Hold-down lives in the SLA evaluator (Child 1, `hold-down` on `sla profile`) before emitting recovery to `healthy`. When the primary probe recovers after hold-down, `(sla, state-change)` re-enables the primary rule in `ze_pr` via `p.FirewallTablesReplace`, and first-match-wins (`accept`) preempts traffic cleanly back from lower rules; transitions to `degraded` or `down` happen immediately.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - process boundary and compile-tag rules
  → Constraint: `policyroute` runs both internal and forked; it contributes `ze_pr` via ConfigureSafe `p.FirewallTablesReplace` (extended in `pkg/plugin/rpc` and `ze-firewall-api.yang` with optional `Policy` and per-term `TermFamilies` so daemon `ParseFirewallConfig` lowers `@address-group`/`@port-group` into `pg4_*`/`pg6_*`/`pgp_*` sets while preserving `next-hop` family narrowing and `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering, omitting empty zero-action rules), resolves `then interface` `LinkIndex` via Child 1's ConfigureSafe `p.ResolveInterface` (`rpc.MethodIfaceResolve`) + `internal/core/iface/events`, subscribes to `(sla, state-change)`, and performs initial `ze-sla:show-probe` snapshot reconciliation in `OnAllPluginsReady` (after every startup phase freezes command registries, per `docs/architecture/api/process-protocol.md` "Cross-Plugin DispatchCommand from Startup", plus asynchronous sync on live `OnConfigApply` when new `when sla` probe references are added).
- [ ] `docs/architecture/plugin/feature-gates.md` - dependent compound gates (`parentTagOfImport`) and cross-gate coupling (`OptionalDependencies` + `ConfigNeeds`)
  → Constraint: isolate `ze-sla-policyroute-conf.yang` in `internal/plugins/sla/policyroute/yang/` (`ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`) and declare `OptionalDependencies: []string{"sla"}` + `ConfigNeeds` on `policy-routes`.
- [ ] `docs/architecture/policyroute/policy-routing.md` - `ze_pr` construction, `replaceRules` diffing, explicit rule disposition, reserved table/mark ranges, and contribution registry pattern
  → Decision: extends routing targets with `then interface` and IPv6 `next-hop` (preserving deduplicated auto-tables `2000..2999`), filters `when sla`-inactive rules out of `ze_pr` while keeping fwmarks/`ip rule`s/auto-tables invariant via `replaceRules`, and departs from "`firewall.RegisterTables("policy-routes", tables)` followed by" `firewall.Reconcile()` (moves `policy-routes` onto ConfigureSafe `p.FirewallTablesReplace` uniformly across internal and forked modes), updating `policy-routing.md` and `table-ownership-and-shutdown-flush.md` in the same change.
- [ ] `docs/architecture/policyroute/netlink-int-field-truncation.md` - netlink `int` width boundary for table IDs
  → Constraint: validate table IDs through `iprule.Reserved` and netlink bounds before apply.
- [ ] `docs/architecture/iface/logical-name-resolution.md` - logical interface name to `Ifindex` resolution
  → Constraint: resolve `then interface` targets via Child 1's ConfigureSafe `p.ResolveInterface` (`rpc.MethodIfaceResolve`) in both internal and forked modes, re-resolving on `internal/core/iface/events`.
- [ ] `docs/architecture/api/process-protocol.md` - ConfigureSafe engine operations (`DirectBridge` + framed `MuxConn`) vs `OnAllPluginsReady` cross-plugin command dispatch
  → Constraint: `FirewallTablesReplace` and `ResolveInterface` are `EngineOperationConfigureSafe` (callable in Stage 2 `OnConfigure`); cross-plugin `DispatchCommand` to `ze-sla:show-probe` runs in `OnAllPluginsReady` (never `OnStarted`, so sibling commands registered in later startup phases are guaranteed present) under Stage 1 `Sends` grant `cli:show sla probe`.
- [ ] `docs/architecture/doctor-and-health-checks.md` - Stage 1 plugin runtime doctor checks
  → Constraint: runtime `policyroute` SLA/interface checks register via Stage 1 `sdk.Registration.DoctorChecks` and answer through `OnDoctorCheck`.

**Key insights:**
- `internal/plugins/policyroute/rules_linux.go` currently encodes auto-routes with `r.NextHop.As4()` (IPv4 only, gateway only). Extending `autoRouteSpec` to carry `Family` (IPv4/IPv6), optional `NextHop`, and optional `LinkIndex` (resolved from `then interface`) fixes IPv6 `next-hop` and tunnel-interface (`xfrm0`, `wg0`, `ppp0`) steering cleanly in one place.
- Extending `rpc.FirewallTablesReplaceInput` (and `ze-firewall-api.yang`) with optional `Policy json.RawMessage` and optional `TermFamilies map[string]string` (`ipv4`/`ipv6`) lets `tablesReplaceHandler` (`internal/component/firewall/register_contribution.go`) pass a real `policygroup.Lookup` and per-term family constraint into `ParseFirewallConfig`, preserving exact `next-hop` family narrowing, exact `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering, and shared `pg4_*`/`pg6_*`/`pgp_*` sets uniformly over `p.FirewallTablesReplace` in both internal and forked placements.
- Because fwmarks, `ip rule`s, and deduplicated auto-tables are allocated once at commit across all configured rules (and kept installed across `(sla, state-change)` transitions), SLA transitions only toggle rule presence inside `ze_pr` via `p.FirewallTablesReplace` without churning routing tables or `ip rule`s.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/policyroute/model.go` - `PolicyMatch` holds L3/L4 predicates (`SourceAddresses`, `DestinationAddresses`, `SourcePort`, `DestinationPort`, `Protocol`, `TCPFlags`); `PolicyActionType` holds mutually exclusive `ActionAccept`, `ActionDrop`, `ActionTable`, `ActionNextHop` alongside `Table`, IPv4 `NextHop`, `Member`, `TCPMSS`; no `when sla` condition, no `continue` disposition, and no `ActionInterface` target.
- [ ] `internal/plugins/policyroute/register.go` - handles `OnConfigVerifyWithContext`, `OnConfigure`, `OnAllPluginsReady`, `OnConfigApply`, `OnConfigRollback`, and `show policy routes`; sets `RunsInProcessOnly: true`, reads `firewall.FlushOnShutdownEnabled()` in-process, and calls `firewall.RegisterTables`/`Reconcile` directly; has no EventBus SLA subscription or runtime rule-gating loop.
- [ ] `internal/plugins/policyroute/translate.go` - translates all rules into `ze_pr` nftables terms, `ipRuleSpec`, and `autoRouteSpec` (IPv4 next-hop only).
- [ ] `internal/plugins/policyroute/rules_linux.go` - `applyAutoRoutes` calls `r.NextHop.As4()` and `RouteAdd`/`RouteDel`; no IPv6 auto-route and no `LinkIndex` interface-only route.
- [ ] `internal/plugins/policyroute/rules_diff.go` - `replaceRules` diffs `IPRules` and `AutoRoutes` make-before-break.
- [ ] `internal/plugins/policyroute/marks.go` - allocates sequential fwmarks (`0x50000`–`0x5FFFF`) and deduplicated auto-tables (`2000`–`2999`).
- [ ] `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` - defines `when` (L3/L4 match criteria) and `then` container with mutually exclusive `accept`, `drop`, `table`, IPv4 `next-hop`, plus `tcp-mss`.
- [ ] `internal/component/firewall/register_contribution.go`, `internal/component/firewall/yang/ze-firewall-api.yang`, and `pkg/plugin/rpc/firewall_tables.go` - `tablesReplaceHandler` currently calls `ParseFirewallConfig(string(input.Section), policygroup.Lookup{})` with an empty `policygroup.Lookup{}` and no per-term family narrowing; adding optional `Policy json.RawMessage` and optional `TermFamilies map[string]string` (`ipv4`/`ipv6`) in both Go and `ze-firewall-api.yang` enables `@address-group` / `@port-group` lowering into `pg4_*`/`pg6_*`/`pgp_*` sets while preserving exact `next-hop` family narrowing and `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering.
- [ ] `internal/component/config/yang/registration_held.go` - `RefuseUnheldCompiledRegistrations` refuses any compiled-in YANG `ze:reference` whose source is not registered in the build.

**Behavior to preserve:**
- All existing static `policy route` rules (`accept`, `drop`, `table`, IPv4 `next-hop`, `tcp-mss`), deduplicated auto-tables, `@address-group` / `@port-group` resolution, and `ze_pr` term naming stay unchanged (with mandatory explicit `accept`/`drop`/`continue` rule disposition landing either as its own prerequisite change or alongside Child 3).
- `policy route` remains kernel-backend-only (`DataPlaneFeatures: kernel`) and refuses VPP backend configs at verify as today.
- Existing `show policy routes` columns (`name`, `interfaces`, `rules`) remain intact; rules with `when sla` add active/state status fields inside each rule object.
- Builds with `ze_policyroute` and without `ze_sla` pass `RefuseUnheldCompiledRegistrations` cleanly.

**Behavior to change:**
- Add `ze-sla-policyroute-conf.yang` inside a dedicated nested schema directory `internal/plugins/sla/policyroute/yang/` (registered as `ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt` for automatic `ze_sla && ze_policyroute` gating) augmenting `/policy:policy/policyroute:route/policyroute:rule/policyroute:when` with `sla` (`probe` + `state`), add `leaf interface` plus IPv6 support for `next-hop` under `ze-policyroute-conf.yang` `then`, and pair routing targets (`table`, `next-hop`, `interface`) with explicit rule disposition (`accept`, `drop`, `continue`, including `leaf continue`, if not already landed ahead of Child 3).
- Extend `rpc.FirewallTablesReplaceInput` (`pkg/plugin/rpc/firewall_tables.go`) and `rpc tables-replace` (`internal/component/firewall/yang/ze-firewall-api.yang`) with optional `Policy json.RawMessage` and optional `TermFamilies map[string]string` (`ipv4`/`ipv6`), and update `tablesReplaceHandler` (`internal/component/firewall/register_contribution.go`) + `ParseFirewallConfig` options to pass `policygroup.FromSection` and intersect each named term's family constraint (defaulting to existing behavior when omitted).
- Add `PolicyMatch.SLA` (`Probe`, `State`), `ActionInterface` parsing/validation, cross-gate registration (`OptionalDependencies: []string{"sla"}` + `ConfigNeeds`, Stage 1 `Receives`/`Sends`), and translation filtering in `internal/plugins/policyroute/`, removing `RunsInProcessOnly: true` once `ze_pr`, `ResolveInterface`, and `FlushOnShutdown` all work over SDK/RPC boundaries.
- Generalize `autoRouteSpec` and `rules_linux.go` to support IPv4/IPv6 `NextHop` and `LinkIndex` (`then interface`), keeping deduplicated auto-table sharing (`2000..2999`).
- Route `ze_pr` table publication through ConfigureSafe `p.FirewallTablesReplace` (emitting already-narrowed per-family terms `<policy>-<rule>-<N>` with `TermFamilies="ipv4"` followed by `<policy>-<rule>_v6-<N>` with `TermFamilies="ipv6"`, carrying `@group` references + `Policy` section and omitting zero-action rules so `ValidateTables` accepts every term) and egress `interface` resolution through Child 1's ConfigureSafe `p.ResolveInterface` (`rpc.MethodIfaceResolve`) + `internal/core/iface/events` uniformly across both internal and forked placements.
- Add long-lived SLA state coordinator in `internal/plugins/policyroute/` (started in `OnStarted`) subscribing to EventBus `(sla, state-change)`, reconciling initial probe states via `ze-sla:show-probe` in `OnAllPluginsReady` (plus asynchronous snapshot sync when live `OnConfigApply` introduces new `when sla` probe references), and re-emitting active `ze_pr` terms while leaving allocated fwmarks, `ip rule`s, and auto-tables unchanged.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Policy route config, translator, and mark/table allocator | `internal/plugins/policyroute/` (`model.go`, `translate.go`, `marks.go`, `sets.go`) | Translates `policy route` into `ze_pr`, fwmarks, and deduplicated auto-tables (`2000`–`2999`) | Extends: adds `PolicyMatch.SLA` rule gating inside `when`, adds `ActionInterface` + IPv6 `next-hop` with deduplicated auto-tables (`2000`–`2999`), and toggles only `ze_pr` term visibility on SLA transitions |
| Netlink rule and auto-route manager | `internal/plugins/policyroute/rules_linux.go` `linuxRuleManager`; `rules_diff.go` `replaceRules` | Installs/removes IPv4 gateway auto-routes and IPv4/IPv6 `ip rule`s | Extends: adds IPv6 `next-hop` auto-routes and `LinkIndex` egress routes for `then interface` |
| Firewall table contribution RPC | `internal/component/firewall/register_contribution.go` `tablesReplaceHandler`; `internal/component/firewall/yang/ze-firewall-api.yang`; `pkg/plugin/rpc/firewall_tables.go` `FirewallTablesReplaceInput` | Contributes reserved `ze_` nftables tables across process boundary with generation cleanup, currently using empty `policygroup.Lookup{}` and no per-term family constraint | Extends: adds optional `Policy json.RawMessage` and optional `TermFamilies map[string]string` (`ipv4`/`ipv6`) in both Go and `ze-firewall-api.yang` so `tablesReplaceHandler` lowers `@address-group`/`@port-group` into `pg4_*`/`pg6_*`/`pgp_*` sets while preserving `next-hop` family narrowing and `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering; `policyroute` uses `p.FirewallTablesReplace` uniformly (internal and forked) |
| SLA plugin EventBus and RPC | `internal/plugins/sla/` (Child 1) | Emits `(sla, state-change)`, serves `ze-sla:show-probe`, enforces evaluator `hold-down`, registers `ze:reference "sla-probe"` | Uses: subscribes over EventBus (Stage 1 `Receives`) and reconciles snapshot in `OnAllPluginsReady` (and on live reload introducing new `when sla` probes) via `ze-sla:show-probe` (Stage 1 `Sends` `cli:show sla probe`); declares `OptionalDependencies: ["sla"]` + `ConfigNeeds` |
| Logical interface resolver engine op & events | `internal/component/iface/cmd/` `rpc.MethodIfaceResolve` (Child 1); `internal/core/iface/events/` | Resolves logical interface names (`os-name`, `mac/match`, VLAN units) via daemon `globalResolver` in Stage 2 and runtime | Uses: calls Child 1's ConfigureSafe `p.ResolveInterface` uniformly in internal and forked modes and re-resolves on `internal/core/iface/events` (no `StartAfter` on `interface`) |
| Stage 1 plugin doctor checks | `docs/architecture/doctor-and-health-checks.md` (`sdk.Registration.DoctorChecks`, `OnDoctorCheck`) | Runs plugin runtime doctor checks in the plugin's own process | Uses: reports runtime SLA availability and unresolved `then interface` findings internal and forked |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the platform door every spec reads | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC)." | agrees | `policyroute` uses ConfigureSafe `p.FirewallTablesReplace` (with optional `Policy` and `TermFamilies` declared in `ze-firewall-api.yang`) for `ze_pr`, ConfigureSafe `p.ResolveInterface` (`rpc.MethodIfaceResolve`) + `internal/core/iface/events` for egress `interface` targets, Stage 1 `DoctorChecks`/`OnDoctorCheck`, EventBus `(sla, state-change)`, and `OnAllPluginsReady` (plus reload-triggered) `ze-sla:show-probe` snapshot sync identically in internal and forked placements |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the platform door every spec reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | `policyroute` never imports `internal/plugins/sla`; `ze-sla-policyroute-conf.yang` lives in isolated nested package `internal/plugins/sla/policyroute/yang/` (`ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`, automatic `ze_sla && ze_policyroute` composition gate), and `policy-routes` declares `OptionalDependencies: ["sla"]` + `ConfigNeeds` per `feature-gates.md` |
| `docs/architecture/policyroute/policy-routing.md` | The device of an interface | `internal/plugins/policyroute` | "policy routing does not wait for the interface plugin." | agrees | `policy-routes` keeps non-blocking startup without `StartAfter: ["interface"]` and resolves interfaces at `interface` events and `OnAllPluginsReady` via `p.ResolveInterface` |
| `docs/architecture/policyroute/policy-routing.md` | What a stop leaves, and the start that follows it | `internal/plugins/policyroute` | "The option is read in process, like the table registry, so policy-routes declares `RunsInProcessOnly`" | departs | Moves `policy-routes` off `RunsInProcessOnly` by reading `FlushOnShutdown` over config/RPC and migrating `ze_pr` + interface resolution onto ConfigureSafe SDK RPCs (`p.FirewallTablesReplace`, `p.ResolveInterface`) so `policy-routes` runs identically internal and forked; `policy-routing.md` and `register_process_test.go` are updated in the same change |
| `docs/architecture/policyroute/policy-routing.md` | One `ze_pr` table for every policy | `internal/plugins/policyroute` | "All policies merge into one nftables table (type filter, hook prerouting," | agrees | All policies and SLA-gated rules still merge into the single `ze_pr` table (`type filter, hook prerouting, priority -150`); inactive `when sla` rules are omitted from active `ze_pr` emission until their probe satisfies `<state>` |
| `docs/architecture/policyroute/policy-routing.md` | Reserved ranges by construction | `internal/plugins/policyroute` | "Policies that name the same next hop share its table" | agrees | `table`, IPv4/IPv6 `next-hop`, and `then interface` targets keep deduplicated auto-table allocation (`2000..2999`) because SLA gating only toggles rules inside `ze_pr` without altering fwmark or table ownership |
| `docs/architecture/policyroute/policy-routing.md` | One terminal action per rule | `internal/plugins/policyroute` | "Only one of accept, drop, table or next-hop is allowed." | departs | `interface` joins `table` and IPv4/IPv6 `next-hop` as a routing target combined with mandatory explicit disposition (`accept` or `continue`), while `when sla` lives inside `when`; `policy-routing.md` is updated alongside the code |
| `docs/architecture/policyroute/policy-routing.md` | A reinstall changes only what changed | `internal/plugins/policyroute` | "When something changed, an install writes in this order" | agrees | Config reloads and initial installs still write auto routes, `ip rule`s, `ze_pr`, and removals in that order via `replaceRules`, keeping marks and auto-tables stable across both reloads and SLA transitions |
| `docs/architecture/policyroute/policy-routing.md` | The registry pattern this reinforces | `internal/plugins/policyroute` | "is how a non-firewall plugin contributes nftables tables." | departs | Moves `policy-routes` onto ConfigureSafe `p.FirewallTablesReplace` (with optional `Policy` and `TermFamilies` declared in `ze-firewall-api.yang`) across both internal and forked placements so both run one validated contribution path with generation cleanup; `policy-routing.md` and `table-ownership-and-shutdown-flush.md` are updated in the same change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/firewall` | "The token-position rule for operational commands stays unchanged. BGP family selection folds from `show bgp family <afi> <safi>` into `show bgp \| limit family <afi/safi>`, and `show bgp` exposes `\| summary` across both views." | agrees | No operational command paths or BGP token positions change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/firewall` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | BGP configuration paths are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "The pipe wins: a command path names the subject and stops" | agrees | `show policy routes` keeps its existing subject path and standard pipes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Every pipe operation has a generic implementation that works on any answer." | agrees | `show policy routes` never overrides output format, paging, save, or log pipes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "reserve storage for its restart marker before it is needed" | agrees | BGP graceful restart markers are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "a list holding a single object renders vertically as key-value rows" | agrees | `show policy routes` keeps its standard row-list rendering |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | BGP commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "no `request interface` command" | agrees | No interface mutation commands are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "they change the machine's state directly, in place of the Unix commands" | agrees | Shell `ze interface` commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Each operational subject owns one rich, logically nested data tree." | agrees | `show policy routes` adds `active`, `probe-state`, and `switchovers` inside existing rule objects rather than adding a new subcommand |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | No path-baked `status`/`summary` subcommand is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Structured output keeps fixed JSON/YAML/NDJSON/raw shapes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | `show policy routes` answers lists of policy/rule row objects carrying `name`, never identity-keyed maps |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | BGP peer-row commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | BGP route rows are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show policy routes` adds no undeclared selector |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "When the one word typed after a command names a view that command registers" | agrees | No new conflicting view words are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "A word left over after a command's declared grammar" | agrees | Dispatcher handles leftover-word refusals unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | No untyped `\| limit` key is introduced |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key" | agrees | BGP family limits are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No legacy spelling shims are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No conflicting view/child registrations are added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "A configured object whose name is the word of a child command" | agrees | Policy/rule naming follows existing validation |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "The one word typed after `show bgp rib` is an IP form" | agrees | `show bgp rib` and `show rib` are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | Existing `show policy routes` pipe order is preserved |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Reuses the existing `show policy routes` command without adding plural subcommands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | `show policy routes` answers its policy row list directly |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "`show bgp \| summary` answers the BGP summary" | agrees | BGP summary is untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | BGP summary state cell is untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | Rules use lowercase `name` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | Added fields (`active`, `probe-state`, `switchovers`) are plain lowercase kebab-case with no display-only override |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means" | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "we also want to be able to filter per the destination ip (ip)" | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "On `show bgp peer`, `name` selects a configured name only." | agrees | BGP peer selectors are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/policyroute` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | BGP commit announcements are untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Static policy groups hold values without per-entry expiry." | agrees | Static policy groups referenced by `policy route` keep permanent membership |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | `policy route` keeps commit-only group restrictions unchanged |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Dynamic address-group expiry is untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "restrict each `dynamic` address group to at most one firewall table" | agrees | `ze_pr` stays one table and introduces no cross-table dynamic group |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | `p.FirewallTablesReplace` only replaces the `"policy-routes"` `ze_pr` table reservation and preserves learned dynamic group entries on all firewall tables |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/policyroute` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `policyroute` validates `when sla`, `then interface`, and IPv6 `next-hop` statically in query/validate mode without opening netlink or subscribing to EventBus |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/policyroute` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | `policy-routes` preserves existing network-instance guard support and does not alter routing plugin VRF architecture |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute` | "Replace `firewall domain-group` with an address group" | agrees | `policy route` continues referencing `policy address-group` only |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute` | "Move the bounded change log for sourced address groups" | agrees | Sourced address-group history in `statestore` is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/firewall`, `pkg/plugin/rpc` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | `ze-firewall:tables-replace` keeps its reservation-keyed `BusExemptReason`; `policy-routes` declares Stage 1 `Sends` (`cli:show sla probe`) and `Receives` (`sla:state-change`, `interface:*`) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | `policy-routes` relies on lossless EventBus delivery for `(sla, state-change)` and `internal/core/iface/events` |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | `policy-routes`'s `OptionalDependencies: ["sla"]` + `ConfigNeeds` preserves optional-plugin boot failure handling unchanged |
| `docs/architecture/api/process-protocol.md` | Design decisions | `pkg/plugin/rpc` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | ExaBGP `AS_SET` grants are untouched; no new wire privilege grant is added |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why" | agrees | `\| implied` formatting is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike" | agrees | `policy-routes` declares Stage 1 `Sends` and `Receives` for SLA and interface events/commands |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them." | agrees | Bus `send > to` semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Bus `receive > from` semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Bus allow-list enforcement is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Bus filter compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | No exclusive-role arbitration is added to the bus |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Bus effective-filter display is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners." | agrees | gNMI TLS rules are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | BGP RIB distribution controls are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a destination peer on the direct rail" | agrees | BGP ADD-PATH direct rail is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "The dissemination role graph is compiled once per input generation" | agrees | Dissemination role graph compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot." | agrees | API config session delta commits are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | `pkg/plugin/rpc` | "REST, gRPC and gNMI give no access to a caller that did not log in, on loopback too, as MCP does not." | agrees | Management API authentication rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `pkg/plugin/rpc` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | `policy-routes` remains kernel-plane-only (`DataPlaneFeatures: kernel`) and refuses VPP mismatch at commit |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `pkg/plugin/rpc` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Data-plane mismatch verdicts are preserved unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | VPP firewall verifier rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall`, `internal/plugins/policyroute` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | `policy-routes` uses `kernel` as its plane name |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | BGP export next-hop rewriting is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | BGP policy statements are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | `pkg/plugin/rpc.FilterInsertion` is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Within an export chain, explicit next-hop sets" | agrees | BGP export next-hop provenance is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains." | agrees | BGP next-hop attributes are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | BGP originated-route next-hop rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Every automatic filter-chain member Ze inserts" | agrees | Implied filter-chain display is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Existing service startup behavior is preserved |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Startup vs commit data-plane mismatch handling is preserved |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Firewall `HoldsBoot` and essential-service rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Existing plugin failure handling is preserved |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Existing boot failure handling is preserved |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above. Configuration apply order is independent of process startup." | agrees | `policy-routes` uses existing plugin failure handling and config apply ordering |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor locking is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | BGP peer validation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP peer retry logic is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | `policyroute` emits leaf-list `source-address`/`destination-address` arrays in its contributed `ze_pr` JSON |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration on `(mpls-fib, entry)`" | agrees | MPLS ingress is untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | Built-in authorization profiles are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/firewall` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | BGP prefix-lists are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`)" | agrees | BGP reactor commands are untouched |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | BGP duplicate-router-id handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/policyroute` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused, and refusing to start is not the answer either: Ze gets a rescue feature" | agrees | `when sla`, `then interface`, and IPv6 `next-hop` validation runs through standard policyroute startup parsing so refused configs trigger the rescue fallback rather than dropping a policy route |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/policyroute` | "When startup refuses the configuration text itself (including a refused value inside an additional or essential service, or a missing group in a policy route), Ze executes itself once and runs the last configuration that ran on this router whole" | agrees | Refused `policy route` SLA/interface/next-hop configs participate in the existing rescue fallback path unchanged |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included." | agrees | BGP LLGR stale route distribution is untouched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `pkg/plugin/rpc` | "The RIB owes no order between different prefixes it sends together" | agrees | BGP RIB output ordering is untouched |
| `docs/architecture/resolve.md` | Design decisions | `pkg/plugin/rpc` | "Ze itself never reads or uses `resolv.conf` at runtime on any platform: the daemon obtains DNS servers from configured `name-server` entries and dynamically learned sources" | agrees | `policy-routes` never reads `/etc/resolv.conf` |
| `docs/architecture/resolve.md` | Design decisions | `pkg/plugin/rpc` | "CLI commands obtain DNS servers from standard local `ze.conf`" | agrees | `policy-routes` uses no offline DNS resolver and keeps `/etc/resolv.conf` untouched |
| `docs/architecture/resolve.md` | Design decisions | `pkg/plugin/rpc` | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from the host's DNS (`/etc/resolv.conf` or the OS resolver)." | agrees | `policy-routes` does not query host DNS |
| `docs/architecture/resolve.md` | Design decisions | `pkg/plugin/rpc` | "Local CLI DNS configuration lives in the standard `ze.conf` (using `system { name-server ...; }`), not in a separate client-only file" | agrees | No separate DNS configuration file is added |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `pkg/plugin/rpc` | "The RIB code the reactor code are based on the same commit compile and therefore the families implemented are the same in both side" | agrees | RIB/reactor address-family parity is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | Isolated `internal/plugins/sla/policyroute/yang/` compiles through `./le yang glue` cache manifest |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Only `.yang` sources are tracked in git; generated glue stays in the ignored build cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or confirmation prompts" | agrees | Interactive CLI keybindings are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration. The YANG node that holds them MUST be defined by X's module, attached to the client's tree by `augment`, and MUST NOT exist in a binary that does not carry X." | agrees | `when sla` is defined in `sla`'s isolated nested module `internal/plugins/sla/policyroute/yang/ze-sla-policyroute-conf.yang` via `augment` and does not exist in binaries built without `ze_sla` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's compound-gated augment (`ze_bgp && ze_bfd`)." | agrees | Follows the exact compound-gated augment pattern (`ze_sla && ze_policyroute`) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | BFD client grammar is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Config editor session adoption is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The adoption offer is by identity (account and origin)." | agrees | Config editor session adoption identity is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Adopting requires the `config set` permission, the one typing the same changes needs" | agrees | Config editor session permissions are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Only the sessions of the same user and the same origin are offered for adoption or can be adopted." | agrees | Config editor session scoping is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The config editor's session verbs are verb first: `show sessions` lists the editing sessions" | agrees | Config editor session verbs are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The allow and deny source lists of a service are checked by the service itself, on the connection or datagram it receives." | agrees | Service source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists, and the firewall enforces them" | agrees | WireGuard firewall source lists are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | `policyroute` keeps referencing `policy address-group` via shared resolution |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit, and the refusal carries the fix." | agrees | `tablesReplaceHandler` routes through `ParseFirewallConfig` preserving empty-group refusal semantics |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | `none` keyword semantics are preserved through `ParseFirewallConfig` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | Literal `[ none ]` handling in `ParseFirewallConfig` is preserved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | Group-holding-`none` semantics in `ParseFirewallConfig` are preserved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own" | agrees | `FirewallTablesReplaceInput.Policy` passes `policy` group definitions to `ParseFirewallConfig` so contributed tables resolve `@name` without declaring table-local `"set"` entries |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An address group names each source of its members by the form of its entries: `cidr [ ... ]` holds prefixes and bare host addresses" | agrees | `policy address-group` schema is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A list may name a defined empty group alongside other members." | agrees | Mixed empty-group list resolution in `ParseFirewallConfig` is preserved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | Policy group names and schemas are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups." | agrees | Family compatibility checks in `ParseFirewallConfig` are preserved |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Shared `sourceaccess` LPM precedence is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Equal-length matches on both service lists deny access. This applies to literals and expanded groups alike." | agrees | Shared `sourceaccess` tie-break is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback." | agrees | Management lockout protection is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `policy` root startup pruning protection is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies." | agrees | IPsec bypass/discard policies are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Address group source exclusivity is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Address group `url` handling is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Address group `invert` modifier is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty placeholder or explicit `none`." | agrees | Address group `invert` validation is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit: refuse `invert yes` on `dynamic` address groups at commit" | agrees | Dynamic address group `invert` refusal is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }` beside `address-group`" | agrees | Superseded by the 2026-12-20 row below |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source (`external { family ipv4\|ipv6; interval true\|false; size <n>; timeout <sec>; }`)" | agrees | `policy address-group external` is preserved unchanged through `ParseFirewallConfig` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | `policyroute` uses unary `policy address-group` only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef and reach it through YANG import (uses / type) rather than defining the same YANG twice." | agrees | `ze-sla-policyroute-conf.yang` imports `ze-policyroute-conf` and augments `when` rather than duplicating leaves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/policyroute` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF key references." | agrees | `then { tcp-mss ...; }` keeps combining cleanly with `then interface` and IPv6 `next-hop` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Every service that contacts a configured server states the source address of its packets: an IP address, or `auto`, which lets the operating system choose." | agrees | `policyroute` initiates no outbound server connections |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "The source address of the row above is set on each server, not once for the service" | agrees | `policyroute` initiates no outbound server connections |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Ze has no built-in server. It contacts no outside service, a DNS or whois server for example, that the configuration does not name." | agrees | `policyroute` contacts no outside server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "An IPsec peer that Ze connects to follows the source address rule of a server: its `local-address` is an IP address or `auto`" | agrees | IPsec peer configuration is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "Completion lists the well-known public DNS servers (Google, Cloudflare and others) and the known whois servers" | agrees | DNS/whois completion is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/firewall` | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`), outbound `source-address` also accepts `listener`" | agrees | Listener-bound source-address selection is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/plugins/policyroute` | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path: startup never cuts or prunes `policy`." | agrees | Refused `policy route` startup configs fall back to the earlier accepted config via rescue rather than pruning `policy` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Config enters via `policy { route <name> { rule <r> { when { sla <probe> <state>; ... } then { ... } } } }` (with `when sla` augmented by isolated `internal/plugins/sla/policyroute/yang/` under `ze_sla && ze_policyroute`).
- Runtime SLA transitions enter via EventBus `(sla, state-change)` and `OnAllPluginsReady` / live-reload / reconnect snapshot RPC `ze-sla:show-probe`.
- Tunnel interface recreation events enter via `internal/core/iface/events` EventBus, triggering re-resolution through ConfigureSafe `p.ResolveInterface` (`rpc.MethodIfaceResolve`).

### Transformation Path
1. `OnConfigVerifyWithContext` parses `when sla`, `then interface`, and IPv4/IPv6 `next-hop`, verifies mutual exclusion across routing targets and mandatory explicit rule disposition (`accept`, `drop`, or `continue`), validates address-family consistency between match predicates and IPv4/IPv6 `next-hop`, validates `probe` names via `ze:reference "sla-probe"`, runs `allocator.translate` across all rules to prove marks and auto-tables fit, and stages the candidate policies.
2. `OnConfigure` / `OnConfigApply` resolves `then interface` `Ifindex` via ConfigureSafe `p.ResolveInterface`, reconciles full-config `ip rule`s and deduplicated auto-tables (`2000`–`2999`) via `replaceRules`, filters `ze_pr` terms by current `when sla` probe state, and installs active `ze_pr` terms via ConfigureSafe `p.FirewallTablesReplace` (emitting already-narrowed per-family terms `<policy>-<rule>-<N>` with `TermFamilies="ipv4"` followed by `<policy>-<rule>_v6-<N>` with `TermFamilies="ipv6"`, passing the delivered `policy` section so daemon `ParseFirewallConfig` lowers `@address-group`/`@port-group` into `pg4_*`/`pg6_*`/`pgp_*` sets while preserving exact `next-hop` family narrowing and ordering, and omitting zero-action rules).
3. `OnStarted` starts the long-lived SLA coordinator goroutine; `OnAllPluginsReady` (after every startup phase freezes command registries) — and any live `OnConfigApply` that adds new `when sla` probe references — triggers a snapshot sync via `ze-sla:show-probe` (Stage 1 `Sends` `cli:show sla probe`) to reconcile any already-degraded/down probe immediately. Thereafter `(sla, state-change)` events toggle matching `when sla` terms in `ze_pr` via `p.FirewallTablesReplace` while preserving all installed fwmarks, `ip rule`s, and auto-tables.
4. `show policy routes` reports each rule's configured action plus `active`, `probe-state`, and `switchovers` on `when sla` rules.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `sla` plugin ↔ `policyroute` plugin | EventBus `(sla, state-change)` + `OnAllPluginsReady` / reload RPC `ze-sla:show-probe` (`OptionalDependencies: ["sla"]` + `ConfigNeeds`) | No |
| `policyroute` plugin ↔ `firewall` component | ConfigureSafe `rpc.MethodFirewallTablesReplace` (`p.FirewallTablesReplace` with optional `Policy` and `TermFamilies`, declared in `ze-firewall-api.yang`) in both internal and forked placements | No |
| `policyroute` plugin ↔ `iface` component | ConfigureSafe `rpc.MethodIfaceResolve` (`p.ResolveInterface`) + `internal/core/iface/events` EventBus in both internal and forked placements (without `StartAfter: ["interface"]`) | No |
| `policyroute` plugin ↔ Linux kernel | Netlink `RouteAdd`/`RouteDel` and `RuleAdd`/`RuleDel` for IPv4/IPv6 `next-hop` and `LinkIndex` auto-routes (no auto-table churn on SLA transitions) | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `test/`, and `docs/` for `"show policy routes"`, `policyroute`, and `ze_pr` (`rg -n "show policy routes|ze_pr" internal/ test/ docs/`). Existing `.ci` tests (`test/policy/policy-set-reference.ci`, `test/plugin/policy-routes-show.ci`) and `internal/plugins/policyroute/cmd_show_test.go` consume `show policy routes` rows (`name`, `interfaces`, `rules` with `name` and `action`). Existing static rules keep identical `name` and `action` fields; `when sla` rules add optional `active`, `probe-state`, and `switchovers` fields omitted on non-SLA rules.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Engine op `ze-firewall:tables-replace` (`rpc.MethodFirewallTablesReplace`) | writer | `pkg/plugin/sdk/sdk_firewall_tables.go` `(*Plugin).FirewallTablesReplace`, called by `internal/plugins/policyroute/` (and existing contributors) | Existing callers omit `Policy`/`TermFamilies`; `policyroute` passes optional `Policy` section and per-term `TermFamilies` (`ipv4`/`ipv6`) | Backward-compatible additive `Policy` and `TermFamilies` fields (`omitempty`) |
| Engine op `ze-firewall:tables-replace` (`rpc.MethodFirewallTablesReplace`) | reader | `internal/component/firewall/register_contribution.go` `tablesReplaceHandler`, declared in `internal/component/firewall/yang/ze-firewall-api.yang` | Parses `Policy` into `policygroup.Lookup` and applies `TermFamilies` constraint when present, else existing defaults | Backward-compatible extension enabling `@group` sets and exact family narrowing in contributed tables |
| `show policy routes` JSON/table | writer | `internal/plugins/policyroute/register.go` `formatPolicies` | Emits `showPolicy` / `showRule` structs | Preserve existing fields for non-SLA rules; add `active`, `probe-state`, `switchovers` with `omitempty` for `when sla` rules |
| `show policy routes` JSON/table | reader | `test/policy/*.ci`, `test/plugin/policy-routes-show.ci`, and CLI/API clients | Assert `name`, `interfaces`, `rules` | Preserved unchanged; new tests cover `when sla` fields |
| Netlink auto-route (`rtproto.PolicyRoute`) | writer | `internal/plugins/policyroute/rules_linux.go` `applyAutoRoutes` | Linux kernel routing table 2000..2999 | Preserve IPv4 gateway routes; extend to IPv6 `next-hop` and `LinkIndex` (`then interface`) |
| Netlink auto-route (`rtproto.PolicyRoute`) | reader | Linux kernel FIB (`ip rule` fwmark lookup in tables 2000..2999) and `internal/plugins/policyroute/doctor_linux.go` | Kernel forwards marked packets via auto-table default route | Preserved; IPv6 and interface-only routes are native Linux netlink route entries |

### Integration Points
- `internal/plugins/sla/policyroute/yang/` + `feature-gates.txt` (`ze_policyroute internal/plugins/sla/policyroute`) - isolated nested schema package augmenting `/policy:policy/policyroute:route/policyroute:rule/policyroute:when` with `sla` (`probe` + `state`) under automatic `ze_sla && ze_policyroute` gating.
- `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` - add `leaf interface` and IPv6 support on `leaf next-hop` under `container then`.
- `internal/component/firewall/register_contribution.go`, `internal/component/firewall/yang/ze-firewall-api.yang`, and `pkg/plugin/rpc/firewall_tables.go` - extend `FirewallTablesReplaceInput` and `rpc tables-replace` with optional `Policy` and `TermFamilies` (`ipv4`/`ipv6`) so `tablesReplaceHandler` lowers `@address-group`/`@port-group` references into `pg4_*`/`pg6_*`/`pgp_*` sets while preserving exact `next-hop` family narrowing and `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering.
- `internal/plugins/policyroute/register.go` - declare `OptionalDependencies: []string{"sla"}` + `ConfigNeeds` (`policy route * rule * when sla`), Stage 1 `Receives`/`Sends`, and uniform `p.FirewallTablesReplace` + `p.ResolveInterface` calls (removing `RunsInProcessOnly`).
- `internal/plugins/policyroute/rules_linux.go` - extend `autoRouteSpec` and netlink programming to IPv6 `NextHop` and `LinkIndex` (`interface`).
- `internal/plugins/policyroute/register_doctor_codes.go` - register diagnostic codes for unresolved `then interface` targets and SLA service absence, exposed via Stage 1 `DoctorChecks`/`OnDoctorCheck`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | SLA state arrives over EventBus/RPC; kernel updates go through `ruleInstaller` (`rules_linux.go`); `ze_pr` goes through `p.FirewallTablesReplace`; logical interfaces go through `p.ResolveInterface` |
| No unintended coupling (components stay isolated) | Yes | `policyroute` never imports `internal/plugins/sla`; `internal/plugins/sla/yang` never imports `internal/plugins/policyroute/yang`; cross-gate coupling declared via `OptionalDependencies` + `ConfigNeeds` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `policyroute` fwmark/auto-table allocator, `replaceRules`, `iprule`, extended `rpc.MethodFirewallTablesReplace`, Child 1's `rpc.MethodIfaceResolve`, and Child 1's evaluator `hold-down` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Pure value state tables; fwmarks, `ip rule`s, and auto-tables stay invariant across SLA events |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No per-feature switch/field in core; `policyroute` self-registers its cross-gate coupling, EventBus subscription, Stage 1 doctor checks, and metrics; `FirewallTablesReplaceInput.Policy` is generic for any contributor |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Checked `feature-gates.txt`, `internal/plugins/policyroute/register.go`, and `internal/component/config/yang`; probe references derive from `"sla-probe"` reference source under automatic `ze_sla && ze_policyroute` gating |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Omitting inactive `when sla` terms from `ze_pr` via `p.FirewallTablesReplace` while preserving fwmarks/`ip rule`s/auto-tables across transitions is atomic and avoids kernel table/rule churn | Single nftables table transaction per update in `tablesReplaceHandler`; Child 1 holds probe hysteresis/hold-down | Would require pre-allocated netlink route swaps if nftables transactions proved slow under rapid probe churn | Linux netns failover test (`TestSLAPolicyRouteEndToEndFailover`) | unvalidated |
| A-2 | `then interface` only targets L3 point-to-point interfaces (`xfrm`, `gre`, `ipip`, `sit`, `wg`, `ppp`) or interfaces whose routes work with device-only routes (`LinkIndex`) | Linux routing table semantics | Multi-access L2 interfaces without a next-hop IP require ARP/NDP unless the peer uses proxy ARP | `TestAutoRouteIPv6AndInterfaceLinux` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Tunnel interface (`xfrm0`, `wg0`, `ppp0`) is recreated with a new kernel `Ifindex` while active | Route disappears from auto-table or `ENODEV` on route install | Subscribe to `internal/core/iface/events` EventBus (`created`, `up`, `down`), re-query `p.ResolveInterface`, and re-install the auto-route when the interface comes up with its new `Ifindex` |
| R-2 | `policyroute` restarts, reconnects, or live-reloads a first `when sla` rule while an SLA probe is already `degraded` or `down` | Traffic briefly hits wrong rule after restart or reload | Fetch initial snapshot via `ze-sla:show-probe` RPC in `OnAllPluginsReady` (after all startup phases freeze command registries) and trigger an async snapshot sync when live `OnConfigApply` introduces new `when sla` probe references |
| R-3 | Concurrent config reload races with an in-flight SLA state event | Stale `ze_pr` rule active after reload edits rules | Serialize config apply and SLA events through the single coordinator mutex / worker loop and stamp every event with config generation |
| R-4 | Operator forgets a trailing unconditional fallback rule after conditional `when sla` rules | Packets fall through to kernel `main` table when primary probes are `down` | Document ordered `when sla` + explicit fallback rule pattern clearly in `docs/guide/policy-routing.md` (`accept`, `drop`, or `degraded`-state rule) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Traffic matched by a `when sla` rule could be gated incorrectly or steered to the wrong interface/next-hop; static `policy route` rules are unaffected. |
| How is it reverted? | Single child commit revert in `internal/plugins/policyroute/`, `internal/plugins/sla/policyroute/`, `internal/component/firewall/`, and `pkg/plugin/rpc/`. |
| Who else touches this path? | `plan/post-release/features/spec-policyroute-reload-make-before-break.md` and `plan/post-release/features/spec-network-services-2-firewall-policyroute-defects.md`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `policy route ... when { sla ... } then { interface ...; accept; }` config + `(sla, state-change)` EventBus event | → | `policyroute` SLA gate -> `p.FirewallTablesReplace` active-rule filter (preserving `IPRules` and `AutoRoutes`) | `TestPolicyRouteSLASwitchoverWiring` |
| Forked `policyroute` subprocess with `@address-group` rule, aliased `then interface`, and `(sla, state-change)` | → | `p.FirewallTablesReplace` (with `Policy` + `TermFamilies`) + `p.ResolveInterface` + `OnAllPluginsReady` `ze-sla:show-probe` + EventBus -> active-rule swap -> `show policy routes` | `TestPolicyRouteForkedSLASwitchover` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `policy route` rules configured with `when { sla <probe> <state>; }` (`healthy`, `degraded`, `down`, `not-down`, `not-healthy`), `then interface <iface>`, IPv6 `then next-hop <addr>`, and explicit `accept`/`drop`/`continue` | Config validates, allocates stable fwmarks/`ip rule`s/deduplicated auto-tables (`2000..2999`) for all configured rules, activates matching `ze_pr` terms, and `show policy routes` reports `active`, `probe-state`, and `switchovers` on SLA-gated rules | Static `accept`, `drop`, `continue`, `table`, and IPv4 `next-hop` rules keep their existing behavior, deduplicated auto-tables, and output unchanged |
| AC-2 | Primary rule has `when { sla primary healthy; } then { interface xfrm0; accept; }` followed by backup rule `then { interface xfrm1; accept; }`, and `primary` emits `(sla, state-change)` to `degraded` or `down` | `policyroute` drops the primary rule's term from `ze_pr` via `p.FirewallTablesReplace` while preserving all allocated fwmarks, `ip rule`s, and auto-tables (`replaceRules`), increments `ze_policyroute_sla_switchovers_total`, and traffic falls through to the backup rule over `xfrm1` | Packets already transmitted on the old interface prior to `ze_pr` swap drain naturally |
| AC-3 | `primary` recovers back to `healthy` after Child 1's `hold-down` elapses and emits `(sla, state-change)` | `policyroute` re-adds the primary rule's term in `ze_pr` ahead of the backup rule, restoring primary traffic cleanly via first-match-wins `accept` | None; preemption timing is governed uniformly by Child 1's evaluator `hold-down` |
| AC-4 | All conditional `when sla` rules become inactive simultaneously (`down` when matching `healthy`) | Matching packets fall through in declared order to the operator's explicit fallback rule (`accept`, `drop`, or a `degraded`-state rule) | Explicit ordered trailing rules replace implicit fallback modes so traffic behavior is always stated explicitly in config |
| AC-5 | `policyroute` runs as a forked external plugin subprocess with `@address-group` / `@port-group` rules and selector-aliased (`os-name`/`mac/match`) `then interface` targets | Contributes `ze_pr` with resolved `pg4_*`/`pg6_*`/`pgp_*` sets, exact `next-hop` family narrowing, and exact `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` order via ConfigureSafe `p.FirewallTablesReplace` (passing `Policy` and `TermFamilies`), resolves logical `then interface` targets via ConfigureSafe `p.ResolveInterface` + `internal/core/iface/events`, subscribes to `(sla, state-change)`, reconciles initial state in `OnAllPluginsReady` (and on live reload adding new `when sla` probes) via `ze-sla:show-probe`, and updates active rules identically to in-process mode | None; process-boundary parity is mandatory |
| AC-6 | Invalid config (`when sla` missing `<state>`, unknown `<probe>`, `then interface` paired with `table`/`next-hop` or `drop`, reserved table ID, or IPv4/IPv6 family mismatch), or builds with `ze_policyroute && !ze_sla` or `ze_sla && !ze_policyroute` | Commit and `ze config validate` refuse invalid config with an `opererr` error naming the offending field, reason, and fix command; `ze_policyroute && !ze_sla` passes `RefuseUnheldCompiledRegistrations` and rejects `when sla` as unknown; `ze_sla && !ze_policyroute` passes `./le arch tier check` and `./le yang glue check` with zero `policyroute` imports | None; invalid config and missing compile gates fail closed |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Steers branch traffic with ordered `when { sla wan1 healthy; } then { interface xfrm0; accept; }` + fallback `then { interface xfrm1; accept; }` and injects loss on `wan1` | Prober -> evaluator -> EventBus -> `policyroute` -> `ze_pr` rule toggle -> packets fall through to `xfrm1` | `TestSLAPolicyRouteEndToEndFailover` |
| 2 | Steers traffic across IPv4/IPv6 WAN `next-hop`s gated by HTTP/DNS SLA probes and drops primary | HTTP/DNS -> evaluator -> EventBus -> `policyroute` -> `ze_pr` rule toggle -> `show policy routes` | `test/plugin/sla-policyroute-failover.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestWhenSLAPredicateMatching` | `healthy` (`init`/`healthy`), `degraded`, `down`, `not-down`, `not-healthy` evaluation and recovery preemption | |
| `TestWhenSLAConfigAndFamilyValidation` | Missing/invalid SLA state, unknown probe reference, `interface` + `table`/`next-hop`/`drop` conflict, IPv6 `next-hop` family mismatch refusals | |
| `TestPolicyRouteWithoutSLACompileGate` | Builds with `ze_policyroute && !ze_sla` (passes `RefuseUnheldCompiledRegistrations`) and `ze_sla && !ze_policyroute` (zero `policyroute` imports under `./le arch tier check` / `./le yang glue check`) | |
| `TestPolicyRouteSLASwitchoverWiring` | `(sla, state-change)` toggles only active `ze_pr` terms while preserving allocated fwmarks, `ip rule`s, and auto-tables | |
| `TestPolicyRouteReloadPreservesSLAState` | Unrelated `policy` edit preserves probe state cache and switchover counter | |
| `TestFirewallTablesReplaceWithPolicyGroups` | `tablesReplaceHandler` resolves `@address-group`/`@port-group` into `pg4_*`/`pg6_*`/`pgp_*` sets with exact `TermFamilies` narrowing and `<policy>-<rule>-<N>` / `<policy>-<rule>_v6-<N>` ordering, keeping backward compatibility when omitted | |
| `TestAutoRouteIPv6AndInterfaceLinux` | Linux netns proof of IPv6 `next-hop` and `interface`-only (`LinkIndex`) auto-routes | |
| `TestSLAPolicyRouteEndToEndFailover` | Linux netns forwarding proof: ICMP/HTTP/DNS degradation moves forwarded packets across ordered rules | |
| `TestPolicyRouteForkedSLASwitchover` | Forked `policy-routes` subprocess contributes `ze_pr` with `@address-group` via `p.FirewallTablesReplace`, resolves aliased interfaces via `p.ResolveInterface`, reconciles in `OnAllPluginsReady` (and live reload), receives SLA state, and updates active rule state | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Auto-table allocation across static + conditional rules | 2000..2999 | 2000, 2999 (500 distinct targets) | N/A | 501st distinct target refused |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `policy-route-sla-parse` | `test/parse/policy-route-sla-parse.ci` | Valid/invalid `when sla`, `then interface`, and IPv6 `next-hop` syntax, `ze:reference "sla-probe"`, target/disposition conflict refusals | |
| `sla-policyroute-failover` | `test/plugin/sla-policyroute-failover.ci` | Live daemon runs SLA probes + ordered `when sla` `policy route` rules, degrades primary, verifies `show policy routes` active toggle and recovery after hold-down | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A (no wire protocol change; kernel netlink forwarding is proven by Linux netns tests above) | — | — | — | |

## Subsystems changed

- `internal/plugins/sla` - add isolated nested `policyroute/yang/` schema package (`ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`, automatic `ze_sla && ze_policyroute` gating) holding `ze-sla-policyroute-conf.yang` augmenting `/policy:policy/policyroute:route/policyroute:rule/policyroute:when` with `sla`
- `pkg/plugin/rpc` - extend `FirewallTablesReplaceInput` with optional `Policy json.RawMessage` and optional `TermFamilies map[string]string` (`omitempty`)
- `internal/component/firewall` - declare optional `policy` and `term-families` inputs on `rpc tables-replace` in `yang/ze-firewall-api.yang`, and update `tablesReplaceHandler` (`register_contribution.go`) + `ParseFirewallConfig` options to apply `policygroup.FromSection` and per-term `TermFamilies` narrowing
- `internal/plugins/policyroute` - add `PolicyMatch.SLA` filtering, `then interface` and IPv6 `next-hop` target parsing/validation (paired with explicit `accept`/`drop`/`continue` disposition), cross-gate registration (`OptionalDependencies: ["sla"]` + `ConfigNeeds`, Stage 1 `Receives`/`Sends`), remove `RunsInProcessOnly`, generalized IPv4/IPv6/`LinkIndex` `autoRouteSpec` sharing deduplicated auto-tables (`2000..2999`), uniform `p.FirewallTablesReplace` + `p.ResolveInterface` calls, EventBus `(sla, state-change)` + `OnAllPluginsReady`/reload `ze-sla:show-probe` coordinator, Prometheus switchover counter, Stage 1 runtime doctor checks, and enriched `show policy routes`

### Integration Checklist

| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/sla/policyroute/yang/ze-sla-policyroute-conf.yang` (`ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`), `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` (`then interface` + IPv6 `next-hop`), and `internal/component/firewall/yang/ze-firewall-api.yang` (`policy` + `term-families` inputs on `rpc tables-replace`) |
| YANG validation constraints | Yes | `enumeration` (`healthy`, `degraded`, `down`, `not-down`, `not-healthy`), `ze:reference "sla-probe"`, `ze:help`, `description` |
| YANG custom validators | No | Uses existing IPv4/IPv6 address parsing and Child 1's `ze:reference "sla-probe"` |
| CLI commands/flags | Yes | Enriched `show policy routes` output (no new root command) |
| CLI grammar (keyword before value) | Yes | Preserves existing `show policy routes` grammar and pipes |
| Editor autocomplete | Yes | Automatic for `when sla` state enum and `probe` via `ze:reference "sla-probe"` |
| Functional test for new RPC/API | Yes | `test/parse/policy-route-sla-parse.ci`, `test/plugin/sla-policyroute-failover.ci` |
| Pipe completeness | Yes | Existing `show policy routes` pipe chain preserved |
| Env var registration | No | All knobs live in YANG |
| Doctor check for runtime dependencies | Yes | Stage 1 `sdk.Registration.DoctorChecks` / `OnDoctorCheck` verifying `then interface` resolution and `sla` reachability |
| Doctor code per problem class | Yes | `doctor-policyroute-sla-unavailable`, `doctor-policyroute-interface-unresolved` in `internal/plugins/policyroute/register_doctor_codes.go` |
| Prometheus counters/metrics | Yes | `ze_policyroute_sla_switchovers_total{policy,rule}`, `ze_policyroute_sla_rule_active{policy,rule}` |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family |

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/policy-routing.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/policy-routing.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/policy-routing.md`, `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | No | Additive `omitempty` fields on existing `show policy routes` |
| 5 | Plugin added/changed? | No | Extends existing `policy-routes` plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/policy-routing.md` |
| 7 | Wire format changed? | No | No wire protocol change |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` (optional `Policy` and `TermFamilies` fields on `FirewallTablesReplaceInput` and `ze-firewall-api.yang`) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC changes |
| 10 | Test infrastructure changed? | No | Uses existing Go, Linux netns, and `.ci` harnesses |
| 11 | Affects daemon comparison? | No | Post-release experimental feature |
| 12 | Internal architecture changed? | Yes | `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/api/process-protocol.md` |
| 13 | Route metadata keys added/changed? | No | No route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugin or command path |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/policyroute/policy-routing.md` anchors `model.go`, `register.go`, `translate.go`, `rules_diff.go` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/policy-routing.md` |

## Design presentation

### What changes

Extends `policy route` rules with `when { sla <probe> <state>; }` (isolated in `internal/plugins/sla/policyroute/yang/` under automatic `ze_sla && ze_policyroute` gating, with `OptionalDependencies: ["sla"]` + `ConfigNeeds`) and `then interface` / IPv6 `next-hop` forwarding targets (paired with explicit `accept` / `drop` / `continue` disposition), backed by uniform internal/forked `p.FirewallTablesReplace` (with optional `Policy` + `TermFamilies` declared in `ze-firewall-api.yang`), Child 1's ConfigureSafe `p.ResolveInterface`, and `OnAllPluginsReady`/reload snapshot sync so active rules toggle cleanly in `ze_pr` on SLA transitions while keeping fwmarks, `ip rule`s, and deduplicated auto-tables (`2000..2999`) invariant.

### Before and after

1. **Before:** A `policy route` rule can only match L3/L4 packet headers and steer to one `table N` or IPv4 `next-hop`; tunnel health cannot gate rule evaluation and unnumbered tunnel interfaces cannot be named directly.
2. **After:** An operator writes ordered rules with `when { sla wan1 healthy; } then { interface xfrm0; accept; }` followed by backup and fallback rules, moving traffic across tunnels or IPv4/IPv6 WAN links automatically on SLA transitions while `show policy routes` reports active status, probe state, and switchovers.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Nested `then { path-group { ... } }` with `on-all-failed` (original draft) | Mixed SLA health/failure conditions into `then` instead of `when`; superseded per C-6 (Thomas, 2026-12-27) in favor of `when { sla <probe> <state>; }` alongside explicit ordered rules |
| Put `ze:reference "sla-probe"` inside `ze-policyroute-conf.yang` or `internal/plugins/sla/yang/` | In `ze-policyroute-conf.yang` it fails `RefuseUnheldCompiledRegistrations` when `!ze_sla`; in `internal/plugins/sla/yang/` `./le yang glue update` blank-imports `policyroute/yang` unconditionally under `ze_sla`, breaking `ze_sla && !ze_policyroute` |
| In-process Go callback from `sla` into `policyroute` | Breaks when `policyroute` runs as a forked subprocess (`ai/doors/system.md`) |

### Documents departed from

- `docs/architecture/policyroute/policy-routing.md`, section `One terminal action per rule`: previously stated `"Only one of accept, drop, table or next-hop is allowed."`. After this work (building on mandatory explicit `accept`/`drop`/`continue` rule disposition), `interface` joins `table` and IPv4/IPv6 `next-hop` as a forwarding target paired with explicit `accept` or `continue`, while `when sla` gates rule activity inside `when`; `policy-routing.md` is updated alongside the code.
- `docs/architecture/policyroute/policy-routing.md`, section `The registry pattern this reinforces`: previously stated `"is how a non-firewall plugin contributes nftables tables."` (`firewall.RegisterTables("policy-routes", tables)` followed by `firewall.Reconcile()`). After this work, `policy-routes` contributes `ze_pr` through ConfigureSafe `p.FirewallTablesReplace` (extended with optional `Policy` and `TermFamilies` in `pkg/plugin/rpc` and `ze-firewall-api.yang`) uniformly in both internal and forked placements with generation cleanup, and `policy-routing.md` plus `table-ownership-and-shutdown-flush.md` are updated in the same change.
- `docs/architecture/policyroute/policy-routing.md`, section `What a stop leaves, and the start that follows it`: previously stated `"The option is read in process, like the table registry, so policy-routes declares \`RunsInProcessOnly\`"`. After this work, `policy-routes` obtains flush-on-shutdown configuration and table/interface services over RPC/SDK, removes `RunsInProcessOnly: true`, and supports forked execution (`policy-routing.md` and `register_process_test.go` updated alongside the code).

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | SLA syntax in `policy route` and failure handling | (a) Condition `when { sla <probe> <state>; }` inside `when` (`healthy`, `degraded`, `down`, `not-down`, `not-healthy`) gating ordered rules with `then interface`/IPv4+IPv6 `next-hop`/`table` and explicit trailing fallback rule (`accept`/`drop`/`continue`); (b) nested `then { path-group { on-all-failed ...; path ...; } }` | (a) Condition `when { sla <probe> <state>; }` inside `when` + explicit ordered fallback rule (superseded earlier `path-group` / `on-all-failed` draft; decided by Thomas, 2026-12-27) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add isolated `internal/plugins/sla/policyroute/yang/` (`ze-sla-policyroute-conf.yang`) + `ze_policyroute internal/plugins/sla/policyroute` in `feature-gates.txt`, add `PolicyMatch.SLA` + `ActionInterface` + IPv6 `next-hop` model/parser/validator (alongside explicit `accept`/`drop`/`continue` disposition), declare `OptionalDependencies: ["sla"]` + `ConfigNeeds`, Stage 1 `Receives`/`Sends`, and Stage 1 runtime doctor checks, and write failing wiring tests (`TestPolicyRouteSLASwitchoverWiring`, `TestPolicyRouteForkedSLASwitchover`, `TestPolicyRouteWithoutSLACompileGate`).
2. **Phase: Generalized netlink auto-routes & uniform RPC table/interface parity** -- extend `FirewallTablesReplaceInput` + `ze-firewall-api.yang` (`Policy` + `TermFamilies` fields) and `tablesReplaceHandler` (`policygroup.FromSection` + per-term family narrowing); extend `autoRouteSpec` and `rules_linux.go` with IPv6 `NextHop` and `LinkIndex` (`interface`) sharing deduplicated auto-tables (`2000..2999`); route `policyroute` through `p.FirewallTablesReplace` (emitting `<policy>-<rule>-<N>` IPv4 terms followed by `<policy>-<rule>_v6-<N>` IPv6 terms) and Child 1's ConfigureSafe `p.ResolveInterface` + `internal/core/iface/events`; prove with `TestFirewallTablesReplaceWithPolicyGroups` and `TestAutoRouteIPv6AndInterfaceLinux`.
3. **Phase: Active-rule SLA gating coordinator** -- implement `when sla` state evaluation (`healthy`, `degraded`, `down`, `not-down`, `not-healthy`), `OnAllPluginsReady` (plus live-reload) snapshot reconciliation via `ze-sla:show-probe`, active-term filtering inside `ze_pr` via `p.FirewallTablesReplace` preserving allocated fwmarks/`ip rule`s/auto-tables, and link-recreation handling.
4. **Phase: Show output, metrics, doctor, docs, and end-to-end tests** -- enrich `show policy routes`, register `ze_policyroute_sla_*` metrics and Stage 1 doctor codes, update `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/firewall/table-ownership-and-shutdown-flush.md`, `docs/architecture/api/process-protocol.md`, and `docs/guide/policy-routing.md`, and run Linux netns + `.ci` tests.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 verified at producing function |
| Feature completeness | Internal and forked `policyroute` both update active rules on live SLA events |
| Correctness | Allocated fwmarks, `ip rule`s, and auto-tables (`2000..2999`) stay invariant across SLA transitions; IPv4/IPv6/interface netlink routes verified |
| Naming | Kebab-case YANG leaves and JSON keys; `ze_policyroute_sla_*` metrics |
| Data flow | Zero imports of `internal/plugins/sla`; reload preserves SLA cache for unchanged `when sla` probes |
| Operator errors and doctor codes | `opererr` on all config refusals; runtime checks via Stage 1 `DoctorChecks`/`OnDoctorCheck` |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Unit + wiring + build-tag tests green | `./le test unit pkg path internal/plugins/policyroute/` and `ze_policyroute`-without-`ze_sla` check |
| Linux netns forwarding failover green | Linux netns tests (`TestAutoRouteIPv6AndInterfaceLinux`, `TestSLAPolicyRouteEndToEndFailover`) |
| Functional tests green | `policy-route-sla-parse.ci` and `sla-policyroute-failover.ci` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Fail closed config | Refuse unknown probe references, missing/invalid SLA states, conflicting routing targets or dispositions, reserved table IDs, and family mismatches at commit |
| Invariant fallback behavior | Conditional `when sla` rules never manufacture implicit blackholes or silent routing overrides; trailing fallback rules state `accept`, `drop`, or backup routing explicitly |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read Current Behavior; if misunderstood → RESEARCH |
| Lint failure | Fix inline; if architectural → DESIGN |
| Functional test fails | Wrong AC → DESIGN; correct AC → IMPLEMENT |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `when { sla <probe> <state>; }` gating rules in `ze_pr` with invariant fwmarks/`ip rule`s/auto-tables | Nested `then { path-group { ... } }` or tearing down auto-tables on every SLA transition | Keeps SLA conditions in `when`, keeps `then` flat, relies on Child 1's single evaluator `hold-down`, and leaves `ip rule`s and deduplicated auto-tables (`2000..2999`) untouched across transitions |
| Isolated nested `internal/plugins/sla/policyroute/yang/` package + `OptionalDependencies`/`ConfigNeeds` | Putting `ze:reference "sla-probe"` in `ze-policyroute-conf.yang` or `internal/plugins/sla/yang/` | Preserves both `ze_policyroute && !ze_sla` (`RefuseUnheldCompiledRegistrations`) and `ze_sla && !ze_policyroute` (`./le arch tier check`, `./le yang glue check`) and declares cross-gate coupling cleanly |
| Generalize `autoRouteSpec` to IPv4/IPv6 + `LinkIndex` | IPv4 gateway-only auto-routes | Required for unnumbered tunnel interfaces (`xfrm0`, `wg0`, `ppp0`) and IPv6 `next-hop` steering |

## Known Limitations

- Immediate failover does not pin existing NATed TCP flows via conntrack marks; conntrack flow pinning is deferred to a future spec if needed for NATed DIA.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced (N-A for Child 3)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-6 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A for Child 3)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-sla-3-policy-routing.md` only, in the same `./le commit create` script
