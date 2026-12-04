# Spec: policy-composable-statement-rules

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Shipped route policy cannot match different prefix ranges on the same peer with different attribute changes or compose multiple allow rules in one chain, blocking standard border-router and transit configurations before first release. |
| RFC gaps | - |
| Depends | - |
| Phase | 6/6 |
| Handoff | - |
| Updated | 2026-12-04 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Replace Ze's split `match` and standalone `modify` filter model with composable, ordered `policy { statement <name> { rule <name> { ... } } }` blocks and pure-data match lists (`prefix-list`, `as-path-list`, `community-match`), while keeping Ze's separate `redistribute` root and unbypassable protocol safety steps.

| Part | What |
|------|------|
| Statement and rule model | Add `policy { statement <name> }` holding ordered `rule <name>` entries with optional `when` conditions, optional `set`/`del`/`increment`/`decrement` edits, a mandatory per-rule `action` (`accept`, `deny`, `next`, `continue`), and an optional statement `default` (`continue` by default, or `accept`/`deny`). |
| Four-action execution semantics | `accept` applies edits and accepts immediately across the chain (while post-policy RFC egress guards and trailing `next-hop:auto` still run); `deny` drops immediately across the chain; `next` applies edits and steps to the next rule in the same statement (falling into `default` on the last rule); `continue` applies edits, exits the statement past `default`, and moves to the next statement in `filters [ ... ]`. Unmatched rules step to the next rule (or `default`). |
| Pure-data match lists and inline prefix match | Remove per-entry `action` from `prefix-list`, `as-path-list`, and `community-match` so lists answer pure membership. Key `prefix-list` entries by name so multiple length ranges on one base prefix (for example `/0..7` and `/25..32` on `0.0.0.0/0`) coexist; make omitted `ge`/`le` exact match (`len..len`), `ge` alone `N..familyMax`, and `le` alone `len..M`. Add inline `prefix` matching inside `when` beside `prefix-list`. |
| Unified in-process evaluation | Fold `modify`'s attribute operations in-process into `statement` for both BGP (`policychain`) and Loc-RIB/IGP/redistribution (`policy`), keeping static per-attachment field checks and external `<plugin>:<filter>` RPC chains intact. |
| Multi-prefix BGP UPDATE grouping | When one BGP UPDATE carries multiple prefixes that hit rules with distinct folded attribute edits, group accepted prefixes by identical delta and emit one rewritten UPDATE per group while preserving the zero-allocation single-UPDATE fast path when all prefixes share one outcome. |
| Diagnostics, inspection, and repo conversion | Update `show policy list`, `show policy chain`, and `show policy test` for statements, per-rule traces, and split groups; add a doctor/validate warning when the last rule of a `default deny` statement uses `action next`; convert all repository configs, tests, ExaBGP migration, netlab templates, and docs in the same work. |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process boundary, registration over enumeration
  → Constraint: every new condition or attribute field registers via `init()` into the shared policy registries; core never enumerates feature names.
- [ ] `ai/doors/bgp-engine.md` and `ai/doors/bgp-plugins.md` - BGP reactor, `policychain`, zero-copy buffers, external filter protocol
  → Constraint: received UPDATE bytes are borrowed and encoding stays buffer-first into pooled buffers; external third-party `<plugin>:<filter>` members continue running over `filter-update` RPC in chain order.
- [ ] `ai/doors/config-yang.md` - YANG schema ownership, `Tree.ToPluginMap`, string coercion, `ze:help` + `description`
  → Constraint: every delivered leaf arrives as a JSON string; ordered `rule` and `entry` lists must be read with `configorder.Entries`; every YANG node declares both `ze:help` and a distinct `description`.
- [ ] `ai/doors/core.md` and `ai/doors/forwarding.md` - `internal/core/rib/policy` seam, no upward core imports
  → Constraint: `internal/core/rib/policy` stays a leaf package with no imports of `internal/component/policy`; nil snapshot remains the zero-cost Loc-RIB fast path.
- [ ] `ai/doors/system-plugins.md` and `ai/doors/routing-protocols.md` - `redistribute`, `connected`, `static`, `ospf`, `isis` filter attachments
  → Constraint: `redistribute` remains a separate top-level root outside BGP/IGP export chains so redistributed routes always pass through the destination protocol's full export policy.
- [ ] `docs/architecture/core-design.md` (Section 9 and `## Design decisions`) - BGP policy filter chain, egress next-hop unification, implied filters
  → Decision: BGP egress next-hop rewriting stays exclusively in the export filter chain with built-in `next-hop:self`, `next-hop:unchanged`, `next-hop:auto`, and trailing `next-hop:auto` still running after an immediate `action accept` when no earlier rule set a next hop.
  → Constraint: retiring `policy { modify }` in favor of `policy { statement { rule { set { next-hop ... } } } }` departs from the 2026-11-23 decision naming `policy { modify }` and requires Thomas's explicit approval.
- [ ] `docs/guide/bgp-policy.md`, `docs/guide/route-policy.md`, `docs/guide/redistribution.md` - operator policy contract across BGP, Loc-RIB, IGP export, and redistribution
  → Constraint: RFC 8212 EBGP default reject without explicit policy, RFC 1997 well-known community suppression, RFC 7999 BLACKHOLE agreement, RFC 9234 role checks, and RFC 9494 LLGR egress guards must never be bypassed by an operator rule's `action accept`.
- [ ] `ai/patterns/config-option.md` and `ai/rules/config.md` - YANG leaf naming, `ze:reference`, help text limits
  → Constraint: `prefix-list`, `as-path-list`, `community-match`, and `statement` references use `ze:reference` for commit validation and editor completion; no hand-coded duplicate existence tables.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc8212.md` - EBGP default reject without explicit policy
  → Constraint: an EBGP direction with no explicit operator policy (`final` unset) must still reject all routes; automatic steps (`loop-detection`, `next-hop:auto`, plugin insertions) never make a direction configured.
- [ ] `standards/rfc/short/rfc4271.md` - Section 5 egress attribute rules and Section 9 route processing
  → Constraint: `LOCAL_PREF` strip on eBGP (Section 5.1.5), relayed `MED` strip across ASes (Section 5.1.4), peer-own next-hop withhold (Section 5.1.3), and `AS_PATH` immutability toward iBGP (Section 5.1.2) run after operator policy acceptance and cannot be overridden by `action accept`.
- [ ] `standards/rfc/short/rfc1997.md` and `standards/rfc/short/rfc9494.md` - well-known communities and `LLGR_STALE` preservation
  → Constraint: `NO_EXPORT`/`NO_ADVERTISE`/`NO_EXPORT_SUBCONFED` suppression and `llgr-egress` final-judge checks still execute on every route accepted by an immediate `action accept`.

**Key insights:**
- Ze already separates `redistribute` from BGP/IGP export chains, which eliminates Junos's primary redistribution footgun (where a redistribution `then accept` short-circuits export tagging/prepending/safety).
- The underlying condition registry (`internal/component/policy/match.go`), field vocabulary (`fields.go`), and BGP overlay/folding engine (`policychain/chain.go`) are already in-process and zero-allocation; the failure is the user-facing split between `match` (drop-only, no fall-through) and `modify` (separate plugin, community-only matching on BGP) plus the lack of terminal `accept` vs `next` vs `continue`.
- Current `ze-filter-prefix.yang` keys `list entry` on `"prefix"`, preventing two length-range entries on the same base prefix (`0.0.0.0/0 { le 7 }` and `0.0.0.0/0 { ge 25 }`), and defaults `le` to 32/128 instead of exact match.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/policy/yang/ze-policy-conf.yang` - defines `policy { match }` with `action accept|reject` (no `set`, no fall-through) and `rib-import-chain`/`igp-filter` with `filters` + mandatory `final accept|reject`.
- [ ] `internal/component/policy/chain.go` - `Chain`, `ConcatChains`, `ExtractChain`, `ParseChainFinal` (`FinalAccept`/`FinalReject` only).
- [ ] `internal/component/policy/match.go` - registered condition framework (`MustRegisterMatchCondition`, `CompileMatch`, `Match.Matches`), currently tied to binary `rejectMatching` action.
- [ ] `internal/component/policy/fields.go` - field vocabulary (`MustRegisterField`, `MustRegisterFilterType`, `MustRegisterInstanceFields`, `MustRegisterAttachment`, `MustRegisterDerivedAttachment`, `MustRegisterRouteAttachment`).
- [ ] `internal/component/policy/rib.go`, `rib_compile.go`, `export_chain.go` - compiles Loc-RIB and IGP export chains; `RouteResult` carries only `Reject bool` and `Sets`.
- [ ] `internal/core/rib/policy/policy.go` - `Route`, `Action` (`ActionAccept`/`ActionReject`), `Sets`, `Snapshot` for Loc-RIB import gate.
- [ ] `internal/component/bgp/policychain/chain.go`, `match.go` - in-process BGP chain (`DecisionPass`, `DecisionReject`, `DecisionWithdraw` — no `DecisionAccept`), attribute/community/prefix overlays, single `RunSets` per UPDATE with `DropNLRI` for partial-drop rewrites.
- [ ] `internal/component/bgp/reactor/filter_library.go` - `runLibraryChain` runs one `policychain.Chain` per UPDATE, returns one `modifiedPayload` plus optional `deniedPayload`.
- [ ] `internal/component/bgp/config/library_chains.go` - compiles BGP peer/group chains into `policychain.Chain`, handles built-in `next-hop:*` steps, templated dynamic-group members, and external plugin members.
- [ ] `internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang`, `config.go`, `match.go`, `condition.go`, `filter_prefix.go`, `register.go` - `prefix-list` keyed by `prefix`, `le` defaults to 32/128, per-entry `action accept|reject` with implicit deny.
- [ ] `internal/component/bgp/plugins/filter_modify/yang/ze-filter-modify.yang`, `match.go`, `register.go` - standalone plugin `bgp-filter-modify` with community-only `match` on BGP and Loc-RIB source conditions.
- [ ] `internal/component/bgp/plugins/filter_aspath/yang/ze-filter-aspath.yang` and `internal/component/bgp/plugins/filter_community_match/yang/ze-filter-community-match.yang` - carry legacy per-entry `action accept|reject`.
- [ ] `internal/plugins/redistribute/config.go` - compiles `redistribute import` rules through `policy.CompileRouteChain`.
- [ ] `internal/exabgp/migration/migrate.go`, `contrib/netlab/ze/ze.j2` - emit explicit `filter { import { final accept; } export { final accept; } }` (and `next-hop:self`) blocks.

**Behavior to preserve:**
- Separate top-level `redistribute` root feeding routes into destination protocols before export chains execute.
- RFC 8212 default reject on unconfigured EBGP directions and `doctor-bgp-learned-export-no-policy` on unconfigured ordinary IBGP learned export.
- All post-policy RFC egress guards (RFC 4271 Section 5, RFC 1997 well-known communities, RFC 7999 BLACKHOLE agreement, RFC 9234 roles, RFC 9494 `llgr-egress`, RFC 8893 post-policy RPKI validation pass).
- Built-in `next-hop:self`, `next-hop:unchanged`, `next-hop:auto`, trailing auto-appended `next-hop:auto` on forwarded routes, and `| implied` reporting of automatic chain members.
- External third-party `<plugin>:<filter>` members over `filter-update` RPC in chain order, including `on-error` fail-closed/fail-open, raw overrides, and `teardown`.
- Static compile-time refusal of any filter reading a field not carried by its attachment or setting a field not allowed by its attachment.
- Loc-RIB hidden-path retention on denied routes so relaxing policy re-admits paths without protocol resend.
- Dynamic-group `$remote_as` / `$local_as` / `$remote_ip` templated filter references and live reload policy reconciliation.

