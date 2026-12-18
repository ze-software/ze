# Spec: tproxy-intercept-2-mark-routing-rules-and-local-routes

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | feature |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Post-release feature work (Child 2 of `spec-tproxy-intercept-0-umbrella.md`); adds top-level `routing-table` static `local` routes and standalone mark-based policy routing rules. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

## Task

Provide the routing half of transparent proxy interception and clean up named-table static routing in one cohesive change:

1. **Promote `routing-table` to a top-level YANG list and nest named-table static routes inside it:**
   - Replace `routing-table { table <name> { id <n>; } }` and named-table `static { table <name> { route ...; } }` (while keeping `static { table default { route ...; } }` for table 0) with top-level `list routing-table { key "name"; ... }` augmented by `ze-static-conf.yang` (`augment "/rt:routing-table"`) using `uses static-routes` with a uses-local augment adding `case local { container local { ze:backend "kernel"; leaf interface { type string { length "1..15"; } mandatory true; } } }`.
   - Retire the old nested `routing-table { table ... }` and non-`default` `static { table <name> ... }` forms completely (pre-1.0, no compatibility alias) and convert every existing named-table config, test, and doc across the tree.
   - Auto-load `static` whenever any `routing-table <name> { static { ... } }` block exists — with zero `init()` ordering hazard and zero circular dependency — by declaring `ConfigNeeds: []registry.ConfigNeed{{Path: []string{"routing-table", registry.AnyEntry, "static"}, Value: registry.AnyValue, Providers: []string{"static"}}}` directly on `routing-table`'s own `registry.Registration` (`internal/plugins/routingtable/register.go`) and removing the unused `"routing-table"` entry from `static.Dependencies` (keeping `ConfigReads: ["routing-table"]`).
2. **Add `actionLocal` (`RTN_LOCAL`, `SCOPE_HOST`, `rtproto.Static = 251`) to `internal/plugins/static`:**
   - Allowed only inside named routing tables (`routing-table <name> { static { ... } }`), refused in the main table (`static { table default { ... } }`), never injected into Loc-RIB or redistributed to BGP/IGPs, and refused on VPP through Ze's unified `ze:backend "kernel"` data-plane verdict (with `HoldsBoot: true` and `BootHoldRoots: ["routing-table"]` on `static` so VPP boot refuses rather than pruning `local` out of a mandatory `choice action`, plus a clean error in `toVPPRoute`).
   - Displayed cleanly by `show rib static` (`internal/plugins/static/show_rib_provider.go`, `appendRows`) with `attributes.forwarding-action` set to `"local"` and top-level `interface` set to `route.LocalInterface`.
3. **Extend `internal/core/iprule` and add standalone mark-based routing rules:**
   - Extend `internal/core/iprule` `Mark` struct with `Family` (`AF_INET`/`AF_INET6`) and `IifName`, plus `Add`, `Delete`, and `List` helpers on Linux, respecting all reserved table ranges (`ZeTableRanges()`) and reserved priorities (`IPsecSourceGuardPriority = 30000`, `policyroute` auto priorities `100+`).
   - Add standalone declarative routing rules (Choice C-1: recommended top-level `routing-rule <name>` owned by `routing-table`, zero firewall dependency, referencing named tables via `ze:reference "routing-table"` backed by `yang.RegisterReferenceSource("routing-table", ...)` in `internal/plugins/routingtable/register.go`, with `DataPlaneFeature{ConfigPath: "routing-rule", Planes: ["kernel"], InUseKind: registry.DataPlaneInUsePredicate, InUse: ..., DisablePaths: ["routing-rule"]}` so VPP `routing-table`-only configs remain accepted, and `show routing-rule` using lowercase kebab-case columns `name`, `priority`, `family`, `mark`, `mark-mask`, `input-interface`, `table`, `table-id` and `| limit` filtering).

### User Stories
1. **Loopback local delivery table:** An operator configures `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } route ::/0 { local { interface lo; } } } }` and sees `local default dev lo table 100 proto 251 scope host` installed in the kernel for both IPv4 and IPv6, and visible in `show rib static`.
2. **Standalone fwmark routing rule without `policy route`:** An operator configures `routing-rule tproxy-v4 { priority 100; family ipv4; mark 0x1; mark-mask 0x1; table tproxy; }` (and optional `input-interface`) and sees `100: from all fwmark 0x1/0x1 lookup 100` installed without configuring `policy route` or pulling in `firewall` if unused.
3. **Live reload without top-level `static`:** An operator adds or edits routes under `routing-table tproxy { static { ... } }` when no top-level `static {}` block exists; `static` auto-loads on boot and receives the reload diff through `WantsConfig`/`ConfigReads: ["routing-table"]`, reconciling added/changed/removed `local` routes cleanly.

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - platform boundaries and registration
- [x] `docs/architecture/static-routes.md` - named routing tables, `rtproto.Static`, Loc-RIB bypass for non-zero tables
- [x] `docs/architecture/policyroute/policy-routing.md` - fwmark allocation (`0x50000-0x5FFFF`), priorities (`100+`), `iprule`
- [x] `docs/architecture/core-design.md` - `## Design decisions` (unified data-plane verdict, `ze:backend`, `HoldsBoot`)
- [x] `docs/architecture/config/yang-config-design.md` - `## Design decisions` (owning feature `augment`, `BootHoldRoots` on `policy`)
- [x] `docs/architecture/api/commands.md` - `## Design decisions` (pipe wins, `show rib static`, kebab-case columns)
- [x] `docs/architecture/api/process-protocol.md` - `## Design decisions`
- [x] `docs/architecture/plugin/plugin-system.md` - `## Design decisions`
- [x] `docs/architecture/module-tiers.md` - cross-plugin `yang` blank import rule

