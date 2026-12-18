# Spec: Routing-Table Static Blocks, Local Static Routes, and Standalone Fwmark Routing Rules

| Field | Value |
|-------|-------|
| Status | design |
| Scope | plugin \| config \| cli |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | New post-release capability enabling routing packets based on existing firewall/custom marks and delivering them locally via `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }` (minimum requirements 2 and 3 of 3 under `spec-tproxy-intercept-0-umbrella.md`), while keeping single-table top-level `static { route ... }` simple and schema-identical via YANG `grouping` + `uses` + `augment` |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Transparent-proxy gateways route TPROXY-marked packets locally and non-intercepted transit packets into a separate routing table using two Linux policy-routing primitives:

1. Standalone kernel routing rules matching an existing firewall mark (`ip rule add priority 200 fwmark 0x1 lookup 100`, plus an equivalent rule for transit mark `0x10` into a named table until VRF support lands).
2. A local-delivery static route inside that named routing table (`ip route add local 0.0.0.0/0 dev lo table 100`, and IPv6 `local ::/0 dev lo table 100`) so the Linux IP stack delivers packets carrying external destination addresses directly to local `IP_TRANSPARENT` sockets bound on `lo`.

Today Ze has three coupled gaps in this area:

- **Single-table ergonomics and per-table nesting:** Today `ze-routing-table-conf.yang` wraps `list table` inside `container routing-table` (`routing-table { table tproxy { id 100; } }`) and `ze-static-conf.yang` forces EVERY operator — even one who only wants normal main-table routes — to wrap routes in `static { table default { route ... } }`. Users who do not use multiple routing tables should not have to know or type the name of Linux's default routing table (`main` / `254`), and users who do use multiple routing tables should place per-table static routes directly inside `routing-table <name> { id 100; static { route ... } }`, keeping both `static` blocks guaranteed identical via a single YANG `grouping` + `uses` + `augment`.
- **`static` has no `local` route action:** `internal/plugins/static` (`ze-static-conf.yang`, `backend_linux.go`) installs direct netlink routes (`RTPROT_STATIC`) into named routing tables, but its `action` choice offers only `forward` (`RTN_UNICAST`), `blackhole` (`RTN_BLACKHOLE`), and `reject` (`RTN_UNREACHABLE`/`RTN_PROHIBIT`). It has no `local` (`RTN_LOCAL`) action targeting an interface such as `lo`.
- **`policy route` cannot match existing marks without rewriting them:** `internal/plugins/policyroute` couples every `policy route` rule to an nftables mangle chain that allocates its own internal mark from `0x50000`–`0x5FFFF` (`translate.go`, `markBase`/`markLimit`) and installs a kernel `ip rule` at auto-allocated priorities starting at `100` (`priorityBase`). This forces a "match mark -> rewrite mark -> route on rewritten mark" indirection, preventing operators from routing directly on custom firewall marks (`0x1`, `0x10`) at chosen priorities (such as `200`, ahead of a foreign kernel rule at `220`).

This spec delivers all three together:

1. **Implicit default table + unified `routing-table <name> { id <n>; static { ... } }` schema:**
   - Top-level `static { route ... }` belongs implicitly to Linux's normal main table (`RT_TABLE_MAIN`, table `254`) with zero table wrapper, matching the implicit-default rule in `plan/post-release/features/spec-vrf-0-umbrella.md`.
   - `ze-routing-table-conf.yang` declares top-level `list routing-table { key "name"; }` (refusing `default` so top-level `static` remains the one place for main-table routes).
   - `ze-static-conf.yang` defines one reusable `grouping static-routes` (the entire `list route`), uses it in top-level `container static` (beside `uses policy:rib-import-filter`), and augments `/rt:routing-table` with `container static { uses static-routes { augment "route/action" { case local { ... } } } }`. Both blocks stay 100% identical automatically, `routing-table` never imports `static`, and `local` is enforced by the YANG schema itself as legal ONLY inside named routing tables.
2. **`static` `local` route action:** Inside `routing-table <name> { static { route <prefix> { local { interface lo; } } } }`, programs `unix.RTN_LOCAL` with `netlink.SCOPE_HOST` and the interface's `LinkIndex` directly via rtnetlink (`RTPROT_STATIC`), refused on VPP.
3. **Standalone fwmark routing rules:** Match existing `fwmark` (with optional mask), address family (`ipv4`/`ipv6`/`both`), optional `input-interface`/`source`/`destination`, explicit `priority`, and target routing table, programmed directly through `internal/core/iprule` without creating any nftables rule or allocating a new mark.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Component boundaries, module tiers, and backend contracts
  → Decision: Shared Linux `ip rule` netlink helpers live in `internal/core/iprule`; `routingtable` owns the `routing-table` root; `static` augments `routing-table` with `static` without `routingtable` importing `static`.
  → Constraint: Core leaf packages in `internal/core/` never import components or plugins (`docs/architecture/module-tiers.md`).
- [ ] `docs/architecture/config/yang-config-design.md` - YANG `grouping`, `uses`, `augment`, and `uses`-local `augment` (`goyang-uses-augment.patch`)
  → Decision: `ze-static-conf.yang` uses `grouping static-routes`, top-level `uses static-routes`, cross-module `augment "/rt:routing-table"`, and `uses`-local `augment "route/action"` for `case local`.
  → Constraint: `augment` targets only `container`, `list`, `choice`, `case`, `input`, `output`, or `notification` (RFC 7950 Section 7.17); `uses`-local `augment` binds added nodes to the instantiating module's namespace (Section 7.13).
- [ ] `docs/architecture/policyroute/README.md` - Policy-routing ownership and architecture overview
  → Decision: `policyroute` uses `internal/core/iprule` for kernel rule programming and reconcile-on-reload semantics.
- [ ] `docs/architecture/policyroute/policy-routing.md` - Mark range (`0x50000`–`0x5FFFF`), priority ownership, and reconciliation
  → Constraint: Standalone rules must never silently collide with `policy route`'s allocated mark range (`0x50000`–`0x5FFFF`) or auto-assigned priorities (`100+`).
- [ ] `docs/architecture/policyroute/netlink-int-field-truncation.md` - Netlink `uint32` mark/priority/table truncation hazards on 64-bit/32-bit platforms
  → Constraint: Validate numeric bounds for `priority`, `mark`, `mask`, and `table` before passing through `vishvananda/netlink` `Rule` fields (`int` fields in netlink structs).