**Behavior to change:**
- Replace `policy { match }` and standalone `policy { modify }` with `policy { statement <name> { rule <name> { when { ... } set/del/increment/decrement { ... } action accept|deny|next|continue; } default continue|accept|deny; } }` evaluated in-process across all attachments.
- Add immediate `accept`, immediate `deny`, intra-statement `next` (stepping into `default` on the last rule), and statement-exiting `continue` verdicts to both `policychain` and `rib/policy` / `policy.RouteChain`.
- Convert `prefix-list`, `as-path-list`, and `community-match` to pure-data lists without per-entry `action`; key `prefix-list` entries by name/sequence; make `prefix-list` exact match by default when neither `ge` nor `le` is set (`ge` alone = `N..familyMax`, `le` alone = `len..M`).
- Add inline `prefix` matching (with optional `ge`/`le`) inside `when`.
- Support grouping and emitting multiple rewritten BGP UPDATEs when a single received/forwarded UPDATE carries prefixes that match different rules producing different attribute deltas.
- Standardize policy verdict spelling (`deny` vs `reject` — see Choice C-1 in `### Choices for Thomas`).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Condition registry | `internal/component/policy/match.go` `MustRegisterMatchCondition`, `Conditions`, `CompileMatch`; `internal/component/bgp/policychain/match.go` `MatchConditions`; `internal/component/policy/match_route.go` `RouteConditions` | Registers pure, zero-allocation match conditions once and compiles them over either `policychain.MatchRoute` (BGP) or `ribpolicy.Route` (Loc-RIB/redistribute) | Extends: `statement` `rule { when }` compiles against the exact same `Conditions` registries, adding inline `prefix` as a registered condition alongside `prefix-list`, `as-path`, `community`, `rpki-validation-state`, etc. |
| Field vocabulary & attachment checking | `internal/component/policy/fields.go` `MustRegisterField`, `MustRegisterFilterType`, `MustRegisterInstanceFields`, `MustRegisterAttachment`, `MustRegisterDerivedAttachment`, `MustRegisterRouteAttachment`, `CheckChain` | Validates at config load/validate/commit that every filter reads only carried fields and sets only allowed fields for its attachment | Extends: registers `statement` with `MustRegisterInstanceFields` computing the union of every rule's `when` reads and `set`/`del`/`increment`/`decrement` writes; keeps exact static validation across all attachments |
| BGP in-process chain & overlays | `internal/component/bgp/policychain/chain.go` `Chain.Run`, `RunSets`, `Sets`, `overlay*` | Evaluates compiled members in order, exposes modified attributes to later members via overlays, supports `DecisionPass`/`DecisionReject`/`DecisionWithdraw` and `DropNLRI` | Extends: adds `DecisionAccept` (immediate accept) and statement-scoped `next`/`continue` execution, runs `set`/`del`/`increment`/`decrement` in-process into `Sets` (zero RPC), keeps trailing `next-hop:auto` and final judges running after `DecisionAccept`, and groups multi-prefix divergent outcomes |
| Loc-RIB / redistribute / IGP chain runner | `internal/component/policy/rib.go` `RouteResult`, `RouteEvaluator`; `internal/component/policy/rib_compile.go` `CompileRouteChain`; `internal/core/rib/policy/policy.go` `Chain`, `Snapshot` | Compiles and evaluates route chains with `Reject bool` + `Sets` (only continue-or-reject) | Extends: replaces `Reject bool` on `RouteResult` with a three-way chain verdict (`Accept`, `Deny`, `Continue`) so statements execute `accept`, `deny`, `next`, and `continue` identically on Loc-RIB, IGP export, and `redistribute` |
| Standalone `policy { match }` | `internal/component/policy/yang/ze-policy-conf.yang` `list match`; `internal/component/policy/register_match.go` | Binary pass-or-drop filter with no `set` block and no fall-through | Replaces: superseded by `policy { statement <name> { rule <name> { when { ... } action ... } } }` |
| Standalone `bgp-filter-modify` plugin | `internal/component/bgp/plugins/filter_modify/` (`ze-filter-modify.yang`, `filter_modify.go`, `match.go`, `modify.go`, `rib_evaluator.go`) | Separate plugin providing `policy { modify }` with community-only `match` on BGP and Loc-RIB source conditions, plus `doctor-bgp-modify-med-ignored` | Replaces: attribute operations (`set`/`del`/`increment`/`decrement`) fold in-process into `statement` rules with full condition matching and zero RPC overhead; `doctor-bgp-modify-med-ignored` moves to check `statement` export rules |
| Pure match lists (`prefix-list`, `as-path-list`, `community-match`) | `internal/component/bgp/plugins/filter_prefix/`, `filter_aspath/`, `filter_community_match/` | Ordered entry lists carrying legacy per-entry `action accept|reject`; `prefix-list` keys entries on `prefix` and defaults `le` to 32/128 | Extends/simplifies: removes per-entry `action` so each list is a pure membership set; re-keys `prefix-list` entries by name/sequence and fixes `ge`/`le` defaults to exact match when both omitted |
| Built-in egress next-hop steps & implied filters | `internal/component/bgp/policychain/nexthop.go` `BuiltinNextHopSelf`/`Unchanged`/`Auto`; `internal/component/bgp/config/peers.go` `appendDefaultExportFilters`; `filterapi.ImpliedFilter` | Compiles `next-hop:*` directly into `policychain.Chain` and surfaces auto-inserted members in `\| implied` | Extends: preserves built-in `next-hop:*` refs (acting as `continue` steps) and runs auto-appended trailing `next-hop:auto` as a post-policy step whenever the chain accepts without an explicit next-hop set |
| BGP reactor policy application | `internal/component/bgp/reactor/filter_library.go` `runLibraryChain`; `filter_ordered.go`; `policy_dryrun.go` `PolicyDryRun` | Applies one folded `Sets` rewrite per UPDATE plus optional `deniedPayload` extraction, and traces steps for `show policy test` | Extends: consumes grouped per-prefix outcomes when a multi-prefix UPDATE diverges across rules (fast-pathing the single-outcome case) and records per-rule trace entries in `PolicyDryRun` |
| Separate redistribution orchestrator | `internal/plugins/redistribute/config.go` `compileRuleChains`; `internal/component/config/loader_redistribute.go` | Routes prefixes between protocols outside BGP/IGP export chains | Preserves: compiles `statement` chains via `policy.CompileRouteChain` with zero architectural change to separation |
| External plugin filter RPC | `internal/component/bgp/policychain/external.go`; `pkg/plugin/rpc/types.go` `FilterUpdateBatchInput`/`Output` | Calls third-party plugins over `filter-update` RPC in chain order | Preserves: external `<plugin>:<filter>` members remain valid chain members (pass maps to `continue`, reject maps to `deny`) with no breaking change to `pkg/plugin/rpc` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/policychain`, `internal/component/bgp/reactor` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Route policy is data-plane agnostic and changes no kernel-vs-VPP commit refusal. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/policychain`, `internal/component/bgp/reactor` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Data-plane mismatch verdicts are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/policychain`, `internal/component/bgp/reactor` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | VPP firewall verification is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/policychain`, `internal/component/bgp/reactor` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Data-plane selector names are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/policychain`, `internal/component/bgp/reactor` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | Next-hop rewriting stays exclusively in the export filter chain; no session-level next-hop knob is added, and trailing `next-hop:auto` runs after an immediate `action accept` when no rule set a next hop. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/policychain`, `internal/component/bgp/plugins/filter_modify` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self \| unchanged \| auto \| <ip>; } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `modify` block. Selected by Thomas on 2026-11-23 ("Option A: Extend policy modify (self\|unchanged\|auto\|<ip>) AND provide built-in next-hop:self / next-hop:unchanged / next-hop:auto chain refs")." | departs | Replaces the `policy { modify <name> { set { next-hop ... } } }` authoring form with `policy { statement <name> { rule <name> { when { ... } set { next-hop ... } action ... } } }` while preserving the two-form principle (built-in `next-hop:self`/`unchanged`/`auto` refs plus conditional `set { next-hop ... }` inside statements) and the single underlying `policychain.Sets` intent. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/policychain` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Built-in `next-hop:*` steps remain compiled in-process engine steps in `policychain.Chain` with zero RPC; `inactive:next-hop:auto` stays refused. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `internal/component/bgp/reactor` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset" | agrees | Last-write-wins folding and raw-override provenance are preserved; trailing `next-hop:auto` runs as a post-policy step whenever the chain accepts (including via immediate `action accept`) and next-hop is still unset. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `internal/component/bgp/plugins/filter_modify` | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { modify }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 ("Option A: Support IPv4 + IPv6/MP_REACH for explicit next-hop on both export and import; refuse self/unchanged/auto on import at config load")." | departs | Moves explicit `set { next-hop ... }` from retired `policy { modify }` into `policy { statement { rule { set { next-hop ... } } } }` while preserving identical IPv4 + IPv6/MP_REACH support and import-chain refusal of `self`/`unchanged`/`auto`. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/policychain`, `internal/component/bgp/reactor` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Forwarded vs locally originated distinction is preserved identically after statement acceptance. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/config` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | Implied-filter publication and `\| implied` display remain unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Non-essential service startup behavior is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | Start-time data-plane mismatch handling is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Policy statement validation failures remain fail-closed at startup, commit, and reload; no broken policy is bypassed. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Mandatory-plugin boot behavior is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`" | agrees | Preserves lock-free atomic peer-list publication; in-process statement reload compiles cleanly through the config transaction without introducing reactor lock cycles. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | Peer-level configuration failure reporting is unchanged. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Policy statement edits continue to apply live in place without bouncing BGP sessions, reconciling export/import state via existing policy reload hooks. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/reactor` | "Record the exact count, latest reason and time for each peer and route refusal class. Update these together when a route is refused. Accepted routes incur no work for this record." | agrees | Refusal accounting records denied routes atomically with zero overhead on accepted routes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of the yang we pre-compiled" | agrees | Precompiled YANG hash validation is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Only `.yang` source modules are edited; compiled YANG cache regenerates automatically. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | Editor key bindings are untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/policychain` | "Every engine operation names the message it carries or `none` with a reason" | agrees | No new engine RPC is added; existing `filter-update` protocol for external third-party plugins stays unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/policychain` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Lossless event delivery is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/policychain` | "At boot, a plugin that only an optional dependency edge loads" | agrees | Optional plugin boot handling is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/plugins/cmd/policy` | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line" | agrees | `\| implied` formatting is unchanged. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Bus participant naming and registration are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config` | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | Bus `send > to` semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config` | "A `receive > from` list limits who may address a participant" | agrees | Bus `receive > from` semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config` | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Bus allow-lists are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | Bus filter compilation is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config` | "The bus does not arbitrate between participants" | agrees | Bus arbitration rules are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config` | "One display shows every registered default beside what the operator wrote" | agrees | Bus display commands are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/config` | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI TLS rules are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/policy` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Existing `show policy list`, `show policy chain`, and `show policy test` command paths and pipe behavior remain intact. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/policy` | "A pipe operation works on the answer of the command before it" | agrees | Pipe execution and override semantics are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/policy` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | GR restart-marker reservation is untouched. |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | FlowSpec next-hop opt-in is untouched. |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write that carries the stored sent receipt and no replay marker" | agrees | Export policy denial on replay withdraws held routes and advances receipts on re-advertisement as before; statement policy uses the same export outcome contract. |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/reactor`, `internal/component/bgp/config` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | Implied `connected` loading for BGP next-hop resolution is untouched; explicit `connected {}` + `redistribute` continues to feed connected prefixes into BGP export. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/exabgp/migration` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | ExaBGP neighbor inspection format is untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/exabgp/migration` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | ExaBGP wrapper architecture is untouched; migration emits updated explicit peer policy syntax. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/exabgp/migration` | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | ExaBGP wire framing is untouched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/bgp/config` | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Offline external plugin declaration validation continues to validate external `<plugin>:<filter>` members alongside in-process `statement` chains. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | Route-flap dampening remains excluded; no dampening action is added to policy statements. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Interface and neighbor change re-advertisement runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | Re-advertisement coalescing is untouched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | Family-level re-advertisement is untouched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | Link-scope publication is untouched. |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/config`, `internal/component/bgp/reactor` | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | GR/LLGR configuration is untouched; `llgr-egress` final-judge preservation still runs after an operator rule's immediate `action accept`. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | New `bgp-policy-statement-multi-range-frr` interop scenario runs under the BGP suite's scoped kernel capabilities. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | Historical 4.2 api-flow interop verdict rules are untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "Repair the scoped VPN helper startup race in spec #4" | agrees | Scoped VPN helper behavior is untouched. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/bgp/config` | "Configuration restore uses the active saved filter records in an existing backup. If a required record is missing or invalid, refuse the restore before publication." | agrees | Configuration restore filter-record validation continues to validate `statement` and pure-data list inputs. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/bgp/config` | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Live restore staging of filter inputs is preserved. |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/bgp/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | Host-local GR marker storage is untouched. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Operator configures pure-data match lists (`prefix-list`, `as-path-list`, `community-match`, `as-path-length`, `reject-asn`) and ordered `statement <name>` blocks under the top-level `policy { }` root, and attaches statement names (alongside built-in `next-hop:*` steps or external `<plugin>:<filter>` members) to `filter { import/export { filters [ ... ]; final ...; } }` on BGP (global, group, peer), Loc-RIB (`connected`, `static`, `ospf`, `isis`, `rib`), IGP export (`ospf`, `isis`), or `redistribute { destination <d> { import <s> { ... } } }`.
- Data arrives at validation (`ze config validate`, commit verify, daemon start) as a parsed YANG `config.Tree`, lowered to plugin maps via `Tree.ToPluginMap` with `configorder.Entries` preserving user-ordered `rule` and `entry` lists.

### Transformation Path
1. **Schema & reference validation (`internal/component/config/yang`, `internal/component/policy`):** YANG validates `statement` structure, `rule` actions (`accept`, `deny`, `next`, `continue`), `default` (`continue`, `accept`, `deny`), inline `prefix` and `prefix-list` `ge`/`le` bounds, and `ze:reference` targets (`prefix-list`, `as-path-list`, `community-match`, `statement`).
2. **Field vocabulary check (`internal/component/policy/fields.go`):** For each attached statement, `InstanceFields` computes the union of all `when` condition reads and all `set`/`del`/`increment`/`decrement` writes across every rule and verifies every read field is carried by the attachment and every set field is settable there (refusing e.g. `as-path` or `local-preference` on OSPF, `distance` on BGP, or `next-hop self` on BGP import).
3. **Compilation:**
   - **Loc-RIB / IGP export / `redistribute` (`internal/component/policy/rib_compile.go` -> `internal/core/rib/policy`):** Compiles each statement's ordered rules into zero-allocation `RouteEvaluator` closures returning a three-way chain verdict (`Accept`, `Deny`, `Continue`) plus `ribpolicy.Sets`.
   - **BGP (`internal/component/bgp/config/library_chains.go` -> `internal/component/bgp/policychain`):** Compiles statements in chain order (`bgp` -> `group` -> `peer`), together with built-in `next-hop:*` steps and any external `<plugin>:<filter>` members, into one `policychain.Chain`.
4. **Runtime evaluation (Loc-RIB / IGP / `redistribute`):** Evaluates one `ribpolicy.Route` through the compiled chain:
   - Inside a statement, walks `rule`s in order. If `when` misses, moves to the next rule. If `when` matches, folds edits into `Sets` and applies `action`: `accept` returns immediate chain accept; `deny` returns immediate chain deny; `next` moves to the next rule (falling into `default` after the last rule); `continue` exits the statement (skipping remaining rules and `default`) to the next statement in `filters [ ... ]`.
   - If the chain finishes via `continue`, the chain's `final` decides.
5. **Runtime evaluation (BGP `policychain` -> `reactor`):**
   - **Fast path (no prefix-sensitive rule with differing sets, or single-prefix UPDATE):** Evaluates the chain once with zero per-route allocation. `DecisionAccept` stops member evaluation immediately, marks accepted, and proceeds directly to post-policy egress steps (trailing `next-hop:auto` if unset, RFC 8893 post-policy RPKI check, `llgr-egress` final judge, RFC 4271/1997/7999 egress rules).
   - **Multi-prefix divergent path (BGP UPDATE carrying multiple prefixes where a prefix-reading statement assigns different `Sets` or mixed accept/deny):** Evaluates each NLRI entry in the UPDATE through the prefix-sensitive statement chain, partitions accepted prefixes by identical folded `Sets` (and collects denied prefixes for `deniedPayload` on import), and hands the grouped slices to `reactor/filter_library.go` to materialize one rewritten UPDATE per distinct attribute group using existing `buildModifiedPayload` / `DropNLRI` machinery.
6. **Dry-run & inspection (`internal/component/bgp/plugins/cmd/policy`, `reactor/policy_dryrun.go`):** `show policy test` executes the same compiled chain with tracing enabled, emitting per-statement and per-rule trace entries (rule name, matched flag, action, delta) and per-group resulting routes on multi-prefix splits.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config tree ↔ `policy` / `bgp/config` / `redistribute` | `Tree.ToPluginMap` + `configorder.Entries` (string-coerced JSON values, preserving user rule/entry order) | No |
| `internal/component/policy` ↔ `internal/core/rib/policy` | Immutable compiled `ribpolicy.Snapshot` published atomically via `locrib.PublishPolicy` (no upward core import) | No |
| `internal/component/bgp/policychain` ↔ `internal/component/bgp/reactor` | In-process `Chain.Run` / `RunGrouped` over pooled `libraryRun` scratch (zero heap allocation on common path) | No |
| `internal/component/bgp/policychain` ↔ external third-party filter plugins | Existing `filter-update` RPC (`pkg/plugin/rpc/types.go`, unchanged wire contract) | No |
| CLI / SSH / API / MCP ↔ `bgp/plugins/cmd/policy` | Existing `show policy list`, `show policy chain`, `show policy test` YANG command handlers | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `cmd/`, `pkg/`, `contrib/`, `examples/`, and `test/` with `rg` for `final accept|final reject`, `modify:`, `prefix-list `, `match `, `filter-update`, and `FilterUpdateOutput`. Positive controls confirmed: `internal/component/policy/yang/ze-policy-conf.yang` (config schema), `internal/component/bgp/config/library_chains.go` (BGP chain compiler), `internal/plugins/redistribute/config.go` (redistribute chain compiler), `internal/exabgp/migration/migrate.go:1143` (ExaBGP migration writer), `contrib/netlab/ze/ze.j2:240` (netlab Jinja config generator), `pkg/plugin/rpc/types.go` (`FilterUpdateBatchInput`/`Output` external plugin RPC), and `internal/component/bgp/plugins/cmd/policy/` (`show policy` JSON output). No BGP network wire format (RFC 4271/4760) and no external plugin RPC wire (`filter-update`) changes; the changed wires are the Ze configuration grammar under `policy { }` (plus `final` if Choice C-1 renames `reject` -> `deny`) and the `show policy test` / `show policy chain` JSON trace shapes.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Ze config grammar (`policy { }` + `filter { import/export }`) | reader | `internal/component/policy/` (`chain.go`, `match.go`, `rib_compile.go`, `export_chain.go`), `internal/component/bgp/config/` (`peers.go`, `library_chains.go`), `internal/plugins/redistribute/config.go`, `internal/component/bgp/plugins/filter_{prefix,aspath,community_match}/` | All parse `policy { }` and `filter { import/export }` via YANG schema and `Tree.ToPluginMap` | Change: parse `statement`, pure-data match lists, and inline `prefix`; retire `match` and `modify` (per Choice C-3) with retired-keyword hints naming `statement` |
| Ze config grammar (`policy { }` + `filter { import/export }`) | writer | `internal/exabgp/migration/migrate.go` (`addDefaultEBGPPolicies`), `contrib/netlab/ze/ze.j2` (Jinja template + `contrib/netlab/golden/*.conf`), `examples/quickstart/*.conf`, `test/**/*.ci`, `test/interop/scenarios/**/ze.conf`, `internal/le/` lab config builders | Found via `rg` across 76 `modify:`, 165 `prefix-list`, 39 `match`, and ~1,150 `final accept\|final reject` files | Change: convert every in-repo config, template, and migration writer in the same work (keeping `final reject` if Choice C-1 keeps `reject`, or converting all `final reject` -> `final deny` if Choice C-1 chooses `deny`) |
| External plugin RPC (`filter-update`) | writer / reader | `internal/component/bgp/policychain/external.go` (writer/reader), `pkg/plugin/rpc/types.go` (`FilterUpdateBatchInput`/`Output`), third-party external filter plugins | External plugins answer `accept`/`reject`/`modify`/`withdraw`/`teardown` over `filter-update` | Preserve unchanged: external plugin `accept` maps to chain `continue`, `reject` maps to immediate `deny`, preserving full compatibility for third-party plugins |
| `show policy test` / `show policy chain` / `show policy list` JSON | writer / reader | `internal/component/bgp/plugins/cmd/policy/` (`handler.go`), `internal/component/bgp/reactor/policy_dryrun.go`, `test/ui/` and `test/plugin/` `.ci` tests | Emits structured trace steps (`member`, `action`, `delta`, `error`) and policy lists | Change (additive/updated): extend trace steps with per-rule entries (`statement`, `rule`, `matched`, `action`: `accept\|deny\|next\|continue`, `delta`) and split-group results; update `.ci` expectations in same work |