### Producing Source Read
- [x] `internal/plugins/routingtable/yang/ze-routing-table-conf.yang`, `internal/plugins/routingtable/register.go`, `internal/plugins/routingtable/registry.go`
- [x] `internal/core/routingtable/config.go`, `internal/core/routingtable/registry.go`
- [x] `internal/plugins/static/yang/ze-static-conf.yang`, `internal/plugins/static/yang/ze-static-cmd.yang`, `internal/plugins/static/register.go`, `internal/plugins/static/model.go`, `internal/plugins/static/config.go`, `internal/plugins/static/diff.go`, `internal/plugins/static/backend_linux.go`, `internal/plugins/static/backend_vpp_linux.go`, `internal/plugins/static/locrib.go`, `internal/plugins/static/inject.go`, `internal/plugins/static/show_rib_provider.go`
- [x] `internal/core/iprule/iprule.go`, `internal/core/iprule/iprule_linux.go`
- [x] `internal/plugins/policyroute/register.go`, `internal/plugins/policyroute/marks.go`, `internal/plugins/policyroute/translate.go`, `internal/plugins/policyroute/rules_linux.go`, `internal/plugins/policyroute/yang/ze-policyroute-conf.yang`, `internal/plugins/policyroute/yang/ze-policyroute-cmd.yang`, `internal/plugins/policyroute/cmd_show.go`
- [x] `internal/component/plugin/server/reload.go` & `internal/component/config/transaction/orchestrator.go` (`FilterDiffs`, `checkOperationRootCoverage`, `participantsWithoutOperations`)
- [x] `internal/component/config/dataplane_verdict.go` & `internal/component/config/yang/root_ownership.go`

## Current Behavior (MANDATORY)

- **Routing tables:** `internal/plugins/routingtable/yang/ze-routing-table-conf.yang` defines `container routing-table { list table { key "name"; leaf id; leaf description; } }`. `internal/core/routingtable/config.go` (`ParseConfig`) reads `data["table"]`. Top-level `list` roots are already first-class in Ze's parser, serializer, `internal/component/config/yang/root_ownership.go`, and `CollectContainerPaths`.
- **Static routes:** `internal/plugins/static/yang/ze-static-conf.yang` defines `container static` with `uses policy:rib-import-filter` and `list table { key "name"; list route { ... } }` (where `table default` maps to table 0 and any other name resolves via `routing-table`). `choice action` has `forward`, `discard`, `unreachable`. `internal/plugins/static/backend_linux.go` programs routes with `rtproto.Static = 251` (`proto 251`, `"ze-static"`, NOT `unix.RTPROT_STATIC`). `show static` was removed on 2026-12-17; the live command is **`show rib static`** (`internal/plugins/static/show_rib_provider.go`, which carries the action under `attributes.forwarding-action`). `internal/plugins/static/register.go` does not currently set `HoldsBoot: true` or `BootHoldRoots`.
- **Auto-loading & reload:** `internal/plugins/static/register.go` declares `ConfigRoots: ["static"]`, `ConfigReads: ["routing-table"]`, and `Dependencies: ["routing-table", "rib", "policy"]`, even though `static` never calls `routingtable.GetRegistry()` (it parses the candidate `routing-table` section directly). `ConfigRoots` does not support wildcards; `registry.AddConfigNeed` IS Ze's wildcard auto-load primitive, but adding `AddConfigNeed("routing-table", ... Providers: ["static"])` while `static` keeps `Dependencies: ["routing-table"]` triggers `ErrCircularDependency`. Because `static` owns no fine-grained `ConfigOperation`s, `internal/component/config/transaction/orchestrator.go` (`FilterDiffs`, `participantsWithoutOperations`) already delivers `WantsConfig` (`ConfigReads`) diffs to `static` in both `verify` and `apply` on reload; however `verifyStaticSections` in `internal/plugins/static/register.go` currently returns early if no `"static"` section is present.
- **`iprule` & `policyroute`:** `internal/core/iprule/iprule.go` defines `Mark{Priority, Mark, Mask, Table}` (hardcoded `AF_INET`, no `IifName`, no `Add`/`Delete`/`List`, no backend interface) and `IPsecSourceGuardPriority = 30000`. `internal/plugins/policyroute/register.go` declares hard `Dependencies: ["firewall"]`, `ConfigReads: ["policy"]` (does NOT read `"routing-table"`), `fwmarkBase = 0x50000` / `fwmarkMax = 0x5FFFF` (`internal/plugins/policyroute/marks.go`), local `basePriority := 100` (`internal/plugins/policyroute/translate.go`), IPv6 rule support (`internal/plugins/policyroute/rules_linux.go`), and `show policy routes`.
- **Blast radius of retiring `routing-table { table ... }` / `static { table ... }`:** Verified via `rg -l 'routing-table' internal/ test/ docs/ deploy/`: 78 files total, including `internal/plugins/routingtable/`, `internal/core/routingtable/`, `internal/plugins/static/`, 6 `.ci` tests (`test/static/static-named-table-unchanged.ci`, `test/static/static-named-table-follows-data-plane.ci`, `test/static/static-table-interface.ci`, `test/static/static-interface-nexthop-no-backend.ci`, `test/reload/static-route-in-new-table-reload.ci`, `test/reload/routing-table-reload.ci`), `internal/le/site/testdata/` snapshots, and guides/architecture docs.