- [ ] `docs/architecture/static-routes.md` - Direct netlink named-table static routes vs Loc-RIB main-table routes
  → Decision: Top-level `static` routes enter Loc-RIB (main table `254`); `routing-table <name> { static { ... } }` routes bypass Loc-RIB and program directly via netlink (`RTPROT_STATIC`).
  → Constraint: `local` routes MUST exist ONLY under `routing-table <name> { static { ... } }` so an operator cannot accidentally install `local 0.0.0.0/0` in `main` and hijack all transit traffic.
- [ ] `docs/guide/policy-routing.md` - Operator workflow and CLI inspection for policy routing
- [ ] `docs/guide/static-routes.md` - Operator syntax for static routes and named tables
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - Implicit default VRF / table `254` convention and `vrf <name> { static { ... } }` symmetry

**Key insights:**
- `internal/plugins/static/register.go` ALREADY declares `ConfigReads: []string{bfdapi.ConfigRoot, routingtable.ConfigRoot, iface.ConfigRoot}`, so the `static` plugin already receives the `routing-table` configuration section at startup and on every reload. The only lifecycle addition needed is ensuring `static` auto-loads when a `routing-table` entry carries a `static` child container even if no top-level `static` block is configured.
- Defining `grouping static-routes` once in `ze-static-conf.yang` and placing `container static { uses static-routes { augment "route/action" { case local { ... } } } }` inside `augment "/rt:routing-table"` guarantees zero schema drift between top-level `static` and `routing-table <name> { static }`, avoids any circular import (`routingtable` stays decoupled from `static`), and enforces the "no `local` route in main table" safety rule at schema and CLI-completion time.
- Because Ze has not shipped its first release yet (`ai/META-DECISIONS.md`), the old `static { table <name> { ... } }` and `routing-table { table <name> { ... } }` wrappers are retired cleanly with no legacy compatibility alias, and existing in-repo configs/tests/docs are updated directly in the same spec.
- `internal/core/iprule/iprule_linux.go` (`Mark.Rule()`) currently hardcodes `r.Family = unix.AF_INET`. Extending `Mark` with an explicit `Family` field (defaulting to `AF_INET` when unset for existing callers, plus `AF_INET6`) and optional `IifName`, `Src`, `Dst` selectors reuses one netlink primitive across `policyroute` and standalone routing rules with zero duplicate netlink code.
- `PolicyRouteMarkMin`..`PolicyRouteMarkMax` (`0x50000`–`0x5FFFF`) should be declared once in `internal/core/iprule` as a shared reservation constant so `policyroute` and standalone routing rules validate against the same single source of truth.
- On Linux, `ip route add local 0.0.0.0/0 dev lo table 100` sets `Type: unix.RTN_LOCAL`, `Scope: netlink.SCOPE_HOST`, `Table: 100`, `LinkIndex: lo.Attrs().Index`, `Protocol: unix.RTPROT_STATIC`, and `Dst: 0.0.0.0/0`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/iprule/iprule.go` - Defines `Mark` struct (`Priority`, `Mark`, `Mask`, `Table`) and backend interface (`Add`, `Del`, `List`).
- [ ] `internal/core/iprule/iprule_linux.go` - Implements `Mark.Rule()` (hardcoding `unix.AF_INET`), `Add`, `Del`, and `List` via `vishvananda/netlink`.
- [ ] `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` - Declares `container routing-table { list table { key "name"; leaf name; leaf id; } }`, treating `default` as built-in table 0 (`RT_TABLE_MAIN` `254`).
- [ ] `internal/plugins/routingtable/README.md` - Confirms `routing-table` owns the name-to-ID registry and `ze-routing-table-conf`.
- [ ] `internal/plugins/policyroute/translate.go` - Allocates sequential marks from `0x50000` (`markBase`) and priorities from `100` (`priorityBase`) for `policy route` entries, emitting both nftables rules and `iprule.Mark` entries.
- [ ] `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` - Declares `policy route` list augmenting `policy`.
- [ ] `internal/plugins/static/yang/ze-static-conf.yang` - Declares `container static { uses policy:rib-import-filter; list table { key "name"; list route { ... } } }` with `action` choice (`forward`, `discard`/`blackhole`, `unreachable`/`reject`).
- [ ] `internal/plugins/static/register.go` - Registers `ConfigRoots: ["static"]` and `ConfigReads: ["bfd", "routing-table", "interface"]`.
- [ ] `internal/plugins/static/backend_linux.go` - Programs named-table static routes directly into Linux kernel via netlink (`RTPROT_STATIC`), handling `forward`, `blackhole`, and `reject`.

**Behavior to preserve:**
- Existing `policy route` rules keep their exact nftables lowering, `0x50000`–`0x5FFFF` mark allocation, `100+` priority allocation, and rollback/reconciliation semantics.
- Top-level static routes keep Loc-RIB arbitration, `rib distance static`, `filter import`, ECMP weights, BFD tracking, and redistribution behavior.
- Named-table static routes keep direct netlink `RTPROT_STATIC` programming (bypassing Loc-RIB and redistribution).
- Existing callers of `internal/core/iprule` (including `policyroute` and the IKE engine's source-guard rules) keep identical IPv4 behavior when `Family` is zero/unset.

**Behavior to change:**
- Flatten `routing-table` from `container routing-table { list table ... }` to top-level `list routing-table { key "name"; }` so operators write `routing-table <name> { id 100; static { ... } }`.
- Refactor `ze-static-conf.yang` to define `grouping static-routes`, place `uses static-routes` directly under top-level `container static` (removing the `table default` wrapper), and `augment "/rt:routing-table"` with `container static` using `static-routes` plus `uses`-local `augment "route/action"` adding `case local { container local { leaf interface; } }`.
- Update `internal/plugins/static` to parse top-level `static` (implicit main table `254`) and `routing-table/<name>/static` (named tables) through one shared parser, auto-load `static` when any `routing-table` carries `static`, program `unix.RTN_LOCAL` routes in named tables on Linux, and refuse `local` routes on VPP.
- Update all in-repo configs, `.ci` fixtures, and docs from `static { table default { ... } }` / `routing-table { table <name> { ... } }` to the new syntax.
- Extend `internal/core/iprule` with IPv6 family support, optional `IifName`/`Src`/`Dst` selectors, and shared `PolicyRouteMarkMin`/`PolicyRouteMarkMax` constants.
- Add standalone mark-based routing rules (configuration YANG, validator, make-before-break netlink reconciler, rollback, shutdown cleanup, VPP refusal, and `show` command) that match existing kernel fwmarks without touching nftables.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| YANG `grouping` + `uses` + `augment` (including `uses`-local `augment`) | `docs/architecture/config/yang-config-design.md` (`goyang-uses-augment.patch`) | Shares reusable schema blocks across modules and attaches child config onto another module's list without reverse imports | Uses directly: `ze-static-conf.yang` defines `grouping static-routes`, uses it at top level, and augments `/rt:routing-table` with `uses static-routes` + `case local` |
| Named routing-table registry | `internal/plugins/routingtable/`, `internal/core/routingtable/` | Maps operator table names to kernel table IDs (built-in `default` -> table `0` / `RT_TABLE_MAIN`) | Extends: flattens `routing-table` to top-level list `routing-table <name> { id <n>; ... }` while keeping `default` implicit and refused as an explicit entry |
| Static route plugin & `ConfigReads` | `internal/plugins/static/` (`register.go`, `backend_linux.go`) | Already reads `routing-table` via `ConfigReads`; programs main-table routes to Loc-RIB and named-table routes directly via netlink | Extends: shares one route parser for top-level `static` and `routing-table/<name>/static`, adds auto-load when `routing-table/*/static` is present, and adds `RTN_LOCAL` programming |
| Kernel `ip rule` wrapper | `internal/core/iprule/iprule.go`, `iprule_linux.go` (`Mark`, `Mark.Rule`) | Adds, deletes, and lists Linux IPv4 fwmark `ip rule` entries via netlink | Extends: adds `Family` (`AF_INET`/`AF_INET6`), optional `IifName`/`Src`/`Dst`, and shared `PolicyRouteMarkMin`/`Max` constants |
| Policy-routing plugin | `internal/plugins/policyroute/` (`translate.go`, reconciler) | Translates `policy route` into nftables mark-setting rules plus kernel `ip rule` entries | Extends: standalone routing rules program `ip rule` directly without emitting nftables rules or allocating marks |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | `internal/core/iprule` | "a package with no config lifecycle and no registry side effect is core (`internal/core/`)" | agrees | Keeps `internal/core/iprule` dependency-free (`net/netip`, `golang.org/x/sys/unix`, `netlink`) |
| `docs/architecture/config/yang-config-design.md` | Key Principle & Module Loading | `internal/plugins/static`, `internal/plugins/routingtable` | "A uses statement can hold several augment statements... Each configuration node has one owner... import its owning module and use augment" | agrees | `ze-static-conf.yang` imports `ze-routing-table-conf` and uses `augment "/rt:routing-table"` + `uses static-routes` with `uses`-local `augment "route/action"` |
| `docs/architecture/policyroute/policy-routing.md` | Mark and priority allocation | `internal/plugins/policyroute` | "policy route allocates marks in 0x50000..0x5FFFF and priorities from 100" | agrees | Refuses standalone rules whose mark overlaps `0x50000..0x5FFFF` or whose priority collides with an active `policy route` priority |
| `docs/architecture/policyroute/netlink-int-field-truncation.md` | Integer bounds | `internal/core/iprule` | "Netlink Rule fields using Go int must be range-validated against platform bounds" | agrees | Enforces explicit YANG and Go bounds on `priority` (`1..32765`), `mark`/`mask` (`uint32`), and `table` |
| `docs/architecture/static-routes.md` | Named-table routes | `internal/plugins/static` | "A static route enters Loc-RIB only when it is in the MAIN table; named-table routes are programmed directly via netlink" | agrees | Top-level `static` feeds Loc-RIB (main table `254`); `routing-table <name> { static }` programs directly via netlink and is the only place `case local` exists |

## Data Flow (MANDATORY)

### Entry Point
- **Single-table static routes (implicit default/main table `254`):** Top-level `static { route <prefix> { next { ... } | blackhole | reject } }` (plus optional `filter { import { ... } }`). No table name written anywhere.
- **Named-table static routes (including `local` delivery):** `routing-table <name> { id <n>; static { route <prefix> { next { ... } | blackhole | reject | local { interface lo; } } } }`.
- **Standalone fwmark routing rules:** Configured under the chosen YANG placement (see Choices for Thomas: `policy routing-rule <name>` with `priority`, `family`, `mark`, optional `mark-mask`, optional `input-interface`/`source`/`destination`, `table <name>`; OR `routing-table <name> { rule <rule-name> { priority ...; mark ...; } }`).

### Transformation Path
1. **Schema compilation & parsing:**
   - `ze-routing-table-conf.yang` declares `list routing-table { key "name"; leaf name; leaf id; }`.
   - `ze-static-conf.yang` defines `grouping static-routes`, places `uses static-routes;` inside top-level `container static`, and writes `augment "/rt:routing-table" { container static { uses static-routes { augment "route/action" { case local { container local { leaf interface { type string; mandatory true; } } } } } } }`.
   - Single-table users see only top-level `static { route ... }` (never `local`, never `table default`). Multi-table users see `routing-table <name> { id <n>; static { route ... } }` with the exact same route grammar plus `local { interface ...; }`.
2. **Plugin auto-loading and delivery:**
   - `routingtable` owns `ConfigRoots: ["routing-table"]` and validates table names (`default` refused) and table IDs (`1..252 | 256..4294967295`, excluding `ZeTableRanges`).
   - `static` owns `ConfigRoots: ["static"]` plus auto-load trigger when any `routing-table` entry carries a `static` child container, and already receives `routing-table` via `ConfigReads: ["bfd", "routing-table", "interface"]`.
   - One shared route parser in `internal/plugins/static` parses top-level `static` routes into table `default` (Loc-RIB / main table `254`) and each `routing-table/<name>/static` block into named table `<name>` (direct netlink `RTPROT_STATIC`).
3. **Validation (Verify phase):**
   - `static` verifies all route prefixes, next-hops, BFD profiles, and interfaces via the shared parser; for `local` routes inside `routing-table <name> { static }`, verifies `interface` is non-empty (and refuses `local` routes under VPP with an `opererr` fix).
   - Standalone routing rules verify: `priority` in `1..32765`; no two configured rules share `(family, priority)`; `priority` does not collide with any active `policy route` rule's priority; if `mark` is configured, `(mark & mask)` is non-zero and does not overlap `iprule.PolicyRouteMarkMin..PolicyRouteMarkMax` (`0x50000..0x5FFFF`); target `table` resolves to a configured `routing-table` entry (or the built-in default table when explicitly referenced); `source`/`destination` match the declared `family`; under VPP data plane, verify fails cleanly with an `opererr` refusal.
4. **Apply phase (Linux netlink):**
   - `static` installs top-level routes into Loc-RIB as before, and for each `routing-table <name> { static }` `local` route builds `netlink.Route{Type: unix.RTN_LOCAL, Scope: netlink.SCOPE_HOST, Table: tableID, LinkIndex: ifaceIndex, Dst: prefix, Protocol: unix.RTPROT_STATIC}` and installs/replaces via `RouteReplace` (deleting on removal/rollback/shutdown via existing `static` diff/sweep).
   - Standalone routing rules compute a make-before-break diff against the plugin's previously installed `iprule.Mark` set: add new/changed rules first, then remove obsolete rules, leaving foreign kernel rules (such as priority `0`, `220`, `32766`, `32767`) untouched. On rollback, restore the previous set. On clean daemon shutdown, remove only rules owned by this plugin.
5. **Operational inspection:**
   - `show static` displays both default-table routes and `routing-table <name>` routes (including `local` routes with their target `table` and `interface`).
   - Standalone routing rule `show` verb renders configured vs kernel-installed rules (`name`, `priority`, `family`, `mark/mask`, `iif`, `table`, `installed`) through `ApplyPipes`/`ProcessPipes`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `ze-static-conf.yang` ↔ `ze-routing-table-conf.yang` | Compile-time YANG `import` + `augment "/rt:routing-table"` + `uses static-routes` | No |
| Config YANG ↔ `routingtable` + `static` + `policyroute` plugins | Config transaction (`verify`/`apply`/`rollback`) over `sdk.ConfigTx` + `ConfigReads` | No |
| Plugin ↔ `internal/core/iprule` ↔ Linux netlink | `vishvananda/netlink` `RuleAdd`/`RuleDel`/`RuleList` | No |
| `static` plugin ↔ Linux netlink | `vishvananda/netlink` `RouteReplace`/`RouteDel` (`RTN_LOCAL`) | No |
| Owning plugins ↔ VPP data plane | Verify handlers in `policyroute` and `static` reject Linux-only standalone `ip rule` and `local` static routes under VPP | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/core/iprule/`, `internal/plugins/policyroute/`, `internal/plugins/static/`, `internal/plugins/routingtable/`, `test/`, and `docs/` for `iprule.Mark`, `RuleAdd`, `RTN_LOCAL`, `routing-table`, and `static` `table` blocks. Positive controls: `iprule.Mark.Rule()` in `internal/core/iprule/iprule_linux.go`, `installRoute` in `internal/plugins/static/backend_linux.go`, and `ze-static-conf.yang` (`list table`). No BGP or external IPC wire formats change; changes are YANG config-tree restructuring (`routing-table <name> { static }`, top-level `static { route }`), additive `local` route action, standalone routing rules, and standard Linux rtnetlink `RTM_NEWRULE`/`RTM_NEWROUTE` messages.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Config tree (`routing-table`, `static`) | writer / reader | `internal/plugins/routingtable/yang/ze-routing-table-conf.yang`, `internal/plugins/static/yang/ze-static-conf.yang`, `internal/plugins/static/`, `internal/plugins/routingtable/`, in-repo `.ci` and docs | Today `static` wraps routes in `list table` and `routing-table` wraps entries in `list table` | Change cleanly (pre-1.0, no compatibility alias): flatten `routing-table <name> { id; static { route ... } }` and top-level `static { route ... }`; update all in-repo fixtures and docs |
| Linux rtnetlink `RTM_NEWRULE`/`RTM_DELRULE` | writer | `internal/core/iprule/iprule_linux.go` (`Mark.Rule`, `Add`, `Del`) | Currently writes `AF_INET` only with `Priority`, `Mark`, `Mask`, `Table` | Extend with `Family` (`AF_INET`/`AF_INET6`) and optional `IifName`/`Src`/`Dst`; zero `Family` defaults to `AF_INET` to preserve existing callers |
| Linux rtnetlink `RTM_NEWRULE`/`RTM_DELRULE` | reader | Linux kernel FIB rules engine (`net/core/fib_rules.c`, outside repo) | Standard Linux ABI | Preserved |
| Linux rtnetlink `RTM_NEWROUTE`/`RTM_DELROUTE` | writer | `internal/plugins/static/backend_linux.go` (`installRoute`, `deleteRoute`) | Currently writes `RTN_UNICAST`, `RTN_BLACKHOLE`, `RTN_UNREACHABLE`, `RTN_PROHIBIT` | Add `unix.RTN_LOCAL` with `netlink.SCOPE_HOST` and `LinkIndex` for named tables |
| Linux rtnetlink `RTM_NEWROUTE`/`RTM_DELROUTE` | reader | Linux kernel FIB table (`net/ipv4/fib_trie.c`, `net/ipv6/ip6_fib.c`, outside repo) | Standard Linux ABI | Preserved |

### Integration Points
- `internal/core/iprule` - Extend `Mark` with `Family`, `IifName`, `Src`, `Dst`; define `PolicyRouteMarkMin`/`PolicyRouteMarkMax` once.
- `internal/plugins/routingtable` - Flatten `ze-routing-table-conf.yang` to top-level `list routing-table { key "name"; }` and update config parsing/registry extraction.
- `internal/plugins/static` - Refactor `ze-static-conf.yang` onto `grouping static-routes` + top-level `uses` + `augment "/rt:routing-table"` with `uses`-local `case local`; parse both top-level `static` and `routing-table/<name>/static` with one shared parser; auto-load `static` when any `routing-table` carries `static`; program `RTN_LOCAL` on Linux; refuse `local` on VPP.
- `internal/plugins/policyroute` - Consume `iprule.PolicyRouteMarkMin`/`Max`; host standalone mark-based routing rules, VPP verify refusal, and registered `show` command (or host per-table rules under `routing-table` depending on C-1).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config -> YANG (`grouping`/`augment`) -> plugin verify/apply -> `internal/core/iprule` / `static` netlink backend |
| No unintended coupling (components stay isolated) | Yes | `ze-static-conf` augments `ze-routing-table-conf` (never reverse); `internal/core/iprule` stays a leaf package; `static` and `policyroute` do not import each other |
| No duplicated functionality (extends existing, does not recreate) | Yes | Single YANG `grouping static-routes` and single Go route parser serve both top-level `static` and `routing-table <name> { static }` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane config transaction only |
| Registration over hardcoding, outbound | Yes | Uses existing plugin YANG, `ConfigRoots`/`ConfigReads`, and `ze:command` registration |
| Registration over hardcoding, inbound | Yes | No core switch hardcodes table names, rule names, or route types outside owning plugins |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Ze's YANG schema compiler and config parser support a top-level `list routing-table { key "name"; }` augmented by another module (`augment "/rt:routing-table"`) with a `uses`-local `augment "route/action"`. | `docs/architecture/config/yang-config-design.md` (`goyang-uses-augment.patch`, `goyang-z-augment-target-kind.patch`), `internal/component/config/testdata/yang-order/order-blocks-conf.yang` | Top-level `list` or `uses`-local `augment` into a `choice` fails YANG compilation or config serialization | Schema-build + config parse/fmt/set-roundtrip unit tests in `internal/plugins/static` and `internal/plugins/routingtable` | unvalidated |
| A-2 | Config auto-loading and claim auditing (`internal/component/config/claims`) admit `static` auto-loading when a config has `routing-table tproxy { id 100; static { ... } }` and NO top-level `static` block. | `internal/plugins/static/register.go` (`ConfigRoots`, `ConfigReads`) and `docs/guide/plugins.md` (list-path config roots) | A config with only `routing-table tproxy { static { ... } }` would not auto-load `static` | Daemon startup `.ci` test with ONLY `routing-table tproxy { id 100; static { ... } }` and no top-level `static` block | unvalidated |
| A-3 | Linux kernel accepts `ip rule add priority 200 fwmark 0x1/0xffffffff lookup 100` for both `AF_INET` and `AF_INET6` via `vishvananda/netlink` without truncation on 64-bit Linux. | `docs/architecture/policyroute/netlink-int-field-truncation.md` and standard Linux FIB rules ABI | Netlink `RuleAdd` fails or installs wrong mark/mask | Netns integration test reading back `netlink.RuleList` for IPv4 and IPv6 | unvalidated |
| A-4 | Linux kernel accepts `RouteReplace` with `Type: unix.RTN_LOCAL`, `Scope: netlink.SCOPE_HOST`, `Table: 100`, `LinkIndex: lo`, `Dst: 0.0.0.0/0` and `::/0`, and routes marked packets to `lo` for local `IP_TRANSPARENT` socket delivery. | Linux `Documentation/networking/tproxy.rst` (`ip route add local 0.0.0.0/0 dev lo table 100`) | `RouteReplace` fails with `EINVAL` or packets do not reach local socket | Netns integration test verifying `ip route show table 100` and local socket delivery | unvalidated |
| A-5 | Deleting `ip rule` on reload/shutdown using exact `(Family, Priority, Mark, Mask, Table)` match never removes unrelated kernel rules such as priority `0`, `220`, `32766`, or `32767`. | `internal/core/iprule/iprule_linux.go` | Reload or shutdown could delete foreign rules or `main`/`local` rules | Netns test verifying a pre-existing rule at priority `220` survives reload and shutdown untouched | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Existing in-repo `.ci` tests, unit tests, and docs still use `static { table default { ... } }` or `routing-table { table <name> { ... } }` | Unit/functional tests fail schema parse after YANG update | Grep all `test/`, `internal/`, and `docs/` for `routing-table` and `static` `table ` and migrate them in the same commit |
| R-2 | A config defines `routing-table tproxy { id 100; static { ... } }` with no top-level `static` block and `static` fails to auto-load | Routes in table `100` are silently absent from kernel | Register the `routing-table/*/static` (or `routing-table` static-presence) auto-load trigger and prove it with a dedicated `.ci` test having NO top-level `static` |
| R-3 | Standalone routing rule uses a mark in `0x50000`–`0x5FFFF` or a priority overlapping `policy route` | Packets matched by `policy route` hit the wrong table or `RuleAdd` conflicts | Validate disjointness against `iprule.PolicyRouteMarkMin..Max` and against active `policy route` priorities during Verify |
| R-4 | Reload removes the old `ip rule` before adding the new one during a table change | Brief packet blackhole during commit | Apply make-before-break diff: add new rules first, then remove old rules |
| R-5 | Top-level `list routing-table` interacts unexpectedly with `ze config fmt` / set-mode / editor `edit routing-table <name>` | Roundtrip or editor completion test fails | Verify hierarchical, `set`, `ze config fmt`, and editor completion roundtrips in Phase 1; fallback to `routing-table { table <name> { id; static { ... } } }` only if top-level list hits a core config-tree constraint (note: `order-blocks-conf.yang` already tests top-level lists) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Existing static-route and routing-table configs would fail to parse if not updated alongside the schema; mis-scoped `ip rule` deletion could disrupt kernel routing rules. Mitigated by schema-level isolation of `local` routes, shared `grouping static-routes`, full fixture sweep, and exact-match `ip rule` deletion. |
| How is it reverted? | Single commit revert restores the prior `ze-routing-table-conf.yang` / `ze-static-conf.yang` layout and removes standalone routing rules and `local` route programming. |
| Who else touches this path? | `internal/core/iprule`, `internal/plugins/routingtable`, `internal/plugins/static`, `internal/plugins/policyroute`, and `plan/post-release/features/spec-vrf-0-umbrella.md`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Top-level `static { route ... }` (no table wrapper) and `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }` (no top-level `static`) | → | YANG `grouping static-routes` + `augment` → `static` auto-load & shared parser → Loc-RIB (main) / `backend_linux.installRoute` (`RTN_LOCAL`, table `100`) | `TestStaticTopLevelAndRoutingTableStaticConfigToNetlink` |
| Standalone fwmark routing rule in config | → | Verify & apply → `iprule.Add` → Linux kernel `ip rule` | `TestStandaloneRoutingRuleConfigToNetlink` |
| `show` command for standalone routing rules | → | Registered CLI handler with `ApplyPipes` | `TestShowStandaloneRoutingRules` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Single-table config writes top-level `static { route 198.51.100.0/24 { next { hop 192.0.2.1; } } }` with NO `routing-table` block and NO `table default` wrapper. | Config validates and installs the route into Loc-RIB / Linux `main` (`254`) identically to today; `local` is NOT offered by completion and is rejected by YANG at top-level `static`. | None — single-table users never see or type a table name, and `local` cannot hijack `main`. |
| AC-2 | Multi-table config writes `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }` (and IPv6 `::/0`) with NO top-level `static` block. | `static` auto-loads, parses `routing-table/tproxy/static` via the exact same schema grouping and route parser as top-level `static`, installs `local default dev lo proto static scope host` in kernel table `100`, removes it cleanly on deletion or shutdown, and never inserts it into Loc-RIB or `main`. | None — verifies schema reuse, auto-loading without top-level `static`, and `RTN_LOCAL` kernel state. |
| AC-3 | Config defines `routing-table tproxy { id 100; ... }` and a standalone routing rule with `priority 200`, `mark 0x1`, targeting `tproxy` (with no `policy route` entry). | Commit installs kernel `ip rule` at priority `200`, `fwmark 0x1`, `lookup 100` with NO nftables chain/rule created and NO mark rewriting; `show` output displays the rule as installed. | None — proves decoupling from nftables auto-mark allocation. |
| AC-4 | Config defines `mark 0x10` with optional `mark-mask 0xff` and `family ipv6` (or `both`) at a chosen priority. | Commit installs matching IPv4 and/or IPv6 kernel `ip rule` entries preserving exact mark, mask, priority, and table ID. | None — IPv4 and IPv6 both verified via `netlink.RuleList`. |
| AC-5 | Invalid inputs: `routing-table default { ... }`; `local` action inside top-level `static`; standalone rule with `priority 0` or `32766`; duplicate `(family, priority)`; mark inside `0x50000..0x5FFFF`; unknown routing table; or VPP data plane active on `local` routes / standalone `ip rule`. | Commit refuses at schema validation or Verify with an `opererr` naming the offending leaf and exact fix; live kernel rules and routes remain unchanged. | None — every unsafe or unsupported case fails closed. |
| AC-6 | Pre-existing foreign kernel rule at priority `220` (`lookup 220`) exists when standalone rule at priority `200` is added, modified, rolled back, and removed on shutdown. | Priority `220` rule remains untouched throughout every lifecycle transition while priority `200` tracks Ze config cleanly. | None — proves foreign-rule safety. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Writes a simple single-table config `static { route 0.0.0.0/0 { next { hop 192.0.2.1; } } }` without knowing any routing-table name | YANG `grouping static-routes` -> `static` -> Loc-RIB -> FIB `main` (`254`) | `test/plugin/static-routes.ci` (updated) |
| 2 | Configures `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }` and standalone rule `priority 200 mark 0x1` targeting `tproxy` and commits | YANG `augment` -> `routingtable` + `static` + routing-rule plugin -> Linux kernel `ip rule` + `ip route table 100` | `test/plugin/routing-rule-and-local-static.ci` |
| 3 | Combines this config with Child 1's firewall `tproxy` + `mark-set 0x1` in a real netns | Packet marked `0x1` matches `ip rule 200` -> table `100` `local 0.0.0.0/0 dev lo` -> local `IP_TRANSPARENT` listener receives packet | `TestTProxyWithStandaloneRuleAndLocalRouteNetns` |
| 4 | Runs `show static` and standalone routing-rule `show` command with `\| json` / `\| table` | CLI -> command handler -> `ApplyPipes` -> structured output | `test/plugin/routing-rule-and-local-static.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestStaticYANGGroupingParityAndLocalScope` | Confirms top-level `static` and `routing-table <name> { static }` share identical `route` children from `grouping static-routes`, while `local` exists ONLY under `routing-table` and `filter import` exists ONLY at top-level `static` | |
| `TestRoutingTableTopLevelListRoundtrip` | Verifies hierarchical parse, `set` parse, `ze config fmt`, and `routing-table default` refusal | |
| `TestStaticSharedParserTopLevelAndNamedTable` | Confirms one parser handles top-level `static` (main/Loc-RIB) and `routing-table <name> { static }` (direct netlink) identically | |
| `TestStaticLocalRouteNetlinkMappingAndVPPRefusal` | Verifies `RTN_LOCAL`, `SCOPE_HOST`, `Table`, `LinkIndex`, `RTPROT_STATIC`, and VPP refusal | |
| `TestIPRuleMarkFamilyAndSelectors` | `iprule.Mark.Rule()` sets `AF_INET`/`AF_INET6`, `Mark`, `Mask`, `Priority`, `Table`, `IifName`, `Src`, `Dst` accurately without int truncation | |
| `TestStandaloneRoutingRuleValidation` | Priority range, duplicate priority, `0x50000..0x5FFFF` overlap, unknown table, family/prefix mismatch, VPP refusal | |
| `TestStandaloneRoutingRuleReconcileDiff` | Make-before-break ordering (adds before deletes), rollback restoration, foreign rule preservation | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `priority` | `1..32765` | `1`, `32765` | `0` | `32766` |
| `mark` | `1..0xFFFFFFFF` (excluding `0x50000..0x5FFFF`) | `0x1`, `0x4FFFF`, `0x60000`, `0xFFFFFFFF` | `0` (when `mark` set) | `0x100000000` |
| `mark-mask` | `1..0xFFFFFFFF` | `0x1`, `0xFFFFFFFF` | `0` | `0x100000000` |
| `routing-table id` | `1..252 \| 256..4294967295` (excluding `ZeTableRanges`) | `1`, `252`, `256` | `0` | `253`, `254`, `255` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `routing-rule-and-local-static` | `test/plugin/routing-rule-and-local-static.ci` | Commits `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }` (with no top-level `static`), standalone fwmark rule at priority `200`, checks `show` commands, reload diff, rollback, and validation refusals | |
| `TestStandaloneRoutingRuleAndLocalRouteNetns` | `internal/plugins/policyroute/routing_rule_linux_test.go` | Real netns proof of IPv4/IPv6 `ip rule` + `RTN_LOCAL` route + preservation of foreign priority `220` rule | |

### Interop Tests (Scope: protocol)
N-A — local Linux FIB rule and static route programming, no wire protocol exchange.

## Subsystems changed
- `internal/core/iprule` - Extend `Mark` for IPv6 and optional selectors (`IifName`, `Src`, `Dst`), and declare shared `PolicyRouteMarkMin`/`PolicyRouteMarkMax`
- `internal/plugins/routingtable` - Flatten `ze-routing-table-conf.yang` to top-level `list routing-table { key "name"; }` and update parser/registry tests
- `internal/plugins/static` - Refactor `ze-static-conf.yang` onto `grouping static-routes` + top-level `static` + `augment "/rt:routing-table"` with `uses`-local `case local`; parse both top-level and per-table `static` through one shared parser; auto-load when any `routing-table` carries `static`; program `RTN_LOCAL` on Linux; refuse `local` on VPP
- `internal/plugins/policyroute` - Add standalone fwmark routing rules (YANG, parser, validator, make-before-break netlink reconciler, VPP refusal, `show` command) and consume shared `iprule` mark reservation constants

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/routingtable/yang/ze-routing-table-conf.yang`, `internal/plugins/static/yang/ze-static-conf.yang` (`grouping static-routes` + `augment`), and `internal/plugins/policyroute/yang/ze-policyroute-conf.yang` |
| YANG validation constraints | Yes | `priority` range `1..32765`, hex/uint32 mark/mask types, `routing-table` reference, `case local` restricted by `uses`-local `augment` to named tables only |
| YANG custom validators | Yes | Cross-leaf validation for mark overlap with `0x50000..0x5FFFF`, priority uniqueness, and `routing-table default` refusal |
| CLI commands/flags | Yes | Standalone routing rule `show` verb registered via `-cmd.yang` |
| CLI grammar (keyword before value) | Yes | Follow `ai/rules/cli.md` keyword-before-value grammar for any optional `show` filter |
| Editor autocomplete | Yes | Automatic from YANG schema (`grouping static-routes` gives identical completion at top-level `static` and `routing-table <name> static`, with `local` offered only under `routing-table`) |
| Functional test for new RPC/API | Yes | `test/plugin/routing-rule-and-local-static.ci` |
| Pipe completeness | Yes | Route new `show` command output through `ApplyPipes`/`ProcessPipes` |
| Env var registration | N-A | No `environment/` leaf added |
| Doctor check for runtime dependencies | No | Uses existing Linux rtnetlink FIB rules and static route capabilities already checked by `policyroute`/`static` |
| Doctor code per problem class | Yes | Register doctor code for kernel `ip rule` / `RTN_LOCAL` apply failure if transient report-bus warning is emitted |
| Prometheus counters/metrics | No | No new metrics required for initial delivery |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP feature |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/` forwarding / policy-routing / static maturity records |
| 2 | Config syntax changed? | Yes | `docs/guide/policy-routing.md`, `docs/guide/static-routes.md`, `docs/guide/configuration.md` (update all `static { table ... }` and `routing-table { table ... }` examples) |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` (document `static` auto-loading from `routing-table/*/static` and standalone routing-rule root) |
| 6 | Has a user guide page? | Yes | `docs/guide/policy-routing.md`, `docs/guide/static-routes.md` |
| 7 | Wire format changed? | No | Standard Linux rtnetlink only |
| 8 | Plugin SDK/protocol changed? | No | No SDK change |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Linux FIB rules and local routes |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and netns harnesses |
| 11 | Affects daemon comparison? | No | Unaffected |
| 12 | Internal architecture changed? | Yes | `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/static-routes.md` |
| 13 | Route metadata keys added/changed? | N-A | Local routes bypass Loc-RIB |
| 14 | Prometheus counters added/changed? | No | No new metrics |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md` if new command/config root is registered |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update every static-route and routing-table example across `docs/guide/` to top-level `static { route ... }` and `routing-table <name> { id ...; static { route ... } }` |

## Design presentation

### What changes

Single-table operators write `static { route ... }` directly at the top level (implicitly targeting Linux's normal `main` table `254`) without ever naming a routing table. Multi-table operators declare `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }`, sharing the exact same route schema via one YANG `grouping static-routes` augmented onto `routing-table` (with `local` permitted only inside named tables). Beside it, operators can configure standalone Linux `ip rule` entries matching existing firewall marks (`fwmark` + optional mask, priority, family) without generating any nftables mark-rewriting rules. Together with Child 1, this satisfies all three minimum requirements of the transparent-proxy interception architecture cleanly.

### Before and after

1. **Single-table static route:** Before, operators had to know the built-in table name and write `static { table default { route 0.0.0.0/0 { next { hop 192.0.2.1; } } } }`. After, operators write `static { route 0.0.0.0/0 { next { hop 192.0.2.1; } } }` with no table wrapper.
2. **Named routing table with `local` delivery route:** Before, operators declared `routing-table { table tproxy { id 100; } }` in one place and `static { table tproxy { ... } }` in another, and `static` had no `local` route action. After, operators write `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }`, backed by one shared `grouping static-routes` in YANG so both `static` blocks can never drift.
3. **Routing on an existing firewall mark:** Before, `policy route` always emitted an nftables chain and overwrote the packet mark with an internally allocated `0x50000+` mark at an auto-assigned priority (`100+`). After, a standalone routing rule installs `200: from all fwmark 0x1 lookup 100` directly into Linux FIB rules without touching nftables or rewriting the mark.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `static { table default { ... } }` and `static { table <name> { ... } }` | Confuses single-table users (who must discover and type `default`) and splits a routing table's definition from its routes |
| Duplicate the `list route` YANG schema in `ze-routing-table-conf.yang` | Schema drift risk and wrong dependency direction (`routingtable` should not import `static`); YANG `grouping` + `uses` + `augment` from `ze-static-conf.yang` gives one single source of truth |
| Allow `local` routes in top-level `static` (`main` table `254`) | Installing `local 0.0.0.0/0` in `main` hijacks all transit packets on the router; `uses`-local `augment` enforces at the schema level that `local` exists only inside named routing tables |
| Extend `policy route` to match a mark and re-mark to `0x50000+` | Forces a mark-rewriting indirection instead of routing directly on firewall marks |
| Shell out to `ip rule` / `ip route` | Violates Ze's netlink-native design, loses atomic reconciliation, rollback, and shutdown cleanup, and breaks gokrazy appliance images (no `ip` binary) |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | YANG home for standalone fwmark routing rules (`ip rule`) | (a) Recommended: `policy routing-rule <name>` (keeps all rule priorities visible and ordered in one place across tables, auto-loaded without pulling in firewall); (b) nested inside `routing-table <name> { rule <rule-name> { priority 200; mark 0x1; } }` (groups table ID, static routes, and incoming rules in one block, though cross-table priority order is spread across table blocks); (c) top-level `routing-rule <name>` | |
| C-2 | Explicit reference name for Linux's normal `main` table (`254`) when a routing rule or `show` filter must name it | (a) `default` (matches existing Ze `ze-routing-table-conf.yang` and `spec-vrf-0-umbrella.md`; note Linux `/etc/iproute2/rt_tables` calls `254` `main` and `253` `default`); (b) `main` (matches Linux `ip route`/`ip rule` terminology unambiguously) | |
| C-3 | Priority handling for standalone routing rules | (a) Recommended: explicit `priority <1..32765>` leaf required (or optional with deterministic default band e.g. `1000+`), checking no collision with active `policy route` priorities (`100..`); (b) always require explicit `priority` | |
| C-4 | Mark reservation overlap with `policy route` (`0x50000..0x5FFFF`) | (a) Recommended: always refuse `0x50000..0x5FFFF` on standalone rules so enabling `policy route` later never breaks existing custom marks; (b) refuse only when `policy route` is also configured | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- refactor `ze-routing-table-conf.yang` to top-level `list routing-table`, define `grouping static-routes` + `augment "/rt:routing-table"` + `uses`-local `case local` in `ze-static-conf.yang`, add `iprule` and standalone routing-rule stubs, and write failing wiring tests
   - Tests: `TestStaticTopLevelAndRoutingTableStaticConfigToNetlink`, `TestStandaloneRoutingRuleConfigToNetlink`, `TestShowStandaloneRoutingRules`
   - Verify: YANG compiles cleanly (`TestStaticYANGGroupingParityAndLocalScope`), wiring tests compile and fail on stubs
2. **Phase: `routing-table` Flattening, Shared `static` Parser, and `local` Route Action** -- update `routingtable` and `static` parsers (one shared route parser for top-level `static` and `routing-table/<name>/static`), wire `static` auto-load when any `routing-table` carries `static`, implement Linux `RTN_LOCAL` programming and VPP refusal, and migrate in-repo static/routing-table test fixtures and docs
   - Tests: `TestRoutingTableTopLevelListRoundtrip`, `TestStaticSharedParserTopLevelAndNamedTable`, `TestStaticLocalRouteNetlinkMappingAndVPPRefusal`
   - Verify: unit tests pass and single-table `static { route ... }` works with zero table wrapper
3. **Phase: Shared `iprule` Extension and Standalone Routing Rules** -- implement IPv6/selector support in `internal/core/iprule`, shared `PolicyRouteMarkMin`/`Max`, full validation, make-before-break netlink reconciler, rollback, shutdown cleanup, VPP refusal, and `show` command
   - Tests: `TestIPRuleMarkFamilyAndSelectors`, `TestStandaloneRoutingRuleValidation`, `TestStandaloneRoutingRuleReconcileDiff`
   - Verify: unit tests pass and foreign rules survive untouched
4. **Phase: End-to-End Netns and Functional Proofs** -- run real netns tests and `.ci` functional test covering `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }` (with no top-level `static`) + standalone `ip rule` + reload/rollback/shutdown
   - Tests: `TestStandaloneRoutingRuleAndLocalRouteNetns`, `test/plugin/routing-rule-and-local-static.ci`
   - Verify: kernel `ip rule` and `ip route show table 100` match expected state across commit, reload, and shutdown

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 has an implementation and test proof |
| Feature completeness | Single-table `static { route ... }` needs no table name; `routing-table <name> { static { ... } }` auto-loads `static` even without top-level `static`; standalone rules load without requiring `policy route` or `firewall` |
| Correctness | `grouping static-routes` is the single schema source; `case local` is rejected at top-level `static` by YANG; exact-match `ip rule` deletion never removes priority `0`, `220`, `32766`, `32767`; `int` netlink fields checked against truncation rules |
| Naming | YANG leaves kebab-case; CLI verb follows keyword-before-value grammar and routes through `ApplyPipes` |
| Data flow | `routingtable` never imports `static`; `internal/core/iprule` stays a leaf package with zero component/plugin imports |
| Operator errors and doctor codes | Every refusal is an `opererr` naming the leaf, offending value, and exact fix |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Extended `internal/core/iprule` with IPv6 + selectors + shared mark bounds | `./le test unit pkg path ./internal/core/iprule` |
| Flattened `routing-table` schema & registry | `./le test unit pkg path ./internal/plugins/routingtable` |
| Unified `grouping static-routes`, `augment "/rt:routing-table"`, and `local` route action | `./le test unit pkg path ./internal/plugins/static` |
| Standalone routing rules in `internal/plugins/policyroute` | `./le test unit pkg path ./internal/plugins/policyroute` |
| Functional tests | `./le test plugin routing-rule-and-local-static` and updated `static` / `routing-table` `.ci` tests |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Reject `routing-table default`, `local` in top-level `static`, `priority 0`, `32766`, `32767`, `mark 0` (when specified), and `mark-mask 0` |
| Foreign kernel state safety | Verify Ze only removes rules/routes it owns (`RTPROT_STATIC` for static routes; tracked owned rule set for `ip rule`) |
| Backend bypass | Verify VPP fails closed on both standalone `ip rule` and `static` `local` routes |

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

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Implicit default table at top-level `static { route ... }` and named-table routes under `routing-table <name> { id <n>; static { ... } }` | Keep `static { table default { ... } }` and `static { table <name> { ... } }` | Single-table users never need to know a table name; multi-table users keep each table's ID and static routes together, mirroring `vrf <name> { static { ... } }` |
| Define `grouping static-routes` once in `ze-static-conf.yang` and `augment "/rt:routing-table"` with `uses`-local `augment` for `case local` | Duplicate `list route` in `ze-routing-table-conf.yang` or import `static` from `routingtable` | Zero schema drift, zero circular/reverse plugin dependency, and schema-enforced safety preventing `local` routes in `main` |
| Decouple standalone fwmark `ip rule` from `policy route` nftables chains | Route through `policy route` with a second mark | Avoids mark-rewriting indirection and lets firewall rules own custom marks (`0x1`, `0x10`) cleanly |

## Known Limitations

- Steering non-intercepted transit traffic into a Linux VRF device requires full VRF support, owned by `plan/post-release/features/spec-vrf-0-umbrella.md`; until VRF lands, mark `0x10` routes into a named `routing-table` via this spec.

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
- [ ] Interop tests for protocol features (N-A: local Linux FIB rules and static routes)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-tproxy-intercept-2-mark-routing-rules-and-local-routes.md` only, in the same `./le commit create` script