### Integration Points
- `internal/component/policy/` — `statement` YANG schema, `statement` compiler, `InstanceFields`, `RouteResult` three-way verdict, `policy-statement` reference source, doctor check for unreachable `action next` before `default deny`.
- `internal/core/rib/policy/` — `Chain` runner honoring immediate `Accept`, immediate `Deny`, and `Continue` across statements while preserving hidden-path storage on deny.
- `internal/component/bgp/policychain/` — in-process `statement` evaluator, `DecisionAccept`, in-process attribute `set`/`del`/`increment`/`decrement` execution, post-policy execution of trailing `next-hop:auto`, and per-prefix divergent outcome grouping.
- `internal/component/bgp/reactor/` — `filter_library.go` multi-group UPDATE emission on divergent prefix matches, `policy_dryrun.go` per-rule tracing, live reload reconciliation on statement edits.
- `internal/component/bgp/config/` — `library_chains.go`, `peers.go`, `templated_chain.go`, `doctor_checks.go` (carrying `doctor-bgp-modify-med-ignored` onto statement export rules).
- `internal/component/bgp/plugins/filter_{prefix,aspath,community_match}/` — pure-data YANG schemas (removing per-entry `action`, re-keying `prefix-list` entries by name, exact-match-by-default `ge`/`le`), plus inline `prefix` condition registration.
- `internal/component/bgp/plugins/filter_modify/` — retired standalone plugin (removed from generated composition root `./le repo update` if Choice C-3 selects retirement).
- `internal/component/bgp/plugins/cmd/policy/` — `show policy list`, `show policy chain`, `show policy test` rendering statements, rules, and split prefix groups.
- `internal/plugins/redistribute/` — compiles and executes `statement` chains via `policy.CompileRouteChain`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config -> YANG validation -> `policy.CheckChain` -> compiled `policychain.Chain` / `ribpolicy.Snapshot` -> reactor/Loc-RIB/redistribute; post-policy RFC egress guards and `next-hop:auto` still run after immediate `accept` |
| No unintended coupling (components stay isolated) | Yes | `internal/core/rib/policy` imports no component; BGP-specific conditions and attribute operations register from BGP packages into `policy` / `policychain` registries via `init()`, keeping non-`ze_bgp` builds compiling cleanly |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `policy.Conditions`, `policy.Field` vocabulary, `policychain.Sets`/overlays, `reactor` `buildModifiedPayload`/`DropNLRI`, and `redistribute` separation; retires the duplicate `match` + `modify` split |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Single-outcome UPDATEs stay zero-allocation on pooled `libraryRun` scratch; prefix splitting allocates only when a single UPDATE actually splits across rules with distinct attribute sets |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Inline `prefix` condition and BGP attribute set handlers register through existing `policy.MustRegisterMatchCondition` / `policychain` registries from `init()` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/component/policy/`, `internal/component/bgp/config/`, `internal/component/config/retired.go`: filter types derive from `ze:filter` YANG marks and `policy.Registry`; completion derives from `ze:reference "policy-filter"`; retired `match`/`modify` entries register through `config.MustRegisterRetiredLeaf` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Existing `policychain` overlays expose modified communities, `local-preference`, `med`, `next-hop`, `as-path`, and `aigp` to subsequent rules and statements without extra wire rebuilds | `internal/component/bgp/policychain/chain.go` lines 563-590 (`overlayNumeric`, `overlayCommunity`, `overlayAttributes`, `overlayPrefix`) | A rule matching a community set by an earlier `action next` rule would miss it; fix overlay folding before exposing `action next` | Unit test setting community in rule 1 (`action next`) and matching it in rule 2 (`TestStatementOverlayVisibilityAcrossNextAndContinue`) | confirmed |
| A-2 | Removing `policy { modify }` and `policy { match }` and converting all in-repo configs is permitted before the first release | `ai/META-DECISIONS.md` ("Ze is pre-release": no backward compatibility owed; repo configs always use latest YANG format) | If Thomas prefers keeping `match`/`modify` during transition, Choice C-3 switches to coexistence | Thomas's decision on C-3 | confirmed |
| A-3 | Trailing auto-appended `next-hop:auto`, `llgr-egress`, RFC 8893 post-policy RPKI validation, and RFC 4271/1997/7999 egress rules can run cleanly after an operator rule returns `DecisionAccept` | `internal/component/bgp/reactor/filter_library.go` (`skipRPKIValidation`, `judgeRPKIValidation`, `judgeFinal`) and `policychain/chain.go` (`AutoDefault`) | An immediate `accept` could skip eBGP next-hop rewrite or `LLGR_STALE` enforcement; must be gated by explicit tests | Unit + interop tests verifying eBGP next-hop rewrite, `NO_EXPORT` suppression, and `LLGR_STALE` under immediate `action accept` (`TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards`) | confirmed |
| A-4 | All existing `bgp-filter-prefix`, `bgp-filter-aspath`, and `bgp-filter-community-match` tests in the repo can be migrated cleanly to pure-data lists + `statement` without losing any RFC requirement proof | `docs/features/rfc-status.md` and `rg` census (76 `modify:`, 165 `prefix-list`, 39 `match` files) | Any RFC-tagged test whose claim changes needs independent `ze-test-judge` approval and fresh `./le rfc record` | 85 test units judged and approved by independent `ze-test-judge` + all 15 affected `standards/rfc/discrimination/**/*.json` files freshly recorded and verified | confirmed |
| A-5 | `ze-policy-conf.yang` can carry `statement` in `internal/component/policy` (always-on) while BGP-only `when` conditions and `set` leaves augment it from `ze_bgp`-gated packages | `ai/doors/system.md` (compile-out boundary) and existing `augment "/policy:policy/policy:match"` pattern in `ze-filter-prefix.yang` and `ze-filter-aspath.yang` | Non-`ze_bgp` build would fail to compile if BGP leaves lived in `ze-policy-conf.yang` | `go build` without `-tags ze_bgp` + `./le arch tier check` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An immediate `action accept` in an operator export rule accidentally bypasses trailing `next-hop:auto`, `llgr-egress`, RFC 1997 `NO_EXPORT`, RFC 7999 BLACKHOLE, or RFC 8893 RPKI egress validation | eBGP peer receives unchanged third-party next hop, `NO_EXPORT` leaks, or `LLGR_STALE` disappears | Separate operator statement evaluation from post-policy egress steps (`next-hop:auto`, `JudgeFinal`, `JudgeRPKIValidation`, RFC 4271/1997/7999 checks); test each explicitly under immediate `action accept` |
| R-2 | Multi-prefix BGP UPDATE splitting on divergent rule matches mishandles mixed IPv4 legacy NLRI + `MP_REACH_NLRI` + `ATOMIC_AGGREGATE` + withdrawals | Dropped IPv6 prefix, lost withdrawal, or broken `ATOMIC_AGGREGATE` invariants (historical trap in `ai/doors/bgp-engine.md`) | Reuse existing `DropNLRI` / `filter_atomic_aggregate.go` / `filter_atomic_subset.go` paths per prefix group; keep pure withdrawals separate from announcements; test IPv4, IPv6, mixed, and `ATOMIC_AGGREGATE` packed UPDATEs |
| R-3 | Converting `prefix-list` default from `le=32/128` to exact match silently narrows migrated configs that relied on omitting `le` to match sub-prefixes | Existing tests or interop scenarios drop more-specific routes after migration | Audit every `prefix-list` entry during conversion and add explicit `le 32` / `le 128` wherever the original config intended subnet matching; run scoped functional and interop tests |
| R-4 | Renaming `reject` -> `deny` across ~1,150 files (Choice C-1) creates merge friction with concurrent sessions in the shared `main` checkout | Dirty files or rebase conflicts across unrelated test suites | Present Choice C-1 clearly to Thomas with the 1,150-file count; if `deny` is chosen, execute the mechanical rename with a codemod in a dedicated final increment |
| R-5 | Operator writes `action next` on the last rule of a `default deny` statement and is surprised when matching routes fall into `default deny` | Route matches rule, applies `set`, then disappears | Emit a `ze config validate` / `ze doctor` warning under a registered doctor code naming the statement, rule, and fix (`action continue` or `action accept`) |
| R-6 | Removing `bgp-filter-modify` plugin breaks hardcoded plugin lists in tests or generated composition root | `./le plugin imports check` or `all_test.go` fails (`ai/doors/bgp-plugins.md` Traps) | Run `./le repo update`, update plugin inventory tests, and register a retired-keyword hint for `policy modify` and `policy match` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | BGP import/export filtering, Loc-RIB admission, IGP export filtering, and `redistribute` filtering could misclassify, drop, or mis-modify routes, or refuse valid configs at startup/commit. |
| How is it reverted? | Single-feature git revert (no persistent state format change on disk; config schema is pre-release). |
| Who else touches this path? | `plan/release/validation/spec-policy-existing-actions-proof.md` (evidence for existing policy actions and `show policy test`) and `plan/post-release/features/spec-pol-0-umbrella.md` (post-release named sets / RS defaults / live trace buffer); coordinate ownership once this spec lands. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| BGP peer config with `policy { statement }` (per-range `local-preference` + `action accept` + `final deny`) | → | `bgpconfig.compileLibraryChains` -> `policychain.Chain.Run` -> `reactor.runIngressPolicyChainMeta` | `test/plugin/policy-statement-per-range-localpref.ci` |
| Multi-prefix BGP UPDATE hitting two different rules with distinct `local-preference` / communities | → | `policychain.Chain.RunGrouped` -> `reactor.runLibraryChain` (split emission) | `TestReactorMultiPrefixUpdateSplitsByRuleOutcome` |
| Chained statements across `bgp` -> `group` -> `peer` using `deny`, `next`, `continue`, and `accept` | → | `policy.ConcatChains` -> `policychain.Chain.Run` | `test/plugin/policy-statement-composition-chain.ci` |
| BGP export statement with immediate `action accept` on eBGP peer without explicit next-hop set | → | `policychain.Chain.Run` (`DecisionAccept`) -> post-policy trailing `next-hop:auto` + RFC 1997/4271/9494 guards | `TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards` |
| Pure-data `prefix-list` with multiple length ranges on `0.0.0.0/0` (`le 7` and `ge 25`) and exact-match default | → | `filter_prefix` condition compiler -> `statement` `when` evaluator | `TestPrefixListExactDefaultAndMultiRangeOnSameBase` |
| Inline `when { prefix 0.0.0.0/0 { le 7; } }` without a `prefix-list` wrapper | → | `filter_prefix` inline prefix condition -> `policychain` / `policy.RouteConditions` | `TestStatementInlinePrefixConditionBGPAndLocRIB` |
| Loc-RIB (`rib`/`ospf`/`isis`/`static`/`connected`) and `redistribute` config naming a `statement` | → | `policy.CompileRouteChain` -> `ribpolicy.Snapshot.Evaluate` / `redistribute.Evaluator` | `test/plugin/policy-statement-locrib-and-redistribute.ci` |
| `show policy test` on a peer carrying a multi-rule `statement` | → | `cmd/policy` -> `reactor.PolicyDryRun` -> per-rule trace | `test/ui/policy-statement-show-test.ci` |
| Statement whose last rule uses `action next` with `default deny` | → | `policy` config verifier & `ze doctor` check (`doctor-policy-next-into-default-deny`) | `TestDoctorWarnsLastRuleNextIntoDefaultDeny` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | BGP peer import chain attaches a `statement` with rule 1 matching `0.0.0.0/0` (`set { local-preference 200; } action accept;`), rule 2 matching `198.51.100.0/22 { le 24; }` (`set { local-preference 150; community-add [ 65001:100 ]; } action accept;`), and `default deny;` | `0.0.0.0/0` is installed in the RIB with `LOCAL_PREF 200`; `198.51.100.0/24` is installed with `LOCAL_PREF 150` and community `65001:100`; `203.0.113.0/24` is rejected and not installed | Only prefixes matching rule 1 or rule 2 survive because `default deny` drops all unmatched prefixes |
| AC-2 | Peer receives one packed BGP UPDATE carrying both `0.0.0.0/0` and `198.51.100.0/24` (and `203.0.113.0/24`) under the AC-1 statement | `0.0.0.0/0` reaches the RIB with `LOCAL_PREF 200`, `198.51.100.0/24` reaches the RIB with `LOCAL_PREF 150` and `65001:100`, and `203.0.113.0/24` is withdrawn/excluded via `deniedPayload` | Only the two matching prefixes survive, each in its own attribute group, because BGP wire format requires identical attributes per UPDATE |
| AC-3 | Chain composes global `SAFETY-IN` (`rule bogons { ... action deny; }`, implicit `default continue`), group `TAG-UPSTREAM` (`rule mark { set { community-add [ 65001:1 ]; } action next; }`, implicit `default continue`), and peer `filters [ ALLOW-DEFAULT ALLOW-REGIONAL ]; final deny;` | Bogons are dropped immediately at `SAFETY-IN`; `0.0.0.0/0` gets `65001:1` + `LOCAL_PREF 200` and is immediately accepted by `ALLOW-DEFAULT`; `198.51.100.0/24` misses `ALLOW-DEFAULT`, gets `65001:1` + `LOCAL_PREF 150` and is accepted by `ALLOW-REGIONAL`; unrelated prefixes hit `final deny` | Routes surviving `SAFETY-IN` and matching either `ALLOW-DEFAULT` or `ALLOW-REGIONAL` survive with `TAG-UPSTREAM`'s community preserved; all bogons and unmatched routes are denied |
| AC-4 | Inside one statement with `rule r1 { set { community-add [ 65001:1 ]; } action next; }`, `rule r2 { when { prefix 0.0.0.0/0; } set { local-preference 200; } action continue; }`, `rule r3 { set { local-preference 100; } action continue; }`, followed by a second statement `TAG-2` in `filters [ S1 TAG-2 ]; final accept;` | `0.0.0.0/0` receives `65001:1` from `r1`, receives `LOCAL_PREF 200` from `r2`, skips `r3` (so LP stays 200), enters `TAG-2`, and is accepted; `198.51.100.0/24` receives `65001:1`, misses `r2`, receives `LOCAL_PREF 100` from `r3`, enters `TAG-2`, and is accepted | Both routes survive with distinct `LOCAL_PREF` values and both statements' communities because `next` stays in `S1` while `continue` exits `S1` to `TAG-2` |
| AC-5 | Last rule of a statement has `action next` under (a) omitted `default` (`continue`), (b) `default accept`, and (c) `default deny` | (a) Matching route falls into `default continue` and reaches the next statement identically to `action continue`; (b) matching route applies `set` and falls into `default accept` (immediate accept), whereas `action continue` skips `default accept` to the next statement; (c) matching route falls into `default deny` and `ze config validate` / `ze doctor` emits a warning under `doctor-policy-next-into-default-deny` naming the statement, rule, and fix | Under (a) and (b) matching routes survive as expected; under (c) no route matching that rule survives, which is why the doctor warning flags it |
| AC-6 | Pure-data `prefix-list` holds `entry too-big { prefix 0.0.0.0/0; le 7; }` and `entry too-small { prefix 0.0.0.0/0; ge 25; }`, and another holds `entry def { prefix 0.0.0.0/0; }` | Both `0.0.0.0/0` entries coexist in one `prefix-list` with no key collision; `/0../7` and `/25../32` match `BAD-LENGTH-V4` while `/8../24` do not; `entry def { prefix 0.0.0.0/0; }` matches only `/0` and does not match `10.0.0.0/8` | Only prefixes within the exact/range bounds match; `/8../24` survive a deny rule referencing `BAD-LENGTH-V4` |
| AC-7 | Statement rule uses inline `when { prefix 0.0.0.0/0 { le 7; } }` and `when { prefix 192.168.10.0/24; }` on both BGP and Loc-RIB/redistribute attachments | Inline `prefix` evaluates identically to an equivalent single-entry `prefix-list` on BGP, Loc-RIB, IGP export, and `redistribute`, with no `prefix-list` wrapper required | Only prefixes matching the inline CIDR and `ge`/`le` bounds match the rule |
| AC-8 | eBGP export statement matches `192.168.10.0/24` with `action accept` (no `set { next-hop ... }`) on a route carrying `NO_EXPORT` or `LLGR_STALE` or normal forwarded attributes | Normal forwarded `192.168.10.0/24` is advertised with Ze's session IP as `NEXT_HOP` (trailing `next-hop:auto` still runs); a received `NO_EXPORT` route is still suppressed on eBGP (RFC 1997); `LLGR_STALE` is still preserved when bound (RFC 9494); `LOCAL_PREF` is still stripped on eBGP (RFC 4271 §5.1.5) | Only RFC-permitted advertisements survive to the eBGP peer; immediate `action accept` never bypasses post-policy RFC egress rules or `next-hop:auto` |
| AC-9 | Connected subnet `192.168.10.0/24` enters BGP via `redistribute { destination bgp { import connected; } }` and leaves through a peer export chain `[ TAG-ORIGIN LAN-OUT ]` | The connected route is tagged by `TAG-ORIGIN` (`action continue`) and accepted by `LAN-OUT` (`action accept`), proving redistributed routes always traverse the full destination export chain | Only connected prefixes permitted by `redistribute` and the BGP export chain are advertised to the peer |
| AC-10 | Static field checking attaches a statement containing `when { as-path ... }` or `set { local-preference 200; }` to an OSPF/Loc-RIB chain, or `set { distance 90; }` to a BGP chain, or `set { next-hop self; }` to a BGP import chain | `ze config validate`, commit, and daemon start refuse the config with an `opererr` message naming the statement, rule, offending field, attachment, and fix | No mis-attached statement is permitted; valid attachments for those fields remain accepted |
| AC-11 | `show policy test` runs against a peer carrying a multi-rule statement (including a multi-prefix UPDATE that splits across two rules) | Output lists each evaluated statement and rule (`statement`, `rule`, `matched`, `action`, `delta`) and shows each resulting prefix group with its effective attributes and verdict | All trace fields and resulting prefix groups are reported; dry-run never mutates live RIB or session state |
| AC-12 | An existing external third-party plugin filter `<plugin>:<filter>` sits in `filters [ SAFETY-IN acme:check ALLOW-DEFAULT ]; final deny;` | `SAFETY-IN` runs in-process, `acme:check` runs via `filter-update` RPC (pass continues, reject denies immediately), and `ALLOW-DEFAULT` runs in-process with any sets `acme:check` returned visible in the overlay | Third-party plugin filters remain fully supported alongside statements |
| AC-13 | A build without `-tags ze_bgp` compiles and validates a non-BGP config using `policy { statement }` on `static`/`connected`/`rib` | Build succeeds with zero BGP imports in `internal/component/policy`, and Loc-RIB statements using non-BGP conditions (`prefix`, `family`, `protocol`, `tag`, `metric`) and sets (`distance`, `tag`) work normally | Non-BGP builds retain full Loc-RIB and redistribution statement support while BGP-only conditions/sets compile out cleanly |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures a dual-ISP border router with per-range `local-preference` (`0.0.0.0/0` -> 200, regional `/22..24` -> 150, else deny) and connected LAN export (`192.168.10.0/24`) | YANG -> `policy` -> `bgp/config` -> `policychain` -> `reactor` -> `bgp-rib` -> `sysrib` -> FIB | `test/plugin/policy-statement-per-range-localpref.ci` |
| 2 | Stacks global `SAFETY-IN` (`/0..7`, `/25..32`, bogons, RPKI invalid), group `TAG-UPSTREAM`, and multiple peer allow statements with `final deny` | `ConcatChains` -> `policychain.Chain` -> `reactor` | `test/plugin/policy-statement-composition-chain.ci` |
| 3 | Runs `show policy test` to debug which rule matched or denied a multi-prefix UPDATE | CLI/SSH -> `cmd/policy` -> `reactor.PolicyDryRun` -> `policychain.Chain.Trace` | `test/ui/policy-statement-show-test.ci` |
| 4 | Uses a `statement` on `redistribute` and `rib filter import` to assign different administrative distances and tags to different prefix ranges | YANG -> `policy.CompileRouteChain` -> `ribpolicy.Snapshot` / `redistribute.Evaluator` -> `locrib` | `test/plugin/policy-statement-locrib-and-redistribute.ci` |
| 5 | Migrates an ExaBGP config (`ze exabgp migrate`) or builds a netlab topology | `internal/exabgp/migration` / `contrib/netlab/ze/ze.j2` -> `ze config validate` | `test/exabgp/` + `contrib/netlab` golden tests |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestStatementRuleActionsAcceptDenyNextContinue` | All four actions (`accept`, `deny`, `next`, `continue`), unmatched fall-through, and omitted `default` (`continue`) on both BGP and Loc-RIB chains | PASS (`internal/component/policy/statement_wiring_test.go`) |
| `TestStatementLastRuleNextVsContinueAcrossDefaults` | `next` walks into `default` (`continue`/`accept`/`deny`) while `continue` jumps past `default` to the next statement | PASS (`internal/component/policy/statement_test.go`) |
| `TestStatementOverlayVisibilityAcrossNextAndContinue` | Attribute/community written by rule 1 (`action next`) is visible to rule 2's `when` and to a subsequent statement after `action continue` | PASS (`internal/component/bgp/policychain/statement_test.go`) |
| `TestPrefixListExactDefaultAndMultiRangeOnSameBase` | Named entries allow two `0.0.0.0/0` ranges (`le 7` and `ge 25`); exact match when neither `ge` nor `le` is set; `ge` alone -> `N..familyMax`; `le` alone -> `len..M` | PASS (`internal/component/bgp/plugins/filter_prefix/pure_data_wiring_test.go`) |
| `TestStatementInlinePrefixConditionBGPAndLocRIB` | Inline `when { prefix ... }` matches identically on BGP UPDATEs (IPv4 & IPv6) and `ribpolicy.Route` | PASS (`internal/component/bgp/policychain/statement_wiring_test.go`) |
| `TestStatementAttachmentFieldValidation` | Refuses BGP-only fields on OSPF/Loc-RIB, Loc-RIB-only fields on BGP, and egress-only `next-hop` modes on BGP import | PASS (`internal/component/policy/statement_test.go`) |
| `TestReactorMultiPrefixUpdateSplitsByRuleOutcome` | Packed IPv4, IPv6, and mixed UPDATEs hitting rules with distinct `local-preference`/communities emit separate rewritten UPDATEs plus `deniedPayload` on import, preserving `ATOMIC_AGGREGATE` and withdrawals | PASS (`internal/component/bgp/reactor/statement_split_test.go`) |
| `TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards` | Immediate `action accept` on export still runs trailing `next-hop:auto`, `NO_EXPORT` suppression, `LLGR_STALE` preservation, and `LOCAL_PREF` eBGP strip | PASS (`internal/component/bgp/reactor/statement_export_guards_test.go`) |
| `TestStatementZeroAllocSingleOutcomeFastPath` | Allocation benchmark/test proving single-outcome BGP chain evaluation allocates 0 bytes/op | PASS (0 allocs/op, `internal/component/bgp/policychain/statement_test.go`) |
| `TestDoctorWarnsLastRuleNextIntoDefaultDeny` | `ze doctor` and `ze config validate` emit `doctor-policy-next-into-default-deny` with exact fix | PASS (`internal/component/policy/statement_test.go`) |
| `TestRetiredMatchAndModifyHintStatement` | Config naming retired `policy match` or `policy modify` fails with a clear hint pointing to `policy statement` | PASS (`internal/component/policy/retired_hint_test.go`) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| IPv4 `prefix` / `prefix-list` `ge` | `prefix.Bits()..32` | `32` (and `ge == prefix.Bits()`) | `prefix.Bits() - 1` (e.g. `ge 7` on `/8`) | `33` |
| IPv4 `prefix` / `prefix-list` `le` | `ge..32` | `32` (and `le == ge`) | `ge - 1` | `33` |
| IPv6 `prefix` / `prefix-list` `ge` | `prefix.Bits()..128` | `128` | `prefix.Bits() - 1` | `129` |
| IPv6 `prefix` / `prefix-list` `le` | `ge..128` | `128` | `ge - 1` | `129` |
| `set as-path-prepend` | `1..32` | `1` and `32` | `0` | `33` |
| `set local-preference` / `med` | `0..4294967295` | `0` and `4294967295` | `-1` | `4294967296` |
| `set distance` | `0..255` | `0` and `255` | `-1` | `256` |
| `set metric` (IGP) | `0..16777215` | `0` and `16777215` | `-1` | `16777216` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `policy-statement-parse` | `test/parse/policy-statement.ci` | Valid `statement`, `prefix-list` multi-range, inline `prefix`, and refusal of invalid `ge`/`le` or mis-attached fields | PASS |
| `policy-statement-per-range-localpref` | `test/plugin/policy-statement-per-range-localpref.ci` | Single peer announcing multiple prefixes gets per-range `local-preference` and communities, drops unmatched prefixes | PASS |
| `policy-statement-composition-chain` | `test/plugin/policy-statement-composition-chain.ci` | Global `deny` guard + group `next`/`continue` tagger + multiple peer `accept` statements + `final deny` | PASS |
| `policy-statement-locrib-and-redistribute` | `test/plugin/policy-statement-locrib-and-redistribute.ci` | Connected/static redistribution and Loc-RIB distance/tag assignment via `statement` | PASS |
| `policy-statement-reload` | `test/reload/policy-statement-reload.ci` | Live commit editing a statement's rule action/LP reconciles routes without bouncing the BGP session | PASS |
| `policy-statement-show-test` | `test/ui/policy-statement-show-test.ci` | `show policy list`, `show policy chain`, and `show policy test` report per-rule traces and split groups | PASS |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-policy-statement-multi-range-frr` | `test/interop/scenarios/bgp-policy-statement-multi-range-frr/` | FRR | Packed UPDATE from FRR splits into distinct `LOCAL_PREF` / community routes in Ze, eBGP export with immediate `action accept` rewrites next-hop via trailing `next-hop:auto` and honors `NO_EXPORT` | PASS (`22s` on `claude` at `5fa7a797fe`; `interop: [1/1] bgp-policy-statement-multi-range-frr: pass (22s)`, `1 passed, 0 failed`) |

## Subsystems changed
- `internal/component/policy` - add `statement` schema/compiler/reference source, `RouteResult` three-way verdict (`Accept`/`Deny`/`Continue`), inline `prefix` condition hook, `doctor-policy-next-into-default-deny` check, retire `match`
- `internal/core/rib/policy` - extend `Chain` runner with immediate `Accept`, immediate `Deny`, and `Continue` semantics across statements
- `internal/component/bgp/policychain` - add in-process `statement` evaluator (`accept`/`deny`/`next`/`continue`, `set`/`del`/`increment`/`decrement`), `DecisionAccept`, post-policy execution of trailing `next-hop:auto`, and per-prefix divergent outcome grouping
- `internal/component/bgp/reactor` - emit per-group rewritten UPDATEs on divergent multi-prefix matches (preserving single-outcome zero-alloc fast path), preserve `deniedPayload` extraction, add per-rule tracing in `PolicyDryRun`
- `internal/component/bgp/config` - resolve `statement` chains, preserve built-in `next-hop:*` and `| implied` reporting, move `doctor-bgp-modify-med-ignored` onto statement export rules, update RFC 8212 warnings if Choice C-1 renames `reject` -> `deny`
- `internal/component/bgp/plugins/filter_prefix` - convert `prefix-list` to pure data (named entries, exact-match-by-default `ge`/`le`, no per-entry `action`) and register inline `prefix` condition
- `internal/component/bgp/plugins/filter_aspath` - convert `as-path-list` to pure data (remove per-entry `action`)
- `internal/component/bgp/plugins/filter_community_match` - convert `community-match` to pure data (remove per-entry `action`)
- `internal/component/bgp/plugins/filter_modify` - retire standalone `policy { modify }` plugin (folded in-process into `statement`)
- `internal/component/bgp/plugins/cmd/policy` - display statements, per-rule `show policy test` traces, and multi-prefix split groups
- `internal/plugins/redistribute` - execute `statement` chains with `accept`/`deny`/`continue` verdicts through `policy.CompileRouteChain`
- `internal/exabgp/migration` - update generated default policies if Choice C-1 renames `reject` -> `deny`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/policy/yang/ze-policy-conf.yang`, `internal/component/bgp/yang/ze-bgp-conf.yang`, `internal/component/bgp/plugins/filter_{prefix,aspath,community_match}/yang/` (and remove `filter_modify` YANG) |
| YANG validation constraints | Yes | Native `enumeration` for `action` (`accept`/`deny`/`next`/`continue`) and `default` (`continue`/`accept`/`deny`), `range` constraints for `ge`/`le`/`as-path-prepend`/`distance`/`metric`, `zt:prefix-ipv4`/`zt:prefix-ipv6` types |
| YANG custom validators | Yes | `ze:reference "policy-filter"` (and `policy-prefix-list`, `policy-as-path-list`, `policy-community-match`) for statement and list references; cross-leaf `ge`/`le` bounds in compiler verifier |
| CLI commands/flags | Yes | Existing `show policy list`, `show policy chain`, `show policy test` handlers updated in `internal/component/bgp/plugins/cmd/policy/` (no new root verb) |
| CLI grammar (keyword before value) | Yes | Existing `show policy` grammar preserved (keyword before value) |
| Editor autocomplete | Yes | Automatic for `statement`/`rule`/`action`/`default` YANG nodes; dynamic statement/list names via existing `ze:reference` sources |
| Functional test for new RPC/API | Yes | `test/parse/policy-statement.ci`, `test/plugin/policy-statement-*.ci`, `test/reload/policy-statement-reload.ci`, `test/ui/policy-statement-show-test.ci` |
| Pipe completeness | Yes | `show policy list`, `show policy chain`, and `show policy test` continue routing through `ApplyPipes`/`ProcessPipes` |
| Env var registration | N-A | No new `environment/` leaf or `ze.*` env var; existing `bgp/defaults/attribute` bases remain YANG-driven |
| Doctor check for runtime dependencies | N-A | No new file path, socket, kernel module, port, or external binary |
| Doctor code per problem class | Yes | Add `doctor-policy-next-into-default-deny` (post-config check in `internal/component/policy/` with `diagnostic.Register`, unit + `.ci` test); retain `doctor-bgp-modify-med-ignored` on statement export rules, `doctor-bgp-filter-failing`, and `doctor-bgp-atomic-aggregate-policy` |
| Prometheus counters/metrics | Yes | Preserve existing `ze_bgp_update_modify_failed_total`, `ze_bgp_wellknown_community_suppressed_total`, and `ze_redistribute_chain_rejected_total` counters; no metric rename |
| BGP family surface (new SAFI / capability / attribute) | N-A | No new SAFI, capability, or BGP attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/` policy feature declarations if present; verify with `./le feature report` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` (`show policy test` / `show policy chain` output examples) |
| 4 | API/RPC added/changed? | No | `filter-update` RPC contract unchanged; `show policy` command paths unchanged |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` (remove standalone `bgp-filter-modify`, update `prefix-list`/`as-path-list`/`community-match` pure-data sections) |
| 6 | Has a user guide page? | Yes | `docs/guide/bgp-policy.md`, `docs/guide/route-policy.md`, `docs/guide/redistribution.md`, `docs/guide/bgp-peering.md` |
| 7 | Wire format changed? | No | No BGP wire format change |
| 8 | Plugin SDK/protocol changed? | No | `pkg/plugin/sdk` and `pkg/plugin/rpc` unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Existing RFC 4271/1997/7999/8212/8893/9234/9494 requirements preserved; re-verify tagged tests and `./le rfc check` |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and interop runners |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md` (update Ze policy composition comparison vs Junos/FRR/BIRD) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` (Section 9 and `## Design decisions` rows for `policy { modify }` -> `policy { statement }`), `docs/architecture/rib/unified-locrib.md` |
| 13 | Route metadata keys added/changed? | No | Existing metadata keys untouched |
| 14 | Prometheus counters added/changed? | No | Existing counter names preserved |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` (removing `bgp-filter-modify` plugin if Choice C-3 retires it) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec plan/release/fixes/spec-policy-composable-statement-rules.md` and update every stale anchor pointing at `filter_modify`, `filter_prefix`, or `policy/match` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update all `policy { match }`, `policy { modify }`, `prefix-list` (`action`), and `final` examples across `docs/guide/`, `docs/config-reference.md`, `docs/exabgp/`, `examples/`, and `contrib/netlab/` |