**Behavior to preserve:** Main-table (`table 0`) static routes, Loc-RIB arbitration and redistribution (`r.Table == 0` only), `policy route` PBR (`0x50000-0x5FFFF`, `show policy routes`), IPsec source guard (`priority 30000`), and unified VPP data-plane refusal.

**Behavior to change:** Promote `routing-table` to top-level list with augmented `static` block and `local` action; fix cycle-free `ConfigNeed` auto-loading and `routing-table`-only reload in `static`; extend `iprule.Mark` and add standalone mark routing rules with `show routing-rule`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Routing-table parser & plugin transaction | `internal/core/routingtable/config.go` (`ParseConfig`), `internal/plugins/routingtable/register.go` (`newRoutingTableConfigTx`, `installRoutingTables`) | Parses `routing-table` config JSON (`data["table"]`), publishes the atomic name->ID registry, and verifies/applies `routing-table` transactions | Extends: parses top-level `list routing-table`, registers `"routing-table"` YANG reference source, declares `ConfigNeeds` for `static`, and reconciles `routing-rule` entries in the plugin transaction |
| Top-level `list` root + `uses`-local `augment` | `internal/component/config` (`parser.go`, `serialize.go`, `yang/root_ownership.go`, `yang/compiler/emit.go`), `internal/le/vendorpatch/patches/goyang-uses-augment.patch` | Parses, serializes, and links top-level lists and `uses <grouping> { augment ... }` grafts | Extends (uses directly): defines top-level `list routing-table` and grafts `static` with `case local` inside `uses static-routes` |
| `Registration.ConfigNeeds` wildcard auto-load + `WantsConfig` reload | `internal/component/plugin/registry/registry.go` (`Registration.ConfigNeeds`), `internal/component/plugin/registry/config_need.go`, `internal/component/config/transaction/orchestrator.go` (`FilterDiffs`, `participantsWithoutOperations`) | Auto-loads provider plugins on list-entry presence, displays in `\| implied`, and delivers `WantsConfig` diffs to coarse-apply plugins | Extends: declares `ConfigNeeds` on `routing-table`'s own `Registration` (order-independent, no cross-plugin import) and removes unused `static -> routing-table` hard dep so the edge is cycle-free |
| Unified data-plane compatibility gate | `internal/component/config/dataplane_verdict.go`, `internal/component/plugin/registry/dataplane_decl.go` (`DataPlaneFeature`, `DataPlaneInUsePredicate`, `DisablePaths`), `ze:backend "kernel"` | Enforces kernel-only features across commit, reload, validate, doctor, and boot (`HoldsBoot` / `BootHoldRoots`) | Extends: tags `local` with `ze:backend "kernel"` (`HoldsBoot`/`BootHoldRoots` on `static`) and registers a predicate `DataPlaneFeature` with `DisablePaths: ["routing-rule"]` for `routing-rule` |
| `show rib static` protocol provider | `internal/plugins/static/show_rib_provider.go` (`appendRows`) | Renders static routes under `show rib static` | Extends: renders `actionLocal` routes with `local` action and `interface` |
| `internal/core/iprule` rtnetlink helpers | `internal/core/iprule` (`iprule.go`, `iprule_linux.go`) | Holds shared `Mark`, `Source`, `Route`, `ZeTableRanges`, `IPsecSourceGuardPriority` | Extends: adds `Family` and `IifName` to `Mark` plus `Add`, `Delete`, `List` on Linux |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|------------------------------------|
| `docs/architecture/static-routes.md` | Table selection and interface-only next hops | Retiring `static { table <name> { route ... } }` for named tables in favor of `routing-table <name> { static { route ... } }` | "Config is `static { table <name> { route ... } }`." | departs | Named-table static routes move under top-level `routing-table <name> { static { route ... } }` (augmented by `ze-static-conf.yang` and auto-loaded via `Registration.ConfigNeeds`), while `static { table default { route ... } }` stays for table 0. |
| `docs/architecture/static-routes.md` | Startup ordering and emit rules | Auto-loading `static` when only `routing-table <name> { static { ... } }` is written without top-level `static { }` | "The plugin loads when the config carries a `static { }` root." | departs | `static` also auto-loads via `routing-table`'s `Registration.ConfigNeeds` when any `routing-table <name> { static { ... } }` block is present without a top-level `static { }` root. |
| `docs/architecture/core-design.md` | Design decisions | VPP refusal for kernel-only `local` routes and `routing-rule` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | `local` uses `ze:backend "kernel"` and `routing-rule` registers `DataPlaneFeature{ConfigPath: "routing-rule", Planes: ["kernel"], InUseKind: registry.DataPlaneInUsePredicate, InUse: func(tree map[string]any) registry.DataPlaneFeatureUse, DisablePaths: ["routing-rule"]}` so VPP refuses `local`/`routing-rule` while still accepting `routing-table`-only VPP configs. |
| `docs/architecture/core-design.md` | Design decisions | Same verdict across start, commit, reload, validate | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Both features go through `evaluateDataPlaneEntries` (no ad-hoc Verify-only checks), and `routing-rule`'s `DisablePaths: ["routing-rule"]` prunes only `routing-rule` at VPP start without touching `routing-table`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Firewall VPP verifier is untouched. |
| `docs/architecture/core-design.md` | Design decisions | Data-plane plane naming | "Every data-plane selector names the plane it programs, `kernel` or `vpp`:" | agrees | Uses `"kernel"` in both `ze:backend` and `DataPlaneFeature.Planes`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No BGP changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Every automatic filter-chain member Ze inserts" | agrees | No BGP filter-chain changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | Non-essential services stay non-blocking; `static` remains essential per 2026-11-29 row below. |
| `docs/architecture/core-design.md` | Design decisions | Boot mismatch behavior for non-essential features | "is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix." | agrees | If `routing-rule` is non-essential on VPP, it stays off with `doctor-dataplane-mismatch`; `static` holds boot per the row below. |
| `docs/architecture/core-design.md` | Design decisions | Essential services hold boot | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot:" | agrees | This spec sets `HoldsBoot: true` and `BootHoldRoots: []string{"routing-table"}` on `static` (`internal/plugins/static/register.go`), so a `local` route mismatch under `routing-table <name> { static { ... } }` on VPP holds boot cleanly rather than pruning `local` out of a mandatory `choice action`. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | No mandatory-registry changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running:" | agrees | Superseded by 2026-12-14 row below. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Keeps existing plugin failure handling unchanged. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No BGP reactor changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP retry changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall address-list changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Named-table `local` routes bypass Loc-RIB (`r.Table != 0`), never touching table-0 MPLS/sysrib arbitration. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No authz changes. |
| `docs/architecture/core-design.md` | Design decisions | Derived core decision row | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | No BGP prefix-list changes. |
| `docs/architecture/api/commands.md` | Design decisions | `show routing-rule` command shape | "The pipe wins: a command path names the subject and stops;" | agrees | `show routing-rule` takes no positional filter; narrowing uses `\| limit` and `\| where`. |
| `docs/architecture/api/commands.md` | Design decisions | `show rib static` protocol provider | "A pipe operation works on the answer of the command before it." | agrees | `actionLocal` routes appear through the existing `show rib static` protocol provider (`show_rib_provider.go`). |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | No BGP GR changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list" | agrees | `show routing-rule` returns a flat row list compatible with shared table rendering. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | No interface CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay:" | agrees | No shell interface changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Each operational subject owns one rich, logically nested data tree." | agrees | `show routing-rule` is one subject with one row list and no status/brief child commands. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | Generic pipes work on `show routing-rule`. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | `show routing-rule` returns a row array carrying `name`, never an identity-keyed map. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`peer` vs `address` field names across all five `show bgp` peer-row commands:" | agrees | No BGP show changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | No BGP route shape changes. |
| `docs/architecture/api/commands.md` | Design decisions | Default selector for `show routing-rule` | "Every command that has `\| limit` keys declares one default selector:" | agrees | `show routing-rule` declares typed `\| limit` keys (`name`, `family`, `table`) with `name` as its default selector. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "When the one word typed after a command names a view that command registers" | agrees | Handled by shared dispatcher. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A word left over after a command's declared grammar" | agrees | Handled by shared dispatcher. |
| `docs/architecture/api/commands.md` | Design decisions | Typed `\| limit` keys | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Each `\| limit` key on `show routing-rule` declares its value kind (`name`, `family` enum `ipv4`/`ipv6`, `table`). |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family" | agrees | `show routing-rule \| limit family` uses its own command-scoped IP family validator, never BGP address family. |
| `docs/architecture/api/commands.md` | Design decisions | No backward-compat aliases | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Old `routing-table { table ... }` and `static { table ... }` blocks are retired outright without aliases. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | `show routing-rule` registers no conflicting child commands or views. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A configured object whose name is the word of a child command" | agrees | Handled by shared registry derivation. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | No BGP RIB CLI changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | Unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "The BGP peers are their own subject, `show bgp peer`, singular as every command is:" | agrees | `show routing-rule` follows singular subject naming. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | `show routing-rule` answers rule rows directly. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP summary changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No BGP summary changes. |
| `docs/architecture/api/commands.md` | Design decisions | Derived CLI decision row | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No BGP history changes. |
| `docs/architecture/api/commands.md` | Design decisions | Lowercase kebab-case keys | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | `show routing-rule` uses `name`, `priority`, `family`, `mark`, `mark-mask`, `input-interface`, `table`, `table-id` (never `mark/mask` or `iif`). |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Every engine operation names the message it carries or `none` with a reason" | agrees | No new undeclared process-protocol operations. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Engine-to-plugin event delivery never drops events on queue overflow;" | agrees | No event-bus overflow changes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "At boot, a plugin that only an optional dependency edge loads" | agrees | `static` is loaded via `routing-table`'s `Registration.ConfigNeeds` on written `routing-table <name> { static { ... } }` blocks and sets `HoldsBoot: true`, keeping boot fail-closed. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived process-protocol decision row | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | No ExaBGP grant changes. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Derived plugin-system decision row | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Offline `ze config validate` validates `routing-table`, nested `static`, and `routing-rule` via compiled-in YANG and plugin verifiers. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall decision row | "Static policy groups hold values without per-entry expiry." | agrees | No firewall table or policy group changes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall decision row | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | No firewall dynamic group changes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall decision row | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | No firewall dynamic group changes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall decision row | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each `dynamic` address group to at most one firewall table" | agrees | No firewall dynamic group changes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived firewall decision row | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | No firewall dynamic group changes. |
| `docs/architecture/address-group-owner.md` | Design decisions | Derived address-group decision row | "Replace `firewall domain-group` with an address group:" | agrees | No address-group changes. |
| `docs/architecture/address-group-owner.md` | Design decisions | Derived address-group decision row | "Move the bounded change log for sourced address groups" | agrees | No address-group changes. |

## Data Flow (MANDATORY)

### Entry Point
1. `routing-table <name> { id <n>; description "..."; static { route <prefix> { local { interface <if>; } | ... } } }`
2. `routing-rule <name> { priority <p>; family ipv4|ipv6; mark <hex>; mark-mask <hex>; input-interface <if>; table <name>; }` (Option A of C-1; or under `policy { routing-rule ... }` if Option B is chosen).

### Transformation Path
1. **Top-level `list routing-table` (`internal/plugins/routingtable/yang/ze-routing-table-conf.yang`, `internal/core/routingtable/config.go`):**
   - Replace `container routing-table { list table { ... } }` with top-level `list routing-table { key "name"; leaf name; leaf id; leaf description; }`.
   - Update `routingtable.ParseConfig` to read `<table-name> -> { id, description, ... }` directly from root `"routing-table"`, tolerating augmented children such as `static`.
   - Update all 78 references (existing unit tests, `.ci` tests, snapshots, docs) to the new top-level `routing-table <name> { ... }` grammar.
2. **Nested `static` augment + `actionLocal` (`internal/plugins/static/`):**
   - In `ze-static-conf.yang`: import `ze-routing-table-conf` (prefix `rt`); extract `grouping static-routes` (`list route`); keep `container static { uses policy:rib-import-filter; list table { ... } }` restricted to `default` (refusing any non-`default` table name under `static { table <name> }` with a fix pointing to `routing-table <name> { static { ... } }`); add `augment "/rt:routing-table" { container static { uses static-routes { augment "route/action" { case local { container local { ze:backend "kernel"; leaf interface { type string { length "1..15"; } mandatory true; } } } } } } }`.
   - Run `./le yang glue update` so `internal/plugins/static/yang/register.go` blank-imports `internal/plugins/routingtable/yang`.
   - In `internal/plugins/routingtable/register.go`:
     - Declare `ConfigNeeds: []registry.ConfigNeed{{Path: []string{"routing-table", registry.AnyEntry, "static"}, Value: registry.AnyValue, Providers: []string{"static"}}}` directly on `routing-table`'s `registry.Registration` (no `init()` ordering dependency and no cross-plugin Go import).
     - Register the `"routing-table"` YANG reference source (`yang.RegisterReferenceSource("routing-table", ...)`) so `ze:reference "routing-table"` validates and completes configured table names.
   - In `internal/plugins/static/register.go`:
     - Set `HoldsBoot: true` and `BootHoldRoots: []string{"routing-table"}` so `static` holds boot on VPP data-plane mismatch for `local` routes rather than pruning `local` out of a mandatory `choice action`.
     - Remove `"routing-table"` from `Dependencies` (keeping `ConfigReads: []string{"routing-table"}`), breaking any cycle with `routing-table`'s `ConfigNeeds`.
     - Update `verifyStaticSections` and startup/reload parse paths so `static` parses routes from `"routing-table"` entries even when no top-level `"static"` section exists.
   - In `internal/plugins/static` (`model.go`, `config.go`, `diff.go`, `backend_linux.go`, `backend_vpp_linux.go`, `locrib.go`, `show_rib_provider.go`):
     - Add `actionLocal` and `LocalInterface string` on `staticRoute`.
     - Compare `LocalInterface` in `routesEqual` (`diff.go`) so interface edits trigger reconcile.
     - In `backend_linux.go`: `buildRoute` sets `Type: unix.RTN_LOCAL`, `Scope: netlink.SCOPE_HOST`, `Protocol: rtproto.Static` (`251`), `LinkIndex` resolved from `LocalInterface`; `removeRoute` deletes matching `RTN_LOCAL` routes cleanly even if the interface was already removed (by scanning `netlink.RouteListFiltered` in `Table` with `Protocol == rtproto.Static` when `ResolveIndex` returns not-found).
     - In `backend_vpp_linux.go`: `toVPPRoute` returns an explicit error on `actionLocal` (never panics).
     - In `locrib.go`: `actionLocal` exists only in named tables (`Table != 0`), bypassing Loc-RIB and redistribution (`emitRouteChangeID` already returns early on `r.Table != 0`).
     - In `show_rib_provider.go`: `appendRows` sets `row.Attributes.ForwardingAction` to `"local"` (via `actionLocal.String()`) and populates top-level `row.Interface = ribrows.Text(route.LocalInterface)` when `route.Action == actionLocal`.