## Design presentation

### What changes

Ze replaces its split `policy { match }` (drop-only, no fall-through) and standalone `policy { modify }` (community-only matching on BGP) filters with one unified, composable `policy { statement <name> }` construct evaluated in-process across BGP, Loc-RIB, IGP export, and `redistribute`. Each `statement` holds ordered `rule <name>` entries with optional `when` conditions (including inline `prefix` with `ge`/`le` alongside pure-data `prefix-list`, `as-path-list`, `community-match`, RPKI, and route-source conditions), optional `set`/`del`/`increment`/`decrement` edits, and one of four actions: `accept` (immediate accept), `deny` (immediate drop), `next` (next rule in this statement, walking into `default` on the last rule), and `continue` (exit this statement past `default` to the next statement in `filters [ ... ]`). A statement's `default` defaults to `continue`, so global safety guards, group taggers, and multiple peer allow-rules compose naturally in one chain, while Ze's separate `redistribute` root guarantees redistributed routes always traverse the full export chain (avoiding Junos's redistribution short-circuit).

### Before and after

1. **Per-range `local-preference` on one peer:**
   - **Before:** Impossible. `match` drops any prefix that fails rule 1 before rule 2 runs, and `modify`'s `match` block only accepts communities on BGP.
   - **After:** One `statement ISP1-IN` has `rule default-route` (`when { prefix 0.0.0.0/0; } set { local-preference 200; } action accept;`), `rule regional` (`when { prefix 198.51.100.0/22 { le 24; } } set { local-preference 150; community-add [ 65001:100 ]; } action accept;`), and `default deny;`. Both ranges work on one peer, even inside a single packed BGP UPDATE.

2. **Composing global guards, group tags, and multiple allow statements:**
   - **Before:** Writing `filters [ ALLOW-DEFAULT ALLOW-LAN ]; final accept;` rejected every route (intersection instead of union), and allow-lists had to end with counterintuitive `final accept`.
   - **After:** Global `SAFETY-IN` (`action deny`, implicit `default continue`), group `TAG-UPSTREAM` (`action next`, implicit `default continue`), and peer `filters [ ALLOW-DEFAULT ALLOW-LAN ]; final deny;` compose cleanly in order: bogons drop immediately, survivors get tagged, matching either allow rule accepts immediately, and everything else hits `final deny`.

3. **Pure-data `prefix-list` and length-range filtering (`/0..7` and `/25..32`):**
   - **Before:** `prefix-list BOGONS` required `entry 10.0.0.0/8 { action accept; }` (double negative), omitting `le` matched `/0..32` instead of exact match, and `key "prefix"` prevented having both `0.0.0.0/0 { le 7 }` and `0.0.0.0/0 { ge 25 }` in one list.
   - **After:** `prefix-list` entries carry no `action`, are keyed by name (`entry too-big { prefix 0.0.0.0/0; le 7; }`, `entry too-small { prefix 0.0.0.0/0; ge 25; }`), default to exact match when neither `ge` nor `le` is set, and simple ranges can also be written inline inside `when { prefix 0.0.0.0/0 { le 7; } }`.

4. **`next` vs `continue` inside a statement:**
   - **Before:** No distinction existed; every passing filter stepped linearly to the next chain member and every rejecting filter dropped the route.
   - **After:** `rule tag-all { set { community-add [ 65001:1 ]; } action next; }` stays in the statement so `rule default-route` still runs; `rule default-route { when { prefix 0.0.0.0/0; } set { local-preference 200; } action continue; }` exits the statement (skipping a fallback rule in the same statement) and passes the route to the next statement in `filters [ ... ]`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Extend `policy { modify }` to accept `prefix-list` and keep `match` + `modify` separate | Still leaves two overlapping constructs, still forces `final accept` after allow-lists, and still cannot compose two allow rules (`filters [ ALLOW-A ALLOW-B ]` stays an empty intersection) because there is no terminal `accept` or `continue`. |
| Copy Junos `policy-statement` verbatim (including redistribution inside export policy and `then accept` skipping later policies with no `next`/`continue` distinction) | Reintroduces Junos's redistribution trap and makes global/group guard composition fragile; Ze's separate `redistribute` root plus explicit `next` vs `continue` vs `accept` vs `deny` gives both clarity and safe composition. |
| Make `accept` exit only the current statement (never the whole chain) | Prevents composing multiple allow statements with `final deny` (`filters [ ALLOW-A ALLOW-B ]; final deny;` would require an extra keyword to terminate on `ALLOW-A`); Thomas explicitly selected immediate `accept`/`deny` plus `next` (next rule) and `continue` (exit statement to next statement). |

### Documents departed from

- `docs/architecture/core-design.md`, section `Design decisions` (two rows of 2026-11-23):
  - Row 1 ("Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self | unchanged | auto | <ip>; } } }` ..."): after this work, the matched/conditional authoring form is `policy { statement <name> { rule <name> { when { ... } set { next-hop self | unchanged | auto | <ip>; } action ... } } }` instead of `policy { modify }`, while the built-in `next-hop:self`/`unchanged`/`auto` chain refs and single `policychain.Sets` intent stay identical.
  - Row 2 ("Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` ..."): after this work, the same IPv4 + IPv6/MP_REACH support and import-chain refusal of `self`/`unchanged`/`auto` apply to `policy { statement <name> { rule <name> { set { next-hop ... } } } }`.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Verdict spelling across policy (`deny` vs `reject`) | (a) Keep `reject` (`accept \| reject \| next \| continue`, `final reject`) to avoid rewriting ~1,150 existing test/interop/migration files; (b) Rename `reject` -> `deny` everywhere (`accept \| deny \| next \| continue`, `final deny`) for uniform `deny` vocabulary across policy | (b) Rename `reject` -> `deny` everywhere across policy (`accept \| deny \| next \| continue`, `final deny`) — Thomas (2026-12-04): "(b) gives cleaner accept / deny / next / continue wording" |
| C-2 | Inline `prefix` condition inside `when` | (a) (Recommended) Support inline `when { prefix <cidr> { ge; le; } }` beside `prefix-list <name>` so single-prefix and length-range rules need no boilerplate `prefix-list`; (b) Require every prefix match to reference a named `prefix-list` | (a) Support inline `prefix` inside `when` beside `prefix-list` — Thomas (2026-12-04): "(a) — avoids single-entry prefix-list boilerplate" |
| C-3 | Fate of `policy { match }` and standalone `policy { modify }` | (a) (Recommended) Retire both and replace with `policy { statement }` (one unified in-process construct, converting all repo configs); (b) Keep `match` and `modify` alongside `statement` | (a) Retire `match` and standalone `modify`, unified into `policy { statement }` — Thomas (2026-12-04): "(a) — one unified model" |
| C-4 | `prefix-list` (and `as-path-list` / `community-match`) model | (a) (Recommended) Pure data sets with no `action` and no `default`, used inside `when`; (b) Allow `prefix-list` to also declare `default accept \| deny \| continue` so it can be placed directly in `filters [ ... ]` without a `statement` | (a) Pure data sets with no `action` and no `default` — Thomas (2026-12-04): "(a) — eliminates double-negatives" |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register `statement` YANG schema under `internal/component/policy/yang/`, pure-data `prefix-list`/`as-path-list`/`community-match` schemas, inline `prefix` condition registration, `RouteResult` three-way verdict, `policychain.DecisionAccept`, and failing wiring tests
   - Tests: `TestStatementRuleActionsAcceptDenyNextContinue`, `TestPrefixListExactDefaultAndMultiRangeOnSameBase`, `TestStatementInlinePrefixConditionBGPAndLocRIB`
   - Verify: entry points compile and register cleanly; wiring tests fail on stub evaluators
2. **Phase: Pure-data match lists and inline prefix condition** -- implement named-entry `prefix-list` with exact-match-by-default `ge`/`le`, pure-data `as-path-list` and `community-match`, and inline `prefix` condition for both BGP and Loc-RIB views
   - Tests: `TestPrefixListExactDefaultAndMultiRangeOnSameBase`, `TestStatementInlinePrefixConditionBGPAndLocRIB`, boundary tests for `ge`/`le`
   - Verify: tests pass on both IPv4 and IPv6
3. **Phase: Policy statement engine (Loc-RIB, IGP export, and redistribution)** -- implement `statement` compiler, `InstanceFields`, `RouteChain` execution (`accept`/`deny`/`next`/`continue`, `default` defaulting to `continue`), `ribpolicy.Snapshot` three-way verdict, `redistribute` integration, and `doctor-policy-next-into-default-deny`
   - Tests: `TestStatementRuleActionsAcceptDenyNextContinue`, `TestStatementLastRuleNextVsContinueAcrossDefaults`, `TestStatementAttachmentFieldValidation`, `TestDoctorWarnsLastRuleNextIntoDefaultDeny`, `test/plugin/policy-statement-locrib-and-redistribute.ci`
   - Verify: Loc-RIB, IGP export, and `redistribute` tests pass; non-`ze_bgp` build succeeds
4. **Phase: BGP in-process statement evaluator and post-policy invariants** -- move `set`/`del`/`increment`/`decrement` in-process into `policychain`, implement statement execution with overlays, ensure trailing `next-hop:auto` and RFC egress guards (`llgr-egress`, RFC 1997, RFC 7999, RFC 4271, RFC 8893) still execute after `DecisionAccept`, move `doctor-bgp-modify-med-ignored` onto statement export rules, and retire `bgp-filter-modify` (per C-3)
   - Tests: `TestStatementOverlayVisibilityAcrossNextAndContinue`, `TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards`, `TestStatementZeroAllocSingleOutcomeFastPath`, `TestRetiredMatchAndModifyHintStatement`
   - Verify: zero-alloc fast path verified; all RFC egress tests stay green
5. **Phase: Multi-prefix BGP UPDATE grouping and dry-run tracing** -- extend `policychain` and `reactor/filter_library.go` to partition divergent multi-prefix UPDATEs by distinct folded `Sets` (preserving `deniedPayload`, withdrawals, and `ATOMIC_AGGREGATE` invariants), and update `PolicyDryRun` and `cmd/policy` (`show policy list/chain/test`)
   - Tests: `TestReactorMultiPrefixUpdateSplitsByRuleOutcome`, `test/plugin/policy-statement-per-range-localpref.ci`, `test/plugin/policy-statement-composition-chain.ci`, `test/reload/policy-statement-reload.ci`, `test/ui/policy-statement-show-test.ci`
   - Verify: functional and reload suites pass
6. **Phase: Repository migration, interop proof, and docs** -- convert all in-repo configs, `.ci` suites, interop scenarios, `internal/exabgp/migration`, `contrib/netlab`, and docs (`docs/guide/`, `docs/architecture/`, `docs/comparison.md`, `docs/plugin-overview.md`), add `bgp-policy-statement-multi-range-frr` interop scenario, and run `./le doc check all`
   - Tests: `test/parse/policy-statement.ci`, `bgp-policy-statement-multi-range-frr`, scoped package and functional tests
   - Verify: all migrated tests and docs gates pass

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-13 has an implementation at file:line |
| Feature completeness | Every user story has a working path across BGP, Loc-RIB, IGP export, and `redistribute` |
| Correctness | `next` walks into `default` on the last rule; `continue` skips `default` to the next statement; `prefix-list` exact match when neither `ge` nor `le` is set; multi-prefix UPDATE splitting preserves withdrawals and `ATOMIC_AGGREGATE` |
| Naming | YANG leaves kebab-case with `ze:help` and distinct `description`; verdict spelling matches Thomas's decision on C-1 across YANG, CLI, JSON, and docs |
| Data flow | Zero `bgp` imports in `internal/component/policy`; zero upward imports in `internal/core/rib/policy`; external `<plugin>:<filter>` RPC boundary intact |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line; `doctor-policy-next-into-default-deny` and `doctor-bgp-modify-med-ignored` registered with `Fix` at post-config phase |
| Rule: `ai/rules/performance.md` | Single-outcome BGP chain evaluation allocates 0 bytes/op on pooled `libraryRun` scratch |
| Rule: `ai/rules/config.md` | `configorder.Entries` used for user-ordered `rule` and `entry` lists; all JSON config values coerced from strings |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `statement` YANG schema and pure-data match list schemas | `./le yang glue check && ./le doc yang-contract help-shape` |
| Non-`ze_bgp` build compiles cleanly | `go build ./cmd/ze` and `./le arch tier check` |
| Unit tests for statement execution, overlays, multi-prefix splitting, and post-policy RFC guards | `go test -race -tags ze_bgp ./internal/component/policy/... ./internal/core/rib/policy/... ./internal/component/bgp/policychain/... ./internal/component/bgp/reactor/... ./internal/component/bgp/config/... ./internal/component/bgp/plugins/filter_prefix/... ./internal/plugins/redistribute/...` |
| Functional tests (`parse`, `plugin`, `reload`, `ui`) | `./le test bgp parse`, `./le test bgp plugin`, `./le test bgp reload`, `./le test ui` (scoped to policy `.ci` tests) |
| Interop scenario against FRR | `INTEROP_SCENARIO=bgp-policy-statement-multi-range-frr ./le test integration interop` |
| Docs and design decision rows updated | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Reject `ge < prefix.Bits()`, `ge > le`, `le > familyMax`; reject unknown statement/list references and invalid regexes at validate/commit; fail closed on malformed attributes |
| Bypass of safety guards | Verify immediate `action accept` can never bypass global/group `deny` guards running ahead of it, RFC 8212 default reject, RFC 1997 `NO_EXPORT`/`NO_ADVERTISE`, RFC 7999 BLACKHOLE agreement, RFC 9234 role checks, or RFC 9494 `LLGR_STALE` |
| Resource exhaustion | Cap multi-prefix UPDATE splitting to the prefix count of the received UPDATE; reuse pooled buffers; keep RE2 linear-time regexes for `as-path-list` |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Separating `redistribute` from BGP/IGP export chains was already done in Ze; combining that separation with four explicit rule actions (`accept`, `deny`, `next`, `continue`) and `default` defaulting to `continue` eliminates both Junos's redistribution short-circuit and Ze's old AND-only filter trap.
- `ze-filter-prefix.yang` keying `list entry` on `prefix` was a hidden blocker for expressing `/0..7` and `/25..32` in one `prefix-list`; keying entries by name and adding inline `prefix` in `when` eliminates both the collision and single-entry `prefix-list` boilerplate.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Four rule actions: `accept` (immediate chain accept), `deny` (immediate chain drop), `next` (next rule or `default`), `continue` (exit statement past `default` to next statement) | Two actions (`pass`/`reject`); three actions (conflating `next` and `continue`); statement-scoped `accept` | Supports both intra-statement fallback rules (e.g., range match skipping a statement's fallback rule while continuing to the next statement) and inter-statement OR-composition (`filters [ ALLOW-A ALLOW-B ]; final deny;`), while keeping global `deny` guards unbypassable |
| `statement` `default` defaults to `continue` | Mandatory explicit `default` on every statement; default `deny` | Lets guard, tagger, and composable allow statements be written without repetitive `default continue;` boilerplate, while `final` on `import`/`export` stays explicit for RFC 8212 |
| `next` on the last rule walks into `default`, whereas `continue` exits past `default` | Making `next` skip `default` on the last rule | Preserves intuitive behavior on `default accept` statements (a last-rule conditional `set` with `action next` still gets accepted by `default accept`) while remaining identical to `continue` whenever `default` is `continue`; doctor warns on `next` into `default deny` |
| Pure-data match lists (`prefix-list`, `as-path-list`, `community-match`) with named `prefix-list` entries and exact-match-by-default `ge`/`le`, plus inline `prefix` in `when` | Keeping per-entry `action` on lists; keeping `key "prefix"` with `le` defaulting to 32/128 | Eliminates double-negatives (`BOGONS` entries saying `action accept`), fixes `0.0.0.0/0` matching the entire Internet by accident, allows multiple length ranges on one base prefix, and removes single-entry `prefix-list` boilerplate |
| Fold `modify` in-process into `statement` rules while keeping external `<plugin>:<filter>` RPC support | Keeping `bgp-filter-modify` as a separate plugin RPC | Eliminates per-route IPC overhead for standard attribute modifications and lets every condition in `when` gate every `set`/`del`/`increment`/`decrement` operation uniformly |

## Known Limitations
- Post-release named sets (`bgp/sets`), route-server default chains, and live circular trace buffer (`show policy explain`) remain owned by `plan/post-release/features/spec-pol-0-umbrella.md`.
- Evidence reconciliation for already-shipped policy actions in `plan/release/validation/spec-policy-existing-actions-proof.md` will be updated or closed against the new `statement` implementation once this spec lands.

## Implementation State (Handover for `/ze-close`)

| Phase | Commit | Summary |
|-------|--------|---------|
| Design approved & claimed | `5c5a4444f8` | Approved C-1(b) `deny`, C-2(a) inline `prefix`, C-3(a) unified `statement`, C-4(a) pure-data lists, exact-match default |
| Phases 1 & 2 | `d937919084` | `statement` YANG schema, pure-data `prefix-list`/`as-path-list`/`community-match`, inline `prefix` |
| Phase 3 | `6c0f6fa526` | Loc-RIB, IGP export, and `redistribute` statement engine + `doctor-policy-next-into-default-deny` (`A-5` confirmed) |
| Phase 4A | `1eb5da0c3b` | BGP in-process statement evaluator, overlay visibility, post-policy `next-hop:auto` & RFC egress guards (`A-1`, `A-3` confirmed) |
| Phase 5 | `82e6f737b8` | Multi-prefix BGP UPDATE splitting, `CanAcceptEarly()`, per-rule `show policy test` tracing, 4 functional `.ci` tests |
| Phase 6 (this commit) | HEAD | Retired `policy { match }` and standalone `bgp-filter-modify`, renamed `final deny`, migrated repo tests/configs/docs, added `test/parse/policy-statement.ci` and `bgp-policy-statement-multi-range-frr` interop scenario, recorded all 15 RFC discrimination proof files (`A-4` confirmed) |

### Owed in `/ze-close`
- Run `INTEROP_SCENARIO=bgp-policy-statement-multi-range-frr ./le test integration interop` on a host with Docker (e.g., `claude` or local Docker) and mark its TDD Test Plan row `PASS`.
- Run the Review Gate (`/ze-review` + `/ze-review-spec`) and record it via `./le spec review`.
- In Commit A (before Commit B deletes this spec), update the two 2026-11-23 `## Design decisions` `Source` cells in `docs/architecture/core-design.md` from `plan/release/fixes/spec-policy-composable-statement-rules.md` to the Phase 6 commit SHA.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-13 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command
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
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-policy-composable-statement-rules.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Phases 1 & 2 (`d937919084`):** Added `policy { statement <name> { rule <name> { when { ... } set/del/increment/decrement { ... } action accept|deny|next|continue; } default continue|accept|deny; } }` YANG schema (`internal/component/policy/yang/ze-policy-conf.yang`), pure-data `prefix-list` (named `list entry` with exact-match-by-default `ge`/`le`), pure-data `as-path-list`, pure-data `community-match`, inline `when { prefix <cidr> { ge; le; } }` (`internal/component/policy/match_prefix.go`, `internal/component/bgp/policychain/match_prefix.go`), and three-way route verdicts (`internal/core/rib/policy/policy.go`, `internal/component/policy/rib.go`).
- **Phase 3 (`6c0f6fa526`):** Implemented the Loc-RIB, IGP export, and `redistribute` statement compiler and evaluator (`internal/component/policy/statement.go`, `statement_fields.go`, `rib_compile.go`, `export_chain.go`), static per-attachment field validation across every rule's `when` and `set`/`del`/`increment`/`decrement`, `doctor-policy-next-into-default-deny` (`internal/component/policy/doctor.go`), and `redistribute` integration (`internal/plugins/redistribute/config.go`).
- **Phase 4A (`1eb5da0c3b`):** Folded attribute modification in-process into `policychain` (`internal/component/bgp/policychain/statement.go`, `statement_ops.go`), added `DecisionAccept` and overlay visibility across `next`/`continue`, preserved post-policy trailing `next-hop:auto` and all RFC egress guards (`llgr-egress`, RFC 1997 `NO_EXPORT`/`NO_ADVERTISE`, RFC 4271 §5 `LOCAL_PREF`/MED/next-hop/AS_PATH, RFC 7999 BLACKHOLE, RFC 8893 RPKI validation, RFC 9234 roles), and moved `doctor-bgp-modify-med-ignored` onto statement export rules (`internal/component/bgp/config/statement_checks.go`).
- **Phase 5 (`82e6f737b8`):** Implemented multi-prefix BGP UPDATE splitting by distinct folded attribute delta (`internal/component/bgp/policychain/statement_group.go`, `internal/component/bgp/reactor/filter_library.go`, `filter_atomic_subset.go`) while preserving zero-allocation evaluation on single-outcome UPDATEs and `deniedPayload` extraction, added `Chain.CanAcceptEarly()` / `CanAccept()`, updated `PolicyDryRun` and `show policy list`/`chain`/`test` (`internal/component/bgp/reactor/policy_dryrun_library.go`, `internal/component/bgp/plugins/cmd/policy/handler.go`, `internal/component/cmd/show/show_policy.go`) for per-rule traces and split groups, and added 4 functional `.ci` tests (`test/plugin/policy-statement-per-range-localpref.ci`, `test/plugin/policy-statement-composition-chain.ci`, `test/plugin/policy-statement-locrib-and-redistribute.ci`, `test/reload/policy-statement-reload.ci`, `test/ui/policy-statement-show-test.ci`).
- **Phase 6 (`ce33b20113`):** Retired `policy { match }` and standalone `bgp-filter-modify` with retired-keyword hints pointing to `policy { statement }`, renamed policy `reject` -> `deny` (`final deny`, `DecisionDeny`, `ActionDeny`) per Thomas's C-1(b) decision, migrated all in-repo configs, unit/functional tests, interop scenarios, docs, and `features/plugins.md`, added `test/parse/policy-statement.ci` and `test/interop/scenarios/bgp-policy-statement-multi-range-frr/`, and refreshed all 15 affected RFC discrimination proof files under `standards/rfc/discrimination/`.

### Bugs Found/Fixed
- **Interop checker used removed positional `show bgp rib` command and wrong JSON shape (closure Run 1 BLOCKER; strengthened in Run 2):** `internal/le/interoplab/bgp/check_extras.go` (`scenarioExtras["bgp-policy-statement-multi-range-frr"]`) ran `show bgp rib prefix 10.10.0.0/24 | json` (removed positional syntax + double JSON pipe) and matched flat `"local-preference": 200`, whereas `internal/component/bgp/plugins/rib/rib_attr_format.go` (`enrichRouteMapFromEntry`, `attrWithFlags`) emits nested `{"optional":false,"partial":false,"transitive":true,"value":200}`. Also `internal/le/interoplab/bgp/checkers.go` (`scenarioOperations`) listed `opFRRSession` and `opBIRDSession` twice. Fixed in Run 1 and strengthened in Run 2 to `zeCommand("show bgp rib | received | exact <prefix> | json compact")` matching exact compact JSON `"local-preference"` objects, adding a pre-absence RIB check confirming `192.0.2.0/24` entered Ze's RIB with LP `120` and `community` `["no-export"]` before `opBIRDRouteAbsent`, and deduplicating `scenarioOperations`. Covered by `INTEROP_SCENARIO=bgp-policy-statement-multi-range-frr ./le test integration interop` and `go test -race ./internal/le/interoplab/bgp/...`.
- **Unmigrated reload `.ci` still used retired `policy { match }` and inverted `reject-asn` polarity (closure Run 1 BLOCKER; polarity fixed in Run 2):** `test/reload/bgp-policy-final-reload.ci` still declared `match DENY { reject-asn DENY-LIST; }` after Phase 6 retired `match`. Run 1 migrated it to `rule deny-asn { when { reject-asn DENY-LIST; } action deny; }`, which inverted polarity because `filter_path_asn` `conditionCheck` returns `true` for clean routes (not carrying ASN `65010`) and `false` for routes carrying `65010`. Fixed in Run 2 to `statement DENY { rule allow-clean { when { reject-asn DENY-LIST; } action continue; } default deny; }`. Covered by `./le test bgp-policy-final-reload`.
- **Unlisted 32-bit `strconv.ParseUint` in `statement_ops.go` (closure Run 1 ISSUE):** `./le repo check` flagged `internal/component/bgp/policychain/statement_ops.go` (`parseBoundedUint32`, which parses `local-preference`, `med`, `aigp`, and `as-path-prepend` count, not AS numbers). Added an entry to `internal/le/repo/numberparse-allowlist.txt`. Verified with `./le repo check`.
- **Stale source anchors and prose references in updated docs (closure Run 1 & Run 2 ISSUE):** `./le doc check all` flagged 7 stale `<!-- source: ... -->` anchors and Run 2 review found residual stale prose (`matchLists`, `match`, `prefix-list` `action accept|reject`, `compileStatement`) across `docs/architecture/bgp/filter-path-asn.md`, `docs/architecture/core-design.md`, and `docs/guide/plugins.md`. Updated all 7 anchors and prose references (`statementLists`, `statement`, `compileBGPStatement`). Verified with `./le doc check all`.
- **Unmigrated interop-config unit test panicked on nil `prefix-list` entry (closure Run 1 BLOCKER; inlined in Run 2):** `internal/le/interoplab/bgp/check_export_policy_reload_test.go` (`TestExportPolicyReloadScenarioConfig`) still looked up `prefix-list EXPORT-ALLOW` entries by CIDR key with `action` and `policy { modify EXPORT-ATTRS }` after Phase 6 migrated `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/{ze.conf,ze-reload.conf}` to `statement EXPORT-PREFIX` and `statement EXPORT-ATTRS`. Updated `TestExportPolicyReloadScenarioConfig` (inlining all assertions directly inside the test function so `./le test weakened check` reports 0 findings) and updated stale comments in `ze.conf`, `ze-reload.conf`, and `check_export_policy_reload.go` (`62df565dfb`). Covered by `./le test unit pkg path ./internal/le/interoplab/bgp/ run TestExportPolicyReloadScenarioConfig` (PASS).
- **FRR `no-export` placed on `redistribute static` caused FRR itself to suppress `192.0.2.0/24` before Ze received it (found by tightened Run 2 interop check):** In `test/interop/scenarios/bgp-policy-statement-multi-range-frr/frr.conf`, tagging `set community no-export` on `redistribute static route-map RM-STATIC-OUT` placed `NO_EXPORT` in FRR's own RIB, so FRR withheld `192.0.2.0/24` from its eBGP peer Ze under RFC 1997. Moved `set community no-export` to `neighbor 172.30.0.2 route-map RM-TO-ZE out` (`5fa7a797fe`) so FRR delivers `192.0.2.0/24` carrying `no-export` into Ze's RIB (`local-preference 120`) and Ze's own RFC 1997 egress suppression toward BIRD is non-vacuously proven. Covered by `INTEROP_SCENARIO=bgp-policy-statement-multi-range-frr ./le test integration interop` (`pass (22s)` on `claude`).

### Documentation Updates
- Updated in Phase 6 (`ce33b20113`): `docs/guide/bgp-policy.md`, `docs/guide/route-policy.md`, `docs/guide/redistribution.md`, `docs/guide/bgp-peering.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/guide/plugins.md`, `docs/guide/status.md`, `docs/config-reference.md`, `docs/comparison.md`, `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/architecture/core-design.md` (Section 9 and the two 2026-11-23 `## Design decisions` rows), `docs/architecture/config/syntax.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/bgp/filter-path-asn.md`, `features/plugins.md`, `docs/exabgp/` (policy examples).
- Updated in `/ze-close`:
  - `docs/architecture/bgp/filter-path-asn.md` (`<!-- source: internal/component/bgp/plugins/filter_path_asn/command.go -- statementLists -->` plus prose updated from `match`/`matchLists` and retired `prefix-list` `action accept|reject` to `statement`/`statementLists`)
  - `docs/architecture/core-design.md` (`<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement -->`, `<!-- source: internal/component/bgp/policychain/statement.go -- runStatementMember, runStatementPerPrefix -->`, `<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementMember, runStatementDirect -->` plus Section 9 prose updated from `compileStatement` / `match` to `compileBGPStatement` / `statement`)
  - `docs/guide/plugins.md` (`<!-- source: internal/component/policy/statement.go -- registerStatementType -->`, `<!-- source: internal/component/bgp/plugins/filter_aspath/match.go -- matchesASPathText -->`)
- Updated `docs/architecture/core-design.md` lines 4684 & 4687 (`## Design decisions` two 2026-11-23 rows): replaced the soon-to-be-deleted `plan/release/fixes/spec-policy-composable-statement-rules.md` in `Source` with `ce33b20113` (`390086adb8, ce33b20113`) before Commit B deletes the spec.
- `./le doc check all` on this spec's docs: 0 stale anchors and 0 doc-drift issues remaining across `filter-path-asn.md`, `core-design.md`, and `guide/plugins.md` (the remaining 5 stale anchors and 2 doc-drift warnings in the shared checkout belong to unrelated concurrent sessions' edits).

### Deviations from Plan
- **Choice C-1(b) / C-2(a) / C-3(a) / C-4(a) executed per Thomas's 2026-12-04 approval:** Policy verdict spelling renamed to `deny` (`final deny`), inline `when { prefix }` added, `policy { match }` and standalone `bgp-filter-modify` retired, and match lists converted to pure data.
- **No `examples/quickstart/` or `contrib/netlab/` rewrite needed:** Verified via `rg` that `examples/quickstart/`, `contrib/netlab/ze/ze.j2`, and `internal/exabgp/migration/migrate.go` emit `final accept;` (no `final reject`, `match`, or `modify`), so they remained valid without churn.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 6 wrote `show bgp rib prefix <cidr> \| json` and flat `"local-preference": 200` checks in `internal/le/interoplab/bgp/check_extras.go` and duplicated `opFRRSession`/`opBIRDSession` in `checkers.go` | `show bgp rib` uses pipe selectors (`show bgp rib \| received \| exact <cidr> \| json compact`), `zeCommand` already requests JSON, and `enrichRouteMapFromEntry`/`attrWithFlags` emits nested `{"optional":false,"partial":false,"transitive":true,"value":200}` | Closure Run 1 & Run 2 code review against `rib_attr_format.go`, `rib_pipeline.go`, and `pipe.go` | Fixed `check_extras.go` and `checkers.go`; added Ze RIB check for `192.0.2.0/24` (LP 120 + `no-export`) before `opBIRDRouteAbsent`; owed rerun of `INTEROP_SCENARIO=bgp-policy-statement-multi-range-frr ./le test integration interop` |
| approach | Phase 6 repo migration missed `test/reload/bgp-policy-final-reload.ci`, leaving retired `match DENY { reject-asn DENY-LIST; }`, and Run 1 inverted `reject-asn` polarity | `policy { match }` was retired in Phase 6, and `filter_path_asn` `conditionCheck` returns `true` for clean routes and `false` for listed ASNs | Closure Run 1 grep and Run 2 review against `filter_path_asn/condition.go` | Migrated `test/reload/bgp-policy-final-reload.ci` to `statement DENY { rule allow-clean { when { reject-asn DENY-LIST; } action continue; } default deny; }` and queued `./le test bgp-policy-final-reload` |
| approach | Phase 6 left 7 stale doc `<!-- source: -->` anchors and 1 unlisted `strconv.ParseUint(..., 10, 32)` in `statement_ops.go` | `./le doc check all` validates every named symbol anchor and `./le repo check` checks 32-bit `ParseUint` allowlist | Closure Run 1 `./le doc check all` and `./le repo check` | Updated all 7 anchors and added `statement_ops.go` to `internal/le/repo/numberparse-allowlist.txt` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Statement and rule model (`policy { statement <name> { rule <name> { ... } } }`, mandatory `action`, optional `default` defaulting to `continue`) | Done | `internal/component/policy/yang/ze-policy-conf.yang` (`list statement`, `list rule`), `internal/component/policy/statement.go` (`compileStatement`, `registerStatementType`) | Ordered via `configorder.Entries`; `default` defaults to `continue` |
| Four-action execution semantics (`accept`, `deny`, `next`, `continue`, unmatched fall-through, `next` -> `default` on last rule, `continue` skips `default`) | Done | `internal/component/policy/statement.go` (`evalStatement`), `internal/core/rib/policy/policy.go` (`Chain.Evaluate`), `internal/component/bgp/policychain/statement.go` (`runStatementDirect`, `runStatementMember`) | Consistent across BGP, Loc-RIB, IGP export, and `redistribute` |
| Pure-data match lists (`prefix-list`, `as-path-list`, `community-match`), named `prefix-list` entries, exact-match-by-default `ge`/`le`, inline `when { prefix }` | Done | `internal/component/bgp/plugins/filter_prefix/{yang/ze-filter-prefix.yang,config.go,match.go,condition.go}`, `internal/component/bgp/plugins/filter_aspath/match.go`, `internal/component/bgp/plugins/filter_community_match/match.go`, `internal/component/policy/match_prefix.go`, `internal/component/bgp/policychain/match_prefix.go` | No per-entry `action`; multiple ranges on `0.0.0.0/0` coexist; exact match default verified |
| Unified in-process evaluation across BGP and Loc-RIB/IGP/`redistribute`, static field checks, external `<plugin>:<filter>` RPC preserved | Done | `internal/component/bgp/policychain/{statement.go,statement_ops.go,external.go}`, `internal/component/policy/{statement_fields.go,rib_compile.go,export_chain.go}`, `internal/plugins/redistribute/config.go` | Standalone `bgp-filter-modify` retired; external RPC unchanged |
| Multi-prefix BGP UPDATE grouping by distinct attribute delta with zero-alloc single-outcome fast path | Done | `internal/component/bgp/policychain/statement.go` (`runStatementPerPrefix`), `internal/component/bgp/policychain/statement_group.go` (`NeedsPrefixSplit`, `RunGrouped`), `internal/component/bgp/reactor/filter_library.go` (`runLibraryChain`, `buildSplitModifiedPayloads`) | Preserves `deniedPayload`, withdrawals, and `ATOMIC_AGGREGATE` |
| Diagnostics, `show policy list/chain/test`, `doctor-policy-next-into-default-deny`, and repo conversion | Done | `internal/component/policy/doctor.go`, `internal/component/bgp/config/statement_checks.go`, `internal/component/bgp/reactor/policy_dryrun_library.go`, `internal/component/bgp/plugins/cmd/policy/handler.go`, `internal/component/cmd/show/show_policy.go` | All repo configs/tests/docs migrated (including `test/reload/bgp-policy-final-reload.ci` fixed in Run 1) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/plugin/policy-statement-per-range-localpref.ci`, `internal/component/bgp/policychain/statement_test.go` | Per-range `local-preference` + community + `default deny` |
| AC-2 | Done | `internal/component/bgp/reactor/statement_split_test.go` (`TestReactorMultiPrefixUpdateSplitsByRuleOutcome`), `internal/component/bgp/policychain/statement_group_test.go` | Packed multi-prefix UPDATE splits by distinct `Sets` + `deniedPayload` |
| AC-3 | Done | `test/plugin/policy-statement-composition-chain.ci`, `internal/component/policy/statement_wiring_test.go` | Global `deny` + group `next` + multiple peer `accept` statements + `final deny` |
| AC-4 | Done | `internal/component/bgp/policychain/statement_test.go` (`TestStatementOverlayVisibilityAcrossNextAndContinue`), `internal/component/policy/statement_test.go` | `next` stays inside statement; `continue` skips remaining rules & `default` to next statement |
| AC-5 | Done | `internal/component/policy/statement_test.go` (`TestStatementLastRuleNextVsContinueAcrossDefaults`, `TestDoctorWarnsLastRuleNextIntoDefaultDeny`) | Last-rule `next` vs `continue` across all three defaults + doctor warning |
| AC-6 | Done | `internal/component/bgp/plugins/filter_prefix/pure_data_wiring_test.go` (`TestPrefixListExactDefaultAndMultiRangeOnSameBase`) | Named entries allow `/0..7` and `/25..32` on `0.0.0.0/0`; exact-match default verified |
| AC-7 | Done | `internal/component/bgp/policychain/statement_wiring_test.go` (`TestStatementInlinePrefixConditionBGPAndLocRIB`), `internal/component/policy/match_prefix_test.go`, `internal/component/bgp/policychain/match_prefix_test.go` | Inline `when { prefix ... }` matches identically on BGP and Loc-RIB/redistribute |
| AC-8 | Done | `internal/component/bgp/reactor/statement_export_guards_test.go` (`TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards`) | Immediate `action accept` still runs trailing `next-hop:auto`, `NO_EXPORT`, `LLGR_STALE`, and eBGP `LOCAL_PREF` strip |
| AC-9 | Done | `test/plugin/policy-statement-locrib-and-redistribute.ci`, `internal/plugins/redistribute/statement_test.go` | Connected route redistributed into BGP traverses full destination export chain |
| AC-10 | Done | `internal/component/policy/statement_test.go` (`TestStatementAttachmentFieldValidation`), `internal/component/bgp/config/statement_validation_test.go` | Refuses mis-attached fields and import-chain egress next-hop modes with `opererr` fixes |
| AC-11 | Done | `test/ui/policy-statement-show-test.ci`, `internal/component/cmd/show/show_policy_test.go`, `internal/component/bgp/reactor/policy_dryrun_library.go` | `show policy test` reports per-rule trace entries and split prefix groups |
| AC-12 | Done | `internal/component/bgp/policychain/statement_test.go` (external RPC member interleaved between statements), `internal/component/bgp/policychain/external.go` | External `<plugin>:<filter>` RPC contract preserved unchanged |
| AC-13 | Done | `internal/component/policy/statement.go` (zero BGP imports), `internal/component/plugin/all/policy_statement_test.go` | Non-`ze_bgp` build verified in Phase 3 & Phase 6 |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestStatementRuleActionsAcceptDenyNextContinue` | Done | `internal/component/policy/statement_wiring_test.go` | Verified present in source; passed in Phase 3/6 |
| `TestStatementLastRuleNextVsContinueAcrossDefaults` | Done | `internal/component/policy/statement_test.go` | Verified present in source; passed in Phase 3/6 |
| `TestStatementOverlayVisibilityAcrossNextAndContinue` | Done | `internal/component/bgp/policychain/statement_test.go` | Verified present in source; passed in Phase 4A/6 |
| `TestPrefixListExactDefaultAndMultiRangeOnSameBase` | Done | `internal/component/bgp/plugins/filter_prefix/pure_data_wiring_test.go` | Verified present in source; passed in Phase 1-2/6 |
| `TestStatementInlinePrefixConditionBGPAndLocRIB` | Done | `internal/component/bgp/policychain/statement_wiring_test.go` | Verified present in source; passed in Phase 1-2/6 |
| `TestStatementAttachmentFieldValidation` | Done | `internal/component/policy/statement_test.go` | Verified present in source; passed in Phase 3/6 |
| `TestReactorMultiPrefixUpdateSplitsByRuleOutcome` | Done | `internal/component/bgp/reactor/statement_split_test.go` | Verified present in source; passed in Phase 5/6 |
| `TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards` | Done | `internal/component/bgp/reactor/statement_export_guards_test.go` | Verified present in source; passed in Phase 4A/6 |
| `TestStatementZeroAllocSingleOutcomeFastPath` | Done | `internal/component/bgp/policychain/statement_test.go` | Verified present in source; 0 allocs/op in Phase 4A/6 |
| `TestDoctorWarnsLastRuleNextIntoDefaultDeny` | Done | `internal/component/policy/statement_test.go` | Verified present in source; passed in Phase 3/6 |
| `TestRetiredMatchAndModifyHintStatement` | Done | `internal/component/policy/retired_hint_test.go` | Verified present in source; passed in Phase 6 |
| `test/parse/policy-statement.ci` | Done | `test/parse/policy-statement.ci` | Verified present & read; passed in Phase 6 |
| `test/plugin/policy-statement-per-range-localpref.ci` | Done | `test/plugin/policy-statement-per-range-localpref.ci` | Verified present & read; passed in Phase 5/6 |
| `test/plugin/policy-statement-composition-chain.ci` | Done | `test/plugin/policy-statement-composition-chain.ci` | Verified present & read; passed in Phase 5/6 |
| `test/plugin/policy-statement-locrib-and-redistribute.ci` | Done | `test/plugin/policy-statement-locrib-and-redistribute.ci` | Verified present & read; passed in Phase 5/6 |
| `test/reload/policy-statement-reload.ci` | Done | `test/reload/policy-statement-reload.ci` | Verified present & read; passed in Phase 5/6 |
| `test/ui/policy-statement-show-test.ci` | Done | `test/ui/policy-statement-show-test.ci` | Verified present & read; passed in Phase 5/6 |
| `bgp-policy-statement-multi-range-frr` | Done | `test/interop/scenarios/bgp-policy-statement-multi-range-frr/`, `internal/le/interoplab/bgp/{checkers.go,check_extras.go}` | PASS on `claude` at `5fa7a797fe`: `interop: [1/1] bgp-policy-statement-multi-range-frr: pass (22s)` (`1 passed, 0 failed`) — verified `10.10.0.0/24` (LP 200, `65000:200`, `bgp_next_hop 172.30.0.2`), `198.51.100.0/24` (LP 150, `65000:150`, `bgp_next_hop 172.30.0.2`), `192.0.2.0/24` (LP 120 + `no-export` in Ze RIB, suppressed to BIRD), and `203.0.113.0/24` denied |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/policy/` (`statement.go`, `statement_fields.go`, `match_prefix.go`, `doctor.go`, `yang/ze-policy-conf.yang`, `rib_compile.go`, `export_chain.go`, `chain.go`, `retired_hint_test.go`) | Done | All planned additions and `match` retirement landed |
| `internal/core/rib/policy/policy.go` | Done | Three-way verdict (`Accept`/`Deny`/`Continue`) with zero upward imports |
| `internal/component/bgp/policychain/` (`statement.go`, `statement_ops.go`, `statement_group.go`, `match_prefix.go`, `chain.go`, `match_report.go`) | Done | In-process statement evaluator, `DecisionAccept`, overlays, per-prefix grouping |
| `internal/component/bgp/reactor/` (`filter_library.go`, `filter_atomic_subset.go`, `reactor_notify.go`, `forward_rs.go`, `policy_dryrun_library.go`, `stale_readvertise_chain.go`) | Done | Split UPDATE emission, `CanAcceptEarly()`, per-rule dry-run traces |
| `internal/component/bgp/config/` (`library_chains.go`, `peers.go`, `statement_checks.go`, `statement_validation_test.go`) | Done | Statement chain compilation, implied filters, `doctor-bgp-modify-med-ignored` on statement rules |
| `internal/component/bgp/plugins/filter_{prefix,aspath,community_match}/` | Done | Pure-data schemas and evaluators; named `prefix-list` entries with exact-match default |
| `internal/component/bgp/plugins/filter_modify/` | Done | Retired and removed from `internal/component/plugin/all/all.go` |
| `internal/component/bgp/plugins/cmd/policy/handler.go` & `internal/component/cmd/show/show_policy.go` | Done | Statement list, chain, and per-rule dry-run / split-group display |
| `internal/plugins/redistribute/config.go` & `statement_test.go` | Done | Executes `statement` chains via `policy.CompileRouteChain` |
| `internal/exabgp/migration/migrate.go` & `contrib/netlab/ze/ze.j2` | Done | Audited; already emit valid `final accept;` syntax |
| `test/{parse,plugin,reload,ui}/policy-statement*.ci` & `test/interop/scenarios/bgp-policy-statement-multi-range-frr/` | Done | All 6 `.ci` files and 3 interop scenario configs present; `test/reload/bgp-policy-final-reload.ci` also migrated in Run 1 |
| `website/changes/fragments/policy-composable-statement-rules.md` | Done | Operator news fragment written for Commit A |

### Audit Summary
- **Total items:** 48 (6 task requirements + 13 ACs + 18 TDD/functional/interop tests + 11 subsystem file groups)
- **Done:** 48
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations: Choice C-1(b)/C-2(a)/C-3(a)/C-4(a) selected by Thomas; `examples/quickstart/` and `contrib/netlab/` already valid with `final accept;`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Unified `policy { statement <name> { rule <name> } }` with four actions (`accept`/`deny`/`next`/`continue`) and `default continue` across BGP, Loc-RIB, IGP export, and `redistribute` | Unit + functional tests | `TestStatementRuleActionsAcceptDenyNextContinue`, `TestStatementLastRuleNextVsContinueAcrossDefaults`, `TestStatementOverlayVisibilityAcrossNextAndContinue`, `test/plugin/policy-statement-composition-chain.ci`, `test/plugin/policy-statement-locrib-and-redistribute.ci`, `test/reload/policy-statement-reload.ci`, `test/reload/bgp-policy-final-reload.ci` (PASS 3.7s) |
| Pure-data match lists (`prefix-list`, `as-path-list`, `community-match`), multi-range `0.0.0.0/0`, exact-match default, and inline `when { prefix }` | Unit + parse functional tests | `TestPrefixListExactDefaultAndMultiRangeOnSameBase`, `TestStatementInlinePrefixConditionBGPAndLocRIB`, `test/parse/policy-statement.ci` |
| Per-range attribute assignment and multi-prefix BGP UPDATE splitting with zero-alloc single-outcome fast path | Unit + functional + interop tests | `TestReactorMultiPrefixUpdateSplitsByRuleOutcome`, `TestStatementZeroAllocSingleOutcomeFastPath` (0 allocs/op), `test/plugin/policy-statement-per-range-localpref.ci`, and `INTEROP_SCENARIO=bgp-policy-statement-multi-range-frr ./le test integration interop` (`pass (22s)` on `claude` at `5fa7a797fe`: `10.10.0.0/24` LP 200 + `65000:200`, `198.51.100.0/24` LP 150 + `65000:150`, `203.0.113.0/24` absent) |
| Unbypassable post-policy RFC egress guards and trailing `next-hop:auto` under immediate `action accept` | Unit + interop + RFC checks | `TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards`, all 15 refreshed `standards/rfc/discrimination/**/*.json` files verified by `./le rfc check` (0 discrimination violations on touched stems), and `bgp-policy-statement-multi-range-frr` (`pass (22s)`: BIRD sees `bgp_next_hop: 172.30.0.2`, `192.0.2.0/24` verified in Ze RIB with LP 120 + `no-export` and suppressed toward BIRD) |
| `show policy list/chain/test` per-rule traces and split groups, plus `doctor-policy-next-into-default-deny` | Unit + UI functional tests | `TestDoctorWarnsLastRuleNextIntoDefaultDeny`, `internal/component/cmd/show/show_policy_test.go`, `test/ui/policy-statement-show-test.ci` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope items in `## Task` and `## Acceptance Criteria` are implemented. Post-release named sets, route-server defaults, and live circular trace buffer were explicitly out of scope per Known Limitations. | `plan/post-release/features/spec-pol-0-umbrella.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/policy-composable-statement-rules-be5392dd-6e3a-4a01-8dd0-29238f4a2442.md` (427 reviewable files across all 7 `Spec-work` commits, `verdict=clean`) |
| `./le spec review check` | `review_gate: OK` (clean, hashes match) |
| Rounds | 4 (Run 1: 3 BLOCKERs + 2 ISSUEs fixed; Run 2 independent `ze-read`: 1 BLOCKER + 2 ISSUEs fixed in `62df565dfb`; Run 3 independent `ze-read`: CLEAN 0 BLOCKER / 0 ISSUE / 0 NOTE; Run 4 independent `ze-read` over `5fa7a797fe` `frr.conf` fix: CLEAN 0 BLOCKER / 0 ISSUE / 0 NOTE) |
| Reviewer lenses used | Run 1 (`ze-work`): Lens 1 (logic, wiring, removed-behavior, 7-question `ze-go-style.md` pass), Lens 2 (security, edge cases, guard audit, allocation & hot-path perf), Lens 3 (RFC compliance, interop/goal validation, `## Design documents`), plus `/ze-review-spec`; Runs 2–4 (fresh independent `ze-read` agents): full `/ze-review` + `/ze-review-spec` + style pass over each fix set |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | BLOCKER | `bgp-policy-statement-multi-range-frr` interop checker used removed positional `show bgp rib prefix ... \| json` command and flat `"local-preference": 200` match instead of `enrichRouteMapFromEntry`/`attrWithFlags`'s nested `{"value": 200}` JSON; `checkers.go` duplicated `opFRRSession`/`opBIRDSession` | `internal/le/interoplab/bgp/check_extras.go` (`scenarioExtras`), `internal/le/interoplab/bgp/checkers.go` (`scenarioOperations`) | Replaced with `zeCommand("show bgp rib \| received \| prefix ...")` in Run 1 (further tightened in #7) and deduplicated `scenarioOperations` |
| 2 | BLOCKER | Unmigrated reload `.ci` still configured retired `policy { match DENY { reject-asn DENY-LIST; } }`, which fails startup after Phase 6 retired `match` | `test/reload/bgp-policy-final-reload.ci` | Migrated to `statement DENY` (polarity corrected in #6) and updated header comment to `Final deny` |
| 3 | ISSUE | `./le repo check` flagged `strconv.ParseUint(..., 10, 32)` in `parseBoundedUint32` as an unlisted 32-bit number parse | `internal/component/bgp/policychain/statement_ops.go` (`parseBoundedUint32`) | Added `1 internal/component/bgp/policychain/statement_ops.go` with justification comment to `internal/le/repo/numberparse-allowlist.txt` |
| 4 | ISSUE | `./le doc check all` flagged 7 stale `<!-- source: ... -->` anchors and 1 stale prose reference across 3 docs touched by this spec | `docs/architecture/bgp/filter-path-asn.md`, `docs/architecture/core-design.md`, `docs/guide/plugins.md` | Updated all 7 anchors (`statementLists`, `compileBGPStatement`, `runStatementMember`, `runStatementPerPrefix`, `runStatementDirect`, `registerStatementType`, `matchesASPathText`) and `plugins.md` prose |
| 5 | BLOCKER | `TestExportPolicyReloadScenarioConfig` panicked on nil `entries[exportPolicyReloadKeepPrefix]` after Phase 6 migrated `bgp-export-policy-reload-readvertise-frr/{ze.conf,ze-reload.conf}` from `prefix-list` (`action`) + `modify EXPORT-ATTRS` to `statement EXPORT-PREFIX` + `statement EXPORT-ATTRS` | `internal/le/interoplab/bgp/check_export_policy_reload_test.go` (`TestExportPolicyReloadScenarioConfig`), `internal/le/interoplab/bgp/check_export_policy_reload.go`, `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/{ze.conf,ze-reload.conf}` | Updated test (inlined directly in `TestExportPolicyReloadScenarioConfig` in Run 2 for 0 `./le test weakened check` findings) to verify named `prefix-list EXPORT-ALLOW`, `statement EXPORT-PREFIX`, `statement EXPORT-ATTRS`, peer export chain `[EXPORT-PREFIX EXPORT-ATTRS next-hop:self]` + `final accept`, and both peer `update` blocks; updated stale comments in `ze.conf`, `ze-reload.conf`, and `check_export_policy_reload.go` |
| 6 | BLOCKER | Run 1 migration of `statement DENY` in `test/reload/bgp-policy-final-reload.ci:99` inverted `reject-asn` polarity (`conditionCheck` in `internal/component/bgp/plugins/filter_path_asn/condition.go` returns `true` for clean routes and `false` for routes carrying ASN `65010`) | `test/reload/bgp-policy-final-reload.ci` | Changed `statement DENY` to `rule allow-clean { when { reject-asn DENY-LIST; } action continue; } default deny;` |
| 7 | ISSUE | `bgp-policy-statement-multi-range-frr` checker used prefix-substring `\| prefix` instead of exact CIDR `\| exact`, left `"local-preference"` loosely bound, and did not verify `192.0.2.0/24` entered Ze's RIB with LP `120` and `no-export` before `opBIRDRouteAbsent` | `internal/le/interoplab/bgp/check_extras.go` (`scenarioExtras`) | Switched to `show bgp rib \| received \| exact <prefix> \| json compact` matching exact compact `"local-preference"` objects and added a pre-absence Ze RIB check for `192.0.2.0/24` (LP `120` + `"community":{"optional":true,"partial":false,"transitive":true,"value":["no-export"]}`) |
| 8 | ISSUE | Residual stale symbol names and retired syntax (`matchLists`, `match`, `prefix-list` `action accept\|reject`, `compileStatement`) remained in prose of two Run 1 docs, and closure notes cited `formatLocalPref` / `statement_group.go -- runStatementPerPrefix` | `docs/architecture/bgp/filter-path-asn.md`, `docs/architecture/core-design.md`, `plan/release/fixes/spec-policy-composable-statement-rules.md` | Updated prose to `statementLists`, `statement`, pure-data `prefix-list`, and `compileBGPStatement` (without touching `## Design decisions` rows), and corrected closure log citations to `enrichRouteMapFromEntry`/`attrWithFlags` and `statement.go -- runStatementMember, runStatementPerPrefix` (`62df565dfb`) |
| 9 | BLOCKER | In `bgp-policy-statement-multi-range-frr/frr.conf`, tagging `set community no-export` on `redistribute static` caused FRR itself to withhold `192.0.2.0/24` from eBGP peer Ze (surfaced by tightened #7 check) | `test/interop/scenarios/bgp-policy-statement-multi-range-frr/frr.conf` | Moved `set community no-export` to `neighbor 172.30.0.2 route-map RM-TO-ZE out` (`5fa7a797fe`); verified by Run 4 `ze-read` (CLEAN) and live FRR/Ze/BIRD interop run (`pass (22s)`) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/policy/{statement.go,statement_fields.go,match_prefix.go,statement_test.go,statement_wiring_test.go,match_prefix_test.go,retired_hint_test.go}` | Yes | `ls -la`: 7 files present (17780, 6219, 7494, 35133, 5268, 11325, 2666 bytes) |
| `internal/component/bgp/policychain/{statement.go,statement_ops.go,statement_group.go,match_prefix.go,statement_test.go,statement_wiring_test.go,statement_group_test.go,match_prefix_test.go,rfc4271_statement_modify_test.go,rfc7999_statement_match_test.go}` | Yes | `ls -la`: 10 files present (31267, 27943, 26651, 2792, 44214, 4814, 8051, 2622, 10030, 18935 bytes) |
| `internal/component/bgp/config/{statement_checks.go,statement_validation_test.go}` | Yes | `ls -la`: 2 files present (12028, 15630 bytes) |
| `internal/component/bgp/plugins/filter_prefix/pure_data_wiring_test.go` | Yes | `ls -la`: 5209 bytes |
| `internal/component/bgp/reactor/{statement_split_test.go,statement_export_guards_test.go}` | Yes | `ls -la`: 2 files present (22350, 12594 bytes) |
| `internal/component/cmd/show/show_policy_test.go`, `internal/component/plugin/all/policy_statement_test.go`, `internal/plugins/redistribute/statement_test.go` | Yes | `ls -la`: 3 files present (2825, 5516, 4971 bytes) |
| `test/parse/policy-statement.ci`, `test/plugin/policy-statement-{per-range-localpref,composition-chain,locrib-and-redistribute}.ci`, `test/reload/policy-statement-reload.ci`, `test/ui/policy-statement-show-test.ci` | Yes | `ls -la`: all 6 `.ci` files present (5326, 4237, 4999, 6687, 8444, 5123 bytes) |
| `test/interop/scenarios/bgp-policy-statement-multi-range-frr/{ze.conf,frr.conf,bird.conf}` | Yes | `ls -la`: all 3 scenario configs present (2579, 691, 185 bytes) |
| `website/changes/fragments/policy-composable-statement-rules.md` | Yes | Written in `/ze-close` with `spec: policy-composable-statement-rules`, `topic: BGP`, `feature: route-policy`, and all 6 required headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Per-range `local-preference` + community + `default deny` on one BGP peer | Verified in `test/plugin/policy-statement-per-range-localpref.ci` (read in full) and `internal/component/bgp/policychain/statement.go` (`runStatementMember`) |
| AC-2 | Packed multi-prefix BGP UPDATE splits into distinct attribute groups + `deniedPayload` | Verified in `internal/component/bgp/policychain/statement.go` (`runStatementPerPrefix`), `internal/component/bgp/policychain/statement_group.go` (`RunGrouped`), and `internal/component/bgp/reactor/statement_split_test.go` (`TestReactorMultiPrefixUpdateSplitsByRuleOutcome`) |
| AC-3 | Global `deny` + group `next` + multiple peer `accept` statements + `final deny` | Verified in `test/plugin/policy-statement-composition-chain.ci` (read in full) + `internal/component/policy/statement_wiring_test.go` (`TestStatementRuleActionsAcceptDenyNextContinue`) |
| AC-4 | `next` stays inside statement; `continue` skips remaining rules and `default` to next statement | Verified in `internal/component/bgp/policychain/statement_test.go` (`TestStatementOverlayVisibilityAcrossNextAndContinue`) + `internal/component/policy/statement.go` (`evalStatement`) |
| AC-5 | Last-rule `next` walks into `default` (`continue`/`accept`/`deny`) + `doctor-policy-next-into-default-deny` | Verified in `internal/component/policy/statement_test.go` (`TestStatementLastRuleNextVsContinueAcrossDefaults`, `TestDoctorWarnsLastRuleNextIntoDefaultDeny`) + `internal/component/policy/doctor.go` |
| AC-6 | Named `prefix-list` entries allow `/0..7` and `/25..32` on `0.0.0.0/0`; exact-match default | Verified in `internal/component/bgp/plugins/filter_prefix/{config.go,match.go}` + `pure_data_wiring_test.go` (`TestPrefixListExactDefaultAndMultiRangeOnSameBase`) |
| AC-7 | Inline `when { prefix <cidr> { ge; le; } }` works identically on BGP and Loc-RIB/redistribute | Verified in `internal/component/policy/match_prefix.go`, `internal/component/bgp/policychain/match_prefix.go`, and `statement_wiring_test.go` (`TestStatementInlinePrefixConditionBGPAndLocRIB`) |
| AC-8 | Immediate `action accept` still runs trailing `next-hop:auto`, `NO_EXPORT`, `LLGR_STALE`, and eBGP `LOCAL_PREF` strip | Verified in `internal/component/bgp/policychain/chain.go` (post-accept `AutoDefault` & `JudgeFinal`) + `internal/component/bgp/reactor/statement_export_guards_test.go` (`TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards`) |
| AC-9 | Redistributed connected route traverses full BGP destination export chain | Verified in `test/plugin/policy-statement-locrib-and-redistribute.ci` (read in full) + `internal/plugins/redistribute/statement_test.go` |
| AC-10 | Static field checking refuses mis-attached fields and import-chain egress next-hop modes | Verified in `internal/component/policy/statement_fields.go`, `internal/component/bgp/config/statement_checks.go`, and `internal/component/policy/statement_test.go` (`TestStatementAttachmentFieldValidation`) |
| AC-11 | `show policy test` reports per-rule trace entries and multi-prefix split groups | Verified in `internal/component/bgp/reactor/policy_dryrun_library.go`, `internal/component/bgp/plugins/cmd/policy/handler.go`, and `test/ui/policy-statement-show-test.ci` (read in full) |
| AC-12 | External `<plugin>:<filter>` RPC members work alongside statements with overlay visibility | Verified in `internal/component/bgp/policychain/external.go` + `internal/component/bgp/policychain/statement_test.go` |
| AC-13 | Non-`ze_bgp` build compiles cleanly with zero BGP imports in `internal/component/policy` | Verified via source inspection of `internal/component/policy/*.go` (zero `bgp` imports) and `internal/component/plugin/all/policy_statement_test.go` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| BGP peer config with `policy { statement }` (per-range LP + `action accept` + `final deny`) | `test/plugin/policy-statement-per-range-localpref.ci` | Yes — file read in full; configures `ISP1-IN` statement and asserts `LOCAL_PREF` 200, 150 + community `65001:100`, and denial of unmatched prefix |
| Chained statements across `bgp` -> `group` -> `peer` using `deny`, `next`, `continue`, `accept` | `test/plugin/policy-statement-composition-chain.ci` | Yes — file read in full; asserts global `SAFETY-IN` drop, group `TAG-UPSTREAM` community preservation, multi-statement allow composition, and `final deny` |
| Loc-RIB and `redistribute` config naming a `statement` | `test/plugin/policy-statement-locrib-and-redistribute.ci` | Yes — file read in full; asserts per-range `distance`/`tag` on Loc-RIB and redistributed route traversing BGP export chain |
| Live statement reload reconciliation without session bounce | `test/reload/policy-statement-reload.ci` | Yes — file read in full; commits statement edit and asserts updated route attributes with unchanged session uptime |
| `show policy test` on a peer carrying a multi-rule `statement` | `test/ui/policy-statement-show-test.ci` | Yes — file read in full; runs `show policy list`, `show policy chain`, and `show policy test` and asserts per-rule trace output |
| Parse validation of `statement`, pure-data `prefix-list`, inline `prefix`, and invalid `ge`/`le` / mis-attached field refusals | `test/parse/policy-statement.ci` | Yes — file read in full; exercises both valid configs and refusal cases |
| FRR multi-range interop scenario | `test/interop/scenarios/bgp-policy-statement-multi-range-frr/` | Yes — `INTEROP_SCENARIO=bgp-policy-statement-multi-range-frr ./le test integration interop` PASS (`22s` on `claude` at `5fa7a797fe`: `1 passed, 0 failed`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `internal/component/bgp/policychain/statement_test.go` (`TestStatementOverlayVisibilityAcrossNextAndContinue`) proves overlays expose modified communities/attributes across `next` and `continue` |
| A-2 | confirmed | Thomas approved Choice C-3(a) on 2026-12-04 (`5c5a4444f8`); `policy { match }` and standalone `bgp-filter-modify` retired with hints (`TestRetiredMatchAndModifyHintStatement`) |
| A-3 | confirmed | `internal/component/bgp/reactor/statement_export_guards_test.go` (`TestExportImmediateAcceptStillRunsAutoNextHopAndRFCGuards`) proves trailing `next-hop:auto`, `NO_EXPORT`, `LLGR_STALE`, and eBGP `LOCAL_PREF` strip execute after `DecisionAccept` |
| A-4 | confirmed | 85 migrated test units approved by independent `ze-test-judge`; all 15 affected `standards/rfc/discrimination/**/*.json` files freshly recorded and verified by `./le rfc check` (0 discrimination violations on touched stems) |
| A-5 | confirmed | `internal/component/policy/*.go` has zero imports of `internal/component/bgp/`; BGP-only `when`/`set` leaves augment from `ze_bgp`-gated packages |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Features (`features/route-policy.md`, `features/plugins.md`) | Read both files in full; `features/plugins.md` updated in `ce33b20113` removing `bgp-filter-modify`, `features/route-policy.md` accurate | Yes |
| Config syntax & guides (`docs/guide/{bgp-policy,route-policy,redistribution,bgp-peering,configuration,command-reference,plugins,status}.md`, `docs/config-reference.md`, `docs/architecture/config/syntax.md`, `docs/comparison.md`, `docs/plugin-overview.md`, `docs/features/plugins.md`) | Updated in `ce33b20113`; stale anchors in `docs/guide/plugins.md` repaired in `62df565dfb` (`registerStatementType`, `matchesASPathText`) | Yes |
| Architecture (`docs/architecture/core-design.md`, `docs/architecture/bgp/filter-path-asn.md`, `docs/architecture/rib/unified-locrib.md`) | Updated in `ce33b20113`; stale anchors & prose in `core-design.md` and `filter-path-asn.md` repaired in `62df565dfb`; `./le doc check all` clean on all 3 pages | Yes |
| API / RPC / Plugin SDK / Wire format / Route metadata / Prometheus counters (Checklist #4, #7, #8, #13, #14: No) | `git show --stat` across all 7 `Spec-work` commits confirms zero edits to `pkg/plugin/rpc/`, `pkg/plugin/sdk/`, wire encoders, route metadata keys, or Prometheus counter names | Yes |
| RFC summaries / compliance (Checklist #9: No new RFC requirement) | Existing RFC 4271/1997/7999/8212/8893/9234/9494 requirements preserved; all 15 affected discrimination JSON files refreshed in `ce33b20113` and verified clean by `./le rfc check` | Yes |
| Test infrastructure (Checklist #10: No) | Only registered new scenario `bgp-policy-statement-multi-range-frr` in existing `internal/le/interoplab/bgp/{checkers.go,check_extras.go}` | Yes |
| Source anchors (Checklist #16: Yes) | `./le doc check all` verified 0 stale anchors remaining across all docs touched by this spec | Yes |
| Examples & netlab (Checklist #17: Yes) | `rg` across `examples/quickstart/`, `contrib/netlab/ze/ze.j2`, and `internal/exabgp/migration/migrate.go` confirms zero retired `match`/`modify`/`final reject` references | Yes |