3. **Extended `internal/core/iprule` + Standalone `routing-rule` (`internal/plugins/routingtable`):**
   - In `internal/core/iprule/iprule.go` and `internal/core/iprule/iprule_linux.go`:
     - Add `Family int` (defaulting to `unix.AF_INET` when 0 for existing callers) and `IifName string` to `Mark`.
     - Populate `rule.IifName` and `rule.Family` in `Mark.Rule()`.
     - Add `Mark.Add() error`, `Mark.Delete() error`, and `ListMarkRules(family int) ([]Mark, error)` on Linux (with `iprule_other.go` stubs).
   - Under Choice C-1 Option A (recommended):
     - Add top-level `list routing-rule` in `ze-routing-table-conf.yang` with `leaf name`, `leaf priority` (`uint32`, range `1..32765`, refusing `iprule.IPsecSourceGuardPriority = 30000` and duplicates within the same family), `leaf family` (`enum ipv4 | ipv6`, mandatory), `leaf mark` (`uint32` / hex `0x...`, mandatory), `leaf mark-mask` (`uint32` / hex, optional — defaults to `0xffffffff` when unset), `leaf input-interface` (`type string { length "1..15"; }`, optional), `leaf table` (`type string; ze:reference "routing-table";`, mandatory).
     - Refuse `mark` overlapping `policyroute`'s reserved range `0x50000..0x5FFFF` when `policy/route` is configured (or always refuse overlap — documented clearly in validation).
     - Register `ConfigRoots: []string{"routing-table", "routing-rule"}` and `DataPlaneFeatures: []registry.DataPlaneFeature{{ConfigPath: "routing-rule", Planes: []string{"kernel"}, InUseKind: registry.DataPlaneInUsePredicate, InUse: func(tree map[string]any) registry.DataPlaneFeatureUse { ... }, DisablePaths: []string{"routing-rule"}}}` on `routing-table` — checking whether `tree["routing-rule"]` is a non-empty map so `routing-table`-only VPP configs stay accepted and VPP start-time exclusion prunes only `routing-rule`, never `routing-table`.
     - Reconcile owned rules on start, reload, and shutdown (diffing owned `[]iprule.Mark`, adding new rules before deleting removed ones, cleaning up owned rules on shutdown without touching kernel default rules `0`/`32766`/`32767`, `policyroute` rules, or IPsec `30000` rules).
     - Register `show routing-rule` command with columns `name`, `priority`, `family`, `mark`, `mark-mask`, `input-interface`, `table`, `table-id` and `| limit` keys (`name` default, `family`, `table`).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config engine -> `routing-table` & `static` | Top-level `list routing-table`, `AddConfigNeed`, `ConfigReads: ["routing-table"]` | No (unit + reload `.ci` tests) |
| `static` / `routing-table` -> Linux `rtnetlink` | `vishvananda/netlink` (`RouteReplace`/`RouteDel`, `RuleAdd`/`RuleDel`/`RuleList`) | No (Linux netns integration tests) |
| Config engine -> Data-plane verdict | `ze:backend "kernel"` on `local`, `DataPlaneFeature` on `routing-rule` | No (unit + VPP refusal tests) |
| `routing-table` / `static` -> CLI | `show routing-rule`, `show rib static` | No (unit + `.ci` tests) |

### Changed-Wire Census

**Search evidence:** Ran `rg -l 'routing-table' internal/ test/ docs/ deploy/` (78 files), read `internal/plugins/routingtable/`, `internal/core/routingtable/`, `internal/plugins/static/`, `internal/core/iprule/`, `internal/plugins/policyroute/`, `internal/component/plugin/server/reload.go`, and `internal/component/config/transaction/orchestrator.go`.

| Wire | Role (writer / reader) | Carrier | Source evidence | Migration or preservation disposition |
|------|------------------------|---------|-----------------|---------------------------------------|
| Top-level `list routing-table` config map | writer | `internal/component/config` (`Tree.ToPluginMap`) | `tree.go`, `CollectContainerPaths`, `root_ownership.go` | Replaces `container routing-table { list table ... }`; all 78 tree references migrated. |
| Top-level `list routing-table` config map | reader | `internal/core/routingtable/config.go` (`ParseConfig`) + `internal/plugins/static/config.go` | `ParseConfig`, `static/config.go` | Reads `<name> -> { id, description, static }` directly; ignores unknown augmented blocks in `routingtable`. |
| `routing-table <name> { static { ... } }` auto-load & reload | writer | `internal/plugins/routingtable/register.go` (`Registration.ConfigNeeds`), `internal/plugins/static/register.go` (`ConfigReads: ["routing-table"]`) | `registry.go`, `orchestrator.go`, `FilterDiffs`, `participantsWithoutOperations` | Declares `ConfigNeeds` on `routing-table`'s own `Registration` (order-independent) and removes unused `static -> routing-table` hard dep so it is cycle-free; `verifyStaticSections` reads `routing-table` even without top-level `static`. |
| `routing-table <name> { static { ... } }` auto-load & reload | reader | `internal/component/plugin/server` startup/reload & `show config running \| implied` | `autoload_reasons.go`, `EvaluateImpliedEndpoints` | Automatically shown in `\| implied` and delivered in reload verify/apply. |
| `actionLocal` static route | writer | `internal/plugins/static` (`config.go`, `model.go`, `diff.go`) | `actionType`, `routesEqual` | New `actionLocal` + `LocalInterface`; `routesEqual` compares `LocalInterface`. |
| `actionLocal` static route | reader | `internal/plugins/static` (`backend_linux.go`, `backend_vpp_linux.go`, `locrib.go`, `show_rib_provider.go`) | `buildRoute`, `toVPPRoute`, `appendRows` | Programs `RTN_LOCAL`/`SCOPE_HOST`/`rtproto.Static`; VPP refuses via `ze:backend` + error; rendered by `show rib static`. |
| `iprule.Mark` (`Family`, `IifName`) + `routing-rule` | writer | `internal/plugins/routingtable` (`routing-rule` reconciler) -> `internal/core/iprule` | `iprule.go`, `iprule_linux.go` | Additive fields on `Mark` (zero `Family` defaults to `AF_INET` for `policyroute`). |
| `iprule.Mark` (`Family`, `IifName`) + `routing-rule` | reader | Linux `rtnetlink` (`RuleAdd`/`RuleDel`/`RuleList`) + `show routing-rule` | `iprule_linux.go`, `Mark.Rule` | Verified in Linux netns integration test; `policyroute` callers unchanged. |

## Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } } }` + `routing-rule tproxy-v4` | → | `ConfigNeed` auto-load -> `static` `RTN_LOCAL` + `routingtable` `iprule.Mark` -> kernel rtnetlink + `show rib static` + `show routing-rule` | `internal/plugins/static/local_route_integration_linux_test.go` + `internal/plugins/routingtable/routing_rule_integration_linux_test.go` + `test/static/routing-table-local-and-rule.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Config with ONLY `routing-table tproxy { id 100; static { route 0.0.0.0/0 { local { interface lo; } } route ::/0 { local { interface lo; } } } }` (no top-level `static {}`) | `static` auto-loads via `ConfigNeed` with zero circular dependency; `show config running \| implied` lists `static`; kernel table 100 holds IPv4+IPv6 `RTN_LOCAL` `SCOPE_HOST` routes on `lo` with `proto 251`; `show rib static` shows both routes with `local` and `lo`; Loc-RIB and BGP redistribution contain neither route | None |
| AC-2 | Live reload modifying `local { interface ... }`, adding a route, or removing `static` inside `routing-table tproxy` (with no top-level `static {}`) | `static` participates in verify and apply via `WantsConfig: ["routing-table"]` and reconciles kernel routes cleanly | None |
| AC-3 | `local` route written under top-level `static { route ... }` (table 0) | Rejected by YANG schema (only grafted inside `routing-table <name> { static { ... } }`) | None |
| AC-4 | `routing-rule` with IPv4 and IPv6 `mark`, optional `mark-mask`, optional `input-interface`, referencing `table tproxy` | Installs matching IPv4 and IPv6 kernel `ip rule` entries; `show routing-rule` displays kebab-case columns (`name`, `priority`, `family`, `mark`, `mark-mask`, `input-interface`, `table`, `table-id`); live reload reconciles rules; shutdown removes owned rules only | None |
| AC-5 | Invalid `routing-rule`: priority `30000` (`IPsecSourceGuardPriority`), priority outside `1..32765`, duplicate priority in same family, unknown `table`, or mark overlapping `policyroute` `0x50000..0x5FFFF` | Refused at verify/commit with clear diagnostic naming the conflict | None |
| AC-6 | Config with `local` route or `routing-rule` under VPP data plane | Refused uniformly across commit, reload, `ze config validate`, and boot/doctor via `ze:backend "kernel"` / `DataPlaneFeature` | None |
| AC-7 | All 78 existing tree references (`test/static/*.ci`, `test/reload/*.ci`, unit tests, docs, site snapshots) | Migrated cleanly to top-level `list routing-table` and `routing-table <name> { static { ... } }`; all scoped unit and `.ci` tests pass | None |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | CLI `edit routing-table <name>` navigates a top-level YANG list cleanly | `parser.go`, `root_ownership.go`, `order-blocks-conf.yang` | Fix CLI editor list-root navigation if a corner case appears | CLI unit/functional smoke test in Wave 1 | unvalidated |
| A-2 | Removing `"routing-table"` from `static.Dependencies` has no runtime side effects | Audited every file in `internal/plugins/static/` + `docs/architecture/static-routes.md`: `static` never calls `routingtable.GetRegistry()` | Re-check ordering if any caller assumes `routingtable` starts before `static` | Plugin registry cycle/tier tests + `test/reload/static-route-in-new-table-reload.ci` | verified from source |

## Subsystems changed

- `internal/plugins/routingtable` - top-level `list routing-table`, `routing-rule` YANG/reconciler/`show routing-rule`, `DataPlaneFeature`
- `internal/core/routingtable` - `ParseConfig` for top-level list map shape
- `internal/plugins/static` - `augment "/rt:routing-table"`, `actionLocal`, cycle-free `AddConfigNeed`, `verifyStaticSections`, `diff.go`, `backend_linux.go`, `backend_vpp_linux.go`, `show_rib_provider.go`
- `internal/core/iprule` - `Mark.Family`, `Mark.IifName`, `Mark.Add`/`Delete`/`ListMarkRules`

## Design presentation

### What changes

1. **Unified top-level `routing-table`:** Named routing tables become a top-level list holding their own `static` routes, with a kernel-only `local` route action (`RTN_LOCAL`, `SCOPE_HOST`, `proto 251`):
   ```
   routing-table tproxy {
       id 100;
       static {
           route 0.0.0.0/0 { local { interface lo; } }
           route ::/0 { local { interface lo; } }
       }
   }
   ```
2. **Standalone `routing-rule` (Choice C-1 Option A, recommended):** Kernel policy-routing rules matching `mark`/`mark-mask` and optional `input-interface` targeting a named `routing-table`, without requiring `firewall` or `policy route`:
   ```
   routing-rule tproxy-v4 {
       priority 100;
       family ipv4;
       mark 0x1;
       mark-mask 0x1;
       table tproxy;
   }
   ```
   Visible via `show routing-rule` (kebab-case columns `name`, `priority`, `family`, `mark`, `mark-mask`, `input-interface`, `table`, `table-id`) and `show rib static`.

### Before and after

- **Before:** Named tables require two separate top-level blocks (`routing-table { table tproxy { id 100; } }` and `static { table tproxy { ... } }`), `static` cannot install `RTN_LOCAL` routes, and `ip rule` entries exist only indirectly through `policy route` (which hard-depends on `firewall` and uses raw numeric table IDs).
- **After:** Table definition and its static routes live together under `routing-table <name>`, `local` routes install cleanly in named tables only, and standalone `routing-rule` entries bind fwmarks directly to named tables.

### Alternatives set aside

- **Wildcard `ConfigRoots: ["routing-table/*/static"]`:** Fails Ze's `claims` phantom-claim audit and is unsupported by `CollectContainerPaths` and `ExtractConfigSubtree`. `registry.AddConfigNeed` is Ze's established wildcard auto-load mechanism (used by `addressgroup`) and automatically powers `show config running | implied`.
- **Ad-hoc VPP refusals inside plugin `Verify` handlers:** Would split the data-plane verdict across start/commit/reload/validate/doctor. Using `ze:backend "kernel"` + `DataPlaneFeature` keeps one engine-owned verdict.

### Documents departed from

1. **`docs/architecture/static-routes.md` (`Table selection and interface-only next hops`)** — *Before:* named-table static routes are written under `static { table <name> { route ... } }` beside `routing-table { table <name> { id <n>; } }`. *After:* `routing-table` becomes a top-level list `routing-table <name> { id <n>; static { route ... } }` augmented by `ze-static-conf.yang`; `static { table default { route ... } }` stays for table 0, and `docs/architecture/static-routes.md` is updated with this change.
2. **`docs/architecture/static-routes.md` (`Startup ordering and emit rules`)** — *Before:* `static` loads only when the config carries a top-level `static { }` root. *After:* `static` also auto-loads via `routing-table`'s `Registration.ConfigNeeds` when any `routing-table <name> { static { ... } }` block is configured without a top-level `static { }` root.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where standalone mark-based routing rules live | **(A, recommended)** Top-level `routing-rule <name>` owned by `routing-table` (zero `firewall` dependency, direct `ze:reference "routing-table"`, clean `DataPlaneFeature{Planes: ["kernel"]}` without colliding with `policy`'s `BootHoldRoots`, `show routing-rule`); or **(B)** Under `policy { routing-rule <name> }` in `policyroute` (requires splitting `policyroute`'s hard `Dependencies: ["firewall"]` or pulling in `firewall`, adding `ConfigReads: ["routing-table"]`, and inherits `policy`'s `BootHoldRoots` startup boot-refusal on VPP). | pending |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParseTopLevelRoutingTable` | `internal/core/routingtable/config_test.go` | Top-level list parsing, augmented `static` tolerance, reserved table ID checks | |
| `TestStaticNestedTableAutoLoadAndLocal` | `internal/plugins/static/config_table_test.go`, `diff_test.go`, `show_rib_provider_test.go` | AC-1, AC-2, AC-3, AC-6 (`AddConfigNeed` cycle-free, `verifyStaticSections` without top-level `static`, `routesEqual` `LocalInterface`, `show rib static` row) | |
| `TestRoutingRuleValidationAndCollisions` | `internal/plugins/routingtable/rule_test.go` | AC-4, AC-5, AC-6 (priority `30000` refusal, duplicate priority, `policyroute` mark overlap, VPP `DataPlaneFeature` refusal) | |
| `TestIPRuleMarkFamilyAndIif` | `internal/core/iprule/iprule_linux_test.go` | `Mark.Rule()` IPv4/IPv6 + `IifName` encoding | |

### Integration / Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestStaticLocalRouteNetNS` | `internal/plugins/static/local_route_integration_linux_test.go` | AC-1, AC-2 (`RTN_LOCAL`/`SCOPE_HOST`/`proto 251` install, modify, remove on deleted iface) | |
| `TestRoutingRuleNetNS` | `internal/plugins/routingtable/routing_rule_integration_linux_test.go` | AC-4 (IPv4+IPv6 `fwmark`/`mask`/`iif` rule install, reload diff, clean shutdown) | |
| `routing-table-local-and-rule` | `test/static/routing-table-local-and-rule.ci` | AC-1, AC-2, AC-4, AC-6 end-to-end daemon test | |
| Existing 6 migrated `.ci` tests | `test/static/*.ci`, `test/reload/*.ci` | AC-7 zero regressions after retiring old syntax | |

## Implementation Steps

1. **Phase: Top-level `list routing-table` & migration:** Update `ze-routing-table-conf.yang`, `internal/core/routingtable/config.go`, `ze-static-conf.yang` (`augment "/rt:routing-table"`), regen YANG glue, migrate all 78 tree references, and confirm existing static/reload tests pass.
2. **Phase: `actionLocal` + cycle-free `ConfigNeed`:** Remove unused `"routing-table"` from `static.Dependencies`, add `AddConfigNeed`, update `verifyStaticSections`, implement `actionLocal` across `model.go`, `config.go`, `diff.go`, `backend_linux.go`, `backend_vpp_linux.go`, `show_rib_provider.go`.
3. **Phase: `iprule.Mark` + standalone `routing-rule`:** Extend `internal/core/iprule`, add `routing-rule` schema/reconciler/`show routing-rule`/`DataPlaneFeature`, run unit + Linux netns + `.ci` tests, update `docs/guide/static-routes.md` and `docs/guide/policy-routing.md`.

## Checklist
- [ ] AC-1..AC-7 all verified
- [ ] Scoped unit tests, Linux netns integration tests, and migrated `.ci` tests pass
- [ ] `docs/guide/static-routes.md`, `docs/guide/policy-routing.md`, and `docs/architecture/static-routes.md` updated
